# 系統架構

## 系統定位

⚠️ 2026-10-27 自 `CLAUDE.md` 搬入（`30d48ab`）；照原文，只改標題層級、拿掉分隔線。

### Trading

台股即時技術分析與交易輔助系統

目標：

* 即時監控台股
* 計算技術指標（MA / RSI / MACD / VWAP / ATR）
* 偵測突破、跌破、爆量
* 產生交易訊號（人工決策）
* 不執行自動交易

### Architecture Principles

系統定位：

* Market Data Processing System
* Technical Analysis Engine
* Trading Signal Generator
* Human-in-the-loop Trading Assistant

非：

* HFT 系統
* Fully Automated Trading Bot
* Low-latency matching engine

### System Philosophy

This system does NOT predict price.

It only evaluates:

* Trend state
* Breakout validity
* Support/Resistance integrity
* Volume confirmation
* Risk condition

### Non Goals

* High Frequency Trading
* Fully automated execution
* Market making
* Microsecond latency systems

### Key Design Shift

✔ PostgreSQL is the system of record（sqlite 供測試、mysql 保留 migration 但未部署）
✔ Redis is only for hot cache
✔ Indicators computed from stored candles
✔ System is batch + streaming hybrid

### Design Notes

* PostgreSQL 已作為主要歷史資料庫
* 所有技術指標皆基於 candles 計算
* 不再依賴外部即時計算資料
* Redis 僅作為熱資料 cache

### Core Insight

> This system is a data-driven decision support engine, not a trading robot.

### 長期方向（規劃；各項的現況以 [todo.md](./todo.md) 為準）

#### Roadmap

##### Phase 1 (Current)

* PostgreSQL-based market data storage
* Indicator engine
* Basic breakout detection

##### Phase 2

* Real-time Shioaji integration
* Signal refinement (false breakout filter)
* Dashboard upgrade

##### Phase 3

* Portfolio tracking
* Position management
* Strategy templates

##### Phase 4

* Semi-auto execution (optional)
* Risk engine enhancement

#### Scanner Scope

##### Phase 1

* Watchlist 50~200 stocks

##### Phase 2

Full Market Scan:

* TWSE ~1000 stocks
* TPEx ~900 stocks
* Total ~1900 stocks

#### Notification System

⚠️ 規劃：程式⛔ 沒有 LINE／Telegram／Email 的實作（2026-10-27 確認）。

Channels:

* LINE Notify
* Telegram
* Email

Format:

```text id="notify_001"
[BREAKOUT ALERT]

Symbol: 8088
Price: 70.5

Volume: 2.3x

Signal: BUY
```

#### Market Data Source

##### Phase 2

* Shioaji（即時行情 / Tick / 委買委賣）

---

## Pipeline 架構

系統升級後的文件邊界以四條 pipeline 描述；本檔保留整體架構總覽，細節放在
`docs/architecture/` 子目錄。

```
Data Pipeline → Analysis Pipeline → AI Pipeline → Decision Pipeline
```

| Pipeline | 子文件 | 職責摘要 |
|----------|--------|----------|
| Data Pipeline | [architecture/data-pipeline.md](./architecture/data-pipeline.md) | 外部資料取得、清洗、時間對齊、持久化 |
| Analysis Pipeline | [architecture/analysis-pipeline.md](./architecture/analysis-pipeline.md) | 指標、籌碼分數、SR Zone、分析快照與 evidence |
| AI Pipeline | [architecture/ai-pipeline.md](./architecture/ai-pipeline.md) | 模型訓練、模型狀態、推論、metrics |
| Decision Pipeline | [architecture/decision-pipeline.md](./architecture/decision-pipeline.md) | 交易行動、position sizing、停損停利、風控輸出 |

共同規則與索引見 [architecture/README.md](./architecture/README.md)。目前這是文件型架構拆分，
不代表程式碼已完全依四條 pipeline 重構。

## 整體資料流

```
FinMind API（歷史日K / 分K）      Fugle MarketData API（盤中即時，選填，見 fugle-integration.md）
    ↓ HTTP（每 5 分鐘 / 收盤後）        ↓ REST（quote/candles）+ WebSocket（candles channel）
Go Market Data Service（Fetcher）←──────┘
    ↓ BulkInsert
SQLite / MySQL / PostgreSQL（candles table）
    ↓ GetLatestN（120 根）
Indicator Engine（Go）
    ↓ Upsert
DB（indicator_snapshots）+ Redis（hash, TTL 5 min）
    ↓
Signal Engine（含 chip_scores 強度加權）
    ↓ Insert
DB（signals）
    ↓ WebSocket Broadcast
Frontend（Svelte，由 Go backend 直接 serve）
```

收盤後 `daily_close` 會依序執行日 K 更新、日線訊號掃描（只掃最新 1d K 棒是今天的標的，見 `architecture/data-pipeline.md`「收盤批次只評估當天的日 K（I-142）」）、SR Zone 驗證與籌碼日結同步。
籌碼同步由 `chip.Syncer` 寫入 institutional/margin/broker raw tables 與 `chip_scores`，
失敗時只影響自己的 `job_runs` 紀錄，不會回滾 K 線或訊號結果。

Fugle 目前預設關閉（`fugle.enabled: false`），已完成 REST/WebSocket client 與
`cmd/fugle-check` 驗證工具，尚未接上 `Fetcher`/`scheduler` 的自動排程；詳見
[fugle-integration.md](./fugle-integration.md)。

FinMind 盤中分K排程也預設關閉（`finmind.intraday_enabled: false`）——該
dataset（`TaiwanStockKBar`）需要 Sponsor 級以上 token，帳號等級不足時
`runIntradayJob` 會直接跳過，不會每 5 分鐘對 FinMind 發出注定失敗的請求；
升級帳號後改成 `true` 即可恢復，見 [finmind-integration.md](./finmind-integration.md)。

### 休市日的行為（I-139）

2026-11 起，scheduler 認得平日的休市日。原本 cron 與 `timeutil.IsMarketOpen` 只看星期幾，平日的休市日（例如年假、颱風假）照樣跑盤中與收盤，
`job_runs` 記成 success，盤中狀態把前一個交易日的資料顯示成「已更新」。

* **共用的交易日判斷**（`internal/tradingday`）：main 建立一個實例，scheduler 與 API（`/intraday/status`、`/market-day-overrides`）共用同一份快取與降級狀態，
  相近時間的呼叫端⛔ 不會得到不同的判斷。判斷順序與依據（`source`）：
  1. `weekend`：週六、週日一律休市，⛔ 不查日曆、⛔ 不看手動設定（跟只限平日的 cron 一致；**補行交易日是已知限制**，要支援得讀日曆的「補行交易」列並放寬 cron）。
  2. `manual`：當天有生效中的手動設定（`market_day_overrides`，見下）。手動設定**每次判斷都重讀**、⛔ 不快取，設定與取消在下一次判斷就生效。
     讀手動設定有自己的期限（2 秒；cron 傳的 context 沒有期限），讀不到或逾時照日曆判斷。
  3. `calendar`：TWSE 年度日曆（`market.TradingCalendar`，`holidaySchedule` 逐列分類、驗年份），跟日 K 缺漏偵測共用同一個 client、節流、breaker 與 TTL 快取。
  4. `fallback`：日曆取不到（逾時、請求失敗、breaker 開啟、年份驗證失敗）→ **一律當成交易日**（fail-open）。交易日被誤擋的代價（整天沒有盤中訊號）遠大於休市日多跑一次。
* **日曆查詢**：同一年同一時間只有一個共用請求（單一請求，其他呼叫端等它的結果）；共用請求用自己的 context 加 **5 秒逾時**，跟發起它的呼叫端脫鉤——
  呼叫端（例如畫面的 API 請求）先被取消只影響它自己（回 fallback），其他呼叫端照樣拿到結果，**呼叫端取消⛔ 不算日曆失敗**。
  共用請求本身失敗時，降級結果**共用 5 分鐘**：這段時間內所有呼叫端直接用 fallback（⛔ 不再請求、⛔ 不再等待），過了才重試。
  來源⛔ 沒有響應取消時，呼叫端最多等兩倍期限就回 fallback 並寫下降級結果，卡住的請求移出共用請求（降級期滿後重新探測；它晚回來的結果⛔ 不影響判斷）。
  交易所 client 的節流等候（等鎖與等間隔）也響應取消；已取消的請求⛔ 不推進節流時間，呼叫端自己的取消或期限（含請求送出途中與讀 body 時）⛔ 不累加 breaker。
  年度日曆快取：已取消或已過期的請求⛔ 不寫快取，較早開始、較晚回來的請求⛔ 不覆蓋較晚開始的那一份。
  進入降級時記一次 Warn `trading calendar unavailable`（帶原因碼），恢復時記一次 Info `trading calendar recovered`。
* **哪些排程看日曆**：閘門**只放在 cron 入口**，手動端點與重跑走原本的函式、⛔ 不經過閘門。

  | 排程 | 休市日 |
  |---|---|
  | `intraday` | 09:00～13:30 的**每一輪**記 `skipped`（一天 55 筆），**只寫 `job_runs`**：⛔ 不拿鎖、⛔ 不抓取、⛔ 不評估、⛔ 不寫 `intraday_rounds`／`intraday_symbol_runs`。有紀錄才分得出「確認休市」和「排程漏跑」；13:30 之後的 cron 觸發照舊⛔ 不建立紀錄 |
  | `pre_market` | 保留期清理（`job_runs` 與逐輪存證）**照跑**；回補 5 天日 K 與預熱⛔ 不跑，記 `skipped` |
  | `daily_close` | 當日取數與掃描⛔ 不跑，記 `skipped`；尾端的 `sr_zone_verify` **照跑**（驗的是最近 N 天的分析；讀不到自選清單而提早結束時也照跑，見 `architecture/data-pipeline.md`「讀不到自選清單：整輪記 failed」，I-141） |
  | `evaluation_universe_sync`（含 `candle_gap_detection`）、`chip_daily_sync` | **照原排程**：會回補或核對過去幾天的資料 |
  | `sr_analysis`、`sr_analysis_chip` | 照舊（「今天的 K 棒已入庫」的前置會讓它們自己跳過） |
  | `stock_symbol_sync`、`corporate_action_sync`、`delisting_reconcile`、`sr_evaluation` | 照跑：跟當天有沒有交易無關（公司行動依星期分片，跳過會讓那一片當週沒有覆蓋） |
  | 手動端點（`daily-close/run`、`intraday-refill/run` 等）與重跑 | 照跑（手動補抓在休市日會回「沒有當日 K 棒」） |

  `skipped` 的內容：`symbols_total=0`、`error` 是 `market_closed (calendar)` 或 `market_closed (manual)`，⛔ 不含其他文字。`fallback` 時照跑，`job_runs` 照常。
* **臨時休市（颱風假）**：年度日曆⛔ 不含當天才宣布的臨時休市，由人在排程頁的「交易日與臨時休市」設定（`PUT`／`DELETE /market-day-overrides/{date}`，見 api-reference.md）。
  三種狀態：依日曆、手動休市、手動照常開市（推翻日曆）。只接受今天或未來的平日；儲存與取消都要填原因，每次各留一列（操作者、時間、原因，只新增、⛔ 不改寫）。
  **只代表全日休市**：停班範圍（全日、上午、下午）對交易的處理不同，依交易所公告；只有部分時段停班而照常交易時⛔ 不要設定。盤中才設定的話，之前已執行的輪次照實保留，從下一輪起記 `skipped`。
  操作程序見 development-workflow.md「颱風假的手動休市」。
* **畫面**：`/intraday/status` 帶 `trading_day`，`market_open`＝交易日且 09:00～13:30；休市日自選清單每一列顯示「今日休市（日曆／手動設定／週末）」，
  日曆取不到時清單標題列提示「交易日曆取不到，照平日執行」。沒有盤中資料的提示（`session_data`）見 yahoo-intraday-integration.md。
* **程式註解裡的 I-139**：`tradingday`、`scheduler/market_closed.go`、`handler/market_day_overrides.go` 與 migration 080 的註解引用 I-139，指的就是本節。

---

## 模組關係

```
cmd/server/main.go
    ├── store（DB + Redis repos，含 UserRepo）
    ├── market（FinMindClient + Fetcher，選填 FugleQuoteClient / FugleStreamClient）
    ├── indicator（Engine）
    │       └── store.CandleRepo
    ├── signal（Engine）
    │       ├── indicator.Engine
    │       └── store.{CandleRepo, SignalRepo, ChipScoreRepo}
    ├── chip（Syncer + scoring helpers，三大法人、融資融券、券商分點、chip_scores）
    │       └── market.FinMindClient + store chip repos
    ├── scheduler（cron jobs，daily_close 收盤後跑 SR zone 驗證；chip_daily_sync 另由傍晚獨立 cron 觸發；stock_symbol_sync 每日同步股票主檔）
    │       ├── market.Fetcher
    │       ├── market.StockSymbolSyncer
    │       ├── signal.Engine
    │       └── analysis.SRZoneVerifier
    ├── backtest（Manager，透過 Python 服務執行）
    ├── analysis（Client 呼叫 Python 計算：/analyze 與 /sr-zones 共用同一個
    │       Client；Verifier 與 SRZoneVerifier 都是純 Go 比對 candles 驗證，
    │       不呼叫 Python，見 sr-zone-scoring.md「十四」）
    └── api（Gin HTTP + WebSocket Hub + 前端靜態檔案）
            ├── middleware.Auth（JWT 驗證）
            ├── handler.Auth（register / login，新帳號預設 inactive）
            ├── handler.User（GET /users, PATCH /users/:id/status）
            ├── handler.{Candle, Indicator, Signal, Watchlist, Market, Backtest, Analysis}
            ├── handler.SRZone（store.SRZoneRepo，見 sr-zone-scoring.md）
            ├── handler.Chip（GET /chips/*, POST /chips/sync）
            └── ws.Hub
```

## 認證架構

```
Client
    ↓ POST /api/v1/auth/login（email + password）
Auth Handler
    ↓ bcrypt.CompareHashAndPassword
    ↓ 檢查 user.status == "active"（否則 → 403 Forbidden）
    ↓ jwt.NewWithClaims（HS256，TTL 24h）
    ← 返回 JWT token
Client
    ↓ Authorization: Bearer <token>（每個受保護的請求）
middleware.Auth
    ↓ jwt.ParseWithClaims → 驗簽 + 驗期限
    ↓ 注入 user_id / email 至 Gin context
Handler（受保護）
```

所有 `/api/v1/*` 路由除 `/auth/register` 和 `/auth/login` 外，皆需通過 JWT 驗證。

### 使用者狀態機

```
register → inactive ──→（管理員 PATCH /users/:id/status）──→ active ──→ 可登入
                                                                  ↓
                                                              inactive（停用）
```

- 新帳號一律 `inactive`，防止未授權使用者自行進入系統
- 第一個管理員需直接修改資料庫啟用（見開發指南）
- 後續帳號可由已登入的管理員透過前端「使用者管理」頁或 API 啟用

---

## 前端頁面

⚠️ 2026-10-27 自 `CLAUDE.md` 搬入（`30d48ab`）；照原文，只改標題層級、拿掉分隔線。

* Svelte 4 + TypeScript
* Vite 5（dev server / build）
* Tailwind CSS 3
* Vitest 2 + @testing-library/svelte（單元測試）

原始碼在 `frontend/src`：`routes/` 是頁面、`components/` 是元件、`lib/api/` 是 API 層、
`lib/stores/` 是狀態。路由是 `lib/stores/router.ts` 的一個 store，由 `App.svelte`
以條件渲染切換，**沒有使用 router 套件**。

Svelte 單頁應用（`frontend/src/routes/`），登入後由 Sidebar 切換：

| 頁面 | Route | 說明 |
|------|-------|------|
| Dashboard | `dashboard` | 監控清單（即時報價/RSI/量比/趨勢/訊號/★監聽切換）+ K線圖（可疊加 MA5/MA20/MA60，個別開關）+ 訊號面板 |
| 個股分析 | `analysis` | 輸入股票代號觸發分析（`POST /analysis`），顯示支撐/壓力/進場/停損/停利，可對歷史分析手動重新驗證或刪除 |
| 支撐/壓力機率分析 | `sr-zones` | 輸入股票代號觸發 SR Zone Scoring（`POST /sr-zones`），顯示機率模型算出的區間、機率、EV/RR、可拆解交易分數；另有「訓練/更新機率模型」區塊（`POST /sr-zones/train`）。詳見 [sr-zone-scoring.md](./sr-zone-scoring.md) |
| Trade Analysis | `positions` / `trade-analysis` | 輸入股票代號產生 FLAT/LONG 共用交易決策；底層使用 immutable ledger、AVG projection、SR Zone snapshot 與 `position_analyses` 快照 ；成交表單有成交時間、預計交割日（現金帳已開且不早於期初切點時必填）與送出前的試算，交易流水標出已撤銷的成交（T-098 7.2） |
| 帳務 | `ledger` | 跟著目前選的 portfolio：現金帳（開帳、現在餘額與投影餘額、入出金與差額更正、明細）、待交割（交割確認、撤銷、逾期以台北日期標示）、切點之後的缺口、切點前成交的期初待交割，以及這個 portfolio 所有未確認的帳務操作（可用原內容重送）；最上方是「淨值」卡（現在的估值與缺口，T-098 7.3）；「股利」區塊登錄現金股利、確認入帳、撤銷與股利更正，現金明細標出股利與股利更正（T-098 7.4）。API 見 [api-reference.md](./api-reference.md)「Cash Ledger API」（T-098 7.2～7.4） |
| 歷史資料回補 | `backfill` | 勾選監控清單股票回補 K 棒（`POST /market/backfill`）；下方另有「手動計算指標」（`POST /indicators/:symbol/compute`）與「手動評估訊號」（`POST /signals/:symbol/evaluate`）兩個區塊，任意股票代號都可用 |
| 策略回測 | `backtest` | 送出回測任務（`POST /backtest`）、輪詢狀態、查看結果與逐筆交易 |
| 籌碼分析 | `chips` | 查詢籌碼摘要、歷史分數、券商分點排行，並可手動同步籌碼資料（`POST /chips/sync`） |
| 排程監控 | `scheduler` | 顯示 `pre_market`/`intraday`/`daily_close` 排程執行紀錄；上方「交易日與臨時休市」顯示今天的判斷與依據，可設定或取消手動休市／手動照常開市（見「休市日的行為」） |
| 使用者管理 | `users` | 啟用/停用帳號 |

Dashboard 的即時欄位以 REST 主動 hydrate（`/candles`、`/indicators`、`/signals`），
WebSocket 只在有新訊號時推播覆蓋，因為後端目前只會廣播 `signal` 事件。

WebSocket 訂閱不是整份監控清單，而是只對監控清單裡標記 `watched=true` 的
股票訂閱，且**同時最多 3 檔**（`store.MaxWatchedSymbols`，見
`PATCH /watchlist/:symbol/watch`）；`ws.Hub` 也有相同上限的防禦性檢查。
K線圖的 MA5/MA20/MA60 是前端用已載入的 candles 收盤價自行計算（rolling
window），不是另外呼叫 API，因為 `/indicators/:symbol` 只回傳最新一筆快照，
沒有整段歷史序列。

### 帳務寫入的重送（T-098 7.2）

成交、ADJUSTMENT 與帳務頁的所有寫入都經過 `frontend/src/lib/ledgerOps.ts`，⛔ 不直接發 POST。目的是讓「回應遺失、逾時、
重新整理、多個分頁」時都不會重複入帳，也不會把結果未知的操作當成失敗改內容再送。

* **啟用條件**：需要瀏覽器的 Web Locks（`navigator.locks`）與 `crypto.randomUUID()`，兩者只在安全環境（HTTPS 或 localhost）提供。
  缺任何一項時帳務頁與成交表單只提供讀取與試算、寫入按鈕停用，並顯示「這個環境無法安全地防止重複送出，請改用 HTTPS」；⛔ 沒有退路。
* **一筆操作一把鍵、先存後送**：建立新操作時產生一次冪等鍵，把完整請求（body 的原始位元組，含成交時間與 `operation_created_at`）
  以鍵為索引存進 localStorage（`trading_ledger_op:<鍵>`），存成功才送出；寫不進去就⛔ 不送出。
* **跨分頁寫入鎖**：每個 portfolio 一把 Web Locks 獨占鎖（`trading-ledger-write:<portfolio>`），從存入（或重讀）持有到回應處理完。
  新操作先看同一個範圍（表單種類＋對象，例如 `cash-event`、`trade:2330`、`confirm:12`）有沒有未確認的操作，有就⛔ 不建立；
  重送拿到鎖後先重讀紀錄，已被別的分頁結束就取消。每個請求 30 秒逾時（中止、當成未確認、保留紀錄）再釋放鎖。
* **排隊中的新操作**：每個範圍有一個完成記號（localStorage `trading_ledger_done:<portfolio>:<範圍>`），一筆結束（成功、確定未寫入、
  使用者捨棄）時在鎖內先換記號、再刪紀錄；記號寫不進去就保留紀錄（⛔ 不刪），之後重送會拿到原結果。新操作在等鎖之前記下記號，
  拿到鎖後記號變了（排隊期間同範圍已結束一筆，例如另一個分頁的同一筆入金剛成功）就⛔ 不產生鍵也不送出，畫面說明「這次沒有送出」、
  重新載入並保留表單內容，使用者看過最新資料再按一次才建立新操作。入金與出金⛔ 不帶預期版本，靠這條避免兩個分頁各送一次。
  記號保留 24 小時。
* **結束一筆的條件**：只有 2xx 或帶 `write_outcome: "not_written"` 的錯誤會刪掉凍結紀錄；收到 `not_written` 後下一次送出即使內容相同也用新鍵。
  401、403、`IDEMPOTENCY_CONFLICT`、`LEDGER_BUSY`、5xx、連線失敗、逾時、沒有標示的 4xx 一律保持未確認：表單鎖定、只能用原內容與原鍵重送。
  `IDEMPOTENCY_CONFLICT` 只有使用者在帳務頁明確選「核對完畢、捨棄」並再確認一次才刪。
* 頁面載入時 localStorage 裡還在的每一筆都是未確認；帳務頁列出這個 portfolio 所有未確認的操作（含各標的的成交）。
  其他分頁靠 `storage` 事件同步畫面（只同步畫面、⛔ 不用來防競爭）。
