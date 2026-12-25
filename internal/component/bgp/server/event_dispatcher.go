// Design: docs/architecture/bgp/README.md — BGP event dispatch to plugins
// Detail: events.go — event delivery functions (onMessageReceived, onPeerStateChange, etc.)
// Detail: validate.go — OPEN validation via plugins (broadcastStampedValidateOpen)
// Detail: peer_ready.go — whether a peer whose filters hold it back may start (PeerReady)
// Detail: codec.go — codec RPC handlers (CodecRPCHandlers)

package server

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

// EventDispatcher bridges the reactor to plugin event delivery.
// It holds a *pluginserver.Server for access to subscriptions, context, and processes,
// and a shared JSONEncoder for format encoding.
//
// EventDispatcher satisfies reactor.MessageReceiver implicitly (OnMessageReceived,
// OnMessageBatchReceived, OnMessageSent). The reactor sets it as the message
// receiver instead of using *pluginserver.Server directly, providing type-safe
// BGP event dispatch without any-typed indirection.
type EventDispatcher struct {
	server   *pluginserver.Server
	encoder  *format.JSONEncoder
	eventBus ze.EventBus // EventBus for cross-component notifications (nil until SetEventBus)
}

// NewEventDispatcher creates a new EventDispatcher for the given plugin server.
// The JSONEncoder is created once and reused for all event formatting.
func NewEventDispatcher(server *pluginserver.Server) *EventDispatcher {
	return &EventDispatcher{
		server:  server,
		encoder: format.NewJSONEncoder("0.0.1"),
	}
}

// SetEventBus sets the EventBus for cross-component notifications.
// When set, the EventDispatcher emits (bgp, eor) events on the stream
// system when End-of-RIB markers are detected during UPDATE delivery.
func (d *EventDispatcher) SetEventBus(eb ze.EventBus) {
	d.eventBus = eb
	eorEventBus = eb // Package-level for onEORReceived access
}

// OnMessageReceived handles raw BGP messages from peers.
// Returns the count of cache-consumer plugins that successfully received the event.
func (d *EventDispatcher) OnMessageReceived(peer *plugin.PeerInfo, msg bgptypes.RawMessage) int {
	if d.server.ProcessManager() == nil || d.server.Subscriptions() == nil {
		return 0
	}
	return onMessageReceived(d.server, d.encoder, peer, msg)
}

// OnMessageBatchReceived handles a batch of received BGP messages from the same peer.
// Returns per-message cache-consumer counts for Activate calls.
func (d *EventDispatcher) OnMessageBatchReceived(peer *plugin.PeerInfo, msgs []bgptypes.RawMessage) []int {
	if d.server.ProcessManager() == nil || d.server.Subscriptions() == nil {
		return make([]int, len(msgs))
	}
	return onMessageBatchReceived(d.server, d.encoder, peer, msgs)
}

// OnMessageSent handles BGP messages sent to peers.
func (d *EventDispatcher) OnMessageSent(peer *plugin.PeerInfo, msg bgptypes.RawMessage) {
	if d.server.ProcessManager() == nil || d.server.Subscriptions() == nil {
		return
	}
	onMessageSent(d.server, d.encoder, peer, msg)
}

// OnPeerStateChange handles peer state transitions.
// Called by apiStateObserver when peers are established or closed.
// reason is the close reason (e.g., "tcp-failure", "notification") — empty for "up".
func (d *EventDispatcher) OnPeerStateChange(peer *plugin.PeerInfo, state rpc.SessionState, reason string) {
	if d.server.ProcessManager() == nil || d.server.Subscriptions() == nil {
		return
	}
	onPeerStateChange(d.server, peer, state, reason)
}

// CapturePeerStateChange retains the actual process identities and role
// permissions for a terminal state delivery. The caller MUST hold the reactor's
// peer-removal lock while capturing, then MUST invoke the returned delivery
// exactly once after Cease and outside every reactor lock. A nil delivery means
// this dispatcher has no process manager or subscriptions.
//
// The copied peer and recipient slices allocate only on the cold removal path,
// not on UPDATE delivery. No process name or grant is looked up when it runs.
//
// Because the caller holds the reactor's lock, the capture takes only leaf
// locks (the subscription manager's and the claims') and reads the atomic
// DeliveryGraph, never the process manager's lock: ProcessManager.Restart
// holds that one across the join of a process whose handler may be waiting on
// the reactor's lock.
func (d *EventDispatcher) CapturePeerStateChange(peer *plugin.PeerInfo, state rpc.SessionState, reason string) func() {
	if d.server.ProcessManager() == nil {
		return nil
	}
	if d.server.Subscriptions() == nil {
		return nil
	}
	removed := *peer
	procs, unheldRoles := peerStateRecipients(d.server, &removed, state, reason)
	return func() {
		onPeerStateChangeTo(d.server, &removed, state, reason, procs, unheldRoles)
	}
}

