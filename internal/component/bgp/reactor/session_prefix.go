// Design: docs/architecture/core-design.md — prefix limit enforcement (RFC 4486)
// RFC: standards/rfc/short/rfc4271.md — Section 6.7, Cease terminates a peering for a local
// policy limit rather than a protocol error
// RFC: standards/rfc/short/rfc4486.md — Section 4, the "Maximum Number of Prefixes Reached"
// subcode, and the Data field of Figure 1 carrying AFI, SAFI and the upper bound
// RFC: standards/rfc/short/rfc8277.md — Sections 2.4 and 2.5, label-independent identity.
// Overview: session.go — Session struct and message processing loop
// Related: session_handlers.go — UPDATE handler calls prefix limit check

package reactor

import (
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// reportSourceBGP is the report bus source name for BGP-originated issues.
const reportSourceBGP = "bgp"

// The report-bus codes this file raises are doctor codes spelled in
// doctor_codes.go and registered as event codes in register_diagnostic.go. The
// subject of each is the peer address, except prefix-threshold, whose subject is
// "<addr>/<family>" so one warning stands per family. The route-count anomaly is
// an error (an event, not a state) because the drop already happened even if
// the count recovers.

// peerShowFix gives the operator the command to inspect the affected peer.
func peerShowFix(peerAddr string) string {
	var b textbuf.Buffer
	return b.Str(exampleShowBGPPeer).Str(" | limit peer ").Str(peerAddr).Str(" | extensive").String()
}

// prefixMaximumFix is the command that raises one family's prefix maximum,
// which is also the configuration change that recreates a peer held down after
// its prefix limit. owner names the peer as its configuration does
// (peerListenOwner).
func prefixMaximumFix(owner, fam string) string {
	var b textbuf.Buffer
	return b.Str("set ").Str(owner).Str(" session family ").Str(fam).Str(" prefix maximum <n>").String()
}

// prefixRefreshFix is the editor command that fetches a peer's prefix limits
// and their updated date from PeeringDB again.
func prefixRefreshFix(peerAddr string) string {
	return "update bgp peer " + peerAddr + " prefix"
}

// minRouteCountAnomalyThreshold is the minimum aggregate prefix count before
// the >50% drop anomaly check activates. Small peer tables (route-server
// clients, management peers) routinely fluctuate by large percentages without
// indicating a real problem.
const minRouteCountAnomalyThreshold int64 = 100

// raiseNotificationError pushes a notification-sent or notification-received
// error event onto the report bus. dir is "sent" or "received".
func raiseNotificationError(dir, peerAddr string, code, subcode uint8) {
	var reportCode string
	if dir == "sent" {
		reportCode = codeDoctorBGPNotificationSent
	} else {
		reportCode = codeDoctorBGPNotificationReceived
	}
	var b textbuf.Buffer
	report.RaiseErrorFix(
		reportSourceBGP,
		reportCode,
		peerAddr,
		b.Reset().Str("BGP NOTIFICATION ").Str(dir).Str(" (code ").Int(int64(code)).Str(" subcode ").Int(int64(subcode)).Str(")").String(),
		peerShowFix(peerAddr),
		map[string]any{"code": code, "subcode": subcode, "direction": dir},
	)
}

// raiseSessionDropped pushes a session-dropped error event onto the report
// bus. Called when the FSM leaves Established without a NOTIFICATION exchange,
// indicating an unexpected teardown (hold-timer expiry, TCP loss, peer FIN).
func raiseSessionDropped(peerAddr, reason string) {
	report.RaiseErrorFix(
		reportSourceBGP,
		codeDoctorBGPSessionDropped,
		peerAddr,
		"BGP session dropped: "+reason,
		peerShowFix(peerAddr),
		map[string]any{"reason": reason},
	)
}

// raiseSendHoldExpired pushes a send-hold-expired error event onto the report
// bus when the RFC 9687 Send Hold Timer ends a session: ze could send nothing to
// the peer for the whole duration.
func raiseSendHoldExpired(peerAddr string, duration time.Duration) {
	var b textbuf.Buffer
	report.RaiseErrorFix(
		reportSourceBGP,
		codeDoctorBGPSendHoldExpired,
		peerAddr,
		b.Str("send hold timer expired (RFC 9687): ze could send nothing to the peer for ").Str(duration.String()).Str(", so the session ended").String(),
		peerShowFix(peerAddr),
		map[string]any{"duration": duration.String()},
	)
}

// prefixThresholdSubject builds the composite report bus Subject for a
// per-(peer, family) prefix-threshold warning. The format is "<addr>/<family>"
// so the bus dedups per family even though the bus key is (Source, Code, Subject).
func prefixThresholdSubject(peerAddr, family string) string {
	return peerAddr + "/" + family
}

// raisePrefixThreshold pushes a prefix-threshold warning onto the report bus.
// The producer is responsible for hot-path dedup (prefixCounts.warned), so
// this is called only on the upward edge. owner names the peer as its
// configuration does (peerListenOwner), for the fix.
func raisePrefixThreshold(peerAddr, owner, fam string, count, warning, maximum uint32) {
	var b textbuf.Buffer
	report.RaiseWarningFix(
		reportSourceBGP,
		CodeDoctorBGPPrefixThreshold,
		prefixThresholdSubject(peerAddr, fam),
		b.Reset().Str(fam).Str(" prefix count ").Uint32(count).Str(" at or above warning threshold ").Uint32(warning).Str(" (max ").Uint32(maximum).Str(")").String(),
		prefixMaximumFix(owner, fam),
		map[string]any{
			"family":  fam,
			"count":   count,
			"warning": warning,
			"maximum": maximum,
		},
	)
}

// clearPrefixThreshold removes a prefix-threshold warning from the report bus.
// Called on the downward edge.
func clearPrefixThreshold(peerAddr, fam string) {
	report.ClearWarning(
		reportSourceBGP,
		CodeDoctorBGPPrefixThreshold,
		prefixThresholdSubject(peerAddr, fam),
	)
}

// raisePrefixHold pushes a prefix-hold warning onto the report bus when a peer
// is held down after a prefix-limit teardown. It stays raised for as long as the
// peer is held, which is until an operator recreates the peer, so `ze show
// warnings` and the login banner can tell a deliberate hold from a broken peer.
// The fix is the configuration change that recreates the peer once committed.
// owner names the peer as its configuration does (peerListenOwner).
func raisePrefixHold(peerAddr, owner, fam string) {
	var b textbuf.Buffer
	report.RaiseWarningFix(
		reportSourceBGP,
		codeDoctorBGPPrefixHold,
		peerAddr,
		b.Reset().Str("held down: ").Str(fam).Str(" exceeded its prefix maximum and asks for no reconnect").String(),
		prefixMaximumFix(owner, fam),
		map[string]any{"family": fam, "reconnect": PrefixReconnectNever.String()},
	)
}

// clearPrefixHold removes any prefix-hold warning for a peer. Called from
// Peer.cleanup, so a peer that stops or is recreated leaves no stale warning.
func clearPrefixHold(peerAddr string) {
	report.ClearWarning(reportSourceBGP, codeDoctorBGPPrefixHold, peerAddr)
}

// raisePrefixStale pushes a prefix-stale warning for a peer if its
// PrefixUpdated date is older than stalenessThreshold. Otherwise it clears
// any existing prefix-stale warning for the peer. Called at peer add and
// peer config reload.
func raisePrefixStale(peerAddr, prefixUpdated string, now time.Time) {
	if isPrefixDataStale(prefixUpdated, now) {
		report.RaiseWarningFix(
			reportSourceBGP,
			CodeDoctorBGPPrefixStale,
			peerAddr,
			"prefix data updated "+prefixUpdated+" (>180 days old)",
			prefixRefreshFix(peerAddr),
			map[string]any{"updated": prefixUpdated},
		)
		return
	}
	report.ClearWarning(reportSourceBGP, CodeDoctorBGPPrefixStale, peerAddr)
}

// clearPrefixStale removes any prefix-stale warning for a peer. Called on
// peer remove so cleared peers do not linger on the report bus.
func clearPrefixStale(peerAddr string) {
	report.ClearWarning(reportSourceBGP, CodeDoctorBGPPrefixStale, peerAddr)
}

// raiseRouteCountAnomaly pushes a route-count-anomaly error event onto the
// report bus when the aggregate received prefix count drops >50% in a single
// UPDATE. This is an error (event) because the drop already happened.
func raiseRouteCountAnomaly(peerAddr string, before, after int64) {
	var b textbuf.Buffer
	report.RaiseErrorFix(
		reportSourceBGP,
		codeDoctorBGPRouteCountAnomaly,
		peerAddr,
		b.Reset().Str("received prefix count dropped from ").Int(before).Str(" to ").Int(after).Str(" (>50% in one update)").String(),
		peerShowFix(peerAddr),
		map[string]any{"before": before, "after": after},
	)
}

// familyKey encodes an family.Family as a uint32 map key, avoiding fmt.Sprintf allocations
// on the hot path. Layout: AFI in upper 16 bits, SAFI in bits 8-15, lower 8 bits zero.
func familyKey(f family.Family) uint32 {
	return uint32(f.AFI)<<16 | uint32(f.SAFI)<<8
}

// familyFromKey is the inverse of familyKey. The walk that counts NLRI entries
// needs the family to pick the right framing, and the sections it walks carry
// only the key.
func familyFromKey(fk uint32) family.Family {
	return family.Family{AFI: family.AFI(fk >> 16), SAFI: family.SAFI(fk >> 8)}
}

// familyKeyString converts a "afi/safi" config string to the uint32 key used by prefixCounts.
// Returns 0, false if the string is not a recognized family.
func familyKeyString(s string) (uint32, bool) {
	f, ok := family.LookupFamily(s)
	if !ok {
		return 0, false
	}
	return familyKey(f), true
}

// prefixFamilyKey uses the identity the parser accepted. Settings constructed
// directly by an API caller can express their limits by registered name alone.
func (settings *PeerSettings) prefixFamilyKey(name string) (uint32, bool) {
	if settings.PrefixFamilies == nil {
		return familyKeyString(name)
	}
	fam, ok := settings.PrefixFamilies[name]
	return familyKey(fam), ok
}

// maxShortPrefixKeyLen is the largest wire prefix identity that packs losslessly
// into a uint64 alongside its 1-byte length tag (bits 56..63). Covers 100% of
// non-ADD-PATH IPv4 prefixes (1..5 octets) and IPv6 prefixes up to /48 (1..7
// octets).
const maxShortPrefixKeyLen = 7

// packShortPrefixKey packs a wire prefix identity of length 0..7 into a uint64
// with its length in the top byte, guaranteeing bijection across distinct
// lengths with zero heap allocations.
func packShortPrefixKey(key []byte) uint64 {
	v := uint64(len(key)) << 56
	for i, b := range key {
		v |= uint64(b) << (uint(i) * 8)
	}
	return v
}

// prefixCounts tracks the current number of received prefixes per family.
// Incremented on announced NLRIs, decremented on withdrawn NLRIs.
// Reset when the session is destroyed (Peer creates a new Session per connection).
// Keys are uint32 family keys (see familyKey) to avoid string allocations on the hot path.
type prefixCounts struct {
	counts map[uint32]int64
	warned map[uint32]bool // true once warning has been logged for a family (reset on drop below)

	// shortSets holds, per installed or retained family, every accepted NLRI
	// identity of length <= maxShortPrefixKeyLen (7 octets) packed into a uint64
	// via packShortPrefixKey. This covers all non-ADD-PATH IPv4 prefixes (1..5
	// octets) and IPv6 prefixes up to /48 (1..7 octets) in pointer-free Go map
	// buckets with zero per-prefix heap allocations.
	shortSets map[uint32]map[uint64]struct{}

	// sets holds, per installed or retained family, every accepted NLRI identity
	// longer than maxShortPrefixKeyLen octets (such as IPv6 /49../128, VPN, and
	// ADD-PATH prefixes >= 8 octets), including its negotiated ADD-PATH
	// identifier.
	//
	// Together shortSets[fk] and sets[fk] form one logical set per family whose
	// cardinality is setLen(fk) = len(shortSets[fk]) + len(sets[fk]).
	// counts[fk] is setLen(fk) for a PrefixCountInstalled family, always: the
	// installed count is the CARDINALITY OF A SET, never a tally of wire events.
	//
	// That is what the two reference implementations count. FRR reads
	// peer->pcount[afi][safi], which bgp_pcount_adjust maintains on path add and
	// delete. BIRD compares stats->imp_routes, which moves only when a route
	// enters or leaves the table. Neither can be moved by a peer re-announcing
	// one prefix, because neither counts the announcement.
	//
	// Both maps stay nil unless a family asked for installed or retained mode,
	// and each per-family inner map is allocated lazily on first insertion of a
	// key in its length class, so an IPv4-only peer never allocates sets[fk].
	sets map[uint32]map[string]struct{}

	// peakSet records the highest total cardinality (len(shortSets[fk]) +
	// len(sets[fk])) reached by each family's prefix set so
	// reclaimEmptyPrefixSets can delete empty maps that grew past
	// prefixSetReclaimMinPeak and release their Go map buckets.
	peakSet map[uint32]int

	// installed holds the family keys whose `count` leaf asked for
	// PrefixCountInstalled. Nil when no family did, which is the check every
	// UPDATE makes before it does anything different. Resolved ONCE, when the
	// session is built: reading the mode by family name per UPDATE would build a
	// string on the wire path (ai/rules/performance.md).
	installed map[uint32]bool

	// retained holds family keys on an rs-client peer that have a configured
	// maximum in offered mode (not already in installed). RFC 7947 Section 2.1
	// retains denied routes in Adj-RIB-In, so unique retained keys must stay
	// bounded by maximum even when unmatched withdrawals decrement the offered
	// tally, while leaving offered-mode count semantics intact.
	retained map[uint32]bool

	// limits holds each family's enforcement configuration under the uint32 key
	// the receive path carries. Resolved ONCE for the same reason installed is:
	// PrefixMaximum and PrefixWarning are keyed by "afi/safi" name, so answering
	// from them per UPDATE meant walking the name map and converting every key
	// until one matched. Nil when no family states a maximum.
	limits map[uint32]prefixLimit
}

// prefixLimit is one family's resolved enforcement configuration. A family is
// present in prefixCounts.limits if and only if it states a maximum, so
// presence IS the hasMax answer prefixConfigLookup returns.
type prefixLimit struct {
	name    string
	maximum uint32
	warning uint32
}

// newPrefixCounts builds the per-session prefix tally from the peer settings.
func newPrefixCounts(settings *PeerSettings) *prefixCounts {
	pc := &prefixCounts{
		counts:    make(map[uint32]int64),
		warned:    make(map[uint32]bool),
		installed: installedPrefixFamilies(settings),
		limits:    prefixLimits(settings),
	}
	if settings.RSClient && len(pc.limits) > 0 {
		for fk := range pc.limits {
			if pc.installed[fk] {
				continue
			}
			if pc.retained == nil {
				pc.retained = make(map[uint32]bool, len(pc.limits))
			}
			pc.retained[fk] = true
		}
	}
	return pc
}

// shortSetFor returns fk's packed short-key set, building the outer and inner
// maps lazily on first use. Only a family in installed or retained reaches here.
func (pc *prefixCounts) shortSetFor(fk uint32) map[uint64]struct{} {
	if pc.shortSets == nil {
		pc.shortSets = make(map[uint32]map[uint64]struct{}, len(pc.installed)+len(pc.retained))
	}
	set, ok := pc.shortSets[fk]
	if !ok {
		set = make(map[uint64]struct{})
		pc.shortSets[fk] = set
	}
	return set
}

// setFor returns fk's long-key set, building the outer and inner maps lazily on
// first use. Only a family in installed or retained reaches here.
func (pc *prefixCounts) setFor(fk uint32) map[string]struct{} {
	if pc.sets == nil {
		pc.sets = make(map[uint32]map[string]struct{}, len(pc.installed)+len(pc.retained))
	}
	set, ok := pc.sets[fk]
	if !ok {
		set = make(map[string]struct{})
		pc.sets[fk] = set
	}
	return set
}

// setLen returns the total number of distinct prefix identities currently held
// for fk across both the packed short-key set and the string long-key set.
func (pc *prefixCounts) setLen(fk uint32) int {
	return len(pc.shortSets[fk]) + len(pc.sets[fk])
}

// hasKey reports whether fk's prefix set currently holds the wire identity key.
func (pc *prefixCounts) hasKey(fk uint32, key []byte) bool {
	if len(key) <= maxShortPrefixKeyLen {
		_, ok := pc.shortSets[fk][packShortPrefixKey(key)]
		return ok
	}
	_, ok := pc.sets[fk][string(key)]
	return ok
}

// installedPrefixFamilies returns the family keys that asked for
// PrefixCountInstalled, or nil when none did.
func installedPrefixFamilies(settings *PeerSettings) map[uint32]bool {
	var out map[uint32]bool
	// The map is walked for its KEYS and read through the accessor, which is the
	// contract on the field (peer_settings.go): an absent or zero value is the
	// offered mode, and no site decides that twice.
	for fam := range settings.PrefixCount {
		if settings.prefixCountFor(fam) != PrefixCountInstalled {
			continue
		}
		fk, ok := settings.prefixFamilyKey(fam)
		if !ok {
			sessionLogger().Warn("prefix count: unrecognized family in config", "family", fam, "peer", settings.Address,
				"code", diagnostic.CodeDoctorInternalDefect, "fix", exampleShowErrors)
			reportPrefixFamilyDefect(settings, "count", fam)
			continue
		}
		if out == nil {
			out = make(map[uint32]bool)
		}
		out[fk] = true
	}
	return out
}

// prefixLimits resolves the "afi/safi" enforcement config into the uint32 family
// keys the receive path carries, or nil when no family states a maximum. A
// family's warning is read under the SAME config spelling that stated its
// maximum, so a warning written under a different spelling keeps the zero the
// name walk gave it.
//
// An unrecognized family name is reported here, once for the session, rather
// than on every lookup that walked past it.
func prefixLimits(settings *PeerSettings) map[uint32]prefixLimit {
	var out map[uint32]prefixLimit
	for fam, maximum := range settings.PrefixMaximum {
		fk, ok := settings.prefixFamilyKey(fam)
		if !ok {
			sessionLogger().Warn("prefix-maximum: unrecognized family in config", "family", fam, "peer", settings.Address,
				"code", diagnostic.CodeDoctorInternalDefect, "fix", exampleShowErrors)
			reportPrefixFamilyDefect(settings, "maximum", fam)
			continue
		}
		if out == nil {
			out = make(map[uint32]prefixLimit, len(settings.PrefixMaximum))
		}
		out[fk] = prefixLimit{name: fam, maximum: maximum, warning: settings.PrefixWarning[fam]}
	}
	return out
}

func reportPrefixFamilyDefect(settings *PeerSettings, field, name string) {
	var msg textbuf.Buffer
	msg.Str("Ze could not apply the prefix ").Str(field).Str(" for the unknown family ").Str(name).Str(" in the peer settings")
	report.RaiseErrorFixOnce(reportSourceBGP, diagnostic.CodeDoctorInternalDefect, settings.Address.String()+" prefix "+field,
		report.FitMessage(msg.String()), exampleShowErrors, time.Minute)
}

// totalCount returns the sum of all per-family prefix counts.
// Used to snapshot aggregate count before/after an UPDATE for anomaly detection.
func (pc *prefixCounts) totalCount() int64 {
	var total int64
	for _, c := range pc.counts {
		total += c
	}
	return total
}

// add adjusts the count for a family by delta (positive for announce, negative for withdraw).
// Count is clamped to 0 (cannot go negative from withdraw-more-than-announced).
func (pc *prefixCounts) add(fk uint32, delta int64) int64 {
	pc.counts[fk] += delta
	if pc.counts[fk] < 0 {
		pc.counts[fk] = 0
	}
	return pc.counts[fk]
}

// ipv4AddPathReceive returns whether ADD-PATH receive is negotiated for IPv4 unicast.
func ipv4AddPathReceive(neg *capability.Negotiated) bool {
	if neg == nil {
		return false
	}
	mode := neg.AddPathMode(capability.Family{
		AFI:  capability.AFIIPv4,
		SAFI: capability.SAFIUnicast,
	})
	return mode == capability.AddPathReceive || mode == capability.AddPathBoth
}

// prefixSection is one family section of one UPDATE: the raw NLRI bytes, the
// family they belong to, and whether they are announced or withdrawn.
// checkPrefixLimits collects every section of a message before it counts any of
// them: a PrefixCountInstalled family has to know whether the message survives
// before the count moves.
type prefixSection struct {
	fk       uint32
	bytes    []byte
	addPath  bool
	announce bool
}

// maxPrefixSections is how many family sections one UPDATE can carry: IPv4
// unicast withdrawn and announced from the body, plus one MP_UNREACH and one
// MP_REACH family. The array lives on the stack of checkPrefixLimits, so
// collecting the sections allocates nothing on the wire path.
const maxPrefixSections = 4

// collectPrefixSections points out at every family section of one UPDATE and
// returns how many entries it wrote. It changes no state and copies no bytes:
// each section is a view into the message payload.
//
// Withdrawals come first so that one UPDATE replacing prefixes (withdraw old,
// announce new) never reads as an overflow. The installed mode depends on that
// order too: it applies a family's withdrawals to the set before its
// announcements, so a message that frees a slot and fills it is judged on the
// set it leaves behind.
func (s *Session) collectPrefixSections(wu *wireu.WireUpdate, out *[maxPrefixSections]prefixSection) int {
	n := 0

	// Determine ADD-PATH state for IPv4 unicast body NLRI parsing.
	addPath := ipv4AddPathReceive(s.negotiated)
	ipv4Key := familyKey(family.IPv4Unicast)

	// IPv4 unicast body Withdrawn.
	if withdrawn, err := wu.Withdrawn(); err == nil && len(withdrawn) > 0 {
		out[n] = prefixSection{fk: ipv4Key, bytes: withdrawn, addPath: addPath}
		n++
	}

	// MP_UNREACH_NLRI (non-IPv4 families).
	if mpUnreach, err := wu.MPUnreach(); err == nil && mpUnreach != nil {
		fam := family.Family{
			AFI:  family.AFI(mpUnreach.AFI()),
			SAFI: family.SAFI(mpUnreach.SAFI()),
		}
		if wdBytes := mpUnreach.WithdrawnBytes(); len(wdBytes) > 0 {
			out[n] = prefixSection{fk: familyKey(fam), bytes: wdBytes, addPath: s.mpAddPathReceive(fam)}
			n++
		}
	}

	// IPv4 unicast body NLRI (announced).
	if announced, err := wu.NLRI(); err == nil && len(announced) > 0 {
		out[n] = prefixSection{fk: ipv4Key, bytes: announced, addPath: addPath, announce: true}
		n++
	}

	// MP_REACH_NLRI (non-IPv4 families).
	if mpReach, err := wu.MPReach(); err == nil && mpReach != nil {
		fam := family.Family{
			AFI:  family.AFI(mpReach.AFI()),
			SAFI: family.SAFI(mpReach.SAFI()),
		}
		if nlriBytes := mpReach.NLRIBytes(); len(nlriBytes) > 0 {
			out[n] = prefixSection{fk: familyKey(fam), bytes: nlriBytes, addPath: s.mpAddPathReceive(fam), announce: true}
			n++
		}
	}

	return n
}

// checkPrefixLimits counts NLRIs in the UPDATE and checks against configured limits.
// Returns:
//   - notif non-nil: maximum exceeded, teardown=true. Caller sends NOTIFICATION and closes.
//   - drop true: maximum exceeded, teardown=false. Caller skips plugin delivery (AC-27).
//   - both nil/false: within limits, proceed normally.
//
// An `offered` family (the default) counts wire events: every announced prefix
// raises the count, a prefix of an UPDATE this call then drops included, and
// every withdrawal lowers it whatever the outcome. An `installed` family is
// settled first, by applyInstalledPrefixSections, against the SET of prefixes
// that family holds, so a re-announcement of a prefix the peer already has
// moves nothing.
//
// The two modes therefore answer a refusal differently, and this function owns
// the difference. An installed family is put back exactly as it was, whichever
// family refused the message; an offered family keeps the count it took, which
// is the behavior every config written before the `count` leaf existed has.
//
// RFC 4486 Section 4: "Maximum Number of Prefixes Reached" -- Cease subcode 1.
func (s *Session) checkPrefixLimits(wu *wireu.WireUpdate) (notif *message.Notification, drop bool) {
	var buf [maxPrefixSections]prefixSection
	sections := buf[:s.collectPrefixSections(wu, &buf)]

	if s.prefixCounts == nil {
		var announced, withdrawn uint64
		for _, sec := range sections {
			n := uint64(countPrefixEntries(sec.fk, sec.bytes, sec.addPath, !sec.announce))
			if sec.announce {
				announced += n
			} else {
				withdrawn += n
			}
		}
		s.sessionPrefixes.add(announced, withdrawn)
		return nil, false
	}

	// The resolved limits, not the raw config map: a family whose name the
	// config spells wrong resolves to nothing, and prefixConfigLookup would
	// answer hasMax=false for it anyway.
	hasLimits := len(s.prefixCounts.limits) > 0

	// Snapshot aggregate prefix count before this UPDATE for anomaly detection.
	totalBefore := s.prefixCounts.totalCount()
	defer func() {
		if notif != nil {
			return // teardown path, anomaly check not useful
		}
		totalAfter := s.prefixCounts.totalCount()
		if totalBefore >= minRouteCountAnomalyThreshold && totalAfter*2 < totalBefore {
			raiseRouteCountAnomaly(s.peerLabel(), totalBefore, totalAfter)
		}
	}()

	var sectionCounts [maxPrefixSections]int
	var sectionCounted [maxPrefixSections]bool

	// Families that asked to count what ze installed are settled on the whole
	// message, before any of it is counted. A peer whose families all keep the
	// default never enters this branch.
	if len(s.prefixCounts.installed) > 0 || len(s.prefixCounts.retained) > 0 {
		// The journal outlives applyInstalledPrefixSections on purpose. The
		// offered loop below can still refuse this message, and by then every
		// installed family is already settled, so this function is the only
		// place that knows the message's final answer. Undoing the sets here is
		// what makes a refusal all-or-nothing across families rather than
		// all-or-nothing within the installed ones.
		defer func() {
			if notif != nil || drop {
				s.rollbackPrefixSets()
				s.restoreInstalledPrefixCounts(sections)
			}
			s.reclaimEmptyPrefixSets(sections)
			s.prefixSetWalk.shortSet = nil
			s.prefixSetWalk.set = nil
			clear(s.prefixSetJournal)
			s.prefixSetJournal = s.prefixSetJournal[:0]
		}()
		n, d := s.applyInstalledPrefixSections(sections, hasLimits, &sectionCounts, &sectionCounted)
		if n != nil {
			return n, d
		}
		if d {
			return nil, true
		}
	}

	for i, sec := range sections {
		if s.prefixCounts.installed[sec.fk] {
			continue // already applied above
		}
		count := sectionCounts[i]
		if !sectionCounted[i] {
			count = countPrefixEntries(sec.fk, sec.bytes, sec.addPath, !sec.announce)
			sectionCounts[i] = count
			sectionCounted[i] = true
		}
		delta := int64(count)
		if delta == 0 {
			continue
		}
		if !sec.announce {
			delta = -delta
		}
		// Withdrawals only decrement and never trigger enforcement.
		// Without limits, applyPrefixDelta just counts for anomaly detection.
		// A withdrawal is taken at face value here, for the reason and with the
		// consequence applyPrefixDelta states.
		if delta < 0 || !hasLimits {
			s.applyPrefixDelta(sec.fk, delta)
			continue
		}
		if n, d := s.applyPrefixCheck(sec.fk, delta); n != nil || d {
			return n, d
		}
	}

	var announced, withdrawn uint64
	for i, sec := range sections {
		if !sectionCounted[i] {
			continue
		}
		if sec.announce {
			announced += uint64(sectionCounts[i])
		} else {
			withdrawn += uint64(sectionCounts[i])
		}
	}
	s.sessionPrefixes.add(announced, withdrawn)

	return nil, false
}

// prefixSetChange is one mutation an UPDATE made to an installed or retained
// family's set. When isShort is true, shortKey holds the packed uint64 key
// directly so rollback allocates nothing. Otherwise entry is a VIEW into the
// message payload, so a change is only replayable while that message is being
// checked; checkPrefixLimits clears the journal before it returns, which is
// exactly that window.
type prefixSetChange struct {
	fk       uint32
	isShort  bool
	addPath  bool
	added    bool
	shortKey uint64
	entry    []byte
}

// applyInstalledPrefixSections settles every PrefixCountInstalled family of one
// UPDATE. It returns the same pair as applyPrefixCheck.
//
// The mode's whole content is here, and it is a SET, not a tally. Each installed
// family holds the registered identity of every NLRI it currently has, and its count
// is that set's size. So:
//
//   - a re-announcement of a prefix the peer already has moves nothing, which is
//     what a BGP implicit withdraw (RFC 4271 Section 3.1) actually does to a RIB;
//   - a withdrawal of a prefix ze never held moves nothing;
//   - a route refresh that replays the peer's whole table moves nothing.
//
// None of that is true of an event tally. What this counts is the cardinality of
// the prefixes the peer currently advertises, maintained as they enter and
// leave. It is not the size of any RIB: it is taken before import policy runs,
// so it is above what `show bgp` reports for a peer whose prefixes that
// policy rejects (mergeRibRouteCounts, plugins/cmd/peer/summary.go).
//
// A message REFUSED anywhere never moves any set, exactly as it never reaches
// the RIB (processMessage, session_read.go, returns before plugin delivery).
// Refusal is all-or-nothing across families, and the family that refuses need
// not be an installed one: the sets are mutated as the sections are read, and
// checkPrefixLimits keeps the journal alive until the whole message has an
// answer, so rollbackPrefixSets undoes every one of them whichever family said
// no. Counting a family of a message no reader can see would report prefixes
// that are not there.
//
// A family stops taking new prefixes the moment its set passes its maximum, so
// one over-limit message can grow a set to maximum+1 and no further. Without
// that bound a peer could make ze build a set the size of its message before
// throwing it away, and a Go map does not return its buckets when its entries go.
// The count this reports is therefore maximum+1: the size at which the family
// crossed its bound, not the size the whole message would have reached.
func (s *Session) applyInstalledPrefixSections(
	sections []prefixSection,
	hasLimits bool,
	sectionCounts *[maxPrefixSections]int,
	sectionCounted *[maxPrefixSections]bool,
) (*message.Notification, bool) {
	for i, sec := range sections {
		if !s.prefixCounts.installed[sec.fk] && !s.prefixCounts.retained[sec.fk] {
			continue
		}
		maximum, over, visited := s.applyInstalledPrefixSection(sec, hasLimits)
		sectionCounts[i] = visited
		sectionCounted[i] = true
		if !over {
			continue
		}
		// The set size is read before the caller's rollback runs, so the
		// operator is told the size at which the family crossed its bound.
		current := int64(s.prefixCounts.setLen(sec.fk))
		return s.reportPrefixExceeded(sec.fk, s.prefixFamilyName(sec.fk), current, maximum)
	}

	// Every installed family accepted the message, so each one's count is now
	// the size of its set. The delta is routed through the same two helpers the
	// offered mode uses, so the warning threshold, its clear, and the
	// ze_bgp_prefix_count gauge behave identically under both modes.
	for i, sec := range sections {
		if !s.prefixCounts.installed[sec.fk] || containsPrefixSectionFamily(sections[:i], sec.fk) {
			continue
		}
		delta := int64(s.prefixCounts.setLen(sec.fk)) - s.prefixCounts.counts[sec.fk]
		if delta == 0 {
			continue
		}
		if delta < 0 || !hasLimits {
			s.applyPrefixDelta(sec.fk, delta)
			continue
		}
		// The maximum was checked above on this same size, so this call cannot
		// refuse the message a second time. The answer is propagated rather
		// than discarded: a refusal here would mean two readings of one number
		// disagree, and enforcement wins over tidiness whenever they do.
		if n, d := s.applyPrefixCheck(sec.fk, delta); n != nil || d {
			return n, d
		}
	}
	return nil, false
}

// applyInstalledPrefixSection applies one section to its family's set, journals
// every change it makes, and reports whether the family crossed its maximum.
//
// Announcing a prefix the set already holds and withdrawing one it does not both
// journal nothing, which is what makes the count immune to a repeated
// announcement and to an unmatched withdrawal.
func (s *Session) applyInstalledPrefixSection(sec prefixSection, hasLimits bool) (maximum uint32, over bool, visited int) {
	if s.prefixSetVisit == nil {
		// A nil visitor would walk the section, count it, and change nothing, so
		// the family would report an empty set with no error anywhere.
		panic("BUG: applyInstalledPrefixSection: prefixSetVisit is unbound, so this Session did not come from NewSession")
	}

	if !sec.announce {
		if s.prefixCounts.setLen(sec.fk) == 0 {
			return 0, false, countPrefixEntries(sec.fk, sec.bytes, sec.addPath, true)
		}
	}

	w := &s.prefixSetWalk
	w.shortSet = s.prefixCounts.shortSets[sec.fk]
	w.set = s.prefixCounts.sets[sec.fk]
	w.fk = sec.fk
	w.announce = sec.announce
	w.addPath = sec.addPath
	w.keyFunc = nlrisplit.GetPrefixKey(familyFromKey(sec.fk))
	w.maximum = 0
	w.hasMax = false
	w.over = false

	if hasLimits && sec.announce {
		w.maximum, _, w.hasMax = s.prefixConfigLookup(sec.fk)
	}

	visited = forEachPrefixEntry(sec.fk, sec.bytes, sec.addPath, !sec.announce, s.prefixSetVisit)
	if sec.announce {
		if n := len(w.shortSet) + len(w.set); n > s.prefixCounts.peakSet[sec.fk] {
			if s.prefixCounts.peakSet == nil {
				s.prefixCounts.peakSet = make(map[uint32]int, len(s.prefixCounts.installed)+len(s.prefixCounts.retained))
			}
			s.prefixCounts.peakSet[sec.fk] = n
		}
	}
	w.shortSet = nil
	w.set = nil

	return w.maximum, w.over, visited
}

// prefixSetReclaimMinPeak is the peak cardinality at or above which an emptied
// per-family prefix set is deleted so Go can collect its map buckets.
const prefixSetReclaimMinPeak = 4096

// reclaimEmptyPrefixSets deletes per-family sets that grew to at least
// prefixSetReclaimMinPeak entries and have drained to zero, releasing Go map
// bucket allocations on long-lived sessions. shortSetFor and setFor recreate
// the maps lazily on the next announcement.
func (s *Session) reclaimEmptyPrefixSets(sections []prefixSection) {
	pc := s.prefixCounts
	if pc.peakSet == nil {
		return
	}
	for _, sec := range sections {
		if pc.peakSet[sec.fk] < prefixSetReclaimMinPeak {
			continue
		}
		if pc.setLen(sec.fk) != 0 {
			continue
		}
		delete(pc.shortSets, sec.fk)
		delete(pc.sets, sec.fk)
		delete(pc.peakSet, sec.fk)
	}
}

// prefixSetWalk is the state one call to applyInstalledPrefixSection hands its
// visitor. It is a field of the Session rather than a closure because the
// visitor reaches the family's splitter through a func value, which makes Go
// treat it as escaping: a closure built for each NLRI section would then be one
// heap allocation for every section of every inbound UPDATE. Bound once in
// NewSession, it is none.
//
// One section is walked at a time, on the session read goroutine. Section state
// is overwritten for each walk; identity scratch is reused by that same goroutine.
type prefixSetWalk struct {
	session    *Session
	shortSet   map[uint64]struct{}
	set        map[string]struct{}
	fk         uint32
	maximum    uint32
	announce   bool
	hasMax     bool
	over       bool
	addPath    bool
	keyFunc    nlrisplit.PrefixKeyFunc
	scratch    [nlrisplit.PrefixKeyScratchSize]byte
	pathInline [4 + nlrisplit.PrefixKeyScratchSize]byte
	pathKey    []byte
}

// visit applies one NLRI to the family's set and journals the change it makes.
// It stops changing anything once the family has crossed its maximum, which is
// the bound that stops one over-limit message from growing the set by its own
// length before the set is thrown away.
func (w *prefixSetWalk) visit(entry []byte) bool {
	if w.over {
		return true
	}
	// RFC 8277 Sections 2.4 and 2.5: labels and Compatibility do not name routes.
	key, err := w.identity(entry, w.addPath, !w.announce)
	if err != nil {
		return true // The registered key rejects malformed NLRIs; none enters the set.
	}
	if len(key) <= maxShortPrefixKeyLen {
		w.visitShort(packShortPrefixKey(key))
		return true
	}
	w.visitLong(key, entry)
	return true
}

// visitShort applies one packed uint64 identity (wire length <= 7 octets) to
// w.shortSet with zero heap allocations.
func (w *prefixSetWalk) visitShort(sk uint64) {
	if !w.announce {
		if _, held := w.shortSet[sk]; !held {
			return
		}
		delete(w.shortSet, sk)
		w.session.prefixSetJournal = append(w.session.prefixSetJournal, prefixSetChange{
			fk: w.fk, isShort: true, shortKey: sk,
		})
		return
	}
	if _, held := w.shortSet[sk]; held {
		return
	}
	if w.shortSet == nil {
		w.shortSet = w.session.prefixCounts.shortSetFor(w.fk)
	}
	w.shortSet[sk] = struct{}{}
	w.session.prefixSetJournal = append(w.session.prefixSetJournal, prefixSetChange{
		fk: w.fk, isShort: true, added: true, shortKey: sk,
	})
	w.over = w.hasMax && int64(len(w.shortSet)+len(w.set)) > int64(w.maximum)
}

// visitLong applies one long wire identity (> 7 octets) to w.set.
func (w *prefixSetWalk) visitLong(key, entry []byte) {
	if !w.announce {
		if _, held := w.set[string(key)]; !held {
			return
		}
		delete(w.set, string(key))
		w.session.prefixSetJournal = append(w.session.prefixSetJournal, prefixSetChange{
			fk: w.fk, addPath: w.addPath, entry: entry,
		})
		return
	}
	if _, held := w.set[string(key)]; held {
		return
	}
	if w.set == nil {
		w.set = w.session.prefixCounts.setFor(w.fk)
	}
	w.set[string(key)] = struct{}{}
	w.session.prefixSetJournal = append(w.session.prefixSetJournal, prefixSetChange{
		fk: w.fk, addPath: w.addPath, added: true, entry: entry,
	})
	w.over = w.hasMax && int64(len(w.shortSet)+len(w.set)) > int64(w.maximum)
}

// identity returns a borrowed registered key, retaining the negotiated Path ID.
// entry is one registered splitter's output, whose ADD-PATH width is checked
// here before any slice assumes it. Callers MUST copy a key they retain; the
// next call reuses scratch and pathKey. A pathKey holds at most one NLRI key
// plus its four-octet Path ID; its backing storage is reused.
//
// RFC 8277 Section 2.4: "Upon reception, the value of the Compatibility field
// MUST be ignored." Also: "If the procedures of [RFC7911] are being used, the
// respective values of the "path identifier" fields must match as well."
// Wire layout: [Path ID:4, if negotiated][native NLRI framing and value].
// The registered operation removes non-key fields from the native NLRI;
// the four Path ID octets precede the resulting key, including Path ID zero.
func (w *prefixSetWalk) identity(entry []byte, addPath, withdraw bool) ([]byte, error) {
	raw := entry
	if addPath {
		// RFC 7911 Section 3: "the NLRI encoding MUST be extended by prepending
		// the Path Identifier field, which is of four octets."
		if len(raw) < 4 {
			return nil, nlri.ErrPathIDTruncated
		}
		raw = raw[4:]
	}
	key, err := w.keyFunc(raw, w.scratch[:], withdraw)
	if err != nil {
		return nil, err
	}
	if !addPath {
		return key, nil
	}
	if len(key) == len(raw) && len(raw) > 0 && &key[0] == &raw[0] {
		return entry, nil // Opaque identity already includes the Path ID without copying.
	}
	if w.pathKey == nil {
		w.pathKey = w.pathInline[:0]
	}
	w.pathKey = slices.Grow(w.pathKey[:0], 4+len(key))
	w.pathKey = append(w.pathKey, entry[:4]...)
	w.pathKey = append(w.pathKey, key...)
	return w.pathKey, nil
}

// rollbackPrefixSets undoes every change this message made to an installed
// family's set, newest first. The order matters: a message that withdraws a
// prefix and announces it again journals a delete and then an insert over the
// same identity, and only replaying backwards puts that prefix back.
func (s *Session) rollbackPrefixSets() {
	for _, c := range slices.Backward(s.prefixSetJournal) {
		if c.isShort {
			set := s.prefixCounts.shortSets[c.fk]
			if c.added {
				delete(set, c.shortKey)
				continue
			}
			set[c.shortKey] = struct{}{}
			continue
		}
		set := s.prefixCounts.sets[c.fk]
		// Rebuild from the unchanged journal input, never the reused key scratch.
		// RFC 8277 Section 2.4 requires withdrawal context for Compatibility.
		s.prefixSetWalk.keyFunc = nlrisplit.GetPrefixKey(familyFromKey(c.fk))
		key, err := s.prefixSetWalk.identity(c.entry, c.addPath, !c.added)
		if err != nil {
			// Only successfully keyed entries are journaled, and neither the
			// message nor the registry changes during checkPrefixLimits.
			panic("BUG: rollbackPrefixSets: journaled route identity changed")
		}
		if c.added {
			delete(set, string(key))
			continue
		}
		set[string(key)] = struct{}{}
	}
}

// restoreInstalledPrefixCounts re-derives each installed family's count from its
// set, after rollbackPrefixSets has put the sets back. The count IS the size of
// the set, so restoring one without the other would leave the two readings of
// the same number disagreeing.
//
// It runs on every refusal, including one an installed family decided itself. In
// that case applyInstalledPrefixSections returned before it settled any count,
// so every delta here is zero and the walk changes nothing.
func (s *Session) restoreInstalledPrefixCounts(sections []prefixSection) {
	for i, sec := range sections {
		if !s.prefixCounts.installed[sec.fk] || containsPrefixSectionFamily(sections[:i], sec.fk) {
			continue
		}
		delta := int64(s.prefixCounts.setLen(sec.fk)) - s.prefixCounts.counts[sec.fk]
		if delta == 0 {
			continue
		}
		// applyPrefixDelta, never applyPrefixCheck: the pre-message count was
		// already inside the maximum, so putting it back can refuse nothing.
		s.applyPrefixDelta(sec.fk, delta)
	}
}

// containsPrefixSectionFamily reports whether fk already appears in sections.
// The caller uses it to settle each family once, on the first section that
// names it.
func containsPrefixSectionFamily(sections []prefixSection, fk uint32) bool {
	for _, sec := range sections {
		if sec.fk == fk {
			return true
		}
	}
	return false
}

// mpAddPathReceive returns whether ADD-PATH receive is negotiated for a given MP family.
func (s *Session) mpAddPathReceive(fam family.Family) bool {
	if s.negotiated == nil {
		return false
	}
	mode := s.negotiated.AddPathMode(fam)
	return mode == capability.AddPathReceive || mode == capability.AddPathBoth
}

// mpAddPathReceiveWire is mpAddPathReceive for an AFI and SAFI read off the wire.
// RFC 7606 treat-as-withdraw synthesis (message.SynthesizeWithdrawFamilies) frames a
// received labeled NLRI with it to rewrite the label stack as a Compatibility field.
func (s *Session) mpAddPathReceiveWire(afi uint16, safi uint8) bool {
	return s.mpAddPathReceive(family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)})
}