* 表單的時間以台北時間輸入（`datetime-local`，到秒），送出時轉成帶 `+08:00` 的 RFC3339；`operation_created_at` 用 UTC、到秒。
* **後端的同鍵判定**：`ledger_requests` 以請求內容的指紋判定「同鍵同內容」（回原結果）或「同鍵異內容」（`IDEMPOTENCY_CONFLICT`）。
  指紋把每個欄位編成「位元組長度:內容」再算 SHA-256（空值編成 `~`），⛔ 不用分隔字元串接：理由、證據、備註可以含任何字元，
  用分隔字元的話相鄰欄位換一種切法會撞成同一份指紋。指紋⛔ 不含 `operation_created_at` 與操作者。
* 已開帳、切點之後的成交，「試算」可以先不填預計交割日（後端照保守口徑：不設期限、扣全部預定流出與待付）；正式送出時必填。

### 估值與淨值（T-098 7.3）

正式現金、待交割與持股都在 stock_trading 本地帳（權威）。`GET /valuation` 提供一個 portfolio 在切點 T 的估值，給帳務頁的淨值卡，
之後也是 T-081 水位的分母。程式在 `backend/internal/store/cash_ledger_valuation.go`（帳務事實）與
`backend/internal/portfolio/valuation.go`（價格狀態、缺口與淨值的組合）。

* **淨值** ＝ 已入帳現金 ＋ 持股市值 ＋ 應收 ＋ 應收股利（7.4）− 應付，只有沒有任何缺口時才給；缺價⛔ 不當成 0。不完整時給已知項目的合計與「不含哪些項目」。
* **四個組成**（T 之後的事件一律排除）：
  * 已入帳現金：生效時間不晚於 T 的現金事件合計。只在「已開帳」時算：上界內有 `OPENING` 事件、生效時間不晚於 T；
    帳戶列（`portfolio_cash_accounts`）與它的 `opening_effective_at` ⛔ 不拿來判斷，事後補登的開帳⛔ 不會改掉先前「未開帳」的結果。
  * 持股：重放 `occurred_at` 不晚於 T 的持股事件，排除被撤銷的成交。撤銷依「原成交時間反映修正」——T 之後才撤銷的成交，T 的估值也排除。
  * 應收／應付：成交時間不晚於 T、未撤銷，而且仍 `PENDING`、或已確認但交割現金的生效時間晚於 T 的待交割。現金已生效的交割只算在現金，
    交割前後淨值相同（價格不變時），⛔ 不會重複計入。
  * 持股市值：股數 × 原始收盤價（`candles` 的 `1d` `close`，⛔ 不用還原價：股數是原始股數），每檔四捨五入到 4 位。
  * 應收股利（7.4，見下方「現金股利與配股」）。
* **價格**：只用到 T 時已收盤的日 K——日期早於 T 的台北日期，或等於 T 的台北日期且 T 的台北時間 ≥ 13:30:00（13:30:00 整算收盤）。
  應有的行情日沿用 T-089 的兩個日期：`settled_date`（T 的台北日期之前最近一個交易日）、`expected_date`（T 是交易日的 13:30 起是當天，否則等於
  `settled_date`）。行情日期等於 `expected_date` 才是 `ok`；收盤後當天的日 K 還沒入庫、用的是前一交易日的是 `awaiting`（畫面寫「等待今日收盤日 K」）；
  更舊的是 `stale`；沒有任何一根是 `missing`；交易日判斷沒有確認（或日 K 比應有的行情日還新）是 `calendar_unconfirmed`。只有 `ok` 算進淨值。
  盤中用前一交易日收盤是正常情況；不在自選清單或評估標的池的持股日 K ⛔ 不會自動維護，會一直是過期（納入日 K 維護屬 T-081 的 A5）。
* **缺口**：`CASH_NOT_OPENED`、`PRICE_MISSING`、`PRICE_STALE`、`PRICE_AWAITING_TODAY`、`CALENDAR_UNCONFIRMED`、`SETTLEMENT_GAP`（期初切點之後、
  成交時間不晚於 T、未撤銷卻缺待交割列的成交）、`SETTLEMENT_OVERDUE`（預計交割日早於 T 的台北日期、仍未確認；交割日當天還不算）。
  `FX_UNAVAILABLE` 保留給 T-097（首版只有 TWD）。
* **重現與一致性**：回應帶三個上界（現金事件、持股事件、待交割的最大 ID，沒有就是 0）。帶上界重算時只看 ID 不超過上界的列，待交割的狀態⛔ 不讀
  `status` 欄，改從「交割現金事件、撤銷事件是否在上界內」推導。前提：所有帳務寫入都先鎖 portfolio，同一 portfolio 內 ID 的配置順序就是提交順序，
  上界以內的列在當時都已可見。但三個上界是分三個語句讀的，**一定要來自同一個快照**：整個讀取（上界、帳務與日 K）包在一個唯讀快照
  （PostgreSQL／MySQL 是 REPEATABLE READ）裡，⛔ 不能改成 READ COMMITTED。反例：讀完持股事件上界、還沒讀待交割上界時，有人撤銷一筆缺待交割列的成交
  （同一個事務新增 `TRADE_CANCELLED` 與一列 `CANCELLED` 的待交割）。各讀各的話，待交割上界含那一列、持股上界⛔ 不含撤銷事件，那筆成交就被算成
  `PENDING` 應付，而不是缺口——這個狀態從來沒存在過。2026-12-09 的變異驗證：改成 READ COMMITTED 時，在兩次上界查詢之間插入這筆撤銷的
  PostgreSQL 測試失敗（缺口消失、多出應付）；只在讀完全部上界之後才提交的並行測試則照樣通過，所以並行測試⛔ 不足以證明快照可以拿掉。
  * 例外：舊版回退期間的寫入⛔ 不鎖 portfolio，那段時間的估值⛔ 不保證可重現（回退期間本來就暫停正式水位）。
  * 價格⛔ 不在重現範圍：日 K 修正時會覆寫，當時還沒入庫的日 K 事後也會出現，所以價格狀態與價格類缺口跟著⛔ 不保證重現。回應記下當次用的價格與行情日期，
    要存估值快照的一方（T-081）自己保存。
* **已知限制**：股票分割與減資⛔ 不會自動調整持股股數，系統也⛔ 不偵測，由使用者用 ADJUSTMENT 更正；估值快照⛔ 不存 DB；未實現損益與 ROR 屬 T-081。
* 帳務盤點（缺待交割的成交、已撤銷的成交、逾期未入帳的股利）的唯讀 SQL 在 `scripts/t098-ledger-inventory.sql`，用法見 `development-workflow.md`「T-098 帳務盤點」。

### 現金股利與配股（T-098 7.4）

現金股利人工登錄、分兩步：先登錄**股利權利**（標的、除息日、預計發放日、預估淨額；股利總額與扣除說明選填、只做紀錄），收到時再**確認入帳**，
用實收淨額與實際時間寫一筆 `DIVIDEND` 現金事件；收到才登錄的可以一次做完（預計發放日與預估淨額沒帶時補成入帳日期與實收淨額），結果跟分兩步相同。
金額採現金基礎（實際入帳多少記多少）；股價在除息時已經反映。程式在 `backend/internal/store/cash_ledger_dividend.go`。

* **狀態**：權利表只新增，狀態在讀取時推導（已撤銷／已入帳／待入帳），帶上界回查時推導得回當時的狀態。已入帳的⛔ 不能撤銷，實收記錯用差額更正。
* **規則**：要已開帳；除息日⛔ 不早於期初切點的台北日期；預計發放日⛔ 不早於除息日；同一標的同一除息日只能有一筆有效權利（`DIVIDEND_EXISTS`）；
  入帳時間⛔ 不早於除息日的台北 00:00、⛔ 不早於期初切點。入帳與撤銷互斥（`DIVIDEND_NOT_PENDING`）。
* **股利調整**：`ref_event_id` 指向 `DIVIDEND` 的 `CORRECTION`，標的、除息日、權利 ID 沿用原股利；只能直接引用 `DIVIDEND`（⛔ 不允許更正鏈），
  而且要依現金重放的排序（生效時間 → 同時次序）嚴格排在原股利之後——⛔ 不靠 ID 決定先後。一筆股利的收益 ＝ `DIVIDEND` ＋ 它的股利調整，
  每筆現金事件只計一次；T-081 用這個辨識投資收益（其他現金事件⛔ 不算股利）。
* **估值**：看那一檔實際用的價格是否含息，⛔ 不看 `expected_date`。
  * 有效權利：上界內、上界內⛔ 沒有撤銷、除息日不晚於 T 的台北日期。已入帳：上界內有 `DIVIDEND`、生效時間不晚於 T。
    含息價：T 時持有、用的價格日期早於除息日。
  * **應收股利**：有效、還沒入帳，而且⛔ 不是「含息價且那一檔算進淨值」（例如除息日 13:30 前用前一交易日收盤、狀態 `ok`，股利已在股價裡）。
    盤後除息日日 K 還沒入庫（`awaiting`、那一檔⛔ 不算進淨值）時照算。金額：已入帳、現金待生效的用實收淨額，其他用預估淨額。
  * **已入帳、但價格仍含息且那一檔算進淨值**（例如除息日 10:00 入帳、11:00 查）：現金與股價都含股利，列缺口 `DIVIDEND_RECEIVED_BEFORE_EX_PRICE`、
    `nav` 是 null，已知合計扣掉到 T 為止的股利收益（`excluded` 加 `dividend:<權利 ID>`）；除息日收盤日 K 入庫後恢復。
  * `DIVIDEND_OVERDUE`：預計發放日早於 T 的台北日期、仍待入帳（發放日當天還不算；已入帳待生效的⛔ 不算），預估淨額照樣算進已知合計。
* **配股（股票股利）**：⛔ 沒有專用事件，用持股頁的 ADJUSTMENT（人工校正工具、設成目標值）。時間固定填**除權日 13:30:00**，跟估值的價格切點一致：
  13:30 前用舊股數 × 含權價，13:30 起用新股數 × 除權日收盤。目標值以 13:30:00 那一刻的持股（含除權日上午的買賣）為準：更正後股數 ＝ 那一刻股數 ＋ 配股股數，
  更正後 AVG ＝ 那一刻總成本 ÷ 更正後股數（4 位）。零股折發的現金登錄成現金股利。
  * **限制**：之後撤銷或補登時間早於 ADJUSTMENT 的成交，重放會回到 ADJUSTMENT 的目標值、⛔ 不反映那次變動，也⛔ 不報錯，要重做一次 ADJUSTMENT。
    成交（含補登）與撤銷的回應帶 `later_adjustments`（同一標的、依重放順序排在後面的 ADJUSTMENT），回應當下重新計算（原鍵重送也一樣），前端顯示提醒。
* **撤銷超賣**：撤銷一筆買入會讓後面的賣出超賣時，回 422 `CANCEL_CAUSES_OVERSELL`，`details` 指出那筆賣出（事件 ID、時間、股數、當時可賣股數、
  有待交割時的待交割 ID），前端用中文說明。成交補登造成的超賣照舊是 `INVALID`。

### 手動觸發端點（不限監控清單）

排程只會處理監控清單裡的股票；以下端點刻意設計成**任意股票代號**都能用，
用於補算/確認監控清單之外的股票（例如剛上市的 ETF、只是想先看看資料夠不夠）：

| 端點 | 說明 | 前提 |
|------|------|------|
| `POST /market/backfill` | 補歷史 K 棒 | 無 |
| `POST /indicators/:symbol/compute` | 手動算一次指標快照並寫入 | candles ≥ 35 根 |
| `POST /signals/:symbol/evaluate` | 手動跑一次訊號判斷（內部會先呼叫指標計算） | candles ≥ 35 根 |

三者都在「歷史資料回補」頁面有對應 UI，也可以直接呼叫 API（見
api-reference.md）。

## 兩個標的清單：`watchlists` 與 `evaluation_universe`

系統有**兩份彼此獨立的標的清單**，職能完全不同。搞混會導致嚴重的成本誤判，
所以先講為什麼不合併。

### 為什麼不能合併

`watchlists` 驅動**六個**流程，每加一檔就同時乘上六份成本：

| 流程 | 觸發頻率 | 每檔成本 |
|---|---|---|
| `runIntradayJob` | 盤中**每 5 分鐘** | 1 request |
| `runPreMarket` | 每日 08:50 | `BackfillHistory(5 天)` |
| `RunDailyClose` | 每日 15:00 | 1 request ＋ signal 評估 |
| `runChipDailySync` | 平日 22:00（見下方「平日收盤後批次的時間」） | **2 requests**（法人＋融資券） |
| `runSRZoneVerification` | 每日盤後 | SR zone 驗證計算 |
| SR evaluation 排程 | `symbols: []` 時 | replay 母體 |

盤中那一列是決定性的：FinMind 節流是 5 req/min，把 135 檔放進 watchlist
會讓**光是一輪盤中掃描就要 27 分鐘**，而它應該每 5 分鐘跑完一次。
這不是「比較慢」，是**根本不可行**。

所以研究用的標的池必須與 watchlist 分離。

### 現況職能

| | `watchlists`（11 檔） | `evaluation_universe`（135 檔） |
|---|---|---|
| 盤中分 K | ✅ 每 5 分鐘 | ❌ |
| 盤前補缺口 08:50 | ✅ | ❌ |
| 收盤日 K ＋ signal 15:00 | ✅ | ❌ |
| **日 K 維護 19:30** | ❌ | ✅ **唯一職能** |
| 籌碼同步 22:00 | ✅ | ❌ |
| SR zone 驗證 | ✅ 每日盤後 | ❌ |
| **SR zone production 分析** | ✅ **平日 20:30 ＋ 23:00** | ❌ |
| 排程版 SR evaluation 的母體 | ✅ | ❌ |
| **公司行動同步 06:30** | ✅ **每個排程日全量** | ⏳ 分片輪替（見下） |

**production 分析排程（2026-08-20 起）**：`watchlists` 每檔每交易日跑**兩輪**帶身分追蹤的
SR zone 分析——20:30 那輪拿到的是前一日籌碼，23:00 那輪（`sr_analysis_chip`，晚於 22:00 的籌碼採集）才有當日的。
它是 `stock_sr_zone_analyses` 的 production 母體來源，也是 [`todo.md`](./todo.md) T-049 前置①
（新舊兩套 active 事件集合逐日並行比對）的前提。
⚠️ **它不是 decision replay 的前提**（2026-09-01 更正）——replay 讀的是 `candles`
（`run_decision_replay()` → `_load_db_sources()`），不讀 `stock_sr_zone_analyses`。
預設關閉，細節見 [`api-reference.md`](./api-reference.md) 的
`POST /scheduler/sr-analysis/run`。

**平日收盤後批次的時間**（T-093，2026-12-02 起；live 與 repo 預設相同）：平日 14:00～18:00 只剩 15:00 的收盤批次，其餘排到 19:30 之後。

| 時間 | 排程 | 先後限制與理由 |
|---|---|---|
| 15:00 | `daily_close`，緊接 `sr_zone_verify` | 時間寫死在程式裡（可設定是 `todo.md` T-076）；約 2.5 分鐘 |
| 19:30 | `evaluation_universe_sync`，緊接 `candle_gap_detection`（`EVALUATION_UNIVERSE_CRON`） | 維護評估池的日 K；自選清單的標的目前都在池裡（`evaluation-universe-selection-plan.md`「watchlist 的分級保留」；被判不合格時⛔ 不保證），**15:00 拿不到的當日日 K 由這一輪補上**——20:30 的 SR 分析依賴它。⛔ 不在自動重跑的範圍；約 26 分鐘＋缺漏偵測（預算 5 分鐘），最晚約 20:02 結束，⛔ 不搶 22:00 籌碼採集的 FinMind 額度 |
| 20:30 | `sr_analysis`（`SR_ANALYSIS_CRON`） | 自選清單；要用當日日 K（沒有的標的以「最新 K 棒不是今天」跳過），**必須晚於日 K 維護**（見下方「為什麼 SR 分析排在日 K 維護之後」）；前一日籌碼；收盤後的第一份分析 |
| 22:00 | `chip_daily_sync`（`CHIP_SYNC_CRON`） | 法人傍晚、融資券晚間才發布，太早抓會是空資料 |
| 22:30 | `sr_evaluation`（`SR_EVALUATION_CRON`；live 停用） | 晚於籌碼採集 |
| 23:00 | `sr_analysis_chip`（`SR_ANALYSIS_CHIP_CRON`） | 晚於籌碼採集 1 小時（採集約 4 分鐘），才有當日籌碼 |

* **為什麼 SR 分析排在日 K 維護之後**（T-093 v1.4，2026-12-04）：15:00 的收盤批次（`daily_close` 的 `FetchAndStoreDaily`）只拿得到一部分自選股的當日日 K——
  上游晚發布的標的那時最新一根還是前一天，`daily_close` 照樣記 `success`、⛔ 沒有 `daily fetch failed`，看不出來。2026-12-01～12-03 每天有 4～7 檔（`2330`、`3630`、`5490` 三天都在內）
  是日 K 維護那一輪才寫進來的。以前 17:00 的 SR 分析能分析到全部 11 檔，靠的是 16:00 的日 K 維護先補上；T-093 v1.3 把 SR 分析排在日 K 維護之前（19:00），
  12-03 就有 4 檔以「最新 K 棒不是今天」跳過，延到 23:00 含籌碼那輪才分析到。改成 20:30，離日 K 維護的正常結束（約 19:56～20:02）約半小時。
  ⚠️ 仍然只是時間錯開、⛔ 沒有先後鎖：日 K 維護拖過 20:30 時，還沒補到的標的照樣跳過，由 23:00 那輪補上。同一件事曾讓 15:00 的日 K 訊號用到前一天的 K 棒，I-142 起收盤批次只評估當天的日 K（見 `architecture/data-pipeline.md`「收盤批次只評估當天的日 K（I-142）」）。
* **live 驗收**（切到 20:30 之後的第一個交易日 2026-12-04；12-07 唯讀查）：`sr_analysis` 20:30:00 開始、1 分 48 秒、`success`，`sr analysis done` 的 `analyzed` 11、`skipped` 0、`failed` 0；
  11 檔的當日日 K 都在 20:30 前入庫——5 檔由 15:00 的收盤批次寫入（15:00～15:01），6 檔由日 K 維護補上（19:30～19:52）；日 K 維護 19:30～19:56、缺漏偵測 19:56 結束（照舊 `partial`，`issue.md` I-113）；
  15:05～19:29 ⛔ 沒有批次；22:00、23:00 照常；`cron register failed` 0。對照 v1.3 的 19:00（12-03）那輪有 4 檔以「最新 K 棒不是今天」跳過。
* 沿革：2026-10-28 起 live 用環境變數把籌碼採集與含籌碼的 SR 分析後移到 22:00／23:00（原 21:00／22:00）；2026-12-02（T-093）把 `sr_analysis` 從 17:00、
  `evaluation_universe_sync` 從 16:00 移到 19:00／19:30，空出平日 14:00～18:00，repo 的預設值也一併對齊 live；2026-12-04（T-093 v1.4）`sr_analysis` 再移到 20:30（原因見上一點）。部署窗口（平日 14:05～14:50、15:12～15:50）因此只剩收盤批次在附近；
  部署前「沒有排程在跑」的確認照舊保留。
* 改了這些時刻（含 15:00 收盤）就要同步 `deploy.sh` 的可部署時段 `DEPLOY_WINDOWS`（T-094；`development-workflow.md`「部署腳本：失敗即停」的「部署閘門、回滾清單的歸屬與部署後驗證」）。
* 這幾個 cron 改時間時，先後限制要照上表；`stale` 門檻寫死在程式裡（`api-reference.md`），同一天內延後幾小時⛔ 不受影響，但⛔ 不能改成比門檻稀疏。
* 改 live 時刻的窗口、當天重跑或漏跑的判定與補跑：`development-workflow.md`「只改 live 的環境變數」。

### 日 K 維護（`evaluation_universe_sync`，平日 19:30）會跳過「今天已有日 K」的標的

這支排程逐檔對池內標的呼叫 `BackfillHistory(days)`，在 FinMind 的 5 req/min 下
135 檔約需 **27 分鐘**。它取到池成員之後、送請求之前會做**兩道過濾**，順序固定：

| 順序 | 過濾 | 依據 | 計數欄位 |
|---|---|---|---|
| 1 | 剔除**已下市**的池成員 | `StockSymbolRepo.StatesBySymbols(池成員)` 的 `is_listed` | `delisted` / `stock_symbol_unknown` |
| 2 | 剔除**今天已有日 K**的標的 | `CandleRepo.SymbolsWithCandleOn(池成員, "1d", 台北當日)` | `skipped` |

（第 1 道 2026-08-27 起，原記於 `issue.md` I-094；第 2 道 2026-08-25 起，原記於
`todo.md` T-062，兩者都已收斂。）

**順序不能換。** 反過來的話，已下市但今天剛好被跳過的標的不會進入下市計數，
`delisted` 會隨當日的跳過情況浮動，看的人無從判斷池裡到底累積了多少死標的。

#### 下市過濾（第 1 道）：判定是三態，不是布林

`evaluation_universe.active` 與 `stock_symbols.is_listed` 是**兩份獨立維護的清單**——
前者由選池流程維護，後者由 `stock_symbol_sync`（每日 06:30）自 TWSE 清冊同步，
兩者之間沒有任何連動。少了這道過濾，下市標的會每天被發一個註定拿不到資料的請求並記
`success`，而且數量隨時間累積。

| 主檔狀態 | 處置 | 計數 |
|---|---|---|
| `is_listed = true` | 保留，照常回補 | — |
| `is_listed = false` | **過濾** | `delisted` |
| **主檔查無該 symbol** | **保留**（fail-open） | `stock_symbol_unknown` |

⚠️ **第三態不能省，而且缺席語意要在呼叫端寫死**：`StatesBySymbols` 回傳的 map 裡
**沒有那個 key 是「主檔還沒收錄」，不是「已下市」**。新入池的標的可能還沒被
`stock_symbol_sync` 收錄，主檔同步失敗那天也會整批查無。兩者的處置相反
（前者保留、後者過濾），**寫錯不會有任何東西報錯**——標的會靜默停止更新，
那正是下方「日 K 缺漏偵測」要消滅的失敗模式。

**查詢本身失敗時維持全量回補**（記 Error log），降級方向與第 2 道一致：
「多抓一點」可接受，「靜默少抓」不可接受。

