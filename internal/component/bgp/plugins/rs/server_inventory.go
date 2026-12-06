// Design: docs/architecture/core-design.md -- peer-down route inventory for route server
// Overview: server.go -- route server plugin orchestration
// Related: server_withdrawal.go -- withdrawal map management and NLRI walking

package rs

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"sync"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// nlriRecord is a compact representation of one NLRI extracted from a wire
// UPDATE before forwarding. For unicast families, prefix is set (16 bytes,
// no allocation). For non-unicast families, nlriStr is set (allocating but
// rare in the grouped-input benchmark). wireForm and addPath carry the same
// meaning as on withdrawalKey (server.go).
type nlriRecord struct {
	fam        family.Family
	familyName string
	action     string // actionAdd or actionDel
	prefix     netip.Prefix
	nlriStr    string // non-empty only for non-unicast families
	nativeKey  string // registered VPN identity, excluding label/Compatibility
	wireForm   bool   // nlriStr is hex of one NLRI, not a text token
	addPath    bool   // wireForm hex carries a 4-octet path identifier
	// cidrKeyed says the route is keyed by prefix and pathID, because its
	// family names routes by a CIDR (nlrisplit.KeysByCIDR). An announcement
	// keeps its hex in nlriStr for the peer-down withdrawal.
	cidrKeyed bool
	pathID    uint32
}

// nlriInventoryFailure records one non-fatal NLRI split or withdrawal-identity
// rejection observed during extractWireNLRIRecords so processForward can record
// runtime doctor state and raise a transient event off the allocation path.
type nlriInventoryFailure struct {
	fam    family.Family
	reason string
}

// nlriRecords holds one extraction's records and CIDR scratch together so the
// registered CIDR decoder cannot make a scratch allocation for each NLRI.
type nlriRecords struct {
	records            []nlriRecord
	splitFailures      []nlriInventoryFailure
	withdrawalFailures []nlriInventoryFailure
	scratch            [nlrisplit.PrefixKeyScratchSize]byte
	sourcePolicyEpoch  uint64
	sourceReceipt      uint64
	sourceConnection   uint64
	sourceOwner        uint64
	msgID              uint64
	noLLGR             bool
}

// nlriRecordPool amortizes records and scratch allocation for NLRI extraction.
// Typical grouped UPDATEs carry 100-200 IPv4 prefixes; initial capacity 256
// covers the common case without resize.
var nlriRecordPool = sync.Pool{
	New: func() any {
		return &nlriRecords{records: make([]nlriRecord, 0, 256)}
	},
}

// The refusals of extractWireNLRIRecords. Each names why no record set exists,
// so a caller never reads a refusal as an UPDATE that carried no NLRI.
var (
	errNoWireUpdate           = errors.New("the message carries no wire UPDATE")
	errUnknownEncodingContext = errors.New("the UPDATE names an encoding context the registry does not hold, so its ADD-PATH layout is unknown")
	errNLRIRecordPool         = errors.New("the NLRI record pool returned a value of another type")
)

