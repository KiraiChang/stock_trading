package portfolio

import (
	"context"
	"testing"
	"time"

	"github.com/trading/backend/internal/store"
)

// T-098 7.4：應收股利看那一檔實際用的價格是否含息（7.4.1 v0.35），以及 DIVIDEND_OVERDUE、
// DIVIDEND_RECEIVED_BEFORE_EX_PRICE。除息日 2026-12-10 是週四。

// dividendFacts：持有 2330 1000 股、現金 100000，一筆 2330 的股利權利（除息 12-10、發放 12-20、預估 3000）。
func dividendFacts(asOf time.Time, candleDate string, d store.ValuationDividend) *store.LedgerValuation {
	open := tpe(2026, 12, 1, 9, 0, 0).UTC()
	h := store.ValuationHolding{Symbol: "2330", Shares: dec("1000"), AvgCost: dec("100")}
	if candleDate != "" {
		h.Candle = &store.ValuationCandle{Date: candleDate, Close: dec("103")}
	}
	if d.Symbol == "" {
		d.Symbol = "2330"
	}
	if d.ExDate == "" {
		d.ExDate, d.ExpectedPayDate, d.ExpectedAmount = "2026-12-10", "2026-12-20", dec("3000")
	}
	if d.DividendID == 0 {
		d.DividendID = 7
	}
	return &store.LedgerValuation{
		PortfolioID: 1, Currency: "TWD", AsOf: asOf.UTC(), Opened: true, OpeningEffectiveAt: &open, Cash: dec("100000"),
		Holdings: []store.ValuationHolding{h}, Settlements: []store.ValuationSettlement{}, SettlementGaps: []store.SettlementTrade{},
		Dividends: []store.ValuationDividend{d},
	}
}

func gapCodes(v *Valuation) []string {
	out := []string{}
	for _, g := range v.Gaps {
		out = append(out, g.Code)
	}
	return out
}

