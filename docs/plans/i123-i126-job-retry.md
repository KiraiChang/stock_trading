# I-123～I-126 計畫 v4：暫時性失敗的自動重跑機制

> 狀態：✅ v4 已確認（2026-10-30，`7fd3962`；D1～D6 依建議定案，D5 採 (b)）。階段 A ✅ review 通過、commit `7a9f0cb`；階段 B ✅ review 通過（2026-11-02）、commit `a1e6075`——review 發現 2 項（P2），review 修正（R1、R2）✅ review 通過（⛔ 沒有發現新的程式缺陷；「十二」的「階段 B 的 review 修正」）；`RACE=1` 依 T-078（已收斂；現行做法見 [`development-workflow.md`](../development-workflow.md)「Race detector」）補跑通過（對照組成立；`./internal/scheduler/...`、`./internal/api/handler/` ⛔ 沒有 race；「十二」）。「九」第 4 步：✅ 2026-11-02 17:39 上 live、三項確認通過（「十二」的「live 部署」）；⚠️ 觀察 11-03 起的 5 個交易日。觀察期的追加修正 R3～R5（2026-11-04；第一輪 review 的 2 項已修正）✅ review 通過：「十二」的「觀察期」。⚠️ R4 尚未上 live。
> 對應：[`issue.md`](../issue.md) I-123～I-126（I-124～I-126 已於 2026-11-13 收斂，剩 I-123）；背景是 I-122 的調查（計畫書 [`i122-live-batch-failures.md`](./i122-live-batch-failures.md)）。

## 一、目標與不做的範圍

需求（2026-10-30 使用者確認）：

* I-123（DNS 查詢逾時、IPv6 不可達）與 I-124（postgres 進入 recovery mode）**⛔ 不再追查原因**，視為網路波動或第三方維修造成的暫時性失敗；
  改做**失敗後自動重跑**，讓這類失敗自己恢復，⛔ 不必人工補。I-124 原本要保全的 postgres log 與 kernel log ⛔ 不再收集。
* 重跑的範圍（依 I-122 觀察到的失敗）：
  1. **整輪失敗的每日工作**隔一段時間自動重跑；`stock_symbol_sync` 成功之後，被它擋下的 `delisting_reconcile` 跟著重跑。
  2. **`intraday` 的批次抓取失敗**：同一輪內短暫重試。
  3. **`corporate_action_sync` 個別失敗的標的**：同一輪的預算內再試一次。
  4. **`job_runs` 的結束狀態寫不進去**（I-125）：有限次數地重試寫入，**大幅降低**停在 `running` 的機會。
     ⚠️ 剩餘限制：重試全部失敗時仍會停在 `running`，直到下次啟動回收（「3.5」）。
* **I-126 一併處理**：重跑要靠正確的狀態判斷，整輪失敗要記成 failed、前置條件不成立要分得出來。
* 重跑要有上限與截止時間：間隔 10 分鐘、每天 3 次、**整輪在盤前的截止時刻之前結束**（「3.2」）。

不做：

* ⛔ 不查 DNS、IPv6、postgres 的根因，⛔ 不改 live 主機或 Docker 的網路設定。
* ⛔ 不新增 `job_runs` 的欄位、狀態值或端點。
* ⛔ 不改 FinMind client 的請求層重試政策（網路錯誤、5xx、429、402 退避重試 3 次）；只讓最後回傳的錯誤保有 HTTP 狀態的型別（「3.1」）。
* `startRun` 只加上寫入的上限（10 秒，「3.5」）；寫不進去時（`runID` 為 0）的既有處理⛔ 不改。
* ⛔ 不讓重跑跨日：每一條重跑鏈只在當天（台北）有效。
* ⛔ 不保證 `intraday` 的兩輪⛔ 不重疊（現在就是各自獨立的 goroutine）；本計畫只限制重試增加的時間（「3.3」）。
* ⛔ 不碰 live：live 的部署設定、部署與開關由使用者執行（「3.7」）。

## 二、現況（讀碼，2026-10-30）

| 工作／路徑 | 現在失敗時怎麼處理 | I-122 看到的 |
|---|---|---|
| `stock_symbol_sync`（每日 06:30，預算 20 分鐘） | 整輪失敗即結束，**刻意不重試**（`data-pipeline.md`「為什麼不自動重試」；`twse_isin.go` 的說明），靠人工按手動同步；寫 `(0, 1)` → 落到 partial（I-126） | 10-24、10-29、10-30 DNS 逾時 |
| `delisting_reconcile`（每日 07:00，預算 5 分鐘） | 前置條件（當日最新一筆 `stock_symbol_sync` 是 success）不成立 → failed、`internal_error`（I-126）；⛔ 沒有之後再跑的機制 | 同樣三天 |
| `corporate_action_sync`（平日 06:30，預算 45 分鐘） | 分割批次或列標的失敗 → 整輪 failed（`(1, 1)`）結束；逐檔失敗只計數，**下一次輪到那個分片時**（5 個平日後）才補 | 10-22 DB recovery 讓整輪中止；每天 1～3 檔 |
| `intraday`（每 5 分鐘） | 批次抓取失敗就記失敗數，⛔ 不重試，接著用資料庫裡既有的 K 棒評估 | 31 輪 |
| 結束寫入（`finishRunStatus`） | 只寫一次，失敗只記 Error log | 4573 停在 `running` 6 天 |

* 既有的重試：只有 FinMind client 有請求層重試（`fetchMaxRetries` 3 次、退避 1／2／4 秒）；用完時回 `finmind fetch failed after 3 retries: …`，
  裡面的 5xx 是一般的文字錯誤（⛔ 沒有可判斷狀態碼的型別）。Yahoo 報價、Yahoo 配息、TWSE ISIN、TWSE 終止上市名單的 client 都⛔ 沒有重試，非 200 時同樣只回文字錯誤。
* 防重疊：`delisting_reconcile` 與 SR 分析有 single-flight（手動撞上時回 409，前端有對應的訊息）；`stock_symbol_sync`、`corporate_action_sync` 的手動入口直接
  `go` 出去，cron 與手動**可以重疊**（既有風險），前端也⛔ 沒有處理 409。
* 盤中 K 棒寫入是 `ON CONFLICT … DO UPDATE`；Yahoo 的批次端點一次回傳**當日全部**的 1 分 K。之後成功的那一輪理論上會補回前面漏掉的棒——
  ⚠️ 尚未驗證（I-122「影響」），本計畫在「八」以正式的抓取流程驗證；13:30 是最後一輪，那一輪失敗就沒有下一輪可以補。
* 啟動回收：`AbortRunning` 把殘留的 `running` 改成 `aborted`，訊息寫死「process 在此 job 完成前結束」（I-125）。
* live 的部署：環境變數要在 repo 的 `docker-compose.yml`、repo 的 `deploy.sh` 範本、live 的 `compose.yml`（repo 外，手動維護）三處都有，否則靜默失效
  （`development-workflow.md`「新增排程開關要改三個地方」）。

## 三、設計

### 3.1 暫時性錯誤的判定（共用）

新增 `market.IsTransient(err) bool`（`backend/internal/market/transient.go`），所有重跑與重試都用它決定「值不值得再試」。**只認型別、⛔ 不比對訊息文字**：

| 判定為暫時性 | 依據 |
|---|---|
| DNS 查詢逾時或暫時性失敗 | `*net.DNSError` 的 `IsTimeout` 或 `IsTemporary` |
| 連線層錯誤（拒絕、重設、網路不可達、讀寫逾時） | `*net.OpError` |
| HTTP client 逾時 | `url.Error` 的 `Timeout()` |
| 連線中途斷掉 | `io.ErrUnexpectedEOF` |
| 上游 5xx（含維修常見的 503） | 新增的 `market.HTTPStatusError`，`Code >= 500`（D3） |
| DB 連線類錯誤 | 錯誤鏈上有 `SQLState()`（pgconn 的錯誤型別有這個方法，⛔ 不必 import pgx）且屬於 class `08`、`57P01`～`57P03`、`53300` |

⛔ **不算暫時性**：4xx（含 404、429——429 是限流，縮短間隔重試只會更糟）、FinMind 的 `api_status`（402、429 等）、解析錯誤、主檔縮水防護、
`ErrEmptyStockSymbolSnapshot`、前置條件不成立、DNS 的 NXDOMAIN（`IsNotFound`），以及**工作自己的預算用完**（呼叫端先檢查自己的 `ctx.Err()`）。

`HTTPStatusError` 加在五個 client 的非 200 分支：TWSE ISIN、TWSE 終止上市名單（`delisting_reconcile` 的來源）、Yahoo 報價、Yahoo 配息、**FinMind**。
`Error()` 的文字**與現在完全相同**（log 與 `joberr.Classify` 的結果都不變）。FinMind 的請求層重試政策⛔ 不變，只是 5xx／429 那個分支改回
`HTTPStatusError`；用完重試時的外層錯誤本來就以 `%w` 包住最後一個錯誤，所以公司行動的分割批次、減資查詢遇到 5xx 時，外層的 `IsTransient` 判斷得出來。

### 3.2 層一：整輪重跑（三個每日工作）

適用 `stock_symbol_sync`、`corporate_action_sync`（只限整輪早退：分割批次、列標的失敗）、`delisting_reconcile`（D2）。

**觸發**：一輪以 **failed** 結束、原因 `IsTransient`、而且這一輪是 cron 或重跑發起的（手動觸發的失敗⛔ 不排重跑）。

**時間**：失敗結束後 `interval`（D1：10 分鐘）重跑，每個工作每天最多 `max_reruns`（D1：3 次）。

* **整輪的截止時刻** `cutoff`（預設 08:45，`JOB_RETRY_CUTOFF`，「3.7」）：重跑的**整輪**——寫開始紀錄、業務、寫結束紀錄——都要在它之前結束，
  ⛔ 不壓到 08:50 的盤前（`pre_market`）。所以每個工作的
  **最晚起跑時刻 ＝ cutoff −（業務預算）− 3 分鐘**，3 分鐘涵蓋紀錄寫入：`startRun` 上限 10 秒 ＋ 結束寫入重試最多約 133 秒（「3.5」）＋ 餘裕。
  預設下是 `corporate_action_sync` 07:57（業務預算 45 分鐘）、`stock_symbol_sync` 08:22（20 分鐘）、`delisting_reconcile` 08:37（5 分鐘）。
  重跑時刻晚於它就⛔ 不排。
  驗算：最晚在 `cutoff − B − 3 分鐘` 起跑，`startRun` ≤ 10 秒、業務 ≤ B、結束寫入 ≤ 133 秒，最晚在 `cutoff − 37 秒` 結束。
  公司行動的業務預算可由設定調整（`CORPORATE_ACTION_TIMEOUT_SEC`），最晚起跑時刻依實際的預算計算，⛔ 不寫死。
* 重跑時刻跨到隔天（台北）也⛔ 不排。

**重跑鏈的規則**：

1. **同一天、同一個工作只有一條鏈**：計數（已排幾次）與至多一個待跑的計時器。換日就重置。
   **一輪算哪一天看它的起跑時刻**（階段 B 的 review 修正 R1）：前一天起跑、今天才結束的一輪⛔ 不動今天的鏈與連帶狀態——成功⛔ 不讓今天的舊鏈失效、失敗⛔ 不排重跑（重跑時刻跨到起跑的隔天）、主檔的 success ⛔ 不算「最新一輪已成功落盤」（對帳的前置也看起跑日）。
2. **任一入口成功，舊鏈就失效**：cron、手動、重跑、連帶觸發，只要這個工作當天成功一次，就取消待跑的計時器，當天⛔ 不再重跑。
   例：06:30 失敗、06:35 手動成功 → 06:40 的重跑⛔ 不會執行（最新狀態⛔ 不會被一次舊的重跑改回 failed）。
3. **計時器到期時**先確認：還是同一天、還沒成功、還沒超過最晚起跑時刻；再取得執行所有權（D5）。取不到 → 這次重跑取消、記 Warn，**這條鏈結束**
   （正在跑的那一輪由它自己的結果決定，手動除外）。
4. **連帶重跑**（狀態都在**同一把鎖**下判斷，避免漏掉成功通知）：
   * **「主檔最新一輪已成功落盤」**——⛔ 不是「主檔今天曾成功」。任何一輪 `stock_symbol_sync` **開始時**（任一入口取得執行所有權時）設為假；
     結束紀錄以 success **寫入成功之後**才設為真；失敗或結束寫入失敗都維持假。它對應前置條件讀到的「當日最新一筆是 success」（前置條件讀的是 `job_runs`）。
     例：06:30 主檔成功（真）→ 06:55 手動同步開始（假）→ 失敗（仍是假）→ 07:00 對帳被最新那筆 failed 擋住 → ⛔ 不觸發。
   * **「主檔成功的代號」**：每次設為真時加 1。對帳記下自己**已經用掉的代號**；**同一個代號最多觸發一次對帳**——一次主檔成功最多帶動一次對帳，
     ⛔ 不會因為對帳又被擋下而反覆觸發、耗盡額度。
   * 其餘狀態：「對帳今天在等主檔」、「對帳待觸發」。
   * **對帳登記等待時重新確認**：`delisting_reconcile` 因前置條件不成立而失敗（cron 或重跑發起的；⛔ 不排自己的計時器，前置不成立⛔ 不是暫時性）時，
     在鎖內看：主檔最新一輪已成功落盤、而且代號比對帳用掉的新 → 直接設「待觸發」；否則 → 設「在等」。
     這擋住「對帳讀到主檔還在 running → 主檔成功並通知 → 對帳才登記等待」的交錯。
   * **主檔成功落盤時**：在鎖內設為真、代號加 1；對帳在等 → 改成「待觸發」。接著嘗試觸發。
   * **觸發**：在鎖內再確認一次「主檔最新一輪已成功落盤」與代號、當天對帳還沒成功、還有額度、還沒超過對帳的最晚起跑時刻，再取得對帳的執行所有權；
     **取不到（對帳正在跑或還沒釋放）→「待觸發」留著**。
   * **所有權釋放後補觸發**：每一輪 `delisting_reconcile` 釋放執行所有權時都檢查「待觸發」，有就再嘗試一次。這擋住「通知當下對帳還持有所有權，觸發被取消」的交錯。
   * 觸發成功時清掉「待觸發」與「在等」、記下用掉的代號，**計入對帳自己的每日上限**，並取消對帳待跑的計時器（若有）。
5. `Stop()` 時取消全部計時器；重跑鏈只在記憶體裡，backend 重啟後⛔ 不保留（照實寫進文件）。

**每次重跑都是一輪完整的執行**：新的一筆 `job_runs`（⛔ 不改寫前一筆）；TWSE 的兩個來源整批重抓，all-or-nothing 不變。

**記錄**：排了重跑的那一筆，`error` 後面附固定的安全文字 `; 自動重跑 n/3（HH:MM）`；用完時附 `; 自動重跑已用完（3/3）`；
因最晚起跑時刻而⛔ 不排時附 `; 自動重跑已停止（最晚起跑 HH:MM）`。`/scheduler/status` 取每個工作的最新一筆，所以等待期間看得到「失敗、幾點重跑」，成功後顯示 success。

