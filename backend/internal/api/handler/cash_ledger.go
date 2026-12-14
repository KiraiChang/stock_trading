package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"github.com/trading/backend/internal/portfolio"
	"github.com/trading/backend/internal/store"
)

// T-098 7.2：現金帳、待交割、撤銷的 API 與帳務寫入共用的錯誤契約。規格見
// docs/plans/t098-portfolio-cash-ledger.md 7.2.1「API」「錯誤契約」「寫入結果的明確標示」。
//
// 錯誤回應：{"error": 訊息, "code": 穩定代碼, "details": {...}, "write_outcome": "not_written"}。
// write_outcome 只在後端能保證「這次與同鍵的原請求都沒有寫入」時帶：store 已持久保存的拒絕
// （*store.LedgerRejectedError），或送進 store 前只看請求內容的格式錯誤（INVALID）。
// IDEMPOTENCY_CONFLICT、LEDGER_BUSY、401、403、5xx ⛔ 不帶。

// ledgerWriteTimeout：每個帳務寫入的整體逾時（v0.17），短於前端的 30 秒。
const ledgerWriteTimeout = 20 * time.Second

const writeOutcomeNotWritten = "not_written"

var ledgerCodeStatus = map[string]int{
	store.LedgerCodeInvalid:             http.StatusBadRequest,
	store.LedgerCodeSettlementRequired:  http.StatusUnprocessableEntity,
	store.LedgerCodeCashInsufficient:    http.StatusUnprocessableEntity,
	store.LedgerCodeOrderAmbiguous:      http.StatusUnprocessableEntity,
	store.LedgerCodeVersionConflict:     http.StatusConflict,
	store.LedgerCodeIdempotencyConflict: http.StatusConflict,
	store.LedgerCodeNotPending:          http.StatusConflict,
	store.LedgerCodeSettlementExists:    http.StatusConflict,
	store.LedgerCodeAccountExists:       http.StatusConflict,
	store.LedgerCodeAccountMissing:      http.StatusConflict,
	store.LedgerCodeOperationExpired:    http.StatusConflict,
	store.LedgerCodeNotFound:            http.StatusNotFound,
	store.LedgerCodeBusy:                http.StatusServiceUnavailable,
	// T-098 7.4。
	store.LedgerCodeDividendExists:       http.StatusConflict,
	store.LedgerCodeDividendNotPending:   http.StatusConflict,
	store.LedgerCodeCancelCausesOversell: http.StatusUnprocessableEntity,
}

// respondLedgerError 依錯誤契約回應帳務錯誤；不是已知的帳務錯誤就回 500（細節只進 log）。
func respondLedgerError(c *gin.Context, log *zap.Logger, err error, op string) {
	code, details, ok := store.LedgerErrorCode(err)
	if !ok {
		serverError(c, log, err, op)
		return
	}
	body := gin.H{"error": err.Error(), "code": code}
	if code == store.LedgerCodeBusy {
		// 等鎖或語句逾時的原始訊息含 DB 細節：只進 log。
		if log != nil {
			log.Warn(op+": ledger busy", zap.Error(err))
		}
		body["error"] = "ledger is busy, retry with the same idempotency key"
	}
	if len(details) > 0 {
		body["details"] = details
	}
	var rejected *store.LedgerRejectedError
	if errors.As(err, &rejected) || code == store.LedgerCodeInvalid {
		body["write_outcome"] = writeOutcomeNotWritten
	}
	c.JSON(ledgerCodeStatus[code], body)
}

// ledgerBadRequest：送進 store 前的純內容格式錯誤（同內容永遠在同一處被拒），帶 not_written。
func ledgerBadRequest(c *gin.Context, msg string) {
	c.JSON(http.StatusBadRequest, gin.H{"error": msg, "code": store.LedgerCodeInvalid, "write_outcome": writeOutcomeNotWritten})
}

// ledgerMetaBody：每個帳務寫入共用的欄位。
type ledgerMetaBody struct {
	PortfolioID        uint64 `json:"portfolio_id"`
	IdempotencyKey     string `json:"idempotency_key"`
	OperationCreatedAt string `json:"operation_created_at"`
}

