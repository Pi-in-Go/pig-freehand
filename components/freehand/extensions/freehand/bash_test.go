// SPDX-License-Identifier: MIT

package freehand

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
