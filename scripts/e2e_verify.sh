#!/bin/bash
# End-to-end verifier for pig-freehand.
# Validates the Package and staged Piglet with the real `pig` CLI and runs
# the 4-turn real-PiG fixture test (`go test -tags=e2e`).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
EXT_DIR="$REPO_ROOT/components/freehand/extensions/freehand"

for bin in pig go jq; do
  if ! command -v "$bin" >/dev/null 2>&1; then
    echo "ERROR: required command '$bin' not found on PATH" >&2
    exit 1
  fi
done

echo "=== 1. Validate component Package ==="
pig package validate "$REPO_ROOT/components/freehand"

TMP_BASE="${GOTMPDIR:-${TMPDIR:-/tmp}}"
mkdir -p "$TMP_BASE"
STAGE_DIR="$(mktemp -d "$TMP_BASE/pig-freehand-stage.XXXXXX")"
trap 'rm -rf "$STAGE_DIR"' EXIT

echo "=== 2. Stage and validate Piglet ==="
mkdir -p "$STAGE_DIR/packages"
cp -R "$REPO_ROOT/components/freehand" "$STAGE_DIR/packages/freehand"
sed 's|local:../../components/freehand|local:./packages/freehand|' \
  "$REPO_ROOT/piglets/pig-freehand/piglet.yaml" > "$STAGE_DIR/piglet.yaml"

pig piglet validate "$STAGE_DIR/piglet.yaml"

echo "=== 3. Run real-PiG end-to-end fixture test ==="
(
  cd "$EXT_DIR"
  PIG_FREEHAND_STAGE_PIGLET="$STAGE_DIR/piglet.yaml" \
    go test -tags=e2e -v -run TestRealPiGEndToEnd .
)

echo "PASS: All pig-freehand end-to-end checks succeeded."
