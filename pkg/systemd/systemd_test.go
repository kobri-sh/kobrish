package systemd

import (
	"slices"
	"testing"
)

const sample = `  cron.service                  loaded    active   running Regular background program processing daemon
● nginx.service                 loaded    failed   failed  A high performance web server
gone.service                    not-found failed   failed  gone.service
apparmor.service                loaded    active   exited  Load AppArmor profiles
auditd.service                  not-found inactive dead    auditd.service
getty@tty1.service              loaded    active   running Getty on tty1
backup.service                  loaded    activating start Nightly backup
ssh.service                     loaded    active   running OpenBSD Secure Shell server
@@files
cron.service                    enabled  enabled
getty@.service                  enabled  enabled
postgresql.service              disabled enabled
dbus.service                    static   -
nginx.service                   enabled  enabled
rc.service                      masked   enabled
`

func TestParse(t *testing.T) {
	var got []string
	for _, s := range Parse(sample) {
		boot := ""
		if s.Boot {
			boot = "+"
		}
		got = append(got, boot+s.Name)
	}
	want := []string{"gone", "+nginx", "backup", "+cron", "getty@tty1", "ssh", "apparmor", "postgresql"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if s := Parse(sample)[1]; s.State != Failed || s.Description != "A high performance web server" || s.Unit() != "nginx.service" {
		t.Fatalf("%+v", s)
	}
	if len(Parse("")) != 0 {
		t.Fatal("services out of nothing")
	}
}

func TestLifeline(t *testing.T) {
	for name, want := range map[string]bool{"ssh": true, "sshd": true, "wg-quick@wg0": true, "openvpn@office": true,
		"NetworkManager": true, "nginx": false, "sshguard": false, "network-check": false} {
		if (Service{Name: name}).Lifeline() != want {
			t.Errorf("%s: want %v", name, want)
		}
	}
}

func TestParseLog(t *testing.T) {
	lines, hidden := ParseLog("Hint: You are currently not seeing messages from other users and the system.\n" +
		"      Users in groups 'adm', 'systemd-journal' can see all messages.\n      Pass -q to turn off this notice.\n" +
		"-- Journal begins at Mon 2026-01-05. --\n" +
		"2026-01-05T10:00:00+0000 web nginx[1]: \x1b[31mfailed\x1b[0m\tbadly\x07\n")
	if !hidden || !slices.Equal(lines, []string{"2026-01-05T10:00:00+0000 web nginx[1]: failed badly"}) {
		t.Fatalf("%q, hidden %v", lines, hidden)
	}
	if lines, hidden := ParseLog("-- No entries --\n"); len(lines) != 0 || hidden {
		t.Fatalf("%q, %v", lines, hidden)
	}
}
