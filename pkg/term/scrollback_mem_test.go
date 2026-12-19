package term

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"charm.land/cvt"
)

func TestScrollbackMemory(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	for _, rows := range []int{1000, 5000} {
		var a, b runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&a)
		e := cvt.NewSafeEmulator(100, 40)
		shrinkParser(e.Emulator, smallParserData)
		e.SetScrollbackSize(rows)
		line := strings.Repeat("x", 99)
		for i := 0; i < rows+100; i++ {
			fmt.Fprintf(e, "%04d %s\r\n", i, line[:90])
		}
		runtime.GC()
		runtime.ReadMemStats(&b)
		t.Logf("scrollback %d full lines of 100 cols: %.1f MiB", rows, float64(b.HeapAlloc-a.HeapAlloc)/(1<<20))
		runtime.KeepAlive(e)
	}
}
