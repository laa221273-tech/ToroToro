#!/usr/bin/env bash
set -Eeuo pipefail
source "$(dirname -- "${BASH_SOURCE[0]}")/backup-common.sh"

: "${BACKUP_TAG:?Set BACKUP_TAG to the environment name}"
restart_app=false

resume_app() {
    # Deployment runs the migrator as a one-shot container and removes it.
    compose up -d --no-deps --no-build --pull never --wait --wait-timeout 90 app
}

cleanup() {
    local status=$?
    trap - EXIT
    if "$restart_app"; then
        resume_app || status=1
    fi
    cleanup_snapshot || status=1
    if (( status != 0 )) && [[ -n ${BACKUP_HEALTHCHECK_URL:-} ]]; then
        curl --proto '=https' --fail --silent --show-error --max-time 20 --output /dev/null \
            "${BACKUP_HEALTHCHECK_URL%/}/fail" || true
    fi
    exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

prepare_snapshot
lock_environment
[[ -s .deploy/state ]] || fail 'The environment has no recorded deployed image'
IFS= read -r APP_IMAGE < .deploy/state
valid_image "$APP_IMAGE" || fail 'Invalid deployed image in .deploy/state'
export APP_IMAGE
app_container=$(compose ps --status running -q app)
[[ -n $app_container ]] || fail 'The application is not running'
app_status=$(docker inspect --format '{{.Config.Image}} {{.State.Health.Status}}' "$app_container")
[[ $app_status == "$APP_IMAGE healthy" ]] || fail 'The active application must match the verified deployment state'

printf '%s\n' "$APP_IMAGE" > "$snapshot_dir/image.txt"
restart_app=true
compose stop --timeout 30 app
database pg_dump --format=custom --no-owner --no-privileges > "$snapshot_dir/db.dump"
media tar -C /media-data -cf - . > "$snapshot_dir/media.tar"
resume_app
restart_app=false
flock -u 9
exec 9>&-

run_restic backup --tag "$BACKUP_TAG" --stdin-filename torotoro-backup.tar \
    --stdin-from-command -- tar -C "$snapshot_dir" -cf - db.dump media.tar image.txt

if [[ -n ${BACKUP_HEALTHCHECK_URL:-} ]]; then
    curl --proto '=https' --fail --silent --show-error --max-time 20 --retry 2 --output /dev/null \
        "$BACKUP_HEALTHCHECK_URL"
fi
