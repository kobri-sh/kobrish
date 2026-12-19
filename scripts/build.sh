#!/usr/bin/env bash
# Builds KobriSH into build/<platform>/v<VERSION>-b<BUILD>/, or .../v<VERSION>-beta-<BUILD>/
# while the CHANNEL file says "beta" (empty it for final builds).
#
#   scripts/build.sh [--no-bump] [--debug] <target>...
#
# Targets: linux windows macos all
#   all = every target this machine can build (macos needs a Mac).
# Android and iOS are built in the kobrish-mobile repository.
#
# VERSION holds the marketing version (e.g. 1.0.0). BUILD_NUMBER is increased
# by one for each run (once per run, shared by all targets) unless --no-bump.
# Both are compiled into the app (Settings > About) and used in file names.
#
# Linux builds a .tar.gz, a .deb and an .rpm (needs nfpm; set
# KOBRISH_DEB_MAINTAINER to "Name <email>" for the packages' Maintainer field).
# Update notices: desktop builds check the releases of kobri-sh/kobrish on
# GitHub. Forks set KOBRISH_REPO=owner/name.
# macOS signing: set KOBRISH_MAC_SIGNKEY (Keychain identity name); optional
# notarization with KOBRISH_NOTARY_ID / KOBRISH_NOTARY_PASS / KOBRISH_NOTARY_TEAM.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

APP=kobrish
MODULE=github.com/kobri-sh/kobrish
APP_NAME="KobriSH"
APP_ID="${KOBRISH_APP_ID:-app.kobrish}"
PKG=./cmd/kobrish
GOGIO="${GOGIO:-$(command -v gogio || echo "$HOME/go/bin/gogio")}"
# gogio runs go build itself: keep this computer's folder names out of the programs.
export GOFLAGS="${GOFLAGS:+$GOFLAGS }-trimpath"
NFPM="${NFPM:-$(command -v nfpm || echo "$HOME/go/bin/nfpm")}"
MAKENSIS="${MAKENSIS:-$(command -v makensis || true)}"
DEB_MAINTAINER="${KOBRISH_DEB_MAINTAINER:-KobriSH <maemf.support@gmail.com>}"

BUMP=1
DEBUG=0
TARGETS=()
for a in "$@"; do
  case "$a" in
    --no-bump) BUMP=0 ;;
    --debug) DEBUG=1 ;;
    -h|--help) sed -n '2,21p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    linux|windows|macos|all) TARGETS+=("$a") ;;
    *) echo "unknown argument: $a" >&2; exit 2 ;;
  esac
done
[ ${#TARGETS[@]} -gt 0 ] || { echo "usage: scripts/build.sh [--no-bump] [--debug] linux|windows|macos|all" >&2; exit 2; }

HOST_OS="$(uname -s)"
if [[ " ${TARGETS[*]} " == *" all "* ]]; then
  TARGETS=(linux windows)
  [ "$HOST_OS" = Darwin ] && TARGETS=(macos windows)
fi

VERSION="$(tr -d ' \n' < VERSION)"
BUILD="$(tr -d ' \n' < BUILD_NUMBER)"
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "VERSION must look like 1.2.3 (got '$VERSION')" >&2; exit 1; }
[[ "$BUILD" =~ ^[0-9]+$ ]] || { echo "BUILD_NUMBER must be an integer (got '$BUILD')" >&2; exit 1; }
if [ "$BUMP" = 1 ]; then
  BUILD=$((BUILD + 1))
  echo "$BUILD" > BUILD_NUMBER
fi
CHANNEL="$(tr -d ' \n' < CHANNEL)"
# Betas and final builds share BUILD_NUMBER, so every build updates the ones before it.
case "$CHANNEL" in
  beta) TAG="v${VERSION}-beta-${BUILD}"; LABEL="${VERSION} Beta-${BUILD}"; PRERELEASE="beta${BUILD}" ;;
  "") TAG="v${VERSION}-b${BUILD}"; LABEL="${VERSION} (build ${BUILD})"; PRERELEASE="" ;;
  *) echo "CHANNEL must be beta or empty (got '$CHANNEL')" >&2; exit 1 ;;
