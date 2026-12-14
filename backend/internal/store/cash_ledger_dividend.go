package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// T-098 7.4 人工現金股利（store 層）。規格見 docs/plans/t098-portfolio-cash-ledger.md 7.4.1。
//
// 兩段式：先登錄「股利權利」（portfolio_dividends 的 ENTITLEMENT 列：除息日、預計發放日、預估淨額），
// 入帳時再寫一筆 DIVIDEND 現金事件（實收淨額、實際生效時間，dividend_id 指向權利）。撤銷是新增一列 CANCEL。
// portfolio_dividends 只新增、⛔ 不更新；權利的狀態在讀取時推導（有 CANCEL 列＝已撤銷、有 DIVIDEND 現金事件＝已入帳）。
//
// 股利調整：ref_event_id 指向 DIVIDEND 的 CORRECTION。只能直接引用 DIVIDEND（⛔ 不允許更正鏈），而且依現金重放的
// 排序（生效時間 → 同時次序）要嚴格排在原股利之後。一筆股利的收益 ＝ DIVIDEND ＋ 引用它的股利調整，各計一次。
//
// 鎖順序：portfolios → portfolio_cash_accounts（跟入出金相同；股利權利列沒有自己的鎖，靠 portfolio 鎖串行）。

const (
	DividendEntryEntitlement = "ENTITLEMENT"
	DividendEntryCancel      = "CANCEL"

	DividendStatusPending   = "PENDING"
	DividendStatusReceived  = "RECEIVED"
	DividendStatusCancelled = "CANCELLED"

	// LedgerInvalid 細節的 rule（前端依此顯示中文）。
	InvalidRuleDividendCorrectionOrder = "DIVIDEND_CORRECTION_ORDER"
	InvalidRuleDividendCorrectionChain = "DIVIDEND_CORRECTION_CHAIN"
	InvalidRuleDividendRefType         = "DIVIDEND_REF_REQUIRES_CORRECTION"
)

var (
	ErrDividendExists       = errors.New("an active dividend entitlement already exists for this symbol and ex-date")
	ErrDividendNotPending   = errors.New("dividend is not pending")
	ErrDividendNotFound     = errors.New("dividend not found")
	ErrCancelCausesOversell = errors.New("cancelling this trade would oversell a later SELL")
)

// DividendExistsError：同一標的同一除息日已有一筆有效的權利，帶它的 ID。
type DividendExistsError struct {
	DividendID uint64
}

func (e *DividendExistsError) Error() string {
	return fmt.Sprintf("%v: dividend %d", ErrDividendExists, e.DividendID)
}

func (e *DividendExistsError) Is(target error) bool { return target == ErrDividendExists }

// CancelOversellError：撤銷之後重放到一筆賣出時股數不足（7.4 C）。SettlementID 是那筆賣出的待交割（0＝沒有）。
type CancelOversellError struct {
	Symbol          string
	SellEventID     uint64
	SellOccurredAt  time.Time
	SellShares      decimal.Decimal
	AvailableShares decimal.Decimal
	SettlementID    uint64
}

func (e *CancelOversellError) Error() string {
	return fmt.Sprintf("%v: %s SELL %d at %s sells %s, only %s available", ErrCancelCausesOversell, e.Symbol, e.SellEventID,
		e.SellOccurredAt.UTC().Format(time.RFC3339), e.SellShares.String(), e.AvailableShares.String())
}

func (e *CancelOversellError) Is(target error) bool { return target == ErrCancelCausesOversell }

func (e *CancelOversellError) details() map[string]any {
	d := map[string]any{
		"symbol": e.Symbol, "sell_event_id": e.SellEventID,
		"sell_occurred_at": e.SellOccurredAt.UTC().Format(time.RFC3339),
		"sell_shares":      e.SellShares.String(), "available_shares": e.AvailableShares.String(),
	}
	if e.SettlementID != 0 {
		d["settlement_id"] = e.SettlementID
	}
	return d
}

// LedgerInvalidError：帶細節的 INVALID（例如股利調整的順序要指出原股利的時間與次序）。
type LedgerInvalidError struct {
	Message string
	Details map[string]any
}

func (e *LedgerInvalidError) Error() string {
	return fmt.Sprintf("%v: %s", ErrCashInvalidEvent, e.Message)
}
func (e *LedgerInvalidError) Unwrap() error { return ErrCashInvalidEvent }

// DividendCancel：撤銷那一列。
type DividendCancel struct {
	ID              uint64    `db:"id"                  json:"id"`
	DividendID      uint64    `db:"cancels_dividend_id" json:"dividend_id"`
	Reason          string    `db:"reason"              json:"reason"`
	IdempotencyKey  string    `db:"idempotency_key"     json:"idempotency_key"`
	RequestHash     string    `db:"request_hash"        json:"-"`
	CreatedByUserID NullInt64 `db:"created_by_user_id"  json:"created_by_user_id"`
	CreatedAt       time.Time `db:"created_at"          json:"created_at"`
}

