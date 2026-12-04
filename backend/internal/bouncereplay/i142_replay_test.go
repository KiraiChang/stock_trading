package bouncereplay

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/trading/backend/internal/signal"
)

// I-142：逐輪重播的 DB 路徑對帳改成「候選窗口內、身分鍵相同的列」（docs/plans/i142-daily-close-stale-candle-and-dedup.md 第三節「重播的對帳」）。
// 合成資料：2330 每 15 分鐘（09:00、09:15、09:30…）觸發一次 SUPPORT_BOUNCE／WATCH，支撐 100。
// 這幾個案例只斷言 DB 路徑（GroupReason 有沒有「DB 判重歷史不同」「另有相關寫入」）：外部訊號的來源不明，
// 既有的保留鎖檢查仍可能把整輪標成未確認，那是另一個判定（複審 P3-3）。

func bounceRow(id uint64, ts, created time.Time) LiveSignal {
	return LiveSignal{ID: id, Symbol: "2330", SignalType: "SUPPORT_BOUNCE", Direction: "WATCH", Price: 104, Volume: 1000,
		Support: 100, Strength: 1, TS: ts, CreatedAt: created}
}

// 1. 第 21 筆是有效阻擋列：09:06 有一筆同身分的列，之後還有 20 筆更新的其他訊號——舊的「最近 20 筆」看不到它，
// 時間窗看得到。live（同一個引擎）與重播都在 09:15 擋下，DB 路徑一致。
func TestReplayDBPathSees21stRowBlocker(t *testing.T) {
	blocker := bounceRow(900, base.Add(6*time.Minute), base.Add(6*time.Minute+30*time.Second))
	extras := []LiveSignal{blocker}
	for i := 0; i < 20; i++ {
		extras = append(extras, LiveSignal{ID: uint64(901 + i), Symbol: "2330", SignalType: "VOLUME_SPIKE", Direction: "WATCH",
			Price: 104, Volume: 5000, Strength: 1, TS: base.Add(7*time.Minute + time.Duration(i)*10*time.Second),
			CreatedAt: base.Add(11 * time.Minute)})
	}
	in := simulateLiveWith(t, []string{"2330"}, 6, fixedTiming, extras)

	// 前提：在 live 的歷史裡，blocker 依 ts 由新到舊排第 21 筆以後（原本的最近 20 筆看不到）。
	var hist []LiveSignal
	for _, s := range in.Signals {
		if s.Symbol == "2330" && s.CreatedAt.Before(base.Add(15*time.Minute)) {
			hist = append(hist, s)
		}
	}
	sort.SliceStable(hist, func(i, j int) bool { return hist[i].TS.After(hist[j].TS) })
	pos := -1
	for i, s := range hist {
		if s.ID == blocker.ID {
			pos = i
		}
	}
	if pos < 20 {
		t.Fatalf("前提：blocker 要在最近 20 筆之外，得到第 %d 筆", pos+1)
	}
	for _, e := range in.Evals {
		if e.RunID == 103 && e.EvalStatus != "signal_suppressed" {
			t.Fatalf("前提：live 在 09:15 要被時間窗擋下，得到 %s", e.EvalStatus)
		}
	}

	r := replay(t, in)
	x := find(t, r, 103, "2330")
	if x.A.Status != "signal_suppressed" || x.A.SuppressedBy != string(signal.SuppressedByDB) {
		t.Fatalf("重播 A 要被 DB 判重擋下：%s %s", x.A.Status, x.A.SuppressedBy)
	}
	if strings.Contains(x.GroupReason, "DB 判重歷史不同") {
		t.Fatalf("DB 路徑要一致：%s", x.GroupReason)
	}
}

