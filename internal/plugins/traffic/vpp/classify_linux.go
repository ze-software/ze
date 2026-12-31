// Design: docs/architecture/traffic/followup-vpp-traffic.md -- classify + policer-classify
// pipeline for steering filters (protocol + dscp). Reuses the proven
// firewall/vpp classify shape (table -> session -> interface bind) behind
// trafficvpp's ops seam, extended to multi-class steering (phase 6): all
// filtered classes on one interface share ONE table per distinct field mask
// (each class contributing its own sessions -> its own policer), and
// distinct-mask tables are chained via ClassifyAddDelTable.NextTableIndex.
// Real VPP v25.10 validated the dscp offsets, multi-session steering, and the
// NextTableIndex chain fall-through.

//go:build linux

package trafficvpp

import (
	"fmt"
	"maps"
	"slices"

	"go.fd.io/govpp/binapi/interface_types"

	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/opererr"
)

// noTable is VPP's sentinel for "no classify table" in a
// PolicerClassifySetInterface family slot and for "no chain successor" in a
// table's NextTableIndex.
const noTable = ^uint32(0)

// classifyBinding records the classify state for ONE interface's
// policer-classify feature: the per-family table CHAINS (head first; a miss on
// the head falls through to the next via NextTableIndex) and the filtered
// policers steered to. VPP classify tables have no name, so within one Ze
// process this is what a later Apply unbinds and deletes them by. A new Ze
// process finds them by the tag in their sessions (cleanupStartupOrphans).
type classifyBinding struct {
	ifaceName string // the interface the tables were made for
	swIfIndex interface_types.InterfaceIndex
	ip4Tables []uint32          // chain, head first; empty if no IPv4 steering
	ip6Tables []uint32          // chain, head first; empty if no IPv6 steering
	policers  map[string]uint32 // filtered policer name -> VPP index (for teardown)
}

// classifySteer is one (family, field-match) -> policer steering requirement,
// expanded from a class's filters. A single `filter protocol`/`filter dscp`
// produces one steer per address family (kernel parity: each filter selects in
// both IPv4 and IPv6).
type classifySteer struct {
	fam        classifyFamily
	mask       []byte
	match      []byte
	policerIdx uint32
}

// collectClassSteerings expands one class's steering filters into per-family
// (mask, match) -> policer requirements. Value bounds are the verifier's
// responsibility; filterClassifyVectors returns ok=false for non-steering
// filter types (mark), which are skipped defensively.
func collectClassSteerings(cls traffic.TrafficClass, policerIdx uint32) []classifySteer {
	var out []classifySteer
	for _, f := range cls.Filters {
		for _, fam := range []classifyFamily{classifyIPv4, classifyIPv6} {
			mask, match, ok := filterClassifyVectors(fam, f)
			if !ok {
				continue
			}
			out = append(out, classifySteer{fam: fam, mask: mask, match: match, policerIdx: policerIdx})
		}
	}
	return out
}

// applyInterfaceClassify programs the classify + policer-classify pipeline for
// every filtered class on one interface. Steerings from all filtered classes
// are grouped per family by field mask: one table per distinct mask carries a
// session per (value -> policer), and distinct-mask tables are chained via
// NextTableIndex (head bound; a miss falls through).
//
// previous is what Ze has in the slots of this interface index, whichever
// interface name that was for.
//
// On any step failure the caller's undo list already holds the reversals for
// the policers created before this call; this function appends an undo closure
// immediately after each successful side effect and returns the error so
// applyInterface aborts. The returned binding is recorded by the caller for
// later reconcile.
func applyInterfaceClassify(
	ops vppOps,
	ifaceName string,
	swIfIndex interface_types.InterfaceIndex,
	steerings []classifySteer,
	policers map[string]uint32,
	previous classifyBinding,
	undo *[]func() error,
) (classifyBinding, error) {
	binding := classifyBinding{ifaceName: ifaceName, swIfIndex: swIfIndex, policers: policers}

	offset, ethernet, err := ops.ipOffset(swIfIndex)
	if err != nil {
		return classifyBinding{}, err
	}
	if !ethernet {
		return classifyBinding{}, opererr.New(
			"interface "+ifaceName+" carries no Ethernet frames, so backend vpp cannot apply a class with a match to it",
			"a VPP classify table reads from the first octet of the frame, and the IP header has no fixed place there",
			"delete the match of the classes of "+ifaceName+", or set traffic control backend kernel")
	}
	steerings = steeringsInFrame(steerings, offset)

	ip4Chain, err := buildFamilyChain(ops, classifyIPv4, steerings, undo)
	if err != nil {
		return classifyBinding{}, err
	}
	binding.ip4Tables = ip4Chain

	ip6Chain, err := buildFamilyChain(ops, classifyIPv6, steerings, undo)
	if err != nil {
		return classifyBinding{}, err
	}
	binding.ip6Tables = ip6Chain

	if err := bindClassify(ops, ifaceName, binding, previous, undo); err != nil {
		return classifyBinding{}, err
	}
	return binding, nil
}