// parse 檢查冪等鍵與 operation_created_at（純內容；鍵的字元規則在 store 驗）。
func (m ledgerMetaBody) parse(c *gin.Context) (store.LedgerMeta, bool) {
	if strings.TrimSpace(m.IdempotencyKey) == "" {
		ledgerBadRequest(c, "idempotency_key is required")
		return store.LedgerMeta{}, false
	}
	created, ok := parseRequiredTime(c, "operation_created_at", m.OperationCreatedAt)
	if !ok {
		return store.LedgerMeta{}, false
	}
	return store.LedgerMeta{IdempotencyKey: m.IdempotencyKey, OperationCreatedAt: created, ActorUserID: actorUserID(c)}, true
}

func parseRequiredTime(c *gin.Context, name, raw string) (time.Time, bool) {
	if strings.TrimSpace(raw) == "" {
		ledgerBadRequest(c, name+" is required")
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		ledgerBadRequest(c, name+" must be RFC3339")
		return time.Time{}, false
	}
	return t, true
}

// parseOptionalDate 解析 YYYY-MM-DD；空字串回 nil。
func parseOptionalDate(c *gin.Context, name, raw string) (*time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, true
	}
	d, err := time.Parse("2006-01-02", raw)
	if err != nil {
		ledgerBadRequest(c, name+" must be YYYY-MM-DD")
		return nil, false
	}
	return &d, true
}

// actorUserID 取登入者 ID 當操作者；沒有登入資訊（測試）時回 0。權限檢查另由 requirePortfolioAccess 做。
func actorUserID(c *gin.Context) uint64 {
	v, ok := c.Get("user_id")
	if !ok {
		return 0
	}
	switch id := v.(type) {
	case uint64:
		return id
	case uint:
		return uint64(id)
	case int:
		if id > 0 {
			return uint64(id)
		}
	case int64:
		if id > 0 {
			return uint64(id)
		}
	case float64:
		if id > 0 {
			return uint64(id)
		}
	}
	return 0
}

func ledgerContext(c *gin.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Request.Context(), ledgerWriteTimeout)
}

func writeStatus(replayed bool, created int) int {
	if replayed {
		return http.StatusOK
	}
	return created
}

func pathID(c *gin.Context, name string) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil || id == 0 {
		ledgerBadRequest(c, name+" must be a positive integer")
		return 0, false
	}
	return id, true
}

type CashLedgerHandler struct {
	repo       store.CashLedgerRepo
	portfolios store.PortfolioRepo
	log        *zap.Logger
	// tradingDay／now：估值用（T-098 7.3，見 cash_ledger_valuation.go）。
	tradingDay func() portfolio.DayJudge
	now        func() time.Time
}

func NewCashLedgerHandler(repo store.CashLedgerRepo, portfolios store.PortfolioRepo, log *zap.Logger) *CashLedgerHandler {
	return &CashLedgerHandler{repo: repo, portfolios: portfolios, log: log}
}

// bindLedgerWrite 解析 body、確認 portfolio 與寫入權限。回傳 false 時已回應。
func (h *CashLedgerHandler) bindLedgerWrite(c *gin.Context, body any, meta *ledgerMetaBody) (uint64, bool) {
	if err := c.ShouldBindJSON(body); err != nil {
		ledgerBadRequest(c, "invalid request body")
		return 0, false
	}
	portfolioID, ok := portfolioIDFromRequest(c, meta.PortfolioID)
	if !ok {
		return 0, false
	}
	if !requirePortfolioAccess(c, h.portfolios, portfolioID, true) {
		return 0, false
	}
	return portfolioID, true
}

func (h *CashLedgerHandler) readPortfolio(c *gin.Context) (uint64, bool) {
	portfolioID, ok := portfolioIDFromQuery(c)
	if !ok {
		return 0, false
	}
	return portfolioID, requirePortfolioAccess(c, h.portfolios, portfolioID, false)
}

// GetAccount：GET /cash/account。未開帳回 initialized=false（200，⛔ 不用 404）。
func (h *CashLedgerHandler) GetAccount(c *gin.Context) {
	portfolioID, ok := h.readPortfolio(c)
	if !ok {
		return
	}
	account, err := h.repo.GetCashAccount(c.Request.Context(), portfolioID, c.Query("currency"))
	if errors.Is(err, store.ErrCashAccountNotFound) {
		c.JSON(http.StatusOK, gin.H{"initialized": false, "account": nil})
		return
	}
	if err != nil {
		respondLedgerError(c, h.log, err, "cash: get account")
		return
	}
	c.JSON(http.StatusOK, gin.H{"initialized": true, "account": account})
}

