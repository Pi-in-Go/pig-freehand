// SPDX-License-Identifier: MIT

package freehand

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	sessionDirEnv         = "FREEHAND_SESSION"
	defaultBashTimeoutS   = 120
	minBashTimeoutS       = 1
	maxBashTimeoutS       = 86400
	defaultMaxOutputChars = 40000
	defaultImageMaxBytes  = 4_000_000
	minImageMaxBytes      = 1024
	maxImageMaxBytes      = 4_000_000
	transcriptFilename    = "transcript.json"
)

var defaultInstructionFallbacks = []string{"CLAUDE.md"}

type pricingPerToken struct {
	Input       float64 `json:"input"`
	CachedInput float64 `json:"cached_input"`
	CacheWrite  float64 `json:"cache_write,omitempty"`
	Output      float64 `json:"output"`
}

type config struct {
	Workdir              string           `json:"workdir,omitempty"`
	BashTimeoutS         int              `json:"bash_timeout_s,omitempty"`
	ToolOutputMaxChars   int              `json:"tool_output_max_chars,omitempty"`
	StatusLine           *bool            `json:"status_line,omitempty"`
	ContextWindow        int              `json:"context_window,omitempty"`
	PricingPerToken      *pricingPerToken `json:"pricing_per_token,omitempty"`
	ProgressUpdates      *bool            `json:"progress_updates,omitempty"`
	NextQuestion         *bool            `json:"next_question,omitempty"`
	InstructionFallbacks *[]string        `json:"instruction_fallbacks,omitempty"`
	ImageMaxBytes        int              `json:"image_max_bytes,omitempty"`
}

func (c config) includeStatusLine() bool {
	return c.StatusLine == nil || *c.StatusLine
}

func (c config) bashTimeoutS() int {
	if c.BashTimeoutS <= 0 {
		return defaultBashTimeoutS
	}
	return min(c.BashTimeoutS, maxBashTimeoutS)
}

func (c config) maxOutputChars() int {
	if c.ToolOutputMaxChars <= 0 {
		return defaultMaxOutputChars
	}
	return c.ToolOutputMaxChars
}

func (c config) progressUpdates() bool {
	return c.ProgressUpdates == nil || *c.ProgressUpdates
}

func (c config) nextQuestion() bool {
	return c.NextQuestion != nil && *c.NextQuestion
}

func (c config) imageMaxBytes() int {
	if c.ImageMaxBytes <= 0 {
		return defaultImageMaxBytes
	}
	return min(max(c.ImageMaxBytes, minImageMaxBytes), maxImageMaxBytes)
}

func (c config) instructionFallbackNames() []string {
	if c.InstructionFallbacks == nil {
		return append([]string(nil), defaultInstructionFallbacks...)
	}
	names := make([]string, 0, len(*c.InstructionFallbacks))
	for _, name := range *c.InstructionFallbacks {
		if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) ||
			strings.HasPrefix(name, ".") || name == "AGENTS.md" || slices.Contains(names, name) {
			continue
		}
		names = append(names, name)
	}
	return names
}

func loadConfig(path, cwd string) (config, string) {
	defaults := config{Workdir: cwd}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return defaults, ""
		}
		return defaults, "[harness] freehand.json could not be read (" + err.Error() + "). Using default settings."
	}
	var cfg config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return defaults, "[harness] freehand.json is not valid JSON (" + err.Error() + "). Using default settings."
	}
	switch {
	case strings.TrimSpace(cfg.Workdir) == "":
		cfg.Workdir = cwd
	case !filepath.IsAbs(cfg.Workdir):
		cfg.Workdir = filepath.Join(cwd, cfg.Workdir)
	}
	cfg.ContextWindow = max(0, cfg.ContextWindow)
	return cfg, ""
}
