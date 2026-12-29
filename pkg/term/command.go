package term

import (
	"regexp"
	"slices"
	"strings"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
)

// Which command a terminal is running, so that it can go on after a reconnect.
// Nothing is asked of the server and nothing is kept outside of memory: shells
// turn on bracketed paste while a command is typed and off when it starts, so
// what stands behind the prompt on the screen at that moment is the command.
// Passwords aren't echoed, so they can't be read this way.
//
// A prompt that comes while the command still runs is one of a shell or program
// inside it (ssh, sudo -i, mysql). What is typed there is not followed: after a
// reconnect it would run on the outer server.
type cmdTrack struct {
	atPrompt bool   // a command is being typed
	known    bool   // prompt was read for this line
	prompt   string // text before the command
	side     bool   // there is text at the right too (zsh's RPROMPT)

	last    string // the last command started, "" if unknown
	base    string // the prompt it was typed at
	dir     string // and the folder, "" if unknown, "~/x" below the home folder
	running bool
	nested  bool // the prompt belongs to a program last started
	unsure  bool // that can't be told: nothing is known from here on
}

// userAtHost finds the part of a prompt that says where it is.
var userAtHost = regexp.MustCompile(`[\w.-]+@[\w.-]+`)

// promptDir finds the folder in "user@host:~/x$ ", as Debian and Ubuntu show it,
// and in the window title "user@host: ~/x" (Fedora has no space).
var promptDir = regexp.MustCompile(`[\w.-]+@[\w.-]+: ?([~/][^$#%>]*?) ?[$#%>]? ?$`)

// anyPrompt is such a prompt at the start of a line that a command follows.
var anyPrompt = regexp.MustCompile(`^\[?[\w.-]+@[\w.-]+[: ][^$#%>]*[$#%>] `)

// opensShell reports whether the command starts another shell or a program with
// a prompt, going by its name.
func opensShell(cmd string) bool {
	f := strings.Fields(cmd)
	if len(f) > 0 && f[0] == "sudo" {
		if slices.ContainsFunc(f[1:], func(a string) bool { return a == "-i" || a == "-s" || a == "su" }) {
			return true
		}
		f = f[1:]
	}
	if len(f) == 0 {
		return false
	}
	switch name := f[0][strings.LastIndexByte(f[0], '/')+1:]; name {
	case "ssh", "mosh", "telnet", "su", "doas", "bash", "sh", "zsh", "fish", "dash", "ksh", "tmux", "screen",
		"chroot", "nsenter", "machinectl", "newgrp", "mysql", "mariadb", "psql", "sqlite3", "redis-cli", "mongosh", "gdb", "ftp", "sftp":
		return true
	case "docker", "podman", "kubectl", "lxc", "docker-compose":
		return slices.ContainsFunc(f[1:], func(a string) bool { return a == "exec" || a == "run" || a == "attach" || a == "shell" })
	case "python", "python3", "node", "irb", "php", "ipython":
		return len(f) == 1
	}
	return false
}

// enter notes the prompt that is on the screen now.
func (c *cmdTrack) enter(prompt string, side bool) {
	c.known, c.side = true, side
	if strings.TrimSpace(prompt) == "" {
		prompt = "" // not shown yet: the command can't be told from it
	}
	at, was := userAtHost.FindString(prompt), userAtHost.FindString(c.base)
	if c.running {
		switch {
		case was != "":
			c.nested = at != was
		case c.nested:
			c.nested = prompt != c.base
		case opensShell(c.last):
			c.nested = true
			c.unsure = prompt == c.base // the inner prompt, or the command ended
		}
	}
	if !c.nested {
		c.running, c.prompt = false, prompt
	}
}

// ahead finds the prompt in line when the command was typed before it was shown,
// while the last one still ran: it is the same as before, or that of the same
// user on the same server in another folder.
func (c *cmdTrack) ahead(line string) {
	if c.prompt == "" || opensShell(c.last) {
		return
	}
	if at := userAtHost.FindString(c.prompt); !strings.HasPrefix(line, c.prompt) && at != "" {
		p := anyPrompt.FindString(line)
		if userAtHost.FindString(p) != at {
			return
		}
		c.prompt = p
	}
	c.known = true
}

// start notes the command on line, which has just been accepted.
func (c *cmdTrack) start(line string, dir func(prompt string) string) {
	c.atPrompt = false
	if c.nested {
		return
	}
	if !c.known && !c.unsure {
		c.ahead(line)
	}
	c.last, c.running, c.base = "", true, c.prompt
	c.dir = dir(c.prompt)
	if !c.known || c.prompt == "" || !strings.HasPrefix(line, c.prompt) {
		return
	}
	cmd := strings.TrimSpace(line[len(c.prompt):])
	if c.side {
		if i := strings.LastIndex(cmd, "   "); i >= 0 {
			cmd = strings.TrimSpace(cmd[:i])
		} else {
			cmd = strings.TrimSpace(cmd)
		}
	}
	c.last, c.running = cmd, cmd != ""
}

