# Шпаргалка для защиты РК2 — 2une

## 1. API на одном домене с фронтендом (5 баллов)

**Что сказать.** Nginx принимает HTTPS-запросы на `2une.duckdns.org`. Фронтенд раздаётся из `/var/www/navse200`, а все запросы с префиксом `/api/` проксируются в Go API на `127.0.0.1:8080`. Браузер может обращаться к API по относительным URL, например `/api/v1/home`, в рамках одного origin (схема, домен и порт совпадают).

**Что показать.** [deploy/nginx/2une.conf](deploy/nginx/2une.conf) содержит такой блок.

```nginx
location /api/ {
    client_max_body_size 3m;
    proxy_pass http://127.0.0.1:8080;
    proxy_buffering off;
}
```

- `proxy_pass` без URI сохраняет путь `/api/v1/home` целиком. Его обрабатывает [routes.go](internal/delivery/handlers/routes.go).
- `try_files $uri $uri/ /index.html` обеспечивает переходы по маршрутам SPA.
- Nginx перенаправляет HTTP на HTTPS, завершает TLS и поддерживает WebSocket через `Upgrade`, `Connection` и `proxy_http_version 1.1`.

**Демонстрация** (PowerShell).

```powershell
curl.exe -I https://2une.duckdns.org/
curl.exe -i https://2une.duckdns.org/api/v1/home
curl.exe -i https://2une.duckdns.org/health
```

Для главной ожидаем HTML, для `/api/v1/home` — `200` и `application/json`. Same-origin запросы не требуют CORS-разрешения браузера и позволяют передавать сессионную cookie `session_id`.

## 2. Покрытие тестами (5 баллов)

**Что сказать.** Покрытие по сохранённому отчёту составляет **71,3% (2874 из 4029 операторов)** при требовании 60%. Go измеряет покрытие исполняемых операторов. Тесты лежат рядом с кодом в `*_test.go`.

- Unit-тесты проверяют бизнес-логику и ошибки, например [тесты комнат](internal/usecase/partyroom/usecase_test.go).
- HTTP-тесты используют `httptest` и проверяют статусы и содержимое ответов, например [тесты авторизации](internal/delivery/handlers/auth_gomock_test.go).
- GoMock подменяет зависимости usecase, sqlmock позволяет проверять SQL-запросы без БД. Интеграционные тесты используют отдельный PostgreSQL через `TEST_POSTGRES_DSN`.

**Демонстрация** из корня проекта в PowerShell.

```powershell
go test ./... '-coverpkg=./...' '-coverprofile=cover.out'
Get-Content cover.out | Where-Object { $_ -notmatch '/mocks/|/mock_[^/]*\.go|_easyjson\.go:|/[^/]*\.pb\.go:' } | Set-Content -Encoding ascii cover.nomocks.out
go tool cover '-func=cover.nomocks.out' | Select-Object -Last 1
go tool cover '-html=cover.nomocks.out'
```

`-coverpkg=./...` учитывает покрытие кода из других пакетов. Фильтр исключает сгенерированные моки, easyjson и protobuf из числителя и знаменателя. В CI интеграционные тесты включены, поэтому процент может отличаться от локального. Подробнее в [tests/README.md](tests/README.md).

## 3. Автоматический CI/CD (6 баллов)

**Что сказать.** GitHub Actions запускает проверку на push и pull request в `dev` и `main`. После push в `main` успешные `lint` и `test` автоматически запускают `deploy`. После первоначальной настройки сервера каждый релиз выкладывается без ручного входа по SSH.

**Что показать.** [.github/workflows/ci-cd.yml](.github/workflows/ci-cd.yml).

```yaml
deploy:
  if: github.event_name == 'push' && github.ref == 'refs/heads/main'
  needs: [lint, test]
```

1. `lint` запускает golangci-lint с проверками `govet` и `staticcheck`.
2. `test` поднимает PostgreSQL, запускает `go generate ./internal/delivery/...`, проверяет актуальность генерации, собирает проект, запускает `go test` и публикует отфильтрованное покрытие в Summary.
3. `deploy` собирает четыре бинарника под Linux amd64 (`server-linux`, `auth-linux`, `artist-linux`, `users-linux`), упаковывает их в архив и автоматически передаёт серверу по SSH.
4. [scripts/deploy.sh](scripts/deploy.sh) проверяет архив и версию релиза, применяет миграции или проверяет совместимость схемы, сохраняет предыдущие бинарники и обновляет текущие в `/var/opt/music`.
5. Скрипт перезапускает четыре службы systemd (`navse200-auth`, `navse200-artist`, `navse200-users`, `navse200-api`), проверяет их состояние и `/health`. Actions дополнительно проверяет публичный `/api/v1/home` на `200` и JSON.