**刻意不採「一次性把 `evaluation_universe.active` 設 false」**：那會在主檔誤判
（例如某天清冊抓取不完整）時**靜默清掉池成員**，而重新入池是人工動作。
每輪重新過濾則是可逆的——主檔隔天恢復，抓取就自動恢復，這由
`TestEvaluationUniverseSyncResumesAfterRelisting` 釘住。

**`StatesBySymbols` 回傳值帶 `market` 不只帶布林**：這是刻意的，下方「日 K 缺漏偵測」的
個股核對要靠它決定打上市還是上櫃端點（實測池內上市 101 / 上櫃 34）。只回布林會逼
偵測再查一次主檔，或退回逐檔查詢——而逐檔查詢在 135 檔就是 N+1，
正是這支批次方法要消滅的東西（`List` 會載入整份主檔，實測 49,458 列）。

**查詢一定要把池成員帶進去。** `candles` 的複合索引是 `(symbol, timeframe, ts)`，
symbol 是首欄；只約束 `timeframe` 與 `ts` 的話 PostgreSQL 16 沒有 skip scan 可用，
會退化成整張 `candles` 的 seq scan。live 實測（2026-08-25 review）：

| 查詢 | 計畫 | 耗時 | buffers |
|---|---|---|---|
| 只限 `timeframe` ＋ `ts` | Parallel Seq Scan（掃掉 211,837 列） | 368 ms | 13,814 |
| 加上 `symbol IN (池 135 檔)` | **Index Only Scan**（Heap Fetches: 0） | **1.96 ms** | 409 |

呼叫端本來就有那份清單，要問的問題也正是「**這些**標的今天抓過了沒」，
所以這不需要新增索引。

**為什麼跳過是安全的**：跳過的前提是「已存在的當日日 K 是定案值」。池內標的
**不進盤中掃描**（見上方職能表），所以它們的當日日 K 只有兩個來源——
`daily_close`（15:00，只涵蓋與 watchlist 重疊的那幾檔）與這支排程自己（平日 19:30），
兩者都在收盤後。不存在「跳過了一根還會變動的盤中值」。

> ⚠️ **這個論證依賴「池不進盤中」這條分工。** 若日後把池接進盤中掃描，或任何會在盤中
> 寫入日 K 的流程涵蓋到池成員，這個最佳化就不再安全，而且**不會有任何東西報錯**。
> 要動那條分工之前，先回頭改 `dropSymbolsSyncedToday`。

**這是效率與配額的最佳化，不是資料正確性的守門**：`BackfillHistory` 抓的是
`today-days ~ today`（`days` 預設 10）且 `BulkInsert` 走 upsert。跳過機制解的是
「中斷後補齊要重跑整輪 27 分鐘」與「池成長後每輪都全量重抓」。因此
**查詢失敗時退回全量抓取而不是整輪放棄**——降級方向刻意選「多抓一點」，少抓會靜默漏標的。

> ⚠️ **跳過會關掉一個原本存在的自癒性質**（2026-08-26 更正，原記於 `issue.md` I-091）。
> 這裡原本寫著「某天漏掉的 K 棒**隔天那輪本來就會補回來**」——那句話在導入跳過之後
> **只對尾端成立**：
>
> * **尾端缺口（今天沒抓到）會自癒**：該檔沒有當日 K 棒 → 不會被跳過 → 隔天連同
>   10 天視窗一起重抓。
> * **視窗中間的缺口不會自癒**：只要該檔**今天有** K 棒就會被整檔跳過，
>   五天前那個洞永遠不會被重新抓取。導入跳過之前，每檔每天都重抓 10 天視窗，
>   任何 10 天內的洞都會被 upsert 補平——那個性質已經沒有了。
>
> 這是 T-062 的副作用，**當時沒有識別到**。缺口偵測因此不能只看「本輪筆數」或
> 「最新日期」，必須對整池的**實際日期集合**掃缺洞——那就是下一節的
> `candle_gap_detection`（原記於 `issue.md` I-091）。

#### 終止上市對帳（`delisting_reconcile`，每日 07:00）：補日期與告警，**不判定是否上市**

（T-071，2026-09-07 實作。原始需求是「用 TWSE 終止上市 CSV 設定下市」，查證後方向改變。）

**判定權責是單向的**：`stock_symbols.is_listed` **只由 TWSE ISIN 清冊的缺席決定**
（`stock_symbol_sync`，每日 06:30）。這支排程抓 TWSE「終止上市公司」CSV
（`rwd/zh/company/suspendListing?response=csv`），只做兩件事：

1. 把官方的**終止上市日期**補進 `stock_symbols.delisted_date`（身分可證者才投影）；
2. 主檔與官方名單對不上時**告警**（該輪收成 `partial`）。

**全程唯讀 `is_listed`。** 三個理由：

* **系統已經在做了，而直接套用會弄壞正在交易的股票**：2026-09-04 實測 CSV 的 265 筆
  只有 4 筆出現在 `stock_symbols`——1 筆（`2867` 三商壽）的 `is_listed` 早就是 `false`
  （08-31 標的，比官方終止日還早一天），另外 3 筆**都還在交易**
  （`6423` 轉上櫃、`2432` 與 `2301` 是代號重用）。**淨效果是「修 0 筆、壞 3 筆」。**
  其餘 261 筆根本不在主檔——ISIN 清冊只列現存證券，早年下市的從未被收錄。
* ⚠️ **代號會被重用**：這份 CSV 含**歷史**紀錄，而主檔**一個代號只有一列、沒有世代歷史**。
  2002 年終止上市的「光寶電子(2301)」與今天正在交易的「光寶科(2301)」是兩家公司。
  CSV 也沒有 ISIN 可以直接建立身分關聯，只有「終止日＋公司名稱＋代號」。
  ⛔ **日期規則救不了 `2301`**：光寶科的 `listed_date`（1995-11-17）**早於** CSV 的終止日
  （2002-11-04），「終止日晚於上市日」照樣命中——擋下它的是名稱比對那條。
* **上櫃不必另找來源**：這份 CSV 只有上市，而上櫃下市同樣由 ISIN 清冊缺席涵蓋。

因為代號重用，投影**不是**「代號相符就寫」：要通過名稱正規化後相符、
`listed_date` 早於終止日等一整組 fail-closed 規則，而且**每輪重算**
（規則、CAS 契約與 provenance 語意見 [`database-schema.md`](./database-schema.md)
的 `delisting_events`）。對不上的一律只告警。

**前置是依賴，不是時間錯開**：當日的 `stock_symbol_sync` 必須已經成功
（查 `job_runs` 的 latest-per-job），否則整輪 `failed`。sync 沒跑成功時
`is_listed` 是舊的或不完整的，拿它當投影前置沒有意義；cron 排在 06:30 之後
只是常態安排，sync 可能失敗、被停用、逾時或與手動觸發重疊。

**cron 與手動端點共用一把鎖，也共用同一個 `job_name`。** 手動端點
（`POST /api/v1/scheduler/delisting-reconcile/run`）**同步取鎖，取不到回 409**——
⛔ 不沿用 `evaluation_universe_sync` 的「先回 202 再由背景 goroutine 靜默跳過」。
被擋掉的 cron 輪次**不寫 `job_runs`**：兩個入口共用 `job_name`，寫一筆 `failed`
會在 `GetLatestPerJob`（`ORDER BY started_at DESC, id DESC`）下蓋掉手動那次的成功。
⚠️ 這與 `sr_analysis` 的處置相反，因為那邊的兩支 cron 是兩個不同的 `job_name`。

**縮水防護**：本次筆數低於**上次 accepted 快照**時整輪 `failed`。
基準是快照不是累計事件數——後者在來源更正一次之後就永久鎖死。
人工核可走 `?accept_shrink=1`，⛔ **只放行 `0 < row_count < 上次 accepted`**；
來源回 0 筆是硬失敗，與那個參數無關（放行 0 會把所有事件標記成消失，
並把基準降成 0，防護永久失效）。cron 路徑**結構上拿不到這個 override**——
cron 入口不收這個參數，不是靠呼叫端記得傳 `false`。

**寫入失敗一律整輪 rollback，⛔ 不得降級成 X／RX。** X（`concurrency_conflict`）
與 RX（`revocation_conflict`）的定義是「CAS 落空＝`UPDATE` 影響 0 列」，
**不含 DB error**。把 error 也算成 X 會同時壞兩件事：分類語意（看 log 的人分不出
「被並行改動」與「寫入根本失敗」），以及 all-or-nothing——**MySQL／SQLite 的單句錯誤
不會中止整個 transaction**，於是事件與 accepted 快照照樣 commit、投影卻沒寫進去。
（2026-09-08 review 修正；回歸測試 `TestReconcileAbortsWhenProjectionWriteFails`。）

**解析器對格式變動是 fail-closed 的。** 兩行 header 要**明確辨識**
（第 2 行的三欄依序必須含「日期」「名稱」「編號」），header 之後的非空列
只要有任何格式錯誤（欄位數不足、空欄、日期解析失敗）就**整輪失敗**。
⛔ 舊版是「解析不出日期就略過」——那讓 header 與**壞掉的資料列**走同一條路，
只要還剩一筆有效資料就算成功。欄位被插入或重排時筆數不變，縮水防護攔不住，
錯位的資料會把舊事件標成消失並撤銷正確的投影。空行仍然容忍（CSV 的正常結尾形態）。

**`delisted_date` 是 DATE，比較一律用掛鐘日期**（`store.DateKey` /
`store.SameCalendarDay`）。⛔ 不得先 `.UTC()` 再取日期：MySQL 依 `config.yaml` 的
DSN 範例會帶 `loc=Asia/Taipei`，`2026-09-01 00:00 +08` 轉 UTC 後是 **2026-08-31**，
身分鍵、事件 id 查找與「同一天」比對會整批差一天而且不報錯。

**對帳分類**（兩個方向，各自計數；括號裡是 log 的欄位名）。

方向一：CSV → 主檔。母體是本輪解析出的每一筆事件，**依序判定、先命中先歸類、每筆恰好一類**（總和＝`event_rows`）：

| 序 | 類 | 條件 | 等級 | 處置 |
|---|---|---|---|---|
| 1 | N（`no_master`） | 主檔查無此代號 | — | 正常（2026-09-04 實測 261/265） |
| 2 | B（`still_listed`） | `is_listed = true` | Info | 代號重用或轉櫃，不動作 |
| 3 | U（`unresolvable`） | `market`／`security_type` 不符，或 `listed_date IS NULL` | **Warn** | 缺身分依據，等人工 |
| 4 | C（`generation_gap`） | 終止日早於 `listed_date` | Info | 明確的代號重用 |
| 5 | D（`identity_doubt`） | 名稱不符／多筆歧義／**人工值且日期不同** | **Warn** | 保留事件、⛔ 不寫主檔，等人工 |
| 6 | M（`manual_matched`） | 通過投影規則 1～6，但主檔是人工值且日期相同 | Info | ⛔ 不寫主檔、⛔ 不補 provenance |
| 7 | X（`concurrency_conflict`） | 通過投影規則 1～6，但寫入時 CAS 落空 | **Warn** | 安全跳過、⛔ 不重試 |
| 8 | P（`projected`） | 通過投影規則 1～6，ownership 是空值或 job-owned | — | 寫入／維持 `delisted_date` ＋ `delisted_event_id` |

投影規則見 [`database-schema.md`](./database-schema.md) 的 `delisting_events`。⚠️ 順序有意義：`2432` 在第 2 步就歸 B，⛔ 不會再算進 C。
job-owned 的不同日期⛔ 不是 D——那是合法的來源更正，走 P 替換。

方向二：主檔 → CSV。母體是主檔裡已下市的上市股票，**只計需要處置或需要人看的結果**——⛔ 不是窮盡分割（穩定的 job-owned 投影⛔ 不屬於任何一類），R、RX、A 彼此不重複：

| 類 | 條件 | 等級 | 處置 |
|---|---|---|---|
| R（`projection_revoked`） | job-owned 且 candidate 數 ≠ 1，撤銷成功 | **Warn** | 兩欄清成 `NULL` |
| RX（`revocation_conflict`） | 同上，但撤銷的 CAS 落空 | **Warn** | 安全跳過、⛔ 不重試 |
| A（`source_missing`） | `is_listed = false` 的上市股票、非 job-owned、CSV 查無 candidate | **Warn** | 只告警：主檔標示已下市，但官方名單沒有可投影的候選，**原因待查**——可能是清冊抓取異常、證券類型變更，也可能是名稱不符或缺 `listed_date`（這兩種都會讓 candidate 數為 0，規則見 `database-schema.md`）；A 本身⛔ 無法分辨是哪一種 |

**`partial` 的條件**：U、D、X、R、RX、A 或來源更正任一 > 0（M ⛔ 不算——人工值與來源一致是好事）。`job_runs.error` 寫 `delisting_reconcile: source_missing=… unresolvable=… …`（只有類別名與數字），完整計數（含 N／B／C／M／P 與 `event_rows`）只在 log 的 `delisting reconcile completed`。
來源更正的三態（改名／重現／首次缺席）**各自 Warn 一次**且是**邊緣觸發**
（持續缺席不重複告警）。⛔ 只留 aggregate 數字不夠——upsert 之後舊名稱與缺席時間
就消失了，`identity_doubt=2` 這種數字無從查起。

**dev 驗收實測（2026-09-08）**：手動端點跑兩輪，結果與計畫書的預測完全一致。

| 項目 | 實測 |
|---|---|
| `job_runs` | `success`、`symbols_total=265`（distinct 代號數）、`symbols_failed=0`、`error` 空 |
| 事件／快照 | active 265、missing 0、快照 1 筆 `accepted`（`row_count=265`） |
| 方向一 | N 261 ／ B 3 ／ P 1 ／ 其餘 0，**合計 265 == `event_rows`**（每筆恰好一類） |
| 方向二 | R／RX／A 皆 0 |
| `2867` | `delisted_date=2026-09-01` ＋ `delisted_event_id` 指向**同代號同日期且仍 active** 的事件 |
| `2301`／`2432`／`6423` | 兩欄皆 `NULL`；**`2432` 記 B 不是 C**（規則 1 先命中） |
| 併發 | 第二次觸發同步回 **409**，且**沒有**寫 `job_run` |
| 冪等（第二輪） | 事件仍 265（無重複）、快照增為 2 筆（設計如此）、`2867` 的 provenance 不變、**`projected=1` 而不是 `concurrency_conflict`**——穩定的投影沒有被誤判成衝突 |

⚠️ **dev 補跑時 ISIN 端點會被節流**：盤中連續請求時 300 秒讀不到任何 body
（實測 `body_bytes=0`，但同一容器用 `wget` 拉得下 8.35MB），而
`delisting_reconcile` 的前置依賴正是「當日 `stock_symbol_sync` 成功」。
dev 補跑要把 `STOCK_SYMBOLS_TIMEOUT_SEC` 調大（實測 900 秒可過），
那組旋鈕 2026-09-08 才補進 `docker-compose.dev.yml`。

**live 啟用（2026-09-08 10:57）**：`DELISTING_ENABLED=true` 確認已進容器，
migration 76 已套用，兩張新表與 `stock_symbols` 的兩個新欄位、FK／CHECK／UNIQUE 全部就位，
新端點回 401（存在且受保護），排程頁顯示 `尚未執行`（＝**已註冊**、未跑過）。
**首輪是 2026-09-09 07:00**。
⚠️ 首輪之前那列會標「已延遲未執行」——stale 門檻 26 小時而它從未執行過，是正常的。

**live 觀察（2026-09-09～11-03；原記於 `todo.md` T-071 的驗收條件 7，2026-11-03 收斂）**：要看的是 A 類每天幾筆、是不是真陽性，據此決定 A 類維持 Warn 還是升級。2026-11-03 唯讀查 live：

| 項目 | 結果 |
|---|---|
| `job_runs`（保留期內 10-04～11-03，31 輪） | success 19、failed 12、**⛔ 沒有 partial** → 能確認的 19 輪 A 類都是 0（A > 0 一定收成 partial、`error` 帶 `source_missing`） |
| failed 的 12 輪 | 全部⛔ 不是對帳邏輯的問題：`timeout` 4 輪（10-06、10-08、10-13、10-14，取 CSV 逾時，與 I-123 同類；I-123 已收斂，見 `architecture/data-pipeline.md`「live 的觀察（2026-11-13～11-27，新主機）」）；`internal_error` 8 輪**全部是前置不成立**——那 8 天的 `stock_symbol_sync` 都是 `partial`（`symbol_sync:timeout`）。當時整輪失敗記成 partial、對帳的前置不成立記成 `internal_error`；I-126 之後分別是 `failed` 與 `delisting_reconcile:stock_symbol_sync_not_ready`，2026-11-02 起由自動重跑吸收（[`data-pipeline.md`](./architecture/data-pipeline.md)「失敗後的自動重跑」） |
| 快照 | 09-09～11-03 共 40 筆、全部 accepted、分佈在 40 天；`row_count` 一直是 265 |
| 事件與投影 | 事件 265 筆 active、0 筆 missing；投影 1 筆 job-owned（`2867`）、人工值 0 |

⚠️ **證據有缺口**：觀察期間每天該記的 A 類筆數⛔ 沒有記下來，09-09～10-03 的 `job_runs` 已過 30 天保留期——那段 21 輪成功的 A 類查不到；能確認的只有 19 輪（其中 12 輪是交易日）。
**決定（2026-11-03 使用者確認）：A 類維持 Warn。** 能確認的觀察⛔ 沒有任何陽性可評估，升級⛔ 沒有依據；A 只代表「沒有可投影的候選」，原因要人工查，job 自己判斷不了、也修不了，升級成整輪失敗也沒有幫助。

**已知限制：上櫃沒有第二來源可對帳。** 這份 CSV 只涵蓋上市，
上櫃的終止日期沒有官方名單可補，也就沒有對帳的第二意見——
上櫃標的的 `delisted_date` 只會有人工值或空值。

#### 日 K 缺漏偵測（`candle_gap_detection`）

**要解的問題**：上面那支排程的 `success` 只代表「請求沒失敗」，不代表「拿到了該有的
資料」。2026-08-25 那輪 135 檔全成功、`symbols_failed=0`，其中 `2867` 只回了 3 根
（視窗內有 7 個交易日），**沒有任何東西報錯**。

**沒有自己的 cron**：掛在 `runEvaluationUniverseSync` 尾端（回補之後才有意義），
但寫**獨立的 `job_runs` 紀錄**，比照 `sr_zone_verify` 掛在 `daily_close` 尾端的既有 pattern
——偵測判 `partial` 不會污染回補的狀態。用自己的 `context.WithTimeout`，
**不沿用回補的 ctx**：回補逾時不該讓偵測連帶失效。**預設關閉。**

⚠️ **兩個開關在 cron 路徑上是巢狀的，在手動路徑上不是**——這兩條要分開讀：

| 路徑 | 生效條件 |
|---|---|
| **自動 cron** | **兩個開關都要開**。偵測的註冊寫在 parent 的 `if evaluationUniverse != nil && evaluationUniverseCfg.Enabled` 區塊裡（`internal/scheduler/scheduler.go:305`），所以 `EVALUATION_UNIVERSE_ENABLED` 沒開時，只設 `CANDLE_GAP_DETECTION_ENABLED=true` 不會讓它自動跑 |
| **手動觸發 parent** | **繞過 parent 的 `Enabled`**。`POST /api/v1/scheduler/evaluation-universe-sync/run` → `RunEvaluationUniverseSync()` → `runEvaluationUniverseSync()`，後者**只檢查 `evaluationUniverse == nil`**（`:1009-1011`），不看 `Enabled`；尾端照樣呼叫 `runCandleGapDetection()`（`:1105`）。而偵測的有效啟用條件 `candleGapDetectionEnabled()` ＝ **自身開關 && 四項依賴**（`candle_gap_detection.go:63-65`），**不含 parent 開關** |

**所以 parent 關閉、偵測開啟、依賴齊全時，手動觸發 parent 仍會執行偵測並寫入
`job_runs`。**

⚠️ **`disabled` 狀態沒有啟動錯誤可查**：「已啟用但依賴不齊，不註冊」那條 Error log
**只在 parent 已註冊、偵測自身 enabled、但四項依賴缺一時**才出現（`internal/scheduler/scheduler.go:316-322`），
只開偵測那個開關的話照它排錯會一無所獲。

⚠️ **「不執行、不寫任何 `job_runs`、沒有痕跡」只成立於兩種情形**：完全沒有手動觸發的
自動排程情境，或**偵測自身未啟用／依賴不足**（此時 `runCandleGapDetection` 在第一行早退）。
在這兩種情形下很容易被誤讀成「沒有缺口」。

在 dev 驗它的完整前置見
[`development-workflow.md`](./development-workflow.md)「在 dev stack 上驗排程類功能」。

##### 資料流

```text
池成員（ListActive）
  → StatesBySymbols（is_listed / market，缺席＝unknown）
  → 實際日期集合（CandleRepo.CandleDatesInRange，單一查詢）
  → 預期交易日（TWSE 年度日曆，date= 參數，驗證年份）
  → 差集 = 候選缺口
  → 對照源陳舊度：lag >= market_stale_days → 整批 unavailable
  → 缺漏日期晚於 source_as_of → deferred（不告警、不算失敗）
  → 按 (market, missing_date) 分組；比例達標 → aggregate 告警，不逐檔
  → 其餘：公平排序掃描 → 逐檔核對（TWSE STOCK_DAY／TPEx tradingStock）
  → 依 (symbol, timeframe) coalesce → RecordAttempts
  → finishRunDegraded(partial) ＋ error 以 "; " 合併
```

##### 三種結論必須分得開

| 結論 | 條件 | job 狀態 |
|---|---|---|
| **正常** | 交易所那天也沒有成交（停止買賣／下市／休市） | `success` |
| **確認缺口** | 交易所那天**有成交**、我們沒有 K 棒 | `partial` ＋ `upstream_data_gap` |
| **驗不了** | 對照源失敗／格式變動／回應歸屬對不上／breaker 開啟／主檔查不到 | `partial` ＋ `verification_unavailable` |

⚠️ **把第三種記成第一種，這個機制就在最需要它的時候靜默失效**——那正是它要消滅的
問題形狀，只是換成發生在偵測器自己身上。所有讀不懂的回應一律 `verification_unavailable`，
**不猜測、壞在明處**。

⛔ **`verification_unavailable` 一定要帶得出成因**（2026-09-02 起，原記於
`issue.md` I-105，已收斂）。`job_runs.error` 只放得下類別
（`verification_unavailable: timeout` / `: N 筆驗不了`），**逐檔的成因在 log**：

