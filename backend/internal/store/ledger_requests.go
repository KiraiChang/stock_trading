package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// T-098 7.2：portfolio 級冪等登記（ledger_requests）與帳務寫入的共用流程。規格見
// docs/plans/t098-portfolio-cash-ledger.md 7.2.1「portfolio 級冪等登記」「判定順序」「鎖順序」。
//
// 每個帳務寫入（成交、ADJUSTMENT、開帳、入出金與更正、交割確認、補建待交割、撤銷）都走 runLedgerWrite：
//
//	① 鎖 portfolio（所有帳務寫入共用的第一把鎖；目標列不存在時也鎖得到）
//	② 用（portfolio, 鍵）查 ledger_requests：同操作同指紋回原成功或原拒絕；換操作或異指紋回衝突
//	④ 檢查操作的建立時間（330 天前過期、比伺服器超前 1 天以上視為時鐘錯誤）
//	⑤ 業務規則與寫入（各操作自己的鎖照 7.1 的相對順序），成功時同一事務登記 SUCCEEDED
//
// ④、⑤ 判定為業務拒絕時：回到 savepoint（撤掉這次已做的寫入）→ 同一事務登記 REJECTED → 提交 → 才回錯誤。
// 回傳的 *LedgerRejectedError 代表「這把鍵確定沒有寫入、拒絕已持久保存」，handler 據此帶 not_written。

const (
	LedgerOpTrade            = "TRADE"
	LedgerOpAdjustment       = "ADJUSTMENT"
	LedgerOpOpenAccount      = "OPEN_CASH_ACCOUNT"
	LedgerOpCashEvent        = "CASH_EVENT"
	LedgerOpConfirmSettle    = "CONFIRM_SETTLEMENT"
	LedgerOpCreateSettlement = "CREATE_SETTLEMENT"
	LedgerOpCancelTrade      = "CANCEL_TRADE"
	// T-098 7.4 人工現金股利。
	LedgerOpCreateDividend  = "CREATE_DIVIDEND"
	LedgerOpReceiveDividend = "RECEIVE_DIVIDEND"
	LedgerOpCancelDividend  = "CANCEL_DIVIDEND"

	ledgerStatusSucceeded = "SUCCEEDED"
	ledgerStatusRejected  = "REJECTED"

	ledgerResultPositionEvent = "position_transaction"
	ledgerResultCashEvent     = "cash_event"
	ledgerResultSettlement    = "settlement"
	// ledgerResultDividend：股利權利列的 ID（登錄與撤銷的結果都回那筆權利現在的狀態）。
	ledgerResultDividend = "dividend"

	// 錯誤契約的穩定 code（handler 原樣回給前端）。
	LedgerCodeInvalid             = "INVALID"
	LedgerCodeSettlementRequired  = "SETTLEMENT_REQUIRED"
	LedgerCodeVersionConflict     = "VERSION_CONFLICT"
	LedgerCodeIdempotencyConflict = "IDEMPOTENCY_CONFLICT"
	LedgerCodeNotPending          = "SETTLEMENT_NOT_PENDING"
	LedgerCodeSettlementExists    = "SETTLEMENT_EXISTS"
	LedgerCodeAccountExists       = "CASH_ACCOUNT_EXISTS"
	LedgerCodeAccountMissing      = "CASH_ACCOUNT_NOT_INITIALIZED"
	LedgerCodeCashInsufficient    = "CASH_INSUFFICIENT"
	LedgerCodeOrderAmbiguous      = "CASH_ORDER_AMBIGUOUS"
	LedgerCodeOperationExpired    = "OPERATION_EXPIRED"
	LedgerCodeBusy                = "LEDGER_BUSY"
	LedgerCodeNotFound            = "NOT_FOUND"
	// T-098 7.4。
	LedgerCodeDividendExists       = "DIVIDEND_EXISTS"
	LedgerCodeDividendNotPending   = "DIVIDEND_NOT_PENDING"
	LedgerCodeCancelCausesOversell = "CANCEL_CAUSES_OVERSELL"

	// LedgerOperationMaxAge：操作的建立時間早於伺服器現在這麼久，就以 OPERATION_EXPIRED 拒絕（v0.17）。
	LedgerOperationMaxAge = 330 * 24 * time.Hour
	// LedgerOperationMaxSkew：操作的建立時間晚於伺服器現在超過這個量，視為客戶端時鐘錯誤（INVALID）。
	LedgerOperationMaxSkew = 24 * time.Hour
)

