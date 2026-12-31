// SPDX-License-Identifier: MIT

package freehand_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/Pi-in-Go/PiG/extensions/sdk"
	freehand "github.com/Pi-in-Go/pig-freehand/components/freehand/extensions/freehand"
)

func TestRegistrationSingleBashToolAndHandlers(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, ".freehand")
	ext := freehand.NewForTest(time.Now, sessionDir)
	h := startHost(t, ext, cwd)

	if h.register.Name != "freehand" {
		t.Fatalf("expected extension name freehand, got %q", h.register.Name)
	}
	if len(h.register.Tools) != 1 {
		t.Fatalf("expected exactly 1 tool (bash), got %d", len(h.register.Tools))
	}
	var tool struct {
		Name        string `json:"name"`
		RendersCall bool   `json:"renders_call"`
	}
	if err := json.Unmarshal(h.register.Tools[0], &tool); err != nil {
		t.Fatalf("unmarshal tool: %v", err)
	}
	if !tool.RendersCall {
		t.Fatal("bash must register its description-first call renderer")
	}
	if tool.Name != "bash" {
		t.Fatalf("expected single tool named bash, got %q", tool.Name)
	}
	var schema struct {
		Parameters struct {
			Required []string `json:"required"`
		} `json:"parameters"`
	}
	if err := json.Unmarshal(h.register.Tools[0], &schema); err != nil {
		t.Fatalf("unmarshal bash schema: %v", err)
	}
	if !slices.Equal(schema.Parameters.Required, []string{"command"}) {
		t.Fatalf("bash schema must require only command (description is optional), got %v", schema.Parameters.Required)
	}

	h.mu.Lock()
	h.activeTools = []string{"bash", "other_tool"}
	h.mu.Unlock()
	resp := h.emit(sdk.EventSessionStart, map[string]any{})
	if resp.Error != nil {
		t.Fatalf("session_start error: %+v", resp.Error)
	}
	h.mu.Lock()
	active := append([]string(nil), h.activeTools...)
	h.mu.Unlock()
	if !slices.Equal(active, []string{"bash", "other_tool"}) {
		t.Fatalf("Freehand must leave tool policy to the Piglet, got %v", active)
	}
}

func TestBashCallRendererOverSDKWire(t *testing.T) {
	cwd := t.TempDir()
	h := startHost(t, freehand.NewForTest(time.Now, filepath.Join(cwd, "scratch")), cwd)
	for _, expanded := range []bool{false, true} {
		response := h.request(map[string]any{
			"method": "render_tool", "tool": "bash",
			"args": map[string]any{
				"card": "bash-card", "phase": "call", "width": 80,
				"args":    map[string]any{"description": "Inspect repository", "command": "git status --short"},
				"context": map[string]any{"expanded": expanded},
			},
		})
		if response.Error != nil {
			t.Fatalf("render_tool error: %+v", response.Error)
		}
		lines, err := json.Marshal(response.Result["lines"])
		if err != nil || !strings.Contains(string(lines), "Inspect repository") ||
			strings.Contains(string(lines), "git status --short") != expanded {
			t.Fatalf("unexpected rendered call (expanded=%t): %s (%v)", expanded, lines, err)
		}
	}
}

func TestSystemPromptVerbatimAndCompactionCancelled(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	ext := freehand.NewForTest(time.Now, sessionDir)
	h := startHost(t, ext, cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})

	compactResp := h.emit(sdk.EventSessionBeforeCompact, map[string]any{})
	if compactResp.Error != nil {
		t.Fatalf("session_before_compact error: %+v", compactResp.Error)
	}
	if cancel, _ := compactResp.Result["cancel"].(bool); !cancel {
		t.Fatalf("expected session_before_compact to return cancel=true, got %+v", compactResp.Result)
	}

	basResp := h.emit(sdk.EventBeforeAgentStart, map[string]any{
		"prompt":       "solve task",
		"systemPrompt": "old default prompt",
		"systemPromptOptions": map[string]any{
			"customPrompt": "old",
			"sections":     map[string]any{"guidelines": "use read tool"},
		},
	})
	if basResp.Error != nil {
		t.Fatalf("before_agent_start error: %+v", basResp.Error)
	}

	promptOpts, _ := basResp.Result["_pigPromptOptions"].(map[string]any)
	promptResult, _ := basResp.Result["_pigPromptResult"].(map[string]any)
	customPrompt, _ := promptOpts["customPrompt"].(string)
	directPrompt, _ := promptResult["systemPrompt"].(string)

	wantPath := scratchTranscript(t, sessionDir)
	for label, sp := range map[string]string{"customPrompt": customPrompt, "systemPrompt": directPrompt} {
		if strings.Contains(sp, "Tool: bash") || strings.Contains(sp, "<tools>") {
			t.Fatalf("%s must not repeat the native tool declarations: %q", label, sp)
		}
		if !strings.Contains(sp, "Nothing else is decided for you.") {
			t.Fatalf("%s missing core Freehand statement: %q", label, sp)
		}
		if !strings.Contains(sp, wantPath) {
			t.Fatalf("%s missing transcript path %q: %q", label, wantPath, sp)
		}
		if !strings.Contains(sp, `"type":"image","mimeType":"image/png","data":"<base64>"`) {
			t.Fatalf("%s missing PiG image block: %q", label, sp)
		}
	}
	if sections, ok := basResp.Result["_pigPromptSections"].(map[string]any); ok && len(sections) != 0 {
		t.Fatalf("expected preset sections to be cleared, got %+v", sections)
	}
}

