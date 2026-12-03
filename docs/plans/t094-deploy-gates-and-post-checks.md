# T-094 計畫書 v1.5：`deploy.sh` 內建部署閘門、回滾清單的歸屬與部署後驗證

> 狀態：v1.5（2026-12-03，併入 v1.4 review：`down` 前寫入失敗也依實際標記接手、備份檔的開檔與重導向放進受限子程序、時段尾端預留寫標記的時間），**2026-12-03 複審通過；同日實作、四輪實作複審通過，16:55 換上 live；待第一次用新版部署之後收斂**（複審的兩個 P3 在實作時修正，記在版本紀錄；實作的偏差見第八節）。對應：`docs/todo.md` T-094。
> 來源：T-093 計畫書 review（2026-12-02）指出 `deploy.sh` 在 `down` 之前⛔ 不複查時段與執行中的排程；2026-12-03 使用者要求把每次部署都手寫的檢查
> （部署前的閘門、回滾前的核對、部署後的驗證）併進本案，改由 `deploy.sh` 自己做。
> 使用者裁決（2026-12-03）：① 時段用**固定的可部署時段**（⛔ 不解析 cron）；② 提供時段外部署的參數，但**必須寫理由**，「有排程正在跑」⛔ 不可略過；
> ③ 部署後驗證沒通過時 **rc 非 0、印出回滾指令**，⛔ 不自動回滾。

## 一、目標與不做的範圍

**目標**：之後的上版指令縮成「業務前提的確認（例如前一案的觀察通過）＋`./deploy.sh`＋功能面的判讀」，不再每次手寫盤點、閘門、回滾前核對與部署後確認。

1. **A. 部署閘門**：開始前與 `down` 之前各檢查一次，不成立就停在 `down` 之前（服務照常運作）。
   * 工作表：`job_runs` ⛔ 沒有 `running`；`chip_sync_jobs`、`market_backfill_jobs`、`sr_scoring_train_jobs`、`sr_evaluation_jobs` ⛔ 沒有 `pending`／`running`
     （`backtest_jobs` 沿用 T-084 的檢查）。⛔ 不可略過。
   * 部署時段：固定的可部署時段，加上**各路徑最晚可停機的時點**（第三節 3.1；review P2-1）。可以用 `--outside-window 理由` 略過，只略過時段這一項。
   * 收盤批次：`after_close` 的時段只核對**當天最新一輪**收盤與它尾端的 `sr_zone_verify`（3.1；review P2-2）。
   * 舊 backend 最近的 log ⛔ 沒有 `job_runs start failed`（有紀錄寫不進去、但工作照跑的情況；3.2；review P2-4）。
2. **B. 回滾清單的歸屬**：一般的 `./deploy.sh --rollback` 只接受「最近一次**寫到回滾清單**的部署」的清單。
   最近一次部署在寫清單之前就停下時，`--rollback` 拒絕並要求明確指定，⛔ 不會在不知情時退回更舊的版本。
   **未完成標記有復原優先權**（3.4；review P2-3）：上一次部署在 `down` 之後沒有完成時，新的部署嘗試⛔ 不會蓋掉它的身分，回滾照未完成標記與清單進行。
3. **C. 部署後驗證**：現有的最終檢查通過之後再驗：backend 的 log、設定、schema 檢查、前端入口、**被這次重啟回收成 `aborted` 的排程與回收失敗**（review P2-4）。
   不成立就 rc 3、印出不成立的項目與 `./deploy.sh --rollback`。
4. **D. 紀錄與摘要**：每次部署的開始、時段判斷（含略過的理由）、回滾清單、結果寫進 `.deploy-history`；**時段外部署的理由要先寫進去才放行**（review 的紀錄策略）。
   部署結束印一段固定格式的摘要，可以直接貼回計畫書。
5. **人工程序保留**：部署期間⛔ 不從前端或 API 手動觸發排程與回測（工作表檢查擋不住「最後一次查詢之後才開始」的工作；review P2-4）。`deploy.sh` 開始時印出這條提醒。

**不做的範圍**

* ⛔ 不解析 cron、⛔ 不讀 live 容器的 `*_CRON` 算下一次觸發（使用者裁決①）。排程時刻改了（例如 T-093、T-076）就要一起改可部署時段，規則寫進 `development-workflow.md`。
* ⛔ 不自動回滾（使用者裁決③；沿用 T-092「⛔ 沒有自動回滾」）。
* ⛔ 不做功能面的判讀：訊號量級、排程實際觸發、某支 job 的結果（例如 I-140 F 段、T-093 的觸發驗收）仍由人工查詢。
* ⛔ 不改回滾清單 `.deploy-rollback` 的格式（`read_manifest` 嚴格要求 5 行；改格式會讓回滾的核對規則跟著變）。時段外部署的理由寫進 `.deploy-history`，⛔ 不寫進回滾清單
  （跟裁決②提問時說的「寫進回滾清單」不同，review 時確認）。
* ⛔ 不動 migration、備份、試跑、未完成標記的規則（T-087、T-092）。例外（都是為了讓 3.1 的停機預算有硬上限、恢復的判定涵蓋排程器）：
  * 狀態檔的寫入（未完成標記、`.deploy-db-after`、備份檔的收尾與前置檢查）加上逾時（v1.4、v1.5），內容與格式⛔ 不變，逾時算寫入失敗；
  * 備份的開檔（v1.5，v1.4 review P2-2）：現行由外層 shell 先建立 `.partial`（`set -C` 的 `: >`），`pg_dump` 的輸出重導向與 `pg_restore -l` 的輸入重導向也由外層 shell 開檔，
    開檔卡住時外層的 `timeout` 還沒開始計時。v1.5 改成「建檔（`set -C`、`umask 077`）＋開檔＋`docker exec … pg_dump`」整段在 `timeout -k 10 "$BACKUP_TIMEOUT_SEC"` 底下的同一個子程序裡做
    （子程序用 `exec` 開檔、再執行 docker）；`pg_restore -l` 同樣在 `timeout -k 5 300` 底下的子程序裡開檔。檔名規則、⛔ 不覆寫、讀回核對都⛔ 不變；
  * `compose down`、`compose up` 加上逾時（v1.2），逾時的處理跟現行的「down 失敗」「up 失敗」相同；
  * `down` 之後到恢復之間、以及回滾路徑上，現在只用 `timeout`（沒有 `-k`）的 docker／compose 呼叫一律改成 `timeout -k 5`（v1.3）：
    套用後的 `-migrate=status`、readiness 裡的 `compose ps`／`docker inspect`／`compose exec`、回滾核對 compose 那邊 DB 的 `compose run`；
  * final_check 多一步「新容器的排程器已啟動」（v1.3，3.1）。
* ⛔ 不動 python 服務的檢查範圍（final_check 已有 `/health`、RestartCount、image）。

## 二、現況（2026-12-03 讀碼）

* 部署流程：preflight（設定、git、env_file、Redis、回測第一次）→ JWT → 拿部署鎖、未完成標記、三個服務健康、留回滾目標 → pull → build → 設定檢查 →
  migration 的 5a～5c → **回測第二次** → 寫未完成標記 → `down` → 6a～6b → `up` → final_check → 解除標記。
* 部署鎖在第 3 步才拿（preflight 與 JWT 檢查在鎖外）；`--preflight` ⛔ 不拿鎖。
* `--rollback` 讀 `.deploy-rollback`，核對標籤、未完成標記、DB（腳本與 compose 兩邊），⛔ 不知道最近一次部署有沒有寫到清單。
  2026-12-02 的 review 用假 docker 重現過：部署在寫清單之前停下，接著跑 `--rollback`，會退回上一次部署之前的 image。
* final_check：backend readiness、python-server `/health`、三個容器 running、RestartCount 0、image 等於新 build 的。⛔ 不看 log、設定、前端。
* 人工補的部分（2026-12-03 的上版指令）：開始前盤點（工作表、今天的收盤批次、git、migration、`Config.Env` 雜湊、前端入口、記下部署前的 image）、
  閘門（時段 15:12～15:50、`daily_close`＋`sr_zone_verify` 成功、`running` 0）、回滾前核對（清單的目標等於部署前的 image、run_id 不是上一次的）、
  部署後確認（log 計數、`Config.Env` 雜湊不變、cron、前端入口、`schema check passed (read only)` 的 `required`、工作表、清單等於部署前的 image）。

## 三、設計

### 3.1 可部署時段與最晚停機時點（A；v1.1 依 review P2-1、P2-2，v1.2 依 v1.1 review 的兩個 P2 修訂）

新增設定（放在「要填的值」之後、帶預設值；live 換檔時⛔ 不用替換這幾行）：

