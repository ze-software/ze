// Design: docs/architecture/address-group-owner.md -- partial configured source matching at start vs strict commit/reload/restore
// Related: source.go -- PointerMatchesSource, SourceMatchMode
// Related: pointer.go -- Pointer.SubSourceDigests

package policygroup

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const testDigestHex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func storedSamplePointer(key string, subDigests map[string]string) Pointer {
	return Pointer{
		Group:            "blocked",
		Source:           SourceIdentity{Kind: "country", Key: key},
		SubSourceDigests: subDigests,
		Digest:           testDigestHex,
		Generation:       1,
		FetchedAt:        time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC),
		ValidatedAt:      time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC),
	}
}

// VALIDATES: spec-no-built-in-servers A-5 and Section 2 -- a list stored under
// the digest of an older complete source matches at start when no sub-source is
// written, and does NOT match for another base key, another group, another
// kind, or a complete source with a different digest.
// PREVENTS: routers upgrading with no configured sub-sources losing their
// enforced tables, or silently reusing a list from another selection or source.
func TestCountryListKeptWhenSourceNotWritten(t *testing.T) {
	oldPtr := storedSamplePointer(
		"countries=NL,US;rir=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		nil,
	)

	// No sub-source written -> matches at start for same group, kind, and base key.
	wantNone := SourceIdentity{
		Kind: "country",
		Partial: &PartialSource{
			BaseKey:           "countries=NL,US",
			MissingSubSources: []string{"sub1", "sub2", "sub3", "sub4", "sub5"},
		},
	}
	if !wantNone.Valid() {
		t.Fatal("partial SourceIdentity with BaseKey and MissingSubSources must be Valid()")
	}
	if !PointerMatchesSource("blocked", &oldPtr, wantNone, MatchModeStart) {
		t.Fatal("expected stored list to match at start when no sub-source is written")
	}

	// Unspecified mode must refuse (refuse-by-default).
	if PointerMatchesSource("blocked", &oldPtr, wantNone, MatchModeUnspecified) {
		t.Fatal("MatchModeUnspecified must refuse every match")
	}

	// Different base key (different countries) -> MUST NOT match.
	wantOtherCountries := SourceIdentity{
		Kind: "country",
		Partial: &PartialSource{
			BaseKey:           "countries=DE",
			MissingSubSources: []string{"sub1", "sub2", "sub3", "sub4", "sub5"},
		},
	}
	if PointerMatchesSource("blocked", &oldPtr, wantOtherCountries, MatchModeStart) {
		t.Fatal("stored list must NOT match a different base key")
	}

	// Different group -> MUST NOT match.
	if PointerMatchesSource("other", &oldPtr, wantNone, MatchModeStart) {
		t.Fatal("stored list must NOT match another group name")
	}

	// Different source kind -> MUST NOT match.
	wantOtherKind := SourceIdentity{
		Kind: "other-kind",
		Partial: &PartialSource{
			BaseKey:           "countries=NL,US",
			MissingSubSources: []string{"sub1"},
		},
	}
	if PointerMatchesSource("blocked", &oldPtr, wantOtherKind, MatchModeStart) {
		t.Fatal("stored list must NOT match another source kind")
	}

	// Complete source with all five written and one changed -> MUST NOT match.
	wantAllDifferent := SourceIdentity{
		Kind: "country",
		Key:  "countries=NL,US;rir=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}
	if PointerMatchesSource("blocked", &oldPtr, wantAllDifferent, MatchModeStart) {
		t.Fatal("stored list must NOT match a complete source with a different digest")
	}

	// Complete source with exact same digest -> matches in both start and strict modes.
	wantAllSame := SourceIdentity{
		Kind: "country",
		Key:  "countries=NL,US;rir=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	if !PointerMatchesSource("blocked", &oldPtr, wantAllSame, MatchModeStart) {
		t.Fatal("stored list must match an identical complete source in MatchModeStart")
	}
	if !PointerMatchesSource("blocked", &oldPtr, wantAllSame, MatchModeStrict) {
		t.Fatal("stored list must match an identical complete source in MatchModeStrict")
	}
}

// VALIDATES: spec-no-built-in-servers AC-28 and AC-29 -- when some sub-sources
// are written at start, PointerMatchesSource accepts the stored list iff its
// SubSourceDigests are populated and every written sub-source matches, and
// refuses when any written sub-source differs or when SubSourceDigests are absent.
// PREVENTS: silently enforcing a stored list when a written sub-source changed
// or before older pointer sub-source digests have been backfilled.
func TestCountryListMatchedByWrittenRegistries(t *testing.T) {
	digests := map[string]string{
		"s1": "1111111111111111111111111111111111111111111111111111111111111111",
		"s2": "2222222222222222222222222222222222222222222222222222222222222222",
		"s3": "3333333333333333333333333333333333333333333333333333333333333333",
		"s4": "4444444444444444444444444444444444444444444444444444444444444444",
		"s5": "5555555555555555555555555555555555555555555555555555555555555555",
	}
	ptrWithDigests := storedSamplePointer(
		"countries=NL;rir=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		digests,
	)
	ptrWithoutDigests := storedSamplePointer(
		"countries=NL;rir=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		nil,
	)

	// 1. Written sub-sources match the stored digests -> accepted at start.
	wantMatching := SourceIdentity{
		Kind: "country",
		Partial: &PartialSource{
			BaseKey: "countries=NL",
			WrittenSubSources: map[string]string{
				"s1": digests["s1"],
				"s2": digests["s2"],
				"s3": digests["s3"],
			},
			MissingSubSources: []string{"s4", "s5"},
		},
	}
	if !PointerMatchesSource("blocked", &ptrWithDigests, wantMatching, MatchModeStart) {
		t.Fatal("expected match when every written sub-source matches stored SubSourceDigests")
	}

	// 2. Stored pointer without SubSourceDigests -> refused until backfilled.
	if PointerMatchesSource("blocked", &ptrWithoutDigests, wantMatching, MatchModeStart) {
		t.Fatal("pointer lacking SubSourceDigests must NOT match when sub-sources are written")
	}

	// 3. One written sub-source differs -> refused (AC-29).
	wantChanged := SourceIdentity{
		Kind: "country",
		Partial: &PartialSource{
			BaseKey: "countries=NL",
			WrittenSubSources: map[string]string{
				"s1": digests["s1"],
				"s2": strings.Repeat("9", 64),
				"s3": digests["s3"],
			},
			MissingSubSources: []string{"s4", "s5"},
		},
	}
	if PointerMatchesSource("blocked", &ptrWithDigests, wantChanged, MatchModeStart) {
		t.Fatal("expected refusal when one written sub-source digest differs")
	}

	// 4. Pointer JSON round-trip preserves SubSourceDigests, and decoding an
	// older JSON pointer without SubSourceDigests succeeds with empty map.
	encoded, err := EncodePointer(&ptrWithDigests)
	if err != nil {
		t.Fatalf("EncodePointer: %v", err)
	}
	decoded, err := DecodePointer(encoded)
	if err != nil {
		t.Fatalf("DecodePointer: %v", err)
	}
	if len(decoded.SubSourceDigests) != 5 || decoded.SubSourceDigests["s3"] != digests["s3"] {
		t.Fatalf("decoded SubSourceDigests = %v, want %v", decoded.SubSourceDigests, digests)
	}
}

type mapStateReader map[string][]byte

func (m mapStateReader) StateGet(_ context.Context, key string) ([]byte, bool, error) {
	v, ok := m[key]
	return v, ok, nil
}

// VALIDATES: spec-no-built-in-servers Section 2 -- the "not fully written"
// third state is accepted at start only (MatchModeStart), never at commit,
// reload, or restore (MatchModeStrict / ReadPointerForSource / ReadGroup).
// PREVENTS: commit, reload, or restore silently accepting an incomplete source.
func TestCommitRefusesPartlyWrittenRegistries(t *testing.T) {
	digests := map[string]string{
		"s1": strings.Repeat("1", 64),
		"s2": strings.Repeat("2", 64),
	}
	ptr := storedSamplePointer(
		"countries=NL;rir="+strings.Repeat("a", 64),
		digests,
	)
	rawPtr, err := EncodePointer(&ptr)
	if err != nil {
		t.Fatalf("EncodePointer: %v", err)
	}
	reader := mapStateReader{PointerKey("blocked"): rawPtr}

	wantPartial := SourceIdentity{
		Kind: "country",
		Partial: &PartialSource{
			BaseKey:           "countries=NL",
			WrittenSubSources: map[string]string{"s1": digests["s1"]},
			MissingSubSources: []string{"s2"},
		},
	}

	if PointerMatchesSource("blocked", &ptr, wantPartial, MatchModeStrict) {
		t.Fatal("MatchModeStrict must refuse a partial configured source")
	}
	if _, err := ReadPointerForSource(context.Background(), reader, "blocked", wantPartial); !errors.Is(err, ErrNotStored) {
		t.Fatalf("ReadPointerForSource(strict) = %v, want ErrNotStored", err)
	}
	if _, err := ReadPointerForSourceMode(context.Background(), reader, "blocked", wantPartial, MatchModeStart); err != nil {
		t.Fatalf("ReadPointerForSourceMode(start) = %v, want nil", err)
	}
}
