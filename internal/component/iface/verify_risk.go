// Design: docs/architecture/config/transaction-protocol.md -- hub SessionRoute lookup and interface risk warnings
// Related: instance_lockout_path.go -- sessionPath resolves egress device and tunnel outer devices
// Related: register.go -- OnConfigVerifyWithContext emits interface risk warnings

package iface

import (
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	riskCodeIfaceRemoved = "iface-session-egress-removed"
	riskCodeIfaceDown    = "iface-session-egress-down"
	riskCodeIfaceChanged = "iface-session-egress-changed"

	ifaceRiskFix = "run commit confirmed <seconds> to apply with automatic rollback, or commit now force to override risk warnings"
)

// routeOwnerKernel is the owner of a route the operating system made itself, as
// the data planes name it.
const routeOwnerKernel = "kernel"

// ResolveSessionRoute resolves the egress route snapshot for remote on a
// best-effort basis, in the network instance of the listener that accepted the
// session. An empty instance is the default one. Unresolvable fields remain empty
// and errors never block local or remote commits.
//
// RouteProtocol is the protocol that owns the route. The data plane cannot tell
// it for a route the system RIB selected, whose mark is that of the FIB writer
// whatever protocol produced it, so the Loc-RIB answers then. It stays empty when
// nobody can tell.
//
// Safe for concurrent use.
func ResolveSessionRoute(instance string, remote netip.Addr) rpc.SessionRoute {
	return resolveInstanceSessionRouteWith(instance, remote, lookupSessionRoute, ListInterfaces)
}

// resolveInstanceSessionRouteWith resolves the route in one network instance. VRF
// names a named instance even when the lookup fails, so that no check judges the
// configuration of the default one. An instance that the running configuration does
// not have is a failed lookup: its route is unknown, never that of another table.
func resolveInstanceSessionRouteWith(
	instance string,
	remote netip.Addr,
	lookup func(networkinstance.Ref, netip.Addr) (map[string]any, error),
	list func() ([]InterfaceInfo, error),
) rpc.SessionRoute {
	ref, unknown := networkinstance.GetRegistry().Ref(instance)
	inInstance := func(dest netip.Addr) (map[string]any, error) {
		if unknown != nil {
			return nil, unknown
		}
		return lookup(ref, dest)
	}
	if unknown == nil && ref.IsDefault() {
		return resolveSessionRouteWith(remote, inInstance, list)
	}
	// The search by interface asks the default instance (sessionDevice).
	route := resolveSessionRouteWith(remote, inInstance, nil)
	route.VRF = instance
	return route
}

// lookupSessionRoute asks the data plane for the route to dest in instance. A config
// with no interface block loaded no backend, and its router still has routes, so the
// default backend is loaded then. The table of the default instance is
// networkinstance.DefaultTableID in the answer, whatever number the data plane
// gives it.
func lookupSessionRoute(instance networkinstance.Ref, dest netip.Addr) (map[string]any, error) {
	if err := EnsureBackend(); err != nil {
		return nil, err
	}
	backend, err := backendOrErr()
	if err != nil {
		return nil, err
	}
	route, err := backend.RouteLookup(instance, dest)
	if err != nil {
		return nil, err
	}
	numbered, ok := backend.(interface{ MainTableID() uint32 })
	// refuse-by-default: guards ResolveSessionRoute -- a backend with no table number of its own already answers DefaultTableID
	if !ok {
		return route, nil
	}
	if table, known := routeTableID(route["table"]); known && table == numbered.MainTableID() {
		route = maps.Clone(route)
		route["table"] = networkinstance.DefaultTableID
	}
	return route, nil
}

// routeOwner answers the protocol that owns the route a data plane looked up, or
// "" when nobody can tell. mark is the owner as the data plane names it.
func routeOwner(mark string, table uint32, prefix string) string {
	mark = strings.ToLower(strings.TrimSpace(mark))
	selected, _ := rtproto.Name(rtproto.FIBKernel)
	switch mark {
	case selected:
		return selectedRouteOwner(table, prefix)
	case "unspec":
		return ""
	default:
		return normalizeRouteProtocol(mark)
	}
}

// selectedRouteOwner answers the protocol whose route the Loc-RIB of table
// selected for prefix. It answers "" for a prefix the Loc-RIB does not hold, such
// as a route an earlier run of Ze left in the data plane, and for a route leaked
// from another network instance, which no protocol of this instance produced.
func selectedRouteOwner(table uint32, prefix string) string {
	tables := locrib.DefaultTables()
	if tables == nil {
		return ""
	}
	if table == 0 {
		table = networkinstance.DefaultTableID
	}
	rib, held := tables.Lookup(table)
	// refuse-by-default: guards ResolveSessionRoute -- an empty owner is unknown, and every risk check judges it as its own
	if !held {
		return ""
	}
	destination, err := netip.ParsePrefix(prefix)
	if err != nil {
		return ""
	}
	unicast := family.IPv6Unicast
	if destination.Addr().Is4() {
		unicast = family.IPv4Unicast
	}
	best, selected := rib.Best(unicast, destination.Masked())
	// refuse-by-default: guards ResolveSessionRoute -- an empty owner is unknown, and every risk check judges it as its own
	if !selected {
		return ""
	}
	owner := redistevents.ProtocolName(best.Source)
	if owner == redistevents.VRFLeakProtocolName {
		return ""
	}
	return owner
}

