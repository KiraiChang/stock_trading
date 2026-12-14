package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// T-098 7.1：現金帳、待交割、交割確認與撤銷的 store 層驗證。預設跑 SQLite；
// scripts/test-cash-ledger-pg.sh 設 STORE_PG_DSN 時同一批測試在拋棄式 PostgreSQL 跑，並加跑並行案例。

type ledgerFixture struct {
	t    *testing.T
	ctx  context.Context
	pos  PositionRepo
	cash CashLedgerRepo
	pid  uint64
	t0   time.Time
	// now 是現金帳判定「現在」的時鐘（預設 t0 之後 30 天）；改它就能驗證時間跨過未來事件前後的結果。
	now time.Time
}

func newLedgerFixture(t *testing.T) *ledgerFixture {
	t.Helper()
	repo := newTestPositionRepo(t)
	pid := createTestPortfolio(t, repo, 1)
	f := &ledgerFixture{
		t: t, ctx: context.Background(), pos: repo, pid: pid,
		t0: time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC),
	}
	f.now = f.t0.Add(30 * 24 * time.Hour)
	cash := NewCashLedgerRepo(repo.(*positionRepo).db).(*positionRepo)
	cash.now = func() time.Time { return f.now }
	f.cash = cash
	return f
}

func (f *ledgerFixture) at(min int) time.Time { return f.t0.Add(time.Duration(min) * time.Minute) }

