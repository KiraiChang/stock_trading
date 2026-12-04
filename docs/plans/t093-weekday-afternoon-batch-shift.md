# T-093 計畫書 v1.4：平日 14:00～18:00 移出批次（日 K 維護 19:30、SR 分析 20:30），repo 晚間預設對齊 live

> 狀態：**v1.4（2026-12-04）**：12-03 的觸發驗收⛔ 不通過——19:00 的 `sr_analysis` 有 4 檔沒有當日日 K（要等 19:30 的日 K 維護補），使用者裁決 `sr_analysis` 改成 **20:30**、其他排程⛔ 不動（第十一節）。
> v1.3（2026-12-02，併入 v1.2 複審：新 image 部署的人工條件、回滾前核對清單）2026-12-02 複審通過、已實作並上 live。對應：`docs/todo.md` T-093。
> 來源：使用者要求（2026-12-02）把平日 14:00～18:00 空出來；`sr_analysis` 一起移；順便做 T-076 的範圍 B（晚間兩輪的 repo 預設對齊 live）。
> 12-02 T-087 部署的複審（發現 1 改列部署程序偏差）要求：新時段定案後，確認 `evaluation_universe_sync` 與接續的 `candle_gap_detection` 都避開部署窗口，
> 並保留「停機前確認沒有排程在跑」的步驟；本案可獨立驗收。

## 一、目標與不做的範圍

**目標**

1. live 平日 14:00～18:00 只剩收盤批次（15:00 `daily_close`＋緊接的 `sr_zone_verify`，約 2.5 分鐘）：
   * `sr_analysis`：平日 17:00 → **19:00**（`SR_ANALYSIS_CRON='0 19 * * 1-5'`）；**v1.4 改成 20:30**（`'30 20 * * 1-5'`，第十一節）；
   * `evaluation_universe_sync`（含接續的 `candle_gap_detection`）：平日 16:00 → **19:30**（`EVALUATION_UNIVERSE_CRON='30 19 * * 1-5'`）。
2. repo 的預設值（`backend/config.yaml`、`config.go`、`.env.example`、`docker-compose.dev.yml`）改成上面兩個新時間，
   並把晚間兩輪對齊 live（T-076 範圍 B）：`chip_daily_sync` 21:00 → **22:00**、`sr_analysis_chip` 22:00 → **23:00**；`.env.example` 補 `CHIP_SYNC_CRON`。
3. 文件與前端顯示的時間跟著改；live 的變更另給指令（前置條件寫成自動判斷，不成立就不執行）。

**不做的範圍**

* ⛔ 不動 `daily_close`（15:00，時間寫死在程式裡；改成可設定是 T-076 的 ①～④，維持原狀）、`pre_market`、`intraday`。
* ⛔ 不動 `sr_evaluation`（repo 預設 22:30，live 停用）：籌碼改成 22:00 之後它仍晚於籌碼採集，⛔ 不用改。
* ⛔ 不改 `stale` 門檻（寫死在程式裡，72～80 小時，同一天內延後 2～3 小時不受影響）。
* ⛔ 不改排程邏輯、⛔ 不加新的設定鍵、⛔ 不動資料。
* ⛔ 不讓前端讀實際的 cron：`/scheduler/status` 只回最近一次執行紀錄、⛔ 不回 cron，前端只能寫預設值（第四節）。

## 二、現況（2026-12-02 查）

| 平日時間（live） | 排程 | 約多久 | 設定 |
|---|---|---|---|
| 15:00 | `daily_close`，緊接 `sr_zone_verify` | 約 2.5 分鐘 | 寫死 |
| 16:00 | `evaluation_universe_sync`，緊接 `candle_gap_detection` | 25～26.5 分鐘（11-25～12-02 實測）；缺漏偵測實測約 4 秒，預算 `CANDLE_GAP_DETECTION_TIMEOUT_SEC` 預設 300 秒 | `EVALUATION_UNIVERSE_CRON` |
| 17:00 | `sr_analysis`（自選清單，前一日籌碼） | 待查（第六節的 live 前置查詢） | `SR_ANALYSIS_CRON` |
| 22:00 | `chip_daily_sync` | 約 4 分鐘 | `CHIP_SYNC_CRON`（repo 預設 21:00） |
| 23:00 | `sr_analysis_chip`（當日籌碼） | — | `SR_ANALYSIS_CHIP_CRON`（repo 預設 22:00） |

* repo 預設：`chip.sync.cron` 21:00、`sr_analysis.chip_cron` 22:00；`.env.example` ⛔ 沒有 `CHIP_SYNC_CRON`、`SR_ANALYSIS_CHIP_CRON` 是 22:00（`architecture.md`「晚間兩輪的時間」記的落差，原排在 T-076）。
* 前端是編進 backend image 的：評估標的池頁有一句使用者看得到的「每個交易日 16:00 更新這批標的的日 K」；排程頁、API client、`chipFreshness` 的註解寫 17:00／22:00／21:00。
* `scripts/test-deploy-sh.sh` 的 env_file 解析案例拿 `.env.example` 比對 `EVALUATION_UNIVERSE_CRON` 等於 `0 16 * * 1-5`（review 用暫存副本套用本案的 `.env.example` 改動，這一項會失敗）。
* `api-reference.md`「`POST /scheduler/sr-analysis/run`」寫「`job_runs.symbols_total` 會把跳過的扣掉」，但程式（I-092 之後）是自選清單的大小、跳過的⛔ 不扣；本案順手更正。

## 三、設計

**新的平日時刻表（live 與 repo 預設相同）**

| 時間 | 排程 | 先後限制與理由 |
|---|---|---|
| 15:00 | `daily_close`＋`sr_zone_verify` | 不變 |
| ~~**19:00**~~ | `sr_analysis` | ⚠️ **v1.3 的錯誤假設**：「用 15:00 `daily_close` 入庫的當日日 K」——15:00 只拿得到一部分，v1.4 改到 20:30（第十一節） |
| **19:30** | `evaluation_universe_sync`，接著 `candle_gap_detection` | 處理評估池；~~⛔ 沒有下游依賴（晚間排程的母體都是自選清單，⛔ 不讀評估池的日 K）~~（v1.4 更正：讀的母體是自選清單沒錯，但自選股 15:00 拿不到的當日日 K 是這一輪寫進去的，`sr_analysis` 依賴它）；⛔ 不在自動重跑（`job_retry`）的範圍、⛔ 沒有截止時刻；固定跳過今天已有日 K 的標的；最長約 26.5 分鐘＋缺漏偵測預算 5 分鐘，最晚約 20:02 結束，在 22:00 籌碼採集前、⛔ 不搶 FinMind 的請求額度 |
| 22:00 | `chip_daily_sync` | repo 預設改成 22:00（對齊 live） |
| 22:30 | `sr_evaluation`（live 停用） | 不變，仍晚於籌碼採集 |
| 23:00 | `sr_analysis_chip` | repo 預設改成 23:00；仍晚於籌碼採集 1 小時 |

