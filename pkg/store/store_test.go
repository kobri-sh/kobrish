package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVaultRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if Exists(dir) {
		t.Fatal("vault should not exist yet")
	}
	v, err := Create(dir, "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	h := v.Data.PutHost(Host{Name: "prod-api", Addr: "10.0.0.12", User: "ubuntu", Auth: AuthPassword, Password: "pw"})
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, "wrong"); err != ErrWrongPassword {
		t.Fatalf("want ErrWrongPassword, got %v", err)
	}
	v2, err := Open(dir, "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	got, ok := v2.Data.Host(h.ID)
	if !ok || got.Password != "pw" || got.Port != 22 {
		t.Fatalf("host not restored: %+v", got)
	}
	if v2.Data.Settings.TermFontSize != 14 || !v2.Data.Settings.ConfirmDelete {
		t.Fatalf("defaults not applied: %+v", v2.Data.Settings)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, vaultFile))
	if containsBytes(raw, "10.0.0.12") || containsBytes(raw, "prod-api") {
		t.Fatal("vault file contains plaintext")
	}
}

func TestChangePassword(t *testing.T) {
	dir := t.TempDir()
	v, err := Create(dir, "old")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.ChangePassword("bad", "new"); err != ErrWrongPassword {
		t.Fatalf("want ErrWrongPassword, got %v", err)
	}
	if err := v.ChangePassword("old", "new"); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, "old"); err != ErrWrongPassword {
		t.Fatal("old password still works")
	}
	if _, err := Open(dir, "new"); err != nil {
		t.Fatal(err)
	}
}

func TestTamperDetected(t *testing.T) {
	dir := t.TempDir()
	if _, err := Create(dir, "pw"); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, vaultFile)
	raw, _ := os.ReadFile(p)
	raw[len(raw)-1] ^= 0xff
	os.WriteFile(p, raw, 0o600)
	if _, err := Open(dir, "pw"); err == nil {
		t.Fatal("tampered vault opened")
	}
}

func TestDeleteHostCascades(t *testing.T) {
	d := NewData()
	h := d.PutHost(Host{Addr: "a"})
	d.PutTunnel(Tunnel{HostID: h.ID, Kind: TunnelLocal})
	d.ToggleBookmark(h.ID, "/var", "var")
	d.DeleteHost(h.ID)
	if len(d.Hosts)+len(d.Tunnels)+len(d.Bookmarks) != 0 {
		t.Fatal("cascade delete failed")
	}
}

func TestPrefs(t *testing.T) {
	dir := t.TempDir()
	if p := LoadPrefs(dir); p.Language != "" {
		t.Fatal("unexpected default")
	}
	SavePrefs(dir, Prefs{}, Prefs{Language: "ar", Theme: "dark"})
	if p := LoadPrefs(dir); p.Language != "ar" || p.Theme != "dark" {
		t.Fatalf("got %+v", p)
	}
}

func containsBytes(b []byte, s string) bool {
	return len(s) > 0 && indexOf(b, []byte(s)) >= 0
}

func indexOf(b, sub []byte) int {
outer:
	for i := 0; i+len(sub) <= len(b); i++ {
		for j := range sub {
			if b[i+j] != sub[j] {
				continue outer
			}
		}
		return i
	}
	return -1
}