// OpenAccount：POST /cash/account。
func (h *CashLedgerHandler) OpenAccount(c *gin.Context) {
	var body struct {
		ledgerMetaBody
		Currency    string           `json:"currency"`
		Amount      *decimal.Decimal `json:"amount"`
		EffectiveAt string           `json:"effective_at"`
		Reason      string           `json:"reason"`
		Evidence    string           `json:"evidence"`
	}
	portfolioID, ok := h.bindLedgerWrite(c, &body, &body.ledgerMetaBody)
	if !ok {
		return
	}
	meta, ok := body.parse(c)
	if !ok {
		return
	}
	if body.Amount == nil {
		ledgerBadRequest(c, "amount is required")
		return
	}
	effectiveAt, ok := parseRequiredTime(c, "effective_at", body.EffectiveAt)
	if !ok {
		return
	}
	ctx, cancel := ledgerContext(c)
	defer cancel()
	res, err := h.repo.OpenCashAccount(ctx, store.OpenCashAccountRequest{
		PortfolioID: portfolioID, Currency: body.Currency, Amount: *body.Amount, EffectiveAt: effectiveAt,
		ActorUserID: meta.ActorUserID, IdempotencyKey: meta.IdempotencyKey, Reason: body.Reason, Evidence: body.Evidence,
		OperationCreatedAt: meta.OperationCreatedAt,
	})
	if err != nil {
		respondLedgerError(c, h.log, err, "cash: open account")
		return
	}
	if res.SettlementGaps == nil {
		res.SettlementGaps = []uint64{}
	}
	c.JSON(writeStatus(res.Replayed, http.StatusCreated), gin.H{
		"account": res.Account, "event": res.Event, "replayed": res.Replayed, "settlement_gaps": res.SettlementGaps,
	})
}

// ListEvents：GET /cash/events（新到舊，預設 50、上限 500）。
func (h *CashLedgerHandler) ListEvents(c *gin.Context) {
	portfolioID, ok := h.readPortfolio(c)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := h.repo.ListCashEvents(c.Request.Context(), portfolioID, c.Query("currency"), limit)
	if errors.Is(err, store.ErrCashAccountNotFound) {
		c.JSON(http.StatusOK, gin.H{"events": []store.CashEvent{}, "total": 0})
		return
	}
	if err != nil {
		respondLedgerError(c, h.log, err, "cash: list events")
		return
	}
	if rows == nil {
		rows = []store.CashEvent{}
	}
	c.JSON(http.StatusOK, gin.H{"events": rows, "total": len(rows)})
}

// RecordEvent：POST /cash/events（入金、出金、差額更正）。
func (h *CashLedgerHandler) RecordEvent(c *gin.Context) {
	var body struct {
		ledgerMetaBody
		Currency        string           `json:"currency"`
		EventType       string           `json:"event_type"`
		Amount          *decimal.Decimal `json:"amount"`
		EffectiveAt     string           `json:"effective_at"`
		EffectiveSeq    int              `json:"effective_seq"`
		ExpectedVersion *int64           `json:"expected_version"`
		Reason          string           `json:"reason"`
		Evidence        string           `json:"evidence"`
		RefEventID      uint64           `json:"ref_event_id"`
	}
	portfolioID, ok := h.bindLedgerWrite(c, &body, &body.ledgerMetaBody)
	if !ok {
		return
	}
	meta, ok := body.parse(c)
	if !ok {
		return
	}
	if body.Amount == nil {
		ledgerBadRequest(c, "amount is required")
		return
	}
	effectiveAt, ok := parseRequiredTime(c, "effective_at", body.EffectiveAt)
	if !ok {
		return
	}
	ctx, cancel := ledgerContext(c)
	defer cancel()
	res, err := h.repo.RecordCashEvent(ctx, store.CashEventRequest{
		PortfolioID: portfolioID, Currency: body.Currency, EventType: strings.ToUpper(strings.TrimSpace(body.EventType)),
		Amount: *body.Amount, EffectiveAt: effectiveAt, EffectiveSeq: body.EffectiveSeq, ExpectedVersion: body.ExpectedVersion,
		ActorUserID: meta.ActorUserID, IdempotencyKey: meta.IdempotencyKey, Reason: body.Reason, Evidence: body.Evidence,
		RefEventID: body.RefEventID, OperationCreatedAt: meta.OperationCreatedAt,
	})
	if err != nil {
		respondLedgerError(c, h.log, err, "cash: record event")
		return
	}
	c.JSON(writeStatus(res.Replayed, http.StatusCreated), res)
}

