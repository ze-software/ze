// Design: docs/architecture/policyroute/policy-routing.md -- standalone routing rule parsing and validation
// Related: rule_reconcile.go -- kernel iprule.Mark reconciler
// Related: cmd_show.go -- show routing rule command handler

package routingtable

import (
	"cmp"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/opererr"
	rt "github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	routingRuleConfigPath = rt.ConfigRoot + " " + rt.RuleListKey

	routingRuleNameLenMax     = 63
	routingRulePriorityMin    = 1
	routingRulePriorityMax    = 32765
	routingRuleIfaceLenMax    = 15
	routingRuleDefaultMask    = math.MaxUint32
	familyNameIPv4            = "ipv4"
	familyNameIPv6            = "ipv6"
	familyNameUnspecified     = "unspecified"
	routingRulePrefix         = "routing rule "
	setRoutingRulePrefix      = "set routing rule "
	routingRulePriorityFix    = " priority <1-29999 or 30001-32765>"
	routingRuleMarkRangeLabel = "0x50000-0x5ffff"
)

// RuleFamily identifies the Linux IP address family of a standalone routing rule.
type RuleFamily uint8

const (
	// RuleFamilyUnspecified is the invalid zero value.
	RuleFamilyUnspecified RuleFamily = iota
	// RuleFamilyIPv4 targets the Linux IPv4 FIB rule table (AF_INET).
	RuleFamilyIPv4
	// RuleFamilyIPv6 targets the Linux IPv6 FIB rule table (AF_INET6).
	RuleFamilyIPv6
)

// String returns the operator-facing family name ("ipv4" or "ipv6").
func (f RuleFamily) String() string {
	switch f {
	case RuleFamilyIPv4:
		return familyNameIPv4
	case RuleFamilyIPv6:
		return familyNameIPv6
	case RuleFamilyUnspecified:
		return familyNameUnspecified
	default:
		panic("BUG: routingtable: invalid RuleFamily value")
	}
}

// routingRule is one validated standalone mark-based policy routing rule
// (`routing { rule <name> { ... } }`).
type routingRule struct {
	Name           string
	Priority       uint32
	Family         RuleFamily
	Mark           uint32
	MarkMask       uint32
	InputInterface string
	Table          string
	TableID        uint32
}

type familyPriorityKey struct {
	family   RuleFamily
	priority uint32
}

// parseRuleFamily converts a configured family string into a typed RuleFamily.
func parseRuleFamily(raw string) (RuleFamily, bool) {
	switch raw {
	case familyNameIPv4:
		return RuleFamilyIPv4, true
	case familyNameIPv6:
		return RuleFamilyIPv6, true
	default:
		return RuleFamilyUnspecified, false
	}
}

// parseRoutingRules parses and validates the `routing { rule ... }` config JSON
// against the candidate routing table map.
func parseRoutingRules(jsonData string, tables map[string]uint32) ([]routingRule, error) {
	if strings.TrimSpace(jsonData) == "" {
		return nil, nil
	}
	var tree map[string]any
	if err := json.Unmarshal([]byte(jsonData), &tree); err != nil {
		return nil, opererr.Wrap(err,
			"routing rule: failed to parse configuration JSON",
			"the delivered routing config section is not valid JSON",
			"check routing rule syntax with ze config validate",
		)
	}

	rawRouting, hasRouting := tree[rt.ConfigRoot]
	// refuse-by-default: guards parseRoutingTableSections -- an empty reload payload "{}" removes all routing rules.
	if !hasRouting {
		return nil, nil
	}
	routingMap, ok := rawRouting.(map[string]any)
	if !ok {
		return nil, opererr.New(
			"routing rule: routing configuration root must be an object",
			"delivered routing section is not a keyed map",
			"check routing rule syntax with ze config validate",
		)
	}

	rawVal, exists := routingMap[rt.RuleListKey]
	// refuse-by-default: guards parseRoutingTableSections -- a routing section without a rule list removes all routing rules.
	if !exists {
		return nil, nil
	}
	rawRules, ok := rawVal.(map[string]any)
	if !ok {
		return nil, opererr.New(
			"routing rule: configuration list must be a map of named rules",
			"delivered routing rule section is not a keyed map",
			"check routing rule syntax with ze config validate",
		)
	}
	if len(rawRules) == 0 {
		return nil, nil
	}

	rules := make([]routingRule, 0, len(rawRules))
	seen := make(map[familyPriorityKey]string, len(rawRules))

	for _, name := range slices.Sorted(maps.Keys(rawRules)) {
		rule, err := parseOneRoutingRule(name, rawRules[name], tables)
		if err != nil {
			return nil, err
		}

		key := familyPriorityKey{family: rule.Family, priority: rule.Priority}
		if prev, dup := seen[key]; dup {
			var problem, why, fix textbuf.Buffer
			problem.Str(routingRulePrefix).Quoted(name).
				Str(": duplicate priority ").Uint32(rule.Priority).
				Str(" in family ").Str(rule.Family.String())
			why.Str(routingRulePrefix).Quoted(prev).
				Str(" already uses priority ").Uint32(rule.Priority).
				Str(" in family ").Str(rule.Family.String())
			fix.Str(setRoutingRulePrefix).Str(name).Str(routingRulePriorityFix)
			return nil, opererr.New(problem.String(), why.String(), fix.String())
		}
		seen[key] = name
		rules = append(rules, rule)
	}

	slices.SortFunc(rules, compareRoutingRules)
	return rules, nil
}

