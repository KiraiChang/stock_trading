package database_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/trading/backend/internal/store"
)

// T-091：intraday_symbol_runs 的 8 個快照欄位（migration 082）在 PostgreSQL 與 MySQL 上的型別與讀回（SQLite 由 store 的單元測試涵蓋）。
// 函式名一定要是 TestPostgresMigrations…／TestMySQLMigrations… 前綴（兩支腳本用 -test.run 篩名稱）。

func TestPostgresMigrationsIntradaySnapshot(t *testing.T) {
	dsn := skipUnlessDSN(t, "POSTGRES_MIGRATION_DSN", "scripts/test-postgres-migrations.sh")
	runIntradaySnapshot(t, migratedDB(t, "postgres", "pgx", dsn))
}

func TestMySQLMigrationsIntradaySnapshot(t *testing.T) {
	dsn := skipUnlessDSN(t, "MYSQL_MIGRATION_DSN", "scripts/test-mysql-migrations.sh")
	runIntradaySnapshot(t, migratedDB(t, "mysql", "mysql", dsn))
}

func runIntradaySnapshot(t *testing.T, db *sqlx.DB) {
	t.Helper()
	ctx := context.Background()
	repo := store.NewIntradayEvidenceRepo(db)
	t0 := time.Date(2031, 1, 6, 1, 5, 0, 0, time.UTC)
	last := t0.Add(-time.Minute + 250*time.Millisecond) // 毫秒精度（MySQL 是 DATETIME(3)）
	nf := func(v float64) store.NullFloat64 {
		return store.NullFloat64{NullFloat64: sql.NullFloat64{Float64: v, Valid: true}}
	}
	ni := func(v int64) store.NullInt64 { return store.NullInt64{NullInt64: sql.NullInt64{Int64: v, Valid: true}} }

	with := store.IntradaySymbolRun{RunID: 91, Symbol: "2330", Source: store.IntradaySourceScheduled, DataAt: t0, DataStatus: "written",
		FetchAttempts: 1, Fingerprint: store.NullString{NullString: sql.NullString{String: "fp", Valid: true}},
		LastBarTS:    store.NullTime{NullTime: sql.NullTime{Time: t0.Add(-16 * time.Minute), Valid: true}},
		SnapBars:     ni(120),
		SnapLastTS:   store.NullTime{NullTime: sql.NullTime{Time: last, Valid: true}},
		SnapLastOpen: nf(1234.5), SnapLastHigh: nf(1240.01), SnapLastLow: nf(1230.25), SnapLastClose: nf(1235.75),
		SnapLastVolume: ni(9876543210),
		SnapPrefixFP:   store.NullString{NullString: sql.NullString{String: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Valid: true}},
	}
	without := store.IntradaySymbolRun{RunID: 91, Symbol: "0050", Source: store.IntradaySourceScheduled, DataAt: t0, DataStatus: "fetch_failed", FetchAttempts: 1}
	if err := repo.InsertSymbolRuns(ctx, []store.IntradaySymbolRun{with, without}); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListSymbolRuns(ctx, 91)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	for _, r := range rows {
		switch r.Symbol {
		case "2330":
			// 價格讀回要跟寫入的 float64 完全相等（DECIMAL(10,2)）。
			if r.SnapBars.Int64 != 120 || !r.SnapLastTS.Time.Equal(last) || r.SnapLastOpen.Float64 != 1234.5 || r.SnapLastHigh.Float64 != 1240.01 ||
				r.SnapLastLow.Float64 != 1230.25 || r.SnapLastClose.Float64 != 1235.75 || r.SnapLastVolume.Int64 != 9876543210 ||
				r.SnapPrefixFP.String != with.SnapPrefixFP.String || r.LastBarTS.Time.Equal(r.SnapLastTS.Time) {
				t.Fatalf("讀回的快照欄位：%+v", r)
			}
		case "0050":
			if r.SnapBars.Valid || r.SnapLastTS.Valid || r.SnapLastOpen.Valid || r.SnapLastHigh.Valid || r.SnapLastLow.Valid ||
				r.SnapLastClose.Valid || r.SnapLastVolume.Valid || r.SnapPrefixFP.Valid {
				t.Fatalf("沒有快照的列要全是 NULL：%+v", r)
			}
		}
	}
}
