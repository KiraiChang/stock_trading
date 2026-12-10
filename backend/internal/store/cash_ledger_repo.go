package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// T-098 現金與資金異動帳本（store 層）。規格見 docs/plans/t098-portfolio-cash-ledger.md。
//
// 鎖順序（避免死結；T-098 7.2 v0.18 起所有帳務寫入先鎖 portfolios，見 ledger_requests.go）：
//   - 成交：portfolios → positions → 讀 portfolio_cash_accounts（⛔ 不鎖）→ 寫 position_trade_settlements
//   - 補建待交割：portfolios → 寫 position_trade_settlements
//   - 開帳：portfolios → 寫 portfolio_cash_accounts
//   - 撤銷：portfolios → position_trade_settlements → positions
//   - 交割：portfolios → position_trade_settlements → portfolio_cash_accounts
//   - 入出金／更正：portfolios → portfolio_cash_accounts
// portfolios 那一列是所有帳務寫入的同步點：現金帳、待交割那一列還沒建立時也鎖得到，「查無此列並登記拒絕」
// 與「建立這一列」一定一前一後；成交也⛔ 不會在開帳並行時漏建待交割。
// SQLite 沒有 FOR UPDATE；正式程式的 SQLite pool 只有一條連線（寫入本來就排隊），另靠版本守衛的
// UPDATE（RowsAffected==0 → 衝突）與唯一鍵維持正確。
//
// 未來時間的現金事件（T-098 v0.8）：接受寫入，生效時間到了才算進餘額。帳戶列存的是所有事件加總的
// projected_balance；「現在的餘額」在讀取時算（projected_balance − 生效時間晚於現在的事件），⛔ 不靠排程改資料。
// 非負檢查在寫入時涵蓋整條時間軸（含未來各點），所以時間跨過去時⛔ 不必再檢查。

const (
	CashEventOpening    = "OPENING"
	CashEventDeposit    = "DEPOSIT"
	CashEventWithdrawal = "WITHDRAWAL"
	CashEventCorrection = "CORRECTION"
	CashEventSettlement = "SETTLEMENT"
	// CashEventDividend：現金股利入帳（實收淨額，> 0），dividend_id 指向股利權利（T-098 7.4）。
	CashEventDividend = "DIVIDEND"

	SettlementPay     = "PAY"
	SettlementReceive = "RECEIVE"

	SettlementPending   = "PENDING"
	SettlementSettled   = "SETTLED"
	SettlementCancelled = "CANCELLED"

	// CashCurrencyTWD 是首版唯一開放的幣別；資料鍵保留幣別供 T-097。
	CashCurrencyTWD = "TWD"
)

var (
	ErrCashAccountNotFound       = errors.New("cash account not initialized")
	ErrCashAccountExists         = errors.New("cash account already initialized")
	ErrCashInvalidEvent          = errors.New("invalid cash event")
	ErrCashVersionConflict       = errors.New("cash account version conflict")
	ErrCashInsufficient          = errors.New("cash balance would become negative")
	ErrCashOrderAmbiguous        = errors.New("cash event order is ambiguous")
	ErrLedgerIdempotencyConflict = errors.New("idempotency key reused with different content")
	ErrSettlementRequired        = errors.New("trade settlement details are required")
	ErrSettlementNotFound        = errors.New("trade settlement not found")
	ErrSettlementExists          = errors.New("trade settlement already exists")
	ErrSettlementNotPending      = errors.New("trade settlement is not pending")
	ErrSettlementVersionConflict = errors.New("trade settlement version conflict")
)

// CashInsufficientError：重放後某一點的餘額小於零。EarliestAt 是最早不足的現金生效時間，
// Shortfall 是那一點的差額（正數）。
type CashInsufficientError struct {
	Currency   string
	EarliestAt time.Time
	Shortfall  decimal.Decimal
}

func (e *CashInsufficientError) Error() string {
	return fmt.Sprintf("%v: %s short by %s at %s", ErrCashInsufficient, e.Currency, e.Shortfall.String(),
		e.EarliestAt.UTC().Format(time.RFC3339))
}

func (e *CashInsufficientError) Is(target error) bool { return target == ErrCashInsufficient }

// CashOrderAmbiguousError：同一 (生效時間, 次序) 的事件只能靠 ID 排序，而排序會改變非負判定；
// 要補足次序證據（effective_seq）後重送。
type CashOrderAmbiguousError struct {
	Currency     string
	EffectiveAt  time.Time
	EffectiveSeq int
}

func (e *CashOrderAmbiguousError) Error() string {
	return fmt.Sprintf("%v: %s events at %s seq %d need an explicit order", ErrCashOrderAmbiguous, e.Currency,
		e.EffectiveAt.UTC().Format(time.RFC3339), e.EffectiveSeq)
}

func (e *CashOrderAmbiguousError) Is(target error) bool { return target == ErrCashOrderAmbiguous }

