# T-087 計畫書 v1.2：資料庫 migration 從 backend 啟動移到部署流程

> 狀態：v1.2（2026-11-25，併入 v1.1 review：外層逾時改成獨立的故障注入、還原後用應用帳號驗證權限），待複審；**程式與部署腳本已在 `t087` 分支實作（第十節），
> dev 演練（第六節）與 live 唯讀盤點（第七節）還沒做**。對應：`docs/todo.md` T-087。
> 裁決（2026-11-25）：Q1 採「停機中正式套用＋停機前試跑」；Q2 live 啟動只做唯讀檢查、dev 明確啟用自動套用；Q3 python 維持等欄位；
> Q4 先完成 T-084，兩案都通過驗收再合併成一次 live `deploy.sh` 換檔（T-087 的復原演練延後時，T-084 可以單獨上線）。
> **2026-12-02：`t084`＋`t087`＋`t092` 合併進 `init`（merge commit `74f68f0`，I-140 已在同日先上 live、live 是 1～81）；第七節換檔的 SHA-256 已重算（v1.9），待 live 換檔。**
> 時程：換上 live 排在 11-30（I-141 上 live）之後，跟 T-084 合併成一次換檔（第七節）。
> ⚠️ **實作時程的偏差**（使用者 2026-11-25 裁決）：程式提前在獨立的 `t087` 分支（從 `t084` 開，另一個 git worktree）實作；**I-139、I-141 上 live 之前⛔ 不合併進 `init`**。
> 合併、演練、換上 live 的時間與程序⛔ 不變；合併前在當時的 `init` 上重跑第六節的測試。

## 一、目標與不做的範圍

**目標**

1. **migration 模式**：同一支 backend binary 加 migration 模式（只載入資料庫設定、連 DB、做完就結束）；`deploy.sh` 用**新 image** 的一次性容器呼叫它。
2. **停機前試跑**：`down` 之前，在拋棄式 PostgreSQL 上用 live 的 schema **加上 `goose_db_version` 的紀錄**試跑待套用的 migration；失敗就中止部署，原服務照常運作。
3. **停機中正式套用**：`down` 之後、`up` 之前，用同一個新 image 正式套用；套用前核對 live 的版本紀錄仍等於試跑的基準；有鎖等待與整體執行時間的上限。
4. **live 啟動只讀檢查**：backend 啟動時在唯讀交易裡讀版本表，**image 內建的每一支 migration 都已套用**才啟動；DB 多出較新的版本可以接受。
5. **dev 與測試照舊一鍵完成**：dev compose 明確開啟自動套用；SQLite 單元測試、`test-postgres-migrations.sh`、`test-mysql-migrations.sh` 沿用現在的入口。
6. **復原分支寫清楚並演練**（第五節）；部署腳本⛔ 不自動跑 `goose down`。

**不做**

* ⛔ 不做停機前的線上套用（Q1 的 (b)）：首版正式套用一律在停機中。
* ⛔ 不改 python 的等待條件（Q3）：繼續等 077／078 的欄位，保留 dev 自動套用時的啟動容錯。
* ⛔ 不改既有 migration 的內容、⛔ 不重排編號。
* ⛔ 不做自動回滾：失敗時停下並印出下一步，由人照演練過的程序處理（跟 I-132 的 `deploy.sh` 一致）。
* ⛔ 不處理 MySQL 的部署（從未部署過；三種 migration 照舊同步維護）。

## 二、現況（2026-11-25 讀碼）

* backend 啟動順序：載入設定 → 設定契約 → 連 DB → `database.RunMigrations`（goose `UpContext`，成功後用 `GetDBVersion` 記 log）→ Redis 探測 → 其餘。
  migration 失敗就 `os.Exit(1)`；`deploy.sh` 在 `down` 之前⛔ 沒有辦法知道會不會失敗。
* `RunMigrations` 依 driver 選 embed 的目錄（sqlite／mysql／postgres），三者都用 goose v3.21.1。
  ⚠️ `GetDBVersion` 在版本表不存在時會走建表的流程，⛔ 不能當唯讀檢查。
* goose 的交易邊界是**單一 migration 檔**：前幾支可能已經提交，後面那支失敗才回滾它自己；非交易式（`NO TRANSACTION`）的檔可能留下部分變更。
  目前 postgres 的 80 支（001～080）⛔ 沒有任何一支是非交易式。
* 鎖等待：075 在檔內 `SET LOCAL lock_timeout = '5s'`（ALTER 要 ACCESS EXCLUSIVE，卡在盤中寫入時會排隊擋住後面的查詢）；其他檔⛔ 沒有設定。
* `-check-config` 是既有的「同一支 binary 的另一種模式」先例：只載入設定與契約、⛔ 不連 DB；`deploy.sh` 先 grep 執行檔確認新 image 認得旗標，才執行它
  （舊 binary ⛔ 不解析參數，會直接啟動完整的 backend）。
* python 兩個服務在接任務之前等 077、078 的欄位（`_schema_ready`），所以⛔ 不依賴 backend 與 python 的啟動先後。
* 舊 image（T-087 之前）啟動時照樣自動套用：DB 已經是較新的版本時，舊 binary 的 embed 裡每一支都已套用，goose ⛔ 沒有事可做——
  回到舊 image 時⛔ 不會碰 schema（第六節要實際演練確認）。
* live 的 DB 備份：`docs/` ⛔ 沒有例行的 live DB 備份程序；dump 只在搬遷與取證時做過。

## 三、設計

### D1：migration 模式（同一支 binary）

* 旗標 `-migrate=status` 與 `-migrate=up`（字串旗標；其他值直接結束、非 0）。
* 只載入設定裡的 `database` 區段並檢查它（driver、DSN 有值）；⛔ 不跑完整的設定契約（`deploy.sh` 第 5 步已經用新 image 跑過）、⛔ 不連 Redis、⛔ 不啟動排程與 HTTP。
* **`status`（唯讀）**：在唯讀交易裡讀 `goose_db_version`（見 D3 的讀法），跟 embed 的 migration 清單比對，輸出：
  * `required`：embed 的版本數與最大版本；
  * `applied`：DB 已套用的版本數與最大版本；
  * `pending`：embed 有、DB 沒有的版本清單（**含中間缺號**）；
  * `extra`：DB 有、embed 沒有的版本清單；
  * `fingerprint`：版本表「已套用集合」的 SHA-256（排序後的版本清單），給試跑與正式套用比對基準。
  輸出只有版本號與計數，⛔ 不帶 DSN 或錯誤原文；結束碼：0 成功、2 版本表不存在、1 其他錯誤。
* **`up`**：
  * 先做一次 `status`，印出基準；`pending` 是空的就直接結束（0）。
  * 連線帶 `lock_timeout`（預設 5 秒）與 `statement_timeout`（預設 10 分鐘），整體用 context 的期限（預設 15 分鐘）；三個值都可以用旗標覆寫，⛔ 不新增設定鍵（Q-B 裁決的首版預設）。
  * 連線的 `application_name` 帶**本次執行的識別**：`trading-migrator-<run_id>`（`run_id` 由 `deploy.sh` 產生、跟具名容器用同一個時間戳，經 `-run-id` 旗標傳入），
    讓 `pg_stat_activity` 只認得出**這一次**的 migrator 工作（D7 的停止確認用，⛔ 不會取消別次或別人的工作）。
  * 逐支套用（goose 的 `UpByOne` 迴圈），每支前後各記一行「版本、開始、結束、耗時」；任何一支失敗就停下、⛔ 不繼續下一支，最後再做一次 `status` 印出實際狀態。
  * 結束碼：0 全部成功、3 有一支失敗（前面的已提交）、4 逾時、1 其他。
  * `-expect-fingerprint=…`（選填）：套用前的 `fingerprint` 跟它不同就⛔ 不套用、結束碼 5（D4 正式套用時用）。

### D2：啟動時只讀檢查（live），dev 明確啟用自動套用

* 新設定鍵 `database.auto_migrate`（環境變數 `DATABASE_AUTO_MIGRATE`），**預設 false**。
  * `true`：照現在的 `RunMigrations`（dev compose 明確設 `true`）。
  * `false`：改成**唯讀檢查**：在唯讀交易裡讀版本表；版本表不存在、查詢失敗、或 embed 的任何一支⛔ 沒有套用 → log 記「缺哪幾支」（只有版本號）並結束、非 0。
    確認必要的都已套用之後，才接受 DB 有額外的新版本（記一行 Info）。
* 設定契約：production（`IsProduction()`：`APP_ENV` 是空的或 `production`）且 `auto_migrate=true` → 違反契約、啟動就擋（live ⛔ 不能靠設定錯誤退回自動套用）。
* 受影響的入口：
  * `docker-compose.dev.yml` 的 backend 加 `DATABASE_AUTO_MIGRATE: "true"`；dev smoke 腳本都經過它，照舊一鍵。
  * `docker-compose.yml`（live 範本）⛔ 不設（預設 false）。
  * Go 測試（SQLite、postgres、mysql 的 migration 測試）直接呼叫 `RunMigrations`，⛔ 不經過啟動路徑，照舊。
* python：維持等欄位（Q3）。dev 自動套用時 python 可能比 backend 先起來，照舊等到欄位出現；live 在 `up` 之前已經套用完，python 第一次探測就通過。

### D3：唯讀的版本讀法（⛔ 不用 `GetDBVersion`）

* 先確認表存在：postgres 查 `to_regclass('goose_db_version')`、SQLite 查 `sqlite_master`、MySQL 查 `information_schema.tables`；不存在 → 「版本表不存在」。
* 再讀 `SELECT version_id, is_applied FROM goose_db_version ORDER BY id`，**每個 `version_id` 取最後一列**的 `is_applied` 決定「已套用集合」：
  * goose v3.21.1 的 SQL migration 跑 down 時，會呼叫 `DeleteVersion` **刪掉**那個版本的紀錄——撤回的版本在表裡就⛔ 沒有列，自然不在已套用集合；
  * `is_applied=false` 的列是防禦性處理（舊版 goose 或手動寫入可能留下），同樣視為未套用。
* postgres 用 `BEGIN READ ONLY`；SQLite／MySQL 在測試裡驗「讀完之後表與內容都沒變」。
* 「必要清單」由 embed 目錄的檔名解析（跟 goose 用同一種解析），⛔ 不手寫版本號。

### D4：`deploy.sh` 的新流程

```text
1 preflight（含 T-084 的第一次回測檢查）→ 2 JWT → 3 git pull → 4 build → 5 新 image 的 -check-config
→ 5a 確認新 image 認得 -migrate（grep 執行檔，⛔ 不執行；比照 -check-config）
→ 5b 新 image 跑 -migrate=status 對 live DB（唯讀）：記下 base fingerprint 與 pending
→ 5c pending 不是空的：停機前試跑（D5）；失敗 → 中止，原服務照常運作
→ 5d T-084 的第二次回測檢查
→ 6 down
→ 6a pending 不是空的：備份（D6）→ 新 image 跑 -migrate=up -expect-fingerprint=base（具名容器，見 D7）
→ 6a′ 不論成功失敗：停止確認（D7）——容器已退出、PostgreSQL 上⛔ 沒有 migrator 的工作
→ 6b 再跑一次 -migrate=status：pending 必須是空的
→ 7 up -d --no-build → 8 readiness
```

* pending 是空的（多數部署）：5c、6a 整段跳過，流程跟現在一樣，只多 5a、5b 兩個唯讀步驟。
* 6a、6b 失敗：⛔ 不 `up`、⛔ 不跑 `goose down`；印出 `-migrate=status` 的結果與第五節的對應分支，結束、非 0。
  （`build` 之後 compose 的 `latest` 已經指向新 image，舊 image 只能用部署前打的回滾標籤找回；自動 `up` 會啟動新 image。）

### D5：停機前試跑

