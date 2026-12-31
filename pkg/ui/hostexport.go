package ui

import (
	"slices"
	"strings"
	"unicode"

	"github.com/kobri-sh/kobrish/pkg/hostcsv"
	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Servers as a CSV file for a colleague, who adds them with importScreen
// (2026-12-31). Never a password or key. On phones one server is free, more are Pro
// as the import is.

// exportHosts says what will be in the file, then saves it. name is what it is
// called after, "" for servers of all kinds.
func (u *UI) exportHosts(name string, hosts []store.Host) {
	if len(hosts) == 0 || u.plat.CreateFile == nil || len(hosts) > 1 && !u.severalAllowed() {
		return
	}
	hosts = slices.Clone(hosts)
	via := 0
	for _, h := range hosts {
		if h.Net != "" {
			via++
		}
	}
	msg := i18n.T("exp.nosecret")
	if via > 0 {
		msg += "\n" + i18n.Plural("exp.via", via)
	}
	u.confirm(i18n.Plural("exp.title", len(hosts)), msg, i18n.T("exp.save"), false, func() {
		b, err := hostcsv.Write(u.exportRows(hosts), i18n.Lang() == "ar")
		if err != nil {
			u.toastErr(importErr(err))
			return
		}
		u.saveCSV(exportName(name), b, i18n.Plural("exp.done", len(hosts)))
	})
}

// exportRows has the servers in the order of the home page's categories.
func (u *UI) exportRows(hosts []store.Host) []hostcsv.Row {
	names, place := map[string]string{}, map[string]int{}
	for i, c := range u.data.SortedCategories() {
		names[c.ID], place[c.ID] = c.Name, i+1
	}
	slices.SortStableFunc(hosts, func(a, b store.Host) int { return place[a.Category] - place[b.Category] })
	rows := make([]hostcsv.Row, len(hosts))
	for i, h := range hosts {
		rows[i] = hostcsv.Row{Name: h.Name, Addr: h.Addr, Port: h.Port, User: h.User, Category: names[h.Category]}
	}
	return rows
}

// exportName is a file name that every system takes.
func exportName(s string) string {
	s = strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) || unicode.IsDigit(c) || unicode.IsMark(c) || strings.ContainsRune("-_. ", c) {
			return c
		}
		return '-'
	}, s)
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	if s = strings.Trim(s, "-. "); s == "" {
		return "servers.csv"
	}
	return "servers-" + s + ".csv"
}
