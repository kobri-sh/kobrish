package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/kobri-sh/kobrish/pkg/ui"
	"github.com/kobri-sh/kobrish/pkg/update"
	"github.com/kobri-sh/kobrish/pkg/version"
)

// setupDesktop lets the app open files and web pages in other programs, and
// turns on update notices for release builds once the release repository is
// set (see version.Repo).
func setupDesktop(plat *ui.Platform) {
	plat.OpenURL = openURL
	plat.OpenFile = openFile
	if dir, err := os.UserCacheDir(); err == nil {
		root := filepath.Join(dir, "kobrish")
		removeStale(root)
		plat.CacheDir = filepath.Join(root, strconv.Itoa(os.Getpid())) // one per window
	}
	if b, _ := strconv.Atoi(version.Build); b <= 0 || !version.RepoSet() {
		return // dev build, or no repository yet
	}
	plat.UpdateURL = update.LatestURL(version.Repo)
}

// openURL opens an http(s) page in the default browser.
func openURL(u string) error {
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return errors.New("not a web address")
	}
	return openWith(u)
}

// openFile opens a file in the default app for its type.
func openFile(path string) error {
	p, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := os.Stat(p); err != nil {
		return err
	}
	return openWith(p)
}

// openWith hands an absolute path or a web address to the system.
func openWith(u string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	case "darwin":
		cmd = exec.Command("open", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // reap it
	return nil
}

// removeStale deletes the folders of temporary file copies left by windows
// that crashed. Each is named after its process.
func removeStale(root string) {
	dirs, _ := os.ReadDir(root)
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		p, err := os.FindProcess(pid) // fails on Windows when it isn't running
		if err == nil && runtime.GOOS != "windows" {
			if err = p.Signal(syscall.Signal(0)); errors.Is(err, os.ErrPermission) {
				err = nil // someone else's process: leave it
			}
		}
		if err != nil {
			os.RemoveAll(filepath.Join(root, d.Name()))
		}
	}
}
