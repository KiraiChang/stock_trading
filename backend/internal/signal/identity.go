package signal

import (
	"math"
	"strconv"
	"strings"

	"github.com/trading/backend/internal/store"
)

// identityPriceDecimals 是身分鍵的價位小數位數：跟 signals.support／resistance 的 DECIMAL(10,2) 相同（I-142）。
//
// 原本是 1e-6：DB 讀回只剩兩位小數，候選卻是六位，支撐沒漂移也比不到（DB 判重形同失效，只剩 15 分鐘的保留鎖）。
const identityPriceDecimals = 2

// canonicalPrice 把浮點價位定成穩定字串（兩位小數）。DB 判重與保留鎖（本機、Redis）**共用這一個定義**。
//
// 規則：strconv.FormatFloat(f, 'f', 2, 64)——依浮點的精確值取最近，剛好一半時取偶數。
// ⛔ 不用 math.Round(f*100)/100（2.675*100 是 267.49999…，跟其他捨入方式在邊界上分歧）。
// 寫入 signals 之前，引擎先用 quantizePrice（同一個規則）把 support／resistance 定值，DB 存到的就是這個值，
// ⛔ 不再交給 DB 的捨入（docs/signal-spec.md「訊號去重」）。
func canonicalPrice(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "nan"
	}
	return strconv.FormatFloat(f, 'f', identityPriceDecimals, 64)
}

// quantizePrice 把價位定成跟 canonicalPrice 相同的兩位小數（NaN／Inf 原樣回傳）。
func quantizePrice(f float64) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return f
	}
	v, err := strconv.ParseFloat(canonicalPrice(f), 64)
	if err != nil {
		return f
	}
	return v
}

// signalIdentityKey 產生訊號的身分字串。
//
// 取用的價位欄位依型別而定，與原本 sameSignalIdentity 的 switch 一致：
//
//	BREAKOUT                   → Resistance
//	BREAKDOWN / SUPPORT_BOUNCE → Support
//	其餘                        → 不帶價位
func signalIdentityKey(sig *store.Signal) string {
	if sig == nil {
		return ""
	}
	parts := []string{sig.Symbol, sig.SignalType, sig.Direction}
	switch sig.SignalType {
	case "BREAKOUT":
		parts = append(parts, canonicalPrice(sig.Resistance))
	case "BREAKDOWN", "SUPPORT_BOUNCE":
		parts = append(parts, canonicalPrice(sig.Support))
	}
	return strings.Join(parts, "|")
}

// PriceKeyIdentity 是 A 規則的身分鍵（DB 判重與保留鎖共用，見 signalIdentityKey）。給 I-140 的離線重播用同一個定義對帳（I-142）。
func PriceKeyIdentity(sig *store.Signal) string { return signalIdentityKey(sig) }

// signalIdentityKeyOf 是 store.Signal（值）版本，給 DB 判重比對用。
func signalIdentityKeyOf(sig store.Signal) string {
	return signalIdentityKey(&sig)
}

// emissionKey 是 Redis 與 local map 共用的 key。
func emissionKey(identity string) string {
	return "signal:emitted:" + identity
}

// intradayBounceTimeframe 是 B 規則適用的時間框架（I-140）：盤中評估用的 1 分 K。
const intradayBounceTimeframe = "1m"

// intradayBounceKey 是 B 規則（盤中 1 分 K 的 SUPPORT_BOUNCE，同一檔 15 分鐘只提醒一次）的身分鍵。
//
// **⛔ 不帶價位**——B 的取捨就是「15 分鐘內碰到不同支撐也只提醒一次」。帶 `tf=` 讓它跟 A 的價位鍵
// （`symbol|SUPPORT_BOUNCE|WATCH|價位`）字串格式不同，⛔ 不會互相碰撞；日 K 的 SUPPORT_BOUNCE 仍用 A 的鍵。
func intradayBounceKey(sig *store.Signal) string {
	return strings.Join([]string{sig.Symbol, sig.SignalType, sig.Direction, "tf=" + intradayBounceTimeframe}, "|")
}
