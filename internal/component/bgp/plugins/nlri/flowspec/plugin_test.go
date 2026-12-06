package flowspec

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/nlri/flowspec"
	"github.com/ze-software/ze/internal/core/family"
)

// TestFlowSpecUnknownComponentJSON keeps caller-supplied component codes out
// of the bounded key dispatcher and preserves the numeric empty-array output.
func TestFlowSpecUnknownComponentJSON(t *testing.T) {
	t.Parallel()
	fs := flowspec.NewFlowSpec(IPv4FlowSpec)
	if err := fs.AddComponent(flowspec.NewFlowNumericComponent(flowspec.FlowComponentType(99), nil)); err != nil {
		t.Fatal(err)
	}
	if err := fs.AddComponent(flowspec.NewFlowDestPortComponent(80)); err != nil {
		t.Fatal(err)
	}
	const want = `{"destination-port":[["=80"]],"type-99":[]}`
	if got := string(fs.AppendJSON(nil)); got != want {
		t.Fatalf("AppendJSON = %s, want %s", got, want)
	}
	key, values := componentToJSON(fs.Components()[0], false)
	if key != "type-99" {
		t.Fatalf("unknown component key = %q, want type-99", key)
	}
	if values == nil {
		t.Fatal("unknown component values must render as an empty array, not null")
	}
	if len(values) != 0 {
		t.Fatalf("unknown component values = %v, want empty", values)
	}
}

// TestFlowSpecOperatorRenderingMasksFraming checks that both text renderers
// project comparison bits, retaining their equality fallback for an unnamed combination.
func TestFlowSpecOperatorRenderingMasksFraming(t *testing.T) {
	t.Parallel()
	comp := flowspec.NewFlowNumericComponent(flowspec.FlowDestPort, []flowspec.FlowMatch{
		{Op: flowspec.FlowOpEnd | flowspec.FlowOpAnd | flowspec.FlowOpLenMask | flowspec.FlowOpGreater | flowspec.FlowOpEqual, Value: 80},
		{Op: flowspec.FlowOpEnd | flowspec.FlowOpLenMask | flowspec.FlowOpLess | flowspec.FlowOpGreater | flowspec.FlowOpEqual, Value: 443},
	})
	if got := comp.String(); got != "destination-port >=80 =443" {
		t.Fatalf("component text = %q, want destination-port >=80 =443", got)
	}
	fs := flowspec.NewFlowSpec(IPv4FlowSpec)
	if err := fs.AddComponent(comp); err != nil {
		t.Fatal(err)
	}
	const want = `{"destination-port":[[">=80"],["=443"]]}`
	if got := string(fs.AppendJSON(nil)); got != want {
		t.Fatalf("AppendJSON = %s, want %s", got, want)
	}
}

// TestRunFlowSpecDecode verifies decode mode protocol handling.
//
// VALIDATES: Plugin correctly parses decode requests and returns JSON.
// PREVENTS: Decode mode protocol errors, malformed JSON output.
func TestRunFlowSpecDecode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		wantJSON bool
		contains []string // Substrings that should be in the JSON output
	}{
		{
			name:     "destination_prefix_ipv4",
			input:    "decode nlri ipv4/flow 0501180a0000\n",
			wantJSON: true,
			contains: []string{"destination-ipv4", "10.0.0.0/24"},
		},
		{
			name:     "destination_with_protocol",
			input:    "decode nlri ipv4/flow 0801180a0000038106\n",
			wantJSON: true,
			contains: []string{"destination-ipv4", "10.0.0.0/24", "protocol", "=tcp"},
		},
		{
			name:     "invalid_family",
			input:    "decode nlri ipv4/unicast 180a0000\n",
			wantJSON: false,
		},
		{
			name:     "invalid_hex",
			input:    "decode nlri ipv4/flow ZZZZ\n",
			wantJSON: false,
		},
		{
			name:     "malformed_request",
			input:    "decode capability 73 abcd\n",
			wantJSON: false,
		},
		{
			name:     "empty_line",
			input:    "\n",
			wantJSON: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			input := strings.NewReader(tt.input)
			output := &bytes.Buffer{}

			exitCode := RunFlowSpecDecode(input, output)
			assert.Equal(t, 0, exitCode)

			result := output.String()
			if tt.wantJSON {
				require.True(t, strings.HasPrefix(result, "decoded json "),
					"expected 'decoded json' prefix, got: %s", result)

				for _, substr := range tt.contains {
					assert.Contains(t, result, substr)
				}
			} else if result != "" {
				assert.Contains(t, result, "decoded unknown")
			}
		})
	}
}

// TestIsValidFlowSpecFamily verifies family validation.
//
// VALIDATES: Only FlowSpec families are accepted.
// PREVENTS: Non-FlowSpec families being processed.
func TestIsValidFlowSpecFamily(t *testing.T) {
	t.Parallel()
	tests := []struct {
		family string
		valid  bool
	}{
		{"ipv4/flow", true},
		{"ipv6/flow", true},
		{"ipv4/flow-vpn", true},
		{"ipv6/flow-vpn", true},
		{"IPV4/FLOW", false}, // Case sensitive - will be lowercased in RunFlowSpecDecode
		{"ipv4/unicast", false},
		{"l2vpn/evpn", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.family, func(t *testing.T) {
			t.Parallel()
			got := isValidFlowSpecFamily(tt.family)
			assert.Equal(t, tt.valid, got)
		})
	}
}

