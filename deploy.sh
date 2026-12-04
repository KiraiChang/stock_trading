#!/bin/bash
# shellcheck disable=SC2016  # T-094：狀態檔與備份的子程序腳本刻意用單引號，參數由 bash -c 的位置參數帶入（⛔ 不讓外層展開）
# deploy.sh 範本（I-132）：部署 stock_trading 的 backend、python-worker、python-server。
#
# 目錄的配置（跟 live 相同）：
#   * scripts 目錄：這支 deploy.sh、compose.yml（repo 的 docker-compose.yml 複製過去）、.env（.env.example 複製
#     過去，權限 600）。這支腳本只認自己所在的目錄。
#   * build 目錄（PROJECT_DIR）：專門給 build 用的 git checkout，⛔ 不在裡面改檔案。compose 的 project directory
#     指向它，build context（`context: .`）才會對。
#   * Redis stack 的 .env（REDIS_ENV_FILE）：只有一行 REDIS_PASSWORD，compose.yml 用 env_file 直接讀。
#
# 流程（任何一步失敗都回傳非 0，而且在 down 之前就停下；錯誤訊息⛔ 不帶機密）：
#   preflight（最後查回測的 pending／running）→ compose config（JWT）→ git pull --ff-only → 記憶體檢查
#   → build（逐一服務，舊服務還在跑）→ 確認新 image 認得 -check-config → 用新 image 檢查完整設定
#   → migration（T-087）：確認新 image 認得 -migrate → -migrate=status 讀 live 的狀態（唯讀）
#     → 有待套用的 migration 時，在拋棄式 PostgreSQL 上試跑（失敗就停下，原服務照常運作）
#   → 再查一次回測 → down
#   → 有待套用的 migration 時：備份 → 具名的一次性容器正式套用 → 停止確認 → 再讀一次狀態（pending 要是空的）
#   → up -d --no-build → 最終檢查（backend readiness、python-server /health、三個容器的 image 與 RestartCount）
# 回滾（T-092）：pull 之前先拿部署鎖、確認⛔ 沒有未完成標記、三個服務都健康，替正在跑的 image 打 rb-<RUN_ID>、
#   原子換上回滾清單（.deploy-rollback）、再改 previous；down 之前寫未完成標記（.deploy-incomplete），最終檢查通過才解除。
#   ./deploy.sh --rollback：照回滾清單換回上一版（⛔ 不碰 DB、⛔ 不回退 git）；./deploy.sh --clear-incomplete RUN_ID：人工確認後解除標記。
#   migration 套到一半（標記停在 migrating）：先 --confirm-migrator-stopped、再核對或還原 schema，最後 --rollback --schema-checked RUN_ID。
# T-094：一般部署一開始就拿部署鎖、查未完成標記；preflight 再查排程與工作表、舊 backend 最近的 job_runs start failed、可部署時段（DEPLOY_WINDOWS）；
#   down 之前同樣再查一次，讀完新 image 的 ID 做「時段與停機預算」的最後判斷（只讀時鐘、在寫標記之前）；down／up 有上限；最終檢查多等排程器啟動；
#   最後做部署後驗證（不成立 rc 3、⛔ 不自動回滾）並印摘要。.deploy-last 記最近一次部署進行到哪一步，一般 --rollback 靠它確認清單是不是最近一次的；
#   ./deploy.sh --outside-window "理由" 只略過時段判斷（理由寫進 .deploy-history 才放行）；./deploy.sh --rollback --run-id RUN_ID 明確指定回滾清單。
# migration 失敗時⛔ 不 up、⛔ 不自動 goose down：印出下一步，照部署手冊的復原分支處理。
# 手動做停止確認：./deploy.sh --confirm-migrator-stopped RUN_ID
# 回測（T-084）：backtest_jobs 有任何 pending 或 running 就停下；查不到（container 不在、逾時、權限、輸出格式不對）
# 也算失敗、停下。⛔ 不留跳過檢查的選項：真的要在有回測時部署，改用人工流程（手動 build、down、up）。
# `./deploy.sh --preflight` 只跑 preflight（含第一次回測檢查）、JWT 檢查與回滾目標的唯讀檢查（⛔ 不 pull、不 build、不 down、不打標籤），換上新版之前試跑用。
# ⚠️ 部署失敗時⛔ 沒有自動回滾：只會回報失敗並印出 ./deploy.sh --rollback，由人判斷要不要退回。
# ⛔ 這裡不再 export 任何設定：應用設定在 .env、Redis 密碼在 Redis stack 的 .env，都由 compose 的 env_file 注入。
set -euo pipefail
# ⛔ 不讀 stdin（整支腳本都不需要輸入）：在終端機執行時，timeout 會把它底下的 docker 放進新的程序群組
# （對終端機來說是背景）；compose run／exec 預設會讀 stdin，一讀終端機就被 SIGTTIN 停住，等到逾時才結束。
# 2026-11-16 live 第一次部署就停在「確認新 image 支援 -check-config」：grep 本身沒問題，是 compose run 被停住、
# 120 秒後被 timeout 砍掉（dev 用 script 模擬終端機重現；readiness 的 compose exec 也會卡住，而且是在 down 之後）。
exec </dev/null

# ── 要填的值 ──────────────────────────────────────────────────
# build 用的 git checkout 的絕對路徑
PROJECT_DIR="/path/to/trading"
# 要部署的分支（build 目錄必須已經 checkout 在這個分支）
DEPLOY_BRANCH="main"
# Redis stack 的 .env；必須跟 compose.yml 裡 env_file 寫的路徑相同
REDIS_ENV_FILE="/path/to/redis-stack/.env"
# build 前 MemAvailable 的下限（MiB）。低於它就⛔ 不 build、⛔ 不 down：不停機 build 時，build 和正在跑的
# 服務會同時佔記憶體。依據：2026-11-16 在這台主機量的冷 cache build（記在 docs/development-workflow.md
# 「部署腳本：失敗即停」）。
MIN_MEM_AVAILABLE_MB=1536
# readiness 的總上限（秒）：從 up 之後開始算，包含每次請求本身花的時間
READY_TIMEOUT_SEC=90
# readiness 每次確認之間的間隔，與單次請求的上限（秒；單次上限還會再被剩餘時間截短）
READY_INTERVAL_SEC=2
READY_REQUEST_TIMEOUT_SEC=5
# 用新 image 檢查設定的上限（秒）：正常只要幾秒；超過就當成失敗（⛔ 不 down）
CHECK_CONFIG_TIMEOUT_SEC=120
# 查回測狀態用的 DB（T-084）：live 的 DB 在另一個 stack 的 container，用 docker exec 在 container 內以本機連線查（⛔ 不需要密碼）。
# 只允許英數與 _.-；佔位值沒換掉就停下（⛔ 不呼叫 docker）
DB_CONTAINER="your-postgres-container"
DB_USER="your-db-user"
DB_NAME="trading"
# 查回測狀態的硬逾時（秒）：docker inspect 與 docker exec 各自包 timeout -k 5（到期送 TERM，再過 5 秒還沒結束就 KILL）
BACKTEST_CHECK_TIMEOUT_SEC=15
# ── migration（T-087）──
# 停機前試跑用的 PostgreSQL image：要跟 live 的 PostgreSQL 同一個主版本，而且主機上已經有這個 image（⛔ 不在部署中拉 image）
TRIAL_PG_IMAGE="postgres:16-alpine"
# 停機中備份的目錄（權限必須是 700；有待套用的 migration 時才會寫入）
BACKUP_DIR="/path/to/db-backups"
# 正式套用的上限：每條連線的 lock_timeout 與 statement_timeout、整體期限（秒）
MIGRATE_LOCK_TIMEOUT="5s"
MIGRATE_STATEMENT_TIMEOUT="10m"
MIGRATE_TIMEOUT_SEC=900
# 外層 timeout（管的是 docker CLI，⛔ 不是容器）：比整體期限多 60 秒。到期之後一定先做停止確認
MIGRATE_OUTER_TIMEOUT_SEC=960
# 試跑每一步（匯出還原、status、up）與備份的上限（秒）
TRIAL_STEP_TIMEOUT_SEC=600
BACKUP_TIMEOUT_SEC=1800
# 備份完用 pg_restore -l 讀一次的上限（秒；T-094 從寫死的 300 改成設定，停機預算照它算）
RESTORE_LIST_TIMEOUT_SEC=300
# 停止確認：等 migrator 的連線自己結束最多幾秒、cancel 之後再等幾秒、每次確認的間隔
STOP_WAIT_SEC=60
CANCEL_WAIT_SEC=30
STOP_POLL_SEC=5
# ── 回滾（T-092）──
# 留回滾目標與最終檢查裡，單次 docker 呼叫（compose ps、inspect、tag、config --images）的上限（秒）
DOCKER_CALL_TIMEOUT_SEC=15
# 最終檢查：backend ready 之後，等 python-server 的 /health 正常的總上限（秒；從 backend 容器打）
PY_READY_TIMEOUT_SEC=60
# ── 部署閘門與部署後驗證（T-094；規格見 docs/development-workflow.md「部署腳本：失敗即停」的「部署閘門」）──
# 可部署時段（DEPLOY_TZ 的時間）：每段「星期 開始-結束 恢復期限 [after_close]」，用 ; 分隔。
#   星期 1=週一…7=週日；時刻 HHMM。開始-結束：可以開始部署、也可以 down 的時段（開始的 HH:MM:00 到結束的 HH:MM:59）；
#   「可以 down」指實際 down 的時刻，最後一次判斷會預留寫未完成標記的上限。
#   恢復期限：服務（含排程器）最晚要恢復的時刻；實際 down 的時刻＋該路徑的停機預算⛔ 不能超過它。
#   after_close：當天最新一輪 daily_close 與緊接的 sr_zone_verify 都成功結束、而且⛔ 沒有其他輪重疊才算。
# ⚠️ 改了 live 的排程時刻（*_CRON、收盤時間）就要一起改這裡（docs/development-workflow.md「只改 live 的環境變數」）
DEPLOY_WINDOWS="1-5 1405-1450 1458;1-5 1512-1550 1850 after_close;6-7 0845-2350 2359"
DEPLOY_TZ="Asia/Taipei"
# compose down／up 的上限（秒）：逾時的處理跟 down／up 失敗相同
DOWN_TIMEOUT_SEC=120
UP_TIMEOUT_SEC=180
# 最終檢查：backend ready 之後，等新容器的 log 出現 scheduler started 的上限（秒）
SCHED_READY_TIMEOUT_SEC=30
# 狀態檔（未完成標記、.deploy-last、套用後的版本指紋、備份檔的檢查與收尾、.deploy-history）每一次操作的上限（秒）；逾時算失敗
FILE_OP_TIMEOUT_SEC=5
# down 之前查正在跑的 backend 最近多久的 log 有沒有 job_runs start failed（docker logs --since 的寫法：數字加 s／m／h）
DEPLOY_LOG_LOOKBACK="2h"

# ── 由腳本位置推出來的路徑（⛔ 不要改）────────────────────────
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
STACK_COMPOSE_FILE="$SCRIPT_DIR/compose.yml"
APP_ENV_FILE="$SCRIPT_DIR/.env"
# 測試用（scripts/test-deploy-sh.sh）；正式使用⛔ 不要設
MEMINFO_FILE="${DEPLOY_MEMINFO_FILE:-/proc/meminfo}"

# 查回測狀態的 SQL（T-084）：只讀、一行兩個數字（pending|running）。⛔ 不要改：測試會從這裡取出字串、在拋棄式 PostgreSQL 上實測
BACKTEST_CHECK_SQL="SELECT count(*) FILTER (WHERE status = 'pending'), count(*) FILTER (WHERE status = 'running') FROM backtest_jobs"
BACKTEST_PGOPTIONS="-c default_transaction_read_only=on -c statement_timeout=5000"
# pg_dump 用的唯讀選項（⛔ 不帶 statement_timeout：pg_dump 自己會關掉它，大表要很久）
DUMP_PGOPTIONS="-c default_transaction_read_only=on"
# T-087：本次執行的識別（UTC 時間戳＋6 位亂數，同一秒啟動的兩次也⛔ 不會撞名）。正式 migrator 的容器名稱與 application_name、
# 試跑的容器與網路、備份檔名都用它
RUN_ID="${DEPLOY_RUN_ID:-$(date -u +%Y%m%dT%H%M%SZ)-$(od -An -N3 -tx1 /dev/urandom | tr -d ' \n')}"
# 實例識別（system_identifier|database|oid|postmaster 啟動時間）：跟 backend 的 database.InstanceSQL 逐字相同（Go 測試會比對）。
# migrator（compose 的 DSN）與這支腳本（DB_CONTAINER／DB_NAME）各查一次、逐字比對，確認備份、正式套用、停止確認都是同一個 DB
INSTANCE_SQL="SELECT s.system_identifier::text || '|' || current_database() || '|' || d.oid::text || '|' || to_char(pg_postmaster_start_time() AT TIME ZONE 'UTC', 'YYYYMMDDHH24MISSUS') FROM pg_control_system() s, pg_database d WHERE d.datname = current_database()"
# 已套用的 migration 版本清單（T-092 實作複審第三輪）：跟 backend 的 database.readApplied＋JoinVersions 同一套規則——
# 每個 version_id 取最後一列（id 最大），is_applied 為真、排除 0（goose 建表的起始紀錄），由小到大用逗號串起來，空的是「-」。
# 腳本對它算 SHA-256 就是 -migrate=status 的 fingerprint；部署的 5b 每次都跟 migrator 印的逐字比對（不同就停下），規則不會悄悄分岔
APPLIED_SQL="SELECT coalesce(string_agg(version_id::text, ',' ORDER BY version_id), '-') FROM (SELECT DISTINCT ON (version_id) version_id, is_applied FROM goose_db_version ORDER BY version_id, id DESC) t WHERE is_applied AND version_id <> 0"
# 部署互斥（T-087 review）：同一個 scripts 目錄（同一個部署目標）同時只能有一個 deploy.sh 在 pull 之後的步驟。
# T-092：--rollback、--clear-incomplete、--confirm-migrator-stopped 也拿同一把鎖
LOCK_FILE="$SCRIPT_DIR/.deploy.lock"
# 回滾清單與未完成標記（T-092）：跟這支腳本、鎖檔放在一起
ROLLBACK_FILE="$SCRIPT_DIR/.deploy-rollback"
INCOMPLETE_FILE="$SCRIPT_DIR/.deploy-incomplete"
# migration 套用成功之後，DB 預期的版本指紋（run_id＋fingerprint；只在跟回滾清單同一個 run_id 時取代清單裡記的）
DB_AFTER_FILE="$SCRIPT_DIR/.deploy-db-after"
# T-092 實作複審第五輪：一般 --rollback 查 compose 連到的 DB 時用的 backend image（「run_id sha256:…」一行；標籤 <backend image>:dbcheck-<run_id>）
DBCHECK_FILE="$SCRIPT_DIR/.deploy-dbcheck"
RB_SERVICES=(backend python-server python-worker)
# T-094：最近一次部署的紀錄（一行「run_id RUN_ID started|manifest|done」）與部署紀錄（追加、每行一筆）
LAST_FILE="$SCRIPT_DIR/.deploy-last"
HISTORY_FILE="$SCRIPT_DIR/.deploy-history"
# T-094：工作表與收盤批次的唯讀查詢（timezone 用 DEPLOY_TZ：current_date 是台北的今天）。⛔ 不要改：測試會從這裡取出字串、在拋棄式 PostgreSQL 上實測
JOBS_CHECK_SQL="SELECT (SELECT count(*) FROM job_runs WHERE status = 'running') || '|' || (SELECT count(*) FROM chip_sync_jobs WHERE status IN ('pending', 'running')) || '|' || (SELECT count(*) FROM market_backfill_jobs WHERE status IN ('pending', 'running')) || '|' || (SELECT count(*) FROM sr_scoring_train_jobs WHERE status IN ('pending', 'running')) || '|' || (SELECT count(*) FROM sr_evaluation_jobs WHERE status IN ('pending', 'running'))"
JOBS_RUNNING_SQL="SELECT coalesce(string_agg(job_name || '@' || to_char(started_at, 'MM-DD HH24:MI'), ',' ORDER BY id), '-') FROM job_runs WHERE status = 'running'"
# after_close：c＝今天 14:55 之後最新一輪 daily_close；v＝開始時刻不早於 c 結束的第一筆 sr_zone_verify；o＝其他輪中、在 c 開始之後還沒結束的筆數（重疊或在它之後）
AFTER_CLOSE_SQL="WITH c AS (SELECT id, status, started_at, finished_at FROM job_runs WHERE job_name = 'daily_close' AND started_at >= current_date + time '14:55' ORDER BY id DESC LIMIT 1), v AS (SELECT j.id, j.status, j.finished_at FROM job_runs j, c WHERE j.job_name = 'sr_zone_verify' AND c.finished_at IS NOT NULL AND j.started_at >= c.finished_at ORDER BY j.started_at, j.id LIMIT 1), o AS (SELECT count(*) AS n FROM job_runs j, c WHERE j.job_name IN ('daily_close', 'sr_zone_verify') AND j.started_at >= current_date AND j.id <> c.id AND j.id IS DISTINCT FROM (SELECT id FROM v) AND coalesce(j.finished_at, 'infinity') > c.started_at) SELECT coalesce((SELECT status FROM c), '-') || '|' || ((SELECT finished_at FROM c) IS NOT NULL)::text || '|' || coalesce((SELECT status FROM v), '-') || '|' || ((SELECT finished_at FROM v) IS NOT NULL)::text || '|' || coalesce((SELECT n FROM o), 0)"
# 啟動時回收孤兒紀錄寫的固定文字（跟 backend 的 jobRunAbortedError 逐字相同；測試會比對）
JOB_ABORTED_ERROR="沒有寫入結束狀態（process 中斷，或結束狀態寫入失敗），結果未知（啟動時回收）"
# backend 的 log 字串（跟 backend 的程式逐字相同；測試會比對）
LOG_SCHED_STARTED="scheduler started"
LOG_CRON_FAILED="cron register failed"
LOG_START_FAILED="job_runs start failed"
LOG_ORPHAN_FAILED="回收孤兒 job_runs 失敗"
LOG_ORPHAN_ABORTED="回收上次未跑完的排程紀錄"
LOG_SCHEMA_OK="schema check passed (read only)"
LOG_REDIS_OK="redis connected"
LOG_REDIS_OFF="redis disabled (no addr configured)"
LOG_CONFIG_BAD="config contract violated|config load failed"

# 跟 backend 設定契約的 PublicJWTSecrets 相同（backend/internal/config/contract.go；測試會比對）
PUBLIC_JWT_SECRETS="change-me-in-production change-me dev-only-change-me"

# T-094：一般部署寫過 .deploy-last 的 started 之後，停下時在 .deploy-history 追加 stopped（寫不進去⛔ 不影響結束碼）
HIST_STARTED=0
die() {
  echo "deploy.sh: $*" >&2
  if [ "$HIST_STARTED" = 1 ]; then
    HIST_STARTED=0
    history_append "stopped" >/dev/null 2>&1 || true
  fi
  exit 1
}

# has_str 字串 子字串／has_line 多行字串 一行：在已經收集好的字串裡找（T-094 複審：⛔ 不用 printf | grep -q——
# set -o pipefail 底下 grep -q 找到就結束，前面的 printf 可能因 broken pipe 失敗，整條管線就被當成「沒找到」，長 log 會讓閘門錯誤放行）
has_str() { [[ "$1" == *"$2"* ]]; }
has_line() { [[ $'\n'"$1"$'\n' == *$'\n'"$2"$'\n'* ]]; }

