# ISSUE：遇到的問題與已知限制

記錄實際發生過的 bug、矛盾結果、文件/程式碼不一致，以及設計上刻意接受的
限制。跟「想做的優化」無關的項目放這裡；未來想做的功能擴充記錄在
[todo.md](./todo.md)。

## 使用說明

- **狀態**：`待修復` / `修復中` / `待執行` / `已修復` / `已實作／待 review` / `待決策` /
  `已知限制（不計畫修復）`
  - `已修復` 與 `已實作／待 review` 的差別是**有沒有經過 review**：改完先標後者並保留
    修復方式與計畫書，review 通過才收斂移除（見下方「移除條目前要先反轉依賴」）。
  - `待決策`用於**還不知道要不要修**的項目——需要先取得外部事實（上游狀態、實測數據）
    才能決定處置方向。它與`待修復`的差別是後者已經確定要修、只是還沒動工。
  - `待執行`（沿用 [`todo.md`](./todo.md) 的同名定義）用於**處置已定、只剩明確動作沒做**
    的項目：判準與步驟都寫完了，剩下的是照做。它與`待修復`的差別是後者的內容仍在描述
    一個要修的行為，前者的內容已經是一份可以直接執行的步驟。
  - `已知限制`後面用括號寫清楚是哪一種（不計畫修復／操作程序上避免／部分已解等），
    這是既有慣例。
- **嚴重度**：`高`（結果矛盾/資料錯誤）/ `中`（誤導但不影響核心功能）/
  `低`（文件或註解落後，不影響 runtime）
- 新增項目時往下加一筆，編號遞增（`I-0xx`）。修復後若仍需短期追蹤，先把「狀態」改成
  `已修復` 並補上「修復方式」；若修復紀錄已移到對應主題文件或 review 文件，
  則可從本清單移除。
- **編號只增不重用。** 已移除的條目編號不得再發給新問題——程式碼註解與其他文件會留著舊 ID，
  重用會讓兩件無關的事共用一個代號。**`I-070` 已經發生過一次**（先發給 T-045 的事件鏈墓碑，
  移除後又發給 T-040 的 `keep_symbols` 靜默丟棄，兩筆現在都已收斂），
  見 `todo.md` T-045 那段的註記。
- **下一個新編號從 `I-143` 起算。**（**I-142 於 2026-12-03 發出**——I-140 的 F 對照換版前的 `daily_close` 訊號時發現：上游日 K 晚發布的 `5490`，`daily_close` 用前一天的 K 棒重送 `pre_market` 已經送過的訊號；使用者要求立案。**I-100、I-103、I-115、I-139 於 2026-12-02 收斂**——review 確認。I-139（live 2026-11-27 上版；週末與第一個交易日的確認通過，平日休市的分支由 dev 實跑涵蓋）：現況在 `architecture.md`「休市日的行為（I-139）」、`architecture/data-pipeline.md`「休市日的閘門（I-139）」、`development-workflow.md`「颱風假的手動休市（I-139）」。I-103（與 `todo.md` T-088 合併；live 2026-11-21 上版，封存的 275 輪、3,025 筆逐檔紀錄對帳缺漏與不一致都是 0）：現況在 `yahoo-intraday-integration.md`「逐檔結果、能不能評估與存證（T-088＋I-103）」。I-100（三個關閉條件成立：跨日列身分一致、同一份凍結 bundle 的 D／D+1 結果完全相同、正式 bundle 可載入且竄改副本被拒）：現況在 `sr-zone-scoring.md`「Decision Replay 的 as-of 邊界」「Decision Replay 的可重現性：as-of、凍結 bundle 與三階段」與 `development-workflow.md`「Stage 0 的整包原子發布契約」。I-115（文件已補齊；使用者裁決 `--before-ref` **維持必填**）：現況在 `development-workflow.md`「I-074 Stage 1 的正式執行程序」。條目、I-100 內含的計畫與兩份計畫書原文見 `git show f664ced:docs/issue.md`、`git show f664ced:docs/todo.md`、`git show f664ced:docs/plans/i139-trading-calendar-scheduler.md`、`git show f664ced:docs/plans/t088-i103-intraday-data-availability.md`；**編號不回收**。**I-141 於 2026-12-02 收斂**——review 確認：live 2026-11-30 上版，首個完整交易日（12-01）的收盤批次、`sr_zone_verify` 與容器 log 都符合驗收條件（12-02 補做確認）。現況在 `architecture/data-pipeline.md`「讀不到自選清單：整輪記 failed（I-141）」；條目與計畫書原文見 `git show 79f6ef0:docs/issue.md`、`git show 79f6ef0:docs/plans/i141-watchlist-fetch-status.md`；**編號不回收**。**I-122、I-123 於 2026-11-30 收斂**——使用者裁決：I-123 的新版窗口（11-23～11-27）照 2026-11-27 定的新收斂標準（看得到、被吸收或可補救、⛔ 不造成錯的資料、重疊／卡住 0 且每次啟動都 `redis connected`）四項都成立；網路的根因（舊主機的 DNS 查詢逾時、IPv6 不可達）記成已知限制、⛔ 不再追查。I-122 的後續 I-123～I-126 都已收斂，一起收斂。現況在 `architecture/data-pipeline.md` 的「失敗後的自動重跑」「live 的觀察（2026-11-13～11-27，新主機）」與「程式註解裡的 I-123／I-124／I-125／I-126」，查證的做法在 `development-workflow.md`「live 排程失敗的唯讀查證」，證據的保留在同檔「作業資料的保留條件」（刪除時點由使用者決定）；`2867` 天天 `partial` 併進 I-113；條目與計畫書原文見 `git show 81deced:docs/issue.md`、`git show 81deced:docs/plans/i123-i126-job-retry.md`、`git show 81deced:docs/plans/i122-live-batch-failures.md`；**編號不回收**。**I-141 於 2026-11-24 發出**——I-139 實作時讀碼發現、dev 驗收後使用者裁決另立：盤前、收盤、籌碼同步讀不到自選清單時記成 `success`。**I-140 於 2026-11-24 發出**——T-088 的 live 同步驗證比對訊號量時發現盤中的 `SUPPORT_BOUNCE` 每天約 105～120 筆、佔全部訊號八成（使用者決定立 issue）。**I-139 於 2026-11-20 發出**——準備 T-088 上版時發現 scheduler 不認得休市日：平日的休市日照樣跑盤中與收盤排程。**I-137 於 2026-11-20 收斂**——review 確認，live 2026-11-20 上版（`03e7028`→`31e5566`），部署前的唯讀盤點依現存資料重建 9 筆任務，未發現截斷（K 棒被刪掉或事後改寫無法還原，見 `database-schema.md`），上版後的實跑與 live 畫面確認都通過。現況規格在 `architecture.md` 的回測流程（依日期範圍取資料、暖身、交易與統計起點、任務上限、日期驗證、backtrader 限單檔、資料不足、前端、程式註解裡的 I-137）與「寫入失敗的一致性契約」的 `backtest_jobs.error`、`database-schema.md` 的 `backtest_results`（`data_coverage` 的格式、新舊界線與部署前的盤點、回滾）與 `backtest_jobs` 的 schema 時序、`api-reference.md` 的回測端點、`development-workflow.md` 的 `BACKTEST_MAX_SYMBOLS` 與 `check-backtest-contract.py`、`backtest-modular-strategy.md` 的暖身段；modular 的平方成長由 `todo.md` T-086 承接、backtrader 的多檔由 I-138 承接；條目與計畫書原文見 `git show 64019c4:docs/issue.md`、`git show 64019c4:docs/plans/i137-backtest-date-range.md`；**編號不回收**。**I-138 於 2026-11-19 發出**——I-137 規劃時讀碼發現 backtrader 策略只看第一檔資料；裁決 Q4：I-137 先把 `breakout_v1` 限成單檔，真正的多檔回測另立本筆、分開 review。**I-132、I-133、I-134 於 2026-11-19 收斂**（同日 `todo.md` T-083 也收斂）——使用者確認 review 通過。I-132（live 2026-11-16 部署）：現況在 `architecture.md`「設定契約（backend 啟動時檢查）」、Redis 的啟動語意與「程式註解裡的 I-132」，`development-workflow.md` 的「live 的 Redis」、`.env`／`env_file`、「新增設定鍵（例如排程開關）要改的地方」與「部署腳本：失敗即停」；I-133：`development-workflow.md` 的 `DOCKER_USER_MODE` 與「程式註解裡的 I-133」；I-134（live 2026-11-18 首次上版，遺留 0 筆）：`architecture.md` 的回測兩條路徑與原子認領、`database-schema.md` 的 `backtest_jobs`（`execution_owner`、狀態轉移、「程式註解裡的 I-134」）、`development-workflow.md` 的「部署前的回測雙零檢查」與 `smoke-dev-backtest-claim.sh`、`api-reference.md` 的 409；自動化的部署前檢查由 `todo.md` T-084 承接。條目與計畫書原文見 `git show 85849b9:docs/issue.md`、`git show 85849b9:docs/plans/i132-redis-silent-disable.md`、`git show 85849b9:docs/plans/i133-rootless-docker-user.md`、`git show 85849b9:docs/plans/i134-backtest-claim.md`；**編號不回收**。**I-135、I-136 於 2026-11-19 收斂**——review 確認，live 都已上版（I-135 `7a97ac5`、I-136 `03e7028`），I-136 上版後 live 第一筆有交易的 `breakout_v1` 兩份共用查詢都 0 筆不符；I-135 的驗收門檻是「dev 有交易的實跑＋live 部署後檢查」（使用者裁決）。現況規格在 `database-schema.md` 的 `backtest_trades`（欄位定義、寫入前的核對、精度界線、費用的新舊界線、時間與資料庫、程式註解裡的 I-135／I-136）與 `backtest_results`，`architecture.md` 的回測流程，`development-workflow.md` 的 `smoke-dev-backtest-claim.sh`（`trades` 情境、費用核對、在 live 唯讀核對一筆任務）；固定 1 股、`pnl_pct` 口徑與費用細節規則由 `todo.md` T-085 承接，N 根截斷由 I-137 承接；條目與計畫書原文見 `git show 419856e:docs/issue.md`、`git show 419856e:docs/plans/i135-backtrader-trades.md`、`git show 419856e:docs/plans/i136-tw-commission.md`；**編號不回收**。**I-136、I-137 於 2026-11-18 發出**——I-135 計畫書 review 的另案裁決：I-136 是 backtrader 費用模型的費率與扣稅路徑錯誤（優先處理），I-137 是回測只取最近 N 根 K 棒、較早的日期範圍被靜默截掉（backtrader 1000 根、modular 2000 根）。**I-135 於 2026-11-18 發出**——I-134 的 dev 實測挑驗收用的策略時發現：`breakout_v1`（backtrader 引擎）只要產生交易，取交易明細就會失敗（使用者決定立 issue）。**I-134 於 2026-11-18 發出**——T-083 live 部署的開始條件 review 時發現：python 服務重啟後，執行中的回測會一直停在 `running`（使用者決定立 issue）。**I-133 於 2026-11-16 發出**——I-132 的 E 實作時，新主機上 `backend/scripts/test.sh` 在 rootless Docker 下寫不進 cache（使用者決定立 issue）。**I-124、I-125、I-126 於 2026-11-13 收斂**——觀察期判讀（舊主機 11-03～11-09）通過、review 確認：I-124 的 recovery mode 沒有再出現（⛔ 不追查原因），I-125 部署後沒有新的卡住紀錄，I-126 的整輪失敗都記成 `failed`、`0/0`；現況在 `api-reference.md` 的 `/scheduler/status` 與 `data-pipeline.md`「失敗後的自動重跑」（含「live 的觀察」「程式註解裡的 I-124／I-125／I-126」）；⚠️ 結束寫入的重試與 DB 連線類的暫時性判定在 live 上沒有被觸發過；原文見 `git show 9a061af:docs/issue.md`；計畫書跟 I-123 共用、保留到 I-123 收斂；**編號不回收**。**I-129 於 2026-11-13 收斂**——review 確認；上 live 之前查證 p5 已全面生效、⛔ 不需要補做換版程序；現況規格在 `sr-zone-scoring.md`「進場許可的 RR 判斷看 execution gate」「I-129 的量測欄位」「I-129 離線影響量測的判準」，換版程序與上線紀錄在 `development-workflow.md`「決策語意換版上 live：先更新 governance、再刷新快照」，量測工具在同檔「I-129 的離線影響量測工具」；跑測分析 review 的 R1 由 `todo.md` T-002、R2～R4 由 I-130 承接；原文見 `git show c749964:docs/issue.md` 與 `git show c749964:docs/plans/i129-execution-gate-authority.md`；**編號不回收**。**I-131 於 2026-11-13 收斂**——全表比對確認新 live 是用停機後的最終 dump 還原的，⛔ 沒有資料缺口，合併計畫（改到 v8）不執行；比對紀錄（輸入指紋、逐表結果、差異解釋）與搬遷的規則歸檔在 `development-workflow.md`「live 主機搬遷：先停寫、再做最終 dump，搬完要比對」，在 dev 查真實資料的做法在同檔「在 dev 查 live 的真實資料：作業專用 volume」；repo 外的證據在 `~/old_vps_archive/20261112/i131_compare/`；條目與計畫書原文見 `git show aec6bbe:docs/issue.md`、`git show aec6bbe:docs/plans/old-vps-data-merge.md`；**編號不回收**。**I-132 於 2026-11-13 發出**——新機 live 的 backend 重啟時沒帶到 Redis 密碼，Redis 被靜默停用（11-02 之後第二次）；使用者裁決部署範本的版控和啟動檢查一起立案。**I-131 於 2026-11-12 發出**——舊 VPS 證據搬遷時核對時間序，發現新 live 的 DB 是用停機前一天的 dump 還原的、之後到停機的資料不在新 DB。**I-130 於 2026-11-10 發出**——承接 I-129 跑測分析 review 的 R2～R4（Replay 成交歸因與風險報酬量測口徑）。**I-129 於 2026-11-03 發出**——由 `todo.md` T-065 改列（描述的是矛盾結果，依分流規則屬於本清單；**T-065 編號不回收**，比照 T-068 → I-100）。**I-128 於 2026-11-03 發出、同日修正並收斂**——T-071 收斂時（只改註解）跑 `backend/scripts/test.sh`，發現 store 的一個測試用寫死的日期、過了 30 天的查詢窗口就必定失敗；修法是測試改用相對於今天的日期。規則歸檔在 `development-workflow.md`「4. 測試不要依賴『真實今天』」的「反方向」；原文見 `git show 2bb7279:docs/issue.md`；**編號不回收**。**I-127 於 2026-11-03 收斂**——原因是 dev DB 裡的帳號早就存在、密碼不同，而 register 對既有 email 只回 409、⛔ 不改密碼；dev 取得 JWT 的做法歸檔在 `development-workflow.md`「dev 取得 JWT：每次用新的驗收帳號」，register 的錯誤回應在 `api-reference.md`；原文見 `git show 8eaf166:docs/issue.md`；**編號不回收**。**I-127 於 2026-11-02 發出**——I-123～I-126 階段 B 的 dev 實測時發現 dev 驗收清單的登入步驟拿不到 token。**I-123～I-126 於 2026-10-30 發出**——I-122 的調查查出的四個問題：I-123 live 容器對外連線的間歇失敗（DNS 查詢逾時、IPv6 不可達）、I-124 10-22 live 的 postgres 進入 recovery mode、I-125 `job_runs` 的結束寫入失敗後停在 `running`、I-126 `job_runs` 看不出整輪失敗與前置條件不成立。**I-122 於 2026-10-29 發出**——I-074 ⑪ 執行前查排程狀態時，看到當天 live 有四個批次失敗或 partial（使用者裁決另立 issue 調查）。**I-121 於 2026-10-29 發出**——I-074 ⑪ 判讀 B 之後，依 ⑪ 計畫 D4 (a) 承接 I-074 欄位表的「已知限制（open）①」（acceptance 的 raw 複製失敗時，頂層留下看似成功的報告）。**I-120 於 2026-10-29 發出**——I-074 ⑩ 正式執行結果的分析時發現 `python -m` 的 runpy 警告（模組會執行兩次）。**I-119 於 2026-10-27 發出**——I-074 ⑨-1 正式驗收結果的分析時發現 acceptance 報告的 host MemAvailable 低點只涵蓋磁碟取樣的階段。**I-118 於 2026-09-23 發出**——I-074 ③b 的 review 修正時量到 replay 腳本會洩漏 git worktree。**I-117 於 2026-09-23 發出**——由 I-074 Stage 2 開工前盤點發現（Stage 1 的 comparator／finalizer／recovery 都會整份載入兩份 after artifact，超過 mem-guard）。⚠️ **`I-114` 是跳號，⛔ 不得再發用**——2026-09-17 發 I-115 時誤把本行索引文字裡的 `I-114` 當成已發出的條目，於是直接跳到 I-115；依「編號只增不重用」，I-114 就此列為**已跳過**。**I-115 / I-116 於 2026-09-17 發出**——I-115 由 I-074 Stage 1 正式執行時踩到（Stage 1 強制要求 `--before-ref` 卻不使用它，六步程序漏寫）；I-116 由同一次執行的 `InconsistentVersionWarning` 查出（凍結 bundle 的可重現性只靠 image 還在）。**I-113 於 2026-09-10 發出**——由 I-107 步驟 1 量測時發現 cohort 母體對不上（`evaluation_universe` 135 筆 `active` vs full-market report 可辨識的 134 檔，⚠️ **兩者是不同的母體定義**且沒有對帳）。**I-104 / I-105 / I-112 於 2026-09-09 收斂**——三筆的現況都歸檔在 `architecture.md`：I-104 的「**外來錯誤必須先分類，不得把原始錯誤寫進使用者可見欄位**」與**合法形式表**在「寫入失敗的一致性契約」；I-105 的「`verification_unavailable` 一定要帶得出成因」在「日 K 缺漏偵測」；I-112 的 `<stage>_failed:N (symbol:reason, …)` 在「逐檔失敗要帶得出哪一檔、哪個階段、什麼類別」。**編號都不回收。** **I-112 於 2026-09-08 發出**——`todo.md` T-070（已收斂）的 live 觀察時發現 `corporate_action_sync` 的逐檔失敗不寫進 `error`。**I-109 / I-110 / I-111 於 2026-09-07 發出、2026-09-08 全部修復並收斂**——三筆都由 `todo.md` T-071 的實作與 review 分出：I-109 是 `parseROCDate` 收下不存在的民國年（現況歸檔在 `architecture.md`「民國日期的解析是嚴格的」）；I-110 是前端 job 清單漂移（歸檔在 `development-workflow.md`「新增排程還要同步前端的 job 清單」，並由 `scripts/check-job-names.sh` 擋住）；I-111 是 SQLite 的 `busy_timeout` 保護不到 deferred transaction 的升級（歸檔在 `database-schema.md` 的 CAS 契約，改用 `BEGIN IMMEDIATE`）。**編號都不回收。** **I-108 於 2026-09-04 發出**——由 I-106 計畫書的非有限值實測分出；**I-106 / I-107 於 2026-09-03 發出**——I-107 由 I-106 的 review 分出（TR SMA(14) 與 Wilder ATR(14) 的公式分歧）；I-106 來自 T-040 regression baseline 實跑——T-040 regression baseline 實跑時發現 `atr_pct` 的窗口與註解不符、且 evaluation 與 runtime 用的是兩個不同的 ATR 演算法；**I-103 / I-104 / I-105 於 2026-09-02 發出**——I-103 由 I-102 計畫書 review 分出（Yahoo 批次路徑給不出逐檔寫入失敗）；I-104 由 I-102 實作 review 分出（其餘排程與 job 紀錄仍直接寫入原始錯誤）；I-105 來自 `2867` 跨月當天 live 首次 `partial`（`verification_unavailable` 的成因被丟棄）；I-101 / I-102 於 2026-09-01 發出——前者來自 live 的 indicator upsert 溢位、**已於同日修復並收斂**（未完成的 live 部署由 `todo.md` T-069 承接，**該筆已於 2026-09-02 部署驗收完成並收斂**），後者由它的 review 分出、**2026-09-02 實作部署完成並收斂**（現況規格歸檔在 `architecture.md`「寫入失敗的一致性契約」與 `api-reference.md` 的兩條端點，未完成的執行期觀察由 `todo.md` T-070 承接）；I-100 於 2026-09-01 發出，由 `todo.md` T-068 同日改列——**T-068 編號不回收**；**I-099 於 2026-08-31 發出後同日作廢**——誤把 `deploy.sh` 的保守預設當成與 live 的衝突，實際上該檔是範本、所有開關一律預設 `false` 是既有慣例；**編號不回收**；I-098 於 2026-08-31 由 I-096 的 review 發現分出；I-081～I-083 於 2026-08-21 發出（**I-081 / I-082 於 2026-08-27 隨 `todo.md` T-055 收斂**），I-084～I-087 於 2026-08-24 發出，I-088～I-092 於 2026-08-25 發出（**I-091 於 2026-08-28 收斂**），I-093 / I-094 於 2026-08-26 發出（I-093 已於同日收斂，**I-094 於 2026-08-28 收斂**），I-095～I-097 於 2026-08-27 發出，其中 **I-097 於同日改列 `todo.md` T-064**——編號**不回收**。）
  **發出新編號時記得把這一行一起往前推**——上一次就是漏了這步，I-089 發出去之後
  這裡還寫著「從 I-089 起算」，差一點又重用一次（I-070 已經發生過）。
  **現存條目**裡最大的是 I-140（⚠️ 本行下方的歷史索引仍看得到更大的編號，那是紀錄不是條目）。**I-074 於 2026-10-29 收斂**（長期內容在 `sr-zone-scoring.md` 與 `development-workflow.md`；原文見 `git show 20eacb2:docs/issue.md`）。**I-119、I-121 於 2026-10-30 收斂**（T-077 刪除了 acceptance／sizing harness，兩筆失去對象而解除；I-119 的判讀注意事項在 `sr-zone-scoring.md`「I-074 Stage 2 的容量驗收」的 ⑨-1、⑨-2 正式結果；原文見 `git show 7a3e042:docs/issue.md`；**編號不回收**）。I-109～I-111 於 2026-09-08 收斂、I-104／I-105／I-112 於 2026-09-09 收斂，I-113 於 2026-09-10 發出，I-115 / I-116 於 2026-09-17 發出（**`I-114` 跳號、⛔ 不得再發用**），I-117 / I-118 於 2026-09-23 發出（I-074 Stage 2 開工前盤點與 ③b 的 review），I-119 於 2026-10-27 發出（I-074 ⑨-1 正式驗收結果的分析），I-120／I-121／I-122 於 2026-10-29 發出（I-074 ⑩ 的分析、⑪ 之後的 D4、⑪ 當天的 live 批次異常），I-123～I-126 於 2026-10-30 發出（I-122 的調查），I-127 於 2026-11-02 發出（I-123～I-126 階段 B 的 dev 實測）、2026-11-03 收斂，I-128 於 2026-11-03 發出並收斂（T-071 收斂時的 Go 測試），I-129 於 2026-11-03 由 `todo.md` T-065 改列，**下一個可用的是 I-130**；I-102 已於 2026-09-02 收斂、編號不回收——I-096 / I-098
  已於 2026-08-31 收斂、I-099 已發出並作廢、T-068 改列為 I-100，編號都不回收），但被移除的條目
  （I-040 / I-056 / I-069 已於 2026-08-18 收斂，I-076 於 2026-08-19 收斂，
  I-083 / I-084 於 2026-08-24 收斂，I-086～I-090 於 2026-08-25 收斂，
  I-093 於 2026-08-26 收斂，I-070～I-072 更早）都佔用過編號。
  **不要用「檔案裡最大值 + 1」決定編號**——被移除的條目正是看不見的那些；
  必要時翻 git log 或本節的收斂紀錄。
