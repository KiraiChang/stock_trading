package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"github.com/trading/backend/internal/store"
)

// T-098 7.4：人工現金股利的 API。規格見 docs/plans/t098-portfolio-cash-ledger.md 7.4.1 與
// docs/api-reference.md。寫入照 7.2 的錯誤契約（cash_ledger.go）。

// dividendReceiptBody：入帳的內容（確認入帳，或登錄時同時入帳）。
type dividendReceiptBody struct {
	Amount       *decimal.Decimal `json:"amount"`
	EffectiveAt  string           `json:"effective_at"`
	EffectiveSeq int              `json:"effective_seq"`
}

func (b dividendReceiptBody) parse(c *gin.Context, prefix string) (store.DividendReceipt, bool) {
	if b.Amount == nil {
		ledgerBadRequest(c, prefix+"amount is required")
		return store.DividendReceipt{}, false
	}
	at, ok := parseRequiredTime(c, prefix+"effective_at", b.EffectiveAt)
	if !ok {
		return store.DividendReceipt{}, false
	}
	return store.DividendReceipt{Amount: *b.Amount, EffectiveAt: at, EffectiveSeq: b.EffectiveSeq}, true
}

// ListDividends：GET /dividends?status=PENDING|RECEIVED|CANCELLED。
func (h *CashLedgerHandler) ListDividends(c *gin.Context) {
	portfolioID, ok := h.readPortfolio(c)
	if !ok {
		return
	}
	status := strings.ToUpper(strings.TrimSpace(c.Query("status")))
	switch status {
	case "", store.DividendStatusPending, store.DividendStatusReceived, store.DividendStatusCancelled:
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "status must be PENDING, RECEIVED or CANCELLED", "code": store.LedgerCodeInvalid})
		return
	}
	rows, err := h.repo.ListDividends(c.Request.Context(), portfolioID, status)
	if err != nil {
		respondLedgerError(c, h.log, err, "dividends: list")
		return
	}
	if rows == nil {
		rows = []store.Dividend{}
	}
	c.JSON(http.StatusOK, gin.H{"dividends": rows, "total": len(rows)})
}

// CreateDividend：POST /dividends（登錄股利權利；帶 received 時同時入帳）。
func (h *CashLedgerHandler) CreateDividend(c *gin.Context) {
	var body struct {
		ledgerMetaBody
		Currency        string               `json:"currency"`
		Symbol          string               `json:"symbol"`
		ExDate          string               `json:"ex_date"`
		ExpectedPayDate string               `json:"expected_pay_date"`
		ExpectedAmount  *decimal.Decimal     `json:"expected_amount"`
		GrossAmount     *decimal.Decimal     `json:"gross_amount"`
		DeductionNote   string               `json:"deduction_note"`
		Reason          string               `json:"reason"`
		Evidence        string               `json:"evidence"`
		Received        *dividendReceiptBody `json:"received"`
	}
	portfolioID, ok := h.bindLedgerWrite(c, &body, &body.ledgerMetaBody)
	if !ok {
		return
	}
	meta, ok := body.parse(c)
	if !ok {
		return
	}
	exDate, ok := parseOptionalDate(c, "ex_date", body.ExDate)
	if !ok {
		return
	}
	if exDate == nil {
		ledgerBadRequest(c, "ex_date is required")
		return
	}
	payDate, ok := parseOptionalDate(c, "expected_pay_date", body.ExpectedPayDate)
	if !ok {
		return
	}
	req := store.CreateDividendRequest{
		PortfolioID: portfolioID, Currency: body.Currency, Symbol: body.Symbol, ExDate: *exDate, ExpectedPayDate: payDate,
		ExpectedAmount: body.ExpectedAmount, GrossAmount: body.GrossAmount, DeductionNote: body.DeductionNote,
		Reason: body.Reason, Evidence: body.Evidence, ActorUserID: meta.ActorUserID, IdempotencyKey: meta.IdempotencyKey,
		OperationCreatedAt: meta.OperationCreatedAt,
	}
	if body.Received != nil {
		rc, ok := body.Received.parse(c, "received.")
		if !ok {
			return
		}
		req.Received = &rc
	} else {
		if payDate == nil {
			ledgerBadRequest(c, "expected_pay_date is required")
			return
		}
		if body.ExpectedAmount == nil {
			ledgerBadRequest(c, "expected_amount is required")
			return
		}
	}
	ctx, cancel := ledgerContext(c)
	defer cancel()
	res, err := h.repo.CreateDividend(ctx, req)
	if err != nil {
		respondLedgerError(c, h.log, err, "dividends: create")
		return
	}
	c.JSON(writeStatus(res.Replayed, http.StatusCreated), res)
}

// ReceiveDividend：POST /dividends/:id/receive（確認入帳）。
func (h *CashLedgerHandler) ReceiveDividend(c *gin.Context) {
	var body struct {
		ledgerMetaBody
		dividendReceiptBody
		Reason   string `json:"reason"`
		Evidence string `json:"evidence"`
	}
	portfolioID, ok := h.bindLedgerWrite(c, &body, &body.ledgerMetaBody)
	if !ok {
		return
	}
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	meta, ok := body.ledgerMetaBody.parse(c)
	if !ok {
		return
	}
	rc, ok := body.dividendReceiptBody.parse(c, "")
	if !ok {
		return
	}
	ctx, cancel := ledgerContext(c)
	defer cancel()
	res, err := h.repo.ReceiveDividend(ctx, store.ReceiveDividendRequest{
		PortfolioID: portfolioID, DividendID: id, DividendReceipt: rc, Reason: body.Reason, Evidence: body.Evidence,
		ActorUserID: meta.ActorUserID, IdempotencyKey: meta.IdempotencyKey, OperationCreatedAt: meta.OperationCreatedAt,
	})
	if err != nil {
		respondLedgerError(c, h.log, err, "dividends: receive")
		return
	}
	c.JSON(http.StatusOK, res)
}

// CancelDividend：POST /dividends/:id/cancel（撤銷待入帳的權利）。
func (h *CashLedgerHandler) CancelDividend(c *gin.Context) {
	var body struct {
		ledgerMetaBody
		Reason string `json:"reason"`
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
	ctx, cancel := ledgerContext(c)
	defer cancel()
	res, err := h.repo.CancelDividend(ctx, store.CancelDividendRequest{
		PortfolioID: portfolioID, DividendID: id, Reason: body.Reason, ActorUserID: meta.ActorUserID,
		IdempotencyKey: meta.IdempotencyKey, OperationCreatedAt: meta.OperationCreatedAt,
	})
	if err != nil {
		respondLedgerError(c, h.log, err, "dividends: cancel")
		return
	}
	c.JSON(http.StatusOK, res)
}
