// Design: docs/architecture/api/commands.md — per-command failure declarations
// Related: rib.go — commandDecls wiring each command's declared failure table
// Related: rib_commands.go — parseBoundFamilyCommand and refreshSelectedCommand
// Related: rib_replay.go — refeedLocal and refeedLocalRow
// Related: rib_resend_excluding_owner.go — ownerExcludedResendCommand and buildFailureError
package rib

import (
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	fixRestartConfiguredPlugin = "ze request plugin restart <configured-name>"
	fixShowPeerDetail          = "ze show bgp peer | limit ip <peer>"
	fixClearRIBOutFamily       = "ze clear bgp rib out <peer> family <afi/safi>"
	fixClearRIBOutPeer         = "ze clear bgp rib out <peer>"
	fixOwnerExcludedScope      = "ze clear bgp rib out-excluding-owner owner <nonzero-owner> [family <afi/safi>]"
	fixOwnerExcludedRepeat     = "ze clear bgp rib out-excluding-owner owner <owner> [family <afi/safi>]"
)

func boundFamilyArgumentFailures(cmdName, fixUsage string) []sdk.CommandFailureDecl {
	const whyGrammar = "Supply a peer IP address followed by owner <nonzero-owner>, session <nonzero-session>, and family <afi/safi>."
	return []sdk.CommandFailureDecl{
		{
			Message: cmdName + ": expected 7 arguments (<peer> owner <peer-owner> session <destination-session> family <afi/safi>)",
			Why:     whyGrammar,
			Fix:     fixUsage,
		},
		{
			Message: cmdName + ": peer address is not a valid IP address",
			Why:     whyGrammar,
			Fix:     fixUsage,
		},
		{
			Message: cmdName + `: expected keyword "owner" before peer owner`,
			Why:     whyGrammar,
			Fix:     fixUsage,
		},
		{
			Message: cmdName + ": peer owner must be an unsigned integer",
			Why:     whyGrammar,
			Fix:     fixUsage,
		},
		{
			Message: cmdName + ": peer owner must be nonzero",
			Why:     whyGrammar,
			Fix:     fixUsage,
		},
		{
			Message: cmdName + `: expected keyword "session" before destination session`,
			Why:     whyGrammar,
			Fix:     fixUsage,
		},
		{
			Message: cmdName + ": destination session must be an unsigned integer",
			Why:     whyGrammar,
			Fix:     fixUsage,
		},
		{
			Message: cmdName + ": destination session must be nonzero",
			Why:     whyGrammar,
			Fix:     fixUsage,
		},
		{
			Message: cmdName + `: expected keyword "family" before address family`,
			Why:     whyGrammar,
			Fix:     fixUsage,
		},
		{
			Message: cmdName + ": unknown address family <afi/safi>",
			Why:     "The requested address family is not registered.",
			Fix:     fixUsage,
		},
	}
}

func refreshSelectedFailureDecls() []sdk.CommandFailureDecl {
	const whyRefused = "The deciding dispatcher could not queue a refresh for the captured destination and family."
	decls := boundFamilyArgumentFailures(ribevents.RefreshSelectedCommand, fixRefreshSelectedCmd)
	return append(decls,
		sdk.CommandFailureDecl{
			Message: "an ordinary destination has no deciding refresh worker",
			Why:     "Selected family refresh requires an active deciding refresh dispatcher.",
			Fix:     fixRestartConfiguredPlugin,
		},
		sdk.CommandFailureDecl{
			Message: "the captured ordinary destination session is no longer current",
			Why:     "Selected refresh must preserve the destination's live captured owner and session.",
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "selected family refresh was refused: selected refresh dispatcher has stopped; reconnect the deciding process",
			Why:     whyRefused,
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "selected family refresh was refused: selected refresh names no admitted destination Session; use its current ordinary UP receipt",
			Why:     whyRefused,
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "selected family refresh was refused: selected refresh owner differs from its captured destination; preserve the original Peer owner",
			Why:     whyRefused,
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "selected family refresh was refused: selected output to <peer> Session <destination-session> was refused because the engine retired that Session (<cause>); its routes leave with the Session's DOWN and its successor Session sends its own initial sync, so repeat the operation once the peer is established again",
			Why:     whyRefused,
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "selected family refresh was refused: selected refresh family was not registered for this captured Session; use a family from its OPEN",
			Why:     whyRefused,
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "selected family refresh was refused: selected refresh marker writer is unavailable; bind the SDK refresh operation before admitting destinations",
			Why:     whyRefused,
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "selected family refresh was refused: selected refresh owner differs from the active captured Session; preserve the original peer owner",
			Why:     whyRefused,
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "selected family refresh was refused: selected refresh owner differs from the queued captured Session; preserve the original peer owner",
			Why:     whyRefused,
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "the selected refresh dispatcher failed fatally: <cause>",
			Why:     "The dispatcher stopped deciding output for every destination, so no refresh can settle.",
			Fix:     fixRestartConfiguredPlugin,
		},
		sdk.CommandFailureDecl{
			Message: "selected family refresh did not settle: <cause>",
			Why:     "The destination refresh did not finish before the command deadline or its captured session ended.",
			Fix:     fixShowRIBStatus,
		},
	)
}

