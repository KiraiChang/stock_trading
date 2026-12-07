package store

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

// T-091：輸入快照的 8 個欄位寫入後讀回（含 NULL）。三個讀取路徑（逐輪列出、最新一列、上一次成功評估）都帶得到。
func TestIntradaySnapshotColumnsRoundTrip(t *testing.T) {
	ctx := context.Background()
	repo := newIntradayEvidenceTestRepo(t)
	t0 := time.Date(2026, 12, 8, 1, 5, 0, 0, time.UTC)
	last := t0.Add(-time.Minute)

	with := symRow(20, "A", IntradaySourceScheduled, "written", "fp-a", t0)
	with.LastBarTS = NullTime{NullTime: sql.NullTime{Time: t0.Add(-16 * time.Minute), Valid: true}} // 可以跟 snap_last_ts 不同
	with.SnapBars = NullInt64{NullInt64: sql.NullInt64{Int64: 120, Valid: true}}
	with.SnapLastTS = NullTime{NullTime: sql.NullTime{Time: last, Valid: true}}
	with.SnapLastOpen = NullFloat64{NullFloat64: sql.NullFloat64{Float64: 1234.5, Valid: true}}
	with.SnapLastHigh = NullFloat64{NullFloat64: sql.NullFloat64{Float64: 1240, Valid: true}}
	with.SnapLastLow = NullFloat64{NullFloat64: sql.NullFloat64{Float64: 1230.25, Valid: true}}
	with.SnapLastClose = NullFloat64{NullFloat64: sql.NullFloat64{Float64: 1235.75, Valid: true}}
	with.SnapLastVolume = NullInt64{NullInt64: sql.NullInt64{Int64: 9876543210, Valid: true}}
	with.SnapPrefixFP = ns("prefix-a")
	without := symRow(20, "B", IntradaySourceScheduled, "fetch_failed", "", t0)

	if err := repo.InsertSymbolRuns(ctx, []IntradaySymbolRun{with, without}); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateSymbolEval(ctx, 20, "A", t0.Add(time.Second), IntradayEvalNoSignal, ""); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListSymbolRuns(ctx, 20)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	check := func(name string, a IntradaySymbolRun) {
		t.Helper()
		if a.SnapBars.Int64 != 120 || !a.SnapLastTS.Time.Equal(last) || a.SnapLastOpen.Float64 != 1234.5 ||
			a.SnapLastHigh.Float64 != 1240 || a.SnapLastLow.Float64 != 1230.25 || a.SnapLastClose.Float64 != 1235.75 ||
			a.SnapLastVolume.Int64 != 9876543210 || a.SnapPrefixFP.String != "prefix-a" {
			t.Fatalf("%s：讀回的快照欄位 = %+v", name, a)
		}
		if a.LastBarTS.Time.Equal(a.SnapLastTS.Time) {
			t.Fatalf("%s：last_bar_ts 與 snap_last_ts 各自保存，⛔ 不互相覆蓋", name)
		}
	}
	check("ListSymbolRuns", rows[0])
	b := rows[1]
	if b.SnapBars.Valid || b.SnapLastTS.Valid || b.SnapLastOpen.Valid || b.SnapLastHigh.Valid || b.SnapLastLow.Valid ||
		b.SnapLastClose.Valid || b.SnapLastVolume.Valid || b.SnapPrefixFP.Valid {
		t.Fatalf("沒有快照的列應全是 NULL，得到 %+v", b)
	}
	latest, err := repo.LatestSymbolRuns(ctx, IntradaySourceScheduled, []string{"A"})
	if err != nil {
		t.Fatal(err)
	}
	check("LatestSymbolRuns", latest["A"])
	ok, err := repo.LastSuccessfulEvals(ctx, []string{"A"})
	if err != nil {
		t.Fatal(err)
	}
	check("LastSuccessfulEvals", ok["A"])
}