PREFLIGHT_ONLY=0
CONFIRM_ONLY=""
# 操作模式（T-092 複審：每一種都明確分派，⛔ 不靠「值是不是空的」推斷）：
#   deploy（沒有參數）、preflight、confirm（--confirm-migrator-stopped RUN_ID）、
#   rollback（--rollback，可帶 --schema-checked RUN_ID）、clear（--clear-incomplete RUN_ID）。RUN_ID 在這裡就驗格式（空字串也擋）
OP=""
SCHEMA_CHECKED=""
CLEAR_ID=""
# T-094：--outside-window 的理由（只有一般部署）、--rollback --run-id 指定的回滾清單
OUTSIDE_REASON=""
RB_RUN_ID=""
USAGE="只有 --preflight、--outside-window 理由、--rollback [--schema-checked RUN_ID | --run-id RUN_ID]、--clear-incomplete RUN_ID、--confirm-migrator-stopped RUN_ID"
valid_run_id() { [[ "$1" =~ ^[A-Za-z0-9_.-]{1,30}$ ]]; }
if [ $# -eq 0 ]; then
  OP=deploy
else
case "$1" in
  --preflight) OP=preflight; PREFLIGHT_ONLY=1; [ $# -eq 1 ] || die "參數太多（只有 --preflight）" ;;
  --outside-window)
    # T-094：只略過時段判斷；理由必填（1～200 字、一行、⛔ 不能只有空白或控制字元），寫進 .deploy-history 才放行
    OP=deploy
    [ $# -eq 2 ] || die "用法：./deploy.sh --outside-window \"理由\""
    OUTSIDE_REASON="$2"
    [[ "$OUTSIDE_REASON" =~ [^[:space:]] ]] || die "--outside-window 的理由不能是空的或只有空白"
    if [[ "$OUTSIDE_REASON" == *[[:cntrl:]]* ]]; then die "--outside-window 的理由只能一行（⛔ 不能有換行或控制字元）"; fi
    n="$(printf '%s' "$OUTSIDE_REASON" | LC_ALL=C.UTF-8 wc -m 2>/dev/null || printf '%s' "${#OUTSIDE_REASON}")"
    [ "${n// /}" -le 200 ] 2>/dev/null || die "--outside-window 的理由太長（最多 200 字）" ;;
  --confirm-migrator-stopped)
    OP=confirm
    [ $# -eq 2 ] || die "用法：./deploy.sh --confirm-migrator-stopped RUN_ID"
    CONFIRM_ONLY="$2"
    valid_run_id "$CONFIRM_ONLY" || die "RUN_ID 的格式不對（只能用英數與 _.-、1～30 字元）" ;;
  --rollback)
    OP=rollback
    if [ $# -eq 3 ] && [ "$2" = --schema-checked ]; then
      SCHEMA_CHECKED="$3"
      valid_run_id "$SCHEMA_CHECKED" || die "RUN_ID 的格式不對（只能用英數與 _.-、1～30 字元）"
    elif [ $# -eq 3 ] && [ "$2" = --run-id ]; then
      RB_RUN_ID="$3"
      valid_run_id "$RB_RUN_ID" || die "RUN_ID 的格式不對（只能用英數與 _.-、1～30 字元）"
    elif [ $# -ne 1 ]; then
      die "用法：./deploy.sh --rollback、./deploy.sh --rollback --run-id RUN_ID 或 ./deploy.sh --rollback --schema-checked RUN_ID"
    fi ;;
  --clear-incomplete)
    OP=clear
    [ $# -eq 2 ] || die "用法：./deploy.sh --clear-incomplete RUN_ID"
    CLEAR_ID="$2"
    valid_run_id "$CLEAR_ID" || die "RUN_ID 的格式不對（只能用英數與 _.-、1～30 字元）" ;;
  *) die "不認得的參數：$1（$USAGE）" ;;
esac
fi
case "$OP" in deploy|preflight|confirm|rollback|clear) ;; *) die "內部錯誤：操作模式不明（$OP）" ;; esac

COMPOSE=(docker compose -f "$STACK_COMPOSE_FILE" --project-directory "$PROJECT_DIR")
compose() {
  "${COMPOSE[@]}" "$@"
}

# check_backtests 階段 [補充說明]：查 backtest_jobs 的 pending／running（唯讀、有硬逾時）。兩個都是 0 才通過；
# 有任何一筆、或查不到（container 不在、逾時、其他錯誤、輸出格式不對）都停下。psql／docker 的原始錯誤⛔ 不顯示（stderr 丟掉）。
check_backtests() {
  local where="$1" extra="${2:-}" rc out running pending
  rc=0
  running="$(timeout -k 5 "$BACKTEST_CHECK_TIMEOUT_SEC" docker inspect -f '{{.State.Running}}' "$DB_CONTAINER" 2>/dev/null)" || rc=$?
  case "$rc" in
    0) ;;
    124|137) die "查回測狀態逾時（inspect，${BACKTEST_CHECK_TIMEOUT_SEC} 秒），停止部署（$where）$extra" ;;
    *) die "找不到在跑的 DB container DB_CONTAINER=$DB_CONTAINER，停止部署（$where）$extra" ;;
  esac
  [ "$running" = true ] || die "找不到在跑的 DB container DB_CONTAINER=$DB_CONTAINER，停止部署（$where）$extra"
  rc=0
  # 成功時在輸出後面補一個 #：$(…) 會去掉結尾所有的換行，補了才看得到原始輸出（例如 0|0 後面多一個空行）
  out="$(timeout -k 5 "$BACKTEST_CHECK_TIMEOUT_SEC" docker exec -e PGOPTIONS="$BACKTEST_PGOPTIONS" "$DB_CONTAINER" \
    psql -U "$DB_USER" -d "$DB_NAME" -X -v ON_ERROR_STOP=1 -qtAc "$BACKTEST_CHECK_SQL" 2>/dev/null && printf '#')" || rc=$?
  case "$rc" in
    0) ;;
    124|137) die "查回測狀態逾時（exec，${BACKTEST_CHECK_TIMEOUT_SEC} 秒），停止部署（$where）$extra" ;;
    *) die "查回測狀態失敗（結束碼 $rc；⛔ 不顯示原始錯誤，請手動用唯讀查詢確認），停止部署（$where）$extra" ;;
  esac
  out="${out%#}"
  # 原始輸出必須剛好一行「數字|數字」加一個換行；多行、空行、其他文字都⛔ 不符合
  [[ "$out" =~ ^([0-9]+)[|]([0-9]+)$'\n'$ ]] || die "查回測狀態的輸出格式不對，停止部署（$where）$extra"
  pending="${BASH_REMATCH[1]}"
  running="${BASH_REMATCH[2]}"
  # 只有兩個都剛好是字串 0 才放行；⛔ 不做整數比較（超出 Bash 整數範圍的數字，比較會出錯而被當成「不大於 0」）
  if [ "$pending" != 0 ] || [ "$running" != 0 ]; then
    die "backtest_jobs 有 pending $pending、running $running，等回測結束再部署（⛔ 不留跳過的選項），停止部署（$where）$extra"
  fi
  echo "==> 回測：pending 0、running 0"
}

# ── migration 的函式（T-087；規格見 docs/development-workflow.md「部署腳本：失敗即停」）──

# status_field 輸出 前綴：-migrate 的輸出裡「migrate: 前綴 值」要剛好一行，印出值；沒有或不只一行就回 1
status_field() {
  local n
  n="$(printf '%s\n' "$1" | grep -c "^migrate: $2 ")" || true
  [ "$n" = 1 ] || return 1
  printf '%s\n' "$1" | sed -n "s/^migrate: $2 //p"
}
valid_fp() { [[ "$1" =~ ^[0-9a-f]{64}$ ]]; }
valid_pending() { [[ "$1" =~ ^(-|[0-9]+(,[0-9]+)*)$ ]]; }

# container_state 名稱：印出容器的狀態（不存在就印空字串）；docker 沒回應就回非 0
container_state() {
  timeout -k 5 15 docker ps -a --filter "name=^/$1\$" --format '{{.State}}' 2>/dev/null
}

# migrator_sessions：部署目標的 database 上，application_name 是本次 migrator 的連線數（唯讀；只回筆數）
migrator_sessions() {
  local out
  out="$(timeout -k 5 "$BACKTEST_CHECK_TIMEOUT_SEC" docker exec -e PGOPTIONS="$BACKTEST_PGOPTIONS" "$DB_CONTAINER" \
    psql -U "$DB_USER" -d "$DB_NAME" -X -v ON_ERROR_STOP=1 -qtAc \
    "SELECT count(*) FROM pg_stat_activity WHERE application_name = '$1' AND datname = '$DB_NAME'" 2>/dev/null && printf '#')" || return 1
  out="${out%#}"
  [[ "$out" =~ ^([0-9]+)$'\n'$ ]] || return 1
  printf '%s\n' "${BASH_REMATCH[1]}"
}

# signal_migrator_sessions 函式名稱 application_name：只對本次 migrator、部署目標 database 的 pid 呼叫 pg_cancel_backend／pg_terminate_backend
signal_migrator_sessions() {
  timeout -k 5 "$BACKTEST_CHECK_TIMEOUT_SEC" docker exec "$DB_CONTAINER" \
    psql -U "$DB_USER" -d "$DB_NAME" -X -v ON_ERROR_STOP=1 -qtAc \
    "SELECT count($1(pid)) FROM pg_stat_activity WHERE application_name = '$2' AND datname = '$DB_NAME'" >/dev/null 2>&1
}

# wait_sessions_zero application_name 秒數：每 STOP_POLL_SEC 秒確認一次，歸零就印 0；時間到了印最後的筆數；查不到回 1
wait_sessions_zero() {
  local n waited=0
  n="$(migrator_sessions "$1")" || return 1
  while [ "$n" != 0 ] && [ "$waited" -lt "$2" ]; do
    sleep "$STOP_POLL_SEC"
    waited=$((waited + STOP_POLL_SEC))
    n="$(migrator_sessions "$1")" || return 1
  done
  printf '%s\n' "$n"
}

# confirm_migrator_stopped RUN_ID：正式 migrator 的停止確認（成功、失敗、逾時都做；任何復原動作之前也要先做）。
#   1. 容器：還在跑就 docker stop -t 30，再不停就 docker kill；最後要不存在或已退出。
#   2. DB：本次 application_name 在部署目標 database 的連線數；不是 0 → 等 → pg_cancel_backend → 等 → pg_terminate_backend → 要是 0。
#   ⛔ 不對其他 application_name、其他 database 的連線做任何事。任何一步確認不了就停下、⛔ 不往下做任何復原動作。
confirm_migrator_stopped() {
  local id="$1" name app st step n
  name="stock_trading-migrator-$id"
  app="trading-migrator-$id"
  local manual="需要人工確認 migrator 已停止（容器 $name、application_name $app）；確認之前⛔ 不做任何復原動作"
  echo "==> 停止確認：容器 $name、application_name $app"
  for step in check stop kill; do
    st="$(container_state "$name")" || die "查不到容器狀態（docker 沒有回應），$manual"
    case "$st" in ""|exited|dead) break ;; esac
    case "$step" in
      check) echo "==> 容器還在（$st）：docker stop -t 30"; timeout -k 5 45 docker stop -t 30 "$name" >/dev/null 2>&1 || true ;;
      stop) echo "==> 容器還在（$st）：docker kill"; timeout -k 5 15 docker kill "$name" >/dev/null 2>&1 || true ;;
      kill) die "容器 kill 之後還在（$st），$manual" ;;
    esac
  done
  n="$(wait_sessions_zero "$app" "$STOP_WAIT_SEC")" || die "查不到 migrator 的連線數，$manual"
  if [ "$n" != 0 ]; then
    echo "==> $DB_NAME 上還有 $n 個 $app 的連線：pg_cancel_backend"
    signal_migrator_sessions pg_cancel_backend "$app" || die "pg_cancel_backend 失敗，$manual"
    n="$(wait_sessions_zero "$app" "$CANCEL_WAIT_SEC")" || die "查不到 migrator 的連線數，$manual"
  fi
  if [ "$n" != 0 ]; then
    echo "==> 還有 $n 個：pg_terminate_backend"
    signal_migrator_sessions pg_terminate_backend "$app" || die "pg_terminate_backend 失敗，$manual"
    n="$(wait_sessions_zero "$app" "$STOP_POLL_SEC")" || die "查不到 migrator 的連線數，$manual"
  fi
  [ "$n" = 0 ] || die "terminate 之後還有 $n 個連線，$manual"
  echo "==> 停止確認通過：容器已退出、$DB_NAME 上⛔ 沒有 $app 的連線"
}

# 試跑用的資源（名稱固定帶 RUN_ID）：成功、失敗都刪，刪完確認三者都不存在
TRIAL_NET="stock_trading-trial-$RUN_ID"
TRIAL_PG="stock_trading-trialpg-$RUN_ID"
TRIAL_MIG="stock_trading-trialmig-$RUN_ID"
# 本次建立的資源（T-087 review：只清理本次建立的）。run_trial 開頭先確認三個名稱都⛔ 不存在，之後才註冊 trap、才開始建立；
# 名稱帶本次的 RUN_ID、而且有部署鎖，所以確認之後出現的同名資源就是這一次建立的（建立到一半失敗的也算）。
TRIAL_NET_MADE=0
TRIAL_PG_MADE=0
TRIAL_MIG_MADE=0
trial_cleanup() {
  local left="" c out rm_list=()
  [ "$TRIAL_MIG_MADE" = 1 ] && rm_list+=("$TRIAL_MIG")
  [ "$TRIAL_PG_MADE" = 1 ] && rm_list+=("$TRIAL_PG")
  if [ "${#rm_list[@]}" -gt 0 ]; then
    timeout -k 5 60 docker rm -fv "${rm_list[@]}" >/dev/null 2>&1 || true
  fi
  if [ "$TRIAL_NET_MADE" = 1 ]; then
    timeout -k 5 30 docker network rm "$TRIAL_NET" >/dev/null 2>&1 || true
  fi
  for c in ${rm_list[@]+"${rm_list[@]}"}; do
    if ! out="$(container_state "$c")"; then left="$left $c（查不到）"; elif [ -n "$out" ]; then left="$left $c"; fi
  done
  if [ "$TRIAL_NET_MADE" = 1 ]; then
    if ! out="$(timeout -k 5 15 docker network ls -q --filter "name=^$TRIAL_NET\$" 2>/dev/null)"; then
      left="$left $TRIAL_NET（查不到）"
    elif [ -n "$out" ]; then
      left="$left $TRIAL_NET"
    fi
  fi
  if [ -n "$left" ]; then
    echo "deploy.sh: ⚠️ 試跑的資源沒有刪乾淨：$left（請手動 docker rm -fv／docker network rm）" >&2
    return 1
  fi
  echo "==> 試跑的 container 與網路已刪除"
}
# shellcheck disable=SC2317  # 由 trap EXIT 呼叫
trial_exit_trap() {
  local rc=$?
  trial_cleanup || true
  exit "$rc"
}

# run_trial：停機前試跑（D5）。live 的 schema 與 goose_db_version 的紀錄匯到拋棄式 PostgreSQL（獨立的 internal 網路、⛔ 不開 port、
# 結束就刪），用新 image 在上面跑 -migrate=up。失敗就停下（還沒 down、原服務照常運作）。
run_trial() {
  local stop="停止部署（還沒 down，舊服務照常運作）" dsn out rc tfp tpend i pw c thost tport tuser tdb tssl
  echo "==> 停機前試跑：網路 $TRIAL_NET、PostgreSQL $TRIAL_PG（$TRIAL_PG_IMAGE）"
  # 先確認三個名稱都不存在（存在就停下、⛔ 不清理——那不是這一次建立的）
  for c in "$TRIAL_MIG" "$TRIAL_PG"; do
    out="$(container_state "$c")" || die "查不到試跑容器的狀態（docker 沒有回應），$stop"
    [ -z "$out" ] || die "試跑容器 $c 已經存在（⛔ 不是這一次建立的，⛔ 不清理），$stop"
  done
  out="$(timeout -k 5 15 docker network ls -q --filter "name=^$TRIAL_NET\$" 2>/dev/null)" || die "查不到 docker 網路（docker 沒有回應），$stop"
  [ -z "$out" ] || die "試跑網路 $TRIAL_NET 已經存在（⛔ 不是這一次建立的，⛔ 不清理），$stop"
  trap trial_exit_trap EXIT
  TRIAL_NET_MADE=1
  timeout -k 5 30 docker network create --internal "$TRIAL_NET" >/dev/null 2>&1 || die "建立試跑網路失敗，$stop"
  # 臨時帳密（原裁決）：密碼是這一次產生的亂數，只經環境變數傳給 docker——在子 shell 裡 export（shell 內建、⛔ 不產生程序）
  # 再呼叫 timeout／docker，⛔ 不用 `env KEY=值`（會留在 env 與 timeout 的程序參數裡，/proc 讀得到；T-087 review）。⛔ 不印出來。
  # --internal 網路只擋對外的連線，主機上的程序仍連得到容器，所以⛔ 不用 trust。
  pw="$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')"
  [ "${#pw}" = 32 ] || die "產生試跑的臨時密碼失敗，$stop"
  TRIAL_PG_MADE=1
  if ! ( export POSTGRES_PASSWORD="$pw"
      timeout -k 5 60 docker run -d --name "$TRIAL_PG" --network "$TRIAL_NET" -e POSTGRES_USER=trial -e POSTGRES_DB=trial \
        -e POSTGRES_PASSWORD "$TRIAL_PG_IMAGE" >/dev/null 2>&1 ); then
    die "啟動試跑用 PostgreSQL 失敗（TRIAL_PG_IMAGE=$TRIAL_PG_IMAGE；主機上要先有這個 image），$stop"
  fi
  # 用 TCP 確認（初始化期間的暫時伺服器只聽 unix socket，用 socket 會太早判成 ready）
  for i in $(seq 1 60); do
    if timeout -k 5 10 docker exec "$TRIAL_PG" pg_isready -q -h 127.0.0.1 -U trial -d trial >/dev/null 2>&1; then break; fi
    [ "$i" -lt 60 ] || die "試跑用 PostgreSQL 60 秒內沒有 ready，$stop"
    sleep 1
  done
  # live 的 schema 與版本紀錄（唯讀匯出、直接接到拋棄式 container 還原，⛔ 不落地成檔案）
  if ! timeout -k 5 "$TRIAL_STEP_TIMEOUT_SEC" docker exec -e PGOPTIONS="$DUMP_PGOPTIONS" "$DB_CONTAINER" \
      pg_dump -U "$DB_USER" -d "$DB_NAME" --schema-only --no-owner --no-acl 2>/dev/null \
      | timeout -k 5 "$TRIAL_STEP_TIMEOUT_SEC" docker exec -i "$TRIAL_PG" psql -X -q -v ON_ERROR_STOP=1 -U trial -d trial >/dev/null 2>&1; then
    die "試跑：匯出或還原 live 的 schema 失敗（⛔ 不顯示原始錯誤），$stop"
  fi
  if ! timeout -k 5 "$TRIAL_STEP_TIMEOUT_SEC" docker exec -e PGOPTIONS="$DUMP_PGOPTIONS" "$DB_CONTAINER" \
      pg_dump -U "$DB_USER" -d "$DB_NAME" --data-only --no-owner --no-acl -t public.goose_db_version 2>/dev/null \
      | timeout -k 5 "$TRIAL_STEP_TIMEOUT_SEC" docker exec -i "$TRIAL_PG" psql -X -q -v ON_ERROR_STOP=1 -U trial -d trial >/dev/null 2>&1; then
    die "試跑：匯出或還原 goose_db_version 的紀錄失敗，$stop"
  fi
  timeout -k 5 30 docker exec "$TRIAL_PG" psql -X -q -v ON_ERROR_STOP=1 -U trial -d trial -c "CREATE TABLE t087_trial_target (id int)" >/dev/null 2>&1 \
    || die "試跑：建立目標標記表失敗，$stop"
  # 試跑的 migrator 只帶臨時庫的 DSN；先用**同一組連線參數**確認標記表存在（DSN 指錯就停下）。DSN 由下面這組參數組成；
  # 標記表的確認用 libpq 的 PG* 環境變數（⛔ 不把 DSN 放進容器裡 psql 的程序參數），migrator 用 DATABASE_DSN 環境變數。
  local thost="$TRIAL_PG" tport=5432 tuser=trial tdb=trial tssl=disable
  dsn="postgres://$tuser:$pw@$thost:$tport/$tdb?sslmode=$tssl"
  out="$( export PGHOST="$thost" PGPORT="$tport" PGUSER="$tuser" PGPASSWORD="$pw" PGDATABASE="$tdb" PGSSLMODE="$tssl"
    timeout -k 5 60 docker run --rm --network "$TRIAL_NET" -e PGHOST -e PGPORT -e PGUSER -e PGPASSWORD -e PGDATABASE -e PGSSLMODE \
      "$TRIAL_PG_IMAGE" psql -X -qtAc "SELECT to_regclass('t087_trial_target') IS NOT NULL" 2>/dev/null )" || out=""
  [ "$out" = t ] || die "試跑：用試跑的 DSN 找不到目標標記表 t087_trial_target（DSN 指錯？），$stop"
  TRIAL_MIG_MADE=1
  rc=0
  # shellcheck disable=SC2030,SC2031  # 刻意只在子 shell 裡 export（DSN 含臨時密碼，⛔ 不留在這支腳本的環境）
  out="$( export DATABASE_DSN="$dsn"
    timeout -k 5 "$TRIAL_STEP_TIMEOUT_SEC" docker run --rm --name "$TRIAL_MIG" --network "$TRIAL_NET" -e DATABASE_DRIVER=postgres -e DATABASE_DSN \
      "$NEW_IMAGE" ./trading-backend -migrate=status 2>/dev/null )" || rc=$?
  [ "$rc" = 0 ] || die "試跑：臨時庫的 -migrate=status 失敗（結束碼 $rc），$stop"
  tfp="$(status_field "$out" fingerprint)" || tfp=""
  tpend="$(status_field "$out" pending)" || tpend=""
  if ! { [ "$tfp" = "$BASE_FP" ] && [ "$tpend" = "$BASE_PENDING" ]; }; then
    die "試跑：臨時庫的版本紀錄跟 live 不同（fingerprint ${tfp:0:12}…／${BASE_FP:0:12}…、pending $tpend／$BASE_PENDING；匯出期間有變動？），$stop"
  fi
  rc=0
  # shellcheck disable=SC2030,SC2031  # 同上
  out="$( export DATABASE_DSN="$dsn"
    timeout -k 5 "$TRIAL_STEP_TIMEOUT_SEC" docker run --rm --name "$TRIAL_MIG" --network "$TRIAL_NET" -e DATABASE_DRIVER=postgres -e DATABASE_DSN \
      "$NEW_IMAGE" ./trading-backend -migrate=up -run-id="trial-$RUN_ID" -expect-fingerprint="$BASE_FP" \
      -migrate-lock-timeout="$MIGRATE_LOCK_TIMEOUT" -migrate-statement-timeout="$MIGRATE_STATEMENT_TIMEOUT" -migrate-timeout="${MIGRATE_TIMEOUT_SEC}s" 2>/dev/null )" || rc=$?
  printf '%s\n' "$out" | grep '^migrate: step ' | sed 's/^/  試跑 /' || true
  tpend="$(status_field "$out" "after pending")" || tpend=""
  if ! { [ "$rc" = 0 ] && [ "$tpend" = "-" ]; }; then die "試跑：-migrate=up 沒有通過（結束碼 $rc、之後的 pending ${tpend:-?}），$stop"; fi
  trap - EXIT
  trial_cleanup || die "試跑通過，但試跑的資源沒有刪乾淨，$stop"
  echo "==> 停機前試跑通過：$BASE_PENDING"
}

