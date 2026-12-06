package vpls

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// TestRunDecode tests the stdin/stdout decode protocol.
//
// VALIDATES: RunDecode produces "decoded json" with correct fields for valid NLRI.
// PREVENTS: Regression in in-process decode path used by CLI fallback.
func TestRunDecode(t *testing.T) {
	t.Parallel()
	input := "decode nlri l2vpn/vpls 00110000fde9000000640005006400c803e801\n"
	var output bytes.Buffer
	RunDecode(strings.NewReader(input), &output)

	response := output.String()
	if !strings.Contains(response, "decoded json") {
		t.Fatalf("expected 'decoded json' prefix, got: %s", response)
	}
	if !strings.Contains(response, `"rd"`) {
		t.Errorf("missing rd in response: %s", response)
	}
	if !strings.Contains(response, `"ve-id"`) {
		t.Errorf("missing ve-id in response: %s", response)
	}
}

// TestRunDecodeUnknown tests that unrecognized commands produce "decoded unknown".
//
// VALIDATES: RunDecode handles invalid input gracefully.
// PREVENTS: Panic or hang on malformed protocol input.
func TestRunDecodeUnknown(t *testing.T) {
	t.Parallel()
	input := "invalid command\n"
	var output bytes.Buffer
	RunDecode(strings.NewReader(input), &output)

	response := output.String()
	if !strings.Contains(response, "decoded unknown") {
		t.Fatalf("expected 'decoded unknown', got: %s", response)
	}
}

// TestDecodeNLRIHex tests VPLS NLRI hex decoding.
//
// VALIDATES: DecodeNLRIHex produces correct JSON for valid VPLS NLRI.
// PREVENTS: Regression in VPLS decode pipeline (hex→parse→JSON).
func TestDecodeNLRIHex(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		family    string
		hex       string
		wantKey   string
		wantValue any
		wantErr   bool
	}{
		{
			name:      "vpls rd",
			family:    "l2vpn/vpls",
			hex:       "00110000fde9000000640005006400c803e801",
			wantKey:   "rd",
			wantValue: "0:65001:100",
		},
		{
			name:      "vpls ve-id",
			family:    "l2vpn/vpls",
			hex:       "00110000fde9000000640005006400c803e801",
			wantKey:   "ve-id",
			wantValue: float64(5),
		},
		{
			name:      "vpls label-base",
			family:    "l2vpn/vpls",
			hex:       "00110000fde9000000640005006400c803e801",
			wantKey:   "label-base",
			wantValue: float64(16000),
		},
		{
			name:    "unsupported family",
			family:  "ipv4/unicast",
			hex:     "00110000fde9000000640005006400c803e801",
			wantErr: true,
		},
		{
			name:    "invalid hex",
			family:  "l2vpn/vpls",
			hex:     "ZZZZ",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, err := DecodeNLRIHex(tt.family, tt.hex, false, false)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
					return
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			raw, err := json.Marshal(result)
			if err != nil {
				t.Fatalf("marshal failed: %v", err)
			}
			var m map[string]any
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatalf("invalid JSON: %v", err)
			}
			got, ok := m[tt.wantKey]
			if !ok {
				t.Fatalf("missing key %q in JSON: %s", tt.wantKey, result)
			}
			if got != tt.wantValue {
				t.Errorf("key %q = %v, want %v", tt.wantKey, got, tt.wantValue)
			}
		})
	}
}

type vplsFailWriter struct {
	err error
}

func (w vplsFailWriter) Write([]byte) (int, error) {
	return 0, w.err
}

// TestSimpleNLRIDecodeReturnsExitOneOnWriteError verifies that RunDecode
// returns exit code 1 when writing decoded output to stdout fails.
//
// VALIDATES: AC-3 (vpls.go RunDecode stdout write failure).
// PREVENTS: broken stdout pipes exiting 0 with lost NLRI decode output.
func TestSimpleNLRIDecodeReturnsExitOneOnWriteError(t *testing.T) {
	t.Parallel()
	fw := vplsFailWriter{err: errors.New("broken pipe")}
	if code := RunDecode(strings.NewReader("decode nlri l2vpn/vpls 00110000fde9000000640005006400c803e801\n"), fw); code != 1 {
		t.Fatalf("RunDecode exit code = %d, want 1 on stdout write error", code)
	}
	if code := RunDecode(strings.NewReader("invalid command\n"), fw); code != 1 {
		t.Fatalf("RunDecode unknown exit code = %d, want 1 on stdout write error", code)
	}
}

