// Design: docs/architecture/bgp/interface-event-reactions.md -- the addresses of the default network instance
// Overview: connected.go -- InterfacePrefixes, which reads these addresses

//go:build !linux

package network

import "net"

// InterfaceAddrs answers every address of the host: a named network instance exists on
// Linux only.
func InterfaceAddrs() ([]net.Addr, error) { return InterfaceAddrsInInstance("") }

// InterfaceAddrsInInstance answers every address of the host for the default
// instance and an empty slice for any named instance, because named network
// instances exist on Linux only and an absent instance never falls back to default.
func InterfaceAddrsInInstance(instance string) ([]net.Addr, error) {
	if isDefaultInstance(instance) {
		return net.InterfaceAddrs()
	}
	return nil, nil
}
