# База данных

PostgreSQL, пул `pgxpool` и параметризованный SQL. [Модель данных](normalized/relations.md) · [ER-диаграмма](normalized/er.md) · [Запросы приложения](../internal/repository/postgres/)

## ДЗ 3. Учебный стенд

В Compose работают HTTP API, Auth, Users, Artist и один PostgreSQL 18. `db-roles` создаёт роли, `migrate` применяет миграции, `db-grants` выдаёт права. Мигратор подключается под `music_migrator`, мониторинг — под `music_monitor`. [Настройка ролей](admin/roles.sql) · [Права сервисов](admin/grants.sql)

| Роль | Операции |
|---|---|
| `music_api` | Регистрация, вход, изменение учётных данных, удаление аккаунта, каталог, избранное и плейлисты |
| `music_auth` | Выдача, проверка и удаление сессий, чтение ID аккаунта и версии его учётных данных |
| `music_users` | Чтение профиля, изменение имени и загрузка аватара |
| `music_artist` | Чтение исполнителей, альбомов и треков |

| Операция | Целевой p95 |
|---|---:|
| `GET /api/v1/home` | 400 мс |
| `POST /api/v1/auth/login` | 800 мс |
| `PUT /api/v1/users/{id}` без файла | 500 мс |

### Запуск и проверка прав

Для нового стенда скопируйте `.env.example` в `.env` и задайте семь разных паролей. Для существующего стенда добавьте `MUSIC_AUTH_PASSWORD`, `MUSIC_USERS_PASSWORD` и `MUSIC_ARTIST_PASSWORD`, сохранив пароль администратора созданной базы. Команды выполняются из корня репозитория в Bash с `curl` и `jq`. [Шаблон `.env`](../.env.example)

```bash
export DOCKER_HTTP_PORT=18080 DOCKER_POSTGRES_PORT=15433
project=music-dz3-review
base=http://127.0.0.1:18080

docker compose -p "$project" up --build --wait
curl -fsS "$base/health"
bash db/checks/http.sh "$base" "$project"
docker compose -p "$project" run --rm --no-deps -T db-check -f /checks/api.sql
docker compose -p "$project" run --rm --no-deps -T db-roles -f /checks/service-roles.sql
```

`http.sh` подтверждает роль `music_api` и проверяет, что имена `O'Connor` и `select 1` сохраняются как текст. `api.sql` проверяет разрешённые записи и ограничения API. `service-roles.sql` проверяет SQL-права Auth, Users и Artist через `SET LOCAL ROLE`. Оба SQL-скрипта откатывают тестовые записи.

### Сеть и пул

Из 100 соединений три зарезервированы для суперпользователей. Пулы API, Auth, Users и Artist по умолчанию используют до 8, 4, 4 и 2 соединений. Лимиты их ролей — 30, 8, 8 и 4. С двумя подключениями для проверок, четырьмя для мигратора, тремя для мониторинга и пятью в запасе бюджет стенда составляет 32 соединения.

```bash
docker compose -p "$project" run --rm --no-deps -T db-roles -f - <<'SQL'
SHOW max_connections;
SHOW listen_addresses;
SELECT rule_number, type, database, user_name, address, auth_method, error
FROM pg_hba_file_rules
ORDER BY rule_number;
SQL
```

На стенде получили `100` и `*`. Порт БД опубликован на `127.0.0.1` хоста. Правило `host` разрешает ролям стенда вход в `music` из подключённых подсетей (`samenet`) через SCRAM. Следующее правило отклоняет остальной TCP-доступ. [pg_hba.conf](admin/pg_hba.conf)

### Таймауты

Пул ждёт соединение **250 мс**, оставляя часть целевых 400 мс на обработку главной. Ожидание блокировки ограничено **2 с**, чтобы при конфликте запрос завершался раньше общего лимита. Лимит **5 с** останавливает долгий SQL-запрос. При такой ошибке `/api/v1/home` возвращает HTTP `500` с кодом `internal_error`.

```bash
docker compose -p "$project" run --rm --no-deps -T db-check -f /checks/settings.sql
docker compose -p "$project" run --rm --no-deps -T db-check -f /checks/timeout.sql
```

Под `music_api` проверяются `statement_timeout = 5s`, `lock_timeout = 2s` и `idle_in_transaction_session_timeout = 15s`. Долгий запрос завершается с `57014`.