func TestComposeDividendReceivable(t *testing.T) {
	ctx := context.Background()
	j := fakeJudge{}
	compose := func(asOf time.Time, candle string, d store.ValuationDividend) *Valuation {
		return ComposeValuation(dividendFacts(asOf, candle, d), ComputeMarketDates(ctx, j, asOf))
	}
	navText := func(v *Valuation) string {
		if v.NAV == nil {
			return "<nil>"
		}
		return v.NAV.String()
	}

	// 除息日 13:30 之前：用前一交易日（含息）收盤、狀態 ok → 股利已在股價裡，⛔ 不算應收。
	v := compose(tpe(2026, 12, 10, 10, 0, 0), "2026-12-09", store.ValuationDividend{})
	if !v.DividendReceivable.IsZero() || navText(v) != "203000" || len(v.Dividends) != 1 || v.Dividends[0].Included ||
		!v.Dividends[0].InPrice {
		t.Fatalf("除息日 10:00：%s %+v %+v", navText(v), v.DividendReceivable, v.Dividends)
	}
	// 13:30 起、除息日的日 K 已入庫：算應收。
	v = compose(tpe(2026, 12, 10, 13, 30, 0), "2026-12-10", store.ValuationDividend{})
	if v.DividendReceivable.String() != "3000" || navText(v) != "206000" || !v.Dividends[0].Included || v.Dividends[0].InPrice {
		t.Fatalf("除息日 13:30：%s %+v", navText(v), v.Dividends)
	}
	// 盤後、除息日的日 K 還沒入庫（awaiting，那一檔⛔ 不算進淨值）：應收照算，已知合計 ＝ 現金 ＋ 應收。
	v = compose(tpe(2026, 12, 10, 14, 0, 0), "2026-12-09", store.ValuationDividend{})
	if v.DividendReceivable.String() != "3000" || v.KnownTotal.String() != "103000" || v.NAV != nil ||
		len(v.Gaps) != 1 || v.Gaps[0].Code != GapPriceAwaitingToday {
		t.Fatalf("盤後未入庫：%s %v", v.KnownTotal, gapCodes(v))
	}

	// 除息日 10:00 已入帳（現金含股利）、11:00 查仍是含息價：缺口、nav null、已知合計扣掉股利（含調整）。
	received := store.ValuationDividend{CashEventID: 9, ReceivedAmount: dec("3000"), Received: true, ReceivedIncome: dec("2980")}
	f := dividendFacts(tpe(2026, 12, 10, 11, 0, 0), "2026-12-09", received)
	f.Cash = dec("102980")
	v = ComposeValuation(f, ComputeMarketDates(ctx, j, f.AsOf))
	if v.NAV != nil || v.KnownTotal.String() != "203000" || len(v.Gaps) != 1 || v.Gaps[0].Code != GapDividendReceivedBeforeExPrice ||
		v.Gaps[0].DividendID != 7 || str(v.Gaps[0].PriceDate) != "2026-12-09" || len(v.Excluded) != 1 || v.Excluded[0] != "dividend:7" ||
		len(v.Dividends) != 0 || !v.DividendReceivable.IsZero() {
		t.Fatalf("已入帳卻仍含息：%s %v %v", v.KnownTotal, gapCodes(v), v.Excluded)
	}
	// 同一筆已入帳，13:30 起換成除息日的日 K：缺口消失、淨值 ＝ 現金（含股利）＋ 除息後市值。
	f = dividendFacts(tpe(2026, 12, 10, 13, 30, 0), "2026-12-10", received)
	f.Cash = dec("102980")
	if v = ComposeValuation(f, ComputeMarketDates(ctx, j, f.AsOf)); navText(v) != "205980" || len(v.Gaps) != 0 {
		t.Fatalf("已入帳、除息後的價格：%s %v", navText(v), gapCodes(v))
	}

	// 逾期：發放日當天還不算；隔天仍待入帳列 DIVIDEND_OVERDUE，預估淨額照樣算進已知合計。
	if v = compose(tpe(2026, 12, 20, 14, 0, 0), "2026-12-18", store.ValuationDividend{}); len(v.Gaps) != 0 || v.Dividends[0].Overdue {
		t.Fatalf("發放日當天（週日，12-18 是最近的交易日）：%v", gapCodes(v))
	}
	v = compose(tpe(2026, 12, 21, 14, 0, 0), "2026-12-21", store.ValuationDividend{})
	if len(v.Gaps) != 1 || v.Gaps[0].Code != GapDividendOverdue || v.Gaps[0].ExpectedPayDate != "2026-12-20" ||
		v.KnownTotal.String() != "206000" || v.NAV != nil || !v.Dividends[0].Overdue {
		t.Fatalf("逾期：%v %s", gapCodes(v), v.KnownTotal)
	}

	// 已確認入帳、現金待生效：金額是實收淨額，⛔ 不算逾期。
	pendingCash := tpe(2026, 12, 22, 10, 0, 0).UTC()
	v = compose(tpe(2026, 12, 21, 14, 0, 0), "2026-12-21", store.ValuationDividend{CashEventID: 9, ReceivedAmount: dec("2950"),
		CashEffectiveAt: &pendingCash})
	if v.DividendReceivable.String() != "2950" || len(v.Gaps) != 0 || !v.Dividends[0].Received || v.Dividends[0].Overdue {
		t.Fatalf("現金待生效：%v %+v", gapCodes(v), v.Dividends)
	}

	// T 時已不持有的標的：應收照算（就算手上另一檔用的是含息價）。
	v = compose(tpe(2026, 12, 10, 10, 0, 0), "2026-12-09", store.ValuationDividend{Symbol: "2317", ExDate: "2026-12-10",
		ExpectedPayDate: "2026-12-20", ExpectedAmount: dec("500")})
	if v.DividendReceivable.String() != "500" || navText(v) != "203500" {
		t.Fatalf("已不持有：%s %s", v.DividendReceivable, navText(v))
	}
}
