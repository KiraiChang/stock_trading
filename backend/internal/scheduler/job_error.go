package scheduler

import (
	"fmt"
	"sort"
	"strings"

	"github.com/trading/backend/internal/joberr"
	"github.com/trading/backend/internal/market"
)

// 分類器已抽到 internal/joberr——**handler 也要用它**，讓 handler 依賴 scheduler
// 是錯的方向（原記於 issue.md I-104 的裁決，該筆已收斂）。這裡只保留別名，讓既有程式碼與
// 註解不必全部改寫。
type reasonCode = joberr.Reason

func safeJobErrorReason(err error) reasonCode { return joberr.Classify(err) }

// safeJobErrorSummary 是**整輪早退**時寫進 job_runs.error 的安全字串。
//
// ⛔ 早退路徑（watchlist 讀不到、token 等級不足…）原本直接寫 err.Error()，
// 那是分類器的旁路——同一個外洩風險換個入口而已。
func safeJobErrorSummary(stage string, err error) string { return joberr.Summary(stage, err) }

// jobFailureTally 累計一輪排程的失敗，並產出 job_runs 需要的兩個值。
//
// **為什麼要兩個集合而不是兩個計數器**：job_runs 只有一個 symbols_failed 欄位，
// 而同一檔可能同時抓取失敗與評估失敗。相加會重複計數，甚至讓 failed >= total 成立
// 而把整輪誤判成 failed。**要的是聯集。**
type jobFailureTally struct {
	fetchFailed map[string]reasonCode
	// storeFailed 是**回應拿到了、寫入失敗**的標的（T-088＋I-103）。跟 fetchFailed 分開存，
	// 摘要分開列；symbols_failed 是三類的聯集。
	storeFailed    map[string]reasonCode
	evaluateFailed map[string]reasonCode

	// degraded 是**評估成功但有降級**的 symbol，值是該檔各 stage 的**安全 reason code**。
	//
	// ⛔ **一律不進 symbols_failed**——那些 symbol 的評估其實成功了，
	// 混進去會讓 failed 同時代表兩件事。改由 finishRunDegraded 讓該輪收成 partial。
	//
	// ⚠️ **存的是 reason code 不是原始 error**：三個來源（fetchFailed / evaluateFailed /
	// stage_errors）都要走同一個分類器，原始 cause 只進 log。
	degraded map[string]map[string]reasonCode

	// evidenceFailed 是盤中逐輪存證（intraday_rounds／intraday_symbol_runs）寫失敗的次數（T-088）。
	// ⛔ 不進 symbols_failed（行情與評估本身可能都成功了），但讓該輪至少收成 partial，
	// ⛔ 不讓「整輪 success、卻缺逐檔證據」出現。
	evidenceFailed int

	// staleCandle 是 daily_close **沒有評估**的標的：最新的 1d K 棒不是今天（not_today），或一根都沒有（no_candle）（I-142）。
	// ⛔ 不進 symbols_failed、⛔ 不讓該輪收成 partial（上游晚發布是常態），只在摘要多一段 stale_candle:N。
	// 讀 K 棒的查詢**故障**⛔ 不算這裡，記 evaluateFailed（走 partial／failed）。
	staleCandle map[string]reasonCode
}

// daily_close 沒有評估的原因（I-142；摘要裡的 reason code，封閉值域）。
const (
	staleNotToday reasonCode = "not_today"
	staleNoCandle reasonCode = "no_candle"
)

func newJobFailureTally() *jobFailureTally {
	return &jobFailureTally{
		fetchFailed:    map[string]reasonCode{},
		storeFailed:    map[string]reasonCode{},
		evaluateFailed: map[string]reasonCode{},
		degraded:       map[string]map[string]reasonCode{},
		staleCandle:    map[string]reasonCode{},
	}
}

// addFetchFailure 記行情抓取／回補失敗。
func (t *jobFailureTally) addFetchFailure(symbol string, err error) {
	t.fetchFailed[symbol] = safeJobErrorReason(err)
}

// addStoreFailure 記「回應拿到了、這一檔寫入失敗」（T-088＋I-103）。
func (t *jobFailureTally) addStoreFailure(symbol string, err error) {
	t.storeFailed[symbol] = safeJobErrorReason(err)
}

// addEvidenceFailures 記盤中存證寫失敗的次數。
func (t *jobFailureTally) addEvidenceFailures(n int) {
	if n > 0 {
		t.evidenceFailed += n
	}
}