* ~~**為什麼 `sr_analysis` 排在 `evaluation_universe_sync` 前面**~~（v1.4 撤回，見第十一節）：前者是自選清單（11 檔）的 production 分析，收盤後愈早有一份愈好；後者只補評估池的日 K。
  兩者用的資源不同（python-server 計算 vs FinMind 請求），就算重疊也⛔ 不互相阻擋；但 `sr_analysis` 實際耗時要在 live 前置查詢確認（第六節），超過 25 分鐘就停下回報、重新選時間。
* **避開部署窗口**（複審要求）：部署窗口是平日 14:05～14:50 與 15:12～15:50；新時刻 19:00～約 20:02 都在窗口之外。
  ⛔ 不因此省略任何部署的前置檢查：`deploy.sh` 照舊檢查回測，部署指令照舊在停機前確認 `job_runs` ⛔ 沒有 `running`（指令自動判斷，不成立就不執行）。
* **重的作業的時段**（`development-workflow.md` 給 `RACE=1` 等用的「平日 17:05～22:00」，review P3）：
  * 平日 15:05～18:55：開始前確認當天的 `daily_close`、`sr_zone_verify` 都已結束、`job_runs` ⛔ 沒有 `running`，預計 18:55 前結束；
  * 平日 **20:00 是最早的檢查時間、⛔ 不是安全起點**：確認當天的 `evaluation_universe_sync` 與 `candle_gap_detection` 兩筆都已結束、`job_runs` ⛔ 沒有 `running` 才開始，預計 21:55 前結束；
  * 週末照舊（避開每天 06:30、07:00 的主檔同步與終止上市對帳）。
* **代價**：收盤後第一份 SR 分析晚 2 小時（17:00 → 19:00）；23:00 那輪不受影響。

## 四、上線順序：先切 `.env`（只重建 backend）、之後再上新 image（review P2-1、P2-2）

兩件事各自生效、各自回滾：

| | 改什麼 | 什麼時候生效 | 影響 |
|---|---|---|---|
| **A. `.env` 切換** | live scripts 目錄 `.env` 的 `SR_ANALYSIS_CRON`、`EVALUATION_UNIVERSE_CRON` | 只重建 backend 之後 | **排程時刻**（live 的時刻只由 `.env` 決定，repo 預設對 live ⛔ 沒有作用） |
| **B. 新 image** | repo 的預設值、前端的文字與註解、文件 | 之後一次一般部署（`./deploy.sh`） | 前端顯示、dev 與新環境的預設；live 的排程時刻⛔ 不變 |

⚠️ **歷史規則（v1.2～v1.3，T-094 版 `deploy.sh` 之前）**：v1.4 的切換與部署照 `development-workflow.md`「只改 live 的環境變數」——先只重建 backend 切換 `.env`、確認生效，
再於同一個窗口跑 `./deploy.sh`（T-094 版在 `down` 之前會複查時段與排程，2026-12-04 就是這樣做，見 11.4）。下面是當時的規則與理由，留作紀錄。

**（當時）順序固定先 A、後 B；⛔ 不在同一個部署窗口「先改 `.env` 再跑 `./deploy.sh`」**（v1.1 的建議做法撤回）：
`deploy.sh` 在 build 之後、`down` 之前只複查回測，⛔ 沒有複查時段與執行中的排程，而 build 的耗時沒有上限——15:49 開始部署、build 超過 11 分鐘時，舊容器仍會在 16:00 啟動日 K 維護，`down` 就會打斷它。
A 只重建 backend、⛔ 不 build，從最後一次檢查到停機只有幾秒，檢查可以接在實際停機點上；A 做完之後 14:00～19:00 只剩 15:00 的收盤批次，B 的部署就有 3 小時以上的餘裕。
⛔ 不反過來（先 B 後 A）：那段期間頁面寫 19:30、實際仍是 16:00，而且是新文字錯，比較難察覺。

**A. `.env` 切換**（第五節的窗口內；一支指令依序做，任何一步不成立就停下）：
1. 唯讀前置：時刻在第五節的窗口內；`job_runs` ⛔ 沒有 `running`；正在跑的 backend 容器的 image 等於 `stock_trading-backend` tag 的 image
   （不同時 `--no-build` 會順便換程式，⛔ 不做——例如上一次部署在 `down` 前失敗、`latest` 已經被 build 改掉）；兩個鍵在 `.env` 裡各剛好 1 行；
   記下兩個鍵的舊值、其餘排程鍵與「其餘整份 env」的 sha256（⛔ 不印其他 env 的值）。
2. 備份 `.env` 成 `.env.bak-日期時間`（已存在就整串停下）→ 替換兩個鍵 → 核對：兩個鍵是新值、權限仍是 600、除了這兩行其餘跟備份相同。
3. **緊接在重建之前再查一次**時段與 `job_runs` ⛔ 沒有 `running`（跟重建之間只隔幾秒）→ `docker compose -f compose.yml --project-directory "$PD" up -d --no-build --no-deps backend`。
4. 重建後核對（第六節）：image 跟重建前相同；容器的有效設定是新值；其餘排程鍵與其餘 env 的 sha256 跟切換前相同；log ⛔ 沒有 `cron register failed`；backend `/health` 正常。

**B. 新 image**（A 驗收之後的一般部署；沿用現有 `deploy.sh`，用人工流程補上它⛔ 沒有的檢查）：
* **時段**：15:12～15:50 開始（當天 `daily_close`、`sr_zone_verify` 已成功）。A 之後下一個排程是 **19:00 的 `sr_analysis`**（⛔ 不是 19:30 的日 K 維護），
  所以**目標是 19:00 之前 backend 恢復、排程註冊完成**（log 有 `scheduler started`、⛔ 沒有 `cron register failed`）。
* **中止點**：**18:40 還沒看到 `==> down` 就按 Ctrl+C**（還在 `down` 之前），接著照失敗表處理（先核對回滾清單，見下）。
* **部署期間的管控**：開始前，部署指令自動確認 `job_runs` ⛔ 沒有 `running`（不成立就⛔ 不執行）；部署期間⛔ 不從前端或 API 手動觸發任何排程、回測或資料作業（由專人告知使用者暫停）。
  `deploy.sh` 照舊在開始前與 `down` 前查回測。