// prefixConfigLookup answers a uint32 family key from the limits the session
// resolved once at construction (prefixLimits). It sits on the receive path: an
// installed announce section reads the maximum before it inserts, and the settle
// loop reaches it again through applyPrefixCheck or applyPrefixDelta, so walking
// the name-keyed config map here was two linear scans per UPDATE per family.
func (s *Session) prefixConfigLookup(fk uint32) (maximum, warning uint32, hasMax bool) {
	limit, ok := s.prefixCounts.limits[fk]
	if !ok {
		return 0, 0, false
	}
	return limit.maximum, limit.warning, true
}

// familyString converts a uint32 family key back to "afi/safi" string for display/metrics.
// Only called on cold paths (logging, metrics, notifications).
func familyString(fk uint32) string {
	afi := family.AFI(fk >> 16)
	safi := family.SAFI((fk >> 8) & 0xFF)
	return family.Family{AFI: afi, SAFI: safi}.String()
}

// prefixFamilyName preserves the configured spelling for teardown policy,
// warnings and metrics even while a plugin's name registration is absent.
func (s *Session) prefixFamilyName(fk uint32) string {
	if limit, ok := s.prefixCounts.limits[fk]; ok {
		return limit.name
	}
	return familyString(fk)
}

// applyPrefixDelta adjusts a family's prefix count without checking thresholds.
// Used for withdrawals which only decrement and never trigger enforcement.
//
// KNOWN LIMITATION, accepted by the owner on 2026-09-03. Under the default
// `count offered` this decrements for every withdrawn NLRI, whether or not the
// family ever held it, so a peer that withdraws prefixes it never announced
// lowers the count while the Adj-RIB-In keeps what it has. Repeated, that lets
// the peer sit above its configured `maximum`.
//
// Ze accepts it, because no conformant peer produces it and the RFC gives the
// receiver nothing to enforce with. RFC 4271 Section 1.1 defines the subject of
// a withdrawal as "A previously advertised feasible route that is no longer
// available for use", and Section 4.3 says each withdrawn route "is identified
// by its destination (expressed as an IP prefix), which unambiguously
// identifies the route in the context of the BGP speaker - BGP speaker
// connection to which it has been previously advertised." Section 9 scopes the
// receiver's obligation to the same set: "the previously advertised routes,
// whose destinations (expressed as IP prefixes) are contained in this field,
// SHALL be removed from the Adj-RIB-In." A withdrawal naming anything else
// removes nothing, and no error, NOTIFICATION or counting rule is prescribed
// for it.
//
// So `offered` is a tally of announcements minus withdrawals, and it is NOT a
// measure of what the peer is holding in the RIB. An operator who needs the
// maximum to bound the RIB against a peer that breaks the rule above states
// `count installed` for the family, which counts a SET and therefore cannot be
// moved by a withdrawal of something the set does not hold
// (applyInstalledPrefixSection).
func (s *Session) applyPrefixDelta(fk uint32, delta int64) {
	current := s.prefixCounts.add(fk, delta)

	if s.prefixMetrics == nil && len(s.settings.PrefixWarning) == 0 {
		return
	}

	famName := s.prefixFamilyName(fk)
	s.setPrefixCountMetric(famName, current)

	_, warning, _ := s.prefixConfigLookup(fk)
	if warning > 0 && current < int64(warning) {
		if s.prefixCounts.warned[fk] {
			s.prefixCounts.warned[fk] = false
			s.setPrefixWarningExceededMetric(famName, 0)
			clearPrefixThreshold(s.peerLabel(), famName)
		}
	}
}

