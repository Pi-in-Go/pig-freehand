// SPDX-License-Identifier: MIT

package freehand

import (
	"time"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

// NewForTest builds the freehand extension with injectable environment, clock,
// and session directory for deterministic unit and wire-level tests.
func NewForTest(getenv func(string) string, now func() time.Time, sessionDir string) *sdk.Extension {
	return newExtension(options{
		getenv:     getenv,
		now:        now,
		sessionDir: sessionDir,
	})
}
