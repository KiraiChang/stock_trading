package scheduler

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/trading/backend/internal/indicator"
	"github.com/trading/backend/internal/market"
	"github.com/trading/backend/internal/store"
)

// T-091：盤中一輪、一檔只讀一次 K 棒快照，輸入指紋、逐檔存證與引擎評估都用同一份。

func flatSource(symbol string, last time.Time, n int) *scriptSource {
	return &scriptSource{batch: 10, respond: func(context.Context, int, []string) (map[string][]market.Candle, error) {
		return map[string][]market.Candle{symbol: toMarket(flat1m(symbol, last, n))}, nil
	}}
}

// 快照讀完、評估之前插入一次 upsert（改最後一根）：指紋、存證與引擎評估的都是快照那一份；
// 改之前引擎會另外讀 DB、評估到 upsert 之後的值，跟指紋代表的那一份不同。
func TestIntradaySnapshotSharedBetweenFingerprintEvidenceAndEngine(t *testing.T) {
	h := newIntradayHarness(t, flatSource("A", tpe(9, 4), 40), []string{"A"})
	h.s.SetIntradayEvidence(h.evidence, h.candles) // 快照也經過 countingCandles，才數得到、插得進 upsert

	var fired atomic.Bool
	h.candles.afterRead = func(n int) {
		if n != indicator.Lookback || !fired.CompareAndSwap(false, true) {
			return
		}
		upd := flat1m("A", tpe(9, 4), 1)
		upd[0].Close, upd[0].High = 200, 200
		if err := h.real.BulkInsert(context.Background(), upd); err != nil {
			t.Errorf("upsert: %v", err)
		}
	}

	h.s.runIntradayRound(tpe(9, 5))

	if !fired.Load() {
		t.Fatal("快照（indicator.Lookback 根）應讀一次")
	}
	if n := h.candles.signalReads.Load(); n != 0 {
		t.Fatalf("引擎⛔ 不該自己讀 DB，讀了 %d 次", n)
	}
	if n := h.candles.latestReads.Load(); n != 1 {
		t.Fatalf("一輪一檔只讀一次 K 棒，讀了 %d 次", n)
	}
	if n := h.inds.upserts.Load(); n != 1 {
		t.Fatalf("應評估 1 次，得到 %d", n)
	}
	// 引擎評估的是快照（全部收盤 100）：MA5＝100。若評估讀到 upsert 之後的 DB，MA5＝120。
	if got := h.inds.snaps[0].MA5; got != 100 {
		t.Fatalf("引擎應評估快照那一份（MA5=100），得到 %+v", got)
	}

	snap := flat1m("A", tpe(9, 4), 40)
	row := h.rows(t, h.lastJob(t, "intraday").ID)["A"]
	if row.Fingerprint.String != candleFingerprint(snap) {
		t.Fatal("指紋應是快照那一份")
	}
	after, _ := h.real.GetLatestN(context.Background(), "A", "1m", indicator.Lookback)
	if candleFingerprint(after) == row.Fingerprint.String {
		t.Fatal("upsert 之後 DB 的指紋應不同（測試本身要有插入 upsert）")
	}
	if !row.SnapLastClose.Valid || row.SnapLastClose.Float64 != 100 {
		t.Fatalf("存證的最後一根應是快照那一份（收盤 100），得到 %+v", row.SnapLastClose)
	}
}

// 存證欄位：根數、最後一根、前段指紋；用「前段＋存證的最後一根」重算的指紋＝存下的指紋。
func TestIntradaySnapshotEvidenceColumns(t *testing.T) {
	h := newIntradayHarness(t, flatSource("A", tpe(9, 4), 40), []string{"A"})

	h.s.runIntradayRound(tpe(9, 5))

	row := h.rows(t, h.lastJob(t, "intraday").ID)["A"]
	snap, _ := h.real.GetLatestN(context.Background(), "A", "1m", indicator.Lookback)
	if len(snap) != 40 {
		t.Fatalf("前置：DB 應有 40 根，得到 %d", len(snap))
	}
	if !row.SnapBars.Valid || row.SnapBars.Int64 != 40 {
		t.Fatalf("snap_bars = %+v", row.SnapBars)
	}
	last := snap[len(snap)-1]
	if !row.SnapLastTS.Valid || !row.SnapLastTS.Time.Equal(last.Timestamp) || !row.SnapLastTS.Time.Equal(row.LastBarTS.Time) {
		t.Fatalf("snap_last_ts = %+v（最後一根 %v、last_bar_ts %v）", row.SnapLastTS, last.Timestamp, row.LastBarTS)
	}
	rebuilt := store.Candle{
		Timestamp: row.SnapLastTS.Time, Open: row.SnapLastOpen.Float64, High: row.SnapLastHigh.Float64,
		Low: row.SnapLastLow.Float64, Close: row.SnapLastClose.Float64, Volume: row.SnapLastVolume.Int64,
	}
	prefix := snap[:len(snap)-1]
	if row.SnapPrefixFP.String != candleFingerprint(prefix) {
		t.Fatal("前段指紋應是去掉最後一根的那一段")
	}
	if candleFingerprint(append(append([]store.Candle(nil), prefix...), rebuilt)) != row.Fingerprint.String {
		t.Fatal("前段＋存證的最後一根，重算的指紋應等於存下的指紋")
	}
}

