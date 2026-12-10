package store

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// T-098 7.2：portfolio 級冪等登記（ledger_requests）、拒絕的終態、操作時間、跨端點的鍵、
// 成交的持久冪等與指紋、預計交割日邊界、試算、期初待交割與新增的讀取。預設跑 SQLite；
// scripts/test-cash-ledger-pg.sh 也在 PostgreSQL 跑同一批（測試名稱 TestLedger 開頭）。

func (f *ledgerFixture) count(table string) int {
	f.t.Helper()
	var n int
	if err := f.cash.(*positionRepo).db.Get(&n, `SELECT COUNT(*) FROM `+table); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *ledgerFixture) withdrawal(amount string, min int, key string, created time.Time) (*CashLedgerResult, error) {
	return f.cash.RecordCashEvent(f.ctx, CashEventRequest{
		PortfolioID: f.pid, EventType: CashEventWithdrawal, Amount: mustDec(amount), EffectiveAt: f.at(min),
		IdempotencyKey: key, Reason: "test", OperationCreatedAt: created,
	})
}

func asRejected(t *testing.T, err error, code string, replayed bool) *LedgerRejectedError {
	t.Helper()
	var rej *LedgerRejectedError
	if !errors.As(err, &rej) || rej.Code != code || rej.Replayed != replayed {
		t.Fatalf("要回 %s（replayed=%v）的持久拒絕，得到 %v（%+v）", code, replayed, err, rej)
	}
	return rej
}

// v0.16：同鍵出金因餘額不足被拒 → 補入金 → 同鍵同內容再送仍回原拒絕（同樣的差額與時點），出金⛔ 沒有發生。
func TestLedgerRejectionIsTerminal(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("100")
	_, err := f.withdrawal("150", 10, "w1", f.now)
	first := asRejected(t, err, LedgerCodeCashInsufficient, false)
	if !errors.Is(err, ErrCashInsufficient) || first.Details["shortfall"] != "50" {
		t.Fatalf("第一次拒絕：%+v", first)
	}
	if _, err := f.cashEvent(CashEventDeposit, "100", 5, 0, "d1"); err != nil {
		t.Fatal(err)
	}
	_, err = f.withdrawal("150", 10, "w1", f.now)
	again := asRejected(t, err, LedgerCodeCashInsufficient, true)
	if again.Details["shortfall"] != first.Details["shortfall"] || again.Details["earliest_at"] != first.Details["earliest_at"] ||
		again.Message != first.Message || !errors.Is(err, ErrCashInsufficient) {
		t.Fatalf("重送要回同樣的拒絕：%+v vs %+v", again, first)
	}
	if _, err := f.withdrawal("151", 10, "w1", f.now); !errors.Is(err, ErrLedgerIdempotencyConflict) {
		t.Fatalf("同鍵異內容要衝突，得到 %v", err)
	}
	if got := f.balance(); got != "200" {
		t.Fatalf("出金⛔ 不能發生，餘額 %s", got)
	}
	if n := f.count(`ledger_requests WHERE status='REJECTED'`); n != 1 {
		t.Fatalf("同鍵重送⛔ 不另增拒絕紀錄，得到 %d", n)
	}
}

// savepoint：被拒的那次⛔ 沒有留下任何業務資料（撤銷已寫了 TRADE_CANCELLED 與持股，重放超賣後整筆撤回），只多一筆拒絕。
func TestLedgerRejectionLeavesNoBusinessData(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	b1, err := f.trade(PositionEventBuy, "100", "10", "0", "0", 1, 0, "b1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.trade(PositionEventSell, "100", "12", "0", "0", 2, 1, "s1"); err != nil {
		t.Fatal(err)
	}
	events, settlements, requests := f.count("position_transactions"), f.count("position_trade_settlements"), f.count("ledger_requests")
	pos, _ := f.pos.Get(f.ctx, f.pid, "2330")
	_, err = f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: b1.Event.ID, Reason: "錯登",
		ExpectedSettlementVersion: b1.Settlement.Version, IdempotencyKey: "c1", OperationCreatedAt: f.now})
	asRejected(t, err, LedgerCodeCancelCausesOversell, false)
	after, _ := f.pos.Get(f.ctx, f.pid, "2330")
	if f.count("position_transactions") != events || f.count("position_trade_settlements") != settlements ||
		after.Version != pos.Version || f.count("ledger_requests") != requests+1 {
		t.Fatalf("拒絕後業務資料要不變、只多一筆登記：events %d→%d version %d→%d", events,
			f.count("position_transactions"), pos.Version, after.Version)
	}
	if s, _ := f.cash.GetSettlement(f.ctx, f.pid, b1.Settlement.ID); s.Status != SettlementPending {
		t.Fatalf("待交割照舊：%+v", s)
	}
}

