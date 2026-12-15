package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	ossignal "os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/trading/backend/internal/analysis"
	"github.com/trading/backend/internal/api"
	"github.com/trading/backend/internal/api/ws"
	"github.com/trading/backend/internal/backtest"
	"github.com/trading/backend/internal/chip"
	"github.com/trading/backend/internal/config"
	"github.com/trading/backend/internal/database"
	"github.com/trading/backend/internal/indicator"
	applog "github.com/trading/backend/internal/logging"
	"github.com/trading/backend/internal/market"
	"github.com/trading/backend/internal/portfolio"
	"github.com/trading/backend/internal/scheduler"
	"github.com/trading/backend/internal/signal"
	"github.com/trading/backend/internal/store"
	"github.com/trading/backend/internal/tradingday"
)

// checkConfigFlag：只載入設定、跑設定契約檢查，然後以 0（通過）或 1（不通過）結束，
// ⛔ 不連 DB 或任何外部服務。部署前用新 build 的 image 先跑一次（I-132 D11）：
//
//	docker compose … run --rm --no-deps backend ./trading-backend -check-config
var checkConfigFlag = flag.Bool("check-config", false, "只檢查設定契約後結束（不連 DB）")

// productionDedupPolicy：production 的盤中 1 分 K SUPPORT_BOUNCE 用哪條去重規則。
// I-140 計畫書 v1.4 第十一節：2026-12-15 使用者裁決採用 B（同一檔 15 分鐘，⛔ 不比對支撐價位）；
// 其他類型與日 K 一律 A。⛔ 不開環境變數（計畫書 3.1）。退回 A 要改這裡，並同步改 main_dedup_test.go。
const productionDedupPolicy = signal.DedupIntradayBounceBySymbol

// newSignalEngine 建立服務唯一的訊號引擎（排程與手動端點共用），並在任何評估之前套用 productionDedupPolicy。
// main 只能經由它建立引擎（main_dedup_test.go 讀 AST 守住）；啟動 log 是上版後確認規則生效的依據。
func newSignalEngine(
	candleRepo store.CandleRepo,
	signalRepo store.SignalRepo,
	rdb *store.RedisClient,
	indEngine *indicator.Engine,
	chipScoreRepo store.ChipScoreRepo,
	log *zap.Logger,
) *signal.Engine {
	e := signal.NewEngine(candleRepo, signalRepo, rdb, indEngine, chipScoreRepo, log)
	e.SetDedupPolicy(productionDedupPolicy)
	log.Info("signal dedup policy",
		zap.String("intraday_support_bounce", dedupPolicyName(productionDedupPolicy)),
		zap.String("others", "A"))
	return e
}

// dedupPolicyName 給啟動 log 用。
func dedupPolicyName(p signal.DedupPolicy) string {
	switch p {
	case signal.DedupPriceKey:
		return "A"
	case signal.DedupIntradayBounceBySymbol:
		return "B"
	default:
		return "unknown"
	}
}