// TestFlowSpecFamilies verifies the list of decodable families.
//
// VALIDATES: All FlowSpec families are listed.
// PREVENTS: Missing family declarations.
func TestFlowSpecFamilies(t *testing.T) {
	t.Parallel()
	families := flowSpecFamilies()
	assert.Len(t, families, 4)
	assert.Contains(t, families, "ipv4/flow")
	assert.Contains(t, families, "ipv6/flow")
	assert.Contains(t, families, "ipv4/flow-vpn")
	assert.Contains(t, families, "ipv6/flow-vpn")
}

// TestFlowSpecDecodeBoundary verifies boundary conditions.
//
// VALIDATES: Plugin handles edge cases correctly per RFC 8955.
// PREVENTS: Crashes on malformed input, incorrect boundary handling.
// BOUNDARY: Component type 0 (invalid), 13 (last valid), 14+ (invalid).
func TestFlowSpecDecodeBoundary(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		wantJSON bool
		contains []string
	}{
		{
			// Component type 0 is invalid (RFC 8955 Section 4.2.2 starts at type 1)
			name:     "invalid_component_type_0",
			input:    "decode nlri ipv4/flow 020006\n",
			wantJSON: false,
		},
		{
			// Component type 14 is invalid (RFC 8955 defines 1-13)
			name:     "invalid_component_type_14",
			input:    "decode nlri ipv4/flow 020e06\n",
			wantJSON: false,
		},
		{
			// Truncated: length says 5 bytes but only 3 provided
			name:     "truncated_data",
			input:    "decode nlri ipv4/flow 0501180a\n",
			wantJSON: false,
		},
		{
			// Empty NLRI (length=0) - valid but has no components
			// Output is just {} since family is not included (already in JSON path)
			name:     "empty_nlri",
			input:    "decode nlri ipv4/flow 00\n",
			wantJSON: true,
			contains: []string{}, // Empty FlowSpec produces empty object
		},
		{
			// Valid: Component type 13 (Flow Label - last valid, IPv6 only)
			// RFC 8955 Section 4.2.1.1: len=2 means 4 bytes (1<<2), op bits [e=1][a=0][len=10][0][lt=0][gt=0][eq=1] = 0xa1
			// Format: total_len=06, type=0d, op=a1 (end, len=4bytes, eq), value=00012345 (4 bytes)
			name:     "valid_component_type_13_flow_label",
			input:    "decode nlri ipv6/flow 060da100012345\n",
			wantJSON: true,
			contains: []string{"flow-label"},
		},
		{
			// Valid: DSCP component (type 11) with boundary value 63 (max 6-bit)
			name:     "dscp_max_value_63",
			input:    "decode nlri ipv4/flow 030b813f\n",
			wantJSON: true,
			contains: []string{"dscp", "63"},
		},
		{
			// Valid: Port component with max port 65535
			name:     "port_max_value_65535",
			input:    "decode nlri ipv4/flow 040491ffff\n",
			wantJSON: true,
			contains: []string{"port", "65535"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			input := strings.NewReader(tt.input)
			output := &bytes.Buffer{}

			exitCode := RunFlowSpecDecode(input, output)
			assert.Equal(t, 0, exitCode)

			result := output.String()
			if tt.wantJSON {
				require.True(t, strings.HasPrefix(result, "decoded json "),
					"expected 'decoded json' prefix, got: %s", result)

				for _, substr := range tt.contains {
					assert.Contains(t, result, substr)
				}
			} else if result != "" {
				assert.Contains(t, result, "decoded unknown")
			}
		})
	}
}

// TestFlowSpecVPNDecode verifies FlowSpec VPN (SAFI 134) decoding.
//
// VALIDATES: VPN variants correctly parse RD + FlowSpec components per RFC 8955 Section 8.
// PREVENTS: RD corruption, VPN/non-VPN confusion.
func TestFlowSpecVPNDecode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		wantJSON bool
		contains []string
	}{
		{
			// IPv4 FlowSpec VPN: RD type 0 (100:100) + destination-ipv4 10.0.0.0/24
			// Wire: len=13, RD(8 bytes: 0000 0064 00000064), type=01, preflen=24, prefix=0a0000
			name:     "ipv4_flowspec_vpn_basic",
			input:    "decode nlri ipv4/flow-vpn 0d0000006400000064" + "01180a0000\n",
			wantJSON: true,
			contains: []string{"destination-ipv4", "10.0.0.0/24", "rd", "0:100:100"},
		},
		{
			// IPv6 FlowSpec VPN: RD type 1 (10.0.0.1:200) + destination-ipv6 2001:db8::/32
			// Wire format (RFC 8955 Section 8): len + RD(8) + components
			// len=0f (15 = 8 RD + 7 component), RD=0001 0a000001 00c8, type=01, preflen=20(32), offset=00, prefix=20010db8
			name:     "ipv6_flowspec_vpn_basic",
			input:    "decode nlri ipv6/flow-vpn 0f00010a00000100c8" + "012000" + "20010db8\n",
			wantJSON: true,
			contains: []string{"destination-ipv6", "2001:db8::/32", "rd", "1:10.0.0.1:200"},
		},
		{
			// FlowSpec VPN with multiple components: RD + dest + protocol
			// len=16 (8 RD + 5 dest + 3 protocol), RD type 0 (100:100)
			name:     "ipv4_flowspec_vpn_multi_component",
			input:    "decode nlri ipv4/flow-vpn 100000006400000064" + "01180a0000" + "038106\n",
			wantJSON: true,
			contains: []string{"destination-ipv4", "protocol", "10.0.0.0/24", "rd"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			input := strings.NewReader(tt.input)
			output := &bytes.Buffer{}

			exitCode := RunFlowSpecDecode(input, output)
			assert.Equal(t, 0, exitCode)

			result := output.String()
			if tt.wantJSON {
				require.True(t, strings.HasPrefix(result, "decoded json "),
					"expected 'decoded json' prefix, got: %s", result)

				for _, substr := range tt.contains {
					assert.Contains(t, result, substr, "missing expected substring in: %s", result)
				}
			} else if result != "" {
				assert.Contains(t, result, "decoded unknown")
			}
		})
	}
}

