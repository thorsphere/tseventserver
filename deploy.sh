#!/usr/bin/env bash

# Required Notice: Copyright (c) 2026 thorsphere (https://thorsphere.com)
#
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
# Use is governed by the PolyForm Noncommercial License 1.0.0 that can be
# found in the LICENSE.md file. Any use not permitted by the license requires a separate license.

# Exit immediately if a command exits with a non-zero status
set -euo pipefail

# 1. CONFIGURATION
: "${PROJECT_ID:?Must set PROJECT_ID}"
: "${SERVICE_NAME:?Must set SERVICE_NAME}"
REGION="${REGION:-us-east4}"

echo "Starting deployment for '$SERVICE_NAME' in region '$REGION'..."

# 2. DEPLOYMENT
gcloud run deploy "$SERVICE_NAME" \
  --source . \
  --region "$REGION" \
  --project "$PROJECT_ID" \
  --allow-unauthenticated \
  --update-env-vars="GOOGLE_CLOUD_PROJECT=$PROJECT_ID" \
  --update-secrets="API_TOKEN=tseventserver_api_token:latest" \
  --startup-probe="httpGet.path=/events/healthz" \
  --liveness-probe="httpGet.path=/events/healthz"

echo "Fetching final service URL..."
SERVICE_URL=$(gcloud run services describe "$SERVICE_NAME" \
  --region "$REGION" \
  --project "$PROJECT_ID" \
  --format='value(status.url)')

# Ensure Firestore database exists (idempotent operation)
echo "Ensuring Firestore database 'eventdb' exists..."
if ! gcloud firestore databases describe --database=eventdb --project="$PROJECT_ID" &>/dev/null; then
    echo "Database 'eventdb' does not exist. Creating..."
    gcloud firestore databases create \
      --database=eventdb \
      --location="$REGION" \
      --project="$PROJECT_ID" \
      --type=firestore-native
else
    echo " ↳ Database 'eventdb' already exists, skipping."
fi

echo -e "\n✅ Deployment successful! Service URL is: $SERVICE_URL\n"

# 3. NEXT STEPS
echo "Set API_BEARER_KEY privately to the deployed token before running the smoke test:"
echo "./smoke_test.sh \"$SERVICE_URL\""
