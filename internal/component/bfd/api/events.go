// Design: standards/rfc/short/rfc5882.md -- BFD client contract
// Related: service.go -- consumer-facing Service interface
//
// Public types exposed to BFD clients (BGP, OSPF, static routes, ...).
//
// This package is intentionally minimal. It carries no implementation; the
// engine package provides the runtime that satisfies Service. Keeping the
// surface in its own package lets future external plugins depend on it
// without pulling in the express-loop machinery.
package api

import (
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/packet"
)

// State and Diag are re-exported from bfd/packet so that consumers
// (bgp/reactor, static, CLI) depend only on bfd/api, not the wire codec.
type (
	State = packet.State
	Diag  = packet.Diag
)

const (
	StateAdminDown = packet.StateAdminDown
	StateDown      = packet.StateDown
	StateInit      = packet.StateInit
	StateUp        = packet.StateUp
)

const (
	DiagNone                  = packet.DiagNone
	DiagControlDetectExpired  = packet.DiagControlDetectExpired
	DiagEchoFailed            = packet.DiagEchoFailed
	DiagNeighborSignaledDown  = packet.DiagNeighborSignaledDown
	DiagForwardingPlaneReset  = packet.DiagForwardingPlaneReset
	DiagPathDown              = packet.DiagPathDown
	DiagConcatPathDown        = packet.DiagConcatPathDown
	DiagAdminDown             = packet.DiagAdminDown
	DiagReverseConcatPathDown = packet.DiagReverseConcatPathDown
)

// HopMode is the path category for a BFD session.
type HopMode uint8

const (
	// SingleHop is RFC 5881 single-hop BFD on UDP 3784. The session is
	// bound to an outgoing interface and enforces TTL=255 (GTSM).
	SingleHop HopMode = iota
	// MultiHop is RFC 5883 multi-hop BFD on UDP 4784. The session is keyed
	// on the peer, plus the local address when a client pins one, and
	// enforces a configurable minimum TTL.
	MultiHop
)

// String returns the canonical name for the hop mode.
func (h HopMode) String() string {
	if h == SingleHop {
		return "single-hop"
	}
	if h == MultiHop {
		return "multi-hop"
	}
	return "invalid"
}

// SessionRequest describes a session a client wants the engine to maintain.
//
// Two requests with the same Key tuple coalesce into one session via
// refcounting (see RFC 5882 Section 4.4), and so does a request that left a
// Key field unset with the one session it cannot be told apart from
// (engine.Loop.EnsureSession). The session runs the timers of the client whose
// request gives the shortest Detection Time, chosen again whenever a client
// joins or leaves. A request whose Auth differs from the live session's is
// refused with engine.ErrAuthMismatch, because one session carries one
// authentication configuration.
type SessionRequest struct {
	// Peer is the remote address. For single-hop sessions this is the
	// peer's address on the directly-connected link; for multi-hop it
	// is any routable address that reaches the peer.
	Peer netip.Addr

	// Local is the local source address. Single-hop sessions usually
	// derive this from the interface; multi-hop sessions may leave it
	// zero to let the routing table choose.
	Local netip.Addr

	// LocalDerived is true when the client named no local address and
	// Canonical chose Local from the link table. A client MUST leave it false:
	// Canonical alone sets it. The session sends from a derived address while
	// no client that shares it pins another, but the address is not the
	// client's statement, so it never tells two sessions apart (NamedKey).
	LocalDerived bool

	// Interface is the logical egress interface name supplied by a client
	// (single-hop only). The BFD service binds it to a kernel device before
	// constructing the engine's key. Empty for multi-hop sessions.
	Interface string

	// VRF identifies the routing/VRF instance. Empty means default VRF.
	VRF string

	// Mode selects single-hop or multi-hop semantics.
	Mode HopMode

	// DesiredMinTxInterval is the rate the local end wants to transmit
	// at, in microseconds. Zero means "use the engine default."
	DesiredMinTxInterval uint32

	// RequiredMinRxInterval is the rate the local end can receive at,
	// in microseconds. Zero means "use the engine default."
	RequiredMinRxInterval uint32

	// DetectMult is the local detection multiplier. Zero means default 3.
	DetectMult uint8

	// MinTTL is the minimum acceptable TTL on receive (multi-hop only).
	// Zero defaults to 254 (one hop allowed beyond the peer's first hop).
	MinTTL uint8

	// Passive flips the role from Active to Passive (RFC 5883 Section 4.3
	// unidirectional links). Most clients leave this false.
	Passive bool

	// Profile is the optional name of the YANG profile this request was
	// derived from. The BFD plugin's EnsureSession resolves it, overwriting
	// the timers, Passive, Auth and the echo interval with the profile's,
	// and refuses a name its config does not define. The engine exposes it
	// through Snapshot so operators see which profile a session inherits.
	Profile string

	// Auth is the RFC 5880 Section 6.7 authentication configuration
	// inherited from the profile. Nil means the session runs
	// unauthenticated. The engine passes this through to
	// session.Machine.SetAuth before any packets flow.
	Auth *AuthSettings

	// PersistDir is a vestigial back-compat opt-in flag. Its value no
	// longer names a directory: Meticulous Keyed sequence numbers now
	// persist to the shared zefs store (internal/core/statestore) under
	// zefs.KeyBFDAuthSeq. A non-empty value still enables persistence for
	// the session; empty means Meticulous variants work at runtime but a
	// process restart loses the sequence floor until the peer's replay
	// window slides. The persist-dir YANG leaf is flagged for later
	// deprecation.
	PersistDir string

	// DesiredMinEchoTxInterval requests RFC 5880 Section 6.4 Echo
	// mode at this rate (microseconds). Zero means echo is
	// disabled. Only valid on single-hop sessions; the bfd plugin
	// refuses echo on multi-hop sessions, configured or client-named,
	// because RFC 5883 Section 3 prohibits multi-hop echo.
	DesiredMinEchoTxInterval uint32
}