var (
	// ErrLedgerInvalidInput：只看請求內容就能判定的格式錯誤（缺鍵、缺時間等），⛔ 不進鎖、⛔ 不登記。
	ErrLedgerInvalidInput = errors.New("invalid ledger request")
	// ErrOperationExpired：找不到既有結果、且操作的建立時間早於 330 天。
	ErrOperationExpired = errors.New("ledger operation expired")
	// ErrOperationClockSkew：操作的建立時間比伺服器超前 1 天以上（客戶端時鐘錯誤）；code 是 INVALID。
	ErrOperationClockSkew = fmt.Errorf("%w: operation_created_at is ahead of the server clock", ErrLedgerInvalidInput)
	// ErrLedgerBusy：等鎖或語句逾時（v0.17 的逾時上限）；⛔ 不能推論有沒有寫入。
	ErrLedgerBusy = errors.New("ledger is busy, retry with the same idempotency key")
)

// LedgerRejectedError：業務拒絕，已在 portfolio 鎖內登記到 ledger_requests、提交之後才回。
// 同鍵同內容再送會拿到同一個拒絕（Replayed=true）。Err 是原本的錯誤（重送時是 code 對應的 sentinel）。
type LedgerRejectedError struct {
	Code     string
	Message  string
	Details  map[string]any
	Replayed bool
	Err      error
}

func (e *LedgerRejectedError) Error() string { return e.Message }
func (e *LedgerRejectedError) Unwrap() error { return e.Err }

// SettlementExistsError：這筆成交已有待交割列（別的鍵補建的），帶既有那一列的 ID 讓前端指過去。
type SettlementExistsError struct {
	SettlementID uint64
}

func (e *SettlementExistsError) Error() string {
	return fmt.Sprintf("%v: settlement %d", ErrSettlementExists, e.SettlementID)
}

func (e *SettlementExistsError) Is(target error) bool { return target == ErrSettlementExists }

var codeSentinels = map[string]error{
	LedgerCodeInvalid:              ErrLedgerInvalidInput,
	LedgerCodeSettlementRequired:   ErrSettlementRequired,
	LedgerCodeVersionConflict:      ErrPositionVersionConflict,
	LedgerCodeNotPending:           ErrSettlementNotPending,
	LedgerCodeSettlementExists:     ErrSettlementExists,
	LedgerCodeAccountExists:        ErrCashAccountExists,
	LedgerCodeAccountMissing:       ErrCashAccountNotFound,
	LedgerCodeCashInsufficient:     ErrCashInsufficient,
	LedgerCodeOrderAmbiguous:       ErrCashOrderAmbiguous,
	LedgerCodeOperationExpired:     ErrOperationExpired,
	LedgerCodeNotFound:             ErrSettlementNotFound,
	LedgerCodeDividendExists:       ErrDividendExists,
	LedgerCodeDividendNotPending:   ErrDividendNotPending,
	LedgerCodeCancelCausesOversell: ErrCancelCausesOversell,
}

