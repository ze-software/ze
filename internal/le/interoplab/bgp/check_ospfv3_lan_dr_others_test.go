// Design: docs/architecture/testing/interop.md -- the OSPFv3 LAN scenario with four routers.
// Related: check_ospfv3_lan_dr_others.go -- the predicates these tests pin.
//
// VALIDATES: the checker accepts only a LAN on which Ze and frr-other are both neither
// Designated Router nor Backup, and only a route through frr-other itself.
// PREVENTS: a scenario that passes because an election made one of the two the Designated
// Router, or because the route goes through another router.
package bgp

import (
	"net/netip"
	"testing"
)

func TestOSPFv3LANRoles(t *testing.T) {
	const (
		router  = "172.30.44.2"
		heading = "Neighbor ID     Pri    DeadTime    State/IfState         Duration I/F[State]\n"
		ze      = "172.30.44.2       0    00:00:35   Twoway/DROther         00:01:00 eth0[DROther]\n"
		dr      = "172.30.44.3     100    00:00:35     Full/DR              00:01:00 eth0[DROther]\n"
		backup  = "172.30.44.15     50    00:00:35     Full/BDR             00:01:00 eth0[DROther]\n"
	)
	if err := ospfv3LANRoles(heading+ze+dr+backup, router); err != nil {
		t.Fatalf("the wanted LAN was refused: %v", err)
	}
	for name, table := range map[string]string{
		"no answer":    "",
		"no Backup":    heading + ze + dr,
		"no DR":        heading + ze + backup,
		"Ze is absent": heading + dr + backup,
		"Ze is Init":   heading + "172.30.44.2 0 00:00:35 Init/DROther 00:01:00 eth0[DROther]\n" + dr + backup,
		"Ze is Full":   heading + "172.30.44.2 0 00:00:35 Full/DROther 00:01:00 eth0[DR]\n" + dr + backup,
	} {
		if err := ospfv3LANRoles(table, router); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestOSPFv3LANRoute(t *testing.T) {
	const tail = " proto 250 metric 1024 pref medium\n"
	other := netip.MustParseAddr("fe80::42:acff:fe1e:e")
	if err := ospfv3LANRoute("2001:db8:77::1 via fe80::42:acff:fe1e:e dev eth0"+tail, other); err != nil {
		t.Fatalf("the wanted route was refused: %v", err)
	}
	for name, output := range map[string]string{
		"no route":       "",
		"through the DR": "2001:db8:77::1 via fe80::42:acff:fe1e:3 dev eth0" + tail,
		"other device":   "2001:db8:77::1 via fe80::42:acff:fe1e:e dev eth1" + tail,
		"two next hops": "2001:db8:77::1 via fe80::42:acff:fe1e:e dev eth0" + tail +
			"2001:db8:77::1 via fe80::42:acff:fe1e:3 dev eth0" + tail,
	} {
		if err := ospfv3LANRoute(output, other); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