* **拋棄式 PostgreSQL**（Q-C 裁決）：跟 live 同一個 PostgreSQL 主版本的 image，在 live 主機起一個只給這次試跑用的 container（⛔ 不對外開 port、暫時的帳密、結束就刪 container 與 volume）。
  ⛔ 不在 live 的 PostgreSQL 裡建臨時 database（不需要 CREATEDB 權限，也⛔ 不跟正式資料共用實例）。
* **獨立網路**：試跑用一個新建的 docker 網路，只有拋棄式 PostgreSQL 與試跑的 migrator 在上面；試跑的 migrator 用 `docker run --network 試跑網路`（⛔ 不用 compose run，
  compose 會把它接上 live 的網路），DSN 只帶臨時庫——migrator 實體上連不到 live 的 PostgreSQL。
* **帶入的內容**：
  1. live 的 schema：`pg_dump --schema-only --no-owner --no-acl`；
  2. **`goose_db_version` 的紀錄**：`pg_dump --data-only -t goose_db_version`（`--schema-only` 只會帶到版本表的結構，⛔ 沒有紀錄；少了紀錄，goose 會在已經有物件的庫上從第一支重跑）；
  兩份都在 live 的 postgres container 裡用唯讀的方式匯出，直接接到拋棄式 container 還原，⛔ 不落地成檔案。
* **試跑前核對目標**：
  * 還原後在臨時庫建一張標記表（`t087_trial_target`，只存在臨時庫）；試跑的 migrator 啟動前，用同一個 DSN 確認標記表存在——⛔ 不存在就中止（DSN 指錯了）；
  * 在臨時庫跑 `-migrate=status`，`fingerprint` 要等於 5b 從 live 讀到的 base；不同就中止（匯出到一半有變動）。
* **試跑**：同一個新 image 跑 `-migrate=up` 對拋棄式庫；全部成功、之後 `status` 的 pending 是空的才算通過。
* **試跑的承諾只到 SQL、物件依賴與套用順序**：空表⛔ 不能驗證既有資料符不符合新的約束，也⛔ 不能量出大表改寫的耗時；這些靠 D1 的上限與第五節的復原分支。
* 試跑的 log 只留版本號、耗時與結果；拋棄式 container、試跑的 migrator、試跑網路不論成功失敗都刪（`trap`），刪完確認三者都已不存在。

### D6：停機中的備份

* pending 不是空的時（Q-A 裁決），`down` 之後、正式套用之前，對 live DB 做一份 `pg_dump -Fc` 到 live 主機的備份目錄（權限 700，檔名帶日期與 base fingerprint 前綴），
  完成後用 `pg_restore -l` 確認**檔案讀得出來**；**能不能還原**由第六節的演練實際驗證，⛔ 不以 `-l` 代替。
* 備份失敗 → ⛔ 不套用，停下（服務維持停止，照第五節「停機前就停下」的方式恢復舊服務）。
* 這段會拉長停機時間：live DB 的實際 dump 與還原耗時在演練時用作業隔離 volume 上的 live 複本量（第六節），寫進部署手冊；
  **部署窗口＝備份＋套用上限（15 分鐘）＋停止確認＋可能的還原**，⛔ 不能只算套用的時間。

### D7：正式 migrator 的具名容器與停止確認

* 正式套用用**具名**的一次性容器：`compose run --rm --no-deps -T --name stock_trading-migrator-<run_id> backend ./trading-backend -migrate=up -run-id=<run_id> …`；
  `run_id` 在 6a 開始前產生並印出，容器名稱與 `application_name` 共用它。
* 外層用 `timeout -k 10 <整體上限＋60 秒>` 包住。⚠️ `timeout` 管的是外層的 docker CLI：它被砍掉⛔ 不代表容器已經停止、更⛔ 不代表 PostgreSQL 上的工作已經結束。
* **停止確認**（6a′；成功、失敗、逾時都做；第五節的重試、還原、啟動舊服務之前也一定先做）：
  1. **容器**：`docker inspect` 那個名稱——還在跑就 `docker stop -t 30`，再不停就 `docker kill`；最後確認容器⛔ 不存在或狀態是 exited（每個 docker 呼叫都包 `timeout -k`）。
  2. **DB 工作**：唯讀查 `pg_stat_activity` 裡 `application_name = 'trading-migrator-<run_id>'` **而且** `datname` 是部署目標的 database 的連線數
     （只看筆數與狀態、⛔ 不印查詢內容）；不是 0 → 等最多 60 秒 → 仍不是 0 就對**這些 pid** `pg_cancel_backend`（取消目前的語句、交易回滾）→ 再等 30 秒 →
     仍不是 0 就對這些 pid `pg_terminate_backend` → 再確認是 0。⛔ 不對其他 `application_name`、其他 database 的連線做任何事。
  3. 三步任何一步確認不了（docker 沒回應、查詢失敗、最後仍不是 0）→ 停下、⛔ 不往下做任何復原動作，印出「需要人工確認 migrator 已停止」與容器名稱。
* 停止確認做成 `deploy.sh` 的函式，同時提供手動執行的方式（部署手冊的復原步驟會呼叫它）。
* 備份的保留：留到下一次有 migration 的部署成功、而且回滾窗口結束；空間先在 live 唯讀盤點時確認。

## 四、受影響的檔案、模組與資料流

* backend
  * `cmd/server/main.go`：`-migrate` 旗標的分流；啟動時依 `auto_migrate` 走 `RunMigrations` 或唯讀檢查。
  * `internal/database`：唯讀的版本讀法（D3）、embed 清單解析、`status`／`up` 的實作（`UpByOne` 迴圈、期限、指紋）。
  * `internal/config`：`database.auto_migrate` 的預設值與 `SetDefault`、設定契約的 production 規則。
  * 測試：三種 DB 的唯讀檢查、`status`／`up` 的結束碼與輸出、契約規則。
* `deploy.sh`（範本）：D4～D6；`scripts/test-deploy-sh.sh` 補對應的假 docker 案例。
* `docker-compose.dev.yml`：`DATABASE_AUTO_MIGRATE: "true"`。`docker-compose.yml`、`.env.example`：⛔ 不設（註解說明預設 false）。
* 文件：`development-workflow.md`（部署流程、試跑、備份、復原）、`architecture.md`（啟動順序、設定契約）、`database-schema.md`（migration 的套用方式、「先加後刪」與回滾窗口）。
* 資料流：live 的 schema 變更從「新 backend 啟動時」移到「`down` 之後、`up` 之前」；⛔ 沒有新的資料表或 API。

## 五、復原分支（裁決）

> 2026-12-02（T-092）：下表的「回滾標籤＋`up -d --no-build`」改由 `./deploy.sh --rollback` 執行（照回滾清單、`--force-recreate`、最終檢查）；
> 「套用到一半」時未完成標記停在 `deploy migrating`，一般 `--rollback` 與 `--clear-incomplete` 都拒絕，順序是停止確認 → 核對或還原 schema → `--rollback --schema-checked <run_id>`（鎖內再做一次停止確認）。
> `down` 之後實例變了、結束碼 5（基準不符）雖然⛔ 沒有套用，DB 已經跟基準不同，也走同一個門檻（T-092 實作複審）；只有備份失敗可以直接 `--rollback`。
> 有待套用的 migration 時，`down` 之前就寫 `deploy migrating`，確認實例跟基準相同才改成 `stopped`，中斷或改寫失敗都停在門檻裡。
> 一般 `--rollback` 換 image 之前還會核對目前 DB 的實例識別與版本指紋（回滾清單記的，套用成功過就是套用後的；腳本與 compose 的 backend 兩邊都查），不符就改走人工核對＋`--schema-checked`。
> 6b 寫入套用後的指紋之前，migrator 與腳本看到的實例都要等於停機前的基準。
> 5b 另外把腳本用 `APPLIED_SQL` 算的指紋跟 migrator 的逐字比對。

| 失敗點 | 處理 |
|---|---|
| 停機前（5a～5d：旗標確認、status、試跑、第二次回測檢查） | 中止部署，原服務照常運作；⛔ 沒有碰 live 的 schema |
| `down` 之後、套用之前（基準不符、備份失敗） | ⛔ 沒有碰 schema（migrator 還沒啟動）：用部署前的回滾標籤把舊 image 換回 `latest`，`up -d --no-build`（照部署手冊的 R1、R2） |
| 套用到一半失敗或逾時（6a 結束碼 3、4，或外層逾時） | 1. **停止確認**（D7）通過——容器已退出、PostgreSQL 上⛔ 沒有 migrator 的工作；2. 用 `-migrate=status` 查最後成功的版本，並對照實際 schema（失敗那支要的物件在不在）；3. **舊 image 確認相容**（已提交的那幾支都是「先加」的變更）才換回舊 image 啟動；4. 不相容、或 schema 有部分變更時，照演練過的程序從 D6 的備份**還原到乾淨的 DB**（見下）再啟動舊 image |
| 全部套用成功，新服務啟動或 readiness 失敗 | 優先換回**已驗證相容**的舊 image、保留新 schema（回滾窗口內舊版必須能讀寫新 schema）；要還原 DB 時，先確認新版啟動後有沒有寫入（`job_runs` 等的新紀錄），再決定保留或補回 |

* 部署腳本⛔ 不自動跑 `goose down`；也⛔ 不自動 `up`（理由見 D4）。
* **還原到乾淨的 DB**（⛔ 不在套用過的庫上反向修補，避免部分套用新增的物件殘留）：
  1. 停止確認（D7）通過，所有應用服務都是停的；
  2. 建新的 database、從 D6 的備份還原（v1.6：live 的 `trading_user` ⛔ 沒有 CREATEDB，見第七節的盤點）：
     * **建庫用管理帳號 `postgres`**：`CREATE DATABASE trading_restore_<時間戳> OWNER trading_user`。⛔ 不替 `trading_user` 加 CREATEDB（⛔ 不改 live 的權限）；
     * **還原用 `trading_user` 連線**：`pg_restore --no-owner --no-acl --exit-on-error`，物件自然歸它所有，跟現在 live 的擁有關係一致（`--no-owner` 讓物件歸連線的角色、
       `--no-acl` 略過原有授權），⛔ 不需要 `--role`；
     * **還原後、改名前，用 `trading_user` 把還原庫的 ACL 對齊原庫**（它是新庫的 owner，做得到；⛔ 不需要管理帳號）：
       `REVOKE ALL ON DATABASE trading_restore_<時間戳> FROM PUBLIC`、`ALTER SCHEMA public OWNER TO trading_user`、`REVOKE ALL ON SCHEMA public FROM PUBLIC`。
       原因：新建的 database 預設 PUBLIC 有 CONNECT、TEMP，public schema 預設歸 `pg_database_owner`、PUBLIC 有 USAGE；`--no-owner --no-acl` 的還原⛔ 不會改這些，
       而 live 的 `trading` 兩者都只有 owner；
     * live 現在⛔ 沒有 owner 以外的授權與預設授權（盤點確認），還原後⛔ 不需要補授權；之後若新增，要先列進清單、還原後照清單補上；
  3. 核對：
     * `-migrate=status` 的 fingerprint 等於部署時的 base、逐表筆數等於備份前記下的數字；
     * 擁有者：還原庫的 schema 物件（表、sequence、view）全部由 `trading_user` 擁有（查 `pg_class`／`pg_namespace`，列出例外，例外數必須是 0）；
     * database 與 public schema 的 owner、ACL 跟原庫**逐字相同**（`pg_database.datacl`、`pg_namespace.nspacl`）；
     * **改名之前，用正式應用帳號 `trading_user` 連還原庫實測權限**：每張應用表各做一次 `SELECT … LIMIT 1`；在一個交易裡對代表性的表（`job_runs`、`backtest_jobs`、
       `position_analyses` 等，清單在演練時定）`INSERT`、`UPDATE`、`DELETE` 一筆後 `ROLLBACK`；每個 sequence `nextval` 一次（sequence 前進⛔ 不影響正確性，只會跳號）；
       任何一項失敗就⛔ 不改名、先修權限；
  4. 切換：確認兩個 database 都⛔ 沒有連線後，**用管理帳號 `postgres`** 把 `trading` 改名成 `trading_failed_<時間戳>`、`trading_restore_<時間戳>` 改名成 `trading`
     （改名要 owner 加上 CREATEDB，`trading_user` 做不到）；改名⛔ 不影響 owner 與 ACL；
  5. 用回滾標籤啟動舊 image，跑部署手冊的部署後確認；`trading_failed_<時間戳>` 留到原因查清楚、確認不需要之後才刪。
  管理帳號只用在建庫與兩次改名；`postgres` 在 live 的 DB 容器內以本機連線使用（跟 `trading_user` 一樣經 `docker exec`），由專人執行。
  這套程序（建庫與改名用管理帳號、ACL 對齊）在 dev 驗證過（第七節「還原程序修正的 dev 驗證」）。
