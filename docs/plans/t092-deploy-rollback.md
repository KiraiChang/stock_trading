# T-092 計畫書 v1.3：`deploy.sh` 部署前自動留回滾目標、新增 `--rollback`

> 狀態：v1.3（2026-12-02，併入 v1.0～v1.2 三輪 review），**2026-12-02 使用者確認 review 通過；已實作／待 review**（`t092` 分支，從 `t087` 開，未 commit；第十節）。對應：`docs/todo.md` T-092。
> 需求（2026-11-30 使用者確認）：改 live 的 `deploy.sh`，原檔要有備份；新版可以直接跑上版，出問題時有退回容器的機制，
> 可以先換 `deploy.sh`、之後再上版。裁決：① 只做回滾（⛔ 不收部署時段與工作表檢查）；② 失敗時⛔ 不自動回滾；③ 回滾目標的標籤用 `previous`。
> v1.0 原訂「11-30 晚上換檔、12-01 I-140 用新版上版」已經過了，換檔順序改成依實際進度決定（第八節待裁決）。

## 一、目標與不做的範圍

**目標**

1. **部署前留一組完整的回滾目標**（review P1-1）：
   * 在 `git pull` 之前，替三個服務「正在跑的容器的 image」各打一個**這次部署專屬**的標籤 `<image 名稱>:rb-<RUN_ID>`，逐一核對 ID。
   * 三個都核對過，才寫**回滾清單**（scripts 目錄的 `.deploy-rollback`）：先寫暫存檔、核對內容，再用 `mv` 原子換上。
   * 清單換上之後，才把三個 `<image 名稱>:previous` 改指向同一組 ID，方便人看。
   * **回滾一律以清單為準**：`--rollback` ⛔ 不信任 `previous` 的內容；人工回滾也讀同一份清單、逐一核對三個 ID（第三節 3.5），
     要用 `previous` 之前必須先確認三個都跟清單一致。
   * 清單**原子換上之前**失敗或被中斷：舊清單、舊的 `rb-` 標籤原封不動，原本那組回滾目標仍然可用。
     **換上之後**由新的一整組接手（`rb-<RUN_ID>` 都已核對過）；之後 `previous` 沒改完，只影響給人看的標籤，`--preflight` 會提示。
     不論哪一種，這時都還沒 pull、沒 build、沒 down。
2. **未完成標記**（review P1-2；v1.2 補上回滾）：
   * 一般部署在 `down` 之前寫入標記（scripts 目錄的 `.deploy-incomplete`，內容是 `deploy <這次的 RUN_ID>`），寫不進去就停下、⛔ 不 down。
   * `--rollback` 在**第一次改 `latest` 之前**寫入標記（內容是 `rollback <清單的 RUN_ID>`），寫不進去就停下、⛔ 不改標籤。
     原因：部署成功、標記解除之後才發現問題而回滾時，改標籤或重建做到一半失敗，下一次部署⛔ 不能把這個半回滾的狀態存成新的回滾目標。
     標記本來就存在時，只有內容讀得懂、種類是 `deploy` 或 `rollback`、`RUN_ID` 等於清單的，才改寫成 `rollback …`；其他一律保留原標記、停下（3.3）。
   * 只有三種情況會解除：部署的最終檢查通過；`--rollback` 的最終檢查通過；人工確認現況後執行 `--clear-incomplete RUN_ID`（`RUN_ID` 要等於標記裡的）。
   * 標記存在時，一般部署在打任何標籤之前就停下，提示先 `--rollback` 或人工確認。這樣「上一次部署失敗、又直接重跑」就⛔ 不會把沒上線成功的 image 寫進回滾清單。
   * 打標籤之前的健康門檻保留，當第二道防線，並補上 python-server 的 `/health`：三個容器都存在、`running`、`RestartCount` 0，backend `/health` 正常，從 backend 打 python-server 的 `/health` 也正常。
3. **部署與回滾共用一套最終檢查**（review P1-2、P2-3）：
   * 三個容器的 image 都等於預期的 ID（部署時是剛 build 的 `latest`，回滾時是清單的 ID）。
   * backend 照現行的 readiness（`/health` 加上 `RestartCount` 0，總上限 90 秒）。
   * 從 backend 容器打 python-server 的 `/health`（有次數與總時間上限的重試）。
   * python-worker 是 `running`、`RestartCount` 0。
   * 部署成功的條件從「backend readiness 通過」改成「最終檢查通過」。這是對既有行為唯一的收緊，原因見第三節。
4. **新增 `./deploy.sh --rollback`**：
   * 先拿部署鎖，再讀清單並驗證：格式正確、三個服務各一筆，每個 `rb-<RUN_ID>` 標籤都存在且等於清單的 ID。任何一項不符就停下，⛔ 不動任何東西。
   * 接著檢查既有的未完成標記（3.3 的規則），不符就保留原標記、停下，⛔ 不改標籤、⛔ 不 up。
   * 都通過後寫入 `rollback <清單的 RUN_ID>` 標記，才開始改標籤。
   * **快速路徑**：三個容器都存在、`running`，而且 image 都等於清單的 ID 時，只把 `latest` 改回清單的 ID，⛔ 不重建。
   * **完整路徑**：其他情況（包含 `down` 只停掉部分服務），先把 `latest` 改回清單的 ID、核對，再 `up -d --no-build --force-recreate`。
   * 兩條路徑最後都跑同一套最終檢查，通過才回傳 0 並解除「部署未完成」標記；失敗只回報，⛔ 不做其他動作。
5. **`--clear-incomplete RUN_ID`**：人工確認現況之後解除標記。`RUN_ID` 必須等於標記的內容，⛔ 不碰容器與標籤；解除前先印出三個容器的唯讀狀態。
   跟 T-087 合併之後，標記在 `migrating` 階段時**拒絕**一般清除（第七節）。
6. **失敗訊息帶回滾指令**：
   * `down` 之後的失敗（`up` 失敗、readiness 失敗、最終檢查失敗）訊息直接寫 `./deploy.sh --rollback`。
   * **`down` 本身失敗**（review P2-3）：部分服務可能已經停了，提示先查實際的容器狀態，要退回就用 `--rollback`（會走完整路徑）。
   * 部署成功時印出清單的 `RUN_ID` 與三個 ID。
7. **`--preflight` 的唯讀檢查**：
   * 「部署未完成」標記存在就算失敗。
   * 健康門檻與 image 名稱推不推得出來。
   * 清單有沒有、內容對不對。第一次部署前還沒有清單，只提示、⛔ 不算失敗。
   * `previous` 跟清單不一致時提示。
   * 印出這次將會標的 ID；⛔ 不打標籤、⛔ 不拿鎖。
8. **image 名稱由 compose 推出來**（`docker compose … config --images <服務>`），⛔ 不寫死 `stock_trading-`。

**不做**

