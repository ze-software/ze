// Design: docs/architecture/testing/ci-format.md — stress injection from le test peer
// RFC: standards/rfc/short/rfc4271.md — UPDATE message format and the 4096-octet message ceiling
// RFC: standards/rfc/short/rfc8654.md — Extended Message capability, which raises that ceiling to 65535
// Overview: peer.go — test peer runtime and mode dispatch
// Related: message.go — BGP wire constants and KEEPALIVE builder reused here
//
// Inject mode streams a fully-formed BGP UPDATE byte image (built in RAM,
// sized up-front from prefix count + family) over an established session.
// Replaces the previous Python+scapy / bngblaster replay pipeline with a
// single in-process generator. Used by test/stress/scenarios.
//
// Reference: RFC 4271 §4.3 (UPDATE), RFC 4760 §3 (MP_REACH_NLRI),
// RFC 6793 (4-byte ASN AS_PATH encoding).

package peer

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/capability"
)

const (
	bgpMaxMsgLen = 4096  // RFC 4271 §4
	bgpExtMsgLen = 65535 // RFC 8654 §3, once the Extended Message capability is negotiated
	bgpEORLen    = 23    // empty UPDATE: marker(16)+len(2)+type(1)+wdr(2)+attr(2)
	// Path attribute flag bytes used here.
	flagWKTrans       = 0x40 // well-known, transitive
	flagOptNonTrans   = 0x80 // optional, non-transitive
	flagOptTrans      = 0xC0 // optional, transitive
	flagOptNonTransEx = 0x90 // optional, non-transitive, extended length

	// varyAttrsLen is what InjectSpec.VaryAttrs adds to every UPDATE:
	// MULTI_EXIT_DISC (3+4) and COMMUNITIES carrying two values (3+8).
	varyAttrsLen = 7 + 11
	// varyCommunityHigh and varyCommunityLow are the private-use ASNs
	// (RFC 6996) the varied COMMUNITIES are keyed under: the low 16 bits of
	// the message index go under the first, the high 16 bits under the second.
	varyCommunityHigh = 64512
	varyCommunityLow  = 64513

	// asPathHeaderOctets is the AS_PATH attribute header (flags, type,
	// length), the whole attribute when the path is empty.
	asPathHeaderOctets = 3
	// asPathSegmentOctets is one AS_SEQUENCE segment holding one 4-octet AS:
	// segment type, segment length, then the AS.
	asPathSegmentOctets = 2 + 4

	keepaliveInterval = 30 * time.Second
)

// InjectSpec describes the UPDATE stream a le test peer in ModeInject
// emits after the OPEN handshake.
type InjectSpec struct {
	// Prefix is the base network (e.g. 10.0.0.0/24 or 2001:db8::/48).
	// All generated prefixes are sequential from this base at the same length.
	Prefix netip.Prefix
	// Count is how many prefixes to emit.
	Count int
	// NextHop must match Prefix's family.
	NextHop netip.Addr
	// ASN is the AS a dialing peer's OPEN carries unless an option=asn line
	// overrides it. No AS_PATH reads it: an external session's AS_PATH carries
	// the AS ze-peer's OPEN advertised, and an internal session's is empty
	// (buildUpdates).
	ASN uint32
	// EndOfRIB appends an empty UPDATE after the last message. Default true.
	EndOfRIB bool
	// Dwell keeps the session open this long after the last byte is written,
	// sending KEEPALIVE every 30s. 0 = hold until ctx.Done or peer hangs up.
	Dwell time.Duration
	// MaxMsgLen caps one generated BGP message, header included. 0 means the
	// RFC 4271 limit of 4096.
	//
	// A test that has negotiated the Extended Message capability (RFC 8654)
	// raises this to 65535 so ONE UPDATE carries a body no standard message can
	// hold. That is the only way a `.ci` reaches a daemon path whose input must
	// be a single oversize UPDATE: splitting the prefixes across several
	// standard messages produces a different input, because the daemon decides
	// per message.
	MaxMsgLen int
	// PerUpdate caps how many prefixes one UPDATE carries. 0 packs every
	// message up to MaxMsgLen. A profile of per-UPDATE work (policy filtering,
	// payload rebuilding, forwarding) sets it low: packed, 20000 prefixes
	// travel in 21 UPDATEs and that work runs 21 times.
	PerUpdate int
	// VaryAttrs adds a MULTI_EXIT_DISC and a COMMUNITIES attribute whose values
	// derive from the message index, so no two UPDATEs carry the same
	// attribute set and nothing downstream can share the work of one with
	// another. The AS_PATH does not vary, because an eBGP receiver checks
	// that the first AS is the peer's.
	VaryAttrs bool
}