- **移除條目前要先反轉依賴。** 主題文件與程式碼註解常寫「見 issue.md I-0xx」，
  這種寫法讓 issue.md 變成權威來源，一刪就斷鏈。移除前先把說明**內嵌**到對應主題文件，
  再把所有引用改指向該文件。收斂後用下面這條檢查沒有殘留：

  ```bash
  # ⚠️ 樣式是 I-[0-9]{3} 不是 I-0[0-9][0-9]——後者在編號進到 I-100 之後就掃不到了
  # （2026-09-01 發現：當時的指令對 I-101 完全無效，等於檢查形同虛設）。
  comm -13 <(grep -oE '^### I-[0-9]{3}' docs/issue.md | sed 's/### //' | sort -u) \
           <(rg --no-filename --only-matching --no-messages \
                --glob '!**/node_modules/**' --glob '!**/dist/**' \
                --glob '*.{md,go,ts,svelte,py,sh,yml,yaml,sql}' \
                'I-[0-9]{3}' . | sort -u)
  ```

  **用 `rg` 而不是 `grep -r`，兩個理由都是踩過的**（2026-08-25 re-review 修正）：

  * **副檔名清單每一種都是踩過才加的，不要精簡它。**
    * `.ts` / `.svelte`：舊版只掃 md/go/py/sh，漏掉整個前端——`Scheduler.test.ts` 曾經
      留著一個 `issue.md I-090` 的活指標，那次檢查完全沒抓到。
    * **`.yml` / `.yaml` / `.sql`**（2026-08-28 補）：收斂 I-091 時，
      `docker-compose.yml` 與 `docker-compose.dev.yml` 各留了一個
      `issue.md I-091` 的活指標，**檢查指令整批看不到**——因為 compose 是 `.yml`
      而清單裡只有 `.yaml`。migration 檔頭（`.sql`）與 `backend/config.yaml` 同理。
      **這與下一點是同一類錯誤：檢查本身有洞，而且不會報錯。**
  * **`grep -rho … | grep -v node_modules` 濾不掉任何東西。** `-h` 已經把檔名拿掉了，
    留下的每一行就只是 `I-0xx` 本身，永遠不含 `node_modules` 字串——那個後置過濾
    從第一天起就是空操作。`grep -r` 照樣會遞迴進 `node_modules`；舊指令之所以沒有
    出現誤報，只是**那裡剛好沒有符合 `I-0xx` / `T-0xx` 的內容落在被掃的副檔名裡**，
    是運氣不是過濾。`rg` 的 `--glob '!**/node_modules/**'` 才是真的排除。

  列出的 ID 必須**只剩明確標為歷史沿革的引用**（「原記於…」「當時編號…」），
  不能有任何「見 I-0xx」形式的活指標。
  **本節自己會出現在輸出裡**（上面提到 I-040 / I-056 / I-069 / I-070～I-072 / I-076 /
  I-081～I-084 / I-086～I-090 / I-093、I-096、I-098、已作廢的 I-099、已收斂的 I-101、
  本檔現有的 I-106 / I-107 / I-108 / I-113 / I-116～I-118 / I-120 / I-130 / I-138 / I-140 / I-142、已收斂的 I-074 / I-100 / I-103 / I-115 / I-139 / I-102 / I-104 / I-105 / I-109～I-112 / I-119 / I-121 / I-127 / I-128、
  已跳號的 I-114、已收斂的 I-122～I-126 / I-129 / I-131 / I-132～I-137 / I-141，以及下一個可用的 I-143），
  那是預期的，不是殘留。

  ⚠️ **I-074**（2026-10-29 收斂）的引用只剩名稱（「I-074 Stage 2」、`i074_*` 檔名）與帶 `20eacb2` 的歷史引用。
  收斂時刻意留下的凍結集合例外（收斂計畫 D1；實際是 23 行註解與 docstring）已於 2026-10-30 由 T-077 改完；程式裡唯一保留的是字串
  （`replay_bundle/artifacts.py` 的 `_I074_HINT`，屬程式行為），讀法見 `sr-zone-scoring.md`「程式註解裡的 I-074 舊引用」。

---

### I-078：T-048 身分層有兩條路徑在驗收母體裡從未被執行

| 欄位 | 內容 |
|---|---|
| 狀態 | 已知限制（不計畫單獨修復）——**兩個關閉條件已關掉一個**：收攤那半於 2026-08-27 以 live 證據關閉，alias 那半仍未觸發 |
| 嚴重度 | 中（不影響現行結果。**剩下的** alias 路徑**單元層已覆蓋**，缺的是 integration／production 證據——真的被走到時沒有真實母體的行為可對照） |
| 分類 | Go / Python / SR Zone / 身分追蹤 / 驗證缺口 |
| 發現日期 | 2026-08-20 |
| 來源 | T-048 全案 review（階段 A～E 實作後盤點） |

四檔 21 階、84 次分析的 as-of 階梯是 T-048 唯一的端到端證據，但這份母體裡有兩條
設計上很微妙的路徑**一次都沒被觸發**（**指這份 as-of 階梯母體，不是指沒有測試**——
兩條路徑在單元層都有斷言，見各條的說明）：

* **缺席收攤（`EXPIRED_BY_ABSENCE`）**：兩輪階梯裡一次都沒被觸發。
  `ZoneIdentityRepo.ListLive` 的註解說明了這段最容易寫錯的地方——資格用
  `<= maxObservedAbsences` 而不是 `<`，否則剛好累到上限的身分再也撈不出來、
  永遠不會被判失格、收攤流程整條變成不可達的死碼。**這個陷阱的反面（正確版本）
  當時只有單元測試證明。**

  ⚠️ **本筆原本把觀察對象寫成「`zone_instances` 出現 `EXPIRED`」，那是錯的**
  （2026-08-27 更正）。依 `migrations/postgres/067_zone_identity.sql:31-32`，
  兩張表的 `state` 值域**刻意不同**：

  | 表 | `state` 值域 | 語意 |
  |---|---|---|
  | `zone_instances`（身分） | `ACTIVE` / `SPLIT` / `MERGED` / `RESHAPED` | **沒有 `EXPIRED`**。身分不因缺席而終止 |
  | `zone_role_incarnations`（一世） | `ACTIVE` / `TESTING` / `INVALIDATED` / `EXPIRED` | `EXPIRED` ＝「我們不再認得它」 |

  067 明寫「`INVALIDATED` 與 `EXPIRED` **兩者都不終止身分本身**，同一個價位之後可以開下一世」，
  `buildZoneIdentityWrite` 的 doc comment 也是「失格的 → **一世**收成 EXPIRED」。
  所以「`zone_instances` 出現 `EXPIRED`」是個**永遠不可能成立**的條件，
  而原文引用的「ACTIVE 293 / … / `EXPIRED` 是 0」也是查錯表得到的數字。
  **正確的觀察對象是 `zone_role_incarnations.state='EXPIRED'` ＋ `expired_at`。**
* **alias 備援命中（`matched_by_alias`）**：兩輪階梯都是 0（階段 C 已記錄）。
  三段關聯決策的第一段（既有鏈命中）把所有情況都吃掉了。

  **單元層已經覆蓋這條路徑**（`sr_zones_event_identity_test.go`）：
  `TestBuildEventIdentityWriteFallsBackToAliasWhenRoleFlipped`（`:417`，斷言
  `MatchedByAlias == 1`）、`...WhenBoundaryDrifted`（`:439`）、
  `...CurrentMapWinsOverAlias`（`:457`，證明 current map 優先於 alias），
  另有 `TestAliasIndexDropsIdentitiesTheMatcherGaveUpOn`（`:631`）與
  `TestSummarizeIdentityStatsComputesAliasHitRate`（2026-08-31 起吃
  `store.SRIdentityStatsAggregate`，測的是 `alias_hit_rate` 的推導；名稱未變）。
  **缺的是 as-of 階梯／integration／live 母體的自然命中**，不是缺測試。

**成因是母體太小而不是實作有問題**（**立案當時**：21 個交易日、4 檔，身分還來不及缺席到失格；
母體現況見 [`todo.md`](./todo.md) T-049 前置②的分析次數表——**本筆的母體確實是
`stock_sr_zone_analyses`**，與 I-074 的 replay 母體是兩回事）。
真正的解法是補分析排程（**已於 2026-08-20 上線**，現況見
[`architecture.md`](./architecture.md)「SR 分析的兩個時段共用一個執行所有權」），
不是為這兩條路徑另外造假資料。
**這個判斷對收攤那半已被 2026-08-27 的 live 查證證實**（排程上線第 2 個交易日就觸發）；
alias 那半則仍未觸發，見下方關閉條件。

**關閉條件拆成兩段**：

* **缺席收攤**：分析排程上線、production 母體累積到身分會自然失格後，
  確認 `zone_role_incarnations` 出現 `state='EXPIRED'`（**不是 `zone_instances`**，見上），
  且行為與單元測試一致。
  ✅ **已達成（2026-08-27 查證 live）**——詳見下方「收攤路徑的 production 證據」。
* **alias 備援**：不能假設分析排程一定會讓 `eventIdentityStats.MatchedByAlias` 自然非零——
  T-048 實測中第一段既有鏈命中把多數情況吃掉了。排程上線後先觀察一段時間；若仍為 0，
  改由 targeted integration/live fixture 或 `GET /sr-zones/identity-stats` 的
  `alias_hit_rate`（已可用）證明這條路徑，
  而不是把本筆卡死在不可控的自然觸發上。
  ⬜ **仍未達成（2026-08-27 查證 live）**：`sr_identity_stats` 自 2026-08-21 起 88 筆，
  `matched_by_alias` 合計 **0**（`matched_by_chain` 268 / `matched_by_current` 121 /
  `unmatched_keys` 0）。觀察期已過，**該改走 fixture 或 metric 那條路**。

#### 收攤路徑的 production 證據（2026-08-27 查 live）

分析排程於 2026-08-20 上線後，缺席收攤**自 2026-08-24 起實際發生**，且與單元測試的斷言逐項吻合：

| 單元測試斷言 | 測試 | live 實際 |
|---|---|---|
| 一世 `state='EXPIRED'` ＋ `end_reason='EXPIRED_BY_ABSENCE'` ＋ `expired_at` 有值 | `TestBuildZoneIdentityWriteExpiresIncarnationAndRecordsReason` | **38 筆，`ended_at` / `expired_at` 皆 38/38 有值** |
| transition 存在，且 `to_state='EXPIRED'`、`from_state='ACTIVE'` | `TestBuildZoneIdentityWriteExpiresIncarnationAndRecordsReason`（`:136-145`） | **48 筆，`from_state` 全為 `ACTIVE`** |
| transition 帶 `incarnation_uid` | `TestBuildZoneIdentityWritePushesExpiredPastTheAbsenceLimit`（`:310-317`） | **38 筆帶 `incarnation_uid`**（差額見下） |
| 缺席次數推過上限（與 `ListLive` 的 `<=` 握手，避免重複收攤） | 同上（`:308-310`） | **48 個身分 `observed_absences=4 > 3`；48 筆 transition 對 48 個 distinct zone_uid，無重複收攤** |

**48 vs 38 的差額是正常的**：`sr_zones.go:1947` 的 `if prev.IncarnationUID.Valid`——
AT_ZONE 期間不開一世（067：「AT_ZONE 是『方向暫時無法解析』不是角色」），
那些身分只有 transition、沒有一世可收。

**那 48 個 `observed_absences=4` 的 `ACTIVE` 身分不是異常資料**：身分仍在（規格如此），
只是被 `ListLive` 的次數軸擋在候選集合外，所以也不會被重複收攤。
`zone_instances.ended_at` 維持 `NULL` 同理——結束的是一世，不是身分。

---

### I-079：`zone_key_aliases` 每身分 8 筆上限已有 23 個身分撞頂

| 欄位 | 內容 |
|---|---|
| 狀態 | 已知限制 |
| 嚴重度 | 中（現在不影響關聯，但超出的舊 key 已經永久查不回來） |
| 分類 | Go / DB / SR Zone / 身分追蹤 |
| 發現日期 | 2026-08-20 |
| 來源 | T-048 全案 review，對 84 次分析的 `zone_key_aliases` 實測 |

`zone_key_aliases` 每個 `zone_uid` 只保留最新 8 筆，prune 在寫入的同一個交易內做
（見 [`database-schema.md`](./database-schema.md)）。實測 329 個身分用過的 key 數分布：

| 用過的 key 數 | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 |
|---|---|---|---|---|---|---|---|---|
| 身分數 | 227 | 28 | 20 | 12 | 9 | 5 | 5 | **23** |

**102 個身分（31%）漂移過 key**，而**卡在 8 的那 23 個實際上是「≥ 8」**——超出的部分
已經被 prune 掉了。只有 21 個交易日就這樣，母體變大後撞頂的比例只會更高。