* **停機之後仍跨過觸發時刻**（backend 在 19:00 或 19:30 之後才恢復）：照第五節逐支判定，t 用 backend 恢復、排程註冊完成的時刻。
  例：19:10 才恢復 → `sr_analysis`（T 是 19:00 ≤ t、當天沒有紀錄）補跑；`evaluation_universe_sync`（T 是 19:30 > t）照常觸發，⛔ 不用補。
* ⚠️ `deploy.sh` 在 `down` 之前⛔ 不複查時段與執行中的排程是一般部署都有的缺口（⛔ 不只本案）；本案用上面的人工條件承接，要不要讓 `deploy.sh` 自動複查另外立項由使用者決定，本案⛔ 不改 `deploy.sh`。

**回滾之前先核對回滾清單是不是這一次的**：`deploy.sh` 拿到部署鎖之後才留回滾目標、寫回滾清單；在那之前停下（預檢、鎖、未完成標記、健康門檻、打標籤失敗等）時，
`.deploy-rollback` 仍是**上一次**部署的清單，這時跑 `--rollback` 會把目前正常的服務換成更舊的 image（review 用假 docker 重現）。所以：
* 部署前記下三個服務正在跑的 image ID（部署指令的前置會印出）；部署時記下 `deploy.sh` 印的 `run_id`（`部署鎖：…（run_id …）` 那行）。
* 要回滾之前，`.deploy-rollback` 的第一行 `run_id` 要等於這一次的 `run_id`，而且清單的三個 image ID 等於部署前記下的三個；兩項都符合才 `./deploy.sh --rollback`。
* **不符合**（這一次還沒寫清單）：這一次還⛔ 沒有改 `latest`／`previous`、⛔ 沒有 build、⛔ 沒有動容器（打回滾標籤到一半失敗時可能多了幾個這一次的 `rb-<run_id>` 標籤，⛔ 不影響服務）——**保留現況、⛔ 不回滾**；核對三個容器仍在部署前的 image、`latest` 也還指著它們，查明停下的原因。

**失敗與回滾：依停機前後處理**

| 狀況 | 當下的狀態 | 處理 |
|---|---|---|
| A 在重建**之前**任何一步不成立 | 容器沒動、仍用舊排程；`.env` 可能已改成新時刻 | **只還原 `.env`**：把備份複製回去（權限 600），核對跟備份的 sha256 相同；⛔ 不重建。不還原的話，下一次任何重啟都會切換 |
| A 重建失敗，或重建後的核對不符 | backend 可能已用新 `.env` 起來，或沒起來 | 還原 `.env`，再只重建一次 backend（image 沒變：A ⛔ 沒有 build，`latest` 仍是重建前核對過的那個），核對舊值生效、`/health` 正常 |
| B 在寫回滾清單**之前**停下 | 清單仍是上一次的；這一次⛔ 沒有改 `latest`／`previous`、⛔ 沒有 build、⛔ 沒有動容器 | **保留現況、⛔ 不回滾**（核對見上）；查明原因再重新部署 |
| B 在寫清單之後、`down` **之前**失敗（含 Ctrl+C） | 舊容器照跑（排程已是 A 的新時刻）；`latest` 可能已被 build 改成新 image | 核對清單是這一次的之後 `./deploy.sh --rollback`：把 `latest` 改回清單（容器都還在清單的 image 上，走快速路徑、⛔ 不重建）。⛔ 不還原 `.env`（那是 A 的決定）。⚠️ 沒做這一步就不能再只重建 backend——`latest` 是新 image，會順便換程式；A 的前置核對也會擋下 |
| B 在 `down` **之後**失敗 | 服務可能是新 image 或部分停止 | 核對清單是這一次的之後 `./deploy.sh --rollback`：換回上一版 image、讀目前的 `.env`（新時刻）啟動；恢復的時刻跨過 19:00／19:30 時照第五節逐支判定 |
| 排程時刻本身有問題（只退 A） | — | 在第五節的窗口內，照 A 的步驟把 `.env` 換回備份（同樣做重建前的核對）、只重建 backend |
| A、B 都要退回（舊 image ＋ 舊 `.env`） | — | **先**核對清單是 B 那一次的、`./deploy.sh --rollback`（換回舊 image、`latest` 也改回；快速路徑⛔ 不重建，不會重新讀 `.env`），**再**在第五節的窗口內還原 `.env`、只重建 backend（重建前核對 image 等於 tag——此時 tag 已是舊 image）。順序反過來的話，`--rollback` 走快速路徑時⛔ 不會套用舊 `.env` |

## 五、切換日與回滾當天的判定（review P2-2、P2-3）

**可以切換或還原的時刻**（都要同時滿足：`job_runs` ⛔ 沒有 `running`、離任何排程時刻 10 分鐘以上、⛔ 不在 06:30～08:45 的自動重跑保護時段）：
* 平日 14:05～14:50、15:12～15:50（後者要 `daily_close`、`sr_zone_verify` 已成功）：**當天**的 16:00／17:00 還沒觸發，切換之後只會在 19:00／19:30 各跑一次；
* 平日 23:20 之後到隔天 06:20、週末（避開每天 06:30、07:00）：隔天才照新時刻。
* ⛔ **不在平日 15:50～20:05 之間切換或還原**。萬一非做不可（例如緊急還原），照下面的逐支判定處理。

**逐支判定**（每次切換或還原之後，兩支各自判斷；`sr_analysis` 舊 17:00／新 19:00，`evaluation_universe_sync`＋`candle_gap_detection` 舊 16:00／新 19:30）：

設 T 是**目前生效的 cron** 下這一支當天的觸發時刻，t 是改完、backend 重建好的時刻。

1. **t < T**：當天還會在 T 觸發，⛔ 不用補。若當天已經在另一個時刻跑過，T 那輪是重跑：`sr_analysis` 以「已分析過今日 K 棒」全部跳過（`analyzed` 0）、
   `evaluation_universe_sync` 多數標的以「今天已有日 K」跳過、缺漏偵測再跑一次；無害，照實記錄。
2. **t ≥ T**：當天⛔ 不會再觸發，看當天這一支的 `job_runs`：

