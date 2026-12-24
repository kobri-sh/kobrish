// Package systemd lists the services of a Linux server and builds the
// commands that control them.
package systemd

import (
	"regexp"
	"slices"
	"strings"

	"github.com/kobri-sh/kobrish/pkg/sshx"
)

// NoSystemd is the exit status of ListCommand on a server without systemd.
const NoSystemd = 91

// ListCommand prints the services systemd has loaded and, after a line
// "@@files", those installed. Without the second list a service that was
// stopped and doesn't start with the server would be missing.
const ListCommand = `sh -c '[ -d /run/systemd/system ] || exit 91
export LC_ALL=C
systemctl list-units --type=service --all --no-legend --no-pager --plain --full
echo @@files
systemctl list-unit-files --type=service --no-legend --no-pager --full'`

// State is what a service does, from the user's point of view.
type State int

const (
	Failed State = iota
	Changing
	Running
	Done // did its work and ended well (oneshot)
	Stopped
)

// Service is one unit; Name has no ".service".
type Service struct {
	Name, Description string
	State             State
	Boot              bool // starts with the server
}

// Unit is the name systemctl knows it by.
func (s Service) Unit() string { return s.Name + ".service" }

// Parse reads the output of ListCommand: failed services first, then the
// running ones, each by name.
func Parse(out string) []Service {
	byName := map[string]*Service{}
	files := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "●"))
		if line == "@@files" {
			files = true
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		name, ok := strings.CutSuffix(f[0], ".service")
		if !ok || strings.HasSuffix(name, "@") { // a template can't run by itself
			continue
		}
		if files {
			switch f[1] {
			case "enabled", "enabled-runtime", "disabled", "indirect":
			default: // static, masked, alias, generated: not the user's to start
				continue
			}
			s := byName[name]
			if s == nil {
				s = &Service{Name: name, State: Stopped}
				byName[name] = s
			}
			s.Boot = strings.HasPrefix(f[1], "enabled")
			continue
		}
		if len(f) < 4 || f[1] != "loaded" && f[2] != "failed" {
			continue // mentioned by another unit, but not installed, or masked
		}
		byName[name] = &Service{Name: name, State: state(f[2], f[3]), Description: strings.Join(f[4:], " ")}
	}
	list := make([]Service, 0, len(byName))
	for _, s := range byName {
		list = append(list, *s)
	}
	slices.SortFunc(list, func(a, b Service) int {
		if a.State != b.State {
			return int(a.State) - int(b.State)
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return list
}

func state(active, sub string) State {
	switch active {
	case "failed":
		return Failed
	case "active", "reloading":
		if sub == "exited" {
			return Done
		}
		return Running
	case "activating", "deactivating", "maintenance", "refreshing":
		return Changing
	}
	return Stopped
}

// Script does $1 (start, stop or restart) to the unit $2, as root.
const Script = `systemctl --no-ask-password "$1" -- "$2" 2>&1`

// lifelines are services that carry the connection to a server itself.
var lifelines = regexp.MustCompile(`^(ssh|sshd|dropbear|networking|network|NetworkManager|systemd-networkd|wpa_supplicant|dhcpcd|` +
	`netplan.*|tailscaled|zerotier-one|cloudflared|openvpn.*|wg-quick@.*|strongswan.*|firewalld|ufw|nftables|iptables)(@.*)?$`)

// Lifeline reports whether stopping the service may cut the user off from the
// server.
func (s Service) Lifeline() bool { return lifelines.MatchString(s.Name) }

// LogLines is how much of a service's log is read.
const LogLines = "200"

// LogScript prints the end of the log of the unit $1, with what journalctl
// says about entries it may not show.
const LogScript = `export LC_ALL=C; journalctl -u "$1" -n ` + LogLines + ` --no-pager -o short-iso 2>&1`

// LogCommand is LogScript for a plain command.
func LogCommand(unit string) string {
	return "sh -c " + sshx.ShellQuote(LogScript) + " kobrish " + sshx.ShellQuote(unit)
}

// ParseLog splits a log into lines and reports whether journalctl hid some, or
// all, since only root and some groups may read them.
func ParseLog(out string) (lines []string, hidden bool) {
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		switch {
		case strings.Contains(l, "not seeing messages from other users"),
			strings.Contains(l, "insufficient permissions"),
			strings.Contains(l, "No journal files were opened"):
			hidden = true
			continue
		case strings.HasPrefix(l, "      ") && strings.Contains(l, "can see all messages"),
			strings.HasPrefix(l, "      Pass -q to turn off"),
			strings.HasPrefix(l, "      Users in groups"),
			strings.HasPrefix(l, "-- "), l == "":
			continue
		}
		lines = append(lines, clean(l))
	}
	return lines, hidden
}

var escapes = regexp.MustCompile("\x1b(\\[[0-9;?]*[ -/]*[@-~]|\\][^\x07\x1b]*(\x07|\x1b\\\\)|.)")

// clean drops colours and other control characters a program wrote.
func clean(l string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, escapes.ReplaceAllString(l, ""))
}

var plain = regexp.MustCompile(`^[A-Za-z0-9@._:+-]+$`)

// FollowCommand is typed into a terminal to watch the log grow.
func FollowCommand(unit string, root bool) string {
	if !plain.MatchString(unit) {
		unit = sshx.ShellQuote(unit)
	}
	cmd := "journalctl -f -n 50 -u " + unit
	if root {
		cmd = "sudo " + cmd
	}
	return cmd
}
