# Data Pipeline

Data Pipeline 負責取得、清洗、時間對齊與持久化資料。它是所有分析、AI 與決策的上游，
但本身不做交易判斷、不訓練模型、不輸出買賣建議。

## 職責

- 連接外部資料源並處理 API 限制、錯誤、fallback 與重試策略。
- 將資料正規化後寫入 DB。
- 保留同步任務狀態，讓資料缺口可以追蹤。
- 對齊交易日期、K 棒時間、籌碼資料日期與部位資料時間。
- 提供下游穩定讀取契約。

## 現有模組歸位

| 類別 | 現有位置 | 說明 |
|------|----------|------|
| 市場資料來源 | `backend/internal/market` | FinMind、Fugle、Yahoo client 與資料源抽象 |
| 股票主檔同步 | `market.TWSEISINClient` / `market.StockSymbolSyncer` | 從 TWSE ISIN 清單同步有價證券主檔與 `is_listed` 狀態 |
| K 棒同步 | `market.Fetcher` | 歷史日 K、盤中資料、回補流程 |
| 排程資料工作 | `backend/internal/scheduler` | pre-market、intraday、daily-close、stock-symbol-sync 中的資料更新階段 |
| K 棒資料表 | `candles` | 下游指標、訊號、SR Zone、驗證使用 |
| 股票主檔資料表 | `stock_symbols` | symbol、名稱、ISIN、分類、產業與是否仍上市 |
| 籌碼 raw data | `institutional_trades` / `margin_trades` / `broker_trades` | 三大法人、融資融券、券商分點原始資料 |
| 籌碼同步任務 | `chip_sync_jobs` | 手動/回補籌碼任務進度 |
| 排程任務紀錄 | `job_runs` | daily/intraday 類任務狀態 |
| 監控清單 | `watchlist` | 決定排程與 UI 預設處理範圍 |
| 交易流水 | position transactions | immutable ledger，提供 Decision Pipeline 使用 |
| 部位 projection | `positions` | 由交易流水投影出的目前持股狀態 |

## 輸入

