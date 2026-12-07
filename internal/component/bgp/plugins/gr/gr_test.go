package gr

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestExtractGRCapabilities_ParseBGPConfig verifies JSON config parsing.
//
// VALIDATES: extractGRCapabilities correctly parses BGP config JSON and returns
// CapabilityDecl with correct code, encoding, payload, and peer.
// PREVENTS: Config being silently ignored, causing missing GR capability.
func TestExtractGRCapabilities_ParseBGPConfig(t *testing.T) {
	tests := []struct {
		name        string
		json        string
		wantPeer    string
		wantPayload string
		wantParsed  bool
	}{
		{
			name:        "valid_restart_time_120",
			json:        `{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":120}}}}}}}}`,
			wantPeer:    "192.168.1.1",
			wantPayload: "007800010100",
			wantParsed:  true,
		},
		{
			name:        "valid_restart_time_zero",
			json:        `{"bgp":{"peer":{"10.0.0.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":0}}}}}}}}`,
			wantPeer:    "10.0.0.1",
			wantPayload: "000000010100",
			wantParsed:  true,
		},
		{
			name:        "valid_restart_time_max_4095",
			json:        `{"bgp":{"peer":{"127.0.0.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":4095}}}}}}}}`,
			wantPeer:    "127.0.0.1",
			wantPayload: "0fff00010100",
			wantParsed:  true,
		},
		{
			name:        "clamped_above_max_4096",
			json:        `{"bgp":{"peer":{"127.0.0.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":4096}}}}}}}}`,
			wantPeer:    "127.0.0.1",
			wantPayload: "0fff00010100", // Clamped to max 12-bit value
			wantParsed:  true,
		},
		{
			name:        "clamped_above_max_65535",
			json:        `{"bgp":{"peer":{"127.0.0.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":65535}}}}}}}}`,
			wantPeer:    "127.0.0.1",
			wantPayload: "0fff00010100", // Clamped to max 12-bit value
			wantParsed:  true,
		},
		{
			name:        "default_restart_time_when_short_lived_empty",
			json:        `{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"graceful-restart":{"short-lived":{}}}}}}}}`,
			wantPeer:    "192.168.1.1",
			wantPayload: "007800010100", // Default 120 per RFC 4724
			wantParsed:  true,
		},
		{
			name:        "helper_only_when_short_lived_absent",
			json:        `{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"graceful-restart":{}}}}}}}`,
			wantPeer:    "192.168.1.1",
			wantPayload: "0000", // Receiving Speaker only: Restart Time 0, no family tuples
			wantParsed:  true,
		},
		{
			name:       "no_graceful_restart_capability",
			json:       `{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"route-refresh":{}}}}}}}`,
			wantParsed: false,
		},
		{
			name:       "no_capability_section",
			json:       `{"bgp":{"peer":{"192.168.1.1":{"peer-as":65001}}}}`,
			wantParsed: false,
		},
		{
			name:       "no_peer_section",
			json:       `{"bgp":{"router-id":"1.2.3.4"}}`,
			wantParsed: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			caps := extractGRCapabilities(tt.json)

			if tt.wantParsed {
				require.Len(t, caps, 1, "should return exactly one capability")
				cap := caps[0]
				assert.Equal(t, uint8(64), cap.Code, "capability code must be 64 (GR)")
				assert.Equal(t, sdk.CapEncodingHex, cap.Encoding, "encoding must be hex")
				assert.Equal(t, tt.wantPayload, cap.Payload, "payload hex mismatch")
				require.Len(t, cap.Peers, 1, "should have exactly one peer")
				assert.Equal(t, tt.wantPeer, cap.Peers[0], "peer address mismatch")
			} else {
				assert.Empty(t, caps, "should return no capabilities for ignored/invalid config")
			}
		})
	}
}

// TestExtractGRCapabilities_CapabilityDecl verifies capability declaration structure.
//
// VALIDATES: Returned CapabilityDecl has correct Code, Encoding, Payload, and Peers.
// PREVENTS: Malformed GR capability causing OPEN rejection.
// RFC requirement: RFC4724-3-1 positive -- ze emits exactly one Graceful Restart (code 64)
// capability declaration per peer: extractGRCapabilities
// (internal/component/bgp/plugins/gr/gr_capability.go)
// appends a single CapabilityDecl per peer, so a single-peer config yields wantLen 1 with code 64.
// The single-polarity annotation in rfc/short/rfc4724.md records why the more-than-one case cannot
// be constructed on the send path.
func TestExtractGRCapabilities_CapabilityDecl(t *testing.T) {
	tests := []struct {
		name        string
		json        string
		wantLen     int
		wantPayload string
		wantPeer    string
	}{
		{
			name:        "single_peer_120",
			json:        `{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":120}}}}}}}}`,
			wantLen:     1,
			wantPayload: "007800010100",
			wantPeer:    "192.168.1.1",
		},
		{
			name:        "single_peer_max_4095",
			json:        `{"bgp":{"peer":{"10.0.0.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":4095}}}}}}}}`,
			wantLen:     1,
			wantPayload: "0fff00010100",
			wantPeer:    "10.0.0.1",
		},
		{
			name:        "single_peer_zero",
			json:        `{"bgp":{"peer":{"127.0.0.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":0}}}}}}}}`,
			wantLen:     1,
			wantPayload: "000000010100",
			wantPeer:    "127.0.0.1",
		},
		{
			name:    "empty_config_no_peers",
			json:    `{"bgp":{"router-id":"1.2.3.4"}}`,
			wantLen: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			caps := extractGRCapabilities(tt.json)

			assert.Len(t, caps, tt.wantLen, "unexpected number of capabilities")

			if tt.wantLen > 0 {
				cap := caps[0]
				assert.Equal(t, uint8(64), cap.Code, "capability code must be 64 (GR)")
				assert.Equal(t, sdk.CapEncodingHex, cap.Encoding, "encoding must be hex")
				assert.Equal(t, tt.wantPayload, cap.Payload, "payload mismatch")
				require.Len(t, cap.Peers, 1, "should target exactly one peer")
				assert.Equal(t, tt.wantPeer, cap.Peers[0], "peer mismatch")
			}
		})
	}
}

