// Design: docs/architecture/api/process-protocol.md -- BGP-RIB event types
// RFC: standards/rfc/short/rfc7999.md -- Section 2, the discard action RouteType carries
// Related: ../../../component/bgp/plugins/rib/rib_bestchange.go -- publishes BestChange; format must stay in sync
// Related: ../../rib/routetype/routetype.go -- the forwarding actions RouteType names

// Package ribevents defines the (bgp-rib, ...) event constants and typed event
// handles: the best-path change contract between the BGP RIB and everything
// downstream of it.
//
// Engine-side producers and consumers use the typed handles (BestChange,
// ReplayRequest, ReplayComplete). External plugin processes receive JSON
// marshaling of the same types; json tags on the payload struct are the
// contract with them.
//
// It lives in internal/core because observation consumers such as flow-export
// enrich flows from best-change batches and must keep compiling when the BGP
// engine is compiled out
// (//go:build ze_bgp). Only the producer (internal/component/bgp/plugins/rib)
// is gated; with the engine absent nothing emits on the handle and the
// subscribers simply never fire.
package ribevents

import (
	"encoding/json"
	"net/netip"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/nexthop"
	"github.com/ze-software/ze/internal/core/rib/routetype"
)

func normalizeNetworkInstance(instance string) string {
	if instance == "" {
		return ""
	}
	if instance == networkinstance.DefaultName {
		return ""
	}
	return instance
}

// Namespace is the event namespace for the BGP RIB plugin.
const Namespace = "bgp-rib"

// RIB event types. These constants remain so code that still references
// them by name (external plugin authors, registries) keeps compiling.
const (
	EventCache             = "cache"
	EventRoute             = "route"
	EventBestChange        = "best-change"        // protocol RIB published a best-path change
	EventReplayRequest     = "replay-request"     // downstream consumer asking for full table replay
	EventReplayComplete    = "replay-complete"    // protocol RIB finished emitting every replay batch for a token
	EventSelectionDeferred = "selection-deferred" // RFC 4724 Section 4.1 selection deferral armed
	EventSelectionComplete = "selection-complete" // RFC 4724 Section 4.1 deferred route selection finished
	// EventFamilySelectionComplete says one address family finished (RFC 4724 Section 4.1).
	EventFamilySelectionComplete = "family-selection-complete"
)

// SelectionReleaseMargin is how much later than the longest deferral bound of a
// start a reader gives up on a selection that was never announced. bgp-rib
// releases at the bound, and its release and what it publishes come first. The
// start hook of BGP and SelectionDeferredEvent both add it.
const SelectionReleaseMargin = 30 * time.Second

// SelectionDeferredEvent signals that a network instance waits for the RFC 4724
// Section 4.1 route selection, its own or that of an instance that feeds it.
// MaxDelay is the longest bound of every instance at this start of BGP, plus
// SelectionReleaseMargin. Downstream FIB writers extend their stale-route sweep
// deadline past MaxDelay so preserved forwarding entries are not deleted before
// BGP selects routes.
type SelectionDeferredEvent struct {
	NetworkInstance string        `json:"network-instance,omitempty"`
	MaxDelay        time.Duration `json:"max_delay"`
}

// SelectionCompleteEvent signals that the BGP RIB finished RFC 4724 Section 4.1
// deferred route selection across all families and published its selected routes,
// so downstream FIB writers can now sweep any remaining unrefreshed stale routes.
type SelectionCompleteEvent struct {
	NetworkInstance string `json:"network-instance,omitempty"`
}

// FamilySelectionCompleteEvent signals that the BGP RIB finished RFC 4724
// Section 4.1 deferred route selection for one address family of one network
// instance and published the routes it selected. A route of Family that the
// daemon kept from the previous run, and that BGP did not select again, is no
// longer owed. It precedes the SelectionCompleteEvent of its instance.
type FamilySelectionCompleteEvent struct {
	NetworkInstance string        `json:"network-instance,omitempty"`
	Family          family.Family `json:"family"`
}

// SelectionDeferred is the typed EventBus handle for EventSelectionDeferred.
var SelectionDeferred = events.Register[*SelectionDeferredEvent](Namespace, EventSelectionDeferred)

// SelectionComplete is the typed EventBus handle for EventSelectionComplete.
var SelectionComplete = events.Register[*SelectionCompleteEvent](Namespace, EventSelectionComplete)

// FamilySelectionComplete is the typed EventBus handle for
// EventFamilySelectionComplete.
var FamilySelectionComplete = events.Register[*FamilySelectionCompleteEvent](Namespace, EventFamilySelectionComplete)

