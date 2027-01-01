// Design: docs/architecture/bgp/structural-forwarding.md -- outbound attribute bucket grouping
// Related: forward_bucket.go -- recoveryBucketMerge, buildRecoveryWithdrawBody
// Related: relay_recovery.go -- queueRecoveryWithdrawal
package reactor

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// ipv4Slash24Wire returns the 4-octet RFC 4271 Section 4.3 wire NLRI for
// 10.<hi>.<lo>.0/24.
func ipv4Slash24Wire(i int) []byte {
	return []byte{24, 10, byte(i >> 8), byte(i)}
}

// ipv6Slash48Wire returns the 7-octet RFC 4760 Section 4 wire NLRI for
// 2001:db8:<i:16>::/48.
func ipv6Slash48Wire(i int) []byte {
	return []byte{48, 0x20, 0x01, 0x0d, 0xb8, byte(i >> 8), byte(i)}
}

// newWithdrawalTestAdmission stages one ordinary recovery withdrawal per raw
// NLRI via queueRecoveryWithdrawal and marks every key recoveryKeyWrite.
func newWithdrawalTestAdmission(t *testing.T, fam family.Family, nlris [][]byte) *recoveryAdmission {
	t.Helper()
	admission := (&reactorAPIAdapter{r: &Reactor{}}).newRecoveryAdmission(t.Context(), nil, nil, nil)
	for k, raw := range nlris {
		if err := queueRecoveryWithdrawal(nil, raw, fam, admission, false); err != nil {
			t.Fatalf("queueRecoveryWithdrawal(%d): %v", k, err)
		}
		admission.keys = append(admission.keys, recoveryAdmitKey{outcome: recoveryKeyWrite})
		admission.mark(k)
	}
	return admission
}

// expectedIPv4WithdrawBody builds the exact RFC 4271 Section 4.3 UPDATE body
// for the concatenated IPv4 unicast withdrawn NLRIs.
func expectedIPv4WithdrawBody(nlris ...[]byte) []byte {
	concat := slices.Concat(nlris...)
	body := make([]byte, 4+len(concat))
	binary.BigEndian.PutUint16(body[0:2], uint16(len(concat)))
	copy(body[2:], concat)
	return body
}

// expectedMPUnreachBody builds the exact RFC 4760 Section 4 / RFC 7606 Section
// 5.1 UPDATE body carrying MP_UNREACH_NLRI as the sole path attribute.
func expectedMPUnreachBody(fam family.Family, nlris ...[]byte) []byte {
	concat := slices.Concat(nlris...)
	valueLen := 3 + len(concat)
	var attrHdr []byte
	if valueLen > 0xFF {
		attrHdr = []byte{byte(attribute.FlagOptional | attribute.FlagExtLength), byte(attribute.AttrMPUnreachNLRI), byte(valueLen >> 8), byte(valueLen)}
	} else {
		attrHdr = []byte{byte(attribute.FlagOptional), byte(attribute.AttrMPUnreachNLRI), byte(valueLen)}
	}
	attrLen := len(attrHdr) + valueLen
	body := make([]byte, 0, 4+attrLen)
	body = append(body, 0, 0, byte(attrLen>>8), byte(attrLen))
	body = append(body, attrHdr...)
	body = append(body, byte(fam.AFI>>8), byte(fam.AFI), byte(fam.SAFI))
	return append(body, concat...)
}