// TestEncodeDecodeViaRunFlowSpecDecode verifies encode and decode commands
// through the RunFlowSpecDecode protocol handler.
//
// VALIDATES: RunFlowSpecDecode handles encode and decode requests correctly.
// PREVENTS: Regression in the stdin/stdout decode protocol used by ze bgp decode.
func TestEncodeDecodeViaRunFlowSpecDecode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		input        string
		wantPrefix   string
		wantContains string
	}{
		{
			name:         "encode_destination",
			input:        "encode nlri ipv4/flow destination-ipv4 10.0.0.0/24\n",
			wantPrefix:   "encoded hex ",
			wantContains: "0A0000",
		},
		{
			// The whole type 1 component: type byte, prefix length, prefix bytes.
			name:         "encode_destination_ipv4_component",
			input:        "encode nlri ipv4/flow destination-ipv4 10.0.0.0/24\n",
			wantPrefix:   "encoded hex ",
			wantContains: "01180A0000",
		},
		{
			// The whole type 2 component: type byte, prefix length, prefix bytes.
			name:         "encode_source_ipv4_component",
			input:        "encode nlri ipv4/flow source-ipv4 10.0.0.0/24\n",
			wantPrefix:   "encoded hex ",
			wantContains: "02180A0000",
		},
		{
			name:         "decode_destination",
			input:        "decode nlri ipv4/flow 0501180a0000\n",
			wantPrefix:   "decoded json ",
			wantContains: "10.0.0.0/24",
		},
		{
			name:         "encode_invalid_family",
			input:        "encode nlri ipv4/unicast destination-ipv4 10.0.0.0/24\n",
			wantPrefix:   "encoded error ",
			wantContains: "invalid family",
		},
		{
			name:         "decode_invalid_family",
			input:        "decode nlri ipv4/unicast 180a0000\n",
			wantPrefix:   "decoded unknown",
			wantContains: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			input := strings.NewReader(tt.input)
			output := &bytes.Buffer{}

			exitCode := RunFlowSpecDecode(input, output)
			assert.Equal(t, 0, exitCode)

			result := strings.TrimSpace(output.String())
			require.NotEmpty(t, result, "no response from RunFlowSpecDecode")
			assert.True(t, strings.HasPrefix(result, tt.wantPrefix),
				"expected prefix %q, got: %s", tt.wantPrefix, result)

			if tt.wantContains != "" {
				assert.Contains(t, result, tt.wantContains)
			}
		})
	}
}

// TestRunFlowSpecDecodeTextFormat verifies text format support.
//
// VALIDATES: Plugin returns human-readable text for decode text requests.
// PREVENTS: Missing text format support in plugin protocol.
func TestRunFlowSpecDecodeTextFormat(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		input        string
		wantContains []string
		wantUnknown  bool
	}{
		{
			name:         "text_destination_prefix",
			input:        "decode text nlri ipv4/flow 0501180a0000\n",
			wantContains: []string{"decoded text", "destination-ipv4", "10.0.0.0/24"},
		},
		{
			name:         "text_destination_with_protocol",
			input:        "decode text nlri ipv4/flow 0801180a0000038106\n",
			wantContains: []string{"decoded text", "destination-ipv4", "10.0.0.0/24", "protocol", "tcp"},
		},
		{
			name:         "json_explicit_format",
			input:        "decode json nlri ipv4/flow 0501180a0000\n",
			wantContains: []string{"decoded json", "destination-ipv4", "10.0.0.0/24"},
		},
		{
			name:         "default_json_format",
			input:        "decode nlri ipv4/flow 0501180a0000\n",
			wantContains: []string{"decoded json", "destination-ipv4", "10.0.0.0/24"},
		},
		{
			name:        "text_invalid_family",
			input:       "decode text nlri ipv4/unicast 180a0000\n",
			wantUnknown: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			input := strings.NewReader(tt.input)
			output := &bytes.Buffer{}

			exitCode := RunFlowSpecDecode(input, output)
			assert.Equal(t, 0, exitCode)

			result := output.String()

			if tt.wantUnknown {
				assert.Contains(t, result, "decoded unknown")
				return
			}

			for _, substr := range tt.wantContains {
				assert.Contains(t, result, substr)
			}
		})
	}
}

