# «На все 200» — контекст backend для Codex

Обновлено 02.12.2026 по локальному коду. Учебный музыкальный сервис 2une, VK Education.
Репозиторий содержит только backend; frontend находится в отдельном репозитории.
Решения пользователя в чате имеют приоритет над этим документом и скиллами.
Контекст 2une и соглашения репозитория собраны здесь. В `codex/skills/` лежат
общие инструкции по Go, которые можно использовать в других проектах.

## Архитектура

Один Go-модуль в корне (`go 1.27.1`), HTTP на стандартном `net/http.ServeMux`,
gRPC между процессами, общая PostgreSQL на `pgxpool` и SQL без ORM.

| Процесс | Где смотреть | Что делает |
|---|---|---|
| HTTP API | `cmd/app`, `internal/app`, `internal/delivery` | Обслуживает REST API, вызывает Auth, Artist и Users по gRPC. Регистрация, проверка пароля при входе, управление аккаунтом, каталог, избранное, плейлисты и медиа остаются в HTTP-приложении. |
| Auth | `auth-microservice/cmd/auth`, `auth-microservice/authrpc` | Выдаёт, проверяет и отзывает сессии, проверяет доступ к своему профилю, чистит истёкшие сессии. |
| Artist | `artist-microservice/cmd/artist`, `artist-microservice/artistrpc` | Возвращает данные исполнителя, треки и альбомы с пагинацией. Использует `internal/usecase/artist` и `internal/repository/postgres/artist_repo.go`. |
| Users | `users-microservice/cmd/users`, `users-microservice/usersrpc` | Читает и обновляет профиль, принимает аватар. Вызывает Auth по gRPC для проверки доступа к запрошенному профилю. |

- HTTP-зависимости собираются в `internal/app/app.go` и `http.go`. HTTP-маршруты
  находятся в `internal/delivery/handlers/routes.go`, маршруты плейлистов — в
  `internal/delivery/handlers/playlist/handler.go`.
- Приложение поддерживает главную, поиск, страницы альбомов и исполнителей,
  избранное, плейлисты с обложками и импортом, добавление и удаление треков,
  выдачу аудио с HTTP Range, профиль и multipart-загрузку аватара.
- Сессии хранятся в PostgreSQL, браузер передаёт cookie `session_id`.
  Пароли хешируются bcrypt. При смене пароля обновляется версия учётных данных,
  по которой Auth отклоняет старые сессии.
- Файлы хранятся через `internal/storage`, в БД — метаданные и относительный
  `storage_key`. HTTP API и Users используют общий каталог `./media` в Compose.
- Контракты `.proto` и сгенерированный Go-код лежат в
  `auth-microservice/api/auth/v1`, `artist-microservice/api/artist/v1` и
  `users-microservice/api/users/v1`. При изменении контракта перегенерировать
  protobuf и gRPC-код через `protoc`, сохраняя структуру `api/<сервис>/v1`.
- OnlineConf и музыкальная комната в этом checkout отсутствуют. Контекст хакатона
  и прошлых учебных заданий использовать только по запросу.

### HTTP и проверка доступа

- Маршруты регистрировать в `internal/delivery/handlers/routes.go` или в
  существующем `Register` пакета. Внедрять зависимости в `internal/app/http.go`.
  Для примера открыть поиск и страницу альбома в
  `internal/delivery/handlers/music/handler.go` или страницу исполнителя в
  `internal/delivery/handlers/artist/handler.go`. Формат UUID и правила
  пагинации сверять с аналогичными маршрутами.
- Для JSON использовать `WriteJSON`, `WriteError` и `WriteFieldsError` из
  `internal/delivery/response`. Ошибка содержит `error.code`, `error.message`
  и при необходимости `error.fields`. Внутренние ошибки логировать через
  `zerolog.Ctx(r.Context())` с контекстом операции. Действующий контракт
  сверять по маршрутам, DTO, тестам и договорённостям с фронтом.
- Защищённые маршруты используют `middleware.WithAuth`. При обращении к профилю
  HTTP-посредник загружает сессию, затем Users вызывает `Auth.CheckProfileAccess`
  с ID сессии и целевого пользователя. Auth подтверждает доступ к собственному
  профилю. Изменение email и пароля и удаление аккаунта выполняются в HTTP API.
- `GET /api/v1/auth/csrf` выдаёт CSRF-токен. Для изменяющих запросов общая
  цепочка middleware сверяет cookie `csrf_token` с заголовком
  `X-CSRF-Token`. Реализация в `internal/security/csrf.go`,
  `internal/delivery/middleware/csrf.go` и
  `internal/delivery/handlers/auth/csrf.go`.