**對「為什麼不自動重試」三個理由的回應**（文件要一起改）：
① 漏同步一天的代價——I-122 已看到它會連帶擋下終止上市對帳，代價比原先估的大；
② all-or-nothing 不變，重跑是整批重抓，⛔ 不會只拿到半個市場；
③ 「連續打同一站台」——重跑間隔 10 分鐘、一天最多 3 次、盤前截止，而且只在暫時性錯誤時才跑；I-122 的三次失敗都在 DNS 階段，請求根本沒有送到 TWSE。

### 3.3 層二：`intraday` 同一輪內重試批次

* 批次抓取失敗、原因 `IsTransient` → 等 10 秒重試，再失敗等 20 秒再試一次（每批最多 2 次）；仍失敗才計入失敗數，接著照現在的流程評估。
* **整輪的重試預算 120 秒，用 context 執行**：每一輪開始時建一個在「開始時刻 ＋ 120 秒」到期的重試 context；**重試的等待、Yahoo 節流器的等待、
  HTTP 請求與寫入 K 棒都用它**，到期就中止（不論有幾批）。所以重試**最晚在一輪開始後 120 秒結束**——⛔ 不是只檢查「要不要開始重試」。
  每一批的**第一次**抓取⛔ 不受它限制（與現在相同）；重試在寫 K 棒時被中止的話，已寫入的棒保留（`ON CONFLICT DO UPDATE`，下一輪會覆蓋）。
* ⛔ 不保證兩輪⛔ 不重疊：批次多、第一次抓取、評估與結束寫入都還要時間，這與現在相同；重試只會讓一輪最多晚約 120 秒結束重試的部分。
* **重試成功的判定**：`FetchAndStoreIntradayBatch` 回傳 `nil`，**而且**呼叫返回時重試 context 還沒到期（`ctx.Err() == nil`）。
  ⚠️ 只看回傳值不夠：它遇到逐檔寫入失敗只記 log、最後仍回傳 `nil`，所以「HTTP 成功、寫入途中預算到期」會被誤當成成功。
  context 已到期 → 這一批**保留失敗計數**（與現在的整批失敗相同，⛔ 不算重試成功）。
  ⛔ 不在這裡處理其他原因的逐檔寫入失敗——那是 I-103 的範圍（批次路徑給不出逐檔寫入失敗），本計畫⛔ 不擴大。
* 重試成功時記 Info（含重試次數），⛔ 不計入失敗。

### 3.4 層三：`corporate_action_sync` 失敗標的的第二輪

* `SyncFailure` 多一個欄位 `Transient`（在記錄失敗的當下用 `IsTransient(cause)` 判斷；⛔ 不寫進 `job_runs`，只供重試決策）。
* 第一輪跑完之後，挑出**所有失敗階段都是暫時性**的標的；剩餘預算超過 60 秒時先等 60 秒，再對它們跑一次 `SyncPerSymbolEvents`（仍在同一個 45 分鐘的預算內）。
* 合併：第二輪成功的標的從失敗清單移除；第二輪**仍失敗**（含做到一半預算用完）的記**第二輪**的失敗（階段 B 的 review 修正 R2：它反映資料現在的狀態）；第二輪沒跑到（預算用完）的保留第一輪的失敗；`symbols_failed` 與 `error` 依合併後的結果寫。
* 404 之類的永久失敗⛔ 不重試（例如 00847B，I-122）。重算是冪等的，重試⛔ 不會累積誤差。

### 3.5 層四：結束寫入的重試與回收訊息（I-125）

* `finishRunStatus`（以及 `intraday` 的 `skipped` 那條直接呼叫 `Finish` 的路徑）寫入失敗時，退避 1／2／4／8／16／32 秒重試（每次仍是 `finishRunWriteTimeout` 10 秒），
  最壞 `7 × 10 + 63 = 133` 秒；全部失敗才記 Error（帶重試次數）。這條**⛔ 不受 D4 的開關控制**（缺陷修正）。
* `startRun` 加上寫入的上限 `startRunWriteTimeout`（10 秒；`context.WithoutCancel` 加自己的 timeout，比照結束寫入）。
  現在 `stock_symbol_sync`、`delisting_reconcile` 的 `startRun` 用的是沒有期限的 `context.Background()`，DB 卡住時會無限等——有了上限，「3.2」的截止才算得出來。
  寫不進去（`runID` 為 0）時沿用各工作既有的處理（對帳中止；其他工作照跑、只是沒有紀錄）。⚠️ 這條套用到**所有**工作。
* ⚠️ **剩餘限制**：重試全部失敗時那一筆仍停在 `running`，直到下次啟動由 `AbortRunning` 回收；期間狀態頁顯示「執行中」，
  依賴它的前置條件（終止上市對帳要求當日最新一筆 `stock_symbol_sync` 是 success）也會被擋下。這條限制在 I-125 收斂時寫進 `api-reference.md`。
* `AbortRunning` 的訊息改成中性：「沒有寫入結束狀態（process 中斷，或結束狀態寫入失敗），結果未知（啟動時回收）」。
* 文件：`api-reference.md` 的 `running` 判讀規則補上「結束狀態寫不進去」這條路徑與上面的剩餘限制。

### 3.6 I-126：狀態與原因

* `stock_symbol_sync` 整輪失敗改用明確的狀態：`finishRunStatus(…, "failed", 0, 0, …)`（D6；比照 `delisting_reconcile` 的寫法），⛔ 不再落到 partial。
  ⚠️ `0/0` 的意思是「**沒有回報計數**」，⛔ 不代表已證實沒有處理任何資料。
* `delisting_reconcile` 的前置條件不成立寫成專屬的安全文字 `delisting_reconcile:stock_symbol_sync_not_ready`（`errors.Is(err, ErrStockSymbolSyncNotReady)`），
  ⛔ 不再壓成 `internal_error`。狀態仍是 failed（當天的對帳確實沒有做；連帶重跑成功後會被新的一筆蓋過）。

### 3.7 開關、設定與部署（D4）

| 設定 | 環境變數 | 預設 | 說明 |
|---|---|---|---|
| `job_retry.enabled` | `JOB_RETRY_ENABLED` | `false` | 控制層一～三；⛔ 不控制層四與 I-126 |
| `job_retry.interval_min` | `JOB_RETRY_INTERVAL_MIN` | `10` | 層一的間隔（≤ 0 時退回預設） |
| `job_retry.max_reruns` | `JOB_RETRY_MAX_RERUNS` | `3` | 層一每個工作每天的上限（≤ 0 時退回預設） |
| `job_retry.cutoff` | `JOB_RETRY_CUTOFF` | `08:45` | 層一的整輪截止時刻（台北，`HH:MM`）；格式錯誤時退回預設並記 Error。live ⛔ 不需要改；dev 驗收時調晚（「八」） |

層二、層三的秒數是程式常數。scheduler 啟動時記一行 Info：開關、間隔、上限、截止時刻與三個工作的最晚起跑時刻，供部署後確認。

**傳遞到 live 容器**（漏任何一處，開關都會靜默失效）：

| 位置 | 誰改 | 動作 |
|---|---|---|
| repo 的 `docker-compose.yml` | Claude（階段 B） | backend 的 `environment:` 加四個鍵（`${JOB_RETRY_ENABLED:-false}` 等） |
| repo 的 `docker-compose.dev.yml` | Claude（階段 B） | dev 的 backend 也加同樣四個鍵（預設關閉），dev 驗收才設得進去 |
| repo 的 `deploy.sh`（範本） | Claude（階段 B） | 加對應的 `export`（範本值是預設） |
| live 的 `/opt/stacks/scripts/stock_trading/compose.yml`（repo 外） | 使用者 | backend 的 `environment:` 加同樣四個鍵 |
| live 的 `/opt/stacks/scripts/stock_trading/deploy.sh` | 使用者 | `export JOB_RETRY_ENABLED=true`（其餘三個留預設即可） |

**部署後的確認**（使用者執行；⛔ 不印 `deploy.sh` 的行內容，只看鍵名）：

1. `docker exec stock_trading-backend-1 sh -c 'echo $JOB_RETRY_ENABLED'` 印出 `true`。
2. backend 的啟動 log 有那一行 Info：開關是開的、截止時刻 08:45、最晚起跑時刻 07:57／08:22／08:37。
3. live 的 `compose.yml` 有那四個鍵、`deploy.sh` 有 `JOB_RETRY_ENABLED`（`grep -c` 鍵名）。
4. **這一次啟動**的 Redis 狀態行（上一筆 `shutdown signal received` 之後、這次 `server starting` 之前）是 `redis connected`。
   ⚠️ 它⛔ 不是緊接在 `server starting` 之前（中間還有 `job retry config`、`scheduler started` 等）。
   ⛔ 不能是 `redis connect failed, cache disabled`：那代表這次啟動之後 Redis 整個停用，訊號⛔ 不會標 degraded、`job_runs` 可能一切正常。
   （R5，2026-11-04 追加：2026-11-02 的三次啟動都是這樣，前三項確認都通過卻沒有發現；「十二」的「觀察期」）

**回滾**：live 的 `deploy.sh` 改成 `JOB_RETRY_ENABLED=false` 再部署，確認 `echo` 印出 `false`、啟動 log 顯示關閉。層四與 I-126 要回滾就退回前一個 image。

## 四、受影響的檔案與資料流

| 檔案 | 改什麼 |
|---|---|
| `backend/internal/market/transient.go`（新） | `IsTransient`、`HTTPStatusError` |
| `backend/internal/market/twse_isin.go`、`twse_suspend_listing.go`、`yahoo_quote.go`、`yahoo_dividend.go`、`finmind.go` | 非 200 回 `HTTPStatusError`（文字不變）；`twse_isin.go` 的「不重試」說明改寫 |
| `backend/internal/market/adjuster.go` | `SyncFailure.Transient` |
| `backend/internal/scheduler/job_retry.go`（新） | 重跑鏈（計數、計時器、截止時刻、連帶重跑；可注入的時鐘、計時器與等待函式供測試） |
| `backend/internal/scheduler/scheduler.go` | 層一的掛點、兩個工作的執行所有權（D5）、層二、層三、層四、I-126 (1)、`Stop()` 取消、啟動 log |
| `backend/internal/scheduler/delisting_reconcile.go` | 層一、連帶重跑、I-126 (2) |
| `backend/internal/api/handler/scheduler.go` | 兩個手動入口改用 `TryStart…`，撞上回 409（D5） |
| `backend/internal/store/job_run_repo.go` | `AbortRunning` 的訊息 |
| `backend/internal/config/config.go`、`backend/config.yaml`、`backend/cmd/server/main.go` | `job_retry` 設定與注入 |
| `docker-compose.yml`、`docker-compose.dev.yml`、`deploy.sh`（repo 範本） | 四個環境變數的傳遞 |
| `frontend/src/routes/Scheduler.svelte` | 兩個手動按鈕遇到 409 時顯示「已有一輪在執行中」（比照對帳） |
| 各自的測試 | 見「八」 |

資料流：⛔ 沒有新的表、欄位或端點。重跑只是多幾筆 `job_runs`；`error` 多一段固定的安全文字。

## 五、狀態推導與 contract 的變化

| 項目 | 變化 | 相容性 |
|---|---|---|
| `job_runs.status` 的值域 | ⛔ 不變（仍是 `running`／`success`／`partial`／`failed`／`aborted`／`skipped`） | 前端的狀態顯示⛔ 不必改 |
| `stock_symbol_sync` 整輪失敗 | partial → **failed**，`symbols_total`／`symbols_failed` 由 `0/1` 改成 `0/0`（沒有回報計數） | 讀 status 的地方只有前置條件（要求 success，不受影響）與狀態頁 |
| `delisting_reconcile` 前置不成立的 `error` | `…:internal_error` → `…:stock_symbol_sync_not_ready` | 合法形式（本專案自己組的固定安全文字） |
| 排了重跑的那一筆 `error` | 多一段重跑的固定文字（「3.2」） | 同上 |
| `aborted` 的 `error` | 改成中性的訊息 | 同上 |
| 同一天同一個工作的筆數 | 失敗時最多多 3 筆 | `GetLatestPerJob` 取最新一筆，⛔ 不受影響 |
| `startRun` | 加 10 秒的寫入上限（所有工作） | 超過時 `runID` 為 0，沿用既有處理（「3.5」） |
| `POST /scheduler/stock-symbol-sync/run`、`/corporate-action-sync/run` | 已有一輪在跑時回 **409**（原本一律 202）；cron 撞上時只記 Warn、⛔ 不寫 `job_runs`（比照對帳） | 前端改兩個按鈕的錯誤訊息；`api-reference.md` 同步 |

## 六、決定（✅ 2026-10-30 定案：全部採建議，D5 採 (b)）

| | 選項 | 建議 |
|---|---|---|
| D1 層一的間隔、上限與截止 | (a) 10 分鐘、每天 3 次、整輪截止 08:45（可設定）、最晚起跑 ＝ 截止 − 業務預算 − 3 分鐘；(b) 其他數字 | **(a)**：整輪（含紀錄寫入）最晚在 08:44:23 結束 |
| D2 層一適用的工作 | (a) `stock_symbol_sync`、`corporate_action_sync`（**只限整輪早退**）、`delisting_reconcile`；(b) 只有前兩者加上連帶重跑 | **(a)**：10-22 的 DB recovery 正是公司行動的整輪早退；對帳自己的抓取也可能遇到 DNS 逾時 |
| D3 暫時性的範圍 | (a) 網路與 DNS、DB 連線類、HTTP 5xx（含 FinMind 的型別傳遞）；(b) 只有網路與 DB | **(a)**：第三方維修常回 503；429 與其他 4xx ⛔ 不算 |
| D4 開關 | (a) 預設關閉，live 依「3.7」的四處設定開啟；(b) 預設開啟 | **(a)**：回滾只要改環境變數；層四與 I-126 是缺陷修正，一律生效 |
| D5 執行所有權 | (a) 手動入口⛔ 不改：**接受**重跑與手動仍可能重疊（重跑開始後才進來的手動會並行）；(b) **四個入口共用執行所有權**：手動撞上回 409、cron 撞上記 Warn、重跑撞上取消 | **(b)**：兩輪 `stock_symbol_sync` 並行時，較舊的快照可能較晚寫入（與對帳的 single-flight 同一個理由）；代價是兩個手動端點的 409 與前端訊息 |
| D6 整輪失敗的計數 | (a) `0/0` ＋ 明確的 failed（比照 `delisting_reconcile`）；(b) `1/1`（比照 `corporate_action_sync`） | **(a)**：`symbols_*` 的單位是標的數；⚠️ `0/0` 只表示沒有回報計數，⛔ 不代表已證實沒有處理任何資料 |

## 七、風險與對策

