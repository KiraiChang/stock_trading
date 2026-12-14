package database

import (
	"context"
	"database/sql"
	"embed"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/pressly/goose/v3"
	"go.uber.org/zap"
)

// T-098 7.4 實作審查第 1 輪 P2：帳本已有現金事件互相引用（CORRECTION 的 ref_event_id）與交割現金事件時，
// 083 → 084 → 083 → 084 都要成功，事件、引用與待交割的關聯完整保留。SQLite 的 084 會重建現金事件表，
// 重建表的自我外鍵原本指向正式表名，DROP 舊表後 commit 報 FOREIGN KEY constraint failed（沒有股利資料也會）。

type ledgerEventRow struct {
	ID           int64         `db:"id"`
	EventType    string        `db:"event_type"`
	Key          string        `db:"idempotency_key"`
	RefEventID   sql.NullInt64 `db:"ref_event_id"`
	SettlementID sql.NullInt64 `db:"settlement_id"`
}

type ledgerSettlementRow struct {
	ID          int64         `db:"id"`
	Status      string        `db:"status"`
	CashEventID sql.NullInt64 `db:"cash_event_id"`
}

type existingLedgerSnapshot struct {
	events      []ledgerEventRow
	settlements []ledgerSettlementRow
}

func existingLedger(t *testing.T, db *sqlx.DB) existingLedgerSnapshot {
	t.Helper()
	var s existingLedgerSnapshot
	if err := db.Select(&s.events, `SELECT id, event_type, idempotency_key, ref_event_id, settlement_id
			FROM portfolio_cash_events ORDER BY id`); err != nil {
		t.Fatal(err)
	}
	if err := db.Select(&s.settlements, `SELECT id, status, cash_event_id FROM position_trade_settlements ORDER BY id`); err != nil {
		t.Fatal(err)
	}
	return s
}