// 沒有注入 candles：指紋與存證欄位都空、一律評估，引擎退回自己讀。
func TestIntradaySnapshotUnavailableFallsBackToEngineRead(t *testing.T) {
	h := newIntradayHarness(t, flatSource("A", tpe(9, 4), 40), []string{"A"})
	h.s.SetIntradayEvidence(h.evidence, nil)

	h.s.runIntradayRound(tpe(9, 5))

	row := h.rows(t, h.lastJob(t, "intraday").ID)["A"]
	if row.Fingerprint.Valid || row.SnapBars.Valid || row.SnapLastTS.Valid || row.SnapPrefixFP.Valid || row.SnapLastClose.Valid {
		t.Fatalf("讀不到快照時存證欄位應全空，得到 %+v", row)
	}
	if n := h.candles.signalReads.Load(); n != 1 {
		t.Fatalf("引擎應自己讀 1 次，得到 %d", n)
	}
	if n := h.inds.upserts.Load(); n != 1 {
		t.Fatalf("應照樣評估 1 次，得到 %d", n)
	}
}

// 兩個「最後一根」不同：上游這一輪只回到 09:15、DB 已有上一輪寫的 09:28。
// last_bar_ts 是 09:15、snap_last_ts 是 09:28；Withhold 照 09:15 判（09:31 − 09:15 > 10 分鐘 → 扣住），
// 引擎評估的是到 09:28 的快照。若 Withhold 改看快照（只落後 3 分鐘），就會送出。
func TestIntradayWithholdUsesUpstreamLastBarNotSnapshot(t *testing.T) {
	full := breakout1m("2330", tpe(9, 28))
	var partial []store.Candle
	for _, c := range full {
		if !c.Timestamp.After(tpe(9, 15)) {
			partial = append(partial, c)
		}
	}
	src := &scriptSource{batch: 10, respond: func(context.Context, int, []string) (map[string][]market.Candle, error) {
		return map[string][]market.Candle{"2330": toMarket(partial)}, nil
	}}
	h := newIntradayHarness(t, src, []string{"2330"})
	seed(t, h.real, full) // 上一輪寫進去的
	h.s.intradayClockFunc = func() time.Time { return tpe(9, 31) }
	var broadcast int
	h.eng.BroadcastFn = func(string, *store.Signal) { broadcast++ }

	h.s.runIntradayRound(tpe(9, 30))

	row := h.rows(t, h.lastJob(t, "intraday").ID)["2330"]
	if !row.LastBarTS.Time.Equal(tpe(9, 15)) || !row.SnapLastTS.Time.Equal(tpe(9, 28)) {
		t.Fatalf("last_bar_ts=%v snap_last_ts=%v，應分別是 09:15 與 09:28", row.LastBarTS.Time, row.SnapLastTS.Time)
	}
	if got := h.inds.snaps[len(h.inds.snaps)-1].Timestamp; !got.Equal(tpe(9, 28)) {
		t.Fatalf("引擎應評估到 09:28 的快照，指標時間 %v", got)
	}
	if row.EvalStatus.String != store.IntradayEvalWithheldStale || broadcast != 0 {
		t.Fatalf("Withhold 應看上游的最後一根（09:15）而扣住：eval_status=%q、推播 %d", row.EvalStatus.String, broadcast)
	}
}

// ── 持鎖紀錄與標的全集的 log ─────────────────────────────────────────

type lockLog struct {
	msg      string
	instance string
	runID    uint64
	held     bool // 記這一則的時候鎖是不是被持有
	symbols  []string
}

// observeLockLogs 換掉 s.log，回傳一個收集函式：依序列出持鎖與標的全集的 log（記的當下鎖有沒有被持有、實例、run_id、標的）。
func observeLockLogs(t *testing.T, s *Scheduler) func() []lockLog {
	t.Helper()
	core, logs := observer.New(zapcore.InfoLevel)
	var held []bool
	hook := zap.Hooks(func(e zapcore.Entry) error {
		if isLockLog(e.Message) {
			held = append(held, len(s.intradayLock) == 1)
		}
		return nil
	})
	s.log = zap.New(core, hook)
	return func() []lockLog {
		var out []lockLog
		for _, e := range logs.All() {
			if !isLockLog(e.Message) {
				continue
			}
			l := lockLog{msg: e.Message, held: held[len(out)]}
			f := e.ContextMap()
			l.instance, _ = f["scheduler_instance"].(string)
			l.runID, _ = f["run_id"].(uint64)
			if v, ok := f["symbols"].([]interface{}); ok {
				for _, x := range v {
					l.symbols = append(l.symbols, x.(string))
				}
			}
			out = append(out, l)
		}
		return out
	}
}

