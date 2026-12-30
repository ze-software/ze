// Design: docs/architecture/core-design.md — shared BGP types
//
// Package types defines BGP-specific route types and constants.
//
// These types are used across the codebase for route announcement,
// withdrawal, and update processing. They were extracted from
// internal/plugin/types.go to separate BGP-specific concerns from
// generic plugin infrastructure.
package types

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// AFI name constants for API use.
// These match the string representations used in commands and JSON output.
const (
	AFINameIPv4  = "ipv4"
	AFINameIPv6  = "ipv6"
	AFINameL2VPN = "l2vpn"
)

// SAFI name constants for API use.
// These match the string representations used in commands and JSON output.
const (
	SAFINameUnicast   = "unicast"
	SAFINameMulticast = "multicast"
	SAFINameMPLSVPN   = "mpls-vpn"
	SAFINameNLRIMPLS  = "nlri-mpls" // ExaBGP name for labeled-unicast
	SAFINameFlowSpec  = "flowspec"
	SAFINameEVPN      = "evpn"
	SAFINameMUP       = "mup" // Mobile User Plane (SAFI 85)
)

// Reasons a peer took less of a named commit than the commit queued. The set is
// closed, and each token names an outcome the reactor OBSERVED rather than a
// cause it inferred. An operator reads these, so they are a published surface
// and a new one is added here rather than written at a call site.
const (
	// CommitReasonNotEstablished says the peer holds no encoding context, so
	// the session is not established and nothing can be encoded for it.
	CommitReasonNotEstablished = "not-established"

	// CommitReasonAnnounceRefused says the commit service stopped part way
	// through the announcements. The UPDATEs that left before it stopped are
	// still counted on the row.
	CommitReasonAnnounceRefused = "announce-refused"

	// CommitReasonRoutesDropped says the commit service succeeded and carried
	// fewer routes than were queued, which a negotiated per-prefix paths limit
	// does.
	CommitReasonRoutesDropped = "routes-dropped"

	// CommitReasonWithdrawRefused says a route does not fit a message of its own,
	// so no UPDATE can carry its withdrawal.
	CommitReasonWithdrawRefused = "withdraw-refused"

	// CommitReasonSendFailed says the peer did not accept a withdrawal UPDATE.
	CommitReasonSendFailed = "send-failed"

	// CommitReasonEORRefused says the peer did not accept an End-of-RIB marker.
	CommitReasonEORRefused = "eor-refused"

	// CommitReasonInitialSync says the withdrawal waits in the peer's queue
	// until its session has sent its first routes.
	CommitReasonInitialSync = "initial-sync"

	// CommitReasonForwardsPending says the withdrawal waits in the peer's
	// forward queue, behind changes queued before it.
	CommitReasonForwardsPending = "forwards-pending"

	// CommitReasonNothingToWithdraw says there is no route to withdraw: the
	// session has advertised none to the peer (RFC 4271 Section 4.3), or the
	// caller offered the RIB no such route for the peer.
	CommitReasonNothingToWithdraw = "nothing-to-withdraw"

	// CommitReasonRIBKeepsRoute says the RIB's own route holds the prefix at the
	// peer, so the withdrawal was not sent.
	CommitReasonRIBKeepsRoute = "rib-keeps-route"

	// CommitReasonRouteKept says another announcer, or this router's
	// configuration, still announces the route, so the peer keeps it.
	CommitReasonRouteKept = "route-kept"

	// CommitReasonRIBDecides says the RIB decides what the peer is sent for the
	// route. What it sent is not known to the command.
	CommitReasonRIBDecides = "rib-decides"

	// CommitReasonFamilyNotNegotiated says the session does not carry the
	// address family, so the peer can hold no route of it.
	CommitReasonFamilyNotNegotiated = "family-not-negotiated"

	// CommitReasonQueueFull says the peer's queue took no more, and the
	// withdrawal was dropped.
	CommitReasonQueueFull = "queue-full"

	// CommitReasonSendStopped says the command stopped on an error before this
	// peer was sent the withdrawal.
	CommitReasonSendStopped = "send-stopped"
)