# backup_db：停機中的備份（D6）。pg_dump -Fc 到 BACKUP_DIR（700），pg_restore -l 確認檔案讀得出來（能不能還原由演練驗證）
# 呼叫端是 `backup_db || die`，set -e 在這裡⛔ 不生效：每一步都要明確檢查。檔名帶本次的 RUN_ID；**原子地拒絕覆寫**（T-087 review）：
#   * .partial 用 noclobber（set -C，O_EXCL）建立：已經存在就失敗、⛔ 不動它；
#   * 正式檔名用 ln -T（hard link；目的檔已經存在時 link(2) 一定失敗、⛔ 不覆寫），⛔ 不用 mv（rename 會覆寫 pg_dump 期間才出現的同名檔）；
#     -T 讓目的路徑是目錄或指向目錄的符號連結時也直接失敗（⛔ 不會把連結建到那個目錄裡；T-087 review）；
#     連結之後確認正式檔就是這次的 .partial（同一個 inode），才刪掉 .partial。
backup_db() {
  local f rc=0 size
  f="$BACKUP_DIR/trading_${RUN_ID}_${BASE_FP:0:12}.dump"
  echo "==> 備份 live DB：$f"
  # T-094：備份前的檢查、建檔與輸出的開檔、收尾、pg_restore -l 的輸入開檔都在有上限的子程序裡（開檔卡住也在計時內）
  fileop backup-precheck '[ ! -e "$1" ] && [ ! -L "$1" ] && [ ! -e "$1.partial" ] && [ ! -L "$1.partial" ]' "$f" 2>/dev/null || rc=$?
  case "$rc" in
    0) ;;
    1) echo "deploy.sh: 備份檔 $f（或 .partial）已經存在，⛔ 不覆蓋" >&2; return 1 ;;
    *) echo "deploy.sh: 檢查備份檔存不存在失敗或逾時（結束碼 $rc）" >&2; return 1 ;;
  esac
  rc=0
  timeout -k 10 "$BACKUP_TIMEOUT_SEC" bash -c "$HK"'
    hk backup-open "$1.partial"
    set -C; umask 077
    exec 3> "$1.partial" || exit 3
    docker exec -e PGOPTIONS="$2" "$3" pg_dump -U "$4" -d "$5" -Fc 2>/dev/null >&3' backup-dump "$f" "$DUMP_PGOPTIONS" "$DB_CONTAINER" "$DB_USER" "$DB_NAME" </dev/null || rc=$?
  if [ "$rc" != 0 ]; then
    case "$rc" in
      3) echo "deploy.sh: 備份檔 $f.partial 已經存在或建立不了，⛔ 不覆寫" >&2 ;;
      124|137) echo "deploy.sh: 備份逾時（${BACKUP_TIMEOUT_SEC} 秒；含建檔與開檔）" >&2; fileop backup-cleanup 'rm -f -- "$1.partial"' "$f" >/dev/null 2>&1 || true ;;
      *) fileop backup-cleanup 'rm -f -- "$1.partial"' "$f" >/dev/null 2>&1 || true ;;
    esac
    return 1
  fi
  rc=0
  # 收尾的最後順便讀大小（T-094 複審：⛔ 另開一次 fileop，那一次的上限沒有算在停機預算裡）
  size="$(fileop backup-finalize '
    [ -s "$1.partial" ] || exit 4
    ln -T -- "$1.partial" "$1" 2>/dev/null || exit 5
    [ "$1" -ef "$1.partial" ] || exit 6
    rm -f -- "$1.partial" && [ ! -e "$1.partial" ] && [ -s "$1" ] || exit 7
    stat -c %s -- "$1" || exit 7' "$f" 2>/dev/null)" || rc=$?
  case "$rc" in
    0) ;;
    4) fileop backup-cleanup 'rm -f -- "$1.partial"' "$f" >/dev/null 2>&1 || true; echo "deploy.sh: 備份檔是空的" >&2; return 1 ;;
    5) fileop backup-cleanup 'rm -f -- "$1.partial"' "$f" >/dev/null 2>&1 || true; echo "deploy.sh: 備份檔 $f 已經存在（pg_dump 期間出現？）或連結失敗，⛔ 不覆寫" >&2; return 1 ;;
    6) fileop backup-cleanup 'rm -f -- "$1.partial"' "$f" >/dev/null 2>&1 || true; echo "deploy.sh: 備份檔 $f 不是這次寫的那一份" >&2; return 1 ;;
    *) echo "deploy.sh: 整理備份檔失敗或逾時（$f，結束碼 $rc）" >&2; return 1 ;;
  esac
  rc=0
  timeout -k 5 "$RESTORE_LIST_TIMEOUT_SEC" bash -c "$HK"'
    hk restore-open "$1"
    exec 0< "$1" || exit 3
    exec docker exec -i "$2" pg_restore -l >/dev/null 2>&1' backup-restore-l "$f" "$DB_CONTAINER" || rc=$?
  if [ "$rc" != 0 ]; then
    case "$rc" in
      124|137) echo "deploy.sh: 備份檔讀不出來（pg_restore -l 逾時 ${RESTORE_LIST_TIMEOUT_SEC} 秒；含開檔）" >&2 ;;
      *) echo "deploy.sh: 備份檔讀不出來（pg_restore -l）" >&2 ;;
    esac
    return 1
  fi
  BACKUP_FILE="$f"
  echo "==> 備份完成：${size:-?} bytes，pg_restore -l 讀得出來"
}

# script_instance：用 DB_CONTAINER／DB_NAME 查實例識別（唯讀；跟 migrator 的 -migrate=status 印的 instance 逐字比對）
script_instance() {
  local out
  out="$(timeout -k 5 "$BACKTEST_CHECK_TIMEOUT_SEC" docker exec -e PGOPTIONS="$BACKTEST_PGOPTIONS" "$DB_CONTAINER" \
    psql -U "$DB_USER" -d "$DB_NAME" -X -v ON_ERROR_STOP=1 -qtAc "$INSTANCE_SQL" 2>/dev/null && printf '#')" || return 1
  out="${out%#}"
  [[ "$out" =~ ^([0-9]+[|][A-Za-z0-9_.-]+[|][0-9]+[|][0-9]{20})$'\n'$ ]] || return 1
  printf '%s\n' "${BASH_REMATCH[1]}"
}
valid_instance() { [[ "$1" =~ ^[0-9]+[|][A-Za-z0-9_.-]+[|][0-9]+[|][0-9]{20}$ ]]; }

# ── 回滾的函式（T-092；規格見 docs/development-workflow.md「部署腳本：失敗即停」的「回滾」）──
declare -A IMG_REPO=() IMG_REF=() CUR_ID=() NEW_ID=() RB_REPO=() RB_ID=() EXPECT_ID=()
RB_RID=""
# 回滾清單記的 DB 狀態（留回滾目標時查的實例識別與版本指紋）
RB_DBINST=""
RB_DBFP=""
DB0_INST=""
DB0_FP=""
MK_KIND=""
MK_PHASE=""
MK_RID=""

# take_lock 停下時的說明：拿部署鎖（flock -n，拿不到就停、⛔ 不等）。鎖跟著程序，結束就放掉
take_lock() {
  command -v flock >/dev/null 2>&1 || die "找不到 flock 指令（util-linux；部署互斥要用），$1"
  exec 9>>"$LOCK_FILE" || die "開不了鎖檔 $LOCK_FILE，$1"
  flock -n 9 || die "另一個 deploy.sh 正在部署或回滾同一個目標（$LOCK_FILE），$1"
}

# resolve_images：由 compose 推出三個服務的 image（⛔ 不寫死 project 名稱）。IMG_REF 是 compose 用的參照
# （沒寫標籤就是 :latest），IMG_REPO 去掉標籤；回滾標籤是 IMG_REPO:rb-<RUN_ID>、IMG_REPO:previous
resolve_images() {
  local svc out last
  for svc in "${RB_SERVICES[@]}"; do
    out="$(timeout -k 5 "$DOCKER_CALL_TIMEOUT_SEC" "${COMPOSE[@]}" config --images "$svc" 2>/dev/null)" || return 1
    [[ "$out" =~ ^[A-Za-z0-9_.:/-]+$ ]] || return 1
    last="${out##*/}"
    if [[ "$last" == *:* ]]; then
      IMG_REPO[$svc]="${out%:*}"
      IMG_REF[$svc]="$out"
    else
      IMG_REPO[$svc]="$out"
      IMG_REF[$svc]="$out:latest"
    fi
  done
}

# image_id 參照或 ID：印出完整的 image ID；不存在、docker 沒回應、格式不對都回 1
image_id() {
  local out
  out="$(timeout -k 5 "$DOCKER_CALL_TIMEOUT_SEC" docker image inspect -f '{{.Id}}' "$1" 2>/dev/null)" || return 1
  [[ "$out" =~ ^sha256:[0-9a-f]{64}$ ]] || return 1
  printf '%s\n' "$out"
}

# tag_to ID 參照：打標籤，再核對參照的 ID 等於 ID
tag_to() {
  timeout -k 5 "$DOCKER_CALL_TIMEOUT_SEC" docker tag "$1" "$2" >/dev/null 2>&1 || return 1
  [ "$(image_id "$2" || true)" = "$1" ]
}

# svc_state 服務：印出「容器 ID 狀態 RestartCount image ID」。容器不存在、不只一個、docker 沒回應時印出原因、回 1
svc_state() {
  local ids n out
  if ! ids="$(timeout -k 5 "$DOCKER_CALL_TIMEOUT_SEC" "${COMPOSE[@]}" ps -a -q "$1" 2>/dev/null)"; then
    echo "查不到容器（docker 沒有回應）"
    return 1
  fi
  n="$(printf '%s' "$ids" | grep -c .)" || true
  case "$n" in
    0) echo "的容器不存在"; return 1 ;;
    1) ;;
    *) echo "有 $n 個容器（預期 1 個）"; return 1 ;;
  esac
  if ! out="$(timeout -k 5 "$DOCKER_CALL_TIMEOUT_SEC" docker inspect -f '{{.State.Status}} {{.RestartCount}} {{.Image}}' "$ids" 2>/dev/null)"; then
    echo "查不到容器狀態（docker 沒有回應）"
    return 1
  fi
  if ! [[ "$out" =~ ^[a-z]+\ [0-9]+\ sha256:[0-9a-f]{64}$ ]]; then
    echo "的容器狀態格式不對"
    return 1
  fi
  printf '%s %s\n' "$ids" "$out"
}

# backend_health 秒數／py_health 秒數：單次確認（都在 backend 容器裡打；python-server 跟人工 D 段相同）
backend_health() {
  timeout -k 5 "$1" "${COMPOSE[@]}" exec -T backend wget -q -T "$1" -O /dev/null http://127.0.0.1:8080/health >/dev/null 2>&1
}
py_health() {
  timeout -k 5 "$1" "${COMPOSE[@]}" exec -T backend wget -q -T "$1" -O /dev/null http://python-server:8001/health >/dev/null 2>&1
}

short_id() { printf '%s' "${1:7:12}"; }
ids_line() {  # ids_line 陣列名稱：「backend xxx、python-server xxx、python-worker xxx」
  local -n arr="$1"
  local svc out=""
  for svc in "${RB_SERVICES[@]}"; do out="$out${out:+、}$svc $(short_id "${arr[$svc]}")"; done
  printf '%s' "$out"
}

# check_live_healthy 停下時的說明：三個服務正在跑的容器都要存在、running、RestartCount 0，backend 與 python-server 的
# /health 都要正常，才能當回滾目標（填 CUR_ID）。⛔ 不把壞掉或沒上線成功的 image 標成回滾目標
check_live_healthy() {
  local svc s cid st rc img
  for svc in "${RB_SERVICES[@]}"; do
    s="$(svc_state "$svc")" || die "回滾目標：$svc $s，⛔ 不打回滾標籤，$1"
    read -r cid st rc img <<<"$s"
    [ "$st" = running ] || die "回滾目標：$svc 的容器是 $st（⛔ 不是 running），⛔ 不打回滾標籤，$1"
    [ "$rc" = 0 ] || die "回滾目標：$svc 的 RestartCount 是 $rc，⛔ 不打回滾標籤，$1"
    CUR_ID[$svc]="$img"
  done
  backend_health "$DOCKER_CALL_TIMEOUT_SEC" || die "回滾目標：backend 的 /health 沒有正常回應，⛔ 不打回滾標籤，$1"
  py_health "$DOCKER_CALL_TIMEOUT_SEC" || die "回滾目標：python-server 的 /health 沒有正常回應，⛔ 不打回滾標籤，$1"
}

# script_fingerprint：用 DB_CONTAINER 唯讀查已套用的版本清單（APPLIED_SQL），印出它的 SHA-256（＝-migrate=status 的 fingerprint）；查不到回 1
script_fingerprint() {
  local out
  out="$(timeout -k 5 "$BACKTEST_CHECK_TIMEOUT_SEC" docker exec -e PGOPTIONS="$BACKTEST_PGOPTIONS" "$DB_CONTAINER" \
    psql -U "$DB_USER" -d "$DB_NAME" -X -v ON_ERROR_STOP=1 -qtAc "$APPLIED_SQL" 2>/dev/null && printf '#')" || return 1
  out="${out%#}"
  [[ "$out" =~ ^(-|[0-9]+(,[0-9]+)*)$'\n'$ ]] || return 1
  printf '%s' "${BASH_REMATCH[1]}" | sha256sum | cut -c1-64
}

# expected_db_fp：一般 --rollback 要核對的版本指紋——套用後的指紋檔跟清單同一個 run_id 時用它，否則用清單記的
expected_db_fp() {
  local lines
  if [ -f "$DB_AFTER_FILE" ] && mapfile -t lines < "$DB_AFTER_FILE" && [ "${#lines[@]}" = 1 ] \
     && [[ "${lines[0]}" =~ ^([A-Za-z0-9_.-]{1,30})\ ([0-9a-f]{64})$ ]] && [ "${BASH_REMATCH[1]}" = "$RB_RID" ]; then
    printf '%s\n' "${BASH_REMATCH[2]}"
  else
    printf '%s\n' "$RB_DBFP"
  fi
}

# check_db_matches：目前 DB 的實例識別與版本指紋都要等於回滾清單記的（套用成功過就是套用後的）；不符或查不到時印出原因、回 1
check_db_matches() {
  local inst fp want
  inst="$(script_instance)" || { echo "查不到目前 DB 的實例識別"; return 1; }
  fp="$(script_fingerprint)" || { echo "查不到目前 DB 的 migration 版本指紋"; return 1; }
  want="$(expected_db_fp)"
  [ "$inst" = "$RB_DBINST" ] || { echo "目前 DB 的實例識別（$inst）跟回滾清單記的（$RB_DBINST）不同"; return 1; }
  [ "$fp" = "$want" ] || { echo "目前 DB 的 migration 版本指紋（${fp:0:12}…）跟預期的（${want:0:12}…）不同"; return 1; }
}

# dbcheck_image：一般 --rollback 查 compose 連到的 DB 要用的 backend image（固定的標籤與 ID，⛔ 不用 latest：回滾改過 latest 之後，
# latest 可能是不認得 -migrate 的舊 image，重試就會被擋；實作複審第五輪）。設定 DBQ_REF／DBQ_ID；
# 那次部署有記下通過 5a 的 image（.deploy-dbcheck 的 run_id 等於清單）就用它，否則用清單的 backend（rb-<run_id>）。標籤不存在或 ID 不符回 1
dbcheck_image() {
  local lines
  if [ -f "$DBCHECK_FILE" ] && mapfile -t lines < "$DBCHECK_FILE" && [ "${#lines[@]}" = 1 ] \
     && [[ "${lines[0]}" =~ ^([A-Za-z0-9_.-]{1,30})\ (sha256:[0-9a-f]{64})$ ]] && [ "${BASH_REMATCH[1]}" = "$RB_RID" ]; then
    DBQ_REF="${RB_REPO[backend]}:dbcheck-$RB_RID"
    DBQ_ID="${BASH_REMATCH[2]}"
  else
    DBQ_REF="${RB_REPO[backend]}:rb-$RB_RID"
    DBQ_ID="${RB_ID[backend]}"
  fi
  [ "$(image_id "$DBQ_REF" || true)" = "$DBQ_ID" ]
}

# compose_db_state：用 compose 的 backend（compose 的 DSN）、但 image 換成 DBQ_REF（暫時的 override 檔，pull_policy never），
# 唯讀跑 -migrate=status，印出「實例識別 版本指紋」。先 grep 執行檔確認認得 -migrate（⛔ 不執行舊的 binary：不解析參數的版本會直接啟動整個服務）；
# 不認得、失敗、逾時、格式不對都回 1（⛔ 不猜）
compose_db_state() {
  local out inst fp rc=0 ov="$SCRIPT_DIR/.deploy-dbcheck-$$.yml"
  local dc=(docker compose -f "$STACK_COMPOSE_FILE" -f "$ov" --project-directory "$PROJECT_DIR")
  printf 'services:\n  backend:\n    image: %s\n    pull_policy: never\n' "$DBQ_REF" > "$ov" 2>/dev/null || { rm -f -- "$ov"; return 1; }
  if timeout -k 5 "$CHECK_CONFIG_TIMEOUT_SEC" "${dc[@]}" run --rm --no-deps -T --entrypoint grep backend -qF migrate-statement-timeout ./trading-backend \
       >/dev/null 2>&1; then
    out="$(timeout -k 5 "$CHECK_CONFIG_TIMEOUT_SEC" "${dc[@]}" run --rm --no-deps -T backend ./trading-backend -migrate=status 2>/dev/null)" || rc=1
  else
    rc=1
  fi
  rm -f -- "$ov" 2>/dev/null || true
  [ "$rc" = 0 ] || return 1
  # 查完再核對一次：查詢期間 DBQ_REF 被改掉的話⛔ 不採信
  [ "$(image_id "$DBQ_REF" || true)" = "$DBQ_ID" ] || return 1
  inst="$(status_field "$out" instance)" || return 1
  fp="$(status_field "$out" fingerprint)" || return 1
  valid_instance "$inst" && valid_fp "$fp" || return 1
  printf '%s %s\n' "$inst" "$fp"
}

# check_compose_db：一般 --rollback 用——compose 的 backend 實際連到的 DB 也要等於回滾清單記的（實作複審第四輪：
# 只查 DB_CONTAINER 的話，compose 的 DSN 改指到別的 DB 時看不出來）；不符或無法確認時印出原因、回 1
check_compose_db() {
  local st inst fp want
  dbcheck_image || { echo "查 DB 用的 backend image $DBQ_REF 不存在或 ID 跟紀錄的 $(short_id "$DBQ_ID") 不同，無法確認 compose 的 backend 實際連到的 DB"; return 1; }
  st="$(compose_db_state)" || { echo "無法確認 compose 的 backend 實際連到的 DB（用 $DBQ_REF 查：image 不認得 -migrate、-migrate=status 失敗或逾時、輸出格式不對）"; return 1; }
  read -r inst fp <<<"$st"
  want="$(expected_db_fp)"
  [ "$inst" = "$RB_DBINST" ] || { echo "compose 的 backend 連到的 DB 實例識別（$inst）跟回滾清單記的（$RB_DBINST）不同"; return 1; }
  [ "$fp" = "$want" ] || { echo "compose 的 backend 連到的 DB 的 migration 版本指紋（${fp:0:12}…）跟預期的（${want:0:12}…）不同"; return 1; }
}

# read_manifest 檔案：驗證回滾清單的格式（run_id 一行＋三個服務各一行、順序固定＋db 一行），填 RB_RID、RB_REPO、RB_ID、RB_DBINST、RB_DBFP；不符回 1
read_manifest() {
  local lines i svc
  [ -f "$1" ] || return 1
  mapfile -t lines < "$1" || return 1
  [ "${#lines[@]}" = 5 ] || return 1
  [ "$(tail -c 1 "$1" | od -An -tx1 | tr -d ' ')" = 0a ] || return 1
  [[ "${lines[0]}" =~ ^run_id\ ([A-Za-z0-9_.-]{1,30})$ ]] || return 1
  RB_RID="${BASH_REMATCH[1]}"
  for i in 0 1 2; do
    svc="${RB_SERVICES[$i]}"
    [[ "${lines[$((i + 1))]}" =~ ^([a-z-]+)\ ([A-Za-z0-9_./:-]+)\ (sha256:[0-9a-f]{64})$ ]] || return 1
    [ "${BASH_REMATCH[1]}" = "$svc" ] || return 1
    RB_REPO[$svc]="${BASH_REMATCH[2]}"
    RB_ID[$svc]="${BASH_REMATCH[3]}"
  done
  [[ "${lines[4]}" =~ ^db\ ([0-9]+[|][A-Za-z0-9_.-]+[|][0-9]+[|][0-9]{20})\ ([0-9a-f]{64})$ ]] || return 1
  RB_DBINST="${BASH_REMATCH[1]}"
  RB_DBFP="${BASH_REMATCH[2]}"
}

# check_manifest_tags：回滾清單的 image 名稱要等於 compose 推出來的、每個 rb-<run_id> 標籤都存在且 ID 等於清單；不符時印出原因、回 1
check_manifest_tags() {
  local svc
  for svc in "${RB_SERVICES[@]}"; do
    if [ "${RB_REPO[$svc]}" != "${IMG_REPO[$svc]}" ]; then
      echo "回滾清單的 $svc image 名稱 ${RB_REPO[$svc]} 跟 compose 推出來的 ${IMG_REPO[$svc]} 不同"
      return 1
    fi
    if [ "$(image_id "${RB_REPO[$svc]}:rb-$RB_RID" || true)" != "${RB_ID[$svc]}" ]; then
      echo "回滾標籤 ${RB_REPO[$svc]}:rb-$RB_RID 不存在或 ID 跟清單不同"
      return 1
    fi
  done
}