// nlriPerMsg answers how many prefixes one UPDATE carries, given the octets
// left for NLRI in a message and the octets one prefix takes.
func (s InjectSpec) nlriPerMsg(budget, stride int) int {
	fit := budget / stride // rounds down: a prefix never straddles a message
	if s.PerUpdate > 0 {
		return min(fit, s.PerUpdate)
	}
	return fit
}

// varyLen is the octets VaryAttrs adds to each UPDATE's path attributes.
func (s InjectSpec) varyLen() int {
	if s.VaryAttrs {
		return varyAttrsLen
	}
	return 0
}

// writeVaryAttrs writes the VaryAttrs attributes for message msgIndex into
// dst, which MUST hold varyAttrsLen octets.
//
// RFC 4271 Section 4.3: "MULTI_EXIT_DISC is an optional non-transitive
// attribute that is a four-octet unsigned integer."
// RFC 1997: "The COMMUNITIES path attribute is an optional transitive
// attribute of variable length. The attribute consists of a set of four
// octet values".
func writeVaryAttrs(dst []byte, msgIndex uint32) {
	dst[0], dst[1], dst[2] = flagOptNonTrans, 0x04, 0x04
	binary.BigEndian.PutUint32(dst[3:7], msgIndex)
	dst[7], dst[8], dst[9] = flagOptTrans, 0x08, 0x08
	binary.BigEndian.PutUint32(dst[10:14], varyCommunityHigh<<16|msgIndex&0xffff)
	binary.BigEndian.PutUint32(dst[14:18], varyCommunityLow<<16|msgIndex>>16)
}

// msgLen returns the per-message ceiling, defaulting to the RFC 4271 limit.
// Values outside [bgpEORLen, bgpExtMsgLen] are clamped rather than rejected:
// the field is a test knob, and a silently truncated message would be a harder
// failure to read than a capped one.
func (s InjectSpec) msgLen() int {
	if s.MaxMsgLen <= 0 {
		return bgpMaxMsgLen
	}
	return min(max(s.MaxMsgLen, bgpEORLen), bgpExtMsgLen)
}

// buildUpdates constructs the complete byte image for the inject stream.
// A single slice is allocated up-front at the exact final size; the hot
// loop performs offset writes only. Returns the bytes and the message
// count (UPDATEs + optional EOR) for telemetry.
// senderAS is the OPEN-resolved external sender, or 0 for an internal session.
func buildUpdates(spec InjectSpec, senderAS uint32) ([]byte, int, error) {
	if spec.Count < 0 {
		return nil, 0, errors.New("count must be >= 0")
	}
	if spec.PerUpdate < 0 {
		return nil, 0, errors.New("prefixes per update must be >= 0")
	}
	if !spec.Prefix.IsValid() {
		return nil, 0, errors.New("invalid prefix")
	}
	if !spec.NextHop.IsValid() {
		return nil, 0, errors.New("invalid next hop")
	}
	if spec.Prefix.Addr().Is4() != spec.NextHop.Is4() {
		return nil, 0, errors.New("prefix and next-hop family mismatch")
	}
	// On an external session the AS_PATH carries the AS ze-peer's own OPEN
	// advertised (senderAS), which an option=asn line can set apart from the
	// spec's ASN; an internal session's AS_PATH is empty (writeASPath).
	if spec.Prefix.Addr().Is4() {
		// RFC 4271 Sections 5.1.2 and 5.1.5: preserve the negotiated session kind.
		return buildV4Unicast(spec, senderAS, senderAS == 0)
	}
	// RFC 4271 Sections 5.1.2 and 5.1.5: preserve the negotiated session kind.
	return buildV6Unicast(spec, senderAS, senderAS == 0)
}

