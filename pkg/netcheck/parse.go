package netcheck

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	timeIs = regexp.MustCompile(`time[=<]([0-9.]+) ?ms`)
	ttlIs  = regexp.MustCompile(`(?:ttl|hlim)=([0-9]+)`)
	fromIs = regexp.MustCompile(`(?i)from ([0-9a-f.:]+)`)
)

// parse reads what the ping command printed for one ping (iputils, BusyBox, BSD).
// ok is false if there was neither an answer nor a reason.
func parse(out string) (r Reply, ok bool) {
	for line := range strings.Lines(out) {
		low := strings.ToLower(line)
		if m := timeIs.FindStringSubmatch(low); m != nil && strings.Contains(low, "from") {
			ms, _ := strconv.ParseFloat(m[1], 64)
			r = Reply{Kind: Answered, Time: time.Duration(ms * float64(time.Millisecond))}
			if m := ttlIs.FindStringSubmatch(low); m != nil {
				r.TTL, _ = strconv.Atoi(m[1])
			}
			return r, true
		}
		if strings.Contains(low, "unreachable") || strings.Contains(low, "no route to host") || strings.Contains(low, "prohibited") || strings.Contains(low, "filtered") {
			r = Reply{Kind: Unreachable}
			if m := fromIs.FindStringSubmatch(line); m != nil {
				r.From, _ = netip.ParseAddr(strings.TrimRight(m[1], ":"))
			}
			return r, true
		}
	}
	return r, false
}
