#!/bin/bash
# deploy.sh／dc.sh 範本與 compose 範本的測試（I-132 的 A1～A3；規格見 docs/development-workflow.md
# 「部署腳本：失敗即停」與「live 的設定：env_file」）。
#
#   一、流程：用假的 git／docker／sleep 放在 PATH 前面，記錄呼叫順序。每一種失敗都要回傳非 0，
#      而且在該停的地方停下（down 之前的失敗⛔ 不能呼叫 down／up；down 失敗⛔ 不能 up）。
#   二、設定解析：用真的 `docker compose config`（⛔ 不啟動任何服務），驗證 env_file 的絕對路徑、
#      從不同目錄執行結果相同、dotenv 的特殊字元、鍵不重複、不漏鍵。
#   三、dc.sh：子指令的放行／擋下。
#
# 用法：scripts/test-deploy-sh.sh（需要 docker compose；第二部分不需要 image，也不連 daemon 以外的東西）
# 結束碼：0 全部通過、1 有失敗。
# ⛔ 輸出只有案例名稱、通過／失敗與鍵名；用到的值都是測試合成的假值。
set -uo pipefail

REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/test-deploy-sh.XXXXXX")"
PGT=""
trap 'rm -rf "$WORK"; if [ -n "$PGT" ]; then docker rm -f "$PGT" >/dev/null 2>&1; fi' EXIT

PASS=0
FAIL=0
ok() { PASS=$((PASS + 1)); echo "  ok   $*"; }
ng() { FAIL=$((FAIL + 1)); echo "  FAIL $*"; }

FAKE_JWT_MARKER="FAKEJWT-9f3c-not-a-secret"

# ── 假的指令 ──────────────────────────────────────────────────
FAKEBIN="$WORK/fakebin"
mkdir -p "$FAKEBIN"

cat > "$FAKEBIN/git" <<'EOF'
#!/bin/bash
# 假 git：只認 deploy.sh 會用的形式；行為由 FAKE_* 控制，每次呼叫記一行到 $CALL_LOG
echo "git $*" >> "$CALL_LOG"
[ "${1:-}" = "-C" ] && shift 2
case "$*" in
  "rev-parse --is-inside-work-tree") [ "${FAKE_NOT_GIT:-0}" = 1 ] && exit 128; echo true ;;
  "rev-parse --abbrev-ref HEAD") echo "${FAKE_BRANCH:-main}" ;;
  "rev-parse --short HEAD") echo abc1234 ;;
  "status --porcelain --untracked-files=no") [ "${FAKE_DIRTY:-0}" = 1 ] && echo " M backend/main.go"; exit 0 ;;
  "pull --ff-only origin "*) exit "${FAKE_PULL_RC:-0}" ;;
  *) echo "fake git: 沒預期的呼叫：$*" >&2; exit 97 ;;
esac
EOF

cat > "$FAKEBIN/docker" <<'EOF'
#!/bin/bash
# 假 docker：compose 的子指令照 deploy.sh 的形式回應；行為由 FAKE_* 控制，每次呼叫記一行到 $CALL_LOG
# 模擬回應緩慢或卡住：被 timeout 砍掉時連同 sleep 一起結束，⛔ 不留下孤兒程序
fake_delay() {
  [ "$1" = 0 ] && return 0
  if [ "$(trap -p TERM)" = "trap -- '' SIGTERM" ]; then
    # 忽略 TERM（模擬卡死的 daemon 呼叫）：sleep 也繼承忽略，只有 timeout -k 的 KILL 才停得下來
    /bin/sleep "$1" &
    wait $!
    return 0
  fi
  /bin/sleep "$1" &
  local p=$!
  trap 'kill "$p" 2>/dev/null; exit 143' TERM INT
  wait "$p"
  trap - TERM INT
}
# 回測檢查（T-084）的第 n 次呼叫：FAKE_BT<n>_X 優先，其次 FAKE_BT_X，再其次預設值
bt() {
  local v="FAKE_BT${BT_N}_$1" d="FAKE_BT_$1"
  if [ -n "${!v+x}" ]; then printf '%s' "${!v}"; elif [ -n "${!d+x}" ]; then printf '%s' "${!d}"; else printf '%s' "$2"; fi
}
bt_count() {
  BT_N=$(($(cat "$WORK_STATE/$1" 2>/dev/null || echo 0) + 1))
  echo "$BT_N" > "$WORK_STATE/$1"
}
if [ "${1:-}" = "inspect" ]; then
  echo "docker $*" >> "$CALL_LOG"
  if [ "${2:-}" = "-f" ] && [ "${3:-}" = '{{.State.Running}}' ]; then
    bt_count bt_inspect
    [ "$(bt IGNORE_TERM 0)" = 1 ] && trap '' TERM
    fake_delay "$(bt INSPECT_DELAY 0)"
    echo "FAKE-DOCKER-STDERR-7c1e" >&2
    [ "$(bt MISSING 0)" = 1 ] && exit 1
    bt RUNNING true
    echo
    exit 0
  fi
  # T-092：容器的狀態（compose 服務的容器 ID 是 cid_<服務>，狀態放在 $WORK_STATE/svc_<服務>：「狀態 RestartCount image ID」）
  svc="${4#cid_}"
  case "${3:-}" in
    '{{.State.Status}} {{.RestartCount}} {{.Image}}')
      [ -e "$WORK_STATE/upped" ] || fake_delay "${FAKE_SVC_INSPECT_DELAY:-0}"
      [ -e "$WORK_STATE/svc_$svc" ] || exit 1
      cat "$WORK_STATE/svc_$svc"; echo; exit 0 ;;
    '{{.RestartCount}}')
      if [ -e "$WORK_STATE/upped" ] && [ -n "${FAKE_RC_INSPECT_HANG:-}" ]; then trap '' TERM; fake_delay "$FAKE_RC_INSPECT_HANG"; fi
      [ -e "$WORK_STATE/svc_$svc" ] || exit 1
      read -r _ r _ < "$WORK_STATE/svc_$svc"; echo "$r"; exit 0 ;;
    # T-094：容器的環境變數（部署前 FAKE_ENV_BEFORE、up 之後 FAKE_ENV_AFTER；預設兩者相同）。
    # 照 docker 的 {{json .}} 印：一個項目一行、加雙引號，項目內的「⏎」（值裡的換行）印成 \n
    '{{range .Config.Env}}{{json .}}{{println}}{{end}}')
      [ -e "$WORK_STATE/svc_$svc" ] || exit 1
      if [ -e "$WORK_STATE/upped" ]; then e="${FAKE_ENV_AFTER-AUTH_JWT_SECRET=x\nPATH=/usr/bin\nTZ=Asia/Taipei\n}"
      else e="${FAKE_ENV_BEFORE-AUTH_JWT_SECRET=x\nPATH=/usr/bin\nTZ=Asia/Taipei\n}"; fi
      printf '%b' "$e" | sed -e '/^$/d' -e 's/⏎/\\n/g' -e 's/^/"/' -e 's/$/"/'
      exit 0 ;;
  esac
  echo "fake docker: 沒預期的 inspect：$*" >&2
  exit 97
fi
# ── T-087：試跑、備份、正式 migrator、停止確認（狀態放在 $WORK_STATE）──
# T-092：已套用的版本清單（APPLIED_SQL 的輸出）在套用前是 1,2,80、套用後是 1,2,80,81；fingerprint 是清單的 SHA-256（跟 backend 相同）
FP_BEFORE="$(printf '%s' 1,2,80 | sha256sum | cut -c1-64)"
DEFAULT_STATUS="migrate: pending -\nmigrate: fingerprint $FP_BEFORE\nmigrate: instance 7712040185090818081|trading|16384|20261125093441474452\n"
DEFAULT_INST='7712040185090818081|trading|16384|20261125093441474452'
st_get() { if [ -e "$WORK_STATE/$1" ]; then cat "$WORK_STATE/$1"; else printf '%s' "${2:-}"; fi; }
st_set() { printf '%s' "$2" > "$WORK_STATE/$1"; }
img_key() { printf 'img_%s' "$(printf '%s' "$1" | tr '/:' '__')"; }
# FAKE_*_KILL_AT：模擬 deploy.sh 被中斷——祖先鏈裡 argv 剛好是「bash <這個案例的 scripts/deploy.sh> …」的程序
# （主程式與 $(…) 的子 shell）都 KILL（⛔ 不給它跑 trap）。只殺最近的一個不夠：在 $(…) 裡呼叫 docker 時，最近的是子 shell。
# ⚠️ 一定要精確比對 argv：只比對「命令列含 deploy.sh」會殺到無關的祖先（例如命令列剛好提到 deploy.sh 的 shell）
kill_deploy() {
  local p=$PPID pids=() want="${WORK_STATE%/state}/scripts/deploy.sh" a0 a1
  while [ "${p:-1}" -gt 1 ]; do
    { IFS= read -r -d '' a0 && IFS= read -r -d '' a1; } < "/proc/$p/cmdline" 2>/dev/null || { a0=""; a1=""; }
    if [ "$a0" = bash ] && [ "$a1" = "$want" ]; then pids+=("$p"); fi
    p="$(awk '{print $4}' "/proc/$p/stat" 2>/dev/null)"
  done
  [ "${#pids[@]}" -eq 0 ] || kill -KILL "${pids[@]}"
}
case "${1:-}" in
  logs)  # T-094：docker logs（FAKE_LOG_FILLER_KB：最後補幾 KB 的填充行，要找的字串都在前面——長 log 的回歸測試）
    filler() { [ -z "${FAKE_LOG_FILLER_KB:-}" ] || head -c $((FAKE_LOG_FILLER_KB * 1024)) /dev/zero | tr '\0' x | fold -w 99; }
    # T-094：docker logs [--since 期間] 容器ID。up 之前是舊容器（FAKE_OLD_LOG）、up 之後是新容器（FAKE_NEW_LOG，預設照假 DB 的狀態產生）
    echo "docker $*" >> "$CALL_LOG"
    [ "${FAKE_LOGS_RC:-0}" = 0 ] || exit "$FAKE_LOGS_RC"
    if [ -e "$WORK_STATE/upped" ]; then
      fake_delay "${FAKE_NEWLOG_DELAY:-0}"
      if [ -n "${FAKE_NEW_LOG+x}" ]; then printf '%b' "$FAKE_NEW_LOG"; filler; exit 0; fi
      if [ "$(st_get migrated 0)" = 1 ]; then a=1,2,80,81; else a=1,2,80; fi
      printf '{"msg":"redis connected"}\n{"msg":"schema check passed (read only)","required":81,"fingerprint":"%s"}\n' "$(printf '%s' "$a" | sha256sum | cut -c1-64)"
      # FAKE_SCHED_DELAY：up 之後幾秒才出現 scheduler started（never＝一直不出現）
      d="${FAKE_SCHED_DELAY:-0}"
      if [ "$d" != never ] && awk -v a="$(cat "$WORK_STATE/up_at" 2>/dev/null || echo 0)" -v b="$(/usr/bin/date +%s.%N)" -v d="$d" 'BEGIN { exit !(b - a >= d) }'; then
        printf '{"msg":"scheduler started"}\n'
      fi
      printf '%b' "${FAKE_NEW_LOG_EXTRA-}"
      filler
    else
      fake_delay "${FAKE_OLDLOG_DELAY:-0}"
      if [ -n "${FAKE_OLD_LOG+x}" ]; then printf '%b' "$FAKE_OLD_LOG"; else printf '{"msg":"scheduler started"}\n'; fi
      filler
    fi
    exit 0 ;;
  image)  # image inspect -f {{.Id}} 參照或 ID；image ls -q --no-trunc 參照（不存在時輸出空的）
    echo "docker $*" >> "$CALL_LOG"
    if [ "${2:-}" = ls ]; then
      [ "${FAKE_IMAGE_LS_RC:-0}" = 0 ] || exit "$FAKE_IMAGE_LS_RC"
      ref="${*: -1}"
      [ -e "$WORK_STATE/$(img_key "$ref")" ] && cat "$WORK_STATE/$(img_key "$ref")" && echo
      exit 0
    fi
    ref="$5"
    # T-094：build 之後讀 image ID 變慢（FAKE_IMGID_DELAY；讓最後判斷之前的步驟拖過時點）
    [ -e "$WORK_STATE/bn_backend" ] && [ ! -e "$WORK_STATE/upped" ] && fake_delay "${FAKE_IMGID_DELAY:-0}"
    case "$ref" in
      sha256:*) grep -qxF -- "$ref" "$WORK_STATE"/img_* 2>/dev/null || exit 1; echo "$ref"; exit 0 ;;
    esac
    [ -e "$WORK_STATE/$(img_key "$ref")" ] || exit 1
    cat "$WORK_STATE/$(img_key "$ref")"; echo; exit 0 ;;
  tag)  # tag 來源 目的；第 n 次：FAKE_TAG_FAIL_AT 失敗、FAKE_TAG_KILL_AT 中斷 deploy.sh
    echo "docker $*" >> "$CALL_LOG"
    n=$(($(st_get tag_n 0) + 1)); st_set tag_n "$n"
    if [ "$n" = "${FAKE_TAG_KILL_AT:-}" ]; then kill_deploy; exit 1; fi
    [ "$n" = "${FAKE_TAG_FAIL_AT:-}" ] && exit 1
    # FAKE_TAG_CLOBBER_AT：第 n 次打標籤時，第 1 次打的那個標籤被改成別的 image（發布清單前的整組重新核對要擋下）
    [ "$n" = 1 ] && st_set tag_first "$3"
    if [ "$n" = "${FAKE_TAG_CLOBBER_AT:-}" ]; then st_set "$(img_key "$(st_get tag_first)")" "sha256:$(printf '%064d' 0 | tr 0 e)"; fi
    # FAKE_TAG_WRONG_AT：打標籤「成功」但指到別的 image（核對要擋下）
    if [ "$n" = "${FAKE_TAG_WRONG_AT:-}" ]; then st_set "$(img_key "$3")" "sha256:$(printf '%064d' 0 | tr 0 e)"; exit 0; fi
    case "$2" in
      sha256:*) grep -qxF -- "$2" "$WORK_STATE"/img_* 2>/dev/null || exit 1; id="$2" ;;
      *) [ -e "$WORK_STATE/$(img_key "$2")" ] || exit 1; id="$(cat "$WORK_STATE/$(img_key "$2")")" ;;
    esac
    st_set "$(img_key "$3")" "$id"
    exit 0 ;;
  ps)  # ps -a --filter name=^/名稱$ --format {{.State}}
    echo "docker $*" >> "$CALL_LOG"
    [ "${FAKE_PS_RC:-0}" = 0 ] || exit "$FAKE_PS_RC"
    name="${4#name=^/}"; name="${name%\$}"
    case "$name" in
      stock_trading-migrator-*) [ "${FAKE_PS_MIGRATOR_RC:-0}" = 0 ] || exit "$FAKE_PS_MIGRATOR_RC"; st_get migrator_state ""; echo ;;
      *) if [ -e "$WORK_STATE/c_$name" ]; then echo running; else echo; fi ;;
    esac
    exit 0 ;;
  rm)  # rm -fv 名稱…
    echo "docker $*" >> "$CALL_LOG"; shift 2
    if [ "${FAKE_TRIAL_LEAK:-0}" != 1 ]; then for c in "$@"; do rm -f "$WORK_STATE/c_$c"; done; fi
    exit 0 ;;
  network)
    echo "docker $*" >> "$CALL_LOG"
    case "$2" in
      create) [ "${FAKE_NET_CREATE_RC:-0}" = 0 ] || exit "$FAKE_NET_CREATE_RC"; : > "$WORK_STATE/n_$4" ;;
      rm) [ "${FAKE_TRIAL_LEAK:-0}" = 1 ] || rm -f "$WORK_STATE/n_$3" ;;
      ls) n="${5#name=^}"; n="${n%\$}"; if [ -e "$WORK_STATE/n_$n" ]; then echo netid123; fi ;;
    esac
    exit 0 ;;
  stop) echo "docker $*" >> "$CALL_LOG"; if [ "${FAKE_STOP_WORKS:-1}" = 1 ]; then st_set migrator_state exited; fi; exit 0 ;;
  kill) echo "docker $*" >> "$CALL_LOG"; if [ "${FAKE_KILL_WORKS:-1}" = 1 ]; then st_set migrator_state exited; fi; exit 0 ;;
  run)
    echo "docker $*" >> "$CALL_LOG"
    case " $* " in
      *" run -d --name "*)
        # 臨時密碼只經環境變數（-e POSTGRES_PASSWORD 不帶值）
        case " $* " in *" -e POSTGRES_PASSWORD "*) ;; *) echo "PW_NOT_FROM_ENV" >> "$CALL_LOG" ;; esac
        [ "${#POSTGRES_PASSWORD}" -ge 16 ] || echo "PW_MISSING" >> "$CALL_LOG"
        st_set pw "${POSTGRES_PASSWORD:-}"
        : > "$WORK_STATE/c_$4"
        [ "${FAKE_TRIALPG_RC:-0}" = 0 ] || exit "$FAKE_TRIALPG_RC"
        echo cid; exit 0 ;;
      *" -e PGPASSWORD "*)
        [ "${PGPASSWORD:-}" = "$(st_get pw)" ] || echo "MARKER_PW_DIFF" >> "$CALL_LOG"
        case " $* " in *"postgres://"*) echo "MARKER_DSN_IN_ARGV" >> "$CALL_LOG" ;; esac
        st_set dsn "postgres://${PGUSER:-}:${PGPASSWORD:-}@${PGHOST:-}:${PGPORT:-}/${PGDATABASE:-}?sslmode=${PGSSLMODE:-}"
        echo "${FAKE_MARKER-t}"; exit 0 ;;
      *" -migrate=status "*|*" -migrate=up "*)
        case " $* " in *" -e DATABASE_DSN "*) ;; *) echo "DSN_NOT_FROM_ENV" >> "$CALL_LOG" ;; esac
        [ "${DATABASE_DSN:-}" = "$(st_get dsn)" ] || echo "DSN_DIFF" >> "$CALL_LOG"
        case " $* " in
          *" -migrate=status "*) printf '%b' "${FAKE_TS_OUT-${FAKE_MS1_OUT-$DEFAULT_STATUS}}"; exit "${FAKE_TS_RC:-0}" ;;
        esac
        printf 'migrate: step version=81 end=x duration=1s result=ok\nmigrate: after pending %s\n' "${FAKE_TU_AFTER:--}"; exit "${FAKE_TU_RC:-0}" ;;
    esac
    echo "fake docker: 沒預期的 run：$*" >&2; exit 97 ;;
  exec)
    case " $* " in
      *" pg_isready "*) echo "docker $*" >> "$CALL_LOG"; exit "${FAKE_PGREADY_RC:-0}" ;;
      *" --schema-only "*) echo "docker $*" >> "$CALL_LOG"; echo "-- fake schema"; exit "${FAKE_DUMP_SCHEMA_RC:-0}" ;;
      *" --data-only "*) echo "docker $*" >> "$CALL_LOG"; echo "-- fake data"; exit "${FAKE_DUMP_DATA_RC:-0}" ;;
      *" -Fc "*)
        echo "docker $*" >> "$CALL_LOG"
        [ "${FAKE_BACKUP_RC:-0}" = 0 ] || exit "$FAKE_BACKUP_RC"
        # FAKE_BACKUP_PLANT_OLD：寫備份的同時，正式檔名出現同名的東西（開頭的「已經存在」檢查之後才出現）：
        #   1＝一般檔（內容 OLD）、dir＝目錄、symlink＝指向另一個目錄的符號連結
        if [ "${FAKE_BACKUP_PLANT_OLD:-0}" != 0 ]; then
          t="$(readlink /proc/$$/fd/1)"
          case "$t" in
            *.partial)
              case "$FAKE_BACKUP_PLANT_OLD" in
                1) printf 'OLD' > "${t%.partial}" ;;
                dir) mkdir "${t%.partial}" ;;
                symlink) mkdir -p "$WORK_STATE/elsewhere" && /usr/bin/ln -s "$WORK_STATE/elsewhere" "${t%.partial}" ;;
              esac ;;
          esac
        fi
        printf 'PGDMP-fake'; exit 0 ;;
      *" pg_restore -l "*) echo "docker $*" >> "$CALL_LOG"; cat >/dev/null; exit "${FAKE_RESTORE_L_RC:-0}" ;;
      *"CREATE TABLE t087_trial_target"*) echo "docker $*" >> "$CALL_LOG"; exit "${FAKE_MARKER_CREATE_RC:-0}" ;;
      *" -U trial -d trial "*) echo "docker $*" >> "$CALL_LOG"; cat >/dev/null; exit "${FAKE_RESTORE_RC:-0}" ;;
      *"pg_control_system"*)
        # 腳本用 DB_CONTAINER／DB_NAME 查的實例識別（第 n 次：FAKE_INST<n>）
        echo "docker $*" >> "$CALL_LOG"
        BT_N=$(($(st_get inst_n 0) + 1)); st_set inst_n "$BT_N"
        # FAKE_INST_KILL_AT：第 n 次查實例時中斷 deploy.sh（模擬 down 之後、確認實例之前被中斷）
        if [ "$BT_N" = "${FAKE_INST_KILL_AT:-}" ]; then kill_deploy; exit 1; fi
        v="FAKE_INST${BT_N}"
        printf '%s\n' "${!v-${FAKE_INST-$DEFAULT_INST}}"; exit 0 ;;
      *"goose_db_version"*)
        # T-092：已套用的版本清單（第 n 次：FAKE_APPLIED<n>；FAKE_APPLIED_NOW 一律用它；否則看正式 migrator 有沒有套用過）
        echo "docker $*" >> "$CALL_LOG"
        [ "${FAKE_APPLIED_RC:-0}" = 0 ] || exit "$FAKE_APPLIED_RC"
        n=$(($(st_get applied_n 0) + 1)); st_set applied_n "$n"
        v="FAKE_APPLIED${n}"
        if [ -n "${!v+x}" ]; then echo "${!v}"
        elif [ -n "${FAKE_APPLIED_NOW+x}" ]; then echo "$FAKE_APPLIED_NOW"
        elif [ "$(st_get migrated 0)" = 1 ]; then echo 1,2,80,81
        else echo 1,2,80; fi
        exit 0 ;;
      # T-094：部署後驗證查這次重啟回收的 aborted（FAKE_ABORTED_OUT）
      *"status = 'aborted'"*)
        echo "docker $*" >> "$CALL_LOG"; printf '%s\n' "${14}" > "$WORK_STATE/aborted_sql"
        printf '%b' "${FAKE_ABORTED_OUT-0|-\n}"; exit 0 ;;
      # T-094：job_runs 的 running 名稱
      *"FROM job_runs WHERE status = 'running'"*"string_agg"*|*"string_agg"*"FROM job_runs WHERE status = 'running'"*)
        echo "docker $*" >> "$CALL_LOG"; printf '%b' "${FAKE_RUNNING_LIST-daily_close@12-03 15:00\n}"; exit 0 ;;
      # T-094：排程與工作表（第 n 次：FAKE_JOBS<n>_OUT；FAKE_JOBS_DELAY／FAKE_JOBS_RC）
      *"chip_sync_jobs"*)
        echo "docker $*" >> "$CALL_LOG"; printf '%s\n' "${14}" > "$WORK_STATE/jobs_sql"
        n=$(($(st_get jobs_n 0) + 1)); st_set jobs_n "$n"
        fake_delay "${FAKE_JOBS_DELAY:-0}"
        [ "${FAKE_JOBS_RC:-0}" = 0 ] || exit "$FAKE_JOBS_RC"
        v="FAKE_JOBS${n}_OUT"
        printf '%b' "${!v-${FAKE_JOBS_OUT-0|0|0|0|0\n}}"; exit 0 ;;
      # T-094：收盤批次（after_close）
      *"sr_zone_verify"*)
        echo "docker $*" >> "$CALL_LOG"; printf '%s\n' "${14}" > "$WORK_STATE/close_sql"
        [ "${FAKE_CLOSE_RC:-0}" = 0 ] || exit "$FAKE_CLOSE_RC"
        printf '%b' "${FAKE_CLOSE_OUT-success|true|success|true|0\n}"; exit 0 ;;
      *"pg_stat_activity"*)
        echo "docker $*" >> "$CALL_LOG"
        case " $* " in
          *pg_cancel_backend*) if [ "${FAKE_CANCEL_WORKS:-1}" = 1 ]; then st_set sessions 0; fi; echo 1; exit 0 ;;
          *pg_terminate_backend*) if [ "${FAKE_TERMINATE_WORKS:-1}" = 1 ]; then st_set sessions 0; fi; echo 1; exit 0 ;;
        esac
        [ "${FAKE_SESSIONS_RC:-0}" = 0 ] || exit "$FAKE_SESSIONS_RC"
        st_get sessions "${FAKE_SESSIONS:-0}"; echo; exit 0 ;;
    esac ;;
esac
if [ "${1:-}" = "exec" ]; then
  # 只認 deploy.sh 的形式：exec -e PGOPTIONS=… 容器 psql -U 帳號 -d 資料庫 -X -v ON_ERROR_STOP=1 -qtAc SQL（⛔ 不帶 -i）
  echo "docker $*" >> "$CALL_LOG"
  [ "$(readlink /proc/$$/fd/0)" = /dev/null ] || echo "STDIN_NOT_DEVNULL exec" >> "$CALL_LOG"
  if [ "$#" -ne 14 ] || [ "$2" != "-e" ] || [ "${3%%=*}" != PGOPTIONS ] || [ "$5" != psql ] || [ "$6" != -U ] || [ "$8" != -d ] \
     || [ "${10}" != -X ] || [ "${11}" != -v ] || [ "${12}" != ON_ERROR_STOP=1 ] || [ "${13}" != -qtAc ] || [ -z "${14}" ]; then
    echo "fake docker: 沒預期的 exec：$*" >&2; exit 97
  fi
  printf '%s\n' "${14}" > "$WORK_STATE/bt_sql"
  bt_count bt_exec
  [ "$(bt IGNORE_TERM 0)" = 1 ] && trap '' TERM
  fake_delay "$(bt EXEC_DELAY 0)"
  echo "FAKE-PSQL-STDERR-7c1e" >&2
  rc="$(bt RC 0)"
  [ "$rc" = 0 ] || exit "$rc"
  printf '%b' "$(bt OUT '0|0\n')"
  exit 0
fi
[ "${1:-}" = "compose" ] || { echo "fake docker: 沒預期的呼叫：$*" >&2; exit 97; }
shift
# 全域選項：-f FILE --project-directory DIR。T-092 第五輪：第二個 -f 是 deploy.sh 的 override（換掉 backend 的 image）
OV_IMAGE=""
while [ $# -gt 0 ]; do
  case "$1" in
    -f)
      case "$2" in
        */.deploy-dbcheck-*.yml)
          OV_IMAGE="$(sed -n 's/^    image: //p' "$2")"
          echo "compose-override image=$OV_IMAGE pull_policy=$(sed -n 's/^    pull_policy: //p' "$2")" >> "$CALL_LOG" ;;
      esac
      shift 2 ;;
    --project-directory) shift 2 ;;
    *) break ;;
  esac
done
echo "compose $*" >> "$CALL_LOG"
# run 用的 backend image ID：有 override 就是它（⛔ 不存在時跟 pull_policy never 一樣失敗），否則是 latest
run_image_id() {
  if [ -n "$OV_IMAGE" ]; then st_get "$(img_key "$OV_IMAGE")"; else st_get "$(img_key stock_trading-backend:latest)"; fi
}
# FAKE_NOMIG_IMG=字母：ID 是那個字母的 image 不認得 -migrate（例如部署前的舊 image a）
run_image_lacks_migrate() {
  local id; id="$(run_image_id)"
  [ -z "$id" ] && return 0
  [ -n "${FAKE_NOMIG_IMG:-}" ] && [[ "$id" == sha256:${FAKE_NOMIG_IMG}* ]]
}
# run／exec 預設會讀 stdin：deploy.sh 必須把 stdin 換成 /dev/null（在終端機執行時，timeout 底下的 docker
# 是背景程序群組，讀終端機會被 SIGTTIN 停住）。FAKE_READ_STDIN=1 時真的讀一次，模擬 compose 的行為。
case "$1" in
  run|exec)
    [ "$(readlink /proc/$$/fd/0)" = /dev/null ] || echo "STDIN_NOT_DEVNULL $1" >> "$CALL_LOG"
    if [ "${FAKE_READ_STDIN:-0}" = 1 ]; then read -r -t 5 _ || true; fi ;;