// PeerCommitResult states what ONE peer took from a named commit.
//
// Every count is what that peer's own sends returned, never what the commit
// queued, so a peer that took nothing carries zeros. Reasons names every cause
// for which this peer was sent less than the commit offered it. RoutesLost
// alone counts a loss: otherwise the work waits, or none is owed.
type PeerCommitResult struct {
	RoutesWaiting        int             // Routes a queue of the peer holds and will send.
	RoutesDecidedByRIB   int             // Routes the RIB took: it decides what the peer is sent.
	WithdrawalsNotOwed   int             // Withdrawals of routes the peer was never given.
	WithdrawalsKeptByRIB int             // Withdrawals the RIB's own route held back.
	RoutesLost           int             // Routes neither sent nor queued.
	WithdrawalsLost      []nlri.NLRI     // What to withdraw again.
	EORLost              []family.Family // Families whose End-of-RIB the session refused.
	offered              int             // Routes offered (PeerReport.Offer).
	settled              int             // Offered routes whose outcome is known.
	lostBefore           int             // len(WithdrawalsLost) when the current send began.
	LossReasons          []string        // The entries of Reasons that state a loss.

	Name            string   // Configured peer name, empty when the peer has none.
	Address         string   // Peer address, the key a multi-peer answer indexes rows by.
	State           string   // Session state while the commit ran.
	RoutesAnnounced int      // Routes carried by the UPDATEs this peer accepted.
	RoutesWithdrawn int      // Withdrawals carried by the UPDATEs this peer accepted.
	UpdatesSent     int      // UPDATE messages this peer accepted. SendRoutes counts End-of-RIB markers too, a PeerReport does not.
	EORSent         int      // End-of-RIB markers that left for this peer, or that a PeerReport saw queued behind its routes.
	Reasons         []string // Why this peer took less than the commit queued.
}

// TransactionResult holds what a named commit carried.
//
// The queued counts say what the commit HELD and were offered to each matched
// peer. Every other count is the sum of the per-peer rows, so nothing here is
// assigned from a queue length: a caller cannot mistake work that was offered
// for work that left (ai/rules/principles.md).
type TransactionResult struct {
	RoutesQueued      int                // Routes the commit held, offered to each matched peer.
	WithdrawalsQueued int                // Withdrawals the commit held, offered to each matched peer.
	RoutesAnnounced   int                // Sum of Peers[].RoutesAnnounced.
	RoutesWithdrawn   int                // Sum of Peers[].RoutesWithdrawn.
	UpdatesSent       int                // Sum of Peers[].UpdatesSent.
	EORSent           int                // Sum of Peers[].EORSent.
	EORRequested      bool               // The operator asked for an End-of-RIB.
	Families          []string           // Address families the commit touched.
	Peers             []PeerCommitResult // One row per matched peer, in the order the selector matched them.
}

// LargeCommunity is an alias for attribute.LargeCommunity (RFC 8092).
type LargeCommunity = attribute.LargeCommunity

// RouteSpec specifies a route for announcement.
// Supports optional BGP path attributes that override iBGP defaults.
//
// IMMUTABILITY: RouteSpec and Wire must not be mutated after being passed
// to any reactor method. The reactor stores shallow copies for efficiency;
// mutation would corrupt internal state.
type RouteSpec struct {
	Prefix  netip.Prefix
	NextHop RouteNextHop              // Explicit, self or per-peer default next-hop policy.
	Wire    *attribute.AttributesWire // Path attributes in wire format
}

// FlowSpecRoute specifies a FlowSpec route for announcement.
type FlowSpecRoute struct {
	Family       family.AFI      // family.AFIIPv4 or family.AFIIPv6
	DestPrefix   *netip.Prefix   // Destination prefix match
	SourcePrefix *netip.Prefix   // Source prefix match
	Protocols    []uint8         // IP protocol numbers
	Ports        []uint16        // Port numbers (src or dst)
	DestPorts    []uint16        // Destination ports
	SourcePorts  []uint16        // Source ports
	Actions      FlowSpecActions // Traffic actions
}

