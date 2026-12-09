# I-142 計畫書 v1.3：`daily_close` 跳過沒有當日日 K 的標的、訊號判重改成「時間窗查詢＋兩位小數價位」

> 狀態：**已實作、review 通過，2026-12-04 15:16 上 live（`199cd5e`，第九節）；6.3 的上版後驗收 2026-12-09 全部通過（9.5）**；收斂延後：使用者 2026-12-09 裁決等 T-098 驗收完、上線前一起收斂（避免 `init` 與 `t098` 的文件異動過大、不方便合併）。v1.3（2026-12-04，併入 v1.2 複審的 P2×2、P3×1），2026-12-04 複審通過、可進實作；複審附帶的 P3×3 已併入（手動入口的未落盤紀錄、`lookup_failed` 從逐檔 log 計數、重播測試清單）。v1.0 的方向 review 確認適切；v1.1、v1.2 複審確認 A＋B＋C 的範圍維持。對應：`docs/issue.md` I-142。
> 來源：使用者 2026-12-04 裁決範圍 A＋B＋C 一次做完（「B 也一次做好不要再等」）；A 跳過的標的⛔ 不補評估（留給隔天 `pre_market`）；`daily_close` 維持 `success`、在 `error` 帶出跳過的檔。

## 一、目標與不做的範圍

**目標**

* **A**：15:00 `daily_close` 抓完日 K 之後，先確認該檔最新的 1d K 棒是**今天**的；不是就⛔ 不評估訊號（⛔ 不補評估，那根 K 棒由隔天 08:52 的 `pre_market` 評估）。
* **B**：A 規則的訊號判重改成——
  1. **價位用兩位小數**：身分鍵（DB 判重與保留鎖共用的 `signalIdentityKey`）的價位從 1e-6 改成兩位小數，跟 `signals` 存的精度相同；
     而且**寫入前就由程式把 `support`／`resistance` 定成這個兩位小數**，DB 存到的值就是身分鍵用的值（⛔ 不再交給 DB 的捨入）。
  2. **用時間窗查，⛔ 不用「最近 20 筆」**：DB 判重直接查同一檔、同類型、同方向、`ts` 落在（候選 `ts` − 15 分鐘, 候選 `ts`］的列，再比身分鍵。
     同一根 K 棒（`ts` 相同）不論隔多久送出都會被擋下——日 K 的「同一檔、同一根 K 棒、同一個身分」就是這條規則在日 K 上的結果；盤中 1 分 K 照舊是 15 分鐘的窗。
* **C**：每一檔的決策看得見：log 逐檔記 `daily close candle check`（`symbol`、當輪實際讀到的最新 K 棒日期、`evaluate` 是否評估、原因）；跳過的標的 `job_runs` 維持 `success`，`error` 帶 `stale_candle:N (檔號,…)`。**讀 K 棒的查詢失敗⛔ 不算跳過**，走既有的失敗路徑（v1.1，review P2-1）。

**不做的範圍**

* ⛔ 不改 I-140 的 B 規則（盤中 1 分 K 的 SUPPORT_BOUNCE、`intradayBounceKey`、`shouldSuppressIntradayBounce`）；production 仍是 A，要不要改用 B 仍等 `todo.md` T-091。
* ⛔ 不改訊號的觸發條件、⛔ 不改 `pre_market`／`intraday` 的評估對象。
* ⛔ 不補評估 A 跳過的標的（使用者裁決 1(a)）。
* ⛔ 不加 migration、⛔ 不動既有資料（`idx_signals_symbol_ts (symbol, ts DESC)` 已涵蓋新查詢）。
* ⛔ 不把籌碼（`chip_signal`、`strength`）放進身分：同一根 K 棒隔天早上帶了新籌碼的版本也會被擋下（第五節風險 4）。

## 二、現況與證據（2026-12-04 live 唯讀）

* 自 11-01 起的日 K 訊號 56 筆（12-02 之後有 `timeframe = '1d'` 的 3 筆，之前 `timeframe` 是 NULL、`ts` 是 00:00 的 53 筆）；**同一檔、同一根日 K、同類型、同方向被送出不只一次的有 19 次**：

| 先送的時刻 → 後送的時刻 | 相隔 | 次數 | 原因 | 誰擋得住 |
|---|---|---|---|---|
| 08:5x → 15:0x | 同一天 | 9 | 15:00 時上游還沒有當天的 K 棒，`daily_close` 拿前一天的 K 棒再評估一次 | A（B 也擋得住） |
| 15:0x → 08:5x | 隔天 | 9 | `daily_close` 用當天的 K 棒送過，隔天 `pre_market` 評估的是同一根 | **只有 B** |
| 15:0x → 08:5x | 隔 3 天（週五 → 週一） | 1 | 同上，跨週末 | **只有 B** |

* 判重沒擋下的兩個原因（`issue.md` I-142「原因」）：身分鍵的價位是六位小數、DB 讀回只有兩位（BREAKDOWN／SUPPORT_BOUNCE／BREAKOUT 都比不到）；
  DB 判重只看同一檔最近 20 筆（依 `ts`），盤中訊號一多，前一天的那筆就被擠出去（VOLUME_SPIKE 不帶價位，也照樣漏）。保留鎖只有 15 分鐘，隔幾小時就到期。
* 範圍：每天 4～7 檔 15:00 拿不到當日日 K（12-01～12-03，`2330`、`3630`、`5490` 三天都在）；`daily_close` 記 `success`、⛔ 沒有 `daily fetch failed`。

## 三、設計

### A：`daily_close` 只評估當天的 K 棒

* `RunDailyClose` 對每一檔：`FetchAndStoreDaily` → **讀最新的 1d K 棒**（同一個 `CandleRepo.GetLatest`，跟 `sr_analysis` 的「最新 K 棒不是今天」同一個判斷：K 棒時間換成台北日期跟 `today` 比）→ 是今天才 `evaluateSymbol`。
* 分三種結果（v1.1，review P2-1：查詢故障⛔ 不能被記成收盤成功）：

