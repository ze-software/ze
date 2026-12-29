// Design: docs/architecture/cli/command-verbs.md -- explicit targets for actions.
// Related: peer.go -- the individual peer teardown command.
// Related: register_reset.go -- RPC and command metadata registration for BGP reset commands.
// Related: internal/component/bgp/plugins/rib/rib_bound_replay.go -- captured replay.
package peer

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	resetPath          = "request bgp reset"
	boundReplayPath    = "request bgp rib replay-destination"
	resetFieldFamily   = "family"
	resetFieldScope    = "scope"
	resetFieldResult   = "result"
	resetFieldOwner    = "peer-owner"
	resetFieldSession  = "destination-session"
	resetFieldReason   = "reason"
	resetResultApplied = "replayed"
	resetResultAsked   = "requested"
	resetResultQueued  = "queued"
	resetResultSkipped = "skipped"
	resetResultFailed  = "failed"
	// resetResultPostponed: nothing was sent yet. bgp-rib keeps the refresh and
	// sends it whole after the End-of-RIB of the family.
	resetResultPostponed = "postponed"
)

type resetScope uint8

const (
	resetAll resetScope = iota + 1
	resetExternal
	resetGroup
)

type resetDirection uint8

const (
	resetHard resetDirection = iota + 1
	resetIn
	resetOut
)

type resetCommand struct {
	path       string
	method     string
	scope      resetScope
	directions []resetDirection
}

type resetSelection struct {
	scope  resetScope
	group  string
	family family.Family
}

type resetPeerResult struct {
	result string
	reason string
}

func (declaration *resetCommand) handle(ctx *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
	reactor, response, err := plugindispatch.RequireBGP(ctx, noBGPToChange)
	if err != nil {
		return response, err
	}
	inst := effectiveInstance(ctx)
	if !ctx.Sender.IsOperator() {
		return resetRefusal("Cannot reset BGP sessions from a plugin",
			"This operation acts on an operator-selected set of configured peers.", instanceCommand(resetPath, inst))
	}
	selection, fault := declaration.selection(args, inst)
	if fault != nil {
		return plugin.OperatorErrorResponse(fault), fault
	}
	peers, peersResp, peersErr := peersForInstance(ctx)
	if peersErr != nil {
		return peersResp, peersErr
	}
	if selection.scope == resetGroup && !selection.groupExists(reactor, inst, peers) {
		var message textbuf.Buffer
		return resetRefusal(message.Str("Unknown BGP peer group ").Quoted(selection.group).String(),
			"No configured BGP peer group has that exact name.", "ze show configuration")
	}
	rows := make(plugin.Slice[plugin.Map], 0)
	selected := 0
	for i := range peers {
		peer := &peers[i]
		if !selection.includes(peer) {
			continue
		}
		selected++
		for _, direction := range declaration.directions {
			result := resetOnePeer(ctx, reactor, peer, selection.family, direction)
			rows = append(rows, result.row(peer, direction))
		}
	}
	data := plugin.Map{resetFieldScope: selection.scopeName(), "peers-selected": selected, fieldPeers: rows}
	if selection.scope != resetAll {
		data[resetFieldFamily] = selection.family.String()
	}
	if selection.scope == resetGroup {
		data[fieldGroup] = selection.group
	}
	return plugin.NewResponse(plugin.StatusDone, data), nil
}

func (declaration *resetCommand) selection(args command.ValidatedArgs, instance string) (resetSelection, *opererr.Error) {
	selection := resetSelection{scope: declaration.scope}
	zeCmd := zeInstanceCommand(declaration.path, instance)
	if selection.scope == resetAll {
		if len(args.Tokens()) != 0 {
			return resetSelection{}, opererr.New("The all-peers reset takes no arguments",
				"The word all already states the complete selection.", zeCmd)
		}
		return selection, nil
	}
	if selection.scope == resetGroup {
		missingGroup := func() (resetSelection, *opererr.Error) {
			return resetSelection{}, opererr.New("A BGP peer group is required",
				"The reset must name one configured group.", zeCmd+" <group> <afi> <safi>")
		}
		value, present := args.Positional(fieldGroup)
		if !present {
			return missingGroup()
		}
		if value == "" {
			return missingGroup()
		}
		selection.group = value
	}
	missingFamily := func() (resetSelection, *opererr.Error) {
		fix := zeCmd + " <afi> <safi>"
		if selection.scope == resetGroup {
			fix = zeCmd + " <group> <afi> <safi>"
		}
		return resetSelection{}, opererr.New("A registered BGP address family is required",
			"The reset takes an AFI followed by a SAFI, such as ipv4 unicast.", fix)
	}
	afi, hasAFI := args.Positional("afi")
	if !hasAFI {
		return missingFamily()
	}
	safi, hasSAFI := args.Positional("safi")
	if !hasSAFI {
		return missingFamily()
	}
	value, found := family.LookupFamily(strings.ToLower(afi + "/" + safi))
	if !found {
		return missingFamily()
	}
	selection.family = value
	return selection, nil
}

