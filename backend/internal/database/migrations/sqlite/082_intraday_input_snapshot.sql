-- +goose Up
-- 盤中逐檔存證保存當輪的輸入快照（T-091）。欄位說明見 postgres 版與 docs/database-schema.md。
-- 型別跟 candles（REAL／INTEGER）與同表的 last_bar_ts（DATETIME）相同。SQLite 一次只能加一欄。
ALTER TABLE intraday_symbol_runs ADD COLUMN snap_bars        INTEGER  NULL;
ALTER TABLE intraday_symbol_runs ADD COLUMN snap_last_ts     DATETIME NULL;
ALTER TABLE intraday_symbol_runs ADD COLUMN snap_last_open   REAL     NULL;
ALTER TABLE intraday_symbol_runs ADD COLUMN snap_last_high   REAL     NULL;
ALTER TABLE intraday_symbol_runs ADD COLUMN snap_last_low    REAL     NULL;
ALTER TABLE intraday_symbol_runs ADD COLUMN snap_last_close  REAL     NULL;
ALTER TABLE intraday_symbol_runs ADD COLUMN snap_last_volume INTEGER  NULL;
ALTER TABLE intraday_symbol_runs ADD COLUMN snap_prefix_fp   TEXT     NULL;

-- +goose Down
ALTER TABLE intraday_symbol_runs DROP COLUMN snap_prefix_fp;
ALTER TABLE intraday_symbol_runs DROP COLUMN snap_last_volume;
ALTER TABLE intraday_symbol_runs DROP COLUMN snap_last_close;
ALTER TABLE intraday_symbol_runs DROP COLUMN snap_last_low;
ALTER TABLE intraday_symbol_runs DROP COLUMN snap_last_high;
ALTER TABLE intraday_symbol_runs DROP COLUMN snap_last_open;
ALTER TABLE intraday_symbol_runs DROP COLUMN snap_last_ts;
ALTER TABLE intraday_symbol_runs DROP COLUMN snap_bars;