| 當天的紀錄 | 處理 |
|---|---|
| 沒有 | 手動補跑一次 |
| `success` | ⛔ 不用補。`sr_analysis` 另看 log 的 `sr analysis done`：`analyzed` 是 0、而 `skipped` 的原因⛔ 不是資料上的理由（例如 `daily_close` 已成功卻全部「最新 K 棒不是今天」）時，停下查明 |
| `partial`、`failed` | 手動補跑一次：兩支都會跳過已完成的部分（`sr_analysis` 跳過已分析的、`evaluation_universe_sync` 跳過今天已有日 K 的），只做剩下的。補跑仍是 `partial`／`failed` 就停下查明，⛔ 不再重試 |
| `aborted`（被重建打斷） | 同上，手動補跑一次 |
| `candle_gap_detection` 是 `partial`、原因只有 `2867`（I-113） | 已知狀況，⛔ 不用補 |
| `candle_gap_detection` 其他的 `partial`／`failed`，或沒有紀錄但 `evaluation_universe_sync` 有 | 手動補跑 `evaluation_universe_sync` 一次（手動觸發同樣會在尾端跑缺漏偵測；日 K 都已存在時大多跳過） |

* 手動補跑的端點：`POST /scheduler/sr-analysis/run`（不帶 `with_chip`，不含籌碼那輪）、`POST /scheduler/evaluation-universe-sync/run`。
  `evaluation_universe_sync` 要在 22:00 籌碼採集前結束（⛔ 不搶 FinMind 的請求額度）；`sr_analysis` 要在 23:00 含籌碼那輪之前結束（兩輪共用執行所有權，撞到會 409 或該輪 `failed`）。
* 例：16:30 還原（回 16:00／17:00）、16:40 重建好：`evaluation_universe_sync` 的 T 是 16:00 ≤ t，當天沒有紀錄（新時刻 19:30 還沒到）→ 補跑；`sr_analysis` 的 T 是 17:00 > t → 17:00 照常觸發，⛔ 不用補。
* 例：19:10 緊急還原、19:20 重建好：`sr_analysis` 的 T 是 17:00 ≤ t，當天有 19:00 那筆 → 照上表看狀態；`evaluation_universe_sync` 的 T 是 16:00 ≤ t，當天沒有紀錄（19:30 不會再觸發）→ 補跑。
* 漏跑沒補的後果：`evaluation_universe_sync` 隔天會往回補 `EVALUATION_UNIVERSE_DAYS` 天，⛔ 不會留下永久缺口；`sr_analysis` 不含籌碼那輪⛔ 不會在隔天補回來（隔天分析的是下一根日 K），只剩 23:00 那輪。

## 六、測試與驗收（review P2-3）

**repo（dev）**
* `backend/scripts/test.sh` 全過；`-check-config`（設定契約）對新的預設值通過。
* `scripts/test-deploy-sh.sh`：env_file 解析案例的預期改成新值，並把**四個 cron**（`EVALUATION_UNIVERSE_CRON` `30 19 * * 1-5`、`SR_ANALYSIS_CRON` `0 19 * * 1-5`、
  `CHIP_SYNC_CRON` `0 22 * * 1-5`、`SR_ANALYSIS_CHIP_CRON` `0 23 * * 1-5`）都列進預期，全過。
* 四個 cron 在 `config.yaml`、`config.go`、`.env.example`、`docker-compose.dev.yml` 四處一致（逐一核對，列進驗收紀錄）。
* dev compose 起 backend：容器的有效設定（`docker inspect` 的環境變數；沒帶的鍵看 `config.yaml`）是新值；啟動 log ⛔ 沒有 `cron register failed`。
  ⚠️ `/scheduler/status` 只回最近一次執行紀錄、成功註冊⛔ 不逐項記 cron，⛔ 不拿它當設定已生效的證據。
* 前端：型別檢查與單元測試通過（只改文字與註解）。
* `scripts/check-doc-refs.py` 0 問題；文件裡⛔ 沒有殘留的舊時刻（grep 16:00／17:00／21:00 與這幾支排程同時出現的行，逐一確認是歷史紀錄）。

**live（指令另給，專人執行；前置條件由指令自動判斷）**
* 前置（唯讀）：`sr_analysis` 與 `evaluation_universe_sync` 最近 7 個交易日的耗時；live `.env` 裡兩個鍵目前的值（只印這兩個鍵）；`job_runs` ⛔ 沒有 `running`；時刻在第五節的窗口內。
* 切換後立即：
  * 容器的有效設定：`docker inspect` 的 `SR_ANALYSIS_CRON`、`EVALUATION_UNIVERSE_CRON` 是新值，其餘排程鍵與「其餘整份 env」的 sha256 跟切換前相同；
  * log ⛔ 沒有 `cron register failed`；走只重建 backend 的路徑時，image 跟重建前相同。
* 第一個切換後的交易日（實際觸發）：
  * `job_runs`：15:05～18:55 只有 15:00 的收盤批次；`sr_analysis` 在 19:00:0x 開始、`evaluation_universe_sync` 在 19:30:0x 開始、接著 `candle_gap_detection`，三筆都已結束；
  * `sr_analysis`：⛔ 不能只看 `success`——全部跳過也會記 `success`。看 log 的 `sr analysis done`（`total`、`analyzed`、`skipped`、`failed`）與每一筆 `sr analysis skipped` 的 `reason`：
    正常是 `analyzed` 等於自選清單裡今天有日 K 的檔數（11 檔都有就是 11）、`failed` 0；`skipped` 的原因只能是「最新 K 棒不是今天」這類資料上的理由；
  * `evaluation_universe_sync`：`success`、`symbols_total` 135、耗時跟 16:00 時代同一量級；`candle_gap_detection` 照舊是 `2867` 的 `partial`（I-113）；
  * 23:00 `sr_analysis_chip` 照常。
* 新 image 上線後：評估池頁顯示新的文字；前端入口檔名會變。

## 七、受影響的檔案、模組與資料流

* 設定：`backend/config.yaml`（四個 cron 與晚間兩輪的說明註解）、`backend/internal/config/config.go`（四個 `SetDefault`）、`.env.example`（三個鍵改值、補 `CHIP_SYNC_CRON`，說明註解）、
  `docker-compose.dev.yml`（`EVALUATION_UNIVERSE_CRON`、`SR_ANALYSIS_CRON`、`SR_ANALYSIS_CHIP_CRON` 的預設值；有 `CHIP_SYNC_CRON` 的話一併）。
