package database

import (
	"context"
	"embed"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/pressly/goose/v3"
	"go.uber.org/zap"
)

// T-098 7.4（計畫書 7.4.1 v0.36）：migration 084 的 Down 在有股利資料時，要在任何正式表的 DDL 之前拒絕、
// 帳表保持原狀；股利資料清掉之後才能降版，再升版也照常。空庫的升降版由各方言的 UpAndDown 測試涵蓋。

const dividendMigrationVersion = 84

type dividendGuardSnapshot struct {
	version   int64
	events    int
	dividends int
	amounts   string
}

func dividendSnapshot(t *testing.T, db *sqlx.DB) dividendGuardSnapshot {
	t.Helper()
	var s dividendGuardSnapshot
	v, err := goose.GetDBVersion(db.DB)
	if err != nil {
		t.Fatal(err)
	}
	s.version = v
	if err := db.Get(&s.events, `SELECT COUNT(*) FROM portfolio_cash_events`); err != nil {
		t.Fatal(err)
	}
	if err := db.Get(&s.dividends, `SELECT COUNT(*) FROM portfolio_dividends`); err != nil {
		t.Fatal(err)
	}
	var rows []string
	if err := db.Select(&rows, `SELECT event_type FROM portfolio_cash_events ORDER BY id`); err != nil {
		t.Fatal(err)
	}
	s.amounts = strings.Join(rows, ",")
	return s
}