// TestExtractGRCapabilities_WireFormat verifies RFC 4724 wire encoding.
//
// VALIDATES: Restart-time value is correctly encoded as 12-bit big-endian hex in Payload.
// PREVENTS: Byte order errors or bit-shift mistakes in capability encoding.
// BOUNDARY: Tests 0 (min), 4095 (max 12-bit), intermediate values.
func TestExtractGRCapabilities_WireFormat(t *testing.T) {
	tests := []struct {
		name        string
		restartTime int
		wantHex     string
	}{
		// RFC 4724: [Restart Flags:4 bits][Restart Time:12 bits] = 2 bytes
		// Flags = 0, so just the restart time in lower 12 bits
		{"zero", 0, "000000010100"},
		{"one", 1, "000100010100"},
		{"120_default", 120, "007800010100"},       // Common default
		{"255_byte_boundary", 255, "00ff00010100"}, // 0xFF
		{"256_byte_boundary", 256, "010000010100"}, // 0x100
		{"4095_max", 4095, "0fff00010100"},         // Max 12-bit value
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			json := fmt.Sprintf(
				`{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":%d}}}}}}}}`,
				tt.restartTime,
			)
			caps := extractGRCapabilities(json)

			require.Len(t, caps, 1, "should return exactly one capability")
			assert.Equal(t, tt.wantHex, caps[0].Payload, "wire format mismatch")
		})
	}
}

// TestExtractGRCapabilities_MultiplePeers verifies multiple peer config extraction.
//
// VALIDATES: Each peer with GR config produces a separate CapabilityDecl.
// PREVENTS: Only first peer being extracted when multiple peers have GR config.
func TestExtractGRCapabilities_MultiplePeers(t *testing.T) {
	json := `{"bgp":{"peer":{
		"192.168.1.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":120}}}}},
		"10.0.0.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":60}}}}}
	}}}`

	caps := extractGRCapabilities(json)

	require.Len(t, caps, 2, "should return one capability per peer")

	// Build a map of peer -> payload for order-independent checking
	peerPayload := make(map[string]string)
	for _, cap := range caps {
		assert.Equal(t, uint8(64), cap.Code)
		assert.Equal(t, sdk.CapEncodingHex, cap.Encoding)
		require.Len(t, cap.Peers, 1)
		peerPayload[cap.Peers[0]] = cap.Payload
	}

	assert.Equal(t, "007800010100", peerPayload["192.168.1.1"], "192.168.1.1 restart-time=120")
	assert.Equal(t, "003c00010100", peerPayload["10.0.0.1"], "10.0.0.1 restart-time=60")
}

// TestExtractGRCapabilities_InvalidJSON verifies graceful handling of bad input.
//
// VALIDATES: Invalid JSON does not panic, returns empty slice.
// PREVENTS: Crash on malformed config data.
func TestExtractGRCapabilities_InvalidJSON(t *testing.T) {
	caps := extractGRCapabilities(`not valid json`)
	assert.Empty(t, caps, "invalid JSON should return no capabilities")
}

