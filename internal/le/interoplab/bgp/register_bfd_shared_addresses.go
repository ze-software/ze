// Design: docs/architecture/testing/interop.md -- BFD session sharing over two addresses against FRR.
// Related: check_bfd_shared_addresses.go -- the checker this file registers.
// Related: prepare.go -- scenarioHostAddresses, addHostAddresses.
package bgp

// ze's second address is on eth0 before ze starts, because ze.conf pins the
// single-hop session to it and the kernel refuses a source the host lacks.
func init() {
	specialCheckers[bfdSharedAddressesScenario] = checkBFDSharedAddresses
	scenarioHostAddresses[bfdSharedAddressesScenario] = []hostAddress{{peer: "ze", host: bfdSharedPinnedHost}}
}
