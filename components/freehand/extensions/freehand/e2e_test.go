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

func TestRealPiGEndToEnd(t *testing.T) {
	pigBin, err := exec.LookPath("pig")
	if err != nil {
		t.Fatalf("pig binary not found on PATH: %v", err)
	}
	stagePiglet := strings.TrimSpace(os.Getenv("PIG_FREEHAND_STAGE_PIGLET"))
	if stagePiglet == "" {
		t.Fatalf("PIG_FREEHAND_STAGE_PIGLET must point to a staged piglet.yaml (run scripts/e2e_verify.sh)")
	}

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
			pruneCmd := `jq '{items: [.items[0]]}' "$FREEHAND_SESSION/transcript.json" > "$FREEHAND_SESSION/transcript.json.edit" && mv "$FREEHAND_SESSION/transcript.json.edit" "$FREEHAND_SESSION/transcript.json" && echo PRUNED_OK`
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

	tmp := t.TempDir()
	agentDir := filepath.Join(tmp, "agent")
	workDir := filepath.Join(tmp, "work")
	sessionDir := filepath.Join(workDir, ".freehand")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}

	modelsJSON := map[string]any{
		"providers": map[string]any{
			"mock-openai": map[string]any{
				"baseUrl": srv.URL + "/v1",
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

	cmd := exec.Command(
		pigBin,
		"--piglet", stagePiglet,
		"--agent-dir", agentDir,
		"--model", "mock-openai/gpt-6-astra",
		"--no-session",
		"--mode", "json",
		"-p", "Run the end-to-end Freehand verification.",
	)
	cmd.Dir = workDir
	cmd.Env = append(os.Environ(), "FREEHAND_SESSION="+sessionDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pig failed (%v):\n%s", err, string(out))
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
	if !strings.Contains(sysText, filepath.Join(sessionDir, "transcript.json")) {
		t.Fatalf("request 1 missing transcript.json path: %q", sysText)
	}

	tool2 := lastToolMessage(captured[1].Messages)
	if !strings.Contains(tool2, "hello from real pig") || !strings.Contains(tool2, "[exit code: 0]") || !strings.Contains(tool2, "[harness] turn 1 |") {
		t.Fatalf("request 2 tool result unexpected: %q", tool2)
	}

	if got := len(captured[2].Messages); got != 4 {
		t.Fatalf("request 3 expected 4 pruned messages (system+user+asst2+tool2), got %d", got)
	}
	if got := len(captured[3].Messages); got != 6 {
		t.Fatalf("request 4 expected pruning to persist at 6 messages (not snap back to 8), got %d", got)
	}

	tool4 := lastToolMessage(captured[3].Messages)
	if !strings.Contains(tool4, "[timed out after 1s; process group killed]") || !strings.Contains(tool4, "[exit code: 124]") {
		t.Fatalf("request 4 timeout tool result unexpected: %q", tool4)
	}
	if !strings.Contains(string(out), "ALL_FREEHAND_E2E_CHECKS_DONE") {
		t.Fatalf("expected final response text in pig output, got:\n%s", string(out))
	}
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
