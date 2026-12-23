//go:build !linux

// Design: docs/architecture/iface/management.md -- what a host sees of a packet a network instance refuses
// Related: iface_packets_source_linux.go -- the same on Linux, where the error queue names the router

package fixture

import "net"

// watchPacketErrors does nothing here: only Linux says which router sent an ICMP error.
func watchPacketErrors(*net.UDPConn) error { return nil }

// packetErrorSource answers no router, so no error counts as one from a router.
func packetErrorSource(*net.UDPConn) (string, error) { return "", nil }