esac
DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

LDFLAGS="-X ${MODULE}/pkg/version.Version=${VERSION} -X ${MODULE}/pkg/version.Build=${BUILD} -X ${MODULE}/pkg/version.Channel=${CHANNEL} -X ${MODULE}/pkg/version.Date=${DATE}"
# Repository whose releases the desktop app checks for updates ("owner/name").
KOBRISH_REPO="${KOBRISH_REPO:-kobri-sh/kobrish}"
LDFLAGS="${LDFLAGS} -X ${MODULE}/pkg/version.Repo=${KOBRISH_REPO}"
[ "$DEBUG" = 1 ] || LDFLAGS="-s -w ${LDFLAGS}"

echo "==> ${APP_NAME} ${LABEL} — targets: ${TARGETS[*]}"

outdir() { local d="build/$1/${TAG}"; mkdir -p "$d"; ln -sfn "${TAG}" "build/$1/latest"; echo "$d"; }

need_gogio() {
  [ -x "$GOGIO" ] || { echo "gogio not found; install with: go install gioui.org/cmd/gogio@latest" >&2; exit 1; }
}

sha256sums() { if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }
sha256() { sha256sums "$1" | cut -d' ' -f1; }

checksum() { # dir
  # Plain shell: macOS' find has no -printf.
  (cd "$1" && rm -f SHA256SUMS && for f in *; do
    if [ -f "$f" ] && [ "$f" != BUILDINFO.txt ]; then sha256sums "$f"; fi
  done > .sums && mv .sums SHA256SUMS)
}

buildinfo() { # dir platform
  cat > "$1/BUILDINFO.txt" <<EOF
app:       ${APP_NAME}
platform:  $2
version:   ${VERSION}
build:     ${BUILD}
channel:   ${CHANNEL:-final}
date:      ${DATE}
go:        $(go env GOVERSION)
host:      $(uname -sm)
EOF
  checksum "$1"
  echo "    -> $1"
  sed 's/^/       /' "$1/SHA256SUMS"
}

build_linux() {
  local arch d name
  arch="$(go env GOARCH)"
  d="$(outdir linux)"
  name="${APP}-${TAG}-linux-${arch}"
  echo "--> linux/${arch}"
  local stage; stage="$(mktemp -d)"
  mkdir -p "$stage/$name"
  CGO_ENABLED=1 go build -trimpath -buildmode=pie -ldflags "$LDFLAGS" -o "$stage/$name/$APP" "$PKG"
  go run ./tools/appicon -o "$stage/$name/${APP}.png" -size 256
  cat > "$stage/$name/${APP}.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=${APP_NAME}
Comment=SSH, SFTP and terminal client
Comment[ar]=عميل SSH وSFTP وطرفية
Exec=${APP}
Icon=${APP}
Categories=Network;RemoteAccess;FileTransfer;
Terminal=false
EOF
  cat > "$stage/$name/INSTALL.txt" <<EOF
${APP_NAME} ${LABEL} for Linux ${arch}

Install for the current user (no root needed; run it again to update):
  ./install.sh
Remove it with ./install.sh --uninstall (your data in ~/.config/${APP} stays).
Or just run ./${APP} without installing.

Needs: libwayland-client or libX11/libxkbcommon-x11, libEGL/libvulkan (present on
standard desktop installs).
EOF
  cp LICENSE NOTICE "$stage/$name/"
  cp THIRD-PARTY-LICENSES.txt "$stage/$name/"
  install -m755 packaging/linux/install.sh "$stage/$name/install.sh"
  tar -C "$stage" -czf "$d/${name}.tar.gz" "$name"
  cp "$stage/$name/$APP" "$d/${name}"
  build_packages "$stage/$name" "$d" "$arch"
  rm -rf "$stage"
  buildinfo "$d" "linux/${arch} (.tar.gz, .deb, .rpm)"
}

