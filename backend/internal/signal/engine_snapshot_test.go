package signal

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/trading/backend/internal/config"
	"github.com/trading/backend/internal/database"
	"github.com/trading/backend/internal/indicator"
	"github.com/trading/backend/internal/store"
)

// readCountingCandles 數 GetLatestN；fail 時讀取回錯誤（證明有沒有讀 DB）。
type readCountingCandles struct {
	store.CandleRepo
	reads atomic.Int32
	fail  bool
}

func (c *readCountingCandles) GetLatestN(ctx context.Context, symbol, tf string, n int) ([]store.Candle, error) {
	c.reads.Add(1)
	if c.fail {
		return nil, errors.New("⛔ 不該讀 DB")
	}
	return c.CandleRepo.GetLatestN(ctx, symbol, tf, n)
}

func newSnapshotTestEngine(t *testing.T) (*Engine, *readCountingCandles) {
	t.Helper()
	tmp, err := os.CreateTemp("", "signal-snapshot-test-*.db")
	if err != nil {
		t.Fatal(err)
	}
	tmp.Close()
	t.Cleanup(func() { os.Remove(tmp.Name()) })
	db, err := store.NewDB(config.DatabaseConfig{Driver: "sqlite", DSN: tmp.Name()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.RunMigrations(context.Background(), db, "sqlite", zap.NewNop()); err != nil {
		t.Fatal(err)
	}
	cc := &readCountingCandles{CandleRepo: store.NewCandleRepo(db)}
	rdb := store.NewRedis(store.DisabledRedisConfig())
	ind := indicator.NewEngine(cc, store.NewIndicatorRepo(db), rdb, zap.NewNop())
	return NewEngine(cc, store.NewSignalRepo(db), rdb, ind, store.NewChipScoreRepo(db), zap.NewNop()), cc
}

// T-091：EvaluateOptions.Candles 有值時，指標與訊號判斷都用它、⛔ 不讀 DB；結果跟「同一份 K 棒、照舊讀 DB」相同。
func TestEngineEvaluatesGivenCandlesWithoutReading(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := breakoutCandles("BRK", base)

	viaRead, readRepo := newSnapshotTestEngine(t)
	seedCandles(t, readRepo.CandleRepo, cs)
	want, err := viaRead.EvaluateWithResult(context.Background(), "BRK", "1d")
	if err != nil || want.Candidate == nil {
		t.Fatalf("前置：照舊讀 DB 應有候選，得到 %+v（err=%v）", want, err)
	}
	if readRepo.reads.Load() == 0 {
		t.Fatal("前置：照舊的路徑應讀 DB")
	}

	given, noRead := newSnapshotTestEngine(t)
	noRead.fail = true
	got, err := given.EvaluateWithOptions(context.Background(), "BRK", "1d", EvaluateOptions{Candles: cs})
	if err != nil {
		t.Fatalf("給了 K 棒就⛔ 不該讀 DB：%v", err)
	}
	if got.Candidate == nil {
		t.Fatal("同一份 K 棒應有同一個候選")
	}
	w, g := want.Candidate, got.Candidate
	if g.SignalType != w.SignalType || g.Direction != w.Direction || g.Price != w.Price ||
		g.Support != w.Support || g.Resistance != w.Resistance || !g.Timestamp.Equal(w.Timestamp) {
		t.Fatalf("候選不同\n got=%+v\nwant=%+v", g, w)
	}
	if got.SignalGenerated != want.SignalGenerated {
		t.Fatalf("送出結果不同：got=%v want=%v", got.SignalGenerated, want.SignalGenerated)
	}
}

// 給的 K 棒超過 100 根時，訊號判斷只取最後 100 根（跟自己讀的範圍相同）。
func TestEngineGivenCandlesUsesLast100ForSignals(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := breakoutCandles("BRK", base.Add(200*24*time.Hour))
	// 前面墊 100 根很早的平盤（共 137 根）：給 120 根時，訊號判斷只取最後 100 根，跟自己讀 100 根的範圍相同，
	// 結果也要相同（取錯範圍時，平盤的位置不同會讓支撐壓力不同）。
	var pad []store.Candle
	for i := 0; i < 100; i++ {
		pad = append(pad, store.Candle{Symbol: "BRK", Timeframe: "1d", Open: 500, High: 500, Low: 500, Close: 500,
			Volume: 1000, Timestamp: base.Add(time.Duration(i) * 24 * time.Hour)})
	}
	all := append(pad, cs...)

	viaRead, readRepo := newSnapshotTestEngine(t)
	seedCandles(t, readRepo.CandleRepo, all)
	want, err := viaRead.EvaluateWithResult(context.Background(), "BRK", "1d")
	if err != nil {
		t.Fatal(err)
	}

	given, noRead := newSnapshotTestEngine(t)
	noRead.fail = true
	got, err := given.EvaluateWithOptions(context.Background(), "BRK", "1d", EvaluateOptions{Candles: all[len(all)-120:]})
	if err != nil {
		t.Fatal(err)
	}
	if (want.Candidate == nil) != (got.Candidate == nil) {
		t.Fatalf("候選有無不同：want=%+v got=%+v", want.Candidate, got.Candidate)
	}
	if want.Candidate != nil && (got.Candidate.Support != want.Candidate.Support || got.Candidate.Resistance != want.Candidate.Resistance) {
		t.Fatalf("支撐壓力應相同：want=%+v got=%+v", want.Candidate, got.Candidate)
	}
}
