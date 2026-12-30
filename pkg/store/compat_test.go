package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Files written by earlier builds live in testdata/<build>/ and must keep
// opening in every later build. Add a new folder (never edit an old one)
// when the data layout changes:
//
//	go test ./pkg/store -run TestWriteFixture -write-fixture=testdata/build2
var writeFixture = flag.String("write-fixture", "", "write a vault/prefs fixture into this folder")

const fixturePassword = "fixture password 1"

// fixtureData is the content of the build 1 fixture. Don't change it: the
// test compares the old file against it.
func fixtureData() *Data {
	at := func(s string) time.Time { t, _ := time.Parse(time.RFC3339, s); return t }
	d := NewData()
	d.Hosts = []Host{
		{ID: "h1", Name: "prod-api", Addr: "10.0.0.5", Port: 2222, User: "deploy", Auth: AuthPassword, Password: "s3cret",
			StartDir: "/var/www", Favorite: true, LastUsed: at("2026-12-01T10:00:00Z")},
		{ID: "h2", Name: "خادم", Addr: "db.example.net", Port: 22, User: "postgres", Auth: AuthKey, KeyID: "k1"},
		{ID: "h3", Addr: "pi.local", Port: 22, User: "pi", Auth: AuthAgent},
	}
	d.Keys = []Key{{ID: "k1", Name: "laptop", Type: "ssh-ed25519", PrivatePEM: "-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----\n",
		Passphrase: "pp", Public: "ssh-ed25519 AAAAC3 laptop", Fingerprint: "SHA256:abc", Created: at("2026-11-01T09:00:00Z")}}
	d.Tunnels = []Tunnel{
		{ID: "t1", Name: "Postgres", HostID: "h2", Kind: TunnelLocal, BindAddr: "127.0.0.1", BindPort: 5433, TargetHost: "127.0.0.1", TargetPort: 5432, AutoStart: true},
		{ID: "t2", Name: "SOCKS", HostID: "h1", Kind: TunnelDynamic, BindAddr: "127.0.0.1", BindPort: 1080},
	}
	d.Bookmarks = []Bookmark{{ID: "b1", HostID: "h1", Path: "/var/www/site", Name: "site"}}
	d.Transfers = []TransferRecord{{Name: "dump.sql", HostName: "prod-api", Remote: "/tmp", Size: 1 << 20, Upload: true, OK: true, Time: at("2026-12-02T12:00:00Z")}}
	d.KnownHosts = []KnownHost{{Host: "10.0.0.5:2222", Type: "ssh-ed25519", Key: "AAAAC3NzaC1lZDI1NTE5", Fingerprint: "SHA256:xyz", Added: at("2026-12-01T10:00:00Z")}}
	d.Settings = Settings{TermFontSize: 16, ShowHidden: true, KeepAliveSec: 30, AutoLockMin: 5, DownloadDir: "/home/u/dl",
		ScrollbackRows: 1000, ConfirmDelete: false, Parallel: 4, StatsInterval: 3}
	return d
}

func fixturePrefs() Prefs { return Prefs{Language: "ar", Theme: "dark"} }