esac
case "$1" in
  config)
    [ "${FAKE_CONFIG_RC:-0}" = 0 ] || exit "$FAKE_CONFIG_RC"
    if [ "${2:-}" = "--images" ]; then
      [ "${FAKE_IMAGES_RC:-0}" = 0 ] || exit "$FAKE_IMAGES_RC"
      echo "stock_trading-${3:-backend}"
      exit 0
    fi
    # T-094：config --format json（部署後驗證的鍵名）。照 compose 的縮排：services 2 格、backend 4 格、environment 6 格、鍵 8 格；
    # FAKE_CONFIG_JSON_EXTRA：backend 多出來的鍵（一行一個，照 compose 的 JSON 跳脫）
    if [ "${2:-}" = "--format" ] && [ "${3:-}" = json ]; then
      printf '{\n  "name": "stock_trading",\n  "services": {\n    "backend": {\n      "environment": {\n'
      printf '%b' "${FAKE_CONFIG_JSON_EXTRA-}"
      printf '        "A_KEY": "x",\n        "AUTH_JWT_SECRET": "%s",\n        "REDIS_ADDR": "redis:6379"\n      },\n' "$FAKE_JWT_MARKER"
      printf '      "image": "x",\n      "labels": {\n        "PATH": "label"\n      }\n    },\n    "python-server": {\n      "environment": {\n        "PY_ONLY": "p"\n      }\n    }\n  }\n}\n'
      exit 0
    fi
    if [ "${2:-}" = "--services" ]; then
      printf 'backend\npython-server\npython-worker\n'
      exit 0
    fi
    printf 'name: stock_trading\nservices:\n  backend:\n    environment:\n'
    printf '      A_KEY: x\n'
    if [ "${FAKE_JWT_LINE+x}" ]; then
      printf '%s\n' "$FAKE_JWT_LINE"
    else
      printf '      AUTH_JWT_SECRET: %s\n' "$FAKE_JWT_MARKER"
    fi
    printf '      REDIS_ADDR: redis:6379\n'
    printf '    image: x\n  python-server:\n    environment:\n'
    printf '      AUTH_JWT_SECRET: change-me\n'
    ;;
  build)
    [ "${2:-}" = "${FAKE_BUILD_FAIL:-}" ] && exit 1
    # T-092：每次 build 產生新的 image ID（第 n 次用 bcdef 的第 n 個字母）
    n=$(($(st_get "bn_$2" 0) + 1)); st_set "bn_$2" "$n"
    # T-094：build 期間時間往前跳（FAKE_JUMP_AT_BUILD 秒；只在 build backend 時寫一次）
    [ "$2" = backend ] && [ -n "${FAKE_JUMP_AT_BUILD:-}" ] && echo "$FAKE_JUMP_AT_BUILD" > "$WORK_STATE/now_jump"
    case "$2" in backend) i=1 ;; python-server) i=2 ;; *) i=3 ;; esac
    st_set "img_stock_trading-$2_latest" "sha256:$(printf '%063d' 0 | tr 0 "$(echo bcdef | cut -c"$n")")$i"
    exit 0 ;;
  run)
    case " $* " in
      # 先確認 image 認得旗標（grep 執行檔，⛔ 不執行它）
      *" --entrypoint grep backend -qF check-config ./trading-backend "*)
        fake_delay "${FAKE_PROBE_DELAY:-0}"
        [ "${FAKE_NO_FLAG:-0}" = 1 ] && exit 1
        exit "${FAKE_PROBE_RC:-0}" ;;
      # T-087：確認新 image 認得 -migrate（grep 執行檔）
      *" --entrypoint grep backend -qF migrate-statement-timeout ./trading-backend "*)
        [ "${FAKE_NO_MIGRATE_FLAG:-0}" = 1 ] && exit 1
        run_image_lacks_migrate && exit 1
        exit 0 ;;
      # T-087：正式套用（具名容器）。外層 timeout 砍掉 CLI 時（TERM），容器的狀態留在 running（模擬 CLI 退出、容器還在跑）
      *" --name stock_trading-migrator-"*" backend ./trading-backend -migrate=up "*)
        st_set migrator_state running
        printf 'migrate: step version=81 end=x duration=1s result=ok\n'
        fake_delay "${FAKE_MUP_DELAY:-0}"
        [ "${FAKE_MUP_LEAVE_RUNNING:-0}" = 1 ] || st_set migrator_state ""
        # 結束碼 5（基準不符）⛔ 沒有套用；其他（成功、套到一半）都改了 DB 的版本紀錄
        [ "${FAKE_MUP_RC:-0}" = 5 ] || st_set migrated 1
        exit "${FAKE_MUP_RC:-0}" ;;
      # T-087：-migrate=status（第 n 次：FAKE_MS<n>_OUT／RC）
      # 沒有指定輸出時跟著假 DB 的狀態走（T-092 複審第四輪）：版本清單＝FAKE_MIG_APPLIED、FAKE_APPLIED_NOW、或看正式 migrator 有沒有套用過；
      # 實例＝FAKE_MIG_INST（模擬 compose 的 DSN 指到別的 DB），否則是預設的實例
      *" backend ./trading-backend -migrate=status "*)
        [ -n "$OV_IMAGE" ] && [ -z "$(run_image_id)" ] && exit 1
        BT_N=$(($(st_get ms_n 0) + 1)); st_set ms_n "$BT_N"
        # T-094：套用之後那一次（第 2 次）卡住、忽略 TERM（FAKE_MS2_HANG=秒數）
        if [ "$BT_N" = 2 ] && [ -n "${FAKE_MS2_HANG:-}" ]; then trap '' TERM; fake_delay "$FAKE_MS2_HANG"; fi
        v="FAKE_MS${BT_N}_OUT"; r="FAKE_MS${BT_N}_RC"
        if [ -n "${!v+x}" ]; then printf '%b' "${!v}"
        elif [ -n "${FAKE_MS_OUT+x}" ]; then printf '%b' "$FAKE_MS_OUT"
        else
          a="${FAKE_MIG_APPLIED-${FAKE_APPLIED_NOW-}}"
          if [ -z "$a" ]; then if [ "$(st_get migrated 0)" = 1 ]; then a=1,2,80,81; else a=1,2,80; fi; fi
          printf 'migrate: pending -\nmigrate: fingerprint %s\nmigrate: instance %s\n' \
            "$(printf '%s' "$a" | sha256sum | cut -c1-64)" "${FAKE_MIG_INST-$DEFAULT_INST}"
        fi
        exit "${!r:-0}" ;;
      # 一定要寫出執行檔：只帶旗標的話，真的 container 會把旗標當成程式去執行
      *" backend ./trading-backend -check-config "*)
        fake_delay "${FAKE_CHECK_DELAY:-0}"
        exit "${FAKE_CHECK_RC:-0}" ;;
      *) echo "RUN_WITHOUT_EXECUTABLE" >> "$CALL_LOG"; exit 98 ;;
    esac ;;
  down)
    # FAKE_DOWN_PARTIAL：只停掉列出的服務、回傳失敗
    if [ -n "${FAKE_DOWN_PARTIAL:-}" ]; then
      for s in $FAKE_DOWN_PARTIAL; do rm -f "$WORK_STATE/svc_$s"; done
      exit 1
    fi
    [ "${FAKE_DOWN_RC:-0}" = 0 ] || exit "$FAKE_DOWN_RC"
    rm -f "$WORK_STATE"/svc_*
    exit 0 ;;
  up)
    case " $* " in *" --build "*) echo "UP_WITH_BUILD" >> "$CALL_LOG" ;; esac
    [ "${FAKE_UP_RC:-0}" = 0 ] || exit "$FAKE_UP_RC"
    # FAKE_UP_NOOP：up 回報成功、容器卻沒有換（最終檢查的 image 核對要擋下）
    if [ "${FAKE_UP_NOOP:-0}" = 1 ]; then : > "$WORK_STATE/upped"; exit 0; fi
    # 跟真的 compose 一樣：沒有 --force-recreate 時，還在跑的容器⛔ 不會因為標籤改了就重建
    force=0; case " $* " in *" --force-recreate "*) force=1 ;; esac
    for s in backend python-server python-worker; do
      cur="$(st_get "svc_$s" "")"
      if [ "$force" = 1 ] || [ "${cur%% *}" != running ]; then
        case "$s" in backend) r="${FAKE_RESTARTS:-0}" ;; python-worker) r="${FAKE_PYW_RESTARTS:-0}" ;; *) r=0 ;; esac
        st_set "svc_$s" "running $r $(st_get "img_stock_trading-${s}_latest")"
      fi
    done
    : > "$WORK_STATE/upped"
    date +%s.%N > "$WORK_STATE/up_at"
    exit 0 ;;
  ps)  # ps [-a] -q 服務
    # T-094：FAKE_PS_IGNORE_TERM=1 時 up 之後的 compose ps 忽略 TERM（只有 timeout -k 的 KILL 停得下來）
    if [ -e "$WORK_STATE/upped" ]; then [ "${FAKE_PS_IGNORE_TERM:-0}" = 1 ] && trap '' TERM; fake_delay "${FAKE_PS_DELAY:-0}"; else fake_delay "${FAKE_SVC_PS_DELAY:-0}"; fi
    all=0; [ "${2:-}" = -a ] && all=1
    s="${*: -1}"
    cur="$(st_get "svc_$s" "")"
    if [ -n "$cur" ] && { [ "$all" = 1 ] || [ "${cur%% *}" = running ]; }; then echo "cid_$s"; fi
    exit 0 ;;
  exec)
    # wget 要帶單次逾時（-T）
    case " $* " in *" wget -q -T "*) ;; *) echo "WGET_WITHOUT_TIMEOUT" >> "$CALL_LOG" ;; esac
    be="$(st_get svc_backend "")"
    [ "${be%% *}" = running ] || exit 1
    # T-092：從 backend 容器打 python-server 的 /health。FAKE_PY_HEALTH：fail（一律失敗）、fail_after_up（up 之後才失敗）、
    # fail_new（python-server 跑的不是部署前的 image——ID 開頭不是 a——就失敗）
    case " $* " in
      # T-094：backend 的 / （前端入口；FAKE_UI_ENTRY）
      *" http://127.0.0.1:8080/ "*)
        echo "UI_FETCH" >> "$CALL_LOG"
        printf '<html><script type="module" src="/assets/%s"></script></html>\n' "${FAKE_UI_ENTRY:-index-AbC123.js}"; exit 0 ;;
      *"http://python-server:8001/health"*)
        p="$(st_get svc_python-server "")"
        [ "${p%% *}" = running ] || exit 1
        case "${FAKE_PY_HEALTH:-ok}" in
          fail) exit 1 ;;
          fail_after_up) [ -e "$WORK_STATE/upped" ] && exit 1 ;;
          fail_new) case "${p##* }" in sha256:a*) ;; *) exit 1 ;; esac ;;
        esac
        exit 0 ;;
    esac
    # backend 的 /health：up 之前（留回滾目標、--preflight 的檢查）由 FAKE_GATE_BE 控制；up 之後照 readiness 的設定
    if [ ! -e "$WORK_STATE/upped" ]; then
      [ "${FAKE_GATE_BE:-ok}" = fail ] && exit 1
      exit 0
    fi
    echo "BE_HEALTH_AFTER_UP" >> "$CALL_LOG"
    [ "${FAKE_HEALTH_IGNORE_TERM:-0}" = 1 ] && trap '' TERM
    fake_delay "${FAKE_HEALTH_DELAY:-0}"
    n=$(($(cat "$WORK_STATE/health" 2>/dev/null || echo 0) + 1))
    echo "$n" > "$WORK_STATE/health"
    [ "$n" -ge "${FAKE_HEALTH_AFTER:-1}" ] && [ "${FAKE_HEALTH_NEVER:-0}" = 0 ] && exit 0
    exit 1 ;;
  *) echo "fake docker: 沒預期的 compose 子指令：$*" >&2; exit 97 ;;
esac
EOF

cat > "$FAKEBIN/timeout" <<'EOF'
#!/bin/bash
# 假 timeout：記下回測檢查的 docker inspect／exec 是怎麼包的，再交給真的 timeout（行為不變）；
# 每一次的完整參數另外記在 $WORK_STATE/argv（驗臨時密碼與 DSN ⛔ 不在程序參數裡）
printf '%s\n' "timeout $*" >> "$WORK_STATE/argv"
case " $* " in
  *" docker inspect -f {{.State.Running}} "*|*" docker exec "*) echo "TIMEOUT $*" >> "$CALL_LOG" ;;
esac
exec /usr/bin/timeout "$@"
EOF

cat > "$FAKEBIN/ln" <<'EOF'
#!/bin/bash
# 假 ln：FAKE_LN_FAIL=1 時連結失敗、⛔ 不動檔案（T-087 review 的備份反例）；其他照真的 ln
echo "ln $*" >> "$CALL_LOG"
[ "${FAKE_LN_FAIL:-0}" = 1 ] && exit 1
exec /usr/bin/ln "$@"
EOF

cat > "$FAKEBIN/mv" <<'EOF'
#!/bin/bash
# 假 mv：換上未完成標記（目的地是 .deploy-incomplete）的第 n 次，FAKE_MV_FAIL_AT=n 時失敗、⛔ 不動檔案；其他照真的 mv
for last; do :; done
case "$last" in
  */.deploy-incomplete)
    n=$(($(cat "$WORK_STATE/mv_n" 2>/dev/null || echo 0) + 1)); echo "$n" > "$WORK_STATE/mv_n"
    [ "$n" = "${FAKE_MV_FAIL_AT:-}" ] && exit 1 ;;
esac
exec /usr/bin/mv "$@"
EOF

cat > "$FAKEBIN/date" <<'EOF'
#!/bin/bash
# T-094：假的「現在」。只有 date +%s 換成 FAKE_NOW_EPOCH＋（真的經過的秒數），時間照樣往前走；其他形式照真的 date
# FAKE_FROZEN=1：時間不走（判斷到秒的邊界案例）；$WORK_STATE/now_jump：額外往前跳的秒數（假 build 時用 FAKE_JUMP_AT_BUILD 寫入）
if [ "$*" = "+%s" ] && [ -n "${FAKE_NOW_EPOCH:-}" ]; then
  el=$(( $(/usr/bin/date +%s) - FAKE_T0 )); [ "${FAKE_FROZEN:-0}" = 1 ] && el=0
  echo $(( FAKE_NOW_EPOCH + el + $(cat "$WORK_STATE/now_jump" 2>/dev/null || echo 0) ))
  exit 0
fi
exec /usr/bin/date "$@"
EOF

cat > "$FAKEBIN/hook" <<'EOF'
#!/bin/bash
# T-094：deploy.sh 的測試掛鉤（DEPLOY_TEST_HOOK）。FAKE_HOOK_<位置>（- 換成 _）：sleep:秒、fifo（第 2 個參數的位置換成 FIFO）
# 前面可以加「n:」只在第 n 次觸發（例如 3:sleep:5）；FAKE_HOOK_REWRITE 有值時，觸發時先把第 2 個參數的檔案改寫成它
v="FAKE_HOOK_${1//-/_}"
echo "HOOK $1" >> "$CALL_LOG"
spec="${!v:-}"
[ -n "$spec" ] || exit 0
n=$(($(cat "$WORK_STATE/hook_${1}" 2>/dev/null || echo 0) + 1)); echo "$n" > "$WORK_STATE/hook_${1}"
if [[ "$spec" =~ ^([0-9]+):(.*)$ ]]; then [ "${BASH_REMATCH[1]}" = "$n" ] || exit 0; spec="${BASH_REMATCH[2]}"; fi
echo "HOOK-FIRED $1" >> "$CALL_LOG"
[ -n "${FAKE_HOOK_REWRITE:-}" ] && [ -n "${2:-}" ] && printf '%s\n' "$FAKE_HOOK_REWRITE" > "$2"
case "$spec" in
  sleep:*) /bin/sleep "${spec#sleep:}" ;;
  fifo) rm -f -- "$2"; mkfifo -- "$2" ;;
esac
exit 0
EOF

