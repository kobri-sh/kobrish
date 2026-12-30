package ui

import (
	"cmp"
	"slices"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// fewKeys is up to how many keys are found by looking; more get a search.
const fewKeys = 8

// keysFor lists the saved keys that match query, by name.
func (u *UI) keysFor(query string) []store.Key {
	type named struct {
		name string
		k    store.Key
	}
	var found []named
	for _, k := range u.data.Keys {
		if query == "" || containsFold(k.Name, query) || containsFold(k.Type, query) || containsFold(k.Fingerprint, query) {
			found = append(found, named{lower(k.Name), k})
		}
	}
	slices.SortStableFunc(found, func(a, b named) int { return cmp.Compare(a.name, b.name) })
	out := make([]store.Key, len(found))
	for i, f := range found {
		out[i] = f.k
	}
	return out
}

// keyUses counts the servers that sign in with each key.
func (u *UI) keyUses() map[string]int {
	n := map[string]int{}
	for _, h := range u.data.Hosts {
		if h.Auth == store.AuthKey && h.KeyID != "" {
			n[h.KeyID]++
		}
	}
	return n
}

func keyUse(n int) string {
	if n == 0 {
		return i18n.T("keys.unused")
	}
	return i18n.Plural("keys.used", n)
}

// keyRow shows the key chosen in the server form; a click opens pickKey. The
// form stays as short with many keys as with one.
func (u *UI) keyRow(gtx C, click *widget.Clickable, id string) D {
	th := u.th
	k, ok := u.data.Key(id)
	return pressable(gtx, th, click, 12, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return box(gtx, 12, th.P.Surface, th.P.Border, func(gtx C) D {
			return th.Inset(10, 12, 10, 14).Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.Y = gtx.Dp(36)
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return drawIcon(gtx, icKey, 20, th.P.TextSec) }),
					spacerW(12),
					flexed(1, func(gtx C) D {
						gtx.Constraints.Min.Y = 0
						return Fill(gtx, func(gtx C) D {
							if !ok {
								return th.Text(gtx, 15, i18n.T("host.choosekey"), th.P.TextSec, false)
							}
							return th.Col(gtx,
								rigid(func(gtx C) D { return th.Text(gtx, 15, k.Name, th.P.Text, false) }),
								rigid(func(gtx C) D { return th.Name(gtx, 12, i18n.Dots(k.Type, shortFP(k.Fingerprint)), th.P.TextSec, false) }),
							)
						})
					}),
					spacerW(8),
					rigid(func(gtx C) D { return drawIcon(gtx, icExpand, 22, th.P.TextSec) }),
				)
			})
		})
	})
}

// pickKey lets the user choose one of the saved keys; id is the current one.
func (u *UI) pickKey(id string, then func(id string)) {
	var all []pickItem
	for _, k := range u.keysFor("") {
		all = append(all, pickItem{k.ID, k.Name, i18n.Dots(k.Type, k.Fingerprint)}) // whole, for the search; the row cuts it
	}
	u.pickOne(pickKeys, icKey, i18n.T("host.choosekey"), "", id, all, then)
}