# save_rollback_target：pull 之前留回滾目標（CUR_ID 由 check_live_healthy 填）。
#   1. 三個 rb-<RUN_ID> 標籤逐一打、逐一核對；2. 寫清單暫存檔、讀回核對；3. mv -T 原子換上（只有舊的一整組或新的一整組）；
#   4. 改 previous（給人看；--rollback 以清單為準）。任何一步失敗都停下：1～2 失敗時清單是舊的那一組，3 之後是新的一整組
# check_run_id_unused（T-092 複審；T-094 提前到寫 .deploy-last 之前）：RUN_ID ⛔ 不能重用——rb-<RUN_ID> 已經存在、目前的回滾清單就是它、
# 或 .deploy-last 已經是它，都在寫 .deploy-last 與打任何標籤之前停下（否則覆寫到一半失敗時，上一組的 rb- 標籤已經被改掉、清單卻還指著它；
# 寫了 started 也會讓舊清單被當成這一次的）
check_run_id_unused() {
  local stop="停止部署（還沒 pull、還沒 down；⛔ 沒有寫 .deploy-last、⛔ 沒有打標籤）" svc out lrc=0
  for svc in "${RB_SERVICES[@]}"; do
    out="$(timeout -k 5 "$DOCKER_CALL_TIMEOUT_SEC" docker image ls -q --no-trunc "${IMG_REPO[$svc]}:rb-$RUN_ID" 2>/dev/null)" \
      || die "查不到 ${IMG_REPO[$svc]}:rb-$RUN_ID 存不存在（docker 沒有回應），$stop"
    [ -z "$out" ] || die "RUN_ID $RUN_ID 已經用過（${IMG_REPO[$svc]}:rb-$RUN_ID 已經存在），⛔ 不覆寫既有的回滾標籤，$stop"
  done
  if [ -e "$ROLLBACK_FILE" ] && read_manifest "$ROLLBACK_FILE" && [ "$RB_RID" = "$RUN_ID" ]; then
    die "RUN_ID $RUN_ID 已經用過（目前的回滾清單就是它），$stop"
  fi
  read_last || lrc=$?
  case "$lrc" in
    0) [ "$LAST_RID" != "$RUN_ID" ] || die "RUN_ID $RUN_ID 已經用過（.deploy-last 就是它），$stop" ;;
    1) ;;
    *) die "最近一次部署的紀錄 $LAST_FILE 讀不到或讀不懂（⛔ 不猜），請人工查明，$stop" ;;
  esac
}

save_rollback_target() {
  local stop="停止部署（還沒 pull、還沒 down）" svc tmp ok
  for svc in "${RB_SERVICES[@]}"; do
    tag_to "${CUR_ID[$svc]}" "${IMG_REPO[$svc]}:rb-$RUN_ID" \
      || die "打回滾標籤 ${IMG_REPO[$svc]}:rb-$RUN_ID 失敗；回滾清單⛔ 沒有改（仍是上一組），$stop"
  done
  # 發布清單之前重新核對整組 rb- 標籤（逐一打的時候核對過，但前面的可能在打後面的期間被改掉）
  for svc in "${RB_SERVICES[@]}"; do
    [ "$(image_id "${IMG_REPO[$svc]}:rb-$RUN_ID" || true)" = "${CUR_ID[$svc]}" ] \
      || die "重新核對 rb-$RUN_ID 時 $svc 的標籤跟正在跑的 image 不同；回滾清單⛔ 沒有改（仍是上一組），$stop"
  done
  # 回滾清單也記下這時 DB 的實例識別與版本指紋（一般 --rollback 換 image 之前要核對；實作複審第三輪）
  DB0_INST="$(script_instance)" || die "用 DB_CONTAINER 查不到實例識別（留回滾目標時），⛔ 沒有寫回滾清單（仍是上一組），$stop"
  DB0_FP="$(script_fingerprint)" || die "用 DB_CONTAINER 查不到 migration 版本指紋，⛔ 沒有寫回滾清單（仍是上一組），$stop"
  tmp="$ROLLBACK_FILE.$RUN_ID.tmp"
  ok=0
  if { printf 'run_id %s\n' "$RUN_ID"
       for svc in "${RB_SERVICES[@]}"; do printf '%s %s %s\n' "$svc" "${IMG_REPO[$svc]}" "${CUR_ID[$svc]}"; done
       printf 'db %s %s\n' "$DB0_INST" "$DB0_FP"
     } > "$tmp" 2>/dev/null && read_manifest "$tmp" && [ "$RB_RID" = "$RUN_ID" ] && [ "$RB_DBINST" = "$DB0_INST" ] && [ "$RB_DBFP" = "$DB0_FP" ]; then
    ok=1
    for svc in "${RB_SERVICES[@]}"; do [ "${RB_ID[$svc]}" = "${CUR_ID[$svc]}" ] || ok=0; done
  fi
  if [ "$ok" != 1 ] || ! mv -f -T -- "$tmp" "$ROLLBACK_FILE" 2>/dev/null; then
    rm -f -- "$tmp" 2>/dev/null || true
    die "寫回滾清單 $ROLLBACK_FILE 失敗；清單⛔ 沒有改（仍是上一組），$stop"
  fi
  echo "==> 回滾清單：run_id $RUN_ID（$(ids_line CUR_ID)）"
  for svc in "${RB_SERVICES[@]}"; do
    tag_to "${CUR_ID[$svc]}" "${IMG_REPO[$svc]}:previous" \
      || die "改 ${IMG_REPO[$svc]}:previous 失敗（回滾清單已經是這一組，--rollback 以清單為準；previous 只給人看），$stop"
  done
}

# read_marker：讀未完成標記。回 0＝沒有標記；1＝讀得懂（填 MK_KIND、MK_PHASE、MK_RID）；2＝讀不懂（未知的種類或階段、格式不對）
# 內容是一行：deploy stopped|migrating|starting RUN_ID，或 rollback RUN_ID
read_marker() {
  local line out
  MK_KIND=""; MK_PHASE=""; MK_RID=""
  # T-094：讀檔也在有上限的子程序裡（讀不到、逾時都算讀不懂，⛔ 不猜）
  out="$(fileop marker-read '
    if [ ! -e "$1" ] && [ ! -L "$1" ]; then printf none; exit 0; fi
    [ -f "$1" ] && [ -r "$1" ] || exit 2
    [ "$(wc -l < "$1")" = 1 ] || exit 2
    printf "line:"; cat "$1"' "$INCOMPLETE_FILE" 2>/dev/null)" || return 2
  [ "$out" = none ] && return 0
  [[ "$out" == line:* ]] || return 2
  line="${out#line:}"
  if [[ "$line" =~ ^deploy\ (stopped|migrating|starting)\ ([A-Za-z0-9_.-]{1,30})$ ]]; then
    MK_KIND=deploy; MK_PHASE="${BASH_REMATCH[1]}"; MK_RID="${BASH_REMATCH[2]}"
  elif [[ "$line" =~ ^rollback\ ([A-Za-z0-9_.-]{1,30})$ ]]; then
    MK_KIND=rollback; MK_RID="${BASH_REMATCH[1]}"
  else
    return 2
  fi
  return 1
}
marker_desc() { printf '%s' "$MK_KIND${MK_PHASE:+ $MK_PHASE} $MK_RID"; }
# migrating 時的復原順序（T-087 第五節）：先停 migrator、再核對或還原 schema、最後才啟動舊容器
migrating_steps() {
  printf '%s' "照順序處理——1. ./deploy.sh --confirm-migrator-stopped $1（確認 migrator 已停止）；2. 用 -migrate=status 查最後成功的版本、對照實際 schema；3. 不相容或有部分變更就照部署手冊從備份還原到乾淨的 DB；4. 確認舊 image 相容後 ./deploy.sh --rollback --schema-checked $1"
}
# marker_hint：未完成標記存在時的下一步
marker_hint() {
  if [ "$MK_PHASE" = migrating ]; then
    printf 'migration 套到一半，%s' "$(migrating_steps "$MK_RID")"
  else
    printf '先 ./deploy.sh --rollback，或人工確認現況後 ./deploy.sh --clear-incomplete %s' "$MK_RID"
  fi
}

# ── 狀態檔的操作（T-094：每一次都在 timeout -k 2 FILE_OP_TIMEOUT_SEC 底下的子程序裡做，逾時算失敗）──
# 測試掛鉤：DEPLOY_TEST_HOOK 有值時，子程序在固定的位置呼叫它（scripts/test-deploy-sh.sh 用；正式使用⛔ 不要設）
HK='hk() { if [ -n "${DEPLOY_TEST_HOOK:-}" ]; then "$DEPLOY_TEST_HOOK" "$@"; fi; }; '
# fileop 位置 腳本 參數…：$0 是位置名稱、$1… 是參數；stdin 是 /dev/null
fileop() {
  local point="$1" script="$2"; shift 2
  timeout -k 2 "$FILE_OP_TIMEOUT_SEC" bash -c "$HK$script" "$point" "$@" </dev/null
}
# write_line 位置 檔案 內容：先寫暫存檔、mv -T 原子換上，再讀回核對；失敗（含逾時）回 1。mv 成功、讀回逾時時檔案已經換上——呼叫端要照實際內容處理
write_line() {
  local tmp="$2.$RUN_ID.tmp"
  if fileop "$1" 'printf "%s\n" "$3" > "$1" && hk "$0-before-mv" "$2" && mv -f -T -- "$1" "$2" && hk "$0-after-mv" "$2" && [ "$(cat "$2")" = "$3" ]' \
       "$tmp" "$2" "$3" 2>/dev/null; then
    return 0
  fi
  fileop "$1-cleanup" 'rm -f -- "$1"' "$tmp" >/dev/null 2>&1 || true
  return 1
}
# write_marker 內容：未完成標記
write_marker() { write_line marker "$INCOMPLETE_FILE" "$1"; }
clear_marker() {
  fileop marker-clear 'rm -f -- "$1"; [ ! -e "$1" ] && [ ! -L "$1" ]' "$INCOMPLETE_FILE" 2>/dev/null
}
# clear_own_marker：只刪內容是這一次 RUN_ID 的部署標記（別的 RUN_ID、讀不懂都⛔ 不動）；down 之前寫入失敗時用（T-094）
clear_own_marker() {
  fileop marker-clear-own '
    hk "$0" "$1"
    l="$(cat "$1" 2>/dev/null)" || exit 0
    case "$l" in "deploy stopped $2"|"deploy migrating $2"|"deploy starting $2") rm -f -- "$1" ;; esac
    exit 0' "$INCOMPLETE_FILE" "$RUN_ID" >/dev/null 2>&1 || true
}

# ── 接手指令（T-094：一律依當下實際的未完成標記，⛔ 不依停在哪一步推定）──
DOWNED=0
takeover_hint() {
  local rc=0
  read_marker || rc=$?
  case "$rc" in
    0) if [ "$DOWNED" = 1 ]; then
         printf '⚠️ 已經 down 過，但⛔ 沒有未完成標記：請人工查明現況（docker compose -f compose.yml --project-directory "%s" ps -a）' "$PROJECT_DIR"
       else
         printf '⛔ 沒有未完成標記：還沒 down、服務照常運作，不用恢復'
       fi ;;
    2) printf '未完成標記 %s 讀不到或讀不懂：請人工查明（⛔ 不猜）' "$INCOMPLETE_FILE" ;;
    *) if [ "$MK_RID" != "$RUN_ID" ]; then
         # T-094 複審：⛔ 不是這一次寫的標記——⛔ 不提示 --clear-incomplete／--rollback（會刪掉或照別輪的清單處理），保留標記、人工查明
         printf '⚠️ 未完成標記 %s ⛔ 不是這一次（%s）寫的：⛔ 不要動它（⛔ 不要 --clear-incomplete、⛔ 不要 --rollback），先人工查明是誰、哪一輪寫的與目前的服務狀態（docker compose -f compose.yml --project-directory "%s" ps -a）' \
           "$(marker_desc)" "$RUN_ID" "$PROJECT_DIR"
         return 0
       fi
       case "$MK_KIND/$MK_PHASE" in
         deploy/migrating)
           if [ "$DOWNED" = 1 ]; then
             printf '接手（未完成標記 %s）：%s' "$(marker_desc)" "$(migrating_steps "$MK_RID")"
           else
             printf '接手（未完成標記 %s；還沒 down、⛔ 沒有動 DB，服務仍跑舊 image）：1. ./deploy.sh --confirm-migrator-stopped %s；2. 用 -migrate=status 確認版本指紋等於回滾清單記的基準；3. ./deploy.sh --rollback --schema-checked %s（快速路徑：只改回 latest、⛔ 不重建）。⛔ 不能用 --clear-incomplete' \
               "$(marker_desc)" "$MK_RID" "$MK_RID"
           fi ;;
         deploy/stopped)
           if [ "$DOWNED" = 1 ]; then
             printf '接手（未完成標記 %s）：./deploy.sh --rollback' "$(marker_desc)"
           else
             printf '接手（未完成標記 %s；還沒 down、服務沒有動過）：./deploy.sh --clear-incomplete %s' "$(marker_desc)" "$MK_RID"
           fi ;;
         *) printf '接手（未完成標記 %s）：./deploy.sh --rollback' "$(marker_desc)" ;;
       esac ;;
  esac
}
# down 之前寫未完成標記失敗（含「已換檔、讀回逾時」）：先刪掉這一次可能寫進去的標記，再依實際標記給接手指令
die_pre_down_marker() {
  clear_own_marker
  die "寫不進未完成標記 $INCOMPLETE_FILE（或寫入逾時），$1。$(takeover_hint)"
}

# ── 最近一次部署的紀錄與部署紀錄（T-094）──
LAST_RID=""
LAST_STAGE=""
# read_last：讀 .deploy-last。0＝讀得懂（填 LAST_RID、LAST_STAGE）；1＝不存在；2＝讀不懂或讀不到
read_last() {
  local out
  LAST_RID=""; LAST_STAGE=""
  out="$(fileop last-read 'if [ ! -e "$1" ] && [ ! -L "$1" ]; then printf none; exit 0; fi; printf "line:"; cat "$1"' "$LAST_FILE" 2>/dev/null)" || return 2
  [ "$out" = none ] && return 1
  [[ "$out" =~ ^line:run_id\ ([A-Za-z0-9_.-]{1,30})\ (started|manifest|done)$ ]] || return 2
  LAST_RID="${BASH_REMATCH[1]}"; LAST_STAGE="${BASH_REMATCH[2]}"
}
write_last() { write_line last "$LAST_FILE" "run_id $RUN_ID $1"; }
# history_append 事件…：追加一行「時刻 RUN_ID 事件」；失敗回 1（呼叫端決定要不要停）
history_append() {
  local line
  line="$(TZ="$DEPLOY_TZ" date '+%Y-%m-%dT%H:%M:%S%:z') $RUN_ID $*"
  fileop history 'umask 077; printf "%s\n" "$2" >> "$1" && tail -n 200 "$1" | grep -xF -- "$2" >/dev/null' "$HISTORY_FILE" "$line" 2>/dev/null
}

