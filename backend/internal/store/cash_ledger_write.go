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

// T-098 帳務寫入（7.1 的業務規則，7.2 起全部走 runLedgerWrite 的共用流程：portfolio 鎖、portfolio 級冪等登記、
// 操作時間檢查、業務拒絕持久保存）。指紋⛔ 不含 operation_created_at 與操作者（換人用原鍵重送核對要拿到原結果）。

func optionalVersion(v *int64) string {
	if v == nil {
		return "none"
	}
	return fmt.Sprintf("%d", *v)
}

// positionLedgerHash：持股事件的指紋依事件類型分開（v0.12）。BUY／SELL（與期初持股）沿用成交欄位；
// ADJUSTMENT 涵蓋更正後股數與 AVG。兩者都帶事件類型與預期版本。
func positionLedgerHash(e *PositionTransaction, currency string, settle *time.Time, expectedVersion int64) (string, string) {
	if e.EventType == PositionEventAdjustment {
		return LedgerOpAdjustment, ledgerRequestHash(LedgerOpAdjustment, e.PortfolioID, e.Symbol, e.EventType, e.OccurredAt,
			e.TargetShares, e.TargetAvgCost, e.Note, expectedVersion)
	}
	date := ""
	if settle != nil {
		date = settle.Format("2006-01-02")
	}
	return LedgerOpTrade, ledgerRequestHash(LedgerOpTrade, e.PortfolioID, e.Symbol, e.EventType, e.OccurredAt,
		e.Shares, e.Price, e.Fee, e.Tax, e.Note, currency, date, expectedVersion)
}

// ApplyTrade 寫入一筆持股事件；若該 portfolio／幣別已初始化現金帳、且成交在期初切點（含）之後，
// 同一事務建立待交割（必須提供預計交割日，否則回 ErrSettlementRequired 並登記成拒絕）。
// 現金帳尚未初始化或成交早於切點時只寫持股帳、⛔ 不建待交割（預計交割日忽略）。
// 冪等：同鍵同內容回原結果（Replayed），同鍵異內容或換操作回 ErrLedgerIdempotencyConflict。
func (r *positionRepo) ApplyTrade(ctx context.Context, portfolioID uint64, event *PositionTransaction, expectedVersion int64, req TradeRequest) (*TradeResult, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	meta := LedgerMeta{IdempotencyKey: req.IdempotencyKey, OperationCreatedAt: req.OperationCreatedAt, ActorUserID: req.ActorUserID}
	if err := meta.validate(); err != nil {
		return nil, err
	}
	ev := *event
	ev.ID = 0
	ev.PortfolioID = portfolioID
	ev.OccurredAt = ledgerTime(ev.OccurredAt)
	if ev.OccurredAt.IsZero() {
		return nil, fmt.Errorf("%w: occurred_at is required", ErrPositionInvalidEvent)
	}
	if err := validateNewPositionEvent(&ev); err != nil {
		return nil, err
	}
	currency, err := normalizeCurrency(req.Currency)
	if err != nil {
		return nil, err
	}
	isTrade := ev.EventType == PositionEventBuy || ev.EventType == PositionEventSell
	var settleDate *time.Time
	if isTrade && req.ExpectedSettleDate != nil && !req.ExpectedSettleDate.IsZero() {
		d := ledgerDate(*req.ExpectedSettleDate)
		settleDate = &d
	}
	op, hash := positionLedgerHash(&ev, currency, settleDate, expectedVersion)
	call := ledgerCall{portfolioID: portfolioID, operation: op, hash: hash, meta: meta}
	return runLedgerWrite(ctx, r, call,
		func(tx *sqlx.Tx, ref ledgerRef) (*TradeResult, error) {
			return r.tradeResultTx(ctx, tx, portfolioID, ref.id, true)
		},
		func(tx *sqlx.Tx) (*TradeResult, ledgerRef, error) {
			e := ev
			current, existed, err := r.lockPosition(ctx, tx, portfolioID, e.Symbol)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			if current.Version != expectedVersion {
				return nil, ledgerRef{}, ErrPositionVersionConflict
			}
			needSettlement := false
			if isTrade {
				account, err := r.getCashAccountTx(ctx, tx, portfolioID, currency, false)
				if err != nil {
					return nil, ledgerRef{}, err
				}
				needSettlement = account != nil && !e.OccurredAt.Before(account.OpeningEffectiveAt)
			}
			if needSettlement && settleDate == nil {
				return nil, ledgerRef{}, fmt.Errorf("%w: expected_settle_date is required for trades at or after the opening cut-off",
					ErrSettlementRequired)
			}
			eventID, err := r.insertEvent(ctx, tx, &e)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			e.ID = eventID
			next, err := r.replayPosition(ctx, tx, portfolioID, e.Symbol)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			next.Version = current.Version + 1
			next.LastEventID = eventID
			if err := r.upsertPosition(ctx, tx, &next, existed, expectedVersion); err != nil {
				return nil, ledgerRef{}, err
			}
			if needSettlement {
				sreq := TradeSettlementRequest{Currency: currency, ExpectedSettleDate: *settleDate,
					IdempotencyKey: meta.IdempotencyKey, ActorUserID: meta.ActorUserID}
				if _, err := r.insertSettlement(ctx, tx, &e, sreq, tradeRequestHash(&e, currency, *settleDate), SettlementPending); err != nil {
					return nil, ledgerRef{}, err
				}
			}
			res, err := r.tradeResultTx(ctx, tx, portfolioID, eventID, false)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			return res, ledgerRef{kind: ledgerResultPositionEvent, id: eventID}, nil
		})
}