// TestRunDecodeMode verifies IPC protocol decode for GR capability.
//
// VALIDATES: RunDecodeMode handles "decode [json|text] capability 64 <hex>" IPC protocol.
// PREVENTS: Plugin decode protocol returning wrong format or failing on valid input.
func TestRunDecodeMode(t *testing.T) {
	tests := []struct {
		name         string
		input        string
		wantContains []string
		wantPrefix   string
	}{
		{
			name:       "json_restart_time_120",
			input:      "decode capability 64 0078\n",
			wantPrefix: "decoded json ",
			wantContains: []string{
				`"name":"graceful-restart"`,
				`"restart-time":120`,
			},
		},
		{
			name:       "json_explicit_format",
			input:      "decode json capability 64 0078\n",
			wantPrefix: "decoded json ",
			wantContains: []string{
				`"name":"graceful-restart"`,
				`"restart-time":120`,
			},
		},
		{
			name:       "text_format",
			input:      "decode text capability 64 0078\n",
			wantPrefix: "decoded text ",
			wantContains: []string{
				"graceful-restart",
				"restart-time=120",
			},
		},
		{
			name:       "json_with_family",
			input:      "decode capability 64 007800010180\n",
			wantPrefix: "decoded json ",
			wantContains: []string{
				`"families":[`,
				`"afi":1`,
				`"safi":1`,
				`"forward-state":true`,
			},
		},
		{
			name:       "json_restart_time_max",
			input:      "decode capability 64 0fff\n",
			wantPrefix: "decoded json ",
			wantContains: []string{
				`"restart-time":4095`,
			},
		},
		{
			name:       "json_with_flags_restarting",
			input:      "decode capability 64 8078\n",
			wantPrefix: "decoded json ",
			wantContains: []string{
				`"restarting":true`,
				`"restart-time":120`,
			},
		},
		{
			name:       "wrong_capability_code",
			input:      "decode capability 99 0078\n",
			wantPrefix: "decoded unknown",
		},
		{
			name:       "invalid_hex",
			input:      "decode capability 64 ZZZZ\n",
			wantPrefix: "decoded unknown",
		},
		{
			name:       "too_short",
			input:      "decode capability 64 00\n",
			wantPrefix: "decoded unknown",
		},
		{
			name:       "invalid_command",
			input:      "something else\n",
			wantPrefix: "decoded unknown",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := bytes.NewBufferString(tt.input)
			output := &bytes.Buffer{}

			exitCode := RunDecodeMode(input, output)
			assert.Equal(t, 0, exitCode, "RunDecodeMode returns 0 when the input is read to EOF")

			line := strings.TrimSpace(output.String())
			assert.True(t, strings.HasPrefix(line, tt.wantPrefix),
				"expected prefix %q, got %q", tt.wantPrefix, line)

			for _, want := range tt.wantContains {
				assert.Contains(t, line, want)
			}
		})
	}
}

// TestRunCLIDecode verifies CLI decode mode for GR capability.
//
// VALIDATES: RunCLIDecode correctly parses GR capability hex and outputs JSON/text.
// PREVENTS: CLI decode returning wrong format or failing on valid input.
func TestRunCLIDecode(t *testing.T) {
	tests := []struct {
		name         string
		hexInput     string
		textOutput   bool
		wantExitCode int
		wantContains []string
		wantErr      string
	}{
		{
			name:         "json_restart_time_120",
			hexInput:     "0078", // restart-time=120, no flags, no families
			textOutput:   false,
			wantExitCode: 0,
			wantContains: []string{`"name":"graceful-restart"`, `"restart-time":120`},
		},
		{
			name:         "json_restart_time_max",
			hexInput:     "0fff", // restart-time=4095
			textOutput:   false,
			wantExitCode: 0,
			wantContains: []string{`"restart-time":4095`},
		},
		{
			name:         "json_with_flags_restarting",
			hexInput:     "8078", // R-bit set, restart-time=120
			textOutput:   false,
			wantExitCode: 0,
			wantContains: []string{`"restarting":true`, `"restart-time":120`},
		},
		{
			name:         "json_with_family",
			hexInput:     "007800010180", // restart-time=120, AFI=1 SAFI=1 F-bit=1
			textOutput:   false,
			wantExitCode: 0,
			wantContains: []string{`"families":[`, `"afi":1`, `"safi":1`, `"forward-state":true`},
		},
		{
			name:         "text_restart_time_120",
			hexInput:     "0078",
			textOutput:   true,
			wantExitCode: 0,
			wantContains: []string{"graceful-restart", "restart-time=120"},
		},
		{
			name:         "text_with_restarting",
			hexInput:     "8078",
			textOutput:   true,
			wantExitCode: 0,
			wantContains: []string{"restarting"},
		},
		{
			name:         "invalid_hex",
			hexInput:     "ZZZZ",
			textOutput:   false,
			wantExitCode: 1,
			wantErr:      "invalid hex",
		},
		{
			name:         "too_short",
			hexInput:     "00", // Only 1 byte, need at least 2
			textOutput:   false,
			wantExitCode: 1,
			wantErr:      "too short",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			exitCode := RunCLIDecode(tt.hexInput, tt.textOutput, &stdout, &stderr)

			assert.Equal(t, tt.wantExitCode, exitCode, "exit code mismatch")

			if tt.wantErr != "" {
				assert.Contains(t, stderr.String(), tt.wantErr, "stderr should contain error")
				return
			}

			output := stdout.String()
			for _, want := range tt.wantContains {
				assert.Contains(t, output, want, "output should contain: %s", want)
			}
		})
	}
}

