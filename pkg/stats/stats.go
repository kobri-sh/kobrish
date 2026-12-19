// Package stats collects server resource usage over SSH with a single
// POSIX shell script and turns successive samples into rates.
package stats

import (
	"bufio"
	"strconv"
	"strings"
	"time"
)

// Script prints sections delimited by "@@name" lines. $1 is the path whose
// filesystem is measured. Linux exposes everything via /proc; BSD/macOS fall
// back to sysctl for load and boot time.
const script = `export LC_ALL=C
P={{PATH}}
echo @@load; cat /proc/loadavg 2>/dev/null || sysctl -n vm.loadavg 2>/dev/null
echo @@uptime; cat /proc/uptime 2>/dev/null || { b=$(sysctl -n kern.boottime 2>/dev/null | sed 's/.*sec = \([0-9]*\).*/\1/'); [ -n "$b" ] && echo $(( $(date +%s) - b )); }
echo @@stat; head -n1 /proc/stat 2>/dev/null
echo @@mem; grep -E '^(MemTotal|MemAvailable):' /proc/meminfo 2>/dev/null
echo @@df; df -kP "$P" 2>/dev/null | tail -n1
echo @@net; cat /proc/net/dev 2>/dev/null
echo @@os; ( . /etc/os-release 2>/dev/null && echo "$PRETTY_NAME" ) || sw_vers -productName 2>/dev/null || uname -s
echo @@kernel; uname -sr
echo @@end`

// Command returns the script for measuring the filesystem holding path.
func Command(path string) string {
	if path == "" {
		path = "/"
	}
	return strings.Replace(script, "{{PATH}}", shellQuote(path), 1)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Sample is one raw reading.
type Sample struct {
	At                  time.Time
	Load1, Load5        float64
	HasLoad             bool
	Uptime              time.Duration
	CPUTotal, CPUIdle   uint64
	HasCPU              bool
	MemTotal, MemAvail  uint64 // bytes
	HasMem              bool
	DiskTotal, DiskUsed uint64 // bytes
	HasDisk             bool
	NetRx, NetTx        uint64
	HasNet              bool
	OS, Kernel          string
}

// Snapshot is what the UI shows.
type Snapshot struct {
	Valid               bool
	CPUPercent          float64 // -1 until two samples exist
	Load1               float64
	HasLoad             bool
	MemUsed, MemTotal   uint64
	DiskUsed, DiskTotal uint64
	Uptime              time.Duration
	RxRate, TxRate      float64 // bytes/s, -1 if unknown
	OS, Kernel          string
}

// DiskPercent returns used/total in [0,100].
func (s Snapshot) DiskPercent() float64 { return pct(s.DiskUsed, s.DiskTotal) }

// MemPercent returns used/total in [0,100].
func (s Snapshot) MemPercent() float64 { return pct(s.MemUsed, s.MemTotal) }

func pct(a, b uint64) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) * 100 / float64(b)
}

