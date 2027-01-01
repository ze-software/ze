// Design: docs/architecture/plugin/rib-storage-design.md -- RIB-owned pending desired store for policy-withdrawn routes.
// RFC: standards/rfc/short/rfc2918.md -- Section 4, re-advertisement "based on its outbound route filtering policy"
// Related: rib_replay_tx.go -- transactional replay worker and in-flight stage.
// Related: ribout_entry.go -- held Adj-RIB-Out inventory (always excludes pending desired entries).
package rib

import (
	"encoding/hex"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// replayDestSession identifies one concrete destination Peer owner and Session
// incarnation. Two sessions of the same peer or two same-address peers never
// share pending desired entries or transaction state.
type replayDestSession struct {
	owner   uint64
	session uint64
}

// replayPendingEntryKey identifies one native path within a destination
// session and address family, keeping ADD-PATH presence (including PathID 0)
// distinct from non-ADD-PATH paths.
type replayPendingEntryKey struct {
	key     ribOutKey
	addPath bool
}

// replayPendingKey is the global key of one pending desired entry in the
// source-to-pending reverse index.
type replayPendingKey struct {
	dest   replayDestSession
	family family.Family
	entry  replayPendingEntryKey
}

// pendingDesiredEntry holds the original pre-policy export input and
// writer-authenticated W denial proof for a route withdrawn by export policy
// while its source remains independently live and desires this export.
//
// Pending desired entries are NEVER stored in ribOut and are excluded from
// show commands, route counts, held maintenance, recovery lookups, and abort
// snapshots. When inputKind is ribOutInputDistinct, this entry owns one pool
// reference on inputHandle that release() MUST drop exactly once.
type pendingDesiredEntry struct {
	destinationOwner   uint64
	destinationSession uint64
	family             family.Family
	key                ribOutKey
	addPath            bool
	nativeNLRI         string
	nextHop            string
	staleLevel         uint8
	configStatic       bool
	nextHopSelf        bool
	selected           bool
	directOrigin       bool
	localOrigin        bool

	sourcePeer         string
	sourceOwner        uint64
	sourceConnectionID uint64
	sourceMessageID    uint64
	sourcePolicyEpoch  uint64
	sourceID           uint32
	sourcePath         uint32
	sourceAddPath      bool

	inputKind      ribOutInputKind
	inputRail      wireu.PrePolicyRail
	inputASN4      bool
	inputHandle    pool.SentRef
	inputMPNextHop string
	inputMeta      map[string]any

	priorReceipt  uint64
	denialReceipt string
	denialCut     uint64
}

// replayPendingStore indexes pending desired entries by destination session
// and by source owner. Guarded by RIBManager.peerMu. NOT safe for concurrent
// use without peerMu.
type replayPendingStore struct {
	byDest   map[replayDestSession]map[family.Family]map[replayPendingEntryKey]*pendingDesiredEntry
	bySource map[uint64]map[replayPendingKey]struct{}
	count    int64
}

func (p *pendingDesiredEntry) release() {
	if p == nil {
		return
	}
	if p.inputKind == ribOutInputDistinct {
		pool.ReleaseSent(p.inputHandle)
		p.inputHandle = pool.SentRef{}
	}
}

func (p *pendingDesiredEntry) pendingKey() replayPendingKey {
	return replayPendingKey{
		dest:   replayDestSession{owner: p.destinationOwner, session: p.destinationSession},
		family: p.family,
		entry:  replayPendingEntryKey{key: p.key, addPath: p.addPath},
	}
}

func (p *pendingDesiredEntry) asRibOutEntry() ribOutEntry {
	return ribOutEntry{
		MsgID:              p.priorReceipt,
		DestinationSession: p.destinationSession,
		AttrHandle:         pool.SentRef{},
		StaleLevel:         p.staleLevel,
		ConfigStatic:       p.configStatic,
		NextHopSelf:        p.nextHopSelf,
		Selected:           p.selected,
		DirectOrigin:       p.directOrigin,
		AddPath:            p.addPath,
		NativeNLRI:         p.nativeNLRI,
		NextHop:            p.nextHop,
		SourcePeer:         p.sourcePeer,
		SourceMessageID:    p.sourceMessageID,
		SourcePolicyEpoch:  p.sourcePolicyEpoch,
		SourceID:           p.sourceID,
		SourceOwner:        p.sourceOwner,
		SourceConnectionID: p.sourceConnectionID,
		SourcePath:         p.sourcePath,
		SourceAddPath:      p.sourceAddPath,
		LocalOrigin:        p.localOrigin,
		InputKind:          p.inputKind,
		InputRail:          p.inputRail,
		InputASN4:          p.inputASN4,
		InputHandle:        p.inputHandle,
		InputMPNextHop:     p.inputMPNextHop,
		InputMeta:          p.inputMeta,
	}
}

// clone creates a snapshot copy of p that owns its own pool reference when
// inputKind is ribOutInputDistinct. A copy whose reference is refused has no
// recorded input, so toRoute answers nil for it. The caller MUST call release() on
// the returned copy once done.
func (p *pendingDesiredEntry) clone() *pendingDesiredEntry {
	if p == nil {
		return nil
	}
	cp := *p
	if cp.inputKind == ribOutInputDistinct {
		cp.inputKind, cp.inputHandle = holdInput(cp.inputHandle)
	}
	return &cp
}

// toRoute projects p into a *Route carrying its pre-policy export input and
// received provenance for transactional replay offer or renew construction.
// Returns nil when the recorded export input cannot be read back from the pool
// or a forward-rail entry lacks complete received provenance.
func (p *pendingDesiredEntry) toRoute(staleLevel uint8) *Route {
	if p == nil {
		return nil
	}
	asEntry := p.asRibOutEntry()
	route := &Route{
		MsgID:             p.priorReceipt,
		SourcePolicyEpoch: p.sourcePolicyEpoch,
		Family:            p.family,
		AddPath:           p.addPath,
		PathID:            p.key.PathID,
		StaleLevel:        staleLevel,
		SourcePeer:        p.sourcePeer,
		NextHop:           p.nextHop,
	}
	if p.key.Prefix.IsValid() {
		route.Prefix = p.key.Prefix.String()
	} else {
		route.RawNLRI = hex.EncodeToString([]byte(p.nativeNLRI))
		route.Prefix = route.RawNLRI
	}
	if !asEntry.stampReplayInput(route) {
		return nil
	}
	if len(route.PrePolicy.Attributes) > 0 {
		route.RawAttrs = hex.EncodeToString(route.PrePolicy.Attributes)
	}
	return route
}

// formatPendingOfferCommand formats a single-NLRI announce command for a
// pending desired route that holds no sent attribute snapshot.
func formatPendingOfferCommand(route *Route) string {
	if route.RawAttrs != "" {
		return formatRouteCommand(route)
	}
	var b textbuf.Buffer
	b.Str("update hex")
	if nextHop, err := netip.ParseAddr(route.NextHop); err == nil {
		b.Str(" nhop set ").Str(hex.EncodeToString(nextHop.AsSlice()))
	}
	b.Str(" nlri ").Str(route.Family.String())
	if route.AddPath {
		b.Str(" addpath")
	}
	b.Str(" add ").Str(bgp.RouteNLRIHex(route))
	return b.String()
}

// replayPendingOfferMeta builds the request metadata for a W->S2 restore offer
// carrying the writer-authenticated denial certificate and unchanged cut.
func replayPendingOfferMeta(route *Route, denialReceipt string, denialCut uint64, staleLevel uint8) map[string]any {
	var cutBuf textbuf.Buffer
	meta := map[string]any{
		metaKeyReplay:                    true,
		bgptypes.ReplayDenialReceiptMeta: denialReceipt,
		bgptypes.ReplayCutMeta:           cutBuf.Uint(denialCut).String(),
	}
	if staleLevel > 0 {
		meta[metaKeyStale] = staleLevel
		meta[bgptypes.ReplayStaleLevelMeta] = staleLevel
	}
	stampPrePolicyRequestMeta(meta, route)
	return meta
}

// stampPrePolicyRequestMeta writes the pre-policy-* and forward-rail source-*
// members onto meta from route. Shared by replayPendingOfferMeta and offer
// builders so every replay offer uses the same wire encoding.
func stampPrePolicyRequestMeta(meta map[string]any, route *Route) {
	input := route.PrePolicy
	if !input.Recorded() {
		return
	}
	meta[bgptypes.PrePolicyRailMeta] = input.Rail.String()
	meta[bgptypes.PrePolicyASN4Meta] = input.ASN4
	meta[bgptypes.PrePolicyAttributesMeta] = hex.EncodeToString(input.Attributes)
	if len(input.MPNextHop) != 0 {
		meta[bgptypes.PrePolicyMPNextHopMeta] = hex.EncodeToString(input.MPNextHop)
	}
	if len(route.PrePolicyMeta) != 0 {
		meta[bgptypes.PrePolicyMetaMeta] = route.PrePolicyMeta
	}
	if input.Rail != wireu.PrePolicyRailForward {
		return
	}
	source := route.ReplaySource
	var number textbuf.Buffer
	meta[bgptypes.ReplaySourcePeerMeta] = source.Peer
	meta[bgptypes.SourceOwnerMeta] = number.Uint(source.Owner).String()
	number.Reset()
	meta[bgptypes.SourceConnectionMeta] = number.Uint(source.ConnectionID).String()
	number.Reset()
	meta[bgptypes.ReplaySourceMessageMeta] = number.Uint(source.Message).String()
	if source.AddPath {
		number.Reset()
		meta[bgptypes.ReplaySourcePathMeta] = number.Uint(uint64(source.Path)).String()
	}
}

// pendingDesiredFromRibOut builds a pendingDesiredEntry from a held ribOutEntry
// being withdrawn by export policy. Takes its own AddRef on the pre-policy
// attribute reference (or on AttrHandle when InputKind == ribOutInputSharesSent) so
// releasing the ribOutEntry leaves the pending entry independently owned.
// Returns nil when entry recorded no export input, or the table refuses the
// reference: the peer was sent the withdrawal, and no refresh offers the route.
func pendingDesiredFromRibOut(destOwner, destSession uint64, fam family.Family, key ribOutKey, entry ribOutEntry, denialReceipt string, denialCut uint64) *pendingDesiredEntry {
	if entry.InputKind == ribOutInputUnrecorded {
		return nil
	}
	pending := &pendingDesiredEntry{
		destinationOwner:   destOwner,
		destinationSession: destSession,
		family:             fam,
		key:                key,
		addPath:            entry.AddPath,
		nativeNLRI:         entry.NativeNLRI,
		nextHop:            entry.NextHop,
		staleLevel:         entry.StaleLevel,
		configStatic:       entry.ConfigStatic,
		nextHopSelf:        entry.NextHopSelf,
		selected:           entry.Selected,
		directOrigin:       entry.DirectOrigin,
		localOrigin:        entry.LocalOrigin,
		sourcePeer:         entry.SourcePeer,
		sourceOwner:        entry.SourceOwner,
		sourceConnectionID: entry.SourceConnectionID,
		sourceMessageID:    entry.SourceMessageID,
		sourcePolicyEpoch:  entry.SourcePolicyEpoch,
		sourceID:           entry.SourceID,
		sourcePath:         entry.SourcePath,
		sourceAddPath:      entry.SourceAddPath,
		inputRail:          entry.InputRail,
		inputASN4:          entry.InputASN4,
		inputHandle:        pool.SentRef{},
		inputMPNextHop:     entry.InputMPNextHop,
		inputMeta:          entry.InputMeta,
		priorReceipt:       entry.MsgID,
		denialReceipt:      denialReceipt,
		denialCut:          denialCut,
	}
	switch entry.InputKind {
	case ribOutInputDistinct:
		pending.inputKind, pending.inputHandle = holdInput(entry.InputHandle)
	case ribOutInputSharesSent:
		if entry.AttrHandle.IsNone() {
			pending.inputKind = ribOutInputEmpty
		} else {
			pending.inputKind, pending.inputHandle = holdInput(entry.AttrHandle)
		}
	case ribOutInputEmpty:
		pending.inputKind = ribOutInputEmpty
	case ribOutInputUnrecorded:
		return nil
	default:
		panic("BUG: rib: unknown ribOutInputKind")
	}
	if pending.inputKind == ribOutInputUnrecorded {
		return nil // The table refused the reference, and holdSent logged it.
	}
	return pending
}

// entryEligibleForPendingLocked reports whether entry has an independently
// live source that still desires this export after policy denial. A consumed
// one-shot local API route has no recovery right and returns false.
// Caller MUST hold peerMu.
func (r *RIBManager) entryEligibleForPendingLocked(fam family.Family, key ribOutKey, entry ribOutEntry) bool {
	if entry.InputKind == ribOutInputUnrecorded {
		return false
	}
	if entry.ConfigStatic && entry.LocalOrigin {
		return true
	}
	if entry.LocalOrigin {
		// Consumed one-shot API announcement has no independent desired inventory.
		return false
	}
	if entry.SourceOwner == 0 {
		return false
	}
	current, _ := r.sentSourceState(fam, key, entry)
	return current
}

// storePendingDesiredLocked inserts or replaces entry in the pending desired
// store and updates the source-to-pending reverse index. Caller MUST hold
// peerMu. Takes ownership of entry's pool reference.
func (r *RIBManager) storePendingDesiredLocked(entry *pendingDesiredEntry) {
	if entry == nil {
		return
	}
	pk := entry.pendingKey()
	if r.replayPending.byDest == nil {
		r.replayPending.byDest = make(map[replayDestSession]map[family.Family]map[replayPendingEntryKey]*pendingDesiredEntry)
	}
	fams := r.replayPending.byDest[pk.dest]
	if fams == nil {
		fams = make(map[family.Family]map[replayPendingEntryKey]*pendingDesiredEntry)
		r.replayPending.byDest[pk.dest] = fams
	}
	entries := fams[pk.family]
	if entries == nil {
		entries = make(map[replayPendingEntryKey]*pendingDesiredEntry)
		fams[pk.family] = entries
	}
	if old, exists := entries[pk.entry]; exists {
		r.unlinkPendingSourceLocked(old)
		old.release()
		r.replayPending.count--
	}
	entries[pk.entry] = entry
	r.replayPending.count++
	r.replayPendingCount.Store(r.replayPending.count)
	if entry.sourceOwner != 0 {
		if r.replayPending.bySource == nil {
			r.replayPending.bySource = make(map[uint64]map[replayPendingKey]struct{})
		}
		srcSet := r.replayPending.bySource[entry.sourceOwner]
		if srcSet == nil {
			srcSet = make(map[replayPendingKey]struct{})
			r.replayPending.bySource[entry.sourceOwner] = srcSet
		}
		srcSet[pk] = struct{}{}
	}
}

func (r *RIBManager) unlinkPendingSourceLocked(entry *pendingDesiredEntry) {
	if entry == nil {
		return
	}
	if entry.sourceOwner == 0 {
		return
	}
	srcSet := r.replayPending.bySource[entry.sourceOwner]
	if srcSet == nil {
		return
	}
	delete(srcSet, entry.pendingKey())
	if len(srcSet) == 0 {
		delete(r.replayPending.bySource, entry.sourceOwner)
	}
}

// lookupPendingDesiredLocked returns the pending desired entry at pk and
// whether one exists. Caller MUST hold peerMu.
func (r *RIBManager) lookupPendingDesiredLocked(pk replayPendingKey) (*pendingDesiredEntry, bool) {
	fams := r.replayPending.byDest[pk.dest]
	if fams == nil {
		return nil, false
	}
	entries := fams[pk.family]
	if entries == nil {
		return nil, false
	}
	entry, ok := entries[pk.entry]
	return entry, ok
}

// removePendingDesiredLocked removes pk from the pending desired store and
// releases its pool reference. Caller MUST hold peerMu.
func (r *RIBManager) removePendingDesiredLocked(pk replayPendingKey) {
	fams := r.replayPending.byDest[pk.dest]
	if fams == nil {
		return
	}
	entries := fams[pk.family]
	if entries == nil {
		return
	}
	old, exists := entries[pk.entry]
	if !exists {
		return
	}
	delete(entries, pk.entry)
	if len(entries) == 0 {
		delete(fams, pk.family)
	}
	if len(fams) == 0 {
		delete(r.replayPending.byDest, pk.dest)
	}
	r.unlinkPendingSourceLocked(old)
	old.release()
	r.replayPending.count--
	r.replayPendingCount.Store(r.replayPending.count)
}

// supersedePendingForSentLocked removes any pending desired entry for
// (destOwner, fam, key, addPath) across sessions when ordinary SENT output
// installs or withdraws the key. Caller MUST hold peerMu.
func (r *RIBManager) supersedePendingForSentLocked(destOwner, destSession uint64, fam family.Family, key ribOutKey, addPath bool) {
	if r.replayPending.count == 0 {
		return
	}
	entryKey := replayPendingEntryKey{key: key, addPath: addPath}
	if destSession != 0 {
		r.removePendingDesiredLocked(replayPendingKey{
			dest:   replayDestSession{owner: destOwner, session: destSession},
			family: fam,
			entry:  entryKey,
		})
		return
	}
	var matched []replayPendingKey
	for dest := range r.replayPending.byDest {
		if dest.owner != destOwner {
			continue
		}
		if _, exists := r.replayPending.byDest[dest][fam][entryKey]; exists {
			matched = append(matched, replayPendingKey{dest: dest, family: fam, entry: entryKey})
		}
	}
	for _, pk := range matched {
		r.removePendingDesiredLocked(pk)
	}
}

// retirePendingSessionLocked drops and releases every pending desired entry
// belonging to (destOwner, destSession). Caller MUST hold peerMu.
func (r *RIBManager) retirePendingSessionLocked(destOwner, destSession uint64) {
	if r.replayPending.count == 0 {
		return
	}
	dest := replayDestSession{owner: destOwner, session: destSession}
	fams := r.replayPending.byDest[dest]
	if fams == nil {
		return
	}
	for _, entries := range fams {
		for _, entry := range entries {
			r.unlinkPendingSourceLocked(entry)
			entry.release()
			r.replayPending.count--
		}
	}
	delete(r.replayPending.byDest, dest)
	r.replayPendingCount.Store(r.replayPending.count)
}

// retirePendingDestinationExceptSessionLocked drops all pending desired
// entries for destOwner belonging to any session other than keepSession (or
// all sessions when keepSession == 0). Caller MUST hold peerMu.
func (r *RIBManager) retirePendingDestinationExceptSessionLocked(destOwner, keepSession uint64) {
	if r.replayPending.count == 0 {
		return
	}
	var toRetire []uint64
	for dest := range r.replayPending.byDest {
		if dest.owner != destOwner {
			continue
		}
		if keepSession != 0 && dest.session == keepSession {
			continue
		}
		toRetire = append(toRetire, dest.session)
	}
	for _, session := range toRetire {
		r.retirePendingSessionLocked(destOwner, session)
	}
}

// retirePendingAllLocked drops and releases every pending desired entry in the
// RIB (used on shutdown). Caller MUST hold peerMu.
func (r *RIBManager) retirePendingAllLocked() {
	for _, fams := range r.replayPending.byDest {
		for _, entries := range fams {
			for _, entry := range entries {
				entry.release()
			}
		}
	}
	clear(r.replayPending.byDest)
	clear(r.replayPending.bySource)
	r.replayPending.count = 0
	r.replayPendingCount.Store(0)
}

// retirePendingSourceLocked drops and releases every pending desired entry
// whose sourceOwner matches source. Caller MUST hold peerMu.
func (r *RIBManager) retirePendingSourceLocked(source uint64) {
	if r.replayPending.count == 0 {
		return
	}
	srcSet := r.replayPending.bySource[source]
	if len(srcSet) == 0 {
		return
	}
	keys := make([]replayPendingKey, 0, len(srcSet))
	for pk := range srcSet {
		keys = append(keys, pk)
	}
	for _, pk := range keys {
		r.removePendingDesiredLocked(pk)
	}
}

// retirePendingSourceFamiliesLocked drops pending desired entries of source
// outside keep. Caller MUST hold peerMu.
func (r *RIBManager) retirePendingSourceFamiliesLocked(source uint64, keep []family.Family) {
	if r.replayPending.count == 0 {
		return
	}
	srcSet := r.replayPending.bySource[source]
	if len(srcSet) == 0 {
		return
	}
	var keys []replayPendingKey
	for pk := range srcSet {
		if slices.Contains(keep, pk.family) {
			continue
		}
		keys = append(keys, pk)
	}
	for _, pk := range keys {
		r.removePendingDesiredLocked(pk)
	}
}

// retirePendingRemovedLocked drops pending desired entries whose received
// owner was removed from source. Caller MUST hold peerMu.
func (r *RIBManager) retirePendingRemovedLocked(source uint64, removed removedReceivedOwners) {
	if r.replayPending.count == 0 {
		return
	}
	srcSet := r.replayPending.bySource[source]
	if len(srcSet) == 0 {
		return
	}
	var keys []replayPendingKey
	for pk := range srcSet {
		owners := removed[pk.family]
		if len(owners) == 0 {
			continue
		}
		entry, found := r.lookupPendingDesiredLocked(pk)
		if !found {
			continue
		}
		asRibOut := entry.asRibOutEntry()
		orig, ok := sentReceivedOwner(pk.family, pk.entry.key, &asRibOut)
		if !ok {
			continue
		}
		if owners.names(orig) {
			keys = append(keys, pk)
		}
	}
	for _, pk := range keys {
		r.removePendingDesiredLocked(pk)
	}
}

// retirePendingPhysicalRemovedLocked drops pending desired entries matching
// source (owner + connection) and removed received owners. Caller MUST hold
// peerMu.
func (r *RIBManager) retirePendingPhysicalRemovedLocked(source ribPhysicalSource, removed removedReceivedOwners) {
	if r.replayPending.count == 0 {
		return
	}
	srcSet := r.replayPending.bySource[source.owner]
	if len(srcSet) == 0 {
		return
	}
	var keys []replayPendingKey
	for pk := range srcSet {
		owners := removed[pk.family]
		if len(owners) == 0 {
			continue
		}
		entry, found := r.lookupPendingDesiredLocked(pk)
		if !found {
			continue
		}
		if entry.sourceConnectionID != source.connection {
			continue
		}
		asRibOut := entry.asRibOutEntry()
		orig, ok := sentReceivedOwner(pk.family, pk.entry.key, &asRibOut)
		if !ok {
			continue
		}
		if owners.names(orig) {
			keys = append(keys, pk)
		}
	}
	for _, pk := range keys {
		r.removePendingDesiredLocked(pk)
	}
}

// retirePendingSourceAffectedLocked drops pending desired entries of source
// affected by received withdrawals or replacements (even identical bytes carry
// a newer message ID). Caller MUST hold peerMu.
func (r *RIBManager) retirePendingSourceAffectedLocked(source uint64, affected []affectedPrefix) {
	if r.replayPending.count == 0 {
		return
	}
	srcSet := r.replayPending.bySource[source]
	if len(srcSet) == 0 {
		return
	}
	affectedKeys := make(map[family.Family]map[replayPendingEntryKey]struct{})
	for _, ap := range affected {
		key, ok := ribOutRouteKeyForAction(ap.fam, ap.nlriBytes, ap.addPath, ap.withdraw)
		if !ok {
			continue
		}
		byFam := affectedKeys[ap.fam]
		if byFam == nil {
			byFam = make(map[replayPendingEntryKey]struct{})
			affectedKeys[ap.fam] = byFam
		}
		byFam[replayPendingEntryKey{key: key, addPath: ap.addPath}] = struct{}{}
	}
	var drop []replayPendingKey
	for pk := range srcSet {
		byFam := affectedKeys[pk.family]
		if len(byFam) == 0 {
			continue
		}
		entry, found := r.lookupPendingDesiredLocked(pk)
		if !found {
			continue
		}
		asRibOut := entry.asRibOutEntry()
		orig, ok := sentReceivedOwner(pk.family, pk.entry.key, &asRibOut)
		if !ok {
			continue
		}
		if _, hit := byFam[replayPendingEntryKey{key: orig.key, addPath: orig.addPath}]; hit {
			drop = append(drop, pk)
			continue
		}
		// If the source's received inventory no longer holds the exact revision, drop it.
		if current, _ := r.sentSourceState(pk.family, pk.entry.key, asRibOut); !current {
			drop = append(drop, pk)
		}
	}
	for _, pk := range drop {
		r.removePendingDesiredLocked(pk)
	}
}

// eachPendingOwnerLocked calls fn for every pending desired entry whose source
// is owner, whatever connection it arrived on, in fam (zero = every family). fn
// may change the entry's stale level and export input, which no index of the
// store reads. Caller MUST hold peerMu.
func (r *RIBManager) eachPendingOwnerLocked(owner uint64, fam family.Family, fn func(*pendingDesiredEntry)) {
	everyFam := fam == (family.Family{})
	for pk := range r.replayPending.bySource[owner] {
		if !everyFam && pk.family != fam {
			continue
		}
		entry, found := r.lookupPendingDesiredLocked(pk)
		if !found {
			continue
		}
		fn(entry)
	}
}

// eachPendingSourceLocked is eachPendingOwnerLocked for the entries that name
// the exact original connection source, as matchesSent does for a sent copy. No
// entry is behind source (sentBehindSourceLocked): the arrival of a later version
// drops the pending one (retirePendingSourceAffectedLocked). Caller MUST hold peerMu.
func (r *RIBManager) eachPendingSourceLocked(source ribPhysicalSource, fam family.Family, fn func(*pendingDesiredEntry)) {
	r.eachPendingOwnerLocked(source.owner, fam, func(entry *pendingDesiredEntry) {
		asSent := entry.asRibOutEntry()
		if source.matchesSent(&asSent) {
			fn(entry)
		}
	})
}

// markPendingSourceStaleLocked gives every pending desired entry of source in
// fam (zero = every family) the stale level its sent copies take. The entry is
// a route policy withholds, not one the source took back, so a restore owes it
// the level a never-withdrawn copy has. Caller MUST hold peerMu.
//
// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor
// from which the Long-Lived Graceful Restart Capability has not been received."
func (r *RIBManager) markPendingSourceStaleLocked(source ribPhysicalSource, fam family.Family, level uint8) {
	r.eachPendingSourceLocked(source, fam, func(entry *pendingDesiredEntry) {
		entry.staleLevel = level
	})
}

// attachPendingSourceCommunityLocked attaches community to the export input of
// every stale pending desired entry of source in fam, and with leastPreferred
// raises each to the LLGR level. It answers how many entries could not take the
// community; those keep their input and level. Caller MUST hold peerMu.
//
// RFC 9494 Section 4.2: "The helper router MUST attach the LLGR_STALE community to the stale routes being retained."
func (r *RIBManager) attachPendingSourceCommunityLocked(source ribPhysicalSource, fam family.Family, community []byte, leastPreferred bool) (missed int) {
	r.eachPendingSourceLocked(source, fam, func(entry *pendingDesiredEntry) {
		if !entry.attachStaleCommunity(community, leastPreferred) {
			missed++
		}
	})
	return missed
}

// markPendingOwnerStaleLocked is markPendingSourceStaleLocked for the operator
// command, which marks every connection of owner. Caller MUST hold peerMu.
//
// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor
// from which the Long-Lived Graceful Restart Capability has not been received."
func (r *RIBManager) markPendingOwnerStaleLocked(owner uint64, fam family.Family, level uint8) {
	r.eachPendingOwnerLocked(owner, fam, func(entry *pendingDesiredEntry) {
		entry.staleLevel = level
	})
}

// attachPendingOwnerCommunityLocked is attachPendingSourceCommunityLocked for
// the operator command, which decorates every connection of owner. Caller MUST
// hold peerMu, and MUST report a nonzero answer.
func (r *RIBManager) attachPendingOwnerCommunityLocked(owner uint64, fam family.Family, community []byte, leastPreferred bool) (missed int) {
	r.eachPendingOwnerLocked(owner, fam, func(entry *pendingDesiredEntry) {
		if !entry.attachStaleCommunity(community, leastPreferred) {
			missed++
		}
	})
	return missed
}

// attachStaleCommunity attaches community to a stale entry, and with
// leastPreferred raises it to the LLGR level. A fresh entry is left as it is and
// answers true. False is an entry that could not take the community and keeps
// its input and level.
func (p *pendingDesiredEntry) attachStaleCommunity(community []byte, leastPreferred bool) bool {
	if p.staleLevel == storage.StaleLevelFresh {
		return true
	}
	if !p.attachCommunity(community) {
		return false
	}
	if leastPreferred {
		p.staleLevel = storage.DepreferenceThreshold
	}
	return true
}

// attachCommunity replaces the entry's export input with one that also holds
// community. The new block is stored and in the entry before the old reference
// is dropped, so a false answer leaves the entry as it was. Snapshots taken by
// clone() own their own reference and keep the bytes they were taken with.
func (p *pendingDesiredEntry) attachCommunity(community []byte) bool {
	block, changed, ok := p.asRibOutEntry().inputWithCommunity(community)
	if !ok {
		return false
	}
	if changed {
		ref, err := pool.StoreSent(block)
		// refuse-by-default: guards attachPhysicalSourceCommunityCommand -- false is a route it counts into the operator error it answers the GR plugin
		if err != nil {
			return false
		}
		old := p.inputHandle // none unless the input was distinct
		p.inputKind = ribOutInputDistinct
		p.inputHandle = ref
		pool.ReleaseSent(old)
	}
	return true
}

// configuredRefreshEligible reports whether p belongs to the Configured phase
// of a selected refresh: config-static or direct (non-selected) local origin.
func (p *pendingDesiredEntry) configuredRefreshEligible() bool {
	return (p.configStatic || !p.selected) && p.localOrigin
}

// eachPendingDesiredLocked calls fn for each entry of dest in filterFam (zero =
// every family) whose source still desires the export. fn MUST NOT keep the entry
// or change the store. Caller MUST hold peerMu.
func (r *RIBManager) eachPendingDesiredLocked(dest replayDestSession, filterFam family.Family, fn func(*pendingDesiredEntry)) {
	everyFam := filterFam == (family.Family{})
	for fam, entries := range r.replayPending.byDest[dest] {
		if !everyFam && fam != filterFam {
			continue
		}
		for _, entry := range entries {
			if r.entryEligibleForPendingLocked(fam, entry.key, entry.asRibOutEntry()) {
				fn(entry)
			}
		}
	}
}

// collectConfiguredPendingLocked returns snapshots of the configured-phase local
// entries of fam for (destOwner, destSession), config-static or direct
// non-selected local origin, that hold a denial receipt. Caller MUST hold peerMu
// and MUST call release() on every returned entry after use.
func (r *RIBManager) collectConfiguredPendingLocked(destOwner, destSession uint64, fam family.Family) []*pendingDesiredEntry {
	var out []*pendingDesiredEntry
	r.eachPendingDesiredLocked(replayDestSession{owner: destOwner, session: destSession}, fam, func(entry *pendingDesiredEntry) {
		if entry.denialReceipt == "" {
			return
		}
		if entry.configuredRefreshEligible() {
			out = append(out, entry.clone())
		}
	})
	return out
}

// eachWithdrawnRouteLocked calls fn for each route that policy withdrew on
// target's session and that a refresh of filterFam (zero = every family) offers
// again. A route of excludedSource is left out, and zero excludes none. An
// uncaptured target has no session to hold one. fn has the limits of
// eachPendingDesiredLocked. Caller MUST hold peerMu.
//
// An entry with no denial receipt was withdrawn by a replay that had no
// transaction, and executeReplayTransition renews it.
func (r *RIBManager) eachWithdrawnRouteLocked(target replayDestination, filterFam family.Family, excludedSource uint64, fn func(*pendingDesiredEntry)) {
	if target.session == 0 {
		return
	}
	r.eachPendingDesiredLocked(replayDestSession{owner: target.owner, session: target.session}, filterFam, func(entry *pendingDesiredEntry) {
		if excludedSource != 0 && entry.sourceOwner == excludedSource {
			return
		}
		fn(entry)
	})
}

// collectWithdrawnRoutesLocked returns snapshots of the routes that
// eachWithdrawnRouteLocked names. Caller MUST hold peerMu and MUST give the answer
// to releasePendingDesired after use.
func (r *RIBManager) collectWithdrawnRoutesLocked(target replayDestination, fam family.Family, excludedSource uint64) []*pendingDesiredEntry {
	var out []*pendingDesiredEntry
	r.eachWithdrawnRouteLocked(target, fam, excludedSource, func(entry *pendingDesiredEntry) {
		out = append(out, entry.clone())
	})
	return out
}

// releasePendingDesired releases the snapshots of collectWithdrawnRoutesLocked.
// Caller MUST NOT use them afterwards.
func releasePendingDesired(entries []*pendingDesiredEntry) {
	for _, entry := range entries {
		entry.release()
	}
}

// pendingDesiredOfKeyLocked is collectWithdrawnRoutesLocked for the one key of fam
// on target's session, nil when no eligible entry holds it. A session has one
// ADD-PATH mode for a family, so at most one entry matches. The caller MUST hold
// peerMu and MUST call release() on a non-nil answer after use.
func (r *RIBManager) pendingDesiredOfKeyLocked(target replayDestination, fam family.Family, key ribOutKey) *pendingDesiredEntry {
	for _, addPath := range [...]bool{false, true} {
		entry, found := r.lookupPendingDesiredLocked(replayPendingKey{
			dest:   replayDestSession{owner: target.owner, session: target.session},
			family: fam,
			entry:  replayPendingEntryKey{key: key, addPath: addPath},
		})
		if !found {
			continue
		}
		if r.entryEligibleForPendingLocked(fam, key, entry.asRibOutEntry()) {
			return entry.clone()
		}
	}
	return nil
}

// configuredPendingFamiliesLocked returns the families that have live
// configured-phase pending desired entries (config-static or direct
// non-selected local origin) for (destOwner, destSession). Caller MUST hold
// peerMu.
func (r *RIBManager) configuredPendingFamiliesLocked(destOwner, destSession uint64) []family.Family {
	if r.replayPending.count == 0 {
		return nil
	}
	fams := r.replayPending.byDest[replayDestSession{owner: destOwner, session: destSession}]
	if len(fams) == 0 {
		return nil
	}
	var out []family.Family
	for fam, entries := range fams {
		for _, entry := range entries {
			if entry.configuredRefreshEligible() && entry.denialReceipt != "" {
				out = append(out, fam)
				break
			}
		}
	}
	return out
}

// pendingStaleLevelLocked computes the effective LLGR stale level for a
// pending desired entry. Caller MUST hold peerMu.
func (r *RIBManager) pendingStaleLevelLocked(entry *pendingDesiredEntry) uint8 {
	if entry == nil {
		return 0
	}
	_, receivedLLGRStale := r.sentSourceState(entry.family, entry.key, entry.asRibOutEntry())
	return storage.AdvertisedStaleLevel(entry.staleLevel, receivedLLGRStale)
}