func (f *ledgerFixture) open(amount string) *CashLedgerResult {
	f.t.Helper()
	res, err := f.cash.OpenCashAccount(f.ctx, OpenCashAccountRequest{
		PortfolioID: f.pid, Amount: mustDec(amount), EffectiveAt: f.at(0), IdempotencyKey: "open-1", Reason: "對帳單",
		OperationCreatedAt: f.now,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

func (f *ledgerFixture) cashEvent(typ, amount string, min, seq int, key string) (*CashLedgerResult, error) {
	return f.cash.RecordCashEvent(f.ctx, CashEventRequest{
		PortfolioID: f.pid, EventType: typ, Amount: mustDec(amount), EffectiveAt: f.at(min), EffectiveSeq: seq,
		IdempotencyKey: key, Reason: "test", OperationCreatedAt: f.now,
	})
}

func (f *ledgerFixture) trade(typ, shares, price, fee, tax string, min int, version int64, key string) (*TradeResult, error) {
	// key 空字串：自動產生新鍵、⛔ 不給預計交割日；有 key：同時給預計交割日（成交後 2 天）。
	req := TradeRequest{IdempotencyKey: key, OperationCreatedAt: f.now}
	if key == "" {
		req.IdempotencyKey = nextTestKey()
	} else {
		d := f.at(min).Add(48 * time.Hour)
		req.ExpectedSettleDate = &d
	}
	return f.cash.ApplyTrade(f.ctx, f.pid, &PositionTransaction{
		Symbol: "2330", EventType: typ, OccurredAt: f.at(min),
		Shares: nullDec(shares), Price: nullDec(price), Fee: mustDec(fee), Tax: mustDec(tax),
	}, version, req)
}

func (f *ledgerFixture) confirm(s *TradeSettlement, min, seq int, key string) (*CashLedgerResult, error) {
	return f.cash.ConfirmSettlement(f.ctx, ConfirmSettlementRequest{
		PortfolioID: f.pid, SettlementID: s.ID, ExpectedVersion: s.Version,
		EffectiveAt: f.at(min), EffectiveSeq: seq, IdempotencyKey: key, OperationCreatedAt: f.now,
	})
}

func (f *ledgerFixture) balance() string {
	f.t.Helper()
	a, err := f.cash.GetCashAccount(f.ctx, f.pid, "TWD")
	if err != nil {
		f.t.Fatal(err)
	}
	return a.Balance.String()
}

// C1：decimal 重放、4 位小數上限與非零買入稅。
func TestPositionDecimalReplayAndScale(t *testing.T) {
	f := newLedgerFixture(t)
	res, err := f.trade(PositionEventBuy, "3", "10.0001", "0.0001", "0", 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	// (3 × 10.0001 + 0.0001) / 3 = 10.000133… → 10.0001
	if !res.Position.AvgCost.Equal(mustDec("10.0001")) || !res.Position.Shares.Equal(mustDec("3")) {
		t.Fatalf("AVG 要四捨五入到 4 位：%+v", res.Position)
	}
	res, err = f.trade(PositionEventSell, "1", "11", "0.00005", "0", 1, 1, "")
	if !errors.Is(err, ErrPositionInvalidEvent) {
		t.Fatalf("手續費超過 4 位小數要拒絕，得到 %v", err)
	}
	if _, err = f.trade(PositionEventBuy, "1", "10", "0", "1", 1, 1, ""); !errors.Is(err, ErrPositionInvalidEvent) {
		t.Fatalf("非零買入稅要拒絕，得到 %v", err)
	}
	res, err = f.trade(PositionEventSell, "1", "11.5", "1.2", "0.0345", 1, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	// 1 × (11.5 − 10.0001) − 1.2 − 0.0345 = 0.2654
	if !res.Position.RealizedPnL.Equal(mustDec("0.2654")) || !res.Position.Shares.Equal(mustDec("2")) {
		t.Fatalf("SELL 已實現損益：%+v", res.Position)
	}
	if _, err := f.trade(PositionEventSell, "2.0001", "11", "0", "0", 2, 2, ""); !errors.Is(err, ErrPositionInvalidEvent) {
		t.Fatalf("超賣要拒絕（精確比較、⛔ 沒有容差），得到 %v", err)
	}
}

// 舊版重放遇到 TRADE_CANCELLED 要 fail-closed（C8 回退防護的前提）。
func TestApplyPositionEventRejectsTradeCancelled(t *testing.T) {
	p := Position{}
	err := applyPositionEvent(&p, &PositionTransaction{EventType: PositionEventTradeCancelled})
	if !errors.Is(err, ErrPositionInvalidEvent) {
		t.Fatalf("applyPositionEvent 遇到 TRADE_CANCELLED 要回 unsupported，得到 %v", err)
	}
}

// C3：未初始化、零期初、期初重複與重送。
func TestCashAccountOpeningAndIdempotency(t *testing.T) {
	f := newLedgerFixture(t)
	if _, err := f.cash.GetCashAccount(f.ctx, f.pid, "TWD"); !errors.Is(err, ErrCashAccountNotFound) {
		t.Fatalf("尚未初始化要回 ErrCashAccountNotFound，得到 %v", err)
	}
	if _, err := f.cashEvent(CashEventDeposit, "100", 1, 0, "d0"); !errors.Is(err, ErrCashAccountNotFound) {
		t.Fatalf("未初始化⛔ 不能入金，得到 %v", err)
	}
	first := f.open("0")
	if !first.Account.Balance.IsZero() || first.Event.EventType != CashEventOpening {
		t.Fatalf("零期初要成功：%+v", first)
	}
	again := f.open("0")
	if !again.Replayed || again.Event.ID != first.Event.ID {
		t.Fatalf("同鍵同內容重送要回傳原結果：%+v", again)
	}
	_, err := f.cash.OpenCashAccount(f.ctx, OpenCashAccountRequest{
		PortfolioID: f.pid, Amount: mustDec("5"), EffectiveAt: f.at(0), IdempotencyKey: "open-2", OperationCreatedAt: f.now,
	})
	if !errors.Is(err, ErrCashAccountExists) {
		t.Fatalf("期初重複要拒絕，得到 %v", err)
	}
	if _, err := f.cashEvent(CashEventDeposit, "100", -1, 0, "early"); !errors.Is(err, ErrCashInvalidEvent) {
		t.Fatalf("早於期初切點要拒絕，得到 %v", err)
	}
	// 7.2：被拒的鍵是終態——開帳之後同鍵同內容再送，仍回原本的「未開帳」、⛔ 沒有入金。
	var rej *LedgerRejectedError
	if _, err := f.cashEvent(CashEventDeposit, "100", 1, 0, "d0"); !errors.As(err, &rej) || !rej.Replayed ||
		rej.Code != LedgerCodeAccountMissing {
		t.Fatalf("被拒的鍵再送要回原拒絕，得到 %v", err)
	}
	if _, err := f.cashEvent(CashEventDeposit, "100.5", 1, 0, "d1"); err != nil {
		t.Fatal(err)
	}
	if r, err := f.cashEvent(CashEventDeposit, "100.5", 1, 0, "d1"); err != nil || !r.Replayed {
		t.Fatalf("同鍵同內容要回原結果：%+v %v", r, err)
	}
	if _, err := f.cashEvent(CashEventDeposit, "100.6", 1, 0, "d1"); !errors.Is(err, ErrLedgerIdempotencyConflict) {
		t.Fatalf("同鍵異內容要回衝突，得到 %v", err)
	}
	if got := f.balance(); got != "100.5" {
		t.Fatalf("重送只生效一次，餘額 %s", got)
	}
	if _, err := f.cashEvent(CashEventDeposit, "1.00001", 2, 0, "d2"); !errors.Is(err, ErrCashInvalidEvent) {
		t.Fatalf("超過 4 位小數要拒絕，得到 %v", err)
	}
	if _, err := f.cash.OpenCashAccount(f.ctx, OpenCashAccountRequest{
		PortfolioID: f.pid, Currency: "USD", Amount: mustDec("1"), EffectiveAt: f.at(0), IdempotencyKey: "usd",
		OperationCreatedAt: f.now,
	}); !errors.Is(err, ErrCashInvalidEvent) {
		t.Fatalf("首版只收 TWD，得到 %v", err)
	}
}

// C4：出金與補登讓歷史餘額不足要拒絕，並指出最早不足的時點與差額；零餘額可成功。
func TestCashNonNegativeReplay(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("100")
	if _, err := f.cashEvent(CashEventDeposit, "50", 30, 0, "d30"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.cashEvent(CashEventWithdrawal, "150", 40, 0, "w40"); err != nil {
		t.Fatal(err)
	}
	if got := f.balance(); got != "0" {
		t.Fatalf("零餘額要成功，得到 %s", got)
	}
	// 補登在 10 分的出金 120：10 分就不足 20；之後 40 分也不足，但只回最早的點。
	_, err := f.cashEvent(CashEventWithdrawal, "120", 10, 0, "w10")
	var short *CashInsufficientError
	if !errors.As(err, &short) || !short.EarliestAt.Equal(f.at(10)) || !short.Shortfall.Equal(mustDec("20")) {
		t.Fatalf("要回最早不足時點 10 分、差額 20，得到 %v", err)
	}
	if got := f.balance(); got != "0" {
		t.Fatalf("拒絕後現金⛔ 不能變，得到 %s", got)
	}
	// 只重放插入點之後：補登在 35 分的出金 10，35 分本身還有 140，但 40 分會不足 10 → 拒絕並指出 40 分。
	_, err = f.cashEvent(CashEventWithdrawal, "10", 35, 0, "w35")
	if !errors.As(err, &short) || !short.EarliestAt.Equal(f.at(40)) || !short.Shortfall.Equal(mustDec("10")) {
		t.Fatalf("插入點之後的點不足也要擋（40 分差 10），得到 %v", err)
	}
	// 負的差額更正同樣適用非負檢查
	if _, err := f.cashEvent(CashEventCorrection, "-0.0001", 50, 0, "c50"); !errors.Is(err, ErrCashInsufficient) {
		t.Fatalf("負更正讓餘額小於零要拒絕，得到 %v", err)
	}
	if _, err := f.cash.RecordCashEvent(f.ctx, CashEventRequest{
		PortfolioID: f.pid, EventType: CashEventCorrection, Amount: mustDec("1"), EffectiveAt: f.at(50), IdempotencyKey: "c-noreason",
		OperationCreatedAt: f.now,
	}); !errors.Is(err, ErrCashInvalidEvent) {
		t.Fatalf("更正要有理由，得到 %v", err)
	}
}

// 1.1 第 4 點：同時事件次序不明、且會改變非負判定時要求補次序證據；補上次序後可入帳。
func TestCashSameTimeOrderAmbiguity(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("0")
	if _, err := f.cashEvent(CashEventDeposit, "100", 10, 0, "d"); err != nil {
		t.Fatal(err)
	}
	// 同時、同次序的出金：照 ID 排在入金之後會過，但次序其實不明 → 要求次序證據
	if _, err := f.cashEvent(CashEventWithdrawal, "60", 10, 0, "w"); !errors.Is(err, ErrCashOrderAmbiguous) {
		t.Fatalf("次序不明要回 ErrCashOrderAmbiguous，得到 %v", err)
	}
	if _, err := f.cashEvent(CashEventWithdrawal, "60", 10, 1, "w-seq"); err != nil {
		t.Fatalf("補上次序（排在入金之後）要成功：%v", err)
	}
	if got := f.balance(); got != "40" {
		t.Fatalf("餘額 %s", got)
	}
}

// C1／C4：成交建立待交割、現金不變；交割不足保留待交割；補入金後依實際交割時間扣款；換鍵重送只生效一次。
func TestTradeSettlementFlow(t *testing.T) {
	f := newLedgerFixture(t)
	// 現金帳尚未初始化：照舊只寫持股帳
	res, err := f.trade(PositionEventBuy, "10", "100", "1.4", "0", -10, 0, "")
	if err != nil || res.Settlement != nil {
		t.Fatalf("未初始化時⛔ 不建待交割：%+v %v", res, err)
	}
	f.open("500")
	if _, err := f.trade(PositionEventBuy, "10", "100", "1.4", "0", 5, 1, ""); !errors.Is(err, ErrSettlementRequired) {
		t.Fatalf("已初始化後成交要附待交割資料，得到 %v", err)
	}
	res, err = f.trade(PositionEventBuy, "10", "100.12345", "1.4", "0", 5, 1, "buy-1")
	if !errors.Is(err, ErrPositionInvalidEvent) {
		t.Fatalf("單價超過 4 位小數要拒絕，得到 %v", err)
	}
	res, err = f.trade(PositionEventBuy, "3", "333.3333", "1.4", "0", 5, 1, "buy-1")
	if err != nil {
		t.Fatal(err)
	}
	s := res.Settlement
	// 3 × 333.3333 = 999.9999；+ 1.4 = 1001.3999
	if s == nil || s.Direction != SettlementPay || !s.Amount.Equal(mustDec("1001.3999")) || s.Status != SettlementPending {
		t.Fatalf("待付款：%+v", s)
	}
	if got := f.balance(); got != "500" {
		t.Fatalf("成交⛔ 不動現金，得到 %s", got)
	}
	again, err := f.trade(PositionEventBuy, "3", "333.3333", "1.4", "0", 5, 1, "buy-1")
	if err != nil || !again.Replayed || again.Settlement.ID != s.ID || again.Position.Version != 2 {
		t.Fatalf("成交同鍵重送要回原結果：%+v %v", again, err)
	}
	if _, err := f.trade(PositionEventBuy, "4", "333.3333", "1.4", "0", 5, 1, "buy-1"); !errors.Is(err, ErrLedgerIdempotencyConflict) {
		t.Fatalf("成交同鍵異內容要衝突，得到 %v", err)
	}

	_, err = f.confirm(s, 60, 0, "settle-1")
	var short *CashInsufficientError
	if !errors.As(err, &short) || !short.Shortfall.Equal(mustDec("501.3999")) {
		t.Fatalf("交割不足要回差額 501.3999，得到 %v", err)
	}
	if got, _ := f.cash.GetSettlement(f.ctx, f.pid, s.ID); got.Status != SettlementPending || got.Version != s.Version {
		t.Fatalf("不足時待交割保留：%+v", got)
	}
	if _, err := f.cashEvent(CashEventDeposit, "501.3999", 30, 0, "d-30"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.confirm(s, 20, 0, "settle-early"); !errors.Is(err, ErrCashInsufficient) {
		t.Fatalf("交割時間早於入金要不足（⛔ 不能把入金回填），得到 %v", err)
	}
	// 7.2：settle-1 已被拒（終態），補入金後同鍵再送仍回原本的不足；要用新鍵發起新操作。
	var rej *LedgerRejectedError
	if _, err := f.confirm(s, 60, 0, "settle-1"); !errors.As(err, &rej) || !rej.Replayed ||
		rej.Code != LedgerCodeCashInsufficient || rej.Details["shortfall"] != "501.3999" {
		t.Fatalf("被拒的鍵再送要回原拒絕（同樣的差額），得到 %v", err)
	}
	done, err := f.confirm(s, 60, 0, "settle-1b")
	if err != nil {
		t.Fatal(err)
	}
	if !done.Account.Balance.IsZero() || done.Settlement.Status != SettlementSettled || !done.Event.Amount.Equal(mustDec("-1001.3999")) {
		t.Fatalf("交割後餘額 0、待交割結清：%+v", done)
	}
	re, err := f.confirm(s, 60, 0, "settle-other-key")
	if err != nil || !re.Replayed || re.Event.ID != done.Event.ID {
		t.Fatalf("換鍵同內容要回原結果：%+v %v", re, err)
	}
	if _, err := f.confirm(s, 61, 0, "settle-other-key-2"); !errors.Is(err, ErrSettlementNotPending) {
		t.Fatalf("已交割換鍵異內容要拒絕，得到 %v", err)
	}
	if _, err := f.cash.CancelTrade(f.ctx, CancelTradeRequest{
		PortfolioID: f.pid, TradeEventID: s.TradeEventID, Reason: "錯登", ExpectedSettlementVersion: s.Version,
		IdempotencyKey: "cancel-settled", OperationCreatedAt: f.now,
	}); !errors.Is(err, ErrSettlementNotPending) {
		t.Fatalf("已交割⛔ 不能撤銷，得到 %v", err)
	}

	// 賣出：應收 = 成交額 − 費 − 稅
	res, err = f.trade(PositionEventSell, "13", "120", "2.2", "4.68", 70, 2, "sell-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Settlement.Direction != SettlementReceive || !res.Settlement.Amount.Equal(mustDec("1553.12")) {
		t.Fatalf("待收款：%+v", res.Settlement)
	}
	recv, err := f.confirm(res.Settlement, 120, 0, "settle-2")
	if err != nil || recv.Account.Balance.String() != "1553.12" {
		t.Fatalf("賣款入帳：%+v %v", recv, err)
	}
	pending, err := f.cash.ListSettlements(f.ctx, f.pid, SettlementPending)
	if err != nil || len(pending) != 0 {
		t.Fatalf("交割後⛔ 沒有未交割：%+v %v", pending, err)
	}
}

// C9：撤銷未交割的買入恢復股數與 AVG、⛔ 不產生現金事件；同理由重送回原結果；後續超賣整筆退回。
func TestCancelPendingTrade(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	first, err := f.trade(PositionEventBuy, "100", "10", "0", "0", 1, 0, "b1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.trade(PositionEventBuy, "100", "20", "0", "0", 2, 1, "b2")
	if err != nil {
		t.Fatal(err)
	}
	cancel := CancelTradeRequest{
		PortfolioID: f.pid, TradeEventID: second.Settlement.TradeEventID, Reason: "錯登",
		ExpectedSettlementVersion: second.Settlement.Version, IdempotencyKey: "cancel-1", OperationCreatedAt: f.now,
	}
	out, err := f.cash.CancelTrade(f.ctx, cancel)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Position.Shares.Equal(mustDec("100")) || !out.Position.AvgCost.Equal(mustDec("10")) || out.Settlement.Status != SettlementCancelled {
		t.Fatalf("撤銷後恢復第一筆的持股與 AVG：%+v", out)
	}
	events, err := f.cash.ListCashEvents(f.ctx, f.pid, "TWD", 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("撤銷⛔ 不產生現金事件：%+v %v", events, err)
	}
	re, err := f.cash.CancelTrade(f.ctx, cancel)
	if err != nil || !re.Replayed || re.CancelEvent != out.CancelEvent {
		t.Fatalf("同理由重送要回原結果：%+v %v", re, err)
	}
	cancel.Reason = "別的理由"
	if _, err := f.cash.CancelTrade(f.ctx, cancel); !errors.Is(err, ErrLedgerIdempotencyConflict) {
		t.Fatalf("同鍵異內容要衝突，得到 %v", err)
	}
	// 7.2：換鍵也⛔ 不能再撤銷同一筆成交——不同理由回已撤銷，同理由回原結果（新鍵也登記成功）。
	cancel.IdempotencyKey = "cancel-2"
	if _, err := f.cash.CancelTrade(f.ctx, cancel); !errors.Is(err, ErrSettlementNotPending) {
		t.Fatalf("換鍵異理由要回 ErrSettlementNotPending，得到 %v", err)
	}
	cancel.IdempotencyKey, cancel.Reason = "cancel-3", "錯登"
	if re, err := f.cash.CancelTrade(f.ctx, cancel); err != nil || !re.Replayed || re.CancelEvent != out.CancelEvent {
		t.Fatalf("換鍵同理由要回原結果：%+v %v", re, err)
	}
	if _, err := f.confirm(out.Settlement, 30, 0, "settle-cancelled"); !errors.Is(err, ErrSettlementNotPending) {
		t.Fatalf("已撤銷⛔ 不能交割，得到 %v", err)
	}
	txs, err := f.pos.ListTransactions(f.ctx, f.pid, "2330", 1)
	if err != nil || len(txs) != 1 || txs[0].EventType != PositionEventTradeCancelled {
		t.Fatalf("第一頁只有撤銷事件：%+v %v", txs, err)
	}
	all, err := f.pos.ListTransactions(f.ctx, f.pid, "2330", 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, tx := range all {
		if tx.ID == second.Settlement.TradeEventID && (!tx.CancelledByEventID.Valid || uint64(tx.CancelledByEventID.Int64) != out.CancelEvent) {
			t.Fatalf("原成交要標示撤銷事件：%+v", tx)
		}
	}

	// 先賣 100（用掉第一筆），再撤銷第一筆 → 賣出超賣，整筆退回
	pos, _ := f.pos.Get(f.ctx, f.pid, "2330")
	if _, err := f.trade(PositionEventSell, "100", "12", "0", "0", 3, pos.Version, "s1"); err != nil {
		t.Fatal(err)
	}
	firstNow, _ := f.cash.GetSettlement(f.ctx, f.pid, first.Settlement.ID)
	_, err = f.cash.CancelTrade(f.ctx, CancelTradeRequest{
		PortfolioID: f.pid, TradeEventID: firstNow.TradeEventID, Reason: "錯登", ExpectedSettlementVersion: firstNow.Version,
		IdempotencyKey: "cancel-first", OperationCreatedAt: f.now,
	})
	// T-098 7.4 C：撤銷造成後續超賣回 CANCEL_CAUSES_OVERSELL（細節的完整核對在 cash_ledger_dividend_test.go）。
	if !errors.Is(err, ErrCancelCausesOversell) {
		t.Fatalf("撤銷造成後續超賣要整筆退回，得到 %v", err)
	}
	if got, _ := f.cash.GetSettlement(f.ctx, f.pid, first.Settlement.ID); got.Status != SettlementPending {
		t.Fatalf("退回後待交割照舊：%+v", got)
	}
}

// 第三節第 4、6 點：舊版在切點後寫出、缺待交割的成交，可以補建待交割，或撤銷並補一列已撤銷的對應列。
func TestSettlementGapRepair(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	// 模擬舊版：直接寫持股帳、⛔ 沒有待交割
	gapBuy, err := applyEvent(f.pos, f.ctx, f.pid, &PositionTransaction{
		Symbol: "2330", EventType: PositionEventBuy, OccurredAt: f.at(-5),
		Shares: nullDec("10"), Price: nullDec("10"),
	}, 0)
	if err != nil {
		t.Fatal(err) // 切點前的成交照舊只寫持股帳
	}
	db := f.cash.(*positionRepo).db
	ins := func(min int, price string) uint64 {
		tx, err := db.Beginx()
		if err != nil {
			t.Fatal(err)
		}
		id, err := insertReturningID(f.ctx, tx, db.DriverName(), `INSERT INTO position_transactions(portfolio_id,symbol,event_type,occurred_at,shares,price,fee,tax,note)
			VALUES(?, '2330', 'BUY', ?, 10, ?, 0, 0, '')`, f.pid, f.at(min), mustDec(price))
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return id
	}
	validID, wrongID := ins(10, "11"), ins(11, "12")
	created, err := f.cash.CreateSettlementForTrade(f.ctx, f.pid, validID, TradeSettlementRequest{
		ExpectedSettleDate: f.at(10).Add(48 * time.Hour), IdempotencyKey: "gap-1", OperationCreatedAt: f.now,
	})
	if err != nil || created.Replayed {
		t.Fatalf("補建待交割：%+v %v", created, err)
	}
	s := created.Settlement
	if !s.Amount.Equal(mustDec("110")) || s.Status != SettlementPending || s.Trade == nil || s.Trade.ID != validID {
		t.Fatalf("補建待交割（附原成交）：%+v", s)
	}
	_, err = f.cash.CreateSettlementForTrade(f.ctx, f.pid, validID, TradeSettlementRequest{
		ExpectedSettleDate: f.at(10).Add(48 * time.Hour), IdempotencyKey: "gap-2", OperationCreatedAt: f.now,
	})
	var rej *LedgerRejectedError
	if !errors.Is(err, ErrSettlementExists) || !errors.As(err, &rej) || rej.Details["settlement_id"] != s.ID {
		t.Fatalf("同一成交⛔ 不能有兩筆待交割（細節帶既有那一列），得到 %v", err)
	}
	// 投影要先跟上舊版寫入（舊版會重放），這裡用 ADJUSTMENT 以外的方式：重放一次
	pr := f.cash.(*positionRepo)
	tx, _ := pr.db.Beginx()
	next, err := pr.replayPosition(f.ctx, tx, f.pid, "2330")
	if err != nil {
		t.Fatal(err)
	}
	next.Version = gapBuy.Version + 1
	next.LastEventID = wrongID
	if err := pr.upsertPosition(f.ctx, tx, &next, true, gapBuy.Version); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	out, err := f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: wrongID, Reason: "舊版錯登",
		IdempotencyKey: "cancel-wrong", OperationCreatedAt: f.now})
	if err != nil {
		t.Fatal(err)
	}
	if out.Settlement.Status != SettlementCancelled || !out.Position.Shares.Equal(mustDec("20")) {
		t.Fatalf("錯登成交撤銷並補一列已撤銷的對應列：%+v", out)
	}
	if _, err := f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: gapBuy.LastEventID, Reason: "x",
		IdempotencyKey: "cancel-pre", OperationCreatedAt: f.now}); !errors.Is(err, ErrSettlementNotFound) {
		t.Fatalf("切點前的成交⛔ 沒有待交割、⛔ 不能撤銷，得到 %v", err)
	}
}

// v0.8：未來時間的現金事件接受寫入，生效時間到了才算進餘額；非負檢查涵蓋未來各點。
func TestCashFutureEventsTakeEffectLater(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("100")
	nowMin := int(f.now.Sub(f.t0) / time.Minute)
	res, err := f.cashEvent(CashEventDeposit, "50", nowMin+60, 0, "future-d")
	if err != nil {
		t.Fatal(err)
	}
	if res.Account.Balance.String() != "100" || res.Account.ProjectedBalance.String() != "150" ||
		res.Account.ScheduledCount != 1 || !res.Event.Scheduled || !res.Account.AsOf.Equal(f.now) {
		t.Fatalf("未來入金⛔ 不影響現在的餘額：%+v %+v", res.Account, res.Event)
	}
	var short *CashInsufficientError
	if _, err := f.cashEvent(CashEventWithdrawal, "120", nowMin, 0, "w-now"); !errors.As(err, &short) ||
		!short.EarliestAt.Equal(f.now) || !short.Shortfall.Equal(mustDec("20")) {
		t.Fatalf("現在只有 100，⛔ 不能先用未來的入金，得到 %v", err)
	}
	if _, err := f.cashEvent(CashEventWithdrawal, "120", nowMin+120, 0, "w-future"); err != nil {
		t.Fatalf("未來入金之後的未來出金要成功：%v", err)
	}
	if _, err := f.cashEvent(CashEventWithdrawal, "40", nowMin, 0, "w-now-40"); !errors.As(err, &short) ||
		!short.EarliestAt.Equal(f.at(nowMin+120)) || !short.Shortfall.Equal(mustDec("10")) {
		t.Fatalf("現在夠、但未來那一點會不足 10，要拒絕，得到 %v", err)
	}
	events, err := f.cash.ListCashEvents(f.ctx, f.pid, "TWD", 0)
	if err != nil || len(events) != 3 || !events[0].Scheduled || !events[1].Scheduled || events[2].Scheduled {
		t.Fatalf("明細要標出預定事件：%+v %v", events, err)
	}
	if got := f.balance(); got != "100" {
		t.Fatalf("現在餘額 %s", got)
	}
	// 時間跨過去：⛔ 不改任何資料，下一次讀取就算進去。
	f.now = f.now.Add(90 * time.Minute)
	if a, _ := f.cash.GetCashAccount(f.ctx, f.pid, "TWD"); a.Balance.String() != "150" || a.ScheduledCount != 1 {
		t.Fatalf("入金生效後 150、還有一筆預定：%+v", a)
	}
	f.now = f.now.Add(time.Hour)
	if a, _ := f.cash.GetCashAccount(f.ctx, f.pid, "TWD"); a.Balance.String() != "30" || a.ScheduledCount != 0 {
		t.Fatalf("全部生效後 30：%+v", a)
	}
}

// v0.8：交割確認填未來時間 → SETTLED、但現金到時才進帳；已確認的⛔ 不能撤銷。
func TestFutureSettlementTakesEffectLater(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("1000")
	res, err := f.trade(PositionEventBuy, "1", "100", "0", "0", 10, 0, "b1")
	if err != nil {
		t.Fatal(err)
	}
	nowMin := int(f.now.Sub(f.t0) / time.Minute)
	done, err := f.confirm(res.Settlement, nowMin+24*60, 0, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if done.Settlement.Status != SettlementSettled || done.Settlement.CashEffective ||
		done.Settlement.CashEffectiveAt == nil || !done.Settlement.CashEffectiveAt.Equal(f.at(nowMin+24*60)) ||
		done.Account.Balance.String() != "1000" || done.Account.ProjectedBalance.String() != "900" {
		t.Fatalf("已確認、待生效：%+v %+v", done.Settlement, done.Account)
	}
	if _, err := f.cash.CancelTrade(f.ctx, CancelTradeRequest{
		PortfolioID: f.pid, TradeEventID: res.Settlement.TradeEventID, Reason: "x", ExpectedSettlementVersion: done.Settlement.Version,
		IdempotencyKey: "cancel-x", OperationCreatedAt: f.now,
	}); !errors.Is(err, ErrSettlementNotPending) {
		t.Fatalf("已確認的交割⛔ 不能撤銷（不看現金生效時間），得到 %v", err)
	}
	f.now = f.now.Add(25 * time.Hour)
	got, err := f.cash.GetSettlement(f.ctx, f.pid, res.Settlement.ID)
	if err != nil || !got.CashEffective {
		t.Fatalf("時間到了要顯示已生效：%+v %v", got, err)
	}
	if b := f.balance(); b != "900" {
		t.Fatalf("生效後餘額 %s", b)
	}
}

// P2-1：開帳在鎖內列出切點之後缺待交割的成交（先提交的成交一定出現在這裡）。
func TestOpenAccountReportsSettlementGaps(t *testing.T) {
	f := newLedgerFixture(t)
	if _, err := f.trade(PositionEventBuy, "1", "10", "0", "0", -5, 0, ""); err != nil {
		t.Fatal(err)
	}
	after, err := f.trade(PositionEventBuy, "1", "10", "0", "0", 5, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	opened := f.open("100")
	if len(opened.SettlementGaps) != 1 || opened.SettlementGaps[0] != after.Position.LastEventID {
		t.Fatalf("切點後、開帳前提交的成交要列為缺口：%+v", opened.SettlementGaps)
	}
	if _, err := f.cash.ApplyTrade(f.ctx, 999, &PositionTransaction{
		Symbol: "2330", EventType: PositionEventBuy, OccurredAt: f.at(1), Shares: nullDec("1"), Price: nullDec("1"),
	}, 0, TradeRequest{IdempotencyKey: "nope", OperationCreatedAt: f.now}); !errors.Is(err, ErrPortfolioNotFound) {
		t.Fatalf("portfolio 不存在要回 ErrPortfolioNotFound，得到 %v", err)
	}
}