* **回滾窗口**：有 migration 的部署之後，到下一次確認不再回滾之前，舊版必須能讀寫新 schema。拆除欄位、切斷舊的寫法要等回滾窗口結束後的另一次 migration（「先加後刪」）。
  每支新 migration 在計畫書裡要寫明它屬於「先加」還是「後刪」。

## 六、測試與驗證

**Go（`backend/scripts/test.sh`）**

* 唯讀檢查（SQLite＋postgres；MySQL 用 `test-mysql-migrations.sh`）：版本表不存在 → 拒絕、⛔ 沒有建表；缺中間一支（例如刪掉 079 的那一列）→ 拒絕並列出 079；
  全部都在 → 通過；多一支 embed 沒有的版本 → 通過並記 Info；**實際跑一次 goose down**（撤回最後一支，goose 刪掉它的紀錄）→ 拒絕並列出那一支；
  某版本最後一列是 `is_applied=false`（防禦性，手動寫入）→ 視為未套用；檢查前後版本表的內容與結構都沒變。
* `-migrate=status`：輸出的 pending（含中間缺號）、extra、fingerprint；結束碼 0／2／1。
* `-migrate=up`：全部成功 → 0；第二支故意失敗（測試用的 embed 目錄）→ 結束碼 3、第一支已提交、第二支沒有；
  另一個連線持有表鎖 → 在 `lock_timeout` 內失敗、⛔ 不無限等；整體期限到 → 結束碼 4；`-expect-fingerprint` 不符 → 5、⛔ 沒有套用任何一支。
* 設定契約：production＋`auto_migrate=true` → 違反；dev 預設 false 時，啟動走唯讀檢查。
* 反證：唯讀檢查改回只看最大版本 → 「缺中間一支」的案例要失敗；拿掉 `-expect-fingerprint` 的比對 → 不符的案例要失敗。

**`scripts/test-deploy-sh.sh`（假 docker）**

* pending 空：⛔ 沒有試跑、⛔ 沒有備份、⛔ 沒有 `-migrate=up`；順序照舊。
* pending 不空、試跑成功：試跑在 `down` 之前、備份與正式套用在 `down` 之後 `up` 之前、正式套用帶 `-expect-fingerprint`；之後才 `up`。
* 試跑失敗、base 不符、新 image 不認得 `-migrate` → 停在 `down` 之前。
* 備份失敗、正式套用結束碼 3／4／5 → ⛔ 沒有 `up`、⛔ 沒有 `goose down`；訊息有對應的下一步。
* 拋棄式 container、試跑 migrator、試跑網路在成功與失敗兩種路徑都被刪除；試跑的 migrator 是 `docker run --network 試跑網路`、⛔ 不是 compose run。
* 試跑目標的標記表不存在 → 停在 `down` 之前。
* 正式套用的容器有固定格式的名稱；外層 timeout 砍掉 docker CLI 之後，假 docker 的容器仍「在跑」→ 停止確認會 stop／kill 它，確認退出後才印復原訊息；
  `pg_stat_activity` 仍有 migrator 的連線 → 依序 cancel、terminate；仍然不是 0 → 停下、印「需要人工確認」，⛔ 沒有任何復原動作。

**dev 演練（上 live 之前必做，記錄耗時與結果）**

在 dev 用拋棄式的 PostgreSQL 與作業隔離 volume 上的 live 複本做，⛔ 不碰一般的 dev DB：

1. **前一支成功、下一支失敗（依資料觸發）**：在演練用的分支加兩支測試 migration（⛔ 不 commit 到 init）：
   * 第一支：新增一個可為 NULL 的欄位（「先加」，舊版相容）；
   * 第二支：加一個 `CHECK` 約束，**只有正式演練庫裡事先放的測試資料會違反**（試跑的臨時庫只有 schema、沒有資料，所以試跑會通過）。
   跑一次完整的 `deploy.sh`（dev 的目錄配置，正式目標是演練庫）→ 要證明：
   * 試跑**通過**（5c 沒有擋下）；
   * 正式套用時第一支**已提交**、第二支失敗（結束碼 3），`status` 顯示第一支在、第二支不在；
   * 停止確認通過；腳本⛔ 沒有 `up`，服務維持停止；
   * 照第五節換回舊 image 啟動成功、舊版能讀寫（第一支加的欄位不影響它）。
2. **外層逾時（獨立的故障注入）**：只縮短 migrator 的整體上限時，會先收到 migrator 自己的逾時（結束碼 4），驗不到「docker CLI 已退出、容器仍在跑」。所以演練另外注入：
   * migrator 的整體上限、語句上限、鎖等待都維持很長（例如 1 小時），第二支是會長時間等鎖的變更、另一個連線持有那張表的鎖；
   * **只把外層的 timeout 調短**（演練用的 `deploy.sh` 參數）→ 外層 timeout 砍掉 docker CLI，容器與 DB 連線都還在；
   * 要證明：停止確認找到那個具名容器並把它停掉、查到 `trading-migrator-<run_id>` 在目標 DB 的連線、依序 cancel／terminate 到歸零；**歸零之前**腳本⛔ 沒有任何復原動作；
     持有鎖的那個連線與同時存在的另一個 migrator 識別的連線（模擬別次）⛔ 沒有被取消；那支的交易已回滾、`status` 顯示它沒有套用。
3. **schema 升級成功、服務換版失敗**：migration 成功、讓新 backend 的 readiness 失敗（演練用的故障設定）→ 換回舊 image、保留新 schema，舊版能讀寫（含 python 兩個服務）。
4. **備份可還原、切回舊服務**：接著第 1 項的狀態（第一支已提交），照第五節「還原到乾淨的 DB」做完五步：新 database 從 D6 的備份還原、fingerprint 等於 base、逐表筆數相同、
   改名切換、用舊 image 啟動並通過部署後確認；確認第一支新增的欄位在切換後的 `trading` 裡**不存在**（⛔ 沒有殘留）。
   還原與權限驗證都用演練庫的正式應用帳號做（演練庫的帳號配置比照 live：應用帳號擁有物件、管理帳號另一個）；另做一次反證——故意用管理帳號還原、⛔ 不帶 `--role`，
   權限實測要失敗，證明這一步驗得出問題。另外用作業隔離 volume 上的 live 複本量 dump 與還原的耗時。
5. **舊 image 碰到較新的 schema**：T-087 之前的 image 啟動時⛔ 沒有改動 schema（自動套用無事可做）；T-087 之後的舊 image 啟動時唯讀檢查通過（DB 多出的版本被接受）。

### dev 演練的做法（v1.3，2026-11-26）

**環境**：全部在 dev 帳號的 rootless Docker 裡做。live 跑在另一個帳號的 Docker，dev 帳號看不到，所以演練⛔ 不會碰到 live。

* **repo 外的作業目錄** `~/t087_rh/`（權限 700，⛔ 不進版控）：
  * `scripts/`：演練用的 `deploy.sh` 副本、`compose.yml`、`.env`（600）；
  * `redis/.env`；
  * `build/`：本機 repo 的 clone，origin 指向本機 repo、⛔ 不連 GitHub；
  * `backups/`（700）；
  * `creds/`：臨時密碼；
  * `rec/`：每一項的輸出與耗時。
* **DB 與 Redis 的 stack**：dev compose 加作業隔離 override，做法照 `development-workflow.md`「在 dev 查 live 的真實資料：作業專用 volume」：
  * 新的作業 volume `stock_trading_dev_t087_pgdata`、`stock_trading_dev_t087_redisdata`；
  * 撤掉所有 port、用臨時密碼；
  * 只啟動 postgres 與 redis。

  跟 live 一樣，DB 在另一個 stack，`deploy.sh` 的 `down` ⛔ 不會停到它。
* **資料**：用 11-13 的 live 分析快照（`~/i131_merge/live/` 那份；migration 版本 76、51 張表），先核對 SHA-256，再還原成作業庫的 `trading`。
  帳號比照第五節：
  * 管理帳號：image 的 `POSTGRES_USER`（superuser）。
  * 應用帳號：`trading_user`（LOGIN、非 superuser、CREATEDB），擁有所有物件（`pg_restore --no-owner --no-acl --role=trading_user`）。

  backend、python 兩個服務和 `deploy.sh` 的 `DB_USER` 都用 `trading_user`。
* **應用 stack**：`compose.yml` 是 repo `docker-compose.yml` 的副本，只改四處：
  * `name: stock_trading_dev_t087`；
  * 網路改成 external 的 `stock_trading_dev_net`，拿掉 `proxy_net`；
  * 三個服務的 `DATABASE_DSN` 從 `environment` 移到 env_file，改帶應用帳號與臨時密碼；
  * env_file 的路徑。
* **`deploy.sh` 只改「要填的值」**：`DB_CONTAINER=stock_trading_dev-postgres-1`、`DB_USER=trading_user`、`DB_NAME=trading`、`TRIAL_PG_IMAGE=postgres:16-alpine`，
  另外填 `BACKUP_DIR`、`PROJECT_DIR`、`DEPLOY_BRANCH`、`REDIS_ENV_FILE`。
* **演練用的 migration 與故障注入**：放在 `build/` 裡，**⛔ 不 commit**。`deploy.sh` 只擋追蹤中檔案的修改，未追蹤的檔案照樣會進 build context，go:embed 讀得到。
  編號接在 080 之後（081、082）。

**順序**：每一項都記錄開始與結束時間、`deploy.sh` 的結束碼與關鍵輸出、試跑／備份（含檔案大小）／套用／還原各自的耗時。

0. **R0 部署舊版**：`build/` checkout 在 `init`，用 `init` 的 `deploy.sh` 部署。舊 backend 啟動時會自動套用 077～080，跟 live 現在的做法相同。
   三個 image 打上回滾標籤 `:rh-init`。
1. **R1 第一次部署 T-087**（第七節的縮影）：`build/` 換到 `t087`，用 `t087` 的 `deploy.sh`。
   * pending 是空的 → 只跑 5a、5b，⛔ 沒有試跑、備份與套用；
   * backend 走唯讀檢查，readiness 通過；
   * 打上回滾標籤 `:rh-t087`。
2. **演練 1（前一支成功、下一支失敗）**：
   * 081：在 `job_runs` 加一個可為 NULL 的欄位；
   * 082：加 `CHECK (job_name <> 't087_rh_poison')`；
   * 部署前，用管理帳號在作業庫的 `job_runs` 插一筆 `t087_rh_poison`。試跑的臨時庫只有 schema、沒有這筆資料，所以試跑會通過。

   要證明的照上面第 1 項。之後把 `:rh-t087` 換回 `latest`，`up -d --no-build`，確認 backend 的唯讀檢查接受多出來的 081（第 5 項的後半）。
3. **演練 4（備份可還原）**：接著演練 1 的狀態，用演練 1 的備份照第五節的五步做。
   * 反證：另建一個 database，用管理帳號還原、⛔ 不帶 `--role`，權限實測要失敗；做完刪掉。
   * 切換後用 `:rh-t087` 啟動、跑部署後確認，並確認 081 的欄位⛔ 不在。

   這一步做完，作業庫回到 080。