// TestEncodeJSONFormat verifies JSON input for encode.
//
// VALIDATES: Plugin accepts JSON input and encodes to wire bytes.
// PREVENTS: Missing JSON encode support, breaking round-trip encode/decode.
// TestEncodeFlowSpecProtocolOperatorEquivalence verifies `protocol =N` and
// `protocol N` (and the name form) encode identically: the '=' equality operator
// is accepted and is a no-op for the equality-only protocol component.
func TestEncodeFlowSpecProtocolOperatorEquivalence(t *testing.T) {
	t.Parallel()
	bare, err := EncodeFlowSpecComponents(IPv4FlowSpec, []string{"destination-ipv4", "10.0.0.0/24", "protocol", "6"})
	require.NoError(t, err)

	for _, form := range []string{"=6", "=tcp", "tcp"} {
		got, err := EncodeFlowSpecComponents(IPv4FlowSpec, []string{"destination-ipv4", "10.0.0.0/24", "protocol", form})
		require.NoError(t, err, "protocol %s", form)
		assert.Equal(t, bare, got, "protocol %s must encode identically to bare 6", form)
	}
}

// TestEncodeFlowSpecRepeatedKeywordIsOneComponent verifies the operator-facing text
// form of an OR of AND groups reaches the wire as one component.
//
// VALIDATES: EncodeFlowSpecComponents (plugin_encode_text.go) parses each repeated
// keyword into its own component and hands both to FlowSpec.AddComponent, which joins
// them (core types.go). "port >80&<100 port >443&<500" therefore emits one Type 4
// component, and ze parses back what it emitted.
//
// PREVENTS: the malformed two-Type-4 NLRI ze announced for this command before the
// join existed. RFC 8955 Section 4.2 allows a component type exactly once.
func TestEncodeFlowSpecRepeatedKeywordIsOneComponent(t *testing.T) {
	t.Parallel()

	// (>80 AND <100) OR (>443 AND <500).
	wire, err := EncodeFlowSpecComponents(IPv4FlowSpec, []string{"port", ">80&<100", "port", ">443&<500"})
	require.NoError(t, err)

	want := []byte{0x0b, 0x04, 0x02, 0x50, 0x44, 0x64, 0x12, 0x01, 0xbb, 0xd4, 0x01, 0xf4}
	assert.Equal(t, want, wire)

	// Both OR groups survive the join: the decoded JSON keeps them as two groups under
	// one key, which is the round-trip form the JSON encoder reads back.
	parsed, err := flowspec.ParseFlowSpec(IPv4FlowSpec, wire)
	require.NoError(t, err)
	require.Len(t, parsed.Components(), 1)
	decoded := flowSpecToJSON(parsed, "ipv4/flow", nil)
	assert.Equal(t, [][]string{{">80", "<100"}, {">443", "<500"}}, decoded["port"])
}

// TestEncodeFlowSpecVPNRDAnywhereInTheArguments verifies the rd pair is removed from
// the argument list wherever the operator wrote it.
//
// VALIDATES: parseRDFromArgs (plugin_encode_text.go) returns the arguments with the
// matched "rd <value>" pair cut out, so the component walk that follows sees every
// other argument and never meets the rd keyword.
//
// PREVENTS: an rd written after a component consuming that component's two arguments
// instead of its own, which dropped the component and then reached the component walk
// with an rd it turned into a nil component.
func TestEncodeFlowSpecVPNRDAnywhereInTheArguments(t *testing.T) {
	t.Parallel()

	leading, err := EncodeFlowSpecComponents(IPv4FlowSpecVPN, []string{"rd", "100:1", "destination-ipv4", "10.0.0.0/24"})
	require.NoError(t, err)

	trailing, err := EncodeFlowSpecComponents(IPv4FlowSpecVPN, []string{"destination-ipv4", "10.0.0.0/24", "rd", "100:1"})
	require.NoError(t, err)

	assert.Equal(t, leading, trailing, "rd position must not change the NLRI")

	// An rd on a family that carries no Route Distinguisher is refused rather than
	// ignored.
	_, err = EncodeFlowSpecComponents(IPv4FlowSpec, []string{"rd", "100:1", "destination-ipv4", "10.0.0.0/24"})
	require.ErrorIs(t, err, errRdOnlyForVpnFamily)
}

