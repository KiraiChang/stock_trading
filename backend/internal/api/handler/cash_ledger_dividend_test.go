package handler

import (
	"fmt"
	"testing"
	"time"
)

// T-098 7.4：股利端點、估值的應收股利、CANCEL_CAUSES_OVERSELL 與 later_adjustments 的端對端案例
// （真的 SQLite store、週一到週五是交易日）。2026-11-02 是週一，除息日 11-05 是週四。

func TestDividendAPIAndValuation(t *testing.T) {
	a := newLedgerAPI(t, true)
	for d, c := range map[int]string{2: "100", 3: "100", 4: "100", 5: "97", 6: "97"} {
		a.candle("2330", tpeTime(11, d, 0, 0, 0), c)
	}
	a.mustWrite("開帳", "/cash/account", a.body("open", map[string]any{
		"amount": "100000", "effective_at": tpeTime(11, 2, 8, 30, 0).Format(time.RFC3339), "reason": "對帳單"}))
	buy := a.mustWrite("買進", "/positions/2330/transactions", a.body("b1", map[string]any{
		"event_type": "BUY", "shares": "100", "price": "100", "fee": "0", "expected_version": 0,
		"occurred_at": tpeTime(11, 2, 9, 0, 0).Format(time.RFC3339), "expected_settle_date": "2026-11-04"}))
	if la, ok := buy["later_adjustments"].([]any); !ok || len(la) != 0 {
		t.Fatalf("成交回應要帶 later_adjustments（空陣列）：%v", buy)
	}
	settle := buy["settlement"].(map[string]any)
	a.mustWrite("交割", fmt.Sprintf("/settlements/%d/confirm", idOf(t, settle)), a.body("s1", map[string]any{
		"expected_version": settle["version"], "effective_at": tpeTime(11, 4, 9, 0, 0).Format(time.RFC3339)}))

	divBody := map[string]any{"symbol": "2330", "ex_date": "2026-11-05", "expected_pay_date": "2026-11-20",
		"expected_amount": "300", "gross_amount": "310", "deduction_note": "匯費 10", "reason": "股利通知", "evidence": "集保"}
	st, out := a.do("POST", "/dividends", a.body("d1", divBody))
	if st != 201 || out["replayed"] != false {
		t.Fatalf("登錄：%d %v", st, out)
	}
	div := out["dividend"].(map[string]any)
	if div["status"] != "PENDING" || div["ex_date"] != "2026-11-05" || div["expected_pay_date"] != "2026-11-20" ||
		div["expected_amount"] != "300" || div["gross_amount"] != "310" {
		t.Fatalf("登錄的權利：%v", div)
	}
	divID := idOf(t, div)
	if st, out := a.do("POST", "/dividends", a.body("d1", divBody)); st != 200 || out["replayed"] != true {
		t.Fatalf("同鍵重送：%d %v", st, out)
	}
	st, out = a.do("POST", "/dividends", a.body("d2", divBody))
	a.expect("重複登錄", st, out, 409, "DIVIDEND_EXISTS", true)
	if d := out["details"].(map[string]any); d["dividend_id"] != float64(divID) {
		t.Fatalf("重複登錄的細節：%v", out)
	}
	st, out = a.do("POST", "/dividends", a.body("d3", map[string]any{"symbol": "2330", "expected_pay_date": "2026-11-20",
		"expected_amount": "300", "reason": "r", "evidence": "e"}))
	a.expect("缺除息日", st, out, 400, "INVALID", true)
	st, out = a.do("POST", "/dividends", a.body("d4", map[string]any{"symbol": "2317", "ex_date": "2026-11-05",
		"expected_amount": "300", "reason": "r", "evidence": "e"}))
	a.expect("分兩步缺發放日", st, out, 400, "INVALID", true)

	// 除息日 10:00：用 11-04 的含息價、狀態 ok → ⛔ 不算應收；淨值 90,000 ＋ 10,000。
	_, v := a.valuation(1, tpeTime(11, 5, 10, 0, 0), "")
	ds := v["dividends"].([]any)
	if v["dividend_receivable"] != "0" || navOf(v) != "100000" || len(ds) != 1 || ds[0].(map[string]any)["in_price"] != true {
		t.Fatalf("除息日 10:00：%v", v)
	}
	// 除息日收盤後：9,700 ＋ 應收 300。
	_, first := a.valuation(1, tpeTime(11, 5, 14, 0, 0), "")
	if first["dividend_receivable"] != "300" || navOf(first) != "100000" || first["complete"] != true {
		t.Fatalf("除息日收盤後：%v", first)
	}
	// 入帳 290（11-06 09:00）；原上界重算逐字相同。
	st, out = a.do("POST", fmt.Sprintf("/dividends/%d/receive", divID), a.body("r1", map[string]any{
		"amount": "290", "effective_at": tpeTime(11, 6, 9, 0, 0).Format(time.RFC3339), "reason": "入帳", "evidence": "存摺"}))
	if st != 200 || out["dividend"].(map[string]any)["status"] != "RECEIVED" || out["account"].(map[string]any)["balance"] != "90290" {
		t.Fatalf("入帳：%d %v", st, out)
	}
	cashEventID := idOf(t, out["dividend"].(map[string]any)["cash_event"])
	b := first["bounds"].(map[string]any)
	q := fmt.Sprintf("&cash_event_bound=%v&position_event_bound=%v&settlement_bound=%v&dividend_bound=%v",
		b["cash_event_id"], b["position_event_id"], b["settlement_id"], b["dividend_id"])
	if _, again := a.valuation(1, tpeTime(11, 5, 14, 0, 0), q); fmt.Sprint(again) != fmt.Sprint(first) {
		t.Fatalf("原上界重算要相同：\n%v\n%v", again, first)
	}
	if _, v := a.valuation(1, tpeTime(11, 6, 14, 0, 0), ""); v["dividend_receivable"] != "0" || navOf(v) != "99990" || v["cash"] != "90290" {
		t.Fatalf("入帳之後：%v", v)
	}
	st, out = a.do("POST", fmt.Sprintf("/dividends/%d/receive", divID), a.body("r2", map[string]any{
		"amount": "300", "effective_at": tpeTime(11, 6, 9, 0, 0).Format(time.RFC3339), "reason": "入帳", "evidence": "存摺"}))
	a.expect("重複入帳", st, out, 409, "DIVIDEND_NOT_PENDING", true)
	st, out = a.do("POST", fmt.Sprintf("/dividends/%d/cancel", divID), a.body("c1", map[string]any{"reason": "錯登"}))
	a.expect("已入帳⛔ 不能撤銷", st, out, 409, "DIVIDEND_NOT_PENDING", true)

	// 股利調整要排在原股利之後。
	st, out = a.do("POST", "/cash/events", a.body("adj0", map[string]any{"event_type": "CORRECTION", "amount": "-10",
		"effective_at": tpeTime(11, 6, 8, 0, 0).Format(time.RFC3339), "reason": "健保費", "ref_event_id": cashEventID}))
	a.expect("提早的股利調整", st, out, 400, "INVALID", true)
	if d := out["details"].(map[string]any); d["rule"] != "DIVIDEND_CORRECTION_ORDER" || d["dividend_cash_event_id"] != float64(cashEventID) {
		t.Fatalf("股利調整的細節：%v", out)
	}
	a.mustWrite("股利調整", "/cash/events", a.body("adj1", map[string]any{"event_type": "CORRECTION", "amount": "-10",
		"effective_at": tpeTime(11, 6, 9, 0, 0).Format(time.RFC3339), "effective_seq": 1, "reason": "健保費", "ref_event_id": cashEventID}))
	st, out = a.do("GET", "/dividends?portfolio_id=1&status=received", nil)
	list := out["dividends"].([]any)
	if st != 200 || len(list) != 1 {
		t.Fatalf("清單：%d %v", st, out)
	}
	row := list[0].(map[string]any)
	if row["received_amount"] != "290" || row["adjustment_total"] != "-10" || row["net_income"] != "280" || row["overdue"] != false {
		t.Fatalf("股利收益：%v", row)
	}
	if st, out := a.do("GET", "/dividends?portfolio_id=1&status=late", nil); st != 400 {
		t.Fatalf("不支援的狀態：%d %v", st, out)
	}

	// 撤銷：待入帳才行，理由必填。
	st, out = a.do("POST", "/dividends", a.body("d5", map[string]any{"symbol": "2317", "ex_date": "2026-11-05",
		"expected_pay_date": "2026-11-20", "expected_amount": "50", "reason": "r", "evidence": "e"}))
	if st != 201 {
		t.Fatalf("登錄 2317：%d %v", st, out)
	}
	id2 := idOf(t, out["dividend"])
	st, out = a.do("POST", fmt.Sprintf("/dividends/%d/cancel", id2), a.body("c2", map[string]any{"reason": " "}))
	a.expect("撤銷沒有理由", st, out, 400, "INVALID", true)
	st, out = a.do("POST", fmt.Sprintf("/dividends/%d/cancel", id2), a.body("c3", map[string]any{"reason": "公司取消"}))
	if st != 200 || out["dividend"].(map[string]any)["status"] != "CANCELLED" {
		t.Fatalf("撤銷：%d %v", st, out)
	}
	st, out = a.do("POST", "/dividends/999/receive", a.body("r9", map[string]any{
		"amount": "1", "effective_at": tpeTime(11, 6, 9, 0, 0).Format(time.RFC3339), "reason": "r", "evidence": "e"}))
	a.expect("找不到權利", st, out, 404, "NOT_FOUND", true)

	// 收到才登錄、除息日當天 10:00 入帳、11:00 查（仍是含息價、ok）：缺口、nav null。
	st, out = a.do("POST", "/dividends", a.body("d6", map[string]any{"symbol": "2330", "ex_date": "2026-11-06",
		"reason": "特別股利", "evidence": "存摺",
		"received": map[string]any{"amount": "100", "effective_at": tpeTime(11, 6, 10, 0, 0).Format(time.RFC3339)}}))
	if st != 201 || out["dividend"].(map[string]any)["expected_pay_date"] != "2026-11-06" {
		t.Fatalf("收到才登錄：%d %v", st, out)
	}
	_, v = a.valuation(1, tpeTime(11, 6, 11, 0, 0), "")
	gaps := v["gaps"].([]any)
	if navOf(v) != nil || len(gaps) != 1 || gaps[0].(map[string]any)["code"] != "DIVIDEND_RECEIVED_BEFORE_EX_PRICE" ||
		v["known_total"] != "99980" {
		// 現金 90,280 ＋ 100 ＝ 90,380、市值 9,700（11-05 收盤），扣掉這筆 100。
		t.Fatalf("除息日上午已入帳：%v", v)
	}
}

