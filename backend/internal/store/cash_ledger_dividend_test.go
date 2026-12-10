package store

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

// T-098 7.4：人工現金股利、股利調整、撤銷超賣與 later_adjustments（store 層）。
// 含息價、應收股利與缺口的組合在 portfolio 套件與 handler 測；同一批測試在 scripts/test-cash-ledger-pg.sh 也會跑。

func exDay(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

func (f *ledgerFixture) dividend(symbol, ex, pay, amount, key string) (*DividendResult, error) {
	req := CreateDividendRequest{PortfolioID: f.pid, Symbol: symbol, ExDate: exDay(ex), Reason: "股利通知",
		Evidence: "集保通知書", IdempotencyKey: key, OperationCreatedAt: f.now}
	if pay != "" {
		d := exDay(pay)
		req.ExpectedPayDate = &d
	}
	if amount != "" {
		a := mustDec(amount)
		req.ExpectedAmount = &a
	}
	return f.cash.CreateDividend(f.ctx, req)
}

func (f *ledgerFixture) mustDividend(symbol, ex, pay, amount, key string) *Dividend {
	f.t.Helper()
	res, err := f.dividend(symbol, ex, pay, amount, key)
	if err != nil {
		f.t.Fatal(err)
	}
	return res.Dividend
}

func (f *ledgerFixture) receiveDividend(id uint64, amount string, at time.Time, seq int, key string) (*DividendResult, error) {
	return f.cash.ReceiveDividend(f.ctx, ReceiveDividendRequest{PortfolioID: f.pid, DividendID: id,
		DividendReceipt: DividendReceipt{Amount: mustDec(amount), EffectiveAt: at, EffectiveSeq: seq},
		Reason:          "入帳", Evidence: "存摺", IdempotencyKey: key, OperationCreatedAt: f.now})
}

func (f *ledgerFixture) cancelDividend(id uint64, reason, key string) (*DividendResult, error) {
	return f.cash.CancelDividend(f.ctx, CancelDividendRequest{PortfolioID: f.pid, DividendID: id, Reason: reason,
		IdempotencyKey: key, OperationCreatedAt: f.now})
}

func (f *ledgerFixture) dividendCorrection(ref uint64, amount string, at time.Time, seq int, key string) (*CashLedgerResult, error) {
	return f.cash.RecordCashEvent(f.ctx, CashEventRequest{PortfolioID: f.pid, EventType: CashEventCorrection,
		Amount: mustDec(amount), EffectiveAt: at, EffectiveSeq: seq, Reason: "股利更正", RefEventID: ref,
		IdempotencyKey: key, OperationCreatedAt: f.now})
}

func (f *ledgerFixture) listDividends(status string) []Dividend {
	f.t.Helper()
	rows, err := f.cash.ListDividends(f.ctx, f.pid, status)
	if err != nil {
		f.t.Fatal(err)
	}
	return rows
}

// 兩段式：登錄 → 入帳（實收跟預估不同）→ 現金；同鍵、換鍵重送；重複登錄；入帳時間的下限；入帳後⛔ 不能撤銷。
func TestDividendRegisterAndReceive(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	gross := mustDec("1050")
	pay := exDay("2026-12-20")
	exp := mustDec("1000")
	res, err := f.cash.CreateDividend(f.ctx, CreateDividendRequest{PortfolioID: f.pid, Symbol: " 2330 ", ExDate: exDay("2026-12-10"),
		ExpectedPayDate: &pay, ExpectedAmount: &exp, GrossAmount: &gross, DeductionNote: "二代健保 50",
		Reason: "股利通知", Evidence: "集保通知書", IdempotencyKey: "d1", OperationCreatedAt: f.now})
	if err != nil {
		t.Fatal(err)
	}
	d := res.Dividend
	if res.Replayed || d.Symbol != "2330" || d.ExDate != "2026-12-10" || d.ExpectedPayDate != "2026-12-20" ||
		d.Status != DividendStatusPending || d.ExpectedAmount.String() != "1000" || d.GrossAmount.Decimal.String() != "1050" ||
		d.CashEvent != nil || d.ReceivedAmount != nil || d.NetIncome != nil || !d.Overdue {
		// 讀取當下（fixture 的現在是 12-31）晚於預計發放日 12-20，待入帳就是逾期。
		t.Fatalf("登錄：%+v", d)
	}
	if f.balance() != "10000" {
		t.Fatalf("登錄權利⛔ 不動現金，餘額 %s", f.balance())
	}
	// 同鍵同內容：原結果；同鍵異內容：衝突。
	again, err := f.cash.CreateDividend(f.ctx, CreateDividendRequest{PortfolioID: f.pid, Symbol: " 2330 ", ExDate: exDay("2026-12-10"),
		ExpectedPayDate: &pay, ExpectedAmount: &exp, GrossAmount: &gross, DeductionNote: "二代健保 50",
		Reason: "股利通知", Evidence: "集保通知書", IdempotencyKey: "d1", OperationCreatedAt: f.now})
	if err != nil || !again.Replayed || again.Dividend.ID != d.ID {
		t.Fatalf("同鍵重送：%+v %v", again, err)
	}
	if _, err := f.dividend("2330", "2026-12-10", "2026-12-21", "1000", "d1"); !errors.Is(err, ErrLedgerIdempotencyConflict) {
		t.Fatalf("同鍵異內容：%v", err)
	}
	// 同一標的同一除息日、換鍵：DIVIDEND_EXISTS（帶既有權利的 ID），是這把鍵的終態拒絕。
	_, err = f.dividend("2330", "2026-12-10", "2026-12-20", "1000", "d2")
	rej := asRejected(t, err, LedgerCodeDividendExists, false)
	if rej.Details["dividend_id"] != d.ID {
		t.Fatalf("DIVIDEND_EXISTS 要帶既有權利：%+v", rej.Details)
	}
	if f.count(`portfolio_dividends`) != 1 {
		t.Fatal("重複登錄⛔ 不能寫入")
	}

	// 入帳時間早於除息日的台北 00:00：拒絕。
	_, err = f.receiveDividend(d.ID, "980", taipeiAt(2026, 12, 9, 23, 59, 59), 0, "r0")
	asRejected(t, err, LedgerCodeInvalid, false)
	// 實收 980（跟預估 1000 不同）。
	got, err := f.receiveDividend(d.ID, "980", taipeiAt(2026, 12, 20, 10, 0, 0), 0, "r1")
	if err != nil {
		t.Fatal(err)
	}
	ce := got.Dividend.CashEvent
	if got.Dividend.Status != DividendStatusReceived || ce == nil || ce.EventType != CashEventDividend || ce.Amount.String() != "980" ||
		!ce.DividendID.Valid || uint64(ce.DividendID.Int64) != d.ID || got.Dividend.NetIncome.String() != "980" ||
		got.Account == nil || got.Account.Balance.String() != "10980" {
		t.Fatalf("入帳：%+v %+v", got.Dividend, got.Account)
	}
	// 換鍵同內容：回原結果、⛔ 不再寫一筆；換鍵不同內容：DIVIDEND_NOT_PENDING。
	same, err := f.receiveDividend(d.ID, "980", taipeiAt(2026, 12, 20, 10, 0, 0), 0, "r2")
	if err != nil || !same.Replayed || same.Dividend.CashEvent.ID != ce.ID {
		t.Fatalf("換鍵同內容：%+v %v", same, err)
	}
	_, err = f.receiveDividend(d.ID, "990", taipeiAt(2026, 12, 20, 10, 0, 0), 0, "r3")
	asRejected(t, err, LedgerCodeDividendNotPending, false)
	if n := f.count(`portfolio_cash_events WHERE event_type='DIVIDEND'`); n != 1 || f.balance() != "10980" {
		t.Fatalf("只入帳一次：%d %s", n, f.balance())
	}
	// 已入帳⛔ 不能撤銷。
	_, err = f.cancelDividend(d.ID, "錯登", "c1")
	asRejected(t, err, LedgerCodeDividendNotPending, false)
	if rows := f.listDividends(DividendStatusReceived); len(rows) != 1 || rows[0].ID != d.ID {
		t.Fatalf("清單（已入帳）：%+v", rows)
	}
	if rows := f.listDividends(DividendStatusPending); len(rows) != 0 {
		t.Fatalf("清單（待入帳）：%+v", rows)
	}
	if _, err := f.cash.ListDividends(f.ctx, f.pid, "LATE"); !errors.Is(err, ErrLedgerInvalidInput) {
		t.Fatalf("不支援的狀態：%v", err)
	}
}

// 撤銷：只撤待入帳；同理由換鍵回原結果；撤銷後可重新登錄同一標的同一除息日；撤銷與入帳互斥。
func TestDividendCancel(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	d := f.mustDividend("2330", "2026-12-10", "2026-12-20", "1000", "d1")
	if _, err := f.cancelDividend(d.ID, " ", "c0"); !errors.Is(err, ErrCashInvalidEvent) {
		t.Fatalf("撤銷理由必填：%v", err)
	}
	res, err := f.cancelDividend(d.ID, "公司取消配息", "c1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Dividend.Status != DividendStatusCancelled || res.Dividend.Cancel == nil || res.Dividend.Cancel.Reason != "公司取消配息" {
		t.Fatalf("撤銷：%+v", res.Dividend)
	}
	if again, err := f.cancelDividend(d.ID, "公司取消配息", "c2"); err != nil || !again.Replayed {
		t.Fatalf("同理由換鍵：%+v %v", again, err)
	}
	_, err = f.cancelDividend(d.ID, "別的理由", "c3")
	asRejected(t, err, LedgerCodeDividendNotPending, false)
	_, err = f.receiveDividend(d.ID, "1000", taipeiAt(2026, 12, 20, 10, 0, 0), 0, "r1")
	asRejected(t, err, LedgerCodeDividendNotPending, false)
	if f.balance() != "10000" {
		t.Fatalf("撤銷後⛔ 不能入帳：%s", f.balance())
	}
	// 撤銷之後可以重新登錄。
	d2 := f.mustDividend("2330", "2026-12-10", "2026-12-21", "900", "d2")
	if d2.ID == d.ID || d2.Status != DividendStatusPending {
		t.Fatalf("重新登錄：%+v", d2)
	}
	if rows := f.listDividends(""); len(rows) != 2 || rows[0].ID != d2.ID {
		t.Fatalf("清單（同除息日，新的在前）：%+v", rows)
	}
	if _, err := f.cancelDividend(999999, "x", "c9"); !errors.Is(err, ErrDividendNotFound) {
		t.Fatalf("找不到權利：%v", err)
	}
}

// 登錄的檢查：要先開帳；除息日⛔ 不能早於期初切點的台北日期；發放日⛔ 不能早於除息日；理由與憑證必填。
func TestDividendCreateRules(t *testing.T) {
	f := newLedgerFixture(t)
	_, err := f.dividend("2330", "2026-12-10", "2026-12-20", "1000", "n1")
	asRejected(t, err, LedgerCodeAccountMissing, false)
	f.open("10000") // 期初切點 12-01 09:00（台北）
	_, err = f.dividend("2330", "2026-11-30", "2026-12-20", "1000", "n2")
	asRejected(t, err, LedgerCodeInvalid, false)
	if _, err := f.dividend("2330", "2026-12-01", "2026-12-20", "1000", "n3"); err != nil {
		t.Fatalf("除息日等於切點的台北日期可以：%v", err)
	}
	if _, err := f.dividend("2317", "2026-12-10", "2026-12-09", "1000", "n4"); !errors.Is(err, ErrCashInvalidEvent) {
		t.Fatalf("發放日早於除息日：%v", err)
	}
	if _, err := f.dividend("2317", "2026-12-10", "", "1000", "n5"); !errors.Is(err, ErrCashInvalidEvent) {
		t.Fatalf("分兩步時發放日必填：%v", err)
	}
	if _, err := f.dividend("2317", "2026-12-10", "2026-12-20", "", "n6"); !errors.Is(err, ErrCashInvalidEvent) {
		t.Fatalf("分兩步時預估淨額必填：%v", err)
	}
	if _, err := f.dividend("2317", "2026-12-10", "2026-12-20", "0", "n7"); !errors.Is(err, ErrCashInvalidEvent) {
		t.Fatalf("預估淨額要 > 0：%v", err)
	}
	pay, exp := exDay("2026-12-20"), mustDec("1")
	if _, err := f.cash.CreateDividend(f.ctx, CreateDividendRequest{PortfolioID: f.pid, Symbol: "2317", ExDate: exDay("2026-12-10"),
		ExpectedPayDate: &pay, ExpectedAmount: &exp, Reason: "通知", IdempotencyKey: "n8", OperationCreatedAt: f.now}); !errors.Is(err, ErrCashInvalidEvent) {
		t.Fatalf("憑證必填：%v", err)
	}
	// 收到才登錄：入帳時間早於期初切點（除息日 12-01、入帳 12-01 08:00 台北）。
	_, err = f.cash.CreateDividend(f.ctx, CreateDividendRequest{PortfolioID: f.pid, Symbol: "2317", ExDate: exDay("2026-12-01"),
		Reason: "通知", Evidence: "存摺", IdempotencyKey: "n9", OperationCreatedAt: f.now,
		Received: &DividendReceipt{Amount: mustDec("10"), EffectiveAt: taipeiAt(2026, 12, 1, 8, 0, 0)}})
	asRejected(t, err, LedgerCodeInvalid, false)
	if f.count(`portfolio_dividends WHERE symbol='2317'`) != 0 {
		t.Fatal("被拒的登錄⛔ 不能留下權利列")
	}
}

// 收到才登錄跟「先登錄、再用同樣的實收與時間確認入帳」結果一致（v0.35 P3）。
func TestDividendRegisterWithReceiptMatchesTwoStep(t *testing.T) {
	at := taipeiAt(2026, 12, 15, 10, 0, 0)
	run := func(oneStep bool) (*Dividend, []ValuationDividend, string) {
		f := newLedgerFixture(t)
		f.open("10000")
		var d *Dividend
		if oneStep {
			res, err := f.cash.CreateDividend(f.ctx, CreateDividendRequest{PortfolioID: f.pid, Symbol: "2330",
				ExDate: exDay("2026-12-10"), Reason: "股利通知", Evidence: "集保通知書", IdempotencyKey: "d1", OperationCreatedAt: f.now,
				Received: &DividendReceipt{Amount: mustDec("500"), EffectiveAt: at, EffectiveSeq: 1}})
			if err != nil {
				t.Fatal(err)
			}
			d = res.Dividend
		} else {
			reg := f.mustDividend("2330", "2026-12-10", "2026-12-15", "500", "d1")
			res, err := f.cash.ReceiveDividend(f.ctx, ReceiveDividendRequest{PortfolioID: f.pid, DividendID: reg.ID,
				DividendReceipt: DividendReceipt{Amount: mustDec("500"), EffectiveAt: at, EffectiveSeq: 1},
				Reason:          "股利通知", Evidence: "集保通知書", IdempotencyKey: "r1", OperationCreatedAt: f.now})
			if err != nil {
				t.Fatal(err)
			}
			d = res.Dividend
		}
		var facts []ValuationDividend
		for _, asOf := range []time.Time{taipeiAt(2026, 12, 12, 9, 0, 0), taipeiAt(2026, 12, 15, 9, 0, 0), taipeiAt(2026, 12, 16, 9, 0, 0)} {
			facts = append(facts, f.valuation(asOf, nil).Dividends...)
		}
		return d, facts, f.balance()
	}
	a, af, ab := run(true)
	b, bf, bb := run(false)
	norm := func(d *Dividend) []any {
		return []any{d.Symbol, d.ExDate, d.ExpectedPayDate, d.ExpectedAmount.String(), d.Status, d.CashEvent.Amount.String(),
			d.CashEvent.EffectiveAt, d.CashEvent.EffectiveSeq, d.NetIncome.String(), d.Overdue}
	}
	if !reflect.DeepEqual(norm(a), norm(b)) || ab != bb {
		t.Fatalf("收到才登錄跟分兩步要一致：\n%v %s\n%v %s", norm(a), ab, norm(b), bb)
	}
	for i := range af {
		af[i].DividendID, af[i].CashEventID = 0, 0
	}
	for i := range bf {
		bf[i].DividendID, bf[i].CashEventID = 0, 0
	}
	if !reflect.DeepEqual(af, bf) || len(af) != 3 {
		t.Fatalf("估值事實要一致：\n%+v\n%+v", af, bf)
	}
}

// 收到才登錄之後，用同樣的入帳內容換鍵確認：回原結果（指紋跟分兩步相同）。
func TestDividendRegisterWithReceiptThenReceiveSameContent(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	at := taipeiAt(2026, 12, 15, 10, 0, 0)
	res, err := f.cash.CreateDividend(f.ctx, CreateDividendRequest{PortfolioID: f.pid, Symbol: "2330",
		ExDate: exDay("2026-12-10"), Reason: "入帳", Evidence: "存摺", IdempotencyKey: "d1", OperationCreatedAt: f.now,
		Received: &DividendReceipt{Amount: mustDec("500"), EffectiveAt: at}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Dividend.ExpectedPayDate != "2026-12-15" || res.Dividend.ExpectedAmount.String() != "500" {
		t.Fatalf("補值：%+v", res.Dividend)
	}
	again, err := f.receiveDividend(res.Dividend.ID, "500", at, 0, "r1")
	if err != nil || !again.Replayed || again.Dividend.CashEvent.ID != res.Dividend.CashEvent.ID {
		t.Fatalf("同內容換鍵確認：%+v %v", again, err)
	}
}

// 股利調整：只能直接引用 DIVIDEND、要嚴格排在原股利之後；收益 ＝ 股利 ＋ 調整，各計一次（v0.35／v0.36）。
func TestDividendCorrectionRules(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	d := f.mustDividend("2330", "2026-12-10", "2026-12-20", "100", "d1")
	recvAt := taipeiAt(2026, 12, 20, 10, 0, 0)
	rres, err := f.receiveDividend(d.ID, "100", recvAt, 1, "r1")
	if err != nil {
		t.Fatal(err)
	}
	div := rres.Dividend.CashEvent
	asOf := taipeiAt(2026, 12, 21, 9, 0, 0)
	income := func() string {
		t.Helper()
		v := f.valuation(asOf, nil)
		if len(v.Dividends) != 1 || !v.Dividends[0].Received {
			t.Fatalf("估值：%+v", v.Dividends)
		}
		return v.Dividends[0].ReceivedIncome.String()
	}
	if income() != "100" {
		t.Fatal("更正前收益 100")
	}

	// 提早生效、同時但次序在前、同時同次序：都拒絕，細節帶原股利的事件、時間、次序。
	for i, c := range []struct {
		at  time.Time
		seq int
	}{{taipeiAt(2026, 12, 19, 10, 0, 0), 5}, {recvAt, 0}, {recvAt, 1}} {
		_, err := f.dividendCorrection(div.ID, "-20", c.at, c.seq, "bad"+string(rune('a'+i)))
		rej := asRejected(t, err, LedgerCodeInvalid, false)
		if rej.Details["rule"] != InvalidRuleDividendCorrectionOrder || rej.Details["dividend_cash_event_id"] != div.ID ||
			rej.Details["dividend_effective_seq"] != 1 || rej.Details["dividend_effective_at"] != recvAt.UTC().Format(time.RFC3339) {
			t.Fatalf("第 %d 例的細節：%+v", i, rej.Details)
		}
	}
	if f.balance() != "10100" || income() != "100" {
		t.Fatalf("被拒的更正⛔ 不動現金與收益：%s", f.balance())
	}
	// 同時、次序較大：可以。
	adj, err := f.dividendCorrection(div.ID, "-20", recvAt, 2, "ok1")
	if err != nil {
		t.Fatal(err)
	}
	if f.balance() != "10080" || income() != "80" {
		t.Fatalf("更正後收益 80：%s", f.balance())
	}
	rows := f.listDividends("")
	if len(rows) != 1 || rows[0].ReceivedAmount.String() != "100" || rows[0].AdjustmentTotal.String() != "-20" ||
		rows[0].NetIncome.String() != "80" || len(rows[0].Adjustments) != 1 || rows[0].Adjustments[0].ID != adj.Event.ID {
		t.Fatalf("清單的收益：%+v", rows)
	}
	// 引用股利調整（更正鏈）：拒絕。
	_, err = f.dividendCorrection(adj.Event.ID, "5", taipeiAt(2026, 12, 22, 10, 0, 0), 0, "chain")
	if rej := asRejected(t, err, LedgerCodeInvalid, false); rej.Details["rule"] != InvalidRuleDividendCorrectionChain {
		t.Fatalf("更正鏈：%+v", rej.Details)
	}
	// 只有 CORRECTION 能引用 DIVIDEND。
	_, err = f.cash.RecordCashEvent(f.ctx, CashEventRequest{PortfolioID: f.pid, EventType: CashEventDeposit, Amount: mustDec("5"),
		EffectiveAt: taipeiAt(2026, 12, 22, 10, 0, 0), RefEventID: div.ID, IdempotencyKey: "dep", OperationCreatedAt: f.now})
	if rej := asRejected(t, err, LedgerCodeInvalid, false); rej.Details["rule"] != InvalidRuleDividendRefType {
		t.Fatalf("入金引用股利：%+v", rej.Details)
	}

	// 正差額：入帳 100、更正 +15 → 115。
	d2 := f.mustDividend("2317", "2026-12-10", "2026-12-20", "100", "d2")
	r2, err := f.receiveDividend(d2.ID, "100", recvAt, 3, "r2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.dividendCorrection(r2.Dividend.CashEvent.ID, "15", taipeiAt(2026, 12, 20, 11, 0, 0), 0, "ok2"); err != nil {
		t.Fatal(err)
	}
	for _, row := range f.listDividends("") {
		if row.Symbol == "2317" && row.NetIncome.String() != "115" {
			t.Fatalf("正差額：%+v", row)
		}
	}
	// 估值：更正生效之前回查，收益只算 DIVIDEND。
	v := f.valuation(taipeiAt(2026, 12, 20, 10, 30, 0), nil)
	for _, vd := range v.Dividends {
		if vd.Symbol == "2317" && vd.ReceivedIncome.String() != "100" {
			t.Fatalf("更正生效之前：%+v", vd)
		}
	}
}

// 估值的股利事實：除息日之前⛔ 不列；上界之後的入帳、撤銷⛔ 不影響重現；已入帳、現金待生效用實收淨額。
func TestDividendValuationFactsAndBounds(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("10000")
	a := f.mustDividend("2330", "2026-12-10", "2026-12-20", "1000", "a")
	b := f.mustDividend("2317", "2026-12-10", "2026-12-20", "300", "b")
	if v := f.valuation(taipeiAt(2026, 12, 9, 23, 59, 59), nil); len(v.Dividends) != 0 {
		t.Fatalf("除息日之前⛔ 不該列出：%+v", v.Dividends)
	}
	asOf := taipeiAt(2026, 12, 15, 9, 0, 0)
	first := f.valuation(asOf, nil)
	if len(first.Dividends) != 2 || first.Bounds.DividendID != b.ID || first.Dividends[0].Received || first.Dividends[1].Received {
		t.Fatalf("除息之後、入帳之前：%+v %+v", first.Dividends, first.Bounds)
	}
	// 上界之後：a 入帳（生效時間早於 T）、b 撤銷。
	if _, err := f.receiveDividend(a.ID, "990", taipeiAt(2026, 12, 14, 10, 0, 0), 0, "ra"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.cancelDividend(b.ID, "取消", "cb"); err != nil {
		t.Fatal(err)
	}
	if again := f.valuation(asOf, &first.Bounds); !reflect.DeepEqual(again, first) {
		t.Fatalf("帶原上界要重現：\n%+v\n%+v", again, first)
	}
	now := f.valuation(asOf, nil)
	if len(now.Dividends) != 1 || !now.Dividends[0].Received || now.Dividends[0].ReceivedIncome.String() != "990" ||
		now.Cash.String() != "10990" {
		t.Fatalf("不帶上界：%+v %s", now.Dividends, now.Cash)
	}
	// 已確認入帳、現金生效時間晚於 T：列出實收淨額、Received=false。
	c := f.mustDividend("2454", "2026-12-10", "2026-12-20", "200", "c")
	if _, err := f.receiveDividend(c.ID, "190", taipeiAt(2026, 12, 25, 10, 0, 0), 0, "rc"); err != nil {
		t.Fatal(err)
	}
	for _, vd := range f.valuation(asOf, nil).Dividends {
		if vd.Symbol == "2454" && (vd.Received || vd.CashEventID == 0 || vd.ReceivedAmount.String() != "190" || vd.CashEffectiveAt == nil) {
			t.Fatalf("現金待生效：%+v", vd)
		}
	}
}

// rawSell 模擬舊版：直接寫一筆 SELL、⛔ 沒有待交割列。
func (f *ledgerFixture) rawSell(symbol string, min int, shares, price string) uint64 {
	f.t.Helper()
	db := f.cash.(*positionRepo).db
	tx, err := db.Beginx()
	if err != nil {
		f.t.Fatal(err)
	}
	id, err := insertReturningID(f.ctx, tx, db.DriverName(), `INSERT INTO position_transactions(portfolio_id,symbol,event_type,occurred_at,shares,price,fee,tax,note)
			VALUES(?, ?, 'SELL', ?, ?, ?, 0, 0, '')`, f.pid, symbol, f.at(min), mustDec(shares), mustDec(price))
	if err != nil {
		f.t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// 撤銷超賣（7.4 C）：代碼、細節（賣出有待交割與沒有待交割），重送回同樣的細節。
func TestCancelCausesOversellDetails(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("100000")
	b1, err := f.trade(PositionEventBuy, "100", "10", "0", "0", 1, 0, "b1")
	if err != nil {
		t.Fatal(err)
	}
	s1, err := f.trade(PositionEventSell, "60", "12", "0", "0", 2, 1, "s1")
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: b1.Event.ID, Reason: "錯登",
		ExpectedSettlementVersion: b1.Settlement.Version, IdempotencyKey: "c1", OperationCreatedAt: f.now})
	rej := asRejected(t, err, LedgerCodeCancelCausesOversell, false)
	want := map[string]any{"symbol": "2330", "sell_event_id": s1.Event.ID, "sell_occurred_at": f.at(2).UTC().Format(time.RFC3339),
		"sell_shares": "60", "available_shares": "0", "settlement_id": s1.Settlement.ID}
	if !reflect.DeepEqual(rej.Details, want) {
		t.Fatalf("細節：\n%+v\n%+v", rej.Details, want)
	}
	// 重送：同樣的代碼與細節（從登記讀回，數字是 JSON 的 float64）。
	_, err = f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: b1.Event.ID, Reason: "錯登",
		ExpectedSettlementVersion: b1.Settlement.Version, IdempotencyKey: "c1", OperationCreatedAt: f.now})
	again := asRejected(t, err, LedgerCodeCancelCausesOversell, true)
	if again.Details["sell_event_id"] != float64(s1.Event.ID) || again.Details["settlement_id"] != float64(s1.Settlement.ID) ||
		again.Details["sell_shares"] != "60" || !errors.Is(err, ErrCancelCausesOversell) {
		t.Fatalf("重送的細節：%+v", again.Details)
	}

	// 賣出沒有待交割列（舊版寫出的缺口賣出）：細節⛔ 不帶 settlement_id。
	g := newLedgerFixture(t)
	g.open("100000")
	gb, err := g.trade(PositionEventBuy, "100", "10", "0", "0", 1, 0, "b1")
	if err != nil {
		t.Fatal(err)
	}
	sellID := g.rawSell("2330", 3, "100", "12")
	g.syncProjection("2330")
	_, err = g.cash.CancelTrade(g.ctx, CancelTradeRequest{PortfolioID: g.pid, TradeEventID: gb.Event.ID, Reason: "錯登",
		ExpectedSettlementVersion: gb.Settlement.Version, IdempotencyKey: "c1", OperationCreatedAt: g.now})
	rej = asRejected(t, err, LedgerCodeCancelCausesOversell, false)
	if _, has := rej.Details["settlement_id"]; has || rej.Details["sell_event_id"] != sellID || rej.Details["available_shares"] != "0" {
		t.Fatalf("沒有待交割的賣出：%+v", rej.Details)
	}
}

func (f *ledgerFixture) adjust(symbol string, at time.Time, shares, avg string, version int64, key string) *TradeResult {
	f.t.Helper()
	res, err := f.cash.ApplyTrade(f.ctx, f.pid, &PositionTransaction{Symbol: symbol, EventType: PositionEventAdjustment,
		OccurredAt: at, TargetShares: nullDec(shares), TargetAvgCost: nullDec(avg), Note: "配股"},
		version, TradeRequest{IdempotencyKey: key, OperationCreatedAt: f.now})
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

func (f *ledgerFixture) tradeAt(typ string, at time.Time, shares, price string, version int64, key string) *TradeResult {
	f.t.Helper()
	settle := at.Add(48 * time.Hour)
	res, err := f.cash.ApplyTrade(f.ctx, f.pid, &PositionTransaction{Symbol: "2330", EventType: typ, OccurredAt: at,
		Shares: nullDec(shares), Price: nullDec(price), Fee: mustDec("0"), Tax: mustDec("0")},
		version, TradeRequest{IdempotencyKey: key, OperationCreatedAt: f.now, ExpectedSettleDate: &settle})
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

// 配股用 ADJUSTMENT（7.4 B）：除權日 13:30:00、目標值含當天上午的買賣；除權前後的持股；
// 之後補登或撤銷早於 ADJUSTMENT 的成交回 later_adjustments（回應當下重新計算，重送也一樣）。
func TestStockDividendAdjustmentAndLaterAdjustments(t *testing.T) {
	f := newLedgerFixture(t)
	f.open("1000000")
	b1 := f.tradeAt(PositionEventBuy, taipeiAt(2026, 12, 2, 10, 0, 0), "1000", "100", 0, "b1")
	if len(b1.LaterAdjustments) != 0 || b1.LaterAdjustments == nil {
		t.Fatalf("沒有 ADJUSTMENT 時是空陣列：%+v", b1.LaterAdjustments)
	}
	// 除權日 12-10 上午買 100 股 @ 90：13:30 那一刻 1100 股、總成本 109000。
	f.tradeAt(PositionEventBuy, taipeiAt(2026, 12, 10, 10, 0, 0), "100", "90", 1, "b2")
	exRight := taipeiAt(2026, 12, 10, 13, 30, 0)
	// 配股 55 股：1155 股，AVG ＝ 109000 ÷ 1155 ＝ 94.3723（4 位）。
	adj := f.adjust("2330", exRight, "1155", "94.3723", 2, "adj")
	if adj.Position.Shares.String() != "1155" || adj.Position.AvgCost.String() != "94.3723" || !adj.Position.RealizedPnL.IsZero() {
		t.Fatalf("配股後：%+v", adj.Position)
	}
	f.candle("2330", taipeiAt(2026, 12, 9, 0, 0, 0), "110")
	f.candle("2330", taipeiAt(2026, 12, 10, 0, 0, 0), "105")
	morning := f.valuation(taipeiAt(2026, 12, 10, 10, 30, 0), nil)
	if len(morning.Holdings) != 1 || morning.Holdings[0].Shares.String() != "1100" || morning.Holdings[0].Candle.Date != "2026-12-09" {
		t.Fatalf("除權日 10:30：舊股數 × 含權價：%+v", morning.Holdings)
	}
	after := f.valuation(exRight, nil)
	if after.Holdings[0].Shares.String() != "1155" || after.Holdings[0].Candle.Date != "2026-12-10" {
		t.Fatalf("除權日 13:30：新股數 × 除權日收盤：%+v", after.Holdings)
	}

	// 之後的成交：空陣列。
	late := f.tradeAt(PositionEventSell, taipeiAt(2026, 12, 11, 10, 0, 0), "55", "106", 3, "s1")
	if len(late.LaterAdjustments) != 0 {
		t.Fatalf("ADJUSTMENT 之後的成交⛔ 不該提示：%+v", late.LaterAdjustments)
	}
	// 補登早於 ADJUSTMENT 的成交：提示；重放後股數仍是 ADJUSTMENT 的目標值往後算（1155 − 55）。
	back := f.tradeAt(PositionEventBuy, taipeiAt(2026, 12, 3, 10, 0, 0), "10", "100", 4, "b3")
	if len(back.LaterAdjustments) != 1 || back.LaterAdjustments[0].EventID != adj.Event.ID ||
		!back.LaterAdjustments[0].OccurredAt.Equal(exRight) || back.Position.Shares.String() != "1100" {
		t.Fatalf("補登：%+v %+v", back.LaterAdjustments, back.Position)
	}
	replay := f.tradeAt(PositionEventBuy, taipeiAt(2026, 12, 3, 10, 0, 0), "10", "100", 4, "b3")
	if !replay.Replayed || !reflect.DeepEqual(replay.LaterAdjustments, back.LaterAdjustments) {
		t.Fatalf("重送同樣的提示：%+v", replay)
	}
	// 撤銷早於 ADJUSTMENT 的成交：提示。
	c, err := f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: back.Event.ID, Reason: "錯登",
		ExpectedSettlementVersion: back.Settlement.Version, IdempotencyKey: "c1", OperationCreatedAt: f.now})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.LaterAdjustments) != 1 || c.LaterAdjustments[0].EventID != adj.Event.ID {
		t.Fatalf("撤銷：%+v", c.LaterAdjustments)
	}

	// v0.36：首次成交沒有提示 → 新增一筆更晚的 ADJUSTMENT → 原鍵重送：只寫一次、回應出現新的提示。
	pos, _ := f.pos.Get(f.ctx, f.pid, "2330")
	first := f.tradeAt(PositionEventBuy, taipeiAt(2026, 12, 12, 10, 0, 0), "5", "100", pos.Version, "b5")
	if len(first.LaterAdjustments) != 0 {
		t.Fatalf("首次：%+v", first.LaterAdjustments)
	}
	adj2 := f.adjust("2330", taipeiAt(2026, 12, 13, 13, 30, 0), "1200", "95", first.Position.Version, "adj2")
	events := f.count("position_transactions")
	again := f.tradeAt(PositionEventBuy, taipeiAt(2026, 12, 12, 10, 0, 0), "5", "100", pos.Version, "b5")
	if !again.Replayed || f.count("position_transactions") != events || len(again.LaterAdjustments) != 1 ||
		again.LaterAdjustments[0].EventID != adj2.Event.ID {
		t.Fatalf("原鍵重送：%+v", again)
	}
}
