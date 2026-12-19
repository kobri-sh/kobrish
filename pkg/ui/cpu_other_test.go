//go:build !unix

package ui

import "time"

func cpuTime() time.Duration { return 0 }
