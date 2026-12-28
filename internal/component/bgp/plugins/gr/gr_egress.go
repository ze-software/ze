// Design: docs/architecture/core-design.md -- LLGR egress filter
// RFC: standards/rfc/short/rfc9494.md -- Long-Lived Graceful Restart readvertisement
// Overview: gr.go -- GR plugin entry point, peerLLGRCaps storage
// Related: gr_state.go -- LLGR state transitions
// Related: gr_advertise_stale.go -- advertise-llgr-stale, the setting that turns Section 4.6 on

package gr

import (
	"encoding/binary"
	"log/slog"
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Attribute type codes used in modification operations.
const (
	attrCodeLocalPref uint8 = 5 // LOCAL_PREF (RFC 4271)
	attrCodeCommunity uint8 = 8 // COMMUNITIES (RFC 1997)
)

// communityNoExport is NO_EXPORT (0xFFFFFF01) in big-endian wire format.
var communityNoExport = func() [4]byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], 0xFFFFFF01)
	return b
}()

// localPrefZero is LOCAL_PREF=0 in big-endian wire format.
var localPrefZero [4]byte // zero-value is correct: 0x00000000

// egressFilterState holds the shared state read by LLGREgressFilter.
//
// peerLLGRCaps is grPlugin's live map, shared by reference so the filter sees
// peers as they are learned and released. mu is grPlugin.mu, the lock every
// writer of that map holds (gr.go, gr_removal.go). A reader must take it too:
// a peer flap concurrent with a forward is otherwise a fatal concurrent map
// read and map write, which recover() does not catch. Read it through hasLLGR.
//
// Session classification is NOT inferred here. The filter reads the reactor's
// actual IsIBGP fact, which includes the configured RFC 7705 migration ASN.
type egressFilterState struct {
	mu           *sync.Mutex             // grPlugin.mu: guards peerLLGRCaps and instances
	peerLLGRCaps map[uint64]*llgrPeerCap // default instance: original peer owner -> received LLGR capability
	state        *grStateManager         // default instance: which source connections became long-lived stale; nil holds no record
	instances    *map[string]*grState    // named network instances, guarded by mu; nil in single-instance tests
	issues       *issuequeue.Queue       // report queue for engine-contract defects on the egress path

	staleAdvertising *staleAdvertising // grPlugin's advertise-llgr-stale settings; nil has the setting on for no peer
}

// hasLLGRInInstance reports whether this original destination in network
// instance inst advertised LLGR. Named instances never fall back to the default
// instance.
func (s *egressFilterState) hasLLGRInInstance(inst string, peerOwner, connectionID uint64) bool {
	// refuse-by-default: guards LLGREgressFilter -- missing original owner fails closed as LLGR-incapable instead of borrowing another peer's capability
	if peerOwner == 0 {
		return false
	}
	if connectionID == 0 {
		return false
	}
	inst = normalizeGRInstance(inst)
	s.mu.Lock()
	defer s.mu.Unlock()
	if inst == "" {
		caps, ok := s.peerLLGRCaps[peerOwner]
		return ok && caps != nil && caps.connectionID == connectionID
	}
	if s.instances == nil {
		return false
	}
	if *s.instances == nil {
		return false
	}
	st, ok := (*s.instances)[inst]
	if !ok {
		return false
	}
	if st == nil {
		return false
	}
	caps, ok := st.peerLLGRCaps[peerOwner]
	return ok && caps != nil && caps.connectionID == connectionID
}

// longLivedInInstance reports whether the state manager of network instance inst
// recorded that the routes of this original source connection became long-lived
// stale for one of families. Named instances never fall back to the default
// instance. The two locks are never held together.
func (s *egressFilterState) longLivedInInstance(inst string, owner, connectionID uint64, families [2]family.Family) bool {
	manager := s.managerForInstance(normalizeGRInstance(inst))
	for _, fam := range families {
		if manager.longLivedStale(owner, connectionID, fam) {
			return true
		}
	}
	return false
}

// managerForInstance answers the state manager of the normalized instance inst,
// or nil when this process runs none for it.
func (s *egressFilterState) managerForInstance(inst string) *grStateManager {
	if inst == "" {
		return s.state
	}
	if s.instances == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := (*s.instances)[inst]
	// refuse-by-default: guards longLivedInInstance -- an instance this process runs no state for holds no record, and the default instance's is not borrowed
	if st == nil {
		return nil
	}
	return st.state
}

// egressState is the package-level pointer to the filter's shared state.
// Stored atomically: nil before runGRPlugin, non-nil after.
//
// A nil state is the ABSENCE of an answer about every peer's LLGR capability,
// never the answer "no peer is stale". LLGREgressFilter therefore reads nil as
// "the LLGR Capability has not been received from this neighbor", which is the
// literal truth while nothing has been recorded, and applies the same RFC 9494
// treatment it applies to a peer known not to have advertised it: a withdrawal.
var egressState atomic.Pointer[egressFilterState]

