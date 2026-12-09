-- +goose Up
-- 現金與資金異動帳本（T-098）。欄位說明見 postgres 版與 docs/plans/t098-portfolio-cash-ledger.md 7.1.1。
-- ⚠️ SQLite 只用在單元測試：DECIMAL(18,4) 是 NUMERIC affinity、小數存成浮點；有效數字 15 位以內讀回轉
-- decimal 是原值（7.1.1 記為測試環境的限制）。
CREATE TABLE portfolio_cash_accounts (
    id                   INTEGER       PRIMARY KEY AUTOINCREMENT,
    portfolio_id         INTEGER       NOT NULL REFERENCES portfolios(id),
    currency             TEXT          NOT NULL,
    projected_balance    DECIMAL(18,4) NOT NULL DEFAULT 0,
    version              INTEGER       NOT NULL DEFAULT 1,
    last_event_id        INTEGER       NULL,
    opening_effective_at DATETIME      NOT NULL,
    created_by_user_id   INTEGER       NULL,
    created_at           DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at           DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_portfolio_cash_accounts_portfolio_currency UNIQUE (portfolio_id, currency),
    CONSTRAINT ck_portfolio_cash_accounts_balance CHECK (projected_balance >= 0)
);

CREATE TABLE position_trade_settlements (
    id                   INTEGER       PRIMARY KEY AUTOINCREMENT,
    portfolio_id         INTEGER       NOT NULL REFERENCES portfolios(id),
    trade_event_id       INTEGER       NOT NULL REFERENCES position_transactions(id),
    currency             TEXT          NOT NULL,
    direction            TEXT          NOT NULL,
    amount               DECIMAL(18,4) NOT NULL,
    expected_settle_date DATE          NOT NULL,
    status               TEXT          NOT NULL,
    cash_event_id        INTEGER       NULL,
    cancel_event_id      INTEGER       NULL REFERENCES position_transactions(id),
    cancel_request_hash  TEXT          NULL,
    cancelled_by_user_id INTEGER       NULL,
    idempotency_key      TEXT          NOT NULL,
    request_hash         TEXT          NOT NULL,
    created_by_user_id   INTEGER       NULL,
    version              INTEGER       NOT NULL DEFAULT 1,
    created_at           DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at           DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_position_trade_settlements_trade UNIQUE (trade_event_id),
    CONSTRAINT uq_position_trade_settlements_key UNIQUE (portfolio_id, idempotency_key),
    CONSTRAINT ck_position_trade_settlements_direction CHECK (direction IN ('PAY', 'RECEIVE')),
    CONSTRAINT ck_position_trade_settlements_amount CHECK (amount > 0),
    CONSTRAINT ck_position_trade_settlements_status CHECK (status IN ('PENDING', 'SETTLED', 'CANCELLED')),
    CONSTRAINT ck_position_trade_settlements_settled CHECK ((status = 'SETTLED') = (cash_event_id IS NOT NULL)),
    CONSTRAINT ck_position_trade_settlements_cancelled CHECK ((status = 'CANCELLED') = (cancel_event_id IS NOT NULL))
);
CREATE INDEX idx_position_trade_settlements_portfolio_status
    ON position_trade_settlements (portfolio_id, status, expected_settle_date);

CREATE TABLE portfolio_cash_events (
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
    ref_event_id    INTEGER       NULL REFERENCES portfolio_cash_events(id),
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
CREATE INDEX idx_portfolio_cash_events_account_effective
    ON portfolio_cash_events (account_id, effective_at, effective_seq, id);

-- ⚠️ SQLite 的 ADD COLUMN 加不了 UNIQUE，用唯一索引；也⛔ 不加 REFERENCES（DROP COLUMN 會被外鍵擋）。
ALTER TABLE position_transactions ADD COLUMN cancels_event_id INTEGER NULL;
CREATE UNIQUE INDEX uq_position_transactions_cancels_event ON position_transactions (cancels_event_id);

-- portfolio 級冪等登記（T-098 7.2）：說明見 postgres/083。
CREATE TABLE ledger_requests (
    id                   INTEGER      PRIMARY KEY AUTOINCREMENT,
    portfolio_id         INTEGER      NOT NULL REFERENCES portfolios(id),
    idempotency_key      TEXT         NOT NULL,
    operation            TEXT         NOT NULL,
    request_hash         TEXT         NOT NULL,
    status               TEXT         NOT NULL,
    result_kind          TEXT         NULL,
    result_id            INTEGER      NULL,
    code                 TEXT         NULL,
    message              TEXT         NULL,
    details              TEXT         NULL,
    actor_user_id        INTEGER      NULL,
    operation_created_at DATETIME     NOT NULL,
    created_at           DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_ledger_requests_key UNIQUE (portfolio_id, idempotency_key),
    CONSTRAINT ck_ledger_requests_status CHECK (status IN ('SUCCEEDED', 'REJECTED')),
    CONSTRAINT ck_ledger_requests_outcome CHECK (
        (status = 'SUCCEEDED' AND result_kind IS NOT NULL AND result_id IS NOT NULL AND code IS NULL) OR
        (status = 'REJECTED' AND code IS NOT NULL AND result_kind IS NULL AND result_id IS NULL))
);
CREATE INDEX idx_ledger_requests_created_at ON ledger_requests (created_at);

-- +goose Down
DROP TABLE IF EXISTS ledger_requests;
DROP INDEX IF EXISTS uq_position_transactions_cancels_event;
ALTER TABLE position_transactions DROP COLUMN cancels_event_id;
DROP TABLE IF EXISTS portfolio_cash_events;
DROP TABLE IF EXISTS position_trade_settlements;
DROP TABLE IF EXISTS portfolio_cash_accounts;
