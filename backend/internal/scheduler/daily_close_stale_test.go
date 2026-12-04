package scheduler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/trading/backend/internal/config"
	"github.com/trading/backend/internal/indicator"
	"github.com/trading/backend/internal/market"
	"github.com/trading/backend/internal/signal"
	"github.com/trading/backend/internal/store"
	"github.com/trading/backend/pkg/timeutil"
)

// I-142：daily_close 只評估最新 1d K 棒是今天的標的（docs/plans/i142-daily-close-stale-candle-and-dedup.md 第三節 A、C）。

// dailyLatestStub 是 daily_close 讀「最新 1d K 棒」的替身：每檔回指定的 K 棒或錯誤。
type dailyLatestStub struct {
	store.CandleRepo
	latest map[string]*store.Candle
	errs   map[string]error
}

func (d *dailyLatestStub) GetLatest(_ context.Context, symbol, timeframe string) (*store.Candle, error) {
	if timeframe != "1d" {
		return nil, fmt.Errorf("timeframe 要是 1d，得到 %s", timeframe)
	}
	if err, ok := d.errs[symbol]; ok {
		return nil, err
	}
	if c, ok := d.latest[symbol]; ok {
		return c, nil
	}
	return nil, sql.ErrNoRows
}

// evalTrackingCandles 是訊號引擎讀 K 棒的替身：記下被評估的標的，回平盤資料（⛔ 不觸發訊號）。
type evalTrackingCandles struct {
	store.CandleRepo
	mu        sync.Mutex
	evaluated map[string]int
}

func (e *evalTrackingCandles) GetLatestN(_ context.Context, symbol, _ string, _ int) ([]store.Candle, error) {
	e.mu.Lock()
	e.evaluated[symbol]++
	e.mu.Unlock()
	return flatCandles(130), nil
}

// failingDailySource：指定的標的抓取失敗，其餘回空（BulkInsert 什麼都不寫）。
type failingDailySource struct {
	universeSourceStub
	fail map[string]bool
}

func (f *failingDailySource) FetchDailyCandles(ctx context.Context, symbol string, from, to time.Time) ([]market.Candle, error) {
	if f.fail[symbol] {
		return nil, errors.New("upstream 500")
	}
	return f.universeSourceStub.FetchDailyCandles(ctx, symbol, from, to)
}

type dailyCloseHarness struct {
	s       *Scheduler
	jobRuns *schedulerJobRunRepoStub
	tracked *evalTrackingCandles
	logs    *observer.ObservedLogs
}

func newDailyCloseHarness(t *testing.T, symbols []string, latest *dailyLatestStub, fail map[string]bool) *dailyCloseHarness {
	t.Helper()
	tracked := &evalTrackingCandles{evaluated: map[string]int{}}
	ind := indicator.NewEngine(tracked, evalIndicatorRepo{}, &store.RedisClient{}, zap.NewNop())
	sigEng := signal.NewEngine(tracked, nil, &store.RedisClient{}, ind, evalChipRepo{}, zap.NewNop())
	jobRuns := &schedulerJobRunRepoStub{}
	core, logs := observer.New(zapcore.InfoLevel)
	s := New(
		market.NewFetcher(&failingDailySource{fail: fail}, &universeCandleStub{}, zap.NewNop()),
		sigEng, &schedulerWatchlistStub{symbols: symbols}, jobRuns, nil, nil, nil, "", nil, "", false,
		nil, nil, nil, nil, config.SREvaluationConfig{}, false, zap.New(core),
	)
	s.srZoneRepo = &schedulerSRZoneRepoStub{}
	if latest != nil {
		s.SetDailyCandles(latest)
	}
	return &dailyCloseHarness{s: s, jobRuns: jobRuns, tracked: tracked, logs: logs}
}

// candleChecks 回 daily close candle check 的逐檔紀錄（symbol → reason／evaluate／latest／run_id）。
func (h *dailyCloseHarness) candleChecks(t *testing.T) map[string]map[string]interface{} {
	t.Helper()
	out := map[string]map[string]interface{}{}
	for _, e := range h.logs.FilterMessage("daily close candle check").All() {
		f := e.ContextMap()
		sym, _ := f["symbol"].(string)
		if _, dup := out[sym]; dup {
			t.Fatalf("同一檔記了兩次：%s", sym)
		}
		out[sym] = f
	}
	return out
}