// OnPeerConnected delivers the `connected` event: the peer's TCP connection is
// established, before any OPEN. Called from the FSM transition that the
// connection's success drives (RFC 4271 Section 8.1.4, Events 16 and 17).
func (d *EventDispatcher) OnPeerConnected(peer *plugin.PeerInfo) {
	if d.server.ProcessManager() == nil || d.server.Subscriptions() == nil {
		return
	}
	onPeerConnected(d.server, peer)
}

// OnPeerFSMChange delivers the `fsm` event for one FSM state change. Called
// from the peer's FSM callback (fsm.FSM.SetCallback), once per transition.
func (d *EventDispatcher) OnPeerFSMChange(peer *plugin.PeerInfo, from, to fsm.State) {
	if d.server.ProcessManager() == nil || d.server.Subscriptions() == nil {
		return
	}
	onPeerFSMChange(d.server, peer, from, to)
}

// OnPeerSignal delivers the `signal` event: the daemon took the
// operating-system signal number (named name, "SIGHUP"). The reactor calls it
// once per configured peer for each signal the hub publishes.
func (d *EventDispatcher) OnPeerSignal(peer *plugin.PeerInfo, number int, name string) {
	if d.server.ProcessManager() == nil || d.server.Subscriptions() == nil {
		return
	}
	onPeerSignal(d.server, peer, number, name)
}

// OnPeerUnbound tells the named processes that a live peer stopped feeding
// them, with a state event carrying state and reason. The reactor calls it after
// a reload removed a receive-only binding from the peer, or before it re-binds
// one whose grant changed (Peer.applyHotSwappableSettings), so every other
// consumer of the peer hears nothing.
func (d *EventDispatcher) OnPeerUnbound(peer *plugin.PeerInfo, state rpc.SessionState, reason string, processes []string) {
	if d.server.ProcessManager() == nil || d.server.Subscriptions() == nil {
		return
	}
	onPeerUnbound(d.server, peer, state, reason, processes)
}

// OnPeerBound tells the named processes that a live peer, already up, now
// feeds them: a state up with reason rpc.ReasonAttached to stateProcesses, then
// the negotiated event to negotiatedProcesses when neg is not nil. neg is
// format.DecodedNegotiated (typed as any from the reactor). The reactor calls it
// after a reload attached the processes and BEFORE it publishes their delivery
// edges, and the call returns once every process acknowledged, so no message of
// the session reaches a process ahead of its up (onPeerBound).
func (d *EventDispatcher) OnPeerBound(peer *plugin.PeerInfo, neg any, stateProcesses, negotiatedProcesses []string) {
	if d.server.ProcessManager() == nil {
		return
	}
	if d.server.Subscriptions() == nil {
		return
	}
	onPeerBound(d.server, d.encoder, peer, neg, stateProcesses, negotiatedProcesses)
}

// OnPeerNegotiated handles capability negotiation completion.
// neg is format.DecodedNegotiated (typed as any from reactor).
func (d *EventDispatcher) OnPeerNegotiated(peer *plugin.PeerInfo, neg any) {
	if d.server.ProcessManager() == nil || d.server.Subscriptions() == nil {
		return
	}
	onPeerNegotiated(d.server, d.encoder, peer, neg)
}

// OnPeerCongestionChange handles forward-path congestion state transitions.
// eventType is "congested" or "resumed". Called from reactor congestion callbacks.
// Delivery is parallel via long-lived per-process goroutines.
func (d *EventDispatcher) OnPeerCongestionChange(peer *plugin.PeerInfo, eventType string) {
	if d.server.ProcessManager() == nil || d.server.Subscriptions() == nil {
		return
	}
	onPeerCongestionChange(d.server, peer, eventType)
}

// BroadcastValidateOpen validates OPEN messages via all plugins that declared WantsValidateOpen.
// local and remote are *message.Open (typed as any from reactor).
// group is the peer's enclosing group, empty for a peer that stands alone.
// generation orders the OPEN against the peer's state events
// (rpc.ValidateOpenInput.Generation).
// provisional checks an unselected connection without changing learned peer
// state. The selected callback repeats that exact pair with false.
// policyPlugins names the plugins holding OPEN-validation policy for this peer alone,
// each of which owes an answer (Peer.openPolicyPlugins, bgp/reactor/peer.go).
// Returns nil if all accept, an OpenValidationError on first rejection, or an
// OpenValidationUnavailableError when a plugin holding policy did not answer.
func (d *EventDispatcher) BroadcastValidateOpen(peerAddr, group string, generation uint64, provisional bool, policyPlugins []string, local, remote any) error {
	localOpen, ok := local.(*message.Open)
	if !ok {
		return fmt.Errorf("BroadcastValidateOpen: local not *message.Open: %T", local)
	}
	remoteOpen, ok := remote.(*message.Open)
	if !ok {
		return fmt.Errorf("BroadcastValidateOpen: remote not *message.Open: %T", remote)
	}
	return broadcastStampedValidateOpen(d.server, peerAddr, group, generation, provisional, policyPlugins, localOpen, remoteOpen)
}