// extractWireNLRIRecords extracts compact NLRI records from a raw wire UPDATE.
// MUST be called BEFORE forwarding (buffer lifetime safety: cache eviction can
// free the pool buffer backing msg.WireUpdate after ForwardCached).
// The caller MUST call returnNLRIRecords when done with the pooled handle.
// It refuses with an error, and returns no handle, when msg carries no wire
// UPDATE or names an encoding context the registry does not hold.
func extractWireNLRIRecords(msg *bgptypes.RawMessage) (*nlriRecords, error) {
	if msg.WireUpdate == nil {
		return nil, errNoWireUpdate
	}
	wu := msg.WireUpdate

	// RFC 7911 Section 3: read ADD-PATH from the UPDATE, not its attribute
	// section, which a withdraw-only UPDATE does not have.
	encCtx, known := msg.SourceEncodingContext()
	if !known {
		return nil, fmt.Errorf("%w: context %d", errUnknownEncodingContext, wu.SourceCtxID())
	}

	sp, ok := nlriRecordPool.Get().(*nlriRecords)
	if !ok {
		return nil, errNLRIRecordPool
	}
	sp.records = sp.records[:0]
	sp.splitFailures = sp.splitFailures[:0]
	sp.withdrawalFailures = sp.withdrawalFailures[:0]
	sp.sourcePolicyEpoch = msg.SourcePolicyEpoch
	sp.sourceReceipt = msg.SourceReceipt
	sp.sourceConnection = msg.SourceConnectionID
	sp.sourceOwner = msg.SourceOwner
	sp.msgID = msg.MessageID
	sp.noLLGR = wireNoLLGR(msg.AttrsWire)

	// Withdrawn records are appended BEFORE announced ones, and the order is
	// load-bearing: every consumer walks this slice in order, and
	// applyNLRIRecords applies each record to a prefix-keyed map. RFC 4271
	// Section 4.3 says an UPDATE naming one prefix in both WITHDRAWN ROUTES and NLRI is
	// treated as though WITHDRAWN did not name it, so the "add" has to land last
	// (RFC4271-4.3-5, RFC4271-4.3-7). Appending adds first deleted that prefix from the
	// map, so a route the peer is still announcing would never be withdrawn when the
	// peer goes down.
	addPathV4 := encCtx != nil && encCtx.AddPath(family.IPv4Unicast)

	// MP_UNREACH_NLRI -- withdrawn routes.
	if mp, err := wu.MPUnreach(); err == nil && mp != nil {
		fam := mp.Family()
		addPath := encCtx != nil && encCtx.AddPath(fam)
		if isUnicast(fam) {
			sp.records = appendUnicastRecords(sp.records, fam, fam.String(), mp.NLRIIterator(addPath), addPath, actionDel)
		} else {
			nlris, nlriErr := mp.NLRIs(addPath)
			sp.records = appendAllocatingUnreachRecords(sp.records, fam, nlris, nlriErr, sp.scratch[:], &sp.splitFailures, &sp.withdrawalFailures)
		}
	}

	// IPv4 body Withdrawn -- withdrawn routes.
	if iter, err := wu.WithdrawnIterator(addPathV4); err == nil && iter != nil {
		sp.records = appendUnicastRecords(sp.records, family.IPv4Unicast, "ipv4/unicast", iter, addPathV4, actionDel)
	}

	// MP_REACH_NLRI -- announced routes.
	if mp, err := wu.MPReach(); err == nil && mp != nil {
		fam := mp.Family()
		addPath := encCtx != nil && encCtx.AddPath(fam)
		if isUnicast(fam) {
			sp.records = appendUnicastRecords(sp.records, fam, fam.String(), mp.NLRIIterator(addPath), addPath, actionAdd)
		} else {
			sp.records = appendAllocatingRecords(sp.records, fam, mp, addPath, actionAdd, sp.scratch[:], &sp.splitFailures, &sp.withdrawalFailures)
		}
	}

	// IPv4 body NLRIs -- announced routes.
	if iter, err := wu.NLRIIterator(addPathV4); err == nil && iter != nil {
		sp.records = appendUnicastRecords(sp.records, family.IPv4Unicast, "ipv4/unicast", iter, addPathV4, actionAdd)
	}

	return sp, nil
}

// returnNLRIRecords MUST be called after extractWireNLRIRecords. The caller MUST
// stop using the handle and its records before returning it to the pool.
func returnNLRIRecords(sp *nlriRecords) {
	if sp == nil {
		return
	}
	sp.records = sp.records[:0]
	sp.splitFailures = sp.splitFailures[:0]
	sp.withdrawalFailures = sp.withdrawalFailures[:0]
	nlriRecordPool.Put(sp)
}

