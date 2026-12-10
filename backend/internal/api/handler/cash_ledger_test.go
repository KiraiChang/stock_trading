package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"

	"github.com/trading/backend/internal/config"
	"github.com/trading/backend/internal/database"
	"github.com/trading/backend/internal/portfolio"
	"github.com/trading/backend/internal/store"
)

// T-098 7.2：帳務 API 的狀態碼、錯誤 code、write_outcome（逐端點照計畫書的表）、權限隔離與重送。
// 用真的 SQLite store（每個測試一個暫存 DB），權限用 stub。

type accessStub struct {
	store.PortfolioRepo
	read, write map[uint64]bool
}

func (a accessStub) CanAccess(_ context.Context, _ uint64, pid uint64, write bool) (bool, error) {
	if write {
		return a.write[pid], nil
	}
	return a.read[pid] || a.write[pid], nil
}

type ledgerAPI struct {
	t      *testing.T
	router *gin.Engine
	db     *sqlx.DB
	now    time.Time
	cutoff time.Time
}

func newLedgerAPI(t *testing.T, withUser bool) *ledgerAPI {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := store.NewDB(config.DatabaseConfig{Driver: "sqlite", DSN: t.TempDir() + "/ledger.db"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.RunMigrations(context.Background(), db, "sqlite", zap.NewNop()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{1, 2, 3, 4} {
		if _, err := db.Exec(`INSERT INTO portfolios(id, tenant_id, name, owner_type, owner_id, is_default)
			VALUES(?, 1, ?, 'TENANT', 1, 0)`, id, fmt.Sprintf("p%d", id)); err != nil {
			t.Fatal(err)
		}
	}
	access := accessStub{read: map[uint64]bool{2: true}, write: map[uint64]bool{1: true, 4: true}}
	ledger := store.NewCashLedgerRepo(db)
	ph := NewPositionHandler(store.NewPositionRepo(db), ledger, access, zap.NewNop())
	lh := NewCashLedgerHandler(ledger, access, zap.NewNop())
	lh.SetTradingDay(func() portfolio.DayJudge { return planJudgeStub{} })
	r := gin.New()
	if withUser {
		r.Use(func(c *gin.Context) { c.Set("user_id", uint64(7)) })
	}
	r.GET("/positions/:symbol/transactions", ph.ListTransactions)
	r.POST("/positions/:symbol/transactions", ph.AddTransaction)
	r.POST("/positions/:symbol/adjustments", ph.Adjust)
	registerLedgerRoutes(r, lh)
	now := time.Now().UTC().Truncate(time.Second)
	return &ledgerAPI{t: t, router: r, db: db, now: now, cutoff: now.Add(-48 * time.Hour)}
}

func registerLedgerRoutes(r *gin.Engine, lh *CashLedgerHandler) {
	r.GET("/cash/account", lh.GetAccount)
	r.POST("/cash/account", lh.OpenAccount)
	r.GET("/cash/events", lh.ListEvents)
	r.POST("/cash/events", lh.RecordEvent)
	r.GET("/cash/preview", lh.Preview)
	r.GET("/settlements", lh.ListSettlements)
	r.GET("/settlements/gaps", lh.ListGaps)
	r.GET("/settlements/opening-candidates", lh.ListOpeningCandidates)
	r.POST("/settlements/:id/confirm", lh.Confirm)
	r.POST("/trades/:event_id/settlement", lh.CreateSettlement)
	r.POST("/trades/:event_id/cancel", lh.Cancel)
	r.GET("/valuation", lh.Valuation)
	r.GET("/dividends", lh.ListDividends)
	r.POST("/dividends", lh.CreateDividend)
	r.POST("/dividends/:id/receive", lh.ReceiveDividend)
	r.POST("/dividends/:id/cancel", lh.CancelDividend)
}

func (a *ledgerAPI) ts(d time.Duration) string { return a.cutoff.Add(d).Format(time.RFC3339) }

// body 組出帳務寫入的 body：portfolio 1、這把鍵、operation_created_at=現在，再加上 extra。
func (a *ledgerAPI) body(key string, extra map[string]any) map[string]any {
	b := map[string]any{"portfolio_id": 1, "idempotency_key": key, "operation_created_at": a.now.Format(time.RFC3339)}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func serve(t *testing.T, r *gin.Engine, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	out := map[string]any{}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s：回應不是 JSON：%s", method, path, rec.Body.String())
		}
	}
	return rec.Code, out
}

func (a *ledgerAPI) do(method, path string, body any) (int, map[string]any) {
	a.t.Helper()
	return serve(a.t, a.router, method, path, body)
}

// expect 檢查狀態碼、code 與 write_outcome（notWritten=false 代表⛔ 不能帶）。
func (a *ledgerAPI) expect(name string, status int, out map[string]any, wantStatus int, code string, notWritten bool) {
	a.t.Helper()
	if status != wantStatus {
		a.t.Fatalf("%s：狀態 %d，要 %d：%v", name, status, wantStatus, out)
	}
	if code != "" && out["code"] != code {
		a.t.Fatalf("%s：code %v，要 %s：%v", name, out["code"], code, out)
	}
	_, has := out["write_outcome"]
	if notWritten && out["write_outcome"] != "not_written" {
		a.t.Fatalf("%s：要帶 write_outcome=not_written：%v", name, out)
	}
	if !notWritten && has {
		a.t.Fatalf("%s：⛔ 不能帶 write_outcome：%v", name, out)
	}
}

func idOf(t *testing.T, v any) uint64 {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("不是物件：%v", v)
	}
	f, ok := m["id"].(float64)
	if !ok {
		t.Fatalf("沒有 id：%v", m)
	}
	return uint64(f)
}

func TestLedgerAPIFlowAndWriteOutcome(t *testing.T) {
	a := newLedgerAPI(t, true)
	today := a.now.Format("2006-01-02")

	// 未開帳：GET 回 initialized=false（200）
	st, out := a.do("GET", "/cash/account?portfolio_id=1", nil)
	if st != 200 || out["initialized"] != false {
		t.Fatalf("未開帳：%d %v", st, out)
	}
	// 入金：未開帳 → CASH_ACCOUNT_NOT_INITIALIZED（帶 not_written）
	st, out = a.do("POST", "/cash/events", a.body("d0", map[string]any{"event_type": "DEPOSIT", "amount": "1", "effective_at": a.ts(time.Hour)}))
	a.expect("未開帳入金", st, out, 409, store.LedgerCodeAccountMissing, true)

	// 開帳與重送
	open := a.body("open-1", map[string]any{"amount": "100", "effective_at": a.ts(0), "reason": "對帳單"})
	st, out = a.do("POST", "/cash/account", open)
	if st != 201 || out["replayed"] != false || out["settlement_gaps"] == nil {
		t.Fatalf("開帳：%d %v", st, out)
	}
	st, out = a.do("POST", "/cash/account", open)
	if st != 200 || out["replayed"] != true {
		t.Fatalf("開帳重送：%d %v", st, out)
	}
	st, out = a.do("POST", "/cash/account", a.body("open-2", map[string]any{"amount": "1", "effective_at": a.ts(0)}))
	a.expect("重複開帳", st, out, 409, store.LedgerCodeAccountExists, true)
	st, out = a.do("GET", "/cash/account?portfolio_id=1", nil)
	if st != 200 || out["initialized"] != true || out["account"].(map[string]any)["balance"] != "100" {
		t.Fatalf("開帳後：%d %v", st, out)
	}

	// 成交：切點之後⛔ 沒給預計交割日 → SETTLEMENT_REQUIRED
	trade := func(key string, shares string, version int, date string) (int, map[string]any) {
		extra := map[string]any{"event_type": "BUY", "shares": shares, "price": "100", "fee": "0",
			"expected_version": version, "occurred_at": a.ts(time.Hour)}
		if date != "" {
			extra["expected_settle_date"] = date
		}
		return a.do("POST", "/positions/2330/transactions", a.body(key, extra))
	}
	st, out = trade("t1", "1", 0, "")
	a.expect("缺預計交割日", st, out, 422, store.LedgerCodeSettlementRequired, true)
	st, out = trade("t2", "1", 0, today)
	if st != 201 || out["settlement"] == nil || out["replayed"] != false {
		t.Fatalf("成交：%d %v", st, out)
	}
	t2Trade, t2Settle := idOf(t, out["event"]), out["settlement"].(map[string]any)
	st, out = trade("t2", "1", 0, today)
	if st != 200 || out["replayed"] != true || idOf(t, out["event"]) != t2Trade {
		t.Fatalf("成交重送：%d %v", st, out)
	}
	st, out = trade("t2", "2", 0, today)
	a.expect("成交同鍵異內容", st, out, 409, store.LedgerCodeIdempotencyConflict, false)
	st, out = trade("t-ver", "1", 0, today)
	a.expect("成交版本衝突", st, out, 409, store.LedgerCodeVersionConflict, true)
	st, out = trade("t3", "10", 1, today)
	if st != 201 {
		t.Fatalf("大額成交：%d %v", st, out)
	}
	t3Trade, t3Settle := idOf(t, out["event"]), idOf(t, out["settlement"])

	// 交割確認：不足（細節＋not_written）→ 同鍵重送同樣的拒絕
	confirm := func(id uint64, key string, version int, at time.Duration) (int, map[string]any) {
		return a.do("POST", fmt.Sprintf("/settlements/%d/confirm", id), a.body(key, map[string]any{
			"expected_version": version, "effective_at": a.ts(at)}))
	}
	st, out = confirm(t3Settle, "c1", 1, 2*time.Hour)
	a.expect("交割不足", st, out, 422, store.LedgerCodeCashInsufficient, true)
	details := out["details"].(map[string]any)
	if details["shortfall"] != "900" || details["currency"] != "TWD" || details["earliest_at"] != a.ts(2*time.Hour) {
		t.Fatalf("不足的細節：%v", details)
	}
	st, out2 := confirm(t3Settle, "c1", 1, 2*time.Hour)
	a.expect("交割不足重送", st, out2, 422, store.LedgerCodeCashInsufficient, true)
	if fmt.Sprint(out2["details"]) != fmt.Sprint(out["details"]) {
		t.Fatalf("重送要回同樣的拒絕：%v vs %v", out2["details"], out["details"])
	}
	st, out = confirm(99999, "c2", 1, 2*time.Hour)
	a.expect("交割確認查無", st, out, 404, store.LedgerCodeNotFound, true)

	// 入金後換新鍵確認成功；重送 200；換鍵異內容 → 已交割
	st, out = a.do("POST", "/cash/events", a.body("d1", map[string]any{"event_type": "DEPOSIT", "amount": "1000", "effective_at": a.ts(90 * time.Minute)}))
	if st != 201 {
		t.Fatalf("入金：%d %v", st, out)
	}
	st, out = confirm(t3Settle, "c3", 1, 2*time.Hour)
	if st != 200 || out["replayed"] != false {
		t.Fatalf("交割：%d %v", st, out)
	}
	st, out = confirm(t3Settle, "c3", 1, 2*time.Hour)
	if st != 200 || out["replayed"] != true {
		t.Fatalf("交割重送：%d %v", st, out)
	}
	st, out = confirm(t3Settle, "c4", 1, 3*time.Hour)
	a.expect("已交割", st, out, 409, store.LedgerCodeNotPending, true)
	st, out = confirm(idOf(t, t2Settle), "c5", 5, 2*time.Hour)
	a.expect("交割版本衝突", st, out, 409, store.LedgerCodeVersionConflict, true)

	// 撤銷
	cancel := func(trade uint64, key string, version int) (int, map[string]any) {
		return a.do("POST", fmt.Sprintf("/trades/%d/cancel", trade), a.body(key, map[string]any{
			"reason": "錯登", "expected_settlement_version": version}))
	}
	st, out = cancel(t3Trade, "x1", 2)
	a.expect("撤銷已交割", st, out, 409, store.LedgerCodeNotPending, true)
	st, out = cancel(t2Trade, "x2", 9)
	a.expect("撤銷版本衝突", st, out, 409, store.LedgerCodeVersionConflict, true)
	st, out = cancel(99999, "x3", 1)
	a.expect("撤銷查無", st, out, 404, store.LedgerCodeNotFound, true)

	// 入出金的拒絕
	st, out = a.do("POST", "/cash/events", a.body("w1", map[string]any{"event_type": "WITHDRAWAL", "amount": "5000", "effective_at": a.ts(3 * time.Hour)}))
	a.expect("出金不足", st, out, 422, store.LedgerCodeCashInsufficient, true)
	if st, out = a.do("POST", "/cash/events", a.body("d2", map[string]any{"event_type": "DEPOSIT", "amount": "10", "effective_at": a.ts(4 * time.Hour)})); st != 201 {
		t.Fatalf("入金：%d %v", st, out)
	}
	st, out = a.do("POST", "/cash/events", a.body("w2", map[string]any{"event_type": "WITHDRAWAL", "amount": "105", "effective_at": a.ts(4 * time.Hour)}))
	a.expect("同時次序不明", st, out, 422, store.LedgerCodeOrderAmbiguous, true)
	if out["details"].(map[string]any)["effective_at"] != a.ts(4*time.Hour) {
		t.Fatalf("次序不明的細節：%v", out["details"])
	}
	st, out = a.do("POST", "/cash/events", a.body("w3", map[string]any{"event_type": "WITHDRAWAL", "amount": "1", "effective_at": a.ts(5 * time.Hour), "expected_version": 1}))
	a.expect("現金帳版本衝突", st, out, 409, store.LedgerCodeVersionConflict, true)

	// 補建
	st, out = a.do("POST", fmt.Sprintf("/trades/%d/settlement", t3Trade), a.body("g1", map[string]any{"expected_settle_date": today}))
	a.expect("已有待交割", st, out, 409, store.LedgerCodeSettlementExists, true)
	if out["details"].(map[string]any)["settlement_id"] != float64(t3Settle) {
		t.Fatalf("SETTLEMENT_EXISTS 要帶既有那一列：%v", out)
	}
	st, out = a.do("POST", "/trades/99999/settlement", a.body("g2", map[string]any{"expected_settle_date": today}))
	a.expect("補建查無", st, out, 404, store.LedgerCodeNotFound, true)

	// 操作時間：過期與時鐘超前（都帶 not_written）
	old := a.body("e1", map[string]any{"event_type": "DEPOSIT", "amount": "1", "effective_at": a.ts(time.Hour)})
	old["operation_created_at"] = a.now.Add(-400 * 24 * time.Hour).Format(time.RFC3339)
	st, out = a.do("POST", "/cash/events", old)
	a.expect("過期", st, out, 409, store.LedgerCodeOperationExpired, true)
	ahead := a.body("e2", map[string]any{"event_type": "DEPOSIT", "amount": "1", "effective_at": a.ts(time.Hour)})
	ahead["operation_created_at"] = a.now.Add(49 * time.Hour).Format(time.RFC3339)
	st, out = a.do("POST", "/cash/events", ahead)
	a.expect("時鐘超前", st, out, 400, store.LedgerCodeInvalid, true)

	// 撤銷成功、交易流水帶撤銷時間與理由
	st, out = cancel(t2Trade, "x4", int(t2Settle["version"].(float64)))
	if st != 200 || out["replayed"] != false {
		t.Fatalf("撤銷：%d %v", st, out)
	}
	st, out = a.do("GET", "/positions/2330/transactions?portfolio_id=1", nil)
	found := false
	for _, row := range out["transactions"].([]any) {
		m := row.(map[string]any)
		if uint64(m["id"].(float64)) == t2Trade {
			found = m["cancel_reason"] == "錯登" && m["cancelled_at"] != nil
		}
	}
	if st != 200 || !found {
		t.Fatalf("交易流水要帶撤銷時間與理由：%d %v", st, out)
	}

	// 讀取
	st, out = a.do("GET", "/settlements?portfolio_id=1", nil)
	if st != 200 || out["total"] != float64(2) {
		t.Fatalf("待交割清單：%d %v", st, out)
	}
	if row := out["settlements"].([]any)[0].(map[string]any); row["trade"] == nil {
		t.Fatalf("待交割要附原成交：%v", row)
	}
	if st, out = a.do("GET", "/settlements?portfolio_id=1&status=bogus", nil); st != 400 {
		t.Fatalf("狀態篩選錯誤：%d %v", st, out)
	}
	if st, out = a.do("GET", "/cash/events?portfolio_id=1", nil); st != 200 || out["total"] != float64(4) {
		t.Fatalf("現金明細：%d %v", st, out)
	}
	if st, out = a.do("GET", "/cash/preview?portfolio_id=1&side=BUY&shares=1&price=10&settle_date="+today, nil); st != 200 ||
		out["initialized"] != true || out["this_payable"] != "10" {
		t.Fatalf("試算：%d %v", st, out)
	}
	if st, out = a.do("GET", "/cash/preview?portfolio_id=1&side=HOLD&shares=1&price=10", nil); st != 400 || out["write_outcome"] != nil {
		t.Fatalf("試算格式錯誤（唯讀、⛔ 不帶 write_outcome）：%d %v", st, out)
	}
	if st, out = a.do("GET", "/settlements/gaps?portfolio_id=1", nil); st != 200 || out["total"] != float64(0) {
		t.Fatalf("缺口：%d %v", st, out)
	}
	if st, out = a.do("GET", "/settlements/opening-candidates?portfolio_id=1", nil); st != 200 || out["initialized"] != true {
		t.Fatalf("期初候選：%d %v", st, out)
	}
}

// 冪等鍵必填、純內容格式錯誤（帶 not_written、⛔ 不登記）。
func TestLedgerAPIRequiresKeyAndCreatedAt(t *testing.T) {
	a := newLedgerAPI(t, true)
	writes := []struct{ path, name string }{
		{"/positions/2330/transactions", "成交"}, {"/positions/2330/adjustments", "ADJUSTMENT"},
		{"/cash/account", "開帳"}, {"/cash/events", "入出金"}, {"/settlements/1/confirm", "交割確認"},
		{"/trades/1/settlement", "補建"}, {"/trades/1/cancel", "撤銷"},
	}
	for _, w := range writes {
		b := map[string]any{"portfolio_id": 1, "operation_created_at": a.now.Format(time.RFC3339)}
		st, out := a.do("POST", w.path, b)
		a.expect(w.name+"缺鍵", st, out, 400, store.LedgerCodeInvalid, true)
		b = map[string]any{"portfolio_id": 1, "idempotency_key": "k"}
		st, out = a.do("POST", w.path, b)
		a.expect(w.name+"缺建立時間", st, out, 400, store.LedgerCodeInvalid, true)
	}
	st, out := a.do("POST", "/positions/2330/transactions", a.body("no-time", map[string]any{"event_type": "BUY", "shares": "1", "price": "1"}))
	a.expect("成交缺時間", st, out, 400, store.LedgerCodeInvalid, true)
	var n int
	if err := a.db.Get(&n, `SELECT COUNT(*) FROM ledger_requests`); err != nil || n != 0 {
		t.Fatalf("純內容錯誤⛔ 不登記：%d %v", n, err)
	}
}

// 權限隔離：唯讀可讀不可寫（403 ⛔ 不帶 write_outcome）；無權不可讀；未登入 401；未開帳的成交照舊。
func TestLedgerAPIPermissions(t *testing.T) {
	a := newLedgerAPI(t, true)
	if st, out := a.do("GET", "/cash/account?portfolio_id=2", nil); st != 200 || out["initialized"] != false {
		t.Fatalf("唯讀可讀：%d %v", st, out)
	}
	b := a.body("k", map[string]any{"event_type": "DEPOSIT", "amount": "1", "effective_at": a.ts(0)})
	b["portfolio_id"] = 2
	st, out := a.do("POST", "/cash/events", b)
	a.expect("唯讀寫入", st, out, 403, "", false)
	if st, _ := a.do("GET", "/settlements?portfolio_id=3", nil); st != 403 {
		t.Fatalf("無權不可讀：%d", st)
	}
	// 未開帳的 portfolio 4：成交照舊只寫持股（不需預計交割日）
	b = a.body("t", map[string]any{"event_type": "BUY", "shares": "1", "price": "1", "occurred_at": a.ts(0)})
	b["portfolio_id"] = 4
	if st, out := a.do("POST", "/positions/2330/transactions", b); st != 201 || out["settlement"] != nil {
		t.Fatalf("未開帳成交：%d %v", st, out)
	}

	noUser := newLedgerAPI(t, false)
	st, out = noUser.do("POST", "/cash/events", noUser.body("k", map[string]any{"event_type": "DEPOSIT", "amount": "1", "effective_at": noUser.ts(0)}))
	noUser.expect("未登入", st, out, 401, "", false)
}

// cashLedgerStub：只實作 RecordCashEvent，回固定錯誤（驗證 500 與 503 ⛔ 不帶 write_outcome）。
type cashLedgerStub struct {
	store.CashLedgerRepo
	err error
}

func (s cashLedgerStub) RecordCashEvent(context.Context, store.CashEventRequest) (*store.CashLedgerResult, error) {
	return nil, s.err
}

func TestLedgerAPIServerErrorsAreUnconfirmed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{errors.New("driver: connection reset secret"), 500, ""},
		{fmt.Errorf("%w: SQLSTATE 55P03 secret", store.ErrLedgerBusy), 503, store.LedgerCodeBusy},
		{context.DeadlineExceeded, 503, store.LedgerCodeBusy},
	} {
		r := gin.New()
		registerLedgerRoutes(r, NewCashLedgerHandler(cashLedgerStub{err: tc.err}, nil, zap.NewNop()))
		body := map[string]any{"portfolio_id": 1, "idempotency_key": "k", "operation_created_at": time.Now().UTC().Format(time.RFC3339),
			"event_type": "DEPOSIT", "amount": "1", "effective_at": time.Now().UTC().Format(time.RFC3339)}
		st, out := serve(t, r, "POST", "/cash/events", body)
		if st != tc.status || (tc.code != "" && out["code"] != tc.code) || out["write_outcome"] != nil ||
			bytes.Contains([]byte(fmt.Sprint(out)), []byte("secret")) {
			t.Fatalf("%v：%d %v", tc.err, st, out)
		}
	}
}