# ── 停機預算與可部署時段（T-094；規格見 development-workflow.md「部署閘門、回滾清單的歸屬與部署後驗證」）──
# 停機預算：最後一次時段判斷到「最終檢查通過（含排程器已啟動）」，每一步的硬上限（含 timeout -k 的寬限）加總
ceil_div() { echo $(( ($1 + $2 - 1) / $2 )); }
# 停止確認裡一段等待的上限：第一次查詢＋⌈W／P⌉ 輪 ×（P＋查詢上限）（wait_sessions_zero 在累計等待 < W 時再等一輪）
wait_bound() { local q=$((BACKTEST_CHECK_TIMEOUT_SEC + 5)); echo $(( q + $(ceil_div "$1" "$STOP_POLL_SEC") * (STOP_POLL_SEC + q) )); }
budget_base() {
  local f=$((FILE_OP_TIMEOUT_SEC + 2)) d=$((DOCKER_CALL_TIMEOUT_SEC + 5))
  # 寫標記 2 次（down 前、up 前）＋down＋up＋readiness＋排程器＋python-server＋三個服務的狀態（各 compose ps 與 inspect）
  echo $(( 2 * f + DOWN_TIMEOUT_SEC + 10 + UP_TIMEOUT_SEC + 10 + READY_TIMEOUT_SEC + 10 + SCHED_READY_TIMEOUT_SEC + 10 + PY_READY_TIMEOUT_SEC + 10 + 6 * d ))
}
budget_stop_confirm() {
  local q=$((BACKTEST_CHECK_TIMEOUT_SEC + 5))
  # 容器狀態 3 次（container_state 的上限 15＋5）＋docker stop（45＋5）＋docker kill（15＋5）＋cancel、terminate＋三段等待
  echo $(( 3 * 20 + 50 + 20 + 2 * q + $(wait_bound "$STOP_WAIT_SEC") + $(wait_bound "$CANCEL_WAIT_SEC") + $(wait_bound "$STOP_POLL_SEC") ))
}
budget_mig() {
  local f=$((FILE_OP_TIMEOUT_SEC + 2)) q=$((BACKTEST_CHECK_TIMEOUT_SEC + 5))
  # 多出的狀態檔操作 5 次＋down 後查實例＋pg_dump＋pg_restore -l＋正式套用＋停止確認＋套用後讀狀態、查實例與指紋
  echo $(( $(budget_base) + 5 * f + q + BACKUP_TIMEOUT_SEC + 10 + RESTORE_LIST_TIMEOUT_SEC + 5 + MIGRATE_OUTER_TIMEOUT_SEC + 10 + $(budget_stop_confirm) + CHECK_CONFIG_TIMEOUT_SEC + 5 + 2 * q ))
}
now_epoch() { date +%s; }
hms() { TZ="$DEPLOY_TZ" date -d "@$1" '+%H:%M:%S'; }
WIN_D1=(); WIN_D2=(); WIN_S=(); WIN_E=(); WIN_DL=(); WIN_AC=(); WIN_TXT=()
# parse_windows：拆 DEPLOY_WINDOWS；格式不對回 1（⛔ 不猜）
parse_windows() {
  local parts p re='^([1-7])-([1-7]) ([0-9]{4})-([0-9]{4}) ([0-9]{4})( after_close)?$' t
  WIN_D1=(); WIN_D2=(); WIN_S=(); WIN_E=(); WIN_DL=(); WIN_AC=(); WIN_TXT=()
  IFS=';' read -r -a parts <<<"$DEPLOY_WINDOWS"
  [ "${#parts[@]}" -ge 1 ] || return 1
  for p in "${parts[@]}"; do
    [[ "$p" =~ $re ]] || return 1
    [ "${BASH_REMATCH[1]}" -le "${BASH_REMATCH[2]}" ] || return 1
    for t in "${BASH_REMATCH[3]}" "${BASH_REMATCH[4]}" "${BASH_REMATCH[5]}"; do
      [ $((10#${t:0:2})) -le 23 ] && [ $((10#${t:2:2})) -le 59 ] || return 1
    done
    [ $((10#${BASH_REMATCH[3]})) -le $((10#${BASH_REMATCH[4]})) ] && [ $((10#${BASH_REMATCH[4]})) -le $((10#${BASH_REMATCH[5]})) ] || return 1
    WIN_D1+=("${BASH_REMATCH[1]}"); WIN_D2+=("${BASH_REMATCH[2]}"); WIN_S+=("${BASH_REMATCH[3]}"); WIN_E+=("${BASH_REMATCH[4]}")
    WIN_DL+=("${BASH_REMATCH[5]}"); WIN_AC+=("${BASH_REMATCH[6]:+1}"); WIN_TXT+=("$p")
  done
}
# win_at 日期 HHMM 秒：那一天那個時刻的 epoch（DEPLOY_TZ）
win_at() { TZ="$DEPLOY_TZ" date -d "$1 ${2:0:2}:${2:2:2}:$3" +%s; }
# after_close 的結果：AC_STATE＝ok／不成立的原因；只有當下落在帶 after_close 的時段裡才查（ac_refresh）
AC_STATE=""
ac_refresh() {
  local now dow ymd i need=0 out rc=0
  AC_STATE=""
  now="$(now_epoch)"; read -r dow ymd <<<"$(TZ="$DEPLOY_TZ" date -d "@$now" '+%u %F')"
  for i in "${!WIN_TXT[@]}"; do
    [ -n "${WIN_AC[$i]}" ] || continue
    if [ "$dow" -lt "${WIN_D1[$i]}" ] || [ "$dow" -gt "${WIN_D2[$i]}" ]; then continue; fi
    [ "$now" -ge "$(win_at "$ymd" "${WIN_S[$i]}" 00)" ] && [ "$now" -le "$(win_at "$ymd" "${WIN_E[$i]}" 59)" ] && need=1
  done
  [ "$need" = 1 ] || return 0
  db_query "$AFTER_CLOSE_SQL" || rc=$?
  if [ "$rc" != 0 ]; then AC_STATE="查不到收盤批次的狀態（結束碼 $rc）"; return 0; fi
  out="$DBQ_OUT"
  case "$out" in
    $'success|true|success|true|0\n'|$'skipped|true|success|true|0\n') AC_STATE=ok ;;
    *) AC_STATE="收盤批次不成立（最新一輪 daily_close|結束|緊接的 sr_zone_verify|結束|重疊或之後的其他輪＝${out%$'\n'}）" ;;
  esac
}
# window_check 模式 預算：mode＝start（開始前：在某一段內）、mig（5b 有待套用的 migration：現在＋預算 ≤ 恢復期限）、
#   final（down 前的最後判斷：只讀時鐘；現在＋寫標記上限 ≤ 結束的 :59、現在＋預算 ≤ 恢復期限）。after_close 用之前查好的 AC_STATE。
#   回 0＝放行；WIN_MSG 是判斷的說明
WIN_MSG=""
window_check() {
  local mode="$1" budget="$2" now dow ymd i st en dl f=$((FILE_OP_TIMEOUT_SEC + 2)) ok why="" latest
  WIN_MSG=""
  now="$(now_epoch)"; read -r dow ymd <<<"$(TZ="$DEPLOY_TZ" date -d "@$now" '+%u %F')"
  for i in "${!WIN_TXT[@]}"; do
    if [ "$dow" -lt "${WIN_D1[$i]}" ] || [ "$dow" -gt "${WIN_D2[$i]}" ]; then continue; fi
    st="$(win_at "$ymd" "${WIN_S[$i]}" 00)"; en="$(win_at "$ymd" "${WIN_E[$i]}" 59)"; dl="$(win_at "$ymd" "${WIN_DL[$i]}" 00)"
    if [ "$now" -lt "$st" ] || [ "$now" -gt "$en" ]; then continue; fi
    latest=$((en - f)); [ $((dl - budget)) -lt "$latest" ] && latest=$((dl - budget))
    ok=1
    if [ -n "${WIN_AC[$i]}" ] && [ "$AC_STATE" != ok ]; then ok=0; why="$why；時段「${WIN_TXT[$i]}」：${AC_STATE:-收盤批次還沒查}"; fi
    case "$mode" in
      mig|final) if [ "$((now + budget))" -gt "$dl" ]; then ok=0; why="$why；時段「${WIN_TXT[$i]}」：現在＋停機預算 ${budget} 秒會超過恢復期限 ${WIN_DL[$i]:0:2}:${WIN_DL[$i]:2:2}（最晚 $(hms "$latest") 要 down）"; fi ;;
    esac
    if [ "$mode" = final ] && [ "$((now + f))" -gt "$en" ]; then ok=0; why="$why；時段「${WIN_TXT[$i]}」：時段尾端要預留寫標記的 ${f} 秒（最晚 $(hms "$latest") 要 down）"; fi
    if [ "$ok" = 1 ]; then
      WIN_MSG="時段「${WIN_TXT[$i]}」（現在 $(hms "$now")；停機預算 ${budget} 秒，最晚 $(hms "$latest") 要 down）"
      return 0
    fi
  done
  WIN_MSG="現在 $(hms "$now")（星期 $dow）不在可部署時段${why:-（DEPLOY_WINDOWS＝$DEPLOY_WINDOWS）}"
  return 1
}
# preflight 用：印出目前的時段判斷與兩條路徑最晚可停機的時點（⛔ 不因時段失敗）
window_report() {
  local b0 b1
  b0="$(budget_base)"; b1="$(budget_mig)"
  echo "==> 停機預算：沒有 migration ${b0} 秒、有 migration ${b1} 秒"
  if window_check final "$b0"; then echo "==> 時段（沒有 migration）：$WIN_MSG"; else echo "==> ⚠️ 時段（沒有 migration）：$WIN_MSG"; fi
  if window_check final "$b1"; then echo "==> 時段（有 migration）：$WIN_MSG"; else echo "==> ⚠️ 時段（有 migration）：$WIN_MSG"; fi
}

# ── 工作表與 backend 的 log（T-094；規格見 development-workflow.md「部署閘門、回滾清單的歸屬與部署後驗證」）──
DEPLOY_PGOPTIONS=""
# db_query SQL：唯讀查詢（timezone 是 DEPLOY_TZ），成功時把原始輸出（含結尾的換行）放進 DBQ_OUT；失敗回 docker／timeout 的結束碼
DBQ_OUT=""
db_query() {
  local out rc=0
  DBQ_OUT=""
  out="$(timeout -k 5 "$BACKTEST_CHECK_TIMEOUT_SEC" docker exec -e PGOPTIONS="$DEPLOY_PGOPTIONS" "$DB_CONTAINER" \
    psql -U "$DB_USER" -d "$DB_NAME" -X -v ON_ERROR_STOP=1 -qtAc "$1" 2>/dev/null && printf '#')" || rc=$?
  [ "$rc" = 0 ] || return "$rc"
  DBQ_OUT="${out%#}"
}
# check_jobs 階段 [補充說明]：job_runs ⛔ 沒有 running、四張工作表⛔ 沒有 pending／running。查不到、逾時、格式不對都停下；⛔ 不可略過
check_jobs() {
  local where="$1" extra="${2:-}" out rc=0 names
  db_query "$JOBS_CHECK_SQL" || rc=$?
  out="$DBQ_OUT"
  case "$rc" in
    0) ;;
    124|137) die "查排程與工作表逾時（${BACKTEST_CHECK_TIMEOUT_SEC} 秒），停止部署（$where）$extra" ;;
    *) die "查排程與工作表失敗（結束碼 $rc；⛔ 不顯示原始錯誤），停止部署（$where）$extra" ;;
  esac
  [[ "$out" =~ ^([0-9]+)[|]([0-9]+)[|]([0-9]+)[|]([0-9]+)[|]([0-9]+)$'\n'$ ]] || die "查排程與工作表的輸出格式不對，停止部署（$where）$extra"
  if [ "${BASH_REMATCH[1]}" != 0 ]; then
    if db_query "$JOBS_RUNNING_SQL"; then names="$DBQ_OUT"; else names="（列不出名稱）"; fi
    die "job_runs 有 ${BASH_REMATCH[1]} 筆 running（${names%$'\n'}），等它結束再部署（卡住的紀錄見 docs/development-workflow.md「live 排程失敗的唯讀查證」；⛔ 不可略過），停止部署（$where）$extra"
  fi
  if [ "${BASH_REMATCH[2]}${BASH_REMATCH[3]}${BASH_REMATCH[4]}${BASH_REMATCH[5]}" != 0000 ]; then
    die "工作表還有 pending／running（chip_sync_jobs ${BASH_REMATCH[2]}、market_backfill_jobs ${BASH_REMATCH[3]}、sr_scoring_train_jobs ${BASH_REMATCH[4]}、sr_evaluation_jobs ${BASH_REMATCH[5]}），等它結束再部署（⛔ 不可略過），停止部署（$where）$extra"
  fi
  echo "==> 排程與工作表：job_runs running 0、四張工作表 pending／running 0"
}
# backend_cid：compose 的 backend 容器 ID（剛好一個；查不到回 1）
backend_cid() {
  local ids
  ids="$(timeout -k 5 "$DOCKER_CALL_TIMEOUT_SEC" "${COMPOSE[@]}" ps -q backend 2>/dev/null)" || return 1
  [[ "$ids" =~ ^[A-Za-z0-9_]+$ ]] || return 1
  printf '%s\n' "$ids"
}
# check_start_failed_log 階段 [補充說明]：正在跑的 backend 最近 DEPLOY_LOG_LOOKBACK 的 log ⛔ 沒有 job_runs start failed
# （開始紀錄寫不進去、工作照跑，工作表看不到）；讀不到 log 也停下；⛔ 不可略過
check_start_failed_log() {
  local where="$1" extra="${2:-}" cid out hits
  cid="$(backend_cid)" || die "查不到 backend 的容器（讀 log 用），停止部署（$where）$extra"
  out="$(timeout -k 5 "$DOCKER_CALL_TIMEOUT_SEC" docker logs --since "$DEPLOY_LOG_LOOKBACK" "$cid" 2>&1)" \
    || die "讀不到 backend 最近 $DEPLOY_LOG_LOOKBACK 的 log，停止部署（$where）$extra"
  hits="$(printf '%s\n' "$out" | grep -F -- "$LOG_START_FAILED" | grep -o '"job":"[^"]*"' | sed 's/"job":"\(.*\)"/\1/' | sort -u | tr '\n' ' ')" || true
  if has_str "$out" "$LOG_START_FAILED"; then
    die "backend 最近 $DEPLOY_LOG_LOOKBACK 的 log 有 $LOG_START_FAILED（${hits:-job 不明}）：那一輪⛔ 沒有寫進 job_runs、工作表看不到，要人工確認已經結束（⛔ 不可略過），停止部署（$where）$extra"
  fi
  echo "==> backend 最近 $DEPLOY_LOG_LOOKBACK 的 log：⛔ 沒有 $LOG_START_FAILED"
}

# ── 部署後驗證用的讀取（T-094；規格見 development-workflow.md「部署閘門、回滾清單的歸屬與部署後驗證」）──
# env_hash 容器ID：容器 Config.Env 裡「compose 交給 backend 的鍵」（ENV_KEYS，preflight 用 config_env_keys 讀一次）的完整項目排序後的 SHA-256（⛔ 不印出值）。
# T-094 複審：每個項目用 {{json .}} 印成一行（值內的換行是 \n），多行值的後續行⛔ 不會被略過；compose 的 null（只寫鍵名、shell 沒設定）在容器裡是沒有 = 的項目
ENV_TEMPLATE='{{range .Config.Env}}{{json .}}{{println}}{{end}}'
# 兩邊都是 JSON 字串，但跳脫方式不同（compose 把 < > & 寫成 \u003c 等，docker 的 {{json}} 照原字），所以鍵名一律先解碼再比對（T-094 第四輪複審）。
# JSON_AWK：jstr（取出開頭那個 JSON 字串的原始內容）、jdec（解碼，含 \uXXXX 與代理對，輸出 UTF-8 位元組；awk 要用 LC_ALL=C 跑）、
# canon（把解碼後的 \ 與換行再寫成 \\、\n，一個鍵一行）
JSON_AWK='
function hexv(h,   i, v) { v = 0; h = tolower(h); for (i = 1; i <= 4; i++) v = v * 16 + index("0123456789abcdef", substr(h, i, 1)) - 1; return v }
function u8(c) {
  if (c < 128) return sprintf("%c", c)
  if (c < 2048) return sprintf("%c%c", 192 + int(c / 64), 128 + c % 64)
  if (c < 65536) return sprintf("%c%c%c", 224 + int(c / 4096), 128 + int(c / 64) % 64, 128 + c % 64)
  return sprintf("%c%c%c%c", 240 + int(c / 262144), 128 + int(c / 4096) % 64, 128 + int(c / 64) % 64, 128 + c % 64)
}
function jstr(s,   i, n, c) {
  n = length(s)
  for (i = 2; i <= n; i++) { c = substr(s, i, 1); if (c == "\\") { i++; continue }; if (c == "\"") return substr(s, 2, i - 2) }
  return ""
}
function jdec(s,   o, i, n, c, cp, lo) {
  o = ""; n = length(s)
  for (i = 1; i <= n; i++) {
    c = substr(s, i, 1)
    if (c != "\\") { o = o c; continue }
    i++; c = substr(s, i, 1)
    if (c == "n") o = o "\n"; else if (c == "t") o = o "\t"; else if (c == "r") o = o "\r"
    else if (c == "b") o = o "\b"; else if (c == "f") o = o "\f"
    else if (c == "u") {
      cp = hexv(substr(s, i + 1, 4)); i += 4
      if (cp >= 55296 && cp < 56320 && substr(s, i + 1, 2) == "\\u") {
        lo = hexv(substr(s, i + 3, 4))
        if (lo >= 56320 && lo < 57344) { cp = 65536 + (cp - 55296) * 1024 + (lo - 56320); i += 6 }
      }
      o = o u8(cp)
    } else o = o c
  }
  return o
}
function canon(s,   o, i, c) {
  o = ""
  for (i = 1; i <= length(s); i++) { c = substr(s, i, 1); if (c == "\\") o = o "\\\\"; else if (c == "\n") o = o "\\n"; else o = o c }
  return o
}
'
# config_env_keys：compose 解析後 backend 的 environment 有哪些鍵（T-094 第二輪複審 P3：⛔ 不自己解析 .env——
#   dotenv 的寫法很多（引號跨行、\' 跳脫、KEY: value、export、只寫鍵名時繼承 shell 的同名變數），只有 compose 自己的解析算數）。
#   範圍是 compose 交給容器的全部設定：兩個 env_file 加上 compose.yml 的 environment（部署期間都⛔ 不會變）；image 本身的 ENV 不算。
#   第四輪複審：讀 config --format json（YAML 會省略含冒號的鍵的引號，flag:mode 會被截成 flag）。JSON 的縮排固定：
#   services 2 格、backend 4 格、environment 6 格、鍵 8 格；值都是字串或 null，一個鍵一行。輸出在記憶體裡處理，只取鍵名（⛔ 不印、⛔ 不存值）
CFG_KEYS_AWK='
/^  "/ { sv = ($0 ~ /^  "services": [{]/); be = 0; env = 0; next }
sv && /^    "/ { be = ($0 ~ /^    "backend": [{]/); env = 0; next }
sv && be && /^      "/ { env = ($0 ~ /^      "environment": [{][ \t]*$/); next }
sv && be && env && /^        "/ { k = canon(jdec(jstr(substr($0, 9)))); if (k != "") print k }
'
config_env_keys() {
  local out
  out="$(timeout -k 5 "$CHECK_CONFIG_TIMEOUT_SEC" "${COMPOSE[@]}" config --format json 2>/dev/null)" || return 1
  printf '%s\n' "$out" | LC_ALL=C awk "$JSON_AWK$CFG_KEYS_AWK"
}
# ENV_PICK_AWK：第一個輸入是鍵（canon 過），第二個是 docker 的 {{json .}} 項目；印出鍵在清單裡的項目（照原樣，給雜湊用）
ENV_PICK_AWK='
NR == FNR { k[$0] = 1; next }
/^"/ { d = jdec(jstr($0)); i = index(d, "="); if (i) d = substr(d, 1, i - 1); if (canon(d) in k) print }
'
ENV_KEYS=""
env_hash() {
  local keys="$ENV_KEYS" out
  [ -n "$keys" ] || return 1
  out="$(timeout -k 5 "$DOCKER_CALL_TIMEOUT_SEC" docker inspect -f "$ENV_TEMPLATE" "$1" 2>/dev/null)" || return 1
  printf '%s\n' "$out" | LC_ALL=C awk "$JSON_AWK$ENV_PICK_AWK" <(printf '%s\n' "$keys") - | LC_ALL=C sort | sha256sum | cut -c1-64
}
UI_ENTRY_RE='index-[A-Za-z0-9_-]*\.js'
# ui_entry_served：backend 回的 / 引用的入口檔名；ui_entry_built：build 目錄的 dist/index.html 引用的入口檔名
ui_entry_served() {
  local t="$DOCKER_CALL_TIMEOUT_SEC"
  local page
  page="$(timeout -k 5 "$t" "${COMPOSE[@]}" exec -T backend wget -q -T "$t" -O - http://127.0.0.1:8080/ 2>/dev/null)" || return 1
  [[ "$page" =~ $UI_ENTRY_RE ]] || return 1
  printf '%s\n' "${BASH_REMATCH[0]}"
}
ui_entry_built() {
  local page
  page="$(fileop ui-entry 'cat -- "$1"' "$PROJECT_DIR/backend/internal/ui/dist/index.html" 2>/dev/null)" || return 1
  [[ "$page" =~ $UI_ENTRY_RE ]] || return 1
  printf '%s\n' "${BASH_REMATCH[0]}"
}

# post_verify：部署後驗證（最終檢查通過之後）。不成立的項目放進 VFAIL、只警告的放進 VWARN（⛔ 不停下、⛔ 不回滾）
VFAIL=(); VWARN=(); ENV1=""; UI_S=""; UI_B=""
post_verify() {
  local cid out n fp want q rc=0 jobs bt svc
  VFAIL=(); VWARN=()
  echo "==> 部署後驗證"
  if [ "$BASE_PENDING" != "-" ]; then want="$after_fp"; else want="$BASE_FP"; fi
  if ! cid="$(backend_cid)"; then
    VFAIL+=("查不到新 backend 的容器")
  elif ! out="$(timeout -k 5 "$DOCKER_CALL_TIMEOUT_SEC" docker logs "$cid" 2>&1)"; then
    VFAIL+=("讀不到新 backend 的 log")
  else
    n="$(printf '%s\n' "$out" | grep -cE -- "$LOG_CONFIG_BAD" || true)"
    [ "$n" = 0 ] || VFAIL+=("backend 的 log 有 $n 行設定錯誤（config contract violated／config load failed）")
    n="$(printf '%s\n' "$out" | grep -ci -- panic || true)"
    [ "$n" = 0 ] || VFAIL+=("backend 的 log 有 $n 行 panic")
    if ! has_str "$out" "$LOG_REDIS_OK"; then
      if has_str "$out" "$LOG_REDIS_OFF"; then VWARN+=("Redis 停用（log 是「$LOG_REDIS_OFF」）")
      else VFAIL+=("backend 的 log ⛔ 沒有 $LOG_REDIS_OK"); fi
    fi
    fp="$(printf '%s\n' "$out" | grep -F -- "$LOG_SCHEMA_OK" | grep -o '"fingerprint":"[0-9a-f]*"' | tail -1 | sed 's/.*:"\(.*\)"/\1/')" || true
    if [ -z "$fp" ]; then VFAIL+=("backend 的 log ⛔ 沒有 $LOG_SCHEMA_OK")
    elif [ "$fp" != "$want" ]; then VFAIL+=("schema 檢查的版本指紋 ${fp:0:12}… 跟這次部署後的 ${want:0:12}… 不同"); fi
    has_str "$out" "$LOG_ORPHAN_FAILED" && VFAIL+=("backend 的 log 有「$LOG_ORPHAN_FAILED」：被中斷的排程可能仍顯示為 running")
    has_str "$out" "$LOG_ORPHAN_ABORTED" && VFAIL+=("backend 的 log 有「$LOG_ORPHAN_ABORTED」：這次重啟回收了殘留的 running")
    ENV1="$(env_hash "$cid")" || ENV1=""
    if [ -z "$ENV1" ]; then VFAIL+=("讀不到新 backend 的設定（Config.Env）")
    elif [ "$ENV1" != "$ENV0" ]; then VFAIL+=("compose 交給 backend 的設定（.env 等）在容器裡的值跟部署前不同（雜湊 ${ENV0:0:12}… → ${ENV1:0:12}…）"); fi
  fi
  UI_B="$(ui_entry_built)" || UI_B=""
  UI_S="$(ui_entry_served)" || UI_S=""
  if [ -z "$UI_B" ]; then VFAIL+=("讀不到 build 目錄的前端入口（backend/internal/ui/dist/index.html）")
  elif [ "$UI_S" != "$UI_B" ]; then VFAIL+=("backend 回的前端入口 ${UI_S:-（讀不到）} 不是這一版的 $UI_B"); fi
  # 被這次重啟中斷的排程：啟動時回收把殘留的 running 改成 aborted（之後再查工作表會是全零），直接查回收的結果
  q="SELECT count(*) || '|' || coalesce(string_agg(job_name || '@' || to_char(started_at, 'MM-DD HH24:MI'), ',' ORDER BY id), '-') FROM job_runs WHERE status = 'aborted' AND error = '$JOB_ABORTED_ERROR' AND finished_at >= to_timestamp($DOWN_AT)"
  db_query "$q" || rc=$?
  out="$DBQ_OUT"
  if [ "$rc" != 0 ] || ! [[ "$out" =~ ^([0-9]+)[|](.*)$'\n'$ ]]; then VFAIL+=("查不到這次重啟回收的排程紀錄")
  elif [ "${BASH_REMATCH[1]}" != 0 ]; then VFAIL+=("這次重啟中斷了 ${BASH_REMATCH[1]} 筆排程（被回收成 aborted：${BASH_REMATCH[2]}）"); fi
  rc=0; db_query "$JOBS_CHECK_SQL" || rc=$?
  jobs="$DBQ_OUT"
  bt="$(timeout -k 5 "$BACKTEST_CHECK_TIMEOUT_SEC" docker exec -e PGOPTIONS="$BACKTEST_PGOPTIONS" "$DB_CONTAINER" \
    psql -U "$DB_USER" -d "$DB_NAME" -X -v ON_ERROR_STOP=1 -qtAc "$BACKTEST_CHECK_SQL" 2>/dev/null)" || rc=1
  if [ "$rc" != 0 ] || [ "$jobs" != $'0|0|0|0|0\n' ] || [ "$bt" != '0|0' ]; then
    VWARN+=("工作表不是全零或查不到（job_runs／四張工作表 ${jobs%$'\n'}、回測 ${bt:-?}；服務已經在跑，排程可能剛好觸發）")
  fi
  if ! { read_manifest "$ROLLBACK_FILE" && [ "$RB_RID" = "$RUN_ID" ]; }; then
    VFAIL+=("回滾清單不是這一次的（run_id ${RB_RID:-讀不懂}）")
  else
    for svc in "${RB_SERVICES[@]}"; do
      [ "${RB_ID[$svc]}" = "${CUR_ID[$svc]}" ] || VFAIL+=("回滾清單的 $svc 目標 $(short_id "${RB_ID[$svc]}") 不是部署前在跑的 $(short_id "${CUR_ID[$svc]}")")
    done
  fi
  for v in ${VWARN[@]+"${VWARN[@]}"}; do echo "==> ⚠️ $v"; done
}
# print_summary：固定格式的摘要（可以直接貼回計畫書）
print_summary() {
  local svc mig
  if [ "$BASE_PENDING" != "-" ]; then mig="套用 $BASE_PENDING（版本指紋 ${BASE_FP:0:12}… → ${after_fp:0:12}…）"; else mig="⛔ 沒有待套用的（版本指紋 ${BASE_FP:0:12}…）"; fi
  echo "==> 摘要（T-094）"
  echo "  run_id：$RUN_ID"
  echo "  git：$GIT0 → $(git -C "$PROJECT_DIR" rev-parse --short HEAD 2>/dev/null || echo '?')"
  for svc in "${RB_SERVICES[@]}"; do echo "  $svc：$(short_id "${CUR_ID[$svc]}") → $(short_id "${NEW_ID[$svc]}")"; done
  echo "  migration：$mig"
  echo "  compose 設定鍵的雜湊：${ENV0:0:12} → ${ENV1:0:12}"
  echo "  前端入口：${UI_S:-?}（build 目錄 ${UI_B:-?}）"
  echo "  回滾清單：run_id $RUN_ID（$(ids_line CUR_ID)）"
  echo "  時段：${OUTSIDE_REASON:+時段外部署（$OUTSIDE_REASON）}${OUTSIDE_REASON:-$WIN_MSG}"
  echo "  部署後驗證：$([ "${#VFAIL[@]}" = 0 ] && echo 通過 || echo "${#VFAIL[@]} 項不成立")、警告 ${#VWARN[@]} 項"
}

# wait_backend_ready 動作 提示：backend readiness（「container 內打 /health 拿到成功回應」而且「RestartCount 是 0」）。
# 上限是**總截止時間**（READY_TIMEOUT_SEC），⛔ 不是檢查次數：每個 docker 呼叫都用 timeout 包住，
# 單次上限取 READY_REQUEST_TIMEOUT_SEC 與剩餘時間較小的那個；wget 自己也帶 -T。
# 請求卡住或回應緩慢時，最多超過總上限約 1 秒（SECONDS 的精度），⛔ 不會在截止之後才回報成功。
wait_backend_ready() {
  local what="$1" hint="$2" deadline t checks=0 cid restarts
  echo "==> 等 backend ready（最多 ${READY_TIMEOUT_SEC} 秒）"
  deadline=$((SECONDS + READY_TIMEOUT_SEC))
  remaining() {
    local r=$((deadline - SECONDS))
    [ "$r" -gt 0 ] || r=0
    if [ "$r" -gt "$1" ]; then echo "$1"; else echo "$r"; fi
  }
  while :; do
    t="$(remaining "$READY_REQUEST_TIMEOUT_SEC")"
    [ "$t" -gt 0 ] || break
    checks=$((checks + 1))
    cid="$(timeout -k 5 "$t" "${COMPOSE[@]}" ps -q backend 2>/dev/null || true)"
    if [ -n "$cid" ]; then
      t="$(remaining "$READY_REQUEST_TIMEOUT_SEC")"
      [ "$t" -gt 0 ] || break
      restarts="$(timeout -k 5 "$t" docker inspect -f '{{.RestartCount}}' "$cid" 2>/dev/null || echo "?")"
      if [ "$restarts" != "0" ] && [ "$restarts" != "?" ]; then
        die "backend 重啟過（RestartCount $restarts），${what}失敗；看 log：docker compose logs --tail 200 backend（⛔ 沒有自動回滾）。$(hint_text "$hint")"
      fi
      t="$(remaining "$READY_REQUEST_TIMEOUT_SEC")"
      [ "$t" -gt 0 ] || break
      if timeout -k 5 "$t" "${COMPOSE[@]}" exec -T backend wget -q -T "$t" -O /dev/null http://127.0.0.1:8080/health >/dev/null 2>&1; then
        # 成功回應之後再確認一次：沒有重啟過、而且還在截止時間之內
        t="$(remaining "$READY_REQUEST_TIMEOUT_SEC")"
        [ "$t" -gt 0 ] || break
        restarts="$(timeout -k 5 "$t" docker inspect -f '{{.RestartCount}}' "$cid" 2>/dev/null || echo "?")"
        if [ "$restarts" = "0" ] && [ "$SECONDS" -le "$deadline" ]; then
          echo "==> backend ready：/health 正常、RestartCount 0（第 $checks 次確認）"
          return 0
        fi
        [ "$restarts" = "?" ] || die "backend 重啟過（RestartCount $restarts），${what}失敗（⛔ 沒有自動回滾）。$(hint_text "$hint")"
      fi
    fi
    t="$(remaining "$READY_INTERVAL_SEC")"
    [ "$t" -gt 0 ] || break
    sleep "$t"
  done
  die "等了 ${READY_TIMEOUT_SEC} 秒 backend 還沒 ready（確認 $checks 次），${what}失敗；看 log：docker compose logs --tail 200 backend（⛔ 沒有自動回滾）。$(hint_text "$hint")"
}

# wait_scheduler 動作 提示（T-094）：/health 只確認 DB 連得上、可能比排程器先成功；新容器的 log 出現 scheduler started
# （所有 cron 註冊完、cron.Start() 之後才印）才算恢復，同時 cron register failed 要是 0。總上限 SCHED_READY_TIMEOUT_SEC，每個呼叫都有 -k
wait_scheduler() {
  local what="$1" hint="$2" deadline t cid out r
  echo "==> 等 backend 的排程器啟動（最多 ${SCHED_READY_TIMEOUT_SEC} 秒）"
  deadline=$((SECONDS + SCHED_READY_TIMEOUT_SEC))
  while :; do
    r=$((deadline - SECONDS)); [ "$r" -gt 0 ] || break
    t="$DOCKER_CALL_TIMEOUT_SEC"; [ "$t" -le "$r" ] || t="$r"
    cid="$(timeout -k 5 "$t" "${COMPOSE[@]}" ps -q backend 2>/dev/null || true)"
    r=$((deadline - SECONDS)); [ "$r" -gt 0 ] || break
    t="$DOCKER_CALL_TIMEOUT_SEC"; [ "$t" -le "$r" ] || t="$r"
    if [[ "$cid" =~ ^[A-Za-z0-9_]+$ ]] && out="$(timeout -k 5 "$t" docker logs "$cid" 2>&1)"; then
      if has_str "$out" "$LOG_CRON_FAILED"; then
        die "backend 的 log 有 $LOG_CRON_FAILED（排程註冊失敗），${what}失敗（⛔ 沒有自動回滾）。$(hint_text "$hint")"
      fi
      if has_str "$out" "$LOG_SCHED_STARTED"; then
        echo "==> 排程器已啟動：log 有 $LOG_SCHED_STARTED、⛔ 沒有 $LOG_CRON_FAILED"
        return 0
      fi
    fi
    r=$((deadline - SECONDS)); [ "$r" -gt 0 ] || break
    t=2; [ "$t" -le "$r" ] || t="$r"
    sleep "$t"
  done
  die "等了 ${SCHED_READY_TIMEOUT_SEC} 秒 backend 的 log 還沒有 $LOG_SCHED_STARTED（排程器沒有啟動），${what}失敗；看 log：docker compose logs --tail 200 backend（⛔ 沒有自動回滾）。$(hint_text "$hint")"
}

# 提示是 $TAKEOVER 時，失敗那一刻才依實際標記產生接手指令（T-094 複審：成功路徑⛔ 不先讀標記，讀標記的上限⛔ 不在停機預算裡）
TAKEOVER='@takeover'
hint_text() { if [ "$1" = "$TAKEOVER" ]; then takeover_hint; else printf '%s' "$1"; fi; }
# final_check 動作 提示：部署與回滾共用的最終檢查（EXPECT_ID 是三個服務預期的 image ID）。
#   backend readiness → 排程器已啟動（T-094）→ python-server 的 /health（總上限 PY_READY_TIMEOUT_SEC）→ 三個容器都 running、RestartCount 0、image 等於預期。
# 失敗就停下（帶提示）；⛔ 不做其他動作
final_check() {
  local what="$1" hint="$2" deadline r t svc s cid st rc img
  wait_backend_ready "$what" "$hint"
  wait_scheduler "$what" "$hint"
  echo "==> 等 python-server ready（最多 ${PY_READY_TIMEOUT_SEC} 秒）"
  deadline=$((SECONDS + PY_READY_TIMEOUT_SEC))
  while :; do
    r=$((deadline - SECONDS))
    [ "$r" -gt 0 ] || die "等了 ${PY_READY_TIMEOUT_SEC} 秒 python-server 的 /health 還沒正常（從 backend 容器打），${what}失敗；看 log：docker compose logs --tail 200 python-server（⛔ 沒有自動回滾）。$(hint_text "$hint")"
    t="$READY_REQUEST_TIMEOUT_SEC"; [ "$t" -le "$r" ] || t="$r"
    if py_health "$t"; then break; fi
    r=$((deadline - SECONDS))
    [ "$r" -gt 0 ] || continue
    t="$READY_INTERVAL_SEC"; [ "$t" -le "$r" ] || t="$r"
    sleep "$t"
  done
  echo "==> python-server ready：/health 正常"
  for svc in "${RB_SERVICES[@]}"; do
    s="$(svc_state "$svc")" || die "$svc $s，${what}失敗（⛔ 沒有自動回滾）。$(hint_text "$hint")"
    read -r cid st rc img <<<"$s"
    [ "$st" = running ] || die "$svc 的容器是 $st（⛔ 不是 running），${what}失敗（⛔ 沒有自動回滾）。$(hint_text "$hint")"
    [ "$rc" = 0 ] || die "$svc 重啟過（RestartCount $rc），${what}失敗；看 log：docker compose logs --tail 200 $svc（⛔ 沒有自動回滾）。$(hint_text "$hint")"
    [ "$img" = "${EXPECT_ID[$svc]}" ] || die "$svc 的容器跑的 image $(short_id "$img") 不是預期的 $(short_id "${EXPECT_ID[$svc]}")，${what}失敗（⛔ 沒有自動回滾）。$(hint_text "$hint")"
  done
  echo "==> 最終檢查通過：三個容器都 running、RestartCount 0、image 是 $(ids_line EXPECT_ID)"
}

# preflight_rollback：--preflight 的唯讀檢查（⛔ 不拿鎖、⛔ 不打標籤、⛔ 不寫檔）
preflight_rollback() {
  local rc=0 svc warn=""
  read_marker || rc=$?
  case "$rc" in
    1) die "上一次的 $(marker_desc) 沒有完成（未完成標記 $INCOMPLETE_FILE）：$(marker_hint)；preflight 沒有通過" ;;
    2) die "未完成標記 $INCOMPLETE_FILE 讀不懂（⛔ 不猜），請人工查明；preflight 沒有通過" ;;
  esac
  resolve_images || die "推不出三個服務的 image 名稱（docker compose config --images），preflight 沒有通過"
  check_live_healthy "preflight 沒有通過"
  # 部署時回滾清單要記的 DB 狀態：現在就查一次（換檔前在 live 上驗證 APPLIED_SQL 查得到）
  DB0_INST="$(script_instance)" || die "用 DB_CONTAINER 查不到 DB 的實例識別，preflight 沒有通過"
  DB0_FP="$(script_fingerprint)" || die "用 DB_CONTAINER 查不到 migration 版本指紋（APPLIED_SQL），preflight 沒有通過"
  echo "==> DB：實例識別 $DB0_INST、migration 版本指紋 ${DB0_FP:0:12}…"
  echo "==> 回滾目標：部署時會把正在跑的 image 標成 rb-<RUN_ID> 與 previous（$(ids_line CUR_ID)）"
  if [ ! -e "$ROLLBACK_FILE" ]; then
    echo "==> ⚠️ 還沒有回滾清單（第一次用這版 deploy.sh 部署時才會建立；在那之前 --rollback ⛔ 沒有目標）"
  elif ! read_manifest "$ROLLBACK_FILE"; then
    echo "==> ⚠️ 回滾清單 $ROLLBACK_FILE 讀不懂：--rollback 現在⛔ 不能用（下一次部署會換上新的一整組）"
  elif ! warn="$(check_manifest_tags)"; then
    echo "==> ⚠️ $warn：--rollback 現在⛔ 不能用（下一次部署會換上新的一整組）"
  else
    echo "==> 目前的回滾清單：run_id $RB_RID（$(ids_line RB_ID)）"
    if warn="$(check_db_matches)"; then
      echo "==> DB 核對（DB_CONTAINER）：實例識別與 migration 版本指紋都跟回滾清單記的相同；compose 的 backend 實際連到的 DB 還沒核對（preflight ⛔ 不跑 compose，一般 --rollback 時才核對）"
    else
      echo "==> ⚠️ $warn：一般 --rollback 會被擋下，要人工核對 schema 後用 --rollback --schema-checked $RB_RID"
    fi
    for svc in "${RB_SERVICES[@]}"; do
      if [ "$(image_id "${RB_REPO[$svc]}:previous" || true)" != "${RB_ID[$svc]}" ]; then
        echo "==> ⚠️ ${RB_REPO[$svc]}:previous 跟回滾清單不一致（--rollback 以清單為準；人工回滾改用 rb-$RB_RID）"
      fi
    done
  fi
}

