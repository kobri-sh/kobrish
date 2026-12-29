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

// NoCategory stands for the servers without a category in Settings.FoldedCats.
const NoCategory = "none"

func foldID(id string) string { return cmp.Or(id, NoCategory) }

// Folded reports whether the servers of a category ("" = those without one)
// are hidden on this device.
func (d *Data) Folded(id string) bool { return slices.Contains(d.Settings.FoldedCats, foldID(id)) }

// Fold hides or shows the servers of categories ("" = those without one).
func (d *Data) Fold(fold bool, ids ...string) {
	var out []string
	for _, id := range d.Settings.FoldedCats {
		_, known := d.Category(id) // one deleted on another device goes too
		if (known || id == NoCategory) && !slices.ContainsFunc(ids, func(x string) bool { return foldID(x) == id }) {
			out = append(out, id)
		}
	}
	if fold {
		for _, id := range ids {
			out = append(out, foldID(id))
		}
	}
	d.Settings.FoldedCats = out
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
	d.Fold(false, id)
	d.Categories = filter(d.Categories, func(c Category) bool { return c.ID != id })
	for i := range d.Hosts {
		if d.Hosts[i].Category == id {
			d.Hosts[i].Category = ""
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
