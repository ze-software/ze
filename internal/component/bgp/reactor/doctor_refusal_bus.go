// Design: docs/architecture/api/architecture.md -- a bus send requires both participant grants.
package reactor

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
)

const bgpUpdateBusMessage = bgpevents.Namespace + ":" + bgpevents.EventUpdate

// updateGrantFix examines each side of the actual denied connection. Overriding
// inherited or registered destinations carries their other allowed paths forward.
func (p *Peer) updateGrantFix(settings *PeerSettings, process string) string {
	graph := p.reactor.DeliveryGraph()
	compiled := graph.Compiled()
	sender := compiled.Filter(plugin.EndpointPath(process))
	recipient := compiled.Filter(graph.ParticipantPathForAddrInInstance(settings.NetworkInstance, p.addrString))
	if sender == nil {
		return showSubsystemListCommand
	}
	if recipient == nil {
		return showSubsystemListCommand
	}
	send, receive := sender.SendRules[bgpUpdateBusMessage], recipient.ReceiveRules[bgpUpdateBusMessage]
	if send == nil {
		return showSubsystemListCommand
	}
	if receive == nil {
		return showSubsystemListCommand
	}
	var edits []string
	endpoint := "bus endpoint " + process
	peer := peerListenOwner(settings) + " bus"
	if !send.Allowed {
		written := send.AllowOrigin.Origin == busgraph.BusOriginWritten
		edits = append(edits, grantListEdits(send.AllowOrigin, endpoint, " send allow", bgpUpdateBusMessage, sender.AllowedSendMessages, written, written && sender.SendAllowNone)...)
	}
	if (sender.SendAllowNone && send.ToAll) || (!send.ToAll && !recoveryTargetCovered(send.ToPaths, recipient)) {
		written := send.ToOrigin.MessageTargets && send.ToOrigin.Origin == busgraph.BusOriginWritten
		edits = append(edits, grantListEdits(send.ToOrigin, endpoint, " send message "+bgpUpdateBusMessage+" to", recipient.Path, send.ToPaths, written, written && send.ToNone)...)
	}
	if !receive.Allowed {
		written := receive.AllowOrigin.Origin == busgraph.BusOriginWritten
		edits = append(edits, grantListEdits(receive.AllowOrigin, peer, " receive allow", bgpUpdateBusMessage, recipient.AllowedReceiveMessages, written, written && recipient.ReceiveAllowNone)...)
	}
	if (recipient.ReceiveAllowNone && receive.FromAll) || (!receive.FromAll && !recoveryTargetCovered(receive.FromPaths, sender)) {
		written := receive.FromOrigin.MessageTargets && receive.FromOrigin.Origin == busgraph.BusOriginWritten
		edits = append(edits, grantListEdits(receive.FromOrigin, peer, " receive message "+bgpUpdateBusMessage+" from", sender.Path, receive.FromPaths, written, written && receive.FromNone)...)
	}
	if len(edits) == 0 {
		return peerShowFixInInstance(settings.NetworkInstance, p.addrString)
	}
	return strings.Join(edits, "\n")
}

// A local participant and its central bus override may both write the same
// list. Widening just one then conflicts with the other at commit.
func grantListEdits(origin busgraph.BusRuleOrigin, fallback, suffix, grant string, existing []string, written, none bool) []string {
	hasWrittenSources := written && len(origin.Sources) != 0
	if !hasWrittenSources {
		path := recoveryRulePath(origin, fallback)
		return []string{rsRelayListEdit(path+suffix, grant, existing, written, none)}
	}
	var edits []string
	for _, source := range origin.Sources {
		own := busgraph.BusRuleOrigin{Origin: origin.Origin, Sources: []string{source}}
		path := recoveryRulePath(own, fallback)
		edit := rsRelayListEdit(path+suffix, grant, existing, true, none)
		if !slices.Contains(edits, edit) {
			edits = append(edits, edit)
		}
	}
	return edits
}
