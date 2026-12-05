// SPDX-License-Identifier: MIT

package freehand

import (
	"path/filepath"
	"time"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

func NewForTest(now func() time.Time, root string) *sdk.Extension {
	return newExtension(runtimeOptions{
		now:         now,
		scratchRoot: root,
		configPath:  filepath.Join(root, "config.json"),
	})
}

func NewEnhancedForTest(now func() time.Time, root string) *sdk.Extension {
	return newExtension(runtimeOptions{
		now: now, scratchRoot: root, configPath: filepath.Join(root, "config.json"), enhanced: true,
	})
}
