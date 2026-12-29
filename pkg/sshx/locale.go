package sshx

import (
	"context"
	"os"
	"strings"
	"time"
)

const defaultLang = "C.UTF-8"

// lang is the LANG a shell is opened with: one with UTF-8 that the server has.
// With a name it doesn't know, bash falls back to plain ASCII and takes the
// bytes of Arabic letters for commands, so nothing is shown while typing. Older
// servers (CentOS 7 for one) have no C.UTF-8. The server is asked once per
// connection, and only an OpenSSH one: routers and the like may end the
// connection after a command.
func (c *Conn) lang() string {
	c.langOnce.Do(func() {
		c.langName = defaultLang
		if !strings.Contains(string(c.Client.ServerVersion()), "OpenSSH") {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if out, err := c.Run(ctx, "locale -a 2>/dev/null"); err == nil {
			c.langName = pickLang(string(out), os.Getenv("LANG"))
		}
	})
	return c.langName
}

// pickLang chooses from what "locale -a" printed: C.UTF-8, else the language of
// this computer, else English, else any other with UTF-8.
func pickLang(list, own string) string {
	norm := func(s string) string { return strings.ReplaceAll(strings.ToLower(s), "-", "") }
	own = norm(own)
	best, rank := defaultLang, 0
	for _, name := range strings.Fields(list) {
		n, r := norm(name), 0
		switch {
		case !strings.HasSuffix(n, ".utf8") || len(name) > 40:
		case n == "c.utf8":
			r = 5
		case n == own:
			r = 4
		case n == "en_us.utf8":
			r = 3
		case strings.HasPrefix(n, "en_"):
			r = 2
		default:
			r = 1
		}
		if r > rank {
			best, rank = name, r
		}
	}
	return best
}