4. **演練 2（外層逾時）**：
   * 事先用應用帳號建一張表 `t087_rh_lockme`（試跑的 schema 匯出會帶到它）；
   * 081 同演練 1；082 是 `ALTER TABLE t087_rh_lockme ADD COLUMN …`；
   * 部署前開兩條連線：
     * 持有鎖的連線：`application_name` 是 `t087-rh-holder`，在交易裡 `LOCK TABLE t087_rh_lockme IN ACCESS SHARE MODE`。
       用 ACCESS SHARE 是因為試跑與備份的 `pg_dump` 也要拿 ACCESS SHARE，要讓它們⛔ 不被擋；只有 082 的 ALTER 會等。
     * 模擬別次 migrator 的連線：`application_name` 是 `trading-migrator-decoy`，閒置。
   * 演練用的 `deploy.sh`：鎖等待、語句上限都設成 60m，整體期限 3600 秒，**只把外層 timeout 設成 30 秒**。

   要證明的照上面第 2 項。做完放掉持有鎖的連線。
5. **演練 3（schema 成功、服務換版失敗）**：
   * 082 換成會成功的版本（`t087_rh_lockme` 再加一個欄位）。
   * 另加一個未追蹤的 Go 檔做故障注入：⛔ 不帶參數啟動（也就是正式服務）時，3 秒後結束。`-check-config`、`-migrate` 都帶參數，⛔ 不受影響，所以只有新 image 的服務起不來。
   * 預期 readiness 失敗，然後換回 `:rh-t087` 啟動。
   * **讀寫的確認**：
     * backend 與 python-server 的 `/health` 正常，RestartCount 是 0；
     * 照「dev 取得 JWT」建一個驗收帳號，送一個 1 檔、短區間的回測，python-worker 接手並跑到 `done`。這樣 backend 寫、worker 讀寫都有走到。
   * 最後換成 `:rh-init` 啟動一次（第 5 項的前半）：啟動前後的 fingerprint，以及 `t087_rh_lockme`、`job_runs` 的欄位清單，都⛔ 沒有變。

**結束**：
* 每一項的紀錄整理進本節。
* 應用 stack `compose down`（project `stock_trading_dev_t087`，⛔ 不帶 `-v`），刪掉 `:rh-*` 標籤，確認試跑沒有殘留（應為 0）；DB 與 Redis 用 `stop`。
* 作業 volume、`backups/`、`~/t087_rh/` 裡都有 live 的真實資料：先列出要刪的對象給使用者確認，再逐一指名刪除（⛔ 不用 `down -v`）。

### dev 演練紀錄（2026-11-26 09:46～10:20，`t087` 分支 `50a5ee2`）

**結論**：R0、R1 與五項演練都照預期走完。發現一個部署手冊的缺口：readiness 失敗之後的回滾，只重新標 `latest` 再 `up -d --no-build` 是不夠的（見下方「發現」）。

**環境**：照上一節的做法建好。11-13 的 live 快照核對 SHA-256 OK，用管理帳號帶 `--role=trading_user` 還原，rc 0、68 秒；51 張表、擁有者例外 0，PostgreSQL 16.15，DB 479 MB。
隔離檢查：`config` 檢查通過；兩個容器只掛作業 volume，⛔ 沒有發布 port；`ss` 上 15432、16379、18080、18001 都⛔ 沒有在監聽。

| 項目 | 結果 |
|---|---|
| R0 舊版（`init` 的 `deploy.sh`） | 第一次被設定契約擋在 `down` 之前（`FINMIND_API_KEY:public_example`；演練的 `.env` 是範本的空值，改成假的值）。第二次 rc 0：舊 backend 啟動時套用了 077～080，readiness 第 1 次確認就通過 |
| R1 第一次部署 T-087 | rc 0：`pending -`，只跑 5a、5b；⛔ 沒有試跑、備份、套用（`backups/` 是空的、⛔ 沒有試跑容器）。backend 的 log 是 `schema check passed (read only)`、required 80；`goose_db_version` ⛔ 沒有新增任何一列 |
| 演練 1（前一支成功、下一支失敗） | 試跑 81、82 都 ok（臨時庫沒有資料）。正式套用：81 ok，82 `failed (sqlstate 23514)`，`after pending 82`，結束碼 3；停止確認通過，⛔ 沒有 `up`。`status` 是 applied 81、pending 82；欄位在、約束不在，⛔ 沒有連線殘留。`:rh-t087` 換回 `latest` 啟動：唯讀檢查通過，並記一筆 `database has migrations newer than this image (accepted)`，extra 81；三個服務的 RestartCount 都是 0 |
| 演練 4（備份可還原） | 演練 1 的備份（`pg_restore -l` 讀得出來）用**應用帳號**建庫、還原：rc 0、53 秒。fingerprint 等於 base（`dc284764…`）。逐表筆數：54 張表裡只有 `goose_db_version` 差 1（失敗的庫多 081 那一列），其他 53 張相同。權限實測：擁有者例外 0、54 張表都 SELECT 得到、`job_runs`／`backtest_jobs`／`candles`／`position_analyses` 的 DML 都成功（之後 ROLLBACK）、43 個 sequence 都能 `nextval`。**反證**：管理帳號、⛔ 不帶 `--role` 還原，擁有者例外 245 個，權限實測在第一張表就 `permission denied`（rc 3），做完刪掉。兩個 database 都⛔ 沒有連線之後，用應用帳號改名（70 ms），應用帳號有權限。用 `:rh-t087` 啟動通過，fingerprint 等於 base，081 的欄位與 082 的約束都⛔ 不在 |
| 演練 2（外層逾時） | 部署前另開三條連線：持有 ACCESS SHARE 的 `t087-rh-holder`；閒置的 `trading-migrator-decoy`；**另一個 database**（`trading_failed_*`）上 `application_name` 跟本次完全相同的連線（`DEPLOY_RUN_ID` 事先固定）。試跑通過。正式套用：81 ok，82 開始等鎖；30 秒後外層 timeout 到期 → 停止確認：容器還在（running），`docker stop` → 等 60 秒，連線還在 1 條 → `pg_cancel_backend` → 歸零 → 才印復原訊息（rc 1，外層 timeout 那一條）。三條另開的連線都還在，鎖也還在；082 已回滾（欄位⛔ 不在、`pending 82`），81 已提交。具名容器⛔ 沒有殘留 |
| 演練 3（schema 成功、服務換版失敗） | 試跑、備份、套用 82 都 ok，`pending -`；`up` 之後 backend 重啟（RestartCount 2），readiness 判定失敗，⛔ 沒有自動回滾。回滾到 `:rh-t087` 之後：backend 與 python-server 的 `/health` 都 ok，RestartCount 都是 0，唯讀檢查接受 extra 81、82；用新的驗收帳號送 1 檔回測（`2330`，01-02～03-31），python-worker 跑到 `done`，`backtest_results` 有 1 筆，worker 的 log ⛔ 沒有 Traceback |
| 第 5 項前半（T-087 之前的 image） | 換成 `:rh-init`（down 之後才 up）：舊 backend 啟動時跑 goose，回報 `migrations applied … version 82`，⛔ 沒有要套用的。啟動前後的快照完全相同：`goose_db_version`（83 列，md5 相同）、public 的 741 個欄位、124 個約束 |

⚠️ 演練 4 的應用帳號有 CREATEDB，建庫與改名都由它做；live 的 `trading_user` ⛔ 沒有 CREATEDB，而且 live 的 database 與 public schema 的 ACL 不是預設值（第七節盤點）。
這兩點的差異由第七節「還原程序修正的 dev 驗證」補驗，第五節的程序已經照它修正（v1.6）。

**耗時**（DB 479 MB，`-Fc` 備份約 88 MB；live 現在的資料比 11-13 多，上 live 前要用盤點的 DB 大小重新估）：
* build：backend 有改程式時約 2 分 10 秒；python 兩個用快取，各約 1 秒。
* 試跑（建網路、臨時 PostgreSQL、匯 schema、status、up、清理）：7 秒。
* `down`：1～11 秒。
* 備份（`pg_dump -Fc` 加 `pg_restore -l`）：37～38 秒；單獨的 `pg_dump -Fc`：46 秒。
* 正式套用：每支 10 ms 左右。
* 停止確認：正常結束時 1 秒內；外層逾時時 62 秒（STOP_WAIT 60 秒之後才 cancel）。
* 還原（應用帳號）：53 秒；改名：70 ms。
* 停機時間：演練 3 從 `down` 到 readiness 判定共 41 秒；演練 2 從 `down` 到印出復原訊息共 2 分 21 秒（其中外層 timeout 30 秒、停止確認 62 秒）。

**跟做法不同的地方**：
* 演練 3 的故障注入改成「⛔ 不帶參數啟動時**立刻**結束」，⛔ 不是原本寫的 3 秒後才結束：R1 的 readiness 第 1 次確認就通過，表示 backend 3 秒內就會回 `/health`，所以延遲 3 秒才結束的話，readiness 可能誤判成通過。
* 演練 2 多加了一條連線：另一個 database 上、`application_name` 跟本次相同，用來證明停止確認只限目標 DB。
* 演練的 `.env` 加了假的 `FINMIND_API_KEY`（理由見上表 R0）。

**發現（部署手冊的缺口，2026-11-26 已修進 `development-workflow.md`「部署腳本：失敗即停」的「部署失敗時」）**：readiness 失敗時三個服務都已經 `up`、還在跑（backend 在重啟循環，python 兩個正常在跑）。照手冊把 `latest` 標回回滾標籤、再 `up -d --no-build`，
**只有 backend 被重建**（它當時不是 running）；python 兩個容器⛔ 沒有被重建，還是用新 image（Compose v5.7.0：image 的標籤改了，⛔ 不算設定變更）。
先 `down` 再 `up -d --no-build`，三個都換回了回滾標籤的 image（逐一用 image ID 核對）。手冊「在 `down` 之後失敗時，三個服務都已經停了」只適用於 6a、6b 的失敗；
readiness 失敗的回滾要先 `down`（或 `up -d --no-build --force-recreate`），最後還要逐一核對容器的 image ID 等於回滾標籤。

## 七、上 live

* 前提：T-084 已實作並通過 review；T-087 的演練全部通過。兩者合併成**一次** live `deploy.sh` 換檔（照 I-132「先試跑、再換檔」，T-084 計畫書第八節的核對一併做；T-084 已於 2026-12-02 收斂，原文 `git show 79f6ef0:docs/plans/t084-deploy-backtest-check.md`）。
  T-087 的演練延後時，T-084 先單獨換檔。
* 換檔之後的第一次部署：
  * 先部署 T-087 的程式本身（新 image 有 `-migrate`；DB 已是最新、pending 空，所以只會跑 5a、5b）；
  * backend 改成唯讀檢查啟動，readiness 通過。
* 實作前的 live 唯讀盤點（指令另給）：PostgreSQL 的主版本與 image（live 主機上有沒有同版本的 image）、主機的可用記憶體與磁碟（試跑容器、備份目錄）、DB 大小、
  `goose_db_version` 的已套用集合跟 init 的 embed 清單一致、目前有沒有其他長時間連線（只看筆數與 `application_name`）、`trading_user` 能不能建 database 與改名（還原程序用）、
  **現有物件的擁有者與 owner 以外的授權**（還原後要一致；只列角色與物件數，⛔ 不列資料）。

### live 唯讀盤點的結果（2026-11-26 10:47，專人執行；腳本 sha256 `12781052…`，先在 dev 實跑過）

11-28（I-139）、11-30（I-141）兩次部署之後，fingerprint、`deploy.sh` 與 build 目錄、DB 大小都會變；T-087 上版前要重跑同一份腳本，比對有變的部分。

