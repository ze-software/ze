// Design: docs/architecture/plugin/rib-storage-design.md — ROA cache for RPKI validation
// Overview: rpki.go — plugin using this cache for validation
// Related: validate.go — validation algorithm using cache lookups
package rpki

import (
	"cmp"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
)

// vrpEntry stores a single VRP record in the cache.
type vrpEntry struct {
	MaxLength uint8
	ASN       uint32
}

// ROACache stores Validated ROA Payloads (VRPs) indexed by prefix for efficient lookup.
// Thread-safe for concurrent read/write access.
type ROACache struct {
	// ipv4 stores VRPs indexed by prefix string (e.g. "10.0.0.0/8").
	// Each prefix maps to a slice of vrpEntry (multiple ROAs can cover same prefix).
	ipv4 map[string][]vrpEntry

	// ipv6 stores VRPs indexed by prefix string.
	ipv6 map[string][]vrpEntry

	total int // running count, avoids O(N) totalLocked() per add

	// maxEntries overrides maxVRPs when positive (used by unit tests to prove
	// cap overflow without allocating 1,000,000 entries).
	maxEntries int
	// overflowed is true once at least one VRP was dropped because the table
	// reached its capacity; cleared by Clear or a fresh full-sync Replace.
	overflowed bool

	// issues routes Validate's AC-80 internal-defect reports to the daemon.
	issues *issuequeue.Queue

	mu sync.RWMutex
}

// limit returns the effective capacity cap for this cache.
func (c *ROACache) limit() int {
	if c.maxEntries > 0 {
		return c.maxEntries
	}
	return maxVRPs
}

// overflowStatus reports whether the cache dropped VRPs at its capacity cap,
// along with its current size and configured limit. Safe for concurrent use.
func (c *ROACache) overflowStatus() (full bool, size, limit int) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.overflowed, c.total, c.limit()
}

// newROACache creates an empty ROA cache.
func newROACache() *ROACache {
	return &ROACache{
		ipv4: make(map[string][]vrpEntry),
		ipv6: make(map[string][]vrpEntry),
	}
}

// maxVRPs is the upper bound on total VRP entries to prevent unbounded growth.
// Global ROA table is typically 200K-500K entries; 1M provides ample headroom.
const maxVRPs = 1_000_000

// Add inserts a VRP into the cache. Silently drops if cache is full or duplicate.
func (c *ROACache) Add(vrp VRP) {
	if vrp.Prefix.IP == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	key := vrp.Prefix.String()
	entry := vrpEntry{MaxLength: vrp.MaxLength, ASN: vrp.ASN}

	limit := c.limit()
	if vrp.Prefix.IP.To4() != nil {
		for _, e := range c.ipv4[key] {
			if e.ASN == entry.ASN && e.MaxLength == entry.MaxLength {
				return
			}
		}
		if c.total >= limit {
			c.overflowed = true
			logger().Warn("roa: cache full, dropping VRP",
				"code", codeDoctorRPKITableFull,
				"prefix", key, "size", c.total, "limit", limit)
			return
		}
		c.ipv4[key] = append(c.ipv4[key], entry)
		c.total++
	} else {
		for _, e := range c.ipv6[key] {
			if e.ASN == entry.ASN && e.MaxLength == entry.MaxLength {
				return
			}
		}
		if c.total >= limit {
			c.overflowed = true
			logger().Warn("roa: cache full, dropping VRP",
				"code", codeDoctorRPKITableFull,
				"prefix", key, "size", c.total, "limit", limit)
			return
		}
		c.ipv6[key] = append(c.ipv6[key], entry)
		c.total++
	}
}

// Remove deletes a VRP from the cache.
func (c *ROACache) Remove(vrp VRP) {
	if vrp.Prefix.IP == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	key := vrp.Prefix.String()
	entry := vrpEntry{MaxLength: vrp.MaxLength, ASN: vrp.ASN}

	if vrp.Prefix.IP.To4() != nil {
		before := len(c.ipv4[key])
		c.ipv4[key] = removeEntry(c.ipv4[key], entry)
		c.total -= before - len(c.ipv4[key])
		if len(c.ipv4[key]) == 0 {
			delete(c.ipv4, key)
		}
	} else {
		before := len(c.ipv6[key])
		c.ipv6[key] = removeEntry(c.ipv6[key], entry)
		c.total -= before - len(c.ipv6[key])
		if len(c.ipv6[key]) == 0 {
			delete(c.ipv6, key)
		}
	}
}