// ListSettlements：GET /settlements?status=。
func (h *CashLedgerHandler) ListSettlements(c *gin.Context) {
	portfolioID, ok := h.readPortfolio(c)
	if !ok {
		return
	}
	status := strings.ToUpper(strings.TrimSpace(c.Query("status")))
	switch status {
	case "", store.SettlementPending, store.SettlementSettled, store.SettlementCancelled:
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "status must be PENDING, SETTLED or CANCELLED", "code": store.LedgerCodeInvalid})
		return
	}
	rows, err := h.repo.ListSettlements(c.Request.Context(), portfolioID, status)
	if err != nil {
		respondLedgerError(c, h.log, err, "settlements: list")
		return
	}
	if rows == nil {
		rows = []store.TradeSettlement{}
	}
	c.JSON(http.StatusOK, gin.H{"settlements": rows, "total": len(rows)})
}

// ListGaps：GET /settlements/gaps。
func (h *CashLedgerHandler) ListGaps(c *gin.Context) {
	portfolioID, ok := h.readPortfolio(c)
	if !ok {
		return
	}
	rows, err := h.repo.ListSettlementGaps(c.Request.Context(), portfolioID)
	if err != nil {
		respondLedgerError(c, h.log, err, "settlements: gaps")
		return
	}
	if rows == nil {
		rows = []store.SettlementTrade{}
	}
	c.JSON(http.StatusOK, gin.H{"trades": rows, "total": len(rows)})
}

// ListOpeningCandidates：GET /settlements/opening-candidates?symbol=&from=YYYY-MM-DD。
func (h *CashLedgerHandler) ListOpeningCandidates(c *gin.Context) {
	portfolioID, ok := h.readPortfolio(c)
	if !ok {
		return
	}
	var from *time.Time
	if raw := strings.TrimSpace(c.Query("from")); raw != "" {
		d, err := time.ParseInLocation("2006-01-02", raw, taipeiLocation)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "from must be YYYY-MM-DD", "code": store.LedgerCodeInvalid})
			return
		}
		from = &d
	}
	res, err := h.repo.ListOpeningCandidates(c.Request.Context(), portfolioID, c.Query("symbol"), from)
	if err != nil {
		respondLedgerError(c, h.log, err, "settlements: opening candidates")
		return
	}
	c.JSON(http.StatusOK, res)
}

// taipeiLocation：日期篩選以台北日期解讀。
var taipeiLocation = time.FixedZone("Asia/Taipei", 8*3600)

// Confirm：POST /settlements/:id/confirm。
func (h *CashLedgerHandler) Confirm(c *gin.Context) {
	var body struct {
		ledgerMetaBody
		ExpectedVersion *int64 `json:"expected_version"`
		EffectiveAt     string `json:"effective_at"`
		EffectiveSeq    int    `json:"effective_seq"`
		Reason          string `json:"reason"`
		Evidence        string `json:"evidence"`
	}
	portfolioID, ok := h.bindLedgerWrite(c, &body, &body.ledgerMetaBody)
	if !ok {
		return
	}
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	meta, ok := body.parse(c)
	if !ok {
		return
	}
	if body.ExpectedVersion == nil {
		ledgerBadRequest(c, "expected_version is required")
		return
	}
	effectiveAt, ok := parseRequiredTime(c, "effective_at", body.EffectiveAt)
	if !ok {
		return
	}
	ctx, cancel := ledgerContext(c)
	defer cancel()
	res, err := h.repo.ConfirmSettlement(ctx, store.ConfirmSettlementRequest{
		PortfolioID: portfolioID, SettlementID: id, ExpectedVersion: *body.ExpectedVersion, EffectiveAt: effectiveAt,
		EffectiveSeq: body.EffectiveSeq, ActorUserID: meta.ActorUserID, IdempotencyKey: meta.IdempotencyKey,
		Reason: body.Reason, Evidence: body.Evidence, OperationCreatedAt: meta.OperationCreatedAt,
	})
	if err != nil {
		respondLedgerError(c, h.log, err, "settlements: confirm")
		return
	}
	c.JSON(http.StatusOK, res)
}

