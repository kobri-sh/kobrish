//go:build !linux || android

package sshx

import "net"

func persist(net.Conn) {}
