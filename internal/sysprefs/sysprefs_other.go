//go:build !linux && !windows

package sysprefs

import (
	"os/exec"
	"runtime"
	"strings"
)

func Dark() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	// The value only exists while the dark appearance is on.
	out, err := exec.Command("/usr/bin/defaults", "read", "-g", "AppleInterfaceStyle").Output()
	return err == nil && strings.TrimSpace(string(out)) == "Dark"
}

func WatchDark(func()) {}

func Languages() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	out, err := exec.Command("/usr/bin/defaults", "read", "-g", "AppleLanguages").Output()
	if err != nil {
		return ""
	}
	return plistTags(string(out))
}
