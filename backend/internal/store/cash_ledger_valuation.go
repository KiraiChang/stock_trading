package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// T-098 7.3 估值的帳務事實（store 層）：同一個唯讀快照裡讀出切點 T 的已入帳現金、持股、仍未入現金的
// 應收／應付、缺待交割列的成交，以及每檔持股可用的日 K。價格狀態、缺口與淨值由 portfolio.ComposeValuation 組合。
// 規格見 docs/plans/t098-portfolio-cash-ledger.md 7.3.1。
//
// 上界（ValuationBounds）：快照裡這個 portfolio 可見的現金事件、持股事件、待交割、股利權利（7.4）的最大 ID（沒有就是 0）。
// 帶上界重算時只看 ID 不超過上界的列；待交割的狀態⛔ 不讀 status 欄，改從「交割現金事件、撤銷事件是否在上界內」推導。
// 成立的前提：所有帳務寫入都先鎖 portfolio（ledger_requests.go），同一 portfolio 內 ID 的配置順序就是提交順序；
// 而且各個上界要來自同一個快照——分三個語句讀，在 READ COMMITTED 下中間的提交（例如撤銷缺口成交：同時新增
// TRADE_CANCELLED 與一列 CANCELLED 的待交割）會讓上界分屬不同時點、組出從來沒存在過的狀態，所以⛔ 不能拿掉快照。

// 收盤的時刻（台北時間）：T 的台北時間 ≥ 13:30:00 才算當天已收盤（跟 T-089 的「13:30 起」同一個口徑）。
const (
	ValuationCloseHour   = 13
	ValuationCloseMinute = 30
)

// ValuationBounds：四個上界（T-098 7.4 加上股利權利）。
type ValuationBounds struct {
	CashEventID     uint64 `json:"cash_event_id"`
	PositionEventID uint64 `json:"position_event_id"`
	SettlementID    uint64 `json:"settlement_id"`
	DividendID      uint64 `json:"dividend_id"`
}

type LedgerValuationRequest struct {
	PortfolioID uint64
	Currency    string
	AsOf        time.Time
	// Bounds：nil＝用快照當下的上界；帶值＝重現先前的結果。
	Bounds *ValuationBounds
}

// ValuationCandle：估值用的那一根日 K（原始收盤價）。Date 是台北日期。
type ValuationCandle struct {
	Date  string
	Close decimal.Decimal
}

// ValuationHolding：切點 T 的一檔持股（股數 > 0）。Candle 為 nil 表示沒有任何一根可用。
type ValuationHolding struct {
	Symbol  string
	Shares  decimal.Decimal
	AvgCost decimal.Decimal
	Candle  *ValuationCandle
}

// ValuationSettlement：切點 T 仍未入現金的應收／應付（仍 PENDING，或已確認但現金生效時間晚於 T）。
type ValuationSettlement struct {
	SettlementID       uint64
	TradeEventID       uint64
	Symbol             string
	Direction          string
	Amount             decimal.Decimal
	TradeOccurredAt    time.Time
	ExpectedSettleDate string // YYYY-MM-DD
	// Confirmed：已確認交割、現金生效時間晚於 T（CashEffectiveAt 有值）。
	Confirmed       bool
	CashEffectiveAt *time.Time
}

// LedgerValuation：切點 T 的帳務事實。
type LedgerValuation struct {
	PortfolioID uint64
	Currency    string
	AsOf        time.Time
	Bounds      ValuationBounds
	// Opened：上界內有 OPENING 事件、生效時間不晚於 T。帳戶列與它的 opening_effective_at ⛔ 不拿來判斷。
	Opened             bool
	OpeningEventID     uint64
	OpeningEffectiveAt *time.Time
	// Cash：生效時間不晚於 T 的現金事件合計（只在 Opened 時有意義）。
	Cash        decimal.Decimal
	Holdings    []ValuationHolding
	Settlements []ValuationSettlement
	// SettlementGaps：期初切點（含）之後、成交時間不晚於 T、未撤銷卻缺待交割列的 BUY／SELL（只在 Opened 時列）。
	SettlementGaps []SettlementTrade
	// Dividends：有效的股利權利（T-098 7.4，見 valuationDividendsTx）。
	Dividends []ValuationDividend
}

// ValuationPriceCutoff：選價的時間上限（⛔ 不含）。日 K 的 ts 是台北日期的 00:00（存 UTC）；
// T 的台北時間 ≥ 13:30:00 時當天的日 K 可用，上限是隔天 00:00，否則是當天 00:00。
func ValuationPriceCutoff(asOf time.Time) time.Time {
	local := asOf.In(taipeiZone)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, taipeiZone)
	if ValuationAfterClose(asOf) {
		day = day.AddDate(0, 0, 1)
	}
	return day.UTC()
}