// Parse reads the script output.
func Parse(out string, at time.Time) Sample {
	s := Sample{At: at}
	sec := ""
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "@@") {
			sec = line[2:]
			continue
		}
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		switch sec {
		case "load":
			// Linux: "0.42 0.30 0.25 1/123 4567"; BSD: "{ 0.42 0.30 0.25 }"
			f = trimBraces(f)
			if len(f) >= 2 {
				if v, err := strconv.ParseFloat(f[0], 64); err == nil {
					s.Load1, s.HasLoad = v, true
				}
				s.Load5, _ = strconv.ParseFloat(f[1], 64)
			}
		case "uptime":
			if v, err := strconv.ParseFloat(f[0], 64); err == nil {
				s.Uptime = time.Duration(v * float64(time.Second))
			}
		case "stat":
			if len(f) >= 5 && f[0] == "cpu" {
				var total uint64
				for i, x := range f[1:] {
					v, _ := strconv.ParseUint(x, 10, 64)
					if i == 8 || i == 9 { // guest, guest_nice already in user/nice
						continue
					}
					total += v
				}
				idle, _ := strconv.ParseUint(f[4], 10, 64)
				if len(f) > 5 {
					iow, _ := strconv.ParseUint(f[5], 10, 64)
					idle += iow
				}
				s.CPUTotal, s.CPUIdle, s.HasCPU = total, idle, true
			}
		case "mem":
			if len(f) >= 2 {
				v, _ := strconv.ParseUint(f[1], 10, 64)
				switch f[0] {
				case "MemTotal:":
					s.MemTotal = v * 1024
				case "MemAvailable:":
					s.MemAvail = v * 1024
				}
				s.HasMem = s.MemTotal > 0
			}
		case "df":
			// Filesystem 1024-blocks Used Available Capacity Mounted
			if len(f) >= 6 {
				total, e1 := strconv.ParseUint(f[1], 10, 64)
				used, e2 := strconv.ParseUint(f[2], 10, 64)
				avail, e3 := strconv.ParseUint(f[3], 10, 64)
				if e1 == nil && e2 == nil && e3 == nil {
					// Report used against used+avail (what df's Use% means),
					// ignoring reserved blocks.
					s.DiskUsed, s.DiskTotal = used*1024, (used+avail)*1024
					if s.DiskTotal == 0 {
						s.DiskTotal = total * 1024
					}
					s.HasDisk = true
				}
			}
		case "net":
			name, rest, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			name = strings.TrimSpace(name)
			if name == "lo" || strings.HasPrefix(name, "Inter-") || strings.HasPrefix(name, "face") {
				continue
			}
			nf := strings.Fields(rest)
			if len(nf) >= 9 {
				rx, _ := strconv.ParseUint(nf[0], 10, 64)
				tx, _ := strconv.ParseUint(nf[8], 10, 64)
				s.NetRx += rx
				s.NetTx += tx
				s.HasNet = true
			}
		case "os":
			if s.OS == "" {
				s.OS = strings.Trim(line, `"`)
			}
		case "kernel":
			if s.Kernel == "" {
				s.Kernel = line
			}
		}
	}
	return s
}

func trimBraces(f []string) []string {
	out := f[:0:0]
	for _, x := range f {
		if x != "{" && x != "}" {
			out = append(out, x)
		}
	}
	return out
}

// Compute derives a snapshot from the current sample and, if available,
// the previous one (for CPU and network rates).
func Compute(prev *Sample, cur Sample) Snapshot {
	snap := Snapshot{
		Valid:      cur.HasDisk || cur.HasMem || cur.HasLoad,
		CPUPercent: -1,
		Load1:      cur.Load1,
		HasLoad:    cur.HasLoad,
		DiskUsed:   cur.DiskUsed,
		DiskTotal:  cur.DiskTotal,
		Uptime:     cur.Uptime,
		RxRate:     -1,
		TxRate:     -1,
		OS:         cur.OS,
		Kernel:     cur.Kernel,
	}
	if cur.HasMem {
		snap.MemTotal = cur.MemTotal
		if cur.MemAvail <= cur.MemTotal {
			snap.MemUsed = cur.MemTotal - cur.MemAvail
		}
	}
	if prev != nil {
		if cur.HasCPU && prev.HasCPU && cur.CPUTotal > prev.CPUTotal {
			dt := float64(cur.CPUTotal - prev.CPUTotal)
			di := float64(cur.CPUIdle) - float64(prev.CPUIdle)
			snap.CPUPercent = clamp((dt-di)*100/dt, 0, 100)
		}
		if secs := cur.At.Sub(prev.At).Seconds(); secs > 0 && cur.HasNet && prev.HasNet &&
			cur.NetRx >= prev.NetRx && cur.NetTx >= prev.NetTx {
			snap.RxRate = float64(cur.NetRx-prev.NetRx) / secs
			snap.TxRate = float64(cur.NetTx-prev.NetTx) / secs
		}
	}
	return snap
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