func TestBashToolExecutionTimeoutAndStatusFooter(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	t0 := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	now := t0
	ext := freehand.NewForTest(func() time.Time { return now }, sessionDir)
	h := startHost(t, ext, cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})
	_ = h.emit(sdk.EventTurnStart, map[string]any{})
	_ = h.emit(sdk.EventMessageEnd, map[string]any{
		"message": map[string]any{
			"role":  "assistant",
			"model": "claude-opus-5-5",
			"usage": map[string]any{
				"input":     10000,
				"cacheRead": 2000,
				"output":    500,
			},
		},
	})
	now = t0.Add(90 * time.Second)

	resp := h.execTool("bash", map[string]any{
		"command": "echo 'hello freehand'",
	})
	if resp.Error != nil {
		t.Fatalf("bash tool error: %+v", resp.Error)
	}
	content := extractToolText(resp.Result)
	if !strings.Contains(content, "hello freehand") {
		t.Fatalf("expected command output in result, got: %q", content)
	}
	if !strings.Contains(content, "[exit code: 0]") {
		t.Fatalf("expected exit code 0 in result, got: %q", content)
	}

	toResp := h.execTool("bash", map[string]any{
		"command":   "sleep 10",
		"timeout_s": 1,
	})
	if toResp.Error != nil {
		t.Fatalf("bash timeout tool call failed at transport: %+v", toResp.Error)
	}
	toContent := extractToolText(toResp.Result)
	if !strings.Contains(toContent, "[timed out after 1s; process group killed]") {
		t.Fatalf("expected timeout notice, got: %q", toContent)
	}
	if !strings.Contains(toContent, "[exit code: 124]") {
		t.Fatalf("expected exit code 124 on timeout, got: %q", toContent)
	}

	final := map[string]any{"role": "assistant", "content": "done", "stopReason": "stop"}
	history := []any{map[string]any{"role": "user", "content": "task"}, final}
	resp = h.emit(sdk.EventTurnEnd, map[string]any{
		"message": final,
		"context": map[string]any{"contextMessages": history},
	})
	if resp.Error != nil {
		t.Fatalf("turn_end error: %+v", resp.Error)
	}
	raw, err := os.ReadFile(scratchTranscript(t, sessionDir))
	if err != nil {
		t.Fatal(err)
	}
	boundary, _ := resp.Result["_pigBoundaryResult"].(map[string]any)
	entry, _ := json.Marshal(boundary["entries"])
	if strings.Count(string(entry), "[harness] turn 1 |") != 1 ||
		!strings.Contains(string(entry), "1.5 min elapsed") || !strings.Contains(string(raw), `"content": "done"`) {
		t.Fatalf("expected final reply in scratch and one native meter entry, got transcript %s and entries %s", raw, entry)
	}
}

