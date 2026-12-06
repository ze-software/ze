package rtc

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
	input := "decode nlri ipv4/rtc 600000fde900020000fde90064\n"
	var output bytes.Buffer
	RunDecode(strings.NewReader(input), &output)

	response := output.String()
	if !strings.Contains(response, "decoded json") {
		t.Fatalf("expected 'decoded json' prefix, got: %s", response)
	}
	if !strings.Contains(response, `"origin-as"`) {
		t.Errorf("missing origin-as in response: %s", response)
	}
	if !strings.Contains(response, `"is-default"`) {
		t.Errorf("missing is-default in response: %s", response)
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

// TestDecodeNLRIHex tests RTC NLRI hex decoding.
//
// VALIDATES: DecodeNLRIHex produces correct JSON for valid RTC NLRI.
// PREVENTS: Regression in RTC decode pipeline (hex→parse→JSON).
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
			name:      "rtc origin-as",
			family:    "ipv4/rtc",
			hex:       "600000fde900020000fde90064",
			wantKey:   "origin-as",
			wantValue: float64(65001),
		},
		{
			name:      "rtc is-default false",
			family:    "ipv4/rtc",
			hex:       "600000fde900020000fde90064",
			wantKey:   "is-default",
			wantValue: false,
		},
		{
			name:    "unsupported family",
			family:  "ipv6/rtc",
			hex:     "600000fde900020000fde90064",
			wantErr: true,
		},
		{
			name:    "invalid hex",
			family:  "ipv4/rtc",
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

type rtcFailWriter struct {
	err error
}

func (w rtcFailWriter) Write([]byte) (int, error) {
	return 0, w.err
}

// TestSimpleNLRIDecodeReturnsExitOneOnWriteError verifies that RunDecode
// returns exit code 1 when writing decoded output to stdout fails.
//
// VALIDATES: AC-3 (rtc.go RunDecode stdout write failure).
// PREVENTS: broken stdout pipes exiting 0 with lost NLRI decode output.
func TestSimpleNLRIDecodeReturnsExitOneOnWriteError(t *testing.T) {
	t.Parallel()
	fw := rtcFailWriter{err: errors.New("broken pipe")}
	if code := RunDecode(strings.NewReader("decode nlri ipv4/rtc 600000fde900020000fde90064\n"), fw); code != 1 {
		t.Fatalf("RunDecode exit code = %d, want 1 on stdout write error", code)
	}
	if code := RunDecode(strings.NewReader("invalid command\n"), fw); code != 1 {
		t.Fatalf("RunDecode unknown exit code = %d, want 1 on stdout write error", code)
	}
}

// TestDecodeNLRIHexSection verifies that DecodeNLRIHex walks a whole RTC NLRI
// section, returning a single object for one route, a slice for multiple
// packed routes (including ADD-PATH Path Identifiers), and an error for an
// empty section or malformed trailing octets.
//
// VALIDATES: AC-8 (rtc/rtc.go DecodeNLRIHex multi-NLRI section walk and trailing-byte refusal).
// PREVENTS: silently dropping trailing rest bytes in DecodeNLRIHex.
func TestDecodeNLRIHexSection(t *testing.T) {
	t.Parallel()

	const (
		rtcOneHex     = "600000fde90002fde900000064"
		rtcTwoHex     = "600000fdea0002fdea000000c8"
		rtcDefaultHex = "00"
	)

	t.Run("single_nlri_returns_object", func(t *testing.T) {
		t.Parallel()
		decoded, err := DecodeNLRIHex(familyIPv4RTC, rtcOneHex, false, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		m, ok := decoded.(map[string]any)
		if !ok {
			t.Fatalf("single NLRI returned %T, want map[string]any", decoded)
		}
		if m["origin-as"] != uint32(65001) {
			t.Errorf("origin-as = %v, want 65001", m["origin-as"])
		}
		if m["route-target"] != "65001:100" {
			t.Errorf("route-target = %v, want 65001:100", m["route-target"])
		}
	})

	t.Run("multi_nlri_decodes_every_route", func(t *testing.T) {
		t.Parallel()
		decoded, err := DecodeNLRIHex(familyIPv4RTC, rtcOneHex+rtcTwoHex+rtcDefaultHex, false, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		routes, ok := decoded.([]map[string]any)
		if !ok {
			t.Fatalf("multi NLRI returned %T, want []map[string]any", decoded)
		}
		if len(routes) != 3 {
			t.Fatalf("len(routes) = %d, want 3", len(routes))
		}
		if routes[0]["origin-as"] != uint32(65001) {
			t.Errorf("routes[0].origin-as = %v, want 65001", routes[0]["origin-as"])
		}
		if routes[1]["origin-as"] != uint32(65002) {
			t.Errorf("routes[1].origin-as = %v, want 65002", routes[1]["origin-as"])
		}
		if routes[2]["is-default"] != true {
			t.Errorf("routes[2].is-default = %v, want true", routes[2]["is-default"])
		}
	})

	t.Run("multi_nlri_with_addpath_preserves_each_path_id", func(t *testing.T) {
		t.Parallel()
		section := "00000000" + rtcOneHex + "00000007" + rtcTwoHex
		decoded, err := DecodeNLRIHex(familyIPv4RTC, section, true, false)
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
		if routes[1]["path-id"] != uint32(7) {
			t.Errorf("routes[1].path-id = %v, want 7", routes[1]["path-id"])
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
			{"truncated second NLRI", rtcOneHex + "600000", false},
			{"truncated ADD-PATH on second NLRI", "00000001" + rtcOneHex + "0001", true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				decoded, err := DecodeNLRIHex(familyIPv4RTC, tc.hex, tc.addPath, false)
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
