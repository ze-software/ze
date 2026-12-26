// Design: docs/architecture/api/process-protocol.md -- Peer readiness
// Overview: event_dispatcher.go -- EventDispatcher, the reactor's way to the plugins
// Related: validate.go -- OPEN validation, the other question that can keep a session down

package server

import (
	"context"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// PeerFilter is one active external member of a peer's import chain, split
// from its `<plugin>:<filter>` reference.
type PeerFilter struct {
	Plugin string
	Filter string
}

// PeerReadyQuestion is what PeerReady asks about one peer.
type PeerReadyQuestion struct {
	NetworkInstance string     // the peer's network instance, empty for default
	Peer            string     // the peer's name
	Group           string     // its enclosing group, empty for a peer that stands alone
	Address         netip.Addr // the peer's address
	RemoteAS        uint32     // zero while the peer's AS number is not known (rpc.PeerReadyInput)
	// Filters are the external members of the import chain, in chain order.
	// PeerReady picks out those that hold their peers back.
	Filters []PeerFilter
}

// PeerReadiness is the answer for the whole chain. Answer is never
// PeerReadyUnspecified. Plugin, Reason and Fix are set when Answer is
// PeerReadyWait: a member that holds the peer back, why, and the command to
// run. Reason and Fix are one line each.
type PeerReadiness struct {
	Answer rpc.PeerReadyAnswer
	Plugin string
	Reason string
	Fix    string
}

// hold makes the peer wait. The first hold is the one reported.
func (v *PeerReadiness) hold(plugin, reason, fix string) {
	if v.Answer == rpc.PeerReadyWait {
		return
	}
	*v = PeerReadiness{Answer: rpc.PeerReadyWait, Plugin: plugin, Reason: reason, Fix: fix}
}

// waitingPlugin is one plugin to ask, with its filters that declared the wait.
type waitingPlugin struct {
	name    string
	filters []string
}

// PeerReady asks every plugin that holds the peer back whether it may start.
// The peer waits when one of them says so or gives no answer; otherwise it
// needs its AS number when one of them does; otherwise it may start. A chain
// with no waiting filter is ready, and no plugin is asked.
//
// Each plugin is asked even after one said wait, because the question is also
// how a plugin learns which data the peer needs. They are asked in turn, so the
// call blocks for up to rpc.PeerReadyTimeout for each plugin. The caller MUST
// NOT hold a lock, and ends the call early by ending ctx, which reads as wait.
func (d *EventDispatcher) PeerReady(ctx context.Context, question *PeerReadyQuestion) PeerReadiness {
	verdict := PeerReadiness{Answer: rpc.PeerReadyStart}

	var waiting []waitingPlugin
	for _, member := range question.Filters {
		peersWait, declared := d.server.FilterPeersWait(member.Plugin, member.Filter)
		if !declared {
			verdict.holdUndeclared(member)
			continue
		}
		if !peersWait {
			continue
		}
		at := slices.IndexFunc(waiting, func(w waitingPlugin) bool { return w.name == member.Plugin })
		if at < 0 {
			at = len(waiting)
			waiting = append(waiting, waitingPlugin{name: member.Plugin})
		}
		waiting[at].filters = append(waiting[at].filters, member.Filter)
	}

	for _, w := range waiting {
		out, failure := d.server.CallPeerReady(ctx, w.name, &rpc.PeerReadyInput{
			NetworkInstance: question.NetworkInstance,
			Peer:            question.Peer,
			Group:           question.Group,
			Address:         question.Address.String(),
			RemoteAS:        question.RemoteAS,
			Filters:         w.filters,
		})
		if failure != nil {
			verdict.hold(w.name, failure.Problem(), failure.Fix())
			continue
		}
		switch out.Answer {
		case rpc.PeerReadyStart:
		case rpc.PeerReadyNeedsAS:
			if verdict.Answer == rpc.PeerReadyStart {
				verdict.Answer = rpc.PeerReadyNeedsAS
			}
		case rpc.PeerReadyWait:
			verdict.hold(w.name, out.Reason, out.Fix)
		case rpc.PeerReadyUnspecified:
			panic("BUG: CallPeerReady returned no answer and no failure")
		default:
			panic("BUG: CallPeerReady returned an answer PeerReadyOutput.Check refuses")
		}
	}
	return verdict
}

// PluginPeersWait answers whether any filter of plugin holds its peers back, for
// a chain whose filter names are known only with the peer's AS number, and
// whether plugin declared any filter. The caller MUST treat the peer as waiting
// when it declared none (HoldForUndeclaredPlugin). It asks no plugin.
func (d *EventDispatcher) PluginPeersWait(plugin string) (peersWait, declared bool) {
	return d.server.PluginPeersWait(plugin)
}

// FilterPeersWait answers whether filter of plugin holds its peers back, and
// whether anything declared the filter. The caller MUST treat the peer as
// waiting when nothing did (Server.FilterPeersWait). It asks no plugin.
func (d *EventDispatcher) FilterPeersWait(plugin, filter string) (peersWait, declared bool) {
	return d.server.FilterPeersWait(plugin, filter)
}

// holdUndeclared makes the peer wait for a member no plugin declared: nothing
// says the peer need not.
func (v *PeerReadiness) holdUndeclared(member PeerFilter) {
	var reason textbuf.Buffer
	reason.Str("filter plugin ").Str(member.Plugin).Str(" has not declared the filter ").Str(member.Filter).
		Str(", so Ze cannot tell whether this peer may start")
	v.hold(member.Plugin, reason.String(), restartPluginFix(member.Plugin))
}

// HoldForUndeclaredPlugin is the answer for a peer whose import chain names
// plugin when plugin declared no filter at all: nothing says the peer need not
// wait. The chain cannot name its filter yet, so the reason names the plugin.
func HoldForUndeclaredPlugin(plugin string) PeerReadiness {
	var reason textbuf.Buffer
	reason.Str("filter plugin ").Str(plugin).
		Str(" has declared no filter, so Ze cannot tell whether this peer may start")
	return PeerReadiness{
		Answer: rpc.PeerReadyWait, Plugin: plugin, Reason: reason.String(), Fix: restartPluginFix(plugin),
	}
}

// restartPluginFix is the command that starts plugin again, so that it declares
// its filters.
func restartPluginFix(plugin string) string {
	var fix textbuf.Buffer
	return fix.Str("ze request plugin restart ").Str(plugin).String()
}
