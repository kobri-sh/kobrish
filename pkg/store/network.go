package store

import (
	"cmp"
	"encoding/json"
	"net"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Network is servers that are reached through a gateway, another saved server
// (Host.Net). Its gateways are alternatives. One may be in a network itself, but no
// more than MaxHops are in a row.
type Network struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Gates []string `json:"gates,omitempty"` // Host.IDs, in the order they are tried
	// Auto tries to connect directly first, where the server's key is known.
	Auto bool `json:"auto,omitempty"`
	// Order is the place among the networks; merges don't keep that of the list.
	Order int `json:"order,omitempty"`

	extra string // JSON fields from newer builds, kept on save (compat.go)
}

// MaxGates is how many gateways a network can have.
const MaxGates = 3

// MaxHops is how many gateways there can be between this device and a server.
const MaxHops = 2

func (n *Network) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*networkJSON)(n)); err != nil {
		return err
	}
	n.extra = unknownFields(b, reflect.TypeOf(networkJSON{}))
	return nil
}

func (n Network) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(networkJSON(n))
	return withUnknown(b, n.extra, err)
}

func networkID(n Network) string { return n.ID }

// Network returns the network with id.
func (d *Data) Network(id string) (Network, bool) {
	for _, n := range d.Networks {
		if n.ID == id && id != "" {
			return n, true
		}
	}
	return Network{}, false
}

// SortedNetworks returns the networks in the order they were made.
func (d *Data) SortedNetworks() []Network {
	out := slices.Clone(d.Networks)
	slices.SortStableFunc(out, func(a, b Network) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), strings.Compare(a.ID, b.ID))
	})
	return out
}

// NetworkNamed returns the network with that name, in any case.
func (d *Data) NetworkNamed(name string) (Network, bool) {
	for _, n := range d.Networks {
		if sameName(n.Name, name) {
			return n, true
		}
	}
	return Network{}, false
}

// AddNetwork adds a network behind the server gate.
func (d *Data) AddNetwork(name, gate string) Network {
	n := Network{ID: NewID(), Name: strings.TrimSpace(name), Gates: []string{gate}, Auto: true}
	for _, x := range d.Networks {
		n.Order = max(n.Order, x.Order+1)
	}
	d.Networks = append(slices.Clone(d.Networks), n)
	return n
}

// EditNetwork changes the network id with edit.
func (d *Data) EditNetwork(id string, edit func(*Network)) {
	d.Networks = slices.Clone(d.Networks)
	for i := range d.Networks {
		if n := &d.Networks[i]; n.ID == id {
			n.Gates = slices.Clone(n.Gates) // that of the last merge stays as it was
			edit(n)
		}
	}
}

// DeleteNetwork removes a network. Its servers stay, and connect directly.
func (d *Data) DeleteNetwork(id string) {
	d.Networks = filter(d.Networks, func(n Network) bool { return n.ID != id })
	for i := range d.Hosts {
		if d.Hosts[i].Net == id {
			d.Hosts[i].Net = ""
		}
	}
}

// IsGate reports whether other servers are reached through the server id.
func (d *Data) IsGate(id string) bool {
	return slices.ContainsFunc(d.Networks, func(n Network) bool { return slices.Contains(n.Gates, id) })
}

// CanPut reports whether the server gate can become a gateway of the network net
// with the server host in it, without a circle and without more than MaxHops in a
// row. "" stands for no server, and for a network that is still to be made.
func (d *Data) CanPut(host, net, gate string) bool {
	if host != "" && host == gate {
		return false
	}
	to := cmp.Or(net, "\x00new")
	netOf := func(id string) string {
		h, _ := d.Host(id)
		return h.Net
	}
	fits := func(id, host, gate string) bool {
		return d.netFits(id, MaxHops, func(id string) string {
			if id == host {
				return to
			}
			return netOf(id)
		}, func(n string) []string {
			x, _ := d.Network(n)
			if n == to && gate != "" {
				return append(slices.Clone(x.Gates), gate)
			}
			return x.Gates
		})
	}
	if !fits(to, host, gate) {
		return false
	}
	if (host == "" || !d.IsGate(host)) && (gate == "" || netOf(gate) == "") {
		return true // no way gets longer; there may be thousands to ask about
	}
	return !slices.ContainsFunc(d.Networks, func(n Network) bool {
		return !fits(n.ID, host, gate) && fits(n.ID, "", "") // merges may have made one that never did
	})
}

func (d *Data) netFits(id string, left int, netOf func(string) string, gates func(string) []string) bool {
	switch {
	case id == "":
		return true
	case left == 0:
		return false
	}
	return !slices.ContainsFunc(gates(id), func(g string) bool { return !d.netFits(netOf(g), left-1, netOf, gates) })
}

// NetHost is the name under which the key of a server in the network id is
// kept: a private address may be another server's in another network.
func NetHost(hostPort, id string) string { return hostPort + " via " + id }

// SplitNetHost is the reverse of NetHost; id is "" for a server without a network.
func SplitNetHost(s string) (hostPort, id string) {
	hostPort, id, _ = strings.Cut(s, " via ")
	return hostPort, id
}

// upgradeVia turns the servers in between of early test builds (Host.Via) into
// networks. Their IDs come from the server's, so that each device makes the same.
func (d *Data) upgradeVia() {
	for i := range d.Hosts {
		h := &d.Hosts[i]
		if h.Via == "" {
			continue
		}
		gate, ok := d.Host(h.Via)
		id := "via-" + h.Via
		if _, known := d.Network(id); !known {
			n := Network{ID: id, Name: gate.Title(), Order: len(d.Networks)}
			if ok {
				n.Gates = []string{gate.ID}
			}
			d.Networks = append(d.Networks, n)
		}
		if h.Net == "" {
			h.Net = id
		}
		h.Via = ""
		if !ok {
			continue
		}
		old, name := NetHost(h.hostPort(), gate.hostPort()), NetHost(h.hostPort(), id)
		if k, ok := d.KnownHost(old); ok {
			if _, has := d.KnownHost(name); !has {
				k.Host = name
				d.PutKnownHost(k)
			}
			d.DeleteKnownHost(old)
		}
	}
}

func (h Host) hostPort() string { return net.JoinHostPort(h.Addr, strconv.Itoa(cmp.Or(h.Port, 22))) }

// tidyNetworks follows a merge, in which one side may have deleted a server or
// network that the other had just begun to use.
func (d *Data) tidyNetworks(hostGone func(string) bool) {
	for i := range d.Networks {
		d.Networks[i].Gates = filter(d.Networks[i].Gates, func(id string) bool { return !hostGone(id) })
	}
	for i, h := range d.Hosts {
		if _, ok := d.Network(h.Net); !ok && h.Net != "" {
			d.Hosts[i].Net = ""
		}
	}
}