func refeedLocalFailureDecls() []sdk.CommandFailureDecl {
	decls := boundFamilyArgumentFailures(ribevents.RefeedLocalCommand, fixRefeedLocalCmd)
	return append(decls,
		sdk.CommandFailureDecl{
			Message: "the captured destination session is no longer current",
			Why:     "Direct-row refeed must preserve the destination's live captured owner and session.",
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "direct-row refeed has no bound update-route sender",
			Why:     "The RIB process cannot issue bound rebuild requests without an engine RPC sender.",
			Fix:     fixRestartConfiguredPlugin,
		},
		sdk.CommandFailureDecl{
			Message: "direct-row refeed did not complete before the deadline: <cause>",
			Why:     "The command deadline expired before every direct row was rebuilt.",
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "the captured destination session has ended",
			Why:     "The destination session ended before direct-row refeed completed; its replacement session advertises current routes from scratch.",
			Fix:     fixShowPeerDetail,
		},
		sdk.CommandFailureDecl{
			Message: "direct row <prefix> has no stored sent receipt",
			Why:     "A bound Expected rebuild requires the row's stored sent message receipt.",
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "the captured destination session has ended: <cause>",
			Why:     "The destination session retired before direct-row refeed completed; its replacement session advertises current routes from scratch.",
			Fix:     fixShowPeerDetail,
		},
		sdk.CommandFailureDecl{
			Message: "direct-row refeed request failed: <cause>",
			Why:     "The bound rebuild request for <prefix> failed on the engine or transport.",
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "direct-row refeed received no bound update-route output",
			Why:     "The bound rebuild for <prefix> returned no writer output.",
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "direct-row refeed failed for <prefix>: <failure>",
			Why:     "The engine refused the bound rebuild for this direct row.",
			Fix:     fixShowRIBStatus,
		},
		sdk.CommandFailureDecl{
			Message: "direct row <prefix> was not rebuilt: <warnings>",
			Why:     "The final writer left the bound rebuild off the wire because its sent receipt was overtaken or its path is no longer current.",
			Fix:     fixShowRIBStatus,
		},
	)
}

