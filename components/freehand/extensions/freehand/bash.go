// SPDX-License-Identifier: MIT

package freehand

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
}

// runBash writes both streams directly to disk. Background processes that
// inherit the output descriptors can keep logging after the shell exits.
func runBash(abort <-chan struct{}, command, workdir string, timeoutS int, sessionDir string, turn, callSeq, maxChars int) bashResult {
	start := time.Now()
	result := bashResult{ExitCode: -1, TimeoutS: timeoutS}
	select {
	case <-abort:
		result.ExitCode = 130
		return result
	default:
	}

	dir := filepath.Join(sessionDir, logDirname, outputsDirname)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		result.Output = fmt.Sprintf("could not create bash output directory: %v", err)
		return result
	}
	output, err := os.CreateTemp(dir, fmt.Sprintf("turn_%04d_call_%02d_*.txt", turn, callSeq))
	if err != nil {
		result.Output = fmt.Sprintf("could not open bash output log: %v", err)
		return result
	}
	defer output.Close()

	cmd := exec.Command("bash", "-lc", command)
	cmd.Dir = workdir
	cmd.Env = append(cmd.Environ(), EnvSessionDir+"="+sessionDir)
	cmd.Stdout, cmd.Stderr = output, output
	configureProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		result.Output = fmt.Sprintf("failed to start bash: %v", err)
		return result
	}

	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	timer := time.NewTimer(time.Duration(timeoutS) * time.Second)
	defer timer.Stop()
	select {
	case err := <-wait:
		result.ExitCode = cmd.ProcessState.ExitCode()
		if err != nil && result.ExitCode == -1 {
			result.Output = err.Error()
		}
	case <-timer.C:
		killProcessGroup(cmd)
		<-wait
		result.TimedOut = true
		result.ExitCode = 124
	case <-abort:
		killProcessGroup(cmd)
		<-wait
		result.ExitCode = 130
	}
	result.Duration = time.Since(start)
	shown, truncated, err := readBashOutput(output, maxChars)
	if err != nil {
		result.Output = fmt.Sprintf("could not read bash output: %v", err)
		return result
	}
	if shown != "" {
		result.Output = shown
	}
	result.Truncated = truncated
	result.SavedOutput = output.Name()
	return result
}

func readBashOutput(output *os.File, maxChars int) (string, bool, error) {
	const previewLimit = 4_000_000
	info, err := output.Stat()
	if err != nil {
		return "", false, err
	}
	if info.Size() <= previewLimit {
		raw, err := io.ReadAll(io.NewSectionReader(output, 0, info.Size()))
		if err != nil {
			return "", false, err
		}
		text := strings.ToValidUTF8(string(raw), "�")
		shown := middleTruncate(text, maxChars, output.Name())
		return shown, shown != text, nil
	}

	// Allow up to four bytes per preview character without reading the full log.
	half := min(previewLimit/2, min(maxChars, previewLimit)*utf8.UTFMax/2+utf8.UTFMax)
	head, err := io.ReadAll(io.NewSectionReader(output, 0, int64(half)))
	if err != nil {
		return "", false, err
	}
	tail, err := io.ReadAll(io.NewSectionReader(output, info.Size()-int64(half), int64(half)))
	if err != nil {
		return "", false, err
	}
	headChars := []rune(strings.ToValidUTF8(string(head), "�"))
	tailChars := []rune(strings.ToValidUTF8(string(tail), "�"))
	keep := max(1, maxChars/2)
	marker := fmt.Sprintf("\n... [output truncated; full output saved to %s] ...\n", output.Name())
	return string(headChars[:min(keep, len(headChars))]) + marker + string(tailChars[max(0, len(tailChars)-keep):]), true, nil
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

// middleTruncate keeps whole characters from both ends of the output.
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

func parseTimeoutParam(v any, defaultVal int) (int, error) {
	if v == nil {
		return defaultVal, nil
	}
	number, err := strconv.ParseFloat(fmt.Sprint(v), 64)
	if err != nil {
		return 0, fmt.Errorf("bash: timeout_s must be a number of seconds")
	}
	if number < minBashTimeoutS || number > maxBashTimeoutS || number != number {
		return 0, fmt.Errorf("bash: timeout_s must be between %d and %d seconds", minBashTimeoutS, maxBashTimeoutS)
	}
	return int(number), nil
}
