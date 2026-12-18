// Required Notice: Copyright (c) 2026 thorsphere (https://thorsphere.com)
//
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Use is governed by the PolyForm Noncommercial License 1.0.0 that can be
// found in the LICENSE.md file. Any use not permitted by the license requires a separate license.

// Package tseventserver provides an HTTP server for ingesting and retrieving
// economic calendar events backed by a pluggable storage repository, along with
// a Google Cloud Firestore adapter.
//
// # Key types
//
//   - [EventRepository] is the storage interface implemented by [FirestoreEventRepository].
//   - [EventServer] exposes authenticated HTTP endpoints:
//     /events/ingest (POST), /events/retrieve (GET), and an unauthenticated
//     /events/healthz (GET, HEAD) probe endpoint.
//
// # Typical usage
//
// Create a repository, construct the server, and run it with lpsrv:
//
//	repo, err := tseventserver.NewFirestoreEventRepository(ctx, projectID)
//	// ... error handling ...
//	defer repo.Close()
//	api, err := tseventserver.NewEventServer(repo, "your-api-token")
//	// ... error handling ...
//	err = lpsrv.Run(api, lpsrv.WithName("EventServer"))
package tseventserver

// Import packages
import (
	"fmt"      // Import the fmt package for formatting combined timestamp parse errors.
	"net/http" // Import the net/http package for HTTP routing, handlers, and status codes.
	"time"     // Import the time package for parsing RFC3339 timestamps and UTC day defaults.

	"github.com/thorsphere/lpsrv"     // Import the lpsrv package for bearer auth, method guards, strict JSON codecs, and health probes.
	"github.com/thorsphere/tserr"     // Import the tserr package for structured error construction.
	"github.com/thorsphere/tstrading" // Import the tstrading package for economic event and period domain types.
)

// The following constants define HTTP route paths, resource names, and request body limits for EventServer.
const (
	ingestPath         = "/events/ingest"   // The HTTP route path for ingesting economic events.
	retrievePath       = "/events/retrieve" // The HTTP route path for retrieving economic events.
	healthzPath        = "/events/healthz"  // The HTTP route path for liveness and readiness probes.
	eventResource      = "EventServer"      // The resource identifier reported in method-not-allowed errors.
	maxIngestBodyBytes = 1 << 20            // The maximum allowed request body size (1 MiB) for event ingestion.
)

// ingestResponse represents the JSON payload returned after a successful event ingestion request.
type ingestResponse struct {
	Message string `json:"message"` // The human-readable confirmation message for the ingestion request.
}

// EventServer handles HTTP requests for ingesting and retrieving economic events
// and serving health probes. Construct instances with NewEventServer; the zero
// value is not usable.
type EventServer struct {
	repo EventRepository // The storage backend used to persist and query economic events.
	mux  *http.ServeMux  // The HTTP request multiplexer routing incoming requests to handlers.
}

// NewEventServer returns a configured EventServer backed by repo and protected
// by the RFC 6750 bearer token tok, or an error if repo is nil or tok is invalid.
func NewEventServer(repo EventRepository, tok string) (*EventServer, error) {
	// Reject a nil repository before registering handlers.
	if repo == nil {
		// Return a nil-parameter error identifying the missing repository.
		return nil, tserr.NilParam("repo")
	}
	// Validate tok against the RFC 6750 bearer token grammar before wiring middleware.
	if err := lpsrv.ValidateBearerToken(tok); err != nil {
		// Return the token validation error directly.
		return nil, err
	}
	// Initialize EventServer with the repository and a dedicated request multiplexer.
	s := &EventServer{repo: repo, mux: http.NewServeMux()}
	// Register the bearer-authenticated event ingestion endpoint.
	s.mux.Handle(ingestPath, lpsrv.RequireBearerAuth(tok, http.HandlerFunc(s.ingestHandler)))
	// Register the bearer-authenticated event retrieval endpoint.
	s.mux.Handle(retrievePath, lpsrv.RequireBearerAuth(tok, http.HandlerFunc(s.retrieveHandler)))
	// Register the unauthenticated health probe endpoint for Cloud Run liveness and readiness checks.
	s.mux.HandleFunc(healthzPath, lpsrv.HealthHandler())
	// Return the configured EventServer and nil error to indicate success.
	return s, nil
}

// ServeHTTP dispatches incoming HTTP requests to the internal multiplexer of s.
func (s *EventServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Guard against a nil receiver or uninitialized multiplexer.
	if s == nil || s.mux == nil {
		// Log the server configuration error and return a sanitized 500 response.
		lpsrv.WriteError(w, http.StatusInternalServerError, tserr.NilPtr())
		// Stop processing the request.
		return
	}
	// Delegate request routing to the internal HTTP multiplexer.
	s.mux.ServeHTTP(w, r)
}