// asPathOctets is the size of the AS_PATH attribute writeASPath writes: the
// empty attribute on an internal session, one one-AS AS_SEQUENCE on an
// external one.
func asPathOctets(internal bool) int {
	if internal {
		return asPathHeaderOctets
	}
	return asPathHeaderOctets + asPathSegmentOctets
}

// writeASPath writes the AS_PATH attribute of a route ze-peer originates at
// buf[off:], which MUST hold asPathOctets(internal) octets, and returns the
// octets written. pathAS is ignored on an internal session.
//
// RFC 4271 Section 5.1.2: "the originating speaker includes its own AS
// number in a path segment, of type AS_SEQUENCE, in the AS_PATH attribute
// of all UPDATE messages sent to an external peer."
// RFC 4271 Section 5.1.2: "the originating speaker includes an empty AS_PATH
// attribute in all UPDATE messages sent to internal peers.  (An empty AS_PATH
// attribute is one whose length field contains the value zero)."
func writeASPath(buf []byte, off int, pathAS uint32, internal bool) int {
	octets := asPathOctets(internal)
	//nolint:gosec // octets is at most asPathHeaderOctets+asPathSegmentOctets (9)
	buf[off], buf[off+1], buf[off+2] = flagWKTrans, 0x02, byte(octets-asPathHeaderOctets)
	if internal {
		return octets
	}
	// One AS_SEQUENCE (type 2) of one 4-octet AS (RFC 6793).
	buf[off+3], buf[off+4] = 0x02, 0x01
	binary.BigEndian.PutUint32(buf[off+5:off+9], pathAS)
	return octets
}