```
# 可部署時段（台北時間）：每段「星期 開始-結束 恢復期限 [after_close]」，用 ; 分隔。
#   星期 1=週一…7=週日；時刻 HHMM。開始-結束：可以開始部署、也可以 down 的時段，從開始的 HH:MM:00 到結束的 HH:MM:59（含兩端）；
#   「可以 down」指的是**實際 down 的時刻**，最後判斷要預留寫標記的上限（v1.5）。
#   恢復期限：服務最晚要恢復的時刻（下一個排程之前）；實際 down 的時刻＋該路徑的停機預算⛔ 不能超過它。
#   after_close：當天最新一輪收盤與它尾端的 sr_zone_verify 都成功結束、而且⛔ 沒有其他輪重疊才算（見下方）。
DEPLOY_WINDOWS="1-5 1405-1450 1458;1-5 1512-1550 1850 after_close;6-7 0845-2350 2359"
DEPLOY_TZ="Asia/Taipei"
# compose down／up 的上限（秒；v1.2 新增，原本沒有上限）。逾時的處理跟 down／up 失敗相同
DOWN_TIMEOUT_SEC=120
UP_TIMEOUT_SEC=180
# 狀態檔（未完成標記、套用後的版本指紋、備份檔的收尾）每一次寫入的上限（秒；v1.4 新增，原本沒有上限）。逾時算寫入失敗
FILE_OP_TIMEOUT_SEC=5
```

* 預設值依據：平日 15:00 收盤批次、19:00 起晚間排程、週末只有 06:30／07:00 與 08:45 前的自動重跑（`architecture.md`「平日收盤後批次的時間」、`development-workflow.md`「部署時段在休市日」）。
  平日第一段的恢復期限放在 14:58（15:00 的 cron 觸發時 backend 要已經在跑）。

**停機預算（v1.2：照實際流程每一步的硬上限加總，由程式從同一組常數算出，⛔ 不另設一個估計值）**

預算的範圍是「最後一次時段判斷」到「最終檢查通過（服務恢復，**含排程器已啟動**）」。部署後驗證在服務恢復之後才做，排程照常觸發，⛔ 不算在預算裡。
每一步的上限都含 `timeout -k` 的寬限秒數（v1.3：這段期間的每個外部呼叫都有 `-k`，CLI 忽略 TERM 時也會在寬限之後被 KILL）；迴圈照最壞的輪數算（每輪＝等待＋一次查詢的上限）。

| 步驟 | 上限的算法 | 預設（秒） |
|---|---|---|
| 沒有 migration：狀態檔寫入 2 次（`down` 前的 `deploy stopped`、`up` 前的 `deploy starting`；v1.4 補齊） | 2 ×（`FILE_OP_TIMEOUT_SEC`＋2） | 14 |
| `compose down`（v1.2 新增上限） | `DOWN_TIMEOUT_SEC`＋10 | 130 |
| 有 migration：多出的狀態檔操作 5 次（v1.4 補齊：down 之後改 `stopped`、套用前改 `migrating`、寫套用後的版本指紋 `.deploy-db-after`、備份檔的收尾（`ln`、核對、刪 `.partial`、`stat` 包成一次）；v1.5 再加備份前的檢查（備份檔與 `.partial` 存不存在，包成一次）；`down` 前寫的是 `migrating` 而⛔ 不是 `stopped`，跟上一列的第 1 次相抵） | 5 ×（`FILE_OP_TIMEOUT_SEC`＋2） | 35 |
| 有 migration：down 之後查實例識別 | `BACKTEST_CHECK_TIMEOUT_SEC`＋5 | 20 |
| 有 migration：建立 `.partial` 並 `pg_dump`（v1.5：建檔與輸出的重導向都在同一個受限子程序裡，開檔卡住也在計時內） | `BACKUP_TIMEOUT_SEC`＋10 | 1810 |
| 有 migration：`pg_restore -l`（v1.1 漏算；v1.5：讀備份檔的輸入重導向也在受限子程序裡） | 300＋5 | 305 |
| 有 migration：正式套用 | `MIGRATE_OUTER_TIMEOUT_SEC`＋10 | 970 |
| 有 migration：停止確認 | 容器狀態 3 次 ×20＋`docker stop` 50＋`docker kill` 20＋cancel、terminate 各 20＋三段等待。每段等待（等待秒數 W＝`STOP_WAIT_SEC`、`CANCEL_WAIT_SEC`、`STOP_POLL_SEC`）＝ Q＋⌈W／P⌉ ×（P＋Q），P＝`STOP_POLL_SEC`、Q＝查詢上限（`BACKTEST_CHECK_TIMEOUT_SEC`＋5）。**⌈ ⌉ 是向上取整**（v1.4 明訂；現行迴圈在累計等待 < W 時再等一輪，P 不整除 W 時輪數是向上取整，用向下取整會少算） | 705 |
| 有 migration：套用後讀狀態（v1.3 加 `-k 5`）、查實例與指紋 | `CHECK_CONFIG_TIMEOUT_SEC`＋5＋2 ×20 | 165 |
| `compose up`（v1.2 新增上限） | `UP_TIMEOUT_SEC`＋10 | 190 |
| 最終檢查：backend readiness（v1.3 每個呼叫加 `-k 5`） | `READY_TIMEOUT_SEC`＋10（每個呼叫的上限被剩餘時間截短，最後一個呼叫最多再超出寬限） | 100 |
| 最終檢查：排程器已啟動（v1.3 新增） | `SCHED_READY_TIMEOUT_SEC`（預設 30）＋10 | 40 |
| 最終檢查：python-server `/health` | `PY_READY_TIMEOUT_SEC`＋10 | 70 |
| 最終檢查：三個服務的狀態 | 每個 2 次 docker 呼叫 ×20 | 120 |

* 合計（預設）：**沒有 migration 約 664 秒（約 11 分）**；**有 migration 約 4,674 秒（約 78 分）**。
  驗算：P＝5 時三段等待 320＋170＋45＝535；P＝7 時 263＋155＋47＝465（向下取整會算成 236＋128＋47＝411，少 54 秒）。實際的數字由程式算（實作時把上表寫成一個函式，測試核對它跟各步驟用的常數一致）。
* **最晚可停機的時點**（最後判斷的時刻）＝ min（該段結束的 HH:MM:59 − 寫標記的上限（`FILE_OP_TIMEOUT_SEC`＋2）、恢復期限 − 該路徑的停機預算）。
  v1.5（v1.4 review P3）：v1.4 只限制判斷的時刻，15:50:58 通過判斷、標記寫了 3 秒，實際 `down` 就落在 15:51；現在時段尾端也預留寫標記的上限，實際 `down` 一定在時段內。預設值算出來（判斷到秒）：

  | 時段 | 沒有 migration | 有 migration |
  |---|---|---|
  | 平日 14:05～14:50（恢復期限 14:58） | 14:46:56 | ⛔ 沒有（14:58 − 78 分早於 14:05）：這一段⛔ 不能部署有 migration 的版本 |
  | 平日 15:12～15:50 after_close（18:50） | 15:50:52 | 15:50:52 |
  | 週末 08:45～23:50（23:59） | 23:47:56 | 22:41:06 |

* **最後一次判斷緊貼在 `down` 之前**（v1.2；v1.3 移到寫標記之前）：順序是「第二次回測、工作表、log 檢查 → 讀三個新 image 的 ID →
  **時段與預算的最後判斷（只讀時鐘、⛔ 沒有外部呼叫）** → 寫未完成標記（有硬上限，計入預算）→ `down`」。
* **狀態檔寫入的硬上限**（v1.4，v1.3 review P2）：現行的寫入（暫存檔 → `mv -T` → 讀回核對）沒有逾時。v1.4 把 `down` 前後每一次狀態檔寫入（未完成標記、`.deploy-db-after`、
  備份檔的收尾）都放進 `timeout -k 2 "$FILE_OP_TIMEOUT_SEC"` 底下的子程序執行；逾時算寫入失敗，走現行「寫不進去」的停止分支
  （`down` 後：接手指令依當下標記，標記可能是寫入前或寫入後的值，`read_marker` 照讀）。
* **`down` 前的寫入失敗也依實際標記接手**（v1.5，v1.4 review P2-1）：寫入是「暫存檔 → `mv -T` → 讀回核對」，`mv` 成功、讀回逾時時回傳失敗，但標記**已經生效**；
  有待套用的 migration 時那是 `deploy migrating`，下一次部署會被擋、`--clear-incomplete` 也拒絕這個階段。v1.5 的處理：
  1. `down` 前寫入失敗（含逾時）時，先在有上限的子程序裡**刪掉這一次可能寫進去的標記**——只刪「內容是這個 RUN_ID」的標記（讀到別的 RUN_ID 或讀不懂就⛔ 不動），
     這時還沒 `down`、還沒動 DB，刪掉是安全的；
  2. 再讀一次實際的標記（有上限），依它給接手指令，**⛔ 不假設**寫入失敗就是「沒有標記」：
     ⛔ 沒有標記 → 不用恢復（服務照常運作）；`deploy stopped RUN_ID` → `./deploy.sh --clear-incomplete RUN_ID`；
     `deploy migrating RUN_ID` → T-087 的三步（`--confirm-migrator-stopped`、核對 schema 等於回滾清單記的基準、`--rollback --schema-checked`；服務還在跑舊 image，回滾走快速路徑，只改回 `latest`、⛔ 不重建）；
     讀不到或讀不懂 → 請人工查明，⛔ 不猜。
  3. 這一段（刪除＋重讀）也計入預算：各一次狀態檔操作的上限，但它只發生在「⛔ 沒有 down」的路徑上，⛔ 不會壓縮服務恢復的時間。
