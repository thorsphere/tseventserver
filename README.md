# tseventserver

[![PkgGoDev](https://pkg.go.dev/badge/mod/github.com/thorsphere/tseventserver)](https://pkg.go.dev/mod/github.com/thorsphere/tseventserver)
![GitHub go.mod Go version](https://img.shields.io/github/go-mod/go-version/thorsphere/tseventserver)
![GitHub release (latest by date)](https://img.shields.io/github/v/release/thorsphere/tseventserver)
![GitHub Top Language](https://img.shields.io/github/languages/top/thorsphere/tseventserver)
[![CodeFactor](https://www.codefactor.io/repository/github/thorsphere/tseventserver/badge)](https://www.codefactor.io/repository/github/thorsphere/tseventserver)
![OSS Lifecycle](https://img.shields.io/osslifecycle/thorsphere/tseventserver)

---

**tseventserver** is a Go library and a Cloud Run service for ingesting and
querying economic calendar events. The service uses Google Cloud Firestore
and requires a bearer token for both ingestion and retrieval.

---

## Features

- **Ingestion** – `POST /events/ingest` accepts a size-bounded JSON array of economic
  events (rejecting unknown fields and trailing data) and upserts them into Firestore.
- **Retrieval** – `GET /events/retrieve?from=…&to=…` returns events within a time range,
  secured by a bearer token.
- **Health probe** – `GET` and `HEAD /events/healthz` check the HTTP server
  without querying Firestore.
- **Storage** – the Firestore adapter uses the `eventdb` database and the
  `economic_events` collection. The service also works with the Firestore emulator.

---

## Getting Started

### Prerequisites

- **Go 1.27.5** (see [`go.mod`](go.mod))
- A **Firestore** database (or the **Firestore emulator** for local development)
- **Docker** (for running the emulator via script)
- (Optional) **gcloud CLI** for deployment to Cloud Run

### Local Development with the Firestore Emulator

If a Docker container named `firestore-emulator` already exists, use the
manual steps with that emulator instead of `run_local.sh` or
`test_firestore.sh`. Both scripts can remove a container with that name on exit.

**Option A – One‑command runner (recommended)**

The `run_local.sh` script starts the Firestore emulator (via Docker), launches
the server, and runs a quick smoke test — all in one terminal:

```bash
./run_local.sh
```

Press `Ctrl+C` to stop everything and clean up. The runner defaults to
emulator port `8085` (`EMULATOR_PORT`) and the local-only token `swordfish`.

**Option B – Manual steps**

1. If you don't already have an emulator running, start one:

   ```bash
   docker run -d --name firestore-emulator -p 8081:8081 \
     google/cloud-sdk:emulators \
     gcloud beta emulators firestore start --host-port=0.0.0.0:8081
   ```

2. Set the required environment variables and run the server:

   ```bash
   export FIRESTORE_EMULATOR_HOST=localhost:8081
   export API_TOKEN=swordfish
  go run ./cmd
   ```

  Adjust the port if your emulator uses a different one. The service defaults
  to project `demo-project` when using the emulator and `GOOGLE_CLOUD_PROJECT`
  is unset.

3. In another terminal, run the read-only smoke test with the same token:

   ```bash
  API_BEARER_KEY=swordfish ./smoke_test.sh http://localhost:8080
   ```

> **Note:** The emulator does not persist data between restarts.

### Build & Run the Binary

With an emulator already listening on port `8081`:

```bash
go build -o eventserver ./cmd
FIRESTORE_EMULATOR_HOST=localhost:8081 API_TOKEN=swordfish ./eventserver
```

The server listens on port `8080` by default (`PORT` overrides it). To use
Google Cloud Firestore instead, unset `FIRESTORE_EMULATOR_HOST`, set
`GOOGLE_CLOUD_PROJECT` and `API_TOKEN`, and provide Application Default
Credentials with access to `eventdb`.

### Use as a Go Library

`NewEventServer(repo, token)` returns an `http.Handler` backed by the supplied
`EventRepository`. The caller manages the HTTP listener and the repository's
lifetime. See the [Go package documentation](https://pkg.go.dev/github.com/thorsphere/tseventserver)
for the constructor and interface.

---

## Running Tests

Run the unit tests without Firestore:

```bash
go test ./... -run '^(TestNewEventServer|TestServeHTTPNilGuard|TestHealthzHandler|TestIngestHandler|TestRetrieveHandler|TestFirestore(Close|Store|GetByPeriod)Nil[123])$'
```

Run the full suite against the emulator. **Do not run unfiltered `go test ./...`
without `FIRESTORE_EMULATOR_HOST`**: if `GOOGLE_CLOUD_PROJECT` is set, the
integration tests can write to real Firestore.

```bash
./test_firestore.sh
```

This starts a Firestore emulator on port `8081`, runs all tests, and removes
the container afterward. If you already have an emulator running, point the
suite at its port instead:

```bash
FIRESTORE_EMULATOR_HOST=localhost:8081 GOOGLE_CLOUD_PROJECT=demo-project go test -v ./...
```

---

## API Reference

### Authentication

The `/events/ingest` and `/events/retrieve` endpoints require the `Authorization` header:

```
Authorization: Bearer <API_TOKEN>
```

`API_TOKEN` is required at startup and must satisfy RFC 6750 bearer token syntax.
The `/events/healthz` probe endpoint is intentionally unauthenticated.

### Endpoints

#### `GET /events/healthz` (and `HEAD /events/healthz`)

Unauthenticated endpoint used for Cloud Run startup and liveness probes. A
successful response does not verify Firestore connectivity.

**Responses**

| Status | Meaning |
|--------|---------|
| `200`  | Service is healthy (`HEAD` omits the response body) |
| `405`  | Method not allowed (`Allow: GET, HEAD`) |

#### `POST /events/ingest`

Ingest economic events. Firestore replaces an existing document when its event
identity matches:

- With a nonempty `external_uid`, identity is the pair (`external_uid`, `source`).
- Otherwise, identity is (`time` in UTC at whole-second precision, `country`, `name`).

Ingestion is not atomic: if a write fails, earlier events in the same request
may already be stored.

**Request body** – JSON array of event objects:

```json
[
  {
    "name": "Non-Farm Payrolls",
    "description": "The non-farm payrolls index measures the number of jobs added or lost in the economy.",
    "time": "2026-05-15T12:30:00Z",
    "country": "US",
    "actual": 272.0,
    "estimate": 180.0,
    "previous": 236.0,
    "unit": "K",
    "precision": 1,
    "change": 36.0,
    "change_pct": 15.25,
    "surprise": 92.0,
    "surprise_pct": 51.11,
    "impact": 3,
    "source": "Bureau of Labor Statistics"
  }
]
```

**Event fields**

The server does not enforce required fields on individual events. Supply the
fields needed for the intended identity to avoid overwriting unrelated events.

| Field | Type | Description |
|-------|------|-------------|
| `id` | integer | Numeric event ID; not used for Firestore identity |
| `external_uid` | string | Event ID from the source |
| `name` | string | Event name, e.g., "Non-Farm Payrolls" |
| `description` | string | Event description |
| `time` | string | Release or expected release time in RFC 3339 |
| `country` | string | ISO 3166-1 alpha-2 country code, e.g., "US" |
| `currency` | string | Currency code, e.g., "USD" |
| `actual` | number | Actual value released |
| `estimate` | number | Forecast value |
| `previous` | number | Previous period's value |
| `unit` | string | Unit of measurement, e.g., "%", "K", "M", "B" |
| `precision` | integer | Number of decimal places for display |
| `change` | number | Change from previous value |
| `change_pct` | number | Percentage change from previous value, e.g., `15.25` for 15.25% |
| `surprise` | number | Difference between actual and estimate |
| `surprise_pct` | number | Percentage surprise relative to estimate |
| `impact` | integer | `0` unknown, `1` low, `2` medium, `3` high |
| `source` | string | Data source, e.g., "Bureau of Labor Statistics" |

**Responses**

| Status | Meaning |
|--------|---------|
| `200`  | `{"message":"Successfully ingested events"}` |
| `400`  | Invalid JSON body, unknown field, or trailing data |
| `401`  | Missing or invalid token (`WWW-Authenticate: Bearer`) |
| `405`  | Method not allowed (`Allow: POST`) |
| `413`  | Request body exceeds the 1 MiB limit |
| `500`  | Internal server error (sanitized) |

#### `GET /events/retrieve`

Retrieve events within a time window.

**Query parameters**

| Param  | Required | Format           | Example                  |
|--------|----------|------------------|--------------------------|
| `from` | no*      | RFC 3339        | `2026-05-01T00:00:00Z`   |
| `to`   | no*      | RFC 3339        | `2026-05-31T23:59:59Z`   |

\* Supply both bounds together or omit both. Firestore includes both endpoints
of the range. If omitted, the range runs from the current UTC midnight through
the next UTC midnight, inclusive.

**Example**

```bash
curl -H "Authorization: Bearer swordfish" \
  "http://localhost:8080/events/retrieve?from=2026-05-01T00:00:00Z&to=2026-05-31T23:59:59Z"
```

**Responses**

| Status | Meaning |
|--------|---------|
| `200`  | JSON array of events (may be empty `[]`) |
| `400`  | Invalid, partial, or inverted timeframe parameters |
| `401`  | Missing or invalid token (`WWW-Authenticate: Bearer`) |
| `405`  | Method not allowed (`Allow: GET`) |
| `500`  | Internal server error (sanitized) |

---

## Deployment to Cloud Run

### Prerequisites

- Provision a Firestore database named `eventdb` before deploying. The service
  queries Firestore before it starts listening, and `deploy.sh` does not check
  the database until after `gcloud run deploy`.
- The Cloud Run service account must have the **Datastore User** role to read and write to Firestore.
- Store the API token in Secret Manager as `tseventserver_api_token` in each deployment project. Grant the Cloud Run runtime service account the **Secret Manager Secret Accessor** role on that secret.

### Deploy

The included `deploy.sh` script handles the complete deployment. It reads
configuration from environment variables (with sensible defaults for some).

**Configuration variables**

| Variable | Purpose |
|----------|---------|
| `PROJECT_ID` | Your Google Cloud project ID |
| `SERVICE_NAME` | Cloud Run service name (e.g., `eventserver`) |
| `REGION` | Optional deployment region; defaults to `us-east4` |

**Example**

```bash
export PROJECT_ID=thorsphere-trading-stg
export SERVICE_NAME=eventserver
./deploy.sh
```

The script sets `GOOGLE_CLOUD_PROJECT` and binds `API_TOKEN` to
`tseventserver_api_token:latest` in that project. Cloud Run reads the token
from Secret Manager when an instance starts. The service allows public Cloud
Run invocation and enforces bearer authentication on the event routes.
The script prints the service URL after deployment.

**Automated deployments** are handled by the GitHub Actions workflow
(`.github/workflows/deploy.yml`), which uses the same `deploy.sh` script.
No GitHub Actions variable or secret is needed for the API token.

Once deployed, set `API_BEARER_KEY` privately to the deployed token value
(not the Secret Manager reference), then run the smoke test:

```bash
./smoke_test.sh https://your-service.run.app
```

---

## SQLite Support (Archived)

The SQLite‑backed `EventRepository` was used for prototyping and local
development before the project moved to a Firestore‑only backend.  
It has been removed from the main branch to keep the binary lean.

If you need the SQLite implementation for reference or local testing,
it is available in two places:

- **GitHub Gist** — [SQLite EventRepository for tsecon](https://gist.github.com/thorsphere/10bafc5eb7d4984bfa68402483530f4a)  
  Contains `repository_sqlite.go` and `repository_sqlite_test.go` with the
  full implementation and test suite.

- **Git tag `v1.0.0`** — The last release that includes the complete SQLite
  backend alongside the Firestore implementation.

---

## Documentation & Resources

- [Go Package Documentation](https://pkg.go.dev/github.com/thorsphere/tseventserver) — Complete API reference
- [Open Source Insights](https://deps.dev/go/github.com%2Fthorsphere%2Ftseventserver) — Dependency analysis

---

## ⚖️ License & Commercial Usage

Required Notice: Copyright (c) 2026 thorsphere (https://thorsphere.com)

This project is publicly available under the [PolyForm Noncommercial License 1.0.0](LICENSE.md) (`PolyForm-Noncommercial-1.0.0`). That license permits noncommercial purposes and certain uses by qualifying organizations. If your intended use is not permitted by the public license, contact thorsphere for a separate license.

### 💼 Commercial Licensing & Inquiries

To purchase a commercial license or discuss custom terms, please reach out directly:

- 📩 **Contact:** business at thorsphere dot com
- 💬 **Response Time:** Usually within a couple of business days.

*Please include your company name and a brief overview of your use case so I can provide the right licensing details.*
