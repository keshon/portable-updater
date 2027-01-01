#!/usr/bin/env bash
# Run only on a disposable Ubuntu runner, with no release credentials.
set -euo pipefail
api_token=${UPDATER_GITHUB_TOKEN:-}
unset UPDATER_GITHUB_TOKEN
run_updater() {
  UPDATER_GITHUB_TOKEN="$api_token" ./updater "$@"
}
work=$(mktemp -d)
mkdir "$work/portable app" "$work/temp"
export TMPDIR="$work/temp"
CGO_ENABLED=0 go build -trimpath -o "$work/portable app/updater" ./cmd/portable-updater
jq '.keep_previous=true | .rules.preserve=["personal.ini"] | .rules.source.asset_pattern="^llama-b13880-bin-ubuntu-x64[.]tar[.]gz$"' examples/llamacpp-linux.json > "$work/portable app/updater.json"
cd "$work/portable app"
curl --fail --location --retry 3 -o "$work/old.tar.gz" https://github.com/ggml-org/llama.cpp/releases/download/b13879/llama-b13879-bin-ubuntu-x64.tar.gz
echo "fc65eb53c4ce907a7636a3af2634ed09e5f4d273f963fa7ba0a6a5ece566d368  $work/old.tar.gz" | sha256sum --check
mkdir llama
tar -xzf "$work/old.tar.gz" -C llama --strip-components=1
echo unchanged > llama/personal.ini

check_runtime() {
  test -x llama/llama-server
  grep -qx unchanged llama/personal.ini
  test -L llama/libllama.so
  test -z "$(find llama -xtype l -print -quit)"
  echo "Library links: $(find llama -type l | wc -l)"
  LD_LIBRARY_PATH="$PWD/llama" ./llama/llama-server --version 2>&1 | tee "$work/version"
  grep -w "$1" "$work/version"
}

snapshot() {
  find llama -type f -print0 | sort -z | xargs -0 sha256sum
  find llama -printf '%p %m %l\n' | sort
}

check_runtime 13879
snapshot > "$work/before"
run_updater --preview > "$work/preview" || { tail -c 1200 "$work/preview"; exit 1; }
sed -n '/^{/,$p' "$work/preview" > "$work/plan"
jq '{tag:.Release.tag,changes:(.Changes|length),ReviewRequired}' "$work/plan"
token=$(jq -er 'select(.ReviewRequired and .Release.tag=="b13880" and .Release.asset.digest=="sha256:968a0f3ce8e134d4495c13cbe3eedbbbd3f41e5955024181b2bdbf8d9d5cb2f6") | .Token' "$work/plan")
test -n "$token"
snapshot | diff "$work/before" -
run_updater --approve "$token"
jq -e '.installed.tag=="b13880" and .previous!=null and .pending==null' updater.json
check_runtime 13880
run_updater --update | grep 'Already current'
run_updater --rollback
snapshot | diff "$work/before" -
check_runtime 13879
jq -e '.previous==null and .pending==null' updater.json
test "$(ls -A | wc -l)" -eq 3
test -z "$(ls -A "$TMPDIR")"
echo 'Verified preview, update, repeat check, rollback, restored file hashes, modes, links and cleanup.'
