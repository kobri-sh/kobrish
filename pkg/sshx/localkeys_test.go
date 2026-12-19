package sshx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindLocalKeys(t *testing.T) {
	dir := t.TempDir()
	priv, info, err := GenerateKey(KeyEd25519, "me@laptop")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("id_ed25519", priv)
	write("id_ed25519.pub", info.Authorized+"\n")
	write("work_key", priv) // no .pub
	write("config", "Host x\n")
	write("known_hosts", "x ssh-ed25519 AAAA\n")
	write("notes.txt", "hello")
	os.Mkdir(filepath.Join(dir, "sub"), 0o700)

	got := FindLocalKeys(dir)
	if len(got) != 2 || got[0].Name != "id_ed25519" || got[1].Name != "work_key" {
		t.Fatalf("got %+v", got)
	}
	if got[0].Fingerprint != info.Fingerprint || got[0].Type != "ssh-ed25519" {
		t.Errorf("fingerprint from .pub: %+v, want %s", got[0], info.Fingerprint)
	}
	if got[1].Fingerprint != "" {
		t.Errorf("key without .pub should have no fingerprint: %+v", got[1])
	}
	if FindLocalKeys(filepath.Join(dir, "missing")) != nil {
		t.Error("missing folder should give no keys")
	}
}
