# Разработка

Тесты и покрытие описаны в [tests/README.md](../tests/README.md).

## Структура

| Каталог | Назначение |
|---|---|
| `cmd/app` | Точка входа, команды `server` и `migrate` |
| `auth-microservice/cmd/auth` | Точка входа сервиса сессий и проверки доступа |
| `auth-microservice/api/auth/v1` | Контракт Auth, настройка gRPC-подключения и сгенерированный клиент |
| `auth-microservice/authrpc` | Реализация gRPC-сервера Auth |
| `auth-microservice/internal` | Настройки и запуск Auth |
| `auth-microservice/sessions` | Модель сессии, интерфейс хранилища и правила доступа |
| `auth-microservice/repository` | Хранение сессий в PostgreSQL |
| `artist-microservice` | `artistrpc` принимает запросы, `artist` собирает страницу, `repository` читает каталог |
| `users-microservice` | `usersrpc` проверяет сессию через Auth, `profile` проверяет владельца, `repository` обновляет профиль и аватар |
| `internal/app` | Сборка зависимостей и запуск HTTP-сервера |
| `internal/delivery` | HTTP-обработчики, маршруты, middleware и JSON-ответы |
| `internal/usecase` | Бизнес-логика |
| `internal/usecase/ports` | Интерфейсы зависимостей и директивы генерации моков |
| `internal/repository/postgres` | Репозитории PostgreSQL |
| `pkg/models` | Модели и общие ошибки |
| `internal/auth` | Хеширование паролей |
| `pkg/storage` | Хранение файлов на диске |
| `internal/config` | Чтение настроек из окружения |
| `pkg/` | Общие пакеты для окружения, логов, метрик, HTTP и подключения к PostgreSQL |
| `internal/security` | CSRF и обработка текста |
| `pkg/validation` | Проверка входных данных |
| `internal/migration` | Выполнение миграций |
| `db/migrations` | SQL-миграции |

HTTP-сервер вызывает Auth по gRPC для выдачи, проверки и отзыва сессий, а также для проверки доступа к профилю. Обработчики плейлистов получают идентификатор пользователя из проверенной сессии и работают с плейлистами этого пользователя.

Типы сессий определены отдельно в каждом сервисе. HTTP-адаптер преобразует protobuf-ответ в свои типы. PostgreSQL общая. При смене пароля HTTP-приложение атомарно обновляет хеш и версию учётных данных в аккаунте. Auth сверяет эту версию с версией в сессии и сразу отклоняет отозванные сессии. Удаление записей выполняет фоновая очистка Auth.

При обновлении с версии схемы 7 остановите HTTP и Auth, примените миграцию `000008` и запустите оба обновлённых процесса. В Compose новые контейнеры стартуют после успешного выполнения `migrate`.

HTTP и Auth пишут структурированные логи через zerolog. HTTP `X-Request-ID` передаётся в gRPC metadata под именем `request_id` и связывает логи обоих процессов.

Auth пишет результат каждой операции сессий с полями `operation` и `outcome`. Успешные вызовы видны на `info`, причины отказа в доступе — на `debug`, ошибки хранилища — на `error`. Идентификатор сессии в логах отсутствует.

## Запуск без Docker

Нужны Go и PostgreSQL. Задайте `POSTGRES_DSN` в окружении, затем выполните из корня проекта:

```bash
go run ./cmd/app migrate up
go run ./auth-microservice/cmd/auth
```

В другом терминале с тем же `POSTGRES_DSN` и `APP_SESSION_TTL` запустите HTTP-сервер.

```bash
go run ./cmd/app server
```

Приложение само не читает `.env`. В Docker Compose этот файл используется для подстановки настроек в `compose.yaml`.

## Конфигурация

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `POSTGRES_DSN` | обязательно | Подключение к PostgreSQL |
| `APP_ADDR` | `:8080` | Адрес HTTP-сервера |
| `AUTH_GRPC_ADDR` | `127.0.0.1:50051` | Адрес gRPC-сервера Auth |
| `AUTH_GRPC_TARGET` | `127.0.0.1:50051` | Адрес Auth для HTTP-сервера |
| `APP_METRICS_ADDR` | Пусто | Адрес общих HTTP- и gRPC-метрик HTTP-сервера. Пустое значение отключает endpoint при локальном запуске. |
| `AUTH_METRICS_ADDR` | `127.0.0.1:9092` | Адрес метрик Auth |
| `APP_ALLOWED_ORIGIN` | пусто | Разрешённый origin фронтенда для CORS |
| `APP_ALLOWED_METHODS` | `GET, POST, PUT, DELETE, OPTIONS` | Методы для CORS |
| `APP_ALLOWED_HEADERS` | `Content-Type, X-CSRF-Token` | Заголовки для CORS |
| `APP_COOKIE_SECURE` | `false` | Флаг Secure у cookie; для HTTPS задаётся `true` |
| `APP_SESSION_TTL` | `24h` | Срок жизни сессии |
| `APP_SHUTDOWN_TIMEOUT` | `10s` | Время завершения запросов при остановке |
| `MEDIA_ROOT` | `data/media` | Каталог аудио и изображений |

