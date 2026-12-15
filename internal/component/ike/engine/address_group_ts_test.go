// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- traffic selector bounds and address-group closure
// Related: ts_narrow.go -- selectorsToWire and answerPairsMax
// Related: config.go -- validateTransportOnePair and validateSelectorCombinations
// Related: auth.go -- buildEncryptedMessageEx and writeProtectedInnerPayloads
// Related: rekey.go -- proposeChildTSPayloadsChecked and initiateChildRekey

package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// testPrefixRange builds count distinct IPv4 /24 CIDRs starting at 10.<base>.0.0/24.
func testPrefixRange(base, count int) []string {
	out := make([]string, count)
	var tb textbuf.Buffer
	for i := range count {
		hi := i / 256
		lo := i % 256
		tb.Reset()
		out[i] = tb.Str("10.").Int(int64(base + hi)).Byte('.').Int(int64(lo)).Str(".0/24").String()
	}
	return out
}

// marshalTestSection wraps a JSON object as one delivered config section.
func marshalTestSection(t *testing.T, root string, payload map[string]any) sdk.ConfigSection {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal %s section: %v", root, err)
	}
	return sdk.ConfigSection{Root: root, Data: string(raw)}
}

// testPSKPeerSection builds a minimal valid site-to-site peer JSON map with the
// given mode and traffic-selector entries.
func testPSKPeerSection(mode string, selectors map[string]any) map[string]any {
	peer := map[string]any{
		"local-address":  "198.51.100.1",
		"remote-address": "198.51.100.2",
		"authentication": map[string]any{
			"mode":              "pre-shared-secret",
			"pre-shared-secret": "s3cret-test-key",
		},
		"traffic-selector": selectors,
	}
	if len(selectors) > 1 {
		peer[configorder.OrderKey("traffic-selector")] = slices.Sorted(maps.Keys(selectors))
	}
	if mode != "" {
		peer["mode"] = mode
	}
	return map[string]any{
		"vpn": map[string]any{
			"ipsec": map[string]any{
				"site-to-site": map[string]any{
					"peer": map[string]any{
						"branch": peer,
					},
				},
			},
		},
	}
}

