#!/usr/bin/env bash
# Seed script: creates a host, service, and HTTP active check against httpbin.org
# Usage: ./scripts/seed-active-check.sh [BASE_URL]
#
# Requires: curl, jq

set -euo pipefail

BASE="${1:-http://localhost:8080}"
API="$BASE/api/v1"

echo "==> Seeding against $API"

# 1. Create host (or reuse if exists)
echo "--- Creating host 'httpbin'..."
HOST_RESP=$(curl -sf "$API/hosts" -H 'Content-Type: application/json' \
  -d '{"hostname":"httpbin.org","display_name":"HTTPBin","description":"Public HTTP test service","tags":"[\"test\",\"external\"]"}' 2>/dev/null) || true

if [ -z "$HOST_RESP" ]; then
  echo "    Host may already exist, fetching..."
  HOST_ID=$(curl -sf "$API/hosts" | jq -r '.[] | select(.hostname=="httpbin.org") | .id')
else
  HOST_ID=$(echo "$HOST_RESP" | jq -r '.id')
fi

if [ -z "$HOST_ID" ] || [ "$HOST_ID" = "null" ]; then
  echo "ERROR: Could not create or find host. Aborting."
  exit 1
fi
echo "    Host ID: $HOST_ID"

# 2. Create service (or reuse if exists)
echo "--- Creating service 'http-check'..."
SVC_RESP=$(curl -sf "$API/services" -H 'Content-Type: application/json' \
  -d '{"name":"http-check","type":"active","category":"monitoring","display_name":"HTTP Check","check_interval":300,"config":"{}","enabled":true}' 2>/dev/null) || true

if [ -z "$SVC_RESP" ]; then
  echo "    Service may already exist, fetching..."
  SVC_ID=$(curl -sf "$API/services" | jq -r '.[] | select(.name=="http-check") | .id')
else
  SVC_ID=$(echo "$SVC_RESP" | jq -r '.id')
fi

if [ -z "$SVC_ID" ] || [ "$SVC_ID" = "null" ]; then
  echo "ERROR: Could not create or find service. Aborting."
  exit 1
fi
echo "    Service ID: $SVC_ID"

# 3. Create active check
echo "--- Creating active check: HTTP GET https://httpbin.org/get ..."
AC_RESP=$(curl -sf "$API/active-checks" -H 'Content-Type: application/json' \
  -d "{
    \"host_id\": $HOST_ID,
    \"service_id\": $SVC_ID,
    \"plugin_type\": \"http\",
    \"target\": \"https://httpbin.org/get\",
    \"check_interval\": 60,
    \"timeout\": 10,
    \"conditions\": \"Status == 200\",
    \"config\": {\"method\": \"GET\"},
    \"enabled\": true
  }")

AC_ID=$(echo "$AC_RESP" | jq -r '.id')
echo "    Active Check ID: $AC_ID"

# 4. Trigger the check immediately
echo "--- Triggering check..."
curl -sf -X POST "$API/active-checks/$AC_ID/trigger" | jq .

echo ""
echo "==> Done! Check $BASE/active-checks/$AC_ID for results."
echo "    The scheduler will also run this check every 60 seconds."
