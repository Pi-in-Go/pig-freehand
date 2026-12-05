// SPDX-License-Identifier: MIT
//go:build e2e

package freehand_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type capturedRequest struct {
	Messages []map[string]any `json:"messages"`
	Tools    []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tools"`
}

func writeSSEToolCall(w http.ResponseWriter, callID, name string, args map[string]any, promptTok, compTok int) {
	args["description"] = "Run the fixture command"
	argsJSON, _ := json.Marshal(args)
	chunks := []map[string]any{
		{
			"id":      "chatcmpl-" + callID,
			"object":  "chat.completion.chunk",
			"created": time.Now().Unix(),
			"model":   "gpt-6-astra",
			"choices": []map[string]any{{
				"index": 0,
				"delta": map[string]any{
					"role":    "assistant",
					"content": nil,
					"tool_calls": []map[string]any{{
						"index": 0,
						"id":    callID,
						"type":  "function",
						"function": map[string]any{
							"name":      name,
							"arguments": string(argsJSON),
						},
					}},
				},
				"finish_reason": nil,
			}},
		},
		{
			"id":      "chatcmpl-" + callID,
			"object":  "chat.completion.chunk",
			"created": time.Now().Unix(),
			"model":   "gpt-6-astra",
			"choices": []map[string]any{{
				"index":         0,
				"delta":         map[string]any{},
				"finish_reason": "tool_calls",
			}},
			"usage": map[string]any{
				"prompt_tokens":     promptTok,
				"completion_tokens": compTok,
				"total_tokens":      promptTok + compTok,
			},
		},
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)
	for _, ch := range chunks {
		b, _ := json.Marshal(ch)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}

func writeSSEText(w http.ResponseWriter, text string, promptTok, compTok int) {
	chunks := []map[string]any{
		{
			"id":      "chatcmpl-final",
			"object":  "chat.completion.chunk",
			"created": time.Now().Unix(),
			"model":   "gpt-6-astra",
			"choices": []map[string]any{{
				"index":         0,
				"delta":         map[string]any{"role": "assistant", "content": text},
				"finish_reason": nil,
			}},
		},
		{
			"id":      "chatcmpl-final",
			"object":  "chat.completion.chunk",
			"created": time.Now().Unix(),
			"model":   "gpt-6-astra",
			"choices": []map[string]any{{
				"index":         0,
				"delta":         map[string]any{},
				"finish_reason": "stop",
			}},
			"usage": map[string]any{
				"prompt_tokens":     promptTok,
				"completion_tokens": compTok,
				"total_tokens":      promptTok + compTok,
			},
		},
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)
	for _, ch := range chunks {
		b, _ := json.Marshal(ch)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}

type pigFixture struct {
	binary, manifest, agentDir, workDir, cacheDir string
}

func newPiGFixture(t *testing.T, providerURL string) pigFixture {
	t.Helper()
	pigBin, err := exec.LookPath("pig")
	if err != nil {
		t.Fatalf("pig binary not found on PATH: %v", err)
	}
	pigletPath := strings.TrimSpace(os.Getenv("PIG_FREEHAND_TEST_PIGLET"))
	if pigletPath == "" {
		t.Fatalf("PIG_FREEHAND_TEST_PIGLET must point to piglet.yaml (run scripts/e2e_verify.sh)")
	}

	tmp := t.TempDir()
	agentDir := filepath.Join(tmp, "agent")
	workDir := filepath.Join(tmp, "work")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}

	modelsJSON := map[string]any{
		"providers": map[string]any{
			"mock-openai": map[string]any{
				"baseUrl": providerURL + "/v1",
				"api":     "openai-completions",
				"apiKey":  "test-key",
				"models": []map[string]any{{
					"id":            "gpt-6-astra",
					"name":          "Mock GPT-6 Astra",
					"contextWindow": 200000,
					"maxTokens":     8192,
					"input":         []string{"text", "image"},
					"cost": map[string]any{
						"input":      10.0,
						"output":     50.0,
						"cacheRead":  1.0,
						"cacheWrite": 12.5,
					},
				}},
			},
		},
	}
	rawModels, _ := json.MarshalIndent(modelsJSON, "", "  ")
	if err := os.WriteFile(filepath.Join(agentDir, "models.json"), rawModels, 0o644); err != nil {
		t.Fatal(err)
	}
	return pigFixture{binary: pigBin, manifest: pigletPath, agentDir: agentDir, workDir: workDir, cacheDir: filepath.Join(tmp, "cache")}
}

func (fixture pigFixture) run(t *testing.T, prompt string, options ...string) string {
	t.Helper()
	return fixture.runPiG(t, prompt, append([]string{"--piglet", fixture.manifest}, options...)...)
}

func (fixture pigFixture) runPiG(t *testing.T, prompt string, options ...string) string {
	t.Helper()
	args := []string{"--model", "mock-openai/gpt-6-astra", "--mode", "json"}
	args = append(args, options...)
	args = append(args, "-p", prompt)
	cmd := exec.CommandContext(t.Context(), fixture.binary, args...)
	cmd.Dir = fixture.workDir
	cmd.Env = append(os.Environ(), "PIG_CODING_AGENT_DIR="+fixture.agentDir, "XDG_CACHE_HOME="+fixture.cacheDir)
	if os.Getenv("GOCACHE") == "" {
		if cache, err := os.UserCacheDir(); err == nil {
			cmd.Env = append(cmd.Env, "GOCACHE="+filepath.Join(cache, "go-build"))
		}
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pig failed (%v):\n%s", err, string(out))
	}
	return string(out)
}

func (fixture pigFixture) requireScratchReleased(t *testing.T) {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(fixture.cacheDir, "pig-freehand", "session-*"))
	if err != nil || len(dirs) != 0 {
		t.Fatalf("Freehand left session files behind after PiG exited: %v (%v)", dirs, err)
	}
}

