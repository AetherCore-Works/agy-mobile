#!/usr/bin/env bash
set -euo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RPI_HOST="${RPI_HOST:-rpi}"
RPI_STACK_DIR="${RPI_STACK_DIR:-/opt/stacks/agy-gateway}"
PORT="${PORT:-8088}"
IMAGE_NAME="agy-gateway-agy-gateway"

MODE="deploy"
DETACH=0
RPI_BUILD=0
WITH_TTYD=0
SKIP_TESTS=0
DELAY_SEC=3

usage() {
  cat <<'EOF'
Usage: ./scripts/deploy-rpi.sh [options]

Options:
  --status       Show last deploy status/log, container state, and live /api/health on RPi.
  --detach       Launch detached swap on RPi and return immediately (safe from Mobile Gateway).
  --delay <sec>  Grace delay before container recreate on RPi (default: 3).
  --rpi-build    Compile Go inside Docker on RPi (Dockerfile) instead of host ARM64 cross-compile.
  --with-ttyd    Also rebuild and recreate agy-ttyd.
  --skip-tests   Skip local frontend build and Go tests.
  -h, --help     Show this help.
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --status)
      MODE="status"
      shift
      ;;
    --detach)
      DETACH=1
      shift
      ;;
    --delay)
      DELAY_SEC="${2:?missing --delay value}"
      shift 2
      ;;
    --rpi-build)
      RPI_BUILD=1
      shift
      ;;
    --with-ttyd)
      WITH_TTYD=1
      shift
      ;;
    --skip-tests)
      SKIP_TESTS=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

show_status() {
  echo "==> Checking ${RPI_HOST} (${RPI_STACK_DIR})..."
  ssh -o ConnectTimeout=5 "$RPI_HOST" "bash -s" -- "$RPI_STACK_DIR" "$PORT" <<'EOF'
set -euo pipefail
STACK_DIR="$1"
PORT="$2"
echo "--- Containers ---"
docker ps -a --filter 'name=^/(agy-gateway|agy-ttyd)$' --format 'table {{.Names}}\t{{.Status}}\t{{.Image}}'
echo ""
echo "--- Live /api/health ---"
if curl -sf --max-time 3 "http://127.0.0.1:${PORT}/api/health"; then
  echo ""
else
  echo "(unreachable on 127.0.0.1:${PORT})"
fi
echo ""
echo "--- Last deploy status (data/last-deploy.json) ---"
if [[ -f "${STACK_DIR}/data/last-deploy.json" ]]; then
  cat "${STACK_DIR}/data/last-deploy.json"
  echo ""
else
  echo "(no last-deploy.json yet)"
fi
echo "--- Last deploy log tail (data/last-deploy.log) ---"
if [[ -f "${STACK_DIR}/data/last-deploy.log" ]]; then
  tail -n 25 "${STACK_DIR}/data/last-deploy.log"
else
  echo "(no last-deploy.log yet)"
fi
EOF
}

if [[ "$MODE" == "status" ]]; then
  show_status
  exit 0
fi

GIT_REV="$(git -C "$REPO_DIR" rev-parse --short HEAD 2>/dev/null || echo unknown)"
DEPLOY_ID="$(date -u +%Y%m%dT%H%M%SZ)-${GIT_REV}"

echo "==> [0/4] Verifying SSH reachability to ${RPI_HOST}..."
ssh -o ConnectTimeout=5 "$RPI_HOST" true

if [[ "$SKIP_TESTS" -eq 0 ]]; then
  echo "==> [1/4] Building Svelte 5 frontend & testing Go backend..."
  (cd "$REPO_DIR/frontend" && npm run build)
  (cd "$REPO_DIR/backend-go" && go test ./...)
else
  echo "==> [1/4] Skipping frontend build & Go tests (--skip-tests)."
fi

USE_PREBUILT=0
if [[ "$RPI_BUILD" -eq 0 ]] && command -v go >/dev/null 2>&1; then
  echo "==> [1.5/4] Cross-compiling zero-CGO linux/arm64 binary locally..."
  mkdir -p "$REPO_DIR/.prebuilt"
  (
    cd "$REPO_DIR/backend-go"
    GOOS=linux GOARCH=arm64 CGO_ENABLED=0 \
      go build -ldflags="-s -w" -o "$REPO_DIR/.prebuilt/agy-gateway-linux-arm64" ./cmd/agy-gateway
  )
  USE_PREBUILT=1
else
  echo "==> [1.5/4] Will compile inside Docker on ${RPI_HOST} (--rpi-build or local go unavailable)."
fi

echo "==> [2/4] Syncing code to ${RPI_HOST}:${RPI_STACK_DIR} (preserving ssh/, data/, .env)..."
RSYNC_ARGS=(
  -az --delete
  --exclude='.git'
  --exclude='ssh'
  --exclude='ssh/**'
  --exclude='data'
  --exclude='data/**'
  --exclude='.env'
  --exclude='frontend/node_modules'
  --exclude='backend-go/.tmp'
  --exclude='app'
)
if [[ "$USE_PREBUILT" -eq 0 ]]; then
  RSYNC_ARGS+=(--exclude='.prebuilt' --exclude='.prebuilt/**')