func compareRoutingRules(a, b routingRule) int {
	if c := cmp.Compare(a.Family, b.Family); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Priority, b.Priority); c != 0 {
		return c
	}
	return cmp.Compare(a.Name, b.Name)
}

func parseOneRoutingRule(name string, raw any, tables map[string]uint32) (routingRule, error) {
	if err := validateRoutingRuleName(name); err != nil {
		return routingRule{}, err
	}
	entry, ok := raw.(map[string]any)
	if !ok {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": entry must be a configuration block")
		return routingRule{}, opererr.New(
			problem.String(),
			"each routing rule entry must be a block containing priority, family, mark, and table",
			setRoutingRulePrefix+name+" priority 100",
		)
	}

	priority, err := parseRoutingRulePriority(name, entry["priority"])
	if err != nil {
		return routingRule{}, err
	}

	family, err := parseRoutingRuleFamilyField(name, entry["family"])
	if err != nil {
		return routingRule{}, err
	}

	mark, markMask, err := parseRoutingRuleMarkFields(name, entry["mark"], entry["mark-mask"])
	if err != nil {
		return routingRule{}, err
	}

	iif, err := parseRoutingRuleInputInterface(name, entry["input-interface"])
	if err != nil {
		return routingRule{}, err
	}

	tableName, tableID, err := parseRoutingRuleTable(name, entry["table"], tables)
	if err != nil {
		return routingRule{}, err
	}

	return routingRule{
		Name:           name,
		Priority:       priority,
		Family:         family,
		Mark:           mark,
		MarkMask:       markMask,
		InputInterface: iif,
		Table:          tableName,
		TableID:        tableID,
	}, nil
}

func validateRoutingRuleName(name string) error {
	if name == "" {
		return opererr.New(
			"routing rule entry is missing a name",
			"every routing rule requires a non-empty name (1 to 63 characters)",
			"set routing rule <name> priority 100",
		)
	}
	if len(name) > routingRuleNameLenMax {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": name exceeds 63 characters")
		return opererr.New(
			problem.String(),
			"routing rule names are limited to 1..63 characters",
			"rename the routing rule to 63 characters or fewer",
		)
	}
	return nil
}

func parseRoutingRulePriority(name string, raw any) (uint32, error) {
	priorityNum, ok := configvalue.Int(raw)
	if !ok {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": missing or invalid priority")
		return 0, opererr.New(
			problem.String(),
			"every routing rule requires an integer priority between 1 and 32765",
			setRoutingRulePrefix+name+" priority 100",
		)
	}
	if priorityNum < routingRulePriorityMin {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": priority ").Int(priorityNum).Str(" is below minimum 1")
		return 0, opererr.New(
			problem.String(),
			"priority 0 is reserved for the Linux kernel local table rule",
			setRoutingRulePrefix+name+routingRulePriorityFix,
		)
	}
	if priorityNum > routingRulePriorityMax {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": priority ").Int(priorityNum).Str(" exceeds maximum 32765")
		return 0, opererr.New(
			problem.String(),
			"priorities 32766 and 32767 are reserved for the Linux kernel main and default table rules",
			setRoutingRulePrefix+name+routingRulePriorityFix,
		)
	}
	if priorityNum == iprule.IPsecSourceGuardPriority {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": priority 30000 is reserved")
		return 0, opererr.New(
			problem.String(),
			"priority 30000 is reserved for the IPsec source-guard rule",
			setRoutingRulePrefix+name+routingRulePriorityFix,
		)
	}
	return uint32(priorityNum), nil
}

