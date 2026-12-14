# Development Workflow

這份文件是本專案共同的開發與驗收工作方式。`AGENTS.md` 與 `CLAUDE.md` 都應引用這裡，
避免不同 agent 使用不同流程。

## Docker 環境區隔

開發驗收一律使用 dev 專用 compose，不要用 live/deploy 使用的 compose project。

| 用途 | Compose | Project / resources | Port |
|------|---------|---------------------|------|
| 開發驗收 | `docker-compose.dev.yml` | `stock_trading_dev`、`stock_trading_dev_net`、`stock_trading_dev_*` volumes | 只綁 `127.0.0.1`：Backend `18080`、Python `18001`、Postgres `15432`、Redis `16379` |
| live / 部署 | `docker-compose.yml` + `deploy.sh` 或正式部署流程 | live project、live network、live volumes | 依部署設定 |

規則：

- 驗收開發成果時只跑 `docker-compose.dev.yml`。
- 不要對 live project 執行 `docker compose down -v`、migration 測試、資料清空或測試資料匯入。
- 需要重置驗收資料時，只能對 dev compose 執行 `down -v`。
- dev compose 已使用不同 host ports，可與 live 同機並存。
- **compose 的 port 一律只綁 `127.0.0.1`**（dev、pgtest、mysql 都是）：docker 的 port publish 會繞過 host 防火牆，
  綁 `0.0.0.0` 等於把服務掛到網路上。從自己的電腦看 dev，用 SSH tunnel（見下方「2. 啟動 dev stack 做 smoke test」）。
- **⚠️ 已知限制：Docker 28.0.0 以前，只綁 `127.0.0.1` 擋不住同一個 L2 網段的主機**——官方說明這些版本裡，
  同一個 L2 網段的其他主機連得到發布在 localhost 的 port（[Publishing ports](https://docs.docker.com/engine/network/port-publishing/#publishing-ports)）。
  - **2026-11-12 搬到新主機之後，這個限制不再適用**：新主機的 Engine 是 29.9.3、Compose v5.7.0（2026-11-13 查），已經 ≥ 28.0.0（依官方說明；⛔ 沒有另外實測 L2）。
    上面這段是舊主機（Engine `20.10.5+dfsg1`、對外只有 Virtuozzo 的 `venet0`）的紀錄，保留供追溯。
  - 新主機的 dev 帳號用的是 **rootless Docker**（資料目錄 `~/.local/share/docker`，dev 帳號⛔ 不在 `docker` 群組）。container 的 bridge 在 RootlessKit 自己的 network namespace 裡，
    主機上的其他帳號只能經由**發布的 port** 連進來，⛔ 不能直接連 container IP（2026-11-13 實測：從主機的 namespace 連不到 dev postgres 的 container IP）。
    live 跑在另一個帳號的 Docker 底下，dev 帳號看不到。
  - `ss -ltn` 只看到 `127.0.0.1` 仍然只能證明監聽的位址。同一台主機上的其他帳號連得到 `127.0.0.1` 上的 port，所以 dev 的公開帳密（`trading/trading`、Redis 的 `dev-redis-only`）
    對同機帳號⛔ 不算保護；dev 要放真實資料時，照下方「在 dev 查 live 的真實資料：作業專用 volume」做。

### live 的 Redis：獨立 stack、密碼與 port

live 的 Redis（`redis-redis-1`）是**獨立的 compose stack**，⛔ 不在 stock_trading 的 `docker-compose.yml` 裡：
live 的檔案是 `/opt/stacks/scripts/redis/docker-compose.redis.yml`，範本是 repo 的 `docker-compose.redis.yml`
（三個 stack 的對照見 [`architecture.md`](./architecture.md)「生產 / Docker」）。backend 經 `trading-net` 用 `redis:6379` 連。

- **⛔ 不發布 port 到 host**：backend 走 compose 網路，不需要 host 上的 port。真的要從 host 連，改成只綁 `127.0.0.1`。
- **密碼在 Redis stack 目錄的 `.env`**（`REDIS_PASSWORD`，權限 600；建法見範本的檔頭）。範本用 `:?` 要求它存在，
  沒有 `.env` 時 compose 直接報錯，⛔ 不會起一個沒有密碼的 Redis。
- **backend 怎麼拿到 `REDIS_PASSWORD`**（I-132，2026-11-13 起）：compose 檔的 backend 用 `env_file`（絕對路徑、`required: true`）**直接讀 Redis stack 的 `.env`**，
  `environment:` 裡⛔ 不寫 `REDIS_PASSWORD`（它的優先順序比 `env_file` 高，寫了就會蓋掉，就算展開成空字串也一樣）。值只有 Redis 那一份，
  Redis stack 自己也讀同一份檔。repo 範本與 live 的 `compose.yml` 都是這個寫法；設定的整體來源見下方「live 的設定：`env_file` 注入」。
  **`.env` 整份走白名單**：只能有一行 `REDIS_PASSWORD=<值>`（值只用英數與 `._+/=-`），加上空行與從第一個字元就是 `#` 的註解；
  ⛔ 不放其他鍵。`deploy.sh` 範本在 preflight 檢查它（⛔ 不讀出值、⛔ 不 export），不符合就在 `down` 之前停下。
  白名單只接受一種 compose 照字面讀的寫法：compose 的 `.env` 語法很多（Compose v5.1.3 實測：同一個鍵寫兩次取後面那行、`KEY: value` 也算賦值、
  會去掉引號、`\r` 與行尾的 ` # 註解`、會展開 `$`），寫法一複雜，人看到的值和 compose 讀到的就可能不同。
- **backend 啟動時的 Redis 語意**（I-132 的 C，2026-11-16 起的 image）：
  - ⛔ 沒有設定 `REDIS_ADDR` → `redis disabled (no addr configured)`，停用（照舊）。⚠️ production 的設定契約要求 `REDIS_ADDR` 有值，所以只有 dev／test 會走到這裡。
  - **有設定位址，Redis 就是必要的**：啟動時用一個**啟動專用**的 client 探測，總共 5 次、失敗後等 2 秒、單次最多 3 秒（理論上限 23 秒，dev 實測連不到的位址 23.01 秒）。
    每次失敗記 Warn `redis probe attempt failed`，全部失敗記 Error `redis connect failed after retries`（`addr`、`attempts`、`cause`），
    然後在 `AbortRunning`、排程器、HTTP 啟動**之前**以非 0 結束，container 反覆重啟（`docker ps` 看得到 `Restarting`），⛔ 不再靜默停用。
  - `cause` 是封閉值域：`noauth`（沒帶密碼）、`wrongpass`（密碼錯）、`timeout`、`refused`、`dns`、`canceled`、`other`。⛔ 不帶錯誤原文。
    `noauth`／`wrongpass` 重試也不會好，但一律走同一個有限次數的流程（最多多花約 8 秒）。
  - 探測的 client 關掉了 go-redis 內建的重試（v9.5.4 預設 `MaxRetries` 3、`DialTimeout` 5 秒、`ContextTimeoutEnabled` false，
    單次 ping 可能超過十幾秒），每次嘗試新建、用完就關。runtime 的 client 照舊由 `NewRedis` 建立，選項與重連行為⛔ 沒有變：
    Redis 只是重建（密碼沒變）時，backend 的 client 會自己重連，⛔ 不需要重新部署。改了 Redis 的密碼，一定要重新部署 backend。
  - ⚠️ 這是 image 的行為：live 要等 C 的 image 部署之後才生效。舊的 image 遇到連不上會記 `redis connect failed, cache disabled` 並**整個停用 Redis**
    ——之後訊號⛔ 不再標 degraded，queue 與 cache 卻都⛔ 不用，`job_runs` 看起來可能一切正常。
- **redis-server 要以 redis（uid 999）執行**：範本的 `command` 經 `docker-entrypoint.sh` 啟動。image 的 entrypoint 只在第一個參數是
  `redis-server`、身分是 root 時才降權；直接 `sh -c "exec redis-server …"` 會繞過它、以 root 執行。
- **改範本時⛔ 不在 host 上起一個 Redis 來測**：範本的 network 就是 live 的 `trading-net`；從 repo 目錄起的話，
  project 名稱預設是目錄名 `stock_trading`，和 live app 的 project 同名。改完用 `docker compose -f docker-compose.redis.yml config` 驗
  （沒設 `REDIS_PASSWORD` 時要報錯、有設時⛔ 沒有 port），再去掉註解、和 live 的檔比對；live 要跟著改時由使用者處理。
- 確認方法（密碼一律⛔ 不印出來）：

  ```bash
  docker exec redis-redis-1 redis-cli ping                          # PONG（container 裡的 REDISCLI_AUTH 自動認證）
  docker exec redis-redis-1 sh -c 'REDISCLI_AUTH= redis-cli ping'   # 不帶密碼要被拒
  docker top redis-redis-1 -o pid,uid,user,comm                     # uid 999
  docker port redis-redis-1                                         # 沒有輸出＝沒有發布任何 port
  ss -ltn '( sport = :6379 )'                                       # host 上⛔ 沒有 6379
  docker exec stock_trading-backend-1 sh -c 'echo ${#REDIS_PASSWORD}'   # 只看長度
  ```

  backend 的啟動 log 要有 `redis connected`（msg 以 `redis ` 開頭的那一行）。

## 測試腳本優先

建置與測試一律走各 runtime 的腳本，不要臨時手打 `docker run`：

1. 要跑建置或測試時，先看該 runtime 的 `scripts/` 有沒有現成腳本；**有就用腳本**。
2. 現有腳本涵蓋不到當次需求時（新的檢查類型、新 runtime、需要固定的新參數），
   **先提出需求與使用者確認，把行為補進腳本，再用腳本執行**，不要用一次性指令繞過。
3. 一次性指令只用於診斷（例如進 container 看狀態），不作為驗收依據。

Dev stack smoke 也走 repo script：`scripts/smoke-dev.sh` 會啟動 isolated dev compose、
等待 backend 與 python-server health check 通過，失敗時自動印出服務狀態與核心 log。

### Race detector：`RACE=1 backend/scripts/test.sh <單一套件>`

```bash
RACE=1 backend/scripts/test.sh ./internal/scheduler/...            # 整包
RACE=1 TEST_FLAGS="-run TestFoo -count=1 -v" backend/scripts/test.sh ./internal/scheduler/...
```

**預設關閉**，因為 `-race` 需要 cgo，而預設的 alpine image 沒有 C toolchain
（會直接報 `-race requires cgo`）。開啟時腳本改用 debian 版 `golang:1.25`、放寬
`GO_MEMLIMIT`，並且**只跑 `go test`**（略過 vet／build——cgo 編譯很慢又吃記憶體，
全跑沒有額外資訊）。

**只對單一套件跑，永遠不要對 `./...` 開。** 這台 host 跑 race 原本是踩在極限上（下面的數字是 2026-11 搬機前、只有 2GiB 時量的；現在約 8GB，dev 與 live 同機）：
瓶頸是 `modernc.org/sqlite/lib`（`internal/store/sqlite.go` 的 blank import 把它拖進
幾乎每個套件的相依樹），race 版的它單一 compile 峰值約 **510MB**，`MEM` 被下修到 582m
就會 `compile: signal: killed`，**要 700m 才跑得完**。所以開跑前 `MemAvailable`
要有 **850MB 以上**（700m ＋ mem-guard 的 150MB 保留）。完整實測數字與「為什麼
`GO_MEMLIMIT` 不能設 600MiB」記在 `backend/scripts/test.sh` 檔頭。

**前置檢查**：`RACE=1` 時，mem-guard 把 `MEM` 下修到 `RACE_MIN_MB`（預設 700）以下就**直接中止**，
印出還差多少——⛔ 不讓它編十分鐘才被 cgroup 砍。debian 版 `golang:1.25` 要事先
`docker pull`（本機平常只有 alpine 版；拉 image 要連外，先問使用者）。

**誰跑、什麼時候跑**（2026-11-02 起的做法）：Claude 在跑、live 也在跑時，白天的 MemAvailable
約 530～680 MB（2026-11-02 盤點），到不了 850MB。所以 `RACE=1` 由**使用者在結束 Claude 之後**自己的終端機執行——Claude 的
280～400 MB 空出來、dev stack 停著，MemAvailable 約 900 MB（2026-11-02 實測 940 MB，三個步驟都沒被砍）。
（以上 MemAvailable 都是舊主機 2GiB 時的實測；新主機 2026-12-14 白天、live 在跑、dev stack 停著時約 6 GB。這條做法沿用，⛔ 沒有依新主機重新評估。）
時段避開 live 的批次（T-093 起；時刻表見 `architecture.md`「平日收盤後批次的時間」）：平日 15:05～18:55（開始前確認當天的 `daily_close`、`sr_zone_verify` 已結束、`job_runs` ⛔ 沒有 `running`，預計 18:55 前結束）；平日 **20:35 是最早的檢查時間、⛔ 不是安全起點**——日 K 維護最長約 26.5 分鐘，尾端的缺漏偵測另有 5 分鐘的預算，20:30 的 `sr_analysis` 會用 python-server（約 1.5 分鐘），要確認當天的 `evaluation_universe_sync`、`candle_gap_detection` 與 `sr_analysis` 三筆都已結束、`job_runs` ⛔ 沒有 `running` 才開始，預計 21:55 前結束；或週末（避開每天 06:30、07:00）。Claude 先把指令寫成 repo 外的暫存腳本
（輸出與 exit code 寫進 `~/.cache/stock_trading/race-logs/<日期>/`），使用者執行完再開新的 session
讀 log 判讀。腳本的寫法見下方「重的步驟與 Claude session」。一次只跑一個套件，例如
`./internal/scheduler/...` 跑完再跑 `./internal/api/handler/`（race 的 compile 結果留在 repo 外的
`GOCACHE`，第二次便宜很多）。

**什麼時候該用**：改到跨 goroutine 共用的狀態時。一般測試抓不到這類 bug——
2026-08-18 曾把 `Scheduler.registeredJobs` 的 map 並發讀寫（`Start()` 寫、
`/scheduler/status` 讀）做到全綠才被 race detector 抓出來，而那種 bug 的實際症狀是
`fatal error: concurrent map read and map write`，**不可 recover，整個 backend 行程會死**。

用法上要先確認 detector 對這個案例真的有效：**先在未修復的版本跑一次、確認報出
`WARNING: DATA RACE`**，再套修復重跑。少了這一步，「跑完是綠的」也可能只代表測試沒壓到
那條路徑。沒有「未修復的版本」時（例如驗新寫的程式），就在 **backend 的複本**裡故意做出一個
race，跑同一個指令確認報出來，再跑正式版（⛔ 不在 repo 裡改壞）。

**改壞的方式要讓兩次存取之間⛔ 沒有任何同步**（鎖、atomic、channel、WaitGroup）。race detector
只看這次實際執行裡兩次存取之間有沒有 happens-before，所以「拿掉一把鎖」或「把寫入移到鎖外」
多半抓不到——2026-11-02 第一次就是這樣報 0：父 goroutine 在鎖外寫完之後，還會經過
atomic store 與同一把 `r.mu` 的上鎖／解鎖，而子 goroutine 是在 `r.mu` 內才讀，寫 → 解鎖 → 上鎖 → 讀
有先後關係。改成**讓 spawn 出來的 closure 一開頭、還沒碰任何鎖就讀**，父 goroutine 在 spawn 之後
鎖外寫（讀到的值拿去做條件判斷，避免被編譯器省掉），兩次存取之間只有 `go` 這個起點，就報出來了。
判讀時也要看報出的讀寫位置**就是注入的那兩處**，並確認複本與 repo 只差注入的部分。

**綠燈的涵蓋範圍**：只代表「這些測試實際產生的交錯裡沒有 race」，⛔ 不等於所有交錯都驗過——
既有測試多半用 channel、atomic 或 WaitGroup 把 goroutine 串起來，某些路徑在測試裡本來就有
happens-before。

### MySQL migration 驗證：`scripts/test-mysql-migrations.sh`

改到 `backend/internal/database/migrations/mysql/` 就要跑這支。dev / live 都用 postgres，
mysql 那份 migration 沒有其他執行路徑（背景見 [`issue.md`](./issue.md) I-054——
2026-08-07 首次實跑就抓到 5 個保留字語法錯誤）。

```bash
scripts/test-mysql-migrations.sh              # 起 MySQL → goose up → 驗 schema → down → 收掉
KEEP_UP=1 scripts/test-mysql-migrations.sh    # 跑完保留 MySQL（可從 127.0.0.1:13306 連進去看）
```

驗證邏輯在 `backend/internal/database/migrate_mysql_test.go` 與
`backend/internal/database/adjuster_mysql_test.go`，用的是與 `cmd/server/main.go`
相同的 `database.RunMigrations` 進入點（migration 是 `//go:embed` 打包的，
從磁碟讀檔的 goose CLI 驗的是另一份東西）。這些測試以 `MYSQL_MIGRATION_DSN` gate 住，
沒設就 skip，所以 `backend/scripts/test.sh ./...` 不受影響。目前有三支：

| 測試 | 驗什麼 |
|---|---|
| `TestMySQLMigrationsUpAndDown` | 完整 up → 驗 schema → 分段 down 到 0（回滾鏈） |
| `TestMySQLMigrationsPreserveCashDividendVolumeFactor` | `062` 的回填在 down→up 重跑時不會動到現金股利的 `volume_factor` |
| `TestMySQLMigrationsRealValuesFitAllColumns` | 欄位寬度裝得下程式碼裡真正的常數（`063`／`064`／`065` 的回歸） |

**新增測試時名稱必須以 `TestMySQLMigrations` 開頭**，否則不符合腳本的
`-test.run 'TestMySQLMigrations'` 過濾條件——測試會被靜靜跳過而輸出看起來完全正常
（postgres 側 2026-08-11 踩過一次）。驗收時要逐支確認 `--- PASS`，不能只看 exit code。

測試共用同一個 MySQL 實例並依序執行，所以每一支都要自己把狀態收回去：
`TestMySQLMigrationsUpAndDown` 要求進來時是空 DB，後面的測試各自 `up` 上去、
結束前 `down` 回 0 或清掉寫入的資料。

**歷史**：`061`～`065` 曾經連續五次改動都沒跑這支，2026-08-12 才補跑（結果全數通過，
migration 無需修正）。這正是把它寫進下方檢查清單的原因。

**兩階段設計與記憶體實測（2026-08-07）**：腳本刻意先在 MySQL 還沒起來時把測試編成執行檔，
編譯器退場後才起 MySQL，再用輕量 container 跑編好的 binary——峰值因此是
max(編譯, MySQL) 而不是 sum。調瘦後（`performance-schema=OFF`、buffer pool 64M）
MySQL 實測佔 **182MiB**（預設值會是 400MB 以上），過程中 host available 低點約 689MB。
腳本開頭會檢查 available ≥ 600MB，不足直接中止而不是硬跑。

### Postgres migration 驗證：`scripts/test-postgres-migrations.sh`

改到 `backend/internal/database/migrations/postgres/` 就要跑這支。

```bash
scripts/test-postgres-migrations.sh              # 起 postgres → up → 驗 schema → 分段 down → 收掉
KEEP_UP=1 scripts/test-postgres-migrations.sh    # 跑完保留（可從 127.0.0.1:15433 連進去看）
```

**dev stack 明明就有 postgres，為什麼還要一個**：dev 的 backend 啟動時**只跑 Up**，
Down 那一半沒有任何執行路徑——017／018 的回滾鏈斷掉就是這樣一直沒被發現的。
要驗 Down 得 down 到 0，那會清光 dev 的資料，是另一個明確動作，不該混進驗收流程。
所以需要一個**可丟棄**的實例。設計與 mysql 版相同（兩階段錯開記憶體、走 embed 的 migration
而非磁碟、專用 compose project、跑完 `down -v`），驗證邏輯在
`backend/internal/database/migrate_postgres_test.go`，以 `POSTGRES_MIGRATION_DSN` gate 住。

除了回滾鏈，它還鎖住一個**只有實跑才驗得到**的性質：migration 060 的
`ck_candles_positive_price` 在 postgres 上是 `NOT VALID`，因為加上去的當下 live 仍有
當時尚未清除的髒資料（見 `database-schema.md` 的 candles 章節）。
`TestPostgresMigrationsToleratePreexistingBadRows` 直接重現那個處境
——先寫一列髒資料再套 060，套得上去才算過。哪天有人「順手」把 `NOT VALID` 拿掉，
會在這裡失敗，而不是部署到 live 才炸。

### 要動 live 資料時的做法

CLAUDE.md 禁止拿 live 做測試資料、migration 驗證與清空資料。少數情況下仍需要修正 live 的
實際資料（例如 2026-08-10 清掉 4 根全零 K 棒），那時：

- **先取得單獨授權**，不要順手夾在其他工作裡做掉。
- **先留底**：把要動的列 dump 成可還原的 SQL。
- **用明確的主鍵，不要用條件式**。`WHERE id IN (…)` 而不是 `WHERE low <= 0`——
  條件寫錯的代價是刪掉真實資料，而主鍵清單在執行前就能逐筆核對。
- **包在交易裡並在 COMMIT 前斷言結果**（例如「違規列剩餘 0」），不成立就整筆回滾。
- **事後核對範圍**：不只看目標消失，也要確認**沒有誤刪**——比對相關標的的總列數變化量、
  以及被刪那天的前後日資料仍在。

> `docker exec` 執行 heredoc 時**一定要加 `-i`**。少了它 stdin 不會進到 container，
> psql 讀到 EOF 直接以 **exit 0** 結束——指令看起來成功，實際上一行都沒執行。
> 2026-08-10 就這樣「刪除成功」了一次，是事後查資料才發現根本沒刪。

### live 由專人操作：給專人的指令怎麼寫

live（2026-11-12 起在新主機，跟 dev 同一台、不同帳號）一律由專人操作。Claude ⛔ 不連 live，只寫出指令與預期輸出，由使用者轉交執行後貼回輸出。

* **live 的資料**：優先用 `pg_dump` 交到 dev 的受限目錄，在 dev 的隔離環境裡查（下一節）。⛔ 不在 live 上跑 SQL；非得在 live 上查時，一律唯讀（`PGOPTIONS='-c default_transaction_read_only=on'`），而且先在 dev 的同一份 schema 上跑過。dev 沒有那份 schema 時，可以從 dump 只還原**結構**（`pg_restore --schema-only -t 表名`，不含任何資料列），塞合成資料試跑。
* **程式參數**（cron、開關、版本、入口）：給唯讀的 docker 指令，只篩需要的鍵，⛔ 不印可能含密碼的環境變數；要比對機密時只印長度或雜湊，或請使用者自己比對。
* **指令的寫法**（三次實際踩過的錯）：
  * ⛔ 指令中間不放 `<…>` 佔位符：zsh 會把 `<` 當成輸入重導向，那一行就不會執行。要替換的值放在開頭的變數。
  * ⛔ 不用 heredoc：從終端機複製時每行可能被補上空白，`EOF` 對不上，zsh 會停在 `heredoc>`。多行的腳本改成 `printf '%s' '…base64…' | base64 -d -i > 暫存檔`，核對 sha256 相符才 `bash` 執行；`-i` 會忽略多出來的空白。
  * **每一行 ≤ 80 字元**：太長的一行會在複製時被折斷，斷在參數中間時，後半行會被當成另一個指令。長的值放進變數，`if` 拆成多行。
  * 交付前在 dev 用相同的原檔（sha 一致）實測，並在 zsh 模擬「每行前後多了空白」的貼上；會改檔的指令要先核對原檔 sha、預先算出新檔的 sha，寫入前比對修改前後的最終設定。

### 在 dev 查 live 的真實資料：作業專用 volume

dev 平常的帳密是公開的，所以 live 的真實資料（users、持倉、交易紀錄）⛔ 不能還原進一般的 dev volume。2026-11-13 第一次照這個做法做（I-131 的查證），可以照著重做：

1. **隔離 override**（放在 repo 外的受限目錄，例如 `~/i131_merge/`，目錄 700、檔案 600，⛔ 不進版控）：
   * postgres、redis 用 `volumes: !override` 改掛作業專用的具名 volume（`stock_trading_dev_i131_pgdata`、`stock_trading_dev_i131_redisdata`），原本的 dev volume 從頭到尾⛔ 不掛載；
   * 所有服務 `ports: !reset []`（⛔ 不能寫 `ports: []`，`ports` 依 Compose 的合併規則是合併的）；
   * 臨時隨機密碼：新 volume 初始化時就讀 override 裡的 `POSTGRES_PASSWORD`，⛔ 不需要 `ALTER ROLE`。override 裡用 `${變數:?}` 引用，密碼本身只放在受限目錄的檔案，由 shell 帶入；
   * 之後要讓應用服務連進來時，backend 的 `REDIS_PASSWORD` 也要換成作業 redis 的密碼，否則會 `WRONGPASS`。
2. **啟動前檢查最終設定**：`docker compose -f docker-compose.dev.yml -f 隔離override config --format json` 在記憶體裡解析，只輸出通過／失敗：每個服務都沒有 port、postgres／redis 只掛作業 volume、最終設定裡沒有原本的 dev volume、密碼不是 dev 的預設值、project 是 `stock_trading_dev`。⛔ 不把 `config` 印出來（會帶出密碼）。2026-11-13 用的是一次性的檢查，還沒有做成 repo 腳本。
3. **啟動後核對**：`docker inspect` 的掛載只有作業 volume；`docker ps` 的 port 欄沒有發布；`ss -ltn` 確認 15432、16379、18080、18001 都沒有在監聽；從主機的 namespace 連 container IP 的 5432 要連不上（rootless 的隔離）。角色和 `pg_hba_file_rules` 記進紀錄（官方 image 的 `POSTGRES_USER` 是 superuser，container 內的本機連線是 trust）。
4. **還原與查詢**：dump 先核對 SHA-256；`pg_restore` 加 `--no-owner --no-acl`，結束碼不是 0 就停下。查詢一律帶唯讀的 `PGOPTIONS`，畫面只輸出筆數、時間範圍、雜湊。兩份 DB 要比對時，用 `copy … to stdout | copy … from stdin` 在兩個 DB 之間傳 `(主鍵, 整列 md5, 時間欄)`，比對在 postgres 裡做，⛔ 不寫成檔案、⛔ 不把大表載進記憶體。
5. **結束**：`docker compose … stop postgres`（⛔ 不用 `down -v`，那會刪掉原本的 dev volume）。作業期間不帶 override 跑了 dev compose 的話，postgres 會換回原本的 volume，真實資料⛔ 不會暴露，但作業會中斷。作業 volume 保持未掛載，不再需要時用 `docker volume rm` 指名刪除。

### live 排程失敗的唯讀查證：`job_runs`＋遮罩過的 log（I-122 的做法）

排程在 live 失敗或 `partial`、要查原因時的做法（I-122，2026-10-30；I-122 已於 2026-11-30 收斂）。全部唯讀，由專人在 live 執行，Claude 只判讀輸出：

* **證據目錄**：每次一個新目錄（例如 I-122 的 `~/i122_evidence/20261030T155430/`，mode 700、⛔ 不進 repo），每一步的輸出都進這個目錄，最後產生 `SHA256SUMS`。每一步都檢查結束碼，任何一步失敗就停下回報，⛔ 不跳過、⛔ 不改寫法重試。
* **E0 環境**：`docker container inspect` 記 backend 的建立時間、image、工作目錄與掛載點；環境變數**只在 docker 的 template 裡篩出要看的鍵**（例如 `LOG_RETENTION_DAYS`、逾時設定），
  其他值⛔ 不離開 docker，⛔ 不得改成印出整份 env。另記 `/app` 的檔名與 `config.yaml` 的 SHA-256，有效值依「環境變數 → 設定檔 → 程式預設」推導；推不出來就記「ENV 未覆寫，實際值待確認」，⛔ 不印設定檔、⛔ 不推測。
* **E1 `job_runs`**：`psql -q -v ON_ERROR_STOP=1` 開唯讀 session（`SET default_transaction_read_only = on`），用 `\copy … TO STDOUT WITH CSV HEADER` 匯出時間範圍內的紀錄（`error` 是安全字串，可以原樣存）與每日彙總。
  `\copy` 必須寫在同一行；⛔ 不能拿掉 `ON_ERROR_STOP=1`——少了它，SQL 失敗時 psql 照樣回 0，「檢查結束碼」就攔不到。
* **E2 log**：`scripts/extract-job-logs.py --windows e1_job_runs.csv --out e2_logs_masked.jsonl --report e2_report.txt`（`python3 -I`）。工具由 E1 推出時間窗
  （每筆非 success 取前後 5 秒，另外每個工作每天取一筆 success 當對照組），自己用 `docker exec … cat` 逐一讀 UTC 日期的 log 檔、檢查結束碼，
  在記憶體裡完成過濾、遮罩（L1 拿掉 URL 的 query；L2 依形狀遮 token、JWT、連線字串與長字串）、序列化與 L3 實值比對（5 個 secret 環境變數**目前**的值與變體都⛔ 不能出現），
  全部通過才寫檔；失敗只印類別與計數、⛔ 不印原文。L3 ⛔ 不涵蓋已輪替的舊值與非環境變數的憑證。迴歸測試 `scripts/test-extract-job-logs.sh`（fake docker，⛔ 不碰 live）。
* **log 檔的日期是 UTC**：`backend-YYYY-MM-DD.log` 涵蓋台北當天 08:00～隔天 08:00，執行當下 UTC 日期的那個檔還在寫入；保留期 `LOG_RETENTION_DAYS`（預設 14 天），要查的日期太舊就已經被輪替刪掉。
* **判讀**：每一種失敗分開記數，⛔ 不把不同的錯誤併成同一類；原因沒有直接證據的寫「待查」、⛔ 不先推定。
* 原本的計畫書（E0～E3 的完整指令、工具的規格與實作備註）：`git show 81deced:docs/plans/i122-live-batch-failures.md`；I-122 的條目原文：`git show 81deced:docs/issue.md`。

### live 主機搬遷：先停寫、再做最終 dump，搬完要比對

2026-11-12 live 從舊 VPS 搬到新主機（I-131，已收斂；比對紀錄見本節最後）。留下的規則：

* **順序**：停掉舊 live 的寫入 → 做最終 dump → 新主機用**那份最終 dump** 還原 → 才啟動新 live。還原用的是哪一份 dump（檔名、SHA-256、建立時間）要當場記下來。
* **搬完要比對，⛔ 不能靠記憶判斷用了哪份 dump**：這次的紀錄寫成「用 11-11 15:42 的舊 dump 還原」，據此推論新 live 缺了約一天的資料，還寫了一份合併計畫書（I-131，改到 v8）。後來用上一節的隔離環境做全表比對，才發現新 live 其實是用停機後的最終 dump 還原的、⛔ 沒有缺口。比對方式：最終 dump 與新 live 的快照各自還原，逐表以主鍵比對整列 md5，分成相同／內容不同／只在舊／只在新。預期的差異要逐項解釋：
  * 只在舊：`job_runs` 被新 live 的保留期清理刪掉的最舊幾天；`zone_key_aliases` 被「每個 zone 只留最近 N 個 alias」的 prune 刪掉的舊 key。
  * 只在新：時間都在新 live 啟動之後。
  * 內容不同：逐欄檢查，要對得上新 live 跑過的排程（例如還原係數重算改 `candles.adj_factor`、主檔同步改 `stock_symbols.last_seen_at`）。
* **log 的封存要放在 14 天輪替的範圍之外**：舊 live 的 log 放在 `~/old_vps_archive/20261112/logs/`，⛔ 不放進新 live 的 `./logs/backend`（新 backend 的輪替會刪掉）。證據目錄搬到新主機的相同路徑，用 sha256 清單核對後設成唯讀。
* 新主機的 live 環境（2026-11-13 查）：對外只有 caddy 一個入口（反向代理到 `stock_trading-backend-1:8080`），backend、python 服務、postgres、redis 都⛔ 沒有發布 host port；live 的 `config.yaml` 跟 repo 相同，沒有用環境變數設定的鍵都是 repo 的預設值。

#### 2026-11-12 搬遷的比對紀錄（I-131，2026-11-13）

結論：新 live 是用舊機**停機後的最終 dump** 還原的，⛔ 沒有資料缺口，原本的合併計畫不執行。repo 外的證據在 `~/old_vps_archive/20261112/i131_compare/`（唯讀；`SHA256SUMS` 本身的 SHA-256 `fff7925d…`：腳本與 SQL、逐表輸出、逐欄差異、輸入指紋）。I-131 的條目與合併計畫書原文見 `git show aec6bbe:docs/issue.md`、`git show aec6bbe:docs/plans/old-vps-data-merge.md`。

**作業資料的保留條件**（I-131 收斂之後仍然有效，⛔ 不因為 I-131 結案就清理）：

* dev 的作業 volume `stock_trading_dev_i131_pgdata`（含 `merge_old`、`merge_live`）與 `stock_trading_dev_i131_redisdata`：原定**保留到 I-122～I-126 的觀察期判讀完成**——I-122～I-126 已在 2026-11-30 全部收斂，條件已滿足，**刪除時點由使用者決定**（volume 裡另有 2026-11-30 交接還原的 `merge_live_1128` 與 `i140_*`，I-123 判讀與 I-140 重播用的）。判讀要用 `merge_old` 查舊機的 `job_runs`（新 live 的保留期清理已經刪掉最舊的紀錄）。判讀完成、而且確認不再需要之後，才用 `docker volume rm` 指名刪除；⛔ 不用 `down -v`。
* `~/i131_merge/live/` 裡的新 live dump（`live_analysis_20261113T104129.dump`，真實資料，目錄 700）：**刪除時點由使用者決定**，Claude ⛔ 不自行刪除。
* I-122 的證據 `~/i122_evidence/20261030T155430/`（`SHA256SUMS` 的雜湊 `2aa614a6…`）、`~/old_vps_archive/20261112/`（舊機的 log 與兩份 dump）、`~/i131_merge/live/obs1119/`、`obs1121/`、`obs1128/`（I-123 的交接檔）：原定保存到 I-122～I-126 全部收斂，條件已滿足，**刪除時點由使用者決定**，Claude ⛔ 不自行刪除。
* `~/i131_merge/creds/` 的臨時密碼與 `isolation.override.yml`：跟作業 volume 一起保留（啟動作業 volume 時要用），一起刪除。

##### 怎麼查的

* **輸入**：舊機最終 dump（SHA-256 `1d9495fd…`，`pg_restore -l` 的建立時間 11-12 16:05:14 台北，pg 16.14）還原成 `merge_old`；新 live 的分析快照（SHA-256 `d5a327f2…`，11-13 10:41:29 台北，pg 16.15）還原成 `merge_live`。兩者 `pg_restore` 都是 rc 0，migration 版本都是 76。
* **環境**：dev compose 加上作業隔離 override（只掛作業 volume `stock_trading_dev_i131_pgdata`、撤掉所有 port、臨時密碼），做法見上方「在 dev 查 live 的真實資料：作業專用 volume」。
* **方法**：51 張表（兩邊的表集合相同）逐表以主鍵比對整列的 `md5(row::text)`；沒有主鍵的表用「整列雜湊＋重複序號」當鍵。舊機那邊只用唯讀連線匯出（鍵, md5, 時間欄），經管線灌進 `merge_live` 的暫存 schema 比對，用完刪除；輸出只有筆數和時間範圍。「內容不同」的列再逐欄計數。2026-11-13 16:06 與 16:35 各跑一次，結果完全相同。

##### 逐表結果（時間是台北；只列兩邊有差異的表，其他 25 張表完全相同）

| 表 | 相同 | 內容不同 | 只在舊 | 只在新 | 只在舊的時間 | 只在新的時間 |
|---|---:|---:|---:|---:|---|---|
| `candles` | 707375 | 55453 | 0 | 910 |  | 11-13 09:05～11-13 10:40 |
| `chip_scores` | 34931 | 33 | 0 | 11 |  | 11-12 22:00～11-12 22:04 |
| `corporate_actions` | 8772 | 18 | 0 | 0 |  |  |
| `delisting_events` | 0 | 265 | 0 | 0 |  |  |
| `delisting_source_snapshots` | 48 | 0 | 0 | 1 |  | 11-13 07:00～11-13 07:00 |
| `event_instances` | 946 | 46 | 0 | 4 |  | 11-12 23:00～11-12 23:01 |
| `event_transitions` | 1884 | 0 | 0 | 18 |  | 11-12 17:00～11-12 17:01 |
| `indicator_snapshots` | 43463 | 1 | 0 | 215 |  | 11-13 09:05～11-13 10:40 |
| `institutional_trades` | 35255 | 220 | 0 | 11 |  | 11-12 22:00～11-12 22:04 |
| `job_runs` | 1470 | 0 | 66 | 28 | 10-13 06:30～10-13 22:00 | 11-12 17:00～11-13 10:40 |
| `margin_trades` | 35248 | 220 | 0 | 11 |  | 11-12 22:00～11-12 22:04 |
| `market_event_detections` | 2670 | 0 | 0 | 24 |  | 11-12 17:00～11-12 23:01 |
| `market_event_states` | 53471 | 0 | 0 | 1810 |  | 11-12 17:00～11-12 23:01 |
| `signals` | 11425 | 0 | 0 | 49 |  | 11-13 09:05～11-13 10:30 |
| `sr_identity_stats` | 1180 | 0 | 0 | 22 |  | 11-12 17:00～11-12 23:01 |
| `stock_sr_daily_candidates` | 1260 | 0 | 0 | 8 |  | 11-12 17:01～11-12 23:00 |
| `stock_sr_decisions` | 1196 | 0 | 0 | 22 |  | 11-12 17:00～11-12 23:01 |
| `stock_sr_model_governance` | 1196 | 0 | 0 | 22 |  | 11-12 17:00～11-12 23:01 |
| `stock_sr_zone_analyses` | 1203 | 0 | 0 | 22 |  | 11-12 17:00～11-12 23:01 |
| `stock_sr_zones` | 18713 | 0 | 0 | 326 |  | （無時間欄） |
| `stock_symbols` | 16470 | 56932 | 0 | 411 |  | 11-13 06:30～11-13 06:30 |
| `zone_instances` | 2405 | 201 | 0 | 41 |  | 11-12 23:00～11-12 23:01 |
| `zone_key_aliases` | 5351 | 54 | 21 | 111 | （無時間欄） | （無時間欄） |
| `zone_relations` | 1023 | 0 | 0 | 10 |  | 11-12 17:01～11-12 23:00 |
| `zone_role_incarnations` | 2433 | 31 | 0 | 40 |  | 11-12 17:00～11-12 23:00 |
| `zone_transitions` | 5809 | 0 | 0 | 83 |  | 11-12 17:00～11-12 23:01 |

完全相同的表：`backtest_jobs`、`backtest_results`、`backtest_trades`、`broker_trades`、`candle_verification_state`、`chip_sync_jobs`、`evaluation_universe`、`goose_db_version`、`group_members`、`market_backfill_jobs`、`portfolio_groups`、`portfolios`、`position_analyses`、`position_transactions`、`positions`、`sr_evaluation_jobs`、`sr_scoring_train_jobs`、`stock_analyses`、`stock_analysis_levels`、`stock_sr_model_metrics`、`stock_sr_regression_results`、`tenant_members`、`tenants`、`users`、`watchlists`。

##### 差異的解釋

* **只在舊**（只有兩張表，都是新 live 的正常行為）：
  * `job_runs` 66 列（started_at 10-13 06:30～22:00）：新 live 11-13 08:50 `pre_market` 的保留期清理刪掉的最舊紀錄。`merge_live` 現存最舊的一列緊接在後。
  * `zone_key_aliases` 21 列（沒有時間欄；`last_seen_at` 10-30 23:00～11-02 23:02）：這些 key 已不再對應任何 zone，但 zone 本身仍在。store 寫入 alias 之後會 prune，每個 zone 只留最近 N 個；新 live 為這些 zone 寫入新 alias（只在新的 111 列）時清掉了最舊的。
* **只在新**：最早都在 11-12 17:00 之後，是新 live 16:28 重啟之後自己寫的。`job_runs` 的分界：`merge_old` 最大 id 5673（11-12 15:02 `sr_zone_verify`）；`merge_live` 的 id ≤ 5673 共 1470 列跟 `merge_old` 逐列相同，5674（11-12 17:00 `sr_analysis`）起才是新 live 寫的。舊機 11-12 的 intraday 55 輪，完成時間跟舊 live 的 log 逐筆相同；11-11 17:00／23:00 的決策是 p4（舊機的程式）。
* **內容不同**（逐欄結果見證據的 `coldiff.txt`），全部對得上新 live 跑過的排程：
  * `candles.adj_factor` 55,453 列、`corporate_actions` 的價格與係數 18 列：11-13 06:30 公司行動同步重算；另有 1 列 candle 的成交量（最後一根 K 棒的收尾）。
  * `chip_scores`、`institutional_trades`、`margin_trades`：分數與 `updated_at`，11-12 22:00 籌碼採集。
  * `delisting_events.last_seen_at`：11-13 07:00 終止上市對帳。
  * `zone_instances`、`event_instances`、`zone_role_incarnations`、`zone_key_aliases.last_seen_at`：11-12 17:00、23:00 的 SR 分析。
  * `stock_symbols`：`last_seen_at` 56,740 列與 `is_listed` 212 列（192 檔 true→false、20 檔 false→true，另有 20 檔改了名稱／ISIN），11-13 06:30 主檔同步。主檔含權證，研判是日常的到期與新發行，與搬遷無關（⚠️ 沒有拿舊機平常每天的翻動量比較）。
* **為什麼會誤判**：搬遷紀錄裡「新機用哪一份 dump 還原」只靠說明、沒有比對；新 live 在 11-12 16:28 重啟（最終 dump 是 16:05），時間上就是用最終 dump 還原後才接上正式 DB。教訓就是上面的規則。

### I-140 的 A／B 重播工具：`backend/cmd/bouncereplay`

盤中 1 分 K `SUPPORT_BOUNCE` 去重規則（A：價位鍵、B：同一檔 15 分鐘）的離線重播。**現行規格與判定條件以本節為準**：T-091 的存證重建輸入、下面「A 的 DB 路徑對帳」的 I-142 候選時間窗、B 狀態不確定與分母完整性；訊號判重本身見 `signal-spec.md`「訊號去重」。I-140 計畫書第 7.3 節是 2026-11 舊窗口（T-091 存證與 I-142 之前）的設計，它的 `last_bar_ts` 截取輸入、「最近 20 筆」對帳與第 20 筆同 `ts` 的未確認⛔ 不適用於 T-091 之後的窗口，只留作舊窗口結果的判讀依據。
程式在 `backend/internal/bouncereplay`（邏輯）與 `backend/cmd/bouncereplay`（入口）；Dockerfile 只 build `cmd/server`，⛔ 不會進 production image。

* **資料隔離**：輸入是 live 的交接資料（1 分 K、`signals`、`intraday_rounds`、`intraday_symbol_runs`），**只**還原進上一節「作業專用 volume」的隔離 PostgreSQL，
  在裡面另建三個 database：來源庫（交接資料，工具用唯讀連線讀）、A 與 B 的重播庫（新建、空的，工具會先跑 migration）。
  **三個名稱都必須以 `i140_` 開頭**，否則工具拒絕執行（防止指向 live 或一般 dev 的資料庫）；A、B 與來源庫不能相同，重播庫的 `signals` 不是空的也拒絕。
  輸出（`precheck.md`、`report.md`、`records.csv`）放 dev 的作業目錄（權限 700），⛔ 不進 repo。工具在隔離 compose 的網路裡執行，⛔ 不發布 port；DSN 由 shell 從受限目錄帶入，工具⛔ 不印 DSN。
* **預定交易日清單**（必填 `-expected-days`，一行一個 `YYYY-MM-DD`，跟 I-123 觀察工具用的清單同一份）：預檢與判定都要求清單上的每一天都有評估、清單外的日期⛔ 不能出現，
  所以缺一整天的資料、或整個窗口是空的，都會判不通過，⛔ 不會只看有資料的那幾天。
* **交接的 log**（必填 `-logs`，precheck 與 replay 都要；一行一則 backend 的 zap JSON）：窗口內的 `intraday round symbols`／`started`／`finished`、`run not created`、
  存證寫入失敗與 `scheduler instance started`（各則的意思見 `yahoo-intraday-integration.md`「DB 以外的證據」）。用來核對分母的完整性（下面），沒有就參數錯誤。
* **自我檢查**跟正式重播用同一份重建的輸入（存證的最後一根，⛔ 不是事後修訂的最終值）。
* **順序**：先 `-mode precheck`（只做輸入的重建、⛔ 不跑引擎；「精確輪次」的比例是覆蓋率的上限，另外檢查預定交易日與分母的完整性），不通過就停下回報；再 `-mode replay`
  （先做保留鎖的自我檢查，A、B 各一次，沒通過就停下）。
* **輸入的重建**（T-091）：有快照存證的列，取最終 1 分 K 裡 `ts < snap_last_ts` 的最後 `snap_bars − 1` 根當前段、接上存下的最後一根，引擎用 `EvaluateOptions.Candles` 評估這一份。分五類：
  重建成功（前段與整份指紋都相符）、**前段被修訂**（前段指紋不符）、**暖身不足**（前段取不滿，⛔ 不算修訂）、沒有存證而指紋相符（T-091 之前的列，輸入本來就一樣）、沒有存證而指紋不同。
  「精確輪次」＝重建成功＋沒有存證而指紋相符；其餘分到輸入已變。**前段相符、整份卻不符**是程式錯誤：⛔ 不歸類、重播報錯停下。
  `Withhold` 照舊看 `last_bar_ts`；cutoff、訊號歸因（候選 `ts`）與 DB 判重的對帳窗口有存證時看 `snap_last_ts`。暖身依根數取（窗口開始之前的最後 120 根，⛔ 不用日曆日）。
* **A 的 DB 路徑對帳**（I-142；引擎直接用 `signal` 套件的身分鍵與 `ListForDedup`，⛔ 不留副本）：⛔ 不比「最近 20 筆」，只比**會影響這一次判重的列**。
  1. 評估前記下兩邊的窗口快照：同一檔、K 棒時間落在（這一輪的最後一根 − 15 分鐘, 最後一根］的列（live 那一邊只取 `created_at` 不晚於 `eval_at`、扣掉這一次自己寫的那一筆）。
  2. 評估後用 A 的候選定窗口（`候選 ts − 15 分鐘 < 列的 ts ≤ 候選 ts`），再用共用的身分鍵（類型、方向、兩位小數的價位）篩出兩邊會擋下候選的列，比這兩個集合；**沒有候選**時 DB 路徑⛔ 不影響分群。
  3. ⛔ 沒有筆數上限，所以⛔ 沒有「第 20 筆同 `ts`」這一類未確認；`data_at`～`eval_at` 之間另有寫入的未確認只看**相關**的寫入（同一檔、`ts` 在候選窗口內、身分鍵相同、扣掉自己寫的那一筆）。保留鎖那一段（前 15 分鐘的送出要對應到重播）照舊，而且⛔ 不把這一次自己的送出算成更早的送出。
  4. 認領 live 的列：只對整秒落盤的列把配對下界放寬到「`data_at` 截到整秒」；`signal_sent` 照常認領，`degraded` 且 `eval_cause` 是 `signal_persist_failed` 的⛔ 不參與配對，其他 `degraded` 證明不了有沒有落盤，配對到的那一筆列為來源不明（注入成外部、該檔進未確認）。
  5. 非目標訊號：B 少寫的 `SUPPORT_BOUNCE` ⛔ 不會改變其他類型的判重，所以⛔ 沒有「最近 20 筆邊界」這類可以解釋的差異。判定只看 **B 狀態確定**的評估：那裡 A、B 有任何差異就是回歸失敗（結束碼 3）；B 狀態不確定期間的差異（重播 B 的異常會讓它跟 A 分歧）只另列筆數、⛔ 不算失敗，重播這一側的執行異常也另列、⛔ 不算差異。補充重播（`-mode fixed`）⛔ 不對帳，也⛔ 沒有通過／不通過的裁決，只列出非目標訊號的送出差異筆數供判讀。
  由來與驗收案例（第 21 筆是有效阻擋列、只差無關類型、相關與無關的併發寫入）見 `git show 28bc416:docs/plans/i142-daily-close-stale-candle-and-dedup.md` 第三節「重播的對帳」與第九節。
* **B 狀態不確定**（T-091）：B ⛔ 沒有 live 可以核對，重播 B 的判重歷史可能跟真正的 B 不同，而且分歧會跨過 15 分鐘往後傳。從**起點**起，這一檔的 B 結果⛔ 不進「B 可裁決」：
  * 起點：非精確輪次（時刻＝`eval_at`）、來源不明的外部訊號（`created_at`；外部日 K ⛔ 不算）、分母的缺口（下面的上界）、重播 B 的異常（`eval_at`）。
    重播 B 的異常＝評估錯誤（行情不足除外），或會改變判重與落盤的降級（`dedup_degraded`、`signal_persist_failed`、未列名的新階段；只影響推播的 `queue_failed` ⛔ 不算）。
  * 收斂：最後一個起點之後連續「15 分鐘＋2 秒」，期間每一次評估都是精確輪次而且**能證明不會送出**（設了 `Withhold`，或重播 B 成功算出⛔ 沒有候選；⛔ 不看 `eval_status`）。
    不確定期間內⛔ 無法證明不會送出的評估本身就是新起點。
  * K 棒判重窗口關卡：每個起點記可能分歧的 K 棒時間上界 R（知道候選 `ts` 的用它、其他用起點時刻），之後的評估要 `snap_last_ts − 15 分鐘 ≥ R*`（R 的最大值）才算數；收斂之後 R* 仍保留。
* **分母的完整性**（T-091，沿用 I-123 的逐輪核對）：每個預定交易日 55 個槽位（09:00～13:30 每 5 分鐘），`scheduled_at` 往下取整到 5 分鐘、差距 < 60 秒才算對上。
  * 逐輪核對 DB（`intraday_rounds`、`job_runs`、`intraday_symbol_runs`）：整輪缺漏、中斷（`job_runs` 停在 running、重啟後被改成 aborted，或其他不是 success／partial／failed／skipped 的狀態）、逐檔列數 ≠ `symbols_total`、`written` 卻沒有評估段、存證寫入失敗，都是缺口；
    等鎖逾時與非 `written` 的列可以證明沒有評估，⛔ 不算缺口。
  * ⛔ 沒有 `intraday_rounds` 的盤中 `job_runs` 依同一個 `run_id` 的 log 歸位（started、等鎖逾時，或帶排定時刻的 symbols）；都沒有就槽位確定不了、擋整窗。
  * 缺口的**受影響標的**只認獨立證據：整輪缺漏用那一輪的 `intraday round symbols`，單檔缺漏就是那一檔，存證寫入失敗用那一則 log 的 `symbol`；⛔ 不用前後輪的聯集。
  * 送出時間的**上界**（B 的起點、A 的未確認期間）依序：那一輪的 finished（log 時刻＋1 毫秒）或 `exec_finished_at` → 同一個實例、時刻大於它的 started 的下一筆持鎖紀錄（started 或 finished）→
    都沒有就⛔ 沒有可驗證的上界，受影響標的的 B 不確定到窗口結束。⛔ 不用 `scheduled_at`／`requested_at` 排序、⛔ 不跨實例。
  * **擋整窗**（⛔ 不產生判定）：受影響標的範圍不明（例如整輪缺漏又找不到 symbols 的 log）、證據矛盾（同一輪 started／finished 實例不同、持鎖區間交疊、槽位對應不到、兩輪對到同一個槽位、多出來的輪次）。
  * 分母用**最壞情況**：實際評估＋缺口裡⛔ 沒有載入成評估的受影響標的。報告列實際與最壞兩個數。
* **結束碼與判定**：0 通過；2 參數或安全檢查不通過；1 其他錯誤（含重建不符）；3 不通過——預檢的覆蓋率上限達不到門檻或完整性擋整窗（⛔ 不進入正式重播）、自我檢查失敗、
  覆蓋率沒達到門檻或對帳有原因不明的不一致（報告⛔ 不輸出 A／B 比較）、**B 可裁決的比例**沒達到同一組門檻（A 通過、B 沒通過時停下回報，由使用者決定延長窗口或接受較低的比例），
  或 B 的回歸檢查失敗（B 的 15 分鐘內重複、資料延遲時有任何送出、B 狀態確定的評估裡非目標訊號 A、B 有任何差異）。
  覆蓋率的分子是「可對帳而且 A 跟 live 一致」，時鐘邊界與 live 評估異常只留在分母；分母是最壞情況。
* **三種口徑**（報告都列）：B 可裁決（＝可對帳而且一致，再扣掉 B 狀態不確定與重播 B 的異常；**I-140 的 A／B 比較數字只從這個口徑取**）、可對帳而且一致（A 的一致性與覆蓋率）、
  全部重播的評估（只當模型估計，⛔ 不用於裁決）。
* **測試**：單元測試（SQLite，含用同一個引擎模擬 live 再重播、應全部可對帳；重建五類、B 狀態不確定與分母完整性的逐案測試）在 `backend/scripts/test.sh` 裡；PostgreSQL 的部分（來源庫的讀取 SQL、
  快照存證欄位與依根數暖身、外部訊號照原樣注入、NUMERIC 精度）用 `scripts/test-bouncereplay-pg.sh`，起拋棄式的 postgres（沿用 `docker-compose.postgres.yml` 的服務定義，但 project、網路、volume 都是這一次專用的、⛔ 不發布 port），收尾只清理這一次建立的資源，⛔ 不會碰到 migration 驗證的資源。

### Redis emission 驗證：`scripts/test-redis-emission.sh`

驗**只有真實 Redis 才驗得到**的語意——目前是 signal emission reservation 的
**Lua 原子 compare-and-delete**，以及盤中 SUPPORT_BOUNCE（B 規則，I-140）的 **Lua 保留**
（四種鍵狀態、同一 token 重試、連線延遲時仍用傳入的 `now` 判斷、存活期＝到期＋寬限；
設計見 [`architecture.md`](./architecture.md)「寫入失敗的一致性契約」的 reservation 那節與「盤中 1 分 K 的 SUPPORT_BOUNCE」）。

```bash
scripts/test-redis-emission.sh                            # 起拋棄式 Redis，跑完即刪
REDIS_TEST_ADDR=host:port scripts/test-redis-emission.sh  # 用既有的（自負隔離責任）
```

**為什麼不併進 `backend/scripts/test.sh`**：那支是**每次都要跑**的基本驗證，
跑在沒有網路相依的容器裡。把外部服務加進去會讓整條驗證需要 Redis 才跑得動。
所以那支整合測試**預設 `t.Skip`**，只有這個腳本會設 `REDIS_TEST_ADDR`。

⛔ **不要把 `REDIS_TEST_ADDR` 指向 live 的 `redis-redis-1` / `trading-net`。**
測試會寫入 key，指到 live 就是拿正式環境當測試資料。
預設模式起的是**拋棄式容器**：獨立 network、**不掛 volume**、跑完即刪，
與 live 和 dev 都不共用資料。

⚠️ **寫這類腳本時的兩個坑**（2026-09-02 都踩過）：

* ⛔ **不要用 `exec docker run`**——`exec` 會讓 shell 被 docker 取代，
  `trap EXIT` 永遠不執行，拋棄式資源就殘留（那次留了一個跑 17 分鐘的容器）。
  改成正常執行 ＋ 保留 exit code。
* ⛔ **資源名稱不要固定**——固定名稱時兩個人同時跑，後啟動者的 `docker rm -f`
  會刪掉前一輪正在用的容器。加 PID／時間戳後綴，並且**只清本輪確實建立的資源**
  （network 與 container 各記一個旗標，否則 Redis 起不來時 network 會漏刪）。

### 用真實資料跑 evaluation：`scripts/run-evaluation.sh`

SR Zone 的 evaluation / decision replay / sweep 要拿**真實的數千根日 K** 才有意義，
單元測試的合成資料取代不了。這支腳本封裝了那條路徑：

```bash
scripts/run-evaluation.sh --symbols 2330,2454              # evaluation
MODE=replay scripts/run-evaluation.sh --symbols 2330,2454  # decision replay（daily confirmation 在這裡）
MODE=sweep  scripts/run-evaluation.sh --symbols 2330,2454  # ATR builder 參數 sweep
OUTPUT=/tmp/r.json MODE=replay scripts/run-evaluation.sh --symbols …  # 結果落檔
```

**預設唯讀、不寫 DB**。資料來源是 live（dev project 沒有這些歷史資料），要寫入必須明確
`WRITE_DB=1` 並會看到警告——CLAUDE.md 規定驗收不得動 live 資料，所以把「不寫」設成預設。
DSN 從 live 的 python-server container 讀，不寫進 repo（密碼不進版控，live 改密碼也不用改腳本）。

**先做小規模預檢再投入完整規模**（2026-08-07 的教訓）：
這條路徑會跑很久，而序列化失敗發生在**最後一步**——曾經整輪跑完才因為一個 `date` 物件
炸掉，前面的運算全部白費。改動後先用 `--symbols 2檔 --limit 400 --replay-max-rows 20`
跑一次（約兩分鐘），確認真實 DB 的型別都過得了 `json.dumps`，再跑完整規模。

**資源特性**（2026-08-07 實測，11 檔 × `replay_max_rows=5000`）：記憶體約 **157MiB**，
受限的是 CPU 與 `replay_max_rows` 而非記憶體。**執行時間請實際量測，不要用本機的等待感推估**
——這個沙箱的 `sleep` 不等比推進 wallclock，且腳本用 `--rm`，容器結束後拿不到
`FinishedAt`。要量時間得自行在呼叫端記錄起訖。

### dev 取得 JWT：每次用新的驗收帳號

需要 JWT 的 dev 驗收步驟一律用這段取得 `TOKEN`（2026-11-03 起；原記於 `issue.md` I-127，已收斂）。

⛔ **不要沿用 dev DB 裡既有的帳號**（例如 `dev@example.com`）：dev 的 volume 會一直沿用，既有帳號的密碼不一定是文件寫的那個——
`dev@example.com` 是 2026-08-19 建的，用 `devdevdev` 登入回 401。而 `POST /auth/register` 對已經存在的 email 只回 **409**、
⛔ 不改密碼，所以「register → 啟用 → login」只在全新的 dev DB 有效，在既有的 DB 會以 401 失敗、看不出原因。

login 的回應碼：**401** ＝ 找不到帳號或密碼不符（查帳號時 DB 出錯也是 401）；**403** ＝ 帳號存在、密碼也對，但不是 `active`。
新註冊的帳號預設 `inactive`、⛔ 沒有 first-user bootstrap，dev 直接改 DB 啟用。先貼上這個函式：

```bash
dev_token() {
  unset TOKEN
  local email="accept-$(date +%Y%m%d%H%M%S)@example.com" pass="devdevdev" code out
  code=$(curl -s -o /dev/null -w '%{http_code}' -X POST localhost:18080/api/v1/auth/register \
    -H 'Content-Type: application/json' -d "{\"email\":\"$email\",\"password\":\"$pass\"}")
  [ "$code" = 201 ] || { echo "dev_token: register 回 $code（要 201）" >&2; return 1; }
  out=$(docker exec stock_trading_dev-postgres-1 psql -U trading -d trading \
    -c "UPDATE users SET status='active' WHERE email='$email';")
  [ "$out" = "UPDATE 1" ] || { echo "dev_token: 啟用帳號失敗（$out）" >&2; return 1; }
  TOKEN=$(curl -s -X POST localhost:18080/api/v1/auth/login \
    -H 'Content-Type: application/json' -d "{\"email\":\"$email\",\"password\":\"$pass\"}" \
    | python3 -c 'import sys,json; d=sys.stdin.read(); print(json.loads(d).get("token","") if d.startswith("{") else "")')
  [ -n "$TOKEN" ] || { unset TOKEN; echo "dev_token: login 拿不到 token" >&2; return 1; }
  echo "TOKEN 長度 ${#TOKEN}（$email）"
}
```

再**單獨**執行 `dev_token`；需要 token 的下一步一律寫成 `dev_token && <下一步>`：

```bash
dev_token && curl -s -H "Authorization: Bearer $TOKEN" localhost:18080/api/v1/scheduler/status
```

- 任何一步失敗（register ⛔ 不是 201、啟用⛔ 不是 `UPDATE 1`、login 拿不到 token）就印原因到 stderr、`return 1`，**後面的步驟⛔ 不執行**；
  開頭先 `unset TOKEN`，失敗時 `TOKEN` 一定是空的，⛔ 不會殘留上一次的值讓後面的步驟靜默沿用。
- 每次會在 dev DB 多留一個 `accept-<時間>@example.com`；dev 的資料可以重來，⛔ 不需要清。同一秒內跑兩次，第二次的 register 會 409、照常失敗停下。
- 2026-11-03 實測（bash、zsh 各一次）：用假的 `curl`／`docker` 跑 register 409、`UPDATE 0`、login 回 401、login 回非 JSON、上一次留有 `TOKEN` 的失敗——都 `return 1`、後面的呼叫⛔ 沒有發生、`TOKEN` 是空的；dev stack 實跑拿到 token、`GET /scheduler/status` 回 200。

### 在可丟棄的 dev database 上做瀏覽器驗收（T-089 的做法）

要在 dev 補合成資料、讓排程照常跑、再用瀏覽器走完整流程時，整段在一個**可丟棄的 database** 上做，結束後整個丟掉。
⛔ 不逐筆刪資料：合成日 K 一存在，排程（SR 分析的身分追蹤、SR 驗證、指標與訊號）就可能用它改動既有的區間、事件與狀態，逐筆刪復原不了。
2026-11-26 T-089 第一次照這個做法做完，紀錄在 `git show c27a8d2:docs/plans/t089-first-usable-trade-plan.md` 第十節。

**切換前**（作業目錄放在 repo 外、權限 700）：

1. **三份服務清單**：`docker compose -f docker-compose.dev.yml --profile worker ps -a --format json`（⛔ 不用 `ps`，它只列在跑的），
   配合 `--profile worker config --services` 整理成「原本在跑」「原本停著」（容器存在、⛔ 不是 `running`）「原本沒有容器」。
   同一個 project 但⛔ 不在這份 compose 的容器（例如別份 compose 留下的 `fake-yahoo`）只記錄、⛔ 不動。
2. **image 回復點**：dev compose 的 project 固定是 `stock_trading_dev`，換 worktree 仍共用同一組預設標籤，在別的 worktree build 會把那份程式蓋進 `latest`。
   build 之前逐一服務記下兩個 ID（兩者可能不同）：容器實際用的（`docker inspect -f '{{.Image}}'`，用它打 `:pre-<案號>`）與 `latest` 原本指向的
   （`docker image inspect -f '{{.Id}}'`）。沒有容器的服務只記後者。
3. **回測雙零**、**Redis 的專用編號是空的**（`redis-cli -n 編號 DBSIZE` 是 0、沒有別的作業在用），並記下要核對的基準（相關標的的最新日 K、各表的最大 id）。

**建立與連線**：

* dev 的應用服務都停下後只啟動 postgres，`CREATE DATABASE 驗收庫 TEMPLATE trading`（範本複製要求來源⛔ 沒有連線）。
* 驗收 override（repo 外、權限 600）只改三個應用服務的 `DATABASE_DSN` 指向驗收庫、backend 的 `REDIS_DB` 用專用編號；啟動前用 `config --format json` 在記憶體裡檢查、
  只印通過／失敗。啟動後核對：`pg_stat_activity` 裡應用服務的連線都在驗收庫、backend 的有效設定是那個 `REDIS_DB`。
* **每一次直接寫 DB 前查 `SELECT current_database()`**，⛔ 不是驗收庫就中止；寫入後核對筆數。上面的 `dev_token` 固定把啟用帳號的 SQL 送到 `trading`，
  切換後要用一份把 `-d` 換成驗收庫的版本（⛔ 不改共用的 `dev_token`），並確認 `trading` 裡⛔ 沒有那個驗收帳號。
* 分析要用到機率模型時，照下方「`SR_SCORING_MODELS_DIR` 沒帶就分析不了」那段，在 override 裡把模型目錄唯讀掛給 python-server。

**瀏覽器（Playwright）**：

* `mcr.microsoft.com/playwright/python:v1.48.0-jammy` 只有瀏覽器、**沒有 Python 的 `playwright` 套件**，要另外 build 一個本機用的 image：
  `FROM` 它、`RUN pip install --no-cache-dir playwright==1.48.0`（版本跟 image 一致，瀏覽器沿用 image 裡的）。
* 容器接 `stock_trading_dev_net`、打 `http://backend:8080`。每一步開新的瀏覽器，用 `add_init_script` 先寫 `localStorage` 的 `trading_token`、`trading_email`、
  `trading_selected_portfolio_id` 再開首頁，畫面元素用 `data-testid` 找；每一步留截圖與畫面文字。
* 要在同一個分頁裡「先失敗、再恢復」（例如停掉 python-server 再啟動）時，在腳本裡等一段時間，由主機端在那段時間裡停、啟動容器。
* 較晚回應的時序⛔ 不在瀏覽器裡驗（不穩定），交給前端元件測試控制。
* **要安全環境的頁面**（帳務寫入要 Web Locks 與 `crypto.randomUUID()`，只在 HTTPS 或 localhost 提供）：`http://backend:8080` ⛔ 不是安全環境，
  寫入按鈕會停用；Chromium 的 `--unsafely-treat-insecure-origin-as-secure` 在一般的 `launch()` ⛔ 沒有生效。改用
  `docker run --network container:stock_trading_dev-backend-1`、打 `http://localhost:8080`（共用 backend 容器的網路，localhost 是安全環境）。
  2026-12-09 T-098 7.2 的驗收這樣做。
* 帶秒的 `datetime-local`：Playwright 的 `fill` 回 `Malformed value`，改用 `evaluate` 直接設值再送 `input` 事件（跟使用者輸入一樣觸發 `bind:value`）。
* 用 `page.route` 模擬回應遺失（`route.fetch()` 讓伺服器照常寫入，再 `route.abort()`）或固定延遲時，⛔ 不用 `times=1`：同路徑的 GET（帶查詢字串）
  也會符合、把次數用掉；在處理函式裡只攔第一個 POST，其他一律 `continue_()`。用 `page.route` 控制的固定延遲是確定的，跟上一條的「較晚回應」不同。
* 兩個分頁要放在同一個 browser context（共用 localStorage 與 Web Locks）。
* 要看某個切點的淨值卡（例如除息日上午）：卡片⛔ 沒有切點參數，用 `page.route` 攔估值的 GET、`route.continue_(url=原網址＋as_of)`，卡片就顯示那個切點的估值；
  其他時點的數字用 API 帶 `as_of` 核對。2026-12-10 T-098 7.4.3 這樣驗除息日 11:00 的缺口。
* Playwright 的 `has_text` 是不分大小寫的子字串比對：用「選項含 SELL」找下拉選單時，名稱含 `oversell` 的 portfolio 下拉選單也會符合；驗收 portfolio 的名稱避開畫面上的關鍵字，或用 `data-testid` 排除。

**新版 image ⛔ 不經過 compose 也可以**（T-098 7.4.3）：只驗一個版本時，在 worktree 用 `docker build -f backend/Dockerfile -t stock_trading_dev-backend:驗收標籤 .` 建，
驗收 override 用 `image:` 指定它；`latest` 從頭到尾⛔ 不變，復原時⛔ 不需要 `:pre-<案號>`，只要照下面的步驟重建容器（`--no-build`），最後刪掉驗收標籤。
worktree 要是乾淨的（`git status --porcelain` 為空），image 才對得上 commit。

**同一個驗收庫換 image、換資料庫（T-098 7.3.3 的回退與備份還原演練）**：

* 驗收 override 用變數指定 image、資料庫與自動 migration（例如 `image: ${T098_IMAGE:?}`、DSN 的庫名 `${T098_DB:?}`、
  `DATABASE_AUTO_MIGRATE: "${T098_AUTOMIGRATE:-true}"`），每次換階段 `up -d --no-build --no-deps --force-recreate backend`，再核對 `pg_stat_activity` 的連線在哪個庫。
* **舊版 image** 用 `git archive 分支 | tar -x -C 作業目錄` 再 `docker build -f 作業目錄/backend/Dockerfile -t 標籤 作業目錄`：只用已 commit 的內容，
  而且⛔ 不經過 compose，⛔ 不會蓋掉 `latest`。
* **舊版接新 schema**：dev 預設 `DATABASE_AUTO_MIGRATE=true`，舊版走套用的路（goose 沒事可做、只記目前版本），⛔ 不會跑「DB 多出較新版本」的檢查。
  要驗 live 回退時的行為，把它設成 `false`（live 的設定），log 要有「database has migrations newer than this image (accepted)」。
* `--force-recreate` 會換掉容器、先前的 log 跟著消失；每次重建前先 `docker logs 容器 > 作業目錄/階段.log 2>&1`，最後一起查 error 與 5xx。
  一定要帶 `2>&1`：`docker logs` 把容器的 stderr 輸出到 stderr，只導 stdout 會漏掉寫在 stderr 的啟動與設定錯誤。
* 在 zsh 裡用迴圈記 image ID 時寫 `"stock_trading_dev-${s}:latest"`（大括號）：`$s:latest` 的 `:l` 會被 zsh 當成變數修飾字，查到的是別的名字。

**復原與丟棄**（成功或中途失敗都要做；服務復原先做、⛔ 不依賴資料丟棄）：

1. 用「一般 compose＋驗收 override＋`--profile worker`」`stop` 停掉驗收期間的所有服務。
2. **image 分兩段標回去**：重建之前，每個服務的 `latest` 先指向 `:pre-<案號>`（容器原本用的 image）；依三份清單、在 dev 平常的目錄（主 repo）用一般設定、一律帶 `--no-build` 重建
   ——原本在跑的 `up -d --no-build --no-deps 服務…`、原本停著的 `up --no-start --no-build --no-deps 服務…`、原本沒有容器的 `rm -f 服務…`（⛔ 不帶 `-v`）；
   重建之後才把 `latest` 標回它原本指向的 ID。⛔ 不用不指名的 `up -d`（會啟動原本停著的服務）。
3. **資料丟棄**：`DROP DATABASE 驗收庫`、`redis-cli -n 編號 FLUSHDB`（⛔ 不用 `FLUSHALL`）。postgres、redis 原本停著時只為這一步暫時啟動，做完照原狀態停回去。
   查詢輸出（驗收庫已不存在、`DBSIZE` 是 0）留在紀錄裡。
4. **核對**：再跑一次 `ps -a`，逐一服務的類別（在跑／停著／沒有容器；`exited` 與 `created` 都算停著）、容器實際用的 image ID、`latest` 的 ID 都跟切換前相同；
   在跑的服務連的是 `trading`；`trading` 的基準逐字相同、回測雙零。⛔ 不相同就停下回報，⛔ 不自己補啟動或停止。通過之後才刪 `:pre-<案號>`。

### T-098 帳務盤點（唯讀 SQL）

`scripts/t098-ledger-inventory.sql` 列出 `docs/plans/t098-portfolio-cash-ledger.md` 第三節第 6 點的兩份清單：
期初切點之後缺待交割列的 BUY／SELL（`settlement_gaps`，跟 `GET /settlements/gaps` 同一個條件），以及已有 `TRADE_CANCELLED` 的原成交與撤銷事件
（`cancelled_trades`）；7.4 起加第三份：預計發放日早於台北今天、未撤銷也未入帳的股利權利（`overdue_dividends`，跟 `GET /dividends` 的 `overdue` 同一個條件）。整份包在 `REPEATABLE READ READ ONLY` 的交易裡、最後 `ROLLBACK`，⛔ 不寫任何資料；只支援 PostgreSQL。

* **什麼時候跑**：現金帳啟用前（盤點既有成交）、以及回退到舊版之後要重升版之前（舊版會漏建待交割、或在已撤銷的標的寫入失敗）。
  缺口逐筆核對：有效成交用「補建待交割」（已實際交割的再確認現金），錯登成交用撤銷；兩份清單核對完、缺口清零之後才恢復正式水位。
* **dev**：先設 `ACCEPT_DB=t098_accept`（可丟棄的驗收庫；⛔ 不對 `trading` 做帳務寫入），再跑
  `docker compose -p stock_trading_dev exec -T postgres psql -U trading -d "$ACCEPT_DB" -X -v ON_ERROR_STOP=1 < scripts/t098-ledger-inventory.sql`。
  live 的指令在啟用時另外給（由專人執行）。
* `scripts/test-cash-ledger-pg.sh` 的 `TestPostgresInventoryScriptMatchesAPI` 會在拋棄式 PostgreSQL 跑前兩個查詢，跟 API 的缺口清單、估值的
  `SETTLEMENT_GAP` 與持股事件帳的撤銷關係互相核對（`TestPostgresDividendInventoryMatchesAPI` 核對逾期股利）；改這份 SQL 時保留「`-- @query 名稱` 開頭、分號結尾」的格式。

### 在 dev stack 上做「as-of 階梯」驗收

要驗的東西**跨越多個交易日**（zone 身分延續、角色翻轉、缺席收攤、事件鏈）時，
單次分析驗不出來，而 dev project 沒有歷史資料。作法是把 live 的日 K 唯讀複製到
dev 的 staging 表，再**依交易日逐階釋出**到 `candles`，每釋出一階打一次分析。
2026-08-19 的 T-048 階段 B 驗收就是這樣做的。

**一、從 live 唯讀取資料**（live 憑證從 container 的 `POSTGRES_USER` 讀，不寫進 repo）：

```bash
docker exec postgres-postgres-1 psql -U trading_username -d trading \
  -c "\copy (select symbol,timeframe,open,high,low,close,volume,amount,ts,adj_factor,vol_factor \
       from candles where symbol='0050' and timeframe='1d' and ts >= '2024-06-01' order by ts) \
      to stdout with csv" > /tmp/0050_1d.csv
```

**二、進 dev 的 staging 表**（不要直接進 `candles`，否則沒得分階段）：

```bash
docker exec stock_trading_dev-postgres-1 psql -U trading -d trading \
  -c "drop table if exists stg_candles; create table stg_candles (like candles including defaults);"
docker exec -i stock_trading_dev-postgres-1 psql -U trading -d trading \
  -c "\copy stg_candles(symbol,timeframe,open,high,low,close,volume,amount,ts,adj_factor,vol_factor) from stdin with csv" \
  < /tmp/0050_1d.csv
```

**三、每一階：釋出 → 分析 → 快照**：

```sql
insert into candles (symbol,timeframe,open,high,low,close,volume,amount,ts,adj_factor,vol_factor)
select symbol,timeframe,open,high,low,close,volume,amount,ts,adj_factor,vol_factor from stg_candles
where (ts at time zone 'Asia/Taipei')::date <= date '2026-07-21'
on conflict (symbol,timeframe,ts) do nothing;
```

```bash
curl -sS -X POST http://localhost:18080/api/v1/sr-zones \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"symbol":"0050","timeframe":"1d","limit":400,"reuse_existing":false}'
```

#### 四個會讓這件事做錯的細節

**交易日是台北日期，不是 `ts::date`。** `candles.ts` 存的是 `16:00Z`＝台北隔日
`00:00`，所以 `2026-08-17 16:00:00+00` 這根的交易日是 **08-18**。切階梯一律用
`(ts at time zone 'Asia/Taipei')::date`，用 `ts::date` 會整批差一天。

**`SR_SCORING_MODELS_DIR` 沒帶就分析不了。** repo 的 `python/models/` 是**空的**，
compose 預設會把它掛進去，於是 `POST /sr-zones` 回 **503「機率模型尚未訓練」**——
看起來像模型壞了，其實是掛錯目錄。啟動 dev stack 時要指到有 `sr_scoring_v4.joblib` 的目錄。

⚠️ 舊主機的做法（指向 live 的 `/opt/stacks/scripts/stock_trading/python/models`）搬到新主機之後⛔ 不能用：那是 live `app` 帳號、權限 700 的目錄，dev 帳號讀不到。
改用 repo 的 I-074 baseline 模型——2026-11-26 T-089 驗收時請 live 專人從 python-server 容器取出 `/app/models/sr_scoring_v4.joblib` 核對，
**跟 `python/baselines/b1_20260901_1d_74350966_5d7ecb10/model.joblib` 是同一個檔**（sha256 `2a91fd8d16ad…`），也就是 live 目前用的仍是 2026-09 那一版。
compose 掛的是目錄、程式讀的檔名是 `sr_scoring_v4.joblib`，所以複製一份改名：

```bash
M="$HOME/dev_sr_models"
B=python/baselines/b1_20260901_1d_74350966_5d7ecb10/model.joblib
mkdir -p -m 700 "$M" && cp "$B" "$M/sr_scoring_v4.joblib"
sha256sum "$M/sr_scoring_v4.joblib"
SR_SCORING_MODELS_DIR="$M" docker compose -f docker-compose.dev.yml up -d
```

live 重新訓練模型之後，這份副本就跟 live 不同了；要跟 live 一致時，照 T-089 的做法請專人用 `docker cp` 取出、核對 sha256 後交到 dev。

**dev 帳號註冊完是 `inactive`，沒有 first-user bootstrap；register 對已經存在的 email 只回 409、⛔ 不改密碼。**
上面打分析用的 `$TOKEN` 照上方「dev 取得 JWT：每次用新的驗收帳號」取得，⛔ 不要沿用 dev DB 裡既有的帳號。

**不要為了這件事重建 image。** `scripts/smoke-dev.sh` 預設會先 `down` 再 build，
Go compile 峰值 RSS 約 420 MiB（搬機前 host 只有 2 GiB；現在約 8GB，但 dev 與 live 同機，build 仍會跟 live 搶 2 顆 CPU）。先確認跑著的 image 已經是
現行程式碼再決定（是的話，只改環境變數時用 `NO_BUILD=1`，見下方「2. 啟動 dev stack 做 smoke test」）——
backend 比對 image 建置時間與 commit 時間，python-server 直接比 md5：

```bash
docker image inspect stock_trading_dev-backend -f '{{.Created}}'
docker exec stock_trading_dev-python-server-1 md5sum /app/http_server.py; md5sum python/http_server.py
```

**寫入失敗是靜默的就要主動查 log。** zone identity 那條路徑寫入失敗只記 warn、
API 照樣回 201，所以每階跑完要看一次：

```bash
docker logs stock_trading_dev-backend-1 2>&1 | grep -i "zone identity"
```

#### as-of 階梯驗收的六條門檻

每一階跑完看 backend log 的 `event identity: zone association` 那筆結構化 log
（它把整次分析的關聯決策拆成欄位），七階跑完再對 DB 跑一次不變式 SQL。
2026-08-19 的 T-048 階段 C 復驗就是照這六條判「過或不過」：

| 門檻 | 來源 | 合格值 |
|---|---|---|
| 事件關聯不到 zone 身分 | log `unmatched_zone_keys` | **每一階都是空的**。非空代表還有沒找出來的成因，不能當已知限制帶過 |
| 終態快照矛盾 | log `invariant_violations` | **恆空**（非空是 `Error` 級別） |
| `carried_from_previous` 讀不到 | log `carried_parse_failed` | **0**。非 0 代表 Python 沒把旗標寫進 `state_json` |
| 終態重生 | `event_instances` 筆數不隨分析次數單調成長 | 同一條鏈不該每次分析多一筆 |
| `from_state` 留白 | SQL（見下） | 誕生以外 0 筆 |
| ZONE scope 事件掛空 zone | SQL（見下） | 0 筆 |

```sql
-- 終態快照矛盾（ended_at 有值但 state / active 沒跟上）
select count(*) from event_instances
 where ended_at is not null and (state not in ('RESOLVED','EXPIRED') or active);
-- transition 說終態、快照卻沒終態
select count(*) from event_instances e
 where exists (select 1 from event_transitions t
                where t.event_uid = e.event_uid and t.to_state in ('RESOLVED','EXPIRED'))
   and e.ended_at is null;
-- from_state 留白（誕生除外）
select count(*) from event_transitions t
 where from_state is null
   and t.id <> (select min(id) from event_transitions x where x.event_uid = t.event_uid);
-- ZONE scope 事件掛空 zone / 指向不存在的身分 / alias 超過每 zone 8 筆上限
select count(*) from event_instances where last_zone_key <> 'SYMBOL' and zone_uid is null;
select count(*) from event_instances e where zone_uid is not null
   and not exists (select 1 from zone_instances z where z.zone_uid = e.zone_uid);
select count(*) from (select zone_uid from zone_key_aliases
                       group by zone_uid having count(*) > 8) s;
```

**`carried_noop` 不是門檻。** 它記的是「carried 事件找不到活鏈，依定案不開新
occurrence」，而 Python 會把**終態**的事件狀態每次分析都重報一次——所以每一條走完
生命週期的鏈，此後每一階都會貢獻一筆，計數只會單調累積（0050 七階累積到 5 筆）。
判讀方式是逐筆去 `event_instances` 對：**對應的鏈應該都已經 `ended_at IS NOT NULL`**；
若有一筆的鏈還活著，那才是問題（護欄擋掉了不該擋的東西）。

#### 重跑階梯前要先把 DB 退乾淨

migration 已經套用過的版本，goose **不會**因為檔案內容改了就重跑。階段 C 復驗時
`zone_key_aliases` 是後來才加進 068 的，dev DB 停在舊版 068，於是 alias 修法整段驗不到。
退版要連 goose 紀錄一起處理，且**全部放在同一個交易**裡——中途出錯整批回滾，
不會留下一半的 schema：

```sql
BEGIN;
DROP TABLE IF EXISTS zone_key_aliases;      -- 068 建的表，順序照外鍵反向
DROP TABLE IF EXISTS event_transitions;
DROP TABLE IF EXISTS event_instances;
DELETE FROM goose_db_version WHERE version_id = 68;
COMMIT;
```

清資料時 `TRUNCATE` 的**所有互相參照的表要寫在同一句**，否則 postgres 直接報
`cannot truncate a table referenced in a foreign key constraint`。`stock_sr_zone_analyses`
的參照方比想像的多（`stock_sr_decisions`、`stock_sr_daily_candidates`、
`stock_sr_model_governance`…），先查一次再寫：

```sql
select conrelid::regclass || ' -> ' || confrelid::regclass from pg_constraint
 where contype = 'f' and confrelid::regclass::text = 'stock_sr_zone_analyses';
```

**`docker exec` 要帶 `-i`**，否則 heredoc 進不了 container，psql 讀到空的 stdin
直接結束——**沒有任何錯誤訊息**，看起來就像指令跑完了但資料一點都沒變。

#### 要驗血緣（SPLIT / MERGE / RESHAPE）就得用每日階距

階距決定驗得到什麼。0050 的**週距**七階跑出 45 個 zone 身分、**血緣邊 0 條**——
隔一週 zone 早就漂到不重疊，直接走「缺席→失格」，2→2 的元件根本組不起來，
於是所有依賴 zone 終止的路徑（事件鏈的 `ZONE_IDENTITY_ENDED` 收攤）一次都驗不到。

換成**每日**階距（2026-07-21～08-18，21 個交易日）並挑會 churn 的標的
（近 60 根日均振幅 7%＋、量能 20M＋），四檔跑出 57 條血緣邊。挑標的的 SQL：

```sql
with pool as (select symbol from candles where timeframe='1d' and ts>='2024-06-01'
               group by symbol having count(*)>=500),
     recent as (select c.symbol, c.high, c.low, c.close, c.volume,
                       row_number() over (partition by c.symbol order by c.ts desc) rn
                  from candles c join pool p on p.symbol=c.symbol where c.timeframe='1d')
select symbol, round(avg((high-low)/nullif(close,0))*100, 2) range_pct
  from recent where rn<=60 group by symbol having avg(volume) > 3000000
 order by range_pct desc limit 15;
```

**不是每檔都會 churn**：同一組跑法裡 `3105` 的 71 個身分全部 ACTIVE、0 條血緣邊。
所以要驗血緣路徑就一次多跑幾檔，不要押單一標的。另外 zone 終止**不等於**
事件收攤路徑被執行到——那個 zone 身上還要有活著的事件鏈，四檔 57 條血緣邊最後只換到
4 次 `ZONE_IDENTITY_ENDED`。

#### 一天不要重複打同一階

⚠️ **這一節描述的是 2026-08-20 之前的行為，現在已經修掉了。**
當時 `age_bars` 的單位是**分析次數**，所以同一階重打一次，active 的事件就多老一根：
復驗時重跑第七階，兩條 `CONFIRMED` 的 `SUPPORT_RECLAIM` 在 candles 一根都沒變的
情況下同時轉 `EXPIRED`。

**現況是「K 棒推進」才老化**，同一根 K 棒重複分析不再讓事件提早 `EXPIRED`，
所以重打同一階已經不會污染老化計數。現況規格見
[`sr-zone-scoring.md`](./sr-zone-scoring.md)「老化的單位是『K 棒推進』」
（原記於 `issue.md` I-077，已收斂）。

判讀**2026-08-20 之前**留下的階梯結果時，仍要把舊行為算進去。

### 在 dev stack 上驗排程類功能

要驗的是**排程本身會不會正確偵測／告警**（而不是某段演算法）時，dev 的預設狀態幾乎一定
不夠用——`docker-compose.dev.yml` 用**獨立的資料卷**，與 live 完全不共用。
**沒有資料時排程會早退或算出空的候選集合，而那看起來像「一切正常」。**
2026-08-28 的 `candle_gap_detection` 驗收（原記於 `todo.md` T-067，已收斂）就是照這套做的。

#### 開始前的四項前置，缺一項就驗不到東西

| 檢查 | 查法 | 不足時 |
|---|---|---|
| 池／清單裡有成員 | `SELECT COUNT(*) FROM evaluation_universe WHERE active;` | 從前端「評估標的池 → ③ 已入池」匯入 selection report。**空池時排程記 `success` / `total=0`，什麼都驗不到** |
| 主檔有那幾檔且 `is_listed` | `SELECT symbol, is_listed, market FROM stock_symbols WHERE symbol IN (…);` | 跑一次 `stock_symbol_sync`（前端排程頁可手動觸發）。**查無主檔的標的會 fail-open 保留但沒有 `market`** |
| 視窗內有足夠資料 | `SELECT symbol, COUNT(*) FROM candles WHERE timeframe='1d' AND ts >= now() - interval '20 days' GROUP BY 1;` | 手動觸發回補（FinMind 5 req/min，135 檔約 26 分鐘；**只驗少數幾檔就先把池縮小**） |
| **dev image 夠不夠新** | `docker exec <dev-pg> psql -tAc "SELECT max(version_id) FROM goose_db_version;"` 對照 `backend/internal/database/migrations/postgres/` 的最大編號 | **重建 image**，見下方「schema migration 上 live 的程序」的同一條 |

⛔ **第四項的失敗模式最隱蔽，而且三個地方都不會報。** migration 是 embed 進 binary 的，
所以 image 的新舊決定 schema 的新舊。2026-08-28 那次 dev image 建於 08-25，
而要驗的表是 08-28 才加的 migration，於是**整張表不存在**，但：

* backend 照樣記 `migrations applied version=<舊的最大值>`——對舊 binary 而言那確實是最新；
* 排程自身的依賴檢查照樣通過（repo 物件非 nil，nil 檢查看不出表在不在）；
* 其他三項前置沒有任何一項會碰到它。

執行時會明確降級（讀取炸在 `relation does not exist` → 該輪收 `partial`），
所以**危險不在「結果看起來正常」，而在啟動與前置檢查都不告訴你原因**——
你會拿到一個 `partial`，然後從前三項前置查不出所以然。

#### 巢狀開關：cron 路徑要兩個都開，手動觸發則不一定

子排程若掛在 parent 排程底下（例如 `candle_gap_detection` 掛在
`evaluation_universe_sync` 尾端），**兩條路徑的生效條件不同，不要混為一談**：

| 路徑 | 生效條件 |
|---|---|
| **自動 cron** | **兩個開關都要開**——子排程的註冊寫在 parent 的 `if parent != nil && parentCfg.Enabled` 區塊裡，parent 沒啟用時子排程根本不會被註冊 |
| **手動觸發 parent** | **會繞過 parent 的 `Enabled`**——parent 的執行函式通常只檢查依賴有沒有注入（`!= nil`），不重新檢查 `Enabled`；尾端照樣呼叫子排程。子排程是否執行**只看自身開關與自身依賴** |

**所以「parent 關、子排程開、依賴齊」時，手動觸發 parent 仍會執行子排程並寫入
`job_runs`。** `candle_gap_detection` 的實際條件與行號見
[`architecture.md`](./architecture.md)「日 K 缺漏偵測」。

⚠️ **`disabled` 沒有啟動錯誤可查**：「已啟用但依賴不齊，不註冊」那類訊息**只在
parent 已註冊、子排程 enabled、但依賴缺一時**才出現——只開子排程開關的話，
照那條訊息排錯會一無所獲。

⚠️ **「不執行、不寫 `job_runs`、沒有痕跡」只成立於兩種情形**：完全沒有手動觸發的自動排程
情境，或**子排程自身未啟用／依賴不足**（此時多半在函式第一行就早退）。照步驟跑卻什麼都
沒發生時，先分清楚自己落在哪一種——否則很容易誤讀成「沒有問題」。

所以：兩個開關都設 `true` → **重建容器**（環境變數只在容器建立時帶入）→ 確認
`/scheduler/status` 該項**不是 `disabled`**。
⚠️ **不要要求它是 `never_run`**——dev 若已有歷史執行紀錄，狀態會是上一輪的結果。
💡 **想在 parent 關閉的情況下只驗子排程**，可以利用上表第二列：開子排程的開關、
把依賴補齊，然後手動觸發 parent。

#### dev 的資料是具名 volume，不會自己還原

改動 dev 的持久化資料（刪 K 棒、寫 state、改池成員）前**先備份，驗完一定要還原**。
三份缺一不可：

1. **要刪掉的那幾列本身**——整列存下來，最保險。
2. **測試涉及標的的既有 state**——**每一檔都要**，包含只當負向案例的那檔；
   它在驗收過程中同樣會被寫入，漏了就還原不回去。
3. **清單／池的完整快照**（`SELECT symbol, active … ORDER BY symbol`）。
   ⛔ **不要只記 `active` 的那些**——測試期間可能「啟用」原本 inactive 的成員，
   只記 active 清單的話還原時不會把它設回 `false`；新匯入的 row 也認不出來
   （備份裡沒有 ＝ 測試期間新增的）。

⛔ **日期比對一律用 `(ts AT TIME ZONE 'Asia/Taipei')::date`**，備份、刪除、還原三處
**用同一個 predicate**，日界線才不會各自為政。理由與 `ts::date` 會整批差一天的說明見上方
「在 dev stack 上做『as-of 階梯』驗收」的同一條。

⛔ **收尾檢查要逐項比對備份，不要用「再跑一次應該是 `success`」當判準**——dev 本來就可能
有其他真實的缺口或不完整資料，那個判準會同時掩蓋「沒還原乾淨」與「本來就有問題」。

#### dev 沒有 FinMind 金鑰，吃 FinMind 的東西在 dev 驗不了

repo 只有 `.env.example`（機密留空），真金鑰在 live scripts 目錄的 `.env`（`/opt/stacks/scripts/stock_trading/`），
**dev 沒有**——所以任何走 FinMind 回補的步驟在 dev 一定失敗。
2026-08-28 的作法是**把歷史 K 棒從 live postgres 唯讀複製過來**，而不是回補。

這不影響驗收效力**只要受測邏輯不經過 FinMind**（那次受測的偵測讀的是「DB 實際日期集合 ＋
TWSE 年度日曆 ＋ 交易所逐檔核對」，三者都不經過它）。代價是還原不能走「自然路徑 upsert
補回」，要改用備份手動處理。

⚠️ **下次要在 dev 驗任何吃 FinMind 的東西之前，先確認金鑰。**

⚠️ **這台 host 約 8GB，dev 與 live 同機**（2026-11 搬機前只有 2GiB，當時起 dev stack 前要先停掉 live stack）：現在起 dev stack ⛔ 不用停 live，
但 build 與整套 dev stack 這類重的作業要排在避開 live 批次的時段（見上方「誰跑、什麼時候跑」列的時段）；記憶體的護欄見下方
「`MEM` 是上限，不是預留」與「container 上限的**總和**也要顧」。

### 字串欄位的寬度：不要訂「剛好夠用」

2026-08-11 同一天內因為這件事失敗了**三次**，全部是同一個型態（SQLSTATE 22001）：

| migration | 欄位 | 原寬度 | 裝不下的值 |
|---|---|---|---|
| 063 | `job_runs.job_name` | 20 | `corporate_action_sync`（21） |
| 064 | `corporate_actions.action_type` | 16 | `CAPITAL_REDUCTION`（17） |
| 065 | `corporate_actions.source` | 32 | `TaiwanStockCapitalReductionReferencePrice`（**41**） |

**兩個教訓：**

**一、寬度要給得寬鬆，特別是值由外部決定時。** dataset 名稱、job 名稱這類字串，
訂一個「剛好夠用」的長度只是在等下一次失敗。`source` 最後取 255。

**二、逐欄測試抓不到下一個欄位。** 064 當時加了回歸測試，但它只把 `action_type`
換成各種常數，**其餘欄位（包含 `source`）寫死成安全的短字串**——所以 065 這次它照樣放行。

正確做法是**用真實的寫入路徑，讓所有欄位同時吃到正式值**：

- 常數集中在 store 層並匯出（`AllCorporateActionTypes()` / `AllCorporateActionSources()` /
  `handler.KnownSchedulerJobs()`），測試與正式程式共用同一份定義。
- 測試走 **repo 的 Upsert**（不是手拼 INSERT），並**遍歷所有組合**。
  見 `TestPostgresMigrationsRealValuesFitAllColumns` 與
  `TestMySQLMigrationsRealValuesFitAllColumns`——**欄寬限制在兩個 engine 上都存在，
  兩份都要有**（mysql 那份 2026-08-12 才補上）。sqlite 不需要：該引擎是 TEXT，沒有長度上限，
  所以 `063`～`065` 也刻意沒有 sqlite 版本的 migration。

**這類失敗特別容易被忽略**：`startRun` 與 `SyncPerSymbolEvents` 的寫入失敗都只記 log
不中斷流程，所以 job 照跑、只是資料沒進去——除非有人去翻 log，否則不會發現。

### ⚠️ log 檔名是 **UTC 日期**，內容時間戳卻是台北時間

`logging.DailyFileWriter.ensureFile()` 用 `now().UTC().Format("2006-01-02")` 當檔名
（保留期清理也用 UTC），而 zap 的 `ts` 走容器的 `TZ=Asia/Taipei`。兩者差 8 小時，
所以：

> **台北時間 00:00–08:00 發生的事，寫在「前一天日期」的 log 檔裡。**

⛔ **早班排程全部落在那個區間**——查它們的 log 時對日期會抓到空檔案：

| 排程 | 台北時間 | log 檔的日期 |
|---|---|---|
| `stock_symbol_sync` | 06:30 | **前一天** |
| `corporate_action_sync` | 06:30 | **前一天** |
| `delisting_reconcile` | 07:00 | **前一天** |
| `pre_market` 之後的（08:50 起） | 08:50～ | 當天 |

**2026-09-09 的實例**：T-071 首輪 07:00 跑完，`grep backend-2026-09-09.log` 得到 0 筆，
內容其實在 `backend-2026-09-08.log`（＝ 2026-09-08 23:00 UTC）。

**查早班排程 log 的正確做法**：兩天一起查，或直接用內容的時間戳過濾。

```bash
# ⛔ **不要用 {8,9} 這種 brace expansion**：容器是 alpine，`sh` 是 busybox ash，
# **不支援**——實測會原樣當成檔名，回 "No such file or directory"。兩個檔名寫全。
docker exec stock_trading-backend-1 sh -c \
  'grep -h "<訊息>" /app/logs/backend/backend-2026-09-08.log \
                   /app/logs/backend/backend-2026-09-09.log'
```

ℹ️ **`job_runs` 沒有這個問題**：那是 DB 欄位（UTC 存、查詢時 `+ interval '8 hours'`），
與 log 檔名無關。混用時要記得兩者的「日界線」不同。

### 在 dev stack 上驗終止上市對帳（`delisting_reconcile`）

2026-09-08 照這個做過一次（原記於 `todo.md` T-071 的「dev 驗收操作清單」，2026-11-03 收斂；原文見 `git show b9cf198:docs/todo.md`）。
規格見 `architecture.md`「終止上市對帳」與 `database-schema.md` 的 `delisting_events`。⛔ 不需要停 live——只起 backend 要的服務：

1. **起 dev**：

   ```bash
   DELISTING_ENABLED=true STOCK_SYMBOLS_TIMEOUT_SEC=900 SERVICES=backend scripts/smoke-dev.sh
   ```

   * image 已經是現行程式時再加 `NO_BUILD=1`（見下方「2. 啟動 dev stack 做 smoke test」）。
   * `DELISTING_ENABLED` 只決定 **cron 要不要註冊**，手動端點一律可用；環境變數只在建立容器時帶入，改了要重建容器。
   * `STOCK_SYMBOLS_TIMEOUT_SEC=900`：盤中連續請求時 ISIN 端點會被節流（`architecture.md`「終止上市對帳」）。
2. **確認 migration 夠新**（migration embed 在 binary 裡，image 舊了就驗不到）：
   `docker exec stock_trading_dev-postgres-1 psql -U trading -d trading -tAc "SELECT max(version_id) FROM goose_db_version;"` 要 ≥ 76。
3. **取得 token**：上方「dev 取得 JWT：每次用新的驗收帳號」的 `dev_token`，成功才往下做。
4. **前置**：`POST /api/v1/scheduler/stock-symbol-sync/run`，等 `job_runs` 最新一筆 `stock_symbol_sync` 是 `success`
   （ISIN ⛔ 不吃 FinMind，dev 沒有金鑰也跑得動）。⛔ 沒有它，對帳整輪 `failed`（`delisting_reconcile:stock_symbol_sync_not_ready`）。
5. **觸發對帳**：`POST /api/v1/scheduler/delisting-reconcile/run` → `202`、`accept_shrink:false`；立刻再打一次要 `409`，而且⛔ 不寫 `job_runs`。
6. **判讀**：

   | 項目 | 標準 |
   |---|---|
   | 事件 | `missing_from_source_at IS NULL` 的筆數＝log 的 `event_rows`（⛔ 不是全表 `COUNT(*)`——missing 事件永久保留；⛔ 不寫死 265，官方名單會成長） |
   | 快照 | `delisting_source_snapshots` 最新一筆 `accepted` |
   | `job_runs` | `symbols_total`＝當日 CSV 的 distinct 代號數（⛔ 不是事件筆數）、`symbols_failed = 0`；狀態依 `architecture.md`「對帳分類」的 `partial` 條件 |
   | log | `docker compose -p stock_trading_dev -f docker-compose.dev.yml logs backend \| grep "delisting reconcile completed"` 有方向一與方向二的完整計數，方向一總和＝`event_rows` |
   | 預期案例（2026-09 的名單與主檔；名單或主檔變了要重新推導） | `2867` 的 `delisted_date = 2026-09-01`、`delisted_event_id` 指向同代號同日期且仍 active 的事件；`2301`／`2432`／`6423` 兩欄都是 `NULL`，`2432` 記 B ⛔ 不是 C |
   | 排程頁 | `GET /scheduler/status` 的 `delisting_reconcile` ⛔ 不是 `never_run`；沒帶 `DELISTING_ENABLED=true` 時 `stale=false`（未註冊不套門檻）是正確的 |

   預期案例用這段查（provenance 要連事件一起看；只驗日期⛔ 不能證明）：

   ```sql
   SELECT s.symbol, s.is_listed, s.delisted_date, s.delisted_event_id,
          e.delisted_date AS ev_date, e.missing_from_source_at
     FROM stock_symbols s LEFT JOIN delisting_events e ON e.id = s.delisted_event_id
    WHERE s.symbol IN ('2867','2301','2432','6423') ORDER BY s.symbol;
   ```
7. 驗完 `down`（⛔ 不帶 `-v`）。

### live 的設定：`env_file` 注入，⛔ 不再經過 `export`

（I-132；live 2026-11-13 起，repo 範本 2026-11-16 同步。）backend 的設定有三個來源，compose 檔的 backend 用 `env_file`（**絕對路徑**、`required: true`）直接注入：

| 來源 | 內容 | repo 範本 | live |
|---|---|---|---|
| scripts 目錄的 `.env`（權限 600） | 應用設定：機密、開關、cron、各功能的參數 | `.env.example`（機密留空、開關一律 `false`、數值與 cron 是程式的預設值） | `/opt/stacks/scripts/stock_trading/.env`（19 個鍵） |
| Redis stack 的 `.env` | 只有一行 `REDIS_PASSWORD` | 建法見 `docker-compose.redis.yml` 的檔頭 | `/opt/stacks/scripts/redis/.env` |
| DB 憑證 | DSN | 範本寫死 dev 的 `trading:trading`（主機專屬的結構另案，`todo.md` T-082） | `trading-go.env`（`format: raw`） |

- ⛔ **live 用的 compose 檔不是 repo 的 `docker-compose.yml`**：`deploy.sh` 跑的是 `-f ./compose.yml`（`/opt/stacks/scripts/stock_trading/compose.yml`，
  **手動維護的副本、不在版控**），只有 `--project-directory` 指向 build 目錄（另一份 git checkout）。repo 那份是範本：複製到 scripts 目錄、
  命名為 `compose.yml`，把 `env_file` 的 `/path/to/…` 改成實際路徑。
- **`environment:` 只留固定的服務連線設定**（範本：`DATABASE_DRIVER`、`DATABASE_DSN`、`REDIS_ADDR`、`SERVER_PORT`、`PYTHON_SERVICE_URL`、`GIN_MODE`、`LOG_DIR`、`LOG_RETENTION_DAYS`）。
  **同一個鍵只能放一處**：`environment:` 的優先順序比 `env_file` 高，兩邊都有時 `.env` 的值會被**靜默蓋掉**。範本的重複由 `scripts/test-deploy-sh.sh` 擋。
- ⚠️ **live 跟範本的差異**：live 的 `.env` 只有 19 個鍵（2026-11-13 從 `environment:` 搬過去的那些），其他設定（例如 `YAHOO_RATE_LIMIT`、
  `CANDLE_GAP_DETECTION_*` 的細項）還留在 live `compose.yml` 的 `environment:`，帶 compose 的預設值。在 live 改一個鍵之前，先確認它在哪一處
  （只看鍵名、⛔ 不印值，例如 `grep -c '^KEY=' .env`、`grep -c ' KEY:' compose.yml`）。
- `env_file` 一定要用絕對路徑：相對路徑是相對於 **project directory**（`deploy.sh` 用的是 build 目錄）解析，⛔ 不是 compose 檔所在的目錄（Compose v5.7.0 實測）。
  `path`／`required` 的長寫法需要 Compose 2.24 以上；live 與 dev 都是 v5.7.0。
- compose 檔裡⛔ 沒有必填的 `${…:?}`：在 scripts 目錄手動執行 `docker compose ps`／`logs` 不必先帶任何變數。⛔ 不要用 `docker compose config`：
  它會把機密整份印出來（範本的 `dc.sh` 會擋）。
- **`.env` 的寫法**依 compose 的 dotenv 規則（2026-11-16 實測，寫在 `.env.example` 的開頭，由 `scripts/test-deploy-sh.sh` 驗證）：
  - 沒有引號或用雙引號的值，`$X`／`${X}` 會用**執行 docker compose 的那個 shell 的環境變數**展開（沒設定的展開成空字串、⛔ 不報錯）；
  - 沒有引號的值，` #` 之後是註解、前後的空白會被去掉；有引號的值整段照收；
  - 值裡有 `$`、`#`、引號或前後空白，用**單引號**包起來（照字面讀）。`config` 的輸出把 `$` 寫成 `$$`，container 拿到的是一個 `$`。
  - 空值（`KEY=`）等於沒設定：backend 退回 `backend/config.yaml` 的預設值。
- **backend 啟動時檢查設定契約**（I-132 的 E）：production（`APP_ENV` 沒設定就是 production）缺必要的設定、或用了 repo 裡公開的範例值，
  在連 DB 之前就以非 0 結束，log 只寫「鍵名:規則代號」。規則見 [`architecture.md`](./architecture.md)「設定契約」。

#### 新增設定鍵（例如排程開關）要改的地方

| 檔案 | 動作 |
|---|---|
| `backend/config.yaml`、`config.go` 的 `SetDefault` | 預設值 |
| `backend/internal/config/contract.go` | 有格式或範圍要求時加規則（`docs/architecture.md`「設定契約」的表也要更新） |
| `.env.example`（repo 範本） | 加鍵與說明；開關預設 `false`；⛔ 不加進範本的 `environment:` |
| `docker-compose.dev.yml` | dev 要用的話加進 backend 的 `environment:` |
| **live 的 `/opt/stacks/scripts/stock_trading/.env`** | 要在 live 生效就加在這裡，⛔ 不加進 live `compose.yml` 的 `environment:`（兩邊都有時 `environment:` 贏） |

⚠️ **例外：`BACKTEST_MAX_SYMBOLS`（回測的標的數上限；I-137）是 backend 與 python 兩個服務共用的設定**。Go 建任務時與 python 執行時都檢查，
兩邊的預設值相同（`scripts/check-backtest-contract.py` 比對）。live 的 compose 裡 python 兩個服務⛔ 沒有 `env_file`，所以**只改 `.env` 會讓
Go 與 python 判定不一致**。live 目前只用預設值（20）；要改的話，backend 的 `.env` 與 python 兩個服務的 `environment:` 要一起改、一起部署。
dev compose 已讓三個服務都從同一個變數帶入（`BACKTEST_MAX_SYMBOLS=2 docker compose -f docker-compose.dev.yml up -d …`），供非預設值的驗收。

以前的寫法（`deploy.sh` 範本加 `export`、compose 的 `environment:` 加 `${KEY}`）已經作廢。那種寫法只會把 `environment:` 有宣告的變數帶進容器，
漏宣告的 `export` 被**靜默丟掉**：2026-09-08 T-071 的 `DELISTING_ENABLED`、2026-11-02 I-123～I-126 的 `JOB_RETRY_*` 都是 live 的
`compose.yml` 漏了鍵，開關等於沒開；dev 也踩過（`STOCK_SYMBOLS_TIMEOUT_SEC` 在 shell export 了，容器裡是空的）。`env_file` 會把檔案裡
每一個鍵都帶進去，這類漏鍵⛔ 不會再發生；新的陷阱是上面的「同一個鍵放兩處」。

**部署後的確認方式**（⛔ 不要只看 deploy.sh 改了就當作生效）：

```bash
docker exec stock_trading-backend-1 sh -c 'echo $<VAR>'   # 要印出設定值
```

再看 `GET /scheduler/status` 該 job **不是 `disabled`**——是的話就是變數沒進容器。
現況也記在 memory 的「排程狀態看容器 env」。

**任何會重新啟動 backend 的部署，都要確認 Redis 有連上**：看**這一次啟動**的 Redis 狀態行（上一筆 `shutdown signal received`
之後、這次 `server starting` 之前），要是 `redis connected`。⚠️ 它⛔ 不是緊接在 `server starting` 之前——例如 2026-11-03 的正常啟動是
`redis connected` → `yahoo intraday enabled` → `job retry config` → `scheduler started` → `server starting`。
C 的 image（2026-11-16 起）連不上時會記 `redis connect failed after retries` 並結束、container 反覆重啟，部署腳本範本的 readiness 也會失敗。
舊的 image 則是記 `redis connect failed, cache disabled`，這次啟動之後 Redis 整個停用（見本檔「live 的 Redis」），
訊號⛔ 不會標 degraded，`job_runs` 可能一切正常——只看開關與 job 狀態查不出來。
**2026-11-02 實例（Redis）**：I-123～I-126 上 live 時 backend 啟動 3 次都是 `NOAUTH`，開關的三項確認都通過，
Redis 卻從 11-02 17:39 停用到 11-03 10:58 才在下一次重啟時恢復。

### 只改 live 的環境變數：只重建 backend，⛔ 不跑 live 的 `deploy.sh`

2026-10-28 晚間兩輪後移時用過的做法（原記於 `todo.md` T-075，已於 2026-11-03 收斂）；2026-12-02 T-093 把 `sr_analysis`、`evaluation_universe_sync` 移到 19:00／19:30、2026-12-04 再把 `sr_analysis` 移到 20:30（T-093 v1.4）也走這條路（時刻表見 `architecture.md`「平日收盤後批次的時間」）。
適用於 **image 不變、只改環境變數**（例如排程時間）；要改程式就要 build 新 image，⛔ 不適用。

- ⛔ **不跑 live 的 `deploy.sh`**：它會 `git pull`、`down`、`up --build -d`，等於整套停下、拉最新程式重新 build。
- **改法**：使用者改 live scripts 目錄的 `.env`（或那個鍵所在的 `compose.yml`，見上方「live 的設定：`env_file` 注入」；同一個鍵只能放一處），
  在 scripts 目錄只重建 backend：`docker compose -f ./compose.yml --project-directory "$PROJECT_DIR" up -d --no-build --no-deps backend`
  （`PROJECT_DIR` 是 build 目錄）。2026-11-13 之後⛔ 不需要先載入任何變數：compose 檔沒有必填的 `${}`，設定由 `env_file` 注入。
- **重建前**（唯讀）：
  - 容器的 image（`docker inspect` 的 `.Image`）要等於 `stock_trading-backend` 這個 tag 的 image（`docker image inspect` 的 `.Id`）。
    不同時 `--no-build` 會順便換程式，⛔ 不做。
  - 記下排程鍵（`*_CRON`／`*_ENABLED`），以及「其餘整份 env」的 sha256（⛔ 不印其他 env 的值）。
- **重建後**：image 不變；排程鍵只差預期的那幾個；其餘 env 的 sha256 與重建前相同（金鑰沒變空、開關沒被改掉）；
  log ⛔ 沒有 `cron register failed`。任一項不符就還原兩個檔，用同樣方式重建。
- **時段**：任何排程前後 10 分鐘內⛔ 不重建（cron ⛔ 不補跑錯過的觸發）。
- **沒有正在跑、也沒有排定要跑的工作**：重建會中斷正在跑的 job；自動重跑的計時器只在記憶體裡，重建之後就沒了，cron 也⛔ 不補跑。所以重建前還要確認：
  - `job_runs` ⛔ 沒有 `status = 'running'` 的列（唯讀查詢；手動觸發的也在裡面）。只看時間差⛔ 不夠：公司行動同步整輪最多 45 分鐘、
    `evaluation_universe_sync` 約 27 分鐘，晚間的 SR 分析也會跑一段時間。
  - ⛔ 不在當天主檔同步、公司行動同步、終止上市對帳的排程時刻（live 06:30、07:00；主檔與終止上市對帳每天都跑，含週末）
    到 `JOB_RETRY_CUTOFF`（live 08:45）之間重建。自動重跑只由排程觸發的失敗排定（手動觸發的失敗⛔ 不排），
    最晚起跑時刻＝截止時刻－該 job 的整輪預算－保留時間，所以過了截止時刻就⛔ 不會有待跑的重跑。
  - 這段時間內⛔ 不能用 log 判斷還有沒有待跑的重跑：排定之後同一個 job 先成功（例如手動補跑），計時器會被靜默取消、⛔ 不記 log，
    最後一則重跑訊息仍是 `自動重跑已排定`。
- **改排程時刻（`*_CRON`）之後要同步 `deploy.sh` 的 `DEPLOY_WINDOWS`**（T-094）：可部署時段與恢復期限要避開新的觸發時刻（下一個排程之前），⛔ 不然部署閘門會放行到排程中間。
- **改排程時刻（`*_CRON`）時的切換窗口與漏跑**（T-093）：
  - **可以切換或還原的時刻**（同時滿足上面的條件）：平日 14:05～14:50、15:12～15:50（後者要當天的 `daily_close`、`sr_zone_verify` 已成功）——當天的舊時刻還沒觸發，
    改完只照新時刻跑一次；或平日 23:20 之後到隔天 06:20、週末——隔天才照新時刻。⛔ 不在平日 15:50～20:40 之間改（舊時刻可能已經跑過、新時刻又會再跑，或當天整輪漏掉；20:40 是 20:30 `sr_analysis` 之後 10 分鐘）。
  - **逐支判定**（每次改完、backend 重建好之後，每一支各自判斷）：設 T 是**目前生效的 cron** 下這一支當天的觸發時刻、t 是重建好的時刻。
    t < T：當天還會觸發，⛔ 不用補（若當天已在另一個時刻跑過就是重跑：`sr_analysis` 以「已分析過今日 K 棒」全部跳過，`evaluation_universe_sync` 多數標的以「今天已有日 K」跳過，無害）。
    t ≥ T：看當天這一支的 `job_runs`——沒有紀錄、`partial`、`failed`、`aborted` → 手動補跑一次（兩支都會跳過已完成的部分；補跑仍不成就停下查明，⛔ 不再重試）；
    `success` → ⛔ 不用補，但 `sr_analysis` 要看 log 的 `sr analysis done` 的 `analyzed` 與每一筆 `sr analysis skipped` 的原因（全部跳過也會記 `success`）。
    `candle_gap_detection` 只有已知的 `2867` `partial`（`issue.md` I-113）⛔ 不用補；其他異常就手動補跑 `evaluation_universe_sync`（尾端會接著跑缺漏偵測）。
  - 補跑的端點：`POST /scheduler/sr-analysis/run`（不帶 `with_chip`）、`POST /scheduler/evaluation-universe-sync/run`；部署或回滾越過恢復期限、漏了 15:00 收盤批次時用
    `POST /scheduler/daily-close/run`（完整的 `RunDailyClose`，尾端照樣跑 `sr_zone_verify`；T-094）。後者要在 22:00 籌碼採集前結束；前者要在 23:00 含籌碼那輪之前結束（兩輪共用執行所有權）。
  - 跟新 image 一起上時：**先**只切 `.env`（只重建 backend，⛔ 不 build；時段與 `running` 的檢查緊接在重建之前），切換成功**之後**才跑 `./deploy.sh` 上新 image。
    兩步可以在同一個部署窗口（2026-12-04 T-093 v1.4 的切換接著部署 `8b18e53`，rc 0）。
    ⛔ 不「改完 `.env` 直接跑 `./deploy.sh`」：`deploy.sh` 在 `down` 之前記下**納入比對的鍵**（這一次 compose 交給 backend 的鍵：兩個 `env_file` 加上
    `compose.yml` 的 `environment`）在容器裡的值的雜湊、部署後再比；這些鍵只在 `.env` 改了值、還沒進容器，部署後驗證就不成立（rc 3），而 `--rollback` 只換回 image、⛔ 不還原 `.env`。
    已經從 compose 設定移除的鍵⛔ 不在這一次的比對範圍，它的差異不會讓 rc 3，要另外確認。改的是排程時刻時，閘門的時段照的是改之前的 `DEPLOY_WINDOWS`，
    要先切 `.env`、再看 `DEPLOY_WINDOWS` 要不要同步，最後才部署。
- ⚠️ **2026-10-28 的載入指令已經作廢**：當時從 live 的 `deploy.sh` 用 `eval "$(LC_ALL=C grep -aE '^(export [A-Z_]+|PROJECT_DIR)=' deploy.sh)"`
  載入 `export` 的設定；2026-11-03 起 `REDIS_PASSWORD` ⛔ 不是 `export X=` 的寫法，照抄會讓它變成空的，2026-11-13 起設定也都不在 `deploy.sh` 了。
  ⛔ 不要再用。（當時另一個坑：live 的 `deploy.sh` ⛔ 不是有效的 UTF-8，GNU grep 要 `LC_ALL=C grep -a` 才會輸出。）

### 部署腳本：失敗即停、build 之後才 down（`deploy.sh` 範本）

repo 的 `deploy.sh` 是範本（I-132 的 A3，2026-11-16）：複製到 scripts 目錄，填 `PROJECT_DIR`（build 用的 git checkout）、`DEPLOY_BRANCH`、
`REDIS_ENV_FILE`，以及查回測狀態用的 `DB_CONTAINER`、`DB_USER`（T-084；`DB_NAME` 預設 `trading`）、migration 用的 `BACKUP_DIR`（權限 700）與 `TRIAL_PG_IMAGE`
（跟 live 的 PostgreSQL 同一個主版本、主機上已經有的 image；T-087）。scripts 目錄要有 `compose.yml`（範本 `docker-compose.yml`）與 `.env`（範本 `.env.example`）。⛔ 不再 `export` 任何設定。
同目錄的 `dc.sh` 範本是手動操作 compose 的小幫手（固定帶跟 `deploy.sh` 相同的參數、擋下 `config`、會改變狀態的子指令要加 `--yes`）。
⚠️ **live 的 scripts 目錄⛔ 沒有裝 `dc.sh`**（2026-11-30 實查）：給 live 的手動 compose 指令要寫成
`DC=(docker compose -f compose.yml --project-directory "$PD")`、`"${DC[@]}" …`（跟 `deploy.sh` 相同，project 名稱才會是 `stock_trading`）。

**live 的 `deploy.sh` 現況**（2026-12-03 16:55 換上 T-094 版；換檔紀錄在 `git show 1095500:docs/plans/t094-deploy-gates-and-post-checks.md` 第八節，前一版 2026-12-02 的在 `git show 2962099:docs/plans/t087-migration-in-deploy.md` 第七節）：
* SHA-256 `f0462b149898…`：`init` `df7d872` 的範本（`3a569100…`）只改「要填的值」的 6 行（跟前一版相同）——
  `PROJECT_DIR="/opt/stacks/deploy/stock_trading/build/stock_trading/"`、`DEPLOY_BRANCH="init"`、`REDIS_ENV_FILE="/opt/stacks/scripts/redis/.env"`、
  `DB_CONTAINER="postgres-postgres-1"`、`DB_USER="trading_user"`、`BACKUP_DIR="/opt/stacks/deploy/db-backups"`；`DB_NAME`（`trading`）、`TRIAL_PG_IMAGE`（`postgres:16-alpine`）用範本的預設值。
* 前一版（T-084＋T-087＋T-092，`8baf84f041c7`）備份在同目錄的 `deploy.sh.bak-202612031655`；更早的 `deploy.sh.bak-202612021612`（`abcf1c019b25`）⛔ 沒有 migration 的步驟，換回去之後只能在⛔ 沒有待套用的 migration 時拿它部署。
* `.deploy-last` 從 2026-12-04 第一次用 T-094 版部署起就有了，一般回滾用 `./deploy.sh --rollback`；`--run-id` 只在清單的歸屬不明時用（見下方「部署閘門、回滾清單的歸屬與部署後驗證」）。
* **T-094 版的實機紀錄**：
  - 時段閘門的反證：2026-12-03 17:03、17:05 時段外跑 `./deploy.sh`，停在 pull 之前（rc 1、⛔ 沒有寫 `.deploy-last`、狀態檔不變）。
  - 第一次部署：2026-12-04 14:11（run_id `20261204T061126Z-342e05`）`03b364e` → `8b18e53`，rc 0；同一個窗口先跑了 T-093 v1.4 的 `.env` 切換，設定鍵的雜湊前後都是 `beaf3b5d3a5d`。
  - 第二次：同日 15:13（run_id `20261204T071320Z-8e9df4`，`1-5 1512-1550 1850 after_close` 的窗口）`8b18e53` → `199cd5e`（I-142），rc 0。
  - 兩次的摘要（版本、三個 image、migration、設定鍵雜湊、前端入口、時段）跟手寫的部署前後確認（部署前 live 與遠端 `init` 的版本、部署後的版本、`SR_ANALYSIS_CRON`、`scheduler started`、`panic`／`cron register failed`）都對得上，部署後驗證都是警告 0；T-094 依此收斂（2026-12-04）。
* 備份目錄 `/opt/stacks/deploy/db-backups`（`app`、700）。scripts 目錄的狀態檔：`.deploy.lock`（部署鎖）、`.deploy-rollback`（回滾清單）、`.deploy-dbcheck`；
  套用過 migration 才有 `.deploy-db-after`；出現 `.deploy-incomplete` 表示上一次部署或回滾沒有完成（見下方「回滾」）。
  T-094 版起另有 `.deploy-last`（最近一次部署進行到哪一步）與 `.deploy-history`（部署紀錄，追加）；見下方「部署閘門、回滾清單的歸屬與部署後驗證」。
* 範本改版之後，live 的檔照同一個程序重做：範本與新檔的 SHA-256 重算、6 行逐一替換（每行剛好 1 行）、先用暫存檔試跑 `--preflight` 再換檔，換之前先備份。
  只改註解的範本改版⛔ 不用重做（例如 2026-12-04 T-094 收斂時把註解裡的計畫書節次改指本檔），等下一次有實質修改時一起換；live 的檔仍是上面記的 `df7d872` 範本。
* ⚠️ **已知限制**（T-092 實作複審時發現，⛔ 沒有改）：`deploy.sh` 會繼承操作者 shell 的 `COMPOSE_PROJECT_NAME`（compose 讓它優先於資料夾名稱），⛔ 沒有擋。
  live 的 project 名稱來自 build 目錄的資料夾名（`stock_trading`），在 live 執行 `deploy.sh` 之前⛔ 不要設這個變數。

流程（任何一步失敗都回傳非 0，而且在 `down` 之前就停下；錯誤訊息⛔ 不帶機密）：

1. **preflight**（都在 `git pull` 之前；T-094：一般部署在這之前就拿部署鎖、查未完成標記）：build 目錄是 git checkout、在 `DEPLOY_BRANCH`、追蹤中的檔案沒有本機修改；`compose.yml` 存在；
   `.env` 可讀、權限 `600`；`compose.yml` 裡 backend 的兩個 `env_file` 路徑跟 `deploy.sh` 的 `APP_ENV_FILE`、`REDIS_ENV_FILE` 相同；Redis 的 `.env` 符合白名單；
   最後查一次**回測的 `pending`／`running`**（見下方「部署前的回測雙零檢查」），T-094 起接著查**排程與工作表**、舊 backend 最近的 log、**可部署時段**
   （見下方「部署閘門、回滾清單的歸屬與部署後驗證」）。一開始先檢查 `DB_CONTAINER`、`DB_USER`、`DB_NAME`：還是佔位值、空的、
   或有英數與 `_.-` 以外的字元就停下（⛔ 不呼叫 docker）。
2. **最終設定的 JWT**：跑 `docker compose … config`，在記憶體裡用 awk 取出 backend 最終的 `AUTH_JWT_SECRET`，空值或公開範例值就停下。
   ⛔ 不把 config 寫到檔案或印到畫面，`config` 的錯誤訊息也⛔ 不顯示（可能帶出 `env_file` 的內容）。設定都在 scripts 目錄，跟 build 目錄 pull 到什麼無關，
   所以放在 pull 之前。
3. **部署鎖**（T-087）：`flock -n` 取得 scripts 目錄的 `.deploy.lock`，拿不到（另一個 `deploy.sh` 正在部署或回滾同一個目標）就停下、⛔ 不等；鎖跟著程序，結束就放掉。
   T-094 起一般部署在第 1 步之前就拿鎖、整個部署都持有；這一步先做 `run_id` 重用檢查、寫 `.deploy-last` 的 `started`，留完回滾目標改成 `manifest`。
   **留回滾目標**（T-092，都在 pull 之前；規格見下方「回滾」）：未完成標記存在就停下；三個服務都健康才替正在跑的 image 打 `rb-<run_id>`、
   原子換上回滾清單、再改 `previous`。接著 `git -C "$PROJECT_DIR" pull --ff-only origin "$DEPLOY_BRANCH"`：只允許 fast-forward。
4. **build（舊的服務還在跑）**：一次 build 一個服務，每次 build 之前 `MemAvailable` 要 ≥ `MIN_MEM_AVAILABLE_MB`（1536），不夠就停下、⛔ 不 build、⛔ 不 down，
   由人選擇改在低負載時段、或改用「先 down 再 build」的舊順序。門檻的依據：2026-11-16 在這台主機（約 8GB，dev 與 live 同機）冷 cache build
   backend 與 python-server，`MemAvailable` 從 5290MB 最低降到 4576MB（降 714MB）；門檻留下 build 之後約 800MB 的餘裕。
5. **用新 image 檢查完整設定**：`docker compose … run --rm --no-deps -T backend ./trading-backend -check-config`（上限 120 秒）。⚠️ 一定要寫出執行檔：
   Dockerfile 只有 `CMD`、沒有 `ENTRYPOINT`，`compose run` 後面的參數會整個取代 `CMD`。只載入設定、跑契約檢查，⛔ 不連 DB 或任何外部服務；輸出只有鍵名和規則代號。
   ⛔ **先確認新 image 認得這個旗標**：I-132 E 之前的 binary ⛔ 不解析參數，會忽略 `-check-config`、直接在 `run` 的 container 裡啟動一個完整的 backend
   （連 live DB、回收執行中的 `job_runs`、啟動排程器）。所以先用 `run --rm --no-deps -T --entrypoint grep backend -qF check-config ./trading-backend`
   在執行檔裡找旗標名稱（⛔ 不執行它；E 之前的程式與依賴的原始碼都沒有這個字串），找不到就停下——例如 build 目錄的程式比 E 舊、或為了回滾 checkout 了舊版。
   兩個 `run` 的結束碼分開判讀：探測的 1 才是「找不到旗標」，124 是逾時，其他是 `compose run` 本身出錯（訊息帶結束碼，⛔ 不說成找不到旗標）。
   **migration（T-087，停機前）**：
   * 5a 先 grep 執行檔確認新 image 認得 `-migrate`（找旗標名稱 `migrate-statement-timeout`；比照 `-check-config`，⛔ 不執行）；
   * 5b 新 image 跑 `-migrate=status` 讀 live 的狀態（唯讀），記下 `fingerprint`（基準）、`pending` 與 `instance`（實例識別：`system_identifier|database|oid|postmaster 啟動時間`）；
     再用 `DB_CONTAINER`／`DB_NAME` 以同一段 SQL（`INSTANCE_SQL`）查一次，**兩邊不同就停下**——版本指紋只涵蓋已套用的版本，兩個不同的 DB 可能相同，
     備份、正式套用、停止確認必須是同一個 DB；
   * 5c `pending` 不是空的 → **停機前試跑**：先確認試跑的三個名稱都⛔ 不存在（存在就停下、⛔ 不清理），建一個 `--internal` 的 docker 網路與拋棄式 PostgreSQL
     （`TRIAL_PG_IMAGE`、⛔ 不開 port、臨時帳密：這一次產生的亂數密碼只經環境變數傳給 docker——在子 shell 裡 `export` 再呼叫 `timeout`／`docker`，
     ⛔ 不用 `env KEY=值`（會留在程序參數裡）；容器裡確認標記表的 psql 用 libpq 的 `PG*` 環境變數，⛔ 不把 DSN 當參數），
     從 live 的 postgres container 唯讀匯出 `pg_dump --schema-only --no-owner --no-acl` 與 `--data-only -t public.goose_db_version`（版本紀錄；只帶 schema 的話
     goose 會在已經有物件的庫上從第一支重跑），直接接到拋棄式 container 還原（⛔ 不落地）；建標記表 `t087_trial_target`，用試跑的 DSN 確認它存在（DSN 指錯就停下）；
     臨時庫的 `-migrate=status` 要等於 5b 的基準；再用 `docker run --network 試跑網路`（⛔ 不用 compose run——它會接上 live 的網路）跑 `-migrate=up -expect-fingerprint=基準`，
     要成功而且之後 pending 是空的。本次建立的容器、試跑的 migrator、網路不論成功失敗都刪（trap），刪完確認都不存在；任何一步失敗都停下（還沒 down）。
     ⚠️ 試跑只驗 SQL、物件依賴與套用順序：空表⛔ 沒有辦法驗證既有資料符不符合新的約束，也量不出大表改寫的耗時。

   設定檢查通過之後，`down` 之前**再查一次回測**：build 要好幾分鐘，這段期間舊的 worker 還在跑、會接走新送出的回測。這次擋下時新 image 已經 build 好、
   舊服務照常運作，回測結束後重跑 `./deploy.sh`。T-094 起同一個位置也再查排程與工作表、舊 backend 的 log、收盤批次，讀完新 image 的 ID 之後做**時段與停機預算的最後判斷**
   （只讀時鐘），通過才寫標記、`down`。
6. 寫未完成標記（T-092；寫不進去就⛔ 不 down）：⛔ 沒有待套用的 migration 時是 `deploy stopped <run_id>`；有的時候先寫會擋住一般回滾的 `deploy migrating <run_id>`，
   `down` 之後確認 DB 實例跟基準相同才改成 `stopped`（中斷、實例變了都停在 `migrating`，實作複審第二輪；改寫失敗時依實際標記提示，可能已經換成 `stopped`、只是讀回逾時，T-094 實作複審）→ `down`（T-094 起上限 `DOWN_TIMEOUT_SEC` 120 秒；失敗或逾時就⛔ 不進 `up`；部分服務可能已經停了，訊息提示查實際狀態與依標記的接手指令）
   → **migration（T-087，停機中；pending 空就跳過）** → 標記改成 `deploy starting <run_id>` → `up -d --no-build`（用第 4 步 build 好的 image，⛔ 不在停機之後才 build；T-094 起上限 `UP_TIMEOUT_SEC` 180 秒）。
   備份之後、正式套用開始前標記再改成 `deploy migrating <run_id>`，要等停止確認通過、6b 的 pending 是空的才離開。`down` 之後 DB 的實例變了、或 `-migrate=up` 結束碼 5
   （`-expect-fingerprint`／`-expect-instance` 不符）時⛔ 沒有套用任何一支，但 DB 已經跟停機前看到的不同，標記同樣停在 `deploy migrating`，要先核對實際的 DB 與 schema（T-092 複審）。
   * 6a **備份**：先用 `DB_CONTAINER` 再查一次實例識別（down 之後實例變了就⛔ 不備份、⛔ 不套用）；`pg_dump -Fc` 到 `BACKUP_DIR`（檔名 `trading_<run_id>_<基準指紋前 12 碼>.dump`，
     本次專屬；**原子地拒絕覆寫**：`.partial` 用 noclobber 建立、正式檔名用 `ln -T`（目的檔已經存在時一定失敗；目的路徑是目錄或指向目錄的符號連結時也直接失敗、⛔ 不把連結建到目錄裡）而⛔ 不用 `mv`（rename 會覆寫 pg_dump 期間才出現的同名檔），
     連結之後確認是同一個檔才刪 `.partial`；權限 600），`pg_restore -l` 確認讀得出來（能不能還原由演練驗證）；失敗就⛔ 不套用。
     **保留期限**（T-087）：每一份備份留到「下一次有 migration 的部署成功、**而且**那一次的回滾窗口也結束」（見 `database-schema.md` 開頭的「「先加後刪」與回滾窗口」）；
     ⛔ 不自動刪，由專人在條件成立後刪（`deploy.sh` ⛔ 不清理備份目錄）。備份的空間要在有 migration 的部署前確認（`df` 看 `BACKUP_DIR` 所在的檔案系統，
     至少留下一份備份的大小；2026-11-26 的 dev 演練 479 MB 的 DB，`-Fc` 約 88 MB）。
   * **正式套用**：具名的一次性容器 `compose run --rm --no-deps -T --name stock_trading-migrator-<run_id> backend ./trading-backend -migrate=up -run-id=<run_id> -expect-fingerprint=基準 -expect-instance=實例識別 …`
     （上限：`lock_timeout` 5 秒、單一語句 10 分鐘、整體 15 分鐘），外層 `timeout -k 10 960`。`run_id` 是部署開始時的 UTC 時間戳加 6 位亂數，取得部署鎖時會印出來。
   * **停止確認**（成功、失敗、逾時都做；外層 timeout 只砍得掉 docker CLI，⛔ 不代表容器與 DB 上的工作已經結束）：容器還在跑就 `docker stop -t 30`、再不停就 `docker kill`，
     最後要不存在或已退出；部署目標 database 上 `application_name = 'trading-migrator-<run_id>'` 的連線數要歸零——等最多 60 秒 → 對**這些 pid** `pg_cancel_backend` →
     再等 30 秒 → `pg_terminate_backend`（⛔ 不碰其他 application_name、其他 database）。任何一步確認不了就停下、印「需要人工確認 migrator 已停止」，⛔ 不印復原的下一步。
     手動執行：`./deploy.sh --confirm-migrator-stopped <run_id>`。
   * 6b 再跑一次 `-migrate=status`，pending 必須是空的。T-092：再確認 migrator 印的與腳本查的實例識別都等於停機前的基準、兩邊的版本指紋相同，
     才把套用後的指紋寫進 `.deploy-db-after`；任一項不符就⛔ 不記、⛔ 不 `up`，標記停在 `deploy migrating`（實作複審第四輪：只比指紋的話，另一個版本相同的 DB 也會過）。
   * 6a、6b 任何失敗：⛔ 不 `up`（build 之後 `latest` 已經指向新 image，自動 up 會啟動新版）、⛔ 不自動 `goose down`；依失敗點印出下一步（下表），結束、非 0。

   | 失敗點 | 處理 |
   |---|---|
   | 停機前（5a～5c、第二次回測檢查） | 停下，原服務照常運作；⛔ 沒有碰 live 的 schema |
   | `down` 之後、套用之前：備份失敗 | ⛔ 沒有碰 schema：`./deploy.sh --rollback`（T-092） |
   | `down` 之後實例變了、`-expect-fingerprint`／`-expect-instance` 不符（結束碼 5） | ⛔ 沒有套用，但 DB 跟基準不同（標記停在 `deploy migrating`）：照下一列的順序先核對實際的 DB 與 schema，最後 `./deploy.sh --rollback --schema-checked <run_id>` |
   | 套用到一半（結束碼 3、4、外層 timeout；標記停在 `deploy migrating`） | 照順序（T-092 第七節）：**先** `./deploy.sh --confirm-migrator-stopped <run_id>` 確認 migrator 已停止，再用 `-migrate=status` 查最後成功的版本並對照實際 schema；已提交的都是「先加」、舊 image 確認相容才換回舊 image，否則從備份還原到乾淨的 DB：管理帳號 `postgres` 建庫（`CREATE DATABASE … OWNER trading_user`；live 的 `trading_user` ⛔ 沒有 CREATEDB）→ `trading_user` 連線 `pg_restore --no-owner --no-acl --exit-on-error` → `trading_user` 把 database 與 public schema 的 ACL 對齊原庫（`REVOKE ALL ON DATABASE … FROM PUBLIC`、`ALTER SCHEMA public OWNER TO trading_user`、`REVOKE ALL ON SCHEMA public FROM PUBLIC`）→ 核對指紋、筆數、擁有者、ACL 逐字相同，用應用帳號實測權限 → 管理帳號改名切換；確認舊 image 相容（或已還原）之後，最後才 `./deploy.sh --rollback --schema-checked <run_id>` 啟動舊 image |
   | 全部套用成功、新服務的最終檢查失敗 | 優先換回已驗證相容的舊 image、保留新 schema（回滾窗口內舊版必須能讀寫新 schema）：`./deploy.sh --rollback`（`--force-recreate`，見下方「回滾」）。**一定要還原 DB 時**，先核對備份之後原庫的變更（見「從備份還原到乾淨的 DB」第 7 步：表與欄位的集合、共有欄位的新增、修改、刪除；⛔ 不只看時間欄位），再決定保留新 schema 不還原，或還原之後把那些寫入補回——直接切換到備份庫，備份之後的寫入會從線上消失 |

   ⚠️ 有 migration 的部署窗口＝備份＋套用上限（15 分鐘）＋停止確認＋可能的還原，⛔ 不能只算套用的時間。還原的細節見下方「從備份還原到乾淨的 DB」。

   **從備份還原到乾淨的 DB**（T-087；⛔ 不在套用過的庫上反向修補，避免部分套用新增的物件殘留）。先還原到另一個 database、核對完再切換；
   **切換（第 8 步）之前任何一項不成立就停下**：服務維持停止，⛔ 不改名，回報差異由使用者裁決（可選的還有「保留新 schema、只換回舊 image」，前提是舊 image 確認相容）。
   1. 停止確認通過（`./deploy.sh --confirm-migrator-stopped <run_id>`），所有應用服務都是停的。
   2. **原庫可讀時，記下基準**（標準備份流程⛔ 不保存；停止確認之後從原庫 `trading` 唯讀取，存在 `BACKUP_DIR`、跟備份同名、權限 600，只有名稱、數字與 ACL 字串）：
      * `.counts`：逐表筆數——`SELECT table_name, (xpath('/row/c/text()', query_to_xml(format('SELECT count(*) AS c FROM %I.%I', table_schema, table_name), false, true, '')))[1]::text::bigint
        FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' ORDER BY 1`；
      * `.acl`：`pg_database.datacl`（`trading`）、`pg_namespace.nspacl` 與 public schema 的 owner。
      原庫讀不到就跳過，第 6 步改走 B。
   3. **建庫用管理帳號 `postgres`**（live 的 `trading_user` ⛔ 沒有 CREATEDB；⛔ 不替它加權限）：`CREATE DATABASE trading_restore_<時間戳> OWNER trading_user`。
      `postgres` 在 live 的 DB 容器內以本機連線使用（跟 `trading_user` 一樣經 `docker exec`），由專人執行，只用在建庫與兩次改名。
   4. **還原用 `trading_user` 連線**：`pg_restore --no-owner --no-acl --exit-on-error`（物件自然歸它所有，跟 live 的擁有關係一致，⛔ 不需要 `--role`）。
   5. **用 `trading_user` 把 ACL 對齊**：`REVOKE ALL ON DATABASE trading_restore_<時間戳> FROM PUBLIC`、`ALTER SCHEMA public OWNER TO trading_user`、
      `REVOKE ALL ON SCHEMA public FROM PUBLIC`。新建的 database 預設 PUBLIC 有 CONNECT、TEMP，public schema 預設歸 `pg_database_owner`、PUBLIC 有 USAGE，
      `--no-owner --no-acl` 的還原⛔ 不會改這些。live 現在⛔ 沒有 owner 以外的授權與預設授權（2026-11-26 盤點）；之後若新增，要先列進清單、還原後照清單補上。
   6. **核對還原庫**（兩條分支都要：`-migrate=status` 的 fingerprint 等於部署時的基準（`.deploy-rollback` 記的）；schema 物件（表、sequence、view）全部歸 `trading_user`，
      例外數 0；**用 `trading_user` 實測權限**：每張應用表 `SELECT … LIMIT 1`，在一個交易裡對代表性的表（`job_runs`、`backtest_jobs`、`position_analyses` 等）
      `INSERT`、`UPDATE`、`DELETE` 一筆後 `ROLLBACK`，每個 sequence `nextval` 一次（只會跳號））：
      * **A（原庫可讀）**：逐表筆數跟 `.counts` 比，差異只能來自本次已提交的 migration（`goose_db_version` 差已提交的支數、資料型 migration 動到的表）與第 7 步查到的變更；
        `datacl`、`nspacl`、owner 跟 `.acl` 逐字相同。
      * **B（原庫讀不到）**：表集合等於 `pg_restore -l` 的 TABLE DATA 清單；ACL 改跟**手冊記載的 live 值**比（2026-11-26 盤點）：`trading` 的 `datacl` 是
        `{trading_user=CTc/trading_user}`，public schema 的 owner 是 `trading_user`、`nspacl` 是 `{trading_user=UC/trading_user}`，owner 以外⛔ 沒有授權與預設授權。
        這份記載比 live 最近一次的權限變更舊、或有任何一項不符，就算證據不足，停在這一步。報告寫明「⛔ 沒有逐表筆數的基準」。
   7. **核對備份之後原庫的變更**（只有 A 做得到；新版曾經啟動過時一定要做）：⛔ 不靠時間欄位判斷——backend 啟動時會把殘留的 `running` 改成 `aborted`，
      `started_at` 仍是舊值，只看 `started_at`／`created_at` 會漏掉更新與刪除。原庫比還原庫多了本次 migration 的變更，所以要比三層，都只輸出名稱與筆數（⛔ 不印內容、⛔ 不寫成檔案）：
      * **表的集合**：只在原庫的表（本次 migration 新增的）要逐一證明它的列全部是 migration 本身寫入的——空表，或筆數與內容跟 migration 檔裡的 seed 逐列對得上；
        只在還原庫的表應該沒有（回滾窗口內「先加後刪」⛔ 不刪表），有就算無法證明。
      * **欄位的集合**：兩邊都有的表裡，只在原庫的欄位（本次 migration 新增的）逐一算「值跟 migration 給的不同」的列數——沒有回填時是 `IS DISTINCT FROM` 該欄位的
        預設值（`information_schema.columns.column_default` 的運算式，沒有預設就是 NULL；`now()` 這類每次結果不同的預設⛔ 比不了，算無法證明）；migration 有回填（`UPDATE`）時，照 migration 的回填規則重算再比。
        不是 0、或回填規則重算不了，就算無法證明。只在還原庫的欄位應該沒有，有就算無法證明。
      * **共有欄位的內容**：逐表取（主鍵, 共有欄位組成的列的 `md5`），用 `copy … to stdout | copy … from stdin` 傳到還原庫的暫存 schema、在 postgres 裡比，
        得到新增、修改、刪除的筆數（跟 2026-11-13 新舊 live 對帳的做法相同，見「在 dev 查 live 的真實資料：作業專用 volume」第 4 點與「2026-11-12 搬遷的比對紀錄（I-131，2026-11-13）」）。
      **往下的條件**：三層的每一項差異都能逐項對到本次已提交的 migration 檔（例如 `goose_db_version` 多出已提交的支數、migration 的 seed 與回填）。
      其他任何差異 → 停下，先決定：保留新 schema、⛔ 不還原（只換回舊 image），或還原之後把這些變更補回（補回的程序在切換之前寫好）。
      有一項無法證明（B 分支、表沒有主鍵、比對失敗、回填重算不了）→ 同樣停在切換之前，由使用者裁決，報告寫明可能遺失的範圍是「備份之後到故障之間」。
      **時間的來源**（只用於報告，⛔ 不當成判斷依據）：備份檔的 mtime（`stat -c %y`，pg_dump 結束的時刻；新版的 `up` 一定在它之後）與檔名裡的 `run_id`、部署的輸出。
      ⚠️ 已知限制：`deploy.sh` ⛔ 不把 `down` 的時刻寫進任何檔（只在執行中的程序裡），`.deploy-history` 只記 start／manifest／done／stopped（改善排在 `todo.md` T-096）。
   8. **切換**：確認兩個 database 都⛔ 沒有連線後，用管理帳號把 `trading` 改名成 `trading_failed_<時間戳>`、`trading_restore_<時間戳>` 改名成 `trading`
      （改名要 owner 加上 CREATEDB；改名⛔ 不影響 owner 與 ACL）。
   9. 確認舊 image 相容後 `./deploy.sh --rollback --schema-checked <run_id>`，再做部署後確認；`trading_failed_<時間戳>` 留到原因查清楚、確認不需要之後才刪。

   **dev 演練（2026-11-26，全部通過）**：在作業隔離的 live 複本（11-13 快照）上跑完五項——前一支成功、下一支失敗（結束碼 3、停止確認通過、⛔ 沒有 `up`）；
   外層逾時（停止確認只限目標 DB 與本次的 `application_name`）；schema 成功、服務換版失敗（回滾要重建三個容器、逐一核對 image ID）；備份可還原（fingerprint 與逐表筆數）；
   T-087 之前的 image 碰到較新的 schema。另在可丟棄的帳號與 database 上照 live 的權限配置重現上面的還原程序（17 項，含應用帳號建庫、改名被拒的反證）。
   耗時參考（DB 479 MB）：備份約 40 秒、還原約 1 分鐘、改名不到 1 秒、正式套用每支約 10 ms。演練紀錄原文見 `git show 2962099:docs/plans/t087-migration-in-deploy.md` 第六、七節。
7. **最終檢查**（T-092 起；部署與回滾共用）：先等 backend readiness，T-094 起接著等**排程器已啟動**（新容器的 log 出現 `scheduler started`、`cron register failed` 是 0，
   上限 `SCHED_READY_TIMEOUT_SEC` 30 秒），再等 python-server 的 `/health`（從 backend 容器打 `http://python-server:8001/health`，
   總上限 `PY_READY_TIMEOUT_SEC` 60 秒，從 backend ready 之後開始算；dev 實測 python-server 從容器啟動到可以接請求約 14 秒，2026-11-30），
   最後三個容器都要 `running`、`RestartCount` 0、image 等於剛 build 的 ID。通過才解除未完成標記、回傳 0。
   ⚠️ 啟動之後才慢慢壞掉的服務（例如 python-worker 跑了幾分鐘才崩潰）最終檢查看不到，部署後的人工確認照做。
   **backend readiness**：從 container 內部打 `/health`（busybox 的 `wget`），要同時「拿到成功回應」而且「backend 的 `RestartCount` 是 0」才算通過。
   上限是 **90 秒的總截止時間**（`READY_TIMEOUT_SEC`），⛔ 不是檢查次數：每個 docker 呼叫都用 host 的 `timeout`（coreutils，preflight 會確認有）包住，
   單次上限取 `READY_REQUEST_TIMEOUT_SEC`（5 秒）與剩餘時間較小的那個，`wget` 也帶 `-T`。請求卡住或回應緩慢時最多超過約 1 秒（`SECONDS` 的精度），
   ⛔ 不會在截止之後才回報成功（review 2026-11-16：原本只限制次數、`wget` 沒有逾時，請求一慢就超過 90 秒，還可能在逾時之後回報成功）。
   `up -d` 成功只代表 Docker 收下了啟動要求，⛔ 不代表 backend 通過了設定契約和 Redis 的探測。
8. **部署後驗證與摘要**（T-094）：最終檢查通過、解除標記、`.deploy-last` 改成 `done` 之後才做（服務已經恢復）；不成立就 rc 3、印出不成立的項目與 `--rollback`，⛔ 不自動回滾。見下方。

⚠️ **腳本一開始就把 stdin 換成 `/dev/null`**（`exec </dev/null`；整支腳本都不需要輸入）。在終端機直接執行時，`timeout` 會把底下的 docker
放進新的程序群組（對終端機來說是背景），而 `compose run`／`compose exec` 預設會讀 stdin，一讀終端機就被 `SIGTTIN` 停住，等到逾時才結束。
2026-11-16 live 第一次用新版部署就因此停在第 5 步的探測（120 秒後被 `timeout` 砍掉，當時的訊息誤報成「不認得 `-check-config`」；
⛔ 還沒 down）；readiness 的 `compose exec` 也會卡住，而且是在 down 之後。測試在偽終端機（`script`）裡執行 `deploy.sh` 重現這個情況。

**部署閘門、回滾清單的歸屬與部署後驗證**（T-094；計畫書原文 `git show 1095500:docs/plans/t094-deploy-gates-and-post-checks.md`）：取代每次上版手寫的部署前盤點、閘門、回滾前核對與部署後確認。
之後的上版只要「業務前提的確認（例如前一案的觀察通過）＋`./deploy.sh`＋功能面的判讀」；功能面（訊號量級、排程實際觸發）仍由人查。

* **可部署時段** `DEPLOY_WINDOWS`（預設 `1-5 1405-1450 1458;1-5 1512-1550 1850 after_close;6-7 0845-2350 2359`，`DEPLOY_TZ=Asia/Taipei`）：每段「星期 開始-結束 恢復期限 [after_close]」。
  開始-結束是可以開始、也可以實際 `down` 的時段（開始的 HH:MM:00 到結束的 HH:MM:59）；恢復期限是服務（含排程器）最晚要恢復的時刻。平日的休市日照平日的時段。
  ⚠️ **改了 live 的排程時刻就要一起改**（見「只改 live 的環境變數」）；`./deploy.sh --preflight` 會印出目前的判斷與兩條路徑最晚可停機的時點，⛔ 不因時段失敗。
  * `after_close`：當天 14:55 之後**最新一輪** `daily_close` 是 `success`（休市日是 `skipped`）而且已結束、**開始時刻不早於它結束**的第一筆 `sr_zone_verify` 是 `success` 而且已結束、
    當天其他收盤與尾端紀錄都在這一輪開始之前就已結束（重疊或在它之後就無法確認歸屬，⛔ 不放行）。同一天手動補跑過收盤而且重疊時，改用 14:05～14:50 或 `--outside-window`。
  * **停機預算**（實際 `down` 到最終檢查通過的每一步硬上限加總，由程式從同一組常數算出）：沒有 migration 664 秒、有 migration 4674 秒（備份 1800＋10、`pg_restore -l` 300＋5、
    正式套用 960＋10、停止確認約 705——每段等待照 ⌈等待／輪詢間隔⌉ 輪向上取整——等）。**最晚可停機的時點**＝ min（結束的 :59 − 寫標記的上限 7 秒、恢復期限 − 預算）：
    平日第一段 14:46:56（有 migration ⛔ 不能部署）、第二段 15:50:52、週末 23:47:56（有 migration 22:41:06）。
  * 判斷三次：開始前（在某一段內、`after_close` 成立）；5b 讀到待套用的 migration 而這一段來不及時，在試跑之前停下；`down` 之前的最後判斷（只讀時鐘，在寫標記之前，擋下時⛔ 沒有標記）。
  * `./deploy.sh --outside-window "理由"`：只略過時段的判斷（理由 1～200 字、一行），理由**寫進 `.deploy-history` 並讀回核對成功才放行**；停機預算照樣印出。
* **排程與工作表**（⛔ 不可略過，`--outside-window` 也不行）：開始前與 `down` 之前各查一次——`job_runs` ⛔ 沒有 `running`（有就列出 `job_name@開始時刻`）、
  `chip_sync_jobs`／`market_backfill_jobs`／`sr_scoring_train_jobs`／`sr_evaluation_jobs` ⛔ 沒有 `pending`／`running`；正在跑的 backend 最近 `DEPLOY_LOG_LOOKBACK`（2h）的 log
  ⛔ 沒有 `job_runs start failed`（開始紀錄寫不進去時工作照跑、工作表看不到）。查不到、逾時、格式不對都停下。
  ⚠️ 擋不住「最後一次檢查之後才開始」的工作：**部署期間⛔ 不從前端或 API 手動觸發排程與回測**（`deploy.sh` 開始時印出這條提醒）；漏網的由部署後驗證抓出來。
* **回滾清單的歸屬**：`.deploy-last` 一行 `run_id <run_id> started|manifest|done`（寫入有上限、原子換上、讀回核對）。寫的順序：拿鎖 → 未完成標記（有就停下、⛔ 不寫）
  → `run_id` 重用檢查（`rb-<run_id>` 已存在、清單或 `.deploy-last` 已經是它，都⛔ 不寫）→ `started` → 清單換上之後 `manifest` → 最終檢查通過之後 `done`。
  一般 `--rollback`：**有未完成標記時以標記為準**（標記的 `run_id` 要等於清單；上一輪在 `down` 之後失敗、新的嘗試被標記擋下時，`.deploy-last` 仍是上一輪的）；
  沒有標記時只接受 `.deploy-last` 是清單的 `run_id` 而且停在 `manifest`／`done`，其他情況（停在 `started`、別的 `run_id`、不存在、讀不懂）停下，
  只陳述事實並印出清單的目標與三個服務目前的狀態，要用 `./deploy.sh --rollback --run-id <清單的 run_id>` 明確指定才退回；`--schema-checked` 視同明確指定。
  ⚠️ **開始前的檢查擋下的部署⛔ 不要回滾**：時段、`after_close`、排程與工作表、舊 backend 的 log、`run_id` 重用等檢查都在寫 `.deploy-last` 的 `started` **之前**，
  擋下時訊息是「…停止部署（還沒 pull、還沒 down）」、⛔ 沒有未完成標記、服務⛔ 沒有動過，`.deploy-last` 與回滾清單都還是**上一輪的部署**——
  上一輪的 `.deploy-last` 跟清單的 `run_id` 相同、而且停在 `manifest`／`done` 時（例如上一輪部署成功），一般 `--rollback` 的歸屬檢查會放行，
  退回的是上一輪部署**之前**的 image（等於把上一輪的部署退掉）。處理：保留現況、照訊息查明原因後重跑 `./deploy.sh`；
  真的懷疑要回滾，先拿這一次輸出開頭「部署鎖」那行的 `run_id` 對照 `.deploy-rollback` 第一行與 `.deploy-last`——兩者都不是這一次的 `run_id`，
  就代表這一次⛔ 沒有留回滾目標、服務仍是上一輪部署的版本，⛔ 不回滾。
  （2026-12-03 17:03、17:05 時段外被擋下的兩次只證明起始閘門會保留原狀：當時還⛔ 沒有 `.deploy-last`，一般 `--rollback` 本來就會停下；
  2026-12-04 第一次部署之後才有會被放行的前提。）
* **接手指令依當下實際的未完成標記**（⛔ 不依停在哪一步推定）：⛔ 沒有標記＝還沒 `down`、不用恢復；`deploy stopped`＝`down` 之後用 `./deploy.sh --rollback`，`down` 之前用 `--clear-incomplete`；
  `deploy migrating`＝T-087 的三步（`--confirm-migrator-stopped` → 核對 schema → `--rollback --schema-checked`；⛔ 不能 `--clear-incomplete`）——**有 migration 時 `down` 失敗留下的就是它**；
  `deploy starting`＝`./deploy.sh --rollback`。`down` 之前寫標記失敗（含已換檔、讀回逾時）時先刪掉這一次的標記（只刪內容是這個 `run_id` 的），再依實際標記提示。
  **標記的 `run_id` ⛔ 不是這一次的**：⛔ 不提示 `--clear-incomplete`／`--rollback`（會刪掉別輪的標記或照別輪的清單處理），保留標記、要人工查明是哪一輪寫的與服務狀態（T-094 實作複審）。
  最終檢查的接手指令在失敗那一刻才產生（成功路徑⛔ 不讀標記，讀標記的上限⛔ 不在停機預算裡）。
* **log 的判斷**：讀進來的 log 用字串比對找，⛔ 不用 `printf | grep -q`——`set -o pipefail` 底下 `grep -q` 找到就結束，前面的 `printf` 可能因 broken pipe 失敗，
  整條管線被當成「沒找到」，長 log 會讓 `job_runs start failed`、`cron register failed` 的閘門錯誤放行（T-094 實作複審 P1；用約 90 KB 的假 log 回歸測試）。
* **`.deploy-history`**（scripts 目錄，追加、`umask 077`）：一行「時刻 `run_id` 事件」，時刻是 `TZ="$DEPLOY_TZ" date '+%Y-%m-%dT%H:%M:%S%:z'`（偏移照 `DEPLOY_TZ`，預設 `Asia/Taipei` 才是 `+08:00`），寫入後讀回最後 200 行核對有這一行才算成功。事件：
  * `start window=<時段>`（一般部署）或 `start outside-window`，在 `.deploy-last` 寫 `started` 之後；
  * `outside-window <理由>`：只有 `--outside-window`，排在 `start outside-window` 之前；
  * `manifest <三個服務的 image ID>`：回滾清單換上、`.deploy-last` 改 `manifest` 之後；
  * `done verify=ok`／`done verify=failed <不成立的項數>`：部署後驗證之後；
  * `stopped`：寫過 `started` 之後在任何一步停下（`die`）。開始前的檢查擋下的⛔ 不寫任何一行。
  寫入失敗的語意：**時段外的理由**（`outside-window <理由>`）寫不進去或讀回不符就停止部署（還沒 pull、還沒 down）；其他事件寫不進去只印警告、部署照常；`stopped` 寫不進去⛔ 不印任何訊息（輸出與錯誤都丟掉），結束碼照原本停下的 1。
  `todo.md` T-096 要在這份格式上加 `down`／`up` 的時刻。
* **硬上限**：狀態檔（標記、`.deploy-last`、`.deploy-db-after`、備份前檢查與收尾、`.deploy-history`）每次操作 `FILE_OP_TIMEOUT_SEC` 5 秒；
  備份的建檔與 `pg_dump` 輸出、`pg_restore -l`（`RESTORE_LIST_TIMEOUT_SEC` 300 秒）的輸入，開檔都在受限的子程序裡；`down` 之後與回滾路徑上的 docker 呼叫都是 `timeout -k`。
* **部署後驗證**（不成立 rc 3，history 記 `verify=failed`；⛔ 不保留標記，下一次部署⛔ 不會被擋）：新 backend 的 log ⛔ 沒有設定錯誤與 `panic`、有 `redis connected`
  （只有 `redis disabled` 時警告）、`schema check passed (read only)` 的 `fingerprint` 等於這次部署後的版本指紋、⛔ 沒有「回收孤兒 job_runs 失敗」「回收上次未跑完的排程紀錄」；
  compose 交給 backend 的設定（兩個 `env_file` 加上 `compose.yml` 的 `environment`）在容器的值跟部署前相同（雜湊比對完整的 `Config.Env` 項目，多行值的後續行也算在內；
  鍵名取自 `docker compose config --format json` 解析後的結果，⛔ 不自己解析 `.env`——引號跨行、`\'`、`KEY: value`、只寫鍵名繼承 shell 變數、含冒號的鍵等寫法都以 compose 為準；
  兩邊的 JSON 跳脫方式不同（compose 把 `<`、`&` 寫成 `\u003c` 等），鍵名先解碼再比對；image 本身的 `ENV` 不算）。`--preflight` 也會讀一次鍵名、印出個數，
  live 的 compose ⛔ 不支援 `--format json` 時在換檔前就會發現；backend 回的前端入口等於 build 目錄 `backend/internal/ui/dist/index.html` 的；
  這次 `down` 之後被啟動回收成 `aborted` 的 `job_runs` 是 0；回滾清單是這一次、目標等於部署前在跑的 image。工作表不是全零只警告（服務已經在跑，排程可能剛好觸發）。
  最後印一段固定格式的摘要（git、三個 image、migration、`.env` 鍵的雜湊、前端入口、回滾清單、時段、驗證結果），可以直接貼回計畫書。
* 測試：`scripts/test-deploy-sh.sh` 的「一之二」（時段邊界到秒、`after_close`、`--outside-window`、工作表、歸屬、接手、讀回逾時、忽略 TERM、備份開檔卡住、部署後驗證、排程器）
  與「五」（`AFTER_CLOSE_SQL`、`JOBS_CHECK_SQL`、aborted 的查詢在拋棄式 PostgreSQL 上實測，含 review 的跨輪與交錯反例）；實機演練第 13～15 步。

**回滾**（T-092，2026-12-02 上 live、已收斂；計畫書原文 `git show 79f6ef0:docs/plans/t092-deploy-rollback.md`）：⚠️ 部署失敗時⛔ 沒有自動回滾，只會回報失敗並印出 `./deploy.sh --rollback`，由人判斷要不要退回。

* **回滾目標**：pull 之前，三個服務都要存在、`running`、`RestartCount` 0、backend 與 python-server 的 `/health` 正常（不符合就停下，⛔ 不把壞掉或沒上線成功的 image 存成回滾目標）。
  替**正在跑的容器的 image**（⛔ 不是 `latest`——前一次部署如果 build 完才失敗，`latest` 已經指向沒上線的新 image）打 `<image>:rb-<run_id>`，逐一核對；
  三個都核對過才寫**回滾清單** `.deploy-rollback`（scripts 目錄；`run_id` 一行＋`服務 image 名稱 sha256:…` 三行、順序固定＋`db <實例識別> <版本指紋>` 一行），先寫暫存檔、讀回核對、`mv -T` 原子換上；
  最後才把三個 `<image>:previous` 改到同一組 ID。**`run_id` ⛔ 不能重用**：`<image>:rb-<run_id>` 已經存在、或目前的清單就是這個 `run_id`，在打任何標籤之前就停下
  （否則覆寫到一半失敗時，上一組的 `rb-` 標籤已經被改掉、清單卻還指著它）；三個標籤打完、發布清單之前再重新核對一次整組。所以清單只有「舊的一整組」或「新的一整組」兩種狀態：清單換上之前失敗或中斷，原本那組照樣可用；
  換上之後由新的一整組接手，`previous` 沒改完只影響給人看的標籤（`--preflight` 會提示不一致）。image 名稱由 `compose config --images <服務>` 推出，⛔ 不寫死。
  ⛔ 不記 image 的來源 commit：image ⛔ 沒有記錄建置來源的 label，build 目錄的 commit 也可能比正在跑的 image 新。
* **未完成標記** `.deploy-incomplete`（一行）：部署在 `down` 之前寫 `deploy stopped <run_id>`，migration 套用期間是 `deploy migrating <run_id>`，`up` 之前是 `deploy starting <run_id>`；
  `--rollback` 在第一次改 `latest` 之前寫 `rollback <清單的 run_id>`。只有三種情況會解除：部署的最終檢查通過、`--rollback` 的最終檢查通過、`--clear-incomplete <run_id>`。
  標記存在時一般部署在打任何標籤之前就停下（不論內容），所以「上一次部署或回滾失敗、又直接重跑」⛔ 不會把半成品存成回滾目標。
* **`./deploy.sh --rollback`**：拿部署鎖 → 只查 `compose.yml`、`.env`、`env_file`（⛔ 不查 git、`BACKUP_DIR`、回測與 JWT：回滾要在最糟的情況下也能用，設定沒變）
  → 讀清單並驗證（格式、image 名稱等於 compose 推出來的、每個 `rb-<run_id>` 都在而且 ID 等於清單；不符就停下、⛔ 不動任何東西）
  → 檢查既有的標記：只接受「沒有標記」或「讀得懂、種類是 `deploy`／`rollback`、`run_id` 等於清單」；讀不懂、未知的種類或階段、`run_id` 不符都保留原標記並停下，
  `deploy migrating` 改走 migration 的復原順序（上表）→ 寫 `rollback` 標記 → 把三個 `latest` 改回清單的 ID、逐一核對
  → 三個容器都 `running`、`RestartCount` 0、image 已經是清單的：**快速路徑**，只改 `latest`、⛔ 不重建；其他情況（含 `down` 只停掉部分服務、重啟過的容器）：`up -d --no-build --force-recreate`
  → 兩條路徑都跑最終檢查，通過才解除標記。成功時提示：**build 目錄還在新的 commit，下一次部署之前先在部署分支 revert 那次變更**，否則會再部署同一版。
* **一般 `--rollback` 的 DB 核對**（T-092 實作複審第三、四輪）：改任何標籤之前，**兩邊**都唯讀查**目前** DB 的實例識別與 migration 版本指紋，
  要等於回滾清單 `db` 那一行記的（那次部署的 migration 套用成功過時，指紋改看 `.deploy-db-after` 記的套用後指紋）；不符或無法確認就停下、⛔ 不換 image，
  改走人工核對 schema。同一個 PostgreSQL 實例的 migration 紀錄也可能變了，只看實例識別⛔ 不夠。
  * 腳本那邊：`DB_CONTAINER`／`DB_NAME` 跑 `INSTANCE_SQL`、`APPLIED_SQL`。
  * compose 那邊：用 compose 的 backend（compose 的 DSN）跑 `-migrate=status`，看的是服務重建之後實際會連到的 DB；只查 `DB_CONTAINER` 的話，
    compose 的 DSN 改指到別的 DB 時看不出來。先 grep 執行檔確認認得 `-migrate`，⛔ 不執行不認得的 binary（不解析參數的舊版會直接啟動整個服務）。
  * 查詢用的 image 是**固定的**，⛔ 不用 `latest`（實作複審第五輪：回滾改過 `latest`、`up` 失敗之後重試時，`latest` 可能是不認得 `-migrate` 的舊 image，重試就會被擋）：
    部署每次通過 5a 之後，把那個 backend image 打成 `<backend image>:dbcheck-<run_id>`，ID 記在 `.deploy-dbcheck`（`run_id sha256:…` 一行，暫存檔＋`mv -T`）。
    回滾時 `run_id` 等於清單就用它，否則（部署在 5a 之前就停了）用清單的 backend `rb-<run_id>`；標籤不存在或 ID 不符就停下。
    `deploy.sh` 寫一個暫時的 override 檔（scripts 目錄的 `.deploy-dbcheck-<pid>.yml`：只換 backend 的 `image`、`pull_policy: never`），用 `-f compose.yml -f 它` 跑，查完就刪。
    用 `rb-<run_id>` 而那是不認得 `-migrate` 的舊 image 時（live 換檔後第一次部署、而且在 5a 之前就停了），一般回滾停下，改走人工核對＋`--schema-checked`。
  * 版本指紋＝已套用版本清單的 SHA-256，跟 backend `-migrate=status` 的 `fingerprint` 同一套規則：每個 `version_id` 取最後一列（`id` 最大）、`is_applied` 為真、排除 0，由小到大用逗號串起來，
    空的是 `-`（`deploy.sh` 的 `APPLIED_SQL`；⛔ 不靠 image 裡的 binary 算，舊 image 不一定認得 `-migrate`）。
  * 部署的 5b 每次都把腳本算的指紋跟 migrator 印的逐字比對，不同就在 `down` 之前停下（規則分岔時第一次部署就會發現）；也確認 DB 從留回滾目標到 5b ⛔ 沒有變。
  * 2026-12-02 在拋棄式 `postgres:16-alpine` 上實測 `APPLIED_SQL` 的 8 種邊界（起始紀錄 0、撤回、撤回後重新套用、插入順序、三位數以上的版本、空表），結果都跟 Go 的規則相同。
* **`--rollback --schema-checked <run_id>`**：人工核對過 schema 之後的回滾。`run_id` 要等於回滾清單的；標記要不是沒有、就是讀得懂而且同一個 `run_id`（任何階段，含 `deploy migrating`）。
  在部署鎖內**再做一次停止確認**，通過才換 image；⛔ 不做上面的 DB 核對（由操作者核對過）。`migrating` 時 `--clear-incomplete` 一律拒絕，
  ⛔ 沒有繞過停止確認的路。`--confirm-migrator-stopped` 也拿同一把鎖。
* **參數**：每一種操作模式明確分派，`RUN_ID` 在參數解析時就驗格式（英數與 `_.-`、1～30 字元；空字串也擋），不符就在任何 git／docker 呼叫之前停下
  （T-092 複審：以前 `--confirm-migrator-stopped ""` 會被當成一般部署）。
* **`--clear-incomplete <run_id>`**：人工確認現況之後解除標記；`run_id` 要等於標記裡的，先印出三個容器的唯讀狀態，⛔ 不碰容器與標籤。
* ⛔ **不回退 DB**：回滾只換容器。migration 必須向後相容（「先加後刪」，見 `database-schema.md`），舊 image 遇到較新的 schema 照常啟動（goose v3.21.1：DB 的版本比 image 內建的新、
  而且 image 內建的每一支都已套用時，⛔ 沒有事要做、不報錯）。
* **舊的 `rb-`、`dbcheck-` 標籤⛔ 不會自動刪**：每次部署多留一組 image。清理時保留清單裡那個 `run_id` 的 `rb-` 與 `dbcheck-`，用 `docker images` 找出其他的再 `docker rmi <image>:rb-<run_id>`（`dbcheck-` 同理）。
* 為什麼要 `--force-recreate`：Compose ⛔ 不把「標籤指向別的 image」當成設定變更，只改 `latest` 再 `up -d --no-build` 時**還在跑的容器⛔ 不會被重建**。
  2026-11-26 T-087 的 dev 演練 3 踩到（Compose v5.7.0）：readiness 失敗後照舊寫法回滾，只有當時在重啟的 backend 被重建，python 兩個還是新 image。
  T-092 的實機演練（2026-12-02，`scripts/drill-deploy-rollback.sh`）確認 `--force-recreate` 三個都重建、快速路徑⛔ 不重建。

**人工回滾**（`deploy.sh` 不能用時；取代以前的手動 `pre-<案號>` 標籤）：跟 `--rollback` 同一把鎖、同一套標記規則。
1. 在操作的 shell 裡開 `.deploy.lock` 並 `flock -n`，拿不到就停；鎖持有到最後一步。
2. 檢查 `.deploy-incomplete`：`deploy migrating` → 放掉鎖、改走上表 migration 的復原順序（⛔ 沒有純人工的容器回滾路徑；`deploy.sh` 那時也不能用就停下找人）；
   讀不懂、未知的種類或階段、`run_id` 跟清單不符 → 停下查明。
3. 讀 `.deploy-rollback`，逐一確認 `<image>:rb-<run_id>` 存在、ID 等於清單。要用 `previous` 的話，先確認三個 `previous` 都等於清單，有一個不同就改用 `rb-<run_id>`。
   再用唯讀查詢核對目前 DB 的實例識別與版本指紋（`deploy.sh` 的 `INSTANCE_SQL`、`APPLIED_SQL`）等於清單 `db` 那一行（或 `.deploy-db-after` 記的套用後指紋），
   compose 的 backend 的 `-migrate=status` 印的實例與指紋也要相同——用 `.deploy-dbcheck` 記的 image（`dbcheck-<run_id>`；沒有就用 `rb-<run_id>`，要認得 `-migrate`），
   寫一個只換 backend `image` 的 override 檔，`docker compose -f compose.yml -f 它 --project-directory 同上 run --rm --no-deps -T backend ./trading-backend -migrate=status`；
   不符或查不到就停下，先人工核對 compose 的 DSN 與 schema。
4. **改標籤之前**寫 `rollback <清單的 run_id>` 標記（先寫暫存檔再 `mv`），中斷時下一次部署會被擋住。
5. 三個 `latest` 改回清單的 ID、逐一核對，再 `"${DC[@]}" up -d --no-build --force-recreate`（⛔ 不帶 `--no-deps backend`，否則 python 兩個服務不會起來）。
6. **分別**確認三個服務：都 `Up`、各自的 `RestartCount` 0、backend 的 `/health`、從 backend container 打 `http://python-server:8001/health`、python-worker 的 log 沒有 `Traceback`，
   並逐一核對三個容器的 image ID 等於清單（只看 backend 的 `/health` 證明不了 python 恢復了）；全部通過才刪掉標記，最後放掉鎖。

**歷史與限制**：
* 同一份輸入、全部用快取的 build，image ID 也會變（2026-11-16 實測：backend 兩次 build 的建立時間都是 14:08:54、大小相同，ID 卻是 `cfe7f679` 與 `14ac07bb`；python 也一樣）——
  ⛔ 不能靠 ID 或「沒改程式所以一樣」認舊版，回滾目標一定要在部署前留住。同一天還發現 live 兩個 python container 正在跑的 image 已經不在 image 庫（`No such image`，原因未查）；
  這種情況健康門檻會停下（推不出可以標的 image），要先處理。
* 沒有回滾目標時，可以用「container 內 vs image 內」的實際內容比對（Python 版本、`pip freeze` 與原始碼的雜湊）判斷換版會不會改到**這些項目**；
  ⚠️ 它⛔ 不能證明整個 image 只差 metadata，所以⛔ 不能代替回滾目標。
* ⚠️ **回滾到 E 之前的版本時⛔ 不能用一般部署**（第 5 步會因為舊 image 不認得 `-check-config` 而停下，這是刻意的）；`--rollback` 只換 image、⛔ 不跑第 5 步，不受這個限制。
* **換上這版 `deploy.sh` 之後的第一次部署之前還沒有回滾清單**：那一次部署前照舊手動打 `pre-<案號>` 標籤當備援，部署本身會建立第一份清單。

**部署前的回測雙零檢查**（I-134 的 D4；T-084 起由 `deploy.sh` 判定）：開始部署之前，`backtest_jobs` 的 `pending` 與
`running` 都要是 0；從這個確認到部署後的確認做完，⛔ 不從前端或 API 送出回測（build 期間舊的 worker 還在跑，會接走新任務，`down` 時被中斷）。
I-134 之後，被中斷的任務會在 python 重啟時收成 `failed`／`interrupted_on_restart`（⛔ 不再停在 `running`），但仍然⛔ 不會自動重跑。

`deploy.sh` 查兩次（同一個函式）：preflight 的最後（`git pull` 之前，`--preflight` 也會跑到）、`down` 之前。做法：
`docker inspect -f '{{.State.Running}}' "$DB_CONTAINER"` 確認 DB 的 container 在跑，再
`docker exec -e PGOPTIONS="-c default_transaction_read_only=on -c statement_timeout=5000" "$DB_CONTAINER" psql -U "$DB_USER" -d "$DB_NAME" -X -v ON_ERROR_STOP=1 -qtAc …`
查兩個筆數（container 內的本機連線，⛔ 不需要密碼；⛔ 不帶 `-i`）。兩個 docker 呼叫都包 `timeout -k 5 "$BACKTEST_CHECK_TIMEOUT_SEC"`（15 秒；到期送 TERM、
再過 5 秒 KILL），daemon ⛔ 沒有回應時單次檢查最多約 40 秒。判定：

| 情況 | 判定 |
|---|---|
| 剛好一行 `0\|0` | 通過，印出 `==> 回測：pending 0、running 0` |
| 任何一個 > 0 | 停下，訊息列出兩個筆數 |
| `inspect` 或 `exec` 逾時（124／137） | 停下「查回測狀態逾時（inspect／exec）」 |
| container 不存在或⛔ 沒有在跑 | 停下「找不到在跑的 DB container DB_CONTAINER=…」 |
| 其他非 0 結束碼 | 停下，訊息帶結束碼（⛔ 不顯示原始錯誤） |
| 輸出不是剛好一行「數字\|數字」 | 停下「輸出格式不對」 |

* 解析看**原始輸出**：`$(…)` 會去掉結尾所有的換行，所以成功時在輸出後面補一個標記字元再取出，必須剛好是「數字\|數字」加一個換行
  （`0|0` 後面多一個空行、沒有換行都算格式不對）。是不是 0 用**字串比對**，⛔ 不做整數比較——超出 Bash 整數範圍的筆數（例如 `9223372036854775808`）
  會讓 `[ -ne ]` 出錯，在 `if` 裡被當成「不大於 0」而放行（2026-11-25 review 的兩個反例）。

* ⛔ **不留跳過檢查的選項**（T-084 使用者裁決）：真的要在有回測時部署，改用人工流程（手動 build、`down`、`up -d --no-build`），並先處理那些回測。
* psql／docker 的 stderr 丟掉，只依結束碼分類；訊息只帶兩個數字與 `DB_CONTAINER`。
* 第二次檢查到 `down` 之間仍有幾秒的空窗，所以「部署期間⛔ 不送回測」的規範照舊保留。
* live 已在 2026-12-02 換上這版 `deploy.sh`（含回測檢查）：部署手冊 A 段的人工查詢保留當作紀錄，判定以 `deploy.sh` 為準。

**`./deploy.sh --preflight`**：只跑第 1、2 步（含第一次回測檢查，加上讀 `MemAvailable`）與回滾目標的唯讀檢查（T-092：未完成標記存在、健康門檻不過、推不出 image 名稱、
查不到 DB 的實例識別或版本指紋就失敗；有回滾清單時順便用 `DB_CONTAINER` 核對目前的 DB：相同時只說 `DB_CONTAINER` 那邊通過、註明 compose 連到的 DB 還沒核對（preflight ⛔ 不跑 compose，
一般回滾時才核對；實作複審第五輪：以前會印「一般 `--rollback` 可以用」，compose 的 DSN 指到別的 DB 時是誤報），⛔ 不符時提示一般 `--rollback` 會被擋；
印出將會標的三個 ID、目前的回滾清單，`previous` 跟清單不一致或清單壞掉時提示），⛔ 不 pull、⛔ 不 build、⛔ 不 down、⛔ 不打標籤、⛔ 不拿鎖。換上新的 `deploy.sh` 之前，先用暫存檔名放在
scripts 目錄試跑（腳本只認自己所在的目錄）。
測試：`scripts/test-deploy-sh.sh`（假的 `git`／`docker`／`timeout` 驗證每一種失敗的停止點與正常的呼叫順序——回測檢查的兩次位置、唯讀的 `PGOPTIONS`、
每個 DB 的 docker 呼叫都包 `timeout -k`、查不到的各種分類、卡住與忽略 TERM 時在上限內結束而且⛔ 沒有殘留；每個案例另有 30 秒的外層上限；
真的 `docker compose config` 驗證 `env_file` 的解析；`dc.sh` 的放行與擋下）。T-092 起假 docker 另外有容器、image 與標籤的狀態，驗回滾目標、清單的混版
（打標籤失敗、中斷）、未完成標記、`--rollback` 的兩條路徑、回滾途中失敗、migrating 的門檻與部署鎖。
實機演練：`scripts/drill-deploy-rollback.sh`（真的 docker 與 compose、busybox 假服務、project 名稱每一輪不同（`t092drill-<亂數>`），⛔ 不碰 dev、live 或同時在跑的另一輪——
假 DB 建立成功才記下容器 ID，清理只依 ID 刪、image 只 prune 本輪 label 的；
先清掉所有 `COMPOSE_*` 環境變數再 `export COMPOSE_PROJECT_NAME=<本輪的名稱>`，啟動、受測的 `deploy.sh`、清理共用；任何寫入之前確認解析出來的 project 與 image 名稱，
⚠️ 只在 `compose.yml` 寫 `name:` 擋不住環境變數；
部署 → 回滾 → 快速路徑 → python-server 起不來 → 重跑被擋 → 回滾 → python-worker 一直重啟 → 回滾 → DB 的版本紀錄變了（一般回滾被擋、`--schema-checked` 通過）
→ compose 的 DSN 指到別的 DB（一般回滾被擋、改回來之後通過）→ `latest` 是不認得 `-migrate` 的 image（用 `dbcheck-` 標籤查 DB、通過）；
結束一律清掉容器、image、網路與暫存目錄）。

**live 的 `deploy.sh` 的換檔歷史**（現況見上方「live 的 `deploy.sh` 現況」）：
* 2026-11-16（歷史紀錄，I-132）：換上 `bd89610` 的範本，只替換 `PROJECT_DIR`、`DEPLOY_BRANCH`（`init`）、`REDIS_ENV_FILE` 三行，版本以 SHA-256 固定
  （先用暫存檔名 `--preflight` 試跑，再備份、換上；經過見 `git show 85849b9:docs/plans/i132-redis-silent-disable.md` 第八節）。那一版（`abcf1c019b25`）⛔ 沒有回測檢查、migration 與回滾的步驟。
* 2026-12-02：換上 T-084＋T-087＋T-092 的範本（`8baf84f041c7`），要換的行從三行變**六行**：加 `DB_CONTAINER`＝`postgres-postgres-1`、`DB_USER`＝`trading_user`、
  `BACKUP_DIR`＝`/opt/stacks/deploy/db-backups`（新建、700）。`TRIAL_PG_IMAGE`（`postgres:16-alpine`）與 `DB_NAME`（`trading`）的範本預設值就是 live 的值，⛔ 不用改
  （2026-11-26 live 盤點確認：主機上已經有跟 live DB 同一個 `postgres:16-alpine`）。11-16 那一版備份成 `deploy.sh.bak-202612021612`。

**換檔前的 DB 核對**（之後範本改版、重做 live 的檔時照做）：
換上之前另要唯讀核對 `DB_CONTAINER`／`DB_NAME` 就是三個服務正在用的 DB：三個服務 `DATABASE_DSN` 的 host 與 database 要對得上（只取這兩項比對，⛔ 不印 DSN 與密碼），
再從 python-server 用它自己的 DSN 唯讀查實例識別（SQL 同 `deploy.sh` 的 `INSTANCE_SQL`），跟用 `DB_CONTAINER`／`DB_USER`／`DB_NAME` 查到的逐字比對；不一致就⛔ 不換檔。
2026-12-02 換檔時用的腳本是 repo 外的 `~/t092_swap/t087swap_dbcheck.sh`（T-084 計畫書第八節，原文 `git show 79f6ef0:docs/plans/t084-deploy-backtest-check.md`）。
2026-12-03 換 T-094 版時，值都沒有變，DB 核對改成在產生新檔時比對「8 個要填的值跟正在用的 `deploy.sh` 完全相同」（`git show 1095500:docs/plans/t094-deploy-gates-and-post-checks.md` 第八節）。

**換檔程序**（live 由專人執行；在 scripts 目錄、用部署帳號 `app`；指令每行 ≤ 80 字元、多行腳本用 base64 加 SHA-256 核對交付）：
1. 核對 live 現在的 `deploy.sh` 的 SHA-256，確認暫存檔名都不存在、scripts 目錄的狀態檔（`.deploy*`）沒有多出未完成標記。
2. 在 build 目錄 `git fetch origin init`（⛔ 不動工作區），`git show FETCH_HEAD:deploy.sh` 存成 `deploy.sh.tmpl`；核對範本的 SHA-256 等於 dev 算的值，
   build 目錄追蹤中的檔案⛔ 沒有修改。
3. 產生新檔（暫存檔名）：範本的 SHA-256 不符、暫存檔已存在就停下；6 行替換每一行都要剛好換到一次、跟範本相比剛好改 6 行，新檔的 SHA-256 等於 dev 算的值，
   權限沿用舊檔；任何一項不符就停下、⛔ 不留半成品。
4. 用暫存檔跑 `--preflight`，rc 不是 0 就⛔ 不換檔。
5. 備份舊檔（`deploy.sh.bak-<日期時間>`，已經存在就整串停下）、換上新檔，再跑一次 `./deploy.sh --preflight`，刪掉範本與產生腳本。
   換回舊檔：把備份複製回 `deploy.sh`，核對 SHA-256。
各次的紀錄：2026-12-02（T-084＋T-087＋T-092）見 `git show 2962099:docs/plans/t087-migration-in-deploy.md` 第七節；2026-12-03（T-094）見 `git show 1095500:docs/plans/t094-deploy-gates-and-post-checks.md` 第八節。

### python 的套件版本與升級（T-083）

`python/requirements.txt` 是**完整的精確釘版**：直接依賴 15 個、間接依賴 33 個，全部 `==`；`python/Dockerfile` 的基底 image 固定到 digest
（`python:3.11.18-slim-trixie@sha256:07d48240…`：Python 3.11.18、Debian 13.7、pip 24.0、setuptools 79.0.1、wheel 0.46.3）。
dev、live 與 `python/scripts/test.sh` 的測試 image 都由同一份 Dockerfile build，所以三者的套件完全相同。

* **為什麼**：原本只寫下限（例如 `pandas>=2.0.0`），快取一失效、重新 build 就裝到當下最新的版本，程式沒改也會換掉套件；
  2026-11-16 查到 dev 跟 live 已經差了 `fastapi`（0.163.1 vs 0.162.5），而 live 兩個 python container 正在跑的 image 已經不在 image 庫，
  想重新 build 一份一樣的也做不到。凍結 bundle 的模型檔（pickle）跨 sklearn 版本可能給出不同結果，見 `issue.md` I-116。
* **版本來源**：2026-11-16 live 的 `pip freeze --all`（python-server 與 python-worker 相同）。`pip`、`setuptools`、`wheel` 由基底 image 決定，⛔ 不列在
  `requirements.txt`。
* **`libgomp1` 刻意不釘版本**：Debian 的套件庫會移除舊版，釘了會讓之後的 build 直接失敗；改成驗收時記錄（2026-11-16：14.2.0-19，dev 與 live 相同）。
* **build 時 `pip check`**：依賴彼此衝突就讓 build 失敗。
* **比對套件清單用 `pip freeze --all | LC_ALL=C sort | md5sum`**：⚠️ 一定要 `LC_ALL=C`，`sort` 的順序跟 locale 有關（en_US 不分大小寫、C 是大寫在前），
  同一份清單在不同 locale 下 md5 不同。2026-11-16 的基準是 `39c5d9d45667ea4d872b9e746ac99600`（同一份清單在 en_US.UTF-8 下是 `1c801990…`）。
  live 2026-11-18 換上釘版的 image，部署前後兩個 python 服務都是這個 md5。
* **冷 build 的量測**（2026-11-16，這台主機、live 同時在跑）：`pip install` 42 秒、export 36 秒；`python/scripts/test.sh` 整段（含 pytest）的 MemAvailable 低點
  4840 MiB（開始時 5253 MiB）。
* **⚠️ 同一份輸入、全部用快取的 build，image ID 也會變**：BuildKit 每次都會產生新的 attestation manifest。⛔ 不能靠 image ID 認版本；
  要比內容用 layer 或上面的 md5，回滾目標要在部署前用標籤留住（見「部署腳本：失敗即停」）。
* **⚠️ Windows 的本機 venv**（`python/setup.sh`、`development-guide.md`）：這組版本在 Windows 上有沒有 wheel ⛔ 沒有驗證過。

**升級的程序**（⛔ 不要只改直接依賴，間接依賴是照 `pip freeze` 列的，不會自己跟著動）：

1. 在 dev 改釘版，一次只升級一組相關的套件；基底 image 要升級時，換 `FROM` 的 tag 與 digest，並記下新的 Python／Debian／pip 版本。
2. build 之後用新 image 的 `pip freeze --all` 重新產生間接依賴的那一段，⛔ 不手改；`pip check` 要通過。
3. `python/scripts/test.sh` 全部通過；`scripts/smoke-dev.sh` 與 `scripts/smoke-dev-worker.sh` 通過。
4. 影響 SR 計算的套件（numpy、pandas、scikit-learn、lightgbm、shap、scipy）升級時，另外做 SR 的回歸驗證，並注意 I-116（模型檔的 pickle 跨版本）。
5. 部署照「部署腳本：失敗即停」（`deploy.sh` 會替正在跑的 image 留回滾目標），部署前後比對 `LC_ALL=C` 排序的 `pip freeze` md5。

**程式註解裡的 T-083**：T-083 在 2026-11-19 收斂。`python/Dockerfile`、`python/requirements.txt`、`scripts/smoke-dev-worker.sh` 與它的測試裡的「（T-083）」是**由來標記**，
規格以本節為準。T-083 做的是：python 套件全部照 live 的 `pip freeze` 精確釘版、基底 image 固定到 digest、build 時跑 `pip check`，以及新增 worker 的 dev 驗收腳本。

**程式註解與測試裡的 T-087**：T-087 在 2026-12-03 收斂。`deploy.sh`、backend 的 migration 程式與測試、`scripts/test-deploy-sh.sh` 裡的「（T-087）」「T-087 review」是**由來標記**，
規格以本節「部署腳本：失敗即停」與 `architecture.md`「migration 的套用與啟動時的唯讀檢查（T-087）」為準。`deploy.sh` 註解的「T-087 第五節」指的是上方的
「部署失敗時」復原分支表與「從備份還原到乾淨的 DB」；測試裡的 `t087test` 只是假的 `run_id`。計畫書原文見 `git show 2962099:docs/plans/t087-migration-in-deploy.md`。

### 新增排程還要同步**前端的 job 清單**，由 `scripts/check-job-names.sh` 擋

後端的 `knownSchedulerJobs`（`api/handler/scheduler.go`）與前端有兩份對應資料，
**兩份都要跟著加**：

| 位置 | 少了會怎樣 |
|---|---|
| `frontend/src/lib/api/scheduler.ts` 的 `JobName` union | 型別騙人（label 表是 `Record<string, string>`，runtime 照常渲染），以它為 key 的 `Partial<Record<JobName, …>>` 也跟著不完整 |
| `frontend/src/routes/Scheduler.svelte` 的 `jobLabel` | **畫面上看得到**——排程頁直接渲染 `sr_analysis` 這種原始 job name |

⚠️ **這是每加一支排程就會再發生一次的漂移**：2026-09-08 發現 union 少了三個、
`jobLabel` 少了兩個，而那兩支**在 live 是開著的**（原記於 `issue.md` I-110，已收斂）。

**`scripts/check-job-names.sh` 擋住它**，由 `frontend/scripts/test.sh` 在最後呼叫
（比照 `check-dist-assets.sh`）。它做的是**雙向集合比較**：

* ⛔ **不是「後端每一項有沒有出現在前端」**——單向查漏掉「前端留著後端已移除的舊 job」。
  ⚠️ **那不會在畫面上多一列**（`{#each jobs}` 只跑 `GET /scheduler/status` 回傳的清單，
  前端的 union／label 產生不了列），壞的是**型別與資料跟後端脫節**：union 宣稱一個
  後端永遠不會回傳的 job，以它為 key 的 `Partial<Record<JobName, …>>` 跟著失真，
  `jobLabel` 也留著一個永遠不會被渲染的死 label——維護的人會以為那支排程還在；
* ⛔ **也不是整份檔案 grep**——job 名稱也會出現在**註解**裡，從 union 移除後照樣會通過。
  所以只取 union 的實際成員（`  | 'name'`）與 `jobLabel` 的實際 object key。

**為什麼是 shell 而不是單元測試**：這道檢查跨兩個語言的原始碼，而
`backend/scripts/test.sh` 只掛載 `backend/`（讀不到 `frontend/`）；前端沒有
`@types/node`，vitest 裡讀檔要多裝相依。前端腳本掛的是 repo root，兩邊都讀得到。

ℹ️ 真正的修法是讓型別從後端產生，但那需要一套產生流程，目前用這道檢查代替。

### 回測的跨 runtime 契約，由 `scripts/check-backtest-contract.py` 擋

I-137 起，回測有幾個值三個 runtime 都要相同，⛔ 只改其中一處就會判定不一致。`frontend/scripts/test.sh` 在最後（`check-job-names.sh` 之後）呼叫
`python3 scripts/check-backtest-contract.py`，比對：

* **backtrader 策略名單**（一次只接受 1 檔）：python 的 `STRATEGY_MAP`（準）、Go 的 `BacktraderStrategies`（`internal/backtest/validate.go`）、
  前端的 `BACKTRADER_STRATEGIES`（`lib/api/backtest.ts`），雙向集合比較。
* **標的數上限的預設值**：Go 的 `SetDefault("backtest.max_symbols", …)`、`backend/config.yaml` 與 `python/config.yaml`。
* **最大、最小日期**：python 的 `job_errors.MAX_DATE`／`MIN_DATE` 與 Go 的 `MaxDate`／`MinDate`。
* **兩份案例檔**，兩邊的單元測試各自跑全部案例：錯誤允許規則（`python/tests/data/backtest_job_error_cases.json` 與
  `backend/internal/backtest/testdata/job_error_cases.json`）、請求驗證（`python/tests/data/backtest_request_validation_cases.json` 與
  `backend/internal/backtest/testdata/request_validation_cases.json`），各自內容相同。

放在前端腳本的理由跟 `check-job-names.sh` 相同：要同時讀三個 runtime 的原始碼，pytest 的 container 只掛載 `python/`、
`backend/scripts/test.sh` 只掛載 `backend/`。

### 颱風假的手動休市（I-139）

年度日曆⛔ 不含當天才宣布的臨時休市。交易所公告**全日休市**時，在排程頁上方的「交易日與臨時休市」設定（規則見 architecture.md「休市日的行為」）：

1. 先看交易所的公告（證交所的天然災害休市規則：https://www.twse.com.tw/zh/clearing/suspended.html）。停班範圍（全日、上午、下午）對交易的處理不同，
   **只在公告為全日休市時**設定；只有部分時段停班而照常交易時⛔ 不要設定。
2. 選日期（今天或未來的平日）、「手動休市」，原因寫公告的出處（例如「證交所公告 11-22 颱風全日休市」），勾「我已確認交易所公告 YYYY-MM-DD 全日休市」後儲存（確認綁定日期，換日期要重新勾）。
   下一輪排程就生效；盤中才設定的話，之前已執行的輪次照實保留。
3. 設錯了用「取消這一天的手動設定」（也要填原因），回到依日曆判斷。每次儲存與取消都留在下方的操作紀錄。
4. 日曆把交易日判成休市（理論上不會，日曆逐列分類並驗年份）時，用「手動照常開市」推翻。
5. **I-123 之類的觀察窗口**遇到確認休市的日子：把日期與公告出處寫進確認休市清單（`OBS_V2_CLOSED_DAYS`），另存一份預定交易日清單補上順延的交易日（規則原文在 `git show 81deced:docs/plans/i123-i126-job-retry.md` 的「新版窗口的預定交易日」；做法摘要在 `architecture/data-pipeline.md`「live 的觀察（2026-11-13～11-27，新主機）」）。

**部署時段在休市日**：平日的休市日盤中與收盤取數不跑了，但盤前清理、`sr_zone_verify`、傍晚的評估標的池、籌碼與 SR 分析的排程還在，部署照平日的時段。
**週末**只有每天跑的 06:30 `stock_symbol_sync` 與 07:00 `delisting_reconcile`（含 08:45 前的自動重跑），其餘 cron 都只限平日——
2026-11-21（週六）的 T-088 上版前用 live 容器的 `*_CRON` 鍵核對過，08:45 之後到隔天 06:30 沒有排程。

### live 現在跑的是哪一版程式碼

**Python 是烤進 image 的**，只有 `models/` 與 `logs/` 是 bind mount（`docker inspect` 的
`Mounts` 可確認）。所以 live 跑的是**build 當下的快照**，⛔ 不會因為 repo 更新而跟著變。

比對漂移用逐檔 hash 對 git，⚠️ **不要只比一兩個檔案**——只動到某一支模組時單檔比對看不出來：

```bash
docker exec stock_trading-python-server-1 sh -c \
  "cd /app && find . -name '*.py' -not -path '*/__pycache__/*' | sort | xargs sha256sum" > /tmp/live_py.txt
# 再對每個候選 commit 用 `git show <commit>:python/<path>` 算同一組 hash 比對
```

（dev stack 的等價做法在上方「不要為了這件事重建 image」，那邊比單檔就夠，因為 dev 是
自己剛 build 的。）

**2026-09-10 實測**：live 的 108 個 `.py` 與 `0c2fd75` **逐檔完全相同**（image 建於
2026-09-08 07:13 UTC）。中間的 commit 只動 docs，所以一路對到 `cdf29b5`（09-03）都一致。

⚠️ **哪些 job 依賴 python-server**：`sr_analysis`（20:30／23:00 兩輪）經
`SRZoneHandler.RunAnalysis` → `analysis.Client` → `POST /sr-zones`；`sr_evaluation` 經
`analysisClient.RunSREvaluation`。python-worker 另外輪詢 `backtest_jobs`。
**重啟 python 服務會讓這幾條在窗口內失敗**，重啟後第一個 `/sr-zones` 還要付一次
lazy model load（4.17 MB joblib ＋ SHAP background）的暖機成本。

### 決策語意換版上 live：先更新 governance、再刷新快照

`decision_derived_view` 或 `semantic_pipeline` 的版本字串改變（例如 I-129 的 `decision-semantic-pipeline-p5`）的部署與回滾，照下面的順序做。規則原本寫在 I-129 計畫書「七」（原文見 `git show c749964:docs/plans/i129-execution-gate-authority.md`），I-129 收斂時歸檔到這裡。

**為什麼不能只換 image**（現況事實）：

* governance 只用 model hash 與 schema 查最新一筆 decision replay 結果，**不分語意版本**；live 的 `sr_evaluation` 排程停用，所以舊結論會一直沿用。
* governance 是**分析時**才套用；快照存的是當時的決策，**重用快照時⛔ 不會重新套用**最新的 governance。
* 快照重用（`POST /sr-zones` 帶 `reuse_existing=true`、trade analysis 沒帶 `force_refresh`）只檢查 timeframe 和 24 小時內，⛔ 不看版本。
* `POST /scheduler/sr-analysis/run` 會跳過「最新 K 棒不是今天」與「今天已分析過」的標的，所以觸發成功、甚至整輪成功，都⛔ 不代表快照已經換版，⛔ 不能拿來刷新。
* `POST /sr-zones` 帶 `reuse_existing=false`（預設）每次都重新分析並寫入一筆快照。

**程序**（部署與回滾都一樣；「版本」指部署或回滾之後應該出現的版本字串）：

1. 切換 image（部署或回滾）。
2. **先更新 governance**：`POST /scheduler/sr-evaluation/run` 跑一次 decision replay，等工作狀態成功；再唯讀確認同一個 model hash 有一筆建立時間晚於步驟 1 的 regression 結果。live 從來沒有這類結果（`stock_sr_regression_results` 是 0 筆）時照實記錄，gate 是 no-op。
3. **再刷新快照**：唯讀查出「過去 24 小時內有 1d 快照的標的」與「持有部位的標的」的聯集，逐檔呼叫 `POST /sr-zones`（`reuse_existing=false`）。⛔ 不用 `sr-analysis/run`。
4. **逐檔核對**：每一檔最新的 1d 快照建立時間晚於步驟 2 完成的時間，而且版本字串符合預期；核對不過的標的重跑步驟 3，全部通過才算完成。
5. 步驟 1～4 完成之前，trade analysis 一律帶 `force_refresh=true`，⛔ 不依賴重用的快照。

回滾⛔ 不需要動 DB。版本字串存在 `stock_sr_decisions.decision_derived_view_json` 的 `version` 與 `semantic_pipeline.version`。

**I-129（p5）的上線紀錄**：p5 ⛔ 沒有照這個程序上線——它跟著 2026-11-12 的主機搬遷一起上 live（新 live 的 build 目錄是 `abdc24d`，舊 live 最後一次啟動是 11-03 14:27，比 I-129 的第一個 commit 早，所以舊機⛔ 沒跑過）。2026-11-13 事後核對（新 live 11-13 10:41 的 dump，在 dev 的隔離環境查）：11-09～11-11 的 1d 決策都是 p4、11-12 起全部是 p5；每個標的最新的 1d 決策都是 p5 而且都在 24 小時內；24 小時內可能被重用的舊版快照 0 筆；沒有持有中的部位；regression 結果 0 筆（gate 是 no-op）。所以這次沒照程序**沒有留下影響**，⛔ 不需要補做。下一次換版要照程序做。

### schema migration 上 live 的程序

**入口只有一個**：`/opt/stacks/scripts/stock_trading/deploy.sh`。
它的流程見上方「部署腳本：失敗即停」（build 之後才 down；live 那份是範本只換三行）；
開關與金鑰在 scripts 目錄的 `.env`，由 compose 的 `env_file` 注入。所以：

* 變更要先**推上 `init` 分支**，deploy.sh 才拉得到。
* 它自己會 build（逐一服務、舊服務還在跑），再 `down` → `up -d --no-build`，**不要另外下 `build` 或 `up -d`**。
* `down` 到 readiness 通過之間**有停機**（build 不算在內）。
* ⛔ **不要用 repo 的 `docker-compose.yml` 操作 live**——理由見下方
  「停 live 之前先確認它是怎麼起來的」，那是會靜默關掉生產排程的操作。

**migration 是 embed 進 binary 的**，所以「schema 有沒有更新」等於「image 有沒有重建」。
`docker compose up -d` 只重建容器不重建 image（原記於 `todo.md` T-067，已收斂）。

**T-087 之後**（live 換上 T-087 的 `deploy.sh` 與程式之後）：migration ⛔ 不再在 backend 啟動時套用，改由 `deploy.sh` 在 `down` 之後、`up` 之前套用
（停機前先在拋棄式 PostgreSQL 上試跑，停機中先備份；見「部署腳本：失敗即停」），backend 啟動時只做唯讀檢查。
套用時三個應用服務都已經停了，⛔ 不會跟排程的寫入搶鎖；下面「挑窗口」的考量仍然適用在**部署時段**本身（停機的影響、部署後的確認）。
dev 的 backend 照舊在啟動時自動套用（dev compose 的 `DATABASE_AUTO_MIGRATE: "true"`）；本機直接 `go run` 時要自己設這個變數，或先跑一次 `./trading-backend -migrate=up`。

#### 挑窗口：先確認哪些排程會寫到你要改的表

`ALTER TABLE` 要 `ACCESS EXCLUSIVE`，撞到寫入就會互相阻塞。動手前先對照排程表
（現況見 [`architecture.md`](./architecture.md)），例如 `indicator_snapshots` / `signals`
的寫入者是：08:50 `pre_market`、09:00–13:55 每 5 分的 `intraday`、**15:00 `daily_close`**
（它逐檔跑 `signalEng.Evaluate`，而 `Evaluate` 第一行就是 `indicator.Compute`——**兩張表都寫**）、
16:00 池同步。→ 安全窗口是 **13:56–14:59**，或確認 `daily_close` 已跑完之後到 16:00 之前。

⛔ **偏離窗口之後，不要用「`job_runs` 全部 `success`」證明沒事。**
2026-09-01 的 migration 075 就是在 16:49 部署（窗口之外）；時序上確實避開了
`intraday` 與 `daily_close`，當下也沒看到排程層級異常——**但那不等於沒造成問題**。
同一天有 66 輪 `intraday` 回報 `success 11/11 0 failed`，而 `2454` 的指標從 11:24 起
根本沒再落盤（**那個行為已於 2026-09-02 修正**，現況見
[`architecture.md`](./architecture.md)「寫入失敗的一致性契約」；原記於 `issue.md` I-102，已收斂）。

**`job_runs` 的 `success` 只能當輔助資訊，不能單獨排除被吞掉的寫入錯誤。**

那要拿什麼判斷？**分兩種強度，不要混用**：

| 檢查 | 能證明什麼 | ⛔ 不能證明什麼 |
|---|---|---|
| 受影響表與其資料來源的**最新 `ts` 對齊**（例如 `indicator_snapshots` vs `candles`） | **目前已恢復、沒有持續落後** | **部署期間沒有缺列**——中段漏掉幾筆之後只要成功寫入一筆，最新 `ts` 就會重新對齊，缺口卻永久留著 |
| 依**各表自己的寫入契約**，檢查風險時間窗內的**預期寫入集合／筆數／事件** | 該窗內實際有沒有缺 | — |

⛔ **不同表不能套同一套比法**，因為它們與 K 棒**不是一對一**。同一檔、同一段
（`2454`，2026-09-02 09:05–10:00）的實測：

| 表 | 筆數 | 寫入契約 |
|---|---:|---|
| `candles`（1m） | **56** | 有成交就有一根 |
| `indicator_snapshots` | **12**（本次實測，非固定值） | 每輪 `intraday` 只針對**當時最新那根 candle** 嘗試 upsert（`ON CONFLICT(symbol, timeframe, ts) DO UPDATE`）。**相同 `ts` 會更新既有列而不是新增**——資料源沒推進時該輪不產生新列，寫入失敗時也不會有新列。**不保證每輪一列，更不是每根 K 棒一列** |
| `signals` | **5** | **只有訊號成立才寫**（還要過 15 分鐘 cooldown 去重），與 K 棒數量無關 |

⚠️ **右欄是寫入契約，中欄只是這一次的觀測值。** 12 與 5 都不是可以拿來當門檻的常數——
換一段時間、換一檔、或資料源推進節奏不同，數字就不一樣。**要算預期集合就照右欄的契約算，
不要照抄筆數。**

拿 56 去對 12 或 5 會得到「大量缺列」的假結論；反過來只看最新 `ts` 對齊則會漏掉中段缺口。

**證據不足時就寫「未觀察到異常」，不要寫成「已反證沒有影響」。**
**一次「偏離窗口而沒出事」也不構成安全的證明**——照窗口做。

**`lock_timeout` 要寫在 migration 裡，不能用外部 psql 設**：migration 是 backend 啟動時
由 goose 用它自己的連線跑的（`database/migrate.go` 的 `goose.UpContext`），
另一個 session 的 `SET` 對它無效。postgres 用 `SET LOCAL lock_timeout = '5s';`
放在 Up／Down 的第一行——作用域是 goose 包住該支 migration 的交易，結束即還原。

#### 套用後驗收：分「立即可驗」與「要等資料」兩類

立即可驗（migration 在 backend 啟動時就跑完）：

```sql
-- goose 版本。WHERE is_applied 不能省——goose_db_version 會留下已回捲的紀錄
SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version WHERE is_applied;

-- 型別真的變了（改欄位型別時）
SELECT table_name, column_name, numeric_precision, numeric_scale
FROM information_schema.columns WHERE table_name = '…' AND column_name = '…';
```

要等資料的（例如「某標的的指標重新落地」）**不會在部署後立刻成立**——
盤中才有 1m 寫入，部署後直接查會看到舊值，**那不代表沒修好**。
要當下就有結果就主動觸發（例如 `POST /api/v1/indicators/:symbol/compute`）。

**現況（2026-09-02 起）**：`Upsert` 失敗時 `Compute` 會**回傳錯誤且不寫 Redis**，
該端點對持久化失敗回 **503**（資料不足回 422、其他錯誤回 500）。
契約見 [`api-reference.md`](./api-reference.md)，語意見
[`architecture.md`](./architecture.md)「寫入失敗的一致性契約」。

⚠️ **判定仍然要看 DB**——但理由變了：**不是因為 API 會誤回成功**（那個行為已修掉），
而是因為**要的是資料真的落地的直接證據**。API 回 200 只證明「這一次呼叫成功」，
證明不了排程路徑在跑、也證明不了後續每一輪都寫得進去。

⛔ **在 2026-09-02 之前的舊版**，`Upsert` 失敗只記 warn 就繼續、照樣回 200——
翻更早的驗收紀錄時要記得那時的 200 不代表落盤（原記於 `issue.md` I-102，已收斂）。

#### 回滾：live 沒有執行 goose Down 的入口

`RunMigrations` 只呼叫 `goose.UpContext`，整個 repo 裡 `DownToContext` **只出現在測試**。
`compose.yml` 也只有 `build:`、沒有 `image:` tag，所以**沒有「回舊 tag」這個動作**。

* **純放寬型別的 migration（加寬欄位、加可為 NULL 的欄位）不需要回滾 schema**：
  舊 binary 對更寬的欄位完全相容。要退版就 **`./deploy.sh --rollback` 換回部署前的 image（T-092），schema 留著**，之後在部署分支 revert 那次變更。
  ⚠️ **不要為了「型別看起來太寬」去縮回去**——那才是製造風險的動作。
* 真的要縮回去時，**預設是中止而不是繼續**：先查有沒有超界的列，非零就停；
  要刪必須先匯出留底並取得人工確認，且要分清楚哪些表是可重算的衍生資料、
  哪些是**刪掉就永久消失的事件紀錄**。縮型別本身只能手動下 DDL。

### migration 的註解裡不要出現 goose 的 annotation 標記

goose 逐行掃描註解找它的 annotation 標記（加號接 `goose`），而且是看
**整行有沒有那個字串**，不是只看行首。所以連「本檔不可加 ⟨某個 annotation⟩」
這種**說明性文字**也會被當成真的 annotation，讓整支 migration 解析失敗：

```
failed to parse annotation line "-- 因此本檔**不可**加 …": not supported: invalid annotation
```

**要在註解裡提到某個 annotation 時，用文字描述而不要寫出標記字串**
（例如寫「goose 那個 NO TRANSACTION 的 annotation」）。
用反引號或引號包起來**沒有用**，goose 不管上下文。

2026-09-01 寫 `075_widen_indicator_numeric.sql` 時連踩兩次（原記於 `issue.md` I-101）。
⚠️ **`go vet` / `go build` 攔不到**——它是 goose 解析檔案時才報的。
**每份 migration 只會被它自己那個 engine 的測試載入**：
sqlite 的由 `backend/scripts/test.sh` 每次都跑，postgres 的只有
`scripts/test-postgres-migrations.sh`、mysql 的只有 `scripts/test-mysql-migrations.sh`。
所以**只改了 postgres 那一份時，常態的 `backend/scripts/test.sh` 是綠的**——
2026-09-01 就是這樣，一直到跑 postgres 腳本才看到。

### migration 的 Down 區塊也要能跑

**寫破壞性 migration（`DROP TABLE` 再 `CREATE`）時，Down 必須把前一版結構重建回來**，
不能只有 `DROP TABLE IF EXISTS`。否則往回滾越過它之後，更早那筆的 `ALTER TABLE` 會
找不到表，整條回滾鏈中斷——017／018 就這樣壞了一段時間，直到 2026-08-07 才補上真正的逆操作。
資料本來就救不回來（Up 已經刪了），Down 只需還原結構。

回滾鏈由三支測試把關（三種 engine 各一份 migration，各自的 Down 都要驗）：

- `backend/internal/database/migrate_sqlite_test.go`：**每次 `backend/scripts/test.sh`
  都會跑**（sqlite 用暫存檔，不需要 container）。這是常態的回歸保護。
- `backend/internal/database/migrate_mysql_test.go`：需要 `scripts/test-mysql-migrations.sh`。
- `backend/internal/database/migrate_postgres_test.go`：需要 `scripts/test-postgres-migrations.sh`。

**三支都採分段回滾，不是直接 down 到 0——這一點是刻意的。** 一路滾到底「沒報錯」
驗不到破壞性 migration 的 Down 重建得**對不對**：以 017／018 為例，017 的 Down 一執行
就把 018 重建的表砍掉了，所以 018 的 Down 內容只要不出錯就會過，寫錯也沒人知道。
正確做法是**越過每一筆之後立刻檢查表的形狀**：

```
down to 17  → 斷言 stock_sr_zones 有 017 版獨有的欄位（net_score / confidence_level …）
down to 16  → 斷言退回 015+016 的形狀（confidence 在、net_score 不在）
down to 0   → 斷言除 goose_db_version 外一張表都不剩
```

日後再寫破壞性 migration 時，測試要比照補上對應的中途斷言，否則那段 Down SQL
等於沒有被驗證過。

理由：手打指令會漂移，本專案已經因此踩過三個坑——以 root 執行留下 root-owned 檔案
（`backend/server` 曾被誤 commit、`backend/internal/ui/dist` 一度無法被覆寫）、
記憶體上限不足導致 Go build OOM、frontend 只掛 `frontend/` 導致 build 產物寫進
container 內憑空消失且不會報錯。腳本是這些約束的唯一真實來源。

## Decision Replay 的可重現執行（I-100）

現況規格（bundle schema、canonical 規則、四道集合檢查、readiness 判準）在
[`sr-zone-scoring.md`](./sr-zone-scoring.md)「Decision Replay 的可重現性」。這一節寫**怎麼跑**
與**驗收報告要附什麼**。

### 三條指令

```bash
# Stage 0：讀 live DB，封存凍結輸入 bundle（⛔ 不跑 replay、⛔ 不寫任何一張表）
scripts/run-evaluation.sh --as-of 2026-09-01 --symbols 2330,2454,… \
    --emit-bundle /app/baselines --limit 1500

# Stage 1：用 **after** 版本跑全候選，掃描候選（完全離線）
scripts/run-replay-offline.sh --bundle "$PWD/python/baselines/<bundle_id>" \
    --output-dir /tmp/stage1 --before-ref ecbc141^

# Stage 2：用 **before** 版本跑同一個範圍，再與 Stage 1 的輸出逐列對照
scripts/run-replay-offline.sh --bundle "$PWD/python/baselines/<bundle_id>" \
    --output-dir /tmp/stage2 --before-ref ecbc141^ \
    --after-artifact /tmp/stage1/after_artifact.json \
    --cohort-manifest /tmp/stage1/cohort_manifest.json
```

⚠️ **Stage 0 的 `--emit-bundle` 是容器內路徑**（`python/` 掛在 `/app`，所以
`/app/baselines` 就是 repo 的 `python/baselines/`）；**離線腳本的 `--bundle`／
`--output-dir`／兩份 artifact 一律用 host 絕對路徑**——它們在容器內掛在**相同的絕對路徑**上，
所以參數不需要改寫。

⚠️ **哪一個 stage 跑哪一份程式碼**（`run-replay-offline.sh` 最容易搞反的地方）：

| stage | 跑的版本 | worktree 建在 |
|---|---|---|
| 1 | **after**（要驗的新版） | `AFTER_REF`（環境變數，預設 `HEAD`） |
| 2 | **before**（對照組） | `--before-ref` |

把 Stage 1 跑在 before 版上，產出的 `after_artifact.json` 裡裝的其實是 before 的結果，
而且舊版本根本沒有 bundle CLI。⛔ **bundle 與 Stage 1 的 artifact 都不在版本 worktree 裡**
（bundle 是之後才進版控的），所以兩者各自唯讀掛載。
`REPLAY_DRY_RUN=1` 會只印出最終的 `docker run` argv 供核對，`scripts/test-replay-args.sh`
就是拿它來斷言 stage↔版本與掛載。

### 參數所有權：哪些值使用者不能給

| 值 | 誰決定 |
|---|---|
| 要比哪個 before 版本 | **使用者**（`--before-ref`）——這是唯一的版本入口 |
| `base_commit` | **腳本**，順序固定（見下方 TOCTOU） |
| `tooling_patch_sha256` | **腳本**：base 到實際套用後的 tree 的 **canonical diff** hash（`replay_args_compose()`；⚠️ 2026-09-30 ⑦a 起，原本是 worktree 的 `git diff --binary`） |
| `counterfactual_patch_sha256` | **腳本**（I-074 Stage 2 反事實模式才有）：反事實 patch 的 canonical SHA，由凍結副本推導 |
| `source_root` / `image_digest` | **腳本**：實際掛載路徑與 `docker image inspect` 推導值 |
| `runner_sha256` | **腳本**：腳本本身 ＋ `scripts/lib/replay-args.sh` 的內容指紋 |

⛔ **兩支腳本都拒絕使用者傳入**這些參數（`scripts/lib/replay-args.sh` 的
`replay_args_reject_injected`），**而且連唯一前綴縮寫都擋**——argparse 預設會把
`--image-d` 展開成 `--image-digest`，只比完整名稱的話縮寫形式會整條穿過去，
而官方注入的值排在使用者參數之前，argparse 取最後一個，使用者傳的那個就贏了。
Python 端另外用 `allow_abbrev=False` 把縮寫關掉，**兩層都要有**。
**CLI 那一端**還負責偵測**重複出現**（使用者一個、腳本一個）並中止，⛔ 不靜默採用最後一個。
⚠️ **驗證只能發生在 shell 層**：容器內的 Python 無法自己 `docker image inspect` 得知跑在
哪個 image，也讀不到容器外的 `scripts/`。

⚠️ **provenance 一律在 replay（或 Stage 0 的擷取）之後才建**：`project_modules_sha256` 記的
是「實際執行涉及的模組」，而 pipeline／serialization／summaries 等都是 lazy import 的——
太早建就會少記正是跑過的那些檔案。

**Stage 0 是封閉式允許清單**：`--as-of`／`--symbols`／`--timeframe`／`--limit`／
`--emit-bundle`／`--report-max-rows`／`--run-id`／`--pipeline-version`／`--model-path`／
`--image-digest`／`--trading-calendar` 以外**明確傳入即中止**（含「傳入的值剛好等於預設」）。
⚠️ 腳本層另外擋掉 `WRITE_DB=1`／`MODE!=evaluate`／`OUTPUT=`——`--write-db` 會讓 Stage 0
**真的寫進 live**，所以要在連上 DB 之前就擋。

### before／after 的執行模型

兩個 git worktree ＋ **同一個 image**，皆唯讀掛載。`base_commit` 的取得順序**固定**
（`replay_args_prepare_worktree`）：

```
① ref → immutable OID：  oid = git rev-parse <before-ref>^{commit}
② 用該 OID 建 detached worktree（⛔ 不是用 branch 名建）
③ 從 worktree 讀 HEAD
④ 斷言 head == oid，不符即中止
```

⚠️ 少了 ①③④，branch 在 worktree 建立後被移動時，記進 artifact 的 commit 可能已經不是
實際執行的那份程式碼。

⚠️ `tooling_patch_sha256` 取自 **實際套用後的 tree**，⛔ 不是「傳進來那個 patch 檔的 hash」。
⑦a（2026-09-30）起一律由**唯一的合成函式** `replay_args_compose()` 算：`git apply --index` 套用、
`git write-tree` 取 tree（⛔ 不建中繼 commit）、斷言工作樹**恰好等於 index**（⛔ 沒有 untracked、⛔ 沒有
unstaged——`write-tree` 只看 index，容器掛的卻是工作樹），再以 `replay_args_canonical_diff()` 算 base 的 tree
到該 tree 的 **canonical diff**（`--full-index` ＋ 全部釘死的參數、在只借物件的暫存 bare repo 計算，git config 與
屬性都改不了 bytes；定義見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的正式證據契約」）。
空 patch 的值不變（空字串的 SHA），Stage 1 與 `envcheck/` 已封存的證據不受影響；⛔ 不再 `git add -A -N`。

### 結構性離線

`run-replay-offline.sh` 用 `--network none`、**不注入任何 DB 環境變數**、程式碼唯讀掛載，
只有 `--output-dir` 可寫，且⛔ **不注入 `--model-path`**——模型是 bundle 的一部分。

### Stage 0 的整包原子發布契約

⛔ **不能逐檔 `os.replace`**：bundle 是**多檔目錄**。先建正式目錄再逐檔替換的話，別的程序
會看到半成品、失敗時正式目錄會存在、而「先 `exists()` 再發布」有 TOCTOU。
⛔ **也不能先 `os.mkdir` claim 再 rename**：那會先把一個**空的正式目錄公開出去**。

```
① staging：<baselines>/.staging-<random>/<bundle_id>/   ← 與正式路徑同一個 filesystem
② 全部檔案只寫進 staging；⛔ 正式路徑全程不得被建立
③ 逐檔 fsync ＋ fsync staging，再用**正式 loader** 完整驗證 staging
④ renameat2(RENAME_NOREPLACE)：成功 → 正式路徑**一次完整出現**；EEXIST → ⑤
⑤ 用正式 loader 驗既有那份，再比「六份 payload 的完整 SHA-256 mapping」：
      相同 → no-op；任一不符 → **中止**（⛔ 不覆蓋、⛔ 不刪除）
⑥ 兩條成功路徑都要在回傳前 fsync <baselines>
⑦ finally：只刪本次的 .staging-<random>；⛔ 任何情況都不碰正式路徑
```

⛔ **`os.rename` / `os.replace` 不能用來發布目錄**：POSIX 的 `rename()` 會**直接蓋掉既有的
空目錄**。⛔ probe 不通過（filesystem 不支援 `RENAME_NOREPLACE`，或 staging 與正式路徑跨
filesystem 而回 `EXDEV`）即 **fail-closed，沒有弱化的 fallback**——用弱化保證去發布「不可
竄改的證據」是本末倒置。補救是**讓最終的 `python/baselines/` 本身落在支援的 filesystem
上**（搬移或重新掛載後重跑），⛔ 不是「產在別處再搬進來」（跨 filesystem 時 `mv` 會退化成
copy ＋ delete）。

**失敗後的正式目錄狀態依執行前狀態分流**：

| 執行前 | 失敗後必須 |
|---|---|
| 正式目錄不存在 | **仍不存在** |
| 已存在（同 ID 既有 bundle） | **逐位元完全不變**，且仍能通過正式 loader |
| 已存在但為空或損壞 | **同樣逐位元不變**；⛔ 不自動刪除，fail-closed 並指出需人工處理 |

**commit point**：④ 的 rename 成功即是邏輯上的 commit。之後 ⑥ 的 fsync 若失敗，那是
**獨立狀態「已發布且 loader-valid，但 durability 未確認」**——回**專屬結束碼 3**
（`EXIT_DURABILITY_UNCONFIRMED`），⛔ 不刪除正式路徑。重跑同一條指令會走 no-op **並重新
fsync**。no-op 路徑的 fsync 失敗回同一個碼，且⛔ 完全不修改正式目錄。

### 驗收報告必須附什麼

1. **cohort 指紋**：`bundle_id`、`after_artifact.json` 的 SHA-256、`cohort_manifest.json` 的
   key 數；
2. **凍結輸入 bundle**：`python/baselines/<bundle_id>/` 已進版控的路徑；
3. **涵蓋全部候選的逐列比較 artifact 及其 SHA-256**（`comparison_artifact.json`，⛔ 不截斷；
   `report.json` 只是人讀摘要）。
   ⚠️ **Stage 2 有兩種終止狀態**：before／after 的候選集合不一致時**不會有 comparison
   artifact**，而是 `candidate_mismatch.json` ＋ **結束碼 4**（`EXIT_CANDIDATE_MISMATCH`）
   ——那一份就是該次的證據（含完整差集與兩側逐列 row），且該結果**直接判為分支 C**
   （I-074 的舊比較模型；⚠️ I-074 的正式判讀已改用 v3 比較模型、⛔ 不走這條路徑，見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的反事實 replay 路徑與 tooling patch」；歷史：`git show 20eacb2:docs/issue.md` 的 I-074「關閉條件」）。⛔ 此時不產出 comparison／report 是**預期的**，不是失敗殘骸；
4. **跨日證據**：⛔ **D 日跑、D+1 日載入同一份再跑**，輸入指紋與逐列結果相同。
   ⚠️ **同一天跑兩次證明不了任何事**——當日資料本來就沒變。
   ⚠️ **⛔ 不是「D 日產 bundle」**（2026-09-15 更正）：bundle 是 2026-09-11 就凍結並進版控的
   那一份，⛔ 不得重產——每過一天還原係數還會再變，重產出來的是**另一份**輸入
   （實證見本文件上方「凍結 bundle 一旦選定就不得重產」）。

#### ⛔ 凍結 bundle 一旦選定就不得重產

⚠️ **每過一天還原係數還會再變**，重產出來的是**另一份**輸入——要換 bundle 等於整個驗證重來。

**2026-09-11 的實證**（原記於 `issue.md` I-100，已於 2026-12-02 收斂；原文 `git show f664ced:docs/issue.md`）：同一條 Stage 0 指令在 D 日與 D+1
各跑一次，列身分集合完全相同（14,352 列），但**產出的是不同的 bundle**：

| | D 日 | D+1 |
|---|---|---|
| `bundle_id` | `…_5e92c731` | `…_`**`5d7ecb10`** |
| 變動的 payload | — | **只有 `candles.json.gz`** |
| 變動範圍 | — | `2330`（1500 列）＋ `00981A`（311 列）＝ **1811 / 14352** |
| 變動欄位 | — | `adj_factor` ＋ OHLC；⚠️ **`volume`／`vol_factor` 完全沒動** |

成因是當天 06:30 的 `corporate_action_sync` 重算了還原係數——兩檔都有
`DIVIDEND_CASH` 且 `volume_factor=1.0`，**現金股利只動價不動量**，與欄位分佈完全吻合。

⚠️ **由此得到兩條硬性結論**：

1. ⛔ **bundle 選定後不得重產**——`python/baselines/<bundle_id>/` 進版控後就是唯一真相。
2. ⚠️ **任何「跨日比對 candles」的驗證都要先假設還原價會動**，
   ⛔ 不能把「今天的還原價」與「昨天算出來的結果」直接相比而不檢查係數。

#### loader 的失敗行為：一律中止，⛔ 不產出看似可比的報告

`load_bundle()` 在輸入指紋漂移時**中止**，⛔ 不會照樣輸出一份看起來可比較的報告。
**2026-09-21 對正式 bundle 的副本逐項實測**：

| 竄改方式 | 結果 |
|---|---|
| payload 內容（一個 byte） | `BundleError: <檔名> 的 SHA-256 不符` |
| `manifest.json` 裡記的 hash | `BundleError: manifest.json 的 SHA-256 不符` |
| 刪掉一份 payload | `BundleError: bundle 目錄內容不符：缺 [...]` |
| 目錄 basename 與 `manifest.bundle_id` 不符 | `BundleError: 三方相等契約不成立` |

⚠️ **要測「竄改 manifest」時目錄名必須保持正確**，否則先撞到「三方相等」那道，
⛔ 驗不到 manifest 自己的 hash 檢查。

⚠️ **preflight 與指紋檢查失敗不計入「一次正式 scan」**（「正式 scan 的計次裁決」；歷史：`git show 20eacb2:docs/issue.md` 的 I-074）：
那是輸入還沒就位，不是驗證跑過了。

### I-074 Stage 1 的正式執行程序

⚠️ **六個角色共用同一個 image ID 與同一份 run identity**——⛔ 跨日的三趟跑在不同 image 上，
整組證據就不可比。

```text id="i074_stage1_flow_001"
① pin      ⚠️ **正式流程寫成腳本**（⛔ 不要整段貼進互動 shell——最後的 `exit` 會關掉它）：

             set -euo pipefail
             if REPLAY_IMAGE_ID="$(scripts/pin-replay-image.sh <bundle>)"; then
               export REPLAY_IMAGE_ID
             else
               pin_rc=$?
               echo "pin 失敗（rc=$pin_rc）——⛔ 不要執行後面任何一步" >&2
               exit "$pin_rc"
             fi

           ⚠️ **⛔ 不可寫成 `export VAR="$(...)"`**：bash 的 `export` builtin 成功會
              **掩蓋 command substitution 的非零結束碼**——pin 回 3（durability 未確認）
              時整行仍是 0。實測：`export V="$(exit 3)"` → **rc=0**；拆開寫 → rc=3。
           ⚠️ **⛔ 「拆成兩行」也不夠**：沒有 `set -e` 時，第一行回 3 之後第二行照樣執行。
           ⚠️ **⛔ 連 `if … else echo …; fi` 也不夠**：`echo` 是**成功**的指令，
              所以整個 `if` 最終仍回 **0**，流程會繼續、原始的 3 也不再是終端碼。
              實測：`if V="$(exit 3)"; then :; else echo x; fi` → **rc=0**；
              捕捉 `pin_rc=$?` 後才是 3。**必須 `exit "$pin_rc"`。**
           ⚠️ **互動 shell 沒有自動停止這回事**：那時這一步是**人工停止點**——
              ⛔ 看到非零就不要往下做，⛔ 不要假裝它會自己擋。
           ⚠️ 已有 identity 時⛔ 不 build、⛔ 不改 created_at，只重新 fsync
② probe    MEASURE_PEAK=1 scripts/run-replay-offline.sh \
             --bundle <bundle> --output-dir <probe 目錄> \
             --before-ref ecbc141^ --i074-capacity-probe
           ⚠️ quota 固定 200、載入全部 11 檔與模型；⛔ 不發布 after／cohort
③ D       scripts/run-replay-offline.sh \
             --bundle <bundle> --output-dir <D 目錄> \
             --before-ref ecbc141^ --i074-preflight
④ D+1     隔天在新的正式執行腳本裡，**重新執行步驟 ① 的完整 guarded pin 區塊**
           （環境變數⛔ 不會跨 session／重開機保存），再跑與 ③ 相同的指令、
           **只換 --output-dir**
           ⚠️ ⛔ **不是「只重跑 assignment ＋ export」**——那會把剛修掉的結束碼問題
              原樣帶回來（pin 回 3 時整段仍以 0 結束）。要連 `if/else/exit` 一起。
           ⚠️ 既有 identity 會走 no-op，⛔ 不 build，取得的是**同一個** image ID
⑤ 仲裁    scripts/run-i074-stage1.sh --d <D>/after_artifact.json \
             --d1 <D+1>/after_artifact.json --crossday-output-dir <cd 目錄> \
             --evidence-root python/baselines/i074_stage1 --source <其餘六份>
           ⚠️ D／D+1／crossday 三份由 orchestrator **自己綁定**，⛔ 不接受 --source 覆寫
⑥ 修復    rc=3 時：scripts/finalize-evidence.sh --evidence-root <同一路徑> \
             --recover-durability
```

✅ **2026-09-18：Stage 1 已完整跑完（D／D+1／仲裁），`outcome = MATCH`（rc=0）**，
證據封存在 `python/baselines/i074_stage1/`。⚠️ 候選數 **156 > 0**，⛔ 分支 A 已排除。
⚠️ **⑤ 的 comparator 要同時載入兩份 78 MB artifact（實測約 730 MiB），常態的 531m ⛔ 不夠**
——這次是停掉全部常駐 container 再以 `MEM=900m` 跑過的，⛔ **那是權宜之計**，
Stage 2 會撞上同一道牆。見 [I-117](./issue.md#i-117stage-1-的-comparatorfinalizerrecovery-整份載入兩份-after-artifact超過-mem-guard)。

⚠️ **2026-09-17：③ 的 OOM 已修**——第一次實跑被 cgroup OOM 殺掉（結束碼 137、
⛔ 沒有產出任何 artifact、燒掉 183 分鐘）。⛔ **成因⛔ 不是 replay 過程累積**
（實測過程中 RSS 穩定在 190～205 MiB），是**最後一步整份 JSON 一次成形**：
序列化增量實測 **+351 MiB**，基礎 195 ＋ 351 ＝ 546 MiB 超過上限 504m。
改成串流寫出後降到 **+2 MiB**。⚠️ `--i074-capacity-probe` 的 quota 固定 200，
**量不到尾段的峰值**——⛔ 那個缺陷仍在，⛔ 不要再拿 probe 的結果當「全量跑得動」的依據。
調查與修正的經過（歷史）見 `git show 20eacb2:docs/issue.md` 的 I-074「③ 第一次執行：OOM 失敗」與「修正（2026-09-17）」。

⚠️ **③ 開跑之後、⑤ 仲裁通過之前，這個 repo ⛔ 不得再有新 commit**（2026-09-17 查證）：

`provenance_differences()` 逐欄比對**全部 10 個** provenance 欄位，**唯一允許不同的是
`argv` 裡的 `--output-dir`**。而 `base_commit` 取自 worktree 的 OID ＝ **執行當下的 HEAD**
（`replay_args_prepare_worktree`），所以 D 與 D+1 之間只要 HEAD 動過一次，
跨日比對就會判 **`MISMATCH`（rc=5）**——⚠️ 那是**終止狀態、要立案調查**，
⛔ 不得以重跑覆蓋，等於整整兩趟 6 小時作廢。

| 動作 | 影響 |
|---|---|
| D 之前 commit | ✅ 安全（D 與 D+1 都會用新的 HEAD） |
| **D 與 D+1 之間 commit** | ⛔ **base_commit 漂移 → rc=5** |
| 工作樹有未 commit 的改動 | ✅ 不影響——worktree 是從 OID **乾淨 checkout**，`tooling_patch_sha256` 只反映 `TOOLING_PATCH` 有沒有傳（沒傳就是空字串的 `e3b0c442…`） |
| probe（②）與 D／D+1 的 `base_commit` 不同 | ✅ 不影響——finalizer 的 `verify_evidence_graph()` 只要求**所有檔案同一個 `bundle_id`**、**所有 provenance 同一個 `image_digest`**，以及 **probe 三份之間**完全相同；⛔ 它不要求 probe 與 D／D+1 的 `base_commit` 一致 |

⚠️ **例外：③ 失敗且⛔ 沒有產出 artifact 時，凍結窗口⛔ 不成立**——
沒有東西需要對齊，而修復往往就是要改程式。⛔ 不要讓這兩條規則互相卡死。

⚠️ 所以**要上版就趁 ③ 開跑之前**。一旦 D 跑完，就進入「⛔ 不得 commit」的窗口，
直到 ⑤ 仲裁拿到 0（或 3 修復完成）為止。

⚠️ **`--before-ref` 是必填的，⛔ 即使 Stage 1 根本不用它**（2026-09-17 正式執行時踩到）：
`run-replay-offline.sh` 對 `--bundle`／`--output-dir`／`--before-ref` 三者一律強制檢查，
但 Stage 1 的 worktree 建在 `AFTER_REF`（預設 HEAD），`--before-ref` **只進 provenance**、
不影響這一趟跑什麼程式碼。I-074 的 before 版固定是 **`ecbc141^`**（`ecbc141` ＝ T-044
Lifecycle Engine 抽離，`lifecycle_engine.py` 是該 commit 才新增的）。
⚠️ 用 `ecbc141^` 這種**綁定固定 SHA** 的寫法，D 與 D+1 才會拿到同一個值——
⛔ 不要寫成 `HEAD^` 之類會隨時間漂移的表達式。
**維持必填**（I-115，2026-12-02 使用者裁決；review 建議）：Stage 1 用 `AFTER_REF` 選程式版本，`--before-ref` 留在執行來源紀錄；跨日比對只忽略 `--output-dir` 的值，I-129 也沿用這個契約。改成選填會增加新舊紀錄的相容性成本，所以⛔ 不改。

⚠️ **`REPLAY_DRY_RUN=1` 對 ⑤ ⛔ 無法端到端**（2026-09-18 實測）：orchestrator 的
comparator 在 dry-run 下**只印 argv、⛔ 不產出 `crossday_artifact.json`**，而 finalizer 的
`replay_args_require_file` 要求那份來源檔存在，於是整串在 finalizer 卡住（rc=1）。
⛔ **那不是設定錯誤**，是 dry-run 與「orchestrator 自己綁定本次產物」的固有矛盾。
要驗參數形狀就**分兩段各驗一次**：comparator 用 `compare-replay-crossday.sh`、
finalizer 用 `finalize-evidence.sh` 並自備一份 placeholder crossday artifact。

**結束碼**（⚠️ 都是**終止狀態**，⛔ 不是失敗殘骸）：

| rc | 意義 |
|---|---|
| 0 | 跨日逐列結果與執行身分都相同（`MATCH`） |
| **5** | 不一致——⚠️ **證據已完整發布**；⛔ 立案調查，**不得以重跑覆蓋或取代** |
| **3** | evidence 已發布但 **durability 未確認**——⛔ 不刪除，用 `--recover-durability` 修復 |
| 1 | 一般失敗（輸入不合法、validator 不過）——⛔ 此時不留下任何 artifact |

#### ⑦ 判讀：⚠️ **exit code 與決策樹是兩個不同維度，⛔ 不要混在一起看**

| 維度 | 問的問題 | 看哪裡 |
|---|---|---|
| **⑤ 的 exit code** | **跨日重現性**——同一份 input／code 在兩天跑出來一不一樣 | `run-i074-stage1.sh` 的 rc（0／5／3） |
| **決策樹 A／B／C** | **RR 解耦驗證**——有沒有列符合觸發條件、行為是否如預期 | D+1 的 `after_artifact.json` 逐列 |

⛔ **rc 不是 0 就⛔ 不要進 A／B／C 判讀**——跨日都對不起來的話，逐列結論沒有意義：

```text id="i074_verdict_order_001"
rc=3 → 先跑 ⑥ recover-durability，修完再看 rc
rc=5 → ⚠️ 跨日不一致。證據已封存，⛔ 立案調查，⛔ 不得重跑覆蓋。
        ⛔ 這⛔ 不是決策樹的 C——C 是「候選行為不符預期」，
        rc=5 是「同一份東西兩天跑出不同結果」，比 C 更根本。
rc=0 → ✅ 才進入下面的 A／B／C
```

**取候選數**（`rr_decoupling_candidate` 為 `true` 的列）——⚠️ **封存後要讀 evidence root
裡的 `.json.gz`**，⛔ 不要再讀 repo 外那份未壓縮的 operational artifact（它是暫時產物）：

```bash id="i074_count_candidates_001"
python3 -c "
import gzip, json
p = 'python/baselines/i074_stage1/d1/after_artifact.json.gz'
d = json.loads(gzip.decompress(open(p, 'rb').read()))
rows = d['rows']; cand = [r for r in rows if r.get('rr_decoupling_candidate') is True]
print('總列數', len(rows)); print('候選數', len(cand))
for r in cand[:20]:
    print(' ', r.get('symbol'), r.get('as_of'), r.get('lifecycle_phase'), r.get('setup_rr_qualified'))
"
```

⚠️ 要做**完整驗證**（SHA、schema、跨檔關聯）時⛔ 不要自己解壓比對，
用正式 loader：`replay_bundle.load_canonical_evidence_artifact()`，
它會一併驗 canonical gzip 的 round-trip 與 artifact kind。

| 候選數 | 分支 | 下一步 |
|---|---|---|
| **0** | **A** | ⚠️ 記錄實際掃描的標的、日期範圍、載入根數、eligible rows、模型 bundle 與設定 → 轉為**已知限制**歸檔 → **本筆關閉**。⛔ **不必再跑 Stage 2**（省下 before 那趟約 3.7 小時） |
| **> 0** | **B 或 C** | 需要 Stage 2（before 全掃）才分得出來。⚠️ 先核對 `candidate_mismatch.json` 是否存在——**before／after 的候選集合不一致直接是 C**，⛔ 此時沒有 comparison artifact |

⚠️ **B 的「如預期」有明確定義**（見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的晉升與 B／C 判讀器」的「B／C 判讀規則」），⛔ 不是判定當下的主觀認定；
⚠️ **before 有兩種合法形狀**（`CONDITIONAL_HOLD → HOLD` 與 `CONFIRMED`／`CONTINUATION` → `HOLD`），
⛔ 只認一種會把另一種合法命中誤判成 C。

⚠️ **三個位置完全分離**：operational artifact 與執行 log 都在 **repo 外**；
archived evidence 在 `python/baselines/i074_stage1/`，**finalizer 執行前必須完全不存在**
（整包一次 rename 發布：正式路徑由「不存在」直接變成「完整」）。

⚠️ **run identity 的路徑固定由 `XDG_DATA_HOME` 推導**，⛔ 沒有覆寫參數——
測試改覆寫 `XDG_DATA_HOME` 本身。

#### finalizer 的 CLI matrix

| | **normal finalization** | **`--recover-durability`** |
|---|---|---|
| evidence root | 必填 | 必填 |
| 9 份 `--source` | **全部必填** | ⛔ **一律禁止** |
| `--run-identity`（same-path 唯讀掛載 ＋ 腳本注入） | **必填** | ⛔ **禁止**（只讀 evidence 內的 archived copy） |
| `--recover-durability` | ⛔ 禁止 | 必填 |
| provenance 注入參數 | 依 worktree／tooling-patch 推導後注入 | 同左，但**用途是比對**——見下 |

⚠️ **recovery 的那五個注入值⛔ 不是拿來建新 provenance**：它們用來**確認 recovery 跑的是
同一份程式碼**——以本次執行身分逐欄比對 archived `finalizer_provenance` 的
`image_digest`／`base_commit`／`tooling_patch_sha256`／`runner_sha256`／`source_root`／
**`runtime_settings`** 六欄，**任一不符就在 fsync 之前中止**。
⛔ 不比 `argv`（兩種模式天生不同）、`project_modules_sha256`（recovery 不讀 operational
inputs，載入集合本來就較少）、`python_version`／`pip_freeze_sha256`（由 image 決定）。

⚠️ **`bundle_id` 的比對時點依角色分四類**——共同點是「缺檔／schema／`expected_image_id`／
image 存在」四項**一律在 `docker run` 之前**，差別只在 `bundle_id` 何時才有第二來源：

| 角色 | `bundle_id` 比對時點 |
|---|---|
| probe／D／D+1（runner） | **Docker 前**——只有它們手上有 `--bundle` path |
| comparator | 容器內：兩份 after 讀進來之後、**crossday 發布之前** |
| normal finalizer | 容器內：**階段 A**，manifest／fsync／rename 之前 |
| recovery | 容器內：全圖驗證，**fsync 之前** |

⛔ **不得為了統一而在 comparator／finalizer／recovery 的 host 端補一個 bundle path**——
那等於把 operational input 帶進不該有它的角色。

#### ⚠️ 寫多輪計畫書的兩條守則

這兩條是 I-074 Stage 0／1 共 42 個版次換來的，⛔ 不是抽象原則：

1. **改版時⛔ 不得刪除任何既有契約條款**，只能改寫表達或補強；精簡只能作用在敘述文字上，
   ⛔ 不能作用在**可驗證的條款**上。⚠️ 整段重寫最容易犯——實際發生過兩次
   （validator 的來源綁定、crossday 的型別契約各弄丟一次，都由 review 抓回來）。
2. **改動任何正文條款後，必須同步檢查測試矩陣裡對應的那一條**；
   驗證要**限定在計畫書正文的行號範圍內**——⛔ 全檔 grep 會被修訂紀錄的命中掩蓋
   （曾因此讓「正文根本沒改到」過關）。
   ⚠️ 光有原則不夠，所以還要：**修訂紀錄裡每條新增契約都標註對應的測試項編號**——
   漏標就會在寫修訂紀錄當下卡住，⛔ 不必等下一輪 review。

⚠️ 另有一條與此相關的**增補式修訂**風險：插入點若落在**表格內部**，會把後面的列切出表外
（Markdown 不會把它算進那張表）。這個錯在 I-100 與 I-074 各發生過一次。

### I-074 Stage 2 的 B／C 判讀與 image 還原（現行，可以照著執行；2026-10-30 T-077 整理）

I-074 已於 2026-10-29 收斂（判讀 **B**）。T-077 刪除 Stage 2 的執行工具之後（下面各節標了「已退役」的入口），**仍然可以執行的只有兩件事**：
從已 commit 的 evidence 重跑 B／C 判讀，以及還原判讀要用的 image。判讀器的依賴與規則見
[`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的晉升與 B／C 判讀器」。

| 前置條件 | 內容 |
|---|---|
| evidence | `python/baselines/i074_stage2/evidence/` 已 commit。`scripts/test-replay-args.sh` 的「封存證據的固定值」驗兩份 patch 與 `evidence_manifest.json` 的 SHA-256；⛔ 不驗 manifest 列出的 artifact 內容（那由判讀器的驗證模式驗） |
| `base_commit` | manifest 的 `finalizer_provenance.base_commit`（`832f678…`）在 repo 裡可達。判讀器在它的暫存複本裡執行驗證，不可達就拒絕判讀 |
| image | `sha256:2a90ad1c1dd801d59373988a4d84afe1437cbee62ccab3709b06cfa8f7da5027` 在本機。它目前也是 live `stock_trading-python-server:latest` 的 image：重新 build 上版之後會失去 tag、可能被清掉，那時先還原（下面） |
| 可用空間 | 暫存複本是 `git clone --no-hardlinks`；空間不夠就停，⛔ 不改回 hardlink |

**還原 image**（只在 image 不在本機時）：

```text id="i074_stage2_restore_usage_001"
docker image inspect sha256:2a90ad1c1dd801d59373988a4d84afe1437cbee62ccab3709b06cfa8f7da5027 >/dev/null 2>&1 && echo "已在本機，⛔ 不需要還原"
scripts/restore-replay-image.sh --stage 2 "$PWD/python/baselines/b1_20260901_1d_74350966_5d7ecb10"
```

stdout 只印 `sha256:…` 一行（非零時 stdout ⛔ 無輸出）。它讀 repo 外的 identity：
`${XDG_DATA_HOME:-~/.local/share}/stock_trading/i074_stage2/run_identity.json`。tarball 的規則如下表。

**tarball 的保存與還原**（review 要求寫死位置與驗 SHA 的步驟）：

| 項目 | 規則 |
|---|---|
| 位置 | `${XDG_DATA_HOME:-~/.local/share}/stock_trading/i074_stage2/images/<image hex>.tar`，旁邊一份 `<image hex>.tar.sha256`（⛔ 不放 repo、⛔ 不放 `/tmp`） |
| 建立 | `pin-replay-image.sh --stage 2` 在建立 identity 之後 `docker save`（temp → sha256 → rename）；既有 tarball **先驗 SHA**、⛔ 不覆寫 |
| 還原 | `scripts/restore-replay-image.sh --stage 2 <bundle>`：① 讀 identity 的 image ID ② **先驗 tarball 的 SHA-256** ③ `docker load` ④ **再驗 image ID 等於 identity 的 `expected_image_id`** ⑤ 重新掛上專用 tag——任一步不符即中止，⛔ 不改為重建 |
| 驗 SHA 的規則 | ⚠️ **⛔ 不用 `sha256sum -c`**：它驗的是 sidecar 裡寫的檔名，sidecar 改指向同目錄的合法 decoy 就能繞過。改由 `scripts/lib/image-tarball.sh` 驗：sidecar **恰好一行**、檔名**恰好是 `<hex>.tar`**、讀出 digest 後**對 tar 本身重算** |

**B／C 判讀器**（由人執行；唯讀、可以重跑）：

```text id="i074_stage2_judge_usage_001"
# ⚠️ 一律直接執行（#!/bin/bash -p）；⛔ 沒有參數
REPLAY_IMAGE_ID=sha256:2a90ad1c1dd801d59373988a4d84afe1437cbee62ccab3709b06cfa8f7da5027 scripts/judge-i074-stage2.sh
```

與 ⑩ 的入口同一套 bootstrap（`$-` 含 `p`、清 `BASH_ENV`／`ENV`／`LD_*`／`PYTHON*`／`GIT_*`、PATH 固定、本腳本 ＝ HEAD）→ 讀
`evidence/evidence_manifest.json` 的 `finalizer_provenance.base_commit` → 確認可達 → 暫存複本（`git clone --no-hardlinks` ＋ detached checkout）→
暫存複本的 `finalize-stage2-evidence.sh --verify-promotion-staging <真正 repo>/…/evidence --target evidence --judge`（錨點與判讀規則都是
`base_commit` 那一版；驗證與判讀在同一個 Python 程序）→ stdout 印那一行 JSON（`verdict.verdict` 是 `B` 或 `C`）。結束碼 `0` ＝ 已判讀
（B 與 C 都是 0）、`1` ＝ 拒絕判讀（⛔ 不輸出 B／C）。⛔ 不取鎖、⛔ 不寫真正 repo，可以重跑。規則見
[`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的晉升與 B／C 判讀器」。

預期的輸出就是 ⑪ 的正式值（sr 的同一節）：`verdict.verdict` **B**、`base_commit` `832f678…`、`manifest_sha256` `d5cf0629…`、
`identity_sha256` `a02bf3bd…`。

**測試**：`scripts/test-judge-i074-stage2.sh`（由 `python/scripts/test.sh` 呼叫；合成 repo，⛔ 不需要 docker 與 image）。
判讀器的程式⛔ 不再修改；要改得先補測試。

⑪（2026-10-29）以簡易指令 `s11`（`s11 status` 由使用者查排程狀態、`s11 judge` 逐項判定前置條件之後呼叫判讀器一次）執行，判讀 **B**；
執行紀錄（歷史）見 `git show 20eacb2:docs/plans/i074-stage2-step11.md` 的「十三」（✅ review 通過）。`~/.local/bin/s11`（以及 ⑨-1、⑨-2 的 `s91`、`s92`）已於 2026-10-29 I-074 收斂時依使用者確認刪除；腳本原文見同一份計畫書的「三之一」。

### I-074 Stage 2 的環境見證程序（2026-09-23 實作 ③b；✅ review 通過）

⚠️ **已退役（T-077，2026-10-30）**：本節的入口（`finalize-stage2-evidence.sh --envcheck`／`--recover-envcheck`）已自 repo 刪除，最後版本見 `c6c2481`（例如 `git show c6c2481:scripts/finalize-stage2-evidence.sh`）。本節保留作為紀錄，⛔ 不能再照著貼上執行；仍然可以執行的判讀與 image 還原見「I-074 Stage 2 的 B／C 判讀與 image 還原」。`pin-replay-image.sh --stage 2` 仍在，但 Stage 2 的 identity 與 tarball 都已建立，⛔ 不需要再 pin。

⚠️ **為什麼有這一段**：Stage 1 釘住的 image（`sha256:d66030dca485…`）已不在本機——當時 pin 用的
tag 與 `python/scripts/test.sh` 等腳本共用，也⛔ 沒有任何備份。使用者裁決 **兩側都在新 image 重跑**：
先在新 image 上以原始 `e1cbbbd` 跑一趟 **after' 見證**，逐列與已封存的 Stage 1 D+1 比對，
**逐位元相同**才證明新舊 image 對這份 bundle 等價。完整契約見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的環境見證契約」（原文：`git show 20eacb2:docs/issue.md` 的 I-074 Stage 2 計畫書
「二、⑤」與 ③ evidence contract「三之三」）；本節只寫**操作程序**。

```text id="i074_stage2_envcheck_flow_001"
① pin      ⚠️ 與 Stage 1 相同的 guarded 寫法（⛔ 不可寫成 `export VAR="$(…)"`，理由見上一節）：
             set -euo pipefail
             if REPLAY_IMAGE_ID="$(scripts/pin-replay-image.sh --stage 2 <bundle>)"; then
               export REPLAY_IMAGE_ID
             else
               pin_rc=$?; echo "pin 失敗（rc=$pin_rc）——⛔ 不要執行後面任何一步" >&2; exit "$pin_rc"
             fi
           ⚠️ `--stage 2`：**專用 tag** `stock-trading-python-replay:i074-stage2`（⛔ 不接受 PY_IMAGE）、
              Stage 2 自己的 identity、`docker save` tarball（見下方「tarball」）
           ⚠️ **2026-09-23 裁決：採用既有 image、⛔ 不重新 build**——加上
              `--adopt-image sha256:2a90ad1c1dd801d59373988a4d84afe1437cbee62ccab3709b06cfa8f7da5027`
              （`stock_trading-python-server:latest`，套件指紋與 Stage 1 完全相同；重新 build 會吃到
              已更新的 layer cache）。採用前腳本會**在該 image 內**比對 `{pip_freeze_sha256, python_version}`
              與 Stage 1 信任錨，⛔ 不同即中止
② 見證趟  AFTER_REF=e1cbbbd I074_STAGE=2 scripts/run-replay-offline.sh --bundle <bundle> \
             --output-dir <run 目錄>/witness --before-ref 'ecbc141^' --i074-preflight
           ⚠️ `AFTER_REF=e1cbbbd`：after' 跑的是**原始 e1cbbbd**、⛔ 不設 TOOLING_PATCH（E7 會擋）
           ⚠️ `--before-ref` 與 D+1 相同；Stage 1 模式⛔ 不使用它，只是 CLI 必填（I-115，維持必填）
           ⚠️ `I074_STAGE` 是封閉列舉（1／2），只決定用哪一份 identity，⛔ 不是路徑
           ⚠️ **E7 在 Docker 之前就驗**：runner 用 Stage 1 信任錨比對這一趟的 base commit 與
              tooling patch——錯設 AFTER_REF 或殘留 TOOLING_PATCH 會**立刻**中止（⛔ 不燒完一整趟）
③ 判定    scripts/finalize-stage2-evidence.sh --envcheck --run-dir <run 目錄>
           → python/baselines/i074_stage2/envcheck/（EQUIVALENT 與 NOT_EQUIVALENT **都發布證據**）
④ 修復    rc=3 時：scripts/finalize-stage2-evidence.sh --recover-envcheck
```

| 結束碼（③／④） | 意義 | 下一步 |
|---|---|---|
| **0** | EQUIVALENT | 可以進入 ③d（Stage 2 其餘實作） |
| **7** | NOT_EQUIVALENT——⚠️ **證據已發布** | ⛔ **停在 before 之前**、另立 issue；⛔ 不得改用 after' 取代 D+1、⛔ 不得放寬判定後重比 |
| **3** | 已發布但 durability 未確認 | `--recover-envcheck`（⛔ 不刪除、不重跑 replay） |
| **1** | 其他失敗（含 E7：見證趟跑錯版本或套了 patch——那⛔ 不是環境見證，⛔ 不發布） | 依錯誤訊息處理 |

**tarball 的保存與還原**：已搬到「I-074 Stage 2 的 B／C 判讀與 image 還原」（T-077）。

**凍結窗口 A**：從 ② 開跑到 `envcheck/` 已 durable 且結束碼是 0 或 7 為止（若先回 3，延續到
`--recover-envcheck` 完成），⛔ 不得 commit 動到 `python/`、`scripts/`、`.gitattributes` 的變更。

⚠️ **`envcheck/` 與 `python/baselines/i074_stage1/` 必須一起保存**：Stage 2 的證據以 Stage 1 的
manifest 為信任錨，單獨搬走會斷鏈。

### I-074 Stage 2 的正式證據與 failed record 程序（2026-09-24 實作 ③d；✅ review 通過）

⚠️ **已退役（T-077，2026-10-30）**：本節的入口（`finalize-stage2-evidence.sh` 的各模式）已自 repo 刪除，最後版本見 `c6c2481`（例如 `git show c6c2481:scripts/finalize-stage2-evidence.sh`）。本節保留作為紀錄，⛔ 不能再照著貼上執行；仍然可以執行的判讀與 image 還原見「I-074 Stage 2 的 B／C 判讀與 image 還原」。Python 那一半（`replay_bundle/stage2_archive.py`）仍在 repo，但 HEAD 上⛔ 沒有入口；B／C 判讀器執行的是 `base_commit`（`832f678`）暫存複本裡的**封存版本**（shell 與 Python 兩段都是）。

⚠️ 契約見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的正式證據契約」（原文：`git show 20eacb2:docs/issue.md`
的 I-074「③ Stage 2 evidence contract」）；本節只寫**操作程序**。正式執行（Stage 2 計畫書 ⑩）
由 ⑦b／⑦c 的 orchestrator 串起來——下列入口是它呼叫的**唯一**一套（⛔ 不得另寫 lookup）。

**CLI matrix**（`scripts/finalize-stage2-evidence.sh`；一律要求 `REPLAY_IMAGE_ID` 是 Stage 2 identity 的 image；
模式互斥、參數重複即中止；路徑一律寫死常數或由 `--run-dir` 固定推導，⛔ 沒有逐檔覆寫）：

| 模式 | 輸入 | 結束碼 |
|---|---|---|
| `--envcheck --run-dir <dir>` | `witness/after_artifact.json`、`witness/cohort_manifest.json` | 0／**7**／3／1（見上一節） |
| `--recover-envcheck` | 既有 `envcheck/` | manifest 的 0 或 7／3／1 |
| `--finalize --run-dir <dir>` | `stage2/before_source_artifact.json`、`stage2/comparison_artifact.json`、`stage2/report.json`、`patches/counterfactual.patch`、`patches/tooling.patch`（凍結副本） | **0**／3（⛔ 不刪除，用 `--recover-durability`）／1（⛔ 沒有正式 archive） |
| `--recover-durability` | 既有 `evidence/`（⛔ 不讀 operational 來源、⛔ 不重跑 replay） | manifest 的 `terminal_outcome`／3／1 |
| `--publish-failed-record --run-dir <dir>` | `stage2/bounded_diagnostics.json`（replay 回 6 時寫出的中繼檔）＋ 凍結 patch | ⚠️ **1**（完整發布——那一次執行本來就是失敗的）／3／1 |
| `--check-failed-record --counterfactual-patch <patch>` | ⚠️ **只吃 patch 路徑、⛔ 不吃 SHA** | **0** 無命中／**2** 命中／**1** 損壞、套用失敗或非 canonical |
| `--recover-failed-record <record 目錄>` | `failed/` 的**直接子目錄** | ⚠️ **1**（成功也是 1）／3 |
| `--verify-promotion-staging <path> --target <evidence\|failed/<name>> [--judge]`（⑦c，✅ review 通過） | ⚠️ **唯讀**：真正 repo（＝ 本 repo 的 `origin`）的 `python/baselines/i074_stage2/.promote-staging-<16 hex>`（直屬）或目的地本身；錨點取自本 repo；`<path>` 與兩個錨點全部 `:ro`、⛔ 不 fsync、⛔ 不寫入；⛔ 不接受 `--run-dir`、`--source-ref`、`TOOLING_PATCH`；`--judge` 只限 evidence | **0** 有效（stdout 一行 canonical JSON，封閉 key set）／**1** 無效或用法錯誤（⛔ 沒有 3） |

**合成守門在 host、Docker 之前**：`--finalize`／`--recover-durability`／`--publish-failed-record`／
`--recover-failed-record` 先由 `python/scripts/i074-stage2-patch-claims.py` 取出宣告值（只讀小檔），
以**唯一的合成函式** `replay_args_compose()` 在隔離 worktree 依 counterfactual → tooling 套用、`git write-tree`、
以 canonical diff 重算三個 SHA 與語意 SHA（並驗反事實改動的檔案**恰好**是固定的四個）；⛔ 任一不符即中止，
⛔ 不呼叫 Python。⚠️ 驗過的 patch base 與三個 SHA 再以 `--verified-*` 注入容器，Python 拿實際要封存
（或要 fsync）的內容比對，相符才允許 commit point——擋的是「合成守門之後、Python 讀檔之前」輸入被換掉
（2026-09-24 review；`--verified-*` 與其他注入參數一樣⛔ 不接受使用者傳入）。⚠️ **語意 SHA 的交接**（⑦a）：
`--verified-counterfactual-semantic-sha256` **只有** `--publish-failed-record`（值 ＝ 由凍結 patch 重算，就是目錄鍵）
與 `--recover-failed-record`（shell 先比對「record 宣告值 ＝ 由 record 內實際 patch 重算的值」，不符即 rc=1、
⛔ 不呼叫 Python）必須帶；其餘模式帶了就拒。`--check-failed-record` 則是
**Python 段先過**（容器內逐份驗 F1～F10，`i074_stage2` 唯讀掛載）才跑 shell 段——失敗點要唯一；shell 段
驗的 patch bytes 必須等於 Python 段回報的 SHA。

**check 的比對鍵與順序**（⛔ 不直接雜湊輸入檔：同一份變更可以有不同的文字表示）：在 Stage 1 after 的
base 以合成函式套用輸入 patch 得 `T1`，取得完整的 canonical SHA 與**語意 SHA**（只涵蓋兩個產品檔；改動檔案⛔ 不是
固定的四個 → **1**）；每份 record 也由 shell 從它封存的 patch **重算**語意 SHA，≠ 宣告值 → **1**（F4 的 shell 層）；
① 先以**語意 SHA** 查命中 → **2**（⚠️ 只改測試檔的 patch 也命中）；② 未命中但輸入 bytes ≠ canonical diff → **1**
（正式 archive 無條件要求兩者相等，⛔ 不能等跑完數小時 replay 才被 finalizer 拒絕）；③ 否則 **0**。
⚠️ **2 與 1 都必須讓 runner 在 replay 之前停下**。

**failed record 的重跑資格**：

| 情況 | 結束碼 | 同一個**語意 SHA** 能不能重跑 |
|---|---|---|
| rename 之前失敗 | 1 | ✅ 可以（⛔ 沒有留下紀錄）；⚠️ 報告要標明**事故紀錄遺失** |
| rename 成功、parent fsync 失敗 | 3 | ⛔ 不行（lookup 讀得到＝視同已記錄）→ `--recover-failed-record` 補 fsync |
| 完整發布 | 1 | ⛔ 不行；⚠️ **只有兩個白名單產品檔的 diff 改變**（語意 SHA 不同）才可——⛔ 只改測試檔不算 |

⚠️ `failed/` 底下**任何認不得的東西**（含發布中斷留下的 `.…staging-…` 殘骸）都讓 lookup fail-closed，
需人工處理——⛔ 不得「忽略後繼續」，那等於讓壞 patch 靠弄壞自己的紀錄重新過關。

⚠️ **三者必須一起保存**：`python/baselines/i074_stage1/`、`python/baselines/i074_stage2/envcheck/`、
`python/baselines/i074_stage2/evidence/`——Stage 2 archive 以前兩者的 manifest 為信任錨，⛔ 不自足。
`.gitattributes` 以 `python/baselines/i074_stage2/**/*.patch`（與 `*.log`）的 `-text` 保證 patch 逐位元保存
（⛔ 第一層規則對 `evidence/patch/`、`failed/*/patch/` 無效）。

**記憶體與耗時**（真實規模，2026-09-24，Stage 2 image，mem-guard 527m）：`--finalize` 約 42 秒、峰值
299 MiB；`--recover-durability` 約 33 秒、314 MiB；`--check-failed-record` 約 24 秒、274 MiB——都 < 450 MiB。

### I-074 Stage 2 的 tooling patch（⑦a；2026-09-30 實作、✅ review 通過）

**現況（2026-10-30 T-077 之後）**：

* 兩份 patch（`python/baselines/i074_stage2/counterfactual_e1cbbbd.patch`、`tooling_e1cbbbd.patch`）是 I-074 的封存證據：⛔ 不改、⛔ 不重新產生。
* 產生器 `scripts/make-i074-tooling-patch.sh` 與漂移測試已刪除（最後版本見 `c6c2481`）。Python 產品碼（含 `evaluation.py`、`replay_bundle/`）
  照一般流程修改，⛔ 不再需要重新產生 patch。
* 取代的保護：`scripts/test-replay-args.sh` 的「封存證據的固定值」驗兩份 patch 與 `evidence_manifest.json` 的 SHA-256 等於封存值；
  ⛔ 不讀產品碼，也⛔ 不驗 manifest 列出的 artifact 內容（那由判讀器的驗證模式驗）。
* `run-replay-offline.sh` 的反事實模式仍在：它讀傳進去的 patch 檔，⛔ 不讀 HEAD 的產品碼；測試見「I-074 Stage 2 的測試落點」。

⚠️ **已退役（T-077，2026-10-30）**：本節以下的版控流程與漂移測試是 ⑦a～⑩ 期間的程序，保留作為紀錄，⛔ 不能再照著執行。

⚠️ 契約見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的反事實 replay 路徑與 tooling patch」；本節只寫**操作程序**。

⑩ 的 replay 跑在 **`e1cbbbd` worktree**，所以 HEAD 對 `evaluation.py` 與 `replay_bundle/` 的任何改動都要經
`python/baselines/i074_stage2/tooling_e1cbbbd.patch` 進入 replay。**⑦a～⑦d 只要動到這兩個路徑，就照下列流程**
（維持單一 commit、⛔ 不先 commit 未 review 的程式）：

```text
① git add <待 review 的程式碼>
② T=$(git write-tree)                                     ← proposed source tree
③ scripts/make-i074-tooling-patch.sh --source-tree "$T" > <暫存檔>   ← ⛔ 不讀 HEAD、⛔ 不讀工作樹
④ mv <暫存檔> python/baselines/i074_stage2/tooling_e1cbbbd.patch && git add 它
⑤ 使用者 review 整份 staged 結果 → ⑥ commit
⑦ scripts/make-i074-tooling-patch.sh --verify "$(git rev-parse 'HEAD^{tree}')"
   並比對 HEAD 與 ② 的 tree 在 evaluation.py、replay_bundle/ 的物件 OID 相同
```

⚠️ **漂移測試**（`scripts/test-replay-args.sh`，由 `python/scripts/test.sh` 呼叫）：對「目前 index 的 tree」重新產生，
必須與 index 中的 patch 逐位元相同。⚠️ 開發途中（程式已改但還沒照上面的流程 stage）它**必然失敗**——那是預期
行為，提醒要重新產生；完整驗收在 stage 之後跑。
⚠️ 產生器的四條不變條件（見契約）任一不成立就中止、stdout ⛔ 無輸出；其中「產品碼不變」擋的是：HEAD 若改了
`evaluation.py`、`replay_bundle/` 以外的產品碼，tooling patch 帶不進 replay，⑩ 會**靜默**跑到舊版。
⚠️ 產生器與 runner 都會在真正 repo 建暫時 worktree（EXIT trap 移除）；測試斷言登記數前後不變。
⚠️ runner 走到 `exec docker run` 時 EXIT trap 不會執行（I-118 的既有成因）：會走到那一步的測試與 smoke 讓 runner 以
**本次專屬、新建**的 `TMPDIR` 執行，事後以 `replay_args_remove_worktrees_under()` **只清那個目錄底下**的登記。
⛔ 不可改用「執行前後的登記差集」——同一段時間內別人建立的 worktree 也會被誤刪。
⚠️ 兩支輔助函式都 **fail-closed**（⑦a 實作第二輪 review）：`replay_args_remove_worktrees_under()` 的
`worktree list` 或 `worktree remove` 失敗都回非零（remove 失敗時⛔ 不刪實體目錄）；`replay_args_path_clean()` 把
「`git status` 失敗」（2）與「有改動」（1）分開，兩者都⛔ 不當成乾淨——smoke 在 `docker build` 之前就用它驗反事實段
的來源 bundle，不通過即中止、⛔ 不啟動任何 replay。

#### ⑨：兩道 guard、封存與重新封存（2026-10-12 實作，✅ review 通過（兩輪），commit `53538a3`）

⚠️ **已退役（T-077，2026-10-30）**：本節的入口（`i074-step9-guards.sh`、`i074-step9-image.sh` 與兩道 guard 的 Python helper）已自 repo 刪除，最後版本見 `c6c2481`（例如 `git show c6c2481:scripts/i074-step9-guards.sh`）。本節保留作為紀錄，⛔ 不能再照著貼上執行；仍然可以執行的判讀與 image 還原見「I-074 Stage 2 的 B／C 判讀與 image 還原」。

契約見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的兩道 guard 與兩份 patch 的封存」；本節只寫**操作程序**。

```text
S0  git add <⑨ 的實作>；T_src=$(git write-tree)；正式工作樹 ＝ index（⛔ 沒有 unstaged、⛔ 沒有 untracked）
S1～S6  scripts/i074-step9-guards.sh --source-tree "$T_src" --out <repo 外的新目錄>
        （S2 合成與三方 SHA、S3 e1cbbbd ＋ 兩份 patch 的既有測試、S4 differential guard、S5 tooling 非語意 guard）
S7  scripts/i074-step9-guards.sh --source-tree "$T_src" --out <新目錄> --s7 smoke
    scripts/i074-step9-guards.sh --source-tree "$T_src" --out <新目錄> --s7 full     ← 與 ⑧ baseline 的逐項比對
    反向驗證（綁定 T_src 的隔離 clone，一次注回一項）
S8  把結果與封存值寫進 issue.md、歸檔 → stage（相對 T_src 只多出文件）→ review → commit（＝ 封存點）
S9  git diff --name-only "$T_src" 'HEAD^{tree}' 只列文件；scripts/make-i074-tooling-patch.sh --verify "$(git rev-parse 'HEAD^{tree}')"
```

* ⚠️ **入口會先驗自己 ＝ `T_src` 的 blob**，再在綁定 `T_src` 的隔離 clone 裡執行其餘全部——所以要先 stage、取 tree，
  ⛔ 不能拿工作樹裡還沒 stage 的版本跑。執行期間⛔ 不要動正式 repo 的 index 與工作樹，也⛔ 不要在正式 repo 跑會寫物件的
  指令（`add`、`write-tree`——遇到已存在的物件也會改它的 mtime）：入口結束時比對正式 repo 的唯讀 inventory（HEAD、
  index 的 digest、status、worktree 清單、容器、`/run/lock`、`/dev/shm`，以及物件庫每個檔的 inode／大小／mtime／link 數），
  不同即失敗。
* `/tmp` 是 host 共用的：入口把前後的差異寫進 `tmp_diff.txt`，⛔ 不自動判失敗——結果裡要逐一歸因（本輪的程式一律跟隨
  `TMPDIR`，應為零）。
* 可用空間：建 clone 之前要 ≥ 1.5 GB ＋ clone 本身（正式 repo 物件庫的大小 ＋ `T_src` 工作樹的大小，2026-10 約 0.18 GB），
  clone 建好之後要 ≥ 1.5 GB（＝ preflight 6 的 1.24 GB ＋ 完整驗證到 `test-i074-stage2.sh` 結束為止實測耗用的 0.20 GB ＋ 餘裕），否則入口在執行任何步驟之前就停（原記於 `todo.md` T-072，已收斂）。clone 一律 `--no-hardlinks`：
  本地 clone 預設以 hardlink 共用物件檔，clone 裡的 git 寫入會 freshen（改 mtime）到正式 repo 的同一個 inode——空間不夠就停，⛔ 不改回 hardlink。
* image：會 build 的步驟各用本次執行唯一的 `stock-trading-i074-step9:<run_id>-<步驟>`；收尾後 `cleanup_status.json` 的每一筆
  都必須是 `release: ok`、`verify: ok`。allowance 非空（cache 命中原本的 dangling image）時照實記錄，⛔ 不自行刪除那個 image。
* Stage 2 pinned image 只唯讀讀取 identity（`$XDG_DATA_HOME/stock_trading/i074_stage2/run_identity.json`）；本機沒有那個 image
  就停，⛔ 不自行 build、⛔ 不呼叫 pin／restore。
* **⑨-1 的比對**：`git diff --quiet <封存 commit> HEAD -- python/baselines/i074_stage2/counterfactual_e1cbbbd.patch
  python/baselines/i074_stage2/tooling_e1cbbbd.patch`，並逐一比對 acceptance 報告 `meta` 的 `counterfactual_sha256`、
  `counterfactual_canonical_sha256`、`tooling_sha256`、`tooling_canonical_sha256`、`composed_sha256`、
  `counterfactual_semantic_sha256` ＝ 封存值（`sr-zone-scoring.md` 的封存值表）。
* **重新封存**：之後只要兩份 patch 任一份的 bytes 或 SHA 改變，⑨（S0～S9）、⑨-1、⑨-2 全部重做。（I-074 收斂、T-077 刪除產生器與 ⑨ 的工具之後⛔ 不再適用：兩份 patch 是封存的證據，⛔ 不改、⛔ 不重新產生）

### I-074 Stage 2 的正式執行程序（⑦b 2026-09-30 實作、✅ review 通過；⑦c 2026-10-01 補晉升與判讀器，✅ review 通過；⑩ 2026-10-28 正式執行，✅ review 通過，commit `078ec72`）

⚠️ **已退役（T-077，2026-10-30）**：本節的入口（`run-i074-stage2.sh`、supervisor、label shim、晉升 `i074_stage2_promote.py`，以及 `test-i074-stage2.sh`）已自 repo 刪除，最後版本見 `c6c2481`（例如 `git show c6c2481:scripts/run-i074-stage2.sh`）。本節保留作為紀錄，⛔ 不能再照著貼上執行；判讀器⛔ 不在退役之列，已搬出本節；仍然可以執行的判讀與 image 還原見「I-074 Stage 2 的 B／C 判讀與 image 還原」。

⚠️ 規格見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的晉升與 B／C 判讀器」；計畫與修訂經過（歷史）見 `git show 20eacb2:docs/issue.md` 的 I-074「Stage 2 步驟 ⑦b 細部計畫 v1」「Stage 2 步驟 ⑦c 細部計畫 v1」與 v29「八之一」～「八之三」；本節只寫**操作程序**。
⑩ 在 ⑨-2 產出 freeze record 之後才可執行。⚠️ 2026-10-28 已執行（rc 0）：使用者執行的貼上版程序（precheck、wrapper、狀態、安全中止、
`--resume`／`--promote` 與判讀表）見本節末的「⑩ 的正式執行程序」。

```text id="i074_stage2_formal_run_usage_001"
# ⚠️ 一律**直接執行**（shebang 是 #!/bin/bash -p）；bash <script> 會被拒絕
# ⚠️ --freeze-record 一律指向 ⑨-2 原位置的 <work>/freeze_record.json（⛔ 不搬移、⛔ 不複製、⛔ 不改上層目錄的名字）
REPLAY_IMAGE_ID=sha256:2a90ad1c… scripts/run-i074-stage2.sh --freeze-record <⑨-2 的 <work>/freeze_record.json> --work-dir <repo 外、尚不存在的目錄>
REPLAY_IMAGE_ID=sha256:2a90ad1c… scripts/run-i074-stage2.sh --resume  --work-dir <dir>   # 只在 finalize／publish 回 1 之後
REPLAY_IMAGE_ID=sha256:2a90ad1c… scripts/run-i074-stage2.sh --promote --work-dir <dir>   # 依磁碟事實晉升（冪等）；3／8 之後重跑它
```

| 階段 | 做什麼（⛔ 前一步不通過就⛔ 不做後一步） |
|---|---|
| 入口（真正 repo） | 只用 bash 內建：驗 `$-` 含 `p`、清 `BASH_ENV`／`ENV`／`LD_*`／`PYTHON*`／`GIT_*`、PATH 固定成 `/usr/bin:/bin` → `REPLAY_IMAGE_ID` 必須是 `sha256:`＋64 位小寫 hex → 公開 argv（⛔ 沒有 `--repo-head`、⛔ 沒有路徑覆寫）→ **入口清單的投影 ＝ HEAD**（`run-i074-stage2.sh`、supervisor、freeze record 與 preflight 模組、`_i074_bootstrap.py`、`replay_bundle/canonical.py`；清單以外的檔案 dirty 不影響）→ work 目錄規則 → `exec /usr/bin/python3 -I` supervisor |
| supervisor（`scripts/lib/i074-stage2-supervisor.py`） | 初始 user namespace（`/proc/self/uid_map` ＝ `0 0 4294967295`）、`/usr/bin/git`／`docker`／`python3` 與 `/bin/bash` 及其上層目錄 root 擁有、別人不可寫 → 自身 ＝ HEAD → 環境⛔ 帶 `I074_STAGE2_*` → uid ＝ 1001 → 取 `/run/lock/i074-stage2.lock`（屬性與 inode 比對、非阻塞 `flock`）→ `/run/lock/i074-stage2.active` ⛔ 存在 → image 的 labels ⛔ 含 `i074.stage2.run` → 沒有帶這個鍵的殘留容器 → 建 sentinel → child subreaper → 以 `/bin/bash -p` 啟動持鎖階段（parent-death TERM；環境以**清單刪除**——`GIT_*`、`DOCKER_*`、`MEM*`、`SIZING_*`、`LD_*`、`PYTHON*`、`I074_STAGE2_*`、`BASH_ENV`、`ENV`、兩份 patch 與 replay 相關的變數等——再加上協定 v1、`PYTHONDONTWRITEBYTECODE=1` 與 `PATH=<work>/bin:/usr/bin:/bin`；`HOME`、`XDG_DATA_HOME`、`REPLAY_IMAGE_ID` 與其他不在清單上的變數照傳） |
| 持鎖階段（真正 repo 的 HEAD 版） | 再驗入口清單 → `mkdir <work>` → **來源檢查**（2026-10-14 raw-failed freeze record 修正：只接受「成功結束的 sizing `<work>`、在原位置的頂層」——檔名 ＝ `freeze_record.json`、同目錄的 `raw` 是目錄且⛔ 不是 symlink、⛔ 沒有 `failure_summary.json` 與 `raw-failed`、`raw/` 裡的 `freeze_record.json` 與 `sizing_report.json` 都是一般檔案且⛔ 不是 symlink（⛔ 不打開它們））→ freeze record 與同目錄的 `sizing_report.json` **先複製**進 `<work>/freeze/` 再驗副本（`check-basic` → `check-pair` → 報告的 `meta.work` ＝ 來源目錄 → 與 `raw/` 裡的同名檔逐位元相同；任一不符 → 1）→ `repo_head` 存在 → `git clone --no-hardlinks`、detached checkout `repo_head`（`--resume`／`--promote`：沿用既有複本，freeze record 副本與 `state/run.json` 的記錄值一致）→ **exec 之前**驗複本 HEAD ＝ `repo_head`、要執行的 `scripts/run-i074-stage2.sh` ＝ 真正 repo 物件裡 `repo_head` 的 blob（⛔ 讓複本的程式自己驗自己；不符 → 1，`--promote` 9）→ `exec` 複本內的同一支腳本 |
| 複本內 orchestrator（`repo_head` 版） | `/proc/locks` 持鎖驗證 → preflight 0（只用 git／shell：位置、無 alternates、HEAD、tracked 無修改、`i074_stage2/` 以外無未追蹤／ignored、自身內容）→ `state/run.json` → 安裝 label shim → 1 凍結兩份 patch（tooling ⛔ 不得為空）→ 2 合成 ＋ freeze record 完整驗證 → 3 `anchors`（Stage 2 image 內，以**目前 XDG 的** identity 走信任錨第 1～10 道）→ 4 真正 repo 的兩條檢查 ＋ `--check-failed-record` → 6 磁碟（`f_bavail × f_frsize ≥ 1,241,513,984`，相關位置與 Docker Root Dir 同一個裝置）→ replay（兩份 patch 的環境變數只給這一次）→ 輸出形狀 → 檢查點 → finalize（rc 0）／publish-failed-record（rc 6）→ **依磁碟事實**判終態 → 晉升（下方「晉升」） |

**執行目錄 `<work>`**（preflight 2 的暫時 worktree 不論成功或失敗都移除，移除失敗即 1）：`repo/`（複本）、`freeze/`（freeze record 與報告的副本）、`run/patches/`（凍結副本）、`run/stage2/`（runner 的輸出）、
`tmp/`（`TMPDIR`；runner、finalizer 的 worktree 都在這裡）、`bin/docker`（label shim）、`logs/`（每一步的 stdout／stderr）、`state/`。
⚠️ replay 開始之後 orchestrator ⛔ 不做任何 worktree 清理：殘留（實體目錄與登記）只在**複本的** `.git` 與 `<work>/tmp`，保留到晉升結果
commit 之後整個 `<work>` 被刪除（`git worktree prune` 收不掉實體目錄仍在的登記）。

**`state/` 與 `--resume`**：五份封閉 schema 的 canonical JSON，以前一份的檔案 SHA 串成鏈——`run.json`（preflight 0 之後）、
`preflight.json`（preflight 6 之後）、`replay_started.json`（replay 之前）、`replay_done.json`（輸出形狀通過）、`attempt.json`（finalize／publish 回 1
且磁碟上沒有終態）。**`--resume` 只在五份都在時可用**：重新驗鏈與交叉條件、**目前的** `REPLAY_IMAGE_ID` 與 XDG identity 檔的 SHA ＝
`preflight.json`（只改 `created_at` 也不行）、凍結 patch 與輸出檔的 SHA 不變，才重跑 finalize／publish；⛔ replay 一律不再跑。replay 中斷、
replay 之後的檢查點不符、收到訊號 → ⛔ 不能 resume（⑦c 之後改用 `--promote` 依磁碟事實裁決）。

**端到端結束碼**：`0` ＝ 成功 archive 已在真正 repo durable；`6` ＝ failed record 已在真正 repo durable；`1` ＝ 還沒有任何終態
（`--resume` 只適用 finalize／publish 回 1 的那一種）；`2` ＝ failed-record lookup 命中；`3` ＝ 某一層的 durability 未確認 → 重跑 `--promote`；
`8` ＝ 本次沒有確認晉升完成、可以安全重跑 `--promote`（含 `--promote` 在取得 sentinel 之前失敗；⛔ 不承諾目的地不存在）；`9` ＝ 需要人工判斷
（`--promote` 遇到 sentinel、複本完整性、晉升的完整性漂移……）；`128＋N` ＝ 被訊號 N 中斷（supervisor 清空本趟之後回傳）；`137` 有兩種：
持鎖階段的**子程序**被 SIGKILL（常見是 host 的 OOM killer）——supervisor 照常清空本趟、刪 sentinel、放鎖之後才回 137，⛔ 不需要重開機；
**supervisor 自己**被 SIGKILL——sentinel 留下、只能重開機（見下方「sentinel 留下 ＝ 需要重開機」）。⚠️ workload 啟動之前的收回失敗也會留下
sentinel（回 1；`--promote` 回 9）。所以**判讀一律先看 sentinel**（`/run/lock/i074-stage2.active` 是否存在），⛔ 不能只憑結束碼判斷要不要重開機
（⑩ 的判讀表見本節末的「⑩ 的正式執行程序」）。完整的「模式 × 失敗點」表（歷史）見 `git show 20eacb2:docs/issue.md` 的 I-074 ⑦b「二之十」與 ⑦c「二之五」。

**晉升（⑦c；`python/scripts/i074_stage2_promote.py`——完整流程、`--resume` 與 `--promote` 都經同一個 `promote()`）**：終態已在複本的磁碟上時執行。

| 步 | 做什麼 | 不通過 |
|---|---|---|
| 1 | （shell）`/proc/locks`、preflight 0、`state-check --require run,preflight` | 9 |
| 2 | 複本 `git worktree prune`；清掉真正 repo `i074_stage2/` **直屬**的 `.promote-staging-<16 hex>`（fd 錨定、⛔ 不跟隨 symlink；其他一律不動） | 9 |
| 3 | 以複本的 `git status --ignored` 解析本次的**唯一**終態（`evidence/` 或 `failed/<bundle>-<語意 SHA>/`；③ 的 orphan staging／probe 只忽略、⛔ 不刪除）；名稱與 replay 的 rc 對得上 | 9 |
| 3b | 終態的封閉 inventory：只接受一般檔案（`st_nlink` ＝ 1）與目錄；symlink、FIFO、socket、device、hardlink 一律拒絕，⛔ 不開啟它的目標 | 9 |
| 3c | 終態封存的 identity（canonical bytes）的 SHA ＝ `preflight.identity_sha256` | 9 |
| 4 | 來源的 durability：依 inventory 以 fd 開啟（核對裝置與 inode）、算 SHA、fsync | 開檔或核對不符 9；只有 fsync 本身失敗 3 |
| 5、5b | 真正 repo 的目的地（不存在 → 6b、是目錄 → 6a）；**目的地的 ignore 守門**：成員路徑⛔ 不得被 git 忽略 | 9 |
| 6a | 目的地已存在：逐位元比對 → 驗證模式 → 收尾重算 → 鏈檢查 → fsync（目的地、parent；failed record 另加 `i074_stage2/`——`failed/` 自己的目錄項目在那裡） | 不符 9（⛔ 不覆寫）；只有 fsync 失敗 3 |
| 6b | **staging 的 ignore 守門** → 空間預檢（來源 allocated bytes 的 2 倍）→ 建 `.promote-staging-<16 hex>`、逐位元複製 → 驗證模式 → fsync → （failed）`failed/` 不存在就建立，**不論新建或既有都 fsync `i074_stage2/`** → 收尾重算 → 鏈檢查 → `renameat2(RENAME_NOREPLACE)` → 鏈檢查 → fsync 目的地的 parent（failed record 另加 `i074_stage2/`：跨目錄 rename 的兩個 parent） | 空間不足、目的端寫入的 `ENOSPC`／`EDQUOT`／`EIO`、rename 的 `EEXIST` → 8；其他 9；rename 之後任一個 parent 的 fsync 失敗 → 3。rename 之前失敗時只清**本次建立的那一個** staging（清理途中任何時點——清理之前、開啟、rmdir 之前與 rmdir 本身——名稱已被換掉（含換成 symlink 或一般檔案）或已不存在（被搬走或刪掉）→ ⛔ 不刪換進來的東西、9） |
| 7 | 成功 | evidence 0、failed record 6 |

**照結束碼決定下一步**：`3`、`8` → 排除原因（釋出空間、等另一個 `--promote` 結束……）之後重跑 `--promote`（冪等：目的地已存在就走 6a、
只補 fsync）；`9` → 看 `<work>/logs/promote.err`、⛔ 不要手動搬檔，修好原因之後再跑 `--promote`。
⚠️ **會寫到哪裡**：真正 repo 的 `python/baselines/i074_stage2/` 下的 staging、目的地與（必要時）`failed/`；複本的 `.git`（驗證模式的合成守門）；
`<work>/tmp`。⛔ 不寫真正 repo 的 `.git`、⛔ 不改複本內的終態（只 fsync）。staging 由 `.gitignore` 的
`python/baselines/i074_stage2/.promote-staging-*` 排除——⛔ 不要改掉這條規則（晉升以真 git 守門，規則失效就回 9）。
⚠️ **⑩ 執行期間的操作契約**（從開始到 `--promote` 回 0／6 為止；對象是晉升程序以外的**所有**程序，含操作者自己的 shell、編輯器與 git）：
⛔ 不得搬移、刪除或替換真正 repo 的 `python/`、`python/baselines/`、`python/baselines/i074_stage2/`、`…/i074_stage2/failed/` 本身（含 `mv`、
`rm -rf` 之後重建、換成 symlink、會刪掉它們的 `git clean`／`git stash -u`）；⛔ 不得修改、刪除、搬移或替換 `.promote-staging-*` 與本次目的地的
任何成員；⛔ 不得移除或改寫上述 `.gitignore` 規則、⛔ 不得 `git add -f` staging。其他檔案照常編輯、`git add -A` 與 commit。
⚠️ 違反時晉升只能以鏈檢查與收尾重算**事後**回 9（⛔ 無法撤銷：已持有的父目錄被搬到 repo 外時，record 會落在那裡）。
⚠️ **failed record 晉升之後（6）**：開始下一次 ⑩ 之前**必須先 commit** 它，並以包含它的 commit 重產 freeze record——preflight 會擋下
未追蹤的項目與舊的 freeze record。

**B／C 判讀器**：仍然可以執行，已搬到「I-074 Stage 2 的 B／C 判讀與 image 還原」（T-077）。

⚠️ **放鎖的時機**：sentinel unlink 之後、目錄 fsync 成功之前⛔ 放鎖（fsync 失敗就持鎖、每 30 秒重試並回報）；清理途中的任何例外也等同「清不空」——supervisor ⛔ 因例外結束而連帶放鎖。

⚠️ **sentinel 留下 ＝ 需要重開機**（v29 決策 9）：supervisor 被 SIGKILL（含 OOM killer）、或收回／釋放時發現 sentinel 的路徑被換掉、
本趟的容器或後代清不掉 → sentinel 留在 `/run/lock`（tmpfs），新的 supervisor 一律 1／9，**直到重開機**。⛔ 不得手動刪除 sentinel；
重開機之後若仍有帶 `i074.stage2.run` 的容器，先 `docker rm -f` 再重跑（⛔ 不需要再重開機）。正常釋放清不空時 supervisor ⛔ 不結束、
持鎖並每 30 秒回報，等人工處理。

⚠️ **label shim 與 sizing shim 互斥**：⑩ 裡所有以名字呼叫的 `docker` 都經 `<work>/bin/docker`（複本的
`scripts/lib/i074-stage2-docker-label-shim.sh`），在 `run`／`create`（含 `container run`／`container create`）的子指令之後插入恰好一個
`--label i074.stage2.run=<token>`；子指令之前的全域選項、`--label-file`、自帶的鍵、與 sentinel 不符的 token、非固定的 `/usr/bin/docker`
一律 125。環境帶 `I074_STAGE2_*` 時 sizing shim 與 sizing harness 拒絕執行；label shim 遇到 `SIZING_*` 或 sizing shim 同樣拒絕。
⚠️ 已知限制：直接呼叫 `/usr/bin/docker` 攔不到——⑩ 呼叫圖的腳本由靜態測試禁止這樣做。

⚠️ **保證範圍（照實）**：無特權的流程⛔ 防不了惡意的呼叫者以 `LD_PRELOAD` 污染第一個程序；這些守門防的是 PATH 被遮蔽之類的
**誤用**，並保證呼叫者環境裡的 PATH、`BASH_ENV`、`LD_*`、`PYTHON*` ⛔ 傳進 supervisor 與之後的 workload。

⚠️ **測試**（`scripts/test-i074-stage2.sh`，由 `python/scripts/test.sh` 在 `SKIP_SHELL_TESTS` 那一段呼叫）：正式腳本複製到**合成的
最小 repo**、以 sed 改掉常數區塊（鎖檔、sentinel、uid、label 鍵、信任根、base OID），並斷言與正式檔案**只差那幾行**——正式檔案
⛔ 沒有執行期覆寫口；docker、runner、finalizer 都是 fake（⑦c：fake finalizer 的終態帶真的 identity、驗證模式回報它讀到的 SHA），
git 是轉交真 git 的包裝；晉升的 ignore 守門以**真 git** 查合成 repo 的 `.gitignore`。⛔ **絕不碰 `/run/lock`**、⛔ 絕不建立帶正式鍵的
真實容器；結束時斷言 `/run/lock` 的 i074-stage2 項目與真正 repo 的 worktree 登記數都沒有變化。supervisor 的內部函式（sentinel 的
schema、屬性與 inode、收回與釋放的故障注入）在 host 的 `python3 -m unittest`（`scripts/tests/test_i074_stage2_host.py`，Python 3.9）。
⑦c 的晉升模組在 pytest 的 `test_i074_stage2_promote.py`（注入 git runner 與驗證模式——測試 image ⛔ 沒有 git），驗證模式的 Python 段與
`--judge` 在 `test_replay_stage2_archive.py`、判讀規則在 `test_i074_stage2_verdict.py`，驗證模式的 shell 段（路徑規則、唯讀掛載、argv fixture）
在 `scripts/test-replay-args.sh`。

#### ⑩ 的正式執行程序（2026-10-28 由使用者執行 `formal-10-20261028T090959Z`、rc 0；✅ review 通過，commit `078ec72`）

⚠️ **已退役（T-077，2026-10-30）**：同上一層「I-074 Stage 2 的正式執行程序」；下面的區塊⛔ 不能再照著貼上執行。

⚠️ 計畫、決定（D1～D9）與修訂經過（歷史）見 `git show 20eacb2:docs/plans/i074-stage2-step10.md`，執行結果見同檔「十四」。
下面的區塊與判讀表是該計畫 v3（「十」2 實作，commit `a9cb41d`）**原樣**的內容——⑩ 實際執行的就是這一版。文中的「二」～「五」
指該計畫書的章節（`git show 20eacb2:docs/plans/i074-stage2-step10.md`）；「v29」「八之一」～「八之三」「正式 scan 的計次裁決」指 `git show 20eacb2:docs/issue.md` 的 I-074 的章節。
⚠️ 區塊引用的 repo 外路徑（⑨-2 的 `<work>` 與 freeze record、`~/i074_stage2_formal/`、`~/i074_stage2_observe/`）都已於 2026-10-29 I-074 收斂時依使用者確認刪除，區塊照原樣保留作為紀錄、⛔ 不能再照貼執行；要再跑全量 replay 須另立計畫（Stage 2 的執行工具已於 T-077 刪除，最後版本見 `c6c2481`）。
要點：由使用者在 tmux／自己的終端機執行，Claude 先結束（D1；Codex ⛔ 不使用）；時段避開所有批次（D2：平日 17:00 的 `sr_analysis`
已是終態之後、最晚 17:30 開跑，前提是晚間兩個批次已後移）；開跑當下 MemAvailable ≥ 950 MiB（D3）；位置 `~/i074_stage2_formal/<NAME>`、
`~/i074_stage2_observe/<NAME>`、`/dev/shm/s10-<NAME>/`（D7）；observer 由 wrapper 啟動與停止（D4）。

##### 前置條件（precheck）

```text id="i074_stage2_step10_precheck_001"
# P1～P10、D1 與基準（使用者在自己的終端機執行；**只貼這一個區塊**——P4 的 read 會等你貼上 JWT（前端登入後取得，或 POST /api/v1/auth/login））：
#   整段的輸出同時存進 tmpfs 的 $PRE（mktemp：名稱不碰撞、mode 600），跑完由 Claude 複製進 <NAME>.ctl/precheck.txt；⛔ 沒有「PRE 保存 ok」就⛔ 不開跑
cd /home/dev/workspace/stock_trading
PRE="$(mktemp "/dev/shm/s10-pre-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX.txt")"; RM=$?
{
echo "PRE $PRE"; date -u +'precheck 開始 %FT%TZ'; BT="$(awk '$1 == "btime" { print $2 }' /proc/stat)"; RBT=$?; echo "btime $BT"   # 判斷之後有沒有重開機
IMG=sha256:2a90ad1c1dd801d59373988a4d84afe1437cbee62ccab3709b06cfa8f7da5027
E92=832f678acfa429f8e4fdba2c82eb77eae826def8; R92=62e17739e7ed6e5df8e8a9ee1cf48f4704be1e4d   # ⑨-2 的 EXPECTED 與結果的 commit
F92=/home/dev/i074_stage2_sizing/formal-92-20261027T090656Z                                     # ⑨-2 的 <work>（原位置）
git merge-base --is-ancestor "$E92" HEAD && git merge-base --is-ancestor "$R92" HEAD && echo "P1 祖先 ok"
GS="$(git status --porcelain -- scripts python .gitattributes)" && [ -z "$GS" ] && echo "P1 clean ok"        # git 失敗 ⛔ 不能當作 clean
DD="$(git diff --name-only "$E92" HEAD -- . ':(exclude)docs' ':(exclude)CLAUDE.md')"; RDD=$?
printf 'P1 ⑨-2 之後文件（docs/ 與根目錄的 CLAUDE.md）以外的變更：%s（git diff 的 rc %s）\n' "${DD:-無}" "$RDD"
[ "$RDD" = 0 ] && [ -z "$DD" ] && echo "P1 ⑨-2 之後只動文件 ok"
[ -f "$F92/freeze_record.json" ] && [ ! -L "$F92/freeze_record.json" ] && [ -d "$F92/raw" ] && [ ! -L "$F92/raw" ] \
  && [ ! -e "$F92/failure_summary.json" ] && [ ! -e "$F92/raw-failed" ] && [ ! -L "$F92/raw-failed" ] && echo "P2 來源形狀 ok"
FS="$(sha256sum < "$F92/freeze_record.json" | cut -d' ' -f1)"; echo "P2 freeze record 的 SHA $FS"
[ "$FS" = 098a39363d7bf40507d137fee43e70fe39dc7966ed38651beaadbbfc8cb4bed3 ] && echo "P2 freeze record 的 SHA ok"
H2="$(python3 -B python/scripts/i074_stage2_freeze_record.py check-basic --record "$F92/freeze_record.json")" \
  && [ "$H2" = "$E92" ] && echo "P2 check-basic ok（repo_head $H2）"
python3 -B python/scripts/i074_stage2_freeze_record.py check-pair --record "$F92/freeze_record.json" \
  --report "$F92/sizing_report.json" && echo "P2 check-pair ok"
python3 -B python/scripts/i074_stage2_sizing.py raw-manifest --raw "$F92/raw" --repo . --expected-repo-head "$E92" \
  --check-sha256 e4b1ead7a653c68677877d3263e22fb2728d0ba2e98b943f648fadc6f56b6765 && echo "P2 raw manifest ok"
docker image inspect "$IMG" > /dev/null && echo "P3 image ok"
ID="${XDG_DATA_HOME:-$HOME/.local/share}/stock_trading/i074_stage2/run_identity.json"
python3 -c 'import json,sys; sys.exit(0 if json.load(open(sys.argv[1]))["expected_image_id"] == sys.argv[2] else 1)' "$ID" "$IMG" \
  && echo "P3 identity ok"
IS="$(sha256sum < "$ID" | cut -d' ' -f1)"; echo "P3 identity 的 SHA ${IS:-讀不到}"
[ "$IS" = a02bf3bd3f44cadb8d9df2e5e9d7d6b89d92cca2130e2e85526cdc8b139d9f4d ] && echo "P3 identity SHA ok"   # 與 ⑨-1、⑨-2 相同
docker inspect stock_trading-backend-1 --format '{{range .Config.Env}}{{println .}}{{end}}' | grep -E '^[A-Z_]+_(CRON|ENABLED)='   # P4
EV="$(docker inspect stock_trading-backend-1 --format '{{range .Config.Env}}{{println .}}{{end}}')" && grep -qxF 'CHIP_SYNC_CRON=0 22 * * 1-5' <<< "$EV" \
  && grep -qxF 'SR_ANALYSIS_CHIP_CRON=0 23 * * 1-5' <<< "$EV" && echo "P4 晚間批次已後移 ok（D2 的平日 17:00 時段可用）"; unset EV   # EV ⛔ 不印（含金鑰）
BIP="$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}' stock_trading-backend-1 | cut -d' ' -f1)"
echo "P4：先打一個空白、再貼上 JWT，按 Enter（⛔ 不回顯、⛔ 不寫進檔案或紀錄）"; read -rs TOKEN   # 空白：萬一沒跑到 read，那一行⛔ 不進 history
curl -fsS -H "Authorization: Bearer $TOKEN" "http://$BIP:8080/api/v1/scheduler/status" | python3 -c 'import json, sys
jobs = json.load(sys.stdin)["jobs"]
for j in sorted(jobs, key=lambda j: j["job_name"]):
    print("P4", j["job_name"], j["status"], j.get("started_at", "-"), j.get("finished_at", "-"), "⚠️ 仍在執行" if j["status"] == "running" else "")
print("P4 running 的數量：", sum(j["status"] == "running" for j in jobs))'; unset TOKEN
awk '/^MemAvailable:/ { m = int($2 / 1024); f = 1 } END { printf "P5 MemAvailable %d MiB（門檻 950）\n", m; exit !(f && m >= 950) }' \
  /proc/meminfo && echo "P5 ok"
df -h / /dev/shm                                                                                             # P6
df -B1 --output=avail / /dev/shm | awk 'NR == 2 { r = $1 } NR == 3 { s = $1 } END { printf "P6 / 可用 %d bytes（門檻 2000000000）、/dev/shm 可用 %d bytes（門檻 268435456）\n", r, s; exit !(r >= 2000000000 && s >= 268435456) }' \
  && echo "P6 ok"
A7=/run/lock/i074-stage2.active; [ ! -e "$A7" ] && [ ! -L "$A7" ]; RA0=$?                                     # P7：sentinel ⛔ 不得存在
S7="$(find /dev/shm -maxdepth 1 -name 'i074-*')"; RS=$?
C7="$(docker ps -a --filter name=i074sz- -q)"; RC=$?; L7="$(docker ps -a --filter label=i074.stage2.run -q)"; RL7=$?
PP="$(ps -eo pid,args)"; RP=$?
P7="$(awk '/run-i074-stage2\.sh|i074-stage2-supervisor\.py|i074-stage2-(acceptance|sizing)\.sh|i074_stage2_sizing\.py observe/' <<< "$PP")"; RA7=$?
printf 'P7 sentinel：%s\nP7 S：%s\nP7 容器（i074sz-）：%s\nP7 容器（label）：%s\nP7 程序：%s\nP7 rc：find %s、docker ps %s／%s、ps %s、awk %s\n' \
  "$([ "$RA0" = 0 ] && echo 無 || echo "⚠️ 存在（需要重開機，⛔ 不得手動刪除）")" "${S7:-無}" "${C7:-無}" "${L7:-無}" "${P7:-無}" "$RS" "$RC" "$RL7" "$RP" "$RA7"
[ "$RA0" = 0 ] && [ "$RS" = 0 ] && [ "$RC" = 0 ] && [ "$RL7" = 0 ] && [ "$RP" = 0 ] && [ "$RA7" = 0 ] && [ -n "$PP" ] \
  && [ -z "$S7" ] && [ -z "$C7" ] && [ -z "$L7" ] && [ -z "$P7" ] && echo "P7 ok"                         # 任一個指令失敗 ⛔ 不能當作沒有殘留
U8="$(git status --porcelain --untracked-files=all --ignored -- python/baselines/i074_stage2/)" && [ -z "$U8" ] && echo "P8 ok"
printf 'P8 HEAD 的 failed record 檔數：%s\n' "$(git ls-tree -r HEAD -- python/baselines/i074_stage2/failed/ | wc -l)"
H9="$(git rev-parse --verify HEAD)" && echo "P9 $H9"
PD="$(ps -eo pid,rss,comm)"; RD=$?                                                                           # D1：ps 先完整取值，再交給 awk
DL="$(awk '$3 ~ /^(claude|codex)/ { print "D1", $0 }' <<< "$PD")"; RA=$?; NC="$(awk '$3 == "claude" { n++ } END { print n + 0 }' <<< "$PD")"; RN=$?
printf '%s\nD1 rc：ps %s、awk %s／%s；claude 的程序數 %s\n' "${DL:-D1 （⛔ 沒有 claude／codex 的程序）}" "$RD" "$RA" "$RN" "${NC:-無}"   # codex 只記錄（可以存在、⛔ 不使用）
[ "$RD" = 0 ] && [ "$RA" = 0 ] && [ "$RN" = 0 ] && [ -n "$PD" ] && [ "$NC" = 0 ] && echo "D1 Claude 已結束 ok"  # 任一個指令失敗 ⛔ 不能當作已結束
WL="$(git worktree list --porcelain)"; RW=$?; NW="$(grep -c '^worktree ' <<< "$WL")"; RG=$?                   # 「五」6 的基準
TL="$(ls -A /tmp)"; RL=$?; TB="$(sed 's|^|基準 /tmp：|' <<< "$TL")"; RE=$?
printf '基準 worktree 登記數 %s\n%s\n基準 rc：git %s、grep %s、ls %s、sed %s、btime 的 awk %s\n' "${NW:-無}" "$TB" "$RW" "$RG" "$RL" "$RE" "$RBT"
[ "$RW" = 0 ] && [ "$RG" = 0 ] && [ "$RL" = 0 ] && [ "$RE" = 0 ] && [ "$RBT" = 0 ] && [[ "$NW" =~ ^[1-9][0-9]*$ ]] && [[ "$BT" =~ ^[1-9][0-9]*$ ]] \
  && [ -n "$TB" ] && echo "基準 ok"                                                                          # 任一個指令失敗 ⛔ 不能當作有基準
date -u +'precheck 結束 %FT%TZ'
} 2>&1 | tee "$PRE"; RT=$?; [ "$RM" = 0 ] && [ "$RT" = 0 ] && [ -s "$PRE" ] && [ "$(head -n 1 "$PRE")" = "PRE $PRE" ] \
  && [ "$(grep -c '^precheck 開始 ' "$PRE")" = 1 ] && [ "$(grep -c '^precheck 結束 ' "$PRE")" = 1 ] && grep -q '^precheck 結束 ' <<< "$(tail -n 1 "$PRE")" && echo "PRE 保存 ok：$PRE"
```

⚠️ **開跑的條件**：P1～P9（P1 三行、P2 五行、P3 三行、P5、P6、P7、P8）、D1、基準都印出 ok，P4 的每一列都看過（當天應確認的工作都是終態、running 0；平日 17:00 時段另要「P4 晚間批次已後移 ok」），
最後一行是「PRE 保存 ok」；而且 precheck 結束之後**立刻**接「三」①（間隔越短越好，⑨-1 是 55 秒、⑨-2 是 80 秒）。
⚠️ 只貼這一個區塊；看到「P4：先打一個空白、再貼上 JWT…」這一行的**實際輸出**之後，先打一個空白、再貼上 JWT、按 Enter（與 ⑨-1、⑨-2 相同）。

##### 啟動、狀態與安全中止

| 項目 | 規則 |
|---|---|
| 控制目錄 | `/dev/shm/s10-<NAME>/`（tmpfs、mode 700；名稱⛔ 不是 `i074-*`）：`run.tsv`（身分）、`wrapper.sh`、`log`（⑩ 入口的 stdout／stderr——每一步的輸出在 `<work>/logs/`，這裡只有幾 KB）、`observe.log`、`rc`（rc marker，原子寫入） |
| 啟動的環境 | `REPLAY_IMAGE_ID` 固定成封存的 image；其他都由入口與 supervisor 清理（入口清 `BASH_ENV`／`ENV`／`LD_*`／`PYTHON*`／`GIT_*`、PATH 固定；supervisor 以清單刪除 `MEM*`、`SIZING_*`、`DOCKER_*`、`I074_STAGE2_*` 等）。⚠️ 呼叫端帶 `I074_STAGE2_*` 時入口直接拒絕；`HOME`、`XDG_DATA_HOME`（identity 的位置）照傳 |
| observer（D4） | wrapper **在 ⑩ 之前**以背景啟動 observer（`--work-dir` ＝ 本次的 work、`--out` ＝ `~/i074_stage2_observe/<NAME>`，輸出到 `observe.log`）、記下它的 PID ＋ starttime；⑩ 結束之後以 TERM 停止（PID ＋ starttime 相符才送），最多等 120 秒、記下結束碼——**observer 啟動失敗或沒有結束都⛔ 不影響 ⑩ 與 rc marker**。它在 supervisor 之外啟動，不屬於「本趟」（「八之一之二」第 5 列）。⚠️ **啟動驗證只看主流程**（v2）：observer 的 starttime 讀不到（例如它立刻結束）就記成 `-`，⛔ 不算啟動失敗；observer 的狀態另印一行。報告缺失時的處理見「五」6、7 |
| 程序身分 | `harness_pid` ＝ ⑩ 入口的 PID；入口 `exec` 成 supervisor 之後 PID 與 starttime 都不變，所以 `/proc/<pid>/cmdline` 會從 `run-i074-stage2.sh` 變成 `i074-stage2-supervisor.py`。判斷存活一律用 PID ＋ starttime |
| 完成 | **rc marker 存在 ⟺ ⑩ 已結束**（wrapper 在 `wait` 之後、停止 observer 之後才寫）；② 的最後一行是判斷（v3，依序）：查詢失敗 → 等待；⑩ 的程序或帶 `i074.stage2.run` 的容器仍在 → 等待（容器停了卻不消失 → 人工判讀）；有 rc marker → 可以啟動 Claude；⛔ 沒有 rc marker 而 wrapper 與 ⑩ 都確定已結束、程序、容器、sentinel 都不在 →「四」的「不明」列（wrapper 被殺或 host 重開），可以啟動 Claude；⛔ 沒有 rc marker 而 sentinel 仍在或身分不明 → 人工判讀（⛔ 不自動放行） |
| ⚠️ 等待期間 | ⛔ 不啟動 Claude（D1：直到 rc marker 出現——finalize 與晉升的容器在最後才依當下的 MemAvailable 決定上限）、⛔ 不使用 Codex、⛔ 不跑測試、⛔ 不 build image；真正 repo 遵守操作契約（⛔ 不搬移、刪除或替換 `python/`、`python/baselines/`、`i074_stage2/`、`failed/` 本身，⛔ 不動 `.promote-staging-*` 與 `.gitignore` 的 staging 規則；其他編輯與 commit 照常——但 Claude 結束時本來就⛔ 不會有）。只用「②」查看；① 的驗證沒有通過時也一樣（⑩ 可能仍在執行）：**依 ② 最後一行的判斷，判斷是「可以啟動 Claude」之前⛔ 不啟動 Claude** |

```text id="i074_stage2_step10_launch_001"
# ① 啟動：控制目錄（tmpfs）、wrapper 腳本、身分紀錄——每一步失敗即停（整段是兩個函式（啟動與收尾），貼上之後立刻執行、執行完就移除）
s10_launch() {
local i k f o
cd /home/dev/workspace/stock_trading || { echo "cd 失敗：⛔ 不啟動"; return 1; }
EXPECTED="$(git rev-parse --verify HEAD)" && [[ "$EXPECTED" =~ ^[0-9a-f]{40}$ ]] || { echo "git rev-parse 失敗：⛔ 不啟動"; return 1; }
NAME="formal-10-$(date -u +%Y%m%dT%H%M%SZ)" && [[ "$NAME" =~ ^formal-10-[0-9]{8}T[0-9]{6}Z$ ]] || { echo "NAME 不對（「$NAME」）：⛔ 不啟動"; return 1; }
WORK="$HOME/i074_stage2_formal/$NAME"; OBS="$HOME/i074_stage2_observe/$NAME"; CTL="/dev/shm/s10-$NAME"
mkdir -p "$HOME/i074_stage2_formal" "$HOME/i074_stage2_observe" || { echo "建上層目錄失敗：⛔ 不啟動"; return 1; }
[ ! -e "$WORK" ] && [ ! -L "$WORK" ] && [ ! -e "$OBS" ] && [ ! -L "$OBS" ] || { echo "work 或 observer 的目錄已存在：⛔ 不啟動"; return 1; }
mkdir -m 700 "$CTL" || { echo "mkdir 失敗：⛔ 不碰既有的 $CTL、⛔ 不啟動"; return 1; }                    # 原子的排他：同一秒的第二次啟動停在這裡
printf 'expected\t%s\nname\t%s\nwork\t%s\nobserve\t%s\nlaunched_utc\t%s\n' "$EXPECTED" "$NAME" "$WORK" "$OBS" "$(date -u +%FT%TZ)" > "$CTL/run.tsv" \
  || { echo "寫 run.tsv 失敗：$CTL 只建了一半、⛔ 沒有啟動"; return 1; }
cat > "$CTL/wrapper.sh" <<'WRAP' || { echo "寫 wrapper.sh 失敗：$CTL 只建了一半、⛔ 沒有啟動"; return 1; }
ctl="$1"; work="$2"; obs="$3"
st()  { awk '{ sub(/.*\) /, ""); print $20 }' "/proc/$1/stat" 2>/dev/null; }   # /proc/<pid>/stat 的 starttime（第 22 欄）
run() { local s; s="$(awk '{ sub(/.*\) /, ""); print $1 }' "/proc/$1/stat" 2>/dev/null)"; [ -n "$s" ] && [ "$s" != Z ]; }   # 存在而且⛔ 不是 zombie
printf 'wrapper_pid\t%s\nwrapper_start\t%s\nwrapper_pgid\t%s\n' "$$" "$(st $$)" "$(ps -o pgid= -p $$ | tr -d ' ')" >> "$ctl/run.tsv"
python3 -B python/scripts/i074_stage2_sizing.py observe --work-dir "$work" --out "$obs" < /dev/null > "$ctl/observe.log" 2>&1 &
op=$!; os="$(st "$op")"; [ -n "$os" ] || os=-                                  # 讀不到（例如它立刻結束）記成 -：⛔ 不算 ⑩ 的啟動失敗
printf 'observer_pid\t%s\nobserver_start\t%s\n' "$op" "$os" >> "$ctl/run.tsv"
sleep 2                                                                       # observer 先開始取樣；它失敗⛔ 不影響 ⑩
REPLAY_IMAGE_ID=sha256:2a90ad1c1dd801d59373988a4d84afe1437cbee62ccab3709b06cfa8f7da5027 \
  scripts/run-i074-stage2.sh --freeze-record /home/dev/i074_stage2_sizing/formal-92-20261027T090656Z/freeze_record.json \
  --work-dir "$work" < /dev/null &
hp=$!
printf 'harness_pid\t%s\nharness_start\t%s\n' "$hp" "$(st "$hp" || true)" >> "$ctl/run.tsv"
wait "$hp"; rc=$?
if [ "$os" != - ] && [ "$(st "$op")" = "$os" ]; then kill -TERM "$op" 2>/dev/null; fi   # PID ＋ starttime 相符才送
for i in $(seq 1 120); do run "$op" || break; sleep 1; done                  # observer 寫報告最多等 120 秒
if run "$op"; then orc=未結束; else wait "$op" 2>/dev/null; orc=$?; fi
printf 'observer_rc\t%s\n' "$orc" >> "$ctl/run.tsv"
printf '%s\t%s\n' "$rc" "$(date -u +%FT%TZ)" > "$ctl/rc.tmp" && mv "$ctl/rc.tmp" "$ctl/rc"   # rc marker（原子寫入）
WRAP
setsid nohup bash "$CTL/wrapper.sh" "$CTL" "$WORK" "$OBS" > "$CTL/log" 2>&1 < /dev/null &
for i in $(seq 1 15); do                                  # 啟動之後的驗證（最多 15 秒）：7 個身分欄位各恰好一行；主流程的 5 個必須是正整數
  sleep 1
  [ -e "$CTL/rc" ] && { cat "$CTL/run.tsv"; echo "⑩ 已經結束（rc $(cut -f1 "$CTL/rc")）：開跑失敗——⛔ 不要再啟動；先執行 ②，照它最後一行的判斷"; return 1; }
  f=0; for k in wrapper_pid wrapper_start wrapper_pgid harness_pid harness_start observer_pid observer_start; do
    [ "$(awk -F'\t' -v k="$k" '$1 == k' "$CTL/run.tsv" | wc -l)" = 1 ] || f=1
    case "$k" in
      observer_*) ;;                                      # observer ⛔ 不是前置：⛔ 不驗值（可以是 -）
      *) [[ "$(awk -F'\t' -v k="$k" '$1 == k { print $2 }' "$CTL/run.tsv")" =~ ^[1-9][0-9]*$ ]] || f=1 ;;
    esac
  done
  [ "$f" = 0 ] && break
done
cat "$CTL/run.tsv"
[ "$f" = 0 ] || { echo "run.tsv 在 15 秒內⛔ 沒有寫齊：⑩ 可能仍在執行——⛔ 不要再啟動、⛔ 不啟動 Claude；用 ② 查看，依它最後一行的判斷"; return 1; }
for k in wrapper harness; do                               # PID ＋ starttime 都相符：wrapper 與 ⑩ 都還在
  [ "$(awk '{ sub(/.*\) /, ""); print $20 }' "/proc/$(awk -F'\t' -v k="${k}_pid" '$1 == k { print $2 }' "$CTL/run.tsv")/stat" 2>/dev/null)" \
    = "$(awk -F'\t' -v k="${k}_start" '$1 == k { print $2 }' "$CTL/run.tsv")" ] \
    || { echo "$k 的身分無法確認（或已結束）：⛔ 不要再啟動、⛔ 不啟動 Claude；用 ② 查看，依它最後一行的判斷"; return 1; }
done
o="$(awk -F'\t' '$1 == "observer_start" { print $2 }' "$CTL/run.tsv")"     # observer 只報告、⛔ 不擋 ⑩
if [ "$o" != - ] && [ "$(awk '{ sub(/.*\) /, ""); if ($1 != "Z") print $20 }' "/proc/$(awk -F'\t' '$1 == "observer_pid" { print $2 }' "$CTL/run.tsv")/stat" 2>/dev/null)" = "$o" ]; then
  echo "observer：執行中"
else
  echo "observer：⚠️ 沒有在執行——⑩ 照常（只影響觀測；看 $CTL/observe.log，結果照實記錄）"
fi
echo "已啟動：NAME＝$NAME（CTL＝$CTL；之後用 ② 查看）"
}
s10_done() { unset -f s10_launch s10_done; echo "① 的結束碼：$1（0 以外：照上一行的訊息處理）"; return "$1"; }   # 收尾：移除兩個函式、印出並回傳結束碼
s10_launch; s10_done "$?"

# ② 狀態（任何時候都可以執行；CTL 換成實際的目錄）——最後一行是判斷：「可以啟動 Claude」之前⛔ 不啟動 Claude
CTL=/dev/shm/s10-<NAME>
v()     { awk -F'\t' -v k="$1" '$1 == k { print $2 }' "$CTL/run.tsv" 2>/dev/null; }
st()    { awk '{ sub(/.*\) /, ""); if ($1 != "Z") print $20 }' "/proc/$1/stat" 2>/dev/null; }   # 存在而且⛔ 不是 zombie 才印 starttime
alive() { [ -n "$1" ] && [ -n "$2" ] && [ "$2" != - ] && [ "$(st "$1")" = "$2" ]; }    # pid ＋ starttime 都相符才算同一個程序
idn()   { local p s; p="$(v "${1}_pid")"; s="$(v "${1}_start")"                       # 欄位缺失 → 不明（⛔ 不能當作已結束）
          if [ -z "$p" ] || [ -z "$s" ] || [ "$s" = - ]; then echo 不明; elif alive "$p" "$s"; then echo 執行中; else echo 已結束; fi; }
RC="$(cut -f1 "$CTL/rc" 2>/dev/null)"; A=/run/lock/i074-stage2.active; SE="$({ [ -e "$A" ] || [ -L "$A" ]; } && echo 有 || echo 無)"
PL="$(ps -eo pid,lstart,args)"; RPL=$?                                        # ps 先完整取值，再交給 awk
SP="$(awk -v w="$CTL/wrapper.sh" 'index($0, w) || /run-i074-stage2\.sh|i074-stage2-supervisor\.py/' <<< "$PL")"; RSP=$?
CN="$(docker ps -a --filter label=i074.stage2.run --format '{{.ID}} {{.Status}} {{.Names}}')"; RCN=$?   # 帶 ⑩ 標籤的容器（含已停止的）
echo "⑩：$(idn harness)；wrapper：$(idn wrapper)；observer：$(idn observer)；rc：${RC:-無}；sentinel：$SE"
printf 'wrapper／⑩ 的入口、supervisor、orchestrator 的程序：%s\n帶 i074.stage2.run 的容器：%s\n（rc：ps %s、awk %s、docker ps %s）\n' "${SP:-無}" "${CN:-無}" "$RPL" "$RSP" "$RCN"
echo "state：$(ls "$(v work)/state" 2>/dev/null | tr '\n' ' ')"
tail -3 "$CTL/log"
if [ "$RPL" != 0 ] || [ "$RSP" != 0 ] || [ -z "$PL" ] || [ "$RCN" != 0 ]; then    # 判斷依序（v3）：查詢失敗 → 程序或容器 → rc marker → 不明
  echo "判斷：查詢失敗——繼續等待、稍後再執行 ②（⛔ 不啟動 Claude）"
elif [ -n "$SP" ] || [ -n "$CN" ]; then
  echo "判斷：⑩ 的程序或容器仍在——繼續等待（⛔ 不啟動 Claude、⛔ 不要再啟動；容器已停止卻一直不消失 → 人工判讀）"
elif [ -n "$RC" ]; then
  echo "判斷：⑩ 已結束（rc $RC；sentinel：$SE），程序與容器都不在——可以啟動 Claude，依「四」判讀"
elif [ "$SE" = 無 ] && [ "$(idn wrapper)" = 已結束 ] && [ "$(idn harness)" = 已結束 ]; then
  echo "判斷：⛔ 沒有 rc marker，而 wrapper 與 ⑩ 都已結束，程序、容器、sentinel 都不在——「四」的「不明」列：可以啟動 Claude"
else
  echo "判斷：⛔ 沒有 rc marker，而 sentinel 仍在、或身分不明——人工判讀（⛔ 不自動放行；看上面各行，再依「四」的「sentinel 仍存在」或「不明」列）"
fi

# ③ 安全中止（只在必要時——replay 的容器啟動之後中止會佔物理啟動的額度，見「四」；延用 ② 的函式）：身分相符才對 supervisor 送一次 TERM
hp="$(v harness_pid)"; hs="$(v harness_start)"
if alive "$hp" "$hs" && grep -qa 'i074-stage2-supervisor.py' "/proc/$hp/cmdline"; then kill -TERM "$hp"; else echo "身分不符或已結束：⛔ 不送訊號"; fi
```

⚠️ ③ 之後 supervisor 依「八之一之二」第 8 列正常釋放（後代 TERM 20 秒 → KILL 5 秒、移除本趟的容器、刪 sentinel、放鎖），回 143；
⛔ 不要再送第二次、⛔ 不要對其他程序送訊號。之後依「四」判讀。

##### `--resume`／`--promote`

④ `--resume`／`--promote`（**只在「四」指示時**才用；同樣由使用者在自己的終端機執行、Claude 結束）：先把第二行的兩個值改成實際的，再整段貼上。
前置條件（P3 的 image、identity 與它的 SHA，P5，P7 的 sentinel、容器與程序）的輸出存進控制目錄的 `precheck.txt`；之後的狀態一樣用 ②（CTL 換成 ④ 印出的目錄）。

```text id="i074_stage2_step10_resume_001"
# ④ --resume／--promote：MODE 是 resume 或 promote；N 是 ① 印出的 NAME（⛔ 不改就會被拒絕）
MODE="resume"; N="formal-10-<UTC>"
s10_rp() {
local mode="$1" name="$2" i k f WORK CTL PCO RPC
cd /home/dev/workspace/stock_trading || { echo "cd 失敗：⛔ 不啟動"; return 1; }
case "$mode" in resume|promote) ;; *) echo "MODE 只能是 resume 或 promote（「$mode」）：⛔ 不啟動"; return 1 ;; esac
[[ "$name" =~ ^formal-10-[0-9]{8}T[0-9]{6}Z$ ]] || { echo "N 不對（「$name」）：⛔ 不啟動"; return 1; }
WORK="$HOME/i074_stage2_formal/$name"
[ -d "$WORK" ] && [ ! -L "$WORK" ] || { echo "work 不存在或是 symlink（$WORK）：⛔ 不啟動"; return 1; }
# 前置條件（「四」末段）：任一項⛔ 不成立就⛔ 不啟動；在子 shell 裡跑，輸出之後存進控制目錄
PCO="$(
  date -u +'④ precheck %FT%TZ'
  IMG=sha256:2a90ad1c1dd801d59373988a4d84afe1437cbee62ccab3709b06cfa8f7da5027
  ID="${XDG_DATA_HOME:-$HOME/.local/share}/stock_trading/i074_stage2/run_identity.json"
  docker image inspect "$IMG" > /dev/null || { echo "P3 image ⛔ 不在本機"; exit 1; }; echo "P3 image ok"
  python3 -c 'import json,sys; sys.exit(0 if json.load(open(sys.argv[1]))["expected_image_id"] == sys.argv[2] else 1)' "$ID" "$IMG" \
    || { echo "P3 identity ⛔ 不符"; exit 1; }; echo "P3 identity ok"
  IS="$(sha256sum < "$ID" | cut -d' ' -f1)"
  [ "$IS" = a02bf3bd3f44cadb8d9df2e5e9d7d6b89d92cca2130e2e85526cdc8b139d9f4d ] || { echo "P3 identity 的 SHA ⛔ 不符（${IS:-讀不到}）"; exit 1; }; echo "P3 identity SHA ok"
  awk '/^MemAvailable:/ { m = int($2 / 1024); f = 1 } END { printf "P5 MemAvailable %d MiB（門檻 950）\n", m; exit !(f && m >= 950) }' /proc/meminfo \
    || { echo "P5 ⛔ 不成立"; exit 1; }; echo "P5 ok"
  A7=/run/lock/i074-stage2.active; [ ! -e "$A7" ] && [ ! -L "$A7" ] || { echo "P7 sentinel 存在（只能重開機解除，⛔ 不得手動刪除）"; exit 1; }
  L7="$(docker ps -a --filter label=i074.stage2.run -q)" || { echo "P7 docker ps 失敗"; exit 1; }
  [ -z "$L7" ] || { echo "P7 帶 i074.stage2.run 的容器：$L7"; exit 1; }
  PP="$(ps -eo pid,args)" && [ -n "$PP" ] || { echo "P7 ps 失敗"; exit 1; }
  P7="$(awk '/run-i074-stage2\.sh|i074-stage2-supervisor\.py|i074-stage2-(acceptance|sizing)\.sh|i074_stage2_sizing\.py observe/' <<< "$PP")" \
    || { echo "P7 awk 失敗"; exit 1; }
  [ -z "$P7" ] || { echo "P7 程序：$P7"; exit 1; }
  echo "P7 ok（sentinel、容器、程序）"
)"; RPC=$?
printf '%s\n' "$PCO"
[ "$RPC" = 0 ] || { echo "④ 的前置條件⛔ 不成立：⛔ 不啟動"; return 1; }
CTL="/dev/shm/s10-$name-$mode-$(date -u +%Y%m%dT%H%M%SZ)"
mkdir -m 700 "$CTL" || { echo "mkdir 失敗：⛔ 不碰既有的 $CTL、⛔ 不啟動"; return 1; }
printf '%s\n' "$PCO" > "$CTL/precheck.txt" \
  && printf 'expected\t%s\nname\t%s\nwork\t%s\nmode\t%s\nlaunched_utc\t%s\n' "$(git rev-parse --verify HEAD)" "$name" "$WORK" "$mode" "$(date -u +%FT%TZ)" > "$CTL/run.tsv" \
  || { echo "寫控制目錄失敗：$CTL 只建了一半、⛔ 沒有啟動"; return 1; }
cat > "$CTL/wrapper.sh" <<'WRAP' || { echo "寫 wrapper.sh 失敗：$CTL 只建了一半、⛔ 沒有啟動"; return 1; }
ctl="$1"; work="$2"; mode="$3"
st()  { awk '{ sub(/.*\) /, ""); print $20 }' "/proc/$1/stat" 2>/dev/null; }   # /proc/<pid>/stat 的 starttime（第 22 欄）
printf 'wrapper_pid\t%s\nwrapper_start\t%s\nwrapper_pgid\t%s\n' "$$" "$(st $$)" "$(ps -o pgid= -p $$ | tr -d ' ')" >> "$ctl/run.tsv"
REPLAY_IMAGE_ID=sha256:2a90ad1c1dd801d59373988a4d84afe1437cbee62ccab3709b06cfa8f7da5027 \
  scripts/run-i074-stage2.sh "--$mode" --work-dir "$work" < /dev/null &
hp=$!
printf 'harness_pid\t%s\nharness_start\t%s\n' "$hp" "$(st "$hp" || true)" >> "$ctl/run.tsv"
wait "$hp"; rc=$?
printf '%s\t%s\n' "$rc" "$(date -u +%FT%TZ)" > "$ctl/rc.tmp" && mv "$ctl/rc.tmp" "$ctl/rc"   # rc marker（原子寫入）
WRAP
setsid nohup bash "$CTL/wrapper.sh" "$CTL" "$WORK" "$mode" > "$CTL/log" 2>&1 < /dev/null &
for i in $(seq 1 15); do                                  # 啟動之後的驗證（最多 15 秒）：5 個身分欄位各恰好一行、都是正整數
  sleep 1
  [ -e "$CTL/rc" ] && { cat "$CTL/run.tsv"; echo "已經結束（rc $(cut -f1 "$CTL/rc")）：⛔ 不要再啟動；先執行 ②（CTL＝$CTL），照它最後一行的判斷"; return 1; }
  f=0; for k in wrapper_pid wrapper_start wrapper_pgid harness_pid harness_start; do
    [ "$(awk -F'\t' -v k="$k" '$1 == k' "$CTL/run.tsv" | wc -l)" = 1 ] \
      && [[ "$(awk -F'\t' -v k="$k" '$1 == k { print $2 }' "$CTL/run.tsv")" =~ ^[1-9][0-9]*$ ]] || f=1
  done
  [ "$f" = 0 ] && break
done
cat "$CTL/run.tsv"
[ "$f" = 0 ] || { echo "run.tsv 在 15 秒內⛔ 沒有寫齊：可能仍在執行——⛔ 不要再啟動、⛔ 不啟動 Claude；用 ②（CTL＝$CTL）查看，依它最後一行的判斷"; return 1; }
for k in wrapper harness; do                               # PID ＋ starttime 都相符：wrapper 與 supervisor 都還在
  [ "$(awk '{ sub(/.*\) /, ""); print $20 }' "/proc/$(awk -F'\t' -v k="${k}_pid" '$1 == k { print $2 }' "$CTL/run.tsv")/stat" 2>/dev/null)" \
    = "$(awk -F'\t' -v k="${k}_start" '$1 == k { print $2 }' "$CTL/run.tsv")" ] \
    || { echo "$k 的身分無法確認（或已結束）：⛔ 不要再啟動、⛔ 不啟動 Claude；用 ②（CTL＝$CTL）查看，依它最後一行的判斷"; return 1; }
done
echo "已啟動：CTL＝$CTL（之後用 ② 查看，把 ② 的 CTL 換成這個目錄）"
}
s10_rp_done() { unset -f s10_rp s10_rp_done; echo "④ 的結束碼：$1（0 以外：照上一行的訊息處理）"; return "$1"; }   # 收尾：移除兩個函式、印出並回傳結束碼
s10_rp "$MODE" "$N"; s10_rp_done "$?"
```

##### 判讀與分支（一律依 rc ＋ `<work>/state/` ＋ 真正 repo 的磁碟事實；每一次嘗試都記進結果）

**先看 sentinel**（v2）：rc marker 出現之後，⛔ 不論 rc，`/run/lock/i074-stage2.active` 仍存在（`-e` 或 `-L`）→ 一律走下表的「sentinel 仍存在」列；
sentinel ⛔ 不存在才依 rc 對照其他列。

**計次的分界**（v2）：留下 artifact（成功 archive 或 failed record）才佔上限 ①。`state/replay_started.json` 寫在呼叫 runner **之前**，只代表「準備啟動」，
⛔ 不能單獨當作物理啟動。它不存在 → ⛔ 不計入任何上限（「正式 scan 的計次裁決」：preflight 與指紋檢查失敗⛔ 不計入）。它存在而
`replay_done.json` ⛔ 不存在時，依 `<work>/logs/replay.{out,err}`、observer 的報告與 `btime` **依序**分成三種（v3：只認容器啟動的直接證據）：

| 分類（依序判斷） | 證據 | 計次 |
|---|---|---|
| **已啟動** | 有**容器內程序的直接證據**，任一：observer 報告的 `replay_seen` 是 `true`；`logs/replay.err` 有只有容器內的 Python 才會印的路徑——`/usr/local/lib/python3.11/` 或 `File "/app/`（host 是 Python 3.9.2，兩個路徑都不存在。⑨-1 實測：量測趟與 failure 趟的 `replay.err` 都在 mem-guard 那一行之後、開跑約 1 分鐘內出現 3 個 sklearn 的 `InconsistentVersionWarning`，是容器載入模型時印的）。⚠️ ⛔ 不用 replay 的 rc 推論：runner 印完 `==> offline replay：`、還沒 `exec docker run` 就被訊號終止，也會留下 137／143 | 佔上限 ② 一格、⛔ 不佔 ① |
| **沒有進到 Docker** | 全部成立：`logs/replay.out` 是一般檔（⛔ 不是 symlink）而且⛔ 沒有以 `==> offline replay：` 開頭的行（runner 在 `docker run` 之前的檢查——mem-guard 下限、run identity、artifact、patch canonical、image——就結束了）；host 自 `<NAME>` 的 UTC 時間之後⛔ 沒有重開機（`/proc/stat` 的 `btime` 早於它——重開機可能讓還沒寫回磁碟的 log 缺行，缺行⛔ 不能證明沒有啟動）；也⛔ 沒有上一列的直接證據 | ⛔ 不計入（同 preflight 與指紋檢查失敗） |
| **無法確認** | 其他全部，例如：有 `==> offline replay：` 的行但沒有直接證據（⛔ 不論 rc）；重開機過；`replay.out` 不存在或不是一般檔 | **停下、由使用者裁決**是否計入 ② |

⚠️ observer 的 `replay_seen` 是 `false` 或沒有報告，⛔ 不能當作「沒有啟動」（observer ⛔ 不是前置，可能沒在跑）。分類與依據（引用的那幾行原樣）記進結果。
**降級**：host 在「五」完成之前重開過（`btime` 晚於 `<NAME>` 的 UTC 時間）→ 控制目錄與 observer 的狀態消失、sentinel 也隨 `/run/lock` 消失；
`<work>` 與真正 repo 的檔案仍在（durability 由 ⑩ 自己的 fsync 與 `--promote` 處理）——先停下回報，由「三」的 ② 改看 `<work>/state/` 與真正 repo，再依下表。

| rc ／ 狀態 | 判讀 | 處置 |
|---|---|---|
| **0** | 成功 archive 已在真正 repo durable（佔上限 ① 與 ② 各一格） | 「五」的驗證全做 → **⑩ 成功** → 記錄 → review → 使用者 commit（`python/baselines/i074_stage2/evidence/` ＋ 文件）→ ⑪ |
| **6** | 反事實失效：failed record 已在真正 repo durable（佔 ① 與 ② 各一格） | 「五」適用的部分 → 記錄 → **使用者必須先 commit 這筆 failed record**（下一次 ⑩ 的 lookup 才看得到）→ ⛔ 不得重跑同一個語意 SHA；before 重跑的資格（不同的 counterfactual 語意 SHA、只有白名單產品檔的 diff 改變）牽涉新的 patch → ⑨、⑨-1、⑨-2 全部重做——**停下回報、另立計畫** |
| **2** | preflight 的 lookup 命中（⛔ 不計入） | 停下回報（目前 HEAD ⛔ 沒有任何 failed record，⛔ 不應發生） |
| **1**，`replay_started.json` ⛔ 不存在 | preflight 或之前的步驟失敗、還沒有終態（⛔ 不計入） | 依 `log` 的 `ERROR:` 與 `<work>/logs/` 查明：⛔ 不需要改程式（暫時性的 docker 錯誤、批次撞期、磁碟、記憶體、殘留）→ 重新確認 P1～P10 之後以**新的** work 與控制目錄重跑；**同一個原因連續 2 次就停下回報**；需要改程式 → 停下、另立計畫（改了 `scripts/`、`python/` → ⑨-2 重跑） |
| **1**，`replay_started.json` 存在、`replay_done.json` ⛔ 不存在 | runner 在 Docker 之前就結束、replay 回 0／6 以外的值、或輸出形狀不符——⛔ 沒有 artifact、⛔ 不佔 ①；⛔ 不能 `--resume`。依上面的三分 | **沒有進到 Docker** → 同上一列（⛔ 不計入；原因多半是記憶體下限或環境，看 `<work>/logs/replay.err`）。**已啟動**或**無法確認** → **停下回報**（D5）：記事故紀錄（`<work>/logs/replay.{out,err}`、observer 的峰值與 MemAvailable、容器上限、dmesg 的 OOM）；已啟動 → 是否用掉 before 正式趟**唯一一次的崩潰重試**由使用者裁決；無法確認 → 是否計入 ② 也由使用者裁決；⛔ 不自動重跑 |
| **1**，`replay_done.json` 與 `attempt.json` 都存在 | finalize／publish 回 1 而且沒有終態（⛔ 不佔任何上限：finalize 失敗只重跑 finalize） | 查明原因 → `scripts/run-i074-stage2.sh --resume --work-dir <work>`（同一個控制目錄的「三」④ 指令）；⛔ 不 replay。同一個原因連續 2 次就停下回報 |
| **1**，`replay_done.json` 存在、`attempt.json` ⛔ 不存在、⛔ 沒有終態 | replay 之後的檢查點不符 | 停下回報、另立 issue（⛔ 不發布、⛔ 不能 `--resume`） |
| **3** | 某一層的 durability 未確認 | `--promote`（冪等）；直到 0／6；同一個原因連續 2 次就停下回報 |
| **8** | 晉升沒有確認完成、可以安全重跑 | 排除原因（空間、另一個 `--promote`）之後 `--promote` |
| **9** | 需要人工判斷 | 停下回報：看 `<work>/logs/promote.err`；⛔ 不手動搬檔、⛔ 不自動重跑 |
| **128＋N**（例如 ③ 之後的 143；137 見下一列） | 被訊號中斷、supervisor 已清空本趟並刪 sentinel | 先依 `state/` 與上面的三分判斷 replay 有沒有啟動（無法確認 → 由使用者裁決）→ `--promote`，由它依磁碟事實裁決（有終態 → 0／6；沒有 → 9，交人工依計次政策處理） |
| **137**，sentinel ⛔ 不存在 | 持鎖階段的子程序被 SIGKILL（常見是 host 的 OOM killer）；supervisor 已清空本趟、刪 sentinel 之後才回傳——**⛔ 不需要重開機** | 先確認沒有殘留（帶 `i074.stage2.run` 鍵的容器、⑩ 的程序——P7 的那兩項；任一個指令失敗⛔ 不能當作沒有）、記下 `dmesg` 的 OOM 紀錄 → 同「128＋N」列。⚠️ sentinel ⛔ 不存在卻有殘留 ＝ 異常：**停下回報**（⛔ 不重開機、⛔ 不自己清） |
| **sentinel 仍存在**（⛔ 不論 rc；常見是 137——supervisor 自己被 SIGKILL；收回失敗時是 1） | supervisor 的清理沒有完成 | **停下回報**：sentinel 只能靠**重開機**解除（⛔ 不得手動刪除；重開機會中斷 live 服務——v29 決策 9，使用者已知並接受）。重開機由使用者決定時機；之後先查 `docker ps -a --filter label=i074.stage2.run`，有殘留就 `docker rm -f`，再 `--promote` 依磁碟事實裁決 |
| ⛔ 沒有 rc marker（wrapper 被殺或 host 重開；② 的判斷是「不明」列） | 不明 | 停下回報：以 ② 與 `state/`、真正 repo 的 `evidence/`／`failed/`、sentinel 判斷，再對照上面各列 |

⚠️ `--resume`／`--promote` 也要經 supervisor 取同一把鎖、同一套 sentinel；同樣由使用者在自己的終端機執行（Claude 結束），前置條件只需 P3、P5、P7 的
sentinel、容器與程序（⛔ 不需要 P4 的時段——晉升只要幾分鐘，但仍避開批次的開始時刻；容器是實作時加上的：supervisor 本來就拒絕殘留的 label 容器，提早在 precheck 擋下），
指令在「三」④（與 ① 同一套 wrapper、⛔ 沒有 observer；控制目錄 `/dev/shm/s10-<NAME>-<resume|promote>-<UTC>/`；狀態一樣用 ②，把 CTL 換成這個目錄）。

##### 跑完之後

* rc 0：真正 repo 的 `git status` 只有 `?? python/baselines/i074_stage2/evidence/…`；晉升 ＝ 複本的來源（逐檔 SHA）；信任根（`base_commit` ＝ freeze record 的
  `repo_head`）；複本內的 `i074_stage2_preflight.py state-check --require run,preflight,replay_started,replay_done`（唯讀）；殘留；數字與 observer 的報告（只記錄）。
* 保存：控制目錄（含 `observe.log`）與 `$PRE` 複製進 `~/i074_stage2_formal/<NAME>.ctl/`（`precheck.txt` mode 600），`cmp` 相同、重驗 `$PRE` 的三項之後才刪 tmpfs 的原檔；
  observer 的 `--out` 原位置保存；⑩ 與 ⑨-2 的 `<work>` 保存到 evidence 的 commit 之後。
* ⑪（B／C 判讀器）只在 rc 0、上述驗證全部成立、使用者 commit `python/baselines/i074_stage2/evidence/` 之後進行。

### I-074 Stage 2 的 sizing harness（步驟 ④；2026-09-24 實作、2026-09-29 review 通過；⑦b 改動 ✅ review 通過；⑦d 改動 ✅ review 通過；有效性條件 ✅ review 通過並 commit `c49fde1`；2026-10-27 ⑨-2 正式確認重跑，✅ review 通過並 commit `62e1773`）

⚠️ **已退役（T-077，2026-10-30）**：本節的入口（`i074-stage2-sizing.sh`、`lib/i074-sizing-docker-shim.sh`、`i074_stage2_sizing.py`）已自 repo 刪除，最後版本見 `c6c2481`（例如 `git show c6c2481:scripts/i074-stage2-sizing.sh`）。本節保留作為紀錄，⛔ 不能再照著貼上執行；仍然可以執行的判讀與 image 還原見「I-074 Stage 2 的 B／C 判讀與 image 還原」。

⚠️ 規格見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)「I-074 Stage 2 的容量驗收」與本節；計畫（歷史）見 `git show 20eacb2:docs/issue.md` 的 I-074「Stage 2 步驟 ④：sizing harness 計畫書」（v7 ＋ 差異 1、2）；本節只寫**操作程序**。
它量的是 **`P_B`**（Stage 2 從 replay 開始到發布完成，磁碟上新增用量的峰值）與證據層每個程序的記憶體峰值，
供步驟 ⑤ 裁定 `M_safety`。⛔ 它**不是**正式的證據入口，⛔ 也⛔ 不做可用空間檢查（preflight 屬 ⑦）。

```text id="i074_stage2_sizing_usage_001"
# ④ 可用性驗證（允許未 commit；報告記錄實際執行的腳本 SHA-256）
REPLAY_IMAGE_ID=sha256:2a90ad1c… scripts/i074-stage2-sizing.sh --work-dir ~/i074_stage2_sizing/<名稱>

# ⑨-2 的正式確認重跑（＝ ⑤ 的 --formal 量測、以 ⑩ 要用的 HEAD 產出 freeze record；scripts/、python/、.gitattributes 必須 clean；
#   harness 檔案必須等於 HEAD；stdout／stderr ⛔ 不得導到量測中的檔案系統上的一般檔案——wrapper 導到 tmpfs）
#   ⚠️ 完整的程序（P1～P10 的 precheck、啟動與程序身分、狀態、安全中止、判讀與各分支、驗證與保存）見 git show 20eacb2:docs/issue.md 的 I-074
#   「Stage 2 步驟 ⑨-2 細部計畫 v4」的「二」～「五」：由使用者在 tmux／自己的終端機執行，Claude 先結束（Codex ⛔ 不使用）。
#   2026-10-27 的 ⑨-2 以簡易指令 s92（git show 20eacb2:docs/plans/i074-stage2-step92-s92.md）執行，結果見 sr-zone-scoring.md「I-074 Stage 2 的容量驗收」的「⑨-2 的正式結果」。
#   固定的環境（「三」）：env -u 移除 sizing 鏈會讀的設定，每個容器以預設的 700m 各自 clamp、clamp 之後 ＜ 447m 的那一步⛔ 不建容器
env -u MEM -u CPUS -u TOOLING_PATCH -u REPLAY_DRY_RUN -u PY_IMAGE -u I074_SIZING_FAULT \
    -u SIZING_SNAPSHOT -u SIZING_PROFILE -u SIZING_REPLAY_MODE -u SIZING_REPLAY_COMPUTE \
    MEM_MIN_MB=447 MEM_RESERVE_MB=150 MEM_FORCE=0 MEM_STRICT=0 \
    REPLAY_IMAGE_ID=sha256:2a90ad1c1dd801d59373988a4d84afe1437cbee62ccab3709b06cfa8f7da5027 \
  scripts/i074-stage2-sizing.sh --formal --work-dir ~/i074_stage2_sizing/formal-92-<UTC 時間> < /dev/null

# ⑨-2 跑完之後（頂層有 freeze_record.json 時）：成對、repo_head、容器上限（⑨-2 細部計畫「五」3；歷史：git show 20eacb2:docs/issue.md）與 raw manifest
python3 python/scripts/i074_stage2_freeze_record.py check-pair --record <work>/freeze_record.json --report <work>/sizing_report.json
python3 python/scripts/i074_stage2_freeze_record.py check-basic --record <work>/freeze_record.json     # 印出的 repo_head ＝ 開跑前記下的 HEAD
python3 python/scripts/i074_stage2_sizing.py raw-manifest --raw <work>/raw \
  --repo . --expected-repo-head <EXPECTED> --out ~/i074_stage2_sizing/<NAME>.raw-manifest.json
```

⚠️ ⑤ 原本的範例（`REPLAY_IMAGE_ID=… scripts/i074-stage2-sizing.sh --formal --work-dir …`，⛔ 沒有固定的 `MEM*` 環境）在 2026-10-27 改成上面 ⑨-2 的版本：
呼叫端 export 的 `MEM` 會讓七個 finalizer 改以 fixture 的 clamp 值為請求值，`MEM_MIN_MB` 的預設下限也只有 256m（⑨-2 細部計畫「〇」與第一、二輪 review）。

| 項目 | 規則 |
|---|---|
| `--work-dir` | ⚠️ 必須在 repo **外**（以 canonical path 判斷，parent symlink 指回 repo 也拒絕）、⛔ 不得已存在；harness 在裡面建 `git clone --no-hardlinks` 的複本並從**複本**執行正式入口——正式腳本的路徑常數由腳本位置推導，⛔ 不會寫到真正的 repo |
| 耗時與空間 | 約 6～7 分鐘（⑨-2 實測 5 分 20 秒）；`<work>` 約 450 MB（複本 ＋ 三條路徑的 run 目錄與 worktree；⑨-2 實測 384M）。只有 ④ 的可用性驗證與開發用的目錄可以用完整個刪除。⚠️ **正式的 `<work>` ⛔ 不刪**（2026-10-27，⑨-2 細部計畫「五」7）：⑨-2 通過的那一次（頂層有 freeze record）是 ⑩ 的 `--freeze-record` 來源，**在原位置保存到 ⑩ 晉升結果的 commit 之後**——⛔ 不搬移、⛔ 不複製、⛔ 不改上層目錄的名字（⑩ 的來源規則：`meta.work` ≠ 來源目錄就拒絕）；其他正式嘗試的 `<work>`、`<NAME>.ctl/` 與 raw manifest 保存到 I-074 收斂（⚠️ `~/i074_stage2_sizing/` 整個目錄已於 2026-10-29 I-074 收斂時依使用者確認刪除；正式值與錨見 `sr-zone-scoring.md`「I-074 Stage 2 的容量驗收」） |
| ⚠️ 量測期間 | ⛔ **不要動真正的 repo**（含 commit、編輯檔案）——harness 每條路徑前後比對它的完整 inventory，任何變化都會 fail-closed；也⛔ 不要在 `<work>` 裡建檔 |
| harness 的狀態 | 全在 host tmpfs `/dev/shm/i074-sizing-<run id>/`（S），⛔ 不落在量測的檔案系統；成功時複製到 `<work>/raw/`、失敗時發布成 `<work>/raw-failed/`——⚠️ 兩者都⛔ 不含 shim 的入口 `bin/docker`（複製之前只移除這一個 symlink，`readlink` 的結果記進 `console.log`；本體在 `harness/`、有 `MANIFEST` 的 SHA），raw manifest 因此產得出來。⚠️ **步驟的 process group 確實結束（`TERM` 等 20 秒、仍有成員就升級 `KILL` 再等 5 秒）、收養的程序與容器全部清掉**之後才產生 `raw-failed/`（2026-10-15 ⑨-1 前置修正；任一沒成功 → **只保留 S**、⛔ 沒有 `raw-failed/` 與摘要，S 只當診斷資料——仍存活的程序可能還在寫它；stderr 印出 S 的位置、移除不了的容器 CID（請手動 `docker rm -f`）與收不掉的 PID）。`raw-failed/` 以原子的方式發布：先完整複製到 `<work>/.raw-failed.staging`，成功才以同目錄的 `mv -T` 改名（發布前兩個名稱都必須⛔ 不存在）；複製失敗或中途被終止只會留下 staging（⛔ 不是證據、⛔ 不產 manifest）。**rename 是唯一的分界**：rename 之後才被終止（SIGKILL、`on_failure` 期間的 TERM）的 `raw-failed/` 仍是正式的原始量測，⛔ 不受結束碼影響。發布與摘要都成功才清 S。⚠️ raw-failed freeze record 修正（2026-10-14）：失敗時先**作廢** freeze record 與頂層報告（見「失敗」列），作廢沒有全部成功 → ⛔ 不產生 `raw-failed/`、保留 S、stderr 列出移除不了的路徑與型別；成功時 commit point 之後 S 清不掉**只警告、結束碼仍 0**（`<work>` 的結果照常有效）。⚠️ **保留的 S 的刪除**（2026-10-16 訂正，⑨-2 細部計畫第三輪 review：原本寫「依 stderr 印出的位置手動刪除」，會繞過身分檢查）：有正式的 `raw/`（頂層有報告）或 `raw-failed/` 時，保留的 S 只能在 manifest 與適用的驗證都完成之後，以身分綁定的刪除程序刪除（`run.tsv` 的四個 PID／starttime 欄位齊全而且 harness 與 wrapper 都已結束、run id 相符、恰好一個自己擁有的目錄、⛔ 沒有本次的容器與 argv 含 S 的程序；指令見本節表格下方的「保留的 S 的刪除程序」，⑨-1 與 ⑨-2 共用；2026-10-27 自 `git show 20eacb2:docs/issue.md` 的 I-074「Stage 2 步驟 ⑨-2 細部計畫」「五」複製）——⛔ 不依 stderr 的位置手動刪除；**只有診斷資料**（只保留 S、只留下 staging、host 在驗證完成之前重開過）時⛔ 不刪，停下回報 |
| 容器 | 經 docker shim 以**唯讀 rootfs、⛔ 無可寫 `/tmp`** 執行，具名 `i074sz-<run id>-<ID>`；中斷時以 cidfile 記錄的 CID `docker rm -f`。每個步驟在自己的 process group 執行，⚠️ leader 結束後 group 裡**仍有活著的成員**（背景子程序）也算失敗並收尾。成功路徑在寫出報告之前以 `docker ps` 確認本次的容器一個都不剩——⚠️ `docker ps` 本身失敗也算失敗（⛔ 查不到不能當作沒有殘留）。殘留時可用 `docker ps -a --filter name=i074sz-` 檢查 |
| 輸出 | `<work>/sizing_report.json`（canonical）與 `sizing_report.txt`：三條路徑各自的目錄取樣峰值、檔案系統取樣峰值、會計上界與 `P_path`，`P_B`，每個程序的 cgroup 峰值（含 page cache；⚠️ 旁邊的結束碼是**容器內 Python 段**的，例如 check 的 Python 段回 0、shell 段才依命中回 2），`status`（`ok`／`assumption_violated`） |
| 失敗 | 結束碼 1、⛔ 不發布頂層報告（`<work>/sizing_report.*` 與 `<work>/freeze_record.json` 都⛔ 不存在）；`<work>/failure_summary.json` 記失敗的階段與結束碼（⛔ 不宣稱 `P_B`）——⚠️ 2026-10-15 起**只與正式的 `raw-failed/` 一起出現**（它的欄位固定指向 `raw-failed/`），而且以原子的方式寫（同目錄的暫存檔 → fsync → `os.replace`：正式路徑只會是「不存在」或「完整的 canonical JSON」）；摘要寫入失敗時 `raw-failed/` 仍是正式的原始量測、S 保留。`raw-failed/` 或保留的 S 仍可能含診斷用的報告，但 freeze record 一律作廢（刪除；一般檔案的 SHA-256 記在 `console.log`）。`cp -a S <work>/raw` 本身失敗時⛔ 不經失敗清理：⛔ 沒有 `raw-failed/` 與摘要、S 保留並印出位置。⚠️ **頂層的 `freeze_record.json` 是 commit marker**（只由步驟 6 最後的同目錄 rename 產生）：它存在時⛔ 不得盲目重跑或丟棄——SIGKILL、host 的 OOM killer、HUP 等⛔ 未攔截的終止若發生在 rename 之後，結束碼可能非 0 而頂層已有紀錄；先以 `check-pair`、`raw/` 與 ⑩ 持鎖階段的來源規則判讀。⚠️ 例外（2026-10-16，⑨-2 細部計畫第三輪 review）：host 在判讀與驗證完成之前重開過（`/proc/stat` 的 `btime` 晚於開跑的時間）→ 這次**一律降級成只有診斷資料**，即使頂層有 freeze record（S 在 tmpfs 上、一起消失；`cp` 與 `mv -T` 都⛔ 沒有 fsync，當機之後的完整性無從確認）：⛔ 不交給 ⑩、⛔ 不產 manifest、⛔ 不自動重跑，停下回報 |
| 演練用的故障注入 | `I074_SIZING_FAULT=twins`（在 metadata twin 那一步中止）／`copy`（中止時略過 `raw-failed/` 的發布：⛔ 沒有 `raw-failed/` 與摘要、S 保留）／`summary`（中止時略過失敗摘要：`raw-failed/` 照常發布、⛔ 沒有摘要、S 保留）／`cleanup`（放一份假 cidfile 後中止，搭配移除不了的 docker 驗證 S 會被保留）／`stuck`（放一個忽略 `TERM` 的步驟後中止，驗證升級 `KILL`）／`group-alive`（讓 group 在 `KILL` 之後仍被視為存活，驗證 S 會被保留）／`final-check`（直接跑成功路徑結束前的容器檢查，搭配 `docker ps` 失敗驗證 fail-closed）／`orphan-ok`、`orphan-bad`（步驟的 leader 以預期／非預期的結束碼退出、背景子程序仍留在 group 裡，驗證一律收尾並中止）——⚠️ 只給 ④ 的中止點演練，`--formal` 一律拒絕 |

**保留的 S 的刪除程序**（⑨-1、⑨-2 共用；2026-10-27 自 `git show 20eacb2:docs/issue.md` 的 I-074「Stage 2 步驟 ⑨-2 細部計畫 v4」「五」複製——條件與程序本體逐位元相同，只換了區塊 id；
⑨-1 把兩個參數換成 `/dev/shm/s91-<NAME>/run.tsv` 與 `~/i074_stage2_acceptance/<NAME>/raw` 或 `raw-failed`）：

* **只用於**有正式原始量測、而且 manifest 與適用的驗證都已完成的那一次：正式的 `raw-failed/`（rename 之後才被終止、摘要缺失或清 S 失敗）；頂層有 freeze record 的 `raw/`（commit point 之後才被 KILL，或成功之後清 S 失敗的警告）；結束碼 0 的判定（清 S 失敗的警告）。**只有診斷資料**（含 host 在「五」完成之前重開過）⛔ 不用——依 D8 停下回報。
* 以身分綁定 S，下面每一項都成立才刪；任一項不成立 → ⛔ 不刪、印出原因、結束碼 1、停下回報：`run.tsv` 的 `harness_pid`、`harness_start`、`wrapper_pid`、`wrapper_start` 都恰好一個、而且是正整數（缺失、重複或不是數字都⛔ 不能當作「已結束」；第三輪 review），harness 與 wrapper 都已結束（PID ＋ starttime，同「三」②）；raw 目錄是目錄、⛔ 不是 symlink，`raw/` 旁邊有頂層報告、`raw-failed/` 旁邊⛔ 沒有 staging；raw 目錄 `meta.tsv` 的 run id 以 `harness_pid` 結尾；恰好一個 `/dev/shm/i074-*-<run id>`，是自己擁有的目錄、⛔ 不是 symlink，它的 `meta.tsv` 是同一個 run id；`docker ps` 查得到而且⛔ 沒有本次 run id 的容器；⛔ 沒有任何程序的 argv 含 S 的路徑（harness 被 KILL 之後，`on_failure` 的摘要 helper 可能還在讀 S）。

```text id="i074_stage2_sclean_001"
# 使用者在自己的終端機執行；<NAME> 換成實際的名稱；輸出記進紀錄。成功形狀把第二個參數換成 <work>/raw；控制目錄已刪時改用 <NAME>.ctl/run.tsv
bash -s -- /dev/shm/s92-<NAME>/run.tsv ~/i074_stage2_sizing/<NAME>/raw-failed <<'SH'
set -u
tsv="$1"; R="${2%/}"; W="${R%/*}"
v()     { awk -F'\t' -v k="$1" '$1 == k { print $2 }' "$tsv"; }
st()    { awk '{ sub(/.*\) /, ""); print $20 }' "/proc/$1/stat" 2>/dev/null; }
alive() { [ -n "$1" ] && [ -n "$2" ] && [ "$(st "$1")" = "$2" ]; }
no()    { echo "⛔ 不刪：$*"; exit 1; }
for k in harness_pid harness_start wrapper_pid wrapper_start; do   # 缺失、重複或不是正整數 → ⛔ 不能當作「已結束」
  [[ "$(v "$k")" =~ ^[1-9][0-9]*$ ]] || no "run.tsv 的 $k 缺失、重複或不是正整數：「$(v "$k")」"
done
hp="$(v harness_pid)"
! alive "$hp" "$(v harness_start)" || no "harness 仍在執行"
! alive "$(v wrapper_pid)" "$(v wrapper_start)" || no "wrapper 仍在執行"
[ -d "$R" ] && [ ! -L "$R" ] || no "$R 不是目錄（或是 symlink）"
case "${R##*/}" in
  raw)        [ -f "$W/sizing_report.json" ] || [ -f "$W/acceptance_report.json" ] || no "raw/ 旁邊沒有頂層報告" ;;
  raw-failed) [ ! -e "$W/.raw-failed.staging" ] && [ ! -L "$W/.raw-failed.staging" ] || no ".raw-failed.staging 存在" ;;
  *)          no "第二個參數必須是 <work>/raw 或 <work>/raw-failed" ;;
esac
rid="$(awk -F'\t' '$1 == "run_id" { print $2 }' "$R/meta.tsv")"
[[ "$rid" =~ ^[0-9]{8}T[0-9]{6}Z-[0-9]+$ ]] && [ "${rid##*-}" = "$hp" ] || no "run id（$rid）的 PID ≠ harness_pid（$hp）"
shopt -s nullglob; c=(/dev/shm/i074-*-"$rid"); [ "${#c[@]}" = 1 ] || no "符合 run id 的 S 有 ${#c[@]} 個"
SP="${c[0]}"
[ -d "$SP" ] && [ ! -L "$SP" ] && [ -O "$SP" ] || no "$SP 不是自己擁有的目錄（或是 symlink）"
[ "$(awk -F'\t' '$1 == "run_id" { print $2 }' "$SP/meta.tsv")" = "$rid" ] || no "S 的 meta.tsv 的 run id ≠ $rid"
out="$(docker ps -aq --filter "name=i074sz-$rid-")" || no "docker ps 失敗（查不到就⛔ 不能當作沒有）"
[ -z "$out" ] || no "本次 run id 的容器還在：$out"
procs="$(ps -ww -eo pid,args)" || no "ps 失敗"
[ -z "$(awk -v s="$SP" 'index($0, s)' <<< "$procs")" ] || no "還有 argv 含 S 的程序"
echo "身分相符：run id $rid、harness $hp 與 wrapper 都已結束、⛔ 沒有本次的容器與程序 → 刪除 $SP"
rm -rf -- "$SP"
[ ! -e "$SP" ] && [ ! -L "$SP" ] || no "刪不乾淨：$SP"
echo "已刪除：$SP"
SH
```

⚠️ **⑦b（2026-09-30）改動**：
- 一律用**真實的兩份 patch**（sizing 複本常數路徑的 counterfactual ＋ tooling；tooling ⛔ 不得為空）。patched worktree 以唯一的合成函式
  `replay_args_compose()` 建立；量測窗口之外先合成一次、斷言兩份的 raw SHA 各自 ＝ 增量 canonical SHA，之後每次都必須得到同一個結果。
  fixture 的 provenance 改收 host 算好的合成 SHA（`--composed-sha256`）。⑤ 的 `P_B`（空 tooling）因此是歷史值，正式值由 ⑨-2 重量。
- `meta` 多記 `tooling_sha256`（raw）、`counterfactual_canonical_sha256`、`tooling_canonical_sha256`、`composed_sha256`、`counterfactual_semantic_sha256`。
- **freeze record**（v29「八之二」）：`--formal` 時在報告產出之後、任何檔案複製到 `<work>` 之前，以
  `python/scripts/i074_stage2_freeze_record.py build` 在 S 裡建好並自我驗證；只有 `mode = formal`、`status = ok`、`P_B ≤ P_B_BUDGET`
  才寫 `<work>/freeze_record.json`（否則印原因、⛔ 不寫、結束碼仍 0——缺 freeze record 本身就擋住 ⑩）；複製之後對副本再驗一次。
  三個腳本 SHA 是 `repo_head` 中的**檔案內容** SHA-256（⛔ 不是 blob OID）。`--formal` 另要求 Stage 2 identity 存在，「檔案 ＝ HEAD」清單
  加入 freeze record 與 preflight 兩個模組。
  ⚠️ **raw-failed freeze record 修正**（2026-10-14；`git show 20eacb2:docs/issue.md` 的 I-074「Stage 2 raw-failed freeze record 修正計畫 v1」）：步驟 6 的順序改成
  收尾檢查（容器、收養）→ build（寫在 S）→ 第二次收養檢查 → `cp -a S <work>/raw` → 報告 → `<work>/.freeze_record.json.staging` →
  `check-pair`（staging ＋ 頂層報告）→ **commit point**（忽略 INT／TERM → 同目錄 `mv -T` 成 `freeze_record.json` → `DONE=1`）→ post-commit
  （只有警告、結束碼 0）。commit 之前的任何失敗（含 INT／TERM）都**作廢** S、staging、`raw/` 裡的 freeze record 與頂層的報告
  （`MEASURE_VOID_PATHS`；no-follow：symlink 只移除 link、FIFO 等只記型別、⛔ 不讀）；`on_failure` 在作廢期間忽略 INT／TERM、作廢完才恢復預設。
  acceptance ⛔ 不登記作廢清單，失敗清理與訊號行為與修正前相同。
- 與 ⑩ 的 label shim 互斥：環境帶 `I074_STAGE2_*`、或 PATH 上的 docker 是 label shim → 中止；sizing shim 同樣拒絕。

⚠️ **`status = "assumption_violated"`**（failure 路徑的峰值大於 success 路徑）時報告照樣產出，⛔ 但不得進入 ⑤ 的
正式裁定，要回頭 review 計畫。⚠️ ⑦ 的正式流程若量到比 ⑤ 裁定的 `P_B` 更大的實際峰值：⛔ 不得進入 ⑩，更新
`P_B`／`M_safety`、重跑 ⑤、回到 ⑥ 確認。

⚠️ **⑦d（2026-10-02）改動**（規格見 `git show 20eacb2:docs/issue.md` 的 I-074「Stage 2 步驟 ⑦d 細部計畫 v1」）：
- **快照與 re-exec**：主腳本開頭的 minimal bootstrap 把 harness 自己的檔案（主腳本、`scripts/lib/i074-stage2-measure.sh`、shim、
  `mem-guard.sh`、`python/scripts/i074_stage2_sizing.py`）複製到 `<S>/harness/`、寫 `MANIFEST`，再 `exec` 快照裡的主腳本——之後每一行都
  從快照執行，量測期間改動 repo 裡的這些檔案⛔ 不影響本次。`--formal` 在複製**之前**驗原檔 ＝ HEAD、複製**之後**再驗快照 ＝ HEAD。
  ⚠️ bootstrap 失敗或收到訊號時⛔ 不刪任何東西（只印出 S 的位置；請自行刪除）；快照驗證通過之後的失敗照常清 S。
  ⚠️ 實作第一輪 review：「HEAD」一律是 bootstrap **只解析一次**的 commit OID（`SIZING_BOOT_HEAD` 交給快照裡的主腳本）——工作複本
  clone 之後 checkout 它（detached）、報告的 `repo_head` 與 freeze record 都是它，報告驗 `clone_head ＝ repo_head`；`--formal` 時
  啟動 repo 的 HEAD 在 bootstrap 之後移動 → 拒絕。re-exec 在取得刪除權之前封閉驗證**整個 S 的形狀**（恰好 `harness/`、清單裡的
  檔案與它們的目錄、`MANIFEST`），多任何東西都拒絕、⛔ 不刪。
- shim 的 sidecar 另記容器實際的記憶體上限（`docker inspect` 的 `HostConfig.Memory`／`MemorySwap`；兩個 profile 都記，讀不到 →
  量測失敗）；acceptance 的報告以它逐 invocation 列出並驗證（實作第一輪 review）。
- 共用的 shell 原語（S 之後的六步清理、process group、CID 清理、量測窗口、啟動守門）抽成 `scripts/lib/i074-stage2-measure.sh`，與 acceptance harness 共用。
- **有效性條件**（2026-10-06；`git show 20eacb2:docs/issue.md` 的 I-074「Stage 2 量測的有效性條件與 ⑨-1 fail-fast 計畫」）：`report` 帶 `--clone`，`P_B_BUDGET`
  取自 S 的快照（快照清單多了 `python/scripts/i074_stage2_preflight.py`，並斷言與工作複本逐位元相同）。某條路徑
  `max(dirs_peak, accounted)` ＞ 預算（確定的超標）→ 照常寫報告（`P_B` ＞ 預算，freeze record 照舊拒寫、走回退順序；同一次的
  有效性問題列在文字版與 stderr）；沒有確定的超標、但有有效性問題（`fs_unexplained` ＞ 1 MiB 或模糊區）→ 量測**無效**、結束碼 1、
  ⛔ 不產報告，**可以重跑**（⑨-2 的判定是第一個不是無效的結果）。文字版逐路徑列出 `P_basis` 與 `fs_unexplained`。演練用的故障注入
  另加 `fs-noise`（`--formal` 一律拒絕）；正式量測的作業規則與 acceptance 一節相同（避開 live 的批次時段）。
- **freeze record 改從工作複本執行**（`<clone>/python/scripts/i074_stage2_freeze_record.py build --repo <clone>`），⛔ 不從原始 repo 的活路徑；
  `--formal` 的「檔案 ＝ HEAD」改成驗快照清單，freeze record 與 preflight 兩個模組只驗「HEAD 裡有它」。
- accounted 多一項 **`runner_frozen_patches`**：runner 以 `exec docker run` 結束、EXIT trap ⛔ 不執行，兩份 patch 的凍結副本留在 `<work>/tmp`
  （⑤ 的數字沒有這一項，保留為歷史紀錄）。報告另加 `harness_manifest`／`harness_manifest_sha256`（實際執行的完整檔案集合）。
- 演練用的故障注入另加 `bootstrap-copy`／`bootstrap-manifest`／`bootstrap-stall`（只在 snapshot pass 生效）。
- ⑦d 增補（共用原語，sizing 也套用）：bootstrap 經 python3 啟動器設 `PR_SET_CHILD_SUBREAPER` 再 exec 快照裡的主腳本；建 work 目錄之後
  `measure_subreaper_guard` 以行為驗證；每一步之後與正常結束之前檢查 harness 有沒有收養的程序（有 ＝ 步驟把程序留在 host → 中止）；
  `on_failure` 以 `reap-adopted` 清掉它們，結束碼 ≠ 0 → 保留 S。sizing 另有故障注入 `orphan-setsid`（步驟留下一個 `setsid` 的程序）；
  sizing 的**量法**（cgroup 峰值的 wrapper、sidecar 的既有欄位、報告與數字）⛔ 不變。

### I-074 Stage 2 的 memory／disk acceptance harness 與 ⑩ 的 observer（⑦d；2026-10-02 實作、2026-10-05 增補（RSS 判定，✅ 2026-10-06 commit `576a8f7`）；2026-10-06 有效性條件與 ⑨-1 fail-fast，✅ review 通過並 commit `c49fde1`）

⚠️ **已退役（T-077，2026-10-30）**：本節的入口（`i074-stage2-acceptance.sh`、`lib/i074-stage2-measure.sh`、observer（`i074_stage2_sizing.py` 的子指令））已自 repo 刪除，最後版本見 `c6c2481`（例如 `git show c6c2481:scripts/i074-stage2-acceptance.sh`）。本節保留作為紀錄，⛔ 不能再照著貼上執行；仍然可以執行的判讀與 image 還原見「I-074 Stage 2 的 B／C 判讀與 image 還原」。

⚠️ 規格見 `git show 20eacb2:docs/issue.md` 的 I-074「Stage 2 步驟 ⑦d 細部計畫 v1」；容量驗收的現況規格見 [`sr-zone-scoring.md`](./sr-zone-scoring.md)
「I-074 Stage 2 的容量驗收」。本節只寫**操作程序**。⛔ 不是正式的證據入口；**正式驗收是 ⑨-1**。

```text id="i074_stage2_acceptance_usage_001"
# ⑦d 的開發驗證（允許未 commit；stub：數分鐘，⛔ 不涵蓋 replay 的計算工作集）
REPLAY_IMAGE_ID=sha256:2a90ad1c… scripts/i074-stage2-acceptance.sh --work-dir ~/i074_stage2_acceptance/<名稱>

# ⑨-1 的正式驗收（⑨ 封存之後；clean、harness 檔案 ＝ HEAD；--replay-compute full 是唯一的量測趟，約 3 小時）
#   ⚠️ 完整的程序（P1～P9、判讀與各分支、保存）見 git show 20eacb2:docs/issue.md 的 I-074「Stage 2 步驟 ⑨-1 細部計畫 v8」的「二」～「五」：由使用者在
#   tmux／自己的終端機執行，Claude 先結束（Codex ⛔ 不使用）；stdout／stderr ⛔ 不得導到量測中的檔案系統上的一般檔案（wrapper 導到 tmpfs）。
# P1～P8 的確認、D1 的證據與「五」7 的基準（使用者在自己的終端機執行；**只貼這一個區塊**——P4 的 read 會等你貼上 JWT）：
#   整段的輸出同時存進 tmpfs 的 $PRE（mktemp：名稱不碰撞、mode 600），跑完由 Claude 複製進 <NAME>.ctl/precheck.txt（2026-10-16 修改）
cd /home/dev/workspace/stock_trading
PRE="$(mktemp "/dev/shm/s91-pre-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX.txt")"; RM=$?
{
echo "PRE $PRE"; date -u +'precheck 開始 %FT%TZ'; BT="$(awk '$1 == "btime" { print $2 }' /proc/stat)"; RBT=$?; echo "btime $BT"   # 判斷之後有沒有重開機
IMG=sha256:2a90ad1c1dd801d59373988a4d84afe1437cbee62ccab3709b06cfa8f7da5027
git merge-base --is-ancestor 53538a3 HEAD && git merge-base --is-ancestor c0cf0de HEAD \
  && git merge-base --is-ancestor ec23e4a HEAD && echo "P1 祖先 ok"   # ec23e4a ＝「十」的修正（2026-10-15 review 通過）
GS="$(git status --porcelain -- scripts python .gitattributes)" && [ -z "$GS" ] && echo "P1 clean ok"        # git 失敗 ⛔ 不能當作 clean
git diff --quiet 53538a3 HEAD -- python/baselines/i074_stage2/counterfactual_e1cbbbd.patch \
  python/baselines/i074_stage2/tooling_e1cbbbd.patch && echo "P2 ok"
sha256sum python/baselines/i074_stage2/counterfactual_e1cbbbd.patch python/baselines/i074_stage2/tooling_e1cbbbd.patch
docker image inspect "$IMG" > /dev/null && echo "P3 image ok"
ID="${XDG_DATA_HOME:-$HOME/.local/share}/stock_trading/i074_stage2/run_identity.json"
python3 -c 'import json,sys; sys.exit(0 if json.load(open(sys.argv[1]))["expected_image_id"] == sys.argv[2] else 1)' "$ID" "$IMG" \
  && echo "P3 identity ok"                                                                                   # 以結束碼判定（同 ⑨-2）
sha256sum "$ID"                                                                                              # P3：a02bf3bd…
docker inspect stock_trading-backend-1 --format '{{range .Config.Env}}{{println .}}{{end}}' | grep -E '^[A-Z_]+_(CRON|ENABLED)='   # P4
BIP="$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}' stock_trading-backend-1 | cut -d' ' -f1)"
echo "P4：先打一個空白、再貼上 JWT，按 Enter（⛔ 不回顯、⛔ 不寫進檔案或紀錄）"; read -rs TOKEN   # 空白：萬一沒跑到 read，那一行⛔ 不進 history
curl -fsS -H "Authorization: Bearer $TOKEN" "http://$BIP:8080/api/v1/scheduler/status" | python3 -c 'import json, sys
jobs = json.load(sys.stdin)["jobs"]
for j in sorted(jobs, key=lambda j: j["job_name"]):
    print("P4", j["job_name"], j["status"], j.get("started_at", "-"), j.get("finished_at", "-"), "⚠️ 仍在執行" if j["status"] == "running" else "")
print("P4 running 的數量：", sum(j["status"] == "running" for j in jobs))'; unset TOKEN
awk '/^MemAvailable:/ { m = int($2 / 1024); f = 1 } END { printf "P5 MemAvailable %d MiB（門檻 950）\n", m; exit !(f && m >= 950) }' \
  /proc/meminfo && echo "P5 ok"                                                                              # 以結束碼判定（同 ⑨-2）
PD="$(ps -eo pid,rss,comm)"; RD=$?                                                                           # D1：ps 先完整取值，再交給 awk
DL="$(awk '$3 ~ /^(claude|codex)/ { print "D1", $0 }' <<< "$PD")"; RA=$?; NC="$(awk '$3 == "claude" { n++ } END { print n + 0 }' <<< "$PD")"; RN=$?
printf '%s\nD1 rc：ps %s、awk %s／%s；claude 的程序數 %s\n' "${DL:-D1 （⛔ 沒有 claude／codex 的程序）}" "$RD" "$RA" "$RN" "${NC:-無}"   # codex 只記錄（可以存在、⛔ 不使用）
[ "$RD" = 0 ] && [ "$RA" = 0 ] && [ "$RN" = 0 ] && [ -n "$PD" ] && [ "$NC" = 0 ] && echo "D1 Claude 已結束 ok"  # 任一個指令失敗 ⛔ 不能當作已結束
df -h / /dev/shm                                                                                             # P6
S7="$(find /dev/shm -maxdepth 1 -name 'i074-*')"; RS=$?; C7="$(docker ps -a --filter name=i074sz- -q)"; RC=$?  # P7：find ⛔ 不受 zsh 的 glob 影響
PP="$(ps -eo pid,args)"; RP=$?; P7="$(awk '/i074-stage2-(acceptance|sizing)\.sh/' <<< "$PP")"; RA7=$?         # ps 先完整取值，再交給 awk
printf 'P7 S：%s\nP7 容器：%s\nP7 程序：%s\nP7 rc：find %s、docker ps %s、ps %s、awk %s\n' "${S7:-無}" "${C7:-無}" "${P7:-無}" "$RS" "$RC" "$RP" "$RA7"
[ "$RS" = 0 ] && [ "$RC" = 0 ] && [ "$RP" = 0 ] && [ "$RA7" = 0 ] && [ -n "$PP" ] && [ -z "$S7" ] && [ -z "$C7" ] && [ -z "$P7" ] \
  && echo "P7 ok"                                                                                            # 任一個指令失敗 ⛔ 不能當作沒有殘留
H8="$(git rev-parse --verify HEAD)" && echo "P8 $H8"
WL="$(git worktree list --porcelain)"; RW=$?; NW="$(grep -c '^worktree ' <<< "$WL")"; RG=$?                   # 「五」7 的基準
TL="$(ls -A /tmp)"; RL=$?; TB="$(sed 's|^|基準 /tmp：|' <<< "$TL")"; RE=$?
printf '基準 worktree 登記數 %s\n%s\n基準 rc：git %s、grep %s、ls %s、sed %s、btime 的 awk %s\n' "${NW:-無}" "$TB" "$RW" "$RG" "$RL" "$RE" "$RBT"
[ "$RW" = 0 ] && [ "$RG" = 0 ] && [ "$RL" = 0 ] && [ "$RE" = 0 ] && [ "$RBT" = 0 ] && [[ "$NW" =~ ^[1-9][0-9]*$ ]] && [[ "$BT" =~ ^[1-9][0-9]*$ ]] \
  && [ -n "$TB" ] && echo "基準 ok"                                                                          # 任一個指令失敗 ⛔ 不能當作有基準
date -u +'precheck 結束 %FT%TZ'
} 2>&1 | tee "$PRE"; RT=$?; [ "$RM" = 0 ] && [ "$RT" = 0 ] && [ -s "$PRE" ] && [ "$(head -n 1 "$PRE")" = "PRE $PRE" ] \
  && [ "$(grep -c '^precheck 開始 ' "$PRE")" = 1 ] && [ "$(grep -c '^precheck 結束 ' "$PRE")" = 1 ] && grep -q '^precheck 結束 ' <<< "$(tail -n 1 "$PRE")" && echo "PRE 保存 ok：$PRE"   # ⛔ 沒有這一行就⛔ 不開跑

# ① 啟動：控制目錄（tmpfs）、wrapper 腳本、身分紀錄——每一步失敗即停（2026-10-16 修改：整段是兩個函式（啟動與收尾），貼上之後立刻執行、執行完就移除）
s91_launch() {
local i k f
cd /home/dev/workspace/stock_trading || { echo "cd 失敗：⛔ 不啟動"; return 1; }
EXPECTED="$(git rev-parse --verify HEAD)" && [[ "$EXPECTED" =~ ^[0-9a-f]{40}$ ]] || { echo "git rev-parse 失敗：⛔ 不啟動"; return 1; }
NAME="formal-91-$(date -u +%Y%m%dT%H%M%SZ)" && [[ "$NAME" =~ ^formal-91-[0-9]{8}T[0-9]{6}Z$ ]] || { echo "NAME 不對（「$NAME」）：⛔ 不啟動"; return 1; }
WORK="$HOME/i074_stage2_acceptance/$NAME"; CTL="/dev/shm/s91-$NAME"
[ ! -e "$WORK" ] && [ ! -L "$WORK" ] || { echo "work 目錄已存在：$WORK：⛔ 不啟動"; return 1; }
mkdir -m 700 "$CTL" || { echo "mkdir 失敗：⛔ 不碰既有的 $CTL、⛔ 不啟動"; return 1; }                    # 原子的排他：同一秒的第二次啟動停在這裡
printf 'expected\t%s\nname\t%s\nwork\t%s\nlaunched_utc\t%s\n' "$EXPECTED" "$NAME" "$WORK" "$(date -u +%FT%TZ)" > "$CTL/run.tsv" \
  || { echo "寫 run.tsv 失敗：$CTL 只建了一半、⛔ 沒有啟動"; return 1; }
cat > "$CTL/wrapper.sh" <<'WRAP' || { echo "寫 wrapper.sh 失敗：$CTL 只建了一半、⛔ 沒有啟動"; return 1; }
ctl="$1"; work="$2"
st() { awk '{ sub(/.*\) /, ""); print $20 }' "/proc/$1/stat" 2>/dev/null; }   # /proc/<pid>/stat 的 starttime（第 22 欄）
printf 'wrapper_pid\t%s\nwrapper_start\t%s\nwrapper_pgid\t%s\n' "$$" "$(st $$)" "$(ps -o pgid= -p $$ | tr -d ' ')" >> "$ctl/run.tsv"
REPLAY_IMAGE_ID=sha256:2a90ad1c1dd801d59373988a4d84afe1437cbee62ccab3709b06cfa8f7da5027 \
  scripts/i074-stage2-acceptance.sh --formal --replay-compute full --work-dir "$work" < /dev/null &
hp=$!
printf 'harness_pid\t%s\nharness_start\t%s\n' "$hp" "$(st "$hp" || true)" >> "$ctl/run.tsv"
wait "$hp"; rc=$?
printf '%s\t%s\n' "$rc" "$(date -u +%FT%TZ)" > "$ctl/rc.tmp" && mv "$ctl/rc.tmp" "$ctl/rc"   # rc marker（原子寫入）
WRAP
setsid nohup bash "$CTL/wrapper.sh" "$CTL" "$WORK" > "$CTL/log" 2>&1 < /dev/null &
for i in $(seq 1 15); do                                  # 啟動之後的驗證（最多 15 秒）：5 個身分欄位各恰好一行、都是正整數
  sleep 1
  [ -e "$CTL/rc" ] && { cat "$CTL/run.tsv"; echo "harness 已經結束（rc $(cut -f1 "$CTL/rc")）：開跑失敗——交給 Claude 判讀，⛔ 不要再啟動"; return 1; }
  f=0; for k in wrapper_pid wrapper_start wrapper_pgid harness_pid harness_start; do
    [ "$(awk -F'\t' -v k="$k" '$1 == k' "$CTL/run.tsv" | wc -l)" = 1 ] \
      && [[ "$(awk -F'\t' -v k="$k" '$1 == k { print $2 }' "$CTL/run.tsv")" =~ ^[1-9][0-9]*$ ]] || f=1
  done
  [ "$f" = 0 ] && break
done
cat "$CTL/run.tsv"
[ "$f" = 0 ] || { echo "run.tsv 在 15 秒內⛔ 沒有寫齊：可能仍有程序在跑——⛔ 不要再啟動，用 ② 查看、交給 Claude"; return 1; }
for k in wrapper harness; do                               # PID ＋ starttime 都相符：wrapper 與 harness 都還在
  [ "$(awk '{ sub(/.*\) /, ""); print $20 }' "/proc/$(awk -F'\t' -v k="${k}_pid" '$1 == k { print $2 }' "$CTL/run.tsv")/stat" 2>/dev/null)" \
    = "$(awk -F'\t' -v k="${k}_start" '$1 == k { print $2 }' "$CTL/run.tsv")" ] \
    || { echo "$k 的身分無法確認（或已結束）：⛔ 不要再啟動，用 ② 查看、交給 Claude"; return 1; }
done
echo "已啟動：NAME＝$NAME（CTL＝$CTL；之後用 ② 查看）"
}
s91_done() { unset -f s91_launch s91_done; echo "① 的結束碼：$1（0 以外：照上一行的訊息處理）"; return "$1"; }   # 收尾：移除兩個函式、印出並回傳結束碼（⛔ 不存進變數）
s91_launch; s91_done "$?"                                 # $? ＝ ① 的結束碼（⛔ 不被 unset 遮蔽）

# ② 狀態（任何時候都可以執行；CTL 換成實際的目錄）
CTL=/dev/shm/s91-<NAME>
v()     { awk -F'\t' -v k="$1" '$1 == k { print $2 }' "$CTL/run.tsv"; }
st()    { awk '{ sub(/.*\) /, ""); print $20 }' "/proc/$1/stat" 2>/dev/null; }
alive() { [ -n "$1" ] && [ -n "$2" ] && [ "$(st "$1")" = "$2" ]; }      # pid ＋ starttime 都相符才算同一個程序
echo "harness：$(alive "$(v harness_pid)" "$(v harness_start)" && echo 執行中 || echo 已結束)" \
     "wrapper：$(alive "$(v wrapper_pid)" "$(v wrapper_start)" && echo 執行中 || echo 已結束)" \
     "rc：$(cut -f1 "$CTL/rc" 2>/dev/null || echo 無)"
tail -3 "$CTL/log"

# ③ 安全中止（只在必要時；延用 ② 的函式）：身分相符才對 harness 送一次 TERM
hp="$(v harness_pid)"; hs="$(v harness_start)"
if alive "$hp" "$hs" && grep -qa 'i074-stage2-acceptance.sh' "/proc/$hp/cmdline"; then kill -TERM "$hp"; else echo "身分不符或已結束：⛔ 不送訊號"; fi

# ④ 跑完之後（完成 ⟺ rc marker 存在而且 harness 已結束）：precheck 的判讀與 raw manifest 只對正式的 raw/ 或 raw-failed/
#    （⛔ 不對 .raw-failed.staging/、保留的 S 或 .S-diag/）；manifest 產生之後當場以同一個指令改帶 --check-sha256 <記下的值> 檢查
python3 python/scripts/i074_stage2_sizing.py precheck-verdict --raw <work>/raw --repo . --expected-repo-head <EXPECTED>
python3 python/scripts/i074_stage2_sizing.py raw-manifest --raw <work>/raw \
  --repo . --expected-repo-head <EXPECTED> --out ~/i074_stage2_acceptance/<NAME>.raw-manifest.json
```

| 項目 | 規則 |
|---|---|
| 做什麼 | 兩層複本（原始 repo → `<work>/real`（模擬的真正 repo）→ `<work>/repo`（工作複本，origin ＝ `<work>/real`））裡以**真實的** runner、`evaluation.py`、finalizer 與晉升跑：preflight 的 `--check-failed-record` → success（replay → `--finalize`）→ 晉升 → failure（replay → `--publish-failed-record`）→ 晉升 → `--check-failed-record`（命中）、`--recover-durability`、`--recover-failed-record`、`--envcheck`（以封存的見證輸出重新發布）、`--recover-envcheck` →（full）metadata twin → **precheck** → 量測趟 → 補量測趟的 twin |
| replay 的計算 | `stub`（預設）：launcher 只把 `_decision_replay_rows()` 換成「讀錨定的 D+1 after」；`full`（只在 ⑨-1）：真的計算（`e1cbbbd` ＋ tooling、⛔ 不套 counterfactual，算出的列與錨定的 D+1 相同），之後才套 success 的合成。`--formal` 必須帶 `full` |
| 門檻 | ⑦d 增補（RSS 判定）：每一個容器的**精確閘**（容器內 wrapper 的 `max(RUSAGE_SELF, RUSAGE_CHILDREN)`，leader 結束、收到 `ECHILD` 之後讀）與**單向偵測器**（每 50 ms 取樣的 cgroup v1 `total_rss`）都 **< 450 MiB**；每一步 host 端的最大單一程序 RSS（`host-run`：subreaper、同一種量法）**< 450 MiB**；success、failure 的 `P_path` **≤ `P_B_BUDGET`**；取樣的 host 程序群組 RSS 總和（ppid 鏈）只作**單向警報**；含 page cache 的 cgroup 峰值與晉升的磁碟只列資訊值。契約：經正常 wait 鏈保存 resource usage 的每一個程序（被 kernel 自動回收的子孫在契約外，`SIGCHLD=SIG_IGN` 偵測到即 fail-closed） |
| 容器的記憶體上限 | 報告逐 invocation 列出 daemon 實際套用的上限（mem-guard 當次下修後的 `--memory`，因容器而異）；它 ≠ 封存的 argv、讀不到、0（沒有上限）、或 `MemorySwap` ≠ `Memory`（可以用 swap）→ ⛔ 不產報告（結束碼 1）；上限**嚴格低於**門檻的容器另在 notes 列出（`total_rss` 偵測器不可能觸發，精確閘仍逐一比較） |
| 結束碼 | **0** ＝ 報告已寫且 `ok`；**2** ＝ 報告已寫但 `threshold_exceeded`（⛔ 不得進入 ⑩，依 v29「六、1」的回退順序）；**1** ＝ harness 失敗、量測無效或 precheck 擋下（⛔ 不產報告）——full 模式的 1 一律先以 `precheck-verdict` 判讀 |
| 有效性條件（2026-10-06） | 每條磁碟路徑 `fs_unexplained = fs_peak − max(dirs_peak, accounted)` ≤ 1 MiB，且 `P_path` ＞ 預算但 `max(dirs_peak, accounted)` ≤ 預算的模糊區也算無效；**確定的違反**（記憶體、`max(dirs_peak, accounted)` ＞ 預算）優先於有效性問題。只有 **invalid** 可以重跑；**第一個不是 invalid 的結果就是判定**，每一次嘗試（含 invalid 的）都記進 `issue.md`。報告 v2 只在沒有任何有效性問題時寫出（規格見 `sr-zone-scoring.md`） |
| ⑨-1 的 fail-fast | full 模式在量測趟之前寫 `<S>/precheck.json`（隨 S 複製到 `raw/`／`raw-failed/`）：`ok` → 跑量測趟；`threshold_exceeded`（確定的違反，⛔ 不得重跑）、`invalid`（可以重跑）或錯誤 → ⛔ 不跑量測趟、**額度⛔ 不消耗**，harness 結束碼 1、訊息寫明哪一種。`failure_summary.json` 的 `precheck` 欄位只是位置——判讀一律經 `precheck-verdict` |
| precheck 的判讀（offline） | `precheck-verdict --raw <raw 或 raw-failed> --repo <受信任的 repo> --expected-repo-head <開跑前記下的 HEAD>`：rc＝0 並印出 `ok`／`threshold_exceeded`／`invalid`；rc＝1 ＝ **無法判讀**（⛔ 不得當成可以重跑，交人工查明）。工作樹的版本只做驗錨與取出：錨點 ≠ `precheck.json` 的 `identity.repo_head`、快照 ≠ 錨點 commit 的內容 → 在執行任何程式之前拒絕；之後從錨點 commit 的 git object 取出受信任的 helper 執行重算（⛔ 不執行原始量測目錄裡的程式）。git 固定是 `/usr/bin/git`，子程序一律是最小化的環境——呼叫端的 `GIT_DIR`、PATH 上的其他 git 都⛔ 不影響判讀；`--repo` 必須是 repo 的根目錄。快照清單內有未 commit 變更的開發執行判讀不了（照實；`docs/` 等其他路徑的變更⛔ 不影響） |
| raw manifest（事後錨點） | `raw-manifest --raw <dir> --repo <受信任的 repo> --expected-repo-head <EXPECTED> --out <raw 之外的新路徑>` 印出 `sha256`、`file_count`、`dir_count`——把它們、錨點與它的來源、產生與檢查的完整指令記進 `issue.md` 並 commit；日後以 `--check-sha256 <記下的值>` 檢查（不符 → rc＝1、⛔ 不寫任何檔案）。`--out` 已存在（含 symlink）或落在 raw 之內 → 拒絕。⚠️ 它只能偵測**之後**的改動。⚠️ 只對**正式的** `raw/`、`raw-failed/` 產生（⛔ 不對 `.raw-failed.staging/`、保留的 S 或診斷副本）；2026-10-15 之前的 `raw/`、`raw-failed/` 帶著 `bin/docker` 這個 symlink，一律產不出 manifest |
| 作業規則（正式量測） | ⚠️ 2026-10-15 訂正（⑨-1 細部計畫 D7：原本只看 `*_CRON` 鍵，漏了固定註冊與預設啟用的工作）。**完整的批次清單**＝ live 容器的排程鍵（`docker inspect <live 容器> --format '{{range .Config.Env}}{{println .}}{{end}}' \| grep -E '^[A-Z_]+_(CRON\|ENABLED)='`，**只看排程鍵**、⛔ 不印其他環境變數）＋ `backend/internal/scheduler/scheduler.go` 的固定註冊。2026-10-14 的清單（台北時間）：平日 06:30 `stock_symbol_sync`（每日）與 `corporate_action_sync`（整輪上限 45 分鐘）、07:00 `delisting_reconcile`（每日）、08:50 `pre_market`、09:00～13:55 每 5 分鐘 `intraday`、15:00 `daily_close`（接著 `sr_zone_verify`）、16:00 `evaluation_universe_sync`（接著 `candle_gap_detection`）、17:00 `sr_analysis`、21:00 `chip_daily_sync`、22:00 `sr_analysis_chip`（2026-10-28 起 live 改成 22:00、23:00，見 `architecture.md`「晚間兩輪的時間」）；週末只有每日的 06:30、07:00。**整段執行**（⑨-1 約 3.5 小時、⑨-2 約 6～7 分鐘）⛔ 不重疊任何批次：**當天所有排程時間已過的批次**（⛔ 不只上一個——同時或更早啟動的也可能還在跑）都以 `/scheduler/status`（`http://<backend 容器 IP>:8080/api/v1/scheduler/status`，需要 JWT；或前端的排程狀態頁）確認當天那一筆**已是終態**（有整輪硬上限的才可以依上限推定），輸出記進本次紀錄，而且預計結束時距離下一個批次 ≥ 30 分鐘——⑨-1 因此以週末為首選、平日夜間只作條件式備選（⛔ 沒有 info log；`job_runs` 的保留期是程式常數 30 天（`jobRunRetentionDays`），live 部署的版本⛔ 未查證——2026-10-29 訂正原本的「只留數天」）。量測期間⛔ 不跑測試、⛔ 不 build image、⛔ 不做其他會寫根檔案系統的工作。⚠️ 這只降低無效與抵銷的機率，⛔ 不是保證 |
| 正式量測之間「只動文件」的定義（2026-10-27，⑨-2 的 P1 修正） | ⑨-1 之後到 ⑨-2、⑨-2 之後到 ⑩，repo 只允許改**文件**：`docs/` 與**根目錄**的 `CLAUDE.md`；其他任何路徑（含 `backend/`、`frontend/`、根目錄的其他檔案、子目錄裡同名的 `CLAUDE.md`）都算程式變更——量到的程式必須 ＝ 下一步要跑的程式。判定方式：`git diff --name-only <前一步的 repo_head> HEAD -- . ':(exclude)docs' ':(exclude)CLAUDE.md'` 為空，而且 `git diff` 本身成功（⑩ 的 precheck P1 即此寫法）。原本只允許 `docs/`，根目錄 `CLAUDE.md` 的修改會被誤擋 |
| 輸出 | `<work>/acceptance_report.json`（canonical）與 `.txt`、`<work>/raw/`（S 的複本，含 `harness/MANIFEST`；⛔ 不含 shim 的入口 `bin/docker`）；失敗時：三項清理（步驟的 group、收養的程序、容器）都成功才有 `<work>/raw-failed/`（同樣⛔ 不含 `bin/docker`；完整複製到 `.raw-failed.staging` 之後以 `mv -T` 原子發布）與 `failure_summary.json`（只跟著正式的 `raw-failed/`、原子發布）；任一清理失敗 → 只保留 S（診斷資料，⛔ 不救援、⛔ 不產 manifest）。rename 之後才被終止的 `raw-failed/` 仍是正式的原始量測（結束碼可能是 137／143，摘要可能缺失）。規則與 sizing 一節的「harness 的狀態」相同（共用 `scripts/lib/i074-stage2-measure.sh` 的 `on_failure`） |
| 耗時與空間 | stub 約 7 分鐘；`<work>` 約 600 MB（兩層複本 ＋ 兩條路徑的 run 目錄與 worktree）。只有 ⑦d 的開發驗證（stub）可以用完整個刪除。⚠️ **⑨-1 正式驗收的 `<work>` ⛔ 不刪**（`git show 20eacb2:docs/issue.md` 的 I-074「Stage 2 步驟 ⑨-1 細部計畫 v8」的 D5）：每一次嘗試都連同 `<NAME>.ctl/` 與 raw manifest 保存到 I-074 收斂——正式原始量測的錨（manifest 的 `sha256`）要能回頭對照（⚠️ `~/i074_stage2_acceptance/` 整個目錄已於 2026-10-29 I-074 收斂時依使用者確認刪除；錨仍記在 `sr-zone-scoring.md`「I-074 Stage 2 的容量驗收」，但原始量測已無法再以 `--check-sha256` 對照） |
| ⚠️ 量測期間 | ⛔ 不要動真正的 repo（每條路徑前後比對它的完整 inventory）；⛔ 不要在 `<work>` 裡建檔。量測的是 bootstrap 解析的那一個 commit（`repo_head`）：`--formal` 啟動時 HEAD 已在 bootstrap 之後移動 → 在建 work 目錄之前拒絕；之後 HEAD 再移動⛔ 不影響本次 |
| 環境 | 每一步都以 `env -i` ＋ supervisor 的 `clean_env()` ＋ 固定 PATH（`<S>/bin:/usr/bin:/bin`）經 `host-run` 執行；兩份 patch 的環境變數只給 replay 那一步（報告逐步驗，違反即 fail-closed） |
| 能力檢查（⑦d 增補） | 建 work 目錄之後、clone 之前：以真正的 docker、同一個 image 跑一次 wrapper（`python -c pass`），`rss.json` 必須是 cgroup v1 的 `total_rss`、`reaper=pid1`；不符、逾時（120 秒）、docker 失敗 → 中止（結束碼 1、⛔ 不 clone）。換到 cgroup v2 的 host 會在這一步停下，需另行裁決 |
| 逐步檢查與收養（⑦d 增補） | 每一步之後立刻 `check-step`（這一步的 host 紀錄與目前為止的 sidecar）與收養檢查；不符就中止，⛔ 不拖到最後的報告。harness 自己是 subreaper（bootstrap 以 python3 啟動器設定、啟動時以行為驗證）：步驟以任何方式結束留下的程序都被它收養，`on_failure` 以 `reap-adopted` 清掉；清不掉 → 保留 S、列出 PID（`<S>/leftover-pids.json`）。⚠️ 前提是 harness 自己沒有被 `kill -9` |
| 故障注入 | `I074_SIZING_FAULT=prepare`（work 目錄建好之後立刻中止）／`twins`／`copy`／`summary`／`bootstrap-*`；`--formal` 一律拒絕；⑦d 增補另加 `probe-timeout`（能力檢查的逾時縮成 2 秒）、`subreaper-stall`、`guard-noident`、`guard-badident`、`guard-pgleader`（guard 的各種情境）；有效性條件另加 `fs-noise`（success 窗口期間在 work 目錄的父目錄寫 2 MiB、窗口結束後刪除——量測必須被判成無效） |

⑩ 期間的 **observer**（⛔ 不是 ⑩ 的一部分、⛔ 不作為前置；結果只額外記錄）。⚠️ 2026-10-28 的 ⑩ 正式執行**由 wrapper 啟動與停止**
（⑩ 之前以背景啟動、記下 PID ＋ starttime；⑩ 結束之後 PID ＋ starttime 相符才送 TERM、最多等 120 秒、記下結束碼；它失敗或沒有結束都⛔ 不影響 ⑩
與 rc marker）——見「I-074 Stage 2 的正式執行程序」末段的「⑩ 的正式執行程序」①；觀測結果記在
`git show 20eacb2:docs/plans/i074-stage2-step10.md` 的「十四」。下面是單獨手動執行的用法：

```text id="i074_stage2_observe_usage_001"
# ⑩ 開始之前，在另一個終端機啟動；⑩ 結束之後按 Ctrl-C 停止
python3 python/scripts/i074_stage2_sizing.py observe --work-dir <⑩ 的 --work-dir> --out ~/i074_stage2_observe/<名稱>
```

| 項目 | 規則 |
|---|---|
| 唯讀 | ⛔ 不寫 `--work-dir`、⛔ 不寫任何 repo；docker 只用 `ps`、`inspect`；狀態在 `/dev/shm/i074-observe-<run id>/`，停止時才寫 `--out`（必須尚不存在、⛔ 不得在 repo 或 `--work-dir` 內） |
| `total_rss`（⑦d 增補） | 每個容器另記 cgroup v1 `memory.stat` 的 `total_rss` 取樣最大值（與 acceptance 的單向偵測器同一種量，下界）；讀不到 → `rss_unavailable_containers`、`observation_complete=false` |
| 量什麼 | 每 0.5 秒讀帶 `i074.stage2.run` 鍵的容器的 cgroup high-water mark（**下界**——最後一次讀取之後的尾段峰值可能漏記）；L0 與 `--work-dir` 的取樣（⛔ 不是 `P_B` 的量法） |
| 完整度 | 報告的 `observation_complete`、`replay_seen`、`missing_expected_containers`、`unavailable_containers`——⛔ 不完整的報告⛔ 不得當成完整觀測 |
| 守門 | 環境帶 `I074_STAGE2_*`／`SIZING_*`、或 PATH 上的 docker 是 label shim／sizing shim → 拒絕 |

### I-074 Stage 2 的測試落點（⑧ 稽核，2026-10-07）

I-074 Stage 2 的驗收 id（Stage 2 計畫書 v29「六、2」「六、9」與 ③ evidence contract「十」）分散在下面幾個落點；逐 id 的稽核表（歷史）在
`git show 20eacb2:docs/issue.md` 的 I-074「Stage 2 步驟 ⑧ 稽核結果」。這裡只列**穩定的類別與入口**（⛔ 不搬會隨改名漂移的方法清單）。
⚠️ 2026-10-30 T-077 刪除了 ⑦～⑩ 的執行工具與只測它們的測試（最後版本見 `c6c2481`）；下表只列刪除之後剩下的落點。

| 類別 | 落點 | 入口 |
|---|---|---|
| 反事實路徑的邏輯與順序（守門、終態、結束碼；`stub_replay`，⛔ 不經產品資料流） | `python/backtest/modular/sr_scoring/tests/test_replay_counterfactual.py` | pytest（`python/scripts/test.sh`） |
| 一般 Stage 2 路徑（⛔ 沒有 flag 時逐項不變） | `test_replay_bundle_stages.py`、`test_i074_mismatch.py` | pytest |
| 成功 archive、failed record、Stage 1 信任錨、全圖十六道、recovery、CLI matrix、驗證模式與 `--judge` 的 Python 段 | `test_replay_stage2_archive.py` | pytest |
| 環境見證（E1～E7、等價判定、envcheck 的串流與 sample） | `test_replay_envcheck.py`；row-level 原語在 `test_replay_row_primitives.py` | pytest |
| B／C 判讀規則 | `test_i074_stage2_verdict.py` | pytest |
| runner（`run-replay-offline.sh`）的反事實模式與 argv、canonical diff、`lib/replay-args.sh` 的語意鍵與錯誤處理、封存證據的固定值 | `scripts/test-replay-args.sh`（隔離的最小 repo ＋ fake docker；反事實 argv 那一段在真正 repo 以 dry-run） | `python/scripts/test.sh`（`IMAGE_REQUIRED=1`） |
| B／C 判讀器的 bootstrap（信任根、PATH、腳本 ＝ HEAD、`base_commit` 的暫存複本、拒絕判讀的各種情況） | `scripts/test-judge-i074-stage2.sh`（合成 repo ＋ sed 過兩行常數的正式腳本；⛔ 不需要 docker 與 image） | 同上 |
| 真實產品資料流的非空翻轉 | ⛔ 沒有替代：原本是 `scripts/smoke-replay-offline.sh` 的反事實段，已隨 T-077 移除（最後版本見 `c6c2481`）；pytest 用 `stub_replay`，dry-run 只驗 argv | — |

寫這一區的測試時：

* 斷言**性質**，⛔ 不能只靠結束碼、`pytest.raises(Exception)` 或不看訊息的 shell 守門——⑧ 稽核把這類斷言縮窄之後，抓到三組其實被
  別的守門擋下的測試（preflight 的 ay 被「⛔ 不是 canonical gzip」擋下；runner 的 x 被 run identity 的驗證擋下；n8 的「改掉複本的已追蹤檔」
  改的是 orchestrator 自己會執行的 helper，在檢查點之前就失敗），見 `git show 20eacb2:docs/issue.md` 的 I-074「Stage 2 步驟 ⑧ 稽核結果」。竄改的對象要選**⛔ 不會被執行**的檔案，才證明得了守門本身。
* host 測試起長存的子孫程序時，每支測試一個 cleanup token、帶在那些程序的 argv（長存的等待一律用 `_sleeper()` 這種帶 token 的
  Python sleeper，⛔ 不用不帶 token 的 `sleep 30`——它被收養之後就與 token 失去關聯），斷言之後以 `reap_token_processes()` 收掉並斷言
  ⛔ 沒有存活（它獨立於被測的產品函式；teardown 再收一次當保險）——產品的清理失效或測試中途失敗時才不會洩漏程序。
* ⛔ 不碰 `/run/lock`、⛔ 不建帶正式 label 的容器；shell 段落一律在隔離 repo 或合成 repo 裡跑。
* 注回缺陷的反向驗證與 smoke 在綁定 staged tree 的隔離 clone 裡做（⛔ 不在正式工作樹注回；也避開正式 repo 的 I-118 worktree 累積）。

### PostgreSQL／MySQL 的一致性快照要**手動**驗

python 測試容器不連 PG／MySQL，⛔ **文件與驗收報告一律不得宣稱 CI 已涵蓋這兩者的實機快照**。

| 範圍 | 方式 |
|---|---|
| 三個 driver 的**交易語句與順序**斷言 | 自動化（`python/tests/test_db_snapshot.py`） |
| SQLite 的**實際**唯讀強制、`rollback`、`query_only` 復原、concurrent-writer | 自動化 |
| PostgreSQL 的**實機**一致性快照 | **手動**（下方步驟） |
| MySQL／InnoDB 的**實機**一致性快照 | **手動**，⚠️ 另受 [`issue.md`](./issue.md) I-054 限制 |

**手動步驟（PostgreSQL）**：

1. 用 dev stack 起 postgres（⛔ 不要用 live／deploy 的 compose project）；
2. 灌入兩檔以上的 candles 與對應 chip／governance 列；
3. 跑 Stage 0，並用 **`SR_REPLAY_SNAPSHOT_PAUSE_SECONDS`** 把「candles 取完、chip 尚未取」
   變成一個構得到的時點——那正是同步工作 commit 進來會出事的縫：

   ```bash
   SR_REPLAY_SNAPSHOT_PAUSE_SECONDS=30 \
   scripts/run-evaluation.sh --as-of <d> --symbols 2330,2454 --emit-bundle /app/baselines
   ```

   ⚠️ 它**只是暫停**，不影響任何輸出，預設 0＝完全不生效；正式執行一律不設。
4. 在那 30 秒內由另一個 session `INSERT` ＋ `COMMIT` 一批新 candles；
5. 驗收：bundle 內的 candles／chip／governance **全部是 commit 前**的狀態，
   且快照結束後從外面查得到新資料（證明那次 commit 真的成功）；
6. 另驗快照內的寫入會被 `SET TRANSACTION READ ONLY` 直接擋下。

**MySQL** 的步驟相同，用 **`DB_DRIVER=mysql`** ＋ `DB_DSN=mysql+pymysql://…` 覆寫
（⛔ 腳本不得把 driver 寫死，否則這一步根本跑不起來），另加一步：先把 session 設成
`READ COMMITTED`，Stage 0 必須**主動切回** `REPEATABLE READ` 才開交易。
⚠️ MySQL 從未在任何環境部署過（I-054），這一路只有語句順序測試是自動化的。

### 腳本層測試

**兩層，職責不同**：

| 腳本 | 驗什麼 | 何時跑 |
|---|---|---|
| `scripts/test-replay-args.sh` | 參數所有權（含**縮寫**與**重複**）、TOCTOU、tooling patch hash、以及**實際組出來的 `docker run` argv**（stage↔版本、bundle／artifact 掛載、`--network none`、無 DB 環境變數） | `python/scripts/test.sh` 在 pytest **之前**自動跑（`SKIP_SHELL_TESTS=1` 可跳過） |
| `scripts/smoke-replay-offline.sh` | **真的**用官方腳本把 Stage 1／2 跑完一次（小型 fixture，秒級） | 預設不跑；`REPLAY_SMOKE=1 python/scripts/test.sh` 或直接執行 |
| `scripts/test-judge-i074-stage2.sh` | I-074 Stage 2 的 B／C 判讀器的 bootstrap（合成 repo ＋ sed 過兩行常數的正式腳本；⛔ 不需要 docker 與 image）。T-077 之前這一列是 `scripts/test-i074-stage2.sh`（⑩ 的入口、supervisor 等；已刪除，最後版本見 `c6c2481`） | 同 `test-replay-args.sh`（`SKIP_SHELL_TESTS=1` 可跳過） |

⚠️ **兩層都需要，少了任一層都有洞**：argv 斷言攔得住「Stage 1 跑成 before」「bundle 沒掛
進去」這類錯誤，但證明不了 CLI 在 worktree 裡啟動得起來、bundle 在容器內載入得了、
Stage 1／2 在無網路無 DB 下跑得完。smoke 補的正是這一段。

**Stage 0 的完整 argv 存成版控 fixture**（`python/scripts/fixtures/stage0_argv.json`，
⛔ 存的是**參數 token 序列**，不是需要 `eval` 的 shell 字串），shell 側斷言「腳本輸出 ==
fixture」、python 側用同一份 fixture 跑 CLI 衝突矩陣——兩側夾住同一份檔案才不會漂移。

⚠️ **smoke 的 tooling patch 同時驗到兩件事**：①目前**工作樹**（可能尚未 commit）能經由
patch 進到 worktree——離線腳本本來就是這樣支援「還沒進版控的 tooling 變更」；②Stage 1
需要的 `rr_decoupling_candidate` 是 I-074 Stage 0 才會補的欄位，smoke 用一段**明確標示為
smoke 專用**的 patch 補上它。⛔ 那一段永遠不會進版控的產品程式碼。

⛔ **同步工作樹到 scratch 一定要有刪除語意**（`rm -rf` 之後再複製，⛔ 不是疊上去）：
疊加會讓工作樹刪掉的檔案保留 HEAD 舊版，patch 表達不出那次刪除，smoke 就會跑在一份
**現實中不存在的程式碼組合**上並給出綠燈。smoke 因此另有一道**忠實度守門**：把 patch 套到
一份乾淨的 HEAD worktree，逐檔 hash 必須與 scratch 完全一致；⚠️ 檔案清單交給
`git ls-files --cached --others --exclude-standard` 決定——那正好是「patch 帶得走的東西」，
自己維護排除清單追不完 gitignore 的產物。

⛔ **`--before-ref`／`--bundle`／`--output-dir`／`--after-artifact`／`--cohort-manifest`
不接受重複**：腳本取**第一個**值去 checkout／掛載，argparse 取**最後一個**值寫進 artifact——
重複會讓「實際執行的版本」與「報告宣稱的版本」不同，正好破壞這一整套要保護的版本身分。

#### 四條讓失敗變得「查不出來」的寫法（2026-09-16 調查所得）

I-074 的 comparator 掛載斷言曾在完整 `python/scripts/test.sh` 裡失敗、單獨重跑又全過。
⚠️ **那次的根因至今未證實**（當時輸出沒保存），下面四條是**調查過程中發現並修掉的**
寫法問題——⛔ 不要把它們當成那次失敗的已證實成因，但它們本身都會讓失敗難以追查。

**一、前置步驟的 rc ⛔ 不可不檢查，stderr ⛔ 不可丟掉。**
測試在跑被測腳本前若有 `setup` 性質的指令（這裡是建立 run identity），寫成
`cmd >/dev/null 2>&1` 而不看 rc，那它一失敗就會讓下游冒出一串**指不到原因**的斷言失敗。
正確寫法是把 stderr 收進變數、檢查 rc、失敗時明說**後續失敗都源自這裡**。

**二、⛔ 不可用裸的 `$(cd "$(dirname "$p")" && pwd)/$(basename "$p")` 轉絕對路徑。**
`cd` 失敗時 command substitution 只是回空字串，於是算出 `/run_identity.json` 這種
**看起來完全合法**的絕對路徑，一路傳進 `-v` 掛載與容器 argv，錯誤訊息指不到真正的原因。
反向驗證確認過：舊寫法下 `--d` 指向不存在的目錄，腳本**回 0 且照樣印出 docker 指令**。
改用 `scripts/lib/replay-args.sh` 的 `replay_args_abs_path <path> <label>`，目錄不存在時硬失敗：

```bash id="abs_path_001"
D_ABS="$(replay_args_abs_path "$D" --d)"
ID_ABS="$(replay_args_abs_path "$IDENTITY" "run identity")"
```

**三、`replay_args_abs_path()` ⛔ 只保證「父目錄存在」，⛔ 不保證「檔案存在」。**
它**刻意**不做 `-f`：evidence root 這類輸出路徑本來就允許尚未存在。因此**必要的輸入檔
要由各 caller 在進 Docker 前自己 `-f` 驗**（`compare-replay-crossday.sh` 的 `--d`／`--d1`、
`finalize-evidence.sh` 的九份 `--source`）。⛔ 漏驗的後果不是「早點報錯」而已：
`docker -v` 對不存在的來源會**自己建成目錄**，於是錯誤延後到容器內才爆，訊息也變成
「不是檔案」這種指不到原因的樣子。

**四、⛔ 不可用 `大量輸出 | grep -q`——`pipefail` 下那是競爭條件。**
`grep -q` 一找到就退出，`printf`／`cat` 若還沒寫完就收到 **SIGPIPE**，
於是 `set -o pipefail` 讓整個 pipeline 回非零——⚠️ **即使字串明明匹配成功**。
輸出愈大愈容易撞上，表現出來就是「偶爾失敗、重跑又過」。

```bash id="pipefail_grep_race_001"
# ⛔ 錯：I-074 的 identity mount 斷言就是這樣非決定性失敗兩次的
if printf '%s\n' "$OUT" | grep -qx -- "$target"; then
# ✓ 對：here-string ⛔ 不經 pipe
if grep -qx -- "$target" <<< "$OUT"; then
```

⚠️ **實測**（`scripts/test-doc-refs.sh`）：pipe 版 20 次失敗 **4 次**，
here-string 版 **0 次**。⚠️ 診斷用的 `grep -A1`／`grep -v`／`tail` 風險低——
它們**會讀完輸入**，⛔ 不像 `grep -q` 會提早退出。

**五、斷言失敗時⛔ 要印出可比對的證據。**
偶發失敗只有一次現場。斷言只寫「不相符」而不印**預期值與實際值**，那一次就白費了，
於是只剩「重跑一次看看」——⛔ 那不是收斂，是把問題留到下次。


### I-129 的離線影響量測工具

逐列比較兩趟 Stage 1 的 after artifact（例如改前 vs 改後的決策程式），判斷差異能不能歸因、行為是否符合預期。
判準（成交規則、分組、結構不變式、最低有效樣本）在 `sr-zone-scoring.md`「I-129 離線影響量測的判準」；量測欄位在同檔「I-129 的量測欄位」，量測結果在「進場許可的 RR 判斷看 execution gate」。

* 入口：`scripts/compare-i129-replay.sh`（在 python image 裡跑 `python/scripts/compare-i129-replay.py`；邏輯在
  `backtest/modular/sr_scoring/i129_measurement.py`）。`--network none`、輸入唯讀掛載、記憶體經 mem-guard 下修；兩份 artifact 用串流讀，
  ⛔ 不整份載入（I-117）。⛔ 不覆寫既有報告。
* 兩種模式：
  * `--mode probe`（預設）：量「setup 不合格最多試單」的設計——成交與停損、目標的模擬，對照組 P、新放行組 G_new 的績效判準；
    判定 `PASS`（0）、`EVIDENCE_INSUFFICIENT`／`SAFETY_FAILED`（3）。
  * `--mode fallback`：驗收「setup 不合格一律等待確認」——零放行、setup 合格的列行為不變、結構阻擋保留；⛔ 不判績效，通過是 `FALLBACK_ACCEPTED`（0）。
    報告的 `metrics` 仍附既有試單組（P）的參考指標，⛔ 不是驗收判準。
  * 兩種模式共同：輸入不一致或欄位檢查不過 → `UNATTRIBUTABLE`（5）；結構不變式不成立 → `INVARIANT_VIOLATION`（4）。
* 輸入身分的檢查：envelope 與 provenance（`stage1` 規則）、兩趟同一個 image 與套件環境、兩趟都是空 patch、`base_commit` 分別等於
  `--a-commit`／`--b-commit`（40 字元完整 OID）、兩邊的 key 集合都等於 bundle 推導出的完整候選母體、結果標籤跨版本相同且對得上 bundle 的 candles。
* 跑法：先依序跑兩趟 Stage 1（同一個 `REPLAY_IMAGE_ID`、⛔ 不帶 `TOOLING_PATCH`、⛔ 不並行，每趟約 3 小時；`--before-ref` 兩趟都傳改前的
  完整 OID——I-115），再比較：

  ```bash
  scripts/compare-i129-replay.sh --mode fallback \
    --bundle "$PWD/python/baselines/<bundle_id>" \
    --a <改前的 after_artifact.json> --b <改後的 after_artifact.json> \
    --a-commit <改前的完整 OID> --b-commit <改後的完整 OID> \
    --output <報告路徑>
  ```

  ⚠️ 指令要分行貼上、確認最後一行有貼到——2026-11-05 曾經漏掉 `--output`，腳本只印出用法就結束。
* 釘住的 image 被別的 build 搶走 tag 之後就變成 dangling，兩趟之間⛔ 不要 `docker image prune`；image 不在本機時，兩趟都要在新的 image 上重跑。

---

## Docker 驗收流程

從 repo root 執行。

### 1. 用測試腳本跑建置與測試

| Runtime | 腳本 | 預設行為 |
|---------|------|----------|
| Backend (Go) | `backend/scripts/test.sh [packages...]` | `go vet` → `go test` → `go build`（全部套件為 `./...`） |
| Python | `python/scripts/test.sh [pytest 參數/路徑]` | 用 `python/Dockerfile` 建測試 image，跑 `pytest backtest/ tests/` |
| Frontend (Svelte) | `frontend/scripts/test.sh [--install]` | `svelte-check`（型別）→ `vitest run`（單元）→ `vite build`，任一失敗即中止 |

```bash
backend/scripts/test.sh                          # 全部 Go 套件
backend/scripts/test.sh ./internal/market/...    # 只驗單一套件
TEST_FLAGS="-count=1 -v" backend/scripts/test.sh ./internal/market/...

python/scripts/test.sh                                   # backtest/ 與 tests/
python/scripts/test.sh backtest/modular/sr_scoring/tests # 指定目錄
python/scripts/test.sh -k event_engine backtest/         # 直接帶 pytest 參數

# 預設 skip、明確要求才跑的測試（例如成本量測）：用 PY_ENV 把 gate 變數送進 container。
PY_ENV="SR_EXCURSION_BENCH=1" python/scripts/test.sh -s \
  backtest/modular/sr_scoring/tests/test_excursion_cost.py

frontend/scripts/test.sh            # 沿用現有 node_modules
frontend/scripts/test.sh --install  # 先 npm ci（node_modules 不存在時會自動加上）

# 開發迭代：只跑指定測試檔（略過 svelte-check 與 build）。驗收仍要跑不帶此變數的完整三步。
VITEST_ARGS="src/routes/SRZones.test.ts" frontend/scripts/test.sh
```

三支腳本共同保證：

- container 產出的檔案在主機上是執行者所有（⛔ 不會是 root 或 subuid）。container 以哪個 uid 執行由
  `scripts/lib/docker-user.sh` 依 Docker 的模式決定，三支 `test.sh` 與 `scripts/` 底下用 container 寫檔的腳本都用它（I-133）：
  - **rootful**：帶 `--user "$(id -u):$(id -g)"`，container 的 uid 就是主機的 uid。
  - **rootless**（`docker info` 的 `SecurityOptions` 有 `name=rootless`；新主機 srv2141876 是這種）：⛔ 不帶 `--user`。
    rootless 的 container 在 user namespace 裡，**container 的 uid 0 對應主機的執行者**，其他 uid 對應 `/etc/subuid` 的範圍；
    帶 `--user 1001:1001` 反而會變成主機上的 subuid（例如 166536），寫不進執行者擁有、權限 755 的 cache 與掛載目錄
    （2026-11-13 的 `mkdir /gocache/00: permission denied`）。container 的 root 對主機來說就是執行者，權限沒有變大。
  - `docker info` 失敗或逾時（`DOCKER_INFO_TIMEOUT_SEC`，預設 10 秒）時照 rootful 處理（原本的行為）；`DOCKER_USER_MODE=user|none` 可以強制，只給除錯用。
  - ⚠️ `docker_user_args`（會問 `docker info`）要放在參數檢查與 selftest 提前結束**之後**、緊接著啟動 container 的那一段之前；
    排在前面的話，只驗參數的路徑也會去問 daemon，daemon 沒回應就卡住（I-133 的 review）。`scripts/test-docker-user.sh` 會檢查位置。
  - ⛔ 新腳本不要直接寫 `--user "$(id -u):$(id -g)"`：`scripts/test-docker-user.sh`（`python/scripts/test.sh` 會先跑它）會擋。
  - cache 目錄（`~/.cache/stock_trading/gocache`、`gomodcache`）是執行者所有、`755`。換到 rootless 主機之前用 `--user` 跑過的話，
    cache 裡會留下 subuid 擁有的檔案：用一次不連網路的 container 對這兩個目錄 `chown -R 0:0`（rootless 下就是改回執行者），
    ⛔ 不要用 `chmod 777` 繞過。
- Go build 產物寫到 container 內 `/tmp`、pytest 關閉 `__pycache__` 與 `.pytest_cache`，
  不在 repo 留下編譯／測試殘渣。
- build / module / npm 快取放在 repo 外的 `~/.cache/stock_trading/`（可用 `CACHE_DIR=` 覆寫），
  跨次重用且不會被誤加進版控。

資源限制（預設值，可用環境變數覆寫）：

| 項目 | Backend | Python | Frontend |
|------|---------|--------|----------|
| `MEM`（記憶體上限） | `700m` | `700m` | `440m`（每步一個 container） |
| `MEMSWAP` | 同 `MEM` | 同 `MEM` | 同 `MEM` |
| `CPUS` | `1` | `1` | `1` |
| `--pids-limit` | 200 | 200 | 200 |
| image 覆寫 | `GO_IMAGE` | `PY_IMAGE` | `NODE_IMAGE` |

**程式註解裡的 I-133**：I-133 在 2026-11-19 收斂。`scripts/lib/docker-user.sh`、三支 `test.sh` 與用它的腳本裡的「（I-133）」是**由來標記**，規格以本節的「三支腳本共同保證」為準。
I-133 的內容是：rootless Docker 下帶 `--user` 會寫不進 cache，改成依 Docker 的模式決定要不要帶 `--user`。

### `MEM` 是上限，不是預留——不可高於 host 可用量

三支腳本都在 `docker run` 前呼叫 `scripts/lib/mem-guard.sh` 的 `mem_guard_clamp`，把 `MEM`
壓進 host 當下真的供得起的範圍：上限 = `/proc/meminfo` 的 **`MemAvailable`**（不是 `MemTotal`）
減 `MEM_RESERVE_MB`（預設 150）。超過就印警告並自動下修。

**為什麼要有這道護欄**：`--memory` 是 cgroup 的上限，不是向 host 預留記憶體。設得比
`MemAvailable` 高時，container 根本撞不到自己的限制，會先耗盡 host 實體記憶體 + swap，
於是由 **host 層級的 OOM killer** 出手，砍掉 badness 分數最高的行程——在這台機器上就是
**呼叫測試的工作階段本身**（claude CLI，RSS 隨對話成長到 400~500MB）。2026-08-03 與
2026-08-05 各發生一次；2026-08-05 那次的 container 還活過呼叫端並自己跑完（測試全綠，log
留在 scratchpad），死的是呼叫測試的人——**被 kill 後先去撈 log，不要反射性重跑**。

所以遇到記憶體不足時，**要降的是實際用量，不是把 `MEM` 調大**。調大只是把「container 撞
自己的 cgroup 上限」（可回收、錯誤訊息讀得到、工作階段活著）換成「host 砍掉呼叫端」
（整個工作階段連同未回報的結果一起消失）。

### container 上限的**總和**也要顧——本機同時只留一組 stack

> **現況（2026-12-14）**：2026-11 搬到新主機（約 8GB）之後，live 跑在部署帳號（`app`）自己的 docker、dev 跑在 dev 帳號的 **rootless docker**，是兩個不同的 daemon（2026-12-14 查證：root 的 `/var/lib/docker` 只有 216K，live 的 image、build 快取與 volume 都在 `/home` 底下）：
> dev 帳號的 `docker ps`／`docker compose` 看不到也碰不到 live（2026-12-14 確認：live 在跑時 dev 的 `docker ps` 沒有任何 live 的 container）。
> 所以 live 與 dev 可以同時常駐；重的作業仍排在避開 live 批次的時段（見「誰跑、什麼時候跑」），開工前先看 `MemAvailable`。
> 下面是 2GiB 舊主機、dev 與 live 共用同一個 docker 時的事故與規則，留作歷史；停 live、復原 live 的注意事項（`deploy.sh` 是權威來源、⛔ 不 dump 整份 env、排程會整段不執行）仍然適用，由專人操作。

同一個失效模式不只來自測試腳本的 `--memory`，也來自**常駐 compose stack 的 `mem_limit`
總和**。每個 stack 都設 `0.5` CPU / `512m` / `768m`，看似安全，但那是**每個 container 各自的
上限**，不是總量保證：10 個 container 加起來就是 ~5 GB 的授權額度，而 host 只有 2 GiB。

2026-08-05 16:22 實際發生過：live project `stock_trading`
被拉起來後，全機共 10 個 container ＋ claude ~400 MB ＋ codex ~137 MB ＋ dockerd ~314 MB，
**沒有任何 container 撞到自己的 512m 上限**（全部 `OOMKilled=false`），是 host 先耗盡，
於是 claude 被砍，接著 `docker-proxy` × 8 與 `dockerd` 也被砍，所有 container 一起停掉。

規則：

- **本機同時只允許一組 stack 常駐**（2GiB 舊主機時的規則；新主機見本節開頭的現況）。開工前先 `docker ps --format '{{.Names}}'` 看一眼，
  多餘的先 `compose down`（不帶 `-v`）。
- ⛔ **停 live 之前先確認它是怎麼起來的，並確認你有能力把它原樣拉回來。**
  live 的 `stock_trading` project **不是**由 repo 的 `docker-compose.yml` 部署的，而是
  `/opt/stacks/scripts/stock_trading/`（`compose.yml` ＋ `deploy.sh`，`--project-directory`
  指向 `/opt/stacks/deploy/...` 的另一份 clone）。開關與金鑰都在那裡的 `deploy.sh`／`compose.yml`。

  **危險的地方是 project 名稱相同**：在 repo 目錄下跑
  `docker compose -f docker-compose.yml down` **會成功停掉 live**（compose 以 project 名稱比對；舊主機、同一個 docker 時。新主機上 dev 帳號的 compose 連到 rootless daemon，碰不到 live），
  於是很容易誤以為 repo 的 compose 就是 live 的來源。**但用 repo 的 compose 拉回來時**，
  `CANDLE_GAP_DETECTION_ENABLED` / `SR_ANALYSIS_ENABLED` / `EVALUATION_UNIVERSE_ENABLED`
  會全部落回 `${VAR:-false}` 的預設、`FINMIND_API_KEY` 會是空字串——
  **服務照樣起得來，什麼都不會報錯**，只是生產排程被靜默關掉、抓取全部失敗。
  2026-08-28 做日 K 缺漏偵測驗收時踩到（原記於 `todo.md` T-067，已收斂；停機時尚未發現，是準備復原才察覺）。

  規則：**復原一律走 `/opt/stacks/scripts/stock_trading/deploy.sh`**（那份設定才是開關與金鑰的
  權威來源），不要用 repo 的 compose 拉 live。

  ⛔ **不要 dump 整份 container env 當備份。** `docker inspect --format '{{range .Config.Env}}…'`
  會把 `AUTH_JWT_SECRET`、`FINMIND_API_KEY`、`FUGLE_API_KEY` 一起印出來，落進終端機
  scrollback、log 或暫存檔就是外洩。**金鑰不需要備份**——它們在受控的 deploy 設定裡，
  復原時由那份設定帶入。

  要核對的話，**只查明確列名的非敏感開關**，例如：

  ```bash
  docker inspect stock_trading-backend-1 --format '{{range .Config.Env}}{{println .}}{{end}}' \
    | grep -E '^(CANDLE_GAP_DETECTION_ENABLED|SR_ANALYSIS_ENABLED|EVALUATION_UNIVERSE_ENABLED|YAHOO_ENABLED)='
  ```

  停機前跑一次、復原後再跑一次比對即可。**金鑰只確認「有沒有設定」，不要印出內容。**
- **停 live 會讓那段時間的排程整段不執行**（沒有補跑機制）。動手前先看今晚還有哪些
  cron：`daily_close` 15:00、`evaluation_universe_sync` 19:30、`sr_analysis` 20:30、`chip_sync` 22:00、
  `sr_analysis` chip 輪 23:00（見 `architecture.md`「平日收盤後批次的時間」）、`sr_evaluation` 22:30（live 停用）。
  以 live 容器的排程鍵為準（只看 `*_CRON`／`*_ENABLED`，⛔ 不印其他環境變數）。
  挑窗口時把復原時間也算進去。
- **不要在本機把 live/deploy project 拉起來**——驗收一律用 `docker-compose.dev.yml` 的
  dev project（CLAUDE.md 規定）。
- 開跑前 `free -m` 的 `available` 低於 ~800 MB 就先清場再說，不要硬上。
- **每個 stack 的 compose 都要有 `cpus` / `mem_limit` / `memswap_limit`。** 沒有上限的
  container 不受總和約束，會直接侵蝕 `MemAvailable`。gitea 曾是唯一沒設的一個
  （實測佔 154 MB），常駐時 available 只剩 398MB，mem-guard 直接擋下 SR evaluation、
  連 10 檔都跑不起來。2026-08-18 確認已補上 `0.5` CPU / `512m` / `768m`，與其他 stack 一致。
- **dev stack 只在驗收時開，驗完就 `down`**（⛔ 不帶 `-v`）。dev 常駐約 145 MiB，跑測試、build 或 `RACE=1`
  時這些都是會被搶走的量。

**`mem_limit` 做得到與做不到的事**（2026-11-02 T-078 的結論；T-078 已收斂）：它是單一 container 的**硬上限**，
用量撞到它時由那個 container 的 cgroup 處理（在 container 裡挑行程砍），所以確實能限制單一 container、
**降低**整機 OOM 的風險（[Docker 官方說明](https://docs.docker.com/engine/containers/resource_constraints/)）。
但它⛔ 不保證整機的總量夠用（上面那次就是大家都還沒撞到自己的上限、整機先見底），也⛔ 不涵蓋
BuildKit 的 build 步驟與 host 上的程序（Claude、dockerd、codex）。目前的數值⛔ 沒有調整：live 的上限屬於
live 的設定；要調得先量每個服務的峰值（設太低會讓正常的峰值被砍）；而最大的兩個風險來源（build 與
Claude）本來就⛔ 不受它控制，改由下面的犧牲順序與「重的步驟與 Claude session」處理。

### OOM 的犧牲順序：測試 container 1000、dev 500，Claude 與 live 維持 0

host 記憶體真的見底時，OOM killer 挑 `oom_score` 最高的行程。Claude 的 `oom_score_adj` 是 0、
`oom_score` 約 127（2026-11-02 盤點時全機最高），所以第一順位就是它。調高可以重來的東西的
`oom_score_adj`，讓 kernel 先砍它們：

| 對象 | 值 | 設定方式 |
|---|---|---|
| 三支 `scripts/test.sh` 的測試 container | 1000 | `scripts/lib/mem-guard.sh` 的 `mem_guard_oom_arg` 回傳 `--oom-score-adj=<值>`，三支腳本在 mem-guard 之後、任何 docker 指令之前取得它，加進 `docker run` |
| `docker-compose.dev.yml` 的每個服務（含 profile 的 python-worker） | 500 | 共用的資源限制 anchor 裡的 `oom_score_adj` |
| Claude、live 的 container | 0 | ⛔ 不動（live 的 compose 與 `deploy.sh` 不在 repo 的範圍） |

`TEST_OOM_SCORE_ADJ` 可以覆寫測試 container 的值：預設 1000；**設成空字串就不帶這個參數**
（萬一 docker 拒絕它，三支測試會全部起不來，這個開關讓人⛔ 不必改程式就能先繞過）；只收 0～1000 的
整數（前導零會去掉），其他值在任何 docker 指令之前就中止；負值⛔ 不收（那是反過來保護測試 container）。
它與 `MEM_FORCE` 無關。

2026-11-02 實測：這台 Virtuozzo 的 docker 接受 `--oom-score-adj`；dev 的四個 container 與一個測試 container
起來之後，`docker inspect` 的 `HostConfig.OomScoreAdj` 與實際行程的 `/proc/<State.Pid>/oom_score_adj`
都是預期的 500 與 1000。

⚠️ 兩個限制：

* **BuildKit 的 build 步驟設不到**這個值（例如 python `test.sh` 的 `docker build`、`smoke-dev.sh` 的 image build），
  build 仍要靠「依序 build」與「重的步驟⛔ 不跟長 session 疊在一起」。
* **OOM 真的發生時，kernel 是否照它挑對象⛔ 沒有實測**，而且⛔ 不能安全地實測（逼出 OOM 會波及 live）——
  只驗得到「值有沒有套上去」。

範圍只有三支 `scripts/test.sh`：其他會起測試 container 的腳本（migration 測試、replay 系列、
`scripts/test-redis-emission.sh`、python `test.sh` 內部呼叫的 `scripts/test-replay-args.sh`）⛔ 沒有加。

只記錄、由使用者決定的事：`RACE=1` 那段時間要不要暫停其他常駐程序（fin-api、codex，都是使用者的其他工作）；
長期容量的選項——升級主機的 RAM、把 dev／測試搬到別台、或用 GitHub Actions 跑 race（runner 記憶體充足，
但要 push 到 GitHub、新增 workflow，屬於對外的動作）。

⛔ 不在這台改 kernel 參數、⛔ 不加 swap：host 是 OpenVZ／Virtuozzo 容器（ploop 磁碟、kernel 4.19），
swap 512 MB 是虛擬的（`/proc/swaps` 顯示 `/dev/null`），`overcommit_memory=1`、`swappiness=10`。
推測容器裡改不了這些——2026-11-02 盤點時⛔ 沒有實測，也⛔ 沒有去試。

### frontend 三步的記憶體實測（2026-08-06）

`frontend/scripts/test.sh` 的三步裡 **svelte-check 是瓶頸，而且它的用量幾乎壓不下去**。
2026-08-06 逐項量測的結果：

| 嘗試 | 結果 |
|---|---|
| `--max-old-space-size` 180 / 200 / 215 | 全部 OOM |
| `--max-old-space-size` 230 | 通過 → **下限抓 225MB heap** |
| `tsconfig.json` 加 `skipLibCheck: true` | tsc program 由 130.5MB 降到 100.8MB（−23%）、check 時間 9.60s→2.15s（快 4.5×）。**但 svelte-check 的下限幾乎沒降**——svelte 的 language service 才是大宗，不是那 881 個 `.d.ts` |
| `--diagnostic-sources js,svelte`（去掉 css） | heap 200MB 仍 OOM，無效 |
| `--max-semi-space-size=2` | 有沒有它都一樣，無效 |

換算成前置條件：**heap 225 → `MEM` ≥ 330m → host `MemAvailable` ≥ 約 480MB**
（heap = MEM − 100，MEM 再被 mem-guard 減去 150MB 的 reserve）。這台平常在 450~510MB
之間浮動，**正好卡在門檻上**，所以同一份程式碼可能這次過、下次 OOM——不是 flaky，是記憶體。

腳本已在 svelte-check 前加一道警告：clamp 後的 heap 低於 `SVELTE_CHECK_MIN_HEAP_MB`（225）
時明講「很可能 OOM，要解的是釋放 host 記憶體」。**只警告不中止**，因為下限是區間值、
邊界上仍可能過。只想跑單元測試時用 `VITEST_ARGS=...` 略過這一步。

`skipLibCheck` 雖然不解 OOM，仍值得留著：省 30MB 的 margin 與 4.5 倍的 check 速度。
代價是不再檢查函式庫 `.d.ts` 內部的型別錯誤（例如兩個套件的 global 型別互相衝突）；
自己的程式碼對照函式庫型別的檢查完全不受影響，這也是 Vite / Svelte 官方 template 的預設。

### 事後判讀 OOM：這台的 `dmesg -T` 時間不可信

調查被 kill 的原因時，`dmesg -T` 的**絕對時間會錯**（此沙箱 kernel 單調時鐘與 wallclock 有
數十小時偏移，2026-08-05 實測 ~44.8 小時，會把當天的事件標成兩天前）。正確做法：

- 只用 `dmesg` 的**相對間隔**，再拿 `docker inspect -f '{{.State.StartedAt}} {{.State.FinishedAt}}'`
  （docker 用自己的 wallclock，可信）對齊到真實時間。
- 決定性驗證：`dmesg` 最後一行的 veth 名稱若等於 `ip -o link` 目前唯一存在的 veth，
  該行就是最近一次 container 啟動的時點。
- kernel ring buffer 只留約 60 行 / 1.7 小時，查不到不等於沒發生。

護欄開關（環境變數）：

| 變數 | 預設 | 作用 |
|------|------|------|
| `MEM_RESERVE_MB` | `150` | 保留給呼叫端**執行期間再成長**的量。`MemAvailable` 已扣掉各行程當下的 RSS，不需在此重複涵蓋；設太大會讓上限低到無法執行 |
| `MEM_MIN_MB` | `256` | 下修後低於此值直接中止，並提示先關掉常駐 container |
| `MEM_STRICT` | `0` | 設 `1` 時不下修，直接中止（想明確發現設定錯誤時用） |
| `MEM_FORCE` | `0` | 設 `1` 時完全略過護欄 |
| `TEST_OOM_SCORE_ADJ` | `1000` | 測試 container 的 `--oom-score-adj`；空字串＝不帶；只收 0～1000（見上方「OOM 的犧牲順序」） |

`MEMSWAP`（`--memory-swap`）預設等於 `MEM`，即**關掉 container 的 swap**。這台 host 的 512MB
swap 常態 100% 用滿，放任 container 換頁只會拖垮整台機器，不如讓它乾脆撞 cgroup 上限。

Go 另外固定 `GOMAXPROCS=1` + `GOFLAGS=-p=1`：本機只有 2GiB RAM，平行編譯會 OOM，
必須序列編譯；記憶體上限也因此不能沿用其他 runtime 的 512m。再加上 `GOGC=off` +
`GOMEMLIMIT`（腳本的 `GO_MEMLIMIT`，預設 `250MiB`，可經環境變數上調）：序列化只限制
**併發數**，不限制單一 go 子行程的 heap，container 的 `--memory` 也擋不住 host 層級的
OOM killer。沒有這兩項時，`modernc.org/sqlite/lib`（C 轉譯的巨大 generated package）的
vet／compile 會出現 `vet: signal: killed`，`set -e` 讓整條 vet → test → build 直接中止。
這些只影響編譯過程，不影響測試結果與產出的執行檔。

⚠️ **Claude 在跑時，這兩項也不夠**（2026-11-03 實測）：mem-guard 只給得到 450～560m，`go test` 開跑前**自己做的那輪 vet**
（`go vet` 的子集，同樣會分析 `modernc.org/sqlite/lib`）仍會被砍。症狀是開頭一行
`modernc.org/sqlite/lib: …/vet: signal: killed`，接著每個套件照樣印 `ok`，最後卻是一行**單獨的 `FAIL`**、rc＝1、build ⛔ 沒有跑——
**⛔ 不是測試失敗，是 go test 的內建 vet 記憶體不夠**。它是 fail-closed（rc＝1），⛔ 不會在 vet 沒跑完時回 0。

* **確認方法**：同一組套件加 `TEST_FLAGS=-vet=off` 重跑。那行與單獨的 `FAIL` 都消失、rc＝0，就是這個情況
  （實測：`MEM=450m` 對 `./internal/joberr/...`，不加是 rc＝1、加了是 rc＝0）。前面的 `go vet` 步驟跑的是完整的 vet，
  go test 的內建 vet 是它的子集。
* ⚠️ **`go vet` 步驟自己被砍時的結束碼⛔ 沒有實測**（這次它對 sqlite 的分析結果有快取，⛔ 沒有被砍）。要完整的結果，
  結束 Claude、讓 `MEM` 回到 700m 再跑一次。讓腳本預設關掉這輪多餘的 vet 列在 `todo.md` T-079。

Frontend 注意事項：`vite.config.ts` 的 `outDir` 是 `backend/internal/ui/dist`
（Go embed 使用、且有進版控），所以腳本掛載的是 **repo root** 而非 `frontend/`。
跑完 `git status` 出現 dist 差異屬正常，要不要保留該次產物由當次工作決定。

Frontend 顏色語意（`tailwind.config.js`）：`rise: #e74c3c`（**紅**）、`fall: #2ecc71`（**綠**），
名稱來自台股「漲紅跌綠」。**關鍵陷阱：`fall` 是綠色**，不要因為「fall 聽起來像壞事」就拿去標
錯誤或危險操作，那會把警示顯示成安全色。用法分三類：

| 情境 | 用什麼 | 例子 |
|------|--------|------|
| 行情語意 | `text-rise` / `text-fall` | 漲跌、損益、買賣超、停損價、最大回撤 |
| 錯誤／失敗訊息文字 | `text-rise`（紅） | job error、觸發失敗、載入失敗 |
| UI 狀態徽章與動作按鈕 | tailwind 色票 `text-red-400` / `text-green-400` 等 | 刪除／取消／停用按鈕、status chip |

第二類沿用 `text-rise` 是既有慣例（`SRZones.svelte`、`Scheduler.svelte` 的載入錯誤本來就這樣）；
第三類用色票是因為按鈕本來就與行情無關，且同組按鈕的另一分支已經是
`border-green-600/40 text-green-400`，用色票才對稱。

這個坑實際發生過兩次（2026-08-05 修正）：`Scheduler.svelte` 整檔把 job 錯誤與失敗數標成綠色
（同檔的載入錯誤卻是紅色，自相矛盾）；`Users.svelte` / `Backtest.svelte` / `Analysis.svelte`
的停用／取消／刪除按鈕也是綠色，其中 `Users.svelte` 的切換按鈕**兩個狀態都是綠色**，使用者
完全分不出哪邊是危險操作。已在 `Scheduler.test.ts` / `SRZones.test.ts` / `Users.test.ts` /
`Backtest.test.ts` / `Analysis.test.ts` 加上 class 斷言鎖住——**只斷言文字內容的測試抓不到這種錯**。

Frontend 測試框架（三層）：

- **型別**：`svelte-check`（含 `.svelte` 內 TS），對應 `npm run check`。`tsconfig.json` 的
  `strict: true` 從此被真正執行；`src/vite-env.d.ts` 補上 `vite/client` 型別讓 `import.meta.env`
  可用。
- **單元 / 元件**：`vitest` + `@testing-library/svelte`（v4，對應 Svelte 4）+ `jsdom`，對應
  `npm run test:unit`。測試檔為 `src/**/*.test.ts`；純邏輯（`lib/utils`、`lib/stores`、`lib/api`）
  與元件渲染（`.svelte`）皆可測。目前為框架＋種子測試，覆蓋逐步補齊。
- **設定分離**：測試用獨立的 `vitest.config.ts`（不帶 `vite.config.ts` 的 build `outDir` /
  `emptyOutDir` / manualChunks，避免跑測試誤動 dist 產物）；`resolve.conditions=['browser']` 讓
  Svelte 元件能在 jsdom 掛載；`vitest-setup.ts` 載入 jest-dom matcher 並手動 `afterEach(cleanup)`。
- **記憶體**：2GiB host 下 vitest 以 `pool: 'forks'` + `singleFork` 限制併發（比照 Go
  `GOMAXPROCS=1`、Python `-p=1`）。腳本另外把三步**拆成三個獨立 container** 依序執行
  （`npm run check` → `npm run test:unit` → `npm run build`）：每步跑完就退出、記憶體立刻
  歸還 host，峰值變成三者的 **max 而非 sum**，哪一步爆掉也一眼可辨。再加
  `NODE_OPTIONS=--max-old-space-size`（腳本的 `NODE_HEAP_MB`，預設 320）——node 的預設
  old-space 由可用記憶體推導，不明確指定就會一路漲到接近 cgroup 上限才認真 GC，這是把實際
  用量壓下來的主要槓桿。2026-08-05 實測三步峰值（`memory.max_usage_in_bytes`，含可回收的
  page cache）：svelte-check 376MB、vitest 359MB、vite build 370MB；`MEM` 預設 440m，被護欄
  下修到 365m 時三步仍全過（緊縮時 kernel 直接回收 page cache，不會 OOM）。
  **下限**：`svelte-check` 的 node heap 低於約 200MB 會直接 `JavaScript heap out of memory`
  （實測 198m 失敗、231m 通過）。host 吃緊到 `MEM` 被下修至 300m 以下時就會踩到，這時不是
  改 code，是等記憶體回來或調 `MEM_RESERVE_MB`。失敗發生在 container 內，呼叫端不受影響。
  **不要因為想給測試更多空間而調高 `MEM`**，理由見上面的「`MEM` 是上限，不是預留」。
- **版本相容**：Svelte 4 需 `svelte-check@^3`（v4 需 Svelte 5）與 `@testing-library/svelte@^4`
  （v5 的 `svelteTesting` vite plugin 需 Svelte 5，本專案不適用，故手動設定 browser condition
  與 cleanup）。

Backend image build 的記憶體約束：`backend/Dockerfile` 的 builder stage 固定
`GOFLAGS=-p=1`、`GOMAXPROCS=1`、`GOGC=off`、`GOMEMLIMIT=250MiB`。這台 host 只有 2GiB RAM
（實際可用約 700MB），沒有這些設定時 `redis/go-redis`、`modernc.org/libc` 的 compile 會被
OOM killer 砍掉（`signal: killed`）；實測光是序列化還不夠，`GOMEMLIMIT=500MiB` 仍失敗，
壓到 250MiB 才能在冷 cache 下編完（約 3 分鐘）。這些只影響編譯過程，不影響產出的執行檔。

### 重的步驟與 Claude session：⛔ 不讓 Claude 跟它們搶記憶體

Claude 的 session 本身佔 280～400 MB（隨對話成長），`oom_score` 又是全機最高。2026-11-02 上午，
dev image build（Dockerfile 的 node stage `npm ci` ＋ Go 編譯）期間 Claude 被 OOM kill，背景的 build 照樣跑完；
同一天下午在 Claude ⛔ 沒在跑時實跑 `scripts/smoke-dev.sh`，backend 的 `go build ./cmd/server`（181 秒）
仍把 MemAvailable 壓到 242 MB——Claude 在跑時，這一步會壓到接近 0。之前的實例：08-03、08-05、08-18、09-07、09-14。

1. **重的步驟⛔ 不跟長 session 疊在一起**：image build（`scripts/smoke-dev.sh` ⛔ 不帶 `NO_BUILD`）、`RACE=1`、
   `backend/scripts/test.sh ./...` 之前二選一——交給使用者在 Claude 結束後執行，或先把進度寫進計畫書／scratchpad
   再開新的 session 執行。
2. **一律落地**：重的步驟的**輸出與結束碼都寫進檔案**、放背景執行，⛔ 不靠前景的長等待拿結果。
   ⛔ 不要只寫 `> log 2>&1; echo $?`——那只把結束碼印到終端機（Claude 被砍時跟著消失），整段的結束碼也變成
   `echo` 的 0（2026-11-02 驗證：命令以 7 失敗、⛔ 沒有輸出時，log 是空的、整段回 0）。要寫成：

   ```bash
   D=$(mktemp -d "<scratchpad 或交接目錄>/run.XXXXXX")   # 每輪一個新目錄
   ( if backend/scripts/test.sh ./internal/scheduler/... > "$D/test.log" 2>&1; then rc=0; else rc=$?; fi
     echo "rc=$rc" > "$D/test.rc"; exit "$rc" ) &
   pid=$!
   # …之後要等它時（外層開了 set -e 也⛔ 不會被 errexit 中止）：
   if wait "$pid"; then rc=0; else rc=$?; fi
   ```

   * 命令要放在 `if` 的條件裡：子 shell 會繼承 `set -e`，寫成「命令; rc=$?」時，命令一失敗子 shell 就退出、
     `test.rc` 來不及寫。`else` 裡的 `$?` 就是命令本身的結束碼。外層的 `wait` 同理。
   * **每輪一個新目錄**：沿用固定目錄時，這一輪若在寫入之前就被砍，前一輪留下的 `rc=0` 會冒充本輪的結果。
     一定要沿用固定目錄，就在啟動前先刪掉舊的 `test.rc`。
   * 在新目錄裡，`test.rc` ⛔ 不存在就代表還沒跑完（或在寫入之前就被砍）；`wait` 拿到的是原命令的結束碼。

   2026-11-02 在 bash、zsh 各驗一次：舊寫法在 `set -e` 底下命令回 7 時⛔ 沒有寫出 `test.rc`，固定目錄被 KILL（137）時讀到前一輪的 `rc=0`；
   上面的寫法在有、沒有 `set -e` 時都寫出 `rc=7`，外層 `if wait` 拿到 7 且⛔ 沒有中止，被 KILL 時新目錄裡⛔ 沒有 `test.rc`。
3. **被砍之後的接手程序**：先看留下的 log（scratchpad 或交接目錄）、`docker ps`、
   `docker compose -f docker-compose.dev.yml ps`，確認背景的工作還在跑還是已經跑完，⛔ 不直接重跑——
   重跑會在同樣的記憶體壓力下再被砍一次，也可能和還在跑的那份撞在一起（同上方「`MEM` 是上限」的
   「被 kill 後先去撈 log」）。2026-11-02 就是靠前一個 session 留下的 log 接回來的。
4. **長任務分段**：一個 session 只做一個階段（例如「review 修正」與「`RACE=1`」分兩個 session），
   transcript 小，RSS 就小。

#### 交給使用者執行的腳本怎麼寫

2026-11-02 的 `RACE=1` 補跑與 smoke 實跑（T-078，已收斂）都是 Claude 寫好腳本、使用者在 Claude 結束後執行；
交接腳本經多輪 review 累積出下面的規則：

* 放在 repo 外的日期目錄（例如 `~/.cache/stock_trading/smoke-logs/<日期>/`），使用者只執行一行；各步的輸出、
  rc 與摘要寫進同目錄的 `summary.txt`，最後印出每一步的判讀標準。⛔ 不改 repo 的任何檔案。
* 前置檢查任一項⛔ 不成立就中止：⛔ 沒有 `claude` 程序（`pgrep -x claude`）、需要的 image 在本機、
  dev stack 的狀態符合預期。
* **操作目標固定在 dev**：開頭清掉所有 `COMPOSE_*` 環境變數；compose 一律明確帶
  `-p stock_trading_dev -f <repo>/docker-compose.dev.yml`；呼叫 `scripts/smoke-dev.sh` 時明確給 `COMPOSE_FILE`；
  用 `docker compose -f <dev compose> config --no-interpolate` 確認解析出的 project 名稱（⛔ 不代入環境變數的值）；
  `DOCKER_HOST`、`DOCKER_CONTEXT` 有設定就中止。⚠️ `COMPOSE_PROJECT_NAME` 優先於 compose 檔的 `name:`，
  設了它，`down --remove-orphans` 就會打到別的 project（2026-11-02 以 `config --no-interpolate` 驗證）。
* **查詢失敗⛔ 不等於「沒有」**：每個 `docker ps`／`inspect` 都檢查結束碼；執行前失敗就中止，之後失敗標「查詢失敗」、
  最後 rc 非 0。`State.Pid` 是 0 代表 container 存在但還沒有行程（剛建立、重啟中），既⛔ 不是查詢失敗、也⛔ 不是通過。
* **要對到「這一次」的 container**：用 `--cidfile`（或唯一的 label、名稱），⛔ 不用 image 篩選——同 image 的別的
  container 會被誤認，甚至在這次根本沒起來時顯示通過。被呼叫的腳本把 `docker run` 參數寫死時，只在那個子行程的
  PATH 最前面放一個轉接用的 `docker`，只加 `--cidfile`、其他參數原樣轉交。docker 是**先建立 container、寫 cidfile，
  之後才啟動**，所以 cidfile 出現之後要等到啟動（`State.Pid` ⛔ 不是 0）才讀值。
* **等待一律有上限**：背景的子程序用 `timeout -k <寬限> <上限>` 啟動（它自成 process group，逾時或收到 TERM 時
  轉給整個子程序）；輪詢有期限；逾時先記錄失敗，再有上限地終止、回收子程序，並清掉這次留下的 container
  （只對 cidfile 讀到、驗過格式的 ID）。
* **⛔ 不印環境變數**：要驗 override 有沒有進 container，只數那一個鍵。非 dev 的 container 只記名稱、ID、啟動時間、
  重啟次數；前後相同只代表**沒有重建或重啟**，⛔ 不代表沒有發生 OOM、也⛔ 不代表批次沒受影響。
* 寫好之後先用假的 `docker` 空跑正常路徑與每一條失敗路徑；每個修正都附對照組——修正前的版本要能重現問題。

### 2. 啟動 dev stack 做 smoke test

`docker-compose.dev.yml` 已對 dev stack 服務套用同樣的資源限制：
每個 container 預設最多 `0.5` CPU、`512m` 實體記憶體、`768m` memory+swap、`200` 個
process/thread。

```bash
scripts/smoke-dev.sh
```

**dev 的 port 只綁 `127.0.0.1`**（2026-11-03 起）：在 host 上照常用 `localhost:18080` 等；從自己的電腦看 dev，開一條 SSH tunnel（⚠️ 在這台的 Docker 版本上，只綁本機⛔ 不是硬界線，見上方「Docker 環境區隔」的已知限制）：

```bash
# 在自己的電腦上執行；這個連線開著時，瀏覽器開 http://localhost:18080 就是 dev
ssh -N -L 18080:127.0.0.1:18080 -L 18001:127.0.0.1:18001 <帳號>@<host>
# 要從自己的電腦連 dev 的 postgres／Redis，再加：-L 15432:127.0.0.1:15432 -L 16379:127.0.0.1:16379
```

常用的話寫進自己電腦的 `~/.ssh/config`，之後 `ssh -N <別名>` 就好：

```
Host stock-dev
  HostName <host>
  User <帳號>
  LocalForward 18080 127.0.0.1:18080
  LocalForward 18001 127.0.0.1:18001
```

**dev 的 Redis 要求密碼**：預設 `dev-redis-only`（dev 專用、寫在 compose 裡，⛔ 不是 secret），可用 `DEV_REDIS_PASSWORD` 覆寫；
dev backend 用同一個變數。container 裡的 `redis-cli` 會自動認證：`docker exec stock_trading_dev-redis-1 redis-cli ping`。
寫法與 live 的 Redis 相同（經 entrypoint 以 redis 執行），見上方「live 的 Redis：獨立 stack、密碼與 port」。

腳本流程是 **先停 → 依序 build → 再啟動**：build 之前會對 dev project 執行
`compose down --remove-orphans`（**不帶 `-v`，named volume 保留**）。原因是這台 host 只有
2GiB RAM，實測冷 cache build 的低點只剩 74 MiB available（Go compile 峰值 RSS 約 420 MiB），
而上一輪留著的 dev stack 約占 145 MiB（postgres 26＋redis 9＋backend 9＋python-server 99），
不先停就會在 build 階段被 OOM killer 砍掉。確定記憶體充裕時可用 `SKIP_DOWN=1` 略過這一步。
build 是**一次一個**（`compose build backend` 之後才 `compose build python-server`）：compose 預設會並行
build，兩個 image 的峰值會疊在一起。

只改環境變數、只要部分服務、或要疊驗收用的設定時（2026-11-02 由 T-078 加入，已收斂）：

| 變數 | 作用 |
|---|---|
| `NO_BUILD=1` | image 已經是現行程式碼、只改環境變數時用：**只跳過 down 與 build**，依賴的啟動照下面 `SERVICES` 的規則（⛔ 不因為跳過 build 就省掉）。`up` 一律加 `--no-build`，image 不存在就直接失敗——⛔ 不讓 compose 在 `up` 時自己補 build。image 新不新的判斷見上方 as-of 階梯一節的「不要為了這件事重建 image」 |
| `SERVICES` | 只起需要的服務：`backend`、`python-server`，空白或逗號分隔，預設兩個都起（行為與以前相同）。只選一個時，先 `up -d --wait --wait-timeout $WAIT_SECONDS` 把它的依賴起到 healthy（backend：postgres、redis；python-server：postgres；dev 已經 down 時也會把它們起來，已經在跑時立刻返回），確認之後才 `up -d --no-deps` 起選了的服務；也只 build、只做健康檢查與診斷選了的服務。其他值（含 `python-worker`、`postgres`）在任何 docker 指令之前就中止 |
| `OVERRIDE=<檔案>` | 多帶一個 `-f`，讓只為驗收用的設定留在 repo 外（例如 scratchpad）。相對路徑以**呼叫時的目錄**解析（腳本會 `cd` 到 repo 根目錄）；只收一個檔；檔案不存在就中止。檔裡的相對路徑照 compose 的規則，以第一個 `-f`（repo 根目錄）為基準 |

```bash
NO_BUILD=1 SERVICES=backend OVERRIDE=/path/to/override.yml scripts/smoke-dev.sh
```

* **只選 backend 的限制**：backend 的 `/health` ⛔ 不需要 python-server，但需要 python 的工作（例如 SR 分析）會失敗——
  只適合驗⛔ 不需要 python 的路徑；腳本會印一行提醒。
* **`COMPOSE_PROJECT_NAME` 有設定（含空字串）就中止**：compose 讓它優先於 compose 檔的 `name:`，`down --remove-orphans`
  就會打到別的 project；設了它通常代表這個 shell 正在操作別的 project，所以中止而⛔ 不默默清掉。
* **排程的驗收：cron 只在 backend 啟動時讀**（`Scheduler.Start` 註冊；改設定⛔ 不會影響正在跑的 backend），
  所以改 cron 一定要重建 backend，而且時刻要在**重建之前一刻**才推算：
  1. 先讓 image 是現行程式碼——需要 build 就先跑完一次 `scripts/smoke-dev.sh`（⛔ 不在這一步之前算時刻）。
  2. 算「現在＋幾分鐘」（留給重建的時間；cron 以**台北時間**解讀，`cron.WithLocation(timeutil.TaipeiTZ)`），
     寫進 override 檔，例如 `STOCK_SYMBOLS_CRON: "37 15 * * *"`；工作本身的開關也要開（見上方「在 dev stack 上驗排程類功能」的巢狀開關）。
  3. `NO_BUILD=1 SERVICES=backend OVERRIDE=<override 檔> scripts/smoke-dev.sh`：幾秒內重建 backend，⛔ 不 build。
  4. 確認註冊結果：註冊成功⛔ 沒有逐筆的 log，失敗才記 `<job> cron register failed`——所以看啟動 log **有 `scheduler started`、
     ⛔ 沒有 `register failed`**，再只 grep container 裡那一個鍵確認值有進去（⛔ 不印其他環境變數）。最後的證明是時間到時
     `job_runs` 出現一筆 cron 觸發的紀錄；`/scheduler/status` 只在⛔ 沒有任何執行紀錄時才用 `disabled` 表示沒註冊，
     有舊紀錄的 job 從這裡看不出註冊與否。

  2026-11-02（I-123～I-126 的 dev 實測）：第一次在 build 之前把 cron 算成「+4 分鐘」，build 花了約 7 分鐘，啟動時已經錯過、
  當天⛔ 不會觸發；第二次改成只重建 backend（當時直接用 compose 的 `--no-build --no-deps`，現在就是第 3 步）、
  cron 設在重建之後 2 分鐘，才驗到。
* **依序 build 的實測與已知限制**（2026-11-02，Claude ⛔ 沒在跑）：整段的低點 242 MB，落在 backend 的
  `go build ./cmd/server`（181 秒）；`npm ci`、`go mod download` 與 python 的 `pip install` 都命中 cache，
  python-server 1 秒就 build 完，所以「並行 build 時兩個峰值會不會疊加」**還沒量到**。python 的依賴改變
  （`pip install` ⛔ 不命中 cache）時再量一次：build 期間每 2 秒記一次 MemAvailable，對照兩個 build 的起訖。
* **Dockerfile 的前端 stage ⛔ 不改用 repo 裡的 dist**（省掉 build 時的 `npm ci`；2026-11-02 決定不做）：
  那會改到 live 的 image 建置，屬於另一件高影響異動；而且上面的實測低點落在 `go build`，前端的 `npm run build`
  那 16 秒的低點是 592 MB，⛔ 不是瓶頸。

**python-worker 的驗收：`scripts/smoke-dev-worker.sh`**（T-083）。`smoke-dev.sh` ⛔ 不起 python-worker（它在 compose 的 `worker` profile、
有自己的 build 與 image `stock_trading_dev-python-worker`），所以另外一支，⛔ 不改 `smoke-dev.sh`：

```bash
scripts/smoke-dev-worker.sh
EXPECT_FREEZE_MD5=39c5d9d45667ea4d872b9e746ac99600 scripts/smoke-dev-worker.sh   # 另外驗 pip check 與套件清單
```

* 流程：開始前已經有 python-worker 的 container 就停下、⛔ 不動它 → postgres 起到 healthy → dev DB 的 `backtest_jobs` 有 `pending` 就停下
  （worker 一起來就會執行它們）→ build（`NO_BUILD=1` 略過）→ 選用的 `pip check`／md5（不連網路、⛔ 不啟動 worker 程式）→ `up -d --no-deps` →
  container 的 image 要是本次的 → 等 log 出現 `poll #N`（`POLLS`，預設 3；上限 `WAIT_SECONDS`，預設 90 秒），期間一直是 running、`RestartCount` 0 →
  log 有 `worker started`、⛔ 沒有 `Traceback` 與 `poll #… error`。
* **只操作 dev project**：compose 檔固定是 `docker-compose.dev.yml`（⛔ 不接受覆寫），而且在任何會改變狀態的指令之前，先確認解析出來的
  project 是 `stock_trading_dev`，不是就停下；`COMPOSE_PROJECT_NAME` 有設定（含空字串）也停下（同 `smoke-dev.sh`）。
* **每個 docker 指令都有上限**（coreutils `timeout`）：單次 `CALL_TIMEOUT`（預設 30 秒）、build `BUILD_TIMEOUT`（預設 1200 秒）；等待 `poll #N`
  期間單次查詢的上限再被剩餘時間截短。逾時先送 SIGTERM，`KILL_AFTER`（預設 5 秒）後還沒結束就送 SIGKILL（`timeout -k`）：
  docker／plugin 忽略 SIGTERM 時也停得下來。所以 docker 卡住時，等待會在 `WAIT_SECONDS`＋`KILL_AFTER`（＋約 1 秒）內結束，
  收尾在 `CLEANUP_TIMEOUT`＋`KILL_AFTER` 內結束。
* **image 只認 `stock_trading_dev-python-worker`**：`config --images python-worker` 會連 depends_on 的 postgres 一起列，順序不固定，
  ⛔ 不能取第一行。
* **收尾**：從啟動那一步起，成功、失敗、逾時、Ctrl+C 都會停止並移除**本次建立的** python-worker，並確認它真的不在了；⛔ 不動 postgres 等其他服務。
  整段收尾共用 `CLEANUP_TIMEOUT`（預設 60 秒）。**移除失敗、逾時或移除後仍查得到 → 結束碼 1**（⛔ 不能回報成功卻留下一個還在輪詢的 worker）。
* 結束碼：0 通過、1 驗收失敗或收尾失敗、2 參數或前置條件不對（⛔ 沒有啟動 worker）。
* 測試：`scripts/test-smoke-dev-worker.sh`（假 docker；`python/scripts/test.sh` 會先跑它）。

**回測認領與持久化的驗收：`scripts/smoke-dev-backtest-claim.sh`**（I-134；規格見 `database-schema.md` 的 `backtest_jobs`）。

```bash
scripts/smoke-dev.sh                       # 先起 dev stack（backend 會套用 migration）
scripts/smoke-dev-backtest-claim.sh        # 五個情境全跑
SCENARIOS=race,lost-response NO_BUILD=1 scripts/smoke-dev-backtest-claim.sh
```

* **範圍**：直接用 psql 寫入測試任務、直接呼叫 python-server 的 `POST /backtest`（`127.0.0.1:18001`），⛔ 不經過 backend。驗的是 python 的認領與
  持久化；backend 的條件式取消、HTTP 觸發的 log 由 Go 測試負責。⚠️ 完整的 backend 提交流程這支⛔ 沒有驗。
* **情境**：
  * `race`：一次寫入 5 筆 `pending`，等 worker 的 log 出現撈到這一批，才並行送出 5 個 `POST`。**通過要有證據**：至少一筆的 log 裡 worker 與 server
    都有認領紀錄（`claim ok` 與 `claim lost`／409），⛔ 不靠時序推論；每一筆只有一個 `claim ok`、`execution_owner` 是那一方、結果 1 列、明細沒有重複。
  * `server-restart`／`worker-restart`：用 DB 鎖把任務卡在「已認領、結果已寫入、還沒提交」，`kill -s KILL` 被測服務再起回 → 被砍的那筆是
    `failed`／`interrupted_on_restart`、結果與明細都回滾；另一種服務的任務⛔ 不受影響、放鎖後 `done`。
  * `lost-response`：worker 先暫停；不讀回應的 socket client（主機上的 `python3 -I`）送出 `POST`，同步點之後用 `SO_LINGER` 0 直接 RST；
    恢復 worker、等三輪 → worker ⛔ 沒有接手，放鎖後由 server 完成。⛔ 不用 `curl`（它可能早就讀到 202）。
  * `schema`：臨時 DB（`i134smoke_<時間>`，只有回測三張表、拿掉 077 的 `execution_owner` 與 078 的 `data_coverage`）＋臨時 python-server
    （`compose run`、⛔ 不發布 port）→ 等 schema → 只補回 077、再等兩輪探測，⛔ 不能就緒（I-137）→ 補回 078 之後才繼續啟動。
    只驗「兩個欄位都出現後才能繼續啟動」，migration 本身由 migration 測試驗。
* **持鎖與同步點**：背景的 psql（`application_name` 帶本輪前綴）`LOCK TABLE backtest_trades IN SHARE MODE`。鎖**明細表**而不是結果表：`finish_job`
  先寫結果、再寫明細，被擋住時結果已在同一個交易裡，砍掉程序後才驗得到「結果也一起回滾」。同步點是被測服務的連線（用 container IP 比對
  `client_addr`）的 `pg_blocking_pids()` 含本輪持鎖的 PID、而且已持有 `backtest_results` 的鎖——⛔ 只看 `wait_event_type='Lock'` 不算。
  ⚠️ 被鎖擋住的 backend ⛔ 不會自己發現 client 已經被砍，所以砍掉服務之後，腳本會結束「來自那個 IP、被本輪鎖擋住」的 backend 再往下。
* **測試資料隔離**：job_id 一律是 `i134smoke_<執行時間>_<情境>_<序號>`；SQL 用 `starts_with(job_id, :'prefix')`（psql 變數）做字面比對，
  ⛔ 不用 `LIKE`（`_` 是萬用字元）。開始前 dev DB 有任何 `pending`／`running`、或有之前留下的 `i134smoke_` 任務就停下（結束碼 2、⛔ 不改任何東西）。
* **收尾**（成功、失敗、逾時、Ctrl+C 都一樣，依序）：本次前綴的 `pending` 改成 `failed` → 停掉 python 兩個服務（暫停中的先 `unpause`）→
  **確認已停止**（container 不在執行、⛔ 不是 paused；結束並確認沒有來自它們的 DB 連線）→ 結束 socket client 與持鎖連線（⛔ 不論確認結果）→
  確認通過才刪本次的資料 → 臨時 server 確認停止才刪臨時 DB → 確認通過才依開始時的紀錄恢復服務（worker 原本在跑就起回來；原本存在但停止就
  維持停止、⛔ 不移除；原本不存在才移除本次建立的）。確認沒有通過就⛔ 不刪資料、⛔ 不恢復服務，印出前綴與手動清理的 SQL、結束碼 1。
* **上限**：每個 docker／psql／curl 呼叫都是 `timeout -k`；build、持鎖連線、每個等待迴圈的上限都再被總剩餘時間（`TOTAL_TIMEOUT`）截短。
  收尾另有自己的截止時間（`CLEANUP_TIMEOUT`，⛔ 不受總時間限制）。每個呼叫可用的秒數是「截止時間的剩餘秒數扣掉 `KILL_AFTER`」（SIGTERM 之後
  還要等 `KILL_AFTER` 才 SIGKILL）；用完就⛔ 不再執行、印出「時限用完，未執行：…」並回傳失敗——⛔ 不能每個呼叫再補一點時間（review 2026-11-18：
  原本耗盡後每次給 1 秒，`CLEANUP_TIMEOUT=1` 實際花了 10 秒）。
* **臨時 server 用事先決定的名稱**（`i134smoke_<時間>_schema`）移除與確認；`run` 之後取不到 ID、或確認不了已經不在，就⛔ 不刪臨時 DB。
* **`trades` 情境的覆蓋範圍**（I-137）：任務完成後，結果的 `data_coverage` 的範圍內根數要**等於** DB 裡這段台北日期的日 K 根數
  （⛔ 被截斷就會少），首尾日期要在請求的範圍內。要驗「比 1000 根長的範圍沒有被截掉」，把範圍拉長：
  `SCENARIOS=trades SMOKE_STRATEGY=breakout_v1 SMOKE_START=2015-01-01 SMOKE_END=2025-12-31 scripts/smoke-dev-backtest-claim.sh`。
  開始前也確認 dev DB 已套用 078（`backtest_results.data_coverage`），沒有就結束碼 2。
* **`trades` 情境**（I-135；⛔ 不在預設裡）：`SCENARIOS=trades SMOKE_STRATEGY=breakout_v1 scripts/smoke-dev-backtest-claim.sh`。寫入一筆、`POST`、
  等到結束 → `done`；明細筆數等於結果的 `total_trades` 且至少 1 筆；每一筆的股數與進出場價都是正數、符合帶方向的精度界線
  （`database-schema.md` 的 `backtest_trades`）、時間換成台北是 `00:00:00`，必要欄位⛔ 不能是 NULL 或 NaN。收尾跟其他情境同一套。只接受 `breakout_v1`（界線是照 backtrader 路徑的欄位定義訂的）。
  明細查詢是 `backend/internal/database/testdata/backtest_trades_check.sql`，跟 `scripts/test-postgres-migrations.sh` 會跑的
  `TestPostgresMigrationsBacktestTradesCheck` 共用同一份（腳本用 `PREPARE`／`EXECUTE`、Go 綁參數；⛔ 不在腳本裡另寫一份）。
  它把好的條件 AND 起來再用 `IS NOT TRUE` 判壞：NULL 參與比較得到 UNKNOWN，直接寫壞的條件會讓那一列被濾掉、判成通過。
  * **費用核對**（I-136）：每一筆的 `commission` 跟 config 原始費率算出的模擬費用比——多單 `size × (entry_price × c + exit_price × (c + t))`、
    空單 `size × (entry_price × (c + t) + exit_price × c)`，差⛔ 不能超過 `0.005 × size × (2c + t) + 0.005`（兩個價格與 `commission` 各自的四捨五入）。
  * 費率 `c`、`t` 從 python-server container 裡 `config` 載入的 `COMMISSION_RATE`、`TAX_RATE` 讀，⛔ 不讀 `TWCommission` 的參數（被測的對象，
    換算錯了會兩邊一起錯）。讀兩次：開始前讀一次（讀不到或不是有限的非負數 → 結束碼 2、⛔ 沒有改任何東西）；config 是 build 時複製進
    image 的，換上本次的 image 之後、寫入任務之前再讀一次，用它當預期值（讀不到 → 結束碼 1、照常收尾）。
  * 查詢是 `backend/internal/database/testdata/backtest_trades_fee_check.sql`（`$1`＝job_id、`$2`＝前綴、`$3`／`$4`＝費率），跟
    `TestPostgresMigrationsBacktestTradesFeeCheck` 共用同一份，寫法同上。
  * **在 live 唯讀核對一筆任務**（2026-11-19 I-136 上版後首次使用）：兩份查詢也能對 live 的一筆 backtrader 任務執行。做法跟腳本一樣，用 `PREPARE`／`EXECUTE`
    經 `psql -v` 綁值，連線帶 `default_transaction_read_only=on`；`$1` 和 `$2` 都帶 job_id（`starts_with` 必然成立，篩選等於 `job_id =`）。
    要另外查同一條件下的明細筆數，確認「0 筆不符」不是因為沒有列。
    * **適用範圍**：費用查詢的費率取 python-server container 裡 config 的值，所以只適用於**用目前部署的版本新跑的任務**
      （任務在這個 container 啟動之後建立）。費率換版之後，舊任務是照當時的費率正確算的，用現在的費率會被判成不符。
    * 核對歷史任務時，`$3`／`$4` 要帶任務執行當時的費率，從當時部署的 commit 的 `python/config.yaml` 取。
      I-136 新舊界線（`database-schema.md` 的 `backtest_trades`）之前的 backtrader 任務⛔ 不適用費用查詢：那時的費用模型本身是錯的。
    ⚠️ SQL 檔要從 build checkout 讀（`deploy.sh` 的 `PROJECT_DIR`）：scripts 目錄⛔ 不是 git checkout。
* **dev 的測試資料**：預設 2330、2024-01-01～2025-12-31、`breakout_swing_atr_v1`（會產生交易；重啟與回應遺失的同步點需要至少一筆交易）。
  dev DB 原本沒有任何日 K，2026-11-18 從舊機的最終 dump（`~/old_vps_archive/20261112/db/final/stock_trading.dump`，SHA-256 `1d9495fd…`）
  **只匯入 2330 的日 K**（4,930 筆，2006-10-18～2026-11-11；使用者同意）：`pg_restore --data-only -t candles -f -` 經 pipe 過濾
  `symbol=2330`、`timeframe=1d`、拿掉 `id` 欄之後直接 `COPY` 進 dev，⛔ 沒有寫中間檔、⛔ 沒有匯入其他表（users、持倉、交易紀錄都⛔ 不進一般的
  dev volume，見「在 dev 查 live 的真實資料：作業專用 volume」）。`breakout_v1` 在 I-135 之前有交易就會失敗；預設的驗收策略維持 `breakout_swing_atr_v1`，`breakout_v1` 用在 `trades` 情境。
* 結束碼：0 全部通過、1 驗收失敗或收尾失敗、2 參數或前置條件不對（⛔ 沒有改任何東西）。
* 測試：`scripts/test-smoke-dev-backtest-claim.sh`（假 docker／curl／python3；`python/scripts/test.sh` 會先跑它）。

可用環境變數覆寫等待時間、log 行數或 health URL：

```bash
WAIT_SECONDS=120 LOG_TAIL=200 scripts/smoke-dev.sh
BACKEND_URL=http://localhost:18080/health PYTHON_URL=http://localhost:18001/health scripts/smoke-dev.sh
```

**gin 預設跑 release**（`cmd/server/main.go`，只在 `GIN_MODE` 沒設時套用）。要看啟動時的
路由表就暫時開 debug——兩份 compose 都有 `GIN_MODE: ${GIN_MODE:-}` 的 passthrough：

```bash
GIN_MODE=debug scripts/smoke-dev.sh
docker logs stock_trading_dev-backend-1 2>&1 | grep GIN-debug   # release 下是 0 行
```

debug 模式會多印 76 行 `[GIN-debug]`（完整路由表 ＋ handler 符號名），而且 **panic 時
`recovery` 會把整包 request header 寫進 log**（gin 只把 `Authorization` 遮成 `*`，
Cookie 與自訂 header 照樣落地），所以只在需要時暫時開。**切 release 不是效能考量**：
gin v1.10 的 `IsDebugging()` 分支沒有一個在 per-request 熱路徑上，唯一會逐次付出成本的
`HTMLDebug` renderer 只在 `LoadHTMLGlob`/`LoadHTMLFiles` 才用得到，而前端是 `//go:embed`
的靜態 dist。

需要手動查看狀態或 log 時：

```bash
docker compose -f docker-compose.dev.yml ps
docker compose -f docker-compose.dev.yml logs --tail=200 backend
docker compose -f docker-compose.dev.yml logs --tail=200 python-server
```

dev stack 也會把 app runtime log 寫到 repo root 的 `logs/dev/`，避免 container 重新建立後只剩
Docker stdout 可查：

| 服務 | 持久化路徑 |
|------|------------|
| backend | `logs/dev/backend/` |
| python-server | `logs/dev/python-server/` |
| python-worker | `logs/dev/python-worker/` |

backend 會寫每日檔案 `backend-YYYY-MM-DD.log`；Python 服務會寫目前檔案
`python-server.log` / `python-worker.log`，並在每日輪替後保留日期後綴檔案。app log 時間一律使用
UTC ISO 8601，保留天數由 `LOG_RETENTION_DAYS` 控制，預設 14 天。

停止 dev stack：

```bash
docker compose -f docker-compose.dev.yml down
```

清空 dev 驗收資料：

```bash
docker compose -f docker-compose.dev.yml down -v
```

## 開發完成標準

完成程式修改後，至少要做：

- 受影響 runtime 的測試腳本（`backend|python|frontend/scripts/test.sh`）。
- 若有 migration、API、跨服務整合、排程或 Python/Go 互動，跑 `scripts/smoke-dev.sh` 做 dev stack smoke test。
- 若改到 `migrations/mysql/`，另外跑 `scripts/test-mysql-migrations.sh`。
- 若有前端畫面變更，跑 frontend Docker build，並在 dev stack 或本地 dev server 驗證畫面。
- 若因環境、網路或外部 token 無法執行某項驗證，最後回報要明確寫出未執行項目與原因。

宣告完成或移除 issue/todo 項目前，逐項走過下方「結案確認清單（Definition of Done）」。

## 結案確認清單（Definition of Done）

「開發完成標準」是最低要求，這份清單是**宣告任務完成前（或把 issue/todo 項目移除前）逐項確認的
操作版**。每一條都對應本專案實際踩過的結案缺陷，別跳過。整份走完再說「完成」。

### A. 測試驗證

- [ ] 受影響 runtime 的 `scripts/test.sh` 全綠，且用 `-count=1`（或等效）跑過一次，不靠 cache 假綠。
- [ ] 新增／修改的邏輯**每個分支**都有斷言。曾發生新的 semantic action / position context 分支
      （例如 `DEFEND_BREAKDOWN`、`POSITION_SUPPORT_DEFENSE`、`POSITION_RESISTANCE_OVERHEAD`）只實作沒測到。
- [ ] 期望值來自**規格**、且測的是 **production 真的會產生的輸入**。不要手工捏造 production
      永不出現的分歧來「驗證」一個實際空轉的能力（`final_entry_gate_state` echo 的教訓）。見品質守則 §1。
- [ ] 若動到 migration／API／跨服務／排程／Python↔Go 互動，跑過 `scripts/smoke-dev.sh`。
- [ ] 若動到 `migrations/mysql/`，另外跑過 `scripts/test-mysql-migrations.sh`（dev/live 是
      postgres，mysql 那份沒有其他執行路徑）。

### B. 文件收斂與狀態誠實

- [ ] 主題文件（`sr-zone-scoring.md` 等）與實作一致，**不得把「目標終局」寫成已完成**；只做一半就
      如實標「⚠️／規劃中」。曾把 annotation 層寫成「已達成單一真相源」。
- [ ] 完成的 `issue.md` / `todo.md` 項目已移除或搬到「已完成封存」；移除前把 durable 設計寫回主題文件，
      並**修掉其他文件指向該筆的交叉引用**（避免斷鏈）。見「文件收斂規則」。
- [ ] 狀態誠實：phased 工作在收尾前標「進行中」並保留剩餘 phase，**不要提前標「已完成」**。曾兩次把
      phased semantic pipeline 工作在只做到一半時標成完成。

### C. 前後端契約與一致性

- [ ] 新增分析欄位時 Python → Go(`internal/analysis/client.go`) → TS(`lib/api/*.ts`) 三端同步，
      新欄位用 `omitempty`／optional 保向後相容。見「SR Zone / 分析輸出欄位開發注意事項」。
- [ ] 新的 `decision_summary`／derived 欄位**已在前端接線或顯式延後**，不能只加型別不渲染。見品質守則 §3。
- [ ] 共用的 label／對照表抽到**單一模組**（例如 `derivedReasonLabel` 放 `srZones.ts`），不要兩個頁面各自
      維護一份而漂移。

### D. 不留 dead / echo / 雙真相源

- [ ] 沒有只是鏡像另一欄位的 echo 欄位（如 `final_entry_gate_state` = `entry_action_state`）。
- [ ] 沒有 legacy state 與 derived gate 並存的雙真相源；legacy 欄位要嘛由 gate 推導、要嘛退役並在文件
      標明哪個是權威、消費端不應讀 legacy。
- [ ] 重複邏輯已收斂到單一 helper（如 blocking-zone 偵測），避免兩份 copy 漂移。

### E. 產物與版控

- [ ] 前端有變更 → **重新 build dist 並 `git add backend/internal/ui/dist`**。`git commit -am` 不會帶
      未追蹤的新 chunk，漏了會讓 `index.html` 指向不存在的檔案、Go embed 前端 404。
      **這一條現在有機械化保護**：`frontend/scripts/test.sh` 的 build 之後會跑
      `scripts/check-dist-assets.sh --fix`，自動把 index.html 引用到的 asset stage 起來
      （`DIST_AUTOSTAGE=0` 可改成只檢查不修）。要單獨驗證時直接跑
      `scripts/check-dist-assets.sh`（未納入版控就非零退出）。
      **這件事無法用 Go 測試把關**——`//go:embed` 讀磁碟不讀 git，本機檔案在就會過。
      這條規則在 2026-08-10 之前就寫在這裡，仍被漏掉一次，所以才補上自動化。
- [ ] `git status` 只剩本次預期的改動：無 root-owned 檔案、無誤入的執行檔／`__pycache__`／快取殘渣。

### F. 回報

- [ ] 回報明確寫出「跑了什麼、結果、沒跑什麼與原因」；測試失敗或步驟略過要如實說，不要含糊帶過。

## 開發慣例（品質守則）

這些是從實際 code review 累積的品質守則，補在「開發完成標準」之外，針對容易長期潛藏、
不會在單次功能測試中浮現的缺陷型態。每條都附上實際踩過的案例，方便對照。

### 1. 測試對「規格」斷言，不要對「當下輸出」斷言

- **原則**：凡是文件（主題文件／spec）有明確公式或契約的行為，測試的期望值要依規格獨立算出，
  而不是把程式當下的輸出貼回斷言。
- **為什麼**：`chip_summary.effective_score` 未依 coverage 降權的缺陷長期存在，正是因為測試直接
  斷言了錯誤輸出（滿覆蓋斷言 `== 42.5`，即未降權的 `total_score`），另一筆 fixture 又剛好讓兩種
  公式相等而遮蔽分歧——測試反而幫 bug 背書。
- **具體做法**：
  - fixture 刻意挑「會讓錯誤實作失敗」的輸入（例如讓 `total_score ≠ raw_score * coverage`）。
  - 期望值用規格公式手算或獨立推導，並在測試留註解說明來源。
  - review 時問一句：這個期望值來自規格，還是來自現有輸出？

### 2. 對外文件化的欄位要有契約測試

- **原則**：只要欄位寫進對外契約（例如 `sr-zone-scoring.md` 的 `decision_summary` /
  `chip_summary`），就要有測試守住「欄位存在，且宣稱非 null 的確實有值」。
- **為什麼**：本次 review 靠人工才發現 `price_path.blocking_zone.zone_id` / `timeframe` 恆為 null、
  部分「拆分」欄位其實是別名、`final_entry_permission` 的 `BUY` 端到端不可達。`sr-zone-scoring.md`
  本就要求「新分析缺欄位應由 Python 單元測試攔下」，但覆蓋不完整，落差只能靠人工發現。
- **具體做法**：
  - 對代表性輸入做 snapshot／欄位集合斷言，契約偏移時 CI 先擋。
  - 對「文件宣稱一定有值」的欄位加非 null 斷言；若目前刻意恆 null（如 `zone_id`），文件要標明
    現況、測試斷言其為 null，讓文件與測試兩邊一致。

### 3. 新增 `decision_summary` 欄位，把「前端消費」納入完成定義

- **原則**：Python 端新增／拆分 `decision_summary` 欄位時，要一併決定前端如何呈現，不能只加
  Python 輸出與 TS 型別就當完成。
- **為什麼**：`final_entry_permission`、`rr_context`、`nearest_support/resistance_zone` 等一度只在
  Python 產出、TS 宣告型別，但 `SRZones.svelte` 未渲染、舊單一欄位仍顯示造成誤導（該批欄位已於
  `SRZones.svelte` 補上呈現）。Python↔Go↔TS 五層契約有寫，但沒有機制確保新型別真的被消費，這條
  慣例就是要補上這個缺口。
- **具體做法**：
  - plan/PR 明確標記每個新欄位的前端處置：「本次接線」或「顯式延後到 T-xxx」。
  - 顯示新拆分欄位時，同步移除或標註被取代的舊單一欄位，避免殘留誤導。
- **沒被消費的型別還會默默寫錯**（2026-08-06，daily confirmation 前端接入）：
  `SRDailyConfirmationSummary.by_state` / `by_primary_role` 一度被宣告成
  `SRDecisionOutcomeGroup`，但 Python `_daily_confirmation_groups` 實際回傳的形狀與它
  **除了 `rows` 之外零重疊**。因為從沒有任何地方消費這兩個欄位，`svelte-check` 與 build 都
  不會比對它跟真實資料——型別看起來「有寫」，其實是錯的。這比單純漏渲染更難發現：漏渲染至少
  肉眼看得出畫面少東西，型別錯了則要等到有人真的去用才會炸。
  **所以「型別已宣告」不能當成進度**，只有被渲染且有測試斷言過的欄位才算接線完成。

  同理，新增分層／統計欄位時不要在前端自行推導比率。該批分層只提供原始 counts，Python 的
  `_outcome_rate` 帶 `primary_role` 過濾語意，前端相除得到的數字會跟後端定義悄悄分岔，
  且不會有任何測試發現。要比率就在 Python 算好送過來。
- **測試 fixture 必須是後端真的會產生的形狀，斷言必須到值**（2026-08-06 實例）：
  `zone_outcomes` 的分層比率在前端永遠顯示 `—` 長達數週，因為 Python 回的是
  `hold_rate`/`break_rate`、前端讀的是 `support_hold_rate` 等三個不存在的 key。
  三層測試全綠是因為——**前端測試的 fixture 是憑印象手寫的**，用了後端從不產生的 key，
  於是「測試通過的是一份不存在的資料形狀」；而 Python 測試只斷言分層非空與 rows 加總，
  剛好完全避開出錯的欄位。`—` 又看起來就像「這組沒資料」，肉眼也發現不了。

  兩條具體要求：

  1. **fixture 從真實輸出取樣**，不要憑記憶手寫。跑一次真的產出、複製其中一段當 fixture。
  2. **斷言要到值**，不要只斷言區塊／表格存在。`getByText(/Zone 層指標/)` 這種斷言在三個欄位
     全是 `—` 時照樣通過；鎖到該列的 `<td>` 斷言「出現 62.0%」才擋得住。
     同理，null 的欄位要斷言它顯示 `—` **且不出現 `0.0%`**。
  3. 跨語言的欄位契約，**最終要靠一次真實資料的實跑驗證**——單元測試兩邊都用合成資料時，
     兩邊可以一致地錯。這個 bug 就是靠 T-039 的 Pass 0 實跑才浮出來。
  4. **fixture 的型別也要跟真實來源一致，不只是欄位名**（2026-08-07 補）。同一條規則被踩過
     兩次：一次是 key 名不一致，一次是型別不一致——`trade_date` 的 fixture 一律是字串，
     而 postgres 的 `date` 欄位經 psycopg2 讀出來是 `datetime.date` 物件，整份 report
     在最後一步 `json.dumps` 才炸掉，前面數十分鐘的運算全部白跑。
     **DB 讀出的值要在邊界正規化成 JSON 安全型別**（本專案用
     `scoring._iso_date()`），**不要用 `json.dumps(default=str)` 這種全域逃生口**
     ——那會讓下一個型別洩漏同樣無聲無息地混進 API 回應。

- **不要用「總數」當斷言，要逐項斷言**（2026-08-07 補）：
  `expect(getAllByText('隔日/SUPPORT_HELD').length).toBe(9)` 這種斷言看似嚴格，實際上很脆弱
  ——每新增一個分層就要回來改數字，而**改錯數字比漏測更難察覺**（把 9 改成 14 但其實漏接了
  一個分層，測試照樣綠）。改成逐個標題與桶名斷言：漏接任何一項都會失敗，且失敗訊息直接
  指出漏了哪一個。

- **會被機器產生的東西，斷言要對著「產生者」而不是手寫樣本**（2026-08-10 補）：
  分桶函式若依上游欄位的有無來分類，就要有一條測試鎖住**上游的不變式**。
  實例：`_rr_formula_state` 曾依 `risk_price`/`reward_price` 的四象限分桶，但
  `decision_engine._rr_context()` 的 `reward_price` 只在 `if risk > 0:` 內賦值，
  「只有 reward」那一格**永遠是空的**。真實資料跑出 0 筆時，很容易被誤讀成
  「風險側從不缺」這種結論。只餵手寫 dict 給 helper 的測試抓不到這種事。

#### 什麼時候才該新增跨語言的型別宣告

前後端的 TS interface 是 Python dict 的**手抄鏡像**，兩者之間沒有自動連結，**只靠人的自律
必然會過期**。所以「加不加型別」不是憑感覺決定的，用這條判準：

> **這個型別今天有沒有「因為它寫錯而會失敗」的消費者？**

| 情況 | 決定 | 理由 |
|---|---|---|
| 有畫面／匯出在讀它 | 加 | 寫錯會被 svelte-check 或渲染斷言抓到 |
| 只有一份**取自真實輸出**、且斷言到值的 fixture | 加 | fixture 就是消費者，符合上面兩條要求 |
| 沒有消費者 | **不加** | 就是下一個會默默寫錯的宣告，還給人「contract 已守住」的假象 |

**沒有消費者時，改把防漂移機制放在 Python 側**——TypeScript 偵測不到 Python 的變動，
這個不對稱正是前述兩次事故的共同結構。做法是在 Python 測試對該 projection 加**精確的
key 集合斷言**（`assert set(row["primary_zone"]) == {...}`），註解指向對應的 TS 檔案。
欄位增減會讓 Python 測試失敗並提醒一起檢查，那份清單就是**權威形狀**，
日後真要加型別時不必憑記憶手寫。現行實例：`test_evaluation.py` 對
`replay_rows[].primary_zone` 的斷言。

**未來真的要加型別時，三件事要一起做**（缺一就會重蹈覆轍）：

1. **型別與消費同批進來**，不要先加型別佔位。
2. **fixture 從真實輸出取樣**，不手寫。
3. **在解析點收斂**：寫 `toXxx(raw: unknown): Xxx` 之類的解析函式，
   讓型別因為被解析而必然被消費，而不是掛著沒人碰。

### 4. 測試不要依賴「真實今天」

- **原則**：測試的期望值不得取決於執行當天的日期。要嘛把日期寫死並直接測純函式，
  要嘛讓斷言在任何日期下都成立。
- **為什麼**：這種缺陷**會自己好**，所以特別難查。2026-09-02 有兩支
  `candle_gap_detection` 的測試失敗（`SkipsBreakerOpenSourceAndStillPartial` 與
  `PrioritisesNeverAttemptedCandidates`），根因是 helper 依真實今天往回數三個工作日，
  當天拿到 `[08-28, 08-31, 09-01]`——**跨月**。受測標的缺的兩天分屬兩個月份，
  `(symbol, month)` 去重就把一檔拆成兩次請求，於是 `[]string{"6182"}` 變成
  `["6182","6182"]`。**每個月頭幾個交易日都會失敗，過幾天又自己好**，
  而 production 行為從頭到尾都是對的——錯的是測試對日期的假設。
- **具體做法**：
  - **月份／週期敏感的邏輯，直接測純函式並寫死日期。** 同一個檔案裡的
    `TestCandleGapDetectionQueriesEveryMonthInWindow` 就是正解：直接呼叫
    `verifyCandidates` 並給 `2026-07-31` / `2026-08-03` / `2026-08-04`，
    註解寫明「跨月的判斷不依賴『今天是哪一天』才穩定」。
  - ⚠️ **反方向：被測程式自己讀 `time.Now()` 當窗口（⛔ 不是純函式）時，⛔ 不能寫死日期**——過了窗口就**永久**失敗，⛔ 不會自己好。
    2026-11-03 的實例（原記於 `issue.md` I-128，已收斂）：`ListTradingDays()` 只查 `time.Now()` 往回 `limit × 3` 天，
    `TestZoneIdentityListTradingDaysReturnsDistinctDatesNewestFirst` 寫死 2026-08 的日期，約 09-17 起必定失敗。
    修法：日期相對於今天，離窗口兩端與今天都留 ≥ 3 天（避開跨日與 UTC／台北時差）；再放一筆窗口外的資料、斷言它⛔ 不出現，
    順便釘住窗口。**受真實時鐘窗口影響的 fixture**（被測程式自己用 `time.Now()` 決定範圍）要用相對日期或注入時鐘；
    查詢範圍由呼叫端傳入固定參數的測試（例如直接傳固定的 `since`、`ListedBefore`），包括 DB 測試，都可以穩定使用固定日期。
  - **非測日期本身時，讓斷言與日曆無關。** 上述兩支的修法是讓受斷言的標的
    **只缺一天**——單一日期必然只落在一個月份，`(symbol, month)` 恆為一組。
  - **警訊**：測試裡出現 `time.Now()`／`today` 衍生的 fixture，而斷言又是精確的
    集合或長度比對，就要問一句「跨月、跨年、連假、月初月底都成立嗎」。
  - 相對日期的 fixture 若無法避免，**在測試留註解寫明它對日期做了什麼假設**，
    否則下一個人只會看到一支間歇失敗的測試。

### 5. 模組 import 不得有連線等副作用，測試要能獨立啟動

- **原則**：import 一個模組不應該就去連 DB／外部服務；連線要延後到真正使用時（lazy），
  讓純單元測試不依賴外部環境。
- **為什麼**：`db.py` 原本在 import 時就 `engine.connect()` 並在失敗時 `raise`，任何 import 到
  `db`（或間接透過 `scoring` 等）的模組在連不到 DB 時都會在收集階段整包失敗，害 §1 的
  `pytest backtest/` 在乾淨容器跑不起來。現已改為 lazy：連線健康檢查抽成 `db.check_connection()`，
  由服務啟動路徑（`http_server` / `worker` / `train` CLI）明確呼叫，import `db` 不再有連線副作用，
  §1 的指令因此不需要任何 DB 環境變數覆寫即可跑。
- **具體做法**：
  - 需要啟動時 fail-fast 的服務／CLI，在進入點呼叫 `db.check_connection()`，不要靠 import 副作用。
  - 新寫的模組比照辦理：建立 engine／client 可以在 module level，但實際連線要延後到使用或明確的
    啟動檢查，別放在 import 時執行。
- **FastAPI 服務的「進入點」＝ lifespan，不是 module 頂層**（2026-08-06，T-037 C）：
  `http_server.py` 原本在 module 頂層直接呼叫 `check_connection()`，等於「import 這個模組 ==
  必須連得到 DB」，讓 `/sr-scoring/evaluate` 完全無法用 FastAPI TestClient 測（該端點因此長期
  0 測試）。現改成 `@asynccontextmanager` 的 `lifespan`，掛進 `FastAPI(lifespan=...)`：

  ```python
  @asynccontextmanager
  async def lifespan(app: FastAPI):
      check_connection()
      yield

  app = FastAPI(..., lifespan=lifespan)
  ```

  兩條啟動路徑（compose 的 `python http_server.py` → 檔尾 `uvicorn.run(app)`、`start_server.sh`
  的 `uvicorn http_server:app`）都會經過 lifespan，**fail-fast 行為不變**：已實測連不到 DB 時
  uvicorn 記 `Application startup failed. Exiting.` 並以 **exit 3** 退出，container 照樣依
  `restart: unless-stopped` 重啟。
- **測試側的對應寫法**：starlette 的 `TestClient` **只有被當成 context manager 使用時才會跑
  lifespan**。所以端點測試一律用 `TestClient(app)`（不加 `with`）＝ 完全不需要 DB；只有要驗證
  啟動行為的測試才寫 `with TestClient(app):`。這點寫在 `python/tests/conftest.py` 的 `client`
  fixture 註解裡——若有人順手改成 `with`，整批端點測試會突然需要 DB。

### 文件引用原始碼的寫法：定義⛔ 不帶行號，行內才帶

⚠️ **行號會漂，而且⛔ 不會有任何東西報錯**。2026-09-17 一次掃描就在 144 個引用裡抓到
**16 處已經指錯**——其中 `evaluation.py` 的 `_atr_pct()` 是 `issue.md` I-107
「兩個 ATR 公式」對照表的**核心證據**，文件寫的行號停在 287、實際已漂到 327；`decision_engine.py` /
`lifecycle_engine.py` 那幾處則是 I-074 Stage 0 加診斷欄位時自己推移的。
連續三輪 review 都在抓同一類問題。

| 引用的是 | 寫法 | 為什麼 |
|---|---|---|
| **函式／類別本身** | `` `檔名.py` 的 `func()` `` ⛔ **不帶行號** | 函式改名有 grep 抓得到，行號漂了⛔ 沒人知道 |
| **函式內某一段邏輯** | `` `檔名.py:123` `func` ``（⚠️ **識別符要緊鄰行號**） | 這種確實需要行號定位，但要讓檢查工具認得出來 |

`scripts/check-doc-refs.py` 擋住第二類的漂移，由 `python/scripts/test.sh` 自動執行。
**掃描範圍是 `docs/` 底下所有子目錄的 `.md`**（2026-11-03 起；原本只掃 `docs/` 這一層，`plans/`、`architecture/` 裡的漂移⛔ 不會被抓到）。
⛔ 不跟隨 symlink（`docs/` 本身也是）、剪掉 `.git`／`node_modules` 等目錄；`docs/` 是 symlink 或不存在、讀不到目錄或檔案都 rc＝2（⛔ 不能當成「沒有引用」）。基準線的 key 用 `docs/` 底下的相對路徑（`architecture/x.md|…`）。
**計畫書（`docs/plans/`）⛔ 不寫 `檔名:行號`**，工具會擋——⛔ 不論行號對不對：計畫書寫的是「要改的」程式，實作期間行號一直動。
改寫成不帶行號的「`檔名` 的 `函式()`」；歷史 commit 用「`<commit>` 的 `檔名` 第 N 行」。
它**只認「識別符與行號緊鄰」的四種寫法**：

```text id="doc_ref_forms_001"
`file.py:123` `ident`          `ident`（`file.py:123`）
`file.py:123` 的 `ident`        `ident()`（`file.py:123`）
```

⚠️ **要在文件裡「引述一個錯誤的引用」時，⛔ 不要寫成合法形式**——檢查工具分不出
「這是引用」與「這是在講某個引用曾經寫錯」，會把它判成漂移（本節初稿就中過一次）。
改成把行號與識別符拆開敘述即可，例如「`_atr_pct()` 的行號停在 287」。

⛔ **散在一行各處的識別符不算**——那會把 `BEGIN`、`raise`、`MustExec` 這種字誤判成漂移。
⚠️ 引用落在該函式**範圍內**就算對（很多引用指的是函式內部某段，⛔ 不是定義行）；
⛔ **repo 內找不到的檔案預設是「錯」，⛔ 不會自動當成外部套件放行**——
否則檔名拼錯或檔案被刪掉都會靜默通過。要引用外部套件（`pgtype/date.go:164` 這種）
得列進 `check-doc-refs.py` 的 `EXTERNAL_ALLOWLIST` 並**寫明來源**。

#### `scripts/doc-refs-legacy.txt`：line-only 引用的凍結基準線

沒有緊鄰識別符的舊引用（只有 `檔名:行號`）全部凍結在這份清單裡。
⚠️ 它們**只擋得住「檔案消失／行號超出檔案長度／區間終點不合法」**，
⛔ **擋不住「行號漂到別的地方」**——那正是要逐步改掉它們的原因。

| 規則 | 說明 |
|---|---|
| ⛔ **只准變短** | 新引用一律要寫成「識別符緊鄰行號」的格式；⛔ 不得往基準線加新項目 |
| ⚠️ **數量也算數** | `x4` 代表該 key 在那份文件裡有 4 處。**新增第 5 處會失敗**——⛔ 光比 key 不夠 |
| ⚠️ **多出來的份額會失敗** | 改掉或刪掉某個引用後，要**順手把基準線的數字減掉**；殘留一樣讓檢查紅燈 |
| 改到哪就修到哪 | 動到某一筆引用時，順手改成緊鄰格式並從基準線移除 |

---

## 文件收斂規則

發現與實作不一致時：

- bug、矛盾結果、誤導行為、文件與實作不一致、已知限制：記到 `docs/issue.md`。
- 未來優化、功能擴充、重構、待規劃工作：記到 `docs/todo.md`。
- 已完成的 issue/todo 要移除；移除前，把值得長期保存的行為或設計寫回對應主題文件。

計畫書的 review 沿革（大型計畫書常有「Review findings → Review 回應 → 裁決」多版來回）：

- **被否決的建議加註，不要抹掉。** 直接刪掉會讓後人看不到「為什麼最後不是這樣定的」；
  作法是原句加刪除線 ＋ 標「已被第 N 版否決」＋ 指向最終定案的位置。
- **歷史區塊的標題要自己說明它是歷史**（例如「原始 Review findings（已由第 2／3 版處理，
  保留作決策沿革）」），並在前言寫明「實作一律以本文契約表與最新版裁決為準」。
- **小節標題統一為 `小節名（日期，版次）`；內文引用時引號內只寫小節名本身**，不帶日期與版次，
  需要標版次時寫在引號外。這樣標題補日期或改版次時，內文引用不會跟著失效。
- **同一份計畫書內做字串替換式的改名，改完要整段重讀**——只匹配到句子前半會留下拼接殘句，
  這類殘留曾經自己變成一筆 issue。

## 定期功能檢討

每一期的功能檢討放在 [`docs/feature-reviews/`](./feature-reviews/README.md)。這些紀錄用來檢查專案方向，包括現有功能是否對使用者有價值、下一版要交付哪個流程，以及前一期的判斷有沒有被新證據改變。

- 建議每月檢討一次。可用版本試用結束或專案方向有重大調整時，可另開一期。
- 每期新增一份 `YYYY-MM-DD-主題.md`，記下檢討期間、版本、觀察到的使用情況與下一版驗收條件。對照前一期的決定，寫明完成、延後或改判的原因，更新目錄索引。
- 檢討結論保留在當期紀錄。已確認要追蹤的問題或改善，依上節分流到 [`issue.md`](./issue.md) 或 [`todo.md`](./todo.md)，並從當期文件指回對應條目。現行規格與操作方式仍記在各主題文件。
