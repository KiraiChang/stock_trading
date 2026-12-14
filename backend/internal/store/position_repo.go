package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

const (
	PositionEventOpeningBalance = "OPENING_BALANCE"
	PositionEventBuy            = "BUY"
	PositionEventSell           = "SELL"
	PositionEventAdjustment     = "ADJUSTMENT"
	// PositionEventTradeCancelled 撤銷一筆未交割的 BUY／SELL（T-098）。只能由 CancelTrade 寫入；
	// 本身⛔ 不計算股數、成本或損益，重放時排除它指向的原成交。舊版遇到這個類型會回
	// unsupported 而整筆失敗（fail-closed）。
	PositionEventTradeCancelled = "TRADE_CANCELLED"
)

var (
	ErrPositionVersionConflict = errors.New("position version conflict")
	ErrPositionInvalidEvent    = errors.New("invalid position event")
	ErrPortfolioRequired       = errors.New("portfolio id is required")
)

type PositionRepo interface {
	List(ctx context.Context, portfolioID uint64) ([]Position, error)
	Get(ctx context.Context, portfolioID uint64, symbol string) (*Position, error)
	ListTransactions(ctx context.Context, portfolioID uint64, symbol string, limit int) ([]PositionTransaction, error)
	CreateAnalysis(ctx context.Context, analysis *PositionAnalysis) (uint64, error)
	GetAnalysis(ctx context.Context, portfolioID uint64, id uint64) (*PositionAnalysis, error)
	ListAnalyses(ctx context.Context, portfolioID uint64, symbol string, limit int) ([]PositionAnalysis, error)
}

type positionRepo struct {
	db     *sqlx.DB
	driver string
	// now 是現金帳判定「現在」用的時鐘（未來事件是否已生效）；nil 時用 time.Now。測試會替換。
	now func() time.Time
	// afterAccountRead：測試專用（正式環境是 nil）。cashAccountAsOf 在 PostgreSQL／MySQL 讀完帳戶列之後呼叫；
	// 回歸測試在這裡提交未來入金，確認餘額⛔ 不混入帳戶列讀完之後才提交的事件（7.1 複審 P2）。
	afterAccountRead func()
	// hooks：帳務寫入共用流程的測試掛點（正式環境是零值），見 ledger_requests.go。
	hooks ledgerHooks
}

// clock 回傳統一成 UTC、截到微秒的「現在」。同一個請求只取一次，餘額、明細與交割狀態都用同一個值。
func (r *positionRepo) clock() time.Time {
	if r.now != nil {
		return ledgerTime(r.now())
	}
	return ledgerTime(time.Now())
}

func NewPositionRepo(db *sqlx.DB) PositionRepo {
	return &positionRepo{db: db, driver: db.DriverName()}
}

func requirePortfolioID(portfolioID uint64) error {
	if portfolioID == 0 {
		return ErrPortfolioRequired
	}
	return nil
}

const positionColumns = `portfolio_id,symbol,shares,avg_cost,realized_pnl,version,last_event_id,updated_at`

const positionTransactionColumns = `id,portfolio_id,symbol,event_type,occurred_at,shares,price,fee,tax,
	target_shares,target_avg_cost,note,cancels_event_id,created_at`

func (r *positionRepo) List(ctx context.Context, portfolioID uint64) ([]Position, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	var rows []Position
	err := r.db.SelectContext(ctx, &rows, r.db.Rebind(`
			SELECT `+positionColumns+`
			FROM positions WHERE portfolio_id=? AND shares>0 ORDER BY updated_at DESC,symbol
		`), portfolioID)
	return rows, err
}

