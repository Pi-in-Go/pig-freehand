// SPDX-License-Identifier: MIT

package freehand

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

type bashResult struct {
	Output      string
	ExitCode    int
	TimedOut    bool
	TimeoutS    int
	Duration    time.Duration
	Truncated   bool
	SavedOutput string
	outputErr   error
}

type bashCommand struct {
	command        string
	workdir        string
	sessionDir     string
	timeoutS       int
	maxOutputChars int
	logPattern     string
}

func (b bashCommand) run(cancelled <-chan struct{}) bashResult {
	start := time.Now()
	result := bashResult{ExitCode: -1, TimeoutS: b.timeoutS}
	select {
	case <-cancelled:
		result.ExitCode = 130
		return result
	default:
	}

	outputDir := filepath.Join(b.sessionDir, "log", "outputs")
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		result.Output = fmt.Sprintf("could not create bash output directory: %v", err)
		return result
	}
	output, err := os.CreateTemp(outputDir, b.logPattern)
	if err != nil {
		result.Output = fmt.Sprintf("could not open bash output log: %v", err)
		return result
	}
	defer output.Close()

	cmdCtx, cancel := context.WithTimeout(context.Background(), time.Duration(b.timeoutS)*time.Second)
	defer cancel()
	cancelDone := make(chan struct{})
	defer close(cancelDone)
	go func() {
		select {
		case <-cancelled:
			cancel()
		case <-cancelDone:
		}
	}()

	cmd := exec.CommandContext(cmdCtx, "bash", "-lc", b.command)
	cmd.Dir = b.workdir
	cmd.Env = append(cmd.Environ(), sessionDirEnv+"="+b.sessionDir)
	cmd.Stdout, cmd.Stderr = output, output
	configureProcessGroup(cmd)
	cmd.Cancel = func() error {
		killProcessGroup(cmd)
		return nil
	}
	if err := cmd.Start(); err != nil {
		result.Output = fmt.Sprintf("failed to start bash: %v", err)
		return result
	}

	waitErr := cmd.Wait()
	select {
	case <-cancelled:
		result.ExitCode = 130
	default:
		if errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
			result.TimedOut = true
			result.ExitCode = 124
		} else {
			result.ExitCode = cmd.ProcessState.ExitCode()
			if waitErr != nil && result.ExitCode == -1 {
				result.Output = waitErr.Error()
			}
		}
	}
	result.Duration = time.Since(start)
	result.SavedOutput = output.Name()
	shown, truncated, err := readBashOutput(output, b.maxOutputChars)
	if err != nil {
		result.outputErr = err
		result.Output = fmt.Sprintf("could not read bash output: %v", err)
		return result
	}
	if shown != "" {
		result.Output = shown
	}
	result.Truncated = truncated
	return result
}

const maxPreviewBytes = 4_000_000

func readBashOutput(output *os.File, maxChars int) (string, bool, error) {
	info, err := output.Stat()
	if err != nil {
		return "", false, err
	}
	if info.Size() <= maxPreviewBytes {
		raw, err := io.ReadAll(io.NewSectionReader(output, 0, info.Size()))
		if err != nil {
			return "", false, err
		}
		text := strings.ToValidUTF8(string(raw), "�")
		shown := middleTruncate(text, maxChars, output.Name())
		return shown, shown != text, nil
	}

	tailChars := maxChars / 2
	headChars := maxChars - tailChars
	edgeBytes := int64(min(headChars, maxPreviewBytes/2/utf8.UTFMax) * utf8.UTFMax)
	head, err := io.ReadAll(io.NewSectionReader(output, 0, edgeBytes))
	if err != nil {
		return "", false, err
	}
	tail, err := io.ReadAll(io.NewSectionReader(output, info.Size()-edgeBytes, edgeBytes))
	if err != nil {
		return "", false, err
	}
	headRunes := []rune(strings.ToValidUTF8(string(head), "�"))
	tailRunes := []rune(strings.ToValidUTF8(string(tail), "�"))
	marker := fmt.Sprintf("\n... [output truncated; full output saved to %s] ...\n", output.Name())
	prefix := string(headRunes[:min(headChars, len(headRunes))])
	suffix := string(tailRunes[max(0, len(tailRunes)-tailChars):])
	return prefix + marker + suffix, true, nil
}

func formatBashResult(res bashResult) string {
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
	return b.String()
}

func middleTruncate(s string, maxChars int, savedPath string) string {
	if maxChars <= 0 || utf8.RuneCountInString(s) <= maxChars {
		return s
	}
	runes := []rune(s)
	head := (maxChars + 1) / 2
	tail := maxChars / 2
	marker := fmt.Sprintf("\n... [%d chars omitted; full output saved to %s] ...\n", len(runes)-maxChars, savedPath)
	return string(runes[:head]) + marker + string(runes[len(runes)-tail:])
}

func parseTimeoutSeconds(value json.Number) (int, error) {
	seconds, err := value.Float64()
	if err != nil || math.IsNaN(seconds) || seconds != math.Trunc(seconds) {
		return 0, errors.New("timeout_s must be a whole number of seconds")
	}
	if seconds < minBashTimeoutS || seconds > maxBashTimeoutS {
		return 0, fmt.Errorf("timeout_s must be between %d and %d seconds", minBashTimeoutS, maxBashTimeoutS)
	}
	return int(seconds), nil
}
