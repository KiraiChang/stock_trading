package handler

import (
	"fmt"
	"net/url"
	"testing"
	"time"
)

// T-098 7.3：GET /valuation 的端對端案例（真的 SQLite store、週一到週五是交易日的判斷）。
// 時間用固定的 2026-11 日期（11-02 是週一）；寫入的 operation_created_at 照舊是現在。

var tpeZone = time.FixedZone("Asia/Taipei", 8*3600)

func tpeTime(m time.Month, d, hh, mm, ss int) time.Time {
	return time.Date(2026, m, d, hh, mm, ss, 0, tpeZone)
}

func (a *ledgerAPI) candle(symbol string, day time.Time, close string) {
	a.t.Helper()
	ts := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, tpeZone).UTC()
	if _, err := a.db.Exec(`INSERT INTO candles (symbol, timeframe, open, high, low, close, volume, amount, ts)
		VALUES (?, '1d', ?, ?, ?, ?, 1000, 0, ?)`, symbol, close, close, close, close, ts); err != nil {
		a.t.Fatal(err)
	}
}

func (a *ledgerAPI) valuation(pid int, at time.Time, extra string) (int, map[string]any) {
	a.t.Helper()
	path := fmt.Sprintf("/valuation?portfolio_id=%d&as_of=%s%s", pid, url.QueryEscape(at.Format(time.RFC3339)), extra)
	return a.do("GET", path, nil)
}

// nav 取淨值；不完整時是 nil。
func navOf(out map[string]any) any { return out["nav"] }

func (a *ledgerAPI) bodyFor(pid int, key string, extra map[string]any) map[string]any {
	b := a.body(key, extra)
	b["portfolio_id"] = pid
	return b
}

func (a *ledgerAPI) mustWrite(name, path string, body map[string]any) map[string]any {
	a.t.Helper()
	st, out := a.do("POST", path, body)
	if st != 200 && st != 201 {
		a.t.Fatalf("%s：%d %v", name, st, out)
	}
	return out
}