// TestExtractGRCapabilities_GroupPeerOverride verifies per-peer GR config
// overrides group-level GR config.
//
// VALIDATES: When a group has graceful-restart with restart-time 120 and a peer
// sets restart-time 300, the per-peer value wins for that peer.
// PREVENTS: Group-level GR capability suppressing per-peer overrides.
func TestExtractGRCapabilities_GroupPeerOverride(t *testing.T) {
	jsonStr := `{"bgp":{"group":{"transit":{
		"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":"120"}}}},
		"peer":{
			"10.0.0.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":"300"}}}}},
			"10.0.0.2":{"peer-as":65002}
		}
	}}}}`

	caps := extractGRCapabilities(jsonStr)
	require.Len(t, caps, 2, "both peers should get GR capabilities")

	capByPeer := make(map[string]string)
	for _, cap := range caps {
		require.Len(t, cap.Peers, 1)
		capByPeer[cap.Peers[0]] = cap.Payload
	}

	// 10.0.0.1 should use its own restart-time (300 = 0x012c).
	assert.Equal(t, "012c00010100", capByPeer["10.0.0.1"],
		"per-peer restart-time 300 should override group 120")

	// 10.0.0.2 should inherit group restart-time (120 = 0x0078).
	assert.Equal(t, "007800010100", capByPeer["10.0.0.2"],
		"peer without GR config should inherit group restart-time 120")
}

// TestExtractRestartCapabilities_DynamicTemplate keeps group and peer selectors
// distinct by extracting both capabilities from a template, a same-name peer,
// and a static member that overrides the template's timers.
func TestExtractRestartCapabilities_DynamicTemplate(t *testing.T) {
	jsonStr := `{"bgp":{
		"group":{"ix":{
			"connection":{"remote":{"ip":"dynamic","range":["192.0.2.0/24"]}},
			"session":{"family":{"ipv4/unicast":{}},"capability":{"graceful-restart":{
				"short-lived":{"restart-time":120},
				"long-lived":{"family":{"ipv4/unicast":{"stale-time":7200}}}
			}}},
			"peer":{"member":{
				"connection":{"remote":{"ip":"192.0.2.1"}},
				"session":{"capability":{"graceful-restart":{
					"short-lived":{"restart-time":300},
					"long-lived":{"family":{"ipv4/unicast":{"stale-time":3600}}}
				}}}
			}}
		}},
		"peer":{"ix":{
			"connection":{"remote":{"ip":"198.51.100.1"}},
			"session":{"family":{"ipv4/unicast":{}},"capability":{"graceful-restart":{
				"short-lived":{"restart-time":60},
				"long-lived":{"family":{"ipv4/unicast":{"stale-time":1800}}}
			}}}
		}}
	}}`
	if err := refuseUncarriedGRFamilies(jsonStr); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		extract func(string) []sdk.CapabilityDecl
		code    uint8
		want    map[string]string
	}{
		{
			name: "GR", extract: extractGRCapabilities, code: 64,
			want: map[string]string{
				"group:ix": "007800010100",
				"member":   "012c00010100",
				"ix":       "003c00010100",
			},
		},
		{
			name: "LLGR", extract: extractLLGRCapabilities, code: 71,
			want: map[string]string{
				"group:ix": "00010180001c20",
				"member":   "00010180000e10",
				"ix":       "00010180000708",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			caps := tc.extract(jsonStr)
			if len(caps) != len(tc.want) {
				t.Fatalf("got %d declarations, want %d: %+v", len(caps), len(tc.want), caps)
			}
			for _, cap := range caps {
				if len(cap.Peers) != 1 {
					t.Fatalf("expected one selector, got %v", cap.Peers)
				}
				selector := cap.Peers[0]
				payload, ok := tc.want[selector]
				if !ok {
					t.Fatalf("unexpected or duplicate selector %q", selector)
				}
				if cap.Code != tc.code {
					t.Errorf("%s: code = %d, want %d", selector, cap.Code, tc.code)
				}
				if cap.Encoding != sdk.CapEncodingHex {
					t.Errorf("%s: encoding = %q, want hex", selector, cap.Encoding)
				}
				if cap.Payload != payload {
					t.Errorf("%s: payload = %q, want %q", selector, cap.Payload, payload)
				}
				delete(tc.want, selector)
			}
		})
	}
}

// --- LLGR capability decode tests (RFC 9494) ---

// TestDecodeLLGR_Basic verifies basic LLGR capability wire format decode.
//
// VALIDATES: decodeLLGR correctly parses a single 7-byte AFI/SAFI/LLST tuple.
// PREVENTS: Wrong LLST parsing breaking LLGR timer values.
func TestDecodeLLGR_Basic(t *testing.T) {
	t.Parallel()
	// One tuple: AFI=1 (IPv4), SAFI=1 (unicast), F=1, LLST=3600 (0x000E10)
	data := []byte{0x00, 0x01, 0x01, 0x80, 0x00, 0x0E, 0x10}
	result, err := decodeLLGR(data)
	require.NoError(t, err)
	assert.Equal(t, "long-lived-graceful-restart", result.Name)
	require.Len(t, result.Families, 1)
	assert.Equal(t, uint16(1), result.Families[0].AFI)
	assert.Equal(t, uint8(1), result.Families[0].SAFI)
	assert.True(t, result.Families[0].ForwardState)
	assert.Equal(t, uint32(3600), result.Families[0].LLST)
}

