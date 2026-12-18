# Engineering & AI Collaboration Guidelines

This repository is developed using AI-assisted engineering with strict human oversight. A high bar for stability, extensive test coverage, and code hardening is maintained.

---

## Architecture & Runtime

### Root package: shared library

- `NewEventServer(repo, tok)` returns `(*EventServer, error)` (`http.Handler`)
  for the bearer-authenticated `/events/ingest` and `/events/retrieve` routes
  and the unauthenticated `/events/healthz` probe route. Keep handlers
  independent of concrete storage by accepting an `EventRepository`.
- Ingestion is not atomic: a storage failure can leave earlier events in the
  request committed. Retrieval without bounds queries from midnight UTC to
  the next midnight UTC, inclusive with the Firestore adapter.
- The root package also ships the Firestore adapter. Keep dependencies minimal:
  prefer the Go standard library and thorsphere packages, and keep Google Cloud
  SDK calls in the adapter rather than the handlers.
- Accept configuration and dependencies from callers. The library does not own
  environment configuration, listener setup, signal handling, or the lifetime
  of an injected repository.

### `cmd/`: Cloud Run service

- Keep binaries under `cmd/`, one entry point per directory. The only current
  binary is the Cloud Run API in `cmd/main.go`.
- Read runtime configuration from environment variables. Bind to `$PORT` on all
  interfaces; the default `8080` is for local development.
- `/events/healthz` uses `lpsrv.HealthHandler()` (unauthenticated `GET`/`HEAD`)
  and does not query Firestore. [`deploy.sh`](deploy.sh) uses it for Cloud Run
  startup and liveness probes.
- Keep the service stateless on disk. Use `lpsrv.Run` so SIGINT/SIGTERM stop
  accepting requests and drain in-flight requests before closing the repository.
- Cloud Run invocation is public; the service enforces bearer auth on the event
  routes. Inject `API_TOKEN` from Secret Manager in production. The binary
  rejects an unset, blank, or invalid token. Never log its value.
- The binary requires `GOOGLE_CLOUD_PROJECT` unless `FIRESTORE_EMULATOR_HOST`
  is set, in which case the project defaults to `demo-project` if omitted.
- Provision `eventdb` and grant the runtime identity access to Firestore and
  the token secret before deploying. The repository queries Firestore before
  the server listens, but `deploy.sh` checks for the database only after
  `gcloud run deploy`.
- Use `tslog` for structured service logs compatible with Cloud Logging.

## Quality & Hardening Standards

- **Testing:** Add table-driven unit tests for each new feature or package
  function. Target >85% coverage of unit-testable code; this is a review target,
  not an automated threshold. Exercise real I/O adapters in integration tests.
- **Test isolation:** Use external `<pkg>_test` packages. For handler unit tests,
  inject an in-memory `EventRepository` and prefer `httptest.NewRecorder` for
  new cases that do not need a real HTTP server. Unit tests must not need
  external binaries or remote services. When there is no injectable interface,
  route external I/O through a package-level function variable; expose it in
  `export_test.go` via a `Set<Name>` helper and restore it with `t.Cleanup`.
  Tests that swap a global seam must not use `t.Parallel()`. Each package owns
  its seams; test-only helpers are not visible to downstream packages.
- **Assertions:** Use `tserr.NilFailed`/`tserr.NilExpected`/`tserr.Empty` as
  appropriate, `tserr.EqualStr` for string mismatches, and `t.Errorf` for
  composite mismatches.
- **Errors:** Check returned errors, including cleanup errors. Wrap errors with
  the appropriate `tserr` constructor and operation context. Do not panic.

## Go Style
- **File header:** Start every `.go` file with the thorsphere copyright notice
  and `SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0`. Follow the
  header in [`eventserver.go`](eventserver.go), including its reference to `LICENSE.md`.
- **Imports:** Precede the import block with `// Import packages` and annotate
  every import inline, e.g. `"strings" // Import the strings package for string manipulation.`
