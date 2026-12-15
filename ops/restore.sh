#!/usr/bin/env bash
set -Eeuo pipefail
source "$(dirname -- "${BASH_SOURCE[0]}")/backup-common.sh"

[[ $# -eq 2 && $1 == --empty-target && $2 =~ ^[a-f0-9]{8,64}$ ]] || \
    fail 'Usage: bash ops/restore.sh --empty-target <restic-snapshot-id>'
snapshot_id=$2
trap cleanup_snapshot EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
prepare_snapshot

run_restic dump "$snapshot_id" /torotoro-backup.tar > "$snapshot_dir/bundle.tar"
for file in db.dump media.tar image.txt; do
    tar -xOf "$snapshot_dir/bundle.tar" "$file" > "$snapshot_dir/$file"
done
IFS= read -r APP_IMAGE < "$snapshot_dir/image.txt"
valid_image "$APP_IMAGE" || fail 'Invalid image reference in backup metadata'
export APP_IMAGE

lock_environment
[[ ! -e .deploy/state ]] || fail 'Restore requires a fresh environment without deployment state'
app_container=$(compose ps --all -q app)
[[ -z $app_container ]] || fail 'Restore requires a fresh environment without an application container'
compose up -d --wait --wait-timeout 120 postgres

is_empty=$(database psql -X -A -t -v ON_ERROR_STOP=1 -c "
    SELECT NOT EXISTS (
        SELECT FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE n.nspname NOT IN ('pg_catalog', 'information_schema')
          AND n.nspname NOT LIKE 'pg_toast%'
          AND n.nspname NOT LIKE 'pg_temp_%'
    ) AND NOT EXISTS (
        SELECT FROM pg_namespace
        WHERE nspname NOT IN ('public', 'pg_catalog', 'information_schema')
          AND nspname NOT LIKE 'pg_toast%'
          AND nspname NOT LIKE 'pg_temp_%'
    )")
[[ $is_empty == t ]] || fail 'Restore requires an empty database'

# The media path is inside the one-shot container.
# shellcheck disable=SC2016
media sh -ec 'files=$(find /media-data -mindepth 1 -print -quit); test -z "$files"' || fail 'Restore requires an empty media volume'
media sh -ec 'tar -C /media-data -xf - && chown -R 10001:10001 /media-data' < "$snapshot_dir/media.tar"
database pg_restore --single-transaction --exit-on-error --no-owner --no-privileges < "$snapshot_dir/db.dump"

printf 'Restored snapshot %s. Start and verify the recorded image with:\n' "$snapshot_id"
printf "  bash scripts/deploy.sh '%s'\n" "$APP_IMAGE"
