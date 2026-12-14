-- +goose Up
-- 人工現金股利（T-098 7.4）。欄位說明見 postgres 版與 docs/plans/t098-portfolio-cash-ledger.md 7.4.1。
-- ⚠️ MySQL 從未部署過，只靠 scripts/test-mysql-migrations.sh 驗 DDL（見 docs/issue.md I-054）。
CREATE TABLE portfolio_dividends (
    id                  BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    portfolio_id        BIGINT UNSIGNED NOT NULL,
    currency            VARCHAR(3)      NOT NULL,
    entry_type          VARCHAR(12)     NOT NULL,
    symbol              VARCHAR(10)     NULL,
    ex_date             DATE            NULL,
    expected_pay_date   DATE            NULL,
    expected_amount     DECIMAL(18,4)   NULL,
    gross_amount        DECIMAL(18,4)   NULL,
    deduction_note      TEXT            NOT NULL,
    cancels_dividend_id BIGINT UNSIGNED NULL,
    reason              TEXT            NOT NULL,
    evidence            TEXT            NOT NULL,
    idempotency_key     VARCHAR(64)     NOT NULL,
    request_hash        CHAR(64)        NOT NULL,
    created_by_user_id  BIGINT UNSIGNED NULL,
    created_at          DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_portfolio_dividends_key (portfolio_id, idempotency_key),
    UNIQUE KEY uq_portfolio_dividends_cancels (cancels_dividend_id),
    INDEX idx_portfolio_dividends_portfolio_symbol (portfolio_id, symbol, ex_date),
    CONSTRAINT fk_portfolio_dividends_portfolio FOREIGN KEY (portfolio_id) REFERENCES portfolios(id),
    CONSTRAINT fk_portfolio_dividends_cancels FOREIGN KEY (cancels_dividend_id) REFERENCES portfolio_dividends(id),
    CONSTRAINT ck_portfolio_dividends_entry CHECK (
        (entry_type = 'ENTITLEMENT' AND symbol IS NOT NULL AND ex_date IS NOT NULL AND expected_pay_date IS NOT NULL
            AND expected_pay_date >= ex_date AND expected_amount > 0 AND (gross_amount IS NULL OR gross_amount > 0)
            AND cancels_dividend_id IS NULL) OR
        (entry_type = 'CANCEL' AND cancels_dividend_id IS NOT NULL AND symbol IS NULL AND ex_date IS NULL
            AND expected_pay_date IS NULL AND expected_amount IS NULL AND gross_amount IS NULL))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

ALTER TABLE portfolio_cash_events ADD COLUMN dividend_id BIGINT UNSIGNED NULL;
CREATE UNIQUE INDEX uq_portfolio_cash_events_dividend ON portfolio_cash_events (dividend_id);
ALTER TABLE portfolio_cash_events
    ADD CONSTRAINT fk_portfolio_cash_events_dividend FOREIGN KEY (dividend_id) REFERENCES portfolio_dividends(id);
ALTER TABLE portfolio_cash_events DROP CHECK ck_portfolio_cash_events_type;
ALTER TABLE portfolio_cash_events ADD CONSTRAINT ck_portfolio_cash_events_type
    CHECK (event_type IN ('OPENING', 'DEPOSIT', 'WITHDRAWAL', 'CORRECTION', 'SETTLEMENT', 'DIVIDEND'));
ALTER TABLE portfolio_cash_events DROP CHECK ck_portfolio_cash_events_sign;
ALTER TABLE portfolio_cash_events ADD CONSTRAINT ck_portfolio_cash_events_sign CHECK (
    (event_type = 'OPENING' AND amount >= 0) OR
    (event_type IN ('DEPOSIT', 'DIVIDEND') AND amount > 0) OR
    (event_type = 'WITHDRAWAL' AND amount < 0) OR
    (event_type IN ('CORRECTION', 'SETTLEMENT') AND amount <> 0));
ALTER TABLE portfolio_cash_events ADD CONSTRAINT ck_portfolio_cash_events_dividend
    CHECK ((event_type = 'DIVIDEND') = (dividend_id IS NOT NULL));

-- +goose Down
-- ⛔ 不在有股利資料時降版（7.4.1 v0.36）：第一個語句先數股利資料，有任何一列就讓 CHECK 失敗，
-- 在任何正式表的 DDL 之前停下（MySQL 的 DDL ⛔ 不在交易裡，所以檢查一定要排第一）。
-- CREATE／DROP TEMPORARY TABLE ⛔ 不會隱含 commit、⛔ 不動正式表。暫存表跟著連線，上一次失敗留下的先刪掉。
DROP TEMPORARY TABLE IF EXISTS t098_084_down_guard;
CREATE TEMPORARY TABLE t098_084_down_guard (dividend_rows BIGINT CHECK (dividend_rows = 0));
INSERT INTO t098_084_down_guard
    SELECT (SELECT COUNT(*) FROM portfolio_dividends) + (SELECT COUNT(*) FROM portfolio_cash_events WHERE event_type = 'DIVIDEND');
DROP TEMPORARY TABLE t098_084_down_guard;
ALTER TABLE portfolio_cash_events DROP CHECK ck_portfolio_cash_events_dividend;
ALTER TABLE portfolio_cash_events DROP CHECK ck_portfolio_cash_events_sign;
ALTER TABLE portfolio_cash_events ADD CONSTRAINT ck_portfolio_cash_events_sign CHECK (
    (event_type = 'OPENING' AND amount >= 0) OR
    (event_type = 'DEPOSIT' AND amount > 0) OR
    (event_type = 'WITHDRAWAL' AND amount < 0) OR
    (event_type IN ('CORRECTION', 'SETTLEMENT') AND amount <> 0));
ALTER TABLE portfolio_cash_events DROP CHECK ck_portfolio_cash_events_type;
ALTER TABLE portfolio_cash_events ADD CONSTRAINT ck_portfolio_cash_events_type
    CHECK (event_type IN ('OPENING', 'DEPOSIT', 'WITHDRAWAL', 'CORRECTION', 'SETTLEMENT'));
ALTER TABLE portfolio_cash_events DROP FOREIGN KEY fk_portfolio_cash_events_dividend;
DROP INDEX uq_portfolio_cash_events_dividend ON portfolio_cash_events;
ALTER TABLE portfolio_cash_events DROP COLUMN dividend_id;
DROP TABLE IF EXISTS portfolio_dividends;
