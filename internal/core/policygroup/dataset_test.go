// Design: docs/architecture/config/yang-config-design.md -- Stored address-group dataset codec tests

package policygroup

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/zefs"
)

var testZeroDigest = strings.Repeat("0", 64)

func encodeTestDataset(t *testing.T, d Dataset) []byte {
	t.Helper()
	buf := make([]byte, d.EncodedLen())
	if written := d.WriteTo(buf, 0); written != len(buf) {
		t.Fatalf("WriteTo wrote %d bytes, EncodedLen is %d", written, len(buf))
	}
	return buf
}

func testStoredKey(d Dataset, value []byte) string {
	digest := DatasetDigest(value)
	return zefs.KeyAddressGroupDataset.Key(d.Group(), hex.EncodeToString(digest[:]))
}

func mustTestDataset(t *testing.T, in DatasetInput) Dataset {
	t.Helper()
	d, err := NewDataset(in)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func sampleDatasetInput() DatasetInput {
	return DatasetInput{
		Group:       "drop-list",
		SourceKind:  "feed",
		SourceKey:   "feed:https://lists.example.net/drop.txt",
		IPv4:        []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.128/25"), netip.MustParsePrefix("203.0.113.7/32")},
		IPv6:        []netip.Prefix{netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2001:db8:1:2::/63"), netip.MustParsePrefix("2001:db8::1/128")},
		FetchedAt:   time.Date(2026, 12, 15, 1, 2, 3, 0, time.UTC),
		ValidatedAt: time.Date(2026, 12, 15, 4, 5, 6, 0, time.UTC),
	}
}

// VALIDATES: Dataset encoding and decoding round-trip all fields, raw family bitmap,
// timestamps, and non-zero WriteTo offsets, including complete empty negative datasets.
// PREVENTS: silent data loss or family-bitmap drift across storage round-trips.
func TestDatasetRoundTrip(t *testing.T) {
	in := sampleDatasetInput()
	original := mustTestDataset(t, in)
	if original.RawFamilies() != FamilyBitIPv4|FamilyBitIPv6 {
		t.Fatalf("RawFamilies = 0x%02x, want 0x%02x", original.RawFamilies(), FamilyBitIPv4|FamilyBitIPv6)
	}
	if !original.HasIPv4() || !original.HasIPv6() {
		t.Fatalf("HasIPv4=%t HasIPv6=%t, want both true", original.HasIPv4(), original.HasIPv6())
	}
	encoded := encodeTestDataset(t, original)
	key := testStoredKey(original, encoded)
	decoded, err := DecodeDataset(key, encoded)
	if err != nil {
		t.Fatal(err)
	}
	requireSameDataset(t, decoded, in)
	if !decoded.StaleSince().IsZero() {
		t.Fatalf("unset stale-since read back as %s", decoded.StaleSince())
	}

	group, ok := DatasetKeyGroup(key)
	if !ok || group != in.Group {
		t.Fatalf("DatasetKeyGroup(%q) = %q, %t, want %q, true", key, group, ok, in.Group)
	}
	encDigest := DatasetDigest(encoded)
	digestHex := hex.EncodeToString(encDigest[:])
	builtKey, err := DatasetKey(in.Group, digestHex)
	if err != nil || builtKey != key {
		t.Fatalf("DatasetKey = %q, %v, want %q", builtKey, err, key)
	}

	// Non-zero WriteTo offset with StaleSince set.
	in.StaleSince = time.Date(2026, 12, 15, 7, 8, 9, 0, time.UTC)
	stale := mustTestDataset(t, in)
	const offset = 9
	buf := make([]byte, offset+stale.EncodedLen())
	if written := stale.WriteTo(buf, offset); written != stale.EncodedLen() {
		t.Fatalf("WriteTo at offset wrote %d, want %d", written, stale.EncodedLen())
	}
	decoded, err = DecodeDataset(testStoredKey(stale, buf[offset:]), buf[offset:])
	if err != nil {
		t.Fatal(err)
	}
	requireSameDataset(t, decoded, in)
	if !decoded.StaleSince().Equal(in.StaleSince) {
		t.Fatalf("stale-since = %s, want %s", decoded.StaleSince(), in.StaleSince)
	}

	// Complete negative dataset (no IPv4, no IPv6, RawFamilies == 0).
	negIn := DatasetInput{
		Group:       "neg-group",
		SourceKind:  "resolver",
		SourceKey:   "resolver:missing.example",
		FetchedAt:   time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
		ValidatedAt: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
	}
	neg := mustTestDataset(t, negIn)
	if neg.RawFamilies() != 0 || neg.HasIPv4() || neg.HasIPv6() {
		t.Fatalf("negative RawFamilies = 0x%02x, want 0", neg.RawFamilies())
	}
	negBytes := encodeTestDataset(t, neg)
	negDecoded, err := DecodeDataset(testStoredKey(neg, negBytes), negBytes)
	if err != nil {
		t.Fatal(err)
	}
	if negDecoded.RawFamilies() != 0 || len(negDecoded.IPv4()) != 0 || len(negDecoded.IPv6()) != 0 {
		t.Fatalf("decoded negative = %+v", negDecoded)
	}

	// Single-family full cover (0.0.0.0/0) marks IPv4 present and IPv6 absent.
	fullV4 := mustTestDataset(t, DatasetInput{
		Group:      "full-v4",
		SourceKind: "feed",
		SourceKey:  "feed:https://example.net/all.txt",
		IPv4:       []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")},
	})
	if !fullV4.HasIPv4() || fullV4.HasIPv6() {
		t.Fatalf("full-v4 families: HasIPv4=%t HasIPv6=%t", fullV4.HasIPv4(), fullV4.HasIPv6())
	}
}

func requireSameDataset(t *testing.T, got Dataset, want DatasetInput) {
	t.Helper()
	if got.Group() != want.Group || got.SourceKind() != want.SourceKind || got.SourceKey() != want.SourceKey {
		t.Fatalf("identity = (%q, %q, %q), want (%q, %q, %q)",
			got.Group(), got.SourceKind(), got.SourceKey(), want.Group, want.SourceKind, want.SourceKey)
	}
	if !slices.Equal(got.IPv4(), want.IPv4) {
		t.Fatalf("IPv4 = %v, want %v", got.IPv4(), want.IPv4)
	}
	if !slices.Equal(got.IPv6(), want.IPv6) {
		t.Fatalf("IPv6 = %v, want %v", got.IPv6(), want.IPv6)
	}
	if !got.FetchedAt().Equal(want.FetchedAt) || !got.ValidatedAt().Equal(want.ValidatedAt) {
		t.Fatalf("times = %s, %s, want %s, %s", got.FetchedAt(), got.ValidatedAt(), want.FetchedAt, want.ValidatedAt)
	}
}

// VALIDATES: NewDataset refuses lists exceeding DatasetFamilyMax with both family
// counts and the bound in the error message.
// PREVENTS: truncating an oversized feed or storing more than 500,000 prefixes per family.
func TestDatasetRefusesOverFamilyBound(t *testing.T) {
	in := DatasetInput{
		Group:      "huge-v4",
		SourceKind: "feed",
		SourceKey:  "feed:https://example.net/huge.txt",
		IPv4:       make([]netip.Prefix, DatasetFamilyMax+1),
		IPv6:       []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")},
	}
	for i := range in.IPv4 {
		in.IPv4[i] = netip.MustParsePrefix("192.0.2.0/24")
	}
	_, err := NewDataset(in)
	if !errors.Is(err, ErrDatasetTooLarge) {
		t.Fatalf("IPv4 over cap: error = %v, want ErrDatasetTooLarge", err)
	}
	if !strings.Contains(err.Error(), "500001 IPv4 and 1 IPv6") || !strings.Contains(err.Error(), "500000") {
		t.Fatalf("IPv4 over cap error %q must name both counts and bound", err)
	}

	inV6 := DatasetInput{
		Group:      "huge-v6",
		SourceKind: "feed",
		SourceKey:  "feed:https://example.net/huge6.txt",
		IPv4:       []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")},
		IPv6:       make([]netip.Prefix, DatasetFamilyMax+1),
	}
	for i := range inV6.IPv6 {
		inV6.IPv6[i] = netip.MustParsePrefix("2001:db8::/32")
	}
	_, err = NewDataset(inV6)
	if !errors.Is(err, ErrDatasetTooLarge) {
		t.Fatalf("IPv6 over cap: error = %v, want ErrDatasetTooLarge", err)
	}
	if !strings.Contains(err.Error(), "1 IPv4 and 500001 IPv6") || !strings.Contains(err.Error(), "500000") {
		t.Fatalf("IPv6 over cap error %q must name both counts and bound", err)
	}
}

// VALIDATES: 500,000 widest IPv4 (/32) and 500,000 widest IPv6 (/128) prefixes
// encode within zefs.DatasetValueMax and decode back identical.
// PREVENTS: a maximum-sized dataset exceeding the state-store RPC bound.
func TestDatasetAtBoundFitsValueMax(t *testing.T) {
	in := DatasetInput{
		Group:       "max-feed",
		SourceKind:  "feed",
		SourceKey:   "feed:https://lists.example.net/max.txt",
		FetchedAt:   time.Unix(1_800_000_000, 0).UTC(),
		ValidatedAt: time.Unix(1_800_000_000, 0).UTC(),
		IPv4:        make([]netip.Prefix, DatasetFamilyMax),
		IPv6:        make([]netip.Prefix, DatasetFamilyMax),
	}
	for i := range DatasetFamilyMax {
		var v4 [4]byte
		binary.BigEndian.PutUint32(v4[:], uint32(0x0a000000+i))
		in.IPv4[i] = netip.PrefixFrom(netip.AddrFrom4(v4), 32)
		var v6 [16]byte
		v6[0], v6[1] = 0x20, 0x01
		binary.BigEndian.PutUint32(v6[12:], uint32(i))
		in.IPv6[i] = netip.PrefixFrom(netip.AddrFrom16(v6), 128)
	}
	d := mustTestDataset(t, in)
	value := encodeTestDataset(t, d)
	if len(value) > zefs.DatasetValueMax {
		t.Fatalf("largest dataset is %d bytes, over zefs.DatasetValueMax (%d)", len(value), zefs.DatasetValueMax)
	}
	decoded, err := DecodeDataset(testStoredKey(d, value), value)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(decoded.IPv4(), in.IPv4) || !slices.Equal(decoded.IPv6(), in.IPv6) {
		t.Fatal("largest dataset did not decode back identical")
	}
}

// VALIDATES: DecodeDataset rejects corrupted digests, truncations, bad versions,
// key identity mismatches, oversize blobs, bad family bitmaps, and malformed fields.
// PREVENTS: damaged or miskeyed storage bytes being accepted as group membership.
func TestDatasetDecodeRejectsCorruption(t *testing.T) {
	d := mustTestDataset(t, sampleDatasetInput())
	value := encodeTestDataset(t, d)
	key := testStoredKey(d, value)

	// Bit flips in every region fail digest check.
	for _, offset := range []int{1, 5, 30, len(value) - 40, len(value) - 1} {
		corrupt := slices.Clone(value)
		corrupt[offset] ^= 0x01
		if _, err := DecodeDataset(key, corrupt); !errors.Is(err, ErrDatasetDigest) {
			t.Fatalf("byte %d flipped: error = %v, want ErrDatasetDigest", offset, err)
		}
	}

	// Truncations fail: below fixedLen with ErrDatasetTruncated, above with a named error.
	for size := range value {
		_, err := DecodeDataset(key, value[:size])
		if err == nil {
			t.Fatalf("truncated to %d of %d bytes decoded", size, len(value))
		}
		if size < datasetFixedLen && !errors.Is(err, ErrDatasetTruncated) {
			t.Fatalf("truncated to %d bytes: error = %v, want ErrDatasetTruncated", size, err)
		}
	}

	// Size boundary at and over zefs.DatasetValueMax.
	atBound := make([]byte, zefs.DatasetValueMax)
	if _, err := DecodeDataset(key, atBound); !errors.Is(err, ErrDatasetVersion) {
		t.Fatalf("zero buffer at bound: error = %v, want ErrDatasetVersion", err)
	}
	overBound := make([]byte, zefs.DatasetValueMax+1)
	if _, err := DecodeDataset(key, overBound); !errors.Is(err, ErrDatasetTooLarge) {
		t.Fatalf("over bound: error = %v, want ErrDatasetTooLarge", err)
	}

	// Wrong key (different group or different digest) fails identity check.
	valDigest := DatasetDigest(value)
	ownDigest := hex.EncodeToString(valDigest[:])
	for _, wrongKey := range []string{
		zefs.KeyAddressGroupDataset.Key("other-group", ownDigest),
		zefs.KeyAddressGroupDataset.Key(d.Group(), testZeroDigest),
		"meta/address-group/data/drop-list",
	} {
		if _, err := DecodeDataset(wrongKey, value); !errors.Is(err, ErrDatasetIdentity) {
			t.Fatalf("wrong key %q: error = %v, want ErrDatasetIdentity", wrongKey, err)
		}
	}

	// Crafted blob with valid SHA-256 but unknown rawFamilies bit -> ErrDatasetMalformed.
	badBitmap := slices.Clone(value)
	badBitmap[1] = 0x80
	reSealDataset(badBitmap)
	badBitmapDigest := DatasetDigest(badBitmap)
	badBitmapKey := zefs.KeyAddressGroupDataset.Key(d.Group(), hex.EncodeToString(badBitmapDigest[:]))
	if _, err := DecodeDataset(badBitmapKey, badBitmap); !errors.Is(err, ErrDatasetMalformed) {
		t.Fatalf("unknown bitmap bit: error = %v, want ErrDatasetMalformed", err)
	}

	// Crafted blob with valid SHA-256 but rawFamilies bit disagreeing with prefixes -> ErrDatasetMalformed.
	mismatchBitmap := slices.Clone(value)
	mismatchBitmap[1] = FamilyBitIPv4
	reSealDataset(mismatchBitmap)
	mismatchDigest := DatasetDigest(mismatchBitmap)
	mismatchKey := zefs.KeyAddressGroupDataset.Key(d.Group(), hex.EncodeToString(mismatchDigest[:]))
	if _, err := DecodeDataset(mismatchKey, mismatchBitmap); !errors.Is(err, ErrDatasetMalformed) {
		t.Fatalf("bitmap mismatch: error = %v, want ErrDatasetMalformed", err)
	}

	// Crafted blob with valid SHA-256 and trailing garbage byte -> ErrDatasetMalformed.
	body := append(slices.Clone(value[:len(value)-datasetDigestLen]), 0x42)
	sum := sha256.Sum256(body)
	trailing := append(slices.Clone(body), sum[:]...)
	trailingKey := zefs.KeyAddressGroupDataset.Key(d.Group(), hex.EncodeToString(sum[:]))
	if _, err := DecodeDataset(trailingKey, trailing); !errors.Is(err, ErrDatasetMalformed) {
		t.Fatalf("trailing byte: error = %v, want ErrDatasetMalformed", err)
	}

	// NewDataset rejects explicit bad RawFamilies and host bits.
	badIn := sampleDatasetInput()
	badIn.RawFamilies = 0x04
	if _, err := NewDataset(badIn); !errors.Is(err, ErrDatasetMalformed) {
		t.Fatalf("bad RawFamilies: error = %v, want ErrDatasetMalformed", err)
	}
	hostBitsIn := sampleDatasetInput()
	hostBitsIn.IPv4 = []netip.Prefix{netip.MustParsePrefix("192.0.2.5/24")}
	if _, err := NewDataset(hostBitsIn); !errors.Is(err, ErrDatasetMalformed) {
		t.Fatalf("host bits in NewDataset: error = %v, want ErrDatasetMalformed", err)
	}
}

func reSealDataset(buf []byte) {
	body := buf[:len(buf)-datasetDigestLen]
	sum := sha256.Sum256(body)
	copy(buf[len(body):], sum[:])
}
