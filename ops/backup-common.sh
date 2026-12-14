#!/usr/bin/env bash

project_root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P) || exit
cd -- "$project_root" || exit

fail() {
    printf '%s\n' "$*" >&2
    exit 1
}

compose() {
    docker compose --env-file .env -f compose.yaml -f compose.deploy.yaml -f ops/compose.tools.yaml "$@"
}

database() {
    local command=$1
    shift
    # The inner shell reads the database settings from the postgres container.
    # shellcheck disable=SC2016
    compose exec -T postgres sh -ec '
        command=$1
        shift
        export PGPASSWORD="$POSTGRES_PASSWORD"
        exec "$command" --host=127.0.0.1 --username="$POSTGRES_USER" --dbname="$POSTGRES_DB" "$@"
    ' torotoro "$command" "$@"
}

media() {
    compose run --rm --no-deps -T media-tools "$@"
}

run_restic() {
    local options=()
    if [[ -n ${BACKUP_S3_BUCKET_LOOKUP:-} ]]; then
        options+=(-o "s3.bucket-lookup=$BACKUP_S3_BUCKET_LOOKUP")
    fi
    restic "${options[@]}" "$@"
}

valid_image() {
    [[ $1 =~ ^ghcr\.io/[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)+@sha256:[a-f0-9]{64}$ ]]
}

prepare_snapshot() {
    : "${RESTIC_REPOSITORY:?Set RESTIC_REPOSITORY to the off-host backup repository}"
    umask 077
    snapshot_dir=$(mktemp -d "${BACKUP_SCRATCH_DIR:-/var/tmp}/torotoro.XXXXXXXX")
}

cleanup_snapshot() {
    if [[ -n ${snapshot_dir:-} ]]; then
        rm -f -- "$snapshot_dir/db.dump" "$snapshot_dir/media.tar" \
            "$snapshot_dir/image.txt" "$snapshot_dir/bundle.tar"
        rmdir -- "$snapshot_dir"
    fi
}

lock_environment() {
    exec 9>>.deploy.lock
    flock -w 120 9 || fail 'Timed out waiting for the environment deployment lock'
}