// TestCrossFamilyCombinationNotMissing verifies that disjoint IPv4 and IPv6 traffic
// selectors on one peer do not trigger false missing-combination refusals, and that
// narrowing honors the 64-pair peer ceiling.
//
// VALIDATES: a peer with separate IPv4 and IPv6 entries, and a peer referencing
// mixed-family address groups, pass validateSelectorCombinations and
// validateIPsecSections; answerPairsMax equals ipsec.MaxPeerTrafficSelectorPairs (64).
// PREVENTS: closure validation pairing IPv4 local prefixes with IPv6 remote prefixes
// and falsely rejecting dual-stack peers, or narrowSelectors exceeding the 64-pair cap.
func TestCrossFamilyCombinationNotMissing(t *testing.T) {
	policySec := marshalTestSection(t, policy.RootName, map[string]any{
		"policy": map[string]any{
			"address-group": map[string]any{
				"dual-local": map[string]any{
					"cidr": []string{"10.10.0.0/24", "2001:db8:10::/48"},
				},
				"dual-remote": map[string]any{
					"cidr": []string{"10.20.0.0/24", "2001:db8:20::/48"},
				},
			},
		},
	})

	// Two separate entries of disjoint families on one peer.
	separateVPN := marshalTestSection(t, configRootVPN, testPSKPeerSection("tunnel", map[string]any{
		"1": map[string]any{
			"local":  map[string]any{"prefix": "10.1.0.0/24"},
			"remote": map[string]any{"prefix": "10.2.0.0/24"},
		},
		"2": map[string]any{
			"local":  map[string]any{"prefix": "2001:db8:1::/48"},
			"remote": map[string]any{"prefix": "2001:db8:2::/48"},
		},
	}))
	if err := validateIPsecSections([]sdk.ConfigSection{separateVPN, policySec}); err != nil {
		t.Fatalf("separate IPv4 and IPv6 traffic selectors were refused: %v", err)
	}

	// Single entry referencing mixed-family groups expands only same-family pairs.
	mixedVPN := marshalTestSection(t, configRootVPN, testPSKPeerSection("tunnel", map[string]any{
		"1": map[string]any{
			"local":  map[string]any{"prefix": "@dual-local"},
			"remote": map[string]any{"prefix": "@dual-remote"},
		},
	}))
	if err := validateIPsecSections([]sdk.ConfigSection{mixedVPN, policySec}); err != nil {
		t.Fatalf("mixed-family address-group traffic selectors were refused: %v", err)
	}
	cfg, err := parseVPNSections([]sdk.ConfigSection{mixedVPN, policySec})
	if err != nil {
		t.Fatalf("parse mixed-family peer: %v", err)
	}
	if got := len(cfg.Peers["branch"].TrafficSelectors); got != 2 {
		t.Fatalf("mixed-family group expansion produced %d pairs, want 2 (1 v4 + 1 v6)", got)
	}

	// Verify answerPairsMax matches ipsec.MaxPeerTrafficSelectorPairs (64) on both
	// the responder cap (closedSubset) and the initiator cap (answerPairs).
	if answerPairsMax != ipsec.MaxPeerTrafficSelectorPairs {
		t.Fatalf("answerPairsMax = %d, want ipsec.MaxPeerTrafficSelectorPairs (%d)",
			answerPairsMax, ipsec.MaxPeerTrafficSelectorPairs)
	}
	var proposedI, proposedR []tsSelector
	for _, cidr := range testPrefixRange(1, 9) {
		proposedI = append(proposedI, sel(t, cidr))
	}
	for _, cidr := range testPrefixRange(2, 9) {
		proposedR = append(proposedR, sel(t, cidr))
	}
	widePolicy := []tsPair{{I: sel(t, "10.0.0.0/8"), R: sel(t, "10.0.0.0/8")}}
	narrowed, ok := narrowSelectors(proposedI, proposedR, widePolicy, nil)
	if !ok {
		t.Fatal("narrowSelectors refused a valid 9x9 proposal")
	}
	capped9x9 := closedSubset(narrowed, answerPairsMax)
	if len(capped9x9) == 0 || len(capped9x9) > ipsec.MaxPeerTrafficSelectorPairs {
		t.Fatalf("closedSubset(9x9, answerPairsMax) = %d pairs, want 1..%d",
			len(capped9x9), ipsec.MaxPeerTrafficSelectorPairs)
	}
	narrowed8x8, ok := narrowSelectors(proposedI[:8], proposedR[:8], widePolicy, nil)
	if !ok {
		t.Fatal("narrowSelectors refused a valid 8x8 proposal")
	}
	if got := closedSubset(narrowed8x8, answerPairsMax); len(got) != ipsec.MaxPeerTrafficSelectorPairs {
		t.Fatalf("closedSubset(8x8, answerPairsMax) = %d pairs, want %d", len(got), ipsec.MaxPeerTrafficSelectorPairs)
	}
	if pairs64, err := answerPairs(proposedI[:8], proposedR[:8]); err != nil || len(pairs64) != ipsec.MaxPeerTrafficSelectorPairs {
		t.Fatalf("answerPairs(8x8) = (%d pairs, %v), want (%d, nil)", len(pairs64), err, ipsec.MaxPeerTrafficSelectorPairs)
	}
	if _, err := answerPairs(proposedI, proposedR); !errors.Is(err, errTSUnusable) {
		t.Fatalf("answerPairs(9x9) err = %v, want errTSUnusable", err)
	}
}