// FlowSpecActions specifies what to do with matching traffic.
//
// Each numeric action carries a companion flag, because zero is a value an
// operator can mean rather than the absence of one: RFC 8955 Section 7.1 gives a
// traffic-rate of 0 the meaning "discard all traffic for this flow", and DSCP 0
// is CS0. Reading the number alone dropped `then rate-limit 0` and `then mark 0`
// on the way to the wire, turning a discard rule into the default accept.
//
// The encoder emits an action when its flag is set OR its value is non-zero, so
// a caller that fills the value alone is still encoded and the flag only ever
// adds. That is the shape the flag exists for: it says "0 was asked for", which
// is the one thing the value cannot say.
type FlowSpecActions struct {
	Accept              bool   // Accept traffic (default)
	Discard             bool   // Drop traffic
	RateLimit           uint32 // Rate limit in bytes/sec
	RateLimitSet        bool   // A bytes/sec rate limit was requested, 0 included
	RateLimitPackets    uint32 // Rate limit in packets/sec
	RateLimitPacketsSet bool   // A packets/sec rate limit was requested, 0 included
	Redirect            string // Redirect target (RT or IP)
	MarkDSCP            uint8  // DSCP marking value
	MarkDSCPSet         bool   // A DSCP marking was requested, 0 (CS0) included
}

// VPLSRoute specifies a VPLS route for announcement.
type VPLSRoute struct {
	RD            string // Route distinguisher (e.g., "65000:100")
	VEBlockOffset uint16 // VE block offset
	VEBlockSize   uint16 // VE block size
	LabelBase     uint32 // Base MPLS label
	NextHop       netip.Addr
}

// L2VPNRoute specifies an L2VPN/EVPN route for announcement.
type L2VPNRoute struct {
	RouteType   string // "mac-ip", "ip-prefix", "multicast", "ethernet-segment", "ethernet-ad"
	RD          string // Route distinguisher
	EthernetTag uint32 // Ethernet Tag ID

	// For mac-ip (Type 2)
	MAC string     // MAC address (e.g., "00:11:22:33:44:55")
	IP  netip.Addr // Optional IP address
	ESI string     // Ethernet Segment Identifier

	// For ip-prefix (Type 5)
	Prefix  netip.Prefix // IP prefix
	Gateway netip.Addr   // Gateway IP

	// Labels
	Label1 uint32 // First MPLS label
	Label2 uint32 // Second MPLS label (optional)

	// Next-hop
	NextHop netip.Addr

	// Extended communities, including the route targets required for IMET.
	ExtCommunityBytes []byte
}

// L3VPNRoute specifies an L3VPN (MPLS VPN) route for announcement.
// Supports VPNv4 (AFI=1, SAFI=128) and VPNv6 (AFI=2, SAFI=128) per RFC 4364.
type L3VPNRoute struct {
	Prefix  netip.Prefix              // IP prefix
	NextHop netip.Addr                // Next-hop address
	RD      string                    // Route Distinguisher (e.g., "100:100" or "1.2.3.4:100")
	Labels  []uint32                  // MPLS label stack (supports multiple labels per RFC 3032)
	RT      string                    // Route Target (extended community, optional)
	Wire    *attribute.AttributesWire // Path attributes in wire format
}

// LabeledUnicastRoute specifies an MPLS labeled unicast route (SAFI 4).
// This is unicast routing with MPLS labels but without VPN semantics (no RD/RT).
// RFC 8277: Using BGP to Bind MPLS Labels to Address Prefixes.
// RFC 7911: ADD-PATH support via PathID field.
type LabeledUnicastRoute struct {
	Prefix  netip.Prefix              // IP prefix
	NextHop netip.Addr                // Next-hop address
	Labels  []uint32                  // MPLS label stack
	PathID  uint32                    // ADD-PATH path identifier (RFC 7911), 0 means not set
	Wire    *attribute.AttributesWire // Path attributes in wire format
}

// MUPRouteSpec specifies a MUP route for announcement (SAFI 85).
// Per draft-mpmz-bess-mup-safi for Mobile User Plane.
type MUPRouteSpec struct {
	RouteType    string                    // mup-isd, mup-dsd, mup-t1st, mup-t2st
	IsIPv6       bool                      // AFI: false=IPv4, true=IPv6
	Prefix       string                    // For ISD, T1ST (e.g., "10.0.1.0/24")
	Address      string                    // For DSD, T2ST (e.g., "10.0.0.1")
	RD           string                    // Route Distinguisher
	TEID         string                    // Tunnel Endpoint ID (for T1ST/T2ST)
	QFI          uint8                     // QoS Flow Identifier
	Endpoint     string                    // GTP endpoint address
	Source       string                    // Source address (optional)
	NextHop      string                    // Next-hop address (IPv6 for SRv6)
	ExtCommunity string                    // Extended communities (e.g., "[target:10:10]")
	PrefixSID    string                    // SRv6 Prefix SID (e.g., "l3-service 2001:db8::1 0x48 [64,24,16,0,0,0]")
	Wire         *attribute.AttributesWire // Path attributes in wire format
}

