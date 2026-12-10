package portfolio

import (
	"context"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"github.com/trading/backend/internal/store"
	"github.com/trading/backend/internal/tradingday"
)

// T-098 7.3 估值的組合：把 store.LedgerValuation（切點 T 的帳務事實）加上交易日判斷，算出每檔的價格狀態、
// 缺口與淨值。純函式（交易日判斷由呼叫端注入），⛔ 不碰 DB。規格見 docs/plans/t098-portfolio-cash-ledger.md 7.3.1。
//
// 淨值 ＝ 已入帳現金 ＋ 持股市值 ＋ 待交割應收 ＋ 應收股利 − 待交割應付；只有沒有任何缺口時才回傳，缺價⛔ 不當成 0。
//
// 應收股利（7.4.1 v0.35）：看那一檔實際用的價格是否含息（價格日期早於除息日），⛔ 不看 expected_date。
// 有效權利還沒入帳時算應收，除非「含息價且那一檔算進淨值」（股利已經在股價裡）；已入帳卻仍是含息價且算進淨值時，
// 現金與股價都含股利，列缺口 DIVIDEND_RECEIVED_BEFORE_EX_PRICE、已知合計扣掉這筆股利的收益。

// 價格狀態。
const (
	PriceStatusOK                  = "ok"
	PriceStatusAwaiting            = "awaiting"
	PriceStatusStale               = "stale"
	PriceStatusMissing             = "missing"
	PriceStatusCalendarUnconfirmed = "calendar_unconfirmed"
)

// 缺口代碼。
const (
	GapCashNotOpened       = "CASH_NOT_OPENED"
	GapPriceMissing        = "PRICE_MISSING"
	GapPriceStale          = "PRICE_STALE"
	GapPriceAwaitingToday  = "PRICE_AWAITING_TODAY"
	GapCalendarUnconfirmed = "CALENDAR_UNCONFIRMED"
	GapSettlementGap       = "SETTLEMENT_GAP"
	GapSettlementOverdue   = "SETTLEMENT_OVERDUE"
	// T-098 7.4：股利權利的預計發放日已過、仍待入帳（預估淨額照樣算進已知合計）。
	GapDividendOverdue = "DIVIDEND_OVERDUE"
	// T-098 7.4：股利已入帳，但那一檔仍用含息價且算進淨值（股利算兩次）；nav 是 null。
	GapDividendReceivedBeforeExPrice = "DIVIDEND_RECEIVED_BEFORE_EX_PRICE"
	// GapFXUnavailable 保留給 T-097，首版⛔ 不會出現。
	GapFXUnavailable = "FX_UNAVAILABLE"
)

const (
	calendarConfirmed   = "confirmed"
	calendarUnconfirmed = "unconfirmed"
	// settledLookbackDays：往回找「T 的台北日期之前最近一個交易日」最多找幾天（同 T-089）。
	settledLookbackDays = 15
)

var taipei = time.FixedZone("Asia/Taipei", 8*3600)

// DayJudge 是共用的交易日判斷（*tradingday.Judge 滿足它）。
type DayJudge interface {
	On(ctx context.Context, day time.Time) tradingday.Result
}

// MarketDates：切點 T 的應有行情日（沿用 T-089：settled_date 與 expected_date 分開）。
type MarketDates struct {
	// SettledDate：早於 T 的台北日期的最近一個交易日。
	SettledDate *string `json:"settled_date"`
	// ExpectedDate：T 的台北日期是交易日且 T 的台北時間 ≥ 13:30:00 時是當天，否則等於 SettledDate。
	ExpectedDate *string `json:"expected_date"`
	// AfterClose：T 的台北時間 ≥ 13:30:00（當天的日 K 可用）。
	AfterClose bool `json:"after_close"`
	// Calendar：推算兩個日期時交易日判斷都確認過才是 confirmed。
	Calendar string `json:"calendar"`
}

// ComputeMarketDates 用交易日判斷推算 T 的兩個行情日。judge 為 nil 時 Calendar 是 unconfirmed、兩個日期都是 nil。
func ComputeMarketDates(ctx context.Context, judge DayJudge, asOf time.Time) MarketDates {
	md := MarketDates{AfterClose: store.ValuationAfterClose(asOf), Calendar: calendarUnconfirmed}
	if judge == nil {
		return md
	}
	local := asOf.In(taipei)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, taipei)
	todayResult := judge.On(ctx, today)
	confirmed := dayConfirmed(todayResult)
	var settled *time.Time
	for i := 1; i <= settledLookbackDays; i++ {
		d := today.AddDate(0, 0, -i)
		r := judge.On(ctx, d)
		confirmed = confirmed && dayConfirmed(r)
		if r.IsTrading {
			settled = &d
			break
		}
	}
	if settled == nil {
		confirmed = false
	} else {
		s := settled.Format("2006-01-02")
		md.SettledDate = &s
	}
	if todayResult.IsTrading && md.AfterClose {
		s := today.Format("2006-01-02")
		md.ExpectedDate = &s
	} else {
		md.ExpectedDate = md.SettledDate
	}
	if confirmed {
		md.Calendar = calendarConfirmed
	}
	return md
}

