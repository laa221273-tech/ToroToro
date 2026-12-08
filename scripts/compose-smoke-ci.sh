#!/usr/bin/env bash
set -euo pipefail

if [[ ${GITHUB_ACTIONS:-} != true || ! ${GITHUB_RUN_ID:-} =~ ^[0-9]+$ ||
      ! ${GITHUB_RUN_ATTEMPT:-} =~ ^[0-9]+$ || ! ${GITHUB_SHA:-} =~ ^[a-f0-9]{40}$ ]]; then
  echo 'The Compose smoke check needs an isolated GitHub Actions runner.' >&2
  exit 2
fi

export COMPOSE_PROJECT_NAME="torotoro-ci-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT"
export APP_PORT=18080 POSTGRES_DB=torotoro POSTGRES_USER=torotoro
export ORDER_DELIVERY_FEE_KOPECKS=15000
POSTGRES_PASSWORD=$(openssl rand -hex 24)
export POSTGRES_PASSWORD
base_url="http://127.0.0.1:$APP_PORT"

compose() {
  docker compose --project-name "$COMPOSE_PROJECT_NAME" -f compose.yaml "$@"
}

wait_http() {
  local expected=$1 path=$2 status attempt
  for ((attempt=0; attempt<30; attempt++)); do
    status=$(curl -sS --max-time 3 -o /dev/null -w '%{http_code}' "$base_url$path" 2>/dev/null) || status=
    if [[ $status == "$expected" ]]; then
      return 0
    fi
    sleep 1
  done
  printf 'Expected HTTP %s at %s, last result was %s\n' "$expected" "$path" "${status:-unreachable}" >&2
  return 1
}

psql() {
  compose exec -T postgres psql -XAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" "$@"
}

cleanup() {
  local status=$?
  if (( status != 0 )); then
    compose ps -a || true
    compose logs --tail 100 || true
  fi
  compose down --volumes --remove-orphans || status=1
  exit "$status"
}

existing_containers=$(compose ps --all --quiet)
existing_volumes=$(docker volume ls --quiet --filter "label=com.docker.compose.project=$COMPOSE_PROJECT_NAME")
if [[ -n $existing_containers || -n $existing_volumes ]]; then
  echo 'The CI Compose project unexpectedly contains existing data.' >&2
  exit 1
fi
trap cleanup EXIT
docker image tag "torotoro-ci:$GITHUB_SHA" torotoro:local
compose up -d --no-build --wait --wait-timeout 120
wait_http 200 /
wait_http 200 /admin/
wait_http 200 /api/v1/health/live
wait_http 200 /api/v1/health/ready

psql <<'SQL'
WITH category AS (
  INSERT INTO menu_categories (name, published) VALUES ('Тестовое меню CI', true) RETURNING id
)
INSERT INTO menu_items (category_id, name, composition, price_kopecks, published, available)
SELECT id, 'Ролл для проверки заказа', 'Рис и рыба', 12500, true, true FROM category;
SQL

e2e_password=$(openssl rand -hex 20)
printf '%s\n' "$e2e_password" | compose exec -T app /app/admin-account ci-order-admin
TOROTORO_E2E_URL="$base_url" TOROTORO_E2E_ADMIN_USER=ci-order-admin TOROTORO_E2E_ADMIN_PASSWORD="$e2e_password" \
  pnpm --dir web test:e2e
unset e2e_password

compose stop postgres
wait_http 503 /api/v1/health/ready
wait_http 200 /api/v1/health/live
compose up -d --no-build --wait --wait-timeout 120 postgres
wait_http 200 /api/v1/health/ready

psql -c "CREATE TABLE foundation_ci_marker (value text NOT NULL); INSERT INTO foundation_ci_marker VALUES ('ready');"
# Resolve MEDIA_DIR inside the container.
# shellcheck disable=SC2016
compose exec -T app sh -c 'printf ready > "$MEDIA_DIR/ci-marker.txt"'
compose down
compose up -d --no-build --wait --wait-timeout 120
wait_http 200 /api/v1/health/ready
[[ $(psql -c 'SELECT value FROM foundation_ci_marker;') == ready ]]
[[ $(curl -fsS "$base_url/media/ci-marker.txt") == ready ]]