// 每個端點各一例：拒絕後同鍵再送回原拒絕。
func TestLedgerRejectionReplayPerEndpoint(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("100")
	// 成交的版本衝突
	_, err := f.trade(PositionEventBuy, "1", "10", "0", "0", 1, 5, "t-ver")
	asRejected(t, err, LedgerCodeVersionConflict, false)
	_, err = f.trade(PositionEventBuy, "1", "10", "0", "0", 1, 5, "t-ver")
	asRejected(t, err, LedgerCodeVersionConflict, true)
	// 開帳的已開帳
	openReq := OpenCashAccountRequest{PortfolioID: f.pid, Amount: mustDec("1"), EffectiveAt: f.at(0),
		IdempotencyKey: "open-again", OperationCreatedAt: f.now}
	_, err = f.cash.OpenCashAccount(f.ctx, openReq)
	asRejected(t, err, LedgerCodeAccountExists, false)
	_, err = f.cash.OpenCashAccount(f.ctx, openReq)
	asRejected(t, err, LedgerCodeAccountExists, true)
	// 交割確認的餘額不足
	buy, err := f.trade(PositionEventBuy, "10", "100", "0", "0", 2, 0, "b-big")
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.confirm(buy.Settlement, 10, 0, "conf-short")
	asRejected(t, err, LedgerCodeCashInsufficient, false)
	_, err = f.confirm(buy.Settlement, 10, 0, "conf-short")
	asRejected(t, err, LedgerCodeCashInsufficient, true)
	// 補建的 SETTLEMENT_EXISTS
	create := TradeSettlementRequest{ExpectedSettleDate: f.at(2), IdempotencyKey: "create-dup", OperationCreatedAt: f.now}
	_, err = f.cash.CreateSettlementForTrade(f.ctx, f.pid, buy.Event.ID, create)
	asRejected(t, err, LedgerCodeSettlementExists, false)
	_, err = f.cash.CreateSettlementForTrade(f.ctx, f.pid, buy.Event.ID, create)
	if rej := asRejected(t, err, LedgerCodeSettlementExists, true); rej.Details["settlement_id"] != float64(buy.Settlement.ID) {
		t.Fatalf("重送的細節要帶既有那一列：%+v", rej.Details)
	}
	// 撤銷的已交割
	if _, err := f.cashEvent(CashEventDeposit, "1000", 3, 0, "d-fill"); err != nil {
		t.Fatal(err)
	}
	done, err := f.confirm(buy.Settlement, 10, 0, "conf-ok")
	if err != nil {
		t.Fatal(err)
	}
	cancel := CancelTradeRequest{PortfolioID: f.pid, TradeEventID: buy.Event.ID, Reason: "x",
		ExpectedSettlementVersion: done.Settlement.Version, IdempotencyKey: "cancel-settled", OperationCreatedAt: f.now}
	_, err = f.cash.CancelTrade(f.ctx, cancel)
	asRejected(t, err, LedgerCodeNotPending, false)
	_, err = f.cash.CancelTrade(f.ctx, cancel)
	asRejected(t, err, LedgerCodeNotPending, true)
	// 查無目標列：交割確認、撤銷、補建
	_, err = f.cash.ConfirmSettlement(f.ctx, ConfirmSettlementRequest{PortfolioID: f.pid, SettlementID: 9999,
		EffectiveAt: f.at(10), IdempotencyKey: "conf-missing", OperationCreatedAt: f.now})
	asRejected(t, err, LedgerCodeNotFound, false)
	_, err = f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: 9999, Reason: "x",
		IdempotencyKey: "cancel-missing", OperationCreatedAt: f.now})
	asRejected(t, err, LedgerCodeNotFound, false)
}

// 拒絕紀錄寫不進去：回一般錯誤（handler 回 500、⛔ 不帶 not_written），⛔ 不是持久拒絕。
func TestLedgerRejectionInsertFailure(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("100")
	f.cash.(*positionRepo).hooks.failRejectInsert = true
	_, err := f.withdrawal("150", 10, "w-fail", f.now)
	var rej *LedgerRejectedError
	if err == nil || errors.As(err, &rej) {
		t.Fatalf("登記失敗⛔ 不能回持久拒絕，得到 %v", err)
	}
	if _, _, ok := LedgerErrorCode(err); ok {
		t.Fatalf("登記失敗要當成未知錯誤（500），得到 code")
	}
	f.cash.(*positionRepo).hooks.failRejectInsert = false
	_, err = f.withdrawal("150", 10, "w-fail", f.now)
	asRejected(t, err, LedgerCodeCashInsufficient, false)
}

