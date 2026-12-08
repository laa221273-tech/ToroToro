# Эксплуатация ToroToro

## Локальный запуск

Установите Docker Engine или Docker Desktop с Compose 2.24.4 или новее. В корне проекта создайте `.env` по образцу `.env.example` и задайте `POSTGRES_PASSWORD`. Выполните из корня проекта:

```bash
docker compose up --build -d --wait
```

На порту `8080` доступны сайт `/`, админ-панель `/admin/`, страница входа `/admin/sign-in` и пробы:

```bash
curl -fsS http://127.0.0.1:8080/api/v1/health/live
curl -fsS http://127.0.0.1:8080/api/v1/health/ready
```

При остановленной службе `postgres` живость процесса по-прежнему возвращает `200`, а готовность возвращает `503`. Для остановки с сохранением томов используйте `docker compose down`. При повторном запуске применённые миграции сохраняются.

## Подготовка сервера

Для staging и production нужны Linux `amd64`, systemd, Bash, `flock`, Docker Engine с Compose, `curl`, `jq`, Caddy и restic с поддержкой `--stdin-from-command`. Закрепите отдельный ключ SSH за каждым окружением. Доступ к Docker даёт возможность управлять сервером с правами root.

На общей VPS используйте для production `/srv/torotoro`, Compose-проект `torotoro` и порт `8080`, а для staging — `/srv/torotoro-staging`, Compose-проект `torotoro-staging` и порт `8081`. Запускайте команды из каталога нужного окружения. У каждого проекта свои сеть, тома PostgreSQL и медиа, `.env`, `.deploy/state` и блокировка выкладки. Оба порта приложения слушают только `127.0.0.1`. Для HTTPS направьте отдельные имена staging и production на соответствующие порты. Сбой общей VPS затронет оба окружения, поэтому храните копии за её пределами.

