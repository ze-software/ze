// Design: docs/architecture/plugin/rib-storage-design.md -- Adj-RIB-In route keys and records
// RFC: standards/rfc/short/rfc4271.md -- Section 4.3, the prefix encoding
// RFC: standards/rfc/short/rfc8277.md -- Section 2.2, one label in front of a prefix
// RFC: standards/rfc/short/rfc4364.md -- Section 4.3.4, a Route Distinguisher in front of a prefix
// RFC: standards/rfc/short/rfc7911.md -- Section 3, the Path Identifier
// Overview: compact_store.go -- receivedTable, which owns one recordLog per class
// Related: compact_updates.go -- what the routes of one UPDATE share

package adj_rib_in

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/maphash"
	"math"
	"net/netip"
	"slices"
	"sort"
	"unique"

	"github.com/ze-software/ze/internal/core/family"
)

// recordRef names one route record of one receivedTable: its class, its chunk
// and its slot. Zero names none, because no class is zero.
type recordRef uint32

const (
	recordSlotBits  = 10
	recordChunkBits = 18
	// recordChunkSlots is how many records one chunk holds. It bounds what one
	// operation moves, whatever the size of the table.
	recordChunkSlots = 1 << recordSlotBits
	// recordChunksMax is how many chunks of one class a recordRef can name.
	recordChunksMax = 1 << recordChunkBits
	// recordOpaqueOctets is the size at which a chunk of opaque routes stops
	// taking more. It bounds the dead octets the open chunk can hold.
	recordOpaqueOctets = 256 << 10
	// recordOpaqueDead is how many dead octets a closed chunk may hold beyond
	// its live ones before it is rewritten.
	recordOpaqueDead = 64 << 10
)

// recordClass is how a record holds its route. It is a choice of storage and
// never part of the key: one key can be stored in two classes at two times.
type recordClass uint8

const (
	recordUnspecified recordClass = iota
	recordIPv4
	recordIPv4Path
	recordIPv6
	recordIPv6Path
	recordLabel
	recordLabelPath
	recordVPN
	recordVPNPath
	recordOpaque
	recordClasses
)

// recordBodyMax is the longest record body.
const recordBodyMax = 20

// recordBodyOctets is the body size of each class. A Path class is the class
// before it with the four-octet Path Identifier appended, for a route whose
// identifier is not zero.
//
//	IPv4    +0 address (4)
//	IPv6    +0 address (16)
//	Label   +0 address (4)  +4 label entry (3)  +7 zero
//	VPN     +0 address (4)  +4 Route Distinguisher (8)  +12 label entry (3)  +15 zero
//	Opaque  +0 offset (4)   +4 NLRI octets (2)  +6 key head octets (2)
//	        +8 key tail octets (2)  +10 Path Identifier (4)
var recordBodyOctets = [recordClasses]int{
	recordIPv4: 4, recordIPv4Path: 8,
	recordIPv6: 16, recordIPv6Path: 20,
	recordLabel: 8, recordLabelPath: 12,
	recordVPN: 16, recordVPNPath: 20,
	recordOpaque: 14,
}

const (
	labelEntryBits = 24 // RFC 8277 Section 2.2
	routeDistBits  = 64 // RFC 4364 Section 4.3.4
)

// recordHeader is the fixed part of one record, 12 octets. update holds the
// receivedRef in its low receivedRefBits and the flags above it.
type recordHeader struct {
	update   uint32
	sequence uint32 // store sequence minus the chunk's base
	afi      family.AFI
	safi     family.SAFI
	bits     uint8 // prefix length, unused for an opaque record
}

const (
	recordStateShift        = receivedRefBits
	recordStateMax    uint8 = 7
	recordRetained          = 1 << 29
	recordIneligible        = 1 << 30
	recordDead              = 1 << 31
	recordUpdateMask        = 1<<receivedRefBits - 1
	recordVerdictMask       = uint32(recordStateMax)<<recordStateShift | recordRetained | recordIneligible
)

func (h *recordHeader) dead() bool { return h.update&recordDead != 0 }

func (h *recordHeader) receivedRef() receivedRef { return receivedRef(h.update & recordUpdateMask) }