**目前不影響正確性**：關聯決策的第一段（既有鏈命中）不需要 alias，所以
`matched_by_alias` 一直是 0（見 [I-078](#i-078t-048-身分層有兩條路徑在驗收母體裡從未被執行)）。
**但一旦需要靠 alias 回溯歷史 key，撞頂的那些就查不到了**，而且不會報錯——
查不到與「這個 key 從來不屬於任何身分」長得一模一樣。

**要決定的事**（不急，但不該默默留著）：上限值 8 是否該隨母體調整、或改成
「保留最近 N 個交易日」而不是「最近 N 筆」。調整前要先看 alias 表的實際成長速度，
避免把一個有界的表變成無界。

**承接觸發點**：分析排程已於 2026-08-20 上線（每交易日 22 筆分析），母體累積到一定量後
重新量測「alias 數撞頂」（`alias_count >= 8`）的身分比例。

**這是兩個不同的問題，資料來源也不同**：

* **alias 備援有沒有進入日常路徑**——看 `GET /sr-zones/identity-stats` 的
  `alias_hit_rate`（`matched_by_alias / matched_total`）。
* **撞頂比例**——⚠️ **要直接統計 `zone_key_aliases`**（每個 `zone_uid` 的 alias 筆數分佈）。
  上面那個端點**答不出這一題**：它只有整體的關聯決策計數，沒有 per-zone 的 alias 數量。

兩者任一惡化再規劃上限策略。現在保留為已知限制，不單獨開修法。

---

### I-075：重跑選池會因池外資料變舊而「靜默通過」

| 欄位 | 內容 |
|---|---|
| 狀態 | 已知限制（操作程序上避免，暫不改） |
| 嚴重度 | 中（不影響 runtime，但會產生看起來正確的錯誤結論） |
| 分類 | Python / 評估標的池 / 驗證方法 |
| 發現日期 | 2026-08-18 |
| 來源 | T-040 重跑選池的可行性盤點 |

`evaluation_universe_sync` **只維護池內成員**的日 K，池外標的因此逐日變舊；而
`selection_report.py` 的 stale 容忍窗只有 **3 個市場交易日**，且市場交易日是從全庫
distinct 日期算的——於是那個窗會被池內成員自己定義，池外標的整批落在窗外被排除。

結果是重跑選池時候選母體塌縮成「目前的池」，**報告會顯示「池沒變」且沒有任何異常訊號**。
那是循環論證，不是驗證。

**避免方式**：重跑選池前先把池外標的回補到最近 3 個交易日內（2026-08-18 實測需回補
706 檔，FinMind 5 req/min 下約 2.4 小時）。完整數據、成因與判讀方式見
[`evaluation-universe-selection-plan.md`](./evaluation-universe-selection-plan.md)
「重跑選池前必須先回補池外標的」。

##### 2026-09-17 回補成本重算（live 唯讀量測）

⚠️ **成本比 2026-08-18 記錄的那次少一半**——當時要補 706 檔，現在是 **377 檔**：

| 日 K 最後一天 | 檔數 | 位置 |
|---|---|---|
| 2026-09-15 | 126 | ✅ 池內（新鮮） |
| **2026-08-12** | **364** | ❌ 池外 |
| 2026-08-11 | 1 | ❌ 池外 |
| 2026-08-05 | 11 | ❌ 池外 |
| 2026-04-12 | 1 | ❌ 池外 |

（母體＝`stock_symbols` 裡 `is_listed AND security_type='股票'` 共 503 檔。）

| 項目 | 值 |
|---|---|
| 要回補的檔數 | **377** |
| 落後天數 | 約 **36 天**（2026-08-12 → 09-17），約 24 個交易日 |
| 速率 | FinMind **5 req/min**，每檔一次呼叫取一段區間 |
| **預估耗時** | **約 75 分鐘**（377 ÷ 5；對照 2026-08-18 的 706 檔／2.4 小時，模型一致） |

⛔ **現階段沒有更快的路徑**：`T-043`（盤後用 Yahoo 批次補日 K）**仍是「待規劃」**，
現有的 `yahoo_quote.go` 是**盤中報價**批次（40 檔／次），⛔ 不是歷史日 K 回補。

⚠️ **這 75 分鐘是 I-107 遷移的唯一硬前置**——公式已裁決為 Wilder ATR(14)，
但重測 P33/P67 需要「資料新鮮的動態全市場母體」，而那正是本筆擋住的東西。

**2026-09-10 實證：影響範圍不只「重跑選池」。** I-107 步驟 1 要在「資料新鮮、
且套用既定資格規則的全市場股票母體」上量 SMA14 vs Wilder14（同一套規則在 2026-08-17
得到 319 檔），實跑得到的母體只有 **125 檔、且全部都在池內**——503 檔上市股票裡
**377 檔被判 `stale_candle`**（池外日 K 停在 **2026-08-12**，池內是 2026-09-08）。
**本筆原本只描述選池重跑，實際上任何需要全市場母體的量測都會被擋**，包含門檻重測。
數據見 [I-107](#i-107evaluationselection-用-tr-sma14runtime-用-wilder-atr14凍結門檻與-runtime-不同源)
的「步驟 1 量測（2026-09-10 執行）」。

**為什麼不直接修**：可行的修法（stale 判定改用外部交易日曆、或報告在候選數暴跌時警告）
都要先決定「選池多久該重跑一次」，而 T-040 明訂**不自動重選池**，目前沒有重跑需求。
在有需求之前，這是操作程序的問題而不是程式的問題。

---

### I-054：mysql 的執行期支援仍未被驗證（DDL 已驗，CRUD 未驗）

| 欄位 | 內容 |
|---|---|
| 狀態 | 已知限制（部分已解，剩餘部分暫不修） |
| 嚴重度 | 低（目前無人以 MySQL 部署） |
| 分類 | Go / DB / migration |
| 發現日期 | 2026-08-06（2026-08-07、2026-08-12 兩次縮小範圍） |
| 來源 | T-037 B review |

**DDL 部分已解**：mysql migration 有可重複執行的驗證路徑
（`scripts/test-mysql-migrations.sh`，2026-08-12 起共三支測試），全部 migration 都能
up 到最新並 down 回 0。用法、測試清單與命名限制見
[`development-workflow.md`](./development-workflow.md)；欄位命名規範與現況欄寬見
[`database-schema.md`](./database-schema.md)。

**仍未解的三項**：

1. **驗證仍不涵蓋 repo 層的 CRUD round-trip。** 「表建得起來」不等於「INSERT/SELECT 跑得動」。
   目前對真實 MySQL 有執行證明的**只有四個 repo 寫入路徑**，都是靠
   `TestMySQLMigrationsRealValuesFitAllColumns` 順帶涵蓋的：

   * `CorporateActionRepo.Upsert`（`ON DUPLICATE KEY UPDATE`）
   * `EvaluationUniverseRepo.Upsert`（2026-08-17 T-040 Step 5 新增，同樣是
     `ON DUPLICATE KEY UPDATE` 分支）
   * `IndicatorRepo.Upsert` ＋ `GetLatest`（2026-09-01 隨 migration 075 新增，
     **唯一一條有 round-trip（寫入後讀回比對）的路徑**）
   * `SignalRepo.Insert`（2026-09-01 隨 migration 075 新增）

   其餘 `internal/store` 的查詢與寫入仍只跑 sqlite。**每新增一個有 mysql 分支的 repo，
   這一項的缺口就多一個**——`EvaluationUniverseRepo` 的 `ListActive` / `SetActive`
   在真實 MySQL 上從未執行過。要補的話是讓 repo 測試整批對著真實 MySQL 跑一輪。

   **2026-08-31 又多一個**：`SRIdentityStatsRepo.Summarize` 用了
   `COUNT(*)`、`COALESCE(SUM(...), 0)` 與 `CASE WHEN <boolean> THEN 1 ELSE 0 END`。
   三個 engine 的布林表示不同（postgres `BOOLEAN`／sqlite 0/1／mysql `TINYINT`），
   寫法選成三者都成立的形式，但**只有 sqlite 被實際執行過**。
2. **`time.Time` 寫進 DATE／DATETIME 的時區處理，mysql 與 postgres 不一致**（2026-08-12 發現）：
   `go-sql-driver` 寫入前會 `v.In(cfg.Loc)`（`connection.go:262`），驗證用 DSN 沒帶 `loc` 即 UTC，
   所以**台北午夜會被存成前一天**；`pgx` 取的是值本身時區的日曆日
   （`pgtype/date.go:164`），存進去就是那天。受影響最明顯的是
   `corporate_actions.event_date`——語意是「新價的第一個交易日」，adjuster 用 `ts < event_date`
   決定套用範圍，差一天等於係數套錯一根 K 棒。這正是第 1 項所預言的那類問題。
   目前不修：mysql 沒有任何部署，且正確的修法（DSN 帶 `loc`／改成傳日期字串）要連同
   第 1 項的整批驗證一起做，才不會只修掉看得見的那一個欄位。
3. **`057_add_sr_zone_builder_runtime_config.sql` 的 DEFAULT 不對稱**：mysql 版走
   `ADD COLUMN ... NULL` → `UPDATE` → `MODIFY ... NOT NULL` 三步（比照 033），
   postgres / sqlite 各自一步用 `NOT NULL DEFAULT`，導致 **mysql 版沒有 DEFAULT**——
   省略該欄位的 INSERT 在 mysql 會失敗、另外兩個 engine 會成功。目前唯一的寫入路徑
   （`sr_zone_repo.Create`）永遠帶齊欄位且有 normalization guard，所以不構成實際問題。

`backend/config.yaml` 目前仍把 mysql 列為生產可選 driver——要嘛補上第 1 項的驗證，
要嘛明確宣告不支援並移除該選項。

---

### I-106：`verify-regression-baseline.sh` 不是程式回歸測試，它比的是會自己變的 live 資料

| 欄位 | 內容 |
|---|---|
| 狀態 | 待執行（2026-09-03 review 定案：**改造版方向 3 ＋ 最後執行方向 1**；公式裁決另立 I-107） |
| 嚴重度 | 中（不影響 live 交易邏輯；影響的是 T-040 的驗收方法本身——**基準每隔幾個交易日就會失敗，且失敗不代表迴歸**） |
| 分類 | Python / 驗收方法 / 文件與實作不一致 |
| 建立日期 | 2026-09-03 |
| 來源 | T-040 Step 5 的 regression baseline 驗收實跑（2026-09-03 11:11–11:23） |

#### 現象

2026-09-03 拿池內 135 檔重跑 `run-evaluation.sh --limit 1500` 再比對基準，
**兩個 blocking 檢查失敗**：

| 檢查 | blocking | 結果 |
|---|---|---|
| 所有基準標的都有 profile | ✅ | 通過 |
| 波動最高者不變 | ✅ | ❌ `6243` → `2478` |
| 波動最低兩檔不變 | ✅ | 通過 |
| `atr_pct` 排名 Spearman ≥ 0.9 | ✅ | ❌ **0.8833** |
| 門檻與現行一致（觀察項） | — | 通過（兩個門檻值完全相同） |
| bucket 跨越（觀察項） | — | ⚠️ `5490` `HIGH_VOLATILITY` → `LOW_VOLATILITY` |

#### 這不是迴歸——已證明是資料滾動

**① pipeline 沒變**：`pipeline_version`（`sr_zone_evaluation_p1`）、
`source_schema_version`（`sr_zone_evaluation_p0`）、`timeframe`、兩個門檻值、
`lookback_bars`（60）、`candle_count`（1500）**全部與基準相同**。

**② 從 raw DB 完整重現了兩個日期的 `atr_pct`，小數三位全中**：

```sql
-- 14 根 true range 平均 / 最後一根 close
0050  2026-08-17 → 2.597%   2026-09-02 → 1.555%
5490  2026-08-17 → 6.375%   2026-09-02 → 2.692%
6243  2026-08-17 → 8.596%   2026-09-02 → 5.483%
```

與報告的 `atr_pct` **逐檔逐位相符**，所以數值本身沒有算錯。

**③ 根因**：`evaluation.py:287` 的 `_atr_pct(df, atr_period: int = 14)` 取的是
**`true_range.tail(14)`**，而 `_volatility_profiles` 只把 `recent = df.tail(60)` 傳進去
（`:316`、`:321`）。也就是說：

* `average_range_pct` 是**60 根**窗口 → 08-17→09-02 只掉 −0.4% ～ −8.7%
* `atr_pct` 是 **14 根**窗口 → 同期掉 **−16% ～ −57.8%**

兩者用同一批 K 棒、同一個 `lookback_bars: 60` 欄位，漂移幅度卻差一個數量級。
`verify-regression-baseline.sh` 的檔頭註解寫「`atr_pct` 取近 60 根」——**與實作不符**，
基準檔記的 `lookback_bars: 60` 也只是 `min(lookback, candle_count)`，
**不是 `atr_pct` 真正用的窗口**。

⚠️ **11 個交易日就換掉 14 根窗口裡的 11 根（79%）**，序數穩定性這個前提在這個窗口長度下
本來就不成立。基準建立於 08-17，比對於 09-02——**基準的設計壽命遠短於當初的假設**。

#### ⚠️ 前一版的兩個錯誤結論（2026-09-03 review 指出，已更正）

**錯誤 A：宣稱 evaluation 與 runtime 的 ATR 實作一致。** 不成立——**是兩個不同的指標**：

| 位置 | 演算法 | 誰在用 |
|---|---|---|
| `evaluation.py` 的 `_atr_pct()` | **最後 14 根 true range 的算術平均** / 最後一根 close | evaluation 報表、**`selection_report.py:119`（即凍結門檻的來源）** |
| `scoring.py:216` → `backtest/indicators.py` 的 `calc_atr()` | **Wilder smoothing**：seed = `mean(tr[1:15])`，再一路平滑到第 60 根 | `_adaptive_zone_builder_profile`（runtime 自適應 builder） |

**同一批 K 棒上的實測差距（2026-09-02）**：

| 標的 | TR SMA(14) | Wilder ATR(14) | 差異 |
|---|---|---|---|
| `0050` | 1.555% | 1.933% | **+24.3%** |
| `2330` | 1.722% | 2.052% | +19.2% |
| `2478` | 7.025% | 8.319% | +18.4% |
| `5490` | 2.692% | 3.832% | **+42.4%** |
| `6243` | 5.483% | 6.435% | +17.4% |

⚠️ **這是一個潛伏問題，不只是命名問題**：凍結門檻 `LOW/HIGH_VOLATILITY_THRESHOLD` 的
P33/P67 是拿 **SMA 基準**量的，而 runtime 的自適應 builder 用 **Wilder**——
**門檻與 runtime 不同源**。目前該旗標是 `False`，所以還沒發作。

⛔ **本段原本接著寫「Wilder 系統性高 17～42%，打開旗標後分類就會系統性偏向高波動」，
2026-09-10 量測後撤下**（上表 5 檔是觀察值，不能外推成母體特性）。
現在的說法是：不同源**可能造成系統性分桶偏差，方向與幅度待合格母體量測**。
數據與限制見 [I-107](#i-107evaluationselection-用-tr-sma14runtime-用-wilder-atr14凍結門檻與-runtime-不同源)
的「步驟 1 量測（2026-09-10 執行）」。

**⛔ 這需要裁決，不是我可以逕行決定的**（三個選項互斥、都會動到已凍結的量）：
①統一用 Wilder ATR(14)／②統一用 TR SMA(14)／③承認是兩個指標。

⚠️ **三個選項的權威定義在 [I-107](#i-107evaluationselection-用-tr-sma14runtime-用-wilder-atr14凍結門檻與-runtime-不同源)
的「已裁決：canonical formula ＝ Wilder ATR(14)」，本筆不再複述**（2026-09-10 review 訂正——
這裡原本維護第二份定義，其中選項 ③ 寫成「明確寫出哪一個在分桶、哪一個在門檻」，
⛔ 會被讀成分桶與門檻可採不同公式；實際規則是**先選 bucket authority、門檻必須與它同源、
另一個指標僅供獨立觀察**。兩份定義各自漂移正是這次要消滅的問題）。

**錯誤 B：宣稱「pipeline 迴歸會動 `pipeline_version` 等不變量」。** 不成立——
`pipeline_version` 是 `evaluation.py:53` 的**人工常數** `DEFAULT_PIPELINE_VERSION`。
公式改壞而忘記升版時，pipeline_version / schema / 門檻 / timeframe **可以全部不變**。
把它們當成迴歸的守門是假的保證。

#### 定案（2026-09-03 review）

⛔ **不是三選一。** 定案是「**改造版方向 3 ＋ 最後執行方向 1**」，方向 2 另立議題。

| 方向 | 能解決什麼 | 主要問題 | 處置 |
|---|---|---|---|
| 1. 只重建基準 | 暫時讓驗收通過 | 幾週後可能再次失敗 | **不能單獨採用**；改造完成後作為**最後一步的 migration 動作** |
| 2. 窗口 14→60 | 降低短窗口漂移 | 改變指標與 bucket 分佈，**且沒有解決現有的公式分歧** | **本次不做**，拆為 **I-107** |
| 3. 改比對方法 | 解除 T-040 的假失敗 | 只換成 `average_range_pct` **仍不是程式回歸測試** | **改造後採用** |

⚠️ **方向 1 是 migration／初始化動作，不是問題解法**——順序必須是
「先改 schema 與比對方法 → 記錄公式／period／lookback／snapshot → 才重建一次新格式基準」。

⚠️ **方向 2 單改 period 會變成 `TR SMA(60)`，仍然不等於 runtime 的 Wilder ATR(14)。**
真正的維度有三個：**period 多少、方法是 SMA 還是 Wilder、給多少根 warm-up／lookback**。
所以它不是「14 或 60」的選擇題，見 I-107。

#### 改造內容：一份基準拆成兩層

**blocking 語意（三段式，全文以此為準）**

| | 內容 | 語意 |
|---|---|---|
| **A. 固定輸入的程式回歸** | golden `atr_pct` / `average_range_pct` / `bucket` 的**絕對值**；golden 記錄的 `calculation` 與門檻對照現況常數 | **blocking**——唯一真正偵測迴歸的一層 |
| **B-1. 相容性與完整性** | **7 項**：`schema_version`／`calculation`／`timeframe`／`source_schema_version`／`thresholds`／profile 完整性／`pipeline_version`（**完整定義見下方 B-1 表，該表是唯一 contract**） | **blocking 前置條件**——不過就不進入漂移比對 |
| **B-2. 市場漂移指標** | `average_range_pct` / `atr_pct` / `max()` 排名、波動最高／最低者、bucket 移動與分佈 | **一律只產生 warning**（見下方三行契約） |

* **只有「相同輸入、不同程式輸出」才叫程式回歸**——那是 A。
* B-2 回答的是「市場變了嗎」，不是「程式寫壞了嗎」，所以不阻擋。

⚠️ **`passed` 有兩個層級，全文一律用這三行描述 B-2，不要再寫「必須失敗」或
「`passed` 恆為 `true`」**（那兩種寫法都會被讀成整體失敗／單項不會紅）：

1. `checks[i].passed = false`
2. 該項名稱加入 `warnings`
3. **`compare()["passed"]` 不受影響**（只由 B-1 決定）

⚠️ **metadata 檢查保留為 blocking contract，但不宣稱它能單獨偵測程式迴歸**——
`pipeline_version` 是 `evaluation.py:53` 的人工常數，改壞公式而忘記升版時它不會動。

#### baseline schema（升版 p0 → p1）

```json
{
  "schema_version": "sr_volatility_baseline_p1",
  "calculation": {
    "atr_method": "tr_sma",
    "atr_period": 14,
    "profile_lookback_bars": 60,
    "average_range_period": 60,
    "bucket_basis": "max(atr_pct,average_range_pct)"
  }
}
```

⚠️ **上面只是 `calculation` 的節錄**——p1 的完整必填欄位見下方計畫書「四、contract 變化」。

* **只加 `atr_period: 14` 不夠**——兩種演算法的 period 都是 14，區分不出來。
* **舊 p0 一律明確拒絕或要求重建，不得靜默補預設值**：p0 沒記演算法，
  硬套會做出錯誤的「通過」。
* I-107 若裁決成 Wilder，再把 `atr_method` 改為 `wilder`。

#### 執行順序

1. 修正 I-106 的前提敘述（不只是文件錯，還有 SMA14／Wilder14 差異）。✅ 已完成
2. 把「程式回歸」與「live 資料漂移」拆成兩種檢查。
3. 固定輸入 regression（A）設為 blocking。
   ⚠️ B-1 是**七項**（`schema_version`／`calculation`／`timeframe`／`source_schema_version`／
   `thresholds`／profile 完整性**兩側**／`pipeline_version`），不是前段可能讀到的三項。
4. live 的 ATR／average range／max／bucket 改為 B-2 warning。
5. B-1（schema／`calculation`／完整性）保留為 blocking 前置條件，但不宣稱它能單獨偵測迴歸。
6. baseline schema 升版並記錄 method／period／lookback；
   `build_baseline` 在 `missing` 非空時 `raise`，**且驗證必須早於開檔**（否則舊基準會先被截斷）；
   寫檔改為 **`os.replace` atomic write**（基準檔是 migration artifact，不能被寫到一半的失敗截斷）。
7. **完成上述後**才執行方向 1，重建基準。
8. 重新跑 T-040：固定輸入 regression 通過、live drift 有合理說明即可驗收。

#### 測試清單

`python/tests/test_baseline_check.py` 現有 10 支全數通過，但**只驗舊的 ATR 排序邏輯**。要補：

1. 固定輸入的 regression test（golden profile 逐位比對絕對值）。
2. `average_range_pct` 排序翻轉 → 該項 `checks[i].passed=false`、進 `warnings`，**`compare()["passed"]` 不受影響**。
3. 正常資料漂移（用本次 08-17→09-02 的實際數值）→ 產生 warning，**整體 `passed` 仍為 `true`**。
4. p0 基準檔 → 明確拒絕並說明原因。
5. **參數化竄改測試**：逐一竄改 B-1 的各項（`schema_version` 降回 p0、`calculation` 五欄位各一、`timeframe` 改 `1h`、`source_schema_version` 改版、`thresholds` 改值、**抽掉一檔 profile（baseline 側與 current report 側各測一次**，見下方測試 8b）、`pipeline_version` 改版）→ **每一項都必須讓 `compare()["passed"]` 變 `false`**。
6. ⚠️ **既有的 threshold 檢查目前是 warning 語意，實作時必須改寫成 blocking**（`baseline_check.py:172-180`）。
7. **`build` CLI 的檔案安全**：`missing` 非空時不得建立新檔、不得截斷既有檔（測試 8c）；
   寫檔改為 **`os.replace` atomic write**，序列化中途失敗時舊檔不變（測試 8d）。

#### 計畫書（2026-09-03 定案；固定輸入採**版控的合成 OHLC fixture**）

##### 一、目標與不做的範圍

**要做**：把現有的一份「基準比對」拆成 **A 固定輸入的程式回歸（blocking）** 與
**B live 資料漂移觀察（B-1 前置條件 blocking、B-2 只出 warning）**，
並讓 baseline 檔記錄自己是用哪個公式算的。語意以上方「blocking 語意（三段式）」表為準。

⛔ **不做**：
* **不改任何 ATR 公式**——`_atr_pct` 的 TR SMA(14) 與 `calc_atr` 的 Wilder 都原封不動。
  公式裁決是 **I-107**，本筆只負責**如實記錄現況**（`atr_method: "tr_sma"`）。
* **不動門檻**、不升 `universe_version`、不改 `evaluation_universe` 的 135 列。
* **不動 runtime**（`scoring.py`、`pipeline.py`、adaptive builder 旗標）。
  ⚠️ `zone_builder.py` 有動到，但**只加一個模組層級的字串常數**，不碰門檻值、
  不碰 `volatility_bucket_from_profile` 的簽章與邏輯，行為完全不變。
* 不改 `run-evaluation.sh` 的取數與資源行為。

##### 二、受影響檔案與資料流

| 檔案 | 動作 |
|---|---|
| `python/backtest/modular/sr_scoring/evaluation.py` | **只新增兩個導出常數** `ATR_PERIOD = 14`、`ATR_METHOD = "tr_sma"`，並讓 `_atr_pct` 用它們（行為不變） |
| `python/backtest/modular/sr_scoring/zone_builder.py` | **只新增一個宣告式常數** `BUCKET_BASIS`，緊鄰 `volatility_bucket_from_profile`（**行為不變**，不動門檻、不動函式簽章） |
| `python/baseline_check.py` | `build_baseline` 產 p1 schema；`compare` 收斂為 B-1 blocking 前置條件 ＋ B-2 全 warning；拒絕 p0 |
| `python/tests/fixtures/volatility_regression/*.csv` | **新增**：版控的合成 OHLC |
| `python/tests/fixtures/volatility_regression/golden_profiles.json` | **新增**：golden 輸出 |
| `python/tests/test_volatility_regression.py` | **新增**：A 層，pytest |
| `python/tests/test_baseline_check.py` | 改寫既有 10 支（它們驗的是舊的 ATR 排序 blocking 語意） |
| `scripts/verify-regression-baseline.sh` | **更名**為 `scripts/observe-volatility-drift.sh` |
| `python/baselines/sr_volatility_baseline.json` | **最後一步**才重建為 p1 |

**兩層的執行位置刻意不同**（這是本計畫的核心決定）：

| 層 | 跑在哪 | 何時跑 | 資料 |
|---|---|---|---|
| **A 程式回歸** | `python/scripts/test.sh`（pytest） | **每次測試都跑** | 版控 fixture，**完全不碰 DB** |
| **B 漂移觀察** | `scripts/observe-volatility-drift.sh` | 驗收時手動 | live |

⚠️ A 層放進測試套件才是真的 blocking——放在手動腳本裡的「blocking」沒有人擋得住。

##### 三、fixture 設計

* **合成，不從 live 抽樣**。理由：live 抽樣會把 `adj_factor` 重算改寫歷史的問題帶回來，
  而那正是要脫鉤的東西（`baseline_check.py:3` 原本就把它列為「不能比絕對值」的理由之一）。
* **每檔 80 根**（> `VOLATILITY_PROFILE_LOOKBACK` 60），才驗得到 `tail(60)` 有真的切。
* 必須涵蓋：
  1. 三個 bucket 各至少一檔，且 **`max()` 基準刻意遠離門檻**（避免 I-107 若重測門檻就整片翻桶）。
  2. **一檔以跳空為主**——TR 由 `|high − prev_close|` 主導，才驗得到三項取 max
     而不是只算 `high − low`。
  3. 邊界：**只有 1 根**（`_atr_pct` 回 `None`）、`inf` / `NaN` 的四種情境（見下）。

⚠️ **fixture 不是隨便造就能讓 mutation 變紅——每個 mutation 都要有對應的構造條件。**
前一版只寫了「大小關係相反」「80 根」，**兩者都不足以保證**：

| mutation（測試 #） | fixture 必須滿足 |
|---|---|
| `tail(14)` → `tail(20)`（#2） | **倒數第 15～20 根的 TR 必須刻意與最後 14 根明顯不同**。若那 6 根與其餘同分佈，平均值只會有小數末位的差異，`rel_tol=1e-12` 之外但肉眼難辨，甚至可能剛好相同 |
| `_atr_pct` → `calc_atr`（Wilder）（#3） | ⛔ **不能拿 live 的 17～42% 當保證**——那是 live 資料的性質，與合成 fixture 沒有必然關係。要求：**fixture 的早期 TR 與最後 14 根屬於不同 regime**（Wilder 從第 15 根一路平滑，早期 regime 會殘留在結果裡；SMA 只看最後 14 根），並在**建 fixture 時實際算一次 SMA14 與 Wilder14，確認差距超出 `rel_tol=1e-12` 且肉眼可辨**，把該數字寫進測試註解 |
| `max` → `min`（#4） | **至少一檔的 `atr_pct` 與 `average_range_pct` 要落在門檻的不同側**，使 `max` 與 `min` 得到**不同的 bucket**。⛔ **只有「大小關係相反」不夠**——兩個值若同在 NORMAL 區間內，換成 `min` 仍是 `NORMAL_VOLATILITY`，測試照樣綠 |
| `tail(60)` 真的有切（切片本身） | **80 根的前 20 根要刻意放入不該參與計算的異常波動**（例如 10 倍振幅）。若前 20 根與其餘同分佈，拿掉 `tail(60)` 也算得出幾乎一樣的值 |
* golden 比對 `atr_pct` / `average_range_pct` / `bucket` / `candle_count` / `lookback_bars`，
  **浮點用 `math.isclose(rel_tol=1e-12)`**：足以抓公式改變（SMA↔Wilder 差 17～42%），
  又不會被 numpy 版本的 ULP 差異誤擋。

**`bucket` 怎麼比**（前一版寫「用 golden 記的門檻重算」，**沒說怎麼做，實作不出來**）：
`volatility_bucket_from_profile()`（`zone_builder.py`）**不收門檻參數**，
直接讀模組常數 `LOW/HIGH_VOLATILITY_THRESHOLD`。於是有兩條路，都不能單獨走：

| 做法 | 問題 |
|---|---|
| 測試自己重寫一份 bucket 判定 | 正式函式的 `max` → `min` 改壞時**抓不到**（測試比的是自己那份） |
| 直接呼叫正式函式、用現行常數 | I-107 一重測門檻，A 層整批變紅——**那不是程式迴歸** |

✅ **定案**：**用 `monkeypatch` 把 `zone_builder` 的兩個門檻常數暫時換成 golden 記的值，
再呼叫正式的 `volatility_bucket_from_profile()`。** 兩個問題同時解決——
走的是正式函式（mutation 抓得到），用的是固定門檻（不受 I-107 影響）。
* golden 檔**必須明確保存這兩個門檻值**（`thresholds.low_volatility_max` /
  `high_volatility_min`），否則 monkeypatch 沒有來源。
* ⚠️ `volatility_bucket_from_profile` 的邊界是 `basis < LOW` → LOW、`basis > HIGH` → HIGH，
  **等於門檻時是 NORMAL**。fixture 的 `max()` 基準要遠離這兩個值，別去測邊界語意。

**非有限值 fixture 的預期輸出**（前兩版都寫錯，**以下是 2026-09-04 的實測結果**）：

前一版把不同的非有限值混成「髒列」一概而論，**不成立**——`NaN` 與 `inf` 的路徑完全不同，
而且**位置**與**是整列還是單欄**也會改變結果。實測（30 根合成資料，baseline
`atr_pct = 0.019436345966958212`）：

| # | 情境 | `atr_pct` 實測 | 為什麼 |
|---|---|---|---|
| 1 | `high=NaN`，在最後 14 根**內** | **0.018672775232542**（有限，但**與 baseline 不同**） | 三個候選中 `\|low − prev_close\|` 仍有限，`max(skipna=True)` 取它，**該列沒有被丟掉**，只是 TR 變小 |
| 2 | `high=NaN`，在最後 14 根**外** | 與 baseline 相同 | 不在 `tail(14)` 內 |
| 3 | **整列 NaN**，在最後 14 根內 | 與 baseline 相同 | 三個候選全 NaN → `max` 回 NaN → `.dropna()` **真的丟掉該列**，`tail(14)` 因此往前多取一根 |
| 4 | TR 候選 `+inf`（`high=inf`），在最後 14 根內 | **`None`** | `inf` **不會被 `.dropna()` 移除**，`mean` 為 `inf`，最後由 `_clean_metric` 轉成 `None` |
| 5 | TR 候選 `+inf`，在最後 14 根外 | 與 baseline 相同 | |
| 6 | `last_close = NaN` | **`None`** | `atr / nan = nan` |
| 7 | **`last_close = +inf`** | **`0.0`**（**不是 `None`**） | `inf <= 0` 為 `False` 通過守門，`atr / inf = 0.0`，而 `0.0` 是有限值 |
| 8 | `last_close = 0` | `None` | 被 `last_close <= 0` 擋掉 |
| 9 | **整段 `close` 都是 `+inf`** | **`None`**（`atr_pct` 正確） | `prev_close` 也是 `inf` → TR 為 `inf` → `inf / inf = nan` → `None`。⚠️ **但同一檔的 `average_range_pct` 是 `0.0`，bucket 因此變 `LOW_VOLATILITY`**——見下 |

`average_range_pct` 走的是另一條清理路徑（`.replace([inf,-inf], nan).dropna().mean()`），
實測 `high=NaN` 與 `close=0`（振幅變 `inf`）**都得到同一個有限值** `0.019722593362700876`
——兩種情況都只是把該列丟掉。

⛔ **但那條清理路徑擋不住 `close = +inf`**：`(high - low) / inf = 0.0` 是**有限值**，
`.replace([inf,-inf], nan)` 清不到它。實測情境 9：`atr_pct = None`（正確）、
**`average_range_pct = 0.0`**、`volatility_bucket_from_profile(None, 0.0)` →
`values = [0.0]` → `max` = `0.0` < `LOW` → **`LOW_VOLATILITY`**。
這是整組情境裡**唯一真的把壞資料判成「最穩」的一條**，且入口是 `average_range_pct`
而不是 `_atr_pct`。已併入 [I-108](#i-108volatility-profile-沒有完整拒絕非有限的-close會產出看似合法的-00) 的修正範圍。

⚠️ **情境 9 的 golden 同樣是「I-108 修正前的觀察值」**：I-108 定案採逐列語意後，
這一檔會變成 `average_range_pct = None`、bucket = `UNKNOWN_VOLATILITY`。
本筆照現況記 `0.0` / `LOW_VOLATILITY` 並在 golden 與測試註解標明，
**由 I-108 在自己的 commit 內一併更新**（順序：I-106 先、I-108 後）。

✅ **fixture 依情境 1／3／4／6／7／9 各給一檔**（**6 種**），不再用單一「髒列」概括，
也不再一律期待 `null`。**情境 9 是唯一需要同時釘住 `average_range_pct` 與 `bucket` 的**，
其餘只釘 `atr_pct`。

⛔ **上表的數字是診斷證據，不是 golden 值。** 它們來自 30 根的合成資料；正式 fixture
要求每檔 80 根且**含 regime 變化**，算出來的有限值必然不同，而「只有 1 根」那個
edge case 更不可能有 80 根。**fixture 長度依用途分**：

| 用途 | 根數 |
|---|---|
| mutation／一般 profile fixture | **80**（含前 20 根的異常 regime） |
| 非有限值 edge fixture | 依案例，**1／30／80 皆可** |

**正式 golden 一律由版控 fixture 重新算出並獨立核對**（手算驗一檔，見風險表），
**不得直接抄上表的數字**。上表只用來確定「哪些情境會落在哪一種輸出型態」
（有限值／`None`／`0.0`）。

⚠️ **情境 7 是既有的健壯性缺口，已另立 I-108**：`_atr_pct` 只守 `last_close <= 0`，
沒守 `math.isfinite`，於是 `+inf` 產出 `0.0`——一個看似合法、實際是垃圾的數字。
⛔ **不要寫成「因此會被分類成 `LOW_VOLATILITY`」**：bucket 用的是
`max(atr_pct, average_range_pct)`，`0.0` 通常被另一個分量蓋過去，
實測三種波動 regime 的 bucket **都沒有改變**（見 I-108 的表）。
所以 golden 要釘住的是 **`atr_pct = 0.0` 這個欄位值**，不是 bucket。
**本筆不修**（範圍是「行為不變」），golden 如實記錄 `0.0`，
但**必須在 golden 檔與測試註解標明這是「I-108 修正前的觀察值」，不是認可的長期正確行為**；
I-108 修正時要同步更新 golden。

⛔ **不要說它「只是理論情境」**——前一版這樣寫是錯的。`candles.close` 確實是
`numeric(10,2) NOT NULL` 取不到 `inf`，但 **evaluation 有 `--csv` 輸入路徑**
（`evaluation.py:3403` → `_load_csv_sources` → `load_ohlcv_csv`），CSV 可以載入 `inf`。

⚠️ **產生 golden 時要用 `json.dump(..., allow_nan=False)`**——Python 預設會寫出
非標準的 `NaN` / `Infinity` 字面值，那種檔案別的 JSON parser 讀不了，
而且會讓「漏轉 `None`」這個 bug 靜靜地被寫進 golden 當成正確答案。

##### 四、contract 變化

**baseline schema `p0` → `p1`**：

```json
{
  "schema_version": "sr_volatility_baseline_p1",
  "source_schema_version": "sr_zone_evaluation_p0",
  "pipeline_version": "sr_zone_evaluation_p1",
  "timeframe": "1d",
  "thresholds": {
    "low_volatility_max": 0.046089927430152715,
    "high_volatility_min": 0.06278197721225691
  },
  "calculation": {
    "atr_method": "tr_sma",
    "atr_period": 14,
    "profile_lookback_bars": 60,
    "average_range_period": 60,
    "bucket_basis": "max(atr_pct,average_range_pct)"
  },
  "snapshot": { "...": "產生當時的資料狀態，維持 p0 既有語意" },
  "symbols": ["..."], "missing": [], "profiles": { "...": {} }
}
```

⚠️ **這是完整的必填欄位，不是節錄**——前四個欄位 p0 就已經在存了
（`baseline_check.py:91-95`），只是 `compare` 從來沒讀。p1 把它們全部升為 B-1 blocking。

**五個欄位的來源不一樣，前一版說「全部由現況常數讀入」是錯的**：

| 欄位 | 來源 | 是否從實作推導 |
|---|---|---|
| `atr_method` | 新增 `evaluation.ATR_METHOD` | ⚠️ **宣告式**——常數與 `_atr_pct` 的實作**綁在一起改**，靠 mutation test 約束 |
| `atr_period` | 新增 `evaluation.ATR_PERIOD`，**`_atr_pct` 的預設參數改用它** | ✅ 真的從實作讀 |
| `profile_lookback_bars` | `VOLATILITY_PROFILE_LOOKBACK` | ✅ |
| `average_range_period` | `VOLATILITY_PROFILE_LOOKBACK`（**與上一欄同源**，`average_range_pct` 就是在同一個 `tail(lookback)` 切片上算的） | ✅ |
| `bucket_basis` | 新增 `zone_builder.BUCKET_BASIS = "max(atr_pct,average_range_pct)"` | ⚠️ **宣告式，不是自動推導** |

⚠️ **`bucket_basis` 與 `atr_method` 是宣告式 contract，不能假裝它們是從實作推導出來的。**
`volatility_bucket_from_profile` 裡的 `max(values)`（`zone_builder.py:405`）沒有任何
可供 metadata 讀取的 contract 常數，字串「`max(...)`」無論放哪裡都是人寫的。
處置是**兩件事一起做**：

1. **常數放在被描述的程式碼旁邊**（`BUCKET_BASIS` 緊鄰 `volatility_bucket_from_profile`、
   `ATR_METHOD` 緊鄰 `_atr_pct`），改實作時看得到要一起改；
2. **由 mutation test 保證一致**——`max` → `min` 必須讓 A 層變紅（測試 #4）。

⛔ **不要在 `baseline_check.py` 裡手寫 `"max(...)"`**——那正是本筆要修的
「metadata 與實作分離」再犯一次。

**p0 一律拒絕**：`compare` 見到非 p1 直接 blocking 失敗並說明要重建，
**不靜默補預設值**（p0 沒記演算法，補預設會做出錯誤的「通過」）。

⛔ **`build_baseline` 遇到 `missing` 非空時改為直接失敗**（現行是寫檔後印 WARNING、
仍回傳 0——`baseline_check.py:243-245`）。一份先天就缺標的的基準，之後每次比對都不會
發現那一檔不見了——B-1 的 6a 是在補這個洞的下游，這裡則是堵住源頭。
**寧可當場不產出，也不要產出一份看起來正常的殘缺基準。**

⛔ **「不產出」必須包含檔案安全，光是回傳非零不夠。** 現行 CLI 的順序是
`build_baseline()` → **`open(args.output, "w")` 覆寫** → 才檢查 `missing`
（`baseline_check.py:230-241`）——`open(..., "w")` 一執行就已經把舊檔截斷成 0 bytes。
若只在寫檔後加 `return 1`，結果是「回了非零，但舊基準已經沒了」，比現在更糟。

**定案：驗證放在 `build_baseline()` 內部，`missing` 非空時 `raise ValueError`**
（訊息帶上缺漏清單）。選這個而不是「CLI 在 open 前先檢查」的理由：純函式自己守住不變量，
之後任何呼叫端（測試、其他腳本）都拿不到殘缺結果，不必各自記得複製那段檢查。
CLI 只負責把例外轉成訊息與非零 exit code。四條驗收條件：

1. `missing` 的驗證在**開啟 `args.output` 之前**完成（由 raise 的位置自然保證）；
2. exit code 非零；
3. **新檔不得被建立**；
4. **`args.output` 已存在時，內容必須與執行前逐位元組相同**（不得截斷）。

ℹ️ 這樣改之後，**新 `build` 產出的檔案 `missing` 恆為 `[]`**。
`missing` 欄位仍留在 p1 schema，B-1 的 6a 也仍要檢查它——那是為了擋
手改過的、或由舊版／其他來源產生的基準檔，不是為了擋新 `build` 的輸出。

⛔ **`missing` 的 raise 只擋住了「已知的失敗」，寫檔本身仍不安全。**
`open(args.output, "w")` 一旦執行，之後任何錯誤都會留下被截斷的舊基準——
`json.dump` 的序列化例外、磁碟寫到一半、行程被中斷都算。
基準檔是 **migration artifact**（第 7 步產出、之後每次比對都以它為準），
截斷等於把唯一的參考點弄丟。

**定案：改成 atomic write。**

1. 寫到**同目錄**的暫存檔（同目錄才保證同一 filesystem，`os.replace` 才是原子的）；
2. `flush()` 成功、檔案關閉後，再用 **`os.replace(tmp, output)`** 換上去；
3. 任何一步失敗都要**刪掉暫存檔**並讓例外往上拋，`args.output` 保持原內容。

⛔ **測試必須打到 CLI 層**（`main(["build", ...])` 或 subprocess）。
只測 `build_baseline()` 純函式會通過，卻完全證明不了第 3、4 條——
「先開檔再檢查」這個 bug 就活在純函式之外。

**B-1 blocking 前置條件**（對應定案表）：

| # | 檢查 | 為什麼是 blocking |
|---|---|---|
| 1 | `schema_version` 為 p1 | p0 沒記演算法，比不了 |
| 2 | `calculation` 五欄位與當下實作相同 | 公式換了就不是同一把尺 |
| 3 | **`timeframe` 相同** | ⚠️ **拿 1h report 比 1d baseline，只要標的齊全就會通過**——現有 `compare` 完全沒讀這個欄位 |
| 4 | **`source_schema_version` 相同** | report 的結構換版就不保證欄位語意相同 |
| 5 | **`thresholds` 相同** | bucket 是門檻的函數；門檻變了 bucket 比對不是同一把尺 |
| 6a | **baseline 自身完整**：`missing` 為空，且 `symbols` 與 `profiles.keys()` 相同 | ⚠️ **現行漏檢**——`compare` 的 `base` 直接取 `baseline["profiles"]`（`baseline_check.py:142`），基準在**產生時**就漏掉的標的**根本不會進入 `base`**，於是 `set(base) - set(cur)` 永遠看不到它 |
| 6b | **current report 完整**：所有 baseline symbols 在 report 裡都有 profile | 缺標的就沒有可比的母體（這是現行唯一有做的一項） |
| 7 | `pipeline_version` 相同 | ⚠️ **相容性 contract，不是迴歸偵測器**（人工常數，見下） |

⚠️ **`build_baseline` 本來就存了 `timeframe` / `source_schema_version` /
`pipeline_version`（`baseline_check.py:93-95`），但 `compare` 一次都沒讀**——
這是既有缺口，本筆一併補上。

⛔ **`thresholds` 從觀察項升為 B-1 blocking**（前一版只在 A 層提到門檻、B-1 完全省略）。
理由：門檻重定是刻意動作，**基準必須跟著重建**；讓它只出 warning 等於容忍
「thresholds 與 profiles 不同源」的基準繼續被使用。

其餘（`atr_pct` 排名、`average_range_pct` 排名、`max()` 排名、波動最高／最低者、
bucket 移動與分佈）是 **B-2**，一律照三行契約處理：
`checks[i].passed=false` → 進 `warnings` → **`compare()["passed"]` 不受影響**。

⚠️ **metadata 是 contract 檢查，不是迴歸偵測**——`pipeline_version` 是
`evaluation.py:53` 的人工常數，改壞公式而忘記升版時它不會動。真正的迴歸偵測在 A 層。

##### 五、風險與回滾

| 風險 | 處置 |
|---|---|
| 合成 fixture 不像真實資料，驗不到真實情形 | A 層只驗**公式正確性**，真實資料的規模／完整性由 B 層與 T-040 的 live run 承接，兩者不互相冒充 |
| golden 值算錯 → 把錯的固定成「正確」 | golden 由程式產生後，**用手算獨立驗一檔**（TR 三項取 max、tail(14) 平均、除以最後 close），寫進測試註解 |
| 降為觀察項後真的迴歸沒人擋 | 那正是 A 層存在的理由；且 B 層本來就擋不住（時間推進就會失敗，訊號早被雜訊蓋掉） |
| 更名斷連結 | 更新 4 處引用：`evaluation-universe-selection-plan.md:509`、`:747`，本筆與 T-040 的敘述 |
| `BUCKET_BASIS` / `ATR_METHOD` 是人寫的字串，改實作時忘了改它 | 常數放在被描述的函式旁邊；**mutation test #3／#4 是真正的保證**，不是靠自律 |

**回滾**：本筆不動 live、不動 DB、不動 runtime，**回滾即 `git revert`**。
舊的 `sr_volatility_baseline.json`（p0）在第 7 步之前都保持不動，
真要退回只需還原腳本檔名與 `baseline_check.py`。

##### 六、測試與驗證策略

| # | 測試 | 期望 |
|---|---|---|
| 1 | fixture → golden 逐位比對 | 通過 |
| 2 | **mutation**：把 `_atr_pct` 的 `tail(14)` 改成 `tail(20)` | **必須紅**（靠倒數 15～20 根的 TR 刻意不同） |
| 3 | **mutation**：把 `_atr_pct` 換成 `calc_atr`（Wilder） | **必須紅** |
| 4 | **mutation**：`volatility_bucket_from_profile` 的 `max` 改成 `min` | **必須紅**（靠那檔兩個值跨門檻不同側） |
| 4b | **mutation**：拿掉 `_volatility_profiles` 的 `df.tail(lookback)` | **必須紅**（靠前 20 根的異常波動） |
| 5 | `average_range_pct` 排序翻轉 | 該 check `passed=false` 並列入 `warnings`，**但整體 `passed` 仍為 `true`** |
| 6 | 正常資料漂移（用本次 08-17→09-02 的**實際數值**當 fixture） | 整體 `passed` 為 `true`（可有 warnings） |
| 6b | `inf` / `NaN` 輸入的**六種情境**（上表的 1／3／4／6／7／9） | 各自符合實際清理規則的輸出型態（**不是一律 `null`**），且 golden 檔不含 `NaN` / `Infinity` 字面值。情境 9 另需釘住 `average_range_pct = 0.0` 與 `bucket = LOW_VOLATILITY`（**I-108 修正前的觀察值**） |
| 7 | p0 基準檔 | B-1 blocking 失敗，訊息指出要重建 |
| 8 | **參數化竄改 B-1 的各項**（含 `timeframe`→`1h`、`source_schema_version`、`thresholds`、`pipeline_version`、`calculation` 五欄位） | **每一項都讓整體 `passed` 變 `false`** |
| 8b | **profile 缺漏要分兩側各測一次**：①從 **baseline** 的 `profiles` 抽掉一檔（`symbols` 仍留著）②從 **current report** 抽掉一檔 | 兩者都必須 blocking 失敗。⛔ 只測其中一側會漏掉 6a 那條 |
| 8c | **`build` CLI 的檔案安全**（`missing` 非空時）：①目標檔不存在 ②目標檔已存在且有內容 | ①exit code 非零且**檔案沒被建立**；②exit code 非零且**內容逐位元組不變**。⛔ 必須走 CLI，只呼叫 `build_baseline()` 證明不了這兩條 |
| 8d | **atomic write**：`missing` 為空、但**序列化中途失敗**（注入一個 `json.dump` 會拋的值）| 例外往上拋、**既有 `args.output` 內容逐位元組不變**、**同目錄不留暫存檔**。⛔ 這條與 8c 不同：8c 擋的是已知的前置失敗，8d 擋的是寫檔過程本身 |

⚠️ 第 2、3、4、4b 項是**驗「測試有效」而不是驗程式**——沒跑過 mutation 的 golden test
很可能只是在比對自己產生的空氣（I-104 已經踩過一次，該筆已收斂）。

##### 七、執行順序

1. `evaluation.py` 加 `ATR_PERIOD` / `ATR_METHOD`、`zone_builder.py` 加 `BUCKET_BASIS`（皆行為不變）。
2. 建 fixture 與 golden，寫 A 層測試，跑 mutation **2、3、4、4b**。
3. `baseline_check.py`：p1 schema、拒絕 p0、**blocking 收斂為 B-1 那 7 項**、其餘轉 B-2 warning。
4. 改寫 `test_baseline_check.py`，補測試 5～8d（含 8c 的 CLI 檔案安全與 8d 的 atomic write）。
5. 腳本更名 `observe-volatility-drift.sh` 並更新 4 處引用。
6. 更正[上表](#待更正的敘述完整盤點2026-09-03) 5 處錯誤與 2 處含混敘述。
7. **最後**才重建 `sr_volatility_baseline.json` 為 p1（方向 1，migration 動作）。
8. 重跑 T-040 驗收：A 層綠、B 層 drift 有合理說明。

##### 八、完成後的歸檔位置

* 兩層檢查的定位、fixture 設計原則、p1 schema →
  [`sr-zone-scoring.md`](./sr-zone-scoring.md)（該檔已有門檻與 provenance 的段落）。
* 驗收步驟與腳本新名 →
  [`evaluation-universe-selection-plan.md`](./evaluation-universe-selection-plan.md)
  「live 現況與端到端驗收」。
* 「固定輸入 regression 與 live drift 不可互相冒充」的原則 →
  [`development-workflow.md`](./development-workflow.md) 品質守則
  （已有 §4「測試不要依賴『真實今天』」，這是同一類）。

⛔ **本計畫書需經確認才進入實作。**

#### 順帶量測到的事實（既有風險的量化，不是新 bug）

以 09-02 的資料重算池內 135 檔的 bucket，**37 檔（27%）已與存下的 `bucket_hint` 不同**
（`1736`、`2540` HIGH→LOW，`2615` LOW→HIGH 是跨兩桶）；分佈從
LOW/NORMAL/HIGH = 53/49/33 變成 **75/39/21**（有一部分是全市場波動收斂）。

這**符合既有設計**——`bucket_hint` 明定是「入池時」的快照，
`bucket_edge_low/high` 存在每一列就是為了讓下游知道當初用的是哪組邊界
（`store/model.go:951-954`），該風險也已列在
[`evaluation-universe-selection-plan.md`](./evaluation-universe-selection-plan.md)
的風險表。這裡只是補上**幅度**：16 個日曆日 27%，比原本設想的「母體變動造成邊界移動」大得多。

#### 待更正的敘述（完整盤點，2026-09-03）

**明確寫錯的 5 處**（宣稱 `atr_pct` 取近 60 根）：

| 位置 | 現況敘述 |
|---|---|
| `docs/evaluation-universe-selection-plan.md:62` | `atr_pct` \| 近 60 根 ATR / close |
| `docs/evaluation-universe-selection-plan.md:698` | `atr_pct` 取**近 60 根** |
| `python/backtest/modular/sr_scoring/zone_builder.py:67` | `"basis": "max(atr_pct, average_range_pct)，近 60 根"` |
| `scripts/verify-regression-baseline.sh:5` | `atr_pct` 取近 60 根 |
| `python/baseline_check.py:3` | `atr_pct` 取近 60 根 |

**語意含混的 2 處**（講的是 60 根的**切片**，但讀起來像 ATR 窗口）：
`evaluation-universe-selection-plan.md:100`、`selection_report.py:16`。

**正確、不用改的 2 處**：`plan:63`（`average_range_pct` 確實是 60 根）、
`db.py:166`（selection report 確實抓 60 根）。

#### 關閉條件

1. 上表 5 處錯誤敘述與 2 處含混敘述全部更正。
2. **固定輸入的程式回歸測試存在、blocking，且會因公式改壞而紅**（不依賴 live 資料）。
3. live 資料的排序／bucket 比較改為觀察項，**不再以 regression baseline 為名**。
4. baseline schema 升到 `p1` 並記錄 `atr_method` / `atr_period` /
   `profile_lookback_bars`；p0 被明確拒絕。
5. 新格式基準重建完成，T-040 重跑後固定輸入 regression 通過、live drift 有合理說明。

⚠️ **公式裁決不是本筆的關閉條件**——那是 I-107。本筆的 `atr_method` 先記錄**現況**
（`tr_sma`），I-107 若改變 canonical formula 再更新。這樣兩件事才不會互相卡住。

---

### I-107：evaluation／selection 用 TR SMA(14)，runtime 用 Wilder ATR(14)，凍結門檻與 runtime 不同源

| 欄位 | 內容 |
|---|---|
| 狀態 | **公式已裁決／遷移待執行**（2026-09-17 使用者確認：**canonical formula ＝ Wilder ATR(14)**，見下方「已裁決」）。⚠️ 剩下的是**遷移**——完整合格母體量測、重算 P33/P67、升 `universe_version`、更新 `bucket_edge_*`／`bucket_hint`，⛔ 仍被 [I-075](#i-075重跑選池會因池外資料變舊而靜默通過) 擋住（2026-09-10 量到的母體塌縮成 125 檔，見下方「步驟 1 量測」） |
| 嚴重度 | 中（**目前不發作**——`SR_SCORING_ADAPTIVE_ZONE_BUILDERS_ENABLED` 在 live 為 `False`。確定的是**公式與門檻不同源**；打開後**可能造成系統性分桶偏差，但方向與幅度待合格母體量測**——⛔ 2026-09-10 前寫的「一旦打開就會系統性偏向高波動」是未經證實的斷言，見下方「步驟 1 量測」） |
| 分類 | Python / 指標定義 / 已知限制 |
| 建立日期 | 2026-09-03 |
| 來源 | I-106 的 review——原以為只是「文件寫 60、實作是 14」，查證後發現是兩個不同演算法 |

#### 現象

| 位置 | 演算法 | 誰在用 |
|---|---|---|
| `evaluation.py` 的 `_atr_pct()` | **最後 14 根 true range 的算術平均** / 最後一根 close | evaluation 報表、**`selection_report.py:119`——即凍結門檻的來源** |
| `scoring.py:216` → `backtest/indicators.py` 的 `calc_atr()` | **Wilder smoothing**：seed = `mean(tr[1:15])`，再一路平滑到第 60 根 | `_adaptive_zone_builder_profile`（runtime 自適應 builder） |

同一批 K 棒的實測差距（2026-09-02，60 根切片）：

| 標的 | TR SMA(14) | Wilder ATR(14) | 差異 |
|---|---|---|---|
| `0050` | 1.555% | 1.933% | **+24.3%** |
| `2330` | 1.722% | 2.052% | +19.2% |
| `2478` | 7.025% | 8.319% | +18.4% |
| `5490` | 2.692% | 3.832% | **+42.4%** |
| `6243` | 5.483% | 6.435% | +17.4% |

#### 為什麼是問題

`LOW/HIGH_VOLATILITY_THRESHOLD` 的 P33/P67 是 **2026-08-17** 拿 **TR SMA(14)** 基準
對當時合格的 319 檔量的（`zone_builder.py:59-70` 的 `VOLATILITY_THRESHOLD_PROVENANCE`），
而 runtime 的自適應 builder 用 **Wilder**，**門檻與 runtime 因此不同源**。

⛔ **本段原本接著寫「Wilder 系統性高 17～42%，打開旗標後分類會系統性偏向高波動」，
那是拿上表 5 檔外推的，2026-09-10 量測後撤下。** 目前站得住的只有「不同源」；
125 檔實測顯示 **24/125 的 Wilder 反而較低**、凍結門檻下**只有 2 檔換桶且都往 LOW**。
17～42% 是上表那 5 檔的觀察值，不是母體特性。

**因此風險改寫為**：不同源**可能造成系統性分桶偏差，方向與幅度待合格母體量測**。
完整數據與限制見下方「步驟 1 量測（2026-09-10 執行）」。

⚠️ **維度有三個，不是「14 或 60」的選擇題**：ATR period 多少、方法是 SMA 還是 Wilder、
給多少根 warm-up／lookback。單把 evaluation 的 period 改成 60 會得到 **`TR SMA(60)`**，
仍然不等於 runtime 的 Wilder ATR(14)。

#### 已裁決：canonical formula ＝ Wilder ATR(14)（2026-09-17 使用者確認）

⚠️ 下面三個選項**保留作為裁決理由的紀錄**，⛔ 不再是開放選項。

1. **統一用 Wilder ATR(14)**——與 Go `CalcATR`、與 runtime 一致；**凍結門檻必須重測**。
2. **統一用 TR SMA(14)**——與凍結門檻、選池、既有基準一致；runtime 要改，
   且與 Go 端的 ATR 定義分家。
3. **承認是兩個指標**——分別命名（`atr_pct_sma14` / `atr_pct_wilder14`）、各自記
   provenance，並**先選定哪一個是 bucket authority**；**門檻必須與該 authority 同源**，
   另一個指標只能作**獨立命名／觀察**用途。
   ⛔ **不要讀成「分桶與門檻可以選不同公式」**（2026-09-10 review 訂正——原文寫
   「明確寫出哪一個在分桶、哪一個在門檻」，容易被讀成兩者可以分開挑；
   分桶與門檻不同源正是本筆要解的問題本身）。
   authority 定了之後，門檻要不要重測與 `universe_version` 要不要升版，
   由下方步驟 4 的同源判準自動決定。

#### ⚠️ 結構性事實：分桶 basis 是 `max(atr_pct, average_range_pct)`，⛔ 不是 atr 單獨決定

（2026-09-17 讀碼 ＋ live 唯讀量測補上。**這⛔ 不能取代步驟 1**，母體仍不合格；
它回答的是另一個問題——**換公式的影響面有多大**。）

兩側最後都走**同一個** `zone_builder.volatility_bucket_from_profile()`：

```python id="i107_basis_001"
# zone_builder.py:401-410
values = [v for v in (atr_pct, average_range_pct) if v is not None]
basis = max(values)          # ← ⚠️ 取大者
if basis < LOW_VOLATILITY_THRESHOLD:  return "LOW_VOLATILITY"
if basis > HIGH_VOLATILITY_THRESHOLD: return "HIGH_VOLATILITY"
```

| 側 | atr 那一半 | range 那一半 |
|---|---|---|
| selection（凍結門檻來源） | `_atr_pct`＝**TR SMA(14)** | `((high-low)/close).mean()`，近 60 根 |
| runtime（自適應 builder） | `calc_atr`＝**Wilder(14)** | `((high-low)/close).mean()`，近 60 根 |

⚠️ **`average_range_pct` 兩側的算法完全相同**。所以換公式對分桶零影響的條件是：

```text id="i107_invariance_001"
average_range_pct >= max(atr_pct_sma14, atr_pct_wilder14)
```

⛔ **只比「目前的 SMA」不夠**（本節初稿寫成「`average_range_pct` 較大時零影響」，那是錯的）。
反例：`SMA = 3%`、`range = 4%`、`Wilder = 5%` —— selection 側 basis 是 4%，
換成 Wilder 後 basis 變成 **5%**，⚠️ 這一檔仍會受影響，即使它在「SMA 主導」的統計裡
被算成「range 主導」。

##### 敏感度情境（選池 135 檔，2026-09-17）——⛔ **不是實際 Wilder 影響範圍的估計**

| 情境 | basis 由 atr 決定 | 性質 |
|---|---|---|
| TR SMA(14)（現行 selection 側） | **22 / 135** | ⚠️ 這是**目前 raw SMA 的實況**，⛔ 不是「換公式後不受影響的檔數」 |
| 每檔一律 × 1.130（125 檔量測的**中位數**比值） | 47 / 135 | ⚠️ **敏感度情境**——⛔ 不是實際 Wilder，也⛔ 不是上下界 |
| 每檔一律 × 1.562（該量測的**最大**比值） | 111 / 135 | 同上 |

⛔ **這張表不能用來估計實際的 Wilder 影響範圍**：真值要用 `indicators.calc_atr`
逐檔重算（見「遷移步驟」）。⚠️ 「basis 由 atr 決定」也⛔ 不等於換桶——
還要跨過 P33/P67 門檻才會換，這是上方 125 檔實測**只有 2 檔換桶且都往 LOW** 的部分機制。

##### ⚠️ 方法與限制（⛔ 不要把這組數字當成步驟 1 的替代）

* 母體是**選池 135 檔**（資料新鮮），⛔ 不是步驟 1 要的「全市場合格母體」。
* Wilder 那兩欄是**用比值外推**的，⛔ 不是重算——SQL 難以表達 Wilder 的遞迴平滑。
  真值要用 `indicators.calc_atr` 重算。
* ⚠️ **量測走原始價，python 端走還原價**（`db.py` 預設 `adjusted=True`）。
  `range_pct` 是單日內比值，⛔ 不受還原影響；但 TR 的 `|high − prev_close|` 跨日，
  除權息造成的跳空會被當成真實波動——而 60 根切片（2026-06 ～ 09）正好涵蓋台股除權息旺季。
  **2026-09-17 review 以 `adj_factor` 複算了這一項**：adjusted 情境下 SMA 主導**仍是 22/135**，
  逐檔比較為「adjusted 低於 raw **6 檔**、相同 **129 檔**、高於 raw **0 檔**」。
  ⚠️ 所以**在這 135 檔樣本上** raw ATR 沒有低估 adjusted ATR；
  ⛔ 這是樣本觀察，**不是一般性的公式保證**。

##### 這對裁決的意義

⚠️ 上表顯示**在選池樣本上，預期會改變 basis／bucket 的比例可能偏低**。但兩件事⛔ 不可混為一談：

| | 影響面 | 重測成本 |
|---|---|---|
| 這批分析說得上話 | ✅ 可能較低（⚠️ 僅限選池 135 檔樣本、且為敏感度情境） | ❌ ⛔ 說不上話 |
| 為什麼 | 換桶要同時滿足「atr 主導」與「跨越門檻」 | **P33/P67 重測必須用完整合格母體重算所有 basis**，⛔ 不是只重測 atr 主導的那些標的 |

⛔ **「不同源」是整套 provenance contract 的問題，⛔ 不能限縮成「16～35% 的標的」**：
`VOLATILITY_THRESHOLD_PROVENANCE` 記的是拿 **SMA 側**量出來的門檻，而 runtime 用 **Wilder 側**——
契約層面它整份都不同源，與有多少檔實際換桶無關。
**門檻重測、升 `universe_version`、資料遷移的工程步驟一步都不會少。**

#### 裁決（2026-09-17 使用者確認）：**選項 1——canonical formula ＝ Wilder ATR(14)**

理由：

* runtime 的 adaptive profile 已用 Wilder；實際 ATR zone builder 也用 Wilder。
* Go 的 `CalcATR`（`backend/internal/indicator/atr.go`）同樣是 Wilder。
* 選 SMA 會讓「分桶用的 ATR」與「實際 zone width 用的 ATR」**仍是兩種語意**。
* 選項 3 最後還是要選 bucket authority；authority 若選 Wilder，
  本質上就是選項 1 再加一層欄位契約。

⚠️ **但公式決策與遷移執行要拆開**——這批分析足以支持**架構裁決**，
⛔ 不足以取代正式的門檻量測：

| # | 步驟 | 現在能不能做 |
|---|---|---|
| 1 | 決定 canonical formula ＝ Wilder ATR(14) | ✅ **可以**（架構裁決，不依賴母體） |
| 2 | I-075 回補後，以**資料新鮮的動態全市場母體**、用真正的 `calc_atr` **逐檔重算** | ❌ 被 I-075 擋住；⛔ **不可用 1.130 外推** |
| 3 | 用 `max(wilder_atr_pct, average_range_pct)` 重算 P33/P67 | ❌ 等步驟 2 |
| 4 | 升 `universe_version` | ❌ 等步驟 3 |
| 5 | 更新 provenance、`bucket_edge_low/high` 與 `bucket_hint` | ❌ 等步驟 4 |
| 6 | 完成後再跑 T-003 P2 | ❌ 等步驟 5 |

#### 遷移步驟（⚠️ **公式已定，以下是執行順序**）

⚠️ 2026-09-17 起**完整母體量測⛔ 不再是公式選擇的前置條件**——它的角色改成
**量化影響 ＋ 產生新 P33/P67 ＋ 完成遷移**。舊版「先量測才裁決」那套已移除，
⛔ **不得再引用**。

1. ✅ **已完成**：canonical formula ＝ **Wilder ATR(14)**。
2. **完整合格母體量測**——以資料新鮮的動態全市場母體，用**真正的 `indicators.calc_atr`
   逐檔重算**（⛔ **不可用 1.130 之類的比值外推**）。⛔ 仍被 I-075 擋住；
   ⛔ **不要寫成「319 檔」**——319 是 2026-08-17 那次量測的歷史規模，不是驗收筆數
   （見下方「因此原步驟 1 之前多兩步」）。
3. 用 `max(wilder_atr_pct, average_range_pct)` **重算 P33/P67**。
4. 升 `universe_version`。
5. 更新 `VOLATILITY_THRESHOLD_PROVENANCE`、135 列的 `bucket_edge_low/high` 與 `bucket_hint`，
   並與 T-003「bucket 邊界必須凍結」對齊。
6. **完成前 `SR_SCORING_ADAPTIVE_ZONE_BUILDERS_ENABLED` 維持關閉**；完成後再跑 T-003 P2。

#### 步驟 1 量測（2026-09-10 執行）

⚠️ **這次量測沒有完成步驟 1**——步驟 1 要的是「資料新鮮、且套用既定資格規則的全市場
股票母體」（同一套規則在 2026-08-17 得到 **319 檔**），實際只量到 **125 檔**。
兩件事要分開讀：下方「量到什麼」在它自己的母體上可信，
但「能不能拿來**產生新的 P33/P67**」的答案是**不能**。
⚠️ **2026-09-17 起這句的適用範圍縮小了**：canonical formula 已裁決為 Wilder ATR(14)
（⛔ 不再需要靠量測來選公式），本節資料仍**不足以支撐門檻重測與遷移**。

##### 母體塌縮：同一套規則從 319 檔（2026-08-17）掉到 125 檔，成因是 I-075

`stock_symbols` 裡 503 檔上市股票，依日 K 最後一天分群：

| 是否在選池 | 日 K 最後一天 | 檔數 |
|---|---|---|
| ❌ 池外 | **2026-08-12** | **364** |
| ✅ 池內 | 2026-09-08 | 126 |
| ❌ 池外 | 2026-08-05 | 11 |
| ❌ 池外 | 2026-08-11 / 2026-04-12 | 各 1 |

503 檔裡 **377 檔被判 `stale_candle`**，只剩 125 檔通過 `evaluate_exclusion`，
而且**這 125 檔全部都在選池內**——母體塌縮成選池本身。
（⚠️ 資格規則沒變，變的是資料新鮮度；**319 是 2026-08-17 套同一套規則的結果，不是固定筆數**。）
這正是
[I-075](#i-075重跑選池會因池外資料變舊而靜默通過)，回補成本見該筆。

⚠️ **本次是 I-075 第一次擋到「重跑選池」以外的用途**——它原本只描述選池重跑，
實際上**任何需要全市場母體的量測都會被擋**，包含門檻重測與本筆的步驟 1。

##### 量測條件

`1d`／60 個市場交易日／**2026-06-16 ～ 2026-09-09**／掃描 856 檔（股票 503、ETF 353）。

兩種公式走**同一次 DB 讀取、同一份 60 根切片**——刻意不跑兩次報告再比對，那會把資料滾動
混進公式差異（與 I-075 同一類坑）。公式一律 import 既有實作，不另寫一份：
SMA14 用 `evaluation._atr_pct`；Wilder14 照 `scoring._adaptive_zone_builder_profile`
的形狀呼叫 `indicators.calc_atr`，含 `last_close > 0` 與 `atr > 0` 兩個守門。

##### 對照組：本筆「現象」表那 5 檔

| 標的 | SMA14（09-09） | Wilder14（09-09） | 比值 | 原表（09-02）比值 |
|---|---|---|---|---|
| `0050` | 1.511% | 1.716% | 1.135 | 1.243 |
| `2330` | 1.623% | 1.808% | 1.114 | 1.192 |
| `2478` | 5.977% | 7.271% | 1.217 | 1.184 |
| `5490` | 2.293% | 3.489% | 1.521 | 1.424 |
| `6243` | 3.735% | 5.695% | 1.525 | 1.174 |

方向與量級吻合（資料已滾動 8 天，本來就不會逐位相等）。**Wilder 這一側沒有抄錯。**

##### ⛔ 訂正：「Wilder 系統性高 17～42%」在 125 檔母體上沒有重現

「現象」段那 5 檔全落在分佈的偏高側，不是母體的代表值：

| | P10 | P33 | P50 | P67 | P90 |
|---|---|---|---|---|---|
| `atr_pct` SMA14 | 1.75% | 2.69% | 3.41% | 4.10% | 6.07% |
| `atr_pct` Wilder14 | 2.12% | 3.22% | 3.95% | 4.60% | 6.10% |
| **Wilder/SMA 比值** | **0.963** | 1.076 | 1.130 | 1.196 | 1.327 |

比值全距 **0.754～1.562**，**24/125（19.2%）的 Wilder 比 SMA 低**。

⚠️ **這不等於原敘述已被推翻**——原敘述講的是回補完整的全市場母體，本次量的是 125 檔選池。
在合格母體上是否成立**目前無法回答**，不要把本節當成反面結論。

##### 換桶影響遠小於預期，原因是 `max()` 基準

**情境 a——凍結門檻 ＋ Wilder**，也就是直接打開
`SR_SCORING_ADAPTIVE_ZONE_BUILDERS_ENABLED` 的形狀（runtime 走
`pipeline.py:50-51` → `resolve_zone_builder_config_for_profile`
→ `volatility_bucket_from_profile`，同樣是 `max()` 基準配凍結門檻）。

**只有 2/125（1.6%）換桶，而且兩檔都往低波動走**：

| 標的 | 變化 | SMA14 | Wilder14 | `average_range_pct` |
|---|---|---|---|---|
| `2606 裕民` | NORMAL → **LOW** | 5.126% | 3.956% | 3.236% |
| `6547 高端疫苗` | NORMAL → **LOW** | 4.898% | 4.149% | 3.964% |

**情境 b——Wilder ＋ 重測 P33/P67**（隔離掉母體漂移：兩側都用今天同一母體重取分位數）：
**4/125（3.2%）**，2 上 2 下——`3035 智原`、`2485 兆赫` NORMAL → HIGH；
`2615 萬海`、`2637 慧洋-KY` HIGH → NORMAL。其中 `3035` 與 `2485` 的 basis 值
**在兩種公式下完全相同**，它們的移動純粹來自切點位移，與 ATR 公式無關。

⛔ **不要引用「現行 live 分桶 → Wilder 重測後分桶」的 52/125**——那把母體漂移與
公式變化混在一起，回答不了公式本身的影響。

**為什麼影響這麼小**：`bucket_basis = max(atr_pct, average_range_pct)`，而
**99/125（79.2%）的 basis 就是 `average_range_pct`**。
**這是原本三選一的討論沒有納入的因素**，也是重新評估嚴重度時要帶上的前提。

⚠️ **2026-09-17 訂正**：本段原本接著寫「對這 79% 來說 ATR 用哪個公式對分桶毫無影響」，
⛔ **那句已移除**——「不受公式影響」的正確條件是

```text id="i107_invariance_002"
average_range_pct >= max(atr_pct_sma14, atr_pct_wilder14)
```

而**本節⛔ 沒有載明那 99 檔是在哪一個公式下統計的**。若只比 SMA，
`range` 介於 SMA 與 Wilder 之間的標的會被誤算進「不受影響」那一側
（反例與同類訂正見下方「結構性事實」段）。
⚠️ **上方情境 a／b 的換桶數（2/125、4/125）⛔ 不受這個缺口影響**——
那兩組是用 Wilder **逐檔實際重算**的結果，不是由這個 79% 推導出來的。

切點對照：

| | P33 | P67 |
|---|---|---|
| 凍結常數 | 0.046089927430152715 | 0.06278197721225691 |
| 今天重測（SMA） | 0.038855480706969490 | 0.05242555539723416 |
| 今天重測（Wilder） | 0.038855480706969490 | 0.050221561858518386 |

P33 兩者完全相同，同樣是因為該位置的 basis 是 `average_range_pct`。

##### 因此原步驟 1 之前多兩步：回補與母體定義（2026-09-10 定案）

0. **回補池外標的的日 K**（2026-09-10 的缺口是約 377 檔 × 約 19 個交易日）。
1. **先決定母體是固定 cohort 還是動態規則**，⛔ **不要寫成「讓 319 檔母體重新可量」**
   （2026-09-10 review 訂正——回補後重新套用流動性、上市狀態與資料完整度規則，
   合格數量**不保證仍是 319**）：

   | 選項 | 內容 | 適用時機 |
   |---|---|---|
   | **固定 cohort** | 釘住 2026-08-17 那批原始 319 檔，只比較公式差異。**此時 319 才是必要筆數** | 只想隔離「公式」這一個變因時 |
   | **動態母體** | 回補後重新套用相同資格規則，檔數可以不是 319 | **要重測「當下母體」的 P33/P67 時用這個** |

   本筆步驟 3 的目的是重測當下母體的分位數，因此**預設走動態母體**。
   **驗收條件是「母體規則與資料新鮮度」，⛔ 不是「恰好 319 檔」。**
2. 在該母體上重跑本節的量測。
3. ~~裁決 canonical formula~~ ✅ **已於 2026-09-17 裁決為 Wilder ATR(14)**，
   ⛔ 這一步不再是流程的一部分。
4. **依裁決結果執行——實際走的是下表 ①**（②③ 保留為當時的分支紀錄，⛔ 不再是開放選項）：

   | 裁決 | 門檻要不要重測 | `universe_version` | bucket authority |
   |---|---|---|---|
   | **① 統一 Wilder ATR(14)**（公式改變） | **要**——以該公式與同一 `max(atr_pct, average_range_pct)` 基準重算 P33/P67，更新凍結門檻與 `VOLATILITY_THRESHOLD_PROVENANCE` | **升版**，並同步 `bucket_edge_low/high` 與 `bucket_hint` | Wilder，evaluation 與 runtime 同源 |
   | **② 統一 TR SMA(14)**（維持現狀） | ⛔ **不是本筆的必要關閉條件** | 「要不要因母體漂移升版」是**另一個獨立決策**，需另行裁決，不能當成本筆的附帶結果 | SMA14；**runtime 的 `_adaptive_zone_builder_profile` 要改成 SMA14** 才算同源 |
   | **③ 承認是兩個指標**（`atr_pct_sma14` / `atr_pct_wilder14`） | **先決定 bucket authority，再套 ① 或 ②** | 同左 | ⛔ **必須明寫哪一個是 bucket authority**——這正是原選項 3 沒寫完的部分 |

   ⚠️ **判準統一是「裁決後的 bucket authority 與 v2 門檻的 provenance 是否同源」**
   （`VOLATILITY_THRESHOLD_PROVENANCE` 記的基準是 **TR SMA(14)**）：

   * **不同源**（authority ＝ Wilder）→ **重測門檻與升版是必要動作，⛔ 不能選「不升版」**；
   * **同源**（authority ＝ SMA14）→ 重測不是必要動作，「要不要因母體漂移升版」另行裁決，
     此時升版與不升版**才都是合法結果**。

   ⚠️ **選項 ③ 不是「待定」，而是「先決定 bucket authority」**——一旦決定，
   門檻要不要重測與 `universe_version` 要不要升版，就依上面的同源判準處理。
   ⛔ authority 沒定之前這一支無法執行；若不打算定，就先明確撤銷選項 ③。

   ⚠️ 更新池資料時注意筆數：`evaluation_universe` 是 135 筆 `active`，
   但不指定 symbols 的 full-market 路徑母體是 134 檔（`2867` 已下市，⚠️ **那是正確行為**；
   缺的是對帳證據，見
   [I-113](#i-113i-107-量測把-135-筆-active-cohort-與-134-筆-listed-eligible-cohort-混為同一母體且沒有對帳證據)）。
5. 完成後才跑 [`todo.md`](./todo.md) T-003 P2 的 coarse sweep
   （⚠️ 公式已裁決為 **Wilder ATR(14)**，T-003 那側的執行順序已同步收斂成單一路徑；
   舊的三分支只作為歷史裁決紀錄保留在本筆）。

⚠️ **P33/P67 只保證「量測母體」本身近似三等分**——固定的 evaluation pool 是人工決策的子集，
不是量測母體，它的分佈只能**預期較均衡**，**不保證精確三等分**。

⚠️ **替代路線，尚未採用**：若回補成本不可接受，另一個選項是把 canonical 母體的定義
從「全市場流動性合格股票」（2026-08-17 套此規則得到 319 檔）改成「選池」。那會讓步驟 1 立刻可執行（本節就是），
但**等於換掉凍結門檻的母體，屬於 contract 變更**，要另外裁決，不能當成省事的預設。

#### 已知限制（在**遷移**完成前成立）

⛔ **evaluation／選池的 bucket 與未來 runtime adaptive 的 bucket 尚未證明同義。**
現有報表、`evaluation_universe.bucket_hint`、前端顯示的 bucket 都是 **TR SMA(14)** 基準；
不要拿它們去推論自適應 builder 打開後 runtime 會怎麼分類。

#### 關閉條件

canonical formula 有結論，evaluation、`selection_report.py`、runtime 三處與
`VOLATILITY_THRESHOLD_PROVENANCE` 同源；若公式改變則門檻已重測、`universe_version` 已升、
135 列邊界已更新。決策結果歸檔到 [`sr-zone-scoring.md`](./sr-zone-scoring.md)。

---

### I-108：volatility profile 沒有完整拒絕非有限的 `close`，會產出看似合法的 `0.0`

| 欄位 | 內容 |
|---|---|
| 狀態 | 待修復 |
| 嚴重度 | 低（live PostgreSQL 路徑取不到 `inf`；**但 `--csv` 明確可達，SQLite 也擋不住**） |
| 分類 | Python / 健壯性 |
| 建立日期 | 2026-09-04 |
| 來源 | I-106 計畫書為了寫 fixture 而做的非有限值實測 |

#### 現象

`evaluation.py:303` 的守門只有 `if last_close <= 0: return None`。
`float("inf") <= 0` 是 `False`，於是流程繼續：

```
atr / inf = 0.0   →   _clean_metric(0.0) = 0.0（有限值，不會變 None）
```

**實測**（30 根合成資料）：`last_close = +inf` → `atr_pct = 0.0`。

對照組：`last_close = NaN` → `atr / nan = nan` → `_clean_metric` → **`None`**（正確）。
`last_close = 0` → 被既有守門擋掉 → `None`（正確）。
**只有 `+inf` 這條路徑會產出一個看起來正常的值。**

#### bucket 的實際影響（訂正）

⛔ **前一版寫「於是會被判成 `LOW_VOLATILITY`」是錯的**——那句話忽略了
`volatility_bucket_from_profile` 用的是 `basis = max(atr_pct, average_range_pct)`
（`zone_builder.py:405`）。`atr_pct = 0.0` 在 `max()` 裡是最小的那個，
**通常會被另一個分量整個蓋過去**。

實測（30 根合成資料，只把**最後一根** `close` 換成 `+inf`）：

| fixture 波動 | 正常 `atr_pct` | `+inf` 後 `atr_pct` | `+inf` 後 `average_range_pct` | bucket |
|---|---|---|---|---|
| 2%   | 0.0200 | **0.0** | 0.01933 | `LOW_VOLATILITY`（**與正常時相同**） |
| 5.5% | 0.0550 | **0.0** | 0.05317 | `NORMAL_VOLATILITY`（**與正常時相同**） |
| 8%   | 0.0800 | **0.0** | 0.07733 | `HIGH_VOLATILITY`（**與正常時相同**） |

正確的說法是三段：

1. **`atr_pct` 本身一定是錯的**——該回 `None` 卻回 `0.0`，一個看似合法的數字；
2. **bucket 只在 `average_range_pct` 也低於 `LOW` 門檻（或為 `None`）時才會被拖成 `LOW`**；
3. 其餘情況 bucket 由另一個分量決定、外觀正常，**於是這個錯誤更難被發現**——
   `atr_pct` 欄位已經是垃圾，卻沒有任何下游徵兆。

⚠️ **另一個入口：`average_range_pct` 自己也守不住 `+inf`。**
`_volatility_profiles()`（`evaluation.py`）算的是 `(high - low) / close`，
再用 `.replace([np.inf, -np.inf], np.nan).dropna()` 清理——但 `(h - l) / inf` 的結果是
**`0.0`（有限值）**，清不掉。實測：**整段 `close` 都是 `+inf` 時
`atr_pct` 正確回 `None`，`average_range_pct` 卻是 `0.0`，bucket 被判成 `LOW_VOLATILITY`。**
「資料壞掉的標的被歸類成最穩」這個情境**確實存在，但入口是 `average_range_pct`，
不是 `_atr_pct`**。修正範圍要涵蓋兩者。

#### 可達性

* ✅ **CSV 路徑明確可達**：`evaluation.py:3403` 的 `--csv` → `_load_csv_sources`
  → `load_ohlcv_csv`，pandas 預設會把 `inf` / `Infinity` 字面值讀成 `float("inf")`。
* ⛔ **live PostgreSQL 路徑不可達**：`candles.close` 是 `DECIMAL(10,2)`
  （`migrations/postgres/001_create_candles.sql:9`）。實測 PostgreSQL 16.14：
  `INSERT INTO t(close numeric(10,2)) VALUES ('Infinity')` →
  `ERROR: numeric field overflow / A field with precision 10, scale 2 cannot hold an infinite value`。
  ⚠️ **擋住它的是宣告精度，不是 CHECK**——同一測試裡不帶精度的 `numeric` **接受** `Infinity`，
  而 `060_candle_positive_price_check.sql` 的 `close > 0` 對 `Infinity` 為真、擋不下來。
* ⚠️ **SQLite 未排除**：`close` 是 `REAL`、約束同樣只有 `close > 0`
  （`migrations/sqlite/060_candle_positive_price_check.sql:14,20`）。
  實測：以該 DDL 建表後 `INSERT` `float("inf")` **成功寫入並讀回 `inf`**。
* ⚠️ **Go 寫入前的守門也擋不住**：`fetcher.go:245` 只比 `c.Close <= 0`，
  `inf <= 0` 為 `false`，直接放行。

因此範圍是「**目前 live PostgreSQL DB 路徑不可達；CSV 明確可達，
SQLite／直接 repository 寫入也未完整排除**」，而不是前一版寫的「DB 路徑不可達」。

#### 處置

✅ **定案：沿用現有的逐列清理語意，不改成「整檔失效」。**
前一版把「剔除單列」與「整檔判為不可用」並列成兩個選項、關閉條件卻只寫得出後者，
是沒定案就先寫驗收——這裡收斂掉。

選逐列的理由：`average_range_pct` 現行就是逐列清理（`NaN` 列丟掉、其餘照算），
`_atr_pct` 的 `last_close <= 0` 也只是**除數**守門而不是整檔守門。
改成「任何一列 `close` 非有限就整檔 `UNKNOWN`」是**更嚴格的新 contract**，
不在本筆範圍。

⛔ **前一版寫「會改動情境 1／3／6／8」是錯的。** 那條 contract 的判準是
**`close` 非有限**，所以涉及的是 `close` 為 `NaN` / `Inf` 的**情境 3／6／7／9**：

* **情境 1**（`high=NaN`，`close` 仍有限）**不觸發**；
* **情境 8**（`close=0`）也**不觸發**——`0.0` 是有限值，它是被既有的
  `last_close <= 0` 擋掉的，與「非有限」是兩條不同的守門。

**兩個 contract 的結果差異在情境 3／6／7**；情境 9 兩者殊途同歸：

| 情境 | 現況 | 逐列（本筆定案） | 整檔失效（未採用） | 兩者是否不同 |
|---|---|---|---|---|
| 3 整列 `NaN` | 0.02 / 0.02 / LOW | **完全不變**（實測） | → `UNKNOWN` | **是** |
| 6 `last_close=NaN` | `None` / 0.02 / LOW | **完全不變**（實測） | → `UNKNOWN` | **是** |
| 7 `last_close=+inf` | `0.0` / 0.01933 / LOW | `None` / 0.02 / **`LOW`**（實測） | → `UNKNOWN` | **是** |
| 9 全部 `close=+inf` | `None` / `0.0` / LOW | `None` / `None` / **`UNKNOWN`**（實測） | → `UNKNOWN` | 否 |

⛔ **不要把「相對現況有變」與「兩個 contract 之間有差異」混為一談**——前一版寫
「7／9 在兩種 contract 下都會變，不是差異點」正是犯了這個錯。情境 7 兩種 contract
都會改動現況，但**改成的結果不同**（逐列 → `LOW`，整檔失效 → `UNKNOWN`），
所以它是差異點；只有情境 9 兩邊最後都落在 `UNKNOWN`。

也就是說，改用整檔失效會把「一根壞列」升級成「整檔沒有波動度可用」，
**連帶改掉 `NaN` 現行被逐列丟棄的既有行為，也會讓情境 7 從 `LOW` 變成 `UNKNOWN`**
——這正是不採用它的理由。
若日後要改用整檔失效，必須把 contract 寫完整（是只看 `close`，
還是連 OHLC 任一欄非有限、`close <= 0` 都算），並重建對應 fixture。

**兩處改動：**

1. **`_atr_pct`**：守門改成 `if not math.isfinite(last_close) or last_close <= 0`。
   ⚠️ **只加除數守門，不動 TR 的逐列清理**——`atr_pct` 是用**最後一根 close** 正規化的，
   最後一根是垃圾就沒有有意義的分母，該回 `None`。
   `math` 已經 import 過（`_clean_metric` 在用），不需要新相依。
2. **`_volatility_profiles` 的 `average_range_pct`**：在算 `range_pct` **之前**
   剔除 `close` 非有限的列（`recent[np.isfinite(recent["close"].astype(float))]`）。
   現行的 `.replace([np.inf, -np.inf], np.nan)` 只清得掉**結果**為 `inf` 的列，
   清不掉 `(h - l) / inf = 0.0`。

⛔ **過濾後的 df 不可以拿去餵 `_atr_pct`**——那會讓「最後一根壞掉」變成
「用倒數第二根當分母」，靜默算出一個有限值，等於換一種方式說謊。
`_atr_pct` 要收到**未過濾**的 `recent`，由它自己的守門回 `None`。

#### 處置後的預期輸出（原型實測，2026-09-04）

30 根合成資料，`→` 標示與現況不同者：

| 情境 | 現況 `atr_pct` / `avg` / bucket | 處置後 |
|---|---|---|
| 正常有限 | 0.02 / 0.02 / LOW | **完全不變** |
| → 最後一根 `close=+inf` | **0.0** / 0.01933 / LOW | **`None`** / **0.02** / LOW |
| → 中段 `close=+inf`（tail14 內） | `None` / 0.01933 / LOW | `None` / **0.02** / LOW |
| → **全部 `close=+inf`** | `None` / **0.0** / **LOW** | `None` / **`None`** / **`UNKNOWN`** |
| 最後一根 `close=NaN` | `None` / 0.02 / LOW | **完全不變** |
| 最後一根 `close=0` | `None` / 0.02 / LOW | **完全不變** |
| 中段 `high=NaN` | 0.01929 / 0.02 / LOW | **完全不變** |

三件事值得先講清楚：

* **bucket 只在「全部 `close` 非有限」時改變**（LOW → UNKNOWN）。單一壞列時
  `average_range_pct` 仍由其餘有效列算得出來，bucket 由它決定——這正是逐列語意。
* `average_range_pct` **本身會變**（0.01933 → 0.02）：現況把 `inf` 那列當成振幅 0
  混進平均，處置後那列被剔除。這是修正，但**會動到既有數值**，golden 要跟著更新。
* `NaN` / `0` / 中段 `high=NaN` **一位數都不變**——非回歸案例要把這幾條釘住。

#### 實作計畫（最低限度）

**受影響檔案**：`python/backtest/modular/sr_scoring/evaluation.py`
（`_atr_pct`、`_volatility_profiles`）。**不動** `zone_builder.py`——
`volatility_bucket_from_profile(None, None)` 本來就回 `UNKNOWN_VOLATILITY`。

**測試**：`python/tests/`（與 I-106 的 A 層 golden 同一組 fixture），涵蓋
* 上表七個情境全部，**四個「完全不變」的要當非回歸斷言寫死**；
* 三種 `inf` 位置分開測：**單一最後一根／單一中段／全部**——只測其中一種會漏掉
  「bucket 只在全部非有限時才變」這個結論；
* `-inf` 與 `+inf` 各一（守門用 `math.isfinite`，兩者應同行為）。

**與 I-106 的順序**：⚠️ **I-106 先做完、本筆才動手。**
理由是**基礎設施依賴**——本筆的測試要沿用 I-106 建立的版控 OHLC fixture 與
golden 比對機制，沒有那套東西就得自己再造一份。

⛔ **不要寫成「反過來做 I-106 的 golden 一建立就是紅的」**——那個理由不成立：
先做 I-108 的話，I-106 只會直接以**修正後**的行為建立 golden，不會先紅。
順序是為了不重造 fixture，不是為了避開失敗。

依現在這個順序，本筆會改動 I-106 golden 裡情境 7 與情境 9 的值
（情境 7：`atr_pct` `0.0` → `None`；情境 9：`average_range_pct` `0.0` → `None`、
bucket `LOW` → `UNKNOWN`），**同一個 commit 內更新 golden 並移除
「I-108 修正前的觀察值」註解**。

⚠️ **這是行為變更**：`I-106` 的 golden 檔會記錄修正前的 `0.0`，
**本筆修好時要同步更新 I-106 的 golden 與測試註解**（那裡已標明是「I-108 修正前的觀察值」）。

#### 關閉條件

「處置後的預期輸出」那張表的七個情境全部成立，具體是：

1. **最後一根 `close` 為 `±inf`** → `atr_pct` 回 `None`（不再是 `0.0`）；
   `average_range_pct` 由**其餘有效列**算出有限值；bucket 由它決定。
2. **全部 `close` 非有限** → 兩個 metric 都是 `None`，
   bucket 為 `UNKNOWN_VOLATILITY`（不再是 `LOW_VOLATILITY`）。
3. **有限正常資料、`NaN`、`0` 的輸出逐位不變**（非回歸斷言）。

且 I-106 的 golden 已在同一個 commit 內同步更新、
「I-108 修正前的觀察值」註解已移除。

**歸檔位置**：[`sr-zone-scoring.md`](./sr-zone-scoring.md) 的
「Volatility bucket 門檻＝凍結的全市場分位數」章節之下，補一節現況說明，保留三件事：

1. **非有限 `close` 採逐列清理**——該列從 `average_range_pct` 的母體剔除，
   其餘列照算；不是整檔失效。
2. **ATR 與 average range 的輸入處理不同**——`atr_pct` 是**除數**守門
   （最後一根 `close` 非有限或 `<= 0` 就回 `None`，不改 TR 的逐列清理）；
   `average_range_pct` 是**逐列**守門。兩者刻意不一樣，理由寫進去。
3. **有效輸入全部消失時回 `UNKNOWN_VOLATILITY`** 的契約——
   `volatility_bucket_from_profile(None, None)` → `UNKNOWN`，
   ⛔ **不是** `LOW_VOLATILITY`。

---

### I-113：I-107 量測把 135 筆 active cohort 與 134 筆 listed-eligible cohort 混為同一母體，且沒有對帳證據

| 欄位 | 內容 |
|---|---|
| 狀態 | **待修復**（2026-09-17 使用者確認裁決：⚠️ **維持 `active`／`is_listed` 可逆契約⛔ 不自動停用**，對帳責任流採 **方案 B——`python/db.py` 新增唯讀 reconciliation 查詢**。⛔ 已查證 `active` 與 `is_listed` 不連動是明文契約、⛔ 不是漏收；待實作的是 cohort 對帳輸出） |
| 嚴重度 | 中（**只影響「把不指定 symbols 的 full-market report 拿來代表或對照 evaluation cohort、卻沒有 reconciliation」的工作流**；⛔ **full-market selection 本身沒有錯**——它建立的就是「仍上市的全市場母體」。缺的是 135 vs 134 的對帳證據，差在哪不會有任何訊息） |
| 分類 | 資料一致性 / 評估標的池 |
| 建立日期 | 2026-09-10 |
| 來源 | I-107 步驟 1 量測時，把 `evaluation_universe` 的 135 筆 `active` cohort 與 full-market report 可辨識的 134 檔當成同一個母體（135 vs 134）|

#### 事實（2026-09-10 對 live 唯讀查證）

| 欄位 | 值 |
|---|---|
| `evaluation_universe.active` | `true` |
| `evaluation_universe.universe_role` | `primary` |
| `stock_symbols.security_type` | 股票 |
| **`stock_symbols.is_listed`** | **`false`** |
| 日 K 最後一天 | **2026-08-18** |

`evaluation_universe` 仍是 135 筆 `active=true`；符合這個形狀的只有 `2867` 一筆。

#### 影響範圍：只有「不指定 symbols」的路徑，⛔ 不是所有 Python 分析路徑

⛔ **本筆初版寫「靜默從所有 Python 分析路徑消失」是錯的**，2026-09-10 review 訂正。
`is_listed` 這道濾網只在**產生候選清單**的那一段，不在**分析**那一段：

| 路徑 | 會不會排除 `2867` |
|---|---|
| `selection_report.py:717` → `db.fetch_symbol_universe()`（不帶 `symbols`） | ✅ **會**——`WHERE is_listed = :listed`（`python/db.py:374`，`listed=True`） |
| `evaluation.py` 的 `_load_db_sources()` → `fetch_candles(symbol, …)` | ❌ **不會**——逐檔直接取 K 棒，**完全不檢查 `is_listed`** |

全 repo（排除 tests）只有 `selection_report.py:717` 呼叫 `fetch_symbol_universe`。
所以 `run_evaluation` / `run_builder_sweep` 只要 `--symbols` 裡帶了 `2867`，
**它照樣會被載入並算出 profile**——用的是停在 2026-08-18 的 K 棒
（`_volatility_profiles` 本身沒有 stale 判定，那是 `selection_report` 才有的邏輯）。

**問題出在哪**：`2867` 在**不指定 symbols 的全市場路徑**上從一開始就沒有進入母體——
不是算不出 profile 被排除，是根本沒被載入，因此**不會出現在任何排除原因統計裡**，也沒有 warning。
⚠️ **那條路徑這樣做是對的**（它要的就是「仍上市的全市場母體」）；
⛔ **錯的是把它的結果拿來代表 evaluation cohort 卻不留對帳**——
「池有 135 檔」與該報告實際跑到的 134 檔之間，沒有東西對得起來。

`migrations/postgres/066_evaluation_universe.sql:29` 的註解寫「`false` ＝ 保留紀錄但不再納入每日維護」。
⚠️ **2026-09-17 訂正**：那句話只描述 `active=false` 的語意，⛔ **並沒有**宣稱
`active=true` 就一定會被納入——`active=true` 仍要再經過**本輪的 listing eligibility 過濾**
（見下方「已查證」②）。⛔ 本筆初稿寫的「與那句話的語意對不上」因此不成立。

#### 已查證（2026-09-17，讀碼 ＋ live 唯讀查詢）

原本列為「尚未查證」的兩件事都查清楚了。

**① `is_listed` 是怎麼變成 `false` 的 → TWSE ISIN 名單同步，⛔ 與 T-071 無關。**

寫入點只有一處，`store/stock_symbol_repo.go` 的 `markMissingDelisted()`：

```sql id="i113_mark_delisted_001"
UPDATE stock_symbols SET is_listed = false, updated_at = <seenAt>
WHERE is_listed = true AND last_seen_at < <seenAt>
```

同步時每個出現在官方名單的 symbol 都會把 `last_seen_at` 推到 `seenAt`，
**本次快照缺席**的就被標為下市（用浮水印取代逐一列舉的 `NOT IN`）。
⚠️ 所以它反映的是**官方名單的缺席**，⛔ 不是 T-071 的對帳結果——T-071「不驅動
`is_listed`」的約定沒有被違反。

**⚠️ 而且 `2867` 是真的下市了**，⛔ 不是資料錯誤：

| 欄位 | 值 |
|---|---|
| `last_seen_at` | 2026-08-30（最後一次出現在官方名單） |
| `delisted_date` | **2026-09-01** |
| `delisted_event_id` | 1（有正式的下市事件紀錄） |

**② 是否刻意保留在池內 → ⚠️ 是刻意的，而且是明文的可逆契約。**

⛔ **本節 2026-09-17 初稿寫成「沒有機制維護、所以不是刻意保留」，那是錯的**，
成因是**只查了寫入端（`SetActive()` 沒有自動呼叫者）卻沒查消費端**。既有契約明文寫著：

> **刻意不採「一次性把 `evaluation_universe.active` 設 false」**：那會在主檔誤判
> （例如某天清冊抓取不完整）時**靜默清掉池成員**，而重新入池是人工動作。
> 每輪重新過濾則是可逆的——主檔隔天恢復，抓取就自動恢復。
>
> —— `docs/architecture.md`「日 K 維護」的下市過濾段，
> 同一段註解也寫在 `backend/internal/scheduler/scheduler.go` 的 `dropDelistedSymbols`

| 狀態 | 語意 | 由誰維護 |
|---|---|---|
| `evaluation_universe.active` | **cohort membership**（人工／選池） | 選池流程；`SetActive()` 的唯一入口是 API `PATCH /api/v1/evaluation-universe/:symbol` |
| `stock_symbols.is_listed` | **本輪是否具備上市資格** | `stock_symbol_sync` 每日自 TWSE 清冊同步 |

⚠️ **兩者刻意不連動**：`active` 決定 **cohort membership**，
而**只有已知 `is_listed=false` 才在本輪排除**——⛔ **不是嚴格的 `active AND is_listed`**。
主檔查無或查詢失敗時一律 **fail-open 保留**（`internal/scheduler/scheduler.go:1215` 起的三態判定）：

```text id="i113_eligibility_001"
active AND ( is_listed = true  OR  主檔查無該 symbol  OR  主檔查詢失敗 )
```

⛔ **寫成 `active AND is_listed` 會誤導後續實作者把 unknown 也靜默排掉**，
而那正是契約裡「多抓一點可接受、靜默少抓不可接受」要防的事。
可逆性由 `TestEvaluationUniverseSyncResumesAfterRelisting`（`internal/scheduler/scheduler_test.go:1980`）釘住。
所以「`SetActive()` 沒有自動呼叫入口」**只能證明兩份狀態刻意不連動**，
⛔ 證明不了系統漏做退池。

#### 真正的缺口：⛔ 不是「沒有回收路徑」，是**對帳不可見**

⛔ 初稿寫的「池成員下市／停牌後沒有任何回收路徑」也不準確，兩處要訂正：

* **日 K 維護路徑本來就有每輪過濾**，而且**會計數**——`dropDelistedSymbols` 回傳
  `(保留的標的, delisted 數, 主檔查無數)`，並寫進 log（`internal/scheduler/scheduler.go:1193` 的
  `zap.Int("delisted", …)`）。三態判定（`true` 保留／`false` 過濾／**主檔查無時 fail-open 保留**）
  也都在契約裡。
* ⛔ **「停牌」不等於 `is_listed=false`**，⛔ 不要在這裡混用——`is_listed` 反映的是
  TWSE 清冊的缺席（見上方 ①）。

⚠️ **⛔ 這⛔ 不是 `selection_report.py` 的缺陷**（2026-09-17 再訂正）：
不帶 symbols 呼叫 `fetch_symbol_universe()` 時，它建立的本來就是
**「目前仍上市的全市場母體」**——把 `is_listed=false` 的 `2867` 排除**是正確行為**。

**真正出錯的是量測流程**：I-107 把 `evaluation_universe.active` 的 **135 筆 cohort membership**
直接拿去和 full-market report 裡可辨識的 **134 檔**相比，**卻沒有留下 reconciliation**。
兩者是不同的母體定義，⛔ 不該當成同一個數字。

⛔ **修法⛔ 不是改 `fetch_symbol_universe()` 的全市場母體，也⛔ 不是把 `2867` 納入 P33/P67**——
新增的 reconciliation 是**獨立旁證**，⛔ 不參與 selection、分位數或 bucket 計算。

相關的程式碼事實（**供理解兩個母體為何不同，⛔ 不是要改它**）：

```python id="i113_universe_gap_001"
# python/db.py:361-375
def fetch_symbol_universe(symbols: list[str] | None = None) -> list[dict]:
    if symbols:
        sql = text(base + " WHERE symbol IN :symbols")      # ⚠️ ⛔ 不過濾 is_listed
    else:
        sql = text(base + " WHERE is_listed = :listed")     # ← 靜默排除 2867
```

`selection_report.py:717` 走的正是 `fetch_symbol_universe()`（不帶 symbols）那一條，
所以它的母體是 **listed-eligible 的全市場**，⛔ **它從未宣稱自己在跑 135 檔 evaluation cohort**。
⚠️ **要修的是工作流**：把這份 full-market report 拿來代表或對照 evaluation cohort 時，
⛔ 不得沒有 reconciliation。⛔ 與 `active` 該不該轉 false 無關。

#### 裁決（2026-09-17 使用者確認）

**維持既有可逆契約**，⛔ 不自動把 `active` 轉成 `false`：

| 項目 | 裁決 |
|---|---|
| `2867` | ⛔ **不做單筆資料修改** |
| `universe_version` | ⛔ **不因這件事升版** |
| 重新上市 | 保留 cohort membership，下一輪自動恢復 |

要補的是**可見性**——凡是宣稱在跑「135 檔池」的路徑，都要產出這組對帳：

**固定九欄位**（2026-09-17 使用者裁決）。成功時：

```json id="i113_reconciliation_001"
{
  "cohort_source": "evaluation_universe.active",
  "pool_members_total": 135,
  "eligible_members_total": 134,
  "excluded_unlisted_count": 1,
  "excluded_unlisted_symbols": ["2867"],
  "unknown_master_count": 0,
  "unknown_master_symbols": [],
  "reconciliation_status": "ok",
  "error_category": null
}
```

查詢失敗時**照樣產出 artifact**，⛔ 不是缺席：

```json id="i113_reconciliation_002"
{
  "cohort_source": "evaluation_universe.active",
  "pool_members_total": null,
  "eligible_members_total": null,
  "excluded_unlisted_count": null,
  "excluded_unlisted_symbols": null,
  "unknown_master_count": null,
  "unknown_master_symbols": null,
  "reconciliation_status": "unavailable",
  "error_category": "database_query_failed"
}
```

⚠️ **為什麼是「產出 unavailable」而不是「直接中止」**：artifact 證明**有執行但對帳失敗**，
又⛔ 不會被讀成「沒有落差」。直接中止會把**執行失敗**與**根本沒執行**混成同一種缺席。

⚠️ **`error_category` 是獨立欄位，⛔ 不得塞進 `reconciliation_status` 字串**——
既然要求穩定的錯誤類別，它就該是可枚舉、可比對的欄位。

##### 欄位語意

| 欄位 | 語意 |
|---|---|
| `cohort_source` | cohort authority 是誰（⛔ 不要讓讀的人猜） |
| `eligible_members_total` | **已上市 ＋ 主檔查無後 fail-open 保留**的成員（⛔ 不是只有 `is_listed=true`） |
| `unknown_master_*` | 主檔查無那一態，⛔ **不得併進 `excluded_unlisted`**——兩者處置相反 |
| `reconciliation_status` | `ok`／`unavailable` |
| `error_category` | **封閉枚舉**；`ok` 時為 `null`（合法值見下表） |

##### 不變式（⛔ 兩組都要成立）

**`reconciliation_status == "ok"`**：

* 六個 counts／lists **全部非 null**；`error_category` 為 **null**。
* 每個 list 的**長度等於對應的 count**。
* `pool_members_total == eligible_members_total + excluded_unlisted_count`
* `unknown_master_count` **已包含在** `eligible_members_total` 之內。

**`reconciliation_status == "unavailable"`**：

* 六個 counts／lists **一律 null**——⛔ **不得用 `0` 或 `[]`**。
* `error_category` 必須是**封閉枚舉的合法值**——⚠️ **現階段唯一合法的非 null 值是
  `database_query_failed`**：

  | 值 | 何時用 |
  |---|---|
  | `null` | **只在** `reconciliation_status == "ok"` 時 |
  | `database_query_failed` | cohort 查詢本身失敗（連線、SQL、逾時） |

  ⛔ **要新增類別就要同步更新本表**——⛔ 不得在程式裡臨時發明字串，
  那會讓下游的分類統計靜默失準。
* ⛔ **原始 exception 只進 log／stderr，⛔ 不寫進 artifact**。

##### ⚠️ 產出 artifact ⛔ 不等於執行成功

| 情境 | scheduler（日 K 回補） | 對帳報告 |
|---|---|---|
| 主檔查詢整體失敗 | **fail-open**：維持全量回補（寧可多抓） | **fail-closed**：⛔ 不得假裝全部 eligible |

⚠️ **operational fail-open 與報告 fail-closed 是兩件不同的事，⛔ 不要混寫。**
unavailable 時：

* artifact **可以落地**，供追蹤與監控。
* ⛔ **但這次報告⛔ 不得被視為「cohort reconciliation 通過」。**
* 依賴 cohort 證據的**匯入、門檻重測、升版或正式 P2 必須中止**。
* CLI **寫完 artifact 後回傳非零 exit code**——⚠️ **「有證據產出」⛔ 不等於「執行成功」**。

⛔ **最糟的輸出是六個零值卻標成 `ok`**——那讓「沒有落差」與「沒查到」看起來一模一樣。

⚠️ **關閉條件要移除「自動 `SetActive(false)`」這個選項**——它⛔ 不是普通選項，
而是推翻既有可逆契約的另一次設計變更。

#### 關閉條件

⚠️ **單一路徑，⛔ 不是「任一即可」**（2026-09-17 訂正——舊版把「自動 `SetActive(false)`」
列為第一個合法選項，與上方正文直接矛盾）：

1. **維持 `active` 與 `is_listed` 分離**——⛔ 不修改 `2867`、⛔ 不因本項升 `universe_version`。
2. **凡是宣稱在跑 evaluation cohort 的路徑，都要輸出 membership／eligible／excluded 對帳**——
   ✅ 責任流已裁決為 **方案 B**（`python/db.py` 新增唯讀 reconciliation 查詢），
   **固定九欄位**、兩組不變式與三態處置見上方「裁決」與「對帳之前要先定 cohort 由誰提供」。
3. 行為歸檔到 [`database-schema.md`](./database-schema.md) 的 `evaluation_universe` 章節
   或 [`architecture.md`](./architecture.md)。

⛔ **「未來自動停用下市成員」⛔ 不是本筆的關閉分支**——它推翻既有可逆契約，
要另立一次 contract change。

##### ⚠️ 對帳之前要先定「cohort 由誰提供」——⛔ 目前的輸入根本拿不到

`selection_report.py:717` 呼叫 `fetch_symbol_universe()` **不帶參數**，載入的是
**全市場仍上市標的**；它⛔ **不知道 evaluation cohort 是哪 135 檔**。
所以那九個欄位現在只是**期望輸出**，⛔ 還不是可執行契約。三條可選的資料流：

| 方案 | 內容 | 代價 |
|---|---|---|
| A | **呼叫端傳入** active symbols | selection 這一側不必碰 DB，但每個入口都要記得傳 |
| B | 新增**專門讀 `evaluation_universe` 的唯讀查詢** | 單一真相源；`python/db.py` 多一個函式 |
| C | 擴充現有 `--pin-symbols` 的對帳 | 重用既有機制，⚠️ 但**只在 `--import-payload` 那條路徑上處理**（`selection_report.py:686` 產出 `missing_symbols`、`:773-775` 發 warning，整段包在 `if args.import_payload:` 裡），而且⛔ **分不出「未上市」與「主檔不存在」**——那正是 `dropDelistedSymbols` 三態裡處置相反的兩態 |

**2026-09-17 使用者確認：採 B。** ⛔ 不選 A 是因為每個呼叫端都可能漏傳或傳入過期清單；
⛔ 不選 C 是因為 `--pin-symbols` 是人工輸入，且目前分不出「未上市」與「主檔缺席」。
（A／C 保留為評估紀錄，⛔ 不再是開放選項。）

B 的形狀：

| 項目 | 內容 |
|---|---|
| cohort authority | `evaluation_universe.active` |
| 取值方式 | **單一 SQL**，`LEFT JOIN stock_symbols`——⚠️ 同一個 statement 才拿得到**一致快照** |
| `is_listed = true` | `eligible` |
| `is_listed = false` | `excluded_unlisted` |
| **無對應主檔** | `unknown_master`，⚠️ **仍計入 `eligible`**（fail-open，與 scheduler 同向） |
| 查詢失敗 | **產出 `reconciliation_status="unavailable"` 的 artifact**（counts／lists 一律 `null`、帶 `error_category`），⛔ **不得中止到沒有 artifact**，也⛔ **不得產出看似成功的零值**；CLI 仍回**非零 exit code**，下游一律中止 |
| 輸出位置 | 獨立的 `evaluation_cohort_reconciliation` 區塊 |
| 邊界 | ⛔ **不影響** full-market selection 母體、P33/P67 與 `selected_symbols` |

⚠️ **這是待實作項，⛔ 不是已完成**——本筆要到對帳輸出實際產出後才能關閉。

⚠️ **順帶**：`2867` 也是 I-105（已收斂）的來源標的——當時是它跨月當天在 live 首次
`partial`。兩者是不同的問題，這裡只記關聯，不要當成同一筆。

---

#### 併入：缺漏偵測每天對 `2867` 記 `partial`（2026-11-30，I-123 判讀時發現；使用者裁決併進本筆）

* `candle_gap_detection` 從 2026-11-16 起**每個交易日**都是 `partial`、`verification_unavailable: 1 筆驗不了`（在那之前是 `timeout`），log 是
  `candle gap verification unavailable`、`symbol` `2867`、TWSE 的月資料回「很抱歉，沒有符合條件的資料!」。偵測的母體是 `evaluation_universe` 的 135 檔（含已下市、仍是 `active` 的 `2867`），
  所以每天都會去驗它、每天都驗不到。2026-11-26 `corporate_action_sync` 的 `dividends_failed:1` 也是 `2867`；2026-12-03 06:30 那輪又一次（`2867:internal_error`），log 是 `fetch dividends failed`、`yahoo dividends 2867: HTTP 404`（下市後 Yahoo 查不到，⛔ 不是暫時性失敗）。
* 回看範圍跨月時（例如 2026-12-02），同一檔會按月各驗一次，`error` 變成 `2 筆驗不了`、log 有兩行 `2867`（11 月與 12 月），⛔ 不是新的標的。
* 影響：⛔ 不會造成錯的資料，但缺漏偵測天天顯示 `partial`，真的有缺漏時容易被忽略。依據：I-123 新版窗口的判讀（`architecture/data-pipeline.md`「live 的觀察（2026-11-13～11-27，新主機）」）。
* 處理時一併考慮：已下市（`is_listed=false`）但仍 `active` 的標的，缺漏偵測與公司行動同步要不要略過或另外標示（本筆的可逆契約⛔ 不變：⛔ 不自動停用）。

### I-116：凍結 bundle 的可重現性只靠「image 還在」——`requirements.txt` 是下限釘法，bundle 也沒記訓練時的套件版本

| 欄位 | 內容 |
|---|---|
| 狀態 | 待決策（⚠️ **2026-09-23 已實際發生**：I-074 Stage 1 釘住的 image 已不在本機——⛔ 原本寫的「不影響 I-074 本輪」**已不成立**，見下方「對 I-074 的影響」） |
| 嚴重度 | 中（不影響當下結果，但**侵蝕 I-100 整套凍結 bundle 的目的**） |
| 分類 | Python / SR Zone / 可重現性 |
| 建立日期 | 2026-09-17 |
| 來源 | I-074 Stage 1 正式執行時，probe 與 D 兩趟的 log 各出現 3 次 `InconsistentVersionWarning` |

#### 事實

```text id="i116_warning_001"
InconsistentVersionWarning: Trying to unpickle estimator LabelEncoder from version
1.9.0 when using version 1.9.1. This might lead to breaking code or invalid results.
```

（`LabelEncoder`／`_SigmoidCalibration`／`CalibratedClassifierCV` 各一次。）

| 事實 | 值 |
|---|---|
| 模型檔 | `model.joblib`，**凍結在 bundle 內**（`b1_20260901_1d_74350966_5d7ecb10/`） |
| 訓練時 sklearn | **1.9.0**（⚠️ **只能從 warning 反推**——bundle 自己沒記） |
| 執行時 sklearn | 1.9.1（image `sha256:d66030dca485…`） |
| `requirements.txt` | `scikit-learn>=1.4.0`、`lightgbm>=4.0.0`、`joblib>=1.3.0`——**全是下限，⛔ 無上界** |
| bundle `manifest.json` | 只有 `schema_version`，**⛔ 不記任何套件版本** |

#### 缺口在哪：偵測 ≠ 可重建

現有防線是**偵測**，而且運作正常：

* provenance 有 `pip_freeze_sha256` 與 `python_version`，跨日比對逐欄比 → 版本一漂就判 `MISMATCH`。
* `pin-replay-image.sh` 對「identity 已存在但 image 已不在本機」**fail-closed**，
  ⛔ 不得重建後換一個 ID。

⚠️ **但那兩道都只是止血**。一旦那個 image 從本機消失，`requirements.txt` 的 `>=` 會讓重建
裝到**當時最新**的版本，`pip_freeze_sha256` 必然不同——於是**這份凍結 bundle 再也產不出
可比的證據**。凍結 bundle 的整個目的是「日後還能重建同一條指令的結果」，而現在它實際上
依賴的是「那個 image 一直沒被清掉」這件事。

⚠️ 另有一層：`model.joblib` 是 pickle。sklearn 自己警告 unpickle 跨版本
「may lead to breaking code or **invalid results**」——目前沒有任何測試在驗
「同一份 model.joblib 在不同 sklearn 版本下給出相同預測」。

#### 對 I-074 的影響：~~⛔ 無~~ ⚠️ **2026-09-23 起：已實際發生**

~~D／D+1／comparator／finalizer **共用同一個釘死的 image ID**，所以兩趟的 sklearn 版本必然相同，
跨日比對不受影響；warning 在 probe 與 D 都出現，是**既有且一致**的狀況。
⛔ 本輪不要為了這筆去動 image 或 requirements——那會讓已經跑掉的 probe 失去可比性。~~
（⚠️ 上面是 2026-09-17 的判斷。**Stage 1 本身仍不受影響**——D／D+1 確實共用同一個 image，
證據已封存；受影響的是**還沒跑的 Stage 2**。）

| 事實（2026-09-23 查證） | 值 |
|---|---|
| Stage 1 釘住的 image | `sha256:d66030dca485…`——`docker image inspect` 回 `No such image`；repo 外也找不到 `docker save` 的備份 |
| 後果 | `pin-replay-image.sh` 依設計 fail-closed，I-074 Stage 2 的 `I074_MODE` 路徑跑不起來；本筆「image 消失即不可重現」的風險**成真** |
| ⚠️ 可能成因（⛔ **未查證是哪個操作刪的**） | pin 用的 tag `stock-trading-python-test:latest` 與 `python/scripts/test.sh` 等 5 支腳本**共用**，任何一次重新 build 都會讓釘住的 ID 失去 tag，之後被 prune 清掉 |

⚠️ **I-074 的處置**：使用者裁決「兩側都在新 image 重跑」，並以 after' 見證趟證明新舊 image 對該 bundle 等價
——見 I-074（已於 2026-10-29 收斂；原文見 `git show 20eacb2:docs/issue.md`） 的 Stage 2 計畫書「二、⑤」；現況見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的環境見證契約」。
⚠️ 那一輪會順帶做到本筆「待決策」表的兩項：**專用 tag ＋ `docker save` tarball**（第三列的做法，只針對該次執行），
以及**記錄完整的 distributions 清單**（比第二列更進一步：清單與 hash 交叉驗證）。
⛔ **本筆的通則問題**（`requirements.txt` 的下限釘法、其他 bundle 的保存方式）**仍待決策**，⛔ 不因 I-074 的處置而關閉。

#### 待決策

| 選項 | 代價 |
|---|---|
| `requirements.txt` 改精確釘版（`==`） | ✅ 由 T-083 處理（2026-11-16：版本照 live、基底 image 固定到 digest；live 2026-11-18 已部署；2026-11-19 收斂），現況見 `development-workflow.md`「python 的套件版本與升級」；⚠️ 只解決「重建得出同一組套件」，⛔ 不解決既有 bundle 訓練時的版本（下兩列仍待決策） |
| bundle `manifest.json` 增記訓練時的 `pip_freeze`／sklearn 版本 | 只解決「知道差在哪」，⛔ 不解決「裝得回去」 |
| 為 bundle 保存 image tarball（`docker save`） | 最徹底，但每份 bundle 多數百 MB |
| 維持現狀，明確接受「image 消失即不可重現」 | ⚠️ 那要寫進 `sr-zone-scoring.md` 成為**明示的已知限制**，⛔ 不能默認 |

---

### I-117：Stage 1 的 comparator／finalizer／recovery 整份載入兩份 after artifact，超過 mem-guard

| 欄位 | 內容 |
|---|---|
| 狀態 | 待修復（⚠️ **已知限制**：Stage 1 已於 2026-09-18 靠權宜之計跑完，證據已 durable；本筆影響的是**日後重跑**這三條路徑） |
| 嚴重度 | 中（正式證據不受影響，但 recovery 路徑在常態記憶體下**跑不動**） |
| 分類 | Python / SR Zone / 容量 |
| 建立日期 | 2026-09-23 |
| 來源 | I-074 Stage 2 計畫書原本寫「comparator 的 730 MiB 問題**另立一筆處理**」，但一直沒有立案；2026-09-23 開工前盤點時補上 |

#### 事實

| 事實 | 值 |
|---|---|
| comparator | `build_crossday()`（`crossday.py`）要算 `d_only`／`d1_only` 差集，D 與 D+1 兩份 after artifact 必須**同時整份在場**；實測單份載入約 +365 MiB、兩份約 **730 MiB** |
| finalizer ／ recovery | Stage 1 的 `finalize_evidence()` 與 `recover_durability()`（`evidence.py`）都經 `_load_all()` **整份載入 9 個 archive 成員**——其中就有同樣兩份 after artifact |
| mem-guard 常態給得出的上限 | **531m**（⛔ 必然 OOM） |
| 2026-09-18 怎麼跑過的 | **停掉全部 7 個常駐 container**（釋放約 490 MB）再以 `MEM=900m` 執行，跑完立刻還原——⚠️ **權宜之計**，⛔ 不得變成程序 |

#### 影響

* 若 Stage 1 的 evidence 日後需要 `--recover-durability`，或要重跑 comparator 複核，
  ⛔ 在常態記憶體下**跑不動**，只能再停一次 live 服務；
* ⚠️ **同一道牆會出現在 I-074 Stage 2**：finalizer／recovery／preflight 與環境等價比對都要讀全量 artifact
  ——那邊已在 Stage 2 計畫書與 ③ evidence contract（⚠️ 現行版）的「五之一」改成串流設計，
  ⛔ **但那是新模組，⛔ 不會順帶修好 Stage 1 的這三條路徑**。

#### 處置方向（⚠️ 待規劃）

* 讓 comparator 與 finalizer／recovery 的全量比對改走**串流**（每列 digest ＋ 排序交集），
  ⛔ **不是同步 `zip()`**（插入／刪除／換序會整個錯位）；
* ⚠️ 可以沿用 I-074 Stage 2 的串流讀取模組（③b 產出），⛔ 不另寫一份；
* ⛔ **不得改變 Stage 1 已封存證據的驗證結果**——修完後，對 `python/baselines/i074_stage1/` 跑
  recovery 的驗證結論必須與現在相同（只差記憶體用量）。

---

### I-118：replay 相關腳本會洩漏 git worktree（註冊與 `/tmp` 目錄都會累積）

| 欄位 | 內容 |
|---|---|
| 狀態 | 待修復 |
| 嚴重度 | 低（不影響任何證據或判定；會讓 `.git/worktrees` 與 `/tmp` 持續累積） |
| 分類 | Scripts / 測試衛生 |
| 建立日期 | 2026-09-23 |
| 來源 | I-074 ③b 第一輪 review 修正時，量測 `scripts/test-replay-args.sh` 前後的 worktree 數量 |

#### 事實（2026-09-23 實測）

跑一次 `IMAGE_REQUIRED=1 scripts/test-replay-args.sh`：`git worktree list` 由 **18 → 22**，`/tmp/tmp.*` 多 1 個；
當時 repo 已累積 18 筆 worktree 註冊，其中多筆是 `prunable`（目錄已不在、註冊還在）。

| 成因 | 位置 | 後果 |
|---|---|---|
| cleanup 只 `rm -rf "$WORKTREE"`，⛔ 沒有 `git worktree remove` | `scripts/finalize-evidence.sh`、`scripts/compare-replay-crossday.sh` 的 `trap` | 目錄刪了，**註冊留在 `.git/worktrees`**（變成 prunable） |
| 最後一步是 `exec docker run` | `scripts/run-replay-offline.sh`、`scripts/finalize-evidence.sh`、`scripts/compare-replay-crossday.sh` 等 | `exec` 取代了 shell，**EXIT trap 不會執行**——worktree 目錄與註冊都留下。⚠️ 正式執行時容器還在用這個 worktree，⛔ 不能在 `exec` 之前清；但執行完也沒有人清 |
| 測試以 fake docker 跑到 `exec docker run` | `scripts/test-replay-args.sh`（例如「結束碼 4 原樣傳出」） | 每跑一次常態測試就多一個 |

⚠️ **I-074 ③b 新增的部分已避開**：`finalize-stage2-evidence.sh`（已於 T-077 刪除；最後版本見 `c6c2481`）用 `git worktree remove --force` ＋ 前景執行
（⛔ 不 `exec`）；它的 shell 測試在隔離的暫存 repo 裡跑；見證趟 E7 守門的放行案例改用 dry-run。

#### 處置方向（⚠️ 待規劃）

* cleanup 一律 `git worktree remove --force` ＋ `rm -rf`（比照 `run-replay-offline.sh` 既有的 `cleanup()`）；
* `exec docker run` 改為前景執行並保留 trap，原樣傳出結束碼（比照 `c6c2481` 的 `finalize-stage2-evidence.sh`）；
  ⚠️ 要確認不影響即時串流與結束碼的既有契約（Stage 1 的 exit 4／5 傳遞測試）；
* 測試結束時斷言 worktree 數量**沒有增加**，⛔ 不靠人工 `git worktree prune`。

#### 補充：注回「清理失敗」類缺陷會放大洩漏（2026-10-08，I-074 ⑧ 的反向驗證）

| 事實 | 內容 |
|---|---|
| 放大 | 反向驗證把產品或測試的清理故意做壞時，那一輪建立的**每一個** worktree 與暫存目錄都會留下：⑧ 的 F1（③d 隔離 repo 的合成用 worktree 與凍結的 patch）一輪就在 `/tmp` 留下 84 個目錄（逐一確認是那一輪建立的之後才刪除） |
| 既有增量 | 真正 repo 的 worktree 登記：⑦a 計畫時 177 筆，⑧ 全量執行前後 377 → 381（完整入口每跑一次 ＋4，來自 `test-replay-args.sh` 走到 `exec docker run` 的案例）；⑧ 期間另有兩次 ＋4 來自本輪以外的執行——**前後差集分不出是誰建立的** |
| 餘裕 | `/tmp` 的累積會吃掉 host 有限的可用空間，而 `scripts/test-i074-stage2.sh` 的合成流程需要 ≥ 1,241,513,984 bytes（原記於 `todo.md` T-072，已收斂；這支測試已於 T-077 刪除，這個需求隨之消失） |

⚠️ **之後的反向驗證**（尤其注回清理失敗時）一律：

* 在**綁定 staged tree 的隔離 clone** 裡做（⛔ 不在正式工作樹注回）——注回造成的 worktree 登記只會落在 clone 自己的 `.git`，收尾時連 clone 一起刪；
* 每一輪用本輪專屬、新建的 `TMPDIR`，只清那個目錄底下的東西；
* 前後做**完整 inventory**：真正 repo 與 clone 的 worktree 清單、`/tmp` 的新項目（名稱與建立時間）、`docker ps -a`、image 清單、`/run/lock`、`/dev/shm`、帶 cleanup token 的程序；
  只刪**確認是本輪建立**的項目——⛔ 不依「前後差集」直接刪（同時段別人建立的也在差集裡）、⛔ 不 prune 既有的登記；
* S2 的合成流程開跑前先確認可用空間（≥ 1.3 GB）。（2026-10-30：S2 的合成流程在 `scripts/test-i074-stage2.sh`，已於 T-077 刪除。）

---

#### 補充：每跑一次常態測試就多 4 筆（2026-10-30，T-077 期間的實測）

真正 repo 每跑一次 `python/scripts/test.sh`，`git worktree list` 就多 **4** 筆（都在 `/tmp/tmp.*`，型態與 `scripts/test-replay-args.sh` 讓 runner
走到 `exec docker run` 的案例相同）：2026-10-30 的五次全量（含一次 review）共 405 → 425。T-077 刪除 Stage 2 的測試前後速度相同——
來源是保留的 runner 測試，⛔ 不是被刪的那些。這一輪⛔ 沒有清理（清理依 `development-workflow.md` 的規則：只 `git worktree remove` 存在的、⛔ 不 prune）。

### I-120：`python -m` 執行的模組已被 package 的 `__init__` import，runpy 警告模組會執行兩次

| 欄位 | 內容 |
|---|---|
| 狀態 | 待修復（⚠️ 處置方向待規劃；目前是已知限制，⛔ 不影響 I-074 ⑩ 的結果） |
| 嚴重度 | 低（目前只有警告；模組層級的程式會執行兩次，要等模組層級出現有副作用的程式才會變成實際錯誤） |
| 分類 | Python / I-074 Stage 2 的容器入口 |
| 建立日期 | 2026-10-29 |
| 來源 | I-074 ⑩ 正式執行結果的分析（`formal-10-20261028T090959Z`；歷史：`git show 20eacb2:docs/plans/i074-stage2-step10.md` 的「十四」） |
| 證據的保存 | ⚠️ 下方引用的 repo 外 log（⑤ sizing、⑨-1、⑨-2、⑩ 的 `<work>`、⑪ 的 `judge.err`）已於 2026-10-29 I-074 收斂時依使用者確認刪除；出現範圍是刪除前的統計 |

#### 事實（2026-10-29，log ＋ 讀碼）

| 事實 | 值 |
|---|---|
| 現象 | 容器以 `python -m <package>.<module>` 執行時，stderr 出現 `<frozen runpy>:128: RuntimeWarning: '<module>' found in sys.modules after import of package '<package>', but prior to execution of '<module>'; this may result in unpredictable behaviour` |
| ⑩ 出現的位置 | `<work>/logs/` 的 `check_failed_record.err`、`finalize.err`、`promote.err`（`backtest.modular.sr_scoring.replay_bundle.stage2_archive`）與 `replay.err`（`backtest.modular.sr_scoring.evaluation`） |
| 成因 | Python 的 `runpy`：`python -m a.b.c` 先 import package `a.b`；它的 `__init__` 已經 import 了 `c`，runpy 再把 `c` 當成 `__main__` 執行一次——模組層級的程式跑兩次，`sys.modules` 裡的 `a.b.c` 與 `__main__` 是兩個不同的模組物件。import 的位置：`python/backtest/modular/sr_scoring/__init__.py:2` 的 `evaluation`（`e1cbbbd` 的同一檔第 2 行相同）；`python/backtest/modular/sr_scoring/replay_bundle/__init__.py:207` 的 `stage2_archive`；`python/backtest/modular/sr_scoring/replay_bundle/__init__.py:191` 的 `envcheck` |
| 出現範圍 | 2026-09-29 的 ⑤ sizing（`~/i074_stage2_sizing/formal-20260929T020903Z`、`validation-20260929T014507Z`，各 14 個檔）起，之後的 sizing 與 acceptance 都有：⑨-1 正式驗收 `formal-91-20261024T040236Z`（20 個檔；`stage2_archive` 16 次、`envcheck` 4 次）、⑨-2 `formal-92-20261027T090656Z`（14 個檔；10 次、4 次）、⑩、⑪ 的判讀器（2026-10-29 的 `judge.err` 1 次，`stage2_archive`：驗證容器以 `python -m` 執行）。⑨-1 的量測趟 `o0130` ⛔ 沒有 `evaluation` 那一種：acceptance 的 shim 把 replay 容器的指令換成 launcher，⛔ 不是以 `python -m backtest.modular.sr_scoring.evaluation` 執行 |
| 文件 | `docs/` ⛔ 沒有任何記載（2026-10-29 以 `found in sys.modules`、`frozen runpy` 搜尋都是 0 筆） |

#### 影響

* I-074 ⑩ 的結果⛔ 不受影響：輸出經 finalize 的形狀與 SHA 鏈驗證、晉升時再驗；replay 實際載入的 `decision_engine`／`lifecycle_engine` 模組 SHA（`project_modules_sha256`）與「`e1cbbbd` ＋ counterfactual patch」重算的值相同（⑩ 結果「十四」）。
* Stage 1 的 D／D+1 以同一個 runner 執行 `evaluation`，當時有沒有同樣的警告——log 已不在，**未查證**。
* 潛在風險：模組層級若有副作用（註冊、全域狀態、寫檔）就會發生兩次；`__main__` 與 package 內定義的同名類別彼此⛔ 不相等（`isinstance` 會失敗）。目前⛔ 沒有觀察到實際的錯誤。

#### 處置方向（⚠️ 待規劃）

* (a) 維持現狀，只記成已知限制；(b) 讓 `python -m` 的目標⛔ 不被 package 的 `__init__` import（例如另設薄的入口模組），或改容器的入口指令。
  ⚠️ (b) 的 `evaluation` 那一種原本在 replay 側（`e1cbbbd` 的 worktree），只能經 tooling patch 進入、會牽動封存值。2026-10-30 T-077 刪除了產生器與漂移測試，`evaluation.py` 與 `replay_bundle/` ⛔ 不再凍結——要修就照一般流程另立計畫；`stage2_archive` 那一種：HEAD 的入口（`finalize-stage2-evidence.sh`）已於 T-077 刪除，但 B／C 判讀器仍會在 `base_commit`（`832f678`）的暫存複本裡執行**封存版本**的 finalizer——2026-10-30 的判讀器真跑，`judge.err` 照樣有 `stage2_archive` 的 runpy 警告。這條路徑跑的是 `832f678` 的程式，修改 HEAD 的 `__init__` 或入口⛔ 不會消除它（判讀器⛔ 不再修改，見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的晉升與 B／C 判讀器」）。HEAD 這一側會以 `python -m` 執行 `evaluation` 的是保留的 `run-evaluation.sh`，以及經 `lib/replay-args.sh` 組出命令的 `run-replay-offline.sh`。

### I-130：Replay 成交歸因與風險報酬量測口徑補強（承接 I-129 跑測分析 review 的 R2～R4）

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃（實作會改比較工具的計算與報告格式，屬於驗證流程修改，動手前要另立 `docs/plans/` 計畫書；計畫書要先定下方的新版放行判準、量測用成本情境與兩種模式的回歸要求） |
| 嚴重度 | 中（現有的績效數字可能被誤讀成成交後的真實績效；⛔ 不影響 live，也⛔ 不推翻 I-129 退回版的 `FALLBACK_ACCEPTED`） |
| 分類 | Python / SR Zone / 離線量測 |
| 發現日期 | 2026-11-05 |
| 來源 | I-129 跑測分析 review（2026-11-05；I-129 已於 2026-11-13 收斂，review 原文見 `git show c749964:docs/plans/i129-replay-measurement-review.md`）的 R2、R3、R4；2026-11-10 依使用者裁決立案。同一份 review 的 R1（時間外驗證）由 `todo.md` T-002 承接 |

**範圍**：I-129 的比較工具（`backtest/modular/sr_scoring/i129_measurement.py`；規格見 `sr-zone-scoring.md`「I-129 離線影響量測的判準」）
試單模式的績效指標。R2～R4 都在同一個工具的成交模擬與報告裡，合併處理，免得三案重複改計算與報告格式。
⚠️ 成交模擬（`simulate_trade()`）、指標（`outcome_metrics()`）與報告（`_report()`）**兩種模式共用**：退回驗收模式照樣會模擬並輸出參考指標，所以改計算或報告格式也可能影響退回驗收，**退回驗收模式同樣在回歸範圍內**（下方「驗收：兩種模式的回歸」）。

* **現況不受影響**：setup 不合格一律等待確認，退回版的結構驗收已通過；本筆只影響**重新開放試單**時的證據。
* **與重新開放試單的關係**：本筆與 T-002 的 R1 都完成、而且**新版放行判準已事前裁決**之後，才能依新版判準判定（`sr-zone-scoring.md`「進場許可的 RR 判斷看 execution gate」的重新開放門檻）；舊判準的 `PASS` 只當回歸比較。**移交⛔ 不代表問題已解決，也⛔ 不代表可以恢復試單。**
* **與 T-080 的分工與先後**：本筆先確認一版**量測用成本情境**（下方），用它計算；`todo.md` T-080 再拿本筆的結果評估策略，裁決實際使用時的成本假設、可接受進場價格、失效提示與試單參數。本筆⛔ 不必等 T-080 全部完成；T-080 若要換成本假設，就是新的成本情境版本、另出報告，⛔ 不覆寫既有報告。

#### 證據來源（2026-11-05 review 時核對）

| 項目 | 內容 |
|---|---|
| 凍結 bundle | `b1_20260901_1d_74350966_5d7ecb10`（11 檔、13,417 列） |
| A／B／退回版 | `51cafe9`（改前）、`c82adfc`（試單版）、`4da7c3a`（退回版）；同一個 image `sha256:854daa998f066c7ad9bc2499ba8fac4cdb205999dbc3d2a7b59077b55a558b0f`、空 patch |
| 正式報告 | `~/.cache/stock_trading/i129/` 的 `report.json`、`report_v6.json`、`report_fallback.json`（repo 外） |
| artifact SHA-256 | A `f55855161370ab5d56fbcb3445ce39c6f7a447204356d7b731e593f4b8a5419c`；B `3d933eed9dcc08f1dc92cc275f68bfb19f1f16640edec91a7bd5d72b19018848`；退回版 `2453fe99659bde13b61ee2cad0b6667813a6f1cf4b8fcff0ca978d0ccce5f07b` |

⚠️ 原始 artifact 與報告都在 repo 外；遺失時只能用同一個 bundle、image 與 commit 重跑 Stage 1（每趟約 3 小時），重跑之後先比對上面的指紋。

#### R2：訊號價與成交價的 RR 落差沒有分解（P1）

**現象**：放行驗證用的是訊號當下的 entry／stop／target，成交模擬卻可能用下一根的開盤價。重算試單版新放行組（G_new）的 38 列：

| 成交時的條件 | 列數 |
|---|---|
| 成交價已經 ≤ 停損（正風險不成立，工具依規則記 −1R） | 4 |
| 正風險成立，但用成交價重算的 RR `(target_price − fill_price) / (fill_price − stop_price)` 低於該列的 `rr_gate.minimum_rr`（含成交價已高於目標） | 14 |
| 其餘 | 20 |

合計 **18／38** 列成交時的條件已經不是訊號時的合格條件。成交類型：MARKET_OPEN 33 列（平均 R 約 −0.093）、LIMIT_INTRADAY 4 列（約 −0.601）、
LIMIT_OPEN 1 列（−1）；分組太小，只用來定位問題、⛔ 不當策略優劣的結論。
只看整組停損率或平均 R，會把價格變動、日 K 成交假設與訊號品質混在一起；但這個分類也⛔ 不足以斷言停損都是價格落差造成的。

**完成條件**：報告輸出訊號價／模擬成交價、訊號價 RR／成交價 RR、價格偏移、進場時是否已失效的分類，並依分類分組報告結果；
**保留不利樣本**（⛔ 不刪成交即失效的列）。原本的模擬保留當比較基準；要評估「跳空就放棄進場」這類新政策，規則要先定好再另做敏感度分析，
⛔ 不得看過結果之後才刪掉不利的交易。

#### R3：最大不利偏移含模擬出場之後的價格（P2）

**現象**：`simulate_trade()` 先用成交那根到窗口結束的全部 low 算 `max_adverse_pct`，之後才判定停損／目標，所以模擬出場之後的 K 棒也算進偏移。
反例：成交 100、停損 98、目標 104；第一根開 100／高 105／低 99 已模擬停利，第二根低 80 → 仍記 20% 的最大不利偏移。
正式資料裡，拿掉出場之後的完整 K 棒，偏移會變小的列：G_new 22／38、對照組 P 24／39（已成交）。

| 口徑 | G_new p90 | P p90 |
|---|---|---|
| 現行（成交到窗口結束） | 11.32% | 13.38% |
| 診斷重算（成交到出場當根的 low） | 4.12% | 4.66% |

第二列仍含出場當根的 low，日 K 分不出那個 low 在出場前或後，⛔ 不能當成精確的持有期間偏移。這個指標本來就只報告、⛔ 不當判準，所以不影響既有結論。

**完成條件**：明確區分「窗口價格偏移」與「持有期間偏移」（現值保留並改名，或另外定義持有期間的偏移）；寫明出場當根的先後歧義與採用的上下界或保守假設；
補上「已停利、後來才大跌」的反例測試。

#### R4：平均實現 R 混合不同性質的結果，而且沒有扣成本（P2）

**現象**：`realized_r` 把三種值放在一起：停損／目標的模擬出場 R、窗口結束時的未實現 R、成交價 ≤ 停損時記的 −1R；`outcome_metrics()` 再一起取平均。
完全沒有手續費、交易稅、價差與滑價。G_new：STOP 24（含成交即失效的 4 列）、TARGET 13、WINDOW_END 1；P（已成交 39）：STOP 27、TARGET 4、WINDOW_END 8。
G_new 的平均 R −0.170306 是這個混合口徑的模擬值，⛔ 不是已實現、已扣成本的交易績效；那 4 列的 −1R 是為了⛔ 不排除不利列而定的記分政策，⛔ 不是由正風險算出來的 R。
敏感度：拿掉那 4 列，其餘 34 列的平均 R 仍是 −0.072695——負值⛔ 不完全是記分政策造成的，這也⛔ 不構成刪掉那 4 列的理由。

**完成條件**：分開報告模擬出場、窗口末評價與成交即失效（人工 −1R）三種結果；寫明成本前／成本後與 R 的分母；成本情境與處理政策在量測前定好（下方「新版放行判準與量測用成本情境」）。
**舊報告與判準保留**，⛔ 不回頭覆寫正式報告；新口徑用新的報告版本另行比較。

#### 新版放行判準與量測用成本情境（計畫書要在量測之前裁決）

* **舊判準保留當回歸比較**（`sr-zone-scoring.md`「I-129 離線影響量測的判準」）：用來確認新口徑沒有改壞既有結論，⛔ 不再單獨當放行依據。
* **新版放行判準**，量測之前裁決、寫進計畫書：
  * 判定用哪幾種結果（模擬出場／窗口末評價／成交即失效）、各自的分母、用哪一版成本情境。
  * 綁定 T-002 時間外驗證的資料版本與成本情境版本；⛔ 不再用 I-129 的凍結 bundle 判放行，那份資料只當開發／回歸比較。
  * **⛔ 不能讓「成本前通過、成本後為負」的情況放行**：成本後的結果怎麼判，要寫進判準本身。
  * 新版判準裁決之前，setup 不合格一律維持等待確認。
* **量測用成本情境**（先確認一版，⛔ 不必等 T-080 全部完成）：商品類別、股數基準（成本隨股數非線性時怎麼取整）、手續費與交易稅、最低收費、滑價。
  * 帶版本號寫進報告；缺任何一項時試單模式怎麼處理（中止或判證據不足），也要在計畫書裡定，⛔ 不得默默當成零成本。
  * 費率依商品、券商與適用日期確認，本條目不指定數值。

#### 驗收：兩種模式的回歸

既有正式資料（上方「證據來源」）重跑，新版工具必須得到：

| 比較 | 模式 | 期望 |
|---|---|---|
| A（`51cafe9`）vs 退回版（`4da7c3a`） | 退回驗收 | 仍是 `FALLBACK_ACCEPTED`；所有不變式 0；分組相同（U 3,309、P 40、G_wait 5,491、G_block 4,577、G_new 0） |
| A vs 試單版（`c82adfc`） | 退回驗收 | 仍被拒絕：`INVARIANT_VIOLATION`（`fallback_release=89`、`fallback_market_action=14`） |
| A vs 試單版 | 試單（舊判準） | 仍是 `EVIDENCE_INSUFFICIENT`（P_q 26 < 30），舊口徑的數字與 `report_v6.json` 相同 |

* 成本參數缺漏、或新增的參考指標，⛔ 不得改變退回驗收模式的判定：退回驗收模式⛔ 不讀績效，判定只看結構檢查。
* 單元測試要涵蓋上面三種情況的合成資料版本，包括「成本參數缺漏時，退回驗收的判定不變」。正式資料只在本機重跑，因為 artifact 在 repo 外。

#### 連帶的解讀限制與報告建議（review「四」，一併在計畫書裡決定要不要做）

* 13,417 是比較母體的列數，⛔ 不是成交筆數；G_new 38 列、P 40 列（成交 39）。
* G_new 2 列、P 3 列的 5 根前瞻窗口和同股前一個訊號重疊；這只是盤點，⛔ 不能據此宣稱其餘列彼此獨立或換算有效樣本數。
* 最低 30 列、至少 5 檔、單檔占比上限是事先定的篩檢條件，⛔ 不能取代不確定性估計與跨期間穩定性。
* P 與 G_new 的放行條件、日期、股票與可量化目標的涵蓋都不同；G_new 看起來較好，⛔ 不能解讀成因果上的改善。
* 正的 `forward_return`（G_new 平均 +0.4875%）與負的平均 R 可以同時成立：兩者的進出場與評價口徑不同。
* `report_v6.json` 的 verdict 是 `EVIDENCE_INSUFFICIENT`，理由只列 P_q 26 < 30，因為工具先判樣本、再判安全；平均 R ≥ 0 其實也⛔ 不成立。
  建議保留判定順序，另外輸出每一項安全條件的診斷結果，避免只讀 verdict 的人漏看負值。

### I-138：`breakout_v1`（backtrader 引擎）送多檔時只有第一檔會交易

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃（I-137 已在 2026-11-20 上 live，把 backtrader 策略限成單檔，擋掉會誤導的請求；本筆是讓它真正支援多檔） |
| 嚴重度 | 中：選了多檔、只有第一檔產生交易，任務卻照樣 `done`，總表看起來像是多檔的結果。I-137 之後多檔請求會被擋下（前端單選、Go 回 400、python 也擋），⛔ 不會再產生這種結果；之前留下的 1 筆見 `database-schema.md` 的 `backtest_results` 新舊界線。modular 策略⛔ 不受影響（每一檔各自跑） |
| 分類 | Python／回測 |
| 建立日期 | 2026-11-19 |
| 來源 | I-137 規劃時讀碼發現（使用者 2026-11-19 裁決另立） |

#### 現象

* `run_backtest` 把每一檔都 `adddata` 進同一個 Cerebro，但 `BreakoutV1` 只用 `self.data`、`self.position`（第一檔）判斷與下單，其他檔有載入、⛔ 不會交易。

#### 修法方向（review 建議，寫計畫書時決定）

* 每一檔各起一個 Cerebro，各自暖身、交易與算統計，再依明訂的規則彙總（多檔的報酬與風險彙總口徑要另外定，可參考 modular 的 `_aggregate_result`）。
* 驗收至少要證明兩檔都能各自產生明細，而且單檔的結果維持不變。
* 完成後拿掉 I-137 加的單檔限制（前端、Go、python 三處）。

### I-140：盤中的 `SUPPORT_BOUNCE` 太頻繁，每天約 105～120 筆、佔訊號八成

| 欄位 | 內容 |
|---|---|
| 狀態 | **已實作；2026-11-30 裁決 (b)：用 A 上版（production 維持 A，帶 migration 081 與 `created_at` 由程式寫入，排在 T-087 合併之前）；7.4 的 dev 驗收（維持 A）2026-11-30 通過，切版條件 1～4 成立，2026-11-30 合併進 init；2026-12-02 上 live（`f64ace8`→`65eeee7`，部署前後的確認通過；同日 16:28 隨 T-087 再部署 `1e90000`，訊號路徑不變）；12-03 盤前、盤後的確認（E、F）通過，同日 14:24 隨 T-089 部署 `03b364e`（訊號路徑不變）**。切到 B 要等 `todo.md` T-091（存證、指紋與評估共用同一份 K 棒快照，保存每輪實際讀到的最後一根 1 分 K；2026-12-04 已實作、2026-12-07 實作複審通過、待上版）上 live、跑完下一個完整觀察窗口（重播用 T-091 的存證重建輸入、裁決數字只取 B 可裁決口徑），再由使用者裁決——7.3 的覆蓋率預檢不通過（上限 57.3%）、補充重播 B 送出 −32%、15 分鐘內重複 224→0。計畫書 [`docs/plans/i140-intraday-bounce-dedup.md`](./plans/i140-intraday-bounce-dedup.md) v1.3（第九節是上版條件、第十節是實作備註與 7.3、7.4 的紀錄）。之前：B 規則與 `signals.timeframe` 在 `i140` 分支實作、兩輪實作複審通過；7.1 的 live 匯出與離線初估（B 約擋掉已送出的 31%）；2026-11-24 review 裁決首版方向：只做盤中 1 分 K 的 `SUPPORT_BOUNCE` 去重，見「方向裁決」 |
| 嚴重度 | 中：⛔ 不是資料錯誤，但訊號是給人決策用的，同一類觀察訊號洗版會稀釋 BREAKOUT／BREAKDOWN，也讓「訊號量」失去判讀價值 |
| 分類 | Go／訊號引擎 |
| 建立日期 | 2026-11-24 |
| 來源 | T-088 的 live 同步驗證（使用者在 live 跑唯讀查詢，`signals` 依 `created_at` 分日、分類計數） |

#### 現象（live，自選清單 11 檔）

| 日期 | BREAKDOWN | BREAKOUT | SUPPORT_BOUNCE | VOLUME_SPIKE | 合計 |
|---|---|---|---|---|---|
| 11-16 | 12 | 0 | 77 | 33 | 122 |
| 11-17 | 2 | 4 | 115 | 25 | 146 |
| 11-18 | 5 | 5 | 120 | 25 | 155 |
| 11-19 | 14 | 1 | 117 | 29 | 161 |
| 11-20 | 3 | 2 | 105 | 23 | 133 |
| 11-23 | 9 | 2 | 114 | 20 | 145 |

* 平均每檔每天約 10 筆 `SUPPORT_BOUNCE`。T-088 換版（11-21）前後的分佈一樣，⛔ 不是 T-088 造成的。
* 11-23 的盤中逐檔紀錄（`intraday_symbol_runs`）有 145 次 `signal_sent`、21 次 `signal_suppressed`（被 15 分鐘去重擋下），跟 `signals` 當天 145 筆一致。
  ⚠️ 這兩個數字是**所有訊號類型合計**，`intraday_symbol_runs` ⛔ 不記訊號類型，⛔ 不能拿來估 `SUPPORT_BOUNCE` 的抑制率。

#### 讀碼（2026-11-24）

* 觸發條件（`signal` 套件的 `CheckSupportBounce`）：最新一根 K 棒的最低點落在支撐價位 ±1% 內、收盤高於支撐、收在當根振幅的上半部。
  ⛔ 不要求量能、⛔ 不要求趨勢；只在 `CheckBreakout` 沒有觸發任何訊號時才檢查。
* 盤中評估用的是 **1 分 K**，支撐壓力由最近 100 根 1 分 K 算出。±1% 對 1 分 K 來說是很寬的帶子：價格在支撐附近盤整時，大部分 K 棒的最低點都在帶內，
  再加上收在上半部，幾乎每輪都可能觸發（推論，待下方取證確認）。
* 去重是同一 `symbol + signal_type + direction + support` 15 分鐘內不重發（`signal-spec.md`「訊號去重」），有兩條路徑，共用同一個身分鍵（`signalIdentityKey`，價位由 `canonicalPrice` 量化到 **1e-6**）：
  * **DB 路徑**（`shouldSuppressDuplicate`）：拿 `signals` 裡同一檔最近幾筆跟候選比，時間差用 K 棒時間 `ts` 算。`signals.support` 存的是 `DECIMAL(10,2)`，
    讀回來已經只剩兩位小數，候選卻是六位——**即使支撐完全沒漂移**，例如 86.754321 寫入後變成 86.75，下一輪拿原價跟 DB 紀錄比也判成不同。
  * **Redis 與本機保留鎖**（`tryReserveEmission`）：用候選自己的鍵、15 分鐘 TTL，原價一模一樣才擋得住；支撐微幅漂移就擋不住。
* 支撐是群集的平均值（例如 `3856.67`），每一輪用最近 100 根 1 分 K 重算。
* ⚠️ 文件落後：`signal-spec.md` 有 BREAKOUT、BREAKDOWN、VOLUME_SPIKE 的觸發條件，**沒有 `SUPPORT_BOUNCE` 的條件**，只在去重那一節提到它。

#### 取證（2026-11-24，live 唯讀；`signals` 的 `created_at` 在 11-17～11-24 盤中查詢時為止，6 個交易日）

* **來源**：`SUPPORT_BOUNCE` 共 584 筆，盤中（09:00～13:40 寫入）583 筆、收盤（15:00）1 筆、盤前 0 筆。盤中評估用 1 分 K，盤前與收盤用日 K（讀碼確認）——**問題只在盤中的 1 分 K**。
  同期其他類型：BREAKDOWN 35（盤前 1）、BREAKOUT 14、VOLUME_SPIKE 128（收盤 1）。
* **每檔**：最多的是 00981A 87 筆、2330 80、0050 80、2454 69、00830 65、2478 58、00947 53，最少 6243 13 筆；**不同支撐價位的數量幾乎等於筆數**
  （00981A 87 筆用了 74 個支撐、2330 80 筆 71 個，11 檔合計 584 筆 521 個），⛔ 不是集中在少數幾個支撐。
* **同一個支撐**：同一 `symbol + support`（存到小數兩位）最多 4 筆（2330 的 2140.00，一天內），大多 1～2 筆；
  相近的價位一再出現，例如 0050 的 86.75／86.79／86.84、93.74／93.76，00981A 的 19.86／19.87——同一個支撐區，每一輪算出來差幾分錢。
* **間隔**：同一天、同一 `symbol + support` 相鄰兩筆只有 37 對：未滿 15 分鐘 9 對、15～20 分鐘 7、20～30 分鐘 6、30～60 分鐘 7、60 分鐘以上 8。
  ⛔ 不是「窗口一過就再發」；**未滿 15 分鐘還有 9 對**：存成同一個兩位小數的支撐，DB 路徑因為精度落差比不到，Redis 路徑則是原價位小數第三位以下不同。
* **時段**：9 點 135、10 點 137、11 點 157、12 點 115、13 點 39（13 點只有 13:00～13:30 七輪）、15 點 1，整個盤中平均分佈，⛔ 不是集中在開盤。
* **貼近程度**：收盤比支撐高 0.575%（平均），10／50／90 百分位是 0.13%／0.53%／1.04%。

**結論**（2026-11-24 review 修正）：**已確認價位精度會造成判重落差**（候選六位小數、DB 兩位，DB 路徑即使支撐沒漂移也比不到）；
**支撐漂移的影響待重播量化**——現有取證只有存到兩位小數的價位，分不出「精度落差」與「支撐真的漂移」各佔多少。
±1% 容許帶、⛔ 不要確認 K 棒決定「多常碰到支撐」，首版⛔ 不動。

#### 方向裁決（2026-11-24 review）

* **首版範圍**：只做**盤中 1 分 K 的 `SUPPORT_BOUNCE` 去重**。BREAKOUT、BREAKDOWN、日 K 的去重與 ±1% 觸發條件維持現行規格。
* **先用現有的 15 分鐘做對照**，比較兩組：
  * A：保留現行價位鍵（現況）。
  * B：同一檔上一筆**成功送出**的盤中 `SUPPORT_BOUNCE` 起算 15 分鐘內⛔ 不再發（⛔ 不比對支撐價位）。
    取捨要在計畫寫明：B 會把 15 分鐘內碰到的**不同支撐**合併成一次提醒。
  * 若要保留不同支撐的提醒，就要先定義固定支撐區的錨點與分桶邊界，讓 DB、Redis 與本機保留鎖共用同一個規則（⛔ 不能各自為政）。
* **計畫要寫明**：
  * 時間框架怎麼隔離：`signals` 沒有 `timeframe` 欄位，盤中與日 K 共用判重歷史；兩條路徑怎麼分開、舊資料怎麼處理。
  * 驗收門檻：在**同一批資料**上比較兩組的每日送出量、短時間重複量、有多少不同支撐被合併；並驗證 Redis 停用或重啟後的去重結果。
* **資料**：定量選方案時沿用 11-17～11-23 五個完整交易日；只有彙總的話，補盤中 `SUPPORT_BOUNCE` 的 `symbol`、`support`、`ts`、`created_at` 四欄即可，
  可以估新版會擋掉多少已送出的提醒。要算實際抑制率（含現在被擋下、⛔ 不會寫進 `signals` 的），再用同一批評估輸入做重播。現有資料已足夠決定首版範圍，暫時⛔ 不用再取 live 資料。

#### 可能的方向（取證時列的候選；首版範圍見上方裁決）

0. **去重改用價位帶**（取證後新增，建議先看這一項）：`SUPPORT_BOUNCE`／`BREAKDOWN`／`BREAKOUT` 的身分不比對精確價位，改成「同一檔、同一類型、同一方向，
   價位在 x% 內（或 ATR 的倍數）視為同一個支撐／壓力」。只動去重、⛔ 不動觸發條件，回測的訊號基準影響最小；
   ⚠️ 去重的身分鍵 DB 與 Redis 共用一個定義（`canonicalPrice` 的註解），改成價位帶時兩邊要一起改，⛔ 不能讓兩套定義各自為政。
1. 容許帶依時間框架調整（1 分 K 用較窄的帶，或改用 ATR 的倍數）。
2. 同一個支撐當天只發一次，或改成「離開支撐帶之後再回測」才算新事件（比照 BREAKOUT 的事件概念）。
3. 加上確認條件（例如下一根 K 棒仍站在支撐之上），比照 BREAKOUT／BREAKDOWN 的確認 K 棒。
4. 盤中⛔ 不發 `SUPPORT_BOUNCE`，只在日 K（盤前、收盤）評估。
5. 不改條件、只在通知端降級（例如只寫 DB、⛔ 不推播）。

⚠️ 改觸發條件屬於交易訊號邏輯修改，要先寫計畫書；回測與 replay 的訊號基準也會跟著變。

#### 與其他項目的關係

* **T-088**：這次是在它的 live 同步驗證時發現的，數字見 T-088 計畫書第十節「live 同步驗證」。
* **T-089**（可用首版，已收斂）：觀察清單接交易計畫時，訊號的雜訊程度會直接影響可用性。交易計畫畫面的現況見 `architecture.md`「交易計畫的資料狀態（T-089）」。

### I-142：上游日 K 晚發布的標的，`daily_close` 用前一天的 K 棒重送 `pre_market` 已經送過的訊號

| 欄位 | 內容 |
|---|---|
| 狀態 | 已實作、review 通過、2026-12-04 15:16 上 live（`199cd5e`）；上版後驗收 2026-12-09 全部通過（計畫書 9.5）；收斂延後：使用者 2026-12-09 裁決等 T-098 驗收完、上線前一起收斂（避免 `init` 與 `t098` 的文件異動過大、不方便合併）：計畫書 [`docs/plans/i142-daily-close-stale-candle-and-dedup.md`](./plans/i142-daily-close-stale-candle-and-dedup.md) 第九節（2026-12-04 實作、dev 驗證通過；⛔ 未上 live）；使用者 2026-12-04 裁決範圍 A＋B＋C 一次做完 |
| 嚴重度 | 低～中：⛔ 不是資料錯誤，但 15:0x 送出的那筆看起來是新訊號，其實是早上已經送過的同一根日 K，會誤導判讀 |
| 分類 | Go／訊號引擎、排程 |
| 建立日期 | 2026-12-03 |
| 來源 | I-140 的 F（12-03）對照換版前兩週 09:00～14:00 以外寫入的訊號（live 唯讀查詢，紀錄在 `docs/plans/i140-intraday-bounce-dedup.md` 第九節） |

#### 現象（live，2026-11-20～12-03）

`daily_close`（15:00）寫的日 K 訊號，大多是當天的 K 棒（`0050`、`00981A`、`00830`、`2330`，`created_at − ts` 約 15 小時）；
只有 `5490` 每次都是**前一個交易日**的 K 棒，而且同一根 K 棒當天 08:52 的 `pre_market` 已經送過同類型的訊號：

| 日期 | `pre_market`（08:52） | `daily_close`（15:01:48～51） | `created_at − ts` |
|---|---|---|---|
| 11-24 | `5490` BREAKDOWN | `5490` BREAKDOWN | 1 天 |
| 11-25 | `5490` SUPPORT_BOUNCE | `5490` SUPPORT_BOUNCE | 1 天 |
| 11-27 | `5490` SUPPORT_BOUNCE | `5490` SUPPORT_BOUNCE | 1 天 |
| 11-30（週一） | `5490` SUPPORT_BOUNCE | `5490` SUPPORT_BOUNCE | 3 天（上週五的 K 棒） |
| 12-03 | `5490` VOLUME_SPIKE | `5490` VOLUME_SPIKE | 1 天 |

* 換版前（11-24 起）就是這樣，⛔ 不是 I-140、T-089 造成的。
* `5490` 的上游日 K 發布得晚：`architecture.md`「live 實測：日常節省遠小於預期」記過 `3630`、`5490` 要到 16:1x 才拿得到。15:00 掃描時最新一根還是前一天的。
  `3630` 在這兩週⛔ 沒有出現同樣的列（可能只是那幾天沒有觸發訊號），範圍要一起查。
* **範圍比 `5490` 大**（2026-12-04 T-093 驗收時查，live 唯讀；自選清單 11 檔每一根日 K 的 `created_at`）：15:00 `daily_close` 寫不進當日日 K、要等日 K 維護那一輪才寫進來的，
  12-01 有 7 檔（`00947`、`00981A`、`2330`、`2399`、`2454`、`3630`、`5490`，16:0x～16:2x）、12-02 有 5 檔（`00830`、`00947`、`2330`、`3630`、`5490`，16:0x～16:1x）、
  12-03 有 4 檔（`2330`、`3630`、`5490`、`6243`，19:37～19:51）；哪幾檔每天不同，`2330`、`3630`、`5490` 三天都在。這三天的 `daily_close` 都記 `success`（12-03 是 11／0），
  log ⛔ 沒有 `daily fetch failed`——拿不到當天的 K 棒⛔ 不算失敗，從紀錄看不出來。這些標的在 15:00 都是用前一天的 K 棒評估，只是多數沒有撞上早上已送過的同一筆訊號。

#### 原因（12-03 唯讀查詢對照程式；兩個原因各對應不同的列）

查詢：每一筆 15:0x 的 `5490` 訊號，比它早寫入、`ts` 比它新的同檔訊號有幾筆（`newer`），以及同一根 K 棒、同類型、比它早寫入的那筆的支撐價（`earlier`）：

| `daily_close` 寫入 | 類型 | `support` | `newer` | `earlier` 的 `support` |
|---|---|---|---|---|
| 11-24 15:01:48 | BREAKDOWN | 25.38 | 11 | 25.38 |
| 11-25 15:01:48 | SUPPORT_BOUNCE | 25.38 | 12 | 25.38 |
| 11-27 15:01:48 | SUPPORT_BOUNCE | 25.03 | 7 | 25.03 |
| 11-30 15:01:48 | SUPPORT_BOUNCE | 25.38 | 9 | 25.38 |
| 12-03 15:01:51 | VOLUME_SPIKE | 0.00 | 24 | 0.00 |

同一筆訊號的 DB 判重（`shouldSuppressDuplicate`）：同一檔最近 20 筆（依 `ts` 由新到舊，⛔ 不分時間框架）裡，身分相同、`ts` 相差 0～15 分鐘就擋下。兩筆的 `ts` 相同，照理會擋。

1. **BREAKDOWN／SUPPORT_BOUNCE（前 4 列）：價位精度不同，DB 判重比不到。** 早上那筆都在最近 20 筆之內（`newer` 7～12），兩位小數的支撐價也相同；
   但身分鍵的支撐價量化到 1e-6（支撐是 K 棒價位叢集的平均，通常不止兩位小數），`signals.support` 只存兩位小數，DB 判重拿讀回的兩位小數跟六位小數的候選比，就認不出是同一筆。
   這是 `signal-spec.md`「A（價位鍵）」記過的已知限制（I-140 時記下）：只剩保留鎖擋得住，而保留鎖 15 分鐘就到期，08:52 到 15:01 早就過了。
2. **VOLUME_SPIKE（12-03）：被擠出最近 20 筆。** VOLUME_SPIKE 的身分⛔ 不帶價位，精度不影響；但那天 `5490` 盤中已經有 24 筆 `ts` 比前一天日 K 新的訊號，早上那筆排在 20 筆之外。
* 兩者的前提都是 `daily_close` 掃到前一天的 K 棒（上游晚發布）；當天的 K 棒已經到的標的，`ts` 是新的一根，⛔ 不會撞上早上那筆。
* ⚠️ 原因 1 是從「兩位小數相同、在 20 筆之內卻沒擋下」加上程式與已知限制推得的，⛔ 沒有讀到當時記憶體裡的支撐價；修的時候在 dev 用 `5490` 的日 K 重現一次。

#### 可能的方向（⛔ 未定案）

* `daily_close` 掃描前先確認最新的日 K 是當天的，不是就跳過這一檔（記在 log 或逐檔結果），等池同步拿到當天的 K 棒之後再補掃，或留給隔天的 `pre_market`。
* 判重改成「同一檔、同一根 K 棒（`ts`）、同一個身分」就視為重複，⛔ 不受最近 20 筆的上限影響（例如 DB 判重依 `timeframe` 分開查），價位用跟 `signals` 相同的兩位小數比對（同時解掉 `signal-spec.md` 記的精度限制，影響所有類型與盤中的 A）。
* 兩者可以並用。改判重會動到訊號的決策邏輯，屬於高影響異動，要先寫計畫書。

#### 與其他項目的關係

* **I-140**：在它的 F 確認時發現；I-140 首版只改盤中 1 分 K 的 `SUPPORT_BOUNCE`，日 K 的判重沿用 A（⛔ 沒有改）。
* **T-062**（已收斂，現況在 `architecture.md`）：記錄了上游日 K 的發布時間差。
* **T-093**：同一個原因讓 19:00 的 SR 分析跳過還沒有當日日 K 的標的（12-03 有 4 檔），v1.4 把它移到日 K 維護之後的 20:30（`architecture.md`「平日收盤後批次的時間」）。