func TestEncodeJSONFormat(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		input       string
		wantHex     string // Expected hex in output (substring)
		wantError   bool
		errorSubstr string
	}{
		{
			name:    "json_destination_prefix",
			input:   `encode json nlri ipv4/flow {"destination-ipv4":[["10.0.0.0/24/0"]]}` + "\n",
			wantHex: "0A0000", // 10.0.0.0 in hex
		},
		{
			name:    "json_destination_with_protocol",
			input:   `encode json nlri ipv4/flow {"destination-ipv4":[["10.0.0.0/24/0"]],"protocol":[["=tcp"]]}` + "\n",
			wantHex: "0A0000", // Contains destination
		},
		{
			name:    "text_explicit_format",
			input:   "encode text nlri ipv4/flow destination-ipv4 10.0.0.0/24\n",
			wantHex: "0A0000",
		},
		{
			name:    "default_text_format",
			input:   "encode nlri ipv4/flow destination-ipv4 10.0.0.0/24\n",
			wantHex: "0A0000",
		},
		{
			name:        "json_invalid_json",
			input:       `encode json nlri ipv4/flow {invalid}` + "\n",
			wantError:   true,
			errorSubstr: "invalid",
		},
		{
			name:        "json_invalid_family",
			input:       `encode json nlri ipv4/unicast {"foo":"bar"}` + "\n",
			wantError:   true,
			errorSubstr: "invalid family",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			input := strings.NewReader(tt.input)
			output := &bytes.Buffer{}

			exitCode := RunFlowSpecDecode(input, output)
			assert.Equal(t, 0, exitCode)

			result := output.String()

			if tt.wantError {
				assert.Contains(t, result, "encoded error")
				if tt.errorSubstr != "" {
					assert.Contains(t, result, tt.errorSubstr)
				}
				return
			}

			assert.Contains(t, result, "encoded hex")
			assert.Contains(t, result, tt.wantHex)
		})
	}
}

// TestEncodeJSONRoundTrip verifies decode→encode round-trip via JSON.
//
// VALIDATES: Decode output can be used as encode input, producing same wire bytes.
// PREVENTS: Format mismatch between decode JSON output and encode JSON input.
func TestEncodeJSONRoundTrip(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		family string
		text   string // Text input to encode initially
	}{
		{
			name:   "destination_only",
			family: "ipv4/flow",
			text:   "destination-ipv4 10.0.0.0/24",
		},
		{
			name:   "destination_with_protocol",
			family: "ipv4/flow",
			text:   "destination-ipv4 192.168.1.0/24 protocol 6",
		},
		{
			name:   "source_with_port",
			family: "ipv4/flow",
			text:   "source-ipv4 10.0.0.0/8 destination-port =80",
		},
		{
			name:   "multiple_protocols_or",
			family: "ipv4/flow",
			text:   "protocol 6 17", // TCP OR UDP - must round-trip correctly
		},
		{
			name:   "multiple_ports",
			family: "ipv4/flow",
			// 80 OR 443 OR 8080: successive values under one keyword are OR.
			text: "destination-port =80 =443 =8080",
		},
		{
			name:   "ipv6_destination",
			family: "ipv6/flow",
			text:   "destination-ipv6 2001:db8::/32",
		},
		// Complex OR-of-AND groups
		{
			name:   "or_of_and_port_range",
			family: "ipv4/flow",
			text:   "port >80&<100 >443&<500", // (>80 AND <100) OR (>443 AND <500)
		},
		// VPN families
		{
			name:   "vpn_ipv4_destination",
			family: "ipv4/flow-vpn",
			text:   "rd 100:1 destination-ipv4 10.0.0.0/24",
		},
		{
			name:   "vpn_ipv6_destination",
			family: "ipv6/flow-vpn",
			text:   "rd 100:1 destination-ipv6 2001:db8::/32",
		},
		// TCP flags
		{
			name:   "tcp_flags_syn",
			family: "ipv4/flow",
			text:   "tcp-flags =syn",
		},
		{
			name:   "tcp_flags_multiple",
			family: "ipv4/flow",
			text:   "tcp-flags =syn =ack",
		},
		{
			// (SYN AND NOT ACK) OR RST: the JSON AND group must come back as
			// "&"-led terms, not as alternatives.
			name:   "tcp_flags_and_group",
			family: "ipv4/flow",
			text:   "tcp-flags =syn &!ack =rst",
		},
		// Fragment
		{
			name:   "fragment_flags",
			family: "ipv4/flow",
			text:   "fragment =is-fragment",
		},
		// ICMP
		{
			name:   "icmp_type",
			family: "ipv4/flow",
			text:   "icmp-type =8",
		},
		{
			name:   "icmp_code",
			family: "ipv4/flow",
			text:   "icmp-code =0",
		},
		// DSCP
		{
			name:   "dscp_value",
			family: "ipv4/flow",
			text:   "dscp =46",
		},
		// Packet length
		{
			name:   "packet_length",
			family: "ipv4/flow",
			text:   "packet-length >=64&<=1500",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// Step 1: Encode text → hex
			encodeTextInput := fmt.Sprintf("encode nlri %s %s\n", tt.family, tt.text)
			encodeTextOutput := &bytes.Buffer{}
			RunFlowSpecDecode(strings.NewReader(encodeTextInput), encodeTextOutput)

			encodeResult := encodeTextOutput.String()
			require.Contains(t, encodeResult, "encoded hex ", "text encode should succeed")

			// Extract hex from "encoded hex XXXX"
			hex1 := strings.TrimSpace(strings.TrimPrefix(encodeResult, "encoded hex "))

			// Step 2: Decode hex → JSON
			decodeInput := fmt.Sprintf("decode nlri %s %s\n", tt.family, hex1)
			decodeOutput := &bytes.Buffer{}
			RunFlowSpecDecode(strings.NewReader(decodeInput), decodeOutput)

			decodeResult := decodeOutput.String()
			require.Contains(t, decodeResult, "decoded json ", "decode should succeed")

			// Extract JSON from "decoded json {...}"
			jsonStr := strings.TrimSpace(strings.TrimPrefix(decodeResult, "decoded json "))

			// Step 3: Encode JSON → hex
			encodeJSONInput := fmt.Sprintf("encode json nlri %s %s\n", tt.family, jsonStr)
			encodeJSONOutput := &bytes.Buffer{}
			RunFlowSpecDecode(strings.NewReader(encodeJSONInput), encodeJSONOutput)

			encodeJSONResult := encodeJSONOutput.String()
			require.Contains(t, encodeJSONResult, "encoded hex ", "JSON encode should succeed")

			// Extract hex from result
			hex2 := strings.TrimSpace(strings.TrimPrefix(encodeJSONResult, "encoded hex "))

			// Step 4: Verify hex matches
			assert.Equal(t, hex1, hex2, "round-trip hex should match: text→hex→json→hex")
		})
	}
}