func (h *recordHeader) setReceivedRef(ref receivedRef) {
	h.update = h.update&^recordUpdateMask | uint32(ref)
}

func (h *recordHeader) family() family.Family { return family.Family{AFI: h.afi, SAFI: h.safi} }

// recordChunk is a run of records of one class in ascending sequence. It holds
// no Go pointer per route, so the garbage collector never walks the routes.
type recordChunk struct {
	base       uint64
	headers    []recordHeader
	bodies     []byte
	opaque     []byte // the NLRI, then the key head, of each opaque record
	live       int
	opaqueLive int
}

// sequence returns the store sequence of the record at slot.
func (c *recordChunk) sequence(slot int) uint64 {
	return c.base + uint64(c.headers[slot].sequence)
}

// body returns the body of the record at slot.
func (c *recordChunk) body(class recordClass, slot int) []byte {
	octets := recordBodyOctets[class]
	return c.bodies[slot*octets:][:octets:octets]
}

// pathIDOf returns the Path Identifier of a record, zero when it has none.
func pathIDOf(class recordClass, body []byte) uint32 {
	if class == recordOpaque {
		return binary.BigEndian.Uint32(body[10:])
	}
	if class == class.withPath() {
		return binary.BigEndian.Uint32(body[len(body)-4:])
	}
	return 0
}

// withPath returns the class that also holds a Path Identifier. An opaque
// record always has room for one.
func (c recordClass) withPath() recordClass {
	if c == recordOpaque {
		return c
	}
	return (c + 1) &^ 1
}

// withoutPath returns the class of the same route with no Path Identifier.
func (c recordClass) withoutPath() recordClass {
	if c == recordOpaque {
		return c
	}
	return (c - 1) | 1
}

// opaqueParts returns the octets an opaque record holds: the NLRI, and the head
// and tail of its key text. The tail is the end of the NLRI itself.
func (c *recordChunk) opaqueParts(body []byte) (nlri, head, tail []byte) {
	start := int(binary.BigEndian.Uint32(body))
	wire := int(binary.BigEndian.Uint16(body[4:]))
	headEnd := start + wire + int(binary.BigEndian.Uint16(body[6:]))
	nlri = c.opaque[start : start+wire : start+wire]
	return nlri, c.opaque[start+wire : headEnd : headEnd], nlri[wire-int(binary.BigEndian.Uint16(body[8:])):]
}

// opaqueOctets returns how many octets of its chunk's opaque a record owns.
func opaqueOctets(class recordClass, body []byte) int {
	if class != recordOpaque {
		return 0
	}
	return int(binary.BigEndian.Uint16(body[4:])) + int(binary.BigEndian.Uint16(body[6:]))
}

// The first octet of a key text says how the key names its route. A text is
// what an opaque record holds of its key, and it is one to one with Prefix and
// NLRI of compactRouteKey: an unset Prefix, an IPv4 and an IPv6 one of the same
// octets, and an invalid length all stay apart.
//
//	prefix    kind (1)  prefix length (1), 255 when invalid  address (0 to 16)
//	identity  kind (1)  the family's route identity
const (
	keyTextNoAddress uint8 = 1 + iota
	keyTextIPv4
	keyTextIPv6
	keyTextIdentity
)

// keyTextPrefixOctets is the longest key text of a prefix.
const keyTextPrefixOctets = 2 + 16

// prefixKeyText writes the key text of prefix and returns its length. The
// address keeps the octets its length covers, and all of them when a later one
// is set or the length is invalid.
func prefixKeyText(text *[keyTextPrefixOctets]byte, prefix netip.Prefix) int {
	address := prefix.Addr()
	octets := address.BitLen() / 8
	text[1] = uint8(prefix.Bits()) //nolint:gosec // -1 for an invalid length becomes 255, which no valid one is
	if octets == 0 {
		text[0] = keyTextNoAddress
		return 2
	}
	if octets == 4 {
		text[0] = keyTextIPv4
		raw := address.As4()
		copy(text[2:], raw[:])
	} else {
		text[0] = keyTextIPv6
		raw := address.As16()
		copy(text[2:], raw[:])
	}
	if !prefix.IsValid() {
		return 2 + octets
	}
	covered := (prefix.Bits() + 7) / 8
	for _, octet := range text[2+covered : 2+octets] {
		if octet != 0 {
			return 2 + octets
		}
	}
	return 2 + covered
}

