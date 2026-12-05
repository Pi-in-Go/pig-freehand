#!/usr/bin/env bash
# End-to-end verifier for pig-freehand.
# Validates the Package and Piglet with the system `pig` and runs the Go tests.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
EXT_DIR="$REPO_ROOT/components/freehand/extensions/freehand"

for bin in pig go jq; do
  if ! command -v "$bin" >/dev/null 2>&1; then
    echo "ERROR: required command '$bin' not found on PATH" >&2
    exit 1
  fi
done

TMP_BASE="${XDG_CACHE_HOME:-$HOME/.cache}/pig-freehand"
mkdir -p "$TMP_BASE"
TEST_DIR="$(mktemp -d "$TMP_BASE/verify.XXXXXX")"
trap 'rm -rf "$TEST_DIR"' EXIT

export TMPDIR="$TEST_DIR"
export GOTMPDIR="$TEST_DIR"
export PIG_HOME="$TEST_DIR/pig"
export PIG_CODING_AGENT_DIR="$PIG_HOME/agent"
export PI_OFFLINE=1

echo "=== 1. Validate component Package ==="
pig package validate "$REPO_ROOT/components/freehand"

echo "=== 2. Stage and validate Piglets ==="
sh "$REPO_ROOT/scripts/stage-piglets.sh"
pig piglet validate "$REPO_ROOT/dist/staged/piglets/freehand-minimal/piglet.yaml"
pig piglet validate "$REPO_ROOT/dist/staged/piglets/freehand-enhanced/piglet.yaml"

echo "=== 3. Run unit and SDK wire tests ==="
SDK_DIR="$(pig reload --sdk-path)"
cp "$EXT_DIR/go.mod" "$TEST_DIR/freehand.mod"

(
  cd "$EXT_DIR"
  go mod edit -modfile="$TEST_DIR/freehand.mod" \
    -replace="github.com/MichaelKinsy/PiG/extensions/sdk=$SDK_DIR"
  export GOWORK=off
  go test -modfile="$TEST_DIR/freehand.mod" -race -count=1 -v .

  echo "=== 4. Compile the thin Enhanced entrypoint ==="
  cp "$REPO_ROOT/components/freehand/extensions/freehand-enhanced/go.mod" "$TEST_DIR/enhanced.mod"
  go mod edit -modfile="$TEST_DIR/enhanced.mod" \
    -replace="github.com/MichaelKinsy/PiG/extensions/sdk=$SDK_DIR" \
    -replace="github.com/Pi-in-Go/pig-freehand/components/freehand/extensions/freehand=$EXT_DIR"
  (
    cd "$REPO_ROOT/components/freehand/extensions/freehand-enhanced"
    go test -modfile="$TEST_DIR/enhanced.mod" -race -count=1 -v .
  )

  echo "=== 5. Run end-to-end tests with the system PiG ==="
  PIG_FREEHAND_TEST_PIGLET="$REPO_ROOT/dist/staged/piglets/freehand-minimal/piglet.yaml" \
    PIG_FREEHAND_TEST_ENHANCED_PIGLET="$REPO_ROOT/dist/staged/piglets/freehand-enhanced/piglet.yaml" \
    go test -modfile="$TEST_DIR/freehand.mod" -race -tags=e2e -count=1 -v ./e2e
)

echo "PASS: All pig-freehand end-to-end checks succeeded."
