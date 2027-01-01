// Design: docs/architecture/plugin/rib-storage-design.md — RIB storage internals
// Related: pathset.go -- per-prefix path-id bookkeeping used under ADD-PATH
// Related: bundle.go -- the attribute list that routes share

package storage

import (
	"github.com/ze-software/ze/internal/component/bgp/attrtable"
)

// StaleLevelFresh is the default stale level: route is not stale.
// Plugins define their own non-zero levels and pass them via RIB commands.
// The RIB is level-agnostic: it stores, compares, and filters by level
// without knowing what each level means.
const StaleLevelFresh uint8 = 0

// DepreferenceThreshold is the stale level at which best-path deprioritizes routes.
// Routes at or above this level lose to routes below it.
// Plugins that need depreference should use levels >= this value.
const DepreferenceThreshold uint8 = 2

// AdvertisedStaleLevel combines a route's two stale facts into the one level
// best path ranks it at and every RIB rail hands the readvertise egress filters:
// retention, the mark mark-stale and attach-community write (RouteEntry
// StaleLevel, or an Adj-RIB-Out copy's StaleLevel), and receivedLLGRStale, the
// route's ReceivedLLGRStale as the GR ingress step decided it. It is the higher
// of the two, so a received LLGR_STALE route never ranks or travels below
// DepreferenceThreshold, and a mark above it is kept.
//
// RFC 9494 Section 4.3: "upon receiving a route from that neighbor with the
// LLGR_STALE community or upon attaching the LLGR_STALE community itself per
// Section 4.2: * Treat the route as the least preferred in route selection
// [...] * The route SHOULD NOT be advertised to any neighbor from which the
// Long-Lived Graceful Restart Capability has not been received."
// Both bullets therefore read this one level.
func AdvertisedStaleLevel(retention uint8, receivedLLGRStale bool) uint8 {
	if receivedLLGRStale && retention < DepreferenceThreshold {
		return DepreferenceThreshold
	}
	return retention
}

// Each bit names one table of values whose received Partial fact is per route.
const (
	partialAggregator uint8 = 1 << iota
	partialCommunity
	partialExtCommunity
	partialLargeCommunity
)

// pathLengthInTable in RouteEntry.pathLength says that the path is longer than
// the field can tell, so that the table of paths is asked.
const pathLengthInTable = 255

