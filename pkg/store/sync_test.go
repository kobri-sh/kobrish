package store

import (
	"bytes"
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
)

// memRemote is a sync file in memory. race makes the next Store fail as if
// another device wrote first.
type memRemote struct {
	raw    []byte
	race   int
	stores int
}

func (m *memRemote) Load() ([]byte, error) {
	if m.raw == nil {
		return nil, fs.ErrNotExist
	}
	return bytes.Clone(m.raw), nil
}

func (m *memRemote) Store(raw []byte, existed bool, gen uint64) error {
	if m.race > 0 {
		m.race--
		return ErrSyncRace
	}
	if existed != (m.raw != nil) {
		return ErrSyncRace
	}
	if existed {
		if _, g, err := SyncHeader(m.raw); err != nil || g != gen {
			return ErrSyncRace
		}
	}
	m.raw = bytes.Clone(raw)
	m.stores++
	return nil
}

// device runs rounds the way the app does.
func syncDevice(t *testing.T, r SyncRemote, d *Data) SyncResult {
	t.Helper()
	res, err := SyncRound(r, *d.Sync, d)
	if err != nil {
		t.Fatal(err)
	}
	d.ApplySync(res, false)
	return res
}

func TestSyncCode(t *testing.T) {
	c, err := NewSyncConfig("h", "")
	if err != nil {
		t.Fatal(err)
	}
	code := c.Code()
	if len(strings.ReplaceAll(code, " ", "")) != 55 {
		t.Fatalf("code %q", code)
	}
	k, err := ParseSyncCode(strings.ToLower(strings.ReplaceAll(code, " ", "-")))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := c.key()
	if !bytes.Equal(k, want) {
		t.Fatal("key differs")
	}
	// One mistyped character, and a short code, are refused.
	b := []byte(code)
	if b[3] == 'A' {
		b[3] = 'B'
	} else {
		b[3] = 'A'
	}
	if _, err := ParseSyncCode(string(b)); err != ErrSyncCode {
		t.Fatalf("typo: %v", err)
	}
	if _, err := ParseSyncCode(code[:20]); err != ErrSyncCode {
		t.Fatalf("short: %v", err)
	}
	if c.Path != DefaultSyncPath || CleanSyncPath(" ~/s/x.bin ") != "s/x.bin" {
		t.Fatal("paths")
	}
}

func TestSyncFile(t *testing.T) {
	c, _ := NewSyncConfig("h", "")
	key, _ := c.key()
	d := NewData()
	d.PutHost(Host{Addr: "a.example", User: "demo", Password: "pw"})
	raw, err := sealSync(key, c.Group, 7, d)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("a.example")) || bytes.Contains(raw, []byte(c.Key)) {
		t.Fatal("not encrypted")
	}
	got, g, gen, err := openSync(key, raw)
	if err != nil || g != c.Group || gen != 7 || len(got.Hosts) != 1 {
		t.Fatalf("open: %v %v %v", err, g, gen)
	}
	other, _ := NewSyncConfig("h", "")
	okey, _ := other.key()
	if _, _, _, err := openSync(okey, raw); err != ErrSyncKey {
		t.Fatalf("other key: %v", err)
	}
	// The header is authenticated: a changed generation is refused.
	raw[8+groupLen+7]++
	if _, _, _, err := openSync(key, raw); err != ErrSyncKey {
		t.Fatalf("tampered: %v", err)
	}
}

