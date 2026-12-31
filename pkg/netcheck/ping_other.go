//go:build ios || !(linux || darwin || windows)

package netcheck

import "net/netip"

func newPinger(netip.Addr) (pinger, error) { return nil, ErrNoPing }
