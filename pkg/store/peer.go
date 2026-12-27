package store

import (
	"encoding/json"
	"time"
)

// Sync with another device directly (over Wi-Fi, pkg/lan): the two devices
// already share the sync key. One of them merges both sides' shared data
// three ways against what the two had in common after their last sync
// (SyncConfig.Peers), sends the result to the other, and both apply it.

// PeerMerge is a merge with one peer, waiting to be applied.
type PeerMerge struct {
	Peer   string
	Merged *Data
	from   *Data             // this device's shared data the merge started from
	remap  map[string]string // host IDs that changed, old to new (first contact)
}

// MergePeer merges theirs, the shared data of peer, with this device's. On
// first contact items both have (same server, same key) keep the peer's IDs,
// and what the peer says about them and its settings win (joinBase): the
// device that runs MergePeer is the one that joins.
func (d *Data) MergePeer(peer string, theirs *Data) *PeerMerge {
	from := d.shared()
	mine := copyData(from)
	theirs = theirs.shared()
	base := &Data{}
	var remap map[string]string
	if b, ok := d.Sync.peerBase(peer); ok {
		if err := json.Unmarshal([]byte(b), base); err != nil {
			base = &Data{}
		}
	} else {
		remap = adoptIDs(mine, theirs)
		base = joinBase(mine, theirs)
	}
	return &PeerMerge{Peer: peer, Merged: mergeData(base, mine, theirs).shared(), from: from, remap: remap}
}

// PeerSnapshot is this device's shared data as sent to a peer that will
// merge it; keep it to apply the peer's result with ApplyPeer.
func (d *Data) PeerSnapshot(peer string) *PeerMerge {
	return &PeerMerge{Peer: peer, from: d.shared()}
}

func (c *SyncConfig) peerBase(peer string) (string, bool) {
	if c == nil {
		return "", false
	}
	b, ok := c.Peers[peer]
	return b, ok
}

// ApplyPeer takes the merged data over (merged: what the peer sent back,
// or nil to use pm.Merged), keeping what changed here meanwhile, and records
// it as what the two devices have in common.
func (d *Data) ApplyPeer(pm *PeerMerge, merged *Data) {
	if merged == nil {
		merged = pm.Merged
	}
	if merged == nil || !d.Sync.On() {
		return
	}
	merged = merged.shared()
	d.applyShared(mergeData(pm.from, d.shared(), merged))
	b, err := json.Marshal(merged)
	if err != nil {
		return
	}
	c := *d.Sync
	peers := make(map[string]string, len(c.Peers)+1)
	for k, v := range c.Peers {
		peers[k] = v
	}
	peers[pm.Peer] = string(b)
	c.Peers = peers
	if id, ok := pm.remap[c.HostID]; ok {
		c.HostID = id
	}
	c.LastLAN = time.Now()
	d.Sync = &c
}
