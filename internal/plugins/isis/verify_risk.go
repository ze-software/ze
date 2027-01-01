// Design: docs/architecture/isis/isis-4-component-config.md -- IS-IS verify risk warnings
// Related: config_tx.go -- parsed IS-IS candidate config
// Related: register.go -- OnConfigVerifyWithContext hookup
package isis

import (
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/isis/spf"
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
	// refuse-by-default: guards runISISPluginWithOptions -- another protocol owns the route, so IS-IS does not carry the session
	if _, judged := isisSessionRoute(origin); !judged {
		return nil, nil
	}
	cand, present, err := parseClockFreeConfig(sections)
	if err != nil {
		return nil, err
	}
	// refuse-by-default: guards runISISPluginWithOptions -- absent root leaves running IS-IS unchanged
	if !present {
		return nil, nil
	}
	cfgMu.Lock()
	running := *active
	cfgMu.Unlock()
	return isisSessionRiskWarnings(&running, &cand, origin), nil
}

// isisSessionRiskWarnings judges the IS-IS config of the network instance whose table
// holds the route of the committing session.
func isisSessionRiskWarnings(running, candidate *runtimeConfig, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	route, judged := isisSessionRoute(origin)
	// refuse-by-default: guards verifyISISWithContext -- another protocol owns the route, so IS-IS does not carry the session
	if !judged {
		return nil
	}
	prev, next := running.instanceConfig(route.VRF), candidate.instanceConfig(route.VRF)
	return isisRiskWarnings(&prev, &next, origin)
}

// instanceConfig answers the IS-IS config of a network instance, the default one for an
// empty name. An instance without an `isis` block has the config that runs nothing.
func (c *runtimeConfig) instanceConfig(instance string) Config {
	if instance == "" {
		return c.cfg
	}
	return c.instances[instance].cfg
}

// isisSessionRoute answers the route of the committing session, and whether IS-IS
// must judge it, under the name IS-IS gives its routes in the Loc-RIB.
func isisSessionRoute(origin *rpc.VerifyOrigin) (rpc.SessionRoute, bool) {
	return origin.SessionRouteFor(redistevents.ProtocolName(spf.ProtocolID()))
}

// isisRiskWarnings returns structured "risk" warnings when the candidate IS-IS
// configuration disrupts the circuit, level, or process carrying the committing
// session's route, when IS-IS owns that route or nobody can tell what does. When
// nobody can tell the egress interface either, it judges each circuit.
// Warning text never includes authentication secrets or key material.
func isisRiskWarnings(active, candidate *Config, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	sessionRoute, judged := isisSessionRoute(origin)
	// refuse-by-default: guards isisSessionRiskWarnings -- another protocol owns the route, so IS-IS does not carry the session
	if !judged {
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

	route := &sessionRoute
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

	if route.EgressInterface == "" {
		return appendISISPossibleEgressRiskWarnings(warnings, active, candidate, route)
	}
	return appendISISEgressRiskWarnings(warnings, active, candidate, route)
}

// isisCircuitRiskText holds the message of each change that resets a circuit.
type isisCircuitRiskText struct {
	removed    string
	passive    string
	level      string
	parameters string
}

// isisEgressRiskText is for the circuit by which the session leaves.
var isisEgressRiskText = isisCircuitRiskText{
	removed:    "removing or disabling IS-IS on the session egress circuit may drop the committing session route",
	passive:    "marking the session egress circuit passive tears down its IS-IS adjacency",
	level:      "changing the IS-IS circuit level rebuilds the circuit and resets its adjacency",
	parameters: "changing IS-IS circuit parameters on the session egress interface may reset its adjacency",
}

// isisPossibleEgressRiskText is for a circuit when nobody can tell by which one the
// session leaves. The subject of the warning names the interface.
var isisPossibleEgressRiskText = isisCircuitRiskText{
	removed:    "removing or disabling IS-IS on this interface, which may carry the committing session, may cut the session off",
	passive:    "marking this interface passive tears down its IS-IS adjacency, and the interface may carry the committing session",
	level:      "changing the IS-IS level of this interface resets its adjacency, and the interface may carry the committing session",
	parameters: "changing IS-IS circuit parameters on this interface may reset its adjacency, and the interface may carry the committing session",
}

// appendISISEgressRiskWarnings judges the circuit by which the session leaves.
func appendISISEgressRiskWarnings(
	warnings []rpc.VerifyWarning,
	active, candidate *Config,
	route *rpc.SessionRoute,
) []rpc.VerifyWarning {
	prevIf, found := findISISInterface(active, route.EgressInterface)
	if !found {
		return warnings
	}
	// A circuit that the candidate lacks is the zero value, which is not enabled.
	nextIf, _ := findISISInterface(candidate, route.EgressInterface)
	return appendISISCircuitRiskWarning(warnings, route.EgressInterface, &prevIf, &nextIf, &isisEgressRiskText, route)
}

// appendISISPossibleEgressRiskWarnings judges each circuit, because any of them can
// carry the session when the hub could not resolve the egress interface.
func appendISISPossibleEgressRiskWarnings(
	warnings []rpc.VerifyWarning,
	active, candidate *Config,
	route *rpc.SessionRoute,
) []rpc.VerifyWarning {
	nextByName := make(map[string]*InterfaceConfig, len(candidate.Interfaces))
	for i := range candidate.Interfaces {
		nextByName[candidate.Interfaces[i].Name] = &candidate.Interfaces[i]
	}
	for i := range active.Interfaces {
		prevIf := &active.Interfaces[i]
		nextIf, kept := nextByName[prevIf.Name]
		if !kept {
			nextIf = &InterfaceConfig{}
		}
		warnings = appendISISCircuitRiskWarning(warnings, prevIf.Name, prevIf, nextIf, &isisPossibleEgressRiskText, route)
	}
	return warnings
}

// appendISISCircuitRiskWarning appends at most one warning, for the first change from
// prevIf to nextIf that resets the circuit. A circuit that is disabled or passive now
// has no adjacency to lose. nextIf is the zero value when the candidate lacks the
// circuit.
func appendISISCircuitRiskWarning(
	warnings []rpc.VerifyWarning,
	name string,
	prevIf, nextIf *InterfaceConfig,
	text *isisCircuitRiskText,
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
		code, message = isisWarnCircuit, text.removed
	case nextIf.Passive:
		code, message = isisWarnCircuit, text.passive
	case prevIf.Level != nextIf.Level:
		code, message = isisWarnLevel, text.level
	case isisCircuitAdjacencyChanged(prevIf, nextIf):
		code, message = isisWarnCircuit, text.parameters
	default:
		return warnings
	}

	var tb textbuf.Buffer
	return append(warnings, rpc.VerifyWarning{
		Code:     code,
		Severity: rpc.VerifyWarningSeverityRisk,
		Subject:  tb.Str("isis/interface/").Str(name).String(),
		Message:  isisRouteMessage(message, route),
		Fix:      isisWarnFix,
	})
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

// findISISInterface finds the interface of cfg that is the given device. The
// config names an interface by its logical name, and the session route names the
// device, so the name is resolved when the two differ. A name that resolves to no
// device carries no session.
func findISISInterface(cfg *Config, device string) (InterfaceConfig, bool) {
	for i := range cfg.Interfaces {
		if cfg.Interfaces[i].Name == device {
			return cfg.Interfaces[i], true
		}
		if resolved, err := iface.ResolveDevice(cfg.Interfaces[i].Name); err == nil && resolved == device {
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