# build_packages <staged files> <out dir> <go arch>: .deb and .rpm with nfpm
# (config in packaging/linux/nfpm.yaml). Both install /usr/bin/kobrish, a
# menu entry and icons. Package version is VERSION-BUILD (1.0.0-3,
# or 1.0.0~beta1-1 for a beta, which sorts before 1.0.0), so each build upgrades the previous one with apt/dnf.
build_packages() {
  local src="$1" d="$2" arch="$3" px
  [ -x "$NFPM" ] || { echo "    (skipping .deb/.rpm: install nfpm with: go install github.com/goreleaser/nfpm/v2/cmd/nfpm@latest)"; return; }
  for px in 48 64 128 256 512; do
    mkdir -p "$src/icons/$px"
    go run ./tools/appicon -o "$src/icons/$px/${APP}.png" -size "$px"
  done
  cat > "$src/copyright" <<EOF
Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/
Upstream-Name: ${APP_NAME}

Files: *
Copyright: 2026 The ${APP_NAME} Authors
License: Apache-2.0
 On Debian systems, the full text of the Apache License 2.0 can be found in
 /usr/share/common-licenses/Apache-2.0.

Bundled Go libraries (statically linked) and fonts keep their own licenses: Gio
(MIT or Unlicense), golang.org/x/crypto (BSD-3-Clause), github.com/pkg/sftp
(BSD-2-Clause), charm.land/cvt (Apache-2.0, modified), Noto fonts (SIL Open Font
License 1.1) and others. The full texts are in
/usr/share/doc/${APP}/THIRD-PARTY-LICENSES.txt.
EOF
  cp THIRD-PARTY-LICENSES.txt NOTICE "$src/"
  printf '%s (%s) stable; urgency=medium\n\n  * Build %s.\n\n -- %s  %s\n' \
    "$APP" "${VERSION}${PRERELEASE:+~$PRERELEASE}-${BUILD}" "$BUILD" "$DEB_MAINTAINER" "$(date -uR)" | gzip -9n > "$src/changelog.Debian.gz"
  chmod 644 "$src"/*.desktop "$src/copyright" "$src/THIRD-PARTY-LICENSES.txt" "$src/NOTICE" "$src/changelog.Debian.gz" "$src"/icons/*/*.png
  for fmt in deb rpm; do
    echo "--> linux .${fmt}"
    (cd "$src" && KOBRISH_ARCH="$arch" KOBRISH_VERSION="$VERSION" KOBRISH_BUILD="$BUILD" KOBRISH_PRERELEASE="$PRERELEASE" KOBRISH_MAINTAINER="$DEB_MAINTAINER" \
      "$NFPM" package -f "$ROOT/packaging/linux/nfpm.yaml" -p "$fmt" -t "$ROOT/$d/" >/dev/null)
  done
  # GitHub changes "~" in file names, so the files spell a beta like the others.
  for px in "$d"/*~beta*; do
    [ -e "$px" ] && mv "$px" "${px/\~beta${BUILD}-${BUILD}/-beta-${BUILD}}"
  done
  return 0
}

build_windows() {
  need_gogio
  local d; d="$(outdir windows)"
  for arch in amd64 arm64; do
    echo "--> windows/${arch}"
    # gogio writes icon/manifest resources (.syso) into the package folder and
    # leaves them behind; stale ones break the next architecture's link.
    rm -f cmd/kobrish/*.syso
    "$GOGIO" -target windows -arch "$arch" -appid "$APP_ID" -name "$APP_NAME" -ldflags "$LDFLAGS" \
      -o "$d/${APP}-${TAG}-windows-${arch}.exe" "$PKG"
    rm -f cmd/kobrish/*.syso
  done
  windows_installer "$d"
  windows_manifests "$d"
  buildinfo "$d" "windows/amd64,arm64"
}

# windows_installer <dir>: KobriSH-Setup .exe (NSIS, packaging/windows/installer.nsi)
# holding both architectures. Skipped when makensis is missing (apt install nsis, or
# MAKENSIS=/path/makensis with NSISDIR set for an unpacked copy).
windows_installer() {
  local d="$1"
  if [ -z "$MAKENSIS" ] || [ ! -x "$MAKENSIS" ]; then
    echo "    (skipping Windows installer: makensis not found)"; return
  fi
  echo "--> windows installer"
  cp packaging/windows/kobrish.ico "$d/"
  cp LICENSE "$d/LICENSE.txt"; cp NOTICE "$d/NOTICE.txt"; cp THIRD-PARTY-LICENSES.txt "$d/"
  "$MAKENSIS" -V2 \
    -DVERSION="$VERSION" -DBUILD="$BUILD" -DLABEL="$LABEL" -DSRCDIR="$(cd "$d" && pwd)" \
    -DEXE_X64="${APP}-${TAG}-windows-amd64.exe" -DEXE_ARM64="${APP}-${TAG}-windows-arm64.exe" \
    -DOUTFILE="$(cd "$d" && pwd)/${APP}-${TAG}-windows-setup.exe" \
    packaging/windows/installer.nsi
  rm -f "$d/kobrish.ico" "$d/LICENSE.txt" "$d/NOTICE.txt" "$d/THIRD-PARTY-LICENSES.txt"
}

# release_url <file>: where a file is downloaded from once the release is
# published (GitHub release asset of tag TAG).
release_url() { echo "https://github.com/${KOBRISH_REPO}/releases/download/${TAG}/$1"; }

# windows_manifests <dir>: winget and Scoop manifests for this build, in
# <dir>/winget and <dir>/scoop. Both install the plain .exe; submit them as
# described in packaging/README.md. Needs KOBRISH_REPO for the download URLs.
windows_manifests() {
  local d="$1" x64 arm
  [ -n "${KOBRISH_REPO:-}" ] || { echo "    (skipping winget/Scoop manifests: set KOBRISH_REPO=owner/name)"; return; }
  x64="${APP}-${TAG}-windows-amd64.exe"; arm="${APP}-${TAG}-windows-arm64.exe"
  local id="KobriSH.KobriSH" wv="${VERSION}.${BUILD}" w="$d/winget"
  mkdir -p "$w" "$d/scoop"
  cat > "$w/${id}.yaml" <<EOF
PackageIdentifier: ${id}
PackageVersion: ${wv}
DefaultLocale: en-US
ManifestType: version
ManifestVersion: 1.6.0
EOF
  cat > "$w/${id}.installer.yaml" <<EOF
PackageIdentifier: ${id}
PackageVersion: ${wv}
InstallerType: portable
Commands:
  - kobrish
Installers:
  - Architecture: x64
    InstallerUrl: $(release_url "$x64")
    InstallerSha256: $(sha256 "$d/$x64" | tr a-f A-F)
  - Architecture: arm64
    InstallerUrl: $(release_url "$arm")
    InstallerSha256: $(sha256 "$d/$arm" | tr a-f A-F)
ManifestType: installer
ManifestVersion: 1.6.0
EOF
  cat > "$w/${id}.locale.en-US.yaml" <<EOF
PackageIdentifier: ${id}
PackageVersion: ${wv}
PackageLocale: en-US
Publisher: KobriSH
PackageName: ${APP_NAME}
Moniker: ${APP}
License: Apache-2.0
LicenseUrl: https://www.apache.org/licenses/LICENSE-2.0
ShortDescription: SSH, SFTP and terminal client with a file-manager interface.
PackageUrl: https://github.com/${KOBRISH_REPO}
ReleaseNotesUrl: https://github.com/${KOBRISH_REPO}/releases/tag/${TAG}
ManifestType: defaultLocale
ManifestVersion: 1.6.0
EOF
  cat > "$d/scoop/${APP}.json" <<EOF
{
  "version": "${wv}",
  "description": "SSH, SFTP and terminal client with a file-manager interface.",
  "homepage": "https://github.com/${KOBRISH_REPO}",
  "license": "Apache-2.0",
  "architecture": {
    "64bit": { "url": "$(release_url "$x64")#/${APP}.exe", "hash": "$(sha256 "$d/$x64")" },
    "arm64": { "url": "$(release_url "$arm")#/${APP}.exe", "hash": "$(sha256 "$d/$arm")" }
  },
  "bin": "${APP}.exe",
  "shortcuts": [["${APP}.exe", "${APP_NAME}"]]
}
EOF
}

# macOS comes with bash 3.2, where "${a[@]}" of an empty array is an error under set -u.
build_macos() {
  [ "$HOST_OS" = Darwin ] || { echo "--> macos: skipped (needs macOS with Xcode; run this script on a Mac)"; return; }
  need_gogio
  local d tmp arch app; d="$(outdir macos)"; tmp="$(mktemp -d)"
  app="$d/${APP_NAME}.app"
  # Given two architectures gogio makes two apps, so they are joined here.
  for arch in amd64 arm64; do
    echo "--> macos/${arch}"
    mkdir "$tmp/$arch"
    "$GOGIO" -target macos -arch "$arch" -appid "$APP_ID" -name "$APP_NAME" -version "${VERSION}.${BUILD}" \
      -ldflags "$LDFLAGS" -o "$tmp/$arch/${APP_NAME}.app" "$PKG"
  done
  echo "--> macos (universal app)"
  rm -rf "${app:?}"
  ditto "$tmp/arm64/${APP_NAME}.app" "$app"
  lipo -create -output "$app/Contents/MacOS/${APP_NAME}" \
    "$tmp/amd64/${APP_NAME}.app/Contents/MacOS/${APP_NAME}" "$tmp/arm64/${APP_NAME}.app/Contents/MacOS/${APP_NAME}"
  if [ -n "${KOBRISH_MAC_SIGNKEY:-}" ]; then
    codesign --force --options runtime --timestamp --sign "$KOBRISH_MAC_SIGNKEY" "$app"
  else
    codesign --force --sign - "$app"   # no identity; without it Apple silicon calls the app damaged
  fi
  codesign --verify --strict "$app"
  lipo "$app/Contents/MacOS/${APP_NAME}" -verify_arch x86_64 arm64

  echo "--> macos .dmg"
  local dmg="${APP}-${TAG}-macos.dmg" stage="$tmp/stage"
  mkdir "$stage"
  ditto "$app" "$stage/${APP_NAME}.app"
  ln -s /Applications "$stage/Applications"   # drag-to-install target
  cp LICENSE NOTICE THIRD-PARTY-LICENSES.txt "$stage/"
  hdiutil create -volname "${APP_NAME}" -srcfolder "$stage" -ov -format UDZO "$d/$dmg" >/dev/null
  if [ -n "${KOBRISH_MAC_SIGNKEY:-}" ]; then
    codesign --sign "$KOBRISH_MAC_SIGNKEY" "$d/$dmg"
    if [ -n "${KOBRISH_NOTARY_ID:-}" ]; then
      xcrun notarytool submit "$d/$dmg" --wait --apple-id "$KOBRISH_NOTARY_ID" \
        --password "${KOBRISH_NOTARY_PASS:-}" --team-id "${KOBRISH_NOTARY_TEAM:-}"
      xcrun stapler staple "$d/$dmg"
      xcrun stapler staple "$app"
    fi
  fi
  (cd "$d" && ditto -c -k --keepParent "${APP_NAME}.app" "${APP}-${TAG}-macos-universal.zip")
  rm -rf "${tmp:?}"
  if [ -n "${KOBRISH_REPO:-}" ]; then
    # Homebrew cask for a tap repository (see packaging/README.md).
    cat > "$d/${APP}.rb" <<EOF
cask "${APP}" do
  version "${TAG#v}"
  sha256 "$(sha256 "$d/$dmg")"

  url "$(release_url "$dmg")"
  name "${APP_NAME}"
  desc "SSH, SFTP and terminal client with a file-manager interface"
  homepage "https://github.com/${KOBRISH_REPO}"

  app "${APP_NAME}.app"

  zap trash: "~/Library/Application Support/${APP}"
end
EOF
  else
    echo "    (skipping Homebrew cask: set KOBRISH_REPO=owner/name)"
  fi
  buildinfo "$d" "macos/universal (.dmg, .zip)"
}

for t in "${TARGETS[@]}"; do
  "build_$t"
done
echo "==> done: ${TAG}"
