// SPDX-License-Identifier: MIT
//go:build e2e

package e2e_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestRealPiGEnhancedNativeIntegrations(t *testing.T) {
	// A stateless streamable-HTTP MCP server; no credentials or Node needed.
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				ProtocolVersion string `json:"protocolVersion"`
				Arguments       struct {
					Text string `json:"text"`
				} `json:"arguments"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(request.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": request.Params.ProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "freehand-fixture", "version": "1.0"},
				"instructions":    "FULL_MCP_INSTRUCTIONS_ON_DEMAND",
			}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{
				"name": "echo", "description": "Echo the supplied text",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}, "required": []string{"text"}},
			}}}
		case "tools/call":
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": request.Params.Arguments.Text}}}
		default:
			t.Errorf("unexpected MCP method %q", request.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
	}))
	defer mcp.Close()

	var mu sync.Mutex
	var requests []capturedRequest
	var skillPath string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
			command, _ := json.Marshal("cat -- '" + strings.ReplaceAll(skillPath, "'", "'\"'\"'") + "'")
			code := fmt.Sprintf(`const unwanted = ALL_TOOLS.filter(t => ["read","edit","write","grep","find","ls","powershell"].includes(t.name)); if (unwanted.length) throw new Error("Unexpected native tools: " + JSON.stringify(unwanted)); text("NATIVE_TOOLS_ABSENT"); text(await tools.mcp__fixture__echo({text:"MCP_ROUNDTRIP_OK"})); text(await describeNamespace("mcp__fixture")); text(await tools.bash({command:%s,description:"Read the skill"})); text(await tools.bash({command:"printf ENHANCED_BASH_OK",description:"Check Enhanced Bash"}));`, command)
			writeSSEToolCall(w, "integrations", "codemode", map[string]any{"code": code}, 1000, 100)
		case 2:
			writeSSEToolCall(w, "prune", "bash", map[string]any{"command": `jq '{items:[.items[0]]}' "$FREEHAND_SESSION/transcript.json" > "$FREEHAND_SESSION/edit.json" && mv "$FREEHAND_SESSION/edit.json" "$FREEHAND_SESSION/transcript.json"`}, 1000, 100)
		default:
			writeSSEText(w, "ENHANCED_DONE", 1000, 100)
		}
	}))
	defer model.Close()
	fixture := newPiGFixture(t, model.URL)
	minimal := fixture.manifest
	fixture.manifest = os.Getenv("PIG_FREEHAND_TEST_ENHANCED_PIGLET")
	if fixture.manifest == "" {
		t.Fatal("PIG_FREEHAND_TEST_ENHANCED_PIGLET must point to the staged freehand-enhanced Piglet (run scripts/e2e_verify.sh)")
	}
	writeFixture := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	skillPath = filepath.Join(fixture.agentDir, "skills", "review", "SKILL.md")
	writeFixture(skillPath, "---\nname: review\ndescription: REVIEW_SKILL_DESCRIPTION\n---\nREVIEW_SKILL_BODY\n")
	writeFixture(filepath.Join(fixture.workDir, "AGENTS.md"), "PROJECT_INSTRUCTIONS\n")
	writeFixture(filepath.Join(fixture.agentDir, "SYSTEM.md"), "USER_SYSTEM_INSTRUCTIONS\n")
	writeFixture(filepath.Join(fixture.agentDir, "APPEND_SYSTEM.md"), "USER_APPEND_INSTRUCTIONS\n")
	config, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"fixture": map[string]any{"url": mcp.URL, "description": "MCP_SERVER_SUMMARY"}}})
	writeFixture(filepath.Join(fixture.agentDir, "mcp.json"), string(config))
	// Neither user defaults nor an explicit CLI selection may widen the Piglet.
	writeFixture(filepath.Join(fixture.agentDir, "settings.json"), `{"defaultTools":["+read","+edit","+write","+grep","+find","+ls","+powershell"]}`)
	sessions := filepath.Join(fixture.workDir, "sessions")
	out := fixture.run(t, "Exercise Enhanced integrations", "--session-dir", sessions)
	if !strings.Contains(out, "ENHANCED_DONE") {
		t.Fatalf("Enhanced did not complete: %s", out)
	}
	fixture.requireScratchReleased(t)
	logs, err := filepath.Glob(filepath.Join(sessions, "*.jsonl"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("expected one native session: %v (%v)", logs, err)
	}
	fixture.run(t, "Resume Enhanced", "--session", logs[0])
	fixture.run(t, "/skill:review Review this", "--no-session")
	fixture.run(t, "Disable skills", "--no-session", "--no-skills")
	fixture.run(t, "Try to widen the tool selection", "--no-session", "--tools", "bash,codemode,read,edit,write,grep,find,ls,powershell")
	fixture.manifest = minimal
	fixture.run(t, "Check Minimal isolation", "--no-session")
	fixture.requireScratchReleased(t)

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 8 {
		t.Fatalf("expected 8 model requests, got %d", len(requests))
	}
	for i, request := range requests[:7] {
		prompt, _ := request.Messages[0]["content"].(string)
		for _, marker := range []string{"Nothing else is decided for you.", "PROJECT_INSTRUCTIONS", "USER_SYSTEM_INSTRUCTIONS", "USER_APPEND_INSTRUCTIONS", "<mcp_servers>", "MCP_SERVER_SUMMARY"} {
			if !strings.Contains(prompt, marker) {
				t.Errorf("Enhanced request %d lost %q: %s", i+1, marker, prompt)
			}
		}
		if strings.Contains(prompt, "Tool: bash") || strings.Contains(prompt, "<tools>") || strings.Contains(prompt, "<rules>") {
			t.Errorf("Enhanced request %d repeats prose tool instructions: %s", i+1, prompt)
		}
		if strings.Contains(prompt, "REVIEW_SKILL_DESCRIPTION") != (i != 5) {
			t.Errorf("request %d did not respect native skill discovery/--no-skills", i+1)
		}
		var tools []string
		for _, tool := range request.Tools {
			tools = append(tools, tool.Function.Name)
		}
		slices.Sort(tools)
		if !slices.Equal(tools, []string{"bash", "codemode"}) {
			t.Errorf("Enhanced request %d must declare only Bash and CodeMode, got %v", i+1, tools)
		}
		if i != 5 && !strings.Contains(prompt, "Use bash to load a skill's file") {
			t.Errorf("Enhanced request %d must load skills with Bash rather than native read", i+1)
		}
	}
	firstPrompt, _ := requests[0].Messages[0]["content"].(string)
	if strings.Contains(firstPrompt, "REVIEW_SKILL_BODY") || strings.Contains(firstPrompt, "FULL_MCP_INSTRUCTIONS_ON_DEMAND") {
		t.Error("native discovery must not eagerly inject complete skill/server instructions")
	}
	toolResult := lastToolMessage(requests[1].Messages)
	for _, marker := range []string{"NATIVE_TOOLS_ABSENT", "MCP_ROUNDTRIP_OK", "FULL_MCP_INSTRUCTIONS_ON_DEMAND", "REVIEW_SKILL_BODY", "ENHANCED_BASH_OK"} {
		if !strings.Contains(toolResult, marker) {
			t.Errorf("CodeMode integration did not return %q: %s", marker, toolResult)
		}
	}
	if !containsMessageText(requests[4].Messages, "user", "REVIEW_SKILL_BODY") {
		t.Error("native /skill:review expansion did not inject its body")
	}
	minimalRequest := requests[7]
	minimalPrompt, _ := minimalRequest.Messages[0]["content"].(string)
	if len(minimalRequest.Tools) != 1 || minimalRequest.Tools[0].Function.Name != "bash" ||
		strings.Contains(minimalPrompt, "PROJECT_INSTRUCTIONS") || strings.Contains(minimalPrompt, "REVIEW_SKILL_DESCRIPTION") ||
		strings.Contains(minimalPrompt, "MCP_SERVER_SUMMARY") || strings.Contains(minimalPrompt, "Tool: bash") {
		t.Errorf("Minimal no longer isolates the Freehand prompt/tool set: %+v", minimalRequest)
	}
}