func resolveSessionRouteWith(
	remote netip.Addr,
	lookup func(netip.Addr) (map[string]any, error),
	list func() ([]InterfaceInfo, error),
) rpc.SessionRoute {
	if !remote.IsValid() {
		return rpc.SessionRoute{}
	}
	remote = remote.Unmap()
	var out rpc.SessionRoute
	if zone := remote.Zone(); zone != "" {
		out.EgressInterface = zone
	}

	if lookup != nil {
		route, err := lookup(remote)
		if err != nil {
			slogutil.Logger("iface.verify").Warn("session route lookup unavailable; continuing with best-effort route",
				"remote", remote.String(), "error", err, "code", diagnostic.CodeDoctorInternalDefect)
		} else {
			if dev, _ := route["interface"].(string); dev != "" {
				out.EgressInterface = dev
			}
			if prefix, _ := route["prefix"].(string); prefix != "" {
				out.RoutePrefix = prefix
			}
			if nh, _ := route["next-hop"].(string); nh != "" {
				out.NextHop = nh
			}
			table, ok := routeTableID(route["table"])
			if ok && table != 0 && table != networkinstance.DefaultTableID {
				out.VRF = resolveVRFName(table)
			}
			if mark, _ := route["protocol"].(string); mark != "" {
				out.RouteProtocol = routeOwner(mark, table, out.RoutePrefix)
			}
		}
	}
	// No protocol gives a route to a loopback address, so a lookup that failed
	// leaves no doubt about its owner.
	if out.RouteProtocol == "" && remote.IsLoopback() {
		out.RouteProtocol = routeOwnerKernel
	}

	if out.EgressInterface == "" && list != nil {
		infos, err := list()
		if err == nil {
			if path, pathErr := sessionPath(remote, infos); pathErr == nil && len(path) > 0 {
				out.EgressInterface = path[0]
			}
		}
	}
	return out
}

func normalizeRouteProtocol(proto string) string {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "ze-static", "static":
		return "static"
	case "bgp":
		return "bgp"
	case "ospf", "ospfv2", "ospfv3":
		return "ospf"
	case "isis", "is-is":
		return "isis"
	default:
		return strings.ToLower(strings.TrimSpace(proto))
	}
}

func routeTableID(v any) (uint32, bool) {
	switch t := v.(type) {
	case int:
		if t >= 0 {
			return uint32(t), true
		}
	case int64:
		if t >= 0 {
			return uint32(t), true
		}
	case uint32:
		return t, true
	case float64:
		if t >= 0 {
			return uint32(t), true
		}
	}
	return 0, false
}

func resolveVRFName(table uint32) string {
	reg := networkinstance.GetRegistry()
	if reg != nil {
		for _, inst := range reg.Named() {
			if inst.TableID == table {
				return inst.Name
			}
		}
	}
	var tb textbuf.Buffer
	tb.Uint32(table)
	return tb.String()
}

type matchedEgress struct {
	entry      ifaceEntry
	unit       *unitEntry
	isParent   bool
	targetName string
}

func findEgressMatches(cfg *ifaceConfig, egress string) []matchedEgress {
	if cfg == nil {
		return nil
	}
	if egress == "" {
		return nil
	}
	var matches []matchedEgress
	entries := allIfaceEntries(cfg)
	for i := range entries {
		e := entries[i]
		if e.Name == egress {
			matches = append(matches, matchedEgress{entry: e, targetName: e.Name})
			continue
		}
		if e.OSName != "" && e.OSName == egress {
			matches = append(matches, matchedEgress{entry: e, targetName: e.Name})
			continue
		}
		for j := range e.Units {
			u := e.Units[j]
			logicalUnit := unitOSName(e.Name, &u)
			osUnit := ""
			if e.OSName != "" {
				osUnit = unitOSName(e.OSName, &u)
			}
			if logicalUnit == egress || (osUnit != "" && osUnit == egress) {
				unitCopy := u
				matches = append(matches,
					matchedEgress{entry: e, unit: &unitCopy, targetName: logicalUnit},
					matchedEgress{entry: e, isParent: true, targetName: e.Name},
				)
			}
		}
	}
	return matches
}

func instanceForInterface(cfg *ifaceConfig, names ...string) string {
	if cfg == nil {
		return ""
	}
	if cfg.Instances == nil {
		return ""
	}
	for _, inst := range cfg.Instances.Named() {
		for _, member := range inst.Interfaces {
			for _, name := range names {
				if name != "" && member == name {
					return inst.Name
				}
			}
		}
	}
	return ""
}

func sortedAddresses(units []unitEntry) []string {
	var addrs []string
	for i := range units {
		addrs = append(addrs, units[i].Addresses...)
	}
	slices.Sort(addrs)
	return addrs
}

