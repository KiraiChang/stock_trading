package handler

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"github.com/trading/backend/internal/store"
)

type PositionHandler struct {
	repo       store.PositionRepo
	ledger     store.CashLedgerRepo
	portfolios store.PortfolioRepo
	log        *zap.Logger
}

// NewPositionHandler：持股的讀取走 PositionRepo；成交與 ADJUSTMENT 的寫入走 CashLedgerRepo（T-098 7.2：
// 冪等鍵必填、已開帳且切點之後的成交同一事務建立待交割）。
func NewPositionHandler(repo store.PositionRepo, ledger store.CashLedgerRepo, portfolios store.PortfolioRepo, log *zap.Logger) *PositionHandler {
	return &PositionHandler{repo: repo, ledger: ledger, portfolios: portfolios, log: log}
}

func normalizePositionSymbol(raw string) string {
	return strings.ToUpper(strings.TrimSpace(raw))
}

func portfolioIDFromQuery(c *gin.Context) (uint64, bool) {
	raw := strings.TrimSpace(c.Query("portfolio_id"))
	if raw == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "portfolio_id is required"})
		return 0, false
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "portfolio_id must be a positive integer"})
		return 0, false
	}
	return id, true
}

func portfolioIDFromRequest(c *gin.Context, bodyPortfolioID uint64) (uint64, bool) {
	if bodyPortfolioID > 0 {
		return bodyPortfolioID, true
	}
	return portfolioIDFromQuery(c)
}

func requirePortfolioAccess(c *gin.Context, portfolios store.PortfolioRepo, portfolioID uint64, write bool) bool {
	if portfolios == nil {
		return true
	}
	userID, ok := currentUserID(c)
	if !ok {
		return false
	}
	allowed, err := portfolios.CanAccess(c.Request.Context(), userID, portfolioID, write)
	if err != nil {
		serverError(c, nil, err, "portfolios: access")
		return false
	}
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"error": "portfolio access denied"})
		return false
	}
	return true
}

func (h *PositionHandler) List(c *gin.Context) {
	portfolioID, ok := portfolioIDFromQuery(c)
	if !ok {
		return
	}
	if !requirePortfolioAccess(c, h.portfolios, portfolioID, false) {
		return
	}
	rows, err := h.repo.List(c.Request.Context(), portfolioID)
	if err != nil {
		serverError(c, h.log, err, "positions: list")
		return
	}
	c.JSON(http.StatusOK, gin.H{"portfolio_id": portfolioID, "positions": rows, "total": len(rows)})
}

func (h *PositionHandler) Get(c *gin.Context) {
	portfolioID, ok := portfolioIDFromQuery(c)
	if !ok {
		return
	}
	if !requirePortfolioAccess(c, h.portfolios, portfolioID, false) {
		return
	}
	symbol := normalizePositionSymbol(c.Param("symbol"))
	row, err := h.repo.Get(c.Request.Context(), portfolioID, symbol)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusOK, gin.H{"position": gin.H{
			"portfolio_id": portfolioID, "symbol": symbol, "shares": "0", "avg_cost": "0", "realized_pnl": "0", "version": 0,
		}})
		return
	}
	if err != nil {
		serverError(c, h.log, err, "positions: get")
		return
	}
	c.JSON(http.StatusOK, gin.H{"position": row})
}

type positionEventRequest struct {
	ledgerMetaBody
	EventType  string `json:"event_type"`
	OccurredAt string `json:"occurred_at"`
	// 股數與金額接受十進位字串或 JSON 數字（照字面解析、⛔ 不經過浮點）；小數最多 4 位（T-098）。
	Shares          *decimal.Decimal `json:"shares"`
	Price           *decimal.Decimal `json:"price"`
	Fee             decimal.Decimal  `json:"fee"`
	Tax             decimal.Decimal  `json:"tax"`
	ExpectedVersion int64            `json:"expected_version"`
	Note            string           `json:"note"`
	// ExpectedSettleDate：YYYY-MM-DD。現金帳已開、且成交時間不早於期初切點時必填（T-098 7.2）。
	ExpectedSettleDate string `json:"expected_settle_date"`
}

