#!/bin/sh
# Runs once, on the first start of an empty data directory (docker-entrypoint-initdb.d).
# Creates the two non-owner roles from spec db#access. Passwords come from secret
# files, never from the environment. Grants follow in 20-grants.sql, after the schema.
set -e
psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" \
  -v store_pw="$(cat /run/secrets/db_store_password)" \
  -v ro_pw="$(cat /run/secrets/db_companion_password)" <<'SQL'
CREATE ROLE store_rw     LOGIN PASSWORD :'store_pw';
CREATE ROLE companion_ro LOGIN PASSWORD :'ro_pw';
SQL
