// Design: docs/architecture/api/commands.md — `show bgp update-delay`
// Related: internal/component/bgp/reactor/update_delay.go — the hold this reports
// RFC: standards/rfc/short/rfc4724.md — the deferral this command makes visible

package peer

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// cmdBgpUpdateDelay is the command path an operator types.
const cmdBgpUpdateDelay = "show bgp update-delay"

// The JSON keys this command's payload carries, in the order registerColumns
// declares them. Each one is the kebab-case tag of a plugin.UpdateDelayStatus
// field, so the struct and the column order cannot drift apart silently.
const (
	fieldUpdateDelayConfigured     = "configured"
	fieldUpdateDelayHolding        = "holding"
	fieldUpdateDelayReleased       = "released"
	fieldUpdateDelayReason         = "reason"
	fieldUpdateDelayExpectedPeers  = "expected-peers"
	fieldUpdateDelayPeersHeld      = "peers-held"
	fieldUpdateDelayPeersConverged = "peers-converged"
	fieldUpdateDelayMaxDelay       = "max-delay-seconds"
	fieldUpdateDelayByDefault      = "max-delay-default"
	fieldUpdateDelayEstablishWait  = "establish-wait-seconds"
)

// handleBgpUpdateDelay answers `show bgp update-delay`: whether this speaker is
// withholding its initial routing update, why, and what it is waiting for.
//
// It exists because a holding daemon and a broken one look identical from
// outside. The engine logs the same facts, at INFO, which the default WARN level
// suppresses, so an operator watching a speaker that has come up and advertised
// nothing has no way to tell "converging as configured" from "wedged". That is
// the question this command answers, and it is why the payload carries the
// counts rather than a single word: `expected-peers` against `peers-converged`
// says WHICH neighbor has not finished.
//
// Takes no argument. The hold is a property of the speaker, not of a peer.
//
// A daemon whose BGP reactor has not attached answers "not configured", from
// its Coordinator (Coordinator.UpdateDelayStatus). So the guards below are for
// a process with no daemon behind it, and are not pluginserver.RequireBGP.
func handleBgpUpdateDelay(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	if ctx == nil {
		return refuseUpdateDelay()
	}
	if ctx.Reactor() == nil {
		return refuseUpdateDelay()
	}

	var status plugin.UpdateDelayStatus
	inst := effectiveInstance(ctx)
	if inst == "" {
		status = ctx.Reactor().UpdateDelayStatus()
	} else if provider, ok := ctx.Reactor().(instanceUpdateDelayProvider); ok {
		status = provider.UpdateDelayStatusInInstance(inst)
	} else {
		status = ctx.Reactor().UpdateDelayStatus()
	}

	// Structured data, not a formatted string, so `| json`, `| yaml` and
	// `| table` each render it (ai/rules/cli.md).
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{
		fieldUpdateDelayConfigured:     status.Configured,
		fieldUpdateDelayHolding:        status.Holding,
		fieldUpdateDelayReleased:       status.Released,
		fieldUpdateDelayReason:         status.Reason,
		fieldUpdateDelayExpectedPeers:  status.ExpectedPeers,
		fieldUpdateDelayPeersHeld:      status.PeersHeld,
		fieldUpdateDelayPeersConverged: status.PeersConverged,
		fieldUpdateDelayMaxDelay:       status.MaxDelaySeconds,
		fieldUpdateDelayByDefault:      status.MaxDelayByDefault,
		fieldUpdateDelayEstablishWait:  status.EstablishWaitSeconds,
	}}, nil
}

func refuseUpdateDelay() (*plugin.Response, error) {
	fault := plugin.BGPNotRunning(noBGPToShow)
	return plugin.OperatorErrorResponse(fault), fault
}
