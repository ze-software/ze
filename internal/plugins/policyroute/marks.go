// Design: docs/architecture/policyroute/policy-routing.md -- marks and next-hop tables, and how they keep their meaning
// Related: translate.go -- the translation that asks for the numbers
// Related: installer.go -- the install that says which numbers are kept and which are used

package policyroute

import (
	"errors"
	"maps"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The mark range, the auto table range and the two bands of priorities are declared
// once, in internal/core/iprule, beside every other range a Ze producer allocates
// from, so the ranges are checked disjoint there.
const (
	fwmarkBase = iprule.PolicyRouteMarkFirst
	fwmarkMax  = iprule.PolicyRouteMarkLast
)

var (
	autoTableBase = iprule.PolicyRouteAutoTables.First
	autoTableMax  = iprule.PolicyRouteAutoTables.Last
)

// nextHopsMax is how many different next hops one configuration may have: half of
// the auto tables, because the tables of the running and of the new configuration
// are both in the kernel during an install.
func nextHopsMax() int {
	return int(autoTableMax-autoTableBase+1) / 2
}

// ruleBand says in which run of priorities a rule goes.
type ruleBand uint8

const (
	bandUnspecified ruleBand = iota
	// bandDefault holds the rules for the interfaces of the default network
	// instance. They come after the rule of the local table.
	bandDefault
	// bandMember holds the rules for the members of named network instances. They
	// come before local delivery, so a term that sets one of their marks MUST leave
	// out the packets for the router itself.
	bandMember
)

func (b ruleBand) priorities() iprule.PriorityRange {
	switch b {
	case bandDefault:
		return iprule.DefaultPolicyPriorities
	case bandMember:
		return iprule.MemberPolicyPriorities
	case bandUnspecified:
	}
	panic("BUG: policyroute: a routing rule with no band of priorities")
}

// rulesMax is how many marks the band has room for: each has one priority.
func (b ruleBand) rulesMax() int {
	band := b.priorities()
	return band.Last - band.First + 1
}

// destination is what one mark leads to: a table or a next hop, the address families
// whose packets go there, and the band of its rule. Every policy rule with the same
// destination shares one mark. The families are part of it because a policy rule with
// no address match marks IPv6 packets too, and has a routing rule for IPv4 alone: if
// it shared a mark with a rule that sends IPv6 to that table, its IPv6 packets would
// go there too.
type destination struct {
	// Table is the table a `table` or `network-instance` action targets, and 0 for a next hop.
	Table uint32
	// NextHop is the gateway of a `next-hop` action, and invalid for a table.
	NextHop netip.Addr
	// Member is the interface that leads to NextHop in a named instance (PolicyAction).
	Member string
	IPv4   bool
	IPv6   bool
	Band   ruleBand
}

func (d destination) hop() nextHopKey { return nextHopKey{NextHop: d.NextHop, Member: d.Member} }

// nextHopKey is what one auto table leads to. One address behind two members is two next
// hops, so two instances never share a table. Member is empty in the default instance.
type nextHopKey struct {
	NextHop netip.Addr
	Member  string
}

// numbers holds the mark of each destination and the auto table of each next hop of
// one configuration.
type numbers struct {
	marks  map[destination]uint32
	tables map[nextHopKey]uint32
}

// over answers the numbers of n and of earlier together. n wins where both have one.
func (n numbers) over(earlier numbers) numbers {
	both := numbers{
		marks:  make(map[destination]uint32, len(n.marks)+len(earlier.marks)),
		tables: make(map[nextHopKey]uint32, len(n.tables)+len(earlier.tables)),
	}
	maps.Copy(both.marks, earlier.marks)
	maps.Copy(both.marks, n.marks)
	maps.Copy(both.tables, earlier.tables)
	maps.Copy(both.tables, n.tables)
	return both
}

// usedNumbers holds the marks and the auto tables the kernel uses at one moment, by
// whatever program.
type usedNumbers struct {
	marks  map[uint32]bool
	tables map[uint32]bool
}

// errNoNumbersLeft says that no mark or no auto table is free. A configuration within
// the limits meets it only when the kernel still holds what earlier ones left.
var errNoNumbersLeft = errors.New("no free number is left")

// allocator gives out the numbers of ONE translation. A destination or a next hop that
// the running configuration has keeps its number. Any other gets a number that neither
// that configuration nor the kernel uses, so no number changes what it leads to while
// both configurations are in the kernel. NOT safe for concurrent use.
type allocator struct {
	kept  numbers
	used  usedNumbers
	given numbers

	nextMark  uint32
	nextTable uint32
}

// newAllocator answers an allocator for a configuration that replaces nothing.
func newAllocator() *allocator {
	return newAllocatorOver(numbers{}, usedNumbers{})
}

// newAllocatorOver answers an allocator for a configuration that replaces the one with
// the kept numbers, in a kernel that uses the used ones.
func newAllocatorOver(kept numbers, used usedNumbers) *allocator {
	busy := usedNumbers{marks: maps.Clone(used.marks), tables: maps.Clone(used.tables)}
	if busy.marks == nil {
		busy.marks = make(map[uint32]bool, len(kept.marks))
	}
	if busy.tables == nil {
		busy.tables = make(map[uint32]bool, len(kept.tables))
	}
	for _, mark := range kept.marks {
		busy.marks[mark] = true
	}
	for _, table := range kept.tables {
		busy.tables[table] = true
	}
	return &allocator{
		kept:      kept,
		used:      busy,
		given:     numbers{marks: make(map[destination]uint32), tables: make(map[nextHopKey]uint32)},
		nextMark:  fwmarkBase,
		nextTable: autoTableBase,
	}
}

func (a *allocator) allocateMark(d destination) (uint32, error) {
	if mark, ok := a.given.marks[d]; ok {
		return mark, nil
	}
	mark, ok := a.kept.marks[d]
	if !ok {
		for a.used.marks[a.nextMark] {
			a.nextMark++
		}
		if a.nextMark > fwmarkMax {
			return 0, noRoom("packet mark")
		}
		mark = a.nextMark
		a.nextMark++
	}
	a.given.marks[d] = mark
	return mark, nil
}

// allocateTable answers the auto table of a next hop, and whether this translation asks
// for it for the first time.
func (a *allocator) allocateTable(hop nextHopKey) (uint32, bool, error) {
	if table, ok := a.given.tables[hop]; ok {
		return table, false, nil
	}
	table, ok := a.kept.tables[hop]
	if !ok {
		for a.used.tables[a.nextTable] {
			a.nextTable++
		}
		if a.nextTable > autoTableMax {
			return 0, false, noRoom("next-hop table")
		}
		table = a.nextTable
		a.nextTable++
	}
	a.given.tables[hop] = table
	return table, true, nil
}

func noRoom(what string) error {
	var problem textbuf.Buffer
	return opererr.Wrap(errNoNumbersLeft,
		problem.Str("policy routing has no free ").Str(what).String(),
		"the kernel still holds routing rules or routes of an earlier configuration that it did not delete",
		policyRouteShowDoctor)
}

// checkLimits refuses a configuration whose destinations do not fit. The limits hold for
// each configuration alone, whatever the running one uses, so whether a commit is
// accepted never depends on what it replaces.
func checkLimits(wanted []destination) error {
	hops := make(map[nextHopKey]bool)
	perBand := make(map[ruleBand]int)
	for _, d := range wanted {
		perBand[d.Band]++
		if d.NextHop.IsValid() {
			hops[d.hop()] = true
		}
	}
	if len(hops) > nextHopsMax() {
		return overLimit(len(hops), "different next hops", nextHopsMax(),
			"each next hop has a routing table of its own, and a commit needs the tables of the old and the new configuration at once",
			"use fewer next hops, or send some rules to a table with `then { table 100; accept; }`")
	}
	for _, band := range slices.Sorted(maps.Keys(perBand)) {
		if perBand[band] <= band.rulesMax() {
			continue
		}
		what := "different destinations"
		if band == bandMember {
			what = "different destinations for the interfaces of network instances"
		}
		return overLimit(perBand[band], what, band.rulesMax(),
			"each table or next hop that a rule sends to has a routing rule of its own",
			"send more of the rules to the same table or next hop")
	}
	return nil
}

func overLimit(count int, what string, limit int, why, fix string) error {
	var problem textbuf.Buffer
	problem.Str("policy routing needs ").Int(int64(count)).Byte(' ').Str(what).
		Str(", and the limit is ").Int(int64(limit))
	return opererr.New(problem.String(), why, fix)
}
