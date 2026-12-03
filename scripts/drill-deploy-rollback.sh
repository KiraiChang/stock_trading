#!/bin/bash
# deploy.sh 回滾的實機演練（T-092；規格見 docs/development-workflow.md「部署腳本：失敗即停」的「回滾」）。
#
# 用真的 docker 與 compose 驗假 docker 驗不到的地方：指令格式、標籤、compose ps／inspect 的輸出、--force-recreate 真的重建。
# 三個服務是 busybox 做的假服務（backend 認得 -check-config／-migrate=status、python-server 的 /health、python-worker），
# DB 是只有假 psql 的 busybox 容器。project 名稱每一輪都不同（t092drill-<亂數>），⛔ 不碰 dev、live 或另一輪演練的資源；
# ⛔ 不拉 image（主機上要先有 busybox:latest）。
# 流程：啟動 v1 → --preflight → 部署 v2 → --rollback（完整路徑）→ 再 --rollback（快速路徑）→ 部署 v3（python-server 起不來）
#   → 重跑部署被擋 → --rollback → 部署 v4（python-worker 一直重啟）→ --rollback → 標記、--clear-incomplete、--preflight
#   → DB 的版本紀錄變了（一般回滾被擋、--schema-checked 通過）→ compose 的 DSN 指到別的 DB（一般回滾被擋、改回來之後通過）
#   → latest 是不認得 -migrate 的 image（一般回滾用 dbcheck 標籤查 DB、通過）
#   → T-094：部署停在留回滾目標之前（一般回滾被擋、--run-id 通過）→ 前端入口不符（部署後驗證 rc 3）→ 排程器沒有啟動（最終檢查失敗）。
# ⚠️ 時段設成每天 00:00～23:59（恢復期限 23:59）：23:40 之後跑，停機預算會超過恢復期限而被擋下。
# 結束時（成功、失敗、中斷）一律清掉容器、image、網路與暫存目錄，並確認⛔ 沒有殘留。
#
# 用法：scripts/drill-deploy-rollback.sh [deploy.sh 範本（預設 repo 的 deploy.sh）]；約 1～2 分鐘。結束碼：0 全部通過、1 有失敗。
set -uo pipefail
REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TPL="${1:-$REPO/deploy.sh}"
# 每一輪用獨立的 project 名稱（實作複審第二輪：共用 t092drill 時，同時跑的兩輪會清到對方的容器與 image）
P="t092drill-$(od -An -N3 -tx1 /dev/urandom | tr -d ' \n')"
# T-092 複審：compose 的 project 名稱會被環境變數覆寫（COMPOSE_PROJECT_NAME=stock_trading_dev 時，up／down 會打到 dev 的 stack）。
# 先清掉所有 COMPOSE_* 環境變數，再明確指定 project：啟動、受測的 deploy.sh、清理三條路徑都繼承同一個值；compose.yml 也寫 name:
for v in $(compgen -e); do case "$v" in COMPOSE_*) unset "$v" ;; esac; done
export COMPOSE_PROJECT_NAME="$P"
TARGET_OK=0
# 假 DB 建立成功之後才記下容器 ID，清理只依這個 ID 刪（⛔ 不依名稱刪：名稱被別人先佔走時會刪到別人的）
FAKEDB_ID=""
if ! { command -v docker >/dev/null 2>&1 && docker image inspect busybox:latest >/dev/null 2>&1; }; then echo "需要 docker 與本機的 busybox:latest" >&2; exit 1; fi
if docker ps -a --format '{{.Names}}' | grep -q "^$P" || [ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$P")" ]; then
  echo "已經有 $P 的容器（上一次沒清乾淨？），⛔ 不動它，停止" >&2; exit 1