func parseRoutingRuleFamilyField(name string, raw any) (RuleFamily, error) {
	rawText, ok := raw.(string)
	if !ok {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": missing family")
		return RuleFamilyUnspecified, opererr.New(
			problem.String(),
			"every routing rule must set family to ipv4 or ipv6",
			setRoutingRulePrefix+name+" family ipv4",
		)
	}
	family, valid := parseRuleFamily(rawText)
	if !valid {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": invalid family ").Quoted(rawText)
		return RuleFamilyUnspecified, opererr.New(
			problem.String(),
			"family must be ipv4 or ipv6",
			setRoutingRulePrefix+name+" family ipv4",
		)
	}
	return family, nil
}

func parseRoutingRuleMarkFields(name string, rawMark, rawMask any) (uint32, uint32, error) {
	mark, present, err := parseMarkUint32(rawMark)
	if !present {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": missing mark")
		return 0, 0, opererr.New(
			problem.String(),
			"every routing rule requires a non-zero 32-bit packet fwmark",
			setRoutingRulePrefix+name+" mark 0x1",
		)
	}
	if err != nil {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": invalid mark")
		return 0, 0, opererr.Wrap(err,
			problem.String(),
			"mark must be an unsigned 32-bit integer in hexadecimal (0x...) or decimal form",
			setRoutingRulePrefix+name+" mark 0x1",
		)
	}
	if mark == 0 {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": mark must be non-zero")
		return 0, 0, opererr.New(
			problem.String(),
			"a zero mark would match unmarked packets instead of policy-marked traffic",
			setRoutingRulePrefix+name+" mark 0x1",
		)
	}

	markMask := uint32(routingRuleDefaultMask)
	if rawMask != nil {
		parsedMask, maskPresent, maskErr := parseMarkUint32(rawMask)
		if maskErr != nil {
			var problem textbuf.Buffer
			problem.Str(routingRulePrefix).Quoted(name).Str(": invalid mark-mask")
			return 0, 0, opererr.Wrap(maskErr,
				problem.String(),
				"mark-mask must be a non-zero unsigned 32-bit integer in hexadecimal (0x...) or decimal form",
				setRoutingRulePrefix+name+" mark-mask 0xffffffff",
			)
		}
		if maskPresent {
			if parsedMask == 0 {
				var problem textbuf.Buffer
				problem.Str(routingRulePrefix).Quoted(name).Str(": mark-mask must be non-zero")
				return 0, 0, opererr.New(
					problem.String(),
					"a zero bitmask ignores every bit of the packet mark",
					setRoutingRulePrefix+name+" mark-mask 0xffffffff",
				)
			}
			markMask = parsedMask
		}
	}

	masked := mark & markMask
	if masked == 0 {
		var problem, fix textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).
			Str(": mark ").Str(formatHexUint32(mark)).
			Str(" and mark-mask ").Str(formatHexUint32(markMask)).
			Str(" have no overlapping bits")
		fix.Str(setRoutingRulePrefix).Str(name).Str(" mark-mask 0xffffffff")
		return 0, 0, opererr.New(
			problem.String(),
			"Linux fib_rule_match compares (mark ^ flowi_mark) & mark_mask == 0, so disjoint mark and mark-mask bits match unmarked packets (0x0)",
			fix.String(),
		)
	}
	if markOverlapsPolicyRoute(mark) {
		return 0, 0, policyRouteMarkOverlapError(name, mark)
	}
	if markOverlapsPolicyRoute(masked) {
		return 0, 0, policyRouteMarkOverlapError(name, masked)
	}
	return mark, markMask, nil
}

func markOverlapsPolicyRoute(mark uint32) bool {
	if mark < iprule.PolicyRouteMarkFirst {
		return false
	}
	return mark <= iprule.PolicyRouteMarkLast
}

func policyRouteMarkOverlapError(name string, mark uint32) error {
	var problem, fix textbuf.Buffer
	problem.Str(routingRulePrefix).Quoted(name).
		Str(": mark ").Str(formatHexUint32(mark)).
		Str(" overlaps reserved policyroute range ").Str(routingRuleMarkRangeLabel)
	fix.Str(setRoutingRulePrefix).Str(name).Str(" mark 0x1")
	return opererr.New(
		problem.String(),
		"fwmarks "+routingRuleMarkRangeLabel+" are reserved for policy-based routing (policy route)",
		fix.String(),
	)
}