* ⛔ 不自動回滾（裁決 ②）。
* ⛔ 不回退 DB：回滾只換容器。migration 必須向後相容（只加表、加可為 NULL 的欄位、放寬型別、加索引），舊 image 遇到較新的 schema 照常啟動
  （goose v3.21.1：DB 的版本比 image 內建的新、而且 image 內建的每一支都已套用時，⛔ 沒有事要做、不報錯；2026-11-30 讀原始碼確認）。
  會破壞相容的 schema 變更要拆成兩次上版；真的需要退 schema 時照「回滾：live 沒有執行 goose Down 的入口」的人工程序。
  跟 T-087（migration 移到部署流程）合併之後的判斷順序見第七節。
* ⛔ 不記錄 image 的來源 commit（review P3）：現在的 image ⛔ 沒有記錄建置來源的 label，build 目錄的 commit 也可能比正在跑的 image 新，記了反而會標錯。
  清單與標籤只用部署識別碼 `RUN_ID`。替 image 加上來源 commit 的 label 另案處理。
* ⛔ 不回退 build 目錄的 git：回滾之後 build 目錄停在新的 commit；**下一次部署之前，`init` 上的那次變更要先 revert**。訊息與文件都寫明。
* ⛔ 不自動刪舊的 `rb-` 標籤：每次部署多留一組 image。這跟現在手動打 `pre-` 標籤的做法一樣，文件補上手動清理的方式。
* ⛔ 不收部署時段、各工作表的 `pending`／`running` 檢查（裁決 ①；回測那部分是 T-084）。
* ⛔ 不改既有步驟的順序；行為上只有第一節目標 3 的成功條件收緊。
* ⛔ 不改 `dc.sh`（live 也沒有裝）。

## 二、現況（2026-12-02）

* live 的 `deploy.sh`（sha 前 12 碼 `abcf1c019b25`）＝ `init` 範本只換 `PROJECT_DIR`、`DEPLOY_BRANCH`、`REDIS_ENV_FILE` 三行。
* 回滾目前全靠人工：部署前手動打 `pre-<案號>` 標籤（C1），出事時手動把 `latest` 標回去（R1），`down` 之後還要手動 `up`（R2）。
  live 的 scripts 目錄⛔ 沒有 `dc.sh`，R2 要寫成 `docker compose -f compose.yml --project-directory …`。
* 同一份輸入重新 build，image ID 也會變（2026-11-16 實測），所以回滾目標一定要在部署前用標籤留住。
* `t084`、`t087` 兩個分支（各自的 git worktree，都還沒合併進 `init`）已經改了 `deploy.sh` 與 `scripts/test-deploy-sh.sh`。
  * `t087` 已經有部署鎖（scripts 目錄的 `.deploy.lock`，`flock -n`）、部署識別碼 `RUN_ID`、migrator 的停止確認（`--confirm-migrator-stopped RUN_ID`）。
  * T-087 的復原分支有一列寫著「用部署前的回滾標籤把舊 image 換回 `latest`」，假設的是人工標籤。
* 2026-11-26 T-087 的 dev 演練 3 在 Compose v5.7.0 上踩到：readiness 失敗後只改標籤再 `up -d --no-build`，還在跑的容器⛔ 不會重建。
  要先 `down`，或改用 `up -d --no-build --force-recreate`。本案的完整路徑用後者，實機演練時驗證。

## 三、設計

### 3.1 流程

```
deploy.sh（一般部署）
  preflight → JWT → 拿部署鎖 →【未完成標記存在？是 → 停】
  →【健康門檻 → 標 rb-<RUN_ID> ×3 → 核對 → 寫清單暫存檔 → 核對 → mv 換上 → 改 previous ×3 → 核對】
  → pull → build → 確認 -check-config → 設定檢查
  →【寫未完成標記】→ down → up → readiness →【最終檢查（image＝新 latest、python 兩個服務）】→【解除標記】
  失敗在寫標記之前：停下（舊服務照常運作；清單是正在跑的版本）
  失敗在寫標記之後：停下，訊息寫「./deploy.sh --rollback」；標記保留

deploy.sh --preflight
  preflight → JWT →【未完成標記、健康門檻、清單、previous 的唯讀檢查，印出將會標的 ID】→ 結束

deploy.sh --rollback
  拿部署鎖 → 基本檢查（timeout、compose.yml、.env 與 env_file 路徑；⛔ 不查 git、⛔ 不查 JWT）→ 讀清單並驗證
  →【既有標記：沒有，或讀得懂且 RUN_ID＝清單？否 → 保留原標記、停】
  →【寫 rollback <清單的 RUN_ID> 標記】
  → 三個容器都 running 而且 image＝清單？
      是：latest 改回清單的 ID → 最終檢查
      否：latest 改回清單的 ID → 核對 → up -d --no-build --force-recreate → 最終檢查
  → 通過：解除標記；失敗：標記保留（重跑部署會被擋，可以再跑 --rollback）

deploy.sh --clear-incomplete RUN_ID
  拿部署鎖 → RUN_ID＝標記？ → 印出三個容器的唯讀狀態 → 解除標記
```

* **為什麼留回滾目標放在 pull 之前**：什麼都還沒動，失敗時最安全。
* **為什麼要清單**：只靠逐一覆寫的 `previous`，第二個 `docker tag` 失敗或中途被中斷時，三個 `previous` 可能都存在卻來自不同次部署。
  清單是三個 ID 一起換上的（`mv` 在同一個檔案系統內是原子的），所以只有「舊的一整組」或「新的一整組」兩種狀態。
  `rb-<RUN_ID>` 標籤讓清單指到的 image ⛔ 不會因為沒有標籤而被 `docker image prune` 清掉。
* **為什麼要未完成標記**：`up` 可能只成功一部分。三個容器都在跑、`RestartCount` 0、backend `/health` 正常時，python 的 HTTP 仍可能還沒好。
  只靠健康門檻擋不住所有情況，所以從 `down` 前就記下「部署還沒完成」，直到最終檢查通過、回滾驗證通過，或有人確認過現況。
* **為什麼部署成功要多查 python 兩個服務**：解除標記的條件要跟回滾相同。只查 backend 就解除，等於讓「python 沒起來」的那一輪變成下一次的回滾目標。
* **`--rollback` 為什麼不查 git 與 JWT**：回滾要在最糟的情況下也能用；設定沒變，舊 image 用同一份設定。`up` 需要 `.env` 與 `env_file`，所以還是要查。
* **快速路徑也跑最終檢查**：容器在對的 image 上⛔ 不代表服務正常；快速路徑的最終檢查失敗時，⛔ 不自動改走完整路徑，只回報。

### 3.2 部署鎖與 `RUN_ID`

* 鎖、`RUN_ID` 的格式與檢查都沿用 `t087` 分支的寫法：鎖檔是 scripts 目錄的 `.deploy.lock`，`flock -n`，拿不到就停、⛔ 不等。
  `RUN_ID` 是 UTC 時間加 6 碼亂數，符合 docker 標籤的字元限制。
* 一般部署在打標籤之前拿鎖；`--rollback`、`--clear-incomplete` 一開始就拿鎖。所以部署與回滾⛔ 不會同時改標籤、清單或標記。
* `--preflight` 只讀，⛔ 不拿鎖。清單是原子換上的，讀到的一定是完整的一組。

