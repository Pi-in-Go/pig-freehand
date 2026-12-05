// SPDX-License-Identifier: MIT

package freehand

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const (
	// EnvSessionDir supplies Bash with the scratch directory of this session.
	EnvSessionDir = "FREEHAND_SESSION"

	defaultBashTimeoutS   = 120
	minBashTimeoutS       = 1
	maxBashTimeoutS       = 86400
	defaultMaxOutputChars = 40000
	defaultStatusLineOn   = true
	transcriptFilename    = "transcript.json"
	logDirname            = "log"
	outputsDirname        = "outputs"
)

// PricingPerToken specifies USD per single token for cost reporting.
type PricingPerToken struct {
	Input       float64 `json:"input"`
	CachedInput float64 `json:"cached_input"`
	CacheWrite  float64 `json:"cache_write,omitempty"`
	Output      float64 `json:"output"`
}

// Config holds runtime settings loaded from PiG's freehand.json.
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

func resolveWorkPath(cwd, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(cwd, path)
}

// loadConfig reads the optional Freehand configuration over its defaults.
// Returns the merged config and an optional warning note if config.json was invalid.
func loadConfig(path, cwd string) (Config, string) {
	cfg := DefaultConfig(cwd)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, ""
		}
		return cfg, "[harness] freehand.json could not be read (" + err.Error() + "). Using default settings."
	}
	var disk Config
	if err := json.Unmarshal(raw, &disk); err != nil {
		return cfg, "[harness] freehand.json is not valid JSON (" + err.Error() + "). Using default settings."
	}
	if strings.TrimSpace(disk.Workdir) != "" {
		cfg.Workdir = resolveWorkPath(cwd, disk.Workdir)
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
