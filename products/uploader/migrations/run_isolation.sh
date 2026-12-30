#!/bin/sh
# Runs every isolation_test.d/*.sql, in name order, as the APP role.
#
#   migrations/run_isolation.sh "postgres://uploader_test_app:app@localhost/uploader_test"
#
# Each lane adds one file named after its migration (0006_folders.sql, ...).
# A file must clean up after itself so the whole directory can run twice.
set -eu
dsn="${1:?usage: run_isolation.sh <app-role dsn>}"
dir="$(cd "$(dirname "$0")" && pwd)/isolation_test.d"
for f in "$dir"/*.sql; do
	echo "== $(basename "$f")"
	psql "$dsn" -v ON_ERROR_STOP=1 -q -f "$f"
done
