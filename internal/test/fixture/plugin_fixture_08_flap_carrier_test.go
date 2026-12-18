// Design: docs/architecture/iface/management.md -- interface link-flap during commit functional fixture

package fixture

import "testing"

// VALIDATES: the flap fixture reads the carrier from the flags `ip` prints, in
// the namespace the test runs in.
// PREVENTS: a device that is administratively down, or an answer that is not a
// link line, reading as "no carrier", which the fixture asserts on.
func TestFlapCarrierReadsTheLinkFlags(t *testing.T) {
	for _, tc := range []struct {
		name, line, carrier string
		known               bool
	}{
		{"carrier", "4: zeflapv0@zeflapv1: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 qdisc noqueue state UP", "1", true},
		{"no carrier", "4: zeflapv0@zeflapv1: <NO-CARRIER,BROADCAST,MULTICAST,UP> mtu 1500 qdisc noqueue state LOWERLAYERDOWN", "0", true},
		{"device down", "4: zeflapv0@zeflapv1: <BROADCAST,MULTICAST> mtu 1500 qdisc noop state DOWN", "", false},
		{"no flag list", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			carrier, known := flapCarrierOf08(tc.line)
			if carrier != tc.carrier {
				t.Errorf("carrier = %q, want %q", carrier, tc.carrier)
			}
			if known != tc.known {
				t.Errorf("known = %v, want %v", known, tc.known)
			}
		})
	}
}
