#!/bin/sh
set -eu

TOXIPROXY_URL="${TOXIPROXY_URL:-http://127.0.0.1:8474}"
PROXY="${PROXY:-incident_api}"
MODE="${1:-help}"

clear_toxics() {
  for name in latency_down bandwidth_down stall_down reset_down; do
    curl -sf -X DELETE "${TOXIPROXY_URL}/proxies/${PROXY}/toxics/${name}" >/dev/null 2>&1 || true
  done
}

case "$MODE" in
  latency)
    clear_toxics
    curl -sf -X POST "${TOXIPROXY_URL}/proxies/${PROXY}/toxics" \
      -H 'Content-Type: application/json' \
      -d '{"name":"latency_down","type":"latency","stream":"downstream","toxicity":1.0,"attributes":{"latency":1800,"jitter":200}}'
    echo "\nApplied latency toxic (1800ms +/- 200ms) -> triggers low-bandwidth mode (>1.5s RTT)."
    ;;
  bandwidth)
    clear_toxics
    curl -sf -X POST "${TOXIPROXY_URL}/proxies/${PROXY}/toxics" \
      -H 'Content-Type: application/json' \
      -d '{"name":"bandwidth_down","type":"bandwidth","stream":"downstream","toxicity":1.0,"attributes":{"rate":50}}'
    echo "\nApplied bandwidth toxic (50 KB/s)."
    ;;
  stall)
    clear_toxics
    curl -sf -X POST "${TOXIPROXY_URL}/proxies/${PROXY}/toxics" \
      -H 'Content-Type: application/json' \
      -d '{"name":"stall_down","type":"timeout","stream":"downstream","toxicity":1.0,"attributes":{"timeout":15000}}'
    echo "\nApplied stall toxic (15s timeout) -> triggers client disconnected banner (10s) and server idle close (12s)."
    ;;
  reset)
    clear_toxics
    curl -sf -X POST "${TOXIPROXY_URL}/proxies/${PROXY}/toxics" \
      -H 'Content-Type: application/json' \
      -d '{"name":"reset_down","type":"reset_peer","stream":"downstream","toxicity":1.0,"attributes":{"timeout":500}}'
    echo "\nApplied reset_peer toxic (500ms) -> triggers abrupt TCP reset and WebSocket resume."
    ;;
  clear)
    clear_toxics
    echo "Cleared all toxics on ${PROXY}."
    ;;
  *)
    echo "Usage: $0 {latency|bandwidth|stall|reset|clear}"
    exit 1
    ;;
esac
