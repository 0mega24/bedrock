# Fixture tests for a tool on bedrock (no cluster, no provider download).
#
#   bedrock-fixtures LIB FIXTURES GOLDEN
#
# LIB is a Nix expression of the tool's lib (the attribute set that mkTool returns). Run it from
# the tool's repo. Each FIXTURES/bad/*.nix must fail with the text on its "# expect:" line; each
# FIXTURES/good/*.nix must plan to exactly GOLDEN/<name>.json (UPDATE=1 rewrites the golden files);
# each golden file must pass `tofu validate` with the tofu on PATH.
[[ $# == 3 ]] || { echo "usage: bedrock-fixtures LIB FIXTURES GOLDEN" >&2; exit 64; }
lib=$1 fixtures=$2 golden_dir=$3
fails=0
diff_file=$(mktemp)
trap 'rm -f "$diff_file"' EXIT

plan_fixture() {
  nix eval --json --impure --expr "($lib).plan [ $(realpath "$1") ]" 2>&1
}

for f in "$fixtures"/bad/*.nix; do
  want=$(sed -n '1s/^# expect: //p' "$f")
  [[ -n $want ]] || { echo "FAIL $f: no '# expect:' line"; fails=$((fails + 1)); continue; }
  got=$(plan_fixture "$f" || true)
  if grep -qF -- "$want" <<<"$got"; then
    echo "ok   $f"
  else
    echo "FAIL $f: want '$want', got:"; sed 's/^/     /' <<<"$got" | tail -5; fails=$((fails + 1))
  fi
done

for f in "$fixtures"/good/*.nix; do
  golden=$golden_dir/$(basename "$f" .nix).json
  if ! got=$(plan_fixture "$f"); then
    echo "FAIL $f: evaluation failed:"; sed 's/^/     /' <<<"$got" | tail -5; fails=$((fails + 1)); continue
  fi
  got=$(jq -S . <<<"$got")
  if [[ ${UPDATE:-0} == 1 ]]; then
    printf '%s\n' "$got" >"$golden"; echo "upd  $golden"
  elif diff -u "$golden" <(printf '%s\n' "$got") >"$diff_file" 2>&1; then
    echo "ok   $f"
  else
    echo "FAIL $f: differs from $golden:"; sed 's/^/     /' "$diff_file" | head -40; fails=$((fails + 1))
  fi
done

# The golden files must also be valid for the real provider schema.
if command -v tofu >/dev/null; then
  work=$(mktemp -d)
  for golden in "$golden_dir"/*.json; do
    cp "$golden" "$work/main.tf.json"
    if tofu -chdir="$work" init -input=false >/dev/null && tofu -chdir="$work" validate -no-color >"$work/out" 2>&1; then
      echo "ok   $golden (tofu validate)"
    else
      echo "FAIL $golden: tofu validate:"; sed 's/^/     /' "$work/out" | head -20; fails=$((fails + 1))
    fi
  done
  rm -rf "$work"
else
  echo "skip tofu validate: no tofu (run in nix develop)"
fi

[[ $fails == 0 ]] || { echo "$fails failed"; exit 1; }
