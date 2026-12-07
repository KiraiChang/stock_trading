-- +goose Up
-- 現金與資金異動帳本（T-098）。欄位說明見 postgres 版與 docs/plans/t098-portfolio-cash-ledger.md 7.1.1。
CREATE TABLE portfolio_cash_accounts (
    id                   BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    portfolio_id         BIGINT UNSIGNED NOT NULL,
    currency             VARCHAR(3)      NOT NULL,
    projected_balance    DECIMAL(18,4)   NOT NULL DEFAULT 0,
    version              BIGINT          NOT NULL DEFAULT 1,
    last_event_id        BIGINT UNSIGNED NULL,
    opening_effective_at DATETIME(6)     NOT NULL,
    created_by_user_id   BIGINT UNSIGNED NULL,
    created_at           DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at           DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_portfolio_cash_accounts_portfolio_currency (portfolio_id, currency),
    CONSTRAINT fk_portfolio_cash_accounts_portfolio FOREIGN KEY (portfolio_id) REFERENCES portfolios(id),
    CONSTRAINT ck_portfolio_cash_accounts_balance CHECK (projected_balance >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE position_trade_settlements (
    id                   BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    portfolio_id         BIGINT UNSIGNED NOT NULL,
    trade_event_id       BIGINT UNSIGNED NOT NULL,
    currency             VARCHAR(3)      NOT NULL,
    direction            VARCHAR(8)      NOT NULL,
    amount               DECIMAL(18,4)   NOT NULL,
    expected_settle_date DATE            NOT NULL,
    status               VARCHAR(12)     NOT NULL,
    cash_event_id        BIGINT UNSIGNED NULL,
    cancel_event_id      BIGINT UNSIGNED NULL,
    cancel_request_hash  CHAR(64)        NULL,
    cancelled_by_user_id BIGINT UNSIGNED NULL,
    idempotency_key      VARCHAR(64)     NOT NULL,
    request_hash         CHAR(64)        NOT NULL,
    created_by_user_id   BIGINT UNSIGNED NULL,
    version              BIGINT          NOT NULL DEFAULT 1,
    created_at           DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at           DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_position_trade_settlements_trade (trade_event_id),
    UNIQUE KEY uq_position_trade_settlements_key (portfolio_id, idempotency_key),
    INDEX idx_position_trade_settlements_portfolio_status (portfolio_id, status, expected_settle_date),
    CONSTRAINT fk_position_trade_settlements_portfolio FOREIGN KEY (portfolio_id) REFERENCES portfolios(id),
    CONSTRAINT fk_position_trade_settlements_trade FOREIGN KEY (trade_event_id) REFERENCES position_transactions(id),
    CONSTRAINT fk_position_trade_settlements_cancel FOREIGN KEY (cancel_event_id) REFERENCES position_transactions(id),
    CONSTRAINT ck_position_trade_settlements_direction CHECK (direction IN ('PAY', 'RECEIVE')),
    CONSTRAINT ck_position_trade_settlements_amount CHECK (amount > 0),
    CONSTRAINT ck_position_trade_settlements_status CHECK (status IN ('PENDING', 'SETTLED', 'CANCELLED')),
    CONSTRAINT ck_position_trade_settlements_settled CHECK ((status = 'SETTLED') = (cash_event_id IS NOT NULL)),
    CONSTRAINT ck_position_trade_settlements_cancelled CHECK ((status = 'CANCELLED') = (cancel_event_id IS NOT NULL))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE portfolio_cash_events (
    id              BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    account_id      BIGINT UNSIGNED NOT NULL,
    portfolio_id    BIGINT UNSIGNED NOT NULL,
    currency        VARCHAR(3)      NOT NULL,
    event_type      VARCHAR(16)     NOT NULL,
    amount          DECIMAL(18,4)   NOT NULL,
    effective_at    DATETIME(6)     NOT NULL,
    effective_seq   INT             NOT NULL DEFAULT 0,
    recorded_at     DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    actor_user_id   BIGINT UNSIGNED NULL,
    idempotency_key VARCHAR(64)     NOT NULL,
    request_hash    CHAR(64)        NOT NULL,
    reason          TEXT            NOT NULL,
    evidence        TEXT            NOT NULL,
    settlement_id   BIGINT UNSIGNED NULL,
    ref_event_id    BIGINT UNSIGNED NULL,
    UNIQUE KEY uq_portfolio_cash_events_key (account_id, idempotency_key),
    UNIQUE KEY uq_portfolio_cash_events_settlement (settlement_id),
    INDEX idx_portfolio_cash_events_account_effective (account_id, effective_at, effective_seq, id),
    CONSTRAINT fk_portfolio_cash_events_account FOREIGN KEY (account_id) REFERENCES portfolio_cash_accounts(id),
    CONSTRAINT fk_portfolio_cash_events_portfolio FOREIGN KEY (portfolio_id) REFERENCES portfolios(id),
    CONSTRAINT fk_portfolio_cash_events_settlement FOREIGN KEY (settlement_id) REFERENCES position_trade_settlements(id),
    CONSTRAINT fk_portfolio_cash_events_ref FOREIGN KEY (ref_event_id) REFERENCES portfolio_cash_events(id),
    CONSTRAINT ck_portfolio_cash_events_type
        CHECK (event_type IN ('OPENING', 'DEPOSIT', 'WITHDRAWAL', 'CORRECTION', 'SETTLEMENT')),
    CONSTRAINT ck_portfolio_cash_events_settlement CHECK ((event_type = 'SETTLEMENT') = (settlement_id IS NOT NULL)),
    CONSTRAINT ck_portfolio_cash_events_seq CHECK (effective_seq >= 0),
    CONSTRAINT ck_portfolio_cash_events_sign CHECK (
        (event_type = 'OPENING' AND amount >= 0) OR
        (event_type = 'DEPOSIT' AND amount > 0) OR
        (event_type = 'WITHDRAWAL' AND amount < 0) OR
        (event_type IN ('CORRECTION', 'SETTLEMENT') AND amount <> 0))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

ALTER TABLE position_transactions ADD COLUMN cancels_event_id BIGINT UNSIGNED NULL;
CREATE UNIQUE INDEX uq_position_transactions_cancels_event ON position_transactions (cancels_event_id);
ALTER TABLE position_transactions
    ADD CONSTRAINT fk_position_transactions_cancels FOREIGN KEY (cancels_event_id) REFERENCES position_transactions(id);

-- +goose Down
ALTER TABLE position_transactions DROP FOREIGN KEY fk_position_transactions_cancels;
DROP INDEX uq_position_transactions_cancels_event ON position_transactions;
ALTER TABLE position_transactions DROP COLUMN cancels_event_id;
DROP TABLE IF EXISTS portfolio_cash_events;
DROP TABLE IF EXISTS position_trade_settlements;
DROP TABLE IF EXISTS portfolio_cash_accounts;