func (r *positionRepo) Get(ctx context.Context, portfolioID uint64, symbol string) (*Position, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	var row Position
	err := r.db.GetContext(ctx, &row, r.db.Rebind(`
			SELECT `+positionColumns+`
			FROM positions WHERE portfolio_id=? AND symbol=?
		`), portfolioID, symbol)
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// ListTransactions 回傳原成交與撤銷事件；被撤銷的原成交帶 cancelled_by_event_id 與撤銷的時間、理由。
// 撤銷關係用 LEFT JOIN 從完整事件帳取得，撤銷事件分在另一頁也能標示原成交（T-098 C9）。
func (r *positionRepo) ListTransactions(ctx context.Context, portfolioID uint64, symbol string, limit int) ([]PositionTransaction, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	var rows []PositionTransaction
	err := r.db.SelectContext(ctx, &rows, r.db.Rebind(`
			SELECT t.id,t.portfolio_id,t.symbol,t.event_type,t.occurred_at,t.shares,t.price,t.fee,t.tax,
			       t.target_shares,t.target_avg_cost,t.note,t.cancels_event_id,
			       c.id AS cancelled_by_event_id,c.occurred_at AS cancelled_at,c.note AS cancel_reason,t.created_at
			FROM position_transactions t
			LEFT JOIN position_transactions c ON c.cancels_event_id=t.id
			WHERE t.portfolio_id=? AND t.symbol=?
			ORDER BY t.occurred_at DESC,t.id DESC LIMIT ?
		`), portfolioID, symbol, limit)
	return rows, err
}

// validateNewPositionEvent 檢查新寫入的事件（舊事件的重放口徑⛔ 不受影響）。
func validateNewPositionEvent(event *PositionTransaction) error {
	switch event.EventType {
	case PositionEventOpeningBalance, PositionEventBuy, PositionEventSell, PositionEventAdjustment:
	case PositionEventTradeCancelled:
		return fmt.Errorf("%w: TRADE_CANCELLED is written by CancelTrade only", ErrPositionInvalidEvent)
	default:
		return fmt.Errorf("%w: unsupported position event type %q", ErrPositionInvalidEvent, event.EventType)
	}
	for _, f := range []struct {
		name string
		v    decimal.NullDecimal
	}{
		{"shares", event.Shares}, {"price", event.Price},
		{"target_shares", event.TargetShares}, {"target_avg_cost", event.TargetAvgCost},
	} {
		if err := checkLedgerNullDecimal(f.name, f.v); err != nil {
			return fmt.Errorf("%w: %v", ErrPositionInvalidEvent, err)
		}
	}
	for _, f := range []struct {
		name string
		v    decimal.Decimal
	}{{"fee", event.Fee}, {"tax", event.Tax}} {
		if err := checkLedgerDecimal(f.name, f.v); err != nil {
			return fmt.Errorf("%w: %v", ErrPositionInvalidEvent, err)
		}
		if f.v.IsNegative() {
			return fmt.Errorf("%w: %s must be >= 0", ErrPositionInvalidEvent, f.name)
		}
	}
	// 首版拒絕非零買入稅（台股買進沒有證交稅；AVG 口徑只計手續費）。
	if (event.EventType == PositionEventBuy || event.EventType == PositionEventOpeningBalance) && !event.Tax.IsZero() {
		return fmt.Errorf("%w: BUY tax must be 0", ErrPositionInvalidEvent)
	}
	if event.CancelsEventID.Valid {
		return fmt.Errorf("%w: cancels_event_id is only for TRADE_CANCELLED", ErrPositionInvalidEvent)
	}
	return nil
}

func (r *positionRepo) lockPosition(ctx context.Context, tx *sqlx.Tx, portfolioID uint64, symbol string) (Position, bool, error) {
	current := Position{PortfolioID: portfolioID, Symbol: symbol}
	err := tx.GetContext(ctx, &current, tx.Rebind(`
			SELECT `+positionColumns+`
			FROM positions WHERE portfolio_id=? AND symbol=?
		`+lockClauseFor(r.driver)), portfolioID, symbol)
	if errors.Is(err, sql.ErrNoRows) {
		return Position{PortfolioID: portfolioID, Symbol: symbol}, false, nil
	}
	if err != nil {
		return Position{}, false, err
	}
	return current, true, nil
}

func (r *positionRepo) getPositionTx(ctx context.Context, tx *sqlx.Tx, portfolioID uint64, symbol string) (*Position, error) {
	var row Position
	err := tx.GetContext(ctx, &row, tx.Rebind(`SELECT `+positionColumns+` FROM positions WHERE portfolio_id=? AND symbol=?`),
		portfolioID, symbol)
	if errors.Is(err, sql.ErrNoRows) {
		return &Position{PortfolioID: portfolioID, Symbol: symbol}, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// replayPosition 依 (occurred_at, id) 重放一檔的全部事件。先收集 TRADE_CANCELLED 指向的原成交，
// 再按原順序排除被撤銷的成交、重放其餘事件；撤銷事件本身⛔ 不計算。
func (r *positionRepo) replayPosition(ctx context.Context, tx *sqlx.Tx, portfolioID uint64, symbol string) (Position, error) {
	var events []PositionTransaction
	if err := tx.SelectContext(ctx, &events, tx.Rebind(`
			SELECT `+positionTransactionColumns+`
			FROM position_transactions WHERE portfolio_id=? AND symbol=?
		`), portfolioID, symbol); err != nil {
		return Position{}, err
	}
	sort.SliceStable(events, func(i, j int) bool {
		if !events[i].OccurredAt.Equal(events[j].OccurredAt) {
			return events[i].OccurredAt.Before(events[j].OccurredAt)
		}
		return events[i].ID < events[j].ID
	})
	cancelled := make(map[uint64]bool)
	for i := range events {
		if events[i].EventType == PositionEventTradeCancelled {
			if !events[i].CancelsEventID.Valid {
				return Position{}, fmt.Errorf("%w: TRADE_CANCELLED %d has no cancels_event_id", ErrPositionInvalidEvent, events[i].ID)
			}
			cancelled[uint64(events[i].CancelsEventID.Int64)] = true
		}
	}
	current := Position{PortfolioID: portfolioID, Symbol: symbol}
	for i := range events {
		if events[i].EventType == PositionEventTradeCancelled || cancelled[events[i].ID] {
			continue
		}
		if err := applyPositionEvent(&current, &events[i]); err != nil {
			return Position{}, fmt.Errorf("replay position event %d: %w", events[i].ID, err)
		}
	}
	return current, nil
}

// PositionOversellError：重放到一筆賣出時股數不足（T-098 7.4 C）。仍算 ErrPositionInvalidEvent（成交補登等其他路徑
// 照舊回 INVALID）；撤銷的寫入把它轉成 CANCEL_CAUSES_OVERSELL（CancelOversellError）。
type PositionOversellError struct {
	SellEventID     uint64
	OccurredAt      time.Time
	SellShares      decimal.Decimal
	AvailableShares decimal.Decimal
}

func (e *PositionOversellError) Error() string {
	return fmt.Sprintf("%v: SELL shares exceed current position (event %d sells %s, %s available)",
		ErrPositionInvalidEvent, e.SellEventID, e.SellShares.String(), e.AvailableShares.String())
}

func (e *PositionOversellError) Is(target error) bool { return target == ErrPositionInvalidEvent }

// applyPositionEvent 以 decimal 重放一筆事件。BUY 後的 AVG 與 SELL 的已實現損益都四捨五入
// （遠離零）到 4 位，每一步取整，重放結果可重現。
func applyPositionEvent(position *Position, event *PositionTransaction) error {
	switch event.EventType {
	case PositionEventOpeningBalance, PositionEventBuy:
		if !event.Shares.Valid || !event.Price.Valid || !event.Shares.Decimal.IsPositive() || !event.Price.Decimal.IsPositive() {
			return fmt.Errorf("%w: BUY requires positive shares and price", ErrPositionInvalidEvent)
		}
		qty := event.Shares.Decimal
		totalCost := position.Shares.Mul(position.AvgCost).Add(qty.Mul(event.Price.Decimal)).Add(event.Fee)
		position.Shares = position.Shares.Add(qty)
		position.AvgCost = totalCost.DivRound(position.Shares, LedgerScale)
	case PositionEventSell:
		if !event.Shares.Valid || !event.Price.Valid || !event.Shares.Decimal.IsPositive() || !event.Price.Decimal.IsPositive() {
			return fmt.Errorf("%w: SELL requires positive shares and price", ErrPositionInvalidEvent)
		}
		qty := event.Shares.Decimal
		if qty.GreaterThan(position.Shares) {
			return &PositionOversellError{SellEventID: event.ID, OccurredAt: ledgerTime(event.OccurredAt),
				SellShares: qty, AvailableShares: position.Shares}
		}
		pnl := qty.Mul(event.Price.Decimal.Sub(position.AvgCost)).Sub(event.Fee).Sub(event.Tax).Round(LedgerScale)
		position.RealizedPnL = position.RealizedPnL.Add(pnl)
		position.Shares = position.Shares.Sub(qty)
		if position.Shares.IsZero() {
			position.Shares = decimal.Zero
			position.AvgCost = decimal.Zero
		}
	case PositionEventAdjustment:
		ts, ta := event.TargetShares, event.TargetAvgCost
		if !ts.Valid || !ta.Valid || ts.Decimal.IsNegative() || ta.Decimal.IsNegative() ||
			(ts.Decimal.IsPositive() && !ta.Decimal.IsPositive()) ||
			(ts.Decimal.IsZero() && !ta.Decimal.IsZero()) {
			return fmt.Errorf("%w: ADJUSTMENT requires a valid target shares/AVG state", ErrPositionInvalidEvent)
		}
		if event.Note == "" {
			return fmt.Errorf("%w: ADJUSTMENT reason is required", ErrPositionInvalidEvent)
		}
		position.Shares = ts.Decimal
		position.AvgCost = ta.Decimal
	default:
		return fmt.Errorf("%w: unsupported position event type %q", ErrPositionInvalidEvent, event.EventType)
	}
	return nil
}

func (r *positionRepo) insertEvent(ctx context.Context, tx *sqlx.Tx, event *PositionTransaction) (uint64, error) {
	const columns = `portfolio_id,symbol,event_type,occurred_at,shares,price,fee,tax,target_shares,target_avg_cost,note,cancels_event_id`
	args := []any{
		event.PortfolioID, event.Symbol, event.EventType, event.OccurredAt, event.Shares,
		event.Price, event.Fee, event.Tax,
		event.TargetShares, event.TargetAvgCost, event.Note, nullInt64Value(event.CancelsEventID),
	}
	return insertReturningID(ctx, tx, r.driver, `INSERT INTO position_transactions (`+columns+`)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, args...)
}

// insertReturningID 在三種 driver 上插入一列並回傳 id（PostgreSQL 用 RETURNING）。
func insertReturningID(ctx context.Context, tx *sqlx.Tx, driver, query string, args ...any) (uint64, error) {
	if driver == "pgx" {
		var id uint64
		err := tx.QueryRowContext(ctx, tx.Rebind(query+` RETURNING id`), args...).Scan(&id)
		return id, err
	}
	res, err := tx.ExecContext(ctx, tx.Rebind(query), args...)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return uint64(id), err
}

func (r *positionRepo) upsertPosition(ctx context.Context, tx *sqlx.Tx, p *Position, existed bool, expectedVersion int64) error {
	if existed {
		// version-guarded 更新：只有現存列的 version 仍等於這次讀到的
		// expectedVersion 時才寫入。RowsAffected==0 代表期間被其他請求改過，
		// 回傳版本衝突。不依賴 FOR UPDATE（sqlite 沒有、且對尚不存在的列鎖不到），
		// 讓樂觀鎖在三種 driver 上都成立。
		res, err := tx.ExecContext(ctx, tx.Rebind(`
				UPDATE positions
				SET shares=?, avg_cost=?, realized_pnl=?, version=?, last_event_id=?, updated_at=CURRENT_TIMESTAMP
				WHERE portfolio_id=? AND symbol=? AND version=?
			`), p.Shares, p.AvgCost, p.RealizedPnL, p.Version, p.LastEventID, p.PortfolioID, p.Symbol, expectedVersion)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrPositionVersionConflict
		}
		return nil
	}
	// 新部位：靠 positions(portfolio_id, symbol) 唯一鍵防止並發重複建立；若另一個請求搶先建立，
	// 這次 INSERT 會因唯一鍵衝突失敗（回傳錯誤，不會靜默覆蓋對方的寫入）。
	_, err := tx.ExecContext(ctx, tx.Rebind(`
			INSERT INTO positions(portfolio_id,symbol,shares,avg_cost,realized_pnl,version,last_event_id)
			VALUES(?,?,?,?,?,?,?)
		`), p.PortfolioID, p.Symbol, p.Shares, p.AvgCost, p.RealizedPnL, p.Version, p.LastEventID)
	return err
}

const positionAnalysisColumns = `id,portfolio_id,symbol,position_state,position_version,shares,avg_cost,
		realized_pnl,analyzed_at,current_price,sr_zone_analysis_id,action,action_label,
	target_shares,adjustment_shares,adjustment_side,adjustment_amount,entry_price,
	stop_loss_price,take_profit_price,risk_amount,expected_reward_amount,risk_reward_ratio,
	unrealized_pnl,unrealized_pnl_pct,config_json,reason,evidence,trigger_conditions,
	invalidation_conditions,rule_version,created_at`

func (r *positionRepo) CreateAnalysis(ctx context.Context, a *PositionAnalysis) (uint64, error) {
	if err := requirePortfolioID(a.PortfolioID); err != nil {
		return 0, err
	}
	const columns = `portfolio_id,symbol,position_state,position_version,shares,avg_cost,realized_pnl,
			analyzed_at,current_price,sr_zone_analysis_id,action,action_label,target_shares,
			adjustment_shares,adjustment_side,adjustment_amount,entry_price,stop_loss_price,
			take_profit_price,risk_amount,expected_reward_amount,risk_reward_ratio,unrealized_pnl,
			unrealized_pnl_pct,config_json,reason,evidence,trigger_conditions,invalidation_conditions,rule_version`
	args := []any{
		a.PortfolioID, a.Symbol, a.PositionState, a.PositionVersion, a.Shares, a.AvgCost, a.RealizedPnL,
		a.AnalyzedAt, a.CurrentPrice, nullInt64Value(a.SRZoneAnalysisID), a.Action, a.ActionLabel,
		a.TargetShares, a.AdjustmentShares, a.AdjustmentSide, a.AdjustmentAmount,
		nullFloat64Value(a.EntryPrice), nullFloat64Value(a.StopLossPrice), nullFloat64Value(a.TakeProfitPrice),
		nullFloat64Value(a.RiskAmount), nullFloat64Value(a.ExpectedRewardAmount), nullFloat64Value(a.RiskRewardRatio),
		a.UnrealizedPnL, a.UnrealizedPnLPct, a.ConfigJSON, a.Reason, a.Evidence,
		a.TriggerConditions, a.InvalidationConditions, a.RuleVersion,
	}
	if r.driver == "pgx" {
		var id uint64
		placeholders := `$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30`
		err := r.db.QueryRowContext(ctx, `INSERT INTO position_analyses (`+columns+`) VALUES (`+placeholders+`) RETURNING id`, args...).Scan(&id)
		return id, err
	}
	res, err := r.db.ExecContext(ctx, r.db.Rebind(`INSERT INTO position_analyses (`+columns+`)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`), args...)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return uint64(id), err
}

func (r *positionRepo) GetAnalysis(ctx context.Context, portfolioID uint64, id uint64) (*PositionAnalysis, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	var row PositionAnalysis
	err := r.db.GetContext(ctx, &row, r.db.Rebind(`SELECT `+positionAnalysisColumns+` FROM position_analyses WHERE portfolio_id=? AND id=?`), portfolioID, id)
	return &row, err
}

func (r *positionRepo) ListAnalyses(ctx context.Context, portfolioID uint64, symbol string, limit int) ([]PositionAnalysis, error) {
	if err := requirePortfolioID(portfolioID); err != nil {
		return nil, err
	}
	var rows []PositionAnalysis
	query := `SELECT ` + positionAnalysisColumns + ` FROM position_analyses WHERE portfolio_id=?`
	args := []any{portfolioID}
	if symbol != "" {
		query += ` AND symbol=?`
		args = append(args, symbol)
	}
	query += ` ORDER BY created_at DESC,id DESC LIMIT ?`
	args = append(args, limit)
	err := r.db.SelectContext(ctx, &rows, r.db.Rebind(query), args...)
	return rows, err
}

func nullFloat64Value(n NullFloat64) any {
	if !n.Valid {
		return nil
	}
	return n.Float64
}

func nullInt64Value(n NullInt64) any {
	if !n.Valid {
		return nil
	}
	return n.Int64
}

func NewNullFloat64(v float64) NullFloat64 {
	return NullFloat64{NullFloat64: sql.NullFloat64{Float64: v, Valid: true}}
}

func NewNullInt64(v int64) NullInt64 {
	return NullInt64{NullInt64: sql.NullInt64{Int64: v, Valid: true}}
}

func NewNullTime(v time.Time) NullTime {
	return NullTime{NullTime: sql.NullTime{Time: v, Valid: true}}
}
