// Required Notice: Copyright (c) 2026 thorsphere (https://thorsphere.com)
//
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Use is governed by the PolyForm Noncommercial License 1.0.0 that can be
// found in the LICENSE.md file. Any use not permitted by the license requires a separate license.

package tseventserver_test

// Import packages
import (
	"bytes"             // Import the bytes package for constructing HTTP request bodies.
	"context"           // Import the context package for repository calls in tests.
	"encoding/json"     // Import the encoding/json package for marshaling and unmarshaling JSON test payloads.
	"errors"            // Import the errors package for injecting repository failure errors in tests.
	"net/http"          // Import the net/http package for HTTP methods, headers, and status codes.
	"net/http/httptest" // Import the net/http/httptest package for recording HTTP handler responses without sockets.
	"strings"           // Import the strings package for constructing oversized payloads and checking headers.
	"testing"           // Import the testing package for table-driven unit tests.

	"github.com/thorsphere/tserr"         // Import the tserr package for structured test failure assertions.
	"github.com/thorsphere/tseventserver" // Import the tseventserver package under test.
	"github.com/thorsphere/tstrading"     // Import the tstrading package for economic event and period domain types.
)

// tok is a valid RFC 6750 bearer token used across EventServer unit tests.
const tok = "all-your-base-are-belong-to-us"

// mockRepo is an in-memory implementation of tseventserver.EventRepository for unit tests.
type mockRepo struct {
	events       map[string]*tstrading.Event // The stored events keyed by deterministic document ID.
	storeErr     error                       // The optional error returned by Store to test storage failures.
	getByPerErr  error                       // The optional error returned by GetByPeriod to test query failures.
	returnNilSlc bool                        // Whether GetByPeriod returns a nil slice instead of an empty slice.
}

// newMockRepo returns an initialized empty mockRepo.
func newMockRepo() *mockRepo {
	// Allocate the backing event map.
	return &mockRepo{events: make(map[string]*tstrading.Event)}
}

// Store saves ev into m using its deterministic document ID, or returns a configured error.
func (m *mockRepo) Store(_ context.Context, ev *tstrading.Event) error {
	// Reject a nil repository receiver.
	if m == nil {
		// Return a nil-pointer error for the nil receiver.
		return tserr.NilPtr()
	}
	// Reject a nil event pointer.
	if ev == nil {
		// Return a nil-pointer error for the nil event.
		return tserr.NilPtr()
	}
	// Return any injected storage error for failure-path tests.
	if m.storeErr != nil {
		// Propagate the injected store error.
		return m.storeErr
	}
	// Generate the deterministic document ID for upsert semantics.
	docID, err := ev.GenerateDocID()
	// Wrap document ID generation errors with operation context.
	if err != nil {
		// Return the wrapped GenerateDocID error.
		return tserr.Op(&tserr.OpArgs{Op: "GenerateDocID", Fn: ev.Name, Err: err})
	}
	// Copy ev so subsequent caller mutations do not alias stored state.
	copied := *ev
	// Store the event under its deterministic document ID.
	m.events[docID] = &copied
	// Return nil to indicate success.
	return nil
}

// GetByPeriod returns all events in m whose timestamp falls inclusively within period.
func (m *mockRepo) GetByPeriod(_ context.Context, period *tstrading.Period) ([]tstrading.Event, error) {
	// Reject a nil repository receiver.
	if m == nil {
		// Return a nil-pointer error for the nil receiver.
		return nil, tserr.NilPtr()
	}
	// Reject a nil period pointer.
	if period == nil {
		// Return a nil-pointer error for the nil period.
		return nil, tserr.NilPtr()
	}
	// Return any injected query error for failure-path tests.
	if m.getByPerErr != nil {
		// Propagate the injected query error.
		return nil, m.getByPerErr
	}
	// Collect matching events within the inclusive time bounds.
	var result []tstrading.Event
	// Iterate over all stored events in m.
	for _, ev := range m.events {
		// Include events whose timestamp falls within [period.From, period.To].
		if !ev.Time.Before(period.From) && !ev.Time.After(period.To) {
			// Append a value copy of the matching event.
			result = append(result, *ev)
		}
	}
	// Optionally return nil when empty so tests can verify JSON [] normalization.
	if result == nil && !m.returnNilSlc {
		// Allocate an empty non-nil slice by default.
		result = []tstrading.Event{}
	}
	// Return the matching events and nil error.
	return result, nil
}

