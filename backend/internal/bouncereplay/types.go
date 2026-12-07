// Package bouncereplay 是 I-140 的 A／B 離線重播（docs/plans/i140-intraday-bounce-dedup.md 第 7.3 節）。
//
// ⛔ 只在 dev 使用：⛔ 不掛進 scheduler、⛔ 不在 production 的執行路徑上（Dockerfile 只 build cmd/server）。
// 只連隔離的 dev PostgreSQL（cmd/bouncereplay 檢查資料庫名稱）。
//
// 流程：依 live 實際評估的（輪次、檔）、照 eval_at 的順序，把 K 棒放到那一輪的最後一根、時鐘設成 eval_at，
// 用同一個 signal.Engine 分別跑 A（價位鍵）與 B（同一檔 15 分鐘），A 的結果再跟 live 逐筆對帳、分群。
package bouncereplay

import (
	"time"

	"github.com/trading/backend/internal/store"
)

const (
	// Timeframe 是盤中評估的時間框架。
	Timeframe = "1m"
	// Cooldown 是兩種規則共用的冷卻（跟 signal 套件的 signalCooldown 相同）。
	Cooldown = 15 * time.Minute
	// StaleAfter 跟 scheduler.IntradayStaleAfter 相同：data_at − last_bar_ts 超過它就 Withhold。
	StaleAfter = 10 * time.Minute
	// Lookback 是評估實際會讀的 K 棒根數（indicator.Lookback）。
	Lookback = 120
	// BoundaryWindow 是時鐘邊界的篩選寬度（只用來篩選，見 explainClockBoundary）。
	BoundaryWindow = time.Second
	// lockMargin 是「前 15 分鐘內的 live 送出」的保守邊界（live 的保留時刻與 created_at 相差毫秒級）。
	lockMargin = 2 * time.Second
)

// Eval 是 live 一次實際的盤中評估（intraday_symbol_runs 的一列，eval_status ⛔ 不是 not_evaluated）。
type Eval struct {
	RunID       uint64
	Symbol      string
	DataAt      time.Time
	EvalAt      time.Time
	LastBarTS   time.Time
	Fingerprint string
	EvalStatus  string
	EvalCause   string
	// Snap 是 T-091 的輸入快照存證（最後一根、根數、前段指紋）；nil＝沒有存證（T-091 之前的列、讀不到快照）。
	Snap *Snapshot
}

func (e Eval) key() evalKey { return evalKey{e.RunID, e.Symbol} }

// CandTS 是這一次評估的候選 K 棒時間＝引擎評估的那份快照的最後一根（T-091）。有存證時用 snap_last_ts；
// 沒有存證時照舊用 last_bar_ts。⚠️ Withhold ⛔ 不用它（看 last_bar_ts，見 withhold）。
func (e Eval) CandTS() time.Time {
	if e.Snap != nil {
		return e.Snap.Last.Timestamp
	}
	return e.LastBarTS
}

// Snapshot 是 intraday_symbol_runs 的快照欄位（T-091）。
type Snapshot struct {
	Bars     int
	Last     store.Candle // 只有 Timestamp 與 OHLCV
	PrefixFP string
}

type evalKey struct {
	runID  uint64
	symbol string
}

// LiveSignal 是 live signals 的一列。
type LiveSignal struct {
	ID         uint64           `db:"id"`
	Symbol     string           `db:"symbol"`
	SignalType string           `db:"signal_type"`
	Direction  string           `db:"direction"`
	Price      float64          `db:"price"`
	Volume     int64            `db:"volume"`
	VolRatio   float64          `db:"vol_ratio"`
	Resistance float64          `db:"resistance"`
	Support    float64          `db:"support"`
	Trend      string           `db:"trend"`
	Note       string           `db:"note"`
	Strength   float64          `db:"strength"`
	ChipSignal store.NullString `db:"chip_signal"`
	TS         time.Time        `db:"ts"`
	CreatedAt  time.Time        `db:"created_at"`
}

// asSignal 轉成 store.Signal（判重比對用的欄位：身分鍵、ts、created_at）。
func (s LiveSignal) asSignal() store.Signal {
	return store.Signal{ID: s.ID, Symbol: s.Symbol, SignalType: s.SignalType, Direction: s.Direction, Price: s.Price,
		Resistance: s.Resistance, Support: s.Support, Timestamp: s.TS, CreatedAt: s.CreatedAt}
}

// Input 是重播的全部輸入（由 Load 從隔離的來源庫讀出，或測試自己造）。
type Input struct {
	From, To time.Time // 窗口：data_at ∈ [From, To)
	Evals    []Eval    // 依 eval_at 排序
	Candles  map[string][]store.Candle
	Signals  []LiveSignal // 依 created_at 排序；含窗口之前的起始歷史
	// ExpectedDays 是交接的預定交易日清單（台北日期，YYYY-MM-DD）：預檢與判定都依它檢查完整性——
	// 清單上的每一天都要有評估、清單外的日期⛔ 不能出現，空清單或整個窗口沒有評估都判不通過（複審 2026-11-24）。
	ExpectedDays []string
	// Watchlist 是交接的自選清單（只有補充重播用）：每天的分母（見 FixedMembers）。
	Watchlist []WatchEntry
	// Unlisted：窗口內有 1 分 K、但不在自選清單的代號（補充重播⛔ 不納入，只列在報告）。
	Unlisted []string
	// Completeness 是分母的完整性檢查（T-091 計畫書 3.5）；重播用它的缺口記 A 未確認與 B 的起點、算最壞情況的分母。
	// nil＝沒有做（只有測試或補充重播）。
	Completeness *Completeness
}