| 讀最新 1d K 棒的結果 | 評估 | 記在哪裡 | 對 `job_runs` 狀態的影響 |
|---|---|---|---|
| 有，而且是今天 | 評估 | log `evaluate=true` | ⛔ 沒有 |
| 有，但不是今天（`not_today`）；或 `sql.ErrNoRows`（`no_candle`） | ⛔ 不評估 | tally 的 `staleCandle` | ⛔ 不算失敗（維持 `success`，`error` 帶 `stale_candle:` 段） |
| 其他查詢錯誤（DB 連不上、逾時等） | ⛔ 不評估 | tally 的 `evaluateFailed`（reason code 照 `safeJobErrorReason`） | **算失敗**：照既有規則，部分失敗是 `partial`、全部失敗是 `failed` |

  抓取失敗的那一檔：抓取已記在 `fetch_failed`（失敗）；之後讀到的若是前一天的 K 棒，另記 `stale_candle`（兩個事實都成立；`failedCount` 是聯集，⛔ 不會重複計數）。
* Scheduler 需要一個 1d K 棒的讀取介面：新增 `dailyCandles store.CandleRepo`（`cmd/server` 接線時給同一個 candle repo），⛔ 不借用 `srAnalysisCandles`（那個只在 SR 分析開啟時才有）。
  沒接線（`nil`，舊測試）時照舊評估（⛔ 不改變沒接線的行為）。
* `pre_market`、手動 `POST /scheduler/daily-close/run`：手動端點走同一個 `RunDailyClose`，規則相同；`pre_market` ⛔ 不加這個檢查（它本來就評估前一天收盤的 K 棒）。

### C：看得見

* log：**每一檔**都記一則 `daily close candle check`（Info，`run_id`（這一輪 `job_runs` 的 id）、`symbol`、`latest`（當輪實際讀到的 K 棒台北日期，讀不到就空）、`evaluate`（true／false）、`reason`（`today`／`not_today`／`no_candle`／`lookup_failed`））；自選清單 11 檔，一天 11 則。結尾的 `daily close job completed` 加 `stale` 檔數。上線驗收以這則 log 為準（v1.1，review P3）。
* `job_runs`：`stale_candle` **⛔ 不算失敗**（`failedCount` 不含它，狀態維持 `success`），但 `summary()` 加一段 `stale_candle:N (2330:not_today, 3630:not_today, …)`，照現有的明細上限（10 檔）與排序。
  `error` 欄位在 `success` 時也會有字（目前 `success` 時通常是空的）：排程頁與 `/scheduler/status` 要確認會顯示、⛔ 不會被當成失敗（實作時查前端；必要時補說明文字）。

### B：判重

* **價位的兩位小數**（`identity.go`）：新增 `quantizePrice(f) float64` 與 `canonicalPrice(f) string`，兩者共用同一個規則：
  `strconv.FormatFloat(f, 'f', 2, 64)`（依浮點的精確值取最近；剛好一半時取偶數），`quantizePrice` 再 `ParseFloat` 回來。NaN／Inf 照舊是 `"nan"`。
  ⚠️ ⛔ 不用 `math.Round(f*100)/100`（`2.675*100` 是 `267.49999…`，會跟 DB 的捨入分歧）。
* **寫入前定值**（`engine.go`，產生候選之後、判重之前）：`sig.Support = quantizePrice(sig.Support)`、`sig.Resistance = quantizePrice(sig.Resistance)`（`Price` 不在身分裡，⛔ 不動）。
  候選、DB、Redis queue、WebSocket 拿到的是同一個兩位小數值。三種 DB 都存得一模一樣（SQLite 存浮點，以前會存六位小數，之後也是兩位）。
* **DB 判重**（`shouldSuppressDuplicate`）：改呼叫新的 `SignalRepo.ListForDedup(ctx, symbol, signalType, direction, from, to)`（`from = 候選 ts − 15 分鐘`、`to = 候選 ts`），⛔ 沒有筆數上限；
  **時間範圍一律在 Go 依實際時刻判斷**（`from < ts ≤ to`，`time.Time` 比較）。SQL 的時間條件只在 PostgreSQL（`timestamptz`，比的是實際時刻）用來縮小範圍：
  `WHERE symbol=? AND signal_type=? AND direction=? AND ts > ? AND ts <= ?`；SQLite（時間存成帶時區的文字，字串比較在時區混用時會錯——review P2-4 用合成資料重現：同一時刻的 UTC 舊列查不到 +08:00 的候選）
  與 MySQL（⛔ 沒有部署過，時區行為沒有驗證）只用 `symbol`／類型／方向篩選，時間全部交給 Go。SQLite 只給單元測試用，列數很少。
  回來的列逐筆比身分鍵（讀回的兩位小數經 `canonicalPrice` 後跟候選相同）。⛔ 不加 `timeframe` 條件：日 K 的 `ts` 是 00:00、盤中是 09:00～13:30，時間窗⛔ 不會交錯；12-02 之前 `timeframe` 是 NULL 的列也照樣比得到。
  語意跟原本相同（`elapsed ∈ [0, 15 分鐘)`），差別只在⛔ 不再受 20 筆限制。
* **保留鎖**（本機、Redis）：鍵跟著身分鍵變成兩位小數；TTL 照舊 15 分鐘，**從保留的牆上時間起算**（DB 判重用的是 K 棒 `ts`，兩者不同——review P2-3）。兩根 K 棒的 `ts` 相隔 15 分鐘以上、但送出只隔不到 15 分鐘（例如前一根延後處理）時，兩位小數相同就會被保留鎖擋下；以前六位小數不同就放行。這一條路徑的影響另外估算（6.2）。上線瞬間 Redis 裡舊格式（六位小數）的鍵最多再活 15 分鐘，⛔ 不會跟新鍵相撞，那段期間靠 DB 判重。
* 三種 DB 的 repo 都實作 `ListForDedup`（SQLite 給單元測試；PostgreSQL 是 live；MySQL 照規則維護，只能靠 `scripts/test-mysql-migrations.sh` 驗 DDL，repo 層⛔ 沒有驗證——`issue.md` I-054）。

### 重播的對帳（v1.1，review P2-2）