// NLRIGroup represents a group of NLRIs sharing the same attributes.
// Used by ParseUpdateText to capture attribute snapshots per NLRI section.
type NLRIGroup struct {
	Family       family.Family             // Address family (AFI/SAFI)
	Announce     []nlri.NLRI               // NLRIs to announce
	Withdraw     []nlri.NLRI               // NLRIs to withdraw
	Wire         *attribute.AttributesWire // Path attributes in wire format
	NextHop      RouteNextHop              // Explicit, self or per-peer default next-hop policy.
	WatchdogName string                    // Watchdog pool name for routes (empty = none)
	// OriginAS, when nonzero, originates the route as a virtual router with this
	// AS: the reactor synthesizes AS_PATH [OriginAS] for iBGP peers and prepends
	// the local AS for eBGP peers ([localAS, OriginAS]) -- the normal export
	// rule, unlike a verbatim `as-path`. Zero uses the legacy default (empty
	// iBGP / [localAS] eBGP). Set by the `origin-as` update-text token.
	OriginAS uint32
	// RestoreConfigured is the `restore-configured` update-text keyword, carried
	// onto the withdrawal batch (NLRIBatch.RestoreConfigured).
	RestoreConfigured bool
	// AllowASSet marks an announcement whose AS_PATH carries an AS_SET segment
	// originated by a verified `ze exabgp plugin` process under RFC 9774 Section 3.
	// Internal-only; never decoded from operator or external-plugin wire metadata.
	AllowASSet bool
	// Report, when not nil, is filled with what the withdrawal of this group came
	// to at each matched peer. DispatchNLRIGroups carries it onto the withdrawal
	// batch (NLRIBatch.Report). An announcement does not fill it.
	Report *PeerReport `json:"-"`
}

// UpdateTextResult is the parsed result of an update text command.
type UpdateTextResult struct {
	Groups       []NLRIGroup
	WatchdogName string
	EORFamilies  []family.Family // EOR markers to send (RFC 4724)
}

// SentOwnerMessageMeta carries an exact sent-advertisement receipt through
// in-process and JSON plugin dispatch. The value MUST be a decimal string so
// JSON number decoding cannot round a uint64 message identifier.
const SentOwnerMessageMeta = "sent-owner-message"

// The export input of a replayed advertisement, carried beside the sent block
// the replay command restates (docs/architecture/api/process-protocol.md,
// "Update-route command and admission results"). bgp-rib sends them on a
// replay of a held route whose sent event recorded an input; the engine
// refuses a partial or malformed set and a set on a command that is not a
// replay under a sent receipt. They choose the bytes export policy reads and
// confer no write authority.
const (
	// PrePolicyRailMeta is the producer that judged the first send, the string
	// wireu.PrePolicyRail.String answers ("announce" or "forward").
	PrePolicyRailMeta = "pre-policy-rail"
	// PrePolicyASN4Meta is the input's AS_PATH width, a bool, false included.
	PrePolicyASN4Meta = "pre-policy-asn4"
	// PrePolicyAttributesMeta is the hex of the input path attributes,
	// MP_REACH_NLRI and MP_UNREACH_NLRI excluded. A replay always carries it:
	// the empty string is an empty input block.
	PrePolicyAttributesMeta = "pre-policy-attributes"
	// PrePolicyMPNextHopMeta is the hex of the input MP_REACH_NLRI's AFI,
	// SAFI, next-hop length and next-hop octets. Absent for a legacy section.
	PrePolicyMPNextHopMeta = "pre-policy-mp-next-hop"
	// PrePolicyMetaMeta is the object of registered policy metadata the first
	// send's export policy read. Absent when the route carried none.
	PrePolicyMetaMeta = "pre-policy-meta"
)

