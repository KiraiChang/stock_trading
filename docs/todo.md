# TODO：優化與待實作項目

記錄想做但還沒做的優化方向、功能擴充、架構升級。跟 bug/矛盾/限制無關的項目
放這裡；已經發生的問題或已知限制記錄在 [issue.md](./issue.md)。

## 使用說明

- **狀態**：`待規劃` / `規劃中` / `進行中` / `待執行` / `已實作／待 review` / `已完成` / `擱置`
  - `待執行` 與 `進行中` 的差別是**還沒開始動手**：規劃與程式碼都完成了，只剩一個
    明確的動作沒做（例如部署、跑一次驗收）。
  - `已實作／待 review` 沿用 [`issue.md`](./issue.md) 的定義：改完先標這個並保留計畫書，
    review 確認方向無誤後才收斂。
  - 部分完成的大項用「**部分通過／主項保留**」，並在括號裡寫明哪些面向通過、哪些保留。
- **優先度**：`高` / `中` / `低`（主觀評估，會隨情境調整，不是嚴格排序）
- 新增項目時往下加一筆，編號遞增（`T-0xx`），不要覆蓋舊編號。
- 項目狀態改變時直接更新該筆的「狀態」欄位，不需要搬移位置；若項目已完成
  且不需要保留歷史，可以整筆刪除或搬到文件最下方的「已完成封存」。
- **編號只增不重用，`下一個新編號從 T-099 起算`。**（**T-098 於 2026-12-07 發出**——T-081 v1.1 的「漲過水位後減碼回收現金」需要現金帳，使用者要求把 2.1 盤點的候選條目「現金與資金異動帳本」立成正式條目。**T-097 於 2026-12-07 發出**——使用者要求評估加入美股，用來檢核分析美股部位（先日 K、盤中 1 分 K 另看可行性），先立待規劃、另寫計畫書。**T-093 於 2026-12-07 收斂**——review 確認：`sr_analysis` 切到 20:30 後第一個交易日（12-04）20:30:00 開始、`success`，`sr analysis done` 的 `analyzed` 11、`skipped` 0、`failed` 0，11 檔的當日日 K 都在 20:30 前入庫（最晚 19:52）；日 K 維護 19:30～19:56、缺漏偵測 19:56 結束（照舊 `partial`，I-113）；15:05～19:29 ⛔ 沒有批次；22:00、23:00 照常，`cron register failed` 0。現況在 `architecture.md`「平日收盤後批次的時間」（含「為什麼 SR 分析排在日 K 維護之後」與 live 驗收）與 `development-workflow.md`「只改 live 的環境變數」的「改排程時刻（`*_CRON`）時的切換窗口與漏跑」、重的作業的時段；T-076 的 ⑤（晚間兩輪的 repo 預設對齊 live，含原 T-075 的範圍 B）由本案完成、已從 T-076 移除；條目與計畫書原文見 `git show 7da91ae:docs/todo.md`、`git show 7da91ae:docs/plans/t093-weekday-afternoon-batch-shift.md`；**編號不回收**。**T-094 於 2026-12-04 收斂**——review 確認：2026-12-03 live 換上新的 `deploy.sh`，12-04 第一次（`03b364e`→`8b18e53`）與第二次（`8b18e53`→`199cd5e`）部署都 rc 0、部署後驗證警告 0，摘要跟手寫的部署前後確認對得上。現況在 `development-workflow.md`「部署閘門、回滾清單的歸屬與部署後驗證」「live 的 `deploy.sh` 現況」（含實機紀錄）與「只改 live 的環境變數」；條目與計畫書原文見 `git show 1095500:docs/todo.md`、`git show 1095500:docs/plans/t094-deploy-gates-and-post-checks.md`；**編號不回收**。**T-096 於 2026-12-03 發出**——T-087 收斂的複審指出 `deploy.sh` ⛔ 不記 `down` 的時刻，還原手冊只能用備份檔的 mtime；使用者要求立案、排進下一次改 `deploy.sh`。**T-087 於 2026-12-03 收斂**——review 確認：2026-12-02 與 T-084、T-092 一起上 live（`deploy.sh` `8baf84f0…`），12-02、12-03 各用新流程部署一次（⛔ 沒有待套用的 migration）、12-03 的盤前、盤中、收盤排程正常；套用失敗與還原的分支由 dev 演練涵蓋（live 還沒遇過）。現況在 `development-workflow.md`「部署腳本：失敗即停」（停機前試跑、停機中備份與套用、復原分支、「從備份還原到乾淨的 DB」、換檔程序、「程式註解與測試裡的 T-087」）、`architecture.md`「migration 的套用與啟動時的唯讀檢查（T-087）」、`database-schema.md` 開頭的套用時機（含「先加後刪」與 python 等欄位）；條目與計畫書原文見 `git show 2962099:docs/todo.md`、`git show 2962099:docs/plans/t087-migration-in-deploy.md`；**編號不回收**。**T-088 於 2026-12-02 收斂**（與 `issue.md` I-103 一起）——review 確認：live 2026-11-21 上版，封存的 275 輪、3,025 筆逐檔紀錄對帳缺漏與不一致都是 0，唯一失敗是 11-26 10:25 的 Yahoo 5xx（11 檔記抓取失敗、該輪⛔ 沒有送訊號、下一輪恢復）。現況在 `yahoo-intraday-integration.md`「逐檔結果、能不能評估與存證（T-088＋I-103）」與 `database-schema.md` 的逐輪存證；條目與計畫書原文見 `git show f664ced:docs/todo.md`、`git show f664ced:docs/plans/t088-i103-intraday-data-availability.md`；**編號不回收**。**T-094、T-095 於 2026-12-02 發出**——T-094：T-093 計畫書 review 指出 `deploy.sh` 在 `down` 之前⛔ 不複查時段與執行中的排程（2026-12-03 擴大成部署閘門、回滾清單的歸屬與部署後驗證，使用者要求）；T-095：I-123 收尾時盤點出 dev 主機上含 live 真實資料的作業資料，使用者要求立案。**T-093 於 2026-12-02 發出**——使用者要求把平日 14:00～18:00 空出來（`sr_analysis` 改 19:00、`evaluation_universe_sync` 改 19:30），順便把晚間兩輪的 repo 預設對齊 live（原 T-076 的 ⑤）。**T-089 於 2026-11-26 收斂**——使用者確認實作 review 兩輪與 dev 實跑驗收複審通過（程式在 `t089` 分支；2026-12-02 I-140 上 live、T-084＋T-087＋T-092 換檔之後合併進 `init`，2026-12-03 14:24 上 live（`03b364e`，紀錄在 `git show 2962099:docs/plans/t087-migration-in-deploy.md` 第七節））。現況在 `architecture.md`「交易計畫的資料狀態（T-089）」與「只在同一根日 K 時重用」、`api-reference.md`「行情日期、來源與資料狀態」、`database-schema.md` 的 `position_analyses`；dev 驗收的做法在 `development-workflow.md`「在可丟棄的 dev database 上做瀏覽器驗收」。後續的「下一期回看」（試用 5 個交易日）與「共用環境與權限」照舊記在 `feature-reviews/2026-11-19-first-usable-release.md`。條目與計畫書原文見 `git show c27a8d2:docs/todo.md`、`git show c27a8d2:docs/plans/t089-first-usable-trade-plan.md`；**編號不回收**。**T-084、T-092 於 2026-12-02 收斂**——review 確認上線驗收通過（T-084：兩次回測檢查 0／0、`DB_CONTAINER` 填錯的反證擋下；T-092：第一份回滾清單已建立、成功後未完成標記已清除、回滾有實機演練）；現況在 `development-workflow.md`「部署腳本：失敗即停」（含「部署前的回測雙零檢查」「回滾」與 live 的 `deploy.sh` 現況）；條目與計畫書原文見 `git show 79f6ef0:docs/todo.md`、`git show 79f6ef0:docs/plans/t084-deploy-backtest-check.md`、`git show 79f6ef0:docs/plans/t092-deploy-rollback.md`；**編號不回收**。**T-092 於 2026-11-30 發出**——I-140 上版指令要手動打回滾標籤、live 又沒有 `dc.sh`，使用者要求 `deploy.sh` 自己留回滾目標並提供退回容器的指令。**T-091 於 2026-11-30 發出**——I-140 的 7.3 預檢不通過（可對帳覆蓋率上限 57.3%），使用者裁決 (b)：另案保存每輪評估實際讀到的最後一根 1 分 K，下一個完整觀察窗口才能精確重播。**T-090 於 2026-11-24 發出**——I-139 實作 review 指出的取消休市設定競爭，使用者裁決現況記為已知限制、樂觀鎖另列。**T-089 於 2026-11-20 發出**——T-088／I-103 規劃前清查阻擋項時發現，2026-11-19 功能檢討建議的「可用首版」三項交付沒有任何條目追蹤；使用者要求另立。**T-088 於 2026-11-20 發出**——I-123 新主機觀察時，11-18 兩輪盤中抓取遇到 Yahoo HTTP 500、重試用完，那兩輪仍以舊 K 棒評估所有標的；使用者要求把行情可用性納入盤中判讀，並保留第三方資料異常時的矯正手段。**T-087 於 2026-11-20 發出**——I-137 收斂後使用者要求立案：migration 由 backend 啟動時套用，失敗要到換版之後才發現，改成在部署流程裡、換版之前明確執行。**T-086 於 2026-11-19 發出**——I-137 實作時量到 modular 回測的時間跟每一檔根數的平方成正比（使用者裁決：I-137 先加每檔 5,000 根的上限，效能另列）。**T-083 於 2026-11-19 收斂**——使用者確認 review 通過；live 2026-11-18 部署（基底 image 的前四層 layer 與 `pip freeze --all` 的雜湊跟部署前相符），部署後第一個用到 python 的排程（17:00 `sr_analysis`）`success`。現況在 `development-workflow.md`「python 的套件版本與升級（T-083）」（釘版的原因與來源、升級程序、`libgomp1` 不釘的取捨、Windows venv 沒驗證）與 `smoke-dev-worker.sh` 的用法、「程式註解裡的 T-083」；`issue.md` I-116 的「待決策」表第一項已標成由 T-083 處理；條目與計畫書原文見 `git show 85849b9:docs/todo.md`、`git show 85849b9:docs/plans/t083-python-pin-deps.md`；**編號不回收**。**T-085 於 2026-11-18 發出**——I-135 計畫書 review 的另案裁決：`breakout_v1` 固定只買 1 股（部位大小設計），與兩條回測路徑的 `pnl_pct` 口徑統一併成一筆。**T-084 於 2026-11-18 發出**——I-134 的 D4：`deploy.sh` 的部署前檢查加上回測的 `pending`／`running`，本次先不改 live 的 `deploy.sh`。**T-083 於 2026-11-16 發出**——I-132 部署到 live 時發現 `python/requirements.txt` 大多沒有鎖版本，兩次 build 可能裝到不同的套件版本。**T-082 於 2026-11-16 發出**——I-132 的 D1：repo 的 compose 範本只同步了 backend 的應用設定，主機專屬的結構另立。**T-065 於 2026-11-03 改列 `issue.md` I-129**（I-129 已於 2026-11-13 收斂）——描述的是矛盾結果（兩層 gate 都過卻 BLOCKED），依分流規則屬於 issue；**編號不回收**；原文見 `git show 7312251:docs/todo.md`。**T-071 於 2026-11-03 收斂**——驗收條件 1～6 早已成立；條件 7（live 觀察 A 類）以保留期內的 `job_runs` 與快照判定：能確認的 19 輪 A 類都是 0、failed 的 12 輪都是逾時或前置不成立，**A 類維持 Warn**（使用者確認；證據缺口照實記錄）。現況在 `architecture.md`「終止上市對帳」（含對帳分類與 live 觀察）、`database-schema.md` 的 `delisting_events`、`api-reference.md` 的手動端點，dev 驗收步驟在 `development-workflow.md`「在 dev stack 上驗終止上市對帳」；程式與設定的註解已改成指向上述主題文件；測試註解裡的編號（#19、#20g 等）出自原 T-071 的測試表，原文見 `git show b9cf198:docs/todo.md`。**T-074 於 2026-11-03 收斂**——`check-doc-refs.py` 改掃 `docs/` 底下全部子目錄（含 `architecture/`）、計畫書的 `檔名:行號` 由工具擋；現況在腳本的 docstring、`development-workflow.md` 講 doc-refs 的那一節與 `CLAUDE.md`「協作流程」；原文見 `git show 00db801:docs/todo.md` 與 `git show 00db801:docs/plans/t074-doc-refs-scope.md`。**T-075 於 2026-11-03 收斂**——live 的晚間兩輪 2026-10-28 起後移到 22:00／23:00、觀察確認；現況在 `architecture.md`「晚間兩輪的時間」，作業程序在 `development-workflow.md`「只改 live 的環境變數」；repo 預設的同步（原範圍 B）併入 T-076；原文見 `git show 9bdce8c:docs/todo.md` 與 `git show 9bdce8c:docs/plans/evening-batch-shift.md`。**T-078 於 2026-11-02 收斂**——`RACE=1` 補跑（I-123～I-126 階段 B 的 review 要求）、`smoke-dev.sh` 的依序 build 與部分服務模式、測試與 dev container 的 `oom_score_adj` 都已完成並實跑通過；現況在 `development-workflow.md`「Race detector」「container 上限的總和」「OOM 的犧牲順序」「重的步驟與 Claude session」「2. 啟動 dev stack 做 smoke test」；計畫書原文見 `git show 60576e1:docs/plans/oom-mitigation.md`；**編號不回收**。）（**T-079 於 2026-11-03 發出**——重現 `vet: signal: killed` 時查出 go test 的內建 vet 是多餘、又會在 Claude 跑時 OOM 的一輪。）（**T-078 於 2026-11-02 發出**——Claude 在 I-123～I-126 階段 B 的 dev 實測時被 OOM kill、`RACE=1` 也跑不動，使用者要求立 OOM 改善計畫。**T-077、T-073、T-072 於 2026-10-30 收斂**——T-077 刪除了 I-074 Stage 2 的執行工具與漂移測試，解除 `python/` 產品碼的凍結（現況在 `development-workflow.md`「I-074 Stage 2 的 B／C 判讀與 image 還原」「I-074 Stage 2 的 tooling patch」「I-074 Stage 2 的測試落點」與 `sr-zone-scoring.md`「I-074 Stage 2 的晉升與 B／C 判讀器」；計畫書原文見 `git show 7a3e042:docs/plans/t077-retire-i074-stage2-tooling.md`）；T-073 的兩個註解併入 T-077 階段 B 改完；T-072 隨 `test-i074-stage2.sh` 刪除而解除。**編號不回收。**）（**T-077 於 2026-10-29 發出**——I-074 收斂時發現 `scripts/test-replay-args.sh` 的漂移測試在 I-074 結束之後仍凍結 `python/` 的產品碼（收斂計畫 D3；原文見 `git show caf1442:docs/plans/i074-convergence.md`）。）（**T-076 於 2026-10-28 發出**——想把 15:00～17:00 的批次延後時發現 `pre_market`、`intraday`、`daily_close` 的時間寫死在程式裡，和 T-075 的範圍 B 一起做。）（**T-075 於 2026-10-28 發出**——I-074 ⑩ 的平日 17:00 時段要求晚間兩個批次永久後移一小時。）（**T-073／T-074 於 2026-10-27 發出**——`CLAUDE.md` 只留開發規則之後（`30d48ab`），兩個程式註解與 doc-refs 的檢查範圍都排到 I-074 ⑩ 之後。）（**T-072 於 2026-10-08 發出**——由 I-074「Stage 2 步驟 ⑧ 補齊與全量執行的結果」「六」#1 改列（歷史：`git show 20eacb2:docs/issue.md` 的 I-074）：S2 的合成流程依賴 host 可用磁碟 ≥ 1.24 GB。）（**T-071 於 2026-09-04 發出**——使用者要求用 TWSE 終止上市 CSV 設定下市，查證後改為「補下市日期＋對帳」，**CSV 不驅動 `is_listed`**。）（**T-070 於 2026-09-02 發出、2026-09-08 執行完畢並收斂**——承接 `issue.md` I-102 收斂時未完成的執行期觀察；四個交易日的判讀、三個層次的查證方式與「`job_runs.error` 無原始錯誤外洩」的驗收結果都歸檔在 `architecture.md`「live 運作觀察：四個交易日（2026-09-03～09-08）」，觀察時順帶發現的 `corporate_action_sync` 可觀測性缺口另立 `issue.md` I-112——**該筆已於 2026-09-09 修復並收斂**，現況在 `architecture.md`「逐檔失敗要帶得出哪一檔、哪個階段、什麼類別」。**編號不回收。**）（T-050 與 T-052 於 2026-08-31 收斂——編號不回收。）（T-062 於 2026-08-25 收斂；T-063 於 2026-08-26 發出、2026-08-27 收斂；T-064 於 2026-08-27 發出，內容由 `issue.md` I-097 改列；T-065 於 2026-08-27 發出，由 T-055 的 F1 裁決分出；T-055 於 2026-08-27 收斂；T-066 於 2026-08-27 發出、**2026-09-01 執行完畢並收斂**（結論歸檔在 `sr-zone-scoring.md`「分佈影響：decision replay 實測（2026-09-01）」，逐列資料在 `python/baselines/replay_cohort_2026-09-01.json`）；T-067 於 2026-08-28 發出、承接 `issue.md` I-091 未完成的驗收，**2026-09-02 驗收完成並收斂**（結論歸檔在 `architecture.md`「日 K 缺漏偵測」的「驗收實測（2026-08-28）」與「live 運作觀察：四個交易日」兩節，dev 驗收程序歸檔在 `development-workflow.md`「在 dev stack 上驗排程類功能」）；**T-068 於 2026-09-01 發出後同日改列為 `issue.md` I-100**——它是已發生的已知限制而非待規劃項目，**編號不回收**；T-069 於 2026-09-01 發出、承接 `issue.md` I-101 未完成的 live 部署與驗收，**2026-09-02 驗收完成並收斂**——migration 075 已於 2026-09-01 16:49:36 上 live，schema 現況在 `database-schema.md`、RSI 邊界語意在 `indicator-spec.md`、上 live 的程序與「偏離窗口不可用 `job_runs` success 自證」在 `development-workflow.md`。）
  **發出新編號時記得把這一行一起往前推**——比照 [`issue.md`](./issue.md) 的同名規則，
  那邊漏推過一次，差點重用編號（`I-070` 已經真的重用過一次）。
- **不要用「檔案裡最大值 + 1」決定編號。** 已收斂的項目會整筆移除，但它們的編號
  **仍然被佔用**：程式碼註解、主題文件與 git log 會留著舊 ID，重用會讓兩件無關的事
  共用一個代號。本檔目前看得到的最大是 `T-098`，而 `T-062` / `T-066` / `T-067` / `T-069` 已經發出並收斂、
  `T-068` 已改列為 `issue.md` I-100（已收斂）、`T-065` 已改列為 `issue.md` I-129（已收斂），
  更早也有多筆被移除（例如 `T-044` / `T-046` / `T-050` / `T-053` / `T-056` /
  `T-057` / `T-059` / `T-060`）。判斷可用編號時翻 git log 或本節，不要數檔案。
- **移除條目前要先反轉依賴**（與 [`issue.md`](./issue.md) 同一條規則）：先把要長期保留的
  行為、設計與限制寫進 `docs/` 的對應主題文件，再把程式碼與文件裡「見 todo.md T-0xx」
  這類**活指標**改成指向該主題文件，只保留「原記於…，已收斂」形式的歷史引用。
  收斂後用這條檢查沒有殘留：

  ```bash
  # ⚠️ 樣式是 T-[0-9]{3} 不是 T-0[0-9][0-9]——後者在編號進到 T-100 之後就掃不到了
  # （issue.md 那邊已經因為 I-100 真的失效過一次，這裡先改掉）。
  comm -13 <(grep -oE '^### T-[0-9]{3}' docs/todo.md | sed 's/### //' | sort -u) \
           <(rg --no-filename --only-matching --no-messages \
                --glob '!**/node_modules/**' --glob '!**/dist/**' \
                --glob '*.{md,go,ts,svelte,py,sh,yml,yaml,sql}' \
                'T-[0-9]{3}' . | sort -u)
  ```

  副檔名清單**每一種都是踩過才加的**，不要精簡它（完整理由見
  [`issue.md`](./issue.md) 的同一條規則）：`.ts` / `.svelte` 是前端、
  **`.yml` / `.yaml` 是 compose 與 config、`.sql` 是 migration 檔頭**。
  另外**不要換回 `grep -rho … | grep -v node_modules`**——`-h` 去掉檔名之後那個
  `grep -v` 濾不掉任何東西。

  列出的 ID 必須**只剩明確標為歷史沿革的引用**（「原記於…」「已收斂」），
  不能有任何「見 T-0xx」形式的活指標。**本節自己會出現在輸出裡**，那是預期的。

---

### T-098：現金與資金異動帳本（portfolio 的現金餘額、入出金與買賣連動）

| 欄位 | 內容 |
|---|---|
| 狀態 | **已上 live、待 review**（2026-12-15 15:14 上 live：`33f2565`，migration 83、84，`deploy.sh` rc 0，⑤′ ⑤ ⑦ ⑧ 全部通過，紀錄在計畫書 7.5.4，v0.64；開帳⛔ 不在本次上版）；2026-12-14 依計畫書 7.5.2 步驟 ② 合併進 `init`，`28bc416`；2026-12-15 步驟 ④ 推送部署 SHA `33f2565`：7.1 帳務基礎 2026-12-07 複審通過（計畫書 v0.9 第 7.1.3、7.1.4 節，`5082e24`）；7.2 成交及交割入口 2026-12-09 dev 瀏覽器驗收與 review 通過（計畫書 v0.25：實作紀錄 7.2.2、實作審查修正 7.2.3（v0.21～v0.23 複審通過）、dev 瀏覽器驗收與 review 結論 7.2.4；撤銷被擋下時的專用錯誤碼列為非阻擋 P3，見 7.2.4）；7.3 估值與隔離驗收 2026-12-09 實作複審通過、dev 瀏覽器驗收與備份還原、回退演練全部通過、review 通過（計畫書 v0.33：細部計畫 7.3.1、實作紀錄與修正 7.3.2、驗收與演練 7.3.3）；7.4 人工現金股利與撤銷超賣的提示，細部計畫 2026-12-09 複審通過、2026-12-10 已實作、實作審查第 1 輪修正後複審通過、dev 瀏覽器驗收 8 個情境全部通過、review 通過（計畫書 v0.41：細部計畫 7.4.1、實作紀錄、第 1 輪修正與複審結論 7.4.2、dev 瀏覽器驗收與 review 結論 7.4.3）；7.5 合併進 `init` 與 live 上版：2026-12-11 合併前分析完成（計畫書 v0.42，7.5.1：模擬合併沒有衝突、測試全部通過、上版⛔ 不包含開帳），上版計畫 v0.43 審查後修訂為 v0.44（7.5.2：回滾分流、回退相容演練 R1、先封存 12-07 的 log、部署 SHA 核對、部署前後暫停寫入），v0.44 複審後修訂為 v0.45（首次部署與重試的檢查分開、回滾依 DB 實際版本分流、R1 固定舊 image 與估值口徑），v0.45 複審（R1 規格通過）後修訂為 v0.46（`deploy migrating` 的處置、重試前的 schema 比對、A1 的清單歸屬），2026-12-11 計畫複審通過（v0.47 補非阻擋 P3）；R1 回退相容演練的細部計畫 v0.48 審查暫緩通過（4 項 P2、4 項 P3），v0.50 修訂（7.5.3：固定切點與絕對值、啟動前的隔離檢查、依服務清單復原、上界的重算、已入帳股利）複審暫緩通過（2 項 P2、1 項 P3），v0.51 修訂（資料服務先啟動再做前置查詢、本輪動作紀錄與中止分流、`positions` 依主鍵核對）複審暫緩通過（2 項 P2、1 項 P3），v0.52 修訂（動作紀錄先記再做、依實際狀態復原、資料核對不擋收尾、`positions` 排除單列核對）**2026-12-11 複審通過**（v0.53 補非阻擋 P3：等 healthcheck 再取基準）；步驟 0 已完成（12-07 的 log 已封存，v0.49）；T-091 窗口 12-14 結束、逐日檢查全部通過（放行條件 1、2），2026-12-14 合併進 `init`、步驟 ③ 收斂 I-142（v0.54）；2026-12-14 R1 回退相容演練通過（v0.55，7.5.3 末；第一輪因演練工具的錯誤中止、修正後第二輪全部通過，放行條件 4）；合併後的測試通過（`a876fb5`）；2026-12-15 交接完成（放行條件 3）、步驟 ④ 推送，**放行條件全部成立**，上版排在 12-15 15:12 之後（計畫書 v0.63） |
| 優先度 | 中（T-081 的水位分母與停利回收現金的前置條件） |
| 分類 | Portfolio／帳務 |
| 建立日期 | 2026-12-07 |
| 計畫書 | [現金與資金異動帳本](./plans/t098-portfolio-cash-ledger.md) |
| 來源 | 使用者要求（2026-12-07）：T-081 v1.1 補了「部位市值超過水位上緣時減碼回到水位、多出的轉成現金」，要有地方算、也要有地方記；把 T-081 規劃書 2.1 盤點出的候選條目「現金與資金異動帳本」立成正式條目 |

#### 現況（T-081 規劃書 2.1，2026-11-24 讀 repo）

* ⛔ 沒有現金帳：沒有現金餘額、入金／出金、可用資金的表或 API；`portfolios` 只有名稱與擁有者，⛔ 沒有幣別或餘額欄。
* `positions` 只有股數、AVG 成本、已實現損益；`position_transactions` 的 `BUY`／`SELL` 有價格、費用與稅，但金額⛔ 不會連動任何現金餘額。
* 帳本的事件只有 `OPENING_BALANCE`／`BUY`／`SELL`／`ADJUSTMENT`，⛔ 沒有股利事件；現金股利⛔ 不進任何帳。
* live 的帳本目前⛔ 沒有在用（2026-11-24：portfolio 2 個、交易事件 0 筆），⛔ 沒有既有資料要搬遷或回填。

#### 要做的事（計畫書要逐項定案）

* **現金事件帳**：比照持股的不可變事件帳（⛔ 不提供 update／delete，更正用新事件），每個 portfolio 一本；事件類型至少有期初餘額、入金、出金、更正，候選還有現金股利、利息、匯兌。
* **跟買賣連動**：成交事務同時更新持股與建立待交割。交割確認事務按實際生效時間入帳，買入扣成交額與費稅，賣出加成交額減費稅。首版顯示帳面現金與待交割款，券商可用額由使用者確認。
* **餘額的投影**：比照 `positions` 的 AVG projection，有現況餘額與 optimistic version；可以從事件帳重建任一時點的餘額（T-081 要回看當時的配置）。
* **幣別**：`portfolios` 或現金帳要有幣別；T-097（美股）若納入，美元部位與美元現金要分幣別記，換算成基準幣別只在估值時做，⛔ 不改寫原幣金額。
* **餘額不足**：試算只提示差額。成交可先登錄。交割確認須維持正式餘額非負，若不足則保留待交割及差額，按實際日期補登資金後可重送。
* **Akatengu 重用**：選型已裁決首版採 stock_trading 本地帳。Akatengu 能力保留為選型紀錄，日後整合另審。
* **API 與前端**：入出金登錄、餘額與異動明細的查詢；權限沿用 portfolio 的 owner scope。
* **淨值**：現金＋持股市值＋待交割應收−待交割應付（缺價⛔ 不能當成 0，照 T-081 第四節）——提供給 T-081 當水位的分母。

#### 與其他項目的關係

* **T-081**：水位的分母與「回收的現金」都依賴本筆（規劃書 3.1、2.1 的缺口 ①）。
* **T-097**：美股部位的幣別與美元現金。T-097 統一提供交易分析與配置估值用匯率，T-098 消費估值匯率並保留原幣金額。
* 帳本的股利事件（T-081 2.1 的另一個候選條目）跟本筆的現金股利事件相關，計畫書要決定要不要一起做。

#### 之後再評估

* **清除舊的帳務拒絕紀錄**（`ledger_requests` 裡 `REJECTED` 的列；成功的列跟帳本一起保留）：首版保留（v0.18 定案）。v0.17 的「`created_at` 滿 365 天可刪」只對沿用原 `operation_created_at` 的重送成立——該時間由客戶端提供，紀錄刪掉後伺服器無法辨識舊鍵是否被配上新的建立時間。另案時先定義如何保留或驗證「鍵與建立時間」的綁定，再把 365 天列為可執行的清除條件。量很小（一年約幾百到幾千筆）。成交、現金事件、待交割是帳本，⛔ 不清除。
* **帳務寫入的疑似重複提示**（不同冪等鍵、短時間內內容相同時提醒「可能重複」，顯示前一筆的時間與狀態，由使用者確認是否確有第二筆）：7.2 v0.14 複審的設計建議。首版⛔ 不做——同一筆操作靠冪等鍵去重（⛔ 不依賴時間窗），同一範圍有未確認操作時鎖定新操作；兩筆同金額、同備註的入金可能是真實的兩筆，只能提示、⛔ 不能擋。
* **現金帳的定期快照**（例如每月存一筆期末餘額）：讓「查很早以前某個時點的餘額」與「補登很久以前的事件」只掃一段期間。首版⛔ 不做——5 萬筆事件時補登最早時點約 0.2～0.4 秒、日常讀寫在毫秒級（計畫書 7.1.3 的量測）；實際事件量或耗時接近這個量級再提出。
* **成交補登造成後續超賣的專用錯誤碼**：7.4 只把「撤銷造成超賣」改成 `CANCEL_CAUSES_OVERSELL`（指出那筆賣出）；補登一筆時間較早的賣出、或在既有賣出之前的時點補登造成超賣時，照舊回 `INVALID` 的技術訊息。重放已經回帶型別的超賣錯誤（那筆賣出的事件 ID、時間、股數、當時可賣股數），之後可以共用、改成專用代碼與中文說明（計畫書 7.4.1 C「⛔ 不改」）。

### T-097：美股部位的檢核分析（先日 K；盤中 1 分 K 另評估）

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃（跨模組、資料表與排程都要改：實作前先在 `docs/plans/` 寫計畫書） |
| 優先度 | 中 |
| 分類 | 市場資料／持倉分析（新增市場） |
| 建立日期 | 2026-12-07 |
| 來源 | 使用者要求（2026-12-07）：評估加入美股資訊；用途是**把美股當成分析標的**（跟台股一樣算指標、支撐壓力），主要目的是檢核分析美股部位的狀況；先用日 K，盤中 1 分 K 看有沒有辦法抓 |

#### 資料來源實測（2026-12-07 10:20，dev 主機直接打端點；美股當時休市，延遲⛔ 沒有量）

| 來源 | 結果 |
|---|---|
| Yahoo `query1.finance.yahoo.com/v8/finance/chart`（日 K，`interval=1d`） | 可用、免 token。`AAPL` 2 年 501 根、`NVDA` 5 年；回 `adjclose` 與 `events`（股利、分割：`NVDA` 2024-06-10 `10:1`）；ETF（`VOO`）、帶連字號的代號（`BRK-B`）都拿得到；`meta` 有幣別 `USD`、交易所、`America/New_York` 與當季的正規交易時段 |
| 同一個端點，1 分 K（`interval=1m`） | 可用。一次最多 8 天（`range=1mo` 回 422「Only 8 days worth of 1m granularity data」），`range=5d` 回 1,951 根、每個交易日 390 根（09:30～16:00 紐約，台北 22:30～05:00，夏令時間提早一小時）；不含盤前盤後 |
| 現有的盤中端點（`tw.stock.yahoo.com` 的 `ApacLibraCharts`） | 帶 `AAPL`、`TSM`（不加尾碼）也回 1 分 K，只有最近一個交易日（391 根，`gmtoffset` −18000）。⚠️ 現有程式送出前會補 `.TW`，美股代號要改成依市場決定尾碼 |
| FinMind `USStockPrice`（日 K） | 免 token 可用，有 `Adj_Close`（`AAPL` 12-04 收 345.87，跟 Yahoo 相同） |
| FinMind `USStockPriceMinute` | ⛔ 不能用：免費等級回 400，要贊助方案 |

結論：**日 K 有兩個免費來源**（Yahoo v8 與 FinMind，可以互為備援）；**盤中 1 分 K 只有 Yahoo**（非官方端點，⛔ 沒有文件化的限流，跟現有的 Yahoo 用戶端共用節流器時要重算額度）。
Yahoo 非官方端點的穩定性與使用條款風險跟現有的台股盤中相同，計畫書要寫明失效時的處置。

#### 會受影響的地方（2026-12-07 盤點，計畫書要逐項定案）

* **市場的識別**：`candles`、`positions`、`watchlists` 等都只用 `symbol`；台股代號是數字（含 `00981A` 這類），美股是英文，實務上⛔ 不會撞，但路由（用哪個來源、哪個時區、哪個交易日曆）需要明確的市場欄位或代號規則，⛔ 不能靠「是不是數字」猜。
  `stock_symbols` 的主檔同步只有 TWSE ISIN；美股的代號清單從哪來（或只允許使用者手動加入）要決定。
* **日期與時區**：系統的日 K 是「台北當日 00:00」，凡是「今天有沒有日 K」「行情日期」的判斷都用台北日期（`daily_close` 的當天檢查、SR 分析的「最新 K 棒不是今天」、交易計畫的 `analyzed_at`）。
  美股一個交易日橫跨台北的兩天（22:30～05:00），日 K 要用**紐約的交易日**定日期，這些判斷都要依市場分開。
