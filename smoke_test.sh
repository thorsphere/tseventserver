#!/usr/bin/env bash

# Required Notice: Copyright (c) 2026 thorsphere (https://thorsphere.com)
#
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
# Use is governed by the PolyForm Noncommercial License 1.0.0 that can be
# found in the LICENSE.md file. Any use not permitted by the license requires a separate license.

# Exit immediately if a command exits with a non-zero status
set -euo pipefail

# Check if jq is installed (required for JSON validation)
if ! command -v jq &> /dev/null; then
    echo "❌ Error: 'jq' is not installed. Please install it to run this script."
    exit 1
fi

# Ensure a URL was passed as an argument
if [ "$#" -lt 1 ]; then
    echo "Usage: $0 <SERVICE_URL>"
    echo "Example: $0 https://eventserver-12345.us-east4.run.app"
    echo "Local:   $0 http://localhost:8080"
    exit 1
fi

# Strip trailing slash from URL if present (e.g. from copy-pasting)
SERVICE_URL="${1%/}"
API_BEARER_KEY="${API_BEARER_KEY:-all-your-base-are-belong-to-us}" 

echo -e "Testing against Service URL: $SERVICE_URL (read-only smoke test)\n"

# 1. SMOKE TEST: GET & HEAD (Health probe, unauthenticated)
echo "Testing API: GET /events/healthz..."
HEALTH_STATUS=$(curl -s -o /dev/null -w "%{http_code}" -X GET "$SERVICE_URL/events/healthz")
if [ "$HEALTH_STATUS" -eq 200 ]; then
    echo "   ↳ Success! HTTP Status: $HEALTH_STATUS"
else
    echo "   ↳ ❌ Failed! HTTP Status: $HEALTH_STATUS"
    exit 1
fi

echo "Testing API: HEAD /events/healthz..."
HEAD_STATUS=$(curl -s -o /dev/null -w "%{http_code}" -I "$SERVICE_URL/events/healthz")
if [ "$HEAD_STATUS" -eq 200 ]; then
    echo "   ↳ Success! HTTP Status: $HEAD_STATUS"
else
    echo "   ↳ ❌ Failed! HTTP Status: $HEAD_STATUS"
    exit 1
fi

# 2. SMOKE TEST: Auth enforcement (unauthenticated request rejected)
echo -e "\nTesting API: GET /events/retrieve (unauthenticated -> expect 401)..."
UNAUTH_STATUS=$(curl -s -o /dev/null -w "%{http_code}" -X GET "$SERVICE_URL/events/retrieve")
if [ "$UNAUTH_STATUS" -eq 401 ]; then
    echo "   ↳ Success! HTTP Status: $UNAUTH_STATUS"
else
    echo "   ↳ ❌ Failed! Expected 401, got HTTP Status: $UNAUTH_STATUS"
    exit 1
fi

# 3. SMOKE TEST: POST /events/ingest with empty array (no database writes)
echo -e "\nTesting API: POST /events/ingest (empty array, no DB write)..."
INGEST_STATUS=$(curl -s -o /dev/null -w "%{http_code}" -X POST "$SERVICE_URL/events/ingest" \
     -H "Content-Type: application/json" \
     -H "Authorization: Bearer $API_BEARER_KEY" \
     -d '[]')
if [ "$INGEST_STATUS" -eq 200 ]; then
    echo "   ↳ Success! HTTP Status: $INGEST_STATUS"
else
    echo "   ↳ ❌ Failed! Expected 200, got HTTP Status: $INGEST_STATUS"
    exit 1
fi

# 4. SMOKE TEST: POST /events/ingest with invalid JSON (expect 400, no DB write)
echo -e "\nTesting API: POST /events/ingest (invalid JSON -> expect 400)..."
BAD_JSON_STATUS=$(curl -s -o /dev/null -w "%{http_code}" -X POST "$SERVICE_URL/events/ingest" \
     -H "Content-Type: application/json" \
     -H "Authorization: Bearer $API_BEARER_KEY" \
     -d '{invalid')
if [ "$BAD_JSON_STATUS" -eq 400 ]; then
    echo "   ↳ Success! HTTP Status: $BAD_JSON_STATUS"
else
    echo "   ↳ ❌ Failed! Expected 400, got HTTP Status: $BAD_JSON_STATUS"
    exit 1
fi

# 5. SMOKE TEST: GET /events/retrieve (verifies auth + live Firestore query)
echo -e "\nTesting API: GET /events/retrieve (authenticated read)..."
TMP_BODY=$(mktemp)
trap 'rm -f "$TMP_BODY"' EXIT

RETRIEVE_STATUS=$(curl -s -o "$TMP_BODY" -w "%{http_code}" -X GET \
     "$SERVICE_URL/events/retrieve?from=2026-05-01T00:00:00Z&to=2026-05-31T23:59:59Z" \
     -H "Authorization: Bearer $API_BEARER_KEY")

if [ "$RETRIEVE_STATUS" -ne 200 ]; then
    echo "   ↳ ❌ Failed! Expected 200, got HTTP Status: $RETRIEVE_STATUS"
    echo "Response was: $(cat "$TMP_BODY")"
    exit 1
fi

if jq -e 'type == "array"' "$TMP_BODY" > /dev/null 2>&1; then
    EVENT_COUNT=$(jq 'length' "$TMP_BODY")
    echo "   ↳ Success! HTTP Status: $RETRIEVE_STATUS (valid JSON array, $EVENT_COUNT events)"
    echo -e "\n✅ Read-only smoke test passed completely!"
else
    echo "   ↳ ❌ API did not return a valid JSON array!"
    echo "Response was: $(cat "$TMP_BODY")"
    exit 1
fi
