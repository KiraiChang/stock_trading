package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// T-098 7.2 的讀取：待交割附成交內容、缺口清單、期初待交割候選、成交試算。

// taipeiZone：台北時間（沒有日光節約）。預計交割日以台北日期判斷「當天結束」。
var taipeiZone = time.FixedZone("Asia/Taipei", 8*3600)

// SettlementTrade：待交割、缺口與期初候選附帶的原成交內容。Direction／Amount 是依成交算出的應收付。
type SettlementTrade struct {
	ID         uint64              `db:"id"          json:"id"`
	Symbol     string              `db:"symbol"      json:"symbol"`
	EventType  string              `db:"event_type"  json:"event_type"`
	OccurredAt time.Time           `db:"occurred_at" json:"occurred_at"`
	Shares     decimal.NullDecimal `db:"shares"      json:"shares"`
	Price      decimal.NullDecimal `db:"price"       json:"price"`
	Fee        decimal.Decimal     `db:"fee"         json:"fee"`
	Tax        decimal.Decimal     `db:"tax"         json:"tax"`
	Note       string              `db:"note"        json:"note"`
	Direction  string              `db:"-"           json:"direction"`
	Amount     decimal.Decimal     `db:"-"           json:"amount"`
}

const settlementTradeColumns = `id,symbol,event_type,occurred_at,shares,price,fee,tax,note`

func (t *SettlementTrade) fill() {
	t.OccurredAt = ledgerTime(t.OccurredAt)
	e := PositionTransaction{EventType: t.EventType, Shares: t.Shares, Price: t.Price, Fee: t.Fee, Tax: t.Tax}
	if dir, amount, err := settlementFor(&e); err == nil {
		t.Direction, t.Amount = dir, amount
	}
}

// decorateSettlementTrades 一次補上待交割列的原成交內容（每 500 筆一個 IN 查詢）。
func (r *positionRepo) decorateSettlementTrades(ctx context.Context, q sqlx.QueryerContext, rows []TradeSettlement) error {
	index := map[uint64][]int{}
	var ids []uint64
	for i := range rows {
		id := rows[i].TradeEventID
		if _, ok := index[id]; !ok {
			ids = append(ids, id)
		}
		index[id] = append(index[id], i)
	}
	trades, err := r.tradesByID(ctx, q, ids)
	if err != nil {
		return err
	}
	for i := range trades {
		for _, j := range index[trades[i].ID] {
			t := trades[i]
			rows[j].Trade = &t
		}
	}
	return nil
}

func (r *positionRepo) tradesByID(ctx context.Context, q sqlx.QueryerContext, ids []uint64) ([]SettlementTrade, error) {
	var out []SettlementTrade
	const chunk = 500
	for len(ids) > 0 {
		n := min(chunk, len(ids))
		query, args, err := sqlx.In(`SELECT `+settlementTradeColumns+` FROM position_transactions WHERE id IN (?)`, ids[:n])
		if err != nil {
			return nil, err
		}
		var rows []SettlementTrade
		if err := sqlx.SelectContext(ctx, q, &rows, sqlx.Rebind(sqlx.BindType(r.driver), query), args...); err != nil {
			return nil, err
		}
		for i := range rows {
			rows[i].fill()
		}
		out = append(out, rows...)
		ids = ids[n:]
	}
	return out, nil
}

