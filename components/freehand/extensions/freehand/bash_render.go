// SPDX-License-Identifier: MIT

package freehand

import (
	"strings"
	"unicode"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
	"github.com/MichaelKinsy/PiG/extensions/sdk/tui"
)

// Keep shell syntax out of the collapsed card, but available with Ctrl+O.
func renderBashCall(_ sdk.Context, args map[string]any, render sdk.ToolRenderContext, width int) ([]string, error) {
	description, _ := args["description"].(string)
	label := footerLabel(description)
	if label == "" {
		label = "Run Bash command"
	}
	if width <= 0 {
		return []string{}, nil
	}
	lines := []string{tui.TruncateToWidth(label, width, "…", false)}
	if render.Expanded {
		command, _ := args["command"].(string)
		command = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) && r != '\n' && r != '\t' {
				return -1
			}
			return r
		}, tui.StripTerminalSequences(command))
		if command != "" {
			lines = append(lines, tui.WrapTextWithAnsi("$ "+command, width)...)
		}
	}
	return lines, nil
}
