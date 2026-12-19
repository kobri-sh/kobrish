package stats

import (
	"math"
	"strings"
	"testing"
	"time"
)

const sample1 = `@@load
0.42 0.30 0.25 1/123 4567
@@uptime
1569600.55 3000000.00
@@stat
cpu  1000 0 1000 8000 0 0 0 0 0 0
@@mem
MemTotal:        4000000 kB
MemAvailable:    1900000 kB
@@df
/dev/sda1 83886080 44564480 39321600 54% /
@@net
Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 999999 0 0 0 0 0 0 0 999999 0 0 0 0 0 0 0
  eth0: 1000000 10 0 0 0 0 0 0 500000 5 0 0 0 0 0 0
@@os
Ubuntu 22.04.4 LTS
@@kernel
Linux 5.15.0-91-generic
@@end
`

func TestParseAndCompute(t *testing.T) {
	t0 := time.Unix(1000, 0)
	s1 := Parse(sample1, t0)
	if !s1.HasLoad || s1.Load1 != 0.42 {
		t.Fatalf("load %+v", s1)
	}
	if s1.Uptime.Hours() < 435 || s1.Uptime.Hours() > 437 {
		t.Fatalf("uptime %v", s1.Uptime)
	}
	if s1.MemTotal != 4000000*1024 || s1.MemAvail != 1900000*1024 {
		t.Fatalf("mem %+v", s1)
	}
	if s1.DiskUsed != 44564480*1024 || s1.DiskTotal != (44564480+39321600)*1024 {
		t.Fatalf("disk %+v", s1)
	}
	if s1.NetRx != 1000000 || s1.NetTx != 500000 {
		t.Fatalf("net excludes lo: %+v", s1)
	}
	if s1.OS != "Ubuntu 22.04.4 LTS" || !strings.HasPrefix(s1.Kernel, "Linux") {
		t.Fatalf("os %q kernel %q", s1.OS, s1.Kernel)
	}
	snap := Compute(nil, s1)
	if !snap.Valid || snap.CPUPercent != -1 || snap.RxRate != -1 {
		t.Fatalf("first snapshot %+v", snap)
	}
	if math.Abs(snap.MemPercent()-52.5) > 0.01 {
		t.Fatalf("mem%% %v", snap.MemPercent())
	}
	if math.Abs(snap.DiskPercent()-53.13) > 0.1 {
		t.Fatalf("disk%% %v", snap.DiskPercent())
	}

	// 3 s later: 1000 more jiffies of which 860 idle -> 14% CPU.
	s2text := strings.Replace(sample1, "cpu  1000 0 1000 8000", "cpu  1070 0 1070 8860", 1)
	s2text = strings.Replace(s2text, "eth0: 1000000", "eth0: 1300000", 1)
	s2 := Parse(s2text, t0.Add(3*time.Second))
	snap = Compute(&s1, s2)
	if math.Abs(snap.CPUPercent-14) > 0.01 {
		t.Fatalf("cpu %v", snap.CPUPercent)
	}
	if math.Abs(snap.RxRate-100000) > 1 || snap.TxRate != 0 {
		t.Fatalf("rates rx=%v tx=%v", snap.RxRate, snap.TxRate)
	}
}

func TestParseBSDAndGarbage(t *testing.T) {
	s := Parse("@@load\n{ 1.50 1.20 1.00 }\n@@df\nnot a df line\n@@end\n", time.Now())
	if !s.HasLoad || s.Load1 != 1.5 || s.HasDisk {
		t.Fatalf("%+v", s)
	}
	if snap := Compute(nil, Parse("", time.Now())); snap.Valid {
		t.Fatal("empty output should be invalid")
	}
}

func TestCommandQuotesPath(t *testing.T) {
	cmd := Command("/var/it's here")
	if !strings.Contains(cmd, `P='/var/it'\''s here'`) {
		t.Fatalf("bad quoting:\n%s", cmd)
	}
	if !strings.Contains(cmd, "date +%s") {
		t.Fatal("printf escape not resolved")
	}
}
