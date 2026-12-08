package frontend

import (
	"fmt"
	"strings"
	"unicode"

	fe "github.com/MichaelKinsy/PiG/extensions/sdk/frontend"
	"github.com/MichaelKinsy/PiG/extensions/sdk/tui"
	ternfe "github.com/MichaelKinsy/pigpen/piglets/pig-tern/frontend"
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

const (
	freehandBrandName    = "freehand-enhanced"
	freehandBrandVersion = "0.1.1"
	freehandSubtitle     = "Editable transcript.json memory · CodeMode, MCP, skills · /freehand"
)

// Frontend is the factory symbol discovered by PiG's fused Piglet builder.
// Inside Tern (TERM_PROGRAM=tern, not inside a multiplexer, PIG_TUI_NATIVE!=0)
// it opens pig-tern's native session with freehand-enhanced's brand and hooks;
// outside Tern it returns (nil, nil) so PiG's stock terminal UI runs unchanged.
func Frontend() fe.Frontend {
	return freehandNativeFrontend{
		inner: ternfe.FrontendWith(ternfe.Options{
			Brand: &ternfe.Brand{
				Name:    freehandBrandName,
				Version: freehandBrandVersion,
				Welcome: freehandWelcomeNode,
			},
			ToolMapper:      freehandToolMapper,
			DockLinesMapper: freehandDockLinesMapper,
			FooterFilter:    freehandFooterFilter,
			StructuredTranscript: fe.StructuredTranscriptOptions{
				Toasts:         true,
				AssistantTurns: true,
				FormCards:      true,
			},
		}),
	}
}

type freehandNativeFrontend struct {
	inner fe.Frontend
}

func (f freehandNativeFrontend) Open(env fe.Env) (fe.Session, error) {
	if env.Getenv == nil {
		return nil, nil
	}
	return f.inner.Open(env)
}

func freehandWelcomeNode(ctx ternfe.WelcomeContext) (tern.WireNode, bool) {
	name := strings.TrimSpace(ctx.Name)
	if name == "" {
		name = freehandBrandName
	}
	head := name
	if v := strings.TrimSpace(ctx.Version); v != "" {
		head += " v" + strings.TrimPrefix(v, "v")
	}
	return tern.WireNode{
		ID: ctx.ID,
		K:  tern.KindCard,
		P: map[string]any{
			"role": "freehand.welcome",
			"head": head,
		},
		C: []tern.WireNode{
			{
				ID: ctx.ID + ".sub",
				K:  tern.KindText,
				P: map[string]any{
					"spans": []any{
						map[string]any{"t": freehandSubtitle, "s": "muted"},
					},
				},
			},
		},
	}, true
}

// freehandToolMapper maps Freehand's single bash tool to a native Tern tool
// card whose collapsed header uses the description argument (keeping shell
// syntax inside the expandable body), matching
// components/freehand/extensions/freehand/bash_render.go:14-37.
func freehandToolMapper(id string, tool fe.ToolCard) (ternfe.ToolPresentation, bool) {
	if tool.Name != "bash" {
		return ternfe.ToolPresentation{}, false
	}
	desc, _ := tool.Arguments["description"].(string)
	label := cleanLabel(desc)
	if label == "" {
		label = "Run Bash command"
	}
	cmd, _ := tool.Arguments["command"].(string)
	cmd = sanitizeCommand(cmd)

	var badges []any
	switch tool.Status {
	case fe.ToolRunning:
		badges = append(badges, map[string]any{"text": "running", "tone": "accent"})
	case fe.ToolError:
		badges = append(badges, map[string]any{"text": "error", "tone": "error"})
	case fe.ToolDone:
		badges = append(badges, map[string]any{"text": "done", "tone": "success"})
	}

	var body []tern.WireNode
	if cmd != "" {
		body = append(body, tern.WireNode{
			ID: id + ".cmd",
			K:  tern.KindCode,
			P: map[string]any{
				"role": "freehand.bash.cmd",
				"lang": "bash",
				"text": "$ " + cmd,
			},
		})
	}
	if out := strings.TrimSpace(tool.Output); out != "" {
		body = append(body, tern.WireNode{
			ID: id + ".out",
			K:  tern.KindCode,
			P: map[string]any{
				"role": "freehand.bash.out",
				"lang": "text",
				"text": out,
			},
		})
	}

	tone := ""
	if tool.Status == fe.ToolError {
		tone = "error"
	}

	return ternfe.ToolPresentation{
		Kind:       tern.KindTool,
		Role:       "freehand.bash",
		Title:      "Bash",
		Target:     label,
		TargetKind: "text",
		Badges:     badges,
		Tone:       tone,
		Body:       body,
	}, true
}

// freehandDockLinesMapper renders Freehand's custom SetFooterRenderer output
// (components/freehand/extensions/freehand/footer.go:78-162) as structured
// native Tern text rows instead of raw ANSI lines.
func freehandDockLinesMapper(ctx ternfe.DockLinesContext) ([]tern.Element, bool) {
	if !isFreehandFooter(ctx.Lines.Lines) {
		return nil, false
	}
	var rows []tern.Element
	for i, raw := range ctx.Lines.Lines {
		plain := strings.TrimSpace(tui.StripTerminalSequences(raw))
		if plain == "" {
			continue
		}
		style := "dim"
		if strings.Contains(plain, "ctx ") {
			style = "muted"
		}
		rows = append(rows, ui.Text{
			Common: ui.Common{
				Key:  fmt.Sprintf("footer.%d", i),
				Role: "freehand.footer.row",
			},
			Spans: []ui.Span{{T: plain, S: style}},
		})
	}
	if len(rows) == 0 {
		return nil, true
	}
	return []tern.Element{
		ui.Col{
			Common:   ui.Common{Key: "freehand.footer", Role: "freehand.footer"},
			Children: rows,
		},
	}, true
}

func isFreehandFooter(lines []string) bool {
	for _, raw := range lines {
		plain := tui.StripTerminalSequences(raw)
		if strings.Contains(plain, "ctx ") && strings.Contains(plain, " / ") {
			return true
		}
	}
	return false
}

func freehandFooterFilter(f fe.Footer) fe.Footer {
	if len(f.ExtensionStatuses) == 0 {
		return f
	}
	filtered := make([]string, 0, len(f.ExtensionStatuses))
	for _, s := range f.ExtensionStatuses {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			filtered = append(filtered, trimmed)
		}
	}
	f.ExtensionStatuses = filtered
	return f
}

func cleanLabel(s string) string {
	s = tui.StripTerminalSequences(s)
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func sanitizeCommand(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, tui.StripTerminalSequences(s))
}
