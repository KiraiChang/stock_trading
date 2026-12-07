-- +goose Up
-- 盤中逐檔存證保存當輪的輸入快照（T-091）。欄位說明見 postgres 版與 docs/database-schema.md。
-- 時間型別跟同表的 last_bar_ts 相同（DATETIME(3)），價格與成交量跟 candles 相同。
ALTER TABLE intraday_symbol_runs
    ADD COLUMN snap_bars        INTEGER       NULL,
    ADD COLUMN snap_last_ts     DATETIME(3)   NULL,
    ADD COLUMN snap_last_open   DECIMAL(10,2) NULL,
    ADD COLUMN snap_last_high   DECIMAL(10,2) NULL,
    ADD COLUMN snap_last_low    DECIMAL(10,2) NULL,
    ADD COLUMN snap_last_close  DECIMAL(10,2) NULL,
    ADD COLUMN snap_last_volume BIGINT        NULL,
    ADD COLUMN snap_prefix_fp   VARCHAR(64)   NULL;

-- +goose Down
ALTER TABLE intraday_symbol_runs
    DROP COLUMN snap_prefix_fp,
    DROP COLUMN snap_last_volume,
    DROP COLUMN snap_last_close,
    DROP COLUMN snap_last_low,
    DROP COLUMN snap_last_high,
    DROP COLUMN snap_last_open,
    DROP COLUMN snap_last_ts,
    DROP COLUMN snap_bars;
