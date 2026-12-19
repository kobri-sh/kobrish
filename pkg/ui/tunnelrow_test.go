package ui

import (
	"strings"
	"testing"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestTunnelSpec: the ports read as ssh takes them, with one place to break
// the line, before the target.
func TestTunnelSpec(t *testing.T) {
	tn := store.Tunnel{BindAddr: "0.0.0.0", BindPort: 8022, TargetHost: "198.51.100.142", TargetPort: 22}
	for kind, want := range map[string]string{
		store.TunnelLocal:   "-L 0.0.0.0:8022:|198.51.100.142:22",
		store.TunnelRemote:  "-R 0.0.0.0:8022:|198.51.100.142:22",
		store.TunnelDynamic: "-D 0.0.0.0:8022",
	} {
		tn.Kind = kind
		got := strings.NewReplacer(" ", " ", "​", "|").Replace(tunnelSpec(tn))
		if got != want {
			t.Errorf("%s: %q, want %q", kind, got, want)
		}
	}
}
