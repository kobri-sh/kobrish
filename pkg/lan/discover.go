package lan

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net"
	"strconv"
	"time"
)

// Devices find each other with a small UDP broadcast once a second, sent
// only while the Wi-Fi screen is open. A pairing offer carries the device's
// name; a sync announcement carries only a tag that devices with the same
// sync key recognise and that changes every 10 minutes, so it tells nobody
// else which devices belong together.

// Port is the UDP port of the announcements.
const Port = 47821

const (
	KindPair = "pair"
	KindSync = "sync"
	kindSeek = "seek" // a device searching asks who is there
	tagSlot  = 10 * time.Minute
)

// Announcement says a device is waiting for others.
type Announcement struct {
	App  string `json:"app"`            // "kobrish"
	Kind string `json:"kind"`           // KindPair or KindSync
	Port int    `json:"port"`           // TCP port to connect to
	Inst string `json:"inst"`           // random, per screen: to skip our own
	Name string `json:"name,omitempty"` // pairing only
	Tag  string `json:"tag,omitempty"`  // sync only
}

// Tag is the sync announcement's tag for key at time t.
func Tag(key []byte, t time.Time) string { return tagAt(key, t.Unix()/int64(tagSlot/time.Second)) }

func tagAt(key []byte, slot int64) string {
	h := hmac.New(sha512.New384, key)
	h.Write([]byte("kobrish lan tag v1"))
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(slot))
	h.Write(b[:])
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// TagMatches reports whether tag was made with key around now (clocks may
// differ by a slot).
func TagMatches(key []byte, tag string, now time.Time) bool {
	s := now.Unix() / int64(tagSlot/time.Second)
	for _, d := range []int64{0, -1, 1} {
		if hmac.Equal([]byte(tagAt(key, s+d)), []byte(tag)) {
			return true
		}
	}
	return false
}

// Announce broadcasts a every second until ctx ends. extra are more
// addresses to send to (tests; or a peer typed by hand).
//
// Some phones send no broadcast that reaches the others, though they hear
// them. So a device that searches (Listen) also asks, by broadcast to port+1,
// and the announcing side answers each asker directly, which always works.
func Announce(ctx context.Context, a Announcement, port int, extra ...string) error {
	a.App = "kobrish"
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	pc, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port + 1})
	if err != nil {
		// Another screen asks there already: announce without answering.
		if pc, err = net.ListenUDP("udp4", nil); err != nil {
			return err
		}
	}
	askers := make(chan *net.UDPAddr, 4)
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := pc.ReadFromUDP(buf)
			if err != nil {
				return
			}
			var q Announcement
			if json.Unmarshal(buf[:n], &q) != nil || q.App != "kobrish" || q.Kind != kindSeek {
				continue
			}
			select {
			case askers <- from:
			default:
			}
		}
	}()
	go func() {
		defer pc.Close()
		t := time.NewTicker(time.Second)
		defer t.Stop()
		var direct []*net.UDPAddr // askers, answered every second too
		for {
			for _, dst := range targets(port, extra) {
				pc.WriteToUDP(b, dst)
			}
			for _, dst := range direct {
				pc.WriteToUDP(b, dst)
			}
			select {
			case <-ctx.Done():
				return
			case from := <-askers:
				pc.WriteToUDP(b, from)
				if !hasAddr(direct, from) && len(direct) < 16 {
					direct = append(direct, from)
				}
				continue
			case <-t.C:
			}
		}
	}()
	return nil
}

func hasAddr(l []*net.UDPAddr, a *net.UDPAddr) bool {
	for _, b := range l {
		if b.IP.Equal(a.IP) && b.Port == a.Port {
			return true
		}
	}
	return false
}

// targets: the general broadcast address and each network's own (some
// routers pass only those), when the system lets us list them (Android
// doesn't).
func targets(port int, extra []string) []*net.UDPAddr {
	var out []*net.UDPAddr
	if NoBroadcast {
		goto extras
	}
	out = append(out, &net.UDPAddr{IP: net.IPv4bcast, Port: port})
	if ifs, err := net.Interfaces(); err == nil {
		for _, ifc := range ifs {
			if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagBroadcast == 0 || ifc.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := ifc.Addrs()
			for _, ad := range addrs {
				n, ok := ad.(*net.IPNet)
				if !ok || n.IP.To4() == nil {
					continue
				}
				ip, mask := n.IP.To4(), n.Mask
				if len(mask) == 16 {
					mask = mask[12:]
				}
				bc := make(net.IP, 4)
				for i := range bc {
					bc[i] = ip[i] | ^mask[i]
				}
				out = append(out, &net.UDPAddr{IP: bc, Port: port})
			}
		}
	} else if ip := net.ParseIP(LocalIP()).To4(); ip != nil && ip.IsPrivate() {
		// Android: guess the network from this device's address (most home
		// networks are /24). Phones that drop 255.255.255.255 often pass it.
		out = append(out, &net.UDPAddr{IP: net.IPv4(ip[0], ip[1], ip[2], 255), Port: port})
	}
extras:
	for _, e := range extra {
		if ad, err := net.ResolveUDPAddr("udp4", e); err == nil {
			out = append(out, ad)
		}
	}
	return out
}

// NoBroadcast keeps tests off the real network: announcements go only to
// the extra addresses.
var NoBroadcast bool

// seekExtra are more addresses Listen asks at (tests).
var seekExtra []string

// Found is an announcement heard, with the address to connect to.
type Found struct {
	Announcement
	Addr string // host:port for TCP
}

// Listen hears announcements on port until ctx ends; found runs on Listen's
// goroutine. It fails at once when the port can't be used (another window).
func Listen(ctx context.Context, port int, found func(Found)) error {
	pc, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port})
	if err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		pc.Close()
	}()
	ask := append([]string(nil), seekExtra...)
	go func() {
		// Ask from this socket, so the answers come here.
		q, _ := json.Marshal(Announcement{App: "kobrish", Kind: kindSeek})
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			for _, dst := range targets(port+1, ask) {
				pc.WriteToUDP(q, dst)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := pc.ReadFromUDP(buf)
			if err != nil {
				return
			}
			var a Announcement
			if json.Unmarshal(buf[:n], &a) != nil || a.App != "kobrish" || a.Port <= 0 || a.Port > 65535 {
				continue
			}
			if len(a.Name) > 64 {
				a.Name = a.Name[:64]
			}
			found(Found{Announcement: a, Addr: net.JoinHostPort(from.IP.String(), strconv.Itoa(a.Port))})
		}
	}()
	return nil
}

// LocalIP is this device's address on the network ("" if unknown), to show
// for typing on the other device. No packet is sent.
func LocalIP() string {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}