// applyPrefixCheck adjusts a family's prefix count and checks thresholds.
// Returns (notif, false) for teardown, (nil, true) for drop-without-teardown, (nil, false) for OK.
func (s *Session) applyPrefixCheck(fk uint32, delta int64) (*message.Notification, bool) {
	current := s.prefixCounts.add(fk, delta)

	// Update Prometheus gauge (cold path -- string conversion OK).
	famName := s.prefixFamilyName(fk)
	s.setPrefixCountMetric(famName, current)

	maximum, warning, hasMax := s.prefixConfigLookup(fk)
	if !hasMax {
		return nil, false
	}

	// Check warning threshold -- log once when crossing upward.
	if warning > 0 && current >= int64(warning) && current < int64(maximum) {
		if !s.prefixCounts.warned[fk] {
			s.prefixCounts.warned[fk] = true
			s.setPrefixWarningExceededMetric(famName, 1)
			raisePrefixThreshold(s.peerLabel(), peerListenOwner(s.settings), famName, uint32(current), warning, maximum) //nolint:gosec // current bounded by maximum (uint32) before this branch
			sessionLogger().Warn("prefix count reached warning threshold",
				"code", CodeDoctorBGPPrefixThreshold,
				"peer", s.settings.Address,
				"family", famName,
				"count", current,
				"warning", warning,
				"maximum", maximum,
			)
		}
	}

	// Check maximum.
	if current > int64(maximum) {
		return s.reportPrefixExceeded(fk, famName, current, maximum)
	}

	return nil, false
}