func dayConfirmed(r tradingday.Result) bool {
	return r.Source != tradingday.SourceFallback && !r.OverrideUnavailable
}

// ValuationHolding：一檔持股的估值。MarketValue 只在有價格時有值；Included 表示算進已知合計（價格狀態 ok）。
type ValuationHolding struct {
	Symbol      string           `json:"symbol"`
	Shares      decimal.Decimal  `json:"shares"`
	AvgCost     decimal.Decimal  `json:"avg_cost"`
	Price       *decimal.Decimal `json:"price"`
	PriceDate   *string          `json:"price_date"`
	PriceStatus string           `json:"price_status"`
	MarketValue *decimal.Decimal `json:"market_value"`
	Included    bool             `json:"included"`
}

// ValuationSettlement：一筆應收／應付。
type ValuationSettlement struct {
	SettlementID       uint64          `json:"settlement_id"`
	TradeEventID       uint64          `json:"trade_event_id"`
	Symbol             string          `json:"symbol"`
	Direction          string          `json:"direction"`
	Amount             decimal.Decimal `json:"amount"`
	TradeOccurredAt    time.Time       `json:"trade_occurred_at"`
	ExpectedSettleDate string          `json:"expected_settle_date"`
	Confirmed          bool            `json:"confirmed"`
	CashEffectiveAt    *time.Time      `json:"cash_effective_at"`
	Overdue            bool            `json:"overdue"`
}

// ValuationGap：一個缺口。依代碼帶相關的欄位。
type ValuationGap struct {
	Code               string  `json:"code"`
	Symbol             string  `json:"symbol,omitempty"`
	PriceDate          *string `json:"price_date,omitempty"`
	SettlementID       uint64  `json:"settlement_id,omitempty"`
	TradeEventID       uint64  `json:"trade_event_id,omitempty"`
	ExpectedSettleDate string  `json:"expected_settle_date,omitempty"`
	TradeOccurredAt    *string `json:"trade_occurred_at,omitempty"`
	DividendID         uint64  `json:"dividend_id,omitempty"`
	ExDate             string  `json:"ex_date,omitempty"`
	ExpectedPayDate    string  `json:"expected_pay_date,omitempty"`
}

// ValuationDividend：一筆有效、T 時還沒進現金的股利權利。Included＝算進應收股利；InPrice＝那一檔用含息價且算進淨值，
// 股利已在股價裡、⛔ 不算應收。Received＝已確認入帳、現金生效時間晚於 T（金額是實收淨額，否則是預估淨額）。
type ValuationDividend struct {
	DividendID      uint64          `json:"dividend_id"`
	Symbol          string          `json:"symbol"`
	ExDate          string          `json:"ex_date"`
	ExpectedPayDate string          `json:"expected_pay_date"`
	Amount          decimal.Decimal `json:"amount"`
	Received        bool            `json:"received"`
	CashEffectiveAt *time.Time      `json:"cash_effective_at"`
	Overdue         bool            `json:"overdue"`
	Included        bool            `json:"included"`
	InPrice         bool            `json:"in_price"`
}