// TestRunCLIDecode verifies CLI decode mode.
//
// VALIDATES: RunCLIDecode decodes hex and outputs JSON/text correctly.
// PREVENTS: CLI mode regression.
func TestRunCLIDecode(t *testing.T) {
	t.Parallel()
	// Valid FlowSpec NLRI: destination-ipv4 10.0.0.0/24
	validHex := "0501180A0000"

	tests := []struct {
		name       string
		hex        string
		family     string
		textOutput bool
		wantCode   int
		wantOut    string
		wantErr    string
	}{
		{
			name:       "valid_json",
			hex:        validHex,
			family:     "ipv4/flow",
			textOutput: false,
			wantCode:   0,
			wantOut:    "destination-ipv4",
		},
		{
			name:       "valid_text",
			hex:        validHex,
			family:     "ipv4/flow",
			textOutput: true,
			wantCode:   0,
			wantOut:    "destination-ipv4",
		},
		{
			name:       "invalid_hex",
			hex:        "ZZZZ",
			family:     "ipv4/flow",
			textOutput: false,
			wantCode:   1,
			wantErr:    "invalid hex",
		},
		{
			name:       "invalid_family",
			hex:        validHex,
			family:     "invalid/family",
			textOutput: false,
			wantCode:   1,
			wantErr:    "invalid family",
		},
		{
			name:       "empty_hex",
			hex:        "",
			family:     "ipv4/flow",
			textOutput: false,
			wantCode:   1,
			wantErr:    "no valid FlowSpec",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out, errOut bytes.Buffer
			code := RunCLIDecode(tt.hex, tt.family, tt.textOutput, &out, &errOut)
			assert.Equal(t, tt.wantCode, code)
			if tt.wantOut != "" {
				assert.Contains(t, out.String(), tt.wantOut)
			}
			if tt.wantErr != "" {
				assert.Contains(t, errOut.String(), tt.wantErr)
			}
		})
	}
}

// TestIPv6FlowSpecNegotiatesMultiprotocolCapability verifies RFC 8956 Section 2:
// an implementation advertising IPv6 Flow Specification negotiates the
// (AFI=2, SAFI=133) Multiprotocol Extension capability.
//
// The flowspec plugin declares "ipv6/flow" as a decode family (register.go);
// OPEN negotiation (internal/component/bgp/reactor/session_negotiate.go sendOpen)
// resolves each declared decode family via family.LookupFamily and emits a
// capability.Multiprotocol{AFI, SAFI} for it. This test pins the declared family
// through that mapping to the Multiprotocol (Code 1) capability with AFI 2 / SAFI 133
// that negotiation produces.
//
// VALIDATES: ipv6/flow yields an (AFI 2, SAFI 133) Multiprotocol capability.
// PREVENTS: IPv6 FlowSpec silently omitted from the OPEN capability set; the
// negotiated pair drifting from the RFC-mandated (AFI 2, SAFI 133).
func TestIPv6FlowSpecNegotiatesMultiprotocolCapability(t *testing.T) {
	t.Parallel()

	// The flowspec plugin advertises ipv6/flow as a decode family (register.go),
	// which is what OPEN negotiation offers as a Multiprotocol capability.
	reg := registry.Lookup("bgp-nlri-flowspec")
	require.NotNil(t, reg, "flowspec plugin must be registered")
	require.Contains(t, reg.Families, "ipv6/flow",
		"flowspec must advertise ipv6/flow so OPEN negotiation offers it")

	// sendOpen resolves the declared family string, exactly as negotiation does.
	fam, ok := family.LookupFamily("ipv6/flow")
	require.True(t, ok, "ipv6/flow must resolve to a registered family")

	// RFC 8956 Section 2: the pair carried in the Multiprotocol capability MUST be
	// (AFI=2, SAFI=133) for IPv6 Flow Specification rules.
	// RFC requirement: RFC8956-2-1 positive -- the flowspec plugin registers ipv6/flow, the family resolves to (AFI 2, SAFI 133), and the Multiprotocol capability built from it is Code 1 with AFI 2 and SAFI 133; OPEN itself is not run (§2)
	mp := &capability.Multiprotocol{AFI: fam.AFI, SAFI: fam.SAFI}
	assert.Equal(t, capability.CodeMultiprotocol, mp.Code(), "must be a Multiprotocol capability (Code 1)")
	assert.Equal(t, capability.AFI(2), mp.AFI, "IPv6 FlowSpec MP capability AFI must be 2")
	assert.Equal(t, capability.SAFI(133), mp.SAFI, "IPv6 FlowSpec MP capability SAFI must be 133")
}

