// SPDX-License-Identifier: MIT

package freehand_test

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

type wireEnvelope struct {
	Type     string        `json:"type"`
	ID       string        `json:"id,omitempty"`
	Register *wireRegister `json:"register,omitempty"`
	Response *wireResponse `json:"response,omitempty"`
	Call     *wireCall     `json:"call,omitempty"`
}

type wireRegister struct {
	Name     string `json:"name"`
	Handlers []struct {
		Event     string `json:"event"`
		HandlerID int    `json:"handler_id"`
	} `json:"handlers"`
	Tools    []json.RawMessage `json:"tools"`
	Commands []json.RawMessage `json:"commands"`
}

type wireResponse struct {
	Result map[string]any `json:"result,omitempty"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type wireCall struct {
	Method string          `json:"method"`
	Args   json.RawMessage `json:"args"`
}

type fakeHost struct {
	t        *testing.T
	nc       net.Conn
	cwd      string
	register wireRegister
	runDone  chan error

	writeMu  sync.Mutex
	mu       sync.Mutex
	pending  map[string]chan *wireResponse
	nextID   int
	handlers map[string]int

	activeTools []string
	statuses    map[string]string
	notices     []string
}

func startHost(t *testing.T, ext *sdk.Extension, cwd string) *fakeHost {
	t.Helper()
	hostSide, extSide := net.Pipe()
	h := &fakeHost{
		t:        t,
		nc:       hostSide,
		cwd:      cwd,
		runDone:  make(chan error, 1),
		pending:  map[string]chan *wireResponse{},
		handlers: map[string]int{},
		statuses: map[string]string{},
	}
	go func() { h.runDone <- ext.RunWithConn(extSide) }()

	reg := h.readFrame()
	if reg.Type != "register" || reg.Register == nil {
		t.Fatalf("expected register frame, got %+v", reg)
	}
	h.register = *reg.Register
	for _, handler := range h.register.Handlers {
		h.handlers[handler.Event] = handler.HandlerID
	}
	h.write(map[string]any{
		"type": "ready",
		"ready": map[string]any{
			"cwd":   cwd,
			"mode":  "interactive",
			"width": 100,
			"state": map[string]any{
				"model": map[string]any{
					"id":       "claude-opus-5-5",
					"provider": "anthropic",
				},
			},
		},
	})
	go h.serve()
	t.Cleanup(h.stop)
	return h
}

func (h *fakeHost) readFrame() wireEnvelope {
	var hdr [4]byte
	if _, err := io.ReadFull(h.nc, hdr[:]); err != nil {
		h.t.Fatalf("read header: %v", err)
	}
	buf := make([]byte, binary.BigEndian.Uint32(hdr[:]))
	if _, err := io.ReadFull(h.nc, buf); err != nil {
		h.t.Fatalf("read frame: %v", err)
	}
	var env wireEnvelope
	if err := json.Unmarshal(buf, &env); err != nil {
		h.t.Fatalf("unmarshal frame %s: %v", buf, err)
	}
	return env
}

func (h *fakeHost) write(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		h.t.Errorf("marshal: %v", err)
		return
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(data)))
	h.writeMu.Lock()
	defer h.writeMu.Unlock()
	_, _ = h.nc.Write(hdr[:])
	_, _ = h.nc.Write(data)
}

func (h *fakeHost) serve() {
	for {
		var hdr [4]byte
		if _, err := io.ReadFull(h.nc, hdr[:]); err != nil {
			return
		}
		buf := make([]byte, binary.BigEndian.Uint32(hdr[:]))
		if _, err := io.ReadFull(h.nc, buf); err != nil {
			return
		}
		var env wireEnvelope
		if err := json.Unmarshal(buf, &env); err != nil {
			return
		}
		switch env.Type {
		case "response":
			h.mu.Lock()
			ch := h.pending[env.ID]
			delete(h.pending, env.ID)
			h.mu.Unlock()
			if ch != nil {
				ch <- env.Response
			}
		case "call":
			h.handleHostCall(env.ID, env.Call)
		}
	}
}

func (h *fakeHost) handleHostCall(id string, call *wireCall) {
	if call == nil {
		return
	}
	var args map[string]any
	_ = json.Unmarshal(call.Args, &args)

	var result any = map[string]any{}
	switch call.Method {
	case "sessionRead":
		if args["method"] == "getBranch" {
			result = []any{}
		}
	case "getActiveTools":
		h.mu.Lock()
		result = map[string]any{"tools": append([]string{}, h.activeTools...)}
		h.mu.Unlock()
	case "setActiveTools":
		if rawTools, ok := args["tools"].([]any); ok {
			tools := make([]string, 0, len(rawTools))
			for _, item := range rawTools {
				if s, ok := item.(string); ok {
					tools = append(tools, s)
				}
			}
			h.mu.Lock()
			h.activeTools = tools
			h.mu.Unlock()
		}
	case "setStatus", "ui.setStatus":
		key, _ := args["key"].(string)
		text, _ := args["text"].(string)
		h.mu.Lock()
		h.statuses[key] = text
		h.mu.Unlock()
	case "clearStatus", "ui.clearStatus":
		key, _ := args["key"].(string)
		h.mu.Lock()
		delete(h.statuses, key)
		h.mu.Unlock()
	case "notify", "ui.notify":
		msg, _ := args["message"].(string)
		h.mu.Lock()
		h.notices = append(h.notices, msg)
		h.mu.Unlock()
	case "getContextUsage":
		result = map[string]any{
			"tokens":        1200,
			"contextWindow": 200000,
			"percent":       0.6,
		}
	}
	if id != "" {
		h.write(map[string]any{
			"type":        "call_result",
			"id":          id,
			"call_result": map[string]any{"result": result},
		})
	}
}

func (h *fakeHost) request(req map[string]any) *wireResponse {
	h.mu.Lock()
	h.nextID++
	id := "req-" + time.Now().Format("150405.000000") + "-" + string(rune('a'+(h.nextID%26)))
	ch := make(chan *wireResponse, 1)
	h.pending[id] = ch
	h.mu.Unlock()

	h.write(map[string]any{
		"type":    "request",
		"id":      id,
		"request": req,
	})
	select {
	case resp := <-ch:
		return resp
	case <-time.After(10 * time.Second):
		h.t.Fatalf("timed out waiting for response to %v", req)
		return nil
	}
}

func (h *fakeHost) emit(event string, args map[string]any) *wireResponse {
	hid, ok := h.handlers[event]
	if !ok {
		h.t.Fatalf("no handler registered for event %q", event)
	}
	return h.request(map[string]any{
		"method":     "event",
		"event":      event,
		"handler_id": hid,
		"args":       args,
	})
}

func (h *fakeHost) execTool(name string, params map[string]any) *wireResponse {
	return h.request(map[string]any{
		"method": "tool_call",
		"tool":   name,
		"args":   params,
	})
}

func (h *fakeHost) execCommand(name, args string) *wireResponse {
	return h.request(map[string]any{
		"method": "command",
		"tool":   name,
		"args":   args,
	})
}

func (h *fakeHost) stop() {
	_ = h.emit(sdk.EventSessionShutdown, map[string]any{})
	h.write(map[string]any{"type": "shutdown"})
	_ = h.nc.Close()
	select {
	case <-h.runDone:
	case <-time.After(2 * time.Second):
	}
}

func scratchTranscript(t *testing.T, root string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "session-*", "transcript.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected exactly one scratch transcript, found %v (%v)", files, err)
	}
	return files[0]
}

func extractToolText(res map[string]any) string {
	if s, ok := res["content"].(string); ok {
		return s
	}
	if blocks, ok := res["content"].([]any); ok {
		var parts []string
		for _, b := range blocks {
			if m, ok := b.(map[string]any); ok {
				if text, ok := m["text"].(string); ok {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}
