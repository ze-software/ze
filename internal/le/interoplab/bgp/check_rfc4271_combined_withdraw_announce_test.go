// Design: docs/architecture/testing/interop.md -- unit discrimination tests for bgp-rfc4271-combined-withdraw-announce-frr.
// Related: check_rfc4271_combined_withdraw_announce.go -- checker and wire oracle under test.
package bgp

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

type combinedWithdrawAnnounceTestLab struct {
	recordingLab
	injectorAddr  string
	speaker2Addr  string
	released      bool
	seedMissing   bool
	staleAfterRel bool
	capture       string
}

func (lab *combinedWithdrawAnnounceTestLab) Query(_ context.Context, peer string, command []string, _ []interoplab.EnvironmentVariable) (string, error) {
	query := strings.Join(command, " ")
	if strings.Contains(query, "send bgp ") {
		lab.released = true
		return `{"status":"ok"}`, nil
	}
	if peer == peerSpeaker2 && strings.Contains(query, "jsonl") {
		return lab.capture, nil
	}
	if peer == "ze" && slices.Equal(command, zeCommand("show bgp")) {
		return fmt.Sprintf(`{"peers":[{"address":%q,"state":"established","peer-state":"established"},{"address":%q,"state":"established","peer-state":"established"}]}`,
			lab.injectorAddr, lab.speaker2Addr), nil
	}
	if strings.Contains(query, "show bgp neighbor") {
		return fmt.Sprintf("BGP neighbor is %s\nBGP state = Established\n", lab.speaker2Addr), nil
	}
	if strings.Contains(query, partialBitShowIPRouteJSON) {
		entries := map[string]any{
			combinedReplayPrefix: []any{map[string]any{
				"prefix": combinedReplayPrefix, "protocol": partialBitBGPProtocol,
				"selected": true, "destSelected": true, "installed": true,
				"nexthops": []any{map[string]any{"ip": lab.injectorAddr, "active": true, "fib": true}},
			}},
		}
		if !lab.seedMissing {
			entries[combinedSubjectPrefix] = []any{map[string]any{
				"prefix": combinedSubjectPrefix, "protocol": partialBitBGPProtocol,
				"selected": true, "destSelected": true, "installed": true,
				"nexthops": []any{map[string]any{"ip": lab.injectorAddr, "active": true, "fib": true}},
			}}
		}
		if lab.released {
			entries[combinedFencePrefix] = []any{map[string]any{
				"prefix": combinedFencePrefix, "protocol": partialBitBGPProtocol,
				"selected": true, "destSelected": true, "installed": true,
				"nexthops": []any{map[string]any{"ip": lab.injectorAddr, "active": true, "fib": true}},
			}}
		}
		raw, err := json.Marshal(entries)
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	if strings.Contains(query, combinedReplayPrefix) {
		return partialBitFRRRouteJSON(combinedReplayPrefix, combinedRSASPath, lab.speaker2Addr, lab.injectorAddr, ""), nil
	}
	if strings.Contains(query, combinedFencePrefix) {
		if !lab.released {
			return `{}`, nil
		}
		return partialBitFRRRouteJSON(combinedFencePrefix, combinedRSASPath, lab.speaker2Addr, lab.injectorAddr, ""), nil
	}
	if strings.Contains(query, combinedSubjectPrefix) {
		if lab.seedMissing {
			return `{}`, nil
		}
		comm := combinedInitCommunity
		if lab.released && !lab.staleAfterRel {
			comm = combinedNextCommunity
		}
		return partialBitFRRRouteJSON(combinedSubjectPrefix, combinedRSASPath, lab.speaker2Addr, lab.injectorAddr, comm), nil
	}
	return "", fmt.Errorf("unexpected combined query: %s %s", peer, query)
}

func buildCombinedCapture(t *testing.T, zeAddr, injectorAddr netip.Addr, emitSpuriousWithdraw, emitUnsplitMixed bool) string {
	t.Helper()
	open, err := speakerOpen(65001, 90, net.ParseIP(zeAddr.String()), []bgpFamily{{1, 1}}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	const baseAttrPrefixHex = "4001010040020602010000fdec400304"
	hopHex := hex.EncodeToString(injectorAddr.AsSlice())
	baseAttrs, err := hex.DecodeString(baseAttrPrefixHex + hopHex)
	if err != nil {
		t.Fatal(err)
	}
	initAttrs, err := hex.DecodeString(baseAttrPrefixHex + hopHex + "c00804fdec0064")
	if err != nil {
		t.Fatal(err)
	}
	nextAttrs, err := hex.DecodeString(baseAttrPrefixHex + hopHex + "c00804fdec00c8")
	if err != nil {
		t.Fatal(err)
	}
	var capture strings.Builder
	encoder := json.NewEncoder(&capture)
	write := func(frame []byte) {
		row := extendedRelayFrame{Original: hex.EncodeToString(frame)}
		if frame[18] == bgpOpen {
			row.Delivered = row.Original
		}
		if err := encoder.Encode(row); err != nil {
			t.Fatal(err)
		}
	}
	write(open)
	write(speakerKeepalive())
	write(speakerMessage(bgpUpdate, buildSpeakerUpdate(baseAttrs, []byte{24, 10, 0, 0})))
	write(speakerMessage(bgpUpdate, buildSpeakerUpdate(initAttrs, []byte{24, 203, 0, 113})))
	if emitSpuriousWithdraw {
		write(speakerMessage(bgpUpdate, []byte{0, 4, 24, 203, 0, 113, 0, 0}))
	}
	if emitUnsplitMixed {
		mixed := append([]byte{0, 4, 24, 203, 0, 113, 0, byte(len(nextAttrs))}, nextAttrs...)
		mixed = append(mixed, 24, 203, 0, 113)
		write(speakerMessage(bgpUpdate, mixed))
	} else {
		write(speakerMessage(bgpUpdate, buildSpeakerUpdate(nextAttrs, []byte{24, 203, 0, 113})))
	}
	write(speakerMessage(bgpUpdate, buildSpeakerUpdate(baseAttrs, []byte{24, 198, 51, 101})))
	return capture.String()
}

// VALIDATES: checkRFC4271CombinedWithdrawAnnounceFRR passes on announce-only relay (zero withdrawal frames) and rejects spurious withdrawal flap, unsplit mixed UPDATE, missing pre-release seed, or stale post-release community.
// PREVENTS: regression to withdraw-then-announce flapping on combined same-prefix UPDATEs (RFC 4271 Section 4.3, RFC 7606 Section 5.1).
func TestRFC4271CombinedWithdrawAnnounceCheckerDiscrimination(t *testing.T) {
	const (
		defaultLabSubnet    = "172.30.0.0/24"
		renumberedLabSubnet = "172.30.44.0/24"
	)
	cases := []struct {
		name                 string
		subnet               string
		seedMissing          bool
		staleAfterRel        bool
		emitSpuriousWithdraw bool
		emitUnsplitMixed     bool
		wantErr              bool
	}{
		{
			name:   "announce-only default network",
			subnet: defaultLabSubnet,
		},
		{
			name:   "announce-only renumbered network",
			subnet: renumberedLabSubnet,
		},
		{
			name:                 "spurious withdrawal emitted ahead of announcement",
			subnet:               defaultLabSubnet,
			emitSpuriousWithdraw: true,
			wantErr:              true,
		},
		{
			name:             "unsplit mixed withdraw+announce forwarded",
			subnet:           defaultLabSubnet,
			emitUnsplitMixed: true,
			wantErr:          true,
		},
		{
			name:        "seed never installed before release",
			subnet:      defaultLabSubnet,
			seedMissing: true,
			wantErr:     true,
		},
		{
			name:          "FRR retains stale 65001:100 after release",
			subnet:        defaultLabSubnet,
			staleAfterRel: true,
			wantErr:       true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			network := interoplab.Network{IPv4: netip.MustParsePrefix(tc.subnet)}
			zeAddr := netip.MustParseAddr(networkHostAddress(network, zeHostNumber))
			injectorAddr := netip.MustParseAddr(networkHostAddress(network, partialBitHostInjector))
			lab := &combinedWithdrawAnnounceTestLab{
				injectorAddr:  injectorAddr.String(),
				speaker2Addr:  networkHostAddress(network, partialBitHostSpeaker2),
				seedMissing:   tc.seedMissing,
				staleAfterRel: tc.staleAfterRel,
				capture:       buildCombinedCapture(t, zeAddr, injectorAddr, tc.emitSpuriousWithdraw, tc.emitUnsplitMixed),
			}
			ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer cancel()
			err := checkRFC4271CombinedWithdrawAnnounceFRR(ctx, &interoplab.CheckContext{Lab: lab, Network: network})
			if tc.wantErr && err == nil {
				t.Fatal("checker accepted invalid combined withdraw+announce state")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("checker rejected valid combined withdraw+announce state: %v", err)
			}
			if !tc.wantErr && !lab.released {
				t.Fatal("checker never released Phase 2 after observing seed installation")
			}
		})
	}
}

// VALIDATES: test/interop/scenarios/bgp-rfc4271-combined-withdraw-announce-frr/inject.msg carries well-formed BGP UPDATE frames and seq=5 withdraws and announces the exact same 203.0.113.0/24 prefix in one UPDATE.
// PREVENTS: hex framing errors or non-overlapping prefixes in the raw injector fixture.
func TestRFC4271CombinedWithdrawAnnounceFixtureFrames(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", filepath.FromSlash(scenarioDirectory), rfc4271CombinedWithdrawAnnounceScenario, "inject.msg")
	data, err := os.ReadFile(path) //nolint:gosec // tracked interop scenario fixture
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	sawCombined := false
	for line := range strings.SplitSeq(string(data), "\n") {
		_, encoded, ok := strings.Cut(strings.TrimSpace(line), ":hex=")
		if !ok {
			continue
		}
		frame, decodeErr := hex.DecodeString(encoded)
		if decodeErr != nil {
			t.Fatalf("decode hex %q: %v", encoded, decodeErr)
		}
		if _, hdrErr := validateSpeakerMessageHeader(frame[:19]); hdrErr != nil {
			t.Fatalf("invalid BGP header in %q: %v", encoded, hdrErr)
		}
		update, updErr := parsedEmptyMPUpdate(frame[19:])
		if updErr != nil {
			t.Fatalf("invalid UPDATE body in %q: %v", encoded, updErr)
		}
		if len(update.withdrawn) != 0 && len(update.nlri) != 0 {
			want := []byte{24, 203, 0, 113}
			if !bytes.Equal(update.withdrawn, want) {
				t.Fatalf("combined UPDATE withdrawn=%x, want %x", update.withdrawn, want)
			}
			if !bytes.Equal(update.nlri, want) {
				t.Fatalf("combined UPDATE nlri=%x, want %x", update.nlri, want)
			}
			sawCombined = true
		}
	}
	if !sawCombined {
		t.Fatal("fixture lacks a combined withdraw+announce UPDATE for 203.0.113.0/24")
	}
}
