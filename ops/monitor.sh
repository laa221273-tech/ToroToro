#!/usr/bin/env bash
set -euo pipefail

: "${TOROTORO_DOMAIN:?Set TOROTORO_DOMAIN to the site DNS name}"
: "${READY_HEALTHCHECK_URL:?Set READY_HEALTHCHECK_URL}"
: "${DISK_HEALTHCHECK_URL:?Set DISK_HEALTHCHECK_URL}"
: "${ERROR_HEALTHCHECK_URL:?Set ERROR_HEALTHCHECK_URL}"
port=${TOROTORO_APP_PORT:-8080}
disk_limit=${DISK_LIMIT_PERCENT:-85}
error_limit=${ERROR_LIMIT_COUNT:-5}
[[ $disk_limit =~ ^[1-9][0-9]?$ && $error_limit =~ ^[1-9][0-9]{0,5}$ ]] || {
    printf 'Invalid disk or HTTP error threshold\n' >&2
    exit 1
}
status=0

report() {
    local url=${1%/} result=$2 message=$3
    printf '%s\n' "$message"
    if [[ $result == fail ]]; then
        url+='/fail'
        status=1
    fi
    curl --proto '=https' --fail --silent --show-error --max-time 10 --retry 1 \
        --data-binary "$message" --output /dev/null "$url" || status=1
}

if curl --fail --silent --max-time 5 --output /dev/null "http://127.0.0.1:$port/api/v1/health/ready"; then
    report "$READY_HEALTHCHECK_URL" ok 'API reports ready'
else
    report "$READY_HEALTHCHECK_URL" fail 'API readiness check failed'
fi

if docker_root=$(docker info --format '{{.DockerRootDir}}') &&
    disk_report=$(df -P -- . "$docker_root" "${BACKUP_SCRATCH_DIR:-/var/tmp}" | awk -v limit="$disk_limit" '
        NR > 1 && ($5+0) >= limit { print $6 " " $5 }'); then
    if [[ -z $disk_report ]]; then
        report "$DISK_HEALTHCHECK_URL" ok "Disk usage is below $disk_limit%"
    else
        report "$DISK_HEALTHCHECK_URL" fail "Disk usage is at or above $disk_limit%: $disk_report"
    fi
else
    report "$DISK_HEALTHCHECK_URL" fail 'Could not read filesystem usage'
fi

if systemctl is-active --quiet caddy &&
    errors=$(journalctl --unit caddy --since '5 minutes ago' --output cat --no-pager |
    jq -Rn --arg domain "$TOROTORO_DOMAIN" '[inputs | fromjson? | select(
        ((.logger // "") | startswith("http.log.access")) and
        ((.request.host // "") == $domain) and
        ((.status // 0) >= 500 and (.status // 0) < 600)
    )] | length'); then
    if (( errors >= error_limit )); then
        report "$ERROR_HEALTHCHECK_URL" fail "$errors HTTP 5xx responses in the last 5 minutes"
    else
        report "$ERROR_HEALTHCHECK_URL" ok "$errors HTTP 5xx responses in the last 5 minutes"
    fi
else
    report "$ERROR_HEALTHCHECK_URL" fail 'Caddy is inactive or its proxy logs could not be read'
fi

exit "$status"
