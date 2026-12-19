package sysprefs

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

type portal struct{ scheme chan uint32 }

func (p portal) Read(ns, k string) (dbus.Variant, *dbus.Error) {
	v := <-p.scheme
	p.scheme <- v
	return dbus.MakeVariant(dbus.MakeVariant(v)), nil
}

// TestPortal runs Dark and WatchDark against a portal on a bus of its own.
func TestPortal(t *testing.T) {
	// No service folders: the bus would start the computer's own portal, which
	// then holds the name.
	conf := filepath.Join(t.TempDir(), "bus.conf")
	if err := os.WriteFile(conf, []byte(`<busconfig>
  <type>session</type>
  <listen>unix:tmpdir=/tmp</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>`), 0o600); err != nil {
		t.Fatal(err)
	}
	bus := exec.Command("dbus-daemon", "--config-file="+conf, "--nofork", "--print-address")
	out, err := bus.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.Start(); err != nil {
		t.Skip("no dbus-daemon:", err)
	}
	t.Cleanup(func() { bus.Process.Kill(); bus.Wait() })
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(addr))

	if Dark() {
		t.Error("dark without a portal")
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	p := portal{make(chan uint32, 1)}
	p.scheme <- 1
	conn.Export(p, portalPath, settings)
	if r, err := conn.RequestName(portalName, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatal(r, err)
	}
	if !Dark() {
		t.Error("light, but the portal says dark")
	}

	changed := make(chan struct{}, 16)
	go WatchDark(func() { changed <- struct{}{} })
	<-p.scheme
	p.scheme <- 2
	for end := time.After(5 * time.Second); ; {
		// Again until WatchDark listens.
		conn.Emit(portalPath, settings+".SettingChanged", namespace, key, dbus.MakeVariant(uint32(2)))
		select {
		case <-changed:
			if Dark() {
				t.Error("dark, but the portal says light")
			}
			return
		case <-time.After(20 * time.Millisecond):
		case <-end:
			t.Fatal("WatchDark saw no change")
		}
	}
}

func TestLanguages(t *testing.T) {
	for _, c := range []struct{ lcAll, messages, lang, language, want string }{
		{"", "", "ar_EG.UTF-8", "", "ar_EG"},
		{"", "", "en_US.UTF-8", "ar:en", "ar:en"},
		{"", "ar_SA.UTF-8", "en_US.UTF-8", "", "ar_SA"},
		{"C.UTF-8", "", "ar_EG.UTF-8", "ar", ""},
		{"", "", "", "ar", ""},
	} {
		t.Setenv("LC_ALL", c.lcAll)
		t.Setenv("LC_MESSAGES", c.messages)
		t.Setenv("LANG", c.lang)
		t.Setenv("LANGUAGE", c.language)
		if got := Languages(); got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
}

func TestPlistTags(t *testing.T) {
	if got := plistTags("(\n    \"ar-EG\",\n    \"en-US\"\n)\n"); got != "ar-EG,en-US" {
		t.Errorf("got %q", got)
	}
}