```
msg=candle gap verification unavailable  symbol=2867  market=上市
year=2026  month=September  missing_dates=5
error=verification unavailable: twse stat="很抱歉，沒有符合條件的資料!" (symbol=2867)
```

⚠️ **少了這行就只剩一個沒有成因的 `verification_unavailable`**，看的人分不出是
「對照源掛了」「格式變了」還是「這檔本來就查不到」——三者的處置完全不同。
**2026-09-08 live 驗證**：09-04／09-07／09-08 各一次，欄位齊全；成因是 `2867`
（三商壽）已於 09-01 終止上市，交易所端點對它沒有資料。

⚠️ **`symbols_failed` 固定 0**：缺漏與不可用都不是「標的失敗」——那些標的的回補本身是
成功的，上游回什麼就寫什麼。失敗的是「上游該給而沒給」。詳見
[`api-reference.md`](./api-reference.md) 的 `partial` 第四種成因。

##### 預期集合來自年度日曆，不是市場層級端點

**實際日期集合只能回答「有哪些天」，回答不了「少了哪些天」**——沒有預期集合就沒有缺口。

預期集合用 TWSE 的 `holidaySchedule`（整年預先公布，**不會停滯**），
市場層級端點只用來算 `source_as_of` 與落後交易日數。

⛔ **不能拿市場層級端點的最後日期當稽核右界**：它若回應成功、格式正常、內容卻停滯數日，
視窗會跟著倒退，**所有比它新的缺口都不會被檢查，而且不會被歸類為驗證不可用**。

⛔ **年度日曆不是「休市日清單」，不能集合相減**。實測 115 年度至少四種列型，
兩個方向都會錯：

| 列型 | 實例 | 是不是交易日 |
|---|---|---|
| 放假休市 | 1/1 開國紀念日、9/25 中秋節 | ❌ |
| **正常交易日的標記** | 1/2 開始交易日、2/11 最後交易日、2/23 春節後開始交易 | ✅ **是** |
| **市場無交易，僅辦理結算交割** | 2/12（四）、2/13（五） | ❌ |
| 週末列 | 2/28（六） | ❌ |

全部扣除 → 1/2、2/11、2/23 這三個真正的交易日被排除；只扣「放假」→ 2/12、2/13 被漏掉
（它們是**平日、不是放假日，但市場無交易**）。所以規則是**逐列分類**，未知列型別一律
`verification_unavailable`——這是中文字串比對，本質脆弱，那個降級方向就是為了讓
TWSE 改字時**壞在明處**。

**兩市場共用同一份日曆**（具名假設）：台灣兩市場的開休市日實務上一致。
若日後出現單一市場臨時休市，該市場當天會整批落進 aggregate 告警而不是逐檔誤報——
那是可接受的降級。

##### 民國日期的解析是嚴格的：年、月、日三個維度都有守門

`parseROCDate`（`market/exchange_reference.go`，TWSE 年度日曆與終止上市名單共用）
**不接受任何會被靜默正規化的輸入**：

| 維度 | 守門 | 少了會怎樣 |
|---|---|---|
| 月／日 | `newStrictDate` 建完日期後**反向檢查**年月日與輸入一致 | `115/02/31` 被 `time.Date` 靜默轉成 3/3，不報錯 |
| **年** | `y <= 0` 直接回錯（民國元年 = 西元 1912） | `0/01/01` 算成 1911、`-5/01/01` 算成 1906 |

⚠️ **兩者是同一類問題**：**不存在的日期被靜默轉成一個合法日期**——看起來完全正常，
卻讓整條比對建立在一個不存在的日子上。年份那條 2026-09-08 才補
（原記於 `issue.md` I-109，已收斂）；月／日那條更早就有。

##### 陳舊與 deferred

`lag = |{ 交易日 d : source_as_of < d <= expected_last_trading_day }|`（**左開右閉**）。

* **單位是交易日不是日曆日**：週五的資料到週一才更新，日曆日差 3、實際只落後一個交易時段。
  用日曆日會讓每個週一都誤報。
* **比較是 `lag >= market_stale_days`**（不是 `>`）：寫成 `>` 會在剛好等於門檻時漏報。
  預設 2 的語意是「容忍一個交易日的發布延遲」。
* 缺漏日期**晚於** `source_as_of` → **`deferred`**：對照源還沒發布那天，「查不到」不等於
  「無成交」。不告警、不更新 `last_verified_at`、不加失敗計數，但**更新
  `last_attempted_at`**（確實嘗試過，排序要前進），且**不讓該輪 degraded**。
  它有時間上界——持續落後到 `lag >= market_stale_days` 就會升級成 `verification_unavailable`。

##### 請求量的三道防線

**最該被抓到的情境剛好也是請求量最大的情境**：上游某天整批漏給 → 全池都有候選 →
逐檔逐月查個股端點 → 偵測本身變成對交易所的壓力測試。

1. **aggregate 短路**：按 `(market, 缺漏日期)` 分組，該組 distinct symbol 數 ÷ 該市場有效池
   達到 `aggregate_ratio` → 發一次來源級告警，**不展開逐檔**。
   ⛔ 判定維度不是「缺口總筆數」——不同日期的零星缺口累加也會過門檻。
   ⛔ 有效池 < `aggregate_min_symbols` 時**強制逐檔**：單檔市場那一檔合法停止買賣，
   比例就是 100%，會被短路成來源級告警而違反「`2867` 不得告警」。
2. **`candidate_cap_per_run`**：單位是**候選標的數，不是 HTTP 請求數**。一檔的所有月份
   一次做完才扣一個額度——按月份扣會讓 cap 20 在跨月時只處理 10 檔，更嚴重的是可能
   **在同一 symbol 的月份中途停止**，拿一半的結果去做跨月 coalesce。
3. **`request_interval_ms` ＋ 來源層級 breaker**。breaker 是**行程內**的 runtime 安全閥，
   與逐 symbol 的 `consecutive_failures` 是**兩層獨立的計數**——同一來源對五個 symbol
   各失敗一次，逐 symbol 都是 1，推導不出「這個來源已連敗五次」。
   ⚠️ **只有真的送出且失敗的請求才累加 breaker**：能力限制與 `deferred` 沒有發出失敗請求，
   算進去等於用一個已知限制去癱瘓一個健康的來源。

##### 公平性

候選排序鍵是 **(沒有 state 者優先, `last_attempted_at` 由舊到新, symbol)**，
**掃描而非預先截斷**——先截斷的話，處理到一半某來源才斷路，剩下的只會被跳過而
其他來源的候選不會遞補，該輪等於只驗了幾個。

⚠️ **排序鍵是 `last_attempted_at` 不是 `last_verified_at`**：只在成功後更新的話，
持續失敗的前 `cap` 個會永遠最舊、每輪繼續佔滿配額，後面的候選永遠輪不到。

在「breaker 未開啟」且「state 寫入成功」的前提下，**任一候選最遲在第 `ceil(N/cap)` 個
排程週期被嘗試**。兩個前提失敗時都會讓該輪 `degraded`，所以**停滯是看得見的**。

⛔ **只要有任何候選因 breaker 被跳過，該輪就是 `partial`**——否則「部分驗不了但其他驗成功」
會顯示 `success`，又變回這支排程要消滅的形狀。

**持續存在的缺口每輪都會回報**，這是刻意的：把它壓成一次性通知，等於讓一個仍然存在的
問題消失。

##### 驗收實測（2026-08-28）

2026-08-28 14:37 隨 `CANDLE_GAP_DETECTION_ENABLED=true` 上線。**正向（抓得到真缺口）與
負向（合法無成交不誤報）兩半都驗過**——只驗正向會漏掉誤報，只驗負向會漏掉漏報。
兩半的證據來源不同：負向來自 live 首輪的真實停止買賣標的，正向來自 dev 人工造缺口。

**live 首輪（16:25:13 → 16:25:19，5.8 秒）**

| 欄位 | 值 |
|---|---|
| `job_runs` | `success`、`symbols_total=135`、`symbols_failed=0`、`error` 空 |
| log | `pool=135 candidates=6 gap=0 unavailable=0 deferred=0 breaker_skipped=0 source_as_of=2026-08-28` |
| `candle_verification_state` | 1 列：`2867 / 1d / verified / consecutive_failures=0` |

6 個候選**全部**來自 `2867`：它最後一根日 K 是 08-19（08-20 起停止買賣），在視窗內缺 6 天。
逐檔核對後交易所那邊也沒有成交，判 `verified`、不計入 `gap`、不告警——
這就是「合法停止買賣不得誤報」的天然負向案例。請求量方面，6 個候選收斂成 1 檔逐檔核對，
遠低於 `candidate_cap_per_run=20`。

⚠️ **視窗是「到前一交易日為止」的 N 個交易日，不含當日。** 該輪視窗是
08-14、17、18、19、20、21、24、25、26、27（`lookback_trading_days=10`），
`2867` 缺其中 6 天——`candidates` 是 6 而不是 7 就是這麼來的。判讀這個數字時要記得。

**dev 造缺口（正向，池縮成三檔）**

`2330` 目標／`1101` 對照／`2867` 負向，刪掉 `2330` 視窗中段的 08-21：

| 觀察 | 結果 |
|---|---|
| `job_runs` | **`partial`**、`error` = **`upstream_data_gap: 1 筆缺漏已確認`** |
| log | `pool=3 candidates=7 gap=1 unavailable=0 deferred=0` |
| `2330` | `last_result=gap` |
| `2867` | `last_result=verified`（負向案例在 dev 重現一次） |
| `1101` | **無 state 列**——完整標的不會進候選集合，那是設計如此，不是漏寫 |

`candidates=7` ＝ `2330` 的 1 天 ＋ `2867` 的 6 天；`gap=1` 只認人工那一筆。
⛔ **判準是 `error` 的前綴**：`upstream_data_gap` 才算驗證通過，
`verification_unavailable` 代表根本沒驗成。

**跳過機制與人工缺口的交互，是驗收設計的關鍵**：那一輪 `skipped=2`
（`2330` 與 `1101` 都有當日 K）。`runEvaluationUniverseSync` 的順序是
`dropSymbolsSyncedToday` → `BackfillHistory(days=10)` → 偵測，而回補走 upsert，
所以**目標必須落在跳過那批**，否則人工缺口會在偵測跑到之前被補回去、偵測什麼也看不到。
那不是實作壞了，是驗收步驟設計錯了。

**尚未驗到的**：live 端的**正向**告警（真實上游漏資料）至今沒有發生過，
所以 `partial` ＋ `upstream_data_gap` 在 live 的表現只有 dev 的等價證據；
`deferred`、陳舊升級與 breaker 三條路徑也都還沒在真實流量下被觸發。
**這份清單的權威版本在下一節**（「live 運作觀察」的「live 觸發狀況」表），
不要在兩個地方各自宣稱進度。
⚠️ **逐檔 `verification_unavailable` 已於 2026-09-02 首次觸發**，不再屬於未驗到的路徑——
詳見下一節。

##### live 運作觀察：四個交易日（2026-08-28 ~ 09-02）

| 交易日 | status | 檔數／失敗 | 起訖（CST） | 耗時 | 備註 |
|---|---|---|---|---|---|
| 2026-08-28（五） | `success` | 135 / 0 | 16:25:13→16:25:19 | 5.81 秒 | 候選 6 天，單一月份 |
| 2026-08-31（一） | `success` | 135 / 0 | 16:25:18→16:25:24 | 6.21 秒 | 候選 7 天，單一月份 |
| 2026-09-01（二） | `success` | 135 / 0 | 16:25:08→16:25:14 | 5.69 秒 | 候選 8 天，單一月份 |
| **2026-09-02（三）** | **`partial`** | 135 / 0 | 16:25:03→16:25:10 | 6.41 秒 | **候選 9 天、跨 8/9 兩個月**，`unavailable=1`，見下方「首次 `partial`」 |

前三輪的 `candle_verification_state` 全表都只有 **`2867` 一列**，判 `verified`、
`consecutive_failures=0`；第四輪同一列轉為 `unavailable`。
**耗時 5.7～6.4 秒的差異是執行時間波動，不是請求數變化**——缺漏日期變多不會增加請求數，
**除非跨月**（理由見下）。

**請求量可以事前算出來，不必靠 log。** 兩條規則決定它：

1. **視窗 ＝ 從「昨天」往回數 `lookback_trading_days`（預設 10）個交易日**，不含當日
   （`candle_gap_detection.go:388-393`）。
2. **候選依 `(symbol, market, year, month)` 去重**（`:557-575`）——交易所的個股端點按月回傳，
   同一檔同一個月的多天缺口只需要一次請求。

以 2026-09-01 那輪為例：視窗是 08-18～08-31 共 10 個交易日；`2867` 的日 K 止於 08-19，
所以候選是 08-20/21/24/25/26/27/28/31 共 **8 天，全部落在 8 月** → 個股核對 **1 次請求**。
`candidate_cap_per_run=20`（單位是候選標的）遠未逼近。

⚠️ **兩條規則的證據等級不同，不要混為一談**：

* **規則 1（視窗）有實測反向驗證**：08-28 那輪視窗是 08-14～08-27，依規則算出 `2867`
  缺其中 6 天，與該輪 log 的 `candidates=6` 完全吻合。
* **規則 2（月份去重）沒有被直接量到**。`candidates=6` 數的是**缺漏日期**，不是送出的
  HTTP 請求數；三輪的 log 都沒有記請求數。目前的「1 次請求」是由
  `groupCandidatesBySymbol` 的分組邏輯 ＋ `2867` 被判 `verified`（代表核對確實發生過）
  **推導**出來的，不是實測值。要真的量到，得另外加一個請求計數或在該輪的 log 保留期內取證。

⚠️ **2026-09-02 起請求數會從 1 變成 2，那是預期不是惡化。** 該日視窗變成 08-19～09-01，
**納入 09-01 這個 9 月的日子**，於是 `2867` 的缺漏日期跨月，(symbol, month) 去重後
變成兩組。

⚠️ **但它不會一路累加下去**（2026-09-01 review 修正——前一版寫「之後每跨一個月就會多一組」，
那是錯的）。**一般規則是：某一檔的請求組數 ＝ 該檔的缺漏日期在滾動視窗內的
distinct `(year, month)` 數**，視窗滾過去之後舊月份就不再計入。

以 `2867` 這次為例，確定的軌跡是 **1 → 2 → 1**：09-02 視窗同時含 8、9 月 → 2 組；
等 8 月的日期全部滾出視窗 → 回到只剩 9 月的 1 組。

⛔ **不要寫成「上限固定是 2」。** `expectedTradingDays()` 只是不斷往前找滿
`lookback_trading_days` 個交易日（`:388-400`），**程式裡沒有任何「最多橫跨兩個月份」的
限制**；若中間某個月因長假而交易日極少，理論上 10 個交易日仍可能橫跨三個月份。
除非另外有交易日曆的 invariant 保證，否則只該宣稱「不會永久累加」。

⚠️ **`docker logs` 不能當成運作觀察的證據來源，但持久化的 log 檔可以**
（2026-09-02 更正——前一版把兩者混為一談，說成「log 留不住」）。

* ⛔ **`docker logs` 會隨容器重建歸零**。2026-08-31 實測：偵測跑完 4 分鐘後三個
  `stock_trading-*` 容器於 16:29:40 被重新建立，當天已無法用
  `docker logs ... | grep 'candle gap detection done'` 取證。
* ✅ **但 app log 另外鏡射到每日輪替的檔案**（`logging/logger.go` 的 `NewTee`），
  掛在 bind mount `./logs/backend:/app/logs/backend`、保留 14 天
  （`LOG_RETENTION_DAYS`）。**容器重建後仍在**，實測可回溯到 2026-08-20。

  ```bash
  docker exec stock_trading-backend-1 sh -c \
    'grep -h "candle gap detection done" /app/logs/backend/*.log' | tail -5
  ```

  ⚠️ **檔名的日期是 UTC，檔內時間戳是 +08:00**（`logging/logger.go:127` 用
  `w.now().UTC().Format(...)`，是刻意的，有 `TestDailyFileWriterRotatesByUTCDate` 守著）。
  所以**單一檔案橫跨兩個台北日期**：實測 `backend-2026-09-02.log` 涵蓋
  local 09-02 08:07 → 09-03 07:14，台北早上 08:00 前的事件會落在**前一天**的檔名裡。
  上面用 `*.log` 全掃再看時間戳就不會踩到；**若要指定單一檔案，先把台北時間換成 UTC**。
  `job_runs.started_at` 同樣是 UTC，與 log 檔名一致、與檔內時間戳差 8 小時。

**判定仍以 `job_runs` 與 `candle_verification_state` 兩項 DB 證據為準**——
它們是結構化的、可查詢的；**log 檔則是查「為什麼」時的必要補充**
（例如 `verification_unavailable` 的成因就只在 log 裡，見上方「日 K 缺漏偵測」；原記於 `issue.md` I-105，已收斂）。

**live 觸發狀況**（截至 2026-09-02）：

| 路徑 | 現有證據 |
|---|---|
| 正向告警（`partial` ＋ `upstream_data_gap`） | **仍未觸發**——只有 dev 人工造缺口的等價證據 |
| **逐檔 `verification_unavailable`** | ✅ **2026-09-02 首次觸發**，見下方「首次 `partial`」 |
| `deferred`（缺漏日期晚於 `source_as_of`） | **無** |
| 陳舊升級（`lag >= market_stale_days` → 整批 `unavailable`） | **無** |
| breaker 開啟後跳過 | **無** |

⛔ **仍未觸發的那幾條列在這裡是為了不要被當成「已驗過」。** 前三個交易日的 `success`
只證明了**「沒有真實上游資料缺口時不誤報」**與「合法停止買賣判 `verified`」這兩件事。

⚠️ **不要寫成「沒有候選缺口」**（2026-09-01 review 修正）：每一輪**都有** `2867` 的候選缺漏
（8～9 天），只是逐檔核對後交易所那邊也沒有成交，所以判 `verified` 而不告警。
**候選缺口一直都在，被驗掉的是「它是不是真的上游漏資料」。**

##### 首次 `partial`：跨月當天的 `verification_unavailable`（2026-09-02）

| 觀察 | 值 |
|---|---|
| `job_runs` | **`partial`**、135/0、16:25:03→16:25:10（6.41 秒）、`error` ＝ `verification_unavailable: 1 筆驗不了` |
| log | `pool=135 candidates=9 gap=0 unavailable=1 deferred=0 breaker_skipped=0` |
| `candle_verification_state` | `2867` 由 `verified` 轉為 **`unavailable`**、`consecutive_failures` ＝ **0** |

**這不是上游漏資料**——`gap=0`、`breaker_skipped=0`，照「三種結論必須分得開」的判準，
它是第三種「驗不了」。

**候選數 9 與跨月的預測完全吻合**：視窗 08-19～09-01，`2867` 日 K 止於 08-19，
缺 08-20/21/24/25/26/27/28/31 ＋ 09-01，橫跨 8、9 兩個月 → **兩組請求**
（前一日是 8 天、單一月份、1 組）。上面「請求量可以事前算出來」那兩條規則再次驗證。

⚠️ **`consecutive_failures = 0` 不是異常，它是證據**：依合併規則「有任何成功 → 歸零」
（`candle_gap_detection.go:686-694`），而 `last_verified_at` 也更新了——
**所以兩個月份群組裡有一組成功、一組失敗**。

⛔ **但查不出是哪一組、更查不出為什麼**：`StockTradedDates` 的錯誤在
`candle_gap_detection.go:537` 的 `unavailable++` 那裡被丟棄，沒有任何 log。
這與本節「不猜測、**壞在明處**」的宣示相牴觸——壞了，但不在明處。
原記於 [`issue.md`](./issue.md) I-105（**已於 2026-09-09 收斂**，現況見「日 K 缺漏偵測」的成因要求）。

⚠️ **跨月是每個月月初的常態**，這個形狀會反覆出現。
**I-105 修好之後**（2026-09-02 起，該筆已收斂）成因會寫進 log，看到月初的
`verification_unavailable` 要**先看那行 log 的 `error` 欄位**再判斷是不是新問題；
⛔ 修好之前那段期間的紀錄沒有成因，現有資料不足以區分「已知無害」與「新問題」。

##### 相關

* 表結構與 repo 契約：[`database-schema.md`](./database-schema.md) `candle_verification_state`
* job 狀態與 `partial` 語意：[`api-reference.md`](./api-reference.md)
* 參數與合法範圍：`backend/config.yaml` 的 `candle_gap_detection` 區段

##### live 實測：日常節省遠小於預期（2026-08-26 首次以新版執行）

| 輪次 | 版本 | log | `job_runs` | 耗時 |
|---|---|---|---|---|
| 2026-08-25 16:21 | 舊版（全量） | — | `success`，`symbols_total=135` | **26.9 分** |
| 2026-08-26 16:00 | **新版（跳過）** | `pool:135 attempted:126 skipped:9 failed:0` | `success`，**`symbols_total=135`** | **25.2 分** |

⚠️ **日常只省約 1.7 分鐘（9 檔），不是「27 分鐘 → 只補缺口」。**
16:00 開跑時，池內**唯一可能已經有當日 K 棒的**就是與 watchlist 重疊的部分，
而**11 檔 watchlist 全部都在池內**——上限就是 11 檔。

**跳過數會浮動，不是固定 11**：2026-08-26 的 `daily_close`（15:00）雖然記
`success 11/0`，但只有 9 檔的 K 棒在 15:00:09～15:02:00 寫入；
`3630` 與 `5490` 要到 **16:16 / 16:19**（池同步自己跑的時候）才拿到——
上游那時才發布。所以跳過數取決於**上游當日的發布時間**。

**這不表示 T-062 沒有價值，而是價值來源要講準**：它真正解的是
「**中斷後補齊要重跑整輪**」（2026-08-25 那次中斷後，手動重跑會白抓已完成的 54 檔）
與「池成長後每輪全量重抓」的線性成本。**日常穩態的節省本來就有 11 檔的上限。**

`symbols_total` 兩輪都是 135，確認池大小語意維持正確（見上）。

**`symbols_total` 仍然是池大小，不是本輪實際抓取數。** 換成抓取數會讓
`/scheduler/status` 的數字每天不同（135 / 81 / 0 …），看的人無從判斷哪個才是異常。
實際跑了多少要看 log 的 `evaluation universe sync done`，它帶
`pool` / `attempted` / `skipped` / `failed` 四個欄位。