* 引擎：`bouncereplay` 的 A 直接用 `signal` 套件（同一個身分鍵、同一個 `ListForDedup`），⛔ 不留副本。
* `classify` 的 DB 路徑：從「比對 live 與重播的最近 20 筆」改成**只比對會影響這一次判重的列**（v1.2，複審 P2-1：窗口裡無關類型的列⛔ 不能讓整筆離開可對帳樣本）——
  1. **評估前**先記下兩邊的窗口快照：同一檔、K 棒時間落在（這一輪最後一根 K 棒 − 15 分鐘, 最後一根 K 棒］的列（重播庫；live 那一邊照舊只取 `created_at` 不晚於 `eval_at`、扣掉這一次自己寫的那一筆）。
     評估前取，所以⛔ 不會混進這一次自己寫入的列。
  2. **評估後**拿 A 的候選：用候選的 `Timestamp` 定窗口（`ts − 15 分鐘 < 列的 ts ≤ ts`），再用**共用的身分鍵**（`signal` 套件的同一個函式：類型、方向、兩位小數的價位）篩出兩邊快照裡會擋下這個候選的列，比這兩個集合（以 `ts` 正規化）。
  3. **沒有候選**（這一輪沒有觸發）：DB 判重沒有發生，DB 路徑⛔ 不影響分群。
  ⛔ 沒有筆數上限，所以「第 20 筆邊界同 `ts`」這一類未確認**移除**（不再存在）。保留鎖那一段（前 15 分鐘的送出要對應到重播）照舊。
  4. **保留「`data_at`～`eval_at` 之間另有寫入」的未確認**（v1.3，複審 P2-1）：live 完成 DB 判重之後、`eval_at` 之前寫入的列，兩邊快照都可能含有，但 live 判重當時看不到。
     照舊標「歷史未確認」，但只看**相關**的寫入：同一檔、`created_at` 在 `data_at`～`eval_at` 之間、`ts` 落在候選的窗口內、身分鍵跟候選相同（扣掉這一次自己寫的那一筆）。
     沒有候選時⛔ 不看（DB 判重沒有發生）。⚠️ 跟現行的差別：現行是同一檔任何寫入都算，v1.3 只算會影響這次判重的寫入；無關的寫入⛔ 不再讓整輪離開可對帳樣本。
* 非目標訊號：`explainRecent20` **移除**。新規則下 B 少寫的 SUPPORT_BOUNCE ⛔ 不會改變其他類型的判重（窗口查詢依類型與方向篩選），所以非目標訊號的 A／B **必須完全相同**，有差異一律列為未解釋；
  評估前記下的較長歷史（`5*RecentLimit`）跟著移除。
* **兩種模式的分工**（v1.2，複審 P2-1）：逐輪重播（`replay.go`）做上面的 live 對帳，由它驗收；補充重播（`fixed.go`）本來就⛔ 不對帳，只驗引擎與非目標訊號的 A／B 回歸（`explainRecent20` 移除後，A／B 必須完全相同）。
* 驗收案例（逐輪重播）：
  1. **第 21 筆是有效阻擋列**：同一檔有 20 筆以上較新的其他訊號、第 21 筆是窗口內唯一會擋下候選的列——新引擎擋下、新對帳把這一筆列為可對帳且結果一致；舊口徑會判成「判重歷史不同」或看不到（改前改後各跑一次）。
  2. **只有無關類型不同**：候選是 SUPPORT_BOUNCE，live 與重播的窗口只差一筆 BREAKOUT（或身分鍵不同的 SUPPORT_BOUNCE）——**斷言 DB 路徑的判重歷史一致**（⛔ 沒有「判重歷史不同」）。
     那一筆 BREAKOUT 要放在⛔ 不會觸發保留鎖檢查的位置（送出時間早於 `data_at` − 15 分鐘，或在重播裡有對應的送出）；保留鎖那一段照舊，是另一個判定（v1.3，複審 P2-1）。
  3. **相關的併發寫入**：同一個身分鍵、`ts` 在候選窗口內的列在 `data_at`～`eval_at` 之間寫入 → 歷史未確認；同一段時間只寫入無關類型的列 → ⛔ 不因此未確認。
* T-091 的新基準：本案上線後的觀察窗口，A 的重播與 live 用同一套規則；這個案例寫進 T-091 的驗收（`todo.md` T-091 補一行）。

### 擋住 B 的條件與處理（逐項）

| # | 條件 | 處理 |
|---|---|---|
| 1 | DB 判重與保留鎖是盤中 1 分 K 與日 K **共用**的；改了會讓盤中（A 規則，production 現行）也比較嚴：兩位小數相同時，DB 路徑（K 棒 `ts` 15 分鐘內）與保留鎖路徑（送出時間 15 分鐘內）都會擋（以前六位小數不同就送） | 這本來就是規格的意思（同一個支撐 15 分鐘內不重發），六位小數是已知限制（`signal-spec.md`「A（價位鍵）」）。**上版前用 live 唯讀查詢分別估出兩條路徑會少多少**（6.2：已落盤樣本的估算，DB 路徑 2.7%、加上保留鎖路徑合計 3.1% 的 SUPPORT_BOUNCE，其他類型 0；⛔ 不是上限），列進驗收紀錄；⛔ 不另開開關 |
| 2 | I-140 的離線重播（`bouncereplay`）的**對帳**照抄了 A 的「最近 20 筆」：`classify` 比對 live 與重播「最近 20 筆」的判重歷史（含第 20 筆邊界同 `ts`）；非目標訊號的 A／B 差異可用「最近 20 筆的邊界」解釋（`explainRecent20`）。引擎改用時間窗之後，第 21 筆可能是窗口內唯一會擋下候選的列，舊對帳看不到（review P2-2） | 兩種重播（逐輪重播與補充重播）的對帳都改成跟新引擎同一個口徑（第三節「重播的對帳」）；用「第 21 筆是唯一擋下候選的列」的案例驗收。2026-11 的重播紀錄是舊規則下的結果，照實註記；T-091 的新觀察窗口在本案上線之後，A 的基準就是新規則 |
| 3 | DB 的捨入（PostgreSQL／MySQL 把浮點轉成 `DECIMAL(10,2)`）跟程式的兩位小數在「剛好一半」時可能不同，例如支撐 25.375（兩個價位的平均） | 寫入前由程式定值（上面「寫入前定值」），DB 只收到已是兩位小數的值，⛔ 不再捨入。上線前寫入的舊列是 DB 捨入的，跟新候選只有「剛好一半」又在 15 分鐘內（或同一根日 K）時可能比不到——只影響上線當下那一兩天，照實記錄 |
| 4 | 同一根日 K，15:00 送過、隔天早上 `pre_market` 帶了 22:00 之後的新籌碼（`chip_signal`、`strength` 可能不同）也會被擋 | 身分⛔ 不含籌碼（現行規格）；使用者要的是「同一根 K 棒只送一次」。籌碼的更新看 SR 分析與籌碼頁，⛔ 不靠重送訊號。寫進 `signal-spec.md` |
| 5 | 新查詢沒有筆數上限，某檔某一天訊號很多時可能拉很多列 | 時間窗只有 15 分鐘（日 K 是同一根 K 棒），列數上限是同一檔 15 分鐘內同類型同方向的訊號數；`idx_signals_symbol_ts` 可用。⛔ 不需要 migration |
| 6 | `signals.timeframe` 在 12-02 之前是 NULL | 新查詢⛔ 不用 `timeframe`（見上），舊列照樣比得到 |
| 7 | MySQL 的 repo 層⛔ 沒有任何環境驗證過 | 照規則實作並寫進測試清單；限制照 I-054 記錄（不因此擋本案） |
| 8 | 上版時刻：判重改了，盤中送出的訊號數會變 | 一般部署（`./deploy.sh`，⛔ 沒有 migration），平日 14:05～14:50 或 15:12～15:50；上版當天盤中跟前一天比較時要分開看 |
| 9 | 讀 K 棒的查詢故障被記成 `stale_candle`，`daily_close` 仍回 `success`；`deploy.sh` 的部署後檢查只看作業狀態（review P2-1） | 只有「不是今天」與 `sql.ErrNoRows` 算跳過；其他查詢錯誤記 `evaluate_failed`，走 `partial`／`failed`（A 的表）；兩種各自驗收（6.1） |
| 10 | SQLite 把時間存成帶時區的文字，SQL 的時間範圍在時區混用時漏列（review P2-4，合成資料重現） | 時間範圍一律在 Go 依實際時刻判斷，SQL 時間條件只在 PostgreSQL 用（B 的「DB 判重」）；用「UTC 舊列＋同一時刻的 +08:00 候選」驗收 |

