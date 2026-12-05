// SPDX-License-Identifier: MIT
//go:build e2e

package e2e_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	if name == "bash" {
		args["description"] = "Run the fixture command"
	}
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
		t.Fatalf("PIG_FREEHAND_TEST_PIGLET must point to the staged freehand-minimal Piglet (run scripts/e2e_verify.sh)")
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