type CashAccount struct {
	ID          uint64 `db:"id"                   json:"id"`
	PortfolioID uint64 `db:"portfolio_id"         json:"portfolio_id"`
	Currency    string `db:"currency"             json:"currency"`
	// ProjectedBalance：所有已記錄事件（含未來生效）全部生效後的餘額，寫入時維護。
	ProjectedBalance decimal.Decimal `db:"projected_balance" json:"projected_balance"`
	// Balance：AsOf 當下的餘額（只算生效時間不晚於 AsOf 的事件），讀取時算、⛔ 不存 DB。
	Balance decimal.Decimal `db:"-" json:"balance"`
	AsOf    time.Time       `db:"-" json:"as_of"`
	// ScheduledCount：生效時間晚於 AsOf 的事件筆數（預定）。
	ScheduledCount     int       `db:"-"                    json:"scheduled_count"`
	Version            int64     `db:"version"              json:"version"`
	LastEventID        NullInt64 `db:"last_event_id"        json:"last_event_id"`
	OpeningEffectiveAt time.Time `db:"opening_effective_at" json:"opening_effective_at"`
	CreatedByUserID    NullInt64 `db:"created_by_user_id"   json:"created_by_user_id"`
	CreatedAt          time.Time `db:"created_at"           json:"created_at"`
	UpdatedAt          time.Time `db:"updated_at"           json:"updated_at"`
}

type CashEvent struct {
	ID             uint64          `db:"id"              json:"id"`
	AccountID      uint64          `db:"account_id"      json:"account_id"`
	PortfolioID    uint64          `db:"portfolio_id"    json:"portfolio_id"`
	Currency       string          `db:"currency"        json:"currency"`
	EventType      string          `db:"event_type"      json:"event_type"`
	Amount         decimal.Decimal `db:"amount"          json:"amount"`
	EffectiveAt    time.Time       `db:"effective_at"    json:"effective_at"`
	EffectiveSeq   int             `db:"effective_seq"   json:"effective_seq"`
	RecordedAt     time.Time       `db:"recorded_at"     json:"recorded_at"`
	ActorUserID    NullInt64       `db:"actor_user_id"   json:"actor_user_id"`
	IdempotencyKey string          `db:"idempotency_key" json:"idempotency_key"`
	RequestHash    string          `db:"request_hash"    json:"-"`
	Reason         string          `db:"reason"          json:"reason"`
	Evidence       string          `db:"evidence"        json:"evidence"`
	SettlementID   NullInt64       `db:"settlement_id"   json:"settlement_id"`
	RefEventID     NullInt64       `db:"ref_event_id"    json:"ref_event_id"`
	DividendID     NullInt64       `db:"dividend_id"     json:"dividend_id"`
	// Scheduled：生效時間晚於讀取當下（預定，尚未算進餘額）。讀取時算、⛔ 不存 DB。
	Scheduled bool `db:"-" json:"scheduled"`
}

type TradeSettlement struct {
	ID                 uint64          `db:"id"                   json:"id"`
	PortfolioID        uint64          `db:"portfolio_id"         json:"portfolio_id"`
	TradeEventID       uint64          `db:"trade_event_id"       json:"trade_event_id"`
	Currency           string          `db:"currency"             json:"currency"`
	Direction          string          `db:"direction"            json:"direction"`
	Amount             decimal.Decimal `db:"amount"               json:"amount"`
	ExpectedSettleDate time.Time       `db:"expected_settle_date" json:"expected_settle_date"`
	Status             string          `db:"status"               json:"status"`
	CashEventID        NullInt64       `db:"cash_event_id"        json:"cash_event_id"`
	CancelEventID      NullInt64       `db:"cancel_event_id"      json:"cancel_event_id"`
	CancelRequestHash  sql.NullString  `db:"cancel_request_hash"  json:"-"`
	CancelledByUserID  NullInt64       `db:"cancelled_by_user_id" json:"cancelled_by_user_id"`
	IdempotencyKey     string          `db:"idempotency_key"      json:"idempotency_key"`
	RequestHash        string          `db:"request_hash"         json:"-"`
	CreatedByUserID    NullInt64       `db:"created_by_user_id"   json:"created_by_user_id"`
	Version            int64           `db:"version"              json:"version"`
	CreatedAt          time.Time       `db:"created_at"           json:"created_at"`
	UpdatedAt          time.Time       `db:"updated_at"           json:"updated_at"`
	// CashEffectiveAt／CashEffective：已確認交割的現金生效時間，以及讀取當下是否已生效。
	// 確認時填未來時間的交割是 SETTLED、但現金要到那時才進帳（畫面顯示「已確認、待生效」；
	// 估值時跟 PENDING 一樣算應收／應付）。讀取時算、⛔ 不存 DB。
	CashEffectiveAt *time.Time `db:"-" json:"cash_effective_at"`
	CashEffective   bool       `db:"-" json:"cash_effective"`
	// Trade：原成交的內容（標的、方向、股數、單價、費稅、成交時間）。讀取時補、⛔ 不存 DB（T-098 7.2）。
	Trade *SettlementTrade `db:"-" json:"trade,omitempty"`
}

const cashAccountColumns = `id,portfolio_id,currency,projected_balance,version,last_event_id,opening_effective_at,
	created_by_user_id,created_at,updated_at`

const cashEventColumns = `id,account_id,portfolio_id,currency,event_type,amount,effective_at,effective_seq,
	recorded_at,actor_user_id,idempotency_key,request_hash,reason,evidence,settlement_id,ref_event_id,dividend_id`

const settlementColumns = `id,portfolio_id,trade_event_id,currency,direction,amount,expected_settle_date,status,
	cash_event_id,cancel_event_id,cancel_request_hash,cancelled_by_user_id,idempotency_key,request_hash,
	created_by_user_id,version,created_at,updated_at`