// reportPrefixExceeded logs and meters one family going past its maximum, and
// returns the enforcement answer: a NOTIFICATION for teardown, drop=true for
// warn-only. Both count modes reach it, so the operator reads the same line
// whichever one the family asked for, and `count` is the number the mode
// governs.
func (s *Session) reportPrefixExceeded(fk uint32, famName string, current int64, maximum uint32) (*message.Notification, bool) {
	teardown := s.settings.prefixTeardownFor(famName)
	s.incrPrefixExceededMetric(famName)
	// A single UPDATE can pass the maximum before any warning was raised.
	// Keep the actual refusal in recent events even if teardown clears the
	// session's standing warnings. Bound repeats while the peer overshoots.
	var msg textbuf.Buffer
	msg.Str(famName).Str(" prefix count ").Int(current).Str(" exceeded the maximum ").Uint32(maximum)
	if teardown {
		msg.Str(". Ze is ending the session.")
	} else {
		msg.Str(". Ze dropped the UPDATE.")
	}
	fix := prefixMaximumFix(peerListenOwner(s.settings), famName)
	report.RaiseErrorFixOnce(reportSourceBGP, CodeDoctorBGPPrefixThreshold,
		prefixThresholdSubject(s.peerLabel(), famName), report.FitMessage(msg.String()), fix, time.Minute)
	// The mode is on the line because the two modes report different numbers for
	// the same peer, and nothing else on an operator surface says which one
	// produced this one.
	sessionLogger().Error("prefix count exceeded maximum",
		"code", CodeDoctorBGPPrefixThreshold, "fix", fix,
		"peer", s.settings.Address,
		"family", famName,
		"count", current,
		"maximum", maximum,
		"mode", s.settings.prefixCountFor(famName).String(),
		"teardown", teardown,
	)

	if teardown {
		// Save the decision before a caller can roll back the count or retire
		// the session. A held peer will report these same values.
		s.prefixExceeded = prefixLimitError{Family: famName, Count: current, Maximum: maximum}
		s.incrPrefixTeardownMetric()
		// RFC 4486 Section 4, Figure 1: the last four octets of the Data field
		// are the "Prefix upper bound". They carry the configured maximum.
		// The count that crossed it is a different number. It goes to the log
		// line above. It MUST NOT go on the wire, because a peer reads that
		// field as ze's limit.
		return buildPrefixNotification(fk, maximum), false
	}
	// AC-27: teardown=false. Return drop=true to skip plugin delivery.
	// NLRIs beyond maximum are not installed in RIB or forwarded.
	return nil, true
}