- В PostgreSQL пара `(account_id, track_id)` уникальна для избранного. Порядок
  треков и запрет дублей в плейлисте заданы ограничениями миграций.
  Доступ к плейлисту проверяется по владельцу в `playlist_repo.go`.

### Где проходит gRPC-вызов

| Сервис | Цепочка и файлы |
|---|---|
| Auth | `internal/usecase/auth/usecase.go` вызывает `internal/app/auth_client.go`. Контракт содержит `CreateSession`, `GetSession`, `DeleteSession` и `CheckProfileAccess`. Запуск в `auth-microservice/internal/app/auth.go`, обработчики в `auth-microservice/authrpc/server.go`, правила сессий в `auth-microservice/sessions/sessions.go`. Репозиторий `auth-microservice/repository/session_repo.go` читает `auth_session` и проверяет `credential_version`. Пароль проверяет HTTP API, в Auth передаются данные сессии. |
| Artist | `GET /api/v1/artists/{id}` → `internal/delivery/handlers/artist/handler.go` → `internal/app/artist_client.go` → `artist-microservice/artistrpc/server.go` → usecase и SQL-репозиторий исполнителей. `Page` и `PageAt` сохраняют действующие правила `limit` и `offset`. В SQL пагинация применяется перед присоединением всех исполнителей. Для изменений учитывать общие `readTracks` и `readAlbums` из `catalog_repo.go`. |
| Users | Маршруты профиля и аватара → `internal/app/users_client.go` → `users-microservice/usersrpc/server.go` → проверка доступа через Auth → `internal/usecase/profile` и `internal/repository/postgres`. RPC `GetProfile`, `UpdateProfile` и `UploadAvatar` описаны в `users.proto`. |

- Соединения и interceptors подключаются в `internal/app/app.go`. Дедлайн
  исходящих RPC из API для Auth и Artist — 3 секунды, для Users — 8 секунд.
  Users ограничивает вызов Auth тремя секундами. В текущем Compose gRPC
  работает внутри сети контейнеров без TLS. Для доступа между машинами
  согласовывать параметры сети и TLS.
- Версии для генерации сверять с заголовками `*.pb.go` и `*_grpc.pb.go`.
  Для Auth указаны `protoc 7.34.1`, `protoc-gen-go v1.36.11` и
  `protoc-gen-go-grpc v1.6.0`. Пример команды из корня для Auth.

```powershell
protoc -I . --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative auth-microservice/api/auth/v1/auth.proto
```

Текущую ветку, состояние GitHub и версию на стенде сверять отдельно.
Для описания реализации ориентироваться на код и Compose текущего checkout.
В README могут оставаться сведения от предыдущих версий.

## Запуск и мониторинг

Из корня проекта в PowerShell:

```powershell
docker compose up --build --wait
docker compose ps -a
curl.exe -fsS http://127.0.0.1:8080/health
```

Для запуска с мониторингом использовать
`docker compose -f compose.yaml -f compose.monitoring.yaml up --build --wait`.

- По умолчанию HTTP доступен на `127.0.0.1:8080`, PostgreSQL — на
  `127.0.0.1:5433`. Порты меняются через `DOCKER_HTTP_PORT` и `DOCKER_POSTGRES_PORT`.
  Compose читает локальный `.env` для подстановки переменных. Прямой запуск Go
  читает переменные из окружения процесса.
- `compose.yaml` поднимает PostgreSQL 18, выполняет миграции и запускает сервисы
  после проверок готовности. Статус `Exited (0)` у `migrate` ожидаем.
  Compose использует общую роль `music` для приложения и мигратора. Данные БД
  находятся в именованном volume, миграции — в `db/migrations`.
- В сети Compose адреса gRPC — `auth:50051`, `artist:50052`, `users:50053`.
  Адреса клиента HTTP задаются через `AUTH_GRPC_TARGET`, `ARTIST_GRPC_TARGET`
  и `USERS_GRPC_TARGET`.
- Приложение пишет структурированные логи через zerolog. Middleware создаёт
  или принимает `X-Request-ID`, `pkg/rpcmetrics` переносит его в gRPC metadata
  как `request_id`. SQL-трассировщик в `pkg/postgres/query_tracer.go` на уровне
  `debug` пишет тип операции, длительность и результат без значений параметров.
- Prometheus опрашивает `server:8090`, `auth:9092`, `artist:9093`, `users:9094`
  и `node-exporter:9100`. HTTP-метрики используют метод, шаблон маршрута и статус,
  счётчики и гистограммы gRPC используют метод и код результата. Node Exporter
  собирает CPU, память и диск Linux-среды Docker.
