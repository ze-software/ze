// Design: docs/architecture/api/process-protocol.md -- system-RIB event types
// Related: ../route_view_output.go -- routeViewAuthority.publish and routeViewOutput.withdraw emit BestChange on the daemon's bus; format must stay in sync

// Package events defines event constants and typed event handles for the
// system RIB plugin.
package events

import (
	"encoding/json"
	"net/netip"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"

	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/routetype"
)

// Namespace is the event namespace for the system RIB plugin.
const Namespace = "system-rib"

// System-RIB event and message types.
const (
	EventBestChange     = "best-change"     // sysrib published a system-wide best change
	EventReplayRequest  = "replay-request"  // downstream consumer asking sysrib to replay
	EventReplayComplete = "replay-complete" // sysrib finished emitting every replay batch for a token
	EventRouteInstall   = "route-install"   // plugin installing or removing a route in the system Loc-RIB
	EventRouteMetrics   = "route-metrics"   // plugin querying route metrics from the system Loc-RIB
)

// RouteType identifies the forwarding action for a FIB entry. It is an alias
// on the core definition, not a second one. The Loc-RIB Path and the BGP
// best-path change carry the same value from the producing protocol, and both
// live on the core tier, where this package is unreachable. The alias keeps
// every FIB backend spelling it as sysribevents.RouteType.
type RouteType = routetype.Type

// The forwarding actions, re-exported so the FIB backends keep their existing
// spelling. Each is the core constant, not a copy.
const (
	RouteTypeUnicast     = routetype.Unicast
	RouteTypeBlackhole   = routetype.Blackhole
	RouteTypeUnreachable = routetype.Unreachable
	RouteTypeProhibit    = routetype.Prohibit
)

// ErrNoTable is why a FIB writer refuses an entry whose TableID is zero. The
// system RIB names a table on every entry, so another plugin sent it.
var ErrNoTable = opererr.New("the route change names no route table",
	`a route belongs to exactly one table and Ze does not guess it, so the external plugin that publishes the route `+
		`must send "table-id", 254 for the main table`,
	"ze show plugin list")

// ECMPPath is a single next-hop within an ECMP group.
//
// Interface is the outgoing device name, empty when NextHop alone names the
// target. A learned adjacency can name its device without sharing an IP subnet.
// The FIB plugin resolves the name to a kernel ifindex or a VPP sw_if_index.
//
// Weight is this member's share of the group. Zero means the producer states no
// weight and every member shares equally, which is what a protocol-learned
// group carries.
type ECMPPath struct {
	NextHop   netip.Addr `json:"next-hop"`
	Interface string     `json:"interface,omitempty"`
	OnLink    bool       `json:"on-link,omitempty"`
	Weight    uint8      `json:"weight,omitempty"`
	Labels    []uint32   `json:"labels,omitempty"`
	// NextHopTableID is the table NextHop was looked up in, when that is not
	// the entry's own table. Zero means the entry's own.
	NextHopTableID uint32 `json:"next-hop-table-id,omitempty"`
}

// MaxECMPPaths is the maximum number of paths in an ECMP group.
const MaxECMPPaths = 128

// BestChangeEntry is one per-prefix entry in a BestChangeBatch. Action is the
// typed wire token; JSON serializes as "add"/"update"/"withdraw" via
// RouteAction.MarshalText, so FIB consumers that already parse the JSON form
// keep working unchanged.
type BestChangeEntry struct {
	Action  routeaction.Action `json:"action"`
	Prefix  netip.Prefix       `json:"prefix"`
	NextHop netip.Addr         `json:"next-hop,omitzero"`
	// Interface is the outgoing device for NextHop and Weight is NextHop's share
	// of the multipath group ECMPPaths completes. OnLink states that the
	// gateway is directly reachable on Interface even outside its IP subnet.
	// A device-only route leaves NextHop invalid and names its device here.
	Interface string   `json:"interface,omitempty"`
	OnLink    bool     `json:"on-link,omitempty"`
	Weight    uint8    `json:"weight,omitempty"`
	Protocol  string   `json:"protocol"`
	Labels    []uint32 `json:"labels,omitempty"`
	// PathMTU is the minimum downstream frame payload MTU carried by an
	// ingress tunnel route (such as an RSVP-TE ingress LSP), including any
	// imposed label stack. Zero means unset (use the output device MTU).
	PathMTU   uint32    `json:"path-mtu,omitempty"`
	RouteType RouteType `json:"route-type,omitempty"`
	// Distance is the winning route's resolved administrative distance
	// (1..255 for Ze-programmed routes). fib-kernel writes it as Linux's
	// RTA_PRIORITY so Ze routes rank by distance and coexist with external
	// defaults at metric 0 (IPv4) or 1024 (IPv6).
	Distance uint8  `json:"distance,omitempty"`
	Metric   uint32 `json:"metric,omitempty"`
	// TableID is the table the route is in: 254 for the main table, or the
	// table of a network instance. The system RIB names it on every entry, a
	// withdrawal included: one prefix in two tables is two routes, and a route
	// that leaves a table is withdrawn from that table. Zero names no table: a
	// FIB writer refuses the entry (ErrNoTable), and so does the daemon.
	TableID uint32 `json:"table-id,omitempty"`
	// NextHopTableID is the table NextHop was looked up in, when that is not
	// TableID. Zero means TableID.
	NextHopTableID uint32 `json:"next-hop-table-id,omitempty"`

	SRv6SID   netip.Addr `json:"srv6-sid,omitzero"`
	ECMPPaths []ECMPPath `json:"ecmp-paths,omitempty"`
	// Backup carries pre-computed fast-reroute backup next-hop(s) (an IP FRR
	// alternate + optional MPLS repair label stack), DISTINCT from ECMPPaths
	// (which load-share). fib-kernel does not program it: Linux has no standby
	// multipath member, so the kernel gets the primary path(s) alone and the
	// backup is not used on a primary link failure.
	Backup []ECMPPath `json:"backup,omitempty"`
}