// AddTransaction：POST /positions/:symbol/transactions。改走 ApplyTrade（T-098 7.2）：冪等鍵與成交時間必填，
// 新寫入 201、同鍵重送 200；錯誤照帳務錯誤契約（code、write_outcome）。
func (h *PositionHandler) AddTransaction(c *gin.Context) {
	symbol := normalizePositionSymbol(c.Param("symbol"))
	var body positionEventRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		ledgerBadRequest(c, "invalid request body")
		return
	}
	portfolioID, ok := portfolioIDFromRequest(c, body.PortfolioID)
	if !ok {
		return
	}
	if !requirePortfolioAccess(c, h.portfolios, portfolioID, true) {
		return
	}
	eventType := strings.ToUpper(strings.TrimSpace(body.EventType))
	if eventType != store.PositionEventBuy && eventType != store.PositionEventSell {
		ledgerBadRequest(c, "event_type must be BUY or SELL")
		return
	}
	if body.Fee.IsNegative() || body.Tax.IsNegative() {
		ledgerBadRequest(c, "fee and tax must be >= 0")
		return
	}
	meta, ok := body.parse(c)
	if !ok {
		return
	}
	occurredAt, ok := parseRequiredTime(c, "occurred_at", body.OccurredAt)
	if !ok {
		return
	}
	settleDate, ok := parseOptionalDate(c, "expected_settle_date", body.ExpectedSettleDate)
	if !ok {
		return
	}
	event := &store.PositionTransaction{
		Symbol: symbol, EventType: eventType, OccurredAt: occurredAt,
		Fee: body.Fee, Tax: body.Tax, Note: strings.TrimSpace(body.Note),
	}
	if body.Shares != nil {
		event.Shares = decimal.NewNullDecimal(*body.Shares)
	}
	if body.Price != nil {
		event.Price = decimal.NewNullDecimal(*body.Price)
	}
	ctx, cancel := ledgerContext(c)
	defer cancel()
	res, err := h.ledger.ApplyTrade(ctx, portfolioID, event, body.ExpectedVersion, store.TradeRequest{
		IdempotencyKey: meta.IdempotencyKey, OperationCreatedAt: meta.OperationCreatedAt, ActorUserID: meta.ActorUserID,
		ExpectedSettleDate: settleDate,
	})
	if err != nil {
		respondLedgerError(c, h.log, err, "positions: add transaction")
		return
	}
	c.JSON(writeStatus(res.Replayed, http.StatusCreated), res)
}

// Adjust：POST /positions/:symbol/adjustments（ADJUSTMENT）。冪等鍵與時間必填（T-098 7.2）。
func (h *PositionHandler) Adjust(c *gin.Context) {
	symbol := normalizePositionSymbol(c.Param("symbol"))
	var body struct {
		ledgerMetaBody
		TargetShares    *decimal.Decimal `json:"target_shares"`
		TargetAvgCost   *decimal.Decimal `json:"target_avg_cost"`
		ExpectedVersion int64            `json:"expected_version"`
		Reason          string           `json:"reason"`
		OccurredAt      string           `json:"occurred_at"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		ledgerBadRequest(c, "invalid request body")
		return
	}
	portfolioID, ok := portfolioIDFromRequest(c, body.PortfolioID)
	if !ok {
		return
	}
	if !requirePortfolioAccess(c, h.portfolios, portfolioID, true) {
		return
	}
	meta, ok := body.parse(c)
	if !ok {
		return
	}
	occurredAt, ok := parseRequiredTime(c, "occurred_at", body.OccurredAt)
	if !ok {
		return
	}
	if body.TargetShares == nil || body.TargetAvgCost == nil {
		ledgerBadRequest(c, "target_shares and target_avg_cost are required")
		return
	}
	event := &store.PositionTransaction{
		Symbol: symbol, EventType: store.PositionEventAdjustment, OccurredAt: occurredAt,
		TargetShares:  decimal.NewNullDecimal(*body.TargetShares),
		TargetAvgCost: decimal.NewNullDecimal(*body.TargetAvgCost), Note: strings.TrimSpace(body.Reason),
	}
	ctx, cancel := ledgerContext(c)
	defer cancel()
	res, err := h.ledger.ApplyTrade(ctx, portfolioID, event, body.ExpectedVersion, store.TradeRequest{
		IdempotencyKey: meta.IdempotencyKey, OperationCreatedAt: meta.OperationCreatedAt, ActorUserID: meta.ActorUserID,
	})
	if err != nil {
		respondLedgerError(c, h.log, err, "positions: adjust")
		return
	}
	c.JSON(writeStatus(res.Replayed, http.StatusCreated), res)
}

func (h *PositionHandler) ListTransactions(c *gin.Context) {
	portfolioID, ok := portfolioIDFromQuery(c)
	if !ok {
		return
	}
	if !requirePortfolioAccess(c, h.portfolios, portfolioID, false) {
		return
	}
	symbol := normalizePositionSymbol(c.Param("symbol"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := h.repo.ListTransactions(c.Request.Context(), portfolioID, symbol, limit)
	if err != nil {
		serverError(c, h.log, err, "positions: list transactions")
		return
	}
	c.JSON(http.StatusOK, gin.H{"portfolio_id": portfolioID, "transactions": rows, "total": len(rows)})
}