### 3.3 清單與標記的格式

* `.deploy-rollback`：第一行 `run_id <RUN_ID>`，接著三行 `<服務> <image 名稱> sha256:<64 碼>`，服務各一次、順序固定。
  讀的時候格式、服務、ID 任何一項不符就當成壞掉，`--rollback` 停下。
* `.deploy-incomplete`：一行 `<種類> <RUN_ID>`，種類是 `deploy` 或 `rollback`（合併 T-087 後再加階段，見第七節）。寫法跟清單一樣，先寫暫存檔再 `mv`。
  * 一般部署：標記存在就停下（不論內容）。
  * `--rollback`：只接受「沒有標記」，或標記讀得懂、種類是 `deploy`／`rollback`、`RUN_ID` 等於清單的 `run_id`
    （部署在 `down` 前寫的標記與清單是同一次的 `RUN_ID`，所以正常情況一定相等）。
    **讀不懂、未知的種類或階段、`RUN_ID` 跟清單不符**：保留原標記、停下，⛔ 不改標籤、⛔ 不 up，要人工查明。
  * `--clear-incomplete`：讀不懂、未知的種類或階段都拒絕；`RUN_ID` 要等於標記裡的。
* 暫存檔名帶 `RUN_ID`，中斷時由 `trap` 清掉；殘留的暫存檔⛔ 不影響判斷（只認正式檔名）。
* 兩個檔都在 scripts 目錄，跟 `deploy.sh`、鎖檔放一起，權限跟著部署帳號。

### 3.4 健康判定與最終檢查的細節

* 容器用 `compose ps -q <服務>` 找（跟 readiness 相同）；找不到、超過一個、`inspect` 失敗都算失敗。
* 每一個 docker 呼叫都用 `timeout` 包住（沿用 readiness 的單次上限）。
* backend 的 `/health` 用跟 readiness 相同的 `compose exec -T backend wget -q -T …`。
* python-server 的 `/health` 從 backend 容器打（`http://python-server:8001/health`），跟人工 D 段相同。
  最終檢查裡有重試，次數與總時間都有上限（數字實作時依 dev 量到的 python-server 啟動時間定，寫進文件）。
* python-worker 沒有 HTTP 介面，只查 `running`、`RestartCount` 0。

### 3.5 人工回滾（`deploy.sh` 不能用時）

文件裡的人工程序（取代現在的 C1／R1／R2），跟 `--rollback` 用同一把鎖、同一套標記規則：
1. **拿同一把鎖**：在操作的 shell 裡開 `.deploy.lock` 並 `flock -n`，拿不到就停（有部署或回滾正在跑）。鎖一直持有到第 8 步。
2. **檢查未完成標記**，規則同 3.3 的 `--rollback`：
   * 合併 T-087 之後，遇到 `migrating`：放掉鎖，改走第七節的復原順序，⛔ 不往下做；
   * 讀不懂、未知的種類或階段、`RUN_ID` 跟清單不符：停下查明，⛔ 不往下做。
3. 讀 `.deploy-rollback`，確認三行的服務、image 名稱與 ID；逐一確認 `<image 名稱>:rb-<RUN_ID>` 存在、ID 等於清單。
4. 要用 `previous` 的話，先確認三個 `previous` 的 ID 都等於清單，有一個不同就改用 `rb-<RUN_ID>`。
5. **改標籤之前寫入 `rollback <清單的 RUN_ID>` 標記**（先寫暫存檔再 `mv`），人工回滾中斷時下一次部署會被擋住。
6. 把 `latest` 改回清單的 ID、逐一核對，再 `up -d --no-build --force-recreate`（compose 寫成 `docker compose -f compose.yml --project-directory …`，live ⛔ 沒有 `dc.sh`）。
7. 照部署手冊確認三個服務，逐一核對三個容器的 image ID 等於清單；全部通過才刪掉標記。
8. 放掉鎖。

確切的指令在實作時寫進部署手冊，照 live 指令的格式（⛔ 不用 heredoc、⛔ 不用佔位符），並在 dev 實跑過。

### 3.6 錯誤訊息

⛔ 不帶機密（只有服務名、image ID 前 12 碼、標籤名、`RUN_ID`、結束碼）。每個停止點都寫明「還沒 down」「服務目前是停的」或「部分服務可能已停」。

## 四、受影響的檔案、模組與資料流

* `deploy.sh`（範本）：留回滾目標、清單、未完成標記、`--rollback`、`--clear-incomplete`、`--preflight` 的唯讀檢查；
  readiness 的迴圈抽成函式，跟 python 兩個服務的檢查組成最終檢查，部署與回滾共用。
* `scripts/test-deploy-sh.sh`：假 docker 加上容器、image、標籤的狀態，以及打標籤失敗、中斷的注入；補第六節的案例。
* `docs/development-workflow.md`「部署腳本：失敗即停」：回滾清單、`--rollback`、未完成標記與 `--clear-incomplete`、⛔ 不回退 DB 的規則、回滾後要先 revert `init`、清理舊 `rb-` 標籤的方式；
  「live 由專人操作」補「live 沒有 `dc.sh`」。
* `docs/todo.md`：新增 T-092（一行指向本計畫書）。
* T-084、T-087：依第八節的裁決處理（第七節）。
* live：scripts 目錄的 `deploy.sh`（換檔，原檔備份），之後會多出 `.deploy.lock`、`.deploy-rollback`、`.deploy-incomplete`。⛔ 不動 compose、`.env`、服務。
* 資料流：只多了 image 的標籤（`rb-<RUN_ID>`、`previous`）與 scripts 目錄的兩個狀態檔；⛔ 不碰 DB、Redis、volume。

## 五、主要風險與回滾

| 風險 | 對策 |
|---|---|
| 三個回滾目標混版 | 以清單為準，清單原子換上；`--rollback` 驗證清單與 `rb-` 標籤（目標 1、4） |
| 把沒上線成功的 image 寫進回滾清單 | 未完成標記擋重跑；健康門檻（含 python-server `/health`）當第二道（目標 2） |
| 回滾回報成功但服務沒恢復 | 兩條路徑共用最終檢查（目標 3、4） |
| `down` 只停掉部分服務 | 標記在 `down` 前就寫好；`--rollback` 遇到不是全部在跑就走完整路徑、`--force-recreate` |
| 部署成功的條件收緊後，原本會過的部署變成失敗 | 失敗只發生在 python 兩個服務真的不正常時；dev 量 python-server 的啟動時間來定上限 |
| 標記殘留、擋住之後的部署 | 訊息寫明三種解除方式；`--clear-incomplete` 要對上 `RUN_ID` |
| live 的 docker compose ⛔ 不支援 `config --images <服務>` | 換檔前用暫存檔名跑 `--preflight` 就會發現；⛔ 不支援就⛔ 不換檔 |
| `--rollback` 在 live 第一次用就是真的出事時 | dev 實機演練（第六節）；萬一新腳本有問題，換回備份的 `deploy.sh`，改用人工 C1／R1／R2 |
| 回滾後忘了 revert `init` | `--rollback` 成功的訊息與文件都寫明 |
| 跟 T-087 合併後，migration 套到一半時誤用 `--rollback` | 第七節的判斷順序，在合併版實作並重驗 |