func TestTranscriptSelfManagementAdoptAndRollback(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	ext := freehand.NewForTest(time.Now, sessionDir)
	h := startHost(t, ext, cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})
	_ = h.emit(sdk.EventTurnStart, map[string]any{})

	msgs1 := []any{
		map[string]any{"role": "user", "content": "initial task"},
		map[string]any{"role": "assistant", "content": "verbose log output 1"},
	}
	ctxResp1 := h.emit(sdk.EventContext, map[string]any{"messages": msgs1})
	if ctxResp1.Error != nil {
		t.Fatalf("context event 1 error: %+v", ctxResp1.Error)
	}

	transcriptPath := scratchTranscript(t, sessionDir)
	if _, err := os.Stat(transcriptPath); err != nil {
		t.Fatalf("expected transcript.json to exist: %v", err)
	}

	edited := map[string]any{
		"items": []any{
			map[string]any{"role": "user", "content": "initial task (pruned)"},
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "image", "mimeType": "image/png", "data": "iVBORw0KGgo="},
				},
			},
		},
	}
	rawEdited, _ := json.MarshalIndent(edited, "", " ")
	if err := os.WriteFile(transcriptPath, rawEdited, 0o644); err != nil {
		t.Fatalf("write edited transcript: %v", err)
	}

	msgs2 := append(append([]any(nil), msgs1...), map[string]any{"role": "toolResult", "content": "latest tool output"})
	ctxResp2 := h.emit(sdk.EventContext, map[string]any{"messages": msgs2})
	if ctxResp2.Error != nil {
		t.Fatalf("context event 2 error: %+v", ctxResp2.Error)
	}
	adopted, ok := ctxResp2.Result["messages"].([]any)
	if !ok {
		t.Fatalf("expected adopted messages in context response, got %+v", ctxResp2.Result)
	}
	if len(adopted) != 4 {
		t.Fatalf("expected 2 edited messages, 1 preserved message, and 1 edit note, got %+v", adopted)
	}

	if err := os.WriteFile(transcriptPath, []byte("{not valid json"), 0o644); err != nil {
		t.Fatalf("write corrupt transcript: %v", err)
	}
	ctxResp3 := h.emit(sdk.EventContext, map[string]any{"messages": msgs2})
	if ctxResp3.Error != nil {
		t.Fatalf("context event 3 error: %+v", ctxResp3.Error)
	}
	revertedRaw, err := os.ReadFile(transcriptPath)
	if err != nil {
		t.Fatalf("read reverted transcript: %v", err)
	}
	var check map[string]any
	if err := json.Unmarshal(revertedRaw, &check); err != nil {
		t.Fatalf("expected reverted transcript.json to be valid JSON, got error: %v", err)
	}

	messages, _ := json.Marshal(ctxResp3.Result["messages"])
	if !strings.Contains(string(messages), "transcript.json could not be loaded") ||
		!strings.Contains(string(messages), "initial task (pruned)") {
		t.Fatalf("expected restored context and rollback warning in next model request, got: %s", messages)
	}
}

func TestMalformedPiGEventsLeaveTranscriptIntact(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	h := startHost(t, freehand.NewForTest(time.Now, sessionDir), cwd)
	if response := h.emit(sdk.EventSessionStart, nil); response.Error != nil {
		t.Fatalf("session_start failed: %+v", response.Error)
	}
	history := []any{map[string]any{"role": "user", "content": "keep this"}}
	if response := h.emit(sdk.EventContext, map[string]any{"messages": history}); response.Error != nil {
		t.Fatalf("initial context failed: %+v", response.Error)
	}
	for _, event := range []struct {
		name    string
		payload map[string]any
	}{
		{sdk.EventContext, map[string]any{"messages": "not an array"}},
		{sdk.EventContext, map[string]any{"messages": []any{map[string]any{"role": 42}}}},
		{sdk.EventAfterProviderResponse, map[string]any{"status": "400"}},
		{sdk.EventMessageEnd, map[string]any{"message": map[string]any{
			"role": "assistant", "usage": map[string]any{"input": 1.5},
		}}},
		{sdk.EventTurnEnd, map[string]any{
			"context": map[string]any{"contextMessages": []any{}},
			"message": map[string]any{"role": "assistant", "stopReason": true},
		}},
	} {
		if response := h.emit(event.name, event.payload); response.Error == nil {
			t.Fatalf("%s accepted malformed payload %v", event.name, event.payload)
		}
	}
	raw, err := os.ReadFile(scratchTranscript(t, sessionDir))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "keep this") {
		t.Fatalf("malformed event replaced the transcript: %s", raw)
	}
}

func TestBashRejectsMalformedArgumentsBeforeRunning(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	h := startHost(t, freehand.NewForTest(time.Now, sessionDir), cwd)
	if response := h.emit(sdk.EventSessionStart, nil); response.Error != nil {
		t.Fatalf("session_start failed: %+v", response.Error)
	}
	response := h.execTool("bash", map[string]any{
		"command": "touch should-not-exist", "timeout_s": []int{1},
	})
	if response.Error != nil || response.Result["is_error"] != true ||
		!strings.Contains(extractToolText(response.Result), "invalid arguments") {
		t.Fatalf("expected a model-visible tool error, got %+v", response)
	}
	if _, err := os.Stat(filepath.Join(cwd, "should-not-exist")); !os.IsNotExist(err) {
		t.Fatalf("invalid tool call reached the shell: %v", err)
	}
}