// removeEntry removes a matching vrpEntry from a slice.
func removeEntry(entries []vrpEntry, target vrpEntry) []vrpEntry {
	for i, e := range entries {
		if e.ASN == target.ASN && e.MaxLength == target.MaxLength {
			return append(entries[:i], entries[i+1:]...)
		}
	}
	return entries
}

// findCovering returns all VRP entries that cover the given parsed prefix.
// A VRP covers a prefix if the VRP's prefix is equal to or shorter than
// the query prefix, and the query prefix falls within the VRP's address space.
//
// The caller parses the prefix, and that is load-bearing: a string this walk
// cannot read is not a query with an empty answer, it is a query ze cannot
// answer. Validate (validate.go) makes that distinction before it calls here.
func (c *ROACache) findCovering(ipnet *net.IPNet) []vrpEntry {
	if ipnet == nil {
		return nil
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	prefixLen, bits := ipnet.Mask.Size()
	isV4 := bits == 32
	var table map[string][]vrpEntry
	if isV4 {
		table = c.ipv4
	} else {
		table = c.ipv6
	}

	// Check all possible covering prefixes (from most specific to /0).
	// For IPv4: at most 33 lookups. For IPv6: at most 129 lookups.
	var result []vrpEntry
	for pl := prefixLen; pl >= 0; pl-- {
		coverMask := net.CIDRMask(pl, bits)
		coverIP := ipnet.IP.Mask(coverMask)
		coverNet := net.IPNet{IP: coverIP, Mask: coverMask}
		coverKey := coverNet.String()

		if entries, ok := table[coverKey]; ok {
			result = append(result, entries...)
		}
	}

	return result
}

// Count returns the number of VRP entries (IPv4 count, IPv6 count).
func (c *ROACache) Count() (int, int) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	v4 := 0
	for _, entries := range c.ipv4 {
		v4 += len(entries)
	}
	return v4, c.total - v4
}

// ApplyDelta atomically removes and adds VRPs in a single lock acquisition.
// This prevents concurrent readers from seeing a partial update.
func (c *ROACache) ApplyDelta(dels, adds []VRP) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, vrp := range dels {
		c.removeLocked(vrp)
	}
	dropped := 0
	for _, vrp := range adds {
		if !c.addLocked(vrp) {
			dropped++
		}
	}
	if dropped > 0 {
		logger().Warn("roa: cache full, VRPs dropped from delta sync",
			"code", codeDoctorRPKITableFull,
			"dropped", dropped, "size", c.total, "limit", c.limit())
	}
}

// Replace swaps the whole VRP set for vrps in one lock acquisition, so a reader sees either
// the set ze held before or the set that arrived, and never a gap between the two.
//
// A Reset Query is answered with the cache server's whole set, so what ze held before it is
// not a delta to reconcile: it is the set of a cache ze has stopped reading, or of a serial
// that cache no longer honors. Merging the two leaves a VRP no cache server would serve and
// nothing left that can withdraw it, which reads as a covering ROA and makes a hijacked
// prefix Valid.
func (c *ROACache) Replace(vrps []VRP) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.ipv4 = make(map[string][]vrpEntry, len(c.ipv4))
	c.ipv6 = make(map[string][]vrpEntry, len(c.ipv6))
	c.total = 0
	c.overflowed = false

	dropped := 0
	for _, vrp := range vrps {
		if !c.addLocked(vrp) {
			dropped++
		}
	}
	if dropped > 0 {
		logger().Warn("roa: cache full, VRPs dropped from full sync",
			"code", codeDoctorRPKITableFull,
			"dropped", dropped, "size", c.total, "limit", c.limit())
	}
}

// addLocked inserts a VRP and reports false only when dropped at capacity.
// Caller must hold write lock.
func (c *ROACache) addLocked(vrp VRP) bool {
	if vrp.Prefix.IP == nil {
		return true
	}
	key := vrp.Prefix.String()
	entry := vrpEntry{MaxLength: vrp.MaxLength, ASN: vrp.ASN}
	limit := c.limit()

	if vrp.Prefix.IP.To4() != nil {
		for _, e := range c.ipv4[key] {
			if e.ASN == entry.ASN && e.MaxLength == entry.MaxLength {
				return true
			}
		}
		if c.total >= limit {
			c.overflowed = true
			return false
		}
		c.ipv4[key] = append(c.ipv4[key], entry)
		c.total++
	} else {
		for _, e := range c.ipv6[key] {
			if e.ASN == entry.ASN && e.MaxLength == entry.MaxLength {
				return true
			}
		}
		if c.total >= limit {
			c.overflowed = true
			return false
		}
		c.ipv6[key] = append(c.ipv6[key], entry)
		c.total++
	}
	return true
}

