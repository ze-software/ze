// Design: docs/architecture/api/commands.md — per-command failure declarations
// Related: rib.go — commandDecls wiring ReplayRoutesCommand failures
// Related: replay_page.go — replayRoutesCommand, replaySequencePage, replayFamilyPage, buildFamilyReplayPage
// Related: replay_sources.go — replaySourceProgressCommand
package adj_rib_in

import (
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	fixReplayRoutesUsage   = "ze request bgp adj-rib-in replay routes <peer> <cursor> [<max-msg-id>] [family <afi/safi>]"
	fixReplaySequenceUsage = "ze request bgp adj-rib-in replay routes <peer> <from-index> [<max-msg-id>]"
	fixReplayCutUsage      = "ze request bgp adj-rib-in replay routes <peer> <cursor> <max-msg-id> [family <afi/safi>]"
	fixReplayFamilyUsage   = "ze request bgp adj-rib-in replay routes <peer> 0|<msg-id>:<store-sequence> [<max-msg-id>] family <afi/safi>"
	fixReplaySourceUsage   = "ze request bgp adj-rib-in replay routes <peer> 0 source-progress <json>"
	fixShowAdjRIBInStatus  = "ze show bgp rib | adj-rib-in | status"
)

func replayRoutesFailureDecls() []sdk.CommandFailureDecl {
	return []sdk.CommandFailureDecl{
		{
			Message: "request bgp adj-rib-in replay routes requires <target> <from-index> [<max-msg-id>]",
			Why:     "Supply a target peer IP address and cursor, with optional max-msg-id or trailing family <afi/safi>.",
			Fix:     fixReplayRoutesUsage,
		},
		{
			Message: "request bgp adj-rib-in replay routes: invalid target peer address <target> (expected an IP address)",
			Why:     "The target peer argument must parse as an IPv4 or IPv6 address.",
			Fix:     fixReplayRoutesUsage,
		},
		{
			Message: "request bgp adj-rib-in replay routes: source-progress requires exact form <target> 0 source-progress <json>",
			Why:     "The source-progress projection takes exactly four arguments and cannot be combined with a family suffix.",
			Fix:     fixReplaySourceUsage,
		},
		{
			Message: "request bgp adj-rib-in replay routes: invalid from-index <from-index> (expected a non-negative integer)",
			Why:     "The sequence cursor must parse as an unsigned 64-bit integer.",
			Fix:     fixReplaySequenceUsage,
		},
		{
			Message: "request bgp adj-rib-in replay routes: family requires <afi/safi>",
			Why:     "The trailing family selector must name a registered address family.",
			Fix:     fixReplayFamilyUsage,
		},
		{
			Message: "request bgp adj-rib-in replay routes: invalid max-msg-id <max-msg-id> (expected a non-negative integer)",
			Why:     "The upper message ID cut must parse as an unsigned 64-bit integer.",
			Fix:     fixReplayCutUsage,
		},
		{
			Message: "request bgp adj-rib-in replay routes: invalid family replay cursor <cursor> (expected 0 or <msg-id>:<store-sequence>)",
			Why:     "A family-scoped replay cursor must be 0 or two nonzero unsigned integers separated by a colon.",
			Fix:     fixReplayFamilyUsage,
		},
		{
			Message: "request bgp adj-rib-in replay routes: unknown family <afi/safi>",
			Why:     "The requested address family is not registered.",
			Fix:     fixReplayFamilyUsage,
		},
		{
			Message: "request bgp adj-rib-in replay routes: eligible <afi/safi> route from source <source> has no receive message ID",
			Why:     "Family-scoped replay orders routes by ascending receive message ID and cannot order a route without one.",
			Fix:     fixShowAdjRIBInStatus,
		},
		{
			Message: "adj-rib-in replay source progress requires cursor zero",
			Why:     "The source-progress projection reads committed source progress rather than resuming a route cursor.",
			Fix:     fixReplaySourceUsage,
		},
		{
			Message: "decode adj-rib-in replay sources: invalid JSON payload",
			Why:     "The source-progress payload must be a JSON array of ReplaySource objects.",
			Fix:     fixReplaySourceUsage,
		},
		{
			Message: "adj-rib-in replay source progress batch exceeds its limit",
			Why:     "One source-progress request may inspect at most ReplaySourceBatchMax sources at once.",
			Fix:     fixReplaySourceUsage,
		},
		{
			Message: "adj-rib-in replay source progress requires a source address",
			Why:     "Each source-progress entry must carry a valid IP address.",
			Fix:     fixReplaySourceUsage,
		},
		{
			Message: "adj-rib-in replay source progress requires an original peer owner",
			Why:     "Each source-progress entry must carry a nonzero original peer owner.",
			Fix:     fixReplaySourceUsage,
		},
		{
			Message: "adj-rib-in replay source progress requires an original physical connection",
			Why:     "Each source-progress entry must carry a nonzero connection ID.",
			Fix:     fixReplaySourceUsage,
		},
		{
			Message: "adj-rib-in replay source progress requires a received UPDATE ID",
			Why:     "Each source-progress entry must carry a nonzero received message ID.",
			Fix:     fixReplaySourceUsage,
		},
		{
			Message: "adj-rib-in replay source progress: receive store was removed",
			Why:     "The Adj-RIB-In store was removed and can no longer report committed source progress.",
			Fix:     fixShowDoctor,
		},
		{
			Message: "adj-rib-in replay source progress: receive store entered terminal state",
			Why:     "The Adj-RIB-In store stopped or failed terminally and can no longer report committed source progress.",
			Fix:     fixRestartDaemon,
		},
		{
			Message: "adj-rib-in replay source progress names a different original address",
			Why:     "The source-progress request named a different IP address than the live session recorded for that original peer owner.",
			Fix:     fixShowAdjRIBInStatus,
		},
	}
}