// addEvaluateFailure 記 Evaluate 的硬失敗。
//
// ⚠️ **命名是 evaluate 不是 persist**：Evaluate 的硬失敗至少有四種——持久化失敗、
// K 棒不足、DB 讀取失敗、其他。叫 persist_failed 會把「資料不足」標成「寫入失敗」，
// 摘要直接說謊。（signal 的 degraded stage 才叫 signal_persist_failed，那是第 2 段。）
func (t *jobFailureTally) addEvaluateFailure(symbol string, err error) {
	t.evaluateFailed[symbol] = safeJobErrorReason(err)
}

// addStaleCandle 記 daily_close 因為沒有當天的 K 棒而⛔ 沒有評估的標的（I-142）。
func (t *jobFailureTally) addStaleCandle(symbol string, reason reasonCode) {
	t.staleCandle[symbol] = reason
}

// staleCount 回傳沒有評估的檔數（I-142）。
func (t *jobFailureTally) staleCount() int { return len(t.staleCandle) }

// addDegraded 記一檔的降級：stage 名稱 → 原始 cause，內部轉成安全 reason code。
//
// cause 可以是 nil（例如某些降級沒有底層 error），此時 reason code 是 internal_error。
func (t *jobFailureTally) addDegraded(symbol string, stageErrs map[string]error) {
	if len(stageErrs) == 0 {
		return
	}
	reasons := make(map[string]reasonCode, len(stageErrs))
	for stage, cause := range stageErrs {
		reasons[stage] = safeJobErrorReason(cause)
	}
	t.degraded[symbol] = reasons
}

// hasDegraded 供 finishRunDegraded 判斷該輪要不要收成 partial。存證寫失敗也算（T-088）。
func (t *jobFailureTally) hasDegraded() bool { return len(t.degraded) > 0 || t.evidenceFailed > 0 }

// failedCount 回傳 |fetchFailed ∪ storeFailed ∪ evaluateFailed|。
//
// ⚠️ **為什麼是聯集不是相加**：同一檔可能既抓取（或寫入）失敗又評估失敗。相加會重複計數，
// 也可能讓 failed >= total 成立而把整輪誤判成 failed。
//
// 以前盤中的 Yahoo 批次路徑只知道「這一批失敗了幾檔」、不知道是哪幾檔，這裡要跟筆數取大者當下界；
// T-088＋I-103 之後每一條路徑都回報逐檔結果，⛔ 不再有只知筆數的情況。
func (t *jobFailureTally) failedCount() int {
	union := make(map[string]struct{}, len(t.fetchFailed)+len(t.storeFailed)+len(t.evaluateFailed))
	for _, m := range []map[string]reasonCode{t.fetchFailed, t.storeFailed, t.evaluateFailed} {
		for sym := range m {
			union[sym] = struct{}{}
		}
	}
	return len(union)
}

// summary 產生 job_runs.error 的內容。
//
// 格式：`fetch_failed:3 (…); store_failed:1 (…); evaluate_failed:2 (2454:numeric_overflow, 6182:insufficient_data); stale_candle:2 (2330:not_today, 3630:not_today); degraded:…; evidence_failed:N`
//
// stale_candle（I-142）⛔ 不是失敗：只有它時，該輪仍是 success，error 欄位帶這一段。
//
// **只含 stage、symbol 與封閉值域的 reason code**，不含任何原始錯誤文字。
// 明細以 symbol 排序，讓同一組失敗每次產生相同字串（測試與人眼比對都需要）。
func (t *jobFailureTally) summary() string {
	parts := make([]string, 0, 6)
	if n := len(t.fetchFailed); n > 0 {
		parts = append(parts, fmt.Sprintf("fetch_failed:%d (%s)", n, formatReasons(t.fetchFailed)))
	}
	if n := len(t.storeFailed); n > 0 {
		parts = append(parts, fmt.Sprintf("store_failed:%d (%s)", n, formatReasons(t.storeFailed)))
	}
	if n := len(t.evaluateFailed); n > 0 {
		parts = append(parts, fmt.Sprintf("evaluate_failed:%d (%s)", n, formatReasons(t.evaluateFailed)))
	}
	if n := len(t.staleCandle); n > 0 {
		parts = append(parts, fmt.Sprintf("stale_candle:%d (%s)", n, formatReasons(t.staleCandle)))
	}
	if n := len(t.degraded); n > 0 {
		parts = append(parts, fmt.Sprintf("degraded:%d (%s)", n, formatStageCounts(t.degraded)))
	}
	if t.evidenceFailed > 0 {
		parts = append(parts, fmt.Sprintf("evidence_failed:%d", t.evidenceFailed))
	}
	return strings.Join(parts, "; ")
}

