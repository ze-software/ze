// Design: docs/architecture/api/process-protocol.md -- BGP event types

// Package events defines event constants for the BGP component.
// This is a leaf package with no dependencies, safe to import from anywhere.
package events

import "net/netip"

// Namespace is the event namespace for the BGP component.
const Namespace = "bgp"

// BGP event types.
// enumeration: exempt (this block declares the BGP event names; show bgp decode's type leaf lists the four message formats that command decodes).
const (
	EventUpdate             = "update"
	EventUpdateFiltered     = "update-filtered"       // RFC 7947 Section 2.1: route-server client UPDATE denied on ingress, retained in Adj-RIB-In
	EventUpdatePrePolicyOut = "update-pre-policy-out" // RFC 8671 Section 5.2: pre-policy Adj-RIB-Out candidate UPDATE before outbound policy
	EventOpen               = "open"
	EventNotification       = "notification"
	EventKeepalive          = "keepalive"
	EventRefresh            = "refresh"
	EventState              = "state"
	EventNegotiated         = "negotiated"
	EventEOR                = "eor"
	EventCongested          = "congested"
	EventResumed            = "resumed"
	EventRPKI               = "rpki"
	EventListenerReady      = "listener-ready"      // BGP reactor: TCP listener bound and accepting
	EventUpdateNotification = "update-notification" // Lightweight observability notification for UPDATE arrivals
	EventConnected          = "connected"           // BGP reactor: a peer's TCP connection is established, before any OPEN
	EventFSM                = "fsm"                 // BGP reactor: a peer's FSM moved from one RFC 4271 state to another
	EventSignal             = "signal"              // BGP reactor: the daemon took an operating-system signal, told per peer
	// EventFilterDefinitionChanged is emitted by a filter plugin, in-tree or
	// third-party, after it installed, restored, or committed a definition of
	// an export filter it serves, with a FilterDefinitionChanged payload. On
	// apply and rollback phases the reactor raises the export generation and
	// watermark of matching peers without scheduling re-advertisement; on the
	// commit phase (or empty phase for third-party plugins) it reconciles
	// matching established peers. It is tagless: no direction and no peer.
	EventFilterDefinitionChanged = "filter-definition-changed"
	// EventPeerReadinessChanged is emitted by a filter plugin that declared
	// rpc.FilterDecl.PeersWait, with a PeerReadinessChanged payload, once it has
	// the data a waiting peer lacked. The reactor then asks about each named peer
	// again. A plugin that loses such data owes no notice, because the reactor asks
	// once more before a session is Established. It is tagless: the payload names
	// the peers.
	EventPeerReadinessChanged = "peer-readiness-changed"
	// EventDeferralBound is emitted by the BGP reactor, with a DeferralBound
	// payload, once for each start of BGP: after every plugin declared itself and
	// before the first peer starts. It is tagless: the payload names the network
	// instances.
	EventDeferralBound = "deferral-bound"
	// EventLocalAddresses is emitted by the BGP reactor, with a LocalAddresses
	// payload, before the first peer starts, each time an address of this router
	// arrives or leaves, at the end of each accepted reload, and when a plugin process
	// was replaced. A row holds every address of its instance, and an instance with no
	// row keeps its last one. It is tagless: the payload names the network instances.
	EventLocalAddresses = "local-addresses"
)

// FilterDefinitionPhase values identify which config-transaction phase emitted
// EventFilterDefinitionChanged. An empty phase (omitted on the wire) is
// accepted from third-party external filter plugins emitting bare
// {"refs":[...]} notices and triggers both watermark advancement and export
// reconciliation.
const (
	FilterDefinitionPhaseApply    = "apply"
	FilterDefinitionPhaseRollback = "rollback"
	FilterDefinitionPhaseCommit   = "commit"
)