// appendUnicastRecords appends compact prefix records from an NLRIIterator.
// Uses netip.PrefixFrom for zero-allocation prefix extraction. addPath MUST be
// the value the iterator was built with: the source session's ADD-PATH receive
// state for f.
//
// RFC 7911 Section 5: "a new advertisement for a given address prefix and a
// given Path Identifier replaces a previous advertisement for the same address
// prefix and Path Identifier." Under ADD-PATH each record keeps its Path
// Identifier, so recordKey tells two paths of one prefix apart.
func appendUnicastRecords(records []nlriRecord, f family.Family, famName string, iter *nlri.NLRIIterator, addPath bool, action string) []nlriRecord {
	if iter == nil {
		return records
	}
	isV6 := famName == "ipv6/unicast" || famName == family.IPv6Unicast.String()
	for {
		raw, pathID, ok := iter.Next()
		if !ok {
			break
		}
		if len(raw) == 0 {
			continue
		}
		bitLen := int(raw[0])
		addrBytes := raw[1:]
		var p netip.Prefix
		if isV6 {
			var addr [16]byte
			copy(addr[:], addrBytes)
			p = netip.PrefixFrom(netip.AddrFrom16(addr), bitLen)
		} else {
			var addr [4]byte
			copy(addr[:], addrBytes)
			p = netip.PrefixFrom(netip.AddrFrom4(addr), bitLen)
		}
		records = append(records, nlriRecord{
			fam:        f,
			familyName: famName,
			action:     action,
			prefix:     p.Masked(),
			pathID:     pathID,
			addPath:    addPath,
		})
	}
	return records
}

// appendAllocatingRecords appends records for non-unicast MP_REACH families.
// Falls back to NLRIs() which allocates -- acceptable for rare non-unicast traffic.
func appendAllocatingRecords(records []nlriRecord, fam family.Family, mp interface {
	NLRIs(bool) ([]nlri.NLRI, error)
}, addPath bool, action string, scratch []byte, splitFailures, withdrawalFailures *[]nlriInventoryFailure) []nlriRecord {
	nlris, err := mp.NLRIs(addPath)
	if err != nil {
		logger().Warn("failed to split received MP_REACH NLRI section",
			"code", codeDoctorBGPNLRIUnsplittable,
			"family", fam.String(), "error", err,
			"fix", fixShowBGPPeers)
		if splitFailures != nil {
			*splitFailures = append(*splitFailures, nlriInventoryFailure{fam: fam, reason: err.Error()})
		}
		return records
	}
	if len(nlris) == 0 {
		return records
	}
	return appendParsedRecordsWithFailures(records, fam, nlris, action, scratch, splitFailures, withdrawalFailures)
}

// appendAllocatingUnreachRecords appends records for non-unicast MP_UNREACH families.
func appendAllocatingUnreachRecords(records []nlriRecord, fam family.Family, nlris []nlri.NLRI, err error, scratch []byte, splitFailures, withdrawalFailures *[]nlriInventoryFailure) []nlriRecord {
	if err != nil {
		logger().Warn("failed to split received MP_UNREACH NLRI section",
			"code", codeDoctorBGPNLRIUnsplittable,
			"family", fam.String(), "error", err,
			"fix", fixShowBGPPeers)
		if splitFailures != nil {
			*splitFailures = append(*splitFailures, nlriInventoryFailure{fam: fam, reason: err.Error()})
		}
		return records
	}
	if len(nlris) == 0 {
		return records
	}
	return appendParsedRecordsWithFailures(records, fam, nlris, actionDel, scratch, splitFailures, withdrawalFailures)
}

// appendParsedRecords turns parsed NLRIs into inventory records.
//
// An NLRI ze parses has a text spelling, and String() is it. An NLRI ze does
// NOT parse arrives as *nlri.WireNLRI, and its String() is a size summary
// ("wire[bgp-ls/bgp-ls](23 bytes)") that carries none of the bytes: it can
// neither identify the route in the withdrawal set nor be re-parsed by any
// command grammar. Those go in as hex instead, and their withdrawal goes out
// as "update hex" (sendBatchedWithdrawals).
func appendParsedRecords(records []nlriRecord, fam family.Family, nlris []nlri.NLRI, action string, scratch []byte) []nlriRecord {
	return appendParsedRecordsWithFailures(records, fam, nlris, action, scratch, nil, nil)
}