fi
D="$(mktemp -d "${TMPDIR:-/tmp}/drill-deploy-rollback.XXXXXX")"
# 正規化成跟 deploy.sh 的 SCRIPT_DIR 一樣的寫法（cd && pwd）：TMPDIR 帶 .. 時，compose.yml 的 env_file 路徑才會跟 deploy.sh 算的相同
D="$(cd "$D" && pwd)"
PASS=0; FAIL=0
ok() { PASS=$((PASS + 1)); echo "  ok   $*"; }
ng() { FAIL=$((FAIL + 1)); echo "  FAIL $*"; }
cleanup() {
  echo "== 清理"
  # 只在確認過目標是 t092drill 之後才 down（⛔ 不對沒驗證過的 project 做寫入）
  if [ "$TARGET_OK" = 1 ]; then docker compose -f "$D/scripts/compose.yml" --project-directory "$D/build/$P" down -t 2 >/dev/null 2>&1; fi
  [ -n "$FAKEDB_ID" ] && docker rm -f "$FAKEDB_ID" >/dev/null 2>&1
  docker images --format '{{.Repository}}:{{.Tag}}' | grep "^$P-" | xargs -r docker rmi -f >/dev/null 2>&1
  docker image prune -f --filter "label=t092drill=$P" >/dev/null 2>&1
  rm -rf "$D"
  local left
  left="$(docker ps -a --format '{{.Names}}' | grep "^$P" ; docker images --format '{{.Repository}}' | grep "^$P-"; docker network ls --format '{{.Name}}' | grep "^$P")"
  if [ -z "$left" ] && [ ! -e "$D" ]; then echo "  ok   清理完成：⛔ 沒有殘留的容器、image、網路與目錄"; else echo "  FAIL 清理後還有殘留：$left"; FAIL=$((FAIL + 1)); fi
  echo "==> 演練：通過 $PASS、失敗 $FAIL"
  [ "$FAIL" = 0 ]
}
trap 'cleanup; exit $?' EXIT
mkdir -p "$D"/{scripts,redis,backup,fakedb,work}; chmod 700 "$D/backup"
B="$D/build/$P"; S="$D/scripts"
G() { git -c user.name=drill -c user.email=drill@example.invalid "$@"; }

# ── 假 DB：只有 psql 腳本（回測 0|0、實例識別固定、migrator 連線 0）──
INST="7000000000000000001|trading|16384|20261202000000000000"
# 已套用的版本清單與它的 SHA-256（跟 backend 的 -migrate=status 同一套算法；deploy.sh 會比對兩邊）
APPLIED="1,2,3"
FP="$(printf '%s' "$APPLIED" | sha256sum | cut -c1-64)"
cat > "$D/fakedb/psql" <<EOF
#!/bin/sh
for a; do sql="\$a"; done
case "\$sql" in
  *"status = 'aborted'"*) echo '0|-' ;;
  *"string_agg(job_name"*) echo '-' ;;
  *chip_sync_jobs*) echo '0|0|0|0|0' ;;
  *sr_zone_verify*) echo 'success|true|success|true|0' ;;
  *backtest_jobs*) echo '0|0' ;;
  *pg_control_system*) echo '$INST' ;;
  *pg_stat_activity*) echo 0 ;;
  *goose_db_version*) echo '$APPLIED' ;;
  *) exit 3 ;;
esac
EOF
chmod 755 "$D/fakedb/psql"
if ! FAKEDB_ID="$(docker run -d --name "$P-fakedb" --label "t092drill=$P" -v "$D/fakedb/psql:/usr/local/bin/psql:ro" busybox:latest \
    sh -c 'trap "exit 0" TERM; while :; do sleep 1; done')" || ! [[ "$FAKEDB_ID" =~ ^[0-9a-f]{64}$ ]]; then
  FAKEDB_ID=""
  ng "（前置）假 DB 建立失敗（⛔ 不清理同名的容器：那不是這一輪建立的）"; exit 1
fi

