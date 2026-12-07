package bouncereplay

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/trading/backend/internal/store"
)

// LoadOptions：窗口與暖身、起始歷史的範圍。
type LoadOptions struct {
	From, To time.Time // data_at ∈ [From, To)
	// WarmupDays 只給補充重播（LoadFixed）用；Load 的暖身依根數取（T-091：窗口開始之前的最後 Lookback 根）。
	WarmupDays  int
	HistoryDays int // signals 起始歷史往前取幾天（預設 7）
}

type evalRow struct {
	RunID       uint64           `db:"run_id"`
	Symbol      string           `db:"symbol"`
	DataAt      time.Time        `db:"data_at"`
	EvalAt      store.NullTime   `db:"eval_at"`
	LastBarTS   store.NullTime   `db:"last_bar_ts"`
	Fingerprint store.NullString `db:"fingerprint"`
	EvalStatus  string           `db:"eval_status"`
	EvalCause   store.NullString `db:"eval_cause"`
	// T-091 的快照存證
	SnapBars   store.NullInt64   `db:"snap_bars"`
	SnapLastTS store.NullTime    `db:"snap_last_ts"`
	SnapOpen   store.NullFloat64 `db:"snap_last_open"`
	SnapHigh   store.NullFloat64 `db:"snap_last_high"`
	SnapLow    store.NullFloat64 `db:"snap_last_low"`
	SnapClose  store.NullFloat64 `db:"snap_last_close"`
	SnapVolume store.NullInt64   `db:"snap_last_volume"`
	SnapPrefix store.NullString  `db:"snap_prefix_fp"`
}

// snapshot 把存證欄位組回 Snapshot：欄位要全有（根數 ≥ 1），只有一部分是資料錯誤。
func (r evalRow) snapshot() (*Snapshot, error) {
	all := r.SnapBars.Valid && r.SnapLastTS.Valid && r.SnapOpen.Valid && r.SnapHigh.Valid && r.SnapLow.Valid &&
		r.SnapClose.Valid && r.SnapVolume.Valid && r.SnapPrefix.Valid
	none := !r.SnapBars.Valid && !r.SnapLastTS.Valid && !r.SnapOpen.Valid && !r.SnapHigh.Valid && !r.SnapLow.Valid &&
		!r.SnapClose.Valid && !r.SnapVolume.Valid && !r.SnapPrefix.Valid
	switch {
	case none:
		return nil, nil
	case !all || r.SnapBars.Int64 < 1:
		return nil, fmt.Errorf("run %d %s：快照存證只有一部分欄位（或根數 < 1）", r.RunID, r.Symbol)
	}
	return &Snapshot{
		Bars: int(r.SnapBars.Int64),
		Last: store.Candle{Symbol: r.Symbol, Timeframe: Timeframe, Timestamp: r.SnapLastTS.Time,
			Open: r.SnapOpen.Float64, High: r.SnapHigh.Float64, Low: r.SnapLow.Float64, Close: r.SnapClose.Float64,
			Volume: r.SnapVolume.Int64},
		PrefixFP: r.SnapPrefix.String,
	}, nil
}

