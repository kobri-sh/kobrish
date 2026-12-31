package ui

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// A category goes to a file and from there to another KobriSH, without secrets.
func TestExportImport(t *testing.T) {
	e, _ := gatewayEnv(t, false)
	u := e.u
	work := u.data.AddCategory("Work, night")
	for _, id := range []string{"a", "b", "c"} {
		h := host(t, u, id)
		h.Password, h.Port = "s3cret-word", 2222
		h.Category = work.ID
		u.data.PutHost(h)
	}
	n := u.data.AddNetwork("Office", "d")
	u.setNet(n.ID, "b")
	var out strings.Builder
	name := ""
	u.plat.CreateFile = func(s string) (io.WriteCloser, error) { name = s; return nopWriter{&out}, nil }
	save := func() {
		t.Helper()
		out.Reset()
		d, ok := u.modal.(*Dialog)
		if !ok {
			t.Fatal("no question")
		}
		u.toast.msg = ""
		d.Buttons[1].Action(d)
		e.settle(1280, 800, 5*time.Second, func() bool { return u.toast.msg != "" })
	}
	groups, _ := u.home.groups(u)
	u.categoryMenu(work, groups)
	menuItem(t, u, icUpload)
	if d := u.modal.(*Dialog); !strings.Contains(d.Message, i18n.Plural("exp.via", 1)) {
		t.Error("the gateway isn't mentioned")
	}
	save()
	if u.toast.msg != i18n.Plural("exp.done", 3) || name != "servers-Work- night.csv" || strings.Contains(out.String(), "s3cret") {
		t.Fatalf("%q %q\n%s", u.toast.msg, name, out.String())
	}
	file := out.String()

	u.hostMenu(host(t, u, "e"))
	menuItem(t, u, icUpload)
	save()
	if strings.Count(out.String(), "\n") != 2 || !strings.Contains(out.String(), "srv-e,e.example.com,22,x,\r\n") {
		t.Errorf("one: %q", out.String())
	}
	u.plat.ChooseFiles = func() ([]io.ReadCloser, error) { return nil, os.ErrInvalid }
	u.startNewHost()
	e.frame(1280, 800)
	u.hostEdit.many = true
	e.frame(1280, 800)
	u.hostEdit.export.Click()
	e.frame(1280, 800)
	save()
	if strings.Count(out.String(), "\n") != 6 {
		t.Errorf("all: %q", out.String())
	}

	// The colleague.
	u.data.Hosts, u.data.Categories, u.data.Networks = nil, nil, nil
	pickFile(t, e, "servers.csv", file)
	e.settle(1280, 800, 5*time.Second, func() bool { return u.page == PageHostImport })
	u.impScr.store(u)
	if len(u.data.Hosts) != 3 || len(u.data.Categories) != 1 || u.data.Categories[0].Name != "Work, night" {
		t.Fatalf("%+v %+v", u.data.Hosts, u.data.Categories)
	}
	for _, h := range u.data.Hosts {
		if h.Port != 2222 || h.User != "x" || h.Password != "" || h.Net != "" || h.Name+".example.com" != "srv-"+h.Addr {
			t.Errorf("%+v", h)
		}
	}
}

// On phones one server is free, more need Pro.
func TestExportPro(t *testing.T) {
	e, _ := gatewayEnv(t, true)
	u := e.u
	u.plat.CreateFile = func(string) (io.WriteCloser, error) { return nil, os.ErrInvalid }
	u.plat.ProState = func() ProState { return ProState{TrialEnd: time.Now().Add(time.Hour)} }
	u.exportHosts("", u.data.Hosts)
	if offeredFor(u) != i18n.T("pro.whyseveral") {
		t.Error("no offer")
	}
	u.modal = nil
	u.exportHosts("", u.data.Hosts[:1])
	if _, ok := u.modal.(*Dialog); !ok {
		t.Error("one server isn't free")
	}
}

// TestExportShots renders where it is and what it says: EXPORT_SHOTS=dir.
func TestExportShots(t *testing.T) {
	out := os.Getenv("EXPORT_SHOTS")
	if out == "" {
		t.Skip("set EXPORT_SHOTS=dir")
	}
	for _, mobile := range []bool{false, true} {
		for _, lang := range []string{"en", "ar"} {
			e, _ := gatewayEnv(t, mobile)
			u, w, h, tag := e.u, 1280, 764, "d-"+lang+"-"
			if mobile {
				w, h, tag, e.scale = 360, 780, "p-"+lang+"-", 2
				u.plat.ProState = func() ProState { return ProState{Bought: true} }
			}
			e.out = out
			u.prefs.Language = lang
			u.applyPrefs()
			u.plat.CreateFile = func(string) (io.WriteCloser, error) { return nil, os.ErrInvalid }
			c := u.data.AddCategory(map[string]string{"en": "Clients", "ar": "العملاء"}[lang])
			for _, id := range []string{"a", "b", "c"} {
				u.setCategory(id, c.ID)
			}
			n := u.data.AddNetwork("Office", "d")
			u.setNet(n.ID, "b")
			u.navigateRoot(PageHome)
			u.data.Fold(false, c.ID)
			u.toast.msg = ""
			e.shoot(tag+"1home", w, h)
			groups, _ := u.home.groups(u)
			u.categoryMenu(store.Category{ID: c.ID}, groups)
			e.shoot(tag+"2cat", w, h)
			u.modal = nil
			u.hostMenu(host(t, u, "a"))
			e.shoot(tag+"3host", w, h)
			u.modal = nil
			u.exportHosts("Clients", u.data.Hosts[:3])
			e.shoot(tag+"4ask", w, h)
			u.modal = nil
			u.plat.ChooseFiles = func() ([]io.ReadCloser, error) { return nil, os.ErrInvalid }
			u.startNewHost()
			e.frame(w, h)
			u.hostEdit.many = true
			e.shoot(tag+"5top", w, h)
			u.hostEdit.list.Position.Offset = 5000
			e.shoot(tag+"5add", w, h)
			if mobile {
				u.navigateRoot(PageHome)
				u.drawerMenu()
				e.shoot(tag+"6menu", w, h)
			}
		}
	}
}