// AuthSettings is the subset of auth.Settings exported through the
// public api package. Duplicated here so the api package stays a
// leaf (no import of internal/component/bfd/auth from clients).
type AuthSettings struct {
	Type       uint8
	KeyID      uint8
	Secret     []byte //nolint:gosec // BFD auth key; AuthSettings is never serialized
	Meticulous bool
}

// Key is the tuple that uniquely identifies a session within an engine.
//
// The key intentionally excludes timer parameters: two clients with
// different timers but the same path share one session per RFC 5882.
// Interface is the bound kernel device name, matching transport ingress.
type Key struct {
	Peer      netip.Addr
	Local     netip.Addr
	Interface string
	VRF       string
	Mode      HopMode
}

// Key derives the session key from a request.
// DefaultVRF is the name a session takes when the client names no VRF. It is
// part of the session's identity, so the empty string and "default" MUST
// resolve to one key: Canonical performs that reduction for every client.
const DefaultVRF = "default"

func (r SessionRequest) Key() Key {
	return Key{
		Peer:      r.Peer,
		Local:     r.Local,
		Interface: r.Interface,
		VRF:       r.VRF,
		Mode:      r.Mode,
	}
}

// StateChange is the event a subscriber receives when a session crosses a
// state boundary. Subscribers receive the change after the engine has
// updated its own bookkeeping; the State field is the new state.
//
// One event crosses none. When the neighbor goes to AdminDown while the session
// is already Down, the engine sends that Down again with RemoteAdminDown set and
// the When of the entry into Down. A client that keeps its adjacency back
// because of the Down would otherwise never learn that RFC 5882 Section 4.1 now
// asks it to allow the adjacency.
type StateChange struct {
	Key   Key
	State packet.State
	Diag  packet.Diag
	When  time.Time

	// Initial marks the SNAPSHOT a subscriber receives as the first value on
	// its channel: the state the session already held when Subscribe was
	// called, rather than a transition into it. When is the moment the session
	// entered that state, which may be long before the subscription.
	//
	// Every subscriber MUST branch on it, because a snapshot and a transition
	// mean different things to a client. A session that is merely STARTING sits
	// in Down (RFC 5880 Section 6.8.1), and RFC 5882 Section 4.2 asks a client
	// to react to a path that FAILED, not to one that has not come up yet:
	// draft-ietf-idr-bgp-bfd-strict-mode Section 8.3.2 says the same in the BGP
	// FSM's own words, "A BFD session can transition to Down from the Init
	// state, indicating the session has failed to come Up ... as part of
	// starting the BFD state machine". A client that tore its adjacency down on
	// a snapshot would drop every session it opened.
	//
	// It exists because the alternative loses information no caller can
	// recover: without the flag, a client cannot tell a fresh session's Down
	// from a real failure, and with no snapshot at all a client that subscribes
	// to an ALREADY-Up session waits for a transition that never comes.
	//
	// False is the permissive default, so nothing in the type stops a new
	// subscriber forgetting it. An IsTransition accessor was tried and removed:
	// every call site read `!IsTransition()`, which is the same shape as
	// reading the field, so it transformed nothing and cost a second spelling
	// (ai/rules/simplicity.md). What guards this is the contract on
	// SessionHandle.Subscribe and the review that reads a new subscriber
	// against it.
	Initial bool

	// RemoteAdminDown reports that the NEIGHBOR's own session state was
	// AdminDown when this change was published. It is the one thing State
	// cannot say, and without it StateDown answers two opposite questions with
	// one value: the forwarding path failed, and the neighbor administratively
	// disabled its BFD session.
	//
	// RFC 5880 Section 6.8.6 folds the neighbor's AdminDown into the local
	// Down state by design: "If received state is AdminDown / If
	// bfd.SessionState is not Down / Set bfd.LocalDiag to 3 (Neighbor signaled
	// session down) / Set bfd.SessionState to Down". Diag separates nothing
	// either, because a neighbor signaling plain Down to an Up session sets
	// that SAME diagnostic one branch later.
	//
	// RFC 5882 Section 4.2 then gives the two cases opposite answers: "If a
	// BFD session transitions from Up state to AdminDown, or the session
	// transitions from Up to Down because the remote system is indicating that
	// the session is in state AdminDown, clients SHOULD NOT take any control
	// protocol action." Its first arm is readable from State alone; its second
	// arm is this field. For every other Up to Down transition Section 4.2.1
	// asks for the opposite: "action SHOULD be taken in the control protocol
	// to signal the lack of connectivity for the path over which BFD is
	// running."
	//
	// False is the safe default, and deliberately so: a client that never
	// reads the field acts on the path failure, which is what every client did
	// before the field existed. packet.State could not be used here without
	// inverting that, because packet.StateAdminDown is 0: an unset field would
	// claim the neighbor had disabled its session and would suppress a real
	// failure (ai/rules/principles.md).
	RemoteAdminDown bool

	// Previous is the state the session left. It comes from the engine's own
	// record, so it is right even when the event that announced that state was
	// discarded (engine.publishLocked). A client MUST NOT work it out from the
	// last event it read, for the same reason. The zero value means unknown, and
	// PathFailed then answers as for a session that was Up.
	Previous PreviousState

	// MissedPathFailure reports that the engine discarded an earlier change that
	// was a path failure, because this subscriber was behind
	// (engine.publishLocked). State is still the newest state, so a client acts
	// on the failure first and on State second.
	MissedPathFailure bool
}