// selectionDeferrals holds the active RFC 4724 Section 4.1
// Selection_Deferral_Timer upper bound per normalized network instance ("" for
// default) while BGP defers its route selection. BGP's start hook records it
// before any plugin runs, because a downstream FIB writer starts its sweep before
// the bounds are decided and before bgp-rib can send its event.
var (
	selectionDeferralsMu sync.RWMutex
	selectionDeferrals   = make(map[string]time.Duration)
)

// NoteSelectionDeferred records that BGP defers its RFC 4724 Section 4.1 route
// selection in the default network instance, and that a reader has to wait for
// maxDelay at most.
func NoteSelectionDeferred(maxDelay time.Duration) {
	NoteSelectionDeferredInInstance("", maxDelay)
}

// NoteSelectionDeferredInInstance records the same for instance ("" or "default"
// normalizes to default). maxDelay includes SelectionReleaseMargin.
func NoteSelectionDeferredInInstance(instance string, maxDelay time.Duration) {
	norm := normalizeNetworkInstance(instance)
	selectionDeferralsMu.Lock()
	defer selectionDeferralsMu.Unlock()
	if maxDelay <= 0 {
		delete(selectionDeferrals, norm)
		return
	}
	selectionDeferrals[norm] = maxDelay
}

// ClearSelectionDeferred clears the active RFC 4724 Section 4.1 selection
// deferral state for the default network instance once deferred route
// selection completes or stops.
func ClearSelectionDeferred() {
	ClearSelectionDeferredInInstance("")
}

// ClearSelectionDeferredInInstance clears the active RFC 4724 Section 4.1
// selection deferral state for instance.
func ClearSelectionDeferredInInstance(instance string) {
	norm := normalizeNetworkInstance(instance)
	selectionDeferralsMu.Lock()
	defer selectionDeferralsMu.Unlock()
	delete(selectionDeferrals, norm)
}

// ActiveSelectionDeferral returns the active RFC 4724 Section 4.1
// Selection_Deferral_Timer duration for the default network instance if
// bgp-rib is currently deferring route selection, or 0 if no deferral is active.
func ActiveSelectionDeferral() time.Duration {
	return ActiveSelectionDeferralInInstance("")
}

// ActiveSelectionDeferralInInstance returns the active RFC 4724 Section 4.1
// Selection_Deferral_Timer duration for instance, or 0 if no deferral is active.
func ActiveSelectionDeferralInInstance(instance string) time.Duration {
	norm := normalizeNetworkInstance(instance)
	selectionDeferralsMu.RLock()
	defer selectionDeferralsMu.RUnlock()
	return selectionDeferrals[norm]
}

// BestChangeAction values for BestChangeEntry.Action. Aliases on the typed
// routeaction.Action so consumers that already imported these names keep
// compiling. Wire form ("add"/"update"/"withdraw") is preserved via
// RouteAction.MarshalText.
const (
	BestChangeAdd      = routeaction.Add
	BestChangeUpdate   = routeaction.Update
	BestChangeWithdraw = routeaction.Withdraw
)

