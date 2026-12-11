#!/usr/bin/env bash
# Fast tests (no cluster): the fixtures of the demo tool through bedrock's own harness, and a smoke
# test of the package mkPackage makes. UPDATE=1 rewrites the golden files.
set -euo pipefail
cd "$(dirname "$0")/.."
fails=0

nix run .#fixtures -- \
  '(import ./tests/demo.nix { lib = (builtins.getFlake (toString ./.)).inputs.nixpkgs.lib; })' \
  tests/fixtures tests/golden || fails=$((fails + 1))

# The wrapper sets the tool's name and its token variable, and puts tofu on PATH.
demo=$(nix build --no-link --print-out-paths .#demo)/bin/demo
got=$(env -u DEMO_TOKEN "$demo" apply 2>&1 || true)
if grep -qF 'demo: DEMO_TOKEN not set' <<<"$got"; then
  echo "ok   .#demo wrapper"
else
  echo "FAIL .#demo wrapper: want 'demo: DEMO_TOKEN not set', got: $got"; fails=$((fails + 1))
fi
got=$(DEMO_TOKEN=x PATH=/nonexistent "$demo" plan 2>&1 || true)
if grep -qF 'demo: plan needs the nix build arguments' <<<"$got"; then
  echo "ok   .#demo runs with no PATH"
else
  echo "FAIL .#demo run: got: $got"; fails=$((fails + 1))
fi

[[ $fails == 0 ]] || { echo "$fails failed"; exit 1; }