// ReplayEORMeta marks an `update text ... eor` as the End-of-RIB closing a
// plugin's replay of the initial routing update (the route server's and the
// route reflector's). The value is the bool true. The engine then treats the
// marker as an automatic one (BGPReactor.AnnounceReplayEOR): it sends it only
// when the session has not already claimed the family's End-of-RIB, the
// session's initial sync no longer owes its own, and the peer has no
// `behavior { manual-eor true }`. Without it the marker goes out every time it
// is asked for (BGPReactor.AnnounceEOR).
const ReplayEORMeta = "replay-eor"

// Initial replay receipts are issued by the peer-up state event. They are not
// interchangeable with an ordinary same-session sent replay expectation.
const (
	InitialReplayMeta      = "initial-replay"
	InitialLocalMeta       = "initial-local"
	InitialSourcePeerMeta  = "initial-source-peer"
	InitialSourceIDMeta    = "initial-source-id"
	InitialSourceOwnerMeta = "initial-source-owner"
	InitialSourcePathMeta  = "initial-source-path"
	// InitialSourceMessageMeta carries the received message ID of the source
	// route a forwarded initial replay restates (the ribOut entry's
	// SourceMessageID), so the destination's Adj-RIB-Out entry names the
	// revision it holds and a later election of that revision writes nothing.
	InitialSourceMessageMeta = "initial-source-message"
	SentPathSourcesMeta      = "sent-path-sources"
	SourceConnectionMeta     = "source-connection-id"
	SourceOwnerMeta          = "source-owner"
	SourceLocalMeta          = "source-local"
	ConfigStaticMeta         = "config-static"
	NextHopSelfMeta          = "next-hop-self"
	SelectedMeta             = "selected"
	DirectOriginMeta         = "direct-origin"
)

// A replay of a held received route names the received revision it restates,
// beside the export input (pre-policy-*). The engine checks every member
// against the source session it issued, so none of them grants a write
// (docs/architecture/api/process-protocol.md, "Update-route command and
// admission results"). The source owner and connection travel under
// SourceOwnerMeta and SourceConnectionMeta, as they do on the sent event.
const (
	ReplaySourcePeerMeta    = "source-peer"
	ReplaySourceMessageMeta = "source-message-id"
	ReplaySourcePathMeta    = "source-path-id"
)

// ReplaySource is the received revision a forward-rail replay restates: the
// source peer and its stable owner, the physical connection the route was
// received on, the received message, and the RFC 7911 Path Identifier the
// source used when AddPath is true. The zero value names no source.
//
// It is provenance the engine verifies, never authority: the engine resolves
// the source session it issued for Owner and ConnectionID and refuses the
// replay when it holds none or when Peer disagrees with it.
type ReplaySource struct {
	Peer         string
	Owner        uint64
	ConnectionID uint64
	Message      uint64
	Path         uint32
	AddPath      bool
}

// Named reports whether the source carries every member a replay needs. Path
// and AddPath are not among them: a source without ADD-PATH has neither.
func (s ReplaySource) Named() bool {
	if s.Peer == "" {
		return false
	}
	if s.Owner == 0 {
		return false
	}
	if s.ConnectionID == 0 {
		return false
	}
	return s.Message != 0
}

// RecoveryWriteMeta marks the sent event of a recovery write: a survivor that
// bgp-rib's own recovery lookup elected. bgp-rib's sent projection checks such
// an entry against the source's received inventory, because a lifecycle purge
// can remove the survivor between the lookup and the write
// (docs/architecture/plugin/rib-storage-design.md). The value is ignored.
const RecoveryWriteMeta = "recovery-write"

// Replay transaction control metadata keys carried on session-bound
// update-route requests. IDs and cuts use lossless decimal strings; candidate
// and native key bytes use canonical lowercase hex.
const (
	ReplayActionMeta        = "replay-action"
	ReplayTxMeta            = "replay-tx"
	ReplayCutMeta           = "replay-cut"
	ReplayDenialReceiptMeta = "replay-denial-receipt"
	ReplayDigestMeta        = "replay-digest"
	ReplayCandidateMeta     = "replay-candidate"
	ReplayFamilyMeta        = "replay-family"
	ReplayKeyNLRIMeta       = "replay-key-nlri"
	ReplayStaleLevelMeta    = "replay-stale-level"
	ReplayExcludedOwnerMeta = "replay-excluded-owner"
	ReplayConfiguredKeyMeta = "replay-configured-key"
	// ReplayLeaveToElectionMeta is the bool true on the offer of a long-lived stale
	// route outside every refresh (request bgp rib source readvertise). It lets the
	// engine leave the route to an election, which can choose a fresh one. A refresh
	// MUST NOT set it: an election writes nothing when the destination holds the
	// answer, and the destination would remove that route at the EoRR.
	ReplayLeaveToElectionMeta = "replay-leave-to-election"
)