// TestTransportModeGroupRefused verifies AC-12 for transport-mode peers referencing
// address groups.
//
// VALIDATES: a transport-mode peer referencing a group with 2 hosts on a single
// written traffic-selector entry is refused with ipsec.ErrTrafficSelectorPolicy
// naming both the peer and the group; a 1-host group passes; a tunnel-mode peer
// with the same 2-host group passes.
// PREVENTS: a transport-mode peer accepting a multi-host group at config verify and
// failing only at negotiation time.
func TestTransportModeGroupRefused(t *testing.T) {
	policySec := marshalTestSection(t, policy.RootName, map[string]any{
		"policy": map[string]any{
			"address-group": map[string]any{
				"two-hosts": map[string]any{
					"cidr": []string{"10.1.0.1/32", "10.1.0.2/32"},
				},
				"one-host": map[string]any{
					"cidr": []string{"10.1.0.1/32"},
				},
			},
		},
	})

	refusedVPN := marshalTestSection(t, configRootVPN, testPSKPeerSection("transport", map[string]any{
		"1": map[string]any{
			"local":  map[string]any{"prefix": "@two-hosts"},
			"remote": map[string]any{"prefix": "10.2.0.1/32"},
		},
	}))
	err := validateIPsecSections([]sdk.ConfigSection{refusedVPN, policySec})
	if !errors.Is(err, ipsec.ErrTrafficSelectorPolicy) {
		t.Fatalf("transport peer with 2-host group: err = %v, want ipsec.ErrTrafficSelectorPolicy", err)
	}
	for _, want := range []string{"branch", "@two-hosts"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("transport refusal %q does not name %q", err, want)
		}
	}

	oneHostVPN := marshalTestSection(t, configRootVPN, testPSKPeerSection("transport", map[string]any{
		"1": map[string]any{
			"local":  map[string]any{"prefix": "@one-host"},
			"remote": map[string]any{"prefix": "10.2.0.1/32"},
		},
	}))
	if err := validateIPsecSections([]sdk.ConfigSection{oneHostVPN, policySec}); err != nil {
		t.Fatalf("transport peer with 1-host group was refused: %v", err)
	}

	tunnelVPN := marshalTestSection(t, configRootVPN, testPSKPeerSection("tunnel", map[string]any{
		"1": map[string]any{
			"local":  map[string]any{"prefix": "@two-hosts"},
			"remote": map[string]any{"prefix": "10.2.0.1/32"},
		},
	}))
	if err := validateIPsecSections([]sdk.ConfigSection{tunnelVPN, policySec}); err != nil {
		t.Fatalf("tunnel peer with 2-host group was refused: %v", err)
	}
}