func TestSyncTwoDevices(t *testing.T) {
	r := &memRemote{}

	// A starts: it has a server, a key, settings and a sync setup of its own.
	a := NewData()
	k := a.PutKey(Key{Name: "work", PrivatePEM: "PEM", Fingerprint: "SHA256:k"})
	web := a.PutHost(Host{Name: "web", Addr: "web.example", User: "demo", Auth: AuthKey, KeyID: k.ID})
	a.Settings.TermFontSize = 17
	a.Settings.DownloadDir = "/home/a/dl"
	a.Transfers = []TransferRecord{{Name: "a.txt"}}
	cfg, _ := NewSyncConfig(web.ID, "")
	a.Sync = &cfg
	res, err := SyncRound(r, *a.Sync, a)
	if err != nil || !res.Uploaded {
		t.Fatalf("start: %v %v", err, res.Uploaded)
	}
	a.ApplySync(res, true)
	if a.SyncPending() {
		t.Fatal("pending after start")
	}
	if _, err := SyncRound(r, NewSyncConfigMust(t, web.ID), a); err != ErrSyncExists {
		t.Fatalf("second start: %v", err)
	}

	// B joins with the code. It already has the same server (other ID),
	// the same key, and a server of its own.
	b := NewData()
	bk := b.PutKey(Key{Name: "work", PrivatePEM: "PEM", Fingerprint: "SHA256:k"})
	bweb := b.PutHost(Host{Name: "web (phone)", Addr: "WEB.example", User: "demo", Auth: AuthKey, KeyID: bk.ID})
	b.PutHost(Host{Name: "db", Addr: "db.example", User: "demo"})
	b.ToggleBookmark(bweb.ID, "/srv", "srv")
	b.Settings.DownloadDir = "/sdcard/Download"
	b.Settings.HomeFolds, b.Settings.StartFresh = map[string]bool{NoCategory: false}, true
	b.Settings.UploadTogether, b.Settings.CommandAtOnce, b.Settings.UploadFolds = true, 9, map[string]bool{NoCategory: true}
	b.Settings.OpenFolders = []string{bweb.ID}
	b.Open = &OpenState{Front: "x"}
	b.Settings.TermFontSize = 12
	join, err := JoinSyncConfig(bweb.ID, "", a.Sync.Code())
	if err != nil {
		t.Fatal(err)
	}
	res, err = SyncRound(r, join, b)
	if err != nil {
		t.Fatal(err)
	}
	b.ApplySync(res, true)
	if len(b.Hosts) != 2 || len(b.Keys) != 1 {
		t.Fatalf("joined: %d hosts, %d keys", len(b.Hosts), len(b.Keys))
	}
	if b.Sync.HostID != web.ID || b.Sync.Group != a.Sync.Group {
		t.Fatalf("sync setup %+v", b.Sync)
	}
	if bm := b.Bookmarks; len(bm) != 1 || bm[0].HostID != web.ID {
		t.Fatalf("bookmark %+v", bm)
	}
	if b.Settings.TermFontSize != 17 || b.Settings.DownloadDir != "/sdcard/Download" || b.Folded("") || b.Shared().Settings.HomeFolds != nil ||
		!b.Settings.UploadTogether || b.Shared().Settings.UploadTogether || b.Settings.CommandAtOnce != 9 || b.Shared().Settings.CommandAtOnce != 0 ||
		!b.Settings.UploadFolds[NoCategory] || b.Shared().Settings.UploadFolds != nil || !b.Settings.StartFresh || b.Shared().Settings.StartFresh || len(b.Settings.OpenFolders) != 1 || b.Shared().Settings.OpenFolders != nil || b.Open == nil || b.Shared().Open != nil {
		t.Fatalf("settings %+v", b.Settings)
	}
	if h, _ := b.Host(web.ID); h.KeyID != k.ID {
		t.Fatalf("key of host: %q", h.KeyID)
	}

	// A gets B's server and nothing of B's device.
	syncDevice(t, r, a)
	if len(a.Hosts) != 2 || a.Settings.DownloadDir != "/home/a/dl" || len(a.Transfers) != 1 {
		t.Fatalf("A after B joined: %d hosts, %+v", len(a.Hosts), a.Settings)
	}

	// Both change something; a deletion on one side reaches the other.
	var db Host
	for _, h := range a.Hosts {
		if h.Addr == "db.example" {
			db = h
		}
	}
	a.DeleteHost(db.ID)
	b.PutTunnel(Tunnel{HostID: web.ID, Kind: TunnelLocal, BindPort: 8080})
	syncDevice(t, r, a)
	syncDevice(t, r, b)
	syncDevice(t, r, a)
	if len(a.Hosts) != 1 || len(b.Hosts) != 1 || len(a.Tunnels) != 1 {
		t.Fatalf("after changes: A %d hosts %d tunnels, B %d hosts", len(a.Hosts), len(a.Tunnels), len(b.Hosts))
	}
	if !sameData(a.shared(), b.shared()) {
		t.Fatal("devices differ")
	}

	// Nothing new: no write.
	n := r.stores
	syncDevice(t, r, b)
	if r.stores != n {
		t.Fatal("wrote without changes")
	}

	// The file has no sync setup, history or device settings.
	key, _ := a.Sync.key()
	f, _, _, err := openSync(key, r.raw)
	if err != nil || f.Sync != nil || f.Transfers != nil || f.Settings.DownloadDir != "" {
		t.Fatalf("file holds %+v", f)
	}
}

