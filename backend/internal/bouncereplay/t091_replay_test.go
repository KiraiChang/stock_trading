package bouncereplay

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/trading/backend/internal/scheduler"
	"github.com/trading/backend/internal/signal"
	"github.com/trading/backend/internal/store"
)

// ── T-091：輸入的重建、B 狀態不確定、分母的完整性（docs/plans/t091-intraday-input-snapshot.md 3.3～3.5）──

// snapOf 依 live 當時讀到的 K 棒（cs）替這一次評估補上快照存證與指紋（最後一根＝snapTS）。
func snapOf(t *testing.T, e *Eval, cs []store.Candle, snapTS time.Time) {
	t.Helper()
	in := latestUpTo(cs, snapTS, Lookback)
	if len(in) == 0 {
		t.Fatal("快照是空的")
	}
	l := in[len(in)-1]
	e.Snap = &Snapshot{Bars: len(in), Last: store.Candle{Timestamp: l.Timestamp, Open: l.Open, High: l.High, Low: l.Low, Close: l.Close, Volume: l.Volume},
		PrefixFP: scheduler.CandleFingerprint(in[:len(in)-1])}
	e.Fingerprint = scheduler.CandleFingerprint(in)
}

func cloneCandles(cs []store.Candle) []store.Candle { return append([]store.Candle(nil), cs...) }

func at(hm string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04:05.000", "2026-11-23 "+hm, time.FixedZone("CST", 8*3600))
	return t
}

func TestReconstructLastBarRevisedIsExact(t *testing.T) {
	in := simulateLive(t, []string{"2330"}, 6, fixedTiming)
	orig := cloneCandles(in.Candles["2330"])
	for i := range in.Evals {
		snapOf(t, &in.Evals[i], orig, in.Evals[i].LastBarTS)
	}
	// 09:00 那一根事後被改成最終值（下一輪讀到的已經是最終值：之後各輪的存證照最終值算）。
	cs := in.Candles["2330"]
	for i := range cs {
		if cs[i].Timestamp.Equal(base) {
			cs[i].Close = 104.2
		}
	}
	for i := range in.Evals {
		if in.Evals[i].RunID != 100 {
			snapOf(t, &in.Evals[i], cs, in.Evals[i].LastBarTS)
		}
	}
	r := replay(t, in)
	for _, x := range r.Records {
		if x.Recon != ReconExact || x.Group != GroupReconcilable || x.AMatch != MatchOK || x.BUncertain != "" {
			t.Fatalf("最後一根被改寫也能用存證重建：run %d recon=%s group=%s（%s）match=%s b=%q", x.RunID, x.Recon, x.Group, x.GroupReason, x.AMatch, x.BUncertain)
		}
	}
}

func TestReconstructClasses(t *testing.T) {
	cs := synthCandles("2330", 30)
	e := Eval{RunID: 1, Symbol: "2330", LastBarTS: base.Add(10 * time.Minute)}
	snapOf(t, &e, cs, e.LastBarTS)

	if _, recon, err := reconstruct(cs, e); err != nil || recon != ReconExact {
		t.Fatalf("前提：重建成功：%s %v", recon, err)
	}
	t.Run("前段被修訂", func(t *testing.T) {
		x := cloneCandles(cs)
		for i := range x {
			if x[i].Timestamp.Equal(base.Add(5 * time.Minute)) {
				x[i].Low = 99
			}
		}
		if _, recon, err := reconstruct(x, e); err != nil || recon != ReconPrefixRevised {
			t.Fatalf("要是前段被修訂：%s %v", recon, err)
		}
	})
	t.Run("暖身不足不算修訂", func(t *testing.T) {
		x := latestUpTo(cs, e.LastBarTS, 50) // 匯出的 K 棒在最後一根之前只剩 49 根
		if _, recon, err := reconstruct(x, e); err != nil || recon != ReconWarmupShort {
			t.Fatalf("要是暖身不足：%s %v", recon, err)
		}
	})
	t.Run("前段相符整份不符要報錯", func(t *testing.T) {
		x := e
		x.Fingerprint = "tampered"
		_, _, err := reconstruct(cs, x)
		var mm ErrReconMismatch
		if !errors.As(err, &mm) {
			t.Fatalf("要報錯停下：%v", err)
		}
		in := simulateLive(t, []string{"2330"}, 2, fixedTiming)
		for i := range in.Evals {
			snapOf(t, &in.Evals[i], in.Candles["2330"], in.Evals[i].LastBarTS)
		}
		in.Evals[1].Fingerprint = "tampered"
		r := NewRunnerForTest(t, in)
		if err := r.Run(context.Background()); !errors.As(err, &mm) {
			t.Fatalf("重播要停下：%v", err)
		}
	})
	t.Run("沒有存證照舊用指紋", func(t *testing.T) {
		x := e
		x.Snap = nil
		if _, recon, _ := reconstruct(cs, x); recon != ReconLegacyMatch {
			t.Fatalf("指紋相符要是精確輪次：%s", recon)
		}
		x.Fingerprint = "other"
		if _, recon, _ := reconstruct(cs, x); recon != ReconNoEvidence {
			t.Fatalf("指紋不符要是沒有存證：%s", recon)
		}
	})
}

func NewRunnerForTest(t *testing.T, in *Input) *Runner {
	t.Helper()
	return NewRunner(in, sqliteDB(t), sqliteDB(t), zap.NewNop())
}