// v0.19：一把鍵只屬於一筆操作，⛔ 不分端點。
func TestLedgerKeysAreSharedAcrossEndpoints(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("1000")
	// 入金成功後同鍵送成交
	if _, err := f.cashEvent(CashEventDeposit, "100", 1, 0, "k-dep"); err != nil {
		t.Fatal(err)
	}
	requests := f.count("ledger_requests")
	if _, err := f.trade(PositionEventBuy, "1", "10", "0", "0", 2, 0, "k-dep"); !errors.Is(err, ErrLedgerIdempotencyConflict) {
		t.Fatalf("入金的鍵拿來成交要衝突，得到 %v", err)
	}
	if f.count("position_transactions") != 0 || f.count("ledger_requests") != requests {
		t.Fatalf("衝突⛔ 不寫入、⛔ 不新增登記")
	}
	if r, err := f.cashEvent(CashEventDeposit, "100", 1, 0, "k-dep"); err != nil || !r.Replayed {
		t.Fatalf("原入金同鍵同內容仍回原成功：%+v %v", r, err)
	}
	// 成交被拒後同鍵送入金
	_, err := f.trade(PositionEventBuy, "1", "10", "0", "0", 2, 7, "k-trade")
	asRejected(t, err, LedgerCodeVersionConflict, false)
	if _, err := f.cashEvent(CashEventDeposit, "5", 2, 0, "k-trade"); !errors.Is(err, ErrLedgerIdempotencyConflict) {
		t.Fatalf("被拒成交的鍵拿來入金要衝突，得到 %v", err)
	}
	_, err = f.trade(PositionEventBuy, "1", "10", "0", "0", 2, 7, "k-trade")
	asRejected(t, err, LedgerCodeVersionConflict, true)
	if got := f.balance(); got != "1100" {
		t.Fatalf("⛔ 不能多入金，餘額 %s", got)
	}

	// 每種操作各一例：拿別種操作用過的鍵都回衝突
	buy, err := f.trade(PositionEventBuy, "1", "10", "0", "0", 3, 0, "k-buy")
	if err != nil {
		t.Fatal(err)
	}
	conflict := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, ErrLedgerIdempotencyConflict) {
			t.Fatalf("%s：拿別種操作的鍵要衝突，得到 %v", name, err)
		}
	}
	_, err = f.cash.OpenCashAccount(f.ctx, OpenCashAccountRequest{PortfolioID: f.pid, Amount: decimal.Zero,
		EffectiveAt: f.at(0), IdempotencyKey: "k-buy", OperationCreatedAt: f.now})
	conflict("開帳", err)
	_, err = f.confirm(buy.Settlement, 10, 0, "k-buy")
	conflict("交割確認", err)
	_, err = f.cash.CreateSettlementForTrade(f.ctx, f.pid, buy.Event.ID, TradeSettlementRequest{
		ExpectedSettleDate: f.at(3), IdempotencyKey: "k-dep", OperationCreatedAt: f.now})
	conflict("補建", err)
	_, err = f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: buy.Event.ID, Reason: "x",
		ExpectedSettlementVersion: buy.Settlement.Version, IdempotencyKey: "k-dep", OperationCreatedAt: f.now})
	conflict("撤銷", err)
	_, err = applyEventKey(f, &PositionTransaction{Symbol: "2330", EventType: PositionEventAdjustment, OccurredAt: f.at(4),
		TargetShares: nullDec("1"), TargetAvgCost: nullDec("10"), Note: "x"}, 2, "k-buy")
	conflict("ADJUSTMENT", err)
	_, err = f.cashEvent(CashEventDeposit, "1", 5, 0, "open-1")
	conflict("入金（開帳的鍵）", err)
	var rej *LedgerRejectedError
	if errors.As(err, &rej) {
		t.Fatalf("衝突⛔ 不能是持久拒絕（⛔ 不帶 not_written）")
	}

	// 換鍵取回既有成功結果也要登記（v0.19 複審建議）：交割確認
	first, err := f.confirm(buy.Settlement, 10, 0, "conf-k1")
	if err != nil {
		t.Fatal(err)
	}
	re, err := f.confirm(buy.Settlement, 10, 0, "conf-k2")
	if err != nil || !re.Replayed || re.Event.ID != first.Event.ID {
		t.Fatalf("換鍵同內容回原結果：%+v %v", re, err)
	}
	if again, err := f.confirm(buy.Settlement, 10, 0, "conf-k2"); err != nil || !again.Replayed || again.Event.ID != first.Event.ID {
		t.Fatalf("新鍵登記成功、指向同一筆：%+v %v", again, err)
	}
	_, err = f.cashEvent(CashEventDeposit, "1", 6, 0, "conf-k2")
	conflict("新鍵拿去入金", err)
	// 撤銷同理
	b2, err := f.trade(PositionEventBuy, "1", "10", "0", "0", 4, 1, "k-b2")
	if err != nil {
		t.Fatal(err)
	}
	cancel := CancelTradeRequest{PortfolioID: f.pid, TradeEventID: b2.Event.ID, Reason: "錯登",
		ExpectedSettlementVersion: b2.Settlement.Version, IdempotencyKey: "cancel-k1", OperationCreatedAt: f.now}
	c1, err := f.cash.CancelTrade(f.ctx, cancel)
	if err != nil {
		t.Fatal(err)
	}
	cancel.IdempotencyKey = "cancel-k2"
	c2, err := f.cash.CancelTrade(f.ctx, cancel)
	if err != nil || !c2.Replayed || c2.CancelEvent != c1.CancelEvent {
		t.Fatalf("撤銷換鍵同理由回原結果：%+v %v", c2, err)
	}
	_, err = f.cashEvent(CashEventDeposit, "1", 7, 0, "cancel-k2")
	conflict("撤銷的新鍵拿去入金", err)
	if n := f.count(`position_transactions WHERE event_type='TRADE_CANCELLED'`); n != 1 {
		t.Fatalf("只撤銷一次，得到 %d", n)
	}
}

