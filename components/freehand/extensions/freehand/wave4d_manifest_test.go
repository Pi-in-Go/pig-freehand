// SPDX-License-Identifier: MIT

package freehand_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readPigletManifest(t *testing.T, variant string) string {
	t.Helper()
	path := filepath.Join("..", "..", "..", "..", "piglets", variant, "piglet.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

func assertOmitsUnsupportedManifestKeys(t *testing.T, variant, manifest string) {
	t.Helper()
	unsupported := []string{
		"changelog:",
		"startupNoticeStyle:",
		"startupChangelogMode:",
		"autocompleteStyle:",
		"autocompleteMaxVisible:",
	}
	for _, key := range unsupported {
		if strings.Contains(manifest, key) {
			t.Errorf("%s piglet.yaml still contains unsupported PiG v0.9.5 key %q", variant, key)
		}
	}
}

func TestPigletManifestsOmitUnsupportedV095KeysAndPreserveSeparation(t *testing.T) {
	minimal := readPigletManifest(t, "freehand-minimal")
	enhanced := readPigletManifest(t, "freehand-enhanced")

	assertOmitsUnsupportedManifestKeys(t, "freehand-minimal", minimal)
	assertOmitsUnsupportedManifestKeys(t, "freehand-enhanced", enhanced)

	// Verify freehand-minimal preserves strict tools: [], empty discovery, and strip isolation.
	for _, required := range []string{
		"name: freehand-minimal",
		"tools: []",
		"discovery:\n  extensions: []\n  skills: []",
		"strip:\n  extensions: [codemode, tool-search, mcp]",
		"quietStartup: header",
	} {
		if !strings.Contains(minimal, required) {
			t.Errorf("freehand-minimal piglet.yaml missing required minimal isolation stanza %q", required)
		}
	}

	// Verify freehand-enhanced preserves tools: [], enhanced extensions, and workspace/user discovery.
	for _, required := range []string{
		"name: freehand-enhanced",
		"tools: []",
		"- name: freehand-enhanced",
		"- name: codemode",
		"- name: tool-search",
		"- name: pig-mcp-adapter",
		"discovery:\n  extensions: [workspace, user]\n  skills: [workspace, user]",
		"quietStartup: header",
	} {
		if !strings.Contains(enhanced, required) {
			t.Errorf("freehand-enhanced piglet.yaml missing required enhanced stanza %q", required)
		}
	}
}