// 撤銷超賣回 422 CANCEL_CAUSES_OVERSELL；撤銷與補登的回應帶 later_adjustments。
func TestCancelOversellAndLaterAdjustmentsAPI(t *testing.T) {
	a := newLedgerAPI(t, true)
	a.mustWrite("開帳", "/cash/account", a.body("open", map[string]any{
		"amount": "100000", "effective_at": tpeTime(11, 2, 8, 30, 0).Format(time.RFC3339), "reason": "對帳單"}))
	buy := a.mustWrite("買進", "/positions/2330/transactions", a.body("b1", map[string]any{
		"event_type": "BUY", "shares": "100", "price": "100", "fee": "0", "expected_version": 0,
		"occurred_at": tpeTime(11, 2, 9, 0, 0).Format(time.RFC3339), "expected_settle_date": "2026-11-04"}))
	sell := a.mustWrite("賣出", "/positions/2330/transactions", a.body("s1", map[string]any{
		"event_type": "SELL", "shares": "60", "price": "110", "fee": "0", "tax": "0", "expected_version": 1,
		"occurred_at": tpeTime(11, 3, 9, 0, 0).Format(time.RFC3339), "expected_settle_date": "2026-11-05"}))
	bs := buy["settlement"].(map[string]any)
	cancelBody := a.body("c1", map[string]any{"reason": "錯登", "expected_settlement_version": bs["version"]})
	path := fmt.Sprintf("/trades/%d/cancel", idOf(t, buy["event"]))
	for i := 0; i < 2; i++ {
		st, out := a.do("POST", path, cancelBody)
		a.expect("撤銷超賣", st, out, 422, "CANCEL_CAUSES_OVERSELL", true)
		d := out["details"].(map[string]any)
		if d["symbol"] != "2330" || d["sell_event_id"] != float64(idOf(t, sell["event"])) || d["sell_shares"] != "60" ||
			d["available_shares"] != "0" || d["settlement_id"] != float64(idOf(t, sell["settlement"])) ||
			d["sell_occurred_at"] != tpeTime(11, 3, 9, 0, 0).UTC().Format(time.RFC3339) {
			t.Fatalf("第 %d 次的細節：%v", i+1, d)
		}
	}

	// 配股 ADJUSTMENT（11-05 13:30）之後補登 11-04 的買進：回應帶 later_adjustments。
	adj := a.mustWrite("配股", "/positions/2330/adjustments", a.body("adj", map[string]any{
		"target_shares": "42", "target_avg_cost": "95.2381", "expected_version": 2, "reason": "配股 2 股",
		"occurred_at": tpeTime(11, 5, 13, 30, 0).Format(time.RFC3339)}))
	back := a.mustWrite("補登", "/positions/2330/transactions", a.body("b2", map[string]any{
		"event_type": "BUY", "shares": "10", "price": "100", "fee": "0", "expected_version": 3,
		"occurred_at": tpeTime(11, 4, 9, 0, 0).Format(time.RFC3339), "expected_settle_date": "2026-11-06"}))
	la := back["later_adjustments"].([]any)
	if len(la) != 1 || la[0].(map[string]any)["event_id"] != float64(idOf(t, adj["event"])) {
		t.Fatalf("補登的提示：%v", back)
	}
	bs2 := back["settlement"].(map[string]any)
	st, out := a.do("POST", fmt.Sprintf("/trades/%d/cancel", idOf(t, back["event"])), a.body("c2", map[string]any{
		"reason": "錯登", "expected_settlement_version": bs2["version"]}))
	if st != 200 || len(out["later_adjustments"].([]any)) != 1 {
		t.Fatalf("撤銷的提示：%d %v", st, out)
	}
}