* 前端：`EvaluationUniverse.svelte` 的說明文字改成「每個交易日晚間（預設平日 19:30）」；`Scheduler.svelte`、`lib/api/scheduler.ts`、`lib/utils/chipFreshness.ts` 的註解。
* 測試：`scripts/test-deploy-sh.sh`（env_file 解析的預期，第六節）。`contract_test.go`、`scheduler_test.go`、`candle_gap_detection_test.go` 裡的 `0 16`／`0 17`／`0 22` 是測試資料、⛔ 不是在驗預設值，⛔ 不改。
* 文件：`architecture.md`（批次需求表、現況職能表、「晚間兩輪的時間」改成新時刻表並刪掉「repo 預設還沒跟上」、日 K 維護的標題、SR 分析兩輪的說明）、
  `api-reference.md`（手動端點與 SR 分析兩輪的時間；更正 `symbols_total` 的說法）、`development-workflow.md`（重的作業的時段、live 批次時刻、`python-server` 依賴的排程）、
  `sr-zone-scoring.md`（兩輪的時間）、`evaluation-universe-selection-plan.md`（排程表註明後移）、`todo.md`（T-076 移除 ⑤）。
* 資料流：⛔ 沒有改變。只改觸發時刻；排程的輸入、輸出、母體都不變。

## 八、主要風險

* **live 改錯 `.env`**：先備份；兩個鍵各剛好 1 行才替換；改完核對新值、權限、其餘內容跟備份相同；重建後核對有效設定與其餘 env 的 sha256。不符時依第四節的失敗表處理（重建前只還原 `.env`）。
* **重建時打斷排程、或當天重跑或漏跑**：第五節的窗口與逐支判定；檢查由指令自動判斷，而且緊接在重建之前再查一次。
* **新 image 部署時打斷排程或跨過觸發時刻**：A 之後 15:12～19:00 ⛔ 沒有排程；目標 19:00 前恢復、18:40 人工中止點、部署期間⛔ 不手動觸發，跨過時照第五節補跑（第四節）。
* **用到上一次的回滾清單**：回滾前核對 `run_id` 與部署前的三個 image ID，不符就保留現況（第四節）。
* **`sr_analysis` 比預期久**：前置查詢若最長耗時超過 25 分鐘，停下回報、重新選時間。
* **A、B 之間頁面文字不對**：評估池頁仍寫 16:00，B 上線後更正；照實記錄。

## 九、完成後要歸檔的位置

* `architecture.md`「晚間兩輪的時間」改寫成平日批次的時刻表（含先後限制與為什麼這樣排）。
* `development-workflow.md`：重的作業的時段（含 20:00 是最早檢查時間）、live 批次時刻表、切換排程時刻的窗口與漏跑處理（併進「只改 live 的環境變數」）。
* `todo.md` T-076：移除 ⑤（由本案完成），其餘照舊。

## 十、實作紀錄（2026-12-02，`init` 工作區、未 commit）

**改了什麼**（照第七節）
* 設定：`backend/config.yaml`、`config.go` 四個預設改成 `0 19`／`30 19`／`0 22`／`0 23`（平日）；`.env.example` 三個鍵改值、新增「籌碼同步排程」一節與 `CHIP_SYNC_CRON`；
  `docker-compose.dev.yml` 三個鍵的預設值（`CHIP_SYNC_CRON` 原本就⛔ 沒有在 dev compose，沿用 `config.yaml`）。說明註解一併改成新時刻與理由。
* 前端：評估池頁的文字改成「每個交易日晚間（預設平日 19:30）」；排程頁、API client、`chipFreshness` 的註解。`backend/internal/ui/dist` 重新 build（入口檔名改變，`dist` 照規則進版控）。
* 測試：`scripts/test-deploy-sh.sh` 的 env_file 解析案例把四個 cron 都列進預期。
* 文件：`architecture.md`「晚間兩輪的時間」改寫成「平日收盤後批次的時間」（時刻表、先後限制、沿革）；`api-reference.md`（兩個手動端點的時間；更正 SR 分析 `symbols_total` 的說法，
  補上判讀要看 log 的 `analyzed`／`skipped`）；`development-workflow.md`（重的作業的時段、「只改 live 的環境變數」補上切換窗口、逐支判定與先 `.env` 後 image、批次時刻清單）；
  `sr-zone-scoring.md`、`evaluation-universe-selection-plan.md`（加註、保留當初選 16:00 的分析）。

**跟第七節不同的地方（偏差，回報）**
1. **Go 的程式註解也改了**（第七節只列 `config.go`）：`config.go`、`api/handler/scheduler.go`、`analysis/event_timeline.go`、`scheduler/scheduler.go`、`scheduler/candle_gap_detection.go`
   裡寫「預設 21:00」「17:00 那輪」「16:00 這輪」的註解，不改會跟新預設矛盾。只改註解、⛔ 沒有改程式；SR 分析兩輪的稱呼改成「不含籌碼那輪／含籌碼那輪（預設 19:00／23:00）」，
   兩輪相隔從五小時改成四小時。`scheduler.go` 引用舊版註解原文的那一句（歷史）⛔ 沒有改；測試名稱裡的 `17:00` 是測試資料，照第四節⛔ 不改。
2. **多改了兩份文件**：`development-guide.md`、`chip-analysis-design.md` 寫籌碼採集「預設 21:00、repo 待 T-076 同步」，改成預設 22:00；
   兩處（含 `config.go` 的註解）舉例的多時段重試從 `0 18,20,22` 改成 `0 20,22`（18:00 會落回要空出來的時段）。
3. **前端 `dist` 要一起 commit**：計畫寫了「前端入口檔名會變」，但沒有列 `dist`；`frontend/scripts/test.sh` 的 dist 檢查要求新 bundle 進版控。

**驗證（dev）**
* `backend/scripts/test.sh`：17 個套件全過。
* `scripts/test-deploy-sh.sh`：通過 271、失敗 0（env_file 解析案例含四個 cron 的新值）。
* `frontend/scripts/test.sh`：`svelte-check` 0 錯誤 0 警告；vitest 26 個檔、206 項全過；`vite build` 成功（dist 未納入版控的提醒是預期的，見偏差 3）。
* 四個 cron 在 `config.yaml`、`config.go`、`.env.example`、`docker-compose.dev.yml` 一致（dev compose ⛔ 沒有 `CHIP_SYNC_CRON`，用 `config.yaml`）。
* dev 實跑（重新 build dev backend，`EVALUATION_UNIVERSE_ENABLED=true`、`SR_ANALYSIS_ENABLED=true` 啟動）：容器的有效設定是新值；log 有 `scheduler started`、`cron register failed` 0；
  `/scheduler/status` 的 `evaluation_universe_sync`、`sr_analysis`、`sr_analysis_chip` 是 `never_run`（已註冊、還沒跑；cron 錯的話會是 `disabled`），`chip_daily_sync` 已註冊；
  `-check-config` `config ok`。驗完把 dev 的 backend 容器改回預設設定（兩個開關 `false`）、整個 dev stack 停回原狀。
