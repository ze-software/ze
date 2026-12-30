// Design: docs/architecture/api/process-protocol.md -- BGP reactor types
//
// BGP-specific types and interfaces for the reactor lifecycle. These types
// are used by the BGP reactor, Coordinator, plugin server, and BGP command
// handlers. They live in the plugin package (not a BGP-specific package)
// because the Coordinator and plugin server need them without importing
// BGP packages.
//
// Other protocols (OSPF, IS-IS) would add their own types_<protocol>.go
// file in this package following the same pattern.

package plugin

import (
	"context"
	"net/netip"
	"time"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// PolicyInfo is the operational policy after inheritance and canonicalization,
// with the direction's effective final.
//
// Final is PolicyFinalAccept or PolicyFinalReject for a configured policy and for
// a known EBGP session with no policy, PolicyFinalUndetermined for an absent
// policy on a session whose type is not known yet (a dynamic peer before it
// establishes), and empty for an absent policy on a known IBGP session, which
// carries automatic filters only. FinalSource is empty for a configured final and
// PolicyFinalSourceRFC8212 for the reject that RFC 8212 Section 3 derives for an
// EBGP session with no explicit policy. A dry-run of an ordinary learned route
// on IBGP uses PolicyFinalSourceLearnedExport. Neither default reject is read
// as a final the operator configured.
type PolicyInfo struct {
	Filters     []string `json:"filters"`
	Final       string   `json:"final,omitempty"`
	FinalSource string   `json:"final-source,omitempty"`
}

// The values PolicyInfo.Final and PolicyInfo.FinalSource carry.
const (
	PolicyFinalAccept              = "accept"
	PolicyFinalReject              = "deny"
	PolicyFinalUndetermined        = "undetermined"
	PolicyFinalSourceRFC8212       = "rfc8212"
	PolicyFinalSourceLearnedExport = "learned-export-policy"
)

// PeerState represents the high-level state of a BGP peer.
type PeerState uint8

// The values mirror reactor.PeerState one for one, because reactor converts by
// value (reactor.PeerState.PluginState). A new state goes at the END of BOTH
// lists, never in the middle.
const (
	PeerStateStopped PeerState = iota
	PeerStateConnecting
	PeerStatePassive
	PeerStateEstablished
	// PeerStateIdleHold is a peer that starts no session until what holds it
	// ends. PeerStateReason says what does.
	PeerStateIdleHold
)

func (s PeerState) String() string {
	switch s {
	case PeerStateStopped:
		return "stopped"
	case PeerStateConnecting:
		return "connecting"
	case PeerStatePassive:
		return "passive"
	case PeerStateEstablished:
		return "established"
	case PeerStateIdleHold:
		return "idle-hold"
	default:
		panic("BUG: unknown BGP peer state")
	}
}

// PeerStateReason identifies why a BGP peer is in its current state. The zero
// value identifies a snapshot that has not supplied a reason.
type PeerStateReason uint8

const (
	PeerStateReasonUnspecified PeerStateReason = iota
	PeerStateReasonNone
	PeerStateReasonOperatorShutdown
	PeerStateReasonPrefixLimit
	PeerStateReasonBFDWait
	PeerStateReasonNotificationReceived
	PeerStateReasonNotificationSent
	PeerStateReasonConnectRefused
	PeerStateReasonConnectTimeout
	PeerStateReasonConnectUnreachable
	PeerStateReasonConnectFailed
	PeerStateReasonPassiveWait
	// PeerStateReasonFilterDataWait is a peer that an import filter holds back
	// until the filter's plugin has the data to judge its routes.
	PeerStateReasonFilterDataWait
	// PeerStateReasonAddressWait is a peer that does not start because its local
	// address is on no interface of this router.
	PeerStateReasonAddressWait
)

// String returns the stable code used by peer inspection commands.
func (r PeerStateReason) String() string {
	switch r {
	case PeerStateReasonNone:
		return enumNameNone
	case PeerStateReasonOperatorShutdown:
		return "operator-shutdown"
	case PeerStateReasonPrefixLimit:
		return "prefix-limit"
	case PeerStateReasonBFDWait:
		return "bfd-wait"
	case PeerStateReasonNotificationReceived:
		return "notification-received"
	case PeerStateReasonNotificationSent:
		return "notification-sent"
	case PeerStateReasonConnectRefused:
		return "connect-refused"
	case PeerStateReasonConnectTimeout:
		return "connect-timeout"
	case PeerStateReasonConnectUnreachable:
		return "connect-unreachable"
	case PeerStateReasonConnectFailed:
		return "connect-failed"
	case PeerStateReasonPassiveWait:
		return "passive-wait"
	case PeerStateReasonFilterDataWait:
		return "filter-data-wait"
	case PeerStateReasonAddressWait:
		return "address-wait"
	case PeerStateReasonUnspecified:
		panic("BUG: unspecified BGP peer state reason")
	default:
		panic("BUG: unknown BGP peer state reason")
	}
}

// NotifDirection says how the last NOTIFICATION reached, or failed to reach,
// the peer. RFC 9384 Section 4: "When there is a total loss of connectivity
// between two BGP speakers, it may not have been possible for the Cease
// NOTIFICATION message to have been sent.  Even so, BGP speakers SHOULD
// provide this reason as part of their operational state." So "ze built the
// reason and the socket refused it" is a state of its own, and an operator
// reading last-error can tell it from "ze told the peer".
type NotifDirection uint8

const (
	// NotifNone means this peer has neither received a NOTIFICATION nor had
	// one built for it. It is the zero value, so a record nobody wrote never
	// reads as a real one.
	NotifNone NotifDirection = iota
	// NotifReceived means the peer sent the NOTIFICATION to ze.
	NotifReceived
	// NotifSent means ze wrote the NOTIFICATION to the socket and the write
	// returned no error, so the peer was told.
	NotifSent
	// NotifSendFailed means ze built the NOTIFICATION and the write failed.
	// The reason still ended the session; the peer was never told it.
	NotifSendFailed
)

// CloseNotification is the NOTIFICATION that closed a session, as a down
// state event carries it (PeerInfo.CloseNotification).
type CloseNotification struct {
	// Direction is NotifSent or NotifReceived for a NOTIFICATION that
	// crossed the wire, and NotifNone when none closed the session.
	Direction NotifDirection
	Code      uint8
	Subcode   uint8
}

func (d NotifDirection) String() string {
	switch d {
	case NotifNone:
		return enumNameNone
	case NotifReceived:
		return "received"
	case NotifSent:
		return "sent"
	case NotifSendFailed:
		return "send-failed"
	default:
		panic("BUG: unknown BGP notification direction")
	}
}

// CloseCause says why ze closed a peer's session by itself with no
// NOTIFICATION built for it, so the last-notification record cannot name the
// cause. Only ze produces a value: no peer input reaches it.
type CloseCause uint8

const (
	// CloseCauseNone means no such close was recorded for this peer. It is
	// the zero value, so a record nobody wrote never reads as a real one.
	CloseCauseNone CloseCause = iota
	// CloseCauseWriteBudget means the peer accepted no data for a whole write
	// budget, with its connection open, and ze closed the session. No
	// NOTIFICATION was built, because the peer was not reading.
	CloseCauseWriteBudget
)

// String is the cause as an operator reads it in a peer's last error.
func (c CloseCause) String() string {
	switch c {
	case CloseCauseNone:
		return enumNameNone
	case CloseCauseWriteBudget:
		return "peer accepted no data for the write budget (no NOTIFICATION sent)"
	default:
		panic("BUG: unknown BGP close cause")
	}
}

// PeerCapabilityOffer holds neutral BGP capability flags advertised by one side
// (either locally configured or received in the selected session's remote OPEN).
type PeerCapabilityOffer struct {
	AS4             bool
	RouteRefresh    bool
	EnhancedRR      bool
	ExtendedMessage bool
	GracefulRestart bool
	GRRestartTime   uint16
}

// PeerAddPathDirections reports per-family ADD-PATH send and receive support.
type PeerAddPathDirections struct {
	Family  family.Family
	Send    bool
	Receive bool
}

// SessionMessageCounts holds per-kind sent and received message counts for the
// selected physical BGP session. Counts reset to zero when the session closes
// or is replaced, and End-of-RIB is counted once as an UPDATE.
type SessionMessageCounts struct {
	OpenSent             uint64
	OpenReceived         uint64
	NotificationSent     uint64
	NotificationReceived uint64
	KeepaliveSent        uint64
	KeepaliveReceived    uint64
	UpdateSent           uint64
	UpdateReceived       uint64
	RefreshSent          uint64
	RefreshReceived      uint64
}

// SessionPrefixCounts holds cumulative validated NLRI prefix counts observed on
// the selected physical BGP session before policy. Counts reset on session
// replacement.
//
// Received and Withdrawn are event totals: a re-announcement moves Received.
// RoutesReceived is a count of routes, per family: the routes the peer holds
// at Ze before import policy, the size of the session's received route set,
// which no re-announcement and no withdrawal of a route never sent moves. It
// lists only the families the session has received a route or a withdrawal
// in, and is nil for a session that has received neither.
type SessionPrefixCounts struct {
	Received       uint64
	Withdrawn      uint64
	RoutesReceived []FamilyRouteCount
}

// FamilyRouteCount is one family's count of routes.
type FamilyRouteCount struct {
	Family family.Family
	Routes uint64
}

// PeerInfo is a snapshot of BGP peer state for API output.
//
// AddrStr and LocalAddrStr return the cached address strings with fallback.
// Use these methods instead of accessing AddressStr/LocalAddressStr directly
// so test code and edge cases (missing cache) produce correct output.
type PeerInfo struct {
	// PeerUpReceipt reports barrier recipients and acknowledgements to the
	// session that supplied this UP. It never goes to a plugin over the wire.
	PeerUpReceipt interface {
		ExpectPeerUp(string)
		AcknowledgePeerUp(string)
		PeerUpRefused()
	} `json:"-"`
	// PeerDownReceipt is told that every process handled this DOWN without an
	// error. The engine sets it for a session that ended, and never hands it to
	// a plugin, internal or forked. Nil on every other event.
	PeerDownReceipt interface {
		PeerDownHandled()
	} `json:"-"`
	// SentObservation pins only the original Session's event publication.
	// It grants no forwarding or retention right and never enters wire JSON.
	SentObservation SentObservation `json:"-"`
	// NetworkInstance names the peer's network instance, or "" for default.
	NetworkInstance string
	// PeerOwner is the immutable engine Peer incarnation; zero is unrecorded.
	PeerOwner uint64
	// ConnectionID is the exact physical Session captured by this event.
	// Zero is unrecorded; it grants no source or selected-output authority.
	ConnectionID    uint64
	Address         netip.Addr
	LocalAddress    netip.Addr
	AddressStr      string // Cached Address.String(); avoids per-event allocation
	LocalAddressStr string // Cached LocalAddress.String(); avoids per-event allocation

	Name      string // Human-readable peer name for CLI selector
	GroupName string // Peer-group this peer belongs to
	LocalAS   uint32
	// Description is the free-text label the operator wrote for the peer, empty
	// when the config states none: nothing derives one. Like ImportPolicy below,
	// only the command snapshot fills it (ReactorIntrospector.Peers); the
	// PeerInfo an event carries leaves it empty, because no event format has a
	// member for it.
	Description string
	// PeerAS is the peer's AS, or "not yet known" for a dynamic peer whose
	// OPEN has not been negotiated: build it with rpc.RemoteASOf.
	PeerAS rpc.RemoteAS
	// RouterID is THIS speaker's BGP Identifier for the session, as the peer's
	// configuration states it. It is not the peer's, and a comparison that owes
	// the peer's identifier MUST read RemoteRouterID below.
	RouterID uint32
	// RemoteRouterID is the peer's BGP Identifier, as its OPEN carried it
	// (reactor.Peer.RemoteRouterID). Zero until the OPEN is read and again
	// after teardown, which is why RFC 4271 Section 9.1.2.2 step f) treats a
	// zero as "no identifier" rather than as the address 0.0.0.0.
	RemoteRouterID  uint32
	ReceiveHoldTime time.Duration // Configured receive hold time (RFC 4271)
	SendHoldTime    time.Duration // Configured send hold time (RFC 9687, 0=auto)
	KeepaliveTime   time.Duration // Configured keepalive interval (RFC 4271, 0=hold/3)
	ConnectRetry    time.Duration // Connect retry interval
	Connect         bool          // Initiate outbound connections
	Accept          bool          // Accept inbound connections
	State           PeerState     // Lifecycle of the configured peer.
	Uptime          time.Duration

	// Command snapshots carry these session facts. Event formats do not use them.
	// FSMState is Idle when no session is attached to the peer.
	FSMState           fsmstate.State  `json:"-"`
	StateReason        PeerStateReason `json:"-"` // Stable code explaining the current state.
	ReasonDetail       string          `json:"-"` // Present when there is more to report.
	NextRetry          time.Time       `json:"-"` // Set only when a retry is scheduled.
	EstablishedAt      time.Time       `json:"-"`
	Downtime           time.Duration   `json:"-"`
	HasEstablished     bool            `json:"-"`
	AdministrativeDown bool            `json:"-"`
	ConfiguredFamilies []family.Family `json:"-"`
	// Wire totals remain with this configured peer across TCP reconnects.
	WireMessagesMeasured bool   `json:"-"`
	WireMessagesReceived uint64 `json:"-"`
	WireMessagesSent     uint64 `json:"-"`
	// A physical session supplies its exact wire counts, including OPEN and EOR once.
	SessionMessagesMeasured bool   `json:"-"`
	SessionMessagesReceived uint64 `json:"-"`
	SessionMessagesSent     uint64 `json:"-"`
	// Queue depths cover the peer across all address families. The receive
	// queue holds UPDATEs after coalescing. The forward queues hold work items,
	// including synchronization entries. Both exclude batches removed by a worker.
	IncomingQueueMeasured  bool `json:"-"`
	IncomingQueueUpdates   int  `json:"-"`
	OutgoingQueueMeasured  bool `json:"-"`
	OutgoingQueueWorkItems int  `json:"-"`

	// The registered per-peer outgoing buffer pool owns this backing array.
	OutgoingBufferMeasured bool   `json:"-"`
	OutgoingBufferBytes    uint64 `json:"-"`

	// InitialReplay identifies the exact session whose peer-up replay is owed.
	// Zero is not a replay receipt.
	InitialReplay uint64
	// AttachedAfter is the last UPDATE the session had carried when a process was
	// told that it is up: none at or below it follows. Set only on a targeted
	// attached up, and zero there when the process lacks routes the peer cannot
	// send again. It grants nothing.
	AttachedAfter uint64
	// DestinationSession identifies the captured connection for its entire
	// lifetime, including DOWN, actual SENT UPDATE, received refresh and attachment after initial sync.
	// SelectedOwner is the resolved ordinary owner, before per-process event
	// projection. It is internal metadata, never a grant or wire field.
	DestinationSession uint64
	SelectedOwner      string
	// SelectedDestination is filled by the per-recipient state/refresh projection.
	// An observer subscription alone does not thereby become a destination.
	SelectedDestination bool
	// OrdinaryReplayOwned is advisory: automatic auxiliary replay stands down.
	// It grants no selected-output authority and is derived from captured UP facts.
	OrdinaryReplayOwned bool
	// RIBFromDisable is advisory: the peer's compiled bus rib block says
	// `from disable`, so neither the RIB nor automatic learned-route replay
	// sends routes to this peer. It grants no output authority.
	RIBFromDisable bool
	// RIBToDisable is advisory: the peer's compiled bus rib block says
	// `to disable`, so its received routes stay out of the RIB and
	// learned-route stores.
	RIBToDisable bool
	// UpdateSendGrants is an immutable capture from this exact Peer's settings,
	// never an address-merged delivery graph. Nil means uncaptured (including
	// legacy synthetic observations); a nonnil empty slice records no grants.
	// It stays inside the engine and grants no output authority.
	UpdateSendGrants []string `json:"-"`
	// UpdateSendDenied is a per-recipient UP advisory: the captured settings
	// grant this replay claimant no send-update permission. False or absence
	// grants nothing; the actual writer MUST still enforce its current grant.
	UpdateSendDenied bool `json:"-"`
	// SessionGeneration is, on a session-down state change only, the forward
	// generation of the session the down ended (reactor Peer.forwardGeneration),
	// captured when it ended. Every event format carries it as
	// session-generation, and a forwarding plugin's departure echoes it as
	// recovery-generation. Zero on every other state change.
	SessionGeneration uint64
	// NegotiatedOnly is, on a session-down state change only, true when the
	// connection exchanged its OPENs and its session never came up: it ended in
	// OpenConfirm, or ze refused it on entry to Established. False on a down means
	// the session was Established, also when its up was still held back
	// (update-delay) and no process heard it. The down with rpc.ReasonPeerRemoved is
	// the exception: it is always false, and goes out for every removed peer, also
	// one with no session, and to a process that a peer no longer feeds.
	NegotiatedOnly bool
	// CloseFSMEvent is, on a session-down state change only, the RFC 4271
	// Section 8.1 number of the FSM event that closed the session. Zero is
	// the value RFC 7854 Section 4.9 itself gives "no relevant Event code",
	// which is what every other state change carries.
	CloseFSMEvent uint16
	// CloseNotification is, on a session-down state change whose reason is a
	// NOTIFICATION, the message that closed the session: which way it went
	// and its code and subcode, so a plugin can name it without having kept
	// the NOTIFICATION event. Its Direction is NotifNone on every other state
	// change, so a down that no NOTIFICATION closed never reads as one.
	CloseNotification CloseNotification

	// BFDSubState is the draft-ietf-idr-bgp-bfd-strict-mode Section 8.1
	// sub-state, empty where the session is not waiting for BFD. Section 11
	// asks an implementation to "provide visibility for these sub-states in
	// its display of the BGP finite state machine", and an operator whose
	// peer sits in OPENSENT has no other way to learn that BFD is why.
	BFDSubState string

	// Session scope flags for forwarders (Q-5, AC-19).
	// IsIBGP reports whether the session is internal (iBGP) rather than external (eBGP).
	// RSClient reports whether the session is a route-server client (RFC 7947).
	IsIBGP   bool
	RSClient bool

	// Route reflection (RFC 4456).
	RouteReflectorClient bool   // Peer is an RR client
	ClusterID            uint32 // Explicit cluster-id (0 = use router-id)

	// PrefixUpdated is the ISO date (YYYY-MM-DD) when prefix maximums were
	// last updated from PeeringDB. Empty means manually configured.
	// Active prefix-threshold and prefix-stale warnings live on the report
	// bus (internal/core/report), not on this struct.
	PrefixUpdated string

	// Effective policies; nil means no configured policy and no automatic filters.
	ImportPolicy *PolicyInfo
	ExportPolicy *PolicyInfo

	// Statistics (engine-level counters; NLRI-level counters live in the RIB plugin)
	UpdatesReceived    uint32
	UpdatesSent        uint32
	KeepalivesReceived uint32
	KeepalivesSent     uint32
	EORReceived        uint32
	EORSent            uint32

	// Full message counters (all message types).
	OpensReceived         uint32
	OpensSent             uint32
	NotificationsReceived uint32
	NotificationsSent     uint32
	RefreshReceived       uint32
	RefreshSent           uint32

	// Lifetime session stability counters.
	ConnectionsEstablished uint32
	ConnectionsDropped     uint32
	FlapCount              uint32

	// ConnectRetryCounter is RFC 4271 Section 8 mandatory session attribute 2,
	// "the number of times a BGP peer has tried to establish a peer session".
	// Raised by the FSM on every teardown §8.2.2 gives an increment clause,
	// zeroed only by an operator start or stop.
	ConnectRetryCounter uint32

	// Last notification details (lifetime, survives session reset).
	// LastNotifDirection is the record's presence flag as well as its
	// direction: NotifNone means there is no record, so LastNotifTime is not
	// read for that question.
	LastNotifCode      uint8
	LastNotifSubcode   uint8
	LastNotifDirection NotifDirection
	LastNotifTime      time.Time

	// LastCloseCause is why ze last closed this peer's session by itself with
	// no NOTIFICATION built (lifetime, survives session reset), and
	// LastCloseCauseTime when. CloseCauseNone means there is no record, so
	// LastCloseCauseTime is not read for that question. A reader that reports
	// the peer's last error shows the newer of this record and the last
	// notification.
	LastCloseCause     CloseCause
	LastCloseCauseTime time.Time

	// LastStateChange is the time of the peer's most recent FSM transition.
	// Zero means the peer has never transitioned. Unlike Uptime (derived from
	// EstablishedAt, which ClearStats zeroes on teardown) this survives a
	// session going down, so it can answer "when did this peer last change
	// state" for a peer that is currently DOWN.
	LastStateChange time.Time

	// Activity timestamps.
	LastReadTime  time.Time
	LastWriteTime time.Time

	// Peer type derived from LocalAS vs PeerAS.
	PeerType string // "internal" or "external"

	// Transport details.
	LocalPort  uint16
	RemotePort uint16
	MD5Enabled bool
	BFDEnabled bool

	// GTSM / TTL security (RFC 5082). Zero means the option is not
	// configured for this peer. GTSMOutTTL is the outgoing IP TTL /
	// IPv6 Hop Limit; GTSMMinTTL is the minimum accepted inbound TTL.
	GTSMOutTTL uint8
	GTSMMinTTL uint8

	// RFC 4271 Section 4.2: negotiated timers (min of local and remote).
	NegotiatedHoldTime      time.Duration
	NegotiatedKeepaliveTime time.Duration

	// Inline capabilities (negotiated).
	NegotiationComplete    bool
	NegotiatedASN4         bool
	NegotiatedExtMsg       bool
	NegotiatedRouteRefresh bool
	NegotiatedEnhancedRR   bool
	NegotiatedAddPath      map[string]string // family -> "send"/"receive"/"both"

	// MessageContextID is the immutable encoding context of the current raw
	// message, populated for in-process observers. Observers MUST use it for
	// direction-specific NLRI encoding, rather than the display capability map.
	MessageContextID bgpctx.ContextID

	// PATHS-LIMIT counts paths per prefix, keyed by negotiated family.
	// Send is the peer's nonzero maximum enforced on our outbound updates.
	// Receive is our advertised request, not an inbound enforcement limit.
	NegotiatedPathsLimitSend    map[string]uint16
	NegotiatedPathsLimitReceive map[string]uint16

	// RFC 4724: Graceful restart state.
	GracefulRestart bool
	GRRestartTime   uint16

	// draft-walton-bgp-hostname-capability: Peer's advertised FQDN (code 73).
	// Display-only; empty when the peer did not advertise a valid FQDN capability.
	PeerHostname   string
	PeerDomainName string

	// NegotiatedFamilies is the list of address families that completed
	// RFC 4760 multiprotocol negotiation with this peer. Empty until OPEN
	// exchange finishes. Used by `show bgp peer | limit family` to report the
	// summary table to peers carrying a given address family.
	NegotiatedFamilies []family.Family

	// CanonicalPath is the resolved canonical bus participant path for this peer
	// (e.g. "/bgp/peer/edge1", "/bgp/group/ixp/peer/p1"). Populated by the
	// reactor command snapshot for canonical per-peer authorization and ordering.
	CanonicalPath string `json:"-"`

	// Allowlisted configured peer settings (never authentication material).
	ConfiguredPort         uint16                  `json:"-"`
	ConfiguredLocalAddress netip.Addr              `json:"-"`
	ConfiguredHoldTime     time.Duration           `json:"-"`
	ConfiguredPassive      bool                    `json:"-"`
	ConfiguredTTL          uint8                   `json:"-"`
	ConfiguredCapabilities PeerCapabilityOffer     `json:"-"`
	ConfiguredAddPath      []PeerAddPathDirections `json:"-"`

	// Selected-session remote OPEN raw facts (populated only when the selected
	// physical session has admitted a remote OPEN).
	RemoteOpenReceived bool                    `json:"-"`
	RemoteHoldTime     uint16                  `json:"-"`
	RemoteCapabilities PeerCapabilityOffer     `json:"-"`
	RemoteFamilies     []family.Family         `json:"-"`
	RemoteAddPath      []PeerAddPathDirections `json:"-"`

	// NegotiatedAddPathDirs carries per-family negotiated ADD-PATH send and
	// receive directions for the selected session.
	NegotiatedAddPathDirs []PeerAddPathDirections `json:"-"`

	// Selected-session per-kind frame counters and cumulative validated NLRI counts.
	SessionMessageCounts SessionMessageCounts `json:"-"`
	SessionPrefixCounts  SessionPrefixCounts  `json:"-"`
}

// AddrStr returns the cached address string, falling back to Address.String().
func (p *PeerInfo) AddrStr() string {
	if p.AddressStr != "" {
		return p.AddressStr
	}
	return p.Address.String()
}

// LocalAddrStr returns the cached local address string, falling back to LocalAddress.String().
func (p *PeerInfo) LocalAddrStr() string {
	if p.LocalAddressStr != "" {
		return p.LocalAddressStr
	}
	return p.LocalAddress.String()
}

// ReactorStats holds BGP reactor-level statistics.
type ReactorStats struct {
	StartTime time.Time
	Uptime    time.Duration
	PeerCount int
	RouterID  uint32 // Local BGP router identifier (uint32 IP)
	LocalAS   uint32 // Local AS number
	// Size of a single inline peer record. Its referenced allocations are separate.
	PeerRecordSizeBytes uint64 `json:"-"`
}

// UpdateDelayReasonNotReleased is what the Reason field carries while the hold
// is still running, and what a daemon with no BGP reactor answers.
//
// Declared HERE, in the package the report crosses into, because two producers
// write it: updateDelayReleaseReason.String() in the reactor, and the
// Coordinator's no-reactor branch below. A second literal in either would let a
// reader meet an empty Reason on one path and this word on the other, for one
// state (ai/rules/principles.md).
const UpdateDelayReasonNotReleased = "not-released"

// UpdateDelayStatus is the startup convergence hold (`bgp update-delay`) as an
// operator reads it, and it is the ONLY way to tell a holding daemon from a
// broken one: the engine logs the same facts at INFO, which the WARN default
// suppresses, so a silent speaker looks identical either way.
//
// A value type with no pointer field, because it crosses the plugin boundary
// (ai/rules/plugins.md). JSON keys are kebab-case, so `| json` renders what the
// CLI renders.
type UpdateDelayStatus struct {
	// Configured says the operator set a max-delay above zero. Once a hold was
	// armed it says that this value armed it, whatever a reload wrote since, so
	// it and MaxDelayByDefault are never both true. When they are both false the
	// daemon never held anything: every
	// count is zero, Holding and Released are false, and Reason is
	// UpdateDelayReasonNotReleased. Reason is the one field that is NOT the Go
	// zero value, because a state with no word for it is what that constant
	// exists to prevent.
	Configured bool `json:"configured"`
	// MaxDelayByDefault says the hold was armed with the default bound: BGP
	// restarted, a peer has graceful restart, and the operator wrote no
	// max-delay.
	MaxDelayByDefault bool `json:"max-delay-default"`
	// MaxDelaySeconds and EstablishWaitSeconds are the two bounds of the hold,
	// or the configured ones when none was armed. EstablishWaitSeconds is zero
	// for the hold of a restarting start with graceful restart: only MaxDelay
	// and convergence end that one.
	MaxDelaySeconds      int `json:"max-delay-seconds"`
	EstablishWaitSeconds int `json:"establish-wait-seconds"`
	// Holding says the hold is armed and has not released: this speaker is
	// withholding its initial routing update right now.
	Holding bool `json:"holding"`
	// Released says the hold has ended. Configured without Holding and without
	// Released means the daemon has not started its peers yet.
	Released bool `json:"released"`
	// Reason names the condition that ended the hold: converged,
	// establish-wait, max-delay, selection-not-reported when nobody said in time
	// that the routes are selected, or not-released while it still runs.
	Reason string `json:"reason"`
	// ExpectedPeers is how many peers the hold waits for, PeersHeld how many
	// are held right now, and PeersConverged how many expected peers have
	// finished their initial routing update to this speaker.
	ExpectedPeers  int `json:"expected-peers"`
	PeersHeld      int `json:"peers-held"`
	PeersConverged int `json:"peers-converged"`
}

// ReactorIntrospector provides read-only access to BGP peer and reactor state.
type ReactorIntrospector interface {
	// Peers returns information about all configured peers.
	Peers() []PeerInfo

	// Stats returns reactor-level statistics.
	Stats() ReactorStats

	// UpdateDelayStatus reports the startup convergence hold. A daemon that
	// never configured `bgp update-delay` answers Configured false, every
	// count zero, and Reason UpdateDelayReasonNotReleased.
	UpdateDelayStatus() UpdateDelayStatus
}

// AppliedPeerBusInfo carries the non-secret bus participant wiring for a
// resolved applied static peer so a read-only delivery graph preview can
// authorize configured-only rows without mutating the active delivery graph.
type AppliedPeerBusInfo struct {
	Path            string
	ParentPath      string
	SecondaryPaths  []string
	Bus             BusBlock
	BusInherited    bool
	BusSource       string
	OwnBus          BusBlock
	ParentBus       BusBlock
	ParentBusSource string
	SessionFacts    map[string]string
}

// AppliedPeerInfo holds allowlisted, non-secret settings for one resolved
// static peer from the immutable applied BGP configuration tree.
// Authentication material (MD5 keys, TCP-AO keys) is never carried here.
type AppliedPeerInfo struct {
	Name                   string
	GroupName              string
	CanonicalPath          string
	Address                netip.Addr
	ConfiguredPort         uint16
	ConfiguredLocalAddress netip.Addr
	LocalAS                uint32
	PeerAS                 uint32
	RouterID               uint32
	ConfiguredHoldTime     time.Duration
	ConfiguredPassive      bool
	ConfiguredTTL          uint8
	GTSMMinTTL             uint8
	ConfiguredFamilies     []family.Family
	ConfiguredCapabilities PeerCapabilityOffer
	ConfiguredAddPath      []PeerAddPathDirections
	Bus                    AppliedPeerBusInfo
}

// AppliedPeerSettingsProvider is an optional interface implemented by the BGP
// reactor to return resolved static peers from the immutable applied config
// tree, excluding incomplete skipped peers and addressless dynamic templates.
type AppliedPeerSettingsProvider interface {
	AppliedStaticPeers() ([]AppliedPeerInfo, error)
}

// PolicyRuleTrace records one evaluated rule inside a policy statement during
// a dry-run (`show policy test`).
type PolicyRuleTrace struct {
	Statement string `json:"statement"`
	Rule      string `json:"rule"`
	Matched   bool   `json:"matched"`
	Action    string `json:"action"`
	Delta     string `json:"delta,omitempty"`
	Prefix    string `json:"prefix,omitempty"`
}

// PolicyDryRunGroup records one resulting prefix group when a multi-prefix
// UPDATE splits across statement rules with distinct attribute deltas.
type PolicyDryRunGroup struct {
	Prefixes    []string `json:"prefixes"`
	Verdict     string   `json:"verdict"`
	TextAfter   string   `json:"text-after,omitempty"`
	WireChanges []string `json:"wire-changes,omitempty"`
}

// PolicyTraceEntry records an external filter result, or marks a named in-process
// check with Action "not-evaluated" and empty TextAfter. The latter is not an invocation.
type PolicyTraceEntry struct {
	Filter    string `json:"filter"`
	Canonical string `json:"canonical"`
	Action    string `json:"action"`
	Delta     string `json:"delta,omitempty"`
	TextAfter string `json:"text-after"`
	// Error is why a library chain member failed; its on-error decided the
	// action. Empty for a member that answered.
	Error string `json:"error,omitempty"`
	// Rules holds per-rule evaluation steps for a policy statement member.
	Rules []PolicyRuleTrace `json:"rules,omitempty"`
}

// PolicyDryRunResult holds the external-policy stage's dry-run output.
// Action does not include in-process checks marked not-evaluated in Trace.
type PolicyDryRunResult struct {
	DataMarker
	Direction string `json:"direction"`
	Peer      string `json:"peer"`
	Action    string `json:"action"`
	// SimulatedRouteKind is present on export only. It selects a read-only
	// prediction and MUST NOT be treated as authority for a live route.
	SimulatedRouteKind string `json:"simulated-route-kind,omitempty"`
	// RoleDefault says an explicit dissemination role supplies the absent
	// export policy's default for either simulated route class.
	RoleDefault bool `json:"role-default,omitempty"`
	// Reason explains an unresolved remote AS, the explicit role's default,
	// or a limitation in the displayed UPDATE.
	Reason string `json:"reason,omitempty"`
	// Policy is the simulated class's effective policy in the PolicyInfo form
	// peer detail reports, so the exhaustion verdict stays distinct from Action: a
	// pure withdrawal is accepted under a default-reject policy. Nil for an
	// absent direction on an IBGP session with no automatic filters.
	Policy       *PolicyInfo        `json:"policy,omitempty"`
	Trace        []PolicyTraceEntry `json:"trace"`
	TextBefore   string             `json:"text-before"`
	TextAfter    string             `json:"text-after"`
	ChangedAttrs []string           `json:"changed-attrs,omitempty"`
	// WireChanges lists the wire-level attribute modification operations the
	// policy would apply, mirroring the runtime egress/ingress text-to-wire
	// path. It includes effects the flat filter text cannot express, notably
	// AS4_PATH suppression/rewrite by remove-private-as (RFC 6996/6793).
	// Each entry has the form "<attribute> <verb>", e.g. "AS4_PATH suppressed"
	// or "AS_PATH set". Text-visible changes (e.g. MED) also appear here as
	// their wire operation, complementing the text view in ChangedAttrs.
	WireChanges []string `json:"wire-changes,omitempty"`
	// Groups holds the resulting prefix groups when a multi-prefix UPDATE
	// splits across statement rules with distinct attribute deltas.
	Groups []PolicyDryRunGroup `json:"groups,omitempty"`
}

// PolicyDryRunner is an optional interface for reactors that support
// read-only policy dry-run testing. Command handlers type-assert to this.
type PolicyDryRunner interface {
	// Callers MUST pass the stable owner of the concrete peer they resolved.
	// The reactor MUST refuse a missing owner rather than select an alias.
	PolicyDryRun(peerOwner uint64, direction, filterOverride string, updatePayload []byte, asn4 bool, simulatedKind string) (*PolicyDryRunResult, error)
}

// FSMTransitionRecord is one peer FSM state change for diagnostic display.
type FSMTransitionRecord struct {
	Timestamp time.Time
	From      string
	To        string
	Reason    string
}

// FSMHistoryProvider is an optional interface for reactors that track
// per-peer FSM transition history. Handlers type-assert to this to
// avoid widening ReactorLifecycle.
//
// PeerFSMHistory reads the history of the peer whose identity is key: its
// address and its port, as the command snapshot carries them
// (netip.AddrPortFrom(PeerInfo.Address, PeerInfo.ConfiguredPort)). Two
// sessions configured on one address with different ports are two peers, and
// each reads its own history. The bool is false when no peer holds key.
type FSMHistoryProvider interface {
	PeerFSMHistory(key netip.AddrPort) ([]FSMTransitionRecord, bool)
}

// BGPCaptureRecord is one BGP message for diagnostic display.
type BGPCaptureRecord struct {
	Timestamp string `json:"timestamp"`
	Direction string `json:"direction"`
	PeerAddr  string `json:"peer-addr"`
	MsgType   string `json:"msg-type"`
	ByteCount int    `json:"byte-count"`
	ErrorCode int    `json:"error-code,omitempty"`
	ErrorSub  int    `json:"error-sub,omitempty"`
}

// BGPCaptureProvider is an optional interface for reactors that capture
// BGP messages. Handlers type-assert to this.
type BGPCaptureProvider interface {
	BGPCaptureSnapshot(limit int, peer string) []BGPCaptureRecord
}

// BGPRawCaptureProvider is an optional interface for reactors that support
// raw byte capture for pcap export. Handlers type-assert to this.
type BGPRawCaptureProvider interface {
	EnableRawCapture()
	DisableRawCapture()
	BGPRawCaptureSnapshot(limit int) []BGPRawCaptureEntry
}

// BGPRawCaptureEntry is one raw captured message. Data holds the whole message,
// its BGP header included, and OriginalLen says how long the message was on the
// wire when the capture ring truncated it.
//
// PeerAddr and LocalAddr are the two ends of the session, which the BGP pcap
// export frames each message between. Only the BGP tap fills them: the BFD tap
// reuses this type for its own ring, and the BFD export never reads them.
type BGPRawCaptureEntry struct {
	Timestamp   string `json:"timestamp"`
	Direction   string `json:"direction"`
	PeerAddr    string `json:"peer-addr"`
	LocalAddr   string `json:"local-addr"`
	Data        []byte `json:"data"`
	OriginalLen int    `json:"original-len"`
}

// ReactorPeerController manages BGP peer lifecycle: shutdown, teardown,
// flow control, and dynamic peer add/remove.
type ReactorPeerController interface {
	// Stop signals the reactor to shut down.
	Stop()

	// TeardownPeer closes a peer session with a NOTIFICATION of the given code
	// and subcode, and data as its Data field, octet for octet: the caller has
	// built it (message.BuildTeardownData for a text, which writes the RFC 9003
	// Shutdown Communication under Cease 2 and 4 and the UTF-8 octets under
	// every other pair). Nil sends an empty Data field. Data longer than
	// message.MaxNotificationDataLen is refused and the session stays up.
	TeardownPeer(addr netip.Addr, code, subcode uint8, data []byte) error

	// DisablePeer holds a peer administratively down: a running session is
	// closed with Cease, Administrative Shutdown and shutdownMsg as its RFC 9003
	// Shutdown Communication, and no session opens until EnablePeer.
	DisablePeer(addr netip.Addr, shutdownMsg string) error

	// EnablePeer releases an administrative hold, so the peer connects again.
	EnablePeer(addr netip.Addr) error

	// PausePeer pauses reading from a specific peer's session.
	// Used by flow control to apply backpressure when a plugin's worker pool saturates.
	PausePeer(ctx context.Context, addr netip.Addr, owner, connection uint64) error

	// ResumePeer resumes reading from a specific peer's session.
	// Used by flow control to release backpressure when a plugin's worker pool drains.
	ResumePeer(ctx context.Context, addr netip.Addr, owner, connection uint64) error

	// AddDynamicPeer adds a peer from a YANG-parsed config tree.
	// The addr is from the peer selector; tree is the peer-fields config.
	// Calls parsePeerFromTree directly (not the reload pipeline).
	AddDynamicPeer(addr netip.Addr, tree map[string]any) error

	// RemovePeer removes a peer by address.
	RemovePeer(addr netip.Addr) error

	// FlushForwardPool blocks until all forward pool workers have drained their
	// queued items to peer sockets. Used by plugins to ensure route delivery
	// before proceeding with dependent operations (e.g., teardown, withdraw).
	FlushForwardPool(ctx context.Context) error

	// FlushForwardPoolPeer blocks until the forward pool worker for a specific
	// peer address has drained its queued items. Returns nil immediately if no
	// worker exists for that peer.
	FlushForwardPoolPeer(ctx context.Context, addr string) error

	// DrainPeerSync blocks until every Established peer has finished initial
	// route sync (its opQueue drained and sendingInitialRoutes cleared). Peers
	// not yet Established are skipped. Complements FlushForwardPool: routes sent
	// during a peer's initial-sync window bypass the forward pool (they drain
	// direct to the session), so a complete "routes on the wire" barrier needs
	// both. Returns ctx.Err() if the deadline hits first.
	DrainPeerSync(ctx context.Context) error
}

// ReactorCacheCoordinator manages BGP cache consumer registration, forwarding,
// and release. The fast-path methods (ForwardUpdatesDirect, ReleaseUpdates)
// bypass the text-command tokenise path used by the legacy update-route RPC.
type ReactorCacheCoordinator interface {
	// RegisterCacheConsumer initializes tracking for a cache-consumer plugin.
	// unordered=false: FIFO consumer (cumulative ack -- existing behavior).
	// unordered=true: per-entry ack only, no cumulative sweep. Required for
	// consumers like bgp-rs that process entries out of global message ID order.
	// Called when a plugin declares cache-consumer: true during Stage 1 registration.
	RegisterCacheConsumer(name string, unordered bool)

	// UnregisterCacheConsumer removes a cache-consumer plugin and adjusts pending counts.
	// Called when a cache-consumer plugin disconnects or exits.
	UnregisterCacheConsumer(name string)

	// ForwardUpdatesDirect forwards a batch of cached UPDATEs to an explicit
	// destination list, one cached update per ID. Reuses the same per-destination
	// pipeline as ForwardUpdate (egress filters, EBGP wire cache, copy-on-modify).
	// pluginName identifies the cache consumer; after forwarding each id is acked
	// for that consumer (FIFO or unordered per the consumer registration).
	// Returns error only if NO id could be dispatched at all -- missing ids log a
	// BUG warning and continue (rs-fastpath-3 AC-7a).
	//
	// sender is the authority, and it is a different question from pluginName:
	// each destination must attach it with `send [ update ]`, because a full
	// UPDATE lands on that destination's wire
	// (bgp/reactor/send_permission.go). Destinations that grant nothing are
	// dropped and reported; a batch every destination refused is an error.
	ForwardUpdatesDirect(updateIDs []uint64, destinations []netip.AddrPort, pluginName string, sender Sender) error

	// ReleaseUpdates acks a batch of cached UPDATEs for pluginName without
	// forwarding. Used when the plugin decided not to forward (e.g. empty target
	// list). Missing ids log and continue.
	ReleaseUpdates(updateIDs []uint64, pluginName string) error
}

// ReactorRelayCoordinator relays routes a plugin stores as raw wire bytes to a
// single newly-established peer, through the same egress pipeline a live forward
// uses. spec-fixit-bgp-egress-rail-divergence.
//
// Kept separate from ReactorCacheCoordinator rather than folded into it: a cache
// coordinator relays UPDATEs the engine still holds by id, while this relays
// bytes the PLUGIN holds after the cache has dropped them. The two have different
// lifetimes and different implementers, so a caller should be able to depend on
// one without the other (interface segregation, ai/rules/architecture.md).
type ReactorRelayCoordinator interface {
	// RelayStoredRoute relays each stored route to destination through the
	// forward rail, applying the egress transform that route's SOURCE peer
	// implies (AS_PATH prepend, role/OTC, export policy).
	//
	// Returns an error when destination resolves to no established peer or no
	// route could be relayed; per-route failures are logged and do not fail the
	// call. An empty routes slice is a success no-op.
	//
	// sender is the authority: the destination must attach it with
	// `send [ update ]`, because each relayed route leaves as an UPDATE on that
	// peer's wire (bgp/reactor/send_permission.go). One destination, so the
	// permission is all or nothing and a refusal is an error.
	RelayStoredRoute(destination netip.Addr, routes []rpc.StoredRoute, sender Sender) error
}

// ReactorLifecycle is the full BGP reactor interface composed from focused
// sub-interfaces. It extends ProtocolReactor with BGP-specific peer management,
// introspection, and cache coordination.
//
// Consumers should prefer the narrowest sub-interface that satisfies their needs.
// Non-BGP code should use ProtocolReactor instead.
type ReactorLifecycle interface {
	ReactorIntrospector
	ReactorPeerController
	ReactorConfigurator
	ReactorStartupCoordinator
	ReactorCacheCoordinator
	// ReactorRelayCoordinator is composed here on purpose. The plugin server
	// holds a ReactorLifecycle (often the Coordinator facade) and reaches the
	// relay through a type assertion; leaving relay out of the composed
	// interface let the facade compile without the method and fail that
	// assertion at RUNTIME, degrading every peer-up replay to a warning.
	// Composing it makes a missing delegation a compile error.
	ReactorRelayCoordinator
}

// ReactorInstanceIntrospector is an optional interface implemented by a
// VRF-aware BGP reactor (stored under the single reactors["bgp"] entry) to
// answer peer snapshots scoped to one network instance.
type ReactorInstanceIntrospector interface {
	PeersInInstance(networkInstance string) []PeerInfo
}

// ReactorInstancePeerController is an optional interface implemented by a
// VRF-aware BGP reactor to route peer-addressed lifecycle operations by
// (networkInstance, addr) without duplicating reactor entries.
type ReactorInstancePeerController interface {
	TeardownPeerInInstance(networkInstance string, addr netip.Addr, code, subcode uint8, data []byte) error
	DisablePeerInInstance(networkInstance string, addr netip.Addr, shutdownMsg string) error
	EnablePeerInInstance(networkInstance string, addr netip.Addr) error
	PausePeerInInstance(ctx context.Context, networkInstance string, addr netip.Addr, owner, connection uint64) error
	ResumePeerInInstance(ctx context.Context, networkInstance string, addr netip.Addr, owner, connection uint64) error
	AddDynamicPeerInInstance(networkInstance string, addr netip.Addr, tree map[string]any) error
	RemovePeerInInstance(networkInstance string, addr netip.Addr) error
	FlushForwardPoolPeerInInstance(ctx context.Context, networkInstance, addr string) error
}

// ReactorInstanceStartupCoordinator is an optional interface implemented by a
// VRF-aware BGP reactor to coordinate per-peer API readiness and peer-up
// barriers within one network instance.
type ReactorInstanceStartupCoordinator interface {
	SignalPeerAPIReadyInInstance(ctx context.Context, networkInstance, peerAddr string, sender Sender, initialReplay uint64) error
	SetPeerUpBarrierInInstance(networkInstance, peerAddr string, expected int)
	SignalPeerUpBarrierInInstance(networkInstance, peerAddr string)
}

// ReactorInstanceCacheCoordinator is an optional interface implemented by a
// VRF-aware BGP reactor to forward cached UPDATEs to peers in one network
// instance.
type ReactorInstanceCacheCoordinator interface {
	ForwardUpdatesDirectInInstance(networkInstance string, updateIDs []uint64, destinations []netip.AddrPort, pluginName string, sender Sender) error
}

// ReactorInstanceRelayCoordinator is an optional interface implemented by a
// VRF-aware BGP reactor to relay stored routes to a destination peer in one
// network instance.
type ReactorInstanceRelayCoordinator interface {
	RelayStoredRouteInInstance(networkInstance string, destination netip.Addr, routes []rpc.StoredRoute, sender Sender) error
}

// enumNameNone is the String of each reason enum's none value.
const enumNameNone = "none"
