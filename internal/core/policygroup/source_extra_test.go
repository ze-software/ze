// Design: docs/architecture/config/yang-config-design.md -- Extra config-read registry and section-aware source identity

package policygroup

import (
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func snapshotExtraReadsAndSources(t *testing.T) {
	t.Helper()

	extraConfigReads.Lock()
	savedRoots := slices.Clone(extraConfigReads.roots)
	savedCallbacks := slices.Clone(extraConfigReads.callbacks)
	extraConfigReads.roots = nil
	extraConfigReads.callbacks = nil
	extraConfigReads.Unlock()

	sources.Lock()
	savedNodes := slices.Clone(sources.nodes)
	savedByNode := maps.Clone(sources.byNode)
	sources.Unlock()

	t.Cleanup(func() {
		extraConfigReads.Lock()
		extraConfigReads.roots = savedRoots
		extraConfigReads.callbacks = savedCallbacks
		extraConfigReads.Unlock()

		sources.Lock()
		sources.nodes = savedNodes
		sources.byNode = savedByNode
		sources.Unlock()
	})
}

// VALIDATES: RegisterExtraConfigRead, OnExtraConfigRead, and ExtraConfigReads
// work in either init order with deduplication and sorted copies, invoke
// callbacks outside the lock, and SourceIdentityFromNodeWithSections plus
// SourceIdentity.Key support mirror-only source changes and pointer round-trips.
// PREVENTS: init-order races between address-group owners and consumers, lock
// re-entrancy deadlocks, or stale source identities after mirror-only edits.
func TestPolicyGroupSourceIdentityExtraRoots(t *testing.T) {
	t.Run("register root before subscriber replays sorted deduplicated roots", func(t *testing.T) {
		snapshotExtraReadsAndSources(t)

		RegisterExtraConfigRead("")
		RegisterExtraConfigRead("zeta/source")
		RegisterExtraConfigRead("alpha/source")
		RegisterExtraConfigRead("alpha/source")

		gotRoots := ExtraConfigReads()
		wantRoots := []string{"alpha/source", "zeta/source"}
		if !slices.Equal(gotRoots, wantRoots) {
			t.Fatalf("ExtraConfigReads() = %v, want %v", gotRoots, wantRoots)
		}
		// Mutating returned slice must not affect registry state.
		gotRoots[0] = "mutated"
		if !slices.Equal(ExtraConfigReads(), wantRoots) {
			t.Fatalf("ExtraConfigReads() mutated through returned slice: %v", ExtraConfigReads())
		}

		var replayed []string
		OnExtraConfigRead(nil)
		OnExtraConfigRead(func(root string) {
			// Verify callback runs outside extraConfigReads lock.
			_ = ExtraConfigReads()
			replayed = append(replayed, root)
		})
		if !slices.Equal(replayed, wantRoots) {
			t.Fatalf("replayed roots = %v, want %v", replayed, wantRoots)
		}
	})

	t.Run("subscriber before register root receives live notifications without duplicates", func(t *testing.T) {
		snapshotExtraReadsAndSources(t)

		var notified []string
		OnExtraConfigRead(func(root string) {
			// Verify callback runs outside extraConfigReads lock.
			_ = ExtraConfigReads()
			notified = append(notified, root)
		})

		RegisterExtraConfigRead("")
		RegisterExtraConfigRead("beta/source")
		RegisterExtraConfigRead("beta/source")
		RegisterExtraConfigRead("alpha/source")

		wantNotified := []string{"beta/source", "alpha/source"}
		if !slices.Equal(notified, wantNotified) {
			t.Fatalf("notified roots = %v, want %v", notified, wantNotified)
		}
		wantSorted := []string{"alpha/source", "beta/source"}
		if !slices.Equal(ExtraConfigReads(), wantSorted) {
			t.Fatalf("ExtraConfigReads() = %v, want %v", ExtraConfigReads(), wantSorted)
		}
	})

	t.Run("SourceIdentity Key Equal CanonicalKey Valid and pointer round-trip", func(t *testing.T) {
		a := SourceIdentity{Kind: "region", Key: "NL,BE|mirror=a"}
		b := SourceIdentity{Kind: "region", Key: "NL,BE|mirror=a"}
		c := SourceIdentity{Kind: "region", Key: "NL,BE|mirror=b"}

		if !a.Valid() {
			t.Fatal("valid Key SourceIdentity reported invalid")
		}
		if !a.Equal(b) {
			t.Fatal("identical Key SourceIdentities did not compare equal")
		}
		if a.Equal(c) {
			t.Fatal("distinct Key SourceIdentities compared equal")
		}
		if got, want := a.CanonicalKey(), "region:NL,BE|mirror=a"; got != want {
			t.Fatalf("CanonicalKey() = %q, want %q", got, want)
		}

		invalidCases := []struct {
			name string
			id   SourceIdentity
		}{
			{"empty target", SourceIdentity{Kind: "region"}},
			{"empty kind", SourceIdentity{Key: "NL"}},
			{"url and key", SourceIdentity{Kind: "region", URL: "https://example.net/a", Key: "NL"}},
			{"dns and key", SourceIdentity{Kind: "region", DNSNames: []string{"a.example"}, Key: "NL"}},
			{"all three targets", SourceIdentity{Kind: "region", URL: "https://example.net/a", DNSNames: []string{"a.example"}, Key: "NL"}},
			{"oversize canonical key", SourceIdentity{Kind: "region", Key: strings.Repeat("x", datasetSourceKeyMax)}},
		}
		for _, tc := range invalidCases {
			if tc.id.Valid() {
				t.Errorf("%s: Valid() = true, want false", tc.name)
			}
		}

		ptr := Pointer{
			Group:      "home",
			Source:     a,
			Digest:     strings.Repeat("a", 64),
			Generation: 1,
		}
		encoded, err := EncodePointer(ptr)
		if err != nil {
			t.Fatalf("EncodePointer: %v", err)
		}
		decoded, err := DecodePointer(encoded)
		if err != nil {
			t.Fatalf("DecodePointer: %v", err)
		}
		if !decoded.Source.Equal(a) {
			t.Fatalf("decoded Source = %+v, want %+v", decoded.Source, a)
		}
	})

	t.Run("SourceIdentityFromNodeWithSections detects mirror-only extra section change", func(t *testing.T) {
		snapshotExtraReadsAndSources(t)

		const testNode = "test-section-source"
		const testRoot = "test/extra-root"

		err := RegisterSourceWithSectionsIdentity(
			testNode,
			func(_ string, _ map[string]any) ([]netip.Prefix, error) {
				return nil, nil
			},
			func(group map[string]any, extraSections map[string]map[string]any) (SourceIdentity, error) {
				tag, _ := group[testNode].(string)
				mirror := "default"
				if sec := extraSections[testRoot]; sec != nil {
					if m, ok := sec["mirror"].(string); ok && m != "" {
						mirror = m
					}
				}
				return SourceIdentity{Kind: testNode, Key: tag + "|" + mirror}, nil
			},
		)
		if err != nil {
			t.Fatalf("RegisterSourceWithSectionsIdentity: %v", err)
		}

		group := map[string]any{testNode: "eu-west"}

		idDefault, sourced, err := SourceIdentityFromNode("home", group)
		if err != nil {
			t.Fatalf("SourceIdentityFromNode: %v", err)
		}
		if !sourced {
			t.Fatal("SourceIdentityFromNode returned sourced=false, want true")
		}
		if idDefault.Key != "eu-west|default" {
			t.Fatalf("default Key = %q, want %q", idDefault.Key, "eu-west|default")
		}

		idMirrorA, sourced, err := SourceIdentityFromNodeWithSections("home", group, map[string]map[string]any{
			testRoot: {"mirror": "https://mirror-a.example.net"},
		})
		if err != nil {
			t.Fatalf("SourceIdentityFromNodeWithSections(mirror-a): %v", err)
		}
		if !sourced {
			t.Fatal("SourceIdentityFromNodeWithSections returned sourced=false, want true")
		}

		idMirrorB, sourced, err := SourceIdentityFromNodeWithSections("home", group, map[string]map[string]any{
			testRoot: {"mirror": "https://mirror-b.example.net"},
		})
		if err != nil {
			t.Fatalf("SourceIdentityFromNodeWithSections(mirror-b): %v", err)
		}
		if !sourced {
			t.Fatal("SourceIdentityFromNodeWithSections returned sourced=false, want true")
		}

		if idMirrorA.Equal(idDefault) {
			t.Fatal("mirror-a identity must differ from default identity")
		}
		if idMirrorA.Equal(idMirrorB) {
			t.Fatal("mirror-only change must produce a distinct SourceIdentity")
		}
		if idMirrorB.Key != "eu-west|https://mirror-b.example.net" {
			t.Fatalf("mirror-b Key = %q, want %q", idMirrorB.Key, "eu-west|https://mirror-b.example.net")
		}
	})
}
