#!/usr/bin/env bash
set -uo pipefail
ROOT="$(git rev-parse --show-toplevel 2>/dev/null)" || ROOT="$(cd "$(dirname "$0")" && pwd -P)"
cd "$ROOT" || exit 1
LOG="$(mktemp -d)"
trap 'rm -rf "$LOG"' EXIT

step() {
  local name=$1; shift
  if "$@" >"$LOG/$name.log" 2>&1; then
    echo "ok   $name"
  else
    echo "FAIL $name"
    tail -n 40 "$LOG/$name.log"
    exit 1
  fi
}


fmt_check() {
  local out
  out="$(git ls-files -z -co --exclude-standard '*.go' | xargs -0 -r gofmt -l 2>&1)"
  [ -z "$out" ] || { echo "$out"; return 1; }
}

step build go build ./...
step vet go vet ./...
step gofmt fmt_check
