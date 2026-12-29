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
	clicks := map[string]*widget.Clickable{}
	list := widget.List{List: layout.List{Axis: layout.Vertical}}
	all := len(u.data.Keys)
	list.Position.First = max(0, slices.IndexFunc(u.keysFor(""), func(k store.Key) bool { return k.ID == id })) // in view
	list.Position.BeforeEnd = true
	d := &Dialog{Title: i18n.T("host.choosekey"), Icon: icKey, NoEnter: true,
		Buttons: []DialogBtn{{Label: i18n.T("action.cancel"), Kind: btnText}}}
	if all > fewKeys {
		d.First = newField("", true)
		d.First.Hint = i18n.T("keys.search")
	}
	was := ""
	pick := func(k store.Key) {
		if u.modal == d {
			u.closeModal()
		}
		then(k.ID)
	}
	d.Body = func(gtx C) D {
		th := u.th
		enter, query := false, ""
		if d.First != nil {
			for {
				ev, ok := d.First.Editor.Update(gtx)
				if !ok {
					break
				}
				if _, ok := ev.(widget.SubmitEvent); ok {
					enter = true
				}
			}
			query = d.First.Text()
		}
		if query != was {
			was, list.Position = query, layout.Position{}
		}
		keys := u.keysFor(query)
		if enter && query != "" && len(keys) > 0 {
			pick(keys[0])
		}
		// Only the rows on screen are drawn. The height doesn't follow the search.
		rowH := gtx.Dp(64)
		listH := min(rowH*all, max(rowH*2, u.size.Y-gtx.Dp(300)), gtx.Dp(420))
		return th.Col(gtx,
			rigid(func(gtx C) D {
				if d.First == nil {
					return D{}
				}
				return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx C) D { return d.First.Layout(gtx, th) })
			}),
			rigid(func(gtx C) D {
				gtx.Constraints.Max.Y = min(listH, gtx.Constraints.Max.Y)
				gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
				if len(keys) == 0 {
					return th.Text(gtx, 14, i18n.T("keys.nomatch"), th.P.TextMuted, false)
				}
				return th.List(gtx, &list, len(keys), func(gtx C, i int) D {
					k := keys[i]
					c := clicks[k.ID]
					if c == nil {
						c = new(widget.Clickable)
						clicks[k.ID] = c
					}
					if c.Clicked(gtx) {
						pick(k)
					}
					gtx.Constraints.Min.Y = 0
					return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
						return optionRow(gtx, th, c, k.Name, i18n.Dots(k.Type, shortFP(k.Fingerprint)), k.ID == id)
					})
				})
			}),
		)
	}
	u.openModal(d)
}