// TestIPv4FlowSpecNegotiatesMultiprotocolCapability verifies RFC 5575 Section 4:
// an implementation advertising IPv4 Flow Specification negotiates the
// (AFI=1, SAFI=133) Multiprotocol Extension (Code 1) capability.
//
// This is the IPv4 sibling of TestIPv6FlowSpecNegotiatesMultiprotocolCapability.
// The flowspec plugin declares "ipv4/flow" as a decode family (register.go);
// OPEN negotiation (internal/component/bgp/reactor/session_negotiate.go sendOpen)
// resolves each declared decode family via family.LookupFamily and emits a
// capability.Multiprotocol{AFI, SAFI} for it. This test pins the declared family
// through that mapping to the Multiprotocol (Code 1) capability with AFI 1 / SAFI 133.
//
// VALIDATES: ipv4/flow yields an (AFI 1, SAFI 133) Multiprotocol capability.
// PREVENTS: IPv4 FlowSpec silently omitted from the OPEN capability set; the
// negotiated pair drifting from the RFC-mandated (AFI 1, SAFI 133).
func TestIPv4FlowSpecNegotiatesMultiprotocolCapability(t *testing.T) {
	t.Parallel()

	// The flowspec plugin advertises ipv4/flow as a decode family (register.go),
	// which is what OPEN negotiation offers as a Multiprotocol capability.
	reg := registry.Lookup("bgp-nlri-flowspec")
	require.NotNil(t, reg, "flowspec plugin must be registered")
	require.Contains(t, reg.Families, "ipv4/flow",
		"flowspec must advertise ipv4/flow so OPEN negotiation offers it")

	// sendOpen resolves the declared family string, exactly as negotiation does.
	fam, ok := family.LookupFamily("ipv4/flow")
	require.True(t, ok, "ipv4/flow must resolve to a registered family")

	// RFC 5575 Section 4: the pair carried in the Multiprotocol capability MUST be
	// (AFI=1, SAFI=133) for IPv4 Flow Specification rules.
	// RFC requirement: RFC5575-4-1 positive -- ipv4/flow negotiates the (AFI 1, SAFI 133) Multiprotocol capability (§4)
	// RFC requirement: RFC8955-4-1 positive -- FlowSpec exchange negotiates the Multiprotocol Extension (Code 1) capability (§4)
	// RFC requirement: RFC8955-4-2 positive -- IPv4 FlowSpec negotiates the (AFI 1, SAFI 133) pair (§4)
	mp := &capability.Multiprotocol{AFI: fam.AFI, SAFI: fam.SAFI}
	assert.Equal(t, capability.CodeMultiprotocol, mp.Code(), "must be a Multiprotocol capability (Code 1)")
	assert.Equal(t, capability.AFI(1), mp.AFI, "IPv4 FlowSpec MP capability AFI must be 1")
	assert.Equal(t, capability.SAFI(133), mp.SAFI, "IPv4 FlowSpec MP capability SAFI must be 133")
}

// TestFlowSpecDecodeSurfacesParseCause verifies that DecodeNLRIHex and
// RunCLIDecode surface the underlying FlowSpec / FlowSpec-VPN parse error while
// preserving errNoValidFlowspecDecoded, and that the stdin/stdout decode
// protocol still writes "decoded unknown".
//
// VALIDATES: AC-3 (plugin_decode.go decodeFlowSpecNLRI, plugin.go DecodeNLRIHex/RunCLIDecode, plugin_protocol.go).
// PREVENTS: FlowSpec parse causes disappearing behind a generic error with no detail.
func TestFlowSpecDecodeSurfacesParseCause(t *testing.T) {
	t.Parallel()

	t.Run("ipv4_flow_wraps_parse_cause", func(t *testing.T) {
		t.Parallel()
		// Length octet 0x05 declares 5 bytes of components, but only 1 byte follows.
		_, err := DecodeNLRIHex("ipv4/flow", "0501", false, false)
		require.Error(t, err)
		assert.True(t, errors.Is(err, errNoValidFlowspecDecoded), "must keep wrapping errNoValidFlowspecDecoded")
		assert.NotEqual(t, errNoValidFlowspecDecoded.Error(), err.Error(), "must include the underlying FlowSpec parse error")
	})

	t.Run("ipv4_flow_vpn_wraps_parse_cause", func(t *testing.T) {
		t.Parallel()
		// Too short to hold length + 8-byte RD.
		_, err := DecodeNLRIHex("ipv4/flow-vpn", "0501", false, false)
		require.Error(t, err)
		assert.True(t, errors.Is(err, errNoValidFlowspecDecoded), "must keep wrapping errNoValidFlowspecDecoded")
		assert.NotEqual(t, errNoValidFlowspecDecoded.Error(), err.Error(), "must include the underlying FlowSpec VPN parse error")
	})

	t.Run("cli_decode_prints_parse_cause", func(t *testing.T) {
		t.Parallel()
		var out, errOut bytes.Buffer
		code := RunCLIDecode("0501", "ipv4/flow", false, &out, &errOut)
		assert.Equal(t, 1, code)
		assert.Contains(t, errOut.String(), "no valid FlowSpec")
		assert.NotEqual(t, "error: no valid FlowSpec decoded\n", errOut.String(), "CLI error must include parse cause")
	})

	t.Run("protocol_preserves_decoded_unknown", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		code := RunFlowSpecDecode(strings.NewReader("decode nlri ipv4/flow 0501\n"), &out)
		assert.Equal(t, 0, code)
		assert.Equal(t, "decoded unknown\n", out.String())
	})
}