func appendParsedRecordsWithFailures(records []nlriRecord, fam family.Family, nlris []nlri.NLRI, action string, scratch []byte, splitFailures, withdrawalFailures *[]nlriInventoryFailure) []nlriRecord {
	famStr := fam.String()
	cidrKeyed := nlrisplit.KeysByCIDR(fam)
	for _, n := range nlris {
		if w, ok := n.(*nlri.WireNLRI); ok {
			records = appendOpaqueRecords(records, fam, famStr, w, action, cidrKeyed, scratch, splitFailures, withdrawalFailures)
			continue
		}
		// A withdrawal of a CIDR-keyed family arrives as an INET of the prefix
		// it names (wireu.ParseWithdrawnNLRIs), and is keyed the way
		// appendOpaqueRecords keys its announcement.
		if inet, ok := n.(*nlri.INET); ok {
			records = append(records, nlriRecord{
				fam:        fam,
				familyName: famStr,
				action:     action,
				prefix:     inet.Prefix(),
				pathID:     inet.PathID(),
				cidrKeyed:  true,
				addPath:    nlri.HasPathID(inet),
			})
			continue
		}
		records = append(records, nlriRecord{
			fam:        fam,
			familyName: famStr,
			action:     action,
			nlriStr:    n.String(),
		})
	}
	return records
}

// appendOpaqueRecords retains one native route already framed by wireu.ParseNLRIs.
// The registered framer validates that the carrier contains exactly one route;
// unsupported, malformed, or concatenated carriers cannot become inventory keys.
//
// The hex is a copy, which the buffer lifetime requires: the caller runs before
// ForwardCached and the wire buffer can be freed after it.
//
// A family that names its routes by a CIDR (nlrisplit.RouteCIDR) is keyed by
// that prefix and the path identifier rather than the hex, so its withdrawal,
// which carries a Compatibility field where this carried a label stack, keys
// the same (RFC 8277 Section 2.4), and a relabel replaces the entry (Section
// 2.5). The hex stays in the record: the peer-down withdrawal is sent as it.
func appendOpaqueRecords(records []nlriRecord, fam family.Family, famStr string, w *nlri.WireNLRI, action string, cidrKeyed bool, scratch []byte, splitFailures, withdrawalFailures *[]nlriInventoryFailure) []nlriRecord {
	data := w.Bytes()
	if len(data) == 0 {
		return records
	}
	addPath := w.HasAddPath()
	walk := nlrisplit.Get(fam)
	if action == actionDel {
		// RFC 8277 Section 2.4: a withdrawal carries Compatibility, not labels.
		walk = nlrisplit.GetWithdraw(fam)
	}
	if walk == nil {
		logger().Warn("opaque NLRI inventory has no registered framer",
			"code", codeDoctorBGPNLRIUnsplittable,
			"family", famStr,
			"fix", fixShowBGPPeers)
		if splitFailures != nil {
			*splitFailures = append(*splitFailures, nlriInventoryFailure{fam: fam, reason: "no registered NLRI framer"})
		}
		return records
	}
	count, err := walk(data, addPath, nil)
	if err != nil {
		logger().Warn("opaque NLRI inventory framing rejected",
			"code", codeDoctorBGPNLRIUnsplittable,
			"family", famStr, "error", err,
			"fix", fixShowBGPPeers)
		if splitFailures != nil {
			*splitFailures = append(*splitFailures, nlriInventoryFailure{fam: fam, reason: err.Error()})
		}
		return records
	}
	if count != 1 {
		logger().Warn("opaque NLRI inventory requires one framed route",
			"code", codeDoctorBGPNLRIUnsplittable,
			"family", famStr, "count", count,
			"fix", fixShowBGPPeers)
		if splitFailures != nil {
			var tb textbuf.Buffer
			*splitFailures = append(*splitFailures, nlriInventoryFailure{
				fam:    fam,
				reason: tb.Str("expected 1 framed route, got ").Int(int64(count)).String(),
			})
		}
		return records
	}

	var tb textbuf.Buffer
	rec := nlriRecord{
		fam:        fam,
		familyName: famStr,
		action:     action,
		wireForm:   true,
		addPath:    addPath,
	}
	if cidrKeyed {
		rec.prefix, rec.pathID, rec.cidrKeyed = opaqueRouteCIDR(fam, data, addPath, scratch)
		rec.nlriStr = tb.Hex(data).String()
	} else {
		pathID, payload, splitErr := nlri.SplitPathID(data, addPath)
		if splitErr != nil {
			logger().Warn("VPN inventory path identifier rejected",
				"code", codeDoctorBGPWithdrawalUntracked,
				"family", famStr, "error", splitErr,
				"fix", lifecycleDoctorFix)
			if withdrawalFailures != nil {
				*withdrawalFailures = append(*withdrawalFailures, nlriInventoryFailure{fam: fam, reason: splitErr.Error()})
			}
			return records
		}
		// RFC 8277 Section 2.4: "Upon reception, the value of the
		// Compatibility field MUST be ignored." The registered key
		// retains RD and prefix, but neither label nor Compatibility.
		key, keyErr := nlrisplit.GetPrefixKey(fam)(payload, scratch, action == actionDel)
		if keyErr != nil {
			logger().Warn("VPN inventory identity rejected",
				"code", codeDoctorBGPWithdrawalUntracked,
				"family", famStr, "error", keyErr,
				"fix", lifecycleDoctorFix)
			if withdrawalFailures != nil {
				*withdrawalFailures = append(*withdrawalFailures, nlriInventoryFailure{fam: fam, reason: keyErr.Error()})
			}
			return records
		}
		// Wire text and native identity have one immutable owner. Keeping
		// both as slices of it avoids a second allocation per opaque route;
		// neither slice borrows the parser input or pooled key scratch.
		hexLen := 2 * len(data)
		tb.Reset(hexLen + len(key)).Hex(data)
		_, _ = tb.Write(key)
		owned := tb.String()
		rec.pathID = pathID
		rec.nlriStr = owned[:hexLen]
		rec.nativeKey = owned[hexLen:]
	}
	records = append(records, rec)
	return records
}