// TestDecodeNLRIHexSection verifies that DecodeNLRIHex walks a whole VPLS NLRI
// section, returning a single object for one route, a slice for multiple
// packed routes (including ADD-PATH Path Identifiers), and an error for an
// empty section or malformed trailing octets.
//
// VALIDATES: AC-8 (vpls/vpls.go DecodeNLRIHex multi-NLRI section walk and trailing-byte refusal).
// PREVENTS: silently dropping trailing rest bytes in DecodeNLRIHex.
func TestDecodeNLRIHexSection(t *testing.T) {
	t.Parallel()

	const (
		vplsOneHex = "00110000fde9000000640005006400c803e801"
		vplsTwoHex = "00110000fdea000000c800060001001004e201"
	)

	t.Run("single_nlri_returns_object", func(t *testing.T) {
		t.Parallel()
		decoded, err := DecodeNLRIHex(familyVPLS, vplsOneHex, false, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		m, ok := decoded.(map[string]any)
		if !ok {
			t.Fatalf("single NLRI returned %T, want map[string]any", decoded)
		}
		if m["ve-id"] != uint16(5) {
			t.Errorf("ve-id = %v, want 5", m["ve-id"])
		}
		if m["rd"] != "0:65001:100" {
			t.Errorf("rd = %v, want 0:65001:100", m["rd"])
		}
	})

	t.Run("multi_nlri_decodes_every_route", func(t *testing.T) {
		t.Parallel()
		decoded, err := DecodeNLRIHex(familyVPLS, vplsOneHex+vplsTwoHex, false, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		routes, ok := decoded.([]map[string]any)
		if !ok {
			t.Fatalf("multi NLRI returned %T, want []map[string]any", decoded)
		}
		if len(routes) != 2 {
			t.Fatalf("len(routes) = %d, want 2", len(routes))
		}
		if routes[0]["ve-id"] != uint16(5) {
			t.Errorf("routes[0].ve-id = %v, want 5", routes[0]["ve-id"])
		}
		if routes[1]["ve-id"] != uint16(6) {
			t.Errorf("routes[1].ve-id = %v, want 6", routes[1]["ve-id"])
		}
		if routes[1]["rd"] != "0:65002:200" {
			t.Errorf("routes[1].rd = %v, want 0:65002:200", routes[1]["rd"])
		}
		if routes[1][keyLabelBase] != uint32(20000) {
			t.Errorf("routes[1].label-base = %v, want 20000", routes[1][keyLabelBase])
		}
	})

	t.Run("multi_nlri_with_addpath_preserves_each_path_id", func(t *testing.T) {
		t.Parallel()
		section := "00000000" + vplsOneHex + "00000009" + vplsTwoHex
		decoded, err := DecodeNLRIHex(familyVPLS, section, true, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		routes, ok := decoded.([]map[string]any)
		if !ok {
			t.Fatalf("multi ADD-PATH NLRI returned %T, want []map[string]any", decoded)
		}
		if len(routes) != 2 {
			t.Fatalf("len(routes) = %d, want 2", len(routes))
		}
		if routes[0]["path-id"] != uint32(0) {
			t.Errorf("routes[0].path-id = %v, want 0", routes[0]["path-id"])
		}
		if routes[1]["path-id"] != uint32(9) {
			t.Errorf("routes[1].path-id = %v, want 9", routes[1]["path-id"])
		}
	})

	t.Run("malformed_trailing_bytes_refused", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name    string
			hex     string
			addPath bool
		}{
			{"empty section", "", false},
			{"trailing 1-byte header", vplsOneHex + "00", false},
			{"truncated second NLRI body", vplsOneHex + "00110000", false},
			{"second NLRI length below 17", vplsOneHex + "000401020304", false},
			{"truncated ADD-PATH on second NLRI", "00000001" + vplsOneHex + "0001", true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				decoded, err := DecodeNLRIHex(familyVPLS, tc.hex, tc.addPath, false)
				if err == nil {
					t.Fatalf("expected error for %s, got decoded=%v", tc.name, decoded)
				}
				if decoded != nil {
					t.Errorf("expected nil result on error, got %v", decoded)
				}
			})
		}
	})
}
