package signal

import (
	"context"
	"testing"
	"time"

	"github.com/trading/backend/internal/indicator"
	"github.com/trading/backend/internal/store"
	"go.uber.org/zap"
)

// I-142：支撐不是兩位小數時（價位叢集的平均），引擎在判重之前就定成兩位小數；
// 候選、寫進 signals 的列、廣播出去的值都相同。之後**另一個行程**（沒有保留鎖）再評估同一根 K 棒，DB 判重要擋下。
func TestEngineQuantisesLevelsBeforeDedupAndInsert(t *testing.T) {
	ctx := context.Background()
	// supportBounceOnlyCandles：最後一根量能正常，⛔ 不會先判成 VOLUME_SPIKE（那樣 Support 會留在 0，測不到量化——實作審查 P3-3）。
	candles := supportBounceOnlyCandles()
	for i := range candles {
		if candles[i].Low == 100 {
			candles[i].Low = 100.003 // 叢集平均會帶三位以上的小數
		}
	}
	build := func(repo store.SignalRepo, now time.Time) *Engine {
		cr := &dedupCandleRepo{candles: candles}
		ind := indicator.NewEngine(cr, dedupIndicatorRepo{}, &store.RedisClient{}, zap.NewNop())
		e := NewEngine(cr, repo, &store.RedisClient{}, ind, dedupChipRepo{}, zap.NewNop())
		e.SetEmissionStoreForTest(newFakeRedis())
		e.SetClockForTest(func() time.Time { return now })
		return e
	}
	repo := &dedupSignalRepo{}
	e := build(repo, time.Now())
	var broadcast *store.Signal
	e.BroadcastFn = func(_ string, s *store.Signal) { c := *s; broadcast = &c }

	res, err := e.EvaluateWithResult(ctx, dedupSymbol, "1d")
	if err != nil || !res.SignalGenerated {
		t.Fatalf("fixture 要觸發：err=%v res=%+v", err, res)
	}
	if res.Signal.SignalType != "SUPPORT_BOUNCE" {
		t.Fatalf("fixture 要觸發 SUPPORT_BOUNCE，得到 %s", res.Signal.SignalType)
	}
	sup := res.Signal.Support
	if sup != 100.00 || canonicalPrice(sup) != "100.00" {
		t.Fatalf("支撐（叢集平均約 100.003）要定成 100.00：%v", sup)
	}
	if len(repo.inserted) != 1 || repo.inserted[0].Support != sup || broadcast == nil || broadcast.Support != sup {
		t.Fatalf("寫入與廣播要是同一個兩位小數值：候選 %v、寫入 %+v、廣播 %+v", sup, repo.inserted, broadcast)
	}

	// 隔 18 小時（保留鎖早就過期；新的行程也沒有本機保留）再評估同一根 K 棒：DB 判重擋下。
	e2 := build(repo, time.Now().Add(18*time.Hour))
	res2, err := e2.EvaluateWithResult(ctx, dedupSymbol, "1d")
	if err != nil || res2.SignalGenerated || !res2.Suppressed || res2.SuppressedBy != SuppressedByDB {
		t.Fatalf("同一根 K 棒要被 DB 判重擋下：err=%v res=%+v", err, res2)
	}
}
