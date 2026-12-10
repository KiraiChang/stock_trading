-- +goose Up
-- 人工現金股利（T-098 7.4）。欄位說明見 postgres 版與 docs/plans/t098-portfolio-cash-ledger.md 7.4.1。
-- SQLite 改不了 CHECK，portfolio_cash_events 要重建（照 060 的做法，保留資料）。
-- 重建表的自我外鍵 ref_event_id 要指向重建表本身（_new／_old），改名時 SQLite 會一起改成正式表名。
-- ⛔ 不能指向正式表名：DROP 舊表的隱含 DELETE 會把重建表裡的更正記成外鍵違規，commit 時失敗
-- （實作審查第 1 輪 P2：帳本有一筆引用其他現金事件的 CORRECTION，Up 與 Down 都報 FOREIGN KEY constraint failed）。
-- 外鍵檢查仍延到 commit（defer_foreign_keys），commit 前改名完成。
PRAGMA defer_foreign_keys = ON;
CREATE TABLE portfolio_dividends (
    id                  INTEGER       PRIMARY KEY AUTOINCREMENT,
    portfolio_id        INTEGER       NOT NULL REFERENCES portfolios(id),
    currency            TEXT          NOT NULL,
    entry_type          TEXT          NOT NULL,
    symbol              TEXT          NULL,
    ex_date             DATE          NULL,
    expected_pay_date   DATE          NULL,
    expected_amount     DECIMAL(18,4) NULL,
    gross_amount        DECIMAL(18,4) NULL,
    deduction_note      TEXT          NOT NULL DEFAULT '',
    cancels_dividend_id INTEGER       NULL REFERENCES portfolio_dividends(id),
    reason              TEXT          NOT NULL,
    evidence            TEXT          NOT NULL,
    idempotency_key     TEXT          NOT NULL,
    request_hash        TEXT          NOT NULL,
    created_by_user_id  INTEGER       NULL,
    created_at          DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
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

CREATE TABLE portfolio_cash_events_new (
    id              INTEGER       PRIMARY KEY AUTOINCREMENT,
    account_id      INTEGER       NOT NULL REFERENCES portfolio_cash_accounts(id),
    portfolio_id    INTEGER       NOT NULL REFERENCES portfolios(id),
    currency        TEXT          NOT NULL,
    event_type      TEXT          NOT NULL,
    amount          DECIMAL(18,4) NOT NULL,
    effective_at    DATETIME      NOT NULL,
    effective_seq   INTEGER       NOT NULL DEFAULT 0,
    recorded_at     DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
    actor_user_id   INTEGER       NULL,
    idempotency_key TEXT          NOT NULL,
    request_hash    TEXT          NOT NULL,
    reason          TEXT          NOT NULL,
    evidence        TEXT          NOT NULL,
    settlement_id   INTEGER       NULL REFERENCES position_trade_settlements(id),
    ref_event_id    INTEGER       NULL REFERENCES portfolio_cash_events_new(id),
    dividend_id     INTEGER       NULL REFERENCES portfolio_dividends(id),
    CONSTRAINT uq_portfolio_cash_events_key UNIQUE (account_id, idempotency_key),
    CONSTRAINT uq_portfolio_cash_events_settlement UNIQUE (settlement_id),
    CONSTRAINT uq_portfolio_cash_events_dividend UNIQUE (dividend_id),
    CONSTRAINT ck_portfolio_cash_events_type
        CHECK (event_type IN ('OPENING', 'DEPOSIT', 'WITHDRAWAL', 'CORRECTION', 'SETTLEMENT', 'DIVIDEND')),
    CONSTRAINT ck_portfolio_cash_events_settlement CHECK ((event_type = 'SETTLEMENT') = (settlement_id IS NOT NULL)),
    CONSTRAINT ck_portfolio_cash_events_dividend CHECK ((event_type = 'DIVIDEND') = (dividend_id IS NOT NULL)),
    CONSTRAINT ck_portfolio_cash_events_seq CHECK (effective_seq >= 0),
    CONSTRAINT ck_portfolio_cash_events_sign CHECK (
        (event_type = 'OPENING' AND amount >= 0) OR
        (event_type IN ('DEPOSIT', 'DIVIDEND') AND amount > 0) OR
        (event_type = 'WITHDRAWAL' AND amount < 0) OR
        (event_type IN ('CORRECTION', 'SETTLEMENT') AND amount <> 0))
);
INSERT INTO portfolio_cash_events_new (id, account_id, portfolio_id, currency, event_type, amount, effective_at, effective_seq, recorded_at, actor_user_id, idempotency_key, request_hash, reason, evidence, settlement_id, ref_event_id)
    SELECT id, account_id, portfolio_id, currency, event_type, amount, effective_at, effective_seq, recorded_at, actor_user_id, idempotency_key, request_hash, reason, evidence, settlement_id, ref_event_id FROM portfolio_cash_events;
DROP TABLE portfolio_cash_events;
ALTER TABLE portfolio_cash_events_new RENAME TO portfolio_cash_events;
CREATE INDEX idx_portfolio_cash_events_account_effective
    ON portfolio_cash_events (account_id, effective_at, effective_seq, id);

-- +goose Down
-- ⛔ 不在有股利資料時降版（7.4.1 v0.36）：第一個語句先數股利資料，有任何一列就讓 CHECK 失敗、整個 Down 回滾，
-- 在任何正式表的 DDL 之前停下（暫存表只在這個交易裡）。
DROP TABLE IF EXISTS temp.t098_084_down_guard;
CREATE TEMP TABLE t098_084_down_guard (dividend_rows INTEGER CHECK (dividend_rows = 0));
INSERT INTO t098_084_down_guard
    SELECT (SELECT COUNT(*) FROM portfolio_dividends) + (SELECT COUNT(*) FROM portfolio_cash_events WHERE event_type = 'DIVIDEND');
DROP TABLE t098_084_down_guard;
PRAGMA defer_foreign_keys = ON;
CREATE TABLE portfolio_cash_events_old (
    id              INTEGER       PRIMARY KEY AUTOINCREMENT,
    account_id      INTEGER       NOT NULL REFERENCES portfolio_cash_accounts(id),
    portfolio_id    INTEGER       NOT NULL REFERENCES portfolios(id),
    currency        TEXT          NOT NULL,
    event_type      TEXT          NOT NULL,
    amount          DECIMAL(18,4) NOT NULL,
    effective_at    DATETIME      NOT NULL,
    effective_seq   INTEGER       NOT NULL DEFAULT 0,
    recorded_at     DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
    actor_user_id   INTEGER       NULL,
    idempotency_key TEXT          NOT NULL,
    request_hash    TEXT          NOT NULL,
    reason          TEXT          NOT NULL,
    evidence        TEXT          NOT NULL,
    settlement_id   INTEGER       NULL REFERENCES position_trade_settlements(id),
    ref_event_id    INTEGER       NULL REFERENCES portfolio_cash_events_old(id),
    CONSTRAINT uq_portfolio_cash_events_key UNIQUE (account_id, idempotency_key),
    CONSTRAINT uq_portfolio_cash_events_settlement UNIQUE (settlement_id),
    CONSTRAINT ck_portfolio_cash_events_type
        CHECK (event_type IN ('OPENING', 'DEPOSIT', 'WITHDRAWAL', 'CORRECTION', 'SETTLEMENT')),
    CONSTRAINT ck_portfolio_cash_events_settlement CHECK ((event_type = 'SETTLEMENT') = (settlement_id IS NOT NULL)),
    CONSTRAINT ck_portfolio_cash_events_seq CHECK (effective_seq >= 0),
    CONSTRAINT ck_portfolio_cash_events_sign CHECK (
        (event_type = 'OPENING' AND amount >= 0) OR
        (event_type = 'DEPOSIT' AND amount > 0) OR
        (event_type = 'WITHDRAWAL' AND amount < 0) OR
        (event_type IN ('CORRECTION', 'SETTLEMENT') AND amount <> 0))
);
INSERT INTO portfolio_cash_events_old (id, account_id, portfolio_id, currency, event_type, amount, effective_at, effective_seq, recorded_at, actor_user_id, idempotency_key, request_hash, reason, evidence, settlement_id, ref_event_id)
    SELECT id, account_id, portfolio_id, currency, event_type, amount, effective_at, effective_seq, recorded_at, actor_user_id, idempotency_key, request_hash, reason, evidence, settlement_id, ref_event_id FROM portfolio_cash_events;
DROP TABLE portfolio_cash_events;
ALTER TABLE portfolio_cash_events_old RENAME TO portfolio_cash_events;
CREATE INDEX idx_portfolio_cash_events_account_effective
    ON portfolio_cash_events (account_id, effective_at, effective_seq, id);
DROP TABLE IF EXISTS portfolio_dividends;
