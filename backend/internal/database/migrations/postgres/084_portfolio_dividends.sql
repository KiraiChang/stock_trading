-- +goose Up
SET LOCAL lock_timeout = '5s';
-- 人工現金股利（T-098 7.4）。規格見 docs/plans/t098-portfolio-cash-ledger.md 7.4.1；完成後歸檔到 docs/database-schema.md。
--
-- portfolio_dividends 只新增、⛔ 不更新：ENTITLEMENT 是一筆股利權利，CANCEL 撤銷一筆權利（cancels_dividend_id）。
-- 權利的狀態在讀取時推導（有 CANCEL 列＝已撤銷、有 DIVIDEND 現金事件＝已入帳），⛔ 不存狀態欄，
-- 估值帶上界時才推導得回當時的狀態。
CREATE TABLE portfolio_dividends (
    id                  BIGSERIAL     PRIMARY KEY,
    portfolio_id        BIGINT        NOT NULL REFERENCES portfolios(id),
    currency            VARCHAR(3)    NOT NULL,
    entry_type          VARCHAR(12)   NOT NULL,
    symbol              VARCHAR(10)   NULL,
    ex_date             DATE          NULL,
    expected_pay_date   DATE          NULL,
    expected_amount     NUMERIC(18,4) NULL,
    gross_amount        NUMERIC(18,4) NULL,
    deduction_note      TEXT          NOT NULL DEFAULT '',
    cancels_dividend_id BIGINT        NULL REFERENCES portfolio_dividends(id),
    reason              TEXT          NOT NULL,
    evidence            TEXT          NOT NULL,
    idempotency_key     VARCHAR(64)   NOT NULL,
    request_hash        CHAR(64)      NOT NULL,
    created_by_user_id  BIGINT        NULL,
    created_at          TIMESTAMPTZ   NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_portfolio_dividends_key UNIQUE (portfolio_id, idempotency_key),
    CONSTRAINT uq_portfolio_dividends_cancels UNIQUE (cancels_dividend_id),
    CONSTRAINT ck_portfolio_dividends_entry CHECK (
        (entry_type = 'ENTITLEMENT' AND symbol IS NOT NULL AND ex_date IS NOT NULL AND expected_pay_date IS NOT NULL
            AND expected_pay_date >= ex_date AND expected_amount > 0 AND (gross_amount IS NULL OR gross_amount > 0)
            AND cancels_dividend_id IS NULL) OR
        (entry_type = 'CANCEL' AND cancels_dividend_id IS NOT NULL AND symbol IS NULL AND ex_date IS NULL
            AND expected_pay_date IS NULL AND expected_amount IS NULL AND gross_amount IS NULL))
);
CREATE INDEX idx_portfolio_dividends_portfolio_symbol ON portfolio_dividends (portfolio_id, symbol, ex_date);

-- 現金事件加 DIVIDEND（實收淨額，> 0）與 dividend_id（一筆權利最多入帳一次）。
ALTER TABLE portfolio_cash_events ADD COLUMN dividend_id BIGINT NULL REFERENCES portfolio_dividends(id);
ALTER TABLE portfolio_cash_events ADD CONSTRAINT uq_portfolio_cash_events_dividend UNIQUE (dividend_id);
ALTER TABLE portfolio_cash_events DROP CONSTRAINT ck_portfolio_cash_events_type;
ALTER TABLE portfolio_cash_events ADD CONSTRAINT ck_portfolio_cash_events_type
    CHECK (event_type IN ('OPENING', 'DEPOSIT', 'WITHDRAWAL', 'CORRECTION', 'SETTLEMENT', 'DIVIDEND'));
ALTER TABLE portfolio_cash_events DROP CONSTRAINT ck_portfolio_cash_events_sign;
ALTER TABLE portfolio_cash_events ADD CONSTRAINT ck_portfolio_cash_events_sign CHECK (
    (event_type = 'OPENING' AND amount >= 0) OR
    (event_type IN ('DEPOSIT', 'DIVIDEND') AND amount > 0) OR
    (event_type = 'WITHDRAWAL' AND amount < 0) OR
    (event_type IN ('CORRECTION', 'SETTLEMENT') AND amount <> 0));
ALTER TABLE portfolio_cash_events ADD CONSTRAINT ck_portfolio_cash_events_dividend
    CHECK ((event_type = 'DIVIDEND') = (dividend_id IS NOT NULL));

-- +goose Down
SET LOCAL lock_timeout = '5s';
-- ⛔ 不在有股利資料時降版（7.4.1 v0.36）：第一個語句先數股利資料，有任何一列就讓 CHECK 失敗、整個 Down 回滾，
-- 在任何 DDL 之前停下。回退 image 時保留 084（舊版接受 DB 多出較新的版本）。
CREATE TEMP TABLE t098_084_down_guard (dividend_rows BIGINT CHECK (dividend_rows = 0)) ON COMMIT DROP;
INSERT INTO t098_084_down_guard
    SELECT (SELECT COUNT(*) FROM portfolio_dividends) + (SELECT COUNT(*) FROM portfolio_cash_events WHERE event_type = 'DIVIDEND');
ALTER TABLE portfolio_cash_events DROP CONSTRAINT ck_portfolio_cash_events_dividend;
ALTER TABLE portfolio_cash_events DROP CONSTRAINT ck_portfolio_cash_events_sign;
ALTER TABLE portfolio_cash_events ADD CONSTRAINT ck_portfolio_cash_events_sign CHECK (
    (event_type = 'OPENING' AND amount >= 0) OR
    (event_type = 'DEPOSIT' AND amount > 0) OR
    (event_type = 'WITHDRAWAL' AND amount < 0) OR
    (event_type IN ('CORRECTION', 'SETTLEMENT') AND amount <> 0));
ALTER TABLE portfolio_cash_events DROP CONSTRAINT ck_portfolio_cash_events_type;
ALTER TABLE portfolio_cash_events ADD CONSTRAINT ck_portfolio_cash_events_type
    CHECK (event_type IN ('OPENING', 'DEPOSIT', 'WITHDRAWAL', 'CORRECTION', 'SETTLEMENT'));
ALTER TABLE portfolio_cash_events DROP CONSTRAINT uq_portfolio_cash_events_dividend;
ALTER TABLE portfolio_cash_events DROP COLUMN dividend_id;
DROP TABLE IF EXISTS portfolio_dividends;