// Close releases no resources for mockRepo and always returns nil.
func (m *mockRepo) Close() error {
	// Return nil to satisfy EventRepository.
	return nil
}

// newTestEventServer returns a configured EventServer backed by a fresh mockRepo.
func newTestEventServer(t *testing.T) (*tseventserver.EventServer, *mockRepo) {
	// Mark this function as a test helper.
	t.Helper()
	// Create a new in-memory repository.
	repo := newMockRepo()
	// Construct the EventServer with the test token.
	srv, err := tseventserver.NewEventServer(repo, tok)
	// Fail the test immediately if server construction unexpectedly fails.
	if err != nil {
		// Report the unexpected constructor error.
		t.Fatal(tserr.NilExpected(&tserr.NilExpectedArgs{Op: "NewEventServer", Err: err}))
	}
	// Return the configured server and mock repository.
	return srv, repo
}

// TestNewEventServer validates constructor argument checks for repo and tok.
func TestNewEventServer(t *testing.T) {
	// Define table-driven constructor validation cases.
	tests := []struct {
		name    string                        // The subtest name.
		repo    tseventserver.EventRepository // The repository passed to NewEventServer.
		token   string                        // The bearer token passed to NewEventServer.
		wantErr bool                          // Whether NewEventServer is expected to return an error.
	}{
		{
			name:    "Valid configuration",
			repo:    newMockRepo(),
			token:   tok,
			wantErr: false,
		},
		{
			name:    "Nil repository",
			repo:    nil,
			token:   tok,
			wantErr: true,
		},
		{
			name:    "Empty token",
			repo:    newMockRepo(),
			token:   "",
			wantErr: true,
		},
		{
			name:    "Whitespace token",
			repo:    newMockRepo(),
			token:   "   ",
			wantErr: true,
		},
		{
			name:    "Invalid RFC 6750 token characters",
			repo:    newMockRepo(),
			token:   "bad token with spaces",
			wantErr: true,
		},
	}
	// Run each constructor test case as a subtest.
	for _, tc := range tests {
		// Execute the subtest for tc.
		t.Run(tc.name, func(t *testing.T) {
			// Invoke NewEventServer with the case inputs.
			srv, err := tseventserver.NewEventServer(tc.repo, tc.token)
			// Verify error expectation.
			if tc.wantErr {
				// Fail if no error was returned when one was expected.
				if err == nil {
					t.Fatal(tserr.NilFailed("NewEventServer"))
				}
				// Ensure the returned server pointer is nil on error.
				if srv != nil {
					t.Errorf("NewEventServer() server = %v, want nil", srv)
				}
				// Stop after verifying the error path.
				return
			}
			// Fail if an unexpected error was returned.
			if err != nil {
				t.Fatal(tserr.NilExpected(&tserr.NilExpectedArgs{Op: "NewEventServer", Err: err}))
			}
			// Ensure a non-nil server was returned on success.
			if srv == nil {
				t.Fatal(tserr.NilFailed("NewEventServer"))
			}
		})
	}
}

