#!/usr/bin/env bash
# Popula a API com dados de demonstração via POST /events.
#
#   ./scripts/seed.sh                       # usa http://localhost:8080
#   API_URL=http://localhost:8080 ./scripts/seed.sh
#
# É idempotente: os event_id são fixos, então rodar de novo devolve 409 para os
# eventos que já existem (contado como "já existia") em vez de duplicar dados.
set -euo pipefail

API_URL="${API_URL:-http://localhost:8080}"

created=0; existed=0; failed=0

# Envia um corpo JSON e classifica a resposta pelo status HTTP.
post() {
  local body="$1" status
  status=$(curl -s -o /dev/null -w '%{http_code}' -X POST "${API_URL}/events" \
    -H 'Content-Type: application/json' --data "$body") || status=000
  case "$status" in
    201) created=$((created + 1)) ;;
    409) existed=$((existed + 1)) ;;
    *)   failed=$((failed + 1)); echo "  falhou (HTTP ${status}): ${body}" >&2 ;;
  esac
}

echo "Aguardando a API em ${API_URL}/health ..."
for _ in $(seq 1 30); do
  curl -sf "${API_URL}/health" >/dev/null && break
  sleep 1
done
curl -sf "${API_URL}/health" >/dev/null || { echo "API indisponível" >&2; exit 1; }

# --- Eventos válidos: n | developer_id | tool | quantity | cost_usd | timestamp ---
# 3 pessoas, 3 ferramentas, novembro e dezembro de 2026.
while IFS='|' read -r n dev tool qty cost ts; do
  [ -z "$n" ] && continue
  id=$(printf '00000000-0000-4000-8000-%012d' "$n")
  post "{\"event_id\":\"${id}\",\"developer_id\":\"${dev}\",\"tool\":\"${tool}\",\"quantity\":${qty},\"cost_usd\":${cost},\"timestamp\":\"${ts}\"}"
done <<'DATA'
1|dev-ana|devin|12.5|28.13|2026-12-15T10:30:00Z
2|dev-ana|devin|4|9.00|2026-12-16T14:05:00Z
3|dev-ana|copilot|150|6.00|2026-12-10T09:12:00Z
4|dev-ana|copilot|220|8.80|2026-12-17T11:40:00Z
5|dev-ana|bedrock|152000|58.08|2026-12-12T16:20:00Z
6|dev-ana|bedrock|98000|37.45|2026-12-18T08:55:00Z
7|dev-ana|devin|8|18.00|2026-11-20T13:00:00Z
8|dev-ana|copilot|310|12.40|2026-11-05T10:10:00Z
9|dev-bruno|devin|2.0|4.50|2026-12-15T10:30:00Z
10|dev-bruno|copilot|15|0.60|2026-12-15T09:12:00Z
11|dev-bruno|bedrock|45000|17.10|2026-12-03T19:45:00Z
12|dev-bruno|copilot|480|19.20|2026-11-28T15:30:00Z
13|dev-bruno|devin|6.5|14.63|2026-11-14T09:00:00Z
14|dev-carla|bedrock|310000|118.40|2026-12-08T12:00:00Z
15|dev-carla|bedrock|205000|78.30|2026-12-19T17:25:00Z
16|dev-carla|copilot|95|3.80|2026-12-01T10:00:00Z
17|dev-carla|devin|20|45.00|2026-12-20T09:30:00Z
18|dev-carla|devin|11|24.75|2026-11-11T11:11:00Z
DATA

echo "Eventos válidos: ${created} criados, ${existed} já existiam, ${failed} com falha."

# --- Eventos inválidos: mostram o 400 com todos os erros de cada um ---
invalid() {
  echo
  echo "Inválido: $1"
  curl -s -w '\nHTTP %{http_code}\n' -X POST "${API_URL}/events" \
    -H 'Content-Type: application/json' --data "$2"
}
invalid "tool desconhecida e quantity zero" \
  '{"event_id":"00000000-0000-4000-8000-000000000101","developer_id":"dev-ana","tool":"chatgpt","quantity":0,"cost_usd":1,"timestamp":"2026-12-15T10:30:00Z"}'
invalid "event_id fora do formato UUID, custo negativo e timestamp no futuro" \
  '{"event_id":"nao-e-uuid","developer_id":"dev-bruno","tool":"devin","quantity":1,"cost_usd":-5,"timestamp":"2099-01-01T00:00:00Z"}'
invalid "campos obrigatórios ausentes" \
  '{"developer_id":"dev-carla"}'

[ "$failed" -eq 0 ] || exit 1
