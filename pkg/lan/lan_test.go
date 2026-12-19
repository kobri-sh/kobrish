package lan

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// pipe gives two ends of a TCP connection on loopback.
func pipe(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ch := make(chan net.Conn, 1)
	go func() {
		c, _ := l.Accept()
		ch <- c
	}()
	a, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b := <-ch
	t.Cleanup(func() { a.Close(); b.Close() })
	for _, c := range []net.Conn{a, b} {
		c.SetDeadline(time.Now().Add(20 * time.Second))
	}
	return b, a // accepted, dialed
}

type result[T any] struct {
	v   T
	err error
}

func async[T any](f func() (T, error)) chan result[T] {
	ch := make(chan result[T], 1)
	go func() { v, err := f(); ch <- result[T]{v, err} }()
	return ch
}

func pair(t *testing.T, a, b net.Conn) (*Pairing, *Pairing) {
	t.Helper()
	ra := async(func() (*Pairing, error) { return PairOffer(a) })
	pb, err := PairJoin(b)
	if err != nil {
		t.Fatal(err)
	}
	r := <-ra
	if r.err != nil {
		t.Fatal(r.err)
	}
	return r.v, pb
}

func TestPairing(t *testing.T) {
	a, b := pipe(t)
	pa, pb := pair(t, a, b)
	if pa.Number != pb.Number || len(pa.Number) != 9 {
		t.Fatalf("numbers %q %q", pa.Number, pb.Number)
	}
	ra := async(func() (bool, error) { return true, pa.Confirm(true) })
	if err := pb.Confirm(true); err != nil {
		t.Fatal(err)
	}
	if r := <-ra; r.err != nil {
		t.Fatal(r.err)
	}
	if err := pa.Conn.Send([]byte("sync key")); err != nil {
		t.Fatal(err)
	}
	if got, err := pb.Conn.Recv(); err != nil || string(got) != "sync key" {
		t.Fatalf("%q %v", got, err)
	}

	// Another pairing gives another number.
	a2, b2 := pipe(t)
	pa2, _ := pair(t, a2, b2)
	if pa2.Number == pa.Number {
		t.Error("same number twice")
	}
}

func TestPairingRejected(t *testing.T) {
	a, b := pipe(t)
	pa, pb := pair(t, a, b)
	ra := async(func() (bool, error) { return true, pa.Confirm(true) })
	if err := pb.Confirm(false); !errors.Is(err, ErrRejected) {
		t.Fatal(err)
	}
	if r := <-ra; !errors.Is(r.err, ErrRejected) {
		t.Fatalf("offering side: %v", r.err)
	}
}

// relay passes frames between two connections, letting edit change them.
// n counts frames in each direction.
func relay(from, to net.Conn, edit func(n int, f []byte) []byte) {
	for n := 1; ; n++ {
		f, err := readFrame(from, maxFrame)
		if err != nil {
			to.Close()
			return
		}
		if edit != nil {
			f = edit(n, f)
		}
		if writeFrame(to, f) != nil {
			return
		}
	}
}

// Someone in between who pairs with each side separately gets two
// different numbers on the two screens.
func TestPairingManInTheMiddle(t *testing.T) {
	a, ma := pipe(t) // A <-> M
	mb, b := pipe(t) // M <-> B
	rm := async(func() (*Pairing, error) { return PairJoin(ma) })
	ra := async(func() (*Pairing, error) { return PairOffer(a) })
	rmb := async(func() (*Pairing, error) { return PairOffer(mb) })
	pb, err := PairJoin(b)
	if err != nil {
		t.Fatal(err)
	}
	pa := (<-ra).v
	<-rm
	<-rmb
	if pa.Number == pb.Number {
		t.Fatal("the numbers match through a man in the middle")
	}
}

