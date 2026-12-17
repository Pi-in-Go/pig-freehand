// SPDX-License-Identifier: MIT

package enhanced

import (
	sdk "github.com/Pi-in-Go/PiG/extensions/sdk"
	freehand "github.com/Pi-in-Go/pig-freehand/components/freehand/extensions/freehand"
)

// Extension adds Freehand memory and metering to PiG's native integrations.
func Extension() *sdk.Extension {
	return freehand.EnhancedExtension()
}