**要注意的讀法**：池內資料都已最新時，那一輪是 `attempted=0`、`failed=0`、
`symbols_total=135`、狀態 `success`——「135 檔全部成功」但一個請求都沒送。
語意上是對的（池內資料確實都是最新），判讀時要看 log 的 `skipped` 才知道發生了什麼。

### 公司行動同步是唯一「watchlist 優先、其餘輪替」的排程

`corporate_action_sync`（平日 06:30）的標的來源是 **`candles` 內所有相異 symbol**
（約 857 檔，涵蓋兩份清單以外的歷史標的），但它**不是每天全跑**：

* **watchlist 全量**——每個排程日都同步。還原係數過期會直接影響訊號與 SR 分析，
  這批是實際拿來做交易決策的。
* **其餘標的分片輪替**——依 `fnv32a(symbol) % shard_count` 決定片別，
  當日跑第 `(週序號×5 ＋ 平日序號) % shard_count` 片。預設 `shard_count: 5`，
  即週一到週五各一片，**每檔每週至少覆蓋一次**。

**watchlist 讀不到時降級成「只跑當日分片」**，不是整輪放棄：分片那一批與 watchlist 無關，
讓它們陪葬會多掉一整片，而片號由日期決定、沒有游標，掉的那片要等下一輪（預設一週）
才輪得回來。代價是 watchlist 標的那天沒同步，所以該輪一律記成 `partial`（即使分片內零失敗）
並在 `error` 欄寫明——語意見 [`api-reference.md`](./api-reference.md)。
log 的 `watchlist_degraded=true` 可以把它與「watchlist 真的是空的」分開。

**為什麼要分片**：逐檔同步要打 Yahoo（除權息）與 FinMind（減資），節奏由較慢的
FinMind 5 req/min 決定——**每檔約 12 秒**，857 檔要約 3 小時。在此之前預算是 10 分鐘，
於是每天固定只跑得完排序最前的約 50 檔，**8xxx／9xxx 那段永遠輪不到**，
而且逾時失敗完全不被回報（2026-08-24 修）。分片把「每天跑同樣的前 50 檔」
換成「181 檔／天、每檔每週輪到一次」，落在 45 分鐘預算內。

**為什麼不是調高 `finmind.rate_limit`**：全 repo 只有一個 `FinMindClient` 實例，
limiter 是共用的——調高會同時放大籌碼同步的請求速率，而 5/min 是綁帳號等級的保守值、
額度未知。

**Yahoo 那半的速率來自 `yahoo.rate_limit`（預設 20/min），與 `yahoo.enabled` 無關**：
除權息客戶端是無條件建立的，且與盤中報價客戶端**共用同一個節流器**（同一個 host，
各自節流會讓實際速率加倍）。目前 FinMind 的 5/min 主導節奏，但**把 `yahoo.rate_limit`
調到 5 以下就會換邊**，45 分鐘預算跟著失準——那段設定看起來像「盤中專用」，實際不是。

**片號用 symbol 的 hash 而不是排序位置**：清單來自
`SELECT DISTINCT symbol FROM candles ORDER BY symbol`，順序穩定但**位置會漂移**——
新股上市會讓它後面的所有標的整批位移一格，被推過當天那片的標的要再等一輪。

**週序號取自 1970-01-05（週一）起算的連續週數**，不是 ISO 週數：後者跨年會從 52 跳回 1，
那個不連續會讓某片被跳過或連跑兩次（`shard_count > 5` 時才看得出來）。
週六日（只可能來自手動觸發）沿用當週週五那片，重算是冪等的。

**沒有交易日守衛，而且是刻意的**：除權息與減資是**已公告的排程**，不依賴今天是否開盤，
國定假日照跑既無害也不會漏抓。這與 `chip/sync.go`、`ListTradingDays` 那種
「從 candles 有沒有資料反推交易日」的慣例不衝突——那些是在判斷「某天有沒有行情資料」，
本 job 不需要那個判斷。**不要順手補上守衛**：那只會讓假日當天的那一片被整片跳過。

**某天沒跑到就掉一整片，這是刻意接受的**：片號由日期推導、**不持久化游標**，
所以容器停機、部署或 crash 讓某天的排程沒跑到時，那一片不會被補，要等下一輪
（預設一週）才輪得回來。判定為可接受——事件表是 upsert、還原係數重算是冪等的，
延一週只會讓那批標的的係數晚點更新，不會產生錯誤資料，而持久化游標的成本高於收益。
要確認有沒有掉片，看 `job_runs` 有沒有該 weekday 的紀錄。

**同理，某片長期跑不完的話，尾段仍然會「永遠輪不到」**：被預算 `break` 掉的那批，
下一輪還是同一批（片號由日期決定，沒有游標會接著跑），原本的覆蓋率破洞會以 1/5 的規模
復現。這不是靜默的——`job_runs` 會持續顯示 `partial` 並帶未處理檔數，看到就調
`shard_count`。

調參與旺季補跑（`shard_count: 1` 等於每天全量）見 `backend/config.yaml` 的
`corporate_action` 註解；`job_runs` 的狀態語意見 [`api-reference.md`](./api-reference.md)。

**`evaluation_universe` 目前只做一件事：讓 135 檔的日 K 保持新鮮。**
它不做任何分析，也**不參與任何交易決策或狀態推導**。

在它上線前，每次跑 evaluation 都得先手動回補一次對齊尾端——實測 2026-08-17
全庫只有 9 檔（皆為 watchlist 成員）有當日資料，池內其餘標的停在三天前。
尾端不齊會讓 evaluation 的「最後 N 根」視窗錯開，同一份報告隔幾天重跑得到不同結果，
且分不清是策略變了還是資料窗變了。池把這件事自動化了。

### SR 分析的兩個時段共用一個執行所有權

`sr_analysis`（20:30）與 `sr_analysis_chip`（23:00）是兩支獨立的 cron，
但**執行層只有一個所有權**：任一輪在跑時，另一輪不論由 cron 或手動端點觸發都不會執行。

⚠️ **資料層的時段冪等與執行層的併發是兩件事，混在一起就會改錯。**

| | 資料層（`srAnalysisSkipReason`） | 執行層（所有權） |
|---|---|---|
| 問的問題 | 這一輪對這檔還有沒有事情要做 | 現在能不能開始跑 |
| 兩輪的規則 | **刻意不同**（20:30 看今日 K 棒分析過沒；23:00 看當日籌碼入庫沒） | **共用一個** |
| 粒度 | 逐檔 | 整輪 |

**為什麼執行層必須共用**：這台 host 只有 2GiB，逐檔的峰值等同使用者手動點一次分析。
舊版是兩個 `atomic.Bool`、註解寫「兩輪之間互不影響」，與序列執行的前提直接衝突；
cron 相隔兩個半小時撞不到，但**手動端點可以讓兩輪真的並行**。

**所有權的實作**：一個 mutex 保護一個字串（`srAnalysisRunningJob`），
「是否執行中」與「誰在跑」是同一個變數。⛔ **不要改回「`atomic.Bool` ＋ 另一個變數存持有者」**
——CAS 成功到寫入持有者之間有窗口，釋放順序不嚴謹還會清掉下一輪的持有者。

**三個入口，責任分明**（釋放只由一個層級負責）：

| 入口 | 誰用 | 取得 | 釋放 |
|---|---|---|---|
| `RunSRAnalysis(withChip)` | cron | 自己 | 自己 `defer` |
| `TryStartSRAnalysis(withChip) (running string, started bool)` | API handler | 自己，**同步** | 由它 spawn 的 goroutine `defer` |
| `runSRAnalysisOwned(ctx, withChip)` | 上面兩者 | **不取得** | **不釋放** |

**被擋時要看得見**，因為丟掉的那一輪**不會在隔天自動補回來**
（隔天 20:30 分析的是下一根日 K，不會補建前一天缺少的 chip-round 分析）：

* **cron 被擋** → 寫一筆 `failed` 的 `job_runs`，`error` 欄位帶持有者名稱。
  兩支 cron 相隔兩個半小時，撞上代表前一輪超時兩個半小時以上，那是事故，該是紅的。
* **手動被擋** → HTTP **409** ＋ `running_job`，**不寫 `job_runs`**。
  那是使用者連點兩次，不是排程事故，寫進去只會污染排程頁。

#### 判讀上線狀態的兩個陷阱

**① 不要從 `backend/config.yaml` 推論排程有沒有開。** 那裡的 `sr_analysis.enabled`
是 repo 預設值（`false`），兩份 compose 也是 `${SR_ANALYSIS_ENABLED:-false}`，
而 **live 由環境變數覆寫**。實際狀態只有查容器才算數——查法與「不要 dump 整份 env」
的理由見 [`development-workflow.md`](./development-workflow.md)。
`candle_gap_detection` 與 `evaluation_universe_sync` 同一個模式。

**② 不要從 `job_runs` 查不到早期輪次就推論「沒跑過」。** 該表 2026-08-25 之前
**只保留當天**（之後才改成 30 天），所以更早的紀錄是被刪掉的，不是沒發生。
要看一支排程實際運作多久，查**它寫入的業務表**——`sr_analysis` 看
`stock_sr_zone_analyses.created_at` 的日期分佈。

兩輪都正常時，每交易日產出 **watchlist 檔數 × 2** 筆分析
（`created_at` 是唯一能區分兩輪的欄位，`analyzed_at` 兩輪相同——它是 K 棒時間）。

⚠️ **不要把當下的檔數寫成常數**，watchlist 會變。要引用實測值就帶 as-of 日期，例如：
**截至 2026-08-31，watchlist 11 檔、每交易日 22 筆、`stock_sr_zone_analyses` 累計 155 次**
（2026-07-14 起算；排程 2026-08-20 上線，之前是零星的人工分析）。

（原記於 `todo.md` T-052 的 review 發現。）

### 研究流程目前是半自動的

`scripts/run-evaluation.sh` 的標的來自 **CLI 參數** `--symbols`，不是從
`evaluation_universe` 讀的；排程版的 `sr_evaluation` job 用的是
`watchlist.Symbols()`。所以「從池撈清單 → 傳給 evaluation」這一步是人工的。

**池是資料保鮮機制，不是研究流程的入口。**

### 哪些研究該用哪一份

這條界線由一個事實決定：**SR scoring 的模型特徵完全不使用籌碼**
（`features.py` 沒有任何 chip 相關欄位）。籌碼只在 decision engine 以解讀層進入，
產生 `chip_interpretation` 與 reasons 文字，不影響 zone 建立與模型預測。

| 研究類型 | 用哪份清單 | 理由 |
|---|---|---|
| Zone 建立與合併參數（T-003 sweep） | **池** | 這一層不碰籌碼，池的 135 檔正是要解決樣本不足 |
| 觸價統計、hold/break calibration、模型 AUC | **池** | 同上 |
| `volatility_profiles` 與 bucket 分層 | **池** | 同上 |
| **decision replay 的 RR / entry-state 分佈** | **watchlist** | 池沒有籌碼，replay 會得到全體 `chip_missing=true` 的偏斜分佈，**與 production 不可比** |

最後一列是容易踩到的：池的規格寫著支撐「evaluation、sweep 與 decision replay」，
但只有前兩者在池上是有效的。這也解釋了 T-003 的順序——先在池上跑 zone 層 sweep，
差異明確後才選少數候選回到 watchlist 跑 decision replay。

### 池要不要加籌碼

**目前不加。** 代價是 135 檔 × 2 requests = 270 requests ÷ 5 req/min
= **每日 54 分鐘**，比日 K 維護（27 分鐘）多一倍；收益只有 decision engine 的一個解讀層，
不改變 zone 品質也不改變模型輸出。要做 decision replay 的分佈研究時，
在 watchlist 上做即可。

選池的產生與維護規格見
[`evaluation-universe-selection-plan.md`](./evaluation-universe-selection-plan.md)，
表結構見 [`database-schema.md`](./database-schema.md) 的 `evaluation_universe`。

---

## Python 服務

⚠️ 2026-10-27 自 `CLAUDE.md` 搬入（`30d48ab`）；照原文，只改標題層級、拿掉分隔線。

`python/` 是**第二個 runtime**：統計、機率模型與回測留在 Python，Go 不重做。
Go 端透過 `PYTHON_SERVICE_URL` 以 HTTP 呼叫，兩者共用同一個資料庫——
`python/config.yaml` 的 `database` 區段要與 `backend/config.yaml` 保持同步。

技術：

* Python 3.11（`python/Dockerfile`，基於 `python:3.11-slim`；lightgbm 需要 `libgomp1`）
* FastAPI + uvicorn（`http_server.py`，預設 port 8001）
* pandas / numpy（K 棒與特徵計算）
* scikit-learn + LightGBM + joblib（SR Zone bounce / break 機率模型）
* SHAP（zone evidence；**可降級的展示層**，缺套件或關閉時 `/sr-zones` 照樣回應）
* backtrader（`backtest/` 的策略回測）
* SQLAlchemy（以唯讀查詢為主，engine 支援 sqlite / postgres / mysql）
* pytest（**一律用 `python/scripts/test.sh`**，在 docker 內跑，記憶體經 mem-guard 下修）

兩個進入點：

* `http_server.py`——Method B，Go 主動 POST 觸發。端點：`/analyze`、`/sr-zones`、
  `/sr-scoring/train`、`/sr-scoring/evaluate`、`/sr-scoring/model-status`、
  `/zone-identity/match`、`/backtest`、`/health`。
* `worker.py`——Method A，輪詢 `backtest_jobs` 裡 `status='pending'` 的任務。

主要模組：

* `backtest/modular/sr_scoring/`——SR Zone 評分核心，本專案最大的 Python 子系統。
  資料流由 `pipeline.py` 串起：`load_data` → `extract_features` → `calculate_scores`
  → `build_evidence` → `decide`；各階段實作分散在 `zone_builder.py`、`features.py`、
  `scoring.py`、`evidence.py`、`decision_engine.py`、`event_engine.py`、
  `lifecycle_engine.py`、`zone_matcher.py`。
* `train.py` / `evaluation.py`——模型訓練，以及 walk-forward evaluation 與 decision replay。
* `backtest/modular/`——一般交易策略回測（`entries` / `exits` / `strategy` / `backtester`）。
* `db.py`——**Python 端唯一的 candles 進入點**，預設回傳還原價（`adjusted=True`）。

設計慣例：

* **模組 import 不得有連線等副作用**——DB 連線檢查放在 FastAPI lifespan，不放 import 期。
* 模型與 SHAP background 以 lazy singleton 快取（`model.py` 的 `_MODEL_CACHE`）。
* 記憶體特性：`python-server` 穩態 RSS 約 254MB，其中 253MB 是直譯器＋套件＋模型，
  單次分析的資料只有 KB 等級（實測見 `docs/todo.md` T-054；批次路徑的上限見 T-047 與
  `docs/sr-zone-scoring.md`「規模上限」）。
  ⚠️ 量測條件（2026-10-27 補）：上面的數字是 T-054（2026-08-21）在 **dev stack** 的量測（`/sr-zones` 連續 75 次、
  postgres、`limit=400`、4 檔輪流）；同一筆記錄 live 的 `python-server` 啟動 2 分鐘就到 323MB——⛔ 不能拿 dev 的數字外推到 live。

現況規格與已知限制寫在 `docs/sr-zone-scoring.md`。

Python 負責回測，獨立運行，透過共用 DB 與 Go 溝通。

```
Go（寫入 backtest_jobs）
    ↓ DB polling（Method A）或 HTTP（Method B）
Python Worker / HTTP Server
    ↓ backtest/engine.py 的 run_backtest（兩條執行路徑的共用入口）先檢查請求（策略、日期、標的數、backtrader 單檔），
    │ 再依日期範圍取 K 棒（範圍段＋起點之前 250 根暖身段，任務的總根數有上限；backtest/data_range.py）
    ↓ 依 strategy 名稱分派：
    │   - 命中 backtest/modular/strategy.py 的 STRATEGY_PRESETS → 走純 pandas/numpy
    │     的模組化引擎（見 backtest-modular-strategy.md）
    │   - 否則走既有 backtrader 引擎（STRATEGY_MAP）；要開 tradehistory，交易明細從每次成交算
    │     （欄位定義見 database-schema.md 的 backtest_trades）。費用模型 TWCommission：config 的費率
    │     （比例值、percabs=True）由 engine 傳入，買賣收手續費、賣出（含開空單）另收交易稅，
    │     只在 _getcommission() 算（⛔ 不覆寫 getcommission()，broker 扣款走父類別的委派）
    ↓ 寫入 backtest_results + backtest_trades（兩條路徑輸出格式一致）
Go API（讀取結果回傳給前端）
```

兩條路徑同時在用（backend 呼叫 HTTP，worker 也照常輪詢），同一筆由**原子認領**決定誰執行：條件式的 `pending` → `running`，
同時寫 `execution_owner`（`worker`／`server`）；server 在回應之前就認領。結果、交易明細與 `done` 在同一個交易提交，
條件是「仍是自己的 `running`」。python 兩個服務啟動時先等 schema（migration 077 的 `execution_owner` 與 078 的 `data_coverage`），再把自己上一個程序留下的 `running` 收成
`failed`／`interrupted_on_restart`（⛔ 不自動重跑）。這個收尾依賴「每種服務只有一個程序」；狀態轉移表、這個前提與會破壞它的變更，
見 `database-schema.md` 的 `backtest_jobs`（I-134）。
⚠️ I-134 上版（2026-11-18）之後到 2026-11-19，live 只跑過一筆回測（`bt_20261119_062856_000`），由 server 認領。worker 認領並跑完一筆的路徑在 live 上還沒實際發生過，
只在 dev 驗證過（`smoke-dev-backtest-claim.sh` 的競爭與重啟情境）。依據是使用者在 live 的唯讀查詢：
* `backtest_jobs` 共 8 筆。I-134 上版前（2026-11-18 17:18）是 `done` 6、`failed` 2；2026-11-19 14:04（I-135 部署前）與 14:24（I-136 部署後）
  查到的策略與狀態分布，加總仍是同樣的 8 筆，`pending`／`running` 都是 0，所以這段期間沒有新建任務。
* 之後新建的只有 `bt_20261119_062856_000`（14:28:56 建立、14:28:57 `done`），它的 `execution_owner` 查到是 `server`（2026-11-19）。
* 部署紀錄的原文：I-134 的在 `git show 85849b9:docs/plans/i134-backtest-claim.md`，I-135 的在 `git show 419856e:docs/plans/i135-backtrader-trades.md`，I-136 的在 `git show 419856e:docs/plans/i136-tw-commission.md`。
  `execution_owner` 的查詢結果只記在這裡。

**依日期範圍取資料（I-137）**：兩條路徑都依台北日期取 `start_date`～`end_date`（含頭含尾）的 K 棒，⛔ 不再先取「最近 N 根」再切
（原本 backtrader 是 1000 根、modular 是 2000 根，範圍的前段會被靜默截掉）。

* **暖身**：起點之前另取 `backtest.warmup_bars`（250）根，只用來算指標。目前最長的回看是 60 根；Wilder 平滑經過 250 根，
  起點的權重剩約 1e-8。暖身根數固定，同一個請求的結果⛔ 不會因為 DB 補了更早的資料而改變。
* **交易起點與統計起點都是範圍內第一根**：
  * backtrader：`BaseTWStrategy` 的 `trade_start` 之前⛔ 不下單（用 bar 的**台北日期**判斷，backtrader 的 bar 時間是不帶時區的 UTC）。
    統計改由 `RangeValue` 分析器記範圍內每一根的資產，再用跟 `Returns`／`SharpeRatio`／`DrawDown` 相同的公式算
    （`backtest/range_stats.py`；原本三個分析器會算到暖身段）：年化報酬與夏普**以日為期**（取每一天最後一根的資產；分 K 一天多根時⛔ 不能把每一根當成一天），
    最大回撤逐根算。
  * modular：迴圈從範圍內第一根開始；暖身不足、還不能評估訊號時，逐根記初始權益（權益曲線一定從範圍首根起）。
* **任務上限**：標的數 `BACKTEST_MAX_SYMBOLS`（20；Go 建任務時與 python 都檢查）；每一檔的範圍段＋暖身段 `backtest.max_symbol_bars`
  （5,000，暖身取滿時範圍最多 4,750 根）；所有標的合計 `backtest.max_task_bars`（35,000；自選清單 11 檔的日 K 整段歷史約 3 萬根放得下，最壞情況約 8 分鐘，T-086 之後再評估提高）。後兩個只有 python 算，由讀取本身的 `LIMIT` 擋，
  先取完所有標的才開始跑。超過就讓任務失敗、⛔ 不截斷，每一檔的上限先擋到（`symbol_too_large`，這一檔本身就超過、要縮短範圍）跟先碰到任務的總額度（`task_too_large`，要減少檔數或縮短範圍；
  ⚠️ 查詢在總額度用完就停，⛔ 不知道那一檔本身有沒有超過每一檔的上限）分開回報。
  每一檔要有上限是因為 modular 的時間跟每一檔根數的平方成正比（5,000 根約 60～76 秒；`todo.md` T-086）。
* **日期**：`YYYY-MM-DD`、存在的日期、開始日 ≤ 結束日、介於 `0001-01-01`～`2099-12-31`（取數上界是結束日隔天，`9999-12-31` 會溢位；
  年份 `0000` Go 的 `time.Parse` 收、python 不收、PostgreSQL 也會報錯，所以 Go 明確擋掉）。Go 與 python 的判定由同一份請求驗證案例檔鎖住。
* **backtrader 策略一次只接受 1 檔**：`BreakoutV1` 只看第一檔資料，多檔時其他檔⛔ 不會交易（真正的多檔見 `issue.md` I-138）。
  前端選到它時改成單選，Go 回 400，python 也擋。
* **覆蓋範圍**：每一檔實際取到的首尾日期、根數、暖身根數與是否被略過寫進 `backtest_results.data_coverage`，前端在總表上方一檔一行顯示。
  範圍內的缺漏⛔ 不偵測（沒有獨立的交易日依據）。
* **錯誤只寫分類過的代碼**：`backtest_jobs.error` 見本檔「寫入失敗的一致性契約」的合法形式表；Go 的兩個 GET 與 python-server 的 GET
  回傳前再比對同一份允許規則。