func TestRealPiGEndToEnd(t *testing.T) {
	var mu sync.Mutex
	var captured []capturedRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var req capturedRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		captured = append(captured, req)
		turn := len(captured)
		mu.Unlock()

		switch turn {
		case 1:
			writeSSEToolCall(w, "call_1", "bash", map[string]any{
				"command": `echo 'hello from real pig' && ls -la "$FREEHAND_SESSION/transcript.json"`,
			}, 1200, 40)
		case 2:
			pruneCmd := `jq '{items: [.items[0]]} | .items[0].content += [{type:"image",mimeType:"image/png",data:"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l9sAAAAASUVORK5CYII="}]' "$FREEHAND_SESSION/transcript.json" > "$FREEHAND_SESSION/transcript.json.edit" && mv "$FREEHAND_SESSION/transcript.json.edit" "$FREEHAND_SESSION/transcript.json" && echo PRUNED_OK`
			writeSSEToolCall(w, "call_2", "bash", map[string]any{
				"command":   pruneCmd,
				"timeout_s": 15,
			}, 2400, 60)
		case 3:
			writeSSEToolCall(w, "call_3", "bash", map[string]any{
				"command":   "sleep 5",
				"timeout_s": 1,
			}, 900, 30)
		default:
			writeSSEText(w, "ALL_FREEHAND_E2E_CHECKS_DONE", 800, 30)
		}
	}))
	defer srv.Close()

	fixture := newPiGFixture(t, srv.URL)
	sessions := filepath.Join(fixture.workDir, "pig-sessions")
	out := fixture.run(t, "Run the end-to-end Freehand verification.", "--no-session", "--session-dir", sessions)
	fixture.requireScratchReleased(t)
	logs, err := filepath.Glob(filepath.Join(sessions, "*.jsonl"))
	if err != nil || len(logs) != 0 {
		t.Fatalf("--no-session wrote persistent files: %v (%v)", logs, err)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(captured) != 4 {
		t.Fatalf("expected 4 outbound LLM requests, got %d", len(captured))
	}
	for i, req := range captured {
		if len(req.Tools) != 1 || req.Tools[0].Function.Name != "bash" {
			t.Fatalf("request %d: expected only [bash] tool, got %+v", i+1, req.Tools)
		}
	}

	sysText, _ := captured[0].Messages[0]["content"].(string)
	if !strings.Contains(sysText, "Nothing else is decided for you.") {
		t.Fatalf("request 1 missing Freehand system prompt: %q", sysText)
	}
	if !strings.Contains(sysText, filepath.Join(fixture.cacheDir, "pig-freehand", "session-")) ||
		!strings.Contains(sysText, "/transcript.json") {
		t.Fatalf("request 1 missing transcript.json path: %q", sysText)
	}

	tool2 := lastToolMessage(captured[1].Messages)
	if !strings.Contains(tool2, "hello from real pig") || !strings.Contains(tool2, "[exit code: 0]") {
		t.Fatalf("request 2 tool result unexpected: %q", tool2)
	}
	if !containsMessageText(captured[1].Messages, "user", "[harness] turn 1 |") {
		t.Fatalf("request 2 missing separate meter message: %+v", captured[1].Messages)
	}

	if got := len(conversationMessages(captured[2].Messages)); got != 4 {
		t.Fatalf("request 3 expected 4 pruned messages (system+user+asst2+tool2), got %d", got)
	}
	if got := len(conversationMessages(captured[3].Messages)); got != 6 {
		t.Fatalf("request 4 expected pruning to persist at 6 messages (not snap back to 8), got %d", got)
	}
	imageRequest, _ := json.Marshal(captured[2].Messages)
	if !strings.Contains(string(imageRequest), `"type":"image_url"`) ||
		!strings.Contains(string(imageRequest), "data:image/png;base64,") {
		t.Fatal("request 3 did not carry the image from the edited transcript")
	}

	tool4 := lastToolMessage(captured[3].Messages)
	if !strings.Contains(tool4, "[timed out after 1s; process group killed]") || !strings.Contains(tool4, "[exit code: 124]") {
		t.Fatalf("request 4 timeout tool result unexpected: %q", tool4)
	}
	if !strings.Contains(string(out), "ALL_FREEHAND_E2E_CHECKS_DONE") {
		t.Fatalf("expected final response text in pig output, got:\n%s", string(out))
	}
}

