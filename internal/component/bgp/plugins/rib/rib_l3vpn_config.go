// Design: docs/architecture/config/transaction-protocol.md -- offline verify and live reload of L3VPN PE config
// Design: docs/architecture/plugin/rib-storage-design.md -- per-VRF RD and Route Target import/export policies
// RFC: standards/rfc/short/rfc4364.md -- Route Distinguisher and Route Target validation rules
// Related: config_tx.go -- parseRIBPluginConfigSections and verifyRIBConfig

package rib

import (
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// l3vpnVRFConfig holds the validated L3VPN PE control-plane configuration for
// one named network instance (`network/instance/<name>`).
type l3vpnVRFConfig struct {
	name               string
	tableID            uint32
	rd                 nlri.RouteDistinguisher
	hasRD              bool
	routeDistinguisher string
	routeTargets       ni.RouteTargetPolicy
	hasBGP             bool
}

// Equal reports whether two VRF L3VPN configurations have identical control-plane behavior.
func (c l3vpnVRFConfig) Equal(other l3vpnVRFConfig) bool {
	if c.name != other.name {
		return false
	}
	if c.tableID != other.tableID {
		return false
	}
	if c.hasRD != other.hasRD {
		return false
	}
	if c.rd != other.rd {
		return false
	}
	if c.hasBGP != other.hasBGP {
		return false
	}
	if !slices.Equal(c.routeTargets.ImportWire, other.routeTargets.ImportWire) {
		return false
	}
	if !slices.Equal(c.routeTargets.ExportWire, other.routeTargets.ExportWire) {
		return false
	}
	return slices.Equal(c.routeTargets.AllowCEWire, other.routeTargets.AllowCEWire)
}

// parseL3VPNPluginConfig parses and validates `route-distinguisher` and
// `route-target` policies across all named network instances in `networkMap`.
// It returns an opererr-backed error on malformed RD/RT syntax, export without
// RD, duplicate RD across two instances, or a missing/invalid routing table ID.
func parseL3VPNPluginConfig(networkMap map[string]any, instances map[string]instanceRIBConfig) (map[string]l3vpnVRFConfig, bool, error) {
	if len(networkMap) == 0 {
		return nil, false, nil
	}
	wrapped := map[string]any{ni.ConfigRoot: networkMap}
	parsed, err := ni.ParseL3VPNMap(wrapped)
	if err != nil {
		return nil, false, err
	}
	if len(parsed) == 0 {
		return nil, false, nil
	}

	instanceTables := make(map[string]uint32, len(instances))
	for name := range instances {
		if instances[name].tableID != 0 {
			instanceTables[name] = instances[name].tableID
		}
	}
	for _, entry := range configvalue.ListEntries(networkMap[ni.InstanceListKey]) {
		rawTable, present := entry.Fields[ni.TableLeaf]
		if !present {
			continue
		}
		tableVal, ok := configvalue.Int(rawTable)
		if !ok {
			continue
		}
		if tableVal <= 0 {
			continue
		}
		instanceTables[entry.Key] = uint32(tableVal)
	}

	out := make(map[string]l3vpnVRFConfig, len(parsed))
	for _, name := range slices.Sorted(maps.Keys(parsed)) {
		spec := parsed[name]
		// Any L3VPN-configured instance (RD or RT) requires a valid kernel routing table ID.
		tableID := instanceTables[name]
		if tableID == 0 {
			return nil, false, missingL3VPNTableRefusal(name)
		}
		if err := ni.ValidateTableID(name, tableID); err != nil {
			return nil, false, invalidL3VPNTableRefusal(name, tableID, err)
		}
		_, hasBGP := instances[name]
		out[name] = l3vpnVRFConfig{
			name:               name,
			tableID:            tableID,
			rd:                 spec.RD,
			hasRD:              spec.HasRD,
			routeDistinguisher: spec.RouteDistinguisher,
			routeTargets:       spec.RouteTargets,
			hasBGP:             hasBGP,
		}
	}
	return out, true, nil
}

func missingL3VPNTableRefusal(name string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str("network instance ").Str(name).Str(": L3VPN configuration requires a kernel routing table ID")
	why.Str("Each L3VPN VRF needs an explicit routing table ID so imported and local routes remain isolated from the default table")
	fix.Str("set network instance ").Str(name).Str(" table 100")
	return opererr.New(problem.String(), why.String(), fix.String())
}

func invalidL3VPNTableRefusal(name string, tableID uint32, cause error) error {
	var problem, why, fix textbuf.Buffer
	problem.Str("network instance ").Str(name).Str(": invalid routing table ").Uint(uint64(tableID)).Str(": ").Err(cause)
	why.Str("Each L3VPN VRF requires a non-reserved routing table ID in 1..252 or 256..4294967295")
	fix.Str("set network instance ").Str(name).Str(" table 100")
	return opererr.New(problem.String(), why.String(), fix.String())
}

// parseDefaultRouteReflector reports whether the default-instance BGP config
// acts as an RFC 4456 Route Reflector (any peer or group with
// route-reflector-client enabled, or an explicit cluster-id).
func parseDefaultRouteReflector(bgpCfg map[string]any) bool {
	if len(bgpCfg) == 0 {
		// refuse-by-default: guards parseDefaultRouteReflector -- no default BGP configuration means non-RR PE.
		return false
	}
	if hasNonEmptyField(bgpCfg["cluster-id"]) {
		return true
	}
	if sess, ok := bgpCfg["session"].(map[string]any); ok {
		if hasNonEmptyField(sess["cluster-id"]) {
			return true
		}
	}
	isRR := false
	configjson.ForEachPeer(bgpCfg, func(_ string, peerMap, groupMap map[string]any, _ configjson.PeerOrigin) {
		if isRR {
			return
		}
		if mapHasRouteReflectorFlag(groupMap) {
			isRR = true
			return
		}
		if mapHasRouteReflectorFlag(peerMap) {
			isRR = true
		}
	})
	return isRR
}

func mapHasRouteReflectorFlag(m map[string]any) bool {
	if len(m) == 0 {
		return false
	}
	if hasNonEmptyField(m["cluster-id"]) {
		return true
	}
	if v, ok := configvalue.Bool(m["route-reflector-client"]); ok {
		if v {
			return true
		}
	}
	sess, ok := m["session"].(map[string]any)
	if !ok {
		return false
	}
	if hasNonEmptyField(sess["cluster-id"]) {
		return true
	}
	v, ok := configvalue.Bool(sess["route-reflector-client"])
	if !ok {
		return false
	}
	return v
}

func hasNonEmptyField(raw any) bool {
	if raw == nil {
		return false
	}
	s, ok := raw.(string)
	if ok {
		return s != ""
	}
	return true
}