// TradeSettlementRequest：為既有成交補建待交割的輸入（缺口與期初待交割）。預計交割日由使用者依券商資料輸入。
type TradeSettlementRequest struct {
	Currency           string
	ExpectedSettleDate time.Time
	IdempotencyKey     string
	ActorUserID        uint64
	OperationCreatedAt time.Time
}

// TradeRequest：登錄持股事件（BUY／SELL／ADJUSTMENT 等）的帳務欄位。冪等鍵一律必填（v0.18）。
// ExpectedSettleDate：現金帳已開、且成交時間不早於期初切點時必填；其他情況忽略。
type TradeRequest struct {
	IdempotencyKey     string
	OperationCreatedAt time.Time
	ActorUserID        uint64
	Currency           string
	ExpectedSettleDate *time.Time
}

type TradeResult struct {
	Event      *PositionTransaction `json:"event"`
	Position   *Position            `json:"position"`
	Settlement *TradeSettlement     `json:"settlement"`
	// Replayed：同一冪等鍵、同內容的重送，回傳的是既有結果，這次⛔ 沒有寫入。
	Replayed bool `json:"replayed"`
	// LaterAdjustments：同一標的、依重放順序排在這筆之後的 ADJUSTMENT（T-098 7.4 B）。回應當下重新計算、只提醒，
	// 重放到它時股數會回到它的目標值。沒有時是空陣列。
	LaterAdjustments []LaterAdjustment `json:"later_adjustments"`
}

type CreateSettlementResult struct {
	Settlement *TradeSettlement `json:"settlement"`
	Replayed   bool             `json:"replayed"`
}

type CancelTradeRequest struct {
	PortfolioID  uint64
	TradeEventID uint64
	Reason       string
	// ExpectedSettlementVersion：待交割列的預期版本。缺待交割列的錯登成交（重升版盤點）忽略此值。
	ExpectedSettlementVersion int64
	ActorUserID               uint64
	IdempotencyKey            string
	OperationCreatedAt        time.Time
}

type CancelTradeResult struct {
	Position    *Position        `json:"position"`
	Settlement  *TradeSettlement `json:"settlement"`
	CancelEvent uint64           `json:"cancel_event_id"`
	Replayed    bool             `json:"replayed"`
	// LaterAdjustments：同 TradeResult（以被撤銷的原成交為基準）。
	LaterAdjustments []LaterAdjustment `json:"later_adjustments"`
}

type OpenCashAccountRequest struct {
	PortfolioID    uint64
	Currency       string
	Amount         decimal.Decimal
	EffectiveAt    time.Time
	ActorUserID    uint64
	IdempotencyKey string
	Reason         string
	Evidence       string
	// OperationCreatedAt：前端建立這筆操作的時間（見 LedgerMeta）。
	OperationCreatedAt time.Time
}

type CashEventRequest struct {
	PortfolioID uint64
	Currency    string
	// EventType：DEPOSIT／WITHDRAWAL 收正數、依類型定號；CORRECTION 收帶正負的非零差額。
	EventType       string
	Amount          decimal.Decimal
	EffectiveAt     time.Time
	EffectiveSeq    int
	ExpectedVersion *int64
	ActorUserID     uint64
	IdempotencyKey  string
	Reason          string
	Evidence        string
	RefEventID      uint64
	// OperationCreatedAt：前端建立這筆操作的時間（見 LedgerMeta）。
	OperationCreatedAt time.Time
}

type ConfirmSettlementRequest struct {
	PortfolioID     uint64
	SettlementID    uint64
	ExpectedVersion int64
	EffectiveAt     time.Time
	EffectiveSeq    int
	ActorUserID     uint64
	IdempotencyKey  string
	Reason          string
	Evidence        string
	// OperationCreatedAt：前端建立這筆操作的時間（見 LedgerMeta）。
	OperationCreatedAt time.Time
}

type CashLedgerResult struct {
	Account    *CashAccount     `json:"account"`
	Event      *CashEvent       `json:"event"`
	Settlement *TradeSettlement `json:"settlement,omitempty"`
	Replayed   bool             `json:"replayed"`
	// SettlementGaps：開帳時（鎖內）切點之後、缺待交割列的有效 BUY／SELL 成交 ID（第三節第 6 點的缺口），
	// 要逐筆補建待交割或撤銷。只有 OpenCashAccount 回傳。
	SettlementGaps []uint64 `json:"settlement_gaps,omitempty"`
}