// WatchEntry 是自選清單的一檔：added_at 用來排除當天 09:00 之後才加入的標的。
type WatchEntry struct {
	Symbol  string
	AddedAt time.Time
}

// 分群（第 7.3 節「對帳與覆蓋率」）。
const (
	GroupReconcilable = "reconcilable"
	GroupInputChanged = "input_changed"
	GroupDiverged     = "history_diverged"
	GroupUnconfirmed  = "history_unconfirmed"
)

// A 對 live 的對帳結果（只有可對帳的那一群有值）。
const (
	MatchOK            = "match"
	MatchLiveAbnormal  = "live_abnormal"  // live 的 evaluate_failed／degraded：⛔ 不算進一致率、留在分母
	MatchClockBoundary = "clock_boundary" // 已解釋的不一致（只限 A 對 live）
	MatchUnexplained   = "unexplained"    // 原因不明 → 停下
)

// Outcome 是一次重播評估的結果。
type Outcome struct {
	Status       string // 跟 scheduler 寫進 eval_status 的對應相同
	Err          string
	SuppressedBy string
	Candidate    *store.Signal
	Sent         *store.Signal
	Key          string // A 的身分鍵（保留鎖的鍵）
	// Insufficient：評估錯誤是 indicator.ErrInsufficientCandles（行情不足）。Status 仍是 evaluate_failed（跟 live 的對應相同），
	// 補充重播把它跟其他評估失敗分開統計。
	Insufficient bool
	// Persisted：引擎的 DBPersisted（訊號成功寫進重播庫的 signals）。報表的送出統計（送出數、短時間重複對數、非目標訊號的送出集合）
	// 一律以它為準；A 與 live 的逐筆對帳、Withhold 的回歸檢查仍看 Sent（有沒有產生訊號）。
	Persisted bool
	// ReadErr：重播庫的讀取失敗（B 的錨點；I-142 之後補充重播⛔ 不再預讀判重歷史）。補充重播把它算成比較不完整。
	ReadErr string
	// Stages：降級的階段（引擎的 DegradedStages，依名稱排序）。B 的異常判斷要看是哪一種降級（T-091）。
	Stages []string
}

// Record 是一次評估的完整紀錄（輸出 CSV 的一列）。
type Record struct {
	Eval
	Day         string
	Withhold    bool
	Group       string
	GroupReason string
	A, B        Outcome
	AMatch      string
	MatchDetail string
	// BAnchorSupport：B 抑制、A 送出的候選，B 當時的錨點支撐（第 7.3 節衡量口徑 3）。
	BAnchorSupport *float64
	// LiveSent 是這一列在 live 寫進 signals 的那一筆（唯一配對；沒有就是 nil）。
	LiveSent *LiveSignal
	// NonTargetDiff：非目標訊號（⛔ 不是 SUPPORT_BOUNCE）在 A、B 的結果不同（第 7.3 節衡量口徑 4）。
	// I-142 之後一律是未解釋：A 的 DB 判重⛔ 不再有「最近 20 筆」的邊界，A、B 必須完全相同。
	NonTargetDiff string
	// NonTargetAnomaly：非目標訊號的那一次評估，重播這一側有執行異常（降級、評估失敗、產生了卻沒寫入）——另列、⛔ 不算差異。
	NonTargetAnomaly string
	// Recon：輸入的重建結果（T-091；ReconExact 等）。
	Recon string
	// BAnomaly：重播 B 的異常（評估錯誤，或會改變判重與落盤結果的降級；T-091）。非空時這一筆⛔ 不進 B 可裁決。
	BAnomaly string
	// BUncertain：B 的判重狀態⛔ 不能確定跟真正的 B 相同（T-091 計畫書 3.4）。非空時這一筆⛔ 不進 B 可裁決。
	BUncertain string
}

// counted：可對帳而且 A 跟 live 一致——覆蓋率的分子與「只算可對帳」的比較範圍。
// 時鐘邊界（已解釋）與 live 評估異常⛔ 不算進分子，只留在分母（複審 2026-11-24）。
func (r Record) counted() bool { return r.Group == GroupReconcilable && r.AMatch == MatchOK }

// bDecidable：B 可裁決（T-091 計畫書 3.4）＝counted、而且 B ⛔ 沒有異常、判重狀態也確定。I-140 的 A／B 比較數字只從這個口徑取。
func (r Record) bDecidable() bool { return r.counted() && r.BAnomaly == "" && r.BUncertain == "" }