// Dividend：一筆股利權利與推導的狀態。日期以 YYYY-MM-DD 回傳。
type Dividend struct {
	ID              uint64              `db:"id"                 json:"id"`
	PortfolioID     uint64              `db:"portfolio_id"       json:"portfolio_id"`
	Currency        string              `db:"currency"           json:"currency"`
	Symbol          string              `db:"symbol"             json:"symbol"`
	ExDateValue     time.Time           `db:"ex_date"            json:"-"`
	PayDateValue    time.Time           `db:"expected_pay_date"  json:"-"`
	ExpectedAmount  decimal.Decimal     `db:"expected_amount"    json:"expected_amount"`
	GrossAmount     decimal.NullDecimal `db:"gross_amount"       json:"gross_amount"`
	DeductionNote   string              `db:"deduction_note"     json:"deduction_note"`
	Reason          string              `db:"reason"             json:"reason"`
	Evidence        string              `db:"evidence"           json:"evidence"`
	IdempotencyKey  string              `db:"idempotency_key"    json:"idempotency_key"`
	RequestHash     string              `db:"request_hash"       json:"-"`
	CreatedByUserID NullInt64           `db:"created_by_user_id" json:"created_by_user_id"`
	CreatedAt       time.Time           `db:"created_at"         json:"created_at"`

	// 以下讀取時推導、⛔ 不存 DB。
	ExDate          string `db:"-" json:"ex_date"`
	ExpectedPayDate string `db:"-" json:"expected_pay_date"`
	Status          string `db:"-" json:"status"`
	// Overdue：待入帳、預計發放日早於讀取當下的台北日期（發放日當天還不算）。
	Overdue   bool            `db:"-" json:"overdue"`
	CashEvent *CashEvent      `db:"-" json:"cash_event"`
	Cancel    *DividendCancel `db:"-" json:"cancel"`
	// ReceivedAmount：DIVIDEND 的實收淨額；AdjustmentTotal：引用它的股利調整合計；NetIncome ＝ 兩者相加（未入帳是 null）。
	ReceivedAmount  *decimal.Decimal `db:"-" json:"received_amount"`
	AdjustmentTotal decimal.Decimal  `db:"-" json:"adjustment_total"`
	NetIncome       *decimal.Decimal `db:"-" json:"net_income"`
	Adjustments     []CashEvent      `db:"-" json:"adjustments"`
}

// DividendReceipt：入帳的內容（確認入帳，或登錄時同時入帳）。
type DividendReceipt struct {
	Amount       decimal.Decimal
	EffectiveAt  time.Time
	EffectiveSeq int
}

// CreateDividendRequest：登錄股利權利。Received 有值時同一事務登錄並入帳（收到才登錄），
// 此時 ExpectedPayDate／ExpectedAmount 可不帶，伺服器補成入帳時間的台北日期與實收淨額。
type CreateDividendRequest struct {
	PortfolioID        uint64
	Currency           string
	Symbol             string
	ExDate             time.Time
	ExpectedPayDate    *time.Time
	ExpectedAmount     *decimal.Decimal
	GrossAmount        *decimal.Decimal
	DeductionNote      string
	Reason             string
	Evidence           string
	Received           *DividendReceipt
	ActorUserID        uint64
	IdempotencyKey     string
	OperationCreatedAt time.Time
}

type ReceiveDividendRequest struct {
	PortfolioID uint64
	DividendID  uint64
	DividendReceipt
	Reason             string
	Evidence           string
	ActorUserID        uint64
	IdempotencyKey     string
	OperationCreatedAt time.Time
}

type CancelDividendRequest struct {
	PortfolioID        uint64
	DividendID         uint64
	Reason             string
	ActorUserID        uint64
	IdempotencyKey     string
	OperationCreatedAt time.Time
}

type DividendResult struct {
	Dividend *Dividend    `json:"dividend"`
	Account  *CashAccount `json:"account"`
	Replayed bool         `json:"replayed"`
}

const dividendColumns = `id,portfolio_id,currency,symbol,ex_date,expected_pay_date,expected_amount,gross_amount,
	deduction_note,reason,evidence,idempotency_key,request_hash,created_by_user_id,created_at`

const dividendCancelColumns = `id,cancels_dividend_id,reason,idempotency_key,request_hash,created_by_user_id,created_at`

// taipeiDate：t 的台北日期（UTC 零時，跟 DATE 欄位同一個表示法）。
func taipeiDate(t time.Time) time.Time {
	return ledgerDate(t.In(taipeiZone))
}

// taipeiDayStart：日期 d（DATE 欄位的值）的台北 00:00。
func taipeiDayStart(d time.Time) time.Time {
	y, m, day := d.Date()
	return time.Date(y, m, day, 0, 0, 0, 0, taipeiZone).UTC()
}

func dateText(d time.Time) string { return ledgerDate(d).Format("2006-01-02") }

func dividendReceiveHash(portfolioID, dividendID uint64, rc DividendReceipt, reason, evidence string) string {
	return ledgerRequestHash(CashEventDividend, portfolioID, dividendID, rc.Amount, ledgerTime(rc.EffectiveAt),
		rc.EffectiveSeq, reason, evidence)
}

