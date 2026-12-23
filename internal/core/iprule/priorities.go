// Design: docs/architecture/policyroute/policy-routing.md -- the one table of rule priorities
// Related: iprule.go -- the rule types and table ranges
// Related: marks.go -- the packet marks the rules match

package iprule

// The priorities of the routing rules on a Ze router, declared once. The kernel
// reads the rules from the lowest number to the highest, so these numbers decide
// which rule sees a packet first. RuleLayout gives them as one table.
//
// The layout is the same with and without a named network instance, but for the
// rule of the local table: it moves from LocalPriority to
// LocalPriorityWithInstance, so that the rules of the policies on members and the
// l3mdev rule come before local delivery.
//
// Every owner takes its numbers from here: internal/plugins/fib/kernel (MPLS),
// internal/plugins/policyroute, internal/plugins/routingtable (operator rules) and
// the IKE engine. The kernel backend of the interface component can add the l3mdev rule
// and move the local rule, and nothing asks it to yet.
const (
	// LocalPriority is where the kernel puts the rule of the local table.
	LocalPriority = 0
	// L3mdevPriority is where the kernel puts the l3mdev rule, which sends a packet
	// of a network instance to the table of that instance.
	L3mdevPriority = 1000
	// LocalPriorityWithInstance is where the rule of the local table goes while a
	// named network instance exists.
	LocalPriorityWithInstance = 1001
	// MPLSSelectorPriority is the rule that sends a marked bypass packet to its
	// private table.
	MPLSSelectorPriority = 1010
	// MPLSGuardPriority is the unreachable rule behind the selectors.
	MPLSGuardPriority = 1011
	// IPsecSourceGuardPriority is the rule of the IKE engine's source guard. It sits
	// after the rule of the local table in both of its places, so a packet for one of
	// the box's own addresses is still delivered locally, and before main.
	IPsecSourceGuardPriority = 30000
	// MainPriority and DefaultPriority are where the kernel puts the rules of its
	// main and default tables.
	MainPriority    = 32766
	DefaultPriority = 32767
)

// PriorityRange is a run of rule priorities, First and Last included.
type PriorityRange struct {
	First int
	Last  int
}

// Contains reports whether priority is inside the range.
func (r PriorityRange) Contains(priority int) bool {
	return priority >= r.First && priority <= r.Last
}

var (
	// MemberPolicyPriorities holds the policy routing rules for the interfaces of
	// named network instances, in front of the l3mdev rule.
	MemberPolicyPriorities = PriorityRange{First: 100, Last: 999}
	// DefaultPolicyPriorities holds the policy routing rules of the default network
	// instance.
	DefaultPolicyPriorities = PriorityRange{First: 10000, Last: 19999}
	// OperatorPrioritiesLower and OperatorPrioritiesUpper are the two ranges an
	// operator rule may use, one on each side of DefaultPolicyPriorities. The upper
	// one holds IPsecSourceGuardPriority, which is no operator's:
	// OperatorPriority judges one number.
	OperatorPrioritiesLower = PriorityRange{First: 1100, Last: 9999}
	OperatorPrioritiesUpper = PriorityRange{First: 20000, Last: 32765}
)

// OperatorPriority reports whether an operator rule may have this priority.
func OperatorPriority(priority int) bool {
	if priority == IPsecSourceGuardPriority {
		return false
	}
	return OperatorPrioritiesLower.Contains(priority) || OperatorPrioritiesUpper.Contains(priority)
}

// RuleUse says what the rules of one run of priorities do.
type RuleUse uint8

const (
	RuleUseUnspecified RuleUse = iota
	RuleUseLocal
	RuleUseMemberPolicy
	RuleUseL3mdev
	RuleUseMPLSSelector
	RuleUseMPLSGuard
	RuleUseOperator
	RuleUseDefaultPolicy
	RuleUseIPsecSourceGuard
	RuleUseMain
	RuleUseDefault
)

// RuleBand is one row of the table of priorities.
type RuleBand struct {
	PriorityRange
	Use RuleUse
}

// RuleLayout answers the table of priorities, lowest first, for a router with a
// named network instance or for one without. The upper operator range gives two
// rows, one on each side of the IPsec source guard.
func RuleLayout(withInstance bool) []RuleBand {
	local := RuleBand{single(LocalPriority), RuleUseLocal}
	members := RuleBand{MemberPolicyPriorities, RuleUseMemberPolicy}
	l3mdev := RuleBand{single(L3mdevPriority), RuleUseL3mdev}

	bands := make([]RuleBand, 0, 12)
	if withInstance {
		local.PriorityRange = single(LocalPriorityWithInstance)
		bands = append(bands, members, l3mdev, local)
	} else {
		bands = append(bands, local, members, l3mdev)
	}
	return append(bands,
		RuleBand{single(MPLSSelectorPriority), RuleUseMPLSSelector},
		RuleBand{single(MPLSGuardPriority), RuleUseMPLSGuard},
		RuleBand{OperatorPrioritiesLower, RuleUseOperator},
		RuleBand{DefaultPolicyPriorities, RuleUseDefaultPolicy},
		RuleBand{PriorityRange{OperatorPrioritiesUpper.First, IPsecSourceGuardPriority - 1}, RuleUseOperator},
		RuleBand{single(IPsecSourceGuardPriority), RuleUseIPsecSourceGuard},
		RuleBand{PriorityRange{IPsecSourceGuardPriority + 1, OperatorPrioritiesUpper.Last}, RuleUseOperator},
		RuleBand{single(MainPriority), RuleUseMain},
		RuleBand{single(DefaultPriority), RuleUseDefault},
	)
}

func single(priority int) PriorityRange {
	return PriorityRange{First: priority, Last: priority}
}
