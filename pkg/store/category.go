package store

import (
	"cmp"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
)

// Category is a group of servers with a name of the user's choice. A server
// is in one category or none (Host.Category).
type Category struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Order is the place among the categories. It is kept here and not in the
	// order of the list, which a merge doesn't keep.
	Order int `json:"order,omitempty"`

	extra string // JSON fields from newer builds, kept on save (compat.go)
}

func (c *Category) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*categoryJSON)(c)); err != nil {
		return err
	}
	c.extra = unknownFields(b, reflect.TypeOf(categoryJSON{}))
	return nil
}

func (c Category) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(categoryJSON(c))
	return withUnknown(b, c.extra, err)
}

func categoryID(c Category) string { return c.ID }

// SortedCategories returns the categories in the user's order.
func (d *Data) SortedCategories() []Category {
	out := slices.Clone(d.Categories)
	slices.SortStableFunc(out, func(a, b Category) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), strings.Compare(a.ID, b.ID)) // the same on every device
	})
	return out
}

// Category returns the category with id.
func (d *Data) Category(id string) (Category, bool) {
	for _, c := range d.Categories {
		if c.ID == id {
			return c, true
		}
	}
	return Category{}, false
}

func sameName(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// CategoryNamed returns the category with that name, in any case.
func (d *Data) CategoryNamed(name string) (Category, bool) {
	for _, c := range d.Categories {
		if sameName(c.Name, name) {
			return c, true
		}
	}
	return Category{}, false
}

// AddCategory adds a category at the end, or returns the one that has the
// name already.
func (d *Data) AddCategory(name string) Category {
	if c, ok := d.CategoryNamed(name); ok {
		return c
	}
	c := Category{ID: NewID(), Name: strings.TrimSpace(name)}
	for _, x := range d.Categories {
		c.Order = max(c.Order, x.Order+1)
	}
	d.Categories = append(d.Categories, c)
	return c
}

// RenameCategory changes a category's name.
func (d *Data) RenameCategory(id, name string) {
	for i := range d.Categories {
		if d.Categories[i].ID == id {
			d.Categories[i].Name = strings.TrimSpace(name)
		}
	}
}

// MoveCategory moves a category by places among the others.
func (d *Data) MoveCategory(id string, by int) {
	list := d.SortedCategories()
	i := slices.IndexFunc(list, func(c Category) bool { return c.ID == id })
	j := i + by
	if i < 0 || j < 0 || j >= len(list) {
		return
	}
	c := list[i]
	list = slices.Insert(slices.Delete(list, i, i+1), j, c)
	for n := range list {
		list[n].Order = n
	}
	d.Categories = list
}

// PlaceHosts gives the servers ids, which are shown together, that order.
func (d *Data) PlaceHosts(ids []string) {
	place := make(map[string]int, len(ids))
	for i, id := range ids {
		place[id] = i + 1
	}
	d.Hosts = slices.Clone(d.Hosts) // loops over the old list go on
	for i := range d.Hosts {
		if p := place[d.Hosts[i].ID]; p > 0 {
			d.Hosts[i].Order = p
		}
	}
}

// NoCategory stands for the servers without a category in Settings.HomeFolds.
const NoCategory = "none"

// The sections of the search that aren't categories, in Settings.SwitchFolds.
const (
	FoldOpen    = "@open"
	FoldRecent  = "@recent"
	FoldSaved   = "@saved"
	FoldFolders = "@folders"
)

func foldID(id string) string { return cmp.Or(id, NoCategory) }

// FoldedIn reports whether the category id ("" = the servers without one) is
// folded in folds, one of the maps in Settings. All are until the user unfolds
// them (decided 2026-12-30).
func FoldedIn(folds map[string]bool, id string) bool {
	v, set := folds[foldID(id)]
	return v || !set
}

// Folded reports whether the home page hides the servers of a category.
func (d *Data) Folded(id string) bool { return FoldedIn(d.Settings.HomeFolds, id) }

// Fold hides or shows the servers of categories on the home page.
func (d *Data) Fold(fold bool, ids ...string) {
	d.Settings.HomeFolds = d.FoldIn(d.Settings.HomeFolds, fold, ids...)
}

// FoldIn returns folds with categories folded or not. The old map stays as it is.
func (d *Data) FoldIn(folds map[string]bool, fold bool, ids ...string) map[string]bool {
	out := map[string]bool{}
	for id, v := range folds {
		if _, known := d.Category(id); known || id == NoCategory || strings.HasPrefix(id, "@") { // one deleted on another device goes too
			out[id] = v
		}
	}
	for _, id := range ids {
		out[foldID(id)] = fold
	}
	return out
}

// NetworkOpen reports whether the Gateways page shows what is in a network.
func (d *Data) NetworkOpen(id string) bool { return slices.Contains(d.Settings.OpenNetworks, id) }

// OpenNetwork shows what is in a network, or not.
func (d *Data) OpenNetwork(id string, open bool) {
	var out []string
	for _, x := range d.Settings.OpenNetworks {
		if _, known := d.Network(x); known && x != id {
			out = append(out, x)
		}
	}
	if open {
		out = append(out, id)
	}
	d.Settings.OpenNetworks = out
}

// FoldersOpen reports whether the home page lists the saved folders of a server.
func (d *Data) FoldersOpen(host string) bool { return slices.Contains(d.Settings.OpenFolders, host) }

// OpenFolders lists the saved folders of a server on the home page, or not.
func (d *Data) OpenFolders(host string, open bool) {
	var out []string
	for _, id := range d.Settings.OpenFolders {
		if _, known := d.Host(id); known && id != host {
			out = append(out, id)
		}
	}
	if open {
		out = append(out, host)
	}
	d.Settings.OpenFolders = out
}

// DeleteCategory removes a category. Its servers stay, without one.
func (d *Data) DeleteCategory(id string) {
	d.Categories = filter(d.Categories, func(c Category) bool { return c.ID != id })
	for i := range d.Hosts {
		if d.Hosts[i].Category == id {
			d.Hosts[i].Category, d.Hosts[i].Order = "", 0
		}
	}
}

// tidyCategories follows a merge: two devices may each have made a category
// with the same name, which become one, and a server may be in a category
// that the other side deleted.
func (d *Data) tidyCategories() {
	to := map[string]string{} // every category, and what became of it
	first := map[string]string{}
	kept := d.Categories[:0:0]
	for _, c := range d.SortedCategories() {
		name := strings.ToLower(strings.TrimSpace(c.Name))
		if id, ok := first[name]; ok {
			to[c.ID] = id
			continue
		}
		first[name], to[c.ID] = c.ID, c.ID
		kept = append(kept, c)
	}
	if len(kept) != len(d.Categories) {
		d.Categories = kept
	}
	for i, h := range d.Hosts {
		if h.Category != "" {
			d.Hosts[i].Category = to[h.Category] // "" when it is gone
		}
	}
}
