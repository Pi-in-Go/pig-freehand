// SPDX-License-Identifier: MIT

package freehand

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const (
	// EnvSessionDir overrides the Freehand session directory (default: <cwd>/.freehand).
	EnvSessionDir = "FREEHAND_SESSION"

	defaultBashTimeoutS    = 120
	minBashTimeoutS        = 1
	maxBashTimeoutS        = 86400
	defaultMaxOutputChars  = 40000
	defaultStatusLineOn    = true
	transcriptFilename     = "transcript.json"
	configFilename         = "config.json"
	stateDirname           = ".state"
	logDirname             = "log"
	outputsDirname         = "outputs"
	lastGoodTranscriptName = "transcript.last_good.json"
	metaFilename           = "meta.json"
)

// PricingPerToken specifies USD per single token for cost reporting.
type PricingPerToken struct {
	Input       float64 `json:"input"`
	CachedInput float64 `json:"cached_input"`
	CacheWrite  float64 `json:"cache_write,omitempty"`
	Output      float64 `json:"output"`
}

// Config holds runtime settings loaded from <session_dir>/config.json.
type Config struct {
	Workdir            string           `json:"workdir,omitempty"`
	BashTimeoutS       int              `json:"bash_timeout_s,omitempty"`
	ToolOutputMaxChars int              `json:"tool_output_max_chars,omitempty"`
	StatusLine         *bool            `json:"status_line,omitempty"`
	ContextWindow      int              `json:"context_window,omitempty"`
	PricingPerToken    *PricingPerToken `json:"pricing_per_token,omitempty"`
}

// DefaultConfig returns Freehand's default runtime configuration.
func DefaultConfig(workdir string) Config {
	on := defaultStatusLineOn
	return Config{
		Workdir:            workdir,
		BashTimeoutS:       defaultBashTimeoutS,
		ToolOutputMaxChars: defaultMaxOutputChars,
		StatusLine:         &on,
	}
}

// StatusLineEnabled reports whether the per-turn [harness] footer should be appended.
func (c Config) StatusLineEnabled() bool {
	if c.StatusLine == nil {
		return defaultStatusLineOn
	}
	return *c.StatusLine
}

// EffectiveBashTimeoutS returns the default bash timeout clamped to [1, 86400].
func (c Config) EffectiveBashTimeoutS() int {
	return clampTimeoutS(c.BashTimeoutS, defaultBashTimeoutS)
}

// EffectiveMaxOutputChars returns the maximum tool output length before middle-truncation.
func (c Config) EffectiveMaxOutputChars() int {
	if c.ToolOutputMaxChars <= 0 {
		return defaultMaxOutputChars
	}
	return c.ToolOutputMaxChars
}

// clampTimeoutS clamps a requested timeout in seconds to Freehand's [1, 86400] range.
func clampTimeoutS(v, fallback int) int {
	if v <= 0 {
		v = fallback
	}
	if v < minBashTimeoutS {
		return minBashTimeoutS
	}
	if v > maxBashTimeoutS {
		return maxBashTimeoutS
	}
	return v
}

// resolveSessionDir determines the Freehand session directory.
// Precedence: explicit override -> $FREEHAND_SESSION -> <cwd>/.freehand.
func resolveSessionDir(explicit, cwd string, getenv func(string) string) string {
	if s := strings.TrimSpace(explicit); s != "" {
		return s
	}
	if getenv != nil {
		if s := strings.TrimSpace(getenv(EnvSessionDir)); s != "" {
			return s
		}
	}
	if strings.TrimSpace(cwd) == "" {
		return ".freehand"
	}
	return filepath.Join(cwd, ".freehand")
}

// loadConfig reads <sessionDir>/config.json if present, overlaying defaults.
// Returns the merged config and an optional warning note if config.json was invalid.
func loadConfig(sessionDir, cwd string) (Config, string) {
	cfg := DefaultConfig(cwd)
	path := filepath.Join(sessionDir, configFilename)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, ""
		}
		return cfg, "[harness] config.json could not be read (" + err.Error() + "); using default settings."
	}
	var disk Config
	if err := json.Unmarshal(raw, &disk); err != nil {
		return cfg, "[harness] config.json is not valid JSON (" + err.Error() + "); using default settings."
	}
	if strings.TrimSpace(disk.Workdir) != "" {
		cfg.Workdir = disk.Workdir
	}
	if disk.BashTimeoutS > 0 {
		cfg.BashTimeoutS = clampTimeoutS(disk.BashTimeoutS, defaultBashTimeoutS)
	}
	if disk.ToolOutputMaxChars > 0 {
		cfg.ToolOutputMaxChars = disk.ToolOutputMaxChars
	}
	if disk.StatusLine != nil {
		cfg.StatusLine = disk.StatusLine
	}
	if disk.ContextWindow > 0 {
		cfg.ContextWindow = disk.ContextWindow
	}
	if disk.PricingPerToken != nil {
		cfg.PricingPerToken = disk.PricingPerToken
	}
	return cfg, ""
}