| 風險 | 對策 |
|---|---|
| 重跑打壞上游（限流、維修中被連打） | 只在暫時性錯誤時重跑；層一間隔 10 分鐘、每天 3 次、盤前截止；429 ⛔ 不算暫時性；FinMind 維持既有的節流與重試 |
| 同一個工作重疊執行 | D5 (b)：四個入口共用執行所有權；`RACE=1` 跑 scheduler 套件的測試 |
| 舊的重跑把新的成功蓋回 failed | 任一入口成功就讓舊鏈失效（「3.2」規則 2） |
| 連帶重跑漏掉成功通知，或反覆觸發 | 狀態同一把鎖；旗標是「最新一輪已成功落盤」、⛔ 不是「今天曾成功」；同一個成功代號最多觸發一次；登記等待時重新確認；所有權釋放後補觸發（「3.2」規則 4） |
| `startRun` 的上限讓慢的 DB 變成「沒有紀錄」 | 只在寫入超過 10 秒時發生，沿用既有的 `runID` 0 處理；log 有 Error |
| 重跑壓到盤前或盤中 | 最晚起跑時刻 ＝ 截止 − 業務預算 − 3 分鐘；`startRun` 與結束寫入都有上限（「3.2」「3.5」） |
| `intraday` 的重試拖長一輪 | 重試用 120 秒到期的 context（涵蓋等待、節流、請求與寫入）；兩輪重疊的可能與現在相同（⛔ 不宣稱消除） |
| 重試寫到一半到期卻被當成成功 | 成功要同時滿足「回傳 `nil`」與「context 還沒到期」；到期就保留失敗計數（「3.3」） |
| 重跑掩蓋持續性的故障 | 每次失敗都留一筆 `job_runs`；用完或截止時 `error` 註明；log 記每一次重跑 |
| 誤把永久錯誤當成暫時性 | 只認型別、⛔ 不比對訊息；有上限，最壞每天多 3 輪 |
| 結束寫入重試全部失敗 | 仍停在 `running` 到下次啟動（剩餘限制，「3.5」）；文件照實寫 |
| 重啟後重跑鏈消失 | 照實寫進文件；啟動回收與狀態頁的判讀規則不變 |
| 開關沒進 live 容器 | 「3.7」的四處設定與部署後的三項確認 |
| 回滾 | 層一～三：改 live 的 `deploy.sh` 為 `false` 後重新部署並確認；層四、I-126、409：退回前一個 image（⛔ 沒有資料遷移） |

## 八、測試與驗證

* Go 單元測試（`backend/scripts/test.sh`，SQLite；重跑相關的時間一律用注入的時鐘、計時器與等待函式，⛔ 不真的等）：
  * `IsTransient`：各型別的正反案例（DNS 逾時／NXDOMAIN、`OpError`、`url.Error` 逾時、`HTTPStatusError` 503／404／429、SQLState `57P03`／`23505`、
    job 自己的 `ctx` 逾時⛔ 不算、解析錯誤⛔ 不算）。
  * `HTTPStatusError` 的 `Error()` 與現在的字串逐字相同（五個 client）；FinMind 的 5xx 重試用完之後，外層錯誤 `IsTransient` 為真、429 為假。
  * 層一：失敗 → 排在 +10 分鐘；成功 → ⛔ 不排；第 3 次之後⛔ 不再排、`error` 註明用完；**最晚起跑時刻**（三個工作各一，含可設定的截止與
    公司行動可調的預算）之後⛔ 不排、`error` 註明；跨日⛔ 不排；手動的失敗⛔ 不排；`Stop()` 取消全部。
  * 紀錄寫入的上限：`startRun` 超過 10 秒即放棄（`runID` 0）；結束寫入重試的總時間⛔ 不超過 133 秒。
  * 重跑鏈：**06:30 失敗 → 06:35 手動成功 → 06:40 的計時器⛔ 不執行**；重跑成功後當天⛔ 不再排；換日重置；
    連帶重跑（對帳等待 → 主檔成功 → 對帳執行一次、計入對帳的上限；對帳額度用完或過了最晚起跑時刻⛔ 不觸發）。
  * 連帶重跑的**時序**（以 hook 控制交錯，`RACE=1`）：
    (i) 對帳讀到主檔還在 running → 主檔成功並通知 → 對帳才登記等待 → 仍會觸發一次；
    (ii) 主檔成功通知時對帳還持有所有權 → 觸發被擋 →「待觸發」留著 → 對帳釋放所有權後補觸發一次；
    (iii) 兩者都⛔ 不會觸發兩次；
    (iv) **06:30 主檔成功 → 06:55 手動同步開始並失敗 → 07:00 對帳因前置不成立失敗** → ⛔ 不觸發（旗標已在 06:55 變假）；之後主檔再成功一次 → 觸發一次；
    (v) 同一個代號：對帳被觸發後又因前置不成立失敗（例如中間又有一輪主檔開始）→ ⛔ 不用同一個代號再觸發。
  * 執行所有權（D5 (b)）：**兩種起跑順序**——重跑先開始時，手動回 409、cron 記 Warn；手動先開始時，重跑取消且鏈結束。
    以 `RACE=1 backend/scripts/test.sh ./internal/scheduler/...` 執行（⚠️ host 的 MemAvailable 要有 850 MB 以上，見該腳本的說明）。
  * 層二：暫時性失敗一次後成功 → ⛔ 不計失敗；永久錯誤⛔ 不重試；兩次都失敗 → 計入失敗；
    **重試 context 的期限**：多批、慢的節流器與慢的 HTTP 下，重試在一輪開始後 120 秒內結束（注入的時鐘），每批的第一次抓取⛔ 不受影響；
    **HTTP 成功、DB 寫入逾時**：重試的回應成功、寫 K 棒時重試 context 到期（假的 candle repo 等到 context 結束才回錯誤）→ 那一批仍計入失敗、⛔ 不算重試成功。
  * **盤中的補回**：第一輪抓取失敗 → 下一輪的回應包含前一輪缺的棒 → 經 `FetchAndStoreIntradayBatch` 寫入後，資料庫裡有那根棒
    （回答 I-122「缺的 K 棒會不會補回」）；13:30 最後一輪失敗、當天沒有下一輪的限制照實寫。
  * 層三：暫時性失敗的標的在第二輪成功 → 從失敗移除；404 ⛔ 不重試；預算用完時保留第一輪的失敗。
  * 層四：寫入失敗 N 次後成功；全部失敗只記 log、那一筆仍是 `running`（剩餘限制的測試）；`AbortRunning` 的新訊息。
  * I-126：整輪失敗記 failed、`0/0`；前置不成立的 `error` 是專屬文字。
  * handler：兩個手動端點在執行中時回 409。
* 前端（`frontend/scripts/test.sh`）：兩個手動按鈕遇到 409 時顯示對應的訊息。
* 反向驗證：拿掉 `IsTransient` 的任一類、拿掉執行所有權、拿掉「成功讓舊鏈失效」、拿掉截止時刻、拿掉跨日檢查，對應的測試要變紅。
* `scripts/check-doc-refs.py` 問題 0。
* dev 的實測（`docker-compose.dev.yml` 的 dev project；只為驗收用的設定放在 scratchpad 的 override 檔，⛔ 不進 repo）：
  * 設定：`JOB_RETRY_ENABLED=true`、`JOB_RETRY_INTERVAL_MIN=1`、`JOB_RETRY_CUTOFF` 設成**當天晚於驗收結束的時刻**（例如 23:30——這樣任何時段都能驗，
    ⛔ 不受 08:45 的預設擋住）；`STOCK_SYMBOLS_SYNC_URLS` 指向會拒絕連線或不回應的位址（要驗執行途中的 409 時用不回應的位址加短的
    `STOCK_SYMBOLS_TIMEOUT_SEC`，讓每輪持續夠久）；`STOCK_SYMBOLS_CRON` 設在**容器啟動之後**幾分鐘（⛔ 不在 build 之前推算——build 可能要 7 分鐘以上）。
  * 看到：失敗 → 每分鐘重跑 → 3 次後用完的 `job_runs` 與 log；途中按手動同步得到 409；啟動 log 的開關與最晚起跑時刻。
  * 截止的行為由單元測試（注入的時鐘）驗；dev 只驗「開關、傳遞與實際排程」。驗完 `down`（⛔ 不帶 `-v`）。
* live（使用者部署並開啟之後）：「3.7」的三項確認；觀察 5 個交易日，看 `job_runs` 有沒有「失敗 → 重跑成功」、`intraday` 的失敗輪數有沒有下降、⛔ 沒有重疊執行。

## 九、執行順序

1. 使用者確認本計畫（含 D1～D6）。
2. **階段 A**：`IsTransient` 與 `HTTPStatusError`（五個 client）、層四（I-125）、I-126 → 測試 → review → 使用者 commit。（✅ `7a9f0cb`）
3. **階段 B**：層一～三、執行所有權與 409、前端訊息、設定與兩份 repo 範本 → 測試、`RACE=1` 與反向驗證 → dev 實測 → review → 使用者 commit。（✅ 2026-11-02 review 通過、commit `a1e6075`；dev 實測、review 修正 R1、R2、`RACE=1` 都通過：「十二」）
4. 使用者依「3.7」改 live 的兩份設定、重建 image 並部署、完成三項確認；觀察 5 個交易日。（✅ 2026-11-02 部署、三項確認通過；⚠️ 觀察 11-03 起：「十二」；觀察期的追加修正 R3～R5：「十二」的「觀察期」）
5. 收斂：歸檔（「十」）、I-123～I-126 與 I-122 一起收斂（I-122 的證據到這時才刪）。

## 十、完成後的歸檔位置

* `docs/architecture/data-pipeline.md`：「為什麼不自動重試」改寫成重跑的規則（暫時性的定義、間隔、上限、截止時刻、重跑鏈的規則、連帶重跑、開關）；
  公司行動同步的第二輪。
* `docs/api-reference.md`：`/scheduler/status` 的狀態語意（整輪失敗記 failed 與 `0/0` 的意思、`error` 的重跑文字、`aborted` 的新訊息、
  `running` 的判讀規則與**結束寫入重試全部失敗時的剩餘限制**）；兩個手動端點的 409。
* `docs/yahoo-intraday-integration.md`：同一輪內的批次重試與整輪預算，以及「之後成功的一輪會補回漏掉的棒、13:30 那輪例外」的結論；
  層二 log 的 `run_id`、`first_cause`、`cause` 與原因碼的值域（`market.TransientCause`，R4）。
* `docs/development-workflow.md`：「新增排程開關要改三個地方」補上 `JOB_RETRY_*` 這個實例（2026-11-02 部署時確實踩到：live 的 `compose.yml` 漏了四個鍵，開關靜默失效；見「十二」的「live 部署」）。
* `issue.md`：I-123、I-124 收斂時把「⛔ 不追查原因、由重跑吸收」與 I-122 的觀察數字歸到 `data-pipeline.md` 的重跑段。

## 十一、修訂紀錄

| 版本 | 日期 | 內容 |
|---|---|---|
| v1 | 2026-10-30 | 初版 |
| v2 | 2026-10-30 | 依 v1 的 review 修正：#1 層一改成每個工作的最晚起跑時刻（08:45 − 預算），撤掉「07:45 前結束」的推算；層二改成整輪 120 秒的重試預算，撤掉「⛔ 不會和下一輪重疊」的保證（「3.2」「3.3」）；#2 D5 改建議四個入口共用執行所有權，測試涵蓋兩種起跑順序與 `RACE=1`（「3.2」「六」「八」）；#3 補上重跑鏈的規則——同日單一鏈、任一入口成功讓舊鏈失效、連帶重跑計入對帳的上限（「3.2」）；#4 FinMind 的 5xx 也回 `HTTPStatusError`、請求層政策不變（「3.1」）；#5 補上 live 的四處設定、部署後的確認與回滾（「3.7」）；#6 層四的剩餘限制照實寫、列入 I-125 收斂後的文件（「一」「3.5」「十」）；#7 補回的驗證改成走正式抓取流程，保留 13:30 的限制（「八」）。D6 補「`0/0` 只表示沒有回報計數」 |
| v3 | 2026-10-30 | 依 v2 的 review 修正：#1 截止改成**整輪**的截止時刻（預設 08:45、可設定），最晚起跑 ＝ 截止 − 業務預算 − 3 分鐘（涵蓋 `startRun` 10 秒與結束寫入最多 133 秒），`startRun` 加寫入上限（「3.2」「3.5」）；#2 層二的 120 秒改用到期的 context，涵蓋等待、節流、請求與寫入（「3.3」）；#3 連帶重跑改成三個旗標同一把鎖、登記等待時重新確認、所有權釋放後補觸發，並加時序測試（「3.2」「八」）；#4 dev 驗收明列 `JOB_RETRY_ENABLED=true` 與調晚的 `JOB_RETRY_CUTOFF`，`docker-compose.dev.yml` 也加鍵（「3.7」「八」） |
| v4 | 2026-10-30 | 依 v3 的 review 修正：#1 連帶重跑的旗標改成「主檔最新一輪已成功落盤」（任一輪開始時設假、success 落盤後才設真），加「成功代號」讓同一次成功最多觸發一次對帳，補 06:55 手動失敗與同代號的時序測試（「3.2」「八」）；#2 層二的重試成功要同時滿足回傳 `nil` 與重試 context 未到期，到期就保留該批失敗計數，補「HTTP 成功、DB 寫入逾時」的測試，⛔ 不擴大處理 I-103（「3.3」「八」） |

## 十二、實作備註

### 階段 A（2026-10-30；兩輪 review 各修正 1 項，✅ review 通過、`7a9f0cb`）

改了什麼（依「3.1」「3.5」「3.6」）：

* `market.IsTransient` 與 `HTTPStatusError`（`transient.go`）；五個 client 的非 2xx 分支改回 `HTTPStatusError`，文字逐字不變。
* `startRun` 加 10 秒的寫入上限；`finishRunStatus` 退避重試（最壞 133 秒），**回傳寫入是否成功**——階段 B 判斷「主檔最新一輪已成功落盤」要用；
  重試的等待序列放在 `Scheduler.finishRetryBackoffs`（nil 時用預設），只有測試會改它。`intraday` 的 `skipped` 改走 `finishRunStatus`。
* **review 修正**：「寫入成功」必須是**確實寫進一筆存在的紀錄**。初版只看 `err == nil`，而 UPDATE 零筆在 SQL 上不是錯誤——
  `startRun` 失敗拿到 0、之後 DB 恢復時，`finishRunStatus` 會在表裡一筆都沒有的情況下回報成功，誤導階段 B 的「主檔最新一輪已成功落盤」。
  改成：`store.JobRunRepo.Finish` 一筆都沒更新到時回 `store.ErrJobRunNotFound`；`finishRunStatus` 在 `runID` 為 0 時⛔ 不送 UPDATE、回 false，
  遇到 `ErrJobRunNotFound` ⛔ 不重試、回 false。
* **第二輪 review 修正**：UPDATE 零筆⛔ 不等於紀錄不存在——mysql 的 `RowsAffected` 預設計「值有變的列」，同一秒內以相同的值重寫已完成的紀錄會得到 0。
  零筆時改成再查一次紀錄存不存在（`confirmExists`）：存在 → 成功；不存在才回 `ErrJobRunNotFound`。