func dailyCandleAt(day time.Time) *store.Candle {
	return &store.Candle{Timeframe: "1d", Timestamp: day}
}

func TestDailyCloseSkipsSymbolsWithoutTodaysCandle(t *testing.T) {
	today := timeutil.TodayTaipei()
	latest := &dailyLatestStub{
		latest: map[string]*store.Candle{
			"0050": dailyCandleAt(today),
			"2330": dailyCandleAt(today.AddDate(0, 0, -1)), // 上游晚發布：仍是前一天
			"3630": dailyCandleAt(today.AddDate(0, 0, -3)),
			"2454": dailyCandleAt(today.UTC()), // 同一刻的 UTC 表示：台北日期仍是今天
		},
		// 5490：一根都沒有（sql.ErrNoRows）
	}
	h := newDailyCloseHarness(t, []string{"0050", "2330", "2454", "3630", "5490"}, latest, map[string]bool{"2330": true})
	h.s.RunDailyClose()

	if got := h.tracked.evaluated; got["0050"] == 0 || got["2454"] == 0 || got["2330"] != 0 || got["3630"] != 0 || got["5490"] != 0 {
		t.Fatalf("只評估最新 K 棒是今天的：%v", got)
	}
	f := h.jobRuns.finished[0]
	// 2330 抓取失敗（fetch_failed，算失敗）＋讀到前一天（stale_candle，⛔ 不算失敗）：兩個事實都記、聯集只算一次。
	if f.status != "partial" || f.symbolsTotal != 5 || f.symbolsFailed != 1 {
		t.Fatalf("2330 抓取失敗 → partial、5/1，得到 %+v", f)
	}
	want := "stale_candle:3 (2330:not_today, 3630:not_today, 5490:no_candle)"
	if !strings.Contains(f.errMsg, want) || !strings.Contains(f.errMsg, "fetch_failed:1 (2330:") {
		t.Fatalf("摘要要有 %q 與 fetch_failed，得到 %q", want, f.errMsg)
	}
	checks := h.candleChecks(t)
	if len(checks) != 5 {
		t.Fatalf("每一檔都要一則 daily close candle check（＝symbols_total 5），得到 %d", len(checks))
	}
	expect := map[string]struct {
		reason   string
		evaluate bool
		latest   string
	}{
		"0050": {"today", true, today.Format("2006-01-02")},
		"2454": {"today", true, today.Format("2006-01-02")},
		"2330": {"not_today", false, today.AddDate(0, 0, -1).Format("2006-01-02")},
		"3630": {"not_today", false, today.AddDate(0, 0, -3).Format("2006-01-02")},
		"5490": {"no_candle", false, ""},
	}
	for sym, w := range expect {
		c := checks[sym]
		if c["reason"] != w.reason || c["evaluate"] != w.evaluate || c["latest"] != w.latest || c["run_id"] != uint64(1) {
			t.Errorf("%s：得到 %v，要 %+v、run_id 1", sym, c, w)
		}
	}
	done := h.logs.FilterMessage("daily close job completed").All()
	if len(done) != 1 || done[0].ContextMap()["stale"] != int64(3) {
		t.Fatalf("結尾要帶 stale 檔數 3：%v", done)
	}
}

func TestDailyCloseStaleOnlyIsSuccess(t *testing.T) {
	today := timeutil.TodayTaipei()
	h := newDailyCloseHarness(t, []string{"0050", "2330"}, &dailyLatestStub{latest: map[string]*store.Candle{
		"0050": dailyCandleAt(today), "2330": dailyCandleAt(today.AddDate(0, 0, -1)),
	}}, nil)
	h.s.RunDailyClose()
	f := h.jobRuns.finished[0]
	if f.status != "success" || f.symbolsFailed != 0 || f.errMsg != "stale_candle:1 (2330:not_today)" {
		t.Fatalf("只有跳過的標的：success、0 失敗、error 只有 stale_candle 段，得到 %+v", f)
	}
}