// clearReportedWarnings emits report.ClearWarning for every prefix-threshold
// warning this session has raised. Called by Peer.runOnce in its teardown
// defer so warnings do not linger on the bus after the session ends.
//
// Walks prefixCounts.warned (the per-session dedup flag set) and clears the
// matching bus entries by composite subject.
//
// MUST be called only after the session's read goroutine has exited (i.e.,
// after Session.Run has returned). prefixCounts is documented as "only
// accessed from the session read goroutine", so calling this concurrently
// with that goroutine would race. The runOnce defer in peer_run.go is the
// only safe call site today.
func (s *Session) clearReportedWarnings() {
	if s.prefixCounts == nil {
		return
	}
	peerAddr := s.peerLabel()
	for fk, warned := range s.prefixCounts.warned {
		if !warned {
			continue
		}
		clearPrefixThreshold(peerAddr, s.prefixFamilyName(fk))
	}
}

// prefixLimitError records the decision that tore the session down.
//
// It WRAPS ErrPrefixLimitExceeded rather than replacing it, so every existing
// errors.Is(err, ErrPrefixLimitExceeded) on the reconnect path keeps matching.
// The reconnect logic reads the decision's family to resolve its own
// idle-timeout and retains the decision when the peer stays down.
type prefixLimitError struct {
	// Family is the "afi/safi" string of the family that exceeded its maximum.
	Family string
	// Count and Maximum are the observed count and effective maximum at the decision.
	Count   int64
	Maximum uint32
}