// prefixOfKeyText is the inverse of prefixKeyText, over the two parts a record
// holds the text in.
func prefixOfKeyText(head, tail []byte) netip.Prefix {
	var text [keyTextPrefixOctets]byte
	copy(text[copy(text[:], head):], tail)
	if text[0] == keyTextNoAddress {
		return netip.Prefix{}
	}
	if text[0] == keyTextIPv4 {
		return netip.PrefixFrom(netip.AddrFrom4([4]byte(text[2:6])), int(text[1]))
	}
	return netip.PrefixFrom(netip.AddrFrom16([16]byte(text[2:18])), int(text[1]))
}

// prefixOf returns the prefix of an inline record that is keyed by one.
func prefixOf(class recordClass, header *recordHeader, body []byte) netip.Prefix {
	if class.withoutPath() == recordIPv6 {
		return netip.PrefixFrom(netip.AddrFrom16([16]byte(body[:16])), int(header.bits))
	}
	return netip.PrefixFrom(netip.AddrFrom4([4]byte(body[:4])), int(header.bits))
}

// vpnIdentityMax is the longest route identity a VPN record rebuilds.
const vpnIdentityMax = 1 + 8 + 4

// vpnIdentity rebuilds the route identity of a VPN record, as keyVPN of
// nlrisplit returns it: the bits after the label, the Route Distinguisher and
// the prefix.
func vpnIdentity(identity *[vpnIdentityMax]byte, header *recordHeader, body []byte) int {
	identity[0] = routeDistBits + header.bits
	copy(identity[1:], body[4:12])
	return 9 + copy(identity[9:], body[:(int(header.bits)+7)/8])
}

// keySeed seeds the hash of every route key, once per process, so a peer
// cannot choose prefixes that share one probe chain.
var keySeed = maphash.MakeSeed()

// keyHashHeader is the part of a hashed key every form begins with.
func keyHashHeader(fam family.Family, pathID uint32) [7]byte {
	return [7]byte{
		byte(fam.AFI >> 8), byte(fam.AFI), byte(fam.SAFI),
		byte(pathID >> 24), byte(pathID >> 16), byte(pathID >> 8), byte(pathID),
	}
}

// hashPrefixKey hashes a key that names its route by prefix.
func hashPrefixKey(fam family.Family, pathID uint32, prefix netip.Prefix) uint64 {
	var text [keyTextPrefixOctets]byte
	n := prefixKeyText(&text, prefix)
	var hashed [7 + keyTextPrefixOctets]byte
	header := keyHashHeader(fam, pathID)
	copy(hashed[:], header[:])
	copy(hashed[7:], text[:n])
	return maphash.Bytes(keySeed, hashed[:7+n])
}

// hashIdentityKey hashes a key that names its route by the family's identity,
// given in two parts. The split does not change the hash.
func hashIdentityKey(fam family.Family, pathID uint32, first, second []byte) uint64 {
	var hash maphash.Hash
	hash.SetSeed(keySeed)
	header := keyHashHeader(fam, pathID)
	hash.Write(header[:])
	hash.WriteByte(keyTextIdentity)
	hash.Write(first)
	hash.Write(second)
	return hash.Sum64()
}

// hashRouteKey hashes a key as its caller holds it. identity is the value of
// key.NLRI, empty when the key has none.
func hashRouteKey(key *compactRouteKey, identity string) uint64 {
	if !key.keyedByNLRI() {
		return hashPrefixKey(key.Fam, key.PathID, key.Prefix)
	}
	var hash maphash.Hash
	hash.SetSeed(keySeed)
	header := keyHashHeader(key.Fam, key.PathID)
	hash.Write(header[:])
	hash.WriteByte(keyTextIdentity)
	hash.WriteString(identity)
	return hash.Sum64()
}