- **Declaration comments:** Document every function, type, and package-level
  var or const, exported or not. Start with a complete sentence naming the
  symbol. For types, explain what each instance represents or provides and
  document the zero value when its meaning is not obvious. Add a trailing
  purpose comment to every struct field.
- **Grouped declarations:** Use one doc comment per const or var group and
  one trailing comment per member. Typed constants may rely on the type's
  doc comment instead of a group comment.
- **Behavioral lines:** Comment every call, assignment, branch, or return
  that carries behavior of its own. Scaffolding such as braces and bare
  closures does not need a comment.
- **Function doc comments:** Begin with the function name and state the
  contract, not the implementation: what the function returns, or — for
  functions called for side effects — what it does. Refer to named
  parameters and results directly by name, without backquotes. Name
  results in the signature only when the comment must distinguish
  multiple results; otherwise omit them. Use idiomatic openers:
  "returns" for value-plus-error functions, "reports whether" for
  booleans. A comment that merely restates the function name or narrates
  implementation steps does not satisfy this rule — narration belongs on
  the atomic lines inside the body.
- **Formatting:** Run `gofmt` on changed Go files.

## Build & Test

- Use the Go version declared in [`go.mod`](go.mod).
- Build: `go build ./...`. Vet: `go vet ./...`. Format check: `gofmt -l .`
  should produce no output.
- **Unit tests (no Firestore):**
  `go test ./... -run '^(TestNewEventServer|TestServeHTTPNilGuard|TestHealthzHandler|TestIngestHandler|TestRetrieveHandler|TestFirestore(Close|Store|GetByPeriod)Nil[123])$'`.
  Update this selector when adding unit-test functions.
- **Full suite (emulator only for routine validation):** With an emulator
  already listening on port `8081`, run
  `FIRESTORE_EMULATOR_HOST=localhost:8081 go test ./...` (adjust the port if
  needed). Integration tests are not build-tagged: plain `go test ./...`
  fails without backend configuration and can write to real Firestore if
  only `GOOGLE_CLOUD_PROJECT` is set.
- [`test_firestore.sh`](test_firestore.sh) starts a Docker emulator on port
  `8081`. It and [`run_local.sh`](run_local.sh) can remove a pre-existing
  `firestore-emulator` container on exit. Do not run either script if a
  container with that name already exists; use the existing emulator directly
  if it is running.
- Add `-cover` to either Go test command to measure its coverage.

## Changes & Commit Messages
- Prefer compatibility for exported signatures and observable behavior. In AI-assisted reviews, recommend intentional breaking changes when the benefit justifies the migration cost. Clearly label each as a breaking change in the review response, explain why it is worth making, and state what consumers must do to migrate.
- Update affected definitions, tests, fixtures, Go documentation, and
  [README examples](README.md) together.
- When a format or contract is defined in multiple coupled places, a change MUST be
  applied to all of them in the same commit, never one side alone.
- Commits follow strict Conventional Commits with a mandatory parenthesized
  scope: `<type>(<scope>)[!]: <imperative description>`. Keep the header to
  72 characters or fewer and the description at least 3 characters with no
  trailing period. Wrap the body at 72 characters and explain what changed
  and why. Include a `BREAKING CHANGE:` footer when consumers must adapt.

## Storage Contracts

- Firestore is the only shipped backend. SQLite was intentionally archived;
  see the [README](README.md) for the rationale.
- The adapter uses the `eventdb` database and the `economic_events` collection.
  `Store` uses a deterministic document ID to create or replace the same event
  document. `GetByPeriod` uses inclusive UTC bounds. Treat changes to identity,
  storage paths, or time bounds as contract changes.

---

## Human Review & Hardening Process
*Every line of code generated by AI agents undergoes a mandatory human review, hardening loop, and optimization pass before being submitted to the repository. The review loop applies to the internal AI-assisted process; external contribution policy is governed by [CONTRIBUTING.md](CONTRIBUTING.md).*