func (e *prefixLimitError) Error() string {
	var tb textbuf.Buffer
	return tb.Str("prefix limit exceeded for family ").Str(e.Family).String()
}

func (e *prefixLimitError) Unwrap() error { return ErrPrefixLimitExceeded }

// prefixTeardownCause copies the decision so a held peer can retain it after
// the session retires. Called on the session read goroutine.
func (s *Session) prefixTeardownCause() error {
	cause := s.prefixExceeded
	return &cause
}

// buildPrefixNotification builds a Cease/MaxPrefixes NOTIFICATION for one family.
//
// RFC 4486 Section 4, Figure 1: Data = AFI (2 octets) + SAFI (1 octet) + Prefix
// upper bound (4 octets). upperBound is the maximum the operator configured for
// this family, never the count that crossed it.
func buildPrefixNotification(fk, upperBound uint32) *message.Notification {
	afi := uint16(fk >> 16)
	safi := uint8((fk >> 8) & 0xFF)
	notif := &message.Notification{
		ErrorCode:    message.NotifyCease,
		ErrorSubcode: message.NotifyCeaseMaxPrefixes,
	}
	data := make([]byte, 7)
	data[0] = byte(afi >> 8)
	data[1] = byte(afi)
	data[2] = safi
	data[3] = byte(upperBound >> 24)
	data[4] = byte(upperBound >> 16)
	data[5] = byte(upperBound >> 8)
	data[6] = byte(upperBound)
	notif.Data = data
	return notif
}