- HTTP-счётчики записываются в `internal/delivery/middleware/metrics.go`.
  `internal/app/http_metrics.go` собирает HTTP- и gRPC-метрики API на одном
  адресе. В `pkg/rpcmetrics/metrics.go` клиентский и серверный interceptors
  пишут `grpc_requests_total` и `grpc_request_duration_seconds` с метками
  `service`, `method` и `code`. Request ID остаётся в логах.
  Адреса опроса заданы в `monitoring/prometheus.yml`, панели и запросы —
  в `monitoring/grafana/dashboards/api-monitoring.json`.
- При изменении межсервисного вызова сверять итоговый Compose командой
  `docker compose -f compose.yaml -f compose.monitoring.yaml config --quiet`.
  На локальном стенде вызвать HTTP-ручку, проверить общий `request_id` в
  логах клиента и сервера и появление метрик метода в Grafana.
- Grafana открывается на `http://127.0.0.1:8091/d/api-monitoring`. Compose публикует
  порт на всех интерфейсах. Для стенда задавать пароль через
  `GRAFANA_ADMIN_PASSWORD`, правила доступа согласовывать с Андреем.

## Тесты и зависимости

- `go.uber.org/mock v0.6.0`. Директивы генерации лежат в
  `internal/usecase/ports/repository.go` и `internal/usecase/auth/usecase.go`.
  Моки находятся в подпапках `mocks/` соответствующих пакетов.
- `github.com/DATA-DOG/go-sqlmock v1.5.2`; адаптер pgx → database/sql существует
  только в SQL-тестах. Мигратор использует `database/sql`, рабочие репозитории —
  native `pgxpool`. Для примера SQL-теста смотреть
  `internal/repository/postgres/user_repo_sqlmock_test.go`. Выбор драйвера
  менять по согласованию. SQL-моки писать на sqlmock, pgxmock не использовать как замену.
- Версии gRPC, protobuf, zerolog, Prometheus и остальных библиотек брать из
  корневого `go.mod`. Новые библиотеки и обновление версий согласовывать с Андреем.
- Интеграционные тесты используют отдельную БД через `TEST_POSTGRES_DSN`, иначе
  пропускаются. Не использовать для них рабочую БД и не подставлять `POSTGRES_DSN`.
- Для актуального процента запускать замер. Цифра 65,5% в `tests/README.md`
  относится к запуску 11.11.2026 до текущих изменений.
- Существующие тесты сохранять. При изменении интерфейсов моки перегенерировать;
  сгенерированные файлы вручную не редактировать.
- HTTP-тесты смотреть в `internal/delivery/handlers/music_test.go`,
  `auth_gomock_test.go`, `artist_test.go` и `artist/pagination_test.go`.
  Для маршрута с параметром пропускать запрос через `api.Routes().ServeHTTP`
  и проверять статус и разобранный JSON. Примеры gRPC-тестов через
  `bufconn` — `internal/app/artist_client_test.go`,
  `auth-microservice/authrpc/authrpc_test.go` и
  `users-microservice/usersrpc/profile_rpc_test.go`.

Команды из корня (PowerShell):

```powershell
go generate ./internal/usecase/ports ./internal/usecase/auth
go build ./...
go vet ./...
go test ./...
go test ./... '-coverpkg=./...' '-coverprofile=cover.out'
Get-Content cover.out | Where-Object { $_ -notmatch '/mocks/|/mock_[^/]*\.go:' } | Set-Content -Encoding ascii cover.nomocks.out
go tool cover '-func=cover.nomocks.out'
```

При отчёте о покрытии указывать, использовалась ли тестовая БД и какие
сгенерированные файлы исключены. Непокрытые рабочие пакеты оставлять в расчёте.
`go test -race ./...` запускать в поддерживаемом окружении.

## Как писать код

- Следовать соглашениям соседнего кода. HTTP-разбор и формирование ответа держать
  в delivery, бизнес-правила — в usecase, SQL и транзакции — в репозиториях.
  Подключение зависимостей менять в точке сборки приложения.
- Использовать понятные имена и существующие функции и типы. Добавлять абстракции
  и проверки, когда они нужны задаче. Комментарии писать кратко по-русски там,
  где нужно объяснить контракт или причину решения. Сгенерированные файлы
  обновлять генератором.
- Использовать `gofmt`, `%w` и `errors.Is/As`, серверную валидацию и единый JSON-контракт.
  Пароли, хеши, cookie, DSN и токены не выводить в логи или публичные ответы.