# current_line：三個服務目前的狀態（唯讀；給人看）
current_line() {
  local svc s cid st rc img out=""
  for svc in "${RB_SERVICES[@]}"; do
    if s="$(svc_state "$svc")"; then read -r cid st rc img <<<"$s"; out="$out${out:+、}$svc $st $(short_id "$img")"
    else out="$out${out:+、}$svc $s"; fi
  done
  printf '%s' "$out"
}

# do_rollback：./deploy.sh --rollback [--schema-checked RUN_ID | --run-id RUN_ID]。照回滾清單把三個服務換回上一版（⛔ 不碰 DB、⛔ 不回退 git）
do_rollback() {
  local stop="停止回滾（⛔ 沒有改任何標籤、⛔ 沒有 up）" svc s cid st rc img fast=1 mrc=0 why
  take_lock "$stop"
  echo "==> 回滾：部署鎖 $LOCK_FILE"
  resolve_images || die "推不出三個服務的 image 名稱（docker compose config --images），$stop"
  [ -e "$ROLLBACK_FILE" ] || die "沒有回滾清單 $ROLLBACK_FILE（還沒用這版 deploy.sh 部署過？），$stop；改用部署手冊的人工程序"
  read_manifest "$ROLLBACK_FILE" || die "回滾清單 $ROLLBACK_FILE 讀不懂（格式不對），$stop；請人工查明"
  why="$(check_manifest_tags)" || die "$why，$stop"
  echo "==> 回滾清單：run_id $RB_RID（$(ids_line RB_ID)）"
  read_marker || mrc=$?
  if [ -n "$SCHEMA_CHECKED" ]; then
    # 人工核對過 schema 之後的回滾：RUN_ID 要等於回滾清單；標記要不是沒有、就是讀得懂而且同一個 RUN_ID（任何階段）
    if [ "$SCHEMA_CHECKED" != "$RB_RID" ]; then
      die "--schema-checked $SCHEMA_CHECKED 跟回滾清單的 run_id $RB_RID 不同（未完成標記⛔ 沒有改），$stop"
    fi
    case "$mrc" in
      0) ;;
      2) die "未完成標記 $INCOMPLETE_FILE 讀不懂（未知的種類或階段、格式不對；原標記⛔ 沒有改），$stop；請人工查明" ;;
      1) [ "$MK_RID" = "$RB_RID" ] || die "未完成標記（$(marker_desc)）的 RUN_ID 跟回滾清單的 $RB_RID 不同（原標記⛔ 沒有改），$stop；請人工查明" ;;
    esac
    echo "==> --schema-checked：在部署鎖內再做一次停止確認（⛔ 不核對 DB：由操作者核對過）"
    confirm_migrator_stopped "$SCHEMA_CHECKED"
  else
    case "$mrc" in
      0) ;;
      2) die "未完成標記 $INCOMPLETE_FILE 讀不懂（未知的種類或階段、格式不對；原標記⛔ 沒有改），$stop；請人工查明" ;;
      1) if [ "$MK_PHASE" = migrating ]; then
           die "上一次部署的 migration 套到一半（deploy migrating $MK_RID）：⛔ 不換 image。$(migrating_steps "$MK_RID")（未完成標記⛔ 沒有改）"
         fi ;;
    esac
  fi
  if [ "$mrc" = 1 ] && [ "$MK_RID" != "$RB_RID" ]; then
    die "未完成標記（$(marker_desc)）的 RUN_ID 跟回滾清單的 $RB_RID 不同（原標記⛔ 沒有改），$stop；請人工查明"
  fi
  # T-094：回滾清單的歸屬。有未完成標記時以標記為準（復原優先權，上面已核對標記＝清單）；--schema-checked／--run-id 視同明確指定；
  # 其他情況只接受「.deploy-last 是清單的 run_id、而且停在 manifest 或 done」——部署在留回滾目標之前就停下時，⛔ 不在不知情時退回更舊的版本
  if [ -n "$RB_RUN_ID" ]; then
    [ "$RB_RUN_ID" = "$RB_RID" ] || die "--run-id $RB_RUN_ID 跟回滾清單的 run_id $RB_RID 不同，$stop"
    echo "==> --run-id $RB_RUN_ID：明確指定這份回滾清單（⛔ 不看最近一次部署的紀錄）"
  elif [ -z "$SCHEMA_CHECKED" ] && [ "$mrc" = 0 ]; then
    local lrc=0 fact
    read_last || lrc=$?
    if ! { [ "$lrc" = 0 ] && [ "$LAST_RID" = "$RB_RID" ] && { [ "$LAST_STAGE" = manifest ] || [ "$LAST_STAGE" = "done" ]; }; }; then
      case "$lrc" in
        0) if [ "$LAST_STAGE" = started ]; then fact="最近一次部署 $LAST_RID 停在留回滾目標之前（.deploy-last 是 started）"
           else fact="最近一次部署 $LAST_RID 的紀錄跟回滾清單 $RB_RID 不同"; fi ;;
        1) fact="沒有最近一次部署的紀錄（$LAST_FILE 不存在：換上這一版 deploy.sh 之後還沒部署過）" ;;
        *) fact="最近一次部署的紀錄 $LAST_FILE 讀不到或讀不懂" ;;
      esac
      die "$fact；回滾清單是 $RB_RID 的，目標是 $(ids_line RB_ID)；三個服務目前：$(current_line)。真的要退回 $RB_RID 之前的版本，用 ./deploy.sh --rollback --run-id $RB_RID，$stop"
    fi
  fi
  # 一般回滾：改任何標籤之前，目前 DB 的實例識別與版本指紋要等於回滾清單記的（套用成功過就是套用後的）。
  # 腳本（DB_CONTAINER）與 compose 的 backend（compose 的 DSN）兩邊都要核對：只查一邊的話，另一邊指到別的 DB 時看不出來。
  # 不符或無法確認：⛔ 不換 image，改走人工核對（實作複審第三、四輪）
  if [ -z "$SCHEMA_CHECKED" ]; then
    local manual="請人工核對 compose 的 DSN 與 schema（-migrate=status、實際的表與欄位），確認舊 image 相容之後 ./deploy.sh --rollback --schema-checked $RB_RID"
    why="$(check_db_matches)" || die "$why：⛔ 不換 image（未完成標記⛔ 沒有改）。$manual"
    why="$(check_compose_db)" || die "$why：⛔ 不換 image（未完成標記⛔ 沒有改）。$manual"
    echo "==> DB 核對：腳本與 compose 的 backend 看到的 DB，實例識別與 migration 版本指紋都跟回滾清單記的相同"
  fi
  # 第一次改 latest 之前就寫標記：回滾做到一半失敗時，下一次部署會被擋住、⛔ 不會把半回滾的狀態存成回滾目標
  write_marker "rollback $RB_RID" || die "寫不進未完成標記 $INCOMPLETE_FILE，$stop"
  for svc in "${RB_SERVICES[@]}"; do
    if ! s="$(svc_state "$svc")"; then fast=0; break; fi
    read -r cid st rc img <<<"$s"
    # 快速路徑只限三個都 running、RestartCount 0、image 等於清單；重啟過的容器要重建，RestartCount 才會歸零
    if [ "$st" != running ] || [ "$rc" != 0 ] || [ "$img" != "${RB_ID[$svc]}" ]; then fast=0; break; fi
  done
  local undone="回滾沒有完成（未完成標記 rollback $RB_RID 保留，下一次部署會被擋下）；查明之後可以再跑 ./deploy.sh --rollback"
  for svc in "${RB_SERVICES[@]}"; do
    tag_to "${RB_ID[$svc]}" "${IMG_REF[$svc]}" || die "把 ${IMG_REF[$svc]} 改回清單的 ID 失敗；$undone"
  done
  echo "==> latest 已改回回滾清單的 image"
  if [ "$fast" = 1 ]; then
    echo "==> 三個容器都已經在跑回滾清單的 image：只改 latest、⛔ 不重建"
  else
    echo "==> up -d --no-build --force-recreate"
    compose up -d --no-build --force-recreate || die "up 失敗；服務可能有部分是停的。$undone"
  fi
  for svc in "${RB_SERVICES[@]}"; do EXPECT_ID[$svc]="${RB_ID[$svc]}"; done
  final_check "回滾" "$undone"
  clear_marker || die "回滾的最終檢查通過，但刪不掉未完成標記 $INCOMPLETE_FILE；確認後 ./deploy.sh --clear-incomplete $RB_RID"
  echo "==> 回滾完成：三個服務都是回滾清單 run_id $RB_RID 的 image（⛔ 沒有動 DB）"
  echo "==> ⚠️ build 目錄還在新的 commit：下一次部署之前，先在 $DEPLOY_BRANCH 上 revert 那次變更，否則會再部署同一版"
}

# do_clear：./deploy.sh --clear-incomplete RUN_ID。人工確認現況之後解除未完成標記（⛔ 不碰容器與標籤）
do_clear() {
  local stop="⛔ 沒有解除標記" mrc=0 svc s cid st rc img
  take_lock "$stop"
  read_marker || mrc=$?
  case "$mrc" in
    0) die "沒有未完成標記（$INCOMPLETE_FILE），⛔ 不需要解除" ;;
    2) die "未完成標記 $INCOMPLETE_FILE 讀不懂（未知的種類或階段、格式不對），$stop；請人工查明" ;;
  esac
  if [ "$MK_PHASE" = migrating ]; then
    die "migration 套到一半（deploy migrating $MK_RID）：⛔ 不能用 --clear-incomplete 解除（會繞過停止確認與 schema 核對）。$(migrating_steps "$MK_RID")"
  fi
  [ "$MK_RID" = "$CLEAR_ID" ] || die "未完成標記是「$(marker_desc)」，RUN_ID 跟 $CLEAR_ID 不同，$stop"
  echo "==> 三個服務目前的狀態（唯讀）"
  for svc in "${RB_SERVICES[@]}"; do
    if s="$(svc_state "$svc")"; then
      read -r cid st rc img <<<"$s"
      echo "  $svc：$st、RestartCount $rc、image $(short_id "$img")"
    else
      echo "  $svc：$s"
    fi
  done
  clear_marker || die "刪不掉未完成標記 $INCOMPLETE_FILE"
  echo "==> 已解除未完成標記（$(marker_desc)）"
}