// TestRecoveryWithdrawalPackIPv4StandardAndExtended proves that IPv4 unicast
// recovery withdrawals stage without read buffers or cache entries and pack
// into full RFC 4271 Section 4.3 UPDATE bodies bounded by 4077 octets (RFC
// 4271 Section 4) or 65516 octets (RFC 8654 Section 2).
//
// VALIDATES: 1,000 IPv4 /24 withdrawals pack into 1 UPDATE under 4077 bytes
// and 1 UPDATE under 65516 bytes, 1,500 /24 withdrawals split into 2 UPDATEs
// (1018 + 482) under 4077 bytes and 1 UPDATE under 65516 bytes, and staged
// items hold no read buffer or cache release closure.
// PREVENTS: 1-prefix withdrawal amplification during mass peer teardown and
// bufMuxStd exhaustion from per-withdrawal buffer checkouts.
func TestRecoveryWithdrawalPackIPv4StandardAndExtended(t *testing.T) {
	stdMax := fwdBucketMaxBodySize(false)
	extMax := fwdBucketMaxBodySize(true)
	if stdMax != 4077 {
		t.Fatalf("stdMax = %d, want 4077", stdMax)
	}
	if extMax != 65516 {
		t.Fatalf("extMax = %d, want 65516", extMax)
	}

	// 1,000 IPv4 /24 prefixes (4000 NLRI octets + 4 header octets = 4004 <= 4077).
	nlris1000 := make([][]byte, 1000)
	for i := range nlris1000 {
		nlris1000[i] = ipv4Slash24Wire(i)
	}
	admission := newWithdrawalTestAdmission(t, family.IPv4Unicast, nlris1000)
	for i := range admission.items {
		item := &admission.items[i]
		if item.done != nil {
			t.Fatalf("staged item %d carries a release closure; withdrawals must not enter recentUpdates", i)
		}
		if len(item.rawBodies) != 0 {
			t.Fatalf("staged item %d pre-allocated rawBodies", i)
		}
	}

	want1000 := expectedIPv4WithdrawBody(nlris1000...)
	for _, tc := range []struct {
		name    string
		maxBody int
	}{
		{name: "standard-4077", maxBody: stdMax},
		{name: "extended-65516", maxBody: extMax},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sections, staged := recoveryBucketMerge(admission, tc.maxBody)
			if len(sections) != 1 {
				t.Fatalf("sections = %d, want 1", len(sections))
			}
			if len(staged[0]) != 1000 {
				t.Fatalf("staged[0] len = %d, want 1000", len(staged[0]))
			}
			for k := range 1000 {
				if staged[0][k] != k {
					t.Fatalf("staged[0][%d] = %d, want %d", k, staged[0][k], k)
				}
			}
			if len(sections[0].rawBodies) != 1 {
				t.Fatalf("rawBodies = %d, want 1", len(sections[0].rawBodies))
			}
			body := sections[0].rawBodies[0]
			if len(body) > tc.maxBody {
				t.Fatalf("body len = %d exceeds maxBody %d", len(body), tc.maxBody)
			}
			if !bytes.Equal(body, want1000) {
				t.Fatalf("packed IPv4 body mismatch (len %d, want %d)", len(body), len(want1000))
			}
			u, err := message.UnpackUpdate(body)
			if err != nil {
				t.Fatalf("UnpackUpdate: %v", err)
			}
			if len(u.PathAttributes) != 0 || len(u.NLRI) != 0 {
				t.Fatalf("unexpected attrs (%d) or nlri (%d) in withdrawal", len(u.PathAttributes), len(u.NLRI))
			}
			if !bytes.Equal(u.WithdrawnRoutes, slices.Concat(nlris1000...)) {
				t.Fatal("decoded WithdrawnRoutes mismatch")
			}
		})
	}

	// 1,500 IPv4 /24 prefixes split into 2 UPDATEs under 4077 bytes (1018 + 482)
	// and pack into 1 UPDATE under RFC 8654 65516 bytes.
	nlris1500 := make([][]byte, 1500)
	for i := range nlris1500 {
		nlris1500[i] = ipv4Slash24Wire(i)
	}
	adm1500 := newWithdrawalTestAdmission(t, family.IPv4Unicast, nlris1500)

	stdSections, stdStaged := recoveryBucketMerge(adm1500, stdMax)
	const fitStd = (4077 - 4) / 4 // 1018 prefixes = 4076 bytes.
	if len(stdSections) != 2 {
		t.Fatalf("std 1500 sections = %d, want 2", len(stdSections))
	}
	if len(stdStaged[0]) != fitStd || len(stdStaged[1]) != 1500-fitStd {
		t.Fatalf("std 1500 staged counts = [%d, %d], want [%d, %d]", len(stdStaged[0]), len(stdStaged[1]), fitStd, 1500-fitStd)
	}
	if !bytes.Equal(stdSections[0].rawBodies[0], expectedIPv4WithdrawBody(nlris1500[:fitStd]...)) {
		t.Fatal("std section 0 wire bytes mismatch")
	}
	if !bytes.Equal(stdSections[1].rawBodies[0], expectedIPv4WithdrawBody(nlris1500[fitStd:]...)) {
		t.Fatal("std section 1 wire bytes mismatch")
	}

	extSections, extStaged := recoveryBucketMerge(adm1500, extMax)
	if len(extSections) != 1 || len(extStaged[0]) != 1500 {
		t.Fatalf("ext 1500 sections = %d (staged %d), want 1 (1500)", len(extSections), len(extStaged[0]))
	}
	if !bytes.Equal(extSections[0].rawBodies[0], expectedIPv4WithdrawBody(nlris1500...)) {
		t.Fatal("ext 1500 wire bytes mismatch")
	}
}