// 2. 只有無關類型不同：重播庫多一筆 BREAKOUT（或身分鍵不同的 SUPPORT_BOUNCE），⛔ 不是 live 的送出（⛔ 不碰保留鎖檢查）
// → DB 路徑一致、整輪仍可對帳。對照：多一筆**同身分**的列 → DB 判重歷史不同。
func TestReplayDBPathIgnoresUnrelatedRows(t *testing.T) {
	cases := []struct {
		name      string
		row       LiveSignal
		diverged  bool
		reconcile bool
	}{
		{"BREAKOUT", LiveSignal{ID: 950, Symbol: "2330", SignalType: "BREAKOUT", Direction: "BUY", Price: 106, Resistance: 105,
			Strength: 1, TS: base.Add(14 * time.Minute), CreatedAt: base.Add(-time.Hour)}, false, true},
		{"不同支撐的 SUPPORT_BOUNCE", LiveSignal{ID: 951, Symbol: "2330", SignalType: "SUPPORT_BOUNCE", Direction: "WATCH", Price: 104,
			Support: 101, Strength: 1, TS: base.Add(14 * time.Minute), CreatedAt: base.Add(-time.Hour)}, false, true},
		{"同身分的 SUPPORT_BOUNCE（對照）", bounceRow(952, base.Add(14*time.Minute), base.Add(-time.Hour)), true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := simulateLive(t, []string{"2330"}, 6, fixedTiming)
			dbA := sqliteDB(t)
			if err := insertRaw(context.Background(), dbA, c.row); err != nil { // 只寫進重播庫
				t.Fatal(err)
			}
			r := NewRunner(in, dbA, sqliteDB(t), zap.NewNop())
			if err := r.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			x := find(t, r, 103, "2330")
			if got := strings.Contains(x.GroupReason, "DB 判重歷史不同"); got != c.diverged {
				t.Fatalf("DB 判重歷史不同=%v，要 %v：%s %s", got, c.diverged, x.Group, x.GroupReason)
			}
			if c.reconcile && (x.Group != GroupReconcilable || x.AMatch != MatchOK) {
				t.Fatalf("無關的列⛔ 不讓整輪離開可對帳樣本：%s %s（%s）%s", x.Group, x.AMatch, x.MatchDetail, x.GroupReason)
			}
		})
	}
}

// 3. 併發寫入：live 在 09:15 判重之後、eval_at 之前寫入一筆。同一個身分鍵、ts 在候選窗口內 → 歷史未確認（「另有相關寫入」）；
// 只寫入無關類型 → ⛔ 不因 DB 路徑而未確認。
func TestReplayConcurrentWritesOnlyRelevantUnconfirm(t *testing.T) {
	dataAt := base.Add(15*time.Minute + 200*time.Millisecond) // run 103 的 data_at（fixedTiming）
	written := dataAt.Add(150 * time.Millisecond)             // live 判重（data_at＋100ms）之後、eval_at（data_at＋300ms）之前
	cases := []struct {
		name     string
		row      LiveSignal
		relevant bool
	}{
		{"同身分、窗口內", bounceRow(960, base.Add(12*time.Minute), written), true},
		{"無關類型", LiveSignal{ID: 961, Symbol: "2330", SignalType: "BREAKOUT", Direction: "BUY", Price: 106, Resistance: 105,
			Strength: 1, TS: base.Add(12 * time.Minute), CreatedAt: written}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := simulateLiveWith(t, []string{"2330"}, 6, fixedTiming, []LiveSignal{c.row})
			for _, e := range in.Evals {
				if e.RunID == 103 && e.EvalStatus != "signal_sent" {
					t.Fatalf("前提：live 判重時還看不到那一筆，要送出：%s", e.EvalStatus)
				}
			}
			r := replay(t, in)
			x := find(t, r, 103, "2330")
			if got := strings.Contains(x.GroupReason, "另有相關寫入"); got != c.relevant {
				t.Fatalf("另有相關寫入=%v，要 %v：%s %s", got, c.relevant, x.Group, x.GroupReason)
			}
			if c.relevant && x.Group == GroupReconcilable {
				t.Fatal("相關的併發寫入要讓這一輪離開可對帳樣本")
			}
		})
	}
}

