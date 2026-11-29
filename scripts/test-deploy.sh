#!/usr/bin/env bash
set -euo pipefail

deploy_script=$(dirname -- "${BASH_SOURCE[0]}")/deploy.sh
scratch=$(mktemp -d)
mkdir -- "$scratch/scripts"
cp -- "$deploy_script" "$scratch/scripts/deploy.sh"
unset MOCK_MIGRATION_FAILURE MOCK_UNHEALTHY_IMAGE
export MOCK_RUNNING_IMAGE="$scratch/running-image"
printf '\n' > "$MOCK_RUNNING_IMAGE"
trap 'rm -f -- "$MOCK_RUNNING_IMAGE" "$scratch/scripts/deploy.sh" "$scratch/.deploy/state" "$scratch/.deploy.lock"; if [[ -d $scratch/.deploy ]]; then rmdir -- "$scratch/.deploy"; fi; rmdir -- "$scratch/scripts" "$scratch"' EXIT

# Double for the Docker command. The deploy script still acquires its normal lock.
docker() {
  local running
  case $1 in
    compose)
      shift 7
      case "$1 ${*: -1}" in
        'ps app')
          read -r running < "$MOCK_RUNNING_IMAGE"
          if [[ -n $running ]]; then echo mock-app; fi
          ;;
        'up app')
          printf '%s\n' "$APP_IMAGE" > "$MOCK_RUNNING_IMAGE"
          [[ $APP_IMAGE != "${MOCK_UNHEALTHY_IMAGE:-}" ]]
          ;;
        'run migrate') [[ $APP_IMAGE != "${MOCK_MIGRATION_FAILURE:-}" ]] ;;
        'pull migrate'|'pull app'|'up postgres') ;;
        'stop app') printf '\n' > "$MOCK_RUNNING_IMAGE" ;;
        *) return 2 ;;
      esac
      ;;
    image) [[ $2 == inspect ]] ;;
    inspect)
      read -r running < "$MOCK_RUNNING_IMAGE"
      printf '%s healthy\n' "$running"
      ;;
    *) return 2 ;;
  esac
}
export -f docker

deploy() { bash "$scratch/scripts/deploy.sh" "$1"; }
state_is() {
  local status running
  status=$(deploy --status)
  read -r running < "$MOCK_RUNNING_IMAGE"
  [[ $status == "current=$1"$'\n'"previous=$2" && $running == "$1" ]]
}
expect_failure() {
  if deploy "$1"; then
    printf 'Unexpected deployment success for %s\n' "$1" >&2
    exit 1
  fi
}

prefix=ghcr.io/test/torotoro@sha256:
first_image=$prefix$(printf '%064d' 1)
second_image=$prefix$(printf '%064d' 2)
bad_image=$prefix$(printf '%064d' 3)

export MOCK_UNHEALTHY_IMAGE=$bad_image
expect_failure "$bad_image"
state_is '' ''
deploy "$first_image"
state_is "$first_image" ''

export MOCK_MIGRATION_FAILURE=$second_image
expect_failure "$second_image"
state_is "$first_image" ''
unset MOCK_MIGRATION_FAILURE

deploy "$second_image"
state_is "$second_image" "$first_image"
expect_failure "$bad_image"
state_is "$second_image" "$first_image"

deploy --rollback
deploy "$first_image"
state_is "$first_image" "$second_image"
expect_failure ghcr.io/test/torotoro:latest
state_is "$first_image" "$second_image"
