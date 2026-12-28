// Design: docs/architecture/wire/attributes.md -- Route Target extended community tests

package attribute

import "testing"

func TestParseAndFormatRouteTarget(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantBytes ExtendedCommunity
		wantText  string
	}{
		{
			name:      "two-octet AS",
			input:     "65000:1",
			wantBytes: ExtendedCommunity{0x00, 0x02, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x01},
			wantText:  "65000:1",
		},
		{
			name:      "two-octet AS max assigned",
			input:     "65535:4294967295",
			wantBytes: ExtendedCommunity{0x00, 0x02, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
			wantText:  "65535:4294967295",
		},
		{
			name:      "target prefix",
			input:     "target:65000:1",
			wantBytes: ExtendedCommunity{0x00, 0x02, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x01},
			wantText:  "65000:1",
		},
		{
			name:      "rt prefix uppercase",
			input:     "RT:65000:1",
			wantBytes: ExtendedCommunity{0x00, 0x02, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x01},
			wantText:  "65000:1",
		},
		{
			name:      "IPv4 address",
			input:     "192.0.2.1:5",
			wantBytes: ExtendedCommunity{0x01, 0x02, 0xc0, 0x00, 0x02, 0x01, 0x00, 0x05},
			wantText:  "192.0.2.1:5",
		},
		{
			name:      "four-octet AS",
			input:     "4200000000:7",
			wantBytes: ExtendedCommunity{0x02, 0x02, 0xfa, 0x56, 0xea, 0x00, 0x00, 0x07},
			wantText:  "4200000000:7",
		},
		{
			name:      "RFC 5396 asdot",
			input:     "1.234:99",
			wantBytes: ExtendedCommunity{0x02, 0x02, 0x00, 0x01, 0x00, 0xea, 0x00, 0x63},
			wantText:  "65770:99",
		},
		{
			name:      "forced four-octet AS via L suffix",
			input:     "65000L:7",
			wantBytes: ExtendedCommunity{0x02, 0x02, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x07},
			wantText:  "65000:7",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseRouteTarget(tt.input)
			if err != nil {
				t.Fatalf("ParseRouteTarget(%q): unexpected error: %v", tt.input, err)
			}
			if got != tt.wantBytes {
				t.Fatalf("ParseRouteTarget(%q) = %x, want %x", tt.input, got, tt.wantBytes)
			}
			if !IsRouteTarget(got) {
				t.Fatalf("IsRouteTarget(%x) = false, want true", got)
			}
			formatted, err := FormatRouteTarget(got)
			if err != nil {
				t.Fatalf("FormatRouteTarget(%x): unexpected error: %v", got, err)
			}
			if formatted != tt.wantText {
				t.Fatalf("FormatRouteTarget(%x) = %q, want %q", got, formatted, tt.wantText)
			}
		})
	}

	// Verify 8-octet equivalence between bare, target:, and rt: forms.
	a, err := ParseRouteTarget("65000:42")
	if err != nil {
		t.Fatalf("ParseRouteTarget: %v", err)
	}
	b, err := ParseRouteTarget("target:65000:42")
	if err != nil {
		t.Fatalf("ParseRouteTarget: %v", err)
	}
	if a != b {
		t.Fatalf("expected 8-octet equality between 65000:42 (%x) and target:65000:42 (%x)", a, b)
	}
}

func TestParseAndFormatRouteTargetInvalid(t *testing.T) {
	invalid := []string{
		"",
		"   ",
		"65000",
		":100",
		"65000:",
		" 65000:1",
		"65000:1 ",
		"origin:65000:1",
		"soo:65000:1",
		"mup:65000:1",
		"0x0002fde800000001",
		"0x0002:fde800000001",
		"65000:1.2.3.4",
		"65000:4294967296",
		"192.0.2.1:65536",
		"4200000000:65536",
		"4294967296:1",
		"notanip:1",
		"65000:1:2",
	}
	for _, s := range invalid {
		if _, err := ParseRouteTarget(s); err == nil {
			t.Errorf("ParseRouteTarget(%q) succeeded, expected error", s)
		}
	}

	nonRT := []ExtendedCommunity{
		{0x00, 0x03, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x01}, // Route Origin AS2
		{0x01, 0x03, 0xc0, 0x00, 0x02, 0x01, 0x00, 0x01}, // Route Origin IPv4
		{0x02, 0x03, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01}, // Route Origin AS4
		{0x40, 0x02, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x01}, // Non-transitive high octet
		{0x03, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01}, // Unsupported high octet
		{0x80, 0x08, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x01}, // FlowSpec redirect
	}
	for _, ec := range nonRT {
		if IsRouteTarget(ec) {
			t.Errorf("IsRouteTarget(%x) = true, want false", ec)
		}
		if _, err := FormatRouteTarget(ec); err == nil {
			t.Errorf("FormatRouteTarget(%x) succeeded, expected error", ec)
		}
	}
}
