package main

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/trading/backend/internal/database"
	"github.com/trading/backend/internal/indicator"
	"github.com/trading/backend/internal/signal"
	"github.com/trading/backend/internal/store"
)

// I-140 計畫書 v1.4 第十一節：production 的盤中 1 分 K SUPPORT_BOUNCE 用 B。
// 規則是 Engine 的內部選項、沒有環境變數：被誤改回 A 時其他測試都照樣通過，只有這裡會紅。
// 要退回 A 是裁決層級的變更：改 productionDedupPolicy、這個檔與計畫書一起改。

func TestProductionDedupPolicyIsB(t *testing.T) {
	if productionDedupPolicy != signal.DedupIntradayBounceBySymbol {
		t.Fatalf("productionDedupPolicy = %v，I-140 v1.4 裁決是 B（DedupIntradayBounceBySymbol）", productionDedupPolicy)
	}
	if got := dedupPolicyName(productionDedupPolicy); got != "B" {
		t.Fatalf("啟動 log 的規則名稱 = %q，要是 B", got)
	}
	if got := dedupPolicyName(signal.DedupPriceKey); got != "A" {
		t.Fatalf("DedupPriceKey 的名稱 = %q，要是 A", got)
	}
}

// TestMainBuildsSignalEngineOnlyViaHelper 讀 main.go 的 AST：服務的訊號引擎只能由 newSignalEngine 建立，
// 規則只在 newSignalEngine 裡設定，main 剛好呼叫它一次。行為由下面的 TestServiceEngine… 用 newSignalEngine 實跑驗證；
// 這支守住「main 用的就是那個 helper」（直接 signal.NewEngine 或在別處另設規則都會紅）。
func TestMainBuildsSignalEngineOnlyViaHelper(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatalf("parse main.go failed: %v", err)
	}
	type site struct{ fn, what string }
	var sites []site
	for _, d := range file.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch fun := call.Fun.(type) {
			case *ast.SelectorExpr:
				if x, ok := fun.X.(*ast.Ident); ok && x.Name == "signal" && fun.Sel.Name == "NewEngine" {
					sites = append(sites, site{fd.Name.Name, "signal.NewEngine"})
				}
				if fun.Sel.Name == "SetDedupPolicy" {
					arg := ""
					if len(call.Args) == 1 {
						if id, ok := call.Args[0].(*ast.Ident); ok {
							arg = id.Name
						}
					}
					sites = append(sites, site{fd.Name.Name, "SetDedupPolicy(" + arg + ")"})
				}
			case *ast.Ident:
				if fun.Name == "newSignalEngine" {
					sites = append(sites, site{fd.Name.Name, "newSignalEngine"})
				}
			}
			return true
		})
	}
	want := map[site]int{
		{"newSignalEngine", "signal.NewEngine"}:                      1,
		{"newSignalEngine", "SetDedupPolicy(productionDedupPolicy)"}: 1,
		{"main", "newSignalEngine"}:                                  1,
	}
	got := map[site]int{}
	for _, s := range sites {
		got[s]++
	}
	if len(got) != len(want) {
		t.Fatalf("main.go 的引擎建立與規則設定 = %v，要剛好是 %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("main.go 的引擎建立與規則設定 = %v，要剛好是 %v", got, want)
		}
	}
}

const dedupTestSymbol = "T140B"

// bounceBars 造 120 根 1 分 K 的「支撐反彈」：反覆在 support 觸底，最後一根探到 support、收在上半部、量能正常
// （跟 internal/signal 的 supportBounceOnlyCandles 同形狀，價位平移）。
func bounceBars(start time.Time, support float64) []store.Candle {
	out := make([]store.Candle, 0, 120)
	for i := 0; i < 119; i++ {
		low := support
		if i%3 != 0 {
			low = support + 1.5
		}
		out = append(out, store.Candle{
			Symbol: dedupTestSymbol, Timeframe: "1m",
			Open: support + 3, High: support + 5, Low: low, Close: support + 4,
			Volume: 1000, Timestamp: start.Add(time.Duration(i) * time.Minute),
		})
	}
	out = append(out, store.Candle{
		Symbol: dedupTestSymbol, Timeframe: "1m",
		Open: support + 1, High: support + 5, Low: support, Close: support + 4.5,
		Volume: 1000, Timestamp: start.Add(119 * time.Minute),
	})
	return out
}

type bounceEnv struct {
	candles store.CandleRepo
	signals store.SignalRepo
	ind     *indicator.Engine
	chips   store.ChipScoreRepo
	count   func() int
}

