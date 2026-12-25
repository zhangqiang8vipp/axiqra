#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

if [ ! -f .env.prod ]; then
  echo "ERROR: .env.prod not found. Copy .env.prod.example to .env.prod and set strong passwords first." >&2
  exit 1
fi

echo "==> Building and starting AXIQRA Go + PostgreSQL 18.7 ParadeDB + Caddy..."
docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --build

echo "==> Waiting for axiqra-engine health..."
for i in $(seq 1 30); do
  if docker exec axiqra-engine /usr/local/bin/axiqra-engine doctor --quiet 2>/dev/null; then
    echo "==> axiqra-engine is healthy!"
    docker exec axiqra-engine wget -qO- http://127.0.0.1:8080/readyz || true
    echo ""
    exit 0
  fi
  sleep 2
done

echo "ERROR: axiqra-engine did not become healthy in time." >&2
docker compose --env-file .env.prod -f docker-compose.prod.yml logs --tail=50 engine
exit 1