// Valuation：估值 API 的回應。
type Valuation struct {
	PortfolioID        uint64                `json:"portfolio_id"`
	Currency           string                `json:"currency"`
	AsOf               time.Time             `json:"as_of"`
	Bounds             store.ValuationBounds `json:"bounds"`
	Market             MarketDates           `json:"market"`
	Opened             bool                  `json:"opened"`
	OpeningEffectiveAt *time.Time            `json:"opening_effective_at"`
	// Cash：未開帳時是 null。
	Cash *decimal.Decimal `json:"cash"`
	// HoldingsValue：價格狀態 ok 的持股市值合計。
	HoldingsValue decimal.Decimal `json:"holdings_value"`
	// Receivable：待交割應收（⛔ 不含股利）。
	Receivable decimal.Decimal `json:"receivable"`
	// DividendReceivable：應收股利合計（T-098 7.4）。
	DividendReceivable decimal.Decimal       `json:"dividend_receivable"`
	Payable            decimal.Decimal       `json:"payable"`
	Holdings           []ValuationHolding    `json:"holdings"`
	Settlements        []ValuationSettlement `json:"settlements"`
	Dividends          []ValuationDividend   `json:"dividends"`
	Complete           bool                  `json:"complete"`
	// NAV：只在 Complete 時有值。
	NAV *decimal.Decimal `json:"nav"`
	// KnownTotal：已知項目的合計（未開帳⛔ 不含現金、價格狀態不是 ok 的持股⛔ 不含、缺待交割列的成交⛔ 不含）。
	KnownTotal decimal.Decimal `json:"known_total"`
	// Excluded：KnownTotal ⛔ 沒有包含的項目（"cash"、"holding:<代號>"、"settlement_gap:<成交 ID>"、
	// "dividend:<權利 ID>"＝已入帳卻仍是含息價，已知合計扣掉了這筆股利）。
	Excluded []string       `json:"excluded"`
	Gaps     []ValuationGap `json:"gaps"`
}

// ComposeValuation 組合估值。
func ComposeValuation(facts *store.LedgerValuation, md MarketDates) *Valuation {
	v := &Valuation{
		PortfolioID: facts.PortfolioID, Currency: facts.Currency, AsOf: facts.AsOf, Bounds: facts.Bounds, Market: md,
		Opened: facts.Opened, OpeningEffectiveAt: facts.OpeningEffectiveAt,
		HoldingsValue: decimal.Zero, Receivable: decimal.Zero, Payable: decimal.Zero, KnownTotal: decimal.Zero,
		DividendReceivable: decimal.Zero, Dividends: []ValuationDividend{},
		Holdings: []ValuationHolding{}, Settlements: []ValuationSettlement{}, Excluded: []string{}, Gaps: []ValuationGap{},
	}
	if facts.Opened {
		cash := facts.Cash
		v.Cash = &cash
		v.KnownTotal = v.KnownTotal.Add(cash)
	} else {
		v.Excluded = append(v.Excluded, "cash")
		v.Gaps = append(v.Gaps, ValuationGap{Code: GapCashNotOpened})
	}

	for _, h := range facts.Holdings {
		vh := ValuationHolding{Symbol: h.Symbol, Shares: h.Shares, AvgCost: h.AvgCost}
		vh.PriceStatus = priceStatus(h.Candle, md)
		if h.Candle != nil {
			price := h.Candle.Close
			date := h.Candle.Date
			mv := h.Shares.Mul(price).Round(store.LedgerScale)
			vh.Price, vh.PriceDate, vh.MarketValue = &price, &date, &mv
		}
		if vh.PriceStatus == PriceStatusOK {
			vh.Included = true
			v.HoldingsValue = v.HoldingsValue.Add(*vh.MarketValue)
		} else {
			v.Excluded = append(v.Excluded, "holding:"+h.Symbol)
			v.Gaps = append(v.Gaps, ValuationGap{Code: priceGapCode(vh.PriceStatus), Symbol: h.Symbol, PriceDate: vh.PriceDate})
		}
		v.Holdings = append(v.Holdings, vh)
	}
	v.KnownTotal = v.KnownTotal.Add(v.HoldingsValue)

	today := facts.AsOf.In(taipei).Format("2006-01-02")
	for _, s := range facts.Settlements {
		vs := ValuationSettlement{
			SettlementID: s.SettlementID, TradeEventID: s.TradeEventID, Symbol: s.Symbol, Direction: s.Direction,
			Amount: s.Amount, TradeOccurredAt: s.TradeOccurredAt,
			ExpectedSettleDate: s.ExpectedSettleDate, Confirmed: s.Confirmed, CashEffectiveAt: s.CashEffectiveAt,
		}
		switch s.Direction {
		case store.SettlementReceive:
			v.Receivable = v.Receivable.Add(s.Amount)
		case store.SettlementPay:
			v.Payable = v.Payable.Add(s.Amount)
		}
		// 逾期：預計交割日早於 T 的台北日期、仍未確認（交割日當天還不算）。
		if !s.Confirmed && s.ExpectedSettleDate < today {
			vs.Overdue = true
			v.Gaps = append(v.Gaps, ValuationGap{Code: GapSettlementOverdue, Symbol: s.Symbol,
				SettlementID: s.SettlementID, TradeEventID: s.TradeEventID, ExpectedSettleDate: s.ExpectedSettleDate})
		}
		v.Settlements = append(v.Settlements, vs)
	}
	v.KnownTotal = v.KnownTotal.Add(v.Receivable).Sub(v.Payable)

	composeDividends(v, facts, today)

	for _, t := range facts.SettlementGaps {
		at := t.OccurredAt.UTC().Format(time.RFC3339)
		v.Excluded = append(v.Excluded, "settlement_gap:"+strconv.FormatUint(t.ID, 10))
		v.Gaps = append(v.Gaps, ValuationGap{Code: GapSettlementGap, Symbol: t.Symbol, TradeEventID: t.ID, TradeOccurredAt: &at})
	}

	v.Complete = len(v.Gaps) == 0
	if v.Complete {
		nav := v.KnownTotal
		v.NAV = &nav
	}
	return v
}