func TestPairingTampered(t *testing.T) {
	for _, c := range []struct {
		name    string
		toA     bool // edit frames going to A, else to B
		frame   int
		joinErr bool // PairJoin itself fails
	}{
		{"revealed keys", false, 2, true},  // B checks them against the commitment
		{"kem ciphertext", true, 2, false}, // caught when confirming
	} {
		t.Run(c.name, func(t *testing.T) {
			a, ma := pipe(t)
			mb, b := pipe(t)
			flip := func(n int, f []byte) []byte {
				if n == c.frame {
					f = append([]byte(nil), f...)
					f[len(f)/2] ^= 1
				}
				return f
			}
			if c.toA {
				go relay(mb, ma, flip)
				go relay(ma, mb, nil)
			} else {
				go relay(mb, ma, nil)
				go relay(ma, mb, flip)
			}
			ra := async(func() (*Pairing, error) { return PairOffer(a) })
			pb, err := PairJoin(b)
			if c.joinErr {
				if !errors.Is(err, ErrAuth) {
					t.Fatalf("join: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			pa := (<-ra).v
			ca := async(func() (bool, error) { return true, pa.Confirm(true) })
			errB := pb.Confirm(true)
			errA := (<-ca).err
			if errA == nil || errB == nil {
				t.Fatalf("a changed ciphertext went through: %v, %v", errA, errB)
			}
		})
	}
}

func TestSyncSession(t *testing.T) {
	key := make([]byte, 32)
	key[0] = 1
	a, b := pipe(t)
	ra := async(func() (*Conn, error) { return SyncAccept(a, key) })
	cb, err := SyncDial(b, key)
	if err != nil {
		t.Fatal(err)
	}
	ca := (<-ra).v
	if err := cb.Send([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if got, err := ca.Recv(); err != nil || string(got) != "hello" {
		t.Fatalf("%q %v", got, err)
	}

	// Another key: both sides refuse.
	other := make([]byte, 32)
	a, b = pipe(t)
	ra = async(func() (*Conn, error) { return SyncAccept(a, key) })
	if _, err := SyncDial(b, other); !errors.Is(err, ErrAuth) {
		t.Fatalf("dial with another key: %v", err)
	}
	b.Close()
	if r := <-ra; r.err == nil {
		t.Fatal("accepted a device without the key")
	}

	// A changed message is refused.
	a, b = pipe(t)
	ra = async(func() (*Conn, error) { return SyncAccept(a, key) })
	cb, _ = SyncDial(b, key)
	ca = (<-ra).v
	go func() {
		f := []byte("payload")
		var nonce [12]byte
		sealed := cb.send.Seal(nil, nonce[:], f, nil)
		sealed[0] ^= 1
		writeFrame(b, sealed)
	}()
	if _, err := ca.Recv(); !errors.Is(err, ErrProtocol) {
		t.Fatalf("tampered: %v", err)
	}
}

func TestExchange(t *testing.T) {
	key := make([]byte, 32)
	da, db := store.NewData(), store.NewData()
	ca, _ := store.NewLANSyncConfig()
	da.Sync = &ca
	da.PutHost(store.Host{ID: "a1", Name: "web", Addr: "web", User: "u"})
	cb := store.PairedSyncConfig(key, "", "")
	cb.Device = "devB"
	db.Sync = &cb
	db.PutHost(store.Host{ID: "b1", Name: "pi", Addr: "pi", User: "u"})

	a, b := pipe(t)
	ra := async(func() (*Conn, error) { return SyncAccept(a, key) })
	connB, err := SyncDial(b, key)
	if err != nil {
		t.Fatal(err)
	}
	connA := (<-ra).v

	var snap *store.PeerMerge
	rA := async(func() (Peer, error) {
		return Answer(connA, Peer{Device: da.Sync.Device, Name: "A"},
			func(p Peer) (*store.Data, error) { snap = da.PeerSnapshot(p.Device); return da.Shared(), nil },
			func(p Peer, m *store.Data) error { da.ApplyPeer(snap, m); return nil })
	})
	var pm *store.PeerMerge
	peer, err := Merge(connB, Peer{Device: "devB", Name: "B"}, func(p Peer, theirs *store.Data) (*store.Data, error) {
		pm = db.MergePeer(p.Device, theirs)
		return pm.Merged, nil
	})
	if err != nil {
		t.Fatal(err, (<-rA).err)
	}
	db.ApplyPeer(pm, nil)
	r := <-rA
	if r.err != nil || r.v.Name != "B" || peer.Name != "A" {
		t.Fatalf("%v %+v %+v", r.err, r.v, peer)
	}
	for _, d := range []*store.Data{da, db} {
		if len(d.Hosts) != 2 {
			t.Fatalf("hosts %+v", d.Hosts)
		}
	}

	// A device never syncs with itself (two windows).
	a, b = pipe(t)
	ra = async(func() (*Conn, error) { return SyncAccept(a, key) })
	connB, _ = SyncDial(b, key)
	connA = (<-ra).v
	go Answer(connA, Peer{Device: "same"}, func(Peer) (*store.Data, error) { return da.Shared(), nil }, func(Peer, *store.Data) error { return nil })
	if _, err := Merge(connB, Peer{Device: "same"}, nil); !errors.Is(err, ErrSameDevice) && !errors.Is(err, io.EOF) {
		t.Fatalf("same device: %v", err)
	}
}

func TestDiscovery(t *testing.T) {
	pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := pc.LocalAddr().(*net.UDPAddr).Port
	pc.Close()
	key := []byte("0123456789abcdef0123456789abcdef")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan Found, 4)
	if err := Listen(ctx, port, func(f Found) { got <- f }); err != nil {
		t.Fatal(err)
	}
	if err := Announce(ctx, Announcement{Kind: KindSync, Port: 4242, Inst: "x", Tag: Tag(key, time.Now())}, port, "127.0.0.1:"+strconv.Itoa(port)); err != nil {
		t.Fatal(err)
	}
	select {
	case f := <-got:
		if f.Kind != KindSync || f.Addr != "127.0.0.1:4242" || !TagMatches(key, f.Tag, time.Now()) {
			t.Fatalf("%+v", f)
		}
		if TagMatches([]byte("another key, another key, abcdef"), f.Tag, time.Now()) {
			t.Fatal("tag matches another key")
		}
		if TagMatches(key, f.Tag, time.Now().Add(time.Hour)) {
			t.Fatal("tag still matches an hour later")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("announcement not heard")
	}
	if ip := LocalIP(); ip == "" {
		t.Log("no network address (no route); fine in a sandbox")
	}
}

// A device whose broadcasts get nowhere (some phones) is still found: the
// searching side asks, and it answers that one directly.
func TestDiscoveryBySeek(t *testing.T) {
	var port int
	for i := 0; i < 20 && port == 0; i++ {
		pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		p := pc.LocalAddr().(*net.UDPAddr).Port
		pc.Close()
		if q, err := net.ListenUDP("udp4", &net.UDPAddr{Port: p + 1}); err == nil {
			q.Close()
			port = p
		}
	}
	if port == 0 {
		t.Skip("no two free ports")
	}
	seekExtra = []string{"127.0.0.1:" + strconv.Itoa(port+1)}
	defer func() { seekExtra = nil }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The announcement itself goes nowhere: no broadcast, no extra address.
	if err := Announce(ctx, Announcement{Kind: KindPair, Port: 4243, Inst: "phone", Name: "Phone"}, port); err != nil {
		t.Fatal(err)
	}
	got := make(chan Found, 4)
	if err := Listen(ctx, port, func(f Found) { got <- f }); err != nil {
		t.Fatal(err)
	}
	select {
	case f := <-got:
		if f.Kind != KindPair || f.Name != "Phone" || f.Addr != "127.0.0.1:4243" {
			t.Fatalf("%+v", f)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("not found by asking")
	}
}

// A device in "Sync with nearby devices" reaching one that waits to pair:
// both say so, instead of "unexpected".
func TestWrongOption(t *testing.T) {
	a, b := pipe(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	done := make(chan error, 1)
	go func() {
		_, err := PairOffer(a)
		a.Close()
		done <- err
	}()
	if _, err := SyncDial(b, key); !errors.Is(err, ErrOtherPairs) {
		t.Fatalf("dialer: %v", err)
	}
	b.Close()
	if err := <-done; !errors.Is(err, ErrOtherSyncs) {
		t.Fatalf("offer: %v", err)
	}
}

// "Join a nearby device" reaching one in "Sync with nearby devices": both
// would wait for the other to speak; the syncing one says what it is.
func TestJoinReachesNearby(t *testing.T) {
	firstWait = 100 * time.Millisecond
	defer func() { firstWait = 5 * time.Second }()
	a, b := pipe(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	done := make(chan error, 1)
	go func() {
		_, err := SyncAccept(a, key)
		done <- err
	}()
	start := time.Now()
	if _, err := PairJoin(b); !errors.Is(err, ErrNotOffering) {
		t.Fatalf("joiner: %v", err)
	}
	b.Close()
	if err := <-done; !errors.Is(err, ErrOtherJoins) {
		t.Fatalf("nearby: %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("took %v", time.Since(start))
	}
}