// summaryDetailCap 限制摘要裡列出的明細筆數——job_runs.error 是 text，但整池失敗時
// 135 檔全列出來對判讀沒有幫助，也會撐爆前端那一行。數量本身已在前綴裡。
const summaryDetailCap = 10

// formatStageCounts 產出 `signal_persist_failed:2/numeric_overflow, queue_failed:1/readonly`。
//
// **同一檔可能同時帶多個 stage**，所以計的是 stage 出現次數而不是 symbol 數；
// symbol 總數已在前綴（degraded:N）裡。每個 stage 附一個**代表 reason code**
// （出現最多的那個；同票時取字典序小的，讓輸出穩定）。
func formatStageCounts(m map[string]map[string]reasonCode) string {
	counts := map[string]int{}
	reasonHits := map[string]map[reasonCode]int{}
	for _, stages := range m {
		for st, rc := range stages {
			counts[st]++
			if reasonHits[st] == nil {
				reasonHits[st] = map[reasonCode]int{}
			}
			reasonHits[st][rc]++
		}
	}
	names := make([]string, 0, len(counts))
	for st := range counts {
		names = append(names, st)
	}
	sort.Strings(names)
	items := make([]string, 0, len(names))
	for _, st := range names {
		items = append(items, fmt.Sprintf("%s:%d/%s", st, counts[st], dominantReason(reasonHits[st])))
	}
	return strings.Join(items, ", ")
}

// dominantReason 取出現最多的 reason code；同票取字典序小的以求穩定輸出。
func dominantReason(hits map[reasonCode]int) reasonCode {
	best := joberr.Internal
	bestN := -1
	codes := make([]string, 0, len(hits))
	for rc := range hits {
		codes = append(codes, string(rc))
	}
	sort.Strings(codes)
	for _, c := range codes {
		if n := hits[reasonCode(c)]; n > bestN {
			best, bestN = reasonCode(c), n
		}
	}
	return best
}

func formatReasons(m map[string]reasonCode) string {
	syms := make([]string, 0, len(m))
	for sym := range m {
		syms = append(syms, sym)
	}
	sort.Strings(syms)

	truncated := false
	if len(syms) > summaryDetailCap {
		syms = syms[:summaryDetailCap]
		truncated = true
	}
	items := make([]string, 0, len(syms)+1)
	for _, sym := range syms {
		items = append(items, fmt.Sprintf("%s:%s", sym, m[sym]))
	}
	if truncated {
		items = append(items, "...")
	}
	return strings.Join(items, ", ")
}

// formatSymbolFailures 把逐檔失敗依**階段**分組，各自產生一段
// `<stage>_failed:N (symbol:reason, …)`（原記於 docs/issue.md I-112，已收斂；現況見 docs/architecture.md）。
//
// ⚠️ **同一檔可以出現在多個階段**：`dividends` 與 `capital_reductions` 是兩個不同
// 來源（Yahoo／FinMind），彼此獨立；`upsert`／`recompute` 是 DB 失敗。
// ⛔ 只留第一筆會把後面那些獨立的原因丟掉。
//
// 明細沿用 formatReasons 的排序與 summaryDetailCap 截斷，⛔ 不另創一種格式。
// ℹ️ 去重由 `SyncPerSymbolEvents` 負責（同一個 (symbol, stage) 只回一筆），
// 所以這裡的 map 不會覆蓋掉資訊——⛔ **但別反過來依賴它**：這個 map 只是分組工具，
// 不是去重機制（2026-09-08 review：`ctxDead()` 曾讓同一檔出現兩筆 deadline，
// 當時就是靠這個 map 碰巧蓋掉的）。
func formatSymbolFailures(failures []market.SyncFailure) []string {
	if len(failures) == 0 {
		return nil
	}
	byStage := map[string]map[string]reasonCode{}
	order := []string{}
	for _, f := range failures {
		if _, ok := byStage[f.Stage]; !ok {
			byStage[f.Stage] = map[string]reasonCode{}
			order = append(order, f.Stage)
		}
		byStage[f.Stage][f.Symbol] = f.Reason
	}
	// 階段順序固定為首次出現的順序（迴圈本身就是固定順序），讓字串可重現。
	parts := make([]string, 0, len(order))
	for _, stage := range order {
		m := byStage[stage]
		parts = append(parts, fmt.Sprintf("%s_failed:%d (%s)", stage, len(m), formatReasons(m)))
	}
	return parts
}