* I-126：`stock_symbol_sync` 整輪失敗記 `failed`、`0/0`；對帳前置不成立記 `delisting_reconcile:stock_symbol_sync_not_ready`。
* `AbortRunning` 的訊息改成中性。
* 文件：`api-reference.md` 依「3.5」補上 `running` 的判讀規則（結束狀態寫不進去這條路徑與剩餘限制）、`aborted` 的語意，
  以及主檔整輪失敗與對帳前置不成立的新字串（這幾句描述的是階段 A 之後的現況，⛔ 不等到收斂才改）；`issue.md` 一處 `scheduler.go` 的行號引用
  改寫成不帶行號的「`scheduler.go` 的 `runIntradayJob()`」（階段 B 還會再改這個檔，帶行號會一直漂）。

驗證：

* `go vet ./...`：rc 0。`go build ./cmd/...`：通過。改到的檔 `gofmt` 乾淨。
* `go test -vet=off -count=1 ./...`：13 個套件 12 個通過；**唯一失敗**是 store 的 `TestZoneIdentityListTradingDaysReturnsDistinctDatesNewestFirst`——
  ⚠️ **既有的時間炸彈**：測試資料寫死 2026-08-14～08-18，查詢只回看「今天 − 30 天」，2026-09-13 之後必然失敗；在 HEAD（`7fd3962`）的隔離 clone 上同樣失敗。⛔ 不在本計畫修。
* ⚠️ `backend/scripts/test.sh` 在這台 host 目前的可用記憶體下（mem-guard 下修到約 460m）**一定印 `FAIL`**：`go vet` 本身會過，
  但 `go test` 內建的那一輪 vet 分析 `modernc.org/sqlite/lib` 時被 OOM 砍掉，各套件的測試仍是 `ok`。所以本階段的測試結果以 `-vet=off` 為準（`go vet` 另外跑）。
* 新增的測試：`market/transient_test.go`（判定的正反案例、五個 client 的文字與型別；FinMind 的 5xx／429 因退避常數要等約 7 秒）、
  `scheduler/job_run_write_test.go`（結束寫入的重試與每次的期限、全部失敗仍未寫入、133 秒的上界、`startRun` 的上限、I-126 的兩項）、
  `store/job_run_repo_test.go` 補回收訊息的斷言。review 修正補上：**真實 SQLite repo** 的 id 0／不存在的 id（store 與 scheduler 各一，
  後者重現「表裡 0 筆卻回報成功」）、`runID` 0 時⛔ 不送 UPDATE、紀錄不存在時⛔ 不重試；第二輪補「相同的值重寫」與 `confirmExists` 的存在／不存在。
  ⚠️ sqlite 的 `RowsAffected` 計符合條件的列、碰不到零筆變更，所以 mysql 那條路徑是直接驗 `confirmExists`；repo 層沒有 mysql 的測試（I-054）。
* 反向驗證 22 項（在隔離 clone 逐一改壞、`go test -vet=off`；對照組全綠）——第二輪的 2 項：`confirmExists` 一律回不存在、一律回存在；
  第一輪的 3 項：store 的 `Finish` ⛔ 不檢查筆數、拿掉 `runID` 0 的判斷、紀錄不存在也重試；其餘 17 項：拿掉 `IsTransient` 的各類（`HTTPStatusError`、SQLState、`OpError`、`url.Error` 逾時、
  `ErrUnexpectedEOF`）、5xx 門檻改成 ≥ 400、DNS 一律算暫時性、Yahoo 配息與 FinMind 改回一般錯誤、TWSE ISIN 的文字被改、結束寫入⛔ 不重試、
  結束寫入改用呼叫端的 ctx、`startRun` 拿掉上限、預設等待改短、主檔整輪失敗改回 `0/1`、對帳改回分類器、回收訊息改回舊文字——都讓指定的測試變紅。

### 階段 B（2026-11-02，✅ review 通過、`a1e6075`）

改了什麼（依「3.2」～「3.4」「3.7」與 D5）：

* **層一**（`scheduler/job_retry.go`，新）：重跑鏈、截止時刻、連帶重跑、啟動 log；時鐘與計時器可注入（`retryClock`），連帶觸發的那一輪由 `spawn` 另起。
  掛點：`stock_symbol_sync`、`corporate_action_sync`（只在分割批次、列標的兩個整輪早退）、`delisting_reconcile` 失敗時，寫結束紀錄**之前**呼叫
  `planRerun` 決定重跑時刻（`error` 才寫得出幾點重跑）；判斷 eligible 是「`IsTransient` ＆ 這一輪自己的 ctx 還沒到期」。
* **執行所有權（D5 (b)）**：主檔、公司行動各一個 `atomic.Bool`，比照對帳的三個方法；cron 入口取不到只記 Warn、⛔ 不寫 `job_runs`；
  手動入口 `TryStart…`，handler 取不到回 409。前端兩個按鈕遇到 409 顯示「已有一輪…在執行中」。
* **層二**（`runIntradayBatch`）：重試 context 用注入的計時器在 120 秒後取消（`budgetContext`，⛔ 不是 `context.WithTimeout`——測試才控制得了
  「寫 K 棒途中到期」）；成功要「回傳 `nil` ＆ 重試 context 未到期」。
* **層三**（`retryTransientSymbols`）：`SyncFailure.Transient` 在記失敗的當下以「ctx 未到期 ＆ `IsTransient`」判斷。
* 設定 `job_retry.*`（`config.go`、`config.yaml`、`main.go` 在 `Start()` 之前注入）；四個環境變數加到 `docker-compose.yml`、`docker-compose.dev.yml`、`deploy.sh` 範本。
* 文件（描述的是階段 B 之後的現況，⛔ 不等到收斂才改）：`data-pipeline.md` 新增「失敗後的自動重跑（`job_retry`）」、改寫「為什麼不自動重試」；
  `api-reference.md` 的 `error` 結尾文字與兩個端點的 409；`yahoo-intraday-integration.md` 的「批次失敗的同一輪重試」與補回的結論；
  `database-schema.md` 一句；`twse_isin.go` 的「不重試」說明。另把兩處因 `scheduler.go` 改動而漂掉的行號引用（`issue.md`、`todo.md`）改寫成不帶行號，
  `scripts/doc-refs-legacy.txt` 減一筆。

計畫沒寫死、實作時定下的細節（⚠️ review 時請確認）：

1. **「成功」的定義**：一輪⛔ 不是 `failed` 就算成功（success，或整輪跑完的 partial）。partial 代表整輪有跑完，整輪重跑救不了個別標的
   （公司行動的個別標的由層三處理；對帳的降級項目重跑也一樣）。
2. **計時器在釋放所有權之後才排**（`afterRelease`）：重跑時刻在失敗當下決定、`error` 照寫，計時器等這一輪釋放所有權才掛上，到期時刻⛔ 不變。
   否則結束寫入重試得久一點（最多 133 秒）時，重跑會撞上自己還沒釋放的那一輪而被取消（間隔設 1 分鐘的 dev 最容易遇到）。
3. **同一天已有待跑的重跑時又失敗**（例如公司行動設了兩個 cron 時段）：沿用已排的那一個、⛔ 不再排第二個，`error` 註明同一個時刻。
4. ~~**層三的合併**：第二輪仍失敗（含做到一半預算用完）的標的與沒跑到的一樣，保留**第一輪**的原因；第二輪的原因只進 log。~~（⛔ 不再適用：review R2 撤回，改成第二輪仍失敗的記第二輪的失敗，見下方「階段 B 的 review 修正」）
5. **重跑被取消也算一次**：排了就計入 `count`，被取消（撞上手動、超過最晚起跑、換日）⛔ 不退回。
6. **連帶觸發被擋的處置**：主檔旗標已經不成立或代號用過 → 回到「等待」，等下一次主檔成功；額度用完或過了最晚起跑 → 放棄。

驗證：

* `go vet ./...`：rc 0。`go build ./...`：通過。改到的 Go 檔 `gofmt` 乾淨。
* `go test -vet=off -count=1 ./...`：12 個套件通過，**唯一失敗**仍是 store 既有的時間炸彈（`TestZoneIdentityListTradingDaysReturnsDistinctDatesNewestFirst`，與階段 A 相同）。
* 新增的測試 38 項（`scheduler/job_retry_test.go`、`scheduler/intraday_retry_test.go`、`api/handler/scheduler_ownership_test.go`、
  `market/intraday_refill_test.go`、`market/transient_test.go` 一項），對應「八」：層一的排／跑／用完／最晚起跑（三個工作、可設定的截止、公司行動可調的預算、跨日）、
  紀錄寫入放得進 3 分鐘、成功讓舊鏈失效、換日重置、到期時已換日或已過最晚起跑、`Stop()`；所有權的兩種起跑順序（主檔）與公司行動、兩個端點的 409；
  連帶重跑的基本流程、額度與最晚起跑、時序 (i)(ii)(iv)(v)（(iii)「⛔ 不會觸發兩次」併在各條的筆數斷言裡），以及「success 沒落盤⛔ 不觸發」；
  公司行動的整輪早退重跑、自己的預算用完⛔ 不排、partial 讓舊鏈失效；層二的成功／兩次都失敗／永久錯誤與關閉／120 秒預算／寫入途中到期；
  層三的救回與 404、預算不足、第二輪途中到期、`transientOnlySymbols`、`Transient` 排除預算用完；盤中的補回（Yahoo client → fetcher → SQLite）。
  這批測試以 `-count=20` 重跑全綠。
* 前端 `frontend/scripts/test.sh`：svelte-check 0、vitest 159 項全過、build 通過；dist 檢查照設計失敗（新的 bundle 要一起 `git add`）。`scripts/check-job-names.sh` 通過。
* 反向驗證 32 項（隔離 clone、`go test -vet=off`，對照組全綠）全部變紅：成功讓舊鏈失效、最晚起跑（排的時候、到期時、連帶觸發）、跨日、每日上限（重跑、連帶觸發）、
  手動失敗也排、`Stop()`、換日重置、兩個工作的所有權、兩個端點改回一律 202、登記等待時重新確認、釋放後補觸發、主檔開始時設假、代號檢查、
  success 寫不進去也設真、對帳前置不成立⛔ 不登記等待、公司行動自己的預算用完也排、公司行動只有 success 才讓舊鏈失效、`Transient` ⛔ 不看 ctx、
  層三⛔ 不只挑暫時性／預算不足也跑／仍失敗或沒跑到也算救回、層二成功⛔ 不看預算、重試請求⛔ 不用重試預算、第一次抓取也受預算限制、永久錯誤也重試、關閉時也重試。
* ⚠️ **`RACE=1` 沒有跑**：這台 host 目前的 MemAvailable 約 600 MB（live 的 stack 在跑），mem-guard 會把上限壓到約 450m，而 race 版的
  `modernc.org/sqlite/lib` 實測要 700m（`backend/scripts/test.sh` 的說明：582m 就會被砍）；race 用的 debian 版 golang image 也不在本機。
  ⛔ 沒有為了它去停 live 的服務。並發的部分改以「狀態全在一把鎖下、取得所有權用 CAS」的設計與上面 `-count=20` 的重跑支撐，**⛔ 不等於 race detector 的保證**。
* **dev 實測**（2026-11-02，`docker-compose.dev.yml` 的 dev project；只為驗收用的設定放在 scratchpad 的 override，⛔ 不進 repo）：
  * 設定：`JOB_RETRY_ENABLED=true`、間隔 1 分鐘、上限 3、截止 23:30；主檔來源指向不回應的位址（`10.255.255.1:9`）、`STOCK_SYMBOLS_TIMEOUT_SEC=20`，
    每輪約 20 秒以 `Client.Timeout` 失敗（`url.Error` 逾時，算暫時性；job 自己的 20 分鐘預算還沒到）。
  * 啟動 log 的 `job retry config`：enabled、60 秒、3 次、截止 23:30，最晚起跑：公司行動 22:42、主檔 23:07、對帳 23:22。✅
  * `job_runs`：cron 10:40 一輪 → 10:41、10:42、10:44 各重跑一輪，4 筆都是 `failed`；前三筆的 `error` 結尾是「自動重跑 n/3（時刻）」，
    第四筆是「自動重跑已用完（3/3）」；用完後再等 90 秒⛔ 沒有第五筆。log 依序有「自動重跑已排定」（trigger 為 cron／rerun）、「自動重跑開始」、「自動重跑已用完」。✅
  * ⚠️ **執行途中手動觸發的 409 ⛔ 沒有在 dev 驗到**：`docs/todo.md` 記的 dev 帳號密碼在目前的 dev DB 登不進去（401；原記於 `issue.md` I-127，2026-11-03 已修正並收斂，取得 token 的做法見 `development-workflow.md`「dev 取得 JWT：每次用新的驗收帳號」），手動請求停在驗證那一層、
    ⛔ 沒有碰到執行所有權。使用者裁決⛔ 不補驗；409 由 `scheduler_ownership_test.go` 與反向驗證 B11、B12 涵蓋。
  * 第一次實測把主檔 cron 在 build 之前推算成「+4 分鐘」，build 花了約 7 分鐘，啟動時已經錯過、當天⛔ 不會觸發；
    第二次改成 `--no-build --no-deps` 只重建 backend、cron 設在重建之後 2 分鐘（dev 的 python-server 先停掉，騰出記憶體）。
  * 驗完 `down`（⛔ 不帶 `-v`），volume 保留；live 的容器⛔ 沒有變動（前後 `docker ps` 對照）。

### 階段 B 的 review 修正（2026-11-02，✅ R1、R2 review 通過；`RACE=1` ✅ 補跑通過；✅ 階段 B review 完成）

review 的結論：2 項要修正（都已在隔離副本重現）；`RACE=1` 仍未完成，⛔ 不能拿一般測試的重跑代替。
第二輪 review（2026-11-02）：R1、R2 的修正通過，⛔ 沒有發現新的程式缺陷；正式的 `RACE=1` 仍待補跑，階段 B ⛔ 不能完整結案。
`RACE=1` 依 T-078 的計畫（已收斂，原文見 `git show 60576e1:docs/plans/oom-mitigation.md`）在修正之後補跑。

**R1（P2）跨日完成會壓掉隔天的重跑**

* 現況：`onSuccess` 以**完成當下**的日期取鏈並設「今天已成功」。前一天 23:55 開始、隔天 00:05 成功 → 隔天的鏈被標成已成功，
  06:30 的暫時性失敗就⛔ 不再排重跑。
* 同一類的另外三處（review 只指出 `onSuccess`；使用者 2026-11-02 裁決四處一起修）：
  * `planRerun`：前一天起跑、隔天才失敗 → 重跑排進隔天的鏈、佔掉隔天的額度。照「3.2」「重跑時刻跨到隔天就⛔ 不排」，應該⛔ 不排。
  * `onStockWritten`：對帳的前置（`StockSymbolSyncSucceededToday`）要求最新一筆 success **而且起跑於今天**；跨日完成的主檔 success 對今天的前置不成立，
    旗標卻設成真 → 多觸發一次注定被擋的對帳、耗掉一次額度。
  * `onDelistingNotReady`：前一天起跑的對帳隔天才結束時，「在等」登記到隔天的狀態。