* 三個 runtime 共用的值（backtrader 名單、標的數的預設值、最大日期、錯誤規則的案例檔）由 `scripts/check-backtest-contract.py` 比對。
* **資料不足**（backtrader）：執行前檢查實際載入的範圍段＋暖身段是否夠策略的 minperiod（`BreakoutV1.required_bars()`，目前 20 根）。
  不夠就讓任務失敗（`insufficient_data`，畫面顯示「資料不足：取得 19 根，至少需要 20 根」），⛔ 不讓 backtrader 的 runonce 模式丟 `IndexError`。
  暖身沒滿 250 根但仍夠初始化時照常跑，覆蓋範圍標暖身不足。modular ⛔ 不用這個代碼（資料不到 `min_bars` 時本來就不評估訊號）。
* **取數的細節**（`db.fetch_candles_range`）：每一檔帶 `min(每一檔的上限, 任務剩下的額度)` 當額度；先取範圍段（`LIMIT 額度 + 1`），
  範圍段是 0 根就略過這一檔（⛔ 不查暖身段、⛔ 不扣額度），否則再用剩下的額度限制暖身段。⛔ 不先 `COUNT` 再讀（兩次查詢之間補進來的資料突破不了上限）。
  超過時錯誤裡的根數是**下限**（查到額度 + 1 根就停），訊息寫「至少 n 根」。
* **前端**（`Backtest.svelte`）：
  * **選檔**：首次載入時，預設策略是 backtrader 策略就⛔ 不預選、提示要選一檔；是 modular 時照舊全選自選清單。
    從 modular 切到 backtrader 策略時，已選多檔才清空並提示（⛔ 不自動挑一檔），只選了一檔就保留。backtrader 策略下勾選改成單選（選新的一檔取代舊的），
    切回 modular 時保留目前的選擇、恢復多選。
  * **錯誤**：送出被拒絕（400）時顯示原因。選到 `failed` 的任務時顯示「回測失敗」與代碼對照的中文（`lib/backtestErrors.ts`）：
    取消（`cancelled by user`）、重啟中斷（`interrupted_on_restart`）與 I-137 的各個代碼各有自己的提示；`internal_error`、不認得的代碼，
    以及 I-137 之前留下的未分類紀錄（API 已改回 `internal_error`），才顯示通用訊息「回測失敗（內部錯誤）」。
* **程式註解裡的 I-137**：I-137 在 2026-11-20 收斂。程式、測試、腳本、設定與三份 migration 078 檔頭裡的「（I-137）」是**由來標記**，
  記的是這段為什麼這樣寫，規格以本節、`database-schema.md` 的 `backtest_results`（`data_coverage` 與新舊界線）與 `api-reference.md` 的回測端點為準。
  I-137 的內容是回測先取「最近 N 根」再切，範圍的前段會被靜默截掉。修正時一併加上暖身、覆蓋範圍、任務上限、日期驗證、
  backtrader 限單檔與錯誤分類。⛔ 不為了改這些標記去動 migration 檔。

模組化回測可選擇啟用 `use_chip_filter`，用 `chip_scores.total_score` 與
`chip_min_score` 門檻過濾進場訊號；legacy backtrader 策略收到該選項時會記 warning
並忽略，不中斷回測。

**個股分析**（`analysis` package）跟回測共用「Python 算、Go 存」的分工，但驗證
階段反過來——比對已存的價位跟 candles 大小，不需要重跑 Python 的策略邏輯：

```
Go POST Python /analyze（現況計算：支撐/壓力/進場/停損/停利）
    ↓
Go 寫入 stock_analyses + stock_analysis_levels
    ↓（之後手動觸發，可重複執行）
Go 讀 candles，純 Go 比對支撐/壓力是否突破、停損/停利是否觸及
    ↓
更新 stock_analyses.trade_verification + stock_analysis_levels.status
```

細節見 [stock-analysis.md](./stock-analysis.md)。

**SR Zone Scoring**（同樣是「Python 算、Go 存」，驗證階段跟個股分析一樣是
純 Go，見 sr-zone-scoring.md「十四」）：

```
Go POST Python /sr-zones（zone 建立 + 特徵計算 + 機率模型預測 + 分數推導）
    ↓
Go 寫入 stock_sr_zone_analyses + stock_sr_zones
    ↓（手動 POST /sr-zones/:id/verify，或 daily_close 排程每天自動驗證最近 N 天）
Go 讀 candles，純 Go 比對每個 zone 是否被突破
    ↓
更新 stock_sr_zones.status/broken_at/broken_price
```

**收盤驗證的覆蓋窗口單位是「天」，不是「筆數」**（平日 15:00 的 `sr_zone_verify`，
2026-08-25 起）：

| 設定 | 環境變數 | 預設 | 意義 |
|---|---|---|---|
| `sr_zone_verify.days` | `SR_ZONE_VERIFY_DAYS` | 30 | 往回驗幾天的分析（依 `created_at`） |
| `sr_zone_verify.max_analyses` | `SR_ZONE_VERIFY_MAX_ANALYSES` | 2000 | 單輪處理筆數的硬上限，防止窗口拉長後無限成長。**調得再大也不會超過程式內的 10000** |

**為什麼不是筆數**：舊版寫死「最近 50 筆」，那個數字是分析還沒排程化的年代訂的
（一天 1～3 筆 ≈ 20 個交易日）。分析排程化之後 watchlist 11 檔 × 每日兩輪 = 一天 22 筆，
50 筆只剩約 2.3 個交易日，watchlist 擴到 30 檔就不到一天——**後果不是資料錯誤，
而是更早的分析裡那些 `PENDING` 的 zone 永遠停在 `PENDING`，再也不會被驗到**。
換成天數之後，覆蓋窗口與 watchlist 大小、與每日輪數都脫鉤。

**用 `created_at` 而不是 `analyzed_at`**：後者是日期粒度（同一交易日 20:30 與 23:00
兩輪都寫成當日 00:00，它是「今天這根 K 棒分析過沒」的判定依據），取不出「最近 N 天
實際跑過的分析」。查詢由 `idx_stock_sr_zone_analyses_created_at` 支撐（migration 073）
——既有的 `(symbol, created_at DESC)` leading column 是 symbol，這條不帶 symbol 的
查詢走不到它。

**`max_analyses` 之上還有一道不可突破的 clamp（10000，`scheduler` 的
`maxSRZoneVerifyMaxAnalyses`）**：這支排程沒有 `context.WithTimeout`，`RunDailyClose`
尾端也是無條件呼叫它，那道 clamp 是單輪執行時間唯一的底，不能讓 env 的一個錯字決定。
取 10000 的依據見該常數註解（依實測速率換算約 5 分鐘，且涵蓋 watchlist 150 檔 × 兩輪 × 30 天）。
**清單只取 `id` 與 `symbol`（`SRZoneAnalysisRef`），不撈整份分析**——這是上限在
記憶體上站得住的前提。排程迴圈只用得到這兩欄（ID 傳給 `Verify`、symbol 進失敗 log），
其餘欄位 `Verify` 會自己重查。完整的 `SRZoneAnalysis` 有九個 `RawJSON` 欄位、
實測平均 28 kB／筆，上限 10000 筆時一次載入約 276 MB，在 2GiB host 上會直接 OOM
（2026-08-25 實測：256MB 與 512MB 的 container 都被 kill）。改成 Ref 之後同樣情境
在 **256MB 下跑完**，所以那條查詢不要改回撈整份分析。

**取分析的順序是 `created_at DESC, id DESC`**：`created_at` 只有秒級精度，同一輪的多檔
常落在同一秒；少了 `id` 決勝，撞到上限時邊界那幾筆會在不同引擎之間漂移，某筆分析可能
一直輪不到驗證。**注意單元測試證明不了這件事**——只跑 sqlite，而 sqlite 在同秒時碰巧
就是回 id 遞減（2026-08-25 變異測試實測），這條 `ORDER BY` 的依據是跨引擎確定性的論證，
不是測試保護。

**成本不是限制（2026-08-25 dev postgres 實測）**：672 筆分析、10256 個 zone，
整輪 **20.0 秒**，平均每筆 29.8ms。驗證是本地 DB 往返為主——單筆成本 = 5 次查詢
＋ 每個 zone 一次 `UpdateZoneStatus`，所以成本跟著 **zone 數**走而不只是分析數。
（立案時「45 筆／1 秒」的線性推估給出 660 筆約 15 秒，實測偏高約 33%。）
重跑方式見 `internal/scheduler/sr_zone_verify_devbench_test.go` 的註解。
**watchlist 擴大時要看的是 `job_runs` 裡 `sr_zone_verify` 的 `symbols_total` 有沒有
貼著 `max_analyses`**——貼上去就代表窗口被上限截斷，實際回溯天數已經少於設定值。

訓練是獨立的非同步流程，不在上面這條同步路徑裡：

```
Go POST Python /sr-scoring/train（Go 端路由是 POST /sr-zones/train，立即回 202）
    ↓ 背景 goroutine，Python 端同步執行（可能耗時數十秒到數分鐘）
Python 訓練 hold_model + break_model，寫入 models/*.joblib
```

細節見 [sr-zone-scoring.md](./sr-zone-scoring.md)。

**籌碼分析**由 Go 端同步、計分與查詢，Python 只在模組化回測與 SR Zone v3 模型中讀取
已落地的 `chip_scores`：

```
manual/backfill API 或 daily_close
    ↓
chip.Syncer 從 FinMind 取得三大法人、融資融券、券商分點資料
    ↓
寫入 institutional_trades / margin_trades / broker_trades
    ↓
計算 chip_scores
    ↓
Signal Engine、Backtest、SR Zone Scoring 與前端 Chips 頁面讀取使用
```

`POST /api/v1/chips/sync` 建立 `chip_sync_jobs` 非同步任務；日結同步則使用
`job_runs.job_name=chip_daily_sync`，兩者的進度表不同。

**Position Analysis** 是交易決策快照層，以 immutable ledger 與 AVG projection 重用
SR Zone Scoring：

```
使用者選定 portfolio 後新增 BUY / SELL / ADJUSTMENT transaction
    ↓ 同一 transaction 更新 positions AVG projection
POST /trade-analysis/analyze
    ↓
Go 查同 symbol/timeframe 的 24 小時內 SR 快照；可 force_refresh
    ↓
依 portfolio 內的 FLAT/LONG、固定風險設定、SR Decision 與 zones 計算目標股數
    ↓
寫入 position_analyses 不可變快照
```

Position owner scope 導入後，Position Analysis 以 `portfolio_id + symbol` 作為持倉 scope；
所有 position / trade-analysis API 都必須明確提供 `portfolio_id`，避免不同使用者或群組共用
隱含預設帳本。成本採移動加權平均。
交易事件不可修改或刪除；資料更正必須新增 `ADJUSTMENT`
並記錄原因。`ADJUSTMENT` 是無交易價格、無現金流的 projection 校正，只覆寫校正後
股數與 AVG，不改變由 SELL 累積的 `realized_pnl`；實際成交必須記為 BUY/SELL。
分析輸出包含目前／目標／調整股數、風險金額、RR、觸發與失效條件。`HOLD`
若帶有 `position_action_condition`，必須解讀為條件式持有，並顯示防守線
（`invalidation_price`）、回穩線（`recovery_price`）與 reason codes。若 SR 決策為
Buy/BuySmall、存在有效停損支撐但已無上方壓力，停利目標以可設定的固定 R 倍數推導，
預設為 2R，避免突破後因缺少壓力 zone 而無法建立或增加部位。
每次分析都新增一筆快照，不覆蓋舊結果。

Portfolio 權限由 `PortfolioRepo.CanAccess` 集中判斷：

- `TENANT` portfolio：保留為未來 tenant-level 帳本能力；目前不再建立 shared default portfolio。
- `USER` portfolio：只有 owner user 可讀寫。
- `GROUP` portfolio：group member 可讀；`OWNER` / `ADMIN` 可寫，`MEMBER` / `VIEWER` 不可寫。

Group 角色管理（`GroupRepo.AddMember`）有對應保護：actor 不得改自己的 role；只有 `OWNER` 能授予或
異動 `OWNER`（`ADMIN` 不得碰 `OWNER`）；不得降級最後一名 `OWNER`；被加入者必須**已是** group tenant 的
成員，否則拒絕（不自動補 tenant membership，避免 group admin 把任意 user 拉進 tenant 取得 TENANT
portfolio 寫入權）。`tenant_members.role` 目前不參與授權（`CanAccess` 只看 tenant membership 是否存在），
故所有 tenant membership 一律預設 `MEMBER`；實際讀寫權限由 portfolio owner scope 與 group role 決定。

**Trade Analysis** 是前端與 API 的統一入口。呼叫端提供股票代號與必要的
`portfolio_id`；後端讀取該 portfolio 的 `positions` projection 後自動判斷決策情境：

- `shares > 0`：以 `LONG` 持股情境分析，成本基準使用 AVG。
- 找不到 projection 或 `shares = 0`：以 `FLAT` 空手情境分析，不視為錯誤。

SR Zone 是市場結構層，負責 Data → Features → Score → Evidence；Position
Analysis 是決策快照層，負責把 FLAT/LONG 情境、AVG 成本、風險設定與 SR 結果
收斂成 Action、目標股數、停損、停利、RR、reason/evidence。`/trade-analysis/*`
facade 回傳同一份 `position_analyses` 快照格式，讓新入口不需要先分辨「支撐
壓力分析」或「持股分析」。

Position Analysis 的細節拆解放在 `evidence` JSON：`risk_sizing` 顯示
Risk Budget → Per Share Risk → Max Shares → Excess Shares；`stops` 拆成
Defense Price 與 Structural Stop；`rr` 拆成 Market RR 與 Position RR；`pnl_impact`
顯示執行減碼/出場後的 realized delta 與 unrealized before/after。
`decision_context.mode` 明確標示本次是 `FLAT_ENTRY` 或 `LONG_POSITION`；
`entry_decision` 是空手者的新進場決策，`position_decision` 是已持有者的續抱、
減碼、出場或加碼決策。LONG 情境不得用 `entry_decision` 推論持有建議；FLAT
情境不得用 `position_decision` 推論新進場建議。實際持倉 `position_rr` 只在
Position Engine 使用 AVG 成本與防守線計算，來源標示為 `POSITION_AVG_COST`。

SR 快照由 `SRAnalysisProvider` 統一處理重用與重算。Trade Analysis 與 Position
Analysis 預設會優先重用同 symbol/timeframe 且仍在設定時效內的 SR 快照；呼叫端
指定 force refresh 時才會重新產生。SR Zone 專頁的 `/sr-zones` endpoint 保留「建立
新快照」語意，但可用 `reuse_existing=true` 明確選擇同一套 provider 重用策略。

**只在同一根日 K 時重用**（T-089 D1）：重用之前先查這一檔、這個 timeframe 最新的一根 K 棒，快照的 `analyzed_at`（Python
設成最後一根 K 棒的時間）要**等於**它，加上既有的 timeframe 與年齡條件。新日 K 入庫後一定重算，⛔ 不再依賴
`POSITION_ANALYSIS_SR_REUSE_MAX_AGE_HOURS` 的設定值（設得比 24 小時長時，舊行為會產生「分析紀錄時間新、行情日期舊」的計畫）。
查不到最新 K 棒（查無資料或查詢失敗）→ ⛔ 不重用、照常呼叫 Python，⛔ 不因為這次查詢讓分析失敗。只會讓重用變少。
**已知限制**：同一根日 K 的數值事後被改寫（例如同日重抓）時，仍可能重用改寫前的快照；要用「強制刷新 SR」。

#### 交易計畫的資料狀態（T-089）

* **入口**：首頁觀察清單每一列有「計畫」按鈕，設定 `selectedSymbol` 並切到交易分析頁；交易分析頁開頁時讀 `selectedSymbol`，
  自動載入持倉、流水與分析歷史（只讀、⛔ 不自動分析）。沒有投組時引導建立，建立後回到原本那一檔。點列本身照舊只切換 K 線圖。
  註冊時後端就會為使用者建立「Personal Portfolio」，所以正常流程碰不到「沒有投組」；那段引導是備援路徑（2026-11-26 dev 驗收確認，畫面路徑由前端元件測試涵蓋）。
* **摘要卡**（頁面最上方）：判斷、主要理由、下一個觀察條件、行情日期、分析紀錄時間，加上一個主狀態與可以並存的提示；
  既有的細節區塊照原樣在下方。用哪一筆：歷史裡 `source_confirmed_1d` 為 true 的最新一筆，沒有時才用最新的一筆。
* **主狀態**（`frontend/src/lib/utils/tradePlanStatus.ts`，由上往下取第一個符合的）：資料不足 → 行情狀態無法確認 → 尚無計畫 →
  來源無法確認 → 日 K 已變動 → 更新失敗 → 持倉已變動 → 有較新的日 K → 行情過期 → 回看 → **最新** → 兜底的無法確認。
  「最新」要同時符合：行情日期等於庫內最新日 K、等於當下應有的行情日（或等待今日日 K 時等於 `settled_date`）、
  持倉版本沒有變、來源確認是日 K（資料欄位見 `api-reference.md`）。「最新」只能由這個條件產生，⛔ 不能因為沒有命中其他狀態就變成最新。
  判斷結果（例如「等待」）與資料狀態分開顯示；更新失敗時畫面上的計畫標成歷史、仍可回看。
* **請求鏈固定選擇**：載入（持倉 → 流水 → 歷史）、分析、買賣與更正在開始時固定投組與代號並帶序號；回應套用前比對選擇與序號，
  ⛔ 不符合就丟掉。忙碌、錯誤（載入錯誤與動作錯誤分開）、最近一次分析的結果都依「投組＋代號」記錄；切換時清空畫面與兩張表單。
  較晚返回的舊回應⛔ 不會改到目前選擇的畫面；結果記在發出請求的那一檔，回到那一檔才看得到。投組切換立即確定新的選擇、⛔ 不等持倉清單。
  買賣或更正寫入成功之後、重新載入成功之前，摘要一律是「持倉已變動」（⛔ 不能拿寫入前的持倉版本判定成最新）。

#### SR 快照刪除與歷史參照政策

`position_analyses.sr_zone_analysis_id` 是 best-effort historical reference，不是
不可刪除的強一致外鍵。Trade Analysis 歷史本身以 `position_analyses` 保存當次的
決策、價格、部位、設定、reason/evidence、trigger/invalidation 等不可變快照；若其
引用的 SR Zone 快照後來被刪除，歷史分析仍可讀取這些已保存欄位，但無法再回查當時
完整的 SR zones 清單。

因此 SR Zone 刪除行為維持目前策略：刪除 `stock_sr_zone_analyses` 與其
`stock_sr_zones`，不因既有 `position_analyses` 引用而阻擋，也不補寫大型 SR snapshot
到 `position_analyses`。需要長期可審計完整 SR zones 的情境，應保留對應 SR 快照或
另行設計專門的歸檔欄位。

#### 已知限制：SR 快照與 Position Analysis 非單一 transaction（刻意不處理）

「建立新 SR 快照」與「建立 position analysis」是**兩次獨立的 DB 寫入**（分屬
`store.SRZoneRepo` 與 `store.PositionRepo`），不是包在同一個跨 repo transaction 裡。
Position transaction 與 projection 本身則必須在同一個 DB transaction 中完成；
`version` 與 row lock 防止併發覆寫。

殘留限制：若在「SR 建立 commit」與「position analysis 建立 commit」之間程序硬崩潰／連線中斷，
會留下一筆沒有任何 `position_analyses` 引用的 SR 快照。**刻意不升級為跨 repo
transaction**，理由：

1. **發生率極低**：僅限兩次 commit 之間毫秒級窗口的硬故障。
2. **無資料損毀、方向安全**：殘留的是一筆合法的 `stock_sr_zone_analyses`，沒有指向缺
   資料的外鍵；失敗的 position analysis 不會產生半套快照。
3. **幾乎無害且會自癒**：SR 快照本就由 SR Zone 頁、排程器、Position 三方共同產生、多數本
   來就無 position analysis 引用，一筆「孤兒」SR 與一筆正常 SR 分析無法區分、價值相同；加上 Position
   分析已有「同 symbol/timeframe 新鮮快照優先重用」機制，該筆若仍新鮮下次會被直接重用。
4. **成本／風險不成比例**：跨 repo transaction 需替兩個 repo 導入共用 executor 抽象並
   改寫 `srZoneRepo.Create`（SR Zone 頁與排程器共用的寫入路徑），回歸風險外溢到持股
   功能之外，不值得為上述殘留窗口投入。

### Nullable 欄位的 JSON 序列化

Go 的 `database/sql.NullFloat64` / `NullString` / `NullTime` 直接拿去
`json.Marshal` 會變成 `{"Float64":123.45,"Valid":true}` 這種內部結構，不是
單純的數字或 `null`，前端拿到後對它做數值運算（例如 `.toFixed()`）會直接
拋型別錯誤——`stock_analyses` 的多個可空欄位（`stop_loss_atr` 等）就中過這個
問題。**任何 API 會回傳的 struct，可空欄位一律用 `internal/store/null.go`
裡的 `store.NullFloat64` / `store.NullString` / `store.NullTime`**（內嵌
`sql.Null*` 保留 `Scan`/`Value` 給 sqlx，另外補上 `MarshalJSON`），不要直接用
標準庫的 `sql.Null*`。

---

## 技術選型

| 元件 | 選擇 | 理由 |
|------|------|------|
| Backend | Go | goroutine 適合即時行情流與多股票並行監控（1000~2000 檔）；WebSocket／streaming 處理強；工程效率高、維護成本低 |
| HTTP Router | Gin | 高效能、中介軟體齊全 |
| Database | PostgreSQL（dev 與 live 實際使用，system of record）；SQLite（單元測試）；MySQL（保留完整 migration，但從未在任何環境部署過，見 `issue.md` I-054） | 三份 migration 同步維護，goose 自動 migration |
| Cache | Redis（選填） | 低延遲熱資料（即時行情快取、最新指標值、Breakout／Signal queue）；addr 留空則停用。若誤連到 read-only replica，Redis 寫入會短暫降級為 no-op，DB 主流程仍正常 |
| WebSocket | gorilla/websocket | 穩定、廣泛使用 |
| Frontend | Vite + Svelte | 輕量、無 VDOM；build 後 embed 進 Go binary |
| K 線圖 | lightweight-charts | < 50KB、原生 Candlestick |
| Backtest | Python + backtrader，另有純 pandas/numpy 模組化引擎 | 策略研究與驗證；模組化引擎可獨立替換 S/R、進場、停損元件（Strategy Pattern） |
| Auth | JWT（HS256）+ bcrypt | 無狀態 token，密碼安全雜湊 |