// tradeResultTx 依持股事件 ID 組出成交結果：事件本身、該標的目前的持股、該成交的待交割（若有）。
func (r *positionRepo) tradeResultTx(ctx context.Context, tx *sqlx.Tx, portfolioID, eventID uint64, replayed bool) (*TradeResult, error) {
	var e PositionTransaction
	if err := tx.GetContext(ctx, &e, tx.Rebind(`SELECT `+positionTransactionColumns+`
			FROM position_transactions WHERE portfolio_id=? AND id=?`), portfolioID, eventID); err != nil {
		return nil, err
	}
	e.OccurredAt = ledgerTime(e.OccurredAt)
	pos, err := r.getPositionTx(ctx, tx, portfolioID, e.Symbol)
	if err != nil {
		return nil, err
	}
	res := &TradeResult{Event: &e, Position: pos, Replayed: replayed}
	if res.LaterAdjustments, err = r.laterAdjustmentsTx(ctx, tx, portfolioID, e.Symbol, e.OccurredAt, e.ID); err != nil {
		return nil, err
	}
	if s, err := r.getSettlementByTradeTx(ctx, tx, portfolioID, eventID, false); err != nil {
		return nil, err
	} else if s != nil {
		rows := []TradeSettlement{*s}
		if err := r.decorateSettlements(ctx, tx, rows, r.clock()); err != nil {
			return nil, err
		}
		res.Settlement = &rows[0]
	}
	return res, nil
}

// cashResultTx 依現金事件 ID 組出現金帳結果（開帳、入出金、交割確認的重送）。
func (r *positionRepo) cashResultTx(ctx context.Context, tx *sqlx.Tx, portfolioID, cashEventID uint64, replayed bool) (*CashLedgerResult, error) {
	ev, err := r.getCashEventTx(ctx, tx, cashEventID)
	if err != nil {
		return nil, err
	}
	if ev.PortfolioID != portfolioID {
		return nil, fmt.Errorf("cash event %d is not in portfolio %d", cashEventID, portfolioID)
	}
	now := r.clock()
	account, err := r.cashAccountAsOf(ctx, tx, portfolioID, ev.Currency, now)
	if err != nil {
		return nil, err
	}
	res := &CashLedgerResult{Account: account, Event: r.markScheduled(ev, now), Replayed: replayed}
	if ev.SettlementID.Valid {
		s, err := r.getSettlementTx(ctx, tx, portfolioID, uint64(ev.SettlementID.Int64), false)
		if err != nil {
			return nil, err
		}
		if s != nil {
			rows := []TradeSettlement{*s}
			if err := r.decorateSettlements(ctx, tx, rows, now); err != nil {
				return nil, err
			}
			res.Settlement = &rows[0]
		}
	}
	return res, nil
}