// removeLocked deletes a VRP. Caller must hold write lock.
func (c *ROACache) removeLocked(vrp VRP) {
	if vrp.Prefix.IP == nil {
		return
	}
	key := vrp.Prefix.String()
	entry := vrpEntry{MaxLength: vrp.MaxLength, ASN: vrp.ASN}

	if vrp.Prefix.IP.To4() != nil {
		before := len(c.ipv4[key])
		c.ipv4[key] = removeEntry(c.ipv4[key], entry)
		c.total -= before - len(c.ipv4[key])
		if len(c.ipv4[key]) == 0 {
			delete(c.ipv4, key)
		}
	} else {
		before := len(c.ipv6[key])
		c.ipv6[key] = removeEntry(c.ipv6[key], entry)
		c.total -= before - len(c.ipv6[key])
		if len(c.ipv6[key]) == 0 {
			delete(c.ipv6, key)
		}
	}
}

// DiagEntry is a VRP record for diagnostic output.
type DiagEntry struct {
	Prefix    string
	MaxLength uint8
	ASN       uint32
}

// Entries returns up to limit VRP entries for diagnostic display, in ascending
// prefix order: every IPv4 entry, then every IPv6 entry. Pass 0 for all entries.
// The limit counts across the two families, so an IPv6 entry is answered only
// once every IPv4 entry is in.
//
// The order is sorted rather than the Go map iteration order because these rows
// reach an operator through `show bgp rpki | roas`, whose answer shape publishes
// the row operators "first", "last" and "display". A map range answers a
// different order on every call, and past the limit a different SUBSET, so the
// truncated answer named a different 1000 VRPs each time it ran and said nothing
// about which ones it dropped. The sort runs on a command goroutine; no
// validation path reaches here, because Validate takes findCovering.
func (c *ROACache) Entries(limit int) []DiagEntry {
	c.mu.RLock()
	defer c.mu.RUnlock()

	total := c.total
	if limit > 0 && limit < total {
		total = limit
	}
	result := make([]DiagEntry, 0, total)

	result = appendFamilyEntries(result, c.ipv4, limit)
	if limit > 0 && len(result) >= limit {
		return result
	}
	return appendFamilyEntries(result, c.ipv6, limit)
}

// EntriesByASN returns VRP entries matching targetASN in ascending prefix order
// (IPv4 then IPv6), capped at limit (0 = unlimited), together with the total
// count of matching VRPs across both families.
func (c *ROACache) EntriesByASN(targetASN uint32, limit int) (entries []DiagEntry, total int) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	var result []DiagEntry
	result, total = appendFamilyEntriesByASN(result, c.ipv4, targetASN, limit, total)
	result, total = appendFamilyEntriesByASN(result, c.ipv6, targetASN, limit, total)
	return result, total
}

// CountByASN answers how many VRPs name targetASN as their origin AS, by
// family, with no cap: the VRP counters `show bgp rpki | limit asn` answers.
//
// Safe for concurrent use: it holds c.mu for reading.
func (c *ROACache) CountByASN(targetASN uint32) (v4, v6 int) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return countFamilyByASN(c.ipv4, targetASN), countFamilyByASN(c.ipv6, targetASN)
}

// countFamilyByASN counts the VRPs of one family table whose origin is
// targetASN. The caller MUST hold c.mu.
func countFamilyByASN(table map[string][]vrpEntry, targetASN uint32) int {
	count := 0
	for _, entries := range table {
		for _, e := range entries {
			if e.ASN == targetASN {
				count++
			}
		}
	}
	return count
}

func appendFamilyEntriesByASN(result []DiagEntry, table map[string][]vrpEntry, targetASN uint32, limit, total int) ([]DiagEntry, int) {
	for _, prefix := range sortedPrefixKeys(table) {
		entries := table[prefix]
		if len(entries) > 1 {
			entries = slices.Clone(entries)
			slices.SortFunc(entries, compareVRPEntry)
		}
		for _, e := range entries {
			if e.ASN != targetASN {
				continue
			}
			total++
			if limit == 0 || len(result) < limit {
				result = append(result, DiagEntry{Prefix: prefix, MaxLength: e.MaxLength, ASN: e.ASN})
			}
		}
	}
	return result, total
}

