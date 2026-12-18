// Design: docs/exabgp/exabgp-migration.md -- ExaBGP defaults the migration states
// Overview: migrate.go -- copySimpleFields and migrateCapability write these values

package migration

import (
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/component/config"
)

// The ExaBGP neighbor leaves exabgpRouterID reads.
const (
	localAddressLeaf = "local-address"
	routerIDLeaf     = "router-id"
)

// exabgpRouterID answers the BGP Identifier the ExaBGP neighbor sent: the
// router-id it states, else its local-address when that is IPv4, in every
// release: 4.2 configuration/neighbor/__init__.py, ParseNeighbor.post, 5.0
// ParseNeighbor._post_neighbor, 6.0 bgp/neighbor/session.py, Session.infer.
//
// It answers false when the config gives neither: local-address is absent,
// auto, IPv6 or no address at all. ze then refuses the peer for the missing
// router-id, or for a local ip that is no address, and names the setting.
func exabgpRouterID(neighbor *config.Tree) (string, bool) {
	if v, ok := neighbor.Get(routerIDLeaf); ok {
		return v, true
	}
	v, ok := neighbor.Get(localAddressLeaf)
	if !ok {
		return "", false
	}
	addr, err := netip.ParseAddr(v)
	if err != nil {
		return "", false
	}
	if addr.Is4() {
		return v, true
	}
	return "", false
}

// exabgpHoldTimeDefault is the Hold Time ExaBGP offers in OPEN when a neighbor
// states none, the same 180 seconds in every release the migration reads:
//   - 4.2.25 configuration/neighbor/__init__.py: `neighbor.hold_time = local.get('hold-time', HoldTime(180))`
//   - 5.0.1 bgp/neighbor.py, Neighbor.defaults: `'hold-time': HoldTime(180),`
//   - 6.0 bgp/neighbor/settings.py, NeighborSettings: `hold_time: int = 180`
//
// Ze's own receive-hold-time defaults to 90 (ze-bgp-conf.yang, peer > timer),
// so a migrated peer left to that default would offer half the hold time the
// ExaBGP session did. Ze's default stays as it is: the migration states
// ExaBGP's value instead.
const exabgpHoldTimeDefault = "180"

// exabgpGracefulRestartTimeMax is the largest Restart Time the twelve-bit field
// carries. ExaBGP 6.0 caps the hold time it borrows for an unset Restart Time
// at it (bgp/neighbor/neighbor.py, Neighbor.infer:
// `restart_time = min(int(self.hold_time), GRACEFUL_RESTART_MAX_TIME)`).
const exabgpGracefulRestartTimeMax = 4095

// capabilityGracefulRestart is the capability keyword, the same in ExaBGP and ze.
const capabilityGracefulRestart = "graceful-restart"

// exabgpHoldTime answers the Hold Time the ExaBGP neighbor offered: the value
// it states, else ExaBGP's default.
func exabgpHoldTime(neighbor *config.Tree) string {
	if v, ok := neighbor.Get("hold-time"); ok {
		return v
	}
	return exabgpHoldTimeDefault
}

// exabgpGracefulRestartTime answers the Restart Time ExaBGP advertises when its
// config enables Graceful Restart without a time (a bare `graceful-restart;`,
// or `graceful-restart 0;`). ExaBGP then uses the neighbor's hold time, in
// every release: 4.2.25 `capability.get('graceful-restart', 0) or
// int(neighbor.hold_time)`, 5.0.1 `self['capability']['graceful-restart'] =
// int(self['hold-time'])`, 6.0 the min() quoted at exabgpGracefulRestartTimeMax.
// Ze's restart-time defaults to 120 (ze-graceful-restart.yang), so the
// migration states the time. A hold time that does not parse is passed through
// for ze's parser to refuse with its own error.
func exabgpGracefulRestartTime(neighbor *config.Tree) string {
	hold := exabgpHoldTime(neighbor)
	seconds, err := strconv.Atoi(hold)
	if err != nil {
		return hold
	}
	if seconds > exabgpGracefulRestartTimeMax {
		return strconv.Itoa(exabgpGracefulRestartTimeMax)
	}
	return hold
}

// migratedCapabilityValue answers the ze value for a capability ExaBGP states
// in value form. ExaBGP's parser stores a bare keyword as "true", and ze
// writes "enable" for it, except for Graceful Restart: ExaBGP gives a bare
// `graceful-restart;` and a `graceful-restart 0;` the neighbor's hold time, so
// the migration writes that time rather than leave ze's default of 120.
func migratedCapabilityValue(neighbor *config.Tree, field, value string) string {
	if field == capabilityGracefulRestart {
		switch value {
		case "", configTrue, "0":
			return exabgpGracefulRestartTime(neighbor)
		}
		return value
	}
	if isExaBGPDisabledValue(value) {
		return capabilityDisable
	}
	switch value {
	case "", configTrue:
		return "enable"
	}
	return value
}

// isExaBGPDisabledValue reports whether an ExaBGP boolean/capability value
// explicitly disables the setting.
func isExaBGPDisabledValue(v string) bool {
	switch v {
	case capabilityDisable, configFalse, "no":
		return true
	default:
		return false
	}
}

// migratedGracefulRestartValue builds Ze's graceful-restart container
// (`graceful-restart { short-lived { restart-time <N>; } }`) from an ExaBGP
// scalar or bare `graceful-restart` statement. Returns nil when ExaBGP
// explicitly disabled Graceful Restart (`disable`, `false`, `no`).
func migratedGracefulRestartValue(neighbor *config.Tree, value string) *config.Tree {
	if isExaBGPDisabledValue(value) {
		return nil
	}
	gr := config.NewTree()
	shortLived := config.NewTree()
	shortLived.Set("restart-time", migratedCapabilityValue(neighbor, capabilityGracefulRestart, value))
	gr.SetContainer("short-lived", shortLived)
	return gr
}

// migratedCapabilityContainer copies a capability ExaBGP states in container
// form. A graceful-restart container places restart-time under short-lived (Ze's
// ze-graceful-restart.yang shape) and fills in ExaBGP's hold-time default when
// none was stated, for the reason migratedCapabilityValue gives.
func migratedCapabilityContainer(neighbor *config.Tree, field string, container *config.Tree) *config.Tree {
	migrated := container.Clone()
	if field != capabilityGracefulRestart {
		return migrated
	}
	shortLived := migrated.GetContainer("short-lived")
	if shortLived == nil {
		shortLived = config.NewTree()
		migrated.SetContainer("short-lived", shortLived)
	}
	if rt, ok := migrated.Get("restart-time"); ok {
		migrated.Delete("restart-time")
		if _, hasShortRT := shortLived.Get("restart-time"); !hasShortRT {
			shortLived.Set("restart-time", rt)
		}
		return migrated
	}
	if _, ok := shortLived.Get("restart-time"); ok {
		return migrated
	}
	shortLived.Set("restart-time", exabgpGracefulRestartTime(neighbor))
	return migrated
}
