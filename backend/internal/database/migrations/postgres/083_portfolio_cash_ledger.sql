-- +goose Up
SET LOCAL lock_timeout = '5s';
-- 現金與資金異動帳本（T-098）。規格見 docs/plans/t098-portfolio-cash-ledger.md 7.1.1；
-- 完成後歸檔到 docs/database-schema.md。
--
-- 金額一律 NUMERIC(18,4)（跟持股帳一致，使用者 2026-12-07 裁決）；Go 端用 shopspring/decimal。
-- 加總與非負重放在 Go 用 decimal 做，⛔ 不在 SQL 裡加總金額。
-- actor／created_by 欄位只存 user id、⛔ 不設 FK（帳務證據要保留到使用者刪除之後）。

-- 每 portfolio／幣別一列。沒有這一列＝現金帳尚未初始化（期初確認為零也會有一列、餘額 0）。
CREATE TABLE portfolio_cash_accounts (
    id                   BIGSERIAL     PRIMARY KEY,
    portfolio_id         BIGINT        NOT NULL REFERENCES portfolios(id),
    currency             VARCHAR(3)    NOT NULL,
    projected_balance    NUMERIC(18,4) NOT NULL DEFAULT 0,
    version              BIGINT        NOT NULL DEFAULT 1,
    last_event_id        BIGINT        NULL,
    opening_effective_at TIMESTAMPTZ   NOT NULL,
    created_by_user_id   BIGINT        NULL,
    created_at           TIMESTAMPTZ   NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at           TIMESTAMPTZ   NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_portfolio_cash_accounts_portfolio_currency UNIQUE (portfolio_id, currency),
    CONSTRAINT ck_portfolio_cash_accounts_balance CHECK (projected_balance >= 0)
);

-- 成交的應收／應付。一筆成交最多一列；交割後 status=SETTLED、撤銷後 status=CANCELLED。
CREATE TABLE position_trade_settlements (
    id                   BIGSERIAL     PRIMARY KEY,
    portfolio_id         BIGINT        NOT NULL REFERENCES portfolios(id),
    trade_event_id       BIGINT        NOT NULL REFERENCES position_transactions(id),
    currency             VARCHAR(3)    NOT NULL,
    direction            VARCHAR(8)    NOT NULL,
    amount               NUMERIC(18,4) NOT NULL,
    expected_settle_date DATE          NOT NULL,
    status               VARCHAR(12)   NOT NULL,
    cash_event_id        BIGINT        NULL,
    cancel_event_id      BIGINT        NULL REFERENCES position_transactions(id),
    cancel_request_hash  CHAR(64)      NULL,
    cancelled_by_user_id BIGINT        NULL,
    idempotency_key      VARCHAR(64)   NOT NULL,
    request_hash         CHAR(64)      NOT NULL,
    created_by_user_id   BIGINT        NULL,
    version              BIGINT        NOT NULL DEFAULT 1,
    created_at           TIMESTAMPTZ   NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at           TIMESTAMPTZ   NOT NULL DEFAULT CURRENT_TIMESTAMP,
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

-- 現金事件。amount 帶正負（實際變動）；重放依 effective_at → 期初最前 → effective_seq → id。
CREATE TABLE portfolio_cash_events (
    id              BIGSERIAL     PRIMARY KEY,
    account_id      BIGINT        NOT NULL REFERENCES portfolio_cash_accounts(id),
    portfolio_id    BIGINT        NOT NULL REFERENCES portfolios(id),
    currency        VARCHAR(3)    NOT NULL,
    event_type      VARCHAR(16)   NOT NULL,
    amount          NUMERIC(18,4) NOT NULL,
    effective_at    TIMESTAMPTZ   NOT NULL,
    effective_seq   INTEGER       NOT NULL DEFAULT 0,
    recorded_at     TIMESTAMPTZ   NOT NULL DEFAULT CURRENT_TIMESTAMP,
    actor_user_id   BIGINT        NULL,
    idempotency_key VARCHAR(64)   NOT NULL,
    request_hash    CHAR(64)      NOT NULL,
    reason          TEXT          NOT NULL,
    evidence        TEXT          NOT NULL,
    settlement_id   BIGINT        NULL REFERENCES position_trade_settlements(id),
    ref_event_id    BIGINT        NULL REFERENCES portfolio_cash_events(id),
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

-- TRADE_CANCELLED 指向被撤銷的原成交；一筆原成交最多一筆撤銷。舊版 INSERT 有列欄位名、⛔ 不受影響。
ALTER TABLE position_transactions ADD COLUMN cancels_event_id BIGINT NULL REFERENCES position_transactions(id);
CREATE UNIQUE INDEX uq_position_transactions_cancels_event ON position_transactions (cancels_event_id);

-- portfolio 級冪等登記（T-098 7.2，計畫書 v0.19）：一把鍵一列，⛔ 不分端點；成功（附結果參照）與拒絕都登記。
-- 所有帳務寫入在 portfolio 鎖內先查這張表：同操作同指紋回原結果或原拒絕，換操作或異指紋回衝突。
-- 拒絕首版⛔ 不清理（清除條件要先定義鍵與 operation_created_at 的綁定，見 docs/todo.md）。
CREATE TABLE ledger_requests (
    id                   BIGSERIAL    PRIMARY KEY,
    portfolio_id         BIGINT       NOT NULL REFERENCES portfolios(id),
    idempotency_key      VARCHAR(64)  NOT NULL,
    operation            VARCHAR(32)  NOT NULL,
    request_hash         CHAR(64)     NOT NULL,
    status               VARCHAR(10)  NOT NULL,
    result_kind          VARCHAR(24)  NULL,
    result_id            BIGINT       NULL,
    code                 VARCHAR(40)  NULL,
    message              TEXT         NULL,
    details              TEXT         NULL,
    actor_user_id        BIGINT       NULL,
    operation_created_at TIMESTAMPTZ  NOT NULL,
    created_at           TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_ledger_requests_key UNIQUE (portfolio_id, idempotency_key),
    CONSTRAINT ck_ledger_requests_status CHECK (status IN ('SUCCEEDED', 'REJECTED')),
    CONSTRAINT ck_ledger_requests_outcome CHECK (
        (status = 'SUCCEEDED' AND result_kind IS NOT NULL AND result_id IS NOT NULL AND code IS NULL) OR
        (status = 'REJECTED' AND code IS NOT NULL AND result_kind IS NULL AND result_id IS NULL))
);
CREATE INDEX idx_ledger_requests_created_at ON ledger_requests (created_at);

-- +goose Down
SET LOCAL lock_timeout = '5s';
DROP TABLE IF EXISTS ledger_requests;
DROP INDEX IF EXISTS uq_position_transactions_cancels_event;
ALTER TABLE position_transactions DROP COLUMN IF EXISTS cancels_event_id;
DROP TABLE IF EXISTS portfolio_cash_events;
DROP TABLE IF EXISTS position_trade_settlements;
DROP TABLE IF EXISTS portfolio_cash_accounts;
