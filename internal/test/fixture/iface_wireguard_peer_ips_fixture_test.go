// Design: docs/features/interfaces.md -- unit tests of the WireGuard allowed-ips readback
// Related: iface_wireguard_peer_ips_fixture.go -- wireguardScanPeerIPs and wireguardIPsWant, the judges tested here

package fixture

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/ze-software/ze/internal/component/iface"
)

// wireguardScanText renders two devices through the emitter `ze interface scan
// --config` uses, so the reader is judged against the real text. Peer 2 of wg0
// holds no allowed-ips, and wg1 holds a peer with peer 1's key.
func wireguardScanText(t *testing.T) (scan string, keys [3]string) {
	t.Helper()
	var peerKeys [3]wgtypes.Key
	for i := range peerKeys {
		peerKeys[i] = wgtypes.Key{31: byte(i + 1)}
		keys[i] = peerKeys[i].String()
	}
	scan = iface.EmitConfig([]iface.DiscoveredInterface{
		{Name: "wg0", Type: "wireguard", Wireguard: &iface.WireguardSpec{
			Name: "wg0",
			Peers: []iface.WireguardPeerSpec{
				{PublicKey: peerKeys[0], EndpointIP: "192.0.2.9", EndpointPort: 51820, AllowedIPs: []string{"10.9.0.0/24", "2001:db8:1::/48"}},
				{PublicKey: peerKeys[1]},
			},
		}},
		{Name: "wg1", Type: "wireguard", Wireguard: &iface.WireguardSpec{
			Name:  "wg1",
			Peers: []iface.WireguardPeerSpec{{PublicKey: peerKeys[0], AllowedIPs: []string{"10.77.0.0/24"}}},
		}},
	})
	return scan, keys
}

// VALIDATES: the readback answers the allowed-ips of the named peer on the
// named device, none for a peer that holds none, and an error for a peer or a
// device the scan does not show.
// PREVENTS: a missing peer read as a peer with no allowed-ips, which is the
// state wireguard-group-replace.ci asserts, or a sibling device's peer standing
// in for the one asked about.
func TestWireguardScanPeerIPs(t *testing.T) {
	scan, keys := wireguardScanText(t)
	tests := []struct {
		name, device, key string
		want              []string
		wantError         string
	}{
		{name: "both families past an endpoint block", device: "wg0", key: keys[0], want: []string{"10.9.0.0/24", "2001:db8:1::/48"}},
		{name: "peer with none", device: "wg0", key: keys[1]},
		{name: "same key on another device", device: "wg1", key: keys[0], want: []string{"10.77.0.0/24"}},
		{name: "missing peer", device: "wg0", key: keys[2], wantError: "no peer with key"},
		{name: "peer of another device", device: "wg1", key: keys[1], wantError: "no peer with key"},
		{name: "missing device", device: "wg2", key: keys[0], wantError: "no peer with key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			held, err := wireguardScanPeerIPs(scan, tt.device, tt.key)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("got %v, %v; want an error holding %q", held, err, tt.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("%v in:\n%s", err, scan)
			}
			want, err := parseWireguardPrefixes(tt.want)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(held, want) {
				t.Fatalf("got %s, want %s", held, want)
			}
		})
	}
	if _, err := wireguardScanPeerIPs(strings.TrimSuffix(strings.TrimSpace(scan), "}"), "wg0", keys[0]); err == nil {
		t.Fatal("a scan cut before its last brace was accepted")
	}
}

// VALIDATES: each mode accepts exactly the kernel state it names, in any order.
// PREVENTS: `exact` passing over a stale extra prefix, or `empty` over any.
func TestWireguardIPsWantJudge(t *testing.T) {
	first, second := "10.20.0.0/24", "10.21.0.0/24"
	tests := []struct {
		name  string
		mode  string
		want  []string
		held  []string
		holds bool
	}{
		{"exact in another order", wireguardIPsExact, []string{first, second}, []string{second, first}, true},
		{"exact with one missing", wireguardIPsExact, []string{first, second}, []string{first}, false},
		{"exact with one extra", wireguardIPsExact, []string{first}, []string{first, second}, false},
		{"exact with none held", wireguardIPsExact, []string{first}, nil, false},
		{"has with one extra", wireguardIPsHas, []string{first}, []string{first, second}, true},
		{"has with one missing", wireguardIPsHas, []string{second}, []string{first}, false},
		{"empty with none", wireguardIPsEmpty, nil, nil, true},
		{"empty with one", wireguardIPsEmpty, nil, []string{first}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want, err := parseWireguardIPsWant(tt.mode, tt.want)
			if err != nil {
				t.Fatal(err)
			}
			var held []netip.Prefix
			for _, text := range tt.held {
				held = append(held, netip.MustParsePrefix(text))
			}
			if err := want.judge(held); (err == nil) != tt.holds {
				t.Fatalf("judge answered %v, want holds=%t", err, tt.holds)
			}
		})
	}
}

// VALIDATES: a call that asserts nothing, or contradicts itself, is refused.
func TestParseWireguardIPsWantRefuses(t *testing.T) {
	for _, words := range [][]string{{"exact"}, {"has"}, {"empty", "10.0.0.0/8"}, {"absent"}, {"exact", "10.0.0.1"}} {
		if _, err := parseWireguardIPsWant(words[0], words[1:]); err == nil {
			t.Errorf("%q was accepted", words)
		}
	}
}
