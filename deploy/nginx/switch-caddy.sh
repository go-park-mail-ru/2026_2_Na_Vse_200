#!/usr/bin/env bash
set -euo pipefail

config=/etc/caddy/Caddyfile
upstream=http://127.0.0.1:8088

curl -fsS --max-time 10 -o /dev/null "$upstream/"
response=$(curl -fsS --max-time 10 -o /dev/null -w '%{http_code} %{content_type}' "$upstream/api/v1/home")
if [[ "$response" != '200 application/json' && "$response" != '200 application/json;'* ]]; then
    echo "Expected JSON from Nginx, got: $response" >&2
    exit 1
fi

candidate=$(mktemp "${config}.nginx.XXXXXX")
trap 'rm -f -- "$candidate"' EXIT
if ! awk '
    /^[[:space:]]*handle \/api\/\* \{[[:space:]]*$/ { api_line = NR + 1 }
    NR == api_line && /^[[:space:]]*reverse_proxy 127\.0\.0\.1:8080[[:space:]]*\{/ {
        sub(/127\.0\.0\.1:8080/, "127.0.0.1:8088")
        api_changed++
    }
    /^[[:space:]]*root \* \/var\/www\/navse200[[:space:]]*$/ {
        sub(/root \* \/var\/www\/navse200/, "reverse_proxy 127.0.0.1:8088")
        print
        if (getline <= 0 || $0 !~ /^[[:space:]]*try_files \{path\} \/index\.html[[:space:]]*$/) exit 1
        if (getline <= 0 || $0 !~ /^[[:space:]]*file_server[[:space:]]*$/) exit 1
        frontend_changed++
        next
    }
    { print }
    END { if (api_changed != 1 || frontend_changed != 1) exit 1 }
' "$config" > "$candidate"; then
    echo 'The Caddy routes differ from the expected configuration. Review the current Caddyfile.' >&2
    exit 1
fi

caddy validate --config "$candidate" --adapter caddyfile
backup=$(mktemp "${config}.pre-nginx.XXXXXX")
cp -p -- "$config" "$backup"
chown --reference="$config" "$candidate"
chmod --reference="$config" "$candidate"
mv -fT -- "$candidate" "$config"

if ! systemctl reload caddy; then
    cp -p -- "$backup" "$config"
    systemctl reload caddy
    exit 1
fi

echo "Caddy now routes the frontend and /api/ through Nginx. Backup: $backup"
