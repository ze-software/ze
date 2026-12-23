// Design: docs/architecture/policyroute/policy-routing.md -- the priorities, marks and interfaces an operator rule may use
// Related: rule.go -- parseRoutingRules, which asks here
// Related: register.go -- parseRoutingTableSections, which reads the network instances

package routingtable

import (
	"math"

	"github.com/ze-software/ze/internal/core/iprule"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// freeMarkFix ends a fix: with the default mark-mask this mark is outside the ranges
// of Ze.
const freeMarkFix = " mark 0x1"

// writeOperatorPriorities writes the priorities an operator rule may have, as the
// refusals and the guide give them: "1100 to 9999, or 20000 to 32765 but not 30000".
func writeOperatorPriorities(b *textbuf.Buffer) {
	lower, upper := iprule.OperatorPrioritiesLower, iprule.OperatorPrioritiesUpper
	b.Int(int64(lower.First)).Str(" to ").Int(int64(lower.Last)).
		Str(", or ").Int(int64(upper.First)).Str(" to ").Int(int64(upper.Last)).
		Str(" but not ").Int(iprule.IPsecSourceGuardPriority)
}

func operatorPrioritiesText() string {
	var b textbuf.Buffer
	writeOperatorPriorities(&b)
	return b.String()
}

// operatorPriorityFix is the command that gives rule name a priority Ze accepts, in
// the operator range nearest to the one it asked for.
func operatorPriorityFix(name string, asked int64) string {
	first := iprule.OperatorPrioritiesLower.First
	if asked > int64(iprule.OperatorPrioritiesLower.Last) {
		first = iprule.OperatorPrioritiesUpper.First
	}
	var b textbuf.Buffer
	b.Str(setRoutingRulePrefix).Str(name).Str(" priority ").Int(int64(first))
	return b.String()
}

// checkOperatorPriority refuses a priority that no operator rule may have. The order
// of the rules is the same on every router, with network instances and without.
func checkOperatorPriority(name string, priority int64) error {
	lowest, highest := int64(iprule.OperatorPrioritiesLower.First), int64(iprule.OperatorPrioritiesUpper.Last)
	inRange := priority >= lowest && priority <= highest
	if inRange && iprule.OperatorPriority(int(priority)) {
		return nil
	}
	owner := "Ze"
	if priority <= iprule.LocalPriority || priority > highest {
		owner = "the Linux kernel"
	}
	var problem, why textbuf.Buffer
	problem.Str(routingRulePrefix).Str(name).Str(" has priority ").Int(priority).
		Str(", and that priority belongs to ").Str(owner)
	if priority < lowest {
		why.Str("it is below minimum ").Int(lowest).Str(". ")
	}
	why.Str("Use ")
	writeOperatorPriorities(&why)
	return opererr.New(problem.String(), why.String(), operatorPriorityFix(name, priority))
}

func markRangeText(r iprule.MarkRange) string {
	return formatHexUint32(r.First) + "-" + formatHexUint32(r.Last)
}

// checkOperatorMark refuses a mark and mask that can match a packet Ze marks. Such a
// rule and Ze's own would both match the packet, and its priority would then decide
// which table a policy or an MPLS bypass uses.
func checkOperatorMark(name string, mark, mask uint32) error {
	reserved, matches := iprule.ReservedMark(mark, mask)
	// refuse-by-default: guards parseRoutingRuleMarkFields -- a mark that no packet of Ze has is the operator's to use.
	if !matches {
		return nil
	}
	owner := "policy routing"
	if reserved == iprule.MPLSContextMarks {
		owner = "the MPLS bypass"
	}
	var problem, why textbuf.Buffer
	problem.Str(routingRulePrefix).Quoted(name).Str(": mark ").Str(formatHexUint32(mark)).
		Str(" with mark-mask ").Str(formatHexUint32(mask)).
		Str(" can match the packet marks ").Str(markRangeText(reserved)).Str(", which belong to ").Str(owner)
	why.Str("no mark of Ze has bit ").Str(iprule.FreeMarkBitsText()).
		Str(", so a mark and mark-mask that ask for one of these bits are accepted. So is a full mark-mask with a mark outside ")
	for i, r := range iprule.ZeMarkRanges() {
		if i > 0 {
			why.Str(" and ")
		}
		why.Str(markRangeText(r))
	}
	set := setRoutingRulePrefix + name
	fullMask := set + " mark-mask 0xffffffff"
	fix := set + freeMarkFix
	if mask != math.MaxUint32 {
		fix = fullMask
		if _, still := iprule.ReservedMark(mark, math.MaxUint32); still {
			fix = set + freeMarkFix + ", then " + fullMask
		}
	}
	return opererr.New(problem.String(), why.String(), fix)
}

// networkInstances reads the names of the network instances of one delivery. A
// delivery with no network section has none.
func networkInstances(sections []sdk.ConfigSection) (map[string]bool, error) {
	names := make(map[string]bool)
	for _, section := range sections {
		if section.Root != ni.ConfigRoot {
			continue
		}
		instances, err := ni.ParseConfig(section.Data)
		if err != nil {
			return nil, err
		}
		for _, instance := range instances.Named() {
			names[instance.Name] = true
		}
	}
	return names, nil
}

// checkInputInstances refuses a rule whose input interface is the device of a network
// instance. The l3mdev rule comes before every operator rule, and the table of an
// instance ends the lookup of each of its packets, so the rule would never act.
func checkInputInstances(rules []routingRule, instances map[string]bool) error {
	for i := range rules {
		instance := rules[i].InputInterface
		if !instances[instance] {
			continue
		}
		var problem, why textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(rules[i].Name).
			Str(": input-interface ").Quoted(instance).Str(" is a network instance")
		why.Str("the routes of ").Str(instance).Str(" end each lookup of its packets before a routing rule is read. ").
			Str("Use a policy route that names the interfaces of ").Str(instance).Str(", and delete this rule")
		return opererr.New(problem.String(), why.String(), "delete routing rule "+rules[i].Name)
	}
	return nil
}