// CashLedgerRepo 是現金帳、待交割與撤銷的 store 介面。跟 PositionRepo 同一個實作，
// 成交與待交割才能在同一個 transaction 寫入。
type CashLedgerRepo interface {
	ApplyTrade(ctx context.Context, portfolioID uint64, event *PositionTransaction, expectedVersion int64, req TradeRequest) (*TradeResult, error)
	CancelTrade(ctx context.Context, req CancelTradeRequest) (*CancelTradeResult, error)
	CreateSettlementForTrade(ctx context.Context, portfolioID, tradeEventID uint64, req TradeSettlementRequest) (*CreateSettlementResult, error)
	GetSettlement(ctx context.Context, portfolioID, id uint64) (*TradeSettlement, error)
	ListSettlements(ctx context.Context, portfolioID uint64, status string) ([]TradeSettlement, error)
	ListSettlementGaps(ctx context.Context, portfolioID uint64) ([]SettlementTrade, error)
	ListOpeningCandidates(ctx context.Context, portfolioID uint64, symbol string, from *time.Time) (*OpeningCandidates, error)
	PreviewTrade(ctx context.Context, portfolioID uint64, req TradePreviewRequest) (*TradePreview, error)
	ConfirmSettlement(ctx context.Context, req ConfirmSettlementRequest) (*CashLedgerResult, error)
	GetCashAccount(ctx context.Context, portfolioID uint64, currency string) (*CashAccount, error)
	ListCashEvents(ctx context.Context, portfolioID uint64, currency string, limit int) ([]CashEvent, error)
	OpenCashAccount(ctx context.Context, req OpenCashAccountRequest) (*CashLedgerResult, error)
	RecordCashEvent(ctx context.Context, req CashEventRequest) (*CashLedgerResult, error)
	// GetLedgerValuation：T-098 7.3 估值的帳務事實（同一個唯讀快照，見 cash_ledger_valuation.go）。
	GetLedgerValuation(ctx context.Context, req LedgerValuationRequest) (*LedgerValuation, error)
	// T-098 7.4 人工現金股利（cash_ledger_dividend.go）。
	CreateDividend(ctx context.Context, req CreateDividendRequest) (*DividendResult, error)
	ReceiveDividend(ctx context.Context, req ReceiveDividendRequest) (*DividendResult, error)
	CancelDividend(ctx context.Context, req CancelDividendRequest) (*DividendResult, error)
	ListDividends(ctx context.Context, portfolioID uint64, status string) ([]Dividend, error)
}

func NewCashLedgerRepo(db *sqlx.DB) CashLedgerRepo {
	return &positionRepo{db: db, driver: db.DriverName()}
}

func normalizeCurrency(c string) (string, error) {
	c = strings.ToUpper(strings.TrimSpace(c))
	if c == "" {
		c = CashCurrencyTWD
	}
	if c != CashCurrencyTWD {
		return "", fmt.Errorf("%w: currency %q is not supported yet", ErrCashInvalidEvent, c)
	}
	return c, nil
}

func nullUserID(id uint64) any {
	if id == 0 {
		return nil
	}
	return int64(id)
}

// settlementFor 算成交的應收／應付：成交額 = 股數 × 單價，四捨五入到 4 位（只取整這一次）；
// 買入應付 = 成交額 + 手續費（買入稅已拒絕）；賣出應收 = 成交額 − 手續費 − 稅。
func settlementFor(event *PositionTransaction) (string, decimal.Decimal, error) {
	if !event.Shares.Valid || !event.Price.Valid {
		return "", decimal.Zero, fmt.Errorf("%w: trade requires shares and price", ErrPositionInvalidEvent)
	}
	gross := event.Shares.Decimal.Mul(event.Price.Decimal).Round(LedgerScale)
	var direction string
	var amount decimal.Decimal
	switch event.EventType {
	case PositionEventBuy:
		direction, amount = SettlementPay, gross.Add(event.Fee).Add(event.Tax)
	case PositionEventSell:
		direction, amount = SettlementReceive, gross.Sub(event.Fee).Sub(event.Tax)
	default:
		return "", decimal.Zero, fmt.Errorf("%w: only BUY/SELL create settlements", ErrPositionInvalidEvent)
	}
	if !amount.IsPositive() {
		return "", decimal.Zero, fmt.Errorf("%w: settlement amount must be positive", ErrPositionInvalidEvent)
	}
	if err := checkLedgerDecimal("settlement amount", amount); err != nil {
		return "", decimal.Zero, fmt.Errorf("%w: %v", ErrPositionInvalidEvent, err)
	}
	return direction, amount, nil
}

func tradeRequestHash(event *PositionTransaction, currency string, settleDate time.Time) string {
	return ledgerRequestHash("TRADE", event.PortfolioID, event.Symbol, event.EventType, event.OccurredAt,
		event.Shares, event.Price, event.Fee, event.Tax, event.Note, currency, ledgerDate(settleDate).Format("2006-01-02"))
}

func (r *positionRepo) insertSettlement(ctx context.Context, tx *sqlx.Tx, trade *PositionTransaction, req TradeSettlementRequest, hash, status string) (*TradeSettlement, error) {
	direction, amount, err := settlementFor(trade)
	if err != nil {
		return nil, err
	}
	id, err := insertReturningID(ctx, tx, r.driver, `INSERT INTO position_trade_settlements
			(portfolio_id,trade_event_id,currency,direction,amount,expected_settle_date,status,
			 idempotency_key,request_hash,created_by_user_id,version)
			VALUES (?,?,?,?,?,?,?,?,?,?,1)`,
		trade.PortfolioID, trade.ID, req.Currency, direction, amount, req.ExpectedSettleDate, status,
		req.IdempotencyKey, hash, nullUserID(req.ActorUserID))
	if err != nil {
		return nil, err
	}
	return r.getSettlementTx(ctx, tx, trade.PortfolioID, id, false)
}