// opaqueRouteCIDR answers the prefix and path identifier one framed
// announcement of fam names, and false when fam does not name its routes by a
// CIDR or the bytes do not hold one. A malformed NLRI then stays keyed by its
// hex, as every opaque family's is. scratch is the pooled extraction's
// nlrisplit.PrefixKeyScratchSize-byte buffer and MUST NOT be retained.
func opaqueRouteCIDR(fam family.Family, part []byte, addPath bool, scratch []byte) (netip.Prefix, uint32, bool) {
	pathID, payload, err := nlri.SplitPathID(part, addPath)
	if err != nil {
		return netip.Prefix{}, 0, false
	}
	cidr, err := nlrisplit.RouteCIDR(fam, payload, scratch, false)
	if err != nil {
		return netip.Prefix{}, 0, false
	}
	prefix, ok := nlri.WirePrefixToKey(cidr, fam)
	if !ok {
		return netip.Prefix{}, 0, false
	}
	if !prefix.IsValid() {
		return netip.Prefix{}, 0, false
	}
	return prefix, pathID, true
}

// addPathUnicastHex answers the hex of one ADD-PATH unicast NLRI for prefix
// under pathID, the form a peer-down withdrawal sends it in. Cold path: once
// per route on peer down.
//
// RFC 7911 Section 3: "In order to carry the Path Identifier in an UPDATE
// message, the NLRI encoding MUST be extended by prepending the Path Identifier
// field, which is of four octets."
//
//	+--------------------------------+
//	| Path Identifier (4 octets)     |  offset 0
//	+--------------------------------+
//	| Length (1 octet)               |  offset 4
//	+--------------------------------+
//	| Prefix (variable)              |  offset 5
//	+--------------------------------+
func addPathUnicastHex(pathID uint32, prefix netip.Prefix) string {
	var wire [4 + 1 + 16]byte
	binary.BigEndian.PutUint32(wire[:4], pathID)
	bits := prefix.Bits()
	wire[4] = byte(bits)
	address := prefix.Addr().AsSlice()
	octets := copy(wire[5:], address[:nlri.PrefixBytes(bits)])
	var tb textbuf.Buffer
	return tb.Hex(wire[:5+octets]).String()
}

