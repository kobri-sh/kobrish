package ui

import (
	"context"
	"strings"
	"unicode"

	"gioui.org/layout"

	"github.com/charmbracelet/x/ansi"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx"
)

// Running a command on several servers. It has no terminal and gets no input, so
// one that asks for something ends instead of waiting. Commands and what they
// write are kept in memory only.

const (
	fewLines  = 8 // shown of an output at first
	mostLines = 200
	// kept of each output, less when there are many servers
	keepOutput     = 64 << 10
	keepOutputMany = 8 << 10
	manyServers    = 100
)

func runWork(cmd string, servers int) func(context.Context, *fleetRow, *sshx.Conn) (fleetResult, error) {
	keep := keepOutput
	if servers > manyServers {
		keep = keepOutputMany
	}
	return func(ctx context.Context, _ *fleetRow, conn *sshx.Conn) (fleetResult, error) {
		o, err := conn.Output(ctx, cmd, keep)
		return fleetResult{out: cleanOutput(o.Text), cut: o.Cut, code: o.Code, hasOut: err == nil || len(o.Text) > 0}, err
	}
}

// cleanOutput makes what a server wrote safe to show: no colours or cursor
// movements, and nothing that hides or reorders text.
func cleanOutput(b []byte) string {
	s := ansi.Strip(strings.ToValidUTF8(string(b), "\uFFFD"))
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(strings.TrimRight(s, "\r\n \t"), "\n")
	for i, l := range lines {
		if k := strings.LastIndexByte(strings.TrimRight(l, "\r"), '\r'); k >= 0 { // a progress line: its last state
			l = l[k+1:]
		}
		lines[i] = strings.Map(func(r rune) rune {
			switch {
			case r == '\t':
				return r
			case r == '\r':
				return -1
			case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
				return '\uFFFD'
			}
			return r
		}, l)
	}
	return strings.Join(lines, "\n")
}

// lastLines returns the last n lines of s, long ones cut.
func lastLines(s string, n int) (shown string, more bool) {
	const wide = 400
	at := len(s)
	for range n {
		if at = strings.LastIndexByte(s[:at], '\n'); at < 0 {
			break
		}
	}
	lines := strings.Split(s[at+1:], "\n")
	for i, l := range lines {
		if len(l) > wide {
			if r := []rune(l); len(r) > wide {
				l = string(r[:wide]) + "…"
			}
		}
		lines[i] = strings.ReplaceAll(l, "\t", "    ")
	}
	return strings.Join(lines, "\n"), at >= 0
}

func outputBox(gtx C, u *UI, r *fleetRow, res fleetResult) D {
	th := u.th
	if r.click.Clicked(gtx) {
		r.open = !r.open
	}
	if r.copyBtn.Clicked(gtx) {
		u.copyText(gtx, res.out)
	}
	if res.out == "" {
		return th.Inset(0, 8, 4, 48).Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, i18n.T("many.noout"), th.P.TextMuted, false) })
	}
	n := fewLines
	if r.open {
		n = mostLines
	}
	text, more := lastLines(res.out, n)
	return th.Row(gtx, layout.Start,
		flexed(1, func(gtx C) D {
			return func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return box(gtx, 10, th.P.SurfaceAlt, th.P.Border, func(gtx C) D {
					return layout.UniformInset(10).Layout(gtx, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D {
								switch {
								case !more && !res.cut:
									return D{}
								case more && !r.open:
									gtx.Constraints.Min.X = 0
									return th.Inset(0, 0, 6, 0).Layout(gtx, func(gtx C) D {
										return smallButton(gtx, th, &r.click, icUnfoldAll, i18n.T("many.allout"), th.P.Primary)
									})
								}
								return th.Text(gtx, 12, i18n.T("many.cut"), th.P.TextMuted, false)
							}),
							rigid(func(gtx C) D {
								gtx.Locale = ltrLocale
								return monoWrap(gtx, th, text, th.P.Text)
							}),
						)
					})
				})
			}(gtx)
		}),
		rigid(func(gtx C) D {
			return tipButton(gtx, th, &r.copyBtn, icCopy, 20, 40, th.P.TextSec, i18n.T("many.copy"))
		}),
	)
}

// text is all results, to copy.
func (f *fleet) text() string {
	var b strings.Builder
	for _, p := range f.parts {
		if len(f.parts) > 1 {
			b.WriteString("$ " + p.cmd + "\n\n")
		}
		for _, r := range p.rows {
			_, res, _ := r.get()
			b.WriteString("== " + r.host.Title() + " (" + r.host.Label() + ") ==\n")
			switch {
			case res.err != nil:
				b.WriteString(severalErr(res.err) + "\n")
			case res.code != 0:
				b.WriteString(i18n.F("many.st.code", res.code) + "\n")
			}
			if res.out != "" {
				b.WriteString(res.out + "\n")
			}
			b.WriteString("\n")
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}
