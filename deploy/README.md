# Выкладка 2une

HTTP API, Auth, Artist и Users запускаются через systemd. Бинарники лежат в `/var/opt/music`, PostgreSQL работает на хосте, а Nginx принимает запросы на `80` и `443`. GitHub Actions собирает бинарники для Linux x86_64 и передаёт их на сервер по SSH.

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

Nginx раздаёт сборку из `/var/www/navse200` и передаёт `/api/`, `/admin` и `/health` в Go на `127.0.0.1:8080`. На порту 443 включён HTTP/2. [Конфиг](nginx/2une.conf) · [Compose](nginx/compose.yaml).

Для `2une.duckdns.org` настроена A-запись на `161.104.107.92`. Сертификат получен через Certbot с помощью webroot `/var/www/navse200`. На работающем стенде этот каталог должен быть доступен по `/.well-known/acme-challenge/`.

```bash
sudo certbot certonly --webroot -w /var/www/navse200 -d 2une.duckdns.org
```

Разместить `2une.conf`, `compose.yaml` и `reload-cert.sh` из `deploy/nginx/` в `/opt/navse200/nginx` на сервере. Проверить конфигурацию перед переключением.

```bash
cd /opt/navse200/nginx
sudo docker compose run --rm --no-deps nginx nginx -t
```

При переходе со старого стенда остановить Caddy, запустить новый Nginx и проверить публичные адреса. Старую конфигурацию из `~/navse200-nginx` можно использовать для возврата к предыдущему прокси, запустив её и Caddy после остановки нового Nginx.

```bash
sudo systemctl stop caddy
sudo docker compose up -d --force-recreate nginx
curl -fsSI --http2 https://2une.duckdns.org/
curl -fsS https://2une.duckdns.org/health
curl -fsS -D - -o /dev/null https://2une.duckdns.org/api/v1/home
```

После проверки отключить автозапуск Caddy и установить обработчик обновления сертификата.

```bash
sudo systemctl disable caddy
sudo install -o root -g root -m 0755 reload-cert.sh /etc/letsencrypt/renewal-hooks/deploy/2une-nginx
sudo systemctl enable --now certbot.timer
sudo certbot renew --dry-run
```
