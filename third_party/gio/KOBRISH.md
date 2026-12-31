# Patched gioui.org v0.10.3

A copy of gioui.org v0.10.3 (MIT / Unlicense, see LICENSE) without its tests, used through a `replace` in
`go.mod`. Changes, marked `kobrish` in the code:

- `app/internal/ibus/ibus.go`: text committed by IBus is always delivered. Before, every other letter typed
  with an Arabic layout was lost on X11.
- `app/internal/xkb/xkb_unix.go`: Ctrl/Alt/Super shortcuts work while a non-Latin layout is active
  (X11 and Wayland).
- `app/os_android.go`: the Tab key of a hardware keyboard is a key (it moves the focus) instead of a typed
  tab character.
- `app/window.go`, `io/input/router.go` (`WantsKey`, `focusMove`, with tests): Tab pressed before the previous letter was
  drawn moves the focus too. Before, it was dropped, and the next word went into the same field.
- `io/input/key.go` (`MoveFocus`), `io/input/router.go` (`Frame`), with tests: such a waiting Tab is dropped when what had
  the focus is gone or not drawn yet. Before, the app closed.
- `app/os_x11.go`: one wheel step scrolls 100 px, as on Wayland and Windows, instead of 20.
- `app/os_android.go`, `app/GioView.java`: hardware keyboards on Android report Ctrl/Alt/Shift, Ctrl and Alt
  combinations, Esc, Home, End, Page Up/Down and F1-F12. Before, Ctrl+C did nothing and Esc went back.
- `app/os_android.go` (`onCreateView`): the app survives Android making its activity again (dark mode or font size
  changed, for example). Before, the main thread hung and the screen stayed black.
- `app/os_android.go` (`onConfigurationChanged`): sends a `ConfigEvent`, so the app can look at dark mode again.
- `app/os_android.go` (`onFocusChange`): the `ConfigEvent` is delivered at once. Before, the app learned that it was in
  front again (after a permission dialog, for example) only with the next touch.
- `app/os_android.go` (`windowOf`, `callVoidMethod`): calls from the keyboard after Android destroyed the activity, and calls
  to a view that is gone, do nothing. Before, the app closed (leaving it while the keyboard was open was enough).
- `text/gotext.go` (`Shape`): a glyph's horizontal offset is added, not subtracted. Before, Arabic letters such as
  ر before ع were drawn too far left, with a gap inside the word.
- `text/gotext.go` (`replaceTabs`, `tabStops`): a tab is a space up to the next tab stop (4 columns). Before, it was drawn as
  a box.
- `app/os_x11.go` (`updateMode`), `app/os_wayland.go` (`gio_onToplevelConfigure`): `Config.Mode` says `Maximized` also when the
  user maximized the window. Before, only what the app had asked for was known.
- `app/title.go`, `app/title_x11.go` (with a test), `app/os_x11.go`, `app/os_wayland.go`: `app.Decorated(false)` works on X11, and on
  Wayland where the system would draw a title bar (KDE). The app's `ActionMove` area moves the window, two clicks there maximize
  it, and on X11 the edges resize it. A window that was minimized can be maximized again.
- `app/fit.go` (with a test), `app/os_windows.go` (`Configure`): on Windows a new window fits on the screen. Before, one of 1280×820 dp
  ended below the edge of a laptop's screen (1920×1080 at 150%).
- `widget/editor.go` (`Version`, `VisibleRows`, `ScrollView`, `ScrollBy`): for the line numbers, the search and the scroll bar of the built-in editor.

To update Gio: copy the new version here, reapply these changes and drop the ones fixed upstream.
