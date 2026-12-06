package mvpn

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMVPNTypes verifies MVPN route types.
func TestMVPNTypes(t *testing.T) {
	t.Parallel()
	assert.Equal(t, MVPNRouteType(1), MVPNIntraASIPMSIAD)
	assert.Equal(t, MVPNRouteType(2), MVPNInterASIPMSIAD)
	assert.Equal(t, MVPNRouteType(3), MVPNSPMSIAD)
	assert.Equal(t, MVPNRouteType(4), MVPNLeafAD)
	assert.Equal(t, MVPNRouteType(5), MVPNSourceActive)
	assert.Equal(t, MVPNRouteType(6), MVPNSharedTreeJoin)
	assert.Equal(t, MVPNRouteType(7), MVPNSourceTreeJoin)
}

// TestMVPNBasic verifies basic MVPN NLRI creation.
func TestMVPNBasic(t *testing.T) {
	t.Parallel()
	mvpn := newIntraASIPMSIAD([]byte{1, 2, 3, 4})

	assert.Equal(t, MVPNIntraASIPMSIAD, mvpn.RouteType())
	assert.NotNil(t, mvpn.Bytes())
}

// TestMVPNFamily verifies MVPN address family.
func TestMVPNFamily(t *testing.T) {
	t.Parallel()
	mvpn := newIntraASIPMSIAD(nil)

	assert.Equal(t, AFIIPv4, mvpn.Family().AFI)
	assert.Equal(t, SAFIMVPN, mvpn.Family().SAFI)
}

// TestMVPNWithRD verifies MVPN with Route Distinguisher.
func TestMVPNWithRD(t *testing.T) {
	t.Parallel()
	rd := RouteDistinguisher{Type: RDType0}
	binary.BigEndian.PutUint16(rd.Value[:2], 65001)
	binary.BigEndian.PutUint32(rd.Value[2:6], 100)

	mvpn := newMVPNWithRD(AFIIPv6, MVPNIntraASIPMSIAD, rd, []byte{1, 2, 3, 4})

	assert.Equal(t, AFIIPv6, mvpn.Family().AFI)
	assert.Equal(t, rd, mvpn.RD())
}

// TestMVPNRoundTrip verifies encode/decode cycle.
func TestMVPNRoundTrip(t *testing.T) {
	t.Parallel()
	rd := RouteDistinguisher{Type: RDType0}
	binary.BigEndian.PutUint16(rd.Value[:2], 65001)
	binary.BigEndian.PutUint32(rd.Value[2:6], 100)

	original := newMVPNWithRD(AFIIPv4, MVPNIntraASIPMSIAD, rd, []byte{10, 0, 0, 1})
	data := original.Bytes()

	parsed, remaining, err := parseMVPN(AFIIPv4, data)
	require.NoError(t, err)
	assert.Empty(t, remaining)
	assert.Equal(t, original.RouteType(), parsed.RouteType())
	assert.Equal(t, original.RD(), parsed.RD())
}

// TestMVPNParseErrors verifies error handling.
func TestMVPNParseErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		data []byte
	}{
		{"empty", []byte{}},
		{"truncated header", []byte{0x01}},
		{"truncated body", []byte{0x01, 0x10}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := parseMVPN(AFIIPv4, tt.data)
			assert.Error(t, err)
		})
	}
}

