// SPDX-License-Identifier: MIT

package freehand

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// transcriptEnvelope is the JSON structure written to <session_dir>/transcript.json,
// matching microsoft/FreeHand's {"items": [...]} format.
type transcriptEnvelope struct {
	Items []any `json:"items"`
}

// transcriptEdit records a single model-initiated edit of transcript.json.
type transcriptEdit struct {
	Turn         int
	ItemsBefore  int
	ItemsAfter   int
	BytesBefore  int
	BytesAfter   int
	ImagesBefore int
	ImagesAfter  int
	EstTokens    int
}

// transcriptManager manages serialization, SHA-256 change detection, validation,
// persistent adoption across turns, and automatic rollback of <session_dir>/transcript.json.
//
// Because PiG's `context` event is a per-call transform over the host's append-only
// session history, once the model edits transcript.json we retain the adopted
// working transcript in memory (adoptedItems) along with the host message count
// (hostLen) at the last sync. On subsequent unedited turns we append only the newly
// added host tail messages onto adoptedItems so pruned history never snaps back.
type transcriptManager struct {
	sessionDir     string
	transcriptPath string
	stateDir       string
	lastGoodPath   string

	lastSHA      string
	hostLen      int
	savedBytes   int
	savedItems   []any
	hasAdopted   bool
	adoptedItems []any
	editCount    int
	lastEdit     *transcriptEdit
}

func newTranscriptManager(sessionDir string) *transcriptManager {
	stateDir := filepath.Join(sessionDir, stateDirname)
	return &transcriptManager{
		sessionDir:     sessionDir,
		transcriptPath: filepath.Join(sessionDir, transcriptFilename),
		stateDir:       stateDir,
		lastGoodPath:   filepath.Join(stateDir, lastGoodTranscriptName),
	}
}

func (m *transcriptManager) Path() string {
	return m.transcriptPath
}

func (m *transcriptManager) ensureDirs() error {
	if err := os.MkdirAll(m.sessionDir, 0o755); err != nil {
		return err
	}
	return os.MkdirAll(m.stateDir, 0o755)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func marshalTranscript(items []any) ([]byte, error) {
	if items == nil {
		items = []any{}
	}
	raw, err := json.MarshalIndent(transcriptEnvelope{Items: items}, "", " ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// Save writes items atomically to transcript.json and updates the last-good backup.
func (m *transcriptManager) Save(items []any, hostLen int, saveGood bool) error {
	if err := m.ensureDirs(); err != nil {
		return err
	}
	raw, err := marshalTranscript(items)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(m.transcriptPath, raw); err != nil {
		return err
	}
	m.lastSHA = sha256Hex(raw)
	m.hostLen = hostLen
	m.savedBytes = len(raw)
	m.savedItems = append([]any(nil), items...)
	if saveGood {
		_ = writeFileAtomic(m.lastGoodPath, raw)
	}
	return nil
}

// hostTail returns messages appended by the host since the last sync.
// If the host session shrank (e.g., /new or /tree branch switch), it resets adoption.
func (m *transcriptManager) hostTail(currentMessages []any) ([]any, bool) {
	if len(currentMessages) < m.hostLen {
		// Host history shrank (session switch/branch); reset adopted state.
		m.hasAdopted = false
		m.adoptedItems = nil
		m.hostLen = 0
		return nil, true
	}
	if m.hostLen >= 0 && m.hostLen < len(currentMessages) {
		return append([]any(nil), currentMessages[m.hostLen:]...), false
	}
	return nil, false
}

// SyncFromDisk checks whether transcript.json was modified since the last Save.
//
// Return values:
//   - result: the message list to dispatch to the LLM
//   - replace: whether the caller must return {"messages": result} to PiG
//   - edited: whether the model newly edited transcript.json on this turn
//   - note: optional [harness] warning note if a malformed edit was reverted
func (m *transcriptManager) SyncFromDisk(currentMessages []any, turn, prevContextTokens int) (result []any, replace bool, edited bool, note string, err error) {
	if err := m.ensureDirs(); err != nil {
		return currentMessages, false, false, "", err
	}

	raw, readErr := os.ReadFile(m.transcriptPath)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			_ = m.Save(currentMessages, len(currentMessages), true)
			return currentMessages, false, false, "", nil
		}
		return currentMessages, false, false, "", readErr
	}

	tail, reset := m.hostTail(currentMessages)
	currentSHA := sha256Hex(raw)

	if m.lastSHA == "" || currentSHA == m.lastSHA || reset {
		// No external edit occurred on this turn.
		if m.hasAdopted && !reset {
			// Keep previously adopted (pruned/edited) transcript and append only the new host tail.
			next := make([]any, 0, len(m.adoptedItems)+len(tail))
			next = append(next, m.adoptedItems...)
			next = append(next, tail...)
			m.adoptedItems = next
			_ = m.Save(next, len(currentMessages), true)
			return next, true, false, "", nil
		}
		_ = m.Save(currentMessages, len(currentMessages), true)
		return currentMessages, false, false, "", nil
	}

	// File was edited on disk! Parse and validate.
	parsed, parseErr := parseTranscriptJSON(raw)
	if parseErr != nil {
		// Automatically revert to last good transcript and emit error feedback.
		var fallback []any
		if m.hasAdopted {
			fallback = make([]any, 0, len(m.adoptedItems)+len(tail))
			fallback = append(fallback, m.adoptedItems...)
			fallback = append(fallback, tail...)
			m.adoptedItems = fallback
		} else {
			fallback = currentMessages
		}
		m.revertToLastGood(fallback, len(currentMessages))
		warn := fmt.Sprintf("[harness] transcript.json was edited but could not be loaded (%v); the previous transcript is used.", parseErr)
		return fallback, m.hasAdopted, false, warn, nil
	}

	beforeItems := m.savedItems
	if beforeItems == nil {
		beforeItems = currentMessages
	}
	estTokens, imgBefore, imgAfter := estimateEditedTokens(prevContextTokens, beforeItems, parsed)

	adopted := make([]any, 0, len(parsed)+len(tail))
	adopted = append(adopted, parsed...)
	adopted = append(adopted, tail...)

	m.hasAdopted = true
	m.adoptedItems = adopted
	m.editCount++
	m.lastEdit = &transcriptEdit{
		Turn:         turn,
		ItemsBefore:  len(beforeItems),
		ItemsAfter:   len(parsed),
		BytesBefore:  m.savedBytes,
		BytesAfter:   len(raw),
		ImagesBefore: imgBefore,
		ImagesAfter:  imgAfter,
		EstTokens:    estTokens,
	}

	// Save the adopted transcript (with tail included) so the next turn sees the exact state.
	_ = m.Save(adopted, len(currentMessages), true)
	return adopted, true, true, "", nil
}

func (m *transcriptManager) revertToLastGood(fallback []any, hostLen int) {
	if raw, err := os.ReadFile(m.lastGoodPath); err == nil {
		if writeErr := writeFileAtomic(m.transcriptPath, raw); writeErr == nil {
			m.lastSHA = sha256Hex(raw)
			m.hostLen = hostLen
			return
		}
	}
	_ = m.Save(fallback, hostLen, true)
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