// BestChangeEntry is one per-route entry in a BestChangeBatch. Json tags
// define the wire format delivered to external plugin processes. The route is
// named by Prefix for a CIDR family and by NLRI for every other one; see the
// NLRI field below.
//
// AddPath flags whether the entry came from an ADD-PATH-negotiated family
// (RFC 7911). Consumers MUST read AddPath before interpreting PathID --
// PathID=0 is a valid identifier under ADD-PATH, and the `omitempty` tag
// elides it from JSON, so without AddPath the subscriber cannot tell
// "non-ADD-PATH" from "ADD-PATH with pathID=0". AddPath is always emitted
// for ADD-PATH entries (including pathID=0) and omitted for everything
// else.
type BestChangeEntry struct {
	Action routeaction.Action `json:"action"`
	Prefix netip.Prefix       `json:"prefix"`
	// NLRI carries the wire bytes that identify the route for a family whose
	// NLRI is not a CIDR prefix: VPN (RFC 4364, RFC 4659), EVPN (RFC 7432),
	// MVPN (RFC 6514), MUP, flowspec (RFC 8955), VPLS (RFC 4761) and BGP-LS
	// (RFC 9552). Each of those NLRIs puts a label stack, a Route Distinguisher
	// or a route type ahead of any address, so no netip.Prefix names it and
	// Prefix stays zero. NLRI is the same key the Adj-RIB-In stores the route
	// under, framed as the WINNING path's session sent it: under ADD-PATH it
	// leads with that path's 4-byte path-id, and AddPath and PathID then say so,
	// because the RIB elects one best per route whatever framing each path
	// arrived in (RFC 7911 Section 2), so the framing follows the winner.
	//
	// A CIDR family (IPv4/IPv6 unicast, multicast and labeled unicast) leaves
	// NLRI nil and names the route in Prefix. A consumer that installs routes
	// MUST read Prefix and skip an entry that has none: such an entry names a
	// route the consumer holds no key for.
	NLRI    []byte     `json:"nlri,omitempty"`
	AddPath bool       `json:"add-path,omitempty"`
	PathID  uint32     `json:"path-id,omitempty"`
	NextHop netip.Addr `json:"next-hop,omitzero"`
	// Interface, OnLink and Weight preserve the selected forwarding target.
	// They also cross the event-bus wire so a forked protocol does not lose
	// direct link-layer reachability or its outgoing device.
	Interface    string                   `json:"interface,omitempty"`
	OnLink       bool                     `json:"on-link,omitempty"`
	Weight       uint8                    `json:"weight,omitempty"`
	Priority     int                      `json:"priority"`
	Metric       uint32                   `json:"metric"`
	ProtocolType routeaction.ProtocolType `json:"protocol-type,omitempty"`
	// AIGP carries the winning route's received metric, not MED and not its
	// accumulated distance. Presence is distinct from a metric of zero.
	AIGP        uint64 `json:"aigp,omitempty"`
	AIGPPresent bool   `json:"aigp-present,omitempty"`
	// RouteType is the forwarding action the FIB programs for this prefix: an
	// ordinary next-hop, or a discard. Unset (omitted) means the producer has no
	// opinion and the FIB installs an ordinary route, so every producer that
	// predates the field is unchanged. ProtocolType says WHO contributed the
	// route and drives admin distance. RouteType says WHAT the FIB does with it.
	// The two are separate axes, and a value of one never implies the other.
	//
	// BGP sets it for two routes: a BLACKHOLE-tagged prefix a peer is authorized
	// for, on a session where the operator agreed to honor it (RFC 7999
	// Section 2), and an aggregate this router made (RFC 9774 Section 6.3).
	RouteType routetype.Type `json:"route-type,omitempty"`
	Labels    []uint32       `json:"labels,omitempty"`
	SRv6SID   netip.Addr     `json:"srv6-sid,omitzero"`
	// OriginAS is the final ASN in the flattened ASPath summary. Both fields
	// are populated from the winning candidate on live and replayed add/update,
	// and are empty on withdraw. Consumers such as flow-export enrichment use
	// them for bgpSource/DestinationAsNumber. ASPath flattens segment types for
	// identity and display; Attributes carries the authoritative AS_PATH segments
	// for a consumer that writes the selected path back to the wire.
	OriginAS uint32   `json:"origin-as,omitempty"`
	ASPath   []uint32 `json:"as-path,omitempty"`
	// Attributes is the winning path's attribute set as the RIB stores it, in
	// RFC 4271 Section 4.3 wire form (type-code order, AS_PATH and AGGREGATOR
	// four-octet, no AS4_PATH or AS4_AGGREGATOR). The RIB fills it on every
	// add/update, live and replayed, and leaves it nil on withdraw. It travels
	// as bytes, never as a pool handle, because a handle points into the RIB's
	// own pool and a forked consumer cannot read it. BMP Loc-RIB Route
	// Monitoring (RFC 9069 Section 5.4) writes the best path's own attributes
	// from here; an announce without it carries no attribute set to convey.
	Attributes []byte `json:"attributes,omitempty"`
	// ECMPNextHops carries an in-process producer's equal-cost target hint.
	// It remains available to BGP observation consumers and is not serialized
	// (json:"-"). System forwarding reads authority-owned members through the
	// routing-view contract rather than consuming this observation event.
	//
	// Each sibling carries its own outgoing interface and weight, because a
	// producer whose one route names a whole weighted next-hop set (the static
	// plugin) reaches the FIB through here. A protocol-learned sibling names an
	// address alone and leaves both zero.
	ECMPNextHops []nexthop.NextHop `json:"-"`

	// BackupNextHop and BackupRepairLabels carry a pre-computed fast-reroute
	// backup next-hop (an IP fast-reroute alternate) plus its optional MPLS repair
	// label stack, from locrib.Path. In-process hint only (json:"-"): sysrib
	// forwards it as a DEDICATED backup next-hop, never an ECMP sibling.
	BackupNextHop      netip.Addr `json:"-"`
	BackupRepairLabels []uint32   `json:"-"`
	// BackupInterface and BackupOnLink are BackupNextHop's outgoing device and
	// on-link flag, from locrib.Path. In-process hint only, like BackupNextHop.
	BackupInterface string `json:"-"`
	BackupOnLink    bool   `json:"-"`
}