// recordKey derives the withdrawal-set key for one record. The add and the del
// arm MUST derive it the same way, or a withdrawal never cancels its announce.
func recordKey(rec *nlriRecord, sourceOwner uint64) withdrawalKey {
	if rec.nativeKey != "" {
		return withdrawalKey{owner: sourceOwner, fam: rec.fam, nlriStr: rec.nativeKey, pathID: rec.pathID, wireForm: true, addPath: rec.addPath}
	}
	if rec.cidrKeyed {
		return withdrawalKey{owner: sourceOwner, fam: rec.fam, prefix: rec.prefix, pathID: rec.pathID, addPath: rec.addPath}
	}
	if rec.nlriStr != "" {
		return withdrawalKey{owner: sourceOwner, fam: rec.fam, nlriStr: rec.nlriStr, wireForm: rec.wireForm, addPath: rec.addPath}
	}
	// A unicast record: under ADD-PATH its Path Identifier is part of its
	// identity (RFC 7911 Section 5), and addPath tells sendBatchedWithdrawals
	// to withdraw it with that identifier.
	return withdrawalKey{owner: sourceOwner, fam: rec.fam, prefix: rec.prefix, pathID: rec.pathID, addPath: rec.addPath}
}

// recordEntry adds the wire form a peer-down withdrawal needs when the
// semantic key does not carry that form.
func recordEntry(rec *nlriRecord, entry withdrawalEntry) withdrawalEntry {
	if rec.nativeKey != "" || rec.cidrKeyed {
		entry.wire = rec.nlriStr
		entry.addPath = rec.addPath
	}
	return entry
}

// setWithdrawalLocked inserts or replaces one withdrawal inventory entry and
// keeps per-source counts synchronized. Caller MUST hold rs.withdrawalMu.
func (rs *routeServer) setWithdrawalLocked(source string, key withdrawalKey, entry withdrawalEntry) {
	rs.setWithdrawalCachedLocked(source, key, entry, nil)
}

// setWithdrawalCachedLocked inserts or replaces one withdrawal inventory entry
// using cache to amortize per-session metadata interning across one UPDATE.
// Caller MUST hold rs.withdrawalMu.
func (rs *routeServer) setWithdrawalCachedLocked(source string, key withdrawalKey, entry withdrawalEntry, cache *rsMetaCache) {
	if rs.withdrawalCounts == nil {
		rs.withdrawalCounts = make(map[withdrawalOwnerKey]int)
	}
	if rs.addressTracked == nil {
		rs.addressTracked = make(map[string]int)
	}
	old, existed := rs.withdrawals.SetCached(source, key, entry, cache)
	if existed {
		rs.decrementWithdrawalCountsLocked(source, old.owner, old.connectionID)
	}
	ownerKey := withdrawalOwnerKey{address: source, owner: entry.owner, connectionID: entry.connectionID}
	rs.withdrawalCounts[ownerKey]++
	rs.addressTracked[source]++
}

func (rs *routeServer) decrementWithdrawalCountsLocked(source string, owner, connectionID uint64) {
	if rs.withdrawalCounts != nil {
		oldKey := withdrawalOwnerKey{address: source, owner: owner, connectionID: connectionID}
		if next := rs.withdrawalCounts[oldKey] - 1; next > 0 {
			rs.withdrawalCounts[oldKey] = next
		} else {
			delete(rs.withdrawalCounts, oldKey)
		}
	}
	if rs.addressTracked != nil {
		if next := rs.addressTracked[source] - 1; next > 0 {
			rs.addressTracked[source] = next
		} else {
			delete(rs.addressTracked, source)
		}
	}
}

// deleteWithdrawalLocked removes one withdrawal inventory entry and updates
// per-source counts. Caller MUST hold rs.withdrawalMu.
func (rs *routeServer) deleteWithdrawalLocked(source string, key withdrawalKey) {
	old, existed := rs.withdrawals.Delete(source, key)
	if !existed {
		return
	}
	rs.decrementWithdrawalCountsLocked(source, old.owner, old.connectionID)
	if !rs.withdrawals.HasPeer(source) {
		delete(rs.addressTracked, source)
	}
}

