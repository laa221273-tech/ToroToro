#!/usr/bin/env bash
set -euo pipefail

: "${DEPLOY_IMAGE:?DEPLOY_IMAGE is required}"
: "${SSH_HOST:?SSH_HOST is required}"
: "${SSH_USER:?SSH_USER is required}"
: "${SSH_PRIVATE_KEY:?SSH_PRIVATE_KEY is required}"
: "${SSH_KNOWN_HOSTS:?SSH_KNOWN_HOSTS is required}"

deploy_path=${DEPLOY_PATH:-/srv/torotoro}
deploy_script=${DEPLOY_SCRIPT:-deploy.sh}
port=${SSH_PORT:-22}
if [[ ! $deploy_path =~ ^(/[a-zA-Z0-9_.-]+)+$ ||
      ! $SSH_HOST =~ ^[a-zA-Z0-9:.][a-zA-Z0-9.:-]*$ ||
      ! $SSH_USER =~ ^[a-zA-Z_][a-zA-Z0-9_-]*$ ||
      ! $port =~ ^[0-9]{1,5}$ ]] || (( 10#$port < 1 || 10#$port > 65535 )); then
  echo 'Invalid SSH host, user, port, or absolute deploy path.' >&2
  exit 2
fi
if [[ $deploy_script != deploy.sh && $deploy_script != deploy-ts-ad.sh ]]; then
  echo 'Invalid deployment script name.' >&2
  exit 2
fi
if [[ ! $DEPLOY_IMAGE =~ ^ghcr\.io/[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)+@sha256:[a-f0-9]{64}$ ]]; then
  echo 'Expected the full immutable GHCR image reference.' >&2
  exit 2
fi

umask 077
ssh_dir=$(mktemp -d)
trap 'rm -f -- "$ssh_dir/id" "$ssh_dir/known_hosts"; rmdir -- "$ssh_dir"' EXIT
printf '%s\n' "$SSH_PRIVATE_KEY" > "$ssh_dir/id"
printf '%s\n' "$SSH_KNOWN_HOSTS" > "$ssh_dir/known_hosts"
unset SSH_PRIVATE_KEY SSH_KNOWN_HOSTS

ssh -T -F /dev/null -p "$port" -i "$ssh_dir/id" \
  -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes \
  -o "UserKnownHostsFile=$ssh_dir/known_hosts" -o GlobalKnownHostsFile=/dev/null \
  -o ConnectTimeout=15 -o ServerAliveInterval=15 -o ServerAliveCountMax=3 \
  -l "$SSH_USER" "$SSH_HOST" \
  "cd '$deploy_path' && bash scripts/$deploy_script '$DEPLOY_IMAGE'"
