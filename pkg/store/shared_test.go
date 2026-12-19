package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// twoWindows opens one vault twice, as two windows of the app do. setup
// fills it first.
func twoWindows(t *testing.T, setup func(*Data)) (a, b *Vault) {
	t.Helper()
	dir := t.TempDir()
	a, err := Create(dir, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if setup != nil {
		setup(a.Data)
	}
	save(t, a)
	if b, err = Open(dir, "pw"); err != nil {
		t.Fatal(err)
	}
	return a, b
}

func save(t *testing.T, v *Vault) {
	t.Helper()
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}
}

func reload(t *testing.T, v *Vault, want bool) {
	t.Helper()
	changed, err := v.Reload()
	if err != nil || changed != want {
		t.Fatalf("Reload = %v, %v; want %v", changed, err, want)
	}
}

func names(d *Data) string {
	var out []string
	for _, h := range d.Hosts {
		out = append(out, h.Name)
	}
	return strings.Join(out, ",")
}

func TestTwoWindowsAddEditDelete(t *testing.T) {
	a, b := twoWindows(t, func(d *Data) {
		for _, n := range []string{"one", "two", "three"} {
			d.PutHost(Host{ID: n, Name: n, Addr: n, User: "u", Auth: AuthPassword})
		}
		d.PutTunnel(Tunnel{ID: "t2", HostID: "two"})
	})
	data := b.Data // what the UI holds on to

	a.Data.PutHost(Host{ID: "a", Name: "from a"})
	a.Data.DeleteHost("one")
	h, _ := a.Data.Host("three")
	h.Password = "new"
	a.Data.PutHost(h)
	save(t, a)

	b.Data.PutHost(Host{ID: "b", Name: "from b"})
	b.Data.DeleteHost("two")
	h, _ = b.Data.Host("three")
	h.Name = "drei"
	b.Data.PutHost(h)
	b.Data.Settings.TermFontSize = 20
	save(t, b)
	reload(t, a, true)
	reload(t, a, false)

	reopened, err := Open(a.dir, "pw")
	if err != nil {
		t.Fatal(err)
	}
	for who, d := range map[string]*Data{"a": a.Data, "b": data, "file": reopened.Data} {
		if got := names(d); got != "drei,from a,from b" {
			t.Errorf("%s: hosts = %s", who, got)
		}
		if h, _ := d.Host("three"); h.Password != "new" || h.Port != 22 {
			t.Errorf("%s: edits of both windows not combined: %+v", who, h)
		}
		if len(d.Tunnels) != 0 || d.Settings.TermFontSize != 20 {
			t.Errorf("%s: tunnels %v, font size %d", who, d.Tunnels, d.Settings.TermFontSize)
		}
	}
}

func TestTwoWindowsOtherLists(t *testing.T) {
	at := func(n int) time.Time { return time.Unix(1_800_000_000+int64(n), 0).UTC() }
	a, b := twoWindows(t, func(d *Data) {
		d.PutKey(Key{ID: "k", Name: "key"})
		d.PutHost(Host{ID: "h", Auth: AuthKey, KeyID: "k", LastUsed: at(1)})
		d.PutKnownHost(KnownHost{Host: "x:22", Key: "old"})
		d.AddTransfer(TransferRecord{Name: "old", Time: at(0)})
	})
	a.Data.Transfers = nil // cleared in a
	a.Data.AddTransfer(TransferRecord{Name: "a", Time: at(2)})
	a.Data.PutKnownHost(KnownHost{Host: "a:22", Key: "a"})
	a.Data.ToggleBookmark("h", "/srv", "srv")
	a.Data.Hosts[0].LastUsed = at(9)
	a.Data.DeleteKey("k")
	save(t, a)

	b.Data.AddTransfer(TransferRecord{Name: "b", Time: at(3)})
	b.Data.PutKnownHost(KnownHost{Host: "x:22", Key: "new"})
	b.Data.ToggleBookmark("h", "/srv", "srv")
	b.Data.ToggleBookmark("h", "/etc", "etc")
	b.Data.Hosts[0].LastUsed = at(5)
	b.Data.PutHost(Host{ID: "h2", Auth: AuthKey, KeyID: "k"}) // uses the key a deletes
	save(t, b)

	d := b.Data
	if len(d.Transfers) != 2 || d.Transfers[0].Name != "b" || d.Transfers[1].Name != "a" {
		t.Errorf("transfers: %+v", d.Transfers)
	}
	if k, _ := d.KnownHost("x:22"); k.Key != "new" || len(d.KnownHosts) != 2 {
		t.Errorf("known hosts: %+v", d.KnownHosts)
	}
	if len(d.Bookmarks) != 2 {
		t.Errorf("bookmarks: %+v", d.Bookmarks)
	}
	if !d.Hosts[0].LastUsed.Equal(at(9)) {
		t.Errorf("last used went back to %v", d.Hosts[0].LastUsed)
	}
	for _, h := range d.Hosts {
		if h.Auth != AuthPassword || h.KeyID != "" {
			t.Errorf("host still uses a deleted key: %+v", h)
		}
	}
}

// Fields written by a newer build survive a merge, on both levels.
func TestTwoWindowsKeepUnknownFields(t *testing.T) {
	a, b := twoWindows(t, func(d *Data) { d.PutHost(Host{ID: "h", Name: "h"}) })
	a.Data.extra = `{"future":[1]}`
	a.Data.Hosts[0].extra = `{"jump":"x"}`
	a.Data.Settings.extra = `{"bell":true}`
	save(t, a)
	b.Data.Hosts[0].Name = "renamed"
	b.Data.Settings.ShowHidden = true
	save(t, b)
	out, _ := json.Marshal(b.Data)
	for _, want := range []string{`"future":[1]`, `"jump":"x"`, `"bell":true`, `"renamed"`, `"show_hidden":true`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("lost %s in %s", want, out)
		}
	}
}