// forEachPrefixEntry walks raw NLRI bytes and calls fn, when fn is non-nil, once
// per entry with that entry's WHOLE wire encoding, the ADD-PATH path identifier
// included. It returns how many entries it walked and stops at the first
// truncated one. The slice fn receives is a view into data; do not retain it
// past the message.
//
// Wire shape: RFC 4271 Section 4.3 for the length-then-value entry, RFC 7911
// Section 3 for the 4-octet path identifier in front of it.
//
// Framing and logical route identity are separate registry operations. The
// visitor receives wire bytes; prefixSetWalk.identity derives the installed key.
// RFC 8277 Section 2.4: "Upon reception, the value of the Compatibility field
// MUST be ignored." GetWithdraw frames exactly that field, not an S-bit stack.
func forEachPrefixEntry(fk uint32, data []byte, addPath, withdraw bool, fn func(entry []byte) bool) int {
	// RFC 9552 Section 8.2.6: "An implementation MUST have the means to limit
	// inbound updates." The means is the per-family prefix maximum, and it is only
	// a means if the number it compares is the number of NLRIs the peer sent.
	//
	// Use the family's registered framing for both offered and installed counts.
	// There is no CIDR approximation for an unregistered family.
	fam := familyFromKey(fk)
	var splitter nlrisplit.Splitter
	if withdraw {
		splitter = nlrisplit.GetWithdraw(fam)
	} else {
		splitter = nlrisplit.Get(fam)
	}
	if splitter != nil {
		// The splitter is a walk, so it visits the entries and counts them without
		// building a slice: a nil fn here costs nothing at all. A malformed section
		// stops at the corruption and returns what it visited before it. Counting
		// those is right: they are the NLRIs the peer did send, and RFC 7606 has
		// already ruled on the message by the time this runs.
		count, _ := splitter(data, addPath, fn)
		return count
	}

	return 0
}

// countPrefixEntries counts entries using registered announcement or withdrawal
// framing without materializing NLRI slices.
func countPrefixEntries(fk uint32, data []byte, addPath, withdraw bool) int {
	return forEachPrefixEntry(fk, data, addPath, withdraw, nil)
}

// --- Prometheus metric helpers ---
// All are no-ops when prefixMetrics is nil (metrics not enabled) or retired.

// prefixMetricKey identifies one (family, mode) series tuple emitted for a peer
// on the four count-derived prefix-limit metric vectors.
type prefixMetricKey struct {
	family string
	mode   PrefixCountMode
}

func (s *Session) peerLabel() string {
	return s.settings.Address.String()
}

func (s *Session) prefixMetricsActive() bool {
	return s.prefixMetrics != nil && (s.prefixMetricsRetired == nil || !s.prefixMetricsRetired.Load())
}

func (s *Session) recordPrefixMetricEmission(fam string, mode PrefixCountMode) {
	if s.onPrefixMetricFamily == nil {
		return
	}
	key := prefixMetricKey{family: fam, mode: mode}
	if _, seen := s.emittedPrefixMetrics[key]; seen {
		return
	}
	if s.emittedPrefixMetrics == nil {
		s.emittedPrefixMetrics = make(map[prefixMetricKey]struct{}, 2)
	}
	s.emittedPrefixMetrics[key] = struct{}{}
	s.onPrefixMetricFamily(fam, mode)
}

func (s *Session) setPrefixCountMetric(family string, count int64) {
	if !s.prefixMetricsActive() {
		return
	}
	mode := s.settings.prefixCountFor(family)
	s.recordPrefixMetricEmission(family, mode)
	modeLabel := mode.String()
	peerAddr := s.peerLabel()
	s.prefixMetrics.prefixCount.With(peerAddr, family, modeLabel).Set(float64(count))

	// Update ratio: count / maximum.
	if maximum, ok := s.settings.PrefixMaximum[family]; ok && maximum > 0 {
		s.prefixMetrics.prefixRatio.With(peerAddr, family, modeLabel).Set(float64(count) / float64(maximum))
	}
}

func (s *Session) setPrefixWarningExceededMetric(family string, val float64) {
	if !s.prefixMetricsActive() {
		return
	}
	mode := s.settings.prefixCountFor(family)
	s.recordPrefixMetricEmission(family, mode)
	s.prefixMetrics.prefixWarningExceeded.With(s.peerLabel(), family, mode.String()).Set(val)
}

func (s *Session) incrPrefixExceededMetric(family string) {
	if !s.prefixMetricsActive() {
		return
	}
	mode := s.settings.prefixCountFor(family)
	s.recordPrefixMetricEmission(family, mode)
	s.prefixMetrics.prefixExceededTotal.With(s.peerLabel(), family, mode.String()).Inc()
}

func (s *Session) incrPrefixTeardownMetric() {
	if !s.prefixMetricsActive() {
		return
	}
	s.prefixMetrics.prefixTeardownTotal.With(s.peerLabel()).Inc()
}

func oppositePrefixCountMode(mode PrefixCountMode) PrefixCountMode {
	if mode == PrefixCountInstalled {
		return PrefixCountOffered
	}
	return PrefixCountInstalled
}

func deletePrefixModeSeries(m *reactorMetrics, peerAddr, fam string, mode PrefixCountMode) {
	modeLabel := mode.String()
	m.prefixCount.Delete(peerAddr, fam, modeLabel)
	m.prefixRatio.Delete(peerAddr, fam, modeLabel)
	m.prefixWarningExceeded.Delete(peerAddr, fam, modeLabel)
	m.prefixExceededTotal.Delete(peerAddr, fam, modeLabel)
}

// recordPrefixMetricFamily records that this Peer has emitted count-derived
// prefix metrics for (fam, mode). Called at most once per (fam, mode) per
// Session from the session read goroutine.
func (p *Peer) recordPrefixMetricFamily(fam string, mode PrefixCountMode) {
	p.prefixMetricsMu.Lock()
	if p.prefixMetricEmitted == nil {
		p.prefixMetricEmitted = make(map[prefixMetricKey]struct{}, 2)
	}
	p.prefixMetricEmitted[prefixMetricKey{family: fam, mode: mode}] = struct{}{}
	p.prefixMetricsMu.Unlock()
}

// snapshotPrefixMetricFamilies returns all (family, mode) pairs this Peer has
// emitted. Safe for concurrent use with recordPrefixMetricFamily.
func (p *Peer) snapshotPrefixMetricFamilies() []prefixMetricKey {
	p.prefixMetricsMu.Lock()
	if len(p.prefixMetricEmitted) == 0 {
		p.prefixMetricsMu.Unlock()
		return nil
	}
	out := make([]prefixMetricKey, 0, len(p.prefixMetricEmitted))
	for k := range p.prefixMetricEmitted {
		out = append(out, k)
	}
	p.prefixMetricsMu.Unlock()
	return out
}

// hasEmittedPrefixMetric reports whether this Peer has emitted count-derived
// prefix metrics for (fam, mode). Safe for concurrent use.
func (p *Peer) hasEmittedPrefixMetric(fam string, mode PrefixCountMode) bool {
	p.prefixMetricsMu.Lock()
	_, ok := p.prefixMetricEmitted[prefixMetricKey{family: fam, mode: mode}]
	p.prefixMetricsMu.Unlock()
	return ok
}