**本案自己的回滾**：live 換檔前先備份 `deploy.sh` 並核對 sha；有問題時把備份複製回來、核對 sha。
標籤、清單、標記檔⛔ 不影響任何服務，換回舊檔之後留著無害（舊檔⛔ 不讀它們）。

## 六、測試與驗證

1. **假 docker 的單元測試**（`scripts/test-deploy-sh.sh`）：
   * 正常部署：`rb-<RUN_ID>`、清單、`previous` 都在 `pull` 之前完成，ID 等於容器的 image；標記在 `down` 之前寫入、成功後解除；成功訊息有清單的 `RUN_ID` 與 ID。
   * **混版**（review P1-1）：
     * 第二個 `rb-` 標籤失敗：停在 `pull` 之前；舊清單、舊 `rb-` 標籤、舊 `previous` 都⛔ 沒有變；接著 `--rollback` 回到原本的整組。
     * 標籤完成、清單換上之前中斷：清單仍是舊的一整組，⛔ 沒有殘留的正式檔，`--rollback` 回到舊的整組。
     * 清單換上之後、`previous` 改到一半中斷：清單是新的一整組；`--rollback` 照清單、⛔ 不受 `previous` 影響；`--preflight` 提示 `previous` 不一致。
   * **重跑覆蓋**（review P1-2）：backend 正常、python-server 的 HTTP 失敗 → 部署失敗、標記保留 → 重跑部署停在標記檢查，清單與標籤⛔ 沒有變；
     另外把標記拿掉再重跑，停在健康門檻（python-server `/health`），清單⛔ 沒有變。
   * **回滾途中失敗**（review v1.1 P1-1）：部署成功、標記解除之後發起 `--rollback`，分別在改第二個 `latest` 時失敗、`up` 失敗、最終檢查失敗 →
     標記是 `rollback <清單的 RUN_ID>`；重跑部署停在標記檢查，清單、`rb-` 標籤、`previous` 都⛔ 沒有變；再跑 `--rollback` 可以完成並解除標記。
   * **標記內容**（review v1.2 P2-3）：讀不懂、未知的種類、`RUN_ID` 跟清單不符 → 一般部署停下、`--clear-incomplete` 拒絕、
     `--rollback` 停下而且原標記逐字⛔ 沒有變、⛔ 沒有 tag、⛔ 沒有 up；種類 `deploy`、`RUN_ID` 等於清單 → `--rollback` 照常進行。
   * **人工回滾程序**（3.5）：在 dev 實跑一次；拿不到鎖時停下；標記是 `migrating` 時停下。
   * **最終檢查**（review P2-3）：
     * 快速路徑：image 都正確但 python-server `/health` 失敗 → 回傳非 0、⛔ 沒有 `up`、標記保留。
     * `down` 只停掉部分服務：部署失敗訊息提示查實際狀態與 `--rollback`、標記存在；`--rollback` 走完整路徑、`--force-recreate`，最終檢查通過後解除標記。
   * **鎖**：部署持有鎖時 `--rollback`、`--clear-incomplete` 停下；反過來也一樣。
   * **清單驗證**：清單不存在、格式錯、少一個服務、`rb-` 標籤不存在、`rb-` 標籤的 ID 跟清單不符 → `--rollback` 停下，⛔ 沒有 tag、⛔ 沒有 up。
   * `--clear-incomplete`：`RUN_ID` 對不上就停下、標記保留；對上就解除、⛔ 沒有任何 docker 的寫入呼叫。
   * 留回滾目標的其他停止點（都在 `pull` 之前、標籤與清單⛔ 沒有變）：容器不存在、不是 `running`、`RestartCount` 不是 0、backend `/health` 失敗、推不出 image 名稱、核對不符、docker 呼叫卡住（有上限）。
   * `--preflight`：印出將會標的 ID、⛔ 沒有 tag 的呼叫、⛔ 沒有寫檔；標記存在、容器不健康時失敗；沒有清單時只提示。
   * `--rollback` 的其他情況：`up` 失敗、容器 image 不等於清單、readiness 失敗或卡住（有上限）、python-worker 重啟、多餘的參數。
   * 偽終端機（`script`）裡跑 `--rollback`，確認⛔ 不會被 `SIGTTIN` 停住。
   * 既有案例全部照舊通過（readiness 抽成函式之後行為⛔ 不變）。
2. **dev 的實機演練**（2026-12-02 裁決要做；真的 docker 與 compose，用 busybox 做的三個假服務，project 名稱另取、⛔ 不碰 dev 或 live 的 stack）：
   * 部署 v1 → 部署 v2（確認清單與 `previous` 都是 v1）→ `--rollback`（三個容器都回到 v1 的 image、最終檢查通過）→ 再 `--rollback` 一次（快速路徑、⛔ 不重建、最終檢查通過）。
   * v2 的 python-server 起不來：部署失敗訊息有 `--rollback`、重跑部署停在標記檢查、清單⛔ 沒有被覆寫、`--rollback` 救回 v1。
   * 驗 `up -d --no-build --force-recreate` 在 Compose v5.7.0 上確實把三個容器都換回來（T-087 演練 3 踩過的坑）。
   * 量 python-server 假服務從啟動到 `/health` 正常的時間，跟 dev 實際的 python-server 啟動時間對照，定最終檢查的上限。
   * 演練完刪掉容器、image、網路與暫存目錄，核對都已不存在。
3. `bash -n`、shellcheck（有的話），以及 `scripts/check-doc-refs.py`。
4. **live 換檔**（⛔ 不動服務；時間依第八節）：備份並核對 sha → 從 `init` 取出新範本、代換填值的行、核對 sha → 用暫存檔名跑 `--preflight` → 換上 → 再跑一次 `--preflight`。

## 七、與 T-084、T-087 的整合（review P2-4）

T-084、T-087 的 `deploy.sh` 與測試已經在各自的分支實作，整合要真的改程式並重跑驗證，⛔ 不能只在計畫書補一句「以新版為基底」。

**共用的部分**

* 鎖與 `RUN_ID` 用同一份（`t087` 的寫法），清單、`rb-` 標籤、migrator 容器名稱用同一個 `RUN_ID`，事後對得起來。
* T-084 第二次回測檢查之後、`down` 之前寫未完成標記。
* T-087 復原分支裡「用部署前的回滾標籤把舊 image 換回 `latest`、`up -d --no-build`」改成 `./deploy.sh --rollback`，部署手冊同步改。

**資料庫復原的判斷順序**（合併版必須保留；T-092 單獨時只有純容器回滾）