// Load 從隔離的來源庫（live 交接資料還原進來的 database，唯讀）讀出重播的輸入。
func Load(ctx context.Context, src *sqlx.DB, o LoadOptions) (*Input, error) {
	if o.WarmupDays <= 0 {
		o.WarmupDays = 4
	}
	if o.HistoryDays <= 0 {
		o.HistoryDays = 7
	}
	in := &Input{From: o.From, To: o.To, Candles: map[string][]store.Candle{}}

	var rows []evalRow
	if err := src.SelectContext(ctx, &rows, src.Rebind(`
		SELECT s.run_id, s.symbol, s.data_at, s.eval_at, s.last_bar_ts, s.fingerprint, s.eval_status, s.eval_cause,
		       s.snap_bars, s.snap_last_ts, s.snap_last_open, s.snap_last_high, s.snap_last_low, s.snap_last_close,
		       s.snap_last_volume, s.snap_prefix_fp
		FROM intraday_symbol_runs s
		JOIN intraday_rounds r ON r.run_id = s.run_id
		WHERE s.source = 'scheduled' AND r.source = 'scheduled'
		  AND s.data_at >= ? AND s.data_at < ?
		  AND s.eval_status IS NOT NULL AND s.eval_status <> 'not_evaluated'
		ORDER BY s.eval_at, s.symbol`), o.From, o.To); err != nil {
		return nil, fmt.Errorf("load evals: %w", err)
	}
	symbols := map[string]bool{}
	for _, r := range rows {
		if !r.EvalAt.Valid || !r.LastBarTS.Valid {
			return nil, fmt.Errorf("run %d %s：評估過卻沒有 eval_at 或 last_bar_ts", r.RunID, r.Symbol)
		}
		snap, err := r.snapshot()
		if err != nil {
			return nil, err
		}
		in.Evals = append(in.Evals, Eval{
			RunID: r.RunID, Symbol: r.Symbol, DataAt: r.DataAt, EvalAt: r.EvalAt.Time, LastBarTS: r.LastBarTS.Time,
			Fingerprint: r.Fingerprint.String, EvalStatus: r.EvalStatus, EvalCause: r.EvalCause.String, Snap: snap,
		})
		symbols[r.Symbol] = true
	}
	sort.SliceStable(in.Evals, func(i, j int) bool { return in.Evals[i].EvalAt.Before(in.Evals[j].EvalAt) })

	for sym := range symbols {
		cs, err := loadCandles(ctx, src, sym, o.From, o.To)
		if err != nil {
			return nil, fmt.Errorf("load candles %s: %w", sym, err)
		}
		in.Candles[sym] = cs
	}

	syms := make([]string, 0, len(symbols))
	for s := range symbols {
		syms = append(syms, s)
	}
	sort.Strings(syms)
	if len(syms) > 0 {
		q, args, err := sqlx.In(`
			SELECT id, symbol, signal_type, direction, price, volume, COALESCE(vol_ratio, 0) AS vol_ratio,
			       COALESCE(resistance, 0) AS resistance, COALESCE(support, 0) AS support, COALESCE(trend, '') AS trend,
			       COALESCE(note, '') AS note, strength, chip_signal, ts, created_at
			FROM signals
			WHERE symbol IN (?) AND created_at >= ? AND created_at < ?
			ORDER BY created_at, id`, syms, o.From.AddDate(0, 0, -o.HistoryDays), o.To)
		if err != nil {
			return nil, err
		}
		if err := src.SelectContext(ctx, &in.Signals, src.Rebind(q), args...); err != nil {
			return nil, fmt.Errorf("load signals: %w", err)
		}
	}
	return in, nil
}

const candleCols = `SELECT id, symbol, timeframe, open, high, low, close, volume, amount, ts, adj_factor, vol_factor FROM candles`

// loadCandles 依根數暖身（T-091 計畫書 3.3）：窗口開始之前的最後 Lookback 根，加上窗口內的 1 分 K（依時間升冪）。
// ⛔ 不用日曆日：窗口前遇到長假也取得滿。
func loadCandles(ctx context.Context, src *sqlx.DB, sym string, from, to time.Time) ([]store.Candle, error) {
	var pre, in []store.Candle
	if err := src.SelectContext(ctx, &pre, src.Rebind(candleCols+` WHERE symbol=? AND timeframe=? AND ts < ? ORDER BY ts DESC LIMIT ?`),
		sym, Timeframe, from, Lookback); err != nil {
		return nil, err
	}
	if err := src.SelectContext(ctx, &in, src.Rebind(candleCols+` WHERE symbol=? AND timeframe=? AND ts >= ? AND ts <= ? ORDER BY ts`),
		sym, Timeframe, from, to); err != nil {
		return nil, err
	}
	out := make([]store.Candle, 0, len(pre)+len(in))
	for i := len(pre) - 1; i >= 0; i-- {
		out = append(out, pre[i])
	}
	return append(out, in...), nil
}

