package store

import (
	"encoding/json"
	"strings"
	"testing"
)

// Test builds had the server in between in the server itself.
func TestUpgradeVia(t *testing.T) {
	d := &Data{}
	if err := json.Unmarshal([]byte(`{"schema":1,"hosts":[
		{"id":"g","name":"gate","addr":"gate.example","port":22,"user":"root"},
		{"id":"a","addr":"10.0.0.5","port":22,"user":"root","via_host":"g"},
		{"id":"b","addr":"10.0.0.6","port":2222,"user":"root","via_host":"g"},
		{"id":"c","addr":"10.0.0.7","port":22,"user":"root","via_host":"deleted"}],
		"known_hosts":[{"host":"10.0.0.6:2222 via gate.example:22","key":"k"},{"host":"gate.example:22","key":"g"}]}`), d); err != nil {
		t.Fatal(err)
	}
	d.normalize()
	d.normalize() // no more the second time
	if len(d.Networks) != 2 || d.Networks[0].Name != "gate" || d.Networks[0].Auto || len(d.Networks[1].Gates) != 0 {
		t.Fatalf("%+v", d.Networks)
	}
	for id, net := range map[string]string{"g": "", "a": "via-g", "b": "via-g", "c": "via-deleted"} {
		if h, _ := d.Host(id); h.Net != net || h.Via != "" {
			t.Errorf("%+v", h)
		}
	}
	if k, ok := d.KnownHost("10.0.0.6:2222 via via-g"); !ok || k.Key != "k" || len(d.KnownHosts) != 2 {
		t.Errorf("%+v", d.KnownHosts)
	}
	if b, _ := json.Marshal(d); strings.Contains(string(b), "via_host") {
		t.Error("still written")
	}
}

func TestNetworksMerge(t *testing.T) {
	base := NewData()
	g1, g2 := base.PutHost(Host{Addr: "g1"}), base.PutHost(Host{Addr: "g2"})
	n := base.AddNetwork("Office", g1.ID)
	base.EditNetwork(n.ID, func(n *Network) { n.Gates = append(n.Gates, g2.ID) })
	old := base.AddNetwork("Old", g2.ID)
	mine, theirs := copyData(base), copyData(base)
	mine.EditNetwork(n.ID, func(n *Network) { n.Name = "HQ" })
	a := mine.PutHost(Host{Addr: "a", Net: old.ID})
	theirs.EditNetwork(n.ID, func(n *Network) { n.Auto = false })
	theirs.DeleteHost(g1.ID)
	theirs.DeleteNetwork(old.ID)
	added := theirs.AddNetwork("New", g2.ID)
	d := mergeData(base, mine, theirs)
	got, _ := d.Network(n.ID)
	if got.Name != "HQ" || got.Auto || len(got.Gates) != 1 || got.Gates[0] != g2.ID {
		t.Errorf("%+v", got)
	}
	if h, _ := d.Host(a.ID); h.Net != "" || len(d.Networks) != 2 {
		t.Errorf("%+v %+v", h, d.Networks)
	}
	if _, ok := d.Network(added.ID); !ok {
		t.Error("the new one is lost")
	}
}
