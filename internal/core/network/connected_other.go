// Design: docs/architecture/bgp/interface-event-reactions.md -- the addresses of the default network instance
// Overview: connected.go -- InterfacePrefixes, which reads these addresses

//go:build !linux

package network

import "net"

// InterfaceAddrs answers every address of the host: a named network instance exists on
// Linux only.
func InterfaceAddrs() ([]net.Addr, error) { return net.InterfaceAddrs() }
