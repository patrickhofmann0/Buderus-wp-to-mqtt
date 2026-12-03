#!/usr/bin/env bash
# Integrationstests: startet den Stack aus docker-compose.dev.yml, prüft MQTT und Web (checker)
# und die Weboberfläche im Browser (browser). Bei Fehlern werden die Logs der App ausgegeben.
set -euo pipefail

cd "$(dirname "$0")"
compose=(docker compose -f ../docker-compose.dev.yml)

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    "${compose[@]}" logs buderus2mqtt mock-gateway || true
  fi
  "${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
  exit "$status"
}
trap cleanup EXIT

"${compose[@]}" up -d --build buderus2mqtt
"${compose[@]}" run --rm --build checker
"${compose[@]}" run --rm --build browser