func TestTwoLastBarsWithholdVsCandidate(t *testing.T) {
	// live 的上游最後一根落後 3 分鐘（last_bar_ts），DB 的快照已經到排定的時點（snap_last_ts）：
	// 訊號的 ts、歸因與 DB 對帳窗口都看 snap_last_ts；Withhold 看 last_bar_ts（3 分鐘 < 10 分鐘，⛔ 不扣住）。
	in := simulateLive(t, []string{"2330"}, 7, fixedTiming)
	for i := range in.Evals {
		snapOf(t, &in.Evals[i], in.Candles["2330"], in.Evals[i].LastBarTS)
		in.Evals[i].LastBarTS = in.Evals[i].LastBarTS.Add(-3 * time.Minute)
	}
	r := replay(t, in)
	for _, x := range r.Records {
		if x.Withhold || x.Group != GroupReconcilable || x.AMatch != MatchOK {
			t.Fatalf("run %d：withhold=%v group=%s（%s）match=%s（%s）", x.RunID, x.Withhold, x.Group, x.GroupReason, x.AMatch, x.MatchDetail)
		}
		if x.EvalStatus == "signal_sent" && x.LiveSent == nil {
			t.Fatalf("run %d：訊號要依 snap_last_ts 歸因到這一次評估", x.RunID)
		}
	}
	// 上游落後 11 分鐘：快照再新也要扣住（Withhold ⛔ 不看 snap_last_ts）。
	in2 := simulateLive(t, []string{"2330"}, 4, fixedTiming)
	for i := range in2.Evals {
		snapOf(t, &in2.Evals[i], in2.Candles["2330"], in2.Evals[i].LastBarTS)
	}
	in2.Evals[3].LastBarTS = in2.Evals[3].LastBarTS.Add(-11 * time.Minute)
	r2 := replay(t, in2)
	if x := find(t, r2, 103, "2330"); !x.Withhold || x.B.Sent != nil || x.A.Sent != nil {
		t.Fatalf("要依 last_bar_ts 扣住：%+v", x)
	}
}

// ── B 狀態不確定（3.4）的狀態機：直接餵 Record ─────────────────────────

type bStep struct {
	at, cand string // eval_at、snap_last_ts（台北，HH:MM:SS.mmm）
	recon    string
	withhold bool
	hasCand  bool
	err      string
	stages   []string
}

func runB(r *Runner, sym string, s bStep) Record {
	e := Eval{RunID: 1, Symbol: sym, EvalAt: at(s.at)}
	e.Snap = &Snapshot{Bars: Lookback, Last: store.Candle{Timestamp: at(s.cand)}}
	rec := Record{Eval: e, Withhold: s.withhold, Recon: s.recon}
	if rec.Recon == "" {
		rec.Recon = ReconExact
	}
	switch {
	case s.err != "":
		rec.B = Outcome{Status: "evaluate_failed", Err: s.err}
	case s.hasCand:
		rec.B = Outcome{Status: "signal_sent", Candidate: &store.Signal{SignalType: "SUPPORT_BOUNCE"}, Stages: s.stages}
		if s.withhold {
			rec.B.Status = "signal_suppressed" // DB 判重在 Withhold 之前：結果仍可能是 suppressed
		}
	default:
		rec.B = Outcome{Status: "no_signal", Stages: s.stages}
	}
	r.trackB(&rec)
	return rec
}

func newBRunner() *Runner {
	return &Runner{in: &Input{To: at("23:59:00.000")}, bstate: map[string]bState{}, unconfirm: map[string]hold{}}
}

func TestBUncertainPersistsBeyondFirst15Min(t *testing.T) {
	r := newBRunner()
	steps := []struct {
		s         bStep
		uncertain bool
	}{
		{bStep{at: "10:00:00.500", cand: "10:00:00.000", recon: ReconPrefixRevised, hasCand: true}, true}, // 非精確輪次
		{bStep{at: "10:05:00.500", cand: "10:05:00.000"}, true},
		{bStep{at: "10:10:00.500", cand: "10:10:00.000", hasCand: true}, true}, // 精確候選：A 計入、B 不確定
		{bStep{at: "10:15:00.500", cand: "10:15:00.000"}, true},
		{bStep{at: "10:20:00.500", cand: "10:20:00.000", hasCand: true}, true}, // 超過第一個 15 分鐘仍分歧
		{bStep{at: "10:25:00.500", cand: "10:25:00.000"}, true},
		{bStep{at: "10:30:00.500", cand: "10:30:00.000", withhold: true, hasCand: true}, true}, // Withhold＋suppressed ⛔ 不重新起算
		{bStep{at: "10:35:00.500", cand: "10:35:00.000"}, true},                                // 15 分鐘整、未滿餘裕
		{bStep{at: "10:40:00.500", cand: "10:40:00.000"}, false},                               // 收斂
		{bStep{at: "10:45:00.500", cand: "10:45:00.000", hasCand: true}, false},
	}
	for _, x := range steps {
		got := runB(r, "2330", x.s)
		if (got.BUncertain != "") != x.uncertain {
			t.Fatalf("%s：要 uncertain=%v，得到 %q", x.s.at, x.uncertain, got.BUncertain)
		}
	}
}

func TestBNonTargetCandidateRestartsSpan(t *testing.T) {
	r := newBRunner()
	runB(r, "2330", bStep{at: "10:00:00.500", cand: "10:00:00.000", recon: ReconNoEvidence})
	runB(r, "2330", bStep{at: "10:10:00.500", cand: "10:10:00.000", hasCand: true}) // 任何類型的候選都重新起算
	if got := runB(r, "2330", bStep{at: "10:20:00.500", cand: "10:20:00.000"}); got.BUncertain == "" {
		t.Fatal("期間內有候選，要從那裡重新起算")
	}
	if got := runB(r, "2330", bStep{at: "10:25:05.000", cand: "10:25:00.000"}); got.BUncertain != "" {
		t.Fatalf("從 10:10 起算滿 15 分鐘＋餘裕要收斂：%q", got.BUncertain)
	}
}