* 接手指令統一由一個函式產生（讀當下標記、帶「有沒有 down 過」），`down` 前後所有寫過標記之後的停止訊息都用它。
  `.deploy-last`、`.deploy-history` 的寫入在預算範圍之外（`started`／`manifest` 在 pull 之前、`done` 與 history 在恢復之後），也套用同一個上限，但⛔ 不計入預算。
  最後判斷不成立就停下，這時**還沒有寫標記**、服務沒動過，⛔ 不需要任何恢復（v1.2「清不掉標記」的情境因此不存在；v1.2 review P2-1 的第二個情境）。
* **排程器已啟動才算恢復**（v1.3，v1.2 review P2-3）：backend 的 HTTP 與排程器各自啟動（`main` 先回收孤兒紀錄、再各自啟動排程器與 HTTP），
  `/health` 只確認 DB 連得上，可能比排程器先成功。final_check 在 backend readiness 之後加一步：**新容器**的 log（`docker logs` 用 compose 查到的容器 ID，`timeout -k 5`）
  出現 `scheduler started`（排程器在所有 cron 註冊完、`cron.Start()` 之後才印），最多等 `SCHED_READY_TIMEOUT_SEC`（預設 30 秒，每 2 秒查一次）；
  同一次也確認 `cron register failed` 是 0（註冊在 `scheduler started` 之前完成）。不成立就跟 readiness 失敗一樣停下（標記保留 `deploy starting`）。
  這一步在預算內，所以恢復期限保護到的是「排程器已在跑」，⛔ 不只是「HTTP 有回應」。
* **逾時或失敗時誰接手恢復**（⛔ 沒有自動回滾，照裁決③）。v1.3 依 v1.2 review P2-1：**接手的指令一律依當下實際的未完成標記決定**，⛔ 不依停在哪一步推定。
  現行在有待套用的 migration 時，`down` 之前寫的就是 `deploy migrating`（T-092 實作複審：down 之後確認 DB 實例跟基準相同才改成 `stopped`），
  所以「有 migration 時 down 失敗」留下的是 `migrating`，一般 `--rollback` 會拒絕。v1.3 把 `down` 之後每一個停止訊息的接手指令都改成由標記產生（沿用現有的 `marker_hint`／`migrating_steps`），
  ⛔ 不再固定印 `./deploy.sh --rollback`：

  | 當下的標記 | 會出現在哪些情況 | 接手的指令 |
  |---|---|---|
  | ⛔ 沒有標記 | 最後判斷之前（含最後判斷）停下 | 不用恢復；下一個時段再跑 |
  | `deploy stopped RUN_ID` | 沒有 migration 時 `down` 失敗或逾時；有 migration 時 down 之後實例核對通過、備份或 `pg_restore -l` 失敗 | `./deploy.sh --rollback` |
  | `deploy migrating RUN_ID` | **有 migration 時 `down` 失敗或逾時**、down 之後實例變了、改不成 `stopped`、正式套用失敗或逾時、套用後核對不過 | 照 T-087 的復原分支，⛔ 不改：① `./deploy.sh --confirm-migrator-stopped RUN_ID`；② 唯讀核對 schema（`-migrate=status` 的版本指紋：⛔ 沒有開始套用時要等於回滾清單記的基準）；③ `./deploy.sh --rollback --schema-checked RUN_ID`。⛔ 不能用 `--clear-incomplete`（現行就拒絕這個階段） |
  | `deploy starting RUN_ID` | `up` 失敗或逾時、最終檢查（含排程器）失敗 | `./deploy.sh --rollback`（舊 image 能不能接受新 schema 照 T-092 的 DB 核對；套用過 migration 時核對的是套用後的指紋） |

  預算保證的是「每一步都在上限內**成功**時，服務（含排程器）在恢復期限前恢復」。某一步到了上限才失敗、由人接手時，可能越過恢復期限而漏掉下一個排程：
  恢復之後照 `development-workflow.md`「只改 live 的環境變數」的逐支判定補跑（v1.2 在那一節補上收盤批次 `daily_close` 的手動補跑端點），部署的訊息與摘要印出「恢復期限」與這條提醒。
* **平日的休市日**照平日的時段。當天的 `daily_close` 記 `skipped`（I-139）、尾端的 `sr_zone_verify` 照跑，`after_close` 接受 `skipped`。
* 判斷時刻用 `TZ=$DEPLOY_TZ date`（⛔ 不依賴主機時區）。格式不對（星期、時刻、恢復期限早於結束、旗標）就停下（⛔ 不猜）。

**`after_close` 的配對（v1.2 依 v1.1 review P2-2 修訂）**

v1.1 用「`id` 比收盤大的第一筆尾端」配對，兩輪交錯時會配到另一輪的尾端：A 輪先開始、B 輪接著開始，A 的 `sr_zone_verify` 在 B 收盤完成之前就成功了；
B 寫入 `success`、自己的尾端還沒建列時，A 尾端的 `id` 比 B 收盤大，v1.1 的查詢放行。v1.2 的規則：

1. **c**＝當天 14:55 之後開始的最新一輪 `daily_close`（`id` 最大）：`success` 或 `skipped`，而且已結束。
2. **v**＝`started_at` **不早於 c 的 `finished_at`** 的第一筆 `sr_zone_verify`（同一輪的尾端在收盤寫完結束狀態之後才開始）：`success`，而且已結束。
3. **⛔ 沒有其他輪重疊**：當天其他所有 `daily_close`／`sr_zone_verify`（c、v 以外，不限 14:55 之後）都要在 c **開始之前**就已結束；
   還沒結束（`finished_at` 是空的）、或結束時刻晚於 c 的開始，就表示有別的輪跟這一輪重疊或在它之後，**歸屬無法確認，⛔ 不放行**。

```
WITH c AS (SELECT id, status, started_at, finished_at FROM job_runs
           WHERE job_name = 'daily_close' AND started_at >= current_date + time '14:55'
           ORDER BY id DESC LIMIT 1),
     v AS (SELECT j.id, j.status, j.finished_at FROM job_runs j, c
           WHERE j.job_name = 'sr_zone_verify' AND c.finished_at IS NOT NULL AND j.started_at >= c.finished_at
           ORDER BY j.started_at, j.id LIMIT 1),
     o AS (SELECT count(*) AS n FROM job_runs j, c
           WHERE j.job_name IN ('daily_close', 'sr_zone_verify') AND j.started_at >= current_date
             AND j.id <> c.id AND j.id IS DISTINCT FROM (SELECT id FROM v)
             AND coalesce(j.finished_at, 'infinity') > c.started_at)
SELECT coalesce((SELECT status FROM c), '-') || '|' || ((SELECT finished_at FROM c) IS NOT NULL)::text
    || '|' || coalesce((SELECT status FROM v), '-') || '|' || ((SELECT finished_at FROM v) IS NOT NULL)::text
    || '|' || coalesce((SELECT n FROM o), 0)
```

通過的條件：輸出剛好一行，而且是 `success|true|success|true|0` 或 `skipped|true|success|true|0`；其他一律⛔ 不放行（含格式不對、查不到）。
PGOPTIONS 帶 `default_transaction_read_only=on`、`statement_timeout`、`timezone=$DEPLOY_TZ`。

* 這條規則比較嚴：同一天手動補跑過收盤（而且跟正式那輪重疊）時，`after_close` 那段就不成立，改用 14:05～14:50 或 `--outside-window`（理由寫明）。
* 已知的限制：尾端的開始紀錄寫不進去（`job_runs start failed`）時沒有 v → ⛔ 不放行（保守的方向）；3.2 的 log 檢查也會擋。

**檢查的時機**

1. 開始前（拿鎖之後、pull 之前）：不在任何時段（或 `after_close` 不成立）、也沒有 `--outside-window` → 停下。
2. 5b 讀到有待套用的 migration、而當下這一段來不及（現在＋有 migration 的停機預算超過恢復期限）→ **在試跑之前就停下**（⛔ 不浪費試跑的時間）。
3. `down` 之前（見上方「最後一次判斷緊貼在 `down` 之前」）：當下要在某一段內、`after_close` 成立（那一段要求的話；查詢在寫標記之前做）、而且「現在＋該路徑的停機預算 ≤ 該段的恢復期限」。
   可以落在另一段（例如 14:45 開始、15:13 才 build 完而收盤批次已成功），用那一段的條件。不成立就停下，訊息印出這一段最晚可停機的時點與下一個可用的時段。

* `--outside-window`：略過 1～3 的時段條件；**停機預算與恢復期限照樣印出**。
* `--preflight`：只**印出**時段判斷（目前在哪一段、兩條路徑各自最晚可停機的時點與預算，或不在任何時段），⛔ 不因時段而失敗（換檔前的試跑可能在時段外）。

### 3.2 工作表（A）