// RouteEntry is one stored route: its AS path, one reference to the list of its
// other attributes, and what is known of this route alone. The zero value is a
// route with no attribute. Its owner MUST call Release once the route left the
// RIB.
//
// Received Partial facts of the four optional transitive attributes with a table
// of their own are kept here, apart from their shared values. OtherAttrs keeps
// full headers.
type RouteEntry struct {
	// StaleLevel tracks route freshness. 0 = fresh (not stale).
	// Per-route metadata, not shared -- each route has independent stale state.
	// RFC 4724: GR-stale routes (level 1) compete normally in best-path.
	// RFC 9494: LLGR-stale routes (level 2+) are least preferred.
	StaleLevel uint8
	// ReceivedLLGRStale says the route arrived carrying the LLGR_STALE
	// community from a neighbor Ze sent the LLGR Capability to, which is the
	// case RFC 9494 Section 4.3 governs. The GR plugin's ingress step decides
	// it (meta["stale"]), and the RIB's received handler writes it on every
	// insert of the route, the no-op and equal-attribute branches included, so
	// it always follows the latest UPDATE. It is kept apart from StaleLevel on
	// purpose. StaleLevel is the RETENTION
	// mark that mark-stale overwrites and purge-stale deletes on, so a received
	// LLGR_STALE route stored there would be purged at the next TCP loss and at
	// every EOR. extractCandidate combines the two for best path.
	ReceivedLLGRStale bool
	// partial keeps received Partial facts independently of shared values.
	// Zero means no retained received Partial, not a rule for new attachment.
	// It occupies padding before MsgID on the current 64-bit layout.
	partial uint8
	// pathLength is the length of the AS path as best path counts it, up to 254,
	// or pathLengthInTable. It means nothing in a route without an AS path.
	pathLength uint8
	// ChangedAt is the route clock reading of the message that last changed
	// this route's stored attributes: its first insert, or an announcement
	// whose attributes differ. An equal re-announcement keeps it, because every
	// equal branch of the insert paths writes the stored entry back. Zero is
	// RouteTimeUnrecorded: the route was stored without a reading and has no
	// age. Best-path selection MUST NOT read it: an age is information about a
	// route, never a reason to prefer it. With the four bytes above it fills
	// the padding before MsgID, so the record stays 64 bytes on a 64-bit
	// layout (TestRouteEntrySize).
	ChangedAt RouteTime
	// MsgID identifies the received UPDATE for validation eligibility.
	// Zero is an unversioned producer; it asks the gate about the current path.
	MsgID uint64
	// SourcePolicyEpoch is the original admission provenance. Zero is
	// unrecorded; retained bytes MUST NOT acquire the source's current epoch.
	SourcePolicyEpoch uint64
	// SourceReceipt identifies the original source Session. Zero is explicitly
	// unrecorded; a retained route MUST NOT borrow a replacement session's receipt.
	SourceReceipt uint64
	// AttrFingerprint is an FNV-1a hash of the raw attribute wire bytes and
	// ASN4 flag at insert time. AttrLen stores the raw byte length. Together
	// they form a probabilistic equality check: matching hash + length skips
	// ParseAttributes for no-op re-announcements. Collision probability is
	// ~N^2/2^65 for N distinct attribute blobs (at 1M uniques, P < 10^-7).
	// A collision causes a missed attribute update; RIB refresh recovers.
	// Zero fingerprint means "not set" (first insert or legacy entry).
	// NoteAttachedCommunity changes it with an attribute set changed in place.
	AttrFingerprint uint64
	AttrLen         uint32
	// list names the attributes other than the AS path, which routes share. It
	// names none in a route that was released.
	list attrtable.ListRef[attributeList]
	// path is apart from the list, because far fewer routes share a path than the
	// rest: with the path in it, nearly each of them would have a list of its own.
	path attrtable.PathRef
	// firstAS is the AS of the neighbor in the path, 0 when the path names none.
	// Best path asks for it and for pathLength for every candidate, so neither is
	// read from the table.
	firstAS uint32
	// source owns the original Session's lease independently of attribute
	// sharing. Nil leaves SourceReceipt as metadata, never authorization.
	source *SourceReference
}

// NewRouteEntry creates a RouteEntry with no attribute.
func NewRouteEntry() RouteEntry { return RouteEntry{} }

// receivedMatches separates a duplicate announcement from one with a new
// admission identity, even when its stored attributes are identical.
func (e RouteEntry) receivedMatches(messageID, policyEpoch, sourceReceipt uint64) bool {
	if e.StaleLevel != StaleLevelFresh {
		return false
	}
	if e.MsgID != messageID {
		return false
	}
	if e.SourcePolicyEpoch != policyEpoch {
		return false
	}
	return e.SourceReceipt == sourceReceipt
}

// HasASPath returns true if AS_PATH attribute is present.
func (e *RouteEntry) HasASPath() bool { return !e.path.IsNone() }

// AggregatorFlags returns the dedicated AGGREGATOR's standard Optional/Transitive
// bits and its retained received Partial fact. The receiver MUST be non-nil.
// It does not report presence, retain a reference or choose Extended Length;
// writers MUST keep their existing presence, ownership and header checks.
// This stored-flag contract also applies to the three community accessors.
// RFC 4271 Section 5 governs the retained Partial fact.
func (e *RouteEntry) AggregatorFlags() byte {
	return e.pooledTransitiveFlags(partialAggregator)
}

