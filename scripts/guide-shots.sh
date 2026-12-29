#!/usr/bin/env bash
# Renders the pictures of docs/user-guide*.md (TestGuideShots) into docs/guide/, and the
# README pictures into docs/screenshots/ (and ../kobrish-mobile/docs/screenshots/, with
# Google Play's in ../kobrish-mobile/docs/store/),
# inside a bwrap sandbox: an invented home folder (/home/demo), computer name
# (laptop) and server folder (/var/www/my-website), so no picture shows the real
# ones. Needs bwrap and a GPU or Mesa for Gio's headless window.
#   scripts/guide-shots.sh [en|ar]
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
command -v bwrap >/dev/null || { echo "needs bwrap"; exit 1; }
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/home/Documents" "$work/home/Downloads" "$work/home/Pictures" "$work/home/Projects/website" "$work/www" "$work/out"
printf 'Shopping list\n' > "$work/home/notes.txt"
printf '127.0.0.1 localhost prod-api.example.com\n' > "$work/hosts"
printf 'Meeting notes\n' > "$work/home/Documents/meeting.md"
head -c 240000 /dev/zero > "$work/home/Downloads/backup-2026.tar.gz"
# The status bar shows the version: the one in VERSION, CHANNEL and BUILD_NUMBER, as in a release.
go test -c -o "$work/ui.test" -ldflags "-X github.com/kobri-sh/kobrish/pkg/version.Version=$(cat VERSION) -X github.com/kobri-sh/kobrish/pkg/version.Build=$(cat BUILD_NUMBER) -X github.com/kobri-sh/kobrish/pkg/version.Channel=$(cat CHANNEL)" ./pkg/ui
dri=(); [ -d /dev/dri ] && dri=(--dev-bind /dev/dri /dev/dri)
bwrap --ro-bind /usr /usr --symlink usr/bin /bin --symlink usr/lib /lib --symlink usr/lib64 /lib64 \
  --ro-bind /etc /etc --ro-bind "$work/hosts" /etc/hosts --ro-bind /sys /sys --proc /proc --dev /dev "${dri[@]}" --tmpfs /tmp \
  --tmpfs /home --bind "$work/home" /home/demo --dir /var --bind "$work/www" /var/www \
  --bind "$work/out" /out --ro-bind "$work/ui.test" /ui.test --chdir /tmp \
  --unshare-pid --unshare-net --unshare-uts --hostname laptop --unshare-ipc \
  --clearenv --setenv HOME /home/demo --setenv PATH /usr/bin:/bin --setenv LANG C.UTF-8 \
  --setenv GUIDE /out --setenv GUIDE_ROOT / --setenv GUIDE_HOST prod-api.example.com --setenv GUIDE_ONLY "${1:-}" \
  /ui.test -test.run '^TestGuideShots$' -test.timeout 10m -test.v 2>&1 | grep -E '^(---|FAIL|ok|PASS|panic)|guide_test|wrote' | grep -v wrote || true
# README pictures go next to the READMEs, at full size.
for lang in en ar; do
  mv "$work/out/$lang-readme-desktop.png" "docs/screenshots/desktop-$lang.png" 2>/dev/null || true
  for s in files terminal; do
    if [ -d ../kobrish-mobile/docs/screenshots ]; then
      mv "$work/out/$lang-readme-mobile-$s.png" "../kobrish-mobile/docs/screenshots/$s-$lang.png" 2>/dev/null || true
    fi
    rm -f "$work/out/$lang-readme-mobile-$s.png"
  done
done
# Google Play's pictures: put into their frames in the mobile repository.
if [ -d ../kobrish-mobile/docs/store ]; then
  python3 ../kobrish-mobile/scripts/store-pictures.py "$work/out"
fi
rm -f "$work/out"/*-store-*.png
mkdir -p docs/guide
n=0
for f in "$work/out"/*.png; do
  [ -e "$f" ] || continue
  # Phones are drawn at twice the size; halve them like the desktop ones.
  case "$f" in *phone*) scale='scale=iw/2:-1' ;; *) scale='scale=iw:-1' ;; esac
  if command -v ffmpeg >/dev/null; then
    ffmpeg -loglevel error -y -i "$f" -vf "$scale" "docs/guide/$(basename "$f")"
  else
    cp "$f" docs/guide/
  fi
  n=$((n+1))
done
echo "docs/guide: $n pictures"
[ "$n" -gt 0 ]