* 修正：三個工作取得所有權之後、`startRun` 之前，用重跑的時鐘記下這一輪的**起跑時刻**，傳給上面四個方法；
  **起跑那天 ≠ 今天**時，四個方法都⛔ 不動今天的狀態——`planRerun` 回既有的 `; 自動重跑已停止（最晚起跑 HH:MM）`（起跑那天的最晚起跑時刻，
  ⛔ 不新增 `error` 的固定文字）。起跑那天 ＝ 今天時行為不變。
* 測試（注入的時鐘，在假的同步裡把時鐘推過午夜）：review 的案例（23:55 開始、00:05 成功 → 06:30 的暫時性失敗仍排重跑）；
  前一天起跑、隔天失敗 → ⛔ 不排、`error` 是「已停止」、隔天的計數仍是 0；跨日完成的主檔 success → ⛔ 不觸發對帳；跨日的前置不成立 → 隔天⛔ 沒有「在等」。
* 反向驗證：四個方法各自改回用「現在」→ 對應的測試變紅。

**R2（P2）層三合併遺失第二輪的新失敗階段**

* 現況：第二輪仍失敗的標的一律保留**第一輪**的原因（「十二」實作細節 4）。review 重現：第一輪配息抓取逾時；第二輪抓取與事件寫入成功、
  還原係數重算失敗 → 紀錄只剩 `dividends_failed`，看不出事件與係數已經不同步。
* 修正（取代實作細節 4）：重試的標的裡——
  * 第二輪**有任何失敗**（含做到一半預算用完）→ 用第二輪的失敗（該檔的全部階段）取代第一輪的；
  * 第二輪處理完而且⛔ 沒有失敗 → 從失敗清單移除（不變）；
  * 第二輪**沒跑到** → 保留第一輪的失敗（不變）。
  合併後的順序沿用第一輪清單裡該檔第一次出現的位置。`symbols_failed` 仍是標的數。
* 測試：review 的案例（以假的 repo 讓重算失敗）→ 合併後是 `recompute` 的失敗、⛔ 沒有 `dividends`；
  既有的 `TestCorporateActionRetryKeepsFirstFailuresWhenBudgetRunsOut` 改成：做到一半的 2330 記第二輪的失敗、沒跑到的 2454 保留第一輪（測試改名）。
* 反向驗證：改回一律保留第一輪 → review 的案例變紅；沒跑到的也丟掉第一輪 → 預算用完的案例變紅。
* 規格同步：「3.4」的合併那句、`data-pipeline.md`「層二、層三」的同一句、`retryTransientSymbols` 的註解。

**R1 的規格同步**：「3.2」規則 1 補「一輪算哪一天看它的**起跑時刻**」；`data-pipeline.md` 的「同一天、同一個工作只有一條重跑鏈」同一句。

**驗證**：`go vet ./...`；`go test -vet=off -count=1 ./...`（store 的既有時間炸彈除外）；新測試 `-count=20`；
反向驗證在隔離 clone（`--no-hardlinks`）；`check-doc-refs.py` 問題 0；新增的行掃一次禁止標記有沒有接否定詞。之後依 T-078 的計畫（已收斂，原文見 `git show 60576e1:docs/plans/oom-mitigation.md`）跑 `RACE=1`。

實作結果（2026-11-02）：

* R1：`job_retry.go` 新增 `now()`（對 nil 安全）與 `startedBeforeToday()`；`planRerun`、`onSuccess`、`onStockWritten`、`onDelistingNotReady`
  多一個參數 `started`。三個工作在取得所有權之後、`startRun` 之前記下起跑時刻（`stock_symbol_sync` 在 `onStockStart` 之前）。
* R2：`retryTransientSymbols` 依上面的規則合併；註解同步。
* 規格同步：「3.2」規則 1、「3.4」的合併、實作細節 4（撤回）、`data-pipeline.md` 的對應兩句。
* 新測試 6 項（`job_retry_test.go`）：跨日成功⛔ 不壓掉隔天的重跑（review 的案例）、跨日失敗⛔ 不排也⛔ 不佔額度、跨日落盤的主檔 success ⛔ 不觸發對帳、
  跨日的前置不成立⛔ 不在隔天登記等待、第二輪重算失敗記 `recompute`（review 的案例）；既有的預算用完測試改名並改成「做到一半的記第二輪、沒跑到的保留第一輪」。
  測試輔助：主檔來源加 `onCall`（在一輪中途推進時鐘）、配息來源成功時可回事件、重算一律失敗的 candle stub。
* 驗證：`go vet ./...` rc 0；`go test -vet=off -count=1 ./...` 12 個套件通過、唯一失敗仍是 store 既有的時間炸彈；相關測試 `-count=20` 全綠；
  反向驗證 6 項（scratchpad 的 backend 複本）全部變紅：四個方法各自改回看「現在」、第二輪仍失敗改回保留第一輪、沒跑到的也丟掉第一輪。
* `RACE=1` ✅ 補跑通過、結果 ✅ review 通過（2026-11-02 14:28～14:29，依 T-078 的 D1（已收斂；現行做法見 [`development-workflow.md`](../development-workflow.md)「Race detector」）由使用者在 Claude 結束後執行；程式是 HEAD `389f652`）：
  * 對照組（D3）成立：在 backend 複本裡故意做出的 race 報出 `WARNING: DATA RACE` 1 次，落點就是注入的兩處；複本與 repo 只差注入。
  * `RACE=1 backend/scripts/test.sh ./internal/scheduler/...` 與 `./internal/api/handler/`：rc 0、`DATA RACE` 0、`--- FAIL` 0、⛔ 沒有被砍（`ok`，44.280s、18.494s）。
  * ⚠️ 涵蓋範圍：綠燈只代表這些測試實際產生的交錯裡沒有 race，⛔ 不等於所有交錯都驗過（原因見 [`development-workflow.md`](../development-workflow.md)「Race detector」的「綠燈的涵蓋範圍」）。
  * 判讀的證據、記憶體與時段見 `git show 60576e1:docs/plans/oom-mitigation.md` 的「十」「第二次執行」；repo 外的 log（`~/.cache/stock_trading/race-logs/20261102/`）已於 2026-11-02 T-078 收斂時刪除（使用者同意）。
* 附帶發現（⛔ 沒有改）：HEAD 的 `scheduler_test.go` 有一處多的空行，`go fmt` 會改它；不在本次範圍，已還原。

### live 部署（2026-11-02，使用者執行；Claude 唯讀確認）

* **第一次部署（container 17:30:31 啟動）**：新程式已上 live（啟動 log 有 `job retry config`，那行是階段 B 才加的），但 live 的 `compose.yml`
  ⛔ 沒有四個 `JOB_RETRY_*` 鍵（`grep -c` 各 0），container 裡的 `JOB_RETRY_ENABLED` 是空的、啟動 log 是 `enabled: false`——
  就是「3.7」說的「漏一處，開關就會靜默失效」。層四與 I-126 不受開關控制，這時已經生效。
* **補設定後重新部署**：建置在取得 token 時 DNS 逾時（`lookup auth.docker.io: i/o timeout`，解析 `FROM alpine:3.20` 時），build 失敗
  （查詢的程序與解析路徑⛔ 未確認；記進 `issue.md` I-123「之後的案例」）；稍後重跑成功。
* **第二次部署（container 17:39:35 啟動）＝現況**，「3.7」的三項確認都通過：
  1. `docker exec stock_trading-backend-1 sh -c 'echo $JOB_RETRY_ENABLED'` → `true`。
  2. 啟動 log：`enabled: true`、`interval: 600`（10 分鐘）、`max_reruns: 3`、`cutoff: 08:45`、最晚起跑 公司行動 07:57、主檔 08:22、對帳 08:37。
  3. live 的 `compose.yml` 四個鍵各 1 次；`deploy.sh` 的 `JOB_RETRY_ENABLED` 1 次——後者由使用者在自己的終端機執行 `grep -c`
     （Claude 的執行環境裡同一個指令什麼都沒印、也⛔ 沒有錯誤訊息，使用者推測是沒有讀取權限，⛔ 沒有查）。
  * container running、重啟 0 次。image 的建立時間是 16:24:10，與同一天 dev smoke 實跑的 backend build 完成時刻相同——看起來 live 的 build
    完全命中 cache、產出同一個 image，所以**建立時間⛔ 不能拿來判斷 image 新舊**；新程式的證據是第 2 項那行 log。backend 的 Go 程式在 `a1e6075` 之後⛔ 沒有變更。
  * 查詢一律唯讀：container 只看 `JOB_RETRY_ENABLED` 這一個變數；live 的兩份設定只數鍵名，⛔ 沒有印任何一行內容。
* **觀察**：11-02 的早上批次在部署之前就跑完了，5 個交易日的觀察從 **11-03 06:30** 的批次起算。看的是「八」的三件事：
  `job_runs` 有沒有「失敗 → 重跑成功」、`intraday` 的失敗輪數有沒有下降、⛔ 沒有重疊執行。觀察完才進「九」第 5 步（I-122～I-126 一起收斂）。

### 觀察期的紀錄與追加修正（2026-11-04；R3～R5 ✅ review 通過）

**觀察紀錄**（截至 11-04 10:17；來源是 `job_runs` 與 backend 的持久化 log 檔，⛔ 不是 `docker logs`）：

| 項目 | 結果 |
|---|---|
| 層二（intraday 同一輪內重試） | 11-03 救回 2 次（11:55:29、13:10:25，各重試 1 次）。第一次失敗的原因沒有記下來（R4 之前的程式只記批次範圍與次數） |
| 層一（整輪重跑）、層三（公司行動第二輪）、層四（結束寫入重試） | ⛔ 沒有 live 觸發樣本：11-03、11-04 三個每日工作都沒有 failed。11-03 公司行動的 00793B 是 HTTP 404（照設計 partial、⛔ 不重試）；11-04 成功處理的是不同分片，⛔ 不代表該檔已補回 |
| intraday 失敗輪數 | 11-02（部署前）failed 9（DNS 逾時 2、IPv6 不可達 7，都在重試範圍）、partial 41；11-03 的 55 輪、11-04 到 10:17 的 16 輪全部 success |
| 重疊執行 | 0 |
| I-125 | 只有 5137（11-02 17:00 的 `sr_analysis`）：17:00:43 收到 shutdown、17:04:33 啟動時回收，訊息是新的中性文字。`age_min` 是距今的時間，⛔ 不代表執行了 40 小時，也⛔ 不能據此判定結束寫入補償失敗。部署後⛔ 沒有新的卡住紀錄 |
| I-126 | ⛔ 沒有觸發 |
| 其他 non-success | `candle_gap_detection` 的 10-23 市場級缺漏與 2867 官方無資料：資料驗證問題，⛔ 不能判成暫時性網路故障 |

⚠️ **partial 41 → 0 ⛔ 不是重跑機制的效果**：41 輪 partial 全是訊號的判重／佇列降級，原因是 Redis 認證失敗（`NOAUTH`），
批次行情重試⛔ 不處理認證。時間線（backend 的持久化 log）：

| 時間（台北） | 事件 |
|---|---|
| 11-02 08:52～15:02 | 舊的 backend 寫 Redis 都 `NOAUTH`（`redis hset failed` 627 次、`signal evaluate degraded` 110 次）→ 訊號標 degraded → partial |
| 11-02 17:04:33、17:30:31、17:39:35 | 部署時 backend 啟動 3 次，每次都是 `redis connect failed, cache disabled`（`NOAUTH`）→ Redis 整個停用 |
| 11-02 17:39 ～ 11-03 10:58 | **backend 在 Redis 停用的狀態下執行**：訊號⛔ 不進佇列、⛔ 不標 degraded，`job_runs` 看起來一切正常（`development-workflow.md` 記載的已知限制） |
| 11-03 10:58:56 | backend 重啟，`redis connected` |
| 11-03 11:24:47 | Redis container 重建 |
| 11-03 14:27:44 | backend、python-server、python-worker 以同一份 image 重建，`redis connected`；重跑開關仍開（`JOB_RETRY_ENABLED=true`，啟動 log 照舊） |

* 使用者說明（2026-11-04）：11-03 才加上強密碼要求，並做了上表 11-03 的重啟與重建。
* ⚠️ 與 log 的差異⛔ 未查：`NOAUTH` 代表 Redis 在 11-02 08:52 就已經要求認證、而 backend 沒有通過。11-02 當時的 Redis container 已經重建，它的 log 不在了。
* 11-02 部署後的三項確認（「3.7」）都通過，卻沒有發現 Redis 停用 → R5。
* 這個限制 `development-workflow.md` 已有記載，⛔ 不另立 issue。

**觀察期的 review（2026-11-04）**：兩項 P2，經讀 log 與程式碼確認屬實。

* P2-1 觀察報告漏掉重試成功：原本只讀 `docker logs`（只涵蓋目前這個 container），11-03 14:27 重建之前的 2 次救回整段消失。
  應改用持久化 log；來源讀不到時標「資料不足」，⛔ 不把缺紀錄當成 0 次 → R3。
* P2-2 救回之後查不到原本的錯誤：重試成功時只記批次範圍與次數 → R4。

**R3 觀察工具**（`~/.cache/stock_trading/obs/`，repo 外，⛔ 不進版控）：

* `filter-retry-log.py` 改讀 backend 的持久化 log 檔（`/app/logs/backend/backend-<UTC 日期>.log`，經 `docker exec … cat`，原始內容⛔ 不落地），
  範圍是「起日前一天」到「迄日」的 UTC 日期。
* 白名單補上層二～四、連帶觸發取消、`server starting`／`shutdown signal received` 與 Redis 連線狀態的訊息，欄位補 `run_id`、`first_cause`、`cause` 等。
  ⛔ 不輸出 `error`；Redis 連線失敗只輸出封閉值域的 `redis_auth`（noauth／wrongpass／other）。
* 任一來源讀不到、有無法解析的行、或**歷史檔**結尾不完整 → 結束碼 3，`run-obs.sh` 標「資料不足」、最後 rc 3。
  只有**執行當下 UTC 日期**的那個檔可能還在寫入、允許結尾不完整（⛔ 不是查詢範圍的最後一天）。
* 另外輸出 `retry_counts.tsv`（依日期與訊息計數）、`log_sources.tsv`（每個來源的狀態），
  以及 `startups.tsv`：每次 backend 啟動與**那一次啟動區段**（上一次 shutdown 或啟動之後、這次 `server starting` 之前）的 Redis 狀態
  （connected／failed_noauth／failed_wrongpass／failed_other／disabled_no_addr／missing）。
* 驗證：對 live（唯讀）重跑 10-31～11-04，結果與手動查的相同（11-03 救回 2 次；`startups.tsv` 是 11-02 三次 `failed_noauth`、11-03 兩次 `connected`）。
  讀不到的檔、container 不存在、有無法解析的行、歷史檔結尾不完整（含「只查 11-02、11-02 的檔截斷」這個反例）都回 3，
  今天的檔結尾不完整照常回 0；啟動區段的判定涵蓋「中間隔了幾行」「Redis 那一行在窗口外」「沒有 Redis 那一行（missing）」「WRONGPASS」；
  `error` 原文⛔ 沒有出現在輸出裡。

**R4 層二的 log 補原因碼與 run_id**（Go）：