---

### 寫入失敗的一致性契約：indicator 與 signal 走不同語意

**問題形狀**：兩個引擎原本都是「寫 DB 失敗只記 warn，然後照樣往下走」——indicator 失敗後
照樣寫 Redis 並把 snapshot 交給 signal engine，signal 失敗後照樣推 queue 與 WebSocket。
於是**同一份資料依讀取路徑而不同**：`GET /indicators/:symbol` 只讀 DB 會回舊值且 200 OK，
Redis 與 WebSocket 拿到的是新值；`signals` 表少一列，但推播照發。

**2026-09-01 的 `2454` 是這個行為的一次實證**：`rsi14` 算出 100 塞不進當時的
`DECIMAL(6,4)`，於是 11:24 之後 API 一直回舊指標，中間 66 根 1m K 棒完全沒有對應的指標列，
而同期 **66 輪 `intraday` 全部回報 `success 11/11 0 failed`**。
（型別問題本身已由 migration 075 解決，見 [`database-schema.md`](./database-schema.md)；
**那只消掉了那一種溢位，行為本身是另一件事**。）

#### 兩條路徑刻意採不同語意

| 路徑 | 語意 | 理由 |
|---|---|---|
| **indicator** | **fail-fast**——`Upsert` 是成功的必要條件。失敗時回 typed error、**不寫 Redis**、不讓 signal evaluation 拿到未落盤的 snapshot | 它有 API 直接讀 DB，不一致立刻對外可見 |
| **signal** | **degraded-success**——`signals.Insert` 失敗時**仍然送出**，但結果必須明示哪些階段成功 | 單表寫入失敗不該吞掉一個已經算出來的即時訊號 |

⚠️ **degraded-success 涵蓋的是「局部失敗」，不是 DB outage。**
`signal.Evaluate` 的第一行就是 `indicator.Compute`，所以 **indicator 一旦 fail-fast，
全域 DB 不可用時會在那裡就 return，根本走不到推播**。真正走得到 degraded 那條路的是
「indicator 落盤正常、但 `signals` 單表／單欄位寫入失敗」——`signals.vol_ratio` 的型別溢位
就是那個形狀。

⛔ **不要把「DB 掛掉時仍保住推播」寫成這個設計的目的**，那是錯的。

#### live 運作觀察：四個交易日（2026-09-03～09-08）

I-102 的兩段於 2026-09-02 16:35 部署，2026-09-08 完成執行期觀察
（原記於 `todo.md` T-070，**已收斂**——該筆的完整判讀過程已併入本節）。

**觀察窗**：以三個 job name 篩選後 228 筆，id 落在 2223～2476 之間
（⚠️ 該區間共 254 個 id，中間夾著其他 job 的紀錄，**區間長度不等於筆數**）；
2026-09-03 08:50 ～ 2026-09-08 15:00（CST）。log 取自唯一的 live backend 容器
`stock_trading-backend-1`。

| job | 輪次 | success | partial | failed |
|---|---|---|---|---|
| `pre_market` | 4 | 4 | 0 | 0 |
| `intraday` | 220 | 218 | 0 | **2** |
| `daily_close` | 4 | 4 | 0 | 0 |

⚠️ **三個層次的名字不一樣，查證時不要混用**：

| 層次 | 實際的字串 | 觀察窗內 |
|---|---|---|
| `job_runs.error` | `evaluate_failed:` / `fetch_failed:`（`jobFailureTally.summary()` 產生） | 沒有 `evaluate_failed:`；只有 2 筆 `fetch_failed:11` |
| 失敗 log | 訊息 **`signal evaluate failed`** | 0 筆 |
| 降級 log | 訊息 **`signal evaluate degraded`**，降級標記在它的 `stages` 欄位 | 0 筆 |
| 成功 log | `signal generated` 的**欄位** `db_persisted` / `degraded`（⛔ **不是 `signals` 的資料表欄位**） | 全部 `true` / `false` |

**落盤核對**：主要證據是每一筆 `signal generated` 都帶 `db_persisted=true`
（引擎對每次落盤結果的逐筆自述）；每日 log 筆數與 `signals` 表（依 `created_at`）
四天相等（134／172／160／124）是**交叉佐證**。
⛔ 後者不是逐筆鍵比對，**排除不了「一進一出」的錯配**——log 行沒有 `signals.id`。

**結論：觀察窗內沒有出現這兩段涉及的任何失敗或降級**（四個層次都是零），
**也未發現「產生了卻沒落盤」**——⚠️ 是「未發現」，不是「完全排除」。

⚠️ **兩筆 `intraday` failed 不屬於這個契約**：`fetch_failed:11` 是 Yahoo 批次
**行情抓取**整批失敗，發生在四個 `Evaluate` 呼叫點**之前**，原本就看得見。

**`job_runs.error` 沒有原始錯誤外洩**（I-102 的另一半契約，見上方 `joberr` 那節）。
⚠️ **這項查的範圍比上表寬**：同一時間窗內**所有** job 的非 success 紀錄，不只那三個。
出現過的 error 如下，**都符合允許的安全格式**——但⛔ **形態各不相同，
不要一律說成「stage 前綴 ＋ 封閉值域 reason code」**（只有最後一列是那個形狀）：

| error | 出處 | 形態 |
|---|---|---|
| `fetch_failed:11` | `intraday`（Yahoo 批次整批失敗） | stage token ＋ **計數**（不是 reason code）；原始 URL 只進 log |
| `verification_unavailable: timeout` | `candle_gap_detection` | stage token ＋ reason code |
| `verification_unavailable: 1 筆驗不了` | `candle_gap_detection` | stage token ＋ **固定安全文字＋計數** |
| `sr_analysis:2330:internal_error` | `sr_analysis` | **stage ＋ symbol ＋ 封閉值域 reason code**（`joberr.SummaryFor`） |

⚠️ **安全的判準是「不含原始錯誤文字、主機、DSN、SQL 片段」**，不是「一定長成
reason code」——計數與本專案自己組的固定文字同樣安全（`joberr.SafeMessenger` 的用途）。

ℹ️ 同期唯一的例外方向是 `corporate_action_sync` 的一筆 `partial`——它的 `error` 是
**空字串**（逐檔失敗不寫原因），那是可觀測性缺口而不是外洩，已另立 `issue.md` I-112（**已於 2026-09-09 修復並收斂**，現況見下方「逐檔失敗要帶得出哪一檔、哪個階段、什麼類別」）。

⛔ **這次觀察證明不了 reservation 有沒有過度抑制**：`duplicate signal suppressed by
reservation` 是 Debug 級而 live 從 Info 起收，那行不會被寫出來。上面那些證據處理的是
「產生了之後有沒有落盤」（**未發現**異常），完全碰不到「該產生的有沒有產生」。

#### indicator 的三種失敗要分得開

`indicator.Compute` 的失敗分成三類，**都可用 `errors.Is` 判斷**：

| 情況 | 回傳 |
|---|---|
| `candles` 讀取失敗 | 包住原 cause 的 infrastructure error |
| 查詢成功但根數不足 | `indicator.ErrInsufficientCandles`（**sentinel，不包 cause**） |
| `Upsert` 失敗 | `indicator.ErrPersistence`（包住 cause，snapshot 為 nil） |

兩條手動 API 依此映射成 `422` / `503` / `500`，見
[`api-reference.md`](./api-reference.md) 的 `POST /indicators/:symbol/compute`。

#### 判重有兩層，第二層在 Redis 失效時只剩 per-instance

DB 判重（讀 `signals` 最近 N 筆比對 identity ＋ 15 分鐘 cooldown）在查詢失敗時 **fail-open**，
於是 `signals` 寫不進去時「判重」與「寫入」同時失效，每一輪排程都會重推同一個訊號。
第二層是 **emission reservation**：

* key 是 `signal:emitted:{identity}`，**identity 與 DB 判重共用同一個定義**
  （symbol ＋ type ＋ direction ＋ 依型別選取的價位，價位量化到 1e-6 後格式化成字串）。
  ⛔ **不要讓兩層各自定義**——容差比較與離散字串各走各的，會出現「DB 說同一個、
  Redis 說不同」的破口。
* Redis 端用 `SET NX PX`（跨 instance 仲裁），釋放走 **Lua 的原子 compare-and-delete**
  ——裸 `DEL` 或「GET 比對後 DEL」都會刪掉別人後來取得的 reservation。
* **先 local 後 Redis**：process 內的 map 先原子取得保留，Redis 只負責跨 instance 仲裁，
  mutex 因此不必跨越網路呼叫。Redis 回「已存在」時回滾自己的 local token。

⚠️ **Redis 停用或故障時失效的是「跨 instance 保證」，不是整層**——local 判重仍然有效，
只是縮成 per-instance 且重啟即失憶。**這是刻意接受的降級**，不是待修的缺陷。

##### reservation 的結果／保留／釋放

* **TTL ＝ `signalCooldown`（現值 15 分鐘）**，與 DB 判重用的 cooldown 同一個值——
  兩層對「多久算重複」必須同調。
  ⚠️ **兩邊的過期方式不同**：**Redis 靠 `PX` 自動過期**，不需要任何清理程序；
  **process 內的 map 沒有自動過期**，靠每次 reserve 順手做的整掃
  （**每分鐘至多一次、只清已過期項目**）。
  ⛔ **local 不做容量上限淘汰**——Redis 停用或退避時它是唯一判重層，
  淘汰一個尚未過期的 reservation 會讓同一 identity 在 cooldown 內再次放行。
* **token 是每一次 reservation 的 ownership 憑證**（UUID）。
  ⛔ **釋放一律 compare-and-delete**：只在值仍等於自己的 token 時才刪，
  否則舊請求的釋放會刪掉別人後來取得的 reservation。

**Redis 回應的處置**（`disabled` 與 `backoff` 在舊的 client 介面裡長得一樣，
**必須分開**才落實得了「設定停用不算故障」）：

| Redis 結果 | 動作 | 算 degraded？ |
|---|---|---|
| `reserved` | 兩邊都保留 → 放行 | 否 |
| `already_exists` | 回滾自己的 local token → **抑制** | 否 |
| `disabled`（設定停用） | 保留 local → 放行 | **否**——設定狀態不是故障 |
| `backoff`（READONLY 退避） | 保留 local → 放行 | **是**（`dedup_degraded`） |
| `error` | 保留 local → 放行 | **是**（`dedup_degraded`） |

**釋放的時機**：**只有 `queue_enqueued` 與 `broadcast_attempted` 都不成立時才釋放**，
讓下一輪能重試；任一成立就保留。

⛔ **但釋放只在「`signals.Insert` 也失敗」時真的有效**——`Insert` 成功的話，下一輪會先被
DB 判重擋下（讀得到剛寫進去那列、又在 cooldown 內），**不會重送**。
那個情形是**明示接受**的取捨，見上方「不會自動重送」那條。

⛔ **`signals` 已落盤、但 queue 與 broadcast 都沒送出時，不會自動重送**：下一輪會先被
DB 判重擋下。要保證投遞得另立 outbox／retry worker，那是獨立的一階——
現況 `signal:queue` 連 consumer 都沒有。

##### 盤中 1 分 K 的 SUPPORT_BOUNCE（B 規則，I-140）

規則本身見 [`signal-spec.md`](./signal-spec.md)「訊號去重」。這裡記它跟上面兩層的接法。

**三種送出證據**分開看，意思不同：

| 證據 | 代表什麼 |
|---|---|
| DB 已寫入（`db_persisted`） | `signals` 有這一列，含 `timeframe` 與 `created_at`＝送出時間 |
| 佇列已入列（`queue_enqueued`） | Redis `signal:queue` 收下這則訊息 |
| WebSocket 已嘗試廣播（`broadcast_attempted`） | **只代表服務端呼叫過廣播函式**；廣播函式沒有回傳值，⛔ 不能證明任何客戶端收到 |

**冷卻錨點是「DB 已寫入」的那一列**（重啟後也找得到）；保留鎖是第二層。各種失敗之後 15 分鐘靠什麼擋：

| 情境 | 結果 | 之後 15 分鐘靠什麼擋 |
|---|---|---|
| 全部成功 | 送出 | DB 錨點＋保留鎖 |
| DB 寫失敗、通道送出 | 送出（`signal_persist_failed`） | 只有保留鎖；backend 重啟且 Redis 停用時可能重送一次（明示接受，跟 A 一樣） |
| DB 有寫、佇列失敗、廣播嘗試 | 送出（`queue_failed`） | DB 錨點＋保留鎖 |
| DB 有寫、佇列與廣播都沒有（只有測試或工具） | 釋放保留鎖 | DB 錨點（沿用「⛔ 不會自動重送」） |
| 全部失敗 | 未送出、釋放保留鎖 | ⛔ 沒有錨點，下一輪可再發 |

**同一個 `now`、同一個到期時刻**：B 的候選在 DB 判重之前取樣一次 `now`，DB、本機、Redis 都用它；到期時刻是送出時間（截到整秒）＋15 分鐘。
DB 查詢途中跨過到期秒，也仍用查詢前的 `now` 判斷，三條路徑⛔ 不會分歧。

**Redis 的保留方式跟 A 不同**（`ReserveEmissionUntil`，Lua 單一原子步驟）：
鍵是 `signal:emitted:{symbol}|SUPPORT_BOUNCE|WATCH|tf=1m`（⛔ 不帶價位，跟 A 的鍵格式不同、⛔ 不會碰撞），值是 `token|到期時刻（毫秒）`。

| 鍵的狀態 | 結果 |
|---|---|
| 不存在 | 寫入，已取得 |
| 存在、token 相同（已寫入但回應遺失、客戶端重試） | ⛔ 不改值，已取得（沿用原到期時刻） |
| 存在、token 不同、`now` < 值裡的到期時刻 | `already_exists`（抑制） |
| 存在、token 不同、`now` ≥ 值裡的到期時刻 | 覆寫，已取得 |

**判斷一律用值裡的到期時刻與 backend 傳入的 `now`，⛔ 不靠 Redis 自己的到期與時鐘**——連線延遲與重試都⛔ 不影響結果。
鍵的實際存活期是到期＋5 分鐘寬限（只為了讓鍵⛔ 不會搶在判斷之前消失）。釋放的 compare-and-delete 比的是整個值。
本機保留的到期時刻也是同一個 `expiresAt`（⛔ 不是「保留當下＋15 分鐘」）。
**本機的整掃也留同樣的 5 分鐘寬限**：B 的鎖過了 `expiresAt`＋5 分鐘才會被整掃刪掉（判斷仍看 `expiresAt`）。
整掃是由某一次 reserve 用它自己的 `now` 觸發的；若在到期前取樣的候選還在等 DB 查詢，另一檔在到期後觸發整掃，
到期就刪會讓那個候選回來時找不到鎖而被放行。A 的鎖在保留當下取 `now`，沒有這個落差，仍是到期就可刪。
**DB 錨點依 `created_at` 選**（同一秒再依 `id`），⛔ 不只依 `id`：寫入順序可能跟送出時間相反。
`Insert` 把 `created_at` 一律轉成 UTC 再截秒——SQLite 把時間存成帶時區的文字、`ORDER BY` 比的是字串，時區混用就會排錯。

| 狀態 | B 的判重靠什麼 |
|---|---|
| 正常 | DB 錨點＋Redis＋本機 |
| Redis 停用 | DB 錨點＋本機（⛔ 不算降級） |
| Redis 重啟（鍵消失） | DB 錨點＋本機 |
| backend 重啟（本機消失） | DB 錨點＋Redis |
| backend 重啟＋Redis 停用 | 只有 DB 錨點 |

⚠️ A 的 `SET NX PX` 遇到「已寫入但回應遺失、客戶端重試」時會看到自己的鍵而回 `already_exists`（抑制這一筆、鍵卻留著擋 15 分鐘）；
I-140 首版只在 B 處理，A 的同一個風險是已知限制（`issue.md` I-140）。

#### 觀測走既有的 `job_runs`，沒有新增表或端點

`job_runs` 已經備妥需要的一切：`finishRunDegraded` 會把 degraded 收成 `partial`、
`GET /scheduler/status` 是現成的查詢介面、保留 30 天讓連續失敗查得到。
**不新增表也就沒有 migration**，回滾是純 image 回退。

| 現象 | `symbols_failed` | `error` 前綴 |
|---|---:|---|
| 行情抓取／回補失敗（盤中：這一檔所在的請求失敗） | 計入 | `fetch_failed:N (代號:原因, …)` |
| 盤中：回應拿到了、這一檔寫入失敗（T-088＋I-103） | 計入 | `store_failed:N (代號:原因, …)` |
| `Evaluate` 硬失敗（含指標寫入失敗、資料不足、DB 讀取失敗） | 計入 | `evaluate_failed:N` |
| 降級（訊號送出但某階段沒做到） | **不計入** | `degraded:N` |
| 盤中：逐輪存證（`intraday_rounds`／`intraday_symbol_runs`）寫失敗（T-088） | **不計入**，但該輪至少 `partial` | `evidence_failed:N` |

⚠️ **`symbols_failed` 是 `fetchFailed ∪ storeFailed ∪ evaluateFailed` 的聯集，不是相加**——同一檔可能兩者
皆有，相加會重複計數，甚至讓 `failed >= total` 成立而把整輪誤判成 `failed`。

⚠️ **盤中的 Yahoo 批次路徑是逐檔粒度**（2026-11，T-088＋I-103）：以前整批失敗只知道筆數、逐檔寫入失敗完全看不到，
`symbols_failed` 只有批次粒度；現在每一檔分成寫入成功、回應裡沒有（`no_data`，⛔ 不是失敗：開盤第一輪、停牌、當下無成交都會發生）、
寫入失敗、整批抓取失敗四種，失敗的逐檔記入。逐檔結果與能不能評估的規則見 `yahoo-intraday-integration.md`「逐檔結果、能不能評估與存證」。

⚠️ **判別兩種 `partial`**：`symbols_failed > 0` ＋ `evaluate_failed:` 是硬失敗；
`symbols_failed = 0` ＋ `degraded:` 是降級。

⛔ **外來錯誤（driver、上游端點）的原因一律先過分類器**，寫進 `job_runs.error` 的
只能是封閉值域的 reason code（`numeric_overflow` / `conn_refused` /
`insufficient_data` / `readonly` / … / `internal_error`），
**分類不出來一律 `internal_error`，不得退回 `err.Error()`**。
ℹ️ 這條約束的是「**外來錯誤怎麼變成字串**」，不是「error 欄只能長成 reason code」——
計數（`fetch_failed:11`）與本專案自己組的固定安全文字同樣合法，見下方的合法形式表。
理由：`job_runs.error` 會由 `GET /scheduler/status` 回傳、前端原樣渲染，
而原始 driver 錯誤常帶 DSN 與 SQL 片段，寫進去就是顯示在畫面上——且保留 30 天。
**適用範圍**：四個 `Evaluate` 路徑、其餘 7 個排程、`candle_gap_detection`、
以及 handler 寫進 job 紀錄的 error 與 backfill／chip 的 `failures` 陣列——
**所有會流到畫面的 job 錯誤欄位**（2026-09-02 起；**2026-09-03 部署、2026-09-08
以四個交易日的 live 紀錄驗證完成**——原記於 `issue.md` I-104，已收斂）。
分類器在 `internal/joberr`。回測任務的 `backtest_jobs.error` 由 python 寫入，I-137 起也納入這條約束
（分類在 `python/backtest/job_errors.py`，Go 的對應規則在 `internal/backtest/validate.go`；形式見下表）。

⚠️ **合法形式依欄位而不同，⛔ 不要用單一格式判**：

| 欄位 | 合法形式 |
|---|---|
| `job_runs.error` | `stage:reason`、`stage:symbol:reason`、`stage:N (symbol:reason, …)`（`jobFailureTally.summary()` 與 `corporate_action_sync` 的 `<stage>_failed`，明細上限 `summaryDetailCap` 10 筆）、`stage:N`（沒有逐檔資訊時只記數量，例如 `fetch_failed:11`）、經核准的 `SafeMessenger` 描述、以及既有的固定安全文字 |
| job 紀錄的 error（`MarkFailed`） | `stage:reason` |
| `backtest_jobs.error`（python 寫入；I-137） | 封閉值域的代碼：`invalid_date:<start_date\|end_date>`、`start_after_end`、`too_many_symbols:<n>:<max>`、`backtrader_single_symbol:<n>`、`task_too_large:<代號或 ?>:<至少 n>:<max>`（合計）、`symbol_too_large:<代號或 ?>:<至少 n>:<max>`（單一檔）、`insufficient_data:<代號或 ?>:<取得 n>:<需要 m>`、`no_data_in_range`、`unknown_strategy`、`interrupted_on_restart`、`internal_error`；Go 取消任務寫的既有文字 `cancelled by user`。其他例外一律 `internal_error`（原始例外只進 log）。讀出端點（Go 的 `GET /backtest`、`/:job_id` 與 python-server 的 `GET /backtest/{job_id}`）回傳前比對同一份規則，I-137 之前留下的原始文字改回 `internal_error` |
| `failures[].error`（backfill／chip） | **裸 reason code**（symbol 已在同一列的欄位裡） |

**判準是「不含原始錯誤文字、主機、DSN、SQL 片段」，不是「符合某個格式」**——
計數與本專案自己組的固定文字同樣安全。

#### 逐檔失敗要帶得出「哪一檔、哪個階段、什麼類別」

`corporate_action_sync` 的逐檔失敗寫成依**階段分組**的字串
（2026-09-08 起，原記於 `issue.md` I-112，已收斂）：

```
dividends_failed:1 (8088:internal_error); recompute_failed:1 (2330:conn_refused)
```

* stage 是封閉值域：`dividends` / `capital_reductions` / `upsert` / `recompute` / `deadline`；
* ⚠️ **同一檔可以出現在多個階段**——`dividends` 走 Yahoo、`capital_reductions` 走
  FinMind，是**兩個獨立來源**，前者失敗不蘊含後者失敗；`upsert`／`recompute` 是
  獨立的 DB 失敗。⛔ 只留第一筆會丟掉那些獨立的原因。
* ⚠️ **但 `symbols_failed` 仍以標的數計、一檔只算一次**——兩者單位不同。
* ⛔ **同一個 `(symbol, stage)` 只記一筆**：`ctxDead()` 是階段之間的守衛，
  同一檔可能連續問它兩次，不去重就會出現兩筆一模一樣的 `deadline`。

