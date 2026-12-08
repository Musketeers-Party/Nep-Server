#!/bin/sh
set -eu

cd "$(dirname "$0")"

db_uri=${GOOSE_DBSTRING:-}
if [ -z "$db_uri" ] && [ -r db.pass ]; then
    db_uri=$(awk '/^postgres(ql)?:\/\// { sub(/\r$/, ""); print; exit }' db.pass)
fi
if [ -z "$db_uri" ]; then
    printf '%s\n' 'Set GOOSE_DBSTRING or put the PostgreSQL connection URI on its own line in db.pass.' >&2
    exit 1
fi

app_url=${SUPABASE_URL:-}
if [ -z "$app_url" ] && [ -r .env ]; then
    app_url=$(awk '/^[[:space:]]*(export[[:space:]]+)?SUPABASE_URL[[:space:]]*=/ {
        sub(/^[^=]*=[[:space:]]*/, ""); sub(/[[:space:]]+#.*$/, ""); sub(/[[:space:]]*$/, ""); print; exit
    }' .env | tr -d "\"'")
fi
app_ref=$(printf '%s\n' "$app_url" | sed -nE 's#^https://([a-z0-9]+)\.supabase\.co/?$#\1#p')
db_ref=$(printf '%s\n' "$db_uri" | sed -nE \
    -e 's#^postgres(ql)?://postgres\.([a-z0-9]+):[^@]+@([a-z0-9-]+\.)?pooler\.supabase\.com:5432/postgres(\?sslmode=(require|verify-full))?$#\2#p' \
    -e 's#^postgres(ql)?://postgres:[^@]+@db\.([a-z0-9]+)\.supabase\.co:5432/postgres(\?sslmode=(require|verify-full))?$#\2#p')
if [ -z "$db_ref" ] || [ "$db_ref" != "$app_ref" ]; then
    printf '%s\n' 'Migration skipped: use a direct or Session pooler URI for the configured SUPABASE_URL project.' >&2
    exit 1
fi

export PGSSLMODE=require PGCONNECT_TIMEOUT=10 GOOSE_DRIVER=postgres GOOSE_DBSTRING="$db_uri"
exec go run github.com/pressly/goose/v3/cmd/goose@v3.26.0 -dir migrations up