// ListSettlementGaps 列出切點（含）之後、缺待交割列且未撤銷的有效成交（開帳時回報的同一份查詢），附成交內容。
// 未開帳回空清單。
func (r *positionRepo) ListSettlementGaps(ctx context.Context, portfolioID uint64) ([]SettlementTrade, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	tx, err := r.beginReadTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	account, err := r.getCashAccountTx(ctx, tx, portfolioID, CashCurrencyTWD, false)
	if err != nil || account == nil {
		return []SettlementTrade{}, err
	}
	ids, err := r.settlementGapsTx(ctx, tx, portfolioID, ledgerTime(account.OpeningEffectiveAt))
	if err != nil {
		return nil, err
	}
	trades, err := r.tradesByID(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	sortTradesByTime(trades)
	return trades, nil
}

// OpeningCandidates：期初待交割的候選（切點之前、沒有待交割列、未撤銷的有效 BUY／SELL）。
type OpeningCandidates struct {
	Initialized bool              `json:"initialized"`
	Cutoff      *time.Time        `json:"cutoff"`
	From        *time.Time        `json:"from"`
	Trades      []SettlementTrade `json:"trades"`
}

// ListOpeningCandidates 依標的（空字串＝全部）與起始時間（nil＝切點前 14 天）列出期初待交割的候選。
func (r *positionRepo) ListOpeningCandidates(ctx context.Context, portfolioID uint64, symbol string, from *time.Time) (*OpeningCandidates, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	tx, err := r.beginReadTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := &OpeningCandidates{Trades: []SettlementTrade{}}
	account, err := r.getCashAccountTx(ctx, tx, portfolioID, CashCurrencyTWD, false)
	if err != nil || account == nil {
		return out, err
	}
	cutoff := ledgerTime(account.OpeningEffectiveAt)
	start := cutoff.Add(-14 * 24 * time.Hour)
	if from != nil && !from.IsZero() {
		start = ledgerTime(*from)
	}
	out.Initialized, out.Cutoff, out.From = true, &cutoff, &start
	q := `SELECT t.id,t.symbol,t.event_type,t.occurred_at,t.shares,t.price,t.fee,t.tax,t.note FROM position_transactions t
			LEFT JOIN position_trade_settlements s ON s.trade_event_id = t.id
			WHERE t.portfolio_id=? AND t.event_type IN ('BUY','SELL') AND s.id IS NULL
			  AND NOT EXISTS (SELECT 1 FROM position_transactions c WHERE c.cancels_event_id = t.id)`
	args := []any{portfolioID}
	if symbol = strings.ToUpper(strings.TrimSpace(symbol)); symbol != "" {
		q += ` AND t.symbol=?`
		args = append(args, symbol)
	}
	if r.driver != "sqlite" {
		q += ` AND t.occurred_at >= ? AND t.occurred_at < ?`
		args = append(args, start, cutoff)
	}
	var rows []SettlementTrade
	if err := tx.SelectContext(ctx, &rows, tx.Rebind(q), args...); err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].fill()
		if !rows[i].OccurredAt.Before(start) && rows[i].OccurredAt.Before(cutoff) {
			out.Trades = append(out.Trades, rows[i])
		}
	}
	sortTradesByTime(out.Trades)
	return out, nil
}

func sortTradesByTime(ts []SettlementTrade) {
	for i := 1; i < len(ts); i++ {
		for j := i; j > 0; j-- {
			a, b := ts[j-1], ts[j]
			if a.OccurredAt.Before(b.OccurredAt) || (a.OccurredAt.Equal(b.OccurredAt) && a.ID < b.ID) {
				break
			}
			ts[j-1], ts[j] = b, a
		}
	}
}

// beginReadTx 開一個唯讀快照：PostgreSQL／MySQL 用 REPEATABLE READ（跟 7.1.4 同一個理由：帳戶列與事件、
// 待交割要在同一個快照），SQLite 用同一個交易。
func (r *positionRepo) beginReadTx(ctx context.Context) (*sqlx.Tx, error) {
	if r.driver == "sqlite" {
		return r.db.BeginTxx(ctx, nil)
	}
	return r.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
}

// TradePreviewRequest：成交試算的輸入。SettleDate 是這筆的預計交割日（nil＝未填，不設期限、全部扣除）。
type TradePreviewRequest struct {
	Currency   string
	Side       string
	Shares     decimal.Decimal
	Price      decimal.Decimal
	Fee        decimal.Decimal
	Tax        decimal.Decimal
	SettleDate *time.Time
}

// TradePreview：試算口徑（計畫書 7.2.1「試算口徑」）。Conservative = 現在餘額 − 預定流出 − 待付 − 這筆應付；
// 預定流入、待收與這筆應收只列出、⛔ 不計入。
type TradePreview struct {
	Initialized           bool            `json:"initialized"`
	Currency              string          `json:"currency"`
	AsOf                  time.Time       `json:"as_of"`
	SettleDate            *string         `json:"settle_date"`
	Deadline              *time.Time      `json:"deadline"`
	NoDeadline            bool            `json:"no_deadline"`
	Balance               decimal.Decimal `json:"balance"`
	ScheduledOutflow      decimal.Decimal `json:"scheduled_outflow"`
	ScheduledOutflowCount int             `json:"scheduled_outflow_count"`
	PendingPay            decimal.Decimal `json:"pending_pay"`
	PendingPayCount       int             `json:"pending_pay_count"`
	ThisPayable           decimal.Decimal `json:"this_payable"`
	ScheduledInflow       decimal.Decimal `json:"scheduled_inflow"`
	ScheduledInflowCount  int             `json:"scheduled_inflow_count"`
	PendingReceive        decimal.Decimal `json:"pending_receive"`
	PendingReceiveCount   int             `json:"pending_receive_count"`
	ThisReceivable        decimal.Decimal `json:"this_receivable"`
	Conservative          decimal.Decimal `json:"conservative"`
}