| 項目 | 結果 | 對 T-087 的意思 |
|---|---|---|
| 主機 | 2 CPU；available 4022 MiB；`/` 剩 49G（docker 的資料目錄 `/home/app/.local/share/docker`、`/opt/stacks` 都在同一個檔案系統）；`flock`、`timeout` 都有 | 記憶體高於 build 的下限 1536 MiB；備份的空間足夠。live 的 Docker 也是 rootless，跟 dev 演練的環境相同 |
| docker | Engine 29.9.3、Compose 5.7.0（跟 dev 相同）；DB 容器 `postgres-postgres-1` 用 `postgres:16-alpine`（`aa6cb33c…`），在 `trading-net` 上的別名有 `postgres`；主機上有同一個 image；`pg_dump`／`pg_restore` 都是 16.15 | `TRIAL_PG_IMAGE="postgres:16-alpine"` 可以直接用、⛔ 不用另外拉 image；Compose 版本相同，所以演練發現的回滾行為（標籤改了⛔ 不會重建容器）在 live 一樣適用 |
| DB | PostgreSQL 16.15；`trading` 768 MB（dev 演練是 479 MB，約 1.6 倍）；最大的是 `candles` 356 MB | 用演練的比例估：備份約 60 秒、還原約 90 秒、備份檔約 140 MB |
| migration | 已套用 79 支、最大 79；fingerprint `a0312d37…`＝「1～79」的 SHA-256 | 跟 init 的 embed（80 支）只差 080（I-139 的 migration，11-28 部署後才會套用）；⛔ 沒有缺號、⛔ 沒有多出來的版本 |
| 連線 | 只有 `trading` 上 7 條 `idle`、`application_name` 是空的（最長 4 天多，是 live 服務的連線池） | ⛔ 沒有其他長時間的連線；停止確認只看 `trading-migrator-<run_id>`，碰不到它們 |
| 角色 | `postgres`：superuser；`trading_user`：**非 superuser、⛔ 沒有 CREATEDB**、可登入；⛔ 沒有角色成員關係 | **第五節的還原程序要改**：`trading_user` 建不了 database，也改不了名（改名要 owner 加上 CREATEDB）。見下方「待確認」 |
| database | `trading`、`trading_test` 的 owner 都是 `trading_user`，ACL 都是 `{trading_user=CTc/trading_user}`（PUBLIC ⛔ 沒有 CONNECT、TEMP） | 新建的還原庫預設 PUBLIC 有 CONNECT、TEMP，要對齊 |
| 物件 | public 的表 53、index 146、sequence 42 全部歸 `trading_user`；public schema 的 owner 是 `trading_user`、ACL 是 `{trading_user=UC/trading_user}`；`plpgsql` 歸 `postgres`（PostgreSQL 內建） | 新建的庫裡，public schema 預設歸 `pg_database_owner`、PUBLIC 有 USAGE，`--no-owner --no-acl` 還原⛔ 不會改它，要對齊。**dev 演練沒有涵蓋這一點**（dev 的 public 是預設值） |
| 授權 | owner 以外的授權、預設授權都⛔ 沒有 | 還原後⛔ 不需要補授權 |
| 回測 | pending 0、running 0 | — |
| 服務設定 | 三個服務的 DSN 都是 `trading_user@postgres:5432/trading`；`DATABASE_AUTO_MIGRATE` 都⛔ 沒有設定 | `DB_USER=trading_user` 跟 migrator 的 DSN 是同一個帳號；backend 換成 T-087 之後會走唯讀檢查 |
| 部署目錄 | live `deploy.sh` sha256 `abcf1c01…`＝init 的 `deploy.sh` 只改 3 行；`PROJECT_DIR` 是 `/opt/stacks/deploy/stock_trading/build/stock_trading/`；`/opt/stacks/deploy` 歸 `app`、權限 700 | 盤點腳本把 build 目錄寫錯（少了 `build/stock_trading`），另外補查：build 目錄在 `init`、`941f11e`、追蹤中的檔案⛔ 沒有修改（`941f11e` 是 `origin/init` 的祖先，之後的 13 個 commit 含 I-139，等 11-28 部署）；部署帳號是 `app`；`/opt/stacks/deploy/*`、`/opt/stacks/scripts/*` 都歸 `app`。`BACKUP_DIR` 定為 `/opt/stacks/deploy/db-backups`（新建、700；上一層 `/opt/stacks/deploy` 已經是 700、歸 `app`）；⛔ 不放在 `/opt/stacks/deploy/stock_trading` 底下（那一層是 775） |

**第五節還原程序的修正（2026-11-26 使用者確認，已改進第五節）**：建庫與改名改用管理帳號 `postgres`；還原、ACL 對齊、核對、權限實測都用 `trading_user`；
⛔ 不替 `trading_user` 加 CREATEDB。

### 還原程序修正的 dev 驗證（2026-11-26，全部通過）

dev compose 的 postgres（16.15）裡另建專用的帳號與 database，照 live 的盤點重現權限配置，用合成資料；⛔ 沒有用 live 資料、⛔ 沒有碰 dev 的 `trading`；做完全部刪除。

* **配置**：管理帳號是 dev 的 superuser；應用帳號 `t087_app` 是 NOSUPERUSER、NOCREATEDB；正式庫 `t087_acl_src` 的 database ACL 是 `{t087_app=CTc/t087_app}`，
  public schema 歸 `t087_app`、ACL 是 `{t087_app=UC/t087_app}`，跟 live 同形。兩張表（含 FK 與 index），共 2500 列。
* **結果**（一共 17 項，失敗 0）：
  1. 應用帳號 `pg_dump -Fc`：rc 0。
  2. 反證：應用帳號自己 `CREATE DATABASE` 被拒絕（`permission denied to create database`）。
  3. 管理帳號 `CREATE DATABASE … OWNER t087_app`；應用帳號 `pg_restore --no-owner --no-acl --exit-on-error`：rc 0。
  4. 反證：對齊之前核對失敗、2 行不同：database ACL 是預設值；public schema 歸 `pg_database_owner`、ACL 是 `{pg_database_owner=UC/pg_database_owner,=U/pg_database_owner}`。
  5. **對齊的三條由應用帳號執行成功**（⛔ 不需要管理帳號）；之後 owner、ACL、owner 例外（0）、筆數、sequence 都跟正式庫逐字相同。
  6. 權限實測：SELECT、INSERT、UPDATE、DELETE（之後 ROLLBACK）、`nextval` 都成功；只有 sequence 跳號 +2，是預期內的。
  7. 反證：應用帳號改名被拒絕（`permission denied to rename database`）。
  8. 兩個庫都⛔ 沒有連線之後，管理帳號改名成功；切換後的庫跟改名前的還原庫逐字相同（改名⛔ 不影響 owner 與 ACL），應用帳號連得上。
  9. 測試用的 database 與帳號都已刪除。
* 第一次執行有 1 項失敗：腳本拿切換後的快照去跟「權限實測之前」比，sequence 因為 `nextval` 跳號而不同。這是腳本比錯對象，⛔ 不是程序的問題；改成跟「權限實測之後」比，跳號另外確認剛好 +2，第二次全部通過。

### live `deploy.sh` 換檔程序（草稿，2026-11-26；T-084＋T-087 一次換）

> ⚠️ **2026-12-02 起改成 T-084＋T-087＋T-092 一次換**（T-092 計畫書第八節裁決「甲」，原文 `git show 79f6ef0:docs/plans/t092-deploy-rollback.md`：`t092` 分支從 `t087` 開、三案一起驗收）。
> T-092 改了 `deploy.sh`，下面事先算好的範本與新檔 SHA-256、兩支輔助腳本與交付區塊都要在合併後照本節的規則**重算、重做、重測**；要換的行仍是 6 行（T-092 ⛔ 沒有新增要填的值）。
> 換上之後到第一次部署之前還沒有回滾清單：那一次部署前照舊手動打 `pre-<案號>` 標籤當備援，部署本身會建立第一份清單。
> 第五節復原分支裡「用部署前的回滾標籤…」改由 `./deploy.sh --rollback` 執行；「套用到一半」的順序與 `--rollback --schema-checked` 見部署手冊（`development-workflow.md`「回滾」）。

**時機與順序**：11-30 I-141 上 live 之後；t084、t087 合併進 `init` 並推上去之後；任何一個⛔ 沒有在部署的時段（只換腳本、⛔ 不部署、⛔ 不碰服務）。
順序一定是「合併 → 換檔 → 第一次部署」：
* 換檔前⛔ 不能用舊的 `deploy.sh` 部署合併後的程式。T-087 的 backend 預設只做唯讀檢查，舊腳本又⛔ 沒有套用 migration 的步驟，有待套用的版本時 backend 會起不來。
* 新的 `deploy.sh` 碰到 T-087 之前的程式，會停在 5a（新 image 不認得 `-migrate`），停下時服務⛔ 沒有被 down。所以換檔比合併早也不會出事，只是不能部署。
* **i140 比 T-087 先上**（使用者 2026-11-27 裁決）：i140 新增 migration `081_signal_timeframe`（三種 DB 各一份），照舊由 backend 啟動時自動套用；
  所以 T-087 的第一次部署時，live 已經是 1～81。i140 要在 t087 合併進 `init` **之前**部署完——t087 合併之後 backend 只做唯讀檢查，
  這時再部署含 081 的程式就得走新的 `deploy.sh`（那樣 081 會變成第一支走試跑、備份、套用的 migration，跟這次的安排不同）。
  換檔前重跑的盤點要確認 live 已套用 81 支、fingerprint `1cf3f824…`；不是的話就停下，重新確認順序。

**要改的行**：範本「要填的值」裡的 6 行。`PROJECT_DIR`、`DEPLOY_BRANCH`、`REDIS_ENV_FILE` 沿用 live 現在的值，加上 `DB_CONTAINER`、`DB_USER`、`BACKUP_DIR`。
`TRIAL_PG_IMAGE`、`DB_NAME` 的預設值就是 live 的值（第七節盤點）。`development-workflow.md` 原本寫的「七行」已經更正為六行。

**事先算好的 SHA-256**（草稿依 `t087` 分支的 `deploy.sh`；i140、i141 都⛔ 沒有改 `deploy.sh`，合併後應該不變）：
* live 現在的 `deploy.sh`：`abcf1c01…`（init 版的範本只改 3 行；第七節盤點）；
* 範本（合併後 `origin/init` 的 `deploy.sh`）：`f84d525f23a7a1c2…`；
* 換上的新檔：`b3cd697ff4b6fdf8…`。

合併之後先在 dev 核對 `origin/init:deploy.sh` 的 SHA-256 還是 `f84d525f…`；不同就重算新檔的 SHA-256、重做兩支腳本與交付區塊，並重新實測。

**2026-12-02 合併後重算**（`origin/init` `74f68f0`；T-092 改了 `deploy.sh`，所以跟上面的草稿不同。上面三個值與 `~/t087_swap/` ⛔ 不再使用）：
* 範本：`c95744cdc8a992d9…`；要換的 6 行在範本裡各剛好 1 行，`DB_NAME`、`TRIAL_PG_IMAGE` 的預設值不變。
* 換上的新檔：`8baf84f041c72e01…`（跟範本剛好差 6 行）。
* `t087swap_prep.sh`：`7b17d86fbf52…`（只改了開頭的說明與兩個 SHA-256 常數）；`t087swap_dbcheck.sh`：`4101e7fe…`（⛔ 沒有變，交付區塊跟 11-26 相同）。
* 材料在 repo 外的 `~/t092_swap/`（700；含 `SHA256SUMS`、兩個交付區塊、預期的新檔）。
* dev 重測（2026-12-02）：產生腳本的正常情況（跟預期的新檔完全相同、權限沿用舊檔）與 5 個反證（範本被改、暫存檔已存在、`.partial` 已存在、範本少一行、多一行）都照預期，
  原本就存在的檔案⛔ 沒有被動到、⛔ 沒有留下暫存檔；兩支 shellcheck 都⛔ 沒有警告；兩個交付區塊在 zsh、bash 模擬每行前後多出空白貼上，還原出來的檔案都跟原檔相同。
  核對腳本⛔ 沒有改，⛔ 沒有重測。