- FinMind 歷史日 K、分 K、三大法人、融資融券、券商分點。
- Fugle REST / WebSocket 行情。
- Yahoo 盤中行情。
- TWSE ISIN 上市（strMode=2）＋上櫃（strMode=4）有價證券清單，抓取行為見
  「[TWSE ISIN 同步策略](#twse-isin-同步策略)」。
- 使用者維護的 watchlist。
- 使用者新增的 BUY / SELL / ADJUSTMENT transaction。

## 輸出契約

- `candles`
- `stock_symbols`
- `institutional_trades`
- `margin_trades`
- `broker_trades`
- `watchlist`
- `positions`
- `position_transactions`
- `job_runs`
- `chip_sync_jobs`

## TWSE ISIN 同步策略

`stock_symbol_sync`（預設每日 06:30，`stock_symbols.cron`）依序抓上市（strMode=2）與
上櫃（strMode=4）兩個來源，合併去重後寫入 `stock_symbols`。

| 行為 | 現況 | 可調參數 |
|------|------|----------|
| 單次請求上限（含讀 body） | 300 秒 | `stock_symbols.timeout_sec` / `STOCK_SYMBOLS_TIMEOUT_SEC` |
| 來源之間的間隔 | 3 秒 | `stock_symbols.fetch_delay_sec` / `STOCK_SYMBOLS_FETCH_DELAY_SEC` |
| 整個 job 的上限 | 20 分鐘（`scheduler.stockSymbolSyncTimeout`） | 程式常數 |
| 失敗處理 | all-or-nothing；暫時性失敗時整輪自動重跑（預設關閉，見「失敗後的自動重跑」） | `job_retry.*` / `JOB_RETRY_*` |

### 來源實測值（2026-07-22）

直接對 `strMode=2`（上市）發一次請求量到：**HTTP 200、7.5 MB、耗時 251 秒**。這解釋了
原本的失敗——30 秒與後來調到的 90 秒都遠低於實際下載時間，才會出現
`context deadline exceeded (... while reading body)`：連線與 header 都正常，是 body
讀到一半被 client timeout 中斷。timeout 因此設為 300 秒（量測值加約兩成餘裕），
job 上限同步放大到 20 分鐘（2 來源 × 300 秒 + 間隔 + 寫入）。

判斷是否需要再調整時，看 log 的 `elapsed` 欄位，不要憑感覺加秒數。

兩個秒數參數留 `0` 或不設定時，沿用 `internal/market/twse_isin.go` 的預設常數；預設值只
定義在程式裡一處，config 不重複寫死數字。request 會帶可辨識來源的 `User-Agent`
（`stock-trading/1.0 (personal market data sync)`）與 `Accept` / `Accept-Language`，
**刻意不偽裝成瀏覽器**——TWSE ISIN 是公開清單，抓取本身正當，站方要限流或聯絡時也才有依據。

### 失敗之後

抓取失敗時整批放棄本次同步（all-or-nothing）。**請求層⛔ 不重試**；暫時性失敗由排程**整輪重跑**
（`job_retry.enabled` 開啟時，規則見下面的「失敗後的自動重跑」）——兩個來源整批重抓，⛔ 不會只拿到半個市場。
開關關閉、或失敗不是暫時性時，由人工觸發：前端的手動同步按鈕（`POST
/api/v1/scheduler/stock-symbol-sync/run`），與 cron 走同一段邏輯、在背景執行；已有一輪在跑時回 409。

診斷依據：每個來源成功或失敗都會記 `elapsed`（`twse isin source fetched` /
`twse isin source fetch failed`），要判斷 timeout 是否需要調整時看這個欄位；錯誤本身由
scheduler 記一次（`stock symbol sync failed`），不重複記錄。

## 失敗後的自動重跑（`job_retry`）

2026-11-02 起（I-123～I-126，都已收斂；計畫書原文 `git show 81deced:docs/plans/i123-i126-job-retry.md`）。
**預設關閉**：`job_retry.enabled`／`JOB_RETRY_ENABLED`。I-122 在 live 看到的失敗——DNS 查詢逾時、IPv6 不可達、
postgres 短暫進入 recovery mode——都是網路波動或第三方維修造成的暫時性失敗，⛔ 不追查根因，改由重跑吸收。

### 什麼算暫時性

`market.IsTransient` **只認型別、⛔ 不比對訊息文字**：

| 算暫時性 | 依據 |
|---|---|
| DNS 查詢逾時或暫時性失敗 | `*net.DNSError` 的 `IsTimeout`／`IsTemporary` |
| 連線層錯誤（拒絕、重設、網路不可達、讀寫逾時） | `*net.OpError` |
| HTTP client 逾時 | `url.Error` 的 `Timeout()` |
| 連線中途斷掉 | `io.ErrUnexpectedEOF` |
| 上游 5xx（含維修常見的 503） | `market.HTTPStatusError` 的 `Code >= 500`（TWSE ISIN、TWSE 終止上市名單、Yahoo 報價、Yahoo 配息、FinMind 的非 200 分支） |
| DB 連線類錯誤 | 錯誤鏈上的 `SQLState()` 屬於 class `08`、`57P01`～`57P03`、`53300` |

⛔ **不算**：4xx（含 404，以及 429——限流時縮短間隔只會更糟）、FinMind 的 `api_status`、解析錯誤、主檔縮水防護、
空快照、前置條件不成立、DNS 的 NXDOMAIN，以及**這一輪自己的預算用完**——http client 被 ctx 取消時回的
`url.Error` 也帶 `Timeout()`，所以呼叫端一律先看自己的 `ctx.Err()`。FinMind client 既有的請求層重試
（網路錯誤、5xx、429、402 退避 3 次）⛔ 不變。

### 層一：每日工作整輪重跑

適用 `stock_symbol_sync`、`corporate_action_sync`（**只限整輪早退**：分割批次、列標的失敗）、`delisting_reconcile`。

* **觸發**：一輪以 `failed` 結束、原因是暫時性、而且是 cron 或自動重跑發起的。**手動觸發的失敗⛔ 不排**。
* **時間**：失敗結束後隔 `interval_min`（預設 10 分鐘）重跑，每個工作每天最多 `max_reruns`（預設 3）次。
* **整輪的截止時刻** `cutoff`（預設 08:45，台北）：重跑的**整輪**——寫開始紀錄、業務、寫結束紀錄——都要在它之前結束，
  ⛔ 不壓到 08:50 的 `pre_market`。**最晚起跑 ＝ 截止 − 業務預算 − 3 分鐘**（3 分鐘涵蓋 `startRun` 的 10 秒上限與結束寫入重試最多 133 秒）：
  預設下 `corporate_action_sync` 07:57（預算 45 分鐘，隨 `corporate_action.timeout_sec` 變）、`stock_symbol_sync` 08:22（20 分鐘）、
  `delisting_reconcile` 08:37（5 分鐘）。重跑時刻晚於它、或跨到隔天，就⛔ 不排。
* **同一天、同一個工作只有一條重跑鏈**（計數與至多一個待跑的重跑），換日重置。**一輪算哪一天看它的起跑時刻**：前一天起跑、今天才結束的一輪
  ⛔ 不動今天的狀態——成功⛔ 不讓今天的鏈失效、失敗⛔ 不排重跑（重跑時刻跨到起跑的隔天，`error` 附「已停止」與起跑那天的最晚起跑）、
  主檔的 success ⛔ 不算數給今天的連帶重跑（對帳的前置同樣要求起跑於今天）。
* **任一入口成功，舊鏈就失效**：cron、手動、重跑、連帶觸發，只要當天這個工作有一輪⛔ 不是 `failed`（success，或整輪跑完的 partial），
  就取消待跑的重跑、當天⛔ 不再排。例：06:30 失敗、06:35 手動成功 → 06:40 的重跑⛔ 不執行。
* **計時器到期時**先確認還是同一天、還沒成功、還沒超過最晚起跑時刻，再取得執行所有權；取不到（手動那輪還在跑）→ 這次重跑取消、記 Warn，鏈結束。
* **每次重跑都是一輪完整的執行**：新的一筆 `job_runs`；TWSE 的兩個來源整批重抓，all-or-nothing 不變。
  排了重跑的那一筆，`error` 結尾附 `; 自動重跑 n/m（HH:MM）`、用完附 `; 自動重跑已用完（m/m）`、
  因最晚起跑時刻而⛔ 不排附 `; 自動重跑已停止（最晚起跑 HH:MM）`（語意見 [`api-reference.md`](../api-reference.md)「自動重跑：`error` 結尾的固定文字」）。
* ⚠️ 重跑鏈**只在記憶體裡**：backend 重啟後⛔ 不保留，`Stop()` 時全部取消。

**連帶重跑**：`delisting_reconcile` 的前置是「當日最新一筆 `stock_symbol_sync` 是 success」。對帳因前置不成立而失敗時
（cron 或自動重跑發起的）⛔ 不排自己的計時器，而是**等主檔成功落盤**之後連帶觸發一次，計入對帳自己的每日上限：

* 判斷依據是「**主檔最新一輪已成功落盤**」——⛔ 不是「主檔今天曾成功」：任何一輪主檔開始時設為假，結束紀錄以 success
  **寫入成功之後**才設為真。例：06:30 主檔成功 → 06:55 手動同步開始並失敗 → 07:00 對帳被擋 → ⛔ 不觸發。
* **一次主檔成功最多帶動一次對帳**（每次成功一個代號，對帳記下用掉的代號），⛔ 不會因為對帳又被擋下而反覆觸發、耗盡額度。
* 狀態都在同一把鎖下判斷：對帳登記等待時重新確認（擋住「對帳讀到主檔還在 running → 主檔成功並通知 → 對帳才登記等待」），
  觸發時對帳還持有所有權就留著「待觸發」、等它釋放所有權時再試一次。超過對帳的最晚起跑時刻或額度用完就⛔ 不觸發。

**執行所有權**：`stock_symbol_sync`、`corporate_action_sync`、`delisting_reconcile` 的 cron、手動、自動重跑（含連帶觸發）
**共用同一個執行所有權**——兩輪主檔同步並行時，較舊的快照可能較晚寫入。手動撞上回 409、cron 撞上只記 Warn
（⛔ 不寫 `job_runs`，避免蓋掉進行中那輪的結果）、重跑撞上取消。

**對原本「不自動重試」三個理由的回應**：① 漏同步一天的代價——I-122 看到它會連帶擋下終止上市對帳，比原先估的大；
② all-or-nothing 不變，重跑是整批重抓；③「連續打同一站台」——間隔 10 分鐘、一天最多 3 次、盤前截止，
而且只在暫時性錯誤時才跑；I-122 的三次失敗都在 DNS 階段，請求根本沒有送到 TWSE。

### 層二、層三

* **`intraday` 的批次**：同一輪內重試，見 [`yahoo-intraday-integration.md`](../yahoo-intraday-integration.md)「批次失敗的同一輪重試」。
* **`corporate_action_sync` 的失敗標的**：第一輪跑完之後，挑出**所有失敗階段都是暫時性**的標的，剩餘預算超過 60 秒時先等 60 秒、
  再對它們跑一次逐檔同步（仍在同一個整輪預算內）。第二輪成功的從失敗清單移除；第二輪**仍失敗**（含做到一半預算用完）的記**第二輪**的原因——它反映資料現在的狀態，例如事件已寫入、係數重算失敗；
  第二輪沒跑到（預算用完）的保留第一輪的原因，
  `symbols_failed` 與 `error` 依合併後的結果寫。404 之類的永久失敗⛔ 不重試；重算是冪等的，重試⛔ 不會累積誤差。

### 不受開關控制的部分

結束寫入的重試（退避 1／2／4／8／16／32 秒，最壞 133 秒）、`startRun` 的 10 秒上限，以及 `stock_symbol_sync` 整輪失敗記 `failed`、
對帳前置不成立的專屬原因，都是缺陷修正，**一律生效**（見 [`api-reference.md`](../api-reference.md) 的 `/scheduler/status`）。

### 部署與回滾

四個環境變數（`JOB_RETRY_ENABLED`、`JOB_RETRY_INTERVAL_MIN`、`JOB_RETRY_MAX_RERUNS`、`JOB_RETRY_CUTOFF`）在 repo 的 `.env.example`
與 `docker-compose.dev.yml`；live 放在 scripts 目錄的 `.env`（由 `env_file` 注入，⛔ 不能同時寫在 live `compose.yml` 的 `environment:`，
見 [`development-workflow.md`](../development-workflow.md)「live 的設定：`env_file` 注入」）。backend 啟動時記一行 Info
`job retry config`：開關、間隔、上限、截止時刻與三個工作的最晚起跑時刻，部署後看它確認。
回滾：`JOB_RETRY_ENABLED=false` 重新部署，確認那一行顯示 `enabled=false`。

### 盤中的逐輪存證（T-088＋I-103）

盤中一輪的資料流：等鎖（最多 60 秒）→ 建 `job_runs` 與 `intraday_rounds` → Yahoo 批次（層二重試回傳逐檔結果）→ 逐檔寫 K 棒 →
**讀一次快照**（最近 120 根）→ 算輸入指紋與快照存證 → 寫 `intraday_symbol_runs` 的行情段 → 只對可評估的標的呼叫訊號引擎（**用同一份快照**、⛔ 不再讀 DB；T-091）→ 寫評估段 → `job_runs` 收尾（摘要分開列 fetch 與 store）。
持鎖期間另記 `intraday round started`／`symbols`／`finished` 的 log（帶 `scheduler_instance`），給重播核對分母用（見 `yahoo-intraday-integration.md`「DB 以外的證據」）。
規則見 [`yahoo-intraday-integration.md`](../yahoo-intraday-integration.md)「逐檔結果、能不能評估與存證」，表格見 [`database-schema.md`](../database-schema.md)。

* **讀不到自選清單**的輪次記成 `failed`（`watchlist_fetch`），⛔ 不會被算成 success（每日排程同一條規則，見下方「讀不到自選清單：整輪記 failed」）。
* **逐輪對帳**：每一輪的 `fetch_failed`、`store_failed` 檔數、可評估與未評估的檔數，都能從 `intraday_symbol_runs` 重算，並且要等於那一輪 `job_runs` 的摘要與
  `symbols_failed`；`intraday_rounds.evidence_failures > 0`（或摘要有 `evidence_failed`）的輪次是「對帳不完整」。
* **觀察判讀時的口徑**（I-123 的新版窗口）：`skipped`（`lock_wait_timeout`）的輪次那一輪⛔ 沒有新資料、也⛔ 沒有評估，判讀時計入最終失敗、另外列出；
  重疊只看實際執行的輪次（排除 `skipped`）。全部標的寫入失敗也會讓那一輪 `failed`，判讀時另外列出、⛔ 不從計數中扣除。

### 讀不到自選清單：整輪記 failed（I-141）

`pre_market`、`intraday`、`daily_close`、`chip_daily_sync` 的標的都來自自選清單。讀不到清單（多半是 DB 出問題）時這一輪什麼都沒做，
**明確記 `failed`、`symbols_total=0`、`symbols_failed=0`**，`error` 是 `watchlist_fetch:<原因碼>`（安全摘要）。
⛔ 不能用 `total=0, failed=0` 交給狀態推導：那會得到 `success`（I-141 之前盤前、收盤、籌碼同步就是這樣，只有 `error` 欄看得出來）。

* **清單讀得到但是空的是另一回事**：合法的零標的輪次，照樣 `success`、`0/0`。
* **`daily_close` 的收盤尾端照跑**：讀不到自選清單時記 `failed` 之後仍執行尾端的 `sr_zone_verify`（它驗的是最近 N 天的 SR 分析、更新 `sr_zones` 的狀態，⛔ 不讀自選清單），
  跟休市日的規則一致；兩筆紀錄的狀態各自獨立。手動端點（`daily-close/run`）走同一個函式。
* 其他排程的對應行為不同、⛔ 不屬於這條：SR 分析讀不到自選清單也是 `failed`（寫法是 `1/1`）；`corporate_action_sync` 讀不到自選清單仍跑當日分片，記 `partial`；
  `evaluation_universe_sync` 讀不到候選清單是 `partial`。
* I-141 修改的三個每日排程（`pre_market`、`daily_close`、`chip_daily_sync`）都⛔ 不在自動重跑（`job_retry`）的範圍內，狀態改變只影響可觀測性（`job_runs`、`/scheduler/status`、排程頁）。
  `intraday` 有既有的輪內批次重試（`job_retry` 的層二，重試的是 Yahoo 批次），讀不到自選清單時那一輪在抓取之前就結束、⛔ 不會重試。
* live：2026-11-30 上版；首個完整交易日（12-01）的收盤批次、`sr_zone_verify` 與容器 log 都通過，2026-12-02 收斂。議題與計畫書原文見 `git show 79f6ef0:docs/issue.md`、`git show 79f6ef0:docs/plans/i141-watchlist-fetch-status.md`。

### 收盤批次只評估當天的日 K（I-142）

`daily_close`（15:00）對每一檔先抓日 K（`FetchAndStoreDaily`），**評估訊號之前**再讀一次最新的 1d K 棒，確認它是今天的（台北日期，跟 SR 分析的「最新 K 棒不是今天」同一個判斷）：

| 讀到的最新 1d K 棒 | 評估 | `job_runs` |
|---|---|---|
| 今天 | 評估 | — |
| 不是今天（`not_today`）、一根都沒有（`no_candle`，`sql.ErrNoRows`） | ⛔ 不評估、⛔ 不補評估（那根 K 棒由隔天 08:52 的 `pre_market` 評估） | ⛔ 不算失敗：只有它時仍是 `success`，`error` 帶 `stale_candle:N (2330:not_today, …)` |
| 讀取故障（其他錯誤） | ⛔ 不評估 | **算失敗**：記 `evaluate_failed`，照既有規則 `partial`／`failed`（查詢故障⛔ 不能被記成收盤成功） |

* **為什麼**：上游晚發布的標的（2026-12-01～12-03 每天 4～7 檔，`2330`、`3630`、`5490` 三天都在），15:00 抓完最新一根仍是前一天的，
  `FetchAndStoreDaily` 照樣回成功（⛔ 沒有 `daily fetch failed`）。拿前一天的 K 棒評估，會重送早上 `pre_market` 已經送過的同一根 K 棒的訊號
  （I-142 立案時的查證：11-01～12-03 有 9 次）。另一個方向（15:00 送過、隔天 `pre_market` 再送同一根）由訊號判重處理（`signal-spec.md`「訊號去重」）。
* **看得見**：每一檔都記一則 `daily close candle check`（`run_id`＝這一輪 `job_runs` 的 id、`symbol`、`latest`（讀到的 K 棒日期，讀不到就空）、`evaluate`、
  `reason`：`today`／`not_today`／`no_candle`／`lookup_failed`）；結尾的 `daily close job completed` 帶 `stale` 檔數。
  `job_runs.error` 的明細最多 10 檔（依代號排序）；完整的逐檔結果與 `lookup_failed` 的筆數看 log。
* 手動端點（`POST /scheduler/daily-close/run`）走同一個函式；`pre_market` ⛔ 不加這個檢查（它本來就評估前一天收盤的 K 棒）。
* 抓取失敗的那一檔：抓取記 `fetch_failed`（失敗）；之後讀到的若是前一天的 K 棒，另記 `stale_candle`（`symbols_failed` 是聯集，⛔ 不會重複計數）。
* **live 驗收**（2026-12-04 15:16 上版 `199cd5e`；2026-12-07 與 12-09 上午唯讀查證，全部通過；最後一次查詢在 **12-09 09:38～09:39**，⛔ 不含 12-09 15:00 之後的收盤批次）：
  * 12-07 15:00 的收盤批次：逐檔紀錄 11 檔＝`symbols_total`；判定只有 `today` 4、`not_today` 7（⛔ 沒有 `no_candle`、`lookup_failed`）；`error` 的 `stale_candle:7` 跟逐檔判定一致；`success` 11／0。
  * `pre_market` 12-07～12-09、`daily_close` 12-07～12-08 都是 `success` 11／0。上版後的日 K 訊號只有 `5490` `VOLUME_SPIKE` 三筆（12-04、12-07、12-08 三根不同的日 K），都在隔天 08:52 的 `pre_market` 第一次送出（15:00 時當天日 K 還沒入庫）；同一根 K 棒的重送 0 筆（上版前兩週的基準 20 筆）。
  * 兩個重送方向的驗收依據分開：
    * **早上 `pre_market` 已送、15:00 再送**（I-142 原本的情境，由本節的跳過處理）：live 實際驗到——12-07 `5490` 早上 08:52 送過 12-04 日 K 的 `VOLUME_SPIKE`，15:00 判 `not_today` 跳過評估，⛔ 沒有重送。
    * **15:00 已送、隔天 `pre_market` 再送**（由訊號判重處理）：驗收期間⛔ 沒有發生（上面三筆都是 `pre_market` 第一次送出），依據是引擎測試 `TestPriceKeyDedupSameDailyCandleAnyAge`（`backend/internal/signal/intraday_bounce_dedup_test.go`：同一根日 K 隔多久都擋下、後面再多 30 筆盤中訊號也擠不掉，不同的日 K 不擋）。
  * 盤中的判重（`signal-spec.md`「訊號去重」A 的兩位小數與時間窗）：12-07、12-08 兩個完整交易日，已落盤的盤中訊號樣本裡，新規則（DB 路徑或保留鎖任一條）應擋下卻仍送出的列是 0（`either` 0、`would-block rows` 空的；上版前每天 2～5），手動入口未落盤的送出也是 0。新版已抑制的候選⛔ 不會寫進 `signals`，所以這份查詢只證明**沒有漏擋**，⛔ 不能算出所有候選的新舊判定差異。⛔ 沒有降級、落盤、佇列或判重異常的輪次；送出數在上版前的範圍內（12-08 起混進 T-091，只供參考）。
* **程式註解裡的 I-142**：I-142 在 2026-12-14 收斂。`signal`、`store`、`bouncereplay`、`database` 的程式與測試、`handler/signal.go` 裡的「（I-142）」「I-142 複審 P2」「I-142 實作審查」是**由來標記**，規格以本節與 `signal-spec.md`「訊號去重」為準；`bouncereplay` 註解指向的 `docs/plans/i142-daily-close-stale-candle-and-dedup.md`（第三節「重播」、6.1 的測試清單、6.2 的估算）見 `git show 28bc416:docs/plans/i142-daily-close-stale-candle-and-dedup.md`，議題原文（現象與原因的查詢）見 `git show 28bc416:docs/issue.md` 的 I-142。測試檔名的 `i142_` 只是由來。

### 休市日的閘門（I-139）

每日排程在休市日的前置條件見 [`architecture.md`](../architecture.md)「休市日的行為」。要點：

* 判斷只在 **cron 入口**（`runPreMarketCron`、`runIntradayJob`、`runDailyCloseCron`）：手動端點與失敗後的重跑走原本的函式，⛔ 不經過閘門。
* 盤中休市日每一輪記一筆 `skipped`＋`market_closed (…)`，只寫 `job_runs`（⛔ 不拿鎖、⛔ 不寫逐輪存證）；盤前的保留期清理與收盤尾端的 `sr_zone_verify` 照跑。
* 日曆取不到時照平日跑（fail-open）；週末一律休市（補行交易日是已知限制）。
* **I-123 的判讀**：觀察工具依開窗前固定的預定交易日清單逐日核對，每個預定交易日要恰好 55 輪；確認休市的日子另外列出、從窗口扣除並順延；
  ⛔ 不在確認休市清單上的預定交易日出現 `market_closed` → 資料不足（規則原文在 `git show 81deced:docs/plans/i123-i126-job-retry.md` 的「新版窗口的預定交易日」）。

### live 的觀察（2026-11-03～11-12，舊主機）

部署（2026-11-02 17:39）之後 5 個交易日（11-03～11-09）的判讀，加上之後到舊主機停機（11-12）；`job_runs` 用舊主機停機後的最終 dump、log 用封存的持久化 log，來源完整：

* **intraday**：部署前每天 failed 1～9 輪（10-23～11-02）；觀察窗口每天 55／55 success。同一輪內的重試在窗口內救回 28 次、最終失敗 0；
  窗口之後舊主機的**暫時性失敗變多**（每天救回 9～22 次；舊主機沒有原因碼，⛔ 分不出是網路還是其他暫時性錯誤），仍有 3 輪兩次重試都失敗（11 檔全部 `fetch_failed`），下一輪就恢復。
* **整輪重跑**：觸發的都是 `delisting_reconcile` 的 `timeout`，4 天救回 3 天。**已知殘餘**：2026-11-07（六）連 4 次 `timeout`、額度用完，當天沒有對帳；
  對帳是冪等的，隔天第一次重跑就補上，⛔ 不另外處理。
* 公司行動的第二輪：6 檔暫時性失敗全部救回（404 照設計⛔ 不重試）。結束寫入的重試沒有觸發；⛔ 沒有重疊執行、⛔ 沒有新的卡住紀錄。
* I-122 看到的 postgres recovery mode（2026-10-22）在觀察期內⛔ 沒有再出現；照 2026-10-30 的裁決⛔ 不追查原因。⚠️ 觀察期內 DB 端沒有失敗，所以結束寫入的重試（I-125）與 DB 連線類的暫時性判定**在 live 上沒有被觸發過**，它們的行為只有單元測試與 dev 實測的依據。
* ⚠️ 以上是**舊主機**的網路環境。2026-11-12 搬到新主機之後的觀察見下一節。

### live 的觀察（2026-11-13～11-27，新主機；I-123 於 2026-11-30 收斂）

* **第一輪（11-13～11-19，5 個交易日）**：層二的 log ⛔ 沒有 DNS 查詢逾時、也⛔ 沒有 IPv6 不可達；intraday 275 輪 273 輪成功，11-18 兩輪最終失敗（Yahoo 回 HTTP 500，⛔ 不相連），
  照當時的門檻（每天 ≤ 1 輪）落在「延長」。延長那一輪（11-20～11-26）被 T-088 換版（2026-11-21 15:21:59）截斷，換版前的那一段（只有 11-20）照舊口徑判讀、⛔ 不能據此通過。
* **收斂標準改了**（2026-11-27 使用者裁決）：系統層面的根本原因是「排程在固定時間依賴外部服務（Yahoo、TWSE、FinMind）與網路」，來源本來就不可靠、消不掉，
  要的是系統承受得住，⛔ 不糾結於網路本身。輪數門檻問的是「網路夠不夠穩」，新標準問的是失敗的影響能不能被克服，四項全部成立就收斂：
  1. **看得到**：每一次失敗都留在 `job_runs`（含原因碼），盤中的逐輪與逐檔狀態看得出哪一輪、哪一檔沒有資料；
  2. **被吸收或可補救**：暫時性失敗由自動重跑吸收；沒吸收的有人工補救的路徑（排程頁手動觸發、盤中補抓 1 分 K），或下一次排程自然補上；
  3. **⛔ 不造成錯的資料**：失敗⛔ 不產生錯誤的交易訊號、⛔ 不把舊資料當成新的（T-088 的資料可用性、判重與輸入指紋）；
  4. **運作條件**：重疊執行 0、新的卡住紀錄 0、每次啟動都是 `redis connected`。
  失敗的輪數與原因照實統計（⛔ 不再當門檻）；同一個原因碼持續多天出現時照實列出，由使用者決定要不要另立問題。
* **新版窗口（11-23～11-27，T-088 換版後，新版計數口徑）**：每天排定 55 輪，最終失敗只有 1 輪（11-26 10:25，Yahoo `http_5xx`，同一輪內重試 2 次都失敗），
  下一輪（10:30）就成功、那幾分鐘的 1 分 K 由後面的輪次補上；失敗那一輪⛔ 沒有寫入訊號。重疊 0、卡住 0、對帳不完整與不一致 0；
  開窗前那次啟動（11-21 T-088，窗口沿用）與窗口內唯一的一次啟動（11-27 I-139）都是 `redis connected`，原始 log 裡 `redis connect failed` 0 次。四項都成立 → I-123 收斂。
  同一標的、同一原因持續出現的只有缺漏偵測對已下市的 `2867` 驗不到（`verification_unavailable`，每個交易日都有，併進 `issue.md` I-113）；
  `corporate_action_sync` 在 11-26、11-27 也連續出現同類錯誤（`dividends_failed:1 … internal_error`），但每天是不同的標的。
* **網路的根因**（舊主機的 DNS 查詢逾時、IPv6 不可達）記成**已知限制**，⛔ 不再追查：舊主機上兩種錯誤的事實與待查方向（host 的上游 DNS、容器的 IPv6 路由、A／AAAA 的查詢結果）
  見 `git show 81deced:docs/issue.md` 的 I-123；日後真的影響使用再另開。部署時的 docker build ⛔ 不在自動重跑的範圍，遇到 DNS 逾時就等一下再重跑部署。
* 判讀的做法：交接 `job_runs`、`intraday_rounds`、`intraday_symbol_runs` 的 dump 與 backend 的持久化 log（UTC 日期的檔名），在 dev 的作業 volume 還原（`development-workflow.md`「在 dev 查 live 的真實資料：作業專用 volume」），
  用 repo 外的觀察工具（`~/.cache/stock_trading/obs/archive/`，新版口徑 `OBS_QUERY_SET=v2`＋開窗前固定的預定交易日清單）判讀；工具的驗收 `accept_v2.sh` 判讀前要先跑過。

### 程式註解裡的 I-123／I-124／I-125／I-126

I-124～I-126 已在 2026-11-13、I-123 在 2026-11-30 收斂。程式與測試註解裡的「（I-123）」「（I-123～I-126）」「（I-124）」「（I-125）」「（I-126）」「I-125 階段 A 的 review」是**由來標記**，記的是「這段為什麼這樣寫」，規格以本檔與 `api-reference.md` 的 `/scheduler/status` 為準：

* **I-123**：live 容器對外連線的間歇失敗（DNS 查詢逾時、IPv6 不可達）→ 暫時性錯誤的判定、三個每日工作的整輪重跑、盤中同一輪內的重試、公司行動的第二輪、層二 log 的原因碼與 `run_id`；收斂依據見上一節。
* **I-124**：2026-10-22 06:31 live 的 postgres 進入 recovery mode（`57P03`），`corporate_action_sync` 整輪中止、結束狀態也寫不進去；⛔ 不追查原因，改由重跑吸收（上面的「什麼算暫時性」把 `57P03` 算成 `db_connection`）。
* **I-125**：結束寫入失敗後沒有重試、紀錄停在 `running`、回收訊息與事實不符 → 結束寫入的重試、中性的回收訊息、剩餘限制（`api-reference.md`）。
* **I-126**：整輪失敗記成 `partial`、前置條件不成立記成 `internal_error` → 整輪失敗記 `failed`、`0/0`，前置不成立用專屬文字 `delisting_reconcile:stock_symbol_sync_not_ready`。

I-124～I-126 的條目原文見 `git show 9a061af:docs/issue.md`，I-123（與調查它的 I-122）見 `git show 81deced:docs/issue.md`；共用的計畫書已在 I-123 收斂時刪除，原文 `git show 81deced:docs/plans/i123-i126-job-retry.md`。

## 不負責事項

- 不計算 `chip_scores`，那屬於 Analysis Pipeline。
- 不計算指標與訊號。
- 不建立 SR Zone。
- 不訓練或選擇模型。
- 不產生買賣建議。

## 近期整理方向

- 將文件中的「資料同步」與「分析計算」描述分開。
- 將 K 棒回補、籌碼回補、盤中資料同步標記為 Data Pipeline job。
- 後續若做程式重構，可先抽出 data job interface，避免 scheduler 直接混入分析與決策邏輯。

---

## 公司行動同步（`corporate_action_sync`）

維護 `corporate_actions` 與 `candles` 的還原係數。**預設平日 06:30** 執行
（`corporate_action.cron`，環境變數 `CORPORATE_ACTION_CRON`，台北時區；
06:30 早於 08:50 的 `pre_market`，讓當天開盤前的分析已吃到最新係數），
或 `POST /api/v1/scheduler/corporate-action-sync/run` 手動觸發
（前端「排程狀態」頁有按鈕）。**重算是冪等的**，重複觸發不會累積誤差，
所以需要多跑幾次時直接設多時段即可（例如 `"30 6,12 * * 1-5"`）。

**這支排程沒有 `enabled` 開關**，與 `stock_symbols` / `sr_evaluation` /
`evaluation_universe` 不同：是否啟用取決於程式有沒有注入 adjuster
（`Scheduler.SetAdjuster`）。漏跑一次就會讓該檔整段歷史出現假跳空，而重算是冪等的，
所以沒有「刻意關掉」的情境。config 的 `cron` 留白時會退回程式內的預設值而不是靜默不註冊。

兩個來源的取得成本差很多，處理方式因此不同：

| 類型 | 來源 | 方式 | 規模 |
|---|---|---|---|
| 分割／反分割／面額變更 | FinMind `TaiwanStockSplitPrice` | **一次批次請求抓全市場**，每次整段重抓 2015 年起 | 全市場 11 年僅 33 筆 |
| 除權息 | Yahoo `dividendsByYear` | **逐檔**，標的來源是 `candles` 內所有相異 symbol | 每檔約 12～34 筆 |
| 減資 | FinMind `TaiwanStockCapitalReductionReferencePrice` | **逐檔**（整批需 Sponsor tier），與除權息在同一個迴圈 | 全市場稀少 |

**分割為什麼整段重抓而不做增量**：一次請求就抓得完，而「增量」需要維護游標、
漏一次就永久缺一筆。事件表是 upsert、重算是冪等的，整段重抓沒有副作用。

**除權息的標的來源刻意不是 watchlist**：評估標的池（見 todo.md T-040）的標的不在
watchlist 裡，只跑 watchlist 會讓它們「分割有還原、除權息沒有」，而且不會報錯。

**除權息與減資合併在同一個迴圈**（`Adjuster.SyncPerSymbolEvents`）：重算要 UPDATE 該檔的
整段歷史，分開跑會做兩次。兩者打的是不同 host（Yahoo／FinMind），各有各的節流器，
合併不會互相排擠。

### 規模限制：除權息與減資都是逐檔查詢

Yahoo 的 symbol 在 URL path 裡，**沒有批次端點**。受 `yahoo.rate_limit`
（每分鐘 20，與盤中報價**共用同一個節流器**——同一個 host，各自節流會讓實際速率加倍）節制：

- 目前約 28 檔：約 1.5 分鐘。
- 擴到 1,900 檔（T-040 的終局）：**數小時**。

因此**增量更新是擴標的池的前置條件**，不是日後優化。目前是每次全抓。

### 回補之後會立即重算

回補可能插入**比公司行動更早**的 K 棒，而 `BulkInsert` 寫入的係數是預設值 1。
`fetcher.BackfillHistory` 因此在成功寫入後呼叫 `Adjuster.RecomputeAffected`，
只重算**有事件**的標的（全市場 33 筆事件只涵蓋 31 檔，無腦全算會變成大量無謂的全表 UPDATE）。

重算失敗**不計入回補的 failed 數**：K 棒已經寫進去了，算成「回補失敗」會誤導呼叫端去重抓。
改記 Error log，靠隔天排程與 `scripts/verify-adjustment.sh` 補救。

### 每日抓取不需要重算

每日抓取寫入的是最新一根 K 棒，位置在所有公司行動之後，係數本來就是 1。
只有回補會插入比事件更早的 K 棒。