// buildV4Unicast writes ORIGIN + AS_PATH + NEXT_HOP + inline NLRI UPDATEs.
//
// RFC 4271 Sections 4.3, 5.1.2 and 5.1.5, offsets from the message start:
//
//	0..18    BGP header
//	19..20   Withdrawn Routes Length (0)
//	21..22   Total Path Attribute Length
//	23..26   ORIGIN
//	27..     AS_PATH: 3 octets (empty) on an internal session, 9 octets
//	         (one AS_SEQUENCE of pathAS) on an external one
//	         NEXT_HOP (7 octets), then the optional varied attributes, then
//	         LOCAL_PREF (7 octets, iBGP only). NLRI follows the attribute block.
func buildV4Unicast(spec InjectSpec, pathAS uint32, internal bool) ([]byte, int, error) {
	plen := spec.Prefix.Bits()
	if plen < 0 || plen > 32 {
		return nil, 0, fmt.Errorf("invalid IPv4 prefix length %d", plen)
	}
	plBytes := (plen + 7) / 8
	stride := 1 + plBytes
	// Path attrs: ORIGIN(4) + AS_PATH + NEXT_HOP(7), varied attributes,
	// and LOCAL_PREF(7) only for the internal session resolved at OPEN.
	localPrefOctets := 0
	if internal {
		localPrefOctets = 7
	}
	attrsLen := 4 + asPathOctets(internal) + 7 + spec.varyLen() + localPrefOctets
	maxMsg := spec.msgLen()
	budget := maxMsg - HeaderLen - 2 - 2 - attrsLen
	nlriPer := spec.nlriPerMsg(budget, stride)
	if nlriPer <= 0 {
		return nil, 0, errors.New("attrs exceed BGP max message size")
	}

	fullMsgs := spec.Count / nlriPer
	rem := spec.Count - fullMsgs*nlriPer
	totalMsgs := fullMsgs
	fullMsgLen := HeaderLen + 2 + 2 + attrsLen + nlriPer*stride
	partialMsgLen := 0
	if rem > 0 {
		partialMsgLen = HeaderLen + 2 + 2 + attrsLen + rem*stride
		totalMsgs++
	}
	eorLen := 0
	if spec.EndOfRIB {
		eorLen = bgpEORLen
		totalMsgs++
	}
	total := fullMsgs*fullMsgLen + partialMsgLen + eorLen
	buf := make([]byte, total)

	nh := spec.NextHop.As4()
	baseAddr := spec.Prefix.Addr().As4()
	baseInt := binary.BigEndian.Uint32(baseAddr[:])
	step := uint32(1)
	if plen < 32 {
		step = uint32(1) << (32 - plen)
	}

	off := 0
	written := 0
	msgIndex := uint32(0)
	writePrefix := func(at, msgLen int) int {
		copy(buf[at:at+16], Marker)
		//nolint:gosec // msgLen bounded by spec.msgLen() (<= 65535)
		binary.BigEndian.PutUint16(buf[at+16:at+18], uint16(msgLen))
		buf[at+18] = MsgUPDATE
		buf[at+19], buf[at+20] = 0, 0 // withdrawn routes length
		//nolint:gosec // attrsLen is under 64 octets
		binary.BigEndian.PutUint16(buf[at+21:at+23], uint16(attrsLen))
		p := at + 23
		// ORIGIN IGP
		buf[p], buf[p+1], buf[p+2], buf[p+3] = flagWKTrans, 0x01, 0x01, 0x00
		p += 4
		// RFC 4271 Section 5.1.2
		p += writeASPath(buf, p, pathAS, internal)
		// NEXT_HOP
		buf[p], buf[p+1], buf[p+2] = flagWKTrans, 0x03, 0x04
		copy(buf[p+3:p+7], nh[:])
		p += 7
		if spec.VaryAttrs {
			writeVaryAttrs(buf[p:p+varyAttrsLen], msgIndex)
			p += varyAttrsLen
		}
		// RFC 4271 Section 5.1.5: "LOCAL_PREF is a well-known attribute that SHALL be included in all UPDATE messages that a given BGP speaker sends to other internal peers."
		// RFC 4271 Section 5.1.5: "A BGP speaker MUST NOT include this attribute in UPDATE messages it sends to external peers, except in the case of BGP Confederations [RFC3065]."
		if internal {
			buf[p], buf[p+1], buf[p+2] = flagWKTrans, 5, 4
			binary.BigEndian.PutUint32(buf[p+3:p+7], 100)
			p += localPrefOctets
		}
		msgIndex++
		return p // NLRI starts here
	}
	writeNLRI := func(at, n int) {
		var tmp [4]byte
		for j := range n {
			//nolint:gosec // address wraps intentionally if count overflows /0 space
			addr := baseInt + uint32(written+j)*step
			buf[at] = byte(plen)
			binary.BigEndian.PutUint32(tmp[:], addr)
			copy(buf[at+1:at+stride], tmp[:plBytes])
			at += stride
		}
	}

	for range fullMsgs {
		nlriAt := writePrefix(off, fullMsgLen)
		writeNLRI(nlriAt, nlriPer)
		off += fullMsgLen
		written += nlriPer
	}
	if rem > 0 {
		nlriAt := writePrefix(off, partialMsgLen)
		writeNLRI(nlriAt, rem)
		off += partialMsgLen
	}
	if spec.EndOfRIB {
		copy(buf[off:off+16], Marker)
		binary.BigEndian.PutUint16(buf[off+16:off+18], bgpEORLen)
		buf[off+18] = MsgUPDATE
		// remaining 4 bytes (wdr_len + attr_len) already zero from make.
	}
	return buf, totalMsgs, nil
}

