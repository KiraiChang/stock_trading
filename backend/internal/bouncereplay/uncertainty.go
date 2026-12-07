package bouncereplay

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/trading/backend/internal/signal"
	"github.com/trading/backend/pkg/timeutil"
)

// ── B 的判重狀態不確定（T-091 計畫書 3.4）────────────────────────────
//
// 重建不了的輪次、缺漏的輪次、可能成為 B 錨點的外部訊號，以及重播 B 自己的異常，都會讓重播 B 的判重歷史
// 跟「真正的 B」可能不同；分歧會一路往後傳（⛔ 不會在 15 分鐘後自己消失）。從起點開始，這一檔的 B 結果都⛔ 不進 B 可裁決，
// 直到兩條可能的判重歷史確定收斂：
//
//   - 收斂條件：最後一個起點之後，連續至少「15 分鐘＋lockMargin」，期間的每一次評估都是精確輪次而且能證明不會送出
//     （設了 Withhold，或重播 B 成功算出⛔ 沒有候選）。期間內任何⛔ 無法證明不會送出的評估本身就是新的起點。
//   - K 棒判重窗口關卡：非目標訊號的判重比 K 棒時間（候選 ts 往前 15 分鐘），每個起點記可能分歧的 K 棒時間上界 R；
//     收斂之後的評估還要 CandTS − 15 分鐘 ≥ R*（所有起點的 R 取最大）才算數。關卡沒過、又⛔ 無法證明不會送出的評估也是新的起點。

type bState struct {
	active   bool      // 目前不確定
	forever  bool      // ⛔ 沒有可驗證的上界：維持不確定到窗口結束
	spanFrom time.Time // 目前這段收斂期間的起點（最後一個起點的時刻）
	rStar    time.Time // 可能分歧的 K 棒時間上界的最大值
	reason   string    // 最近一個起點的原因
}

// bStart 記一個起點：at 是可能送出時間的可證明上界、r 是可能分歧的 K 棒時間上界。
func (r *Runner) bStart(sym string, at, rr time.Time, reason string) {
	st := r.bstate[sym]
	st.active = true
	if at.After(st.spanFrom) {
		st.spanFrom = at
	}
	if rr.After(st.rStar) {
		st.rStar = rr
	}
	st.reason = reason
	r.bstate[sym] = st
}

// bForever：⛔ 沒有可驗證的上界，這一檔的 B 維持不確定到窗口結束（⛔ 不從隔天或任何其他時刻起算）。
func (r *Runner) bForever(sym, reason string) {
	st := r.bstate[sym]
	st.active, st.forever, st.reason = true, true, reason
	r.bstate[sym] = st
}

// bAnomaly：重播 B 的異常。評估錯誤（行情不足除外：輸入相同時 live 也一樣不足，是確定的結果），或會改變判重與落盤結果的降級
// （dedup_degraded、signal_persist_failed，以及未列名的新階段——⛔ 不預設無害）。只影響推播的 queue_failed ⛔ 不算。
func bAnomaly(o Outcome) string {
	if o.Status == "evaluate_failed" && !o.Insufficient {
		return "B 評估失敗：" + o.Err
	}
	var bad []string
	for _, st := range o.Stages {
		if st != string(signal.StageQueueFailed) {
			bad = append(bad, st)
		}
	}
	if len(bad) > 0 {
		return "B 降級：" + strings.Join(bad, ",")
	}
	return ""
}

// provablyNoSend：這一次評估在任何一條判重歷史下都不會送出（只看輸入、⛔ 不看 eval_status）。
// 設了 Withhold（兩條歷史都停在保留鎖之前），或重播 B 成功算出⛔ 沒有候選（評估錯誤時 Candidate 是空的，⛔ 不能當證據）。
func provablyNoSend(rec *Record) bool {
	if rec.Withhold {
		return true
	}
	return rec.BAnomaly == "" && rec.B.Candidate == nil
}

// trackB 在這一次評估之後更新 B 的狀態，並標記這一筆是不是 B 狀態不確定。
//
// R*（可能分歧的 K 棒時間上界）在收斂之後⛔ 不清掉：之後行情又落後、判重窗口再伸回 R* 之前時，仍要擋下。
func (r *Runner) trackB(rec *Record) {
	e := rec.Eval
	rec.BAnomaly = bAnomaly(rec.B)
	cand := e.CandTS()
	switch {
	case !isExact(rec.Recon):
		rec.BUncertain = "非精確輪次（" + reconReasons[rec.Recon] + "）"
		rr := cand // 有存證：候選 ts 就是 snap_last_ts
		if e.Snap == nil {
			rr = e.EvalAt // ⛔ 沒有存證：live 的候選 ts 不知道，用起點時刻（K 棒時間⛔ 不會晚於送出時間）
		}
		r.bStart(e.Symbol, e.EvalAt, rr, rec.BUncertain)
		return
	case rec.BAnomaly != "":
		rec.BUncertain = rec.BAnomaly
		r.bStart(e.Symbol, e.EvalAt, cand, rec.BAnomaly)
		return
	}
	st := r.bstate[e.Symbol]
	switch {
	case st.forever:
		rec.BUncertain = "⛔ 沒有可驗證的上界（" + st.reason + "）"
		return
	case st.active && e.EvalAt.Sub(st.spanFrom) < Cooldown+lockMargin:
		rec.BUncertain = fmt.Sprintf("收斂期間未滿（起點 %s：%s）", st.spanFrom.Format(time.RFC3339), st.reason)
	case !st.rStar.IsZero() && cand.Add(-Cooldown).Before(st.rStar):
		rec.BUncertain = fmt.Sprintf("K 棒判重窗口仍包含可能分歧的紀錄（R*＝%s）", st.rStar.Format(time.RFC3339))
	default:
		if st.active {
			st.active = false
			r.bstate[e.Symbol] = st
		}
		return
	}
	if !provablyNoSend(rec) {
		// 不確定的期間內可能送出：B 在這一筆可能留下新的、可能分歧的判重紀錄——它本身就是新的起點（更新 R*、重新起算）。
		r.bStart(e.Symbol, e.EvalAt, cand, "不確定期間內可能送出（run "+fmt.Sprint(e.RunID)+"）")
	}
}

// applyGaps 套用 3.5 的缺口：缺口槽位不晚於 at 的，受影響標的照 3.4 的上界規則記成起點（或維持不確定到窗口結束）。
func (r *Runner) applyGaps(at time.Time) {
	for len(r.gaps) > 0 && !r.gaps[0].Slot.After(at) {
		g := r.gaps[0]
		r.gaps = r.gaps[1:]
		reason := fmt.Sprintf("缺漏輪次 %s（%s）", g.Slot.In(timeutil.TaipeiTZ).Format("01-02 15:04"), g.Kind)
		for _, sym := range g.Symbols {
			// A：live 在那一輪的送出會是配對不到的外部送出（沿用現有規則）；另外整段可能的保留鎖期間標成未確認。
			if g.Forever {
				r.bForever(sym, reason+"，⛔ 沒有可驗證的上界")
				r.extendUnconfirm(sym, r.in.To.AddDate(1, 0, 0), reason+"（⛔ 沒有可驗證的上界）")
				continue
			}
			r.bStart(sym, g.Bound, g.Bound, reason+"，上界 "+g.BoundBy)
			r.extendUnconfirm(sym, g.Bound.Add(Cooldown+lockMargin), reason)
		}
	}
}

func sortGaps(gs []Gap) []Gap {
	out := append([]Gap(nil), gs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Slot.Before(out[j].Slot) })
	return out
}