// hash returns the hash of the key of the record at slot, equal to what
// hashRouteKey returns for that key whatever class the record has.
func (c *recordChunk) hash(class recordClass, slot int) uint64 {
	header, body := &c.headers[slot], c.body(class, slot)
	fam, pathID := header.family(), pathIDOf(class, body)
	if class.withoutPath() == recordVPN {
		var identity [vpnIdentityMax]byte
		n := vpnIdentity(&identity, header, body)
		return hashIdentityKey(fam, pathID, identity[:n], nil)
	}
	if class != recordOpaque {
		return hashPrefixKey(fam, pathID, prefixOf(class, header, body))
	}
	_, head, tail := c.opaqueParts(body)
	if head[0] == keyTextIdentity {
		return hashIdentityKey(fam, pathID, head[1:], tail)
	}
	return hashPrefixKey(fam, pathID, prefixOfKeyText(head, tail))
}

// holds reports whether the record at slot has key. identity is the value of
// key.NLRI, empty when the key has none.
func (c *recordChunk) holds(class recordClass, slot int, key *compactRouteKey, identity string) bool {
	header, body := &c.headers[slot], c.body(class, slot)
	if header.family() != key.Fam {
		return false
	}
	if pathIDOf(class, body) != key.PathID {
		return false
	}
	if class.withoutPath() == recordVPN {
		if !key.keyedByNLRI() {
			return false
		}
		var held [vpnIdentityMax]byte
		n := vpnIdentity(&held, header, body)
		return string(held[:n]) == identity
	}
	if class != recordOpaque {
		if key.keyedByNLRI() {
			return false
		}
		return prefixOf(class, header, body) == key.Prefix
	}
	_, head, tail := c.opaqueParts(body)
	if head[0] != keyTextIdentity {
		if key.keyedByNLRI() {
			return false
		}
		return prefixOfKeyText(head, tail) == key.Prefix
	}
	if !key.keyedByNLRI() {
		return false
	}
	head = head[1:]
	if len(head)+len(tail) != len(identity) {
		return false
	}
	return string(head) == identity[:len(head)] && string(tail) == identity[len(head):]
}

// key returns the key of the record at slot. For a route keyed by its identity
// it interns that identity again, which can allocate.
func (c *recordChunk) key(class recordClass, slot int) compactRouteKey {
	header, body := &c.headers[slot], c.body(class, slot)
	key := compactRouteKey{Fam: header.family(), PathID: pathIDOf(class, body)}
	if class.withoutPath() == recordVPN {
		var identity [vpnIdentityMax]byte
		n := vpnIdentity(&identity, header, body)
		key.NLRI = unique.Make(string(identity[:n]))
		return key
	}
	if class != recordOpaque {
		key.Prefix = prefixOf(class, header, body)
		return key
	}
	_, head, tail := c.opaqueParts(body)
	if head[0] != keyTextIdentity {
		key.Prefix = prefixOfKeyText(head, tail)
		return key
	}
	var small [128]byte
	key.NLRI = unique.Make(string(append(append(small[:0], head[1:]...), tail...)))
	return key
}

// appendNLRI appends the NLRI of the record at slot as it was received, without
// its Path Identifier.
func (c *recordChunk) appendNLRI(dst []byte, class recordClass, slot int) []byte {
	header, body := &c.headers[slot], c.body(class, slot)
	if class == recordOpaque {
		nlri, _, _ := c.opaqueParts(body)
		return append(dst, nlri...)
	}
	address := body[:(int(header.bits)+7)/8]
	inline := class.withoutPath()
	if inline == recordLabel {
		dst = append(dst, header.bits+labelEntryBits, body[4], body[5], body[6])
		return append(dst, address...)
	}
	if inline == recordVPN {
		dst = append(dst, header.bits+labelEntryBits+routeDistBits, body[12], body[13], body[14])
		dst = append(dst, body[4:12]...)
		return append(dst, address...)
	}
	return append(append(dst, header.bits), address...)
}

// recordImage is a route ready to be stored: everything that can be refused
// has been checked.
type recordImage struct {
	class recordClass
	bits  uint8
	body  [recordBodyMax]byte
	// An opaque route also stores its NLRI and headOctets octets of key text:
	// those of text, for a key that is a prefix.
	headOctets int
	text       [keyTextPrefixOctets]byte
}

