# Приёмка выпуска и восстановления

Проведите учение на отдельном staging с тестовыми данными. Подготовьте внешнее хранилище копий, приёмник оповещений, отдельный пакет GHCR для тестового образа и чистое окружение для восстановления. [Настройка сервера](README.md)

## Сигнал при остановке сервиса

1. Выполните команды [запуска и настройки мониторинга](README.md#tls-и-мониторинг) на staging. Зафиксируйте рабочий HTTPS и ответ `200` от готовности через публичный DNS.
2. На staging, под пользователем выкладки, прочтите текущий digest и остановите приложение:

   ```bash
   cd /srv/torotoro
   IFS= read -r APP_IMAGE < .deploy/state
   export APP_IMAGE
   docker compose -f compose.yaml -f compose.deploy.yaml stop app
   ```

3. Вызовите `sudo systemctl start torotoro-monitor.service` или дождитесь таймера. Проверьте ненулевой результат локальной проверки, получение оповещения ответственным и ошибку внешней HTTPS-пробы. Запишите время остановки и время получения сигнала.
4. Выполните `docker compose -f compose.yaml -f compose.deploy.yaml up -d --no-deps --no-build --pull never --wait --wait-timeout 90 app` и дождитесь публичного `200`. Сохраните подтверждение восстановления внешней пробы и сигнала.

## Автоматический откат

1. На staging убедитесь, что текущий digest здоров. Добавьте контрольную запись и привязанный к ней файл. Команды ниже используют те же `APP_IMAGE` и `.env`, что и выкладка:

   ```bash
   cd /srv/torotoro
   IFS= read -r APP_IMAGE < .deploy/state
   export APP_IMAGE
   docker compose -f compose.yaml -f compose.deploy.yaml exec -T postgres sh -ec \
     'psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <<'SQL'
   INSERT INTO foundation_media (id, path) VALUES ('recovery-drill', 'recovery-drill.svg')
   ON CONFLICT (id) DO UPDATE SET path = EXCLUDED.path;
   SQL
   docker compose -f compose.yaml -f compose.deploy.yaml -f ops/compose.tools.yaml run \
     --rm --no-deps -T media-tools sh -ec '
       cat > /media-data/recovery-drill.svg
       chown 10001:10001 /media-data/recovery-drill.svg
       chmod 0644 /media-data/recovery-drill.svg
     ' <<'SVG'
   <svg xmlns="http://www.w3.org/2000/svg" width="12" height="12"><rect width="12" height="12" fill="green"/></svg>
   SVG
   curl -fsS -o /tmp/torotoro-recovery-drill.svg https://staging.example.com/media/recovery-drill.svg
   sha256sum /tmp/torotoro-recovery-drill.svg
   ```

2. Подготовьте из рабочего digest ошибочный образ для тестового пакета. Этот образ запускает `sleep` вместо процесса API, сохраняя совместимый мигратор. Выполняйте команды из checkout с доступом на запись в тестовый пакет и замените значения `BASE_IMAGE`, `DRILL_REPOSITORY` и платформу значениями для staging:

   ```bash
   BASE_IMAGE='ghcr.io/owner/torotoro@sha256:<staging-digest>'
   DRILL_REPOSITORY='ghcr.io/owner/torotoro-staging-drill'
   metadata=$(mktemp)
   docker buildx build --platform linux/amd64 --push --metadata-file "$metadata" \
     --build-arg "BASE_IMAGE=$BASE_IMAGE" -t "$DRILL_REPOSITORY:drill-$(date -u +%Y%m%d%H%M%S)" \
     -f ops/drill/Dockerfile ops/drill
   DRILL_DIGEST=$(jq -er '."containerimage.digest"' "$metadata")
   printf '%s@%s\n' "$DRILL_REPOSITORY" "$DRILL_DIGEST"
   ```

3. На staging под пользователем выкладки выполните `bash scripts/deploy.sh '<отдельный-тестовый-образ@sha256:digest>'`. Сценарий должен вернуть ненулевой код и восстановить прежний digest после провала готовности. Зафиксируйте вывод, `bash scripts/deploy.sh --status`, digest работающего контейнера через [docker inspect](README.md#миграции-выпуск-и-откат), публичный `200` и контрольную сумму файла.
4. Проверьте сохранение строки:

   ```bash
   docker compose -f compose.yaml -f compose.deploy.yaml exec -T postgres sh -ec \
     'psql -X -v ON_ERROR_STOP=1 -At -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <<'SQL'
   SELECT id, path FROM foundation_media WHERE id = 'recovery-drill';
   SQL
   ```

   Ожидаемая строка `recovery-drill|recovery-drill.svg`. Сумма медиафайла совпадает с зафиксированной до выкладки.

## Восстановление на пустых томах

1. На staging выполните `sudo systemctl start torotoro-backup.service`. Зафиксируйте успешную отправку, UTC-время и ID внешнего снимка, в котором присутствует контрольная запись.
2. На чистом окружении выполните [процедуру восстановления](README.md#восстановление) с этим ID и запустите зафиксированный в снимке образ. Зафиксируйте digest работающего контейнера.
3. Проверьте `200` готовности, затем тем же SQL-запросом сравните `id` и `path`, а по HTTP выполните `curl` к `/media/recovery-drill.svg` и сравните SHA-256 с зафиксированной на staging. Для HTTP используйте адрес чистого окружения.
4. Запишите время окончания и длительность восстановления. Добавьте выводы команд к записи учения, перед публикацией уберите секреты и идентификаторы доступа к хранилищу.

## Локальная проверка 28 ноября 2026 года

- На Go и PostgreSQL 17.12 проверены первый запуск миграций, повторное применение и сохранение контрольной строки и медиа после перезапуска. При остановке PostgreSQL readiness вернул `503`, liveness остался `200`. После запуска БД readiness снова вернул `200`.
- Сценарий выкладки проверен с подставным Docker. Сбой миграции остановил переключение, а сбой готовности инициировал возврат предыдущего digest.
- Проверены конфигурация Caddy, обработка сигналов мониторинга с подставным получателем и совпадение SHA-256 файлов при записи и извлечении тестового архива из локального репозитория restic.

## Проверка выпуска 4 декабря 2026 года

Коммит `01635d84a22a2a4ce1de0c1a333fd080a468b923` прошёл [выкладку в staging](https://github.com/laa221273-tech/ToroToro/actions/runs/46241909859/attempts/2) и был продвинут тем же образом в [production под тегом `v0.1.0-foundation`](https://github.com/laa221273-tech/ToroToro/actions/runs/47325489317). Запись проверки staging в GitHub имеет ID `8284299015`.

Манифест GHCR, `RepoDigests` обоих работающих контейнеров и состояние обеих выкладок сошлись на `ghcr.io/laa221273-tech/torotoro@sha256:b0ded029f9baf89f8ceef903b521c6acaf629a3070672dd0a4ce5e5690bfe9f6`. Оба контейнера были `healthy`, readiness на loopback-портах вернул `200`. Публичный HTTP-маршрут production через Nginx также вернул `200`. Оба CI-ключа подтвердили доступ по SSH и получили отказ при попытке выполнить обычную команду оболочки.

## Откат в изолированном Compose-проекте 4 декабря 2026 года

Проверка завершилась в 11:54:33 UTC на VPS. Для отдельного тестового проекта подняли реестр на `127.0.0.1`. Во временной копии `deploy.sh` изменили только допустимый адрес реестра. Действующие staging и production в учении не участвовали.

Тестовый образ `sha256:48063bb80ff1ecbabbd68e3b5b3ef1e3bc5e8fa53e22945f6360b53876ed3835` успешно применил миграции, но контейнер не прошёл readiness. Выкладка завершилась с кодом `1` и за 82 секунды вернула рабочий `sha256:b0ded029f9baf89f8ceef903b521c6acaf629a3070672dd0a4ce5e5690bfe9f6`. Readiness после отката вернул `200`, строка `rollback-drill|rollback-drill.svg` сохранилась, SHA-256 файла по HTTP совпала с исходной: `cef5c8b791fda6d01bc723204bf163f234a4d37b460f3e3394bcb9003b0e4dbb`. Временные контейнеры, тома и реестр удалили.

## Восстановление из временного снимка на VPS 4 декабря 2026 года

Первый полный прогон выявил ошибку `missing dependency migrate`: после создания дампа и архива медиа `docker compose start app` требовал контейнер одноразовой миграции, который штатная выкладка уже удалила. После изменения `backup.sh` приложение поднялось без повторного запуска миграций, дождалось готовности, а `restic check` завершился без ошибок.

В 11:51:07 UTC из временного локального снимка `94578065` восстановили PostgreSQL и медиа в новом Compose-проекте с пустыми томами. Проверка заняла 20 секунд, включая запуск сохранённого в снимке digest `sha256:b0ded029f9baf89f8ceef903b521c6acaf629a3070672dd0a4ce5e5690bfe9f6`. Readiness вернул `200`, SQL-запрос вернул `recovery-drill|recovery-drill.svg`, а SHA-256 файла по HTTP совпала с исходной: `cef5c8b791fda6d01bc723204bf163f234a4d37b460f3e3394bcb9003b0e4dbb`.

Временный restic-репозиторий находился на той же VPS. После проверки его и тестовые тома удалили.

## Восстановление из Selectel S3 13 декабря 2026 года

Около 05:01 UTC в Selectel S3 записали зашифрованный тестовый снимок `e816c589aeea848bbf469973642391a5adad87c80a80035265b9efc8f4019f81`. Проверка `restic check --read-data` прочитала оба пакета без ошибок.

Снимок восстановили на пустых томах отдельного Compose-проекта. Приложение запустилось с digest `sha256:b0ded029f9baf89f8ceef903b521c6acaf629a3070672dd0a4ce5e5690bfe9f6`. Проба готовности вернула HTTP `200`, PostgreSQL вернул строку `recovery-drill|recovery-drill.svg`, а SHA-256 файла по HTTP совпала с исходной `2c22c4f85051d8496a421dab0908761d7529c74fae4d0479929d459c1f9b5759`. Тестовые контейнеры и тома удалили.

Для production создали отдельный репозиторий restic в этом бакете. До включения таймера `restic check` завершился без ошибок, проба готовности production вернула HTTP `200`. Таймер активирован на каждый день в 03:30 по Томску. Первый рабочий снимок запланирован на 14 декабря в 03:30 по Томску (13 декабря в 20:30 UTC).

## Протокол эксплуатационных учений

Заполните строки фактическими результатами после прогона.

| Проверка | UTC и окружение | Результат и свидетельства |
| --- | --- | --- |
| Остановка, сигнал и возврат готовности |  | Время остановки, время оповещения, коды HTTP |
| Неготовый образ и автоматический откат |  | Код завершения, исходный, тестовый и возвращённый digest |
| Сохранение контрольной записи и медиа |  | Строка БД и совпадение SHA-256 |
| Копия во внешнем хранилище |  | ID снимка и тег |
| Восстановление на чистых томах |  | Время восстановления, digest, готовность, строка и SHA-256 |