* `scripts/check-doc-refs.py` 0 問題；`git diff --check` 通過。文件裡剩下的 16:00／17:00 是歷史紀錄（I-074、I-131 的量測、2026-08 的實例）。

**live 的 A：`.env` 切換（2026-12-02 17:36，live 由專人操作）**
* ⚠️ **跟第五節不同（使用者裁決）**：在禁止切換的平日 15:50～20:05 之間切換（17:36）。使用者要求「現在就切」；照第五節逐支判定：
  `sr_analysis` 當天 17:00 已跑（`success`），t＜19:00 → 19:00 會再跑一次（預期以「已分析過今日 K 棒」全部跳過）；`evaluation_universe_sync` 當天 16:00 已跑（`success`），
  t＜19:30 → 19:30 會再跑一次（預期幾乎全部以「今天已有日 K」跳過），缺漏偵測再跑一次。⛔ 不會漏跑。腳本的時間閘門因此設成 17:12～18:50（17:00 那輪之後 10 分鐘、19:00 之前 10 分鐘）。
* 前置（17:35，唯讀）：⛔ 沒有 `running`；當天 15:00 收盤批次、16:00 日 K 維護（25:49）、16:25 缺漏偵測（`partial`）、17:00 `sr_analysis`（1:30）都已結束；
  最近 8 個交易日 `sr_analysis` 1:06～1:54、`evaluation_universe_sync` 25:07～26:28（`sr_analysis` 遠低於 25 分鐘的門檻）；兩個鍵在 `.env`（`compose.yml` ⛔ 沒有）、權限 `600 app`；
  backend 跑的 image 等於 `latest`（`542dcb56ec58`）。
* 切換（`t093_switch.sh`，sha256 `521352cf…`；repo 外 `~/t093_switch/`，先用假 docker 測過正常與 7 種停下／還原的情況）：兩道閘門都通過（17:36、running 0）；
  備份 `.env.bak-202612021736`（`3e22b4077b36`）；只重建 backend（17:36:59 啟動）；重建後 image 不變、容器的 `SR_ANALYSIS_CRON=0 19 * * 1-5`、`EVALUATION_UNIVERSE_CRON=30 19 * * 1-5`，
  其餘 env 的 sha256（`aea02b2b6a49`）跟切換前相同，`/health` 正常、⛔ 沒有 `cron register failed`，`switch rc=0`。
* ⚠️ **腳本的缺陷**：live `.env` 這兩行原本有行尾註解（`# 台北時區`、`# 台北時區，不含當日籌碼那輪`），腳本保留了引號寫法但整行換掉，**行尾註解被拿掉**。
  值與容器讀到的設定都正確、⛔ 不影響排程。
  **17:45 補回**（只改 `.env`、⛔ 沒有重建）：先備份成 `.env.bak-202612021745c`，兩行都剛好對得上、改完剛好動到這兩行才寫回；
  `.env` 兩行恢復成 `EVALUATION_UNIVERSE_CRON="30 19 * * 1-5"  # 台北時區`、`SR_ANALYSIS_CRON="0 19 * * 1-5"       # 台北時區，不含當日籌碼那輪`，權限 `600 app`；
  `docker compose … config` 解析出的值是 `30 19 * * 1-5`、`0 19 * * 1-5`（註解⛔ 沒有混進值；也先在 dev 用 compose 5.7.0 確認過這種寫法），容器的設定⛔ 沒有變。
  之後改 `.env` 的指令要保留行尾註解（只換引號裡的值）。
* **當晚的觸發（12-03 09:21 查，唯讀）**：符合第五節的逐支判定。12-02 18:55～22:55 的 `job_runs`：19:00 `sr_analysis` 只有一筆、`success`（`symbols_total` 11），
  log 的 `sr analysis done` 是 `analyzed` 0、`skipped` 11，原因全部是「已分析過今日 K 棒」（17:00 那輪 `analyzed` 11）；
  19:30 `evaluation_universe_sync` 只有一筆、`success`（135），log 是 `attempted` 0、`skipped` 134、`delisted` 1、`failed` 0（16:00 那輪是 `attempted` 128）；
  緊接的 `candle_gap_detection` 24 秒、`partial`（`2867` 的 11 月與 12 月，`issue.md` I-113，16:25 那輪也一樣）；22:00 `chip_daily_sync` `success`（11 檔，22:04 結束）；
  23:00 `sr_analysis_chip` `success`。整天的 log ⛔ 沒有 `cron register failed`。
* 第一個完整交易日（12-03）的實際觸發驗收：⛔ 不通過，見第十一節。
* **B（2026-12-03 14:24，跟 T-089 一起的一般部署 `1e90000`→`03b364e`；紀錄在 `git show 2962099:docs/plans/t087-migration-in-deploy.md` 第七節）**：`Config.Env` 雜湊部署前後都是 `1a4e704b7e99`，
  容器的 `SR_ANALYSIS_CRON` 仍是 `0 19 * * 1-5`、`EVALUATION_UNIVERSE_CRON` 仍是 `30 19 * * 1-5`（live 的 `.env` 蓋過 repo 的預設）；`cron register failed` 0；前端入口換成這一版。

**12-03 的觸發驗收**（12-04 09:20 查）：⛔ 不通過，`sr_analysis` 改 20:30，見第十一節。T-076 移除 ⑤、收斂本案改成等第十一節的驗收。

## 十一、v1.4 修訂：`sr_analysis` 改成 20:30（2026-12-04）

### 11.1 12-03 的觸發驗收（live 唯讀，12-04 09:20～09:22 查）

| 項目 | 結果 | 判定 |
|---|---|---|
| 15:05～18:55 | ⛔ 沒有任何批次 | 通過 |
| `sr_analysis` | 19:00:00 開始、1:29、`success`（11） | 時刻通過 |
| `sr analysis done` | `analyzed` 7、`skipped` 4（`2330`、`6243`、`3630`、`5490`，原因都是「最新 K 棒不是今天」）、`failed` 0 | **⛔ 不通過** |
| `evaluation_universe_sync` | 19:30:00 開始、25:49、`success`（135）；`attempted` 127、`skipped` 7、`delisted` 1、`failed` 0 | 通過（跟 16:00 時代同一量級） |
| `candle_gap_detection` | `partial`，`verification_unavailable: 2 筆驗不了`（I-113） | 通過 |
| 22:00 `chip_daily_sync`、23:00 `sr_analysis_chip` | `success`；23:00 那輪 `analyzed` 11、`skipped` 0 | 通過 |
| `cron register failed` | 0 | 通過 |

