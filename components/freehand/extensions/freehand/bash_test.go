// SPDX-License-Identifier: MIT

package freehand

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBashOutputPreviewKeepsOddCharacterBudget(t *testing.T) {
	output, err := os.Create(filepath.Join(t.TempDir(), "bash.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()

	if _, err := output.WriteString("áβ" + strings.Repeat("x", maxPreviewBytes) + "界"); err != nil {
		t.Fatal(err)
	}
	preview, truncated, err := readBashOutput(output, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !truncated || !strings.HasPrefix(preview, "áβ\n") || !strings.HasSuffix(preview, "\n界") {
		t.Fatalf("unexpected three-character preview %q (truncated = %t)", preview, truncated)
	}
}

func TestBashTimeoutRejectsFractionalSeconds(t *testing.T) {
	if _, err := parseTimeoutSeconds("1.5"); err == nil {
		t.Fatal("timeout_s = 1.5 succeeded, want an error")
	}
}

func TestBashRunCancelsRunningShell(t *testing.T) {
	dir := t.TempDir()
	cancelled := make(chan struct{})
	go func() {
		time.Sleep(100 * time.Millisecond)
		close(cancelled)
	}()
	cmd := bashCommand{
		command:        "sleep 30",
		workdir:        dir,
		sessionDir:     dir,
		timeoutS:       30,
		maxOutputChars: 1024,
		logPattern:     "cancel_*.txt",
	}
	start := time.Now()
	res := cmd.run(cancelled)
	elapsed := time.Since(start)
	if res.ExitCode != 130 {
		t.Fatalf("ExitCode = %d, want 130", res.ExitCode)
	}
	if res.TimedOut {
		t.Fatalf("TimedOut = true, want false")
	}
	if elapsed > 5*time.Second {
		t.Fatalf("cancellation took %v, expected < 5s", elapsed)
	}
}