* 未完成標記多記一個階段：`stopped`（已 `down`、migrator 還沒啟動）、`migrating`（從正式套用開始，到停止確認通過、而且再查一次 `-migrate=status` 的 pending 是空的）、`starting`（已 `up`）。
* `--rollback` 遇到 `stopped`、`starting`：照第三節做（schema ⛔ 沒有被動到，或已經全部套用成功；後者靠 T-087「先加後刪」的回滾窗口保證舊 image 相容）。
* `--rollback` 遇到 `migrating`：**停下、⛔ 不換 image**，印出 T-087 第五節的順序（先停 migrator、再核對或還原 schema、最後才啟動舊容器）：
  1. **`./deploy.sh --confirm-migrator-stopped RUN_ID`**：確認 migrator 容器已停止、PostgreSQL 上⛔ 沒有它的工作。原部署被中斷時 migrator 可能還在改 schema，
     所以這一步⛔ 不能省、也⛔ 不能排在 schema 核對之後；不通過就停下，照 T-087 D7 的「需要人工確認 migrator 已停止」處理；
  2. 用 `-migrate=status` 查最後成功的版本，對照實際 schema；
  3. 不相容或 schema 有部分變更時，照 T-087 演練過的程序從備份還原到乾淨的 DB；
  4. 人工確認 schema 跟舊 image 相容（原本就相容，或已經還原）之後，才用明確的旗標（例如 `--rollback --schema-checked RUN_ID`，確切寫法在合併版定）執行容器回滾。
  第 1～3 步期間標記維持 `migrating`，一般部署、一般 `--rollback`、`--clear-incomplete` 都會被擋下。
* **`--rollback --schema-checked RUN_ID`**：`RUN_ID` 要等於 `migrating` 標記裡的；在**同一把鎖內**再跑一次停止確認（T-087 的函式；第二次確認，
  擋住第 1 步之後才冒出來的 migrator），確認 migrator 已停止、PostgreSQL 上⛔ 沒有它的工作，通過才把標記改成 `rollback …`、照第三節做；停止確認不通過就停下、標記⛔ 不變。
* `--confirm-migrator-stopped` 在合併版也要拿同一把鎖（`t087` 目前的行為實作時確認），避免跟部署或回滾同時操作。
* **人工回滾**（3.5）遇到 `migrating` 一律改走這裡；`migrating` 時⛔ 沒有純人工、繞過 `deploy.sh` 的容器回滾路徑。
  `deploy.sh` 在那時不能用，就停下、找人處理，⛔ 不手動刪標記。
* **`migrating` 拒絕 `--clear-incomplete`**（review v1.1 P1-2）：否則先清除、再跑一般 `--rollback`，就繞過了停止確認與 schema 核對。
  離開 `migrating` 只有兩條路：`--rollback --schema-checked RUN_ID`，或部署本身走完 6a′、6b（停止確認通過、pending 是空的）才改成下一個階段。
* 合併版要重跑：三案的 `scripts/test-deploy-sh.sh` 全部案例、新增的階段案例（`migrating` 時 `--rollback` 停下、⛔ 沒有任何 tag 或 up）、
  「先 `--clear-incomplete`、再 `--rollback`」也繞不過（清除被拒、標記⛔ 不變、一般 `--rollback` 仍停下）、
  `--schema-checked` 的停止確認不通過時停下、⛔ 沒有任何 tag 或 up，
  `--schema-checked` 的 `RUN_ID` 跟標記不符、或標記不是 `migrating` 時停下、標記⛔ 不變，
  migrator 容器還在跑時 `--confirm-migrator-stopped` 先停掉它、之後 `--schema-checked` 的第二次確認通過，
  T-087 dev 演練 3（readiness 失敗後回滾）改用 `--rollback` 重做，以及第六節的實機演練。
* T-087 換檔程序裡事先算好的範本與新檔 SHA-256 要重算，兩支輔助腳本與交付區塊照它的規則重做、重測。

## 八、裁決紀錄

| 項目 | 裁決 |
|---|---|
| 範圍 | ✅ 2026-11-30：只做回滾，⛔ 不收時段與工作表檢查 |
| 失敗時自動回滾 | ✅ 2026-11-30：⛔ 不自動，只印指令 |
| 標籤名稱 | ✅ 2026-11-30：`previous`。v1.1 起 `previous` 給人看與手動退回用，`--rollback` 以清單與 `rb-<RUN_ID>` 為準（review P1-1）；`pre-<commit>` 拿掉（review P3） |
| 回滾也寫未完成標記；`migrating` 拒絕一般清除 | ✅ 2026-12-02 review v1.1 P1-1、P1-2 併入 |
| 人工回滾以清單為準 | ✅ 2026-12-02 review v1.1 P2-3 併入（3.5） |
| 復原順序：先停 migrator、再核對或還原 schema、最後才啟動舊容器；人工回滾同鎖同門檻；標記讀不懂時回滾也拒絕 | ✅ 2026-12-02 review v1.2 併入（第七節、3.5、3.3） |
| 部署成功的條件加上 python 兩個服務 | ✅ 2026-12-02：可以（第一節目標 3） |
| 實作的基底與換檔順序 | ✅ 2026-12-02：甲。I-140 還沒上 live（使用者 2026-12-02 確認），所以先在 `t092` 分支（從 `t087` 開）實作與驗收；I-140 照舊用舊腳本與人工 C1／R1／R2 上完之後，`t084`＋`t087`＋`t092` 才合併進 `init`，三案一次換檔（T-087 第七節的前提不變） |
| dev 實機演練用另取名稱的 compose project（busybox 假服務） | ✅ 2026-12-02：要做（第六節第 2 項） |

## 九、完成後要歸檔的位置

* `docs/development-workflow.md`「部署腳本：失敗即停、build 之後才 down（`deploy.sh` 範本）」：回滾清單、`--rollback`、未完成標記與 `--clear-incomplete`、最終檢查、`--preflight` 的新檢查、回滾後 revert `init`、清理舊 `rb-` 標籤。
* 同檔「schema migration 上 live 的程序」的「回滾」：migration 必須向後相容、回滾只換容器；合併 T-087 後的判斷順序。
* 同檔「live 由專人操作」：live 的 scripts 目錄沒有 `dc.sh`。

## 十、實作紀錄（2026-12-02，`t092` 分支）

**變更的檔案**（都在 `t092` 分支的工作區；本計畫書與 `docs/todo.md` 在 `init`）

* `deploy.sh`：
  * 新參數：`--rollback`、`--rollback --schema-checked RUN_ID`、`--clear-incomplete RUN_ID`；
  * 新設定：`DOCKER_CALL_TIMEOUT_SEC`（15）、`PY_READY_TIMEOUT_SEC`（60），要填的值⛔ 沒有增加；
  * 部署鎖移到留回滾目標之前，`--confirm-migrator-stopped` 也拿同一把鎖；
  * readiness 抽成函式，跟 python 兩個服務的檢查組成最終檢查。
* `scripts/test-deploy-sh.sh`：假 docker 加上容器、image、標籤的狀態與注入（打標籤失敗、中斷、核對不符、推不出 image 名稱、`down` 只停部分、`up` 沒換容器）；
  案例從 137 項增加到 271 項（含實作複審五輪補的 13、8、11、8、8 項）。
