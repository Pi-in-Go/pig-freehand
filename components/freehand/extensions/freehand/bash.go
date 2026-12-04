// SPDX-License-Identifier: MIT

package freehand

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// bashResult captures the execution outcome of a single bash(command, timeout_s?) call.
type bashResult struct {
	Output      string
	ExitCode    int
	TimedOut    bool
	TimeoutS    int
	Duration    time.Duration
	Truncated   bool
	SavedOutput string
}

// syncBuffer is a goroutine-safe bytes.Buffer for capturing combined stdout+stderr.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// runBash executes command via `bash -lc <command>` inside workdir with a model-controlled
// timeout in [1, 86400] seconds. Combined stdout and stderr are returned alongside exit code.
func runBash(parent context.Context, command, workdir string, timeoutS int, sessionDir string, turn, callSeq, maxChars int) bashResult {
	timeoutS = clampTimeoutS(timeoutS, defaultBashTimeoutS)
	start := time.Now()

	ctx, cancel := context.WithTimeout(parent, time.Duration(timeoutS)*time.Second)
	defer cancel()

	cmd := exec.Command("bash", "-lc", command)
	if strings.TrimSpace(workdir) != "" {
		cmd.Dir = workdir
	}
	configureProcessGroup(cmd)

	var out syncBuffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	if err := cmd.Start(); err != nil {
		return bashResult{
			Output:   fmt.Sprintf("failed to start bash: %v", err),
			ExitCode: -1,
			TimeoutS: timeoutS,
			Duration: time.Since(start),
		}
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	var waitErr error
	timedOut := false
	select {
	case waitErr = <-waitCh:
	case <-ctx.Done():
		timedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
		killProcessGroup(cmd)
		select {
		case waitErr = <-waitCh:
		case <-time.After(3 * time.Second):
			waitErr = ctx.Err()
		}
	}

	dur := time.Since(start)
	exitCode := 0
	if timedOut {
		exitCode = 124
	} else if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}

	raw := out.String()
	truncated := false
	savedPath := ""
	if maxChars > 0 && len(raw) > maxChars {
		truncated = true
		savedPath = saveFullOutput(sessionDir, turn, callSeq, raw)
		raw = middleTruncate(raw, maxChars, savedPath)
	}

	return bashResult{
		Output:      raw,
		ExitCode:    exitCode,
		TimedOut:    timedOut,
		TimeoutS:    timeoutS,
		Duration:    dur,
		Truncated:   truncated,
		SavedOutput: savedPath,
	}
}

// formatBashResult renders the combined stdout/stderr, timeout notice, exit code,
// pending harness notes, and the one-line status footer.
func formatBashResult(res bashResult, notes []string, statusLine string) string {
	var b strings.Builder
	if res.Output != "" {
		b.WriteString(res.Output)
		if !strings.HasSuffix(res.Output, "\n") {
			b.WriteByte('\n')
		}
	}
	if res.TimedOut {
		fmt.Fprintf(&b, "[timed out after %ds; process group killed]\n", res.TimeoutS)
	}
	fmt.Fprintf(&b, "[exit code: %d]", res.ExitCode)
	for _, note := range notes {
		if strings.TrimSpace(note) != "" {
			b.WriteByte('\n')
			b.WriteString(note)
		}
	}
	if strings.TrimSpace(statusLine) != "" {
		b.WriteByte('\n')
		b.WriteString(statusLine)
	}
	return b.String()
}

func saveFullOutput(sessionDir string, turn, callSeq int, raw string) string {
	if strings.TrimSpace(sessionDir) == "" {
		return ""
	}
	dir := filepath.Join(sessionDir, logDirname, outputsDirname)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	name := fmt.Sprintf("turn_%04d_call_%02d.txt", turn, callSeq)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		return ""
	}
	return path
}

// middleTruncate keeps head and tail halves around a clear omission marker,
// matching Freehand's tool_output_max_chars middle-truncation behavior.
func middleTruncate(s string, maxChars int, savedPath string) string {
	if maxChars <= 0 || len(s) <= maxChars {
		return s
	}
	half := maxChars / 2
	if half < 1 {
		half = 1
	}
	omitted := len(s) - 2*half
	var marker string
	if savedPath != "" {
		marker = fmt.Sprintf("\n... [%d chars omitted; full output saved to %s] ...\n", omitted, savedPath)
	} else {
		marker = fmt.Sprintf("\n... [%d chars omitted] ...\n", omitted)
	}
	return s[:half] + marker + s[len(s)-half:]
}

// parseTimeoutParam parses an optional timeout_s argument (int, float64, json.Number, or numeric string).
func parseTimeoutParam(v any, defaultVal int) (int, error) {
	if v == nil {
		return defaultVal, nil
	}
	switch n := v.(type) {
	case int:
		return clampTimeoutS(n, defaultVal), nil
	case int64:
		return clampTimeoutS(int(n), defaultVal), nil
	case float64:
		if n != float64(int(n)) && n < 1 {
			return 0, fmt.Errorf("bash: timeout_s must be at least 1 second")
		}
		return clampTimeoutS(int(n), defaultVal), nil
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return defaultVal, nil
		}
		parsed, err := strconv.Atoi(s)
		if err != nil {
			return 0, fmt.Errorf("bash: timeout_s must be an integer number of seconds")
		}
		return clampTimeoutS(parsed, defaultVal), nil
	default:
		return 0, fmt.Errorf("bash: timeout_s must be an integer number of seconds")
	}
}