// PreviousState is the state a session held before a change. The zero value is
// "unknown" and not AdminDown, which is 0 on the wire.
type PreviousState struct {
	state State
	known bool
}

// PreviousStateOf returns the PreviousState of a session that was in state.
func PreviousStateOf(state State) PreviousState {
	// refuse-by-default: guards StateChange.PathFailed -- the caller names the state, so it is known; the zero value stays unknown
	return PreviousState{state: state, known: true}
}

// Entered reports whether the session is known to have changed state with this
// event. It is false for a snapshot, and for a Down that is sent again because
// the neighbor went to AdminDown.
func (c StateChange) Entered() bool {
	if !c.Previous.known {
		return false
	}
	return c.Previous.state != c.State
}

// PathFailed reports whether this change says that a working path was lost,
// which is what a client with an adjacency acts on. BGP and OSPF ask it. The
// static-route tracker does not: it uses a next hop only while State is Up.
//
// A change in any state answers true when it stands for a failure that was
// discarded (MissedPathFailure).
//
// RFC 5882 Section 4.2.1: "Therefore, when a BFD session transitions from Up to
// Down, action SHOULD be taken in the control protocol to signal the lack of
// connectivity for the path over which BFD is running."
//
// RFC 5882 Section 3.3: "The BFD state machine transitions that occur in the
// process of bringing up a BFD session in such situations SHOULD NOT cause a
// connectivity failure notification to the clients." So a move to Down from
// Init (the handshake did not complete) or from AdminDown (BFD was switched on
// again) is no failure.
//
// RFC 5882 Section 4.2 excludes the Down that the neighbor's AdminDown caused
// (RemoteAdminDown).
//
// A Down whose previous state is unknown counts as a failure: missing a real
// one is the worse error.
func (c StateChange) PathFailed() bool {
	if c.MissedPathFailure {
		return true
	}
	if c.State != StateDown {
		return false
	}
	if c.Initial {
		return false
	}
	if c.RemoteAdminDown {
		return false
	}
	if !c.Previous.known {
		return true
	}
	return c.Previous.state == StateUp
}