// TestServeHTTPNilGuard verifies that nil and zero-value EventServer receivers return 500 without panicking.
func TestServeHTTPNilGuard(t *testing.T) {
	// Define table-driven cases for nil and zero-value EventServer receivers.
	tests := []struct {
		name string                     // The subtest name.
		srv  *tseventserver.EventServer // The receiver to invoke ServeHTTP on.
	}{
		{
			name: "Nil EventServer pointer",
			srv:  nil,
		},
		{
			name: "Zero-value EventServer",
			srv:  &tseventserver.EventServer{},
		},
	}
	// Execute each nil-guard subtest.
	for _, tc := range tests {
		// Run the subtest for tc.
		t.Run(tc.name, func(t *testing.T) {
			// Create a sample GET request.
			req := httptest.NewRequest(http.MethodGet, "/events/healthz", nil)
			// Record the HTTP response in memory.
			rec := httptest.NewRecorder()
			// Invoke ServeHTTP on the invalid receiver.
			tc.srv.ServeHTTP(rec, req)
			// Verify a sanitized 500 Internal Server Error status is returned.
			if rec.Code != http.StatusInternalServerError {
				t.Error(tserr.StatusNotMatching(&tserr.StatusNotMatchingArgs{Expected: http.StatusInternalServerError, Actual: rec.Code}))
			}
		})
	}
}

// TestHealthzHandler tests the unauthenticated /events/healthz liveness and readiness probe endpoint.
func TestHealthzHandler(t *testing.T) {
	// Construct a test server without needing any auth token for health probes.
	srv, _ := newTestEventServer(t)
	// Define table-driven health probe cases.
	tests := []struct {
		name           string // The subtest name.
		method         string // The HTTP method to send.
		expectedStatus int    // The expected HTTP status code.
		wantAllow      string // The expected Allow header on 405 responses.
		wantEmptyBody  bool   // Whether the response body must be empty.
	}{
		{
			name:           "GET healthz succeeds without auth",
			method:         http.MethodGet,
			expectedStatus: http.StatusOK,
		},
		{
			name:           "HEAD healthz succeeds with empty body",
			method:         http.MethodHead,
			expectedStatus: http.StatusOK,
			wantEmptyBody:  true,
		},
		{
			name:           "POST healthz rejected with 405 and Allow header",
			method:         http.MethodPost,
			expectedStatus: http.StatusMethodNotAllowed,
			wantAllow:      "GET, HEAD",
		},
	}
	// Execute each health probe subtest.
	for _, tc := range tests {
		// Run the subtest for tc.
		t.Run(tc.name, func(t *testing.T) {
			// Build a request directly against /events/healthz.
			req := httptest.NewRequest(tc.method, "/events/healthz", nil)
			// Record the handler response in memory.
			rec := httptest.NewRecorder()
			// Serve the request through EventServer.
			srv.ServeHTTP(rec, req)
			// Check the HTTP status code.
			if rec.Code != tc.expectedStatus {
				t.Error(tserr.StatusNotMatching(&tserr.StatusNotMatchingArgs{Expected: tc.expectedStatus, Actual: rec.Code}))
			}
			// Verify Allow header on 405 responses.
			if tc.wantAllow != "" {
				// Compare the actual Allow header against the expected value.
				if got := rec.Header().Get("Allow"); got != tc.wantAllow {
					t.Error(tserr.EqualStr(&tserr.EqualStrArgs{Var: "Allow", Actual: got, Want: tc.wantAllow}))
				}
			}
			// Verify empty body on HEAD requests.
			if tc.wantEmptyBody && rec.Body.Len() != 0 {
				t.Errorf("HEAD body length = %d, want 0", rec.Body.Len())
			}
		})
	}
}

