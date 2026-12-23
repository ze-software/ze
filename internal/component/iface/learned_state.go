// Design: docs/architecture/iface/logical-name-resolution.md -- a VLAN unit's learned state lives on <entry>.<vlan-id>
// Related: register.go -- reconcileDHCP, suppressRAForConfig, applyPendingConfig

package iface

import (
	"log/slog"

	"github.com/ze-software/ze/pkg/ze"
)

// dhcpAutoUnit is the unit label of the client dhcp-auto starts. An operator may
// give a unit the same label.
const dhcpAutoUnit = "default"

// configuredDHCP returns the DHCP clients cfg asks for by name: one per enabled
// unit that enables a family, and one per pppoe-client that enables DHCPv6. The
// client dhcp-auto discovers is not among them, because naming it means looking
// at the host.
func configuredDHCP(cfg *ifaceConfig) map[dhcpUnitKey]dhcpParams {
	desired := make(map[dhcpUnitKey]dhcpParams)
	if cfg == nil {
		return desired
	}

	// Collect from every interface kind that carries units, disabled entries
	// and disabled units excluded (forEachEnabledUnit, config_apply.go). A
	// client on a disabled interface completes a lease and installs the
	// address on a link the operator took out of service, which is the same
	// instruction desiredState already obeys when it installs none of that
	// interface's configured addresses.
	forEachEnabledUnit(cfg, func(name string, u *unitEntry) {
		var dhcp *dhcpUnitConfig
		var dhcpv6 *dhcpv6UnitConfig
		if u.IPv4 != nil {
			dhcp = u.IPv4.DHCP
		}
		if u.IPv6 != nil {
			dhcpv6 = u.IPv6.DHCPv6
		}
		v4 := dhcp != nil && dhcp.Enabled
		v6 := dhcpv6 != nil && dhcpv6.Enabled
		if !v4 && !v6 {
			return
		}
		// The entry's logical name composes the VLAN's logical name here, not a
		// kernel name: the client resolves it, through the parent's selector
		// when the entry has one (selectedUnitMap, resolve.go).
		key := dhcpUnitKey{ifaceName: unitOSName(name, u), unit: u.Label}
		p := dhcpParams{v4: v4, v6: v6, routePriority: u.RoutePriority, routePrioritySet: u.RoutePrioritySet}
		if dhcp != nil {
			p.hostname = dhcp.Hostname
			p.clientID = dhcp.ClientID
		}
		if dhcpv6 != nil {
			p.pdRequested = dhcpv6.PDRequested
			p.pdLength = dhcpv6.PDLength
			p.duid = dhcpv6.DUID
		}
		desired[key] = p
	})
	// A pppoe-client's DHCPv6 client runs on its session device, named by
	// the client. The worker retries the device until a session creates it
	// and IPv6CP installs the link-local it binds to (dhcp v6Worker.open).
	// The device has no hardware address, so the DUID-LL and the IAIDs come
	// from the source interface the session rides on.
	for i := range cfg.PPPoEClient {
		e := &cfg.PPPoEClient[i]
		if e.Disable {
			continue
		}
		if !e.IPv6.Enabled {
			continue
		}
		if !e.IPv6.DHCPv6.Enabled {
			continue
		}
		key := dhcpUnitKey{ifaceName: e.Name, unit: pppoeClientDHCPUnit}
		desired[key] = dhcpParams{
			v6: true, routePriority: e.RoutePriority,
			pdRequested: e.IPv6.DHCPv6.PDRequested, pdLength: e.IPv6.DHCPv6.PDLength,
			duid: e.IPv6.DHCPv6.DUID, duidDevice: e.SourceInterface,
			instance: cfg.instanceOf(e.Name).Instance,
		}
	}
	return desired
}

// takesDevice reports whether cfg puts device in a named network instance. It says so too
// when it cannot read the devices: a client stopped for that starts again after the apply.
func (cfg *ifaceConfig) takesDevice(device string) bool {
	if !cfg.hasInstances() {
		return false
	}
	b := GetBackend()
	if b == nil {
		return true
	}
	infos, err := b.ListInterfaces()
	// refuse-by-default: guards releaseDepartedState -- a client that is stopped for nothing starts again
	if err != nil {
		return true
	}
	layout := cfg.instanceLayout(cfg.bindDevices(infos))
	return !layout.inDefault(device)
}

// releaseDepartedState stops every DHCP client next no longer asks for, or
// asks for in another network instance, and
// hands the IPv6 default routes of every interface next no longer names back to
// the kernel. It MUST run before next is applied, and before an interface
// changes its instance: a lease would go with it. The apply deletes the VLANs
// next dropped and publishes next's hardware selectors. After it, a client has
// no device to send its DHCPv6 Release from, and no way to find the device that
// still holds its address and its route.
//
// It starts nothing. The caller MUST run reconcileDHCP and suppressRAForConfig
// afterwards, for next when the apply succeeded and for the previous config
// when it failed. The caller MUST hold dhcpMu.
func releaseDepartedState(next *ifaceConfig, active map[dhcpUnitKey]dhcpEntry, suppressed map[string]bool, routers map[routerKey]routerEntry, priorities map[string]int, eb ze.EventBus, log *slog.Logger) {
	desired := configuredDHCP(next)
	// Which interface dhcp-auto runs on is reconcileDHCP's question.
	auto := next.DHCPAuto && !dhcpDeclared(next)
	for key := range active {
		entry := active[key]
		if want, stays := desired[key]; stays && want.instance == entry.params.instance {
			continue
		}
		if auto && key.unit == dhcpAutoUnit && !next.takesDevice(key.ifaceName) {
			continue
		}
		log.Info("interface: stopping DHCP client", "iface", key.ifaceName, "unit", key.unit)
		entry.client.Stop()
		delete(active, key)
	}

	if eb == nil {
		return
	}
	written := writtenRoutePriorities(next)
	var departed []string
	for name := range suppressed {
		if _, stays := written[name]; !stays {
			departed = append(departed, name)
		}
	}
	for _, name := range departed {
		// Ze installs no further ::/0 on an interface it is giving back
		// (handleRouterDiscovered reads this map).
		delete(priorities, name)
		restoreAcceptRaDefrtr(name, suppressed, routers, eb, log)
	}
}
