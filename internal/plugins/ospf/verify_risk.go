// Design: docs/architecture/ospf/ospf-4-component-config.md -- OSPF verify risk warnings
// Related: config_transaction.go -- parsed OSPF candidate config
// Related: register.go -- OnConfigVerifyWithContext hookup
package ospf

import (
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/textbuf"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	ospfWarnProcess   = "ospf-process-disruption"
	ospfWarnRouterID  = "ospf-router-id-change"
	ospfWarnInterface = "ospf-interface-disruption"
	ospfWarnArea      = "ospf-area-disruption"
	ospfWarnFix       = "verify OSPF reachability and run 'commit confirmed 120' or 'commit now force'"
)

// verifyOSPFWithContext runs ConfigTx.Verify first so pending candidate state
// stays unchanged, then evaluates risk warnings against the active config.
func verifyOSPFWithContext(
	tx *sdk.ConfigTx[ospfTransactionConfig],
	cfgMu *sync.Mutex,
	active *ospfTransactionConfig,
	sections []sdk.ConfigSection,
	origin *rpc.VerifyOrigin,
) ([]rpc.VerifyWarning, error) {
	if err := tx.Verify(sections); err != nil {
		return nil, err
	}
	// refuse-by-default: guards runOSPFEngine -- another protocol owns the route, so OSPF does not carry the session
	if _, judged := ospfSessionRoute(origin); !judged {
		return nil, nil
	}
	cand, present, err := parseOSPFTransactionSections(sections)
	if err != nil {
		return nil, err
	}
	// refuse-by-default: guards runOSPFEngine -- absent root leaves running OSPF unchanged
	if !present {
		return nil, nil
	}
	cfgMu.Lock()
	running := *active
	cfgMu.Unlock()
	return ospfSessionRiskWarnings(&running, &cand, origin), nil
}

// ospfSessionRiskWarnings judges the OSPF config of the network instance whose table
// holds the route of the committing session.
func ospfSessionRiskWarnings(running, candidate *ospfTransactionConfig, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	route, judged := ospfSessionRoute(origin)
	// refuse-by-default: guards verifyOSPFWithContext -- another protocol owns the route, so OSPF does not carry the session
	if !judged {
		return nil
	}
	prev, next := running.instanceConfig(route.VRF), candidate.instanceConfig(route.VRF)
	return ospfRiskWarnings(&prev, &next, origin)
}

// instanceConfig answers the OSPF config of a network instance, the default one for an
// empty name. An instance without an `ospf` block has the config that runs nothing.
func (c *ospfTransactionConfig) instanceConfig(instance string) ospfConfig {
	if instance == "" {
		return c.cfg
	}
	return c.instances[instance].cfg
}

// ospfSessionRoute answers the route of the committing session, and whether OSPF
// must judge it, under the name OSPF gives its routes in the Loc-RIB.
func ospfSessionRoute(origin *rpc.VerifyOrigin) (rpc.SessionRoute, bool) {
	return origin.SessionRouteFor(redistevents.ProtocolName(ospfspf.ProtocolID()))
}

// ospfRiskWarnings returns structured "risk" warnings when the candidate OSPF
// configuration disrupts the area, egress interface, or process carrying the
// committing session's route, when OSPF owns that route or nobody can tell what
// does. When nobody can tell the egress interface either, it judges each interface
// and each area. Warning text never includes authentication secrets or key material.
func ospfRiskWarnings(active, candidate *ospfConfig, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	sessionRoute, judged := ospfSessionRoute(origin)
	// refuse-by-default: guards ospfSessionRiskWarnings -- another protocol owns the route, so OSPF does not carry the session
	if !judged {
		return nil
	}
	if active == nil {
		return nil
	}
	if candidate == nil {
		return nil
	}

	route := &sessionRoute
	var warnings []rpc.VerifyWarning

	warnings = appendOSPFFamilyRiskWarnings(warnings, "ospfv2", active, candidate, route)

	if active.V6 != nil {
		var nextV6 ospfConfig
		if candidate.V6 != nil {
			nextV6 = *candidate.V6
		}
		warnings = appendOSPFFamilyRiskWarnings(warnings, "ospfv3", active.V6, &nextV6, route)
	}

	for i := range active.V6Extra {
		prevExtra := &active.V6Extra[i]
		var nextExtra ospfConfig
		for j := range candidate.V6Extra {
			candExtra := &candidate.V6Extra[j]
			if candExtra.af == prevExtra.af {
				nextExtra = candExtra.cfg
				break
			}
		}
		warnings = appendOSPFFamilyRiskWarnings(warnings, "ospfv3-extra", &prevExtra.cfg, &nextExtra, route)
	}

	return warnings
}