# ── 假服務的原始碼（git：origin 是 bare repo，build 目錄是它的 clone）──
W="$D/work"
G init -q -b main "$W"
mkdir -p "$W"/{backend,pyserver,pyworker}
cat > "$W/backend/Dockerfile" <<'EOF'
FROM busybox:latest
LABEL t092drill=@P@
WORKDIR /app
COPY . /src/
RUN cp /src/trading-backend /app/ && chmod 755 /app/trading-backend && mkdir -p /www && cp /src/VERSION /www/health && cp /src/served.html /www/index.html \
  && if [ -e /src/NOSCHED ]; then touch /app/NOSCHED; fi
CMD ["./trading-backend"]
EOF
cat > "$W/backend/trading-backend" <<'EOF'
#!/bin/sh
# 演練用的假 backend：認得 check-config 與 migrate-statement-timeout 兩個旗標名稱（deploy.sh 會 grep）
case "${1:-}" in
  -check-config) exit 0 ;;
  -migrate=status) printf 'migrate: pending -\nmigrate: fingerprint %s\nmigrate: instance %s\n' "$FP" "$INST"; exit 0 ;;
esac
# T-094：backend 的 log（部署後驗證與最終檢查會看）
echo '{"msg":"redis connected"}'
echo "{\"msg\":\"schema check passed (read only)\",\"required\":3,\"fingerprint\":\"$FP\"}"
[ -e /app/NOSCHED ] || echo '{"msg":"scheduler started"}'
exec httpd -f -p 8080 -h /www
EOF
cat > "$W/pyserver/Dockerfile" <<'EOF'
FROM busybox:latest
LABEL t092drill=@P@
COPY . /src/
RUN mkdir -p /www && if [ ! -e /src/NOHEALTH ]; then cp /src/VERSION /www/health; fi
CMD ["httpd", "-f", "-p", "8001", "-h", "/www"]
EOF
cat > "$W/pyworker/Dockerfile" <<'EOF'
FROM busybox:latest
LABEL t092drill=@P@
COPY . /src/
CMD ["sh", "-c", "if [ -e /src/CRASH ]; then exit 1; fi; trap 'exit 0' TERM; while :; do sleep 1; done"]
EOF
sed -i "s/@P@/$P/" "$W"/*/Dockerfile   # image 的 label 帶這一輪的 project 名稱，清理只 prune 本輪的
setver() { local s; for s in backend pyserver pyworker; do echo "$1" > "$W/$s/VERSION"; done; }
# T-094：前端入口（build 目錄的 dist 與 image 裡實際回的，正常時相同）
setui() {
  mkdir -p "$W/backend/internal/ui/dist"
  printf '<html><script type="module" src="/assets/%s"></script></html>\n' "$1" > "$W/backend/internal/ui/dist/index.html"
  printf '<html><script type="module" src="/assets/%s"></script></html>\n' "${2:-$1}" > "$W/backend/served.html"
}
setui index-v1.js
push() { G -C "$W" add -A && G -C "$W" commit -qm "$1" && G -C "$W" push -q origin main; }
setver v1
G init -q --bare -b main "$D/origin.git"
G -C "$W" remote add origin "$D/origin.git"
push v1
G clone -q "$D/origin.git" "$B"

# ── scripts 目錄：compose.yml、.env（600）、Redis 的 .env、deploy.sh（範本換掉要填的值）──
cat > "$S/compose.yml" <<EOF
name: $P
services:
  backend:
    build: ./backend
    init: true
    restart: unless-stopped
    env_file:
      - path: $S/.env
      - path: $D/redis/.env
    environment:
      FP: "$FP"
      INST: "$INST"
  python-worker:
    build: ./pyworker
    init: true
    restart: unless-stopped
  python-server:
    build: ./pyserver
    init: true
    restart: unless-stopped
EOF
printf 'AUTH_JWT_SECRET=drill-only-0a9f\n' > "$S/.env"; chmod 600 "$S/.env"
printf 'REDIS_PASSWORD=drill\n' > "$D/redis/.env"
sed -e "s#^PROJECT_DIR=\"/path/to/trading\"#PROJECT_DIR=\"$B\"#" \
    -e "s#^REDIS_ENV_FILE=\"/path/to/redis-stack/.env\"#REDIS_ENV_FILE=\"$D/redis/.env\"#" \
    -e "s#^DB_CONTAINER=\"your-postgres-container\"#DB_CONTAINER=\"$P-fakedb\"#" \
    -e "s#^DB_USER=\"your-db-user\"#DB_USER=\"drill\"#" \
    -e "s#^BACKUP_DIR=\"/path/to/db-backups\"#BACKUP_DIR=\"$D/backup\"#" \
    -e "s#^MIN_MEM_AVAILABLE_MB=1536\$#MIN_MEM_AVAILABLE_MB=256#" \
    -e "s#^PY_READY_TIMEOUT_SEC=60\$#PY_READY_TIMEOUT_SEC=15#" \
    -e "s#^DEPLOY_WINDOWS=\".*\"\$#DEPLOY_WINDOWS=\"1-7 0000-2359 2359\"#" \
    -e "s#^SCHED_READY_TIMEOUT_SEC=30\$#SCHED_READY_TIMEOUT_SEC=10#" \
    "$TPL" > "$S/deploy.sh"
chmod 755 "$S/deploy.sh"
[ "$(diff "$TPL" "$S/deploy.sh" | grep -c '^>')" = 9 ] || { ng "（前置）deploy.sh 的代換不是 9 行"; exit 1; }

DC=(docker compose -f "$S/compose.yml" --project-directory "$B")
LOG="$D/log"
dep() { echo "  \$ ./deploy.sh $*" ; (cd "$S" && ./deploy.sh "$@") > "$LOG" 2>&1; RC=$?; sed 's/^/      | /' "$LOG" | tail -"${TAILN:-4}"; }
cimg() { docker inspect -f '{{.Image}}' "$P-$1-1" 2>/dev/null; }
cid() { docker inspect -f '{{.Id}}' "$P-$1-1" 2>/dev/null; }
iid() { docker image inspect -f '{{.Id}}' "$1" 2>/dev/null; }
SV="backend python-server python-worker"
snap_ids() { local s; for s in $SV; do printf '%s ' "$(cimg "$s")"; done; }
all_on() { local s i=0; for s in $SV; do i=$((i + 1)); [ "$(cimg "$s")" = "$(echo "$1" | cut -d' ' -f"$i")" ] || return 1; done; }
manifest_ids() { awk '$1 ~ /^(backend|python-server|python-worker)$/ { printf "%s ", $3 }' "$S/.deploy-rollback" 2>/dev/null; }
lgrep() { grep -qF -- "$1" "$LOG"; }

echo "== 0. 確認目標是獨立的 project，再啟動 v1（模擬既有的線上 stack）"
# 任何寫入之前：實際解析出來的 project 名稱與 image 名稱都要是 t092drill，而且這個 project ⛔ 沒有任何容器
cfg_name="$("${DC[@]}" config 2>/dev/null | sed -n 's/^name: //p')"
cfg_img="$("${DC[@]}" config --images backend 2>/dev/null)"
if [ "$cfg_name" = "$P" ] && [ "$cfg_img" = "$P-backend" ] && [ -z "$(docker ps -aq --filter "label=com.docker.compose.project=$P")" ]; then
  TARGET_OK=1; ok "目標確認：project $cfg_name、image $cfg_img、⛔ 沒有既有的容器"
else
  ng "（前置）目標不是獨立的 $P（project ${cfg_name:-?}、image ${cfg_img:-?}），⛔ 不啟動"; exit 1
fi
"${DC[@]}" up -d --build >/dev/null 2>&1 || { ng "（前置）v1 起不來"; exit 1; }
for _ in $(seq 1 30); do "${DC[@]}" exec -T backend wget -q -T 2 -O /dev/null http://python-server:8001/health 2>/dev/null && break; sleep 1; done
V1="$(snap_ids)"; echo "  v1：$V1" | cut -c1-120

echo "== 1. --preflight（還沒有回滾清單）"
dep --preflight
if [ "$RC" = 0 ] && lgrep "還沒有回滾清單" && [ ! -e "$S/.deploy-rollback" ]; then ok "--preflight 通過、提示還沒有清單、⛔ 沒有寫檔"; else ng "--preflight：rc $RC"; fi

echo "== 2. 部署 v2"
setver v2; push v2
TAILN=6 dep
V2="$(snap_ids)"
RID2="$(sed -n 's/^run_id //p' "$S/.deploy-rollback" 2>/dev/null)"
if [ "$RC" = 0 ] && [ "$(manifest_ids)" = "$V1" ] && [ "$V2" != "$V1" ] && [ ! -e "$S/.deploy-incomplete" ]; then ok "部署 v2 成功；回滾清單（$RID2）是 v1 的三個 ID"; else ng "部署 v2：rc $RC"; fi
if [ "$(awk '$1 ~ /^(backend|python-server|python-worker)$/ { print $2 }' "$S/.deploy-rollback" | grep -vc "^$P-")" = 0 ] \
   && grep -qxF "db $INST $FP" "$S/.deploy-rollback"; then ok "受測的 deploy.sh 也解析到 $P（回滾清單的 image 名稱），清單記了 DB 的實例與版本指紋"; else ng "回滾清單的 image 名稱不是 $P-*，或⛔ 沒有記 DB"; fi
okt=1; i=0; for s in $SV; do i=$((i + 1)); v="$(echo "$V1" | cut -d' ' -f$i)"
  [ "$(iid "$P-$s:rb-$RID2")" = "$v" ] && [ "$(iid "$P-$s:previous")" = "$v" ] || okt=0; done
if [ "$okt" = 1 ]; then ok "rb-$RID2 與 previous 都指到 v1"; else ng "rb-／previous 沒有指到 v1"; fi

echo "== 3. --rollback（完整路徑）"
C_BEFORE="$(cid backend) $(cid python-server) $(cid python-worker)"
TAILN=6 dep --rollback
C_AFTER="$(cid backend) $(cid python-server) $(cid python-worker)"
if [ "$RC" = 0 ] && all_on "$V1" && lgrep "up -d --no-build --force-recreate" && lgrep "DB 核對：腳本與 compose 的 backend 看到的 DB，實例識別與 migration 版本指紋都跟回滾清單記的相同" && [ ! -e "$S/.deploy-incomplete" ]; then ok "--rollback：DB 核對通過，三個容器都回到 v1 的 image、最終檢查通過"; else ng "--rollback：rc $RC，現在 $(snap_ids)"; fi
n_new=0; for i in 1 2 3; do [ "$(echo "$C_BEFORE" | cut -d' ' -f$i)" != "$(echo "$C_AFTER" | cut -d' ' -f$i)" ] && n_new=$((n_new + 1)); done
if [ "$n_new" = 3 ]; then ok "--force-recreate 在 Compose $(docker compose version --short) 上確實重建了三個容器"; else ng "只重建了 $n_new 個容器"; fi
if [ "$(iid "$P-backend:latest")" = "$(echo "$V1" | cut -d' ' -f1)" ]; then ok "latest 改回 v1"; else ng "latest 沒有改回 v1"; fi

echo "== 4. 再 --rollback 一次（快速路徑）"
dep --rollback
C_AGAIN="$(cid backend) $(cid python-server) $(cid python-worker)"
if [ "$RC" = 0 ] && lgrep "只改 latest" && [ "$C_AGAIN" = "$C_AFTER" ] && lgrep "最終檢查通過"; then ok "快速路徑：⛔ 沒有重建、最終檢查通過"; else ng "快速路徑：rc $RC"; fi

echo "== 5. 部署 v3（python-server 的 /health 起不來）"
setver v3; touch "$W/pyserver/NOHEALTH"; push v3
T0=$SECONDS; TAILN=3 dep; EL=$((SECONDS - T0))
RID3="$(sed -n 's/^run_id //p' "$S/.deploy-rollback" 2>/dev/null)"
if [ "$RC" != 0 ] && lgrep "python-server 的 /health 還沒正常" && lgrep "./deploy.sh --rollback" && [ "$(cat "$S/.deploy-incomplete" 2>/dev/null)" = "deploy starting $RID3" ] \
   && [ "$(manifest_ids)" = "$V1" ]; then ok "部署 v3 失敗（${EL} 秒）、標記 deploy starting $RID3、清單仍是 v1"; else ng "部署 v3：rc $RC"; fi
M_SUM="$(sha256sum "$S/.deploy-rollback" | cut -c1-12)"

echo "== 6. 直接重跑部署"
dep
if [ "$RC" != 0 ] && lgrep "沒有完成" && [ "$(sha256sum "$S/.deploy-rollback" | cut -c1-12)" = "$M_SUM" ]; then ok "重跑部署停在標記檢查，回滾清單⛔ 沒有變"; else ng "重跑部署：rc $RC"; fi

echo "== 7. --rollback 救回 v1"
TAILN=3 dep --rollback
if [ "$RC" = 0 ] && all_on "$V1" && [ ! -e "$S/.deploy-incomplete" ]; then ok "--rollback 救回 v1、解除標記"; else ng "--rollback 救回 v1：rc $RC，現在 $(snap_ids)"; fi

echo "== 8. 部署 v4（python-worker 一啟動就結束、一直重啟）"
rm "$W/pyserver/NOHEALTH"; setver v4; touch "$W/pyworker/CRASH"; push v4
TAILN=2 dep
if [ "$RC" != 0 ] && lgrep "python-worker" && [ -e "$S/.deploy-incomplete" ]; then ok "部署 v4 失敗（python-worker）、標記保留"; else ng "部署 v4：rc $RC"; fi
TAILN=3 dep --rollback
if [ "$RC" = 0 ] && all_on "$V1" && lgrep "force-recreate" && [ "$(docker inspect -f '{{.RestartCount}}' "$P-python-worker-1")" = 0 ]; then ok "--rollback 救回 v1（重建後 RestartCount 0）"; else ng "v4 之後 --rollback：rc $RC"; fi

echo "== 9. --clear-incomplete 與 --preflight"
printf 'deploy starting %s\n' "$RID3" > "$S/.deploy-incomplete"
dep --preflight
if [ "$RC" != 0 ] && lgrep "沒有完成"; then ok "--preflight：有未完成標記 → 失敗"; else ng "--preflight 有標記：rc $RC"; fi
dep --clear-incomplete "$RID3"
if [ "$RC" = 0 ] && [ ! -e "$S/.deploy-incomplete" ] && lgrep "三個服務目前的狀態"; then ok "--clear-incomplete 解除標記"; else ng "--clear-incomplete：rc $RC"; fi
dep --preflight
if [ "$RC" = 0 ] && lgrep "目前的回滾清單"; then ok "--preflight 通過、印出目前的回滾清單"; else ng "--preflight：rc $RC"; fi

echo "== 10. DB 的版本紀錄在部署之後變了"
RIDM="$(sed -n 's/^run_id //p' "$S/.deploy-rollback")"
# 原地覆寫、保留 inode（sed -i 會換成新檔，單一檔案的 bind mount 還是看到舊的內容）
newpsql="$(sed "s/echo '$APPLIED'/echo '$APPLIED,4'/" "$D/fakedb/psql")"
printf '%s\n' "$newpsql" > "$D/fakedb/psql"
docker exec "$FAKEDB_ID" grep -qF "$APPLIED,4" /usr/local/bin/psql || ng "（前置）假 DB 的版本清單沒有改到"
dep --rollback
if [ "$RC" != 0 ] && lgrep "migration 版本指紋" && lgrep "--rollback --schema-checked $RIDM" && ! lgrep "latest 已改回"; then ok "一般 --rollback 停下（版本指紋跟回滾清單記的不同）、⛔ 沒有改標籤"; else ng "版本紀錄變了的一般 --rollback：rc $RC"; fi
dep --rollback --schema-checked "$RIDM"
if [ "$RC" = 0 ] && all_on "$V1" && lgrep "停止確認通過"; then ok "人工核對後 --rollback --schema-checked 通過"; else ng "--schema-checked：rc $RC"; fi

echo "== 11. compose 的 DSN 指到別的 DB（DB_CONTAINER 那邊仍符合清單）"
# 假 DB 的版本清單改回來（原地覆寫、保留 inode），再把 compose.yml 裡 backend 的實例改成別的 DB
newpsql="$(sed "s/echo '$APPLIED,4'/echo '$APPLIED'/" "$D/fakedb/psql")"
printf '%s\n' "$newpsql" > "$D/fakedb/psql"
docker exec "$FAKEDB_ID" grep -qF "$APPLIED,4" /usr/local/bin/psql && ng "（前置）假 DB 的版本清單沒有改回來"
OTHER_INST="7000000000000000001|trading_other|16999|20261202000000000000"
sed -i "s/INST: \"$INST\"/INST: \"$OTHER_INST\"/" "$S/compose.yml"
grep -qF "INST: \"$OTHER_INST\"" "$S/compose.yml" || ng "（前置）compose.yml 沒有改到"
dep --rollback
if [ "$RC" != 0 ] && lgrep "compose 的 backend 連到的 DB 實例識別" && lgrep "--rollback --schema-checked $RIDM" && ! lgrep "latest 已改回"; then ok "一般 --rollback 停下（compose 的 DSN 指到別的 DB）、⛔ 沒有改標籤"; else ng "compose 的 DSN 不同的一般 --rollback：rc $RC"; fi
sed -i "s/INST: \"$OTHER_INST\"/INST: \"$INST\"/" "$S/compose.yml"
dep --rollback
if [ "$RC" = 0 ] && all_on "$V1" && lgrep "腳本與 compose 的 backend 看到的 DB"; then ok "改回來之後一般 --rollback 兩邊核對都通過"; else ng "改回來之後的一般 --rollback：rc $RC"; fi

echo "== 12. latest 是不認得 -migrate 的 image（模擬回滾改過 latest、途中失敗之後重試）"
# busybox 沒有 ./trading-backend：一般回滾如果拿 latest 查 DB 就會被擋；要用部署時記下的 dbcheck-<run_id>
docker tag busybox:latest "$P-backend:latest" || ng "（前置）改不了 $P-backend:latest"
DBQ="$(iid "$P-backend:dbcheck-$RIDM")"
# 對照：不帶 override、直接用 latest 時，真的 compose 確實找不到 -migrate
if "${DC[@]}" run --rm --no-deps -T --entrypoint grep backend -qF migrate-statement-timeout ./trading-backend >/dev/null 2>&1; then
  ng "（對照）latest 改成 busybox 之後，直接 compose run 還是找得到 -migrate"
else
  ok "（對照）latest 改成 busybox 之後，直接 compose run 找不到 -migrate"
fi
dep --rollback
if [ "$RC" = 0 ] && all_on "$V1" && lgrep "腳本與 compose 的 backend 看到的 DB" && [ -n "$DBQ" ] && [ "$DBQ" != "$(iid busybox:latest)" ] \
   && [ "$(iid "$P-backend:latest")" = "$(echo "$V1" | cut -d' ' -f1)" ] && ! ls "$S"/.deploy-dbcheck-*.yml >/dev/null 2>&1; then
  ok "一般 --rollback 用 dbcheck-$RIDM 查 compose 連到的 DB、通過；latest 改回 v1、override 檔已刪"
else
  ng "latest 不認得 -migrate 的一般 --rollback：rc $RC"
fi

echo "== 13. 部署停在留回滾目標之前（T-094：回滾清單的歸屬）"
RIDM="$(sed -n 's/^run_id //p' "$S/.deploy-rollback")"
rm -f "$W/pyworker/CRASH"; setver v5; push v5   # 第 8 步留下的 CRASH 拿掉
docker stop -t 2 "$P-python-worker-1" >/dev/null 2>&1 || ng "（前置）停不了 python-worker"
dep
RID5="$(sed -n 's/^run_id \([^ ]*\) started$/\1/p' "$S/.deploy-last" 2>/dev/null)"
if [ "$RC" != 0 ] && lgrep "python-worker 的容器是 exited" && [ -n "$RID5" ] && [ "$RID5" != "$RIDM" ] && [ "$(sed -n 's/^run_id //p' "$S/.deploy-rollback")" = "$RIDM" ]; then
  ok "部署停在留回滾目標之前：.deploy-last 是 $RID5 started、回滾清單仍是 $RIDM"
else ng "部署停在留回滾目標之前：rc $RC"; fi
dep --rollback
if [ "$RC" != 0 ] && lgrep "停在留回滾目標之前" && lgrep "--rollback --run-id $RIDM" && ! lgrep "latest 已改回"; then ok "一般 --rollback 停下、提示 --run-id $RIDM、⛔ 沒有改標籤"; else ng "一般 --rollback 應停下：rc $RC"; fi
TAILN=3 dep --rollback --run-id "$RIDM"
if [ "$RC" = 0 ] && all_on "$V1" && [ "$(docker inspect -f '{{.State.Status}}' "$P-python-worker-1")" = running ]; then ok "--rollback --run-id $RIDM 回到 v1（停掉的 python-worker 也重建起來）"; else ng "--rollback --run-id：rc $RC，現在 $(snap_ids)"; fi

echo "== 14. 部署 v6（前端入口不符：部署後驗證 rc 3）"
setver v6; setui index-v6.js index-v1.js; push v6
TAILN=8 dep
if [ "$RC" = 3 ] && lgrep "不是這一版的 index-v6.js" && [ ! -e "$S/.deploy-incomplete" ] && grep -q ' done$' "$S/.deploy-last" \
   && grep -q "done verify=failed" "$S/.deploy-history" && lgrep "摘要（T-094）" && ! all_on "$V1"; then
  ok "部署 v6：服務起來了、部署後驗證不成立 → rc 3、⛔ 沒有回滾、標記已解除、history 記 verify=failed"
else ng "部署 v6：rc $RC"; fi
TAILN=3 dep --rollback
if [ "$RC" = 0 ] && all_on "$V1"; then ok "v6 之後一般 --rollback 回到 v1（清單是這一次的）"; else ng "v6 之後 --rollback：rc $RC"; fi

echo "== 15. 部署 v7（排程器沒有啟動：最終檢查失敗）"
setver v7; setui index-v7.js; touch "$W/backend/NOSCHED"; push v7
TAILN=3 dep
RID7="$(sed -n 's/^run_id //p' "$S/.deploy-rollback" 2>/dev/null)"
if [ "$RC" = 1 ] && lgrep "排程器沒有啟動" && [ "$(cat "$S/.deploy-incomplete" 2>/dev/null)" = "deploy starting $RID7" ] && lgrep "./deploy.sh --rollback"; then
  ok "部署 v7：/health 正常但 log 沒有 scheduler started → 最終檢查失敗、標記 deploy starting"
else ng "部署 v7：rc $RC"; fi
TAILN=3 dep --rollback
if [ "$RC" = 0 ] && all_on "$V1" && [ ! -e "$S/.deploy-incomplete" ]; then ok "--rollback 救回 v1"; else ng "v7 之後 --rollback：rc $RC"; fi
