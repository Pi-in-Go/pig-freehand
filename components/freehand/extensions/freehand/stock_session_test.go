// SPDX-License-Identifier: MIT

package freehand

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
)

func transcriptMessageFromJSON(t *testing.T, raw string) transcriptMessage {
	t.Helper()
	var message transcriptMessage
	if err := json.Unmarshal([]byte(raw), &message); err != nil {
		t.Fatal(err)
	}
	return message
}

func TestProjectionReferencesStockMessagesAndKeepsEditsInOrder(t *testing.T) {
	first := transcriptMessageFromJSON(t, `{"role":"user","content":"original"}`)
	second := transcriptMessageFromJSON(t, `{"role":"assistant","content":"keep this"}`)
	edited := transcriptMessageFromJSON(t, `{"role":"user","content":"edited"}`)
	latest := transcriptMessageFromJSON(t, `{"role":"user","content":"later turn"}`)
	host := []transcriptMessage{first, second}
	state := newTranscriptState(host)
	state.items = []transcriptMessage{second, edited}
	projection := state.project(host)
	if projection == nil {
		t.Fatal("expected a projection anchored to the stock branch")
	}
	if got := projection.Messages[0]; got.StockIndex == nil || *got.StockIndex != 1 || got.EditedMessage != nil {
		t.Fatalf("the stock message should be stored by reference, got %+v", got)
	}
	restored, ok := projection.restore(append(host, latest))
	if !ok || !reflect.DeepEqual(restored, []transcriptMessage{second, edited, latest}) {
		t.Fatalf("expected reordered context followed by the new host message, got %+v", restored)
	}
	if _, ok := projection.restore([]transcriptMessage{latest, second}); ok {
		t.Fatal("a projection must not apply to a different stock branch")
	}
}

func TestRejectedEditKeepsNewStockMessages(t *testing.T) {
	original := transcriptMessageFromJSON(t, `{"role":"user","content":"original"}`)
	accepted := transcriptMessageFromJSON(t, `{"role":"user","content":"accepted edit"}`)
	newPrompt := transcriptMessageFromJSON(t, `{"role":"user","content":"new prompt"}`)
	toolCall := transcriptMessageFromJSON(t, `{"role":"assistant","content":"tool call"}`)
	toolResult := transcriptMessageFromJSON(t, `{"role":"toolResult","content":"tool result"}`)
	host := []transcriptMessage{original}
	state := newTranscriptState(host)
	state.items = []transcriptMessage{accepted}
	state.overridesStock = true
	transcript := &transcriptManager{path: filepath.Join(t.TempDir(), transcriptFilename)}
	if err := transcript.save(state); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(transcript.path, []byte(`{"items":[{"role":"user","content":"rejected edit"}]}`)); err != nil {
		t.Fatal(err)
	}

	runtime := &runtimeState{transcript: transcript, responseCode: 400}
	for _, message := range []transcriptMessage{newPrompt, toolCall} {
		host = append(host, message)
		if err := runtime.syncTranscript(transcript.state, host); err != nil {
			t.Fatal(err)
		}
	}
	host = append(host, toolResult)
	result, err := runtime.finishTurn(host, turnCompletion{StopReason: stopError, ErrorMessage: "invalid request"}, contextUsage{})
	if err != nil {
		t.Fatal(err)
	}

	want := []transcriptMessage{accepted, newPrompt, toolCall, toolResult}
	if !reflect.DeepEqual(transcript.state.items, want) {
		t.Fatalf("restored transcript = %v, want %v", transcript.state.items, want)
	}
	if result.projection == nil || result.meter != nil {
		t.Fatalf("got %+v, want a projection without a meter entry", result)
	}
	restored, ok := result.projection.restore(host)
	if !ok || !reflect.DeepEqual(restored, want) {
		t.Fatalf("restored PiG projection = %v, want %v", restored, want)
	}
}

func TestStockProjectionKeepsOpenMessagePayloads(t *testing.T) {
	host, err := decodePiG[[]transcriptMessage]([]map[string]any{{
		"role": "user", "content": "<stock prompt>",
	}})
	if err != nil {
		t.Fatal(err)
	}
	stockJSON := `[{"content":"\u003cstock prompt\u003e","role":"user"}]`
	if got, want := hostDigest(host), sha256Hex([]byte(stockJSON)); got != want {
		t.Fatalf("stock history digest = %s, want %s", got, want)
	}

	const editedJSON = `{"role":"user","content":[{"type":"image","data":"iVBORw0KGgo=","mimeType":"image/png"}],"custom":{"large":9007199254740993}}`
	saved := savedEntry{
		Type: entryCustom, CustomType: transcriptEntryType,
		Data: json.RawMessage(`{"host_len":1,"host_sha":"` + hostDigest(host) + `","messages":[{"message":` + editedJSON + `}]}`),
	}
	restored := restoreStockSession(host, []savedEntry{saved})
	if !restored.transcript.overridesStock || len(restored.transcript.items) != 1 {
		t.Fatalf("saved projection was not applied: %+v", restored.transcript)
	}
	message := restored.transcript.items[0]
	if string(message.raw) != editedJSON || message.meta.Role != "user" {
		t.Fatalf("edited message changed while loading from PiG: %s", message.raw)
	}
	projected := restored.transcript.project(host)
	if projected == nil {
		t.Fatal("restored transcript did not project onto the stock history")
	}
	raw, err := json.Marshal(projected.Messages[0].EditedMessage)
	if err != nil || string(raw) != editedJSON {
		t.Fatalf("edited payload changed during serialization: %s (%v)", raw, err)
	}
}