// appendFamilyEntries appends the VRP entries of one family table to result, in
// ascending prefix order, and stops as soon as result holds limit rows. A limit
// of 0 means every row. The caller MUST hold the read lock.
func appendFamilyEntries(result []DiagEntry, table map[string][]vrpEntry, limit int) []DiagEntry {
	for _, prefix := range sortedPrefixKeys(table) {
		entries := table[prefix]
		if len(entries) > 1 {
			// The copy exists because sorting the cache's own slice in place
			// would race the other readers this read lock admits.
			entries = slices.Clone(entries)
			slices.SortFunc(entries, compareVRPEntry)
		}
		for _, e := range entries {
			result = append(result, DiagEntry{Prefix: prefix, MaxLength: e.MaxLength, ASN: e.ASN})
			if limit > 0 && len(result) >= limit {
				return result
			}
		}
	}
	return result
}

// compareVRPEntry orders two VRPs of one prefix: by max length, then by ASN.
// Add rejects an entry matching both, so the pair is never left tied.
func compareVRPEntry(a, b vrpEntry) int {
	if order := cmp.Compare(a.MaxLength, b.MaxLength); order != 0 {
		return order
	}
	return cmp.Compare(a.ASN, b.ASN)
}

// prefixKey is a table key beside its parsed form, so a set of keys sorts by
// address rather than by text. The zero prefix marks a key netip cannot read.
type prefixKey struct {
	prefix netip.Prefix
	text   string
}

// sortedPrefixKeys returns the table's keys in ascending address order, then
// ascending prefix length. Text order is not address order: "192.0.2.10/32"
// sorts before "192.0.2.2/32" as text and after it as an address, and an
// operator reads a VRP table in address order.
func sortedPrefixKeys(table map[string][]vrpEntry) []string {
	ordered := make([]prefixKey, 0, len(table))
	for text := range table {
		prefix, err := netip.ParsePrefix(text)
		if err != nil {
			// A key ze cannot parse keeps its rows, because dropping them would
			// answer a VRP set the cache does not hold. Add takes a net.IPNet
			// from its caller, so a non-contiguous mask reaches this map even
			// though the RTR parser writes only CIDR masks (rtr_pdu.go,
			// parsePrefixPDU). The zero prefix sorts below every parsed one.
			ordered = append(ordered, prefixKey{text: text})
			continue
		}
		ordered = append(ordered, prefixKey{prefix: prefix, text: text})
	}
	slices.SortFunc(ordered, comparePrefixKey)

	keys := make([]string, 0, len(ordered))
	for _, key := range ordered {
		keys = append(keys, key.text)
	}
	return keys
}

// comparePrefixKey orders two table keys: by address, then by prefix length,
// then by the key text so that no pair is left tied. An unparsed key holds the
// zero prefix, whose address is invalid and compares below every valid one.
func comparePrefixKey(a, b prefixKey) int {
	if order := a.prefix.Addr().Compare(b.prefix.Addr()); order != 0 {
		return order
	}
	if order := cmp.Compare(a.prefix.Bits(), b.prefix.Bits()); order != 0 {
		return order
	}
	return strings.Compare(a.text, b.text)
}

// Lookup returns all VRP entries covering the given prefix, formatted for diagnostics.
// Each entry's Prefix is the VRP's own prefix (the covering prefix), not the query.
func (c *ROACache) Lookup(prefix string) []DiagEntry {
	c.mu.RLock()
	defer c.mu.RUnlock()

	_, ipnet, err := net.ParseCIDR(prefix)
	if err != nil {
		return nil
	}

	prefixLen, bits := ipnet.Mask.Size()
	isV4 := bits == 32
	var table map[string][]vrpEntry
	if isV4 {
		table = c.ipv4
	} else {
		table = c.ipv6
	}

	var result []DiagEntry
	for pl := prefixLen; pl >= 0; pl-- {
		coverMask := net.CIDRMask(pl, bits)
		coverIP := ipnet.IP.Mask(coverMask)
		coverNet := net.IPNet{IP: coverIP, Mask: coverMask}
		coverKey := coverNet.String()

		if entries, ok := table[coverKey]; ok {
			for _, e := range entries {
				result = append(result, DiagEntry{Prefix: coverKey, MaxLength: e.MaxLength, ASN: e.ASN})
			}
		}
	}
	return result
}

// Clear removes all VRP entries.
func (c *ROACache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ipv4 = make(map[string][]vrpEntry)
	c.ipv6 = make(map[string][]vrpEntry)
	c.total = 0
	c.overflowed = false
}