* 查詢（唯讀、有硬逾時，比照 `check_backtests` 的寫法與錯誤處理：查不到、逾時、輸出格式不對都算失敗）：

  ```
  SELECT (SELECT count(*) FROM job_runs WHERE status = 'running')
     || '|' || (SELECT count(*) FROM chip_sync_jobs WHERE status IN ('pending','running'))
     || '|' || (SELECT count(*) FROM market_backfill_jobs WHERE status IN ('pending','running'))
     || '|' || (SELECT count(*) FROM sr_scoring_train_jobs WHERE status IN ('pending','running'))
     || '|' || (SELECT count(*) FROM sr_evaluation_jobs WHERE status IN ('pending','running'))
  ```
  輸出要剛好一行五個數字，全部是字串 `0` 才通過；不是 0 時印出是哪一張表與 `job_runs` 裡 `running` 的 `job_name`（只印名稱與開始時間）。
* 跟回測檢查放在同兩個位置（preflight 的最後、`down` 之前）。`--preflight` 也會因此失敗（跟回測一樣）。
* ⛔ 不可略過（`--outside-window` 也⛔ 不略過）。卡住的 `running`（I-125 那類）要人工查明，訊息指向 `development-workflow.md`「live 排程失敗的唯讀查證」。
* **工作表全零仍可能漏掉的兩種情況**（review P2-4），分別處理：
  1. **開始紀錄寫不進去、工作照跑**：`startRun` 寫不進 `job_runs` 時只記 `job_runs start failed`，除了 `delisting_reconcile` 之外照跑，工作表看不到。
     兩次檢查都加一項：**正在跑的 backend 容器最近 `DEPLOY_LOG_LOOKBACK`（預設 `2h`，涵蓋最長的批次約 30 分鐘並留餘裕）的 log ⛔ 沒有 `job_runs start failed`**；
     有就停下（⛔ 不可略過），訊息印出 `job` 名稱與時刻，要人工確認那一輪已結束。讀不到 log 算失敗。
  2. **最後一次查詢之後才開始的工作**（排程或手動觸發）：排程由可部署時段避開；手動觸發靠人工程序（第一節第 5 點）。漏網的會在重啟時被回收成 `aborted`，由 3.5 的部署後驗證抓出來。

### 3.3 `--outside-window 理由`（A）

* 用法：`./deploy.sh --outside-window "理由"`。理由必填、1～200 字元、只能一行、⛔ 不能只有空白；格式不對就停下。
* 只略過 3.1 的時段判斷（兩次都略過）；工作表、回測、其他所有檢查照舊。
* 開始時印出「⚠️ 時段外部署：理由」，理由寫進 `.deploy-history`（3.5）。**寫入並讀回核對成功才放行**；寫不進去就停下（還沒 pull）。
  理由是時段外部署的稽核紀錄，⛔ 不能在沒有留下理由的情況下部署（review 的紀錄策略）。
* ⛔ 不能跟 `--preflight`、`--rollback` 等其他操作一起用（參數分派照 T-092 的「每一種都明確分派」）。

### 3.4 回滾清單的歸屬（B；v1.1 依 review P2-3 修訂）

* **部署鎖提早**：一般部署（`OP=deploy`）在 preflight 的第一步就拿部署鎖（原本在第 3 步），整個部署都持有。`--preflight` 照舊⛔ 不拿鎖。
* **最近一次部署的紀錄** `.deploy-last`（一行，原子寫入 `tmp`＋`mv -T`、讀回核對，跟回滾清單放在一起），階段只有三種：
  `run_id RUN_ID started`、`run_id RUN_ID manifest`、`run_id RUN_ID done`（含部署後驗證不成立；驗證結果另記在 history）。
* **寫入的順序**（v1.1：未完成標記有復原優先權，RUN_ID 重用先擋）：
  1. 拿鎖；
  2. **讀未完成標記**：有標記（任何種類、或讀不懂）就照現行規則停下，**⛔ 不寫 `.deploy-last`**——上一輪仍需復原時，最近一次的身分保持是那一輪的；
  3. **RUN_ID 重用檢查**（現行在留回滾目標的開頭：`rb-RUN_ID` 已存在、或回滾清單就是這個 RUN_ID → 停下）**提前到這裡**，再加上 `.deploy-last` 已經是這個 RUN_ID 也停下；
     都通過之前**⛔ 不寫 `.deploy-last`**；
  4. 寫 `started`（寫不進去就停下，還沒 pull）；
  5. 回滾清單原子換上之後改成 `manifest`；部署結束（最終檢查通過，不論部署後驗證）改成 `done`。
* **一般 `--rollback`**（沒有 `--schema-checked`、沒有 `--run-id`）在讀完回滾清單、核對過標籤之後，**改任何標籤之前**，依序判斷：
  1. **有未完成標記**（`deploy stopped|starting RUN_ID`、`rollback RUN_ID`）：標記的 RUN_ID 等於清單 → 照現行流程回滾（**⛔ 不看 `.deploy-last`**，標記優先）；
     不同 → 照現行規則停下（現行已有「標記的 RUN_ID 跟回滾清單不同」的停止）。`migrating` 照現行規則擋下。
  2. **沒有未完成標記**：`.deploy-last` 是 `run_id 清單的RUN_ID manifest|done` → 照現行流程回滾。
     其他情況（`.deploy-last` 是別的 RUN_ID、同一個 RUN_ID 但停在 `started`、不存在、讀不懂）→ 停下，訊息⛔ 不斷言服務是哪一版，只陳述事實並印出現況：
     「最近一次部署 X 停在留回滾目標之前（或：沒有最近一次部署的紀錄）；回滾清單是 W 的，目標是 …；三個服務目前跑的是 …。
     真的要退回 W 之前的版本，用 `./deploy.sh --rollback --run-id W`」。
* **`--rollback --run-id RUN_ID`**：RUN_ID 必須等於回滾清單的 run_id（不同就停下），略過 `.deploy-last` 的判斷，其餘（未完成標記、DB 核對）照一般回滾。
* `--rollback --schema-checked RUN_ID` 已經要求 RUN_ID 等於清單，視同明確指定，⛔ 不看 `.deploy-last`。
* `--clear-incomplete`、`--confirm-migrator-stopped` ⛔ 不受影響。
* **review 指出的情境逐一對照**：
  * R1 在 `down` 之後失敗（標記 `deploy stopped|starting R1`，`.deploy-last` 是 `R1 manifest`）→ R2 拿到鎖、讀到標記就停下，⛔ 沒有寫 `.deploy-last` → 一般 `--rollback` 走第 1 條（標記＝清單 R1）照常回滾。
  * 同一個 RUN_ID 被拒絕重用（例如測試或誤設 `DEPLOY_RUN_ID` 等於清單的 run_id）→ 第 3 步就停下、⛔ 沒有寫 `started`；`.deploy-last` 仍是上一輪的 `manifest|done`，回滾照舊。
    即使 `.deploy-last` 因故是「同一個 RUN_ID、`started`」，一般 `--rollback` 也⛔ 不接受（第 2 條只認 `manifest|done`）。

### 3.5 部署後驗證（C）與紀錄（D）

**部署前先記下**（拿到鎖、三個服務健康之後；跟留回滾目標同一段）：

* backend 容器的 `Config.Env` 中，**`.env` 裡出現的鍵**的 `鍵=值` 排序後的 SHA-256（只比對 `.env` 管的鍵：image 本身的 `ENV` 換版時可能合法地改變）。⛔ 不印出值。（實作複審後：鍵名改取 `docker compose config --format json` 解析後 backend 的 `environment`，範圍是兩個 `env_file` 加上 `compose.yml` 的 `environment`，見第八節。）
* 部署前在跑的三個 image（已有：`CUR_ID`）。

**final_check 通過之後**（未完成標記照現行在 final_check 通過後解除）依序檢查，全部列出結果、不在第一項就停：

| 項目 | 通過的條件 |
|---|---|
| backend log（新容器、`docker logs`） | `config contract violated`、`config load failed` 都是 0；`panic`（不分大小寫）是 0（`scheduler started` 與 `cron register failed` 在 v1.3 移進 final_check、算在恢復期限內） |
| Redis | log 有 `redis connected`；只有 `redis disabled (no addr configured)` 時印出警告「Redis 停用」、⛔ 不算失敗（是否啟用由設定決定，I-132 的啟動檢查已涵蓋連不上的情況） |
| schema | log 有 `schema check passed (read only)`，而且它的 `fingerprint` 等於這次部署後的版本指紋（有套用 migration 時是套用後的，否則是基準） |
| 設定 | 3.5 的 `Config.Env` 雜湊跟部署前相同 |
| 前端 | backend 回的 `/` 裡的 `index-*.js` 等於 build 目錄 `backend/internal/ui/dist/index.html` 引用的檔名 |
| 工作表 | 3.2 的五個數字與回測都是 0（`up` 之後到這裡只有幾十秒；不是 0 時只警告、⛔ 不算失敗：服務已經在跑，排程可能剛好觸發） |
| 被這次重啟中斷的排程（review P2-4） | `job_runs` 裡 `status='aborted'`、`error` 是啟動時回收的固定文字、`finished_at` 在這次 `down` 之後的筆數是 0（重啟把殘留的 `running` 改成 `aborted`，之後再查工作表會是全零，所以要直接查回收的結果）；不是 0 就列出 `job_name` 與開始時刻 |
| 孤兒回收 | 新 backend 的 log ⛔ 沒有「回收孤兒 job_runs 失敗」、也⛔ 沒有「回收上次未跑完的排程紀錄」（有就代表這次重啟回收了東西，跟上一列互相印證） |
| 回滾清單 | 清單的 run_id 是這一次、三個目標等於部署前在跑的 image |