// TestMVPNStringCommandStyle verifies command-style string representation.
//
// VALIDATES: MVPN String() outputs command-style format for API round-trip.
// PREVENTS: Output format not matching input parser, breaking round-trip.
func TestMVPNStringCommandStyle(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		mvpn     *MVPN
		expected string
	}{
		{
			name:     "mvpn without rd",
			mvpn:     newIntraASIPMSIAD([]byte{1, 2, 3, 4}),
			expected: "intra-as-i-pmsi-ad",
		},
		{
			name: "mvpn with rd",
			mvpn: func() *MVPN {
				rd := RouteDistinguisher{Type: RDType0}
				binary.BigEndian.PutUint16(rd.Value[:2], 65001)
				binary.BigEndian.PutUint32(rd.Value[2:6], 100)
				return newMVPNWithRD(AFIIPv4, MVPNSourceTreeJoin, rd, []byte{10, 0, 0, 1})
			}(),
			expected: "source-tree-join rd 0:65001:100",
		},
		{
			name: "mvpn s-pmsi-ad with rd",
			mvpn: func() *MVPN {
				rd := RouteDistinguisher{Type: RDType1}
				copy(rd.Value[:4], []byte{10, 0, 0, 1})
				binary.BigEndian.PutUint16(rd.Value[4:6], 200)
				return newMVPNWithRD(AFIIPv6, MVPNSPMSIAD, rd, nil)
			}(),
			expected: "s-pmsi-ad rd 1:10.0.0.1:200",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.expected, tt.mvpn.String())
		})
	}
}

// TestMVPNWriteToMatchesBytes verifies MVPN.WriteTo matches Bytes().
//
// VALIDATES: WriteTo produces identical wire format to Bytes() for MVPN NLRI.
// PREVENTS: Route type encoding errors, RD data loss.
func TestMVPNWriteToMatchesBytes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		mvpn *MVPN
	}{
		{
			name: "basic mvpn",
			mvpn: newIntraASIPMSIAD([]byte{1, 2, 3, 4}),
		},
		{
			name: "mvpn with rd",
			mvpn: func() *MVPN {
				rd := RouteDistinguisher{Type: RDType0}
				binary.BigEndian.PutUint16(rd.Value[:2], 65001)
				binary.BigEndian.PutUint32(rd.Value[2:6], 100)
				return newMVPNWithRD(AFIIPv4, MVPNIntraASIPMSIAD, rd, []byte{10, 0, 0, 1})
			}(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			expected := tt.mvpn.Bytes()

			buf := make([]byte, len(expected)+10)
			n := tt.mvpn.WriteTo(buf, 0)

			assert.Equal(t, len(expected), n, "WriteTo returned wrong length")
			assert.Equal(t, expected, buf[:n], "WriteTo output differs from Bytes()")
		})
	}
}