func appendOSPFFamilyRiskWarnings(
	warnings []rpc.VerifyWarning,
	afLabel string,
	active, candidate *ospfConfig,
	route *rpc.SessionRoute,
) []rpc.VerifyWarning {
	if !active.Present() {
		return warnings
	}

	if !candidate.Present() {
		return append(warnings, rpc.VerifyWarning{
			Code:     ospfWarnProcess,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  afLabel,
			Message:  ospfRouteMessage("removing or disabling the OSPF process may drop the committing session route", route),
			Fix:      ospfWarnFix,
		})
	}

	if active.RouterID != (types.RouterID{}) && candidate.RouterID != (types.RouterID{}) && active.RouterID != candidate.RouterID {
		var tb textbuf.Buffer
		subject := tb.Str(afLabel).Str("/router-id").String()
		return append(warnings, rpc.VerifyWarning{
			Code:     ospfWarnRouterID,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  subject,
			Message:  ospfRouteMessage("changing the OSPF router-id resets adjacencies and may drop the committing session route", route),
			Fix:      ospfWarnFix,
		})
	}

	if route.EgressInterface == "" {
		return appendOSPFPossibleEgressRiskWarnings(warnings, afLabel, active, candidate, route)
	}
	return appendOSPFEgressRiskWarnings(warnings, afLabel, active, candidate, route)
}

// ospfRiskText holds the message of each change whose words depend on whether the
// egress interface of the session is known.
type ospfRiskText struct {
	removed     string
	passive     string
	moved       string
	parameters  string
	areaRemoved string
}

// ospfEgressRiskText is for the interface by which the session leaves, and its area.
var ospfEgressRiskText = ospfRiskText{
	removed:     "removing or disabling OSPF on the session egress interface may drop the committing session route",
	passive:     "marking the session egress interface passive tears down its OSPF adjacency",
	moved:       "moving the session egress interface to a different OSPF area resets its adjacency",
	parameters:  "changing OSPF adjacency parameters on the session egress interface may reset its adjacency",
	areaRemoved: "removing an OSPF area carrying the committing session route may drop connectivity",
}

// ospfPossibleEgressRiskText is for an interface, or an area, when nobody can tell by
// which interface the session leaves. The subject of the warning names it.
var ospfPossibleEgressRiskText = ospfRiskText{
	removed:     "removing or disabling OSPF on this interface, which may carry the committing session, may cut the session off",
	passive:     "marking this interface passive tears down its OSPF adjacency, and the interface may carry the committing session",
	moved:       "moving this interface to a different OSPF area resets its adjacency, and the interface may carry the committing session",
	parameters:  "changing OSPF adjacency parameters on this interface may reset its adjacency, and the interface may carry the committing session",
	areaRemoved: "removing an OSPF area that may carry the committing session route may drop connectivity",
}

// appendOSPFEgressRiskWarnings judges the interface by which the session leaves. Its
// area is judged only when the interface itself keeps its adjacency.
func appendOSPFEgressRiskWarnings(
	warnings []rpc.VerifyWarning,
	afLabel string,
	active, candidate *ospfConfig,
	route *rpc.SessionRoute,
) []rpc.VerifyWarning {
	prevIf, found := findOSPFInterface(active, route.EgressInterface)
	if !found {
		return warnings
	}
	if !prevIf.Enabled {
		return warnings
	}
	if prevIf.Passive {
		return warnings
	}
	// An interface that the candidate lacks is the zero value, which is not enabled.
	nextIf, _ := findOSPFInterface(candidate, route.EgressInterface)
	judged := appendOSPFInterfaceRiskWarning(warnings, afLabel, route.EgressInterface, &prevIf, &nextIf, &ospfEgressRiskText, route)
	if len(judged) > len(warnings) {
		return judged
	}
	return appendOSPFAreaChangeWarning(warnings, afLabel, active, candidate, prevIf.AreaID, &ospfEgressRiskText, route)
}

// appendOSPFPossibleEgressRiskWarnings judges each interface and each area, because
// any of them can carry the session when the hub could not resolve the egress
// interface. An area gives one warning, however many interfaces it has.
func appendOSPFPossibleEgressRiskWarnings(
	warnings []rpc.VerifyWarning,
	afLabel string,
	active, candidate *ospfConfig,
	route *rpc.SessionRoute,
) []rpc.VerifyWarning {
	nextByName := make(map[string]*interfaceConfig, len(candidate.Interfaces))
	for i := range candidate.Interfaces {
		nextByName[candidate.Interfaces[i].Name] = &candidate.Interfaces[i]
	}
	for i := range active.Interfaces {
		prevIf := &active.Interfaces[i]
		if ospfAreaRemoved(active, candidate, prevIf.AreaID) {
			// The warning about the area covers what happens to its interfaces.
			continue
		}
		nextIf, kept := nextByName[prevIf.Name]
		if !kept {
			nextIf = &interfaceConfig{}
		}
		warnings = appendOSPFInterfaceRiskWarning(warnings, afLabel, prevIf.Name, prevIf, nextIf, &ospfPossibleEgressRiskText, route)
	}
	for i := range active.Areas {
		warnings = appendOSPFAreaChangeWarning(warnings, afLabel, active, candidate, active.Areas[i].AreaID, &ospfPossibleEgressRiskText, route)
	}
	return warnings
}

// ospfAreaRemoved reports whether the candidate lacks an area that active declares.
func ospfAreaRemoved(active, candidate *ospfConfig, id types.AreaID) bool {
	_, declared := findOSPFArea(active, id)
	_, kept := findOSPFArea(candidate, id)
	return declared && !kept
}