func TestFreehandSlashCommand(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	ext := freehand.NewForTest(time.Now, sessionDir)
	h := startHost(t, ext, cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})
	resp := h.execCommand("freehand", "status")
	if resp.Error != nil {
		t.Fatalf("/freehand status error: %+v", resp.Error)
	}
	h.mu.Lock()
	notices := append([]string(nil), h.notices...)
	h.mu.Unlock()
	if len(notices) == 0 || !strings.Contains(notices[0], "[harness] turn 0") {
		t.Fatalf("expected status notice from /freehand status, got %v", notices)
	}
}

func TestTranscriptPrunePersistsAcrossSubsequentTurns(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	ext := freehand.NewForTest(time.Now, sessionDir)
	h := startHost(t, ext, cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})
	_ = h.emit(sdk.EventTurnStart, map[string]any{})

	hostMsgs1 := []any{
		map[string]any{"role": "user", "content": "task"},
		map[string]any{"role": "assistant", "content": "old step 1"},
		map[string]any{"role": "toolResult", "content": "huge log 1"},
	}
	_ = h.emit(sdk.EventContext, map[string]any{"messages": hostMsgs1})

	transcriptPath := scratchTranscript(t, sessionDir)
	pruned, _ := json.MarshalIndent(map[string]any{"items": []any{hostMsgs1[0]}}, "", " ")
	if err := os.WriteFile(transcriptPath, pruned, 0o644); err != nil {
		t.Fatalf("write pruned transcript: %v", err)
	}

	hostMsgs2 := append(append([]any(nil), hostMsgs1...),
		map[string]any{"role": "assistant", "content": "step 2"},
		map[string]any{"role": "toolResult", "content": "ok 2"},
	)
	resp2 := h.emit(sdk.EventContext, map[string]any{"messages": hostMsgs2})
	msgs2, _ := resp2.Result["messages"].([]any)
	if len(msgs2) != 4 {
		t.Fatalf("turn 2: expected 4 messages, got %d", len(msgs2))
	}

	hostMsgs3 := append(append([]any(nil), hostMsgs2...),
		map[string]any{"role": "assistant", "content": "step 3"},
		map[string]any{"role": "toolResult", "content": "ok 3"},
	)
	resp3 := h.emit(sdk.EventContext, map[string]any{"messages": hostMsgs3})
	msgs3, _ := resp3.Result["messages"].([]any)
	if len(msgs3) != 6 {
		t.Fatalf("turn 3: expected 6 messages with the pruning applied, got %d", len(msgs3))
	}
}

