#!/bin/sh
# One-shot: create the schema and load the demo data (only if the DB is empty).
set -e
if psql "$DATABASE_URL" -tAc "select to_regclass('public.underlyings')" | grep -q underlyings; then
  echo "Schema already exists - skipping migrations and demo load."
  exit 0
fi
for f in /app/migrations/*.up.sql; do
  echo "Applying $f"
  psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -q -f "$f"
done
/app/bin/backfill import /app/testdata/demo
/app/bin/metrics recompute
echo "Demo data loaded."
