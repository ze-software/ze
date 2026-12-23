// Design: docs/architecture/testing/interop.md -- BGP aggregation between a contributor and another AS.
// Related: check_aggregate_frr.go -- the checker registered here.
package bgp

import "time"

const (
	aggregateFRRScenario = "bgp-aggregate-withheld-from-contributor-frr"

	// The aggregate Ze is configured with, and the one route A announces under
	// it. The other two lie outside it: aggregateSurvivor is A's and stays when
	// the contributor leaves, and aggregateControl is B's and reaches A.
	aggregatePrefix   = "10.246.0.0/16"
	aggregateSpecific = "10.246.1.0/24"
	aggregateSurvivor = "10.248.0.0/24"
	aggregateControl  = "10.247.0.0/24"

	aggregateZeAS uint32 = 65000
	aggregateAAS         = "65001"
	aggregateBAS         = "65002"

	// AS_PATHs as FRR prints them: Ze alone, then a route of A's and a route of
	// B's relayed by Ze.
	aggregatePathZe  = "65000"
	aggregatePathZeA = aggregatePathZe + " " + aggregateAAS
	aggregatePathZeB = aggregatePathZe + " " + aggregateBAS

	// aggregateUpdateDump is the file `dump bgp updates` names in both frr.conf
	// and frr-sink.conf, and aggregateUpdateDumpHex prints it as hex digits.
	aggregateUpdateDump    = "/tmp/aggregate-updates.mrt"
	aggregateUpdateDumpHex = "od -An -v -tx1 " + aggregateUpdateDump + " | tr -d ' \\n'"

	aggregateWait = 90 * time.Second
	aggregateHold = 5 * time.Second
)

func init() {
	specialCheckers[aggregateFRRScenario] = checkAggregateFRR
}
