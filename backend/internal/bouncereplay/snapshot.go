package bouncereplay

import (
	"fmt"
	"sort"

	"github.com/trading/backend/internal/scheduler"
	"github.com/trading/backend/internal/store"
)

// 輸入的重建結果（T-091 計畫書 3.3）。「精確輪次」＝ReconExact 與 ReconLegacyMatch。
const (
	ReconExact         = "exact"          // 有存證：前段（最終值）＋存證的最後一根，前段與整份指紋都相符
	ReconLegacyMatch   = "legacy_match"   // ⛔ 沒有存證，但最終值的指紋跟 live 相同（輸入本來就一樣）
	ReconPrefixRevised = "prefix_revised" // 有存證、根數夠，但前段指紋不符：較早的 K 棒被事後修訂
	ReconWarmupShort   = "warmup_short"   // 有存證，但最終 1 分 K 在 snap_last_ts 之前取不到 snap_bars − 1 根
	ReconNoEvidence    = "no_evidence"    // ⛔ 沒有存證、指紋也不同
)

var reconReasons = map[string]string{
	ReconPrefixRevised: "前段被修訂",
	ReconWarmupShort:   "暖身不足",
	ReconNoEvidence:    "輸入指紋不同（沒有存證）",
}

func isExact(recon string) bool { return recon == ReconExact || recon == ReconLegacyMatch }

// ErrReconMismatch 是「前段指紋相符、整份指紋卻不符」：存證與指紋⛔ 不可能同時正確，是程式錯誤——⛔ 不歸類、停下。
type ErrReconMismatch struct {
	RunID  uint64
	Symbol string
}

func (e ErrReconMismatch) Error() string {
	return fmt.Sprintf("run %d %s：前段指紋相符、整份指紋卻不符（重建不符，程式錯誤）", e.RunID, e.Symbol)
}

// reconstruct 依存證重建這一次評估的輸入（依時間升冪，最多 Lookback 根），回傳分類。
// all 是這一檔匯出的最終 1 分 K（依時間升冪）。重建不了的類別仍回「盡量接近的輸入」（前段的最終值＋存證的最後一根），
// 讓重播的 A、B 狀態能往下走；它們是不是精確輪次由分類決定。
func reconstruct(all []store.Candle, e Eval) ([]store.Candle, string, error) {
	if e.Snap == nil {
		cs := latestUpTo(all, e.LastBarTS, Lookback)
		if e.Fingerprint != "" && scheduler.CandleFingerprint(cs) == e.Fingerprint {
			return cs, ReconLegacyMatch, nil
		}
		return cs, ReconNoEvidence, nil
	}
	lastTS := e.Snap.Last.Timestamp
	end := sort.Search(len(all), func(i int) bool { return !all[i].Timestamp.Before(lastTS) })
	need := e.Snap.Bars - 1
	start := end - need
	if start < 0 {
		start = 0
	}
	last := e.Snap.Last
	last.Symbol, last.Timeframe = e.Symbol, Timeframe
	input := append(append([]store.Candle(nil), all[start:end]...), last)
	switch {
	case end-start < need:
		return input, ReconWarmupShort, nil
	case scheduler.CandleFingerprint(input[:len(input)-1]) != e.Snap.PrefixFP:
		return input, ReconPrefixRevised, nil
	case scheduler.CandleFingerprint(input) != e.Fingerprint:
		return nil, "", ErrReconMismatch{e.RunID, e.Symbol}
	}
	return input, ReconExact, nil
}
