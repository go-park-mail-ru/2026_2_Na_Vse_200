#!/usr/bin/env bash
set -euo pipefail

config=/etc/caddy/Caddyfile
if grep -Eq '^[[:space:]]*(https://)?2une\.duckdns\.org([[:space:]{,]|$)' "$config"; then
    echo '2une.duckdns.org is already configured. Check the Caddy service logs for certificate issuance.'
    exit 0
fi

candidate=$(mktemp "${config}.site.XXXXXX")
trap 'rm -f -- "$candidate"' EXIT
cat -- "$config" > "$candidate"
cat >> "$candidate" <<'CADDY'

2une.duckdns.org {
    encode zstd gzip

    @admin path /admin /admin/*
    handle @admin {
        reverse_proxy 127.0.0.1:8080
    }

    handle /api/* {
        reverse_proxy 127.0.0.1:8088 {
            flush_interval -1
        }
    }

    handle {
        reverse_proxy 127.0.0.1:8088
    }
}
CADDY

caddy validate --config "$candidate" --adapter caddyfile
backup=$(mktemp "${config}.pre-site.XXXXXX")
cp -p -- "$config" "$backup"
chown --reference="$config" "$candidate"
chmod --reference="$config" "$candidate"
mv -fT -- "$candidate" "$config"

if ! systemctl reload caddy; then
    cp -p -- "$backup" "$config"
    systemctl reload caddy
    exit 1
fi

echo "Added 2une.duckdns.org. Caddy will request its TLS certificate. Backup: $backup"