// TestRecoveryWithdrawalPackIPv6MPUnreachHeaders proves that MP family
// recovery withdrawals pack into MP_UNREACH_NLRI with the 3-byte attribute
// header (0x80) at or below 255 value octets and the 4-byte FlagExtLength
// header (0x90) above 255 value octets.
//
// VALIDATES: 100 IPv6 /48 withdrawals pack into 1 MP_UNREACH_NLRI UPDATE with
// 0x90 extended-length header, <=255-byte batches (1, 10, and the exact 255-byte
// 36-prefix boundary) use 0x80 3-byte header, and 37 prefixes (262 value bytes)
// flip cleanly to 0x90.
// PREVENTS: malformed MP_UNREACH_NLRI attribute length encoding or unpacked
// 1-prefix IPv6 withdrawals.
func TestRecoveryWithdrawalPackIPv6MPUnreachHeaders(t *testing.T) {
	stdMax := fwdBucketMaxBodySize(false)
	cases := []struct {
		name      string
		count     int
		wantFlags byte
	}{
		{name: "single-prefix", count: 1, wantFlags: byte(attribute.FlagOptional)},
		{name: "small-batch-10", count: 10, wantFlags: byte(attribute.FlagOptional)},
		// 3 + 36*7 = 255 octets: largest value fitting 1-byte length (0x80).
		{name: "exact-255-boundary", count: 36, wantFlags: byte(attribute.FlagOptional)},
		// 3 + 37*7 = 262 octets: first batch requiring FlagExtLength (0x90).
		{name: "cross-256-boundary", count: 37, wantFlags: byte(attribute.FlagOptional | attribute.FlagExtLength)},
		// 3 + 100*7 = 703 octets: FlagExtLength (0x90).
		{name: "batch-100", count: 100, wantFlags: byte(attribute.FlagOptional | attribute.FlagExtLength)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nlris := make([][]byte, tc.count)
			for i := range nlris {
				nlris[i] = ipv6Slash48Wire(i)
			}
			admission := newWithdrawalTestAdmission(t, family.IPv6Unicast, nlris)
			sections, staged := recoveryBucketMerge(admission, stdMax)
			if len(sections) != 1 {
				t.Fatalf("sections = %d, want 1", len(sections))
			}
			if len(staged[0]) != tc.count {
				t.Fatalf("staged[0] len = %d, want %d", len(staged[0]), tc.count)
			}
			if len(sections[0].rawBodies) != 1 {
				t.Fatalf("rawBodies = %d, want 1", len(sections[0].rawBodies))
			}
			body := sections[0].rawBodies[0]
			want := expectedMPUnreachBody(family.IPv6Unicast, nlris...)
			if !bytes.Equal(body, want) {
				t.Fatalf("MP_UNREACH body mismatch: got %x, want %x", body, want)
			}
			if body[4] != tc.wantFlags {
				t.Fatalf("attr flags = 0x%02x, want 0x%02x", body[4], tc.wantFlags)
			}
			if body[5] != byte(attribute.AttrMPUnreachNLRI) {
				t.Fatalf("attr code = %d, want %d (MP_UNREACH_NLRI)", body[5], attribute.AttrMPUnreachNLRI)
			}
			u, err := message.UnpackUpdate(body)
			if err != nil {
				t.Fatalf("UnpackUpdate: %v", err)
			}
			if len(u.WithdrawnRoutes) != 0 || len(u.NLRI) != 0 {
				t.Fatalf("expected empty legacy fields, got wd=%d nlri=%d", len(u.WithdrawnRoutes), len(u.NLRI))
			}
			_, flags, value, found := attribute.AttrFind(u.PathAttributes, attribute.AttrMPUnreachNLRI)
			if !found {
				t.Fatal("MP_UNREACH_NLRI attribute missing after unpack")
			}
			if byte(flags) != tc.wantFlags {
				t.Fatalf("decoded flags = 0x%02x, want 0x%02x", byte(flags), tc.wantFlags)
			}
			if binary.BigEndian.Uint16(value[0:2]) != uint16(family.AFIIPv6) || value[2] != byte(family.SAFIUnicast) {
				t.Fatalf("decoded AFI/SAFI = (%d, %d), want (2, 1)", binary.BigEndian.Uint16(value[0:2]), value[2])
			}
			if !bytes.Equal(value[3:], slices.Concat(nlris...)) {
				t.Fatal("decoded MP_UNREACH NLRI bytes mismatch")
			}
		})
	}

	// Verify splitting MP_UNREACH_NLRI across 4077 bytes:
	// 4 + 4 (ext hdr) + 3 (AFI/SAFI) = 11 bytes overhead -> (4077 - 11) / 7 = 580 prefixes.
	nlris600 := make([][]byte, 600)
	for i := range nlris600 {
		nlris600[i] = ipv6Slash48Wire(i)
	}
	adm600 := newWithdrawalTestAdmission(t, family.IPv6Unicast, nlris600)
	sections, staged := recoveryBucketMerge(adm600, stdMax)
	const fitV6 = (4077 - 4 - 4 - 3) / 7 // 580 prefixes = 4071 bytes.
	if len(sections) != 2 {
		t.Fatalf("v6 600 sections = %d, want 2", len(sections))
	}
	if len(staged[0]) != fitV6 || len(staged[1]) != 600-fitV6 {
		t.Fatalf("v6 600 staged counts = [%d, %d], want [%d, %d]", len(staged[0]), len(staged[1]), fitV6, 600-fitV6)
	}
	if !bytes.Equal(sections[0].rawBodies[0], expectedMPUnreachBody(family.IPv6Unicast, nlris600[:fitV6]...)) {
		t.Fatal("v6 split section 0 mismatch")
	}
	if !bytes.Equal(sections[1].rawBodies[0], expectedMPUnreachBody(family.IPv6Unicast, nlris600[fitV6:]...)) {
		t.Fatal("v6 split section 1 mismatch")
	}
}