# ── 1. preflight（都在 git pull 之前）────────────────────────
# T-094：一般部署在 preflight 的第一步就拿部署鎖、整個部署都持有（.deploy-last 不會被同時啟動的另一次部署蓋掉）；--preflight ⛔ 不拿鎖
if [ "$OP" = deploy ]; then
  take_lock "停止部署（還沒 pull、還沒 down）"
  echo "==> 部署鎖：$LOCK_FILE（run_id $RUN_ID）"
  echo "==> ⚠️ 部署期間⛔ 不從前端或 API 手動觸發排程與回測（工作表的檢查擋不住最後一次檢查之後才開始的工作）"
fi
echo "==> preflight"
# 查回測用的 DB 設定：佔位值或空字串、不允許的字元 → 停下（⛔ 不呼叫 docker；值會拼進 docker 的參數）
for kv in "DB_CONTAINER=$DB_CONTAINER" "DB_USER=$DB_USER" "DB_NAME=$DB_NAME"; do
  k="${kv%%=*}"
  v="${kv#*=}"
  case "$v" in
    ""|your-postgres-container|your-db-user) die "先填 $k（deploy.sh 開頭的「要填的值」），停止部署（還沒 pull、還沒 down）" ;;
  esac
  [[ "$v" =~ ^[A-Za-z0-9_.-]+$ ]] || die "$k 只能用英數與 _.-，停止部署（還沒 pull、還沒 down）"
done
[[ "$BACKTEST_CHECK_TIMEOUT_SEC" =~ ^[1-9][0-9]*$ ]] || die "BACKTEST_CHECK_TIMEOUT_SEC 要是正整數，停止部署（還沒 pull、還沒 down）"
for kv in "MIGRATE_TIMEOUT_SEC=$MIGRATE_TIMEOUT_SEC" "MIGRATE_OUTER_TIMEOUT_SEC=$MIGRATE_OUTER_TIMEOUT_SEC" "TRIAL_STEP_TIMEOUT_SEC=$TRIAL_STEP_TIMEOUT_SEC" \
  "BACKUP_TIMEOUT_SEC=$BACKUP_TIMEOUT_SEC" "STOP_WAIT_SEC=$STOP_WAIT_SEC" "CANCEL_WAIT_SEC=$CANCEL_WAIT_SEC" "STOP_POLL_SEC=$STOP_POLL_SEC"; do
  [[ "${kv#*=}" =~ ^[1-9][0-9]*$ ]] || die "${kv%%=*} 要是正整數，停止部署（還沒 pull、還沒 down）"
done
if ! { [[ "$MIGRATE_LOCK_TIMEOUT" =~ ^[1-9][0-9]*(ms|s|m)$ ]] && [[ "$MIGRATE_STATEMENT_TIMEOUT" =~ ^[1-9][0-9]*(ms|s|m|h)$ ]]; }; then
  die "MIGRATE_LOCK_TIMEOUT／MIGRATE_STATEMENT_TIMEOUT 的格式不對（例如 5s、10m），停止部署（還沒 pull、還沒 down）"
fi
[[ "$TRIAL_PG_IMAGE" =~ ^[A-Za-z0-9_.:/@-]+$ ]] || die "TRIAL_PG_IMAGE 的格式不對，停止部署（還沒 pull、還沒 down）"
[[ "$RUN_ID" =~ ^[A-Za-z0-9_.-]{1,30}$ ]] || die "RUN_ID 的格式不對，停止部署（還沒 pull、還沒 down）"
if [ "$OP" = confirm ]; then
  valid_run_id "$CONFIRM_ONLY" || die "RUN_ID 的格式不對"
  command -v timeout >/dev/null 2>&1 || die "找不到 timeout 指令（coreutils）"
  # T-092：跟部署、回滾拿同一把鎖（⛔ 不跟它們同時操作 migrator 與 DB 連線）
  take_lock "⛔ 沒有做停止確認"
  confirm_migrator_stopped "$CONFIRM_ONLY"
  exit 0
fi
# --rollback／--clear-incomplete（T-092）⛔ 不查 BACKUP_DIR、git、回測與 JWT：回滾要在最糟的情況下也能用，設定沒變
if [ "$OP" = deploy ] || [ "$OP" = preflight ]; then
  case "$BACKUP_DIR" in /path/to/*|"") die "先填 BACKUP_DIR（deploy.sh 開頭的「要填的值」），停止部署（還沒 pull、還沒 down）" ;; esac
  if ! { [ -d "$BACKUP_DIR" ] && [ -w "$BACKUP_DIR" ]; }; then die "BACKUP_DIR=$BACKUP_DIR 不存在或不能寫入，停止部署（還沒 pull、還沒 down）"; fi
  [ "$(stat -c %a "$BACKUP_DIR")" = 700 ] || die "BACKUP_DIR 的權限必須是 700，停止部署（還沒 pull、還沒 down）"
fi
if ! { [[ "$DOCKER_CALL_TIMEOUT_SEC" =~ ^[1-9][0-9]*$ ]] && [[ "$PY_READY_TIMEOUT_SEC" =~ ^[1-9][0-9]*$ ]]; }; then
  die "DOCKER_CALL_TIMEOUT_SEC／PY_READY_TIMEOUT_SEC 要是正整數，停止（還沒 pull、還沒 down）"
fi
# T-094：狀態檔的上限（所有操作都會用到）
[[ "$FILE_OP_TIMEOUT_SEC" =~ ^[1-9][0-9]*$ ]] || die "FILE_OP_TIMEOUT_SEC 要是正整數，停止（還沒 pull、還沒 down）"
[[ "$DEPLOY_TZ" =~ ^[A-Za-z_]+(/[A-Za-z_]+)*$ ]] || die "DEPLOY_TZ 的格式不對（例如 Asia/Taipei），停止（還沒 pull、還沒 down）"
DEPLOY_PGOPTIONS="$BACKTEST_PGOPTIONS -c timezone=$DEPLOY_TZ"
# T-094：部署閘門的設定（--rollback 等其他操作⛔ 不查：回滾要在最糟的情況下也能用）
if [ "$OP" = deploy ] || [ "$OP" = preflight ]; then
  for kv in "DOWN_TIMEOUT_SEC=$DOWN_TIMEOUT_SEC" "UP_TIMEOUT_SEC=$UP_TIMEOUT_SEC" "SCHED_READY_TIMEOUT_SEC=$SCHED_READY_TIMEOUT_SEC" \
    "READY_TIMEOUT_SEC=$READY_TIMEOUT_SEC" "BACKUP_TIMEOUT_SEC=$BACKUP_TIMEOUT_SEC" "RESTORE_LIST_TIMEOUT_SEC=$RESTORE_LIST_TIMEOUT_SEC"; do
    [[ "${kv#*=}" =~ ^[1-9][0-9]*$ ]] || die "${kv%%=*} 要是正整數，停止部署（還沒 pull、還沒 down）"
  done
  [[ "$DEPLOY_LOG_LOOKBACK" =~ ^[1-9][0-9]*[smh]$ ]] || die "DEPLOY_LOG_LOOKBACK 的格式不對（例如 2h、90m），停止部署（還沒 pull、還沒 down）"
  parse_windows || die "DEPLOY_WINDOWS 的格式不對（每段「星期 開始-結束 恢復期限 [after_close]」，例如 1-5 1405-1450 1458），停止部署（還沒 pull、還沒 down）"
  TZ="$DEPLOY_TZ" date -d "@0" +%F >/dev/null 2>&1 || die "DEPLOY_TZ=$DEPLOY_TZ 用不了，停止部署（還沒 pull、還沒 down）"
fi
# readiness 用 timeout 限制每次請求（coreutils；⛔ 不能缺，否則一個卡住的請求就沒有上限）
command -v timeout >/dev/null 2>&1 || die "找不到 timeout 指令（coreutils），停止部署（還沒 down）"
command -v flock >/dev/null 2>&1 || die "找不到 flock 指令（util-linux；部署互斥要用），停止部署（還沒 down）"
command -v sha256sum >/dev/null 2>&1 || die "找不到 sha256sum 指令（coreutils；核對 DB 的版本指紋要用），停止（還沒 down）"
if [ "$OP" = deploy ] || [ "$OP" = preflight ]; then
if ! git -C "$PROJECT_DIR" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  die "$PROJECT_DIR 不是 git checkout，停止部署（還沒 down）"
fi
if ! branch="$(git -C "$PROJECT_DIR" rev-parse --abbrev-ref HEAD)"; then
  die "讀不到 $PROJECT_DIR 的目前分支，停止部署（還沒 down）"
fi
if [ "$branch" != "$DEPLOY_BRANCH" ]; then
  die "$PROJECT_DIR 在分支 $branch，不是 $DEPLOY_BRANCH，停止部署（還沒 down）"
fi
# 只看追蹤中的檔案有沒有本機修改；沒有追蹤的檔案如果會跟 pull 衝突，pull 本身會失敗
if ! dirty="$(git -C "$PROJECT_DIR" status --porcelain --untracked-files=no)"; then
  die "讀不到 $PROJECT_DIR 的 git status，停止部署（還沒 down）"
fi
if [ -n "$dirty" ]; then
  die "$PROJECT_DIR 有本機修改（build 目錄⛔ 不能改檔案），停止部署（還沒 down）"
fi
fi

[ -f "$STACK_COMPOSE_FILE" ] || die "找不到 $STACK_COMPOSE_FILE，停止部署（還沒 down）"

if [ ! -f "$APP_ENV_FILE" ] || [ ! -r "$APP_ENV_FILE" ]; then
  die "讀不到 $APP_ENV_FILE，停止部署（還沒 down）"
fi
mode="$(stat -c %a "$APP_ENV_FILE")"
if [ "$mode" != "600" ]; then
  die "$APP_ENV_FILE 的權限是 $mode，必須是 600，停止部署（還沒 down）"
fi

# compose.yml 裡 backend 的 env_file 要剛好指到這兩個檔（只比對路徑字串，⛔ 不讀檔案內容）。
# 認得兩種寫法：`- path: /abs/file` 與 `- /abs/file`；行尾的 # 註解忽略。
envfiles="$(awk '
  /^  [^ #]/ { in_backend = ($0 ~ /^  backend:[ \t]*$/); in_ef = 0; next }
  in_backend && /^    [^ #]/ { in_ef = ($0 ~ /^    env_file:[ \t]*$/); next }
  in_backend && in_ef && /^      - / {
    line = $0
    sub(/[ \t]+#.*$/, "", line)
    sub(/^      - (path:[ \t]*)?/, "", line)
    gsub(/^["\047]|["\047][ \t]*$/, "", line)
    sub(/[ \t]+$/, "", line)
    print line
  }' "$STACK_COMPOSE_FILE")"
for f in "$APP_ENV_FILE" "$REDIS_ENV_FILE"; do
  if ! has_line "$envfiles" "$f"; then
    die "$STACK_COMPOSE_FILE 的 backend env_file 沒有 $f（路徑要跟 deploy.sh 相同），停止部署（還沒 down）"
  fi
done

# Redis stack 的 .env 走白名單，⛔ 不模仿 compose 的解析：compose 的 .env 語法很多（export、= 前後的空白、
# 引號、$ 展開…），只認得其中幾種、其他行忽略，就會漏掉沒認出來的寫法。所以只允許三種行：空行、從第一個字元
# 就是 # 的註解、剛好一行 REDIS_PASSWORD=值（值只用英數與 ._+/=-，這種寫法 compose 照字面讀）。
# 這裡只檢查、⛔ 不讀出值（compose 自己會讀）。
if awk '
  /^[ \t]*$/ || /^#/ { next }
  /^REDIS_PASSWORD=[A-Za-z0-9._+\/=-]+$/ { n++; next }
  { bad++ }
  END { if (bad || n != 1) exit 3 }' "$REDIS_ENV_FILE" 2>/dev/null; then rc=0; else rc=$?; fi
case $rc in
  0) ;;
  3) die "$REDIS_ENV_FILE 只能有一行 REDIS_PASSWORD=值（值只用英數與 ._+/=-），加上空行與 # 開頭的註解，停止部署（還沒 down）" ;;
  *) die "讀不到 $REDIS_ENV_FILE，停止部署（還沒 down）" ;;
esac

# T-092：--rollback、--clear-incomplete 到這裡為止（compose 需要的 compose.yml、.env、env_file 都查過了）
case "$OP" in
  rollback) do_rollback; exit 0 ;;
  clear) do_clear; exit 0 ;;
  deploy|preflight) ;;
  *) die "內部錯誤：操作模式不明（$OP）" ;;
esac

# T-092：上一次部署或回滾沒有完成（未完成標記還在）就停下，⛔ 不把沒上線成功的 image 存成回滾目標。
# T-094：提前到工作表與 log 的檢查之前（上一次在 down 之後失敗時，服務可能是停的，先講清楚要怎麼接手）；
# 這時⛔ 不寫 .deploy-last——上一輪仍需復原時，最近一次的身分保持是那一輪的（標記有復原優先權）
mrc=0
read_marker || mrc=$?
case "$mrc" in
  1) die "上一次的 $(marker_desc) 沒有完成（未完成標記 $INCOMPLETE_FILE）：$(marker_hint)；停止部署（還沒 pull、還沒 down，回滾清單⛔ 沒有改）" ;;
  2) die "未完成標記 $INCOMPLETE_FILE 讀不懂（⛔ 不猜），請人工查明；停止部署（還沒 pull、還沒 down，回滾清單⛔ 沒有改）" ;;
esac
# 回測的 pending／running（第一次）：preflight 的最後、JWT 檢查之前，所以 --preflight 也會跑到。最早擋下，什麼都還沒動。
check_backtests "還沒 pull、還沒 down"
# T-094：排程與工作表、開始紀錄寫不進去的工作（⛔ 不可略過；--preflight 也會跑到）
check_jobs "還沒 pull、還沒 down"
check_start_failed_log "還沒 pull、還沒 down"
# T-094：可部署時段（開始前：在某一段內；--outside-window 略過；--preflight 只印出、⛔ 不因時段失敗）
if [ "$OP" = deploy ]; then
  ac_refresh
  if [ -n "$OUTSIDE_REASON" ]; then
    echo "==> ⚠️ 時段外部署（--outside-window）：$OUTSIDE_REASON；停機預算：沒有 migration $(budget_base) 秒、有 migration $(budget_mig) 秒"
  elif window_check start "$(budget_base)"; then
    echo "==> 可部署時段：$WIN_MSG"
  else
    die "$WIN_MSG；停止部署（還沒 pull、還沒 down）。時段外部署要用 ./deploy.sh --outside-window \"理由\""
  fi
fi

# ── 2. 最終設定裡的 JWT（在 git pull 之前就能先擋）──────────
# 用跟部署相同的參數跑 compose config，**在記憶體裡**用 awk 取出 backend 最終的 AUTH_JWT_SECRET。
# ⛔ 不把 config 寫到檔案或印到畫面；config 的錯誤訊息也⛔ 不顯示（可能帶出 env_file 的內容）。
# 完整的設定契約由第 5 步用新 image 檢查，這一步只涵蓋 JWT。設定都在 scripts 目錄（compose.yml 與兩個
# env_file），跟 build 目錄 pull 到什麼無關，所以放在 pull 之前。
echo "==> 檢查最終設定的 AUTH_JWT_SECRET"
set +e
compose config 2>/dev/null | awk -v public="$PUBLIC_JWT_SECRETS" '
  BEGIN { n = split(public, p, " "); for (i = 1; i <= n; i++) bad[p[i]] = 1 }
  /^  [^ #]/ { in_backend = ($0 ~ /^  backend:[ \t]*$/); in_env = 0; next }
  in_backend && /^    [^ #]/ { in_env = ($0 ~ /^    environment:[ \t]*$/); next }
  in_backend && in_env && /^      AUTH_JWT_SECRET:/ {
    v = $0
    sub(/^      AUTH_JWT_SECRET:[ \t]*/, "", v)
    if (v ~ /^".*"$/ || v ~ /^\047.*\047$/) v = substr(v, 2, length(v) - 2)
    found = 1
  }
  END {
    if (!found || v == "") exit 3
    if (v in bad) exit 4
  }'
st=("${PIPESTATUS[@]}")
set -e
if [ "${st[0]}" -ne 0 ]; then
  die "docker compose config 失敗（為了不帶出機密，⛔ 不顯示原始錯誤；請檢查 compose.yml 與兩個 env_file），停止部署（還沒 down）"
fi
case "${st[1]}" in
  0) ;;
  3) die "backend 最終的 AUTH_JWT_SECRET 是空值，停止部署（還沒 down）" ;;
  4) die "backend 最終的 AUTH_JWT_SECRET 是公開的範例值，停止部署（還沒 down）" ;;
  *) die "檢查 AUTH_JWT_SECRET 時發生錯誤，停止部署（還沒 down）" ;;
esac
# T-094：部署後驗證要比對的設定鍵（compose 解析後交給 backend 的全部鍵；config --format json）。preflight 也讀，換檔前就知道 live 的 compose 支援
ENV_KEYS="$(config_env_keys | LC_ALL=C sort -u)" || ENV_KEYS=""
[ -n "$ENV_KEYS" ] || die "讀不到 compose 交給 backend 的設定鍵（docker compose config --format json；為了不帶出機密，⛔ 不顯示原始錯誤），停止部署（還沒 down）"
echo "==> compose 交給 backend 的設定鍵：$(printf '%s\n' "$ENV_KEYS" | grep -c .) 個（部署後驗證比對它們在容器裡的值）"

# --preflight：只跑上面兩步（含第一次回測檢查，加上讀 MemAvailable）與回滾目標的唯讀檢查（T-092），
# ⛔ 不 pull、⛔ 不 build、⛔ 不 down、⛔ 不打標籤、⛔ 不拿鎖。
# 用途：換上新的 deploy.sh 之前，先用暫存檔名放在 scripts 目錄試跑（SCRIPT_DIR 由腳本位置決定）。
if [ "$PREFLIGHT_ONLY" = 1 ]; then
  preflight_rollback
  ac_refresh
  window_report
  avail="$(awk '/^MemAvailable:/ { print int($2 / 1024) }' "$MEMINFO_FILE" 2>/dev/null || true)"
  echo "==> preflight 通過（⛔ 沒有 pull、build、down）；MemAvailable ${avail:-?}MiB，build 的下限 ${MIN_MEM_AVAILABLE_MB}MiB"
  exit 0
fi

# ── 3. 未完成標記、最近一次部署的紀錄、留回滾目標、更新 build 目錄 ──────────
# 部署鎖在 preflight 的第一步就拿了、未完成標記在 preflight 就查過（T-094；部署互斥見 T-087 review）。持有鎖，標記⛔ 不會在這之間出現
resolve_images || die "推不出三個服務的 image 名稱（docker compose config --images），停止部署（還沒 pull、還沒 down）"
check_run_id_unused
write_last started || die "寫不進最近一次部署的紀錄 $LAST_FILE（或寫入逾時），停止部署（還沒 pull、還沒 down）"
HIST_STARTED=1
if [ -n "$OUTSIDE_REASON" ]; then
  # 時段外部署的理由是稽核紀錄：寫入並讀回核對成功才放行
  history_append "outside-window $OUTSIDE_REASON" || die "寫不進部署紀錄 $HISTORY_FILE（時段外部署的理由要先記下才能部署），停止部署（還沒 pull、還沒 down）"
  history_append "start outside-window" || echo "==> ⚠️ 寫不進部署紀錄 $HISTORY_FILE（只是紀錄，部署繼續）"
else
  history_append "start window=${WIN_MSG%%（*}" || echo "==> ⚠️ 寫不進部署紀錄 $HISTORY_FILE（只是紀錄，部署繼續）"
fi
# 留回滾目標：三個服務都健康才打標籤（rb-<RUN_ID> → 清單原子換上 → previous）
check_live_healthy "停止部署（還沒 pull、還沒 down）"
# T-094：部署前的設定雜湊（compose 交給 backend 的鍵；部署後驗證比對）
CID0="$(backend_cid)" || die "查不到 backend 的容器（記部署前的設定用），停止部署（還沒 pull、還沒 down）"
ENV0="$(env_hash "$CID0")" || ENV0=""
[[ "$ENV0" =~ ^[0-9a-f]{64}$ ]] || die "讀不到 backend 部署前的設定（Config.Env），停止部署（還沒 pull、還沒 down）"
GIT0="$(git -C "$PROJECT_DIR" rev-parse --short HEAD 2>/dev/null || echo ?)"
save_rollback_target
write_last manifest || die "寫不進最近一次部署的紀錄 $LAST_FILE（或寫入逾時；回滾清單已經是這一次的，服務⛔ 沒有動過），停止部署（還沒 pull、還沒 down）"
history_append "manifest $(ids_line CUR_ID)" || echo "==> ⚠️ 寫不進部署紀錄 $HISTORY_FILE（只是紀錄，部署繼續）"
echo "==> git pull --ff-only origin $DEPLOY_BRANCH"
if ! git -C "$PROJECT_DIR" pull --ff-only origin "$DEPLOY_BRANCH"; then
  die "git pull 失敗（只允許 fast-forward），停止部署（還沒 down）"
fi

# ── 4. build（舊的服務還在跑）────────────────────────────────
# 一次 build 一個服務（避免兩個 image 的記憶體峰值疊加），每個服務 build 之前都檢查 MemAvailable。
if ! services="$(compose config --services 2>/dev/null)"; then
  die "列不出 compose.yml 的服務，停止部署（還沒 down）"