// bindClassify puts the chains of next in the family slots of its interface.
// VPP has no replace: an add over a slot in use answers success and changes
// nothing. So the chains Ze put there before come out first, and the interface
// is not policed between the two requests.
func bindClassify(ops vppOps, ifaceName string, next, previous classifyBinding, undo *[]func() error) error {
	swIfIndex := next.swIfIndex
	if err := releaseClassify(ops, ifaceName, swIfIndex, previous, undo); err != nil {
		return err
	}

	head4, head6 := headOrNoTable(next.ip4Tables), headOrNoTable(next.ip6Tables)
	*undo = append(*undo, func() error {
		if _, err := ops.classifyUnbind(swIfIndex, head4, head6); err != nil {
			return fmt.Errorf("unbind the classify tables of %q: %w", ifaceName, err)
		}
		return nil
	})
	bound, err := ops.classifyBind(swIfIndex, head4, head6)
	if err != nil {
		return fmt.Errorf("policer classify bind: %w", err)
	}
	if !bound {
		return slotTakenError(ifaceName)
	}
	return nil
}

// releaseClassify takes the chains of previous out of the family slots of the
// interface that has their index now, and records how to put them back.
//
// Chains made for another interface are not put back: VPP turned policing off
// when it deleted that interface, and a bind would turn it on for this one.
func releaseClassify(ops vppOps, ifaceName string, swIfIndex interface_types.InterfaceIndex, previous classifyBinding, undo *[]func() error) error {
	old4, old6 := headOrNoTable(previous.ip4Tables), headOrNoTable(previous.ip6Tables)
	if old4 == noTable && old6 == noTable {
		return nil
	}
	// Recorded first: an unbind that fails part way can have emptied one slot,
	// and binding a table that is still there changes nothing.
	mustRestore := previous.ifaceName == ifaceName
	*undo = append(*undo, func() error {
		if !mustRestore {
			return nil
		}
		bound, err := ops.classifyBind(swIfIndex, old4, old6)
		if err != nil {
			return fmt.Errorf("restore the classify tables of %q: %w", ifaceName, err)
		}
		if !bound {
			return slotTakenError(ifaceName)
		}
		return nil
	})
	released, err := ops.classifyUnbind(swIfIndex, old4, old6)
	if err != nil {
		return fmt.Errorf("unbind the previous classify tables of %q: %w", ifaceName, err)
	}
	if !released {
		mustRestore = false
	}
	return nil
}

func slotTakenError(ifaceName string) error {
	return opererr.New(
		"interface "+ifaceName+" already has a policer classify table that is not traffic control's",
		"a VPP interface holds one such table for each IP version, and a firewall term with limit-rate uses the IPv4 one on every interface",
		"delete the match of the traffic control classes of "+ifaceName+", delete the limit-rate terms of the firewall, or set traffic control backend kernel")
}

// steeringsInFrame moves the vectors, which translate.go lays out for an
// untagged Ethernet frame, to where the IP header starts in the frames of one
// interface. A QinQ frame moves them by 8 octets, and the last octet any of
// them reads is 23, so they stay inside classifyMaskLen.
func steeringsInFrame(steerings []classifySteer, offset uint8) []classifySteer {
	shift := int(offset) - ethernetHeaderOctets
	if shift == 0 {
		return steerings
	}
	moved := make([]classifySteer, len(steerings))
	for i, s := range steerings {
		moved[i] = s
		moved[i].mask = make([]byte, classifyMaskLen)
		moved[i].match = make([]byte, classifyMaskLen)
		copy(moved[i].mask[shift:], s.mask)
		copy(moved[i].match[shift:], s.match)
	}
	return moved
}