func sortedUnitVLANs(units []unitEntry) []int {
	var vlans []int
	for i := range units {
		if units[i].VLANID > 0 {
			vlans = append(vlans, units[i].VLANID)
		}
	}
	slices.Sort(vlans)
	return vlans
}

// checkIfaceRiskWarnings compares running against candidate for changes that
// threaten the committing session's egress interface. Unrelated interface edits
// emit zero warnings.
func checkIfaceRiskWarnings(running, candidate *ifaceConfig, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	if origin == nil {
		return nil
	}
	if origin.LocalVerified {
		return nil
	}
	if origin.SessionRoute == nil {
		return nil
	}
	egress := strings.TrimSpace(origin.SessionRoute.EgressInterface)
	if egress == "" {
		return nil
	}
	if running == nil {
		return nil
	}

	runMatches := findEgressMatches(running, egress)
	if len(runMatches) == 0 {
		return nil
	}

	candMatches := findEgressMatches(candidate, egress)
	var warnings []rpc.VerifyWarning
	seen := make(map[string]bool)
	addWarning := func(code, subject, message string) {
		key := code + "\x00" + subject + "\x00" + message
		if seen[key] {
			return
		}
		seen[key] = true
		warnings = append(warnings, rpc.VerifyWarning{
			Code:     code,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  subject,
			Message:  message,
			Fix:      ifaceRiskFix,
		})
	}

	for i := range runMatches {
		rm := &runMatches[i]
		var cm *matchedEgress
		for i := range candMatches {
			if candMatches[i].isParent == rm.isParent && candMatches[i].targetName == rm.targetName {
				cm = &candMatches[i]
				break
			}
		}
		if cm == nil {
			var msg textbuf.Buffer
			if rm.isParent {
				msg.Str("removes parent interface ").Str(rm.targetName).Str(" carrying session egress ").Str(egress)
			} else {
				msg.Str("removes session egress interface ").Str(rm.targetName)
			}
			addWarning(riskCodeIfaceRemoved, rm.targetName, msg.String())
			continue
		}

		// Admin-down check (interface or unit).
		if !rm.entry.Disable && cm.entry.Disable {
			addWarning(riskCodeIfaceDown, rm.targetName, "administratively disables interface "+rm.targetName+" carrying session egress "+egress)
		}
		if rm.unit != nil && cm.unit != nil && !rm.unit.Disable && cm.unit.Disable {
			addWarning(riskCodeIfaceDown, rm.targetName, "administratively disables unit "+rm.targetName+" carrying session egress "+egress)
		}

		// MTU change check.
		if rm.entry.MTU != cm.entry.MTU {
			var msg textbuf.Buffer
			msg.Str("changes MTU on ").Str(rm.targetName).Str(" from ").Int(int64(rm.entry.MTU)).Str(" to ").Int(int64(cm.entry.MTU)).Str(" (session egress ").Str(egress).Byte(')')
			addWarning(riskCodeIfaceChanged, rm.targetName, msg.String())
		}

		// VRF (network instance) membership change check.
		runVRF := instanceForInterface(running, rm.targetName, rm.entry.OSName, egress)
		candVRF := instanceForInterface(candidate, cm.targetName, cm.entry.OSName, egress)
		if runVRF != candVRF {
			var msg textbuf.Buffer
			msg.Str("changes network-instance membership of ").Str(rm.targetName)
			if runVRF != "" {
				msg.Str(" from ").Str(runVRF)
			}
			if candVRF == "" {
				msg.Str(" to default")
			} else {
				msg.Str(" to ").Str(candVRF)
			}
			addWarning(riskCodeIfaceChanged, rm.targetName, msg.String())
		}

		// Address/prefix and VLAN ID checks (skip duplicate checks for parent row when unit matched).
		if rm.isParent {
			continue
		}
		if rm.unit != nil && cm.unit != nil {
			runAddrs := slices.Clone(rm.unit.Addresses)
			candAddrs := slices.Clone(cm.unit.Addresses)
			slices.Sort(runAddrs)
			slices.Sort(candAddrs)
			if !slices.Equal(runAddrs, candAddrs) {
				addWarning(riskCodeIfaceChanged, rm.targetName, "changes addresses on session egress unit "+rm.targetName)
			}
			if rm.unit.VLANID != cm.unit.VLANID {
				var msg textbuf.Buffer
				msg.Str("changes VLAN ID on session egress unit ").Str(rm.targetName).Str(" from ").Int(int64(rm.unit.VLANID)).Str(" to ").Int(int64(cm.unit.VLANID))
				addWarning(riskCodeIfaceChanged, rm.targetName, msg.String())
			}
			continue
		}
		if !slices.Equal(sortedAddresses(rm.entry.Units), sortedAddresses(cm.entry.Units)) {
			addWarning(riskCodeIfaceChanged, rm.targetName, "changes addresses on session egress interface "+rm.targetName)
		}
		if !slices.Equal(sortedUnitVLANs(rm.entry.Units), sortedUnitVLANs(cm.entry.Units)) {
			addWarning(riskCodeIfaceChanged, rm.targetName, "changes VLAN configuration on session egress interface "+rm.targetName)
		}
	}

	return warnings
}