// appendOSPFInterfaceRiskWarning appends at most one warning, for the first change
// from prevIf to nextIf that resets the adjacency. An interface that is disabled or
// passive now has no adjacency to lose. nextIf is the zero value when the candidate
// lacks the interface.
func appendOSPFInterfaceRiskWarning(
	warnings []rpc.VerifyWarning,
	afLabel, name string,
	prevIf, nextIf *interfaceConfig,
	text *ospfRiskText,
	route *rpc.SessionRoute,
) []rpc.VerifyWarning {
	if !prevIf.Enabled {
		return warnings
	}
	if prevIf.Passive {
		return warnings
	}

	var code, message string
	switch {
	case !nextIf.Enabled:
		code, message = ospfWarnInterface, text.removed
	case nextIf.Passive:
		code, message = ospfWarnInterface, text.passive
	case prevIf.AreaID != nextIf.AreaID:
		code, message = ospfWarnArea, text.moved
	case ospfInterfaceAdjacencyChanged(prevIf, nextIf):
		code, message = ospfWarnInterface, text.parameters
	default:
		return warnings
	}
	return append(warnings, rpc.VerifyWarning{
		Code:     code,
		Severity: rpc.VerifyWarningSeverityRisk,
		Subject:  ospfSubject(afLabel, "interface", name),
		Message:  ospfRouteMessage(message, route),
		Fix:      ospfWarnFix,
	})
}

func appendOSPFAreaChangeWarning(
	warnings []rpc.VerifyWarning,
	afLabel string,
	active, candidate *ospfConfig,
	areaID types.AreaID,
	text *ospfRiskText,
	route *rpc.SessionRoute,
) []rpc.VerifyWarning {
	prevArea, found := findOSPFArea(active, areaID)
	if !found {
		return warnings
	}
	areaStr := areaID.String()
	nextArea, stillExists := findOSPFArea(candidate, areaID)
	if !stillExists {
		return append(warnings, rpc.VerifyWarning{
			Code:     ospfWarnArea,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  ospfSubject(afLabel, "area", areaStr),
			Message:  ospfRouteMessage(text.areaRemoved, route),
			Fix:      ospfWarnFix,
		})
	}
	if prevArea.AreaType != nextArea.AreaType {
		return append(warnings, rpc.VerifyWarning{
			Code:     ospfWarnArea,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  ospfSubject(afLabel, "area", areaStr),
			Message:  ospfRouteMessage("changing the OSPF area type resets adjacencies in that area", route),
			Fix:      ospfWarnFix,
		})
	}
	if prevArea.AuthKeyChain != nextArea.AuthKeyChain {
		return append(warnings, rpc.VerifyWarning{
			Code:     ospfWarnArea,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  ospfSubject(afLabel, "area", areaStr),
			Message:  ospfRouteMessage("changing the OSPF area authentication key-chain selection may drop adjacencies", route),
			Fix:      ospfWarnFix,
		})
	}
	return warnings
}

func ospfInterfaceAdjacencyChanged(prev, next *interfaceConfig) bool {
	if prev.NetworkType != next.NetworkType {
		return true
	}
	if prev.HelloInterval != next.HelloInterval {
		return true
	}
	if prev.DeadInterval != next.DeadInterval {
		return true
	}
	if prev.Authentication != next.Authentication {
		return true
	}
	if !slices.Equal(prev.InstanceIDs, next.InstanceIDs) {
		return true
	}
	return false
}

// findOSPFInterface finds the interface of cfg that is the given device. The
// config names an interface by its logical name, and the session route names the
// device, so the name is resolved when the two differ. A name that resolves to no
// device carries no session.
func findOSPFInterface(cfg *ospfConfig, device string) (interfaceConfig, bool) {
	for i := range cfg.Interfaces {
		if cfg.Interfaces[i].Name == device {
			return cfg.Interfaces[i], true
		}
		if resolved, err := iface.ResolveDevice(cfg.Interfaces[i].Name); err == nil && resolved == device {
			return cfg.Interfaces[i], true
		}
	}
	return interfaceConfig{}, false
}

func findOSPFArea(cfg *ospfConfig, id types.AreaID) (areaConfig, bool) {
	for i := range cfg.Areas {
		if cfg.Areas[i].AreaID == id {
			return cfg.Areas[i], true
		}
	}
	return areaConfig{}, false
}

func ospfSubject(afLabel, kind, name string) string {
	var tb textbuf.Buffer
	return tb.Str(afLabel).Byte('/').Str(kind).Byte('/').Str(name).String()
}

func ospfRouteMessage(base string, route *rpc.SessionRoute) string {
	if route.RoutePrefix == "" && route.EgressInterface == "" {
		return base
	}
	var tb textbuf.Buffer
	tb.Str(base).Str(" (")
	wrote := false
	if route.RoutePrefix != "" {
		tb.Str("prefix ").Str(route.RoutePrefix)
		wrote = true
	}
	if route.EgressInterface != "" {
		if wrote {
			tb.Str(", ")
		}
		tb.Str("egress ").Str(route.EgressInterface)
	}
	return tb.Byte(')').String()
}