// promptOn runs inside cvt's Write, when a program asks for bracketed paste.
func (t *Terminal) promptOn() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.altOn {
		return // vim and the like do it too
	}
	t.track.atPrompt, t.track.known = true, false
	t.unread.Store(true)
	t.prompts.Add(1)
}

// promptOff runs inside cvt's Write, when a command starts.
func (t *Terminal) promptOff() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.unread.Store(false)
	if !t.track.atPrompt {
		return
	}
	e := t.emu.Emulator
	pos := e.CursorPosition()
	line, top := lineAt(e, pos.Y)
	if p := t.track.prompt; p != "" && !strings.HasPrefix(line, p) && top > 0 {
		line, _ = lineAt(e, top-1) // bash has gone to the next line already
	}
	t.track.start(line, t.dirAt)
}

// dirAt is the folder the shell with this prompt is in: as it reports it, or as
// the prompt or the title show it. Call it with t.mu held.
func (t *Terminal) dirAt(prompt string) string {
	if t.cwd != "" {
		return t.cwd
	}
	for _, s := range []string{prompt, t.title} {
		m := promptDir.FindStringSubmatch(s)
		if m == nil || strings.Contains(m[1], "...") || strings.Contains(m[1], "…") {
			continue // shortened
		}
		if userAtHost.FindString(s) == userAtHost.FindString(prompt) {
			return m[1]
		}
	}
	return ""
}

// notePrompt reads the prompt before the first key of a command goes out.
func (t *Terminal) notePrompt() {
	if t.unread.CompareAndSwap(true, false) {
		t.readPrompt(true)
	}
}

// readPrompt notes the prompt on the screen. Read while nobody typed yet, one
// that isn't there is left for later.
func (t *Terminal) readPrompt(typed bool) {
	t.emu.Locked(func(e *cvt.Emulator) {
		t.mu.Lock()
		defer t.mu.Unlock()
		if !t.track.atPrompt {
			return
		}
		before, right := aroundCursor(e)
		if typed || strings.TrimSpace(before) != "" {
			t.track.enter(before, right != "")
		}
	})
}

// LeftOff is what the terminal was doing when its connection ended: the command
// that was running, "" at a prompt or if it isn't known, and the folder it is
// in, which can start with "~" ("" if unknown).
//
// It only looks, as it is asked now and then: Untouched stays as it is, or a
// command that is about to be typed after a reconnect would be taken for unwanted.
func (t *Terminal) LeftOff() (cmd, dir string) {
	t.mu.Lock()
	read := t.track.atPrompt && !t.track.known && t.unread.Load()
	t.mu.Unlock()
	if read { // once for each prompt: it unpacks the screen of a terminal at rest
		t.readPrompt(false)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := &t.track
	switch {
	case c.unsure:
		return "", c.dir
	case c.running:
		return c.last, c.dir
	case c.atPrompt:
		return "", t.dirAt(c.prompt)
	}
	return "", c.dir
}

// Idle reports that the shell itself, not a program or another shell in it, waits
// at a prompt where nothing is typed, so that a command can be typed for the
// user. dir is its folder, as for LeftOff. When in doubt it isn't idle. It only
// looks: Untouched stays as it is.
func (t *Terminal) Idle() (dir string, ok bool) {
	t.emu.Locked(func(e *cvt.Emulator) {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.altOn || t.closed.Load() {
			return
		}
		c := t.track
		before, right := aroundCursor(e)
		if c.atPrompt && !c.known {
			if !t.unread.Load() {
				return
			}
			c.enter(before, right != "")
		}
		if !c.atPrompt || c.nested || c.unsure || c.running || right != "" ||
			userAtHost.FindString(c.prompt) == "" || before != c.prompt {
			return
		}
		dir, ok = t.dirAt(c.prompt), true
	})
	return dir, ok
}

// aroundCursor is the text of the line before the cursor and after it.
func aroundCursor(e *cvt.Emulator) (before, right string) {
	pos := e.CursorPosition()
	_, top := lineAt(e, pos.Y)
	var b strings.Builder
	for y := top; y < pos.Y; y++ {
		b.WriteString(rowText(e, y, e.Width()))
	}
	row := rowText(e, pos.Y, pos.X)
	b.WriteString(row)
	return b.String(), strings.TrimSpace(strings.TrimPrefix(rowText(e, pos.Y, e.Width()), row))
}

// Prompts counts the prompts shown so far. Shells that don't mark them stay at 0.
func (t *Terminal) Prompts() int64 { return t.prompts.Load() }

// Untouched reports that a prompt is waiting and nothing was typed at it.
func (t *Terminal) Untouched() bool { return t.unread.Load() }

// lineAt is the text of the line that row y is part of, and its first row.
func lineAt(e *cvt.Emulator, y int) (string, int) {
	w := e.Width()
	goesOn := func(y int) bool {
		c := e.CellAt(w-1, y)
		if c == nil {
			return false
		}
		on, _ := cvt.CellWrapped(c)
		return on
	}
	top := y
	for top > 0 && goesOn(top-1) {
		top--
	}
	var b strings.Builder
	for y := top; ; y++ {
		b.WriteString(rowText(e, y, w))
		if y+1 >= e.Height() || !goesOn(y) {
			return b.String(), top
		}
	}
}

// rowText is the text of a row before column x1.
func rowText(e *cvt.Emulator, y, x1 int) string {
	var b strings.Builder
	for x := 0; x < x1; x++ {
		b.WriteString(plainText(e.CellAt(x, y)))
	}
	return b.String()
}

func plainText(c *uv.Cell) string {
	if c != nil && c.Content == "" && c.Width == 0 {
		return "" // trailing half of a wide character
	}
	return cellText(c)
}

// OnlyWatches reports whether cmd does nothing but show something, like
// "tail -f x": it may run again without asking. It knows a few commands and
// options and says no to everything else, and to all that a shell could read
// as more than one plain command.
func OnlyWatches(cmd string) bool {
	parts := strings.Split(cmd, "|")
	if !watches(strings.Fields(parts[0]), parts[0]) {
		return false
	}
	for _, p := range parts[1:] {
		f := strings.Fields(p)
		if len(f) == 0 || !plain(p) || !slices.Contains([]string{"grep", "egrep", "fgrep", "zgrep", "jq", "cut", "ccze"}, f[0]) {
			return false
		}
	}
	return true
}

// plain reports that s has nothing special to a shell but quotes and file name
// patterns.
func plain(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool {
		return r < ' ' || strings.ContainsRune("$`\\;&|<>(){}!#^", r)
	})
}

