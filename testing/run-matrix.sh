#!/bin/sh
set -eu

# Runs the FULL Playwright suite against healthy + each planted bug (b01..b08).
# Rule §0.4: BUG is passed ONLY to bin/api, NEVER to the testing process.

ROOT_DIR="$(pwd)"
OUT_DIR="${ROOT_DIR}/testing/reports"
mkdir -p "$OUT_DIR"
SUMMARY="${OUT_DIR}/matrix.md"

cat > "$SUMMARY" <<'EOF'
# Live Bug Matrix Results

Each row runs the **entire** Playwright suite against `bin/api` with only `BUG` changed.
The testing process never reads `BUG` or `/api/v1/client-flags` (Rule §0.4).

| Mode | Verdict | Failed Tests | Duration |
|---|---|---|---|
EOF

run_one() {
  MODE="$1"
  BUG_VAL="$2"
  echo ""
  echo "=== Running suite for mode: ${MODE} ==="

  if curl -sf http://127.0.0.1:8080/readyz >/dev/null 2>&1; then
    echo "ERROR: port 8080 already has a server responding to /readyz before launching ${MODE}" >&2
    exit 1
  fi

  sh -c 'set -a && . ./.env && set +a && export SIM_URL=http://127.0.0.1:8091 && export INGEST_WS_URL=ws://127.0.0.1:8080/api/v1/ingest && export ALLOWED_ORIGINS=http://localhost:5173,http://127.0.0.1:5173,http://localhost:8088,http://localhost:8080 && export BUG="'"$BUG_VAL"'" && exec ./bin/api' >/tmp/ir_matrix_api.log 2>&1 &
  API_PID=$!

  i=0
  until curl -sf http://127.0.0.1:8080/readyz >/dev/null 2>&1; do
    if ! kill -0 "$API_PID" 2>/dev/null; then
      echo "| ${MODE} | INCONCLUSIVE | API exited early (port busy?) | - |" >> "$SUMMARY"
      return
    fi
    i=$((i + 1))
    if [ "$i" -ge 30 ]; then
      kill "$API_PID" 2>/dev/null || true
      echo "| ${MODE} | INCONCLUSIVE | API failed to start | - |" >> "$SUMMARY"
      return
    fi
    sleep 1
  done

  START_TS=$(date +%s)
  LOG_FILE="${OUT_DIR}/matrix-${MODE}.log"
  set +e
  sh -c 'set -a && . ./.env && set +a && unset BUG && cd testing && APP_URL=http://localhost:5173 API_URL=http://localhost:8080 KIT_URL=http://localhost:4000 npx playwright test --retries=0' >"$LOG_FILE" 2>&1
  EXIT_CODE=$?
  set -e
  END_TS=$(date +%s)
  DUR="$((END_TS - START_TS))s"

  kill "$API_PID" 2>/dev/null || true
  wait "$API_PID" 2>/dev/null || true

  if [ "$EXIT_CODE" -eq 0 ]; then
    VERDICT="HEALTHY"
    FAILED="none"
  else
    VERDICT="CAUGHT (UNHEALTHY)"
    FAILED=$(grep -E '^[[:space:]]+[0-9]+\) ' "$LOG_FILE" | sed 's/^[[:space:]]*//' | tr '\n' '; ' | sed 's/|/\\|/g' | cut -c1-160)
    [ -z "$FAILED" ] && FAILED="see ${LOG_FILE}"
  fi

  echo "  -> ${MODE}: ${VERDICT} (${DUR}) ${FAILED}"
  echo "| ${MODE} | ${VERDICT} | ${FAILED} | ${DUR} |" >> "$SUMMARY"
}

if [ "$#" -gt 0 ]; then
  for arg in "$@"; do
    if [ "$arg" = "healthy" ]; then
      run_one "healthy" ""
    else
      run_one "$arg" "$arg"
    fi
  done
else
  run_one "healthy" ""
  for bug in b01 b02 b03 b04 b05 b06 b07 b08; do
    run_one "$bug" "$bug"
  done
fi

echo ""
echo "Matrix saved to ${SUMMARY}"
cat "$SUMMARY"