// 逐筆驗收案例「正常對帳」與「撤銷未交割」的淨值數字。
func TestValuationAPIReconciliation(t *testing.T) {
	a := newLedgerAPI(t, true)
	for _, d := range []int{2, 3, 4, 5, 6} {
		a.candle("2330", tpeTime(11, d, 0, 0, 0), "100")
	}
	a.mustWrite("開帳", "/cash/account", a.body("open", map[string]any{
		"amount": "10000", "effective_at": tpeTime(11, 2, 8, 30, 0).Format(time.RFC3339), "reason": "對帳單"}))
	buy := a.mustWrite("買進", "/positions/2330/transactions", a.body("b1", map[string]any{
		"event_type": "BUY", "shares": "10", "price": "100", "fee": "10", "expected_version": 0,
		"occurred_at": tpeTime(11, 2, 9, 0, 0).Format(time.RFC3339), "expected_settle_date": "2026-11-04"}))
	settle := buy["settlement"].(map[string]any)

	check := func(name string, at time.Time, wantNAV any, wantCash string) map[string]any {
		t.Helper()
		st, out := a.valuation(1, at, "")
		if st != 200 || navOf(out) != wantNAV || out["cash"] != wantCash {
			t.Fatalf("%s：%d nav=%v cash=%v：%v", name, st, out["nav"], out["cash"], out)
		}
		return out
	}
	// 成交日收盤後：現金 10,000、市值 1,000、待付 1,010 → 9,990
	out := check("成交日", tpeTime(11, 2, 14, 0, 0), "9990", "10000")
	if out["payable"] != "1010" || out["holdings_value"] != "1000" || out["complete"] != true {
		t.Fatalf("成交日的組成：%v", out)
	}
	// 13:30:00 整就用當天的收盤價、完整
	check("13:30:00 整", tpeTime(11, 2, 13, 30, 0), "9990", "10000")
	a.mustWrite("交割", fmt.Sprintf("/settlements/%d/confirm", idOf(t, settle)), a.body("s1", map[string]any{
		"expected_version": settle["version"], "effective_at": tpeTime(11, 4, 9, 0, 0).Format(time.RFC3339)}))
	// 交割前一刻仍算應付；交割後現金 8,990、淨值仍 9,990
	check("交割前", tpeTime(11, 4, 8, 59, 59), "9990", "10000")
	out = check("交割後", tpeTime(11, 4, 14, 0, 0), "9990", "8990")
	if out["payable"] != "0" {
		t.Fatalf("交割後⛔ 不再算應付：%v", out)
	}
	sell := a.mustWrite("賣出", "/positions/2330/transactions", a.body("sell", map[string]any{
		"event_type": "SELL", "shares": "4", "price": "120", "fee": "5", "tax": "1", "expected_version": 1,
		"occurred_at": tpeTime(11, 4, 10, 0, 0).Format(time.RFC3339), "expected_settle_date": "2026-11-06"}))
	// 賣出成交後：8,990 ＋ 6 股 × 100 ＋ 待收 474 ＝ 10,064
	out = check("賣出成交後", tpeTime(11, 4, 14, 0, 0), "10064", "8990")
	if out["receivable"] != "474" {
		t.Fatalf("待收：%v", out)
	}
	ss := sell["settlement"].(map[string]any)
	a.mustWrite("賣出交割", fmt.Sprintf("/settlements/%d/confirm", idOf(t, ss)), a.body("s2", map[string]any{
		"expected_version": ss["version"], "effective_at": tpeTime(11, 6, 9, 0, 0).Format(time.RFC3339)}))
	check("賣出交割後", tpeTime(11, 6, 14, 0, 0), "10064", "9464")

	// 撤銷未交割（portfolio 4）：買進後 9,990，撤銷後回到 10,000
	a.mustWrite("開帳 4", "/cash/account", a.bodyFor(4, "open4", map[string]any{
		"amount": "10000", "effective_at": tpeTime(11, 2, 8, 30, 0).Format(time.RFC3339), "reason": "對帳單"}))
	b4 := a.mustWrite("買進 4", "/positions/2330/transactions", a.bodyFor(4, "b4", map[string]any{
		"event_type": "BUY", "shares": "10", "price": "100", "fee": "10", "expected_version": 0,
		"occurred_at": tpeTime(11, 2, 9, 0, 0).Format(time.RFC3339), "expected_settle_date": "2026-11-04"}))
	at := tpeTime(11, 3, 14, 0, 0)
	if st, out := a.valuation(4, at, ""); st != 200 || navOf(out) != "9990" {
		t.Fatalf("撤銷前：%d %v", st, out)
	}
	s4 := b4["settlement"].(map[string]any)
	a.mustWrite("撤銷", fmt.Sprintf("/trades/%d/cancel", idOf(t, b4["event"])), a.bodyFor(4, "c4", map[string]any{
		"reason": "錯登", "expected_settlement_version": s4["version"]}))
	if st, out := a.valuation(4, at, ""); st != 200 || navOf(out) != "10000" || len(out["holdings"].([]any)) != 0 {
		t.Fatalf("撤銷後：%d %v", st, out)
	}
}

