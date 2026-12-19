//go:build !windows && (!unix || solaris || illumos || aix)

package store

import "os"

func tryLock(*os.File) error { return nil }

func replaceFile(tmp, path string) error { return os.Rename(tmp, path) }
