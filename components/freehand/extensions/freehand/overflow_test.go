// SPDX-License-Identifier: MIT

package freehand

import "testing"

func TestContextOverflowMatchesExplicitTokenLimitsOnly(t *testing.T) {
	for _, message := range []string{
		"context_length_exceeded",
		"400: maximum context length exceeded",
		"prompt token limit exceeded",
		"exceeded the model's context size",
		"input token count exceeds the maximum",
		"reduce the length of the messages",
	} {
		if !isContextOverflow(message) {
			t.Errorf("isContextOverflow(%q) = false, want true", message)
		}
	}
	for _, message := range []string{
		"HTTP 413: request entity too large",
		"413 Request Entity Too Large",
		"429 rate limit exceeded",
		"too many requests",
		"request throttled",
	} {
		if isContextOverflow(message) {
			t.Errorf("isContextOverflow(%q) = true, want false", message)
		}
	}
}

func TestRejectsTranscriptEditKeepsOverflowOutOfSchemaRejection(t *testing.T) {
	for _, tc := range []struct {
		status  int
		message string
	}{
		{400, "400: prompt token limit exceeded"},
		{400, "400: context window exceeded"},
		{413, "413 request entity too large"},
	} {
		if rejectsTranscriptEdit(tc.status, tc.message) {
			t.Errorf("rejectsTranscriptEdit(%d, %q) = true, want false", tc.status, tc.message)
		}
	}
	if !rejectsTranscriptEdit(400, "400: messages[0].content: missing field content") {
		t.Fatal("content-schema 400 should still reject the transcript edit")
	}
}