// deleteMatchingWithdrawalsLocked visits every entry for source and deletes
// each one for which match returns true, keeping per-source counts synchronized.
// Caller MUST hold rs.withdrawalMu.
func (rs *routeServer) deleteMatchingWithdrawalsLocked(source string, match func(key withdrawalKey, entry withdrawalEntry) bool) {
	rs.withdrawals.UpdatePeer(source, func(key withdrawalKey, entry *withdrawalEntry) (bool, bool) {
		if !match(key, *entry) {
			return false, false
		}
		rs.decrementWithdrawalCountsLocked(source, entry.owner, entry.connectionID)
		return false, true
	})
	if !rs.withdrawals.HasPeer(source) {
		delete(rs.addressTracked, source)
	}
}

// hasWithdrawalForSourceLocked reports whether any withdrawal inventory entry
// belongs to key. Caller MUST hold rs.withdrawalMu.
func (rs *routeServer) hasWithdrawalForSourceLocked(key workerKey) bool {
	addr := key.address.String()
	p := rs.withdrawals.Peer(addr)
	total := p.Len()
	if total == 0 {
		return false
	}
	if rs.addressTracked[addr] == total {
		return rs.withdrawalCounts[withdrawalOwnerKey{address: addr, owner: key.owner, connectionID: key.connectionID}] > 0
	}
	return p.HasOwnerConnection(key.owner, key.connectionID)
}

// detachSourceWithdrawalsLocked removes and returns the withdrawal entries for
// key that are not retained under keep, stamping each returned entry with
// generation. Retained entries are marked in place. When every entry at addr
// belongs to key and none is retained, the peer bucket is detached directly
// without allocating a replacement. Caller MUST hold rs.withdrawalMu.
func (rs *routeServer) detachSourceWithdrawalsLocked(addr string, key workerKey, leased bool, keep map[family.Family]bool, generation uint64) *peerWithdrawals {
	p := rs.withdrawals.Peer(addr)
	total := p.Len()
	if total == 0 {
		return nil
	}
	ownerKey := withdrawalOwnerKey{address: addr, owner: key.owner, connectionID: key.connectionID}
	var activeKeep map[family.Family]bool
	if leased && len(keep) != 0 {
		activeKeep = keep
	}
	indexed := rs.addressTracked[addr] == total
	if indexed {
		owned := rs.withdrawalCounts[ownerKey]
		if owned == 0 {
			return nil
		}
		if len(activeKeep) == 0 {
			if owned == total {
				return rs.detachAllWithdrawalsLocked(addr, ownerKey, generation)
			}
			return rs.extractMatchingWithdrawalsLocked(addr, key, nil, generation)
		}
	}
	withdrawCount := 0
	for of, f := range p.families {
		retainedFam := activeKeep[of.fam]
		for k4, ce := range f.v4 {
			meta := p.metaOf(ce.metaID)
			if meta.owner != key.owner {
				continue
			}
			if meta.connectionID != key.connectionID {
				continue
			}
			if retainedFam {
				ce.flags |= rsFlagRetained
				f.v4[k4] = ce
				continue
			}
			withdrawCount++
		}
		for k6, ce := range f.v6 {
			meta := p.metaOf(ce.metaID)
			if meta.owner != key.owner {
				continue
			}
			if meta.connectionID != key.connectionID {
				continue
			}
			if retainedFam {
				ce.flags |= rsFlagRetained
				f.v6[k6] = ce
				continue
			}
			withdrawCount++
		}
		for native, entry := range f.opaque {
			if entry.owner != key.owner {
				continue
			}
			if entry.connectionID != key.connectionID {
				continue
			}
			if retainedFam {
				entry.retained = true
				f.opaque[native] = entry
				continue
			}
			withdrawCount++
		}
	}
	if withdrawCount == 0 {
		return nil
	}
	if withdrawCount == total {
		return rs.detachAllWithdrawalsLocked(addr, ownerKey, generation)
	}
	return rs.extractMatchingWithdrawalsLocked(addr, key, activeKeep, generation)
}