// buildV6Unicast writes ORIGIN + AS_PATH + MP_REACH_NLRI (RFC 4760) UPDATEs.
// MP_REACH always uses extended-length (flag 0x90) since its value routinely
// exceeds 255 bytes.
//
// RFC 4271 Sections 4.3, 5.1.2 and 5.1.5, offsets from the message start:
//
//	0..18    BGP header; 19..20 Withdrawn Routes Length (0)
//	21..22   Total Path Attribute Length
//	23..26   ORIGIN
//	27..     AS_PATH: 3 octets (empty) on an internal session, 9 octets
//	         (one AS_SEQUENCE of pathAS) on an external one
//	         Optional varied attributes, then LOCAL_PREF (7 octets, iBGP only)
//	         MP_REACH follows: flags/type/length(4), AFI/SAFI(3),
//	         next-hop length(1), next hop(16), reserved(1), then IPv6 NLRI.
func buildV6Unicast(spec InjectSpec, pathAS uint32, internal bool) ([]byte, int, error) {
	plen := spec.Prefix.Bits()
	if plen < 0 || plen > 128 {
		return nil, 0, fmt.Errorf("invalid IPv6 prefix length %d", plen)
	}
	plBytes := (plen + 7) / 8
	stride := 1 + plBytes
	// Base attrs: ORIGIN(4) + AS_PATH, varied attributes, and
	// LOCAL_PREF(7) only for the internal session resolved at OPEN.
	localPrefOctets := 0
	if internal {
		localPrefOctets = 7
	}
	baseAttrsLen := 4 + asPathOctets(internal) + spec.varyLen() + localPrefOctets
	// MP_REACH fixed part: attr flags(1)+type(1)+extlen(2)+AFI(2)+SAFI(1)+nh_len(1)+nh(16)+reserved(1) = 25.
	const mpFixed = 25
	budget := spec.msgLen() - HeaderLen - 2 - 2 - baseAttrsLen - mpFixed
	nlriPer := spec.nlriPerMsg(budget, stride)
	if nlriPer <= 0 {
		return nil, 0, errors.New("attrs exceed BGP max message size")
	}

	fullMsgs := spec.Count / nlriPer
	rem := spec.Count - fullMsgs*nlriPer
	totalMsgs := fullMsgs
	fullMsgLen := HeaderLen + 2 + 2 + baseAttrsLen + mpFixed + nlriPer*stride
	partialMsgLen := 0
	if rem > 0 {
		partialMsgLen = HeaderLen + 2 + 2 + baseAttrsLen + mpFixed + rem*stride
		totalMsgs++
	}
	eorLen := 0
	if spec.EndOfRIB {
		eorLen = bgpEORLen
		totalMsgs++
	}
	total := fullMsgs*fullMsgLen + partialMsgLen + eorLen
	buf := make([]byte, total)

	nh := spec.NextHop.As16()
	baseAddr := spec.Prefix.Addr().As16()
	baseBig := bigUint128(baseAddr[:])
	stepShift := 128 - plen
	off := 0
	written := 0
	msgIndex := uint32(0)

	writeMsg := func(at, msgLen, count int) int {
		copy(buf[at:at+16], Marker)
		//nolint:gosec // msgLen bounded by bgpMaxMsgLen (4096)
		binary.BigEndian.PutUint16(buf[at+16:at+18], uint16(msgLen))
		buf[at+18] = MsgUPDATE
		buf[at+19], buf[at+20] = 0, 0
		attrsTotal := baseAttrsLen + mpFixed + count*stride
		//nolint:gosec // attrsTotal bounded by bgpMaxMsgLen (4096)
		binary.BigEndian.PutUint16(buf[at+21:at+23], uint16(attrsTotal))
		p := at + 23
		// ORIGIN IGP
		buf[p], buf[p+1], buf[p+2], buf[p+3] = flagWKTrans, 0x01, 0x01, 0x00
		p += 4
		// RFC 4271 Section 5.1.2
		p += writeASPath(buf, p, pathAS, internal)
		if spec.VaryAttrs {
			writeVaryAttrs(buf[p:p+varyAttrsLen], msgIndex)
			p += varyAttrsLen
		}
		// RFC 4271 Section 5.1.5: "LOCAL_PREF is a well-known attribute that SHALL be included in all UPDATE messages that a given BGP speaker sends to other internal peers."
		// RFC 4271 Section 5.1.5: "A BGP speaker MUST NOT include this attribute in UPDATE messages it sends to external peers, except in the case of BGP Confederations [RFC3065]."
		if internal {
			buf[p], buf[p+1], buf[p+2] = flagWKTrans, 5, 4
			binary.BigEndian.PutUint32(buf[p+3:p+7], 100)
			p += localPrefOctets
		}
		msgIndex++
		mp := p
		// MP_REACH_NLRI: flags(0x90) type(14) extlen(2)
		mpValueLen := 4 + 16 + 1 + count*stride // AFI(2)+SAFI(1)+nhlen(1)+nh(16)+reserved(1)+NLRI
		buf[mp], buf[mp+1] = flagOptNonTransEx, 14
		//nolint:gosec // mpValueLen bounded by bgpMaxMsgLen (4096)
		binary.BigEndian.PutUint16(buf[mp+2:mp+4], uint16(mpValueLen))
		// AFI=2 SAFI=1
		buf[mp+4], buf[mp+5] = 0x00, 0x02
		buf[mp+6] = 0x01
		// NH length + NH
		buf[mp+7] = 0x10
		copy(buf[mp+8:mp+24], nh[:])
		buf[mp+24] = 0x00 // reserved / SNPA count
		return mp + 25    // NLRI start
	}
	writeNLRI := func(at, n int) {
		// Each NLRI: plen byte + plBytes of the 16-byte address (big-endian top).
		for j := range n {
			//nolint:gosec // int->uint64 is safe for the non-negative counter range we generate
			addr := addShiftedU128(baseBig, uint64(written+j), stepShift)
			buf[at] = byte(plen)
			writeU128(buf[at+1:at+1+plBytes], addr, plBytes)
			at += stride
		}
	}

	for range fullMsgs {
		nlriAt := writeMsg(off, fullMsgLen, nlriPer)
		writeNLRI(nlriAt, nlriPer)
		off += fullMsgLen
		written += nlriPer
	}
	if rem > 0 {
		nlriAt := writeMsg(off, partialMsgLen, rem)
		writeNLRI(nlriAt, rem)
		off += partialMsgLen
	}
	if spec.EndOfRIB {
		copy(buf[off:off+16], Marker)
		binary.BigEndian.PutUint16(buf[off+16:off+18], bgpEORLen)
		buf[off+18] = MsgUPDATE
	}
	return buf, totalMsgs, nil
}