**原因**（自選清單 11 檔每一根日 K 的 `created_at`）：15:00 `daily_close` 只拿得到一部分當日日 K，其餘是日 K 維護那一輪才寫進來的——
12-01 有 7 檔、12-02 有 5 檔（16:0x～16:2x，當時日 K 維護在 16:00）、12-03 有 4 檔（`2330` 19:37:12、`3630` 19:46:00、`5490` 19:49:12、`6243` 19:51:36）。
12-03 的 `daily_close` 記 `success` 11／0、log ⛔ 沒有 `daily fetch failed`：上游還沒發布當天的 K 棒⛔ 不算失敗。
以前 17:00 的 SR 分析分析得到全部 11 檔，是因為 16:00 的日 K 維護先補上了；v1.3 第三節以為 SR 分析只用 15:00 的日 K、日 K 維護「沒有下游依賴」，把順序排反了。
`architecture.md`「live 實測：日常節省遠小於預期」早就記過 `3630`、`5490` 要到 16:1x 才拿得到，規劃時漏看。

**影響**：每天有幾檔的不含籌碼那輪從 17:00 延到 23:00（含籌碼那輪補上），19:00～23:00 之間這幾檔看到的是前一天的分析。⛔ 沒有資料錯誤。
同一個原因讓 15:00 的日 K 訊號用到前一天的 K 棒，補進 `issue.md` I-142（範圍比 `5490` 大）。

### 11.2 修改（使用者 2026-12-04 裁決：選 1、改 20:30、其他排程⛔ 不延後）

* `SR_ANALYSIS_CRON`：`0 19 * * 1-5` → **`30 20 * * 1-5`**（live `.env` 與 repo 預設）。日 K 維護正常約 19:56～20:02 結束，到 20:30 約半小時；順序回到以前的「日 K 維護 → SR 分析」。
* 其他排程⛔ 不動：

| 排程 | 時刻 | 為什麼⛔ 不動 |
|---|---|---|
| `evaluation_universe_sync`＋缺漏偵測 | 19:30 | 它就是補晚發布日 K 的那一輪；再延後只會把 SR 分析一起往後推 |
| `chip_daily_sync` | 22:00 | 依賴的是籌碼的發布時間，跟日 K 無關 |
| `sr_analysis_chip` | 23:00 | 要當日日 K（20:02 前已齊）與當日籌碼（22:00 採集）；12-03 那輪 11 檔都分析到 |
| `sr_evaluation` | 22:30（live 停用） | 跟這次無關 |
| 清晨的主檔同步、公司行動、終止上市對帳、自動重跑 | 06:30～08:45 | 自動重跑只管早上兩支 |
| `deploy.sh` 的 `DEPLOY_WINDOWS` | `1-5 1512-1550 1850 after_close` | 恢復期限 18:50 原本保護 19:00 的 SR 分析；現在晚上第一支是 19:30 的日 K 維護，18:50 只是更保守。第二段最晚可停機的時點由時段結束決定（15:50:52），⛔ 不受影響。⛔ 不改 `deploy.sh` |

* ⚠️ 仍然只是時間錯開、⛔ 沒有先後鎖：日 K 維護拖過 20:30 時，還沒補到的標的照樣跳過，由 23:00 那輪補上（使用者選 1 時接受；改成「日 K 維護結束後接著跑」要改程式，⛔ 不在本案）。
* 自選股被評估池判成不合格（`evaluation-universe-selection-plan.md`「watchlist 的分級保留」）時，日 K 維護⛔ 不會補它——T-093 之前就是這樣，照實記錄。
* 連帶的時段：重的作業的晚間起點從 20:00 改成 **20:35**（`sr_analysis` 會用 python-server），要確認日 K 維護、缺漏偵測與 `sr_analysis` 三筆都已結束；
  改排程時刻的禁止時段從平日 15:50～20:05 改成 **15:50～20:40**（`development-workflow.md`）。

### 11.3 受影響的檔案

* 設定：`backend/config.yaml`、`backend/internal/config/config.go`（`SetDefault` 與註解）、`.env.example`、`docker-compose.dev.yml`；`scripts/test-deploy-sh.sh` 的 env_file 解析預期。
* 只改註解：Go（`analysis/event_timeline.go`、`api/handler/scheduler.go`、`scheduler/scheduler.go` 三處，兩輪相隔改成兩個半小時）、前端（`lib/api/scheduler.ts`、`lib/utils/chipFreshness.ts`、`routes/Scheduler.svelte`）。
* 文件：`architecture.md`（批次需求表、production 分析、時刻表、新增「為什麼 SR 分析排在日 K 維護之後」、兩輪共用所有權的相隔時間）、`api-reference.md`、`sr-zone-scoring.md`、
  `development-workflow.md`（只改 live 的環境變數、禁止時段、重的作業的時段、python-server 依賴）、`evaluation-universe-selection-plan.md`、`issue.md` I-142、`todo.md` T-093。

### 11.4 live 切換（A'：只改 `.env` 一行、只重建 backend；指令另給，專人執行）

照第四節 A 的步驟，差別只有一個鍵：
1. 唯讀前置（指令自動判斷，不成立就停）：時刻在下面的窗口內；`job_runs` ⛔ 沒有 `running`；backend 容器的 image 等於 `stock_trading-backend` tag；`SR_ANALYSIS_CRON` 在 `.env` 剛好 1 行、目前是 `0 19 * * 1-5`；
   記下其餘排程鍵與其餘整份 env 的 sha256（⛔ 不印值）。
2. 備份 `.env` 成 `.env.bak-日期時間`（已存在就停）→ **只換引號裡的值、保留行尾註解**（v1.3 A 的缺陷）→ 核對新值、權限 600、除了這一行其餘跟備份相同。
3. 緊接在重建之前再查一次時段與 `running` → 只重建 backend。
4. 重建後：image 不變；容器的 `SR_ANALYSIS_CRON` 是 `30 20 * * 1-5`；其餘排程鍵與其餘 env 的 sha256 跟切換前相同；`cron register failed` 0；`/health` 正常。