func runDividendExistingLedger(t *testing.T, db *sqlx.DB, fs embed.FS, dialect, dir string) {
	t.Helper()
	ctx := context.Background()
	goose.SetBaseFS(fs)
	if err := goose.SetDialect(dialect); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpToContext(ctx, db.DB, dir, dividendMigrationVersion-1); err != nil {
		t.Fatalf("up 到 083 失敗: %v", err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(db.Rebind(q), args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	id := func(q string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := db.Get(&v, db.Rebind(q), args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return v
	}
	hash := strings.Repeat("b", 64)
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	exec(`INSERT INTO tenants(name, is_default) VALUES ('existing-ledger', FALSE)`)
	tenantID := id(`SELECT id FROM tenants WHERE name='existing-ledger'`)
	exec(`INSERT INTO portfolios(tenant_id, name, owner_type, owner_id, is_default) VALUES (?, 'existing-ledger', 'TENANT', ?, FALSE)`, tenantID, tenantID)
	portfolioID := id(`SELECT id FROM portfolios WHERE name='existing-ledger'`)
	exec(`INSERT INTO portfolio_cash_accounts(portfolio_id, currency, projected_balance, version, opening_effective_at)
		VALUES (?, 'TWD', 1000, 1, ?)`, portfolioID, at)
	accountID := id(`SELECT id FROM portfolio_cash_accounts WHERE portfolio_id=?`, portfolioID)
	cash := func(key, typ string, amount string, effective time.Time, ref, settlement any) int64 {
		t.Helper()
		exec(`INSERT INTO portfolio_cash_events(account_id, portfolio_id, currency, event_type, amount, effective_at, effective_seq,
				idempotency_key, request_hash, reason, evidence, ref_event_id, settlement_id)
			VALUES (?, ?, 'TWD', ?, `+amount+`, ?, 0, ?, ?, '', '', ?, ?)`,
			accountID, portfolioID, typ, effective, key, hash, ref, settlement)
		return id(`SELECT id FROM portfolio_cash_events WHERE idempotency_key=?`, key)
	}
	cash("x-open", "OPENING", "1000", at, nil, nil)
	deposit := cash("x-dep", "DEPOSIT", "500", at.Add(time.Hour), nil, nil)
	// 引用入金的更正，以及引用更正的更正（重建後兩層引用都要在）。
	fix := cash("x-fix", "CORRECTION", "-20", at.Add(2*time.Hour), deposit, nil)
	cash("x-fix2", "CORRECTION", "5", at.Add(3*time.Hour), fix, nil)
	// 已交割的待交割：交割現金事件帶 settlement_id、待交割列記 cash_event_id。
	exec(`INSERT INTO position_transactions(portfolio_id, symbol, event_type, occurred_at, shares, price, fee, tax, note)
		VALUES (?, '2330', 'BUY', ?, 1, 100, 0, 0, '')`, portfolioID, at.Add(time.Hour))
	tradeID := id(`SELECT id FROM position_transactions WHERE portfolio_id=?`, portfolioID)
	exec(`INSERT INTO position_trade_settlements(portfolio_id, trade_event_id, currency, direction, amount, expected_settle_date,
			status, idempotency_key, request_hash) VALUES (?, ?, 'TWD', 'PAY', 100, '2026-12-03', 'PENDING', 'x-st', ?)`,
		portfolioID, tradeID, hash)
	settlementID := id(`SELECT id FROM position_trade_settlements WHERE trade_event_id=?`, tradeID)
	settleCash := cash("x-settle", "SETTLEMENT", "-100", at.Add(48*time.Hour), nil, settlementID)
	exec(`UPDATE position_trade_settlements SET status='SETTLED', cash_event_id=? WHERE id=?`, settleCash, settlementID)

	want := existingLedger(t, db)
	if len(want.events) != 5 || !want.events[2].RefEventID.Valid || !want.events[3].RefEventID.Valid ||
		!want.events[4].SettlementID.Valid || !want.settlements[0].CashEventID.Valid {
		t.Fatalf("前提：%+v", want)
	}
	check := func(step string) {
		t.Helper()
		if got := existingLedger(t, db); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s：事件與引用要完整保留\nwant %+v\ngot  %+v", step, want, got)
		}
		if dialect == "sqlite3" {
			var bad []struct {
				Table  string        `db:"table"`
				RowID  sql.NullInt64 `db:"rowid"`
				Parent string        `db:"parent"`
				FKID   int64         `db:"fkid"`
			}
			if err := db.Select(&bad, `PRAGMA foreign_key_check`); err != nil || len(bad) != 0 {
				t.Fatalf("%s：foreign_key_check 要是空的：%+v %v", step, bad, err)
			}
			var parents []string
			if err := db.Select(&parents, `SELECT "table" FROM pragma_foreign_key_list('portfolio_cash_events') WHERE "from"='ref_event_id'`); err != nil ||
				len(parents) != 1 || parents[0] != "portfolio_cash_events" {
				t.Fatalf("%s：ref_event_id 的外鍵要指向 portfolio_cash_events：%v %v", step, parents, err)
			}
		}
		// 外鍵仍然有效：引用不存在的事件要被擋下。
		if _, err := db.Exec(db.Rebind(`INSERT INTO portfolio_cash_events(account_id, portfolio_id, currency, event_type, amount, effective_at,
				effective_seq, idempotency_key, request_hash, reason, evidence, ref_event_id)
			VALUES (?, ?, 'TWD', 'CORRECTION', 1, ?, 0, 'x-dangling', ?, '', '', 999999)`), accountID, portfolioID, at, hash); err == nil {
			t.Fatalf("%s：引用不存在事件的更正竟然寫得進去", step)
		}
	}

	if err := goose.UpToContext(ctx, db.DB, dir, dividendMigrationVersion); err != nil {
		t.Fatalf("083 → 084 失敗: %v", err)
	}
	check("升到 084")
	if err := goose.DownToContext(ctx, db.DB, dir, dividendMigrationVersion-1); err != nil {
		t.Fatalf("084 → 083 失敗: %v", err)
	}
	check("降回 083")
	if err := goose.UpToContext(ctx, db.DB, dir, dividendMigrationVersion); err != nil {
		t.Fatalf("再升到 084 失敗: %v", err)
	}
	check("再升到 084")
	// 重建之後照常寫入引用既有事件的更正。
	cash("x-fix3", "CORRECTION", "1", at.Add(4*time.Hour), deposit, nil)
}

func TestSQLiteMigrationsDividendExistingLedger(t *testing.T) {
	tmp, err := os.CreateTemp("", "sqlite-dividend-existing-*.db")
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
	runDividendExistingLedger(t, db, sqliteFS, "sqlite3", "migrations/sqlite")
	// 其餘 migration 照常套用到最新版。
	if err := RunMigrations(context.Background(), db, "sqlite", zap.NewNop()); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresMigrationsDividendExistingLedger(t *testing.T) {
	db := postgresTestDB(t)
	if n := postgresTableCount(t, db, true); n != 0 {
		t.Fatalf("DB 不是空的（有 %d 張表）", n)
	}
	runDividendExistingLedger(t, db, postgresFS, "postgres", postgresMigrationDir)
	if err := goose.DownToContext(context.Background(), db.DB, postgresMigrationDir, 0); err != nil {
		t.Fatalf("收尾 down 到 0 失敗: %v", err)
	}
	// UpAndDown 要求連 goose_db_version 都沒有的空庫，收尾把版本表也刪掉。
	if _, err := db.Exec(`DROP TABLE goose_db_version`); err != nil {
		t.Fatalf("刪 goose_db_version 失敗: %v", err)
	}
}

func TestMySQLMigrationsDividendExistingLedger(t *testing.T) {
	db := mysqlTestDB(t)
	if n := countTablesExcludingGoose(t, db); n != 0 {
		t.Fatalf("DB 不是空的（有 %d 張表）", n)
	}
	runDividendExistingLedger(t, db, mysqlFS, "mysql", mysqlMigrationDir)
	if err := goose.DownToContext(context.Background(), db.DB, mysqlMigrationDir, 0); err != nil {
		t.Fatalf("收尾 down 到 0 失敗: %v", err)
	}
	if _, err := db.Exec(`DROP TABLE goose_db_version`); err != nil {
		t.Fatalf("刪 goose_db_version 失敗: %v", err)
	}
}
