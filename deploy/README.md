# Выкладка 2une

HTTP API, Auth, Artist и Users запускаются через systemd. Бинарники лежат в `/var/opt/music`, PostgreSQL работает на хосте, а Caddy принимает запросы на `80` и `443`. GitHub Actions собирает бинарники для Linux x86_64 и передаёт их на сервер по SSH.

## Первый запуск

1. Установить [scripts/deploy.sh](../scripts/deploy.sh) на сервер как `/usr/local/sbin/navse200-deploy` с владельцем `root` и правами `0755`. Скрипт ожидает архив на stdin.
2. Подготовить на сервере `/etc/navse200/migrate.env` с правами `0600`. Указать `POSTGRES_DSN` для существующей БД и учётной записи, которой разрешено применять миграции. При необходимости отдельно задать `PGPASSWORD`. По умолчанию скрипт запускает `server-linux migrate up` через временную службу systemd. Для текущей рабочей БД с версией `10` и дополнительными таблицами OnlineConf можно указать `NAVSE200_SCHEMA_COMPATIBILITY=8:10` после сверки схемы. Для релиза с миграциями до `8` скрипт тогда требует `version=10 dirty=false` и обновляет только приложение. Перед добавлением новых миграций нужно сверить историю схемы с сервером.
3. Создать отдельный SSH-ключ для GitHub Actions. Добавить его публичную часть в `~ubuntu/.ssh/authorized_keys` отдельной строкой с параметрами `restrict,command="/usr/bin/sudo -n /usr/local/sbin/navse200-deploy"` перед `ssh-ed25519 …`. Эта запись позволяет ключу запускать только скрипт выкладки. Ключ, выданный преподавателем для входа на виртуалку, хранится у команды.
4. Сверить отпечаток ключа SSH-хоста и подготовить соответствующую строку `known_hosts`. В GitHub в `Settings → Environments → production` добавить параметры выкладки.

| Параметр | Значение |
| --- | --- |
| `DEPLOY_HOST` | `161.104.107.92` |
| `DEPLOY_USER` | `ubuntu` |
| `PRODUCTION_URL` | `https://2une.duckdns.org` |
| `DEPLOY_SSH_KEY` (секрет) | Приватная часть отдельного ключа для CI |
| `DEPLOY_KNOWN_HOSTS` (секрет) | Проверенная строка `known_hosts` для сервера |

После слияния в `main` открыть Actions. Успешные `lint` и `test` запускают `deploy`. Скрипт проверяет или обновляет схему БД, заменяет бинарники и перезапускает `navse200-auth`, `navse200-artist`, `navse200-users` и `navse200-api`. GitHub Actions проверяет, что публичный `/api/v1/home` возвращает `200` и JSON. Предыдущие бинарники сохраняются рядом с суффиксом `.previous`. Перед возвратом к предыдущему коду нужно проверить его совместимость со схемой БД.

## Прокси

Nginx читает существующую сборку из `/var/www/navse200` и передаёт `/api/` и `/health` в Go на `127.0.0.1:8080`. [Конфиг](nginx/2une.conf) · [Compose](nginx/compose.yaml).

Скопировать оба файла в один каталог на сервере и проверить Nginx через `127.0.0.1:8088`.

```bash
sudo docker compose run --rm --no-deps nginx nginx -t
sudo docker compose up -d
curl -fsSI http://127.0.0.1:8088/
curl -fsS http://127.0.0.1:8088/health
curl -fsS -D - -o /dev/null http://127.0.0.1:8088/api/v1/home
```

После проверки запустить на сервере [switch-caddy.sh](nginx/switch-caddy.sh) через `sudo bash`. Он сохраняет резервную копию `Caddyfile`, проверяет новый конфиг и направляет через Nginx фронт и `/api/`. Caddy продолжает обслуживать HTTPS, а `/admin` и `/admin/*` по-прежнему идут прямо в Go. После перечитывания проверить снаружи главную, HTTPS с HTTP/2 и JSON на `/api/v1/home`.

Для `2une.duckdns.org` настроена A-запись с IP `161.104.107.92`. Чтобы включить имя на сервере, запустить [enable-site-name.sh](nginx/enable-site-name.sh) через `sudo bash`. Caddy запросит сертификат для имени, а маршруты останутся такими же, как при доступе по IP. После выпуска сертификата проверить `https://2une.duckdns.org/` и `https://2une.duckdns.org/api/v1/home`.