// TestIngestHandler tests the ingestHandler of EventServer for valid, invalid, oversized, and failing scenarios.
func TestIngestHandler(t *testing.T) {
	// Marshal sample events to JSON for valid ingestion requests.
	validPayloadBytes, err := json.Marshal(evs)
	// Fail immediately if test fixture marshaling fails.
	if err != nil {
		t.Fatal(tserr.Op(&tserr.OpArgs{Op: "json.Marshal", Fn: "evs", Err: err}).Error())
	}
	// Convert the valid JSON payload to a string.
	validPayload := string(validPayloadBytes)
	// Build a payload that exceeds the 1 MiB body limit.
	oversizedPayload := `[{"name":"` + strings.Repeat("a", (1<<20)+16) + `"}]`
	// Define table-driven test cases for /events/ingest.
	tests := []struct {
		name           string // The subtest name.
		method         string // The HTTP method to send.
		payload        string // The raw request body.
		authHeader     string // The Authorization header value.
		storeErr       error  // The optional repository Store error to inject.
		expectedStatus int    // The expected HTTP status code.
		wantAllow      string // The expected Allow header on 405 responses.
		wantChallenge  string // The expected WWW-Authenticate header on 401 responses.
		wantBodyNot    string // A substring that must NOT appear in sanitized error bodies.
	}{
		{
			name:           "Valid Ingestion",
			method:         http.MethodPost,
			payload:        validPayload,
			authHeader:     "Bearer " + tok,
			expectedStatus: http.StatusOK,
		},
		{
			name:           "Unauthorized Access",
			method:         http.MethodPost,
			payload:        validPayload,
			authHeader:     "Bearer totally-wrong-token",
			expectedStatus: http.StatusUnauthorized,
			wantChallenge:  "Bearer",
		},
		{
			name:           "Unauthorized Access (Missing token)",
			method:         http.MethodPost,
			payload:        validPayload,
			authHeader:     "",
			expectedStatus: http.StatusUnauthorized,
			wantChallenge:  "Bearer",
		},
		{
			name:           "Invalid JSON",
			method:         http.MethodPost,
			payload:        `[{"name": "GDP Growth", "date": 2024-07-10 }`,
			authHeader:     "Bearer " + tok,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Unknown JSON field rejected",
			method:         http.MethodPost,
			payload:        `[{"name": "GDP Growth", "unknown_field": 123}]`,
			authHeader:     "Bearer " + tok,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Trailing JSON data rejected",
			method:         http.MethodPost,
			payload:        `[] {"extra": true}`,
			authHeader:     "Bearer " + tok,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Payload too large rejected with 413",
			method:         http.MethodPost,
			payload:        oversizedPayload,
			authHeader:     "Bearer " + tok,
			expectedStatus: http.StatusRequestEntityTooLarge,
		},
		{
			name:           "Wrong HTTP Method",
			method:         http.MethodGet,
			payload:        `[]`,
			authHeader:     "Bearer " + tok,
			expectedStatus: http.StatusMethodNotAllowed,
			wantAllow:      http.MethodPost,
		},
		{
			name:           "Repository Store error returns sanitized 500",
			method:         http.MethodPost,
			payload:        validPayload,
			authHeader:     "Bearer " + tok,
			storeErr:       errors.New("sensitive firestore backend failure"),
			expectedStatus: http.StatusInternalServerError,
			wantBodyNot:    "sensitive firestore backend failure",
		},
	}
	// Execute each ingestion subtest.
	for _, tc := range tests {
		// Run the subtest for tc.
		t.Run(tc.name, func(t *testing.T) {
			// Create an isolated EventServer and mockRepo per subtest.
			srv, repo := newTestEventServer(t)
			// Configure any injected storage error.
			repo.storeErr = tc.storeErr
			// Construct the HTTP request against /events/ingest.
			req := httptest.NewRequest(tc.method, "/events/ingest", bytes.NewBufferString(tc.payload))
			// Set the JSON Content-Type header.
			req.Header.Set("Content-Type", "application/json")
			// Attach the Authorization header when provided.
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			// Record the HTTP response in memory.
			rec := httptest.NewRecorder()
			// Dispatch the request to EventServer.
			srv.ServeHTTP(rec, req)
			// Verify the returned HTTP status code.
			if rec.Code != tc.expectedStatus {
				t.Error(tserr.StatusNotMatching(&tserr.StatusNotMatchingArgs{Expected: tc.expectedStatus, Actual: rec.Code}))
			}
			// Verify Allow header on 405 responses.
			if tc.wantAllow != "" {
				if got := rec.Header().Get("Allow"); got != tc.wantAllow {
					t.Error(tserr.EqualStr(&tserr.EqualStrArgs{Var: "Allow", Actual: got, Want: tc.wantAllow}))
				}
			}
			// Verify WWW-Authenticate header on 401 responses.
			if tc.wantChallenge != "" {
				if got := rec.Header().Get("WWW-Authenticate"); got != tc.wantChallenge {
					t.Error(tserr.EqualStr(&tserr.EqualStrArgs{Var: "WWW-Authenticate", Actual: got, Want: tc.wantChallenge}))
				}
			}
			// Verify Content-Type on successful JSON responses.
			if tc.expectedStatus == http.StatusOK {
				if got := rec.Header().Get("Content-Type"); got != "application/json" {
					t.Error(tserr.EqualStr(&tserr.EqualStrArgs{Var: "Content-Type", Actual: got, Want: "application/json"}))
				}
			}
			// Verify internal error details are not leaked to clients.
			if tc.wantBodyNot != "" && strings.Contains(rec.Body.String(), tc.wantBodyNot) {
				t.Errorf("response body leaked internal error detail %q: %s", tc.wantBodyNot, rec.Body.String())
			}
		})
	}
}

