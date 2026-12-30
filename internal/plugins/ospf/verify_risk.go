// Design: docs/architecture/ospf/ospf-4-component-config.md -- OSPF verify risk warnings
// Related: config_transaction.go -- parsed OSPF candidate config
// Related: register.go -- OnConfigVerifyWithContext hookup
package ospf

import (
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/textbuf"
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
	if origin == nil {
		return nil, nil
	}
	if origin.LocalVerified {
		return nil, nil
	}
	if origin.SessionRoute == nil {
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
	prev := active.cfg
	cfgMu.Unlock()
	return ospfRiskWarnings(&prev, &cand.cfg, origin), nil
}

// ospfRiskWarnings returns structured "risk" warnings when the candidate OSPF
// configuration disrupts the area, egress interface, or process carrying the
// committing session's OSPF route. Warning text never includes authentication
// secrets or key material.
func ospfRiskWarnings(active, candidate *ospfConfig, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	if origin == nil {
		return nil
	}
	if origin.LocalVerified {
		return nil
	}
	if origin.SessionRoute == nil {
		return nil
	}
	if !strings.EqualFold(origin.SessionRoute.RouteProtocol, "ospf") {
		return nil
	}
	if active == nil {
		return nil
	}
	if candidate == nil {
		return nil
	}

	route := origin.SessionRoute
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

	if route.EgressInterface != "" {
		return appendOSPFInterfaceRiskWarnings(warnings, afLabel, active, candidate, route)
	}

	return appendOSPFAreaOnlyRiskWarnings(warnings, afLabel, active, candidate, route)
}

func appendOSPFInterfaceRiskWarnings(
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

	nextIf, stillExists := findOSPFInterface(candidate, route.EgressInterface)
	if !stillExists {
		return append(warnings, rpc.VerifyWarning{
			Code:     ospfWarnInterface,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  ospfSubject(afLabel, "interface", route.EgressInterface),
			Message:  ospfRouteMessage("removing or disabling OSPF on the session egress interface may drop the committing session route", route),
			Fix:      ospfWarnFix,
		})
	}
	if !nextIf.Enabled {
		return append(warnings, rpc.VerifyWarning{
			Code:     ospfWarnInterface,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  ospfSubject(afLabel, "interface", route.EgressInterface),
			Message:  ospfRouteMessage("removing or disabling OSPF on the session egress interface may drop the committing session route", route),
			Fix:      ospfWarnFix,
		})
	}

	if nextIf.Passive {
		return append(warnings, rpc.VerifyWarning{
			Code:     ospfWarnInterface,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  ospfSubject(afLabel, "interface", route.EgressInterface),
			Message:  ospfRouteMessage("marking the session egress interface passive tears down its OSPF adjacency", route),
			Fix:      ospfWarnFix,
		})
	}

	if prevIf.AreaID != nextIf.AreaID {
		return append(warnings, rpc.VerifyWarning{
			Code:     ospfWarnArea,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  ospfSubject(afLabel, "interface", route.EgressInterface),
			Message:  ospfRouteMessage("moving the session egress interface to a different OSPF area resets its adjacency", route),
			Fix:      ospfWarnFix,
		})
	}

	if ospfInterfaceAdjacencyChanged(prevIf, nextIf) {
		return append(warnings, rpc.VerifyWarning{
			Code:     ospfWarnInterface,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  ospfSubject(afLabel, "interface", route.EgressInterface),
			Message:  ospfRouteMessage("changing OSPF adjacency parameters on the session egress interface may reset its adjacency", route),
			Fix:      ospfWarnFix,
		})
	}

	return appendOSPFAreaChangeWarning(warnings, afLabel, active, candidate, prevIf.AreaID, route)
}

func appendOSPFAreaOnlyRiskWarnings(
	warnings []rpc.VerifyWarning,
	afLabel string,
	active, candidate *ospfConfig,
	route *rpc.SessionRoute,
) []rpc.VerifyWarning {
	for i := range active.Areas {
		warnings = appendOSPFAreaChangeWarning(warnings, afLabel, active, candidate, active.Areas[i].AreaID, route)
	}
	return warnings
}

func appendOSPFAreaChangeWarning(
	warnings []rpc.VerifyWarning,
	afLabel string,
	active, candidate *ospfConfig,
	areaID types.AreaID,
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
			Message:  ospfRouteMessage("removing an OSPF area carrying the committing session route may drop connectivity", route),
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

func ospfInterfaceAdjacencyChanged(prev, next interfaceConfig) bool {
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

func findOSPFInterface(cfg *ospfConfig, name string) (interfaceConfig, bool) {
	for i := range cfg.Interfaces {
		if cfg.Interfaces[i].Name == name {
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