func applyEventKey(f *ledgerFixture, e *PositionTransaction, version int64, key string) (*TradeResult, error) {
	return f.cash.ApplyTrade(f.ctx, f.pid, e, version, TradeRequest{IdempotencyKey: key, OperationCreatedAt: f.now})
}

// v0.18：所有帳務寫入的冪等鍵與操作時間必填，缺了是純內容錯誤（⛔ 不進鎖、⛔ 不登記）。
func TestLedgerKeyAndCreatedAtRequired(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("100")
	buy, err := f.trade(PositionEventBuy, "1", "10", "0", "0", 1, 0, "b1")
	if err != nil {
		t.Fatal(err)
	}
	before := f.count("ledger_requests")
	for _, key := range []string{"", "has space", "cancel-gap:1", string(make([]byte, 65))} {
		errs := map[string]error{}
		_, errs["成交"] = applyEventKey(f, &PositionTransaction{Symbol: "2330", EventType: PositionEventBuy, OccurredAt: f.at(2),
			Shares: nullDec("1"), Price: nullDec("1")}, 1, key)
		_, errs["ADJUSTMENT"] = applyEventKey(f, &PositionTransaction{Symbol: "2330", EventType: PositionEventAdjustment,
			OccurredAt: f.at(2), TargetShares: nullDec("1"), TargetAvgCost: nullDec("1"), Note: "x"}, 1, key)
		_, errs["開帳"] = f.cash.OpenCashAccount(f.ctx, OpenCashAccountRequest{PortfolioID: f.pid, EffectiveAt: f.at(0),
			IdempotencyKey: key, OperationCreatedAt: f.now})
		_, errs["入金"] = f.cashEvent(CashEventDeposit, "1", 2, 0, key)
		_, errs["交割確認"] = f.confirm(buy.Settlement, 5, 0, key)
		_, errs["補建"] = f.cash.CreateSettlementForTrade(f.ctx, f.pid, buy.Event.ID, TradeSettlementRequest{
			ExpectedSettleDate: f.at(2), IdempotencyKey: key, OperationCreatedAt: f.now})
		_, errs["撤銷"] = f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: buy.Event.ID,
			Reason: "x", IdempotencyKey: key, OperationCreatedAt: f.now})
		for name, err := range errs {
			if !errors.Is(err, ErrLedgerInvalidInput) {
				t.Fatalf("%s 的鍵 %q 要回 INVALID，得到 %v", name, key, err)
			}
		}
	}
	if _, err := f.withdrawal("1", 2, "no-created", time.Time{}); !errors.Is(err, ErrLedgerInvalidInput) {
		t.Fatalf("缺 operation_created_at 要回 INVALID，得到 %v", err)
	}
	if f.count("ledger_requests") != before {
		t.Fatalf("純內容錯誤⛔ 不登記")
	}
}