// CommunityFlags returns the dedicated COMMUNITIES flags under AggregatorFlags'
// stored-flag contract. It does not report whether the attribute is present.
// RFC 4271 Section 5 governs the retained Partial fact.
func (e *RouteEntry) CommunityFlags() byte {
	return e.pooledTransitiveFlags(partialCommunity)
}

// ExtCommunityFlags returns the dedicated EXTENDED_COMMUNITIES flags under
// AggregatorFlags' stored-flag contract, without choosing a length header.
// RFC 4271 Section 5 governs the retained Partial fact.
func (e *RouteEntry) ExtCommunityFlags() byte {
	return e.pooledTransitiveFlags(partialExtCommunity)
}

// LargeCommunityFlags returns the dedicated LARGE_COMMUNITIES flags under
// AggregatorFlags' stored-flag contract, independently of shared attribute values.
// RFC 4271 Section 5 governs the retained Partial fact.
func (e *RouteEntry) LargeCommunityFlags() byte {
	return e.pooledTransitiveFlags(partialLargeCommunity)
}

// pooledTransitiveFlags restores one value table's received Partial fact.
// RFC 4271 Section 5: "If a path with a recognized, transitive optional attribute
// is accepted and passed along to other BGP peers and the Partial bit in the
// Attribute Flags octet is set to 1 by some previous AS, it MUST NOT be set back
// to 0 by the current AS." A zero fact retains the encoder's existing flags;
// this does not decide how a new attribute must be attached to a path.
func (e *RouteEntry) pooledTransitiveFlags(mask uint8) byte {
	flags := byte(0xc0)
	if e.partial&mask != 0 {
		flags |= 0x20
	}
	return flags
}

// Release gives back what the route holds: its source, its attribute list and
// its AS path. Safe to call multiple times.
// An owner returned by parsing, Clone or retained lookup MUST call Release
// after its final use; AddRef MUST acquire a reference for each new owner.
func (e *RouteEntry) Release() {
	e.source.Release()
	e.source = nil
	e.releaseList()
	if !e.path.IsNone() {
		paths.Release(e.path) //nolint:errcheck // the table logs a wrong reference itself
		e.path = attrtable.PathRef{}
	}
	e.firstAS = 0
	e.pathLength = 0
	e.partial = 0
}

// releaseList gives back the reference to the attribute list, when there is one.
func (e *RouteEntry) releaseList() {
	if e.list.IsNone() {
		return
	}
	lists.Release(e.list) //nolint:errcheck // the table logs a wrong reference itself
	e.list = attrtable.ListRef[attributeList]{}
}

// AddRef takes one more reference to the attribute list, the AS path and the
// source, for another owner of the route. The new owner MUST call Release after
// its final use. On an error it took none, and there is no new owner: a value has
// the most references it can count (attrtable.ErrReferences, which is an
// attrtable.ErrFull), or the route was released.
func (e *RouteEntry) AddRef() error {
	if !e.list.IsNone() {
		if err := lists.Retain(e.list); err != nil {
			return err
		}
	}
	if !e.path.IsNone() {
		if err := paths.Retain(e.path); err != nil {
			if !e.list.IsNone() {
				lists.Release(e.list) //nolint:errcheck // taken just above
			}
			return err
		}
	}
	e.source.AddRef()
	return nil
}

// Clone creates a copy of the RouteEntry with references of its own.
// Caller MUST call Release() on the clone when done.
// Returns nil if AddRef fails.
// The received Partial facts MUST follow this copy independently of value sharing
// to preserve RFC 4271 Section 5's rule: "If a path with a recognized, transitive
// optional attribute is accepted and passed along to other BGP peers and the
// Partial bit in the Attribute Flags octet is set to 1 by some previous AS, it
// MUST NOT be set back to 0 by the current AS."
// ChangedAt follows the copy too: a clone is the same route, so it has the
// same age.
func (e *RouteEntry) Clone() *RouteEntry {
	clone := *e
	if err := clone.AddRef(); err != nil {
		return nil
	}
	return &clone
}