// egressStateMissingWarned latches the one WARN emitted when the egress filter
// runs on a stale route with no plugin state loaded. Latched rather than logged
// per route because this sits on the forward path (ai/rules/performance.md).
var egressStateMissingWarned atomic.Bool

// staleMetaTypeDefectRaised latches the one report-bus error raised if route
// metadata carries an unexpected Go type for "stale" (AC-80).
var staleMetaTypeDefectRaised atomic.Bool

// grSubsystem is the canonical slog subsystem name for this plugin: the
// registration name "bgp-gr" (register.go) as CanonicalSubsystemName renders it,
// which is what ConfigureEngineLogger is handed on the engine path.
const grSubsystem = "bgp.gr"

// egressWarnLogger returns a logger that can carry the egress warning even when
// the engine never started. Every caller of SetLogger is on the engine path
// (register.go), and the warning exists for the case where that path never runs,
// leaving loggerPtr at init()'s discard logger. slogutil.Logger then builds a
// live one from the env hierarchy the engine would have used, so an operator who
// silenced the subsystem still gets silence.
func egressWarnLogger() *slog.Logger {
	if loggerConfigured.Load() {
		return logger()
	}
	return slogutil.Logger(grSubsystem)
}

// setEgressState sets the package-level egress filter state.
// Called by runGRPlugin on startup and by tests.
// Safe for concurrent use.
func setEgressState(s *egressFilterState) {
	egressState.Store(s)
	if s != nil {
		egressStateMissingWarned.Store(false)
		staleMetaTypeDefectRaised.Store(false)
	}
}

// egressStateUnloaded reports whether LLGR egress capability state has not been
// loaded in this process. Safe for concurrent use.
func egressStateUnloaded() bool {
	return egressState.Load() == nil
}

// LLGREgressFilter is the LLGR egress decision for one route toward one
// destination peer. evaluateLLGREgress (gr_filter.go) calls it for the
// llgr-egress member of every peer's export list, on the forward rails and on
// the stale readvertise rail, in this plugin's process on both transports.
//
// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor
// from which the Long-Lived Graceful Restart Capability has not been received.
// The exception is described in Section 4.6. Note that this requirement implies
// that such routes should be withdrawn from any such neighbor."
//
// A route below the LLGR stale level returns true immediately. That check comes
// first because it needs no plugin state, so the state is read only for a route
// the RFC governs. An unloaded state answers "not received" rather than
// accepting -- see egressState. Every rail reaches this one decision, and
// advertisedStaleLevel says where each one carries the level.
func LLGREgressFilter(src, dest filterapi.PeerFilterInfo, payload []byte, meta map[string]any, mods *filterapi.ModAccumulator) bool {
	// The stale level on the ROUTE is the authoritative signal, not a peer-state
	// counter: a route carries meta["stale"] for an LLGR restart transition
	// (onLLGREntryDone), for an operator or GR-timer `request bgp rib
	// mark-stale`, which marks routes stale with no LLGR restart at all, and for a
	// route received with LLGR_STALE.
	//
	// RFC 9494 Section 4.3: "A BGP speaker that has advertised the Long-Lived
	// Graceful Restart Capability to a neighbor MUST perform the following upon
	// receiving a route from that neighbor with the LLGR_STALE community or upon
	// attaching the LLGR_STALE community itself per Section 4.2". Those routes sit
	// at llgrStaleLevel and above. Level 1, the conventional GR period, is neither,
	// so it is advertised like any other route (Q-2, owner 2026-10-14).
	if advertisedStaleLevel(src, payload, meta) < llgrStaleLevel {
		return true // Fresh or GR-stale route, pass through. This is the real fast path.
	}

	// Route is stale. Resolve the destination peer's LLGR capability. Being wrong
	// on an unloaded state costs a withdraw toward a peer that turns out to be
	// LLGR-capable or configured to have the route; being wrong the other way puts
	// a long-lived stale route into a neighbor that never agreed to hold one, which
	// is the risk RFC 9494 Section 5.2 names.
	s := egressState.Load()
	if s == nil {
		warnEgressStateUnloaded(&dest)
		mods.SetWithdraw()
		return true
	}
	if s.hasLLGRInInstance(dest.NetworkInstance, dest.PeerOwner, dest.ConnectionID) {
		// RFC 9494: LLGR-capable peer receives the route as-is.
		// evaluateLLGREgress adds LLGR_STALE when the body lacks it (lacksLLGRStale).
		return true
	}

	// Destination peer does NOT have LLGR capability. RFC 9494 Section 4.6 is
	// optional, so it applies only where the operator asked for it.
	if s.staleAdvertising.enabledFor(&dest) {
		// RFC 9494 Section 4.6: "The neighbors MUST be internal (Internal BGP (IBGP)
		// or Confederation) neighbors." This is the session's actual classification:
		// comparing ASNs here loses RFC 7705 migration sessions.
		if dest.IsIBGP {
			// RFC 9494 Section 4.6: "The NO_EXPORT community [RFC1997] MUST be
			// attached to the stale routes."
			mods.Op(attrCodeCommunity, filterapi.AttrModAdd, communityNoExport[:])
			// RFC 9494 Section 4.6: "The stale routes MUST have their LOCAL_PREF set
			// to zero."
			mods.Op(attrCodeLocalPref, filterapi.AttrModSet, localPrefZero[:])
			return true
		}
		s.staleAdvertising.noteExternalMember(&dest)
	}

	// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor
	// from which the Long-Lived Graceful Restart Capability has not been
	// received. The exception is described in Section 4.6. Note that this
	// requirement implies that such routes should be withdrawn from any such
	// neighbor."
	// The forward path converts the announce UPDATE to a withdraw, so the peer
	// drops the stale route.
	mods.SetWithdraw()
	return true
}

