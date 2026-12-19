// Design: docs/architecture/testing/interop.md -- the OSPFv3 LAN that Ze leads.
// Related: check_ospfv3_lan_ze_dr.go -- the checker it registers.
package bgp

func init() {
	specialCheckers[ospfv3LANZeDRScenario] = checkOSPFv3LANZeDR
}