// TestMVPNLeafADType4HasNoRD verifies RFC 6514 Section 4.4: Leaf A-D (type 4)
// carries a variable Route Key followed by the Originating Router's IP Address
// with no RD of its own, so parseBody MUST NOT read its leading octets as an RD
// even when those octets would decode as a valid RD, while route types 1, 2, 3,
// 5, 6, and 7 continue to parse and display their leading RD.
//
// VALIDATES: AC-10 (mvpn/types.go MVPN.parseBody and MVPN.String).
// PREVENTS: mislabeling the first 8 octets of a Leaf A-D Route Key as an RD.
func TestMVPNLeafADType4HasNoRD(t *testing.T) {
	t.Parallel()

	t.Run("leaf_ad_type_4_with_rd_like_leading_octets_has_no_rd", func(t *testing.T) {
		t.Parallel()
		// First 8 octets of body (00 00 fd e9 00 00 00 64) would parse as Type 0 RD 0:65001:100.
		wire := []byte{
			byte(MVPNLeafAD), 12,
			0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x64,
			10, 0, 0, 1,
		}
		parsed, rest, err := parseMVPN(AFIIPv4, wire)
		require.NoError(t, err)
		assert.Empty(t, rest)
		assert.Equal(t, MVPNLeafAD, parsed.RouteType())
		assert.False(t, parsed.rdPresent, "Leaf A-D type 4 carries no RD per RFC 6514 Section 4.4")
		assert.Equal(t, "leaf-ad", parsed.String())
		assert.Equal(t, wire, parsed.Bytes())
	})

	t.Run("leaf_ad_type_4_with_embedded_inter_as_route_key_has_no_rd", func(t *testing.T) {
		t.Parallel()
		// Embedded Type 2 Inter-AS I-PMSI A-D NLRI as Route Key + IPv4 Originating Router IP.
		wire := []byte{
			byte(MVPNLeafAD), 18,
			byte(MVPNInterASIPMSIAD), 12,
			0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x64,
			0x00, 0x00, 0xfd, 0xe9,
			10, 0, 0, 1,
		}
		parsed, rest, err := parseMVPN(AFIIPv4, wire)
		require.NoError(t, err)
		assert.Empty(t, rest)
		assert.False(t, parsed.rdPresent)
		assert.Equal(t, "leaf-ad", parsed.String())
	})

	t.Run("unknown_route_type_with_rd_like_leading_octets_has_no_rd", func(t *testing.T) {
		t.Parallel()
		wire := []byte{
			8, 12,
			0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x64,
			10, 0, 0, 1,
		}
		parsed, rest, err := parseMVPN(AFIIPv4, wire)
		require.NoError(t, err)
		assert.Empty(t, rest)
		assert.False(t, parsed.rdPresent)
		assert.Equal(t, "type(8)", parsed.String())
	})

	t.Run("rd_carrying_types_1_2_3_5_6_7_preserve_rd", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name     string
			wire     []byte
			wantText string
		}{
			{
				name: "type 1 intra-as-i-pmsi-ad",
				wire: []byte{
					byte(MVPNIntraASIPMSIAD), 12,
					0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x64,
					10, 0, 0, 1,
				},
				wantText: "intra-as-i-pmsi-ad rd 0:65001:100",
			},
			{
				name: "type 1 intra-as-i-pmsi-ad zero rd",
				wire: []byte{
					byte(MVPNIntraASIPMSIAD), 12,
					0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
					10, 0, 0, 1,
				},
				wantText: "intra-as-i-pmsi-ad rd 0:0:0",
			},
			{
				name: "type 2 inter-as-i-pmsi-ad",
				wire: []byte{
					byte(MVPNInterASIPMSIAD), 12,
					0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x64,
					0x00, 0x00, 0xfd, 0xe9,
				},
				wantText: "inter-as-i-pmsi-ad rd 0:65001:100",
			},
			{
				name: "type 3 s-pmsi-ad",
				wire: []byte{
					byte(MVPNSPMSIAD), 22,
					0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x64,
					32, 10, 0, 0, 1,
					32, 239, 0, 0, 1,
					10, 0, 0, 2,
				},
				wantText: "s-pmsi-ad rd 0:65001:100",
			},
			{
				name: "type 5 source-active",
				wire: []byte{
					byte(MVPNSourceActive), 18,
					0x00, 0x00, 0xfd, 0xe8, 0x00, 0x01, 0x86, 0x9f,
					32, 10, 99, 12, 4,
					32, 239, 251, 255, 228,
				},
				wantText: "source-active rd 0:65000:99999",
			},
			{
				name: "type 6 shared-tree-join",
				wire: []byte{
					byte(MVPNSharedTreeJoin), 22,
					0x00, 0x00, 0xfd, 0xe8, 0x00, 0x01, 0x86, 0x9f,
					0x00, 0x00, 0xfd, 0xe8,
					32, 10, 99, 199, 1,
					32, 239, 251, 255, 228,
				},
				wantText: "shared-tree-join rd 0:65000:99999",
			},
			{
				name: "type 7 source-tree-join",
				wire: []byte{
					byte(MVPNSourceTreeJoin), 22,
					0x00, 0x00, 0xfd, 0xe8, 0x00, 0x01, 0x86, 0x9f,
					0x00, 0x00, 0xfd, 0xe8,
					32, 10, 99, 12, 2,
					32, 239, 251, 255, 228,
				},
				wantText: "source-tree-join rd 0:65000:99999",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				parsed, rest, err := parseMVPN(AFIIPv4, tc.wire)
				require.NoError(t, err)
				assert.Empty(t, rest)
				assert.True(t, parsed.rdPresent)
				assert.Equal(t, tc.wantText, parsed.String())
			})
		}
	})
}