func TestBAnomalies(t *testing.T) {
	cases := []struct {
		name    string
		s       bStep
		anomaly bool
	}{
		{"B 在候選計算之前失敗", bStep{err: "indicator upsert failed"}, true},
		{"寫入失敗、沒有回錯誤", bStep{hasCand: true, stages: []string{"signal_persist_failed"}}, true},
		{"判重降級", bStep{hasCand: true, stages: []string{"dedup_degraded"}}, true},
		{"未列名的降級階段", bStep{stages: []string{"something_new"}}, true},
		{"只影響推播", bStep{hasCand: true, stages: []string{"queue_failed"}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newBRunner()
			c.s.at, c.s.cand = "10:00:00.500", "10:00:00.000"
			got := runB(r, "2330", c.s)
			if (got.BAnomaly != "") != c.anomaly || (got.BUncertain != "") != c.anomaly || got.bDecidable() && c.anomaly {
				t.Fatalf("anomaly=%q uncertain=%q", got.BAnomaly, got.BUncertain)
			}
			if c.anomaly && !r.bstate["2330"].spanFrom.Equal(at("10:00:00.500")) {
				t.Fatalf("異常要從 eval_at 開啟新的不確定期間：%+v", r.bstate["2330"])
			}
		})
	}
}

func TestBInsufficientIsNotAnomaly(t *testing.T) {
	if a := bAnomaly(Outcome{Status: "evaluate_failed", Insufficient: true}); a != "" {
		t.Fatalf("行情不足是確定的結果、⛔ 不算異常：%q", a)
	}
}

func TestBKBarWindowGate(t *testing.T) {
	r := newBRunner()
	// 10:00 非目標訊號：A、live 落盤，重播 B signal_persist_failed（snap_last_ts 09:59 → R＝09:59）。
	runB(r, "2330", bStep{at: "10:00:00.500", cand: "09:59:00.000", hasCand: true, stages: []string{"signal_persist_failed"}})
	for _, hm := range []string{"10:05", "10:10", "10:15"} {
		runB(r, "2330", bStep{at: hm + ":00.500", cand: hm + ":00.000"}) // ⛔ 沒有送出
	}
	// 10:20：收斂條件成立，但 snap_last_ts 10:12 − 15 分鐘 ＝ 09:57 < 09:59 → 仍不確定；有候選 → 新起點（R＝10:12）。
	got := runB(r, "2330", bStep{at: "10:20:00.500", cand: "10:12:00.000", hasCand: true})
	if !strings.Contains(got.BUncertain, "K 棒判重窗口") {
		t.Fatalf("10:20 要因 K 棒判重窗口不確定：%q", got.BUncertain)
	}
	if st := r.bstate["2330"]; !st.rStar.Equal(at("10:12:00.000")) || !st.spanFrom.Equal(at("10:20:00.500")) {
		t.Fatalf("10:20 是新起點：R* 要是 10:12、收斂期間從 10:20 起算：%+v", st)
	}
	// 10:25（候選 K 棒 10:16）：窗口下界 10:01 過了舊的 R*（09:59），⛔ 沒有過新的 R*（10:12）。
	if got := runB(r, "2330", bStep{at: "10:25:00.500", cand: "10:16:00.000", hasCand: true}); got.BUncertain == "" {
		t.Fatal("10:25 仍是不確定")
	}
	// 只看 R*（收斂期間已滿）：10:25 那一筆又是新起點；之後 15 分鐘＋餘裕都⛔ 沒有送出，10:45 行情落後到 10:26——
	// 下界 10:11 過了舊的 R*（09:59）卻沒過 10:16（10:25 那一筆的 R）→ 仍不確定；只用舊 R* 會在這裡誤放回。
	for _, hm := range []string{"10:30", "10:35", "10:40"} {
		runB(r, "2330", bStep{at: hm + ":00.500", cand: hm + ":00.000"})
	}
	got = runB(r, "2330", bStep{at: "10:45:00.500", cand: "10:26:00.000"})
	if !strings.Contains(got.BUncertain, "K 棒判重窗口") {
		t.Fatalf("10:45 要因 R* 不確定：%q", got.BUncertain)
	}
	if st := r.bstate["2330"]; !st.spanFrom.Equal(at("10:25:00.500")) {
		t.Fatalf("關卡沒過但能證明不會送出：⛔ 不是新起點：%+v", st)
	}
	if got := runB(r, "2330", bStep{at: "10:50:00.500", cand: "10:50:00.000", hasCand: true}); got.BUncertain != "" {
		t.Fatalf("10:50 兩關都過要算 B 可裁決：%q", got.BUncertain)
	}
	// 收斂之後 R* 仍保留：行情又落後、窗口伸回 R* 之前，照樣擋。
	if got := runB(r, "2330", bStep{at: "10:55:00.500", cand: "10:30:00.000"}); got.BUncertain == "" {
		t.Fatal("收斂之後 R* 仍要擋")
	}
}

