// Design: docs/architecture/policyroute/policy-routing.md -- rtnetlink ip rule and route management
// Related: iprule_linux.go -- the rtnetlink encoding of Mark and Source
// Related: instance_linux.go -- the rtnetlink encoding of L3mdev and Local
// Related: priorities.go -- the table of rule priorities
// Related: marks.go -- the packet marks Ze reserves
//
// Package iprule builds Linux fib rules (`ip rule`) for every Ze producer that
// steers traffic into a routing table of its own, and declares the table ranges
// those producers allocate from, the priorities of the rules and the packet marks
// they match. It is a core leaf: a gated plugin (policyroute) and a gated component
// (the IKE engine) both use it, and neither may import the other.
package iprule

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/rtproto"
)

// Mark is a kernel fwmark rule: `fwmark <Mark>/<Mask> [iif <IifName>] lookup <Table>`
// at Priority. Family is unix.AF_INET or unix.AF_INET6; zero defaults to IPv4 so
// existing callers that omit Family retain IPv4 behavior.
type Mark struct {
	Priority int
	Mark     uint32
	Mask     uint32
	Table    uint32
	Family   int
	IifName  string
}

// Source is a source-prefix rule: `from <From> lookup <Table>` at Priority. The
// rule's family is the prefix's: an IPv4 prefix makes an IPv4 rule, an IPv6 prefix
// an IPv6 rule. A 4-in-6 prefix is refused rather than guessed at.
type Source struct {
	Priority int
	From     netip.Prefix
	Table    uint32
}

// L3mdev is the rule that sends each packet of a network instance to the table of
// that instance, at L3mdevPriority. One rule serves every instance. The kernel adds
// it for both families with the first VRF device of a network namespace, and never
// again there. Family is unix.AF_INET or unix.AF_INET6, and any other value is
// refused.
type L3mdev struct {
	Family int
}

// Local is the rule of the local table, which delivers a packet for one of the
// router's own addresses. Family is unix.AF_INET or unix.AF_INET6, and any other
// value is refused.
type Local struct {
	Family int
	// WithInstance puts the rule where it belongs while a named network instance
	// exists. Without it the rule is the kernel's own, at LocalPriority.
	WithInstance bool
}

// Priority answers where the rule goes.
func (r Local) Priority() int {
	if r.WithInstance {
		return LocalPriorityWithInstance
	}
	return LocalPriority
}

// TableRange is a run of routing table IDs held for one Ze use, First and Last
// included.
type TableRange struct {
	First uint32
	Last  uint32
}

// Contains reports whether table is inside the range.
func (r TableRange) Contains(table uint32) bool {
	return table >= r.First && table <= r.Last
}

// Overlaps reports whether the two ranges share a table ID.
func (r TableRange) Overlaps(other TableRange) bool {
	return r.First <= other.Last && other.First <= r.Last
}

// The table ranges Ze reserves. Each is declared once, here, so a new producer is
// checked against every other (TestTableRangesAreDisjoint). An operator table ID is
// refused inside any of them (Reserved), except the one of a network instance, which
// MUST be in VRFTables.
var (
	// VRFTables holds the table of each network instance. The operator gives the
	// instance its number, and networkinstance.ValidateTableID refuses one outside
	// this range. The table of a `routing table` entry or of a policy's `then table`
	// is refused inside it (Reserved), so neither shares a table with an instance.
	VRFTables = TableRange{First: 1000, Last: 1999}
	// PolicyRouteAutoTables is where the policy routing plugin places its auto
	// tables, one per next hop.
	PolicyRouteAutoTables = TableRange{First: 2000, Last: 2999}
	// IPsecSourceGuardTables is where the IKE engine places one table per bound
	// XFRM interface, for the IPv6 tunnel-source guard.
	IPsecSourceGuardTables = TableRange{First: 3000, Last: 3999}
)

// ZeTableRanges lists every range above.
func ZeTableRanges() []TableRange {
	return []TableRange{VRFTables, PolicyRouteAutoTables, IPsecSourceGuardTables}
}

// Reserved answers the Ze range that holds table, and false when no range does. An
// operator table inside one is refused: Ze would overwrite or flush it.
func Reserved(table uint32) (TableRange, bool) {
	for _, r := range ZeTableRanges() {
		if r.Contains(table) {
			return r, true
		}
	}
	return TableRange{}, false
}

// Route is one route in a table a Ze producer owns: a device route to Dst through
// the link at LinkIndex, or, with Unreachable, an unreachable route that answers a
// sender with an error instead of falling through to another table. Protocol names
// the producer, so a delete matches only Ze's own route.
//
// A route with a lower Metric wins over one with a higher Metric to the same Dst. Metric
// 0 names none: a write gets the default of the kernel, which is 0 for IPv4 and 1024 for
// IPv6, and a delete matches a route of any metric.
type Route struct {
	Table       uint32
	Dst         netip.Prefix
	LinkIndex   int
	Unreachable bool
	Protocol    rtproto.Proto
	Metric      uint32
}

// UnreachableDefaultMetric is the metric of the unreachable default route in the table
// of a network instance, the value the VRF guide of the kernel gives. Every other
// default route of the table has a lower metric and wins over it.
const UnreachableDefaultMetric uint32 = 4278198272
