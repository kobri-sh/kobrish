package version

import "testing"

func TestNames(t *testing.T) {
	v, b, c := Version, Build, Channel
	defer func() { Version, Build, Channel = v, b, c }()
	Version, Build = "1.0.0", "2"
	for _, w := range []struct{ channel, short, long string }{
		{"", "1.0.0 (2)", "1.0.0 (build 2)"},
		{"beta", "1.0.0 Beta-2", "1.0.0 Beta-2"},
	} {
		Channel = w.channel
		if Short() != w.short || String() != w.long {
			t.Errorf("%q: %q, %q", w.channel, Short(), String())
		}
	}
}