// TestDecodeLLGR_MultipleFamilies verifies decoding multiple AFI/SAFI tuples.
//
// VALIDATES: decodeLLGR correctly parses consecutive 7-byte tuples.
// PREVENTS: Off-by-one in tuple iteration.
func TestDecodeLLGR_MultipleFamilies(t *testing.T) {
	t.Parallel()
	// Two tuples: ipv4/unicast LLST=3600, ipv6/unicast LLST=7200
	data := []byte{
		0x00, 0x01, 0x01, 0x80, 0x00, 0x0E, 0x10, // AFI=1, SAFI=1, F=1, LLST=3600
		0x00, 0x02, 0x01, 0x80, 0x00, 0x1C, 0x20, // AFI=2, SAFI=1, F=1, LLST=7200
	}
	result, err := decodeLLGR(data)
	require.NoError(t, err)
	require.Len(t, result.Families, 2)
	assert.Equal(t, uint16(1), result.Families[0].AFI)
	assert.Equal(t, uint32(3600), result.Families[0].LLST)
	assert.Equal(t, uint16(2), result.Families[1].AFI)
	assert.Equal(t, uint32(7200), result.Families[1].LLST)
}

// TestDecodeLLGR_MaxLLST verifies 24-bit maximum LLST value.
//
// VALIDATES: decodeLLGR handles max 24-bit LLST (16777215 seconds, ~194 days).
// PREVENTS: Integer overflow or truncation of large LLST values.
func TestDecodeLLGR_MaxLLST(t *testing.T) {
	t.Parallel()
	// LLST=16777215 (0xFFFFFF)
	data := []byte{0x00, 0x01, 0x01, 0x80, 0xFF, 0xFF, 0xFF}
	result, err := decodeLLGR(data)
	require.NoError(t, err)
	require.Len(t, result.Families, 1)
	assert.Equal(t, uint32(16777215), result.Families[0].LLST)
}

// TestDecodeLLGR_Empty verifies empty LLGR capability (zero families).
//
// VALIDATES: decodeLLGR handles zero-length data (valid per RFC 9494).
// PREVENTS: Nil pointer or panic on empty input.
func TestDecodeLLGR_Empty(t *testing.T) {
	t.Parallel()
	result, err := decodeLLGR([]byte{})
	require.NoError(t, err)
	assert.Empty(t, result.Families)
}

// TestDecodeLLGR_TruncatedTuple verifies partial tuple handling.
//
// VALIDATES: decodeLLGR returns error for data shorter than one tuple.
// PREVENTS: Panic on buffer underrun with malformed capability.
func TestDecodeLLGR_TruncatedTuple(t *testing.T) {
	t.Parallel()
	// 5 bytes: less than one complete 7-byte tuple
	data := []byte{0x00, 0x01, 0x01, 0x80, 0x00}
	_, err := decodeLLGR(data)
	assert.Error(t, err)
}

// TestDecodeLLGR_FBitClear verifies F-bit=0 parsing.
//
// VALIDATES: decodeLLGR correctly reports ForwardState=false when F-bit is clear.
// PREVENTS: F-bit always reading as true.
func TestDecodeLLGR_FBitClear(t *testing.T) {
	t.Parallel()
	// Flags=0x00 (F-bit clear)
	data := []byte{0x00, 0x01, 0x01, 0x00, 0x00, 0x0E, 0x10}
	result, err := decodeLLGR(data)
	require.NoError(t, err)
	require.Len(t, result.Families, 1)
	assert.False(t, result.Families[0].ForwardState)
}

// TestDecodeLLGR_TrailingBytes verifies that trailing bytes after complete tuples are ignored.
//
// VALIDATES: decodeLLGR parses complete tuples and ignores trailing partial data.
// PREVENTS: Incomplete tuples causing parse errors.
func TestDecodeLLGR_TrailingBytes(t *testing.T) {
	t.Parallel()
	// One complete tuple + 3 trailing bytes
	data := []byte{0x00, 0x01, 0x01, 0x80, 0x00, 0x0E, 0x10, 0xAA, 0xBB, 0xCC}
	result, err := decodeLLGR(data)
	require.NoError(t, err)
	require.Len(t, result.Families, 1)
	assert.Equal(t, uint32(3600), result.Families[0].LLST)
}

