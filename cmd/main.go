// Required Notice: Copyright (c) 2026 thorsphere (https://thorsphere.com)
//
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Use is governed by the PolyForm Noncommercial License 1.0.0 that can be
// found in the LICENSE.md file. Any use not permitted by the license requires a separate license.

package main

// Import packages
import (
	"context" // Import the context package for initializing the Firestore repository.
	"fmt"     // Import the fmt package for formatting startup log messages.
	"os"      // Import the os package for reading environment variables and exiting on fatal errors.
	"strings" // Import the strings package for trimming environment variable values.

	"github.com/thorsphere/lpsrv"         // Import the lpsrv package for Cloud Run server lifecycle and required env loading.
	"github.com/thorsphere/tserr"         // Import the tserr package for structured error wrapping.
	"github.com/thorsphere/tseventserver" // Import the tseventserver package for EventServer and FirestoreEventRepository.
	"github.com/thorsphere/tslog"         // Import the tslog package for structured service logging.
)

// The following constants define environment variable names, defaults, and service metadata for the Cloud Run binary.
const (
	serviceName      = "EventServer"             // The service display name written to lpsrv startup logs.
	apiTokenEnv      = "API_TOKEN"               // The environment variable supplying the bearer authentication token.
	gcpProjectEnv    = "GOOGLE_CLOUD_PROJECT"    // The environment variable supplying the Google Cloud project ID.
	emulatorHostEnv  = "FIRESTORE_EMULATOR_HOST" // The environment variable supplying the local Firestore emulator address.
	defaultEmuProjID = "demo-project"            // The fallback project ID used when running against the Firestore emulator.
)

// run initializes configuration, the Firestore repository, and EventServer,
// then runs the HTTP server until SIGINT or SIGTERM is received.
func run() error {
	// Require API_TOKEN to be explicitly configured so deployments never fall back to a hardcoded secret.
	tok, err := lpsrv.RequireEnv(apiTokenEnv)
	// Fail fast if API_TOKEN is unset or blank.
	if err != nil {
		// Return the missing environment variable error.
		return err
	}
	// Read the Google Cloud project ID from the environment.
	projectID := strings.TrimSpace(os.Getenv(gcpProjectEnv))
	// Check whether the local Firestore emulator is configured.
	if emulatorHost := strings.TrimSpace(os.Getenv(emulatorHostEnv)); emulatorHost != "" {
		// Default the project ID to a dummy value when using the emulator without GOOGLE_CLOUD_PROJECT.
		if projectID == "" {
			// Assign the fallback emulator project ID.
			projectID = defaultEmuProjID
		}
		// Log that the service is connecting to the local Firestore emulator.
		tslog.Info(fmt.Sprintf("Initializing FirestoreEventRepository with emulator (Host: %s, Project: %s).", emulatorHost, projectID))
	} else if projectID != "" {
		// Log that the service is connecting to Google Cloud Firestore.
		tslog.Info(fmt.Sprintf("Initializing FirestoreEventRepository (Project: %s).", projectID))
	} else {
		// Reject startup when neither emulator nor Google Cloud project is configured.
		return tserr.NotSet(emulatorHostEnv + " and " + gcpProjectEnv)
	}
	// Initialize the Firestore-backed event repository.
	repo, err := tseventserver.NewFirestoreEventRepository(context.Background(), projectID)
	// Return an error if repository initialization fails.
	if err != nil {
		// Wrap the initialization error with operation context.
		return tserr.Op(&tserr.OpArgs{Op: "Initialize Event Repository", Fn: "run", Err: err})
	}
	// Close the repository after the HTTP server has finished draining in-flight requests.
	defer func() {
		// Close the repository and log any cleanup error.
		if closeErr := repo.Close(); closeErr != nil {
			// Log the repository close failure via tslog.
			tslog.Error(tserr.Op(&tserr.OpArgs{Op: "repo.Close", Fn: "run", Err: closeErr}))
		}
	}()
	// Construct the HTTP handler with the initialized repository and bearer token.
	api, err := tseventserver.NewEventServer(repo, tok)
	// Return an error if EventServer construction fails (for example, invalid token syntax).
	if err != nil {
		// Wrap the server construction error with operation context.
		return tserr.Op(&tserr.OpArgs{Op: "NewEventServer", Fn: "run", Err: err})
	}
	// Start the Cloud Run HTTP server and block until graceful shutdown completes.
	return lpsrv.Run(api, lpsrv.WithName(serviceName))
}

// main invokes run and exits with a non-zero status code if startup or shutdown fails.
func main() {
	// Execute the service lifecycle and log any fatal error.
	if err := run(); err != nil {
		// Log the error using structured logging compatible with Cloud Logging.
		tslog.Error(err)
		// Exit with a non-zero status code to signal failure to Cloud Run.
		os.Exit(1)
	}
}