* `docker-compose.yml` 範本在這次合併只多了註解（`DATABASE_AUTO_MIGRATE` ⛔ 不設），live 的 `compose.yml` ⛔ 不用改；換檔前核對 live backend 的環境變數⛔ 沒有 `DATABASE_AUTO_MIGRATE`。
* 合併後的 `init` 已重跑：`backend/scripts/test.sh`、`scripts/test-postgres-migrations.sh`（含 081）、`scripts/test-deploy-sh.sh`（271 項）、實機演練（23 項）都通過；
  1～81 的版本指紋用 `APPLIED_SQL` 的規則算是 `1cf3f8241f79…`，跟下面第一次部署的預期相同。

**兩支輔助腳本**（repo 外的 `~/t087_swap/`，700；含 `SHA256SUMS`、交付用的 base64 區塊、預期的新檔）：
* `t087swap_prep.sh`（`215d2a43…`）：
  * 核對範本的 SHA-256；
  * 暫存檔、`.partial` 已經存在就停下，⛔ 不覆寫也⛔ 不刪；
  * 6 行逐一替換，每一行在範本裡都要剛好 1 行，換完也要剛好 1 行；
  * 跟範本比要剛好改了 6 行，新檔的 SHA-256 要相符；
  * 權限沿用舊檔，才把 `.partial` 改名成 `deploy.sh.t087`；
  * 任何一項不符就停下，只清掉這一次建立的暫存檔。
* `t087swap_dbcheck.sh`（`4101e7fe…`）：T-084 第八節的「核對查的是正在用的那個 DB」。
  * 三個服務 DSN 的 host 要是 `postgres` 或 `postgres-postgres-1`、database 要是 `trading`（⛔ 不印 DSN 與密碼）；
  * 從 python-server 用它自己的 DSN 查實例識別（SQL 跟 `deploy.sh` 的 `INSTANCE_SQL` 相同），跟用 `DB_CONTAINER`／`DB_USER`／`DB_NAME` 查到的逐字比對；
  * DSN 只在 python-server 容器內從環境變數讀，⛔ 不經過腳本。

**dev 實測**（2026-11-26）：
* 產生腳本：
  * 正常情況：產生的檔案跟預算的新檔完全相同，權限沿用舊檔；
  * 範本被改過、暫存檔已存在、`.partial` 已存在：三種都停下，原本就存在的檔案⛔ 沒有被動到；
  * 反證：範本少一行、多一行（另外重算範本的 SHA-256，讓 SHA 那關先放行）都停下，⛔ 沒有留下暫存檔。
* 核對腳本（dev 的 backend、python-server 與 dev postgres）：
  * 正常情況：全部一致；
  * 反證：`DB_NAME` 填錯時，DSN 的 database 與實例識別都判成不一致、rc 1。
* 兩支 shellcheck 都⛔ 沒有警告。
* 交付區塊在 zsh、bash 模擬每行前後多出空白貼上，還原出來的檔案都跟原檔相同。
* 步驟指令每行 ≤ 78 字元，`zsh -n`、`bash -n` 都通過。
* 反證用的 `sed` 只換掉 `DB_CONTAINER` 一行。
* 換檔那一行：備份檔已經存在時整串停下（舊檔、暫存檔都⛔ 沒有動）；正常時先備份、再換上。

**步驟**（live 專人執行；在 scripts 目錄、用部署帳號 `app`）：

| 步驟 | 做什麼 | 預期 |
|---|---|---|
| 1 | 核對 live 現在的 `deploy.sh`，確認三個暫存檔名都不存在 | `abcf1c01…`；三個都 `No such file` |
| 2 | build 目錄 `git fetch origin init`（⛔ 不動工作區），`git show FETCH_HEAD:deploy.sh` 存成 `deploy.sh.tmpl` | 範本 `c95744cd…`（2026-12-02 重算；草稿是 `f84d525f…`）；build 目錄追蹤中的檔案⛔ 沒有修改（0） |
| 3 | `mkdir -m 700 /opt/stacks/deploy/db-backups` | `700 app`；目錄已經存在就停下回報 |
| 4 | 貼上 `t087swap_prep.sh` 的區塊、核對腳本的 SHA-256，再執行 | 腳本 `7b17d86f…`；新檔 `8baf84f0…`；印出的 8 個值跟上面相同 |
| 5 | 貼上 `t087swap_dbcheck.sh` 的區塊、核對腳本的 SHA-256，再執行 | 腳本 `4101e7fe…`；「全部一致：可以繼續換檔」。不一致就停下、⛔ 不換檔 |
| 6 | `./deploy.sh.t087 --preflight` | `回測：pending 0、running 0`、`preflight 通過`。有回測在跑就是擋下，等它結束再試 |
| 7 | 反證：另存一份 `DB_CONTAINER` 填錯的暫存檔跑 `--preflight`，做完刪掉 | 停下「找不到在跑的 DB container DB_CONTAINER=no-such-pg」、rc 1 |
| 8 | `./deploy.sh.t087 --confirm-migrator-stopped swapcheck`（假的 run_id；只讀） | `停止確認通過`（⛔ 沒有容器、⛔ 沒有連線，所以⛔ 不會 stop／cancel 任何東西） |
| 9 | 備份舊檔（`deploy.sh.bak-日期時間`，已經存在就整串停下）、換上新檔，再跑一次 `./deploy.sh --preflight`，刪掉範本與兩支腳本 | `deploy.sh` 是 `8baf84f0…`、備份是 `abcf1c01…`；preflight 通過 |

**換檔之後的第一次部署**（部署窗口內；部署手冊 A 段的人工查詢照做、跟 `deploy.sh` 的結果對照一次）：
* 預期 5a 通過；5b 的 `pending -`、fingerprint `1cf3f8241f79…`（11-28 I-139 套用 080、i140 套用 081 之後是 1～81）、實例識別一致；`⛔ 沒有待套用的 migration`，⛔ 沒有試跑、備份、套用；
* readiness 通過；backend 的 log 有 `schema check passed (read only)`、required 81。

**換回舊檔**：用步驟 9 印出的備份檔名複製回 `deploy.sh`，SHA-256 要是 `abcf1c01…`。⚠️ 舊檔⛔ 沒有 migration 的步驟：合併之後只能在⛔ 沒有待套用的 migration 時拿它部署。

**換檔紀錄（2026-12-02 16:03～16:1x，live 由專人操作；T-084＋T-087＋T-092 一次換）**

* 步驟 1：舊檔 `abcf1c019b25`；三個暫存檔與兩支輔助腳本都不存在；scripts 目錄⛔ 沒有 `.deploy*`；backend 的環境變數⛔ 沒有 `DATABASE_AUTO_MIGRATE`；`/opt/stacks/deploy` 是 `app` 的 700，`db-backups` 還不存在。
* 步驟 2：`git fetch` 之後 `FETCH_HEAD` 是 `1e90000`，範本 `c95744cdc8a9`；build 目錄⛔ 沒有修改、仍在 `65eeee7`（只 fetch）。
* 步驟 3：`/opt/stacks/deploy/db-backups` 建成 `700 app`。
* 步驟 4：交付區塊加了「SHA-256 相符才執行」；產生 `deploy.sh.t087`（`8baf84f041c7…`，權限跟舊檔相同），8 個值都正確，rc 0。
* 步驟 5：三個服務 DSN 的 host 都是 `postgres`、database `trading`；python-server 用自己的 DSN 與 `DB_CONTAINER` 查到的實例識別相同（`7706808603158773793|trading|16389|20261111071329309156`），rc 0。
* 步驟 6：`--preflight` 通過：回測 0／0；DB 的版本指紋 `1cf3f8241f79…`（live 是 1～81）；回滾目標 backend `12f660d9c76a`、python-server `7322222a8f76`、python-worker `5be718ceaa12`（I-140 的版本）；還沒有回滾清單。
* 步驟 7：⚠️ **第一次⛔ 沒有做到**：`sed` 執行時 `$O` 是空的（原因不明，可能是貼上時那一行沒進去），`sed` 失敗、`deploy.sh.neg` 變成空檔，執行空檔回傳 0 之後被刪掉——⛔ 沒有任何影響，但反證沒有驗到。
  指令的缺陷是⛔ 沒有先確認替換成功就執行。換檔之後改成⛔ 不用變數、替換剛好 1 行才執行，從新的 `deploy.sh` 產生反證檔重做：`replaced=1`，停在「找不到在跑的 DB container DB_CONTAINER=no-such-pg」、rc 1，反證檔已刪。
* 步驟 8：`--confirm-migrator-stopped swapcheck` 通過、rc 0（留下空的 `.deploy.lock`，是部署鎖）。
* 步驟 9：舊檔備份成 `deploy.sh.bak-202612021612`（`abcf1c019b25`），換上 `deploy.sh`（`8baf84f041c7`，權限相同）；換上後 `--preflight` 通過、rc 0；範本與兩支輔助腳本已刪。

**換檔後的第一次部署（2026-12-02 16:24～16:29，live 由專人操作；`65eeee7`→`1e90000`）**

* ⚠️ **跟原安排不同（使用者裁決）**：原定 12-03 I-140 的 E、F 確認之後在 15:12～15:50 部署；使用者評估影響後裁決「先上，後續有問題再處理」，在部署規範的時段**之外**部署（16:2x，要在 17:00 `sr_analysis` 之前結束）。
  評估的依據：`65eeee7..1e90000` 會影響執行的只有 backend 啟動（自動套用 migration → 唯讀檢查）與設定契約的一條規則，訊號、排程、store、python、前端都⛔ 沒有改，I-140 的 E、F 判讀不受影響。
* ⚠️ **有排程在跑時就開始部署**：P1（16:24）、P3（16:25）都看到 `evaluation_universe_sync`（16:00 開始）還是 `running`，指令的條件是「6 行都是 0 才部署」，仍然執行了 P4。
  事後查證**⛔ 沒有打斷**：它在 16:25:49 `success`（135 檔、25:49，跟前幾天的 25～26 分鐘相同），接著的 `candle_gap_detection` 16:25:53 結束；
  `deploy.sh` 16:25:32 拿到部署鎖後先 pull、build，`down` 約在 16:28，新 backend 啟動時⛔ 沒有回收任何殘留的排程紀錄（0）。這是剛好來得及，⛔ 不是程序擋下的。
* 部署前：工作表除了上面那一筆都是 0；git `65eeee7`、migration 81、`deploy.sh` `8baf84f041c7`、scripts 目錄只有 `.deploy.lock`；`--preflight` 通過；
  三個服務 `running 0`（backend `12f660d9c76a`、python-server `7322222a8f76`、python-worker `5be718ceaa12`，I-140 的版本）；`Config.Env` 50 行、`a4eccbc0aa79`。手動備援標籤 `pre-t087` 三個，ID 相同。
* 部署（`run_id` `20261202T082532Z-62ccb4`）：第一份回滾清單指回上面三個 image；`git pull` `65eeee7..1e90000`；5b 的 `-migrate=status`：required 81、applied 81、`pending -`、`extra -`、
  fingerprint `1cf3f8241f79…`，migrator 與腳本連到同一個 DB；`⛔ 沒有待套用的 migration`（⛔ 沒有試跑、備份、套用）；第二次回測檢查 0／0；
  `down`、`up` 之後 backend 第 1 次確認就 ready、python-server ready，最終檢查通過；`deploy rc=0`。
* 部署後（16:29）：git `1e90000`；三個服務 `running 0`（backend `542dcb56ec58`、python-server `29f06d1b1c3c`、python-worker `f9c2ba2143cf`），backend 16:28:37 啟動；
  `Config.Env` 50 行、`a4eccbc0aa79`（⛔ 沒有變）；執行檔 `bccd7d35964e`；log 的 `redis connected`＋`scheduler started` 2、設定錯誤 0、panic 0、`migrations applied` 0、
  `schema check passed (read only)` 的 `"required":81`；前端入口不變；migration 81；工作表都是 0；scripts 目錄有 `.deploy-dbcheck`、`.deploy-rollback`、`.deploy.lock`
  （⛔ 沒有 `.deploy-incomplete`）；回滾清單 5 行正確；python `/health` ok。python 兩個 image 換了 ID，內容核對跟 `pre-t087` 相同。