До настройки домена [staging доступен по HTTP на `62.233.35.175:8081`](http://62.233.35.175:8081/). Отдельная конфигурация `/etc/nginx/conf.d/torotoro-staging-ip.conf` принимает запросы на публичном IPv4 и передаёт их приложению на `127.0.0.1:8081`. После перехода staging на домен и HTTPS удалите временную конфигурацию и правило UFW `ToroToro staging HTTP (temporary)`.

Разместите `compose.yaml`, `compose.deploy.yaml`, `scripts/deploy.sh` и каталог `ops/` в каталоге каждого окружения. Создайте `.env` с правами `0600`, уникальными `POSTGRES_PASSWORD` и `COMPOSE_PROJECT_NAME`, а при необходимости с `POSTGRES_DB`, `POSTGRES_USER` и `APP_PORT`. Порт приложения привязан к `127.0.0.1`. Для публичного трафика откройте TCP 80 и 443. Для SSH разрешите доступ с адресов, которыми пользуются операторы и CI. Выполняйте выкладку, копирование и восстановление от владельца файла состояния и блокировки выкладки. Для закрытого пакета GHCR под этим пользователем выполните `docker login ghcr.io` с учётными данными только для чтения нужного пакета и безопасным хранилищем учётных данных.

На общей VPS файлы развёртывания принадлежат `root`. Пользователи CI `torotoro-staging` и `torotoro-production` входят отдельными ключами, которые привязаны к принудительной команде. Она принимает только digest пакета ToroToro и запускает выкладку своего окружения через ограниченное правило `sudo`. Для ручных команд используйте административный SSH-вход и выполняйте команды от `root` в нужном каталоге. При установке таймера копирования приведите его пользователя и рабочий каталог в соответствие с владельцем файлов развёртывания.

В GitHub создайте окружения `staging` и `production` с переменными `SSH_HOST`, `SSH_USER`, `SSH_PORT`, `DEPLOY_PATH` и секретами `SSH_PRIVATE_KEY` и `SSH_KNOWN_HOSTS`. Получите отпечатки ключей хостов через доверенный канал (например, консоль провайдера VPS). Сверьте `SSH_KNOWN_HOSTS` с этими отпечатками до первого подключения из CI. Сделайте проверки `Go and PostgreSQL`, `React` и `Application image` из процесса `Delivery` обязательными для слияния PR в `main`. Укажите ответственного за доступы, мониторинг и восстановление.

В панели администратора задаются рабочие часы по Томску, исключения по датам, пауза, время приготовления и правила предзаказа. При первом запуске установлен редактируемый график 14:00–23:00 ежедневно, приготовление 40 минут и интервал 15 минут. Перед началом приёма проверьте эти значения и контактный телефон ресторана.

Доставка при стоимости блюд после скидок от 1 000 ₽ включительно бесплатна. Ниже порога начальная ставка по городу составляет 150 ₽, в Иглаково и на любой КПП — 200 ₽. Обычная городская ставка редактируется в панели. Расчёт и создание заказа используют сохранённые в базе настройки.

Чтобы включить уведомления о новых заказах, владелец задаёт в окружении сервиса `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID` выбранного им чата и `TELEGRAM_ADMIN_URL` (HTTPS-адрес закрытой панели, например `https://restaurant.example/admin/`). После применения конфигурации обработчик доставляет ожидающие события из очереди PostgreSQL. В чате появляются номер заказа и ссылка на его карточку. Для просмотра нужен вход в панель.

При сбое отправка повторяется с увеличивающимся интервалом. Таблица `order_notifications` хранит состояние очереди, `order_notification_attempts` — время и результат каждой попытки. При обрыве связи после приёма сообщения Telegram возможен повтор того же номера. Администратор видит заказ в панели сразу после оформления.

## TLS и мониторинг

Направьте DNS-имя окружения на VPS. Установите `ops/Caddyfile` в `/etc/caddy/Caddyfile`. Для службы `caddy.service` создайте drop-in с `EnvironmentFile=/etc/torotoro/caddy.env` в секции `[Service]`. На сервере создайте `/etc/torotoro/caddy.env`:

```ini
TOROTORO_DOMAIN=staging.example.com
TOROTORO_APP_PORT=8080
```

Создайте `/etc/torotoro/monitor.env` с правами `0600`:

```ini
DISK_LIMIT_PERCENT=85
ERROR_LIMIT_COUNT=5
READY_HEALTHCHECK_URL=https://hc-ping.com/<readiness-uuid>
DISK_HEALTHCHECK_URL=https://hc-ping.com/<disk-uuid>
ERROR_HEALTHCHECK_URL=https://hc-ping.com/<http-errors-uuid>
```

Подставьте реальные адреса трёх отдельных проверок Healthchecks.io или совместимой службы. Для каждой задайте период 5 минут, допустимое опоздание 7 минут и канал ответственного. Тело сигнала содержит результат проверки. URL с токенами храните как секреты. Добавьте внешний HTTPS-монитор с проверкой доверия к сертификату и кодом `200` на `/api/v1/health/ready`. Он проверяет маршрут от клиента через DNS и TLS до сервиса. [Healthchecks API](https://healthchecks.io/docs/http_api/)

```bash
cd /srv/torotoro
sudo install -m 0644 ops/Caddyfile /etc/caddy/Caddyfile
sudo install -m 0644 ops/systemd/torotoro-monitor.{service,timer} /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl restart caddy
sudo systemctl enable --now torotoro-monitor.timer
sudo systemctl start torotoro-monitor.service
curl -fsS https://staging.example.com/api/v1/health/ready
journalctl -u torotoro-monitor.service -u caddy --since '15 minutes ago'
```

Caddy запрашивает и продлевает сертификат, перенаправляет HTTP на HTTPS и записывает HTTP-статусы в журнал. Таймер проверяет готовность приложения, заполнение файловых систем проекта, Docker и каталога временных копий, а также количество ответов `5xx` за последние пять минут. При изменении `APP_PORT` задайте то же значение в `TOROTORO_APP_PORT`. [Документация Caddy по HTTPS](https://caddyserver.com/docs/automatic-https)

## Миграции, выпуск и откат

Образ публикуется после проверок `main`. Для релиза создайте Git-тег вида `v1.0.0` на коммите, чей digest прошёл staging. При обычной выкладке запуском управляет CI. Для ручной выкладки согласованного digest или отката выполните команды от владельца файлов развёртывания в каталоге нужного окружения:

```bash
cd /srv/torotoro
bash scripts/deploy.sh --status
bash scripts/deploy.sh 'ghcr.io/owner/torotoro@sha256:<64-hex-digest>'
bash scripts/deploy.sh --rollback
```

Выполняйте только нужную команду. Для новой версии сценарий применяет миграции до переключения приложения и записывает результат после проверки готовности. При сбое готовности он возвращает предыдущий совместимый образ. Если сценарий сообщает о сбое миграции, проверьте журнал выкладки и состояние PostgreSQL перед повтором. Планируйте миграции с поддержкой предыдущей сборки и удаляйте устаревшие поля после окончания окна отката. При откате схемы или повреждении данных используйте восстановление на новом окружении.

На общей VPS для промежуточных выкладок staging используется локальный реестр `127.0.0.1:5500/torotoro/staging`. Скрипт в `/srv/torotoro-staging` принимает digest из этого репозитория и из GHCR. Для отката по локальному digest храните данные контейнера `torotoro-staging-registry` в томе `torotoro-staging-registry-data`.

Из каталога выкладки можно посмотреть состояние, активный digest и журналы:

```bash
IFS= read -r APP_IMAGE < .deploy/state
export APP_IMAGE
docker compose -f compose.yaml -f compose.deploy.yaml ps
docker inspect --format '{{.Config.Image}}' "$(docker compose -f compose.yaml -f compose.deploy.yaml ps -q app)"
docker compose -f compose.yaml -f compose.deploy.yaml logs --tail 100 app postgres
```

## Резервные копии за пределами VPS

Создайте отдельный шифрованный restic-репозиторий в S3-совместимом хранилище за пределами VPS и установите собственный срок хранения. Настройте учётные данные с доступом только к бакету или префиксу этого окружения. Храните пароль restic, учётные данные восстановления и инструкции получения доступа в менеджере секретов, доступном при потере VPS. Обсудите политику версий или защиты копий от удаления с владельцем хранилища. [Документация restic по репозиториям](https://restic.readthedocs.io/en/stable/030_preparing_a_new_repo.html)

Создайте `/etc/torotoro/backup.env` с правами `0640`, владельцем `root` и группой `torotoro`. Файл с паролем репозитория должен открываться пользователю `torotoro`, например с владельцем `root:torotoro` и правами `0640`.

```ini
RESTIC_REPOSITORY=s3:https://s3.example.com/bucket/torotoro-staging
RESTIC_PASSWORD_FILE=/etc/torotoro/restic-password
AWS_ACCESS_KEY_ID=<access-key>
AWS_SECRET_ACCESS_KEY=<secret-key>
BACKUP_TAG=staging
BACKUP_SCRATCH_DIR=/var/tmp
BACKUP_HEALTHCHECK_URL=https://hc-ping.com/<backup-uuid>
```

В Healthchecks заведите отдельную проверку копирования с ежедневным расписанием в часовом поясе VPS и допустимым опозданием, покрывающим окно резервного копирования. Проверьте свободное место в `BACKUP_SCRATCH_DIR` для дампа и медиа. Если каталог отличается от `/var/tmp`, укажите его также в `monitor.env`.

```bash
cd /srv/torotoro
sudo -u torotoro bash -c 'set -a; source /etc/torotoro/backup.env; restic init'
sudo install -m 0644 ops/systemd/torotoro-backup.{service,timer} /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now torotoro-backup.timer
sudo systemctl start torotoro-backup.service
sudo journalctl -u torotoro-backup.service -n 80
sudo -u torotoro bash -c 'set -a; source /etc/torotoro/backup.env; restic snapshots --tag "$BACKUP_TAG"'
```

`restic init` выполняется один раз для нового репозитория. По умолчанию таймер запускает копирование в 03:30 по времени VPS. В согласованное окно сценарий останавливает приложение под блокировкой выкладки, снимает дамп PostgreSQL и архив медиа, затем запускает приложение и отправляет снимок во внешнее хранилище. На время снимка остановите также прочие процессы, записывающие в БД или медиа. В снимке сохраняется digest образа, совместимого с восстановленными данными. Проверяйте целостность репозитория `restic check` и применяйте согласованный срок хранения отдельно от таймера резервного копирования. [Резервное копирование restic](https://restic.readthedocs.io/en/stable/040_backup.html)

## Восстановление

Подготовьте новый VPS или отдельный тестовый Compose-проект с уникальными именем, каталогом, портом и пустыми томами. Разместите файлы выкладки, задайте `.env` и выдайте учётные данные для чтения нужного GHCR и внешнего хранилища. Выберите конкретный ID снимка по дате и тегу. На целевом сервере под пользователем выкладки:

```bash
cd /srv/torotoro
set -a
source /etc/torotoro/backup.env
set +a
restic snapshots --tag "$BACKUP_TAG"
bash ops/restore.sh --empty-target '<snapshot-id>'
```

Выполните напечатанную команду `bash scripts/deploy.sh '<image@sha256:digest>'`. После проверки API, контрольной записи и медиа переключите трафик на восстановленное окружение. Если восстановление прервалось после начала распаковки, сохраните журнал ошибки и повторите процедуру с новыми пустыми томами. Используйте [сценарии приёмки](drill.md) для проверки перед публичным запуском.
