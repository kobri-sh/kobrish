package netcheck

import (
	"context"
	"encoding/binary"
	"net/netip"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	iphlpapi        = windows.NewLazySystemDLL("iphlpapi.dll")
	icmpCreateFile  = iphlpapi.NewProc("IcmpCreateFile")
	icmp6CreateFile = iphlpapi.NewProc("Icmp6CreateFile")
	icmpCloseHandle = iphlpapi.NewProc("IcmpCloseHandle")
	icmpSendEcho    = iphlpapi.NewProc("IcmpSendEcho")
	icmp6SendEcho2  = iphlpapi.NewProc("Icmp6SendEcho2")

	kernel32  = windows.NewLazySystemDLL("kernel32.dll")
	counter   = kernel32.NewProc("QueryPerformanceCounter")
	frequency = kernel32.NewProc("QueryPerformanceFrequency")
)

// ticks and since measure a reply. Go's own clock goes in steps of half a
// millisecond or more on Windows, and a server nearby would answer in 0.00 ms.
func ticks() (n int64) {
	counter.Call(uintptr(unsafe.Pointer(&n)))
	return n
}

func since(start int64) time.Duration {
	var f int64
	frequency.Call(uintptr(unsafe.Pointer(&f)))
	return time.Duration(float64(ticks()-start) / float64(max(f, 1)) * float64(time.Second))
}

// winPing uses the functions that Windows has for every program.
type winPing struct {
	h    uintptr
	addr netip.Addr
}

func newPinger(addr netip.Addr) (pinger, error) {
	open := icmpCreateFile
	if addr.Is6() {
		open = icmp6CreateFile
	}
	if err := open.Find(); err != nil {
		return nil, err
	}
	h, _, err := open.Call()
	if windows.Handle(h) == windows.InvalidHandle {
		return nil, err
	}
	return &winPing{h, addr}, nil
}

func (p *winPing) Close() error {
	icmpCloseHandle.Call(p.h)
	return nil
}

// ICMP_ECHO_REPLY up to its Options. Its pointer aligns what follows.
type echoReply struct {
	Address, Status, RoundTrip uint32
	DataSize, Reserved         uint16
	Data                       uintptr
	TTL, Tos, Flags, OptSize   uint8
}

func (p *winPing) ping(_ context.Context, _ int, wait time.Duration) (Reply, error) {
	data := make([]byte, 32)
	buf := make([]uint64, 64) // aligned for the reply
	size := uintptr(len(buf) * 8)
	ms := uintptr(wait / time.Millisecond)
	start := ticks()
	if p.addr.Is4() {
		to := p.addr.As4()
		n, _, err := icmpSendEcho.Call(p.h, uintptr(binary.LittleEndian.Uint32(to[:])), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0,
			uintptr(unsafe.Pointer(&buf[0])), size, ms)
		took := since(start)
		if n == 0 {
			return winFailed(err)
		}
		e := (*echoReply)(unsafe.Pointer(&buf[0]))
		r := winStatus(e.Status, took)
		if r.Kind == Answered {
			r.TTL = int(e.TTL)
		} else if r.Kind == Unreachable {
			var from [4]byte
			binary.LittleEndian.PutUint32(from[:], e.Address)
			r.From = netip.AddrFrom4(from)
		}
		return r, nil
	}
	from := windows.RawSockaddrInet6{Family: windows.AF_INET6}
	to := windows.RawSockaddrInet6{Family: windows.AF_INET6, Addr: p.addr.As16()}
	n, _, err := icmp6SendEcho2.Call(p.h, 0, 0, 0, uintptr(unsafe.Pointer(&from)), uintptr(unsafe.Pointer(&to)),
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0, uintptr(unsafe.Pointer(&buf[0])), size, ms)
	took := since(start)
	if n == 0 {
		return winFailed(err)
	}
	// ICMPV6_ECHO_REPLY: a packed address of 26 bytes, then the status.
	raw := (*[32]byte)(unsafe.Pointer(&buf[0]))
	r := winStatus(binary.LittleEndian.Uint32(raw[28:]), took)
	if r.Kind == Unreachable {
		r.From = netip.AddrFrom16([16]byte(raw[6:22]))
	}
	return r, nil
}

func winStatus(status uint32, took time.Duration) Reply {
	switch {
	case status == 0:
		return Reply{Kind: Answered, Time: took}
	case status >= 11002 && status <= 11005, status == 11045: // IP_DEST_…_UNREACHABLE
		return Reply{Kind: Unreachable}
	}
	return Reply{}
}

// winFailed is for calls without a reply: the reason is in the last error.
func winFailed(err error) (Reply, error) {
	no, ok := err.(windows.Errno)
	switch {
	case ok && (no >= 11000 && no < 11100): // IP_STATUS
		return winStatus(uint32(no), 0), nil
	case ok && (no == windows.ERROR_NETWORK_UNREACHABLE || no == windows.ERROR_HOST_UNREACHABLE):
		return Reply{Kind: Unreachable}, nil
	}
	return Reply{}, err
}