* `market` 新增 `TransientCause(err)`：封閉值域、只由型別決定（DNS 逾時、網路不可達、連線被拒、5xx …），⛔ 不含錯誤原文。
  `IsTransient` 改成同一個判定的另一個輸出，兩者⛔ 不會分歧；`IsTransient` 的判定結果⛔ 不變（既有的測試表原樣通過）。
* 層二的四種 log（重試成功、重試失敗、預算用完、最後的 `intraday batch fetch failed`）都帶 `run_id`；
  `first_cause` 是第一次失敗的原因碼，`cause` 是當次的原因碼。
* 測試：原因碼與 `IsTransient` 一致、值域封閉、原文⛔ 不外洩；重試一次成功、跨次數保留 `first_cause`、兩次都失敗、永久錯誤四種情境的 log 欄位。
  `backend/scripts/test.sh` 全部通過。
* ⚠️ 只改 log，⛔ 不改重試行為。要上 live 才有效果；建議等 5 個交易日的觀察期結束（11-09 之後）再部署，避免觀察期中途換版（待使用者決定）。

**R5 部署確認補 Redis**：「3.7」的部署後確認加第 4 項；`development-workflow.md`「部署後的確認方式」也補上同一條。

**R3～R5 的第一輪 review（2026-11-04）**：R4 未發現阻擋性缺陷；另外兩項經重現與讀 log 確認屬實，已修正：

* P2 R3 會把歷史檔的結尾截斷判成完整來源：原本用「查詢範圍的最後一天」判定檔案仍在寫入，只查 11-02 時，11-02 的檔截斷會被丟掉一筆事件、卻回 rc 0。
  → 改成只認執行當下的 UTC 日期，補上這個反例（上面的「驗證」）。完整來源中找到的 2 次救回不受影響。
* P3 R5 要求 Redis 狀態是 `server starting` 的「前一筆」：實際的健康啟動中間還隔著 `yahoo intraday enabled`、`job retry config`、`scheduler started`，
  照那個寫法會把正常啟動誤判為失敗。→ 改成核對同一次啟動區段的 Redis 狀態行；「3.7」、`development-workflow.md` 與觀察工具的提示一起改，
  工具直接輸出 `startups.tsv`，⛔ 不再靠人工比對前後筆。

### 觀察期判讀（2026-11-13；待使用者裁決收斂方式）

**資料來源**：`job_runs` 用舊機停機後的最終 dump（還原成 dev 作業 volume 的 `merge_old`，在隔離環境裡唯讀查詢）；log 用封存的舊 live 持久化 log（`~/old_vps_archive/20261112/logs/backend/`）。
R3 觀察工具另做了「封存版」（`~/.cache/stock_trading/obs/archive/`，repo 外）：只把讀 log 的方式從 `docker exec … cat` 改成讀封存檔、DB 改連 `merge_old`，判斷邏輯⛔ 不變。
範圍 10-31～11-12（台北），**14／14 個 UTC 日期的 log 來源都可用、沒有「資料不足」**，七個查詢都 rc 0。輸出在 `~/.cache/stock_trading/obs/20261113-165803-archive.Zr2Y/`。
觀察窗口是 11-03（二）～11-09（一）5 個交易日，另外列出窗口之後到舊機停機（11-10～11-12）。

| 項目 | 結果 |
|---|---|
| intraday 失敗輪數 | 部署前 11-02：failed 9、partial 41（I-123 的基準 10-23～10-30 每天 1～9 輪）。**窗口 5 天每天 55／55 success**。窗口之後：11-10 failed 1、11-11 failed 2、11-12 0 |
| 層二（同一輪內重試） | 窗口內救回 28 次（11-03 2、11-04 4、11-05 8、11-06 6、11-09 8），最終失敗 0。窗口之後救回明顯變多（11-10 22、11-11 20、11-12 9），最終失敗 3 次——每次都是兩次重試都失敗、11 檔全部 `fetch_failed`（11-10 09:10、11-11 12:25、12:55），下一輪都恢復。救回時用了 1 次重試的 64 次、2 次的 15 次。原因碼要 R4 才有，舊機沒有上 R4，所以⛔ 不知道是哪一類暫時性錯誤（v4 review：只能說**暫時性失敗變多**，⛔ 不能直接定為網路波動變多） |
| 層一（整輪重跑） | **有觸發，對象都是 `delisting_reconcile`，錯誤都是 `timeout`**：11-07（六）07:00 失敗 → 3 次重跑都失敗、額度用完；11-08 07:00 失敗 → 07:10 第 1 次重跑成功；11-10 07:00 失敗 → 07:20 第 2 次成功；11-12 07:00 失敗 → 07:10 第 1 次成功。4 天救回 3 天。紀錄的 `error`、排定、開始、用完的 log 互相對得上 |
| 層三（公司行動第二輪） | 窗口內沒有觸發。窗口之後 11-10 retried 3、recovered 3（另 1 檔 00793B 是 404，照設計⛔ 不重試）；11-11 retried 3、recovered 3 |
| 層四（結束寫入重試） | 沒有觸發 |
| 重疊執行 | 0 |
| I-125 | 只有部署前的 5137（11-02 17:00 `sr_analysis`，部署重啟時回收，訊息是新的中性文字）；部署後⛔ 沒有新的卡住紀錄 |
| I-126 | 整輪失敗都記成 `failed`、`0/0`、帶原因類別（`delisting_reconcile:timeout`）；前置條件不成立的專屬文字沒有出現 |
| Redis | 窗口內的兩次啟動（11-03 10:58、14:27）都是 `redis connected`；11-02 部署的三次是 `failed_noauth`（已知，R5） |
| 其他 non-success | `corporate_action_sync` 每週幾天 partial 1 檔（00793B、2867、00847B 的除權息來源 `internal_error`），`candle_gap_detection` partial 7 次：都是資料面的問題，⛔ 不屬於暫時性網路故障 |

**新主機（2026-11-12 17:00 起；資料到 11-13 10:40，樣本不到一天）**：`merge_live` 裡新 live 寫的 `job_runs` 全部 success（11-13 的 intraday 21／21、`delisting_reconcile` 第一次就成功），只有 `corporate_action_sync` partial 1（同上，資料面）；重疊 0。新 live 已經有 R4，之後的失敗會帶原因碼。

**判讀**：

* 重跑機制在 live 上確實運作：層一 4 次觸發救回 3 次、層二窗口內救回 28 次而且最終失敗 0、層三救回 6 檔；⛔ 沒有重疊執行，⛔ 沒有新的卡住紀錄。
* intraday 的失敗輪數從部署前每天 1～9 輪降到窗口內 0；窗口之後舊機的**暫時性失敗變多**（救回次數翻倍；舊機沒有原因碼，⛔ 分不出是網路還是其他暫時性錯誤），重試吸收了大部分，仍有 3 輪兩次重試都失敗。
* 11-07 的 `delisting_reconcile` 連 4 次 `timeout` 用完額度，當天沒有對帳；隔天第一次重跑就成功。對帳是冪等的，隔天補上。
* I-123 的 DNS／IPv6 是**舊主機**的網路環境；新主機的樣本還不到一天，⛔ 不能沿用「由重跑吸收」的結論，也⛔ 不能說新主機沒有這個問題。

**「3.7」部署後確認在新主機上的狀態**：①開關：`.env` 的 `JOB_RETRY_ENABLED=true`，I-132 的 A/B 實測與 11-13 部署前後的 `Config.Env` 比對都涵蓋；②啟動 log 的 `job retry config` 那一行：✅ 2026-11-13 使用者在 live 取回（11-13 14:35:16 那次啟動）：`enabled:true`、`interval:600`（10 分鐘）、`max_reruns:3`、`cutoff:08:45`、最晚起跑 07:57／08:22／08:37，跟設計一致；③「compose 有四個鍵、`deploy.sh` 有 `JOB_RETRY_ENABLED`」：I-132 D2 之後設計改了（開關在 `.env`，其他三個鍵在 compose 的 `environment:`），這一項改成核對 `.env` 有開關、compose 有其他三個鍵；④Redis：11-13 14:35 的部署 `redis connected` ✅。

**使用者裁決（2026-11-13，照建議）**：

* 重跑機制、I-124、I-125、I-126：觀察期判讀通過，✅ 2026-11-13 review 確認並收斂（`issue.md` 移除三筆；由來說明見 `data-pipeline.md`「程式註解裡的 I-124／I-125／I-126」）。本計畫書跟 I-123 共用，保留到 I-123 收斂。live 的觀察結果與 11-07 的殘餘已歸檔到 `data-pipeline.md`「live 的觀察」；層二的原因碼歸檔到 `yahoo-intraday-integration.md`；開關漏鍵的實例歸檔到 `development-workflow.md`。
* 11-07 `delisting_reconcile` 額度用完：記成已知殘餘，⛔ 不追查。
* **I-123：在新主機觀察 5 個交易日（11-13～11-19）**，之後與 I-122 一起收斂；本計畫書也保留到那時才刪。

**新主機觀察的做法**（11-19 收盤之後執行）：

1. **資料**：使用者在 live 用 `pg_dump` 做一份快照，連同 backend 的持久化 log（`/opt/stacks/deploy/stock_trading/logs/backend/` 裡 UTC 11-12～11-19 的檔；檔名是 UTC 日期）交到 dev 的受限目錄 `~/i131_merge/live/`；指令由 Claude 給（base64 加 sha 核對、每行 ≤ 80 字元）。dump 和每個 log 檔都要在 live 端與 dev 端各算一次 SHA-256，兩邊一致才用。dump 失敗或檔案不完整就⛔ 不交接（比照 dump 的 `.partial` 做法）。
2. **還原與工具設定**：在 dev 的隔離環境把快照還原成新的 DB（例如 `merge_live_1119`），`pg_restore` rc 不是 0 就停下。封存版工具（`~/.cache/stock_trading/obs/archive/run-obs-archive.sh`，2026-11-13 改成可設定）用三個環境變數指向新主機的資料，**⛔ 不能用預設值**（預設值是舊主機的）：
   * `OBS_PG_DB`：上面的新 DB；
   * `OBS_LOG_DIR`：交到 dev 的 log 目錄；
   * `OBS_DEPLOY`：新 live 開始用重跑機制寫正式 DB 的時刻（11-12 16:28:37+08，I-131 的比對查到新 live 的寫入從那次重啟之後才開始）。
   範圍 11-13～11-19（台北）。工具會把這三個值印進 `summary.txt`，判讀前先核對；並且會檢查 DB 的 `job_runs` 涵蓋整個範圍、每個 UTC 日期的 log 檔都讀得到而且結尾完整，任何一項不成立就是 rc 3「資料不足」。（2026-11-13 實測：預設值的結果跟第一次判讀相同；範圍超出 DB → rc 3；log 目錄不存在 → rc 2。）
3. **判讀**：intraday 的失敗輪數與層二的救回次數；層一、層三的觸發與結果；重疊執行；新的卡住紀錄；每次啟動的 Redis 狀態。
   **原因碼能分辨到哪裡**（`market.TransientCause`）：`dns_timeout`／`dns_temporary`、`net_unreachable`（ENETUNREACH）、`host_unreachable`、`conn_refused`、`conn_reset`、`net_timeout`、`http_timeout`、`http_5xx`、`unexpected_eof`、`db_connection` 等。⚠️ **`net_unreachable` ⛔ 不帶 IP family，分不出 IPv4 或 IPv6**（程式註解的「IPv6 不可達」是 I-122 當時從錯誤原文推的，log 只記原因碼）。所以判讀只能說到「網路不可達」；要確認是不是 IPv6，要另外取證（例如請專人看 container 的 IPv6 路由），⛔ 不從原因碼推論。
4. **通過、延長、另立問題的條件**（5 個交易日滿了⛔ 不等於通過）：
   * **資料不足**（工具 rc 3、任一交易日的 intraday 不是 55 輪、DB 快照沒有涵蓋 11-19 13:30 之後）→ ⛔ 不判讀，補取資料；補不到就延長。
   * **通過**（全部成立）：intraday 每個交易日的最終失敗（兩次重試都失敗）≤ 1 輪、5 天合計 ≤ 2 輪，而且⛔ 沒有連續兩輪失敗；層一用完額度的天數符合下面「層一用完額度」表的「通過」；重疊執行 0；新的卡住紀錄 0；每次啟動都是 `redis connected`。→ I-123 以「新主機的暫時性失敗由重跑吸收」收斂。
   * **延長 5 個交易日**：數字落在通過與另立問題之間（例如 5 天最終失敗 3～5 輪、出現 1 次連續兩輪失敗，或層一用完額度落在下表的「延長」）。延長只做一次，第二次還是落在這裡就照「另立問題」。
   * **另立問題**（任一成立）：5 天最終失敗 > 5 輪；同一個原因碼佔最終失敗的多數、而且分散在 3 天以上（代表持續的環境問題，不是偶發）；重疊執行 > 0；新的卡住紀錄；層一用完額度落在下表的「另立問題」；啟動時 Redis 沒連上。→ 依原因另開 issue，I-123 的舊主機部分照現有證據收斂、新主機的部分移到新 issue。
   * **層一用完額度**（「用完」＝當天 3 次重跑都失敗、紀錄是 `自動重跑已用完`；以天計，5 個交易日的觀察範圍內所有日子都算，含週末——對帳與主檔同步每天都跑）。分兩類分開計，各自只落在一格；兩類的結果取**最嚴的那一格**：

     | 天數 | `delisting_reconcile` 因 `timeout` 用完 | 其他工作（或 `delisting_reconcile` 因 `timeout` 以外的原因）用完 |
     |---|---|---|
     | 0 | 通過 | 通過 |
     | 1 | 通過（已知殘餘，比照 11-07） | 延長 |
     | 2 | 延長 | 另立問題 |
     | ≥ 3 | 另立問題 | 另立問題 |

     延長之後的第二輪觀察照同一張表重算；第二輪還是「延長」，照「另立問題」處理（上一點）。
   * 這些門檻是 2026-11-13 依舊主機的觀察訂的（窗口內每天 0 輪、窗口後最多 2 輪），判讀時照實套用，⛔ 不事後調整；要改門檻要先記下理由並經使用者確認。
   * ⚠️ **2026-11-27 使用者裁決改用新的收斂標準（取代上面的輪數門檻，新版窗口 11-23～11-27 起適用）**：
     * **理由**：系統層面的根本原因是「排程在固定時間依賴外部服務（Yahoo、TWSE、FinMind）與網路」——舊主機的 DNS 逾時、IPv6 不可達與新主機上 Yahoo 的 HTTP 500 是同一類，
       來源本來就不可靠、消不掉，要的是系統承受得住，⛔ 不糾結於網路本身。上面的輪數門檻問的是「網路夠不夠穩」；新標準問的是失敗對系統的影響能不能被克服。
       新主機第一輪（11-13～11-19）已經⛔ 沒有 DNS 逾時與 IPv6 不可達，唯一超標的是 Yahoo 的 HTTP 500（第三方），T-088 之後這類失敗會標成資料不可用、⛔ 不評估、⛔ 不誤記。
     * **新標準（全部成立就收斂）**：
       1. **看得到**：每一次失敗都留在 `job_runs`（含原因碼）、盤中的逐輪與逐檔狀態看得出哪一輪、哪一檔沒有資料；
       2. **被吸收或可補救**：暫時性失敗由自動重跑吸收；沒吸收的，有人工補救的路徑（排程頁手動觸發、盤中補抓 1 分 K），或下一次排程自然補上；
       3. **⛔ 不造成錯的資料**：失敗⛔ 不產生錯誤的交易訊號、⛔ 不把舊資料當成新的（T-088 的資料可用性、判重與輸入指紋）；
       4. 照舊必須成立的運作條件：重疊執行 0、新的卡住紀錄 0、每次啟動都是 `redis connected`。
     * 失敗的輪數與原因照實統計、寫進結論（⛔ 不再拿來當門檻）；同一個原因碼持續多天出現時照實列出，由使用者決定要不要另立問題。
     * **網路的根因**（舊主機的 DNS 逾時、IPv6 不可達）記成已知限制，⛔ 不再追查；處置方向留在 `issue.md` I-123 的「待查」，日後真的影響使用再開。
     * 依這個裁決，I-139 改在 11-27 收盤後上 live（使用者裁決），新 backend 的啟動記成新版窗口內**已知的一次啟動**（比照第二輪 11-20 14:10 的 I-137），判讀時確認它是 `redis connected`。
       ✅ 實際上版：**2026-11-27 14:08:03（台北）** 啟動（`941f11e` → `2e0bf1d`，紀錄在 I-139 計畫書第九節「上版紀錄」）。部署後 log 的 `redis connected` 1 次（15:05 之後確認）、設定契約錯誤 0 次。
       13:30 盤中結束到 15:00 收盤批次之間沒有排程，停機期間⛔ 沒有漏跑；當天盤中 55 輪在換版前就已經跑完。這次啟動在 UTC 11-27 的 log 裡，11-28 交接時要在原始 log 裡看到它，而且是 `connected`。
