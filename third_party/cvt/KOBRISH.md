# Patched charm.land/cvt v1.0.0

A copy of charm.land/cvt v1.0.0 (Apache 2.0, see LICENSE and NOTICE), used through a `replace` in `go.mod`.
Changes, marked `kobrish` in the code:

- `wrapped.go` (new), `utf8.go`, `screen.go` (`DeleteCell`): a row whose line goes on in the next one is marked, so
  `pkg/term/resize.go` can wrap long lines again when the width changes.
- `scrollback.go`: the history doesn't allocate room for 1000 lines ahead (about 24 KiB for each screen).
- `pack.go` (new), `safe_emulator.go`, fields in `screen.go` and `emulator.go`: a terminal that isn't being used can drop
  the empty cells of its screen (about 200 KiB at 80×24, 1 MiB in a large window).
- `SafeEmulator.ReadRow` (`pack.go`): copies a line into the caller's buffer, so drawing doesn't allocate every cell.
- `Emulator.Reopen` (`emulator.go`): a terminal goes on with a new shell after its connection was lost.
- `SafeEmulator.WriteString` (`safe_emulator.go`): takes the lock; the one inherited from `Emulator` didn't.
- `SafeEmulator.Locked` (`safe_emulator.go`): reads several rows in one go.
- `Emulator.colors` (`emulator.go`): the table of 256 changed colours is made when a program changes one.

To update cvt: copy the new version here and reapply these changes.