* `scripts/drill-deploy-rollback.sh`（新增）：第六節第 2 項的實機演練。
* `docs/development-workflow.md`：「部署腳本：失敗即停」的流程第 3、6、7 步，復原分支表，新增「回滾」小節（含人工回滾程序），`--preflight` 與測試的說明；
  live 沒有 `dc.sh`；「回滾：live 沒有執行 goose Down 的入口」改用 `--rollback`。
* `docs/plans/t087-migration-in-deploy.md`：第五節與第七節的換檔程序加註（三案一起換、SHA-256 要重算、換上後第一次部署前仍手動打 `pre-` 標籤當備援）。

**驗證**

* `scripts/test-deploy-sh.sh`：通過 271、失敗 0。shellcheck（`koalaman/shellcheck:v0.10.0`）四支都 0 則。
* 反證：分別拿掉「回滾前寫標記」、「回滾拒絕讀不懂的標記」、「`migrating` 拒絕清除」，測試各有 6、10、7 項失敗。
* 實機演練（Compose 5.7.0）：通過 23、失敗 0，清理後⛔ 沒有殘留。加對照步驟之前的版本兩輪並行（其中一輪帶 `COMPOSE_PROJECT_NAME=stock_trading_dev`）各 22 項通過，dev 的容器與 image 前後相同。
  * `--force-recreate` 三個容器都重建；
  * 快速路徑⛔ 不重建；
  * python-server `/health` 起不來、python-worker 一直重啟，兩種都被最終檢查擋下；
  * 重跑部署被標記擋下，回滾清單⛔ 沒有變；
  * `--rollback` 都救回 v1。
* `PY_READY_TIMEOUT_SEC` 的依據：dev 的 python-server 從容器啟動到 Uvicorn 可以接請求約 14 秒（2026-11-30 09:23:40.8 → 09:23:54.9），上限取 60 秒。

**跟計畫書不同或計畫書沒寫到的地方**

1. **新增 `scripts/drill-deploy-rollback.sh`**：第四節的受影響檔案沒有列它。原因：第七節要求合併版重跑實機演練，演練腳本放在暫存目錄會不見。
2. **快速路徑多一個條件「RestartCount 0」**：測試發現重啟過的容器只改標籤、⛔ 不重建時，RestartCount ⛔ 不會歸零，`--rollback` 永遠過不了最終檢查。所以重啟過的容器一律走完整路徑。
3. **`--preflight` 遇到回滾清單讀不懂或標籤不符時只提示、⛔ 不算失敗**：下一次部署會換上新的一整組；未完成標記、健康門檻、推不出 image 名稱仍然算失敗。
4. 合併版的標記階段（第七節）已經一起實作，因為本分支就是 `t087` 加上本案：
   * `deploy stopped`／`migrating`／`starting`；
   * `-migrate=up` 結束碼 5（⛔ 沒有套用任何一支）時，標記改回 `stopped`；
   * `--schema-checked` 的寫法定為 `--rollback --schema-checked RUN_ID`。
5. 人工回滾程序寫進部署手冊（八步的文字版）。給 live 專人的逐行指令等到要用時再照 live 指令格式產生，並在 dev 實跑。

**實作複審第一輪（2026-12-02，未通過；四點都修了）**

1. **P1：重用 RUN_ID 會破壞上一組回滾目標**。
   * 修法：打任何標籤之前檢查。`<image>:rb-<RUN_ID>` 已經存在（`docker image ls`；查不到就停下）、或目前的清單就是這個 RUN_ID，都停下。
     三個標籤打完、發布清單之前，再重新核對一次整組。
   * 測試：複審的重現（沿用 r1、第二個標籤失敗）；清單是同一個 RUN_ID；`image ls` 失敗；打後面的標籤時前面的被改掉。
   * 反證：拿掉檢查會重現「`--rollback` 因 `rb-r1` 被覆寫而拒絕」。
2. **P1：`--confirm-migrator-stopped ""` 會走成一般部署**。
   * 修法：每一種操作模式明確分派（`deploy`、`preflight`、`confirm`、`rollback`、`clear`）。RUN_ID 在參數解析時就驗格式，⛔ 不靠「值是不是空的」推斷。
   * 測試：7 種空字串或空白的參數，都在任何呼叫之前停下。
   * 反證：恢復舊的分派會重現「rc 0、70 筆呼叫」。
3. **P1：演練的 compose project 可被 `COMPOSE_PROJECT_NAME` 覆寫**。
   * 修法：先清掉所有 `COMPOSE_*` 環境變數，再明確 `export COMPOSE_PROJECT_NAME=t092drill`，啟動、受測的 `deploy.sh`、清理三條路徑共用；`compose.yml` 寫 `name:`。
     任何寫入之前確認解析出來的 project 與 image 名稱、而且這個 project ⛔ 沒有容器，沒確認過就⛔ 不 `down`。
   * 驗證：帶 `COMPOSE_PROJECT_NAME=stock_trading_dev` 跑演練，17 項通過，dev 的容器與 image 前後相同。
   * 反證：拿掉清環境變數的那幾行，在寫入之前被目標確認擋下。只寫 `name:` 擋不住環境變數。
4. **P2：結束碼 5 ⛔ 不足以放行一般回滾**。
   * 修法：標記停在 `deploy migrating`，要照第七節的順序核對之後才 `--rollback --schema-checked`。
   * 同一類一併處理：`down` 之後 DB 實例變了（⛔ 沒有套用，但 DB 已經跟基準不同）也一樣。只有備份失敗仍可直接 `--rollback`。
   * 測試：兩種情況下，一般 `--rollback` 都被擋，`--schema-checked` 之後才換回。

**實作複審第二輪（2026-12-02，未通過；兩點都修了）**

1. **P1：偵測到 DB 實例變更後，寫標記失敗仍會放行一般回滾**。原因是上一輪用 `write_marker … || true` 吞掉了失敗。
   * 修法：有待套用的 migration 時，`down` 之前就先寫會擋住一般回滾的 `deploy migrating`；`down` 之後確認 DB 實例跟基準相同，才改成 `stopped`。
     實例變了的路徑⛔ 不再寫標記（本來就是 `migrating`）。中斷、改寫失敗都停在門檻裡。
   * 測試：對每一次標記改寫失敗（有 migration 的 4 次、沒有的 2 次）逐一確認一般回滾放行或擋下；複審的重現（實例變了＋改寫失敗）；`down` 之後、確認實例之前被中斷。
   * 反證：恢復上一輪的寫法，3 項失敗。
   * 測試工具的修正：假 docker 的「中斷」原本只殺最近一個執行 `deploy.sh` 的程序。在 `$(…)` 裡呼叫 docker 時，最近的是子 shell，主程式會繼續跑，案例會誤判通過。
     改成殺掉祖先鏈裡 argv 剛好是「bash <這個案例的 scripts/deploy.sh>」的程序；⚠️ 只比對「命令列含 deploy.sh」會殺到無關的祖先，修的過程中真的發生過一次，已清理。
