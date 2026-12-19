#!/bin/sh
# Installs KobriSH for the current user (no root needed), from the folder this
# script is in. Run it again to update; ./install.sh --uninstall removes the
# app. Your servers, keys and settings (~/.config/kobrish) are never touched.
set -eu

app=kobrish
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
data=${XDG_DATA_HOME:-$HOME/.local/share}
bin=$HOME/.local/bin
icon=$data/icons/hicolor/256x256/apps/$app.png
desktop=$data/applications/$app.desktop

refresh() {
	command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database -q "$data/applications" 2>/dev/null || true
	command -v gtk-update-icon-cache >/dev/null 2>&1 && gtk-update-icon-cache -q -t "$data/icons/hicolor" 2>/dev/null || true
}

if [ "${1:-}" = "--uninstall" ]; then
	rm -f "$bin/$app" "$icon" "$desktop"
	refresh
	echo "KobriSH was removed. Your data is still in ~/.config/$app; delete that folder to remove it too."
	exit 0
fi
if [ $# -gt 0 ]; then
	echo "usage: $0 [--uninstall]" >&2
	exit 2
fi

for f in "$app" "$app.png" "$app.desktop"; do
	if [ ! -f "$here/$f" ]; then
		echo "$f is missing: run this script from the unpacked KobriSH folder." >&2
		exit 1
	fi
done

install -Dm755 "$here/$app" "$bin/$app"
install -Dm644 "$here/$app.png" "$icon"
mkdir -p "$(dirname "$desktop")"
# The full path, so the menu entry works even when ~/.local/bin isn't in PATH.
sed "s|^Exec=.*|Exec=$bin/$app|" "$here/$app.desktop" > "$desktop.tmp"
chmod 644 "$desktop.tmp"
mv "$desktop.tmp" "$desktop"
refresh

echo "KobriSH is installed. Open it from your applications menu, or run $bin/$app"
case ":$PATH:" in
*":$bin:"*) ;;
*) echo "(To start it by typing \"$app\", add $bin to your PATH.)" ;;
esac