5. 結論寫回這裡與 `data-pipeline.md`「live 的觀察」，然後依第 4 點的結果收斂或延長（I-122 的證據到收斂時才處理）。

### 新主機觀察的判讀（2026-11-20；照第 4 點的門檻落在「延長」；✅ 使用者裁決照原門檻延長一次）

**資料**（照上面第 1～2 點；判讀前已核對）：

* 交接：live 在 2026-11-20 14:41 用 `app` 帳號匯出（`pg_dump -Fc -t public.job_runs`，只取觀察工具會查的這張表），連同 backend 的持久化 log
  `backend-2026-11-12.log`～`backend-2026-11-19.log`（UTC 日期；每個檔都比對過 container 裡原檔與副本的 SHA-256）；`app` 沒有 sudo，
  由 admin 用 `sudo install` 交到 dev 的 `~/i131_merge/live/obs1119/`（目錄 700、檔案 600）。`SHA256SUMS` 本身的 SHA-256 `5c040c6e…`，
  live、admin 交接後、dev 三處 `sha256sum -c` 都是 9 筆 OK。
* 還原：dev 作業 volume 的隔離環境（啟動前最終設定檢查通過；啟動後只掛作業 volume、沒有發布 port、host 沒有監聽、從 host 連不到 container），
  還原成 `merge_live_1119`，`pg_restore` rc 0；`job_runs` 1,532 筆、10-21 06:30～11-20 13:30（涵蓋 11-19 13:30 之後）。
* 工具：`run-obs-archive.sh 2026-11-13 2026-11-19`，`OBS_PG_DB=merge_live_1119`、`OBS_LOG_DIR` 指向交接目錄、`OBS_DEPLOY=2026-11-12 16:28:37+08`
  （`summary.txt` 印出的三個值已核對）。rc 0；DB 涵蓋範圍 ✅；log 來源 8／8 個 UTC 日期可用、無法解析 0、結尾截斷 0；backend 啟動 8 次。
  輸出在 `~/.cache/stock_trading/obs/20261120-144538-archive.p9y5/`（repo 外）。

**結果**（11-13、11-16～11-19，5 個交易日；時間是台北）：

| 項目 | 結果 |
|---|---|
| intraday | 每天 55 輪。11-13、11-16、11-17、11-19 都是 55／55 success；**11-18 failed 2**（09:15、09:45，中間隔 5 輪，⛔ 不連續），`fetch_failed:11`、各約 38 秒（兩次重試都失敗） |
| 最終失敗的原因 | 兩輪向 Yahoo 取資料，每輪 3 次嘗試（第一次與兩次重試）都收到 **HTTP 500**（原因碼 `http_5xx`；狀態碼由原始 log 核對） |
| 失敗之後的下一輪 | 09:20、09:50 的下一輪都是 `requested 11`、`stored 11`：**11 檔已恢復寫入**。逐分鐘 K 棒有沒有補齊、有沒有漏發訊號，⚠️ 仍未驗證 |
| 層二（同一輪內重試）救回 | 5 次，都是重試 1 次就成功、原因碼都是 `http_5xx`：11-17 11:20 1 次；11-18 09:10、09:40、09:55、10:00 4 次 |
| 11-18 的 5xx 時段 | 09:10～10:00 之間碰到 5xx 的有 6 輪（救回 4、最終失敗 2），之前之後都正常 |
| DNS 逾時、網路不可達（I-123 的兩種症狀） | 觀察期間層二的 log **未見** `dns_*`、`net_unreachable`。其他工作的 non-success 原因沒有逐一確認（見「其他 non-success」），⛔ 不能據此說全系統都沒有網路類失敗 |
| 層一（整輪重跑） | ⛔ 沒有觸發樣本（`rerun_chain` 0 列）；`stock_symbol_sync`、`delisting_reconcile` 每天第一次就成功；用完額度 0 天。新主機能確認的只有層二救回 5 輪 |
| 層三、層四 | ⛔ 沒有觸發 |
| 重疊執行、新的卡住紀錄 | 0、0 |
| Redis | 範圍內 8 次啟動（11-13 3 次、11-16 1 次、11-18 2 次、11-19 2 次，含 I-132、I-134～I-136 的部署）都是 `connected`（原始 log 交叉核對）。⚠️ **範圍開始時沿用的那次啟動**（11-12 16:28:37，即 `OBS_DEPLOY`）是 `redis connect failed, cache disabled`（I-132 記載的「重啟沒帶到 Redis 密碼」），停用一直到 11-13 11:21:32 重啟，所以 **11-13 09:00～11:20 的盤中輪次是在 Redis 停用下執行**：這段期間原始 log 有 59 筆 `signal generated`（09:05～11:20），⛔ 沒有任何 degraded 紀錄，訊號寫入了 DB，但當時的程式在 Redis 停用時直接跳過佇列（停用⛔ 不算故障、⛔ 不標 degraded）。11:21 的重啟在盤中，當天 intraday 仍是 55 輪。工具的 `startups.tsv` 只列範圍內的啟動，沒有收到這一次。所以「`job_runs` success」與「範圍內 8 次啟動都連上 Redis」⛔ 不足以代表整個窗口的訊號佇列都可用 |
| 其他 non-success | `corporate_action_sync` 3 天各 partial 1 檔（00847B、00793B、2867 的除權息來源 `internal_error`；這三檔在舊主機查到是 HTTP 404，這次⛔ 沒有逐檔確認）；`candle_gap_detection` 5 次 partial（`verification_unavailable` 1～2 筆；核對端點的連線或 HTTP 錯誤也會造成，**原因未確認**） |

* 觀察期間的部署都在收盤之後（14:05 之後），⛔ 沒有影響 intraday 的輪數。
* 每天 09:00 那一輪都是 `requested 11`、`stored 0`（5／5 天）：開盤第一輪還沒有新的分 K，抓取成功但沒有寫入。⛔ 不是失敗，`job_runs` 也是 success；列在這裡供 T-088 參考。

**套用第 4 點的門檻**（照實套用，⛔ 不事後調整）：

| 條件 | 結果 |
|---|---|
| 資料不足 | ⛔ 不成立（上面「資料」都通過） |
| 通過：intraday 每個交易日最終失敗 ≤ 1 輪 | ❌ 11-18 是 2 輪 |
| 通過：5 天合計 ≤ 2 輪、沒有連續兩輪 | ✅ 合計 2 輪、⛔ 沒有連續 |
| 通過：層一用完額度、重疊、卡住、Redis | ✅ 0 天、0、0、範圍內的啟動 8／8 connected（範圍開始時沿用的 11-12 那次停用，見上表「Redis」，原因已知、I-132 處理） |
| 另立問題：5 天合計 > 5 輪 | ⛔ 不成立 |
| 另立問題：同一個原因碼佔最終失敗的多數、而且分散在 3 天以上 | ⛔ 不成立（`http_5xx` 佔 2／2，但只在 11-18 一天） |
| 另立問題：重疊、卡住、層一用完額度、Redis 沒連上 | ⛔ 不成立 |

→ 只差「每個交易日 ≤ 1 輪」一項，落在「**延長 5 個交易日**」。

**是否延長的討論**（2026-11-20；✅ 已裁決，見本節最後）：

* **關注的點**：
  1. **失敗的種類跟 I-123 不同**：I-123 是容器對外連線的問題（DNS 查詢逾時、網路不可達）。新主機上這兩種是 0 次；
     11-18 的失敗是 HTTP 500，代表連線已經建立、是 Yahoo 那一端回錯誤。
  2. **門檻⛔ 不分原因**：第 4 點的門檻是用「暫時性失敗是否由重跑吸收」來判，最終失敗不論原因碼一律計入。
     如果因為原因不同就不計，等於事後改門檻——照第 4 點，要先記下理由並經使用者確認。
  3. **是單一時段的事件**：5xx 集中在 11-18 09:10～10:00；重試吸收了 6 輪裡的 4 輪，失敗的兩輪下一輪就恢復。其他 4 天只有 11-17 一次 5xx，重試 1 次就救回。
  4. **新主機缺少的樣本**：層一、層三、層四在新主機都沒有觸發樣本。這不影響門檻（沒有觸發就不會用完額度），但新主機上「整輪重跑能救回」只能沿用舊主機的觀察。
  5. **影響**：兩輪（各 5 分鐘）沒有取得新的盤中資料，那兩輪仍以 DB 既有的 K 棒評估。下一輪 11 檔都已恢復寫入（09:20、09:50 `stored 11`）；逐分鐘 K 棒有沒有補齊、訊號有沒有遺漏，⛔ 沒有驗證（同 I-122「影響」的未驗證項目）。抓取失敗時仍用舊 K 棒評估、沒有訊號時也⛔ 沒有逐檔記下狀態（容易被解讀為「未觸發」），這一層區分另立 `todo.md` T-088。
  6. **延長的成本與資料期限**：再等 5 個交易日（11-20～11-26），I-122、I-123 與本計畫書的收斂也跟著延後；作業 volume 與 `merge_live_1119` 繼續保留。
     新 live 的 log 保留 14 天、`job_runs` 保留約 31 天，11-27 08:00 之後交接時（見下方「第二輪觀察」），延長範圍需要的資料都還在。
* **可選的做法**：
  * **A. 照規則延長 5 個交易日（11-20～11-26）**：做法同上面第 1～3 點（交接 `job_runs` 與 UTC 11-19～11-26 的 log），門檻照第 4 點原樣重算；
    第二輪仍落在「延長」就照「另立問題」處理。
  * **B. 修改門檻後重新判定**：例如把上游伺服器錯誤（`http_5xx`）從「最終失敗」的計數裡分開，另外設上限或只記錄。
    要先寫下理由，而且新規則要對所有原因碼一致、⛔ 不能只為了讓這次通過；改了之後這次的結果照新規則重算。
* **判斷要不要延長的標準**（裁決時依序看）：
  1. **失敗是否在 I-123 的範圍內**：I-123 收斂要回答的是「新主機的對外連線問題是否由重跑吸收」。如果認定 `http_5xx` 不屬於連線問題，
     就要用 B 明訂分類規則；如果認定所有暫時性失敗都要算，就照 A。
  2. **延長能不能帶來新資訊**：延長的 5 天如果還是沒有 DNS／網路不可達，結論跟現在相同；但 5xx 如果在別的日子再出現，就能看出是不是持續的上游問題
     （「同一個原因碼分散在 3 天以上」才會觸發另立問題）。
  3. **門檻的一致性**：門檻是 2026-11-13 事先定的；選 B 要能說明為什麼當初沒有分原因、現在要分，⛔ 不能以「這次只差一點」當理由。
  4. **風險與成本**：延長只多等 5 個交易日、資料都還在保留期內；改門檻則會讓之後的觀察（例如第二輪或其他 issue）沿用新的分類規則。

**使用者裁決（2026-11-20）**：採 **A，照原門檻延長一次**（review 也建議照原門檻；這次的判讀依據是「275 輪中 273 輪成功、兩輪都在 11-18、⛔ 不相連，
5 天合計仍在上限內，觸發延期的是單日 2 輪超過每日 1 輪」）。門檻⛔ 不修改。

**第二輪觀察**（範圍 2026-11-20～11-26 的 5 個交易日；做法同第 1～3 點，門檻照第 4 點原樣重算；仍落在「延長」就照「另立問題」）：

* **交接時間：2026-11-27 08:00（台北）之後**。⛔ 不在 11-26 收盤後就取：那樣會漏掉 11-26 晚間的排程與可能的重啟，而且 UTC 11-26 的 log 檔
  （涵蓋台北 11-26 08:00～11-27 08:00）要到 11-27 08:00 才寫完。
* 交接內容：`job_runs` 快照（同樣只取這張表）與 backend log `backend-2026-11-19.log`～`backend-2026-11-26.log`（UTC 日期）。
  `OBS_DEPLOY` 照舊；工具範圍 `2026-11-20 2026-11-26`。
* **Redis 要另外查原始 log**：工具的 `startups.tsv` 只收範圍內、走到 `server starting` 的啟動。I-132 之後 Redis 連不上時 backend 會
  `redis connect failed after retries`、在 `server starting` 之前就以非 0 結束，這種啟動⛔ 不會出現在 `startups.tsv`。第二輪要在交接的 log 裡
  另外計數 `redis connect failed`（含 `after retries` 與舊的 `cache disabled`），並列出**範圍開始時沿用的那次啟動**（11-19 14:22:38，已知是 `connected`）。
  第一輪已用原始 log 交叉核對：範圍內 8 次都是 `connected`。