// MetaReplayDrain is the wire and metadata value of meta["replay"] that marks a
// graceful-shutdown drain re-advertisement.
const MetaReplayDrain = "drain"

// ReconcileMeta marks a held Adj-RIB-Out replay issued for committed
// export-policy reconciliation (request bgp rib reconcile-export-local). The
// value is the bool true. Carried alongside meta["replay"] == true and
// SentOwnerMessageMeta, it tells the reactor's adjOut ownership boundary to
// suppress unchanged local wire signatures (RFC 4271 Section 9.2) while
// withdrawing genuine policy denials (RFC 4271 Section 9.1.3). Absent on normal
// RFC 2918 refreshes so those continue forcing re-advertisement.
const ReconcileMeta = "reconcile"

// ReplayKind distinguishes why an announce batch re-advertises a route the
// destination peer may already hold. Zero is an ordinary announcement.
type ReplayKind uint8

const (
	// ReplayNone is an ordinary announcement, not a replay.
	ReplayNone ReplayKind = iota
	// ReplayRefresh is a route-refresh or operator-triggered Adj-RIB-Out replay
	// (meta["replay"] == true).
	ReplayRefresh
	// ReplayDrain is a graceful-shutdown Adj-RIB-Out drain replay
	// (meta["replay"] == "drain").
	ReplayDrain
)

// IsReplay reports whether k re-advertises an existing Adj-RIB-Out entry.
func (k ReplayKind) IsReplay() bool {
	return k != ReplayNone
}

// MetaValue returns the value to place under meta["replay"], or nil for
// ReplayNone.
func (k ReplayKind) MetaValue() any {
	switch k {
	case ReplayNone:
		return nil
	case ReplayRefresh:
		return true
	case ReplayDrain:
		return MetaReplayDrain
	default:
		panic("BUG: unhandled ReplayKind")
	}
}

// ReplayKindFromMetaValue decodes a meta["replay"] value. It accepts bool
// (false -> ReplayNone, true -> ReplayRefresh), the string "drain"
// (-> ReplayDrain), and ReplayKind directly. Any other value returns ok false.
func ReplayKindFromMetaValue(v any) (ReplayKind, bool) {
	switch val := v.(type) {
	case bool:
		if val {
			return ReplayRefresh, true
		}
		return ReplayNone, true
	case string:
		if val == MetaReplayDrain {
			return ReplayDrain, true
		}
		return ReplayNone, false
	case ReplayKind:
		switch val {
		case ReplayNone, ReplayRefresh, ReplayDrain:
			return val, true
		default:
			return ReplayNone, false
		}
	default:
		return ReplayNone, false
	}
}

// ReplayAction names one session-bound replay transaction control verb.
// Zero means an ordinary route command, not a replay transaction control.
type ReplayAction uint8

const (
	ReplayActionNone ReplayAction = iota
	ReplayActionRenew
	ReplayActionOffer
	ReplayActionCommit
	ReplayActionStatus
	ReplayActionCancel
	ReplayActionAck
)

// ReplayControl carries validated session-bound replay transaction control
// parameters decoded from CommandContext.Meta.
type ReplayControl struct {
	Action        ReplayAction
	TxID          uint64
	Cut           uint64
	HasCut        bool
	DenialReceipt string
	Digest        string
	Candidate     []byte
	Family        family.Family
	HasFamily     bool
	KeyNLRI       []byte
	StaleLevel    uint8
	ExcludedOwner string
	ConfiguredKey bool
	// LeaveToElection is ReplayLeaveToElectionMeta.
	LeaveToElection bool
}