func ownerExcludedResendFailureDecls() []sdk.CommandFailureDecl {
	const whyCapture = "Replay must preserve each destination's original owner and live UP receipt"
	return []sdk.CommandFailureDecl{
		// Group (1): invalid scope (parseOwnerExcludedResend).
		{
			Message: "The owner-excluded route replay has an invalid scope",
			Why:     "Supply one nonzero original owner and an optional registered address family",
			Fix:     fixOwnerExcludedScope,
		},
		// Group (2): capture and selection refusals (ownerExcludedResendRefusal).
		{
			Message: "The owner-excluded route replay could not complete: context deadline exceeded",
			Why:     whyCapture,
			Fix:     fixShowRIBStatus,
		},
		{
			Message: "The owner-excluded route replay could not complete: a live destination has no original owner",
			Why:     whyCapture,
			Fix:     fixShowRIBStatus,
		},
		{
			Message: "The owner-excluded route replay could not complete: a live destination has no captured control metadata",
			Why:     whyCapture,
			Fix:     fixShowRIBStatus,
		},
		{
			Message: "The owner-excluded route replay could not complete: a live destination has no observed address",
			Why:     whyCapture,
			Fix:     fixShowRIBStatus,
		},
		{
			Message: "The owner-excluded route replay could not complete: a live destination has no matching original owner",
			Why:     whyCapture,
			Fix:     fixShowRIBStatus,
		},
		{
			Message: "The owner-excluded route replay could not complete: a live destination has no captured UP receipt",
			Why:     whyCapture,
			Fix:     fixShowRIBStatus,
		},
		{
			Message: "The owner-excluded route replay could not complete: a retained sent route has no immutable attribute snapshot",
			Why:     whyCapture,
			Fix:     fixShowRIBStatus,
		},
		{
			Message: "The owner-excluded route replay could not complete: an ordinary destination has no deciding refresh worker",
			Why:     whyCapture,
			Fix:     fixShowRIBStatus,
		},
		{
			Message: "The owner-excluded route replay could not complete: the captured ordinary destination has ended",
			Why:     whyCapture,
			Fix:     fixShowRIBStatus,
		},
		{
			Message: "The owner-excluded route replay could not complete: the captured ordinary destination has another owner",
			Why:     whyCapture,
			Fix:     fixShowRIBStatus,
		},
		// Group (3): ordinary-destination failures (counted on problem line).
		{
			Message: "The owner-excluded route replay failed for <count> destination(s) (<family>): selected dispatcher failed fatally",
			Why:     "The dispatcher stopped deciding output for every destination, so no refresh can settle and the bracket was left open with no EoRR.",
			Fix:     fixRestartConfiguredPlugin,
		},
		{
			Message: "The owner-excluded route replay failed for <count> destination(s) (<family>): selected refresh dispatcher has stopped",
			Why:     "The deciding dispatcher stopped before queueing the family refresh, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again.",
			Fix:     fixClearRIBOutFamily,
		},
		{
			Message: "The owner-excluded route replay failed for <count> destination(s) (<family>): selected refresh family was not registered for this captured Session",
			Why:     "The requested family was registered after the destination's session came up, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again.",
			Fix:     fixClearRIBOutFamily,
		},
		{
			Message: "The owner-excluded route replay failed for <count> destination(s) (<family>): selected refresh marker writer is unavailable",
			Why:     "The deciding dispatcher has no marker writer bound, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again.",
			Fix:     fixClearRIBOutFamily,
		},
		{
			Message: "The owner-excluded route replay failed for <count> destination(s) (<family>): selected refresh owner differs from the captured Session",
			Why:     "An active or queued refresh on the destination carries a different owner, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again.",
			Fix:     fixClearRIBOutFamily,
		},
		{
			Message: "The owner-excluded route replay failed for <count> destination(s) (<family>): ordinary destination did not queue or settle before the deadline",
			Why:     "The command deadline expired before every ordinary destination family was queued and settled, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again.",
			Fix:     fixClearRIBOutFamily,
		},
		{
			Message: "The owner-excluded route replay failed for <count> destination(s) (<family>): captured ordinary destination session ended",
			Why:     "The captured session ended, and the new session's initial advertisement sends this family again.",
			Fix:     fixShowPeerDetail,
		},
		// Group (4): auxiliary-destination failures (counted on problem line, no EoRR).
		{
			Message: "The owner-excluded route replay failed for <count> destination(s) (<family>): captured auxiliary destination session ended",
			Why:     "The captured session ended, and the new session's initial advertisement sends this family again.",
			Fix:     fixShowPeerDetail,
		},
		{
			Message: "The owner-excluded route replay failed for <count> destination(s) (<family>): auxiliary BoRR, bound replay, or EoRR request failed",
			Why:     "When the BoRR was refused, nothing of the family was sent and the peer keeps the routes it has. When a bound replay or EoRR request failed or expired, or the BoRR got no answer, no EoRR follows and the peer may hold stale routes until sent again.",
			Fix:     fixClearRIBOutFamily,
		},
		{
			Message: "The owner-excluded route replay failed for <count> destination(s) (<family>): overtaken row did not settle before the command deadline",
			Why:     "One or more captured sent rows stayed overtaken when the 30 s budget ended (the first is named, the others are counted), leaving the bracket open with no EoRR so the peer may hold stale routes until sent again.",
			Fix:     fixClearRIBOutFamily,
		},
		// Several failed families of one live destination.
		{
			Message: "The owner-excluded route replay failed for 1 destination (all families)",
			Why:     "Two or more families of one live destination failed and got no EoRR. The line of each family says what the destination was sent.",
			Fix:     fixClearRIBOutPeer,
		},
		// Multi-destination live failure precedence (rung iii).
		{
			Message: "The owner-excluded route replay failed for <count> destinations (<family>)",
			Why:     "Two or more live destinations failed and got no EoRR. The line of each destination says what it was sent; repeat the owner-excluded replay as typed.",
			Fix:     fixOwnerExcludedRepeat,
		},
	}
}