## 四、受影響的檔案、模組與資料流

* `backend/internal/signal/identity.go`（兩位小數的規則）、`engine.go`（寫入前定值、`shouldSuppressDuplicate` 改用時間窗；`recentSignalLimit` 移除或只留給別處）。
* `backend/internal/store/signal_repo.go`（`SignalRepo` 介面加 `ListForDedup`；PostgreSQL／SQLite／MySQL 共用的 `Rebind` 查詢）；測試用的假 repo 都要補。
* `backend/internal/scheduler/scheduler.go`（`RunDailyClose` 的 A）、`job_error.go`（`staleCandle` 與 `summary()`）、Scheduler 的接線（`dailyCandles`）；`backend/cmd/server` 的接線。
* `backend/internal/bouncereplay/`（A 改用同一套規則；`classify` 的 DB 路徑改比判重窗口、移除第 20 筆邊界與 `explainRecent20`；`replay.go`、`fixed.go`；第三節「重播的對帳」）。
* 前端：只在 `error` 於 `success` 時的顯示有問題才改（實作時查）。
* `backend/internal/api/handler/signal.go`（手動 `POST /api/v1/signals/:symbol/evaluate`）：結果是「產生了訊號、但⛔ 沒有寫進 `signals`」時，記一則 Warn `manual signal not persisted`（`symbol`、`timeframe`、`type`、`degraded` 的階段），讓手動入口的未落盤送出可以單獨計數（v1.3 複審 P3-1；現有的 `signal generated` log 沒有來源與時間框架）。
* 文件（第八節）。
* 資料流：`daily_close` 的評估對象變少（只剩當天有 K 棒的）；`signals` 寫入的 `support`／`resistance` 由程式定成兩位小數；送出的訊號數減少（日 K 的重送消失、盤中兩位小數相同的重送消失）。

## 五、主要風險與回滾

1. **盤中訊號少於預期或多擋了不該擋的**：上版前用 6.2 的查詢估出已落盤樣本的減量（⛔ 不是上限，見 6.2）；上版後兩個交易日比對盤中 `signal_sent`／`signal_suppressed`（`intraday_symbol_runs`）與 `signals` 的分類計數。異常就回滾。
2. **A 誤判「不是今天」而漏評估**（讀 K 棒的查詢故障⛔ 不算在這裡，記成失敗）：判斷跟 `sr_analysis` 同一個（台北日期）；漏評估的那根 K 棒隔天 `pre_market` 仍會評估，⛔ 不會永久漏。`job_runs.error` 與 log 看得到每一檔。
3. **`success` 帶 `error` 文字被誤讀成失敗**：實作時查前端顯示與 `/scheduler/status`；文件寫明。
4. **同一根日 K 隔天帶新籌碼的版本被擋**（第三節 #4）：明示接受。
5. **回滾**：純程式（⛔ 沒有 migration），`./deploy.sh --rollback`。回滾後舊程式讀到新寫入的兩位小數列，判重行為回到舊的（照樣比不到六位小數），⛔ 不會壞資料。

## 六、測試與驗證

### 6.1 dev

* `signal`：兩位小數的規則（含 25.375、2.675、負數、NaN）；`quantizePrice` 與 `canonicalPrice` 一致；寫入前定值後候選、DB 列、廣播的值相同。
* 判重：同一檔超過 20 筆較新的訊號時，同一根日 K 仍被擋（改前不擋、改後擋——重現 12-03 `5490` VOLUME_SPIKE 的情形）；
  六位小數不同、兩位小數相同的支撐被擋（重現 11-24 `5490` BREAKDOWN）；隔天 `pre_market` 評估同一根日 K 被擋（15 → 08）；15 分鐘窗的邊界（剛好 15 分鐘不擋、14:59 擋）照舊；
  盤中 1 分 K 不同 K 棒、兩位小數相同、10 分鐘內被擋；B 規則（I-140）的測試全部⛔ 不變。
