// Design: docs/architecture/isis/isis-4-component-config.md -- IS-IS verify risk warnings
// Related: config_tx.go -- parsed IS-IS candidate config
// Related: register.go -- OnConfigVerifyWithContext hookup
package isis

import (
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/textbuf"
	isistypes "github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	isisWarnProcess = "isis-process-disruption"
	isisWarnLevel   = "isis-level-disruption"
	isisWarnCircuit = "isis-circuit-disruption"
	isisWarnFix     = "verify IS-IS reachability and run 'commit confirmed 120' or 'commit now force'"
)

// verifyISISWithContext runs ConfigTx.Verify first so pending candidate state
// stays unchanged, then evaluates risk warnings against the active config.
func verifyISISWithContext(
	tx *sdk.ConfigTx[runtimeConfig],
	cfgMu *sync.Mutex,
	active *runtimeConfig,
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
	cand, present, err := parseClockFreeConfig(sections)
	if err != nil {
		return nil, err
	}
	// refuse-by-default: guards runISISPluginWithFactory -- absent root leaves running IS-IS unchanged
	if !present {
		return nil, nil
	}
	cfgMu.Lock()
	prev := active.cfg
	cfgMu.Unlock()
	return isisRiskWarnings(&prev, &cand.cfg, origin), nil
}

// isisRiskWarnings returns structured "risk" warnings when the candidate IS-IS
// configuration disrupts the circuit, level, or process carrying the committing
// session's IS-IS route. Warning text never includes authentication secrets or
// key material.
func isisRiskWarnings(active, candidate *Config, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	if origin == nil {
		return nil
	}
	if origin.LocalVerified {
		return nil
	}
	if origin.SessionRoute == nil {
		return nil
	}
	if !strings.EqualFold(origin.SessionRoute.RouteProtocol, "isis") {
		return nil
	}
	if active == nil {
		return nil
	}
	if candidate == nil {
		return nil
	}
	if !active.Present() {
		return nil
	}

	route := origin.SessionRoute
	if !candidate.Present() {
		return []rpc.VerifyWarning{{
			Code:     isisWarnProcess,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  "isis",
			Message:  isisRouteMessage("removing or disabling the IS-IS process may drop the committing session route", route),
			Fix:      isisWarnFix,
		}}
	}

	var warnings []rpc.VerifyWarning

	if active.SystemID != candidate.SystemID || !slices.EqualFunc(active.NETs, candidate.NETs, isistypes.NET.Equal) {
		warnings = append(warnings, rpc.VerifyWarning{
			Code:     isisWarnProcess,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  "isis/identity",
			Message:  isisRouteMessage("changing the IS-IS system-id or NET list rebuilds circuits and may drop the committing session route", route),
			Fix:      isisWarnFix,
		})
	}

	if active.Level != candidate.Level {
		warnings = append(warnings, rpc.VerifyWarning{
			Code:     isisWarnLevel,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  "isis/level",
			Message:  isisRouteMessage("changing the IS-IS instance level may drop adjacencies carrying the committing session route", route),
			Fix:      isisWarnFix,
		})
	}

	if !active.Overload && candidate.Overload {
		warnings = append(warnings, rpc.VerifyWarning{
			Code:     isisWarnLevel,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  "isis/overload",
			Message:  isisRouteMessage("enabling the IS-IS overload bit diverts transit traffic away from this router", route),
			Fix:      isisWarnFix,
		})
	}

	if active.Level.HasL1() && active.Level1AuthKeyChain != candidate.Level1AuthKeyChain {
		warnings = append(warnings, rpc.VerifyWarning{
			Code:     isisWarnLevel,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  "isis/level-1/auth",
			Message:  isisRouteMessage("changing the IS-IS Level-1 authentication key-chain selection may drop adjacencies", route),
			Fix:      isisWarnFix,
		})
	}

	if active.Level.HasL2() && active.Level2AuthKeyChain != candidate.Level2AuthKeyChain {
		warnings = append(warnings, rpc.VerifyWarning{
			Code:     isisWarnLevel,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  "isis/level-2/auth",
			Message:  isisRouteMessage("changing the IS-IS Level-2 authentication key-chain selection may drop adjacencies", route),
			Fix:      isisWarnFix,
		})
	}

	if route.EgressInterface != "" {
		warnings = appendISISCircuitRiskWarnings(warnings, active, candidate, route)
	}

	return warnings
}

func appendISISCircuitRiskWarnings(
	warnings []rpc.VerifyWarning,
	active, candidate *Config,
	route *rpc.SessionRoute,
) []rpc.VerifyWarning {
	prevIf, found := findISISInterface(active, route.EgressInterface)
	if !found {
		return warnings
	}
	if !prevIf.Enabled {
		return warnings
	}
	if prevIf.Passive {
		return warnings
	}

	var tb textbuf.Buffer
	subject := tb.Str("isis/interface/").Str(route.EgressInterface).String()

	nextIf, stillExists := findISISInterface(candidate, route.EgressInterface)
	if !stillExists {
		return append(warnings, rpc.VerifyWarning{
			Code:     isisWarnCircuit,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  subject,
			Message:  isisRouteMessage("removing or disabling IS-IS on the session egress circuit may drop the committing session route", route),
			Fix:      isisWarnFix,
		})
	}
	if !nextIf.Enabled {
		return append(warnings, rpc.VerifyWarning{
			Code:     isisWarnCircuit,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  subject,
			Message:  isisRouteMessage("removing or disabling IS-IS on the session egress circuit may drop the committing session route", route),
			Fix:      isisWarnFix,
		})
	}

	if nextIf.Passive {
		return append(warnings, rpc.VerifyWarning{
			Code:     isisWarnCircuit,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  subject,
			Message:  isisRouteMessage("marking the session egress circuit passive tears down its IS-IS adjacency", route),
			Fix:      isisWarnFix,
		})
	}

	if prevIf.Level != nextIf.Level {
		return append(warnings, rpc.VerifyWarning{
			Code:     isisWarnLevel,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  subject,
			Message:  isisRouteMessage("changing the IS-IS circuit level rebuilds the circuit and resets its adjacency", route),
			Fix:      isisWarnFix,
		})
	}

	if isisCircuitAdjacencyChanged(&prevIf, &nextIf) {
		return append(warnings, rpc.VerifyWarning{
			Code:     isisWarnCircuit,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  subject,
			Message:  isisRouteMessage("changing IS-IS circuit parameters on the session egress interface may reset its adjacency", route),
			Fix:      isisWarnFix,
		})
	}

	return warnings
}

func isisCircuitAdjacencyChanged(prev, next *InterfaceConfig) bool {
	if prev.CircuitType != next.CircuitType {
		return true
	}
	if !slices.Equal(prev.AddressFamily, next.AddressFamily) {
		return true
	}
	if prev.Level1.AuthKeyChain != next.Level1.AuthKeyChain {
		return true
	}
	if prev.Level2.AuthKeyChain != next.Level2.AuthKeyChain {
		return true
	}
	return false
}

func findISISInterface(cfg *Config, name string) (InterfaceConfig, bool) {
	for i := range cfg.Interfaces {
		if cfg.Interfaces[i].Name == name {
			return cfg.Interfaces[i], true
		}
	}
	return InterfaceConfig{}, false
}

func isisRouteMessage(base string, route *rpc.SessionRoute) string {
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