**Как доказать на защите.** Открыть GitHub → Actions → CI/CD → успешный запуск для `main`. Показать зелёные jobs `lint`, `test`, `deploy`, шаг `Deploy backend` и `Check public API`. Затем открыть API на публичном домене.

SSH-ключ и `known_hosts` передаются через GitHub Secrets, параметры сервера — через переменные окружения `production`. Сервер разрешает ключу CI запускать скрипт выкладки. `concurrency` в Actions и `flock` в скрипте защищают от одновременных релизов. Настройка описана в [deploy/README.md](deploy/README.md).

## 4. EasyJSON (4 балла)

**Что сказать.** `github.com/mailru/easyjson` генерирует код сериализации Go-структур в JSON и обратного преобразования. Сгенерированные методы работают с известными полями структуры и обходятся без рефлексии для их разбора. Генератор закреплён в `go.mod` (`v0.9.1`) и запускается через `go generate`.

**Что показать.** В [home/response.go](internal/delivery/handlers/home/response.go) объявлена директива и помечен тип ответа главной страницы.

```go
//go:generate go run github.com/mailru/easyjson/easyjson -pkg -output_filename home_easyjson.go .

//easyjson:json
type homeResponse struct {
    Tracks  []TrackResponse  `json:"tracks"`
    Artists []ArtistResponse `json:"artists"`
    Albums  []AlbumResponse  `json:"albums"`
}
```

- Результат генерации — [home_easyjson.go](internal/delivery/handlers/home/home_easyjson.go) с методами `MarshalEasyJSON`, `UnmarshalEasyJSON`, `MarshalJSON`, `UnmarshalJSON`.
- [response.WriteJSON](internal/delivery/response/response.go) вызывает `easyjson.Marshal`, когда тип реализует `easyjson.Marshaler`. Для остальных типов используется `encoding/json`.
- [listening/handler.go](internal/delivery/handlers/listening/handler.go) вызывает `easyjson.UnmarshalFromReader`, преобразуя тело запроса в Go-структуру. В [auth/request.go](internal/delivery/handlers/auth/request.go) используется `easyjson.Unmarshal` с сохранением совместимости с `encoding/json`.

После добавления поля или нового файла с помеченным `//easyjson:json` типом в существующем пакете достаточно выполнить следующие команды.

```powershell
go generate ./internal/delivery/...
git status --short
go test ./...
```

Директива `-pkg` обрабатывает весь пакет, поэтому отдельную команду для каждого файла писать не нужно. Для нового пакета достаточно один раз добавить аналогичную директиву `//go:generate` с собственным именем выходного файла. Сгенерированные файлы коммитятся вместе со структурами, CI повторяет генерацию и проверяет чистоту `internal/delivery`. При подсчёте покрытия файлы `*_easyjson.go` исключаются.

## 5. Музыкальная комната

**Что сказать.** Музыкальная комната позволяет авторизованным пользователям слушать музыку вместе. Ведущий управляет воспроизведением и очередью, приглашённые гости добавляют треки и могут удалять свои ожидающие треки. Состояние хранится в PostgreSQL, обновления доставляются по WebSocket. Аудио доступно через отдельный HTTP-эндпоинт `GET /api/v1/tracks/{id}/audio`.

### Архитектура и API

| Уровень | Где показать |
| --- | --- |
| HTTP, проверка данных, роли | [room/handler.go](internal/delivery/handlers/room/handler.go) |
| WebSocket, команды, отправка состояния | [room/socket.go](internal/delivery/handlers/room/socket.go) |
| Бизнес-логика и права | [partyroom/usecase.go](internal/usecase/partyroom/usecase.go), [playback.go](internal/usecase/partyroom/playback.go) |
| Транзакции и SQL | [party_room_repo.go](internal/repository/postgres/party_room_repo.go), [party_room_playback_repo.go](internal/repository/postgres/party_room_playback_repo.go) |
| Уведомления PostgreSQL | [party_room_changes.go](internal/repository/postgres/party_room_changes.go), [миграция 16](db/migrations/000016_party_room_notifications.up.sql) |

Все маршруты комнаты начинаются с `/api/v1/rooms`.

| Метод и путь | Назначение |
| --- | --- |
| `GET /api/v1/rooms/current` | Текущая комната пользователя и его роль |
| `POST /api/v1/rooms` | Создание комнаты по `title`, ответ с `id` |
| `GET /api/v1/rooms/{id}/host` | Состояние ведущего, включая `invite` |
| `POST /api/v1/rooms/{id}/join` | Вступление по `invite` |
| `GET /api/v1/rooms/{id}` | Текущее состояние комнаты |
| `GET /api/v1/rooms/{id}/history` | История проигранных треков |
| `GET /api/v1/rooms/{id}/playlist` | Название и уникальные ID треков для сохранения плейлиста |
| `GET /api/v1/rooms/{id}/socket?role=host` или `guest` | WebSocket для команд и обновлений |