// ValuationAfterClose：T 的台北時間是否 ≥ 13:30:00。
func ValuationAfterClose(asOf time.Time) bool {
	local := asOf.In(taipeiZone)
	return local.Hour() > ValuationCloseHour ||
		(local.Hour() == ValuationCloseHour && local.Minute() >= ValuationCloseMinute)
}

// GetLedgerValuation 讀切點 T 的帳務事實。整個讀取在 beginReadTx 的唯讀快照裡（PostgreSQL／MySQL 是
// REPEATABLE READ，SQLite 是同一個交易），現金、持股事件、待交割、上界與日 K 都來自同一個快照。
func (r *positionRepo) GetLedgerValuation(ctx context.Context, req LedgerValuationRequest) (*LedgerValuation, error) {
	if err := requirePortfolioID(req.PortfolioID); err != nil {
		return nil, err
	}
	currency, err := normalizeCurrency(req.Currency)
	if err != nil {
		return nil, err
	}
	asOf := ledgerTime(req.AsOf)
	tx, err := r.beginReadTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	out := &LedgerValuation{PortfolioID: req.PortfolioID, Currency: currency, AsOf: asOf, Cash: decimal.Zero}
	if req.Bounds != nil {
		out.Bounds = *req.Bounds
	} else if out.Bounds, err = r.valuationBoundsTx(ctx, tx, req.PortfolioID); err != nil {
		return nil, err
	}
	if r.hooks.afterValuationBounds != nil {
		r.hooks.afterValuationBounds()
	}
	if err := r.valuationCashTx(ctx, tx, out); err != nil {
		return nil, err
	}
	events, err := r.valuationPositionEventsTx(ctx, tx, out)
	if err != nil {
		return nil, err
	}
	if err := r.valuationSettlementsTx(ctx, tx, out, events); err != nil {
		return nil, err
	}
	if err := r.valuationCandlesTx(ctx, tx, out); err != nil {
		return nil, err
	}
	if err := r.valuationDividendsTx(ctx, tx, out); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (r *positionRepo) valuationBoundsTx(ctx context.Context, tx *sqlx.Tx, portfolioID uint64) (ValuationBounds, error) {
	var b ValuationBounds
	for _, item := range []struct {
		table string
		dst   *uint64
	}{
		{"portfolio_cash_events", &b.CashEventID},
		{"position_transactions", &b.PositionEventID},
		{"position_trade_settlements", &b.SettlementID},
		{"portfolio_dividends", &b.DividendID},
	} {
		var v sql.NullInt64
		if err := tx.GetContext(ctx, &v, tx.Rebind(`SELECT MAX(id) FROM `+item.table+` WHERE portfolio_id=?`), portfolioID); err != nil {
			return b, err
		}
		if v.Valid && v.Int64 > 0 {
			*item.dst = uint64(v.Int64)
		}
		if r.hooks.afterValuationBoundRead != nil {
			r.hooks.afterValuationBoundRead(item.table)
		}
	}
	return b, nil
}

// valuationCashTx：開帳的判定與 T 時已入帳的現金。
func (r *positionRepo) valuationCashTx(ctx context.Context, tx *sqlx.Tx, out *LedgerValuation) error {
	account, err := r.getCashAccountTx(ctx, tx, out.PortfolioID, out.Currency, false)
	if err != nil || account == nil {
		return err
	}
	var openings []CashEvent
	if err := tx.SelectContext(ctx, &openings, tx.Rebind(`SELECT `+cashEventColumns+`
			FROM portfolio_cash_events WHERE account_id=? AND event_type=? AND id<=? ORDER BY id`),
		account.ID, CashEventOpening, out.Bounds.CashEventID); err != nil {
		return err
	}
	for _, e := range openings {
		at := ledgerTime(e.EffectiveAt)
		if !at.After(out.AsOf) {
			out.Opened, out.OpeningEventID, out.OpeningEffectiveAt = true, e.ID, &at
			break
		}
	}
	if !out.Opened {
		return nil
	}
	if r.driver == "sqlite" {
		// SQLite（只用在單元測試）的時間是字串，在 Go 過濾、加總。
		var rows []CashEvent
		if err := tx.SelectContext(ctx, &rows, tx.Rebind(`SELECT `+cashEventColumns+`
				FROM portfolio_cash_events WHERE account_id=? AND id<=?`), account.ID, out.Bounds.CashEventID); err != nil {
			return err
		}
		for _, e := range rows {
			if !ledgerTime(e.EffectiveAt).After(out.AsOf) {
				out.Cash = out.Cash.Add(e.Amount)
			}
		}
		return nil
	}
	// PostgreSQL／MySQL：NUMERIC／DECIMAL 在 SQL 加總是精確的（同 cashAccountAsOf）。
	return tx.GetContext(ctx, &out.Cash, tx.Rebind(`SELECT COALESCE(SUM(amount), 0) FROM portfolio_cash_events
			WHERE account_id=? AND id<=? AND effective_at<=?`), account.ID, out.Bounds.CashEventID, out.AsOf)
}

// valuationEvents：上界內的持股事件，依 ID 索引；cancelled 是上界內 TRADE_CANCELLED 指向的原成交。
type valuationEvents struct {
	byID      map[uint64]*PositionTransaction
	cancelled map[uint64]bool
}

// valuationPositionEventsTx：重放上界內、occurred_at 不晚於 T 的持股事件（排除上界內已撤銷的成交）。
// 撤銷依「原成交時間反映修正」：撤銷事件本身的時間⛔ 不影響排除。
func (r *positionRepo) valuationPositionEventsTx(ctx context.Context, tx *sqlx.Tx, out *LedgerValuation) (*valuationEvents, error) {
	var events []PositionTransaction
	if err := tx.SelectContext(ctx, &events, tx.Rebind(`SELECT `+positionTransactionColumns+`
			FROM position_transactions WHERE portfolio_id=? AND id<=?`), out.PortfolioID, out.Bounds.PositionEventID); err != nil {
		return nil, err
	}
	for i := range events {
		events[i].OccurredAt = ledgerTime(events[i].OccurredAt)
	}
	// 先排序、再建索引：sort 會搬動切片元素，排序前取的 &events[i] 之後會指到別筆事件（7.3 實作審查 P2）。
	sort.SliceStable(events, func(i, j int) bool {
		if !events[i].OccurredAt.Equal(events[j].OccurredAt) {
			return events[i].OccurredAt.Before(events[j].OccurredAt)
		}
		return events[i].ID < events[j].ID
	})
	ve := &valuationEvents{byID: make(map[uint64]*PositionTransaction, len(events)), cancelled: map[uint64]bool{}}
	for i := range events {
		ve.byID[events[i].ID] = &events[i]
		if events[i].EventType == PositionEventTradeCancelled {
			if !events[i].CancelsEventID.Valid {
				return nil, fmt.Errorf("%w: TRADE_CANCELLED %d has no cancels_event_id", ErrPositionInvalidEvent, events[i].ID)
			}
			ve.cancelled[uint64(events[i].CancelsEventID.Int64)] = true
		}
	}
	positions := map[string]*Position{}
	var symbols []string
	for i := range events {
		e := &events[i]
		if e.OccurredAt.After(out.AsOf) || e.EventType == PositionEventTradeCancelled || ve.cancelled[e.ID] {
			continue
		}
		p, ok := positions[e.Symbol]
		if !ok {
			p = &Position{PortfolioID: out.PortfolioID, Symbol: e.Symbol}
			positions[e.Symbol] = p
			symbols = append(symbols, e.Symbol)
		}
		if err := applyPositionEvent(p, e); err != nil {
			return nil, fmt.Errorf("valuation replay position event %d: %w", e.ID, err)
		}
	}
	sort.Strings(symbols)
	out.Holdings = []ValuationHolding{}
	for _, s := range symbols {
		if p := positions[s]; p.Shares.IsPositive() {
			out.Holdings = append(out.Holdings, ValuationHolding{Symbol: s, Shares: p.Shares, AvgCost: p.AvgCost})
		}
	}
	return ve, nil
}

// valuationSettlementsTx：T 時仍未入現金的應收／應付，以及缺待交割列的成交。
func (r *positionRepo) valuationSettlementsTx(ctx context.Context, tx *sqlx.Tx, out *LedgerValuation, ve *valuationEvents) error {
	var rows []struct {
		ID                 uint64          `db:"id"`
		TradeEventID       uint64          `db:"trade_event_id"`
		Direction          string          `db:"direction"`
		Amount             decimal.Decimal `db:"amount"`
		ExpectedSettleDate time.Time       `db:"expected_settle_date"`
		CashEffectiveAt    NullTime        `db:"cash_effective_at"`
	}
	// 交割現金事件只在上界內才算已確認；上界之外的視為還沒確認（仍 PENDING）。
	if err := tx.SelectContext(ctx, &rows, tx.Rebind(`SELECT s.id, s.trade_event_id, s.direction, s.amount,
			s.expected_settle_date, ce.effective_at AS cash_effective_at
			FROM position_trade_settlements s
			LEFT JOIN portfolio_cash_events ce ON ce.id = s.cash_event_id AND ce.id <= ?
			WHERE s.portfolio_id=? AND s.currency=? AND s.id<=?`),
		out.Bounds.CashEventID, out.PortfolioID, out.Currency, out.Bounds.SettlementID); err != nil {
		return err
	}
	hasSettlement := map[uint64]bool{}
	out.Settlements = []ValuationSettlement{}
	for _, row := range rows {
		hasSettlement[row.TradeEventID] = true
		trade, ok := ve.byID[row.TradeEventID]
		if !ok || ve.cancelled[row.TradeEventID] || trade.OccurredAt.After(out.AsOf) {
			continue
		}
		vs := ValuationSettlement{
			SettlementID: row.ID, TradeEventID: row.TradeEventID, Symbol: trade.Symbol, Direction: row.Direction,
			Amount: row.Amount, TradeOccurredAt: trade.OccurredAt,
			ExpectedSettleDate: ledgerDate(row.ExpectedSettleDate).Format("2006-01-02"),
		}
		if row.CashEffectiveAt.Valid {
			at := ledgerTime(row.CashEffectiveAt.Time)
			if !at.After(out.AsOf) {
				continue // 現金已生效：只算在現金
			}
			vs.Confirmed, vs.CashEffectiveAt = true, &at
		}
		out.Settlements = append(out.Settlements, vs)
	}
	sort.Slice(out.Settlements, func(i, j int) bool {
		a, b := out.Settlements[i], out.Settlements[j]
		if a.ExpectedSettleDate != b.ExpectedSettleDate {
			return a.ExpectedSettleDate < b.ExpectedSettleDate
		}
		return a.SettlementID < b.SettlementID
	})
	out.SettlementGaps = []SettlementTrade{}
	if !out.Opened {
		return nil
	}
	cutoff := *out.OpeningEffectiveAt
	for id, e := range ve.byID {
		if (e.EventType != PositionEventBuy && e.EventType != PositionEventSell) || ve.cancelled[id] || hasSettlement[id] ||
			e.OccurredAt.Before(cutoff) || e.OccurredAt.After(out.AsOf) {
			continue
		}
		t := SettlementTrade{ID: e.ID, Symbol: e.Symbol, EventType: e.EventType, OccurredAt: e.OccurredAt,
			Shares: e.Shares, Price: e.Price, Fee: e.Fee, Tax: e.Tax, Note: e.Note}
		t.fill()
		out.SettlementGaps = append(out.SettlementGaps, t)
	}
	sortTradesByTime(out.SettlementGaps)
	return nil
}

// valuationCandlesTx：每檔持股取 ts 早於 ValuationPriceCutoff(T) 的最後一根 1d 日 K（原始收盤價）。
func (r *positionRepo) valuationCandlesTx(ctx context.Context, tx *sqlx.Tx, out *LedgerValuation) error {
	cutoff := ValuationPriceCutoff(out.AsOf)
	type candleRow struct {
		Ts    time.Time       `db:"ts"`
		Close decimal.Decimal `db:"close"`
	}
	for i := range out.Holdings {
		h := &out.Holdings[i]
		var best *candleRow
		if r.driver == "sqlite" {
			// SQLite（只用在單元測試）的時間是字串，在 Go 比較。
			var rows []candleRow
			if err := tx.SelectContext(ctx, &rows, tx.Rebind(`SELECT ts, close FROM candles WHERE symbol=? AND timeframe='1d'`),
				h.Symbol); err != nil {
				return err
			}
			for j := range rows {
				if rows[j].Ts.Before(cutoff) && (best == nil || rows[j].Ts.After(best.Ts)) {
					best = &rows[j]
				}
			}
		} else {
			var rows []candleRow
			if err := tx.SelectContext(ctx, &rows, tx.Rebind(`SELECT ts, close FROM candles
					WHERE symbol=? AND timeframe='1d' AND ts < ? ORDER BY ts DESC LIMIT 1`), h.Symbol, cutoff); err != nil {
				return err
			}
			if len(rows) > 0 {
				best = &rows[0]
			}
		}
		if best != nil {
			h.Candle = &ValuationCandle{Date: best.Ts.In(taipeiZone).Format("2006-01-02"), Close: best.Close.Round(LedgerScale)}
		}
	}
	return nil
}
