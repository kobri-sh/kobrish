package sshx

import "time"

// The waits of patient.go and gate.go are short in all tests. They aren't changed by one: a
// connection may still be waiting when its test is over.
func init() {
	probeEvery, graceMin, graceMax = 100*time.Millisecond, 300*time.Millisecond, 500*time.Millisecond
	gateLinger = 300 * time.Millisecond
}

// ShortHandshake shortens handshakeTimeout; the result restores it.
func ShortHandshake(d time.Duration) func() {
	old := handshakeTimeout
	handshakeTimeout = d
	return func() { handshakeTimeout = old }
}

// ShortDirect shortens directKey; the result restores it.
func ShortDirect(d time.Duration) func() {
	old := directKey
	directKey = d
	return func() { directKey = old }
}
