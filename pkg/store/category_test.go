package store

import (
	"encoding/json"
	"strings"
	"testing"
)

func catNames(d *Data) string {
	var out []string
	for _, c := range d.SortedCategories() {
		n := c.Name + ":"
		for _, h := range d.Hosts {
			if h.Category == c.ID {
				n += h.Name
			}
		}
		out = append(out, n)
	}
	return strings.Join(out, " ")
}

func TestCategories(t *testing.T) {
	d := NewData()
	work := d.AddCategory(" عملاء ")
	home := d.AddCategory("Home")
	lab := d.AddCategory("Lab")
	if c := d.AddCategory("HOME"); c.ID != home.ID || len(d.Categories) != 3 || work.Name != "عملاء" {
		t.Fatalf("same name twice: %+v", d.Categories)
	}
	d.PutHost(Host{Name: "a", Category: work.ID})
	d.PutHost(Host{Name: "b", Category: lab.ID})
	d.MoveCategory(lab.ID, -1)
	d.MoveCategory(work.ID, -1) // already first
	d.MoveCategory(home.ID, 1)  // already last
	if got := catNames(d); got != "عملاء:a Lab:b Home:" {
		t.Fatal(got)
	}
	d.RenameCategory(lab.ID, "Test lab")
	if c := d.AddCategory("New"); catNames(d) != "عملاء:a Test lab:b Home: New:" {
		t.Fatal(catNames(d), c)
	}
	d.DeleteCategory(work.ID)
	if len(d.Hosts) != 2 || d.Hosts[0].Category != "" || catNames(d) != "Test lab:b Home: New:" {
		t.Fatalf("deleting a category: %s %+v", catNames(d), d.Hosts)
	}
}

// TestCategoriesSync: two devices share categories, also when both change
// them, and a device that doesn't know them (an older version) keeps them.
func TestCategoriesSync(t *testing.T) {
	r := &memRemote{}
	a, b := NewData(), NewData()
	web := a.PutHost(Host{Name: "w", Addr: "w", User: "u"})
	a.PutHost(Host{Name: "x", Addr: "x", User: "u"})
	work, home := a.AddCategory("Work"), a.AddCategory("Home")
	a.Hosts[0].Category, a.Hosts[1].Category = work.ID, home.ID
	cfg, _ := NewSyncConfig(web.ID, "")
	a.Sync = &cfg
	res, err := SyncRound(r, *a.Sync, a)
	if err != nil {
		t.Fatal(err)
	}
	a.ApplySync(res, true)

	// B joins; it knows one of the servers and made "work" by itself.
	b.PutHost(Host{Name: "w", Addr: "w", User: "u"})
	b.PutHost(Host{Name: "y", Addr: "y", User: "u", Category: b.AddCategory("work").ID})
	join, _ := JoinSyncConfig(b.Hosts[0].ID, "", a.Sync.Code())
	if res, err = SyncRound(r, join, b); err != nil {
		t.Fatal(err)
	}
	b.ApplySync(res, true)
	syncDevice(t, r, a)
	if catNames(a) != catNames(b) || len(a.Categories) != 2 || !strings.Contains(strings.ToLower(catNames(a)), "work:wy") {
		t.Fatalf("joined:\n%s\n%s", catNames(a), catNames(b))
	}

	// Renamed and moved on one side, a server moved on the other.
	id := func(d *Data, n string) string { c, _ := d.CategoryNamed(n); return c.ID }
	a.RenameCategory(id(a, "work"), "Clients")
	a.MoveCategory(id(a, "Home"), -1)
	for i, h := range b.Hosts {
		if h.Name == "y" {
			b.Hosts[i].Category = id(b, "Home")
		}
	}
	syncDevice(t, r, a)
	syncDevice(t, r, b)
	syncDevice(t, r, a)
	if got := catNames(a); got != catNames(b) || got != "Home:xy Clients:w" {
		t.Fatalf("both changed:\n%s\n%s", got, catNames(b))
	}

	// Deleted on one side while the other puts a server in it.
	a.DeleteCategory(id(a, "Clients"))
	for i := range b.Hosts {
		b.Hosts[i].Category = id(b, "Clients")
	}
	syncDevice(t, r, a)
	syncDevice(t, r, b)
	syncDevice(t, r, a)
	if len(a.Hosts) != 3 || catNames(a) != catNames(b) || catNames(a) != "Home:" {
		t.Fatalf("deleted meanwhile:\n%s\n%s", catNames(a), catNames(b))
	}
	for _, h := range a.Hosts {
		if h.Category != "" {
			t.Errorf("%s is in a category that is gone", h.Name)
		}
	}
}

// TestCategoriesNotStored: vaults without categories look as before.
func TestCategoriesNotStored(t *testing.T) {
	d := NewData()
	d.PutHost(Host{Name: "a"})
	b, _ := json.Marshal(d)
	if strings.Contains(string(b), "categor") {
		t.Errorf("%s", b)
	}
}
