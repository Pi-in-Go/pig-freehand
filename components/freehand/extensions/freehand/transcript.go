// SPDX-License-Identifier: MIT

package freehand

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

type transcriptEnvelope struct {
	Items []transcriptMessage `json:"items"`
}

type transcriptState struct {
	items          []transcriptMessage
	hostLen        int
	hostSHA        string
	overridesStock bool
	pendingEdit    bool
	rollbackItems  []transcriptMessage
}

type transcriptManager struct {
	path    string
	fileSHA string
	state   transcriptState
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeFileAtomic(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".transcript-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

func hostDigest(messages []transcriptMessage) string {
	if len(messages) == 0 {
		return ""
	}
	raw, _ := json.Marshal(messages)
	return sha256Hex(raw)
}

func matchesHost(host []transcriptMessage, length int, digest string) bool {
	return length >= 0 && len(host) >= length && hostDigest(host[:length]) == digest
}

func newTranscriptState(host []transcriptMessage) transcriptState {
	return transcriptState{items: host, hostLen: len(host), hostSHA: hostDigest(host)}
}

func (s *transcriptState) appendHostMessages(host []transcriptMessage) {
	if len(host) == s.hostLen {
		return
	}
	newMessages := host[s.hostLen:]
	s.items = slices.Concat(s.items, newMessages)
	if s.pendingEdit {
		s.rollbackItems = slices.Concat(s.rollbackItems, newMessages)
	}
	s.hostLen = len(host)
	s.hostSHA = hostDigest(host)
}

func (m *transcriptManager) save(next transcriptState) error {
	items := next.items
	if items == nil {
		items = []transcriptMessage{}
	}
	raw, err := json.MarshalIndent(transcriptEnvelope{Items: items}, "", " ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := writeFileAtomic(m.path, raw); err != nil {
		return err
	}
	m.fileSHA = sha256Hex(raw)
	m.state = next
	return nil
}

func (m *transcriptManager) sync(next transcriptState, host []transcriptMessage, previousTokens int) (edited bool, editedTokens int, err error) {
	if !matchesHost(host, next.hostLen, next.hostSHA) {
		return false, 0, m.save(newTranscriptState(host))
	}

	var note string
	raw, err := os.ReadFile(m.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, 0, err
	}
	if err == nil && sha256Hex(raw) != m.fileSHA {
		items, parseErr := parseTranscriptJSON(raw)
		if parseErr != nil {
			note = fmt.Sprintf("[harness] transcript.json could not be loaded (%v). The previous transcript was restored.", parseErr)
		} else {
			if !next.pendingEdit {
				next.rollbackItems = next.items
			}
			editedTokens = estimateEditedTokens(previousTokens, next.items, items)
			next.items = items
			next.overridesStock = true
			next.pendingEdit = true
			edited = true
			note = "[harness] Loaded the edited transcript."
		}
	}
	next.appendHostMessages(host)
	if note != "" {
		next.appendNote(note, time.Now())
	}
	if err := m.save(next); err != nil {
		return false, 0, err
	}
	return edited, editedTokens, nil
}

func (s *transcriptState) appendNote(note string, now time.Time) {
	raw, _ := json.Marshal(struct {
		Role       messageRole `json:"role"`
		CustomType string      `json:"customType"`
		Content    string      `json:"content"`
		Display    bool        `json:"display"`
		Timestamp  int64       `json:"timestamp"`
	}{Role: roleCustom, CustomType: noteEntryType, Content: note, Timestamp: now.UnixMilli()})
	s.items = slices.Concat(s.items, []transcriptMessage{{raw: raw, meta: messageMetadata{Role: roleCustom}}})
	s.overridesStock = true
}

func parseTranscriptJSON(raw []byte) ([]transcriptMessage, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, errors.New("file is empty")
	}

	var transcript transcriptEnvelope
	var err error
	switch raw[0] {
	case '{':
		err = json.Unmarshal(raw, &transcript)
	case '[':
		err = json.Unmarshal(raw, &transcript.Items)
	default:
		return nil, errors.New(`expected {"items": [ {...}, ... ]} or a JSON array`)
	}

	if err != nil {
		return nil, err
	}
	if transcript.Items == nil {
		return nil, errors.New(`"items" must be a JSON array`)
	}
	return transcript.Items, nil
}

const estimatedTokensPerImage = 1500

func transcriptSize(items []transcriptMessage) (jsonBytes, imageCount int) {
	jsonBytes = 2 + max(0, len(items)-1)
	for _, item := range items {
		size, images := jsonSizeWithoutImages(item.raw)
		jsonBytes += size
		imageCount += images
	}
	return jsonBytes, imageCount
}

func jsonSizeWithoutImages(raw json.RawMessage) (size, images int) {
	switch raw[0] {
	case '{':
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil {
			return len(raw), 0
		}
		var kind string
		if json.Unmarshal(fields["type"], &kind) == nil {
			switch kind {
			case "input_image", "image", "image_url":
				return len(`{"type":""}`) + len(kind), 1
			}
		}
		size = 2 + max(0, len(fields)-1)
		for key, value := range fields {
			name, _ := json.Marshal(key)
			childSize, childImages := jsonSizeWithoutImages(value)
			size += len(name) + 1 + childSize
			images += childImages
		}
	case '[':
		var values []json.RawMessage
		if json.Unmarshal(raw, &values) != nil {
			return len(raw), 0
		}
		size = 2 + max(0, len(values)-1)
		for _, value := range values {
			childSize, childImages := jsonSizeWithoutImages(value)
			size += childSize
			images += childImages
		}
	default:
		return len(raw), 0
	}
	return size, images
}

func estimateEditedTokens(previousTokens int, before, after []transcriptMessage) int {
	if previousTokens <= 0 {
		return 0
	}
	beforeBytes, beforeImages := transcriptSize(before)
	if beforeBytes == 0 {
		return 0
	}
	afterBytes, afterImages := transcriptSize(after)
	previousTextTokens := max(0, previousTokens-beforeImages*estimatedTokensPerImage)
	textTokens := int(float64(previousTextTokens) * float64(afterBytes) / float64(beforeBytes))
	return textTokens + afterImages*estimatedTokensPerImage
}