* 不成立 → 印出不成立的項目、`./deploy.sh --rollback`（附 run_id），rc **3**（跟一般失敗的 1 分開），history 記 `verify-failed`（`.deploy-last` 照樣是 `done`：清單是這一次的，回滾可以用）。
  ⛔ 不自動回滾、⛔ 不保留未完成標記（服務本身是健康的；要不要回滾由人判斷，下一次部署⛔ 不會被擋）。
* log 的檢查有逾時（`DOCKER_CALL_TIMEOUT_SEC`）；讀不到 log 算不成立。

**`.deploy-history`**（追加寫入、每行一筆，⛔ 不含機密）：

```
2026-12-04T15:13:02+08:00 20261204T071302Z-1a2b3c start window=1-5 1512-1550 after_close
2026-12-04T15:13:02+08:00 20261204T071302Z-1a2b3c outside-window 理由…（只有用了 --outside-window 才有）
2026-12-04T15:13:40+08:00 20261204T071302Z-1a2b3c manifest backend 542dcb56ec58 python-server 29f06d1b1c3c python-worker f9c2ba2143cf
2026-12-04T15:17:55+08:00 20261204T071302Z-1a2b3c done verify=ok
```

* 在 `die` 裡也追加 `stopped`（只有一般部署、而且已經寫過 `start`）。
* **寫不進去時**：`outside-window` 那一行**寫不進去就停下**（3.3；放行之前讀回核對）；其他事件寫不進去只印警告、⛔ 不讓部署失敗（它們是紀錄，狀態以 `.deploy-last` 與回滾清單為準）。

**摘要**（部署結束一定印，不論驗證結果）：git（之前→之後）、三個 image（之前→之後）、migration（套用了哪些、版本指紋）、`.env` 鍵的雜湊、前端入口、回滾清單 run_id、驗證結果。

## 四、受影響的檔案、模組與資料流

| 檔案 | 改什麼 |
|---|---|
| `deploy.sh`（範本） | 3.1～3.5：新設定（含 `DOWN_TIMEOUT_SEC`、`UP_TIMEOUT_SEC`、`SCHED_READY_TIMEOUT_SEC`、`FILE_OP_TIMEOUT_SEC`）、狀態檔寫入改在有上限的子程序裡、停機預算的函式、停機後與回滾路徑的呼叫加 `-k`、final_check 加排程器、接手指令改由標記產生、參數 `--outside-window`／`--rollback --run-id`、時段與工作表檢查、部署鎖提早、`.deploy-last`、`.deploy-history`、部署後驗證、摘要；開頭的流程說明 |
| `scripts/test-deploy-sh.sh` | 假 `docker`／`date` 補新的 SQL、log、`inspect`、前端回應；新案例（第六節） |
| `scripts/drill-deploy-rollback.sh` | 實機演練補：清單不是最近一次的、`--run-id`、部署後驗證不成立（v1.4：用仍在部署後驗證的項目觸發，例如前端入口不符） |
| `docs/development-workflow.md` | 「部署腳本：失敗即停、build 之後才 down」的流程、可部署時段與停機預算、改排程時要一起改、`--outside-window`、回滾的歸屬、部署後驗證、狀態檔、逾時的接手表；部署前後的人工步驟縮減；「只改 live 的環境變數」的逐支判定補上 `daily_close` 的手動補跑 |
| `docs/architecture.md` | 「平日收盤後批次的時間」補一句：改時刻要同步 `DEPLOY_WINDOWS` |
| live 的 `deploy.sh` | 照「live 的 `deploy.sh` 現況」的程序重做（範本與新檔的 SHA-256 重算、6 行替換、先試跑再換檔）；新設定有預設值，⛔ 不增加替換的行數 |

* 新的狀態檔（scripts 目錄）：`.deploy-last`、`.deploy-history`。⛔ 不改 `.deploy-rollback`、`.deploy-incomplete`、`.deploy-dbcheck`、`.deploy-db-after` 的格式。
* 資料流：⛔ 不寫 DB（新查詢都是唯讀）；⛔ 不改 backend、python、前端的程式。

## 五、主要風險與回滾／相容策略

| 風險 | 對策 |
|---|---|
| 有 migration 的版本在平日只剩 15:12～15:50 一段能部署（停機預算照上限算，約 76 分） | 是刻意的保守：備份上限 30 分鐘是 T-087 定的；實測只要 1 分鐘以內，若常常卡到可再評估把 `BACKUP_TIMEOUT_SEC` 調低（另案） |
| `scheduler started` 的字串改了，final_check 永遠等不到 | 字串集中成常數，測試從 backend 的程式碼取字串比對（比照 `INSTANCE_SQL`）；等不到時停在 `deploy starting`，由人判斷 |
| 某一步在上限才失敗、人接手時越過恢復期限 | 預算只保證「都在上限內成功」；失敗時照 3.1 的接手表處理，恢復之後照逐支判定補跑；訊息與摘要印出恢復期限與這條提醒 |
| `after_close` 比較嚴，同一天手動補跑過收盤時擋下 | 改用 14:05～14:50 或 `--outside-window`（理由寫明）；⛔ 不放寬成「猜歸屬」 |
| 時段設定跟實際排程脫節（改了 cron 卻沒改 `DEPLOY_WINDOWS`） | 改時刻的程序（`development-workflow.md`「只改 live 的環境變數」）加一步「同步 `DEPLOY_WINDOWS`」；`--preflight` 印出時段，換檔與改排程時人工對一次 |
| 卡住的 `running` 讓部署永遠擋下 | 訊息印出 `job_name` 與開始時間，指向唯讀查證的步驟；⛔ 不提供略過（使用者裁決②） |
| 部署後驗證誤報（例如 log 字串改了） | 字串集中成常數、測試從 backend 的程式碼取字串比對（比照 `INSTANCE_SQL` 的做法）；誤報只讓 rc 變 3，⛔ 不動服務 |
| 部署鎖提早後，preflight 失敗也拿過鎖 | 鎖跟著程序，結束就放；⛔ 不改鎖檔的位置與 flock 的用法 |
| `.deploy-last` 在換檔後不存在 | 一般 `--rollback` 停下並要求 `--run-id`（第一次部署之後就有）；有未完成標記時照標記回滾、不受影響 |
| 工作表與 log 都看不到的工作（手動觸發剛好在最後一次檢查之後） | 人工程序「部署期間⛔ 不手動觸發」保留，`deploy.sh` 開始時印出提醒；漏網的由部署後驗證的 `aborted` 檢查抓出 |
| `job_runs start failed` 的回看範圍不夠長 | 預設 2 小時（最長的批次約 30 分鐘）；可設定 |
| 新版 `deploy.sh` 有問題 | 換檔時保留舊檔（`deploy.sh.bak-時間`），照現行換檔程序；舊版看不到 `.deploy-last`／`.deploy-history`，⛔ 不受影響 |

## 六、測試與驗證

**`scripts/test-deploy-sh.sh`（假 docker；新案例）**

