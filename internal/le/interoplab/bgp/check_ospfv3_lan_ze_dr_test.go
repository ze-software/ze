// Design: docs/architecture/testing/interop.md -- the OSPFv3 LAN that Ze leads.
// Related: check_ospfv3_lan_ze_dr.go -- the predicates these tests pin.
//
// VALIDATES: the checker accepts only a LAN that Ze leads and on which the two FRR routers have
// no adjacency with each other, and reads a prefix only from a Link-LSA that is there.
// PREVENTS: a scenario that passes because frr sent its Link-LSA to frr-sink itself, or because
// an empty database reads as a Link-LSA without the prefix.
package bgp

import "testing"

func TestOSPFv3LANZeLeads(t *testing.T) {
	// The rows are ospf6_neighbor_show's "%-15s %3d %11s %8s/%-12s %11s %s[%s]" (FRR 10.7.1).
	const (
		router  = "172.30.44.2"
		other   = "172.30.44.3"
		heading = "Neighbor ID     Pri    DeadTime    State/IfState         Duration I/F[State]\n"
		ze      = "172.30.44.2     100    00:00:35     Full/DR              00:01:00 eth0[DROther]\n"
		frr     = "172.30.44.3       0    00:00:35   Twoway/DROther         00:01:00 eth0[DROther]\n"
	)
	if err := ospfv3LANZeLeads(heading+ze+frr, router, other); err != nil {
		t.Fatalf("the wanted LAN was refused: %v", err)
	}
	for name, table := range map[string]string{
		"no answer":        "",
		"Ze is absent":     heading + frr,
		"frr is absent":    heading + ze,
		"Ze is the Backup": heading + "172.30.44.2 100 00:00:35 Full/BDR 00:01:00 eth0[DROther]\n" + frr,
		"Ze is Loading":    heading + "172.30.44.2 100 00:00:35 Loading/DR 00:01:00 eth0[DROther]\n" + frr,
		"frr is adjacent":  heading + ze + "172.30.44.3 0 00:00:35 Full/BDR 00:01:00 eth0[DROther]\n",
		"two other routers": heading + "172.30.44.22 100 00:00:35 Full/DR 00:01:00 eth0[DROther]\n" +
			"172.30.44.33 0 00:00:35 Twoway/DROther 00:01:00 eth0[DROther]\n",
	} {
		if err := ospfv3LANZeLeads(table, router, other); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestOSPFv3LinkLSAHolds(t *testing.T) {
	// The lines are ospf6_link_lsa_show's (FRR 10.7.1).
	const (
		link = "Age:   12 Type: Link\n" +
			"     Priority: 0 Options: --|-|--|-|-|--|R|-|--|E|V6\n" +
			"     LinkLocal Address: fe80::42:acff:fe1e:3\n" +
			"     Number of Prefix: 1\n" +
			"     Prefix Options: --|--|--|--\n" +
			"     Prefix: fd00:1e:44::/64\n"
		added = "     Prefix Options: --|--|--|--\n     Prefix: 2001:db8:88::/64\n"
	)
	cases := []struct {
		name   string
		output string
		// without and with say whether the checker accepts output as a Link-LSA that does not
		// carry the prefix, and as one that does.
		without, with bool
	}{
		{name: "no answer"},
		{name: "a heading and no LSA", output: "        I/F Scoped Link State Database (I/F eth0 in Area 0.0.0.0)\n"},
		{name: "before the address", output: link, without: true},
		{name: "after the address", output: link + added, with: true},
		{name: "the prefix and no LSA", output: added},
		{name: "another prefix", output: link + "     Prefix: 2001:db8:8::/64\n", without: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ospfv3LinkLSAHolds(tc.output, false) == nil; got != tc.without {
				t.Errorf("accepted as a Link-LSA without the prefix = %v, want %v", got, tc.without)
			}
			if got := ospfv3LinkLSAHolds(tc.output, true) == nil; got != tc.with {
				t.Errorf("accepted as a Link-LSA with the prefix = %v, want %v", got, tc.with)
			}
		})
	}
}
