// Design: docs/architecture/iface/management.md -- settings of one interface that depend on another one
// Related: instance_validate.go -- the other checks of a config with a named network instance
// Related: unnumbered.go -- resolveUnnumbered, which picks the donor address
// Related: delegated_prefix.go -- verifyDelegatedPrefixes, which judges the source of a prefix
// Related: config_bond_verify.go -- collectBridgeMemberOwners, the ports of the bridges

package iface

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// instancePlaces answers the named network instance of each interface that is in one. An
// interface it does not hold belongs to the default instance.
type instancePlaces map[string]string

func (cfg *ifaceConfig) instancePlaces() instancePlaces {
	places := make(instancePlaces)
	for _, instance := range cfg.Instances.Named() {
		for _, name := range instance.Interfaces {
			places[name] = instance.Name
		}
	}
	return places
}

// describe names the instance of the interface called name.
func (p instancePlaces) describe(name string) string {
	instance, member := p[name]
	if !member {
		return "the default network instance"
	}
	return "network instance " + instance
}

// placedUnit is one unit of a config, with the interface an instance lists it as.
type placedUnit struct {
	// entry is the name of the interface that holds the unit.
	entry string
	// device is the name of the unit as an interface: entry, or <entry>.<vlan-id>.
	device string
	// path is the config path of the unit, as an operator types it.
	path string
	// disabled says that the config disables the unit or its interface.
	disabled bool
	unit     *unitEntry
}

// placedUnits answers the units of cfg, sorted by path. The parser reads them from maps, so
// without the sort one config could get another refusal on each run.
func (cfg *ifaceConfig) placedUnits() []placedUnit {
	var placed []placedUnit
	add := func(path, entry string, disabled bool, units []unitEntry) {
		for i := range units {
			unit := &units[i]
			placed = append(placed, placedUnit{
				entry:    entry,
				device:   unitOSName(entry, unit),
				path:     path + " unit " + configtext.QuoteCommandWord(unit.Label),
				disabled: disabled || unit.Disable,
				unit:     unit,
			})
		}
	}
	for i := range registeredKinds {
		kind := &registeredKinds[i]
		if kind.Entries == nil {
			continue
		}
		entries := kind.Entries(cfg)
		for j := range entries {
			entry := &entries[j]
			path := entry.path
			if path == "" {
				path = "interface " + kind.Name + " " + configtext.QuoteCommandWord(entry.Name)
			}
			add(path, entry.Name, entry.Disable, entry.Units)
		}
	}
	if cfg.Loopback != nil {
		add("interface "+loopbackConfigName, loopbackConfigName, false, cfg.Loopback.Units)
	}
	slices.SortFunc(placed, func(a, b placedUnit) int { return strings.Compare(a.path, b.path) })
	return placed
}

// verifyInstancePairs refuses a config that splits over two network instances what works in
// one only: a unit and the interface that lends it an address, a unit and the PPPoE client
// that gets its prefix, and a port and its bridge or bond. cfg MUST hold the instances it
// runs with (keepUndeliveredInstances).
func verifyInstancePairs(cfg *ifaceConfig) error {
	if !cfg.hasInstances() {
		return nil
	}
	if err := refuseInstancePorts(cfg); err != nil {
		return err
	}
	places := cfg.instancePlaces()
	units := cfg.placedUnits()
	for i := range units {
		if err := places.refuseDonor(&units[i], units); err != nil {
			return err
		}
		if err := places.refuseDelegation(&units[i]); err != nil {
			return err
		}
	}
	return nil
}

// refuseInstancePorts refuses a member of a named instance that is a port of a bridge or a
// bond. A disabled bridge or bond counts too, or the config would be refused on the day it
// is enabled.
func refuseInstancePorts(cfg *ifaceConfig) error {
	owners := collectBridgeMemberOwners(cfg)
	for i := range cfg.Bond {
		for _, port := range cfg.Bond[i].Members {
			owners[port] = bondAggregatorPrefix + cfg.Bond[i].Name
		}
	}
	for _, instance := range cfg.Instances.Named() {
		for _, name := range instance.Interfaces {
			owner, port := owners[name]
			if !port {
				continue
			}
			path := "network instance " + instance.Name + " interface " + configtext.QuoteCommandWord(name)
			var problem textbuf.Buffer
			problem.Str(path).Str(": interface ").Quoted(name).Str(" is a port of ").Str(owner)
			return opererr.New(problem.String(),
				"an interface is a port or a member of a network instance, never both",
				"delete "+path)
		}
	}
	return nil
}

// refuseDonor refuses an unnumbered unit when no interface of its instance lends the address
// that resolveUnnumbered picked. A disabled unit is judged too, as resolveUnnumbered does.
func (p instancePlaces) refuseDonor(borrower *placedUnit, units []placedUnit) error {
	if borrower.unit.IPv4 == nil {
		return nil
	}
	ipv4 := borrower.unit.IPv4
	if ipv4.Unnumbered == "" {
		return nil
	}
	lender := ""
	for i := range units {
		if !units[i].lends(ipv4) {
			continue
		}
		if p[units[i].device] == p[borrower.device] {
			return nil
		}
		if lender == "" {
			lender = units[i].device
		}
	}
	// refuse-by-default: guards verifyInstancePairs -- resolveUnnumbered refused a donor that holds no such address before this check runs.
	if lender == "" {
		return nil
	}
	return p.pairRefusal(borrower, " ipv4 unnumbered", lender, " that lends the address",
		"each network instance has its own routes, so the address of the other one is not reachable there")
}

// lends reports whether u is a unit of the donor that ipv4 names, and holds the address that
// was picked.
func (u *placedUnit) lends(ipv4 *ipv4Settings) bool {
	if u.entry != ipv4.Unnumbered {
		return false
	}
	if u.disabled {
		return false
	}
	if u.unit.IPv4 == nil {
		return false
	}
	return slices.ContainsFunc(u.unit.IPv4.Addresses, func(text string) bool {
		held, err := netip.ParsePrefix(text)
		return err == nil && held.Addr() == ipv4.UnnumberedAddress
	})
}

// refuseDelegation refuses a unit whose prefix comes from a PPPoE client of another
// instance. A disabled unit takes no prefix, and verifyDelegatedPrefixes leaves it out too.
func (p instancePlaces) refuseDelegation(taker *placedUnit) error {
	if taker.disabled {
		return nil
	}
	if taker.unit.IPv6 == nil {
		return nil
	}
	for _, delegated := range taker.unit.IPv6.DelegatedPrefixes {
		if p[delegated.Source] == p[taker.device] {
			continue
		}
		return p.pairRefusal(taker, " ipv6 delegated-prefix "+configtext.QuoteCommandWord(delegated.Source),
			delegated.Source, " that gets the prefix",
			"the prefix is routed to the network instance of the PPPoE client, so no answer reaches the unit")
	}
	return nil
}

// pairRefusal says that u and the interface other, on which the setting of u depends, are in
// two instances. role follows the name of other in the message.
func (p instancePlaces) pairRefusal(u *placedUnit, setting, other, role, why string) error {
	var problem textbuf.Buffer
	problem.Str(u.path).Str(setting).Str(": the unit is in ").Str(p.describe(u.device)).
		Str(", and interface ").Quoted(other).Str(role).Str(" is in ").Str(p.describe(other))
	return opererr.New(problem.String(), why, "delete "+u.path+setting)
}