**修改前**：逐檔失敗只計進 `symbols_failed`、`error` 留空，排程頁只看得到 `partial`
看不到為什麼——2026-09-08 的 live 觀察就撞到一次。

⛔ **請求驗證錯誤不在此列**：`ShouldBindJSON` 的 400 回應描述的是呼叫端自己的 payload，
不碰 driver，保留原文對呼叫端才有用。`position.go` 那幾處是 sentinel 比對的 domain error，
同理。

⚠️ **例外機制 `joberr.SafeMessenger`**：由本專案完整組出、不含任何外來字串的訊息
（例如「市場層級對照源陳舊: source_as_of=… 落後 N 個交易日（門檻 M）」）可以原樣通過。
壓成 `internal_error` 是資訊淨損失、零安全收益。
⛔ **把外來 error 的 `%v` 包進訊息裡就不算安全**，不得實作該介面。

⚠️ **`job_runs` 接不住全域 DB outage**：它和受影響的表在同一個 DB，`Start` 失敗時只留
`runID = 0`，後續 `UPDATE ... WHERE id=0` 更新零列**也不回錯**——那個形狀由 `/health`
的 DB ping（失敗回 `503 {"status":"down"}`）承接，不是靠 `job_runs`。

## 可觀測性：為什麼沒有 metrics 依賴

`backend/go.mod` **沒有 prometheus 或任何 metrics 套件**，整個 backend 也沒有
`/metrics` 端點。趨勢型的觀測改用**一張表加一個查詢端點**：

* 結構化 log 回答「這一次發生了什麼」。
* `sr_identity_stats` 表（一次分析一列）＋ `GET /sr-zones/identity-stats`
  回答「這個月的走勢如何」——例如 alias 命中率是不是在爬。
  設計見 [`database-schema.md`](./database-schema.md)。

**決定性的理由是資料頻率**：這類 metric 一次分析產生一筆，分析排程上線後是
**每個交易日約「watchlist 檔數 × 2」筆**（每日兩輪）——以 2026-08-31 production 的
11 檔估算是每交易日約 22 筆。Prometheus 是為高頻抓取設計的，這個數量級本質上是一張**表**而不是
time series，用它反而要處理「抓取間隔內沒有變化」這種與問題無關的複雜度。

另外兩個理由：引入 metrics 要一併決定 exporter、抓取端、儀表板與保留期，是跨系統決策，
不該夾帶在單一功能裡交付；而這台 host 只有 2GiB，再擺 Prometheus ＋ Grafana 不現實。

**告警之後仍可加**，但要先有抓取端。目前唯一真正需要即時告警的訊號是
`invariant_violations` 非零（不變式被違反，不是「比較差」），而它已經是 Error 級 log。

---

## 批次 vs 串流設計決策

Phase 1 採用**批次計算**：
- FinMind API 為 REST 輪詢，非即時 tick
- 5 分鐘 batch 計算足夠盤中監控需求
- 邏輯簡單、易於測試和驗證

Phase 2 換 Shioaji 後可改為 tick-level streaming rolling sum。

---

## 部署模式

### 開發環境

```
go run ./cmd/server      # SQLite，自動 migration
npm run dev              # Vite dev server（含 API proxy）
python worker.py         # Python worker（選填）
```

### 生產 / Docker

live 由三個各自獨立的 compose stack 組成（live 的檔案都在 repo 外的 `/opt/stacks/scripts/` 底下）：

| stack | live 的 compose | repo 裡的範本 |
|---|---|---|
| postgres（建立 `trading-net`） | `/opt/stacks/scripts/postgres/docker-compose.postgres.yml` | ⛔ 沒有。repo 的同名檔 `docker-compose.postgres.yml` 是 migration 驗證用的 pgtest（獨立的 project 與 network），⛔ 不是它 |
| redis | `/opt/stacks/scripts/redis/docker-compose.redis.yml`（＋同目錄的 `.env`） | `docker-compose.redis.yml` |
| stock_trading（backend、python-worker、python-server） | `/opt/stacks/scripts/stock_trading/compose.yml` ＋ `deploy.sh` | `docker-compose.yml` ＋ `deploy.sh` |

- **設定的來源**（I-132）：backend 的應用設定在 scripts 目錄的 `.env`（範本 `.env.example`，權限 600）、`REDIS_PASSWORD` 在 Redis stack 的 `.env`、
  live 的 DB 憑證在 `trading-go.env`，都由 compose 的 `env_file`（**絕對路徑**）注入；`environment:` 只留固定的服務連線設定，同一個鍵⛔ 不能兩處都有。
  `deploy.sh` ⛔ 不再 `export` 任何設定。細節見 [`development-workflow.md`](./development-workflow.md)「live 的設定：`env_file` 注入」與「部署腳本：失敗即停」。
- Redis 要求密碼：Redis stack 的目錄要先有 `.env`（`REDIS_PASSWORD`，權限 600），backend 用 `env_file` 讀同一份；Redis ⛔ 不發布 port 到 host。
  **有設定 `REDIS_ADDR` 時 Redis 是必要的**：backend 啟動時探測 5 次（最多約 23 秒），連不上就在排程器與 HTTP 啟動之前以非 0 結束（I-132 的 C）。
  細節見 [`development-workflow.md`](./development-workflow.md)「live 的 Redis：獨立 stack、密碼與 port」
- `docker-compose.yml` 假設 `trading-net`（postgres stack 建立）與 `proxy_net` 已存在；`proxy_net` 可用 `docker network create proxy_net` 建立
- Go binary 內嵌前端靜態檔案（單一執行檔）
- Python worker 與 HTTP server 各自獨立 container

#### migration 的套用與啟動時的唯讀檢查（T-087）

backend 啟動順序：載入設定 → 設定契約 → 連 DB → **migration**（下面兩種之一）→ Redis 探測 → 其餘。

* `DATABASE_AUTO_MIGRATE=true`（dev compose）：照舊用 goose 自動套用（`database.RunMigrations`）。
* **預設（`false`，live）：唯讀檢查**（`database.CheckApplied`）。在唯讀交易裡（PostgreSQL 的 `BEGIN READ ONLY`）讀 `goose_db_version`，每個 `version_id` 取最後一列的
  `is_applied` 決定「已套用集合」（goose v3.21.1 跑 down 時會刪掉那個版本的紀錄；`is_applied=false` 的列防禦性地視為未套用），跟 embed 目錄的檔名解析出來的清單比對。
  版本表不存在、查詢失敗、或 embed 的任何一支沒有套用（**含中間缺號**，⛔ 不只看最大版本）→ 記 Error（只有版本號與錯誤類別）並以非 0 結束；
  DB 多出 embed 沒有的版本可以接受（記一行 Info；回滾到舊 image 時就是這種情況）。⛔ 不用 `goose.GetDBVersion`（版本表不存在時它會建表）。
* **migration 模式**（同一支 binary，`cmd/server/migrate.go`）：只載入設定裡的 `database` 區段、連 DB、做完就結束；⛔ 不跑完整的設定契約、⛔ 不連 Redis、⛔ 不啟動排程與 HTTP。
  輸出只有版本號、計數、耗時與 SQLSTATE（⛔ 不帶 DSN 或錯誤原文），每行以 `migrate: ` 開頭。
  * `-migrate=status`（唯讀）：`required`、`applied`（數量與最大版本）、`pending`（含中間缺號）、`extra`、`fingerprint`（已套用集合的 SHA-256：排序後的版本以逗號串起來）。
    另印 `instance`：實例識別（`system_identifier|database|oid|postmaster 啟動時間`，`database.InstanceSQL`；只有 PostgreSQL，其他印 `-`），
    部署流程拿它跟 `deploy.sh` 用 `DB_CONTAINER` 查到的比對，確認兩條連線是同一個 DB。結束碼 0 成功、2 版本表不存在、1 其他。
  * `-migrate=up`：先印套用前的狀態（`before …`）；`-expect-instance` 或 `-expect-fingerprint` 不符 → 結束碼 5、⛔ 沒有套用；pending 空 → 0。pending 低於已套用的最大版本（亂序）→ 1、⛔ 不套用。
    逐支套用（goose `UpByOne`），每支記開始與結束；任何一支失敗就停下（結束碼 3，前面的已提交）；整體期限到了 → 4。最後印套用後的狀態（`after …`）。
    PostgreSQL 的連線把 `application_name`（`trading-migrator-<run_id>`，`-run-id`）、`lock_timeout`（`-migrate-lock-timeout`，預設 5 秒）、`statement_timeout`
    （`-migrate-statement-timeout`，預設 10 分鐘）放在連線的啟動參數（每一條新連線都帶，⛔ 不靠 `SET`）；整體期限 `-migrate-timeout`（預設 15 分鐘）。⛔ 沒有新增設定鍵。
  * 部署流程怎麼用它（試跑、備份、具名容器、停止確認）見 `development-workflow.md`「部署腳本：失敗即停」。

#### 設定契約（backend 啟動時檢查）

backend 在 `config.Load()` 之後、**連 DB 之前**依下表檢查最終的設定（`backend/internal/config/contract.go` 的 `Validate`；I-132 的 E）。
有違反就記 Error `config contract violated`（`production`、`violations`）並以非 0 結束。

* **只輸出「環境變數名稱:規則代號」**，⛔ 不帶值、值的長度或片段。規則代號：`required`、`public_example`、`invalid_value`、`invalid_cron`、
  `invalid_url`、`out_of_range`、`too_short`、`required_when_redis_addr`；載入失敗時另有 `invalid_type`（型別轉換失敗）與
  `config_file:unreadable`／`config_file:invalid`（讀不到或解析不了設定檔）。
* **載入失敗也只輸出鍵名**：mapstructure（v1.5.0）的轉型錯誤會帶出輸入值，viper 讀設定檔的錯誤也可能帶出檔案內容，所以 `Load()` 回傳的是
  `*config.LoadError`（只有鍵名與代號；鍵名只採用 viper 已知的鍵，引號包住的其他內容一律輸出成 `config:invalid_type`），`main.go` ⛔ 不記原始錯誤。
* **環境類別 `APP_ENV`**：`production`／`dev`／`test`；**沒設定就是 production**（最嚴格，live 忘了設也是安全的一邊）；打錯字報
  `APP_ENV:invalid_value`，其他規則照 production 檢查。「全部」的規則三種環境都檢查，「prod」的規則只在 production 檢查。
  dev compose 設 `APP_ENV: dev`；在本機直接 `go run` 時要自己設。
* **公開範例值**：repo 裡寫過的範例憑證（`PublicJWTSecrets`、`PublicFinMindKeys`、`PublicFugleKeys`、`PublicRedisPasswords`、`PublicDBUserPasswords`、
  `PublicDBPasswords`）在 production 一律擋下、dev／test 放行。repo 新增範例值時要補清單：`TestPublicExamples_CoverConfigYAML` 掃 `backend/config.yaml`，
  `scripts/check-config-examples.py` 掃 compose 檔、`.env.example`、`deploy.sh` 與兩份 `config.yaml`。`deploy.sh` 範本的 JWT 檢查用同一份 JWT 清單（`scripts/test-deploy-sh.sh` 比對）。
* **每一條都有適用條件**：功能停用時，它的鍵就算是空值或範例值也放行（viper 會把空字串退回 `config.yaml` 的值，例如 `fugle.api_key` 的 `YOUR_FUGLE_API_KEY`）。
* **只檢查設定、不連 DB 的模式**：`./trading-backend -check-config`，通過印 `config ok (production=…)`、結束碼 0；違反或載入失敗印鍵名與代號、結束碼 1。
  部署前用新 image 跑：`docker compose … run --rm --no-deps backend ./trading-backend -check-config`（⚠️ 要寫出執行檔：Dockerfile 只有 `CMD`）。

| 設定（環境變數） | 預設值 | 誰用、什麼時候用 | 規則 | 適用條件 | 環境 |
|---|---|---|---|---|---|
| `APP_ENV` | 沒設定＝production | 決定下面「prod」的規則要不要生效 | 只能是 `production`／`dev`／`test`，其他值**一律擋下**（打錯字⛔ 不能默默變成寬鬆模式） | 無條件 | 全部 |
| `DATABASE_DRIVER` | `sqlite` | DB 連線 | 必須是 `postgres` | 無條件 | prod |
| `DATABASE_AUTO_MIGRATE` | `false` | backend 啟動時要不要自動套用 migration（T-087；`false`＝只做唯讀檢查） | ⛔ 不能是 `true`（live 的 migration 由 `deploy.sh` 在停機中套用；設定錯誤⛔ 不能退回自動套用）；dev compose 明確設 `true` | 無條件 | prod |
| `DATABASE_DSN` | `../../output/stock_trading/trading.db`（config.yaml） | DB 連線 | 不能是空值；⛔ 不能是預設的 SQLite 路徑；**帳密⛔ 不能是 repo 裡的公開範例**：用 pgx 的 `pgconn.ParseConfig` 取出 driver 最終有效的帳密（userinfo、query 參數、key=value、`PG*` 環境變數、passfile），使用者＋密碼是 `trading:trading`（`docker-compose.yml`、dev compose、`docker-compose.postgres.yml`）、`user:password`、`root:password`（兩份 `config.yaml` 的註解），或密碼是 `trading`（`docker-compose.mysql.yml`）、`password`，都擋下。pgx 解析不了的 DSN 判 `invalid_value`；driver 不是 postgres 時⛔ 不解析帳密 | 無條件 | prod |
| `SERVER_PORT` | `8080` | HTTP | 必須是 1～65535 的整數 | 無條件 | 全部 |
| `REDIS_ADDR` | 空白（＝停用） | 快取、訊號佇列 | ⛔ 不能是空值（live 一定要有 Redis）；dev／test 允許空白＝停用 | 無條件 | prod |
| `REDIS_PASSWORD` | 空白 | Redis 認證 | ⛔ 不能是空值；⛔ 不能是 repo 裡的公開範例 `dev-redis-only`（dev compose 的預設值） | `REDIS_ADDR` 有值 | prod（dev／test 用 `dev-redis-only` 放行） |
| `REDIS_DB` | `0` | Redis | 必須 ≥ 0 | `REDIS_ADDR` 有值 | 全部 |
| `AUTH_JWT_SECRET` | `change-me-in-production` | 登入 token 的簽章 | ⛔ 不能是空值；⛔ 不能是公開範例值（`change-me-in-production`、`change-me`、`dev-only-change-me`）；長度至少 32 bytes | 無條件（API 一定會用到） | 不能是空值：全部；範例值與長度：prod |
| `FINMIND_API_KEY` | `YOUR_FINMIND_API_KEY` | 日 K、公司行動、籌碼（都無條件） | ⛔ 不能是空值或範例值（`YOUR_FINMIND_API_KEY`、`your-finmind-api-key`） | 無條件 | prod |
| `FINMIND_BASE_URL`、`FINMIND_RATE_LIMIT` | 官方網址、`5` | FinMind client | 網址要能解析成 `https`；rate limit ≥ 1 | 無條件 | 全部 |
| `FINMIND_INTRADAY_ENABLED` | `false` | 盤中分 K | （開關本身只有型別檢查） | — | — |
| `FUGLE_API_KEY` | `YOUR_FUGLE_API_KEY` | Fugle 即時行情 | ⛔ 不能是空值或範例值（`YOUR_FUGLE_API_KEY`、`your-fugle-api-key`） | **`FUGLE_ENABLED=true`**；停用時空值、範例值都放行 | prod |
| `FUGLE_*` 的網址和數值 | 見 `SetDefault` | Fugle | 網址要能解析；`QUOTE_RATE_LIMIT`、`MAX_SUBSCRIPTIONS` ≥ 1；其他維持現行（0／負值有既定語意，例如 `PING_INTERVAL_SEC` 負值＝關閉 ping） | `FUGLE_ENABLED=true` | 全部 |
| `YAHOO_BASE_URL`、`YAHOO_RATE_LIMIT`、`YAHOO_BATCH_SIZE` | 見 `SetDefault` | Yahoo 盤中；`RATE_LIMIT` 另外給除權息來源用（無條件） | 網址要能解析（`YAHOO_ENABLED=true` 時）；`RATE_LIMIT` ≥ 1（無條件，除權息會用）；`BATCH_SIZE` ≥ 1（啟用時） | 見規則 | 全部 |
| `PYTHON_SERVICE_URL` | 空白 | SR 分析（排程與手動）、回測的 Method B | ⛔ 不能是空值，而且要能解析成 `http(s)` 網址 | 無條件 | prod |
| `PYTHON_SR_ZONES_TIMEOUT_SEC` | `120` | SR zone 呼叫 | ≥ 1 | 無條件 | 全部 |
| `BACKTEST_MAX_SYMBOLS` | `20` | `POST /backtest` 的標的數上限（python 兩個服務也讀同一個變數、同一個預設值；I-137） | ≥ 1 | 無條件 | 全部 |
| `STOCK_SYMBOLS_CRON` | `30 6 * * *` | 主檔同步 | `cron.ParseStandard` 解析得了 | `STOCK_SYMBOLS_ENABLED=true` | 全部 |
| `STOCK_SYMBOLS_SYNC_URLS` | 上市＋上櫃兩個網址 | 主檔同步 | 至少一個、每個都能解析 | `STOCK_SYMBOLS_ENABLED=true` | 全部 |
| `CHIP_SYNC_CRON` | `0 21 * * 1-5` | 籌碼採集（無條件註冊） | 解析得了 | 無條件 | 全部 |
| `CHIP_SYNC_HISTORY_TRADING_DAYS`、`CHIP_SYNC_BATCH_SIZE` | `500`、`50` | 籌碼 | ≥ 1 | 無條件 | 全部 |
| `CORPORATE_ACTION_CRON` | `30 6 * * 1-5` | 公司行動（無條件註冊） | 解析得了。啟動就擋；scheduler 的「退回預設值」保留給不經過 `config.Load()` 的呼叫端 | 無條件 | 全部 |
| `EVALUATION_UNIVERSE_CRON`、`_DAYS` | `0 16 * * 1-5`、`10` | 評估標的池 | cron 解析得了；`DAYS` ≥ 1 | `EVALUATION_UNIVERSE_ENABLED=true` | 全部 |
| `SR_ANALYSIS_CRON`、`_CHIP_CRON`、`_TIMEFRAME`、`_LIMIT` | `0 17 * * 1-5`、`0 22 * * 1-5`、`1d`、`400` | SR 分析排程 | 兩個 cron 都解析得了；`TIMEFRAME` 是程式認得的週期（數字＋單位，`^[1-9][0-9]*[mhdw]$`；repo 沒有集中的合法清單，⛔ 不自己定義哪些週期合法）；`LIMIT` ≥ 1 | `SR_ANALYSIS_ENABLED=true` | 全部 |
| `SR_EVALUATION_CRON`、`_TIMEFRAME`、`_LIMIT`、`_REPLAY_MAX_ROWS` | `30 22 * * 1-5`、`1d`、`1500`、`200` | SR evaluation | cron 解析得了；`TIMEFRAME` 同上；兩個數值 ≥ 1 | `SR_EVALUATION_ENABLED=true` | 全部 |
| `DELISTING_URL`、`DELISTING_CRON` | 官方 CSV 網址、`0 7 * * *` | 終止上市對帳 | 網址要能解析；cron 空白沿用預設，有值就要解析得了 | `DELISTING_ENABLED=true` | 全部 |
| `JOB_RETRY_*` | 見 `SetDefault` | 自動重跑 | **維持現行的正規化**（退回預設＋Error），⛔ 不改成啟動失敗：那是 I-123～I-126 已確認的行為 | — | — |
| `CANDLE_GAP_DETECTION_*` | 見 `SetDefault` | 日 K 缺漏偵測 | **維持現行**：scheduler 的正規化函式把關（`config.go` 的註解寫明了分工） | — | — |
| `SR_ZONE_VERIFY_*` | `30`、`2000` | SR zone 驗證 | **維持現行**（兩段式） | — | — |
| `CORPORATE_ACTION_TIMEOUT_SEC`、`_SHARD_COUNT` | `2700`、`5` | 公司行動 | **維持現行**（≤ 0 退回預設） | — | — |
| `STOCK_SYMBOLS_TIMEOUT_SEC`、`_FETCH_DELAY_SEC`、`DELISTING_TIMEOUT_SEC` | `0`（＝沿用程式預設） | 各 client | **維持現行**（0 有既定語意）；負值擋下 | 對應功能啟用時 | 全部 |
| `POSITION_ANALYSIS_*` | 見 `SetDefault` | 持倉分析（`portfolio.NewAnalyzer`） | `MAX_POSITION_VALUE`、`MAX_RISK_AMOUNT`、`MIN_RISK_REWARD_RATIO`、`BREAKOUT_TARGET_RISK_REWARD_RATIO` > 0；`ADD_ON_RATIO`、`TAKE_PROFIT_REDUCTION_RATIO` 在 (0, 1]；`SR_REUSE_MAX_AGE_HOURS` > 0。啟動就擋（I-132 之前 ≤ 0 會在 `NewAnalyzer` 靜默退回預設值，比例沒有上限檢查，`TAKE_PROFIT_REDUCTION_RATIO` > 1 會讓減碼的目標股數變成負數）；`NewAnalyzer` 的退回邏輯保留給不經過 `config.Load()` 的呼叫端 | 無條件 | 全部 |
| 各功能的 `*_ENABLED` 開關 | 見 `SetDefault` | — | 只有型別檢查（現行） | — | — |

#### 程式註解裡的 I-132

I-132 在 2026-11-19 收斂。程式、測試、腳本、compose 範本與 `.env.example` 裡的「（I-132）」「I-132 的 C／E／A1～A3／D1」是**由來標記**，
記的是這段為什麼這樣寫，規格以本節、上面的「設定的來源」與 `development-workflow.md` 為準：

* **I-132**：新機 live 11-12 的 backend 重啟沒有經過 `deploy.sh`、沒帶到 Redis 密碼，Redis 被靜默停用（11-02 舊機也發生過）。
  修正分成幾塊：E 是上面的設定契約；C 是有設定 `REDIS_ADDR` 時啟動探測 Redis、失敗就結束；A1～A3 是部署範本，`env_file` 注入、
  `.env.example`、`dc.sh`，以及失敗即停、先 build 再 down、readiness 的 `deploy.sh`。D1 決定範本只同步 backend 的應用設定，主機專屬的結構另列 `todo.md` T-082。