// Preview：GET /cash/preview?side=&shares=&price=&fee=&tax=&settle_date=。
func (h *CashLedgerHandler) Preview(c *gin.Context) {
	portfolioID, ok := h.readPortfolio(c)
	if !ok {
		return
	}
	parse := func(name string, required bool) (decimal.Decimal, bool) {
		raw := strings.TrimSpace(c.Query(name))
		if raw == "" && !required {
			return decimal.Zero, true
		}
		d, err := decimal.NewFromString(raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": name + " must be a decimal", "code": store.LedgerCodeInvalid})
			return decimal.Zero, false
		}
		return d, true
	}
	req := store.TradePreviewRequest{Currency: c.Query("currency"), Side: c.Query("side")}
	var ok1, ok2, ok3, ok4 bool
	if req.Shares, ok1 = parse("shares", true); !ok1 {
		return
	}
	if req.Price, ok2 = parse("price", true); !ok2 {
		return
	}
	if req.Fee, ok3 = parse("fee", false); !ok3 {
		return
	}
	if req.Tax, ok4 = parse("tax", false); !ok4 {
		return
	}
	if raw := strings.TrimSpace(c.Query("settle_date")); raw != "" {
		d, err := time.Parse("2006-01-02", raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "settle_date must be YYYY-MM-DD", "code": store.LedgerCodeInvalid})
			return
		}
		req.SettleDate = &d
	}
	res, err := h.repo.PreviewTrade(c.Request.Context(), portfolioID, req)
	if err != nil {
		var rej *store.LedgerRejectedError
		if code, _, ok := store.LedgerErrorCode(err); ok && code == store.LedgerCodeInvalid && !errors.As(err, &rej) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": code})
			return
		}
		respondLedgerError(c, h.log, err, "cash: preview")
		return
	}
	c.JSON(http.StatusOK, res)
}

// CreateSettlement：POST /trades/:event_id/settlement（缺口成交與期初待交割共用）。
func (h *CashLedgerHandler) CreateSettlement(c *gin.Context) {
	var body struct {
		ledgerMetaBody
		Currency           string `json:"currency"`
		ExpectedSettleDate string `json:"expected_settle_date"`
	}
	portfolioID, ok := h.bindLedgerWrite(c, &body, &body.ledgerMetaBody)
	if !ok {
		return
	}
	tradeID, ok := pathID(c, "event_id")
	if !ok {
		return
	}
	meta, ok := body.parse(c)
	if !ok {
		return
	}
	date, ok := parseOptionalDate(c, "expected_settle_date", body.ExpectedSettleDate)
	if !ok {
		return
	}
	if date == nil {
		ledgerBadRequest(c, "expected_settle_date is required")
		return
	}
	ctx, cancel := ledgerContext(c)
	defer cancel()
	res, err := h.repo.CreateSettlementForTrade(ctx, portfolioID, tradeID, store.TradeSettlementRequest{
		Currency: body.Currency, ExpectedSettleDate: *date, IdempotencyKey: meta.IdempotencyKey,
		ActorUserID: meta.ActorUserID, OperationCreatedAt: meta.OperationCreatedAt,
	})
	if err != nil {
		respondLedgerError(c, h.log, err, "trades: create settlement")
		return
	}
	c.JSON(writeStatus(res.Replayed, http.StatusCreated), res)
}

// Cancel：POST /trades/:event_id/cancel（撤銷未交割成交）。
func (h *CashLedgerHandler) Cancel(c *gin.Context) {
	var body struct {
		ledgerMetaBody
		Reason                    string `json:"reason"`
		ExpectedSettlementVersion int64  `json:"expected_settlement_version"`
	}
	portfolioID, ok := h.bindLedgerWrite(c, &body, &body.ledgerMetaBody)
	if !ok {
		return
	}
	tradeID, ok := pathID(c, "event_id")
	if !ok {
		return
	}
	meta, ok := body.parse(c)
	if !ok {
		return
	}
	ctx, cancel := ledgerContext(c)
	defer cancel()
	res, err := h.repo.CancelTrade(ctx, store.CancelTradeRequest{
		PortfolioID: portfolioID, TradeEventID: tradeID, Reason: body.Reason,
		ExpectedSettlementVersion: body.ExpectedSettlementVersion, ActorUserID: meta.ActorUserID,
		IdempotencyKey: meta.IdempotencyKey, OperationCreatedAt: meta.OperationCreatedAt,
	})
	if err != nil {
		respondLedgerError(c, h.log, err, "trades: cancel")
		return
	}
	c.JSON(http.StatusOK, res)
}