func NewSyncConfigMust(t *testing.T, host string) SyncConfig {
	c, err := NewSyncConfig(host, "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSyncRaceAndChangesMeanwhile(t *testing.T) {
	r := &memRemote{}
	a := NewData()
	cfg := NewSyncConfigMust(t, "h")
	a.Sync = &cfg
	res, _ := SyncRound(r, *a.Sync, a)
	a.ApplySync(res, true)

	a.PutHost(Host{Addr: "one.example"})
	r.race = 2 // another device wrote first, twice
	res, err := SyncRound(r, *a.Sync, a)
	if err != nil {
		t.Fatal(err)
	}
	// A server added while the round ran stays, and goes out next time.
	a.PutHost(Host{Addr: "two.example"})
	a.ApplySync(res, false)
	if len(a.Hosts) != 2 || !a.SyncPending() {
		t.Fatalf("%d hosts, pending %v", len(a.Hosts), a.SyncPending())
	}
	syncDevice(t, r, a)
	if a.SyncPending() {
		t.Fatal("still pending")
	}

	// Sync turned off while a round ran: the setup isn't brought back.
	res, _ = SyncRound(r, *a.Sync, a)
	a.Sync = nil
	a.ApplySync(res, false)
	if a.Sync != nil {
		t.Fatal("sync came back")
	}
}

func TestSyncErrors(t *testing.T) {
	r := &memRemote{}
	d := NewData()
	join, _ := JoinSyncConfig("h", "", NewSyncConfigMust(t, "h").Code())
	if _, err := SyncRound(r, join, d); err != ErrSyncMissing {
		t.Fatalf("missing: %v", err)
	}
	a := NewSyncConfigMust(t, "h")
	res, _ := SyncRound(r, a, d)
	if _, err := SyncRound(r, join, d); err != ErrSyncKey {
		t.Fatalf("wrong code: %v", err)
	}
	other := NewSyncConfigMust(t, "h")
	other.Key, other.Gen, other.Base = a.Key, 1, res.Config.Base
	if _, err := SyncRound(r, other, d); err != ErrSyncOther {
		t.Fatalf("other group: %v", err)
	}
	r.raw[2] = 'X'
	if _, err := SyncRound(r, res.Config, d); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("corrupt: %v", err)
	}
	// A file deleted on the server is written again.
	r.raw = nil
	res2, err := SyncRound(r, res.Config, d)
	if err != nil || !res2.Uploaded || res2.Config.Gen != res.Config.Gen+1 {
		t.Fatalf("recreate: %v %+v", err, res2.Config)
	}
}

// The sync setup survives a save and reload, and a vault without one
// doesn't get an empty one.
func TestSyncConfigStored(t *testing.T) {
	dir := t.TempDir()
	v, err := Create(dir, "password1")
	if err != nil {
		t.Fatal(err)
	}
	c := NewSyncConfigMust(t, "h")
	c.Base = `{"x":1}`
	c.Device = "dev1"
	c.Peers = map[string]string{"dev2": `{"y":2}`}
	v.Data.Sync = &c
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}
	w, err := Open(dir, "password1")
	if err != nil {
		t.Fatal(err)
	}
	if w.Data.Sync == nil || !reflect.DeepEqual(*w.Data.Sync, c) {
		t.Fatalf("got %+v", w.Data.Sync)
	}
	if NewData().Sync != nil {
		t.Fatal("empty setup")
	}
}

