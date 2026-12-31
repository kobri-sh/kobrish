//go:build darwin && !ios

package netcheck

import "net/netip"

func newPinger(addr netip.Addr) (pinger, error) { return newProgram(addr) }