// TestExtractLLGRCapabilities_Basic verifies LLGR config extraction.
//
// VALIDATES: extractLLGRCapabilities produces cap code 71 from config with LLST.
// PREVENTS: LLGR config silently ignored, no capability declared.
//
// RFC requirement: RFC9494-4-1 positive -- a peer configured for LLGR advertises the capability
// through BGP Capabilities Advertisement: extractLLGRCapabilities emits an sdk.CapabilityDecl with
// Code 71 and the hex-encoded per-family payload (internal/component/bgp/plugins/gr/gr_llgr.go:209-214),
// which the plugin declares for the OPEN through its capability extractor.
func TestExtractLLGRCapabilities_Basic(t *testing.T) {
	t.Parallel()
	jsonStr := `{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":120},"long-lived":{"family":{"ipv4/unicast":{"stale-time":3600}}}}}}}}}}`
	caps := extractLLGRCapabilities(jsonStr)
	require.Len(t, caps, 1)
	assert.Equal(t, uint8(71), caps[0].Code)
	assert.Equal(t, sdk.CapEncodingHex, caps[0].Encoding)
	require.Len(t, caps[0].Peers, 1)
	assert.Equal(t, "192.168.1.1", caps[0].Peers[0])
	// Verify payload decodes to correct LLST
	data, err := hex.DecodeString(caps[0].Payload)
	require.NoError(t, err)
	result, err := decodeLLGR(data)
	require.NoError(t, err)
	require.Len(t, result.Families, 1)
	assert.Equal(t, uint32(3600), result.Families[0].LLST)
}

// TestExtractLLGRCapabilities_NoLLGR verifies no cap 71 without LLST config.
//
// VALIDATES: extractLLGRCapabilities returns nil when no long-lived family is configured.
// PREVENTS: Spurious LLGR capability advertised when not configured.
//
// RFC requirement: RFC9494-4-1 negative -- the advertisement is conditional on being configured
// for LLGR: with no graceful-restart long-lived family entries, parseLLGRCapValue returns ""
// and no code-71 CapabilityDecl is produced (internal/component/bgp/plugins/gr/gr_llgr.go).
func TestExtractLLGRCapabilities_NoLLGR(t *testing.T) {
	t.Parallel()
	jsonStr := `{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":120}}}}}}}}`
	caps := extractLLGRCapabilities(jsonStr)
	assert.Empty(t, caps)
}

// TestRunDecodeMode_LLGR verifies decode mode for LLGR capability code 71.
//
// VALIDATES: RunDecodeMode correctly dispatches cap 71 hex to LLGR decoder.
// PREVENTS: Cap 71 treated as unknown in decode pipeline.
func TestRunDecodeMode_LLGR(t *testing.T) {
	t.Parallel()
	// AFI=1, SAFI=1, F=1, LLST=3600 (0x000E10)
	input := strings.NewReader("decode capability 71 00010180000e10\n")
	var output bytes.Buffer
	exitCode := RunDecodeMode(input, &output)
	assert.Equal(t, 0, exitCode)
	assert.Contains(t, output.String(), "decoded json")
	assert.Contains(t, output.String(), "long-lived-graceful-restart")
	assert.Contains(t, output.String(), "3600")
}

// TestRunDecodeMode_LLGR_Text verifies text decode mode for LLGR.
//
// VALIDATES: RunDecodeMode text format for cap 71.
// PREVENTS: Text formatting broken for LLGR capability.
func TestRunDecodeMode_LLGR_Text(t *testing.T) {
	t.Parallel()
	input := strings.NewReader("decode text capability 71 00010180000e10\n")
	var output bytes.Buffer
	exitCode := RunDecodeMode(input, &output)
	assert.Equal(t, 0, exitCode)
	assert.Contains(t, output.String(), "decoded text")
	assert.Contains(t, output.String(), "long-lived-graceful-restart")
	assert.Contains(t, output.String(), "llst=3600")
}

// TestFormatLLGRText verifies human-readable LLGR capability formatting.
//
// VALIDATES: formatLLGRText produces expected output with LLST and F-bit.
// PREVENTS: Missing LLST or F-bit indicator in text output.
func TestFormatLLGRText(t *testing.T) {
	t.Parallel()
	r := &llgrResult{
		Name: "long-lived-graceful-restart",
		Families: []llgrFamily{
			{AFI: 1, SAFI: 1, ForwardState: true, LLST: 3600},
			{AFI: 2, SAFI: 1, ForwardState: false, LLST: 7200},
		},
	}
	text := formatLLGRText(r)
	assert.Contains(t, text, "long-lived-graceful-restart")
	assert.Contains(t, text, "afi=1/safi=1 llst=3600(F)")
	assert.Contains(t, text, "afi=2/safi=1 llst=7200")
	assert.NotContains(t, text, "llst=7200(F)")
}

// TestDecodeLLGR_BoundaryLengths verifies error for all truncated lengths (1-6 bytes).
//
// VALIDATES: decodeLLGR rejects inputs shorter than one complete 7-byte tuple.
// PREVENTS: Silent parse with partial data.
func TestDecodeLLGR_BoundaryLengths(t *testing.T) {
	t.Parallel()
	for length := 1; length <= 6; length++ {
		data := make([]byte, length)
		_, err := decodeLLGR(data)
		assert.Error(t, err, "length %d should error", length)
	}
}