func TestBGapStartsAtProvableBound(t *testing.T) {
	r := newBRunner()
	r.gaps = []Gap{{Slot: at("10:00:00.000"), Symbols: []string{"2330"}, Bound: at("10:02:40.000"), BoundBy: logFinished, Kind: "整輪缺漏"}}
	r.applyGaps(at("10:05:00.500"))
	if st := r.bstate["2330"]; !st.active || !st.spanFrom.Equal(at("10:02:40.000")) {
		t.Fatalf("起點要是 finished 的時刻：%+v", st)
	}
	if u := r.unconfirm["2330"]; !u.until.Equal(at("10:02:40.000").Add(Cooldown + lockMargin)) {
		t.Fatalf("A 要標成未確認到上界＋15 分鐘：%+v", u)
	}
	if got := runB(r, "2330", bStep{at: "10:15:10.000", cand: "10:15:00.000"}); got.BUncertain == "" {
		t.Fatal("從 10:00 起算才會在 10:15:10 放回；從 10:02:40 起算仍不確定")
	}
	if got := runB(r, "2330", bStep{at: "10:20:00.500", cand: "10:20:00.000"}); got.BUncertain != "" {
		t.Fatalf("10:17:42 之後要收斂：%q", got.BUncertain)
	}

	f := newBRunner()
	f.gaps = []Gap{{Slot: at("10:00:00.000"), Symbols: []string{"2330"}, Forever: true, Kind: "整輪缺漏"}}
	f.applyGaps(at("10:05:00.000"))
	for _, hm := range []string{"10:30", "12:00", "13:30"} {
		if got := runB(f, "2330", bStep{at: hm + ":00.500", cand: hm + ":00.000"}); !strings.Contains(got.BUncertain, "沒有可驗證的上界") {
			t.Fatalf("%s：⛔ 沒有上界要不確定到窗口結束：%q", hm, got.BUncertain)
		}
	}
}

func TestBExternalAnchorStarts(t *testing.T) {
	ext := []LiveSignal{{ID: 900, Symbol: "2330", SignalType: "SUPPORT_BOUNCE", Direction: "BUY", Price: 101, Support: 100.5,
		TS: base.Add(14 * time.Minute), CreatedAt: base.Add(14*time.Minute + 2*time.Second)}}
	in := simulateLiveWith(t, []string{"2330"}, 8, fixedTiming, ext)
	r := replay(t, in)
	if r.attr.origin[900] != OriginUnknown {
		t.Fatalf("前提：來源不明：%v", r.attr.origin)
	}
	if x := find(t, r, 102, "2330"); x.BUncertain != "" { // 09:10：外部訊號之前
		t.Fatalf("外部訊號之前⛔ 不受影響：%q", x.BUncertain)
	}
	for _, run := range []uint64{103, 106} { // 09:15 有候選 → 重新起算；09:30（那一筆已過 15 分鐘）仍不確定
		if x := find(t, r, run, "2330"); x.BUncertain == "" {
			t.Fatalf("run %d 要 B 狀態不確定", run)
		}
	}
	// 外部日 K ⛔ 不是起點。
	daily := []LiveSignal{{ID: 901, Symbol: "2330", SignalType: "BREAKDOWN", Direction: "SELL", Price: 99, Support: 99.5,
		TS: time.Date(2026, 11, 22, 16, 0, 0, 0, time.UTC), CreatedAt: base.Add(14 * time.Minute)}}
	r2 := replay(t, simulateLiveWith(t, []string{"2330"}, 8, fixedTiming, daily))
	for _, x := range r2.Records {
		if x.BUncertain != "" {
			t.Fatalf("外部日 K ⛔ 不是 B 的起點：run %d %q", x.RunID, x.BUncertain)
		}
	}
}

// ── 分母的完整性（3.5）─────────────────────────────────────────────

const day1 = "2026-11-23"

func nt(t time.Time) store.NullTime {
	return store.NullTime{NullTime: sql.NullTime{Time: t, Valid: true}}
}

// perfectDay：55 個槽位都有盤中輪次（排定 +200ms、拿鎖 +1s、結束 +30s）與三則持鎖 log，實例 I。
func perfectDay(syms []string) ([]RoundRec, []LogEvent) {
	slots, _ := ExpectedSlots(day1)
	var rounds []RoundRec
	var logs []LogEvent
	for i, s := range slots {
		id := uint64(1000 + i)
		sched, lock, fin := s.Add(200*time.Millisecond), s.Add(time.Second), s.Add(30*time.Second)
		var rows []RowRec
		for _, sym := range syms {
			rows = append(rows, RowRec{Symbol: sym, DataStatus: "written", HasEval: true})
		}
		rounds = append(rounds, RoundRec{RunID: id, Source: store.IntradaySourceScheduled, ScheduledAt: sched, LockAt: nt(lock), FinishedAt: nt(fin),
			Outcome: store.IntradayOutcomeExecuted, JobStatus: "success", SymbolsTotal: len(syms), Rows: rows})
		logs = append(logs,
			LogEvent{Msg: logStarted, TS: lock, RunID: id, Source: "scheduled", ScheduledAt: sched, Instance: "I"},
			LogEvent{Msg: logSymbols, TS: lock.Add(time.Millisecond), RunID: id, Source: "scheduled", ScheduledAt: sched, Instance: "I", Symbols: syms, HasSymbols: true},
			LogEvent{Msg: logFinished, TS: fin, RunID: id, Source: "scheduled", ScheduledAt: sched, Instance: "I"})
	}
	return rounds, logs
}

func dropRound(rounds []RoundRec, id uint64) []RoundRec {
	var out []RoundRec
	for _, r := range rounds {
		if r.RunID != id {
			out = append(out, r)
		}
	}
	return out
}

func dropLogs(logs []LogEvent, id uint64, msgs ...string) []LogEvent {
	var out []LogEvent
	for _, l := range logs {
		drop := l.RunID == id
		if drop && len(msgs) > 0 {
			drop = false
			for _, m := range msgs {
				drop = drop || l.Msg == m
			}
		}
		if !drop {
			out = append(out, l)
		}
	}
	return out
}