1. 時段：每一段的兩端與外側（週末、格式不對、恢復期限早於結束）；開始前不在時段 → ⛔ 沒有 pull；
   build 期間跨過時段結束 → `down` 之前停下、⛔ 沒有 `down`；第二次落在另一段 → 放行。
   **最晚停機時點**（review P2-1、v1.1 review P2-1）：沒有 migration 時第一段 14:46:56 放行、14:46:57 停下（判斷到秒）；有 migration 時第一段一律在試跑之前停下、第二段 15:50:52 放行、週末 22:41:06 放行、22:41:07 停下；
   停機預算的函式跟各步驟實際用的常數一致（改任一個上限，預算跟著變）；最後判斷在讀 image ID 之後、寫標記之前：讓假 docker 在讀 image ID 時拖過時點 → 停下、⛔ 沒有 `down`、**⛔ 沒有寫過標記**
   （`.deploy-incomplete` 不存在、呼叫紀錄裡⛔ 沒有寫標記的步驟、history ⛔ 沒有 `down`）；
   **狀態檔寫入拖過截止點**（v1.3 review P2）：用測試掛鉤（`DEPLOY_FILE_OP_DELAY`，測試用；正式⛔ 不要設）讓寫入卡住超過 `FILE_OP_TIMEOUT_SEC`：
   `down` 前那一次 → 在上限＋寬限內停下、⛔ 沒有 `down`；`up` 前那一次 → 停下、接手指令依當下標記；有 migration 時套用前那一次 → 停下、⛔ 沒有套用；
   每個情境量到的耗時⛔ 不超過預算表該列；寫入慢但在上限內 → 照常完成。
   **已換檔、讀回逾時**（v1.4 review P2-1）：掛鉤讓 `mv` 成功、讀回卡住 → `down` 前停下、⛔ 沒有 `down`；
   (a) 刪除成功 → ⛔ 沒有標記、訊息是「不用恢復」、下一次部署照常；
   (b) 刪除也卡住、留下 `deploy migrating`（有待套用的 migration）→ 訊息給 T-087 的三步、⛔ 不是一般 `--rollback` 或 `--clear-incomplete`；照做：`--confirm-migrator-stopped` 通過 → `--rollback --schema-checked` 走快速路徑、⛔ 沒有重建、標記解除；
   (c) 同 (b) 但沒有 migration、留下 `deploy stopped` → 訊息給 `--clear-incomplete RUN_ID`，照做成功；
   (d) 標記被改成別的 RUN_ID → ⛔ 不刪、請人工查明。
   **備份開檔卡住**（v1.4 review P2-2；v1.5 複審 P3：FIFO 要在存在性檢查通過**之後**、受限子程序開檔之前才注入——先放 FIFO 只會走「檔案已存在」的分支立即退出，
   斷言要收到逾時的結果）：測試掛鉤在子程序裡、開檔之前把 `.partial` 的位置換成 FIFO，讓開檔卡住 → 在 `BACKUP_TIMEOUT_SEC`＋寬限內停下、標記 `deploy stopped`、⛔ 沒有套用；
   完成的備份檔換成 FIFO 讓 `pg_restore -l` 開檔卡住 → 在 300＋寬限內停下；兩者量到的耗時⛔ 不超過預算表該列。
   **時段尾端跨分鐘**（v1.4 review P3）：第二段 15:50:52 通過、15:50:53 停下；15:50:52 通過後寫標記花滿上限 → 實際 `down` 的時刻（呼叫紀錄）⛔ 不晚於 15:50:59；
   週末有 migration 22:41:06 通過、22:41:07 停下；週末沒有 migration 23:47:56 通過、23:47:57 停下（v1.5 複審 P3：恢復期限 23:59:00 − 664 秒，比時段尾端的 23:50:52 早）。
   **輪詢間隔無法整除**（v1.3 review P2）：`STOP_POLL_SEC=7`（`STOP_WAIT_SEC=60`、`CANCEL_WAIT_SEC=30`），讓 migrator 的連線一直不歸零、每次查詢都花到上限 →
   停止確認的實際耗時⛔ 不超過預算函式算出的值，預算函式的值等於向上取整的公式（465 秒，⛔ 不是 411）；`compose down`／`up` 逾時 → 跟 down／up 失敗相同的停止，接手指令依標記；`--outside-window` 時照樣印出預算與恢復期限。
   **接手指令依標記**（v1.2 review P2-1）：有待套用的 migration 時讓 `down` 失敗 → 標記是 `deploy migrating`、訊息給的是 T-087 的三步（⛔ 不是一般 `--rollback`）；
   照訊息做：`--confirm-migrator-stopped` 通過 → `--rollback --schema-checked` 成功、標記解除；一般 `--rollback`、`--clear-incomplete` 都被拒絕。
   沒有 migration 時 `down` 失敗 → `deploy stopped`、訊息給一般 `--rollback` 且照做成功。
   **強制終止**（v1.2 review P2-2）：用忽略 TERM 的假 CLI（現有測試的 fake_delay 已支援）讓套用後的 `-migrate=status`、readiness 的 `compose ps`／`docker inspect`／`compose exec` 各卡住一次
   → 在「上限＋寬限」內結束並停下（⛔ 不會卡在停機中）；每個情境量到的耗時⛔ 不超過預算表該列。
   **排程器**（v1.2 review P2-3）：`/health` 先成功、`scheduler started` 晚 10 秒才出現 → 等到之後通過；一直沒有出現 → 30 秒後停下、標記 `deploy starting`、提示一般 `--rollback`；
   log 有 `cron register failed` → 停下。
1a. `after_close`（review P2-2；SQL 在拋棄式 PostgreSQL 上實測，比照 T-084 的做法）：最新一輪 success＋尾端 success → 放行；`skipped`（休市日）＋尾端 success → 放行；
   **跨輪混搭的反例**：14:56 手動 `daily_close` success＋`sr_zone_verify` failed、15:00 `daily_close` failed＋`sr_zone_verify` success → ⛔ 不放行；
   最新一輪 success 但尾端沒有紀錄、尾端 `running`、最新一輪之後又有一筆 → ⛔ 不放行；14:55 之前開始、在 c 開始之前就結束的紀錄⛔ 不影響。
   **兩輪交錯的反例**（v1.1 review P2-2）：A 收盤開始 → B 收盤開始 → A 的尾端成功 → B 收盤 success、B 的尾端還沒建列 → ⛔ 不放行；
   尾端的 `started_at` 早於 c 的 `finished_at` → 不算 c 的尾端；14:50 開始、還在跑（或結束晚於 c 開始）的收盤 → ⛔ 不放行；
   前一輪（14:56）在 c（15:00）開始之前就完整結束、c 與緊接的尾端都成功 → 放行。
2. `--outside-window`：理由缺、空白、多行、過長都停下；有理由 → 略過兩次時段判斷，history 有理由；工作表不是 0 時照樣停下。
3. 工作表：任一張不是 0、查不到、逾時、格式不對 → 停下；第一次是 0、build 期間變成 `running` → `down` 之前停下。
   **開始紀錄寫不進去**（review P2-4）：舊 backend 最近 2 小時的 log 有 `job_runs start failed` → 兩個位置都停下；讀不到 log → 停下；超過回看範圍的⛔ 不算。
4. 回滾歸屬：最近一次部署在清單之前停下（`started`）→ 一般 `--rollback` 停下、⛔ 沒有改標籤、訊息⛔ 不斷言服務版本；`--run-id` 對／不對；`.deploy-last` 不存在／讀不懂；
   `--schema-checked` 不受影響。
   **review P2-3 的兩個情境**：R1 在 `down` 之後失敗（留下 `deploy stopped|starting R1`）、R2 接著被標記擋下 → `.deploy-last` 仍是 `R1 manifest`、一般 `--rollback` 照常回滾到 R1 的清單；
   同一個 RUN_ID 被拒絕重用（`rb-RUN_ID` 已存在、清單就是它、`.deploy-last` 就是它）→ ⛔ 沒有寫 `started`、一般 `--rollback` 仍照上一輪；
   人為造出「同一個 RUN_ID、`started`」→ 一般 `--rollback` 停下。
5. 部署後驗證：每一項各自不成立 → rc 3、印出項目與回滾指令、⛔ 沒有呼叫回滾、未完成標記已解除、`.deploy-last` 是 `done`、history 記 `verify-failed`；全部成立 → rc 0、摘要。
   **review P2-4**：重啟前有一筆 `running`（工作表檢查之後才開始）、重啟後被回收成 `aborted` → 再查工作表是全零，但驗證⛔ 不通過；新 backend 的 log 有回收失敗 → ⛔ 不通過。
5a. `.deploy-history`：`--outside-window` 時 history 寫不進去 → 停下、⛔ 沒有 pull；其他事件寫不進去 → 只警告、部署照常。
6. 部署鎖提早：鎖被佔用時在 preflight 之前就停下；`--preflight` ⛔ 不拿鎖。
7. 既有的 271 項全部照舊通過。

**`scripts/drill-deploy-rollback.sh`（實機演練、dev 的拋棄式 project）**：既有 23 項照舊；補「清單不是最近一次的」「`--run-id`」「部署後驗證不成立」三種。部署後驗證不成立用**前端入口不符**觸發（讓 build 目錄的 `backend/internal/ui/dist/index.html` 引用跟 image 裡不同的入口檔名；
v1.4：`cron register failed` 在 v1.3 已移進 final_check，用它觸發會變成最終檢查失敗、標記 `deploy starting`，測不到部署後驗證的 rc 3）；另補「排程器沒有啟動 → 最終檢查失敗」一種。

**dev**：用 dev 的拋棄式 project 跑一次完整部署，確認摘要與 history 的格式；時段用 `DEPLOY_WINDOWS` 設成當下可部署（測試設定，⛔ 不改預設）。

**live（指令另給，專人執行；前置條件由指令自動判斷）**：照換檔程序換上；`--preflight` 試跑；下一次一般部署直接用 `./deploy.sh`，人工只做業務前提與功能面的判讀，
部署後跟手寫的 P5 對照一次（確認腳本的驗證涵蓋手寫的項目）。

## 七、完成後要歸檔的位置

* `docs/development-workflow.md`「部署腳本：失敗即停、build 之後才 down（`deploy.sh` 範本）」：可部署時段、`--outside-window`、工作表檢查、回滾的歸屬與 `--run-id`、部署後驗證、`.deploy-last`／`.deploy-history`、摘要。
* 同檔「只改 live 的環境變數」：改排程時刻要同步 `DEPLOY_WINDOWS`。
* `docs/architecture.md`「平日收盤後批次的時間」：一句指向上面兩處。

## 八、實作紀錄（2026-12-03，`init` 工作區、未 commit）

**改了什麼**（照第四節）：`deploy.sh` 範本、`scripts/test-deploy-sh.sh`、`scripts/drill-deploy-rollback.sh`、`docs/development-workflow.md`（「部署腳本：失敗即停」新增「部署閘門、回滾清單的歸屬與部署後驗證」，
流程第 1、3、5、6、7 步與新增的第 8 步、「只改 live 的環境變數」的同步時段與 `daily_close` 補跑端點）、`docs/architecture.md`（改時刻要同步 `DEPLOY_WINDOWS`）。⛔ 沒有改 backend、python、前端的程式。

