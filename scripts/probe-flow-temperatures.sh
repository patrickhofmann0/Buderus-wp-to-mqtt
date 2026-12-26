#!/usr/bin/env bash
# Zeigt die ungekürzten Antworten der Vorlauf-Signale je Heizkreis (nur lesend).
#
# Nutzung:
#   ./scripts/probe-flow-temperatures.sh  # liest BUDERUS_HOST/BUDERUS_TOKEN aus .env

set -euo pipefail

cd "$(dirname "$0")/.."

if [[ -f .env ]]; then
  set -a
  # shellcheck disable=SC1091
  source .env
  set +a
fi

: "${BUDERUS_HOST:?BUDERUS_HOST is not set}"
: "${BUDERUS_TOKEN:?BUDERUS_TOKEN is not set}"
BUDERUS_PORT="${BUDERUS_PORT:-9443}"

for signal in SC.HC1.FlowTempSetp SC.HC2.FlowTempSetp HC2MOD.FlowTemp; do
  path="/signals/$signal"
  response=$(curl --silent --insecure --max-time 15 \
    --header "Authorization: Bearer ${BUDERUS_TOKEN}" \
    --write-out '\n%{http_code}' \
    "https://${BUDERUS_HOST}:${BUDERUS_PORT}${path}" || printf '\n000')
  printf '[%s] %s  %s\n' "${response##*$'\n'}" "$path" "${response%$'\n'*}"
done