fi
rsync "${RSYNC_ARGS[@]}" "$REPO_DIR/" "${RPI_HOST}:${RPI_STACK_DIR}/"

echo "==> [3/4] Phase A (zero downtime): tagging :previous and building new image on ${RPI_HOST}..."
ssh -o ConnectTimeout=10 "$RPI_HOST" "bash -s" -- "$RPI_STACK_DIR" "$IMAGE_NAME" "$USE_PREBUILT" "$WITH_TTYD" <<'EOF'
set -euo pipefail
STACK_DIR="$1"
IMAGE_NAME="$2"
USE_PREBUILT="$3"
WITH_TTYD="$4"

cd "$STACK_DIR"
chmod +x scripts/rpi-swap.sh scripts/deploy-rpi.sh 2>/dev/null || true

CUR_ID="$(docker images -q "${IMAGE_NAME}:latest" | head -n1 || true)"
if [[ -n "$CUR_ID" ]]; then
  docker tag "$CUR_ID" "${IMAGE_NAME}:previous"
  echo "Tagged current image ${CUR_ID} as ${IMAGE_NAME}:previous"
fi

if [[ "$USE_PREBUILT" -eq 1 ]]; then
  docker build -f Dockerfile.prebuilt -t "${IMAGE_NAME}:latest" .prebuilt
else
  docker compose build agy-gateway
fi

if [[ "$WITH_TTYD" -eq 1 ]]; then
  docker compose build agy-ttyd
fi
EOF

echo "==> [4/4] Phase B (detached atomic swap): scheduling rpi-swap.sh via systemd-run --user..."
SWAP_FLAGS=(--deploy-id "$DEPLOY_ID" --git-rev "$GIT_REV" --delay "$DELAY_SEC" --port "$PORT")
if [[ "$WITH_TTYD" -eq 1 ]]; then
  SWAP_FLAGS+=(--with-ttyd)
fi

ssh -o ConnectTimeout=10 "$RPI_HOST" "bash -s" -- "$RPI_STACK_DIR" "$DEPLOY_ID" "${SWAP_FLAGS[@]}" <<'EOF'
set -euo pipefail
STACK_DIR="$1"
DEPLOY_ID="$2"
shift 2

UNIT_NAME="agy-gateway-swap-${DEPLOY_ID}"
SYS_STATE="$(systemctl --user is-system-running 2>/dev/null || true)"
if command -v systemd-run >/dev/null 2>&1 && [[ "$SYS_STATE" == "running" || "$SYS_STATE" == "degraded" || "$SYS_STATE" == "starting" ]]; then
  systemd-run --user \
    --unit="$UNIT_NAME" \
    --working-directory="$STACK_DIR" \
    --collect \
    "${STACK_DIR}/scripts/rpi-swap.sh" "$@"
  echo "Dispatched detached systemd unit: ${UNIT_NAME}.service (systemd --user state=${SYS_STATE})"
else
  nohup setsid "${STACK_DIR}/scripts/rpi-swap.sh" "$@" </dev/null >/dev/null 2>&1 &
  echo "Dispatched detached setsid fallback (pid=$!, systemd --user state=${SYS_STATE:-unavailable})"
fi
EOF

if [[ "$DETACH" -eq 1 ]]; then
  echo ""
  echo "==> Detached swap launched (deploy_id=${DEPLOY_ID})."
  echo "    The swap runs independently on ${RPI_HOST} and auto-rolls back if unhealthy."
  echo "    Check result with: ./scripts/deploy-rpi.sh --status"
  exit 0
fi

echo "==> Waiting for detached swap deploy_id=${DEPLOY_ID} to report status..."
sleep $((DELAY_SEC + 2))

FINAL_STATE=""
STATUS_JSON=""
for _ in $(seq 1 20); do
  STATUS_JSON="$(ssh -o ConnectTimeout=5 "$RPI_HOST" "cat ${RPI_STACK_DIR}/data/last-deploy.json 2>/dev/null || true" || true)"
  if [[ "$STATUS_JSON" == *"\"deploy_id\": \"${DEPLOY_ID}\""* ]]; then
    if [[ "$STATUS_JSON" == *'"state": "healthy"'* ]]; then
      FINAL_STATE="healthy"
      break
    elif [[ "$STATUS_JSON" == *'"state": "rolled_back"'* ]]; then
      FINAL_STATE="rolled_back"
      break
    elif [[ "$STATUS_JSON" == *'"state": "failed"'* ]]; then
      FINAL_STATE="failed"
      break
    fi
  fi
  sleep 2
done

if [[ "$FINAL_STATE" == "healthy" ]]; then
  echo ""
  echo "$STATUS_JSON"
  echo "==> Deploy ${DEPLOY_ID} completed safely and passed healthcheck!"
  exit 0
fi

echo ""
echo "==> Deploy ${DEPLOY_ID} did not finish healthy (state=${FINAL_STATE:-timeout})."
show_status
if [[ "$FINAL_STATE" == "rolled_back" ]]; then
  exit 1
fi
exit 2
