#!/bin/sh
set -eu

ENV_FILE="${ENV_FILE:-.env}"
if [ -f "$ENV_FILE" ]; then
  set -a
  # shellcheck disable=SC1090
  . "./$ENV_FILE"
  set +a
fi

API_URL="${API_URL:-http://127.0.0.1:8080}"
WEB_URL="${WEB_URL:-http://localhost:5173}"
OP_KEY="${OPERATOR_KEY:?OPERATOR_KEY must be set in .env}"

echo "Creating seeded demo incident at ${API_URL}..."
CREATE_JSON=$(curl -sf -X POST "${API_URL}/api/v1/incidents" \
  -H "Authorization: Bearer ${OP_KEY}" \
  -H "Content-Type: application/json" \
  -c /tmp/ir_owner_cookie.txt \
  -d '{"title":"Warehouse A Fire (Demo)","kind":"fire","siteId":"site-industrial-a"}')

INCIDENT_ID=$(printf '%s' "$CREATE_JSON" | node -e "const d = JSON.parse(require('fs').readFileSync(0,'utf8')); console.log(d.incident.id);")
echo "Incident ID: ${INCIDENT_ID}"

for role in responder operator observer; do
  INV_JSON=$(curl -sf -X POST "${API_URL}/api/v1/incidents/${INCIDENT_ID}/invites" \
    -H "Content-Type: application/json" \
    -b /tmp/ir_owner_cookie.txt \
    -d "{\"role\":\"${role}\"}")
  URL=$(printf '%s' "$INV_JSON" | node -e "const d = JSON.parse(require('fs').readFileSync(0,'utf8')); console.log(d.invite.url);")
  echo "  ${role} invite: ${URL}"
  if [ "$role" = "responder" ]; then
    printf '%s' "$URL" > /tmp/ir_responder_invite.txt
  fi
done

echo ""
echo "Demo seeded successfully. Open the responder link in your browser (${WEB_URL})."
echo "Operator key is read from ${ENV_FILE} (never committed)."
