# Vendored gioui.org/x/explorer (v0.10.3), desktop part

Copied from gioui.org/x v0.10.3 (MIT / Unlicense, see LICENSE). The Android and iOS parts are in the
kobrish-mobile repository (`internal/explorer`); the shared files (`explorer.go`, `multi.go`,
`file_darwin.*`) are copies, so change them in both.

Multi-file picking (`ChooseFiles`) added on macOS, where upstream only had Linux and Windows:
`importFiles` in `explorer_macos.m` (NSOpenPanel with `allowsMultipleSelection`) calls
`importMultiCallback` per file, then with `done=1`; `multi.go` gathers the results. Untested here
(needs a Mac with Xcode).
