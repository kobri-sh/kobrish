package term

import (
	"io"
	"strings"
	"testing"
	"time"
)

func TestOnlyWatches(t *testing.T) {
	for _, c := range []string{
		"tail -f /var/log/syslog", "tail -n 100 -F a.log b.log", "sudo tail -f /var/log/auth.log", "journalctl -u nginx -f",
		"journalctl --since=today --follow", "docker logs -f web", "docker compose -f prod.yml logs -f web", "docker-compose logs -f",
		"kubectl -n shop logs -f pod/web", "htop", "top", "dmesg -w", "tail -f 'my file.log'", "tail -f x.log | grep -i error", "less +F x.log",
	} {
		if !OnlyWatches(c) {
			t.Errorf("%q should run again by itself", c)
		}
	}
	for _, c := range []string{
		"", "|", "rm -rf x", "apt upgrade", "tail -f x; rm y", "tail -f x && reboot", "tail x > y", "tail $(rm x)", "tail `rm x`", "tail -f x &",
		"tail -f x | tee y", "tail -f x | sh", "tail -f x | xargs rm", "tail -f x || reboot", "journalctl --vacuum-size=1M", "journalctl --rotate",
		"dmesg", "dmesg -C", "dmesg -c", "docker rm -f logs", "docker exec web logs", "docker compose down", "docker compose up logs", "kubectl delete pod logs",
		"kubectl exec logs", "watch rm x", "vim x", "./tail -f x", "sudo -u bob rm logs", "sudo rm tail", "less -o out x", "less +!rm x", "FOO=1 tail x",
		"tail -f x\nrm y", "tail -f !$", "tail -f {a,b}", "sudo", "ssh host tail -f x", "tail -f x \\",
	} {
		if OnlyWatches(c) {
			t.Errorf("%q must not run by itself", c)
		}
	}
}

// TestLeftOff follows what shells print around prompts and commands.
func TestLeftOff(t *testing.T) {
	const on, off = "\x1b[?2004h", "\x1b[?2004l"
	bash := func(prompt, cmd string) []string { return []string{on + prompt, cmd, "\r\n" + off + "\r"} }
	zsh := func(prompt, cmd string) []string { return []string{on + prompt, cmd, off + "\r\r\n"} }
	// Typed while the last command still ran: the prompt and all of it at once.
	ahead := func(prompt, cmd string) []string { return []string{on + prompt + cmd + "\r\n" + off + "\r"} }
	const p = "me@web:~/logs$ "
	long := "tail -f /var/log/" + strings.Repeat("long/", 20) + "x"
	cat := func(parts ...[]string) (out []string) {
		for _, p := range parts {
			out = append(out, p...)
		}
		return
	}
	for _, c := range []struct {
		name     string
		out      []string // what arrives; a key goes out after each part that ends in a prompt
		cmd, dir string
	}{
		{"bash", bash(p, "tail -f x"), "tail -f x", "~/logs"},
		{"zsh", zsh(p, "tail -f x"), "tail -f x", "~/logs"},
		{"output", cat(bash(p, "tail -f x"), []string{"line\r\nline\r\n"}), "tail -f x", "~/logs"},
		{"wrapped", bash(p, long), long, "~/logs"},
		{"ended", cat(bash(p, "make"), []string{"ok\r\n" + on + p}), "", "~/logs"},
		{"another folder", cat(bash(p, "cd /srv"), bash("me@web:/srv$ ", "./run x")), "./run x", "/srv"},
		{"enter alone", bash(p, ""), "", "~/logs"},
		{"vim", cat(bash(p, "vim a"), []string{"\x1b[?1049h" + on + "text"}), "vim a", "~/logs"},
		{"after vim", cat(bash(p, "vim a"), []string{"\x1b[?1049h" + on + "text", off + "\x1b[?1049l" + on + p}), "", "~/logs"},
		{"ssh", cat(bash(p, "ssh db"), []string{on + "me@db:~$ "}), "ssh db", "~/logs"},
		{"inside ssh", cat(bash(p, "ssh db"), bash("me@db:/etc$ ", "rm y")), "ssh db", "~/logs"},
		{"back from ssh", cat(bash(p, "ssh db"), bash("me@db:/etc$ ", "exit"), bash(p, "htop")), "htop", "~/logs"},
		{"mysql", cat(bash(p, "mysql"), bash("mysql> ", "drop table x")), "mysql", "~/logs"},
		{"plain prompt", bash("% ", "tail -f x"), "tail -f x", ""},
		{"plain prompt, ssh", cat(bash("% ", "ssh db"), bash("% ", "rm y")), "", ""},
		{"continued line", cat(bash(p, "for i in 1 2"), bash("> ", "do sleep 9")), "for i in 1 2", "~/logs"},
		{"right prompt", []string{on + p + "\x1b7\x1b[70G12:05\x1b8", "tail -f x", off + "\r\r\n"}, "tail -f x", "~/logs"},
		{"no marks", []string{p, "tail -f x", "\r\n"}, "", ""},
		{"title", cat([]string{"\x1b]0;me@web: /opt/app\a"}, bash("me@web$ ", "./run")), "./run", "/opt/app"},
		{"cut-off folder", bash("me@web:~/.../x$ ", "./run"), "./run", ""},
		{"typed ahead", cat(bash(p, "clear"), ahead(p, "tail -f x")), "tail -f x", "~/logs"},
		{"typed ahead of cd", cat(bash(p, "cd /srv"), ahead("me@web:/srv$ ", "tail -f x")), "tail -f x", "/srv"},
		{"typed ahead, ssh", cat(bash(p, "ssh db"), ahead("me@db:~$ ", "tail -f x")), "", "~/logs"},
		{"typed ahead, su", cat(bash(p, "make"), ahead("root@web:~# ", "tail -f x")), "", "~/logs"},
	} {
		r, w := io.Pipe()
		tm := New(r, io.Discard, nil, nil, 100)
		for _, part := range c.out {
			io.WriteString(w, part)
			io.WriteString(w, "") // the part above has been read, but perhaps not drawn
			time.Sleep(5 * time.Millisecond)
			if tm.Untouched() {
				tm.SendText("k")
			}
		}
		if cmd, dir := tm.LeftOff(); cmd != c.cmd || dir != c.dir {
			t.Errorf("%s: %q in %q, want %q in %q", c.name, cmd, dir, c.cmd, c.dir)
		}
		w.Close()
	}
}