// TestRetrieveHandler tests the retrieveHandler of EventServer for valid, invalid, and failing scenarios.
func TestRetrieveHandler(t *testing.T) {
	// Define table-driven test cases for /events/retrieve.
	tests := []struct {
		name           string // The subtest name.
		method         string // The HTTP method to send.
		endpoint       string // The request path and query string.
		authHeader     string // The Authorization header value.
		getByPerErr    error  // The optional repository GetByPeriod error to inject.
		returnNilSlc   bool   // Whether mockRepo returns a nil slice for empty results.
		expectedStatus int    // The expected HTTP status code.
		wantAllow      string // The expected Allow header on 405 responses.
		wantChallenge  string // The expected WWW-Authenticate header on 401 responses.
		wantExactBody  string // The expected trimmed JSON body when non-empty.
		wantBodyNot    string // A substring that must NOT appear in sanitized error bodies.
	}{
		{
			name:           "Valid timeframe with results",
			method:         http.MethodGet,
			endpoint:       "/events/retrieve?from=2024-01-01T00:00:00Z&to=2025-12-31T23:59:59Z",
			authHeader:     "Bearer " + tok,
			expectedStatus: http.StatusOK,
		},
		{
			name:           "Unauthorized Access",
			method:         http.MethodGet,
			endpoint:       "/events/retrieve?from=2024-01-01T00:00:00Z&to=2025-12-31T23:59:59Z",
			authHeader:     "Bearer totally-wrong-token",
			expectedStatus: http.StatusUnauthorized,
			wantChallenge:  "Bearer",
		},
		{
			name:           "Missing timeframe (defaults to today) normalizes nil slice to []",
			method:         http.MethodGet,
			endpoint:       "/events/retrieve",
			authHeader:     "Bearer " + tok,
			returnNilSlc:   true,
			expectedStatus: http.StatusOK,
			wantExactBody:  "[]",
		},
		{
			name:           "Only from query parameter provided",
			method:         http.MethodGet,
			endpoint:       "/events/retrieve?from=2024-01-01T00:00:00Z",
			authHeader:     "Bearer " + tok,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Only to query parameter provided",
			method:         http.MethodGet,
			endpoint:       "/events/retrieve?to=2025-12-31T23:59:59Z",
			authHeader:     "Bearer " + tok,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Inverted timeframe (from after to)",
			method:         http.MethodGet,
			endpoint:       "/events/retrieve?from=2025-12-31T23:59:59Z&to=2024-01-01T00:00:00Z",
			authHeader:     "Bearer " + tok,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Invalid timeframe format",
			method:         http.MethodGet,
			endpoint:       "/events/retrieve?from=not-a-date&to=also-not-a-date",
			authHeader:     "Bearer " + tok,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Wrong HTTP Method",
			method:         http.MethodPost,
			endpoint:       "/events/retrieve?from=2024-01-01T00:00:00Z&to=2025-12-31T23:59:59Z",
			authHeader:     "Bearer " + tok,
			expectedStatus: http.StatusMethodNotAllowed,
			wantAllow:      http.MethodGet,
		},
		{
			name:           "Repository GetByPeriod error returns sanitized 500",
			method:         http.MethodGet,
			endpoint:       "/events/retrieve?from=2024-01-01T00:00:00Z&to=2025-12-31T23:59:59Z",
			authHeader:     "Bearer " + tok,
			getByPerErr:    errors.New("sensitive firestore query failure"),
			expectedStatus: http.StatusInternalServerError,
			wantBodyNot:    "sensitive firestore query failure",
		},
	}
	// Execute each retrieval subtest.
	for _, tc := range tests {
		// Run the subtest for tc.
		t.Run(tc.name, func(t *testing.T) {
			// Create an isolated EventServer and mockRepo per subtest.
			srv, repo := newTestEventServer(t)
			// Seed the mock repository with sample events.
			for _, ev := range evs {
				// Copy pointer value before storing in the mock repository.
				e := ev
				// Fail if seeding fails unexpectedly.
				if err := repo.Store(context.Background(), e); err != nil {
					t.Fatal(tserr.Op(&tserr.OpArgs{Op: "repo.Store", Fn: ev.Name, Err: err}).Error())
				}
			}
			// Configure any injected query error or nil-slice behavior.
			repo.getByPerErr = tc.getByPerErr
			// Set whether empty results should return a nil slice.
			repo.returnNilSlc = tc.returnNilSlc
			// Build the HTTP request against the target endpoint.
			req := httptest.NewRequest(tc.method, tc.endpoint, nil)
			// Attach the Authorization header when provided.
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			// Record the HTTP response in memory.
			rec := httptest.NewRecorder()
			// Dispatch the request to EventServer.
			srv.ServeHTTP(rec, req)
			// Verify the HTTP status code.
			if rec.Code != tc.expectedStatus {
				t.Error(tserr.StatusNotMatching(&tserr.StatusNotMatchingArgs{Expected: tc.expectedStatus, Actual: rec.Code}))
			}
			// Verify Allow header on 405 responses.
			if tc.wantAllow != "" {
				if got := rec.Header().Get("Allow"); got != tc.wantAllow {
					t.Error(tserr.EqualStr(&tserr.EqualStrArgs{Var: "Allow", Actual: got, Want: tc.wantAllow}))
				}
			}
			// Verify WWW-Authenticate header on 401 responses.
			if tc.wantChallenge != "" {
				if got := rec.Header().Get("WWW-Authenticate"); got != tc.wantChallenge {
					t.Error(tserr.EqualStr(&tserr.EqualStrArgs{Var: "WWW-Authenticate", Actual: got, Want: tc.wantChallenge}))
				}
			}
			// Verify Content-Type on successful JSON responses.
			if tc.expectedStatus == http.StatusOK {
				if got := rec.Header().Get("Content-Type"); got != "application/json" {
					t.Error(tserr.EqualStr(&tserr.EqualStrArgs{Var: "Content-Type", Actual: got, Want: "application/json"}))
				}
			}
			// Verify exact response body when specified.
			if tc.wantExactBody != "" {
				if got := strings.TrimSpace(rec.Body.String()); got != tc.wantExactBody {
					t.Error(tserr.EqualStr(&tserr.EqualStrArgs{Var: "body", Actual: got, Want: tc.wantExactBody}))
				}
			}
			// Verify internal error details are not leaked to clients.
			if tc.wantBodyNot != "" && strings.Contains(rec.Body.String(), tc.wantBodyNot) {
				t.Errorf("response body leaked internal error detail %q: %s", tc.wantBodyNot, rec.Body.String())
			}
		})
	}
}