// collectPeerPrefixMetrics gathers every (family, mode) tuple and family name
// that peer either configured or emitted on prefix-limit metrics.
func collectPeerPrefixMetrics(settings *PeerSettings, emitted []prefixMetricKey) (map[prefixMetricKey]struct{}, map[string]struct{}) {
	modeKeys := make(map[prefixMetricKey]struct{}, len(emitted))
	families := make(map[string]struct{}, len(emitted))
	for _, k := range emitted {
		modeKeys[k] = struct{}{}
		families[k.family] = struct{}{}
	}
	if settings != nil {
		for fam := range settings.PrefixMaximum {
			modeKeys[prefixMetricKey{family: fam, mode: settings.prefixCountFor(fam)}] = struct{}{}
			families[fam] = struct{}{}
		}
		for fam := range settings.PrefixWarning {
			modeKeys[prefixMetricKey{family: fam, mode: settings.prefixCountFor(fam)}] = struct{}{}
			families[fam] = struct{}{}
		}
		for fam := range settings.PrefixCount {
			modeKeys[prefixMetricKey{family: fam, mode: settings.prefixCountFor(fam)}] = struct{}{}
			families[fam] = struct{}{}
		}
	}
	return modeKeys, families
}

// deletePeerPrefixMetrics removes all per-family prefix-limit metric series
// owned by peer that are not owned by another active peer sharing the same
// peer label. Caller MUST hold r.mu (read or write). Called from
// Reactor.removalLocked immediately after peer.stopping.Store(true) across all
// four peer-removal paths.
func deletePeerPrefixMetrics(r *Reactor, peer *Peer) {
	if r == nil {
		return
	}
	if peer == nil {
		return
	}
	r.deleteUnownedPeerPrefixMetricsLocked(peer, peer.Settings(), peer.snapshotPrefixMetricFamilies())
}

// activePeersAtLabelLocked returns all non-stopping peers in r.peers other than
// exclude whose Prometheus peer label equals label. Caller MUST hold r.mu.
func (r *Reactor) activePeersAtLabelLocked(exclude *Peer, label string) []*Peer {
	var activeSameAddr []*Peer
	for _, other := range r.peers {
		if other == exclude {
			continue
		}
		if other.stopping.Load() {
			continue
		}
		if other.peerAddrLabel() == label {
			activeSameAddr = append(activeSameAddr, other)
		}
	}
	return activeSameAddr
}

// deleteUnownedPeerPrefixMetricsLocked deletes every candidate (family, mode)
// count-derived series and static maximum/warning gauge belonging to peer that
// is not currently owned by another active peer at the same peer label.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) deleteUnownedPeerPrefixMetricsLocked(peer *Peer, settings *PeerSettings, emitted []prefixMetricKey) {
	rm := r.rmetrics
	if rm == nil {
		return
	}
	modeKeys, families := collectPeerPrefixMetrics(settings, emitted)
	if len(modeKeys) == 0 && len(families) == 0 {
		return
	}
	label := peer.peerAddrLabel()
	activeSameAddr := r.activePeersAtLabelLocked(peer, label)

	for key := range modeKeys {
		owned := false
		for _, other := range activeSameAddr {
			if peerOwnsPrefixMetricMode(other, key.family, key.mode) {
				owned = true
				break
			}
		}
		if !owned {
			deletePrefixModeSeries(rm, label, key.family, key.mode)
		}
	}
	for fam := range families {
		maxOwned := false
		warnOwned := false
		for _, other := range activeSameAddr {
			otherSettings := other.Settings()
			if otherSettings == nil {
				continue
			}
			if _, ok := otherSettings.PrefixMaximum[fam]; ok {
				maxOwned = true
			}
			if _, ok := otherSettings.PrefixWarning[fam]; ok {
				warnOwned = true
			}
		}
		if !maxOwned {
			rm.prefixMaximum.Delete(label, fam)
		}
		if !warnOwned {
			rm.prefixWarning.Delete(label, fam)
		}
	}
}

// peerOwnsPrefixMetricMode reports whether an active peer currently owns the
// (fam, mode) count-derived metric series, either via its configured family
// mode or because it has already emitted that tuple.
func peerOwnsPrefixMetricMode(peer *Peer, fam string, mode PrefixCountMode) bool {
	if peer.hasEmittedPrefixMetric(fam, mode) {
		return true
	}
	settings := peer.Settings()
	if settings == nil {
		return false
	}
	_, hasMax := settings.PrefixMaximum[fam]
	_, hasWarn := settings.PrefixWarning[fam]
	_, hasCount := settings.PrefixCount[fam]
	if !hasMax && !hasWarn && !hasCount {
		return false
	}
	return settings.prefixCountFor(fam) == mode
}

// cleanupPrefixMetrics deletes any residual per-family prefix metric series
// written by this Peer in the narrow window before Peer.stopping was observed.
// Called from Peer.cleanup() after Session.Run has exited so no further writes
// from this Peer can occur.
//
// Only runs for peers marked prefixMetricsRemoved in Reactor.removalLocked
// (already deleted from r.peers). Peers stopped directly by Reactor.cleanup
// while r.mu.Lock() is held leave prefixMetricsRemoved false so cleanup()
// never acquires r.mu.RLock() and cannot deadlock reactor shutdown.
//
// Lock ordering: p.mu (released) -> p.prefixMetricsMu (released) -> r.mu.RLock
// -> other.mu / other.prefixMetricsMu (released) -> Prometheus vector Delete (leaf).
// Caller MUST NOT hold p.mu or r.mu.
func (p *Peer) cleanupPrefixMetrics() {
	if !p.prefixMetricsRemoved.Load() {
		return
	}
	p.mu.RLock()
	r := p.reactor
	settings := p.settings
	p.mu.RUnlock()
	if r == nil {
		return
	}
	emitted := p.snapshotPrefixMetricFamilies()
	if settings == nil && len(emitted) == 0 {
		return
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	r.deleteUnownedPeerPrefixMetricsLocked(p, settings, emitted)
}

// setPrefixConfigMetricsLocked publishes static prefix gauges for peer and
// retires opposite-mode series for each configured family unless another active
// peer sharing the same IP label owns that opposite mode. Caller MUST hold r.mu.
func (r *Reactor) setPrefixConfigMetricsLocked(peer *Peer, settings *PeerSettings, now time.Time) {
	if r.rmetrics == nil {
		return
	}
	peerAddr := settings.Address.String()
	setPrefixStaticConfigMetrics(r.rmetrics, peerAddr, settings, now)
	activeSameAddr := r.activePeersAtLabelLocked(peer, peerAddr)
	retireOpposite := func(fam string) {
		opp := oppositePrefixCountMode(settings.prefixCountFor(fam))
		for _, other := range activeSameAddr {
			if peerOwnsPrefixMetricMode(other, fam, opp) {
				return
			}
		}
		deletePrefixModeSeries(r.rmetrics, peerAddr, fam, opp)
	}
	for fam := range settings.PrefixMaximum {
		retireOpposite(fam)
	}
	for fam := range settings.PrefixWarning {
		retireOpposite(fam)
	}
	for fam := range settings.PrefixCount {
		retireOpposite(fam)
	}
}

// setPrefixStaticConfigMetrics publishes the static prefix configuration gauges
// and staleness gauge for a peer without retiring opposite-mode series.
func setPrefixStaticConfigMetrics(m *reactorMetrics, peerAddr string, settings *PeerSettings, now time.Time) {
	if m == nil {
		return
	}
	for fam, maximum := range settings.PrefixMaximum {
		m.prefixMaximum.With(peerAddr, fam).Set(float64(maximum))
	}
	for fam, warning := range settings.PrefixWarning {
		m.prefixWarning.With(peerAddr, fam).Set(float64(warning))
	}

	// Staleness: set metric based on the oldest per-family updated date, so the
	// gauge stays set while any one family is stale.
	setPrefixStaleMetric(m, peerAddr, settings.oldestPrefixUpdated(), now)
}

// stalenessThreshold is the age beyond which prefix data is considered stale.
const stalenessThreshold = 180 * 24 * time.Hour // 6 months

// isPrefixDataStale reports whether a prefix updated timestamp is older than 6 months.
// Returns false for empty timestamps (manually configured, no staleness tracking).
func isPrefixDataStale(updated string, now time.Time) bool {
	if updated == "" {
		return false
	}
	t, err := time.Parse(time.DateOnly, updated)
	if err != nil {
		return false
	}
	return now.Sub(t) > stalenessThreshold
}

// setPrefixStaleMetric sets the ze_bgp_prefix_stale gauge for a peer.
func setPrefixStaleMetric(m *reactorMetrics, peerAddr, updated string, now time.Time) {
	if m == nil {
		return
	}
	val := float64(0)
	if isPrefixDataStale(updated, now) {
		val = 1
	}
	m.prefixStale.With(peerAddr).Set(val)
}
