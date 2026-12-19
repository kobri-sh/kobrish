package ui

import (
	"testing"

	"github.com/kobri-sh/kobrish/pkg/assets"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestHostEditHostOnly checks that the Host field takes only a host; user
// and port come from their own fields.
func TestHostEditHostOnly(t *testing.T) {
	coll, err := assets.Collection()
	if err != nil {
		t.Fatal(err)
	}
	u := New(Platform{DataDir: t.TempDir()}, coll)
	u.editHost(store.Host{Port: 22, Auth: store.AuthPassword})
	e := &u.hostEdit
	cases := []struct {
		addr, wantHost string
		ok             bool
	}{
		{"example.com", "example.com", true},
		{" 10.0.2.2 ", "10.0.2.2", true},
		{"::1", "::1", true},
		{"[fe80::1]", "fe80::1", true},
		{"tester@10.0.2.2", "", false},
		{"10.0.2.2:2222", "", false},
		{"ssh://example.com", "", false},
	}
	for _, c := range cases {
		e.addr.Editor.SetText(c.addr)
		e.port.Editor.SetText("2222")
		e.user.Editor.SetText("me")
		h, ok := e.collect(u)
		if ok != c.ok {
			t.Errorf("%q: ok=%v, want %v (err %q)", c.addr, ok, c.ok, e.addr.Err)
			continue
		}
		if ok && (h.Addr != c.wantHost || h.Port != 2222 || h.User != "me") {
			t.Errorf("%q: got %s@%s:%d", c.addr, h.User, h.Addr, h.Port)
		}
	}
}