// u128 stores a 128-bit IPv6 address as two uint64 halves (hi, lo) so that
// we can increment by a shifted step without big.Int allocation.
type u128 struct{ hi, lo uint64 }

func bigUint128(b []byte) u128 {
	return u128{
		hi: binary.BigEndian.Uint64(b[0:8]),
		lo: binary.BigEndian.Uint64(b[8:16]),
	}
}

// addShiftedU128 returns base + (i << shift) mod 2^128. shift is the number
// of low bits that stay constant per step (128 - prefix_length).
func addShiftedU128(base u128, i uint64, shift int) u128 {
	var addHi, addLo uint64
	switch {
	case shift >= 128:
		// i << 128 wraps to zero.
	case shift >= 64:
		addHi = i << uint(shift-64)
	default:
		addHi = i >> uint(64-shift)
		addLo = i << uint(shift)
	}
	lo := base.lo + addLo
	carry := uint64(0)
	if lo < base.lo {
		carry = 1
	}
	hi := base.hi + addHi + carry
	return u128{hi: hi, lo: lo}
}

func writeU128(dst []byte, v u128, n int) {
	var tmp [16]byte
	binary.BigEndian.PutUint64(tmp[0:8], v.hi)
	binary.BigEndian.PutUint64(tmp[8:16], v.lo)
	copy(dst, tmp[:n])
}

// runActive is the entry point when Config.Dial is set with Mode == ModeInject.
// It dials the target, completes an active-role BGP OPEN handshake (send OPEN ->
// read peer OPEN -> send KEEPALIVE -> read peer KEEPALIVE), then hands off to
// doInject. The scripted check peer dials through runDialCheck (peer.go) instead,
// which drives the ordinary expect/action script over the same connection.
func (p *Peer) runActive(ctx context.Context) Result {
	if p.config.Inject == nil {
		return Result{Error: errors.New("--dial requires an inject spec")}
	}
	// Signal "ready" so callers waiting on Ready() unblock; there is no
	// listener to bind when dialing.
	p.readyOnce.Do(func() { close(p.ready) })

	conn, err := p.dialTarget(ctx)
	if err != nil {
		return Result{Error: err}
	}
	defer func() {
		if cerr := conn.Close(); cerr != nil {
			p.printf("conn close: %v\n", cerr)
		}
	}()

	// Low-latency handshake, large-batch inject. SetNoDelay flips again
	// inside doInject before the bulk write.
	if tc, ok := conn.(*net.TCPConn); ok {
		if nerr := tc.SetNoDelay(true); nerr != nil {
			p.printf("set nodelay: %v\n", nerr)
		}
	}

	ourOpen, err := buildActiveOpen(p.config)
	if err != nil {
		return Result{Error: err}
	}
	p.printPayload("open sent", ourOpen[:HeaderLen], ourOpen[HeaderLen:])
	if _, werr := conn.Write(ourOpen); werr != nil {
		return Result{Error: fmt.Errorf("write OPEN: %w", werr)}
	}

	reader := newMessageReader(conn)
	peerHeader, peerBody, rerr := reader.readMessage()
	if rerr != nil {
		return Result{Error: fmt.Errorf("read peer OPEN: %w", rerr)}
	}
	if peerHeader[18] != MsgOPEN {
		return Result{Error: fmt.Errorf("expected OPEN, got type %d", peerHeader[18])}
	}
	p.printPayload("open recv", peerHeader, peerBody)

	if _, werr := conn.Write(KeepaliveMsg()); werr != nil {
		return Result{Error: fmt.Errorf("write KEEPALIVE: %w", werr)}
	}
	kaHeader, _, kerr := reader.readMessage()
	if kerr != nil {
		return Result{Error: fmt.Errorf("read peer KEEPALIVE: %w", kerr)}
	}
	if kaHeader[18] != MsgKEEPALIVE {
		return Result{Error: fmt.Errorf("expected KEEPALIVE, got type %d", kaHeader[18])}
	}

	// RFC 4271 Section 5.1.5: compare the OPEN we actually sent with the
	// remote OPEN. The passive identity resolver mirrors by default, whereas
	// buildActiveOpen can take its ASN from the inject spec.
	senderAS := zeAdvertisedAS(ourOpen[HeaderLen:])
	if senderAS == zeAdvertisedAS(peerBody) {
		senderAS = 0
	}
	return p.doInject(ctx, conn, senderAS)
}

