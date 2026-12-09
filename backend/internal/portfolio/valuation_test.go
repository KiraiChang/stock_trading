package portfolio

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/trading/backend/internal/store"
	"github.com/trading/backend/internal/tradingday"
)

// T-098 7.3：行情日推算（沿用 T-089）、價格狀態、缺口與淨值的組合。

// fakeJudge：週一到週五是交易日（holidays 另外排除）；unconfirmed 的日期回 fallback。
type fakeJudge struct {
	holidays    map[string]bool
	unconfirmed map[string]bool
}

func (j fakeJudge) On(_ context.Context, day time.Time) tradingday.Result {
	d := day.Format("2006-01-02")
	if j.unconfirmed[d] {
		return tradingday.Result{IsTrading: true, Source: tradingday.SourceFallback}
	}
	if wd := day.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return tradingday.Result{IsTrading: false, Source: tradingday.SourceWeekend}
	}
	if j.holidays[d] {
		return tradingday.Result{IsTrading: false, Source: tradingday.SourceCalendar}
	}
	return tradingday.Result{IsTrading: true, Source: tradingday.SourceCalendar}
}

func tpe(y int, m time.Month, d, hh, mm, ss int) time.Time {
	return time.Date(y, m, d, hh, mm, ss, 0, taipei)
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func str(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestComputeMarketDates(t *testing.T) {
	ctx := context.Background()
	j := fakeJudge{}
	cases := []struct {
		name              string
		at                time.Time
		expected, settled string
		afterClose        bool
	}{
		// 2026-12-09 是週三
		{"盤中", tpe(2026, 12, 9, 10, 0, 0), "2026-12-08", "2026-12-08", false},
		{"13:29:59", tpe(2026, 12, 9, 13, 29, 59), "2026-12-08", "2026-12-08", false},
		{"13:30:00 整算收盤", tpe(2026, 12, 9, 13, 30, 0), "2026-12-09", "2026-12-08", true},
		{"收盤後", tpe(2026, 12, 9, 20, 0, 0), "2026-12-09", "2026-12-08", true},
		{"週六", tpe(2026, 12, 12, 15, 0, 0), "2026-12-11", "2026-12-11", true},
		{"週一盤中", tpe(2026, 12, 14, 9, 0, 0), "2026-12-11", "2026-12-11", false},
	}
	for _, c := range cases {
		md := ComputeMarketDates(ctx, j, c.at)
		if str(md.ExpectedDate) != c.expected || str(md.SettledDate) != c.settled || md.AfterClose != c.afterClose ||
			md.Calendar != calendarConfirmed {
			t.Fatalf("%s：%+v（expected %s settled %s）", c.name, md, str(md.ExpectedDate), str(md.SettledDate))
		}
	}
	if md := ComputeMarketDates(ctx, nil, tpe(2026, 12, 9, 10, 0, 0)); md.Calendar != calendarUnconfirmed || md.ExpectedDate != nil {
		t.Fatalf("沒有交易日判斷：%+v", md)
	}
	un := fakeJudge{unconfirmed: map[string]bool{"2026-12-08": true}}
	if md := ComputeMarketDates(ctx, un, tpe(2026, 12, 9, 10, 0, 0)); md.Calendar != calendarUnconfirmed {
		t.Fatalf("推算用到的那天沒確認：%+v", md)
	}
}

func holdingFacts(date, close string) *store.LedgerValuation {
	h := store.ValuationHolding{Symbol: "2330", Shares: dec("10"), AvgCost: dec("101")}
	if date != "" {
		h.Candle = &store.ValuationCandle{Date: date, Close: dec(close)}
	}
	open := tpe(2026, 12, 1, 9, 0, 0).UTC()
	return &store.LedgerValuation{
		PortfolioID: 1, Currency: "TWD", AsOf: tpe(2026, 12, 9, 10, 0, 0).UTC(),
		Opened: true, OpeningEffectiveAt: &open, Cash: dec("8990"),
		Holdings: []store.ValuationHolding{h}, Settlements: []store.ValuationSettlement{}, SettlementGaps: []store.SettlementTrade{},
	}
}

func TestPriceStatus(t *testing.T) {
	ctx := context.Background()
	j := fakeJudge{}
	cases := []struct {
		name   string
		at     time.Time
		date   string
		status string
		gap    string
	}{
		{"盤中回查、今天的日 K 已存在：用前一交易日", tpe(2026, 12, 9, 10, 0, 0), "2026-12-08", PriceStatusOK, ""},
		{"13:30:00 整、有當天日 K", tpe(2026, 12, 9, 13, 30, 0), "2026-12-09", PriceStatusOK, ""},
		{"14:00、有當天日 K", tpe(2026, 12, 9, 14, 0, 0), "2026-12-09", PriceStatusOK, ""},
		{"收盤後、當天日 K 未入庫", tpe(2026, 12, 9, 14, 0, 0), "2026-12-08", PriceStatusAwaiting, GapPriceAwaitingToday},
		{"收盤後、連前一交易日都沒有", tpe(2026, 12, 9, 14, 0, 0), "2026-12-07", PriceStatusStale, GapPriceStale},
		{"盤中、日 K 過期", tpe(2026, 12, 9, 10, 0, 0), "2026-12-04", PriceStatusStale, GapPriceStale},
		{"沒有任何一根", tpe(2026, 12, 9, 10, 0, 0), "", PriceStatusMissing, GapPriceMissing},
	}
	for _, c := range cases {
		f := holdingFacts(c.date, "100")
		f.AsOf = c.at.UTC()
		v := ComposeValuation(f, ComputeMarketDates(ctx, j, c.at))
		h := v.Holdings[0]
		if h.PriceStatus != c.status {
			t.Fatalf("%s：狀態 %s，要 %s", c.name, h.PriceStatus, c.status)
		}
		if c.gap == "" {
			if !v.Complete || v.NAV == nil || v.NAV.String() != "9990" || !h.Included {
				t.Fatalf("%s：要完整、淨值 9990：%+v", c.name, v)
			}
			continue
		}
		if v.Complete || v.NAV != nil || h.Included || len(v.Gaps) != 1 || v.Gaps[0].Code != c.gap ||
			v.KnownTotal.String() != "8990" || len(v.Excluded) != 1 || v.Excluded[0] != "holding:2330" {
			t.Fatalf("%s：要不完整、缺口 %s、已知合計只有現金：%+v", c.name, c.gap, v)
		}
		if c.status == PriceStatusMissing && h.MarketValue != nil {
			t.Fatalf("缺價⛔ 不當成 0：%+v", h)
		}
		if c.status != PriceStatusMissing && (h.MarketValue == nil || h.MarketValue.String() != "1000") {
			t.Fatalf("%s：有價格就照樣顯示市值（⛔ 不算進合計）：%+v", c.name, h)
		}
	}
	// 交易日判斷沒確認：calendar_unconfirmed
	f := holdingFacts("2026-12-08", "100")
	v := ComposeValuation(f, ComputeMarketDates(ctx, nil, tpe(2026, 12, 9, 10, 0, 0)))
	if v.Holdings[0].PriceStatus != PriceStatusCalendarUnconfirmed || v.Gaps[0].Code != GapCalendarUnconfirmed {
		t.Fatalf("交易日判斷沒確認：%+v", v)
	}
	// 日 K 比應有的行情日新（日曆把那天判成休市）：calendar_unconfirmed
	hol := fakeJudge{holidays: map[string]bool{"2026-12-08": true}}
	v = ComposeValuation(holdingFacts("2026-12-08", "100"), ComputeMarketDates(ctx, hol, tpe(2026, 12, 9, 10, 0, 0)))
	if v.Holdings[0].PriceStatus != PriceStatusCalendarUnconfirmed {
		t.Fatalf("日 K 比應有的行情日新：%+v", v.Holdings[0])
	}
}

func TestComposeValuation(t *testing.T) {
	ctx := context.Background()
	at := tpe(2026, 12, 9, 10, 0, 0)
	md := ComputeMarketDates(ctx, fakeJudge{}, at)
	f := holdingFacts("2026-12-08", "100")
	f.Cash = dec("10000")
	f.Settlements = []store.ValuationSettlement{
		{SettlementID: 1, TradeEventID: 11, Symbol: "2330", Direction: store.SettlementPay, Amount: dec("1010"), ExpectedSettleDate: "2026-12-09"},
		{SettlementID: 2, TradeEventID: 12, Symbol: "2330", Direction: store.SettlementReceive, Amount: dec("474"), ExpectedSettleDate: "2026-12-10"},
	}
	v := ComposeValuation(f, md)
	// 10000 + 1000 + 474 − 1010 = 10464；交割日當天（12-09）還不算逾期
	if !v.Complete || v.NAV.String() != "10464" || v.Receivable.String() != "474" || v.Payable.String() != "1010" ||
		v.HoldingsValue.String() != "1000" || v.Settlements[0].Overdue {
		t.Fatalf("完整的淨值：%+v", v)
	}

	// 逾期：預計交割日早於 T 的台北日期、仍未確認
	f.Settlements[0].ExpectedSettleDate = "2026-12-08"
	v = ComposeValuation(f, md)
	if v.Complete || len(v.Gaps) != 1 || v.Gaps[0].Code != GapSettlementOverdue || v.Gaps[0].SettlementID != 1 ||
		v.KnownTotal.String() != "10464" || !v.Settlements[0].Overdue {
		t.Fatalf("逾期：%+v", v)
	}
	// 已確認、現金待生效的⛔ 不算逾期
	eff := at.Add(48 * time.Hour).UTC()
	f.Settlements[0].Confirmed, f.Settlements[0].CashEffectiveAt = true, &eff
	if v = ComposeValuation(f, md); !v.Complete {
		t.Fatalf("已確認待生效⛔ 不算逾期：%+v", v.Gaps)
	}

	// 未開帳：現金是 null、缺口 CASH_NOT_OPENED
	f.Opened, f.OpeningEffectiveAt = false, nil
	v = ComposeValuation(f, md)
	if v.Complete || v.Cash != nil || v.Gaps[0].Code != GapCashNotOpened || v.Excluded[0] != "cash" ||
		v.KnownTotal.String() != "464" {
		t.Fatalf("未開帳：%+v", v)
	}

	// 缺待交割列的成交
	f.Opened = true
	f.SettlementGaps = []store.SettlementTrade{{ID: 99, Symbol: "2330", EventType: "BUY", OccurredAt: at.UTC()}}
	v = ComposeValuation(f, md)
	if v.Complete || len(v.Gaps) != 1 || v.Gaps[0].Code != GapSettlementGap || v.Gaps[0].TradeEventID != 99 ||
		v.Excluded[0] != "settlement_gap:99" {
		t.Fatalf("缺待交割列：%+v", v)
	}
}
