// SPDX-License-Identifier: MIT

package freehand

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type transcriptEnvelope struct {
	Items []any `json:"items"`
}

type transcriptState struct {
	items    []any
	hostLen  int
	hostSHA  string
	adopted  bool
	pending  bool
	lastGood []any
}

type transcriptManager struct {
	path  string
	sha   string
	state transcriptState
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

func hostDigest(messages []any) string {
	if len(messages) == 0 {
		return ""
	}
	raw, _ := json.Marshal(messages)
	return sha256Hex(raw)
}

func matchesHost(host []any, length int, digest string) bool {
	return length >= 0 && len(host) >= length && hostDigest(host[:length]) == digest
}

func (m *transcriptManager) save(next transcriptState) error {
	items := next.items
	if items == nil {
		items = []any{}
	}
	raw, err := json.MarshalIndent(transcriptEnvelope{Items: items}, "", " ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := writeFileAtomic(m.path, raw); err != nil {
		return err
	}
	m.sha = sha256Hex(raw)
	m.state = next
	return nil
}

// sync adopts edits to the scratch transcript and appends new PiG messages
// that were not present when the file was last generated.
func (m *transcriptManager) sync(host []any, previousTokens int) (bool, int, error) {
	next := m.state
	if !matchesHost(host, next.hostLen, next.hostSHA) {
		next = transcriptState{items: host, hostLen: len(host), hostSHA: hostDigest(host)}
		return false, 0, m.save(next)
	}

	edited, note, estimated := false, "", 0
	raw, err := os.ReadFile(m.path)
	if err != nil && !os.IsNotExist(err) {
		return false, 0, err
	}
	if err == nil && sha256Hex(raw) != m.sha {
		items, parseErr := parseTranscriptJSON(raw)
		if parseErr != nil {
			note = fmt.Sprintf("[harness] transcript.json could not be loaded (%v). The previous transcript was restored.", parseErr)
		} else {
			if !next.pending {
				next.lastGood = next.items
			}
			estimated, _, _ = estimateEditedTokens(previousTokens, next.items, items)
			next.items = items
			next.adopted = true
			next.pending = true
			edited = true
			note = "[harness] Loaded the edited transcript."
		}
	}
	next.items = slices.Concat(next.items, host[next.hostLen:])
	next.hostLen = len(host)
	next.hostSHA = hostDigest(host)
	if note != "" {
		next.appendNote(note)
	}
	if err := m.save(next); err != nil {
		return false, 0, err
	}
	return edited, estimated, nil
}

func (s *transcriptState) appendNote(note string) {
	s.items = slices.Concat(s.items, []any{map[string]any{
		"role": "custom", "customType": "pig-freehand/note", "content": note,
		"display": false, "timestamp": time.Now().UnixMilli(),
	}})
	s.adopted = true
}

// parseTranscriptJSON accepts either {"items": [ {...}, ... ]} or a bare JSON array [ {...}, ... ].
// Every item must be a JSON object.
func parseTranscriptJSON(raw []byte) ([]any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, fmt.Errorf("file is empty")
	}

	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, err
	}

	var items []any
	switch v := decoded.(type) {
	case map[string]any:
		rawItems, ok := v["items"]
		if !ok {
			return nil, fmt.Errorf(`expected {"items": [ {...}, ... ]}`)
		}
		arr, ok := rawItems.([]any)
		if !ok {
			return nil, fmt.Errorf(`"items" must be a JSON array`)
		}
		items = arr
	case []any:
		items = v
	default:
		return nil, fmt.Errorf(`expected {"items": [ {...}, ... ]} or a JSON array`)
	}

	for i, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, fmt.Errorf("item %d must be a JSON object", i)
		}
	}
	return items, nil
}

const imageTokensEst = 1500

// textSizeAndImages computes (JSON character count excluding base64 image data, image count),
// matching microsoft/FreeHand's text_size() heuristic so image payloads do not skew token estimates.
func textSizeAndImages(items []any) (int, int) {
	images := 0
	var strip func(any) any
	strip = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			if t, ok := x["type"].(string); ok {
				if t == "input_image" || t == "image" || t == "image_url" {
					images++
					return map[string]any{"type": t}
				}
			}
			out := make(map[string]any, len(x))
			for k, val := range x {
				out[k] = strip(val)
			}
			return out
		case []any:
			out := make([]any, len(x))
			for i, val := range x {
				out[i] = strip(val)
			}
			return out
		default:
			return v
		}
	}
	stripped := strip(items)
	raw, err := json.Marshal(stripped)
	if err != nil {
		return 0, images
	}
	return len(raw), images
}

func estimateEditedTokens(prevTokens int, before, after []any) (int, int, int) {
	bChars, bImgs := textSizeAndImages(before)
	aChars, aImgs := textSizeAndImages(after)
	if prevTokens <= 0 || bChars <= 0 {
		return 0, bImgs, aImgs
	}
	textTok := prevTokens - bImgs*imageTokensEst
	if textTok < 0 {
		textTok = 0
	}
	est := int(float64(textTok)*float64(aChars)/float64(bChars)) + aImgs*imageTokensEst
	return est, bImgs, aImgs
}