2. **P2：演練可能清掉另一輪的資源**。
   * 修法：每一輪用獨立的 project 名稱 `t092drill-<亂數>`。假 DB 建立成功才記下容器 ID，失敗就停下、⛔ 不清理同名的容器；清理只依 ID 刪，image 的 label 帶本輪名稱、只 prune 本輪的。
     暫存目錄正規化成跟 `deploy.sh` 相同的寫法，`TMPDIR` 帶 `..` 時 `env_file` 路徑才對得上。
   * 驗證：
     * 用外層的假 docker 讓假 DB 建立時名稱衝突：這一輪停下，⛔ 沒有任何 `docker rm` 或 `up`／`down`；
     * 兩輪同時跑（其中一輪帶 `COMPOSE_PROJECT_NAME=stock_trading_dev`）：各 17 項通過，dev 的容器與 image 前後相同，⛔ 沒有殘留。

**實作複審第三輪（2026-12-02，P2；已修）：一般回滾可能略過 migration 指紋核對**

* 問題：`down` 之後只要實例識別相同就改成 `stopped`，但同一個實例的 migration 紀錄可能已經變了；複審用假 docker 模擬「版本指紋改變＋備份失敗」，一般 `--rollback` ⛔ 沒有重查 DB 就 `up`、回傳 0。
* 修法：
  * 回滾清單多記一行 `db <實例識別> <版本指紋>`（留回滾目標時用 `DB_CONTAINER` 查，跟清單一起原子換上）；migration 套用成功之後，套用後的指紋寫進 `.deploy-db-after`（`run_id` 對得上清單才採用）。
  * **一般 `--rollback` 改任何標籤之前**，重查目前 DB 的實例識別與版本指紋，跟預期的比；不符或查不到就停下、⛔ 不換 image，提示人工核對 schema 後用 `--rollback --schema-checked <run_id>`。
  * 版本指紋在腳本裡用 `APPLIED_SQL`＋`sha256sum` 算，規則跟 backend 的 `readApplied`＋`JoinVersions` 相同。⛔ 不靠 image 裡的 binary：舊 image 不一定認得 `-migrate`。
    部署的 5b 每次都把腳本算的跟 migrator 印的逐字比對，也確認 DB 從留回滾目標到 5b ⛔ 沒有變；不符都在 `down` 之前停下。
  * `--preflight` 也查一次目前的實例識別與版本指紋（換檔前在 live 上驗證 `APPLIED_SQL` 查得到），有清單時提示一般回滾會不會被擋。
* **跟第七節不同的地方（偏差）**：`--rollback --schema-checked <run_id>` 原本只能用在標記是 `deploy migrating` 時。現在 DB 核對不符也要走人工核對，所以放寬成：`run_id` 等於回滾清單、
  標記沒有或讀得懂而且同一個 `run_id`（任何階段）。仍然在鎖內做停止確認；讀不懂的標記、`run_id` 不符都拒絕；`migrating` 時 `--clear-incomplete` 仍然拒絕。
* 驗證：
  * 測試新增 11 項：複審的重現（版本紀錄變了＋備份失敗）、查不到指紋、實例不同、`--schema-checked` 放行、DB ⛔ 沒有變時一般回滾通過、套用成功後核對套用後的指紋、
    套用後又被退回、腳本與 migrator 的指紋不同、DB 在部署期間變了、留回滾目標時查不到指紋、`--schema-checked` 的 `run_id` 跟清單不同。
  * 反證：拿掉一般回滾的 DB 核對，5 項失敗（含複審的重現：回傳 0）。
  * `APPLIED_SQL` 在拋棄式 `postgres:16-alpine`（`--network none`、⛔ 不掛 volume，一次性腳本、⛔ 不進 repo）實測 8 種邊界，都跟 Go 的規則相同。
  * 實機演練加第 10 步「DB 的版本紀錄在部署之後變了」：一般回滾被擋、`--schema-checked` 通過；兩輪並行都 19 項通過。
* 測試工具的調整：
  * 假 docker 的版本指紋改成真的 SHA-256，因為部署會比對腳本與 migrator 的指紋。備份檔名裡的指紋前綴跟著變。
  * 留回滾目標時多查一次實例，所以「第 n 次查實例」的注入序號往後推一位。
  * readiness 有上限的那幾個案例，改成從 `up` 開始計時：`up` 之前的步驟變多，整段的秒數已經⛔ 不代表 readiness 花的時間。上限仍是 5 秒。

**實作複審第四輪（2026-12-02，P2；已修）：DB 核對可能放行指向另一個實例的 compose 服務**

* 問題：
  * 6b 只比版本指紋：套用之後 `-migrate=status` 回報另一個 DB、但指紋相同時，仍寫入 `.deploy-db-after`、`up`、回傳 0。
  * 一般 `--rollback` 只查 `DB_CONTAINER`：compose 的 DSN 已經指到別的 DB，只要原庫仍符合清單，就改標籤、重建服務。
* 修法：
  * 6b：寫入套用後的指紋之前，migrator 印的與腳本查的實例識別都要等於停機前的基準（5b 記下的 migrator 實例）；不符就⛔ 不記、⛔ 不 `up`，標記停在 `deploy migrating`。
  * 一般 `--rollback`：腳本那邊核對完之後，再用 compose 的 backend（目前 `latest` 的 image、compose 的 DSN）跑 `-migrate=status`，實例與指紋都要等於預期；
    不符或無法確認（image 不認得 `-migrate`、失敗、逾時、格式不對）就停下、⛔ 不改標籤，提示人工核對 compose 的 DSN 與 schema 後用 `--schema-checked`。
    先 grep 執行檔確認認得 `-migrate`，⛔ 不執行不認得的 binary（比照部署的 5a）。
* 限制（記下、⛔ 沒有另外處理）：compose 那邊用的是當下 `latest` 的 image。`latest` 是不認得 `-migrate` 的舊 image 時一般回滾一律停下，
  例如 live 換檔後的第一次部署、回滾改完 `latest` 之後中斷又重跑；這時走人工核對＋`--schema-checked`。`--preflight` 只做腳本那邊的核對：
  preflight 時的 `latest` 跟回滾時的不一定是同一個。