// defaultClassSteerings sends every packet no other session matched to the
// policer of the default class. A mask of zeros matches any packet.
func defaultClassSteerings(policerIdx uint32) []classifySteer {
	return []classifySteer{
		{fam: classifyIPv4, mask: make([]byte, classifyMaskLen), match: make([]byte, classifyMaskLen), policerIdx: policerIdx},
		{fam: classifyIPv6, mask: make([]byte, classifyMaskLen), match: make([]byte, classifyMaskLen), policerIdx: policerIdx},
	}
}

// headOrNoTable returns the chain head (first table) or noTable for an empty
// chain (that family has no steering filter).
func headOrNoTable(chain []uint32) uint32 {
	if len(chain) == 0 {
		return noTable
	}
	return chain[0]
}

// maskGroup collects the sessions that share one classify table (same field
// mask). matches[i] steers to policers[i].
type maskGroup struct {
	mask     []byte
	matches  [][]byte
	policers []uint32
}

// buildFamilyChain creates the classify-table chain for one address family from
// the interface's steerings. Steerings are grouped by mask (deterministically
// ordered by mask bytes so the chain -- and tests -- are stable); each group
// becomes one table with a session per match. Tables are created in REVERSE so
// each one's NextTableIndex can point at the already-created successor. Returns
// the chain head-first ([0] is bound; a miss falls through to [1], ...). An
// empty steering set for the family yields a nil chain.
func buildFamilyChain(
	ops vppOps,
	fam classifyFamily,
	steerings []classifySteer,
	undo *[]func() error,
) ([]uint32, error) {
	groups := groupSteeringsByMask(fam, steerings)
	if len(groups) == 0 {
		return nil, nil
	}
	chain := make([]uint32, len(groups))
	next := noTable
	for i := len(groups) - 1; i >= 0; i-- {
		g := groups[i]
		tableIdx, err := ops.classifyAddDelTable(noTable, g.mask, classifySkipVectors, next, true)
		if err != nil {
			return nil, fmt.Errorf("classify table (%s): %w", familyName(fam), err)
		}
		created := tableIdx
		*undo = append(*undo, func() error {
			_, err := ops.classifyAddDelTable(created, nil, classifySkipVectors, noTable, false)
			return err
		})
		for j, match := range g.matches {
			if err := ops.classifyAddDelSession(tableIdx, g.policers[j], match, true); err != nil {
				return nil, fmt.Errorf("classify session (%s): %w", familyName(fam), err)
			}
		}
		chain[i] = tableIdx
		next = tableIdx
	}
	return chain, nil
}

// groupSteeringsByMask partitions a family's steerings by field mask, preserving
// one table per distinct mask. Groups are ordered by mask bytes, because the
// classes come from the config in no fixed order: a packet that matches a
// protocol class and a dscp class always goes to the protocol class. The mask
// that matches every packet comes last, for what no other table took.
// Within a group, sessions keep their steering order.
func groupSteeringsByMask(fam classifyFamily, steerings []classifySteer) []maskGroup {
	order := make([]string, 0)
	byMask := make(map[string]*maskGroup)
	for _, s := range steerings {
		if s.fam != fam {
			continue
		}
		key := string(s.mask)
		g, ok := byMask[key]
		if !ok {
			g = &maskGroup{mask: s.mask}
			byMask[key] = g
			order = append(order, key)
		}
		g.matches = append(g.matches, s.match)
		g.policers = append(g.policers, s.policerIdx)
	}
	slices.Sort(order)
	matchAll := string(make([]byte, classifyMaskLen))
	if len(order) != 0 && order[0] == matchAll {
		order = append(order[1:], matchAll)
	}
	groups := make([]maskGroup, 0, len(order))
	for _, key := range order {
		groups = append(groups, *byMask[key])
	}
	return groups
}

