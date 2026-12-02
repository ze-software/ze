// Design: docs/architecture/testing/interop.md -- unit checks for bmp-locrib-pmacct dump order parser.
package bgp

import (
	"strings"
	"testing"
)

func TestRequireBMPLocRIBDumpOrder(t *testing.T) {
	const (
		bgpid   = "172.30.44.2"
		initRow = `{"seq": 0, "bmp_msg_type": "init"}`
		peerUp  = `{"seq": 2, "bmp_msg_type": "peer_up", "peer_type": 3, "peer_type_str": "Loc-RIB Instance Peer", "peer_asn": 65044, "bgp_id": "172.30.44.2", "bmp_peer_up_info_vrf_table_name": "global"}`
		route3  = `{"seq": 3, "bmp_msg_type": "route_monitor", "bmp_rib_type": "Loc-Rib", "is_loc": 1, "log_type": "update", "ip_prefix": "10.44.0.0/24"}`
		eorV4_4 = `{"seq": 4, "bmp_msg_type": "route_monitor", "bmp_rib_type": "Loc-Rib", "is_loc": 1, "log_type": "end-of-rib", "afi": 1, "safi": 1}`
		eorV6_5 = `{"seq": 5, "bmp_msg_type": "route_monitor", "bmp_rib_type": "Loc-Rib", "is_loc": 1, "log_type": "end-of-rib", "afi": 2, "safi": 1}`
		eorV4_3 = `{"seq": 3, "bmp_msg_type": "route_monitor", "bmp_rib_type": "Loc-Rib", "is_loc": 1, "log_type": "end-of-rib", "afi": 1, "safi": 1}`
		eorV6_4 = `{"seq": 4, "bmp_msg_type": "route_monitor", "bmp_rib_type": "Loc-Rib", "is_loc": 1, "log_type": "end-of-rib", "afi": 2, "safi": 1}`
		route5  = `{"seq": 5, "bmp_msg_type": "route_monitor", "bmp_rib_type": "Loc-Rib", "is_loc": 1, "log_type": "update", "ip_prefix": "10.44.0.0/24"}`
	)

	cases := []struct {
		name    string
		lines   []string
		wantErr string
	}{
		{
			name:  "valid dump order",
			lines: []string{initRow, peerUp, route3, eorV4_4, eorV6_5},
		},
		{
			name:    "eor before route fails",
			lines:   []string{initRow, peerUp, eorV4_3, eorV6_4, route5},
			wantErr: "IPv4 End-of-RIB seq 3 preceded dumped route 10.44.0.0/24 seq 5",
		},
		{
			name:    "ipv6 eor before route fails",
			lines:   []string{initRow, peerUp, eorV6_4, route5, `{"seq": 6, "bmp_msg_type": "route_monitor", "bmp_rib_type": "Loc-Rib", "is_loc": 1, "log_type": "end-of-rib", "afi": 1, "safi": 1}`},
			wantErr: "IPv6 End-of-RIB seq 4 preceded dumped route 10.44.0.0/24 seq 5",
		},
		{
			name:    "missing route fails",
			lines:   []string{initRow, peerUp, eorV4_4, eorV6_5},
			wantErr: "no Loc-RIB Route Monitoring update for 10.44.0.0/24",
		},
		{
			name:    "missing ipv4 eor fails",
			lines:   []string{initRow, peerUp, route3, eorV6_5},
			wantErr: "no Loc-RIB IPv4 End-of-RIB",
		},
		{
			name:    "missing ipv6 eor fails",
			lines:   []string{initRow, peerUp, route3, eorV4_4},
			wantErr: "no Loc-RIB IPv6 End-of-RIB",
		},
		{
			name:    "session override asn fails",
			lines:   []string{`{"seq": 2, "bmp_msg_type": "peer_up", "peer_type": 3, "peer_type_str": "Loc-RIB Instance Peer", "peer_asn": 65099, "bgp_id": "172.30.44.2", "bmp_peer_up_info_vrf_table_name": "global"}`, route3, eorV4_4, eorV6_5},
			wantErr: "session override ASN 65099",
		},
		{
			name:    "malformed json fails closed",
			lines:   []string{initRow, "{not json"},
			wantErr: "not decoded JSON",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := requireBMPLocRIBDumpOrder(strings.Join(tc.lines, "\n"), bgpid)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}