// ingestHandler decodes a size-bounded JSON array of economic events from POST
// requests, persists each event in the repository, and writes a JSON confirmation.
func (s *EventServer) ingestHandler(w http.ResponseWriter, r *http.Request) {
	// Reject requests that do not use HTTP POST and set the RFC 9110 Allow header.
	if !lpsrv.RequireMethod(w, r, eventResource, http.MethodPost) {
		// Stop processing after RequireMethod wrote the 405 response.
		return
	}
	// Decode the bounded JSON array of events, rejecting unknown fields and trailing data.
	events, status, err := lpsrv.DecodeJSON[[]tstrading.Event](w, r, maxIngestBodyBytes)
	// Write a 400, 413, or sanitized 500 response when decoding fails.
	if err != nil {
		// Delegate error logging and response formatting to lpsrv.
		lpsrv.WriteError(w, status, err)
		// Stop processing the invalid ingestion payload.
		return
	}
	// Persist each decoded event in the repository.
	for i := range events {
		// Attempt to upsert the event using the request context so cancellation propagates.
		if err := s.repo.Store(r.Context(), &events[i]); err != nil {
			// Log the storage error and write a sanitized 500 response.
			lpsrv.WriteError(w, http.StatusInternalServerError, tserr.Op(&tserr.OpArgs{Op: "repo.Store", Fn: events[i].Name, Err: err}))
			// Stop processing remaining events after a storage failure.
			return
		}
	}
	// Write a 200 OK JSON confirmation response.
	lpsrv.WriteJSON(w, r, http.StatusOK, ingestResponse{Message: "Successfully ingested events"})
}

// retrieveHandler parses optional RFC3339 from and to query parameters on GET
// requests, queries the repository for matching events, and writes a JSON array.
func (s *EventServer) retrieveHandler(w http.ResponseWriter, r *http.Request) {
	// Reject requests that do not use HTTP GET and set the RFC 9110 Allow header.
	if !lpsrv.RequireMethod(w, r, eventResource, http.MethodGet) {
		// Stop processing after RequireMethod wrote the 405 response.
		return
	}
	// Extract the optional 'from' and 'to' RFC3339 query parameters.
	fromStr := r.URL.Query().Get("from")
	// Extract the optional 'to' RFC3339 query parameter.
	toStr := r.URL.Query().Get("to")
	// Prepare the query period for the repository lookup.
	var period *tstrading.Period
	// Validate query parameters: either both bounds are supplied or both are omitted.
	switch {
	case fromStr != "" && toStr != "":
		// Parse the start timestamp using RFC3339 format.
		from, err1 := time.Parse(time.RFC3339, fromStr)
		// Parse the end timestamp using RFC3339 format.
		to, err2 := time.Parse(time.RFC3339, toStr)
		// Reject the request if either timestamp fails RFC3339 parsing.
		if err1 != nil || err2 != nil {
			// Return 400 Bad Request with the structured timestamp format error.
			lpsrv.WriteError(w, http.StatusBadRequest, tserr.InvalidTimestampFormat(fmt.Errorf("%w %w", err1, err2)))
			// Stop processing the invalid query parameters.
			return
		}
		// Reject inverted time ranges where from occurs after to.
		if from.After(to) {
			// Return 400 Bad Request describing the invalid period ordering.
			lpsrv.WriteError(w, http.StatusBadRequest, tserr.InvalidFormat(&tserr.InvalidFormatArgs{F: "period", Detail: "from must not be after to"}))
			// Stop processing the inverted time range.
			return
		}
		// Construct the requested query period.
		period = &tstrading.Period{From: from, To: to}
	case fromStr != "" || toStr != "":
		// Reject partial time ranges where only one bound was supplied.
		lpsrv.WriteError(w, http.StatusBadRequest, tserr.InvalidFormat(&tserr.InvalidFormatArgs{F: "period", Detail: "both from and to query parameters must be provided together"}))
		// Stop processing the incomplete query parameters.
		return
	default:
		// Default to the current UTC day when no time bounds are supplied.
		now := time.Now().UTC()
		// Compute midnight UTC for the current day.
		startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		// Build the 24-hour UTC period starting at midnight.
		period = &tstrading.Period{From: startOfDay, To: startOfDay.AddDate(0, 0, 1)}
	}
	// Query the repository for events within the resolved period.
	events, err := s.repo.GetByPeriod(r.Context(), period)
	// Return a sanitized 500 response if the repository lookup fails.
	if err != nil {
		// Log the repository error and write a sanitized 500 response.
		lpsrv.WriteError(w, http.StatusInternalServerError, tserr.Op(&tserr.OpArgs{Op: "repo.GetByPeriod", Fn: eventResource, Err: err}))
		// Stop processing after the storage failure.
		return
	}
	// Normalize a nil slice to an empty slice so the JSON response is [] rather than null.
	if events == nil {
		// Allocate an empty non-nil slice for consistent JSON array encoding.
		events = []tstrading.Event{}
	}
	// Marshal and write the events slice as a 200 OK JSON response.
	lpsrv.WriteJSON(w, r, http.StatusOK, events)
}
