// SPDX-License-Identifier: MIT

package freehand

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeTestConfig(t *testing.T, raw string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "freehand.json")
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestConfigConversationSettingsAndDefaults(t *testing.T) {
	cwd := t.TempDir()
	defaults, warning := loadConfig(filepath.Join(t.TempDir(), "missing.json"), cwd)
	if warning != "" {
		t.Fatalf("missing config should not warn: %q", warning)
	}
	if !defaults.progressUpdates() || defaults.nextQuestion() ||
		defaults.imageMaxBytes() != defaultImageMaxBytes ||
		!slices.Equal(defaults.instructionFallbackNames(), []string{"CLAUDE.md"}) {
		t.Fatalf("unexpected defaults: %+v", defaults)
	}

	path := writeTestConfig(t, `{
  "progress_updates": false,
  "next_question": true,
  "image_max_bytes": 2048,
  "instruction_fallbacks": ["CLAUDE.md", "DEEPSEEK.md", "../escape", "", ".hidden", "AGENTS.md", "DEEPSEEK.md", "dir\\file", "sub/dir"]
}`)
	cfg, warning := loadConfig(path, cwd)
	if warning != "" {
		t.Fatalf("valid config warned: %q", warning)
	}
	if cfg.progressUpdates() {
		t.Fatal("progress_updates=false was not honored")
	}
	if !cfg.nextQuestion() {
		t.Fatal("next_question=true was not honored")
	}
	if cfg.imageMaxBytes() != 2048 {
		t.Fatalf("image_max_bytes = %d, want 2048", cfg.imageMaxBytes())
	}
	if got, want := cfg.instructionFallbackNames(), []string{"CLAUDE.md", "DEEPSEEK.md"}; !slices.Equal(got, want) {
		t.Fatalf("instruction_fallbacks = %v, want %v", got, want)
	}

	emptyPath := writeTestConfig(t, `{"instruction_fallbacks": []}`)
	empty, warning := loadConfig(emptyPath, cwd)
	if warning != "" {
		t.Fatalf("empty instruction_fallbacks warned: %q", warning)
	}
	if got := empty.instructionFallbackNames(); len(got) != 0 {
		t.Fatalf("instruction_fallbacks=[] should disable fallbacks, got %v", got)
	}

	clampedPath := writeTestConfig(t, `{"image_max_bytes": 1}`)
	clamped, _ := loadConfig(clampedPath, cwd)
	if clamped.imageMaxBytes() != minImageMaxBytes {
		t.Fatalf("image_max_bytes below minimum = %d, want %d", clamped.imageMaxBytes(), minImageMaxBytes)
	}
	largePath := writeTestConfig(t, `{"image_max_bytes": 9000000}`)
	large, _ := loadConfig(largePath, cwd)
	if large.imageMaxBytes() != maxImageMaxBytes {
		t.Fatalf("image_max_bytes above maximum = %d, want %d", large.imageMaxBytes(), maxImageMaxBytes)
	}
}

func TestConfigRejectsNonBooleanConversationToggles(t *testing.T) {
	path := writeTestConfig(t, `{"progress_updates": "yes"}`)
	cfg, warning := loadConfig(path, t.TempDir())
	if warning == "" || !strings.Contains(warning, "not valid JSON") {
		t.Fatalf("expected invalid JSON warning, got %q", warning)
	}
	if !cfg.progressUpdates() || cfg.nextQuestion() {
		t.Fatalf("invalid config should fall back to defaults: %+v", cfg)
	}
}