// buildActiveOpen constructs the OPEN message we send when acting as the
// active BGP role. We advertise the single address family implied by the
// inject spec plus the 4-byte ASN capability so ze's OPEN negotiation can
// accept 32-bit ASNs. No capability mirroring: we pick the minimum set.
//
// It is the second OPEN builder in this package, and it stays separate on
// purpose. buildOpen (open.go) answers an OPEN ze already sent, and it mirrors
// ze's capability SET; the active role speaks FIRST, so there is nothing to
// mirror and the set has to be chosen. What the two share is the resolution of
// each fact, and they share it by calling one function for it rather than by
// each stating the rule: myASField narrows the AS, and Config.resolveOpenAS
// answers which AS the .ci declared.
func buildActiveOpen(cfg *Config) ([]byte, error) {
	asn := uint32(0)
	family := uint16(1) // AFI=1 IPv4 by default
	if cfg.Inject != nil {
		asn = cfg.Inject.ASN
		if cfg.Inject.Prefix.Addr().Is6() {
			family = 2
		}
	}
	// An option=asn line wins over the inject spec's origin AS. Without this the
	// line reached no carrier at all on a dialing peer, which is the silent drop
	// this package's OPEN builders exist to close. The dial target is ze's own
	// address, so a keyed declaration finds it.
	if declared, ok := cfg.resolveOpenAS(netip.Addr{}, dialTargetAddr(cfg.Dial)); ok {
		asn = declared
	}
	// MP-BGP and 4-byte ASN in one Capabilities parameter, packed by the one
	// packer. RFC 9072 Section 2
	caps := []capability.Capability{
		&capability.Multiprotocol{AFI: capability.AFI(family), SAFI: capability.SAFIUnicast},
		&capability.ASN4{ASN: asn},
	}
	optParam, extended, err := capability.PackOptionalParams([]capability.OptionalParam{capability.CapabilitiesParam(caps)})
	if err != nil {
		return nil, fmt.Errorf("active OPEN: %w", err)
	}
	// This OPEN body has no RFC 9072 envelope, so it refuses rather than write
	// extended parameters behind a one-octet Opt Parm Len.
	if extended {
		return nil, errActiveOpenTooLarge
	}

	// Router ID: derive from --dial host (active-side local identity is
	// less important than being unique; a fixed 1.1.1.1 fallback works if
	// the dial addr is not parseable).
	routerID := [4]byte{1, 1, 1, 1}
	if cfg.Dial != "" {
		if host, _, sperr := net.SplitHostPort(cfg.Dial); sperr == nil {
			if addr, perr := netip.ParseAddr(host); perr == nil {
				if addr.Is4() {
					routerID = addr.As4()
				}
			}
		}
	}

	// OPEN body: version(1) + AS(2) + hold(2) + id(4) + optlen(1) + optparam.
	// The two-octet AS field narrows to AS_TRANS above 65535 (myASField, open.go),
	// and the real AS is carried in the 4-byte ASN capability above.
	asn2 := myASField(asn)
	body := make([]byte, 0, 10+len(optParam))
	body = append(body, 4, byte(asn2>>8), byte(asn2), 0, 180)
	body = append(body, routerID[:]...)
	body = append(body, byte(len(optParam)))
	body = append(body, optParam...)

	msgLen := HeaderLen + len(body)
	msg := make([]byte, 0, msgLen)
	msg = append(msg, Marker...)
	msg = append(msg, byte(msgLen>>8), byte(msgLen), MsgOPEN)
	msg = append(msg, body...)
	return msg, nil
}

