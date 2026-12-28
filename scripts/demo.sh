#!/bin/sh
set -eu

ENV_FILE="${ENV_FILE:-.env}"
if [ ! -f "$ENV_FILE" ]; then
  cp .env.example "$ENV_FILE"
  echo "Created .env from .env.example — review secrets before any non-local use."
fi

set -a
# shellcheck disable=SC1090
. "./$ENV_FILE"
set +a

echo "[1/4] Starting infrastructure (PostGIS, LiveKit, Caddy)..."
make up
make migrate

echo "[2/4] Building API, simulator, and bots..."
make build

echo "[3/4] Starting API (:8080), simulator console (:8090), and web (:5173)..."
trap 'kill 0' INT TERM

./bin/api &
API_PID=$!

SCENARIO_PATH=sim/scenario/fire.yaml ./bin/sim &
(cd web && npm run dev) &

# Wait briefly for API /readyz before seeding.
i=0
until curl -sf http://127.0.0.1:8080/readyz >/dev/null 2>&1; do
  i=$((i + 1))
  if [ "$i" -ge 30 ]; then
    echo "API did not become ready in time." >&2
    exit 1
  fi
  sleep 1
done

echo "[4/4] Seeding incident and invite links..."
./scripts/seed.sh

RESPONDER_URL=$(cat /tmp/ir_responder_invite.txt)
if [ -n "$RESPONDER_URL" ]; then
  echo "Starting 4 simulated field crew bots (1 stationary, 1 silent)..."
  ./bin/bots -invite "$RESPONDER_URL" &
fi

echo ""
echo "Incident Room demo is running!"
echo "  Web UI:          http://localhost:5173"
echo "  API health:      http://localhost:8080/healthz"
echo "  API metrics:     http://localhost:8080/metrics"
echo "  Sim console:     http://localhost:8090"
echo "Press Ctrl-C to stop."
wait "$API_PID"
