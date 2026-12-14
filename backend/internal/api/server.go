package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"

	"github.com/trading/backend/internal/analysis"
	"github.com/trading/backend/internal/api/handler"
	"github.com/trading/backend/internal/api/middleware"
	"github.com/trading/backend/internal/api/ws"
	"github.com/trading/backend/internal/backtest"
	"github.com/trading/backend/internal/chip"
	"github.com/trading/backend/internal/config"
	"github.com/trading/backend/internal/indicator"
	"github.com/trading/backend/internal/market"
	"github.com/trading/backend/internal/portfolio"
	"github.com/trading/backend/internal/scheduler"
	"github.com/trading/backend/internal/signal"
	"github.com/trading/backend/internal/store"
	"github.com/trading/backend/internal/tradingday"
	"github.com/trading/backend/internal/ui"
)

type Server struct {
	router *gin.Engine
	hub    *ws.Hub
	log    *zap.Logger
}

func NewServer(
	db *sqlx.DB,
	candleRepo store.CandleRepo,
	indicatorRepo store.IndicatorRepo,
	indEngine *indicator.Engine,
	sigEngine *signal.Engine,
	signalRepo store.SignalRepo,
	watchlistRepo store.WatchlistRepo,
	stockSymbolRepo store.StockSymbolRepo,
	backtestRepo store.BacktestRepo,
	jobRunRepo store.JobRunRepo,
	analysisRepo store.AnalysisRepo,
	srZoneRepo store.SRZoneRepo,
	srScoringTrainJobRepo store.SRScoringTrainJobRepo,
	srZoneVerifier *analysis.SRZoneVerifier,
	btManager *backtest.Manager,
	analysisClient *analysis.Client,
	fetcher *market.Fetcher,
	sched *scheduler.Scheduler,
	userRepo store.UserRepo,
	institutionalTradeRepo store.InstitutionalTradeRepo,
	marginTradeRepo store.MarginTradeRepo,
	brokerTradeRepo store.BrokerTradeRepo,
	chipScoreRepo store.ChipScoreRepo,
	chipSyncJobRepo store.ChipSyncJobRepo,
	chipSyncer *chip.Syncer,
	marketBackfillJobRepo store.MarketBackfillJobRepo,
	evaluationUniverseRepo store.EvaluationUniverseRepo,
	positionRepo store.PositionRepo,
	srAnalysisCfg config.SRAnalysisConfig,
	positionConfig portfolio.Config,
	chipHistoryTradingDays int,
	jwtSecret string,
	log *zap.Logger,
) *Server {
	hub := ws.NewHub(log)
	go hub.Run()

	r := gin.New()
	r.Use(middleware.Logger(log), middleware.CORS(), gin.Recovery())

	// 給 docker / uptime 探測用，不需 token。錯誤細節（DB DSN 等）只寫 log，
	// 不回給呼叫端。
	r.GET("/health", func(c *gin.Context) {
		if err := db.PingContext(c.Request.Context()); err != nil {
			log.Error("health check: db ping failed", zap.Error(err))
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "down"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	v1 := r.Group("/api/v1")

	// ── 公開路由（不需 token）─────────────────────────────────
	ah := handler.NewAuthHandler(userRepo, jwtSecret, log)
	auth := v1.Group("/auth")
	{
		auth.POST("/register", ah.Register)
		auth.POST("/login", ah.Login)
	}

	// ── 保護路由（需要 Bearer token）─────────────────────────
	protected := v1.Group("")
	protected.Use(middleware.Auth(jwtSecret))
	{
		ch := handler.NewCandleHandler(candleRepo, log)
		protected.GET("/candles/:symbol", ch.GetCandles)

		ih := handler.NewIndicatorHandler(indEngine, indicatorRepo, log)
		protected.GET("/indicators/:symbol", ih.GetIndicators)
		protected.POST("/indicators/:symbol/compute", ih.Compute)

		sh := handler.NewSignalHandler(sigEngine, signalRepo, log)
		protected.GET("/signals", sh.GetSignals)
		protected.POST("/signals/:symbol/evaluate", sh.Evaluate)

		wh := handler.NewWatchlistHandler(watchlistRepo, log)
		protected.GET("/watchlist", wh.GetAll)
		protected.POST("/watchlist", wh.Add)
		protected.POST("/watchlist/bulk", wh.BulkAdd)
		protected.PUT("/watchlist/:symbol", wh.Update)
		protected.DELETE("/watchlist/:symbol", wh.Remove)
		protected.PATCH("/watchlist/:symbol/watch", wh.SetWatched)

		ssh := handler.NewStockSymbolHandler(stockSymbolRepo, log)
		protected.GET("/stock-symbols/search", ssh.Search)
		protected.GET("/stock-symbols/candidates", ssh.Candidates)
		protected.GET("/stock-symbols/facets", ssh.Facets)

		mh := handler.NewMarketHandler(fetcher, marketBackfillJobRepo, log)
		protected.POST("/market/backfill", mh.Backfill)
		protected.GET("/market/backfill/:job_id", mh.GetBackfillJob)

		sch := handler.NewSchedulerHandler(jobRunRepo, sched, log)
		protected.GET("/scheduler/status", sch.GetStatus)
		// 盤中逐檔行情與評估狀態、手動補抓當日分 K（T-088＋I-103）。
		// ⚠️ 補抓沿用手動排程端點的權限（任何登入的使用者）；多人使用之前要調整（docs/api-reference.md）。
		inh := handler.NewIntradayHandler(store.NewIntradayEvidenceRepo(db), watchlistRepo, candleRepo, sched, log)
		protected.GET("/intraday/status", inh.GetStatus)
		protected.POST("/scheduler/intraday-refill/run", inh.RunRefill)
		// 臨時休市與推翻日曆的手動設定（I-139）。權限同上：任何登入的使用者；多人使用之前要調整。
		mdo := handler.NewMarketDayOverrideHandler(store.NewMarketDayOverrideRepo(db), sched, log)
		protected.GET("/market-day-overrides", mdo.List)
		protected.PUT("/market-day-overrides/:date", mdo.Put)
		protected.DELETE("/market-day-overrides/:date", mdo.Delete)
		protected.POST("/scheduler/daily-close/run", sch.RunDailyClose)
		protected.POST("/scheduler/stock-symbol-sync/run", sch.RunStockSymbolSync)
		protected.POST("/scheduler/sr-evaluation/run", sch.RunSREvaluation)
		protected.POST("/scheduler/corporate-action-sync/run", sch.RunCorporateActionSync)
		protected.POST("/scheduler/evaluation-universe-sync/run", sch.RunEvaluationUniverseSync)
		protected.POST("/scheduler/sr-analysis/run", sch.RunSRAnalysis)
		protected.POST("/scheduler/delisting-reconcile/run", sch.RunDelistingReconcile)

		eu := handler.NewEvaluationUniverseHandler(evaluationUniverseRepo, log)
		protected.GET("/evaluation-universe", eu.List)
		protected.POST("/evaluation-universe", eu.Upsert)
		protected.PATCH("/evaluation-universe/:symbol", eu.SetActive)

		bh := handler.NewBacktestHandler(btManager, backtestRepo, log)
		protected.POST("/backtest", bh.Submit)
		protected.GET("/backtest", bh.ListJobs)
		protected.GET("/backtest/:job_id", bh.GetJob)
		protected.GET("/backtest/:job_id/trades", bh.GetTrades)
		protected.DELETE("/backtest/:job_id", bh.Cancel)

		anh := handler.NewAnalysisHandler(analysisClient, analysis.NewVerifier(analysisRepo, candleRepo), analysisRepo, log)
		protected.POST("/analysis", anh.Create)
		protected.GET("/analysis", anh.List)
		protected.GET("/analysis/:id", anh.Get)
		protected.POST("/analysis/:id/verify", anh.Verify)
		protected.DELETE("/analysis/:id", anh.Delete)

		srAnalysisProvider := analysis.NewSRAnalysisProvider(analysisClient, srZoneRepo, candleRepo, positionConfig.SRReuseMaxAge)
		szh := handler.NewSRZoneHandler(
			analysisClient, srZoneRepo, watchlistRepo, srScoringTrainJobRepo, srZoneVerifier, srAnalysisProvider, log,
		)
		// Zone 身分追蹤（T-048 階段 B）。**只寫不讀**：目前沒有任何決策讀這四張表，
		// 寫入失敗只記 log 不影響分析（見 persistZoneIdentity）。
		szh.SetZoneIdentity(store.NewZoneIdentityRepo(db))
		// 事件身分追蹤（T-048 階段 C）。同樣**只寫不讀**，並且依賴上面那行先成功：
		// 沒有 zone_uid 就沒有可以掛的身分（見 persistEventIdentity）。
		szh.SetEventIdentity(store.NewEventIdentityRepo(db))
		// SR 分析排程：排程與 POST /sr-zones 共用 szh.RunAnalysis，
		// 身分追蹤因此只有一份實作。**必須在 sched.Start() 之前**——Start() 當下才
		// 決定要不要註冊 cron，main.go 的呼叫順序已保證這件事。
		sched.SetSRAnalysis(szh, candleRepo, srAnalysisCfg)
		// 身分關聯決策的統計。**只寫不讀決策**：寫入 fail-open，
		// 查詢端點只服務人工判讀與趨勢觀察。
		szh.SetIdentityStats(store.NewSRIdentityStatsRepo(db))
		srRegressionResultHandler := handler.NewSRRegressionResultHandler(
			analysisClient,
			store.NewSRRegressionResultRepo(db),
			store.NewSREvaluationJobRepo(db),
			chipScoreRepo,
			store.NewSRModelGovernanceRepo(db),
			log,
		)
		protected.POST("/sr-zones", szh.Create)
		protected.GET("/sr-zones", szh.List)
		protected.POST("/sr-zones/evaluate", srRegressionResultHandler.Evaluate)
		protected.GET("/sr-zones/evaluation-jobs", srRegressionResultHandler.ListEvaluationJobs)
		protected.GET("/sr-zones/evaluation-jobs/:job_id", srRegressionResultHandler.GetEvaluationJob)
		protected.GET("/sr-zones/regression-results", srRegressionResultHandler.List)
		protected.GET("/sr-zones/:id", szh.Get)
		protected.POST("/sr-zones/:id/verify", szh.Verify)
		protected.POST("/sr-zones/train", szh.Train)
		protected.GET("/sr-zones/train-jobs", szh.ListTrainJobs)
		protected.DELETE("/sr-zones/train-jobs", szh.PruneTrainJobs)
		protected.GET("/sr-zones/train-jobs/:job_id", szh.GetTrainJob)
		protected.GET("/sr-zones/model-status", szh.ModelStatus)
		// 靜態路徑 ＋ query：同層的 /sr-zones/:id 已佔用 wildcard 位置，
		// 再放 /sr-zones/:symbol/... 會與它衝突（見 handler.EventTimeline 的說明）。
		protected.GET("/sr-zones/event-timeline", szh.EventTimeline)
		protected.GET("/sr-zones/identity-stats", szh.IdentityStats)
		protected.DELETE("/sr-zones/:id", szh.Delete)

		uh := handler.NewUserHandler(userRepo, log)
		protected.GET("/users", uh.List)
		protected.PATCH("/users/:id/status", uh.UpdateStatus)

		portfolioRepoForScope := store.NewPortfolioRepo(db)
		pfh := handler.NewPortfolioHandler(portfolioRepoForScope, log)
		protected.GET("/portfolios", pfh.List)
		protected.POST("/portfolios", pfh.Create)

		gh := handler.NewGroupHandler(store.NewGroupRepo(db), log)
		protected.GET("/groups", gh.List)
		protected.POST("/groups", gh.Create)
		protected.POST("/groups/:id/members", gh.AddMember)

		cph := handler.NewChipHandler(
			institutionalTradeRepo, marginTradeRepo, brokerTradeRepo, chipScoreRepo,
			candleRepo, chipSyncJobRepo, chipSyncer, chipHistoryTradingDays, log,
		)
		protected.GET("/chips/:symbol/summary", cph.GetSummary)
		protected.GET("/chips/:symbol/scores", cph.GetScores)
		protected.GET("/chips/:symbol/brokers", cph.GetBrokers)
		protected.POST("/chips/sync", cph.Sync)
		protected.GET("/chips/sync/:job_id", cph.GetSyncJob)

		positionAnalyzer := portfolio.NewAnalyzer(analysisClient, positionRepo, srZoneRepo, candleRepo, positionConfig)
		// T-098 7.2：成交、ADJUSTMENT 與現金帳、待交割、撤銷的寫入都走 CashLedgerRepo（portfolio 級冪等登記）。
		ledgerRepo := store.NewCashLedgerRepo(db)
		ph := handler.NewPositionHandler(positionRepo, ledgerRepo, portfolioRepoForScope, log)
		protected.GET("/positions", ph.List)
		protected.GET("/positions/:symbol", ph.Get)
		protected.GET("/positions/:symbol/transactions", ph.ListTransactions)
		protected.POST("/positions/:symbol/transactions", ph.AddTransaction)
		protected.POST("/positions/:symbol/adjustments", ph.Adjust)

		lh := handler.NewCashLedgerHandler(ledgerRepo, portfolioRepoForScope, log)
		// T-098 7.3：估值的價格狀態要共用的交易日判斷（請求時才從 scheduler 取，跟交易分析相同）。
		lh.SetTradingDay(func() portfolio.DayJudge {
			if sched == nil {
				return nil
			}
			if j := sched.TradingDay(); j != nil {
				return j
			}
			return nil
		})
		protected.GET("/valuation", lh.Valuation)
		protected.GET("/cash/account", lh.GetAccount)
		protected.POST("/cash/account", lh.OpenAccount)
		protected.GET("/cash/events", lh.ListEvents)
		protected.POST("/cash/events", lh.RecordEvent)
		protected.GET("/cash/preview", lh.Preview)
		protected.GET("/settlements", lh.ListSettlements)
		protected.GET("/settlements/gaps", lh.ListGaps)
		protected.GET("/settlements/opening-candidates", lh.ListOpeningCandidates)
		protected.POST("/settlements/:id/confirm", lh.Confirm)
		protected.POST("/trades/:event_id/settlement", lh.CreateSettlement)
		protected.POST("/trades/:event_id/cancel", lh.Cancel)
		// T-098 7.4：人工現金股利。
		protected.GET("/dividends", lh.ListDividends)
		protected.POST("/dividends", lh.CreateDividend)
		protected.POST("/dividends/:id/receive", lh.ReceiveDividend)
		protected.POST("/dividends/:id/cancel", lh.CancelDividend)

		// T-089 D2：資料狀態要最新日 K、SR 快照的來源回查與共用的交易日判斷（請求時才從 scheduler 取，跟 intraday 相同）
		tah := handler.NewTradeAnalysisHandler(
			positionRepo, portfolioRepoForScope, positionAnalyzer, candleRepo, srZoneRepo,
			func() *tradingday.Judge {
				if sched == nil {
					return nil
				}
				return sched.TradingDay()
			}, log,
		)
		protected.POST("/trade-analysis/analyze", tah.Analyze)
		protected.GET("/trade-analysis/:symbol/history", tah.ListHistory)
	}

	r.GET("/ws/market", func(c *gin.Context) {
		hub.ServeWS(c.Writer, c.Request)
	})

	// Serve embedded frontend SPA; fall back to index.html for client-side routes
	distFS := ui.FS()
	r.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/ws/") {
			c.Status(http.StatusNotFound)
			return
		}
		f, err := distFS.Open(path)
		if err == nil {
			f.Close()
			c.FileFromFS(path, distFS)
			return
		}
		c.FileFromFS("/index.html", distFS)
	})

	return &Server{router: r, hub: hub, log: log}
}

func (s *Server) Hub() *ws.Hub {
	return s.hub
}

func (s *Server) Run(addr string) error {
	s.log.Info("server starting", zap.String("addr", addr))
	return s.router.Run(addr)
}