* **交易日曆**：`tradingday`（休市判斷、交易計畫的資料狀態）只有台股；美股要另一套休市日（含提早收盤）。
* **排程**：台股的批次在 15:00、19:30、20:30；美股收盤是台北 05:00（夏令 04:00），日 K 更新要另排（例如台北清晨）。匯率定期抓取需有獨立排程，依來源發佈及資料可得時間安排。兩項排程都要核對 `deploy.sh` 的 `DEPLOY_WINDOWS` 與執行中任務檢查。
* **還原價**：台股用 Yahoo 除權息＋FinMind 減資算 `adj_factor`／`vol_factor`；美股可用 Yahoo 的分割與股利事件或 `adjclose` 推，口徑要跟現有的「原始價＋係數」一致。
* **價格精度**：`candles` 的價格是 `DECIMAL(10,2)`；美股 1 美元以下的股票報價到小數 4 位，要決定是否支援。
* **持倉分析**：SR 分析（python）讀 `candles`；籌碼（法人、融資券）只有台股，美股只能走不含籌碼的那一輪。部位的幣別（USD）、成本與損益的換算、零股（美股可買 1 股或碎股）、手續費與稅的口徑都要定。
* **匯率取得與估值**（2026-12-07 補列）：T-097 統一負責交易分析與配置估值的匯率供應。規劃 USD/TWD 歷史與最新匯率的來源評估、定期抓取、按日冪等補登、留存與查詢。保存報價方向、匯率類型、來源、適用時間及可得時間。定義台美休市、缺值、延遲、修訂與來源切換政策。日 K／單檔 SR 可先使用 USD，跨幣淨值與水位須有估值切點以前已可得且符合新鮮度的匯率。保留原幣金額，估值快照記下所用匯率或資料版本；匯率不可用時顯示 USD 市值並標示整體淨值與水位不完整。實際換匯成交使用登錄的成交匯率與費用。
* **盤中訊號**：盤中排程、判重、`intraday_symbol_runs` 都假設台股盤中 09:00～13:30；美股盤中是否要跑、跑的話時段與來源都另議（先⛔ 不做）。
* **系統定位**：`architecture.md`「系統定位」寫的是台股；加入美股要更新定位與非目標。

#### 下一步

* 寫計畫書（`docs/plans/`）：先定範圍——第一階段建議只做**美股日 K＋持倉的檢核分析**（自選或持倉裡的美股才抓，不做全市場、不做盤中、⛔ 不產生盤中訊號），盤中 1 分 K 列為第二階段評估。
* 計畫書要先決定的問題包括市場欄位、日 K 來源與備援、美股休市日來源、排程時刻、幣別呈現、價格精度、匯率來源及共用估值契約。匯率驗收涵蓋報價方向、跨市場假日、抓取失敗、歷史補登與同一估值切點的重現。

### T-096：`deploy.sh` 把 `down` 的時刻寫進 `.deploy-history`（還原手冊要可追溯的停機時間）

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃（改的是部署腳本：實作前先在 `docs/plans/` 寫計畫書；排進下一次改 `deploy.sh` 時一起做） |
| 優先度 | 低（還原手冊已改成比資料內容，停機時間只用於報告） |
| 分類 | 部署腳本／live 維運 |
| 建立日期 | 2026-12-03 |
| 來源 | T-087 收斂的複審（2026-12-03）：還原手冊要求的 `down` 時刻，`deploy.sh` 只留在執行中的程序（`DOWN_AT`），`.deploy-history` 只記 start／manifest／done／stopped；使用者要求立案 |

#### 內容

* 現況：`development-workflow.md`「從備份還原到乾淨的 DB」第 7 步的時間來源只能用備份檔的 mtime、檔名的 `run_id` 與部署輸出；
  `deploy.sh` ⛔ 不把 `down`（以及 `up`）的時刻寫進任何檔（手冊記為已知限制）。
* 要做：`down` 之前（或剛開始 `down` 時）在 `.deploy-history` 追加一行帶時刻的紀錄（例如 `<run_id> down <epoch>`），`up` 成功後也追加一行；
  寫不進去⛔ 不影響部署（跟現在的 history 一樣只是紀錄），但這一步的上限要算進停機預算（預算公式與測試要跟著改，見 `development-workflow.md`「部署閘門、回滾清單的歸屬與部署後驗證」）。
* 驗收：`scripts/test-deploy-sh.sh` 補案例（正常部署的 history 有 down／up 兩行且時刻在合理範圍、寫入失敗或逾時⛔ 不中斷部署、預算數字照新公式）；
  實機演練照舊通過；還原手冊第 7 步的時間來源改成 `.deploy-history`、拿掉已知限制。
* 改了範本之後，live 的 `deploy.sh` 照 `development-workflow.md`「換檔程序」重做。

### T-095：清理 dev 主機上的作業資料（含 live 真實資料的 dump 與作業 volume）

| 欄位 | 內容 |
|---|---|
| 狀態 | 待使用者決定（刪除時點由使用者決定，Claude ⛔ 不自行刪除；部分資料要等 I-140 是否採用 B 的裁決之後） |
| 優先度 | 中（含 live 真實資料，留著只有外洩風險） |
| 分類 | 資料保存／安全 |
| 建立日期 | 2026-12-02 |
| 來源 | 2026-12-02 盤點 I-123 收尾時列出；使用者先暫緩，之後要求立案 |

#### 內容（2026-12-02 盤點；保留條件見 `development-workflow.md`「作業資料的保留條件」）

| 資料 | 大小 | 還有沒有用 | 建議 |
|---|---|---|---|
| dev 的作業 volume `stock_trading_dev_i131_pgdata`（`merge_old`、`merge_live`、`merge_live_1128`、`i140_*`） | — | I-140 裁決要不要切 B 時，要複核 B 擋下的 14 筆遠距支撐，會用到 `i140_*` | 留到 I-140 裁決之後 |
| `~/i131_merge/creds/`、`isolation.override.yml` | 很小 | 啟動作業 volume 要用 | 跟 volume 一起處理 |
| `~/i131_merge/out/i140_1130/`（I-140 重播的輸出） | 22M | 同上 | 留到 I-140 裁決之後 |
| `~/i131_merge/live/obs1128/`（I-123 交接檔，也是 I-140 重播的輸入） | 3.9M | 同上 | 留到 I-140 裁決之後 |
| `~/i131_merge/live/live_analysis_20261113T104129.dump`（新 live 11-13 的完整 dump） | 85M | I-131 已收斂，⛔ 沒有用途 | 可以刪 |
| `~/i131_merge/live/obs1119/`、`obs1121/`（I-123 前兩次交接） | 0.7M | I-123 已收斂，⛔ 沒有用途 | 可以刪 |
| `~/i122_evidence/20261030T155430/` | 0.5M | I-122 已收斂 | 可以刪，或留作紀錄 |
| `~/old_vps_archive/20261112/`（舊機的 log 與兩份 dump） | 179M | 搬遷的證據 | 由使用者決定要不要長期保存 |

* 文件與現況不符：`development-workflow.md` 的保留條件列了 `stock_trading_dev_i131_redisdata`，但 dev 主機上⛔ 沒有這個 volume（2026-12-02 查）；清理時一併更正。
* 刪除後更新 `development-workflow.md`「作業資料的保留條件」（還留著什麼、刪了什麼與日期），並確認⛔ 沒有其他文件指向被刪的路徑。

### T-091：盤中逐檔存證保存每輪評估實際讀到的最後一根 1 分 K（I-140 的精確重播要用）

| 欄位 | 內容 |
|---|---|
| 狀態 | **重播通過、待 review**（2026-12-15：交接完成、預檢與正式重播都通過，A 與 live 可對帳 2,719 筆全部一致、B 可裁決 99.7%，計畫書 7.1；I-140 採不採用 B 另行裁決）；之前：計畫書 [`docs/plans/t091-intraday-input-snapshot.md`](./plans/t091-intraday-input-snapshot.md) v1.7（2026-12-04 複審通過、同日實作完成、dev 測試通過；與計畫的差異列在計畫書第九節；2026-12-07 實作複審通過；**2026-12-07 15:12 上 live**（`e4c2b3b`，migration 082，紀錄在計畫書 7.1）；使用者裁決：前段指紋偵測修訂、跟 I-142 合併驗收、觀察 12-08 起 5 個交易日；12-08 的首日檢查 2026-12-09 通過；12-09～12-11 的逐日檢查 2026-12-14 補跑通過，12-11 14:28 主機重開換了實例（盤中結束之後、⛔ 沒有缺口）；12-14 的檢查當天通過，**觀察窗口 5 個交易日的逐日檢查全數通過**（合計 275 輪、2,728 筆評估的輸入都重建成功），紀錄都在 7.1；**2026-12-15 交接匯出完成、dev 雜湊核對相同**（計畫書 7.1「交接匯出」）；預檢與正式重播同日通過（排在 T-098 上版之後）：A 與 live 逐筆一致、A 對帳與 B 可裁決的覆蓋率都達到門檻（合計 ≥ 90%、每日 ≥ 80%）；I-140 採不採用 B 另行裁決） |
| 優先度 | 中（I-140 是否採用 B 規則要等它上 live、再跑一個完整的觀察窗口） |
| 分類 | Go／scheduler＋資料庫 |
| 建立日期 | 2026-11-30 |
| 來源 | I-140 計畫書 7.3 的覆蓋率預檢（2026-11-30）：11-23～11-27 的 2,656 次 live 評估只有 1,522 次輸入指紋跟匯出的 1 分 K 相同（57.3%，每天 52.5%～65.6%），門檻是合計 ≥ 90%、每日 ≥ 80%；使用者裁決 (b)：I-140 暫時維持 A，另案保存當輪的輸入 |

#### 內容

* 問題：live 每一輪讀到的最後一根 1 分 K 多半還沒收完，之後被 upsert 成最終值；`intraday_symbol_runs` 只存輸入指紋，事後⛔ 沒有辦法還原當時的輸入，重播只能拿最終值，逐筆對帳的覆蓋率就上不去。
  預檢只比整段輸入的指紋，⛔ 不能逐筆確認差異都是最後一根造成的。
* 要做：每一輪、每一檔實際評估時讀到的**最後一根 1 分 K**（時間與 OHLCV，或足以重建指紋的內容）跟逐檔存證一起寫入，讓重播能用「之前已收完的 K 棒＋當時的最後一根」重建當時的輸入。
  保存範圍、保留期與欄位規劃時再定（跟逐輪存證的保留期一致）。三種 DB 的 migration 都要。
* ⚠️ **存證、指紋與評估要共用同一份 K 棒快照**（2026-11-30 review）：現在 scheduler 先讀最近 `indicator.Lookback` 根算輸入指紋，訊號引擎稍後**另外**讀最近 100 根評估（兩次查詢，範圍也不同）；兩次查詢之間有補抓或 upsert 時，
  只存最後一根仍可能重建出跟實際評估不同的輸入。要改成同一輪、同一檔只讀一次 K 棒：指紋、存證與引擎都用這一份（引擎改收呼叫端給的 K 棒，或等效的做法，規劃時定）。
* 驗收：
  * 共用快照寫成驗收條件：測試要證明指紋算的、存下來的與引擎實際評估的是同一份 K 棒（兩次查詢之間插入 upsert 的案例，改前會不一致、改後一致）。
  * 新窗口第一天就用存下的 K 棒重建指紋，先驗證存證能不能還原當時的輸入；同時確認**較早的 K 棒會不會被事後修訂**（只存最後一根夠不夠，⛔ 不夠就改成保存整份快照或它的差異）。
  * 窗口結束後沿用 I-140 原門檻（合計覆蓋率 ≥ 90%、每日 ≥ 80%，可對帳樣本的 A 結果與 live 100% 一致）。
* ⚠️ **A 的基準在 I-142 上線後改變**（現況見 `signal-spec.md`「訊號去重」；I-142 已於 2026-12-14 收斂）：A 的 DB 判重改成時間窗（⛔ 沒有「最近 20 筆」）、價位用兩位小數；
  `bouncereplay` 的 A 與對帳跟著改（只比候選窗口內、身分鍵相同的列；非目標訊號在 B 狀態確定的評估裡 A／B 有任何差異就是回歸失敗，B 狀態不確定期間的差異只另列筆數）。新窗口要在 I-142 上線之後，
  驗收沿用 I-142 的案例：「第 21 筆是有效阻擋列」時重播與 live 的 DB 路徑一致。2026-11 的重播紀錄是舊規則下的結果。
* 之後：通過後，I-140 再用主要窗口的 A／B 重播，並優先複核 B 擋下的遠距支撐（補充重播裡相距超過 1% 的 14 筆，最大 2.159%）是不是應該獨立提醒，判斷少約三成提醒值不值得。

### T-090：休市設定的取消與儲存加上樂觀鎖（`expected_id`）

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃 |
| 優先度 | 低（目前只有一位操作者、一年設定幾次；現況記為已知限制） |
| 分類 | Go／API＋前端 |
| 建立日期 | 2026-11-24 |
| 來源 | I-139 第一輪實作 review（2026-11-21）指出、2026-11-24 使用者裁決：現況記為已知限制（`database-schema.md` 的 `market_day_overrides`、`api-reference.md` 的 `DELETE /market-day-overrides/{date}`），樂觀鎖另列本項 |

#### 內容

* 問題：`DELETE` 取消的是「當下最新的那一列」，⛔ 不是畫面上看到的那一列；別的頁面在這之間寫入時，取消會蓋掉對方的設定。`PUT` 覆蓋別人剛存的設定也一樣。
* 做法：`DELETE`（以及 `PUT`）帶上畫面看到的那一天**最新一列**的 `expected_id`，伺服器只在最新一列仍是它時才寫入，否則回 409 `override_changed`，畫面重新載入並提示。
  * 最新一列是 `cleared` 時，`expected_id` 仍是那一列的 id（⛔ 不是 0）；那一天完全沒有列時才是 0。API 的 `current` 只列生效中的設定，所以回應要另外帶出每一天最新一列的 id（含 `cleared`），畫面才拿得到。
* **驗收要的是結果，⛔ 不是寫法**（review 2026-11-24）：表允許同一天多列，單一條條件式 `INSERT … WHERE (最新 id) = expected_id` 在並行時仍可能兩個都通過檢查。
  要達到的是：**同一天、同一個 `expected_id` 的兩個並行請求，只新增一列，另一個回 409 `override_changed`**。做法規劃時再定（例如同一天的鎖列、或用唯一約束擋住「同一個前一列」的第二次寫入）。
  * 三種 DB 都要驗兩種競爭：首次設定（`expected_id=0`）與已有設定（含最新一列是 `cleared`）。
* ⛔ 不能只把現在的「先查、再寫」包進同一個 transaction：甲送出請求之前乙就寫入的話，甲查到的已經是乙那一列，照樣會取消。
* 要改：API contract（`api-reference.md`）、前端的排程頁、repo 的條件式寫入與三種 DB 的測試。
* 多人操作之前要做；在那之前沿用現況（每次操作都有紀錄，事後查得到）。

### T-086：modular 回測的時間跟每一檔根數的平方成正比

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃 |
| 優先度 | 低（I-137 已用每檔 5,000 根的上限擋住；⛔ 不影響排程與交易訊號） |
| 分類 | Python／回測 |
| 建立日期 | 2026-11-19 |
| 來源 | I-137（2026-11-20 收斂）實作時的量測（使用者 2026-11-19 裁決另列）；上限的現況見 `architecture.md` 的回測流程 |

#### 內容

* `BacktestEngine.run` 每一根都用 `df.iloc[: t + 1]`（到目前為止的整段歷史）呼叫 S/R、進場與停損元件，元件裡的 ATR、RSI 等也是每次對整段歷史重算，
  所以每一根的成本跟歷史長度成正比、整體是平方成長。
* 2026-11-19 實測（dev、合成日 K、`--memory=700m --cpus=1`、記憶體高點都在 115MB 左右）：`pullback_atrchannel_structural_v1` 單檔
  1,500／2,750／5,250／10,250 根（含暖身 250）分別 5.6／19.5／76／268 秒；`breakout_volprofile_composite_v1`、`pullback_swing_composite_v1`
  5,250 根約 60 秒；`breakout_swing_atr_v1` 0.4 秒、backtrader 的 `breakout_v1` 10,250 根 1.7 秒。
* I-137 之前 modular 最多 2000 根（先取最近 2000 根），所以看不出來；I-137 改成依日期範圍取之後，用每檔 5,000 根（含暖身）的上限擋住。
* 方向：元件改成只看需要的視窗（多數元件只用最近 20～60 根），或把指標改成增量計算；要確認結果跟現在一致（回歸測試）。
  做完之後再評估要不要放寬 I-137 的每檔上限（5,000）與合計上限（35,000；60,000 的多檔實測單筆 830 秒，所以首版先採 35,000）。

### T-085：backtrader 策略的部位大小與回測報酬口徑

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃 |
| 優先度 | 中（`breakout_v1` 的報酬數字目前沒有參考價值；⛔ 不影響排程與交易訊號） |
| 分類 | Python／回測 |
| 建立日期 | 2026-11-18 |
| 來源 | I-135（2026-11-19 已收斂）計畫書 review 的另案裁決（使用者 2026-11-18）：固定 1 股屬於部位大小設計，與報酬口徑一起規劃；`pnl_pct` 的口徑統一併入本筆，⛔ 不另立 |

#### 內容

* **固定 1 股**：`breakout_v1` 用 `self.buy()`／`self.sell()` 沒有帶數量，backtrader 預設的 sizer 是固定 1 股，所以總報酬率與每筆損益都非常小。要決定部位大小的規則（例如全額投入、固定比例、固定金額），以及跟 modular 路徑（目前全額投入）是否一致。
* **`pnl_pct` 的口徑**：modular 是「淨損益 ÷ 進場時該標的的 equity」，backtrader（I-135 之後）是「淨損益 ÷ 未四捨五入的進場成交金額」。modular 全額投入時兩者分母相同；部位大小改了之後就可能不同，口徑要一起定。
* 會影響 `backtest_results` 的總表與 `backtest_trades` 的數字；費用模型已由 I-136 修正（2026-11-19 上版；新舊界線見 `database-schema.md` 的 `backtest_trades`），之後的部位大小改動也要一起看費用。
* **費用的細節規則**（I-136 的裁決 D1 留到這裡；I-136 已於 2026-11-19 收斂，現況見 `database-schema.md` 的 `backtest_trades`）：I-136 把 backtrader 的費用改成「設定費率的模擬模型」（config 的比例費率、賣出課稅），⛔ 沒有最低手續費、⛔ 不取整數、⛔ 沒有商品別稅率（ETF、當沖等）。部位大小決定之後再一起評估：每筆最低手續費⛔ 不是所有券商的通用規則（券商可以自訂），固定 1 股時最低費用會讓費用比例失真。

### T-082：repo 的 compose 範本與 live 的結構差異同步（DB 憑證、資源限制、log 路徑、networks）

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃（改的是部署範本：實作前先在 `docs/plans/` 寫計畫書） |
| 優先度 | 低 |
| 分類 | 部署範本／live 維運 |
| 建立日期 | 2026-11-16 |
| 來源 | I-132（2026-11-19 已收斂）的 D1：範本只同步 backend 的應用設定（`env_file`、`.env.example`、`deploy.sh`），主機專屬的結構另立 |

#### 現況

* repo 的 `docker-compose.yml` 的 DB 憑證寫死 dev 的 `trading:trading`（backend、python-worker、python-server 三處）；live 用 `trading-go.env`（`format: raw`）的 `env_file`。
* live 三個服務都有資源限制，範本⛔ 沒有。
* live 的 log 掛絕對路徑，範本是 `./logs/…`（相對於 project directory，也就是 build 目錄）。
* python 兩個服務的設定也還是寫在 `environment:`。

#### 待規劃

* 哪些結構要進範本、用什麼形式佔位（⛔ 不把主機的絕對路徑直接提交成範本；照 `env_file` 的慣例寫 `/path/to/…`）。
* DB 憑證進範本之後，設定契約的公開範例值清單與 `scripts/check-config-examples.py` 要跟著更新。

### T-079：`backend/scripts/test.sh` 的 `go test` 預設關掉內建 vet（`-vet=off`）

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃（改的是驗證流程：實作前先在 `docs/plans/` 寫計畫書） |
| 優先度 | 低 |
| 分類 | Scripts／Go 測試 |
| 建立日期 | 2026-11-03 |
| 來源 | 2026-11-03 重現 `vet: signal: killed`（T-071 收斂時跑 Go 測試看到的）：查出被砍的是 go test 的內建 vet；使用者決定立 todo |

#### 現況

* 腳本依序跑 `go vet $PKGS` → `go test $TEST_FLAGS $PKGS` → `go build ./cmd/...`（`set -e`）。`go test` 開跑前會**自己再做一輪 vet**（`go vet` 的子集），同樣會分析 `modernc.org/sqlite/lib`。
* Claude 在跑時 mem-guard 只給得到 450～560m，那輪內建 vet 會被 OOM 砍：每個套件都 `ok`、最後一行單獨的 `FAIL`、rc＝1、build ⛔ 沒有跑。實測（2026-11-03）：`MEM=450m` 對 `./internal/joberr/...` 是 rc＝1；同條件加 `TEST_FLAGS=-vet=off` 是 rc＝0、⛔ 沒有 killed。
* 這是 fail-closed，但會讓「測試其實都過了」的 run 變紅、判讀容易誤會（判讀方式見 `development-workflow.md` 的 Go 記憶體那段）。

#### 待規劃

* `go test` 預設帶 `-vet=off`（前面的 `go vet` 已經涵蓋），使用者自己的 `TEST_FLAGS` 仍可覆寫。
* ⚠️ **先查清楚 `go vet` 步驟自己被砍時的結束碼**（2026-11-03 它的分析結果有快取、⛔ 沒有實測）：若會回 0，關掉內建 vet 之後就⛔ 沒有任何一步擋得下「vet 沒跑完」——那才是 fail-open，要另外加防線（例如輸出出現 `signal: killed` 就判失敗）。
* ⚠️ `RACE=1` 只跑 `go test -race`，它的內建 vet 是那條路**唯一的** vet——改的時候要分開考慮，⛔ 不能一起關掉。
* 文件：`development-workflow.md` 那段判讀改成實作後的現況。

