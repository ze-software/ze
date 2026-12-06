// VALIDATES: ParseSingleExtCommunity and ExtendedCommunity.AppendDecoded
//            support all six BGP MUP Extended Community forms defined by
//            draft-ietf-bess-mup-safi Section 3.2 (Direct 0x00/0x01/0x02 and
//            Interwork 0x03/0x04/0x05 across 2-octet AS, IPv4, and 4-octet AS).
// PREVENTS: MUP extended communities with IPv4 or 4-octet AS administrators or
//           Interwork sub-types failing to parse or failing to round-trip.

package attribute

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseSingleExtCommunityMUPAllForms verifies every MUP administrator form
// and both Direct and Interwork sub-types per draft-ietf-bess-mup-safi §3.2.
//
// VALIDATES: 2-octet AS (0x00/0x03), IPv4 (0x01/0x04), and 4-octet AS
// (0x02/0x05, including ASDOT and L-suffix) encode to the exact wire octets and
// round-trip through AppendDecoded.
// PREVENTS: ParseSingleExtCommunity restricting MUP to sub-type 0x00 only.
func TestParseSingleExtCommunityMUPAllForms(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		input       string
		want        ExtendedCommunity
		wantDecoded string
	}{
		{
			name:        "direct 2-octet AS",
			input:       "mup:10:10",
			want:        ExtendedCommunity{0x0c, 0x00, 0x00, 0x0a, 0x00, 0x00, 0x00, 0x0a},
			wantDecoded: "mup:10:10",
		},
		{
			name:        "direct 2-octet AS explicit prefix",
			input:       "mup:direct:65000:4294967295",
			want:        ExtendedCommunity{0x0c, 0x00, 0xfd, 0xe8, 0xff, 0xff, 0xff, 0xff},
			wantDecoded: "mup:65000:4294967295",
		},
		{
			name:        "direct 2-octet AS hyphenated alias",
			input:       "mup-direct:100:200",
			want:        ExtendedCommunity{0x0c, 0x00, 0x00, 0x64, 0x00, 0x00, 0x00, 0xc8},
			wantDecoded: "mup:100:200",
		},
		{
			name:        "direct IPv4 administrator",
			input:       "mup:192.0.2.1:100",
			want:        ExtendedCommunity{0x0c, 0x01, 0xc0, 0x00, 0x02, 0x01, 0x00, 0x64},
			wantDecoded: "mup:192.0.2.1:100",
		},
		{
			name:        "direct IPv4 explicit prefix",
			input:       "mup:direct:198.51.100.2:65535",
			want:        ExtendedCommunity{0x0c, 0x01, 0xc6, 0x33, 0x64, 0x02, 0xff, 0xff},
			wantDecoded: "mup:198.51.100.2:65535",
		},
		{
			name:        "direct 4-octet AS plain",
			input:       "mup:65536:100",
			want:        ExtendedCommunity{0x0c, 0x02, 0x00, 0x01, 0x00, 0x00, 0x00, 0x64},
			wantDecoded: "mup:65536:100",
		},
		{
			name:        "direct 4-octet AS asdot",
			input:       "mup:1.10:250",
			want:        ExtendedCommunity{0x0c, 0x02, 0x00, 0x01, 0x00, 0x0a, 0x00, 0xfa},
			wantDecoded: "mup:65546:250",
		},
		{
			name:        "direct 4-octet AS forced L suffix",
			input:       "mup:100L:50",
			want:        ExtendedCommunity{0x0c, 0x02, 0x00, 0x00, 0x00, 0x64, 0x00, 0x32},
			wantDecoded: "mup:100:50",
		},
		{
			name:        "interwork 2-octet AS",
			input:       "mup:interwork:65001:100000",
			want:        ExtendedCommunity{0x0c, 0x03, 0xfd, 0xe9, 0x00, 0x01, 0x86, 0xa0},
			wantDecoded: "mup:interwork:65001:100000",
		},
		{
			name:        "interwork 2-octet AS hyphenated alias",
			input:       "mup-interwork:10:20",
			want:        ExtendedCommunity{0x0c, 0x03, 0x00, 0x0a, 0x00, 0x00, 0x00, 0x14},
			wantDecoded: "mup:interwork:10:20",
		},
		{
			name:        "interwork IPv4 administrator",
			input:       "mup:interwork:192.0.2.9:300",
			want:        ExtendedCommunity{0x0c, 0x04, 0xc0, 0x00, 0x02, 0x09, 0x01, 0x2c},
			wantDecoded: "mup:interwork:192.0.2.9:300",
		},
		{
			name:        "interwork IPv4 hyphenated alias",
			input:       "mup-interwork:203.0.113.5:7",
			want:        ExtendedCommunity{0x0c, 0x04, 0xcb, 0x00, 0x71, 0x05, 0x00, 0x07},
			wantDecoded: "mup:interwork:203.0.113.5:7",
		},
		{
			name:        "interwork 4-octet AS plain",
			input:       "mup:interwork:4200000001:500",
			want:        ExtendedCommunity{0x0c, 0x05, 0xfa, 0x56, 0xea, 0x01, 0x01, 0xf4},
			wantDecoded: "mup:interwork:4200000001:500",
		},
		{
			name:        "interwork 4-octet AS hyphenated alias",
			input:       "mup-interwork:65537:12",
			want:        ExtendedCommunity{0x0c, 0x05, 0x00, 0x01, 0x00, 0x01, 0x00, 0x0c},
			wantDecoded: "mup:interwork:65537:12",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseSingleExtCommunity(tc.input)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.wantDecoded, got.String())

			// Round-trip the decoded rendering back to identical wire bytes
			// (except forced-4-byte L suffix on an AS <= 65535, which renders
			// as plain AS without L just as target: does).
			if tc.input != "mup:100L:50" {
				reparsed, err := ParseSingleExtCommunity(got.String())
				require.NoError(t, err)
				assert.Equal(t, tc.want, reparsed)
			}
		})
	}
}

// TestParseSingleExtCommunityMUPRefusals checks malformed and out-of-range MUP
// extended community spellings are refused cleanly.
//
// VALIDATES: invalid administrators, missing fields, and values exceeding the
// 16-bit local admin bound of IPv4/4-octet-AS forms return an error.
// PREVENTS: silent truncation or misencoding of invalid MUP extended communities.
func TestParseSingleExtCommunityMUPRefusals(t *testing.T) {
	t.Parallel()

	invalid := []string{
		"mup:direct:10",
		"mup:interwork:10",
		"mup:unknown:10:10",
		"mup:192.0.2.1:65536",
		"mup:65536:65536",
		"mup:interwork:192.0.2.1:65536",
		"mup:interwork:65536:65536",
		"mup:10:4294967296",
		"mup:notanas:10",
		"mup:2001:db8::1:10",
	}
	for _, s := range invalid {
		t.Run(s, func(t *testing.T) {
			t.Parallel()
			_, err := ParseSingleExtCommunity(s)
			assert.Error(t, err, "input %q must be refused", s)
		})
	}
}