// TestConfiguredSelectorClosure verifies AC-16: same-family combination closure and
// the 64-pair peer ceiling after deduplication.
//
// VALIDATES: an incomplete same-family cross product below 64 pairs is refused with
// ipsec.ErrTrafficSelectorPolicy naming the missing combination; a complete 8x8 = 64
// pair cross product (including duplicates that deduplicate to 64) passes; 65 pairs
// are refused with ipsec.ErrTrafficSelectorPolicy.
// PREVENTS: an initiator proposing wire TSi/TSr payloads whose Cartesian product
// advertises combinations the operator never configured, or accepting more than 64
// effective pairs on one peer.
func TestConfiguredSelectorClosure(t *testing.T) {
	eightLocal := testPrefixRange(1, 8)
	eightRemote := testPrefixRange(2, 8)
	nineRemote := testPrefixRange(2, 9)

	policySec := marshalTestSection(t, policy.RootName, map[string]any{
		"policy": map[string]any{
			"address-group": map[string]any{
				"g2-local":  map[string]any{"cidr": eightLocal[:2]},
				"g2-remote": map[string]any{"cidr": eightRemote[:2]},
				"g8-local":  map[string]any{"cidr": eightLocal},
				"g8-remote": map[string]any{"cidr": eightRemote},
				"g9-remote": map[string]any{"cidr": nineRemote},
			},
		},
	})

	// Incomplete cross product (below 64): entry 1 has {10.1.0, 10.1.1} x {10.2.0, 10.2.1},
	// entry 2 adds 10.1.9.0/24 <-> 10.2.9.0/24 without the cross terms.
	incompleteVPN := marshalTestSection(t, configRootVPN, testPSKPeerSection("tunnel", map[string]any{
		"1": map[string]any{
			"local":  map[string]any{"prefix": "@g2-local"},
			"remote": map[string]any{"prefix": "@g2-remote"},
		},
		"2": map[string]any{
			"local":  map[string]any{"prefix": "10.1.9.0/24"},
			"remote": map[string]any{"prefix": "10.2.9.0/24"},
		},
	}))
	err := validateIPsecSections([]sdk.ConfigSection{incompleteVPN, policySec})
	if !errors.Is(err, ipsec.ErrTrafficSelectorPolicy) {
		t.Fatalf("incomplete cross product: err = %v, want ipsec.ErrTrafficSelectorPolicy", err)
	}
	if !strings.Contains(err.Error(), "10.1.0.0/24") {
		t.Errorf("closure error %q does not identify a missing combination", err)
	}

	// Complete 8x8 = 64 pairs plus a second entry duplicating pair (0,0) deduplicates to 64.
	complete64VPN := marshalTestSection(t, configRootVPN, testPSKPeerSection("tunnel", map[string]any{
		"1": map[string]any{
			"local":  map[string]any{"prefix": "@g8-local"},
			"remote": map[string]any{"prefix": "@g8-remote"},
		},
		"2": map[string]any{
			"local":  map[string]any{"prefix": eightLocal[0]},
			"remote": map[string]any{"prefix": eightRemote[0]},
		},
	}))
	if err := validateIPsecSections([]sdk.ConfigSection{complete64VPN, policySec}); err != nil {
		t.Fatalf("complete 64-pair cross product was refused: %v", err)
	}
	cfg64, err := parseVPNSections([]sdk.ConfigSection{complete64VPN, policySec})
	if err != nil {
		t.Fatalf("parse 64-pair peer: %v", err)
	}
	if got := len(cfg64.Peers["branch"].TrafficSelectors); got != ipsec.MaxPeerTrafficSelectorPairs {
		t.Fatalf("deduplicated 8x8 peer has %d pairs, want %d", got, ipsec.MaxPeerTrafficSelectorPairs)
	}

	// 8x9 = 72 pairs exceeds the 64-pair peer cap.
	overCapVPN := marshalTestSection(t, configRootVPN, testPSKPeerSection("tunnel", map[string]any{
		"1": map[string]any{
			"local":  map[string]any{"prefix": "@g8-local"},
			"remote": map[string]any{"prefix": "@g9-remote"},
		},
	}))
	err = validateIPsecSections([]sdk.ConfigSection{overCapVPN, policySec})
	if !errors.Is(err, ipsec.ErrTrafficSelectorPolicy) {
		t.Fatalf("72-pair peer: err = %v, want ipsec.ErrTrafficSelectorPolicy", err)
	}
}

