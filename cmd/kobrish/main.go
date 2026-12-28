// Command kobrish is the desktop app: an SSH client with an SFTP file
// manager and terminal, built with Gio. The Android and iOS apps live in the
// kobrish-mobile repository and share everything under pkg/.
package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"gioui.org/app"
	"gioui.org/unit"

	"github.com/kobri-sh/kobrish/internal/explorer"
	"github.com/kobri-sh/kobrish/internal/sysprefs"
	"github.com/kobri-sh/kobrish/pkg/ui"
	"github.com/kobri-sh/kobrish/pkg/window"
)

func main() {
	go func() {
		w := new(app.Window)
		w.Option(
			app.Title("KobriSH"),
			app.MinSize(unit.Dp(360), unit.Dp(560)),
		)
		if err := run(w); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	app.Main()
}

func run(w *app.Window) error {
	ex := explorer.NewExplorer(w)
	plat := ui.Platform{
		ChooseFiles:    func() ([]io.ReadCloser, error) { return ex.ChooseFiles() },
		ChooseFolder:   ex.ChooseFolder,
		CreateFile:     ex.CreateFile,
		SystemLanguage: sysprefs.Languages,
		SystemDark:     sysprefs.Dark,
		WatchDark:      sysprefs.WatchDark,
		OwnTitle:       runtime.GOOS != "darwin", // there the buttons would be missing
	}
	if home, err := os.UserHomeDir(); err == nil {
		plat.SSHDir = filepath.Join(home, ".ssh")
	}
	setupDesktop(&plat)
	return window.Run(w, plat, ex.ListenEvents)
}