cat > "$FAKEBIN/sleep" <<'EOF'
#!/bin/bash
# 真的等（readiness 的上限是總截止時間，時間要真的經過）；測試把間隔設成 1 秒
echo "sleep $*" >> "$CALL_LOG"
exec /bin/sleep "$@"
EOF
chmod +x "$FAKEBIN"/*

# ── 每個案例的目錄 ────────────────────────────────────────────
# T-094：EXTRA_SED＝案例自己要加的 sed（例如改 DEPLOY_WINDOWS、STOP_POLL_SEC）
EXTRA_SED=()
# T-092：假的 image ID（字母重複 63 次＋服務序號）；a＝部署前、b 起＝每次 build
SVCS=(backend python-server python-worker)
fid() { printf 'sha256:%s%s' "$(printf '%063d' 0 | tr 0 "$1")" "$2"; }
# $CASE/scripts/{deploy.sh,compose.yml,.env}、$CASE/redis/.env、$CASE/meminfo、$CASE/calls
setup_case() {
  CASE="$WORK/case.$1"
  rm -rf "$CASE"
  mkdir -p "$CASE/scripts" "$CASE/redis" "$CASE/build" "$CASE/state"
  # readiness 的上限縮短（總上限 ${READY_T:-4} 秒、單次 ${READY_REQ:-2} 秒、間隔 1 秒），測試才不用等 90 秒
  # T-094：KEEP_T=1 時保留正式的上限（停機預算、時段邊界的案例要用正式的數字）
  local tsed=()
  if [ "${KEEP_T:-0}" != 1 ]; then
    tsed=(-e "s#^READY_TIMEOUT_SEC=90\$#READY_TIMEOUT_SEC=${READY_T:-4}#"
      -e "s#^READY_INTERVAL_SEC=2\$#READY_INTERVAL_SEC=1#"
      -e "s#^READY_REQUEST_TIMEOUT_SEC=5\$#READY_REQUEST_TIMEOUT_SEC=${READY_REQ:-2}#"
      -e "s#^CHECK_CONFIG_TIMEOUT_SEC=120\$#CHECK_CONFIG_TIMEOUT_SEC=2#"
      -e "s#^BACKTEST_CHECK_TIMEOUT_SEC=15\$#BACKTEST_CHECK_TIMEOUT_SEC=1#"
      -e "s#^STOP_WAIT_SEC=60\$#STOP_WAIT_SEC=2#" -e "s#^CANCEL_WAIT_SEC=30\$#CANCEL_WAIT_SEC=2#" -e "s#^STOP_POLL_SEC=5\$#STOP_POLL_SEC=1#"
      -e "s#^MIGRATE_OUTER_TIMEOUT_SEC=960\$#MIGRATE_OUTER_TIMEOUT_SEC=${OUTER_T:-960}#"
      -e "s#^DOCKER_CALL_TIMEOUT_SEC=15\$#DOCKER_CALL_TIMEOUT_SEC=2#" -e "s#^PY_READY_TIMEOUT_SEC=60\$#PY_READY_TIMEOUT_SEC=${PY_T:-3}#"
      -e "s#^SCHED_READY_TIMEOUT_SEC=30\$#SCHED_READY_TIMEOUT_SEC=${SCHED_T:-3}#" -e "s#^FILE_OP_TIMEOUT_SEC=5\$#FILE_OP_TIMEOUT_SEC=${FILEOP_T:-3}#"
      -e "s#^DOWN_TIMEOUT_SEC=120\$#DOWN_TIMEOUT_SEC=${DOWN_T:-120}#" -e "s#^UP_TIMEOUT_SEC=180\$#UP_TIMEOUT_SEC=${UP_T:-180}#"
      -e "s#^BACKUP_TIMEOUT_SEC=1800\$#BACKUP_TIMEOUT_SEC=${BACKUP_T:-1800}#" -e "s#^RESTORE_LIST_TIMEOUT_SEC=300\$#RESTORE_LIST_TIMEOUT_SEC=${RESTORE_T:-300}#")
  fi
  sed -e "s#^PROJECT_DIR=\"/path/to/trading\"#PROJECT_DIR=\"$CASE/build\"#" \
      -e "s#^REDIS_ENV_FILE=\"/path/to/redis-stack/.env\"#REDIS_ENV_FILE=\"$CASE/redis/.env\"#" \
      -e "s#^DB_CONTAINER=\"your-postgres-container\"#DB_CONTAINER=\"${DB_C-fake-pg}\"#" \
      -e "s#^DB_USER=\"your-db-user\"#DB_USER=\"${DB_U-fake_user}\"#" \
      -e "s#^BACKUP_DIR=\"/path/to/db-backups\"#BACKUP_DIR=\"${BK_DIR-$CASE/backup}\"#" \
      ${tsed[@]+"${tsed[@]}"} ${EXTRA_SED[@]+"${EXTRA_SED[@]}"} \
      "$REPO/deploy.sh" > "$CASE/scripts/deploy.sh"
  mkdir -m 700 "$CASE/backup"
  # T-094：build 目錄的前端入口（部署後驗證比對 backend 回的 /）
  mkdir -p "$CASE/build/backend/internal/ui/dist"
  printf '<html><script type="module" src="/assets/%s"></script></html>\n' "${UI_BUILT:-index-AbC123.js}" > "$CASE/build/backend/internal/ui/dist/index.html"
  # T-092：部署前三個服務都在跑部署前的 image（ID 開頭是 a），latest 也指向它
  local i s
  for i in 0 1 2; do
    s="${SVCS[$i]}"
    printf 'running 0 %s' "$(fid a $((i + 1)))" > "$CASE/state/svc_$s"
    printf '%s' "$(fid a $((i + 1)))" > "$CASE/state/img_stock_trading-${s}_latest"
  done
  [ "${KEEP_T:-0}" = 1 ] || for k in READY_TIMEOUT_SEC READY_INTERVAL_SEC READY_REQUEST_TIMEOUT_SEC CHECK_CONFIG_TIMEOUT_SEC BACKTEST_CHECK_TIMEOUT_SEC \
           STOP_WAIT_SEC CANCEL_WAIT_SEC STOP_POLL_SEC MIGRATE_OUTER_TIMEOUT_SEC DOCKER_CALL_TIMEOUT_SEC PY_READY_TIMEOUT_SEC \
           SCHED_READY_TIMEOUT_SEC FILE_OP_TIMEOUT_SEC DOWN_TIMEOUT_SEC UP_TIMEOUT_SEC BACKUP_TIMEOUT_SEC RESTORE_LIST_TIMEOUT_SEC; do
    grep -q "^$k=[0-9]*\$" "$CASE/scripts/deploy.sh" || { echo "  FAIL （測試本身）deploy.sh 找不到 $k"; exit 1; }
  done
  chmod +x "$CASE/scripts/deploy.sh"
  sed -e "s#/path/to/scripts/stock_trading/.env#$CASE/scripts/.env#" \
      -e "s#/path/to/redis-stack/.env#$CASE/redis/.env#" \
      "$REPO/docker-compose.yml" > "$CASE/scripts/compose.yml"
  printf 'AUTH_JWT_SECRET=%s\n' "$FAKE_JWT_MARKER" > "$CASE/scripts/.env"
  chmod 600 "$CASE/scripts/.env"
  printf '# redis\nREDIS_PASSWORD=fake-redis-pw\n' > "$CASE/redis/.env"
  printf 'MemTotal:        8000000 kB\nMemAvailable:    4000000 kB\n' > "$CASE/meminfo"
  : > "$CASE/calls"
}

# run_deploy：在乾淨的環境變數下執行（FAKE_* 由呼叫端用 env 帶入）。
# 外層上限 30 秒（RUN_LIMIT）：deploy.sh 的某個逾時失效時（例如拿掉 timeout -k 的反證），案例判失敗、⛔ 不讓整支測試卡住
# 每次執行前清掉「這一次」的狀態（up 過沒有、各種呼叫的計數）；容器、image、標籤、回滾清單與標記留著，同一個案例可以接著跑
# T-094：預設的「現在」是週六 10:00（台北；週末時段 08:45～23:50），時段相關的案例自己帶 FAKE_NOW_EPOCH
NOW_DEFAULT="$(date -d '2026-12-05 10:00:00 +0800' +%s)"
reset_run() { rm -f "$CASE/state/jobs_n" "$CASE/state/up_at" "$CASE/state/applied_n" "$CASE/state/mv_n" "$CASE/state/upped" "$CASE/state/tag_n" "$CASE/state/health" "$CASE/state/bt_inspect" "$CASE/state/bt_exec" "$CASE/state/inst_n" "$CASE/state/ms_n"; }
run_deploy() {
  local t0=$SECONDS
  reset_run
  /usr/bin/timeout -k 2 "${RUN_LIMIT:-30}" env -i PATH="$FAKEBIN:/usr/bin:/bin" HOME="$WORK" CALL_LOG="$CASE/calls" WORK_STATE="$CASE/state" \
    FAKE_JWT_MARKER="$FAKE_JWT_MARKER" DEPLOY_MEMINFO_FILE="$CASE/meminfo" DEPLOY_RUN_ID=t087test \
    FAKE_NOW_EPOCH="$NOW_DEFAULT" FAKE_T0="$(date +%s)" DEPLOY_TEST_HOOK="$FAKEBIN/hook" "$@" \
    bash "$CASE/scripts/deploy.sh" ${DEPLOY_ARGS:+$DEPLOY_ARGS} "${DEPLOY_ARGV[@]}" < "$WORK/stdin" > "$CASE/out" 2>&1
  RC=$?
  ELAPSED=$((SECONDS - t0))
  # readiness 的上限從 up 開始算（T-092 起 up 之前的步驟變多，整段的秒數⛔ 不代表 readiness 花的時間）
  READY_ELAPSED=-1
  if [ -s "$CASE/state/up_at" ]; then
    READY_ELAPSED="$(awk -v a="$(cat "$CASE/state/up_at")" -v b="$(date +%s.%N)" 'BEGIN { d = b - a; i = int(d); if (d > i) i++; print i }')"
  fi
}
# DEPLOY_ARGV：要原樣傳的參數（含空字串；DEPLOY_ARGS 會被斷詞、帶不了空字串）
DEPLOY_ARGV=()
# stdin 給一個一般檔案（⛔ 不是 /dev/null）：測試本身從 /dev/null 執行時，才驗得出 deploy.sh 有沒有換掉 stdin
printf 'x\n' > "$WORK/stdin"

# run_deploy_tty：在偽終端機裡執行（script(1)），重現 live 的情況：操作者在終端機直接執行 ./deploy.sh
run_deploy_tty() {
  local t0=$SECONDS cmd
  reset_run
  cmd="$(printf '%q ' env -i PATH="$FAKEBIN:/usr/bin:/bin" HOME="$WORK" CALL_LOG="$CASE/calls" \
    WORK_STATE="$CASE/state" FAKE_JWT_MARKER="$FAKE_JWT_MARKER" DEPLOY_MEMINFO_FILE="$CASE/meminfo" \
    FAKE_NOW_EPOCH="$NOW_DEFAULT" FAKE_T0="$(date +%s)" "$@" \
    bash "$CASE/scripts/deploy.sh" ${DEPLOY_ARGS:+$DEPLOY_ARGS})"
  script -qec "$cmd" /dev/null > "$CASE/out" 2>&1
  RC=$?
  ELAPSED=$((SECONDS - t0))
}

called() { grep -q -- "$1" "$CASE/calls"; }
no_secret() { ! grep -q "$FAKE_JWT_MARKER" "$CASE/out" && ! grep -q "STDERR-7c1e" "$CASE/out"; }

# 應該在 down 之前停下的失敗：回傳非 0、⛔ 沒有 down／up、輸出⛔ 沒有假 JWT
expect_stop_before_down() {
  local name="$1"; shift
  if [ "$RC" -eq 0 ]; then ng "$name：應回傳非 0"; return; fi
  if called "^compose down" || called "^compose up"; then ng "$name：⛔ 不能呼叫 down／up"; return; fi
  if ! no_secret; then ng "$name：輸出帶出了 JWT"; return; fi
  for forbidden in "$@"; do
    if called "$forbidden"; then ng "$name：⛔ 不能呼叫 $forbidden"; return; fi
  done
  ok "$name（rc $RC，停在 down 之前）"
}

echo "== 一、deploy.sh 的流程（假 git／docker）"

setup_case normal
run_deploy
order="$(grep -oE '^(git -C [^ ]+ (rev-parse --is-inside-work-tree|status|pull)|compose (config$|config --services|build [a-z-]+|run|down|up|exec)|docker (inspect -f [{][{][.]State[.]Running[}][}]|exec))' "$CASE/calls" \
  | sed -E 's#^git -C [^ ]+ #git #; s#^docker inspect.*#docker inspect-db#' | uniq | tr '\n' '|')"
want="git rev-parse --is-inside-work-tree|git status|docker inspect-db|docker exec|compose config|compose exec|docker exec|git pull|compose config --services|compose build backend|compose build python-server|compose build python-worker|compose run|docker exec|docker inspect-db|docker exec|compose down|compose up|compose exec|docker exec|"
if [ "$RC" -eq 0 ] && [ "$order" = "$want" ] && ! called UP_WITH_BUILD && ! called WGET_WITHOUT_TIMEOUT && called "^compose up -d --no-build$" \
   && called "^compose run --rm --no-deps -T --entrypoint grep backend -qF check-config ./trading-backend$" \
   && called "^compose run --rm --no-deps -T backend ./trading-backend -check-config$" && no_secret; then
  ok "正常：呼叫順序 preflight（回測、工作表檢查）→ config（JWT）→ pull --ff-only → build ×3 → 確認旗標 → check-config → 回測、工作表檢查 → down → up -d --no-build → readiness → 部署後驗證（T-094）"
else
  ng "正常：rc $RC，順序 $order"
fi
if called "pull --ff-only origin main"; then ok "正常：git pull 只允許 fast-forward"; else ng "正常：git pull 沒有 --ff-only"; fi
if called "^compose run" && called "^compose exec" && ! called STDIN_NOT_DEVNULL; then
  ok "正常：compose run／exec 的 stdin 是 /dev/null"
else
  ng "正常：compose run／exec 的 stdin 不是 /dev/null（$(grep -c STDIN_NOT_DEVNULL "$CASE/calls") 次）"
fi
# 2026-11-16 live 第一次部署的重現：在終端機執行、compose run／exec 會讀 stdin → ⛔ 不能卡到逾時
if command -v script >/dev/null 2>&1; then
  setup_case tty; run_deploy_tty FAKE_READ_STDIN=1
  if [ "$RC" -eq 0 ] && [ "$ELAPSED" -le 3 ] && grep -q "部署完成" "$CASE/out"; then
    ok "在終端機執行（compose 會讀 stdin）→ 通過，${ELAPSED} 秒"
  else
    ng "在終端機執行：rc $RC、${ELAPSED} 秒（卡在讀 stdin？）"
  fi
else
  ng "找不到 script(1)，無法重現終端機的情況"
fi

setup_case notgit;   run_deploy FAKE_NOT_GIT=1;      expect_stop_before_down "PROJECT_DIR 不是 git checkout" "pull"
setup_case branch;   run_deploy FAKE_BRANCH=feature; expect_stop_before_down "build 目錄不在部署分支" "pull"
setup_case dirty;    run_deploy FAKE_DIRTY=1;        expect_stop_before_down "build 目錄有本機修改" "pull"
setup_case nocompose; rm "$CASE/scripts/compose.yml"; run_deploy; expect_stop_before_down "compose.yml 不存在" "pull"
setup_case noenv;    rm "$CASE/scripts/.env";        run_deploy; expect_stop_before_down ".env 不存在" "pull"
setup_case perm;     chmod 644 "$CASE/scripts/.env"; run_deploy; expect_stop_before_down ".env 權限不是 600" "pull"
setup_case efpath;   sed -i "s#$CASE/scripts/.env#/elsewhere/.env#" "$CASE/scripts/compose.yml"; run_deploy
expect_stop_before_down "compose.yml 的 env_file 跟 APP_ENV_FILE 不一致" "pull"
setup_case efredis;  sed -i "s#$CASE/redis/.env#/elsewhere/redis.env#" "$CASE/scripts/compose.yml"; run_deploy
expect_stop_before_down "compose.yml 的 env_file 跟 REDIS_ENV_FILE 不一致" "pull"
setup_case redisbad; printf 'REDIS_PASSWORD=a\nOTHER=b\n' > "$CASE/redis/.env"; run_deploy
expect_stop_before_down "Redis 的 .env 不只一行 REDIS_PASSWORD" "pull"
setup_case redisquote; printf 'REDIS_PASSWORD="a b"\n' > "$CASE/redis/.env"; run_deploy
expect_stop_before_down "Redis 的 .env 的值有引號" "pull"
setup_case redismissing; rm "$CASE/redis/.env"; run_deploy
expect_stop_before_down "Redis 的 .env 不存在" "pull"
setup_case pull;     run_deploy FAKE_PULL_RC=1;      expect_stop_before_down "git pull 失敗" "config --services" "^compose build"
setup_case config;   run_deploy FAKE_CONFIG_RC=1;    expect_stop_before_down "compose config 失敗" "pull" "^compose build"
setup_case jwtempty; run_deploy FAKE_JWT_LINE='      AUTH_JWT_SECRET: ""'; expect_stop_before_down "JWT 是空值" "pull" "^compose build"
setup_case jwtmissing; run_deploy FAKE_JWT_LINE='      B_KEY: y'; expect_stop_before_down "backend 沒有 JWT" "pull" "^compose build"
for v in change-me-in-production change-me dev-only-change-me '"change-me"'; do
  setup_case "jwtpub"; run_deploy FAKE_JWT_LINE="      AUTH_JWT_SECRET: $v"
  expect_stop_before_down "JWT 是公開範例值 $v" "pull" "^compose build"
done
setup_case jwtother; run_deploy FAKE_JWT_LINE='      AUTH_JWT_SECRET: change-me-too'
if [ "$RC" -eq 0 ]; then ok "JWT 只是開頭像範例值 → 通過"; else ng "JWT 只是開頭像範例值：rc $RC"; fi
setup_case mem;      printf 'MemAvailable:    1000000 kB\n' > "$CASE/meminfo"; run_deploy
expect_stop_before_down "MemAvailable 低於門檻" "^compose build"
setup_case memmissing; printf 'MemTotal: 1 kB\n' > "$CASE/meminfo"; run_deploy
expect_stop_before_down "讀不到 MemAvailable" "^compose build"
setup_case build;    run_deploy FAKE_BUILD_FAIL=python-server; expect_stop_before_down "build 失敗" "^compose run" "compose build python-worker"
setup_case check;    run_deploy FAKE_CHECK_RC=1;     expect_stop_before_down "新 image 的設定檢查失敗"
setup_case checkhang; run_deploy FAKE_CHECK_DELAY=1000
if [ "$ELAPSED" -le 4 ]; then expect_stop_before_down "新 image 的設定檢查卡住（${ELAPSED} 秒逾時）"; else ng "設定檢查卡住：${ELAPSED} 秒才結束"; fi
# 舊的 binary 會忽略 -check-config、直接啟動整個服務：⛔ 不能執行它
setup_case noflag;   run_deploy FAKE_NO_FLAG=1
expect_stop_before_down "新 image 不認得 -check-config（比 E 舊）" "backend ./trading-backend -check-config"
grep -q "不認得 -check-config" "$CASE/out" || ng "找不到旗標：訊息要說不認得 -check-config"
# 探測本身出錯或逾時：⛔ 不能說成「找不到旗標」（2026-11-16 live 的誤判）
setup_case proberr;  run_deploy FAKE_PROBE_RC=125
expect_stop_before_down "確認旗標的 compose run 出錯（rc 125）" "backend ./trading-backend -check-config"
if grep -q "結束碼 125" "$CASE/out" && ! grep -q "不認得" "$CASE/out"; then ok "compose run 出錯 → 訊息帶結束碼、⛔ 不說找不到旗標"; else ng "compose run 出錯：訊息不對"; fi
setup_case probehang; run_deploy FAKE_PROBE_DELAY=1000
expect_stop_before_down "確認旗標的步驟卡住（${ELAPSED} 秒）" "backend ./trading-backend -check-config"
if [ "$ELAPSED" -le 4 ] && grep -q "確認 -check-config 的步驟逾時" "$CASE/out"; then ok "確認旗標卡住 → 逾時訊息"; else ng "確認旗標卡住：${ELAPSED} 秒、訊息不對"; fi

setup_case down; run_deploy FAKE_DOWN_RC=1
if [ "$RC" -ne 0 ] && called "^compose down" && ! called "^compose up"; then ok "down 失敗 → ⛔ 不 up"; else ng "down 失敗：rc $RC"; fi
setup_case up; run_deploy FAKE_UP_RC=1
if [ "$RC" -ne 0 ] && called "^compose up" && ! called BE_HEALTH_AFTER_UP; then ok "up 失敗 → 回傳非 0"; else ng "up 失敗：rc $RC"; fi
setup_case readylate; run_deploy FAKE_HEALTH_AFTER=3
if [ "$RC" -eq 0 ] && [ "$(grep -c '^BE_HEALTH_AFTER_UP' "$CASE/calls")" -eq 3 ]; then ok "readiness：第 3 次才 ready → 通過"; else ng "readiness 第 3 次：rc $RC"; fi
# readiness 的上限是總截止時間（review 2026-11-16）：總上限 4 秒、單次 2 秒，所有情況都要在約 5 秒內結束
expect_ready_fail_bounded() {   # 秒數從 up 開始算（READY_ELAPSED）
  local name="$1" limit="$2"
  if [ "$RC" -ne 0 ] && [ "$READY_ELAPSED" -ge 0 ] && [ "$READY_ELAPSED" -le "$limit" ] && grep -q "還沒 ready" "$CASE/out"; then
    ok "$name → 回傳非 0，up 之後 ${READY_ELAPSED} 秒結束（上限 ${limit}）"
  else
    ng "$name：rc $RC、up 之後 ${READY_ELAPSED} 秒（上限 ${limit}；整段 ${ELAPSED} 秒）：$(tail -2 "$CASE/out" | tr "\n" " ")"
  fi
}
setup_case readynever; run_deploy FAKE_HEALTH_NEVER=1
n_exec="$(grep -c '^BE_HEALTH_AFTER_UP' "$CASE/calls")"
if [ "$n_exec" -ge 2 ]; then expect_ready_fail_bounded "readiness 一直失敗（確認 $n_exec 次）" 5; else ng "readiness 一直失敗：只確認了 $n_exec 次"; fi
setup_case readyslow; run_deploy FAKE_HEALTH_DELAY=3
expect_ready_fail_bounded "readiness 每次回應要 3 秒（單次上限 2 秒）" 5
setup_case readyhang; run_deploy FAKE_HEALTH_DELAY=1000
expect_ready_fail_bounded "readiness 的請求卡住" 5
setup_case readypshang; run_deploy FAKE_PS_DELAY=1000
expect_ready_fail_bounded "readiness 的 compose ps 卡住" 5
# review 的重現：宣告上限 1 秒、請求要 3 秒 → ⛔ 不能回報成功
READY_T=1 READY_REQ=5 setup_case readyrepro; run_deploy FAKE_HEALTH_DELAY=3
expect_ready_fail_bounded "總上限 1 秒、請求要 3 秒（review 的重現）" 2
setup_case readyslowok; run_deploy FAKE_HEALTH_DELAY=1
if [ "$RC" -eq 0 ] && [ "$ELAPSED" -le 3 ]; then ok "readiness 回應要 1 秒（在上限內）→ 通過"; else ng "readiness 回應 1 秒：rc $RC、${ELAPSED} 秒"; fi
setup_case restarted; run_deploy FAKE_RESTARTS=1
if [ "$RC" -ne 0 ] && ! called BE_HEALTH_AFTER_UP; then ok "RestartCount 不是 0 → 回傳非 0"; else ng "RestartCount 1：rc $RC"; fi

# ── 回測的 pending／running（T-084）────────────────────────
# 假 docker 的回應：FAKE_BT<n>_OUT／RC／RUNNING／MISSING／INSPECT_DELAY／EXEC_DELAY／IGNORE_TERM（n＝第幾次檢查；沒有 n 的套用到每一次）
DB_DELAY=1017   # 卡住的延遲：用少見的秒數，事後才找得出有沒有殘留的 sleep
no_leftover() { /bin/sleep 0.3; ! pgrep -f "^/bin/sleep $DB_DELAY\$" >/dev/null; }
grep_out() { grep -qF -- "$1" "$CASE/out"; }
n_calls() { grep -c -- "$1" "$CASE/calls"; }

setup_case btnormal; run_deploy
sql_deploy="$(sed -n 's/^BACKTEST_CHECK_SQL="\(.*\)"$/\1/p' "$CASE/scripts/deploy.sh")"
if [ "$RC" -eq 0 ] && [ "$(n_calls '^docker exec .*backtest_jobs')" -eq 3 ] && [ "$(n_calls '^docker inspect -f {{.State.Running}} fake-pg$')" -eq 2 ] \
   && [ "$(grep -c 'pending 0、running 0' "$CASE/out")" -eq 2 ] && no_secret; then
  ok "回測：兩次都 0|0 → 部署完成，inspect 兩次、exec 三次（T-094：部署後驗證再查一次）、訊息印出兩次"
else
  ng "回測：兩次都 0|0：rc $RC、exec $(n_calls '^docker exec .*backtest_jobs') 次"
fi
if [ "$(grep '^docker exec .*backtest_jobs' "$CASE/calls" | grep -c -- '-e PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000 fake-pg psql -U fake_user -d trading ')" -eq 3 ]; then
  ok "回測：三次的 PGOPTIONS 都是唯讀加 statement_timeout，帳號與 database 照開頭的設定"
else
  ng "回測：exec 的參數不對"
fi
if [ "$(n_calls '^TIMEOUT -k 5 1 docker inspect -f {{.State.Running}} fake-pg$')" -eq 2 ] && [ "$(n_calls '^TIMEOUT -k 5 1 docker exec .*backtest_jobs')" -eq 3 ] \
   && [ "$(n_calls '^TIMEOUT ')" -eq "$(n_calls '^docker exec \|^docker inspect -f {{.State.Running}}')" ]; then
  ok "回測：每一個 docker inspect／exec 都包 timeout -k 5"
else
  ng "回測：有 docker inspect／exec 沒有包 timeout -k（TIMEOUT $(n_calls '^TIMEOUT ') 筆）"
fi
if [ -n "$sql_deploy" ] && [ "$(cat "$CASE/state/bt_sql")" = "$sql_deploy" ]; then
  ok "回測：送出的 SQL 就是 deploy.sh 的 BACKTEST_CHECK_SQL"
else
  ng "回測：送出的 SQL 跟 BACKTEST_CHECK_SQL 不同"
fi

# 超出 Bash 整數範圍的筆數（review 2026-11-25 的反例）：⛔ 不能因為整數比較出錯而放行
for v in '1|0' '0|2' '9223372036854775808|0' '0|99999999999999999999'; do
  setup_case btfirst; run_deploy FAKE_BT1_OUT="$v\n"
  expect_stop_before_down "回測第一次 $v → 停在 pull 之前" "pull" "^compose build"
  p="${v%|*}"; r="${v#*|}"
  if ! { grep_out "pending $p、running $r" && grep_out "還沒 pull"; }; then ng "回測第一次 $v：訊息要有兩個筆數與「還沒 pull」"; fi
done
setup_case btsecondblank; run_deploy 'FAKE_BT2_OUT=0|0\n\n'
if [ "$RC" -ne 0 ] && grep_out "輸出格式不對" && grep_out "新 image 已經 build 好" && ! called "^compose down"; then
  ok "回測第二次 0|0 後面多一個空行 → 停下、⛔ 沒有 down"
else
  ng "回測第二次 0|0 後面多一個空行：rc $RC"
fi
setup_case btsecond; run_deploy FAKE_BT2_OUT='0|1\n'
if [ "$RC" -ne 0 ] && called "^compose build python-worker" && called "backend ./trading-backend -check-config" \
   && ! called "^compose down" && ! called "^compose up" && grep_out "pending 0、running 1" && grep_out "新 image 已經 build 好" && no_secret; then
  ok "回測第二次 0|1 → 有 build 與設定檢查、⛔ 沒有 down／up，訊息說新 image 已經 build 好"
else
  ng "回測第二次 0|1：rc $RC"
fi

stop_case() {   # stop_case 名稱 訊息片段 FAKE_…：第一次就查不到 → 停在 pull 之前、訊息分類對
  local name="$1" msg="$2"; shift 2
  setup_case btfail; run_deploy "$@"
  expect_stop_before_down "回測查不到：$name" "pull" "^compose build"
  grep_out "$msg" || ng "回測查不到：$name 的訊息要有「$msg」"
}
stop_case "container ⛔ 沒有在跑" "找不到在跑的 DB container DB_CONTAINER=fake-pg" FAKE_BT_RUNNING=false
stop_case "container 不存在" "找不到在跑的 DB container DB_CONTAINER=fake-pg" FAKE_BT_MISSING=1
stop_case "exec 結束碼 2" "查回測狀態失敗（結束碼 2" FAKE_BT_RC=2
stop_case "輸出是空的" "輸出格式不對" FAKE_BT_OUT=
stop_case "輸出兩行" "輸出格式不對" 'FAKE_BT_OUT=0|0\n1|0\n'
stop_case "輸出是文字" "輸出格式不對" 'FAKE_BT_OUT=abc\n'
stop_case "輸出 1|x" "輸出格式不對" 'FAKE_BT_OUT=1|x\n'
# review 2026-11-25 的反例：0|0 後面多一個空行（$(…) 會吃掉結尾的換行）；另外 0|0 沒有換行也⛔ 不是 psql 的正常輸出
stop_case "0|0 後面多一個空行" "輸出格式不對" 'FAKE_BT_OUT=0|0\n\n'
stop_case "0|0 沒有換行" "輸出格式不對" 'FAKE_BT_OUT=0|0'
stop_case "inspect 逾時" "查回測狀態逾時（inspect" FAKE_BT_INSPECT_DELAY=$DB_DELAY
if ! { [ "$ELAPSED" -le 3 ] && no_leftover; }; then ng "inspect 逾時：${ELAPSED} 秒、或留下 sleep"; fi
stop_case "exec 逾時" "查回測狀態逾時（exec" FAKE_BT_EXEC_DELAY=$DB_DELAY
if ! { [ "$ELAPSED" -le 3 ] && no_leftover; }; then ng "exec 逾時：${ELAPSED} 秒、或留下 sleep"; fi

for which in INSPECT EXEC; do
  setup_case btsecondhang; run_deploy "FAKE_BT2_${which}_DELAY=$DB_DELAY"
  if [ "$RC" -ne 0 ] && called "^compose build python-worker" && ! called "^compose down" && ! called "^compose up" \
     && grep_out "查回測狀態逾時（${which,,}" && [ "$ELAPSED" -le 4 ] && no_leftover; then
    ok "回測第二次的 ${which,,} 卡住 → ${ELAPSED} 秒逾時、⛔ 沒有 down／up、⛔ 沒有殘留的 sleep"
  else
    ng "回測第二次的 ${which,,} 卡住：rc $RC、${ELAPSED} 秒：$(tail -1 "$CASE/out")"
  fi
done
# 卡死的 daemon 呼叫連 TERM 都不理：timeout -k 5 的 KILL 要讓它在「逾時＋5 秒」內結束
setup_case btkill; run_deploy FAKE_BT_IGNORE_TERM=1 FAKE_BT_EXEC_DELAY=$DB_DELAY
if [ "$RC" -ne 0 ] && grep_out "查回測狀態逾時（exec" && [ "$ELAPSED" -le 8 ] && ! called "pull" && no_leftover; then
  ok "回測的 exec 忽略 TERM → KILL 後 ${ELAPSED} 秒結束、判成逾時、⛔ 沒有殘留"
else
  ng "回測的 exec 忽略 TERM：rc $RC、${ELAPSED} 秒"
fi

# 開頭的 DB 設定：佔位值沒換、空的、有不允許的字元 → 停下，⛔ 沒有任何 git／docker 呼叫
for c in "DB_C=your-postgres-container" "DB_U=your-db-user" "DB_C=" "DB_C=a;b" "DB_U=x y"; do
  ck="${c%%=*}"; v="${c#*=}"
  if [ "$ck" = DB_C ]; then DB_C="$v" setup_case btcfg; else DB_U="$v" setup_case btcfg; fi
  run_deploy
  if [ "$RC" -ne 0 ] && [ ! -s "$CASE/calls" ] && { grep_out "先填" || grep_out "只能用英數"; }; then
    ok "DB 設定 $c → 停下、⛔ 沒有呼叫 git／docker"
  else
    ng "DB 設定 $c：rc $RC、呼叫 $(wc -l < "$CASE/calls") 筆"
  fi
done

# ── migration（T-087）────────────────────────────────────────
FPA="$(printf '%s' 1,2,80 | sha256sum | cut -c1-64)"
FPB="$(printf '%s' 1,2,80,81 | sha256sum | cut -c1-64)"
INST="7712040185090818081|trading|16384|20261125093441474452"
PEND="FAKE_MS1_OUT=migrate: pending 81\nmigrate: fingerprint $FPA\nmigrate: instance $INST\n"
AFTER="FAKE_MS2_OUT=migrate: pending -\nmigrate: fingerprint $FPB\nmigrate: instance $INST\n"
line_of() { grep -n -m1 -- "$1" "$CASE/calls" | cut -d: -f1; }
before() { local a b; a="$(line_of "$1")"; b="$(line_of "$2")"; [ -n "$a" ] && [ -n "$b" ] && [ "$a" -lt "$b" ]; }
trial_clean() { ! ls "$CASE/state"/c_* "$CASE/state"/n_* >/dev/null 2>&1 && called "^docker network rm stock_trading-trial-t087test"; }
# 臨時密碼⛔ 不能出現在呼叫紀錄（指令列）與輸出；DSN 都經環境變數、試跑的 migrator 跟標記表確認用同一個 DSN
no_trial_secret() {
  local pw; pw="$(cat "$CASE/state/pw" 2>/dev/null)"
  [ -n "$pw" ] && ! grep -qF -- "$pw" "$CASE/calls" && ! grep -qF -- "$pw" "$CASE/out" \
    && ! grep -qF -- "$pw" "$CASE/state/argv" && ! grep -q "postgres://trial:" "$CASE/state/argv" "$CASE/calls" \
    && ! called "PW_NOT_FROM_ENV\|PW_MISSING\|MARKER_PW_DIFF\|MARKER_DSN_IN_ARGV\|DSN_NOT_FROM_ENV\|DSN_DIFF"
}

setup_case mignone; run_deploy
if [ "$RC" -eq 0 ] && called "migrate-statement-timeout ./trading-backend" && called "backend ./trading-backend -migrate=status" \
   && ! called "^docker network" && ! called "pg_dump" && ! called "migrate=up" && before "migrate=status" "^compose down" && grep_out "沒有待套用的 migration"; then
  ok "migration：pending 空 → 確認旗標、讀狀態（down 之前）；⛔ 沒有試跑、備份、-migrate=up"
else
  ng "migration：pending 空：rc $RC"
fi

setup_case migok; run_deploy "$PEND" "$AFTER"
if [ "$RC" -eq 0 ] && before "^docker network create --internal stock_trading-trial-t087test" "^compose down" \
   && before "^docker run --rm --name stock_trading-trialmig-t087test --network stock_trading-trial-t087test .* -migrate=up -run-id=trial-t087test -expect-fingerprint=$FPA" "^compose down" \
   && before "^compose down" " -Fc" && before " -Fc" "pg_restore -l" && before "pg_restore -l" "--name stock_trading-migrator-t087test backend ./trading-backend -migrate=up -run-id=t087test -expect-fingerprint=$FPA" \
   && before "-migrate=up -run-id=t087test" "^docker ps -a --filter name=^/stock_trading-migrator-t087test" && before "^docker ps -a --filter name=^/stock_trading-migrator-t087test" "^compose up" \
   && [ "$(grep -c '^compose run .*backend ./trading-backend -migrate=status' "$CASE/calls")" -eq 2 ] && trial_clean \
   && ! called "^compose run .*trialmig" && [ -s "$CASE/backup/trading_t087test_${FPA:0:12}.dump" ] && [ "$(stat -c %a "$CASE/backup/trading_t087test_${FPA:0:12}.dump")" = 600 ] \
   && called "^docker rm -fv stock_trading-trialmig-t087test stock_trading-trialpg-t087test" && no_trial_secret \
   && called "-migrate=up -run-id=t087test -expect-fingerprint=$FPA -expect-instance=7712040185090818081|trading|16384|20261125093441474452 " \
   && grep_out "migrator 與腳本連到同一個 DB"; then
  ok "migration：pending 81、試跑通過 → 試跑在 down 之前（docker run --network 試跑網路），備份與正式套用（-expect-fingerprint）在 down 之後、up 之前，停止確認後才 up；試跑資源都刪了"
else
  ng "migration：pending 81 試跑通過：rc $RC：$(tail -2 "$CASE/out" | tr '\n' ' ')"
fi
if grep -q "trial_cleanup\|沒有刪乾淨" "$CASE/out"; then ng "migration：成功路徑不該有清理失敗的訊息"; fi

stop_mig() {   # stop_mig 名稱 訊息片段 FAKE_…：停在 down 之前，試跑的資源刪乾淨
  local name="$1" msg="$2"; shift 2
  setup_case migstop; run_deploy "$PEND" "$@"
  if [ "$RC" -ne 0 ] && ! called "^compose down" && ! called "^compose up" && grep_out "$msg" && grep_out "還沒 down" && no_secret; then
    if called "^docker network create"; then
      if trial_clean; then ok "migration：$name → 停在 down 之前、試跑資源刪乾淨"; else ng "migration：$name：試跑資源沒刪乾淨"; fi
    else
      ok "migration：$name → 停在 down 之前"
    fi
  else
    ng "migration：$name：rc $RC：$(tail -1 "$CASE/out")"
  fi
}
stop_mig "新 image 不認得 -migrate" "不認得 -migrate" FAKE_NO_MIGRATE_FLAG=1
stop_mig "status 結束碼 2" "沒有 goose_db_version" FAKE_MS1_RC=2
stop_mig "status 輸出格式不對" "輸出格式不對" 'FAKE_MS1_OUT=migrate: pending 81\n'
# T-087 review：版本相同、DB 不同（migrator 與腳本指向不同的實例或 database）→ 停在 down 之前、⛔ 沒有試跑
stop_mig "版本相同、DB 不同（database 不同）" "指向不同的 DB" "FAKE_INST=7712040185090818081|trading_other|16999|20261125093441474452"
called "^docker network create" && ng "migration：DB 不同時⛔ 不能開始試跑"
stop_mig "版本相同、DB 不同（實例不同）" "指向不同的 DB" "FAKE_INST=1111111111111111111|trading|16384|20261101000000000000"
stop_mig "migrator 沒印實例識別" "讀不到 migrator 連到的 DB 的實例識別" 'FAKE_MS1_OUT=migrate: pending 81\nmigrate: fingerprint aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n'
stop_mig "腳本查不到實例識別" "查不到實例識別" "FAKE_INST=garbage"
# T-087 review：試跑的名稱已經存在（⛔ 不是這一次建立的）→ 停下、⛔ 不清理它
setup_case migexists; : > "$CASE/state/n_stock_trading-trial-t087test"; run_deploy "$PEND"
if [ "$RC" -ne 0 ] && ! called "^compose down" && grep_out "已經存在" && ! called "^docker network rm" && ! called "^docker rm" && [ -e "$CASE/state/n_stock_trading-trial-t087test" ]; then
  ok "migration：試跑網路的名稱已經存在 → 停在 down 之前、⛔ 不清理別人的資源"
else
  ng "migration：試跑網路的名稱已經存在：rc $RC"
fi
stop_mig "試跑網路建不起來" "建立試跑網路失敗" FAKE_NET_CREATE_RC=1
called "^docker rm" && ng "migration：試跑容器還沒建立時⛔ 不能 docker rm"
stop_mig "試跑 PostgreSQL 起不來" "啟動試跑用 PostgreSQL 失敗" FAKE_TRIALPG_RC=125
stop_mig "匯出 schema 失敗" "匯出或還原 live 的 schema 失敗" FAKE_DUMP_SCHEMA_RC=1
stop_mig "還原失敗" "匯出或還原 live 的 schema 失敗" FAKE_RESTORE_RC=3
stop_mig "匯出版本紀錄失敗" "goose_db_version 的紀錄失敗" FAKE_DUMP_DATA_RC=1
stop_mig "目標標記表不存在" "找不到目標標記表" FAKE_MARKER=f
stop_mig "臨時庫的指紋跟 live 不同" "版本紀錄跟 live 不同" "FAKE_TS_OUT=migrate: pending 81\nmigrate: fingerprint bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n"
stop_mig "試跑 -migrate=up 失敗" "-migrate=up 沒有通過" FAKE_TU_RC=3
stop_mig "試跑之後 pending 不是空的" "-migrate=up 沒有通過" FAKE_TU_AFTER=81
setup_case migleak; run_deploy "$PEND" FAKE_TRIAL_LEAK=1
if [ "$RC" -ne 0 ] && ! called "^compose down" && grep_out "沒有刪乾淨"; then ok "migration：試跑資源刪不掉 → 停在 down 之前、印出沒刪乾淨的名稱"; else ng "migration：試跑資源刪不掉：rc $RC"; fi

stop_after_down() {   # stop_after_down 名稱 訊息片段 FAKE_…：down 之後停下、⛔ 沒有 up
  local name="$1" msg="$2"; shift 2
  setup_case migdown; run_deploy "$PEND" "$AFTER" "$@"
  if [ "$RC" -ne 0 ] && called "^compose down" && ! called "^compose up" && ! called "goose down" && grep_out "$msg" && grep_out "服務目前是停的" && no_secret; then
    ok "migration：$name → ⛔ 沒有 up、印出下一步"
  else
    ng "migration：$name：rc $RC：$(tail -1 "$CASE/out")"
  fi
}
stop_after_down "備份失敗" "備份失敗，⛔ 不套用" FAKE_BACKUP_RC=1
if called "migrate=up -run-id=t087test"; then ng "migration：備份失敗時⛔ 不能正式套用"; fi
stop_after_down "備份讀不出來" "備份失敗，⛔ 不套用" FAKE_RESTORE_L_RC=1
# T-087 review：新備份改名失敗、同名的舊檔還在 → ⛔ 不能把舊檔當成這次的備份、⛔ 不呼叫正式 migrator
stop_after_down "備份連結失敗" "備份失敗，⛔ 不套用" FAKE_LN_FAIL=1
if called "migrate=up -run-id=t087test"; then ng "migration：備份連結失敗時⛔ 不能正式套用"; fi
setup_case migoldbk; printf 'OLD' > "$CASE/backup/trading_t087test_${FPA:0:12}.dump"; run_deploy "$PEND" "$AFTER"
if [ "$RC" -ne 0 ] && ! called "migrate=up -run-id=t087test" && ! called "^compose up" && grep_out "已經存在" && [ "$(cat "$CASE/backup/trading_t087test_${FPA:0:12}.dump")" = OLD ]; then
  ok "migration：同名的舊備份已經存在 → 備份失敗、⛔ 不覆蓋、⛔ 不正式套用"
else
  ng "migration：同名的舊備份：rc $RC"
fi
setup_case migoldbk2; printf 'OLD' > "$CASE/backup/trading_t087test_${FPA:0:12}.dump"; run_deploy "$PEND" "$AFTER" FAKE_LN_FAIL=1
if [ "$RC" -ne 0 ] && ! called "migrate=up -run-id=t087test" && [ "$(cat "$CASE/backup/trading_t087test_${FPA:0:12}.dump")" = OLD ]; then
  ok "migration：舊備份在、新備份連結又失敗 → ⛔ 不正式套用"
else
  ng "migration：舊備份在、改名失敗：rc $RC"
fi
# review 的重現：同名檔在 pg_dump 期間才出現（開頭的檢查之後）→ ⛔ 不能覆寫它、⛔ 不能把它當成這次的備份、⛔ 不正式套用
setup_case migplant; run_deploy "$PEND" "$AFTER" FAKE_BACKUP_PLANT_OLD=1
if [ "$RC" -ne 0 ] && ! called "migrate=up -run-id=t087test" && ! called "^compose up" && grep_out "已經存在（pg_dump 期間出現？）" \
   && [ "$(cat "$CASE/backup/trading_t087test_${FPA:0:12}.dump")" = OLD ] && [ ! -e "$CASE/backup/trading_t087test_${FPA:0:12}.dump.partial" ]; then
  ok "migration：pg_dump 期間出現同名檔 → ⛔ 不覆寫（原檔保留）、備份失敗、⛔ 不正式套用"
else
  ng "migration：pg_dump 期間出現同名檔：rc $RC"
fi
# review：晚出現的同名路徑是目錄、或指向目錄的符號連結 → ln -T 直接拒絕（⛔ 不把連結建到那個目錄裡），.partial 清掉、⛔ 不正式套用
for kind in dir symlink; do
  setup_case "migplant$kind"; run_deploy "$PEND" "$AFTER" FAKE_BACKUP_PLANT_OLD=$kind
  B="$CASE/backup/trading_t087test_${FPA:0:12}.dump"
  inside="$(find -L "$B" "$CASE/state/elsewhere" -mindepth 1 2>/dev/null | wc -l)"
  if [ "$RC" -ne 0 ] && ! called "migrate=up -run-id=t087test" && ! called "^compose up" && grep_out "已經存在（pg_dump 期間出現？）" \
     && [ "$inside" = 0 ] && [ ! -e "$B.partial" ] && [ "$(find "$CASE/backup" -name '*.partial' | wc -l)" = 0 ]; then
    ok "migration：pg_dump 期間出現同名的 $kind → ln -T 拒絕、⛔ 沒有多出連結、.partial 清掉、⛔ 不正式套用"
  else
    ng "migration：pg_dump 期間出現同名的 $kind：rc $RC、裡面 $inside 個"
  fi
done
setup_case migpartial; printf 'OTHER' > "$CASE/backup/trading_t087test_${FPA:0:12}.dump.partial"; run_deploy "$PEND" "$AFTER"
if [ "$RC" -ne 0 ] && ! called "migrate=up -run-id=t087test" && ! called " -Fc" && [ "$(cat "$CASE/backup/trading_t087test_${FPA:0:12}.dump.partial")" = OTHER ]; then
  ok "migration：.partial 已經存在 → ⛔ 不覆寫、⛔ 不 pg_dump、⛔ 不正式套用"
else
  ng "migration：.partial 已經存在：rc $RC"
fi
# down 之後 DB 的實例變了（重啟、切換）→ ⛔ 不備份、⛔ 不套用
stop_after_down "down 之後實例變了" "實例識別變了" "FAKE_INST3=7712040185090818081|trading|16384|20261125120000000000"
if called " -Fc" || called "migrate=up -run-id=t087test"; then ng "migration：實例變了⛔ 不能備份或套用"; fi
stop_after_down "正式套用結束碼 3" "有一支失敗" FAKE_MUP_RC=3
grep_out "還原到乾淨的 DB" || ng "migration：結束碼 3 的訊息要有還原的下一步"
called "^docker ps -a --filter name=^/stock_trading-migrator-t087test" || ng "migration：結束碼 3 也要做停止確認"
stop_after_down "正式套用結束碼 4" "正式套用逾時" FAKE_MUP_RC=4
stop_after_down "正式套用結束碼 5" "沒有套用任何一支" FAKE_MUP_RC=5
grep_out "deploy.sh --rollback" || ng "migration：結束碼 5 的訊息要說用 ./deploy.sh --rollback 換回上一版"
stop_after_down "套用之後 pending 不是空的" "套用之後 pending 不是空的" "FAKE_MS2_OUT=migrate: pending 81\nmigrate: fingerprint bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n"

# 外層 timeout 砍掉 docker CLI、容器與 DB 連線都還在 → 停止確認：stop 容器、cancel 連線、歸零之後才印復原訊息
OUTER_T=2 setup_case migouter; run_deploy "$PEND" "$AFTER" FAKE_MUP_DELAY=$DB_DELAY FAKE_SESSIONS=2
if [ "$RC" -ne 0 ] && grep_out "外層 timeout 到期" && called "^docker stop -t 30 stock_trading-migrator-t087test" \
   && before "^docker stop -t 30" "pg_cancel_backend" && ! called "pg_terminate_backend" && grep_out "停止確認通過" && ! called "^compose up" && no_leftover; then
  ok "migration：外層 timeout 到期（容器還在跑、DB 有 2 個連線）→ stop 容器、cancel 連線、歸零之後才印復原訊息；⛔ 沒有 up"
else
  ng "migration：外層 timeout：rc $RC：$(tail -2 "$CASE/out" | tr '\n' ' ')"
fi
if called "pg_cancel_backend" && ! grep "pg_cancel_backend" "$CASE/calls" | grep -q "application_name = 'trading-migrator-t087test' AND datname = 'trading'"; then
  ng "migration：cancel 只能對本次的 application_name 與部署目標的 database"
fi
OUTER_T=2 setup_case migkill; run_deploy "$PEND" "$AFTER" FAKE_MUP_DELAY=$DB_DELAY FAKE_STOP_WORKS=0
if [ "$RC" -ne 0 ] && before "^docker stop" "^docker kill" && grep_out "停止確認通過" && ! called "^compose up" && no_leftover; then
  ok "migration：docker stop 停不下來 → docker kill，確認退出後才印復原訊息"
else
  ng "migration：stop 停不下來：rc $RC"
fi
OUTER_T=2 setup_case migstuck; run_deploy "$PEND" "$AFTER" FAKE_MUP_DELAY=$DB_DELAY FAKE_SESSIONS=1 FAKE_CANCEL_WORKS=0 FAKE_TERMINATE_WORKS=0
if [ "$RC" -ne 0 ] && before "pg_cancel_backend" "pg_terminate_backend" && grep_out "需要人工確認 migrator 已停止" && ! grep_out "外層 timeout 到期" \
   && ! called "^compose up" && no_leftover; then
  ok "migration：cancel、terminate 之後連線還在 → 停下、印「需要人工確認」，⛔ 沒有任何復原訊息與 up"
else
  ng "migration：連線停不掉：rc $RC：$(tail -1 "$CASE/out")"
fi
OUTER_T=2 setup_case migdockerdown; run_deploy "$PEND" "$AFTER" FAKE_MUP_DELAY=$DB_DELAY FAKE_PS_MIGRATOR_RC=1
if [ "$RC" -ne 0 ] && grep_out "需要人工確認 migrator 已停止" && ! grep_out "外層 timeout 到期" && ! called "^compose up" && no_leftover; then
  ok "migration：查不到容器狀態 → 停下、印「需要人工確認」"
else
  ng "migration：查不到容器狀態：rc $RC"
fi

# T-087 review：部署互斥——同一個 scripts 目錄同時只能有一個 deploy.sh 過了 pull 之前的鎖
# 第一個：readiness 第 5 次才 ready（up 之後還要約 4 秒，期間鎖還在）
READY_T=10 setup_case lock
( run_deploy FAKE_HEALTH_AFTER=5 ) &
lock_pid=$!
for _ in $(seq 1 100); do grep -q "^compose up" "$CASE/calls" 2>/dev/null && break; /bin/sleep 0.1; done
/usr/bin/timeout -k 2 30 env -i PATH="$FAKEBIN:/usr/bin:/bin" FAKE_NOW_EPOCH="$NOW_DEFAULT" FAKE_T0="$(date +%s)" HOME="$WORK" CALL_LOG="$CASE/calls2" WORK_STATE="$CASE/state2" \
  FAKE_JWT_MARKER="$FAKE_JWT_MARKER" DEPLOY_MEMINFO_FILE="$CASE/meminfo" DEPLOY_RUN_ID=t087second \
  bash "$CASE/scripts/deploy.sh" < "$WORK/stdin" > "$CASE/out2" 2>&1
rc2=$?
mkdir -p "$CASE/state2"
wait "$lock_pid"
if [ "$rc2" -ne 0 ] && grep -q "另一個 deploy.sh 正在部署或回滾同一個目標" "$CASE/out2" && ! grep -q "pull\|^compose build" "$CASE/calls2" && grep -q "部署完成" "$CASE/out"; then
  ok "部署互斥：第一個還在 build 之後的步驟時，第二個停在 pull 之前；第一個照常完成"
else
  ng "部署互斥：rc2 $rc2：$(tail -1 "$CASE/out2")"
fi
setup_case lock2; run_deploy
if [ "$RC" -eq 0 ] && grep_out "部署鎖："; then ok "部署互斥：前一個結束之後鎖就放掉，下一次照常部署"; else ng "部署互斥：鎖沒放掉：rc $RC"; fi

# 手動的停止確認
DEPLOY_ARGS="--confirm-migrator-stopped t087test"
setup_case migconfirm; run_deploy FAKE_SESSIONS=1
if [ "$RC" -eq 0 ] && grep_out "停止確認通過" && called "pg_cancel_backend" && ! called "^git" && ! called "^compose"; then
  ok "--confirm-migrator-stopped：只做停止確認（⛔ 沒有 git／compose）"
else
  ng "--confirm-migrator-stopped：rc $RC"
fi
DEPLOY_ARGS="--confirm-migrator-stopped a;b"
setup_case migconfirmbad; run_deploy
if [ "$RC" -ne 0 ] && ! called "^docker"; then ok "--confirm-migrator-stopped 的 RUN_ID 格式不對 → 停下"; else ng "--confirm-migrator-stopped 格式不對：rc $RC"; fi
DEPLOY_ARGS=

# BACKUP_DIR：佔位值沒換、權限不是 700 → preflight 就停下（⛔ 沒有任何 git／docker 呼叫）
BK_DIR=/path/to/db-backups setup_case bkph; run_deploy
if [ "$RC" -ne 0 ] && [ ! -s "$CASE/calls" ] && grep_out "先填 BACKUP_DIR"; then ok "BACKUP_DIR 佔位值 → 停下、⛔ 沒有呼叫"; else ng "BACKUP_DIR 佔位值：rc $RC"; fi
setup_case bkperm; chmod 755 "$CASE/backup"; run_deploy
if [ "$RC" -ne 0 ] && [ ! -s "$CASE/calls" ] && grep_out "BACKUP_DIR 的權限必須是 700"; then ok "BACKUP_DIR 權限 755 → 停下"; else ng "BACKUP_DIR 權限：rc $RC"; fi

# --preflight：只跑 preflight 與 JWT 檢查，⛔ 不 pull、不 build、不 run、不 down／up
DEPLOY_ARGS=--preflight
setup_case pre; run_deploy
if [ "$RC" -eq 0 ] && grep -q "preflight 通過" "$CASE/out" && called "^compose config$" \
   && ! called "pull" && ! called "^compose build" && ! called "^compose run" && ! called "^compose down" && ! called "^compose up"; then
  ok "--preflight：通過、⛔ 沒有 pull／build／run／down／up"
else
  ng "--preflight：rc $RC"
fi
if [ "$(grep -c '^docker exec .*backtest_jobs' "$CASE/calls")" -eq 1 ] && grep -qF "pending 0、running 0" "$CASE/out"; then
  ok "--preflight：回測只查一次、印出 pending 0、running 0"
else
  ng "--preflight：回測查了 $(grep -c '^docker exec .*backtest_jobs' "$CASE/calls") 次"
fi
setup_case prebt; run_deploy 'FAKE_BT_OUT=1|0\n'; expect_stop_before_down "--preflight：回測 1|0 → 停下" "pull"
setup_case preperm; chmod 644 "$CASE/scripts/.env"; run_deploy; expect_stop_before_down "--preflight：.env 權限不是 600" "pull"
setup_case prejwt; run_deploy FAKE_JWT_LINE='      AUTH_JWT_SECRET: change-me'; expect_stop_before_down "--preflight：JWT 是公開範例值" "pull"
DEPLOY_ARGS=--bogus
setup_case badarg; run_deploy
if [ "$RC" -ne 0 ] && [ ! -s "$CASE/calls" ]; then ok "不認得的參數 → 回傳非 0、⛔ 沒有呼叫 git／docker"; else ng "不認得的參數：rc $RC"; fi
DEPLOY_ARGS=

# ── 回滾（T-092）────────────────────────────────────────────
# 假 docker 的狀態：$CASE/state/svc_<服務>（「狀態 RestartCount image ID」）、img_<參照>（標籤指到的 ID）。
# 部署前的 image 是 a、第 n 次 build 的是 b、c…（fid）；回滾清單與未完成標記在 $CASE/scripts
img_of() { cat "$CASE/state/img_$(printf '%s' "$1" | tr '/:' '__')" 2>/dev/null; }
tags_are() {   # tags_are 標籤 字母：三個服務的 <image>:標籤 都指到那個字母的 ID
  local i
  for i in 0 1 2; do [ "$(img_of "stock_trading-${SVCS[$i]}:$1")" = "$(fid "$2" $((i + 1)))" ] || return 1; done
}
running_are() {   # running_are 字母：三個容器都 running、RestartCount 0、image 是那個字母
  local i
  for i in 0 1 2; do [ "$(cat "$CASE/state/svc_${SVCS[$i]}" 2>/dev/null)" = "running 0 $(fid "$1" $((i + 1)))" ] || return 1; done
}
manifest_is() {   # manifest_is RUN_ID 字母 [DB 版本指紋，預設套用前的 FPA]
  local want
  want="$(printf 'run_id %s\nbackend stock_trading-backend %s\npython-server stock_trading-python-server %s\npython-worker stock_trading-python-worker %s\ndb %s %s' \
    "$1" "$(fid "$2" 1)" "$(fid "$2" 2)" "$(fid "$2" 3)" "$INST" "${3:-$FPA}")"
  [ "$(cat "$CASE/scripts/.deploy-rollback" 2>/dev/null)" = "$want" ]
}
marker_is() { [ -f "$CASE/scripts/.deploy-incomplete" ] && [ "$(cat "$CASE/scripts/.deploy-incomplete")" = "$1" ]; }
no_marker() { [ ! -e "$CASE/scripts/.deploy-incomplete" ]; }
# 標籤、容器、清單、標記的快照（比對「⛔ 沒有改任何東西」）
snap() { (cd "$CASE/state" && grep -H . img_* svc_* 2>/dev/null); cat "$CASE/scripts/.deploy-rollback" "$CASE/scripts/.deploy-incomplete" 2>/dev/null; }
fresh_calls() { : > "$CASE/calls"; }
rb() { DEPLOY_ARGS="--rollback${1:+ $1}"; shift || true; fresh_calls; run_deploy "$@"; DEPLOY_ARGS=; }
redeploy() { fresh_calls; run_deploy "$@"; }
# 一次成功的部署（RUN_ID r1）：之後三個容器跑 b、回滾清單 r1＝a
deployed_case() {
  setup_case "$1"; run_deploy DEPLOY_RUN_ID=r1
  if ! { [ "$RC" -eq 0 ] && running_are b && manifest_is r1 a && no_marker; }; then ng "（前置）$1 的第一次部署沒有成功：rc $RC：$(tail -1 "$CASE/out")"; return 1; fi
}

setup_case rbnormal; run_deploy
if [ "$RC" -eq 0 ] && manifest_is t087test a && tags_are rb-t087test a && tags_are previous a && tags_are latest b && running_are b && no_marker \
   && before "^docker tag" "pull --ff-only" && grep_out "回滾清單 run_id t087test" && grep_out "./deploy.sh --rollback" \
   && ! ls "$CASE/scripts"/.deploy-rollback.*.tmp >/dev/null 2>&1; then
  ok "回滾：正常部署 → pull 之前標好 rb-<RUN_ID>／清單／previous（都是部署前的 a），成功後⛔ 沒有標記"
else
  ng "回滾：正常部署：rc $RC"
fi
if before "python-server:8001/health" "pull --ff-only" && grep_out "最終檢查通過"; then
  ok "回滾：打標籤前查 python-server /health；部署成功要過最終檢查"
else
  ng "回滾：健康門檻或最終檢查沒有跑到"
fi

# 留回滾目標的停止點：都在 pull 之前、⛔ 沒有任何 tag、清單⛔ 沒有建立
gate_stop() {   # gate_stop 名稱 訊息片段 準備的函式 FAKE_…
  local name="$1" msg="$2" prep="$3"; shift 3
  setup_case rbgate; "$prep"; run_deploy "$@"
  if [ "$RC" -ne 0 ] && ! called "pull --ff-only" && ! called "^docker tag" && [ ! -e "$CASE/scripts/.deploy-rollback" ] && no_marker && grep_out "$msg"; then
    ok "回滾目標：$name → 停在 pull 之前、⛔ 沒有打標籤"
  else
    ng "回滾目標：$name：rc $RC：$(tail -1 "$CASE/out")"
  fi
}
no_prep() { :; }
gate_no_backend() { rm "$CASE/state/svc_backend"; }
gate_worker_exited() { printf 'exited 0 %s' "$(fid a 3)" > "$CASE/state/svc_python-worker"; }
gate_pyserver_restarted() { printf 'running 2 %s' "$(fid a 2)" > "$CASE/state/svc_python-server"; }
# T-094：preflight 讀 backend 的 log（job_runs start failed）時就會發現容器不存在，比留回滾目標更早停下
gate_stop "backend 容器不存在" "查不到 backend 的容器" gate_no_backend
gate_stop "python-worker 不是 running" "python-worker 的容器是 exited" gate_worker_exited
gate_stop "python-server 的 RestartCount 不是 0" "python-server 的 RestartCount 是 2" gate_pyserver_restarted
gate_stop "backend /health 失敗" "backend 的 /health 沒有正常回應" no_prep FAKE_GATE_BE=fail
gate_stop "python-server /health 失敗" "python-server 的 /health 沒有正常回應" no_prep FAKE_PY_HEALTH=fail
gate_stop "推不出 image 名稱" "推不出三個服務的 image 名稱" no_prep FAKE_IMAGES_RC=1
setup_case rbgatehang; run_deploy FAKE_SVC_PS_DELAY=$DB_DELAY
if [ "$RC" -ne 0 ] && [ "$ELAPSED" -le 5 ] && ! called "^docker tag" && ! called "pull --ff-only" && no_leftover; then
  ok "回滾目標：docker 呼叫卡住 → ${ELAPSED} 秒停下（上限 2 秒）、⛔ 沒有打標籤"
else
  ng "回滾目標：docker 呼叫卡住：rc $RC、${ELAPSED} 秒"
fi
setup_case rbtagwrong; run_deploy FAKE_TAG_WRONG_AT=2
if [ "$RC" -ne 0 ] && ! called "pull --ff-only" && [ ! -e "$CASE/scripts/.deploy-rollback" ] && grep_out "回滾清單⛔ 沒有改"; then
  ok "回滾目標：標籤核對不符 → 停下、⛔ 沒有建立清單"
else
  ng "回滾目標：標籤核對不符：rc $RC"
fi

# 混版（review v1.0 P1-1）：第二次部署打標籤途中失敗或中斷 → 原本整組回滾目標仍可用
deployed_case rbtagfail && {
  before_snap="$(snap)"
  redeploy DEPLOY_RUN_ID=r2 FAKE_TAG_FAIL_AT=2
  if [ "$RC" -ne 0 ] && ! called "pull --ff-only" && manifest_is r1 a && tags_are rb-r1 a && tags_are previous a && no_marker; then
    ok "混版：第二個 rb- 標籤失敗 → 停在 pull 之前，清單仍是 r1、previous 仍是 a"
  else
    ng "混版：第二個 rb- 標籤失敗：rc $RC"
  fi
  # T-094：r2 停在留回滾目標之前（.deploy-last 是 r2 started）→ 一般 --rollback ⛔ 不在不知情時退回 r1 的目標，要 --run-id r1 明確指定
  before_snap="$(snap)"; rb
  if [ "$RC" -ne 0 ] && grep_out "停在留回滾目標之前" && grep_out "--rollback --run-id r1" && [ "$(snap)" = "$before_snap" ]; then
    ok "混版：一般 --rollback 停下（最近一次部署 r2 停在留回滾目標之前）、⛔ 沒有改任何東西"
  else ng "混版：一般 --rollback 應停下：rc $RC：$(tail -1 "$CASE/out")"; fi
  rb "--run-id r1"
  if [ "$RC" -eq 0 ] && running_are a && tags_are latest a && no_marker; then ok "混版：--rollback --run-id r1 回到原本的整組（a）"; else ng "混版：--rollback --run-id r1：rc $RC：$(tail -1 "$CASE/out")"; fi
}
deployed_case rbkillpre && {
  redeploy DEPLOY_RUN_ID=r2 FAKE_TAG_KILL_AT=3
  printf 'garbage' > "$CASE/scripts/.deploy-rollback.r9.tmp"
  if [ "$RC" -ne 0 ] && ! called "pull --ff-only" && manifest_is r1 a && no_marker; then
    ok "混版：rb- 標籤打到第三個時中斷（清單換上之前）→ 清單仍是 r1 的整組"
  else
    ng "混版：清單換上之前中斷：rc $RC"
  fi
  rb
  if [ "$RC" -ne 0 ] && grep_out "--rollback --run-id r1"; then ok "混版：中斷之後一般 --rollback 停下、提示 --run-id r1"; else ng "混版：中斷之後一般 --rollback 應停下：rc $RC"; fi
  rb "--run-id r1"
  if [ "$RC" -eq 0 ] && running_are a && no_marker; then ok "混版：中斷之後 --rollback --run-id r1 回到 r1 的整組（殘留的暫存檔⛔ 不影響）"; else ng "混版：中斷之後 --rollback --run-id r1：rc $RC：$(tail -1 "$CASE/out")"; fi
}
deployed_case rbkillpost && {
  redeploy DEPLOY_RUN_ID=r2 FAKE_TAG_KILL_AT=5
  if [ "$RC" -ne 0 ] && ! called "pull --ff-only" && manifest_is r2 b && tags_are rb-r2 b \
     && [ "$(img_of stock_trading-backend:previous)" = "$(fid b 1)" ] && [ "$(img_of stock_trading-python-server:previous)" = "$(fid a 2)" ]; then
    ok "混版：清單換上之後、previous 改到一半中斷 → 清單是 r2 的整組（b），previous 混版"
  else
    ng "混版：清單換上之後中斷：rc $RC"
  fi
  DEPLOY_ARGS=--preflight; fresh_calls; run_deploy; DEPLOY_ARGS=
  if [ "$RC" -eq 0 ] && grep_out "previous 跟回滾清單不一致"; then ok "混版：--preflight 提示 previous 跟清單不一致"; else ng "混版：--preflight 沒有提示：rc $RC"; fi
  # 清單已換成 r2、.deploy-last 還停在 r2 started（中斷在寫 manifest 之前）→ 一般 --rollback 停下；--run-id r2 照清單
  rb
  if [ "$RC" -ne 0 ] && grep_out "--rollback --run-id r2"; then ok "混版：清單換上、.deploy-last 還沒改成 manifest → 一般 --rollback 停下"; else ng "混版：一般 --rollback 應停下：rc $RC"; fi
  rb "--run-id r2"
  if [ "$RC" -eq 0 ] && running_are b && tags_are latest b && ! called "^compose up" && no_marker; then
    ok "混版：--rollback --run-id r2 照清單（b、快速路徑），⛔ 不受 previous 影響"
  else
    ng "混版：清單換上之後的 --rollback：rc $RC：$(tail -1 "$CASE/out")"
  fi
}

# 重跑覆蓋（review v1.0 P1-2）：backend 正常、python-server 的 HTTP 失敗 → 重跑部署⛔ 不能覆寫回滾清單
setup_case rbrerun; run_deploy FAKE_PY_HEALTH=fail_new
if [ "$RC" -ne 0 ] && grep_out "python-server 的 /health 還沒正常" && grep_out "./deploy.sh --rollback" && marker_is "deploy starting t087test" && manifest_is t087test a; then
  ok "重跑覆蓋：up 之後 python-server 失敗 → 部署失敗、標記 deploy starting 保留"
else
  ng "重跑覆蓋：第一次部署：rc $RC：$(tail -1 "$CASE/out")"
fi
before_snap="$(snap)"
redeploy DEPLOY_RUN_ID=r2 FAKE_PY_HEALTH=fail_new
if [ "$RC" -ne 0 ] && grep_out "沒有完成" && ! called "^docker tag" && ! called "pull --ff-only" && [ "$(snap)" = "$before_snap" ]; then
  ok "重跑覆蓋：重跑部署停在標記檢查，清單、標籤、容器都⛔ 沒有變"
else
  ng "重跑覆蓋：重跑部署：rc $RC：$(tail -1 "$CASE/out")"
fi
rm "$CASE/scripts/.deploy-incomplete"; before_snap="$(snap)"
redeploy DEPLOY_RUN_ID=r3 FAKE_PY_HEALTH=fail_new
if [ "$RC" -ne 0 ] && grep_out "python-server 的 /health 沒有正常回應" && ! called "^docker tag" && [ "$(snap)" = "$before_snap" ]; then
  ok "重跑覆蓋：標記被拿掉時，健康門檻（python-server /health）擋下，清單⛔ 沒有變"
else
  ng "重跑覆蓋：拿掉標記之後重跑：rc $RC：$(tail -1 "$CASE/out")"
fi
# T-094：標記被人工拿掉、r3 停在留回滾目標之前 → 一般 --rollback 停下（印出目前的狀態），--run-id t087test 明確指定才回滾
rb "" FAKE_PY_HEALTH=fail_new
if [ "$RC" -ne 0 ] && grep_out "最近一次部署 r3 停在留回滾目標之前" && grep_out "三個服務目前" && grep_out "--rollback --run-id t087test"; then
  ok "重跑覆蓋：標記被拿掉之後一般 --rollback 停下、印出目前狀態與 --run-id"
else
  ng "重跑覆蓋：一般 --rollback 應停下：rc $RC：$(tail -1 "$CASE/out")"
fi
rb "--run-id t087test" FAKE_PY_HEALTH=fail_new
if [ "$RC" -eq 0 ] && running_are a && tags_are latest a && called "^compose up -d --no-build --force-recreate$" && no_marker && grep_out "revert"; then
  ok "重跑覆蓋：--rollback --run-id t087test 救回 a（完整路徑、force-recreate、提示 revert）"
else
  ng "重跑覆蓋：--rollback：rc $RC：$(tail -1 "$CASE/out")"
fi

# 快速路徑也要過最終檢查（review v1.0 P2-3）：部署停在 down 之前，容器還在跑清單的 image
setup_case rbfast; run_deploy DEPLOY_RUN_ID=r1 FAKE_BUILD_FAIL=python-server
rb "" FAKE_PY_HEALTH=fail
if [ "$RC" -ne 0 ] && ! called "^compose up" && marker_is "rollback r1" && grep_out "python-server 的 /health 還沒正常"; then
  ok "快速路徑：image 都正確但 python-server /health 失敗 → 回傳非 0、⛔ 沒有 up、標記 rollback r1 保留"
else
  ng "快速路徑：python 失敗：rc $RC：$(tail -1 "$CASE/out")"
fi
rb
if [ "$RC" -eq 0 ] && ! called "^compose up" && grep_out "只改 latest" && running_are a && no_marker; then
  ok "快速路徑：再跑一次 --rollback → 只改 latest、最終檢查通過、解除標記"
else
  ng "快速路徑：再跑一次：rc $RC：$(tail -1 "$CASE/out")"
fi

# down 只停掉部分服務
setup_case rbdownpart; run_deploy FAKE_DOWN_PARTIAL=python-server
if [ "$RC" -ne 0 ] && grep_out "部分服務可能已經停了" && grep_out "./deploy.sh --rollback" && ! called "^compose up" && marker_is "deploy stopped t087test"; then
  ok "down 只停掉部分服務 → 提示查實際狀態與 --rollback、標記 deploy stopped"
else
  ng "down 只停掉部分服務：rc $RC：$(tail -1 "$CASE/out")"
fi
redeploy DEPLOY_RUN_ID=r2
if [ "$RC" -ne 0 ] && grep_out "沒有完成" && ! called "^docker tag"; then ok "down 只停掉部分服務：重跑部署被標記擋下"; else ng "down 部分：重跑部署：rc $RC"; fi
rb
if [ "$RC" -eq 0 ] && called "^compose up -d --no-build --force-recreate$" && running_are a && no_marker; then
  ok "down 只停掉部分服務：--rollback 走完整路徑（force-recreate），三個都回到 a"
else
  ng "down 只停掉部分服務：--rollback：rc $RC：$(tail -1 "$CASE/out")"
fi

# 回滾途中失敗（review v1.1 P1-1）：部署成功、標記解除之後才回滾，途中失敗 → 標記保留、重跑部署被擋、清單⛔ 沒有變
rb_midfail() {   # rb_midfail 名稱 FAKE_…
  local name="$1"; shift
  deployed_case rbmid || return
  rb "" "$@"
  if ! { [ "$RC" -ne 0 ] && marker_is "rollback r1" && manifest_is r1 a && tags_are rb-r1 a && tags_are previous a && grep_out "回滾沒有完成"; }; then
    ng "回滾途中失敗（$name）：rc $RC：$(tail -1 "$CASE/out")"; return
  fi
  before_snap="$(snap)"
  redeploy DEPLOY_RUN_ID=r2
  if ! { [ "$RC" -ne 0 ] && grep_out "rollback r1 沒有完成" && ! called "^docker tag" && ! called "pull --ff-only" && [ "$(snap)" = "$before_snap" ]; }; then
    ng "回滾途中失敗（$name）：重跑部署沒有被擋下：rc $RC：$(tail -1 "$CASE/out")"; return
  fi
  rb
  if [ "$RC" -eq 0 ] && running_are a && no_marker && { [ "$name" != "最終檢查失敗（python-worker 重啟）" ] || called "--force-recreate"; }; then
    ok "回滾途中失敗（$name）→ 標記 rollback r1 保留、重跑部署被擋、清單⛔ 沒有變；再跑 --rollback 完成"
  else
    ng "回滾途中失敗（$name）：再跑 --rollback：rc $RC：$(tail -1 "$CASE/out")"
  fi
}
rb_midfail "改第二個 latest 失敗" FAKE_TAG_FAIL_AT=2
rb_midfail "up 失敗" FAKE_UP_RC=1
rb_midfail "最終檢查失敗（python-worker 重啟）" FAKE_PYW_RESTARTS=1
rb_midfail "up 之後容器沒有換" FAKE_UP_NOOP=1
rb_midfail "readiness 卡住" FAKE_HEALTH_DELAY=$DB_DELAY

# 標記讀不懂、種類或階段未知、RUN_ID 跟清單不符（review v1.2 P2-3）→ --rollback 保留原標記、⛔ 沒有 tag、⛔ 沒有 up
bad_marker() {   # bad_marker 名稱 內容（\n 會換成換行）
  deployed_case rbbadmk || return
  printf '%b' "$2" > "$CASE/scripts/.deploy-incomplete"
  local raw; raw="$(od -An -tx1 "$CASE/scripts/.deploy-incomplete")"
  before_snap="$(snap)"
  rb
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && ! called "^compose up" && [ "$(od -An -tx1 "$CASE/scripts/.deploy-incomplete")" = "$raw" ] && [ "$(snap)" = "$before_snap" ]; then
    ok "標記（$1）→ --rollback 停下、原標記逐字⛔ 沒有變、⛔ 沒有 tag／up"
  else
    ng "標記（$1）：--rollback：rc $RC：$(tail -1 "$CASE/out")"
  fi
  redeploy DEPLOY_RUN_ID=r2
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && ! called "pull --ff-only"; then ok "標記（$1）→ 一般部署停下"; else ng "標記（$1）：一般部署沒有停下：rc $RC"; fi
}
bad_marker "讀不懂" 'garbage\n'
bad_marker "未知的階段" 'deploy unknown r1\n'
bad_marker "未知的種類" 'restore r1\n'
bad_marker "多一行" 'deploy stopped r1\nextra\n'
bad_marker "沒有換行" 'deploy stopped r1'
bad_marker "RUN_ID 跟清單不符" 'deploy stopped other\n'
bad_marker "rollback 的 RUN_ID 跟清單不符" 'rollback other\n'
for c in "garbage" "deploy unknown r1" "restore r1"; do
  deployed_case rbclearbad || continue
  printf '%s\n' "$c" > "$CASE/scripts/.deploy-incomplete"
  DEPLOY_ARGS="--clear-incomplete r1"; fresh_calls; run_deploy; DEPLOY_ARGS=
  if [ "$RC" -ne 0 ] && marker_is "$c"; then ok "--clear-incomplete：標記「$c」讀不懂 → 拒絕、標記保留"; else ng "--clear-incomplete：標記「$c」：rc $RC"; fi
done
deployed_case rbmkok && {
  printf 'deploy stopped r1\n' > "$CASE/scripts/.deploy-incomplete"
  rb
  if [ "$RC" -eq 0 ] && running_are a && no_marker; then ok "標記 deploy stopped r1（RUN_ID 等於清單）→ --rollback 照常進行"; else ng "標記 deploy stopped r1：rc $RC：$(tail -1 "$CASE/out")"; fi
}

# 回滾清單的驗證：不存在、格式錯、少一個服務、rb- 標籤不存在、ID 不符 → --rollback 停下、⛔ 沒有 tag／up、⛔ 沒有寫標記
bad_manifest() {   # bad_manifest 名稱 準備的函式
  deployed_case rbbadmf || return
  "$2"
  before_snap="$(snap)"
  rb
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && ! called "^compose up" && no_marker && [ "$(snap)" = "$before_snap" ]; then
    ok "回滾清單（$1）→ --rollback 停下、⛔ 沒有改任何東西"
  else
    ng "回滾清單（$1）：rc $RC：$(tail -1 "$CASE/out")"
  fi
}
mf_rm() { rm "$CASE/scripts/.deploy-rollback"; }
mf_format() { sed -i 's/^run_id /runid /' "$CASE/scripts/.deploy-rollback"; }
mf_noworker() { sed -i '/^python-worker /d' "$CASE/scripts/.deploy-rollback"; }
mf_order() { sed -i '2{h;d};3{G}' "$CASE/scripts/.deploy-rollback"; }
mf_rbgone() { rm "$CASE/state/img_stock_trading-python-worker_rb-r1"; }
mf_rbwrong() { printf '%s' "$(fid b 3)" > "$CASE/state/img_stock_trading-python-worker_rb-r1"; }
bad_manifest "不存在" mf_rm
bad_manifest "格式錯" mf_format
bad_manifest "少一個服務" mf_noworker
bad_manifest "服務順序不對" mf_order
bad_manifest "rb- 標籤不存在" mf_rbgone
bad_manifest "rb- 標籤的 ID 不符" mf_rbwrong

# RUN_ID 重用（T-092 複審 P1）：在打任何標籤之前停下，上一組的 rb- 標籤⛔ 不會被覆寫
deployed_case rbreuse && {
  redeploy DEPLOY_RUN_ID=r1 FAKE_TAG_FAIL_AT=2
  if [ "$RC" -ne 0 ] && grep_out "RUN_ID r1 已經用過" && ! called "^docker tag" && ! called "pull --ff-only" && tags_are rb-r1 a && manifest_is r1 a; then
    ok "RUN_ID 重用（複審的重現：沿用 r1、第二個標籤失敗）→ 打標籤之前就停下，rb-r1 仍是 a"
  else
    ng "RUN_ID 重用：rc $RC：$(tail -1 "$CASE/out")"
  fi
  rb
  if [ "$RC" -eq 0 ] && running_are a && no_marker; then ok "RUN_ID 重用：之後 --rollback 照常回到 r1 的整組"; else ng "RUN_ID 重用之後 --rollback：rc $RC：$(tail -1 "$CASE/out")"; fi
}
deployed_case rbreuse2 && {
  rm "$CASE/state"/img_*_rb-r1
  redeploy DEPLOY_RUN_ID=r1
  if [ "$RC" -ne 0 ] && grep_out "目前的回滾清單就是它" && ! called "^docker tag"; then ok "RUN_ID 重用：rb- 標籤不在、但清單就是這個 RUN_ID → 停下"; else ng "RUN_ID 重用（清單）：rc $RC"; fi
}
setup_case rblsfail; run_deploy FAKE_IMAGE_LS_RC=1
if [ "$RC" -ne 0 ] && grep_out "docker 沒有回應" && ! called "^docker tag" && [ ! -e "$CASE/scripts/.deploy-rollback" ]; then ok "查不到 rb- 標籤存不存在 → 停下、⛔ 沒有打標籤"; else ng "image ls 失敗：rc $RC"; fi
deployed_case rbclobber && {
  redeploy DEPLOY_RUN_ID=r2 FAKE_TAG_CLOBBER_AT=3
  if [ "$RC" -ne 0 ] && grep_out "重新核對 rb-r2" && manifest_is r1 a && ! called "pull --ff-only"; then
    ok "發布清單前重新核對整組 rb- 標籤：前面的被改掉 → 停下、清單仍是 r1"
  else
    ng "整組重新核對：rc $RC：$(tail -1 "$CASE/out")"
  fi
}

# 空的或格式不對的 RUN_ID（T-092 複審 P1）：參數解析就停下、⛔ 沒有任何 git／docker 呼叫（以前 --confirm-migrator-stopped "" 會走成一般部署）
argv_stop() {   # argv_stop 參數…
  setup_case rbargv; DEPLOY_ARGV=("$@"); run_deploy; DEPLOY_ARGV=()
  if [ "$RC" -ne 0 ] && [ ! -s "$CASE/calls" ]; then ok "參數 $(printf '[%s]' "$@") → 回傳非 0、⛔ 沒有呼叫"; else ng "參數 $(printf '[%s]' "$@")：rc $RC、呼叫 $(wc -l < "$CASE/calls") 筆"; fi
}
argv_stop --confirm-migrator-stopped ""
argv_stop --confirm-migrator-stopped " "
argv_stop --clear-incomplete ""
argv_stop --rollback --schema-checked ""
argv_stop --rollback ""
argv_stop ""
argv_stop --preflight ""

# 部署鎖：鎖被拿著時 --rollback、--clear-incomplete、一般部署都停下；回滾進行中時部署也停下
deployed_case rblock && {
  printf 'deploy stopped r1\n' > "$CASE/scripts/.deploy-incomplete"
  before_snap="$(snap)"
  for a in "--rollback" "--clear-incomplete r1" ""; do
    DEPLOY_ARGS="$a"; fresh_calls
    ( exec 9>>"$CASE/scripts/.deploy.lock"; flock 9; run_deploy DEPLOY_RUN_ID=r2; echo "$RC" > "$CASE/lockrc" )
    DEPLOY_ARGS=
    if [ "$(cat "$CASE/lockrc")" != 0 ] && grep_out "正在部署或回滾同一個目標" && [ "$(snap)" = "$before_snap" ]; then
      ok "部署鎖：鎖被拿著時「${a:-部署}」停下、⛔ 沒有改任何東西"
    else
      ng "部署鎖：「${a:-部署}」沒有被擋下：$(tail -1 "$CASE/out")"
    fi
  done
}
READY_T=10 deployed_case rblock2 && {
  # 先清掉第一次部署的呼叫紀錄：下面等的是「回滾自己的 compose up」（T-094 起部署在 preflight 的第一步就拿鎖，等錯了會比回滾先拿到鎖）
  fresh_calls
  ( DEPLOY_ARGS=--rollback; run_deploy FAKE_HEALTH_AFTER=5 ) &
  lock_pid=$!
  for _ in $(seq 1 100); do grep -q "^compose up" "$CASE/calls" 2>/dev/null && break; /bin/sleep 0.1; done
  /usr/bin/timeout -k 2 30 env -i PATH="$FAKEBIN:/usr/bin:/bin" FAKE_NOW_EPOCH="$NOW_DEFAULT" FAKE_T0="$(date +%s)" HOME="$WORK" CALL_LOG="$CASE/calls2" WORK_STATE="$CASE/state" \
    FAKE_JWT_MARKER="$FAKE_JWT_MARKER" DEPLOY_MEMINFO_FILE="$CASE/meminfo" DEPLOY_RUN_ID=r3 \
    bash "$CASE/scripts/deploy.sh" < "$WORK/stdin" > "$CASE/out2" 2>&1
  rc2=$?
  wait "$lock_pid"
  if [ "$rc2" -ne 0 ] && grep -q "正在部署或回滾同一個目標" "$CASE/out2" && ! grep -q "^docker tag\|pull" "$CASE/calls2" && grep -q "回滾完成" "$CASE/out"; then
    ok "部署鎖：回滾進行中時部署停在打標籤之前；回滾照常完成"
  else
    ng "部署鎖：回滾進行中的部署：rc2 $rc2：$(tail -1 "$CASE/out2")；回滾：$(tail -2 "$CASE/out" | tr '\n' ' ')"
  fi
}

# --clear-incomplete：RUN_ID 對不上就拒絕；對上就解除、⛔ 沒有任何 docker 的寫入呼叫
setup_case rbclear; run_deploy FAKE_UP_RC=1
if [ "$RC" -ne 0 ] && marker_is "deploy starting t087test" && grep_out "./deploy.sh --rollback"; then ok "up 失敗 → 標記 deploy starting、訊息有 --rollback"; else ng "up 失敗的標記：rc $RC"; fi
DEPLOY_ARGS="--clear-incomplete wrong"; fresh_calls; run_deploy; DEPLOY_ARGS=
if [ "$RC" -ne 0 ] && marker_is "deploy starting t087test"; then ok "--clear-incomplete：RUN_ID 對不上 → 拒絕、標記保留"; else ng "--clear-incomplete RUN_ID 不符：rc $RC"; fi
DEPLOY_ARGS="--clear-incomplete t087test"; fresh_calls; run_deploy; DEPLOY_ARGS=
if [ "$RC" -eq 0 ] && no_marker && ! called "^docker tag" && ! called "^compose \(up\|down\|run\|build\)" && grep_out "三個服務目前的狀態"; then
  ok "--clear-incomplete：RUN_ID 對上 → 印出唯讀狀態、解除標記、⛔ 沒有寫入呼叫"
else
  ng "--clear-incomplete：rc $RC：$(tail -1 "$CASE/out")"
fi
DEPLOY_ARGS="--clear-incomplete t087test"; fresh_calls; run_deploy; DEPLOY_ARGS=
if [ "$RC" -ne 0 ] && grep_out "沒有未完成標記"; then ok "--clear-incomplete：沒有標記 → 回傳非 0"; else ng "--clear-incomplete 沒有標記：rc $RC"; fi

# migration 套到一半（第七節；review v1.1 P1-2、v1.2 P1-1）：migrating 時 --rollback、--clear-incomplete 都拒絕；
# 只有 --rollback --schema-checked RUN_ID（鎖內再做一次停止確認）能離開
setup_case rbmig; run_deploy "$PEND" "$AFTER" FAKE_MUP_RC=3
if [ "$RC" -ne 0 ] && marker_is "deploy migrating t087test" && grep_out "--confirm-migrator-stopped t087test" && grep_out "--rollback --schema-checked t087test" \
   && [ "$(grep -n -m1 -oF -- '--confirm-migrator-stopped' "$CASE/out" | cut -d: -f1)" = "$(grep -n -m1 -oF -- '-migrate=status' "$CASE/out" | cut -d: -f1)" ]; then
  ok "migrating：套用失敗 → 標記 deploy migrating、訊息照順序（先停 migrator、再查 schema、最後 --schema-checked）"
else
  ng "migrating：套用失敗：rc $RC：$(tail -1 "$CASE/out")"
fi
before_snap="$(snap)"
mig_refuse() {   # mig_refuse 名稱 參數
  DEPLOY_ARGS="$2"; fresh_calls; run_deploy "${@:3}"; DEPLOY_ARGS=
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && ! called "^compose up" && marker_is "deploy migrating t087test" && [ "$(snap)" = "$before_snap" ]; then
    ok "migrating：$1 → 拒絕、標記⛔ 沒有變、⛔ 沒有 tag／up"
  else
    ng "migrating：$1：rc $RC：$(tail -1 "$CASE/out")"
  fi
}
mig_refuse "一般 --rollback" "--rollback"
mig_refuse "--clear-incomplete" "--clear-incomplete t087test"
mig_refuse "先 clear 再一般 --rollback（clear 被拒，rollback 仍停下）" "--rollback"
mig_refuse "--schema-checked 的 RUN_ID 不符" "--rollback --schema-checked other"
mig_refuse "--schema-checked 但停止確認不通過（docker 沒有回應）" "--rollback --schema-checked t087test" FAKE_PS_MIGRATOR_RC=1
mig_refuse "一般部署" ""
printf 'running' > "$CASE/state/migrator_state"
DEPLOY_ARGS="--confirm-migrator-stopped t087test"; fresh_calls; run_deploy; DEPLOY_ARGS=
if [ "$RC" -eq 0 ] && called "^docker stop" && marker_is "deploy migrating t087test"; then
  ok "migrating：--confirm-migrator-stopped 停掉還在跑的 migrator，標記⛔ 沒有變"
else
  ng "migrating：--confirm-migrator-stopped：rc $RC：$(tail -1 "$CASE/out")"
fi
DEPLOY_ARGS="--rollback --schema-checked t087test"; fresh_calls; run_deploy; DEPLOY_ARGS=
if [ "$RC" -eq 0 ] && before "pg_stat_activity" "^docker tag" && grep_out "停止確認通過" && running_are a && no_marker; then
  ok "migrating：--rollback --schema-checked → 鎖內再做一次停止確認，之後換回 a、解除標記"
else
  ng "migrating：--schema-checked：rc $RC：$(tail -1 "$CASE/out")"
fi
DEPLOY_ARGS="--rollback --schema-checked t087test"; fresh_calls; run_deploy; DEPLOY_ARGS=
if [ "$RC" -eq 0 ] && grep_out "停止確認通過" && ! called "goose_db_version"; then
  ok "--schema-checked：沒有標記、RUN_ID 等於清單 → 鎖內停止確認後照常回滾（⛔ 不核對 DB）"
else
  ng "--schema-checked 沒有標記：rc $RC：$(tail -1 "$CASE/out")"
fi
DEPLOY_ARGS="--rollback --schema-checked other"; fresh_calls; run_deploy; DEPLOY_ARGS=
if [ "$RC" -ne 0 ] && ! called "^docker tag" && grep_out "跟回滾清單的 run_id t087test 不同"; then ok "--schema-checked 的 RUN_ID 跟清單不同 → 拒絕"; else ng "--schema-checked RUN_ID 不同：rc $RC"; fi
# 結束碼 5（⛔ 沒有套用，但 DB 已經跟基準不同）與 down 之後實例變了：保留復原門檻（T-092 複審 P2）
gate_kept() {   # gate_kept 名稱 FAKE_…
  local name="$1"; shift
  setup_case rbmiggate; run_deploy "$PEND" "$AFTER" "$@"
  if ! { [ "$RC" -ne 0 ] && marker_is "deploy migrating t087test" && grep_out "--confirm-migrator-stopped t087test" && grep_out "--rollback --schema-checked t087test"; }; then
    ng "$name：rc $RC：$(tail -1 "$CASE/out")"; return
  fi
  rb
  if ! { [ "$RC" -ne 0 ] && ! called "^docker tag" && ! called "^compose up" && marker_is "deploy migrating t087test"; }; then ng "$name：一般 --rollback 沒有被擋下：rc $RC"; return; fi
  DEPLOY_ARGS="--rollback --schema-checked t087test"; fresh_calls; run_deploy; DEPLOY_ARGS=
  if [ "$RC" -eq 0 ] && running_are a && no_marker; then
    ok "$name → 標記 deploy migrating、一般 --rollback 被擋，核對之後 --schema-checked 才換回 a"
  else
    ng "$name：--schema-checked：rc $RC：$(tail -1 "$CASE/out")"
  fi
}
gate_kept "migration 結束碼 5（⛔ 沒有套用、DB 跟基準不同）" FAKE_MUP_RC=5
gate_kept "down 之後 DB 的實例變了" "FAKE_INST3=7712040185090818081|trading|16384|20261125120000000000"
# 標記每一次改寫失敗、或在確認 DB 實例之前被中斷（實作複審第二輪）：一般 --rollback 只能在「確定⛔ 沒有碰 schema」時放行
mv_fail() {   # mv_fail 名稱 第幾次 預期的標記（none＝沒有標記、也還沒 down） 一般回滾（allow／block） 部署的參數…
  local name="$1" at="$2" want="$3" rbwant="$4" okm=0; shift 4
  setup_case rbmvfail; run_deploy "$@" FAKE_MV_FAIL_AT="$at"
  if [ "$want" = none ]; then no_marker && ! called "^compose down" && okm=1; else marker_is "$want" && okm=1; fi
  if ! { [ "$RC" -ne 0 ] && [ "$okm" = 1 ] && ! called "^compose up"; }; then
    ng "標記寫入失敗（$name）：rc $RC、標記 $(cat "$CASE/scripts/.deploy-incomplete" 2>/dev/null || echo 無)：$(tail -1 "$CASE/out")"; return
  fi
  rb
  case "$rbwant" in
    allow) if [ "$RC" -eq 0 ] && running_are a && no_marker; then ok "標記寫入失敗（$name）→ 標記 $want，一般 --rollback 放行並回到 a"; else ng "標記寫入失敗（$name）：--rollback 應放行：rc $RC：$(tail -1 "$CASE/out")"; fi ;;
    block) if [ "$RC" -ne 0 ] && ! called "^docker tag" && ! called "^compose up" && marker_is "$want"; then ok "標記寫入失敗（$name）→ 標記停在 $want，一般 --rollback 被擋"; else ng "標記寫入失敗（$name）：--rollback 應被擋：rc $RC"; fi ;;
  esac
}
mv_fail "有 migration：down 之前寫 migrating" 1 none allow "$PEND" "$AFTER"
mv_fail "有 migration：實例相同、改成 stopped" 2 "deploy migrating t087test" block "$PEND" "$AFTER"
mv_fail "有 migration：正式套用前改成 migrating" 3 "deploy stopped t087test" allow "$PEND" "$AFTER"
mv_fail "有 migration：套用完成、改成 starting" 4 "deploy migrating t087test" block "$PEND" "$AFTER"
mv_fail "沒有 migration：down 之前寫 stopped" 1 none allow
mv_fail "沒有 migration：up 之前改成 starting" 2 "deploy stopped t087test" allow
# 複審的重現：實例變了，同時改寫標記失敗 → 以前 || true 吞掉、標記還是 stopped、一般 --rollback 會 up；
# 現在 down 之前就是 migrating，這條路徑⛔ 不再寫標記
setup_case rbinstmv; run_deploy "$PEND" "$AFTER" "FAKE_INST3=7712040185090818081|trading|16384|20261125120000000000" FAKE_MV_FAIL_AT=2
if [ "$RC" -ne 0 ] && marker_is "deploy migrating t087test" && ! called " -Fc"; then
  rb
  if [ "$RC" -ne 0 ] && ! called "^compose up" && marker_is "deploy migrating t087test"; then
    ok "實例變了＋改寫標記失敗 → 標記仍是 migrating、一般 --rollback 被擋（⛔ 沒有 up）"
  else
    ng "實例變了＋改寫失敗：--rollback：rc $RC"
  fi
else
  ng "實例變了＋改寫失敗：rc $RC、標記 $(cat "$CASE/scripts/.deploy-incomplete" 2>/dev/null)"
fi
# down 之後、確認實例之前被中斷 → 標記是 migrating
setup_case rbinstkill; run_deploy "$PEND" "$AFTER" FAKE_INST_KILL_AT=3
if [ "$RC" -ge 128 ] && called "^compose down" && ! grep_out "實例識別變了" && marker_is "deploy migrating t087test"; then
  rb
  if [ "$RC" -ne 0 ] && ! called "^compose up"; then ok "down 之後、確認實例之前中斷 → 標記 migrating、一般 --rollback 被擋"; else ng "確認實例之前中斷：--rollback：rc $RC"; fi
else
  ng "確認實例之前中斷：rc $RC、標記 $(cat "$CASE/scripts/.deploy-incomplete" 2>/dev/null || echo 無)"
fi
# 一般回滾的 DB 核對（實作複審第三輪）：改標籤之前，目前 DB 的實例識別與版本指紋要等於回滾清單記的（套用成功過就是套用後的）
# 複審的重現：有 migration、down 之後實例相同但備份失敗（標記 stopped），之後版本紀錄變了 → 一般 --rollback ⛔ 不能 up
setup_case rbdbfp; run_deploy "$PEND" "$AFTER" FAKE_BACKUP_RC=1
if [ "$RC" -ne 0 ] && marker_is "deploy stopped t087test" && manifest_is t087test a; then
  before_snap="$(snap)"
  rb "" FAKE_APPLIED_NOW=1,2,80,99
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && ! called "^compose up" && marker_is "deploy stopped t087test" && [ "$(snap)" = "$before_snap" ] \
     && grep_out "migration 版本指紋" && grep_out "--rollback --schema-checked t087test"; then
    ok "DB 核對：備份失敗後版本紀錄變了 → 一般 --rollback 停下、⛔ 沒有 tag／up、標記⛔ 沒有變"
  else
    ng "DB 核對：版本紀錄變了：rc $RC：$(tail -1 "$CASE/out")"
  fi
  rb "" FAKE_APPLIED_RC=1
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && ! called "^compose up" && grep_out "查不到目前 DB 的 migration 版本指紋"; then ok "DB 核對：查不到版本指紋 → 一般 --rollback 停下"; else ng "DB 核對：查不到指紋：rc $RC"; fi
  rb "" "FAKE_INST=7712040185090818081|trading|16384|20261125120000000000"
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && grep_out "實例識別"; then ok "DB 核對：實例識別不同 → 一般 --rollback 停下"; else ng "DB 核對：實例不同：rc $RC"; fi
  DEPLOY_ARGS="--rollback --schema-checked t087test"; fresh_calls; run_deploy FAKE_APPLIED_NOW=1,2,80,99; DEPLOY_ARGS=
  if [ "$RC" -eq 0 ] && running_are a && no_marker; then ok "DB 核對：人工核對後 --rollback --schema-checked → 換回 a"; else ng "DB 核對：--schema-checked：rc $RC：$(tail -1 "$CASE/out")"; fi
else
  ng "DB 核對（前置）：備份失敗：rc $RC、標記 $(cat "$CASE/scripts/.deploy-incomplete" 2>/dev/null)"
fi
setup_case rbdbok; run_deploy "$PEND" "$AFTER" FAKE_BACKUP_RC=1
rb
if [ "$RC" -eq 0 ] && running_are a && no_marker && called "goose_db_version" && grep_out "DB 核對：腳本與 compose 的 backend 看到的 DB，實例識別與 migration 版本指紋都跟回滾清單記的相同"; then
  ok "DB 核對：備份失敗、DB ⛔ 沒有變 → 一般 --rollback 核對通過、換回 a"
else
  ng "DB 核對：DB 沒變：rc $RC：$(tail -1 "$CASE/out")"
fi
# 套用成功的部署：之後一般回滾核對的是套用後的指紋；之後版本紀錄又變了就擋下
setup_case rbdbafter; run_deploy "$PEND" "$AFTER" FAKE_PY_HEALTH=fail_new
if [ "$RC" -ne 0 ] && marker_is "deploy starting t087test" && [ "$(cat "$CASE/scripts/.deploy-db-after" 2>/dev/null)" = "t087test $FPB" ] && manifest_is t087test a; then
  rb "" FAKE_PY_HEALTH=fail_new FAKE_APPLIED_NOW=1,2,80
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && grep_out "migration 版本指紋"; then ok "DB 核對：套用成功之後版本紀錄被退回 → 一般 --rollback 停下"; else ng "DB 核對：套用後被退回：rc $RC"; fi
  rb "" FAKE_PY_HEALTH=fail_new
  if [ "$RC" -eq 0 ] && running_are a && no_marker; then ok "DB 核對：套用成功、新服務起不來 → 核對套用後的指紋通過、一般 --rollback 換回 a"; else ng "DB 核對：套用後回滾：rc $RC：$(tail -1 "$CASE/out")"; fi
else
  ng "DB 核對（前置）：套用成功的部署：rc $RC、標記 $(cat "$CASE/scripts/.deploy-incomplete" 2>/dev/null)、after $(cat "$CASE/scripts/.deploy-db-after" 2>/dev/null)"
fi
# 部署本身的 DB 核對：腳本算的指紋跟 migrator 的不同、或 DB 在部署期間變了 → down 之前停下
setup_case rbdbalgo; run_deploy "FAKE_MS1_OUT=migrate: pending -\nmigrate: fingerprint $FPB\nmigrate: instance $INST\n"
if [ "$RC" -ne 0 ] && ! called "^compose down" && grep_out "APPLIED_SQL 跟 backend 的規則分岔"; then ok "部署：腳本算的指紋跟 migrator 的不同 → down 之前停下"; else ng "部署：指紋算法不同：rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case rbdbdrift; run_deploy FAKE_APPLIED1=1,2,79
if [ "$RC" -ne 0 ] && ! called "^compose down" && grep_out "DB 在部署期間變了"; then ok "部署：DB 在留回滾目標之後變了 → down 之前停下"; else ng "部署：DB 期間變了：rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case rbdbq; run_deploy FAKE_APPLIED_RC=1
if [ "$RC" -ne 0 ] && ! called "pull --ff-only" && [ ! -e "$CASE/scripts/.deploy-rollback" ] && grep_out "查不到 migration 版本指紋"; then ok "部署：留回滾目標時查不到版本指紋 → 停在 pull 之前、⛔ 沒有寫清單"; else ng "部署：查不到指紋：rc $RC：$(tail -1 "$CASE/out")"; fi

# 實作複審第四輪：compose 的 backend（compose 的 DSN）連到的 DB 也要核對
OTHER_INST='7712040185090818081|trading_other|16999|20261125093441474452'
# 6b：套用之後 migrator 回報的實例不同（版本指紋相同）→ ⛔ 不記套用後的指紋、⛔ 不 up、標記停在 migrating
setup_case rb6bmig; run_deploy "$PEND" "FAKE_MS2_OUT=migrate: pending -\nmigrate: fingerprint $FPB\nmigrate: instance $OTHER_INST\n"
if [ "$RC" -ne 0 ] && marker_is "deploy migrating t087test" && [ ! -e "$CASE/scripts/.deploy-db-after" ] && ! called "^compose up" \
   && grep_out "套用之後 DB 的實例識別跟停機前的基準不同" && grep_out "--confirm-migrator-stopped t087test"; then
  ok "6b：套用之後 migrator 連到另一個 DB（指紋相同）→ ⛔ 不記指紋、⛔ 沒有 up、標記停在 migrating"
else
  ng "6b：migrator 的實例不同：rc $RC、標記 $(cat "$CASE/scripts/.deploy-incomplete" 2>/dev/null)：$(tail -1 "$CASE/out")"
fi
# 6b：套用之後腳本查到的實例不同（第 4 次查實例：留回滾目標、5b、down 之後、6b）
setup_case rb6bscr; run_deploy "$PEND" "$AFTER" "FAKE_INST4=$OTHER_INST"
if [ "$RC" -ne 0 ] && marker_is "deploy migrating t087test" && [ ! -e "$CASE/scripts/.deploy-db-after" ] && ! called "^compose up" \
   && grep_out "套用之後 DB 的實例識別跟停機前的基準不同"; then
  ok "6b：套用之後腳本看到的實例不同 → ⛔ 不記指紋、⛔ 沒有 up、標記停在 migrating"
else
  ng "6b：腳本的實例不同：rc $RC、標記 $(cat "$CASE/scripts/.deploy-incomplete" 2>/dev/null)：$(tail -1 "$CASE/out")"
fi
# 一般回滾：compose 的 DSN 指到別的 DB（DB_CONTAINER 那邊仍符合清單）→ 改標籤之前停下
deployed_case rbcmp && {
  before_snap="$(snap)"
  rb "" "FAKE_MIG_INST=$OTHER_INST"
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && ! called "^compose up" && [ "$(snap)" = "$before_snap" ] \
     && grep_out "compose 的 backend 連到的 DB 實例識別" && grep_out "--rollback --schema-checked r1"; then
    ok "一般 --rollback：compose 的 DSN 指到別的 DB → 停下、⛔ 沒有 tag／up、狀態⛔ 沒有變"
  else
    ng "一般 --rollback：compose 的 DSN 不同：rc $RC：$(tail -1 "$CASE/out")"
  fi
  rb "" FAKE_MIG_APPLIED=1,2,80,99
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && grep_out "compose 的 backend 連到的 DB 的 migration 版本指紋"; then ok "一般 --rollback：compose 那邊的版本指紋不同 → 停下"; else ng "一般 --rollback：compose 那邊指紋不同：rc $RC"; fi
  rb "" FAKE_NO_MIGRATE_FLAG=1
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && ! called "backend ./trading-backend -migrate=status" && grep_out "無法確認 compose 的 backend"; then
    ok "一般 --rollback：查 DB 用的 image 不認得 -migrate → ⛔ 不執行它、停下（走 --schema-checked）"
  else
    ng "一般 --rollback：不認得 -migrate：rc $RC"
  fi
  rb "" FAKE_MS1_RC=1
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && grep_out "無法確認 compose 的 backend"; then ok "一般 --rollback：-migrate=status 失敗 → 停下"; else ng "一般 --rollback：status 失敗：rc $RC"; fi
  DEPLOY_ARGS="--rollback --schema-checked r1"; fresh_calls; run_deploy "FAKE_MIG_INST=$OTHER_INST"; DEPLOY_ARGS=
  if [ "$RC" -eq 0 ] && running_are a && no_marker && ! called "backend ./trading-backend -migrate=status"; then
    ok "人工核對後 --rollback --schema-checked → ⛔ 不做 DB 核對、換回 a"
  else
    ng "--schema-checked（compose 的 DSN 不同）：rc $RC：$(tail -1 "$CASE/out")"
  fi
}
# 一般回滾：兩邊都符合 → compose 那邊的核對在改標籤之前
deployed_case rbcmpok && {
  rb
  if [ "$RC" -eq 0 ] && running_are a && before "backend ./trading-backend -migrate=status" "^docker tag" \
     && grep_out "腳本與 compose 的 backend 看到的 DB"; then
    ok "一般 --rollback：兩邊都符合 → compose 那邊在改標籤之前核對、換回 a"
  else
    ng "一般 --rollback 兩邊都符合：rc $RC：$(tail -1 "$CASE/out")"
  fi
}

# 實作複審第五輪：查 compose 連到的 DB 用固定的 image（部署時通過 5a 的 backend，標籤 dbcheck-<run_id>），⛔ 不用 latest
deployed_case rbdbq1 && {
  if [ "$(cat "$CASE/scripts/.deploy-dbcheck" 2>/dev/null)" = "r1 $(fid b 1)" ] && [ "$(img_of stock_trading-backend:dbcheck-r1)" = "$(fid b 1)" ]; then
    ok "部署：記下通過 5a 的 backend image（.deploy-dbcheck、標籤 dbcheck-r1）"
  else
    ng "部署：dbcheck 的紀錄或標籤不對：$(cat "$CASE/scripts/.deploy-dbcheck" 2>/dev/null)"
  fi
  # 複審的重現：第一次回滾 up 失敗（latest 已經改回不認得 -migrate 的舊 image a）→ 第二次一般回滾要能重試
  rb "" FAKE_UP_RC=1
  if [ "$RC" -ne 0 ] && marker_is "rollback r1" && tags_are latest a; then
    rb "" FAKE_NOMIG_IMG=a
    if [ "$RC" -eq 0 ] && running_are a && no_marker && called "compose-override image=stock_trading-backend:dbcheck-r1 pull_policy=never" \
       && ! ls "$CASE/scripts"/.deploy-dbcheck-*.yml >/dev/null 2>&1; then
      ok "回滾 up 失敗、latest 已是不認得 -migrate 的舊 image → 重跑一般 --rollback 用 dbcheck-r1 查 DB、通過（override 檔已刪）"
    else
      ng "回滾重試：rc $RC：$(tail -1 "$CASE/out")"
    fi
  else
    ng "（前置）回滾 up 失敗：rc $RC、標記 $(cat "$CASE/scripts/.deploy-incomplete" 2>/dev/null)"
  fi
}
# dbcheck 標籤被改掉 → 無法確認、停下（⛔ 不改用 latest）
deployed_case rbdbq2 && {
  st_key="$CASE/state/img_stock_trading-backend_dbcheck-r1"
  printf '%s' "$(fid c 1)" > "$st_key"
  rb
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && ! called "backend ./trading-backend -migrate=status" && grep_out "查 DB 用的 backend image stock_trading-backend:dbcheck-r1"; then
    ok "一般 --rollback：dbcheck 標籤的 ID 跟紀錄不同 → 停下、⛔ 沒有查、⛔ 沒有 tag"
  else
    ng "一般 --rollback：dbcheck 標籤被改：rc $RC：$(tail -1 "$CASE/out")"
  fi
  rm -f "$st_key"
  rb
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && grep_out "查 DB 用的 backend image"; then ok "一般 --rollback：dbcheck 標籤不見了 → 停下"; else ng "一般 --rollback：dbcheck 標籤不見：rc $RC"; fi
}
# 沒有這次 run_id 的 dbcheck 紀錄（部署在 5a 之前就停了）→ 改用清單的 backend（rb-<run_id>，也是固定的 ID）
deployed_case rbdbq3 && {
  rm -f "$CASE/scripts/.deploy-dbcheck"
  rb "" FAKE_NOMIG_IMG=a
  if [ "$RC" -ne 0 ] && ! called "^docker tag" && called "compose-override image=stock_trading-backend:rb-r1" && grep_out "無法確認 compose 的 backend"; then
    ok "沒有 dbcheck 紀錄、清單的 backend 不認得 -migrate → 停下"
  else
    ng "沒有 dbcheck 紀錄（舊 image）：rc $RC：$(tail -1 "$CASE/out")"
  fi
  rb
  if [ "$RC" -eq 0 ] && running_are a && called "compose-override image=stock_trading-backend:rb-r1"; then ok "沒有 dbcheck 紀錄、清單的 backend 認得 -migrate → 用 rb-r1 查、通過"; else ng "沒有 dbcheck 紀錄：rc $RC：$(tail -1 "$CASE/out")"; fi
}
# 部署：打 dbcheck 標籤失敗（第 7 次 tag：rb- 三個、previous 三個之後）→ down 之前停下
setup_case rbdbq4; run_deploy FAKE_TAG_FAIL_AT=7
if [ "$RC" -ne 0 ] && ! called "^compose down" && grep_out "dbcheck-t087test" && [ ! -e "$CASE/scripts/.deploy-dbcheck" ]; then
  ok "部署：打 dbcheck 標籤失敗 → down 之前停下"
else
  ng "部署：dbcheck 標籤失敗：rc $RC：$(tail -1 "$CASE/out")"
fi

setup_case rbmigok; run_deploy "$PEND" "$AFTER"
if [ "$RC" -eq 0 ] && no_marker && running_are b; then ok "migration 成功的部署 → 最終檢查通過、⛔ 沒有標記"; else ng "migration 成功的部署：rc $RC：$(tail -1 "$CASE/out")"; fi

# --preflight 的唯讀檢查：⛔ 不打標籤、⛔ 不寫檔、⛔ 不拿鎖
DEPLOY_ARGS=--preflight
setup_case rbpre; run_deploy
if [ "$RC" -eq 0 ] && grep_out "回滾目標：部署時會把正在跑的 image" && grep_out "還沒有回滾清單" && ! called "^docker tag" \
   && [ ! -e "$CASE/scripts/.deploy-rollback" ] && no_marker && [ ! -e "$CASE/scripts/.deploy.lock" ]; then
  ok "--preflight：印出將會標的 ID、提示還沒有清單；⛔ 沒有 tag、⛔ 沒有寫檔、⛔ 沒有拿鎖"
else
  ng "--preflight 的回滾檢查：rc $RC：$(tail -1 "$CASE/out")"
fi
setup_case rbpre2; printf 'deploy starting r1\n' > "$CASE/scripts/.deploy-incomplete"; run_deploy
if [ "$RC" -ne 0 ] && grep_out "沒有完成" && marker_is "deploy starting r1"; then ok "--preflight：有未完成標記 → 失敗"; else ng "--preflight 有標記：rc $RC"; fi
setup_case rbpre3; run_deploy FAKE_GATE_BE=fail
if [ "$RC" -ne 0 ] && grep_out "backend 的 /health 沒有正常回應"; then ok "--preflight：backend 不健康 → 失敗"; else ng "--preflight backend 不健康：rc $RC"; fi
DEPLOY_ARGS=
deployed_case rbpre4 && {
  DEPLOY_ARGS=--preflight; fresh_calls; run_deploy; DEPLOY_ARGS=
  if [ "$RC" -eq 0 ] && grep_out "目前的回滾清單：run_id r1" && ! grep_out "不一致"; then ok "--preflight：部署過之後印出目前的回滾清單"; else ng "--preflight 部署之後：rc $RC"; fi
  # 實作複審第五輪：preflight ⛔ 不核對 compose 那邊，⛔ 不能說一般 --rollback 可以用
  DEPLOY_ARGS=--preflight; fresh_calls; run_deploy "FAKE_MIG_INST=7712040185090818081|trading_other|16999|20261125093441474452"; DEPLOY_ARGS=
  if [ "$RC" -eq 0 ] && grep_out "compose 的 backend 實際連到的 DB 還沒核對" && ! grep_out "可以用" && ! called "^compose run"; then
    ok "--preflight：只說 DB_CONTAINER 那邊核對通過、註明 compose 那邊還沒核對（⛔ 沒有 compose run）"
  else
    ng "--preflight 的 DB 訊息：rc $RC"
  fi
}

# 參數
for a in "--rollback extra" "--rollback --schema-checked" "--rollback --schema-checked a;b" "--clear-incomplete" "--clear-incomplete a;b"; do
  DEPLOY_ARGS="$a"; setup_case rbarg; run_deploy; DEPLOY_ARGS=
  if [ "$RC" -ne 0 ] && [ ! -s "$CASE/calls" ]; then ok "參數「$a」→ 回傳非 0、⛔ 沒有呼叫"; else ng "參數「$a」：rc $RC"; fi
done

# 在終端機執行 --rollback（compose 會讀 stdin）→ ⛔ 不能卡到逾時
if command -v script >/dev/null 2>&1; then
  deployed_case rbtty && {
    DEPLOY_ARGS=--rollback; fresh_calls; run_deploy_tty FAKE_READ_STDIN=1; DEPLOY_ARGS=
    if [ "$RC" -eq 0 ] && [ "$ELAPSED" -le 3 ] && grep_out "回滾完成" && running_are a; then ok "在終端機執行 --rollback → 通過，${ELAPSED} 秒"; else ng "在終端機執行 --rollback：rc $RC、${ELAPSED} 秒"; fi
  }
fi

# 假 docker 本身要擋得住「run 只帶旗標」：把範本的執行檔拿掉，確認會失敗
setup_case noexe; sed -i 's#backend ./trading-backend -check-config#backend -check-config#' "$CASE/scripts/deploy.sh"; run_deploy
if [ "$RC" -ne 0 ] && called RUN_WITHOUT_EXECUTABLE && ! called "^compose down"; then
  ok "（測試本身）run 沒寫執行檔 → 假 docker 判失敗、⛔ 沒有 down"
else
  ng "（測試本身）run 沒寫執行檔沒有被擋：rc $RC"
fi

# ── 部署閘門、回滾清單的歸屬與部署後驗證（T-094；規格見 docs/development-workflow.md「部署閘門、回滾清單的歸屬與部署後驗證」）──
echo "== 一之二、部署閘門與部署後驗證（T-094）"
ep() { date -d "$1 +0800" +%s; }
THU=2026-12-03   # 週四（平日）
SAT=2026-12-05   # 週六
last_is() { [ "$(cat "$CASE/scripts/.deploy-last" 2>/dev/null)" = "$1" ]; }
hist_has() { grep -qF -- "$1" "$CASE/scripts/.deploy-history" 2>/dev/null; }
no_down() { ! called "^compose down"; }
# t_ok 名稱 條件說明：RC 0 才算通過
t_ok() { if [ "$RC" -eq 0 ]; then ok "$1"; else ng "$1：rc $RC：$(tail -2 "$CASE/out" | tr '\n' ' ')"; fi; }

# ── 停機預算：每一步的硬上限加總（正式的上限；向上取整）──
KEEP_T=1 setup_case budget; DEPLOY_ARGS=--preflight; run_deploy; DEPLOY_ARGS=
if [ "$RC" -eq 0 ] && grep_out "停機預算：沒有 migration 664 秒、有 migration 4674 秒"; then ok "停機預算（正式的上限）：沒有 migration 664 秒、有 migration 4674 秒"; else ng "停機預算：$(grep '停機預算' "$CASE/out")"; fi
EXTRA_SED=(-e "s#^STOP_POLL_SEC=5\$#STOP_POLL_SEC=7#"); KEEP_T=1 setup_case budget7; EXTRA_SED=()
DEPLOY_ARGS=--preflight; run_deploy; DEPLOY_ARGS=
# P＝7：三段等待 263＋155＋47＝465（向下取整會是 411）；4674 − 535 ＋ 465 ＝ 4604
if [ "$RC" -eq 0 ] && grep_out "有 migration 4604 秒"; then ok "停機預算：STOP_POLL_SEC=7（無法整除）→ 向上取整 4604 秒（⛔ 不是向下取整的 4550）"; else ng "停機預算 P=7：$(grep '停機預算' "$CASE/out")"; fi
setup_case pfwin; DEPLOY_ARGS=--preflight; run_deploy FAKE_NOW_EPOCH="$(ep "$THU 10:00:00")"; DEPLOY_ARGS=
if [ "$RC" -eq 0 ] && grep_out "⚠️ 時段（沒有 migration）" && grep_out "不在可部署時段"; then ok "--preflight 在時段外：只印出、⛔ 不失敗"; else ng "--preflight 在時段外：rc $RC"; fi

# ── 開始前的時段 ──
setup_case gateout; run_deploy FAKE_NOW_EPOCH="$(ep "$THU 10:00:00")"
expect_stop_before_down "時段外（週四 10:00）→ 停在 pull 之前" "pull" "^docker tag"
if grep_out "不在可部署時段" && grep_out "--outside-window" && [ ! -e "$CASE/scripts/.deploy-last" ]; then ok "時段外：訊息提示 --outside-window、⛔ 沒有寫 .deploy-last"; else ng "時段外：訊息或 .deploy-last 不對"; fi
setup_case gate1405; run_deploy FAKE_FROZEN=1 FAKE_NOW_EPOCH="$(ep "$THU 14:05:00")"; t_ok "時段開始 14:05:00 → 部署"
setup_case gate1404; run_deploy FAKE_FROZEN=1 FAKE_NOW_EPOCH="$(ep "$THU 14:04:59")"; expect_stop_before_down "14:04:59 → 停在 pull 之前" "pull"
setup_case gatesun; run_deploy FAKE_FROZEN=1 FAKE_NOW_EPOCH="$(ep "2026-12-06 08:44:59")"; expect_stop_before_down "週日 08:44:59 → 停在 pull 之前" "pull"

# ── 最晚可停機的時點（正式的預算，判斷到秒）──
cut_case() {   # cut_case 名稱 時刻 預期(ok|stop) [FAKE_…]
  local name="$1" when="$2" want="$3"; shift 3
  KEEP_T=1 setup_case cut; run_deploy FAKE_FROZEN=1 FAKE_NOW_EPOCH="$(ep "$when")" "$@"
  if [ "$want" = ok ]; then t_ok "最晚停機：$name $when → 部署"
  elif [ "$RC" -ne 0 ] && no_down && no_marker && called "^compose build"; then ok "最晚停機：$name $when → down 之前停下、⛔ 沒有寫標記"
  else ng "最晚停機：$name $when：rc $RC：$(tail -1 "$CASE/out")"; fi
}
cut_case "平日第一段（恢復期限 14:58 − 664 秒）" "$THU 14:46:56" ok
cut_case "平日第一段" "$THU 14:46:57" stop
cut_case "平日第二段（時段尾端 15:50:59 − 寫標記 7 秒）" "$THU 15:50:52" ok
cut_case "平日第二段" "$THU 15:50:53" stop
cut_case "週末（恢復期限 23:59 − 664 秒，比尾端早）" "$SAT 23:47:56" ok
cut_case "週末" "$SAT 23:47:57" stop
cut_case "有 migration、平日第二段" "$THU 15:50:52" ok "$PEND"
cut_case "有 migration、週末（23:59 − 4674 秒）" "$SAT 22:41:06" ok "$PEND"
KEEP_T=1 setup_case cutmig; run_deploy FAKE_FROZEN=1 FAKE_NOW_EPOCH="$(ep "$SAT 22:41:07")" "$PEND"
if [ "$RC" -ne 0 ] && grep_out "有待套用的 migration" && ! called "^docker run -d --name stock_trading-trialpg" && no_down; then ok "最晚停機：有 migration、週末 22:41:07 → 試跑之前停下"; else ng "有 migration 22:41:07：rc $RC：$(tail -1 "$CASE/out")"; fi
KEEP_T=1 setup_case cutmig1; run_deploy FAKE_FROZEN=1 FAKE_NOW_EPOCH="$(ep "$THU 14:10:00")" "$PEND"
if [ "$RC" -ne 0 ] && grep_out "有待套用的 migration" && ! called "^docker run -d --name stock_trading-trialpg" && no_down; then ok "有 migration、平日第一段 14:10 → 試跑之前停下（這一段來不及）"; else ng "有 migration 第一段：rc $RC：$(tail -1 "$CASE/out")"; fi
# build 期間時間往前走
setup_case crossend; run_deploy FAKE_NOW_EPOCH="$(ep "$THU 14:50:00")" FAKE_JUMP_AT_BUILD=60
if [ "$RC" -ne 0 ] && called "^compose build" && no_down && no_marker && grep_out "還沒 down、⛔ 沒有寫標記"; then ok "build 拖過時段尾端 → down 之前停下、⛔ 沒有寫標記"; else ng "build 拖過時段尾端：rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case crossnext; run_deploy FAKE_NOW_EPOCH="$(ep "$THU 14:45:00")" FAKE_JUMP_AT_BUILD=1680
if [ "$RC" -eq 0 ] && grep_out "最後判斷：時段「1-5 1512-1550 1850 after_close」"; then ok "14:45 開始、build 完已是 15:13 → 用第二段的條件放行"; else ng "跨到第二段：rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case imgslow; run_deploy FAKE_NOW_EPOCH="$(ep "$THU 14:50:50")" FAKE_IMGID_DELAY=1
if [ "$RC" -ne 0 ] && no_down && no_marker && [ ! -e "$CASE/scripts/.deploy-incomplete" ] && grep_out "⛔ 沒有寫標記"; then ok "讀新 image ID 時拖過時點 → 最後判斷擋下、⛔ 沒有寫過標記"; else ng "讀 image ID 拖過時點：rc $RC：$(tail -1 "$CASE/out")"; fi

# ── after_close：只核對最新一輪與緊接的尾端 ──
ac_case() {   # ac_case 名稱 預期(ok|stop) FAKE_…
  local name="$1" want="$2"; shift 2
  setup_case ac; run_deploy FAKE_FROZEN=1 FAKE_NOW_EPOCH="$(ep "$THU 15:20:00")" "$@"
  if [ "$want" = ok ]; then t_ok "after_close：$name → 部署"
  else expect_stop_before_down "after_close：$name → 停在 pull 之前" "pull"; fi
}
ac_case "最新一輪 success、尾端 success" ok
sql_close="$(sed -n 's/^AFTER_CLOSE_SQL="\(.*\)"$/\1/p' "$CASE/scripts/deploy.sh")"
if [ -n "$sql_close" ] && [ "$(cat "$CASE/state/close_sql")" = "$sql_close" ]; then ok "after_close：送出的 SQL 就是 AFTER_CLOSE_SQL（在拋棄式 PostgreSQL 上的實測見第五節）"; else ng "after_close：送出的 SQL 不同"; fi
ac_case "休市日 skipped、尾端 success" ok 'FAKE_CLOSE_OUT=skipped|true|success|true|0\n'
ac_case "尾端 failed" stop 'FAKE_CLOSE_OUT=success|true|failed|true|0\n'
ac_case "尾端沒有紀錄" stop 'FAKE_CLOSE_OUT=success|true|-|false|0\n'
ac_case "尾端還在跑" stop 'FAKE_CLOSE_OUT=success|true|running|false|0\n'
ac_case "最新一輪 failed" stop 'FAKE_CLOSE_OUT=failed|true|success|true|0\n'
ac_case "有別的輪重疊" stop 'FAKE_CLOSE_OUT=success|true|success|true|1\n'
ac_case "查不到" stop FAKE_CLOSE_RC=2
grep_out "收盤批次" || ng "after_close 查不到：訊息要提收盤批次"

# ── --outside-window ──
arg_case() {   # arg_case 名稱 理由
  setup_case owarg; DEPLOY_ARGV=(--outside-window "$2"); run_deploy; DEPLOY_ARGV=()
  if [ "$RC" -ne 0 ] && ! called "^docker" && ! called "^compose"; then ok "--outside-window：$1 → 停下、⛔ 沒有呼叫 docker"; else ng "--outside-window $1：rc $RC"; fi
}
arg_case "理由是空的" ""
arg_case "理由只有空白" "   "
arg_case "理由有換行" $'修復\n第二行'
arg_case "理由超過 200 字" "$(printf '字%.0s' $(seq 1 201))"
setup_case owok; DEPLOY_ARGV=(--outside-window "緊急修復 I-999"); run_deploy FAKE_NOW_EPOCH="$(ep "$THU 10:00:00")"; DEPLOY_ARGV=()
if [ "$RC" -eq 0 ] && grep_out "時段外部署" && hist_has "outside-window 緊急修復 I-999" && grep_out "停機預算"; then ok "--outside-window 理由 → 時段外照樣部署、理由寫進 .deploy-history、印出停機預算"; else ng "--outside-window：rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case owjobs; DEPLOY_ARGV=(--outside-window "緊急修復"); run_deploy FAKE_NOW_EPOCH="$(ep "$THU 10:00:00")" 'FAKE_JOBS_OUT=1|0|0|0|0\n'; DEPLOY_ARGV=()
expect_stop_before_down "--outside-window 但 job_runs 有 running → 照樣停下" "pull"
setup_case owhist; mkdir "$CASE/scripts/.deploy-history"; DEPLOY_ARGV=(--outside-window "緊急修復"); run_deploy FAKE_NOW_EPOCH="$(ep "$THU 10:00:00")"; DEPLOY_ARGV=()
expect_stop_before_down "--outside-window 但理由寫不進 .deploy-history → 停在 pull 之前" "pull" "^docker tag"
grep_out "時段外部署的理由要先記下" || ng "--outside-window 寫不進紀錄：訊息不對"
setup_case histbad; mkdir "$CASE/scripts/.deploy-history"; run_deploy
if [ "$RC" -eq 0 ] && grep_out "寫不進部署紀錄"; then ok "時段內、.deploy-history 寫不進去 → 只警告、部署照常"; else ng "時段內 history 寫不進去：rc $RC"; fi

# ── 排程與工作表、開始紀錄寫不進去的工作（⛔ 不可略過）──
setup_case jobs1; run_deploy 'FAKE_JOBS1_OUT=2|0|0|0|0\n'
expect_stop_before_down "job_runs 有 running（第一次）→ 停在 pull 之前" "pull" "^docker tag"
grep_out "job_runs 有 2 筆 running（daily_close@12-03 15:00）" || ng "job_runs running：訊息要列出名稱"
setup_case jobs1b; run_deploy 'FAKE_JOBS1_OUT=0|0|1|0|0\n'
expect_stop_before_down "market_backfill_jobs 有 pending → 停在 pull 之前" "pull"
setup_case jobs2; run_deploy 'FAKE_JOBS2_OUT=1|0|0|0|0\n'
if [ "$RC" -ne 0 ] && called "^compose build python-worker" && no_down && no_marker && grep_out "還沒 down"; then ok "build 期間出現 running（第二次）→ down 之前停下、⛔ 沒有寫標記"; else ng "jobs 第二次：rc $RC"; fi
setup_case jobsrc; run_deploy FAKE_JOBS_RC=2; expect_stop_before_down "工作表查詢失敗 → 停下" "pull"
setup_case jobsfmt; run_deploy 'FAKE_JOBS_OUT=0|0\n'; expect_stop_before_down "工作表的輸出格式不對 → 停下" "pull"
setup_case jobshang; run_deploy FAKE_JOBS_DELAY=$DB_DELAY
if [ "$RC" -ne 0 ] && [ "$ELAPSED" -le 8 ] && ! called "pull --ff-only" && no_leftover; then ok "工作表查詢卡住 → ${ELAPSED} 秒停下、⛔ 沒有殘留"; else ng "工作表查詢卡住：rc $RC、${ELAPSED} 秒"; fi
sql_jobs="$(sed -n 's/^JOBS_CHECK_SQL="\(.*\)"$/\1/p' "$CASE/scripts/deploy.sh")"
if [ -n "$sql_jobs" ] && [ "$(cat "$CASE/state/jobs_sql")" = "$sql_jobs" ] && called "timezone=Asia/Taipei"; then ok "工作表：送出的 SQL 就是 JOBS_CHECK_SQL、PGOPTIONS 帶 timezone"; else ng "工作表：SQL 或 PGOPTIONS 不對"; fi
setup_case startfail; run_deploy 'FAKE_OLD_LOG={"level":"error","msg":"job_runs start failed","job":"sr_analysis"}\n'
expect_stop_before_down "舊 backend 的 log 有 job_runs start failed → 停在 pull 之前" "pull"
if grep_out "sr_analysis" && called "^docker logs --since 2h cid_backend"; then ok "job_runs start failed：訊息帶 job 名稱、用 docker logs --since 2h"; else ng "job_runs start failed：訊息或參數不對"; fi
setup_case logsrc; run_deploy FAKE_LOGS_RC=1; expect_stop_before_down "讀不到 backend 的 log → 停下" "pull"
# 長 log（約 90 KB；要找的字串在最前面）：⛔ 不能因為 pipefail 下 grep -q 提早結束、printf broken pipe 就當成沒找到（T-094 實作複審 P1）
setup_case startfaillong; run_deploy FAKE_LOG_FILLER_KB=90 'FAKE_OLD_LOG={"level":"error","msg":"job_runs start failed","job":"sr_analysis"}\n'
expect_stop_before_down "長 log（90 KB）：舊 backend 有 job_runs start failed → 照樣停在 pull 之前" "pull"

# ── 回滾清單的歸屬 ──
deployed_case own && {
  if last_is "run_id r1 done" && hist_has "r1 start" && hist_has "r1 manifest" && hist_has "r1 done verify=ok"; then ok "歸屬：正常部署 → .deploy-last 是 done、history 有 start／manifest／done"; else ng "歸屬：正常部署的紀錄不對：$(cat "$CASE/scripts/.deploy-last" 2>/dev/null)"; fi
  redeploy DEPLOY_RUN_ID=r1
  if [ "$RC" -ne 0 ] && grep_out "RUN_ID r1 已經用過" && last_is "run_id r1 done" && ! called "^docker tag"; then ok "歸屬：RUN_ID 重用 → 停下、⛔ 沒有寫 .deploy-last"; else ng "歸屬：RUN_ID 重用：rc $RC：$(tail -1 "$CASE/out")"; fi
  rb "--run-id zz"
  if [ "$RC" -ne 0 ] && grep_out "--run-id zz 跟回滾清單的 run_id r1 不同"; then ok "歸屬：--run-id 跟清單不同 → 停下"; else ng "歸屬：--run-id 不同：rc $RC"; fi
  printf 'run_id r1 started\n' > "$CASE/scripts/.deploy-last"; before_snap="$(snap)"; rb
  if [ "$RC" -ne 0 ] && grep_out "最近一次部署 r1 停在留回滾目標之前" && [ "$(snap)" = "$before_snap" ]; then ok "歸屬：同一個 RUN_ID 但停在 started → 一般 --rollback 停下"; else ng "歸屬：started：rc $RC"; fi
  rm "$CASE/scripts/.deploy-last"; rb
  if [ "$RC" -ne 0 ] && grep_out "不存在"; then ok "歸屬：.deploy-last 不存在 → 一般 --rollback 停下、要 --run-id"; else ng "歸屬：.deploy-last 不存在：rc $RC"; fi
  printf 'garbage\n' > "$CASE/scripts/.deploy-last"; rb
  if [ "$RC" -ne 0 ] && grep_out "讀不懂"; then ok "歸屬：.deploy-last 讀不懂 → 停下"; else ng "歸屬：讀不懂：rc $RC"; fi
  rb "--run-id r1"
  if [ "$RC" -eq 0 ] && running_are a; then ok "歸屬：--rollback --run-id r1 → 回到 a"; else ng "歸屬：--run-id r1：rc $RC：$(tail -1 "$CASE/out")"; fi
}
# 未完成標記有復原優先權：R1 在 down 之後失敗、R2 被標記擋下 → .deploy-last 仍是 R1，一般 --rollback 照常
setup_case ownmark; run_deploy DEPLOY_RUN_ID=r1 FAKE_UP_RC=1
redeploy DEPLOY_RUN_ID=r2
if [ "$RC" -ne 0 ] && grep_out "沒有完成" && last_is "run_id r1 manifest"; then ok "歸屬：R1 在 down 之後失敗、R2 被標記擋下 → .deploy-last 仍是 r1 manifest"; else ng "歸屬：R2 被擋：rc $RC：$(cat "$CASE/scripts/.deploy-last" 2>/dev/null)"; fi
rb
if [ "$RC" -eq 0 ] && running_are a && no_marker; then ok "歸屬：一般 --rollback 照 R1 的標記與清單回滾"; else ng "歸屬：標記優先的回滾：rc $RC：$(tail -1 "$CASE/out")"; fi

# ── 部署後驗證：不成立 → rc 3、⛔ 不回滾、標記已解除 ──
pv_fail() {   # pv_fail 名稱 訊息片段 FAKE_…
  local name="$1" msg="$2"; shift 2
  setup_case pv; run_deploy "$@"
  if [ "$RC" -eq 3 ] && grep_out "$msg" && no_marker && last_is "run_id t087test done" && hist_has "done verify=failed" && running_are b && tags_are latest b && grep_out "./deploy.sh --rollback"; then
    ok "部署後驗證：$name → rc 3、⛔ 沒有回滾、標記已解除"
  else
    ng "部署後驗證：$name：rc $RC：$(grep '✗' "$CASE/out" | head -2 | tr '\n' ' ')"
  fi
}
pv_fail "設定錯誤" "設定錯誤" 'FAKE_NEW_LOG_EXTRA={"msg":"config contract violated"}\n'
pv_fail "panic" "panic" 'FAKE_NEW_LOG_EXTRA={"msg":"panic: boom"}\n'
pv_fail "沒有 redis connected" "沒有 redis connected" "FAKE_NEW_LOG={\"msg\":\"schema check passed (read only)\",\"fingerprint\":\"$FPA\"}\n{\"msg\":\"scheduler started\"}\n"
pv_fail "schema 檢查的指紋不同" "schema 檢查的版本指紋" "FAKE_NEW_LOG={\"msg\":\"redis connected\"}\n{\"msg\":\"schema check passed (read only)\",\"fingerprint\":\"$(printf '%064d' 0)\"}\n{\"msg\":\"scheduler started\"}\n"
pv_fail ".env 管的鍵被改到" "compose 交給 backend 的設定" 'FAKE_ENV_AFTER=AUTH_JWT_SECRET=y\nPATH=/usr/bin\n'
pv_fail "前端入口不是這一版" "不是這一版的 index-AbC123.js" FAKE_UI_ENTRY=index-Other.js
pv_fail "這次重啟中斷了排程" "這次重啟中斷了 1 筆排程" 'FAKE_ABORTED_OUT=1|sr_analysis@12-05 09:59\n'
if grep -qF "$(sed -n 's/^JOB_ABORTED_ERROR="\(.*\)"$/\1/p' "$REPO/deploy.sh")" "$CASE/state/aborted_sql" && grep -q "to_timestamp(" "$CASE/state/aborted_sql"; then ok "部署後驗證：aborted 的查詢帶回收的固定文字與 down 的時刻"; else ng "部署後驗證：aborted 的查詢不對"; fi
pv_fail "重啟回收了殘留的 running" "回收上次未跑完的排程紀錄" 'FAKE_NEW_LOG_EXTRA={"msg":"回收上次未跑完的排程紀錄","aborted":1}\n'
pv_fail "孤兒回收失敗" "回收孤兒 job_runs 失敗" 'FAKE_NEW_LOG_EXTRA={"msg":"回收孤兒 job_runs 失敗"}\n'
pv_fail "長 log（90 KB）的孤兒回收失敗" "回收孤兒 job_runs 失敗" FAKE_LOG_FILLER_KB=90 'FAKE_NEW_LOG_EXTRA={"msg":"回收孤兒 job_runs 失敗"}\n'
UI_BUILT=index-Zz9.js pv_fail "build 目錄的入口跟 image 不同" "不是這一版的 index-Zz9.js"
setup_case pvredisoff; run_deploy "FAKE_NEW_LOG={\"msg\":\"redis disabled (no addr configured)\"}\n{\"msg\":\"schema check passed (read only)\",\"fingerprint\":\"$FPA\"}\n{\"msg\":\"scheduler started\"}\n"
if [ "$RC" -eq 0 ] && grep_out "⚠️ Redis 停用"; then ok "部署後驗證：Redis 停用 → 只警告"; else ng "Redis 停用：rc $RC"; fi
# 多行值（Docker Compose 接受）：只改後續行也要算成不同（T-094 實作複審 P3）
pv_fail ".env 多行值只改了後續行" "compose 交給 backend 的設定" 'FAKE_ENV_BEFORE=AUTH_JWT_SECRET=x⏎line2a\nPATH=/usr/bin\n' 'FAKE_ENV_AFTER=AUTH_JWT_SECRET=x⏎line2b\nPATH=/usr/bin\n'
setup_case pvenvml; run_deploy 'FAKE_ENV_BEFORE=AUTH_JWT_SECRET=x⏎line2\nPATH=/usr/bin\n' 'FAKE_ENV_AFTER=AUTH_JWT_SECRET=x⏎line2\nPATH=/usr/bin\n'
if [ "$RC" -eq 0 ]; then ok "部署後驗證：多行值前後相同 → 通過"; else ng "多行值相同：rc $RC：$(grep '✗' "$CASE/out" | head -1)"; fi
# 鍵名取自 compose 解析後的設定（config --format json；T-094 第二～四輪複審 P3；.env 的各種寫法由「二」用真的 compose 驗）：
# 多行值的續行（PATH=…、HOME=…）⛔ 不是鍵；labels 與其他服務的鍵⛔ 不算；繼承 shell 的鍵、含冒號的鍵、compose 跳脫過的鍵（<）都是鍵
setup_case pvcfgml
run_deploy 'FAKE_CONFIG_JSON_EXTRA=        "ML": "line1\\nPATH=/a",\n        "SQ": "x\047\\nHOME=/q",\n' \
  'FAKE_ENV_BEFORE=AUTH_JWT_SECRET=x\nML=line1⏎PATH=/a\nSQ=x\047⏎HOME=/q\nPATH=/usr/bin\nHOME=/root\nPY_ONLY=1\n' 'FAKE_ENV_AFTER=AUTH_JWT_SECRET=x\nML=line1⏎PATH=/a\nSQ=x\047⏎HOME=/q\nPATH=/other\nHOME=/home/app\nPY_ONLY=2\n'
if [ "$RC" -eq 0 ] && grep_out "compose 交給 backend 的設定鍵：5 個"; then ok "部署後驗證：多行值的續行、labels、其他服務的鍵⛔ 不當成鍵 → 只有 image 的 PATH、HOME 變了照樣通過"; else ng "鍵名的範圍不對：rc $RC：$(grep -E '✗|設定鍵' "$CASE/out" | head -2 | tr '\n' ' ')"; fi
pv_fail "繼承 shell 的鍵（FROM_HOST）被改到" "compose 交給 backend 的設定" 'FAKE_CONFIG_JSON_EXTRA=        "FROM_HOST": "hv",\n' 'FAKE_ENV_BEFORE=AUTH_JWT_SECRET=x\nFROM_HOST=hv\n' 'FAKE_ENV_AFTER=AUTH_JWT_SECRET=x\nFROM_HOST=other\n'
pv_fail "含冒號的鍵（flag:mode）被改到" "compose 交給 backend 的設定" 'FAKE_CONFIG_JSON_EXTRA=        "flag:mode": "alpha",\n' 'FAKE_ENV_BEFORE=AUTH_JWT_SECRET=x\nflag:mode=alpha\nflag=z\n' 'FAKE_ENV_AFTER=AUTH_JWT_SECRET=x\nflag:mode=beta\nflag=z\n'
pv_fail "compose 跳脫過的鍵（a\\u003cb，容器裡是 a<b）被改到" "compose 交給 backend 的設定" 'FAKE_CONFIG_JSON_EXTRA=        "a\\u003cb\\u0026c": "x",\n' 'FAKE_ENV_BEFORE=AUTH_JWT_SECRET=x\na<b&c=x\n' 'FAKE_ENV_AFTER=AUTH_JWT_SECRET=x\na<b&c=y\n'
pv_fail "compose.yml 的 environment 的鍵（REDIS_ADDR）被改到" "compose 交給 backend 的設定" 'FAKE_ENV_BEFORE=AUTH_JWT_SECRET=x\nREDIS_ADDR=redis:6379\n' 'FAKE_ENV_AFTER=AUTH_JWT_SECRET=x\nREDIS_ADDR=other:6379\n'
setup_case pvenvok; run_deploy 'FAKE_ENV_AFTER=AUTH_JWT_SECRET=x\nPATH=/other\nNEW_IMAGE_ENV=1\n'
if [ "$RC" -eq 0 ]; then ok "部署後驗證：只有 image 的 ENV 變了（.env 沒有的鍵）→ 通過"; else ng "image ENV 變了：rc $RC"; fi
setup_case pvjobs; run_deploy 'FAKE_JOBS3_OUT=1|0|0|0|0\n'
if [ "$RC" -eq 0 ] && grep_out "⚠️ 工作表不是全零"; then ok "部署後驗證：up 之後工作表不是全零 → 只警告"; else ng "部署後的工作表：rc $RC"; fi
setup_case pvok; run_deploy
if [ "$RC" -eq 0 ] && grep_out "摘要（T-094）" && grep_out "backend：aaaaaaaaaaaa → bbbbbbbbbbbb" && grep_out "前端入口：index-AbC123.js" && grep_out "部署後驗證：通過"; then ok "部署後驗證全部成立 → rc 0、印出摘要"; else ng "摘要：rc $RC"; fi

# ── 排程器已啟動才算恢復（final_check；計入停機預算）──
SCHED_T=8 setup_case sched; run_deploy FAKE_SCHED_DELAY=2; t_ok "排程器：/health 先成功、scheduler started 晚 2 秒 → 等到之後通過"
setup_case schednever; run_deploy FAKE_SCHED_DELAY=never
if [ "$RC" -eq 1 ] && grep_out "排程器沒有啟動" && marker_is "deploy starting t087test" && grep_out "接手（未完成標記 deploy starting t087test）：./deploy.sh --rollback"; then ok "排程器：一直沒有 scheduler started → 最終檢查失敗、標記 deploy starting、提示 --rollback"; else ng "排程器沒有啟動：rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case schedcron; run_deploy 'FAKE_NEW_LOG_EXTRA={"msg":"sr analysis cron register failed"}\n'
if [ "$RC" -eq 1 ] && grep_out "排程註冊失敗" && marker_is "deploy starting t087test"; then ok "排程器：log 有 cron register failed → 最終檢查失敗"; else ng "cron register failed：rc $RC"; fi
setup_case schedcronlong; run_deploy FAKE_LOG_FILLER_KB=90 'FAKE_NEW_LOG_EXTRA={"msg":"sr analysis cron register failed"}\n'
if [ "$RC" -eq 1 ] && grep_out "排程註冊失敗" && marker_is "deploy starting t087test"; then ok "長 log（90 KB）：新 backend 有 cron register failed → 最終檢查照樣失敗"; else ng "長 log 的 cron register failed：rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case pvlong; run_deploy FAKE_LOG_FILLER_KB=90
if [ "$RC" -eq 0 ] && grep_out "排程器已啟動" && grep_out "部署後驗證：通過"; then ok "長 log（90 KB）：scheduler started、redis connected 在最前面 → 照樣找得到、驗證通過"; else ng "長 log 的正常部署：rc $RC：$(tail -2 "$CASE/out" | tr '\n' ' ')"; fi

# ── 接手指令依實際標記 ──
setup_case tkdownmig; run_deploy "$PEND" FAKE_DOWN_RC=1
if [ "$RC" -ne 0 ] && marker_is "deploy migrating t087test" && grep_out "--confirm-migrator-stopped t087test" && ! grep_out "接手（未完成標記 deploy migrating t087test）：./deploy.sh --rollback"; then ok "接手：有 migration 時 down 失敗 → 標記 migrating、訊息給 T-087 的三步"; else ng "接手：有 migration 的 down 失敗：rc $RC：$(tail -1 "$CASE/out")"; fi
rb
if [ "$RC" -ne 0 ] && marker_is "deploy migrating t087test"; then ok "接手：一般 --rollback 被拒絕"; else ng "接手：一般 --rollback 應被拒絕：rc $RC"; fi
DEPLOY_ARGS="--clear-incomplete t087test"; fresh_calls; run_deploy; DEPLOY_ARGS=
if [ "$RC" -ne 0 ] && marker_is "deploy migrating t087test"; then ok "接手：--clear-incomplete 被拒絕"; else ng "接手：--clear-incomplete 應被拒絕：rc $RC"; fi
DEPLOY_ARGS="--confirm-migrator-stopped t087test"; fresh_calls; run_deploy; DEPLOY_ARGS=
c_rc=$RC; rb "--schema-checked t087test"
if [ "$c_rc" -eq 0 ] && [ "$RC" -eq 0 ] && no_marker && running_are a; then ok "接手：照訊息 --confirm-migrator-stopped → --rollback --schema-checked 完成"; else ng "接手：照訊息做：confirm rc $c_rc、rollback rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case tkdown; run_deploy FAKE_DOWN_RC=1
if [ "$RC" -ne 0 ] && marker_is "deploy stopped t087test" && grep_out "接手（未完成標記 deploy stopped t087test）：./deploy.sh --rollback"; then rb; if [ "$RC" -eq 0 ] && no_marker; then ok "接手：沒有 migration 時 down 失敗 → stopped、照訊息 --rollback 完成"; else ng "接手：down 失敗後 --rollback：rc $RC"; fi
else ng "接手：down 失敗：rc $RC：$(tail -1 "$CASE/out")"; fi
# down 之前寫標記：已換檔、讀回逾時
setup_case tkrb; run_deploy FAKE_HOOK_marker_after_mv=1:sleep:5
if [ "$RC" -ne 0 ] && no_down && no_marker && grep_out "不用恢復" && [ "$ELAPSED" -le 15 ]; then ok "已換檔、讀回逾時（a）→ 刪掉這一次的標記、⛔ 沒有 down、訊息是不用恢復（${ELAPSED} 秒）"; else ng "讀回逾時（a）：rc $RC、${ELAPSED} 秒：$(tail -1 "$CASE/out")"; fi
setup_case tkrbmig; run_deploy "$PEND" FAKE_HOOK_marker_after_mv=1:sleep:5 FAKE_HOOK_marker_clear_own=sleep:5
if [ "$RC" -ne 0 ] && no_down && marker_is "deploy migrating t087test" && grep_out "還沒 down" && grep_out "--confirm-migrator-stopped t087test" && ! grep_out "--clear-incomplete t087test"; then
  DEPLOY_ARGS="--confirm-migrator-stopped t087test"; fresh_calls; run_deploy; DEPLOY_ARGS=; c_rc=$RC
  rb "--schema-checked t087test"
  if [ "$c_rc" -eq 0 ] && [ "$RC" -eq 0 ] && no_marker && ! called "^compose up" && running_are a; then ok "讀回逾時（b）：刪除也卡住、留下 migrating → 照 T-087 的三步完成（快速路徑、⛔ 沒有重建）"; else ng "讀回逾時（b）照做：confirm $c_rc、rollback $RC：$(tail -1 "$CASE/out")"; fi
else ng "讀回逾時（b）：rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case tkrbstop; run_deploy FAKE_HOOK_marker_after_mv=1:sleep:5 FAKE_HOOK_marker_clear_own=sleep:5
if [ "$RC" -ne 0 ] && marker_is "deploy stopped t087test" && grep_out "--clear-incomplete t087test"; then
  DEPLOY_ARGS="--clear-incomplete t087test"; fresh_calls; run_deploy; DEPLOY_ARGS=
  if [ "$RC" -eq 0 ] && no_marker; then ok "讀回逾時（c）：留下 stopped → 照訊息 --clear-incomplete 完成"; else ng "讀回逾時（c）照做：rc $RC"; fi
else ng "讀回逾時（c）：rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case tkrbother; run_deploy FAKE_HOOK_marker_after_mv=1:sleep:5 'FAKE_HOOK_REWRITE=deploy stopped other'
if [ "$RC" -ne 0 ] && no_down && marker_is "deploy stopped other" && grep_out "不是這一次（t087test）寫的" && ! grep_out "--clear-incomplete other" && ! grep_out "接手（未完成標記"; then ok "讀回逾時（d）：標記是別的 RUN_ID → ⛔ 不刪、⛔ 不提示 --clear-incomplete，要人工查明"; else ng "讀回逾時（d）：rc $RC：$(tail -1 "$CASE/out")"; fi
# 有 migration、down 之後改成 stopped：已換檔、讀回逾時 → 依實際標記（stopped）提示 --rollback，⛔ 不宣稱 migrating（T-094 實作複審 P2）
setup_case tkmigstop; run_deploy "$PEND" FAKE_HOOK_marker_after_mv=2:sleep:5
if [ "$RC" -ne 0 ] && called "^compose down" && marker_is "deploy stopped t087test" && grep_out "接手（未完成標記 deploy stopped t087test）：./deploy.sh --rollback" && ! grep_out "--schema-checked" && ! called "stock_trading-migrator-t087test"; then
  rb; if [ "$RC" -eq 0 ] && no_marker && running_are a; then ok "down 之後改 stopped、讀回逾時 → 依實際標記提示 --rollback、照做完成"; else ng "改 stopped 逾時後 --rollback：rc $RC：$(tail -1 "$CASE/out")"; fi
else ng "down 之後改 stopped、讀回逾時：rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case tkmigother; run_deploy "$PEND" FAKE_HOOK_marker_after_mv=2:sleep:5 'FAKE_HOOK_REWRITE=deploy migrating other'
if [ "$RC" -ne 0 ] && marker_is "deploy migrating other" && grep_out "不是這一次（t087test）寫的" && ! grep_out "--rollback --schema-checked other"; then ok "down 之後讀回逾時、標記是別的 RUN_ID → 保留、要人工查明"; else ng "down 之後別的 RUN_ID：rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case tkbefore; run_deploy FAKE_HOOK_marker_before_mv=1:sleep:5
if [ "$RC" -ne 0 ] && no_down && no_marker && grep_out "不用恢復"; then ok "寫標記在換檔之前卡住 → ⛔ 沒有標記、⛔ 沒有 down"; else ng "換檔之前卡住：rc $RC"; fi
setup_case tkup; run_deploy FAKE_HOOK_marker_after_mv=2:sleep:5
if [ "$RC" -ne 0 ] && called "^compose down" && ! called "^compose up" && marker_is "deploy starting t087test" && grep_out "./deploy.sh --rollback"; then ok "up 前寫標記逾時 → ⛔ 沒有 up、依實際標記（starting）提示 --rollback"; else ng "up 前寫標記逾時：rc $RC：$(tail -1 "$CASE/out")"; fi
setup_case tkapply; run_deploy "$PEND" FAKE_HOOK_marker_after_mv=3:sleep:5
if [ "$RC" -ne 0 ] && ! called "stock_trading-migrator-t087test" && marker_is "deploy migrating t087test" && grep_out "--confirm-migrator-stopped"; then ok "套用前寫標記逾時 → ⛔ 沒有套用、依實際標記（migrating）給 T-087 的三步"; else ng "套用前寫標記逾時：rc $RC：$(tail -1 "$CASE/out")"; fi

# 停機預算算的狀態檔操作：沒有 migration 是 down 前、up 前各寫一次標記；有 migration 另外 5 次（備份的檢查與收尾、改 stopped、改 migrating、套用後的指紋）。
# 成功路徑上實際的次數要相同（T-094 實作複審 P2：最終檢查前先讀標記、備份後另讀大小，都⛔ 不在預算裡）
fileops_down_to_check() {   # down 之後到最終檢查通過之前（第一次刪標記之前）：「fileop 次數 讀標記次數 讀大小次數」（argv 裡 timeout -k 2 開頭的那幾次）
  awk '/^timeout -k [0-9]+ [0-9]+ .* down$/ { d = 1; next } d && / marker-clear / { exit }
    d && /^timeout -k 2 / { n++ } d && / marker-read / { r++ } d && / backup-size / { z++ } END { print n + 0, r + 0, z + 0 }' "$CASE/state/argv"
}
setup_case fobase; run_deploy
n="$(fileops_down_to_check)"
if [ "$RC" -eq 0 ] && [ "$n" = "1 0 0" ]; then ok "成功路徑（沒有 migration）：down 之後到最終檢查通過只有 1 次狀態檔操作（寫 starting）、⛔ 沒有讀標記"; else ng "成功路徑的狀態檔操作（沒有 migration）：rc $RC、$n 次"; fi
setup_case fomig; run_deploy "$PEND"
n="$(fileops_down_to_check)"
if [ "$RC" -eq 0 ] && [ "$n" = "6 0 0" ] && grep_out "備份完成：" && ! grep_out "備份完成：?"; then ok "成功路徑（有 migration）：down 之後到最終檢查通過是 6 次狀態檔操作（＝預算的 5＋寫 starting）、備份大小在收尾裡讀"; else ng "成功路徑的狀態檔操作（有 migration）：rc $RC、$n 次：$(grep '備份完成' "$CASE/out")"; fi

# ── 停機之後的呼叫都有強制終止（忽略 TERM 的假 CLI）──
setup_case killps; run_deploy FAKE_PS_IGNORE_TERM=1 FAKE_PS_DELAY=$DB_DELAY
if [ "$RC" -ne 0 ] && [ "$READY_ELAPSED" -ge 0 ] && [ "$READY_ELAPSED" -le 12 ] && no_leftover; then ok "readiness 的 compose ps 忽略 TERM → ${READY_ELAPSED} 秒停下（-k 強制終止）"; else ng "compose ps 忽略 TERM：rc $RC、${READY_ELAPSED} 秒"; fi
setup_case killhealth; run_deploy FAKE_HEALTH_IGNORE_TERM=1 FAKE_HEALTH_DELAY=$DB_DELAY
if [ "$RC" -ne 0 ] && [ "$READY_ELAPSED" -ge 0 ] && [ "$READY_ELAPSED" -le 12 ] && no_leftover; then ok "readiness 的 compose exec 忽略 TERM → ${READY_ELAPSED} 秒停下"; else ng "compose exec 忽略 TERM：rc $RC、${READY_ELAPSED} 秒"; fi
setup_case killrc; run_deploy FAKE_RC_INSPECT_HANG=$DB_DELAY
if [ "$RC" -ne 0 ] && [ "$READY_ELAPSED" -ge 0 ] && [ "$READY_ELAPSED" -le 12 ] && no_leftover; then ok "readiness 的 docker inspect 忽略 TERM → ${READY_ELAPSED} 秒停下"; else ng "docker inspect 忽略 TERM：rc $RC、${READY_ELAPSED} 秒"; fi
setup_case killms; run_deploy "$PEND" FAKE_MS2_HANG=$DB_DELAY
if [ "$RC" -ne 0 ] && [ "$ELAPSED" -le 20 ] && marker_is "deploy migrating t087test" && no_leftover; then ok "套用後的 -migrate=status 忽略 TERM → ${ELAPSED} 秒停下、標記 migrating"; else ng "-migrate=status 忽略 TERM：rc $RC、${ELAPSED} 秒"; fi

# ── 備份的開檔卡住（FIFO 在存在性檢查之後、受限子程序開檔之前注入）──
BACKUP_T=2 setup_case fifodump; run_deploy "$PEND" FAKE_HOOK_backup_open=fifo
if [ "$RC" -ne 0 ] && called "HOOK-FIRED backup-open" && grep_out "備份逾時" && marker_is "deploy stopped t087test" && ! called "stock_trading-migrator-t087test" && [ "$ELAPSED" -le 20 ]; then ok "建 .partial 的開檔卡住 → 逾時（${ELAPSED} 秒）、標記 stopped、⛔ 沒有套用"; else ng "備份開檔卡住：rc $RC、${ELAPSED} 秒：$(tail -1 "$CASE/out")"; fi
RESTORE_T=2 setup_case fiforestore; run_deploy "$PEND" FAKE_HOOK_restore_open=fifo
if [ "$RC" -ne 0 ] && called "HOOK-FIRED restore-open" && grep_out "pg_restore -l 逾時" && ! called "stock_trading-migrator-t087test" && [ "$ELAPSED" -le 20 ]; then ok "pg_restore -l 的開檔卡住 → 逾時（${ELAPSED} 秒）、⛔ 沒有套用"; else ng "pg_restore 開檔卡住：rc $RC、${ELAPSED} 秒：$(tail -1 "$CASE/out")"; fi

# ── deploy.sh 的字串跟 backend 的程式逐字相同 ──
v="$(sed -n 's/^JOB_ABORTED_ERROR="\(.*\)"$/\1/p' "$REPO/deploy.sh")"
if [ -n "$v" ] && grep -qF "const jobRunAbortedError = \"$v\"" "$REPO/backend/internal/store/job_run_repo.go"; then ok "JOB_ABORTED_ERROR 跟 backend 的 jobRunAbortedError 相同"; else ng "JOB_ABORTED_ERROR 跟 backend 不同"; fi
for k in LOG_SCHED_STARTED LOG_CRON_FAILED LOG_START_FAILED LOG_ORPHAN_FAILED LOG_ORPHAN_ABORTED LOG_SCHEMA_OK LOG_REDIS_OK LOG_REDIS_OFF; do
  v="$(sed -n "s/^$k=\"\(.*\)\"\$/\1/p" "$REPO/deploy.sh")"
  if [ -n "$v" ] && grep -rqF -- "$v" "$REPO/backend/cmd" "$REPO/backend/internal" --include='*.go'; then ok "$k（$v）在 backend 的程式裡找得到"; else ng "$k（$v）在 backend 的程式裡找不到"; fi
done

echo "== 二、compose 範本與 .env.example（真的 docker compose config）"

if ! docker compose version >/dev/null 2>&1; then
  ng "找不到 docker compose，第二部分無法執行"
else
  L="$WORK/layout"
  mkdir -p "$L/scripts" "$L/redis" "$L/other"
  sed -e "s#/path/to/scripts/stock_trading/.env#$L/scripts/.env#" -e "s#/path/to/redis-stack/.env#$L/redis/.env#" \
    "$REPO/docker-compose.yml" > "$L/scripts/compose.yml"
  cp "$REPO/.env.example" "$L/scripts/.env"
  chmod 600 "$L/scripts/.env"
  sed -i "s#^AUTH_JWT_SECRET=\$#AUTH_JWT_SECRET=$FAKE_JWT_MARKER#" "$L/scripts/.env"
  cat >> "$L/scripts/.env" <<'EOF'
T_SQ='a$b#c d'
T_UNQ=abc #comment
T_UNQ2=abc#kept
T_DQ="x#y"
T_SPACE='  lead'
EOF
  # 前後都有空白的值（用 printf 寫，原始碼裡才不會有行尾空白）
  printf 'T_TRIM=  trail  \n' >> "$L/scripts/.env"
  printf 'REDIS_PASSWORD=fake-redis-pw\n' > "$L/redis/.env"
  # 誘餌：執行時所在的目錄（other）放一個 .env，確認⛔ 不會被讀到（F1：compose 只找 project directory 的 .env，
  # 而那是 build 目錄；這裡的 project directory 是 repo 根目錄，所以根目錄⛔ 不能有 .env）
  printf 'GIN_MODE=debug\nLOG_RETENTION_DAYS=99\nAUTH_JWT_SECRET=decoy\n' > "$L/other/.env"
  [ -e "$REPO/.env" ] && ng "repo 根目錄有 .env，會被 compose 當成 interpolation 的來源，第二部分的結果不可信"
  benv() {
    (cd "$1" && env -u REDIS_PASSWORD -u AUTH_JWT_SECRET docker compose -f "$L/scripts/compose.yml" \
      --project-directory "$REPO" config --format json 2>/dev/null) \
      | python3 -I -c 'import json,sys; e=json.load(sys.stdin)["services"]["backend"]["environment"]; print(json.dumps(e, sort_keys=True))'
  }
  # T-094 第二～四輪複審 P3：deploy.sh 的鍵名取自 compose config --format json（JSON_AWK＋CFG_KEYS_AWK）。.env 放各種寫法——
  # 雙引號與單引號跨行（續行像 PATH=…）、單引號裡的 \'、KEY: value、export 與空白、只寫鍵名（有設定與沒設定的 shell 變數）、空值、帶點的鍵；
  # compose.yml 的 environment 另加含冒號、空白、< &、非 ASCII 的鍵（YAML 輸出會省略冒號鍵的引號，JSON 會把 < & 跳脫成 <）
  L2="$WORK/layout_keys"
  mkdir -p "$L2"
  cp "$L/scripts/compose.yml" "$L2/compose.yml"
  { cat "$L/scripts/.env"
    printf 'K_ML="l1\nPATH=/a"\n'
    printf "K_SQ='x\\\\'\nPATH=/b'\n"
    printf 'K_COLON: v1\nexport K_EXP = e1\nK_FROM_HOST\nK_UNSET_HOST\nK_EMPTY=\nK.DOT=d\n'
  } > "$L2/.env"
  sed -i "s#$L/scripts/.env#$L2/.env#" "$L2/compose.yml"
  printf 'services:\n  backend:\n    environment:\n      "flag:mode": alpha\n      "colon: sp": v\n      "a<b&c": x\n      "u\\u00e9": w\n' > "$L2/extra.yml"
  eval "$(sed -n "/^JSON_AWK='/,/^'\$/p;/^CFG_KEYS_AWK='/,/^'\$/p;/^ENV_PICK_AWK='/,/^'\$/p;/^ENV_TEMPLATE=/p" "$REPO/deploy.sh")"
  kc() { (cd "$L/other" && env -u REDIS_PASSWORD -u AUTH_JWT_SECRET -u K_UNSET_HOST K_FROM_HOST=hv docker compose -f "$L2/compose.yml" -f "$L2/extra.yml" --project-directory "$REPO" config "$@" 2>/dev/null); }
  keys_sh="$(kc --format json | LC_ALL=C awk "$JSON_AWK$CFG_KEYS_AWK" | LC_ALL=C sort)"
  keys_js="$(kc --format json | python3 -I -c 'import json,sys; print("\n".join(json.load(sys.stdin)["services"]["backend"]["environment"]))' | LC_ALL=C sort)"
  if [ -n "$keys_sh" ] && [ "$keys_sh" = "$keys_js" ] && grep -qx K_FROM_HOST <<<"$keys_sh" && grep -qx K_COLON <<<"$keys_sh" && grep -qx K_SQ <<<"$keys_sh" \
     && grep -qxF 'flag:mode' <<<"$keys_sh" && grep -qxF 'a<b&c' <<<"$keys_sh" && grep -qxF 'colon: sp' <<<"$keys_sh" \
     && ! grep -qx PATH <<<"$keys_sh" && ! grep -qx K_UNSET_HOST <<<"$keys_sh"; then
    ok "設定雜湊的鍵名：deploy.sh 從真的 compose config 取出的鍵跟 compose 的 JSON 完全相同（$(grep -c . <<<"$keys_sh") 個；跨行值、\\' 跳脫、KEY: value、export、繼承 shell、含冒號／空白／< & 與非 ASCII 的鍵都對）"
  else
    ng "設定雜湊的鍵名跟 compose 不同：只在 deploy.sh：$(comm -23 <(echo "$keys_sh") <(echo "$keys_js") | tr '\n' ' ')；只在 compose：$(comm -13 <(echo "$keys_sh") <(echo "$keys_js") | tr '\n' ' ')"
  fi
  # 同一組鍵拿去挑真的 docker 容器的 Config.Env（{{json .}}，⛔ 不跳脫 < &）：上面特殊的鍵都要挑得到、image 的 PATH ⛔ 不挑
  pcid="$(docker create --network none -e 'flag:mode=alpha' -e 'colon: sp=v' -e 'a<b&c=x' -e 'ué=w' -e 'K_ML=l1
PATH=/a' -e 'flag=z' postgres:16-alpine true 2>/dev/null)"
  if [ -n "$pcid" ]; then
    picked="$(docker inspect -f "$ENV_TEMPLATE" "$pcid" | LC_ALL=C awk "$JSON_AWK$ENV_PICK_AWK" <(printf '%s\n' "$keys_sh") - | LC_ALL=C sort | tr '\n' ' ')"
    docker rm -f "$pcid" >/dev/null 2>&1
    want_picked='"K_ML=l1\nPATH=/a" "a<b&c=x" "colon: sp=v" "flag:mode=alpha" "ué=w" '
    if [ "$picked" = "$want_picked" ]; then ok "設定雜湊的鍵名：真的 docker 容器的 Config.Env 依同一組鍵挑出 5 項（含冒號、< &、非 ASCII、多行值；flag 與 PATH ⛔ 不挑）"; else ng "挑容器的設定不對：$picked"; fi
  else
    ng "docker create 失敗，無法用真的容器驗設定的挑選"
  fi
  e_repo="$(benv "$REPO")"; e_scripts="$(benv "$L/scripts")"; e_other="$(benv "$L/other")"
  if [ -n "$e_repo" ] && [ "$e_repo" = "$e_scripts" ] && [ "$e_repo" = "$e_other" ]; then
    ok "從 repo、scripts、其他目錄執行，backend 最終的設定都相同"
  else
    ng "從不同目錄執行，backend 最終的設定不同（或解析失敗）"
  fi
  # shellcheck disable=SC2016  # 單引號裡是 python 程式，本來就不要 shell 展開
  printf '%s' "$e_repo" | python3 -I -c '
import json, sys
e = json.load(sys.stdin)
marker = sys.argv[1]
want = {
    "AUTH_JWT_SECRET": marker, "REDIS_PASSWORD": "fake-redis-pw",
    # config 的輸出把 $ 寫成 $$；container 拿到的是一個 $（2026-11-16 實測）
    "T_SQ": "a$$b#c d", "T_UNQ": "abc", "T_UNQ2": "abc#kept", "T_DQ": "x#y", "T_SPACE": "  lead", "T_TRIM": "trail",
    # T-093：四個晚間排程的 cron（.env.example 的值）
    "EVALUATION_UNIVERSE_CRON": "30 19 * * 1-5", "SR_ANALYSIS_CRON": "30 20 * * 1-5",
    "CHIP_SYNC_CRON": "0 22 * * 1-5", "SR_ANALYSIS_CHIP_CRON": "0 23 * * 1-5", "CORPORATE_ACTION_CRON": "30 6 * * 1-5",
    "DELISTING_URL": "https://www.twse.com.tw/rwd/zh/company/suspendListing?response=csv",
    "JOB_RETRY_ENABLED": "false", "JOB_RETRY_CUTOFF": "08:45", "FINMIND_API_KEY": "",
    # 誘餌的 .env ⛔ 不能被讀到
    "GIN_MODE": "", "LOG_RETENTION_DAYS": "14",
}
bad = [k for k, v in want.items() if e.get(k) != v]
if bad:
    print("  FAIL env_file 解析的結果不符：" + "、".join(bad)); sys.exit(1)
print("  ok   env_file 的值（含 $、#、引號、空白、cron）照 .env.example 開頭的說明解析；REDIS_PASSWORD 來自 Redis 的 .env")
' "$FAKE_JWT_MARKER" && PASS=$((PASS + 1)) || FAIL=$((FAIL + 1))

  sed "s#$L/redis/.env#$L/redis/missing.env#" "$L/scripts/compose.yml" > "$L/scripts/compose.missing.yml"
  if docker compose -f "$L/scripts/compose.missing.yml" --project-directory "$REPO" config -q >/dev/null 2>&1; then
    ng "env_file 指到不存在的檔應該報錯"
  else
    ok "env_file 指到不存在的檔 → compose 報錯（required: true）"
  fi
  if docker compose -f "$REPO/docker-compose.yml" --project-directory "$REPO" config -q >/dev/null 2>&1; then
    ng "範本的 /path/to 佔位沒改時應該報錯"
  else
    ok "範本的 /path/to 佔位沒改 → compose 報錯"
  fi
fi

# 靜態檢查：compose 範本、.env.example、deploy.sh 之間的 contract
python3 -I - "$REPO" <<'EOF' && PASS=$((PASS + 1)) || FAIL=$((FAIL + 1))
import re, sys, os
repo = sys.argv[1]
compose = open(os.path.join(repo, "docker-compose.yml"), encoding="utf-8").read()
example = open(os.path.join(repo, ".env.example"), encoding="utf-8").read()
deploy = open(os.path.join(repo, "deploy.sh"), encoding="utf-8").read()
contract = open(os.path.join(repo, "backend/internal/config/contract.go"), encoding="utf-8").read()
errs = []

# backend 的 environment 鍵
m = re.search(r"^  backend:\n(.*?)(?=^  \S|\Z)", compose, re.S | re.M)
block = m.group(1) if m else ""
em = re.search(r"^    environment:\n((?:      .*\n|\s*#.*\n)*)", block, re.M)
env_keys = set(re.findall(r"^      ([A-Z0-9_]+):", em.group(1) if em else "", re.M))
if not env_keys:
    errs.append("讀不到 backend 的 environment")
if "REDIS_PASSWORD" in env_keys:
    errs.append("backend 的 environment 有 REDIS_PASSWORD（會蓋掉 env_file）")
if re.search(r"\$\{[A-Z0-9_]+:?\?", compose):
    errs.append("compose 範本有必填的 ${…:?}")
if re.search(r"^\s*[^#\s].*format:\s*raw", block, re.M):
    errs.append("backend 的 env_file 用了 format: raw")

ex_keys = re.findall(r"^([A-Z0-9_]+)=", example, re.M)
if len(ex_keys) != len(set(ex_keys)):
    errs.append(".env.example 有重複的鍵")
ex = set(ex_keys)
if re.search(r"^\s*export\s", example, re.M):
    errs.append(".env.example 有 export")
if "REDIS_PASSWORD" in ex:
    errs.append(".env.example 有 REDIS_PASSWORD")
dup = sorted(ex & env_keys)
if dup:
    errs.append(".env.example 跟 environment 重複：" + "、".join(dup))

# 舊 deploy.sh 範本 export 的鍵（I-132 之前；REDIS_PASSWORD 除外）＋ 舊 compose 範本 environment 裡的應用設定，⛔ 不能漏
old = """AUTH_JWT_SECRET FINMIND_API_KEY FINMIND_INTRADAY_ENABLED FUGLE_ENABLED FUGLE_API_KEY YAHOO_ENABLED
YAHOO_RATE_LIMIT YAHOO_BATCH_SIZE EVALUATION_UNIVERSE_ENABLED EVALUATION_UNIVERSE_CRON EVALUATION_UNIVERSE_DAYS
CANDLE_GAP_DETECTION_ENABLED CANDLE_GAP_DETECTION_AGGREGATE_RATIO CANDLE_GAP_DETECTION_AGGREGATE_MIN_SYMBOLS
CANDLE_GAP_DETECTION_CANDIDATE_CAP_PER_RUN CANDLE_GAP_DETECTION_TIMEOUT_SEC CANDLE_GAP_DETECTION_LOOKBACK_TRADING_DAYS
CANDLE_GAP_DETECTION_REQUEST_INTERVAL_MS CANDLE_GAP_DETECTION_MARKET_STALE_DAYS CANDLE_GAP_DETECTION_CALENDAR_TTL_HOURS
CANDLE_GAP_DETECTION_BREAKER_FAILURES CANDLE_GAP_DETECTION_BREAKER_COOLDOWN_MIN SR_ANALYSIS_ENABLED SR_ANALYSIS_CRON
SR_ANALYSIS_CHIP_CRON SR_ANALYSIS_TIMEFRAME SR_ANALYSIS_LIMIT CORPORATE_ACTION_CRON DELISTING_ENABLED DELISTING_CRON
DELISTING_TIMEOUT_SEC JOB_RETRY_ENABLED JOB_RETRY_INTERVAL_MIN JOB_RETRY_MAX_RERUNS JOB_RETRY_CUTOFF
SR_ZONE_VERIFY_DAYS SR_ZONE_VERIFY_MAX_ANALYSES CORPORATE_ACTION_TIMEOUT_SEC CORPORATE_ACTION_SHARD_COUNT DELISTING_URL""".split()
missing = sorted(set(old) - ex - env_keys)
if missing:
    errs.append(".env.example 漏了：" + "、".join(missing))

# 機密留空、開關都是 false
for k in ("AUTH_JWT_SECRET", "FINMIND_API_KEY", "FUGLE_API_KEY"):
    if not re.search(rf"^{k}=$", example, re.M):
        errs.append(f".env.example 的 {k} 要留空")
for k in sorted(k for k in ex if k.endswith("_ENABLED")):
    if not re.search(rf"^{k}=false$", example, re.M):
        errs.append(f".env.example 的 {k} 要是 false")

# deploy.sh 的公開範例 JWT 要跟設定契約一致
dm = re.search(r'^PUBLIC_JWT_SECRETS="([^"]*)"', deploy, re.M)
cm = re.search(r"PublicJWTSecrets\s*=\s*\[\]string\{([^}]*)\}", contract)
if not dm or not cm or sorted(dm.group(1).split()) != sorted(re.findall(r'"([^"]*)"', cm.group(1))):
    errs.append("deploy.sh 的 PUBLIC_JWT_SECRETS 跟 contract.go 的 PublicJWTSecrets 不一致")
if re.search(r"^\s*export\s", deploy, re.M):
    errs.append("deploy.sh 還有 export")
if "up --build" in deploy:
    errs.append("deploy.sh 還有 up --build")

# T-087：deploy.sh 的 INSTANCE_SQL 要跟 backend 的 database.InstanceSQL 逐字相同（兩邊的輸出直接比對）
conn = open(os.path.join(repo, "backend/internal/database/migrator_conn.go"), encoding="utf-8").read()
gm = re.search(r"const InstanceSQL = ((?:`[^`]*`\s*\+?\s*)+)", conn)
go_sql = "".join(re.findall(r"`([^`]*)`", gm.group(1))) if gm else None
sm = re.search(r'^INSTANCE_SQL="([^"]*)"$', deploy, re.M)
if not go_sql or not sm or sm.group(1) != go_sql:
    errs.append("deploy.sh 的 INSTANCE_SQL 跟 database.InstanceSQL 不一致")

if errs:
    for e in errs:
        print("  FAIL " + e)
    sys.exit(1)
print(f"  ok   範本 contract：environment {len(env_keys)} 個鍵、.env.example {len(ex)} 個鍵，不重複、不漏鍵；"
      "沒有 REDIS_PASSWORD、${…:?}、export；deploy.sh 的公開範例 JWT 跟 contract.go 一致、INSTANCE_SQL 跟 database.InstanceSQL 一致")
EOF

echo "== 三、dc.sh"
D="$WORK/dc"
mkdir -p "$D/scripts"
sed "s#^PROJECT_DIR=\"/path/to/trading\"#PROJECT_DIR=\"$D/build\"#" "$REPO/dc.sh" > "$D/scripts/dc.sh"
: > "$D/scripts/compose.yml"
run_dc() {
  : > "$D/calls"
  env -i PATH="$FAKEBIN:/usr/bin:/bin" CALL_LOG="$D/calls" WORK_STATE="$D" bash "$D/scripts/dc.sh" "$@" > "$D/out" 2>&1
  RC=$?
}
run_dc ps
if [ "$RC" -eq 0 ] && grep -qx "compose ps" "$D/calls"; then ok "dc.sh ps → 直接執行"; else ng "dc.sh ps：rc $RC"; fi
run_dc config
if [ "$RC" -eq 2 ] && [ ! -s "$D/calls" ]; then ok "dc.sh config → 擋下、⛔ 沒有呼叫 docker"; else ng "dc.sh config：rc $RC"; fi
run_dc down
if [ "$RC" -eq 2 ] && [ ! -s "$D/calls" ]; then ok "dc.sh down（沒有 --yes）→ 擋下"; else ng "dc.sh down：rc $RC"; fi
run_dc --yes down
if [ "$RC" -eq 0 ] && grep -qx "compose down" "$D/calls"; then ok "dc.sh --yes down → 執行"; else ng "dc.sh --yes down：rc $RC"; fi
run_dc -f other.yml ps
if [ "$RC" -eq 2 ] && [ ! -s "$D/calls" ]; then ok "dc.sh 的 compose 全域選項 → 擋下"; else ng "dc.sh -f：rc $RC"; fi

echo "== 五、T-094 的 SQL（拋棄式 PostgreSQL；⛔ 不連任何既有的 DB）"
if ! docker image inspect postgres:16-alpine >/dev/null 2>&1; then
  ng "需要本機的 postgres:16-alpine（⛔ 不在測試裡拉 image）"
else
  PGT="t094sql-$(od -An -N3 -tx1 /dev/urandom | tr -d ' \n')"
  if docker run -d --rm --name "$PGT" --network none -e POSTGRES_PASSWORD=t094-only postgres:16-alpine >/dev/null 2>&1; then
    for _ in $(seq 1 60); do docker exec "$PGT" pg_isready -U postgres -q 2>/dev/null && break; /bin/sleep 0.5; done
    /bin/sleep 1
    pq() { docker exec -i -e PGOPTIONS="-c timezone=Asia/Taipei" "$PGT" psql -U postgres -X -q -v ON_ERROR_STOP=1 -tA "$@"; }
    pq -c "CREATE TABLE job_runs (id BIGSERIAL PRIMARY KEY, job_name VARCHAR(40) NOT NULL, status VARCHAR(10) NOT NULL DEFAULT 'running',
             symbols_total INT NOT NULL DEFAULT 0, symbols_failed INT NOT NULL DEFAULT 0, error TEXT,
             started_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, finished_at TIMESTAMPTZ);
           CREATE TABLE chip_sync_jobs (id SERIAL, status VARCHAR(15)); CREATE TABLE market_backfill_jobs (id SERIAL, status VARCHAR(15));
           CREATE TABLE sr_scoring_train_jobs (id SERIAL, status VARCHAR(15)); CREATE TABLE sr_evaluation_jobs (id SERIAL, status VARCHAR(20));" >/dev/null
    SQL_AC="$(sed -n 's/^AFTER_CLOSE_SQL="\(.*\)"$/\1/p' "$REPO/deploy.sh")"
    SQL_JOBS="$(sed -n 's/^JOBS_CHECK_SQL="\(.*\)"$/\1/p' "$REPO/deploy.sh")"
    # run_rows 名稱 SQL（插入當天的列；時刻用台北時間 HH:MM:SS）：job,status,開始,結束（結束空的＝NULL）
    ac_rows() {
      local spec="$1" ins="TRUNCATE job_runs RESTART IDENTITY;" j st b e
      local IFS=';'
      for r in $spec; do
        IFS=, read -r j st b e <<<"$r"
        if [ -n "$e" ]; then e="current_date + time '$e'"; else e=NULL; fi
        ins="$ins INSERT INTO job_runs (job_name, status, started_at, finished_at) VALUES ('$j', '$st', current_date + time '$b', $e);"
      done
      pq -c "$ins" >/dev/null && pq -c "$SQL_AC"
    }
    ac_sql() {   # ac_sql 名稱 預期（放行 pass／擋下 block） 列…
      local name="$1" want="$2" out got
      out="$(ac_rows "$3")" || { ng "after_close SQL：$name：查詢失敗"; return; }
      case "$out" in 'success|true|success|true|0'|'skipped|true|success|true|0') got=pass ;; *) got=block ;; esac
      if [ "$got" = "$want" ]; then ok "after_close SQL：$name → $want（$out）"; else ng "after_close SQL：$name → $got（$out），預期 $want"; fi
    }
    ac_sql "正常（15:00 收盤 → 尾端）" pass "daily_close,success,15:00:00,15:02:00;sr_zone_verify,success,15:02:00,15:02:30"
    ac_sql "休市日 skipped → 尾端 success" pass "daily_close,skipped,15:00:00,15:00:01;sr_zone_verify,success,15:00:01,15:00:20"
    ac_sql "前一輪在這一輪開始之前就完整結束" pass "daily_close,success,14:56:00,14:57:00;sr_zone_verify,failed,14:57:00,14:58:00;daily_close,success,15:00:00,15:02:00;sr_zone_verify,success,15:02:00,15:02:30"
    ac_sql "v1.0 review 的跨輪混搭（14:56 手動成功＋尾端失敗、15:00 失敗＋尾端成功）" block "daily_close,success,14:56:00,14:57:00;sr_zone_verify,failed,14:57:00,14:58:00;daily_close,failed,15:00:00,15:01:00;sr_zone_verify,success,15:01:00,15:01:30"
    ac_sql "v1.1 review 的交錯（A 先開始、B 接著開始、A 的尾端在 B 收盤完成前成功、B 的尾端還沒建列）" block "daily_close,success,15:00:00,15:01:00;daily_close,success,15:00:10,15:02:00;sr_zone_verify,success,15:01:00,15:01:30"
    ac_sql "尾端開始得比收盤結束早（不算這一輪的尾端）" block "daily_close,success,15:00:00,15:02:00;sr_zone_verify,success,15:01:59,15:02:30"
    ac_sql "14:50 開始的收盤還在跑" block "daily_close,running,14:50:00,;daily_close,success,15:00:00,15:02:00;sr_zone_verify,success,15:02:00,15:02:30"
    ac_sql "這一輪之後又有一輪手動收盤" block "daily_close,success,15:00:00,15:02:00;sr_zone_verify,success,15:02:00,15:02:30;sr_zone_verify,success,15:05:00,15:05:30"
    ac_sql "尾端還在跑" block "daily_close,success,15:00:00,15:02:00;sr_zone_verify,running,15:02:00,"
    ac_sql "當天沒有收盤紀錄" block "sr_zone_verify,success,15:02:00,15:02:30"
    ac_sql "14:55 之前的收盤不算" block "daily_close,success,14:30:00,14:32:00;sr_zone_verify,success,14:32:00,14:32:30"
    # 工作表
    out="$(pq -c "TRUNCATE job_runs RESTART IDENTITY; INSERT INTO job_runs (job_name, status) VALUES ('a', 'running'), ('b', 'success'), ('c', 'running');
                 INSERT INTO chip_sync_jobs (status) VALUES ('pending'), ('done'); INSERT INTO sr_evaluation_jobs (status) VALUES ('running');" >/dev/null && pq -c "$SQL_JOBS")"
    if [ "$out" = "2|1|0|0|1" ]; then ok "JOBS_CHECK_SQL：running 2、chip pending 1、sr_evaluation running 1 → 2|1|0|0|1"; else ng "JOBS_CHECK_SQL：$out"; fi
    # 部署後驗證：被這次重啟回收成 aborted 的排程（down 的時刻之後才結束、error 是回收的固定文字）
    ab_err="$(sed -n 's/^JOB_ABORTED_ERROR="\(.*\)"$/\1/p' "$REPO/deploy.sh")"
    q="SELECT count(*) || '|' || coalesce(string_agg(job_name || '@' || to_char(started_at, 'MM-DD HH24:MI'), ',' ORDER BY id), '-') FROM job_runs WHERE status = 'aborted' AND error = '$ab_err' AND finished_at >= to_timestamp(EXTRACT(EPOCH FROM (current_date + time '15:20')::timestamptz)::bigint)"
    out="$(pq -c "TRUNCATE job_runs RESTART IDENTITY; INSERT INTO job_runs (job_name, status, error, started_at, finished_at) VALUES
                 ('sr_analysis', 'aborted', '$ab_err', current_date + time '15:19', current_date + time '15:21'),
                 ('old', 'aborted', '$ab_err', current_date + time '10:00', current_date + time '10:05'),
                 ('other', 'aborted', 'x', current_date + time '15:19', current_date + time '15:21');" >/dev/null && pq -c "$q")"
    if [[ "$out" =~ ^1\|sr_analysis@[0-9]{2}-[0-9]{2}\ 15:19$ ]]; then ok "部署後驗證的 aborted 查詢：只算 down 之後回收、error 是固定文字的（$out）"; else ng "aborted 查詢：$out"; fi
    docker rm -f "$PGT" >/dev/null 2>&1
  else
    ng "拋棄式 PostgreSQL 起不來"
  fi
fi

echo "== 四、靜態檢查"
for f in deploy.sh dc.sh scripts/test-deploy-sh.sh scripts/drill-deploy-rollback.sh; do
  if bash -n "$REPO/$f"; then ok "bash -n $f"; else ng "bash -n $f"; fi
done
# 主機沒裝 shellcheck 時可以用 container 跑（2026-11-16：deploy.sh、dc.sh 0 則）：
#   docker run --rm -v "$PWD":/mnt:ro -w /mnt koalaman/shellcheck:v0.10.0 deploy.sh dc.sh scripts/test-deploy-sh.sh
if command -v shellcheck >/dev/null 2>&1; then
  if shellcheck "$REPO/deploy.sh" "$REPO/dc.sh"; then ok "shellcheck deploy.sh dc.sh"; else ng "shellcheck deploy.sh dc.sh"; fi
else
  echo "  skip shellcheck（沒有安裝）"
fi

echo "==> test-deploy-sh：通過 $PASS、失敗 $FAIL"
[ "$FAIL" -eq 0 ]