// BestChangeBatch is the payload of (system-rib, best-change). One batch is
// emitted per family. IsReplay() distinguishes full-table replay from
// incremental changes.
type BestChangeBatch struct {
	Family family.Family `json:"family"`
	// ReplayID is the replay correlation token echoed from the replay request.
	// For this broadcast hop it is 0 (incremental) or replay.Broadcast
	// (full-table replay). It is the single source of truth for the replay
	// marker; the historical `replay` boolean wire tag is derived from it in
	// MarshalJSON, so external FIB plugin processes see an unchanged JSON
	// contract while in-process code has no second field to keep consistent.
	ReplayID uint64            `json:"-"`
	Changes  []BestChangeEntry `json:"changes"`
}

// EventNetworkInstance implements events.InstancePayload. A batch holds the
// changes of every route table in the one order a FIB writer can apply, because
// a route of one table can resolve in another. So it belongs to no single
// instance, and an endpoint pinned to one does not receive it.
func (*BestChangeBatch) EventNetworkInstance() (instance string, confined bool) {
	return "", false
}

// IsReplay reports whether this batch is a full-table replay (nonzero token)
// rather than an incremental change, via the shared replay predicate.
func (b *BestChangeBatch) IsReplay() bool { return replay.IsReplay(b.ReplayID) }

// MarshalJSON preserves the historical `replay` boolean wire tag (external FIB
// plugin processes decode it) while keeping ReplayID as the single source of
// truth: `replay` is emitted only for a replay batch and omitted otherwise.
// The `alias` type strips the method set so json.Marshal does not recurse.
func (b *BestChangeBatch) MarshalJSON() ([]byte, error) {
	type alias BestChangeBatch
	return json.Marshal(struct {
		*alias
		Replay bool `json:"replay,omitempty"`
	}{alias: (*alias)(b), Replay: b.IsReplay()})
}

// UnmarshalJSON maps the historical `replay` boolean back onto the token so a
// decoded batch reports IsReplay() correctly (round-trip symmetry with
// MarshalJSON). A true `replay` decodes to the broadcast token.
func (b *BestChangeBatch) UnmarshalJSON(data []byte) error {
	type alias BestChangeBatch
	aux := struct {
		*alias
		Replay bool `json:"replay,omitempty"`
	}{alias: (*alias)(b)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if aux.Replay {
		b.ReplayID = replay.Broadcast
	}
	return nil
}

// BestChange is the typed handle for (system-rib, best-change). FIB
// consumers (fibkernel, fibvpp, fibp4) subscribe via this handle.
var BestChange = events.Register[*BestChangeBatch](Namespace, EventBestChange)

// ReplayRequest is the typed handle for (system-rib, replay-request). It
// carries the shared replay.Request; FIB backends emit replay.Broadcast or a
// per-writer non-zero token to request a full-table replay.
var ReplayRequest = events.Register[*replay.Request](Namespace, EventReplayRequest)

var replayTokens atomic.Uint64

// NewReplayToken answers the token of one targeted ReplayRequest. Every FIB
// writer in the daemon MUST take its tokens here: ReplayComplete reaches all of
// them, and two writers that count apart would draw the same token and take each
// other's answer. Safe for concurrent use.
func NewReplayToken() uint64 {
	for {
		token := replayTokens.Add(1)
		if !replay.IsReplay(token) {
			continue
		}
		if token != replay.Broadcast {
			return token
		}
	}
}

// ReplayComplete is the typed handle for (system-rib, replay-complete). sysrib
// emits it through route-view-publish after every batch for a replay pass has
// been acknowledged, carrying the requester's non-zero token (including on an
// empty table).
var ReplayComplete = events.Register[*replay.Request](Namespace, EventReplayComplete)