// TestRecoveryWithdrawalPackSeparatesPathsLimitDemotion proves that
// PATHS-LIMIT demotion withdrawals (pathsLimitDemotion == true) never pack
// with ordinary withdrawals (pathsLimitDemotion == false), while matching
// consecutive withdrawals of each kind pack together preserving ADD-PATH Path
// Identifiers.
//
// VALIDATES: pathsLimitDemotion == true and false stay in separate sections
// with their exact flag and ADD-PATH NLRI bytes preserved.
// PREVENTS: an ordinary recovery withdrawal inheriting pathsLimitDemotion == true
// and withdrawing a current path, or a demotion inheriting false and being skipped.
func TestRecoveryWithdrawalPackSeparatesPathsLimitDemotion(t *testing.T) {
	addPathNLRI := func(pathID uint32, i int) []byte {
		raw := make([]byte, 8)
		binary.BigEndian.PutUint32(raw[0:4], pathID)
		copy(raw[4:], ipv4Slash24Wire(i))
		return raw
	}
	p0 := addPathNLRI(10, 0)
	p1 := addPathNLRI(11, 1)
	p2 := addPathNLRI(20, 2)
	p3 := addPathNLRI(21, 3)
	p4 := addPathNLRI(30, 4)

	admission := (&reactorAPIAdapter{r: &Reactor{}}).newRecoveryAdmission(t.Context(), nil, nil, nil)
	entries := []struct {
		raw      []byte
		demotion bool
	}{
		{raw: p0, demotion: true},
		{raw: p1, demotion: true},
		{raw: p2, demotion: false},
		{raw: p3, demotion: false},
		{raw: p4, demotion: true},
	}
	for k, e := range entries {
		if err := queueRecoveryWithdrawal(nil, e.raw, family.IPv4Unicast, admission, e.demotion); err != nil {
			t.Fatalf("queueRecoveryWithdrawal(%d): %v", k, err)
		}
		admission.keys = append(admission.keys, recoveryAdmitKey{outcome: recoveryKeyWrite})
		admission.mark(k)
	}

	sections, staged := recoveryBucketMerge(admission, fwdBucketMaxBodySize(false))
	wantStaged := [][]int{{0, 1}, {2, 3}, {4}}
	if !slices.EqualFunc(staged, wantStaged, slices.Equal[[]int]) {
		t.Fatalf("staged = %v, want %v", staged, wantStaged)
	}
	wantDemotion := []bool{true, false, true}
	wantBodies := [][]byte{
		expectedIPv4WithdrawBody(p0, p1),
		expectedIPv4WithdrawBody(p2, p3),
		expectedIPv4WithdrawBody(p4),
	}
	for k := range sections {
		if sections[k].pathsLimitDemotion != wantDemotion[k] {
			t.Errorf("section %d pathsLimitDemotion = %v, want %v", k, sections[k].pathsLimitDemotion, wantDemotion[k])
		}
		if len(sections[k].rawBodies) != 1 || !bytes.Equal(sections[k].rawBodies[0], wantBodies[k]) {
			t.Errorf("section %d body = %x, want %x", k, sections[k].rawBodies, wantBodies[k])
		}
	}
}