**窗口**：平日 14:05～14:50、15:12～15:50（後者要當天 `daily_close`、`sr_zone_verify` 已成功）——當天 19:00 還沒觸發，改完只在 20:30 跑一次；或平日 23:20 之後到隔天 06:20、週末（避開 06:30、07:00）——隔天才照新時刻。
⛔ 不在平日 18:50～20:40 之間切換；萬一非做不可，照第五節逐支判定（`sr_analysis` 舊 19:00／新 20:30，`evaluation_universe_sync` ⛔ 不變）。
**失敗與回滾**：照第四節失敗表的 A 列（重建前只還原 `.env`；重建後不符就還原 `.env` 再只重建一次）；事後要退回 19:00 也在上面的窗口內照同樣步驟。
**repo 預設**跟下一次一般部署（`./deploy.sh`）上線；live 的時刻只由 `.env` 決定，⛔ 不等部署。
**部署的順序**照 `development-workflow.md`「只改 live 的環境變數」（⛔ 不照第四節的歷史規則）：2026-12-04 14:10 切換成功（備份 `.env.bak-202612041410`，其餘 env 的 sha256 不變）之後，
同一個窗口 14:11 跑 `./deploy.sh` 上 `8b18e53`，rc 0、設定鍵的雜湊前後相同。

### 11.5 驗證

* dev：`backend/scripts/test.sh`、`scripts/test-deploy-sh.sh`、`frontend/scripts/test.sh`（只改註解，`dist` 應該⛔ 沒有變）；四處預設一致；dev backend 起來時容器的設定是新值、`cron register failed` 0；`check-doc-refs` 0 問題。
* live，切換後的第一個交易日（20:40 之後查）：
  * `sr_analysis` 在 20:30:0x 開始、已結束；當天 15:05～20:29 只有 15:00 收盤批次與 19:30 的日 K 維護、缺漏偵測；
  * 日 K 維護在 20:30 之前結束；
  * `sr analysis done` 的 `analyzed` 等於自選清單裡 20:30 時已有當日日 K 的檔數（11 檔都有就是 11）、`failed` 0；被跳過的只能是 20:30 時還⛔ 沒有當日日 K 的標的（用日 K 的 `created_at` 對照）；
  * 22:00、23:00 照常，`cron register failed` 0。
* 通過後：T-076 移除 ⑤、本案進收斂（第九節的歸檔位置加上 `architecture.md`「為什麼 SR 分析排在日 K 維護之後」）。

### 11.6 實作紀錄（2026-12-04，`init` 工作區、未 commit）

* repo 照 11.3 改完；四處預設一致（`config.yaml`、`config.go`、`.env.example`、`docker-compose.dev.yml` 都是 `30 20 * * 1-5`）。
* `backend/scripts/test.sh` 全過；`scripts/test-deploy-sh.sh` 通過 407、失敗 0；`frontend/scripts/test.sh`：`svelte-check` 0／0、vitest 29 個檔 267 項全過、`dist` ⛔ 沒有變（只改註解）。
* dev 實跑：重新 build dev backend、`SR_ANALYSIS_ENABLED=true`、`EVALUATION_UNIVERSE_ENABLED=true` 啟動；容器的 `SR_ANALYSIS_CRON=30 20 * * 1-5`、`EVALUATION_UNIVERSE_CRON=30 19 * * 1-5`、
  `SR_ANALYSIS_CHIP_CRON=0 23 * * 1-5`；log 有 `scheduler started`、`cron register failed` 0；`-check-config` `config ok`。驗完 backend 改回預設（兩個開關 `false`）、dev stack 停回原狀。
* `check-doc-refs` 0 問題；`git diff --check` 通過。
* live 切換腳本 `t093v14_switch.sh`（repo 外 `~/t093_v14/`，sha256 `6190c052…`）：用假 docker 跑過 18 種情況——三個平日窗口與週末放行；15:30 收盤批次未成功、19:00、週末 07:00、
  `running`、重建前第二次檢查出現 `running`（還原 `.env`、⛔ 沒有重建）、image 不等於 tag、容器已是新值、`.env` 沒有引號，都在動 `.env` 之前或重建之前停下；
  重建失敗、`/health` 不正常、`cron register failed`、重建後 image 不同，都還原 `.env` 再只重建一次；雙引號帶行尾註解與單引號沒有註解兩種寫法都只換值。


## 版本紀錄

| 版本 | 日期 | 內容 |
|---|---|---|
| v1.0 | 2026-12-02 | 初版：`sr_analysis` 19:00、`evaluation_universe_sync` 19:30；repo 預設晚間兩輪對齊 live（T-076 範圍 B）；納入 12-02 複審對部署窗口與停機前確認的要求 |
| v1.1 | 2026-12-02 | 併入 review：① 第四節 `.env` 切換與新 image 的上線順序、各自的回滾，只重建 backend 前核對 image 等於 tag；② 第五節切換窗口、禁止時段、重跑與漏跑的判定與補跑；③ 第六節驗收改看容器有效設定與實際觸發、SR 分析看 `analyzed`／`skipped`／原因，`test-deploy-sh.sh` 與四個 cron 列入驗收；④ 20:00 改成最早的檢查時間。另記 `api-reference.md` 的 `symbols_total` 說法與程式不符，本案順手更正 |
| v1.2 | 2026-12-02 | 併入 v1.1 review：① 撤回「同一窗口先改 `.env` 再部署」——`deploy.sh` 在 `down` 前⛔ 不複查時段與排程；改成先 A（只重建 backend、檢查緊接在重建前）、後 B（15:12～15:50 部署，A 之後到 19:00 ⛔ 沒有排程，另訂 18:40 人工截止）；② 失敗與回滾依停機前後處理，A、B 都要退回時先 `--rollback` 再還原 `.env`；③ 漏跑改成逐支判定（目前生效的觸發時刻 vs 改完的時刻，再看當天紀錄），列出 `partial`／`failed`／`aborted` 與缺漏偵測的處理 |
| v1.3 | 2026-12-02 | 併入 v1.2 複審：B 的保護對象改成 19:00 的 `sr_analysis`——目標 19:00 前恢復與註冊、保留 18:40 中止點、部署期間⛔ 不手動觸發、跨過觸發時刻照第五節補跑；回滾前核對 `.deploy-rollback` 的 `run_id` 與部署前的三個 image ID，清單不是這一次的就保留現況、⛔ 不回滾 |
| v1.3（複審通過） | 2026-12-02 | 複審通過，可進實作；標題的版本號更正為 v1.3 |
| v1.3（實作） | 2026-12-02 | 第十節記實作與 dev 驗證；三個偏差（Go 註解、兩份文件、前端 dist） |
| v1.3（B） | 2026-12-03 | 第十節記 B：12-03 14:24 一般部署，兩個 CRON 與 `.env` 的鍵⛔ 沒有變 |
| v1.4 | 2026-12-04 | 12-03 觸發驗收⛔ 不通過（19:00 那輪 4 檔沒有當日日 K）；使用者裁決 `sr_analysis` 改 20:30、其他排程⛔ 不動；第三節標出 v1.3 的錯誤假設，新增第十一節（原因、切換、驗收） |
