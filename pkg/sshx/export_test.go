package sshx

import "time"

// FastProbes shortens the waits of patient.go; the result restores them.
func FastProbes() func() {
	a, b, c := probeEvery, graceMin, graceMax
	probeEvery, graceMin, graceMax = 100*time.Millisecond, 300*time.Millisecond, 500*time.Millisecond
	return func() { probeEvery, graceMin, graceMax = a, b, c }
}

// ShortHandshake shortens handshakeTimeout; the result restores it.
func ShortHandshake(d time.Duration) func() {
	old := handshakeTimeout
	handshakeTimeout = d
	return func() { handshakeTimeout = old }
}