// warnEgressStateUnloaded logs once that this process judges stale routes
// without the plugin's state.
func warnEgressStateUnloaded(dest *filterapi.PeerFilterInfo) {
	if egressStateMissingWarned.Load() {
		return
	}
	if !egressStateMissingWarned.CompareAndSwap(false, true) {
		return
	}
	egressWarnLogger().Warn("LLGR egress state not loaded, treating every destination as LLGR-incapable",
		"code", codeDoctorBGPLLGREgressUnloaded,
		"fix", fixShowDoctor,
		"dest", dest.Address,
		"rfc", "RFC 9494 Section 4.3",
		"note", "first occurrence for this process; the GR plugin engine has not stored its egress state, so long-lived stale routes are withdrawn from every neighbor until it does")
}

// staleFromMeta extracts the stale level from route metadata.
// Returns 0 if meta is nil, has no "stale" key, or has an unexpected type.
func staleFromMeta(meta map[string]any) uint8 {
	if meta == nil {
		return 0
	}
	v, ok := meta["stale"]
	// refuse-by-default: guards advertisedStaleLevel -- no "stale" key is a rail that carried no level, which advertisedStaleLevel recovers for a rebuilt route
	if !ok {
		return 0
	}
	switch level := v.(type) {
	case uint8:
		return level
	case int:
		return uint8(level)
	}
	typeName := "<nil>"
	if t := reflect.TypeOf(v); t != nil {
		typeName = t.String()
	}
	if s := egressState.Load(); s != nil {
		if s.issues != nil {
			if staleMetaTypeDefectRaised.CompareAndSwap(false, true) {
				var msgBuf textbuf.Buffer
				msg := fitReportText(
					msgBuf.Str("gr: unexpected stale metadata type ").Str(typeName).Str(" on LLGR egress filter; route treated as non-stale").String(),
					rpc.ReportMessageMax,
				)
				reportErr := s.issues.RaiseError(diagnostic.CodeDoctorInternalDefect, "llgr-egress/stale-metadata-type", msg, fixShowErrors, func(cbErr error) {
					logger().Warn("gr: failed to report stale metadata type defect to daemon",
						"code", diagnostic.CodeDoctorInternalDefect,
						"fix", fixShowErrors,
						"type", typeName,
						"error", cbErr)
				})
				logger().Warn("unexpected stale metadata type",
					"code", diagnostic.CodeDoctorInternalDefect,
					"fix", fixShowErrors,
					"type", typeName,
					issuequeue.Outcome(reportErr))
				return 0
			}
		}
	}
	logger().Warn("unexpected stale metadata type",
		"code", diagnostic.CodeDoctorInternalDefect,
		"fix", fixShowErrors,
		"type", typeName)
	return 0
}

// advertisedStaleLevel returns the stale level LLGREgressFilter decides on, the
// one answer for every rail that reaches it. A rail that carries the level puts
// it in meta["stale"]: the live forward rails (the GR ingress step's level 2),
// the RIB replay, resend and refresh rails (rib storage AdvertisedStaleLevel
// over the copy and its source), and the LLGR re-advertise rail.
//
// A route rebuilt from storage (filterapi.MetaKeyRebuilt, the bgp-adj-rib-in
// relay rails) carries no level, because no ingress step ran on that copy, or
// the conventional GR level its row was stored at. The level of the received
// bytes is recovered with the ingress step's own predicate, llgrStaleFromSource,
// over the source and the stored bytes. The recovery is exact, not a guess: the
// stored bytes are the post-ingress bytes, and the relay fills
// src.LLGRAdvertised from the source session's own OPEN. The higher of the two
// levels is the answer. evaluateLLGREgress adds the third source of a rebuilt
// route's level, the source connection's own LLGR period, and hands it over as
// the carried level.
func advertisedStaleLevel(src filterapi.PeerFilterInfo, payload []byte, meta map[string]any) uint8 {
	level := staleFromMeta(meta)
	if level >= llgrStaleLevel {
		return level
	}
	rebuilt, _ := meta[filterapi.MetaKeyRebuilt].(bool)
	if !rebuilt {
		return level // A live route: the ingress step ran and wrote no higher level.
	}
	// RFC 9494 Section 4.3: "upon receiving a route from that neighbor with the
	// LLGR_STALE community".
	if llgrStaleFromSource(src, payload) {
		return llgrStaleLevel
	}
	return level
}
