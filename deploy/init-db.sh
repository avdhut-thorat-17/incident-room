#!/bin/sh
set -eu

# Creates the least-privilege application database role on initial volume creation.
# Runs as POSTGRES_USER (owner/superuser) via /docker-entrypoint-initdb.d.
APP_USER="${APP_DB_USER:-incident_app}"
APP_PASS="${APP_DB_PASSWORD:?APP_DB_PASSWORD must be set}"

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" \
  -v app_user="$APP_USER" \
  -v app_pass="$APP_PASS" <<'EOSQL'
SELECT format('CREATE ROLE %I LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT', :'app_user', :'app_pass')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'app_user')
\gexec
EOSQL
