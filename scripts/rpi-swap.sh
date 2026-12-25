#!/usr/bin/env bash
set -euo pipefail

# Ignore SIGHUP so container recreation never aborts if the triggering SSH/ACP
# session drops while agy-gateway restarts.
trap '' HUP

STACK_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DATA_DIR="${STACK_DIR}/data"
STATUS_FILE="${DATA_DIR}/last-deploy.json"
LOG_FILE="${DATA_DIR}/last-deploy.log"
LOCK_FILE="/tmp/agy-gateway-deploy.lock"
IMAGE_NAME="agy-gateway-agy-gateway"

DEPLOY_ID="$(date -u +%Y%m%dT%H%M%SZ)"
GIT_REV="unknown"
WITH_TTYD=0
HEALTH_TIMEOUT=25
ROLLBACK_TIMEOUT=20
DELAY_SEC=2
PORT="${PORT:-8088}"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --deploy-id)
      DEPLOY_ID="${2:?missing --deploy-id value}"
      shift 2
      ;;
    --git-rev)
      GIT_REV="${2:?missing --git-rev value}"
      shift 2
      ;;
    --with-ttyd)
      WITH_TTYD=1
      shift
      ;;
    --health-timeout)
      HEALTH_TIMEOUT="${2:?missing --health-timeout value}"
      shift 2
      ;;
    --delay)
      DELAY_SEC="${2:?missing --delay value}"
      shift 2
      ;;
    --port)
      PORT="${2:?missing --port value}"
      shift 2
      ;;
    *)
      echo "Unknown argument: $1" >&2
      exit 2
      ;;
  esac
done

mkdir -p "$DATA_DIR"

# Serialize concurrent swaps so two deploys never race on docker compose up.
exec 9>"$LOCK_FILE"
if ! flock -w 60 9; then
  echo "Failed to acquire deploy lock ${LOCK_FILE} after 60s" >&2
  exit 1
fi

# Capture all output into persistent per-deploy log.
exec >"$LOG_FILE" 2>&1

STARTED_AT="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
TARGET_IMAGE_ID="$(docker images -q "${IMAGE_NAME}:latest" | head -n1 || true)"
PREVIOUS_IMAGE_ID="$(docker images -q "${IMAGE_NAME}:previous" | head -n1 || true)"
HEALTH_BODY=""
ROLLBACK_ATTEMPTED="false"
ROLLBACK_HEALTHY="false"
TTYD_RECREATED="false"
MESSAGE=""

json_escape() {
  local s="${1:-}"
  s="${s//\\/\\\\}"
  s="${s//\"/\\\"}"
  s="${s//$'\n'/\\n}"
  s="${s//$'\r'/}"
  s="${s//$'\t'/\\t}"
  printf '%s' "$s"
}

write_status() {
  local state="$1"
  local finished_at="$2"
  local tmp_file
  tmp_file="$(mktemp "${DATA_DIR}/.last-deploy.XXXXXX")"
  cat >"$tmp_file" <<EOF
{
  "deploy_id": "$(json_escape "$DEPLOY_ID")",
  "state": "$(json_escape "$state")",
  "git_rev": "$(json_escape "$GIT_REV")",
  "started_at": "$(json_escape "$STARTED_AT")",
  "finished_at": "$(json_escape "$finished_at")",
  "target_image_id": "$(json_escape "$TARGET_IMAGE_ID")",
  "previous_image_id": "$(json_escape "$PREVIOUS_IMAGE_ID")",
  "rollback_attempted": ${ROLLBACK_ATTEMPTED},
  "rollback_healthy": ${ROLLBACK_HEALTHY},
  "ttyd_recreated": ${TTYD_RECREATED},
  "health_response": "$(json_escape "$HEALTH_BODY")",
  "message": "$(json_escape "$MESSAGE")"
}
EOF
  chmod 0644 "$tmp_file"
  mv "$tmp_file" "$STATUS_FILE"
}

wait_for_health() {
  local timeout_sec="$1"
  local i body
  HEALTH_BODY=""
  for i in $(seq 1 "$timeout_sec"); do
    if body="$(curl -sf --max-time 2 "http://127.0.0.1:${PORT}/api/health" 2>/dev/null)"; then
      if [[ "$body" == *'"ok":true'* ]]; then
        HEALTH_BODY="$body"
        return 0
      fi
    fi
    sleep 1
  done
  return 1
}

echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Starting detached swap deploy_id=${DEPLOY_ID} git_rev=${GIT_REV} target=${TARGET_IMAGE_ID:-none} previous=${PREVIOUS_IMAGE_ID:-none}"
MESSAGE="Swap queued (grace delay ${DELAY_SEC}s)"
write_status "swapping" ""

# Short grace period so triggering SSH/ACP command exits cleanly before the
# active agy-gateway container is stopped and recreated.
if [[ "$DELAY_SEC" -gt 0 ]]; then
  sleep "$DELAY_SEC"
fi

cd "$STACK_DIR"

MESSAGE="Recreating agy-gateway container"
write_status "swapping" ""

SWAP_OK=0
if docker compose up -d --no-build --force-recreate agy-gateway; then
  echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Container recreated; waiting up to ${HEALTH_TIMEOUT}s for /api/health..."
  if wait_for_health "$HEALTH_TIMEOUT"; then
    SWAP_OK=1
  else
    echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Healthcheck timed out after ${HEALTH_TIMEOUT}s."
  fi
else
  echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] docker compose up failed for agy-gateway."
fi

if [[ "$SWAP_OK" -eq 1 ]]; then
  echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] agy-gateway is healthy: ${HEALTH_BODY}"
  if [[ "$WITH_TTYD" -eq 1 ]]; then
    echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Recreating agy-ttyd as requested (--with-ttyd)..."
    if docker compose up -d --no-build --force-recreate agy-ttyd; then
      TTYD_RECREATED="true"
    else
      echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] WARNING: agy-ttyd recreate failed (agy-gateway remains healthy)."
    fi
  fi
  MESSAGE="Deploy succeeded and passed healthcheck"
  write_status "healthy" "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  exit 0
fi

echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Capturing last 40 lines of agy-gateway logs before rollback:"
docker logs --tail 40 agy-gateway || true

if [[ -n "$PREVIOUS_IMAGE_ID" ]]; then
  ROLLBACK_ATTEMPTED="true"
  echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Attempting automatic rollback to ${IMAGE_NAME}:previous (${PREVIOUS_IMAGE_ID})..."
  MESSAGE="New image unhealthy; rolling back to previous image"
  write_status "rolling_back" ""

  docker tag "${IMAGE_NAME}:previous" "${IMAGE_NAME}:latest"
  if docker compose up -d --no-build --force-recreate agy-gateway && wait_for_health "$ROLLBACK_TIMEOUT"; then
    ROLLBACK_HEALTHY="true"
    MESSAGE="New image failed healthcheck; rolled back cleanly to previous image"
    echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Rollback succeeded: ${HEALTH_BODY}"
    write_status "rolled_back" "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    exit 1
  fi

  MESSAGE="New image failed healthcheck and automatic rollback also failed"
  echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] CRITICAL: Rollback healthcheck failed."
  write_status "failed" "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  exit 2
fi

MESSAGE="New image failed healthcheck and no :previous image was available for rollback"
echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] CRITICAL: No :previous image found for rollback."
write_status "failed" "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
exit 2
