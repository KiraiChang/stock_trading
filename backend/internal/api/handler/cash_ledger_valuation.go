package handler

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/trading/backend/internal/portfolio"
	"github.com/trading/backend/internal/store"
)

// T-098 7.3：GET /valuation（估值）。規格見 docs/plans/t098-portfolio-cash-ledger.md 7.3.1 與
// docs/api-reference.md「Cash Ledger API」。只讀：⛔ 不寫任何資料，錯誤⛔ 不帶 write_outcome。

// SetTradingDay 注入交易日判斷的來源（請求時才取，跟交易分析相同）。沒注入或回 nil 時，價格狀態是
// calendar_unconfirmed。
func (h *CashLedgerHandler) SetTradingDay(fn func() portfolio.DayJudge) { h.tradingDay = fn }

// SetClockForTest 替換「現在」（測試用；預設 time.Now）。
func (h *CashLedgerHandler) SetClockForTest(fn func() time.Time) { h.now = fn }

func (h *CashLedgerHandler) clock() time.Time {
	if h.now != nil {
		return h.now().UTC().Truncate(time.Microsecond)
	}
	return time.Now().UTC().Truncate(time.Microsecond)
}

func valuationBadRequest(c *gin.Context, msg string) {
	c.JSON(http.StatusBadRequest, gin.H{"error": msg, "code": store.LedgerCodeInvalid})
}

// Valuation：GET /valuation?portfolio_id=&currency=&as_of=&cash_event_bound=&position_event_bound=&settlement_bound=
// &dividend_bound=
//   - as_of：RFC3339，預設現在；晚於現在回 400（價格未知）。
//   - 四個上界要一起帶或都不帶（非負整數；T-098 7.4 加上 dividend_bound）；帶了就是重現先前的結果。
func (h *CashLedgerHandler) Valuation(c *gin.Context) {
	portfolioID, ok := h.readPortfolio(c)
	if !ok {
		return
	}
	now := h.clock()
	asOf := now
	if raw := strings.TrimSpace(c.Query("as_of")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			valuationBadRequest(c, "as_of must be RFC3339")
			return
		}
		asOf = t.UTC().Truncate(time.Microsecond)
		if asOf.After(now) {
			valuationBadRequest(c, "as_of must not be in the future")
			return
		}
	}
	bounds, ok := parseValuationBounds(c)
	if !ok {
		return
	}
	facts, err := h.repo.GetLedgerValuation(c.Request.Context(), store.LedgerValuationRequest{
		PortfolioID: portfolioID, Currency: c.Query("currency"), AsOf: asOf, Bounds: bounds,
	})
	if err != nil {
		// 只讀：輸入錯誤（例如幣別）回 INVALID、⛔ 不帶 write_outcome；其餘照帳務的錯誤契約（多半是 500）。
		if code, _, ok := store.LedgerErrorCode(err); ok && code == store.LedgerCodeInvalid {
			valuationBadRequest(c, err.Error())
			return
		}
		respondLedgerError(c, h.log, err, "cash: valuation")
		return
	}
	var judge portfolio.DayJudge
	if h.tradingDay != nil {
		judge = h.tradingDay()
	}
	md := portfolio.ComputeMarketDates(c.Request.Context(), judge, facts.AsOf)
	c.JSON(http.StatusOK, portfolio.ComposeValuation(facts, md))
}

func parseValuationBounds(c *gin.Context) (*store.ValuationBounds, bool) {
	names := []string{"cash_event_bound", "position_event_bound", "settlement_bound", "dividend_bound"}
	var values [4]uint64
	given := 0
	for i, name := range names {
		raw := strings.TrimSpace(c.Query(name))
		if raw == "" {
			continue
		}
		v, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || v > uint64(1<<62) {
			valuationBadRequest(c, name+" must be a non-negative integer")
			return nil, false
		}
		values[i] = v
		given++
	}
	switch given {
	case 0:
		return nil, true
	case len(names):
		return &store.ValuationBounds{CashEventID: values[0], PositionEventID: values[1], SettlementID: values[2],
			DividendID: values[3]}, true
	default:
		valuationBadRequest(c, "cash_event_bound, position_event_bound, settlement_bound and dividend_bound must be given together")
		return nil, false
	}
}
