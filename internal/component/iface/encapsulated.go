// Design: docs/architecture/iface/management.md -- which interfaces get their packets inside packets of another device
// Related: running_config.go -- runningConfig, the config this file reads
// Related: instance_route.go -- InDefaultInstance, the other question about a name of the running config

package iface

import "strings"

// IsEncapsulated reports whether the running config makes the interface name a tunnel, a
// WireGuard or XFRM interface, a PPPoE client, or a VLAN unit of one. The packets of such an
// interface also count on the device that carries them, which can be in another network
// instance. Safe for concurrent use.
func IsEncapsulated(name string) bool {
	cfg := runningConfig.Load()
	if cfg == nil {
		return false
	}
	holds := func(entry string) bool {
		return name == entry || strings.HasPrefix(name, entry+".")
	}
	for i := range cfg.Tunnel {
		if holds(cfg.Tunnel[i].Name) {
			return true
		}
	}
	for i := range cfg.Wireguard {
		if holds(cfg.Wireguard[i].Name) {
			return true
		}
	}
	for i := range cfg.XFRM {
		if holds(cfg.XFRM[i].Name) {
			return true
		}
	}
	for i := range cfg.PPPoEClient {
		if holds(cfg.PPPoEClient[i].Name) {
			return true
		}
	}
	return false
}