// TestRecoveryWithdrawalPackPreservesOrderAcrossAnnouncements proves that an
// interleaved [withdraw, announce, withdraw] sequence never merges withdrawals
// across an announcement and preserves exact staging order (as required by
// pathsLimitWithdrawFirst and per-key election ordering).
//
// VALIDATES: [wd0, ann1, wd2] produces 3 sections in exact order, and
// [wd0, wd1, ann2, ann3, wd4, wd5] packs each contiguous run into 3 sections.
// PREVENTS: reordering withdrawals past announcements or mixing announcements
// and withdrawals in one packed body.
func TestRecoveryWithdrawalPackPreservesOrderAcrossAnnouncements(t *testing.T) {
	source := new(Peer)
	attrs := []byte{0x40, 0x01, 0x01, 0x00} // RFC 4271 Section 4.3: ORIGIN IGP.
	w0 := ipv4Slash24Wire(1)
	w1 := ipv4Slash24Wire(2)
	a0 := ipv4Slash24Wire(3)
	a1 := ipv4Slash24Wire(4)
	w2 := ipv4Slash24Wire(5)
	w3 := ipv4Slash24Wire(6)

	t.Run("withdraw-announce-withdraw", func(t *testing.T) {
		admission := (&reactorAPIAdapter{r: &Reactor{}}).newRecoveryAdmission(t.Context(), nil, nil, nil)
		if err := queueRecoveryWithdrawal(nil, w0, family.IPv4Unicast, admission, false); err != nil {
			t.Fatal(err)
		}
		admission.keys = append(admission.keys, recoveryAdmitKey{outcome: recoveryKeyWrite})
		admission.mark(0)

		admission.items = append(admission.items, fwdItem{
			authority:          adjOutRecovery,
			receivedPeer:       source,
			receivedGeneration: 1,
			sourceMessageID:    42,
			rawBodies:          [][]byte{recoveryPackBodyOf(attrs, a0)},
		})
		admission.keys = append(admission.keys, recoveryAdmitKey{outcome: recoveryKeyWrite})
		admission.mark(1)

		if err := queueRecoveryWithdrawal(nil, w2, family.IPv4Unicast, admission, false); err != nil {
			t.Fatal(err)
		}
		admission.keys = append(admission.keys, recoveryAdmitKey{outcome: recoveryKeyWrite})
		admission.mark(2)

		sections, staged := recoveryBucketMerge(admission, fwdBucketMaxBodySize(false))
		wantStaged := [][]int{{0}, {1}, {2}}
		if !slices.EqualFunc(staged, wantStaged, slices.Equal[[]int]) {
			t.Fatalf("staged = %v, want %v", staged, wantStaged)
		}
		wantBodies := [][]byte{
			expectedIPv4WithdrawBody(w0),
			recoveryPackBodyOf(attrs, a0),
			expectedIPv4WithdrawBody(w2),
		}
		for k := range sections {
			if len(sections[k].rawBodies) != 1 || !bytes.Equal(sections[k].rawBodies[0], wantBodies[k]) {
				t.Errorf("section %d body = %x, want %x", k, sections[k].rawBodies, wantBodies[k])
			}
		}
	})

	t.Run("contiguous-runs-packed-in-order", func(t *testing.T) {
		admission := (&reactorAPIAdapter{r: &Reactor{}}).newRecoveryAdmission(t.Context(), nil, nil, nil)
		for idx, raw := range [][]byte{w0, w1} {
			if err := queueRecoveryWithdrawal(nil, raw, family.IPv4Unicast, admission, true); err != nil {
				t.Fatal(err)
			}
			admission.keys = append(admission.keys, recoveryAdmitKey{outcome: recoveryKeyWrite})
			admission.mark(idx)
		}
		for idx, raw := range [][]byte{a0, a1} {
			admission.items = append(admission.items, fwdItem{
				authority:          adjOutRecovery,
				receivedPeer:       source,
				receivedGeneration: 1,
				sourceMessageID:    42,
				rawBodies:          [][]byte{recoveryPackBodyOf(attrs, raw)},
			})
			admission.keys = append(admission.keys, recoveryAdmitKey{outcome: recoveryKeyWrite})
			admission.mark(2 + idx)
		}
		for idx, raw := range [][]byte{w2, w3} {
			if err := queueRecoveryWithdrawal(nil, raw, family.IPv4Unicast, admission, false); err != nil {
				t.Fatal(err)
			}
			admission.keys = append(admission.keys, recoveryAdmitKey{outcome: recoveryKeyWrite})
			admission.mark(4 + idx)
		}

		sections, staged := recoveryBucketMerge(admission, fwdBucketMaxBodySize(false))
		wantStaged := [][]int{{0, 1}, {2, 3}, {4, 5}}
		if !slices.EqualFunc(staged, wantStaged, slices.Equal[[]int]) {
			t.Fatalf("staged = %v, want %v", staged, wantStaged)
		}
		wantBodies := [][]byte{
			expectedIPv4WithdrawBody(w0, w1),
			recoveryPackBodyOf(attrs, slices.Concat(a0, a1)),
			expectedIPv4WithdrawBody(w2, w3),
		}
		for k := range sections {
			if len(sections[k].rawBodies) != 1 || !bytes.Equal(sections[k].rawBodies[0], wantBodies[k]) {
				t.Errorf("section %d body = %x, want %x", k, sections[k].rawBodies, wantBodies[k])
			}
		}
	})
}