// 4. created_at 落盤截到整秒（I-140 起由程式寫入）：live 在 data_at＝09:15:00.200 之後送出的那一筆落盤成 09:15:00，比 data_at 早。
// 配對的下界要用 data_at 截到整秒，否則那一筆被當成外部訊號注入、用同一根 K 棒擋掉重播自己的候選（實作審查 P2-1）。
func TestReplayPairsTruncatedCreatedAt(t *testing.T) {
	in := simulateLive(t, []string{"2330", "0050"}, 12, fixedTiming)
	for i := range in.Signals {
		in.Signals[i].CreatedAt = in.Signals[i].CreatedAt.Truncate(time.Second) // 跟 repo 的 Insert 一樣
	}
	for _, s := range in.Signals {
		if !s.CreatedAt.Before(s.TS.Add(200 * time.Millisecond)) { // data_at＝最後一根＋200ms（fixedTiming）
			t.Fatalf("前提：落盤時間要早於 data_at：%v", s.CreatedAt)
		}
	}
	r := replay(t, in)
	for _, s := range in.Signals {
		if r.attr.origin[s.ID] != OriginIntraday {
			t.Fatalf("截到整秒的送出要配對回那一次評估：id %d origin %s", s.ID, r.attr.origin[s.ID])
		}
	}
	for _, x := range r.Records {
		if x.Group != GroupReconcilable || x.AMatch != MatchOK {
			t.Fatalf("要全部可對帳、一致：run %d %s group=%s（%s）match=%s（%s）", x.RunID, x.Symbol, x.Group, x.GroupReason, x.AMatch, x.MatchDetail)
		}
	}
}