**跟計畫不同的地方（偏差，回報）**

1. `pg_restore -l` 的上限從寫死的 300 秒改成設定 `RESTORE_LIST_TIMEOUT_SEC`（預設 300）：停機預算照它算，測試才能把它縮短來驗「開檔卡住」。預設值與預算都⛔ 沒有變。
2. 測試掛鉤改成通用的 `DEPLOY_TEST_HOOK`（計畫寫的是 `DEPLOY_FILE_OP_DELAY`）：狀態檔與備份的子程序在固定位置（`marker-before-mv`、`marker-after-mv`、`marker-clear-own`、
   `backup-open`、`restore-open` 等）呼叫它，測試用它注入延遲、改寫標記、換成 FIFO。正式使用⛔ 不要設。
3. 未完成標記的檢查提前到 preflight 的開頭（拿鎖之後、工作表與 log 的檢查之前；原本在第 3 步）：上一次在 `down` 之後失敗時服務可能是停的，
   工作表與 log 的檢查會先失敗、訊息不指向接手的方法。順序仍是「鎖 → 標記 → `run_id` 重用 → `started`」。`--preflight` 也在開頭查（它本來就會因標記失敗）。
4. 停止確認的「實際耗時⛔ 不超過預算」只用縮短的常數驗；`STOP_POLL_SEC=7`（無法整除）用 `--preflight` 印出的預算驗公式是向上取整（4604 秒；向下取整會是 4550）。
   用正式常數實測要等約 8 分鐘，⛔ 沒有放進每次都跑的測試。
5. 部署後驗證另外再查一次回測的 `pending`／`running`（跟工作表一起，只警告）：計畫寫「3.2 的五個數字與回測」，實作照做；因此原本「回測檢查兩次」的測試改成三次（兩次閘門＋一次驗證）。
6. 既有的 T-092 測試照新的歸屬規則改：部署停在留回滾目標之前（打標籤失敗、中斷、清單換上但 `.deploy-last` 還沒改）、或未完成標記被人工拿掉之後，一般 `--rollback` 改成停下，
   測試再用 `--rollback --run-id` 完成；部署鎖的測試先清掉第一次部署的呼叫紀錄（部署提早拿鎖之後，等錯了會比回滾先拿到鎖）；「backend 容器不存在」的停止點提早到讀 log 那一步。
7. 實機演練的時段設成每天 00:00～23:59（恢復期限 23:59）：23:40 之後跑會被停機預算擋下（演練腳本的開頭有註明）。

**驗證（dev）**

* `scripts/test-deploy-sh.sh`：通過 390、失敗 0（多跑幾次時，有兩個既有／新增的案例因為測試的時間上限太緊偶發失敗——排程器晚 2 秒啟動配 3 秒上限、狀態檔 2 秒上限——已放寬成 8 秒、3 秒）。
  新增的「一之二」涵蓋第六節列的案例（時段邊界到秒：14:46:56／57、15:50:52／53、23:47:56／57、有 migration 的 22:41:06／07 與第一段；跨分鐘與跨段；`after_close`；`--outside-window`；
  工作表與 `job_runs start failed`；歸屬與 `--run-id`；接手依標記、讀回逾時的 (a)～(d)；忽略 TERM 的四種呼叫；備份與 `pg_restore -l` 的開檔卡住；部署後驗證每一項；排程器）。
  「五」在拋棄式 PostgreSQL（`postgres:16-alpine`、`--network none`）上實測 `AFTER_CLOSE_SQL`（含 v1.0、v1.1 review 的反例）、`JOBS_CHECK_SQL` 與 aborted 的查詢。
* `scripts/drill-deploy-rollback.sh`：通過 30、失敗 0（新增第 13～15 步：停在留回滾目標之前、前端入口不符 rc 3、排程器沒有啟動）。
* `shellcheck`（`koalaman/shellcheck:v0.10.0`）：`deploy.sh`、`dc.sh` 0 則（狀態檔與備份子程序的單引號腳本在檔頭整檔停用 SC2016，註明原因）。
* `backend/scripts/test.sh ./cmd/server/...` 通過；`scripts/check-doc-refs.py` 通過。

**實作複審（2026-12-03，`03b364e`；1 個 P1、2 個 P2、1 個 P3，都已修）**

* P1 長 log 讓閘門錯誤放行：`set -o pipefail` 底下 `printf '%s\n' "$out" | grep -qF` 在找到之後提早結束，`printf` 因 broken pipe 失敗，整條管線被當成「沒找到」
  （dev 用 90 KB、字串在最前面的 log 實測 20 次有 14 次漏掉）。改成直接在已收集的字串裡比對（`has_str`／`has_line`），涵蓋舊 backend 的 `job_runs start failed`、
  排程器的 `cron register failed`／`scheduler started`、部署後驗證的 Redis 與孤兒回收、compose 的 `env_file`；`.deploy-history` 讀回的 `grep -q` 改成讀完輸入；
  前端入口的 `| head -1` 改成整段讀進來再用 regex 取第一個（原本會讓兩邊讀不到、誤報）。補 90 KB 長 log 的案例（舊容器 start failed、新容器 cron register failed、正常部署、孤兒回收失敗）。
* P2 接手指令與實際標記不符：(1) 標記的 `run_id` 不是這一次的 → ⛔ 不提示 `--clear-incomplete`／`--rollback`，保留標記、要人工查明（`down` 前後都一樣）；
  (2) 有 migration、`down` 之後改成 `stopped` 失敗（可能已換檔、只是讀回逾時）→ 改成依實際標記提示（`stopped` → `--rollback`，`migrating` → T-087 的三步），⛔ 不再寫死 `migrating`。
  原本的「讀回逾時（d）」案例（斷言提示 `--clear-incomplete other`）照新規則改寫；補 `down` 之後改 `stopped` 讀回逾時（照提示 `--rollback` 完成）與別的 `run_id` 兩個案例。
* P2 預算漏算成功路徑上的兩次狀態檔操作：最終檢查之前先讀標記產生接手訊息（無 migration 多 7 秒）、備份驗證之後另外讀檔案大小（有 migration 再多 7 秒）。
  改成接手訊息在失敗那一刻才產生（`final_check` 收到 `$TAKEOVER` 時由 `hint_text` 現讀標記）、檔案大小併入備份收尾的同一次操作；預算公式與數字（664／4,674 秒）⛔ 不變。
  補「成功路徑上 `down` 之後到最終檢查通過的狀態檔操作次數＝預算算的次數」的案例（沒有 migration 1 次、有 migration 6 次，且⛔ 沒有讀標記）。
* P3 `.env` 多行值的後續行沒有算進雜湊：`Config.Env` 改用 `{{printf "%q\n" .}}` 一個項目一行（值內的換行印成 `\n`），依鍵篩選完整項目再雜湊；補「只改後續行 → rc 3」與「多行值相同 → 通過」。
* 第二輪複審（P1、P2 解除，剩 1 個 P3）：`.env` 的鍵仍逐行用 regex 擷取——引號裡跨行的值，續行的 `PATH=…` 被當成鍵（只有 image 的 `PATH` 變了也 rc 3），
  `KEY: value`（YAML 寫法，compose 接受）的鍵被略過（值變了仍 rc 0）。改成依 compose 的 dotenv 規則辨識鍵（`env_keys`：略過空行與註解、可有 `export`、鍵後接 `=` 或 `:`、
  引號開頭的值讀到對應的結尾引號為止，雙引號裡 `\` 跳脫、單引號照字面），在 dev 用 `docker compose config` 對照同一份檔的鍵集合相同；補兩個案例與 `export`／空白的案例。
* 第三輪複審（`b569d0f`，P3 暫不關閉）：自寫的 dotenv 解析仍跟 compose 不同——單引號跨行值裡有 `\'` 時提早判定引號結束（下一行的 `PATH=` 被當成鍵），
  只寫鍵名的一行（compose 繼承 shell 的同名變數）被漏掉。改成**直接取 compose 解析後的鍵**：部署前跑一次 `docker compose config`（有上限、輸出只在記憶體、只取鍵名），
  backend 的 `environment` 底下 6 格縮排的就是鍵（多行的值是更深縮排的 `|-`），部署前後的雜湊都用這一組鍵；範圍因此是 compose 交給 backend 的全部設定
  （兩個 `env_file` 加上 `compose.yml` 的 `environment`，部署期間都⛔ 不會變）。自寫的 `env_keys` 刪除。
  「二」用真的 compose 驗：`.env` 放雙引號與單引號跨行（含 `\'`）、`KEY: value`、`export` 與空白、只寫鍵名（有設定／沒設定的 shell 變數）、空值、帶點的鍵，
  `deploy.sh` 取出的鍵要跟 compose 的 JSON 完全相同；假 docker 的單元測試改成用 config 輸出的鍵（多行值的續行、繼承 shell 的鍵、`compose.yml` 的 `environment` 的鍵）。