// classifySlots answers what Ze has in the policer-classify slots of VPP, by
// interface index: an interface that is deleted and made again keeps its name
// and can get another index, and the slot stays with the index.
//
// Called with b.mu held.
func (b *backend) classifySlots() map[interface_types.InterfaceIndex]classifyBinding {
	slots := make(map[interface_types.InterfaceIndex]classifyBinding, len(b.leftClassifySlots)+len(b.interfaceClassifyBindings))
	maps.Copy(slots, b.leftClassifySlots)
	for _, binding := range b.interfaceClassifyBindings {
		slots[binding.swIfIndex] = binding
	}
	return slots
}

// removeOrphanTables removes the classify tables of a Ze process that is gone,
// or of an Apply whose undo did not finish. A table is taken out of the slots of
// every interface first, because nothing records which interface it was for.
func removeOrphanTables(ops vppOps, nameIndex map[string]interface_types.InterfaceIndex, tables []uint32) ([]uint32, error) {
	for _, table := range tables {
		for name, swIfIndex := range nameIndex {
			if _, err := ops.classifyUnbind(swIfIndex, table, table); err != nil {
				return slices.Clone(tables), fmt.Errorf("unbind startup classify table %d from %q: %w", table, name, err)
			}
		}
	}
	for i, table := range tables {
		if _, err := ops.classifyAddDelTable(table, nil, classifySkipVectors, noTable, false); err != nil {
			return slices.Clone(tables[i:]), fmt.Errorf("delete startup classify table %d: %w", table, err)
		}
	}
	return nil, nil
}

// releaseClassifyTables takes the tables of the previous Apply out of the slots
// that no new table took, and answers every previous table that no slot holds
// any more. Every Apply makes new tables, so each previous one goes.
//
// It also answers the slots of interfaces that are gone. VPP keeps the slot of a
// deleted interface and gives its index to a later one, and only the table in
// the slot can clear it, so table and slot stay known until then. No packet
// reaches that table meanwhile: VPP disabled the feature with the interface.
//
// Called with b.mu held.
func (b *backend) releaseClassifyTables(
	ops vppOps,
	nameIndex map[string]interface_types.InterfaceIndex,
	newClassifyBindings map[string]classifyBinding,
	undo *[]func() error,
) (map[interface_types.InterfaceIndex]classifyBinding, []uint32, error) {
	present := make(map[interface_types.InterfaceIndex]string, len(nameIndex))
	for ifaceName, swIfIndex := range nameIndex {
		present[swIfIndex] = ifaceName
	}
	rebound := make(map[interface_types.InterfaceIndex]bool, len(newClassifyBindings))
	for _, binding := range newClassifyBindings {
		rebound[binding.swIfIndex] = true
	}
	left := make(map[interface_types.InterfaceIndex]classifyBinding)
	var released []uint32
	for swIfIndex, previous := range b.classifySlots() {
		// bindClassify already took the previous tables of a rebound interface out.
		if !rebound[swIfIndex] {
			ifaceName, held := present[swIfIndex]
			if !held {
				left[swIfIndex] = previous
				continue
			}
			if err := releaseClassify(ops, ifaceName, swIfIndex, previous, undo); err != nil {
				return nil, nil, err
			}
		}
		released = append(released, previous.ip4Tables...)
		released = append(released, previous.ip6Tables...)
	}
	return left, released, nil
}

// staleClassifyPolicers answers the policers of the previous Apply that no class
// with a match keeps and no class without one took over. Called with b.mu held.
func (b *backend) staleClassifyPolicers(
	newClassifyBindings map[string]classifyBinding,
	newOutputPolicers map[string]map[string]uint32,
) map[string]uint32 {
	stale := make(map[string]uint32)
	for ifaceName, previous := range b.interfaceClassifyBindings {
		for name, policerIdx := range previous.policers {
			if _, keep := newClassifyBindings[ifaceName].policers[name]; keep {
				continue
			}
			// The class lost its match and keeps its policer, now on the output.
			if _, keep := newOutputPolicers[ifaceName][name]; keep {
				continue
			}
			stale[name] = policerIdx
		}
	}
	return stale
}

func familyName(fam classifyFamily) string {
	if fam == classifyIPv6 {
		return "ip6"
	}
	return "ip4"
}