// LedgerErrorCode 把帳務寫入的錯誤對應到錯誤契約的 code 與細節；ok=false 代表不是已知的帳務錯誤（handler 回 500）。
func LedgerErrorCode(err error) (code string, details map[string]any, ok bool) {
	var rejected *LedgerRejectedError
	if errors.As(err, &rejected) {
		return rejected.Code, rejected.Details, true
	}
	var insufficient *CashInsufficientError
	var ambiguous *CashOrderAmbiguousError
	var exists *SettlementExistsError
	var dividendExists *DividendExistsError
	var oversell *CancelOversellError
	var invalidDetails *LedgerInvalidError
	switch {
	case errors.Is(err, ErrLedgerBusy), errors.Is(err, context.DeadlineExceeded), isLedgerBusy(err):
		return LedgerCodeBusy, nil, true
	case errors.Is(err, ErrLedgerIdempotencyConflict):
		return LedgerCodeIdempotencyConflict, nil, true
	case errors.As(err, &insufficient):
		return LedgerCodeCashInsufficient, map[string]any{
			"currency": insufficient.Currency, "shortfall": insufficient.Shortfall.String(),
			"earliest_at": insufficient.EarliestAt.UTC().Format(time.RFC3339),
		}, true
	case errors.As(err, &ambiguous):
		return LedgerCodeOrderAmbiguous, map[string]any{
			"currency": ambiguous.Currency, "effective_at": ambiguous.EffectiveAt.UTC().Format(time.RFC3339),
			"effective_seq": ambiguous.EffectiveSeq,
		}, true
	case errors.As(err, &exists):
		return LedgerCodeSettlementExists, map[string]any{"settlement_id": exists.SettlementID}, true
	case errors.Is(err, ErrSettlementExists):
		return LedgerCodeSettlementExists, nil, true
	case errors.As(err, &dividendExists):
		return LedgerCodeDividendExists, map[string]any{"dividend_id": dividendExists.DividendID}, true
	case errors.Is(err, ErrDividendNotPending):
		return LedgerCodeDividendNotPending, nil, true
	case errors.As(err, &oversell):
		return LedgerCodeCancelCausesOversell, oversell.details(), true
	case errors.As(err, &invalidDetails):
		return LedgerCodeInvalid, invalidDetails.Details, true
	case errors.Is(err, ErrSettlementRequired):
		return LedgerCodeSettlementRequired, nil, true
	case errors.Is(err, ErrPositionVersionConflict), errors.Is(err, ErrCashVersionConflict),
		errors.Is(err, ErrSettlementVersionConflict):
		return LedgerCodeVersionConflict, nil, true
	case errors.Is(err, ErrSettlementNotPending):
		return LedgerCodeNotPending, nil, true
	case errors.Is(err, ErrCashAccountExists):
		return LedgerCodeAccountExists, nil, true
	case errors.Is(err, ErrCashAccountNotFound):
		return LedgerCodeAccountMissing, nil, true
	case errors.Is(err, ErrOperationExpired):
		return LedgerCodeOperationExpired, nil, true
	case errors.Is(err, ErrSettlementNotFound), errors.Is(err, ErrPortfolioNotFound), errors.Is(err, ErrDividendNotFound):
		return LedgerCodeNotFound, nil, true
	case errors.Is(err, ErrLedgerInvalidInput), errors.Is(err, ErrCashInvalidEvent),
		errors.Is(err, ErrPositionInvalidEvent), errors.Is(err, ErrPortfolioRequired):
		return LedgerCodeInvalid, nil, true
	}
	return "", nil, false
}

// persistableRejection：⑤ 回的錯誤能不能登記成這把鍵的拒絕。衝突、忙碌與未知錯誤⛔ 不登記（整筆回滾、回原錯誤）。
func persistableRejection(err error) (string, map[string]any, bool) {
	code, details, ok := LedgerErrorCode(err)
	if !ok || code == LedgerCodeIdempotencyConflict || code == LedgerCodeBusy {
		return "", nil, false
	}
	var rejected *LedgerRejectedError
	if errors.As(err, &rejected) {
		return "", nil, false
	}
	return code, details, true
}