func (r *positionRepo) getSettlementByKey(ctx context.Context, tx *sqlx.Tx, portfolioID uint64, key string) (*TradeSettlement, error) {
	var row TradeSettlement
	err := tx.GetContext(ctx, &row, tx.Rebind(`SELECT `+settlementColumns+`
			FROM position_trade_settlements WHERE portfolio_id=? AND idempotency_key=?`), portfolioID, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *positionRepo) getSettlementTx(ctx context.Context, tx *sqlx.Tx, portfolioID, id uint64, lock bool) (*TradeSettlement, error) {
	q := `SELECT ` + settlementColumns + ` FROM position_trade_settlements WHERE portfolio_id=? AND id=?`
	if lock {
		q += lockClauseFor(r.driver)
	}
	var row TradeSettlement
	err := tx.GetContext(ctx, &row, tx.Rebind(q), portfolioID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *positionRepo) getSettlementByTradeTx(ctx context.Context, tx *sqlx.Tx, portfolioID, tradeEventID uint64, lock bool) (*TradeSettlement, error) {
	q := `SELECT ` + settlementColumns + ` FROM position_trade_settlements WHERE portfolio_id=? AND trade_event_id=?`
	if lock {
		q += lockClauseFor(r.driver)
	}
	var row TradeSettlement
	err := tx.GetContext(ctx, &row, tx.Rebind(q), portfolioID, tradeEventID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *positionRepo) getTradeEventTx(ctx context.Context, tx *sqlx.Tx, portfolioID, id uint64) (*PositionTransaction, error) {
	var row PositionTransaction
	err := tx.GetContext(ctx, &row, tx.Rebind(`SELECT `+positionTransactionColumns+`
			FROM position_transactions WHERE portfolio_id=? AND id=?`), portfolioID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: trade event %d not found in portfolio", ErrSettlementNotFound, id)
	}
	if err != nil {
		return nil, err
	}
	if row.EventType != PositionEventBuy && row.EventType != PositionEventSell {
		return nil, fmt.Errorf("%w: event %d is %s, not BUY/SELL", ErrPositionInvalidEvent, id, row.EventType)
	}
	row.OccurredAt = ledgerTime(row.OccurredAt)
	return &row, nil
}

func (r *positionRepo) tradeCancelledTx(ctx context.Context, tx *sqlx.Tx, tradeEventID uint64) (bool, error) {
	var n int
	err := tx.GetContext(ctx, &n, tx.Rebind(`SELECT COUNT(*) FROM position_transactions WHERE cancels_event_id=?`), tradeEventID)
	return n > 0, err
}

func (r *positionRepo) GetSettlement(ctx context.Context, portfolioID, id uint64) (*TradeSettlement, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	var row TradeSettlement
	err := r.db.GetContext(ctx, &row, r.db.Rebind(`SELECT `+settlementColumns+`
			FROM position_trade_settlements WHERE portfolio_id=? AND id=?`), portfolioID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSettlementNotFound
	}
	if err != nil {
		return nil, err
	}
	rows := []TradeSettlement{row}
	if err := r.decorateSettlements(ctx, r.db, rows, r.clock()); err != nil {
		return nil, err
	}
	return &rows[0], nil
}

// ListSettlements 列出待交割；status 空字串表示全部。
func (r *positionRepo) ListSettlements(ctx context.Context, portfolioID uint64, status string) ([]TradeSettlement, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	q := `SELECT ` + settlementColumns + ` FROM position_trade_settlements WHERE portfolio_id=?`
	args := []any{portfolioID}
	if status != "" {
		q += ` AND status=?`
		args = append(args, status)
	}
	q += ` ORDER BY expected_settle_date,id`
	var rows []TradeSettlement
	if err := r.db.SelectContext(ctx, &rows, r.db.Rebind(q), args...); err != nil {
		return nil, err
	}
	if err := r.decorateSettlements(ctx, r.db, rows, r.clock()); err != nil {
		return nil, err
	}
	return rows, nil
}

// decorateSettlements 補上已確認交割的現金生效時間、now 當下是否已生效，以及原成交的內容。
func (r *positionRepo) decorateSettlements(ctx context.Context, q sqlx.QueryerContext, rows []TradeSettlement, now time.Time) error {
	index := map[int64][]int{}
	var ids []int64
	for i := range rows {
		if rows[i].CashEventID.Valid {
			id := rows[i].CashEventID.Int64
			if _, ok := index[id]; !ok {
				ids = append(ids, id)
			}
			index[id] = append(index[id], i)
		}
	}
	const chunk = 500
	for len(ids) > 0 {
		n := min(chunk, len(ids))
		query, args, err := sqlx.In(`SELECT id, effective_at FROM portfolio_cash_events WHERE id IN (?)`, ids[:n])
		if err != nil {
			return err
		}
		var evs []struct {
			ID          int64     `db:"id"`
			EffectiveAt time.Time `db:"effective_at"`
		}
		if err := sqlx.SelectContext(ctx, q, &evs, sqlx.Rebind(sqlx.BindType(r.driver), query), args...); err != nil {
			return err
		}
		for _, ev := range evs {
			at := ledgerTime(ev.EffectiveAt)
			for _, i := range index[ev.ID] {
				rows[i].CashEffectiveAt = &at
				rows[i].CashEffective = !at.After(now)
			}
		}
		ids = ids[n:]
	}
	return r.decorateSettlementTrades(ctx, q, rows)
}

func (r *positionRepo) getCashAccountTx(ctx context.Context, tx *sqlx.Tx, portfolioID uint64, currency string, lock bool) (*CashAccount, error) {
	q := `SELECT ` + cashAccountColumns + ` FROM portfolio_cash_accounts WHERE portfolio_id=? AND currency=?`
	if lock {
		q += lockClauseFor(r.driver)
	}
	var row CashAccount
	err := tx.GetContext(ctx, &row, tx.Rebind(q), portfolioID, currency)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	row.OpeningEffectiveAt = ledgerTime(row.OpeningEffectiveAt)
	return &row, nil
}

func (r *positionRepo) GetCashAccount(ctx context.Context, portfolioID uint64, currency string) (*CashAccount, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	currency, err := normalizeCurrency(currency)
	if err != nil {
		return nil, err
	}
	now := r.clock()
	var account *CashAccount
	if r.driver == "sqlite" {
		// SQLite（只用在單元測試）未來事件要在 Go 過濾、得分兩個語句讀，包在同一個交易裡（單一連線）。
		tx, err := r.db.BeginTxx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if account, err = r.cashAccountAsOf(ctx, tx, portfolioID, currency, now); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	} else if account, err = r.cashAccountAsOf(ctx, r.db, portfolioID, currency, now); err != nil {
		return nil, err
	}
	return account, nil
}

// cashAccountAsOf 讀帳戶與 now 當下的餘額，projected_balance 與要扣掉的未來事件一定來自同一個快照。
// PostgreSQL／MySQL 用一個語句（子查詢加總未來事件）：一個語句只有一個快照。
// ⛔ 不拆成兩個語句：READ COMMITTED（以及 MySQL autocommit）每個語句各取快照，
// 中間提交的未來入金會被扣掉、卻還沒加進投影（7.1 複審 P2：100 − 300 = −200）。
// 未來事件的範圍查詢走索引 (account_id, effective_at, ...)，成本跟歷史長短無關。
// SQLite 的時間是字串、⛔ 不靠字面比較，分兩個語句在 Go 過濾；呼叫端必須傳同一個交易。
// 找不到帳戶回 ErrCashAccountNotFound。
func (r *positionRepo) cashAccountAsOf(ctx context.Context, q sqlx.QueryerContext, portfolioID uint64, currency string, now time.Time) (*CashAccount, error) {
	bind := func(query string) string { return sqlx.Rebind(sqlx.BindType(r.driver), query) }
	if r.driver == "sqlite" {
		var account CashAccount
		err := sqlx.GetContext(ctx, q, &account, bind(`SELECT `+cashAccountColumns+`
				FROM portfolio_cash_accounts WHERE portfolio_id=? AND currency=?`), portfolioID, currency)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrCashAccountNotFound
		}
		if err != nil {
			return nil, err
		}
		if err := r.applyAsOf(ctx, q, &account, now); err != nil {
			return nil, err
		}
		return &account, nil
	}
	var row struct {
		CashAccount
		FutureSum   decimal.Decimal `db:"future_sum"`
		FutureCount int             `db:"future_count"`
	}
	err := sqlx.GetContext(ctx, q, &row, bind(`SELECT `+cashAccountColumns+`,
			(SELECT COALESCE(SUM(e.amount), 0) FROM portfolio_cash_events e
				WHERE e.account_id = a.id AND e.effective_at > ?) AS future_sum,
			(SELECT COUNT(*) FROM portfolio_cash_events e
				WHERE e.account_id = a.id AND e.effective_at > ?) AS future_count
			FROM portfolio_cash_accounts a WHERE a.portfolio_id=? AND a.currency=?`),
		now, now, portfolioID, currency)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCashAccountNotFound
	}
	if err != nil {
		return nil, err
	}
	if r.afterAccountRead != nil {
		r.afterAccountRead()
	}
	account := row.CashAccount
	account.OpeningEffectiveAt = ledgerTime(account.OpeningEffectiveAt)
	account.Balance = account.ProjectedBalance.Sub(row.FutureSum)
	account.AsOf = now
	account.ScheduledCount = row.FutureCount
	return &account, nil
}

// applyAsOf 算 now 當下的餘額：projected_balance 減掉生效時間晚於 now 的事件。
// 帳戶與事件要在同一個快照：呼叫端必須已在同一個交易裡鎖住帳戶列（寫入路徑）；
// 沒有帳戶鎖的讀取改用 cashAccountAsOf。只讀未來那一小段（索引 (account_id, effective_at, ...) 的範圍查詢），成本跟歷史長短無關。
func (r *positionRepo) applyAsOf(ctx context.Context, q sqlx.QueryerContext, a *CashAccount, now time.Time) error {
	a.OpeningEffectiveAt = ledgerTime(a.OpeningEffectiveAt)
	future, err := r.cashEventsFrom(ctx, q, a.ID, now, true)
	if err != nil {
		return err
	}
	pending := decimal.Zero
	for _, e := range future {
		pending = pending.Add(e.Amount)
	}
	a.Balance = a.ProjectedBalance.Sub(pending)
	a.AsOf = now
	a.ScheduledCount = len(future)
	return nil
}

// cashEventsFrom 讀出帳戶裡生效時間不早於 from（strict 時為晚於 from）的事件，依重放順序排好。
// PostgreSQL／MySQL 在 SQL 用索引做範圍查詢；SQLite（只用在單元測試）的時間是字串，
// ⛔ 不靠字面比較，整個帳戶讀出來在 Go 過濾。兩條路都再用 Go 的時間比較過濾一次。
func (r *positionRepo) cashEventsFrom(ctx context.Context, q sqlx.QueryerContext, accountID uint64, from time.Time, strict bool) ([]CashEvent, error) {
	query := `SELECT ` + cashEventColumns + ` FROM portfolio_cash_events WHERE account_id=?`
	args := []any{accountID}
	if r.driver != "sqlite" {
		if strict {
			query += ` AND effective_at > ?`
		} else {
			query += ` AND effective_at >= ?`
		}
		args = append(args, from)
	}
	var rows []CashEvent
	if err := sqlx.SelectContext(ctx, q, &rows, sqlx.Rebind(sqlx.BindType(r.driver), query), args...); err != nil {
		return nil, err
	}
	out := rows[:0]
	for _, e := range rows {
		e.EffectiveAt = ledgerTime(e.EffectiveAt)
		if e.EffectiveAt.After(from) || (!strict && e.EffectiveAt.Equal(from)) {
			out = append(out, e)
		}
	}
	sortCashEvents(out)
	return out, nil
}

// ListCashEvents 依現金生效順序由新到舊列出明細；生效時間晚於現在的標為預定（Scheduled）。
func (r *positionRepo) ListCashEvents(ctx context.Context, portfolioID uint64, currency string, limit int) ([]CashEvent, error) {
	account, err := r.GetCashAccount(ctx, portfolioID, currency)
	if err != nil {
		return nil, err
	}
	now := account.AsOf
	var rows []CashEvent
	if r.driver == "sqlite" {
		if err := r.db.SelectContext(ctx, &rows, r.db.Rebind(`SELECT `+cashEventColumns+`
				FROM portfolio_cash_events WHERE account_id=?`), account.ID); err != nil {
			return nil, err
		}
	} else {
		q := `SELECT ` + cashEventColumns + ` FROM portfolio_cash_events WHERE account_id=?
			ORDER BY effective_at DESC, CASE WHEN event_type='OPENING' THEN 0 ELSE 1 END DESC, effective_seq DESC, id DESC`
		args := []any{account.ID}
		if limit > 0 {
			q += ` LIMIT ?`
			args = append(args, limit)
		}
		if err := r.db.SelectContext(ctx, &rows, r.db.Rebind(q), args...); err != nil {
			return nil, err
		}
	}
	for i := range rows {
		rows[i].EffectiveAt = ledgerTime(rows[i].EffectiveAt)
	}
	sortCashEvents(rows)
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	for i := range rows {
		rows[i].Scheduled = rows[i].EffectiveAt.After(now)
	}
	return rows, nil
}

func (r *positionRepo) getCashEventByKeyTx(ctx context.Context, tx *sqlx.Tx, accountID uint64, key string) (*CashEvent, error) {
	var row CashEvent
	err := tx.GetContext(ctx, &row, tx.Rebind(`SELECT `+cashEventColumns+`
			FROM portfolio_cash_events WHERE account_id=? AND idempotency_key=?`), accountID, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *positionRepo) getCashEventTx(ctx context.Context, tx *sqlx.Tx, id uint64) (*CashEvent, error) {
	var row CashEvent
	if err := tx.GetContext(ctx, &row, tx.Rebind(`SELECT `+cashEventColumns+` FROM portfolio_cash_events WHERE id=?`), id); err != nil {
		return nil, err
	}
	return &row, nil
}

func cashEventRank(eventType string) int {
	if eventType == CashEventOpening {
		return 0
	}
	return 1
}

// sortCashEvents：實際生效時間 → 期初排最前 → 同時事件次序 → 事件 ID。
func sortCashEvents(events []CashEvent) {
	sort.SliceStable(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if !a.EffectiveAt.Equal(b.EffectiveAt) {
			return a.EffectiveAt.Before(b.EffectiveAt)
		}
		if ra, rb := cashEventRank(a.EventType), cashEventRank(b.EventType); ra != rb {
			return ra < rb
		}
		if a.EffectiveSeq != b.EffectiveSeq {
			return a.EffectiveSeq < b.EffectiveSeq
		}
		return a.ID < b.ID
	})
}

// checkCashReplay 從 start（第一筆事件之前的餘額）起逐筆重放，驗證每一點的餘額都不小於零並回傳最終餘額。
//  1. 依 sortCashEvents 的順序逐筆累加；任一點小於零 → CashInsufficientError（最早不足的點與差額）。
//  2. 同一 (生效時間, 期初, 次序) 的一組只靠 ID 決定先後；改用保守順序（組內先扣款後入帳）再驗一次，
//     若保守順序會不足 → CashOrderAmbiguousError，要求補次序證據。
//
// 呼叫端只傳插入點之後的那一段（含插入點的整組同時事件）：插入點之前的各點⛔ 不受新事件影響，
// 先前的寫入已驗證過。
func checkCashReplay(currency string, start decimal.Decimal, events []CashEvent) (decimal.Decimal, error) {
	sortCashEvents(events)
	if start.IsNegative() {
		at := time.Time{}
		if len(events) > 0 {
			at = events[0].EffectiveAt
		}
		return decimal.Zero, &CashInsufficientError{Currency: currency, EarliestAt: at, Shortfall: start.Neg()}
	}
	balance := start
	for _, e := range events {
		balance = balance.Add(e.Amount)
		if balance.IsNegative() {
			return decimal.Zero, &CashInsufficientError{Currency: currency, EarliestAt: e.EffectiveAt, Shortfall: balance.Neg()}
		}
	}
	conservative := start
	for i := 0; i < len(events); {
		j := i
		for j < len(events) && events[j].EffectiveAt.Equal(events[i].EffectiveAt) &&
			cashEventRank(events[j].EventType) == cashEventRank(events[i].EventType) &&
			events[j].EffectiveSeq == events[i].EffectiveSeq {
			j++
		}
		debits, credits := decimal.Zero, decimal.Zero
		for _, e := range events[i:j] {
			if e.Amount.IsNegative() {
				debits = debits.Add(e.Amount)
			} else {
				credits = credits.Add(e.Amount)
			}
		}
		if conservative.Add(debits).IsNegative() {
			return decimal.Zero, &CashOrderAmbiguousError{Currency: currency, EffectiveAt: events[i].EffectiveAt, EffectiveSeq: events[i].EffectiveSeq}
		}
		conservative = conservative.Add(debits).Add(credits)
		i = j
	}
	return balance, nil
}

// appendCashEvent 在已鎖定的帳戶寫入一筆事件、驗證非負，並以版本守衛更新 projected_balance。
// 只重放插入點（新事件的生效時間 t）之後的那一段：t 之前的餘額 ＝ 新的 projected_balance − 生效時間不早於 t 的事件合計。
// 一般的入出金與交割生效時間接近現在，之後只有少數未來事件；補登很久以前的事件才要掃從那時到現在的事件。
// 失敗時由呼叫端整筆回滾。
func (r *positionRepo) appendCashEvent(ctx context.Context, tx *sqlx.Tx, account *CashAccount, e *CashEvent) (*CashAccount, *CashEvent, error) {
	now := r.clock()
	id, err := insertReturningID(ctx, tx, r.driver, `INSERT INTO portfolio_cash_events
			(account_id,portfolio_id,currency,event_type,amount,effective_at,effective_seq,recorded_at,
			 actor_user_id,idempotency_key,request_hash,reason,evidence,settlement_id,ref_event_id,dividend_id)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		account.ID, account.PortfolioID, account.Currency, e.EventType, e.Amount, e.EffectiveAt, e.EffectiveSeq,
		now, nullInt64Value(e.ActorUserID), e.IdempotencyKey, e.RequestHash, e.Reason, e.Evidence,
		nullInt64Value(e.SettlementID), nullInt64Value(e.RefEventID), nullInt64Value(e.DividendID))
	if err != nil {
		return nil, nil, err
	}
	suffix, err := r.cashEventsFrom(ctx, tx, account.ID, e.EffectiveAt, false)
	if err != nil {
		return nil, nil, err
	}
	projected := account.ProjectedBalance.Add(e.Amount)
	start := projected
	for _, ev := range suffix {
		start = start.Sub(ev.Amount)
	}
	if _, err := checkCashReplay(account.Currency, start, suffix); err != nil {
		return nil, nil, err
	}
	res, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE portfolio_cash_accounts
			SET projected_balance=?, version=version+1, last_event_id=?, updated_at=CURRENT_TIMESTAMP
			WHERE id=? AND version=?`), projected, id, account.ID, account.Version)
	if err != nil {
		return nil, nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, nil, err
	} else if n == 0 {
		return nil, nil, ErrCashVersionConflict
	}
	updated, err := r.getCashAccountTx(ctx, tx, account.PortfolioID, account.Currency, false)
	if err != nil {
		return nil, nil, err
	}
	if err := r.applyAsOf(ctx, tx, updated, now); err != nil {
		return nil, nil, err
	}
	saved, err := r.getCashEventTx(ctx, tx, id)
	if err != nil {
		return nil, nil, err
	}
	saved.EffectiveAt = ledgerTime(saved.EffectiveAt)
	saved.Scheduled = saved.EffectiveAt.After(now)
	return updated, saved, nil
}