// Two devices that sync over Wi-Fi only add a server later: the first one
// writes the file, the second (same key) takes it over, and both keep their
// Wi-Fi setup.
func TestSyncAddServerLater(t *testing.T) {
	r := &memRemote{}
	a := NewData()
	web := a.PutHost(Host{Name: "web", Addr: "web.example", User: "demo"})
	lanCfg, err := NewLANSyncConfig()
	if err != nil {
		t.Fatal(err)
	}
	a.Sync = &lanCfg
	a.Sync.Peers = map[string]string{"b": "{}"}
	key, _ := lanCfg.KeyBytes()
	b := NewData()
	bc := PairedSyncConfig(key, "", "")
	b.Sync = &bc

	cfg, err := a.Sync.WithServer(web.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := SyncRound(r, cfg, a)
	if err != nil {
		t.Fatal(err)
	}
	a.ApplySync(res, true)
	if !a.Sync.Server() || a.Sync.Key != lanCfg.Key || a.Sync.Device != lanCfg.Device || a.Sync.Peers["b"] != "{}" {
		t.Fatalf("a: %+v", a.Sync)
	}

	cfg, _ = b.Sync.WithServer("", "")
	if _, err := SyncRound(r, cfg, b); err != ErrSyncExists {
		t.Fatalf("second device: %v", err)
	}
	res, err = SyncRound(r, cfg.JoinFile(), b)
	if err != nil {
		t.Fatal(err)
	}
	b.ApplySync(res, true)
	if b.Sync.Group != a.Sync.Group || b.Sync.Device != bc.Device || len(b.Hosts) != 1 {
		t.Fatalf("b: %+v, %d hosts", b.Sync, len(b.Hosts))
	}
}

// TestJoinKeepsOthersLogin: a device that joins doesn't change how the others log in to a server both have, or which host key they
// trust. It only fills in what is empty there.
func TestJoinKeepsOthersLogin(t *testing.T) {
	a := NewData()
	k := a.PutKey(Key{Name: "work", PrivatePEM: "PEM", Fingerprint: "SHA256:k"})
	web := a.PutHost(Host{Name: "web1", Addr: "web.example", User: "demo", Auth: AuthKey, KeyID: k.ID, StartDir: "/srv"})
	a.PutKnownHost(KnownHost{Host: "web.example:22", Key: "good"})
	b := NewData()
	bk := b.PutKey(Key{Name: "phone's name", PrivatePEM: "PEM", Passphrase: "pp", Fingerprint: "SHA256:k"})
	bweb := b.PutHost(Host{Name: "web", Addr: "web.example", User: "demo", Auth: AuthPassword, Password: "pw", Critical: true, StartDir: "/tmp"})
	db := b.PutHost(Host{Name: "db", Addr: "db.example", User: "demo", Auth: AuthKey, KeyID: bk.ID})
	b.PutKnownHost(KnownHost{Host: "web.example:22", Key: "other"})
	b.PutKnownHost(KnownHost{Host: "db.example:22", Key: "db"})

	check := func(how string, d *Data) {
		t.Helper()
		h, _ := d.Host(web.ID)
		if h.Name != "web1" || h.Auth != AuthKey || h.KeyID != k.ID || h.StartDir != "/srv" {
			t.Errorf("%s: the others' server became %+v", how, h)
		}
		if !h.Critical || h.Password != "pw" {
			t.Errorf("%s: what was empty there isn't filled in: %+v", how, h)
		}
		if key, _ := d.Key(k.ID); key.Name != "work" || key.Passphrase != "pp" {
			t.Errorf("%s: key %+v", how, key)
		}
		if h, ok := d.Host(db.ID); !ok || h.KeyID != k.ID || len(d.Hosts) != 2 || len(d.KnownHosts) != 2 {
			t.Errorf("%s: %d servers, %d host keys, db %+v", how, len(d.Hosts), len(d.KnownHosts), h)
		}
		for _, kh := range d.KnownHosts {
			if kh.Host == "web.example:22" && kh.Key != "good" {
				t.Errorf("%s: the trusted host key was replaced", how)
			}
		}
	}
	check("over Wi-Fi", b.MergePeer("a", a.Shared()).Merged)

	r := &memRemote{}
	cfg, _ := NewSyncConfig(web.ID, "")
	if _, err := SyncRound(r, cfg, a); err != nil {
		t.Fatal(err)
	}
	join, err := JoinSyncConfig(bweb.ID, "", cfg.Code())
	if err != nil {
		t.Fatal(err)
	}
	res, err := SyncRound(r, join, b)
	if err != nil {
		t.Fatal(err)
	}
	check("through a server", res.Shared)
}

// Networks become one when a device joins and IDs change, and the same private
// address in two networks stays two servers.
func TestJoinNetworks(t *testing.T) {
	a, b := NewData(), NewData()
	gate := a.PutHost(Host{Addr: "gate.example", User: "root"})
	net := a.AddNetwork("Office", gate.ID)
	in := a.PutHost(Host{Addr: "10.0.0.5", User: "root", Net: net.ID})
	bgate := b.PutHost(Host{Addr: "gate.example", User: "root"})
	bnet, bhome := b.AddNetwork("Work", bgate.ID), b.PutHost(Host{Addr: "home.example", User: "me"})
	other := b.AddNetwork("Home", bhome.ID)
	b.PutHost(Host{Addr: "10.0.0.5", User: "root", Net: bnet.ID, StartDir: "/srv"})
	b.PutKnownHost(KnownHost{Host: NetHost("10.0.0.5:22", bnet.ID), Key: "k"})
	want := map[string]string{gate.ID: "", in.ID: net.ID, bhome.ID: ""}
	want[b.PutHost(Host{Addr: "10.0.0.5", User: "root"}).ID] = ""
	want[b.PutHost(Host{Addr: "10.0.0.5", User: "root", Net: other.ID}).ID] = other.ID
	want[b.PutHost(Host{Addr: "10.0.0.9", User: "root", Net: bnet.ID}).ID] = net.ID
	d := b.MergePeer("a", a.Shared()).Merged
	if len(d.Hosts) != len(want) || len(d.Networks) != 2 {
		t.Fatalf("%d servers, networks %+v", len(d.Hosts), d.Networks)
	}
	for id, n := range want {
		if h, ok := d.Host(id); !ok || h.Net != n {
			t.Errorf("%s: %+v", id, h)
		}
	}
	if h, _ := d.Host(in.ID); h.StartDir != "/srv" {
		t.Error("not recognised as the same one")
	}
	if n, _ := d.Network(net.ID); n.Name != "Office" || len(n.Gates) != 1 || n.Gates[0] != gate.ID {
		t.Errorf("%+v", n)
	}
	if _, ok := d.KnownHost(NetHost("10.0.0.5:22", net.ID)); !ok {
		t.Error("the trusted key is lost", d.KnownHosts)
	}
}

// A VPN on one device only: it reaches the server directly, the other through a
// gateway. After joining it is there once, and works on both.
func TestJoinAcrossNetworks(t *testing.T) {
	for _, joins := range []string{"behind", "direct"} {
		laptop, phone := NewData(), NewData()
		lh := laptop.PutHost(Host{Addr: "198.51.5.122", Port: 22, User: "root", Category: "", StartDir: "/srv"})
		laptop.PutKnownHost(KnownHost{Host: "198.51.5.122:22", Key: "k"})
		laptop.PutHost(Host{Addr: "198.51.5.9", Port: 22, User: "root"})
		laptop.PutKnownHost(KnownHost{Host: "198.51.5.9:22", Key: "one"})
		home := phone.PutHost(Host{Addr: "home", Port: 22, User: "me"})
		n := phone.AddNetwork("Home", home.ID)
		phone.EditNetwork(n.ID, func(n *Network) { n.Auto = false })
		ph := phone.PutHost(Host{Addr: "198.51.5.122", Port: 22, User: "root", Net: n.ID})
		phone.PutHost(Host{Addr: "198.51.5.9", Port: 22, User: "root", Net: n.ID}) // another machine: another key
		phone.PutKnownHost(KnownHost{Host: NetHost("198.51.5.9:22", n.ID), Key: "two"})
		d, id := phone.MergePeer("l", laptop.Shared()).Merged, lh.ID
		if joins == "direct" {
			d, id = laptop.MergePeer("p", phone.Shared()).Merged, ph.ID
		}
		if len(d.Hosts) != 4 {
			t.Fatalf("%s: %d servers: %+v", joins, len(d.Hosts), d.Hosts)
		}
		if h, ok := d.Host(id); !ok || h.Net != n.ID || h.StartDir != "/srv" {
			t.Errorf("%s: %+v", joins, h)
		}
		if n, _ := d.Network(n.ID); !n.Auto || len(d.Networks) != 1 || len(n.Gates) != 1 {
			t.Errorf("%s: %+v", joins, d.Networks)
		}
		if k, ok := d.KnownHost(NetHost("198.51.5.122:22", n.ID)); !ok || k.Key != "k" {
			t.Errorf("%s: the trusted key is lost", joins)
		}
	}
}