// NLRIBatch represents a batch of NLRIs with shared attributes.
// Used for efficient UPDATE message generation - reactor builds wire format
// and splits into multiple messages if exceeding peer's max size.
// RFC 4271 Section 4.3: UPDATE Message Format.
// RFC 4760: MP_REACH_NLRI/MP_UNREACH_NLRI for non-IPv4-unicast families.
type NLRIBatch struct {
	// OriginOwner is an engine-captured original producer incarnation. It is
	// internal authority, never decoded from API metadata or wire input. Stored
	// tagged/lifetime batches retain it for exact later source withdrawal.
	OriginOwner plugin.SelectedOwner `json:"-"`
	// OriginRetirement belongs only to a genuine accepted timer/tag entry.
	// It carries no wire input and cannot be supplied by request metadata.
	OriginRetirement *plugin.OriginRetirement `json:"-"`
	NLRIs            []nlri.NLRI              // NLRIs to announce or withdraw
	// Report, when set, is told what each peer took of a withdrawal. An
	// announcement does not fill it. In-process only.
	Report *PeerReport `json:"-"`
	// RecoverySource marks source-DOWN reconciliation; zero source means
	// ordinary API withdrawal. The RIB supplies replacement selection, and the
	// writer owes a key only where the source's ended session owns it.
	RecoverySource netip.Addr
	// NextHop is the next-hop policy. An announce resolves it per destination
	// peer; a withdraw reads an EXPLICIT address only, to restate it as the RFC
	// 4271 Section 5.1.3 NEXT_HOP attribute where the family carries one.
	NextHop           RouteNextHop
	InitialSourcePeer string
	// Attrs and Wire are the attribute block the caller named, and a withdraw
	// carries them exactly as an announce does. RFC 4760 Section 4: "An UPDATE
	// message that contains the MP_UNREACH_NLRI is not required to carry any
	// other path attributes", so a caller that names none is sent a bare
	// MP_UNREACH_NLRI and a caller that names some is sent them.
	Attrs *attribute.Builder        // Attribute builder (for new routes)
	Wire  *attribute.AttributesWire // Wire passthrough (for forwarding)
	// PrePolicy is the export input of the held advertisement a replay
	// restates, decoded from the pre-policy-* request metadata. The zero value
	// records no input. A recorded one always holds its bytes: AttributesDistinct
	// is true and Attributes is non-nil, empty for an empty input block. Wire
	// stays the sent view. RFC 2918 Section 4: "the BGP speaker shall
	// re-advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in
	// the message, based on its outbound route filtering policy", so the rail
	// that runs the whole export chain reads PrePolicy, never its own output.
	PrePolicy wireu.PrePolicyInput
	// PrePolicyMeta is the registered policy metadata the first send's export
	// policy read (pre-policy-meta), nil when the route carried none. A JSON
	// transport delivers an octet as float64.
	PrePolicyMeta map[string]any
	// ReplaySource names the received revision a forward-rail replay restates
	// (PrePolicy.Rail is wireu.PrePolicyRailForward). The zero value on such a
	// replay withholds it: the engine relays a received route only under the
	// source session it can verify.
	ReplaySource        ReplaySource
	RecoverySourceOwner uint64 // original configured Peer; address is metadata
	// RecoveryGeneration is the forward generation (reactor Peer.forwardGeneration)
	// of the source session whose end the departure answers, as the peer-down
	// event carried it (session-generation). The writer owes only keys the
	// source owns through that session or an older one, so a departure queued
	// behind a reconnect never owes a newer session's route, which graceful
	// restart may retain. Set exactly when RecoverySource is; never zero there.
	RecoveryGeneration uint64
	// SentOwnerMessage fences automatic sent replay and cleanup against the
	// exact advertisement captured by the RIB before dispatch. A replacement
	// owner or destination session MUST NOT inherit that operation.
	SentOwnerMessage uint64
	// DestinationOwner optionally restricts an internal replay/lifecycle write
	// to its captured configured Peer. Ordinary operator commands leave zero.
	DestinationOwner uint64
	// InitialReplay authorizes intentional peer-up replay on precisely the
	// session whose state event issued this receipt. Exactly one origin form
	// is required: explicit local, or the captured stable source and path.
	InitialReplay      uint64
	InitialSourceOwner uint64
	// InitialSourceMessage is the source route's received message ID. A
	// forwarded initial replay MUST carry it; a local one MUST NOT.
	InitialSourceMessage uint64
	// SourcePolicyEpoch retains original received admission on initial replay.
	// Local-origin batches carry zero; received provenance never falls back to current.
	SourcePolicyEpoch uint64
	// OriginAdmissionID is an opaque accepted record, never source authority.
	// It MUST remain bound to OriginOwner across queued operation drains.
	OriginAdmissionID uint64
	InitialSourceID   uint32
	InitialSourcePath uint32
	// OriginAS, when nonzero, originates the route as a virtual router with this
	// AS: AS_PATH is [OriginAS] to iBGP peers and [localAS, OriginAS] to eBGP
	// peers (normal export prepend). Distinct from a verbatim `as-path` (route
	// server transparency). Zero uses the legacy default AS_PATH synthesis.
	OriginAS uint32
	Family   family.Family // AFI/SAFI for all NLRIs
	// RestoreConfigured gives back a configured route: a withdrawn NLRI that
	// the peer's static config also announces is not withdrawn, the configured
	// route is sent in its place. It is ExaBGP's withdraw_owner, which the
	// ExaBGP bridge asks for when a script that replaced a configured route
	// exits (docs/architecture/exabgp-bridge.md). Withdrawals only.
	RestoreConfigured    bool
	InitialLocal         bool
	InitialSourceAddPath bool
	// AllowASSet exempts this batch's wire write from the RFC 9774 Section 3
	// AS_SET send guard. Set only from a verified `ze exabgp plugin` origination;
	// internal authority, never decoded from API metadata or wire input.
	AllowASSet bool `json:"-"`
	// Reconcile marks a held local Adj-RIB-Out replay issued for committed
	// export-policy reconciliation (meta["reconcile"] == true alongside
	// ReplayRefresh and SentOwnerMessage). Unlike an RFC 2918 refresh that
	// forces wire re-advertisement, Reconcile permits the reactor's adjOut
	// ownership boundary to suppress unchanged local wire signatures
	// (RFC 4271 Section 9.2) while withdrawing genuine policy denials
	// (RFC 4271 Section 9.1.3).
	Reconcile bool
	// Stale is the LLGR stale level (RFC 9494) carried from the RIB
	// readvertise producer (meta["stale"]). When >0, AnnounceNLRIBatch runs the
	// registered readvertise egress filters per destination peer so stale routes
	// are kept+marked for LLGR-capable peers, depreferenced for non-LLGR iBGP
	// peers, and converted to withdrawals for non-LLGR eBGP peers. Zero (the
	// common case) takes the unchanged grouped announce path.
	Stale uint8
	// ReplayControl carries validated session-bound replay transaction control
	// parameters (renew, offer, commit, status, cancel, ack). Zero Action
	// leaves ordinary announce/refresh behavior unchanged.
	ReplayControl ReplayControl
	// ReplayFilters is set on the offer of a refresh alone. The engine then waits
	// for one plugin's filter that does not answer and for no other, and records
	// there which route no filter judged. Nil asks every filter.
	ReplayFilters *ReplayFilters `json:"-"`
	// Replay marks a batch that RE-ADVERTISES what a peer was already sent, so
	// the destination peer's Adj-RIB-Out must not suppress it. ReplayRefresh is
	// set by the RIB plugin's resend rail (clear bgp rib out and RFC 2918
	// Section 3 route refresh); ReplayDrain is set by the graceful-shutdown
	// drain replay so the reactor applies drain withholding and counters.
	//
	// A peer-up replay does NOT need it: a session teardown empties the
	// Adj-RIB-Out (Peer.clearEncodingContexts), so the new session's table
	// suppresses nothing.
	Replay ReplayKind
}

// RIBStatsInfo holds RIB statistics for Adj-RIB-In and Adj-RIB-Out.
// Moved from internal/plugin/types.go — this is a BGP-specific type.
type RIBStatsInfo struct {
	InPeerCount   int `json:"in-peer-count"`
	InRouteCount  int `json:"in-route-count"`
	OutPending    int `json:"out-pending"`
	OutWithdrawls int `json:"out-withdrawals"`
	OutSent       int `json:"out-sent"`
}