func TestWriteFixture(t *testing.T) {
	if *writeFixture == "" {
		t.Skip("set -write-fixture=<dir> to write one")
	}
	dir := *writeFixture
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	v, err := Create(dir, fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	v.Data = fixtureData()
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := SavePrefs(dir, Prefs{}, fixturePrefs()); err != nil {
		t.Fatal(err)
	}
}

// copyFixture copies a fixture folder so tests never modify the originals.
func copyFixture(t *testing.T, src string) string {
	dst := t.TempDir()
	for _, name := range []string{vaultFile, prefsFile} {
		b, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dst
}

// TestOpensBuild1Files checks that files written by build 1 (v1.0.0-b1)
// open with every field intact, and still do after a save by this build.
func TestOpensBuild1Files(t *testing.T) {
	dir := copyFixture(t, "testdata/build1")
	check := func(stage string) {
		v, err := Open(dir, fixturePassword)
		if err != nil {
			t.Fatalf("%s: open: %v", stage, err)
		}
		want := fixtureData()
		if !reflect.DeepEqual(v.Data, want) {
			got, _ := json.MarshalIndent(v.Data, "", " ")
			exp, _ := json.MarshalIndent(want, "", " ")
			t.Fatalf("%s: data changed\ngot:  %s\nwant: %s", stage, got, exp)
		}
		if p := LoadPrefs(dir); !reflect.DeepEqual(p, fixturePrefs()) {
			t.Fatalf("%s: prefs = %+v", stage, p)
		}
	}
	check("as written by build 1")
	v, _ := Open(dir, fixturePassword)
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}
	SavePrefs(dir, LoadPrefs(dir), LoadPrefs(dir))
	check("after saving with this build")
}

// TestUnknownFieldsKept simulates opening a vault from a newer build: fields
// this build doesn't know must be written back unchanged.
func TestUnknownFieldsKept(t *testing.T) {
	newer := `{"schema":1,"future_section":{"a":1},
		"hosts":[{"id":"h1","addr":"x","port":22,"user":"u","auth":"password","jump_host":"bastion"}],
		"keys":[{"id":"k1","name":"n","type":"t","private_pem":"p","public":"q","fingerprint":"f","created":"2026-01-01T00:00:00Z","hardware":true}],
		"tunnels":[{"id":"t1","name":"n","host_id":"h1","kind":"local","bind_addr":"127.0.0.1","bind_port":1,"note":"x"}],
		"bookmarks":[{"id":"b1","host_id":"h1","path":"/","name":"r","color":"red"}],
		"transfers":[{"name":"f","host":"h","remote":"/","size":1,"upload":false,"ok":true,"time":"2026-01-01T00:00:00Z","speed":5}],
		"known_hosts":[{"host":"x:22","type":"t","key":"k","fingerprint":"f","added":"2026-01-01T00:00:00Z","comment":"c"}],
		"categories":[{"id":"c1","name":"Work","colour":"blue"}],
		"networks":[{"id":"n1","name":"Office","gates":["h1"],"metric":7}],
		"settings":{"term_font_size":14,"keepalive_sec":20,"parallel_transfers":2,"cursor_blink":false}}`

	dir := t.TempDir()
	v, err := Create(dir, "pw")
	if err != nil {
		t.Fatal(err)
	}
	d := NewData()
	if err := json.Unmarshal([]byte(newer), d); err != nil {
		t.Fatal(err)
	}
	d.normalize()
	v.Data = d
	// Edit through the normal API, as the app would, before saving.
	h, _ := v.Data.Host("h1")
	h.Name = "renamed"
	v.Data.PutHost(h)
	v.Data.Settings.ShowHidden = true
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}

	v2, err := Open(dir, "pw")
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(v2.Data)
	for _, want := range []string{`"future_section":{"a":1}`, `"jump_host":"bastion"`, `"hardware":true`, `"note":"x"`,
		`"color":"red"`, `"speed":5`, `"comment":"c"`, `"colour":"blue"`, `"metric":7`, `"cursor_blink":false`, `"name":"renamed"`, `"show_hidden":true`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("lost %s after save:\n%s", want, out)
		}
	}

	os.WriteFile(filepath.Join(dir, prefsFile), []byte(`{"language":"ar","theme":"","font":"big"}`), 0o600)
	p := LoadPrefs(dir)
	p.Theme = "dark"
	SavePrefs(dir, LoadPrefs(dir), p)
	b, _ := os.ReadFile(filepath.Join(dir, prefsFile))
	if !bytes.Contains(b, []byte(`"font": "big"`)) || !bytes.Contains(b, []byte(`"theme": "dark"`)) {
		t.Errorf("prefs lost a field: %s", b)
	}
}

// TestNewerSchemaRefused: a vault whose layout is newer than this build
// understands is refused and left byte-for-byte untouched.
func TestNewerSchemaRefused(t *testing.T) {
	dir := t.TempDir()
	v, err := Create(dir, "pw")
	if err != nil {
		t.Fatal(err)
	}
	v.Data.Schema = SchemaVersion + 1
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(dir, vaultFile))
	if _, err := Open(dir, "pw"); !errors.Is(err, ErrNewerVault) {
		t.Fatalf("Open = %v, want ErrNewerVault", err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, vaultFile))
	if !bytes.Equal(before, after) {
		t.Fatal("vault file changed")
	}
}

// TestUpgradesRunInOrder: data without a schema (the oldest layout) is
// brought up to SchemaVersion through every step.
func TestUpgradesRunInOrder(t *testing.T) {
	d := &Data{}
	if err := json.Unmarshal([]byte(`{"settings":{"confirm_delete":false}}`), d); err != nil {
		t.Fatal(err)
	}
	d.normalize()
	if d.Schema != SchemaVersion {
		t.Fatalf("schema = %d, want %d", d.Schema, SchemaVersion)
	}
	if !d.Settings.ConfirmDelete {
		t.Error("0 -> 1 step did not run")
	}
	for i, f := range upgrades {
		if f == nil {
			t.Errorf("upgrades[%d] is missing", i)
		}
	}
}

// TestFolderOrder: the order of the saved folders survives a merge with a device
// that knows them in another order.
func TestFolderOrder(t *testing.T) {
	d := NewData()
	for _, p := range []string{"/a", "/b", "/c"} {
		d.ToggleBookmark("h", p, p[1:])
	}
	d.ToggleBookmark("other", "/x", "x")
	names := func(d *Data) (out string) {
		for _, b := range d.Folders("h") {
			out += b.Name
		}
		return
	}
	if names(d) != "abc" {
		t.Fatal(names(d))
	}
	d.MoveBookmark(d.Folders("h")[2].ID, 0)
	d.MoveBookmark("gone", 0)
	d.MoveBookmark(d.Folders("h")[1].ID, 99)
	if names(d) != "cba" || len(d.Bookmarks) != 4 {
		t.Fatalf("%s, %d", names(d), len(d.Bookmarks))
	}
	d.Bookmarks[0], d.Bookmarks[2] = d.Bookmarks[2], d.Bookmarks[0]
	if names(d) != "cba" {
		t.Errorf("after a merge: %s", names(d))
	}
}