func main() {
	flag.Parse()
	if *checkConfigFlag {
		os.Exit(runCheckConfig())
	}
	if *migrateFlag != "" {
		os.Exit(runMigrateFromFlags())
	}

	log, cleanup, err := applog.New("backend")
	if err != nil {
		fmt.Fprintf(os.Stderr, "persistent logger init failed: %v\n", err)
		fallback, ferr := zap.NewProduction()
		if ferr != nil {
			fmt.Fprintf(os.Stderr, "fallback logger init failed: %v\n", ferr)
			os.Exit(1)
		}
		log = fallback
		cleanup = func() {
			_ = log.Sync()
		}
	}
	defer cleanup()

	// gin 預設是 debug 模式。切成 release **不是為了效能**——gin v1.10 的
	// IsDebugging() 分支沒有一個在 per-request 熱路徑上，唯一會每次請求多花成本的
	// HTMLDebug renderer 只在 LoadHTMLGlob/LoadHTMLFiles 才會用到，而前端是
	// //go:embed 的靜態 dist，用不到樣板。實測 backend container 也只佔 3MB。
	//
	// 真正的理由有兩個：
	//  1. debug 模式啟動時印 76 行 [GIN-debug]，把完整路由表與 handler 符號名寫進 log。
	//  2. **panic 時 recovery 會多印整包 request header**（recovery.go），而 gin 只把
	//     Authorization 遮成 `*`，Cookie 與自訂 header 照樣原樣落地。
	//
	// **GIN_MODE 有設就尊重它**，只有沒設時才預設 release。預設寫在這裡而不是 compose，
	// 是因為有三份 compose ＋ deploy.sh，環境變數漏一份就會靜默退回 debug 而不會有人發現。
	//
	// 逃生口在容器裡也按得到：兩份 compose 都有 `GIN_MODE: ${GIN_MODE:-}` 的 passthrough，
	// 所以 `GIN_MODE=debug scripts/smoke-dev.sh` 就看得到啟動時的路由表。
	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}

	// ⛔ 不記錄 config.Load() 的原始錯誤：型別轉換錯誤會帶出輸入值（I-132）。
	cfg, err := config.Load()
	if err != nil {
		log.Error("config load failed", zap.Strings("violations", loadErrorViolations(err)))
		os.Exit(1)
	}
	// 設定契約：在連 DB 之前檢查，不通過就結束（I-132 的 E）。只記「鍵名:代號」，⛔ 不記值。
	if v := config.Validate(cfg); len(v) > 0 {
		log.Error("config contract violated",
			zap.Bool("production", cfg.IsProduction()),
			zap.Strings("violations", config.ViolationStrings(v)))
		os.Exit(1)
	}

	// 資料庫（sqlite 開發 / mysql 生產）
	db, err := store.NewDB(cfg.Database)
	if err != nil {
		log.Error("database connect failed",
			zap.String("driver", cfg.Database.Driver),
			zap.Error(err),
		)
		os.Exit(1)
	}
	log.Info("database connected", zap.String("driver", cfg.Database.Driver))

	// migration（T-087）：DATABASE_AUTO_MIGRATE=true（dev compose）才在啟動時自動套用；
	// 預設（live）只做唯讀檢查——embed 的每一支都已套用才啟動，live 的 migration 由 deploy.sh 在停機中用 -migrate=up 套用。
	if cfg.Database.AutoMigrate {
		if err := database.RunMigrations(context.Background(), db, cfg.Database.Driver, log); err != nil {
			log.Error("migrations failed", zap.Error(err))
			os.Exit(1)
		}
	} else if err := checkSchema(db, cfg.Database.Driver, log); err != nil {
		os.Exit(1)
	}

	// Redis：沒設定位址時停用（no-op）；**有設定位址就是必要的**（I-132 的 C）——
	// 啟動專用的探測有次數與時間上限，仍然連不上就在 AbortRunning、排程器、HTTP 啟動之前結束，
	// ⛔ 不再靜默停用。log 只帶原因類別與次數，⛔ 不帶錯誤原文。
	if cfg.Redis.Addr == "" {
		log.Info("redis disabled (no addr configured)")
	} else {
		attempts, err := store.ProbeRedis(context.Background(), cfg.Redis, func(attempt int, cause string) {
			log.Warn("redis probe attempt failed",
				zap.String("addr", cfg.Redis.Addr),
				zap.Int("attempt", attempt),
				zap.Int("max_attempts", store.RedisProbeAttempts),
				zap.String("cause", cause))
		})
		if err != nil {
			var pe *store.RedisProbeError
			cause := store.RedisCauseOther
			if errors.As(err, &pe) {
				cause = pe.Cause
			}
			log.Error("redis connect failed after retries",
				zap.String("addr", cfg.Redis.Addr),
				zap.Int("attempts", attempts),
				zap.String("cause", cause))
			os.Exit(1)
		}
		log.Info("redis connected", zap.String("addr", cfg.Redis.Addr), zap.Int("attempts", attempts))
	}
	// runtime 的 client：選項與重連行為⛔ 不變（探測用的是另一個 client，已經關閉）
	rdb := store.NewRedis(cfg.Redis)

	// Repos
	candleRepo := store.NewCandleRepo(db)
	indicatorRepo := store.NewIndicatorRepo(db)
	signalRepo := store.NewSignalRepo(db)
	watchlistRepo := store.NewWatchlistRepo(db)
	backtestRepo := store.NewBacktestRepo(db)
	userRepo := store.NewUserRepo(db)
	jobRunRepo := store.NewJobRunRepo(db)
	analysisRepo := store.NewAnalysisRepo(db)
	srZoneRepo := store.NewSRZoneRepo(db)
	srScoringTrainJobRepo := store.NewSRScoringTrainJobRepo(db)
	institutionalTradeRepo := store.NewInstitutionalTradeRepo(db)
	marginTradeRepo := store.NewMarginTradeRepo(db)
	brokerTradeRepo := store.NewBrokerTradeRepo(db)
	chipScoreRepo := store.NewChipScoreRepo(db)
	chipSyncJobRepo := store.NewChipSyncJobRepo(db)
	marketBackfillJobRepo := store.NewMarketBackfillJobRepo(db)
	positionRepo := store.NewPositionRepo(db)
	stockSymbolRepo := store.NewStockSymbolRepo(db)
	srEvaluationJobRepo := store.NewSREvaluationJobRepo(db)
	evaluationUniverseRepo := store.NewEvaluationUniverseRepo(db)
	srModelGovernanceRepo := store.NewSRModelGovernanceRepo(db)

	// Engines
	indEngine := indicator.NewEngine(candleRepo, indicatorRepo, rdb, log)
	sigEngine := newSignalEngine(candleRepo, signalRepo, rdb, indEngine, chipScoreRepo, log)

	// Backtest manager
	btManager := backtest.NewManager(backtestRepo, cfg.Python.ServiceURL, cfg.Backtest.MaxSymbols, log)

	// 個股分析：實際計算委由 Python（重用 backtest/modular 的模組化策略元件），
	// Go 只負責呼叫、持久化與驗證；PYTHON_SERVICE_URL 未設定時呼叫會回錯誤訊息
	analysisClient := analysis.NewClientWithSRZonesTimeout(
		cfg.Python.ServiceURL,
		time.Duration(cfg.Python.SRZonesTimeoutSec)*time.Second,
	)

	// FinMind Client + Fetcher
	if cfg.FinMind.APIKey == "" || cfg.FinMind.APIKey == "YOUR_FINMIND_API_KEY" {
		log.Warn("finmind api_key 未設定，FinMind 請求極可能失敗（http 422 或空白錯誤訊息）；請設定環境變數 FINMIND_API_KEY")
	}
	finmindClient := market.NewFinMindClient(cfg.FinMind)
	fetcher := market.NewFetcher(finmindClient, candleRepo, log)

	// 還原係數（見 docs/todo.md T-042）：分割會讓歷史序列出現假跳空，
	// candles 的原始價不動，另存累積係數由讀取端相乘。
	adjuster := market.NewAdjuster(
		finmindClient, store.NewCorporateActionRepo(db), candleRepo, log)
	// 回補會插入比公司行動更早的 K 棒，寫入時係數是預設值 1，必須立即重算
	// （見 docs/architecture/data-pipeline.md 的「公司行動同步」）。
	// 除權息來源（T-042 Phase 2）。逐檔查詢，沿用 Yahoo 的 rate limit 設定。
	adjuster.SetDividendSource(market.NewYahooDividendClient(cfg.Yahoo.RateLimit, log))
	// 減資（見 docs/database-schema.md「股價還原」）：FinMind 逐檔查詢，register tier 可用。
	adjuster.SetCapitalReductionSource(finmindClient)
	fetcher.SetAdjuster(adjuster)

	// 籌碼分析：FinMind 目前只支援三大法人與融資融券，券商分點是 stub
	// （market.ErrBrokerDataUnsupported），broker_score 會 fallback 為中性。
	chipSyncer := chip.NewSyncer(finmindClient, institutionalTradeRepo, marginTradeRepo, brokerTradeRepo, chipScoreRepo, candleRepo, log)
	stockSymbolSource := market.NewTWSEISINClient(
		cfg.StockSymbols.SyncURLs,
		market.TWSEISINClientOptions{
			Timeout:    time.Duration(cfg.StockSymbols.TimeoutSec) * time.Second,
			FetchDelay: time.Duration(cfg.StockSymbols.FetchDelaySec) * time.Second,
		},
		log,
	)
	stockSymbolSyncer := market.NewStockSymbolSyncer(stockSymbolSource, stockSymbolRepo, log)

	// Fugle（富果）即時行情，與 FinMind 並行；Enabled 為 false 時完全不掛載，
	// 行為與導入前一致。Tier 1（REST 廣度掃描）／Tier 2（WebSocket 熱點）的
	// 排程整合（round-robin 掃描、熱點名額晉升/降級）尚未接上 scheduler，
	// 待用 cmd/fugle-check 驗證延遲與推送格式後再補上（見計畫文件）。
	var fugleStreamClient *market.FugleStreamClient
	fugleStreamCtx, cancelFugleStream := context.WithCancel(context.Background())
	defer cancelFugleStream()
	if cfg.Fugle.Enabled {
		if cfg.Fugle.APIKey == "" || cfg.Fugle.APIKey == "YOUR_FUGLE_API_KEY" {
			log.Warn("fugle api_key 未設定，Fugle 即時行情請求會失敗；請設定環境變數 FUGLE_API_KEY")
		}
		fugleQuoteClient := market.NewFugleQuoteClient(cfg.Fugle)
		fugleStreamClient = market.NewFugleStreamClient(cfg.Fugle, log)
		fugleStreamClient.Start(fugleStreamCtx)
		fetcher.SetFugle(fugleQuoteClient, fugleStreamClient)
		log.Info("fugle enabled", zap.Int("quote_rate_limit", cfg.Fugle.QuoteRateLimit), zap.Int("max_subscriptions", cfg.Fugle.MaxSubscriptions))
	}

	// Yahoo 盤中資料源（非官方 API），作為 Tier-1 批次盤中源，掛上後 scheduler
	// 的盤中 job 會優先走 Yahoo 批次（免 token），未掛載時退回 FinMind 分K。
	// Enabled=false（預設）時完全不掛載，行為與導入前一致。
	if cfg.Yahoo.Enabled {
		yahooClient := market.NewYahooQuoteClient(cfg.Yahoo)
		fetcher.SetIntradaySource(yahooClient)
		log.Info("yahoo intraday enabled", zap.Int("rate_limit", cfg.Yahoo.RateLimit), zap.Int("batch_size", cfg.Yahoo.BatchSize))
	}

	// Scheduler（先建立好讓 API Server 能掛上手動觸發端點，Start() 留到最後才呼叫）
	srZoneVerifier := analysis.NewSRZoneVerifier(srZoneRepo, candleRepo)
	sched := scheduler.New(
		fetcher, sigEngine, watchlistRepo, jobRunRepo, srZoneRepo, srZoneVerifier,
		chipSyncer, cfg.Chip.Sync.Cron,
		stockSymbolSyncer, cfg.StockSymbols.Cron, cfg.StockSymbols.Enabled,
		analysisClient, srEvaluationJobRepo, chipScoreRepo, srModelGovernanceRepo, cfg.SREvaluation,
		cfg.FinMind.IntradayEnabled, log,
	)

	// API Server（含 WebSocket Hub）
	positionConfig := portfolio.Config{
		MaxPositionValue:         cfg.PositionAnalysis.MaxPositionValue,
		MaxRiskAmount:            cfg.PositionAnalysis.MaxRiskAmount,
		AddOnRatio:               cfg.PositionAnalysis.AddOnRatio,
		MinRiskRewardRatio:       cfg.PositionAnalysis.MinRiskRewardRatio,
		BreakoutTargetRR:         cfg.PositionAnalysis.BreakoutTargetRR,
		TakeProfitReductionRatio: cfg.PositionAnalysis.TakeProfitReductionRatio,
		SRReuseMaxAge:            time.Duration(cfg.PositionAnalysis.SRReuseMaxAgeHours) * time.Hour,
	}
	srv := api.NewServer(db, candleRepo, indicatorRepo, indEngine, sigEngine, signalRepo, watchlistRepo, stockSymbolRepo, backtestRepo, jobRunRepo, analysisRepo, srZoneRepo, srScoringTrainJobRepo, srZoneVerifier, btManager, analysisClient, fetcher, sched, userRepo, institutionalTradeRepo, marginTradeRepo, brokerTradeRepo, chipScoreRepo, chipSyncJobRepo, chipSyncer, marketBackfillJobRepo, evaluationUniverseRepo, positionRepo, cfg.SRAnalysis, positionConfig, cfg.Chip.Sync.HistoryTradingDays, cfg.Auth.JWTSecret, log)

	// 注入 WebSocket broadcast
	sigEngine.BroadcastFn = func(sym string, sig *store.Signal) {
		srv.Hub().Broadcast(ws.Event{Type: "signal", Symbol: sym, Data: sig})
	}

	sched.SetAdjuster(adjuster, cfg.CorporateAction)
	// daily_close 評估前檢查「最新的 1d K 棒是不是今天」（I-142）。**在 Start() 之前**注入。
	sched.SetDailyCandles(candleRepo)
	// **必須在 sched.Start() 之前**：Start() 當下才決定要不要註冊 cron，
	// 之後再注入不會有任何效果也不會報錯（靜默失效）。
	sched.SetEvaluationUniverse(evaluationUniverseRepo, candleRepo, stockSymbolRepo, cfg.EvaluationUniverse)
	// 日 K 缺漏偵測（現況見 docs/architecture.md；原記於 issue.md I-091，已收斂）。另外兩項必要依賴（StockSymbolRepo / CandleRepo）
	// 由上一行注入，這裡不重複收——各自注入會讓兩邊可能看到不同的東西。
	// **breaker 與 client 同壽命**：斷路狀態是行程內的 runtime 安全閥，不跨重啟保存。
	//
	// ⚠️ **正規化與建 client 綁在同一支函式裡**（NewCandleGapDependencies）：
	// 兩者脫鉤過一次——client 拿原始設定、scheduler 拿正規化後的，於是
	// `request_interval_ms=0` 時畫面顯示 100ms 而實際完全不節流。
	// **這一行的接線**由 cmd/server 的 TestCandleGapWiringUsesNormalisingHelper 守住
	// （AST 檢查：必須呼叫這支 helper，且不得直接建 client）；
	// helper 自身的行為則由 scheduler 的 TestCandleGapDependenciesUseNormalisedValues 守住。
	// 兩者缺一不可——後者證明不了「有人在用它」。
	gapCfg, _, gapReference := scheduler.NewCandleGapDependencies(cfg.CandleGapDetection, log)
	sched.SetCandleGapDetection(store.NewCandleVerificationRepo(db), gapReference, gapCfg)
	// 休市日的判斷（I-139）：跟缺漏偵測共用同一個交易所 client（節流、breaker、日曆快取），
	// scheduler 與 API handler 共用同一個實例（handler 經由 sched.TradingDay() 取得）。**在 Start() 之前**注入。
	sched.SetTradingDay(tradingday.New(gapReference, store.NewMarketDayOverrideRepo(db), log))
	// 收盤驗證的覆蓋窗口（見 docs/architecture.md）。沒注入也能跑（零值退回預設），但那樣就吃不到
	// config 的調整，所以與其他注入放在一起、同樣在 Start() 之前。
	sched.SetSRZoneVerify(cfg.SRZoneVerify)

	// 終止上市名單對帳（規格見 docs/architecture.md「終止上市對帳」）。⚠️ **全程唯讀 is_listed**：
	// 只把官方的終止上市日期補進 stock_symbols.delisted_date 並對帳告警，
	// 判定「還在不在交易」的權責仍只屬於 stock_symbol_sync 的 ISIN 缺席邏輯。
	//
	// **readiness 走 jobRunRepo 而不是時間錯開**：sync 沒跑成功時 is_listed 是舊的或
	// 不完整的，拿它當投影前置沒有意義（fail-closed，見 scheduler.JobRunReadiness）。
	// Enabled=false（預設）時仍然建立並注入，由 Start() 決定不註冊 cron——
	// 手動觸發端點在關閉時照樣可用，dev stack 的驗收需要它。
	sched.SetDelistingReconcile(
		market.NewDelistingReconciler(
			market.NewTWSESuspendListingClient(
				cfg.Delisting.URL,
				time.Duration(cfg.Delisting.TimeoutSec)*time.Second,
				log,
			),
			store.NewDelistingRepo(db),
			scheduler.NewJobRunReadiness(jobRunRepo),
			log,
		),
		cfg.Delisting,
	)

	// 暫時性失敗的自動重跑（I-123～I-126 計畫書）。同樣要在 Start() 之前：Start() 會記一行設定與
	// 最晚起跑時刻，供部署後確認開關真的進了容器。預設關閉，由 JOB_RETRY_ENABLED 開。
	sched.SetJobRetry(cfg.JobRetry)
	// 盤中逐輪、逐檔的存證與輸入指紋（T-088＋I-103）。**在 Start() 之前**注入。
	sched.SetIntradayEvidence(store.NewIntradayEvidenceRepo(db), candleRepo)

	// 回收上一個 process 留下的孤兒執行紀錄。語意與「為什麼不在 shutdown 收尾」見
	// docs/api-reference.md 的「`running` 不套 stale 門檻，孤兒紀錄由啟動時回收」。
	//
	// **必須在 sched.Start() 與 srv.Run() 之前**：這兩者都會寫出新的 `running`，
	// 晚一步就會把自己剛起跑的 job 標成 `aborted`。
	//
	// 失敗不中斷啟動：這只影響 /scheduler/status 的顯示，不影響任何排程執行。
	// **但要記 Error 而不是 Warn**——靜默失敗會讓孤兒繼續假裝成「執行中」，
	// 那正是這段程式碼要解的問題。
	abortCtx, cancelAbort := context.WithTimeout(context.Background(), 10*time.Second)
	if n, err := jobRunRepo.AbortRunning(abortCtx); err != nil {
		log.Error("回收孤兒 job_runs 失敗，被中斷的排程可能仍顯示為執行中", zap.Error(err))
	} else if n > 0 {
		log.Warn("回收上次未跑完的排程紀錄", zap.Int64("aborted", n))
	}
	cancelAbort()

	go sched.Start()

	srvErrCh := make(chan error, 1)
	go func() {
		srvErrCh <- srv.Run(":" + cfg.Server.Port)
	}()

	sigCh := make(chan os.Signal, 1)
	ossignal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-srvErrCh:
		if err != nil {
			log.Error("server error", zap.Error(err))
		}
	case <-sigCh:
		log.Info("shutdown signal received")
	}

	// 收到關閉訊號時先停止 Fugle stream 的重連迴圈並送出正常的 WS close
	// handshake，讓 Fugle 伺服器立即釋放唯一的連線名額（免費方案僅允許
	// 1 條連線），避免下次啟動時因舊連線名額未釋放而收到
	// "Maximum number of connections reached" 錯誤。
	if fugleStreamClient != nil {
		cancelFugleStream()
		if err := fugleStreamClient.Close(); err != nil {
			log.Warn("fugle stream close failed", zap.Error(err))
		}
	}
}

// loadErrorViolations 只取出 *config.LoadError 的「鍵名:代號」；其他型別的錯誤⛔ 不輸出內容。
func loadErrorViolations(err error) []string {
	var le *config.LoadError
	if errors.As(err, &le) {
		return config.ViolationStrings(le.Violations)
	}
	return []string{"config:unknown"}
}

// runCheckConfig 是 -check-config 的本體。輸出只有「鍵名:代號」與通過／不通過。
func runCheckConfig() int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config load failed: %v\n", loadErrorViolations(err))
		return 1
	}
	if v := config.Validate(cfg); len(v) > 0 {
		fmt.Fprintf(os.Stderr, "config contract violated (production=%t): %s\n",
			cfg.IsProduction(), config.JoinViolations(v))
		return 1
	}
	fmt.Printf("config ok (production=%t)\n", cfg.IsProduction())
	return 0
}