// composeDividends：應收股利、DIVIDEND_OVERDUE 與 DIVIDEND_RECEIVED_BEFORE_EX_PRICE（7.4.1 v0.35）。
// 要在持股算完之後呼叫（含息價看的是那一檔用的價格日期與是否算進淨值）。
func composeDividends(v *Valuation, facts *store.LedgerValuation, today string) {
	held := map[string]*ValuationHolding{}
	for i := range v.Holdings {
		held[v.Holdings[i].Symbol] = &v.Holdings[i]
	}
	for _, d := range facts.Dividends {
		h := held[d.Symbol]
		// 含息價且算進淨值：T 時持有、價格日期早於除息日、價格狀態 ok。
		inPrice := h != nil && h.Included && h.PriceDate != nil && *h.PriceDate < d.ExDate
		if d.Received {
			if inPrice {
				v.KnownTotal = v.KnownTotal.Sub(d.ReceivedIncome)
				v.Excluded = append(v.Excluded, "dividend:"+strconv.FormatUint(d.DividendID, 10))
				v.Gaps = append(v.Gaps, ValuationGap{Code: GapDividendReceivedBeforeExPrice, Symbol: d.Symbol,
					DividendID: d.DividendID, ExDate: d.ExDate, PriceDate: h.PriceDate})
			}
			continue // 現金裡已經有它
		}
		vd := ValuationDividend{DividendID: d.DividendID, Symbol: d.Symbol, ExDate: d.ExDate,
			ExpectedPayDate: d.ExpectedPayDate, Amount: d.ExpectedAmount, InPrice: inPrice}
		if d.CashEventID != 0 {
			vd.Received, vd.Amount, vd.CashEffectiveAt = true, d.ReceivedAmount, d.CashEffectiveAt
		} else if d.ExpectedPayDate < today {
			// 逾期：預計發放日早於 T 的台北日期、仍待入帳（發放日當天還不算）。
			vd.Overdue = true
			v.Gaps = append(v.Gaps, ValuationGap{Code: GapDividendOverdue, Symbol: d.Symbol, DividendID: d.DividendID,
				ExDate: d.ExDate, ExpectedPayDate: d.ExpectedPayDate})
		}
		if !inPrice {
			vd.Included = true
			v.DividendReceivable = v.DividendReceivable.Add(vd.Amount)
		}
		v.Dividends = append(v.Dividends, vd)
	}
	v.KnownTotal = v.KnownTotal.Add(v.DividendReceivable)
}

// priceStatus：只有行情日期等於 expected_date 才是 ok。
func priceStatus(c *store.ValuationCandle, md MarketDates) string {
	if c == nil {
		return PriceStatusMissing
	}
	if md.Calendar != calendarConfirmed || md.ExpectedDate == nil {
		return PriceStatusCalendarUnconfirmed
	}
	expected := *md.ExpectedDate
	switch {
	case c.Date == expected:
		return PriceStatusOK
	case c.Date > expected:
		// 比應有的行情日還新：交易日判斷跟日 K 對不上（例如日曆把那天判成休市）。
		return PriceStatusCalendarUnconfirmed
	case md.SettledDate != nil && expected != *md.SettledDate && c.Date == *md.SettledDate:
		// 應有的是當天（收盤後）、當天的日 K 還沒入庫，用的是前一交易日的價格。
		return PriceStatusAwaiting
	default:
		return PriceStatusStale
	}
}

func priceGapCode(status string) string {
	switch status {
	case PriceStatusMissing:
		return GapPriceMissing
	case PriceStatusAwaiting:
		return GapPriceAwaitingToday
	case PriceStatusCalendarUnconfirmed:
		return GapCalendarUnconfirmed
	default:
		return GapPriceStale
	}
}