func isLockLog(msg string) bool {
	switch msg {
	case "intraday round started", "intraday round finished", "intraday round symbols":
		return true
	}
	return false
}

// 盤中一輪：拿到鎖之後記 started、讀完自選清單記 symbols、釋放鎖之前記 finished；三則都帶同一個實例識別碼。
func TestIntradayRoundLockLogs(t *testing.T) {
	h := newIntradayHarness(t, flatSource("B", tpe(9, 4), 40), []string{"B", "A"})
	obs := observeLockLogs(t, h.s)

	h.s.runIntradayRound(tpe(9, 5))

	got := obs()
	if len(got) != 3 || got[0].msg != "intraday round started" || got[1].msg != "intraday round symbols" || got[2].msg != "intraday round finished" {
		t.Fatalf("持鎖 log 的順序 = %+v", got)
	}
	for _, l := range got {
		if !l.held {
			t.Fatalf("%q 應在持有鎖的期間記", l.msg)
		}
		if l.instance == "" || l.instance != h.s.instance {
			t.Fatalf("%q 的 scheduler_instance = %q，應是 %q", l.msg, l.instance, h.s.instance)
		}
	}
	if s := got[1].symbols; len(s) != 2 || s[0] != "A" || s[1] != "B" {
		t.Fatalf("標的全集應依代號排序、完整列出，得到 %v", s)
	}
	if len(h.s.intradayLock) != 0 {
		t.Fatal("一輪結束後應釋放鎖")
	}
}

// 建不了 job_runs（run_id 0）：照樣記三則持鎖與標的 log——整輪的存證都沒有時，它們是唯一的證據。
func TestIntradayRoundLockLogsWithoutRun(t *testing.T) {
	h := newIntradayHarness(t, flatSource("A", tpe(9, 4), 40), []string{"A"})
	h.s.jobRuns = failingStartJobRuns{h.jobRuns}
	obs := observeLockLogs(t, h.s)

	h.s.runIntradayRound(tpe(9, 5))

	got := obs()
	if len(got) != 3 {
		t.Fatalf("run_id 0 時仍應記三則，得到 %+v", got)
	}
	for _, l := range got {
		if l.runID != 0 || !l.held || l.instance != h.s.instance {
			t.Fatalf("%+v", l)
		}
	}
}

// 讀自選清單失敗：照現況⛔ 不評估，也⛔ 不記標的全集；started／finished 照記。
func TestIntradayRoundLockLogsWatchlistFailure(t *testing.T) {
	h := newIntradayHarness(t, flatSource("A", tpe(9, 4), 40), nil)
	h.s.watchlist = &schedulerWatchlistStub{err: errors.New("db down")}
	obs := observeLockLogs(t, h.s)

	h.s.runIntradayRound(tpe(9, 5))

	got := obs()
	if len(got) != 2 || got[0].msg != "intraday round started" || got[1].msg != "intraday round finished" {
		t.Fatalf("讀自選清單失敗時只記 started／finished，得到 %+v", got)
	}
}

// 手動補抓也記持鎖紀錄（它的拿鎖時刻是缺漏的盤中輪次送出時間的上界證據）。
func TestIntradayRefillLockLogs(t *testing.T) {
	h := newIntradayHarness(t, flatSource("A", tpe(9, 4), 3), []string{"A"})
	obs := observeLockLogs(t, h.s)

	if _, err := h.s.RunIntradayRefill(context.Background(), nil); err != nil {
		t.Fatal(err)
	}

	got := obs()
	if len(got) != 2 || got[0].msg != "intraday round started" || got[1].msg != "intraday round finished" {
		t.Fatalf("補抓的持鎖 log = %+v", got)
	}
	for _, l := range got {
		if !l.held || l.instance != h.s.instance {
			t.Fatalf("%+v", l)
		}
	}
}

// 兩個 Scheduler 實例的識別碼不同（鎖只在同一個實例內互斥）。
func TestSchedulerInstanceDiffers(t *testing.T) {
	a := newIntradayHarness(t, nil, nil).s.instance
	b := newIntradayHarness(t, nil, nil).s.instance
	if a == "" || b == "" || a == b {
		t.Fatalf("實例識別碼應各自不同：%q %q", a, b)
	}
}
