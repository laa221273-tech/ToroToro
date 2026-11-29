#!/usr/bin/env bash
set -euo pipefail

valid_image() {
  [[ $1 =~ ^ghcr\.io/[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)+@sha256:[a-f0-9]{64}$ ]]
}

if (( $# != 1 )) || { [[ $1 != --rollback && $1 != --status ]] && ! valid_image "$1"; }; then
  echo 'Usage: bash scripts/deploy.sh IMAGE@sha256:DIGEST | --rollback | --status' >&2
  exit 2
fi

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
umask 077
exec 9>.deploy.lock
flock --exclusive --timeout 300 9

state_file=.deploy/state
current_image=
previous_image=
if [[ -e $state_file ]]; then
  mapfile -t state < "$state_file"
  if (( ${#state[@]} != 2 )) || ! valid_image "${state[0]}" ||
     { [[ -n ${state[1]} ]] && ! valid_image "${state[1]}"; }; then
    echo 'Invalid deployment state. Inspect the deployment before retrying.' >&2
    exit 1
  fi
  current_image=${state[0]}
  previous_image=${state[1]}
fi

if [[ $1 == --status ]]; then
  printf 'current=%s\nprevious=%s\n' "$current_image" "$previous_image"
  exit 0
fi

compose() {
  docker compose --env-file .env -f compose.yaml -f compose.deploy.yaml "$@"
}

activate() {
  local image=$1 container details
  export APP_IMAGE=$image
  compose up -d --no-deps --no-build --pull never --wait --wait-timeout 90 app || return 1
  container=$(compose ps --quiet app) || return 1
  [[ -n $container ]] || return 1
  details=$(docker inspect --format '{{.Config.Image}} {{.State.Health.Status}}' "$container") || return 1
  [[ $details == "$image healthy" ]]
}

if [[ $1 == --rollback ]]; then
  if [[ -z $previous_image ]]; then
    echo 'There is no previous verified image to roll back to.' >&2
    exit 1
  fi
  target_image=$previous_image
  export APP_IMAGE=$target_image
  docker image inspect "$target_image" >/dev/null 2>&1 || compose pull app
else
  target_image=$1
  export APP_IMAGE=$target_image
  if [[ -z $current_image ]]; then
    existing_container=$(compose ps --quiet app)
    if [[ -n $existing_container ]]; then
      echo 'An existing application has no deployment state. Inspect it before deploying.' >&2
      exit 1
    fi
  fi
  compose pull app migrate
  compose up -d --no-build --wait --wait-timeout 90 postgres
  compose run --rm --no-deps migrate
fi

next_previous=$current_image
if [[ $target_image == "$current_image" ]]; then
  next_previous=$previous_image
fi
mkdir -p -- .deploy
pending_state=$(mktemp .deploy/state.XXXXXX)
switch_started=false
# Invoked by the EXIT trap.
# shellcheck disable=SC2329
finish() {
  local status=$?
  if [[ $switch_started == true && -e $pending_state ]]; then
    echo "Deployment failed for $target_image." >&2
    if [[ -n $current_image ]] && activate "$current_image"; then
      printf 'Restored verified image: %s\n' "$current_image" >&2
    elif [[ -z $current_image ]]; then
      APP_IMAGE=$target_image compose stop app || echo 'Failed to stop the unhealthy app.' >&2
    else
      echo 'Automatic rollback failed. Check the application, database, and retained images.' >&2
    fi
  fi
  rm -f -- "$pending_state" || status=1
  exit "$status"
}
trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
printf '%s\n%s\n' "$target_image" "$next_previous" > "$pending_state"

switch_started=true
if activate "$target_image" && mv -f -- "$pending_state" "$state_file"; then
  printf 'Verified running image: %s\n' "$target_image"
  exit 0
fi
exit 1