* repo：SQLite 的 `ListForDedup`（時間窗的開閉、沒有筆數上限、依 `symbol`／類型／方向過濾）；**時區混用**：先寫一列 `ts` 是 UTC 的舊列，再用同一時刻、+08:00 的候選查——要查得到（review P2-4）；PostgreSQL 在 dev compose 的 DB 上跑同一組（測試已有的 PostgreSQL 路徑，實作時確認）。
* 保留鎖：兩根 K 棒 `ts` 相隔 16 分鐘、送出相隔 8 分鐘、兩位小數相同 → 保留鎖擋下（新行為，鎖住並寫進規格）；六位小數不同、兩位小數也不同 → 放行。
* scheduler：`daily_close` 混合「有當天 K 棒」「只有前一天」「沒有任何 K 棒（`sql.ErrNoRows`）」的標的：只評估第一種；`job_runs` 是 `success`、`symbols_failed` 不含 stale、`error` 有 `stale_candle:` 段；每一檔都有 `daily close candle check`；抓取失敗＋stale 兩段都出現。
  **查詢故障分開驗收**（review P2-1）：一檔的 K 棒查詢回非 `ErrNoRows` 的錯誤 → 那一檔 ⛔ 不評估、記 `evaluate_failed`、整輪 `partial`；全部檔都查詢故障 → `failed`，而且是 11 則 `reason=lookup_failed` 的 log、`evaluate_failed:11`、明細只列依代號排序的前 10 檔（`evaluate_failed` 的明細同樣有 10 檔上限，v1.3 複審 P3）；`stale_candle` 段⛔ 不含這些檔。零檔跳過、而且沒有其他失敗或降級時，`job_runs` 是 `success`、`error` ⛔ 沒有 `stale_candle:` 段。
* `bouncereplay`：既有測試改成新規則後通過（移除「最近 20 筆邊界」的案例）；逐輪重播加第三節「重播的對帳」的三個案例：(1) 第 21 筆是有效阻擋列；(2) 只有無關類型不同——**只斷言 DB 路徑的對帳一致**（⛔ 不斷言整輪可對帳：來源不明的 live 送出仍可能讓既有的保留鎖檢查把整輪標成未確認，那是另一個判定）；(3) 併發寫入——相關的（同一個身分鍵、`ts` 在候選窗口內、`data_at`～`eval_at` 之間寫入）標歷史未確認，只寫入無關類型的⛔ 不因 DB 路徑而未確認（同樣只斷言 DB 路徑，v1.3 複審 P3-3）；補充重播驗引擎與非目標訊號的 A／B 相同（review P2-2、複審 P2-1）。
* `backend/scripts/test.sh` 全過；`check-doc-refs` 0 問題。dev 實跑：起 dev backend，用 dev DB 造「今天沒有日 K」的標的，手動觸發 `daily-close/run`，看 log 與 `job_runs`。

### 6.2 上版前（live 唯讀）

* 估算盤中的影響：自 11-24 起盤中的 `signals`，逐筆找「同一檔、同類型、同方向、同一個兩位小數的價位（VOLUME_SPIKE 不比）、`ts` 在前 15 分鐘內、更早寫入」的列——有的就是新規則下會被擋的已落盤樣本（被擋的列不會寫入、不會再擋後面的，所以對已落盤的列是偏高的估算；未落盤的送出看不到，見下方 ⚠️）。依日期、類型列出。
* 日 K 的 19 次重送用第二節的查詢再跑一次當基準。
* **DB 路徑的估算（2026-12-04 10:09，live 唯讀，11-24～12-04 10:09 的盤中 `signals`）**——⚠️ 只涵蓋 DB 判重（K 棒 `ts` 的窗口），⛔ 不是整體上限（review P2-3）：

| 類型 | 送出 | 新規則下最多擋掉 | 比例 |
|---|---|---|---|
| BREAKDOWN | 53 | 0 | 0% |
| BREAKOUT | 13 | 0 | 0% |
| SUPPORT_BOUNCE | 933 | 25 | 2.7% |
| VOLUME_SPIKE | 238 | 0 | 0% |

  每天 1～5 筆（11-24 3、11-25 2、11-26 4、11-27 3、11-30 5、12-01 3、12-02 1、12-03 2、12-04 上午 2）。抽樣的 15 筆都是 SUPPORT_BOUNCE，而且大多是**同一根 1 分 K**（`ts` 相同）在同一輪或下一輪又送一次、
  兩位小數的支撐相同（例如 `00830` 11-26 `ts` 13:25 的那根在 13:30 那輪又送出 65.78），正是兩位小數修掉的情形。
* **保留鎖路徑的估算**（review P2-3）：同一批列，另找「同一檔、同類型、同方向、同一個兩位小數的價位、**送出時間**在前 15 分鐘內」的列，分開列出「只有保留鎖會擋」與「兩條路徑合計」。兩條合計是已落盤樣本的盤中影響估算（⛔ 不是上限，見下方 ⚠️）。
  **結果（2026-12-04 10:28，live 唯讀，同一段期間；比 10:09 多了幾筆新列）**：

| 類型 | 送出 | DB 路徑 | 保留鎖路徑 | 只有保留鎖 | 兩條合計 |
|---|---|---|---|---|---|
| BREAKDOWN | 56 | 0 | 0 | 0 | 0 |
| BREAKOUT | 13 | 0 | 0 | 0 | 0 |
| SUPPORT_BOUNCE | 934 | 25 | 29 | 4 | **29（3.1%）** |
| VOLUME_SPIKE | 242 | 0 | 0 | 0 | 0 |

  只有保留鎖會擋的 4 筆（`00981A` 11-25 11:05、12-01 09:55、12-02 12:35，`0050` 12-01 12:55）都是 SUPPORT_BOUNCE：兩位小數的支撐跟 15 分鐘內送出的前一筆相同，但前一筆的 K 棒 `ts` 早了 15 分鐘以上。
  判讀：**已落盤樣本**的估算是 SUPPORT_BOUNCE 的 3.1%（每天約 1～5 筆）、其他類型 0；第三節 #1 的處理（⛔ 不另開開關）成立。
  ⚠️ **這不是上限**（v1.2，複審 P2-2）：來源只有寫進 `signals` 的列。引擎在 `signals` 寫入失敗時仍會推播並佔保留鎖（降級送出，`signal_persist_failed`），這種送出查詢看不到，卻能擋下 15 分鐘內同一個兩位小數鍵的訊號（複審用合成資料重現：查詢估 0 筆、保留鎖擋 1 筆）。估算期間有沒有這種送出，用 `intraday` 的 `job_runs.error` 有沒有 `signal_persist_failed` 查（6.3 同一支查詢）；上版驗收把它獨立列出。
  **查詢結果（2026-12-04，live 唯讀）**：11-24 起 `intraday` 的 `job_runs` ⛔ 沒有任何一輪的 `error` 含 `signal_persist_failed`——**排程摘要未見未落盤的降級送出**。⚠️ 這只涵蓋排程（v1.3，複審 P2-2）：手動 `POST /api/v1/signals/:symbol/evaluate?timeframe=1m` 走同一個引擎，也可能降級送出並佔保留鎖，但⛔ 不會寫進 `intraday` 的 `job_runs`。所以 29／934（3.1%）仍只是**已落盤樣本的估算**，⛔ 不是上限。

