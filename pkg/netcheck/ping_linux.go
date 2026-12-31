package netcheck

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// socket sends pings without a program or rights of its own, where the kernel
// allows that (net.ipv4.ping_group_range: always on Android, most distributions).
type socket struct {
	fd int
	v6 bool
}

func newPinger(addr netip.Addr) (pinger, error) {
	s, err := newSocket(addr)
	if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) || errors.Is(err, unix.EPROTONOSUPPORT) {
		return newProgram(addr)
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}

func newSocket(addr netip.Addr) (pinger, error) {
	s := &socket{v6: addr.Is6()}
	family, proto := unix.AF_INET, unix.IPPROTO_ICMP
	var to unix.Sockaddr = &unix.SockaddrInet4{}
	if s.v6 {
		family, proto = unix.AF_INET6, unix.IPPROTO_ICMPV6
		sa := &unix.SockaddrInet6{Addr: addr.As16()}
		if ifc, err := net.InterfaceByName(addr.Zone()); addr.Zone() != "" && err == nil {
			sa.ZoneId = uint32(ifc.Index)
		}
		to = sa
	} else {
		to = &unix.SockaddrInet4{Addr: addr.As4()}
	}
	fd, err := unix.Socket(family, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, proto)
	if err != nil {
		return nil, err
	}
	s.fd = fd
	if s.v6 {
		unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_RECVERR, 1)
		unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_RECVHOPLIMIT, 1)
	} else {
		unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_RECVERR, 1)
		unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_RECVTTL, 1)
	}
	if err := unix.Connect(fd, to); err != nil {
		if noWay(err) {
			return &nowhere{s}, nil
		}
		unix.Close(fd)
		return nil, err
	}
	return s, nil
}

// nowhere is a socket for an address that this device has no route to.
type nowhere struct{ *socket }

func (nowhere) ping(context.Context, int, time.Duration) (Reply, error) {
	return Reply{Kind: Unreachable}, nil
}

func noWay(err error) bool {
	return errors.Is(err, unix.ENETUNREACH) || errors.Is(err, unix.EHOSTUNREACH) || errors.Is(err, unix.ENETDOWN) || errors.Is(err, unix.EHOSTDOWN)
}

func (s *socket) Close() error { return unix.Close(s.fd) }

func (s *socket) ping(ctx context.Context, seq int, wait time.Duration) (Reply, error) {
	msg := make([]byte, 64) // the kernel fills in the identifier and the checksum
	msg[0] = 8
	if s.v6 {
		msg[0] = 128
	}
	msg[6], msg[7] = byte(seq>>8), byte(seq)
	start := time.Now()
	err := unix.Send(s.fd, msg, 0)
	if err != nil && noWay(err) { // perhaps that of the one before
		if r, ok := s.failed(); ok && r.Seq == seq {
			return r, nil
		}
		err = unix.Send(s.fd, msg, 0)
	}
	if err != nil {
		if noWay(err) {
			return Reply{Kind: Unreachable}, nil
		}
		return Reply{}, err
	}
	for {
		left := wait - time.Since(start)
		if left <= 0 || ctx.Err() != nil {
			return Reply{}, nil
		}
		fds := []unix.PollFd{{Fd: int32(s.fd), Events: unix.POLLIN}}
		if _, err := unix.Poll(fds, int(min(left, 200*time.Millisecond)/time.Millisecond)+1); err != nil && !errors.Is(err, unix.EINTR) {
			return Reply{}, err
		}
		if fds[0].Revents&unix.POLLERR != 0 {
			if r, ok := s.failed(); ok && r.Seq == seq {
				return r, nil
			}
		}
		if fds[0].Revents&unix.POLLIN != 0 {
			if r, ok := s.read(); ok && r.Seq == seq {
				r.Time = time.Since(start)
				return r, nil
			}
		}
	}
}

func (s *socket) read() (r Reply, ok bool) {
	buf, oob := make([]byte, 256), make([]byte, 128)
	n, oobn, _, _, err := unix.Recvmsg(s.fd, buf, oob, unix.MSG_DONTWAIT)
	if err != nil || n < 8 || buf[0] != 0 && !s.v6 || buf[0] != 129 && s.v6 {
		return r, false
	}
	r = Reply{Kind: Answered, Seq: int(buf[6])<<8 | int(buf[7])}
	for _, m := range control(oob[:oobn]) {
		if m.Header.Level == unix.IPPROTO_IP && m.Header.Type == unix.IP_TTL ||
			m.Header.Level == unix.IPPROTO_IPV6 && m.Header.Type == unix.IPV6_HOPLIMIT {
			if len(m.Data) >= 4 {
				r.TTL = int(*(*int32)(unsafe.Pointer(&m.Data[0])))
			}
		}
	}
	return r, true
}

// failed reads what was said about one of the pings instead of an answer.
func (s *socket) failed() (r Reply, ok bool) {
	buf, oob := make([]byte, 256), make([]byte, 256)
	n, oobn, _, _, err := unix.Recvmsg(s.fd, buf, oob, unix.MSG_ERRQUEUE|unix.MSG_DONTWAIT)
	if err != nil || n < 8 {
		return r, false
	}
	r = Reply{Kind: Unreachable, Seq: int(buf[6])<<8 | int(buf[7])}
	const size = int(unsafe.Sizeof(unix.SockExtendedErr{}))
	for _, m := range control(oob[:oobn]) {
		if len(m.Data) < size || m.Header.Level != unix.IPPROTO_IP && m.Header.Level != unix.IPPROTO_IPV6 {
			continue
		}
		e := (*unix.SockExtendedErr)(unsafe.Pointer(&m.Data[0]))
		if e.Origin != unix.SO_EE_ORIGIN_ICMP && e.Origin != unix.SO_EE_ORIGIN_ICMP6 {
			continue
		}
		// The address of who said it comes after it, as a sockaddr.
		switch at := m.Data[size:]; {
		case !s.v6 && len(at) >= 8:
			r.From, _ = netip.AddrFromSlice(at[4:8])
		case s.v6 && len(at) >= 24:
			r.From, _ = netip.AddrFromSlice(at[8:24])
		}
	}
	return r, true
}

func control(oob []byte) []unix.SocketControlMessage {
	all, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return nil
	}
	return all
}
