// Design: docs/architecture/bgp/interface-event-reactions.md -- the addresses of the default network instance
// Overview: connected.go -- InterfacePrefixes, which reads these addresses

//go:build !linux

package network

import (
	"fmt"
	"net"
)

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

// interfaceAddressesInInstance answers the addresses InterfaceAddrsInInstance
// answers, each with the name of its interface.
func interfaceAddressesInInstance(instance string) ([]InterfaceAddress, error) {
	if !isDefaultInstance(instance) {
		return nil, nil
	}
	links, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list interfaces: %w", err)
	}
	var out []InterfaceAddress
	for i := range links {
		addrs, err := links[i].Addrs()
		if err != nil {
			return nil, fmt.Errorf("list the addresses of interface %q: %w", links[i].Name, err)
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			prefix, ok := prefixOfNet(ipNet)
			if !ok {
				continue
			}
			out = append(out, InterfaceAddress{Interface: links[i].Name, Prefix: prefix})
		}
	}
	return out, nil
}