// TestExtractLLGRCapabilities_LLSTClamping verifies LLST > 24-bit max is clamped.
//
// VALIDATES: parseLLGRCapValue clamps LLST to 16777215.
// PREVENTS: LLST overflow in 3-byte wire encoding.
func TestExtractLLGRCapabilities_LLSTClamping(t *testing.T) {
	t.Parallel()
	jsonStr := `{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":120},"long-lived":{"family":{"ipv4/unicast":{"stale-time":20000000}}}}}}}}}}`
	caps := extractLLGRCapabilities(jsonStr)
	require.Len(t, caps, 1)
	// Decode the payload to verify clamped LLST
	data, err := hex.DecodeString(caps[0].Payload)
	require.NoError(t, err)
	result, err := decodeLLGR(data)
	require.NoError(t, err)
	require.Len(t, result.Families, 1)
	assert.Equal(t, uint32(16777215), result.Families[0].LLST, "LLST should be clamped to 24-bit max")
}

// TestExtractLLGRCapabilities_GroupOverride verifies group-level LLGR with peer override.
//
// VALIDATES: Per-peer LLGR config overrides group-level LLGR.
// PREVENTS: Group config silently ignored or peer override not applied.
func TestExtractLLGRCapabilities_GroupOverride(t *testing.T) {
	t.Parallel()
	jsonStr := `{"bgp":{"group":{"transit":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":120},"long-lived":{"family":{"ipv4/unicast":{"stale-time":7200}}}}}},"peer":{"10.0.0.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":120},"long-lived":{"family":{"ipv4/unicast":{"stale-time":3600}}}}}}},"10.0.0.2":{"peer-as":65002}}}}}}`

	caps := extractLLGRCapabilities(jsonStr)
	require.Len(t, caps, 2, "both peers should get LLGR capabilities")

	capByPeer := make(map[string]uint32)
	for _, cap := range caps {
		require.Len(t, cap.Peers, 1)
		data, err := hex.DecodeString(cap.Payload)
		require.NoError(t, err)
		result, err := decodeLLGR(data)
		require.NoError(t, err)
		require.Len(t, result.Families, 1)
		capByPeer[cap.Peers[0]] = result.Families[0].LLST
	}

	assert.Equal(t, uint32(3600), capByPeer["10.0.0.1"], "per-peer LLST 3600 should override group 7200")
	assert.Equal(t, uint32(7200), capByPeer["10.0.0.2"], "peer without LLGR config should inherit group LLST 7200")
}

// TestRunCLIDecode_AmbiguousAutoDetect verifies auto-detection when both GR and LLGR match.
//
// VALIDATES: 14-byte hex (valid GR: 2+4*3, also LLGR: 7*2) decodes as GR (priority).
// PREVENTS: Ambiguous input misidentified as wrong capability type.
func TestRunCLIDecode_AmbiguousAutoDetect(t *testing.T) {
	t.Parallel()
	// 14 bytes: valid GR (2-byte header + 3x 4-byte families) AND divisible by 7 (2 LLGR tuples)
	// GR: restart-time=120, 3 families (ipv4/unicast F=1, ipv6/unicast F=1, ipv4/multicast F=1)
	hexData := "0078000101800002018000010280"

	var stdout, stderr bytes.Buffer
	exitCode := RunCLIDecode(hexData, false, &stdout, &stderr)
	assert.Equal(t, 0, exitCode)
	// Should decode as GR (has restart-time)
	assert.Contains(t, stdout.String(), "graceful-restart")
	assert.Contains(t, stdout.String(), "restart-time")
}

// TestRunCLIDecode_LLGROnlyStructure verifies 7-byte input detected as LLGR-only.
//
// VALIDATES: 7-byte hex (valid LLGR, not valid GR since (7-2)%4!=0) goes to LLGR decoder.
// PREVENTS: LLGR-only input misidentified as GR.
func TestRunCLIDecode_LLGROnlyStructure(t *testing.T) {
	t.Parallel()
	// 7 bytes: ipv4/unicast F=1 LLST=3600
	hexData := "00010180000e10"

	var stdout, stderr bytes.Buffer
	exitCode := RunCLIDecode(hexData, false, &stdout, &stderr)
	assert.Equal(t, 0, exitCode)
	assert.Contains(t, stdout.String(), "long-lived-graceful-restart")
	assert.Contains(t, stdout.String(), "3600")
}

type grTestPublisher struct {
	mu     sync.Mutex
	raises []sdk.Issue
}

func (p *grTestPublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	p.raises = append(p.raises, issue)
	p.mu.Unlock()
	return nil
}

func (p *grTestPublisher) ClearIssue(_ context.Context, _, _ string) error {
	return nil
}

type grSyncWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *grSyncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *grSyncWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

type grFailWriter struct {
	err error
}

func (w grFailWriter) Write([]byte) (int, error) {
	return 0, w.err
}