### 6.3 上版後（live 唯讀）

* 第一個交易日 15:05 之後（v1.1，review P3：以逐檔決策為準，⛔ 不用日 K 的 `created_at` 推——收盤批次本來就先抓取再評估，正常的當天 K 棒也是 15:00 之後才寫進來）：
  依**同一個 `run_id`** 核對（v1.2，複審 P3）：
  1. 這個 `run_id` 的 `daily close candle check` 筆數 ＝ 該輪 `job_runs.symbols_total`；
  2. 依 `reason` 分流：`today` 的 `evaluate=true`、`latest` 是今天；`not_today`／`no_candle` 的 `evaluate=false`；`lookup_failed` 的 `evaluate=false`，而且對應 `error` 的 `evaluate_failed` 段、⛔ 不在 `stale_candle` 段；
  3. `stale_candle:N` 的 N ＝ `not_today`＋`no_candle` 的筆數；括號裡的明細最多 10 檔（照現有上限、依代號排序），要等於這兩種 reason 的代號排序後的前 10 個（⛔ 不要求 11 檔全列）；
  4. `lookup_failed` 的筆數**從同一個 `run_id` 的逐檔 log 計數**（摘要只存總數與前 10 檔的代號和分類，拆不出 K 棒查詢失敗的完整筆數——v1.3 複審 P3-2）；摘要只核對：`evaluate_failed:N` 的 N ＝ `lookup_failed` 的檔數＋評估本身失敗的檔數，明細等於這些檔依代號排序後的前 10 個；
  5. **允許當天零檔跳過**：上游都準時、**而且沒有其他失敗或降級**時，`job_runs` 是 `success`、`error` ⛔ 沒有 `stale_candle:` 段（有其他失敗或降級時，狀態與 `error` 照既有規則）。
* 隔天 08:52 之後：同一根日 K 的重送查詢（第二節的查詢**加上身分鍵的價位**：BREAKOUT 的壓力、BREAKDOWN／SUPPORT_BOUNCE 的支撐，VOLUME_SPIKE 不比——review P3，避免把同一根 K 棒上不同價位的訊號算成重送）⛔ 沒有上版後的新重送。
* 2026-12-07 使用者裁決跟 T-091 合併驗收（T-091 當天 15:12～15:50 上版，12-08 的盤中跑的是兩者疊加的程式）：判定只看原本的問題有沒有修好——收盤驗收、重送查詢、盤中「新判重本該擋下卻送出」0 筆都⛔ 不受 T-091 影響；
  12-08 的盤中送出數與 6.2 估算的對照改成只供參考（12-07 那天仍是只有本案的程式）。
* 兩個交易日：盤中送出數與 6.2 的估算對照；**另列未落盤的降級送出**（`intraday` 的 `job_runs.error` 含 `signal_persist_failed` 的輪次與筆數），有的話那幾筆可能讓保留鎖多擋，⛔ 不算進 6.2 的比較（複審 P2-2）。手動評估入口的未落盤送出⛔ 不在 `job_runs`，用本案新增的 `manual signal not persisted` log 計數（帶 `timeframe`，可單獨算 `1m`），一併列出（v1.3 複審 P3-1）。

## 七、上版

* 一般部署（`./deploy.sh`），⛔ 沒有 migration；時段照 `DEPLOY_WINDOWS`。⛔ 不跟其他 live 變更（`.env` 切換等）同一個窗口一起做。

## 八、完成後要歸檔的位置

* `signal-spec.md`「訊號去重」：A 的價位改兩位小數、時間窗查詢、⛔ 不受筆數限制、身分⛔ 不含籌碼；拿掉「已知限制：價位量化到 1e-6」。
* `architecture.md`：`daily_close` 只評估當天有 K 棒的標的、`stale_candle` 的意思（收盤批次與「平日收盤後批次的時間」附近）。
* `api-reference.md`：`job_runs.error` 在 `success` 時也可能有 `stale_candle:`（`/scheduler/status` 與手動 `daily-close/run`）。
* `database-schema.md`：`signals.support`／`resistance` 由程式定成兩位小數再寫入。
* `docs/plans/i140-intraday-bounce-dedup.md`／`todo.md` T-091：A 的基準在本案上線後改變（重播的 A 用新規則）。

## 九、實作紀錄（2026-12-04）

**狀態：已實作、dev 驗證通過、2026-12-04 review 通過、同日上 live（9.4）；待 6.3 的上版後驗收。** 實作經過三輪靜態審查（實作審查、兩輪複審），最後一輪通過。

### 9.1 跟計畫的差異（實作審查提出、都已併入）

1. **重播的配對下界（審查 P2）**：I-140 起 `created_at` 由程式寫入、截到整秒。09:15:00.300 送出的那一筆落盤成 09:15:00，比帶小數秒的 `data_at`（09:15:00.200）早；照原本「`created_at` 落在 `data_at`～`eval_at`」配對會失敗，那一筆被當成外部訊號注入，再用同一根 K 棒擋掉重播自己的候選。改成：**只對整秒落盤的列**把下界放寬到「`data_at` 截到整秒」；有小數秒的舊列照舊用 `data_at`（複審 P2：⛔ 不能讓 `data_at` 之前寫入的舊列被認領）。
2. **認領的落盤證據（兩輪複審 P2）**：`intraday_symbol_runs.eval_cause` 只存「依階段名稱排序的第一個」降級階段，`signal_persist_failed` 排在 `dedup_degraded`、`queue_failed` 之後。所以：
   * `signal_sent`：一定已落盤，照常認領配對到的那一筆；
   * `degraded` 且 `eval_cause` 是 `signal_persist_failed`：唯一的降級就是寫入失敗，⛔ 沒有落盤，⛔ 不參與配對；
   * `degraded` 且是別的階段：存證⛔ 不能證明有沒有落盤（例如寫入和入列同時失敗，只留下 `queue_failed`）。唯一配對到的那一筆改列**來源不明**（寫進 notes、注入成外部、該檔進未確認），⛔ 不認領。代價是這類輪次（多半其實有落盤）離開可對帳樣本。
   * 只影響重播工具；`job_runs.error` 的 `degraded:` 段記每一檔的**所有**階段，6.2／6.3 用 `signal_persist_failed` 數未落盤的查詢⛔ 不受影響。