func (r *positionRepo) markScheduled(e *CashEvent, now time.Time) *CashEvent {
	e.EffectiveAt = ledgerTime(e.EffectiveAt)
	e.Scheduled = e.EffectiveAt.After(now)
	return e
}

func validateCashText(reason, evidence string) error {
	if len(reason) > 2000 || len(evidence) > 4000 {
		return fmt.Errorf("%w: reason/evidence too long", ErrCashInvalidEvent)
	}
	return nil
}

// settlementGapsTx 列出 portfolio 在切點（含）之後、缺待交割列且未撤銷的 BUY／SELL 成交 ID。
// 開帳跟成交共用 portfolio 的鎖：先提交的成交一定出現在這裡，後提交的成交一定讀得到帳戶並建待交割，
// ⛔ 不會有兩邊都漏掉的成交。SQLite 的時間是字串，切點的比較在 Go 做。
func (r *positionRepo) settlementGapsTx(ctx context.Context, tx *sqlx.Tx, portfolioID uint64, cutoff time.Time) ([]uint64, error) {
	q := `SELECT t.id, t.occurred_at FROM position_transactions t
			LEFT JOIN position_trade_settlements s ON s.trade_event_id = t.id
			WHERE t.portfolio_id=? AND t.event_type IN ('BUY','SELL') AND s.id IS NULL
			  AND NOT EXISTS (SELECT 1 FROM position_transactions c WHERE c.cancels_event_id = t.id)`
	args := []any{portfolioID}
	if r.driver != "sqlite" {
		q += ` AND t.occurred_at >= ?`
		args = append(args, cutoff)
	}
	var rows []struct {
		ID         uint64    `db:"id"`
		OccurredAt time.Time `db:"occurred_at"`
	}
	if err := tx.SelectContext(ctx, &rows, tx.Rebind(q+` ORDER BY t.id`), args...); err != nil {
		return nil, err
	}
	var ids []uint64
	for _, row := range rows {
		if !ledgerTime(row.OccurredAt).Before(cutoff) {
			ids = append(ids, row.ID)
		}
	}
	return ids, nil
}