* 順帶查證：當天 `candle_gap_detection` 是 `verification_unavailable: 2 筆驗不了`（前兩天是 1 筆），log 兩行都是 `2867`（11 月與 12 月各一次，回看範圍跨月），⛔ 不是新的標的（`issue.md` I-113）。
* 12-03 的盤前、盤中、收盤都正常（I-140 的 E、F，紀錄在 `docs/plans/i140-intraday-bounce-dedup.md` 第九節）。

**12-03 的一般部署（2026-12-03 14:19～14:25，live 由專人操作；`1e90000`→`03b364e`，T-089＋T-093 B）**

* 時段：平日第一段 14:05～14:50（⛔ 沒有 migration；`daily_close` 15:00 前結束）。部署前在 `~/deploy_1203` 用 `.` 載入的指令自動判斷：時刻 14:05～14:40、`job_runs` 沒有 `running`、6 個工作表都是 0、
  部署前 image 已記下，全部成立才執行 `./deploy.sh`（14:20 `GO=1`）。14:47 還沒 `down` 就中止、`rc` 不是 0 ⛔ 不重跑。
* 部署前（14:19）：git `1e90000`、migration 81、`deploy.sh` `8baf84f041c7`；`--preflight` 通過（MemAvailable 2347MiB）；三個服務 `running 0`（backend `542dcb56ec58`、python-server `29f06d1b1c3c`、
  python-worker `f9c2ba2143cf`）；`Config.Env` 雜湊 `1a4e704b7e99`；兩個 CRON 是 19:00、19:30（T-093 A）；前端入口 `index-0Wfo9j7j.js`；手動備援標籤 `pre-t089` 三個，ID 相同。
* 部署（`run_id` `20261203T062030Z-b50438`）：回滾清單指回上面三個 image；`git pull` `1e90000..03b364e`；`-migrate=status` required／applied 81、`pending -`、`extra -`，migrator 與腳本連到同一個 DB；
  ⛔ 沒有待套用的 migration；第二次回測檢查 0／0；14:24 `down`、`up`，backend 第 1 次確認就 ready、python-server ready，最終檢查通過；`deploy rc=0`。
* 部署後（14:25）：git `03b364e`；三個服務 `running 0`（backend `80b33d576cf1`、python-server `d81e8933ccba`、python-worker `f40f99838d27`），backend 14:24:33 啟動；
  `Config.Env` 雜湊 `1a4e704b7e99`（⛔ 沒有變）、兩個 CRON 仍是 19:00、19:30；執行檔 `7f38a23e892c`；log 的 `redis connected`＋`scheduler started` 2、設定錯誤 0、panic 0、
  `cron register failed` 0、`migrations applied` 0、`"required":81`；前端入口 `index-CSwPR6Hd.js`（T-089 重新 build 的檔名）；migration 81；工作表都是 0；
  回滾清單是這一次、目標等於部署前的 image；python `/health` ok。python 兩個 image 的 `libgomp1`（14.2.0-19）與 `pip freeze`（`cd18f89342f1`）跟 `pre-t089` 相同，
  程式檔雜湊 `fff301889a12`→`469f3018fe29`（這次改了 4 個 python 檔的註解，預期內）。
* 15:00 的 `daily_close`（11 檔）、`sr_zone_verify`（484）在新版上都 `success`（I-140 的 F）。
* **還沒做**：`./deploy.sh --rollback` 在 live 還沒用過（實機演練涵蓋）；T-094 版換上 live 之後，部署前後的人工檢查改由腳本判斷。

## 八、完成後要歸檔的位置

* `docs/development-workflow.md`：「部署腳本：失敗即停」的新流程（試跑、備份、正式套用、復原分支）、`-migrate` 模式的用法、dev 的 `DATABASE_AUTO_MIGRATE`。
* `docs/architecture.md`：backend 的啟動順序（唯讀檢查）、設定契約的新規則。
* `docs/database-schema.md`：migration 的套用時機、「先加後刪」與回滾窗口、每支 migration 標明類型。
* `docs/todo.md` T-087 改成「已實作／待 review」；live 換檔、review 確認後收斂。

## 九、裁決（2026-11-25）

* **Q-A 備份**：採停機後備份（D6）。`pg_restore -l` 只確認備份檔讀得出來，還原能力由演練驗證；演練寫清楚還原到乾淨的 DB、核對版本、切回舊服務（第五節、第六節第 4 項）。
* **Q-B 上限**：首版預設 `lock_timeout` 5 秒、單一語句 10 分鐘、整體 15 分鐘；整體上限到期後仍要完成停止確認（D7）；部署窗口另計備份與可能的還原時間。
* **Q-C 試跑環境**：live 主機上的隔離容器；開工前盤點 PostgreSQL image、記憶體與磁碟；試跑用獨立網路、migrator 明確指向臨時庫、試跑前核對目標（D5）。

## 十、實作備註（2026-11-25，`t087` 分支、未合併）

**跟設計不同、要確認的地方**

1. ~~試跑的拋棄式 PostgreSQL 用 trust~~：review（2026-11-25）⛔ 不接受（`--internal` 只擋對外的連線，主機上的程序仍連得到容器），**改回原裁決的臨時帳密**：
   密碼是這一次產生的 32 位亂數，只經環境變數傳給 docker（`env POSTGRES_PASSWORD=… docker run -e POSTGRES_PASSWORD`；DSN 也是 `-e DATABASE_DSN`／`-e TRIAL_DSN` 不帶值），
   ⛔ 不出現在指令列、⛔ 不印出來；標記表的確認在容器裡用**同一個 DSN 字串**連線。
2. **`BACKUP_DIR` 在每次部署的 preflight 都檢查**（佔位值、存在、可寫、權限 700），⛔ 不只在 pending 不空時：換上之後第一次有 migration 的部署才發現目錄有問題，會停在停機中。
3. **`-migrate=up` 拒絕亂序的 pending**（pending 有低於已套用最大版本的缺號 → 結束碼 1、⛔ 不套用任何一支）：goose 預設也⛔ 不套用亂序的 migration，提前判斷是為了訊息清楚、⛔ 不套到一半。
4. **`-migrate` 模式照樣呼叫 `config.Load()`**（D1 原寫「只載入 database 區段」）：設定的載入是整份一起（viper），但**只使用並檢查 `database`**，⛔ 不跑設定契約；
   載入失敗（型別錯誤、設定檔讀不到）時結束碼 1、只印鍵名。
5. 試跑等 PostgreSQL ready 時用 TCP（`pg_isready -h 127.0.0.1`）：image 初始化期間的暫時伺服器只聽 unix socket，用 socket 會太早判成 ready。
6. `-migrate` 的輸出每行以 `migrate: ` 開頭（`deploy.sh` 依前綴取值）；失敗時只印 PostgreSQL 的 SQLSTATE（例如 `55P03`），⛔ 不印錯誤原文。
7. `deploy.sh` 的 `RUN_ID` 在部署開始時產生（UTC 時間戳 `20261201T060501Z` 的格式；測試用 `DEPLOY_RUN_ID` 固定），試跑的網路與容器、正式 migrator 的容器與 `application_name` 都帶它。
8. 停止確認的等待時間（60 秒、30 秒、每 5 秒確認一次）、外層 timeout（960 秒）都放在 `deploy.sh` 開頭「要填的值」，演練時只改外層 timeout（第六節第 2 項）。

**backend**

* `internal/database`：`ReadStatus`（版本表存在檢查、每個版本取最後一列、PostgreSQL 在 `READ ONLY` 交易裡讀）、`CheckApplied`、`RequiredVersions`（goose 的檔名解析）、
  `Fingerprint`、`MigrateUp`（`UpByOne` 迴圈、逐支回報、亂序拒絕、期限）、`OpenPostgresMigrator`（啟動參數帶 `application_name`、`lock_timeout`、`statement_timeout`）。
* `internal/config`：`database.auto_migrate`（預設 false）、契約 `DATABASE_AUTO_MIGRATE:invalid_value`（production＋true）。
* `cmd/server`：`-migrate=status|up`、`-run-id`、`-expect-fingerprint`、三個上限的旗標；啟動時依 `auto_migrate` 走 `RunMigrations` 或唯讀檢查（`checkSchema`）。
* `docker-compose.dev.yml` 的 backend 加 `DATABASE_AUTO_MIGRATE: "true"`；`docker-compose.yml` 只加註解。
* 測試：
  * SQLite（每次都跑）：版本表不存在（⛔ 不建表）、全部都在且檢查前後版本表不變、缺中間一支（079）、多一支（999）通過、實際跑一次 goose down、最後一列 `is_applied=false`、
    指紋、逐支套用（測試用的 embed 目錄：第二支失敗 → 第一支已提交、第二支回滾、第三支⛔ 不執行）、全部成功與 pending 空、亂序拒絕、期限已到。
  * `cmd/server`：參數錯誤 1、版本表不存在 2、空的 DB 套用全部 0、status 的輸出、pending 空 0、指紋不符 5 而且⛔ 沒有套用、指紋相符套用 1 支、一支失敗 3（⛔ 不印錯誤原文）、
    整體期限 4、亂序 1、輸出⛔ 不帶 DSN；啟動時的唯讀檢查（空的 DB 拒絕而且⛔ 不建表、全部已套用通過、缺 079 拒絕並在 log 列出 79）。
  * 設定契約：production＋true 擋下、dev 放行；`Load()` 的預設 false、環境變數 true 讀得到。
  * PostgreSQL（`scripts/test-postgres-migrations.sh`，跑的測試名單加上這幾支）：唯讀狀態（版本表不存在⛔ 不建表、goose down、缺 079）、migrator 連線的
    `SHOW lock_timeout`／`statement_timeout`／`application_name` 與 `pg_stat_activity` 認得出、另一個連線持有 `ACCESS EXCLUSIVE` 時在 `lock_timeout`（1 秒）內以 `55P03` 失敗、
    鎖放掉後重跑成功、整體期限（1 秒，⛔ 沒有 lock／statement timeout）停下而且 5 秒內 DB 上⛔ 沒有本次的 active 語句、被停下的那支已回滾。
  * MySQL（`scripts/test-mysql-migrations.sh`）：唯讀狀態（版本表不存在⛔ 不建表、讀完版本表不變、缺 079；用同一個 id 補回紀錄）。
  * 反證：只看最大版本、⛔ 不比 `-expect-fingerprint`、⛔ 不看 `is_applied`、拿掉契約，四項都有測試失敗。
  * 結果：backend 完整測試、PostgreSQL 腳本、MySQL 腳本都通過。

**`deploy.sh`（範本）**：D4～D7 照設計（第 5a～5c、6a～6b 步、停止確認函式、`--confirm-migrator-stopped`）。`scripts/test-deploy-sh.sh` 的假 docker 加上試跑、備份、
具名 migrator（外層 timeout 砍掉 CLI 時容器留在 running）、`pg_stat_activity` 的連線數與 cancel／terminate；新案例 29 項：pending 空、pending 不空而且試跑通過
（順序、`docker run --network 試跑網路`、`-expect-fingerprint`、備份檔權限 600、試跑資源刪乾淨）、停機前的 12 種失敗（都停在 down 之前、資源刪乾淨）、試跑資源刪不掉、
停機中的 6 種失敗（都⛔ 沒有 up）、外層 timeout（stop 容器、cancel 連線、歸零之後才印復原訊息）、stop 不了改 kill、連線停不掉與查不到容器狀態（印「需要人工確認」、⛔ 沒有復原訊息）、
手動停止確認、`BACKUP_DIR` 的佔位值與權限。結果：通過 122、失敗 0；`shellcheck` 0 則。
反證：跳過試跑、正式套用後⛔ 不做停止確認、正式套用⛔ 不帶 `-expect-fingerprint`、cancel ⛔ 不限本次的 `application_name`、試跑失敗⛔ 不清理、套用失敗仍然 up，六項都有測試失敗。