* 第四輪複審（P3）：YAML 輸出會省略含冒號的鍵的引號（`"flag:mode": alpha` 印成 `flag:mode: alpha`），腳本把鍵截成 `flag`，值變了仍 rc 0。
  改讀 `config --format json`（縮排固定：services 2 格、backend 4 格、environment 6 格、鍵 8 格，一個鍵一行）。容器那邊的 `Config.Env` 改用 `{{json .}}` 印；
  兩邊都是 Go 的 JSON，但 compose 會把 `<`、`>`、`&` 跳脫成 `\u003c` 等、docker 的 `{{json}}` 照原字，所以鍵名一律先解碼（含 `\uXXXX` 與代理對，輸出 UTF-8 位元組）再比對；
  compose 的 `null`（只寫鍵名、shell 沒設定）在容器裡是沒有 `=` 的項目，也照鍵名處理。解碼在 mawk、busybox awk 都驗過（`LC_ALL=C`）。
  鍵名改在 JWT 檢查之後讀（`--preflight` 也讀、印出個數），live 的 compose 不支援 `--format json` 時換檔前就會發現。
  「二」的真的 compose 對照加上 `compose.yml` 的 `environment` 裡含冒號、空白、`< &`、非 ASCII 的鍵，並用 `docker create` 的真容器驗「同一組鍵挑得到容器裡的這些項目」；
  假 docker 補含冒號的鍵與 compose 跳脫過的鍵被改到 → rc 3，labels 與其他服務的鍵⛔ 不算。
* 修正後的驗證（dev）：`scripts/test-deploy-sh.sh` 通過 407、失敗 0（四輪複審後；第四輪另加含冒號、compose 跳脫過的鍵與真容器挑選的案例）；實機演練通過 30、失敗 0；`shellcheck` 0 則；`deploy.sh` 範本的 sha 改變，live 換檔時照新的範本重算。

* 實作複審：第四輪通過（2026-12-03，`df7d872`）。

**live 換檔（2026-12-03 16:52～16:55，live 由專人操作；`8baf84f0…`→`f0462b14…`）**

* 程序跟 12-02 相同（`development-workflow.md`「換檔程序」），材料在 dev 的 `~/t094_swap/`：範本取自 build 目錄 `git fetch origin init` 的 `FETCH_HEAD`（`df7d872`），6 行替換由 `t094swap_prep.sh`（`37b8360a…`）做；
  12-02 的 DB 核對腳本改成在 prep 裡比對「8 個要填的值跟正在用的 `deploy.sh` 完全相同」（值沒有變，12-02 已核對過 DB 與路徑）。dev 沙箱驗過正例與三個反例（範本被改、暫存檔已存在、值不同）。
* 換檔前：`deploy.sh` `8baf84f041c7`；暫存檔都不存在；scripts 目錄只有 `.deploy-dbcheck`、`.deploy.lock`、`.deploy-rollback`；Docker Compose v5.7.0。
  範本 `3a5691001436`，build 目錄追蹤中的檔案⛔ 沒有修改（0）。
* `deploy.sh.t094`（`f0462b14…`，136900 bytes、`rwx------ app`）的 `--preflight`：回測 0／0、`job_runs` running 0 與四張工作表 0、最近 2h 的 log ⛔ 沒有 `job_runs start failed`、
  JWT 通過、compose 交給 backend 的設定鍵 49 個（live 的 compose 支援 `--format json`）、DB 實例與版本指紋跟回滾清單相同、停機預算 664／4,674 秒、
  時段兩行是 ⚠️（16:54 不在時段內，預期）、`preflight rc=0`。
* 換檔：舊檔備份 `deploy.sh.bak-202612031655`（`8baf84f041c7`），新檔 `f0462b149898`，權限相同；換上後再跑一次 `./deploy.sh --preflight` 結果相同、`rc=0`；範本與 prep 腳本已刪除。
* 時段閘門的實機反證（17:03，`./deploy.sh` ⛔ 不帶參數）：拿到部署鎖（`run_id` `20261203T090344Z-0bf379`）、印出「部署期間⛔ 不手動觸發」的提醒，
  回測 0／0、工作表 0、log ⛔ 沒有 `job_runs start failed` 之後，停在「現在 17:03:44（星期 4）不在可部署時段…；停止部署（還沒 pull、還沒 down）」，⛔ 沒有 pull、⛔ 沒有寫 `.deploy-last`。17:05 重跑一次結果相同：`deploy rc=1`，scripts 目錄仍只有 `.deploy-dbcheck`、`.deploy.lock`、`.deploy-rollback`。
* 換上後的注意：`.deploy-last` 要等第一次用新版部署才會產生，在那之前一般 `--rollback` 會停下，要退回 12-03 14:24 之前的版本用
  `./deploy.sh --rollback --run-id 20261203T062030Z-b50438`。

**還沒做**：第一次用新版部署（`./deploy.sh`，⛔ 不再手寫部署前後的檢查），把腳本的摘要跟一份精簡的手寫部署後確認對照一次；之後收斂（現況已在 `development-workflow.md`）。

## 版本紀錄

| 版本 | 日期 | 內容 |
|---|---|---|
| v1.0 | 2026-12-03 | 初版：使用者裁決①固定時段、②`--outside-window` 要寫理由、③驗證不成立 rc 非 0 不自動回滾；併入原 T-094（`down` 前複查排程） |
| v1.1 | 2026-12-03 | 併入 v1.0 review：P2-1 各段加「恢復期限」，依路徑（有無 migration，照上限算的停機預算）定最晚可停機的時點，有 migration 在 5b 就判斷；P2-2 `after_close` 只核對最新一輪與緊接的尾端，補跨輪混搭的反例；P2-3 未完成標記有復原優先權、RUN_ID 重用檢查提前且都在寫 `.deploy-last` 之前、一般回滾只認 `manifest|done`、訊息不斷言服務版本、`.deploy-last` 拿掉 `verify-failed` 階段；P2-4 保留「部署期間不手動觸發」、加查舊 backend 的 `job_runs start failed`、部署後驗證查這次重啟回收的 `aborted` 與回收失敗；紀錄策略：時段外的理由寫入並讀回才放行 |
| v1.2 | 2026-12-03 | 併入 v1.1 review：P2-1 停機預算改成每一步的硬上限加總（補 `pg_restore -l`、停止確認的完整迴圈、`compose down`／`up` 新增上限、最終檢查），由程式從同一組常數算出；最後判斷移到寫標記之後、`down` 之前（只讀時鐘），不成立就清掉標記；第一段恢復期限 14:58；補逾時與失敗的接手表與越過恢復期限時的補跑提醒。P2-2 `after_close` 的尾端要在收盤結束之後才開始，其他輪只要跟這一輪重疊或在它之後就擋下；補兩輪交錯的反例 |
| v1.3 | 2026-12-03 | 併入 v1.2 review：P2-1 接手指令一律依實際標記（有 migration 時 down 失敗留下的是 `migrating`，走 T-087 的三步）、最後判斷移到寫標記之前（擋下時沒有標記）；P2-2 停機後與回滾路徑上沒有 `-k` 的呼叫都加上、寬限計入預算，用忽略 TERM 的假 CLI 驗證；P2-3 final_check 加「新容器的排程器已啟動」（`scheduler started`、`cron register failed` 是 0），計入預算；預算改為約 655／4,645 秒，第一段最晚 14:47、週末有 migration 最晚 22:41 |
| v1.4 | 2026-12-03 | 併入 v1.3 review：P2 停機預算補齊兩條路徑的狀態檔寫入（沒有 migration 2 次、有 migration 再加 4 次），新增 `FILE_OP_TIMEOUT_SEC` 讓每一次寫入都有硬上限；停止確認的輪數明訂向上取整並含第一次查詢，附 P＝5／7 的驗算；補寫入拖過截止點、輪詢間隔無法整除的測試；預算改為約 664／4,667 秒，第一段最晚 14:46。P3 時段測試改成「最後判斷擋下時⛔ 沒有寫過標記」；演練的部署後驗證不成立改用前端入口不符，另補排程器沒有啟動 |
| v1.5 | 2026-12-03 | 併入 v1.4 review：P2-1 `down` 前寫入失敗（含「已換檔、讀回逾時」）先刪掉這一次的標記、再依實際標記給接手指令（`stopped` → `--clear-incomplete`、`migrating` → T-087 的三步），接手指令統一由一個函式產生；P2-2 備份的建檔、`pg_dump` 輸出與 `pg_restore -l` 輸入的開檔都移進受限子程序，備份前檢查也有上限，預算改為約 4,674 秒；P3 時段尾端預留寫標記的上限（實際 down 一定在時段內），截止點改成 15:50:52、23:50:52、22:41:06，補跨分鐘的案例 |
| v1.5 複審 | 2026-12-03 | 複審通過；實作時修正兩個 P3：週末沒有 migration 的截止點是 23:47:56（恢復期限減預算，比時段尾端早），補 23:47:56／23:47:57 的案例；備份 FIFO 的測試改在存在性檢查之後、受限子程序開檔之前注入，斷言逾時 |
| 實作複審 | 2026-12-03 | `03b364e` 複審未通過（P1 長 log、P2 接手分流與預算、P3 多行值），都已修，記在第八節 |
| 上 live | 2026-12-03 | 第四輪實作複審通過（`df7d872`）；16:55 live 換上新的 `deploy.sh`（`f0462b14…`，備份 `deploy.sh.bak-202612031655`），紀錄在第八節 |
