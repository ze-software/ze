// Design: docs/architecture/testing/interop.md -- unit discrimination tests for bgp-rfc4271-partial-bit-frr.
// Related: check_rfc4271_partial_bit.go -- checker and wire oracle under test.
package bgp

import (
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

type partialBitTestLab struct {
	recordingLab
	zeAddr         string
	speaker2Addr   string
	partialComm    string
	controlComm    string
	omitPartialFIB bool
	capture        string
	asPath         string
}

func (lab *partialBitTestLab) Query(_ context.Context, peer string, command []string, _ []interoplab.EnvironmentVariable) (string, error) {
	query := strings.Join(command, " ")
	if peer == peerSpeaker2 && strings.Contains(query, "jsonl") {
		return lab.capture, nil
	}
	if peer == "ze" && slices.Equal(command, zeCommand("show bgp")) {
		return fmt.Sprintf(`{"peers":[{"address":%q,"state":"established","peer-state":"established"},{"address":%q,"state":"established","peer-state":"established"}]}`,
			strings.Replace(lab.zeAddr, ".2", ".9", 1), lab.speaker2Addr), nil
	}
	if strings.Contains(query, "show bgp neighbor") {
		return fmt.Sprintf("BGP neighbor is %s\nBGP state = Established\n", lab.speaker2Addr), nil
	}
	if strings.Contains(query, partialBitShowIPRouteJSON) {
		entries := map[string]any{
			partialBitControlPrefix: []any{map[string]any{
				"prefix": partialBitControlPrefix, "protocol": partialBitBGPProtocol,
				"selected": true, "destSelected": true, "installed": true,
				"nexthops": []any{map[string]any{"ip": lab.zeAddr, "active": true, "fib": true}},
			}},
		}
		if !lab.omitPartialFIB {
			entries[partialBitRoutePrefix] = []any{map[string]any{
				"prefix": partialBitRoutePrefix, "protocol": partialBitBGPProtocol,
				"selected": true, "destSelected": true, "installed": true,
				"nexthops": []any{map[string]any{"ip": lab.zeAddr, "active": true, "fib": true}},
			}}
		}
		raw, err := json.Marshal(entries)
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	if strings.Contains(query, partialBitRoutePrefix) {
		return partialBitFRRRouteJSON(partialBitRoutePrefix, lab.asPath, lab.speaker2Addr, lab.zeAddr, lab.partialComm), nil
	}
	if strings.Contains(query, partialBitControlPrefix) {
		return partialBitFRRRouteJSON(partialBitControlPrefix, lab.asPath, lab.speaker2Addr, lab.zeAddr, lab.controlComm), nil
	}
	return "", fmt.Errorf("unexpected partial-bit query: %s %s", peer, query)
}

func partialBitFRRRouteJSON(prefix, asPath, peerID, nextHop, community string) string {
	commPart := ""
	if community != "" {
		commPart = fmt.Sprintf(`,"community":{"string":%q,"list":[%q]}`, community, community)
	}
	return fmt.Sprintf(`{"prefix":%q,"paths":[{"valid":true,"bestpath":{"overall":true},"aspath":{"string":%q},"peer":{"peerId":%q},"nexthops":[{"ip":%q,"accessible":true}]%s}]}`,
		prefix, asPath, peerID, nextHop, commPart)
}

func buildPartialBitCapture(t *testing.T, zeAddr netip.Addr, asPathHex string, nextHopAddr netip.Addr, partialFlags, controlFlags byte, reverseOrder bool) string {
	t.Helper()
	open, err := speakerOpen(65001, 90, net.ParseIP(zeAddr.String()), []bgpFamily{{1, 1}}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	hopHex := hex.EncodeToString(nextHopAddr.AsSlice())
	makeAttrs := func(flags byte, commHex string) []byte {
		raw, decodeErr := hex.DecodeString(fmt.Sprintf("40010100%s400304%s%02x0804%s", asPathHex, hopHex, flags, commHex))
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		return raw
	}
	partialFrame := speakerMessage(bgpUpdate, buildSpeakerUpdate(makeAttrs(partialFlags, "fde90064"), []byte{24, 203, 0, 113}))
	controlFrame := speakerMessage(bgpUpdate, buildSpeakerUpdate(makeAttrs(controlFlags, "fde900c8"), []byte{24, 198, 51, 100}))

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
	write(speakerMessage(bgpUpdate, []byte{0, 0, 0, 0}))
	if reverseOrder {
		write(controlFrame)
		write(partialFrame)
	} else {
		write(partialFrame)
		write(controlFrame)
	}
	return capture.String()
}

// VALIDATES: checkRFC4271PartialBitFRR passes on exact 0xE0/0xC0 wire flags with eBGP re-encoding (in either prefix order and on renumbered subnets) and rejects cleared Partial=0, forced Partial=1 on control, passthrough AS_PATH, unrewritten NEXT_HOP, or missing FRR community/installation.
// PREVENTS: silent regression of RFC 4271 Section 5 Partial bit preservation or zero-copy passthrough masking a re-encoding defect.
func TestRFC4271PartialBitCheckerDiscrimination(t *testing.T) {
	const (
		defaultLabSubnet     = "172.30.0.0/24"
		renumberedLabSubnet  = "172.30.44.0/24"
		ebgpASPathHex        = "40020a02020000fde90000fdec"
		passthroughASPathHex = "40020602010000fdec"
	)

	cases := []struct {
		name           string
		subnet         string
		asPathHex      string
		hopHost        uint8
		partialFlags   byte
		controlFlags   byte
		reverseOrder   bool
		partialComm    string
		omitPartialFIB bool
		wantErr        bool
	}{
		{
			name:         "valid default network",
			subnet:       defaultLabSubnet,
			asPathHex:    ebgpASPathHex,
			hopHost:      2,
			partialFlags: partialBitFlagsPartial,
			controlFlags: partialBitFlagsComplete,
			partialComm:  partialBitRouteCommunity,
		},
		{
			name:         "valid renumbered network reversed prefix order",
			subnet:       renumberedLabSubnet,
			asPathHex:    ebgpASPathHex,
			hopHost:      2,
			partialFlags: partialBitFlagsPartial,
			controlFlags: partialBitFlagsComplete,
			reverseOrder: true,
			partialComm:  partialBitRouteCommunity,
		},
		{
			name:         "partial bit cleared to 0xC0 on wire",
			subnet:       defaultLabSubnet,
			asPathHex:    ebgpASPathHex,
			hopHost:      2,
			partialFlags: partialBitFlagsComplete,
			controlFlags: partialBitFlagsComplete,
			partialComm:  partialBitRouteCommunity,
			wantErr:      true,
		},
		{
			name:         "control route forced to 0xE0 on wire",
			subnet:       defaultLabSubnet,
			asPathHex:    ebgpASPathHex,
			hopHost:      2,
			partialFlags: partialBitFlagsPartial,
			controlFlags: partialBitFlagsPartial,
			partialComm:  partialBitRouteCommunity,
			wantErr:      true,
		},
		{
			name:         "passthrough AS_PATH without eBGP prepend",
			subnet:       defaultLabSubnet,
			asPathHex:    passthroughASPathHex,
			hopHost:      2,
			partialFlags: partialBitFlagsPartial,
			controlFlags: partialBitFlagsComplete,
			partialComm:  partialBitRouteCommunity,
			wantErr:      true,
		},
		{
			name:         "unrewritten third-party NEXT_HOP",
			subnet:       defaultLabSubnet,
			asPathHex:    ebgpASPathHex,
			hopHost:      9,
			partialFlags: partialBitFlagsPartial,
			controlFlags: partialBitFlagsComplete,
			partialComm:  partialBitRouteCommunity,
			wantErr:      true,
		},
		{
			name:         "FRR route missing community 65001:100",
			subnet:       defaultLabSubnet,
			asPathHex:    ebgpASPathHex,
			hopHost:      2,
			partialFlags: partialBitFlagsPartial,
			controlFlags: partialBitFlagsComplete,
			partialComm:  "",
			wantErr:      true,
		},
		{
			name:           "FRR FIB missing 203.0.113.0/24",
			subnet:         defaultLabSubnet,
			asPathHex:      ebgpASPathHex,
			hopHost:        2,
			partialFlags:   partialBitFlagsPartial,
			controlFlags:   partialBitFlagsComplete,
			partialComm:    partialBitRouteCommunity,
			omitPartialFIB: true,
			wantErr:        true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			network := interoplab.Network{IPv4: netip.MustParsePrefix(tc.subnet)}
			zeAddr := netip.MustParseAddr(networkHostAddress(network, zeHostNumber))
			hopAddr := netip.MustParseAddr(networkHostAddress(network, tc.hopHost))
			lab := &partialBitTestLab{
				zeAddr:         zeAddr.String(),
				speaker2Addr:   networkHostAddress(network, partialBitHostSpeaker2),
				partialComm:    tc.partialComm,
				controlComm:    partialBitCtrlCommunity,
				omitPartialFIB: tc.omitPartialFIB,
				asPath:         partialBitExpectedASPath,
				capture:        buildPartialBitCapture(t, zeAddr, tc.asPathHex, hopAddr, tc.partialFlags, tc.controlFlags, tc.reverseOrder),
			}
			ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer cancel()
			err := checkRFC4271PartialBitFRR(ctx, &interoplab.CheckContext{Lab: lab, Network: network})
			if tc.wantErr && err == nil {
				t.Fatal("checker accepted invalid partial-bit state")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("checker rejected valid partial-bit state: %v", err)
			}
		})
	}
}

// VALIDATES: test/interop/scenarios/bgp-rfc4271-partial-bit-frr/inject.msg carries well-formed BGP UPDATE frames with exact 0xE0 Partial=1 on 203.0.113.0/24 and 0xC0 Partial=0 on 198.51.100.0/24.
// PREVENTS: hex length or flag typos in the raw injector fixture.
func TestRFC4271PartialBitFixtureFrames(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", filepath.FromSlash(scenarioDirectory), rfc4271PartialBitScenario, "inject.msg")
	data, err := os.ReadFile(path) //nolint:gosec // tracked interop scenario fixture
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	foundFlags := map[string]byte{}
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
		if len(update.nlri) != 4 {
			continue
		}
		prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{update.nlri[1], update.nlri[2], update.nlri[3], 0}), 24).String()
		for _, attr := range update.attributes {
			if attr.code == partialBitAttrCommunity {
				foundFlags[prefix] = attr.flags
			}
		}
	}
	if foundFlags[partialBitRoutePrefix] != partialBitFlagsPartial {
		t.Fatalf("%s community flags = 0x%02x, want 0x%02x", partialBitRoutePrefix, foundFlags[partialBitRoutePrefix], partialBitFlagsPartial)
	}
	if foundFlags[partialBitControlPrefix] != partialBitFlagsComplete {
		t.Fatalf("%s community flags = 0x%02x, want 0x%02x", partialBitControlPrefix, foundFlags[partialBitControlPrefix], partialBitFlagsComplete)
	}
}
