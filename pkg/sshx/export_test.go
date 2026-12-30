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

// SetGateLinger changes gateLinger; the result restores it.
func SetGateLinger(d time.Duration) func() {
	old := gateLinger
	gateLinger = d
	return func() { gateLinger = old }
}

// ShortDirect shortens directKey; the result restores it.
func ShortDirect(d time.Duration) func() {
	old := directKey
	directKey = d
	return func() { directKey = old }
}