* 範圍內已知的一次啟動：2026-11-20 14:10（I-137 上 live，收盤之後）。
* ⚠️ **第二輪會被 T-088 的換版截斷**（使用者 2026-11-20 裁決，見 `plans/t088-i103-intraday-data-availability.md` 第九節的 C）：
  T-088 會改變 `job_runs` 的計數口徑與盤中評估的行為，所以換版前先照上面的做法封存（`job_runs` 快照與 UTC 11-19 到換版當天的 log）、記下切換時間；
  切換前那一段照原口徑判讀並記錄（⛔ 不足 5 個交易日、⛔ 不能據此通過，但觸發「另立問題」就照另立問題處理）；
  **從換版後第一個排定交易日起另取完整 5 個交易日當延長那一輪**（⛔ 不以第一筆實際 intraday 起算；首日整天漏跑就照資料不足處理），門檻照原樣、標明採新版計數口徑；`store_failed` 造成的 failed 另外列出但⛔ 不扣除；等鎖逾時的 `skipped` 計入最終失敗（從嚴）、每天仍要 55 輪排定紀錄；重疊只看實際執行的輪次（納入手動補抓時用 `intraday_rounds` 的持鎖區間，⛔ 不用它的 `job_runs` 起訖）；逐輪證據缺失時的資料不足、新版封存查詢與它的驗收案例（判讀前先跑過、結果記在這裡）見 T-088 計畫書第九節。**新版查詢（`OBS_QUERY_SET=v2`）2026-11-20 已實作並通過驗收**：「一輪執行中、另一輪等鎖逾時」新版報重疊 0、最終失敗 1（舊查詢報重疊 1、failed 0），細節與檔案指紋在 T-088 計畫書第九節第 6 點；新版窗口的交接要多帶 `intraday_rounds`、`intraday_symbol_runs` 兩張表。
  **以 11-26 台北日終（11-27 00:00）判定**：換版在那之後（含 11-27 交接之後才換），舊版完整覆蓋原窗口，照上面原本的安排在 11-27 交接、判讀；換版在那之前（含 11-26 收盤後到午夜），就照 T-088 計畫書第九節分段，切版證據記三件事：舊版資料截止、新 backend 啟動、新版第一筆 intraday 的 `run_id`。
  **新版窗口的預定交易日**（2026-11-21 依 TWSE 2026 年開休市日期定下、在看到新版窗口資料之前）：T-088 照計畫 11-21（週六）切版時，是 **11-23（一）～11-27（五）**，五天都是交易日；實際切版時間有變，就從切版後第一個預定交易日重算。判讀器依這份清單逐日核對，每個預定交易日要恰好 55 輪（0 輪、少於或多於 55 輪都是資料不足）；窗口中遇到休市日的處理見 `plans/i139-trading-calendar-scheduler.md` 的 D5。交接比照原安排，在窗口最後一天的次日 08:00 之後（11-28 08:00 之後），交接要多帶的兩張表見 T-088 計畫書第九節。
  ✅ **切版證據**（2026-11-21）：① 舊版資料截止：`job_runs` 最大 id `6078`（11-21 07:00 `delisting_reconcile`）、共 1541 筆，dump 前後一致；舊版最後一筆 intraday 是 id `6069`（11-20 13:30）。② 新 backend 啟動 2026-11-21 15:21:59（台北）。③ 新版第一筆 intraday 的 `run_id`：`6085`（2026-11-23 09:00:00 台北，`success`；2026-11-24 10:17 左右 live 唯讀查詢，`intraday_rounds` 最小 `run_id` 也是 `6085`、當時共 71 列＝11-23 的 55 輪加 11-24 09:00～10:15 的 16 輪，兩邊一致）。換版前那一段的封存在 `~/i131_merge/live/obs1121/`（`job_runs` dump 32,398 bytes＋UTC 11-19～11-21 三個 log），`SHA256SUMS` 的雜湊 `8737224ae96d…`，live 端、admin 搬檔後與 dev 端三次核對一致；UTC 11-21 的 log 只複製到 15:15，換版前最後幾分鐘與換版後的內容留給新版窗口的交接。換版前那一段只有 11-20 一個交易日，照第九節的 C 用舊口徑判讀並記錄（⛔ 不能據此通過）。T-088 的上版紀錄見 T-088 計畫書第九節第 7 點。
  ✅ 逐日核對與恰好 55 輪檢查已實作並驗收（2026-11-21）：判讀器讀預定交易日清單（`OBS_V2_EXPECTED_DAYS`，`~/.cache/stock_trading/obs/archive/expected_days_i123_v2.txt`，內容 11-23～11-27，已向 TWSE `holidaySchedule` 端點核對 2026 年 11 月沒有休市日），逐一檢查清單上的每一天；沒給清單或清單不合格（格式、重複、空的）結束碼 2，執行腳本在跑查詢之前另外檢查清單上每一天都是範圍內的平日；不在清單上的日期另外列出、⛔ 不計入輪數與最終失敗。驗收 `accept_v2.sh` 39 項全部符合，新增的案例：整天零筆、全空、只剩一天 55 輪、恰好 55 輪（對照）、56 輪、不在清單上的日期、清單輸入、執行腳本的清單檢查；換回修改前的判讀器跑同一份驗收，整天零筆、全空、只剩一天 55 輪三個案例都失敗（重現了缺天漏檢），56 輪照樣抓得到（原本就是 `!= 55`）。v1 的查詢與輸出路徑⛔ 沒有改（新增的部分都在 `OBS_QUERY_SET=v2` 的分支裡）。檔案指紋（SHA-256 前 12 碼）：`run-obs-archive.sh` `fb32980a4789`、`queries_v2.tsv` `f601d260afdd`（未改）、`v2_judge.py` `589ac35e327a`、`accept_v2.sh` `4e5f47f1cbff`、`expected_days_i123_v2.txt` `d459d4cc94b5`；修改前的檔備份為 `*.pre-expected-20261121`。判讀時要帶 `OBS_QUERY_SET=v2 OBS_V2_EXPECTED_DAYS=` 指向這份清單；實際切版時間有變，就另存一份新清單（⛔ 不改這份）。
  ✅ **窗口中遇到休市日**（I-139 計畫書 D5 第 3～5 點，2026-11-21 實作並驗收，在看到新版窗口資料之前）：確認全日休市的日子寫進確認休市清單 `OBS_V2_CLOSED_DAYS`（每行「日期 交易所公告的出處」），另列、⛔ 不套 55 輪、⛔ 不計入最終失敗；預定交易日扣掉確認休市之後要剛好 5 天（`OBS_V2_WINDOW_DAYS`），所以要另存一份預定交易日清單補上順延的交易日；⛔ 不在確認休市清單上的預定交易日出現 `market_closed` → 資料不足。現行的檔案指紋見 I-139 計畫書第十節。

### 新版窗口的判讀（2026-11-30；照第 4 點的 2026-11-27 新收斂標準：四項都成立，⚠️ 待使用者裁決收斂）

**輸入**

* 交接：原定 11-28 08:45 之後，實際在 **2026-11-30 15:31** 做（I-141 上版之後、16:00 排程之前）。交接腳本的日期範圍都是固定的（1 分 K 11-14～11-27、signals 11-10～11-27、log UTC 11-21～11-27），延後⛔ 不影響內容；
  腳本與 11-25 review 的版本相同（sha256 `cb15719e…`）。`SHA256SUMS` 的雜湊 `64ebea992cf8…`，live 端、admin 搬檔後與 dev 端三次核對一致（14 個檔）；dev 的位置 `~/i131_merge/live/obs1128/`。
* 截止：`job_runs` 最大 id `6475`（11-30 15:02:00 `sr_zone_verify`）、共 1406 筆，匯出前後一致。dump 裡 11-23～11-27 與 11-30 的盤中都是每天 55 輪。
* 還原：dev 的隔離 postgres（作業 volume、沒有發布 port），`merge_live_1128` 給本判讀、`i140_src` 給 I-140；兩邊的 cutoff 與每日輪數都跟 live 相同。
* 工具：`run-obs-archive.sh` `b54ea8686398`、`queries_v2.tsv` `f160fbbc316d`、`v2_judge.py` `16d2575cfc39`、`accept_v2.sh` `b96c45859824`（跟 I-139 計畫書第十節的現行指紋相同），判讀前先跑 `accept_v2.sh` 通過；
  `OBS_QUERY_SET=v2`、`OBS_DEPLOY=2026-11-21 15:21:59+08`（T-088 換版）、範圍 `2026-11-23 2026-11-27`、預定交易日清單 `expected_days_i123_v2.txt`（`d459d4cc94b5`，11-23～11-27）。工具 rc 0、**資料足夠**，log 來源 UTC 11-22～11-27 六個日期都可用。

**工具的結果**

* 每個預定交易日都排定 55 輪；最終失敗合計 **1 輪**（11-26 10:25，`run_id` 6300），連續兩輪最終失敗 0 次；重疊 0 次；對帳不完整 0 輪、不一致 0 輪。
* `stuck_or_aborted` 0 列（⛔ 沒有新的卡住紀錄）；`rerun_chain` 0 列（三個每日工作都沒有整輪失敗，⛔ 不需要自動重跑）。
* 非 success 的每日工作：`corporate_action_sync` 3 天 `partial`、各 1 檔（11-24 `00793B`、11-26 `2867`、11-27 `00847B`，都是 `dividends_failed … internal_error`）；
  `candle_gap_detection` 5 天都是 `partial`、`verification_unavailable: 1 筆驗不了`（log 是 `2867` 的 TWSE 月資料「沒有符合條件的資料」）。

**照新標準判讀**

1. **看得到** ✅：每一筆失敗都留在 `job_runs`、帶原因碼。盤中那一輪是 `fetch_failed:11`，log 是層二的同輪重試 2 次都是 `http_5xx`（Yahoo）後放棄；逐輪存證的 11 檔都標成抓取失敗；公司行動與缺漏偵測都標出是哪一檔。
2. **被吸收或可補救** ✅：11-26 10:25 那一輪之後，10:30 那一輪就成功了，10:20～10:25 的 1 分 K 由後面的輪次補上（還原的 1 分 K 在那幾分鐘的根數跟前後相同）。
   公司行動每天失敗的是不同的檔，下一次輪到那一片時會再跑，也可以手動補；`2867` 是已下市的股票，失敗本來就會出現（見下面）。
3. **⛔ 不造成錯的資料** ✅：失敗的那一輪⛔ 沒有寫入訊號（11-26 的 signals 在 10:20 有 4 筆、10:30 有 8 筆，10:25 是 0 筆），沒有拿舊資料當成新的；`partial` 的每日工作也只是少了那一檔。
4. **運作條件** ✅：重疊執行 0、新的卡住紀錄 0。啟動：範圍開始時沿用的是 11-21 15:22:00（T-088 換版）、範圍內只有 11-27 14:08:04（I-139 上版，已知），兩次都是 `redis connected`；
   7 個交接 log 的原始內容裡 `redis connect failed`（含 `after retries` 與舊的 `cache disabled`）都是 0 次。

**同一個原因碼持續多天出現（照實列出，由使用者決定要不要另立問題）**

* `candle_gap_detection` 的 `verification_unavailable: 1 筆驗不了`：11-16 起每個交易日都有（再之前是 `timeout`），對象是 `2867`。`2867` 已下市（見 `issue.md` I-113：`evaluation_universe` 還把它列成 `active`），
  所以缺漏偵測每天都會去驗它、每天都驗不到。它⛔ 不會造成錯的資料，但讓這個排程天天顯示 `partial`。11-26 `corporate_action_sync` 失敗的也是 `2867`。
* 其他的原因碼⛔ 沒有連續出現（盤中失敗只有 1 輪；公司行動每天失敗的是不同的檔）。

**結論**：新版窗口照新收斂標準四項都成立，建議 I-123 收斂。⚠️ 待使用者裁決；裁決收斂後照第 5 點把結論寫進 `data-pipeline.md`「live 的觀察」，再從 `issue.md` 移除，並處理 I-122 的證據。
本次判讀的輸出目錄在 `~/.cache/stock_trading/obs/20261130-153411-archive.Mn0c/`。

### 主機搬遷（2026-11-12；只記錄事實，影響在觀察期判讀時一併裁決）

**這次實際驗證過的**（2026-11-12～13）：

* 舊 backend 最後一次寫 log 是 11-12 15:56（台北）。依據：舊機上 `backend-2026-11-12.log` 的修改時間。
* 觀察用的資料都搬到了新機，並且跟舊機產生的 sha256 清單核對全部 OK，既有檔案也已設成唯讀（`obs/` 除外，因為工具要寫輸出）：
  * R3 觀察工具和歷次輸出：`~/.cache/stock_trading/obs/`，路徑跟舊機相同。
  * 舊 live 的 log（10-30～11-12）：`~/old_vps_archive/20261112/logs/`。⚠️ 刻意⛔ 不放進新 live 的 `./logs/backend`，因為新 backend 的 14 天輪替會把它們刪掉。
  * 兩份舊 DB 的 dump：位置、時間和 SHA-256 見 `issue.md` I-122「主機搬遷」。

**沿用既有紀錄、使用者說明或推論的，這次⛔ 沒有驗證**：

* 搬遷日 11-12 是使用者說明的。「5 個交易日的觀察窗口（11-03～11-09）全部發生在舊機」是由搬遷日和上面的 log 時間推出來的。
* ~~「R4 ⛔ 沒有在舊機上線」沿用「觀察期」那一段的紀錄，這次⛔ 沒有核對舊機的 image。~~ ✅ **2026-11-13 已用封存的 log 核對**：舊 live 的 backend 在 11-02 部署之後只啟動過 5 次（11-02 17:04／17:30／17:39，11-03 10:58／14:27；依 `database connected` 那一行），最後一次是 11-03 14:27:44。R4（`a905c94`）和 I-129 的 commit A～E 都是 11-04 之後才有的，所以舊機⛔ 不可能跑過它們。觀察窗口 11-03～11-09 的行為⛔ 沒有混進 R4 或 I-129。R4 和 I-129 是 11-12 搬到新機時才第一次上 live（新 live 的 build 目錄是 `abdc24d`）。
* 「兩份 dump 都涵蓋觀察窗口的 `job_runs`」是依 dump 的產生時間推論的，⛔ 還沒有還原出來查。判讀前要先查過。

**判讀時的改變**：

* R3 工具用 `docker exec … cat` 讀 log，但舊的 container 已經移除了。判讀時改讀封存目錄的檔案。工具在 repo 外，判讀時再調整。
* `job_runs` 改成從**舊機的最終 dump** 查：它已還原成 dev 作業 volume 裡的 `merge_old`，查法見 `development-workflow.md`「在 dev 查 live 的真實資料：作業專用 volume」。⛔ 不用新 live 的 DB：2026-11-13 的全表比對確認新 live 是用最終 dump 還原的、⛔ 沒有缺口（紀錄見 `development-workflow.md`「2026-11-12 搬遷的比對紀錄」；原本以為新 DB 缺 11-11 15:42 之後的資料，是錯的），但新 live 的保留期清理會逐日刪掉最舊的 `job_runs`（11-13 已刪到 10-13），觀察窗口遲早會被刪到。

**待判讀時裁決**：

* I-123 的 DNS 逾時和 IPv6 不可達，是**舊機的網路環境**。「由重跑吸收」的結論能不能沿用到新機、要不要在新機上另外觀察，判讀時一併決定。
* 新機 live 的重跑設定（2026-11-13 使用者依 Claude 給的唯讀 docker 指令取回）：`JOB_RETRY_ENABLED=true`、間隔 10 分鐘、最多 3 次、截止 08:45，跟舊機相同。最近一次啟動（11-12 16:28:37）的 `job retry config` 是 `enabled:true`。
  「3.7」的四項部署後確認（含 R5 的 Redis）⛔ 還沒有在新機上逐項記錄。live 由專人處理，確認要請專人執行。
