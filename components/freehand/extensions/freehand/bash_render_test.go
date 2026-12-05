// SPDX-License-Identifier: MIT

package freehand

import (
	"strings"
	"testing"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
	"github.com/MichaelKinsy/PiG/extensions/sdk/tui"
)

func TestBashCallDescriptionAndExpansion(t *testing.T) {
	args := map[string]any{"description": "Check the working tree", "command": "git status --short\nprintf 'done\\n'"}
	collapsed, err := renderBashCall(sdk.Context{}, args, sdk.ToolRenderContext{}, 80)
	if err != nil || len(collapsed) != 1 || collapsed[0] != args["description"] {
		t.Fatalf("collapsed call should show only its description: %q (%v)", collapsed, err)
	}
	expanded, err := renderBashCall(sdk.Context{}, args, sdk.ToolRenderContext{Expanded: true}, 80)
	if err != nil || len(expanded) < 3 || !strings.Contains(strings.Join(expanded, "\n"), "$ git status --short\nprintf 'done\\n'") {
		t.Fatalf("expanded call should reveal the full command: %q (%v)", expanded, err)
	}
}

func TestBashCallFallbackAndTerminalSafety(t *testing.T) {
	for _, args := range []map[string]any{nil, {"command": "secret raw command"}, {"description": 123}} {
		lines, err := renderBashCall(sdk.Context{}, args, sdk.ToolRenderContext{}, 80)
		if err != nil || len(lines) != 1 || lines[0] != "Run Bash command" {
			t.Fatalf("missing description fallback: %q (%v)", lines, err)
		}
	}
	args := map[string]any{"description": "\x1b[31mInspect\x1b[0m\nfiles\x07 界界界", "command": "printf '\x1b[2Jhello'\nls\x07"}
	for _, expanded := range []bool{false, true} {
		for width := 0; width < 60; width++ {
			lines, err := renderBashCall(sdk.Context{}, args, sdk.ToolRenderContext{Expanded: expanded}, width)
			if err != nil {
				t.Fatal(err)
			}
			for _, line := range lines {
				if tui.VisibleWidth(line) > width || strings.ContainsAny(tui.StripTerminalSequences(line), "\x07\n") || strings.Contains(line, "[2J") || strings.Contains(line, "[31m") {
					t.Fatalf("unsafe or over-wide call at width %d: %q", width, lines)
				}
			}
		}
	}
}