func validateReceipt(rc *DividendReceipt) error {
	if err := checkLedgerDecimal("received amount", rc.Amount); err != nil {
		return fmt.Errorf("%w: %v", ErrCashInvalidEvent, err)
	}
	if !rc.Amount.IsPositive() {
		return fmt.Errorf("%w: received amount must be positive", ErrCashInvalidEvent)
	}
	if rc.EffectiveAt.IsZero() {
		return fmt.Errorf("%w: received time is required", ErrCashInvalidEvent)
	}
	if rc.EffectiveSeq < 0 {
		return fmt.Errorf("%w: effective_seq must be >= 0", ErrCashInvalidEvent)
	}
	rc.EffectiveAt = ledgerTime(rc.EffectiveAt)
	return nil
}

func validateDividendText(reason, evidence string) error {
	if reason == "" || evidence == "" {
		return fmt.Errorf("%w: reason and evidence are required", ErrCashInvalidEvent)
	}
	return validateCashText(reason, evidence)
}

func optionalDecimalText(d *decimal.Decimal) string {
	if d == nil {
		return "none"
	}
	return d.String()
}

func optionalDateText(d *time.Time) string {
	if d == nil || d.IsZero() {
		return "none"
	}
	return dateText(*d)
}

// CreateDividend 登錄一筆股利權利（可同時入帳）。
func (r *positionRepo) CreateDividend(ctx context.Context, req CreateDividendRequest) (*DividendResult, error) {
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
	symbol := strings.ToUpper(strings.TrimSpace(req.Symbol))
	if symbol == "" || len(symbol) > 10 {
		return nil, fmt.Errorf("%w: symbol is required (at most 10 characters)", ErrCashInvalidEvent)
	}
	if req.ExDate.IsZero() {
		return nil, fmt.Errorf("%w: ex_date is required", ErrCashInvalidEvent)
	}
	exDate := ledgerDate(req.ExDate)
	reason, evidence := strings.TrimSpace(req.Reason), strings.TrimSpace(req.Evidence)
	if err := validateDividendText(reason, evidence); err != nil {
		return nil, err
	}
	note := strings.TrimSpace(req.DeductionNote)
	if len(note) > 2000 {
		return nil, fmt.Errorf("%w: deduction_note too long", ErrCashInvalidEvent)
	}
	var gross decimal.NullDecimal
	if req.GrossAmount != nil {
		if err := checkLedgerDecimal("gross_amount", *req.GrossAmount); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrCashInvalidEvent, err)
		}
		if !req.GrossAmount.IsPositive() {
			return nil, fmt.Errorf("%w: gross_amount must be positive", ErrCashInvalidEvent)
		}
		gross = decimal.NullDecimal{Decimal: *req.GrossAmount, Valid: true}
	}
	var receipt *DividendReceipt
	if req.Received != nil {
		rc := *req.Received
		if err := validateReceipt(&rc); err != nil {
			return nil, err
		}
		receipt = &rc
	}
	// 預計發放日與預估淨額：分兩步時必填；收到才登錄時沒帶就補成入帳時間的台北日期與實收淨額（v0.35）。
	var payDate time.Time
	switch {
	case req.ExpectedPayDate != nil && !req.ExpectedPayDate.IsZero():
		payDate = ledgerDate(*req.ExpectedPayDate)
	case receipt != nil:
		payDate = taipeiDate(receipt.EffectiveAt)
	default:
		return nil, fmt.Errorf("%w: expected_pay_date is required", ErrCashInvalidEvent)
	}
	var expected decimal.Decimal
	switch {
	case req.ExpectedAmount != nil:
		expected = *req.ExpectedAmount
	case receipt != nil:
		expected = receipt.Amount
	default:
		return nil, fmt.Errorf("%w: expected_amount is required", ErrCashInvalidEvent)
	}
	if err := checkLedgerDecimal("expected_amount", expected); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCashInvalidEvent, err)
	}
	if !expected.IsPositive() {
		return nil, fmt.Errorf("%w: expected_amount must be positive", ErrCashInvalidEvent)
	}
	if payDate.Before(exDate) {
		return nil, fmt.Errorf("%w: expected_pay_date must not precede ex_date", ErrCashInvalidEvent)
	}
	receiptHash := "none"
	if receipt != nil {
		receiptHash = ledgerRequestHash(receipt.Amount, receipt.EffectiveAt, receipt.EffectiveSeq)
	}
	// 指紋照請求原樣（補值之前）。
	hash := ledgerRequestHash(LedgerOpCreateDividend, req.PortfolioID, currency, symbol, dateText(exDate),
		optionalDateText(req.ExpectedPayDate), optionalDecimalText(req.ExpectedAmount), optionalDecimalText(req.GrossAmount),
		note, reason, evidence, receiptHash)
	call := ledgerCall{portfolioID: req.PortfolioID, operation: LedgerOpCreateDividend, hash: hash, meta: meta}
	return runLedgerWrite(ctx, r, call,
		func(tx *sqlx.Tx, ref ledgerRef) (*DividendResult, error) {
			return r.dividendResultTx(ctx, tx, req.PortfolioID, ref, true)
		},
		func(tx *sqlx.Tx) (*DividendResult, ledgerRef, error) {
			account, err := r.getCashAccountTx(ctx, tx, req.PortfolioID, currency, true)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			if account == nil {
				return nil, ledgerRef{}, ErrCashAccountNotFound
			}
			if exDate.Before(taipeiDate(account.OpeningEffectiveAt)) {
				return nil, ledgerRef{}, fmt.Errorf("%w: ex_date is before the opening cut-off date", ErrCashInvalidEvent)
			}
			existing, err := r.dividendsTx(ctx, tx, req.PortfolioID, 0)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			for _, d := range existing {
				if d.Currency == currency && d.Symbol == symbol && d.ExDate == dateText(exDate) && d.Cancel == nil {
					return nil, ledgerRef{}, &DividendExistsError{DividendID: d.ID}
				}
			}
			id, err := insertReturningID(ctx, tx, r.driver, `INSERT INTO portfolio_dividends
					(portfolio_id,currency,entry_type,symbol,ex_date,expected_pay_date,expected_amount,gross_amount,
					 deduction_note,reason,evidence,idempotency_key,request_hash,created_by_user_id)
					VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				req.PortfolioID, currency, DividendEntryEntitlement, symbol, exDate, payDate, expected, gross,
				note, reason, evidence, req.IdempotencyKey, hash, nullUserID(req.ActorUserID))
			if err != nil {
				return nil, ledgerRef{}, err
			}
			if receipt != nil {
				d := &Dividend{ID: id, PortfolioID: req.PortfolioID, Currency: currency, Symbol: symbol, ExDateValue: exDate}
				if _, err := r.receiveDividendTx(ctx, tx, d, *receipt, reason, evidence, req.IdempotencyKey, req.ActorUserID); err != nil {
					return nil, ledgerRef{}, err
				}
			}
			ref := ledgerRef{kind: ledgerResultDividend, id: id}
			res, err := r.dividendResultTx(ctx, tx, req.PortfolioID, ref, false)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			return res, ref, nil
		})
}

// receiveDividendTx 寫 DIVIDEND 現金事件（帳戶在這裡鎖）：入帳時間⛔ 不早於除息日的台北 00:00、⛔ 不早於期初切點；
// 照現有規則重放、檢查非負與同時順序。
func (r *positionRepo) receiveDividendTx(ctx context.Context, tx *sqlx.Tx, d *Dividend, rc DividendReceipt,
	reason, evidence, key string, actor uint64) (*CashEvent, error) {
	account, err := r.getCashAccountTx(ctx, tx, d.PortfolioID, d.Currency, true)
	if err != nil {
		return nil, err
	}
	if account == nil {
		return nil, ErrCashAccountNotFound
	}
	if ev, err := r.getCashEventByKeyTx(ctx, tx, account.ID, key); err != nil {
		return nil, err
	} else if ev != nil {
		return nil, ErrLedgerIdempotencyConflict
	}
	if rc.EffectiveAt.Before(taipeiDayStart(d.ExDateValue)) {
		return nil, fmt.Errorf("%w: received time must not precede the ex-date (Taipei 00:00)", ErrCashInvalidEvent)
	}
	if rc.EffectiveAt.Before(account.OpeningEffectiveAt) {
		return nil, fmt.Errorf("%w: received time is before the opening cut-off", ErrCashInvalidEvent)
	}
	event := &CashEvent{
		EventType: CashEventDividend, Amount: rc.Amount, EffectiveAt: rc.EffectiveAt, EffectiveSeq: rc.EffectiveSeq,
		IdempotencyKey: key, RequestHash: dividendReceiveHash(d.PortfolioID, d.ID, rc, reason, evidence),
		Reason: reason, Evidence: evidence, DividendID: NewNullInt64(int64(d.ID)),
	}
	if actor != 0 {
		event.ActorUserID = NewNullInt64(int64(actor))
	}
	_, saved, err := r.appendCashEvent(ctx, tx, account, event)
	return saved, err
}

// ReceiveDividend 確認一筆待入帳的權利。已入帳且內容相同（換鍵）回原結果；已入帳不同內容或已撤銷回 DIVIDEND_NOT_PENDING。
func (r *positionRepo) ReceiveDividend(ctx context.Context, req ReceiveDividendRequest) (*DividendResult, error) {
	if err := requirePortfolioID(req.PortfolioID); err != nil {
		return nil, err
	}
	meta := LedgerMeta{IdempotencyKey: req.IdempotencyKey, OperationCreatedAt: req.OperationCreatedAt, ActorUserID: req.ActorUserID}
	if err := meta.validate(); err != nil {
		return nil, err
	}
	if req.DividendID == 0 {
		return nil, fmt.Errorf("%w: dividend id is required", ErrLedgerInvalidInput)
	}
	rc := req.DividendReceipt
	if err := validateReceipt(&rc); err != nil {
		return nil, err
	}
	reason, evidence := strings.TrimSpace(req.Reason), strings.TrimSpace(req.Evidence)
	if err := validateDividendText(reason, evidence); err != nil {
		return nil, err
	}
	eventHash := dividendReceiveHash(req.PortfolioID, req.DividendID, rc, reason, evidence)
	call := ledgerCall{portfolioID: req.PortfolioID, operation: LedgerOpReceiveDividend,
		hash: ledgerRequestHash(LedgerOpReceiveDividend, eventHash), meta: meta}
	return runLedgerWrite(ctx, r, call,
		func(tx *sqlx.Tx, ref ledgerRef) (*DividendResult, error) {
			return r.dividendResultTx(ctx, tx, req.PortfolioID, ref, true)
		},
		func(tx *sqlx.Tx) (*DividendResult, ledgerRef, error) {
			d, err := r.dividendTx(ctx, tx, req.PortfolioID, req.DividendID)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			switch {
			case d.Cancel != nil:
				return nil, ledgerRef{}, fmt.Errorf("%w: dividend %d is cancelled", ErrDividendNotPending, d.ID)
			case d.CashEvent != nil:
				if d.CashEvent.RequestHash != eventHash {
					return nil, ledgerRef{}, fmt.Errorf("%w: dividend %d is already received", ErrDividendNotPending, d.ID)
				}
				// 換鍵、同內容：回原結果，這把新鍵也登記成功、指向同一筆現金事件（跟交割確認相同）。
				ref := ledgerRef{kind: ledgerResultCashEvent, id: d.CashEvent.ID}
				res, err := r.dividendResultTx(ctx, tx, req.PortfolioID, ref, true)
				if err != nil {
					return nil, ledgerRef{}, err
				}
				return res, ref, nil
			}
			saved, err := r.receiveDividendTx(ctx, tx, d, rc, reason, evidence, req.IdempotencyKey, req.ActorUserID)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			ref := ledgerRef{kind: ledgerResultCashEvent, id: saved.ID}
			res, err := r.dividendResultTx(ctx, tx, req.PortfolioID, ref, false)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			return res, ref, nil
		})
}

// CancelDividend 撤銷一筆待入帳的權利（新增一列 CANCEL）。已入帳的⛔ 不能撤銷（實收錯了用股利調整）。
// 已撤銷且理由相同（換鍵）回原結果；不同理由回 DIVIDEND_NOT_PENDING。
func (r *positionRepo) CancelDividend(ctx context.Context, req CancelDividendRequest) (*DividendResult, error) {
	if err := requirePortfolioID(req.PortfolioID); err != nil {
		return nil, err
	}
	meta := LedgerMeta{IdempotencyKey: req.IdempotencyKey, OperationCreatedAt: req.OperationCreatedAt, ActorUserID: req.ActorUserID}
	if err := meta.validate(); err != nil {
		return nil, err
	}
	if req.DividendID == 0 {
		return nil, fmt.Errorf("%w: dividend id is required", ErrLedgerInvalidInput)
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return nil, fmt.Errorf("%w: cancel reason is required", ErrCashInvalidEvent)
	}
	if err := validateCashText(reason, ""); err != nil {
		return nil, err
	}
	cancelHash := ledgerRequestHash(LedgerOpCancelDividend, req.PortfolioID, req.DividendID, reason)
	call := ledgerCall{portfolioID: req.PortfolioID, operation: LedgerOpCancelDividend, hash: cancelHash, meta: meta}
	return runLedgerWrite(ctx, r, call,
		func(tx *sqlx.Tx, ref ledgerRef) (*DividendResult, error) {
			return r.dividendResultTx(ctx, tx, req.PortfolioID, ref, true)
		},
		func(tx *sqlx.Tx) (*DividendResult, ledgerRef, error) {
			d, err := r.dividendTx(ctx, tx, req.PortfolioID, req.DividendID)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			ref := ledgerRef{kind: ledgerResultDividend, id: d.ID}
			switch {
			case d.Cancel != nil:
				if d.Cancel.RequestHash != cancelHash {
					return nil, ledgerRef{}, fmt.Errorf("%w: dividend %d is already cancelled", ErrDividendNotPending, d.ID)
				}
				res, err := r.dividendResultTx(ctx, tx, req.PortfolioID, ref, true)
				if err != nil {
					return nil, ledgerRef{}, err
				}
				return res, ref, nil
			case d.CashEvent != nil:
				return nil, ledgerRef{}, fmt.Errorf("%w: dividend %d is already received", ErrDividendNotPending, d.ID)
			}
			if _, err := insertReturningID(ctx, tx, r.driver, `INSERT INTO portfolio_dividends
					(portfolio_id,currency,entry_type,cancels_dividend_id,deduction_note,reason,evidence,
					 idempotency_key,request_hash,created_by_user_id)
					VALUES (?,?,?,?,'',?,'',?,?,?)`,
				req.PortfolioID, d.Currency, DividendEntryCancel, d.ID, reason, req.IdempotencyKey, cancelHash,
				nullUserID(req.ActorUserID)); err != nil {
				return nil, ledgerRef{}, err
			}
			res, err := r.dividendResultTx(ctx, tx, req.PortfolioID, ref, false)
			if err != nil {
				return nil, ledgerRef{}, err
			}
			return res, ref, nil
		})
}

// dividendResultTx 依結果參照組出回應：dividend 是權利 ID，cash_event 是入帳的現金事件 ID。
func (r *positionRepo) dividendResultTx(ctx context.Context, tx *sqlx.Tx, portfolioID uint64, ref ledgerRef, replayed bool) (*DividendResult, error) {
	id := ref.id
	if ref.kind == ledgerResultCashEvent {
		ev, err := r.getCashEventTx(ctx, tx, ref.id)
		if err != nil {
			return nil, err
		}
		if ev.PortfolioID != portfolioID || !ev.DividendID.Valid {
			return nil, fmt.Errorf("cash event %d is not a dividend receipt of portfolio %d", ref.id, portfolioID)
		}
		id = uint64(ev.DividendID.Int64)
	}
	d, err := r.dividendTx(ctx, tx, portfolioID, id)
	if err != nil {
		return nil, err
	}
	account, err := r.cashAccountAsOf(ctx, tx, portfolioID, d.Currency, r.clock())
	if err != nil && !errors.Is(err, ErrCashAccountNotFound) {
		return nil, err
	}
	return &DividendResult{Dividend: d, Account: account, Replayed: replayed}, nil
}

// dividendTx 讀一筆權利（含推導的狀態）；找不到回 ErrDividendNotFound。
func (r *positionRepo) dividendTx(ctx context.Context, tx *sqlx.Tx, portfolioID, id uint64) (*Dividend, error) {
	rows, err := r.dividendsTx(ctx, tx, portfolioID, id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("%w: dividend %d", ErrDividendNotFound, id)
	}
	return &rows[0], nil
}

// dividendsTx 讀 portfolio 的股利權利（onlyID≠0 時只讀那一筆）並推導狀態、入帳事件與股利調整。
func (r *positionRepo) dividendsTx(ctx context.Context, q sqlx.QueryerContext, portfolioID, onlyID uint64) ([]Dividend, error) {
	query := `SELECT ` + dividendColumns + ` FROM portfolio_dividends WHERE portfolio_id=? AND entry_type=?`
	args := []any{portfolioID, DividendEntryEntitlement}
	if onlyID != 0 {
		query += ` AND id=?`
		args = append(args, onlyID)
	}
	var rows []Dividend
	if err := sqlx.SelectContext(ctx, q, &rows, sqlx.Rebind(sqlx.BindType(r.driver), query), args...); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return rows, nil
	}
	var cancels []DividendCancel
	if err := sqlx.SelectContext(ctx, q, &cancels, sqlx.Rebind(sqlx.BindType(r.driver), `SELECT `+dividendCancelColumns+`
			FROM portfolio_dividends WHERE portfolio_id=? AND entry_type=?`), portfolioID, DividendEntryCancel); err != nil {
		return nil, err
	}
	cancelBy := map[uint64]*DividendCancel{}
	for i := range cancels {
		cancels[i].CreatedAt = ledgerTime(cancels[i].CreatedAt)
		cancelBy[cancels[i].DividendID] = &cancels[i]
	}
	// 股利的現金事件：DIVIDEND，以及 ref_event_id 指向 DIVIDEND 的 CORRECTION（股利調整）。
	var events []CashEvent
	if err := sqlx.SelectContext(ctx, q, &events, sqlx.Rebind(sqlx.BindType(r.driver), `SELECT `+cashEventColumns+`
			FROM portfolio_cash_events WHERE portfolio_id=? AND (event_type=? OR ref_event_id IS NOT NULL)`),
		portfolioID, CashEventDividend); err != nil {
		return nil, err
	}
	now := r.clock()
	receiptBy := map[uint64]*CashEvent{}
	byCashID := map[uint64]uint64{}
	for i := range events {
		e := r.markScheduled(&events[i], now)
		if e.EventType == CashEventDividend && e.DividendID.Valid {
			receiptBy[uint64(e.DividendID.Int64)] = e
			byCashID[e.ID] = uint64(e.DividendID.Int64)
		}
	}
	adjustments := map[uint64][]CashEvent{}
	for _, e := range events {
		if e.EventType != CashEventCorrection || !e.RefEventID.Valid {
			continue
		}
		if did, ok := byCashID[uint64(e.RefEventID.Int64)]; ok {
			adjustments[did] = append(adjustments[did], e)
		}
	}
	today := dateText(taipeiDate(now))
	for i := range rows {
		d := &rows[i]
		d.ExDate, d.ExpectedPayDate = dateText(d.ExDateValue), dateText(d.PayDateValue)
		d.CreatedAt = ledgerTime(d.CreatedAt)
		d.AdjustmentTotal = decimal.Zero
		d.Adjustments = []CashEvent{}
		d.Cancel = cancelBy[d.ID]
		d.CashEvent = receiptBy[d.ID]
		switch {
		case d.Cancel != nil:
			d.Status = DividendStatusCancelled
		case d.CashEvent != nil:
			d.Status = DividendStatusReceived
			received := d.CashEvent.Amount
			d.ReceivedAmount = &received
			adj := adjustments[d.ID]
			sortCashEvents(adj)
			for _, a := range adj {
				d.AdjustmentTotal = d.AdjustmentTotal.Add(a.Amount)
			}
			d.Adjustments = append(d.Adjustments, adj...)
			net := received.Add(d.AdjustmentTotal)
			d.NetIncome = &net
		default:
			d.Status = DividendStatusPending
			d.Overdue = d.ExpectedPayDate < today
		}
	}
	return rows, nil
}

// ListDividends 列出股利權利（除息日新到舊）。status 空白＝全部，否則是 PENDING／RECEIVED／CANCELLED。
func (r *positionRepo) ListDividends(ctx context.Context, portfolioID uint64, status string) ([]Dividend, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	status = strings.ToUpper(strings.TrimSpace(status))
	switch status {
	case "", DividendStatusPending, DividendStatusReceived, DividendStatusCancelled:
	default:
		return nil, fmt.Errorf("%w: unsupported dividend status %q", ErrLedgerInvalidInput, status)
	}
	tx, err := r.beginReadTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := r.dividendsTx(ctx, tx, portfolioID, 0)
	if err != nil {
		return nil, err
	}
	out := []Dividend{}
	for _, d := range rows {
		if status == "" || d.Status == status {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ExDate != out[j].ExDate {
			return out[i].ExDate > out[j].ExDate
		}
		return out[i].ID > out[j].ID
	})
	return out, tx.Commit()
}

// checkDividendRef：現金事件的 ref_event_id 指向 DIVIDEND 或股利調整時的規則（7.4.1 v0.35／v0.36）。
func (r *positionRepo) checkDividendRef(ctx context.Context, tx *sqlx.Tx, eventType string, at time.Time, seq int, ref *CashEvent) error {
	switch {
	case ref.EventType == CashEventDividend:
		if eventType != CashEventCorrection {
			return &LedgerInvalidError{Message: "only a CORRECTION may reference a DIVIDEND",
				Details: map[string]any{"rule": InvalidRuleDividendRefType, "dividend_cash_event_id": ref.ID}}
		}
		refAt := ledgerTime(ref.EffectiveAt)
		if at.After(refAt) || (at.Equal(refAt) && seq > ref.EffectiveSeq) {
			return nil
		}
		return &LedgerInvalidError{
			Message: fmt.Sprintf("dividend correction must be ordered after the dividend (cash event %d at %s seq %d)",
				ref.ID, refAt.Format(time.RFC3339), ref.EffectiveSeq),
			Details: map[string]any{"rule": InvalidRuleDividendCorrectionOrder, "dividend_cash_event_id": ref.ID,
				"dividend_effective_at": refAt.Format(time.RFC3339), "dividend_effective_seq": ref.EffectiveSeq},
		}
	case ref.EventType == CashEventCorrection && ref.RefEventID.Valid:
		parent, err := r.getCashEventTx(ctx, tx, uint64(ref.RefEventID.Int64))
		if err != nil {
			return err
		}
		if parent.EventType == CashEventDividend {
			return &LedgerInvalidError{Message: "a dividend correction cannot be referenced; reference the DIVIDEND itself",
				Details: map[string]any{"rule": InvalidRuleDividendCorrectionChain, "dividend_cash_event_id": parent.ID}}
		}
	}
	return nil
}

// cancelOversellTx 把重放的超賣錯誤轉成 CANCEL_CAUSES_OVERSELL（帶那筆賣出的待交割 ID，若有）。
func (r *positionRepo) cancelOversellTx(ctx context.Context, tx *sqlx.Tx, portfolioID uint64, symbol string, ov *PositionOversellError) error {
	out := &CancelOversellError{Symbol: symbol, SellEventID: ov.SellEventID, SellOccurredAt: ov.OccurredAt,
		SellShares: ov.SellShares, AvailableShares: ov.AvailableShares}
	s, err := r.getSettlementByTradeTx(ctx, tx, portfolioID, ov.SellEventID, false)
	if err != nil {
		return err
	}
	if s != nil {
		out.SettlementID = s.ID
	}
	return out
}

// LaterAdjustment：同一標的、依重放順序排在某筆成交之後的 ADJUSTMENT（7.4 B 的回應提示）。
type LaterAdjustment struct {
	EventID    uint64    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
}

// laterAdjustmentsTx：依重放順序（發生時間、ID）排在 (at, id) 之後的 ADJUSTMENT。回應當下重新計算（v0.36）。
func (r *positionRepo) laterAdjustmentsTx(ctx context.Context, tx *sqlx.Tx, portfolioID uint64, symbol string, at time.Time, id uint64) ([]LaterAdjustment, error) {
	var rows []struct {
		ID         uint64    `db:"id"`
		OccurredAt time.Time `db:"occurred_at"`
	}
	if err := tx.SelectContext(ctx, &rows, tx.Rebind(`SELECT id, occurred_at FROM position_transactions
			WHERE portfolio_id=? AND symbol=? AND event_type=?`), portfolioID, symbol, PositionEventAdjustment); err != nil {
		return nil, err
	}
	at = ledgerTime(at)
	out := []LaterAdjustment{}
	for _, row := range rows {
		t := ledgerTime(row.OccurredAt)
		if t.After(at) || (t.Equal(at) && row.ID > id) {
			out = append(out, LaterAdjustment{EventID: row.ID, OccurredAt: t})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].OccurredAt.Equal(out[j].OccurredAt) {
			return out[i].OccurredAt.Before(out[j].OccurredAt)
		}
		return out[i].EventID < out[j].EventID
	})
	return out, nil
}

// ValuationDividend：切點 T 的一筆有效股利權利（上界內、上界內未撤銷、除息日不晚於 T 的台北日期）。
type ValuationDividend struct {
	DividendID      uint64
	Symbol          string
	ExDate          string // YYYY-MM-DD
	ExpectedPayDate string // YYYY-MM-DD
	ExpectedAmount  decimal.Decimal
	// CashEventID：上界內的入帳事件（0＝上界內還沒入帳）；ReceivedAmount、CashEffectiveAt 是它的實收淨額與生效時間。
	CashEventID     uint64
	ReceivedAmount  decimal.Decimal
	CashEffectiveAt *time.Time
	// Received：入帳事件的生效時間不晚於 T（現金裡已經有它）。
	Received bool
	// ReceivedIncome：Received 時，DIVIDEND ＋ 上界內、生效時間不晚於 T 的股利調整。
	ReceivedIncome decimal.Decimal
}

// valuationDividendsTx：切點 T 的有效股利權利與入帳狀態（只看上界內的列）。
func (r *positionRepo) valuationDividendsTx(ctx context.Context, tx *sqlx.Tx, out *LedgerValuation) error {
	out.Dividends = []ValuationDividend{}
	var ents []Dividend
	if err := tx.SelectContext(ctx, &ents, tx.Rebind(`SELECT `+dividendColumns+` FROM portfolio_dividends
			WHERE portfolio_id=? AND currency=? AND entry_type=? AND id<=?`),
		out.PortfolioID, out.Currency, DividendEntryEntitlement, out.Bounds.DividendID); err != nil {
		return err
	}
	if len(ents) == 0 {
		return nil
	}
	var cancelled []uint64
	if err := tx.SelectContext(ctx, &cancelled, tx.Rebind(`SELECT cancels_dividend_id FROM portfolio_dividends
			WHERE portfolio_id=? AND entry_type=? AND id<=?`), out.PortfolioID, DividendEntryCancel, out.Bounds.DividendID); err != nil {
		return err
	}
	isCancelled := map[uint64]bool{}
	for _, id := range cancelled {
		isCancelled[id] = true
	}
	var events []CashEvent
	if err := tx.SelectContext(ctx, &events, tx.Rebind(`SELECT `+cashEventColumns+` FROM portfolio_cash_events
			WHERE portfolio_id=? AND currency=? AND id<=? AND (event_type=? OR ref_event_id IS NOT NULL)`),
		out.PortfolioID, out.Currency, out.Bounds.CashEventID, CashEventDividend); err != nil {
		return err
	}
	receipt := map[uint64]*CashEvent{}
	byCashID := map[uint64]uint64{}
	for i := range events {
		events[i].EffectiveAt = ledgerTime(events[i].EffectiveAt)
		if events[i].EventType == CashEventDividend && events[i].DividendID.Valid {
			receipt[uint64(events[i].DividendID.Int64)] = &events[i]
			byCashID[events[i].ID] = uint64(events[i].DividendID.Int64)
		}
	}
	adjusted := map[uint64]decimal.Decimal{}
	for _, e := range events {
		if e.EventType != CashEventCorrection || !e.RefEventID.Valid || e.EffectiveAt.After(out.AsOf) {
			continue
		}
		if did, ok := byCashID[uint64(e.RefEventID.Int64)]; ok {
			adjusted[did] = adjusted[did].Add(e.Amount)
		}
	}
	today := dateText(taipeiDate(out.AsOf))
	for _, d := range ents {
		ex := dateText(d.ExDateValue)
		if isCancelled[d.ID] || ex > today {
			continue
		}
		vd := ValuationDividend{DividendID: d.ID, Symbol: d.Symbol, ExDate: ex, ExpectedPayDate: dateText(d.PayDateValue),
			ExpectedAmount: d.ExpectedAmount, ReceivedIncome: decimal.Zero}
		if e := receipt[d.ID]; e != nil {
			at := e.EffectiveAt
			vd.CashEventID, vd.ReceivedAmount, vd.CashEffectiveAt = e.ID, e.Amount, &at
			if !at.After(out.AsOf) {
				vd.Received = true
				vd.ReceivedIncome = e.Amount.Add(adjusted[d.ID])
			}
		}
		out.Dividends = append(out.Dividends, vd)
	}
	sort.Slice(out.Dividends, func(i, j int) bool {
		a, b := out.Dividends[i], out.Dividends[j]
		if a.ExDate != b.ExDate {
			return a.ExDate < b.ExDate
		}
		return a.DividendID < b.DividendID
	})
	return nil
}