// TestRecoveryWithdrawalPackExcludesRejectedKeys proves that recoveryBucketMerge
// honors admission.writes(j) and omits every rejected key (held, gone, left
// owed, re-owed, or policy-held) from the packed withdrawal bodies and staged
// index slices.
//
// VALIDATES: only admitted keys (admission.writes(j) == true) appear in the
// packed wire body and staged index map.
// PREVENTS: withdrawing a prefix whose owed key was overtaken, already held,
// or rejected by admit.
func TestRecoveryWithdrawalPackExcludesRejectedKeys(t *testing.T) {
	p0 := ipv4Slash24Wire(10)
	p1 := ipv4Slash24Wire(11)
	p2 := ipv4Slash24Wire(12)
	p3 := ipv4Slash24Wire(13)
	p4 := ipv4Slash24Wire(14)
	p5 := ipv4Slash24Wire(15)
	p6 := ipv4Slash24Wire(16)

	admission := (&reactorAPIAdapter{r: &Reactor{}}).newRecoveryAdmission(t.Context(), nil, nil, nil)
	outcomes := []struct {
		raw     []byte
		outcome recoveryKeyOutcome
		held    bool
	}{
		{raw: p0, outcome: recoveryKeyWrite},
		{raw: p1, outcome: recoveryKeyHeld},
		{raw: p2, outcome: recoveryKeyGone},
		{raw: p3, outcome: recoveryKeyWrite},
		{raw: p4, outcome: recoveryKeyLeftOwed},
		{raw: p5, outcome: recoveryKeyReowed},
		{raw: p6, outcome: recoveryKeyPolicyStale, held: true},
	}
	for k, tc := range outcomes {
		if err := queueRecoveryWithdrawal(nil, tc.raw, family.IPv4Unicast, admission, false); err != nil {
			t.Fatalf("queueRecoveryWithdrawal(%d): %v", k, err)
		}
		admission.keys = append(admission.keys, recoveryAdmitKey{outcome: tc.outcome})
		admission.mark(k)
		if tc.held {
			admission.holdSection(k)
		}
	}

	sections, staged := recoveryBucketMerge(admission, fwdBucketMaxBodySize(false))
	wantStaged := [][]int{{0, 3}}
	if !slices.EqualFunc(staged, wantStaged, slices.Equal[[]int]) {
		t.Fatalf("staged = %v, want %v", staged, wantStaged)
	}
	if len(sections) != 1 || len(sections[0].rawBodies) != 1 {
		t.Fatalf("sections = %d, want 1 section with 1 body", len(sections))
	}
	wantBody := expectedIPv4WithdrawBody(p0, p3)
	if !bytes.Equal(sections[0].rawBodies[0], wantBody) {
		t.Fatalf("body = %x, want %x", sections[0].rawBodies[0], wantBody)
	}
}