Для проверки блокировки выполните первую команду в одном терминале. После вывода `pg_advisory_xact_lock` выполните вторую команду в другом терминале с тем же значением `project`. Блокировка удерживается 25 секунд, ожидающая сессия получает `55P03` примерно через 2 секунды.

```bash
# Первый терминал
docker compose -p "$project" run --rm --no-deps -T db-check -f /checks/lock-holder.sql

# Второй терминал
project=music-dz3-review
docker compose -p "$project" run --rm --no-deps -T db-check -f /checks/lock-waiter.sql
```

### Журнал, статистика и планы SQL

[postgresql.conf](admin/postgresql.conf) подключает `diagnostics.conf` через `include`. Коллектор пишет CSV в `$PGDATA/log` и отмечает запросы от 500 мс. Файл меняется через час или при достижении 20 МиБ. Запись значений SQL-параметров отключена. [Настройки журналов](admin/diagnostics.conf)

`pg_stat_statements` загружается при старте PostgreSQL, а `db-roles` создаёт расширение. После трёх запросов к главной счётчик SQL-запроса треков увеличивается на три. `auto_explain` загружается при входе `music_api` и пишет планы запросов от 500 мс.

```bash
docker compose -p "$project" run --rm --no-deps -T db-monitor -f /monitoring/catalog-statements.sql
for i in 1 2 3; do curl -fsS "$base/api/v1/home" >/dev/null; done
docker compose -p "$project" run --rm --no-deps -T db-monitor -f /monitoring/catalog-statements.sql
docker compose -p "$project" run --rm --no-deps -T -e PGAPPNAME=music-diagnostics db-check -f /checks/diagnostics.sql
docker compose -p "$project" exec -T db sh -c 'grep -h -B 1 -A 1 -F "Query Text: SELECT pg_sleep(0.65) AS dz3_slow_check;" "$PGDATA"/log/*.csv'
```

`diagnostics.sql` подтверждает вход под `music_api` и порог `500ms`. Ниже — фрагменты CSV из тестовых прогонов с медленным запросом, планом и намеренно вызванной ошибкой `22012`.

```text
LOG    00000  duration: 661.211 ms  statement: SELECT pg_sleep(0.65) AS dz3_slow_check;
LOG    00000  duration: 650.121 ms  plan:
              Query Text: SELECT pg_sleep(0.65) AS dz3_slow_check;
              Result  (cost=0.00..0.01 rows=1 width=4)
ERROR  22012  division by zero
```

### pgBadger

Скачайте [готовый HTML-отчёт](monitoring/pgbadger-report.html) и откройте в браузере. В нём видны медленный запрос и `division by zero`. Команды ниже собирают новый отчёт из записей `music-diagnostics`.

```bash
out="$PWD/db/diagnostics-output"
mkdir -p "$out"
logs=$(mktemp -d)
db_id=$(docker compose -p "$project" ps -q db)
pgdata=$(docker compose -p "$project" exec -T db printenv PGDATA)
docker cp "$db_id:$pgdata/log/." "$logs"
docker build -t navse200-pgbadger:local db/monitoring
docker run --rm --network none -v "$logs:/logs:ro" -v "$out:/out" \
  --entrypoint sh navse200-pgbadger:local -c 'pgbadger -f csv --appname music-diagnostics -o /out/report.html /logs/*.csv'
```

### Нагрузка на главную

```bash
bash db/checks/load.sh "$base" "$project"
```

В замере до добавления gRPC-сервисов 12 клиентов за 15 с получили 16 717 ответов `200 OK`, то есть 1114,47 RPS. В каталоге был один трек. По журналу считали только `GET /api/v1/home`. До нагрузки у API было одно свободное соединение, во время — четыре активных и четыре свободных.

| Контейнер | CPU, % до → во время | RAM, МиБ до → во время | RX до → во время | TX до → во время |
|---|---:|---:|---:|---:|
| `server` | 0 → 164,49 | 5,37 → 10,12 | 120 кБ → 5,84 МБ | 123 кБ → 7,71 МБ |
| `db` | 2,44 → 145,86 | 44,06 → 63,68 | 99 кБ → 2,98 МБ | 63,9 кБ → 2,04 МБ |

CPU, RAM и накопленный сетевой трафик взяты из `docker stats`.

## Миграции

SQL-файлы лежат в [`migrations/`](migrations/). Compose применяет их перед запуском API. Текущую версию показывает `docker compose run --rm migrate version`. Для изменения схемы добавляйте новую пару `.up.sql` и `.down.sql`. Перед откатом проверьте, какие данные удаляет обратная миграция.
