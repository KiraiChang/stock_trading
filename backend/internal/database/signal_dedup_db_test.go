package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/trading/backend/internal/store"
)

// I-142：A 規則 DB 判重的時間窗查詢（SignalRepo.ListForDedup）在 PostgreSQL 與 MySQL 上的行為（SQLite 由 store 的單元測試涵蓋）。
// 函式名一定要是 TestPostgresMigrations…／TestMySQLMigrations… 前綴（兩支腳本用 -test.run 篩名稱）。
// ⚠️ MySQL 只在 scripts/test-mysql-migrations.sh 跑得到，⛔ 沒有部署過（issue.md I-054）。

func TestPostgresMigrationsSignalListForDedup(t *testing.T) {
	dsn := skipUnlessDSN(t, "POSTGRES_MIGRATION_DSN", "scripts/test-postgres-migrations.sh")
	runSignalListForDedup(t, migratedDB(t, "postgres", "pgx", dsn))
}

func TestMySQLMigrationsSignalListForDedup(t *testing.T) {
	dsn := skipUnlessDSN(t, "MYSQL_MIGRATION_DSN", "scripts/test-mysql-migrations.sh")
	runSignalListForDedup(t, migratedDB(t, "mysql", "mysql", dsn))
}

func runSignalListForDedup(t *testing.T, db *sqlx.DB) {
	t.Helper()
	ctx := context.Background()
	repo := store.NewSignalRepo(db)
	base := time.Date(2031, 2, 3, 1, 15, 0, 0, time.UTC)
	tpe := time.FixedZone("TPE", 8*3600)
	ins := func(sym, typ string, ts time.Time) store.Signal {
		t.Helper()
		s := store.Signal{Symbol: sym, SignalType: typ, Direction: "WATCH", Price: 100, Volume: 1000, Support: 95, Timestamp: ts, CreatedAt: ts}
		if err := repo.Insert(ctx, &s); err != nil {
			t.Fatalf("insert: %v", err)
		}
		return s
	}
	edge := ins("D142A", "SUPPORT_BOUNCE", base.Add(-15*time.Minute))
	in1 := ins("D142A", "SUPPORT_BOUNCE", base.Add(-14*time.Minute))
	same := ins("D142A", "SUPPORT_BOUNCE", base)
	ins("D142A", "SUPPORT_BOUNCE", base.Add(time.Minute))
	ins("D142A", "VOLUME_SPIKE", base.Add(-time.Minute))
	for i := 0; i < 25; i++ {
		ins("D142A", "SUPPORT_BOUNCE", base.Add(-10*time.Minute+time.Duration(i)*time.Second))
	}
	rows, err := repo.ListForDedup(ctx, "D142A", "SUPPORT_BOUNCE", "WATCH", base.Add(-15*time.Minute), base)
	if err != nil {
		t.Fatal(err)
	}
	got := map[uint64]bool{}
	for _, r := range rows {
		got[r.ID] = true
	}
	if len(rows) != 27 || !got[in1.ID] || !got[same.ID] || got[edge.ID] {
		t.Fatalf("窗口內 27 筆、⛔ 不含剛好 15 分鐘前與比候選新的：%d 筆", len(rows))
	}
	// 時區表示不同、同一時刻：查得到。
	old := ins("D142B", "SUPPORT_BOUNCE", base.Add(-5*time.Minute))
	cand := base.In(tpe)
	rows, err = repo.ListForDedup(ctx, "D142B", "SUPPORT_BOUNCE", "WATCH", cand.Add(-15*time.Minute), cand)
	if err != nil || len(rows) != 1 || rows[0].ID != old.ID {
		t.Fatalf("+08:00 的候選要查得到 UTC 寫入的舊列：%+v %v", rows, err)
	}
}
