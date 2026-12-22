package store

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestDeriveGivesMemoryBack checks that the 64 MiB Argon2id works in goes
// back to the system once the key is derived, instead of staying with the
// app for as long as it runs. It looks at what the system counts (VmRSS):
// Go's own statistics call memory released even when the system still
// counts it, as with MADV_FREE, which Go uses on Android unless told not to.
func TestDeriveGivesMemoryBack(t *testing.T) {
	before := rss(t)
	p, err := newParams()
	if err != nil {
		t.Fatal(err)
	}
	p.derive("correct horse battery")
	if grew := rss(t) - before; grew > 24<<20 {
		t.Fatalf("the app keeps %d MiB more after deriving the key", grew>>20)
	}
}

func rss(t *testing.T) int64 {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		t.Skip("no /proc on this system")
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "VmRSS:" {
			kb, _ := strconv.ParseInt(f[1], 10, 64)
			return kb << 10
		}
	}
	t.Skip("no VmRSS")
	return 0
}
