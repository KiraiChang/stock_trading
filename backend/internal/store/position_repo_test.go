package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"github.com/trading/backend/internal/config"
	"github.com/trading/backend/internal/database"
)

func newTestPositionRepo(t *testing.T) PositionRepo {
	t.Helper()
	return NewPositionRepo(newLedgerTestDB(t))
}

// newLedgerTestDB 預設是 SQLite 暫存檔。設了 STORE_PG_DSN（只由 scripts/test-cash-ledger-pg.sh 設定，
// 指向拋棄式 postgres，⛔ 不指向 dev 或 live）時，每個測試建一個新的 database 跑 postgres migration，
// 讓持股帳與現金帳的同一批測試也在 PostgreSQL 跑。
func newLedgerTestDB(t *testing.T) *sqlx.DB {
	t.Helper()
	ctx := context.Background()
	if dsn := os.Getenv("STORE_PG_DSN"); dsn != "" {
		admin, err := sqlx.Connect("pgx", dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer admin.Close()
		name := fmt.Sprintf("t098_%d", pgTestDBSeq.Add(1))
		if _, err := admin.ExecContext(ctx, "DROP DATABASE IF EXISTS "+name); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+name); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		u.Path = "/" + name
		db, err := NewDB(config.DatabaseConfig{Driver: "postgres", DSN: u.String()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		if err := database.RunMigrations(ctx, db, "postgres", zap.NewNop()); err != nil {
			t.Fatal(err)
		}
		return db
	}
	tmp, err := os.CreateTemp("", "position-test-*.db")
	if err != nil {
		t.Fatal(err)
	}
	tmp.Close()
	t.Cleanup(func() { os.Remove(tmp.Name()) })
	db, err := NewDB(config.DatabaseConfig{Driver: "sqlite", DSN: tmp.Name()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.RunMigrations(ctx, db, "sqlite", zap.NewNop()); err != nil {
		t.Fatal(err)
	}
	return db
}

var pgTestDBSeq atomic.Int64

func mustDec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func nullDec(s string) decimal.NullDecimal { return decimal.NewNullDecimal(mustDec(s)) }

func createTestPortfolio(t *testing.T, repo PositionRepo, id uint64) uint64 {
	t.Helper()
	sqlRepo := repo.(*positionRepo)
	if _, err := sqlRepo.db.Exec(sqlRepo.db.Rebind(`
		INSERT INTO portfolios(id, tenant_id, name, owner_type, owner_id, is_default)
		VALUES(?, 1, ?, 'TENANT', 1, ?)
	`), id, fmt.Sprintf("Test Portfolio %d", id), false); err != nil {
		t.Fatal(err)
	}
	return id
}

var testKeySeq atomic.Int64

// nextTestKey 產生測試用的冪等鍵（7.2 起所有帳務寫入都要帶鍵）。
func nextTestKey() string { return fmt.Sprintf("k-%d", testKeySeq.Add(1)) }

// applyEvent：測試用，照 7.2 的帳務寫入登錄一筆持股事件（每次新鍵、操作時間是現在）。
func applyEvent(repo PositionRepo, ctx context.Context, portfolioID uint64, event *PositionTransaction, version int64) (*Position, error) {
	res, err := repo.(*positionRepo).ApplyTrade(ctx, portfolioID, event, version,
		TradeRequest{IdempotencyKey: nextTestKey(), OperationCreatedAt: time.Now()})
	if err != nil {
		return nil, err
	}
	return res.Position, nil
}

func TestPositionRepoAVGEventsAndAdjustment(t *testing.T) {
	repo := newTestPositionRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	portfolioID := createTestPortfolio(t, repo, 1)

	p, err := applyEvent(repo, ctx, portfolioID, &PositionTransaction{
		Symbol: "2330", EventType: PositionEventBuy, OccurredAt: now,
		Shares: nullDec("100"), Price: nullDec("10"), Fee: mustDec("10"),
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Shares.Equal(mustDec("100")) || !p.AvgCost.Equal(mustDec("10.1")) || p.Version != 1 {
		t.Fatalf("unexpected first BUY: %+v", p)
	}
	p, err = applyEvent(repo, ctx, portfolioID, &PositionTransaction{
		Symbol: "2330", EventType: PositionEventBuy, OccurredAt: now.Add(time.Minute),
		Shares: nullDec("100"), Price: nullDec("20"),
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !p.AvgCost.Equal(mustDec("15.05")) {
		t.Fatalf("unexpected AVG: %+v", p)
	}
	p, err = applyEvent(repo, ctx, portfolioID, &PositionTransaction{
		Symbol: "2330", EventType: PositionEventSell, OccurredAt: now.Add(2 * time.Minute),
		Shares: nullDec("50"), Price: nullDec("30"), Fee: mustDec("5"), Tax: mustDec("2"),
	}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Shares.Equal(mustDec("150")) || !p.RealizedPnL.Equal(mustDec("740.5")) || !p.AvgCost.Equal(mustDec("15.05")) {
		t.Fatalf("unexpected SELL: %+v", p)
	}
	p, err = applyEvent(repo, ctx, portfolioID, &PositionTransaction{
		Symbol: "2330", EventType: PositionEventAdjustment, OccurredAt: now.Add(3 * time.Minute),
		TargetShares: nullDec("120"), TargetAvgCost: nullDec("16"), Note: "broker reconciliation",
	}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Shares.Equal(mustDec("120")) || !p.AvgCost.Equal(mustDec("16")) || p.Version != 4 {
		t.Fatalf("unexpected ADJUSTMENT: %+v", p)
	}
	if !p.RealizedPnL.Equal(mustDec("740.5")) {
		t.Fatalf("ADJUSTMENT must not invent cash flow or change realized PnL: %+v", p)
	}
	if _, err := applyEvent(repo, ctx, portfolioID, &PositionTransaction{
		Symbol: "2330", EventType: PositionEventSell, OccurredAt: now,
		Shares: nullDec("121"), Price: nullDec("20"),
	}, 4); !errors.Is(err, ErrPositionInvalidEvent) {
		t.Fatalf("expected invalid-event oversell rejection, got %v", err)
	}
	if _, err := applyEvent(repo, ctx, portfolioID, &PositionTransaction{
		Symbol: "2330", EventType: PositionEventBuy, OccurredAt: now,
		Shares: nullDec("1"), Price: nullDec("20"),
	}, 2); !errors.Is(err, ErrPositionVersionConflict) {
		t.Fatalf("expected version conflict, got %v", err)
	}
}

func TestPositionRepoScopesSameSymbolByPortfolio(t *testing.T) {
	repo := newTestPositionRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	createTestPortfolio(t, repo, 1)
	createTestPortfolio(t, repo, 2)

	first, err := applyEvent(repo, ctx, 1, &PositionTransaction{
		Symbol: "2330", EventType: PositionEventBuy, OccurredAt: now,
		Shares: nullDec("100"), Price: nullDec("10"),
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := applyEvent(repo, ctx, 2, &PositionTransaction{
		Symbol: "2330", EventType: PositionEventBuy, OccurredAt: now,
		Shares: nullDec("50"), Price: nullDec("20"),
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if first.PortfolioID != 1 || !first.Shares.Equal(mustDec("100")) || !first.AvgCost.Equal(mustDec("10")) {
		t.Fatalf("unexpected first scoped position: %+v", first)
	}
	if second.PortfolioID != 2 || !second.Shares.Equal(mustDec("50")) || !second.AvgCost.Equal(mustDec("20")) {
		t.Fatalf("unexpected second scoped position: %+v", second)
	}
	firstTransactions, err := repo.ListTransactions(ctx, 1, "2330", 10)
	if err != nil {
		t.Fatal(err)
	}
	secondTransactions, err := repo.ListTransactions(ctx, 2, "2330", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(firstTransactions) != 1 || len(secondTransactions) != 1 ||
		firstTransactions[0].PortfolioID != 1 || secondTransactions[0].PortfolioID != 2 {
		t.Fatalf("transactions crossed portfolio boundary: first=%+v second=%+v", firstTransactions, secondTransactions)
	}
}

func TestPositionRepoAnalysisRoundTrip(t *testing.T) {
	repo := newTestPositionRepo(t)
	ctx := context.Background()
	portfolioID := createTestPortfolio(t, repo, 1)
	a := &PositionAnalysis{
		PortfolioID: portfolioID, Symbol: "2330", PositionState: "FLAT", AnalyzedAt: time.Now().UTC(),
		CurrentPrice: 100, Action: "ENTER_SMALL", ActionLabel: "小量建立",
		TargetShares: 500, AdjustmentShares: 500, AdjustmentSide: "BUY",
		AdjustmentAmount: 50000, ConfigJSON: RawJSON(`{"max_position_value":200000}`),
		Reason: RawJSON(`["rr ok"]`), Evidence: RawJSON(`{"support_zone":{"id":1}}`),
		TriggerConditions: RawJSON(`[]`), InvalidationConditions: RawJSON(`["close below 90"]`),
		RuleVersion: "position_sr_zone_v1",
	}
	id, err := repo.CreateAnalysis(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := repo.GetAnalysis(ctx, portfolioID, id)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Action != "ENTER_SMALL" || saved.TargetShares != 500 || string(saved.Reason) != `["rr ok"]` {
		t.Fatalf("unexpected analysis: %+v", saved)
	}
}