func newBounceEnv(t *testing.T) bounceEnv {
	t.Helper()
	dc := tempSQLite(t)
	db, err := store.NewDB(dc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.RunMigrations(context.Background(), db, "sqlite", zap.NewNop()); err != nil {
		t.Fatal(err)
	}
	candles := store.NewCandleRepo(db)
	return bounceEnv{
		candles: candles,
		signals: store.NewSignalRepo(db),
		ind:     indicator.NewEngine(candles, store.NewIndicatorRepo(db), &store.RedisClient{}, zap.NewNop()),
		chips:   store.NewChipScoreRepo(db),
		count: func() int {
			var n int
			if err := db.Get(&n, "SELECT COUNT(*) FROM signals WHERE symbol = ? AND signal_type = 'SUPPORT_BOUNCE' AND timeframe = '1m'", dedupTestSymbol); err != nil {
				t.Fatal(err)
			}
			return n
		},
	}
}

// runTwoBounces：先送出支撐 100 的反彈，再補一段支撐 102（相距 2%）的 K 棒、立刻評估第二次（實際時間 15 分鐘內）。
// 回傳第二次的結果與兩次之後的 SUPPORT_BOUNCE 列數。
func runTwoBounces(t *testing.T, env bounceEnv, e *signal.Engine) (*signal.EvaluateResult, int) {
	t.Helper()
	ctx := context.Background()
	base := time.Date(2026, 11, 10, 1, 0, 0, 0, time.UTC)
	if err := env.candles.BulkInsert(ctx, bounceBars(base, 100)); err != nil {
		t.Fatal(err)
	}
	first, err := e.EvaluateWithResult(ctx, dedupTestSymbol, "1m")
	if err != nil {
		t.Fatal(err)
	}
	if !first.SignalGenerated || first.Signal.SignalType != "SUPPORT_BOUNCE" || !first.DBPersisted {
		t.Fatalf("fixture 失效：第一次要送出並寫入 SUPPORT_BOUNCE：%+v", first)
	}
	if err := env.candles.BulkInsert(ctx, bounceBars(base.Add(120*time.Minute), 102)); err != nil {
		t.Fatal(err)
	}
	second, err := e.EvaluateWithResult(ctx, dedupTestSymbol, "1m")
	if err != nil {
		t.Fatal(err)
	}
	if second.Candidate == nil || second.Candidate.SignalType != "SUPPORT_BOUNCE" {
		t.Fatalf("fixture 失效：第二次要觸發 SUPPORT_BOUNCE 候選：%+v", second)
	}
	if d := second.Candidate.Support - first.Signal.Support; d < 1.5 {
		t.Fatalf("fixture 失效：兩次的支撐要相距超過 1%%（%.2f → %.2f）", first.Signal.Support, second.Candidate.Support)
	}
	return second, env.count()
}

// TestServiceEngineSuppressesSecondBounceWithin15Min 用服務實際建立引擎的 newSignalEngine（SQLite、Redis 停用）實跑：
// 15 分鐘內第二筆、不同支撐的 1m 反彈要被擋下。對照組用預設（A）的引擎跑同一段資料，第二筆要送出——
// 證明擋下來的是 B 規則，⛔ 不是 fixture 本身就不會觸發。
func TestServiceEngineSuppressesSecondBounceWithin15Min(t *testing.T) {
	t.Run("服務的引擎（B）擋下第二筆", func(t *testing.T) {
		env := newBounceEnv(t)
		core, logs := observer.New(zap.InfoLevel)
		e := newSignalEngine(env.candles, env.signals, &store.RedisClient{}, env.ind, env.chips, zap.New(core))
		if n := logs.FilterMessage("signal dedup policy").FilterField(zap.String("intraday_support_bounce", "B")).Len(); n != 1 {
			t.Fatalf("啟動 log 要有一則 signal dedup policy（B），實際 %d 則", n)
		}
		second, rows := runTwoBounces(t, env, e)
		if second.SignalGenerated || !second.Suppressed {
			t.Fatalf("B：15 分鐘內不同支撐的第二筆要被擋下：%+v", second)
		}
		if rows != 1 {
			t.Fatalf("B：SUPPORT_BOUNCE 只能有 1 列，實際 %d", rows)
		}
	})
	t.Run("對照：預設（A）的引擎會送出第二筆", func(t *testing.T) {
		env := newBounceEnv(t)
		e := signal.NewEngine(env.candles, env.signals, &store.RedisClient{}, env.ind, env.chips, zap.NewNop())
		second, rows := runTwoBounces(t, env, e)
		if !second.SignalGenerated {
			t.Fatalf("A：支撐不同的第二筆要送出（否則上面的 B 測試證明不了什麼）：%+v", second)
		}
		if rows != 2 {
			t.Fatalf("A：SUPPORT_BOUNCE 要有 2 列，實際 %d", rows)
		}
	})
}