// detachAllWithdrawalsLocked detaches the entire addr bucket directly when all
// entries belong to ownerKey and none are retained. Caller MUST hold
// rs.withdrawalMu.
func (rs *routeServer) detachAllWithdrawalsLocked(addr string, ownerKey withdrawalOwnerKey, generation uint64) *peerWithdrawals {
	detached := rs.withdrawals.DetachPeer(addr)
	detached.stampGeneration(generation)
	delete(rs.withdrawalCounts, ownerKey)
	delete(rs.addressTracked, addr)
	return detached
}

// extractMatchingWithdrawalsLocked moves key's non-retained entries into a
// compact peerWithdrawals bucket while leaving other owners and retained
// entries untouched. Caller MUST hold rs.withdrawalMu.
func (rs *routeServer) extractMatchingWithdrawalsLocked(addr string, key workerKey, keep map[family.Family]bool, generation uint64) *peerWithdrawals {
	p := rs.withdrawals.Peer(addr)
	if p == nil {
		return nil
	}
	selected := &peerWithdrawals{}
	var cache rsMetaCache
	for of, f := range p.families {
		if keep[of.fam] {
			continue
		}
		for k4, ce := range f.v4 {
			meta := p.metaOf(ce.metaID)
			if meta.owner != key.owner {
				continue
			}
			if meta.connectionID != key.connectionID {
				continue
			}
			var wire string
			if ce.flags&rsFlagHasWire != 0 {
				wire = f.wire4[k4]
				delete(f.wire4, k4)
			}
			entry := p.decodeCIDR(ce, wire)
			entry.generation = generation
			selected.putCIDR4(of, k4, entry, &cache)
			delete(f.v4, k4)
			p.releaseMeta(ce.metaID)
			rs.decrementWithdrawalCountsLocked(addr, meta.owner, meta.connectionID)
		}
		for k6, ce := range f.v6 {
			meta := p.metaOf(ce.metaID)
			if meta.owner != key.owner {
				continue
			}
			if meta.connectionID != key.connectionID {
				continue
			}
			var wire string
			if ce.flags&rsFlagHasWire != 0 {
				wire = f.wire6[k6]
				delete(f.wire6, k6)
			}
			entry := p.decodeCIDR(ce, wire)
			entry.generation = generation
			selected.putCIDR6(of, k6, entry, &cache)
			delete(f.v6, k6)
			p.releaseMeta(ce.metaID)
			rs.decrementWithdrawalCountsLocked(addr, meta.owner, meta.connectionID)
		}
		for native, entry := range f.opaque {
			if entry.owner != key.owner {
				continue
			}
			if entry.connectionID != key.connectionID {
				continue
			}
			owner := entry.owner
			connID := entry.connectionID
			entry.generation = generation
			selected.putOpaque(of, native, entry)
			delete(f.opaque, native)
			rs.decrementWithdrawalCountsLocked(addr, owner, connID)
		}
		f.reclaimEmptyMaps()
		if f.len() == 0 {
			delete(p.families, of)
		}
	}
	if len(p.families) == 0 {
		delete(rs.withdrawals.peers, addr)
		delete(rs.addressTracked, addr)
	}
	if selected.Empty() {
		return nil
	}
	return selected
}

// applyNLRIRecords updates the withdrawal store from pre-extracted NLRI records.
// Called AFTER forwarding, off the forward critical path.
// Caller must hold rs.withdrawalMu.
func (rs *routeServer) applyNLRIRecords(sourcePeer string, records *nlriRecords) {
	announcement := withdrawalEntry{msgID: records.msgID, noLLGR: records.noLLGR,
		connectionID: records.sourceConnection, owner: records.sourceOwner,
		sourceReceipt: records.sourceReceipt, sourcePolicyEpoch: records.sourcePolicyEpoch}
	var cache rsMetaCache
	for i := range records.records {
		rec := &records.records[i]
		key := recordKey(rec, records.sourceOwner)
		switch rec.action {
		case actionAdd:
			rs.setWithdrawalCachedLocked(sourcePeer, key, recordEntry(rec, announcement), &cache)
		case actionDel:
			if entry, exists := rs.withdrawals.Get(sourcePeer, key); exists {
				if entry.connectionID == records.sourceConnection {
					rs.deleteWithdrawalLocked(sourcePeer, key)
				}
			}
		}
	}
}