func check(rounds []RoundRec, logs []LogEvent) *Completeness {
	return CheckCompleteness([]string{day1}, rounds, nil, logs)
}

const slot1000 = 1012 // 10:00 是第 13 個槽位（09:00 起）

func TestCompletenessPerfectDay(t *testing.T) {
	rounds, logs := perfectDay([]string{"0050", "2330"})
	if c := check(rounds, logs); !c.OK() || len(c.Gaps) != 0 {
		t.Fatalf("完整的一天：%v %+v", c.Fatal, c.Gaps)
	}
	if c := CheckCompleteness(nil, rounds, nil, logs); c.OK() {
		t.Fatal("沒有預定交易日清單要擋")
	}
}

func TestCompletenessWholeRoundMissing(t *testing.T) {
	rounds, logs := perfectDay([]string{"0050", "2330"})
	rounds = dropRound(rounds, slot1000) // job_runs 與 intraday_rounds 都沒有，兩表互相對得上
	// 缺漏那一輪的 symbols 多一檔 9999（前一輪之後加入、下一輪之前移除）：只有 log 證明得了。
	for i := range logs {
		if logs[i].RunID == slot1000 && logs[i].Msg == logSymbols {
			logs[i].Symbols = []string{"0050", "2330", "9999"}
		}
	}
	c := check(rounds, logs)
	if !c.OK() || len(c.Gaps) != 1 {
		t.Fatalf("有 symbols 的整輪缺漏是缺口、窗口仍可裁決：%v %+v", c.Fatal, c.Gaps)
	}
	g := c.Gaps[0]
	if strings.Join(g.Symbols, ",") != "0050,2330,9999" || g.Extra != 3 || c.Extra[day1] != 3 || g.Forever ||
		!g.Bound.Equal(at("10:00:30.000").Add(logPrecision)) || g.BoundBy != logFinished {
		t.Fatalf("受影響標的取 log、上界是 finished：%+v", g)
	}

	t.Run("沒有 symbols 擋整窗", func(t *testing.T) {
		c := check(rounds, dropLogs(logs, slot1000, logSymbols))
		if c.OK() || !strings.Contains(strings.Join(c.Fatal, ""), "受影響標的不明") {
			t.Fatalf("⛔ 不能退回前後輪聯集：%v", c.Fatal)
		}
	})
	t.Run("沒有 finished 用同一個實例的下一筆持鎖紀錄", func(t *testing.T) {
		c := check(rounds, dropLogs(logs, slot1000, logFinished))
		if !c.OK() || !c.Gaps[0].Bound.Equal(at("10:05:01.000").Add(logPrecision)) {
			t.Fatalf("上界要是 10:05 那一輪的 started：%+v", c.Gaps)
		}
	})
	t.Run("補抓先執行不會被選為上界", func(t *testing.T) {
		// 補抓 10:00:01 請求、10:00:02 先拿到鎖；缺漏的排程輪次 10:00:04 才記 started（S）。
		l := dropLogs(logs, slot1000, logFinished, logStarted)
		l = append(l,
			LogEvent{Msg: logStarted, TS: at("10:00:02.000"), RunID: 9001, Source: "refill", ScheduledAt: at("10:00:01.000"), Instance: "I"},
			LogEvent{Msg: logFinished, TS: at("10:00:03.000"), RunID: 9001, Source: "refill", ScheduledAt: at("10:00:01.000"), Instance: "I"},
			LogEvent{Msg: logStarted, TS: at("10:00:04.000"), RunID: slot1000, Source: "scheduled", ScheduledAt: at("10:00:00.200"), Instance: "I"})
		c := check(rounds, sortLogs(l))
		if !c.OK() || !c.Gaps[0].Bound.Equal(at("10:05:01.000").Add(logPrecision)) {
			t.Fatalf("⛔ 不能選到先執行的補抓：%v %+v", c.Fatal, c.Gaps)
		}
	})
	t.Run("下一筆屬於另一個實例不採用", func(t *testing.T) {
		l := dropLogs(logs, slot1000, logFinished)
		for i := range l {
			if l[i].TS.After(at("10:00:02.000")) {
				l[i].Instance = "J"
			}
		}
		c := check(rounds, l)
		if !c.OK() || !c.Gaps[0].Forever {
			t.Fatalf("換了實例就⛔ 沒有可驗證的上界：%v %+v", c.Fatal, c.Gaps)
		}
	})
	t.Run("started finished 都缺但有 symbols", func(t *testing.T) {
		c := check(rounds, dropLogs(logs, slot1000, logFinished, logStarted))
		if !c.OK() || !c.Gaps[0].Forever || c.Gaps[0].Extra != 3 {
			t.Fatalf("受影響標的不確定到窗口結束、窗口仍可裁決：%v %+v", c.Fatal, c.Gaps)
		}
	})
}

func sortLogs(l []LogEvent) []LogEvent {
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && l[j].TS.Before(l[j-1].TS); j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
	return l
}