Если фронтенд и API доступны с одного origin, `APP_ALLOWED_ORIGIN` оставьте пустым. Секреты и локальный `.env` не добавляйте в репозиторий.

## Docker Compose

После изменения кода или миграций пересоберите приложение:

```bash
docker compose up --build -d
```

Проверка версии миграций и логи:

```bash
docker compose run --rm migrate version
docker compose logs migrate
docker compose logs -f server auth
```

Порты меняются через `DOCKER_HTTP_PORT` и `DOCKER_POSTGRES_PORT`. PostgreSQL хранится в именованном volume, медиа — в каталоге `media/`, подключённом к контейнеру. Подробности — в [инструкции БД](../db/README.md).

Auth использует доверенное внутреннее соединение. В Compose HTTP-сервер отдаёт HTTP- и gRPC-метрики вместе на `server:9091/metrics`. Конфигурация мониторинга переносит этот endpoint на `server:9090/metrics`, откуда его опрашивает Prometheus. Метрики самого Auth доступны на `auth:9092/metrics`.

## Генерация контракта Auth

Из корня репозитория запустите следующие команды с `protoc` 34.1. Каталог `bin` из официального дистрибутива `protoc` и каталог Go-бинарников должны быть в `PATH`.

```text
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.0
protoc -I . --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative auth-microservice/api/auth/v1/auth.proto
```

Сгенерированные `auth.pb.go` и `auth_grpc.pb.go` хранятся рядом с контрактом. Если `protoc` не находит стандартные импорты Google, передайте дополнительный `-I` с путём к каталогу `include` из дистрибутива.

## Проверки перед PR

```bash
gofmt -l .
go build ./...
go vet ./...
go test ./...
```


## Границы сервисов

Сценарии описывают интерфейсы хранилищ и получают обработчик событий через `pkg/events`. В HTTP-приложении остаются учётные данные, каталог, избранное, медиа и плейлисты. Для обращения к другим процессам используются контракты gRPC из `api`. Проверка импортов выполняется командой `go test ./tests/architecture`. В проекте общий Go-модуль, общие типы, одна схема PostgreSQL и общий том файлов.

## JSON

Для новых HTTP-структур добавляйте `//easyjson:json` и запускайте `go generate ./internal/delivery/...`. Команда обновляет файлы `*_easyjson.go`, которые нужно включать в коммит. CI проверяет повторную генерацию. Для авторизации сохранён совместимый разбор нестандартного регистра ключей и ошибок типов.

## Доступ к плейлисту по ссылке

В ответе `GET /api/v1/playlists/{id}` владелец всегда получает логическое поле `is_shared`. Значение `true` означает, что ссылка активна. До публикации и после отзыва возвращается `false`. Такое же поле есть в полных ответах создания, редактирования, изменения состава треков и в объекте `playlist` при импорте. Токен возвращает только запрос на создание ссылки. Форматы карточек списка и публичного просмотра не меняются.

Примените миграции до версии `000017` и обновите права через `db/admin/grants.sql` при использовании отдельных ролей. Миграция `000017` создаёт таблицу `playlist_share` в базах, которые при обновлении из `dev` пропустили версию 9. Существующие ссылки сохраняются. Владелец с сессией и CSRF-токеном вызывает `POST /api/v1/playlists/{id}/share`. Ответ содержит `share_token`. Повторный запрос возвращает тот же токен. Фронтенд формирует ссылку `/shared/playlists/{token}`.

Публичный `GET /api/v1/shared/playlists/{token}` возвращает актуальные данные и опубликованные треки в порядке плейлиста. Если есть обложка, поле `cover_url` ведёт на `GET /api/v1/shared/playlists/{token}/cover`. Любой обладатель ссылки может читать плейлист до отзыва доступа. Не записывайте полный URL в журналы прокси.

Владелец вызывает `DELETE /api/v1/playlists/{id}/share` с защитой CSRF. После ответа 204 оба публичных адреса возвращают 404. При следующей публикации создаётся новый токен. Удаление плейлиста удаляет и ссылку.