func containsMessageText(messages []map[string]any, role, text string) bool {
	return slices.ContainsFunc(messages, func(message map[string]any) bool {
		if message["role"] != role {
			return false
		}
		content, _ := json.Marshal(message["content"])
		return strings.Contains(string(content), text)
	})
}

func conversationMessages(messages []map[string]any) []map[string]any {
	return slices.DeleteFunc(slices.Clone(messages), func(message map[string]any) bool {
		return containsMessageText([]map[string]any{message}, "user", "[harness] ")
	})
}

func lastToolMessage(msgs []map[string]any) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if role, _ := msgs[i]["role"].(string); role == "tool" {
			if s, ok := msgs[i]["content"].(string); ok {
				return s
			}
		}
	}
	return ""
}

func TestRealPiGTranscriptRecoveryAndResume(t *testing.T) {
	var mu sync.Mutex
	var requests []capturedRequest
	edit := func(marker string) map[string]any {
		return map[string]any{"command": `jq --arg marker '` + marker + `' '.items[0].content = [{type:"text",text:$marker}]' "$FREEHAND_SESSION/transcript.json" > "$FREEHAND_SESSION/edit.json" && mv "$FREEHAND_SESSION/edit.json" "$FREEHAND_SESSION/transcript.json"`}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request capturedRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		requests = append(requests, request)
		step := len(requests)
		mu.Unlock()
		switch step {
		case 1:
			writeSSEToolCall(w, "accept_edit", "bash", edit("ACCEPTED_CONTEXT"), 100, 10)
		case 2:
			writeSSEToolCall(w, "reject_edit", "bash", edit("REJECTED_CONTEXT"), 100, 10)
		case 3:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"The fixture rejected the edited history."}}`)
		default:
			writeSSEText(w, "RECOVERY_DONE", 100, 10)
		}
	}))
	defer server.Close()
	fixture := newPiGFixture(t, server.URL)
	sessions := filepath.Join(fixture.workDir, "pig-sessions")
	first := fixture.run(t, "ORIGINAL_CONTEXT "+strings.Repeat("extra verification context ", 80), "--session-dir", sessions)
	fixture.requireScratchReleased(t)
	if !strings.Contains(first, "RECOVERY_DONE") {
		t.Fatalf("PiG failed to recover from the rejected edit:\n%s", first)
	}
	logs, err := filepath.Glob(filepath.Join(sessions, "*.jsonl"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("expected one PiG session log, got %v (%v)", logs, err)
	}
	raw, err := os.ReadFile(logs[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"customType":"pig-freehand/transcript"`) ||
		!strings.Contains(string(raw), `"customType":"pig-freehand/meter"`) ||
		!strings.Contains(string(raw), "[harness] turn 4 |") {
		t.Fatal("the stock session file did not contain accepted edits and the completed turn's meter")
	}
	var lastComparison struct {
		OriginalTokens int `json:"original_tokens"`
		ActiveTokens   int `json:"active_tokens"`
	}
	for _, line := range strings.Split(string(raw), "\n") {
		var entry struct {
			CustomType string `json:"customType"`
			Details    struct {
				Comparison json.RawMessage `json:"context_comparison"`
			} `json:"details"`
		}
		if json.Unmarshal([]byte(line), &entry) == nil && entry.CustomType == "pig-freehand/meter" && len(entry.Details.Comparison) > 0 {
			if err := json.Unmarshal(entry.Details.Comparison, &lastComparison); err != nil {
				t.Fatal(err)
			}
		}
	}
	if lastComparison.ActiveTokens <= 0 || lastComparison.OriginalTokens <= lastComparison.ActiveTokens {
		t.Fatalf("the saved meter did not compare the unedited and pruned context: %+v", lastComparison)
	}
	fixture.runPiG(t, "Continue in stock PiG", "--session", logs[0])
	fixture.run(t, "Continue the session", "--session", logs[0])
	fixture.requireScratchReleased(t)

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 6 {
		t.Fatalf("expected one recovery request and two resume requests, got %d total", len(requests))
	}
	if !containsMessageText(requests[2].Messages, "user", "REJECTED_CONTEXT") ||
		!containsMessageText(requests[3].Messages, "user", "last accepted transcript was restored") {
		t.Fatal("provider rejection did not exercise transcript rollback")
	}
	stock := requests[4].Messages
	if !containsMessageText(stock, "user", "ORIGINAL_CONTEXT") ||
		containsMessageText(stock, "user", "ACCEPTED_CONTEXT") {
		t.Fatal("stock PiG did not restore its own conversation history")
	}
	for _, index := range []int{1, 3, 5} {
		messages := requests[index].Messages
		if !containsMessageText(messages, "user", "ACCEPTED_CONTEXT") ||
			containsMessageText(messages, "user", "ORIGINAL_CONTEXT") ||
			containsMessageText(messages, "user", "REJECTED_CONTEXT") {
			t.Fatalf("request %d did not use the accepted edit", index+1)
		}
	}
	firstPrompt, _ := requests[0].Messages[0]["content"].(string)
	resumePrompt, _ := requests[5].Messages[0]["content"].(string)
	for _, prompt := range []string{firstPrompt, resumePrompt} {
		if !strings.Contains(prompt, filepath.Join(fixture.cacheDir, "pig-freehand", "session-")) {
			t.Fatal("Freehand did not provide a scratch transcript path")
		}
	}
	if firstPrompt == resumePrompt {
		t.Fatal("resuming reused the scratch transcript from the prior process")
	}
}