var (
	errRouteKeyShape  = errors.New("adj-rib-in: a route key names its route by prefix and by identity at once")
	errRouteTooLong   = errors.New("adj-rib-in: a route's NLRI or key is longer than 65535 octets")
	errRouteValidated = errors.New("adj-rib-in: a validation state is above the largest the store holds")
)

// encode fills the image for a route. It uses an inline class only when the
// class gives back both key and nlri octet for octet, and keeps any other route
// opaque, so no key and no NLRI is ever changed by being stored. identity is the
// value of key.NLRI, empty when the key has none.
func (i *recordImage) encode(key *compactRouteKey, identity string, nlri []byte) error {
	if len(nlri) > math.MaxUint16 {
		return errRouteTooLong
	}
	if key.keyedByNLRI() {
		if key.Prefix != (netip.Prefix{}) {
			return errRouteKeyShape
		}
		if len(identity) >= math.MaxUint16 {
			return errRouteTooLong
		}
		if !i.inlineVPN(identity, nlri) {
			shared := sharedEnd([]byte(identity), nlri)
			i.encodeOpaque(len(nlri), 1+len(identity)-shared, shared)
		}
	} else {
		text := prefixKeyText(&i.text, key.Prefix)
		if !i.inlinePrefix(key.Prefix, nlri) {
			shared := sharedEnd(i.text[2:text], nlri)
			i.encodeOpaque(len(nlri), text-shared, shared)
		}
	}
	i.encodePathID(key.PathID)
	return nil
}

// encodePathID stores the Path Identifier. An inline class leaves an identifier
// of zero out of the record, because a record without one reads as zero. Whether
// the session negotiated ADD-PATH is a fact of the UPDATE (updateHasPathID) and
// is never read from here.
func (i *recordImage) encodePathID(pathID uint32) {
	if i.class == recordOpaque {
		binary.BigEndian.PutUint32(i.body[10:], pathID)
		return
	}
	// refuse-by-default: guards pathIDOf -- it answers zero for a record with no identifier stored, so leaving zero out loses nothing
	if pathID == 0 {
		return
	}
	i.class = i.class.withPath()
	binary.BigEndian.PutUint32(i.body[recordBodyOctets[i.class]-4:], pathID)
}

// inlinePrefix fills the image for a route keyed by prefix, and reports false
// when no inline class holds it. text MUST hold the key text of prefix.
//
//	plain  length (1)            prefix (0 to 16)
//	label  length + 24 (1)  label entry (3)  prefix (0 to 4)
func (i *recordImage) inlinePrefix(prefix netip.Prefix, nlri []byte) bool {
	if !prefix.IsValid() {
		return false
	}
	if len(nlri) == 0 {
		return false
	}
	i.bits = uint8(prefix.Bits()) //nolint:gosec // a valid length is 0 to 128
	octets := (prefix.Bits() + 7) / 8
	// prefixKeyText leaves the whole address in text, past the length it returns.
	address := i.text[2 : 2+prefix.Addr().BitLen()/8]
	copy(i.body[:], address)
	if bytes.Equal(nlri[1:], address[:octets]) {
		if nlri[0] == i.bits {
			i.class = recordIPv4
			if prefix.Addr().BitLen() == 128 {
				i.class = recordIPv6
			}
			return true
		}
	}
	if len(address) != 4 {
		return false
	}
	if len(nlri) != 4+octets {
		return false
	}
	if nlri[0] != i.bits+labelEntryBits {
		return false
	}
	if !bytes.Equal(nlri[4:], address[:octets]) {
		return false
	}
	i.class = recordLabel
	copy(i.body[4:], nlri[1:4])
	return true
}