### T-076：`pre_market`、`intraday`、`daily_close` 的排程時間改成可設定（live 由 scripts 目錄的 `.env` 帶入）

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃（原「要做的事」⑤——晚間兩輪的 repo 預設對齊 live，含 2026-11-03 併入的原 T-075 範圍 B——2026-12-02 改由 T-093 一起做，T-093 已於 2026-12-07 收斂，⑤ 已移除，本筆只剩 ①～④。⚠️ 要改 backend 程式與設定接線，**必須 build 新 image**，部署另依新計畫書，⛔ 不沿用「同一個 image 只重建 backend」（`development-workflow.md`「只改 live 的環境變數」）；實作前先在 `docs/plans/` 寫計畫書。⚠️ I-123～I-126 的 5 個交易日觀察（2026-11-03 起）完成、判讀確認之前⛔ 不部署——預估到 2026-11-09（11-07、11-08 是週末），遇休市往後延，以 [TWSE 開休市表](https://www.twse.com.tw/holidaySchedule/holidaySchedule?response=html) 為準。原本的前提「I-074 ⑩ 的晉升結果 commit 之後」已滿足（I-074 於 2026-10-29 收斂）） |
| 優先度 | 低 |
| 分類 | 排程／live 維運 |
| 建立日期 | 2026-10-28 |
| 來源 | 使用者要求（2026-10-28）：想把 15:00～17:00 的批次延後、讓 I-074 ⑩ 提前開跑時，發現 `daily_close` 的時間寫死、⛔ 不能用 env 調整；使用者裁決範圍連 `pre_market`、`intraday` 一起 |
| 現況 | `backend/internal/scheduler/scheduler.go` 的 `Start()` 直接寫死三個 cron：`pre_market` `50 8 * * 1-5`、`intraday` `*/5 9-13 * * 1-5`、`daily_close` `0 15 * * 1-5`（`sr_zone_verify` 在 `RunDailyClose` 尾端執行，跟著 `daily_close` 走）。⛔ 沒有設定鍵、⛔ 沒有環境變數；這三個的 `AddFunc` 錯誤也⛔ 沒有檢查（可設定的工作註冊失敗時會記 `cron register failed`）。白天的批次只有這三個⛔ 不能用 env 調整 |
| 要做的事 | ① 三個各加設定鍵與環境變數，預設維持現值；② 註冊改成檢查錯誤、失敗時記 `cron register failed`（值改由設定提供之後可能是錯的，與其他工作一致）；③ repo 的 `.env.example` 加鍵（I-132 之後⛔ 不再是 compose 加鍵、`deploy.sh` 加 export），live 的 scripts 目錄 `.env` 同步；④ 文件（`development-workflow.md` 的 live 批次表、`architecture.md` 的排程表）寫明可設定與先後限制。**首次部署只加設定能力、三個時間維持原值**；真的要延後白天批次，另列項目寫明目標時間與資料完成條件（review 建議，2026-10-28） |
| 驗收（正式計畫要含） | ① 註冊失敗⛔ 不能標成已註冊：`markRegistered` 只放在成功分支；`daily_close` 註冊失敗時，`sr_zone_verify` 也⛔ 不能標成已註冊（它目前跟著 `daily_close` 一起標）；② 設定與狀態的測試：預設值、YAML／env 覆寫、錯誤的 cron、盤中的市場時間守衛、改頻率之後的 stale 判定（例如盤中改成每 15 分鐘就會碰到目前 10 分鐘的門檻） |
| 要注意 | `daily_close` 的 15:00 是刻意的緩衝（程式註解：14:00 曾拉到 count=0、`job_runs` 仍顯示 success）→ 預設⛔ 不提前。下游兩個排程的先後原因⛔ 不一樣：`evaluation_universe_sync`（平日 19:30，T-093）自己會抓評估池的日 K（往前回補 `EVALUATION_UNIVERSE_DAYS` 天），排在後面主要是減少重複抓取與資源競爭；`sr_analysis`（平日 20:30，T-093）真正需要的是**當日日 K 已入庫**（否則該檔以「最新 K 棒不是今天」跳過），只把 cron 設得較晚⛔ 不保證資料已完成——延後或調整時要以資料完成條件為準、⛔ 不能只靠時間差；`intraday` 另有 `IsMarketOpen` 守衛（13:30 收盤），只改 cron ⛔ 不會延長盤中；`/scheduler/status` 的 stale 門檻寫死在 `backend/internal/api/handler/scheduler.go`（`pre_market`、`daily_close` 26 小時，`intraday` 10 分鐘），改時間或間隔要一併檢查 |

### T-002：SR Zone 機率模型自動化回測 pipeline

| 欄位 | 內容 |
|---|---|
| 狀態 | 規劃中 |
| 優先度 | 中 |
| 分類 | Python / SR Zone / 模型驗證 |
| 建立日期 | 2026-07-07 |
| 來源 | `docs/sr-zone-scoring.md` 已知限制 |
| P0 狀態 | 已實作（calibration bins 已於 2026-08-04 補齊；2026-08-05 review 通過） |
| P1 狀態 | 部分已實作（decision replay、DB 落地、API 與 UI 手動入口已完成） |
| P2 狀態 | 部分已實作（機制完整且預設關閉；正式啟用另有前置條件，見下方 review） |

目前只有 `train.py` 手動訓練 + train job metrics（time-split holdout、校準、
dataset diagnostics），沒有「模型上線後過去一段時間的訊號實際表現如何」的
自動化驗證。這項應先做成 SR Zone 專用 evaluation pipeline，不直接套用一般
`backtest/modular` 的交易策略回測；原因是 SR Zone 需要同時驗證 probability、
zone outcome、event lifecycle、daily confirmation 與 final entry state 的語意表現。

實作計畫：

- **P0：Python evaluation runner**（已實作，2026-08-05 review 通過）
  - 新增 `backtest.modular.sr_scoring.evaluation`。
  - 輸入 symbols、timeframe、limit / date range、model path、builder config。
  - 對每檔股票做 walk-forward evaluation：每個時間點只能用當下以前的 OHLCV
    建 zone、算 probability / score / decision，再用未來 N 根 K 棒產生 label。
  - 第一版輸出 JSON report，不先接 UI 或排程。
- **P0：核心驗證指標**（已實作，2026-08-05 review 通過）
  - 模型層：hold / break AUC、Brier score、log loss、calibration bins（2026-08-04 補齊，
    schema `sr_evaluation_calibration_v1`）。
  - Zone 層：support hold rate、resistance rejection rate、breakout continuation rate。
  - Decision 層：`WAIT_CONFIRMATION`、`PROBE_ENTRY`、`ENTRY_ALLOWED` 的後續勝率、
    失效率、平均報酬與 RR 分布。
  - Daily confirmation：納入隔日 / 兩日確認成效統計（已完成，現況見
    [`sr-zone-scoring.md`](./sr-zone-scoring.md)）。
- **P1：結果落 DB**（已實作起步，方向已 review；續作項目見下方剩餘工作）
  - 優先寫入既有 `stock_sr_regression_results.metrics_json`。
  - `run_id` 使用 `sr_eval_yyyymmddhhmmss`，並記錄 `model_config_hash`、
    `pipeline_version`、dataset range 與 split method。
  - 暫不新增拆欄 schema；等 report 指標穩定後再評估是否正規化。
- **P1：CLI / API**（CLI、evaluate trigger API 與 regression result list API 已實作起步）
  - 先提供 CLI：`python -m backtest.modular.sr_scoring.evaluation ...`。
  - Go API 已新增 `GET /sr-zones/regression-results` 讀取
    `stock_sr_regression_results`，支援 `limit` 與 `schema_version` 篩選。
  - Go API 已新增 `POST /sr-zones/evaluate`，轉呼叫 Python
    `POST /sr-scoring/evaluate`，可手動觸發 evaluation 或 decision replay；`write_db=true`
    時由 Python 寫入 `stock_sr_regression_results`。
- **P2：排程與模型治理**（部分已實作，方向已 review；續作項目見下方剩餘工作）
  - 已先提供可設定的 daily / weekly cron 入口，預設關閉；待 report schema review 後再決定正式啟用策略。
  - production analysis 已接入同模型最新 regression governance gate；若 evaluation
    未通過門檻，會標記模型 degraded / unreliable，並保守限制 entry gate。

驗證與風險：

- 必須避免 lookahead bias；builder、feature、decision 都只能吃當下以前資料。
- 第一版不要做交易資金模擬，先驗證訊號分類與後續 outcome，避免把 sizing /
  portfolio policy 的問題混進模型品質判斷。
- T-003 的 ATR 參數調整應依賴本項 evaluation 結果，不應單獨憑主觀調常數。

P0 已實作範圍：

- `evaluation.py` 提供 CLI / JSON report 與 `run_evaluation()`。
- 目前 report 已包含 dataset summary、zone outcome、model availability、hold/break
  AUC / Brier score / log loss 與 calibration bins（模型存在時）。
- DB 落地已支援寫入 `stock_sr_regression_results`；decision replay 分層統計已起步，
  Go evaluate background job API、result list API、前端手動入口與 scheduler 排程入口已實作。

P1 已實作範圍：

- CLI / `run_evaluation()` report 已包含 `run_id`、`pipeline_version`、`split_method`、
  `model_config_hash`。
- CLI 支援 `--write-db`、`--run-id`、`--pipeline-version`、`--passed`。
- `write_evaluation_result()` 將完整 report 存入 `metrics_json`，並投影 hold/break
  AUC / Brier score 到既有欄位。
- `write_evaluation_result()` 也可寫入 `sr_zone_decision_replay_p0` report；此類 report
  會完整存入 `metrics_json`，hold/break scalar 欄位維持 null。CLI
  `--decision-replay --write-db` 已允許；`--sweep --write-db` 仍禁止。
- Decision / daily confirmation / final entry 成效統計不能從 dataset label 假推；目前已
  改走 historical decision replay，逐日用「當下以前」OHLCV 重建 zone score 與
  decision summary，再把 decision fields 對齊未來 N 根 outcome。
- model path 可載入時，decision replay report 已輸出 `model_metadata`、
  `model_version`、`model_config_hash`、`model_trained_at`，並產生每個 symbol 的
  `replay_plan`（candidate bars、start/end as-of、min history、forward bars）。
- decision replay 已能產生 historical outcome rows：每列包含 `symbol`、`timeframe`、
  `as_of`、`current_price`、`forward_bars`、`forward_return`，並以
  `--replay-max-rows` 限制輸出量。
- replay rows 已補上後續 `build_decision_summary()` 需要的 candle context：
  `candle_open`、`candle_high`、`candle_low`、`candle_close`、
  `previous_candle_close`。同時新增 `zone_score_available`、`zone_score_error`、
  `decision_error`、`zone_score_fields_available` 與
  `outcome_summary.rows_with_zone_score / rows_with_decision_fields`，讓後續接
  historical ZoneScore 時可以清楚辨識目前可用層級。
- model path 可載入時，decision replay rows 已會用歷史 as-of slice 建立 zone、
  透過既有 `score_zone()` 產生 historical ZoneScore 摘要，並填入
  `zone_score_available`、`zone_count`、`primary_zone`、`zone_score_error`。
  report 的 `zone_score_fields_available` 與
  `outcome_summary.zone_score_error_counts` 會反映 ZoneScore replay 是否可用。
- replay rows 已補上 `build_decision_summary()` 所需的 global/chip context 起步：
  `global_trend`、`global_volatility`、`global_metrics` 與 `chip_summary`。
  `run_decision_replay(chip_scores_by_symbol=...)` 可依 as-of 日期取
  `trade_date <= as_of` 的最新 chip row，並重用 production `_build_chip_summary()` 格式；
  找不到資料時才以 `chip_summary.missing=true` 表示缺資料。
  `outcome_summary.rows_with_global_context / rows_with_chip_context`、
  `rows_with_non_missing_chip`、`chip_missing_rows` 用於追蹤前置 context 是否齊備。
- model、historical ZoneScore 與 global context 可用時，decision replay 已開始呼叫
  `build_decision_summary()`，並填入 `market_bias`、`daily_confirmation_state`、
  `final_entry_state`、`rr_context`、`decision_error`。report 會輸出
  `decision_replay_available`、`decision_fields_available`、
  `outcome_summary.rows_with_decision_fields`、`decision_error_counts`、
  `final_entry_state_counts`、`daily_confirmation_state_counts`。
- decision replay outcome summary 已新增 `by_final_entry_state`、
  `by_daily_confirmation_state`、`by_market_bias` 分層，每組輸出 rows、
  `average_forward_return`、`positive_forward_return_rate`、
  `negative_forward_return_rate`。
- decision replay row 已新增 `daily_confirmation_outcome`、`next_close_return`、
  `two_bar_close_return`，以 primary zone 角色做隔日 / 兩日確認結果標記：
  支撐 `SUPPORT_HELD` / `SUPPORT_BROKEN`、壓力
  `RESISTANCE_REJECTED` / `RESISTANCE_BROKEN`、兩日
  `SUPPORT_CONFIRMED` / `SUPPORT_FAILED` /
  `RESISTANCE_BREAKOUT_CONTINUATION` 等。
- decision replay outcome summary 已新增 `daily_confirmation_summary`，彙總支撐隔日守住率、
  支撐兩日確認率、壓力隔日壓回率、壓力突破率、壓力兩日突破延續率、隔日 /
  兩日平均報酬與依 `daily_confirmation_state`、`primary_role` 分層的 outcome counts。
- `daily_confirmation_summary` 已新增量能 / 事件 / RR gate 分層，包含
  `by_volume_context`、`by_event_sequence`、`by_market_event_types`、
  `by_event_market_state`、`by_rr_gate`、`by_rr_gate_reason_code`、`by_rr_bucket`，
  每組都輸出 counts、returns 與 failure distribution。
- `daily_confirmation_summary.failure_distribution` 已新增第一版失敗分布：
  `SUPPORT_CONFIRMATION_FAILED`、`SUPPORT_CONFIRMATION_OK`、
  `RESISTANCE_BREAKOUT_CONTINUED`、`RESISTANCE_REJECTION_OK`、
  `RESISTANCE_REJECTION_FAILED`、`RESISTANCE_UNRESOLVED` 等。
- decision replay outcome summary 已新增保守 `rr_summary`，只抽取穩定欄位
  `entry_rr`、`position_rr`、`entry_rr_source`、`position_rr_source`，輸出 count /
  average / median / source counts。RR bucket 與完整 distribution 尚未納入，避免過早
  固定 `rr_context` 統計 schema。
- decision replay 已依 symbol carry-forward previous event states，下一列會把上一列
  `event_state_summary.states` 傳入 `build_decision_summary(previous_event_states=...)`。
  report 會輸出 `event_lifecycle_replay_available`、
  `outcome_summary.rows_with_event_lifecycle` 與每列的 `event_state_count`、
  `active_event_count`、`resolved_event_count`、`expired_event_count`。
- `run_decision_replay(model_governance_by_symbol=...)` 可依 as-of 日期取
  `as_of` / `trade_date` / `created_at <= replay as_of` 的最新 governance snapshot，
  並傳入 `build_decision_summary(model_governance=...)`。row 會輸出
  `model_governance_available`、`model_governance_source_time`、
  `model_governance`；summary 會輸出 `rows_with_model_governance` 與
  `model_governance_missing_rows`。
- decision replay report 已新增 `governance_evaluation`
  (`sr_decision_replay_governance_evaluation_v1`)，依 replay rows、decision field
  coverage、error rate、model governance coverage、event lifecycle coverage 與
  `PROBE_ALLOWED` / `ENTRY_ALLOWED` 後續 outcome，輸出 `HEALTHY` / `DEGRADED` /
  `UNRELIABLE`、`passed`、`strict_passed`、`confidence_gate.allow_entry`、
  `max_entry_state` 與 reason codes。
- `write_evaluation_result()` 在呼叫端未指定 `passed` 時，會自動使用
  `governance_evaluation.passed` 投影到 `stock_sr_regression_results.passed`；
  手動指定 `passed=true/false` 時仍以呼叫端為準。
- migration `056_add_sr_regression_result_summary_columns` 已新增
  `schema_version`、`result_rows`、`source_count`、`governance_health_state`、
  `governance_strict_passed`，讓 regression result list 不必每次解析完整
  `metrics_json` 才能篩選/顯示 replay 治理狀態。
- Go repo 與 Python `write_evaluation_result()` 都會從 report 自動投影上述 summary
  欄位；API JSON 仍維持 `rows` / `sources` 命名，DB 欄位使用
  `result_rows` / `source_count` 以避開 SQL 保留字風險。
- CLI `--decision-replay` 已支援 `--chip-json` 與 `--model-governance-json`，
  JSON 可為 `{ "2330": [rows] }` 或 `[rows]`。傳單一 list 時會轉成 `__default__` key，
  語意是「這份 context 套用到所有 symbol」；per-symbol object 則嚴格比對，不會跨股票挪用
  （現況見 [`sr-zone-scoring.md`](./sr-zone-scoring.md) 的「Replay context 的股票比對規則」）。
- Go `POST /sr-zones/evaluate` 在 decision replay 模式下已會自動從 DB 補 historical
  chip context 與 model governance context；手動 request 若已提供
  `chip_scores_by_symbol` / `model_governance_by_symbol` 則保留呼叫端內容不覆蓋。
- Python CLI `--decision-replay --symbols` 在未提供 JSON context 時，已會自動從 DB 載入
  `chip_scores` 與 `stock_sr_model_governance` 歷史 context；`--chip-json` /
  `--model-governance-json` 仍可覆蓋來源。
- migration `055_create_sr_evaluation_jobs` 已新增 `sr_evaluation_jobs`，用來追蹤
  evaluation / decision replay 的 pending/running/done/failed 狀態與完成 report。
- `POST /sr-zones/evaluate` 已改為建立背景 job；前端可用
  `GET /sr-zones/evaluation-jobs/:job_id` 輪詢狀態，完成後從 job.report 顯示摘要。
- 前端 SR Zone 頁面已新增手動 evaluation / decision replay 控制、active job 狀態、
  最近 evaluation jobs 與最近 regression results 表格。
- backend 已新增 `sr_evaluation` config、scheduler cron 註冊與
  `POST /scheduler/sr-evaluation/run` 手動觸發；自動排程預設關閉，開啟後 symbols 空陣列
  會使用 watchlist，並共用 Go API 的 historical chip / model governance DB context 注入。
- 前端排程監控頁已新增 `sr_evaluation` job 狀態與手動執行按鈕。
- production analysis 已會讀取同一 `model_config_hash` 最新
  `sr_zone_decision_replay_p0` regression governance gate，並合併進
  `probability_context.health` / `decision.model_governance`。若最近 replay 為
  `UNRELIABLE`，正式 entry gate 會保守阻擋；若為 `DEGRADED`，最多限制到小量 /
  觀察。查無同模型 replay 或 DB 尚未有 summary 欄位時，分析維持原本模型治理邏輯。

#### T-002 P1 / P2 實作狀況 review（2026-08-04）

逐項對照計畫文字與實際程式碼（不只看自述）的結果：

**P1 — 與自述相符，DB 落地鏈路完整**。`write_evaluation_result()` 確實寫入 `run_id` /
`model_config_hash` / `pipeline_version` / `split_method` 與 056 的五個 summary 欄位；CLI 四個
旗標齊全；decision replay report 的 hold/break scalar 維持 null；Go list API 的
`schema_version` 篩選同時比對欄位與 `metrics_json->>'schema_version'`；背景 job 與前端輪詢都在。

**P0 遺留缺口：calibration bins 從未實作**。P0「核心驗證指標」明列「hold / break AUC、Brier
score、log loss、**calibration bins**」，但 `evaluation.py` 內沒有任何 calibration 相關程式碼，
`model_metrics` 只有 `rows` / `positive_rows` / `auc` / `brier_score` / `log_loss`。原本表頭把
P0 標成「已實作」與 P0 條列的「部分已實作」互相矛盾，已更正表頭。RR 分布只有保守版
（count / average / median / source counts），這點原本就有記錄。

**P2 — 機制完整可運作，但正式啟用有一個未寫下的前置條件**。治理鏈路端到端追過是通的
（Python 寫 `governance_health_state` → `fetch_latest_sr_regression_governance` 以
`governance_health_state <> ''` 篩選 → `_merge_regression_governance_gate` 合併；非 replay 的
evaluation report 不產生 governance verdict，因此不會被誤選中）。

當時的判斷是「預設 `replay_max_rows: 200` 搭配 watchlist（50～200 檔）時，股票覆蓋率必然遠低於
`MIN_REPLAY_SYMBOL_COVERAGE = 0.9`，每次排程都會產出 `DEGRADED`」。

**2026-08-06 更正：這個前提是錯的。** 那個「50～200 檔」是 Scanner Scope（原在 CLAUDE.md，2026-10-27 起在 `architecture.md`「系統定位」）
**Phase 1 規劃值**，不是現況。查 live DB 的實際數字：

| 項目 | 當時假設 | 實際 |
|---|---|---|
| `watchlists` 表 | 50～200 檔 | **11 檔** |
| 有 1d candles 的標的 | — | **11 檔**（與 watchlist 完全相同） |
| `replay_max_rows: 200` 攤到每檔 | ~1～4 列 | **~18 列** |

11 檔要達到 0.9 覆蓋率只需 10 檔產得出 rows，`MIN_GOVERNANCE_REPLAY_ROWS = 30` 也遠低於 200。
所以**現行預設很可能本來就夠用**，「必然 DEGRADED」的結論不成立。這一項因此從「需要重新設計
搭配」降級為「實跑一次 decision replay，看 `replay_coverage` 的實際數字再確認」——成本低很多。

**P1/P2 剩餘工作**：

1. 實跑一次 decision replay，用 `replay_coverage` 的實際數字確認現行 `replay_max_rows: 200`
   ＋ `symbols: []`（＝11 檔 watchlist）是否已足夠，並把結論寫進設定說明。
   （原本寫的是「需要重新設計搭配」，見上方 2026-08-06 的更正。）
2. RR 分布由保守版擴充為 bucket / distribution（原計畫的 Decision 層指標）。
3. **時間外驗證**（2026-11-10 承接 I-129 跑測分析 review 的 R1）：見下方「時間外驗證」。

#### 時間外驗證（承接 I-129 跑測分析 review 的 R1，P1；2026-11-10 依使用者裁決併入本項；review 原文見 `git show c749964:docs/plans/i129-replay-measurement-review.md`）

**問題**：decision replay 每個時間點只用當下以前的 OHLCV 建 zone、算 decision，但**模型本身**沒有 as-of 限制。
bundle replay（`_replay_from_bundle()`）只載入一次封存的模型，再用同一個模型回看全部候選列；
I-129 的凍結 bundle `b1_20260901_1d_74350966_5d7ecb10` 裡的模型訓練時間是 `2026-08-11T08:29:12.197567+00:00`（v4 模型），
而試單版新放行組的 38 個訊號日期是 2021-03-12 ～ 2026-07-03（台北），**全部早於訓練日**。

* 同一個模型、同一個 bundle 適合隔離「程式改了什麼」，但⛔ 沒有證明歷史當時拿得到的模型也會給出相同結果，也⛔ 沒有證明這些訊號不在訓練資料裡。
* 訓練日期本身⛔ 不能證明每一列都進過訓練集，所以結論是「缺少時間外／當時可得性的證據」，⛔ 不直接斷言 38 列都是訓練樣本洩漏。
* **只靠現有 OHLCV 的 as-of 限制完成不了這一項**：那只擋住特徵的未來資料，擋不住模型的。

**完成條件**：

* 核對並記錄實際的訓練資料範圍、標籤的觀察截止時間與模型可用日期；⛔ 不能只記 model hash 與訓練時間。
* 用模型與策略固定之後才產生的保留資料驗證，或做逐期驗證（每一期只用此前的資料訓練）。前瞻標籤跨過切分邊界的列要排除。
* 已經反覆參與規則調整的 bundle（含上面那份）定位成開發／回歸比較資料，⛔ 不再當成沒碰過的最終驗證集。
* 驗證資料要有可引用的版本（資料範圍、模型與切分方式），讓 I-130 的新版放行判準綁定；⛔ 不能事後換資料重判。
* 方法參考 [scikit-learn TimeSeriesSplit](https://scikit-learn.org/stable/modules/generated/sklearn.model_selection.TimeSeriesSplit.html)
  的時間順序切分與 `gap`；本專案還要處理不等間隔的訊號與前瞻標籤重疊，⛔ 不能只套用這個類別就算完成。

**與其他條目的關係**：

* 這一項與 `issue.md` I-130（成交歸因與量測口徑）都完成，而且 I-130 的新版放行判準已經事前裁決之後，才能依新版判準判定。
  舊判準的 `PASS` 只當回歸比較。門檻見 `sr-zone-scoring.md`「進場許可的 RR 判斷看 execution gate」。**移交⛔ 不代表可以恢復試單。**
* T-080 拿這一項的成果裁決策略參數。

（P0 遺留的 calibration bins 已於 2026-08-04 補齊、2026-08-05 review 通過，現況規格見
[`sr-zone-scoring.md`](./sr-zone-scoring.md) 的「Calibration bins」。）

#### T-002 / T-003 ＋ daily confirmation review 結論（2026-07-27 初審、2026-08-04 複審）

兩輪 review 都確認**方向正確、關鍵風險處理妥當**：無 lookahead bias、production governance
gate 只趨保守且安全降級、T-003 預設未變（`adaptive_zone_builders_enabled: false`）、排程預設
關閉（`sr_evaluation.enabled: false`）。這些性質的現況說明已歸檔到
[`sr-zone-scoring.md`](./sr-zone-scoring.md)（as-of 邊界、取樣規則、context 比對規則、
governance gate、evaluation 排程），並由 `tests/test_pipeline.py` 與 `scheduler_test.go` 鎖住。

2026-08-04 複審另外找出 9 筆問題（含一筆會讓 replay 只驗到第一檔股票的高嚴重度取樣缺陷、
一筆 MySQL 保留字），皆已修復並歸檔；review 通過後已從 `issue.md` 收斂（I-040 亦於 2026-08-18 內嵌至
`sr-zone-scoring.md` 後移除），僅留
（刻意保留的已知限制）。2026-08-05 review 通過後，I-049（context row 缺 `trade_date` 會拋
`KeyError`）也已收斂——現況行為記在 [`sr-zone-scoring.md`](./sr-zone-scoring.md) 的
「Replay context 的股票比對規則」。

F1（scheduler 測試）與 F2（前端元件互動測試）已完成並通過 review，條目已收斂。剩餘：

- **F3（低，optional，未處理）**：`evaluation.py` 單檔已超過 1900 行（replay / daily-confirmation /
  sweep / governance report 全擠一起），後續可拆模組（replay / outcomes / sweep / reporting）
  以利維護。屬大型重構，需另出計畫書。

狀態不動（T-002/T-003 P1/P2 仍「部分已實作」、daily confirmation 當時「已實作起步」，
後續已全部完成並收斂）；剩餘 P1/P2 續作與 F3
完成後再整體收斂歸檔。

---

### T-003：ATR zone 寬度乘數依個股特性調校

| 欄位 | 內容 |
|---|---|
| 狀態 | 進行中（P0/P1 已實作；門檻重定 2026-08-17 完成；P2 sweep 待跑） |
| 優先度 | 中 |
| 分類 | Python / SR Zone / Zone Builder |
| 建立日期 | 2026-07-07 |
| 來源 | `docs/sr-zone-scoring.md` 已知限制 |
| P0 狀態 | 已實作（2026-08-05 review 通過） |
| P1 狀態 | 已實作（2026-08-05 review 通過；計畫列的五個比較面向全數覆蓋） |
| P2 狀態 | **卡前置**（⚠️ **2026-09-17 更新**：`issue.md` I-107 的 canonical formula **已裁決為 Wilder ATR(14)**，所以「等裁決」那一段⛔ 不再適用；現在卡的是**遷移**——重測 P33/P67 → 升 `universe_version` → 更新 provenance／`bucket_edge_*`／`bucket_hint`，而那被 I-075 的回補擋住。見下方「P2 的分組基準與執行順序」）。機制完整、預設關閉；原本擱置的兩個阻礙（標的池、bucket 門檻）確實已解除，但**分組基準的遷移尚未完成**，現在跑只能當探索性 dry run |

`atr_width_multiplier`、`max_merge_width_multiple` 目前是全域固定預設值，
沒有依個股的波動特性（例如高波動的中小型股 vs 低波動的權值股）系統化調整。

實作計畫：

- **P0：抽出 builder config factory**（已實作，2026-08-05 review 通過）
  - 新增 `ZoneBuilderConfig` / `build_zone_builders(config)` 類型的集中入口。
  - `train.py`、`scoring.py` 與 T-002 evaluation runner 都改用同一個 factory。
  - 第一版保留目前預設：`atr_width_multiplier=1.5`、
    `max_merge_width_multiple=2.0`，只先移除硬編碼分散。
- **P1：個股波動 profile / bucket**（已實作起步，方向已 review；續作項目見下方剩餘工作）
  - 以歷史 OHLCV 計算 `ATR / close`、平均日內 range、價格級距、touch density。
  - 先分低波動 / 一般波動 / 高波動 bucket，不直接做 symbol-level override。
  - 每個 bucket 有一組候選 builder config。
- **P1：參數 sweep**（已實作，2026-08-05 review 通過）
  - 候選範圍先保守，例如 `atr_width_multiplier=1.0/1.25/1.5/1.75/2.0`、
    `max_merge_width_multiple=1.5/2.0/2.5`。
  - 用 T-002 evaluation 比較 touch 樣本量、hold/break calibration、
    `AT_ZONE` 比例、entry decision outcome 與 RR 分布。
- **P2：導入 bucket-based config**（部分已實作，方向已 review；續作項目見下方剩餘工作）
  - 低波動股票使用較窄 zone，高波動股票可放寬 zone，但仍限制 merge 避免過度糊成大區間。
  - 等 evaluation 樣本足夠後，才評估 symbol-level override。

相依性：

- P0 可先做，因為它只是抽參數入口。
- P1/P2 必須依賴 T-002 evaluation pipeline；沒有 evaluation 前不應直接調整正式預設值。

P0 已實作範圍：

- `zone_builder.py` 新增 `ZoneBuilderConfig` 與三個 builder 子 config。
- `build_zone_builders()` 集中建立 train/scoring/evaluation 使用的 builders。
- `train.py`、`scoring.py` 已改用 factory；正式預設值未調整。
- 尚未實作 symbol-level override 或正式預設導入。

P1 已實作範圍：

- `evaluation.py` CLI 已支援單次 evaluation 的 ATR builder 參數：
  `--atr-width-multiplier`、`--max-merge-width-multiple`、`--atr-lookback`、`--atr-period`。
- `run_builder_sweep()` / CLI `--sweep` 已支援保守 grid sweep：
  `--atr-width-grid`、`--max-merge-width-grid`，輸出每組候選的 zone outcome、
  model metrics、builder config 與 `best_by` 摘要。
- `run_evaluation()` 已輸出 `volatility_profiles`，包含 `atr_pct`、
  `average_range_pct`、`touch_density_per_100_bars` 與
  `LOW_VOLATILITY` / `NORMAL_VOLATILITY` / `HIGH_VOLATILITY` bucket。
- `zone_outcomes` 已新增 `by_volatility_bucket` 分層，sweep candidate 也會帶出同樣
  bucket outcome，供後續比較不同 ATR 參數在不同波動股票上的表現。
- `run_builder_sweep()` 已輸出 `recommended_configs_by_bucket`，依各 volatility bucket
  的 hold rate 與 average forward return 做保守排序；樣本不足時標記
  `insufficient_sample=true`，不硬給正式建議。
- sweep 目前只輸出 JSON，不寫入 `stock_sr_regression_results`；該資料表仍保留給單一
  evaluation/regression run。
- 這些參數只影響當次 evaluation，不改 train/scoring 正式預設。
- bucket recommendation 目前仍是 evaluation 參考輸出，不會改寫正式
  `build_zone_builders()` 預設；production scoring 只在明確開啟
  `SR_SCORING_ADAPTIVE_ZONE_BUILDERS_ENABLED` 時套用 bucket config。

P2 已實作範圍：

- `zone_builder.py` 新增 `volatility_bucket_from_profile()` 與
  `resolve_zone_builder_config_for_profile()`，把 LOW/NORMAL/HIGH volatility bucket
  對應到候選 ATR width / merge width config。
- `scoring.py` 新增個股 runtime profile helper，使用近 60 根 K 棒的 `ATR / close`
  與平均日內 range 作為 bucket 依據。
- `pipeline.py` 在未明確傳入 builders 時，會依
  `SR_SCORING_ADAPTIVE_ZONE_BUILDERS_ENABLED` 決定使用固定預設或 bucket config；
  目前 `python/config.yaml` 預設 `adaptive_zone_builders_enabled: false`，所以正式
  scoring 行為不會自動改變。
- analysis payload 新增 `zone_builder_runtime_config`，可檢查本次是否啟用 adaptive、
  使用哪個 bucket、實際套用的 builder config 與原因碼。
- 尚未完成：依 T-002 regression/sweep 結果決定是否預設啟用、調整 bucket 門檻、
  或加入 symbol-level override。

> 2026-07-27 review：P0（抽 config、預設未變）與 P2 adaptive flag（預設關閉、production scoring 不變）
> 方向確認無誤，見 T-002 的「review 結論」段落。

#### T-003 P1 / P2 實作狀況 review（2026-08-04 複審、2026-08-05 收斂）

已驗證完成：CLI 的 `--atr-width-multiplier` / `--max-merge-width-multiple` / `--atr-lookback` /
`--atr-period`；`--sweep` 與兩個 grid，且 `--sweep` 與 `--write-db`、`--decision-replay` 互斥；
`volatility_profiles`（`atr_pct` / `average_range_pct` / `touch_density_per_100_bars` + 三個
bucket）；`zone_outcomes.by_volatility_bucket`；`recommended_configs_by_bucket` 與
`insufficient_sample`。

2026-08-04 複審當下，P1 計畫列的五個比較面向只覆蓋 2/5：`run_builder_sweep()` 呼叫的是
`run_evaluation` 而非 `run_decision_replay`，candidate report 裡沒有 decision / RR 欄位；
calibration bins 從未實作；`AT_ZONE` 比例被判為量不到。**三個缺口都已於 2026-08-04 補齊、
2026-08-05 review 通過（python 319 passed），五個面向至此全數覆蓋。** 其中 `AT_ZONE` 的原
結論只對 evaluation dataset 成立（該處 `role` 由 approach direction 二選一決定），replay 路徑
的 `primary_zone.role` 是量得到的。現況規格見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)
的「Decision Replay 的 zone builder 參數」、「Calibration bins」與「參數 sweep 的 decision
層比較」三節。

**P2 的機制齊全，但決策依據還沒取樣**。`volatility_bucket_from_profile` /
`resolve_zone_builder_config_for_profile` / `scoring.py` runtime profile / `pipeline.py` flag
gate / `zone_builder_runtime_config` 都已驗證，預設關閉也確認過。P2 的出口條件是「等
evaluation 樣本足夠後才評估是否導入」——工具現在齊了，但**還沒實際跑過一次 sweep 取樣**。

#### P2 的結論（2026-08-06 實跑 sweep 後）

sweep 已於 2026-08-06 實際跑過（11 檔 watchlist、`--limit 1500`、grid 3×2 共 6 組，
完整數據與判讀見 [`sr-zone-scoring.md`](./sr-zone-scoring.md) 的
「2026-08-06 首次實跑 sweep 的結論」）。**結論與原本的預期相反：卡住 P2 的不是「還沒跑 sweep」，
是標的池太窄。**

| 發現 | 數字 |
|---|---|
| bucket 分佈 | HIGH **9 檔**／NORMAL 2 檔／LOW **0 檔** |
| zone 層候選差異 | 支撐守住全距 1.76pp、壓力壓回 0.73pp、突破 1.08pp；**四個指標選出四個不同贏家** |
| HIGH bucket 的建議 score 全距 | **0.0056**（前三名相差 0.0004）→ 在雜訊中排序 |
| NORMAL bucket | 全距 0.0244、偏好方向與 HIGH 相反，但**只有 2 檔**，無法歸因 |

**因此三件原本要靠 sweep 決定的事，現在的答案都是「資料不足以決定」**：

1. **bucket 門檻**：不調。LOW bucket 沒有任何標的，調門檻沒有資料可驗證。
2. **是否預設啟用 adaptive builder**：**維持關閉**。9/11 落在 HIGH 表示分組對現有標的池
   幾乎不分辨；HIGH 的候選差異又在雜訊內，啟用與否的預期差異接近零。
3. **symbol-level override**：更不用談，樣本比 bucket-level 還少。

**P2 要往前走，需要的是擴標的池**（更多 NORMAL / LOW 波動的標的），不是更密的參數網格或
更多次 sweep。在 11 檔、9 檔擠在 HIGH 的情況下，再跑幾次都會得到同樣的雜訊。
因此 P2 狀態改為**擱置**——機制完整、預設關閉是安全的現況，等標的池擴大後再重跑一次 sweep 即可。

#### 門檻重定：**已實作（2026-08-17）**，P2 的前置已解除

**「等標的池擴大後再重跑 sweep」這句話不夠——擴大之後才發現真正的阻礙是門檻本身。**
2026-08-17 已依裁決重定並實作完成，現況規格歸檔在
[`sr-zone-scoring.md`](./sr-zone-scoring.md)「Volatility bucket 門檻＝凍結的全市場分位數」。

| | LOW | NORMAL | HIGH |
|---|---|---|---|
| 舊絕對門檻 | `< 1.5%` | 1.5–3.5% | `> 3.5%` |
| **重定後（凍結分位數）** | **`< 4.6089927%`** | 4.609–6.278% | **`> 6.2781977%`** |
| 選池 131 檔的分佈 | 1 → **53** | 26 → **46** | 103 → **32** |

原本的問題是**選池怎麼挑都沒用**：用分位數選出三桶均衡的 universe，但同一批標的用
pipeline 的絕對門檻分類是 103 / 26 / 1，LOW 只剩一檔，`VOLATILITY_BUCKET_ATR_CONFIGS`
的 LOW 那組永遠不會被觸發——**與 2026-08-06 sweep 時 LOW 為 0 檔沒有實質差別**。

**實作時發現的關鍵不一致（原計畫沒預見）**：`volatility_bucket_from_profile` 的判定基準是
`max(atr_pct, average_range_pct)`，但 selection report 的分位數只用 `atr_pct`。
319 檔裡 **156 檔（49%）的 `average_range_pct` 比 `atr_pct` 大**，兩種基準會讓 131 檔中的
20 檔分到不同 bucket。**只換常數不換基準，重定完仍然對不上。**
已讓 report 新增 `bucket_basis()` 與 pipeline 同源，並用同基準重算切點。

**驗收**：定案 131 檔的 `selection_bucket`（分位數重算）與 `current_bucket`（絕對門檻）
**131/131 完全一致**。python 測試 499 passed。

**既有資料不重算**（本次裁決）：`stock_sr_zone_analyses` 在 2026-08-17 之前的列，其 bucket
語意是舊門檻。沿用 `database-schema.md`「股價還原」已立的原則——分析紀錄是「當時做了什麼判斷」，
不是快取。分界日與注意事項已寫進 `sr-zone-scoring.md`。

**邊界凍結一併完成**：新常數**就是**凍結的邊界，重新取分位數＝改這兩個常數並升
`universe_version`，是一次明確的版本動作而非每日漂移。`VOLATILITY_THRESHOLD_PROVENANCE`
記下量測條件（母體、基準、分位數、工具）供重現。

**P2 的下一步**（2026-09-10 改寫，原文的兩處敘述已訂正，見下方「P2 的分組基準與執行順序」）：
門檻本身不再是阻礙，但**分組基準已經漂了**，正式 sweep 要等 I-107。
判讀時仍要帶上下方「HIGH bucket 天生帶半導體業偏斜」這個前提。

⛔ **原文寫「三桶分別有 53 / 46 / 32 檔，都遠超 `MIN_BUCKET_RECOMMENDATION_ROWS`」，兩個地方都不對：**

1. **53 / 46 / 32 不會是 sweep 實際用的分組**——sweep 每次從 K 棒重算，不讀 `bucket_hint`。
   以 2026-09-09 的資料重算是 **79 / 37 / 18**。
2. **單位錯置**：`MIN_BUCKET_RECOMMENDATION_ROWS = 20` 比的是 `bucket_metrics["rows"]`，
   那是該桶的 **zone 觸碰列數**，不是檔數（`evaluation.py:635-660`）。拿檔數去比列數門檻
   證明不了樣本足夠。實務上列數通常遠大於檔數，所以結論**可能**仍成立，
   但**尚未實跑驗證**。

**不做的事（明確記下來，避免日後誤動）**：不因這次結果調整 `build_zone_builders()` 的預設值。
score 全距 0.0056 不足以支撐任何調整；`recommended_configs_by_bucket` 的
`insufficient_sample=false` **只代表該桶的 touch rows 達到程式門檻 20**
（`MIN_BUCKET_RECOMMENDATION_ROWS`），⛔ **既不代表 symbol 數量充足，也不保證候選之間
有可分辨的差異**——不要把這個機械門檻當成統計上的充分性。

##### P2 的分組基準與執行順序（2026-09-10 裁決，⚠️ **2026-09-17 因 I-107 定案而收斂**）

**問題**：sweep 的 volatility bucket 分組，是讀 `evaluation_universe.bucket_hint`（凍結值），
還是從 K 棒重算？

**答案：重算，而且 `bucket_hint` 在整個 Python 端從來沒有被讀過。** 呼叫鏈：

| # | 位置 | 做什麼 |
|---|---|---|
| 1 | `scripts/run-evaluation.sh:10,90` | `MODE=sweep` 只加 `--sweep`；**成員由呼叫端用 `--symbols` 明給**，腳本不查 `evaluation_universe` |
| 2 | `evaluation.py` 的 `run_builder_sweep()` | 每組 (width, max_merge) 候選各呼叫一次 `run_evaluation` |
| 3 | `evaluation.py:379` | `volatility_profiles = _volatility_profiles(sources, dataset)` |
| 4 | `evaluation.py:308-330` | `recent = df.tail(60)` → `_atr_pct(recent)` → `volatility_bucket_from_profile(...)`　←**當下 60 根重算，配凍結門檻常數** |
| 5 | `evaluation.py:396` | `"zone_outcomes": _zone_outcomes(dataset, volatility_profiles)` |
| 6 | `evaluation.py:256-263` | `profiled["volatility_bucket"] = symbol.map(...)` → `groupby` 分組 |
| 7 | `evaluation.py:582` | `_sweep_result_summary` 原封保留 `report["zone_outcomes"]` |
| 8 | `evaluation.py:624-628` | `_bucket_recommendations` 直接讀 `by_volatility_bucket` 的 key 當桶名 |

反證：全 `python/`（排除 tests）grep `bucket_hint` / `evaluation_universe`，
只有三處**註解**（`zone_builder.py:56,58`、`selection_report.py:647`），**沒有任何查詢**。
DB 那兩欄只有 Go 端與前端在用。

**因此分組會漂**（2026-09-09 資料實測）：

| | LOW | NORMAL | HIGH | 合計 |
|---|---|---|---|---|
| 本文件原本記載 | 53 | 46 | 32 | 131 |
| **該 134 檔清單對應的** DB `bucket_hint` | 52 | 49 | 33 | **134** |
| **該 134 檔清單今天重算的分桶** | **79** | **37** | **18** | **134** |

⛔ **後兩列都是「本次實測那 134 檔清單」的統計，不是 `evaluation_universe` 的原始統計**
（2026-09-10 review 訂正）。DB 是 **135 筆 `active`**；第 135 筆是 `2867`，它在
**不指定 symbols 的路徑**上不在母體內——那條路徑建立的是「仍上市的全市場母體」，
排除它是正確行為；⚠️ **問題在於沒有 cohort 對帳**（見 [`issue.md`](./issue.md) I-113），
所以沒有進入這張表。

⚠️ **因此「79/37/18」不是「sweep 一定會拿到的分組」**——sweep 的成員完全取決於
**本次明確傳入的 `--symbols`**。`evaluation.py` 的 `_load_db_sources()` 逐檔直接呼叫
`fetch_candles`，**不檢查 `is_listed`**；只要清單裡帶了 `2867`，它照樣會被載入並算出
profile（用停在 2026-08-18 的 K 棒）。上表描述的是「這次實測用的 134 檔清單」的結果。

漂移**與 I-107 的公式無關**，純粹是凍結門檻遇上市場波動整體下降。HIGH 從 32 掉到 18，
會讓「HIGH bucket 天生帶半導體業偏斜」那個前提更難處理。

##### ✅ 現行權威（2026-09-17 起）

⚠️ I-107 已裁決 **canonical formula ＝ Wilder ATR(14)**，因此下面 2026-09-10 的
(a)／(b)／(c) 與三條公式分支**不再是開放的正式裁決選項**；
⚠️ 其中 **(a) 仍可作探索性 dry run，但⛔ 不可晉升**。現行只有：

| 項目 | 現況 |
|---|---|
| **(a) 沿用現行 evaluation 行為** | ⚠️ **僅能探索、⛔ 不可晉升** |
| **(b) 先完成裁決再跑正式 sweep** | ✅ **正式流程固定走這條，配 Wilder ATR(14)** |
| **(c) 讓 sweep 改讀 `bucket_hint`** | ⛔ **已排除** |
| 重測門檻與升 `universe_version` | ✅ **必要動作，⛔ 不再另行裁決** |

執行順序見本節末的「執行順序」。

---

##### ⬇️ 以下至「執行順序」標題之前，均為**歷史裁決紀錄**（2026-09-10）——保留推理脈絡，⛔ 不是開放的正式裁決選項

**跑 T-003 P2 前先做兩個區分**：這一輪是「探索性取樣」還是「可作為 P2 裁決依據的正式
sweep」，以及 bucket 的**權威來源**要用哪一個。三個選項：

**(a) 沿用現行 evaluation 行為**——由當次 K 棒重算 volatility profile，再套用 v2 的凍結門檻。
以 2026-09-10 實測的那 **134 檔清單**為例，分佈是 LOW／NORMAL／HIGH ＝ **79／37／18**
（⚠️ 這個數字取決於本次傳入的 `--symbols`，見上方訂正）。

這可以先做探索性 sweep，但 ⚠️ **I-107 的公式雖已裁決（Wilder ATR(14)），
門檻遷移尚未完成，所以 (a) 仍⛔ 不應用來**：

* 關閉 P2；
* 調整正式 bucket config（`VOLATILITY_BUCKET_ATR_CONFIGS` 與 `build_zone_builders()` 的預設值）；
* 啟用 adaptive builder（`SR_SCORING_ADAPTIVE_ZONE_BUILDERS_ENABLED`）。

判讀時必須明列三件事：

1. **HIGH 只有 18 檔**，且仍有半導體產業偏斜（見下方「判讀前提」）。
2. `insufficient_sample=false` 看的是 **touch rows**（≥ 20），**不代表 symbol 數量充足**
   （`evaluation.py:624-660`）。
3. 三桶合計 **134**，而 universe 是 **135** 筆 `active`。缺的那一檔是 `2867`——
   **不是 inactive、不是載入失敗、也不是產不出 profile**，而是
   `stock_symbols.is_listed=false` 讓它在 `db.fetch_symbol_universe()`（`python/db.py:361-375`）
   就不在該母體內（⚠️ 那是正確行為，缺的是對帳證據），見 [`issue.md`](./issue.md) I-113。
   ⚠️ **那道濾網在「產生輸入清單」的路徑，不在 sweep 本身**——若這次的 `--symbols`
   明確帶了 135 檔，`2867` 會被載入，分桶合計就是 135 而不是 134。
   **跑前要先決定它的處置，並讓報告寫明本次實際傳入幾檔。**

**(b) 先完成 I-107 與門檻升版裁決，再用「裁決後的凍結門檻」跑正式 sweep**——
先裁決 canonical ATR formula，再以**相同公式、相同 bucket basis**
（`max(atr_pct, average_range_pct)`）量測當下合格股票母體的 P33/P67，
然後**另外**裁決要不要升版。

⚠️ **2026-09-17 更新：公式已裁決為 Wilder ATR(14)，(b) 因此塌縮成下表的 ①**——
**重測門檻＋升版是必要動作，⛔ 不再是選項**。下面兩段訂正保留為當時的推理紀錄：

⛔ ~~(b) 的重點不是「一定會重建門檻」，而是「先把裁決做完」~~（2026-09-10 review 訂正——
原本把 (b) 命名成「重建凍結門檻與 universe 版本」，會讓「維持 SMA14 且不升版」
這個合法結果看起來不屬於 (b)）。⚠️ **裁決後「維持 SMA14」已⛔ 不再是合法結果。**

⛔ **升版與否不是自由選項，取決於公式裁決的結果**（2026-09-10 第二輪 review 訂正——
前一版把兩者並列成「公式裁決後都能選」，那只在維持 SMA14 時成立）。
⚠️ **裁決走 ①，所以升版是必要的。**
**判準是「裁決後的 bucket authority 與 v2 門檻的 provenance 是否同源」**——
v2 的 `VOLATILITY_THRESHOLD_PROVENANCE` 記的基準是 **TR SMA(14)**：

| 公式裁決 | 重測門檻＋升版 | 說明 |
|---|---|---|
| **① 改用 Wilder ATR(14)** | **必要，不能選「不升版」** | v2 門檻的 provenance 仍是 SMA14，與新 authority 不同源。必須重測 P33/P67、更新 `VOLATILITY_THRESHOLD_PROVENANCE`、升 `universe_version`、同步 `bucket_edge_low/high` 與 `bucket_hint` |
| **② 維持 TR SMA(14)** | **另行裁決**——此時升版與不升版**才都是合法結果** | 與 v2 provenance 同源，所以重測不是必要動作；要不要因**母體漂移**升版是獨立決策。不升版就**明確接受當時的不均衡分桶**，並把理由與當下分佈寫進報告 |
| **③ 承認是兩個指標** | **先決定 bucket authority，再套上面兩條** | 若 authority 與 v2 provenance 同源（SMA14）→ 走 ②；不同源（Wilder）→ 走 ①。⛔ authority 沒定之前這一支無法執行 |

⚠️ **只有 ②-不升版 的執行形狀與 (a) 相同**——都是由 evaluation 重算 profile ＋ 套現行
v2 門檻。**差別在裁決狀態，不在機制**：(a) 是 I-107 未定案時的探索性取樣，
②-不升版 是**裁決已完成、且明確接受該分佈**。所以 (b) 的產出可以晉升，(a) 不行。
⛔ **①（Wilder）不存在「與 (a) 相同」的分支**——它一定會換掉門檻。

⚠️ **另一個限定不要省掉**：**P33/P67 只保證「量測母體」本身近似三等分。**
固定的 evaluation pool 是人工決策的子集，不是量測母體——它的分佈只能**預期較均衡**，
**不保證精確三等分**。

⚠️ **若 I-107 最後維持 TR SMA(14)**，重測門檻就**不是** I-107 的必要關閉條件；
此時「要不要因母體漂移而升版」是**另一個獨立的 `universe_version` 決策**，
⛔ 不能當成 I-107 的附帶結果。

**(c) 讓 sweep 改讀 `bucket_hint`**——**不建議。** 這會讓 evaluation 新增對
**DB universe artifact 與版本資料**的依賴，使 bucket 不再能**單由本次 K 棒與門檻重現**，
也會造成 DB 與 CSV evaluation 路徑**語意不一致**。
`bucket_hint` 適合作為**選池與稽核紀錄**，不宜直接變成 sweep 的分組權威來源。

**裁決（2026-09-10）**：

* **正式 P2 必須先完成 I-107 的公式裁決與隨後的門檻處理**；之後**一律由 evaluation
  重算 profile，並套用裁決後的凍結門檻**。門檻要不要換**由公式裁決決定，不是自由選項**：
  * **改用 Wilder** → **必須**重測門檻並升版（v2 provenance 是 SMA14，不同源），
    先完成門檻及 universe artifact 更新，再跑正式 sweep。
  * **維持 TR SMA(14)** → 再**另行裁決**是否因母體漂移升版；此時升版與不升版都合法，
    **不升版就要明確接受當時的不均衡分桶**（並在報告寫明分佈與接受理由）。
  * **兩指標方案** → 先決定 bucket authority，再依它與 v2 provenance 是否同源套上面兩條。
* 若要在**門檻遷移完成前**先確認候選差異，可採 **(a)** 跑一輪
  **明確標記為「探索性、不可晉升」**的 sweep。
* **(c) 排除。**

**執行順序**（權威版本在 [`issue.md`](./issue.md) I-107 的「遷移步驟」，本筆是最後一步；
這裡只摘要，⛔ 有出入時以 I-107 為準）：

⚠️ **2026-09-17 起只有一條路**——canonical formula 已裁決為 **Wilder ATR(14)**，
⛔ **不再有 SMA／雙指標分支**：

0. 回補池外標的的日 K（目前被 I-075 擋住）。
1. **決定母體是固定 cohort 還是動態規則**——⛔ 不要寫成「讓 319 檔母體重新可量」，
   回補後重新套用資格規則，合格數量不保證仍是 319。要重測當下母體的 P33/P67 就走**動態母體**，
   驗收條件是**母體規則與資料新鮮度**，不是恰好 319 檔。
2. 在該母體上**用真正的 `indicators.calc_atr` 逐檔重算 Wilder ATR(14)**
   （⛔ 不可用比值外推）。
3. 以 `max(wilder_atr_pct, average_range_pct)` **重測 P33/P67**。
4. 升 `universe_version`。
5. 更新 `VOLATILITY_THRESHOLD_PROVENANCE`、`bucket_edge_low/high` 與 `bucket_hint`。
6. **才跑 T-003 P2。**

⚠️ 舊版的「裁決 canonical formula」＋三分支（SMA／Wilder／雙指標）**保留在 I-107
作為歷史裁決紀錄**，⛔ **不再是可執行選項**。

##### 判讀前提：HIGH bucket 的結論天生帶半導體業偏斜

T-040 選池定案時已裁決**接受 HIGH bucket 填不滿**（bucket 名額 30、含 watchlist 共 33，
低於 `per_bucket_min=35`），因為那是母體事實而非演算法問題：HIGH 的 90 個候選裡
**81 檔是半導體業（90%）**，其餘 14 個產業各只有 1～4 檔，產業上限 11 之下理論上限只有 36。
台股「高波動且流動性足」幾乎等於半導體。

**所以跨 bucket 比較時，HIGH 那一組的差異有多少來自「高波動」、有多少來自「半導體業」
是分不開的。** 不要把 HIGH 的勝出候選直接當成「高波動股票適用的參數」。
完整理由與被否決的兩個替代方案見
[`evaluation-universe-selection-plan.md`](./evaluation-universe-selection-plan.md)
「三個設計決定」的第二點。

##### 併入項目：bucket 邊界必須凍結進 universe artifact（2026-08-17，來自 T-040 階段 4 驗證）

**分位數邊界是相對於當下母體的，母體一動邊界就漂——bucket 不是標的的固有屬性。**

deep backfill 完成後重跑 selection report，與回補前的 `universe-v2.json` 比對，實測到：

| 觀察 | 數字 |
|---|---|
| 全體 857 檔 bucket 變動 | 9 檔 |
| 其中在 130 檔選池內 | 6 檔 |
| **其中這次完全沒重抓、`atr_pct` 一個 bit 都沒變** | **3 檔**（3530、3661、8102） |

邊界移動量：LOW/NORMAL `0.0424759 → 0.0417790`（-1.64%）、NORMAL/HIGH `0.0604097 → 0.0605084`（+0.16%）。
3530（`atr_pct` 固定 0.042139）、3661（0.060433）、8102（0.041858）三檔的值完全未變卻跳桶，
**直接證明變動來自邊界而非標的本身**。

風險放大在於邊界附近很擠：**選池 130 檔中有 18 檔（14%）距離最近邊界不到 2%**，
其中 2376、6405 的相對距離是 0.00%——就壓在線上。後果有兩層：

1. 選池刻意經營的 LOW 45 / NORMAL 45 / HIGH 29 配比會隨每日資料進來自己劣化，壓線的十幾檔來回跳。
2. 跨期比較失真：下次 evaluation 結果與這次不同時，**分不清是策略改了還是 bucket 定義改了**。

**做法**：selection report 已輸出 `quantile_edges`，選池定案時把該值凍結進 universe artifact，
下游 evaluation 依凍結邊界分桶而不是每次重算。重新取分位數改成明確的版本升級動作
（universe v2 → v3），不是每天偷偷發生的副作用。

這與上面「重定絕對門檻」是同一件事的兩面，**必須一起規劃**：絕對門檻決定 bucket 的語意，
凍結機制決定該語意在時間軸上是否穩定。只做前者，重定完的門檻一樣會被下一批資料推著跑。

> 附帶結論：階段 4 原本寫的驗證判準「5 年資料到位後 bucket 不該變」**是錯的**，已依此實測修正，
> 見 `docs/evaluation-universe-selection-plan.md` 的階段 4。

---

### T-004：籌碼分析 Phase 2 擴充指標

| 欄位 | 內容 |
|---|---|
| 狀態 | 擱置 |
| 優先度 | 低 |
| 分類 | Go / 籌碼分析 |
| 建立日期 | 2026-07-07 |
| 來源 | `docs/chip-analysis-design.md` |

股權分散表、董監持股、借券/當沖比、大戶散戶持股比例。設計文件明確標註
「Phase 2 再評估，不應阻塞 Phase 1」，目前 Phase 1（三大法人、融資融券、
分點、綜合籌碼分數）已完整上線。

---

### T-005：Fugle 即時行情盤中更新訊息格式驗證

| 欄位 | 內容 |
|---|---|
| 狀態 | 進行中 |
| 優先度 | 中 |
| 分類 | Go / 即時行情 |
| 建立日期 | 2026-07-07 |
| 來源 | `docs/fugle-integration.md` Roadmap |

目前 Fugle WebSocket 盤中更新的訊息格式解析未在實盤交易時段實際驗證過，
需要在開盤時段跑一次確認欄位、頻率、斷線重連行為符合預期。

註：盤中源相關工作暫不列入近期處理；目前先沿用既有資料流程，等後續有更合適
的盤中資料源或明確需求時再重新評估。

---

### T-006：Fugle Tier 1 REST 輪詢掃描接上排程器

| 欄位 | 內容 |
|---|---|
| 狀態 | 擱置 |
| 優先度 | 低 |
| 分類 | Go / 即時行情 / 排程 |
| 建立日期 | 2026-07-07 |
| 來源 | `docs/fugle-integration.md` Roadmap、`docs/architecture.md` |

Tier 1（非熱門股）用 REST 輪詢掃描的機制已設計但尚未實際掛上排程器
（`internal/scheduler`）自動執行。

註：Yahoo 盤中源為另一個可作為 Tier-1 廣度掃描的選項，且支援單次批次多檔，兩者擇一或並列。
Yahoo 的 client／設定／排程批次路徑已實作（見 `docs/yahoo-intraday-integration.md`），僅剩
fallback（T-031）與實盤驗證（T-032）待處理。

註：盤中源相關工作暫不列入近期處理；目前先沿用既有資料流程，等後續有更合適
的盤中資料源或明確需求時再重新評估。

---

### T-007：Fugle Tier 2 熱門股 WebSocket 訂閱管理

| 欄位 | 內容 |
|---|---|
| 狀態 | 擱置 |
| 優先度 | 低 |
| 分類 | Go / 即時行情 |
| 建立日期 | 2026-07-07 |
| 來源 | `docs/fugle-integration.md` Roadmap |

Tier 2（熱門股）動態訂閱/取消訂閱 WebSocket 頻道的管理邏輯尚未實作
（目前只有靜態 client；重複連線的處理見 [`fugle-integration.md`](./fugle-integration.md)「連線生命週期與重連（1 條連線限制下的名額管理）」——原寫「見 `docs/CLAUDE.md` 提到的重複連線問題修正」，那段從來⛔ 不存在，2026-10-27 改指）。

註：盤中源相關工作暫不列入近期處理；目前先沿用既有資料流程，等後續有更合適
的盤中資料源或明確需求時再重新評估。

---

### T-008：Fugle → FinMind 自動 fallback

| 欄位 | 內容 |
|---|---|
| 狀態 | 擱置 |
| 優先度 | 低 |
| 分類 | Go / 即時行情 |
| 建立日期 | 2026-07-07 |
| 來源 | `docs/fugle-integration.md` Roadmap |

Fugle 連線失敗或資料異常時，尚未實作自動切換回 FinMind 補資料的邏輯，
目前需要人工介入。

註：與 T-031（Yahoo→FinMind fallback）共用「盤中源異常時回退 FinMind」的設計，
應規劃為單一通用的盤中源 fallback 機制，而非每個源各寫一套。

盤中源相關工作暫不列入近期處理；目前先沿用既有資料流程，等後續有更合適
的盤中資料源或明確需求時再重新評估。

---

### T-009：導入 Shioaji tick-level streaming 取代批次量能計算

| 欄位 | 內容 |
|---|---|
| 狀態 | 擱置 |
| 優先度 | 低 |
| 分類 | Go / 即時行情 / Phase 2 |
| 建立日期 | 2026-07-07 |
| 來源 | `docs/architecture.md`、Roadmap Phase 2（原在 `CLAUDE.md`，2026-10-27 起在 `architecture.md`「系統定位」） |

目前量能計算是批次（K棒收盤後）而非 tick-level 即時累加，`architecture.md`「系統定位」的
Roadmap 中列為 Phase 2（Shioaji 整合）項目，非近期規劃。

---

### T-011：多檔回測改為共用資金的投資組合回測

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃 |
| 優先度 | 中 |
| 分類 | Python / 回測引擎 |
| 建立日期 | 2026-07-07 |
| 來源 | `docs/backtest-modular-strategy.md` 已知限制 |

目前多檔股票回測是每檔獨立跑（各自有自己的模擬資金），不是真正共用同一筆
資金池、會互相排擠部位的投資組合回測。

---

### T-012：Volume Profile 改用盤中 tick 資料

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃 |
| 優先度 | 低 |
| 分類 | Python / 回測引擎 / SR Zone |
| 建立日期 | 2026-07-07 |
| 來源 | `docs/backtest-modular-strategy.md` 已知限制 |

目前 Volume Profile 用單一 typical price `(H+L+C)/3` 近似整根K棒的成交
分布，沒有盤中 tick 資料可用時的權宜做法。Shioaji tick 資料到位後
（見 T-009）可以改成更精確的價位分布。

---

### T-013：Roadmap 長期項目彙整

| 欄位 | 內容 |
|---|---|
| 狀態 | 擱置 |
| 優先度 | 低 |
| 分類 | 架構 / 長期規劃 |
| 建立日期 | 2026-07-07 |
| 來源 | Roadmap Phase 2~4（原在 `CLAUDE.md`，2026-10-27 起在 `architecture.md`「系統定位」的「長期方向」） |

`architecture.md`「系統定位」的長期方向（原在 `CLAUDE.md`），目前都還沒排入近期工作：

- Phase 2：Dashboard 升級
- Phase 3：Portfolio tracking、Position management、Strategy templates
- Phase 4：Semi-auto execution（optional）、Risk engine enhancement

（Phase 2 的 Shioaji 整合已拆成 T-009 個別追蹤。）

---

### T-017：Watching 進場點升級為機率模型

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃 |
| 優先度 | 低 |
| 分類 | Python / stock-analysis / 模型 |
| 建立日期 | 2026-07-07 |
| 來源 | 原 `docs/issue.md` I-010，2026-07-07 分流至 todo |

個股分析的「Watching」（觀察中）進場點目前是規則式近似（`analysis.py`
`_watching_entry`）：純用「趨勢方向 + 離現價最近的支撐/壓力價位」挑一個該盯的
價位，沒有機率、期望值或風險報酬比。相對地，隔壁 SR Zone 已經是訓練過的機率
模型，會輸出 bounce/break probability。這筆是把 Watching 也升級成機率模型的規劃
（屬功能擴充，不是 bug）。

實作範式可**直接類比 `sr_scoring/` 既有管線**（兩者是獨立系統、獨立資料表，不共用
模型），需要新增對應元件：

- **Label 定義**：進場後 N 根K棒內是否達到目標／觸及停損（可複用
  `labeling.py::label_touch` 的「forward window + threshold」自動標籤範式，免人工標註）。
- **特徵工程**：以現有規則式指標（趨勢、S/R 距離、爆量比、ATR、pullback 容忍帶等）
  為基礎的特徵向量。
- **walk-forward dataset**：類比 `dataset.py`，逐根用「至今」資料算特徵 + 未來 label。
- **train/predict + 機率校準**：類比 `model.py`（time-split holdout、`CalibratedClassifierCV`）。
- **模型檔管理**：類比 SR Zone 的 joblib lazy singleton。

可用資料已具備：`candles` 歷史、`backtest_trades` 逐筆交易結果、SR Zone 的自動標籤
與 walk-forward 範式；缺的是專屬 Watching 的 label 定義與特徵 pipeline，而非資料本身。

---

### T-031：runIntradayBatch 批次失敗時的 Yahoo→FinMind fallback

| 欄位 | 內容 |
|---|---|
| 狀態 | 擱置 |
| 優先度 | 低 |
| 分類 | Go / 即時行情 / 排程 |
| 建立日期 | 2026-07-15 |
| 來源 | `docs/yahoo-intraday-integration.md` |

Yahoo 盤中源的 client、設定、main 組裝、`scheduler.runIntradayJob → runIntradayBatch` 批次路徑
**皆已實作**（現況見 `docs/yahoo-intraday-integration.md`）。**剩餘唯一工作**：批次請求失敗
（Yahoo 被限流/封鎖）時回退補資料——目前 `scheduler.go` 的 `runIntradayBatch` 只記 log 續跑其他批次
（見該處 TODO 註解），未回退 FinMind。

設計取捨（本次已確認）：

- 僅 `finmind.intraday_enabled=true` 時才回退逐檔 FinMind 分K；`intraday_enabled=false`（預設，無
  Sponsor token）時**不回退**——FinMind 分K（TaiwanStockKBar）注定 422/tier 不足，回退只會徒耗額度。
- 回退時比照現有 `ErrInsufficientTier` 邏輯：撞到 tier 不足就整輪跳過，不對每檔重打注定失敗的請求。
- 與 T-008（Fugle→FinMind fallback）共用「盤中源異常時回退」的單一通用設計，避免各源各寫一套。

註：盤中源相關工作暫不列入近期處理；目前先沿用既有資料流程，等後續有更合適
的盤中資料源或明確需求時再重新評估。

---

### T-032：Yahoo 盤中源實盤時段驗證

| 欄位 | 內容 |
|---|---|
| 狀態 | 擱置 |
| 優先度 | 低 |
| 分類 | Go / 即時行情 / 驗證 |
| 建立日期 | 2026-07-15 |
| 來源 | `docs/yahoo-intraday-integration.md` 風險與限制 |

Yahoo 為非官方 API，上線前須於台股盤中時段（09:00–13:30）用 `cmd/yahoo-check` 實測：

- minute 陣列覆蓋率：確認 `null` 僅出現在盤前/盤後，而非 ETF（如 `0050.TW`）系統性缺值——實測盤後 `0050` 陣列全為 null 但 `2330` 正常，需釐清成因。
- 延遲：`quote.refreshedTs` vs 本地時間差。
- 封鎖風險：連續批次請求是否觸發反爬/限流，據以定 `rate_limit`/`batch_size`。

註：盤中源相關工作暫不列入近期處理；目前先沿用既有資料流程，等後續有更合適
的盤中資料源或明確需求時再重新評估。

---

### T-039：SR Zone 調參與決策入口沒有前端，卡住 T-002 / T-003 的收尾

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃 |
| 優先度 | 中 |
| 分類 | Frontend / Go / Python / SR Zone |
| 建立日期 | 2026-08-06 |
| 來源 | T-002 / T-003 完成度盤點（2026-08-06） |

2026-08-06 對照程式碼盤點 T-002 / T-003 的結果：**觀察與驗證的入口已經很完整**（跑 evaluation、
看三層指標、看波動側寫、看這次用了哪組 builder、看模型治理狀態），**但調參與決策的入口幾乎都
不在前端**。這正好解釋了為什麼兩項都停在「機制齊全、就差實際跑一次取樣然後定案」——那一步
目前只能用 CLI 做。

**已有前端入口**（不需再做）：手動 evaluation / decision replay 表單（模式、symbols、limit、
`replay_max_rows`、四個 ATR 參數、寫入 DB）、evaluation job 輪詢與最近 jobs、regression results
表格、report 三層指標 / daily confirmation 摘要 / warnings / `volatility_profiles` /
`zone_builder_runtime_config`、`sr_evaluation` 排程狀態與手動執行、production 分析的模型治理區塊。

（daily confirmation 的分層渲染屬**顯示**缺口，已於 2026-08-06～08-07 完成，
現況見 [`sr-zone-scoring.md`](./sr-zone-scoring.md) 的「隔日／兩日確認的分層」，
不在本筆範圍。本筆只談**調參與決策**入口。）

**四個缺口**（依擋路程度排序）：

**A：參數 sweep 沒有 API 與 UI（最擋路）**

Python 有 `run_builder_sweep()` 與 CLI `--sweep`，但沒有 HTTP 端點、沒有 Go 路由、沒有 UI
（現況已記在 [`sr-zone-scoring.md`](./sr-zone-scoring.md) 的「參數 sweep 的 decision 層比較」）。
**T-003 P2 的最後一步就是實跑 sweep 取樣**，唯一路徑是進 container 敲 CLI。sweep 會對每組候選
各跑一次 evaluation（開 decision replay 時再加一次 replay），耗時遠超一般 API 延遲，要做就得比照
`/sr-zones/evaluate` 走背景 job（`sr_evaluation_jobs` 或另開表），不能同步回應。

決定要不要做之前，建議**先用 CLI 跑一次**——跑完才知道多久會想再跑第二次。只跑一兩次就定案的話，
API + UI 不划算。

**B：adaptive builder 開關只在 Python 設定**

`SR_SCORING_ADAPTIVE_ZONE_BUILDERS_ENABLED` 只存在於 `python/config.yaml` 與環境變數；
`backend/internal` 與 `frontend/src` 完全沒有這個概念（已 grep 確認）。要開關得改設定並重啟
python-server。T-003 P2 若決定預設啟用，這個開關的可觀測性與可切換性值得一併考慮——目前前端
只看得到「這次分析有沒有生效」（`zone_builder_runtime_config.reason_code`），看不到「系統設定是
開還是關」。

**C：排程參數不能從前端調**

`Scheduler.svelte` 只有觸發按鈕，零個輸入欄位。`sr_evaluation` 的 `enabled` / `cron` / `symbols` /
`replay_max_rows` 只能改 `backend/config.yaml` 或環境變數再重啟 backend，調參要重啟、試錯成本高。

不過**這一項的急迫性在 2026-08-06 下降了**：原本的理由是 T-002 P2 需要反覆試 `replay_max_rows`
與 `symbols` 的搭配，但查證後 watchlist 實際只有 11 檔（不是記載的 50～200 檔），現行預設很可能
本來就夠用，不需要反覆調參（見 T-002 該段的更正）。

注意這不只是 SR Zone 的問題：排程頁對所有 job 都只能觸發、不能調參。要做的話應該先決定
「排程設定要不要落 DB」這個更大的方向，不要只為 `sr_evaluation` 開特例。

**D：volatility bucket 門檻是 module 常數**

`LOW_VOLATILITY_THRESHOLD = 0.015` / `HIGH_VOLATILITY_THRESHOLD = 0.035`
（`python/backtest/modular/sr_scoring/zone_builder.py:43-44`）連 config 都不是。T-003 P2 說要
「依 sweep 結果調整 bucket 門檻」，目前只能改 code。優先度最低——門檻改動頻率本來就低，
且改了會影響 production scoring，走 code review 反而比較安全。

**相依與建議順序**

1. ~~先用 CLI 跑一次 sweep~~ **已於 2026-08-06 執行完畢**，執行方案與結果見下節。
2. **A（sweep 的 API + UI）：判定現在不做。** 實跑的體感是「6 組約 7 分鐘、跑兩次就得到結論」，
   而結論是**在標的池擴大之前不需要再跑**。為一個短期內不會再用的操作蓋背景 job ＋ UI 不划算。
   等標的池擴大、真的要反覆比較參數時再回來評估。
3. **B / D：判定現在不做。** 兩者都是為了「adaptive builder 要調整／要切換」而存在，
   而 T-003 P2 的結論是**維持關閉且短期內不會改**（見該筆的「P2 的結論」）。
4. **C（排程參數不能從前端調）：維持記錄，優先度低。** 它原本的急迫性來自 T-002 P2 需要反覆
   試參數，但那個前提也已更正（watchlist 實際 11 檔，現行預設很可能夠用）。

**本筆的現況**：四個缺口全部確認為「真實存在但現在都不急」。**本筆不刪除**——缺口本身沒有消失，
只是觸發它們的需求還沒到。等標的池擴大後，A / B / D 會一起重新變得有意義。

#### 執行方案：sweep 取樣（2026-08-06，待確認）

| 欄位 | 內容 |
|---|---|
| 狀態 | **已執行完畢（2026-08-06）**：Pass 0 ✅、Pass 1 ✅、Pass 2 依結論略過 |
| 性質 | **只跑不寫**：不改任何程式碼、不改任何預設值、不寫任何資料表 |
| 產出 | JSON report，供 T-003 P2 決定 bucket 門檻與是否預設啟用 adaptive builder |
| 結論 | **資料不足以支撐決策**——卡住的是標的池（11 檔、9 檔擠在 HIGH、LOW 空白），不是參數。見 T-003 的「P2 的結論」 |

**資料現況（2026-08-06 查 live DB，決定了整個設計）**

| 項目 | 實際 |
|---|---|
| watchlist / 有 1d candles 的標的 | **11 檔**（完全重疊） |
| 各檔根數 | `2454`／`2330`／`0050` 各 ~4,865（2006 起）；`2399`／`5490`／`3630`／`6243`／`2478` 各 ~2,400（2016 起）；`00830` 1,768；`00947` 523；`00981A` 293 |
| `chip_scores` | 9,989 列 / 11 檔 → decision replay 的 chip context 齊全 |
| `stock_sr_model_governance` | **只有 9 列 / 2 檔** → governance context 很薄，replay 的 governance 分層會大量 missing |
| 模型 | `/opt/stacks/scripts/stock_trading/python/models/sr_scoring_v4.joblib`，version `v4`、15 特徵、2026-08-06 訓練，與 `MODEL_VERSION = "v4"` 相容（已實際載入確認） |

**執行環境**

- **一次性 container**，`--network trading-net` 連 live postgres，掛本 repo 的 `python/` 與
  live 的模型檔（world-readable，已確認可讀）。
- **不用 live 的 `python-server` container 跑**：那是 production 容器、`mem_limit` 512m，
  sweep 會跟線上服務搶記憶體。
- **不用 dev project**：dev postgres 的 `candles` 是**空的**（已確認），跑不出任何東西。
  CLAUDE.md 要求用 dev project 的規則是針對「驗收開發成果／migration／測試資料」，
  這裡是唯讀的研究性查詢；而且 `--sweep` 在 CLI 層就禁止 `--write-db`
  （`evaluation.py:2167`），**結構上不可能寫到 live DB**。

**Pass 0：先診斷，不要直接 sweep**

`MIN_BUCKET_RECOMMENDATION_ROWS = 20`。11 檔很可能有 bucket 只落到 1～2 檔，touch 數不足 20，
那麼 sweep 的 `recommended_configs_by_bucket` 會全部標 `insufficient_sample`、給不出建議——
**跑 6～15 組等於白跑**。所以先花 1 次的成本確認母體：

- 單次 `run_evaluation`（**不加** `--sweep`），11 檔、`--limit 1500`、帶 `--model-path`。
- 只看兩件事：`volatility_profiles`（11 檔各落在哪個 bucket）與
  `zone_outcomes.by_volatility_bucket`（各 bucket 幾筆）。
- **決策點**：若有 bucket < 20 筆 → 現有資料量產不出 bucket 建議，該做的是**擴 watchlist**
  而不是跑 sweep，本方案就此打住。
- 順便量這一次的實際記憶體峰值，作為 pass 1 網格大小的依據。

**Pass 0 結果（2026-08-06 已執行）**

11 檔全數納入、**5,928 筆 touch**、資料區間 2020-05-31 → 2026-08-05、無 warnings。
模型 v4 可用：**hold AUC 0.842 / break AUC 0.833**。container 記憶體 350m 一次過關
（第二次重跑用 270m 也過）。

*bucket 分佈——這是主要發現*：

| bucket | 檔數 | rows |
|---|---|---|
| `HIGH_VOLATILITY` | **9 檔** | 4,676 |
| `NORMAL_VOLATILITY` | 2 檔（`0050`、`2330`） | 1,252 |
| `LOW_VOLATILITY` | **0 檔** | **完全沒有** |

門檻是 `LOW ≤ 1.5%` / `HIGH ≥ 3.5%`，而實際 ATR% 從 `2330`／`0050` 的 3.2% 一路到 `6243` 的
**11.6%**。所以 **9/11 落在 HIGH**，`0050`／`2330` 離 HIGH 門檻只差 0.3 個百分點，
**LOW bucket 永遠不會被觸發、也永遠無法用資料驗證**。

*兩個 bucket 的通過條件都滿足*：`MIN_BUCKET_RECOMMENDATION_ROWS = 20`，HIGH 4,676 / NORMAL 1,252
都遠超過，所以 sweep 產得出這兩組的建議——但**永遠產不出 LOW 的建議**。

*Pass 0 順帶抓到一個 bug*：`zone_outcomes` 三種分層的比率欄位在前端永遠顯示 `—`
（欄位名不一致），已於同日修復；現況見 [`sr-zone-scoring.md`](./sr-zone-scoring.md) 的
「Zone 層分層的欄位語意」。**修好後才有下表**，
而這正是 Pass 1 要比較的維度——若沒先跑 Pass 0，Pass 1 會在只剩 `average_forward_return`
一個維度可比的情況下跑完，結論不可靠。

修復後的 bucket 分層數字：

| bucket | rows | 支撐守住 | 壓力壓回 | 突破 |
|---|---|---|---|---|
| HIGH | 4,676 | 45.3% | 34.1% | 43.8% |
| NORMAL | 1,252 | 33.7% | 22.6% | 27.2% |

兩組差距不小，對 T-003 P2 是**正面訊號**——波動分組確實對應到不同的 zone 行為。
但**不能就此歸因於波動**：NORMAL 只有 `0050` 與 `2330` 兩檔，差異可能只是「這兩檔本來就跟
其他 9 檔不同」（都是權值股／ETF）。兩檔不足以歸因，寫結論時必須講清楚。

**Pass 1：zone 層 sweep（粗網格，6 組）**

- `--sweep --atr-width-grid 1.0,1.5,2.0 --max-merge-width-grid 1.5,2.5` → 3×2 = **6 組**，
  而不是預設的 5×3 = 15 組。先看**有沒有訊號**；若 6 組之間的差異落在雜訊內，加密網格也沒意義。
- **不開** `--sweep-decision-replay`（每組要多跑一次 replay，成本高）。

**Pass 1 結果（2026-08-06 已執行）**

6 組跑完約 **7 分鐘**、container 記憶體 **280m** 足夠、無 warnings。

| w | merge | rows | 支撐守住 | 壓力壓回 | 突破 | 平均報酬 |
|---|---|---|---|---|---|---|
| 1.0 | 1.5 | 9,493 | 41.01% | 32.17% | 39.54% | +0.041% |
| 1.0 | 2.5 | 6,144 | **42.36%** | 31.77% | **40.62%** | +0.010% |
| 1.5 | 1.5 | 8,069 | 40.60% | 32.08% | 40.18% | +0.014% |
| 1.5 | 2.5 | 4,907 | 41.58% | **32.50%** | 40.43% | +0.015% |
| 2.0 | 1.5 | 6,929 | 42.12% | 31.94% | 39.79% | **+0.059%** |
| 2.0 | 2.5 | 4,055 | 41.91% | 32.04% | 40.32% | +0.040% |

**四個指標選出四個不同的贏家**，沒有候選在多維度領先——雜訊的典型特徵。
完整判讀（含 bucket 建議的 score 全距、rows 差 2.3 倍不能當同一實驗、NORMAL 只有兩檔無法歸因）
已歸檔到 [`sr-zone-scoring.md`](./sr-zone-scoring.md) 的「2026-08-06 首次實跑 sweep 的結論」，
對 T-003 P2 的處置見該筆的「P2 的結論」。

**依計畫書自訂的準則（差異落在雜訊內就停）：不加密網格、Pass 2 不執行。**

**Pass 2：decision 層（選擇性）——2026-08-06 判定不執行**

原設計是：只在 pass 1 顯示候選之間有實質差異時才做（對勝出的 2～3 組加
`--sweep-decision-replay --model-path`）。Pass 1 的差異落在雜訊內，前提不成立，故略過。
若日後標的池擴大後重跑，這一層仍要注意 governance context 當時只有 9 列 / 2 檔，
分層會大量 missing，**不要把 missing 當成「治理不通過」**。

**與 T-002 P2 的關係：是兩件事，不要混在一起**

T-002 P2 要確認的是「排程用的 `replay_max_rows` / `symbols` 夠不夠」，那**不靠 sweep**，
靠一次普通的 `--decision-replay` 看 `replay_coverage`。而且前提已更正（watchlist 是 11 檔
不是 50～200 檔），現行預設很可能本來就夠——那是一次獨立的、更便宜的驗證。

**主要風險**

- **記憶體（最主要）**：host `MemAvailable` 約 500MB，evaluation 會載 pandas + sklearn +
  lightgbm（+shap）。順序執行時 peak 是單組的 peak 而非累加，但要在 pass 0 實測確認每組之間
  真的有釋放。`--memory` 比照 mem-guard 原則設定（不高於 available − 150MB），
  **不因為想跑快就調高**（見 `development-workflow.md`「`MEM` 是上限，不是預留」）。
- **live DB 讀取負載**：11 檔 × 1500 根 ≈ 16,500 列／次，每個 candidate 各讀一次。量極小，
  但 pass 1 是 6 次。純 SELECT。
- **輸出位置**：`--output` 要寫到 repo 外（掛一個 `/tmp` 或 scratchpad），不要落進 repo 被
  git 追蹤——sweep report 是一次性取樣結果，不是需要版控的產物。
- **判讀陷阱**：`00947`（523 根）與 `00981A`（293 根）歷史很短，`--limit 1500` 對它們是全取，
  樣本本來就少；看 per-symbol 數字時要記得這兩檔的權重不該與 2330／2454 等同。

**完成後歸檔**

跑完的結論（各 bucket 的樣本量、候選之間有無實質差異、是否足以支撐 T-003 P2 的決策）補到
[`sr-zone-scoring.md`](./sr-zone-scoring.md) 的「參數 sweep 的 decision 層比較」；
若結論是「資料量不足以下建議」，那本身就是要記下來的現況，避免下次有人再跑一次同樣的東西。

---

### T-040：擴充評估標的池（第一階段：精選 120～150 檔）

| 欄位 | 內容 |
|---|---|
| 狀態 | **部分通過／主項保留**（2026-08-31 review：程式碼方向通過，但文件明列的 `verify-regression-baseline.sh` regression baseline 驗收**仍未完成**，不宜整筆移除。Step 0～5 已完成，池已匯入 live 並自主運作） |
| 優先度 | 高（同時解掉 T-002 / T-003 共同的取樣限制） |
| 分類 | Go / 資料同步 / 排程 / DB |
| 建立日期 | 2026-08-06 |
| 來源 | T-039 sweep 實跑結論：卡住的是標的池，不是參數 |
| Step 3 計畫 | 詳細流動性過濾與最終 universe 選取規格見 [`evaluation-universe-selection-plan.md`](./evaluation-universe-selection-plan.md) |
| 相依 | **T-003 的「bucket 邊界必須凍結」是本項的前置**，見下方「相依：T-003 邊界凍結」 |

**各 Step 狀態（2026-08-17）**：

| Step | 內容 | 狀態 |
|---|---|---|
| 0 | 記憶體實測 | ✅ 完成 2026-08-12（150 檔可行、200 檔不可行） |
| 1 | `ListCandidates` repo ＋ 端點 ＋ 前端頁面 | ✅ 完成 2026-08-12／13 |
| 2 | Step 1 全市場短期回補與判讀 | ✅ 完成 2026-08-13（857 檔 / 454,152 列） |
| 3 | selection report、選出最終清單 | ✅ 完成 2026-08-17（**131 檔**，計畫書階段 1～3 通過） |
| 4 | deep backfill ＋ 階段 4～6 驗證 | ✅ 完成 2026-08-17（131/131 對齊、覆蓋率 99.1%+、峰值 382MB、回歸基準已落地） |
| 5 | Phase 2：`evaluation_universe` 表與每日排程 | **實作 review 通過（2026-08-31）／regression baseline 驗收未完成**（2026-08-17 實作）。**2026-08-18 唯讀盤點：池已匯入（135 檔，非文件的 131）、排程已啟用、當日 15:06 同步 135 檔／0 失敗、池內日 K 全部到 08-18 且無手動回補**——端到端驗收的前半段成立。**後半段已於 2026-09-03 跑完**：評估成功（135 檔／75,073 列／峰值 408MB），但基準比對有兩個 blocking 檢查未過（`波動最高者不變`、Spearman 0.8833）。**已證明不是迴歸**——pipeline 版本與門檻全同，且 `atr_pct` 可從 raw DB 逐位重現；根因是 `_atr_pct` 實際只取 14 根而非註解宣稱的 60 根；**後續 review 再查出 evaluation 用 TR SMA(14)、runtime 用 Wilder ATR(14)，兩者相差 17～42%**，見 [`issue.md`](./issue.md) I-106。**本 Step 要等 I-106 的比對方法改造完成後重跑才能判定通過**（判準：固定輸入 regression 通過、live drift 有合理說明）；公式裁決是 I-107，**不阻擋本 Step**。資源與資料完整性的部分（135 檔可執行、峰值 408MB）本次已驗到。詳見 [`evaluation-universe-selection-plan.md`](./evaluation-universe-selection-plan.md)「live 現況與端到端驗收」 |

#### 相依：T-003 邊界凍結

`selection_bucket` 是**對全體流動性合格股票取分位數**得到的，母體一動邊界就漂。
實測重跑 selection report 時，有 3 檔（3530、3661、8102）`atr_pct` 一個 bit 都沒變卻跳桶，
且選池 131 檔中有 18 檔距最近邊界不到 2%。

**後果是本項刻意經營的 bucket 配比會隨每日資料自己劣化**，且跨期比較會分不清
「策略改了」還是「bucket 定義改了」。處置（把 `quantile_edges` 凍結進 universe artifact）
記在 T-003 的「門檻重定 → bucket 邊界必須凍結」，**必須在 Step 5 建表前決定**——
`evaluation_universe.bucket_hint` 存的就是這個值。

**背景**：2026-08-06 實跑 sweep 後確認，SR Zone 的參數調校卡在標的池只有 **11 檔**
（9 檔落在 HIGH bucket、NORMAL 只有 `0050`／`2330`、LOW **完全空白**），候選之間的差異落在
雜訊內。要往前走需要更多橫跨波動區間的標的。完整結論見
[`sr-zone-scoring.md`](./sr-zone-scoring.md) 的「2026-08-06 首次實跑 sweep 的結論」。

#### 目標

1. 把評估用的標的池從 11 檔擴到 **120～150 檔**，且**橫跨三個波動 bucket**。
2. 這些標的每日盤後自動更新日 K，讓歷史持續累積。
3. **完全不改變現有 watchlist 的行為與成本。**

#### 不做的範圍

- **不做全市場 2,298 檔**。那是 Roadmap Phase 2（`architecture.md`「系統定位」）的方向，需要先改造 evaluation
  pipeline 的記憶體與時間（實測外推：2,298 檔單次 evaluation 約 4 小時、記憶體遠超這台
  2GiB host），屬另一個量級的工程，另案處理。
- **不讓新標的進入盤中掃描、籌碼同步、SR 分析、signal 掃描**（理由見下節）。
- **不動 bucket 門檻**。門檻要怎麼改，要等本項的 Step 1 量出實際分佈才有依據。
- 不改 evaluation pipeline 的批次設計——120～150 檔預期仍撐得住，但要實測確認。

#### 關鍵設計決定：新標的不能放進 `watchlists`

`watchlists` 目前驅動**六個**流程，把 200 檔塞進去會讓每一個都乘上 ~18 倍：

| 流程 | 觸發 | 每檔成本 | 200 檔的後果 |
|---|---|---|---|
| `runIntradayJob` | 盤中**每 5 分鐘** | 1 request | **完全不可行**：5 req/min 下光一輪就要 40 分鐘 |
| `runChipDailySync` | 每日 22:00（live） | 2 requests（法人＋融資券） | 400 requests → 80 分鐘 |
| `RunDailyClose` | 每日 15:00 | 1 request ＋ signal 評估 | 200 requests → 40 分鐘 |
| `runPreMarket` | 每日 08:50 | `BackfillHistory(5天)` | 200 requests → 40 分鐘 |
| `runSRZoneVerification` | 每日盤後 | SR zone 驗證 | 計算量 ×18 |
| SR evaluation 排程 | `symbols: []` ＝ watchlist | replay 母體 | 覆蓋率語意改變 |

所以要新增一個**與 watchlist 分離的「評估標的池」**：只維護日 K，不進盤中、不抓籌碼、
不做 SR 分析。watchlist 維持 11 檔不動。

#### 實作分兩階段

**Phase 1：選股用的一次性抓取（幾乎不需要改程式）**

查證後確認 `POST /api/v1/market/backfill`（`handler/market.go:27`）**已經支援**
`{"days": N, "symbols": [...]}`、在背景執行、並共用 `FinMindClient` 的 rate limiter。
所以 Step 1／Step 3 的抓取用現有端點就能跑。要補的是可觀測性與速度：

| 項目 | 狀態 |
|---|---|
| 進度追蹤（`market_backfill_jobs` job 紀錄 ＋ 前端輪詢） | **已完成**（Phase 1a，2026-08-07；現況見 [`database-schema.md`](./database-schema.md) 的 `market_backfill_jobs` 與 [`api-reference.md`](./api-reference.md) 的 market 章節） |
| 手動輸入代號（不再侷限 watchlist） | **已完成**（同上；`symbols` 已改必填） |
| 可續跑 | **未做**。job 紀錄讓中斷後知道跑到哪，但 backend 重啟不會接手既有任務，仍需人工用剩餘 symbols 重送 |
| 速度 | **不調整**。FinMind 註冊帳號的官方上限是 **600 requests/小時**（＝10/min），現行 5/min 已用掉一半、另一半留給重試與突發。大批量回補靠**拉長時間**而不是拉高速率；650 檔約 2.2 小時、150 檔約 30 分鐘，都是可接受的一次性成本 |
| 候選清單來源 | **已完成**（2026-08-12）。`GET /api/v1/stock-symbols/candidates` ＋ `StockSymbolRepo.ListCandidates`，支援 `security_type` / `industry` / `listed_years` / `per_industry` / `limit` / `include_delisted`，回傳可直接餵給 `POST /market/backfill` 的扁平 `symbols` 與供人工核對的 `by_industry`。**沒有撐大既有的 `Search`**——那支是 autocomplete，`limit > 100` 打回 20 是刻意設計。現況見 [`api-reference.md`](./api-reference.md) |

**Phase 2：常態維護——一個「純日 K」清單（選完標的後才需要）**

新增的 `evaluation_universe` 是**只處理日 K 的清單**，這是它與 `watchlists` 的唯一分野，
也是整個設計的重點。**明確界定它做什麼、不做什麼**，避免日後被順手接上其他流程：

| | `watchlists`（11 檔，不動） | `evaluation_universe`（新，120～150 檔） |
|---|---|---|
| 每日日 K | ✅ | ✅ **只有這一項** |
| 盤中分 K（每 5 分鐘） | ✅ | ❌ |
| 籌碼同步（法人／融資券） | ✅ | ❌ |
| signal 掃描 | ✅ | ❌ |
| SR zone 分析與驗證 | ✅ | ❌ |
| 前端 watchlist 畫面 | ✅ | ❌（研究用，不進使用者的關注清單） |

用途只有一個：**讓 evaluation / sweep 有夠寬的取樣母體**。任何要把它接上盤中或籌碼流程的
提案，都要先回頭看本筆「關鍵設計決定」那張成本表。

| 檔案 | 動作 |
|---|---|
| `migrations/{mysql,postgres,sqlite}/066_create_evaluation_universe.sql` | 新表：`symbol`、`bucket_hint`、`selected_at`、`source`、`active`、`note`。**編號是 066 不是原本寫的 058**——058 已被 `market_backfill_jobs` 用掉，mysql／postgres 目前在 065 |
| `store/evaluation_universe_repo.go` ＋ `model.go` | repo 與 model |
| `scheduler/scheduler.go` | 新 job `evaluation_universe_sync`：每日盤後（晚於 `daily_close` 的 15:00，建議 16:00）**只對池內標的跑 `FetchAndStoreDaily`**；不呼叫 `signalEng.Evaluate`、不進 SR 驗證、不進籌碼同步 |
| `config.yaml` | 新增 `evaluation_universe` 區段：`enabled`（預設 false）、`cron`、`batch_size` |
| `api/handler` ＋ `router.go` | 池的 CRUD 與手動觸發 |

**每日成本**：150 檔 × 1 request ÷ 5 req/min = **約 30 分鐘**，排在 16:00 之後的離峰時段，
與盤中排程不重疊，也遠低於 FinMind 的 600/h 上限。

#### 執行順序（2026-08-12 定案）

原計畫把記憶體實測排在 Phase 2 之後。**改成最先做**——理由見下方風險段：150 檔的
evaluation 從未實測，若跑不動，前面所有抓取與建表都是白工。順序因此是：

| # | 步驟 | 產出／決策點 | 成本 |
|---|---|---|---|
| **0** | **記憶體實測**（新增，最先做）**✅ 已完成 2026-08-12** | 見下方「Step 0 實測結果」。結論：150 檔可行、200 檔不可行，**不需要先做串流化改造**（見 T-047） | 實際只補 11 檔 |
| 1 | `ListCandidates` repo 方法與端點 **✅ 已完成 2026-08-12** | `GET /stock-symbols/candidates`，見上方 Phase 1 表與 [`api-reference.md`](./api-reference.md) | 純 backend，無外部依賴 |
| 2 | Step 1 抓取（見下） | 全市場 ATR% 分佈 | 650 requests ≈ 2.2 小時 |
| 3 | Step 2 判讀 → bucket 門檻定案 | **可能改變 T-003 的設計** | 分析，無抓取 |
| 4 | Step 3 選 120～150 檔並深抓 | 最終標的池 | 150 requests ≈ 30 分鐘 |
| 5 | Phase 2：`evaluation_universe` 表與排程 | 常態維護。詳細計畫見 [`evaluation-universe-selection-plan.md`](./evaluation-universe-selection-plan.md)「Step 5 執行計畫書」 | 見上方檔案表 |

**Step 1 與 Step 3 不合併（2026-08-12 決定）**：`FetchDailyCandles`（`market/finmind.go`）
**帶日期區間與單日同價**，都是 1 request/檔，所以 650 檔直接抓 5 年與抓 130 天是**同樣 650
requests**——合併可省下 Step 3 那趟 30 分鐘。**但不採用**：代價是 `candles` 從約 18 萬列變
約 78 萬列（現有 29,208 列的 27 倍），多出的 60 萬列有九成以上屬於不會入選的標的，
30 分鐘的重抓成本遠低於長期背在 `candles` 上的索引負擔。**Step 1 只抓 130 天，Step 3 才深抓。**

#### Step 0 實測結果（2026-08-12，已完成）

標的池補到 **40 檔**（新增 11 檔，見下節），三個 bucket 首次全部有標的：
**LOW 5 / NORMAL 15 / HIGH 20**。以巢狀分層子集合量成長曲線
（`MEASURE_PEAK=1 scripts/run-evaluation.sh`）：

| N | rows | 峰值 | 耗時 |
|---|---|---|---|
| 10 | 6,032 | 281 MB | — |
| 20 | 11,859 | 281 MB | 131s |
| 30 | 17,447 | 317 MB | 191s |
| 40 | 22,401 | 310 MB | 241s |

**峰值由固定的 import 開銷主導**：標的數 4 倍、rows 3.7 倍，峰值只增加約 30MB。
先前判斷「270MB 幾乎都是 pandas/sklearn/lightgbm/shap 的
import 開銷」**已由實測證實**（現況數據見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「規模上限」）。邊際成本約 **1.0 MB/檔**。
N=30（317MB）高於 N=40（310MB）的 7MB 是量測噪音（cgroup v1 峰值含 page cache），
不是真實反轉——兩者是超集關係。

**外推與結論**（只外推量到的 30MB 資料相依部分，不外推總量）：

| 規模 | 推估峰值 | 所需 available（峰值＋150MB 保留） | 判定 |
|---|---|---|---|
| 150 檔 | ~420 MB | 570 MB | ✅ **僅在不常駐 gitea 那一級服務時**（實測 630～682MB），餘裕約 60MB |
| 200 檔 | ~470 MB | 620 MB | ❌ 極度邊緣，實質不可行 |

**因此目標上限由 200 檔下修為 150 檔**，且**執行前必須確認 host available ≥ 570MB**。
實測期間 gitea（209MB）常駐時 available 只有 398MB，mem-guard 直接擋下、
連 10 檔都跑不起來——這是 `development-workflow.md`「本機同時只留一組 stack」的另一個面向。

時間約 **5.5 秒/檔**，150 檔單次約 14 分鐘（與先前估的 16 分鐘相符）；
sweep 要乘候選數，6 組候選約 1.4 小時。

**尚未驗證**：外推假設 zone building 的中間物隨標的數線性成長，這一段沒有直接量到。
實際擴到 150 檔時要再量一次，不要只依賴本次外推。

#### Step 0 的標的怎麼挑

原則是**三個 bucket 各挑幾檔**（2026-08-12 決定），但有一個必須先處理的循環相依：
**bucket 標籤要等 Step 1／Step 2 算出 ATR% 才會有，Step 0 當下不存在**。而且 LOW bucket
現在是**空的**——那正是本項要解決的問題本身（現有 11 檔的 ATR% 是 `2330`／`0050` 的 3.2%
到 `6243` 的 11.6%，門檻是 `LOW ≤ 1.5%`／`HIGH ≥ 3.5%`，見 `zone_builder.py:43-44`）。

所以 Step 0 改用**預期波動的代理指標**分層，不需要先有資料：

| 層 | 代理 | 補幾檔 |
|---|---|---|
| 預期低波動 | 電信、公用事業、大型金控、債券型 ETF | 8～10 |
| 預期中波動 | 權值股、市值型與高股息 ETF、傳產龍頭 | 8～10 |
| 預期高波動 | **不補**——現有 11 檔已有 9 檔落在 HIGH，再補只會加重既有的偏斜 | 0 |

**這樣挑不會影響 Step 0 的效力**：Step 0 量的是**記憶體峰值**，不是調參。峰值由「檔數 ×
`--limit` 列數 ＋ touch dataset 大小」決定，而 touch 數會隨波動變化（2026-08-06 的 sweep
實測不同 builder 參數的 rows 差 2.3 倍），所以**涵蓋波動範圍才量得到有代表性的峰值**。
代理猜錯某一檔的實際 bucket 不影響這個目的——那是 Step 2 要回答的問題。

計畫書「不做的範圍」寫的「硬塞債券 ETF 進 LOW 反而有害」**不適用於 Step 0**：那句話針對的是
拿它們調 zone builder 參數。Step 0 不調參，只量記憶體。但這些代理標的**不自動進入最終標的池**，
要不要留由 Step 2／Step 3 依實際 ATR% 決定。

**實際執行結果（2026-08-12）**：`candles` 原本就有 **29 檔**（不只 watchlist 的 11 檔——
先前減資／還原驗證補過），其中 27 檔深度 ≥1,587 列。所以只補了 11 檔就到 40 檔：
`00679B` `00687B` `00694B` `00695B` `00697B` `3045` `4904` `2912` `5876` `2801` `6505`
（`POST /api/v1/market/backfill`、`days=2400`，對齊既有 1,594 列那批的深度）。

**代理指標的準確度**：債券 ETF 全部落在 LOW（0.40%～0.76%）符合預期，但**個股的代理猜錯兩次**
——`6505` 台塑化 7.23%、`1301` 台塑 6.08%，兩檔「傳產／能源低 beta」實際都是 HIGH
（石化下行週期）。代理只能用來粗分，真正的 bucket 一定要等實際資料。

**交付 Step 2 的早期證據（40 檔樣本）**：LOW bucket 全部是債券 ETF，
0.76%（最高的債券 ETF）到 1.57%（最低的股票 `3045` 台灣大）之間完全是空白。
當時據此推論「台股個股端根本不存在 LOW 這個群體」。

> ⚠️ **這個推論已被 Step 1 的完整資料推翻**（2026-08-13）——那是**樣本只有 15 檔股票
> 造成的假象**。503 檔股票裡有 21 檔落在 LOW。詳見下方「Step 2 實測結果」。
> 保留這段是為了記住教訓：**小樣本的「完全空白」不是證據，只是沒抽到。**

**T-043 不是本項的前置條件**（2026-08-12 修正）。Yahoo 批次端點取不到歷史日 K，且
evaluation 硬性需要成交量與成交金額，兩者 Yahoo 都給不了或不可用。詳見 T-043 的
「與 T-040 的關係」。

#### 選股方法（三步，Step 2 的結果可能改變 T-003 的設計）

**Step 1：量分佈，不挑股票**

- 樣本：全部 354 檔 ETF ＋ 各產業分層抽樣約 300 檔股票 ≈ **650 檔**，每檔只抓最近約
  **130 天**（`VOLATILITY_PROFILE_LOOKBACK = 60` 個交易日 ＋ 假日 buffer）。
- 產出：全市場的 ATR%/close 分佈。
- 成本：650 requests，`rate_limit=5` 下約 **2.2 小時**（一次性，不需要調速率）。

**Step 2：依分佈決定策略**

現有 11 檔中最低波動的是 `0050` 的 **ATR% 3.25%**，而 HIGH 門檻是 3.5%、LOW 門檻是 1.5%
（約 `0050` 的一半）。**台灣最廣泛分散的股票型 ETF 都幾乎算不上「非高波動」**，
這強烈暗示門檻相對台股實際分佈定得太低。

- 若分佈顯示確實有一群 ≤1.5% 的**股票型**標的 → 照原計畫選它們填 LOW。
- 若幾乎沒有 → **結論是門檻要重定**，改用實際分佈的分位數（例如 P33/P67）
  切三個 bucket。硬塞幾檔債券 ETF 進 LOW 只會讓該組全是與股票行為完全不同的商品，
  拿來調 zone builder 參數**反而有害**。

##### Step 2 實測結果（2026-08-13，Step 1 抓取完成後）

抓取現況：**857 檔 / 454,152 列**（504 股票 ＋ 353 ETF）。811 檔 ≥130 列、835 檔資料到
2026-08-13。17 檔不足 60 列**幾乎全是 2026 年 6 月後新上市的 ETF**，屬正常而非抓取失敗。

以現行門檻（`LOW <1.5%` / `HIGH >3.5%`）對 840 檔（≥60 根）計算：

| 類型 | 檔數 | LOW | NORMAL | HIGH |
|---|---|---|---|---|
| 股票 | 503 | **21** | 150 | 332 |
| ETF | 337 | 183 | 114 | 40 |
| 合計 | 840 | 204 | 264 | 372 |

**先前「個股端不存在 LOW」的推論是錯的**——那是 15 檔股票樣本的假象。但**結論的方向沒變，
只是原因不同**：

**低波動與低流動性高度重疊。** 21 檔 LOW 股票的日均成交額：

| 標的 | ATR% | 日均成交額 |
|---|---|---|
| `2633` 台灣高鐵 | 1.45% | **3.34 億** |
| `4114` 健喬 | 1.31% | 4,200 萬 |
| `2459` 敦吉 | 1.46% | 1,350 萬 |
| …其餘 17 檔 | — | **多在 1,000 萬以下** |
| `3067` 全域 | 1.32% | **10 萬** |

**成交額太小的標的，ATR% 低是因為沒人交易，不是因為它穩定。** 拿這種標的調 zone builder
參數，學到的是「沒有成交所以價格不動」，與「有支撐所以守得住」是完全不同的事。

**因此流動性下限必須在 bucket 分層之前套用**，否則 LOW bucket 會被殭屍股填滿。
以日均成交額 5,000 萬粗估，21 檔裡大概只剩 `2633` 一檔——LOW bucket 仍然填不滿，
只是原因從「不存在」變成「存在但都沒有流動性」。

**待決定**：流動性門檻要訂多少。這個數字直接決定 LOW bucket 是否可用，
也決定要不要改用分位數切 bucket。

**另外三檔資料稀薄但主檔仍標 `is_listed=true`**：`4804`（停在 2026-04-13）、
`6236`、`00625K`。是成交本身稀薄（停牌或極低流動性），不是抓取失敗——
正好是流動性下限要濾掉的類型。

**Step 3：選 120～150 檔深抓 5 年** ✅ **選池完成 2026-08-17（130 檔）**

> 完整結果、三個設計決定與演算法說明見
> [`evaluation-universe-selection-plan.md`](./evaluation-universe-selection-plan.md)
> 的「Step 3 實測結果」。**最重要的發現**：pipeline 的 bucket 絕對門檻與台股實際分佈
> 差一個量級（1.5%/3.5% vs 實測分位數 4.25%/6.04%），**不重定門檻，選池怎麼挑都沒用**
> ——已列為 T-003 的前置輸入。deep backfill 尚未執行。

詳細計畫見 [`evaluation-universe-selection-plan.md`](./evaluation-universe-selection-plan.md)。
Step 3 的重點不是直接建 `evaluation_universe` 表，而是先產出 selection report，
用流動性門檻矩陣與 bucket 策略決定最終標的池，再 deep backfill 5 年。

三個 bucket 各 40～60 檔，選取規則：

- **產業分散**：半導體業有 201 檔，隨機抽會被它主導；每個 bucket 內限制單一產業佔比。
- **流動性下限**：2,298 檔裡有大量低成交量標的，OHLCV 本身就是雜訊、zone touch 沒有意義。
  用平均成交金額設門檻。
- **上市滿 5 年**：需要足夠的 walk-forward 深度，新股先排除。
- **保留現有 11 檔**：維持與 2026-08-06 那批結果的可比性。
- 成本：150 requests × 5 年，`rate_limit=5` 下約 **30 分鐘**。

#### 前端頁面（設計 2026-08-12，**已實作 2026-08-13**）

**實作結果**：新頁面 `routes/EvaluationUniverse.svelte`（route `evaluation-universe`、
側邊欄「評估標的池」），三段流程如設計稿。連同前置重構共 5 個檔案：

| 檔案 | 內容 |
|---|---|
| `lib/utils/jobPolling.ts` ＋ `.test.ts` | **先抽再用**的共用輪詢（含停滯保護），9 支測試。`Backfill.svelte` 原有兩份幾乎相同的實作，這頁會是第三份。抽出後才發現原本兩份共有的競態：慢回應會在收尾後把畫面蓋回舊狀態，一次修好三處 |
| `lib/api/stockSymbols.ts` | `fetchSymbolCandidates`；`StockSymbol` 型別自 `watchlist.ts` re-export |
| `routes/EvaluationUniverse.svelte` ＋ `.test.ts` | 頁面本體，17 支測試 |
| `routes/Backfill.svelte` | 兩處輪詢改用共用工具，行為不變（既有 11 支測試全過） |
| `router.ts` / `App.svelte` / `Sidebar.svelte` | 路由與導覽 |

**篩選選項改由 API 提供（2026-08-13 追加）**：初版把產業做成文字輸入 ＋ `datalist`，
因為當時**沒有任何端點回傳產業清單**——選項只能取自上一次查詢的 `by_industry`，
所以第一次查詢前選單是空的，使用者還是得先知道「半導體業」這五個字才打得出來。
已補上 `GET /stock-symbols/facets`（`StockSymbolRepo.Facets`，現況見
[`api-reference.md`](./api-reference.md)），證券類型與產業改為由 API 驅動的複選標籤，
各自標示**母體**筆數。三個設計決定：

- **`count` 是母體不是取樣數**：挑 `per_industry` 時要看母體才知道 9 是多是少
  （半導體業 201 檔 vs 玻璃陶瓷 5 檔）；`/candidates` 的 `by_industry` 是取樣**後**的數字。
- **`security_type` 參數只縮放 `industries`，不影響 `security_types` 清單本身**，
  否則使用者選了某個類型之後就換不回來。
- **產業清單排除 `industry = ''`**：那是「未分類」而不是一個產業（ETF 與權證全在那裡）。

**權證的處理**：選單**完整列出所有 ISIN 分類並標示筆數**，但預設只勾股票與 ETF。
看到「上市認購(售)權證 31,090」這個數字使用者自己就知道不該勾——
**用資訊而不是隱藏來防止誤選**，同時保留日後要研究特別股、創新板的彈性。

**驗收**：`frontend/scripts/test.sh` 全綠（svelte-check → 88 支 vitest → vite build）。
注意 build 產物 `backend/internal/ui/dist` **依設計要進版控**（`ui.go` 的 `//go:embed all:dist`），
新的 hash 檔名要 `scripts/check-dist-assets.sh --fix` 一併 stage，
**且舊 bundle 的刪除要在同一次 commit**，否則會做出 index.html 指向不存在檔案的前端，
而所有測試仍然會過。

以下為當初的設計稿，保留供 review 對照：

**定位**：把 Step 1／Step 3 的「產生候選清單 → 觸發回補 → 追進度」從敲 API 變成畫面操作。
**不是**要做一個新的分析頁——判讀留給既有頁面。

**分兩版，因為後端還沒到位**：

| | v1（現在可做） | v2（`evaluation_universe` 表上線後） |
|---|---|---|
| 候選清單產生 | ✅ `GET /stock-symbols/candidates` | 同左 |
| 觸發回補＋進度 | ✅ `POST /market/backfill` ＋ 既有輪詢 | 同左 |
| 標的池存檔／載入 | ❌ **沒有後端**，清單只存在當次操作 | ✅ 池的 CRUD |
| 波動分佈判讀 | 🔗 **連到既有 SR Zones 頁面**，不重做 | 同左 |

##### 為什麼新開一頁，而不是加進「歷史資料回補」

`Backfill.svelte` 已經 533 行、塞了四塊功能（股價回補／籌碼回補／手動指標／手動訊號）。
再加第五塊會讓一個日常維運頁面同時承擔研究用途。兩者的使用頻率與對象都不同：
回補頁是「今天資料缺了補一下」，標的池是「一季調整一次研究母體」。

新 route：`evaluation-universe`，Sidebar 標籤「評估標的池」（放在「歷史資料回補」之後）。

##### 畫面結構

```
┌ 評估標的池                                          [重新整理] ┐
│                                                              │
│ ┌─ ① 產生候選清單 ────────────────────────────────────────┐ │
│ │ 用途說明：Step 1 量分佈用全部 ETF ＋ 各產業分層抽樣       │ │
│ │                                                          │ │
│ │ 證券類型 [股票 ▾] 產業 [不限 ▾] 每產業上限 [9]           │ │
│ │ 上市滿   [  ] 年（留空 = 不限）   總筆數上限 [1000]      │ │
│ │                                        [產生候選清單]    │ │
│ │ ─────────────────────────────────────────────────────── │ │
│ │ 共 293 檔，涵蓋 34 個產業                                │ │
│ │ ┌ 產業分佈 ──────────────────────────────────┐          │ │
│ │ │ 電子零組件業  9 / 209  ████████░░░░░░░░░░  │          │ │
│ │ │ 半導體業      9 / 201  ████████░░░░░░░░░░  │          │ │
│ │ │ …（可摺疊，預設顯示前 10）                  │          │ │
│ │ └────────────────────────────────────────────┘          │ │
│ │ 代號預覽（可編輯的 textarea，逗號分隔）                  │ │
│ │ ┌──────────────────────────────────────────┐            │ │
│ │ │ 1101,1102,1103,…                          │            │ │
│ │ └──────────────────────────────────────────┘            │ │
│ │                          [加入下方回補清單] [複製]       │ │
│ └──────────────────────────────────────────────────────────┘ │
│                                                              │
│ ┌─ ② 回補這批標的 ────────────────────────────────────────┐ │
│ │ 代號 [textarea，承接①，可手動增刪]      天數 [130]       │ │
│ │ 預估耗時：293 檔 ÷ 5 req/min ≈ 59 分鐘   [開始回補]      │ │
│ │ ─────────────────────────────────────────────────────── │ │
│ │ bf-xxxx  [同步中]  47/293 檔，失敗 0                     │ │
│ │ ████████░░░░░░░░░░░░░░░░░░░░░░░░  16%                    │ │
│ └──────────────────────────────────────────────────────────┘ │
│                                                              │
│ ┌─ ③ 下一步 ──────────────────────────────────────────────┐ │
│ │ 回補完成後到「支撐/壓力機率」頁面跑一次 evaluation，      │ │
│ │ 在報告的「波動側寫」區看三個 bucket 的實際分佈。          │ │
│ │                              [前往支撐/壓力機率 →]       │ │
│ └──────────────────────────────────────────────────────────┘ │
└──────────────────────────────────────────────────────────────┘
```

##### 各區塊規格

**① 產生候選清單**

- 證券類型：下拉，選項由 `stock_symbols.security_type` 的實際值來（**中文**：`股票`、`ETF`、
  `特別股`…），預設 `股票`。**不要寫死英文**——DB 存的是中文，寫死會查不到任何東西。
- 產業：多選，選項同樣來自實際值；預設不限。
- 每產業上限：數字，預設 9。實測 `security_type=股票,ETF&per_industry=9` **一次呼叫**
  就得到 293 檔股票 ＋ 354 檔 ETF ＝ **647 檔**，對上計畫書的「≈650 檔」——
  ETF 的 `industry` 是空字串而空字串不受上限約束，所以不用拆成兩次呼叫。
  填 0／留空 = 不限。
- 上市滿 N 年：**預設留空**。這是 Step 3 的規則，Step 1 不該帶——帶了 ETF 只剩 199 檔
  （354 檔中僅 199 檔上市滿 5 年），會漏掉四成母體，而 ETF 正是目前唯一填得進 LOW bucket 的類型。
  欄位旁要有這句提示。
- 產業分佈：`by_industry` 直接畫成「取樣數 / 母體數」的橫條，讓「有沒有被單一產業主導」
  一眼看得出來。預設顯示前 10 個產業，可展開。
- 代號預覽用 **textarea 而非唯讀清單**：實務上一定會想手動剔除幾檔（例如已知的問題標的）。

**② 回補這批標的**

- 完全重用 `Backfill.svelte` 既有的 `triggerBackfill` ＋ 輪詢流程，**包含停滯保護**
  （3 秒輪詢、連續 5 分鐘 `symbols_done` 沒推進才停止並解鎖，刻意不用固定逾時——
  650 檔在 rate limit 下本來就要跑兩個多小時）。
- **新增預估耗時**：`檔數 ÷ 5 req/min`。這是既有回補頁沒有、但這裡必要的——
  按下去要跑一小時，使用者有權在按之前知道。
- **新增進度條**：既有頁面只有「47/293 檔」文字。檔數上百時進度條的資訊密度明顯更好。
- 天數預設 130（Step 1 的 `VOLATILITY_PROFILE_LOOKBACK = 60` 個交易日 ＋ 假日 buffer）。

**③ 下一步**：只有文字與跳轉按鈕，不重做判讀。波動側寫已在
`SRZones.svelte` 的 evaluation 報告中呈現（含 bucket），重做等於維護兩份。

##### 要新增／重構的檔案

| 檔案 | 動作 |
|---|---|
| `lib/api/stockSymbols.ts` | **新增**。`fetchSymbolCandidates(opts)`。目前 `/stock-symbols/search` 借放在 `watchlist.ts`，候選清單與 watchlist 無關，不該再往那裡塞；`StockSymbol` 型別從 `watchlist.ts` 重用 |
| `lib/utils/jobPolling.ts` | **新增（重構）**。`Backfill.svelte` 裡 `pollJob` 與 `pollChipJob` 是兩份幾乎相同的程式碼，這頁會變成第三份。抽成共用的 `pollUntilTerminal({ fetch, isTerminal, progressOf, onUpdate })`，含停滯保護。**先抽再用**，不要先複製 |
| `routes/EvaluationUniverse.svelte` | 新增頁面 |
| `lib/stores/router.ts` | `Route` 加 `'evaluation-universe'` |
| `App.svelte`、`components/layout/Sidebar.svelte` | 掛路由與 nav（icon 建議 `⊞`） |

##### 狀態與錯誤處理

- 三種載入態各自獨立：產生清單、回補送出、輪詢中。**不共用一個 `loading`**——
  回補跑一小時期間，使用者應該還能重新產生候選清單。
- 候選清單為 0 筆時給明確訊息（最可能原因是證券類型填了英文值），不要只顯示空表。
- 回補的錯誤與 `failures[]` 逐檔顯示，比照既有頁面。
- **離開頁面不影響後端**，但輪詢會斷；文案要講清楚，並顯示 `job_id` 供事後查詢。

##### 不做的範圍

- 不做池的存檔／載入（等 `evaluation_universe` 表，Phase 2）。
- 不做流動性篩選——那需要 `candles.amount`，而候選標的當下還沒有 K 線。Step 3 的流動性
  下限要等回補完才算得出來，屬另一個步驟。
- 不做波動分佈的判讀畫面（見上，已存在）。
- 不動 `Backfill.svelte` 的四塊既有功能，只把輪詢邏輯抽出去共用。

##### 測試策略

比照 `Backfill.test.ts` 與 `SRZones.test.ts` 的慣例（Vitest ＋ Testing Library）：

- 候選清單：送出後正確帶上 query 參數；`by_industry` 有渲染；0 筆時顯示提示。
- 參數預設值：`listed_years` **預設為空**（這是最容易寫錯、且錯了會靜靜漏掉四成 ETF 的地方）。
- 回補：預估耗時的計算；進度條百分比；停滯保護觸發後解鎖並顯示 `job_id`。
- 抽出來的 `pollUntilTerminal` 要有自己的單元測試，涵蓋終態、停滯、fetch 失敗三條路徑。

#### 資料 contract 變化

- 新表 `evaluation_universe`，與既有表無外鍵相依；**不改 `watchlists`、`candles`、
  `stock_symbols` 的結構**。
- `candles` 只是多了更多 symbol 的資料列，schema 不變。
- API 為相容新增；既有端點行為不變。
- **仲裁順序不變**：這個池不參與任何交易決策或狀態推導，純粹是研究用的標的清單。

#### 主要風險與回滾

- **不動 `rate_limit`**：FinMind 註冊帳號上限 600 requests/小時，現行 5/min（300/h）已用一半。
  所有請求共用同一個節流器，調高會影響 live 既有排程（盤中每 5 分鐘的分 K 拉取也走同一條），
  收益（省幾小時的一次性作業）遠小於風險。**本次明確不調。**
- **DB 成長**：150 檔 × 5 年 ≈ 18 萬列（現有 29,208 列的 6 倍）。磁碟不是問題，但
  `candles` 的既有索引效能要留意。
- **evaluation 記憶體（最主要的未知數，也是本項唯一可能整個做白工的風險）**：150 檔的
  evaluation **未經實測**。先前「以 270MB 線性外推到 1.5～2GB」的估算**是錯的**——那 270MB
  幾乎都是 pandas / sklearn / lightgbm / shap 的 import 開銷，資料本身只有數 MB。重新估算後
  150 檔約落在 **350～450MB**，而這台 host 的 `MemAvailable` 常態只有 450～510MB、mem-guard
  還要再保留 150MB——**是「邊緣」而不是「大概沒問題」**。完整分析與改造方向見
  [`sr-zone-scoring.md`](./sr-zone-scoring.md)「規模上限」。
  因此**實測提前為 Step 0**（見上方執行順序），不再排到 Phase 2 之後：抓 2.2 小時、建表、
  接排程之後才發現跑不動，前面全部是白工。量完若超標，先做 T-047 的第 1、2 項
  （逐檔釋放原始 frame、只累積預測機率＋label 最後算 AUC）再往下走。
- **回滾**：Phase 1 只新增 job 表與唯讀查詢端點，`git revert` 即可；已抓下來的 candles
  留著無害（多的 symbol 不會被任何既有流程掃到）。Phase 2 的 migration 有 `-- +goose Down`。

#### 測試與驗證策略

- `backend/scripts/test.sh ./internal/market/... ./internal/store/... ./internal/api/handler/... ./internal/scheduler/...`
- migration 在 **dev project** 實跑（CLAUDE.md：不得用 live/deploy compose 驗證 migration）。
- **實際抓取由使用者在 live 環境執行**，之後由本人透過 live DB 驗證：
  1. `candles` 的 symbol 數與列數是否符合預期
  2. 各 symbol 的日期涵蓋範圍是否完整（有無缺漏交易日）
  3. 用實際資料算出 ATR% 分佈，交付 Step 2 的判斷
- **記憶體**：Step 0 就要實測（30～50 檔），不要假設線性外推成立，也不要等到 Phase 2 之後。
  量測方式比照既有腳本慣例（`scripts/` 內的 mem-guard 與 container 記憶體上限），
  記錄峰值與當下 host available，判準是「峰值 ＋ 150MB 保留 < host available」。
- **migration 編號**：新表是 `066`（058 已被 `market_backfill_jobs` 佔用）。三種 engine
  各一份，其中 mysql 版要另跑 `scripts/test-mysql-migrations.sh`
  （dev/live 是 postgres，mysql 那份沒有其他執行路徑）。

#### 完成後歸檔

- ✅ **已歸檔（2026-08-18）**：評估標的池與 watchlist 的分工、為何不合併 →
  [`architecture.md`](./architecture.md)「兩個標的清單」。含六個流程的成本表、
  現況職能對照、哪些研究該用哪一份，以及「池不加籌碼」的理由。
- ATR% 實際分佈與 bucket 門檻的最終決定，補到
  [`sr-zone-scoring.md`](./sr-zone-scoring.md) 的 zone builder 章節。
- FinMind 官方 rate limit（600 requests/小時）已於 2026-08-06 更正到
  [`finmind-integration.md`](./finmind-integration.md) 的「Rate Limit 處理」——
  該處原本寫「每分鐘約 30 requests」（＝1800/h），與官方值差 3 倍。

---

### T-041：SR Zone 決策顯示補齊 Lifecycle、Event Timeline 與 Strategy Layer

| 欄位 | 內容 |
|---|---|
| 狀態 | **部分通過／主項保留**（2026-08-31 review：**Event Timeline 面向的後端與 8 筆 review 發現通過**，含當日對 live 重跑 `verify-event-timeline.sh` 通過；⚠️ **四項 dev stack 驗收仍未做**，見下方「尚未做的驗收（T-041 的單一權威清單）」。Lifecycle 與 Strategy Layer 兩個面向尚未完成，主項保留不移除）；那兩個面向仍待規劃（**前置已解除**：Lifecycle Engine 已於 2026-08-18 收斂並移出本清單，狀態定義見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「分層原則：lifecycle 不看 RR」） |
| 優先度 | 中 |
| 分類 | SR Zone / Decision UI / Position Action |
| 建立日期 | 2026-08-07 |
| 來源 | 使用者需求：決策畫面需要更完整地呈現 lifecycle、事件鏈與策略層 |

目前 SR Zone 決策顯示仍偏向單一摘要，還沒有把 lifecycle 與不同策略層的
position action 正式整理成可讀的前端狀態。下列三個面向中，**Event Timeline 已於
2026-08-21 交付**（後端與 review 發現已於 2026-08-31 通過），另兩個仍待規劃：

- **Lifecycle 正式顯示**：在決策畫面明確呈現 `Started` / `Testing` / `Confirmed` /
  `Failed`，並定義這些狀態與既有 event lifecycle / daily confirmation / final entry state
  的對應關係。
- **Event Timeline**：改為呈現完整事件鏈，而不是只顯示兩個 Event。Timeline 應能看出事件
  何時開始、測試、確認、失敗、過期或被後續事件取代，並保留事件順序與狀態轉換脈絡。
- **Strategy Layer**：加入 `Trading`、`Swing`、`Investment` 三種策略層，讓同一組 SR Zone
  / event / confirmation 訊號能對應到不同的 `Position Action`，避免短線、波段與投資邏輯
  混在同一個建議裡。

#### 後續規劃重點

- 先盤點後端 decision summary / event state / replay report 目前已輸出的欄位，確認哪些可直接
  支援前端顯示，哪些需要補 contract。
- 若新增或改動 API contract，要同步更新 `docs/api-reference.md` 與 SR Zone 相關主題文件。
- `Position Action` 的策略差異應先文件化仲裁規則，再實作 UI，避免前端自行推導交易語意。

#### Event Timeline 面向的實作結果（2026-08-21 實作；後端於 2026-08-31 review 通過）

三個面向裡只做了 **Event Timeline**，接的是 2026-08-20 改讀身分層之後的
`GET /sr-zones/event-timeline`（原記於 `todo.md` T-051，已收斂）。Lifecycle 與 Strategy Layer 兩個面向**這一輪不做**，
狀態不變。

改動範圍：

| 檔案 | 內容 |
|---|---|
| `frontend/src/lib/api/srZones.ts` | 新增 `SREventTimeline*` 型別與 `getEventTimeline()`；型別註解寫明 `zone_uid` 才是鏈的身分、`seq > 1` 是新鏈、`gap_days > 1` 代表沒有觀測 |
| `frontend/src/lib/utils/eventTimeline.ts` | 語意判斷：`splitChains` / `chainEndNote` / `maxGapDays` / `chainZoneLabel` |
| `frontend/src/lib/utils/eventTimeline.test.ts` | 上述四個函式的單元測試（10 條） |
| `frontend/src/components/sr/SREventTimeline.svelte` | 預設收合的顯示元件；換 symbol／timeframe 時作廢已載入內容並重抓 |
| `frontend/src/routes/SRZones.svelte` | 掛在 Event Sequence 正下方；順手把前者標成「Event Sequence（當次分析）」 |

判讀規則與理由已歸檔到
[`sr-zone-scoring.md`](./sr-zone-scoring.md)「前端 Event Timeline 的判讀規則（現況）」。

驗證：`npm run test:unit` 20 檔 131 條全過、`svelte-check` 0 errors / 0 warnings、
`scripts/check-dist-assets.sh` 在 `git add` 前如預期報未納管（dist 已重建，
`index.html` 指向 `index-DBnXF-i3.js` / `index-DVlyP0ZY.css`）。
真實資料以 dev DB 的四檔 21 階看過：`2330` 28 條鏈全已終結（「全部終結時看起來像壞掉」
那條規則就是這樣踩出來的，已修掉）、`6182` 涵蓋其餘邊界（7 條進行中、2 條 `seq > 1`、
8 條 `ZONE_IDENTITY_ENDED`、1 條 `SYMBOL` scope）。

**不做的範圍**：Lifecycle 正式顯示、Strategy Layer 三層 position action、
timeline 的區間／筆數 UI（`max_analyses` 目前固定 60）、鏈的圖形化時間軸
（現況是文字列表）。

#### Review 發現（2026-08-21 提出，八筆全數已修；2026-08-31 review 通過）

`/code-review` 對上面這批異動的發現，逐筆對照過程式碼與 `api-reference.md` 後確認成立。
**這些是本筆 review 的待辦，不是獨立 issue**——收斂 T-041 的 Event Timeline 面向之前
要逐筆處理掉；若屆時決定不修而是接受，就要搬到 [`issue.md`](./issue.md) 記成已知限制，
不能隨本筆一起消失。

**R1.（已修，2026-08-21）`decision_visible` 沒被讀出來（要動後端，contract 異動）。**
[`api-reference.md`](./api-reference.md)「GET /sr-zones/event-timeline」明寫
`SUPPORT_RETEST` 與 `RESISTANCE_BREAKOUT` 的鏈會在這個端點回傳但帶
`decision_visible=false`，「前端若要呈現，要把這個旗標一起讀出來區分，不要當成會影響
Bias 或進場的事件」。實際上 `analysis.EventTimelineChain` **沒有這個欄位**，
`SREventTimeline.svelte` 也就直接把 `event_family` 印出來——畫面會在 decision summary
正下方顯示一條 `RESISTANCE_BREAKOUT / CONFIRMED / BULLISH`，讀起來像突破買訊，
而引擎（`sr_zones.go` 的 `eventDecisionVisible`）刻意把它排除在所有決策桶之外。
修法：後端 `EventTimelineChain` 補 `decision_visible`（比照既有慣例，缺鍵視為 `true`），
前端據此把不可見的鏈標成「事實紀錄，不參與決策」。**這是對外 contract 異動，
要先出計畫書**，並同步更新 `api-reference.md`。

**R2.（已修，2026-08-21）Timeline 被 `hasDecisionDetail` 連坐隱藏。**
元件掛在 `SRZones.svelte` 的 `{#if decisionSummary && hasDecisionDetail}` 區塊內，
而 `hasDecisionDetail` 要求 `market_regime` **且** `confidence_explanation` 都存在。
事件鏈與 decision summary 無關，卻會在缺任一者的分析上整個消失（例如舊分析、
normalized decision 為 missing 的分析），身分層明明有鏈也看不到。
順帶：內層的 `{#if current}` 是死碼——`decisionSummary = current?.decision_summary`，
非 null 就代表 `current` 存在。修法：移到該 `{#if}` 之外，由 `current` 自己守衛。

**R3.（已修，2026-08-21）首次載入失敗後換股票不會重抓。**
`SREventTimeline.svelte` 的 reactive 守衛是 `if (symbol && loadedFor && …)`，
而 `loadedFor` 只在**成功**時才賦值。情境：展開 2330 → 請求 500 → `error` 有值、
`loadedFor` 仍是 `''` → 改看 6182 時守衛因 falsy 直接跳過，既不清 `error` 也不重抓，
面板持續顯示 2330 的錯誤訊息，直到手動收合再展開。
修法：失敗時也記下這次載入的目標，或把守衛改成比較「目前想看的」與「已載入的」。

**R4.（已修，2026-08-21）快取鍵只有 `symbol:timeframe`，重跑分析後不更新。**
`runAnalysis()` 直接以新分析覆寫 `current`、中途不會變 `null`，元件實例不重建；
`ensureLoaded()` 因 `loadedFor` 沒變直接 return，面板仍顯示舊的鏈與「這段期間共 N 次分析」，
畫面上沒有任何過期提示。修法：把 `current.id` 併進快取鍵。

**R5.（2026-08-21 實作，2026-08-31 review 通過）`identity_since` 在視窗被截斷時會說謊——但錯的是後端不是文案。**
前端那句「更早的分析沒有事件鏈（刻意不回填）」忠實照著 `api-reference.md` 第 6 點寫。
落差在實作：`identity_since` 取的是**回傳鏈中最早的 `first_seen`**，而
`ListChains` 的視窗只保證**未終結**的鏈不受限制，視窗（前端固定 `max_analyses=60`）
之前就已終結的鏈會被濾掉。於是半年歷史、60 次分析只涵蓋一個月時，畫面會宣告
「身分層自 07-22 起有紀錄」，而更早的分析其實有鏈。
**這筆屬於當時後端交付的行為與文件不一致**（原記於 `todo.md` T-051，已收斂），不在前端修。
**2026-08-21 依計畫書實作完成（計畫書已隨 review 通過移除）**：`identity_since` 改由
`EventIdentityRepo.GetIdentitySince` 對全歷史查出來，前端文案不動。

**R6.（已修，2026-08-21）`srZones.ts` 的註解被插隊孤立。** 新的 Event Timeline 區塊插在
「limit 預設 20；未指定 symbol 時呼叫端應給更大的值……」這段註解與它描述的
`listSRZoneAnalyses` 之間，現在那段註解讀起來像在講 Event Timeline。
修法：把新區塊移到 `listSRZoneAnalyses` 之後。

**R7.（已修，2026-08-21）`getEventTimeline` 的 `timeframe` 沒有 `encodeURIComponent`。** 同一行的 `symbol`
有編碼。目前實際值是 `1d` / `5m`，屬於同一行內不一致的防護。

**R8.（已修，2026-08-21）`splitChains` 用 `localeCompare` 比 RFC3339 字串。** Go 的 `time.Time` 在小數秒
為 0 時不輸出小數部分，比較 `…T13:30:00.123456+08:00` 與 `…T13:30:00+08:00` 會落在
`.` 對 `+` 的標點權重上；若哪天一端是 UTC、一端帶 `+08:00` 會直接錯。
影響僅止於排序，改成 `Date.parse()` 相減成本很低。

**修正結果（2026-08-21）**：純前端的 R2 / R3 / R4 / R6 / R7 / R8 六筆**已修完**；
**R1 與 R5 各依計畫書實作完成**（R1：後端補 `event_instances.decision_visible`
並逐條回傳，前端標記而不隱藏；R5：`identity_since` 改由身分層全歷史推導——
R5 的計畫書已隨 review 通過移除，現況見 [`api-reference.md`](./api-reference.md) 判讀第 6 點）。
**八筆全部已實作，並於 2026-08-31 review 通過**（前端畫面驗證另計，見「尚未做的驗證」）。

修法重點：

* R2 把 `<SREventTimeline>` 移出 `{#if decisionSummary && hasDecisionDetail}`，改掛在
  該區塊之後（外層 `{#if current}` 已保證非 null，順手拿掉那個死碼守衛）。
* R3 / R4 併成同一組：元件新增 `analysisId` prop，快取鍵改成
  `symbol:timeframe:analysisId`，且 `loadedFor` 在 `finally` 裡**成功失敗都寫入**。
* R8 改用 `Date.parse()` 相減，無法解析的排到最後；新增兩條單元測試
  （小數秒／時區偏移混用、無法解析的值）鎖住行為。

驗證：`npm run test:unit` 20 檔 **133** 條全過（原 131 ＋ R8 的 2 條）、
`svelte-check` 0 errors / 0 warnings、`npm run build` 重建 dist 後
`scripts/check-dist-assets.sh` 通過（`index-ZJ7kKgIi.js` / `index-1XCtV4KW.css`）。
⚠️ **尚未在真實資料上重看畫面**——R2 的位置調整與 R4 的重跑後更新要在 dev stack 上以肉眼確認。
**完整的未完成清單見本筆最後的「尚未做的驗收」**，那裡是單一權威來源（這一項只是其中之一）。

顯示端的現況規格（擺放位置、快取鍵、失敗後重抓）已同步到
[`sr-zone-scoring.md`](./sr-zone-scoring.md)「前端 Event Timeline 的判讀規則（現況）」。

#### R1 計畫書：event-timeline 的 chain 補 `decision_visible`（2026-08-31 review 通過）

跨 Go／DB／前端且動到對外 contract，依 CLAUDE.md 先留計畫書。
**2026-08-21 已依本計畫實作完成，實作結果見本節最後的「實作結果」。**

##### 修改目標

讓 `GET /sr-zones/event-timeline` 的每一條 chain 帶出 `decision_visible`，前端據此把
「只寫不讀的事實紀錄」與「會影響 Bias／進場的事件」在畫面上分開。目前
`SUPPORT_RETEST` 與 `RESISTANCE_BREAKOUT` 兩個 family 的鏈會與其他鏈長得一模一樣，
使用者會把 `RESISTANCE_BREAKOUT / CONFIRMED / BULLISH` 讀成突破買訊，
而引擎刻意把它排除在所有決策桶之外——**這正是階段 D 的隔離在顯示層漏掉的一段**。

##### 不做的範圍

* **不改 Python。** 旗標已由 `event_engine.EVENT_TYPE_META` 單一產生，本筆只是把它
  帶到顯示層。
* **不改任何決策路徑**，不動 `market_event_states` / `market_event_detections`
  的寫入與既有桶構建。
* **不把不可見的鏈藏起來。** 它們是事實紀錄，要看得到——本筆做的是**標記**不是過濾。
  藏起來會讓「這個 zone 最近有沒有被測試過」這種人工判讀失去依據。
* **不處理 R5**（`identity_since` 的視窗截斷），那是另一條線（已於 2026-08-21 另案完成，
  現況見 [`api-reference.md`](./api-reference.md) event-timeline 判讀第 6 點）。
* 不做 T-041 的 Lifecycle 與 Strategy Layer 兩個面向。

##### 受影響檔案與資料流

資料流（現況 → 目標）：

```text
Python event_engine.EVENT_TYPE_META（旗標的唯一產生者）
        ↓ state_json.decision_visible
market_event_states
        ↓ buildEventIdentityWrite（目前**沒有**把旗標帶進身分層）
event_instances  ←── 本筆要補的斷點
        ↓ BuildEventTimeline
GET /sr-zones/event-timeline → 前端
```

| 檔案 | 內容 |
|---|---|
| `backend/internal/database/migrations/{postgres,sqlite,mysql}/071_event_decision_visible.sql` | `event_instances` 新增 `decision_visible BOOLEAN NOT NULL DEFAULT TRUE` ＋ 一次性回填。編號 `071`（070 已被 `sr_identity_stats` 佔用），三份 engine 各一份 |
| `backend/internal/store/event_identity_repo.go` | `EventInstance` 加欄位；`instanceUpsertSQL()` 的 cols／VALUES／三個 engine 的 UPDATE 子句各加一行；`listEventChainsSQL` 與 `ListLive` 的 SELECT 加欄位 |
| `backend/internal/api/handler/sr_zones.go` | `buildEventIdentityWrite` 用**既有的** `eventDecisionVisible(state.StateJSON)` 填值（該函式已存在於同檔 1454 行，缺鍵回傳 `true`） |
| `backend/internal/analysis/event_timeline.go` | `EventTimelineChain` 加 ``DecisionVisible bool `json:"decision_visible"` `` |
| `frontend/src/lib/api/srZones.ts` | `SREventTimelineChain` 加 `decision_visible?: boolean` |
| `frontend/src/lib/utils/eventTimeline.ts`（＋測試） | 新增 `isDecisionVisible(chain)`：缺鍵視為 `true` |
| `frontend/src/components/sr/SREventTimeline.svelte` | 不可見的鏈加標籤「事實紀錄・不參與決策」並淡化；標題列的計數在有不可見鏈時補「（其中 N 條不參與決策）」 |

##### Contract 變化與仲裁順序

1. **旗標仍由 Python 單一產生，Go 只讀不推導。** 這條沿用 `carried_from_previous` 的
   定案：Go 或前端自己維護一份型別／family 清單時，兩份分歧不會有任何東西報錯。
   所以**不接受**「Go 依 `event_family` 判斷」或「前端硬編兩個 family 名字」這兩種寫法。
2. **缺值一律 `true`。** 與 `eventDecisionVisible` 現有語意、`api-reference.md` 的
   「缺鍵時也視為 `true`」一致；當成 `false` 會讓既有事件整批被標成不參與決策。
3. **JSON tag 不可加 `omitempty`。** `false` 會被 `omitempty` 整個吃掉，而 `false`
   正是這個欄位唯一有資訊量的值——加了等於白做。（同樣的坑 `ZoneUID` 用指標避開過。）
4. **寫入時機**：每次事件被觀測到就跟著 upsert 更新。鏈由排程收尾（沒有本次 state）時
   不會走這條路徑，欄位維持既有值——實作時要確認收尾路徑不會把它寫成預設值。

##### 回填策略

新欄位預設 `TRUE`，但 2026-08-20 階段 D 之後寫進去的 `SUPPORT_RETEST` /
`RESISTANCE_BREAKOUT` 鏈會因此被標成「參與決策」，且**已終結的鏈不會再被寫入、
不會自動修正**。所以 migration 內做一次性回填：

```sql
UPDATE event_instances SET decision_visible = FALSE
 WHERE event_family IN ('SUPPORT_RETEST', 'RESISTANCE_BREAKOUT');
```

這行**是資料修正、不是執行期推導**，要在 migration 註解裡寫明，避免下一個人把它當成
「Go 側可以照 family 判斷」的先例。不走「join `market_event_states` 的 `state_json`
回填」是因為三個 engine 的 JSON 取值語法各不相同，而回填母體小又已知。

##### 主要風險與回滾

| 風險 | 對策 |
|---|---|
| 前端把旗標讀成「要隱藏」 | 定案是**標記不隱藏**，寫進 `sr-zone-scoring.md` 的顯示規則；元件測試鎖住「不可見的鏈仍然出現在列表裡」 |
| 三份 migration 分歧（mysql 從未部署） | 比照既有慣例跑 `scripts/test-mysql-migrations.sh`；注意它只驗 DDL 不驗 CRUD（`issue.md` I-054） |
| upsert 漏改某個 engine 的 UPDATE 子句 | 新欄位在 sqlite 測試裡做「寫入 false → 重新觀測 → 仍為 false」的 round-trip |
| 舊前端搭新後端／新前端搭舊後端 | 純新增欄位；前端型別是 optional 且缺鍵視為 `true`，兩個方向都不會壞 |
| 回滾 | Down 移除欄位即可；API 欄位消失後前端走「缺鍵＝true」分支，退回本筆之前的顯示行為 |

##### 測試與驗證策略

1. Go 單元測試：`buildEventIdentityWrite` 對帶 `decision_visible=false` 的 state 寫出
   `false`、缺鍵寫出 `true`；timeline handler 的 JSON 逐欄比對含 `decision_visible`。
2. `backend/scripts/test.sh`（sqlite，含 repo 層 round-trip）。
3. `scripts/test-postgres-migrations.sh` 與 `scripts/test-mysql-migrations.sh`。
4. dev stack 的 as-of 階梯（四檔 21 階，步驟見
   [`development-workflow.md`](./development-workflow.md)）：`SUPPORT_RETEST` /
   `RESISTANCE_BREAKOUT` 的鏈全為 `false`、其餘全為 `true`；**決策輸出逐欄不變**
   仍是驗收條件（本筆不碰決策，六條門檻要全過）。
5. 前端：`npm run test:unit`＋`svelte-check`＋`npm run build`，並在 `6182` 上看畫面
   （該檔有 8 條 `ZONE_IDENTITY_ENDED`、涵蓋兩個新 family）。
6. 回填後對 dev DB 用唯讀 SQL 抽驗兩個 family 的列數與旗標值。

##### 完成後歸檔位置

* [`api-reference.md`](./api-reference.md)「GET /sr-zones/event-timeline」：欄位表補
  `decision_visible`，並把「前端若要呈現，要把這個旗標一起讀出來區分」從待辦語氣改成現況。
* [`database-schema.md`](./database-schema.md)「event_instances / event_transitions /
  zone_key_aliases」：新欄位與回填說明。
* [`sr-zone-scoring.md`](./sr-zone-scoring.md)「事件的決策可見性」補上「旗標如何流到顯示層」，
  「前端 Event Timeline 的判讀規則（現況）」補上顯示方式（標記不隱藏）。

##### 實作結果（2026-08-21）

實作與計畫一致，沒有偏離。落地內容：

| 層 | 落地 |
|---|---|
| migration | `071_event_decision_visible.sql` × 3 engine，`BOOLEAN NOT NULL DEFAULT TRUE`（sqlite 為 `1`）＋ 兩個 family 的一次性回填 |
| store | `EventInstance.DecisionVisible`；`instanceUpsertSQL()` 的 cols／VALUES ＋ 三個 engine 的 UPDATE 子句；`listLatestEventChainsSQL` 與 `listEventChainsSQL` 的 SELECT |
| handler | `buildEventIdentityWrite` 用既有的 `eventDecisionVisible(st.StateJSON)` 填值（缺鍵 `true`） |
| analysis | `EventTimelineChain.DecisionVisible`，JSON tag **無 `omitempty`** |
| 前端 | `SREventTimelineChain.decision_visible?`、`isDecisionVisible()`（缺鍵 `true`）、元件標「事實紀錄・不參與決策」並淡化、標題列補「（其中 N 條不參與決策）」 |

**已通過的驗證**：

* `backend/scripts/test.sh ./internal/store/... ./internal/analysis/... ./internal/api/...`
  全過（含新增的 upsert round-trip、`buildEventIdentityWrite` 缺鍵／`false` 兩案、
  timeline handler 的 JSON 逐欄比對）。
* `scripts/test-postgres-migrations.sh`、`scripts/test-mysql-migrations.sh` 皆通過
  （up → 驗 schema → 分段 down 到 0）。
* 前端 `npm run test:unit` 21 檔 **137** 條全過（原 133 ＋ `isDecisionVisible` 2 條
  ＋ 元件的「標記不隱藏」／「缺鍵不標記」2 條）、`svelte-check` 0 errors / 0 warnings、
  `npm run build` 重建 dist 後 `scripts/check-dist-assets.sh` 通過
  （`index-3iMGK8fu.js` / `index-1XCtV4KW.css`）。

**尚未做的驗證——以下是 2026-08-21 當下的狀態，逐項現況見本筆最後的
「尚未做的驗收」**（那裡是單一權威來源，不要在這裡各自更新）：

| 計畫第 4～6 點 | 2026-08-21 當下 | 現況（2026-08-31） |
|---|---|---|
| 4. as-of 階梯 | 未做 | **仍未做**（權威清單第 1 項） |
| 5. 前端測試 ＋ 在 `6182` 看畫面 | 測試已過、畫面未看 | 測試維持通過；**看畫面仍未做**（第 3 項） |
| 6. 回填後 dev DB 抽驗 | 未做 | **仍未做**（第 2 項） |
| 決策輸出逐欄不變 | 未做 | **已由後端側涵蓋**：2026-08-31 對 live 跑 `verify-event-timeline.sh` PASS |

**2026-08-21 已把新 image 換上 dev backend，migration 071 也已套到 dev DB
（啟動 log `migrations applied version=71`）**——環境前置當時就備好了，
卡住的是這四項都需要**人工在 dev stack 上確認**——形式包含人工操作、log／SQL 檢查與畫面確認。

#### 尚未做的驗收（T-041 的單一權威清單）

⚠️ **前一版寫「唯一未完成的是前端畫面」是錯的**——R1 計畫書的驗收第 4、6 點與第 5 點的
「看畫面」那半也都還沒做。全部未完成項集中在這裡，其他段落不要再各自宣稱進度：

| # | 項目 | 出處 | 狀態 |
|---|---|---|---|
| 1 | dev stack 的 as-of 階梯（四檔 21 階，兩個 family 全 `false` / 其餘全 `true`） | R1 計畫書驗收第 4 點 | **未做** |
| 2 | 回填後對 dev DB 唯讀 SQL 抽驗兩個 family 的列數與旗標值 | R1 計畫書驗收第 6 點 | **未做** |
| 3 | 在 `6182` 上看畫面（`decision_visible` 標記而不隱藏） | R1 計畫書驗收第 5 點的後半 | **未做**（前半的 `test:unit` / `svelte-check` / `build` 已過） |
| 4 | R2 的位置調整、R4 的重跑後更新，在 dev stack 上以肉眼確認 | Review 發現 R2 / R4 | **未做** |

四項都要 **dev stack**，且**沒有腳本可以代勞**——形式各不相同：

* **人工操作**：第 1 項要把 live 日 K 唯讀複製到 staging，再依交易日**逐階釋出**到
  `candles`，每釋出一階打一次分析（步驟見 [`development-workflow.md`](./development-workflow.md)
  「在 dev stack 上做 as-of 階梯驗收」）。
* **log 檢查**：第 1 項每一階要看 backend 的 `event identity: zone association`
  結構化 log，對六條門檻逐條判（`unmatched_zone_keys` 空、`invariant_violations` 恆空、
  `carried_parse_failed` 為 0…）。
* **SQL 檢查**：第 1 項跑完要對 DB 跑不變式 SQL；第 2 項是回填後的唯讀抽驗。
* **畫面確認**：第 3、4 項是肉眼看前端。

這是它們一直留著的原因，不是被遺忘。

**後端側已經驗過，不在缺口內**：`scripts/verify-event-timeline.sh` 於 2026-08-31
對 live 重跑 **PASS**（`TestEventTimelineAgainstLiveData`）。

⚠️ **原本記的阻塞已於 2026-08-31 解除**：當時該腳本連 live DB，而 live 還沒有
migration 071 的 `decision_visible` 欄位（`ListChains` 會 42703）。live 現在已在
**migration 74**、`event_instances.decision_visible` 存在。
**但那驗的是後端鏈資料，不是畫面**——上表四項與它無關，仍未做。
本筆不含 DDL，不需要 migration 測試。

---

### T-042：股價還原的收尾工作

| 欄位 | 內容 |
|---|---|
| 狀態 | **部分通過／主項保留**（2026-08-31 review：cron config 與 volume float 兩個子項**通過**；「逐檔事件的增量更新」仍未完成，主項保留。主體已於 2026-08-11 完成並驗證） |
| 優先度 | 中 |
| 分類 | Go / Python / 資料正確性 |
| 建立日期 | 2026-08-11 |
| 來源 | 原 T-042 的收斂結果 |

**主體（Phase 1 分割 ＋ Phase 2 除權息）已上線並在 live 驗證通過**，現況說明見
[`database-schema.md`](./database-schema.md) 的「股價還原」與 `corporate_actions`、
[`architecture/data-pipeline.md`](./architecture/data-pipeline.md) 的「公司行動同步」、
[`api-reference.md`](./api-reference.md) 的 `/candles/:symbol` 與
`/scheduler/corporate-action-sync/run`。驗證用 `scripts/verify-adjustment.sh`（六項檢查全過）。

live 實證：0050 跨 2025-06-18 分割的價格落差由 **−74.8% 降到 +0.86%**；
2603 在 2023-06-30 的 **−39.7%** 大額配息跳空也被除權息還原修掉。

以下是**刻意留待後續**的項目（2026-08-18：兩項小的已實作／已盤查，只剩第一項）：

| 項目 | 說明 |
|---|---|
| **逐檔事件的增量更新** | 除權息與減資都是逐檔、目前每次全抓。除權息走 Yahoo（20/分）；**減資走 FinMind（5/分），與每日抓價共用節流器**——1,900 檔光減資就要 6.3 小時且會排擠行情抓取。這是**日後把池擴到約 1,900 檔的前置條件**，不是日後優化；⚠️ **不擋 T-040 已完成的第一階段（120～150 檔，實際 135 檔）**——那個規模下全抓仍可接受 |
| ~~模型用未還原資料訓練~~ | **已驗證，不需重訓**（2026-08-11）。A/B 實測邊際分布沒有位移（`confidence` 與 `trading_score` 的中位數幾乎相同），個別決策改變 1.9%～5.4% 屬於還原修正錯誤輸入。結論與方法見 [`sr-zone-scoring.md`](./sr-zone-scoring.md) 的「模型與還原股價的相容性」 |
| ~~`corporate_action_sync` 的 cron 寫死~~ | **review 通過（2026-08-31）**，2026-08-18 實作：改走 `corporate_action.cron`（環境變數 `CORPORATE_ACTION_CRON`），預設值等於原本的硬編碼 `"30 6 * * 1-5"`，**行為不變**。現況說明見 [`architecture/data-pipeline.md`](./architecture/data-pipeline.md)「公司行動同步」 |
| ~~Python 的 volume 變 float~~ | **review 通過（2026-08-31）**，結論是不改行為，2026-08-18 盤查：下游全部以 float 取用、原始 volume 不跨 Python→Go 邊界，**沒有假設整數的消費者**。補 9 支測試鎖住現況，說明見 [`database-schema.md`](./database-schema.md)「股價還原」 |
| ~~減資未涵蓋~~ | **已實作並在 live 驗證通過**（2026-08-11）：7 筆減資事件，三筆假跳空（+126.8% / +109.2% / +36.3%）全部消失。合併與下市重編仍無來源，見 [`database-schema.md`](./database-schema.md)「未涵蓋的公司行動」 |

### T-043：盤後用 Yahoo 批次補日 K（價格），成交量仍走 FinMind

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃 |
| 優先度 | 低（**不是** T-040 的前置條件，見下方「與 T-040 的關係」） |
| 分類 | Go / 資料抓取 |
| 建立日期 | 2026-08-11 |
| 來源 | 2026-08-11 對 `FinanceChartService.ApacLibraCharts` 的可行性評估；2026-08-12 與 T-040 的合併評估修正定位 |

完整評估與實測數字見
[`yahoo-intraday-integration.md`](./yahoo-intraday-integration.md) 的
「盤後聚合成日 K 的可行性評估」。摘要：

- **價格**：Yahoo 分K 聚合後與 FinMind 日 K **完全一致**（10 檔、最大差異 0.0000）。
- **成交量**：單位是張，換算後仍系統性短少 0.3%～7.8%，**不可用**。
- **批次**：至少 50 檔／請求，耗時與檔數幾乎無關。1,900 檔約 2 分鐘，
  FinMind 逐檔要 95 分鐘。

#### 與 T-040 的關係：幫不上，不要綁在一起做

本筆原本寫「價值在擴標的池、逐檔抓日 K 是主要瓶頸」。**那個前提是錯的**
（2026-08-12 對照程式碼查證後修正）：

1. **這個端點取不到歷史日 K**。它是當日分 K 專用，唯一用法是盤後把**今天**的分 K
   聚合成一根日 K。而 T-040 的兩筆抓取成本全是歷史回補——Step 1 是 650 檔 × 130 天、
   Step 3 是 150 檔 × 5 年，Yahoo 一天都補不了。
2. **日常維護那 30 分鐘也省不下來**。`FetchDailyCandles`（`market/finmind.go`）
   一次請求就回傳 O/H/L/C/**Volume/Amount**，且**帶日期區間與單日同價**。只要還需要成交量，
   那一個 FinMind 請求就跑不掉；從 Yahoo 另外抓價格不會減少任何 FinMind 請求。
3. **evaluation pipeline 硬性需要成交量**。`evaluation.py:92` 直接取
   `["open","high","low","close","volume"]`；`relative_volume` 是模型特徵，
   `volume_confirmation` 與 `EXTREME_VOLUME_THRESHOLD` 都是**門檻型**判斷，
   0.3%～7.8% 且與標的相關的偏差足以讓它們失真。T-040 Step 3 的流動性下限還要用
   平均成交金額，而 Yahoo 連 `Amount` 都沒有。

**更上層的結論**：卡住標的池規模上限的是**成交量**，不是價格。全市場 ＋ 完整量能
在 FinMind 現行額度（600 requests/小時）下無解，那是比 T-040 更上層的策略問題，
不是本筆能解的。

#### 那本筆的價值在哪

不在吞吐量，在**時效性**與**未來的價格層級掃描**：

1. **當日價格的前哨與交叉檢核**。`internal/scheduler/scheduler.go:116` 記錄了 FinMind 當日日 K 不會在收盤當下
   發布，曾在 14:00 拉到 `count=0` 且**靜默成功**（空陣列 BulkInsert 視為成功、`job_runs`
   顯示 success，沒有任何錯誤訊號）。Yahoo 盤後聚合可以在 13:30 收盤後立刻拿到當日價格，
   用來提前偵測「FinMind 這批是空的」並交叉檢核價格——這是 FinMind 給不了的。
2. **未來全市場的價格層級掃描**（Roadmap Phase 2 的 1,900 檔，`architecture.md`「系統定位」）。日常維護在
   FinMind 5/min 下要 6.3 小時／天不可行，Yahoo 約 2 分鐘。但**僅在可接受無量能確認的
   用途上成立**——突破偵測的三個條件裡有一項就是 `Volume > AvgVolume(20)`。

**要處理的問題**：

1. **一檔不存在的代號會讓整批 404**。抓取前必須用 `stock_symbols.is_listed` 過濾，
   且整批失敗時要能退成小批或逐檔以定位問題檔。
2. **價量來源不同**會讓 `candles` 的一列由兩個來源組成。要決定：
   是先寫價格後補量、還是等兩者齊備才寫？前者會讓量能指標在補齊前算錯。
3. 成交量短少的成因未確定（零股／盤後定價／取整）。若查明是可修正的，
   或許能單一來源解決。
4. 跨日穩定性與冷門股行為未驗證（目前只測過單一交易日、10 檔）。

**與既有工作的關係**：這個端點就是 `yahoo.base_url`（盤中源，`enabled: false`）。
盤中源的實盤驗證是 T-032、批次失敗的 fallback 是 T-031，兩者都擱置中；
本筆若要動，會先碰到同一組風險（非官方 API、封鎖風險）。

---

### T-045：Event Timeline——把事件狀態改成完整事件鏈

| 欄位 | 內容 |
|---|---|
| 狀態 | P1/P2 已實作，review 已收斂（2026-08-13）；前端顯示與 runtime chain 另案 |
| 優先度 | 中 |
| 分類 | Python / Go / SR Zone / 決策資料 |
| 建立日期 | 2026-08-13 |
| 來源 | 使用者需求；T-041 的 Event Timeline 面向獨立成案 |

**目標**：把「目前有哪些事件」改成「事件如何一路演進到現在」——完整事件鏈，
看得出何時開始、測試、確認、失敗、過期或被後續事件取代，並保留順序與轉換脈絡。

> **與 Lifecycle Engine 的關係**（原 T-044，**已於 2026-08-18 收斂並移出本清單**，
> 現況規格見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「分層原則：lifecycle 不看 RR」）：
> Lifecycle Engine 的職責是「依 **Event 的演進** 決定狀態」，而演進的載體就是 timeline。
> **它目前是 snapshot-based**——讀的是「當前狀態的快照」而不是演進，因為 runtime chain
> 尚未接進 Python 分析流程。要讓它真正吃到演進，缺的是本筆的 `runtime_chain`（見下方
> 「與 Lifecycle Engine（原 T-044）的接縫」）。
> **本筆內文其餘的 T-044 字樣一律指這個已完成的 Lifecycle Engine**（`lifecycle_engine.py`），
> 不是待辦項目。

#### 為什麼現在「只有兩個 event」

不是顯示層的問題，是**資料模型結構上就沒有鏈**：

1. `build_event_state_summary()`（`event_engine.py`）以 `(zone_key, event_family)` 為鍵，
   **新事件直接整筆覆寫** `states[key] = state`。同一家族的前一個事件連同它的
   `root_event_type` 一起被蓋掉——`root_event_type` 在覆寫時被設成新事件的 type，
   **根本不是 root**。
2. 摘要只輸出**當前**分桶（`active` / `candidates` / `confirmed` / `resolved` / `expired`），
   沒有任何時間序列或轉換紀錄。前端看到的「兩個 event」通常就是
   `active` 一個 ＋ `candidates` 一個。
3. 唯一的鏈狀痕跡是 `resolved_by` 與 `latest_event_type`——只夠表達「被誰終結」，
   不足以還原順序。

#### 關鍵發現：鏈其實已經在 DB 裡

`market_event_states`（migration 042）**每一次分析都寫入一份完整狀態快照**，
欄位含 `analyzed_at`、`event_key`、`root_event_type`、`latest_event_type`、`state`、
`active`、`resolved_by`、`state_json`，並有 `(symbol, timeframe, active, analyzed_at DESC)` 索引。
另有 `market_event_detections` 記錄每次分析偵測到的原始事件。

**所以 timeline 不需要新資料表**：把同一 `(symbol, timeframe, zone_key, event_family)` 的
快照序列依 `analyzed_at` 排序，**相鄰兩份快照的差異就是一次轉換**。這個作法還有一個
新增資料表拿不到的好處——**對既有資料回溯有效**，不必等新資料累積。

#### 設計

**Timeline 的單位是「事件鏈」（chain），不是「事件」**

一條 chain ＝ 同一個 `(zone_key, event_family)` 從首次出現到終結（`RESOLVED` / `EXPIRED`）
的完整歷程。同一個 zone 可以有多條 chain（不同家族），同一家族在終結後再次觸發則是**新的一條**。

```text
chain: (zone=S-142.5, family=SUPPORT_RECLAIM)
  ├─ 2026-08-03  CANDIDATE   INTRADAY_RECLAIM      reason=[CLOSE_RECLAIM]
  ├─ 2026-08-04  CONFIRMED   INTRADAY_RECLAIM      reason=[RECLAIM_AGE_1]
  ├─ 2026-08-06  ACTIVE      INTRADAY_RECLAIM      age=2
  └─ 2026-08-07  RESOLVED    HIGH_VOLUME_BREAKDOWN resolved_by=HIGH_VOLUME_BREAKDOWN
```

**轉換的判定**：相鄰快照中 `state`、`active`、`latest_event_type`、`resolved_by` 任一改變
即產生一筆 transition；完全相同則不產生（避免每日分析都塞一筆「沒事發生」）。

**分兩階段，避免一次動太多**

| 階段 | 內容 | 風險 |
|---|---|---|
| **P1：唯讀重建** | 新增 `GET /sr-zones/event-timeline?symbol=&timeframe=`，由 Go 讀 `market_event_states` 的快照序列摺疊成 chain。**不改任何寫入路徑、不改 Python** | 低。純新增查詢，錯了不影響決策 |
| **P2：修正 root 與寫入端** ✅ **已實作 2026-08-13** | 修 `build_event_state_summary` 的覆寫問題（`root_event_type` 延續）。`first_seen_at` **不做**，理由見下 | 實測**低於預估**：目前無行為改變，見下 |

**端點路徑用 query 而不是 path param**（2026-08-13 review 修正）：`server.go:163` 已有
`GET /sr-zones/:id`，同一層再放 `:symbol` 會與它衝突（gin 不允許同位置兩個不同名的 wildcard）。
而 `evaluate`、`train-jobs`、`model-status` 等靜態同層路由都與 `:id` 並存無礙，
所以 `event-timeline` 走靜態路徑 ＋ query 參數才是與既有慣例一致的作法，
日後要加 `from` / `to` / `limit` 也自然。

**P1 需要新的 repo 查詢，不能重用既有的**：`SRZoneRepo` 目前只有
`GetMarketEventStates(analysisID)`（單次分析）與 `GetLatestMarketEventStates(symbol, timeframe)`
（只取最新一批），兩者都給不出歷史序列。要新增依 `symbol, timeframe` 取一段歷史 states 的
method，並以 `analyzed_at, analysis_id, zone_key, event_family` **穩定排序**——
摺疊邏輯依賴順序決定性，排序不穩會讓同一份資料產生不同的 chain。

**索引**：migration 042 現有的 `(symbol, timeframe, active, analyzed_at DESC)` 是為
「最新 active 快照」設計的，`active` 卡在中間，不適合 timeline 依
`(symbol, timeframe, zone_key, event_family, analyzed_at)` 摺疊。三種 engine 都要補。
**但不必在 P1 就加**——live 目前整張表只有 76 列，索引的寫入成本此刻大於收益；
應等 SR 分析的執行頻率提高、資料量起來後再補，並在計畫裡記下這個判斷依據。

P1 先做的理由：**它能立刻回答「鏈長什麼樣子」**，而那正是設計 P2 與 T-044 輸入形狀所需要的
實證。先改寫入端等於在還沒看過真實鏈的情況下決定資料形狀。

#### P1 review 修正（2026-08-13）

實作後的 review 找到四個問題與一個交付完整性缺口，都已修正並補上回歸測試：

**一、MySQL 拒絕 `IN (… LIMIT ?)`**（`sr_zone_repo.go`）。MySQL 至今仍不支援
`IN/ALL/ANY/SOME` 子查詢裡直接用 `LIMIT`（ERROR 1235），該端點在 mysql 部署上會全數 500。
修法是多包一層 derived table。**這是三種 engine 都要記住的通用陷阱**——
同一個檔案的 `GetLatestMarketEventStates` 用的是純量形式 `= (SELECT … LIMIT 1)`，
那個 MySQL 允許，所以它不需要這層；正確範例就在旁邊卻選了會失敗的寫法。

**二、墓碑分支吞掉終結後的真實變化**（`event_timeline.go`）。原本只判斷「是不是終結狀態」，
所以 `RESOLVED → EXPIRED` 的老化（`_normalize_previous_event_state` 在 `age_bars` 達門檻時
會翻）會被整個吞掉，鏈的 `final_state` 永遠停在 `RESOLVED`，與 DB 最新狀態矛盾。
改為**只有與前一步完全相同才算墓碑**，有變化就接在同一條鏈上。

**三、`snapshots` 漏掉沒有事件的分析**（影響最大）。快照原本由事件狀態列推導，
但**一次沒偵測到任何事件的分析不會留下任何 state 列**。實測 0050 有 14 次分析、
只有 11 次產生事件列——漏了 21%，而 `snapshots` 正是文件宣稱「誠實揭露觀測缺口」的唯一依據。

修正後 live 實測的差異不只是多三個點：

```
修正前： 07-20(+0) 07-21(+1) 07-22(+1) 07-23(+1) 08-03(+11) …
修正後： 07-13(+0) 07-14(+1) 07-15(+1) 07-20(+5) 07-21(+1) … 08-03(+11) …
```

觀測起點從 07-20 修正為 07-13，並多出一個 `07-20(+5)` 的缺口——**漏掉的分析不只讓計數變少，
還會讓相鄰的 gap 被錯誤地合併或消失**。新增 `SRZoneRepo.ListAnalysisSnapshots` 從
`stock_sr_zone_analyses` 取所有分析，handler 一併查詢帶入。

**四、有分析但沒有任何事件時，`snapshots` 被 early return 整個丟掉**（`event_timeline.go`）。
P1 修正三之後，handler 會把所有分析傳進 `BuildEventTimeline`，但函式一開始若 `rows == 0`
就直接回傳，導致「這段期間有分析、只是沒有事件」被輸出成完全沒有觀測。修法是讓
`snapshots` 先根據 `analyses` 建出來，再回傳空 `chains`。回歸測試
`TestBuildEventTimelineKeepsAnalysisSnapshotsWhenNoEvents` 鎖住這個形狀。

**交付完整性缺口**：P1/P2 新增的 `event_timeline.go`、單元測試、live 驗證測試與
`scripts/verify-event-timeline.sh` 一度還是 untracked；本機測試會讀工作目錄，所以不會抓到
「只提交 tracked diff 後 clone/CI 找不到 `analysis.BuildEventTimeline`」這種錯。四個檔案已納入
version control（`A` 狀態）。若未來常發生類似問題，應補一個類似 `scripts/check-dist-assets.sh`
的交付檢查。

**一個過程上的觀察**：這批的單元測試從頭到尾**沒有自己抓到任何一個真 bug**——
墓碑重複問題是 live 實跑抓到的，其餘邊界與交付缺口是 review 抓到的。測試驗證的是
「我以為的行為」，而錯的正是那個「我以為」。這也是為什麼計畫裡的 live 實跑驗收項目不能省。

**收斂驗證（2026-08-13）**：`backend/scripts/test.sh ./internal/analysis ./internal/store ./internal/api/handler`
通過，`bash -n scripts/verify-event-timeline.sh` 通過，
`python/scripts/test.sh backtest/modular/sr_scoring/tests/test_event_engine.py` 通過（27 passed）。
原先記在 `docs/issue.md` 的兩筆 T-045 相關 issue（當時編號 `I-070` / `I-071`）已確認修復並移除，
保留結論改歸檔於本節。**`I-070` 這個編號後來被回收再發過一次**（給了 T-040 selection report
的 `keep_symbols` 靜默丟棄，該筆也已收斂，規格歸檔在
[`evaluation-universe-selection-plan.md`](./evaluation-universe-selection-plan.md)
「watchlist 的分級保留」）。兩者都與本節無關；編號不重複發放是原則，這裡是既成事實，
靠這段註記避免日後把三件事混在一起。

#### P2 實作結果（2026-08-13）

**修了什麼**：merge 迴圈的 `states[key] = state` 是整筆覆寫，把 `root_event_type` 設成
新偵測的 type——欄位名叫 root 卻永遠等於 latest，鏈的起點無法還原。
改為**前一狀態未終結時延續 root**，已 `RESOLVED`／`EXPIRED` 才視為新鏈。
這個邊界規則與 Go 端摺疊 timeline 的 `isClosedEventState` **刻意對稱**，
兩邊的註解互相指向對方，避免日後規則漂移。

**風險實測低於計畫預估——目前沒有任何行為改變。**
`EVENT_TYPE_META` 的四種事件類型各自對應一個獨立 family
（`EXTREME_VOLUME`→`VOLUME_CONTEXT`、`HIGH_VOLUME_BREAKDOWN`→`SUPPORT_BREAKDOWN`、
`INTRADAY_RECLAIM`→`SUPPORT_RECLAIM`、`REVERSAL_CANDIDATE`→`SUPPORT_REVERSAL`），
**一個 family 只有一種 type**，所以同一個 `(zone_key, event_family)` 的 root 與新偵測的
type 永遠相同，覆寫從來沒有真的遺失過資訊。

這一點很重要，因為 `root_event_type` **確實被 decision 消費**
（`decision_engine.py` 的 `_event_state_types()` 把它併進事件類型集合，
而該集合直接決定 `event_signal` → `lifecycle_phase`。
⚠️ **2026-09-17 訂正**：本句原本還列了 `decision_engine.py` 的 `_event_state_max_age`（行號寫 877），
但 T-044 把 lifecycle 抽離後 `decision_engine.py` 已**完全不使用 max_age**——
它現在是 `lifecycle_engine.py` 的 `event_state_max_age()`，在 `resolve_lifecycle()` 裡消費。
論點不受影響，⛔ 但位置不能再寫成 decision 那一側）。
若 root 真的會與 latest 不同，這次修改就會改變決策；正因為兩者恆等，**本次修改是純粹的
正確性補強**，不需要 decision 對照測試。

**所以 P2 的價值是擋住未來**：哪一天某個 family 多出第二種 type，覆寫就會開始默默吃掉鏈的
起點並連帶影響 `event_signal`，而那時不會有任何東西報錯。兩支新測試鎖住這個規則
（其中用到的 `INTRABAR_BREAKDOWN` 是**虛構型別**，repo 裡不存在，僅用來構造該情境）。

**`first_seen_at` 刻意不做**（縮減計畫範圍）：

- Python 端的事件狀態**沒有任何時間欄位**，以 K 棒為單位運作（`age_bars`），拿不到 `analyzed_at`。
- 要持久化就得在 `market_event_states` 加欄位＝一支 migration ＋ 三種 engine 同步。
- 而 **P1 的 Go timeline 已從快照序列推導出 `first_seen_at`**，這個欄位目前**沒有消費者**，
  加了只會多一份可能與推導值不一致的資料。
- 真正需要它的是 `runtime_chain`（讓 Python 的 Lifecycle Engine 知道鏈跑多久），已列為另案。

**驗證**：`python/scripts/test.sh` 428 passed / 1 skipped，既有的事件狀態機測試
（含 `test_fresh_detection_resets_carried_event_age`）全數未受影響。
`age_bars` 的重置行為**沒有動**——`_normalize_previous_event_state` 的註解明說那是刻意設計。

#### 與 Lifecycle Engine（原 T-044）的接縫

**原 T-044 已完成並移出清單**；以下保留當時的接縫分析，其中的 `[T-044]` 指的是現行的
`lifecycle_engine.py`。仍未完成的是本筆的 `runtime_chain` 那一半。

```
market_event_states 快照序列
        ↓（P1 摺疊）
   Event Timeline（chain[]）
        ↓
[T-044] Lifecycle Engine ── lifecycle + reason_codes
        ↓
   Decision Engine（＋RR Gate、策略模式）
```

**但 P1 的 chain 不會自動成為 T-044 的輸入**（2026-08-13 review 修正）。P1 只在 Go 端新增
唯讀 API，Python 分析流程完全沒動；Lifecycle Engine 若要吃 chain，必須把 chain contract
一路送進 Python scoring / replay runtime。因此 chain 要分成兩種，**不要混為一談**：

| | `display_chain[]` | `runtime_chain[]` |
|---|---|---|
| 產生者 | Go 由 DB 快照重建（P1） | Go→Python request contract（未規劃） |
| 消費者 | T-041 前端 timeline、人工檢查 | Lifecycle Engine 的權威輸入 |
| 需要動到 | 新增唯讀查詢 | analysis client mapping、replay previous-state 管線、對照測試 |
| 本次範圍 | ✅ P1 | ❌ 另案 |

所以 **T-044 現階段是 snapshot-based**，等 `runtime_chain` 到位後才換輸入形狀。
換成 chain 之後才可能實作現在做不到的規則，例如「同一個 zone 第三次測試」與「第一次測試」
判成不同狀態——現在的模型看不出次數。**那些新規則不在 T-044 也不在 T-045 的範圍內。**

#### 既有 `event_sequence` 的去留

`decision_engine._event_sequence()`（`decision_engine.py:1826`）目前輸出的「Event Sequence」
只是把**當根偵測到的** `market_events` 依固定優先序排序去重，欄位是 `type` / `label` /
`direction`，沒有 `analyzed_at`、沒有 state transition、沒有 chain 邊界。
**它不是事件鏈，也不該被當成事件鏈**。

Timeline 上線後兩者會同時存在且名字近似，容易誤用。建議：P1 完成後在
`api-reference.md` 明確區分兩者語意（「當次事件摘要」vs「跨分析事件鏈」），
待 T-041 前端改用 timeline 顯示後，再評估 `event_sequence` 是否退場——
**本次不刪**，因為它仍是 decision summary 的既有欄位。

#### 不做的範圍

- **不新增資料表**（除非 P1 實證顯示快照序列真的不足以還原鏈）。
- **不改前端**——那是 T-041 的 Event Timeline 面向，本筆只提供 API。
- 不改事件偵測邏輯（`detect_market_events`）與事件家族定義。
- P1 不碰 Python；P2 才動。

#### 前置條件：（2026-08-13 當時）沒有任何排程會產生 SR zone 分析

> ✅ **這個前置已於 2026-08-20 解除。** 分析排程上線後每交易日產出
> 「watchlist 檔數 × 2」筆分析（2026-08-31 實測：11 檔 / 累計 155 次）。
> 現況見 [`architecture.md`](./architecture.md)「SR 分析的兩個時段共用一個執行所有權」。
> **以下保留 2026-08-13 的判斷作為立案背景，不是現況。**

**timeline 的解析度等於分析頻率，不是 K 棒頻率。** 而分析頻率**當時**是——沒有頻率。

2026-08-13 對照程式碼與 live 資料確認：

| 事實 | 依據 |
|---|---|
| 9 個排程 job 沒有任何一個建立 SR zone 分析 | `scheduler.go` 的 `startRun` 呼叫點：`pre_market`／`intraday`／`daily_close`／`chip_daily_sync`／`stock_symbol_sync`／`sr_zone_verify`／`sr_evaluation`／`corporate_action_sync` |
| `sr_zone_verify` **不建立分析**，只重驗既有分析的 zone 有沒有被突破 | `internal/scheduler/scheduler.go:409-412` 的說明 |
| 唯一的建立路徑是手動／API | `POST /sr-zones` → `handler/sr_zones.go:524` |
| live 實際只有 **20 次分析 / 4 檔標的**（2026-07-13～08-12） | `stock_sr_zone_analyses`：0050 十四次、2330 四次、`00981A` 與 `00947` 各一次 |
| 連帶 `market_event_states` 只有 **76 列 / 13 次分析 / 2 檔標的** | 同上，事件狀態只在有分析時才寫入 |

**所以 P1 做出來，多數標的的 timeline 會是空的，0050 也只有十幾個點。**
這不影響 P1 的正確性，但**決定它的當下價值**：沒有穩定的分析節奏，事件鏈就沒有內容可看。

要讓 timeline 真的有東西，需要一個**定期對 watchlist 產生 SR zone 分析的排程**——
那是本筆之外的獨立工作，且成本不低：每檔分析都會呼叫 Python scoring，
而這台 host 的記憶體限制已在 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「規模上限」量化過。

**已決定（2026-08-13）：採第 2 案——P1 照做，接受初期資料稀疏。**
理由是 P1 是純新增的唯讀查詢、風險最低，而摺疊邏輯本身需要真實資料驗證形狀，
0050 現有的十幾個分析點已足以驗證鏈能否還原。補分析排程牽涉每檔都要跑 Python scoring，
在這台 2GiB host 上需要單獨評估（見 `sr-zone-scoring.md`「規模上限」），不綁進 timeline 的範圍。

當初評估的三個選項（保留供日後回顧）：

1. **先補分析排程再做 P1** — timeline 一上線就有內容，但要先付排程與記憶體的成本。
2. **P1 照做，接受初期資料稀疏** — 端點與摺疊邏輯先就緒，資料隨分析累積自然變厚。
   前提是輸出必須誠實標示 snapshot gap（見下方風險），否則空白會被誤讀成「沒有事件」。
3. **兩者同批** — 範圍最大，但避免做出一個沒有資料可展示的功能。

#### 主要風險

- **鏈會有洞**，P1 的輸出必須誠實標示「這是分析快照序列，不是逐日事件史」，
  否則會被誤讀成那段期間沒有事件發生（成因見上方前置條件）。
- 分析被取代時 `sr_zone_repo.go:558` 會 `DELETE FROM market_event_states WHERE analysis_id=?`，
  重跑同一天的分析會覆蓋當天快照。鏈因此是「每次分析的最後一版」，不含當日中間狀態。
- P2 修 `root_event_type` 會改變 `market_event_states` 的寫入內容，**既有列不會回填**，
  所以鏈在修正前後的語意不同。要在文件標明分界日期。

#### 測試與驗證策略

- P1：摺疊邏輯的表格驅動測試（同狀態不產生 transition、resolved_by 產生、
  跨 analysis 缺漏時的行為），以及對 live 唯讀資料實跑一次確認 0050 的鏈可還原。
- P2：`build_event_state_summary` 的既有測試要擴充「同家族第二次事件不得抹掉 root」。
- 與 T-044 同批時，decision summary 的逐欄對照測試同樣適用。

#### 完成後歸檔

- 事件鏈的定義、chain 的邊界（何時算新的一條）→ [`sr-zone-scoring.md`](./sr-zone-scoring.md)。
- 新端點 → [`api-reference.md`](./api-reference.md)。
- 「timeline 解析度 ＝ 分析頻率」這個限制 → [`issue.md`](./issue.md) 或 `sr-zone-scoring.md`，
  它會長期影響判讀。

#### Review 決策紀錄（2026-08-13，已採納並整合進上文）

**方向正確：不要再把 `event_sequence` 當 Event Timeline。** 目前
`decision_engine._event_sequence()` 只是把當根偵測到的 `market_events` 依固定優先序排序並去重，
輸出 `type` / `label` / `direction` 等欄位，沒有 `analyzed_at`、state transition 或 chain
邊界；前端現在顯示的 Event Sequence 因此只是當次事件摘要，不是完整事件鏈。

P1「不新增資料表、由既有 `market_event_states` 快照序列重建」可行，但要補三個設計細節：

1. **端點路徑要改。** 目前 router 已有 `GET /sr-zones/:id`，`GET /sr-zones/:symbol/event-timeline`
   容易和同層 wildcard 路由衝突或讓 symbol/id 語意混雜。建議改為
   `GET /sr-zones/event-timeline?symbol=2330&timeframe=1d`；若未來要支援區間或筆數限制，
   也自然能加 `from` / `to` / `limit`。
2. **需要新的 repo 查詢 contract。** 現有 `SRZoneRepo` 只有
   `GetMarketEventStates(analysisID)` 與 `GetLatestMarketEventStates(symbol,timeframe)`；
   P1 需要的是依 `symbol,timeframe` 取一段歷史 states，並按
   `analyzed_at, analysis_id, zone_key, event_family` 穩定排序。這應明確列為新增 method，
   不能假設現有 latest snapshot 查詢能重用。
3. **需要補索引規劃。** migration 042 目前的索引偏向
   `(symbol, timeframe, active, analyzed_at DESC)`，適合最新 active snapshot，不適合 timeline
   依 `(symbol,timeframe,zone_key,event_family,analyzed_at)` 摺疊。P1 若要在資料量增加後仍可用，
   應補一個歷史 timeline 查詢用索引；三種 engine（postgres/sqlite/mysql）都要同步。

P1 產出的 `chain[]` 要先定位為**展示與實證資料**，不是自動等於 T-044 的 runtime input。
原因是 P1 按目前規劃只在 Go 端新增唯讀 API，不改 Python 分析流程；但 T-044 的
Lifecycle Engine 若要吃 `chain[]`，必須把 chain contract 傳進 Python scoring/replay runtime。
因此 T-045 與 T-044 的接縫建議拆成兩層：

- `display_chain[]`：Go 由 DB 快照重建，供 T-041 前端 timeline 顯示與人工檢查。
- `runtime_chain[]`：若 Lifecycle Engine 要以 chain 為權威輸入，另案或同批補 Go→Python
  request contract、analysis client mapping、replay previous-state 管線與對照測試。

測試除原本 P1/P2 項目外，還要補路由與查詢層測試：endpoint 不被 `/sr-zones/:id` 吃掉、
同狀態快照不產生 transition、`resolved_by` / `latest_event_type` 改變會產生 transition、
跨 analysis 缺口會在輸出標示 snapshot gap，而不是假裝逐日連續。

---

### T-047：SR evaluation 串流化，解除全市場的記憶體上限

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃（**全市場路線的前置條件**） |
| 優先度 | 低（150 檔以內不需要） |
| 分類 | Python / SR Zone / 效能 |
| 建立日期 | 2026-08-18（原 `issue.md` I-056 的「可行的改造方向」，該筆收斂時移入） |
| 來源 | T-039 sweep 實跑 ＋ T-040 Step 0 記憶體實測 |

現況上限與實測數據見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)
「規模上限：`sources` 與 `dataset` 必須同時常駐記憶體」。
**150 檔以內不需要做這一項**——2026-08-17 實測 131 檔峰值 382MB，跑得完。

要往 Roadmap（`architecture.md`「系統定位」）的全市場（2,298 檔）方向走才需要：

1. **串流化**：逐檔建完 dataset 後立刻釋放該檔的原始 frame。前提是把
   `_volatility_profiles` 改成**逐檔算好 profile 再丟掉 frame**，而不是最後才一次算。
   這是最有效的一刀——原始 frames 是全市場情境下最大的一塊（約 220MB）。
2. **指標可以串流，但不能分批平均**：AUC 是非線性的排序統計量，
   **把各批的 AUC 平均是錯的**。正確做法是只累積「預測機率 ＋ label」兩個一維陣列
   （全市場約 124 萬列 × 2 × 8B ≈ **20MB**），最後一次算 AUC / Brier / log loss。
   這條路可行且便宜。
3. 降 `--limit`（每檔取較少 K 棒）或對標的抽樣——最省事，但**直接犧牲樣本量**，
   而樣本量正是擴標的池要解決的問題，只適合當臨時手段。

**另一個獨立的前置條件**：T-042 的「逐檔事件的增量更新」。減資走 FinMind（5/分）
且與每日抓價共用節流器，1,900 檔光減資就要 6.3 小時並排擠行情抓取。
記憶體解決了，抓取節流仍會擋住。

---

### T-049：Market State 與所有下游改讀同一套 state

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃（**前置未完成——剩下的是前置①的新舊兩套並行比對**；前置②的分析排程已於 2026-08-20 上線，母體不再是 blocker，見下方） |
| 優先度 | 中 |
| 分類 | Python / SR Zone / 決策邏輯 |
| 建立日期 | 2026-08-18 |
| 來源 | 同 T-048（SR Zone 狀態持久化，已於 2026-08-20 完成並收斂），階段 5～6 |

**範圍**：Market State 改讀 Lifecycle 而不再自己重判 Event；接著 Bias /
Daily Confirmation / Reclaim / Event Sequence / Final Entry 全部改讀同一套 state。

**依使用者確認，本筆先只列方向與驗證門檻，細節等看過真實資料形狀再寫。**

#### 從 T-048 交接過來的項目（2026-08-20 收斂時移入）

T-048 已完成並收斂，身分層／事件鏈的現況規格見
[`sr-zone-scoring.md`](./sr-zone-scoring.md)「Zone 身分與 ZoneMatcher」與「事件層：鏈的
身分與三段關聯決策」，schema 見 [`database-schema.md`](./database-schema.md)。
它明確延後、指名由本筆承接的有四項（第 5 項的老化單位**已於 2026-08-20 修好並收斂**，
保留在此供閱讀脈絡）：

1. **`ZoneScore.zone_uid` 仍未接上**（Python 端在分析當下拿不到身分）。要餵得動 matcher
   就得給它「上一次的 zone 清單」，而 Python 目前唯一的跨次狀態通道是 Go 傳進來的
   `previous_event_states`，沒有 `previous_zones`——**要改 `/sr-zones` 的 request contract**。
   T-048 階段 E 定案延後的理由是「它現在沒有讀者」：唯一的候選消費者是把
   `event_engine._zone_key()` 換成 uid，而那會改變 `market_event_states.event_key` /
   `zone_key` 與 carry-forward 的比對面，與本筆的三段關聯決策重疊，是獨立的一階。
   **本筆若要動 `_zone_key()`，這兩件事必須一起決定。**
2. **兩個新事件（`SUPPORT_RETEST_HELD` / `RESISTANCE_BREAKOUT`）的 `resolves` 是空的。**
   `resolves` 會把既有 family 改成 `RESOLVED`／`active=False`，那是決策可見的改變。
   「壓力突破是否 resolve 支撐側事件」本身是個真問題（現行
   `EVENT_FAMILY_LIFECYCLE_RULES` 全是 `SUPPORT_*` 與 `VOLUME_CONTEXT`，沒有壓力側先例），
   但只有在事件真的接進決策之後才有意義。
3. **`evaluation.py` 的 `market_event_types` 分層鍵會多出新型別**，影響 replay／
   evaluation 的分層可比性，不影響 `stock_sr_decisions`。非阻斷，但做分佈比較前要先處理，
   否則新舊兩批的分層對不起來。
4. **新舊兩套並行比對還沒做**（見下方前置①）。
5. ~~同一個交易日重複分析會讓事件提早老化到 `EXPIRED`。~~ **已解決**：
   `age_bars` 已改成依「K 棒推進」而不是「被 carry 的分析次數」（2026-08-20 上線）。
   現況規格見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「老化的單位是『K 棒推進』」
   （原記於 `issue.md` I-077，已收斂）。**本筆不必再處理這一項。**

#### 兩個前置條件，缺一不可

1. **新舊兩套狀態並行比對過一段時間。** T-048 本身已完成，但它的驗收做的是**回歸比對**
   （改動前後決策逐欄相同、身分層數字逐項重現），**不是**計畫書要求的並行比對
   （逐日比對新舊兩套的 active 事件集合，差異只能來自「分裂被正確合併」）。
   起點資料是 2026-08-19 那份落差量測（原記於 `issue.md` I-080，已收斂）：同一份 84 次
   分析裡，`event_instances` 的鏈數與當時 timeline 端點的 `(zone_key, family)` 組合數
   **雙向都對不上**——多出來的是 key 漂移拆開的鏈，少的是身分終止後的重生鏈。
   （端點已於 2026-08-20 改讀身分層，現況規格見
   [`sr-zone-scoring.md`](./sr-zone-scoring.md)「事件層：鏈的身分與三段關聯決策」。）
   ✅ **資料條件已具備**（前置②已於 2026-08-20 解除，母體見下）：立案時只有 21 個
   交易日、湊不出「一段時間」，現在不是這個問題了。
   ⬜ **但並行比對本身還沒執行**——這才是前置①目前欠的東西。
2. ~~**補分析排程**——「定期對 watchlist 產生 SR zone 分析」。~~
   ✅ **已完成（2026-08-20 上線）。這一項不再是 blocker。**

   ⚠️ **這一項服務的是前置①（並行比對），不是 replay。** 前置①要比對
   `event_instances` 與 timeline 端點的鏈，那確實讀 `stock_sr_zone_analyses`；
   replay 讀的是 `candles`（2026-09-01 更正，見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「已知並接受的行為改變」）。

   立案當時 production live DB 的 `stock_sr_zone_analyses` 只有 **4 檔 / 20 次分析**
   （2026-08-13 記錄、2026-08-18 再次確認未增加），而本筆會同時改動 Bias、進場、
   事件序列——**比 T-044 那次影響面大一個量級**，不能用「428 支測試全綠」當證據交付。

   排程上線後母體已經長起來（**dated evidence，不要改寫成無日期常數**——
   watchlist 檔數會變，產出是「每交易日約 watchlist 檔數 × 2 筆」）：

   | 時點 | 檔數 | 分析次數 |
   |---|---|---|
   | 2026-08-13 / 08-18 | 4 | 20 |
   | 2026-08-28 | 11 | 144 |
   | **2026-08-31** | **11** | **155** |

   注意當時那個 **4 檔 / 20 次** 是 production live DB 的自然母體；T-048 收斂時使用的
   **4 檔 / 84 次** 是 isolated/as-of 階梯驗證 fixture，用來證明回歸與身分層寫入，
   不能替代本筆需要的 production 分佈比較母體。

   這個排程已於 2026-08-20 獨立成
   分析排程（原記於 `todo.md` T-052，已於 2026-08-31 收斂；在那之前沒有任何 todo 在追，
   只散見於 T-045 與本筆的討論段落）。它本身有成本（每檔都要跑一次 Python scoring，
   記憶體限制見 `sr-zone-scoring.md`「規模上限」），要獨立評估。

#### 驗證門檻（現在就定，避免事後放寬）

`MODE=replay scripts/run-evaluation.sh` 對真實資料比對 `final_entry_state` /
`lifecycle_phase` / `market_bias` 的分佈變化，且 **cohort 必須命中本筆改動到的路徑**。
在達到這個門檻之前，本筆不應開始實作階段 6。

⚠️ **門檻的措辭已於 2026-09-01 修正**（原文是「母體要足以做分佈比較」）。兩件事要分清楚：

* **replay 的母體是 `candles`，不是 `stock_sr_zone_analyses`**（`run_decision_replay()`
  → `_load_db_sources()`）。日 K 一直都夠，「母體不足」對 replay 從來不成立。
* **真正會擋住結論的是「cohort 有沒有命中被改動的路徑」**，而那跟母體大小是兩回事。

**這一條是從 T-044 的教訓來的，而那個教訓在 2026-09-01 才真正學到**：I-074 的 replay
當天跑完了，200 列、cohort 逐項核對一致，**三個欄位零差異**——但**符合觸發 predicate 的
列數是 0**，所以那個 run 回答不了「影響多大」。**一個形式上完成、實際上零觸發的驗證，
比沒做更危險**，因為它看起來像結論。本筆影響面更大（同時改 Bias、進場、事件序列），
更不能只看「跑過了、分佈沒變」。

---

### T-054：用 Redis 降低 Python 端 SR Zone 分析記憶體？——評估結論：不採用

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃（評估已完成，結論為**不走 Redis**；下方「可行的槓桿」待決定要不要做） |
| 優先度 | 低 |
| 分類 | Python / SR Zone / 效能 |
| 建立日期 | 2026-08-21 |
| 來源 | 使用者觀察「每次分析記憶體用量會增加」，要求評估以 Redis 外移資料 |
| 相關 | [T-047](#t-047sr-evaluation-串流化解除全市場的記憶體上限)（批次路徑的記憶體上限） |

#### 結論

**Redis 在 `/sr-zones` 這條路徑上沒有可外移的東西，不採用。**
實測 `python-server` 穩態 RSS 約 **254MB，其中 253MB 是直譯器＋套件＋模型**，
單次分析的資料只有約 **16KB**（400 根 K × 5 欄 × 8B）。Redis 搬得走資料，
搬不走 import。

另外，「每次分析記憶體用量會增加」**不是洩漏，是暖機**：前 3 次分析從 140MB 爬到
255MB 之後就持平，連續 75 次分析後反而微降。

#### 量測一：`/sr-zones` 連續 75 次（dev stack，postgres，`limit=400`，4 檔輪流）

RSS 取容器內 PID 1 的 `VmRSS`（不含 page cache），每次分析後取樣。

| 分析次數 | RSS | 說明 |
|---|---|---|
| 0（idle，模型已載入） | 139.6 MB | 呼叫過 `/sr-scoring/model-status` 後的基線 |
| 1 | 166.8 MB | +27 MB |
| 2 | 167.2 MB | 幾乎不動 |
| 3 | 259.2 MB | +92 MB，暖機完成 |
| 4～75 | 253.7～259.2 MB | **持平**，末段 254.1 MB（比峰值低） |

單次分析耗時 6.9～10.7 秒。**瓶頸是 CPU 不是記憶體**，與
[`sr-zone-scoring.md`](./sr-zone-scoring.md)「規模上限」對 evaluation 的結論一致。

RSS 不會退回 140MB，是因為 CPython／glibc 不把釋放的 arena 還給 OS，加上
`shap` 是**延遲 import**（`evidence.py` 的 `_shap_available()` / `_build_explainers()`
都在函式內 `import shap`），所以它的成本要等第一次真的產 evidence 才付。
這就是使用者觀察到的「每次分析都在增加」——它有上界，且上界就是下面那張表的總和。

#### 量測二：記憶體到底花在哪（同一個 image，拋棄式 container，`--memory=320m`）

| 階段 | 累積 RSS | 增量 |
|---|---|---|
| bare interpreter | 7 MB | — |
| + numpy | 23 MB | +16 |
| + pandas | 64 MB | +41 |
| + sqlalchemy | 79 MB | +15 |
| + sklearn | 158 MB | **+79** |
| + lightgbm | 161 MB | +3 |
| + shap | 221 MB | **+60** |
| + fastapi / uvicorn | 238 MB | +17 |
| + `joblib.load(sr_scoring_v4.joblib)` | 253 MB | +15 |

同一支探針**跳過 `import shap`** 時停在 **181 MB**——所以 shap 連同它拉進來的
相依套件實際佔 **72 MB**。

模型本身很小：檔案 4.2MB，`explanation_background` 只有 `(32, 15)` = 3,840 bytes。
**SHAP 的成本在 import，不在資料。**

#### 為什麼 Redis 幫不上忙

1. **沒有資料規模可以外移**。254MB 裡真正屬於「這次分析的資料」的部分是 16KB 等級。
   把它放進 Redis，Python 端省下的量小到量不出來。
2. **省不掉的那 253MB 依定義不能外移**。pandas / sklearn / shap 的 module 物件與
   原生庫必須留在會用到它們的行程裡；模型要拿來 `predict_proba` 就得是反序列化後的
   Python 物件。存進 Redis 只是多一份序列化拷貝，用的時候還是要載回來。
3. **Redis 與 Python 在同一台 host**。這台只有 2GiB，`redis` 是 `docker-compose.dev.yml`
   的服務、跟 `python-server` 共用同一份實體記憶體。把 X MB 從 Python 搬到 Redis，
   host 總用量不變（還多了 redis-py client 與序列化緩衝）。
   Redis 要能真的降低本機壓力，前提是它跑在**別台機器**上——目前不是這個架構。

批次路徑（`run_evaluation`）也一樣：全市場情境下最大的一塊確實是原始 frames（約 220MB），
但 T-047 已經給出對的解法——**逐檔算完 profile 就釋放 frame** 的串流化。
Redis 版本要付出同樣的峰值（用的時候還是要載回 pandas），外加序列化成本與 Redis 自己的 RSS。
串流化嚴格優於 Redis。

#### 可行的槓桿（真的想降記憶體時做這些）

| 手段 | 省下 | 代價 | 需要改程式嗎 |
|---|---|---|---|
| **A. 關掉 SHAP evidence** | **72 MB（253→181，−28%）** | evidence 降級為 rules only，前端 badge 顯示「rules only」；規則式分數與機率不受影響 | **不用**。`config.py` 已有 `SR_SCORING_EVIDENCE_ENABLED` 環境變數覆寫，compose 加一行即可，可逆 |
| B. 把 SHAP 隔到獨立子行程，用完回收 | 同 A，但保留 evidence 功能 | 每次分析多一次 fork ＋ import 成本（shap import 本身就要數秒），熱路徑延遲會明顯變差 | 要，且動到 `evidence.py` |
| C. 批次路徑串流化 | 見 T-047 | 見 T-047 | 見 T-047 |

A 是唯一「零程式碼、立刻可逆、省下四分之一」的選項。
`build_evidence()` 的 `shap_ready = bool(evidence_enabled) and _shap_available() and ...`
會短路，關掉時 `_shap_available()` 根本不會執行，shap 因此永遠不被 import。

**本評估不建議現在就關**：dev 穩態 254MB 對 512m 的 `mem_limit` 還有一倍餘裕，
沒有實際壓力就沒有理由犧牲 evidence。這一列是「真的撞到上限時先拉這根桿」的備案。

#### 順帶發現（待確認，不屬於本評估範圍）

`docker stats` 顯示 **live stack 的 `stock_trading-python-server-1` 啟動 2 分鐘就到 323MB**，
比 dev 的穩態 254MB 高約 70MB。live 開了 `SR_ANALYSIS_ENABLED`，
可能是排程分析的併發或 `SR_ANALYSIS_LIMIT=400` 下 zone 數較多所致，但沒有查證。
若之後要收 `mem_limit`，要先量 live 的實際穩態，不能拿 dev 的數字外推。

#### 驗證方式

重跑量測一即可（容器外對 `http://127.0.0.1:18001/sr-zones` 連續打，
每次後 `docker exec … grep VmRSS /proc/1/status`）。
判準是**穩態是否收斂**，不是單次峰值——單看前 3 次一定會看到成長。

---

### T-058：除權息端點無法在 test 以外覆寫，dev 驗不了公司行動同步

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃 |
| 優先度 | 低 |
| 分類 | Go / 可測試性 / 驗收流程 |
| 建立日期 | 2026-08-24 |
| 來源 | 公司行動同步分片改造的 dev 驗收（2026-08-24） |

`YahooDividendClient` 的端點是檔案內的 const `yahooDividendURL`
（`internal/market/yahoo_dividend.go:21`），只有一個**未匯出**的 `baseURLForTest`
可以覆寫，給單元測試用。`yahoo.base_url` / `YAHOO_BASE_URL` 管的是**另一個端點**
（盤中報價的 `FinanceChartService.ApacLibraCharts`），不是這一個。

後果：**在 dev stack 上驗 `corporate_action_sync` 一定會打到真實 Yahoo。**
2026-08-24 驗公司行動同步分片時，FinMind 可以用 `FINMIND_BASE_URL` 指到本地 stub，
Yahoo 那半只能照打真實 API（實際寫進 dev 的 35 筆 `2330` 除權息就是真的）。
規模一大就變成「驗收動作本身在對外部服務施壓」。

可能作法（擇一，實作前要先確認）：

* 加 `yahoo.dividend_base_url`（預設空＝走現行 const），只在 dev/測試環境設。
* 或把 `baseURLForTest` 改成匯出的設定入口，由 `main.go` 依 config 注入。

**不做的理由也要一併評估**：多一個設定就多一個「線上被設錯就靜默打到別的地方」的面。
現況的 const 至少不可能被誤設。所以這筆的價值取決於「dev 驗收這條路徑」有多常做——
若公司行動同步之後不再需要反覆驗，可以直接關掉這筆。

**相關**：`yahoo.rate_limit` 同時節流除權息逐檔同步這件事已寫進 `backend/config.yaml`
的 `yahoo:` 段與 [`architecture.md`](./architecture.md) 的公司行動同步節
（原記於 `issue.md` I-085，已收斂）。

---

### T-061：`sr_zone_verify` 的排程層驗收補不齊——verifier 是具體型別，無法 stub

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃 |
| 優先度 | 低 |
| 分類 | Go / Scheduler / 測試 |
| 建立日期 | 2026-08-25 |
| 來源 | 收盤驗證窗口改成「時間窗口」那輪（2026-08-25 收斂）的 code review；**承接該輪計畫書「測試與驗證策略」第 2 點**，那一點當時未完成、也未計入該輪的完成範圍 |

`runSRZoneVerification` 取到清單之後會逐筆呼叫 `s.srZoneVerifier.Verify(...)`，
再把 `len(analyses)` 當成 `symbols_total` 寫進 `job_runs`。**這兩件事目前沒有測試。**

現有的 `TestSRZoneVerifyUsesConfiguredWindow` / `TestSRZoneVerifyFallsBackToDefaults` /
`TestSRZoneVerifyClampsMaxAnalysesToHardLimit` 都讓 stub 回**空清單**，只驗窗口參數
（`since` / `limit`）算得對不對，走不到迴圈。測試註解已寫明卡點：

```go
// analyses 回空，所以不會走到 Verify（srZoneVerifier 是具體型別、無法 stub）
```

`Scheduler.srZoneVerifier` 的型別是 `*analysis.SRZoneVerifier`（具體 struct），
沒有介面可以替換，所以測不到：

* **窗口內每一筆都真的被 `Verify` 到**（少驗一筆不會有任何跡象）。
* **`job_runs.symbols_total` 等於實際處理筆數**——這個數字正是
  [`architecture.md`](./architecture.md) 教人用來判斷「窗口有沒有被 `max_analyses`
  截斷」的依據，它本身沒被釘住。（`sr_zone_verify_devbench_test.go` 有斷言它，
  但那條要真的 postgres、預設 skip，不算日常保護。）
* **單筆 `Verify` 失敗只記錄、不中斷其他筆**（這條規則寫在函式註解裡，同樣沒有測試）。

**這段邏輯不是那輪改動的**：2026-08-25 把收盤驗證從「最近 N 筆」改成「最近 N 天」
那一輪，只換了清單來源（`List` → `ListRefsSince`）與 log 欄位，迴圈與 `finishRun`
一行都沒動（`git diff` 確認）。這是更早就存在的覆蓋缺口。

但那一輪的計畫書把「每一筆都被 `Verify`、`symbols_total` 等於實際處理筆數」列為
第 2 條驗收條件，是它自己承諾要驗、最後沒做到的。**本條目是把該承諾移交，不是註銷。**
（該輪已於 2026-08-25 收斂，現況規格見 [`architecture.md`](./architecture.md) 的
SR Zone Scoring 排程說明段。）

**可能作法（擇一，實作前要先確認）**：

* 在 `scheduler` 端定義最小介面（只含 `Verify`），`Scheduler` 欄位改吃介面，
  `main.go` 注入既有的 `*analysis.SRZoneVerifier`。比照 `SRAnalysisRunner` 的既有慣例。
* 或改用可跑的整合 fixture：真的建一份分析與 zone，跑完之後斷言 zone 的
  `status` / `broken_at` 有被更新。成本較高但連 `Verify` 的實際效果一起驗到。

**不做的理由 / 風險**：動 `Scheduler` 的相依型別屬於排程修改，照 CLAUDE.md 要先有
計畫書；而且 `sr_zone_verify` 是無條件註冊、每個交易日都會跑的 job，重構失手的代價
是整支排程靜默失效。優先度低是因為這段邏輯本身很久沒變過，不是因為它不重要。

---

### T-064：`structure_state` 中文標籤在前後端各定義一次，headline／badge 契約未定

| 欄位 | 內容 |
|---|---|
| 狀態 | 待規劃 |
| 優先度 | 低 |
| 分類 | 前端 / Python / SSOT 整理 |
| 建立日期 | 2026-08-26（**原為 `issue.md` I-097，2026-08-27 依分類移到本清單**——沒有證據造成錯誤呈現或交易語意改變，實質是 SSOT 整併與 dead-key 清理，屬維護性改善。**編號 I-097 不回收**） |
| 來源 | 0050 `2026-08-26` 分析內容的逐項核實 |

#### 現象

同一組 `structure_state` 的中文對照表**存在兩份**：

| key | Python `decision_engine.py:305` | 前端 `SRZones.svelte:596` |
|---|---|---|
| `NORMAL` | **`""`（空字串）** | **「結構正常」** |
| `SUPPORT_RECLAIM_CANDIDATE` | 支撐收復候選 | 支撐收復候選 |
| `SUPPORT_RECLAIM_CONFIRMED` | 支撐收復確認 | 支撐收復確認 |
| `SUPPORT_RECLAIM_INVALIDATED` | 支撐收復失效 | 支撐收復失效 |
| `BREAKDOWN` | 短線結構跌破 | 短線結構跌破 |
| `RECOVERY_CANDIDATE` | **沒有** | 短線測試支撐 |
| `RECOVERY` | **沒有** | 短線收回支撐 |
| `RECOVERY_INVALIDATED` | **沒有** | 短線結構轉弱 |

**兩份字典確實不同，但前一版直接稱為「已漂移」證據不足**（2026-08-27 再核實）：

1. `NORMAL=""` 用在 Python 組合 **Market Regime headline** 時省略冗字；前端
   badge 顯示「結構正常」。兩個位置目的不同，可能是刻意的摘要層次，不宜未定契約就判 bug。
2. 前端多三個 `RECOVERY_*` key，而目前 live `market_regime.structure_state` 的全歷史
   分佈確實是 0 筆；但刪除前仍要確認舊 API payload／fixture／保存報告的相容需求，
   不能只因 live 為 0 就直接稱為死 key。

#### 兩份各自流向不同的畫面位置

* Python 的 `structure_label` 進 **`market_regime.label` headline**
  （`:329～337` 組合 label），**不是** `confidence_explanation`；前一版資料流寫錯。
* 前端的 `structureStateText` 用在 **`market_regime.structure_state` 的 badge**
  （`SRZones.svelte:2154`）。

所以同一頁會同時看到 Python headline 與前端 badge。對 `NORMAL` 而言，headline 省略
「結構正常」、badge 明示它；這是兩層呈現，但目前沒有證據證明使用者會讀成互相矛盾。

#### 處理方向（**擇一，未定案**）

**A. 以 Python 為單一來源**：Python 額外輸出 `structure_state_label` 欄位，前端 badge 只搬值；
`market_regime.label` 仍可保留「NORMAL 時省略」的 headline 組合規則。

* 與既有慣例一致——`role_label` / `tier_label` / `market_bias_label` / `action_label`
  等都已經是「Python 產生標籤、前端只搬」的形狀。
* 需要處理 `NORMAL` 的空字串：要嘛給它一個實際的詞，要嘛明確定義「空字串＝不顯示」。

**B. 以前端為單一來源**：Python 不再組中文，說明文字改用結構化欄位由前端組裝。

* 改動面較大，且與上述既有慣例相反。

**傾向 A，但先補契約測試**：同一 state 的 label 只能在一處定義；headline 是否省略
NORMAL 是另一條 presentation rule，不要混成字典值。`RECOVERY_*` 三個 key 則先搜尋
歷史 payload／fixture 的消費情況，確認不需相容後再刪除。

#### 核實（2026-08-27）：相容性查核已結案，`RECOVERY_*` 可以安全刪除

上面要求的「先搜尋歷史 payload／fixture 的消費情況」已做完，三個方向都查了：

| 查核 | 結果 |
|---|---|
| `_structure_state()` 的**全部**回傳值（窮舉） | 只有 `BREAKDOWN` / `NORMAL` / `SUPPORT_RECLAIM_{CANDIDATE,CONFIRMED,INVALIDATED}` 五個——**產不出 `RECOVERY_*`** |
| 原始碼／fixture 的消費者 | 只有 `SRZones.svelte:598-600` 的**定義本身**（三個 key 分別在 598／599／600），以及 `backend/internal/ui/dist` 的**編譯產物**（同一份原始碼）。**沒有任何測試或 fixture 消費它們** |
| live 歷史 payload（**兩張表都查，2026-08-27 擷取**） | 見下方查詢與數字；**兩張表的 `RECOVERY_*` 都是零筆** |

**live 統計的出處與可重現查詢**（2026-08-27 擷取，**兩張表數字不同是正常的**——
並非每筆分析都會寫出 decision 列）：

```sql
-- 分析表（111 列）
SELECT decision_summary->'market_regime'->>'structure_state', count(*)
FROM stock_sr_zone_analyses GROUP BY 1;
--  NORMAL 55 / SUPPORT_RECLAIM_CANDIDATE 40 / SUPPORT_RECLAIM_CONFIRMED 16

-- 決策表（104 列）
SELECT decision_summary->'market_regime'->>'structure_state', count(*)
FROM stock_sr_decisions GROUP BY 1;
--  NORMAL 53 / SUPPORT_RECLAIM_CANDIDATE 37 / SUPPORT_RECLAIM_CONFIRMED 14
```

**兩張表的 `RECOVERY_CANDIDATE` / `RECOVERY` / `RECOVERY_INVALIDATED` 都是 0 筆。**
（原本只寫「全部 111 筆分析」而沒寫表名與欄位，導致無法重現——
review 時用 `stock_sr_decisions` 查得 104 筆，兩個數字其實都對。）

⚠️ **刪除前要確認的是「哪一個欄位」，不是「哪一個字串」**：Python 確實有
`short_term_regime = "RECOVERY"`（`decision_engine.py:315`），前端也另有
`shortTermRegimeText` 在處理它。**兩者名字像、欄位不同**——
grep 到 `"RECOVERY"` 不代表 `structureStateText` 的那三個 key 還活著。
這正是雙真相源最容易誤判的地方，也是本筆值得修的理由之一。

**順帶一提**：`BREAKDOWN` 與 `SUPPORT_RECLAIM_INVALIDATED` 這兩個**產得出來但至今沒出現過**
的值，其 label 兩邊是一致的，不在本筆的漂移範圍內。

---

### T-080：RR 策略計算與試單風控規劃書

| 欄位 | 內容 |
|---|---|
| 狀態 | 規劃中（v5 已展開人工判斷工具六項工項；策略參數與正式實作方案待裁決） |
| 優先度 | 中 |
| 分類 | 策略／RR／Portfolio 風控 |
| 建立日期 | 2026-11-05 |
| 來源 | 使用者要求：另案集中規劃 RR 策略計算，以及試單上限、頻率與總曝險；案名、範圍及落檔方式已確認 |
| 規劃書 | [`plans/t080-rr-strategy-and-probe-risk-controls.md`](./plans/t080-rr-strategy-and-probe-risk-controls.md) |

既有持倉分析已有單檔金額／預計風險上限，無持倉時試單建議為完整允許股數的 50%；這是現況，並非本案已核准的未來參數。
試單頻率、同股冷卻、連虧暫停新增建議及跨股總曝險估算，集中在規劃書列為待設計與待裁決事項；需要可靠的人工紀錄，資料不足時須標示無法判定。
v2 已補入風險政策與資料估計的分工、各參數取得方式、預算反推股數、時序驗證／過度調參防範，以及 I-129 資料重用的限制；建議先評估股數風險預算、交易機會去重及整體風險上限。
v3 另加入按帳戶淨值或預計投入資金百分比計算試單額度、分層配置及金額／風險雙重上限；資產基準、更新時點、累計占用與額度縮減處置留待開發討論，尚未核定比例或變更現行設定。
v4 依使用者確認收斂為人工判斷工具，保留六項工項：計算規格與精度、資料品質、部位／曝險試算與提示、人工紀錄檢核、建議可追溯性及離線驗證。券商送單、交易額度預留／原子扣抵、成交回報／自動對帳及自動交易控制已移出本期，沿革保留於規劃書「3.6」。產生建議不扣款、不預留額度，也不當成已成交。
v5 已於規劃書「3.5.1」～「3.5.6」逐項補入目的、輸入與建議行為、資料不足／異常處理、候選驗收案例及待裁決交付，供開發討論與估工；沿用人工判斷範圍，工程驗證與策略效益分開驗收，首版取捨及正式實作仍待確認。

本案關聯 I-129（現況規格見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「進場許可的 RR 判斷看 execution gate」），沿用其 RR 與進場許可的一致性邊界；I-129 退回等待確認的放寬方案，不能因本案新增風控而直接恢復試單。
**分工（2026-11-10 使用者裁決）**：量測工具的口徑與輸出由 [`issue.md`](./issue.md) I-130（R2～R4）、時間外驗證由 T-002（R1）負責；本案負責策略的使用方式——成本假設、可接受進場價格、失效提示與試單參數——並拿那兩項的量測成果裁決，⛔ 不在本案修改量測工具。**先後**：量測用的成本情境由 I-130 在量測前先確認一版，⛔ 不必等本案全部完成；本案再拿 I-130 的結果評估策略。本案要換成本假設時，就是新的成本情境版本、另出報告，⛔ 不覆寫既有報告。
後續先核對分析入口與人工資料來源、裁決風險政策與校準方法，再依證據裁決策略參數，完成正式方案 review 後進入實作；目前交付為案件與規劃書紀錄。


---

### T-081：三層資產配置與動態再平衡規劃書

| 欄位 | 內容 |
|---|---|
| 狀態 | 規劃中（v1 需求集中紀錄已建立；2026-11-24 完成現況盤點（規劃書 2.1），六項資料與帳務缺口待裁決是否另立條目；2026-12-07 使用者補充需求（規劃書 3.1：分層照舊、長期投資層看部位水位、短期波動層 ROR＋RR、漲過水位後減碼回收現金，依賴現金帳）；三層規則、配置比例、商品範圍與正式實作方案待裁決） |
| 優先度 | 中 |
| 分類 | 資產配置／分層策略／再平衡／人工判斷工具 |
| 建立日期 | 2026-11-05 |
| 來源 | 使用者確認：另案處理核心、長期投資、短期波動三層配置，各層獨立判斷，隨時間／價格／持有金額與比例提出調整及風險評估 |
| 規劃書 | [`plans/t081-layered-asset-allocation-and-rebalancing.md`](./plans/t081-layered-asset-allocation-and-rebalancing.md)（第十節補首版可行性與共同審查事項） |

本案獨立於 T-080，不擴充或改寫其 RR／試單範圍。三層各自定義持有目的、資料需求、週期與加減碼／退出條件，再由整體配置層協調共同資金、集中及重疊曝險。
動態比較維持現況、加減碼、退出、保留現金及轉投其他商品，呈現調整前後比例／金額、風險、成本與資料限制；不預設改買商品就一定降低風險。
同商品跨層須分開標記並合併計算曝險，層別合計與已登錄持倉一致；跨層轉移須保留理由及紀錄，不能把短期失敗交易自動改稱長期或核心。

現有 position 是 `portfolio_id + symbol` 的合併 AVG projection，層別與損益歸因、資金／投資研究資料及非股票商品能力須先盤點，不能推定已有三層帳本。
本期只提供人工判斷建議，不做自動下單、委託追蹤、資金預留或自動換倉；本次交付為案件與規劃書，參數與正式實作方案待 review／裁決。