// v0.18：操作的建立時間——只有找不到既有結果時才檢查；過期與時鐘超前都先登記拒絕。
func TestLedgerOperationCreatedAt(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("1000")
	limit := f.now.Add(-LedgerOperationMaxAge)
	if _, err := f.withdrawal("1", 10, "old-ok", limit.Add(time.Second)); err != nil {
		t.Fatalf("330 天內（差一秒）要接受：%v", err)
	}
	if _, err := f.withdrawal("1", 10, "old-edge", limit); err != nil {
		t.Fatalf("剛好 330 天要接受：%v", err)
	}
	_, err := f.withdrawal("1", 10, "old-expired", limit.Add(-time.Second))
	asRejected(t, err, LedgerCodeOperationExpired, false)
	if !errors.Is(err, ErrOperationExpired) {
		t.Fatalf("過期要對應 ErrOperationExpired：%v", err)
	}
	ahead := f.now.Add(LedgerOperationMaxSkew + time.Minute)
	_, err = f.withdrawal("1", 10, "future", ahead)
	asRejected(t, err, LedgerCodeInvalid, false)
	if got := f.balance(); got != "998" {
		t.Fatalf("被拒的⛔ 沒有寫入，餘額 %s", got)
	}

	// 跨過一天門檻的同鍵：時鐘往後推 2 分鐘，原本超前的請求已在允許範圍內，但仍回原拒絕。
	f.now = f.now.Add(2 * time.Minute)
	_, err = f.withdrawal("1", 10, "future", ahead)
	asRejected(t, err, LedgerCodeInvalid, true)
	if _, err := f.withdrawal("1", 10, "future-fresh", ahead); err != nil {
		t.Fatalf("對照：沒有登記過的新鍵，這時已在允許範圍內、會成功：%v", err)
	}
	if got := f.balance(); got != "997" {
		t.Fatalf("跨門檻的同鍵⛔ 不能寫入（只有對照的新鍵入帳），餘額 %s", got)
	}

	// 已有結果時⛔ 不檢查時間：330 天後重送，成功回原成功、拒絕回原拒絕。
	f.now = f.now.Add(400 * 24 * time.Hour)
	if r, err := f.withdrawal("1", 10, "old-ok", limit.Add(time.Second)); err != nil || !r.Replayed {
		t.Fatalf("已成功的操作 330 天後重送要回原結果：%+v %v", r, err)
	}
	_, err = f.withdrawal("1", 10, "old-expired", limit.Add(-time.Second))
	asRejected(t, err, LedgerCodeOperationExpired, true)
	_, err = f.withdrawal("1", 10, "future", f.now)
	asRejected(t, err, LedgerCodeInvalid, true)
	// 新的過期操作：回 OPERATION_EXPIRED
	_, err = f.withdrawal("1", 10, "brand-new-old", f.now.Add(-LedgerOperationMaxAge-time.Hour))
	asRejected(t, err, LedgerCodeOperationExpired, false)
}

// v0.11：未開帳、切點之前、切點之後三種成交各自同鍵重送都回原結果（成交只有一筆、版本⛔ 不再前進）。
func TestLedgerTradeResendReturnsOriginal(t *testing.T) {
	f := newLedgerFixture(t)
	check := func(name string, min int, version int64, key string, wantSettlement bool) {
		t.Helper()
		first, err := f.trade(PositionEventBuy, "1", "10", "0", "0", min, version, key)
		if err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		events := f.count("position_transactions")
		again, err := f.trade(PositionEventBuy, "1", "10", "0", "0", min, version, key)
		if err != nil || !again.Replayed || again.Event.ID != first.Event.ID || again.Position.Version != first.Position.Version ||
			(again.Settlement != nil) != wantSettlement || f.count("position_transactions") != events {
			t.Fatalf("%s：同鍵重送要回原結果：%+v %v", name, again, err)
		}
	}
	check("未開帳", 1, 0, "pre-open", false)
	f.open("1000")
	check("切點之前", -10, 1, "pre-cutoff", false)
	check("切點之後", 10, 2, "post-cutoff", true)
}

// 實作審查第 1 輪 P3：指紋要保留欄位邊界——相鄰文字欄位換一種切法、空值與文字 "null" 都⛔ 不能撞在一起。
func TestLedgerRequestHashKeepsFieldBoundaries(t *testing.T) {
	pairs := [][2][]any{
		{{"a\x1fb", "c"}, {"a", "b\x1fc"}},
		{{"ab", "c"}, {"a", "bc"}},
		{{"1:a", ""}, {"1", "a"}},
		{{decimal.NullDecimal{}, "x"}, {"null", "x"}},
		{{"", ""}, {""}},
	}
	for _, p := range pairs {
		if ledgerRequestHash(p[0]...) == ledgerRequestHash(p[1]...) {
			t.Fatalf("%q 與 %q 的指紋不能相同", p[0], p[1])
		}
	}
}

// 同上，現金事件端到端：同鍵把 reason 與 evidence 的邊界挪一下，要回衝突、⛔ 不能當成重送。
func TestLedgerCashEventFingerprintBoundary(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("0")
	send := func(reason, evidence string) (*CashLedgerResult, error) {
		return f.cash.RecordCashEvent(f.ctx, CashEventRequest{
			PortfolioID: f.pid, EventType: CashEventDeposit, Amount: mustDec("100"), EffectiveAt: f.at(10),
			IdempotencyKey: "boundary", Reason: reason, Evidence: evidence, OperationCreatedAt: f.now,
		})
	}
	if _, err := send("a\x1fb", "c"); err != nil {
		t.Fatal(err)
	}
	if _, err := send("a", "b\x1fc"); !errors.Is(err, ErrLedgerIdempotencyConflict) {
		t.Fatalf("同鍵挪動 reason／evidence 邊界要衝突，得到 %v", err)
	}
	if again, err := send("a\x1fb", "c"); err != nil || !again.Replayed {
		t.Fatalf("原內容重送要回原結果：%+v %v", again, err)
	}
	if n := f.count("portfolio_cash_events"); n != 2 {
		t.Fatalf("只該有期初與一筆入金，得到 %d 筆", n)
	}
}