// inlineVPN fills the image for a route keyed by a Route Distinguisher and a
// prefix of at most 32 bits behind one label, and reports false otherwise.
//
//	nlri      length (1)  label entry (3)  Route Distinguisher (8)  prefix (0 to 4)
//	identity  length - 24 (1)              Route Distinguisher (8)  prefix (0 to 4)
func (i *recordImage) inlineVPN(identity string, nlri []byte) bool {
	if len(identity) < 9 {
		return false
	}
	if identity[0] < routeDistBits {
		return false
	}
	bits := identity[0] - routeDistBits
	if bits > 32 {
		return false
	}
	if len(identity) != 9+(int(bits)+7)/8 {
		return false
	}
	if len(nlri) != len(identity)+3 {
		return false
	}
	if nlri[0] != identity[0]+labelEntryBits {
		return false
	}
	if string(nlri[4:]) != identity[1:] {
		return false
	}
	i.class, i.bits = recordVPN, bits
	copy(i.body[:4], identity[9:])
	copy(i.body[4:12], identity[1:9])
	copy(i.body[12:15], nlri[1:4])
	return true
}

// encodeOpaque fills the image for a route no inline class holds: the NLRI
// whole, and of the key text only the head that the end of the NLRI does not
// repeat. encode checked every length against 65535.
func (i *recordImage) encodeOpaque(nlriOctets, headOctets, tailOctets int) {
	i.class, i.bits, i.headOctets = recordOpaque, 0, headOctets
	i.body = [recordBodyMax]byte{}
	binary.BigEndian.PutUint16(i.body[4:], uint16(nlriOctets)) //nolint:gosec // checked by encode
	binary.BigEndian.PutUint16(i.body[6:], uint16(headOctets)) //nolint:gosec // checked by encode
	binary.BigEndian.PutUint16(i.body[8:], uint16(tailOctets)) //nolint:gosec // at most nlriOctets
}

// sharedEnd returns how many octets the ends of a and b have in common.
func sharedEnd(a, b []byte) int {
	n := 0
	for n < len(a) && n < len(b) && a[len(a)-1-n] == b[len(b)-1-n] {
		n++
	}
	return n
}

// recordLog holds the records of one class of one peer in arrival order, which
// is ascending sequence, so the log is also the replay order. Only the last
// chunk takes new records. Two neighboring closed chunks whose live records fit
// one chunk are merged, so closed chunks stay more than half live, and each
// merge moves at most one chunk of records.
//
// The zero value is empty. NOT safe for concurrent mutation.
type recordLog struct {
	chunks []*recordChunk // nil where vacant
	vacant []uint32
	order  []uint32 // chunk ids in ascending base; the last is open
}

// chunkAfter returns the position in order of the chunk that holds the first
// record above sequence, and the slot to begin at. The slot can be past the end
// of that chunk.
func (l *recordLog) chunkAfter(sequence uint64) (position, slot int) {
	position = sort.Search(len(l.order), func(i int) bool { return l.chunks[l.order[i]].base > sequence })
	if position == 0 {
		return 0, 0
	}
	position--
	chunk := l.chunks[l.order[position]]
	return position, sort.Search(len(chunk.headers), func(i int) bool { return chunk.sequence(i) > sequence })
}

// open returns the id of the open chunk after making sure it takes one more
// record with this sequence and this many opaque octets. closed says it closed
// the previous one, whose records the caller MUST settle. It changes nothing
// when it returns an error.
func (l *recordLog) open(sequence uint64, opaqueOctets, chunksMax int) (id uint32, closed bool, err error) {
	if len(l.order) != 0 {
		last := l.order[len(l.order)-1]
		if l.chunks[last].takes(sequence, opaqueOctets) {
			return last, false, nil
		}
		closed = true
	}
	chunk := &recordChunk{base: sequence}
	if last := len(l.vacant) - 1; last >= 0 {
		id = l.vacant[last]
		l.vacant = l.vacant[:last]
		l.chunks[id] = chunk
	} else {
		if len(l.chunks) >= chunksMax {
			return 0, false, errReceivedStoreFull
		}
		id = uint32(len(l.chunks)) //nolint:gosec // bounded by chunksMax
		l.chunks = append(l.chunks, chunk)
	}
	l.order = append(l.order, id)
	return id, closed, nil
}

