package frontend

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	fe "github.com/MichaelKinsy/PiG/extensions/sdk/frontend"
	"github.com/MichaelKinsy/pigpen/piglets/pig-tern/frontend/terntest"
)

func mustMarshalFH(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func TestOpenDeclinesOutsideTern(t *testing.T) {
	sess, err := Frontend().Open(fe.Env{
		Getenv: func(k string) string {
			if k == "TERM_PROGRAM" {
				return "xterm-256color"
			}
			return ""
		},
	})
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	if sess != nil {
		t.Fatalf("expected nil session outside Tern, got %T", sess)
	}
}

func TestTernNativeBrandWelcomeBashAndFooter(t *testing.T) {
	host := terntest.NewHost(t)
	sess := host.OpenReady(Frontend(), nil)

	st, ok := sess.(fe.StructuredTranscriptSession)
	if !ok {
		t.Fatalf("native session does not implement fe.StructuredTranscriptSession")
	}
	opts := st.StructuredTranscript()
	if !opts.Toasts || !opts.AssistantTurns || !opts.FormCards {
		t.Fatalf("StructuredTranscript = %+v, want all true", opts)
	}

	ops := host.ApplyOps(
		fe.Op{
			Kind:   fe.Insert,
			Region: fe.RegionMain,
			ID:     "header",
			Index:  0,
			Node: fe.Lines{
				Lines: []string{"  pig v0.9.0", "  ctrl+o expand · esc interrupt"},
				Click: &fe.Area{Row: 0, Column: 0, Rows: 2, Columns: 6},
			},
		},
		fe.Op{
			Kind:   fe.Insert,
			Region: fe.RegionMain,
			ID:     "tool.bash.1",
			Index:  1,
			Node: fe.ToolCard{
				Name:   "bash",
				Status: fe.ToolDone,
				Arguments: map[string]any{
					"description": "Read the second line of notes.txt",
					"command":     "sed -n '2p' notes.txt",
				},
				Output:  "beta\n[exit code: 0]",
				Elapsed: 50 * time.Millisecond,
			},
		},
		fe.Op{
			Kind:   fe.Insert,
			Region: fe.RegionDock,
			ID:     "footer.custom",
			Index:  0,
			Node: fe.Lines{
				Lines: []string{
					"/tmp/work (main)",
					"ctx ~626 / 1.1m (0.1%) · ↑577 · ↓5 · $0.001 (sub)     gpt-6.1-sol • medium",
				},
			},
		},
	)

	welcomes := terntest.NodesByRole(ops, "freehand.welcome")
	if len(welcomes) != 1 {
		t.Fatalf("expected 1 freehand.welcome card, got %d in %s", len(welcomes), mustMarshalFH(t, ops))
	}
	if head := terntest.StringProp(welcomes[0], "head"); !strings.Contains(head, freehandBrandName) {
		t.Fatalf("welcome head = %q, want %q", head, freehandBrandName)
	}

	tools := terntest.NodesByRole(ops, "freehand.bash")
	if len(tools) != 1 {
		t.Fatalf("expected 1 freehand.bash node, got %d in %s", len(tools), mustMarshalFH(t, ops))
	}
	if target := terntest.StringProp(tools[0], "target"); target != "Read the second line of notes.txt" {
		t.Fatalf("tool target = %q, want description", target)
	}

	footers := terntest.NodesByRole(ops, "freehand.footer")
	if len(footers) != 1 {
		t.Fatalf("expected 1 freehand.footer node, got %d in %s", len(footers), mustMarshalFH(t, ops))
	}

	if ignored := host.IgnoredActions(); len(ignored) != 0 {
		t.Fatalf("IgnoredActions = %+v, want empty", ignored)
	}
}