// PreviewTrade 在同一個讀取快照、同一個 as_of 算出成交試算。每筆只從一個來源計入：已確認的交割只看它的
// 現金事件，PENDING 只看待交割列，已生效的已在餘額裡。未開帳回 Initialized=false。
func (r *positionRepo) PreviewTrade(ctx context.Context, portfolioID uint64, req TradePreviewRequest) (*TradePreview, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	currency, err := normalizeCurrency(req.Currency)
	if err != nil {
		return nil, err
	}
	side := strings.ToUpper(strings.TrimSpace(req.Side))
	if side != PositionEventBuy && side != PositionEventSell {
		return nil, fmt.Errorf("%w: side must be BUY or SELL", ErrLedgerInvalidInput)
	}
	trade := PositionTransaction{EventType: side, Shares: decimal.NewNullDecimal(req.Shares),
		Price: decimal.NewNullDecimal(req.Price), Fee: req.Fee, Tax: req.Tax}
	if !req.Shares.IsPositive() || !req.Price.IsPositive() {
		return nil, fmt.Errorf("%w: shares and price must be positive", ErrLedgerInvalidInput)
	}
	if err := validateNewPositionEvent(&trade); err != nil {
		return nil, err
	}
	direction, amount, err := settlementFor(&trade)
	if err != nil {
		return nil, err
	}
	out := &TradePreview{Currency: currency}
	var deadline time.Time
	if req.SettleDate != nil && !req.SettleDate.IsZero() {
		d := ledgerDate(*req.SettleDate)
		s := d.Format("2006-01-02")
		deadline = time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, taipeiZone).UTC()
		out.SettleDate, out.Deadline = &s, &deadline
	} else {
		out.NoDeadline = true
	}
	inWindow := func(at time.Time) bool { return out.NoDeadline || at.Before(deadline) }
	if direction == SettlementPay {
		out.ThisPayable = amount
	} else {
		out.ThisReceivable = amount
	}

	tx, err := r.beginReadTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := r.clock()
	out.AsOf = now
	account, err := r.cashAccountAsOf(ctx, tx, portfolioID, currency, now)
	if errors.Is(err, ErrCashAccountNotFound) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	out.Initialized = true
	out.Balance = account.Balance
	future, err := r.cashEventsFrom(ctx, tx, account.ID, now, true)
	if err != nil {
		return nil, err
	}
	for _, e := range future {
		if !inWindow(e.EffectiveAt) {
			continue
		}
		if e.Amount.IsNegative() {
			out.ScheduledOutflow = out.ScheduledOutflow.Add(e.Amount.Neg())
			out.ScheduledOutflowCount++
		} else {
			out.ScheduledInflow = out.ScheduledInflow.Add(e.Amount)
			out.ScheduledInflowCount++
		}
	}
	var pending []TradeSettlement
	if err := tx.SelectContext(ctx, &pending, tx.Rebind(`SELECT `+settlementColumns+`
			FROM position_trade_settlements WHERE portfolio_id=? AND currency=? AND status=?`),
		portfolioID, currency, SettlementPending); err != nil {
		return nil, err
	}
	for _, s := range pending {
		if !out.NoDeadline && ledgerDate(s.ExpectedSettleDate).After(ledgerDate(*req.SettleDate)) {
			continue
		}
		if s.Direction == SettlementPay {
			out.PendingPay = out.PendingPay.Add(s.Amount)
			out.PendingPayCount++
		} else {
			out.PendingReceive = out.PendingReceive.Add(s.Amount)
			out.PendingReceiveCount++
		}
	}
	out.Conservative = out.Balance.Sub(out.ScheduledOutflow).Sub(out.PendingPay).Sub(out.ThisPayable)
	return out, nil
}