// 不完整：未開帳、收盤後當日日 K 未入庫、逾期；上界重現與參數錯誤；權限。
func TestValuationAPIGapsBoundsAndErrors(t *testing.T) {
	a := newLedgerAPI(t, true)
	a.candle("2330", tpeTime(11, 2, 0, 0, 0), "100")
	a.mustWrite("未開帳時買進", "/positions/2330/transactions", a.body("b0", map[string]any{
		"event_type": "BUY", "shares": "10", "price": "100", "fee": "0", "expected_version": 0,
		"occurred_at": tpeTime(11, 2, 9, 0, 0).Format(time.RFC3339)}))

	at := tpeTime(11, 3, 14, 0, 0) // 11-03 收盤後、只有 11-02 的日 K
	st, first := a.valuation(1, at, "")
	if st != 200 || first["complete"] != false || first["nav"] != nil || first["cash"] != nil {
		t.Fatalf("未開帳：%d %v", st, first)
	}
	codes := map[string]bool{}
	for _, g := range first["gaps"].([]any) {
		codes[g.(map[string]any)["code"].(string)] = true
	}
	if !codes["CASH_NOT_OPENED"] || !codes["PRICE_AWAITING_TODAY"] || len(codes) != 2 {
		t.Fatalf("缺口要是未開帳＋等待今日日 K：%v", first["gaps"])
	}
	h := first["holdings"].([]any)[0].(map[string]any)
	if h["price_status"] != "awaiting" || h["price_date"] != "2026-11-02" || h["market_value"] != "1000" || h["included"] != false {
		t.Fatalf("等待今日日 K 的持股：%v", h)
	}

	// 補登開帳（期初早於 T）：原上界重算逐字相同，不帶上界則是更正後的估值
	a.mustWrite("開帳", "/cash/account", a.body("open", map[string]any{
		"amount": "10000", "effective_at": tpeTime(11, 3, 8, 0, 0).Format(time.RFC3339), "reason": "對帳單"}))
	b := first["bounds"].(map[string]any)
	q := fmt.Sprintf("&cash_event_bound=%v&position_event_bound=%v&settlement_bound=%v&dividend_bound=%v",
		b["cash_event_id"], b["position_event_id"], b["settlement_id"], b["dividend_id"])
	st, again := a.valuation(1, at, q)
	if st != 200 || fmt.Sprint(again) != fmt.Sprint(first) {
		t.Fatalf("原上界重算要相同：\n%v\n%v", again, first)
	}
	a.candle("2330", tpeTime(11, 3, 0, 0, 0), "100")
	st, fixed := a.valuation(1, at, "")
	if st != 200 || fixed["cash"] != "10000" || fixed["nav"] != "11000" || fixed["complete"] != true {
		t.Fatalf("更正後的估值：%d %v", st, fixed)
	}

	// 逾期：預計交割日 11-04、11-05 仍未確認
	a.mustWrite("買進", "/positions/2330/transactions", a.body("b1", map[string]any{
		"event_type": "BUY", "shares": "1", "price": "100", "fee": "0", "expected_version": 1,
		"occurred_at": tpeTime(11, 3, 10, 0, 0).Format(time.RFC3339), "expected_settle_date": "2026-11-04"}))
	a.candle("2330", tpeTime(11, 4, 0, 0, 0), "100")
	a.candle("2330", tpeTime(11, 5, 0, 0, 0), "100")
	if _, out := a.valuation(1, tpeTime(11, 4, 14, 0, 0), ""); out["complete"] != true || out["nav"] != "11000" {
		t.Fatalf("交割日當天⛔ 不算逾期：%v", out)
	}
	_, out := a.valuation(1, tpeTime(11, 5, 14, 0, 0), "")
	gaps := out["gaps"].([]any)
	if out["complete"] != false || len(gaps) != 1 || gaps[0].(map[string]any)["code"] != "SETTLEMENT_OVERDUE" {
		t.Fatalf("逾期：%v", out)
	}

	// 參數錯誤：未來時間、上界只帶一部分、上界不是整數
	future := time.Now().Add(time.Hour)
	if st, out := a.valuation(1, future, ""); st != 400 || out["code"] != "INVALID" || out["write_outcome"] != nil {
		t.Fatalf("未來時間：%d %v", st, out)
	}
	if st, out := a.valuation(1, at, "&cash_event_bound=1"); st != 400 {
		t.Fatalf("上界要一起帶：%d %v", st, out)
	}
	// T-098 7.4：四個上界，只帶舊的三個也要拒絕。
	if st, out := a.valuation(1, at, "&cash_event_bound=1&position_event_bound=1&settlement_bound=1"); st != 400 {
		t.Fatalf("少了 dividend_bound 要拒絕：%d %v", st, out)
	}
	if st, out := a.valuation(1, at, "&cash_event_bound=x&position_event_bound=1&settlement_bound=1&dividend_bound=0"); st != 400 {
		t.Fatalf("上界不是整數：%d %v", st, out)
	}
	if st, out := a.do("GET", "/valuation?portfolio_id=1&as_of=yesterday", nil); st != 400 {
		t.Fatalf("as_of 格式：%d %v", st, out)
	}
	if st, out := a.do("GET", "/valuation?portfolio_id=1&currency=USD", nil); st != 400 || out["code"] != "INVALID" || out["write_outcome"] != nil {
		t.Fatalf("幣別只收 TWD（只讀、⛔ 不帶 write_outcome）：%d %v", st, out)
	}
	// 權限：唯讀可以看、沒有權限回 403
	if st, out := a.do("GET", "/valuation?portfolio_id=2", nil); st != 200 || out["opened"] != false {
		t.Fatalf("唯讀可以看：%d %v", st, out)
	}
	if st, _ := a.do("GET", "/valuation?portfolio_id=3", nil); st != 403 {
		t.Fatalf("沒有權限要 403，得到 %d", st)
	}
	// 不帶 as_of：現在
	if st, out := a.do("GET", "/valuation?portfolio_id=1", nil); st != 200 || out["as_of"] == nil {
		t.Fatalf("預設現在：%d %v", st, out)
	}
}