3. **保留鎖檢查跳過這一次自己的送出（審查 P2）**：逐輪重播的保留鎖檢查⛔ 不把這一次評估自己寫的那一筆算成「更早的送出」。
4. **併發寫入的檢查沿用評估前的快照（複審 P3）**：同一檔、窗口內、已扣掉這一次自己寫的那一筆，⛔ 不再每輪掃一次全部輸入。

### 9.2 dev 驗證（2026-12-04 14:24～14:36；live 當時 `job_runs` 與四張工作表 running／pending 都是 0）

* `backend/scripts/test.sh`：受影響的套件（`signal`、`store`、`scheduler`、`bouncereplay`、`api`、`cmd`）與全部套件都通過；新增的測試逐一確認有執行、⛔ 沒有被跳過。
* `scripts/test-postgres-migrations.sh`：通過，含 `TestPostgresMigrationsSignalListForDedup`（MySQL 版只在 `scripts/test-mysql-migrations.sh` 跑，這次⛔ 沒有跑，見 I-054）。
* `scripts/test-bouncereplay-pg.sh`：`TestPostgresBounceReplay` 通過（走到重播的 pgx 時間窗查詢）。
* `frontend/scripts/test.sh`：svelte-check 0 錯誤、vitest 267 項通過；排程頁的「附註」改動讓打包入口從 `index-CSwPR6Hd.js` 變成 `index-Cvfda--r.js`，dist 要一起 commit（守門檢查因新檔還沒加入版控而回 1，是預期的提醒）。
* dev 實跑 `POST /scheduler/daily-close/run`（自選清單 2 檔，dev 的上游抓取都失敗）：`daily_close` 是 `failed`，`error` 為 `fetch_failed:2 (0050:internal_error, 2330:internal_error); stale_candle:2 (0050:no_candle, 2330:not_today)`、`symbols_failed` 2（聯集、⛔ 沒有重複計數）；兩檔各一則 `daily close candle check`（`2330` 的 `latest` 是 `2026-11-12`、`reason` `not_today`；`0050` 的 `reason` `no_candle`），`evaluate` 都是 `false`，⛔ 沒有產生訊號；接著的 `sr_zone_verify` 是 `success`。舊版這裡會拿 `2330` 11-12 的日 K 評估。
* `scripts/check-doc-refs.py` 0 問題；`git diff --check` 通過；新增行的禁止符號後面都接否定詞。

### 9.4 上 live（2026-12-04）

* 15:12 部署前唯讀檢查：`job_runs` 與四張工作表 running／pending 都是 0；當天 15:00 的 `daily_close`（`success` 11／0）與 `sr_zone_verify`（`success` 480／0）都已結束（仍是舊版跑的）；live `8b18e53`、遠端 `init` `199cd5e`。同一天 14:05 那個窗口做的是 T-093 的切換與 `8b18e53` 的部署，本次在 15:12～15:50 的窗口，符合第七節。
* `./deploy.sh` rc 0（run_id `20261204T071320Z-8e9df4`，15:16:32 停機）：`8b18e53` → `199cd5e`；backend `7ab8d831b608` → `5503bf750b16`、python-server `ff8df99bcc20` → `0882051268be`、python-worker `091d2f0c6eef` → `3923cdf058b8`；⛔ 沒有待套用的 migration；compose 設定鍵的雜湊前後都是 `beaf3b5d3a5d`；前端入口 `index-Cvfda--r.js`；部署後驗證通過、警告 0。回滾清單記的是 `7ab8d831b608` 那組（`./deploy.sh --rollback`）。
* 部署後：版本 `199cd5e`；`SR_ANALYSIS_CRON=30 20 * * 1-5`（T-093 的切換⛔ 沒有被部署蓋掉）；`scheduler started` 1、`panic`／`cron register failed` 0。

### 9.5 上版後驗收（6.3，live 唯讀，2026-12-09 全部通過）

* **重送查詢（12-07 09:29，`pre_market` 之後）**：通過。12-07 08:50 的 `pre_market` `success` 11／0；上版後（12-04 15:17 起）的日 K 訊號只有 `5490` `VOLUME_SPIKE` `WATCH`（12-04 那根，12-07 08:52:27），
  ⛔ 沒有更早的同一筆（12-04 15:00 的收盤批次是舊版、當時 `5490` 的 12-04 日 K 還沒入庫，19:49 才由日 K 維護寫入，這是第一次送）；「上版後的重送」0 筆（上版前的基準 20 筆）。
  12-04 的收盤批次仍是舊版跑的，所以這次只驗到「`pre_market` 對上週五那根」；`daily_close`（新版）→ 隔天 `pre_market` 的重送要等 12-08 08:52 之後再查一次。
* **盤中對照（12-07 13:35 之後，`i142i.sh`）**：通過。12-07 的 SB `either` 0、其他類型 `either` 0、`would-block rows` 空的；⛔ 沒有降級、落盤、佇列或判重異常的輪次；手動入口未落盤 0（1 分 K 也是 0）。
  送出數只看幅度：修正前（11-24～12-04）SB 送出 982 筆、其中 `either` 30 筆（3.05%，即 6.2 的 3.1%）；12-07 SB 送出 129 筆，照比例約少 4 筆，落在每日起伏（80～137）內，送出數本來就判定不了。
* **收盤驗收（12-07 15:03，`i142c.sh`）**：通過。check 1 逐檔紀錄 11 檔＝`symbols_total`；check 2 判定理由只有 `today` 4、`not_today` 7（⛔ 沒有 `no_candle`、`lookup_failed`）；check 3 `error` 的 `stale_candle:7` 跟逐檔判定一致；check 4 兩段都是空的。
  `daily_close` 15:00:00～15:02:00 `success` 11／0、`sr_zone_verify` 15:02:00～15:02:24 `success`；這一輪⛔ 沒有日 K 訊號。
