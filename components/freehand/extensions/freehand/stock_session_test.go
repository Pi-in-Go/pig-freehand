// SPDX-License-Identifier: MIT

package freehand

import (
	"reflect"
	"testing"
)

func TestProjectionReferencesStockMessagesAndKeepsEditsInOrder(t *testing.T) {
	first := map[string]any{"role": "user", "content": "original"}
	second := map[string]any{"role": "assistant", "content": "keep this"}
	edited := map[string]any{"role": "user", "content": "edited"}
	latest := map[string]any{"role": "user", "content": "later turn"}
	host := []any{first, second}
	state := transcriptState{
		items: []any{second, edited}, hostLen: len(host), hostSHA: hostDigest(host), adopted: true,
	}
	projection, ok := state.project(host)
	if !ok {
		t.Fatal("expected a projection anchored to the stock branch")
	}
	if got := projection.Messages[0]; got.Index == nil || *got.Index != 1 || got.Message != nil {
		t.Fatalf("the stock message should be stored by reference, got %+v", got)
	}
	restored, ok := projection.restore(append(host, latest))
	if !ok || !reflect.DeepEqual(restored, []any{second, edited, latest}) {
		t.Fatalf("expected reordered context followed by the new host message, got %+v", restored)
	}
	if _, ok := projection.restore([]any{latest, second}); ok {
		t.Fatal("a projection must not apply to a different stock branch")
	}
}