// TestProtectedTSCapacity exercises every wire and buffer bound on Traffic Selector
// payloads in selectorsToWire, writeProtectedInnerPayloads, buildEncryptedMessageEx,
// and every Child SA proposal and rekey caller.
//
// VALIDATES:
//  1. selectorsToWire refuses 0 and 256 selectors and accepts 1 and 255 selectors.
//  2. writeProtectedInnerPayloads fails at capacity N-1 without writing any byte into
//     the destination buffer or adjacent canary bytes, and succeeds cleanly at N and N+1.
//  3. buildEncryptedMessageEx refuses TS payloads with 0 or 256 selectors before sealing
//     and succeeds with 255 selectors.
//  4. proposeChildTSPayloadsChecked, buildChildSAPayloads, buildAuthRequest,
//     initiateChildCreate, and initiateChildRekey propagate TS encoding errors and never
//     fall through to an absent-policy wildcard selector.
//
// PREVENTS: silent uint8 wraparound on >255 selectors, buffer overrun or partial
// mutation on undersized SK buffers, or an oversized peer policy silently degrading to
// 0.0.0.0/0 wildcard negotiation on initial auth or rekey.
func TestProtectedTSCapacity(t *testing.T) {
	t.Run("selectorsToWire bounds", func(t *testing.T) {
		if got := selectorsToWire(nil, wire.PayloadTypeTSi); got != nil {
			t.Fatalf("selectorsToWire(0) = %+v, want nil", got)
		}
		one := []tsSelector{sel(t, "10.1.0.0/24")}
		if got := selectorsToWire(one, wire.PayloadTypeTSi); got == nil || len(got.TrafficSelectors) != 1 {
			t.Fatalf("selectorsToWire(1) = %+v, want 1 selector", got)
		}
		maxSels := make([]tsSelector, wire.MaxTrafficSelectors)
		for i, cidr := range testPrefixRange(1, wire.MaxTrafficSelectors) {
			maxSels[i] = sel(t, cidr)
		}
		if got := selectorsToWire(maxSels, wire.PayloadTypeTSi); got == nil || len(got.TrafficSelectors) != wire.MaxTrafficSelectors {
			t.Fatalf("selectorsToWire(255) failed or truncated: %+v", got)
		}
		overSels := make([]tsSelector, 0, wire.MaxTrafficSelectors+1)
		overSels = append(overSels, maxSels...)
		overSels = append(overSels, sel(t, "10.99.0.0/24"))
		if got := selectorsToWire(overSels, wire.PayloadTypeTSi); got != nil {
			t.Fatalf("selectorsToWire(256) = %+v, want nil", got)
		}
	})

	t.Run("writeProtectedInnerPayloads N-1 N N+1 with sentinels", func(t *testing.T) {
		tsPayloads := []wire.PayloadEntry{
			{Payload: selectorsToWire([]tsSelector{sel(t, "10.1.0.0/24"), sel(t, "10.1.1.0/24")}, wire.PayloadTypeTSi)},
			{Payload: selectorsToWire([]tsSelector{sel(t, "10.2.0.0/24")}, wire.PayloadTypeTSr)},
		}
		wantLen, err := wire.ValidatePayloadChain(tsPayloads)
		if err != nil {
			t.Fatalf("ValidatePayloadChain: %v", err)
		}

		const guardBytes = 8
		const canary = 0xA5
		const fill = 0x5A

		// N-1 must fail and mutate zero bytes of target or surrounding canaries.
		shortBacking := bytes.Repeat([]byte{canary}, guardBytes+(wantLen-1)+guardBytes)
		for i := guardBytes; i < guardBytes+wantLen-1; i++ {
			shortBacking[i] = fill
		}
		shortBefore := append([]byte(nil), shortBacking...)
		shortSlice := shortBacking[guardBytes : guardBytes+wantLen-1 : guardBytes+wantLen-1]
		if _, err := writeProtectedInnerPayloads(shortSlice, 0, tsPayloads); err == nil {
			t.Fatalf("writeProtectedInnerPayloads succeeded with capacity N-1 (%d)", wantLen-1)
		}
		if !bytes.Equal(shortBacking, shortBefore) {
			t.Fatal("writeProtectedInnerPayloads mutated buffer or canary bytes on N-1 failure")
		}

		// Exact N and N+1 must succeed and leave sentinels untouched.
		for _, extra := range []int{0, 1} {
			capLen := wantLen + extra
			backing := bytes.Repeat([]byte{canary}, guardBytes+capLen+guardBytes)
			slice := backing[guardBytes : guardBytes+capLen : guardBytes+capLen]
			written, err := writeProtectedInnerPayloads(slice, 0, tsPayloads)
			if err != nil {
				t.Fatalf("writeProtectedInnerPayloads(N+%d): %v", extra, err)
			}
			if written != wantLen {
				t.Fatalf("writeProtectedInnerPayloads(N+%d) wrote %d bytes, want %d", extra, written, wantLen)
			}
			for i := range guardBytes {
				if backing[i] != canary {
					t.Fatalf("leading canary corrupted at %d for N+%d", i, extra)
				}
				if backing[guardBytes+capLen+i] != canary {
					t.Fatalf("trailing canary corrupted at %d for N+%d", i, extra)
				}
			}
		}
	})

	t.Run("buildEncryptedMessageEx invalid and boundary TS counts", func(t *testing.T) {
		ini, _, _ := establishPSK(t)

		emptyTS := &wire.PayloadTS{TSPayloadType: wire.PayloadTypeTSi}
		if _, err := buildEncryptedMessageEx(ini, []wire.PayloadEntry{{Payload: emptyTS}}, 1, wire.ExchangeCreateChildSA, wire.FlagInitiator); err == nil {
			t.Fatal("buildEncryptedMessageEx accepted a TS payload with 0 selectors")
		}

		maxSels := make([]wire.TrafficSelector, wire.MaxTrafficSelectors)
		for i, cidr := range testPrefixRange(1, wire.MaxTrafficSelectors) {
			maxSels[i] = wireSel(t, cidr, 0, 65535, 0)
		}
		maxTS := &wire.PayloadTS{
			TSPayloadType:    wire.PayloadTypeTSi,
			TrafficSelectors: maxSels,
		}
		if _, err := buildEncryptedMessageEx(ini, []wire.PayloadEntry{{Payload: maxTS}}, 1, wire.ExchangeCreateChildSA, wire.FlagInitiator); err != nil {
			t.Fatalf("buildEncryptedMessageEx refused a valid 255-selector TS payload: %v", err)
		}

		overTS := &wire.PayloadTS{
			TSPayloadType:    wire.PayloadTypeTSi,
			TrafficSelectors: append(maxSels, wireSel(t, "10.99.0.0/24", 0, 65535, 0)),
		}
		if _, err := buildEncryptedMessageEx(ini, []wire.PayloadEntry{{Payload: overTS}}, 1, wire.ExchangeCreateChildSA, wire.FlagInitiator); err == nil {
			t.Fatal("buildEncryptedMessageEx accepted a TS payload with 256 selectors")
		}
	})

	t.Run("proposal and rekey callers propagate errors without wildcard fallback", func(t *testing.T) {
		ini, _, _ := establishPSK(t)
		group := pfsESPGroup(ipsec.PFSDisable)
		ini.ESPGroup = group
		dp := &mockDP{}
		child, err := createFirstChildSA(ini, group, "10.0.0.1", "10.0.0.2", 1, dp, slogutil.DiscardLogger())
		if err != nil {
			t.Fatalf("createFirstChildSA: %v", err)
		}

		// Build a synthetic peer policy carrying 256 distinct local prefixes so
		// selectorsToWire refuses it. None of the proposal or rekey callers may fall
		// back to 0.0.0.0/0 wildcards.
		overPolicy := make([]ipsec.TrafficSelectorPolicy, wire.MaxTrafficSelectors+1)
		for i, cidr := range testPrefixRange(1, wire.MaxTrafficSelectors+1) {
			overPolicy[i] = ipsec.TrafficSelectorPolicy{
				LocalPrefix:  mustNet(t, cidr),
				LocalPort:    ipsec.AnyPort(),
				RemotePrefix: mustNet(t, "10.99.0.0/24"),
				RemotePort:   ipsec.AnyPort(),
			}
		}
		ini.PeerCfg.TrafficSelectors = overPolicy

		if tsi, tsr, err := proposeChildTSPayloadsChecked(ini); err == nil || tsi != nil || tsr != nil {
			t.Fatalf("proposeChildTSPayloadsChecked(256) = (%v, %v, %v), want error and nil payloads", tsi, tsr, err)
		}
		if tsi, tsr := proposeChildTSPayloads(ini); tsi != nil || tsr != nil {
			t.Fatalf("proposeChildTSPayloads(256) fell back to non-nil payloads (%v, %v)", tsi, tsr)
		}
		if _, _, _, _, err := buildChildSAPayloads(ini, group, crypto.DHGroupID(0)); err == nil {
			t.Fatal("buildChildSAPayloads(256) succeeded instead of propagating TS error")
		}
		if _, err := buildAuthRequest(ini); err == nil {
			t.Fatal("buildAuthRequest(256) succeeded instead of propagating TS error")
		}
		if _, _, err := initiateChildCreate(ini, group, crypto.DHGroupID(0)); err == nil {
			t.Fatal("initiateChildCreate(256) succeeded instead of propagating TS error")
		}
		if _, _, err := initiateChildRekey(ini, child); err == nil {
			t.Fatal("initiateChildRekey(256) succeeded instead of propagating TS error")
		}
	})
}