// CreateSettlementForTrade 為既有成交補建待交割：啟用時切點前成交、切點後才交割的期初待交割，
// 以及重升版盤點中舊版寫出、缺待交割的有效成交（T-098 第三節第 4、6 點）。
// 他鍵已補建同一筆成交回 *SettlementExistsError（帶既有那一列的 ID）。
func (r *positionRepo) CreateSettlementForTrade(ctx context.Context, portfolioID, tradeEventID uint64, req TradeSettlementRequest) (*CreateSettlementResult, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	meta := LedgerMeta{IdempotencyKey: req.IdempotencyKey, OperationCreatedAt: req.OperationCreatedAt, ActorUserID: req.ActorUserID}
	if err := meta.validate(); err != nil {
		return nil, err
	}
	currency, err := normalizeCurrency(req.Currency)
	if err != nil {
		return nil, err
	}
	if req.ExpectedSettleDate.IsZero() {
		return nil, fmt.Errorf("%w: expected_settle_date is required", ErrLedgerInvalidInput)
	}
	if tradeEventID == 0 {
		return nil, fmt.Errorf("%w: trade event id is required", ErrLedgerInvalidInput)
	}
	req.Currency = currency
	req.ExpectedSettleDate = ledgerDate(req.ExpectedSettleDate)
	hash := ledgerRequestHash(LedgerOpCreateSettlement, portfolioID, tradeEventID, currency,
		req.ExpectedSettleDate.Format("2006-01-02"))
	call := ledgerCall{portfolioID: portfolioID, operation: LedgerOpCreateSettlement, hash: hash, meta: meta}
	return runLedgerWrite(ctx, r, call,
		func(tx *sqlx.Tx, ref ledgerRef) (*CreateSettlementResult, error) {
			s, err := r.decoratedSettlementTx(ctx, tx, portfolioID, ref.id)
			if err != nil {
				return nil, err
			}
			return &CreateSettlementResult{Settlement: s, Replayed: true}, nil
		},
		func(tx *sqlx.Tx) (*CreateSettlementResult, ledgerRef, error) {
			trade, err := r.getTradeEventTx(ctx, tx, portfolioID, tradeEventID)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			settleHash := tradeRequestHash(trade, currency, req.ExpectedSettleDate)
			// 第二道防線（7.1）：待交割列上的鍵。正常流程已由 ledger_requests 擋下。
			if existing, err := r.getSettlementByKey(ctx, tx, portfolioID, req.IdempotencyKey); err != nil {
				return nil, ledgerRef{}, err
			} else if existing != nil {
				return nil, ledgerRef{}, ErrLedgerIdempotencyConflict
			}
			if s, err := r.getSettlementByTradeTx(ctx, tx, portfolioID, tradeEventID, false); err != nil {
				return nil, ledgerRef{}, err
			} else if s != nil {
				return nil, ledgerRef{}, &SettlementExistsError{SettlementID: s.ID}
			}
			if cancelled, err := r.tradeCancelledTx(ctx, tx, tradeEventID); err != nil {
				return nil, ledgerRef{}, err
			} else if cancelled {
				return nil, ledgerRef{}, fmt.Errorf("%w: trade %d is cancelled", ErrSettlementNotPending, tradeEventID)
			}
			account, err := r.getCashAccountTx(ctx, tx, portfolioID, currency, false)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			if account == nil {
				return nil, ledgerRef{}, ErrCashAccountNotFound
			}
			s, err := r.insertSettlement(ctx, tx, trade, req, settleHash, SettlementPending)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			ds, err := r.decoratedSettlementTx(ctx, tx, portfolioID, s.ID)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			return &CreateSettlementResult{Settlement: ds}, ledgerRef{kind: ledgerResultSettlement, id: s.ID}, nil
		})
}

func (r *positionRepo) decoratedSettlementTx(ctx context.Context, tx *sqlx.Tx, portfolioID, id uint64) (*TradeSettlement, error) {
	s, err := r.getSettlementTx(ctx, tx, portfolioID, id, false)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, fmt.Errorf("%w: settlement %d", ErrSettlementNotFound, id)
	}
	rows := []TradeSettlement{*s}
	if err := r.decorateSettlements(ctx, tx, rows, r.clock()); err != nil {
		return nil, err
	}
	return &rows[0], nil
}