func watches(f []string, s string) bool {
	if !plain(s) {
		return false
	}
	if len(f) > 0 && f[0] == "sudo" {
		f = f[1:]
	}
	if len(f) == 0 {
		return false
	}
	args := f[1:]
	// verb is the first argument that isn't an option or the value of one.
	verb := func(args []string, valued ...string) (string, []string) {
		for i := 0; i < len(args); i++ {
			if !strings.HasPrefix(args[i], "-") {
				return args[i], args[i+1:]
			}
			if slices.Contains(valued, args[i]) {
				i++
			}
		}
		return "", nil
	}
	compose := func(args []string) bool {
		v, _ := verb(args, "-f", "--file", "-p", "--project-name", "--env-file", "--profile")
		return v == "logs" || v == "stats" || v == "top" || v == "ps"
	}
	switch f[0] {
	case "tail", "top", "htop", "btop", "ping", "vmstat", "iostat", "less":
		return !slices.ContainsFunc(args, func(a string) bool { return f[0] == "less" && (strings.HasPrefix(a, "+") && a != "+F" || logsTo(a)) })
	case "journalctl":
		return !slices.ContainsFunc(args, func(a string) bool {
			name, _, _ := strings.Cut(a, "=")
			return strings.HasPrefix(name, "--") && !slices.Contains([]string{"--follow", "--unit", "--user-unit", "--since", "--until",
				"--lines", "--output", "--priority", "--no-pager", "--user", "--system", "--boot", "--identifier", "--grep",
				"--dmesg", "--no-tail", "--all", "--utc", "--no-hostname", "--reverse", "--quiet"}, name)
		})
	case "dmesg":
		return len(args) > 0 && !slices.ContainsFunc(args, func(a string) bool {
			return !slices.Contains([]string{"-w", "-W", "-H", "-T", "-wH", "-Hw", "-wT", "-Tw", "--follow", "--human", "--ctime"}, a)
		})
	case "docker", "podman":
		v, rest := verb(args, "-H", "--host", "-c", "--context", "-l", "--log-level")
		if v == "compose" {
			return compose(rest)
		}
		return v == "logs" || v == "stats" || v == "events"
	case "docker-compose":
		return compose(args)
	case "kubectl":
		v, _ := verb(args, "-n", "--namespace", "--context", "--cluster", "--kubeconfig", "--user", "-s", "--server")
		return v == "logs" || v == "get" || v == "top"
	}
	return false
}

// logsTo reports an option of less that writes a file or runs keys.
func logsTo(a string) bool {
	if strings.HasPrefix(a, "--") {
		return true
	}
	return strings.HasPrefix(a, "-") && strings.ContainsAny(a, "oOkT")
}