// TestGROpenUndecodableCapabilityWarnsAndRaisesDoctorCode verifies that
// malformed GR (code 64) and LLGR (code 71) OPEN capabilities on structured
// and JSON received/sent OPEN paths emit rate-limited WARNs with
// doctor-bgp-gr-capability-decode and enqueue report-issue RPCs via issuequeue.
//
// VALIDATES: AC-2, AC-4 (gr.go handleStructuredOpen, extractGRCaps, handleOpenEvent; gr_llgr_exchange.go).
// PREVENTS: malformed GR/LLGR OPEN capabilities vanishing silently at Debug.
func TestGROpenUndecodableCapabilityWarnsAndRaisesDoctorCode(t *testing.T) {
	logs := &grSyncWriter{}
	prevLogger := logger()
	SetLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { SetLogger(prevLogger) })

	pub := &grTestPublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)

	gp := &grPlugin{
		issues:       q,
		peerCaps:     make(map[uint64]*grPeerCap),
		peerLLGRCaps: make(map[uint64]*llgrPeerCap),
	}
	gp.wireStateCallbacks()

	src, err := newGRSource("192.0.2.77", 77, 1)
	require.NoError(t, err)

	// 1. Structured received OPEN that fails message.UnpackOpen (called twice -> rate-limited).
	gp.handleStructuredOpen(src, &bgptypes.RawMessage{RawBytes: []byte{0x04}})
	gp.handleStructuredOpen(src, &bgptypes.RawMessage{RawBytes: []byte{0x04}})

	// 2. JSON received OPEN with invalid cap 64 hex and malformed cap 71 payload.
	gp.handleOpenEvent(src, map[string]any{
		"open": map[string]any{
			"capabilities": []any{
				map[string]any{"code": float64(64), "value": "zz"},
				map[string]any{"code": float64(71), "value": "0001"},
			},
		},
	})

	// 3. Structured sent OPEN with truncated bytes and JSON sent OPEN with invalid cap 71 hex.
	gp.handleStructuredSentOpen(src, &bgptypes.RawMessage{RawBytes: []byte{0x04}})
	gp.handleSentOpenEvent(src, map[string]any{
		"open": map[string]any{
			"capabilities": []any{
				map[string]any{"code": float64(71), "value": "zz"},
			},
		},
	})

	q.Flush()

	out := logs.String()
	assert.Contains(t, out, "level=WARN")
	assert.Contains(t, out, "code="+codeDoctorBGPGRCapabilityDecode)
	assert.Contains(t, out, "ze show bgp peer | limit peer 192.0.2.77 | extensive")
	assert.Contains(t, out, "report=queued")

	pub.mu.Lock()
	raises := append([]sdk.Issue(nil), pub.raises...)
	pub.mu.Unlock()
	// 5 distinct kinds across the calls above, with the duplicate structured OPEN suppressed by rate limit.
	require.GreaterOrEqual(t, len(raises), 4, "expected rate-limited doctor raises for undecodable GR/LLGR capabilities")
	for _, issue := range raises {
		assert.Equal(t, codeDoctorBGPGRCapabilityDecode, issue.Code)
		assert.Equal(t, rpc.ReportError, issue.Severity)
		assert.Equal(t, "ze show bgp peer | limit peer 192.0.2.77 | extensive", issue.Fix)
	}
}

// TestGRWriteOutReturnsErrorAndExitOne verifies that RunDecodeMode and
// RunCLIDecode (GR and LLGR, JSON and text) return exit code 1 when writing
// decoded output fails.
//
// VALIDATES: AC-3 (gr.go writeOut/RunDecodeMode/runCLIDecodeGR and gr_llgr.go runCLIDecodeLLGR).
// PREVENTS: broken stdout pipes exiting 0 with truncated or blank decode output.
func TestGRWriteOutReturnsErrorAndExitOne(t *testing.T) {
	t.Parallel()
	fw := grFailWriter{err: errors.New("broken pipe")}

	t.Run("decode_mode_gr", func(t *testing.T) {
		t.Parallel()
		code := RunDecodeMode(strings.NewReader("decode capability 64 007800010100\n"), fw)
		assert.Equal(t, 1, code)
	})
	t.Run("decode_mode_llgr", func(t *testing.T) {
		t.Parallel()
		code := RunDecodeMode(strings.NewReader("decode capability 71 00010180000e10\n"), fw)
		assert.Equal(t, 1, code)
	})
	t.Run("cli_decode_gr_json", func(t *testing.T) {
		t.Parallel()
		var stderr bytes.Buffer
		code := RunCLIDecode("007800010100", false, fw, &stderr)
		assert.Equal(t, 1, code)
	})
	t.Run("cli_decode_gr_text", func(t *testing.T) {
		t.Parallel()
		var stderr bytes.Buffer
		code := RunCLIDecode("007800010100", true, fw, &stderr)
		assert.Equal(t, 1, code)
	})
	t.Run("cli_decode_llgr_json", func(t *testing.T) {
		t.Parallel()
		var stderr bytes.Buffer
		code := RunCLIDecode("00010180000e10", false, fw, &stderr)
		assert.Equal(t, 1, code)
	})
	t.Run("cli_decode_llgr_text", func(t *testing.T) {
		t.Parallel()
		var stderr bytes.Buffer
		code := RunCLIDecode("00010180000e10", true, fw, &stderr)
		assert.Equal(t, 1, code)
	})
}