func TestCompletenessSlotMapping(t *testing.T) {
	if s, ok := slotOf(at("09:00:00.250")); !ok || !s.Equal(at("09:00:00.000")) {
		t.Fatalf("09:00:00.250 → 09:00：%v %v", s, ok)
	}
	if _, ok := slotOf(at("09:01:30.000")); ok {
		t.Fatal("09:01:30 要是異常")
	}
	rounds, logs := perfectDay([]string{"2330"})
	t.Run("差距超過 60 秒", func(t *testing.T) {
		x := append([]RoundRec(nil), rounds...)
		x[0].ScheduledAt = at("09:01:30.000")
		if c := check(x, logs); c.OK() {
			t.Fatal("要擋整窗")
		}
	})
	t.Run("兩輪對到同一個槽位", func(t *testing.T) {
		x := append(append([]RoundRec(nil), rounds...), RoundRec{RunID: 5000, Source: "scheduled", ScheduledAt: at("09:00:00.900"),
			Outcome: store.IntradayOutcomeExecuted, JobStatus: "success", SymbolsTotal: 1, Rows: rounds[0].Rows})
		if c := check(x, logs); c.OK() || !strings.Contains(strings.Join(c.Fatal, ""), "對到 2 輪") {
			t.Fatalf("要擋整窗：%v", c.Fatal)
		}
	})
	t.Run("多出來的槽位", func(t *testing.T) {
		x := append(append([]RoundRec(nil), rounds...), RoundRec{RunID: 5001, Source: "scheduled", ScheduledAt: at("13:35:00.100"),
			Outcome: store.IntradayOutcomeExecuted, JobStatus: "success", SymbolsTotal: 1, Rows: rounds[0].Rows})
		if c := check(x, logs); c.OK() || !strings.Contains(strings.Join(c.Fatal, ""), "多出來") {
			t.Fatalf("要擋整窗：%v", c.Fatal)
		}
	})
	t.Run("run not created 的那一輪靠 log 歸位", func(t *testing.T) {
		x := dropRound(rounds, slot1000)
		l := dropLogs(logs, slot1000)
		l = append(l,
			LogEvent{Msg: logRunNotCreated, TS: at("10:00:01.000"), Source: "scheduled", ScheduledAt: at("10:00:00.200")},
			LogEvent{Msg: logStarted, TS: at("10:00:01.001"), Source: "scheduled", ScheduledAt: at("10:00:00.200"), Instance: "I"},
			LogEvent{Msg: logSymbols, TS: at("10:00:01.002"), Source: "scheduled", ScheduledAt: at("10:00:00.200"), Instance: "I", Symbols: []string{"2330"}, HasSymbols: true},
			LogEvent{Msg: logFinished, TS: at("10:00:20.000"), Source: "scheduled", ScheduledAt: at("10:00:00.200"), Instance: "I"})
		c := check(x, sortLogs(l))
		if !c.OK() || len(c.Gaps) != 1 || !c.Gaps[0].Bound.Equal(at("10:00:20.000").Add(logPrecision)) {
			t.Fatalf("run_id 0 的輪次：%v %+v", c.Fatal, c.Gaps)
		}
	})
}

func TestCompletenessPerRowGaps(t *testing.T) {
	syms := []string{"0050", "2330"}
	idx := slot1000 - 1000
	t.Run("逐檔列不足", func(t *testing.T) {
		rounds, logs := perfectDay(syms)
		rounds[idx].Rows = rounds[idx].Rows[:1]
		c := check(rounds, logs)
		if !c.OK() || len(c.Gaps) != 1 || strings.Join(c.Gaps[0].Symbols, ",") != "2330" || c.Gaps[0].Extra != 1 {
			t.Fatalf("%v %+v", c.Fatal, c.Gaps)
		}
	})
	t.Run("written 卻沒有 eval_status", func(t *testing.T) {
		rounds, logs := perfectDay(syms)
		rounds[idx].Rows = []RowRec{{"0050", "written", true}, {"2330", "written", false}}
		rounds[idx].FinishedAt = store.NullTime{}
		c := check(rounds, dropLogs(logs, slot1000, logFinished))
		// 上界：⛔ 沒有 finished、也沒有 exec_finished_at → 同一個實例的下一筆持鎖紀錄。
		if !c.OK() || len(c.Gaps) != 1 || strings.Join(c.Gaps[0].Symbols, ",") != "2330" || !c.Gaps[0].Bound.Equal(at("10:05:01.000").Add(logPrecision)) {
			t.Fatalf("%v %+v", c.Fatal, c.Gaps)
		}
	})
	t.Run("單檔缺漏用 exec_finished_at", func(t *testing.T) {
		rounds, logs := perfectDay(syms)
		rounds[idx].Rows = []RowRec{{"0050", "written", true}, {"2330", "written", false}}
		c := check(rounds, dropLogs(logs, slot1000, logFinished))
		if !c.OK() || c.Gaps[0].BoundBy != "exec_finished_at" || !c.Gaps[0].Bound.Equal(at("10:00:30.000")) {
			t.Fatalf("%+v", c.Gaps)
		}
	})
	t.Run("evidence_failures 有 log", func(t *testing.T) {
		rounds, logs := perfectDay(syms)
		rounds[idx].EvidenceFailures = 1
		logs = append(logs, LogEvent{Msg: logEvidenceFail, TS: at("10:00:10.000"), RunID: slot1000, Symbol: "0050"})
		c := check(rounds, sortLogs(logs))
		if !c.OK() || len(c.Gaps) != 1 || strings.Join(c.Gaps[0].Symbols, ",") != "0050" || c.Gaps[0].Extra != 0 {
			t.Fatalf("列在、評估過的那一檔：受影響但⛔ 不重複加進分母：%v %+v", c.Fatal, c.Gaps)
		}
	})
	t.Run("evidence_failures 沒有 log", func(t *testing.T) {
		rounds, logs := perfectDay(syms)
		rounds[idx].EvidenceFailures = 1
		if c := check(rounds, logs); c.OK() {
			t.Fatal("受影響標的不明要擋整窗")
		}
	})
	t.Run("job_runs 停在 running", func(t *testing.T) {
		rounds, logs := perfectDay(syms)
		rounds[idx].JobStatus = "running"
		rounds[idx].Rows = rounds[idx].Rows[:1]
		c := check(rounds, logs)
		if !c.OK() || len(c.Gaps) != 1 || strings.Join(c.Gaps[0].Symbols, ",") != "2330" {
			t.Fatalf("%v %+v", c.Fatal, c.Gaps)
		}
	})
	t.Run("skipped_lock_timeout 與非 written 的列不算缺口", func(t *testing.T) {
		rounds, logs := perfectDay(syms)
		rounds[idx].Outcome, rounds[idx].Rows = store.IntradayOutcomeSkippedLockTimeout, nil
		rounds[idx+1].Rows = []RowRec{{"0050", "written", true}, {"2330", "fetch_failed", false}}
		if c := check(rounds, logs); !c.OK() || len(c.Gaps) != 0 {
			t.Fatalf("%v %+v", c.Fatal, c.Gaps)
		}
	})
	t.Run("缺 intraday_rounds 但有 job_runs", func(t *testing.T) {
		rounds, logs := perfectDay(syms)
		rounds = dropRound(rounds, slot1000)
		c := CheckCompleteness([]string{day1}, rounds, []OrphanJob{{RunID: slot1000, Status: "success", StartedAt: at("10:00:01.000")}}, logs)
		if !c.OK() || len(c.Gaps) != 1 || c.Gaps[0].Extra != 2 {
			t.Fatalf("%v %+v", c.Fatal, c.Gaps)
		}
	})
}