type roundRow struct {
	RunID            uint64         `db:"run_id"`
	Source           string         `db:"source"`
	ScheduledAt      time.Time      `db:"scheduled_at"`
	LockAt           store.NullTime `db:"lock_acquired_at"`
	FinishedAt       store.NullTime `db:"exec_finished_at"`
	Outcome          string         `db:"outcome"`
	EvidenceFailures int            `db:"evidence_failures"`
	JobStatus        string         `db:"job_status"`
	SymbolsTotal     int            `db:"symbols_total"`
}

type roundSymRow struct {
	RunID      uint64 `db:"run_id"`
	Symbol     string `db:"symbol"`
	DataStatus string `db:"data_status"`
	HasEval    bool   `db:"has_eval"`
}

// LoadRounds 讀完整性檢查（3.5）要的 DB 紀錄：窗口內的所有輪次（盤中與手動補抓，含逐檔列的完整性欄位），
// 以及盤中 job_runs 裡⛔ 沒有 intraday_rounds 的那幾筆。
func LoadRounds(ctx context.Context, src *sqlx.DB, from, to time.Time) ([]RoundRec, []OrphanJob, error) {
	var rr []roundRow
	if err := src.SelectContext(ctx, &rr, src.Rebind(`
		SELECT r.run_id, r.source, r.scheduled_at, r.lock_acquired_at, r.exec_finished_at, r.outcome, r.evidence_failures,
		       COALESCE(j.status, '') AS job_status, COALESCE(j.symbols_total, 0) AS symbols_total
		FROM intraday_rounds r LEFT JOIN job_runs j ON j.id = r.run_id
		WHERE r.scheduled_at >= ? AND r.scheduled_at < ?
		ORDER BY r.scheduled_at, r.run_id`), from, to); err != nil {
		return nil, nil, fmt.Errorf("load rounds: %w", err)
	}
	var sr []roundSymRow
	if err := src.SelectContext(ctx, &sr, src.Rebind(`
		SELECT s.run_id, s.symbol, s.data_status, (s.eval_status IS NOT NULL) AS has_eval
		FROM intraday_symbol_runs s JOIN intraday_rounds r ON r.run_id = s.run_id
		WHERE r.scheduled_at >= ? AND r.scheduled_at < ?`), from, to); err != nil {
		return nil, nil, fmt.Errorf("load round symbols: %w", err)
	}
	rows := map[uint64][]RowRec{}
	for _, x := range sr {
		rows[x.RunID] = append(rows[x.RunID], RowRec{Symbol: x.Symbol, DataStatus: x.DataStatus, HasEval: x.HasEval})
	}
	out := make([]RoundRec, 0, len(rr))
	for _, r := range rr {
		out = append(out, RoundRec{RunID: r.RunID, Source: r.Source, ScheduledAt: r.ScheduledAt, LockAt: r.LockAt,
			FinishedAt: r.FinishedAt, Outcome: r.Outcome, EvidenceFailures: r.EvidenceFailures, JobStatus: r.JobStatus,
			SymbolsTotal: r.SymbolsTotal, Rows: rows[r.RunID]})
	}
	var oj []struct {
		ID        uint64    `db:"id"`
		Status    string    `db:"status"`
		Error     string    `db:"error"`
		StartedAt time.Time `db:"started_at"`
	}
	if err := src.SelectContext(ctx, &oj, src.Rebind(`
		SELECT j.id, j.status, COALESCE(j.error, '') AS error, j.started_at
		FROM job_runs j LEFT JOIN intraday_rounds r ON r.run_id = j.id
		WHERE j.job_name = 'intraday' AND r.run_id IS NULL AND j.started_at >= ? AND j.started_at < ?
		ORDER BY j.started_at, j.id`), from, to); err != nil {
		return nil, nil, fmt.Errorf("load orphan jobs: %w", err)
	}
	var orphans []OrphanJob
	for _, j := range oj {
		orphans = append(orphans, OrphanJob{RunID: j.ID, Status: j.Status, Error: j.Error, StartedAt: j.StartedAt})
	}
	return out, orphans, nil
}
