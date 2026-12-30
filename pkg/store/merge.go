package store

import (
	"bytes"
	"encoding/json"
	"reflect"
	"sort"
)

// Three-way merge of vault data changed in two windows at once. base is the
// data both started from, mine is this window's, theirs is what the other
// window wrote. What only one side changed is taken from that side:
//
//   - lists are merged by item; additions from both are kept, and an item
//     deleted on either side is deleted
//   - an item (or the settings) changed on both sides is merged field by
//     field, on the JSON level so that fields of newer builds count too; a
//     field changed on both sides takes mine, the later save

type object = map[string]json.RawMessage

func toObject(v any) object {
	var m object
	if b, err := json.Marshal(v); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

// mergeFields returns theirs with the fields that mine changed since base.
func mergeFields(base, mine, theirs object) object {
	out := object{}
	for k, v := range theirs {
		out[k] = v
	}
	for k, v := range mine {
		if b, ok := base[k]; !ok || !bytes.Equal(b, v) {
			out[k] = v
		}
	}
	for k := range base {
		if _, ok := mine[k]; !ok {
			delete(out, k)
		}
	}
	return out
}

// mergeValue merges one struct field by field.
func mergeValue[T any](base, mine, theirs T) T {
	var out T
	b, err := json.Marshal(mergeFields(toObject(base), toObject(mine), toObject(theirs)))
	if err != nil || json.Unmarshal(b, &out) != nil {
		return mine
	}
	return out
}

// mergeList merges lists of items identified by id, in their order followed
// by the items only this side added.
func mergeList[T any](base, mine, theirs []T, id func(T) string, merge func(base, mine, theirs T) T) []T {
	index := func(l []T) map[string]T {
		m := make(map[string]T, len(l))
		for _, v := range l {
			m[id(v)] = v
		}
		return m
	}
	b, m, t := index(base), index(mine), index(theirs)
	var out []T
	for _, v := range theirs {
		k := id(v)
		bv, inBase := b[k]
		mv, inMine := m[k]
		switch {
		case inMine:
			out = append(out, merge(bv, mv, v))
		case !inBase:
			out = append(out, v) // they added it
		}
	}
	for _, v := range mine {
		k := id(v)
		_, inBase := b[k]
		if _, inTheirs := t[k]; !inTheirs && !inBase {
			out = append(out, v) // I added it
		}
	}
	return out
}

func hostID(h Host) string           { return h.ID }
func keyID(k Key) string             { return k.ID }
func tunnelID(t Tunnel) string       { return t.ID }
func bookmarkID(b Bookmark) string   { return b.ID }
func knownHostID(k KnownHost) string { return k.Host }

func mergeHost(base, mine, theirs Host) Host {
	h := mergeValue(base, mine, theirs)
	h.LastUsed = theirs.LastUsed
	if mine.LastUsed.After(h.LastUsed) {
		h.LastUsed = mine.LastUsed
	}
	return h
}

func mergeData(base, mine, theirs *Data) *Data {
	d := &Data{
		Schema:     SchemaVersion,
		Hosts:      mergeList(base.Hosts, mine.Hosts, theirs.Hosts, hostID, mergeHost),
		Keys:       mergeList(base.Keys, mine.Keys, theirs.Keys, keyID, mergeValue[Key]),
		Tunnels:    mergeList(base.Tunnels, mine.Tunnels, theirs.Tunnels, tunnelID, mergeValue[Tunnel]),
		Bookmarks:  mergeList(base.Bookmarks, mine.Bookmarks, theirs.Bookmarks, bookmarkID, mergeValue[Bookmark]),
		Transfers:  mergeTransfers(base.Transfers, mine.Transfers, theirs.Transfers),
		KnownHosts: mergeList(base.KnownHosts, mine.KnownHosts, theirs.KnownHosts, knownHostID, mergeValue[KnownHost]),
		Categories: mergeList(base.Categories, mine.Categories, theirs.Categories, categoryID, mergeValue[Category]),
		Networks:   mergeList(base.Networks, mine.Networks, theirs.Networks, networkID, mergeValue[Network]),
		Settings:   mergeValue(base.Settings, mine.Settings, theirs.Settings),
		Sync:       mergeValue(base.Sync, mine.Sync, theirs.Sync),
		Open:       theirs.Open,
		extra:      mergeExtra(base.extra, mine.extra, theirs.extra),
	}

	if !reflect.DeepEqual(base.Open, mine.Open) {
		d.Open = mine.Open // whole: only one window at a time keeps it
	}

	// One side may have deleted a server or key that the other side just
	// started using.
	gone := func(had []string, has map[string]bool) func(string) bool {
		m := map[string]bool{}
		for _, id := range had {
			m[id] = !has[id]
		}
		return func(id string) bool { return m[id] }
	}
	var hadHosts, hadKeys []string
	for _, x := range []*Data{base, mine, theirs} {
		for _, h := range x.Hosts {
			hadHosts = append(hadHosts, h.ID)
		}
		for _, k := range x.Keys {
			hadKeys = append(hadKeys, k.ID)
		}
	}
	hosts, keys := map[string]bool{}, map[string]bool{}
	for _, h := range d.Hosts {
		hosts[h.ID] = true
	}
	for _, k := range d.Keys {
		keys[k.ID] = true
	}
	hostGone, keyGone := gone(hadHosts, hosts), gone(hadKeys, keys)
	d.Tunnels = filter(d.Tunnels, func(t Tunnel) bool { return !hostGone(t.HostID) })
	seen := map[[2]string]bool{} // the same folder may have been starred in both
	d.Bookmarks = filter(d.Bookmarks, func(b Bookmark) bool {
		k := [2]string{b.HostID, b.Path}
		if hostGone(b.HostID) || seen[k] {
			return false
		}
		seen[k] = true
		return true
	})
	for i := range d.Hosts {
		if keyGone(d.Hosts[i].KeyID) {
			d.Hosts[i].dropKey()
		}
	}
	d.tidyCategories()
	d.tidyNetworks(hostGone)
	d.normalize()
	return d
}

// mergeTransfers merges the history, whose records have no ID: a record is
// identified by its content.
func mergeTransfers(base, mine, theirs []TransferRecord) []TransferRecord {
	id := func(r TransferRecord) string { b, _ := json.Marshal(r); return string(b) }
	out := mergeList(base, mine, theirs, id, func(_, m, _ TransferRecord) TransferRecord { return m })
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	if len(out) > maxTransferHistory {
		out = out[:maxTransferHistory]
	}
	return out
}

func mergeExtra(base, mine, theirs string) string {
	if base == mine {
		return theirs
	}
	obj := func(s string) object {
		var m object
		json.Unmarshal([]byte(s), &m)
		return m
	}
	m := mergeFields(obj(base), obj(mine), obj(theirs))
	if len(m) == 0 {
		return ""
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// EditHost saves an edit of a host that the user started from orig. Fields
// the edit didn't touch keep their current values, which may have changed
// since (last use, or an edit in another window).
func (d *Data) EditHost(orig, edited Host) Host {
	if edited.Category != orig.Category || edited.Favorite != orig.Favorite {
		edited.Order = 0 // its place was among others
	}
	if cur, ok := d.Host(edited.ID); ok {
		edited = mergeHost(orig, edited, cur)
		if _, ok := d.Key(edited.KeyID); !ok && edited.KeyID != "" {
			edited.dropKey()
		}
	}
	return d.PutHost(edited)
}

// EditTunnel is EditHost for tunnels.
func (d *Data) EditTunnel(orig, edited Tunnel) Tunnel {
	for _, cur := range d.Tunnels {
		if cur.ID == edited.ID {
			edited = mergeValue(orig, edited, cur)
			break
		}
	}
	return d.PutTunnel(edited)
}
