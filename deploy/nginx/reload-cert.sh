#!/usr/bin/env bash
set -euo pipefail

docker compose -f /opt/navse200/nginx/compose.yaml exec -T nginx nginx -t
docker compose -f /opt/navse200/nginx/compose.yaml exec -T nginx nginx -s reload
