package store

import "testing"

// peerRound is one Wi-Fi sync: b merges, a applies b's result, b applies.
func peerRound(a, b *Data) {
	snap := a.PeerSnapshot(b.Sync.Device)
	pm := b.MergePeer(a.Sync.Device, copyData(a))
	a.ApplyPeer(snap, copyData(pm.Merged))
	b.ApplyPeer(pm, nil)
}

func TestPeerSync(t *testing.T) {
	a, b := NewData(), NewData()
	ca, err := NewLANSyncConfig()
	if err != nil {
		t.Fatal(err)
	}
	a.Sync = &ca
	a.normalize()
	key, _ := ca.KeyBytes()
	cb := PairedSyncConfig(key, ca.HostID, ca.Path)
	b.Sync = &cb
	b.normalize()
	if a.Sync.Device == "" || a.Sync.Device == b.Sync.Device {
		t.Fatal("device IDs")
	}
	if a.Sync.Server() || !a.Sync.On() {
		t.Fatal("a Wi-Fi-only sync has no server")
	}

	a.PutHost(Host{ID: "a1", Name: "web", Addr: "web.example", Port: 22, User: "root"})
	a.PutHost(Host{ID: "a2", Name: "db", Addr: "db.example", Port: 22, User: "pg"})
	a.Settings.Parallel = 5
	b.PutHost(Host{ID: "b1", Name: "my web", Addr: "WEB.example", Port: 22, User: "root"})
	b.PutHost(Host{ID: "b2", Name: "pi", Addr: "pi.local", Port: 22, User: "pi"})
	b.Settings.Parallel = 2
	b.Settings.DownloadDir = "/b/downloads"

	peerRound(a, b)
	for _, d := range []*Data{a, b} {
		if len(d.Hosts) != 3 {
			t.Fatalf("hosts: %+v", d.Hosts)
		}
		for _, id := range []string{"a1", "a2", "b2"} {
			if _, ok := d.Host(id); !ok {
				t.Fatalf("missing %s", id)
			}
		}
		if d.Settings.Parallel != 5 {
			t.Errorf("settings should come from the device joined: %d", d.Settings.Parallel)
		}
		if _, ok := d.Sync.Peers[map[*Data]string{a: b.Sync.Device, b: a.Sync.Device}[d]]; !ok {
			t.Error("peer base not stored")
		}
	}
	if b.Settings.DownloadDir != "/b/downloads" {
		t.Error("device setting overwritten")
	}

	// Later rounds: a deletion goes across, so does a settings change, and
	// a change made on a while b merged is kept.
	a.DeleteHost("a2")
	b.Settings.Parallel = 7
	snap := a.PeerSnapshot(b.Sync.Device)
	pm := b.MergePeer(a.Sync.Device, copyData(a))
	a.PutHost(Host{ID: "late", Name: "late", Addr: "late.example", User: "u"})
	a.ApplyPeer(snap, copyData(pm.Merged))
	b.ApplyPeer(pm, nil)
	if _, ok := b.Host("a2"); ok {
		t.Error("deletion not synced")
	}
	if a.Settings.Parallel != 7 {
		t.Error("b's setting not synced")
	}
	if _, ok := a.Host("late"); !ok {
		t.Error("change made meanwhile lost")
	}
	peerRound(a, b)
	if _, ok := b.Host("late"); !ok {
		t.Error("late change not synced next time")
	}

	// A server round keeps the Wi-Fi state.
	peers := len(a.Sync.Peers)
	a.ApplySync(SyncResult{Config: *a.Sync, Shared: a.shared(), from: a.shared()}, false)
	if len(a.Sync.Peers) != peers || a.Sync.Device == "" {
		t.Error("server round dropped the Wi-Fi state")
	}
}
