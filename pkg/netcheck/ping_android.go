package netcheck

import (
	"errors"
	"net/netip"
)

// Android ends apps that start programs.
func newProgram(netip.Addr) (pinger, error) { return nil, errors.New("no program") }
