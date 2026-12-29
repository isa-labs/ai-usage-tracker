#!/usr/bin/env bash
# Executado pelo LocalStack quando ele fica pronto (pasta init/ready.d).
# Cria a tabela do DynamoDB; é idempotente (pode rodar mais de uma vez).
#
# Modelagem (detalhes no README):
#   pk (String, partition key)  ex.: DEV#dev-123  |  EVENT#<event_id>
#   sk (String, sort key)       ex.: TS#2026-12-15T10:30:00.000000000Z#<event_id>  |  LOCK
set -euo pipefail

TABLE="${DYNAMODB_TABLE:-usage_events}"

if awslocal dynamodb describe-table --table-name "$TABLE" >/dev/null 2>&1; then
  echo "[init] tabela '$TABLE' já existe"
  exit 0
fi

awslocal dynamodb create-table \
  --table-name "$TABLE" \
  --attribute-definitions AttributeName=pk,AttributeType=S AttributeName=sk,AttributeType=S \
  --key-schema AttributeName=pk,KeyType=HASH AttributeName=sk,KeyType=RANGE \
  --billing-mode PAY_PER_REQUEST >/dev/null

echo "[init] tabela '$TABLE' criada"