- SQL — с параметрами `$1`, `$2`. Пользовательские строки считаются текстом:
  хранить без HTML-санитайзинга, экранировать в подходящем контексте отображения.
  CORS не заменяет CSRF.
- Сохранять действующие REST API и сессии. Переход на JWT, смену фреймворка и
  изменение границ сервисов согласовывать с командой. Для контента стенда использовать
  настоящие данные; тестовые фикстуры допустимы внутри тестов.
- Применённые миграции не редактировать. Изменения БД оформлять воспроизводимо,
  не удалять рабочие данные и volumes ради повторного запуска или настройки ролей.

## Как использовать скиллы

Перед работой выбрать нужные `SKILL.md` в `codex/skills/` и прочитать их целиком.
Коротко сказать Андрею, какие скиллы используются и зачем. Примеры в скиллах
показывают общие приёмы. Пути, инструменты и соглашения 2une брать из этого
документа и текущего кода.

| Задача | Скилл |
|---|---|
| Синтаксис, типы, интерфейсы, конкурентность | [go-basics](codex/skills/go-basics/SKILL.md), [go-concurrency](codex/skills/go-concurrency/SKILL.md) |
| Слои, зависимости, ошибки и тесты | [go-architecture](codex/skills/go-architecture/SKILL.md), [go-errors-tests](codex/skills/go-errors-tests/SKILL.md) |
| HTTP, контракт, сессии и защита | [go-http](codex/skills/go-http/SKILL.md), [go-api-auth](codex/skills/go-api-auth/SKILL.md), [go-security](codex/skills/go-security/SKILL.md) |
| PostgreSQL, репозитории и SQL-тесты | [go-databases](codex/skills/go-databases/SKILL.md) |
| Границы сервисов, protobuf и gRPC | [go-microservices](codex/skills/go-microservices/SKILL.md), [go-grpc-service](codex/skills/go-grpc-service/SKILL.md) |
| Метрики, профили и нагрузка | [go-monitoring](codex/skills/go-monitoring/SKILL.md), [go-performance](codex/skills/go-performance/SKILL.md) |

Материалы курса хранятся во внешнем комплекте `lectures_go`. Основы и тесты
смотреть в `1-basics` и `2-async`, HTTP и API в лекциях 3–4, архитектуру —
в `5-architecture`, БД — в `6-databases`, безопасность — в `7-security`,
микросервисы — в `8-microservices`, мониторинг — в `9-monitoring`,
производительность — в `10-performance`. Использовать их как справку.
Требования текущего учебного этапа брать из задания Андрея.

## Как работать с Андреем

- До крупного изменения кода согласовать план. Архитектурный рефакторинг,
  новые продуктовые функции и изменения инфраструктуры согласовывать отдельно.
- Объяснять новые конструкции Go на русском, по шагам. После нетривиальной
  реализации кратко описывать результат, проверку и вопросы для защиты.
- **Коммиты и пуши делает только Андрей.** Когда он просит закоммитить или
  запушить, дать команды для PowerShell и перечислить файлы для коммита.
  Остальные команды Git выполнять только по прямому разрешению Андрея.
- Ветки и PR оформлять с реальным ключом `MUSIC-###`. Сливать в `main`
  после апрува Тимофея. Строки соавторства ИИ в коммиты не добавлять.
- С сервером работает Андрей. Давать команды и разбирать вывод. Не подключаться и
  не менять сервер самостоятельно. Не менять firewall, маршрутизацию и прочие
  системные сетевые настройки виртуалки. Приватные SSH-ключи не читать и не коммитить.
- Перед PR и защитой выполнить проверку по `codex/agents/course-guard.md`.
  При этом сведения об этапе и задачах брать из актуального запроса, а не старых
  привязок к РК2 в вспомогательных файлах.

## Навигация

- `README.md`, `internal/README.md` — обзор проекта и разработка.
- `internal/delivery/handlers/routes.go` — актуальные HTTP-маршруты.
- `db/README.md`, `db/normalized/` — БД, миграции и модель данных.
- `compose.yaml`, `compose.monitoring.yaml`, `monitoring/README.md` — запуск и мониторинг.
- `tests/README.md` — тесты, генерация моков и подсчёт покрытия.
- `docs/api.md` сейчас отсутствует; не ссылаться на него как на действующий контракт.
- Backend: https://github.com/go-park-mail-ru/2026_2_Na_Vse_200
- Frontend: https://github.com/frontend-park-mail-ru/2026_2_Na_Vse_200
- Адрес стенда и Figma — в `README.md`.