* **重送查詢（12-07 15:05 之後）**：通過，而且實際遇到 I-142 當初的情境——`5490` 早上 08:52 `pre_market` 送過 12-04 日 K 的 `VOLUME_SPIKE`，15:00 的 `daily_close` 判 `not_today` 跳過評估，`resent since` 是空的。
* **重送查詢（12-09 09:38，涵蓋 12-08、12-09 兩次盤前）**：通過。12-07～12-09 的 `pre_market`、`daily_close` 都是 `success` 11／0；上版後的日 K 訊號只有 `5490` `VOLUME_SPIKE` 三筆，分別是 12-04、12-07、12-08 三根不同的日 K，
  都在隔天 08:52 的 `pre_market` 第一次送出（15:00 收盤批次時當天日 K 還沒入庫）；`resent since` 是空的（上版前的基準 20 筆）。新版 `daily_close` → 隔天 `pre_market` 的路徑由此涵蓋。
* **盤中對照（12-09 09:39，涵蓋 12-07、12-08 兩個完整交易日）**：通過。兩天的 SB `either`、其他類型 `either` 都是 0（上版前每天 2～5）；`would-block rows` 空的；⛔ 沒有異常輪次；手動入口未落盤兩天都是 0。
  送出數 12-07 165（SB 129）、12-08 166（SB 126），在上版前的範圍內；12-08 已混進 T-091（12-07 15:12 上版），照合併驗收的裁決只供參考。12-09 那一列只到 09:39，⛔ 不判。

### 9.3 還沒做

* ~~6.3 的上版後驗收~~：2026-12-09 全部通過（9.5）。
* 第八節的歸檔已在實作時一起改了；收斂延後：使用者 2026-12-09 裁決等 T-098 驗收完、上線前一起收斂（避免 `init` 與 `t098` 的文件異動過大、不方便合併），屆時收斂本計畫書與 `issue.md` 的條目（9.5 的驗收結果要一起歸檔到主題文件）。

## 版本紀錄

| 版本 | 日期 | 內容 |
|---|---|---|
| v1.0 | 2026-12-04 | 初版：A（跳過沒有當日日 K 的標的、⛔ 不補評估）、B（兩位小數的身分鍵＋寫入前定值、時間窗查詢⛔ 不受 20 筆限制）、C（log 與 `job_runs.error` 的 `stale_candle`，維持 `success`）；擋住 B 的 8 個條件與處理 |
| v1.1 | 2026-12-04 | 併入 v1.0 review：P2-1 讀 K 棒的查詢故障⛔ 不算跳過，記 `evaluate_failed` 走 `partial`／`failed`，與 `ErrNoRows`、不是今天分開驗收；P2-2 兩種重播的對帳改比判重窗口，移除第 20 筆邊界與 `explainRecent20`，用「第 21 筆唯一擋下」驗收、寫進 T-091；P2-3 2.7% 標成 DB 路徑估算，另估保留鎖路徑（送出時間）；P2-4 時間範圍在 Go 依實際時刻判斷，SQL 時間條件只在 PostgreSQL 用，時區混用驗收；P3 上線驗收改看逐檔決策 log（每檔一則、允許零檔跳過），重送查詢加上身分鍵的價位 |
| v1.2 | 2026-12-04 | 併入 v1.1 複審：P2-1 逐輪重播的 DB 路徑對帳改成評估前取窗口快照、評估後用候選的 `Timestamp` 與共用身分鍵篩出會擋下候選的列再比（沒有候選就⛔ 不影響分群），補「第 21 筆是有效阻擋列」「只有無關類型不同」兩個案例；補充重播只驗引擎與 A／B 回歸；P2-2 3.1% 改標「已落盤樣本的估算」（寫入失敗後的降級送出仍佔保留鎖、查詢看不到），上版驗收另列未落盤的降級送出；P3 收盤驗收依 `run_id` 核對：log 筆數＝`symbols_total`、依 reason 分流、`stale_candle` 的總數與截斷後的前 10 檔明細 |
| v1.3 | 2026-12-04 | 併入 v1.2 複審：P2-1 保留「`data_at`～`eval_at` 之間另有寫入」的未確認，只看同一個身分鍵、`ts` 在候選窗口內的寫入；「只差一筆 BREAKOUT」案例斷言 DB 歷史一致、避開保留鎖檢查，另加相關／無關併發寫入的案例；P2-2 查詢結果改寫成「排程摘要未見」，手動評估入口⛔ 不在 `job_runs`，3.1% 維持已落盤樣本的估算，第三節與 6.2 表格的「上限」修掉；P3 `evaluate_failed` 的明細也有 10 檔上限（11 檔都查詢失敗的驗收），零檔跳過為 `success` 加上「沒有其他失敗或降級」的條件 |
| v1.3（複審通過） | 2026-12-04 | 複審通過、可進實作；併入附帶的 P3×3：手動評估入口的未落盤送出加帶 `timeframe` 的 log、`lookup_failed` 從同一個 `run_id` 的逐檔 log 計數（摘要只核對合計與截斷後的明細）、6.1 的重播測試清單補併發寫入案例、無關寫入只斷言 DB 路徑 |
| 實作 | 2026-12-04 | 實作完成、dev 驗證通過、待 review（第九節）；併入實作審查與兩輪複審：整秒落盤列的配對下界、認領只認 `signal_sent`（`degraded` 的落盤無法證明時改列來源不明）、保留鎖檢查跳過自己的送出、併發寫入沿用評估前快照 |
| review 通過 | 2026-12-04 | 實作 review 通過，待上版 |
| 上 live | 2026-12-04 | 15:16 部署 `199cd5e`，rc 0（9.4）；待 6.3 的上版後驗收 |
| 合併驗收 | 2026-12-07 | 使用者裁決跟 T-091 合併驗收：判定只看原本的問題有沒有修好，12-08 的盤中送出數對照只供參考（6.3） |
| 上版後驗收通過 | 2026-12-09 | 6.3 全部通過：收盤驗收（12-07）、重送查詢（12-07 兩次、12-09 涵蓋 12-08 與 12-09 盤前）、盤中對照（12-07、12-08 的 `either` 都是 0、`would-block rows` 空的）；紀錄在 9.5；收斂延後：使用者 2026-12-09 裁決等 T-098 驗收完、上線前一起收斂（避免 `init` 與 `t098` 的文件異動過大、不方便合併） |