// errActiveOpenTooLarge reports capabilities past the 255 octets the RFC 4271
// OPEN body buildActiveOpen writes can carry.
var errActiveOpenTooLarge = errors.New("active OPEN: capabilities exceed 255 octets of Optional Parameters")

// dialTargetAddr reads the address out of a "host:port" dial target, or returns
// the zero Addr when it carries none.
func dialTargetAddr(target string) netip.Addr {
	host, _, err := net.SplitHostPort(target)
	if err != nil {
		return netip.Addr{}
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return addr
}

// doInject is the ModeInject connection handler after the OPEN exchange.
// senderAS is the actual external OPEN sender, or 0 for an internal session,
// following the same convention as runMessageLoop.
func (p *Peer) doInject(ctx context.Context, conn net.Conn, senderAS uint32) Result {
	if p.config.Inject == nil {
		return Result{Error: errors.New("inject mode requires an InjectSpec (--inject-prefix/--inject-count/--inject-nexthop/--inject-asn)")}
	}
	spec := *p.config.Inject
	if !spec.EndOfRIB { // default-on for stress use
		spec.EndOfRIB = true
	}

	t0 := time.Now()
	// RFC 4271 Section 5.1.5: use the completed OPEN exchange, not spec.ASN.
	buf, nMsgs, err := buildUpdates(spec, senderAS)
	if err != nil {
		return Result{Error: fmt.Errorf("build updates: %w", err)}
	}
	p.printf("inject built: %d messages, %d bytes in %s\n", nMsgs, len(buf), time.Since(t0))

	// Big sequential write: let the kernel batch. Peer turns Nagle off
	// for interactive tests; flip it on for bulk throughput.
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(false)
	}

	tWrite := time.Now()
	if _, err := conn.Write(buf); err != nil {
		return Result{Error: fmt.Errorf("inject write: %w", err)}
	}
	elapsed := time.Since(tWrite)
	mbps := float64(len(buf)) / elapsed.Seconds() / 1e6
	p.printf("inject sent: %d bytes in %s (%.1f MB/s)\n", len(buf), elapsed, mbps)

	return p.injectDwell(ctx, conn, spec.Dwell)
}

// injectDwell keeps the session alive after the stream has been written.
// Sends KEEPALIVE every 30s, drains peer-side messages, and exits on
// context cancel, dwell expiry, or peer disconnect.
func (p *Peer) injectDwell(ctx context.Context, conn net.Conn, dwell time.Duration) Result {
	var deadline <-chan time.Time
	if dwell > 0 {
		t := time.NewTimer(dwell)
		defer t.Stop()
		deadline = t.C
	}

	// Drain peer-side messages so ze's socket buffer never blocks us.
	errCh := make(chan error, 1)
	go func() {
		reader := newMessageReader(conn)
		for {
			if _, _, err := reader.readMessage(); err != nil {
				errCh <- err
				return
			}
		}
	}()

	ka := time.NewTicker(keepaliveInterval)
	defer ka.Stop()
	for {
		select {
		case <-ctx.Done():
			return Result{Success: true}
		case <-deadline:
			return Result{Success: true}
		case <-ka.C:
			if _, err := conn.Write(KeepaliveMsg()); err != nil {
				return Result{Error: fmt.Errorf("dwell keepalive: %w", err)}
			}
		case err := <-errCh:
			if errors.Is(err, io.EOF) || isConnReset(err) {
				return Result{Success: true}
			}
			return Result{Error: fmt.Errorf("dwell read: %w", err)}
		}
	}
}