// FrameEntriesMax bounds the entries one emitted frame of a split batch
// carries: best-change, redistribution and validation-change alike. A
// subscriber that handles a frame before acknowledging it does work per
// entry, and the byte budget alone (about 100k validation routes in one 16 MiB
// frame) would let that work outlast the per-frame emit deadline. A frame ends
// at whichever of the byte budget and this count it reaches first.
const FrameEntriesMax = 4096

// BestChangeBatch is the payload of (bgp-rib, best-change). One batch is
// emitted per (protocol, family) combination. IsReplay() distinguishes a
// full-table replay batch from an incremental change batch.
type BestChangeBatch struct {
	Protocol        string        `json:"protocol"`                   // always "bgp" for the BGP RIB plugin
	NetworkInstance string        `json:"network-instance,omitempty"` // empty = default network instance
	Table           uint32        `json:"table,omitempty"`            // routing table ID of the emitting RIBManager (0 falls back to registry lookup)
	Family          family.Family `json:"family"`                     // typed family; JSON "ipv4/unicast" etc. via MarshalText
	// ReplayID is the replay correlation token echoed from the replay request:
	// 0 for an incremental change, replay.Broadcast for a broadcast full-table
	// replay, or a caller-allocated token for a targeted replay such as a BMP
	// Loc-RIB dump. It is the single source of truth for the replay marker;
	// MarshalJSON emits it as "replay-id" beside the derived "replay" boolean
	// so external readers keep their existing contract while forked transports
	// preserve the correlation token (json:"-").
	ReplayID uint64            `json:"-"`
	Changes  []BestChangeEntry `json:"changes"`
}

// IsReplay reports whether this batch is a full-table replay (nonzero token)
// rather than an incremental change, via the shared replay predicate.
func (b *BestChangeBatch) IsReplay() bool { return replay.IsReplay(b.ReplayID) }

// MarshalJSON preserves the historical `replay` boolean wire tag (external
// plugin processes decode it) and emits `replay-id` beside it so targeted
// replay correlation tokens survive across forked plugin transports. Both are
// derived from ReplayID and omitted for incremental batches.
// The `alias` type strips the method set so json.Marshal does not recurse.
func (b *BestChangeBatch) MarshalJSON() ([]byte, error) {
	type alias BestChangeBatch
	return json.Marshal(struct {
		*alias
		Replay   bool   `json:"replay,omitempty"`
		ReplayID uint64 `json:"replay-id,omitempty"`
	}{alias: (*alias)(b), Replay: b.IsReplay(), ReplayID: b.ReplayID})
}

// UnmarshalJSON restores ReplayID from `replay-id` when present, or falls back
// to replay.Broadcast when an external writer sends only the historical
// `replay` boolean. Incremental payloads without either member clear ReplayID
// to 0 so reused structs do not carry a stale token.
func (b *BestChangeBatch) UnmarshalJSON(data []byte) error {
	type alias BestChangeBatch
	aux := struct {
		*alias
		Replay   bool   `json:"replay,omitempty"`
		ReplayID uint64 `json:"replay-id,omitempty"`
	}{alias: (*alias)(b)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if aux.ReplayID != 0 {
		b.ReplayID = aux.ReplayID
		return nil
	}
	if aux.Replay {
		b.ReplayID = replay.Broadcast
		return nil
	}
	b.ReplayID = 0
	return nil
}

// BestChange is the typed handle for (bgp-rib, best-change). Producers call
// BestChange.Emit(bus, batch); consumers call BestChange.Subscribe(bus, h).
var BestChange = events.Register[*BestChangeBatch](Namespace, EventBestChange)

// ReplayRequest is the typed handle for (bgp-rib, replay-request). It carries
// the shared replay.Request: broadcast late-join consumers (such as
// flowspec-firewall) emit replay.Broadcast, while targeted consumers (such as
// BMP Loc-RIB dumps) emit a caller-allocated token that bgp-rib echoes onto
// every replay BestChange batch and the closing ReplayComplete event.
var ReplayRequest = events.Register[*replay.Request](Namespace, EventReplayRequest)

// ReplayComplete is the typed handle for (bgp-rib, replay-complete). bgp-rib
// emits it carrying the request's ReplayID after every family's replay
// BestChange batch has been handed on (including when the table is empty), and
// withholds it if any batch emit of that replay failed.
var ReplayComplete = events.Register[*replay.Request](Namespace, EventReplayComplete)
