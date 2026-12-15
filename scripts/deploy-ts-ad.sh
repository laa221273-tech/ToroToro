#!/usr/bin/env bash
set -euo pipefail

image=${1:-}
if [[ $# -ne 1 ||
      ! $image =~ ^ghcr\.io/[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)*/torotoro-ts-ad@sha256:[a-f0-9]{64}$ ]]; then
  echo 'Expected an immutable GHCR digest for torotoro-ts-ad.' >&2
  exit 2
fi

deploy() {
  TS_AD_IMAGE=$1 docker compose --env-file .env.ts-ad -f compose.ts-ad.yaml "${@:2}"
}

umask 077
exec 9>.deploy-ts-ad.lock
flock -w 120 9
previous=''
if [[ -f .deploy-ts-ad-image ]]; then
  IFS= read -r previous < .deploy-ts-ad-image
fi
if ! deploy "$image" pull postgres migrate ads; then
  exit 1
fi
if ! deploy "$image" up --detach --no-build --pull never --wait --wait-timeout 120; then
  if [[ -n $previous && $previous != "$image" ]]; then
    deploy "$previous" up --detach --no-build --pull never --wait --wait-timeout 120
  fi
  exit 1
fi
state=$(mktemp .deploy-ts-ad-image.XXXXXXXX)
trap 'rm -f -- "$state"' EXIT
printf '%s\n' "$image" > "$state"
mv -- "$state" .deploy-ts-ad-image