func TestDailyCloseNoStaleNoFailureIsCleanSuccess(t *testing.T) {
	today := timeutil.TodayTaipei()
	h := newDailyCloseHarness(t, []string{"0050", "2330"}, &dailyLatestStub{latest: map[string]*store.Candle{
		"0050": dailyCandleAt(today), "2330": dailyCandleAt(today),
	}}, nil)
	h.s.RunDailyClose()
	if f := h.jobRuns.finished[0]; f.status != "success" || f.errMsg != "" {
		t.Fatalf("零檔跳過、沒有其他失敗或降級：success、error 空白，得到 %+v", f)
	}
}

func TestDailyCloseCandleLookupFailureIsAFailureNotStale(t *testing.T) {
	today := timeutil.TodayTaipei()
	t.Run("一檔查詢故障 → partial、evaluate_failed，⛔ 不在 stale_candle", func(t *testing.T) {
		h := newDailyCloseHarness(t, []string{"0050", "2330"}, &dailyLatestStub{
			latest: map[string]*store.Candle{"0050": dailyCandleAt(today)},
			errs:   map[string]error{"2330": errors.New("dial tcp: connection refused")},
		}, nil)
		h.s.RunDailyClose()
		f := h.jobRuns.finished[0]
		if f.status != "partial" || f.symbolsFailed != 1 || !strings.Contains(f.errMsg, "evaluate_failed:1 (2330:conn_refused)") ||
			strings.Contains(f.errMsg, "stale_candle") {
			t.Fatalf("查詢故障要算失敗、⛔ 不算跳過：%+v", f)
		}
		if h.tracked.evaluated["2330"] != 0 {
			t.Fatal("查詢故障的那一檔⛔ 不評估")
		}
		if c := h.candleChecks(t)["2330"]; c["reason"] != "lookup_failed" || c["evaluate"] != false {
			t.Fatalf("逐檔紀錄要是 lookup_failed：%v", c)
		}
	})
	t.Run("11 檔都查詢故障 → failed、evaluate_failed:11、明細只列前 10 檔", func(t *testing.T) {
		var syms []string
		errs := map[string]error{}
		for i := 0; i < 11; i++ {
			s := fmt.Sprintf("%04d", 1101+i)
			syms = append(syms, s)
			errs[s] = errors.New("dial tcp: connection refused")
		}
		h := newDailyCloseHarness(t, syms, &dailyLatestStub{errs: errs}, nil)
		h.s.RunDailyClose()
		f := h.jobRuns.finished[0]
		if f.status != "failed" || f.symbolsTotal != 11 || f.symbolsFailed != 11 || !strings.HasPrefix(f.errMsg, "evaluate_failed:11 (") {
			t.Fatalf("全部查詢故障要 failed、11/11、evaluate_failed:11，得到 %+v", f)
		}
		sorted := append([]string(nil), syms...)
		sort.Strings(sorted)
		for i, s := range sorted {
			listed := strings.Contains(f.errMsg, s+":conn_refused")
			if (i < 10) != listed {
				t.Fatalf("明細要恰好是排序後的前 10 檔（第 %d 個 %s listed=%v）：%q", i+1, s, listed, f.errMsg)
			}
		}
		n := 0
		for _, c := range h.candleChecks(t) {
			if c["reason"] == "lookup_failed" {
				n++
			}
		}
		if n != 11 {
			t.Fatalf("逐檔紀錄要有 11 則 lookup_failed（摘要拆不出完整筆數，從逐檔紀錄計數），得到 %d", n)
		}
	})
}

func TestDailyCloseWithoutDailyCandlesEvaluatesAsBefore(t *testing.T) {
	h := newDailyCloseHarness(t, []string{"0050", "2330"}, nil, nil) // 沒接線
	h.s.RunDailyClose()
	if h.tracked.evaluated["0050"] == 0 || h.tracked.evaluated["2330"] == 0 {
		t.Fatalf("沒接線時照舊評估每一檔：%v", h.tracked.evaluated)
	}
	if n := h.logs.FilterMessage("daily close candle check").Len(); n != 0 {
		t.Fatalf("沒接線時⛔ 不記逐檔紀錄，得到 %d", n)
	}
}