// takes reports whether the open chunk holds one more record.
func (c *recordChunk) takes(sequence uint64, opaqueOctets int) bool {
	if len(c.headers) == recordChunkSlots {
		return false
	}
	if sequence-c.base > math.MaxUint32 {
		return false
	}
	return len(c.opaque)+opaqueOctets <= recordOpaqueOctets || len(c.headers) == 0
}

// push appends a live record and returns its slot. takes MUST have accepted it.
// For an opaque record the caller MUST then append to opaque the octets the
// record owns, and count them in opaqueLive.
func (c *recordChunk) push(class recordClass, header recordHeader, body []byte) int {
	slot := len(c.headers)
	if slot == cap(c.headers) {
		slots := min(slot+slot/4+8, recordChunkSlots)
		c.headers = append(make([]recordHeader, 0, slots), c.headers...)
		c.bodies = append(make([]byte, 0, slots*recordBodyOctets[class]), c.bodies...)
	}
	c.headers = append(c.headers, header)
	c.bodies = append(c.bodies, body[:recordBodyOctets[class]]...)
	c.live++
	if class == recordOpaque {
		binary.BigEndian.PutUint32(c.body(class, slot), uint32(len(c.opaque))) //nolint:gosec // bounded by takes
	}
	return slot
}

// pushImage appends the route image encodes from nlri and identity, and returns
// its slot.
func (c *recordChunk) pushImage(image *recordImage, header recordHeader, nlri []byte, identity string) int {
	header.bits = image.bits
	slot := c.push(image.class, header, image.body[:])
	if image.class != recordOpaque {
		return slot
	}
	c.opaque = append(c.opaque, nlri...)
	if identity == "" && image.text[0] != 0 {
		c.opaque = append(c.opaque, image.text[:image.headOctets]...)
	} else {
		c.opaque = append(append(c.opaque, keyTextIdentity), identity[:image.headOctets-1]...)
	}
	c.opaqueLive += len(nlri) + image.headOctets
	return slot
}

// pushCopy appends a copy of the record at slot of from, with header.
func (c *recordChunk) pushCopy(class recordClass, header recordHeader, from *recordChunk, slot int) int {
	body := from.body(class, slot)
	owned := opaqueOctets(class, body)
	start := 0
	if owned != 0 {
		start = int(binary.BigEndian.Uint32(body))
	}
	octets := from.opaque[start : start+owned]
	now := c.push(class, header, body)
	c.opaque = append(c.opaque, octets...)
	c.opaqueLive += owned
	return now
}

// copyLive appends the live records of from to c, which keeps c.base as the
// base of every sequence. moved is told the slot each record left and the one
// it took.
func (c *recordChunk) copyLive(class recordClass, from *recordChunk, moved func(was, now int)) {
	for was := range from.headers {
		header := from.headers[was]
		if header.dead() {
			continue
		}
		header.sequence = uint32(from.sequence(was) - c.base) //nolint:gosec // mergeable checked the distance
		moved(was, c.pushCopy(class, header, from, was))
	}
}

// mergeable reports whether the live records of c and of next, the chunk after
// it, fit one chunk.
func (c *recordChunk) mergeable(next *recordChunk) bool {
	if c.live+next.live > recordChunkSlots {
		return false
	}
	if c.opaqueLive+next.opaqueLive > recordOpaqueOctets {
		return false
	}
	return next.sequence(len(next.headers)-1)-c.base <= math.MaxUint32
}

// wasteful reports whether a closed chunk holds more dead NLRI octets than it
// may. Its record count says nothing about them.
func (c *recordChunk) wasteful() bool {
	return len(c.opaque)-c.opaqueLive > c.opaqueLive+recordOpaqueDead
}

// position returns where chunk id is in order.
func (l *recordLog) position(id uint32) int {
	base := l.chunks[id].base
	return sort.Search(len(l.order), func(i int) bool { return l.chunks[l.order[i]].base >= base })
}

// drop forgets the chunk at position. The caller MUST have removed its live
// records from the index, or moved them to another chunk.
func (l *recordLog) drop(position int) {
	id := l.order[position]
	l.order = slices.Delete(l.order, position, position+1)
	if len(l.order) == 0 {
		*l = recordLog{}
		return
	}
	l.chunks[id] = nil
	l.vacant = append(l.vacant, id)
}