// v0.12：指紋逐欄——同鍵改任一欄都回衝突；ADJUSTMENT 用自己的欄位；同鍵換事件類型回衝突。
func TestLedgerTradeFingerprintFields(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("100000")
	d := f.at(10).Add(48 * time.Hour)
	base := func() (PositionTransaction, TradeRequest) {
		dd := d
		return PositionTransaction{Symbol: "2330", EventType: PositionEventBuy, OccurredAt: f.at(10),
				Shares: nullDec("2"), Price: nullDec("10"), Fee: mustDec("1"), Tax: decimal.Zero, Note: "n"},
			TradeRequest{IdempotencyKey: "fp", OperationCreatedAt: f.now, ExpectedSettleDate: &dd}
	}
	e, req := base()
	if _, err := f.cash.ApplyTrade(f.ctx, f.pid, &e, 0, req); err != nil {
		t.Fatal(err)
	}
	mutations := map[string]func(e *PositionTransaction, r *TradeRequest){
		"類型":    func(e *PositionTransaction, r *TradeRequest) { e.EventType = PositionEventSell },
		"成交時間":  func(e *PositionTransaction, r *TradeRequest) { e.OccurredAt = f.at(11) },
		"股數":    func(e *PositionTransaction, r *TradeRequest) { e.Shares = nullDec("3") },
		"單價":    func(e *PositionTransaction, r *TradeRequest) { e.Price = nullDec("11") },
		"手續費":   func(e *PositionTransaction, r *TradeRequest) { e.Fee = mustDec("2") },
		"備註":    func(e *PositionTransaction, r *TradeRequest) { e.Note = "m" },
		"預計交割日": func(e *PositionTransaction, r *TradeRequest) { x := d.Add(24 * time.Hour); r.ExpectedSettleDate = &x },
		"ADJUSTMENT": func(e *PositionTransaction, r *TradeRequest) {
			e.EventType, e.TargetShares, e.TargetAvgCost, e.Shares, e.Price = PositionEventAdjustment, nullDec("2"), nullDec("10"),
				decimal.NullDecimal{}, decimal.NullDecimal{}
		},
	}
	for name, mutate := range mutations {
		e, req := base()
		mutate(&e, &req)
		if _, err := f.cash.ApplyTrade(f.ctx, f.pid, &e, 0, req); !errors.Is(err, ErrLedgerIdempotencyConflict) {
			t.Fatalf("同鍵改%s要衝突，得到 %v", name, err)
		}
	}
	// 稅只有賣出能填：另外登一筆賣出，同鍵改稅要衝突
	sellReq := TradeRequest{IdempotencyKey: "fp-sell", OperationCreatedAt: f.now, ExpectedSettleDate: &d}
	sell := PositionTransaction{Symbol: "2330", EventType: PositionEventSell, OccurredAt: f.at(12),
		Shares: nullDec("1"), Price: nullDec("10"), Tax: mustDec("1")}
	if _, err := f.cash.ApplyTrade(f.ctx, f.pid, &sell, 1, sellReq); err != nil {
		t.Fatal(err)
	}
	sell.Tax = mustDec("2")
	if _, err := f.cash.ApplyTrade(f.ctx, f.pid, &sell, 1, sellReq); !errors.Is(err, ErrLedgerIdempotencyConflict) {
		t.Fatalf("同鍵改稅要衝突，得到 %v", err)
	}
	adj := func() PositionTransaction {
		return PositionTransaction{Symbol: "2330", EventType: PositionEventAdjustment, OccurredAt: f.at(20),
			TargetShares: nullDec("5"), TargetAvgCost: nullDec("9"), Note: "對帳"}
	}
	a := adj()
	if _, err := applyEventKey(f, &a, 2, "adj"); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(e *PositionTransaction){
		"更正後股數":   func(e *PositionTransaction) { e.TargetShares = nullDec("6") },
		"更正後 AVG": func(e *PositionTransaction) { e.TargetAvgCost = nullDec("8") },
		"理由":      func(e *PositionTransaction) { e.Note = "別的" },
		"時間":      func(e *PositionTransaction) { e.OccurredAt = f.at(21) },
		"類型": func(e *PositionTransaction) {
			e.EventType, e.Shares, e.Price = PositionEventBuy, nullDec("1"), nullDec("1")
		},
	} {
		a := adj()
		mutate(&a)
		if _, err := applyEventKey(f, &a, 2, "adj"); !errors.Is(err, ErrLedgerIdempotencyConflict) {
			t.Fatalf("ADJUSTMENT 同鍵改%s要衝突，得到 %v", name, err)
		}
	}
	a = adj()
	if r, err := applyEventKey(f, &a, 2, "adj"); err != nil || !r.Replayed {
		t.Fatalf("ADJUSTMENT 同鍵同內容回原結果：%+v %v", r, err)
	}
}