// TestRecoveryWithdrawalPackSeparatesFamiliesAndGuardsInput proves that
// consecutive withdrawals of different address families stay in separate
// sections and that queueRecoveryWithdrawal refuses empty or oversized NLRIs.
//
// VALIDATES: IPv4 unicast and IPv6 unicast withdrawals never pack together,
// empty NLRI returns errRelayIncompleteRoute, and oversized NLRI returns errRelayTooLarge.
// PREVENTS: mixing address families in one UPDATE or staging malformed
// zero-length / over-length withdrawal NLRIs.
func TestRecoveryWithdrawalPackSeparatesFamiliesAndGuardsInput(t *testing.T) {
	admission := (&reactorAPIAdapter{r: &Reactor{}}).newRecoveryAdmission(t.Context(), nil, nil, nil)
	if err := queueRecoveryWithdrawal(nil, nil, family.IPv4Unicast, admission, false); !errors.Is(err, errRelayIncompleteRoute) {
		t.Fatalf("empty NLRI err = %v, want errRelayIncompleteRoute", err)
	}
	oversized := make([]byte, maxUpdateBody)
	if err := queueRecoveryWithdrawal(nil, oversized, family.IPv4Unicast, admission, false); !errors.Is(err, errRelayTooLarge) {
		t.Fatalf("oversized IPv4 NLRI err = %v, want errRelayTooLarge", err)
	}
	if err := queueRecoveryWithdrawal(nil, oversized, family.IPv6Unicast, admission, false); !errors.Is(err, errRelayTooLarge) {
		t.Fatalf("oversized IPv6 NLRI err = %v, want errRelayTooLarge", err)
	}

	v4a, v4b := ipv4Slash24Wire(1), ipv4Slash24Wire(2)
	v6a, v6b := ipv6Slash48Wire(1), ipv6Slash48Wire(2)
	m4a, m4b := ipv4Slash24Wire(3), ipv4Slash24Wire(4)
	entries := []struct {
		fam family.Family
		raw []byte
	}{
		{fam: family.IPv4Unicast, raw: v4a},
		{fam: family.IPv4Unicast, raw: v4b},
		{fam: family.IPv6Unicast, raw: v6a},
		{fam: family.IPv6Unicast, raw: v6b},
		{fam: family.IPv4Multicast, raw: m4a},
		{fam: family.IPv4Multicast, raw: m4b},
	}
	for k, e := range entries {
		if err := queueRecoveryWithdrawal(nil, e.raw, e.fam, admission, false); err != nil {
			t.Fatalf("queueRecoveryWithdrawal(%d): %v", k, err)
		}
		admission.keys = append(admission.keys, recoveryAdmitKey{outcome: recoveryKeyWrite})
		admission.mark(k)
	}

	sections, staged := recoveryBucketMerge(admission, fwdBucketMaxBodySize(false))
	wantStaged := [][]int{{0, 1}, {2, 3}, {4, 5}}
	if !slices.EqualFunc(staged, wantStaged, slices.Equal[[]int]) {
		t.Fatalf("staged = %v, want %v", staged, wantStaged)
	}
	if !bytes.Equal(sections[0].rawBodies[0], expectedIPv4WithdrawBody(v4a, v4b)) {
		t.Fatalf("IPv4 section mismatch: %x", sections[0].rawBodies[0])
	}
	if !bytes.Equal(sections[1].rawBodies[0], expectedMPUnreachBody(family.IPv6Unicast, v6a, v6b)) {
		t.Fatalf("IPv6 section mismatch: %x", sections[1].rawBodies[0])
	}
	if !bytes.Equal(sections[2].rawBodies[0], expectedMPUnreachBody(family.IPv4Multicast, m4a, m4b)) {
		t.Fatalf("IPv4 multicast section mismatch: %x", sections[2].rawBodies[0])
	}
}