func parseMarkUint32(raw any) (uint32, bool, error) {
	if raw == nil {
		return 0, false, nil
	}
	if v, isString := raw.(string); isString {
		s := strings.TrimSpace(v)
		if s == "" {
			return 0, false, nil
		}
		val, err := parseUint32Literal(s)
		if err != nil {
			return 0, true, err
		}
		return val, true, nil
	}
	n, ok := configvalue.Int(raw)
	if !ok {
		return 0, true, opererr.New(
			"mark value is not a string or integer",
			"mark values must be hexadecimal (0x...) or decimal integers",
			"use a hex value such as 0x1 or a decimal integer",
		)
	}
	if n < 0 {
		return 0, true, opererr.New(
			"mark value cannot be negative",
			"fwmark values are unsigned 32-bit integers",
			"use a positive value between 1 and 0xffffffff",
		)
	}
	if n > math.MaxUint32 {
		return 0, true, opererr.New(
			"mark value exceeds uint32 maximum",
			"fwmark values are unsigned 32-bit integers (max 0xffffffff)",
			"use a value between 1 and 0xffffffff",
		)
	}
	return uint32(n), true, nil
}

func parseUint32Literal(s string) (uint32, error) {
	var n uint64
	var err error
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		n, err = strconv.ParseUint(s[2:], 16, 32)
	} else {
		n, err = strconv.ParseUint(s, 10, 32)
	}
	if err != nil {
		return 0, err
	}
	return uint32(n), nil
}

func parseRoutingRuleInputInterface(name string, raw any) (string, error) {
	if raw == nil {
		return "", nil
	}
	iif, ok := raw.(string)
	if !ok {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": invalid input-interface")
		return "", opererr.New(
			problem.String(),
			"input-interface must be a Linux interface name string (1 to 15 characters)",
			setRoutingRulePrefix+name+" input-interface eth0",
		)
	}
	if iif == "" {
		return "", nil
	}
	if len(iif) > routingRuleIfaceLenMax {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": input-interface ").Quoted(iif).Str(" exceeds 15 characters")
		return "", opererr.New(
			problem.String(),
			"Linux interface names are limited to 15 characters (IFNAMSIZ-1)",
			setRoutingRulePrefix+name+" input-interface <name>",
		)
	}
	for _, r := range iif {
		if unicode.IsSpace(r) {
			return "", invalidInputInterfaceError(name, iif)
		}
		if unicode.IsControl(r) {
			return "", invalidInputInterfaceError(name, iif)
		}
		if r == '/' {
			return "", invalidInputInterfaceError(name, iif)
		}
	}
	return iif, nil
}

func invalidInputInterfaceError(name, iif string) error {
	var problem textbuf.Buffer
	problem.Str(routingRulePrefix).Quoted(name).Str(": invalid input-interface ").Quoted(iif)
	return opererr.New(
		problem.String(),
		"Linux interface names cannot contain whitespace, slashes, or control characters",
		setRoutingRulePrefix+name+" input-interface <name>",
	)
}

func parseRoutingRuleTable(name string, raw any, tables map[string]uint32) (string, uint32, error) {
	tableName, ok := raw.(string)
	if !ok {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": missing table")
		return "", 0, opererr.New(
			problem.String(),
			"every routing rule must target a configured routing table entry",
			setRoutingRulePrefix+name+" table <table-name>",
		)
	}
	if tableName == "" {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": table name is empty")
		return "", 0, opererr.New(
			problem.String(),
			"every routing rule must target a configured routing table entry",
			setRoutingRulePrefix+name+" table <table-name>",
		)
	}
	if tableName == rt.MainTableName {
		var problem textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": table \"default\" is built-in and cannot be targeted by routing rule")
		return "", 0, opererr.New(
			problem.String(),
			"routing rule targets an operator-defined routing table entry rather than the built-in main table",
			setRoutingRulePrefix+name+" table <table-name>",
		)
	}
	tableID, exists := tables[tableName]
	if !exists {
		var problem, fix textbuf.Buffer
		problem.Str(routingRulePrefix).Quoted(name).Str(": routing table ").Quoted(tableName).Str(" is not defined")
		fix.Str("set routing table ").Str(tableName).Str(" id 100 or delete routing rule ").Str(name)
		return "", 0, opererr.New(
			problem.String(),
			"every routing rule must reference an existing routing table entry; deleting a referenced table is refused",
			fix.String(),
		)
	}
	return tableName, tableID, nil
}

// formatHexUint32 formats v as lowercase "0x..." hexadecimal.
func formatHexUint32(v uint32) string {
	var buf [10]byte
	buf[0] = '0'
	buf[1] = 'x'
	return string(strconv.AppendUint(buf[:2], uint64(v), 16))
}