**review（2026-11-25）的修正**

* **備份與正式套用指向同一個 DB**：版本指紋只涵蓋已套用的版本，兩個不同的 DB 可能相同。`-migrate=status`／`up` 多印一行實例識別
  （`system_identifier|database|oid|postmaster 啟動時間`；`database.InstanceSQL`），`deploy.sh` 用 `DB_CONTAINER`／`DB_NAME` 以**同一段 SQL**（`INSTANCE_SQL`，
  `test-deploy-sh.sh` 的靜態檢查比對兩邊逐字相同）查一次，**down 之前**兩邊不同就停下；down 之後、備份之前再查一次（實例變了就⛔ 不備份、⛔ 不套用）；
  正式套用帶 `-expect-instance`（migrator 自己再核對一次，不符 → 結束碼 5、⛔ 沒有套用）。停止確認與備份都用 `DB_CONTAINER`，已經證明跟 migrator 是同一個 DB。
* **備份**：檔名改成本次專屬（`trading_<run_id>_<指紋前 12 碼>.dump`），同名檔（含 `.partial`）已經存在就失敗、⛔ 不覆蓋；`backup_db` 由 `|| die` 呼叫、`set -e` 在裡面⛔ 不生效，
  所以 `mv` 與之後的檢查都改成明確判斷（改名失敗、改名後 `.partial` 還在或新檔是空的 → 失敗）。原本 `mv` 失敗會被忽略，接著驗到同名的舊檔而回 0。
* **部署互斥**：`git pull` 之前用 `flock -n` 取得 scripts 目錄的 `.deploy.lock`（拿不到就停下、⛔ 不等；鎖跟著程序，結束就放掉）；preflight 確認有 `flock`。
  `RUN_ID` 加 6 位亂數尾碼（`20261201T060501Z-a1b2c3`）。
* **試跑只清理本次建立的資源**：開頭先確認三個名稱都⛔ 不存在（存在就停下、⛔ 不清理），之後才註冊 trap；清理只動本次嘗試建立過的（名稱帶本次的 `RUN_ID`、又有部署鎖，
  確認之後出現的同名資源就是這一次的，建立到一半失敗的也算）。
* 測試：`cmd/server` 加 `-expect-instance`（SQLite 帶它一律不符；替身實例不同 → 5、⛔ 沒有套用；相同 → 套用）；PostgreSQL 加「同一個 database 的兩條連線識別相同、
  兩個版本完全相同的 database 識別不同」；`test-deploy-sh.sh` 加「版本相同、DB 不同」兩種（database 不同、實例不同）、migrator 沒印識別、腳本查不到識別、down 之後實例變了、
  備份改名失敗、同名舊備份已存在（⛔ 不覆蓋）、舊備份在而且改名失敗（review 的重現，⛔ 不正式套用）、試跑網路的名稱已經存在（⛔ 不清理別人的）、試跑容器還沒建立時⛔ 沒有 `docker rm`、
  臨時密碼與 DSN 都⛔ 不在指令列與輸出、試跑的 migrator 跟標記表確認用同一個 DSN、部署互斥（第一個還在跑時第二個停在 pull 之前、結束之後鎖放掉）、
  改名時同名的舊檔已經在（開頭的檢查之後才出現）而且改名失敗（⛔ 不正式套用）。
* 結果：`test-deploy-sh.sh` 通過 134、失敗 0；`shellcheck` 0 則；backend 完整測試、PostgreSQL 腳本（含實例識別）、MySQL 腳本都通過。
  反證：⛔ 不比實例、正式套用⛔ 不帶 `-expect-instance`、改名⛔ 不檢查、⛔ 不擋同名舊檔、⛔ 不取部署鎖、清理⛔ 不看是不是本次建立的、臨時密碼放在指令列，七項都有測試失敗
  （「改名⛔ 不檢查」原本被其他檢查蓋掉、測試分辨不出來，補了「舊檔在開頭的檢查之後才出現」的案例之後才會失敗）。

**第二輪 review（2026-11-25）的修正**

* **臨時密碼⛔ 不在任何程序參數**：原本 `timeout … env KEY=值 docker …` 把密碼（與含密碼的 DSN）留在 `env`／`timeout` 的參數裡（`/proc/<pid>/cmdline` 讀得到），
  容器裡的 `psql "$TRIAL_DSN"` 也把 DSN 放進參數。改成在子 shell 裡 `export`（shell 內建、⛔ 不產生程序）再呼叫 `timeout`／`docker`（`-e 名稱` 不帶值）；
  標記表的確認改用 libpq 的 `PG*` 環境變數（主機、port、帳號、密碼、database、sslmode 跟 migrator 的 DSN 是同一組參數）。
  測試：假 `timeout` 把每一次的完整參數記下來，跟假 docker 的參數紀錄一起驗「臨時密碼與 `postgres://trial:` 都⛔ 不出現」；標記表那一次的 `PG*` 與 migrator 的 DSN 要是同一組。
* **備份原子地拒絕覆寫**：原本只在開始前檢查一次，pg_dump 期間才出現的同名檔會被最後的 `mv` 覆寫、檢查也照樣通過。改成 `.partial` 用 noclobber（`set -C`）建立，
  正式檔名用 `ln`（hard link；目的檔已經存在時 `link(2)` 一定失敗）、⛔ 不用 `mv`，連結之後確認正式檔跟 `.partial` 是同一個 inode 才刪 `.partial`。
  測試：pg_dump 期間出現同名檔（假 pg_dump 在寫的同時放一個舊檔）→ 原檔保留、`.partial` 清掉、⛔ 不正式套用；`.partial` 已經存在 → ⛔ 不覆寫、⛔ 不 pg_dump、⛔ 不正式套用；連結失敗。
* 結果：`test-deploy-sh.sh` 通過 135、失敗 0；`shellcheck` 0 則。反證：密碼改回 `env` 放進參數、標記表把 DSN 當 psql 的參數、migrator 的 DSN 改回 `env` 放進參數、
  正式檔名改回 `mv`，四項都有測試失敗。這一輪⛔ 沒有改 Go 程式（PostgreSQL／MySQL 腳本沿用上一輪的結果）。
* **第三輪 review（2026-11-25）**：晚出現的同名路徑是目錄、或指向目錄的符號連結時，`ln` 會把連結建到那個目錄裡（migration 照樣中止，但多出連結、`.partial` 也留下）。
  改成 `ln -T --`（目的路徑是目錄或指向目錄的連結也直接失敗）；`-ef` 核對不符時也刪 `.partial`。測試加這兩種（目錄、符號連結）：拒絕、目錄裡⛔ 沒有多出連結、
  `.partial` 清掉、⛔ 不正式套用。結果：通過 137、失敗 0；`shellcheck` 0 則；反證：拿掉 `-T`，兩項都失敗。

**還沒做**：第六節的 dev 演練（五項，用拋棄式 PostgreSQL 與作業隔離 volume 上的 live 複本）、第七節的 live 唯讀盤點、合併進 `init`、換上 live。

## 版本紀錄

| 版本 | 日期 | 內容 |
|---|---|---|
| v1 | 2026-11-25 | 初版：依 2026-11-25 裁決（Q1 停機中正式套用＋停機前試跑、Q2 唯讀檢查、Q3 python 不動、Q4 先 T-084）；試跑帶入 `goose_db_version` 的紀錄並核對指紋；復原分支四種；dev 演練四項；三項待裁決 |
| v1.1 | 2026-11-25 | 併入 v1 review：[1] 部分成功演練改成依資料觸發（第二支的約束只有正式演練庫的資料會違反），要證明試跑通過、正式套用第一支已提交、第二支失敗、腳本維持停機、能恢復舊服務；另加外層逾時演練；[2] 正式 migrator 用具名容器與 `application_name`，新增 D7 停止確認（容器退出、`pg_stat_activity` 歸零，必要時 cancel／terminate），重試、還原、啟動舊服務前一定先做；[3] 更正 goose down 會刪除版本紀錄，補實際跑 down 的測試；第九節三項依建議裁決：還原到乾淨的 DB 的五步程序、部署窗口計入備份與還原、試跑用獨立網路與目標標記表 |
| v1.2 | 2026-11-25 | 併入 v1.1 review：[1] 外層逾時改成獨立的故障注入（migrator 自己的上限拉長、只縮短外層 timeout），證明停止確認找到具名容器、目標 DB 上本次的連線歸零之前⛔ 沒有復原動作；`application_name` 帶本次的 `run_id`、停止確認只限目標 DB 與本次的 pid；[2] 還原角色定為 `trading_user`（`--role`、新庫的 owner），改名前用應用帳號實測讀、寫、sequence 權限與擁有者；盤點加現有擁有者與授權；演練加權限的反證 |
| v1.3 | 2026-11-26 | 第六節補 dev 演練的做法：作業隔離的 DB／Redis 加上 `docker-compose.yml` 副本的應用 stack、11-13 的 live 快照、R0 舊版與 R1 第一次部署、五項演練的順序（1→4→2→3，第 5 項併進 1 與 3）、演練用的 migration 與故障注入只放未追蹤檔 |
| v1.4 | 2026-11-26 | 第六節記 dev 演練紀錄：R0、R1 與五項演練都照預期；各步的耗時；跟做法不同的三處；發現 readiness 失敗後的回滾要先 `down`（或 `--force-recreate`），已修進部署手冊（含逐一核對 image ID）；演練資料已刪除 |
| v1.5 | 2026-11-26 | 第七節記 live 唯讀盤點的結果；`trading_user` 沒有 CREATEDB、live 的 database 與 public schema 的 ACL 不是預設值 → 第五節的還原程序待確認修正（建庫與改名用管理帳號、還原後對齊 ACL，並在 dev 補演練） |
| v1.6 | 2026-11-26 | 使用者確認還原程序的修正並改進第五節：建庫與改名用 `postgres`；還原、ACL 對齊、核對、權限實測用 `trading_user`；核對加上 database 與 public schema 的 ACL 逐字相同。dev 驗證 17 項全部通過（含建庫、改名、未對齊的三個反證）；`BACKUP_DIR` 定為 `/opt/stacks/deploy/db-backups` |
| v1.8 | 2026-11-27 | 使用者裁決 i140（含 migration 081）比 T-087 先上：i140 要在 t087 合併之前部署完，081 照舊由 backend 啟動時套用；換檔前的盤點要確認 live 是 1～81（fingerprint `1cf3f824…`）；第一次部署的預期改成 1～81、required 81 |
| v1.7 | 2026-11-26 | 第七節加 live `deploy.sh` 換檔程序的草稿：順序（合併 → 換檔 → 第一次部署）、要改的是 6 行（⛔ 不是 7 行）、事先算好的三個 SHA-256、兩支輔助腳本（產生新檔、核對 DB）與 dev 實測、9 個步驟與預期、第一次部署的預期、換回舊檔 |
| v1.9 | 2026-12-02 | `t084`＋`t087`＋`t092` 合併進 `init`（`74f68f0`）；第七節換檔的 SHA-256 重算（範本 `c95744cd…`、新檔 `8baf84f0…`、產生腳本 `7b17d86f…`），材料改放 `~/t092_swap/`，dev 重測通過 |
| v1.10 | 2026-12-02 | 第七節記 live 換檔紀錄（`deploy.sh` `abcf1c01…`→`8baf84f0…`，備份 `deploy.sh.bak-202612021612`）；步驟 7 第一次⛔ 沒有做到、改成先確認替換成功後重做通過 |
| v1.11 | 2026-12-02 | 第七節記換檔後的第一次部署（`65eeee7`→`1e90000`，使用者裁決在時段外部署；有排程在跑時就開始部署，事後查證⛔ 沒有打斷） |
| v1.12 | 2026-12-03 | 第七節記 12-03 的一般部署（`1e90000`→`03b364e`，T-089＋T-093 B，平日第一段、⛔ 沒有 migration）與 12-03 的排程觀察 |
