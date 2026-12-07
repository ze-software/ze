// Design: docs/architecture/core-design.md — shared BGP types

package types

import (
	"time"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Writer-owned replay transition values emitted on accepted sent UPDATE events.
// Caller-supplied route metadata can never supply or overwrite them.
const (
	ReplayTransitionPolicyWithdrawn = "policy-withdrawn"
	ReplayTransitionPolicyRestored  = "policy-restored"
)

// CacheDeliveryTracker tracks which cache consumers owe acknowledgements for
// retained UPDATEs before delivery starts and clears any refused deliveries.
type CacheDeliveryTracker interface {
	NoteCacheDelivery(id uint64, name string, present bool)
	NoteCacheDeliveries(ids []uint64, names []string)
}

// RawMessage represents a BGP message sent or received.
// Contains raw wire bytes for on-demand parsing based on format config.
type RawMessage struct {
	// CacheDelivery belongs to this specific received and retained UPDATE.
	// The dispatcher records candidates before a handler can acknowledge,
	// then removes any refused delivery before it returns the accepted count.
	CacheDelivery      CacheDeliveryTracker `json:"-"`
	Type               msgtype.MessageType  // UPDATE, OPEN, NOTIFICATION, etc.
	RawBytes           []byte               // Original wire bytes (without marker/header)
	Timestamp          time.Time
	MessageID          uint64                    // Unique ID for all message types
	AttrsWire          *attribute.AttributesWire // Lazy attribute parsing (nil if not UPDATE or parse failed)
	WireUpdate         *wireu.WireUpdate         // UPDATE wire wrapper (nil if not UPDATE)
	Direction          rpc.MessageDirection      // DirectionSent / DirectionReceived
	ParseError         error                     // Non-nil if lazy parsing failed
	Meta               map[string]any            // Route metadata: the ingress steps' decisions on a received event, ReceivedUpdate.Meta on a sent one
	SourcePeerStr      string                    // Source peer address for ribOut stale-scoping (sent events only)
	SourceMessageID    uint64                    // Original received generation on every forwarded sent event
	SourcePolicyEpoch  uint64                    // Original received policy admission; zero is unrecorded.
	SourceReceipt      uint64                    // Original engine-issued source session; zero is unrecorded.
	SourceID           uint32                    // Registry source identity; SourceOwner proves the Peer incarnation.
	SourceConnectionID uint64                    // Original received physical connection, independent of the event destination.
	SourceOwner        uint64                    // Stable original Peer incarnation; received capture or borrowed sent provenance.
	SourceLocal        bool                      // Explicit local announcement origin, never inferred from absent source metadata.
	ConfigStatic       bool                      // Send-scoped configured-origin provenance (static, default-originate, or restoration plugin routes).
	NextHopSelf        bool                      // Send-scoped origination next-hop-self intent.
	Selected           bool                      // True when the final writer's installed path record carries selected output authority.
	DirectOrigin       bool                      // True when the route is held in the reactor's directOriginTable and replayed by the reactor on peer-up.
	SentPathSources    []wireu.SentPathSource    // Owned conditional ADD-PATH sidecar for this emitted body.
	// PrePolicy is the owned export input of a sent announcement: the bytes
	// export policy read before it ran, so a refresh judges them once again
	// rather than the bytes this write emitted. Zero on received events and on
	// sent events that announce nothing or recorded no input.
	PrePolicy wireu.PrePolicyInput

	// ReplayTransition and ReplayPriorReceipt are writer-owned settlement
	// feedback for an accepted policy withdrawal ("policy-withdrawn") or
	// policy restoration ("policy-restored") on a sent UPDATE, paired with the
	// prior sent receipt S when applicable. Separate from caller RouteMeta.
	ReplayTransition   string
	ReplayPriorReceipt uint64

	// UndrainedAttrs holds the undrained egress path-attribute block U when
	// the session writer's stop-drain rewrite f(U, scope) modified the wire
	// body. Nil for undrained writes and received events. bgp-rib interns
	// UndrainedAttrs into ribOut instead of the drained wire attributes so
	// ribOut retains U while RawBytes and WireUpdate keep the wire bytes for
	// BMP and MRT.
	UndrainedAttrs []byte

	// ReactorForwarded is true when reactorForwardRS already forwarded this
	// UPDATE to eligible RS peers. bgp-rs checks this to skip ForwardCached.
	ReactorForwarded bool

	// FastPathSkipped lists destination peers the reactor fast path did not
	// decide for: their export final rejects, their export chain could not
	// run, their chain's refusal must be withdrawn one NLRI-bearing field at a
	// time, or an egress filter panicked for them. An active export chain is
	// otherwise run and decided by the fast path itself. bgp-rs forwards to
	// only these peers via ForwardCached when ReactorForwarded is true. A peer the fast path
	// SUPPRESSED by policy is not listed -- that decision is final.
	FastPathSkipped []rpc.ForwardTarget

	// Filtered is true when an ingress step denied this route-server client
	// UPDATE and the engine delivers its original pre-policy wire bytes on the
	// distinct update-filtered event kind for Adj-RIB-In retention (RFC 7947
	// Section 2.1). FilterStep names the denying ingress step.
	Filtered   bool
	FilterStep string

	// PrePolicyOut is true when this UPDATE carries a destination peer's
	// pre-policy Adj-RIB-Out candidate before outbound policy runs (RFC 8671
	// Section 5.2). PrePolicyNextHopUnknown is true when the transmission next
	// hop is not yet determined at pre-policy phase completion (e.g. next-hop-self
	// or eBGP local-IP rewrite), so BMP encodes unknown mandatory attributes as
	// zero or empty length.
	PrePolicyOut            bool
	PrePolicyNextHopUnknown bool
}

// IsAsyncSafe reports whether this message's RawBytes can be safely used after
// the callback returns. Returns false for zero-copy received UPDATEs where
// RawBytes points to a buffer that may be reused.
//
// The callback return is the lifetime boundary (contract A): a false result
// means RawBytes is a Borrow into a recyclable receive buffer that a consumer
// must Own via WireUpdate.Snapshot before the boundary. In debug builds the
// buffer is poisoned at recycle, so a borrow read after the boundary is caught.
// See docs/architecture/memory/lifetime-contracts.md.
func (m *RawMessage) IsAsyncSafe() bool {
	return m.WireUpdate == nil
}

// SourceEncodingContext returns the encoding context the UPDATE was decoded
// under, which says per family whether its NLRI carry a Path Identifier.
//
// It reads the context from WireUpdate, never from AttrsWire. An UPDATE whose
// Total Path Attribute Length is zero has no attribute section, so AttrsWire
// is nil for a withdraw-only UPDATE, and a reader that took the context from
// it walked the Withdrawn Routes of an ADD-PATH peer with no Path Identifier.
// AttrsWire is built from the same WireUpdate (WireUpdate.Attrs), so the two
// agree whenever both exist.
//
// Context id zero is the one an UPDATE carries when no session negotiated it
// (bgp-rib injection, BMP replay): the registry never hands it out, so it
// means "no ADD-PATH", and so does a message that is not an UPDATE wrapper.
// Both answer nil, true. A non-zero id the registry does not hold answers nil,
// false: the UPDATE was decoded under a negotiation nobody can name, so
// whether its NLRI carry Path Identifiers is unknown, and a caller that read
// nil as "no ADD-PATH" would walk an ADD-PATH section from the wrong octet.
// The caller MUST refuse such an UPDATE rather than read its NLRI.
func (m *RawMessage) SourceEncodingContext() (*bgpctx.EncodingContext, bool) {
	if m.WireUpdate == nil {
		return nil, true
	}
	id := m.WireUpdate.SourceCtxID()
	if id == 0 {
		return nil, true
	}
	ctx := bgpctx.Registry.Get(id)
	return ctx, ctx != nil
}