// 5. 整秒容差只給整秒落盤的列（I-142 複審 P2）：
//   - 有小數秒的舊列：data_at（.200）之前 .100 寫入的同檔、同一根 K 棒的列⛔ 不能被認領，本輪 .300 的那一筆照常唯一配對；
//   - 整秒落盤、同一秒真的有兩筆候選：兩筆都改列來源不明（⛔ 不猜）；
//   - signal_persist_failed 的評估⛔ 沒有落盤的列，⛔ 不能認領同一秒的手動訊號；
//   - 寫入和入列同時失敗（eval_cause 只留排序第一的 queue_failed）：存證⛔ 不能證明有沒有落盤，
//     唯一配對到的那一筆改列來源不明、⛔ 不認領，重播把它當外部注入、這一輪進未確認（I-142 複審 P2）。
func TestAttributeWholeSecondToleranceOnlyForTruncatedRows(t *testing.T) {
	run103 := func(in *Input) (Eval, LiveSignal) { // 回值（⛔ 不回指標：之後 withExtras 會重排 in.Signals）
		var e Eval
		for _, x := range in.Evals {
			if x.RunID == 103 && x.Symbol == "2330" {
				e = x
			}
		}
		for i := range in.Signals {
			if in.Signals[i].TS.Equal(e.LastBarTS) {
				return e, in.Signals[i]
			}
		}
		t.Fatal("前提：run 103 要有送出")
		return e, LiveSignal{}
	}
	t.Run("小數秒的舊列：data_at 之前寫入的⛔ 不認領", func(t *testing.T) {
		in := simulateLive(t, []string{"2330"}, 6, fixedTiming)
		e, own := run103(in)
		if own.CreatedAt.Nanosecond() == 0 || !own.CreatedAt.After(e.DataAt) {
			t.Fatalf("前提：本輪的列有小數秒、晚於 data_at：%v", own.CreatedAt)
		}
		earlier := bounceRow(980, e.LastBarTS, e.DataAt.Add(-100*time.Millisecond)) // .100
		withExtras(in, []LiveSignal{earlier})
		a := attribute(in)
		if a.origin[own.ID] != OriginIntraday || a.origin[earlier.ID] == OriginIntraday {
			t.Fatalf("本輪 .300 唯一配對、.100 ⛔ 不認領：own=%s earlier=%s", a.origin[own.ID], a.origin[earlier.ID])
		}
	})
	t.Run("整秒落盤、同一秒有兩筆：都改列來源不明", func(t *testing.T) {
		in := simulateLive(t, []string{"2330"}, 6, fixedTiming)
		for i := range in.Signals {
			in.Signals[i].CreatedAt = in.Signals[i].CreatedAt.Truncate(time.Second)
		}
		e, own := run103(in)
		other := bounceRow(981, e.LastBarTS, e.DataAt.Truncate(time.Second))
		withExtras(in, []LiveSignal{other})
		a := attribute(in)
		if a.origin[own.ID] != OriginUnknown || a.origin[other.ID] != OriginUnknown {
			t.Fatalf("兩筆候選都要來源不明：own=%s other=%s", a.origin[own.ID], a.origin[other.ID])
		}
	})
	t.Run("signal_persist_failed 的評估⛔ 不認領同一秒的手動訊號", func(t *testing.T) {
		in := simulateLive(t, []string{"2330"}, 6, fixedTiming)
		e, own := run103(in)
		var kept []LiveSignal
		for _, s := range in.Signals {
			if s.ID != own.ID { // 寫入失敗：這一輪的送出⛔ 沒有落盤
				kept = append(kept, s)
			}
		}
		in.Signals = kept
		for i := range in.Evals {
			if in.Evals[i].RunID == 103 {
				in.Evals[i].EvalStatus, in.Evals[i].EvalCause = "degraded", string(signal.StageSignalPersistFailed)
			}
		}
		manual := bounceRow(982, e.LastBarTS, e.DataAt.Truncate(time.Second)) // 同一秒、整秒落盤的手動 1 分 K
		withExtras(in, []LiveSignal{manual})
		if a := attribute(in); a.origin[manual.ID] == OriginIntraday {
			t.Fatal("寫入失敗的評估沒有落盤，⛔ 不能認領手動訊號")
		}
	})
	for _, cause := range []signal.Stage{signal.StageQueueFailed, signal.StageDedupDegraded} {
		t.Run("degraded（"+string(cause)+"）⛔ 不能證明落盤：配對到的改列來源不明", func(t *testing.T) {
			in := simulateLive(t, []string{"2330"}, 6, fixedTiming)
			e, own := run103(in)
			// 寫入和入列同時失敗：這一輪⛔ 沒有落盤，存證卻只留排序第一的階段。
			var kept []LiveSignal
			for _, s := range in.Signals {
				if s.ID != own.ID {
					kept = append(kept, s)
				}
			}
			in.Signals = kept
			for i := range in.Evals {
				if in.Evals[i].RunID == 103 && in.Evals[i].Symbol == "2330" {
					in.Evals[i].EvalStatus, in.Evals[i].EvalCause = "degraded", string(cause)
				}
			}
			manual := bounceRow(983, e.LastBarTS, e.DataAt.Truncate(time.Second)) // 同一秒、整秒落盤的手動 1 分 K
			withExtras(in, []LiveSignal{manual})
			a := attribute(in)
			if a.origin[manual.ID] != OriginUnknown || a.byEval[e.key()] != nil {
				t.Fatalf("⛔ 不認領、改列來源不明：origin=%s byEval=%v", a.origin[manual.ID], a.byEval[e.key()])
			}
			noted := false
			for _, n := range a.notes {
				noted = noted || (strings.Contains(n, "id 983") && strings.Contains(n, "不能證明"))
			}
			if !noted {
				t.Fatalf("要列出「存證不能證明落盤」：%v", a.notes)
			}
			r := replay(t, in)
			x := find(t, r, 103, "2330")
			if x.Group == GroupReconcilable {
				t.Fatalf("來源不明的那一筆注入成外部，這一輪⛔ 不能留在可對帳樣本：%s（%s）", x.Group, x.GroupReason)
			}
			// 真的有注入成外部歷史（⛔ 不只靠分群過關——複審 P3）：同一根 K 棒、同一個身分鍵的手動訊號在 DB 層擋下 A 的候選。
			if x.A.Status != "signal_suppressed" || x.A.SuppressedBy != string(signal.SuppressedByDB) {
				t.Fatalf("A 要被注入的手動訊號從 DB 判重擋下：%s %s", x.A.Status, x.A.SuppressedBy)
			}
		})
	}
}