func runDividendDownGuard(t *testing.T, db *sqlx.DB, fs embed.FS, dialect, dir string) {
	t.Helper()
	ctx := context.Background()
	goose.SetBaseFS(fs)
	if err := goose.SetDialect(dialect); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpContext(ctx, db.DB, dir); err != nil {
		t.Fatalf("up 失敗: %v", err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(db.Rebind(q), args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	hash := strings.Repeat("a", 64)
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	exec(`INSERT INTO tenants(name, is_default) VALUES ('dividend-guard', FALSE)`)
	var tenantID, portfolioID, accountID, dividendID int64
	if err := db.Get(&tenantID, `SELECT id FROM tenants WHERE name='dividend-guard'`); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO portfolios(tenant_id, name, owner_type, owner_id, is_default) VALUES (?, 'dividend-guard', 'TENANT', ?, FALSE)`, tenantID, tenantID)
	if err := db.Get(&portfolioID, `SELECT id FROM portfolios WHERE name='dividend-guard'`); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO portfolio_cash_accounts(portfolio_id, currency, projected_balance, version, opening_effective_at)
		VALUES (?, 'TWD', 150, 1, ?)`, portfolioID, at)
	if err := db.Get(&accountID, db.Rebind(`SELECT id FROM portfolio_cash_accounts WHERE portfolio_id=?`), portfolioID); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO portfolio_cash_events(account_id, portfolio_id, currency, event_type, amount, effective_at, effective_seq,
			idempotency_key, request_hash, reason, evidence) VALUES (?, ?, 'TWD', 'OPENING', 100, ?, 0, 'g-open', ?, '', '')`,
		accountID, portfolioID, at, hash)
	exec(`INSERT INTO portfolio_dividends(portfolio_id, currency, entry_type, symbol, ex_date, expected_pay_date, expected_amount,
			deduction_note, reason, evidence, idempotency_key, request_hash)
		VALUES (?, 'TWD', 'ENTITLEMENT', '2330', '2026-12-01', '2026-12-20', 50, '', 'r', 'e', 'g-div', ?)`, portfolioID, hash)
	if err := db.Get(&dividendID, `SELECT id FROM portfolio_dividends WHERE idempotency_key='g-div'`); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO portfolio_cash_events(account_id, portfolio_id, currency, event_type, amount, effective_at, effective_seq,
			idempotency_key, request_hash, reason, evidence, dividend_id) VALUES (?, ?, 'TWD', 'DIVIDEND', 50, ?, 0, 'g-recv', ?, '', '', ?)`,
		accountID, portfolioID, at.Add(time.Hour), hash, dividendID)
	// CHECK：DIVIDEND 一定要帶 dividend_id。
	if _, err := db.Exec(db.Rebind(`INSERT INTO portfolio_cash_events(account_id, portfolio_id, currency, event_type, amount, effective_at,
			effective_seq, idempotency_key, request_hash, reason, evidence) VALUES (?, ?, 'TWD', 'DIVIDEND', 5, ?, 0, 'g-bad', ?, '', '')`),
		accountID, portfolioID, at, hash); err == nil {
		t.Fatal("沒有 dividend_id 的 DIVIDEND 竟然寫得進去")
	}

	before := dividendSnapshot(t, db)
	if before.version != dividendMigrationVersion || before.dividends != 1 || before.amounts != "OPENING,DIVIDEND" {
		t.Fatalf("前提：%+v", before)
	}
	if err := goose.DownToContext(ctx, db.DB, dir, dividendMigrationVersion-1); err == nil {
		t.Fatal("有股利資料時 084 的 Down 要拒絕")
	}
	if after := dividendSnapshot(t, db); after != before {
		t.Fatalf("拒絕之後帳表與版本要保持原狀：before %+v after %+v", before, after)
	}
	var probe []int64
	if err := db.Select(&probe, `SELECT dividend_id FROM portfolio_cash_events WHERE dividend_id IS NOT NULL`); err != nil || len(probe) != 1 {
		t.Fatalf("dividend_id 欄位要還在：%v %v", probe, err)
	}

	// 只有股利權利、沒有入帳事件也要拒絕。
	exec(`DELETE FROM portfolio_cash_events WHERE event_type='DIVIDEND'`)
	if err := goose.DownToContext(ctx, db.DB, dir, dividendMigrationVersion-1); err == nil {
		t.Fatal("只剩股利權利時 084 的 Down 也要拒絕")
	}
	exec(`DELETE FROM portfolio_dividends`)
	if err := goose.DownToContext(ctx, db.DB, dir, dividendMigrationVersion-1); err != nil {
		t.Fatalf("清掉股利資料後要能降版: %v", err)
	}
	var types []string
	if err := db.Select(&types, `SELECT event_type FROM portfolio_cash_events ORDER BY id`); err != nil || strings.Join(types, ",") != "OPENING" {
		t.Fatalf("降版要保留其他現金事件：%v %v", types, err)
	}
	if _, err := db.Exec(`SELECT dividend_id FROM portfolio_cash_events`); err == nil {
		t.Fatal("降版後 dividend_id 欄位要拿掉")
	}
	if _, err := db.Exec(db.Rebind(`INSERT INTO portfolio_cash_events(account_id, portfolio_id, currency, event_type, amount, effective_at,
			effective_seq, idempotency_key, request_hash, reason, evidence) VALUES (?, ?, 'TWD', 'DIVIDEND', 5, ?, 0, 'g-bad2', ?, '', '')`),
		accountID, portfolioID, at, hash); err == nil {
		t.Fatal("降版後 DIVIDEND 要被 CHECK 擋下")
	}
	if err := goose.UpContext(ctx, db.DB, dir); err != nil {
		t.Fatalf("再升版失敗: %v", err)
	}
	if err := db.Select(&types, `SELECT event_type FROM portfolio_cash_events ORDER BY id`); err != nil || strings.Join(types, ",") != "OPENING" {
		t.Fatalf("再升版要保留現金事件：%v %v", types, err)
	}
}

func TestSQLiteMigrationsDividendDownGuard(t *testing.T) {
	tmp, err := os.CreateTemp("", "sqlite-dividend-guard-*.db")
	if err != nil {
		t.Fatal(err)
	}
	tmp.Close()
	t.Cleanup(func() { os.Remove(tmp.Name()) })
	db, err := sqlx.Connect("sqlite", tmp.Name()+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if err := RunMigrations(context.Background(), db, "sqlite", zap.NewNop()); err != nil {
		t.Fatal(err)
	}
	runDividendDownGuard(t, db, sqliteFS, "sqlite3", "migrations/sqlite")
}

func TestPostgresMigrationsDividendDownGuard(t *testing.T) {
	db := postgresTestDB(t)
	if n := postgresTableCount(t, db, true); n != 0 {
		t.Fatalf("DB 不是空的（有 %d 張表）", n)
	}
	runDividendDownGuard(t, db, postgresFS, "postgres", postgresMigrationDir)
	if err := goose.DownToContext(context.Background(), db.DB, postgresMigrationDir, 0); err != nil {
		t.Fatalf("收尾 down 到 0 失敗: %v", err)
	}
	// 檔名排序在 UpAndDown 之前跑：它要求連 goose_db_version 都沒有的空庫，所以收尾把版本表也刪掉。
	if _, err := db.Exec(`DROP TABLE goose_db_version`); err != nil {
		t.Fatalf("刪 goose_db_version 失敗: %v", err)
	}
}

func TestMySQLMigrationsDividendDownGuard(t *testing.T) {
	db := mysqlTestDB(t)
	if n := countTablesExcludingGoose(t, db); n != 0 {
		t.Fatalf("DB 不是空的（有 %d 張表）", n)
	}
	runDividendDownGuard(t, db, mysqlFS, "mysql", mysqlMigrationDir)
	if err := goose.DownToContext(context.Background(), db.DB, mysqlMigrationDir, 0); err != nil {
		t.Fatalf("收尾 down 到 0 失敗: %v", err)
	}
	// 檔名排序在 UpAndDown 之前跑：它要求連 goose_db_version 都沒有的空庫，所以收尾把版本表也刪掉。
	if _, err := db.Exec(`DROP TABLE goose_db_version`); err != nil {
		t.Fatalf("刪 goose_db_version 失敗: %v", err)
	}
}