// TestIdle: a command may be typed for the user only at an empty prompt of the
// shell itself.
func TestIdle(t *testing.T) {
	const on, off, p = "\x1b[?2004h", "\x1b[?2004l", "me@web:~/logs$ "
	ran := func(prompt, cmd string) string { return on + prompt + "|" + cmd + "\r\n" + off + "\r|" }
	for _, c := range []struct {
		name, out string // a key goes out at each |
		idle      bool
		dir       string
	}{
		{"prompt", on + p, true, "~/logs"},
		{"after a command", ran(p, "make") + "ok\r\n" + on + p, true, "~/logs"},
		{"half typed", on + p + "|rm -rf ", false, ""},
		{"typed and erased", on + p + "|a\b \b", true, "~/logs"},
		{"cursor moved back", on + p + "|abc\b\b\b", false, ""},
		{"running", ran(p, "tail -f x") + "line\r\n", false, ""},
		{"mysql", ran(p, "mysql") + on + "mysql> ", false, ""},
		{"inside ssh", ran(p, "ssh db") + on + "me@db:~$ ", false, ""},
		{"vim", ran(p, "vim a") + "\x1b[?1049h" + on + "text", false, ""},
		{"continued line", ran(p, "for i in 1 2") + on + "> ", false, ""},
		{"plain prompt", on + "% ", false, ""},
		{"no marks", p, false, ""},
	} {
		r, w := io.Pipe()
		tm := New(r, io.Discard, nil, nil, 100)
		for i, part := range strings.Split(c.out, "|") {
			if i > 0 {
				tm.SendText("k")
			}
			io.WriteString(w, part)
			io.WriteString(w, "")
			time.Sleep(5 * time.Millisecond)
		}
		was := tm.Untouched()
		if dir, ok := tm.Idle(); ok != c.idle || dir != c.dir {
			t.Errorf("%s: idle %v in %q, want %v in %q", c.name, ok, dir, c.idle, c.dir)
		}
		tm.LeftOff()
		if tm.Untouched() != was {
			t.Errorf("%s: looking changed Untouched", c.name)
		}
		w.Close()
	}
}