func TestPasswordChangedInOtherWindow(t *testing.T) {
	a, b := twoWindows(t, nil)
	b.Data.PutHost(Host{ID: "b", Name: "b"})
	save(t, b)
	if err := a.ChangePassword("pw", "pw2"); err != nil { // must not drop b's host
		t.Fatal(err)
	}
	a.Data.PutHost(Host{ID: "a", Name: "a"})
	save(t, a)

	b.Data.PutHost(Host{ID: "late", Name: "late"})
	if err := b.Save(); err != ErrPasswordChanged {
		t.Fatalf("Save = %v", err)
	}
	if _, err := b.Reload(); err != ErrPasswordChanged {
		t.Fatalf("Reload = %v", err)
	}
	if err := b.ChangePassword("pw", "pw3"); err != ErrPasswordChanged {
		t.Fatalf("ChangePassword = %v", err)
	}
	if _, err := b.Unlock("pw"); err != ErrWrongPassword {
		t.Fatalf("old password: %v", err)
	}
	finish, err := b.Unlock("pw2")
	if err != nil {
		t.Fatal(err)
	}
	if err := finish(); err != nil {
		t.Fatal(err)
	}
	reload(t, a, true)
	for _, v := range []*Vault{a, b} {
		if got := names(v.Data); got != "b,a,late" {
			t.Errorf("hosts = %s", got)
		}
	}
}

func TestVaultRemovedInOtherWindow(t *testing.T) {
	a, b := twoWindows(t, nil)
	if err := Remove(a.dir); err != nil {
		t.Fatal(err)
	}
	b.Data.PutHost(Host{Name: "b"})
	if err := b.Save(); err != ErrNoVault || Exists(a.dir) {
		t.Fatalf("Save = %v; a deleted vault came back: %v", err, Exists(a.dir))
	}
	if _, err := Create(a.dir, "other"); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(a.dir, "third"); err != ErrExists {
		t.Fatalf("second Create = %v", err)
	}
	if err := b.Save(); err != ErrPasswordChanged {
		t.Fatalf("Save over a new vault = %v", err)
	}
}

func TestSaveLeavesNewerAndHealsDamaged(t *testing.T) {
	a, b := twoWindows(t, nil)
	a.Data.Schema = SchemaVersion + 1
	save(t, a)
	before, _ := os.ReadFile(a.path)
	b.Data.PutHost(Host{Name: "b"})
	if err := b.Save(); err != ErrNewerVault {
		t.Fatalf("Save = %v", err)
	}
	if after, _ := os.ReadFile(a.path); string(after) != string(before) {
		t.Fatal("a newer vault was overwritten")
	}
	os.WriteFile(b.path, before[:20], 0o600)
	save(t, b)
	if v, err := Open(b.dir, "pw"); err != nil || names(v.Data) != "b" {
		t.Fatalf("damaged file not replaced: %v", err)
	}
}

// Many windows saving at the same moment lose nothing.
func TestConcurrentWindows(t *testing.T) {
	const windows, each = 6, 8
	first, _ := twoWindows(t, nil)
	var wg sync.WaitGroup
	for w := 0; w < windows; w++ {
		v, err := Open(first.dir, "pw")
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < each; i++ {
				v.Data.PutHost(Host{Name: fmt.Sprintf("%d-%d", w, i)})
				if err := v.Save(); err != nil {
					t.Error(err)
				}
				if _, err := SavePrefs(v.dir, Prefs{}, Prefs{UpdateSeenBuild: w + 1}); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	reload(t, first, true)
	if n := len(first.Data.Hosts); n != windows*each {
		t.Fatalf("%d hosts, want %d", n, windows*each)
	}
	if left, _ := filepath.Glob(filepath.Join(first.dir, ".tmp-*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestPrefsOfTwoWindows(t *testing.T) {
	dir := t.TempDir()
	start := Prefs{Language: "en", Theme: "light"}
	SavePrefs(dir, Prefs{}, start)
	a, b := start, start
	a.Language = "ar"
	SavePrefs(dir, start, a)
	b.Theme = "dark"
	got, err := SavePrefs(dir, start, b)
	if err != nil || got.Language != "ar" || got.Theme != "dark" || LoadPrefs(dir) != got {
		t.Fatalf("got %+v, file %+v, %v", got, LoadPrefs(dir), err)
	}
}

func TestStamp(t *testing.T) {
	a, _ := twoWindows(t, nil)
	s := Stamp(a.dir)
	if Stamp(a.dir) != s {
		t.Fatal("stamp changes by itself")
	}
	time.Sleep(20 * time.Millisecond)
	a.Data.PutHost(Host{Name: "x"})
	save(t, a)
	if Stamp(a.dir) == s {
		t.Fatal("stamp doesn't show a save")
	}
}

// An edit opened before another window changed the same server changes only
// what the user edited.
func TestEditKeepsNewerFields(t *testing.T) {
	d := NewData()
	orig := d.PutHost(Host{ID: "h", Name: "n", Addr: "old", User: "u"})
	now := orig
	now.Addr, now.LastUsed = "new", time.Now()
	d.PutHost(now)
	edited := orig
	edited.Name = "renamed"
	got := d.EditHost(orig, edited)
	if got.Name != "renamed" || got.Addr != "new" || got.LastUsed.IsZero() {
		t.Fatalf("%+v", got)
	}
}
