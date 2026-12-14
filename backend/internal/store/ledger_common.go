package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// LedgerScale 是持股帳、現金帳與待交割金額共用的小數位數（T-098：DB 一律 NUMERIC(18,4)）。
const LedgerScale int32 = 4

// ledgerMaxAbs 是 NUMERIC(18,4) 的上界（整數部分最多 14 位）。
var ledgerMaxAbs = decimal.New(1, 14)

// checkLedgerDecimal 檢查一個帳務數值：小數超過 4 位或超出 NUMERIC(18,4) 就拒絕，
// ⛔ 不讓 DB 靜默取整。
func checkLedgerDecimal(name string, d decimal.Decimal) error {
	if !d.Equal(d.Round(LedgerScale)) {
		return fmt.Errorf("%s has more than %d decimal places", name, LedgerScale)
	}
	if d.Abs().GreaterThanOrEqual(ledgerMaxAbs) {
		return fmt.Errorf("%s exceeds NUMERIC(18,4)", name)
	}
	return nil
}

func checkLedgerNullDecimal(name string, d decimal.NullDecimal) error {
	if !d.Valid {
		return nil
	}
	return checkLedgerDecimal(name, d.Decimal)
}

// ledgerTime 把時間統一成 UTC、截到微秒（PostgreSQL 的精度），讓重送比對與排序在三種 DB 一致。
func ledgerTime(t time.Time) time.Time {
	return t.UTC().Truncate(time.Microsecond)
}

// ledgerDate 只保留日期（UTC 零時），用於 DATE 欄位。
func ledgerDate(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// ErrPortfolioNotFound：帳務寫入指定的 portfolio 不存在。
var ErrPortfolioNotFound = errors.New("portfolio not found")

// lockPortfolio 鎖住 portfolios 那一列，當成交、補建待交割與開帳的同步點（現金帳那一列還沒建立時也鎖得到）。
func (r *positionRepo) lockPortfolio(ctx context.Context, tx *sqlx.Tx, portfolioID uint64) error {
	var id uint64
	err := tx.GetContext(ctx, &id, tx.Rebind(`SELECT id FROM portfolios WHERE id=?`+lockClauseFor(r.driver)), portfolioID)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %d", ErrPortfolioNotFound, portfolioID)
	}
	return err
}

// isUniqueViolation 判斷是否撞到唯一鍵（PostgreSQL 23505、MySQL 1062、SQLite UNIQUE constraint）。
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "SQLSTATE 23505") || strings.Contains(msg, "Error 1062") ||
		strings.Contains(msg, "UNIQUE constraint failed")
}

func lockClauseFor(driver string) string {
	if driver == "pgx" || driver == "mysql" {
		return " FOR UPDATE"
	}
	return ""
}

// ledgerRequestHash 以固定順序的欄位算請求內容的指紋，用來判定「同鍵異內容」。
// decimal 用 String()（去掉尾端的 0），時間用 RFC3339Nano（UTC）。
// 每個欄位編成「位元組長度:內容」，空值（NullDecimal 無值）編成不帶長度的 ~：
// 自由文字（reason、evidence、note）可以含任何字元，⛔ 不能用分隔字元串接，否則相鄰欄位的不同切法
// 會得到同一份指紋輸入（實作審查第 1 輪 P3）。
func ledgerRequestHash(parts ...any) string {
	var b strings.Builder
	field := func(s string) {
		b.WriteString(strconv.Itoa(len(s)))
		b.WriteByte(':')
		b.WriteString(s)
	}
	for _, p := range parts {
		switch v := p.(type) {
		case decimal.Decimal:
			field(v.String())
		case decimal.NullDecimal:
			if v.Valid {
				field(v.Decimal.String())
			} else {
				b.WriteByte('~')
			}
		case time.Time:
			field(ledgerTime(v).Format(time.RFC3339Nano))
		default:
			field(fmt.Sprint(v))
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func checkIdempotencyKey(key string) error {
	if key == "" || len(key) > 64 {
		return fmt.Errorf("idempotency key must be 1-64 characters")
	}
	return nil
}
