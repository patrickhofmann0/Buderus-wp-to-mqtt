#!/usr/bin/env bash
# Listet alle Signale unter /signals auf und fragt deren Werte ab (nur lesend).
# Die Liste hängt von der Anlage ab und steht deshalb nicht in buderus.yml.
#
# Nutzung:
#   ./scripts/probe-signals.sh                          # liest BUDERUS_HOST/BUDERUS_TOKEN aus .env
#   ./scripts/probe-signals.sh | tee probe-signals.txt  # Ergebnis zusätzlich in Datei speichern
#   ./scripts/probe-signals.sh 'HC|Flow'                # nur passende Signale (grep -Ei)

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
FILTER="${1-}"

if ! command -v jq >/dev/null 2>&1; then
  echo "Fehler: jq ist nicht installiert." >&2
  exit 1
fi

# fetch gibt den Antwortinhalt und in der letzten Zeile den HTTP-Status aus.
fetch() {
  curl --silent --insecure --max-time 15 \
    --header "Authorization: Bearer ${BUDERUS_TOKEN}" \
    --write-out '\n%{http_code}' \
    "https://${BUDERUS_HOST}:${BUDERUS_PORT}$1" || printf '\n000'
}

response=$(fetch /signals)
status="${response##*$'\n'}"
if [[ "$status" != "200" ]]; then
  echo "Fehler: GET /signals lieferte Status $status." >&2
  exit 1
fi

mapfile -t paths < <(
  printf '%s\n' "${response%$'\n'*}" \
    | jq -r '.references[].id' \
    | { grep -Ei -- "$FILTER" || true; } \
    | sort -u
)

declare -A counts=()

for path in "${paths[@]}"; do
  response=$(fetch "$path")
  status="${response##*$'\n'}"
  counts[$status]=$(( ${counts[$status]:-0} + 1 ))

  if [[ "$status" == "200" ]]; then
    summary=$(printf '%s\n' "${response%$'\n'*}" \
      | jq -c '{value, values, unit: (.unitOfMeasure // .unit)} | with_entries(select(.value != null))' \
      | cut -c1-300) || summary="(Antwort nicht lesbar)"
    printf '[200] %s  %s\n' "$path" "$summary"
  else
    printf '[%s] %s\n' "$status" "$path"
  fi
done

echo
echo "== Zusammenfassung (${#paths[@]} Signale)"
for status in "${!counts[@]}"; do
  printf '  %s: %d\n' "$status" "${counts[$status]}"
done | sort
