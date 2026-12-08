# ToroToro

Основа приложения ресторана включает Go API, два веб-клиента React и PostgreSQL. Прежние версии прототипа находятся в отдельных каталогах.

## Локальный запуск

Нужен Docker Engine или Docker Desktop с Docker Compose v2.24.4 или новее.

1. Скопируйте `.env.example` в `.env` и задайте локальный `POSTGRES_PASSWORD`.
2. Выполните `docker compose up --build -d --wait`. PostgreSQL инициализируется, одноразовый сервис `migrate` применит SQL, затем Compose дождётся готовности приложения.
3. Создайте персональную учётную запись командой `docker compose exec -T app /app/admin-account LOGIN`. Передайте пароль длиной от 12 символов через стандартный ввод, например из менеджера паролей.
4. Откройте [сайт](http://localhost:8080/) или [панель администратора](http://localhost:8080/admin/). На сервере откройте панель по HTTPS.

Проверки HTTP находятся по путям `/api/v1/health/live` и `/api/v1/health/ready`. Первая отвечает 200 при работающем API, вторая возвращает 503 при недоступной БД. Контракт находится в [api/openapi/v1.yaml](api/openapi/v1.yaml).

`docker compose down` останавливает окружение. При последующем `docker compose up -d --wait` данные PostgreSQL и медиа поднимаются из именованных томов.

## Проверки

```sh
go test ./...
pnpm --dir web install --frozen-lockfile
pnpm --dir web build
```

Укажите `TEST_DATABASE_URL`, чтобы включить интеграционные тесты с локальным PostgreSQL. Для запуска Go без Docker передайте `DATABASE_URL`, выполните `go run ./cmd/migrate` и `go run ./cmd/admin-account LOGIN`, соберите веб-клиенты и выполните `go run ./cmd/api`.

Развёртывание, мониторинг и восстановление описаны в [руководстве по эксплуатации](docs/operations/README.md).
