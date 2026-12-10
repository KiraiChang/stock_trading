-- T-098 帳務盤點（PostgreSQL，唯讀）：live 啟用前與重升版前，由專人用 psql 執行。
-- 規格見 docs/plans/t098-portfolio-cash-ledger.md 第三節第 6 點與 7.3.1 C 第 7 項；
-- 使用方式見 docs/development-workflow.md「T-098 帳務盤點」。
--
-- 整份包在 READ ONLY 的交易裡（REPEATABLE READ：各份清單來自同一個快照），最後 ROLLBACK；⛔ 不寫任何資料。
-- 三份清單：
--   settlement_gaps   期初切點（含）之後、缺待交割列、未撤銷的 BUY／SELL（跟 API 的 /settlements/gaps 同一個條件）。
--                     要逐筆核對：有效成交補建待交割（已實際交割的再確認現金），錯登成交撤銷。
--   cancelled_trades  已有 TRADE_CANCELLED 的原成交與撤銷事件。舊版（T-098 之前）在這些標的寫入時重放會失敗、
--                     整筆回滾（預期行為）；⛔ 不能為了恢復舊版寫入而刪除撤銷事件或改成舊版認得的類型。
--   overdue_dividends 預計發放日早於今天（台北日期）、仍待入帳（沒有撤銷、沒有 DIVIDEND 現金事件）的股利權利
--                     （T-098 7.4；跟 API 的 GET /dividends 的 overdue 同一個條件）。要逐筆核對：已入帳的補確認入帳，
--                     發放日延後的照舊等，公司取消的撤銷。
-- 每個查詢以「-- @query 名稱」開頭、以分號結尾（scripts/test-cash-ledger-pg.sh 的測試依這個格式讀）。

BEGIN TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY;

-- @query settlement_gaps
SELECT a.portfolio_id,
       t.id AS trade_event_id,
       t.symbol,
       t.event_type,
       t.occurred_at,
       t.shares,
       t.price,
       t.fee,
       t.tax,
       CASE WHEN t.event_type = 'BUY' THEN 'PAY' ELSE 'RECEIVE' END AS direction,
       CASE WHEN t.event_type = 'BUY' THEN round(t.shares * t.price, 4) + t.fee
            ELSE round(t.shares * t.price, 4) - t.fee - t.tax END AS amount,
       a.opening_effective_at AS cutoff
FROM portfolio_cash_accounts a
JOIN position_transactions t
  ON t.portfolio_id = a.portfolio_id
 AND t.event_type IN ('BUY', 'SELL')
 AND t.occurred_at >= a.opening_effective_at
LEFT JOIN position_trade_settlements s ON s.trade_event_id = t.id
WHERE s.id IS NULL
  AND NOT EXISTS (SELECT 1 FROM position_transactions c WHERE c.cancels_event_id = t.id)
ORDER BY a.portfolio_id, t.occurred_at, t.id;

-- @query cancelled_trades
SELECT c.portfolio_id,
       c.symbol,
       c.cancels_event_id AS trade_event_id,
       c.id AS cancel_event_id,
       c.occurred_at AS cancelled_at,
       c.note AS reason,
       s.id AS settlement_id,
       s.status AS settlement_status
FROM position_transactions c
LEFT JOIN position_trade_settlements s ON s.trade_event_id = c.cancels_event_id
WHERE c.event_type = 'TRADE_CANCELLED'
ORDER BY c.portfolio_id, c.symbol, c.id;

-- @query overdue_dividends
SELECT d.portfolio_id,
       d.id AS dividend_id,
       d.symbol,
       d.ex_date,
       d.expected_pay_date,
       d.expected_amount
FROM portfolio_dividends d
WHERE d.entry_type = 'ENTITLEMENT'
  AND d.expected_pay_date < (now() AT TIME ZONE 'Asia/Taipei')::date
  AND NOT EXISTS (SELECT 1 FROM portfolio_dividends c WHERE c.cancels_dividend_id = d.id)
  AND NOT EXISTS (SELECT 1 FROM portfolio_cash_events e WHERE e.dividend_id = d.id)
ORDER BY d.portfolio_id, d.expected_pay_date, d.id;

ROLLBACK;