// FilterDefinitionChanged is the JSON payload of EventFilterDefinitionChanged:
// {"refs":["<plugin>:<filter>", ...], "phase":"apply|rollback|commit",
// "peers":[...], "groups":[...]}, each ref an export filter whose definition
// changed. A ref naming no member any peer runs changes nothing.
//
// Phase separates synchronous watermark-only notices ("apply" and "rollback")
// from post-commit export reconciliation triggers ("commit"). When Peers or
// Groups is non-empty, commit-phase reconciliation narrows to peers matching
// one of those peer identifiers (remote IP address or peer name) or group
// names; when both are empty, every peer running a named ref matches.
type FilterDefinitionChanged struct {
	Refs   []string `json:"refs"`
	Phase  string   `json:"phase,omitempty"`
	Peers  []string `json:"peers,omitempty"`
	Groups []string `json:"groups,omitempty"`
}

// PeerReadinessChanged is the JSON payload of EventPeerReadinessChanged:
// {"peers":["<name>", ...]}, each a peer name as the peer-ready question gave
// it (rpc.PeerReadyInput.Peer), or a peer address. It says ask again, never
// that the peer may start. A name no peer has changes nothing.
type PeerReadinessChanged struct {
	Peers []string `json:"peers"`
}

// DeferralBoundSecondsMax is the end of the range of `bgp update-delay
// max-delay`, so no bound is longer.
const DeferralBoundSecondsMax = 3600

// DeferralBound is the JSON payload of EventDeferralBound: how long each network
// instance defers its route selection at this start of BGP at most (RFC 4724
// Section 4.1). It holds one row for every network instance of the
// configuration, one with no bgp block and one that defers nothing included,
// because a reader needs every bound to know which instance waits for which.
type DeferralBound struct {
	Instances []InstanceDeferralBound `json:"instances"`
}

// EventNetworkInstance implements events.InstancePayload. The event is about
// every network instance, so an endpoint pinned to one does not receive it.
func (DeferralBound) EventNetworkInstance() (instance string, confined bool) { return "", false }

// InstanceDeferralBound is the bound of one network instance. Seconds is zero
// for an instance that defers nothing. Default says that the operator wrote no
// max-delay there, and that the bound is the one of a restarting start.
type InstanceDeferralBound struct {
	NetworkInstance string `json:"network-instance,omitempty"` // empty = default network instance
	Seconds         uint16 `json:"seconds"`
	Default         bool   `json:"default,omitempty"`
}

// LocalAddresses is the JSON payload of EventLocalAddresses: the addresses this
// router holds on its interfaces, one row for every network instance that runs
// BGP. An event with no row for an instance says nothing of it, so what was last said
// of that instance stays true.
type LocalAddresses struct {
	Instances []InstanceLocalAddresses `json:"instances"`
}

// EventNetworkInstance implements events.InstancePayload. The event is about
// every network instance, so an endpoint pinned to one does not receive it.
func (LocalAddresses) EventNetworkInstance() (instance string, confined bool) { return "", false }

// InstanceLocalAddresses is the interface addresses of one network instance, each
// one once. A link-local address is left out: another router can hold the same one
// on another link, so the bare address does not say whose it is.
type InstanceLocalAddresses struct {
	NetworkInstance string       `json:"network-instance,omitempty"` // empty = default network instance
	Addresses       []netip.Addr `json:"addresses"`
}

// Built-in BGP send message kinds. Under the unified bus message registry
// (A-5), update and refresh are single bidirectional messages in the "bgp"
// namespace carrying tag direction [ received | sent ], while raw and
// enhanced-refresh are registered directly in "bgp".
//
// SendRaw names a whole BGP message the caller chose, an OPEN or a NOTIFICATION
// included, written to the peer's socket with nothing built around it. It is the
// widest permission in the list, so it is granted on its own line and never
// implied by another type.
const (
	SendUpdate          = "update"
	SendRefresh         = "refresh"
	SendRaw             = "raw"
	SendEnhancedRefresh = "enhanced-refresh"
)

// BaseSendTypes returns the built-in send types. The config parser and the
// YANG validator both read this list, so a type added here reaches both.
func BaseSendTypes() []string {
	return []string{SendUpdate, SendRefresh, SendRaw}
}