// CancelTrade 撤銷一筆未交割的 BUY／SELL：追加 TRADE_CANCELLED、重放持股、待交割標為已撤銷，同一事務提交。
// 原成交 ID 的唯一約束照舊：同成交同理由（換鍵也一樣）回原結果，不同理由或已交割回 ErrSettlementNotPending，
// ⛔ 不會撤銷兩次。重放後若後續賣出超賣，整筆退回（錯誤帶第一筆受影響的事件 ID）。
// 現金帳已初始化、成交在切點之後卻缺待交割列（舊版寫出的錯登成交），同一事務補建一列已撤銷的對應列。
func (r *positionRepo) CancelTrade(ctx context.Context, req CancelTradeRequest) (*CancelTradeResult, error) {
	if err := requirePortfolioID(req.PortfolioID); err != nil {
		return nil, err
	}
	meta := LedgerMeta{IdempotencyKey: req.IdempotencyKey, OperationCreatedAt: req.OperationCreatedAt, ActorUserID: req.ActorUserID}
	if err := meta.validate(); err != nil {
		return nil, err
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		return nil, fmt.Errorf("%w: cancel reason is required", ErrPositionInvalidEvent)
	}
	if req.TradeEventID == 0 {
		return nil, fmt.Errorf("%w: trade event id is required", ErrLedgerInvalidInput)
	}
	cancelHash := ledgerRequestHash("CANCEL", req.PortfolioID, req.TradeEventID, req.Reason)
	hash := ledgerRequestHash(LedgerOpCancelTrade, cancelHash, req.ExpectedSettlementVersion)
	call := ledgerCall{portfolioID: req.PortfolioID, operation: LedgerOpCancelTrade, hash: hash, meta: meta}
	return runLedgerWrite(ctx, r, call,
		func(tx *sqlx.Tx, ref ledgerRef) (*CancelTradeResult, error) {
			return r.cancelResultTx(ctx, tx, req.PortfolioID, ref.id, true)
		},
		func(tx *sqlx.Tx) (*CancelTradeResult, ledgerRef, error) {
			trade, err := r.getTradeEventTx(ctx, tx, req.PortfolioID, req.TradeEventID)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			s, err := r.getSettlementByTradeTx(ctx, tx, req.PortfolioID, req.TradeEventID, true)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			if s != nil {
				switch s.Status {
				case SettlementCancelled:
					if s.CancelRequestHash.Valid && s.CancelRequestHash.String == cancelHash && s.CancelEventID.Valid {
						// 同成交同理由（換鍵）：回原結果，這把新鍵也登記成功、指向同一筆撤銷。
						res, err := r.cancelResultTx(ctx, tx, req.PortfolioID, uint64(s.CancelEventID.Int64), true)
						if err != nil {
							return nil, ledgerRef{}, err
						}
						return res, ledgerRef{kind: ledgerResultPositionEvent, id: res.CancelEvent}, nil
					}
					return nil, ledgerRef{}, fmt.Errorf("%w: trade %d is already cancelled", ErrSettlementNotPending, req.TradeEventID)
				case SettlementSettled:
					return nil, ledgerRef{}, fmt.Errorf("%w: trade %d is already settled", ErrSettlementNotPending, req.TradeEventID)
				}
				if s.Version != req.ExpectedSettlementVersion {
					return nil, ledgerRef{}, ErrSettlementVersionConflict
				}
			} else {
				account, err := r.getCashAccountTx(ctx, tx, req.PortfolioID, CashCurrencyTWD, false)
				if err != nil {
					return nil, ledgerRef{}, err
				}
				if account == nil || trade.OccurredAt.Before(account.OpeningEffectiveAt) {
					return nil, ledgerRef{}, fmt.Errorf("%w: trade %d has no pending settlement", ErrSettlementNotFound, req.TradeEventID)
				}
			}
			if cancelled, err := r.tradeCancelledTx(ctx, tx, req.TradeEventID); err != nil {
				return nil, ledgerRef{}, err
			} else if cancelled {
				return nil, ledgerRef{}, fmt.Errorf("%w: trade %d is already cancelled", ErrSettlementNotPending, req.TradeEventID)
			}

			current, existed, err := r.lockPosition(ctx, tx, req.PortfolioID, trade.Symbol)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			if !existed {
				return nil, ledgerRef{}, fmt.Errorf("%w: position projection missing for %s", ErrPositionInvalidEvent, trade.Symbol)
			}
			cancelEvent := &PositionTransaction{
				PortfolioID: req.PortfolioID, Symbol: trade.Symbol, EventType: PositionEventTradeCancelled,
				OccurredAt: r.clock(), Note: req.Reason,
				CancelsEventID: NewNullInt64(int64(req.TradeEventID)),
			}
			cancelID, err := r.insertEvent(ctx, tx, cancelEvent)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			next, err := r.replayPosition(ctx, tx, req.PortfolioID, trade.Symbol)
			if err != nil {
				// 撤銷造成後續賣出超賣：回 CANCEL_CAUSES_OVERSELL 與那筆賣出的細節（7.4 C）。
				var ov *PositionOversellError
				if errors.As(err, &ov) {
					return nil, ledgerRef{}, r.cancelOversellTx(ctx, tx, req.PortfolioID, trade.Symbol, ov)
				}
				return nil, ledgerRef{}, err
			}
			next.Version = current.Version + 1
			next.LastEventID = cancelID
			if err := r.upsertPosition(ctx, tx, &next, true, current.Version); err != nil {
				return nil, ledgerRef{}, err
			}
			if s != nil {
				res, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE position_trade_settlements
						SET status=?, cancel_event_id=?, cancel_request_hash=?, cancelled_by_user_id=?,
						    version=version+1, updated_at=CURRENT_TIMESTAMP
						WHERE id=? AND version=? AND status=?`),
					SettlementCancelled, cancelID, cancelHash, nullUserID(req.ActorUserID), s.ID, s.Version, SettlementPending)
				if err != nil {
					return nil, ledgerRef{}, err
				}
				if n, err := res.RowsAffected(); err != nil {
					return nil, ledgerRef{}, err
				} else if n == 0 {
					return nil, ledgerRef{}, ErrSettlementVersionConflict
				}
			} else {
				gapDate := ledgerDate(trade.OccurredAt)
				direction, amount, err := settlementFor(trade)
				if err != nil {
					return nil, ledgerRef{}, err
				}
				if _, err := insertReturningID(ctx, tx, r.driver, `INSERT INTO position_trade_settlements
						(portfolio_id,trade_event_id,currency,direction,amount,expected_settle_date,status,
						 cancel_event_id,cancel_request_hash,cancelled_by_user_id,
						 idempotency_key,request_hash,created_by_user_id,version)
						VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,1)`,
					req.PortfolioID, trade.ID, CashCurrencyTWD, direction, amount, gapDate, SettlementCancelled,
					cancelID, cancelHash, nullUserID(req.ActorUserID),
					fmt.Sprintf("cancel-gap:%d", trade.ID), tradeRequestHash(trade, CashCurrencyTWD, gapDate),
					nullUserID(req.ActorUserID)); err != nil {
					return nil, ledgerRef{}, err
				}
			}
			res, err := r.cancelResultTx(ctx, tx, req.PortfolioID, cancelID, false)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			return res, ledgerRef{kind: ledgerResultPositionEvent, id: cancelID}, nil
		})
}

// cancelResultTx 依 TRADE_CANCELLED 事件 ID 組出撤銷結果。
func (r *positionRepo) cancelResultTx(ctx context.Context, tx *sqlx.Tx, portfolioID, cancelEventID uint64, replayed bool) (*CancelTradeResult, error) {
	var cancel struct {
		Symbol  string `db:"symbol"`
		TradeID int64  `db:"cancels_event_id"`
	}
	if err := tx.GetContext(ctx, &cancel, tx.Rebind(`SELECT symbol, cancels_event_id FROM position_transactions
			WHERE portfolio_id=? AND id=? AND event_type=?`), portfolioID, cancelEventID, PositionEventTradeCancelled); err != nil {
		return nil, err
	}
	symbol := cancel.Symbol
	trade, err := r.getTradeEventTx(ctx, tx, portfolioID, uint64(cancel.TradeID))
	if err != nil {
		return nil, err
	}
	later, err := r.laterAdjustmentsTx(ctx, tx, portfolioID, symbol, trade.OccurredAt, trade.ID)
	if err != nil {
		return nil, err
	}
	var row TradeSettlement
	if err := tx.GetContext(ctx, &row, tx.Rebind(`SELECT `+settlementColumns+`
			FROM position_trade_settlements WHERE portfolio_id=? AND cancel_event_id=?`), portfolioID, cancelEventID); err != nil {
		return nil, err
	}
	rows := []TradeSettlement{row}
	if err := r.decorateSettlements(ctx, tx, rows, r.clock()); err != nil {
		return nil, err
	}
	pos, err := r.getPositionTx(ctx, tx, portfolioID, symbol)
	if err != nil {
		return nil, err
	}
	return &CancelTradeResult{Position: pos, Settlement: &rows[0], CancelEvent: cancelEventID, Replayed: replayed,
		LaterAdjustments: later}, nil
}

// OpenCashAccount 初始化 portfolio／幣別的現金帳：每組一次，允許確認為零，保存對帳切點與操作者。
func (r *positionRepo) OpenCashAccount(ctx context.Context, req OpenCashAccountRequest) (*CashLedgerResult, error) {
	if err := requirePortfolioID(req.PortfolioID); err != nil {
		return nil, err
	}
	meta := LedgerMeta{IdempotencyKey: req.IdempotencyKey, OperationCreatedAt: req.OperationCreatedAt, ActorUserID: req.ActorUserID}
	if err := meta.validate(); err != nil {
		return nil, err
	}
	currency, err := normalizeCurrency(req.Currency)
	if err != nil {
		return nil, err
	}
	if err := checkLedgerDecimal("amount", req.Amount); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCashInvalidEvent, err)
	}
	if req.Amount.IsNegative() {
		return nil, fmt.Errorf("%w: opening amount must be >= 0", ErrCashInvalidEvent)
	}
	if req.EffectiveAt.IsZero() {
		return nil, fmt.Errorf("%w: opening effective time is required", ErrCashInvalidEvent)
	}
	reason, evidence := strings.TrimSpace(req.Reason), strings.TrimSpace(req.Evidence)
	if err := validateCashText(reason, evidence); err != nil {
		return nil, err
	}
	effectiveAt := ledgerTime(req.EffectiveAt)
	hash := ledgerRequestHash(CashEventOpening, req.PortfolioID, currency, req.Amount, effectiveAt, 0, reason, evidence)
	call := ledgerCall{portfolioID: req.PortfolioID, operation: LedgerOpOpenAccount, hash: hash, meta: meta}
	return runLedgerWrite(ctx, r, call,
		func(tx *sqlx.Tx, ref ledgerRef) (*CashLedgerResult, error) {
			return r.cashResultTx(ctx, tx, req.PortfolioID, ref.id, true)
		},
		func(tx *sqlx.Tx) (*CashLedgerResult, ledgerRef, error) {
			if existing, err := r.getCashAccountTx(ctx, tx, req.PortfolioID, currency, true); err != nil {
				return nil, ledgerRef{}, err
			} else if existing != nil {
				return nil, ledgerRef{}, ErrCashAccountExists
			}
			accountID, err := insertReturningID(ctx, tx, r.driver, `INSERT INTO portfolio_cash_accounts
					(portfolio_id,currency,projected_balance,version,opening_effective_at,created_by_user_id)
					VALUES (?,?,0,1,?,?)`, req.PortfolioID, currency, effectiveAt, nullUserID(req.ActorUserID))
			if err != nil {
				return nil, ledgerRef{}, err
			}
			account := &CashAccount{ID: accountID, PortfolioID: req.PortfolioID, Currency: currency, Version: 1, OpeningEffectiveAt: effectiveAt}
			event := &CashEvent{
				EventType: CashEventOpening, Amount: req.Amount, EffectiveAt: effectiveAt,
				IdempotencyKey: req.IdempotencyKey, RequestHash: hash, Reason: reason, Evidence: evidence,
			}
			if req.ActorUserID != 0 {
				event.ActorUserID = NewNullInt64(int64(req.ActorUserID))
			}
			updated, saved, err := r.appendCashEvent(ctx, tx, account, event)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			gaps, err := r.settlementGapsTx(ctx, tx, req.PortfolioID, effectiveAt)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			return &CashLedgerResult{Account: updated, Event: saved, SettlementGaps: gaps},
				ledgerRef{kind: ledgerResultCashEvent, id: saved.ID}, nil
		})
}

// RecordCashEvent 寫入入金、出金或現金差額更正。依實際生效時間入帳，⛔ 不能早於期初切點；
// 任一受影響的歷史餘額小於零就整筆拒絕（登記成這把鍵的拒絕）。
func (r *positionRepo) RecordCashEvent(ctx context.Context, req CashEventRequest) (*CashLedgerResult, error) {
	if err := requirePortfolioID(req.PortfolioID); err != nil {
		return nil, err
	}
	meta := LedgerMeta{IdempotencyKey: req.IdempotencyKey, OperationCreatedAt: req.OperationCreatedAt, ActorUserID: req.ActorUserID}
	if err := meta.validate(); err != nil {
		return nil, err
	}
	currency, err := normalizeCurrency(req.Currency)
	if err != nil {
		return nil, err
	}
	if err := checkLedgerDecimal("amount", req.Amount); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCashInvalidEvent, err)
	}
	reason, evidence := strings.TrimSpace(req.Reason), strings.TrimSpace(req.Evidence)
	var signed decimal.Decimal
	switch req.EventType {
	case CashEventDeposit, CashEventWithdrawal:
		if !req.Amount.IsPositive() {
			return nil, fmt.Errorf("%w: %s amount must be positive", ErrCashInvalidEvent, req.EventType)
		}
		signed = req.Amount
		if req.EventType == CashEventWithdrawal {
			signed = req.Amount.Neg()
		}
	case CashEventCorrection:
		if req.Amount.IsZero() {
			return nil, fmt.Errorf("%w: correction amount must be non-zero", ErrCashInvalidEvent)
		}
		if reason == "" {
			return nil, fmt.Errorf("%w: correction reason is required", ErrCashInvalidEvent)
		}
		signed = req.Amount
	default:
		return nil, fmt.Errorf("%w: unsupported cash event type %q", ErrCashInvalidEvent, req.EventType)
	}
	if req.EffectiveAt.IsZero() {
		return nil, fmt.Errorf("%w: effective time is required", ErrCashInvalidEvent)
	}
	if req.EffectiveSeq < 0 {
		return nil, fmt.Errorf("%w: effective_seq must be >= 0", ErrCashInvalidEvent)
	}
	if err := validateCashText(reason, evidence); err != nil {
		return nil, err
	}
	effectiveAt := ledgerTime(req.EffectiveAt)
	eventHash := ledgerRequestHash(req.EventType, req.PortfolioID, currency, signed, effectiveAt, req.EffectiveSeq,
		reason, evidence, req.RefEventID)
	hash := ledgerRequestHash(LedgerOpCashEvent, eventHash, optionalVersion(req.ExpectedVersion))
	call := ledgerCall{portfolioID: req.PortfolioID, operation: LedgerOpCashEvent, hash: hash, meta: meta}
	return runLedgerWrite(ctx, r, call,
		func(tx *sqlx.Tx, ref ledgerRef) (*CashLedgerResult, error) {
			return r.cashResultTx(ctx, tx, req.PortfolioID, ref.id, true)
		},
		func(tx *sqlx.Tx) (*CashLedgerResult, ledgerRef, error) {
			account, err := r.getCashAccountTx(ctx, tx, req.PortfolioID, currency, true)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			if account == nil {
				return nil, ledgerRef{}, ErrCashAccountNotFound
			}
			// 第二道防線（7.1）：現金事件上的鍵。正常流程已由 ledger_requests 擋下。
			if ev, err := r.getCashEventByKeyTx(ctx, tx, account.ID, req.IdempotencyKey); err != nil {
				return nil, ledgerRef{}, err
			} else if ev != nil {
				return nil, ledgerRef{}, ErrLedgerIdempotencyConflict
			}
			if req.ExpectedVersion != nil && *req.ExpectedVersion != account.Version {
				return nil, ledgerRef{}, ErrCashVersionConflict
			}
			if effectiveAt.Before(account.OpeningEffectiveAt) {
				return nil, ledgerRef{}, fmt.Errorf("%w: effective time is before the opening cut-off", ErrCashInvalidEvent)
			}
			event := &CashEvent{
				EventType: req.EventType, Amount: signed, EffectiveAt: effectiveAt, EffectiveSeq: req.EffectiveSeq,
				IdempotencyKey: req.IdempotencyKey, RequestHash: eventHash, Reason: reason, Evidence: evidence,
			}
			if req.ActorUserID != 0 {
				event.ActorUserID = NewNullInt64(int64(req.ActorUserID))
			}
			if req.RefEventID != 0 {
				ref, err := r.getCashEventTx(ctx, tx, req.RefEventID)
				if isNoRows(err) || (err == nil && ref.AccountID != account.ID) {
					return nil, ledgerRef{}, fmt.Errorf("%w: referenced event %d is not in this account", ErrCashInvalidEvent, req.RefEventID)
				}
				if err != nil {
					return nil, ledgerRef{}, err
				}
				// 股利調整（T-098 7.4）：只能由 CORRECTION 直接引用 DIVIDEND，且要排在原股利之後。
				if err := r.checkDividendRef(ctx, tx, req.EventType, effectiveAt, req.EffectiveSeq, ref); err != nil {
					return nil, ledgerRef{}, err
				}
				event.RefEventID = NewNullInt64(int64(req.RefEventID))
			}
			updated, saved, err := r.appendCashEvent(ctx, tx, account, event)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			return &CashLedgerResult{Account: updated, Event: saved}, ledgerRef{kind: ledgerResultCashEvent, id: saved.ID}, nil
		})
}

// ConfirmSettlement 以實際現金生效時間確認交割：買入扣應付、賣出入應收，同一事務寫現金事件、
// 現金投影與待交割狀態。任一受影響的歷史餘額小於零就拒絕，待交割與持股保留、現金不變。
// 已交割的再送（換鍵）：內容相同回傳既有結果（新鍵也登記成功），不同內容回 ErrSettlementNotPending。
func (r *positionRepo) ConfirmSettlement(ctx context.Context, req ConfirmSettlementRequest) (*CashLedgerResult, error) {
	if err := requirePortfolioID(req.PortfolioID); err != nil {
		return nil, err
	}
	meta := LedgerMeta{IdempotencyKey: req.IdempotencyKey, OperationCreatedAt: req.OperationCreatedAt, ActorUserID: req.ActorUserID}
	if err := meta.validate(); err != nil {
		return nil, err
	}
	if req.SettlementID == 0 {
		return nil, fmt.Errorf("%w: settlement id is required", ErrLedgerInvalidInput)
	}
	if req.EffectiveAt.IsZero() {
		return nil, fmt.Errorf("%w: effective time is required", ErrCashInvalidEvent)
	}
	if req.EffectiveSeq < 0 {
		return nil, fmt.Errorf("%w: effective_seq must be >= 0", ErrCashInvalidEvent)
	}
	reason, evidence := strings.TrimSpace(req.Reason), strings.TrimSpace(req.Evidence)
	if err := validateCashText(reason, evidence); err != nil {
		return nil, err
	}
	effectiveAt := ledgerTime(req.EffectiveAt)
	eventHash := ledgerRequestHash(CashEventSettlement, req.PortfolioID, req.SettlementID, effectiveAt, req.EffectiveSeq, reason, evidence)
	hash := ledgerRequestHash(LedgerOpConfirmSettle, eventHash, req.ExpectedVersion)
	call := ledgerCall{portfolioID: req.PortfolioID, operation: LedgerOpConfirmSettle, hash: hash, meta: meta}
	return runLedgerWrite(ctx, r, call,
		func(tx *sqlx.Tx, ref ledgerRef) (*CashLedgerResult, error) {
			return r.cashResultTx(ctx, tx, req.PortfolioID, ref.id, true)
		},
		func(tx *sqlx.Tx) (*CashLedgerResult, ledgerRef, error) {
			s, err := r.getSettlementTx(ctx, tx, req.PortfolioID, req.SettlementID, true)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			if s == nil {
				return nil, ledgerRef{}, fmt.Errorf("%w: settlement %d", ErrSettlementNotFound, req.SettlementID)
			}
			switch s.Status {
			case SettlementSettled:
				ev, err := r.getCashEventTx(ctx, tx, uint64(s.CashEventID.Int64))
				if err != nil {
					return nil, ledgerRef{}, err
				}
				if ev.RequestHash != eventHash {
					if ev.IdempotencyKey == req.IdempotencyKey {
						return nil, ledgerRef{}, ErrLedgerIdempotencyConflict
					}
					return nil, ledgerRef{}, fmt.Errorf("%w: settlement %d is already settled", ErrSettlementNotPending, s.ID)
				}
				// 換鍵、同內容：回原結果，這把新鍵也登記成功、指向同一筆現金事件（v0.19 複審建議）。
				res, err := r.cashResultTx(ctx, tx, req.PortfolioID, ev.ID, true)
				if err != nil {
					return nil, ledgerRef{}, err
				}
				return res, ledgerRef{kind: ledgerResultCashEvent, id: ev.ID}, nil
			case SettlementCancelled:
				return nil, ledgerRef{}, fmt.Errorf("%w: settlement %d is cancelled", ErrSettlementNotPending, s.ID)
			}
			if s.Version != req.ExpectedVersion {
				return nil, ledgerRef{}, ErrSettlementVersionConflict
			}
			account, err := r.getCashAccountTx(ctx, tx, req.PortfolioID, s.Currency, true)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			if account == nil {
				return nil, ledgerRef{}, ErrCashAccountNotFound
			}
			if ev, err := r.getCashEventByKeyTx(ctx, tx, account.ID, req.IdempotencyKey); err != nil {
				return nil, ledgerRef{}, err
			} else if ev != nil {
				return nil, ledgerRef{}, ErrLedgerIdempotencyConflict
			}
			trade, err := r.getTradeEventTx(ctx, tx, req.PortfolioID, s.TradeEventID)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			if effectiveAt.Before(account.OpeningEffectiveAt) || effectiveAt.Before(trade.OccurredAt) {
				return nil, ledgerRef{}, fmt.Errorf("%w: settlement time must not precede the trade or the opening cut-off", ErrCashInvalidEvent)
			}
			amount := s.Amount
			if s.Direction == SettlementPay {
				amount = amount.Neg()
			}
			event := &CashEvent{
				EventType: CashEventSettlement, Amount: amount, EffectiveAt: effectiveAt, EffectiveSeq: req.EffectiveSeq,
				IdempotencyKey: req.IdempotencyKey, RequestHash: eventHash, Reason: reason, Evidence: evidence,
				SettlementID: NewNullInt64(int64(s.ID)),
			}
			if req.ActorUserID != 0 {
				event.ActorUserID = NewNullInt64(int64(req.ActorUserID))
			}
			updated, saved, err := r.appendCashEvent(ctx, tx, account, event)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			res, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE position_trade_settlements
					SET status=?, cash_event_id=?, version=version+1, updated_at=CURRENT_TIMESTAMP
					WHERE id=? AND version=? AND status=?`),
				SettlementSettled, saved.ID, s.ID, s.Version, SettlementPending)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			if n, err := res.RowsAffected(); err != nil {
				return nil, ledgerRef{}, err
			} else if n == 0 {
				return nil, ledgerRef{}, ErrSettlementVersionConflict
			}
			settled, err := r.getSettlementTx(ctx, tx, req.PortfolioID, s.ID, false)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			rows := []TradeSettlement{*settled}
			if err := r.decorateSettlements(ctx, tx, rows, updated.AsOf); err != nil {
				return nil, ledgerRef{}, err
			}
			return &CashLedgerResult{Account: updated, Event: saved, Settlement: &rows[0]},
				ledgerRef{kind: ledgerResultCashEvent, id: saved.ID}, nil
		})
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