// TestDecodeNLRIHexSection verifies that DecodeNLRIHex walks a whole FlowSpec
// NLRI section, returning a single object for one rule, a slice for multiple
// packed rules (including VPN and ADD-PATH Path Identifiers), and an error for
// an empty section or malformed trailing octets.
//
// VALIDATES: AC-8 (flowspec/plugin.go & plugin_decode.go multi-NLRI section walk and trailing-byte refusal).
// PREVENTS: silently dropping trailing FlowSpec rules or malformed trailing bytes in DecodeNLRIHex.
func TestDecodeNLRIHexSection(t *testing.T) {
	t.Parallel()

	const (
		flowOneHex    = "0501180A0000"
		flowTwoHex    = "050118C0A801"
		flowVPNOneHex = "0D0000FDE90000006401180A0000"
		flowVPNTwoHex = "0D0000FDEA000000C80118C0A801"
	)

	t.Run("single_nlri_returns_object", func(t *testing.T) {
		t.Parallel()
		decoded, err := DecodeNLRIHex("ipv4/flow", flowOneHex, false, false)
		require.NoError(t, err)
		m, ok := decoded.(map[string]any)
		require.True(t, ok, "single NLRI must return map[string]any, got %T", decoded)
		assert.Equal(t, [][]string{{"10.0.0.0/24/0"}}, m["destination-ipv4"])
	})

	t.Run("multi_nlri_decodes_every_rule", func(t *testing.T) {
		t.Parallel()
		decoded, err := DecodeNLRIHex("ipv4/flow", flowOneHex+flowTwoHex, false, false)
		require.NoError(t, err)
		rules, ok := decoded.([]map[string]any)
		require.True(t, ok, "multi NLRI must return []map[string]any, got %T", decoded)
		require.Len(t, rules, 2)
		assert.Equal(t, [][]string{{"10.0.0.0/24/0"}}, rules[0]["destination-ipv4"])
		assert.Equal(t, [][]string{{"192.168.1.0/24/0"}}, rules[1]["destination-ipv4"])
	})

	t.Run("multi_vpn_nlri_decodes_every_rule", func(t *testing.T) {
		t.Parallel()
		decoded, err := DecodeNLRIHex("ipv4/flow-vpn", flowVPNOneHex+flowVPNTwoHex, false, false)
		require.NoError(t, err)
		rules, ok := decoded.([]map[string]any)
		require.True(t, ok, "multi VPN NLRI must return []map[string]any, got %T", decoded)
		require.Len(t, rules, 2)
		assert.Equal(t, "0:65001:100", rules[0]["rd"])
		assert.Equal(t, "0:65002:200", rules[1]["rd"])
	})

	t.Run("multi_nlri_with_addpath_preserves_each_path_id", func(t *testing.T) {
		t.Parallel()
		section := "00000000" + flowOneHex + "00000009" + flowTwoHex
		decoded, err := DecodeNLRIHex("ipv4/flow", section, true, false)
		require.NoError(t, err)
		rules, ok := decoded.([]map[string]any)
		require.True(t, ok, "multi ADD-PATH NLRI must return []map[string]any, got %T", decoded)
		require.Len(t, rules, 2)
		assert.Equal(t, uint32(0), rules[0]["path-id"])
		assert.Equal(t, uint32(9), rules[1]["path-id"])
	})

	t.Run("malformed_trailing_bytes_refused", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name    string
			family  string
			hex     string
			addPath bool
		}{
			{"empty section", "ipv4/flow", "", false},
			{"truncated trailing rule", "ipv4/flow", flowOneHex + "0501", false},
			{"zero-length trailing rule", "ipv4/flow", flowOneHex + "00", false},
			{"unknown component in trailing rule", "ipv4/flow", flowOneHex + "02FF00", false},
			{"truncated trailing VPN rule", "ipv4/flow-vpn", flowVPNOneHex + "0501", false},
			{"truncated ADD-PATH on second rule", "ipv4/flow", "00000001" + flowOneHex + "000001", true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				decoded, err := DecodeNLRIHex(tc.family, tc.hex, tc.addPath, false)
				require.Error(t, err)
				assert.True(t, errors.Is(err, errNoValidFlowspecDecoded))
				assert.Nil(t, decoded)
			})
		}
	})
}