func TestConfigOverridesAndOutputTruncation(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgJSON := `{"tool_output_max_chars": 80, "status_line": false}`
	if err := os.WriteFile(filepath.Join(sessionDir, "config.json"), []byte(cfgJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	ext := freehand.NewForTest(time.Now, sessionDir)
	h := startHost(t, ext, cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})
	_ = h.emit(sdk.EventTurnStart, map[string]any{})

	resp := h.execTool("bash", map[string]any{
		"command": "printf 'A%.0s' {1..200}",
	})
	if resp.Error != nil {
		t.Fatalf("bash error: %+v", resp.Error)
	}
	out := extractToolText(resp.Result)
	if !strings.Contains(out, "chars omitted; full output saved to") {
		t.Fatalf("expected middle-truncation notice with saved path, got: %q", out)
	}
	if strings.Contains(out, "[harness] turn") {
		t.Fatalf("expected status_line=false to suppress [harness] footer, got: %q", out)
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(scratchTranscript(t, sessionDir)), "log", "outputs", "turn_*.txt"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected saved full output under log/outputs/, got %v (err=%v)", matches, err)
	}
}

func TestEnhancedPreservesNativePromptInputsAndToolSelection(t *testing.T) {
	cwd := t.TempDir()
	h := startHost(t, freehand.NewEnhancedForTest(time.Now, filepath.Join(cwd, "scratch")), cwd)
	h.mu.Lock()
	h.activeTools = []string{"bash", "read", "user_tool"}
	h.mu.Unlock()
	for range 2 {
		response := h.emit(sdk.EventSessionStart, map[string]any{})
		if response.Error != nil {
			t.Fatalf("session_start: %+v", response.Error)
		}
	}
	h.mu.Lock()
	active := slices.Clone(h.activeTools)
	h.mu.Unlock()
	if !slices.Equal(active, []string{"bash", "read", "user_tool", "codemode"}) {
		t.Fatalf("Enhanced must add CodeMode without removing or duplicating tools: %v", active)
	}
	response := h.emit(sdk.EventBeforeAgentStart, map[string]any{
		"systemPromptOptions": map[string]any{
			"customPrompt": "USER_SYSTEM_INSTRUCTIONS", "appendSystemPrompt": "USER_APPEND_INSTRUCTIONS",
			"sections":      map[string]any{"mcp_servers": "MCP_SERVER_SUMMARY", "user_section": "EXTENSION_INSTRUCTIONS"},
			"contextFiles":  []any{map[string]any{"path": "AGENTS.md", "content": "PROJECT_INSTRUCTIONS"}},
			"skills":        []any{map[string]any{"name": "review", "description": "Review code", "filePath": "/skills/review/SKILL.md"}},
			"selectedTools": active,
		},
	})
	if response.Error != nil {
		t.Fatalf("before_agent_start: %+v", response.Error)
	}
	options, _ := response.Result["_pigPromptOptions"].(map[string]any)
	prompt, _ := options["customPrompt"].(string)
	if !strings.Contains(prompt, "Nothing else is decided for you.") || strings.Contains(prompt, "Tool: bash") {
		t.Fatalf("incorrect Enhanced preamble: %q", prompt)
	}
	if result, _ := response.Result["_pigPromptResult"].(map[string]any); result["systemPrompt"] != nil {
		t.Fatal("Enhanced must not force an exact system prompt")
	}
	raw, _ := json.Marshal(options)
	for _, marker := range []string{"USER_SYSTEM_INSTRUCTIONS", "USER_APPEND_INSTRUCTIONS", "MCP_SERVER_SUMMARY", "EXTENSION_INSTRUCTIONS", "PROJECT_INSTRUCTIONS", "/skills/review/SKILL.md"} {
		if !strings.Contains(string(raw), marker) {
			t.Fatalf("Enhanced lost %q from native prompt inputs: %s", marker, raw)
		}
	}
	compact := h.emit(sdk.EventSessionBeforeCompact, map[string]any{})
	if compact.Error != nil || compact.Result["cancel"] != true {
		t.Fatal("Enhanced must retain model-managed context")
	}
}

func TestOverflowErrorsDoNotTriggerTranscriptEditRollback(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	h := startHost(t, freehand.NewForTest(time.Now, sessionDir), cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})
	_ = h.emit(sdk.EventTurnStart, map[string]any{})

	msgs := []any{map[string]any{"role": "user", "content": "initial task"}}
	if resp := h.emit(sdk.EventContext, map[string]any{"messages": msgs}); resp.Error != nil {
		t.Fatalf("context 1: %+v", resp.Error)
	}

	transcriptPath := scratchTranscript(t, sessionDir)
	edited, _ := json.MarshalIndent(map[string]any{"items": []any{map[string]any{"role": "user", "content": "pruned"}}}, "", " ")
	if err := os.WriteFile(transcriptPath, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	if resp := h.emit(sdk.EventContext, map[string]any{"messages": msgs}); resp.Error != nil {
		t.Fatalf("context 2: %+v", resp.Error)
	}

	_ = h.emit(sdk.EventAfterProviderResponse, map[string]any{"status": 400})
	endResp := h.emit(sdk.EventTurnEnd, map[string]any{
		"context": map[string]any{"contextMessages": msgs},
		"message": map[string]any{
			"role":         "assistant",
			"stopReason":   "error",
			"errorMessage": "400: exceeded the model's context size",
		},
	})
	if endResp.Error != nil {
		t.Fatalf("turn_end: %+v", endResp.Error)
	}
	raw, err := os.ReadFile(transcriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "pruned") {
		t.Fatalf("overflow error wrongly rolled back edited transcript: %s", raw)
	}
	settleResp := h.emit(sdk.EventAgentBeforeSettle, map[string]any{
		"outcome": "error",
		"context": map[string]any{"contextMessages": msgs},
	})
	if settleResp.Error != nil {
		t.Fatalf("agent_before_settle: %+v", settleResp.Error)
	}
	if boundary, ok := settleResp.Result["_pigBoundaryResult"].(map[string]any); ok {
		if cont, _ := boundary["continue"].(bool); cont {
			t.Fatalf("overflow error should not trigger transcript-rollback retry: %+v", boundary)
		}
	}
}
