// Required Notice: Copyright (c) 2026 thorsphere (https://thorsphere.com)
//
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Use is governed by the PolyForm Noncommercial License 1.0.0 that can be
// found in the LICENSE.md file. Any use not permitted by the license requires a separate license.

package tseventserver

// Import standard library packages and third-party packages for database/sql, time, and custom error handling and file I/O utilities.
import (
	"context" // database/sql for interacting with the SQLite database

	"github.com/thorsphere/tstrading" // tstrading for trading economic events
)

// EventRepository defines the interface for managing economic events in a storage system.
type EventRepository interface {
	Store(ctx context.Context, event *tstrading.Event) error                              // Store saves a new economic event to the repository. If it already exists, it should update the existing record.
	GetByPeriod(ctx context.Context, period *tstrading.Period) ([]tstrading.Event, error) // GetByPeriod retrieves economic events that occurred within a specified time period.
	Close() error                                                                         // Close releases any resources held by the repository, such as database connections.
}
