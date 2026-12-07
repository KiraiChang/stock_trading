-- +goose Up
SET LOCAL lock_timeout = '5s';
-- 盤中逐檔存證保存當輪的輸入快照（T-091）。現況規格見 docs/database-schema.md 的 intraday_symbol_runs。
--
-- 要解的問題：live 每一輪讀到的最後一根 1 分 K 多半還沒收完，之後被 upsert 成最終值；只存指紋的話，
-- 事後⛔ 沒有辦法還原當時的輸入，I-140 的重播只能拿最終值，逐筆對帳的覆蓋率上不去（2026-11 預檢 57.3%）。
-- 存快照的最後一根與「去掉最後一根之後」的前段指紋：重播用前段的最終值＋這裡的最後一根重建輸入，
-- 前段指紋對不上＝較早的 K 棒被事後修訂（⛔ 不存整份快照，2026-12-04 使用者裁決）。
--
-- 價格與成交量的型別跟 candles 相同：讀回來的 float64 跟從 candles 讀到的一樣，重算的指紋才會相同。
-- 全部可為 NULL、沒有預設值：written 以外、讀不到快照、以及 T-091 之前的列都是 NULL（舊資料⛔ 不回填）。
-- ⚠️ snap_last_ts（快照的最後一根）跟 last_bar_ts（本輪上游回傳的最後一根）可以不同，⛔ 不互相覆蓋。
ALTER TABLE intraday_symbol_runs
    ADD COLUMN snap_bars        INTEGER       NULL,
    ADD COLUMN snap_last_ts     TIMESTAMPTZ   NULL,
    ADD COLUMN snap_last_open   DECIMAL(10,2) NULL,
    ADD COLUMN snap_last_high   DECIMAL(10,2) NULL,
    ADD COLUMN snap_last_low    DECIMAL(10,2) NULL,
    ADD COLUMN snap_last_close  DECIMAL(10,2) NULL,
    ADD COLUMN snap_last_volume BIGINT        NULL,
    ADD COLUMN snap_prefix_fp   VARCHAR(64)   NULL;

-- +goose Down
SET LOCAL lock_timeout = '5s';
ALTER TABLE intraday_symbol_runs
    DROP COLUMN snap_prefix_fp,
    DROP COLUMN snap_last_volume,
    DROP COLUMN snap_last_close,
    DROP COLUMN snap_last_low,
    DROP COLUMN snap_last_high,
    DROP COLUMN snap_last_open,
    DROP COLUMN snap_last_ts,
    DROP COLUMN snap_bars;