* 驗證：
  * 測試新增 8 項：6b 的 migrator 實例不同（複審的重現）、6b 的腳本實例不同、一般回滾時 compose 的 DSN 指到別的 DB（複審的重現）、compose 那邊的指紋不同、
    `latest` 不認得 `-migrate`（⛔ 沒有執行它）、`-migrate=status` 失敗、`--schema-checked` 放行（⛔ 不做 DB 核對）、兩邊都符合時 compose 的核對在改標籤之前。
  * 假 docker 的 `-migrate=status` 沒有指定輸出時，改成跟著假 DB 的狀態走（套用前後的版本清單；`FAKE_MIG_INST`／`FAKE_MIG_APPLIED` 模擬 compose 的 DSN 指到別的 DB）。
  * 反證：拿掉一般回滾的 compose 核對，5 項失敗（含複審的重現：回傳 0）；拿掉 6b 的實例核對，2 項失敗（回傳 0、標記被清掉）。
  * 實機演練加第 11 步：compose 的 DSN 指到別的 DB 時一般回滾被擋、改回來之後通過；兩輪並行（其中一輪帶 `COMPOSE_PROJECT_NAME=stock_trading_dev`）都 21 項通過，
    dev 的容器與 image 前後相同。
  * 測試連跑四輪都 263 項通過。第一輪有一次「readiness 的請求卡住」失敗（`up` 之前就結束、整段 0 秒），之後三輪都⛔ 沒有重現；
    readiness 案例失敗時改成印出 `deploy.sh` 輸出的最後兩行，再出現時看得到原因。

**實作複審第五輪（2026-12-02，P2、P3；已修）**

* P2：回滾途中失敗之後，一般回滾可能無法重試。第一次回滾已經把 `latest` 改回舊 image、`up` 暫時失敗；舊 image 不認得 `-migrate` 時，第二次一般回滾查 compose 連到的 DB 就失敗，
  即使 DB 與 compose 設定都沒變，也被擋到人工核對。
  * 修法：查詢改用固定的 image。部署通過 5a 之後，把那個 backend image 打成 `dbcheck-<run_id>`、ID 記在 `.deploy-dbcheck`（打不上或寫不進就在 `down` 之前停下）。
    回滾時 `run_id` 等於清單就用它，否則用清單的 backend `rb-<run_id>`；標籤不存在或 ID 不符就停下（⛔ 不改用 `latest`）。
    `deploy.sh` 寫暫時的 override 檔（只換 backend 的 `image`、`pull_policy: never`），用 compose 的 DSN 跑，查完刪掉、再核對一次標籤的 ID。
  * 剩下的限制：部署在 5a 之前就停了（沒有這次的 `dbcheck-`），而清單的 backend 又是不認得 `-migrate` 的舊 image 時（live 換檔後的第一次部署），一般回滾仍然停下、走 `--schema-checked`。
    這時還沒 `down`、也⛔ 沒有寫未完成標記，服務⛔ 沒有換過。
* P3：預檢會誤報一般回滾可用。compose 的 DSN 指到別的 DB 時，`--preflight` 仍印「一般 `--rollback` 可以用」。
  * 修法：預檢維持唯讀、⛔ 不跑 compose；`DB_CONTAINER` 那邊相同時只說那邊通過，並註明 compose 連到的 DB 還沒核對。
* 驗證：
  * 測試新增 8 項：部署記下 `dbcheck-` 與紀錄檔、複審的重現（回滾 `up` 失敗、`latest` 是不認得 `-migrate` 的舊 image，重試通過、override 檔已刪）、
    `dbcheck-` 標籤被改掉或不見都停下、沒有這次的紀錄時改用 `rb-`（舊 image 停下、新的通過）、打 `dbcheck-` 失敗在 `down` 之前停下、預檢的訊息（複審的重現）。
  * 假 docker 會解析 override 檔：記下 image 與 `pull_policy`，`compose run` 用 override 的 image 判斷認不認得 `-migrate`（`FAKE_NOMIG_IMG`）。
  * 反證：查詢改回用 `latest`，5 項失敗（含複審的重現）；預檢訊息改回「可以用」，預檢那項失敗。
  * 實機演練加第 12 步：把 `latest` 換成 busybox（沒有 `./trading-backend`），先對照「直接 `compose run` 找不到 `-migrate`」，
    一般回滾再用 `dbcheck-` 查 DB、通過——真的 compose 確實採用 override 的 image。
  * 跑反證時兩組測試並行，有一項跟本輪無關、靠 2 秒外層逾時的案例（migrator 查不到容器狀態）失敗一次；單獨重跑時通過。

另外注意到、⛔ 沒有改的一點：`deploy.sh` 本身也會繼承操作者 shell 的 `COMPOSE_PROJECT_NAME`。這是既有的行為，live 的 project 名稱來自 build 目錄的資料夾名。
要不要在 `deploy.sh` 擋它，另外裁決。

**還沒做**

* ~~review~~：2026-12-02 實作 review 通過（五輪），`t092` 分支已 push。
* ~~合併~~：2026-12-02 I-140 用舊腳本上完之後，`t084`＋`t087`＋`t092` 合併進 `init`（`74f68f0`，⛔ 沒有衝突）。合併後的 `init` 重跑 Go 測試、PostgreSQL migration、
  `scripts/test-deploy-sh.sh`（271 項）與實機演練（23 項），都通過。
* ~~live 換檔~~：2026-12-02 照 T-087 第七節換上（紀錄在 T-087 計畫書第七節）。
* 換檔後的第一次部署：那時還沒有回滾清單，部署前照舊手動打 `pre-` 標籤；部署本身會建立第一份回滾清單。

## 版本紀錄

* v1.0（2026-11-30）：初版。
* v1.1（2026-12-02）：併入 review。
  * P1-1：回滾目標改成「`rb-<RUN_ID>` 標籤＋原子換上的清單」，`--rollback` 以清單為準，加部署鎖。
  * P1-2：加未完成標記與 `--clear-incomplete`；健康門檻補 python-server `/health`；部署成功改成最終檢查通過。
  * P2-3：快速路徑也跑最終檢查；處理 `down` 本身失敗。
  * P2-4：新增第七節，寫明與 T-087 合併後的資料庫復原判斷順序與重驗項目。
  * P3：拿掉 `pre-<commit>`、⛔ 不記來源 commit；原時程已過，換檔順序改成待裁決。
* v1.2（2026-12-02）：併入 v1.1 review。
  * P1-1：`--rollback` 在第一次改標籤前寫 `rollback <清單的 RUN_ID>` 標記，最終檢查通過才解除；補「成功部署後回滾、途中失敗、再重跑部署」的測試。
  * P1-2：合併 T-087 後 `migrating` 拒絕一般清除；`--rollback --schema-checked RUN_ID` 在同一把鎖內重跑停止確認；補「先清除再回滾」繞不過的測試。
  * P2-3：人工回滾也讀清單、逐一核對（3.5）；「舊清單原封不動」限定在原子換上之前。
* v1.3（2026-12-02）：併入 v1.2 review。
  * P1-1：第七節的人工復原第一步改回 `--confirm-migrator-stopped RUN_ID`，之後才核對或還原 schema；`--schema-checked` 保留鎖內的第二次確認。
  * P1-2：人工回滾（3.5）拿同一把鎖、檢查標記、`migrating` 改走第七節、改標籤前寫 `rollback` 標記。
  * P2-3：標記讀不懂、未知的種類或階段、`RUN_ID` 跟清單不符時，`--rollback` 保留原標記並停下（3.3），補測試。
* v1.3 實作（2026-12-02）：使用者確認 review 通過、裁決甲、要做實機演練；`t092` 分支實作完成（第十節，含五點偏差）。
