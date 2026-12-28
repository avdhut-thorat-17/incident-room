#!/bin/sh
set -eu

# Idempotent HTTPS VM deployment script for Incident Room.
# Usage: DOMAIN=room.example.com ./scripts/deploy-vm.sh
#
# Required firewall ports on the VM:
#   80/tcp          HTTP (ACME challenge + HTTPS redirect)
#   443/tcp,udp     HTTPS (Caddy TLS / HTTP/3)
#   7881/tcp        LiveKit WebRTC TCP fallback
#   50000-50100/udp LiveKit WebRTC media

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
ENV_FILE="$ROOT_DIR/.env"
COMPOSE_FILE="$ROOT_DIR/deploy/docker-compose.prod.yml"

if [ ! -f "$ENV_FILE" ]; then
  echo "ERROR: missing $ENV_FILE — copy .env.example to .env and set production secrets + DOMAIN." >&2
  exit 1
fi

set -a
# shellcheck disable=SC1090
. "$ENV_FILE"
set +a

: "${DOMAIN:?DOMAIN must be set in .env or environment}"
: "${OPERATOR_KEY:?OPERATOR_KEY must be set in .env}"
: "${POSTGRES_PASSWORD:?POSTGRES_PASSWORD must be set in .env}"
: "${APP_DB_PASSWORD:?APP_DB_PASSWORD must be set in .env}"
: "${LIVEKIT_API_SECRET:?LIVEKIT_API_SECRET must be set in .env}"

echo "Building web frontend..."
(cd "$ROOT_DIR/web" && npm ci && npm run build)

echo "Starting production stack for https://$DOMAIN..."
docker compose -f "$COMPOSE_FILE" --env-file "$ENV_FILE" up -d --build --wait

echo "Running database migrations inside Postgres network..."
COMPOSE_NET="$(docker compose -f "$COMPOSE_FILE" --env-file "$ENV_FILE" ps -q postgres | xargs -r docker inspect -f '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{end}}')"
docker run --rm --network "$COMPOSE_NET" \
  -v "$ROOT_DIR/server:/src:ro" \
  -w /src \
  golang:1.26-alpine \
  sh -c "go run github.com/pressly/goose/v3/cmd/goose@v3.30.2 -dir migrations postgres \"postgres://${POSTGRES_USER:-incident_owner}:${POSTGRES_PASSWORD}@postgres:5432/${POSTGRES_DB:-incident_room}?sslmode=disable\" up"

echo "Done. Verify: https://$DOMAIN/healthz and https://$DOMAIN/readyz"
echo "Open firewall ports: 80/tcp, 443/tcp, 443/udp, 7881/tcp, 50000-50100/udp"