func TestCompletenessContradictions(t *testing.T) {
	t.Run("started finished 實例不同", func(t *testing.T) {
		rounds, logs := perfectDay([]string{"2330"})
		for i := range logs {
			if logs[i].RunID == slot1000 && logs[i].Msg == logFinished {
				logs[i].Instance = "J"
			}
		}
		if c := check(rounds, logs); c.OK() {
			t.Fatal("證據矛盾要擋整窗")
		}
	})
	t.Run("同一個實例的持鎖區間交疊", func(t *testing.T) {
		rounds, logs := perfectDay([]string{"2330"})
		logs = append(logs,
			LogEvent{Msg: logStarted, TS: at("10:00:10.000"), RunID: 9002, Source: "refill", Instance: "I"},
			LogEvent{Msg: logFinished, TS: at("10:00:12.000"), RunID: 9002, Source: "refill", Instance: "I"})
		if c := check(rounds, sortLogs(logs)); c.OK() || !strings.Contains(strings.Join(c.Fatal, ""), "交疊") {
			t.Fatalf("要擋整窗：%v", c.Fatal)
		}
	})
	t.Run("有紀錄的輪次缺 started 或 finished 不擋整窗", func(t *testing.T) {
		rounds, logs := perfectDay([]string{"2330"})
		logs = dropLogs(logs, slot1000, logStarted)
		logs = dropLogs(logs, slot1000+1, logFinished)
		if c := check(rounds, logs); !c.OK() || len(c.Gaps) != 0 {
			t.Fatalf("%v %+v", c.Fatal, c.Gaps)
		}
	})
}

func TestWorstCaseDenominator(t *testing.T) {
	recs := mkRecs(100, day1)
	for i := range recs {
		recs[i].Recon = ReconExact
	}
	ok := &Completeness{Extra: map[string]int{day1: 5}, Gaps: []Gap{{Day: day1, Extra: 5}}}
	if s := SummarizeWith(recs, []string{day1}, ok); !s.CoverageOK || !s.BCoverageOK || !s.Pass || s.worst(day1) != 105 {
		t.Fatalf("最壞情況 100/105 仍達門檻：%+v", s.Failures)
	}
	bad := &Completeness{Extra: map[string]int{day1: 15}}
	if s := SummarizeWith(recs, []string{day1}, bad); s.CoverageOK || s.Pass {
		t.Fatalf("最壞情況 100/115 未達門檻：%+v", s.Failures)
	}
	fatal := &Completeness{Extra: map[string]int{}, Fatal: []string{"x"}}
	if s := SummarizeWith(recs, []string{day1}, fatal); s.Pass || s.Comparable {
		t.Fatal("⛔ 不能裁決的原因要擋")
	}
	// A 通過、B 沒通過：停下回報。
	for i := 0; i < 15; i++ {
		recs[i].BUncertain = "x"
	}
	if s := SummarizeWith(recs, []string{day1}, ok); !s.CoverageOK || s.BCoverageOK || s.Pass || !strings.Contains(strings.Join(s.Failures, ""), "B 可裁決") {
		t.Fatalf("B 可裁決未達門檻要停下：%+v", s.Failures)
	}
}

