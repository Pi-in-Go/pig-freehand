// SPDX-License-Identifier: MIT

package freehand

import (
	"bytes"
	"encoding/json"
	"errors"
)

type messageRole string

const (
	roleAssistant  messageRole = "assistant"
	roleSystem     messageRole = "system"
	roleCustom     messageRole = "custom"
	roleToolResult messageRole = "toolResult"
)

type stopReason string

const (
	stopError   stopReason = "error"
	stopAborted stopReason = "aborted"
)

func (r stopReason) failed() bool {
	return r == stopError || r == stopAborted
}

type messageMetadata struct {
	Role          messageRole `json:"role"`
	StopReason    stopReason  `json:"stopReason"`
	Model         string      `json:"model"`
	ThinkingLevel string      `json:"thinkingLevel"`
}

type transcriptMessage struct {
	raw  json.RawMessage
	meta messageMetadata
}

func (m *transcriptMessage) UnmarshalJSON(raw []byte) error {
	if len(raw) == 0 || raw[0] != '{' {
		return errors.New("transcript message must be a JSON object")
	}
	var metadata messageMetadata
	if err := json.Unmarshal(raw, &metadata); err != nil {
		return err
	}
	if metadata.Role == "" {
		return errors.New("transcript message requires a role")
	}
	*m = transcriptMessage{raw: bytes.Clone(raw), meta: metadata}
	return nil
}

func (m transcriptMessage) MarshalJSON() ([]byte, error) {
	return m.raw.MarshalJSON()
}

func visibleHistory(history []transcriptMessage) []transcriptMessage {
	visible := make([]transcriptMessage, 0, len(history))
	for _, message := range history {
		if message.meta.Role == roleSystem || (message.meta.Role == roleAssistant && message.meta.StopReason.failed()) {
			continue
		}
		visible = append(visible, message)
	}
	return visible
}