fi
[ -n "$services" ] || die "compose.yml 沒有任何服務，停止部署（還沒 down）"
for svc in $services; do
  if ! avail="$(awk '/^MemAvailable:/ { print int($2 / 1024); found = 1 } END { if (!found) exit 1 }' "$MEMINFO_FILE")"; then
    die "讀不到 $MEMINFO_FILE 的 MemAvailable，停止部署（還沒 build $svc、還沒 down）"
  fi
  if [ "$avail" -lt "$MIN_MEM_AVAILABLE_MB" ]; then
    die "MemAvailable ${avail}MiB 低於 ${MIN_MEM_AVAILABLE_MB}MiB，⛔ 不在服務運作中 build（還沒 build $svc、還沒 down）。請改在低負載時段，或改用先 down 再 build 的舊順序"
  fi
  echo "==> build $svc（MemAvailable ${avail}MiB）"
  if ! compose build "$svc"; then
    die "build $svc 失敗，停止部署（還沒 down，舊服務照常運作）"
  fi
done

# ── 5. 用新 image 檢查完整設定（backend 的設定契約）─────────
# ⚠️ 一定要寫出執行檔：Dockerfile 只有 CMD、沒有 ENTRYPOINT，compose run 後面的參數會整個取代 CMD。
# 只載入設定、跑契約檢查，⛔ 不連 DB 或任何外部服務；輸出只有鍵名和規則代號。
# ⛔ 先確認新 image 的 backend 認得 -check-config：I-132 E 之前的 binary ⛔ 不解析參數，會忽略旗標、
# 直接啟動一個完整的 backend（連 live DB、回收執行中的 job_runs、啟動排程器）。所以先用 grep 在執行檔裡
# 找旗標名稱（⛔ 不執行它）；找不到就停下（例如 build 目錄的程式比 E 舊、或為了回滾 checkout 了舊版）。
echo "==> 確認新 image 支援 -check-config"
# 結束碼分開判讀：1 才是「執行檔裡找不到」；124 是逾時；其他是 compose run 本身出錯（⛔ 不是旗標的問題）。
rc=0
timeout "$CHECK_CONFIG_TIMEOUT_SEC" "${COMPOSE[@]}" run --rm --no-deps -T --entrypoint grep backend -qF check-config ./trading-backend || rc=$?
case "$rc" in
  0) ;;
  1) die "新 image 的 backend 不認得 -check-config（程式比 I-132 E 舊？），⛔ 不執行設定檢查（舊的 binary 會直接啟動整個服務），停止部署（還沒 down）" ;;
  124) die "確認 -check-config 的步驟逾時（${CHECK_CONFIG_TIMEOUT_SEC} 秒），⛔ 不執行設定檢查，停止部署（還沒 down）" ;;
  *) die "確認 -check-config 的步驟失敗（compose run 的結束碼 $rc，⛔ 不是「找不到旗標」），⛔ 不執行設定檢查，停止部署（還沒 down）" ;;
esac
echo "==> 用新 image 檢查設定"
rc=0
timeout "$CHECK_CONFIG_TIMEOUT_SEC" "${COMPOSE[@]}" run --rm --no-deps -T backend ./trading-backend -check-config || rc=$?
case "$rc" in
  0) ;;
  124) die "新 image 的設定檢查逾時（${CHECK_CONFIG_TIMEOUT_SEC} 秒），停止部署（還沒 down，舊服務照常運作）" ;;
  *) die "新 image 的設定檢查沒有通過（結束碼 $rc；違反的鍵見上方），停止部署（還沒 down，舊服務照常運作）" ;;
esac

# ── 5a～5c. migration（停機前；T-087）───────────────────────
# 5a 先確認新 image 認得 -migrate（grep 執行檔裡的旗標名稱，⛔ 不執行；比照 -check-config）
echo "==> 確認新 image 支援 -migrate"
DBQ_ID="$(image_id "${IMG_REF[backend]}")" || die "讀不到新 backend image 的 ID，停止部署（還沒 down）"
rc=0
timeout "$CHECK_CONFIG_TIMEOUT_SEC" "${COMPOSE[@]}" run --rm --no-deps -T --entrypoint grep backend -qF migrate-statement-timeout ./trading-backend || rc=$?
case "$rc" in
  0) ;;
  1) die "新 image 的 backend 不認得 -migrate（程式比 T-087 舊？），停止部署（還沒 down）" ;;
  124) die "確認 -migrate 的步驟逾時（${CHECK_CONFIG_TIMEOUT_SEC} 秒），停止部署（還沒 down）" ;;
  *) die "確認 -migrate 的步驟失敗（compose run 的結束碼 $rc），停止部署（還沒 down）" ;;
esac
# T-092 實作複審第五輪：通過 5a 的 backend image 打固定標籤 dbcheck-<RUN_ID> 並記下 ID；一般 --rollback 用它查 compose 連到的 DB
# （⛔ 不用 latest：回滾改過 latest、up 失敗之後重試時，latest 可能是不認得 -migrate 的舊 image）
[ "$(image_id "${IMG_REF[backend]}" || true)" = "$DBQ_ID" ] || die "確認 -migrate 期間 ${IMG_REF[backend]} 被改掉了，停止部署（還沒 down）"
tag_to "$DBQ_ID" "${IMG_REPO[backend]}:dbcheck-$RUN_ID" || die "打 ${IMG_REPO[backend]}:dbcheck-$RUN_ID 失敗，停止部署（還沒 down）"
write_line dbcheck "$DBCHECK_FILE" "$RUN_ID $DBQ_ID" || die "寫不進 $DBCHECK_FILE（或寫入逾時），停止部署（還沒 down）"
if ! NEW_IMAGE="$(compose config --images backend 2>/dev/null)" || ! [[ "$NEW_IMAGE" =~ ^[A-Za-z0-9_.:/@-]+$ ]]; then
  die "讀不到 backend 的 image 名稱，停止部署（還沒 down）"
fi
# 5b 用新 image 唯讀讀 live 的 migration 狀態，記下基準
echo "==> 用新 image 讀 live 的 migration 狀態（唯讀）"
rc=0
out="$(timeout "$CHECK_CONFIG_TIMEOUT_SEC" "${COMPOSE[@]}" run --rm --no-deps -T backend ./trading-backend -migrate=status 2>/dev/null)" || rc=$?
case "$rc" in
  0) ;;
  2) die "live 的 DB 沒有 goose_db_version（從來沒有套用過 migration？），停止部署（還沒 down）" ;;
  124) die "讀 migration 狀態逾時（${CHECK_CONFIG_TIMEOUT_SEC} 秒），停止部署（還沒 down）" ;;
  *) die "讀 migration 狀態失敗（結束碼 $rc），停止部署（還沒 down）" ;;
esac
printf '%s\n' "$out" | grep '^migrate: ' | sed 's/^migrate: /  /' || true
BASE_FP="$(status_field "$out" fingerprint)" || BASE_FP=""
BASE_PENDING="$(status_field "$out" pending)" || BASE_PENDING=""
if ! { valid_fp "$BASE_FP" && valid_pending "$BASE_PENDING"; }; then die "migration 狀態的輸出格式不對，停止部署（還沒 down）"; fi
# 核對 migrator（compose 的 DSN）與這支腳本（DB_CONTAINER／DB_NAME）指向同一個 PostgreSQL 實例與 database（T-087 review）：
# 版本指紋只涵蓋已套用的版本，兩個不同的 DB 可能相同；備份、正式套用、停止確認必須是同一個 DB
MIG_INSTANCE="$(status_field "$out" instance)" || MIG_INSTANCE=""
valid_instance "$MIG_INSTANCE" || die "讀不到 migrator 連到的 DB 的實例識別，停止部署（還沒 down）"
SCRIPT_INSTANCE="$(script_instance)" || die "用 DB_CONTAINER／DB_NAME 查不到實例識別，停止部署（還沒 down）"
if [ "$MIG_INSTANCE" != "$SCRIPT_INSTANCE" ]; then
  die "backend 的 DSN 與 DB_CONTAINER=$DB_CONTAINER／DB_NAME=$DB_NAME 指向不同的 DB（migrator：$MIG_INSTANCE、腳本：$SCRIPT_INSTANCE），停止部署（還沒 down）"
fi
echo "==> migrator 與腳本連到同一個 DB：$MIG_INSTANCE"
# T-092：腳本用 APPLIED_SQL 算的版本指紋要跟 migrator 的逐字相同（一般 --rollback 用同一個算法核對 DB），
# 而且 DB 從留回滾目標（pull 之前）到現在⛔ 沒有變
SCRIPT_FP="$(script_fingerprint)" || die "用 DB_CONTAINER 查不到 migration 版本指紋，停止部署（還沒 down）"
[ "$SCRIPT_FP" = "$BASE_FP" ] || die "腳本算的 migration 版本指紋（${SCRIPT_FP:0:12}…）跟 migrator 的（${BASE_FP:0:12}…）不同（APPLIED_SQL 跟 backend 的規則分岔？），停止部署（還沒 down）"
if ! { [ "$MIG_INSTANCE" = "$DB0_INST" ] && [ "$BASE_FP" = "$DB0_FP" ]; }; then
  die "DB 在部署期間變了（跟留回滾目標時記的實例識別或版本指紋不同），停止部署（還沒 down，舊服務照常運作）"
fi
# 5c 有待套用的 migration：停機前試跑
if [ "$BASE_PENDING" != "-" ]; then
  echo "==> 待套用的 migration：$BASE_PENDING（基準 ${BASE_FP:0:12}…）"
  # T-094：有 migration 的停機預算長得多（備份、套用、停止確認都照上限算）；這一段來不及就在試跑之前停下
  if [ -z "$OUTSIDE_REASON" ]; then
    ac_refresh
    window_check mig "$(budget_mig)" \
      || die "有待套用的 migration，$WIN_MSG；停止部署（還沒試跑、還沒 down，舊服務照常運作）。有 migration 的版本改在來得及的時段（平日 15:12～15:50 或週末）再跑"
    echo "==> 有 migration 的時段判斷：$WIN_MSG"
  fi
  run_trial
else
  echo "==> ⛔ 沒有待套用的 migration"
fi

# 回測的 pending／running（第二次，down 之前）：build 要好幾分鐘，這段期間舊的 worker 還在跑、會接走新送出的回測。
again="；新 image 已經 build 好、舊服務照常運作，結束後重跑 ./deploy.sh"
check_backtests "還沒 down" "$again"
# T-094：排程與工作表、開始紀錄寫不進去的工作（第二次；⛔ 不可略過）；收盤批次（after_close）在這裡查，最後判斷只讀時鐘
check_jobs "還沒 down" "$again"
check_start_failed_log "還沒 down" "$again"
[ -n "$OUTSIDE_REASON" ] || ac_refresh

# T-092：最終檢查要核對的新 image（compose 用的參照現在指向剛 build 的 image）
for svc in "${RB_SERVICES[@]}"; do
  NEW_ID[$svc]="$(image_id "${IMG_REF[$svc]}")" || die "讀不到新 image ${IMG_REF[$svc]} 的 ID，停止部署（還沒 down，舊服務照常運作）"
  EXPECT_ID[$svc]="${NEW_ID[$svc]}"
done
if [ "$BASE_PENDING" != "-" ]; then BUDGET="$(budget_mig)"; else BUDGET="$(budget_base)"; fi

# T-094：時段與停機預算的最後判斷（緊貼 down、在寫標記之前；只讀時鐘、⛔ 沒有外部呼叫）。擋下時還沒有寫標記、服務⛔ 沒有動過
if [ -n "$OUTSIDE_REASON" ]; then
  echo "==> ⚠️ 時段外部署：停機預算 ${BUDGET} 秒（服務最晚 $(hms $(( $(now_epoch) + BUDGET ))) 恢復；某一步到上限才失敗時要人接手）"
elif window_check final "$BUDGET"; then
  echo "==> 最後判斷：$WIN_MSG"
else
  die "$WIN_MSG；停止部署（還沒 down、⛔ 沒有寫標記，舊服務照常運作，新 image 已經 build 好；下一個時段再跑）"
fi

# ── 6. 換版 ──────────────────────────────────────────────────
# T-092：down 之前寫未完成標記，最終檢查通過才解除；寫不進去就⛔ 不 down。
# 有待套用的 migration 時，down 之前先寫會擋住一般回滾的 migrating（實作複審）：down 之後確認 DB 的實例跟基準相同，才改成 stopped。
# 中斷、實例變了、改寫失敗，標記都停在 migrating，要先核對實際的 DB 與 schema
# T-094：寫入失敗（含「已換檔、讀回逾時」）時先刪掉這一次可能寫進去的標記，再依實際標記給接手指令
if [ "$BASE_PENDING" != "-" ]; then
  write_marker "deploy migrating $RUN_ID" || die_pre_down_marker "停止部署（還沒 down，舊服務照常運作）"
else
  write_marker "deploy stopped $RUN_ID" || die_pre_down_marker "停止部署（還沒 down，舊服務照常運作）"
fi
echo "==> down（最多 ${DOWN_TIMEOUT_SEC} 秒）"
DOWNED=1
DOWN_AT="$(now_epoch)"
if ! timeout -k 10 "$DOWN_TIMEOUT_SEC" "${COMPOSE[@]}" down; then
  die "down 失敗或逾時，⛔ 不進 up；部分服務可能已經停了，先查實際狀態（docker compose -f compose.yml --project-directory \"$PROJECT_DIR\" ps -a）。$(takeover_hint)"
fi

# ── 6a～6b. 停機中套用 migration（T-087）──────────────────────
# 失敗時⛔ 不 up（build 之後 latest 已經指向新 image，自動 up 會啟動新版）、⛔ 不 goose down：印出下一步，照部署手冊的復原分支處理。
if [ "$BASE_PENDING" != "-" ]; then
  BACKUP_FILE=""
  now_instance="$(script_instance)" || now_instance=""
  if [ "$now_instance" != "$MIG_INSTANCE" ]; then
    # DB 跟停機前看到的不同（重啟、切換、指錯）——⛔ 沒有套用，但要先核對實際的 DB 與 schema 才能啟動舊 image。標記在 down 之前就是 migrating，這裡⛔ 不用再寫
    die "down 之後 DB 的實例識別變了（${now_instance:-查不到}），⛔ 不備份、⛔ 不套用；服務目前是停的。DB 跟停機前不同，未完成標記停在 deploy migrating $RUN_ID：$(migrating_steps "$RUN_ID")"
  fi
  # 實例跟基準相同：⛔ 沒有碰 schema，放行一般回滾（改不過去就留在 migrating，照保守的順序處理）
  # T-094 複審：改寫失敗可能是「已換成 stopped、只是讀回逾時」——依實際標記給接手指令，⛔ 不假設還在 migrating
  write_marker "deploy stopped $RUN_ID" \
    || die "DB 的實例跟基準相同，但未完成標記改成 stopped 失敗（或寫入逾時），⛔ 不備份、⛔ 不套用；服務目前是停的，⛔ 沒有碰 schema。$(takeover_hint)"
  backup_db || die "備份失敗，⛔ 不套用；服務目前是停的，⛔ 沒有碰 schema。$(takeover_hint)"
  # T-092：正式套用開始前，標記改成 migrating（停止確認通過、pending 是空的之後才離開）；寫不進去就⛔ 不套用
  write_marker "deploy migrating $RUN_ID" || die "寫不進未完成標記 $INCOMPLETE_FILE（或寫入逾時），⛔ 不套用；服務目前是停的，⛔ 沒有碰 schema。$(takeover_hint)"
  echo "==> 正式套用：run_id $RUN_ID（容器 stock_trading-migrator-$RUN_ID、application_name trading-migrator-$RUN_ID）"
  rc=0
  timeout -k 10 "$MIGRATE_OUTER_TIMEOUT_SEC" "${COMPOSE[@]}" run --rm --no-deps -T --name "stock_trading-migrator-$RUN_ID" backend \
    ./trading-backend -migrate=up -run-id="$RUN_ID" -expect-fingerprint="$BASE_FP" -expect-instance="$MIG_INSTANCE" \
    -migrate-lock-timeout="$MIGRATE_LOCK_TIMEOUT" -migrate-statement-timeout="$MIGRATE_STATEMENT_TIMEOUT" -migrate-timeout="${MIGRATE_TIMEOUT_SEC}s" || rc=$?
  # 不論成功失敗都先確認 migrator 已經停下（外層 timeout 只砍得掉 docker CLI，⛔ 不代表容器與 DB 上的工作已經結束）
  confirm_migrator_stopped "$RUN_ID"
  partial="套用到一半（未完成標記停在 deploy migrating $RUN_ID；備份 $BACKUP_FILE）：$(migrating_steps "$RUN_ID")。服務目前是停的"
  case "$rc" in
    0) ;;
    5) # ⛔ 沒有套用任何一支，但 DB 的版本紀錄或實例已經跟基準不同（T-092 複審）：標記留在 migrating，先核對實際的 DB 與 schema 才能啟動舊 image
       die "正式套用前 live 的版本紀錄或實例跟基準不同（-expect-fingerprint／-expect-instance 不符），⛔ 沒有套用任何一支；但 DB 已經跟停機前看到的不同，未完成標記停在 deploy migrating $RUN_ID：$(migrating_steps "$RUN_ID")。服務目前是停的" ;;
    3) die "正式套用有一支失敗（結束碼 3；前面的已提交）。$partial" ;;
    4) die "正式套用逾時（結束碼 4，整體上限 ${MIGRATE_TIMEOUT_SEC} 秒）。$partial" ;;
    124|137) die "正式套用的外層 timeout 到期（${MIGRATE_OUTER_TIMEOUT_SEC} 秒；停止確認已通過）。$partial" ;;
    *) die "正式套用失敗（結束碼 $rc）。$partial" ;;
  esac
  # 6b 再讀一次狀態：pending 必須是空的
  rc=0
  out="$(timeout -k 5 "$CHECK_CONFIG_TIMEOUT_SEC" "${COMPOSE[@]}" run --rm --no-deps -T backend ./trading-backend -migrate=status 2>/dev/null)" || rc=$?
  after_pending="$(status_field "$out" pending)" || after_pending=""
  if ! { [ "$rc" = 0 ] && [ "$after_pending" = "-" ]; }; then die "套用之後 pending 不是空的（結束碼 $rc、pending ${after_pending:-?}）。$partial"; fi
  # T-092：套用後的版本指紋（migrator 與腳本一致）記下來，一般 --rollback 之後核對的是它；任何一步不成就留在 migrating。
  # 先確認兩邊看到的 DB 實例都還是停機前的基準（實作複審第四輪：指紋相同但實例不同時，⛔ 不能記下來、⛔ 不能 up）
  after_inst="$(status_field "$out" instance)" || after_inst=""
  now_inst="$(script_instance)" || now_inst=""
  if ! { [ "$after_inst" = "$MIG_INSTANCE" ] && [ "$now_inst" = "$MIG_INSTANCE" ]; }; then
    die "套用之後 DB 的實例識別跟停機前的基準不同（migrator：${after_inst:-查不到}、腳本：${now_inst:-查不到}、基準：$MIG_INSTANCE），⛔ 不記套用後的指紋、⛔ 不 up。$partial"
  fi
  after_fp="$(status_field "$out" fingerprint)" || after_fp=""
  now_fp="$(script_fingerprint)" || now_fp=""
  if ! { valid_fp "$after_fp" && [ "$now_fp" = "$after_fp" ]; }; then die "套用之後腳本與 migrator 的版本指紋對不上（${now_fp:0:12}…／${after_fp:0:12}…）。$partial"; fi
  write_line db-after "$DB_AFTER_FILE" "$RUN_ID $after_fp" || die "寫不進套用後的版本指紋 $DB_AFTER_FILE（或寫入逾時）。$partial"
  echo "==> migration 套用完成：$BASE_PENDING"
fi

# T-092：up 之前標記改成 starting（有 migration 時，這一步才離開 migrating）
if ! write_marker "deploy starting $RUN_ID"; then
  die "寫不進未完成標記 $INCOMPLETE_FILE（或寫入逾時），⛔ 不 up；服務目前是停的。$(takeover_hint)"
fi
echo "==> up -d --no-build（最多 ${UP_TIMEOUT_SEC} 秒）"
if ! timeout -k 10 "$UP_TIMEOUT_SEC" "${COMPOSE[@]}" up -d --no-build; then
  die "up 失敗或逾時；服務可能有部分是停的（⛔ 沒有自動回滾）。$(takeover_hint)"
fi

# ── 7. 最終檢查（T-092：backend readiness、python-server /health、三個容器的 image 與 RestartCount；T-094：排程器已啟動）──
# up -d 成功只代表 Docker 收下了啟動要求，⛔ 不代表三個服務都起來了。
final_check "部署" "$TAKEOVER"
clear_marker || die "部署的最終檢查通過，但刪不掉未完成標記 $INCOMPLETE_FILE；確認後 ./deploy.sh --clear-incomplete $RUN_ID"
echo "==> 部署完成：$(ids_line NEW_ID)"
echo "==> 回滾清單 run_id $RUN_ID（$(ids_line CUR_ID)）；出問題時 ./deploy.sh --rollback"
write_last "done" || echo "==> ⚠️ 寫不進最近一次部署的紀錄 $LAST_FILE（停在 manifest；一般 --rollback 照樣可以用）"
HIST_STARTED=0

# ── 8. 部署後驗證與摘要（T-094；規格見 development-workflow.md「部署閘門、回滾清單的歸屬與部署後驗證」；服務已經恢復，⛔ 不算在停機預算裡）──
post_verify
print_summary
if [ "${#VFAIL[@]}" -gt 0 ]; then
  history_append "done verify=failed ${#VFAIL[@]}" || echo "==> ⚠️ 寫不進部署紀錄 $HISTORY_FILE"
  echo "deploy.sh: 部署後驗證有 ${#VFAIL[@]} 項不成立（服務本身已通過最終檢查；⛔ 沒有自動回滾，由人判斷）：" >&2
  for v in "${VFAIL[@]}"; do echo "  ✗ $v" >&2; done
  echo "deploy.sh: 要退回上一版就 ./deploy.sh --rollback（回滾清單 run_id $RUN_ID）" >&2
  exit 3
fi
history_append "done verify=ok" || echo "==> ⚠️ 寫不進部署紀錄 $HISTORY_FILE（只是紀錄）"
echo "==> 部署後驗證通過"