func TestParseLogs(t *testing.T) {
	src := strings.Join([]string{
		`not json`,
		`{"level":"info","ts":"2026-11-23T10:00:01.000+0800","msg":"intraday round started","run_id":1012,"source":"scheduled","scheduled_at":"2026-11-23T10:00:00.200+0800","scheduler_instance":"I"}`,
		`{"level":"info","ts":"2026-11-23T10:00:01.001+0800","msg":"intraday round symbols","run_id":1012,"scheduled_at":"2026-11-23T10:00:00.200+0800","count":2,"symbols":["0050","2330"],"scheduler_instance":"I"}`,
		`{"level":"info","ts":"2026-11-23T10:00:02.000+0800","msg":"something else"}`,
		`{"level":"warn","ts":"2026-11-23T10:00:03.000+0800","msg":"intraday evidence write failed","run_id":1012,"symbol":"2330","stage":"eval"}`,
	}, "\n")
	evs, err := ParseLogs(strings.NewReader(src))
	if err != nil || len(evs) != 3 {
		t.Fatalf("%v %+v", err, evs)
	}
	if evs[0].RunID != 1012 || evs[0].Instance != "I" || !evs[0].ScheduledAt.Equal(at("10:00:00.200")) || !evs[0].TS.Equal(at("10:00:01.000")) {
		t.Fatalf("started：%+v", evs[0])
	}
	if !evs[1].HasSymbols || strings.Join(evs[1].Symbols, ",") != "0050,2330" || evs[1].Source != "scheduled" {
		t.Fatalf("symbols：%+v", evs[1])
	}
	if evs[2].Symbol != "2330" {
		t.Fatalf("evidence：%+v", evs[2])
	}
}

// ── 實作 review（2026-12-04）的三點 ──────────────────────────────────

func TestCompletenessAbortedRoundIsInterrupted(t *testing.T) {
	syms := []string{"0050", "2330"}
	idx := slot1000 - 1000
	// 重啟後 running 被改成 aborted，symbols_total 仍是 0、逐檔列還沒寫。
	rounds, logs := perfectDay(syms)
	rounds[idx].JobStatus, rounds[idx].SymbolsTotal, rounds[idx].Rows, rounds[idx].FinishedAt = "aborted", 0, nil, store.NullTime{}
	l := dropLogs(logs, slot1000, logFinished)
	c := check(rounds, l)
	if !c.OK() || len(c.Gaps) != 1 || strings.Join(c.Gaps[0].Symbols, ",") != "0050,2330" || c.Gaps[0].Extra != 2 || c.Extra[day1] != 2 {
		t.Fatalf("aborted 要走中斷的缺口：%v %+v", c.Fatal, c.Gaps)
	}
	if !c.Gaps[0].Bound.Equal(at("10:05:01.000").Add(logPrecision)) {
		t.Fatalf("上界照 3.4 規則 2：%+v", c.Gaps[0])
	}
	if c := check(rounds, dropLogs(l, slot1000, logSymbols)); c.OK() {
		t.Fatal("aborted 又沒有 symbols：受影響標的不明要擋整窗")
	}
	// 未列名的新狀態也⛔ 不預設完整。
	rounds[idx].JobStatus = "something_new"
	if c := check(rounds, l); !c.OK() || len(c.Gaps) != 1 {
		t.Fatalf("未列名的狀態當成中斷：%v %+v", c.Fatal, c.Gaps)
	}
}

func TestCompletenessOrphanJobPlacedBySymbols(t *testing.T) {
	rounds, logs := perfectDay([]string{"0050", "2330"})
	rounds = dropRound(rounds, slot1000)
	orphan := []OrphanJob{{RunID: slot1000, Status: "success", StartedAt: at("10:00:01.000")}}
	c := CheckCompleteness([]string{day1}, rounds, orphan, dropLogs(logs, slot1000, logStarted))
	if !c.OK() || len(c.Gaps) != 1 || c.Gaps[0].Extra != 2 || c.Gaps[0].BoundBy != logFinished {
		t.Fatalf("缺 started 但有 symbols＋finished：用 symbols 的排定時刻歸位、上界是 finished：%v %+v", c.Fatal, c.Gaps)
	}
	c = CheckCompleteness([]string{day1}, rounds, orphan, dropLogs(logs, slot1000, logStarted, logFinished))
	if !c.OK() || len(c.Gaps) != 1 || !c.Gaps[0].Forever {
		t.Fatalf("只有 symbols：B 不確定到窗口結束、窗口仍可裁決：%v %+v", c.Fatal, c.Gaps)
	}
	c = CheckCompleteness([]string{day1}, rounds, orphan, dropLogs(logs, slot1000, logStarted, logSymbols))
	if c.OK() || !strings.Contains(strings.Join(c.Fatal, ""), "受影響標的不明") {
		t.Fatalf("只有 finished：槽位定得了、受影響標的不明要擋整窗：%v", c.Fatal)
	}
}

func TestSelfCheckUsesReconstructedInput(t *testing.T) {
	// live 讀到的 09:00 那一根探到 100（觸發 SUPPORT_BOUNCE），事後被修訂成最低 101.5（最終值⛔ 不觸發）。
	in := simulateLive(t, []string{"2330"}, 1, fixedTiming)
	if in.Evals[0].EvalStatus != "signal_sent" {
		t.Fatalf("前提：live 送出：%s", in.Evals[0].EvalStatus)
	}
	snapOf(t, &in.Evals[0], cloneCandles(in.Candles["2330"]), in.Evals[0].LastBarTS)
	cs := in.Candles["2330"]
	for i := range cs {
		if cs[i].Timestamp.Equal(base) {
			cs[i].Low = 101.5
		}
	}
	for _, p := range []signal.DedupPolicy{signal.DedupPriceKey, signal.DedupIntradayBounceBySymbol} {
		if desc, err := SelfCheck(context.Background(), in, p, zap.NewNop()); err != nil {
			t.Fatalf("規則 %d：自我檢查要用存證重建的輸入：%v（%s）", p, err, desc)
		}
	}
	// 對照：拿掉存證（只剩最終值）就找不到會送出的評估。
	in.Evals[0].Snap = nil
	if _, err := SelfCheck(context.Background(), in, signal.DedupIntradayBounceBySymbol, zap.NewNop()); err == nil {
		t.Fatal("對照組：最終值⛔ 不觸發，自我檢查應該做不了")
	}
}
