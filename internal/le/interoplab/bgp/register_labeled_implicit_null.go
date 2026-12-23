// Design: docs/architecture/testing/interop.md -- a labeled-unicast route received with Implicit NULL.
// Related: check_labeled_implicit_null.go -- the checker registered here.
package bgp

import "time"

const (
	labeledImplicitNullScenario = "bgp-labeled-implicit-null-frr"

	// The prefixes FRR originates (frr.conf) and one address of each, which FRR
	// holds on its loopback, so a packet to it has something to answer it.
	labeledImplicitNullPrefix4 = "10.203.0.0/24"
	labeledImplicitNullHost4   = "10.203.0.1"
	labeledImplicitNullPrefix6 = "2001:db8:203::/48"
	labeledImplicitNullHost6   = "2001:db8:203::1"

	// The control prefixes the injector announces with an ordinary label
	// (inject.msg). The IPv6 next hop is no lab address: ze.conf reaches it
	// over eth0, because the lab rewrites only the IPv4 next hops of inject.msg.
	labeledOrdinaryPrefix4         = "10.204.0.0/24"
	labeledOrdinaryPrefix6         = "2001:db8:204::/48"
	labeledOrdinaryNextHop6        = "2001:db8:9::9"
	labeledOrdinaryLabel4   uint32 = 100
	labeledOrdinaryLabel6   uint32 = 300

	// labeledImplicitNullLabel is Implicit NULL (RFC 3032 Section 2.1).
	labeledImplicitNullLabel uint32 = 3

	labeledImplicitNullProtocol    = "bgp"
	labeledImplicitNullFailureCode = "fib-sync-failure"
	labeledImplicitNullFlagIPv6    = "-6"

	labeledImplicitNullWait = 90 * time.Second
)

func init() {
	specialCheckers[labeledImplicitNullScenario] = checkLabeledImplicitNull
	// The control routes are MPLS pushes, which the lab's kernel must support.
	scenarioKernelCapabilities[labeledImplicitNullScenario] = []string{ipFamilyMPLS}
}