func (selection resetSelection) groupExists(reactor plugin.ReactorLifecycle, instance string, peers []plugin.PeerInfo) bool {
	for i := range peers {
		if peers[i].GroupName == selection.group {
			return true
		}
	}
	bgp := bgpConfigContainer(reactor.GetConfigTree(), instance)
	groups, _ := bgp[fieldGroup].(map[string]any)
	_, exists := groups[selection.group]
	return exists
}

func (selection resetSelection) includes(peer *plugin.PeerInfo) bool {
	switch selection.scope {
	case resetAll:
		return true
	case resetExternal:
		return !peer.IsIBGP && !peer.PeerAS.IsZero() && slices.Contains(peer.ConfiguredFamilies, selection.family)
	case resetGroup:
		return peer.GroupName == selection.group && slices.Contains(peer.ConfiguredFamilies, selection.family)
	default:
		panic("BUG: BGP reset scope is not declared")
	}
}

func (selection resetSelection) scopeName() string {
	switch selection.scope {
	case resetAll:
		return "all"
	case resetExternal:
		return "external"
	case resetGroup:
		return "peer-group"
	default:
		panic("BUG: BGP reset scope is not declared")
	}
}

func resetOnePeer(ctx *plugindispatch.CommandContext, reactor plugin.ReactorLifecycle, peer *plugin.PeerInfo, fam family.Family, direction resetDirection) resetPeerResult {
	if err := ctx.Context().Err(); err != nil {
		return resetPeerResult{resetResultSkipped, err.Error()}
	}
	if peer.AdministrativeDown {
		return resetPeerResult{resetResultSkipped, "Peer is administratively disabled."}
	}
	if peer.State != plugin.PeerStateEstablished {
		return resetPeerResult{resetResultSkipped, "Peer has no established session."}
	}
	if peer.PeerOwner == 0 {
		return resetPeerResult{resetResultSkipped, "No established session identity was captured."}
	}
	if peer.DestinationSession == 0 {
		return resetPeerResult{resetResultSkipped, "No established session identity was captured."}
	}
	if direction != resetHard && !slices.Contains(peer.NegotiatedFamilies, fam) {
		return resetPeerResult{resetResultSkipped, "The session did not negotiate this address family."}
	}
	sender, err := ctx.Sender.WithDestination(peer.PeerOwner, peer.DestinationSession)
	if err != nil {
		return resetPeerResult{resetResultFailed, err.Error()}
	}
	switch direction {
	case resetHard:
		return resetHardPeer(reactor, peer, sender)
	case resetIn:
		return resetInboundPeer(ctx, reactor, peer, fam, sender)
	case resetOut:
		return resetOutboundPeer(ctx, peer, fam)
	default:
		panic("BUG: BGP reset direction is not declared")
	}
}

func resetHardPeer(reactor plugin.ReactorLifecycle, peer *plugin.PeerInfo, sender plugin.Sender) resetPeerResult {
	resetter, ok := reactor.(plugin.ReactorBGPSessionReset)
	if !ok {
		return resetPeerResult{resetResultFailed, "The reactor does not support a session-bound reset."}
	}
	result, err := resetter.ResetBGPSession(peer.Address, sender)
	if err != nil {
		return resetPeerResult{resetResultFailed, err.Error()}
	}
	switch result {
	case plugin.BGPSessionResetRequested:
		return resetPeerResult{result: resetResultAsked}
	case plugin.BGPSessionResetQueued:
		return resetPeerResult{resetResultQueued, "Waiting for this session's initial route exchange."}
	case plugin.BGPSessionResetSkipped:
		return resetPeerResult{resetResultSkipped, "The captured session ended before reset."}
	case plugin.BGPSessionResetUnspecified:
		return resetPeerResult{resetResultFailed, "The reactor returned no reset result."}
	default:
		panic("BUG: BGP reactor returned an unknown reset result")
	}
}