// isLedgerBusy：PostgreSQL 的 lock_timeout（55P03）／statement_timeout（57014）、MySQL 的等鎖逾時（1205）。
func isLedgerBusy(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "SQLSTATE 55P03") || strings.Contains(msg, "SQLSTATE 57014") ||
		strings.Contains(msg, "Error 1205")
}

// 冪等鍵只收英數、底線與連字號（前端用 crypto.randomUUID()）：⛔ 不會撞到系統自己產生的鍵（例如 cancel-gap:ID）。
var idempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// LedgerMeta：每個帳務寫入共用的欄位。OperationCreatedAt 是前端建立這筆操作的時間（重送時原樣送出），⛔ 不算進指紋。
type LedgerMeta struct {
	IdempotencyKey     string
	OperationCreatedAt time.Time
	ActorUserID        uint64
}

func (m LedgerMeta) validate() error {
	if !idempotencyKeyPattern.MatchString(m.IdempotencyKey) {
		return fmt.Errorf("%w: idempotency_key must be 1-64 characters of [A-Za-z0-9_-]", ErrLedgerInvalidInput)
	}
	if m.OperationCreatedAt.IsZero() {
		return fmt.Errorf("%w: operation_created_at is required", ErrLedgerInvalidInput)
	}
	return nil
}

// ledgerRef：成功結果的參照，重送時據此重建回應。
type ledgerRef struct {
	kind string
	id   uint64
}

type ledgerRequestRow struct {
	ID                 uint64         `db:"id"`
	Operation          string         `db:"operation"`
	RequestHash        string         `db:"request_hash"`
	Status             string         `db:"status"`
	ResultKind         sql.NullString `db:"result_kind"`
	ResultID           sql.NullInt64  `db:"result_id"`
	Code               sql.NullString `db:"code"`
	Message            sql.NullString `db:"message"`
	Details            sql.NullString `db:"details"`
	OperationCreatedAt time.Time      `db:"operation_created_at"`
}

type ledgerCall struct {
	portfolioID uint64
	operation   string
	hash        string
	meta        LedgerMeta
}

// ledgerHooks：測試專用（正式環境是 nil）。
type ledgerHooks struct {
	// beforeBusiness 在 ① ② ④ 之後、⑤ 之前呼叫（已持有 portfolio 鎖）。
	beforeBusiness func(operation string)
	// beforeLock 在開交易之後、鎖 portfolio 之前呼叫。
	beforeLock func(operation string)
	// failRejectInsert 讓登記拒絕失敗（驗證 500、⛔ 不帶 not_written）。
	failRejectInsert bool
	// afterValuationBounds 在估值讀完上界之後、讀現金之前呼叫（T-098 7.3：驗證快照外的寫入⛔ 不會混進來）。
	afterValuationBounds func()
	// afterValuationBoundRead 在估值每讀完一個上界之後呼叫（參數是那張表；T-098 7.3 實作審查 P3：驗證三個上界來自同一個快照）。
	afterValuationBoundRead func(table string)
}

// beginLedgerTx 開帳務寫入的交易並設逾時上限（v0.17）：PostgreSQL 用 SET LOCAL（只在這個交易有效）；
// MySQL 在同一條連線設 session 的 innodb_lock_wait_timeout，結束時改回預設；SQLite 沿用 busy timeout。
func (r *positionRepo) beginLedgerTx(ctx context.Context, opts *sql.TxOptions) (*sqlx.Tx, func(), error) {
	switch r.driver {
	case "pgx":
		tx, err := r.db.BeginTxx(ctx, opts)
		if err != nil {
			return nil, nil, err
		}
		for _, q := range []string{`SET LOCAL lock_timeout = '5s'`, `SET LOCAL statement_timeout = '15s'`} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				_ = tx.Rollback()
				return nil, nil, err
			}
		}
		return tx, func() { _ = tx.Rollback() }, nil
	case "mysql":
		conn, err := r.db.Connx(ctx)
		if err != nil {
			return nil, nil, err
		}
		if _, err := conn.ExecContext(ctx, `SET SESSION innodb_lock_wait_timeout = 5`); err != nil {
			_ = conn.Close()
			return nil, nil, err
		}
		tx, err := conn.BeginTxx(ctx, opts)
		if err != nil {
			_ = conn.Close()
			return nil, nil, err
		}
		return tx, func() {
			_ = tx.Rollback()
			_, _ = conn.ExecContext(context.Background(), `SET SESSION innodb_lock_wait_timeout = DEFAULT`)
			_ = conn.Close()
		}, nil
	default:
		tx, err := r.db.BeginTxx(ctx, opts)
		if err != nil {
			return nil, nil, err
		}
		return tx, func() { _ = tx.Rollback() }, nil
	}
}