// 預計交割日的必填邊界：成交早於切點可留空；等於切點、晚於切點未填回 SETTLEMENT_REQUIRED。
func TestLedgerSettleDateBoundary(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("1000")
	if _, err := f.trade(PositionEventBuy, "1", "10", "0", "0", -1, 0, ""); err != nil {
		t.Fatalf("早於切點可留空：%v", err)
	}
	_, err := f.trade(PositionEventBuy, "1", "10", "0", "0", 0, 1, "")
	asRejected(t, err, LedgerCodeSettlementRequired, false)
	_, err = f.trade(PositionEventBuy, "1", "10", "0", "0", 1, 1, "")
	asRejected(t, err, LedgerCodeSettlementRequired, false)
}

// 試算口徑（v0.11）：現金 1,000、明天生效的已確認付款 700、再試算後天交割的 500 買入 → 保守差額 −200。
func TestLedgerTradePreview(t *testing.T) {
	f := newLedgerFixture(t)
	nowMin := int(f.now.Sub(f.t0) / time.Minute)
	p, err := f.cash.PreviewTrade(f.ctx, f.pid, TradePreviewRequest{Side: "BUY", Shares: mustDec("1"), Price: mustDec("1")})
	if err != nil || p.Initialized {
		t.Fatalf("未開帳⛔ 不試算：%+v %v", p, err)
	}
	f.open("1000")
	buy, err := f.trade(PositionEventBuy, "7", "100", "0", "0", 10, 0, "b700")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.confirm(buy.Settlement, nowMin+24*60, 0, "s700"); err != nil {
		t.Fatal(err)
	}
	// 其他項：期限內的待收 50（不計入）、期限後的待付 300（不計入）、期限內的未來入金 20（不計入）
	sell, err := f.trade(PositionEventSell, "1", "50", "0", "0", 11, 1, "sell50")
	if err != nil {
		t.Fatal(err)
	}
	_ = sell
	late := f.now.Add(10 * 24 * time.Hour)
	lateBuy := PositionTransaction{Symbol: "2330", EventType: PositionEventBuy, OccurredAt: f.at(12),
		Shares: nullDec("3"), Price: nullDec("100")}
	if _, err := f.cash.ApplyTrade(f.ctx, f.pid, &lateBuy, 2, TradeRequest{IdempotencyKey: "late", OperationCreatedAt: f.now,
		ExpectedSettleDate: &late}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.cashEvent(CashEventDeposit, "20", nowMin+60, 0, "d20"); err != nil {
		t.Fatal(err)
	}
	settle := f.now.In(taipeiZone).Add(48 * time.Hour)
	settleDate := time.Date(settle.Year(), settle.Month(), settle.Day(), 0, 0, 0, 0, time.UTC)
	p, err = f.cash.PreviewTrade(f.ctx, f.pid, TradePreviewRequest{Side: "BUY", Shares: mustDec("5"), Price: mustDec("100"),
		SettleDate: &settleDate})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Initialized || p.NoDeadline || p.Balance.String() != "1000" || p.ScheduledOutflow.String() != "700" ||
		p.ScheduledOutflowCount != 1 || !p.PendingPay.IsZero() || p.ThisPayable.String() != "500" ||
		p.Conservative.String() != "-200" || p.PendingReceive.String() != "50" || p.ScheduledInflow.String() != "20" ||
		!p.AsOf.Equal(f.now) {
		t.Fatalf("試算：%+v", p)
	}
	// 沒填期限：所有預定流出與待付都扣（含期限之後的 300 待付）
	p, err = f.cash.PreviewTrade(f.ctx, f.pid, TradePreviewRequest{Side: "BUY", Shares: mustDec("5"), Price: mustDec("100")})
	if err != nil || !p.NoDeadline || p.PendingPay.String() != "300" || p.Conservative.String() != "-500" {
		t.Fatalf("沒填期限全扣：%+v %v", p, err)
	}
	// 賣出：這筆應收另列、⛔ 不計入
	p, err = f.cash.PreviewTrade(f.ctx, f.pid, TradePreviewRequest{Side: "SELL", Shares: mustDec("1"), Price: mustDec("100"),
		SettleDate: &settleDate})
	if err != nil || p.ThisReceivable.String() != "100" || !p.ThisPayable.IsZero() || p.Conservative.String() != "300" {
		t.Fatalf("賣出試算：%+v %v", p, err)
	}
}

// 期初待交割：切點前買 10 股、單價 100、手續費 10（持股已含），期初 10,000，登錄待付 1,010、切點後確認 → 現金 8,990。
func TestLedgerOpeningPendingSettlement(t *testing.T) {
	f := newLedgerFixture(t)
	pre, err := f.trade(PositionEventBuy, "10", "100", "10", "0", -60, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	f.open("10000")
	cands, err := f.cash.ListOpeningCandidates(f.ctx, f.pid, "", nil)
	if err != nil || !cands.Initialized || len(cands.Trades) != 1 || cands.Trades[0].ID != pre.Event.ID ||
		cands.Trades[0].Direction != SettlementPay || cands.Trades[0].Amount.String() != "1010" {
		t.Fatalf("期初候選：%+v %v", cands, err)
	}
	if other, _ := f.cash.ListOpeningCandidates(f.ctx, f.pid, "2317", nil); len(other.Trades) != 0 {
		t.Fatalf("依標的篩選：%+v", other)
	}
	from := f.at(-30)
	if later, _ := f.cash.ListOpeningCandidates(f.ctx, f.pid, "", &from); len(later.Trades) != 0 {
		t.Fatalf("依起始時間篩選：%+v", later)
	}
	events := f.count("position_transactions")
	req := TradeSettlementRequest{ExpectedSettleDate: f.at(2 * 24 * 60), IdempotencyKey: "opening-1", OperationCreatedAt: f.now}
	created, err := f.cash.CreateSettlementForTrade(f.ctx, f.pid, pre.Event.ID, req)
	if err != nil || created.Settlement.Amount.String() != "1010" {
		t.Fatalf("登錄期初待交割：%+v %v", created, err)
	}
	if again, err := f.cash.CreateSettlementForTrade(f.ctx, f.pid, pre.Event.ID, req); err != nil || !again.Replayed ||
		again.Settlement.ID != created.Settlement.ID {
		t.Fatalf("同鍵重送回原紀錄：%+v %v", again, err)
	}
	req.IdempotencyKey = "opening-2"
	if _, err := f.cash.CreateSettlementForTrade(f.ctx, f.pid, pre.Event.ID, req); !errors.Is(err, ErrSettlementExists) {
		t.Fatalf("他鍵補建要回 SETTLEMENT_EXISTS，得到 %v", err)
	}
	if _, err := f.confirm(created.Settlement, 60, 0, "settle-open"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.confirm(created.Settlement, 60, 0, "settle-open"); err != nil {
		t.Fatal(err)
	}
	pos, _ := f.pos.Get(f.ctx, f.pid, "2330")
	if f.balance() != "8990" || !pos.Shares.Equal(mustDec("10")) || f.count("position_transactions") != events ||
		f.count("position_trade_settlements") != 1 || f.count(`portfolio_cash_events WHERE event_type='SETTLEMENT'`) != 1 {
		t.Fatalf("現金 8990、股數 10、持股事件⛔ 沒有新增、待交割與交割各一筆：balance %s shares %s", f.balance(), pos.Shares)
	}
	if c, _ := f.cash.ListOpeningCandidates(f.ctx, f.pid, "", nil); len(c.Trades) != 0 {
		t.Fatalf("登錄後⛔ 不再是候選：%+v", c)
	}
}

// 新增的讀取：待交割附成交內容、缺口清單、交易流水帶撤銷時間與理由。
func TestLedgerReadsDecorated(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	buy, err := f.trade(PositionEventBuy, "2", "100", "1", "0", 5, 0, "b1")
	if err != nil {
		t.Fatal(err)
	}
	list, err := f.cash.ListSettlements(f.ctx, f.pid, "")
	if err != nil || len(list) != 1 || list[0].Trade == nil || list[0].Trade.Symbol != "2330" ||
		list[0].Trade.Shares.Decimal.String() != "2" || !list[0].Trade.OccurredAt.Equal(f.at(5)) {
		t.Fatalf("待交割附成交內容：%+v %v", list, err)
	}
	// 缺口：模擬舊版直接寫入的成交
	db := f.cash.(*positionRepo).db
	if _, err := db.Exec(db.Rebind(`INSERT INTO position_transactions(portfolio_id,symbol,event_type,occurred_at,shares,price,fee,tax,note)
		VALUES(?, '2317', 'BUY', ?, 1, 50, 0, 0, '')`), f.pid, f.at(6)); err != nil {
		t.Fatal(err)
	}
	gaps, err := f.cash.ListSettlementGaps(f.ctx, f.pid)
	if err != nil || len(gaps) != 1 || gaps[0].Symbol != "2317" || gaps[0].Amount.String() != "50" {
		t.Fatalf("缺口清單：%+v %v", gaps, err)
	}
	out, err := f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: buy.Event.ID, Reason: "錯登",
		ExpectedSettlementVersion: buy.Settlement.Version, IdempotencyKey: "c1", OperationCreatedAt: f.now})
	if err != nil {
		t.Fatal(err)
	}
	txs, err := f.pos.ListTransactions(f.ctx, f.pid, "2330", 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tx := range txs {
		if tx.ID == buy.Event.ID {
			found = true
			if !tx.CancelledAt.Valid || !tx.CancelReason.Valid || tx.CancelReason.String != "錯登" ||
				uint64(tx.CancelledByEventID.Int64) != out.CancelEvent {
				t.Fatalf("原成交帶撤銷時間與理由：%+v", tx)
			}
		}
	}
	if !found {
		t.Fatal("找不到原成交")
	}
}