### Как синхронизируется состояние

1. Клиент подключается к `wss://2une.duckdns.org/api/v1/rooms/{id}/socket?role=guest` (либо `host`). Сервер проверяет сессию, `Origin` и право доступа к комнате, затем отправляет полный снимок состояния (snapshot).
2. Клиент отправляет JSON-команду с `request_id`, например добавление трека с `action: "add"`, `track` (UUID трека) и `item` (UUID элемента очереди). Сервер отвечает с тем же `request_id`, состоянием или ошибкой.
3. Usecase выполняет изменение в транзакции. `SELECT ... FOR UPDATE` блокирует строку комнаты на время изменения, поэтому параллельные команды не приводят к потерянным обновлениям. Чтение снимка выполняется в `REPEATABLE READ`.
4. Триггер PostgreSQL вызывает `pg_notify('music_room_change', NEW.id::text)` при изменении ревизии, закрытии комнаты или смене срока lease. Уведомление доставляется после commit.
5. `PartyRoomChanges` слушает `LISTEN music_room_change` через отдельное соединение с БД и сигнализирует подписчикам нужной комнаты через Go-каналы. WebSocket заново читает полный snapshot и отправляет его клиентам без `request_id`. После переподключения отправляется актуальный snapshot.

### Очередь, проигрыватель и защита от гонок

- `music_room` хранит владельца, приглашение, `revision`, `playing`, время окончания комнаты, lease, `playback_position_ms` и `playback_updated_at`. `music_room_member` хранит участников, `music_room_queue` — элементы очереди, автора, позицию и статус (`queued`, `current`, `played`, `removed`). Схема создаётся миграциями [11–16](db/migrations/).
- Ведущий посылает `control` с операциями `heartbeat`, `playback` (play/pause и позиция), `next`, `previous`, `reorder`, `remove`. Отдельные команды `rename` и `close` также доступны ведущему. Гость использует `add`, `remove`, `leave`. Команда `ping` поддерживает соединение и проверку сессии.
- Для управления воспроизведением используется **lease на 25 секунд**, который ведущий продлевает `heartbeat`. При попытке управления из другой вкладки сервер возвращает `room_player_busy`. После истечения lease snapshot показывает `host_online=false`, `playing=false`.
- Позиция рассчитывается в БД из сохранённых миллисекунд и времени с последней актуализации, пока `playing=true`, с учётом срока lease. В snapshot приходят текущий трек, `playing`, `position_ms` и очередь для синхронизации клиентов.
- `revision` используется при перестановке очереди, `Expected` — ID ожидаемого текущего элемента при командах воспроизведения. Если состояние успело измениться, сервер возвращает `409`. Повторный `add` с тем же `item` для комнаты идемпотентен.
- Лимиты (в [usecase.go](internal/usecase/partyroom/usecase.go) и [миграции 11](db/migrations/000011_party_rooms.up.sql)) — одна открытая комната на владельца, 12 часов жизни комнаты, до 150 гостей, до 100 треков в ожидании, до 3000 элементов всего, пауза 2 секунды между добавлениями гостя.
- Все маршруты комнаты защищены сессионной cookie `session_id`; `POST` требует CSRF-токен (`X-CSRF-Token`). У WebSocket проверяется `Origin`, а сессия повторно проверяется при командах. Приглашение доступно ведущему, для гостя проверяется членство в БД. JSON-сообщения комнаты используют `encoding/json` и `websocket.JSON`.

### Демонстрация комнаты на защите

1. Открыть сайт под ведущим, создать комнату, скопировать приглашение.
2. Открыть приглашение во втором браузерном профиле под другим аккаунтом; добавить трек от гостя. Показать, что очередь ведущего обновилась.
3. Из аккаунта ведущего включить музыку, переключить трек или переставить очередь. Показать обновления у гостя. В DevTools → Network → WS открыть `/socket?role=...` и показать кадры команд и snapshot.
4. Закрыть комнату и показать, как гость получает `room_closed`.

Тесты для быстрого показа.

```powershell
go test ./internal/usecase/partyroom ./internal/delivery/handlers/room -v
# При настроенном TEST_POSTGRES_DSN:
go test ./internal/repository/postgres -run TestPartyRoom -v
```

Интеграционные сценарии находятся в [party_room_integration_test.go](internal/repository/postgres/party_room_integration_test.go) и [party_room_transport_test.go](internal/repository/postgres/party_room_transport_test.go), включая жизненный цикл комнаты, перестановку очереди, историю, HTTP и WebSocket с уведомлениями из PostgreSQL.