// runLedgerWrite 執行一個帳務寫入的共用流程（見檔頭）。replay 依成功登記的結果參照重建回應；
// exec 做業務規則與寫入，回傳結果與結果參照。萬一撞到唯一鍵（例如 SQLite 的外部 writer），整筆重試一次，
// 重試會在 ② 看到先到那份已提交的登記。
func runLedgerWrite[T any](ctx context.Context, r *positionRepo, call ledgerCall,
	replay func(tx *sqlx.Tx, ref ledgerRef) (T, error),
	exec func(tx *sqlx.Tx) (T, ledgerRef, error),
) (T, error) {
	res, err := runLedgerWriteOnce(ctx, r, call, replay, exec)
	if err != nil && isUniqueViolation(err) {
		return runLedgerWriteOnce(ctx, r, call, replay, exec)
	}
	return res, err
}

func runLedgerWriteOnce[T any](ctx context.Context, r *positionRepo, call ledgerCall,
	replay func(tx *sqlx.Tx, ref ledgerRef) (T, error),
	exec func(tx *sqlx.Tx) (T, ledgerRef, error),
) (T, error) {
	var zero T
	tx, done, err := r.beginLedgerTx(ctx, nil)
	if err != nil {
		return zero, wrapLedgerBusy(err)
	}
	defer done()
	if r.hooks.beforeLock != nil {
		r.hooks.beforeLock(call.operation)
	}
	// ⚠️ 鎖 portfolio 必須是事務裡的第一個讀取：MySQL（REPEATABLE READ）的快照在第一個一般讀取時才建立，
	// 排在鎖之後，下面的登記查詢才看得到先到那份已提交的列。
	if err := r.lockPortfolio(ctx, tx, call.portfolioID); err != nil {
		return zero, wrapLedgerBusy(err)
	}
	// ② 查登記（不分端點）
	var rec ledgerRequestRow
	err = tx.GetContext(ctx, &rec, tx.Rebind(`SELECT id,operation,request_hash,status,result_kind,result_id,
			code,message,details,operation_created_at
			FROM ledger_requests WHERE portfolio_id=? AND idempotency_key=?`), call.portfolioID, call.meta.IdempotencyKey)
	switch {
	case err == nil:
		if rec.Operation != call.operation || rec.RequestHash != call.hash {
			return zero, ErrLedgerIdempotencyConflict
		}
		if rec.Status == ledgerStatusRejected {
			return zero, rejectionFromRow(&rec)
		}
		if !rec.ResultKind.Valid || !rec.ResultID.Valid {
			return zero, fmt.Errorf("ledger request %d has no result reference", rec.ID)
		}
		out, err := replay(tx, ledgerRef{kind: rec.ResultKind.String, id: uint64(rec.ResultID.Int64)})
		if err != nil {
			return zero, wrapLedgerBusy(err)
		}
		if err := tx.Commit(); err != nil {
			return zero, wrapLedgerBusy(err)
		}
		return out, nil
	case !errors.Is(err, sql.ErrNoRows):
		return zero, wrapLedgerBusy(err)
	}

	if _, err := tx.ExecContext(ctx, `SAVEPOINT ledger_op`); err != nil {
		return zero, wrapLedgerBusy(err)
	}
	// ④ 操作的建立時間（只有找不到既有結果時才檢查）
	now := r.clock()
	var bizErr error
	var out T
	var ref ledgerRef
	created := ledgerTime(call.meta.OperationCreatedAt)
	switch {
	case created.Before(now.Add(-LedgerOperationMaxAge)):
		bizErr = fmt.Errorf("%w: operation was created at %s, more than 330 days ago", ErrOperationExpired,
			created.Format(time.RFC3339))
	case created.After(now.Add(LedgerOperationMaxSkew)):
		bizErr = ErrOperationClockSkew
	default:
		if r.hooks.beforeBusiness != nil {
			r.hooks.beforeBusiness(call.operation)
		}
		// ⑤ 業務規則與寫入
		out, ref, bizErr = exec(tx)
	}
	if bizErr != nil {
		code, details, ok := persistableRejection(bizErr)
		if !ok {
			return zero, wrapLedgerBusy(bizErr)
		}
		if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT ledger_op`); err != nil {
			return zero, wrapLedgerBusy(err)
		}
		if r.hooks.failRejectInsert {
			return zero, errors.New("test hook: rejection insert failed")
		}
		if err := r.insertLedgerRequest(ctx, tx, call, ledgerStatusRejected, nil, code, bizErr.Error(), details); err != nil {
			return zero, wrapLedgerBusy(err)
		}
		if err := tx.Commit(); err != nil {
			return zero, wrapLedgerBusy(err)
		}
		return zero, &LedgerRejectedError{Code: code, Message: bizErr.Error(), Details: details, Err: bizErr}
	}
	if err := r.insertLedgerRequest(ctx, tx, call, ledgerStatusSucceeded, &ref, "", "", nil); err != nil {
		return zero, wrapLedgerBusy(err)
	}
	if err := tx.Commit(); err != nil {
		return zero, wrapLedgerBusy(err)
	}
	return out, nil
}

func wrapLedgerBusy(err error) error {
	if err != nil && !errors.Is(err, ErrLedgerBusy) && (isLedgerBusy(err) || errors.Is(err, context.DeadlineExceeded)) {
		return fmt.Errorf("%w: %v", ErrLedgerBusy, err)
	}
	return err
}

func (r *positionRepo) insertLedgerRequest(ctx context.Context, tx *sqlx.Tx, call ledgerCall, status string,
	ref *ledgerRef, code, message string, details map[string]any) error {
	var kind, resultID, codeV, msgV, detailsV any
	if ref != nil {
		kind, resultID = ref.kind, int64(ref.id)
	}
	if status == ledgerStatusRejected {
		codeV, msgV = code, message
		if len(details) > 0 {
			b, err := json.Marshal(details)
			if err != nil {
				return err
			}
			detailsV = string(b)
		}
	}
	_, err := tx.ExecContext(ctx, tx.Rebind(`INSERT INTO ledger_requests
			(portfolio_id,idempotency_key,operation,request_hash,status,result_kind,result_id,code,message,details,
			 actor_user_id,operation_created_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`),
		call.portfolioID, call.meta.IdempotencyKey, call.operation, call.hash, status, kind, resultID, codeV, msgV,
		detailsV, nullUserID(call.meta.ActorUserID), ledgerTime(call.meta.OperationCreatedAt))
	return err
}

func rejectionFromRow(rec *ledgerRequestRow) *LedgerRejectedError {
	e := &LedgerRejectedError{Code: rec.Code.String, Message: rec.Message.String, Replayed: true}
	if rec.Details.Valid && rec.Details.String != "" {
		var d map[string]any
		if json.Unmarshal([]byte(rec.Details.String), &d) == nil {
			e.Details = d
		}
	}
	if s, ok := codeSentinels[e.Code]; ok {
		e.Err = s
	} else {
		e.Err = errors.New(e.Code)
	}
	return e
}