func resetInboundPeer(ctx *plugindispatch.CommandContext, reactor plugin.ReactorLifecycle, peer *plugin.PeerInfo, fam family.Family, sender plugin.Sender) resetPeerResult {
	if !peer.NegotiatedRouteRefresh {
		return resetPeerResult{resetResultSkipped, "The session did not negotiate Route Refresh."}
	}
	refresher, ok := reactor.(plugin.ReactorBoundForwardCoordinator)
	if !ok {
		return resetPeerResult{resetResultFailed, "The reactor does not support a session-bound Route Refresh request."}
	}
	sel := selector.ParseDefault(peer.Address.String())
	if err := refresher.SendRefreshBound(ctx.OriginContext(), sel, uint16(fam.AFI), uint8(fam.SAFI), sender); err != nil {
		return resetPeerResult{resetResultFailed, err.Error()}
	}
	return resetPeerResult{result: resetResultAsked}
}

func resetOutboundPeer(ctx *plugindispatch.CommandContext, peer *plugin.PeerInfo, fam family.Family) resetPeerResult {
	dispatcher := ctx.Dispatcher()
	if dispatcher == nil {
		return resetPeerResult{resetResultFailed, "The RIB replay command cannot be reached."}
	}
	var owner, session textbuf.Buffer
	args := []string{owner.Uint(peer.PeerOwner).String(), session.Uint(peer.DestinationSession).String(), fam.String()}
	handoff := *ctx
	handoff.Selectors = nil
	response, err := dispatcher.ForwardToPluginAfterEvents(&handoff, boundReplayPath, args, "")
	if err != nil {
		return resetPeerResult{resetResultFailed, err.Error()}
	}
	if response == nil {
		return resetPeerResult{resetResultFailed, "The RIB returned no replay reply."}
	}
	if response.Status != plugin.StatusDone {
		return resetPeerResult{resetResultFailed, response.Error}
	}
	raw, ok := response.Data.(plugin.RawJSON)
	if !ok {
		return resetPeerResult{resetResultFailed, "The RIB returned no structured replay result."}
	}
	return replayAnswerResult(raw)
}

// replayAnswerResult reads the answer of bgp-rib to one bound replay. A result
// this command does not define is a failure, never an outcome it repeats.
func replayAnswerResult(raw plugin.RawJSON) resetPeerResult {
	var data struct {
		Result string `json:"result"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return resetPeerResult{resetResultFailed, err.Error()}
	}
	switch data.Result {
	case resetResultApplied, resetResultQueued, resetResultSkipped, resetResultFailed, resetResultPostponed:
		return resetPeerResult{data.Result, data.Reason}
	default:
		return resetPeerResult{resetResultFailed, "The RIB returned an unknown replay result."}
	}
}

func (result resetPeerResult) row(peer *plugin.PeerInfo, direction resetDirection) plugin.Map {
	return plugin.Map{
		fieldPeer: peer.Address.String(), fieldName: peer.Name, fieldGroup: peer.GroupName,
		resetFieldOwner: peer.PeerOwner, resetFieldSession: peer.DestinationSession,
		fieldAction: direction.action(), resetFieldResult: result.result, resetFieldReason: result.reason,
	}
}

func (direction resetDirection) action() string {
	switch direction {
	case resetHard:
		return "administrative-reset"
	case resetIn:
		return "route-refresh-request"
	case resetOut:
		return "adj-rib-out-replay"
	default:
		panic("BUG: BGP reset direction is not declared")
	}
}

func refuseDirectReplay(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return resetRefusal("Cannot replay to a raw BGP destination token",
		"Capturing that token requires selecting the session through the operator reset command.",
		zeInstanceCommand("request bgp reset peer-group soft out", effectiveInstance(ctx))+" <group> <afi> <safi>")
}

func resetRefusal(problem, why, fix string) (*plugin.Response, error) {
	fault := opererr.New(problem, why, fix)
	return plugin.OperatorErrorResponse(fault), fault
}
