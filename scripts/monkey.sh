#!/usr/bin/env bash
# Runs TestMonkey (random clicks, keys, sizes and drops) in a sandbox with an
# empty home folder, no network and the race detector.
#
#   scripts/monkey.sh [seconds] [seed] [mobile]     # needs bubblewrap (bwrap)
set -euo pipefail
cd "$(dirname "$0")/.."

SECONDS_="${1:-60}"
SEED="${2:-$RANDOM}"
BIN="$(mktemp -d)"
trap 'rm -rf "$BIN"' EXIT
go test -race -c -o "$BIN/ui.test" ./pkg/ui

bwrap --ro-bind /usr /usr --symlink usr/bin /bin --symlink usr/lib /lib --symlink usr/lib64 /lib64 \
  --symlink usr/sbin /sbin --ro-bind /etc /etc --proc /proc --dev /dev --tmpfs /tmp --tmpfs /run --tmpfs /var \
  --tmpfs /home --dir /home/demo --ro-bind "$BIN/ui.test" /ui.test --unshare-all --die-with-parent --clearenv \
  --setenv HOME /home/demo --setenv USER demo --setenv PATH /usr/bin:/bin --setenv LANG C.UTF-8 \
  --setenv MONKEY "$SECONDS_" --setenv MONKEY_SEED "$SEED" ${3:+--setenv MONKEY_MOBILE 1} --chdir /tmp \
  /ui.test -test.run TestMonkey -test.v
