package store

import (
	"reflect"
	"testing"
	"time"
)

// T-098 7.3：估值的帳務事實（切點、上界、開帳判定、撤銷、待交割的推導、缺口與選價）。
// 價格狀態、缺口代碼與淨值的組合在 portfolio 套件測；端對端的淨值數字在 handler 測。
// 同一批測試在 scripts/test-cash-ledger-pg.sh 的拋棄式 PostgreSQL 也會跑。

func (f *ledgerFixture) valuation(asOf time.Time, bounds *ValuationBounds) *LedgerValuation {
	f.t.Helper()
	v, err := f.cash.GetLedgerValuation(f.ctx, LedgerValuationRequest{PortfolioID: f.pid, AsOf: asOf, Bounds: bounds})
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

func (f *ledgerFixture) candle(symbol string, ts time.Time, close string) {
	f.t.Helper()
	db := f.cash.(*positionRepo).db
	if _, err := db.Exec(db.Rebind(`INSERT INTO candles (symbol, timeframe, open, high, low, close, volume, amount, ts)
			VALUES (?, '1d', ?, ?, ?, ?, 1000, 0, ?)`), symbol, close, close, close, close, ts.UTC()); err != nil {
		f.t.Fatal(err)
	}
}

func taipeiAt(y int, m time.Month, d, hh, mm, ss int) time.Time {
	return time.Date(y, m, d, hh, mm, ss, 0, taipeiZone)
}

// 逐筆驗收案例「正常對帳」：成交、交割前後，現金與應收應付只計一次。
func TestValuationFactsAcrossSettlement(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	before := f.valuation(f.at(0), nil)
	if !before.Opened || before.Cash.String() != "10000" || len(before.Holdings) != 0 || len(before.Settlements) != 0 {
		t.Fatalf("成交前：%+v", before)
	}
	buy, err := f.trade(PositionEventBuy, "10", "100", "10", "0", 1, 0, "b1")
	if err != nil {
		t.Fatal(err)
	}
	mid := f.valuation(f.at(2), nil)
	if mid.Cash.String() != "10000" || len(mid.Holdings) != 1 || mid.Holdings[0].Shares.String() != "10" ||
		mid.Holdings[0].AvgCost.String() != "101" || len(mid.Settlements) != 1 ||
		mid.Settlements[0].Direction != SettlementPay || mid.Settlements[0].Amount.String() != "1010" ||
		mid.Settlements[0].Confirmed {
		t.Fatalf("成交後交割前：%+v", mid)
	}
	if exp := f.at(1).Add(48 * time.Hour).UTC().Format("2006-01-02"); mid.Settlements[0].ExpectedSettleDate != exp {
		t.Fatalf("預計交割日 %s，得到 %s", exp, mid.Settlements[0].ExpectedSettleDate)
	}
	if _, err := f.confirm(buy.Settlement, 60, 0, "s1"); err != nil {
		t.Fatal(err)
	}
	// 交割現金生效之前的切點：仍算應付（已確認、待生效）；之後只算在現金。
	pre := f.valuation(f.at(59), nil)
	if pre.Cash.String() != "10000" || len(pre.Settlements) != 1 || !pre.Settlements[0].Confirmed ||
		pre.Settlements[0].CashEffectiveAt == nil || !pre.Settlements[0].CashEffectiveAt.Equal(f.at(60)) {
		t.Fatalf("交割確認了、現金還沒生效：%+v", pre)
	}
	post := f.valuation(f.at(60), nil)
	if post.Cash.String() != "8990" || len(post.Settlements) != 0 || post.Holdings[0].Shares.String() != "10" {
		t.Fatalf("交割現金生效後：%+v", post)
	}
	// 成交之前的切點：沒有持股、沒有應付。
	if early := f.valuation(f.at(0), nil); len(early.Holdings) != 0 || len(early.Settlements) != 0 || early.Cash.String() != "10000" {
		t.Fatalf("成交之前：%+v", early)
	}
	// 賣出：應收 474（4 × 120 − 5 − 1）
	pos, _ := f.pos.Get(f.ctx, f.pid, "2330")
	sell, err := f.trade(PositionEventSell, "4", "120", "5", "1", 70, pos.Version, "s-sell")
	if err != nil {
		t.Fatal(err)
	}
	afterSell := f.valuation(f.at(71), nil)
	if afterSell.Holdings[0].Shares.String() != "6" || len(afterSell.Settlements) != 1 ||
		afterSell.Settlements[0].Direction != SettlementReceive || afterSell.Settlements[0].Amount.String() != "474" {
		t.Fatalf("賣出成交後：%+v", afterSell)
	}
	if _, err := f.confirm(sell.Settlement, 120, 0, "s2"); err != nil {
		t.Fatal(err)
	}
	if done := f.valuation(f.at(121), nil); done.Cash.String() != "9464" || len(done.Settlements) != 0 {
		t.Fatalf("賣出交割後：%+v", done)
	}
}

// 撤銷依原成交時間反映修正：T 之後才撤銷，T 的估值也排除；帶撤銷之前的上界則照當時的樣子。
func TestValuationCancelledAfterAsOf(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	buy, err := f.trade(PositionEventBuy, "10", "100", "10", "0", 1, 0, "b1")
	if err != nil {
		t.Fatal(err)
	}
	asOf := f.at(5)
	snap := f.valuation(asOf, nil)
	if len(snap.Holdings) != 1 || len(snap.Settlements) != 1 {
		t.Fatalf("撤銷前：%+v", snap)
	}
	if _, err := f.cash.CancelTrade(f.ctx, CancelTradeRequest{
		PortfolioID: f.pid, TradeEventID: buy.Settlement.TradeEventID, Reason: "錯登",
		ExpectedSettlementVersion: buy.Settlement.Version, IdempotencyKey: "c1", OperationCreatedAt: f.now,
	}); err != nil {
		t.Fatal(err)
	}
	now := f.valuation(asOf, nil)
	if len(now.Holdings) != 0 || len(now.Settlements) != 0 || now.Cash.String() != "10000" {
		t.Fatalf("撤銷後回查同一切點要排除原成交：%+v", now)
	}
	if again := f.valuation(asOf, &snap.Bounds); !reflect.DeepEqual(again, snap) {
		t.Fatalf("帶撤銷前的上界要重現：\n%+v\n%+v", again, snap)
	}
}

// 上界：之後的入金、交割、成交、撤銷都⛔ 不影響帶上界重算的結果。
func TestValuationBoundsReproduce(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	b1, err := f.trade(PositionEventBuy, "10", "100", "10", "0", 1, 0, "b1")
	if err != nil {
		t.Fatal(err)
	}
	b2, err := f.trade(PositionEventBuy, "5", "100", "0", "0", 2, 1, "b2")
	if err != nil {
		t.Fatal(err)
	}
	asOf := f.at(100)
	snap := f.valuation(asOf, nil)
	if snap.Bounds.CashEventID == 0 || snap.Bounds.PositionEventID == 0 || snap.Bounds.SettlementID == 0 {
		t.Fatalf("上界：%+v", snap.Bounds)
	}
	// 之後的寫入（生效時間都在 T 之前，⛔ 不帶上界時會改變結果）
	if _, err := f.cashEvent(CashEventDeposit, "500", 3, 0, "d1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.confirm(b1.Settlement, 50, 0, "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.cash.CancelTrade(f.ctx, CancelTradeRequest{
		PortfolioID: f.pid, TradeEventID: b2.Settlement.TradeEventID, Reason: "錯登",
		ExpectedSettlementVersion: b2.Settlement.Version, IdempotencyKey: "c2", OperationCreatedAt: f.now,
	}); err != nil {
		t.Fatal(err)
	}
	pos, _ := f.pos.Get(f.ctx, f.pid, "2330")
	if _, err := f.trade(PositionEventBuy, "1", "100", "0", "0", 4, pos.Version, "b3"); err != nil {
		t.Fatal(err)
	}
	if again := f.valuation(asOf, &snap.Bounds); !reflect.DeepEqual(again, snap) {
		t.Fatalf("帶上界要逐字相同：\n%+v\n%+v", again, snap)
	}
	latest := f.valuation(asOf, nil)
	if reflect.DeepEqual(latest, snap) || latest.Cash.String() != "9490" || latest.Holdings[0].Shares.String() != "11" {
		t.Fatalf("不帶上界是更正後的結果（10000 + 500 − 1010、10 + 1 股）：%+v", latest)
	}
	zero := f.valuation(asOf, &ValuationBounds{})
	if zero.Opened || len(zero.Holdings) != 0 || len(zero.Settlements) != 0 || len(zero.SettlementGaps) != 0 {
		t.Fatalf("三個上界都是 0：什麼都看不到：%+v", zero)
	}
}

// v0.27：開帳只看上界內、生效時間不晚於 T 的 OPENING 事件；帳戶列⛔ 不拿來判斷。
func TestValuationOpeningRespectsBounds(t *testing.T) {
	f := newLedgerFixture(t)
	if _, err := f.trade(PositionEventBuy, "10", "100", "10", "0", -10, 0, ""); err != nil {
		t.Fatal(err)
	}
	asOf := f.at(30)
	first := f.valuation(asOf, nil)
	if first.Opened || first.Bounds.CashEventID != 0 || len(first.Holdings) != 1 {
		t.Fatalf("未開帳：%+v", first)
	}
	f.open("10000") // 期初生效時間 at(0)，早於 T
	if again := f.valuation(asOf, &first.Bounds); !reflect.DeepEqual(again, first) {
		t.Fatalf("補登開帳後用原上界重算要逐字相同：\n%+v\n%+v", again, first)
	}
	corrected := f.valuation(asOf, nil)
	if !corrected.Opened || corrected.Cash.String() != "10000" || corrected.OpeningEffectiveAt == nil ||
		!corrected.OpeningEffectiveAt.Equal(f.at(0)) {
		t.Fatalf("不帶上界是更正後的估值：%+v", corrected)
	}
	// T 早於期初切點：未開帳。
	if early := f.valuation(f.at(-1), nil); early.Opened {
		t.Fatalf("T 早於期初切點要算未開帳：%+v", early)
	}
}

// 缺待交割列的成交（舊版寫入）只在期初切點之後、成交時間不晚於 T 時列出；補建後消失。
func TestValuationSettlementGaps(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	db := f.cash.(*positionRepo).db
	tx, err := db.Beginx()
	if err != nil {
		t.Fatal(err)
	}
	gapID, err := insertReturningID(f.ctx, tx, db.DriverName(), `INSERT INTO position_transactions(portfolio_id,symbol,event_type,occurred_at,shares,price,fee,tax,note)
			VALUES(?, '2330', 'BUY', ?, 10, 11, 0, 0, '')`, f.pid, f.at(10))
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if v := f.valuation(f.at(9), nil); len(v.SettlementGaps) != 0 {
		t.Fatalf("成交時間晚於 T ⛔ 不列：%+v", v.SettlementGaps)
	}
	v := f.valuation(f.at(10), nil)
	if len(v.SettlementGaps) != 1 || v.SettlementGaps[0].ID != gapID || v.SettlementGaps[0].Amount.String() != "110" {
		t.Fatalf("缺待交割列：%+v", v.SettlementGaps)
	}
	if _, err := f.cash.CreateSettlementForTrade(f.ctx, f.pid, gapID, TradeSettlementRequest{
		ExpectedSettleDate: f.at(10).Add(48 * time.Hour), IdempotencyKey: "gap-1", OperationCreatedAt: f.now,
	}); err != nil {
		t.Fatal(err)
	}
	if after := f.valuation(f.at(10), nil); len(after.SettlementGaps) != 0 || len(after.Settlements) != 1 {
		t.Fatalf("補建後缺口消失、改列應付：%+v", after)
	}
	if old := f.valuation(f.at(10), &v.Bounds); len(old.SettlementGaps) != 1 {
		t.Fatalf("帶補建前的上界仍是缺口：%+v", old)
	}
}

// v0.27／v0.28：選價只用到 T 時已收盤的日 K（T 的台北時間 ≥ 13:30:00 才含當天）。
func TestValuationPriceCutoff(t *testing.T) {
	f := newLedgerFixture(t) // t0＝台北 2026-12-01 09:00
	// 11-28 買進（開帳之前、⛔ 沒有待交割），之後的切點都有持股。
	if _, err := f.trade(PositionEventBuy, "10", "100", "10", "0", -3*24*60, 0, ""); err != nil {
		t.Fatal(err)
	}
	f.open("10000")
	f.candle("2330", taipeiAt(2026, 11, 30, 0, 0, 0), "98")
	f.candle("2330", taipeiAt(2026, 12, 1, 0, 0, 0), "100")
	f.candle("2330", taipeiAt(2026, 12, 2, 0, 0, 0), "103")
	cases := []struct {
		at   time.Time
		date string
	}{
		{taipeiAt(2026, 12, 1, 10, 0, 0), "2026-11-30"},   // 盤中回查：⛔ 不讀當天稍後才有的收盤價
		{taipeiAt(2026, 12, 1, 13, 29, 59), "2026-11-30"}, // 13:30 之前
		{taipeiAt(2026, 12, 1, 13, 30, 0), "2026-12-01"},  // 13:30:00 整算收盤
		{taipeiAt(2026, 12, 1, 14, 0, 0), "2026-12-01"},
		{taipeiAt(2026, 12, 2, 9, 0, 0), "2026-12-01"},
	}
	for _, c := range cases {
		v := f.valuation(c.at, nil)
		if len(v.Holdings) != 1 || v.Holdings[0].Candle == nil || v.Holdings[0].Candle.Date != c.date {
			t.Fatalf("%s 要用 %s 的日 K：%+v", c.at, c.date, v.Holdings)
		}
	}
	if got := ValuationPriceCutoff(taipeiAt(2026, 12, 1, 13, 30, 0)); !got.Equal(taipeiAt(2026, 12, 2, 0, 0, 0)) {
		t.Fatalf("13:30:00 整的上限是隔天 00:00，得到 %s", got)
	}
	if got := ValuationPriceCutoff(taipeiAt(2026, 12, 1, 13, 29, 59)); !got.Equal(taipeiAt(2026, 12, 1, 0, 0, 0)) {
		t.Fatalf("13:29:59 的上限是當天 00:00，得到 %s", got)
	}
	// 沒有任何一根可用：Candle 是 nil。
	if v := f.valuation(taipeiAt(2026, 11, 30, 9, 0, 0), nil); len(v.Holdings) != 1 || v.Holdings[0].Candle != nil {
		t.Fatalf("11-30 09:00 之前沒有可用的日 K：%+v", v.Holdings)
	}
}

// syncProjection 讓持股投影跟上直接寫入的事件（模擬舊版寫入後的投影；撤銷要比對投影版本）。
func (f *ledgerFixture) syncProjection(symbol string) {
	f.t.Helper()
	pr := f.cash.(*positionRepo)
	tx, err := pr.db.Beginx()
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback()
	next, err := pr.replayPosition(f.ctx, tx, f.pid, symbol)
	if err != nil {
		f.t.Fatal(err)
	}
	cur, err := pr.getPositionTx(f.ctx, tx, f.pid, symbol)
	if err != nil {
		f.t.Fatal(err)
	}
	existed := cur.Version > 0
	next.Version = cur.Version + 1
	var last uint64
	if err := tx.Get(&last, tx.Rebind(`SELECT MAX(id) FROM position_transactions WHERE portfolio_id=? AND symbol=?`), f.pid, symbol); err != nil {
		f.t.Fatal(err)
	}
	next.LastEventID = last
	if err := pr.upsertPosition(f.ctx, tx, &next, existed, cur.Version); err != nil {
		f.t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
}

// rawBuy 模擬舊版：直接寫一筆 BUY、⛔ 沒有待交割列。
func (f *ledgerFixture) rawBuy(symbol string, min int, shares, price string) uint64 {
	f.t.Helper()
	db := f.cash.(*positionRepo).db
	tx, err := db.Beginx()
	if err != nil {
		f.t.Fatal(err)
	}
	id, err := insertReturningID(f.ctx, tx, db.DriverName(), `INSERT INTO position_transactions(portfolio_id,symbol,event_type,occurred_at,shares,price,fee,tax,note)
			VALUES(?, ?, 'BUY', ?, ?, ?, 0, 0, '')`, f.pid, symbol, f.at(min), mustDec(shares), mustDec(price))
	if err != nil {
		f.t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *ledgerFixture) buyWithSettlement(symbol string, min int, shares, price, key string) *TradeResult {
	f.t.Helper()
	settle := f.at(min).Add(48 * time.Hour)
	res, err := f.cash.ApplyTrade(f.ctx, f.pid, &PositionTransaction{
		Symbol: symbol, EventType: PositionEventBuy, OccurredAt: f.at(min),
		Shares: nullDec(shares), Price: nullDec(price), Fee: mustDec("0"), Tax: mustDec("0"),
	}, 0, TradeRequest{IdempotencyKey: key, OperationCreatedAt: f.now, ExpectedSettleDate: &settle})
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

// 7.3 實作審查 P2：ID 順序跟時間順序相反（先登錄 12/3 的 A、再補登 12/2 的 B）時，應收應付要對到各自的成交。
// 代號也刻意跟時間順序相反（較晚的 A 用較小的代號）：查詢沒有 ORDER BY，資料庫可能依 ID 或依「標的＋時間」的索引回傳，
// 兩種順序都要跟時間順序不同，排序才會搬動元素。
func TestValuationBackfilledTradeOrder(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("100000")
	a := f.buyWithSettlement("2317", 2*24*60, "10", "100", "a") // 12/3，應付 1000
	b := f.buyWithSettlement("2330", 24*60, "5", "50", "b")     // 12/2 補登，應付 250
	if b.Event.ID < a.Event.ID {
		t.Fatalf("前提：B 的 ID 要比 A 大")
	}
	day2 := f.valuation(f.at(24*60+60), nil)
	if len(day2.Holdings) != 1 || day2.Holdings[0].Symbol != "2330" || len(day2.Settlements) != 1 ||
		day2.Settlements[0].TradeEventID != b.Event.ID || day2.Settlements[0].Symbol != "2330" ||
		day2.Settlements[0].Amount.String() != "250" || !day2.Settlements[0].TradeOccurredAt.Equal(f.at(24*60)) {
		t.Fatalf("回查 12/2 只有 B：%+v", day2)
	}
	day3 := f.valuation(f.at(2*24*60+60), nil)
	if len(day3.Settlements) != 2 {
		t.Fatalf("回查 12/3 兩筆都有：%+v", day3)
	}
	for _, s := range day3.Settlements {
		want := map[uint64]struct{ sym, amt string }{a.Event.ID: {"2317", "1000"}, b.Event.ID: {"2330", "250"}}[s.TradeEventID]
		if s.Symbol != want.sym || s.Amount.String() != want.amt {
			t.Fatalf("應付要對到各自的成交：%+v", s)
		}
	}
}

// 同一個問題在缺待交割列的檢查：舊版先寫的 A（缺列）、之後補登更早的 B（有待交割）→ 缺口只有 A（代號同樣跟時間順序相反）。
func TestValuationBackfilledGapOrder(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("100000")
	gapA := f.rawBuy("2317", 20, "10", "11")
	b := f.buyWithSettlement("2330", 10, "10", "7", "b")
	if b.Event.ID < gapA {
		t.Fatalf("前提：B 的 ID 要比 A 大")
	}
	v := f.valuation(f.at(30), nil)
	if len(v.SettlementGaps) != 1 || v.SettlementGaps[0].ID != gapA || v.SettlementGaps[0].Symbol != "2317" ||
		len(v.Settlements) != 1 || v.Settlements[0].TradeEventID != b.Event.ID {
		t.Fatalf("缺口只有 A、B 是應付：gaps %+v settlements %+v", v.SettlementGaps, v.Settlements)
	}
}
