// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- VPP classify pipeline for rate limits
// Related: classify.go -- what a term becomes, with no VPP call
// Related: limit_layout_linux.go -- the sessions of each table of a chain
// Related: limit_place_linux.go -- the interfaces a limit can apply to
// Related: ops_limit_linux.go -- the VPP calls
// Related: backend_linux.go -- reconcileWithOps, which orders the limits and the ACLs
// Related: restored_linux.go -- forgetRestartedProcess, which drops limitState
//
// An interface is bound to a root table with no session. The root sends every
// packet on to a chain of tables (limitChain), and one VPP call puts tables in
// the chain. So a reload changes the limits without a moment in which a packet
// meets none: the new tables go in front of the previous ones, and the previous
// ones come out only after the ACLs changed.

//go:build linux

package firewallvpp

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"go.fd.io/govpp/adapter"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/policer"

	"github.com/ze-software/ze/internal/core/opererr"
)

// limitChain holds the tables that the packets of an interface go through, in
// order. Each step ends the walk for the packets it hits:
//
//	root   no packet: it is what the interface is bound to
//	first  a packet with a TCP, UDP or ICMP header that a term limits
//	gate   every other packet that is not a later fragment, with no limit
//	later  a later fragment that the ACL rule of a limited term takes
//
// A packet that no step hits passes with no limit. The ACLs accepted it, so VPP
// MUST NOT drop it here, also when Ze does not know where its IP header starts:
// frameLayouts names the two packets that then miss their limit.
//
// The gate keeps the packets with ports from the tables of later, which compare
// no port. It stays when the limits change, and first and later hold the limits
// alone. So the tables of two configs can stand one behind the other: a packet
// that a term of either limits meets a limit.
//
// A root stays in VPP when the last limit goes, with nothing behind it. VPP keeps
// the slot of an interface it deletes, gives the index to a later interface, and
// clears the slot only for a caller that names the table in it. It lists no slots,
// so after a restart Ze cannot know which root a deleted interface still holds.
// With that root gone, no limit could be put on the later interface. So Ze never
// deletes a root it bound. There is one for each octet the IP header can start at.
//
// first, gate and later are all empty behind a root alone, and none is otherwise.
type limitChain struct {
	root  uint32
	first []uint32
	gate  []uint32
	later []uint32
}

// limits reports whether the chain has tables behind its root.
func (c limitChain) limits() bool { return len(c.gate) != 0 }

// tables answers every table of the chain, with the root first.
func (c limitChain) tables() []uint32 {
	return slices.Concat([]uint32{c.root}, c.first, c.gate, c.later)
}

// limitState is what VPP holds for the rate limits. The classify tables have no
// name, so within one VPP process this is what a later apply replaces and removes
// them by.
type limitState struct {
	// policers maps each policer name to the index VPP gave it.
	policers map[string]uint32

	// chains holds one chain for each octet the IP header can start at.
	chains map[uint8]limitChain

	// slots maps an interface to the root it is bound to. An interface that is
	// absent has an unknown slot.
	slots map[interface_types.InterfaceIndex]uint32

	// strays holds tables that adoptLimits found outside every chain, in the order
	// of frontToBack.
	strays []uint32

	// filtered holds the interfaces that have an ACL of Ze, and every apply reads
	// it again. VPP takes the ACLs off an interface it deletes and disables its
	// policers, but keeps the slot for the interface that gets the index next. So
	// only a filtered interface is known to still have the policers of slots.
	filtered map[interface_types.InterfaceIndex]bool
}

func newLimitState() *limitState {
	return &limitState{
		policers: make(map[string]uint32),
		chains:   make(map[uint8]limitChain),
		slots:    make(map[interface_types.InterfaceIndex]uint32),
	}
}

// adoptLimits reads the limits of an earlier Ze, or of an apply that left an
// unknown state, so that they hold until the ACLs that need them are gone. It
// deletes the policers no session names, because VPP refuses a second policer of
// the same name.
func adoptLimits(ops vppOps) (*limitState, error) {
	held, err := ops.heldLimits()
	if err != nil {
		return nil, err
	}
	state := newLimitState()
	byIndex := make(map[uint32]heldLimitTable, len(held))
	for _, table := range held {
		byIndex[table.index] = table
		for _, index := range table.policers {
			config, found, err := ops.policerAt(index)
			if err != nil {
				return nil, err
			}
			if found && strings.HasPrefix(config.Name, limitPolicerPrefix) {
				state.policers[config.Name] = index
			}
		}
	}

	chained := make(map[uint32]bool, len(held))
	// Without a pass policer no root leads to a whole chain. It can still be alone.
	pass, passes := state.policers[passPolicerName]
	for _, table := range held {
		if !table.root {
			continue
		}
		if _, second := state.chains[table.ipOffset]; second {
			continue // Ze binds one root for an offset, so this one is a stray.
		}
		chain, complete := limitChain{root: table.index}, table.next == noTable
		if !complete && passes {
			chain, complete = adoptChain(table, byIndex, pass)
		}
		if !complete {
			continue // An apply links a root to a whole chain before it binds it.
		}
		for _, index := range chain.tables() {
			chained[index] = true
		}
		state.chains[table.ipOffset] = chain
	}
	strays := slices.DeleteFunc(held, func(table heldLimitTable) bool { return chained[table.index] })
	state.strays = frontToBack(strays)
	return state, deleteUnusedPolicers(ops, state.policers)
}

// adoptChain walks from a root to the end of its chain and tells the steps of
// addLimitChain apart. The tables that send packets to the pass policer are those
// of the gate, one for each frame layout. It answers false for a root that leads
// to no whole chain.
func adoptChain(root heldLimitTable, held map[uint32]heldLimitTable, pass uint32) (limitChain, bool) {
	var indexes []uint32
	var passing []int // Places in indexes.
	for next := root.next; next != noTable; {
		table, found := held[next]
		if !found {
			return limitChain{}, false
		}
		if len(indexes) == len(held) {
			return limitChain{}, false // The tables form a loop.
		}
		if slices.Contains(table.policers, pass) {
			passing = append(passing, len(indexes))
		}
		indexes = append(indexes, table.index)
		next = table.next
	}
	if len(passing) != len(frameLayouts(root.ipOffset)) {
		return limitChain{}, false
	}
	gate, later := passing[0], last(passing)+1
	if gate == 0 {
		return limitChain{}, false
	}
	if later == len(indexes) {
		return limitChain{}, false
	}
	return limitChain{
		root:  root.index,
		first: indexes[:gate],
		gate:  indexes[gate:later],
		later: indexes[later:],
	}, true
}

// frontToBack orders tables so that each comes before the one its misses go on to.
// Deleting them in that order never leaves a table that goes on to a deleted one,
// also when a delete fails part way.
func frontToBack(tables []heldLimitTable) []uint32 {
	ordered := make([]uint32, 0, len(tables))
	for len(tables) != 0 {
		front := slices.IndexFunc(tables, func(table heldLimitTable) bool {
			return !slices.ContainsFunc(tables, func(other heldLimitTable) bool { return other.next == table.index })
		})
		front = max(front, 0) // Tables in a loop have no front, so any may go first.
		ordered = append(ordered, tables[front].index)
		tables = slices.Concat(tables[:front], tables[front+1:])
	}
	return ordered
}

func deleteUnusedPolicers(ops vppOps, used map[string]uint32) error {
	names, err := ops.dumpPolicers()
	if err != nil {
		// A VPP without the policer plugin holds no policer to remove. A limit
		// to add then fails on its own create.
		if _, absent := errors.AsType[*adapter.UnknownMsgError](err); absent {
			return nil
		}
		return err
	}
	for _, name := range names {
		if !strings.HasPrefix(name, limitPolicerPrefix) {
			continue
		}
		if _, named := used[name]; named {
			continue
		}
		if err := ops.policerDeleteByName(name); err != nil {
			return fmt.Errorf("policer %q: %w", name, err)
		}
	}
	return nil
}

// addLimits puts limits in front of the previous ones on every interface, and
// takes no previous one out. It records what it made in next, and how to take
// each step back in undo. It does not change previous.
func addLimits(
	ops vppOps,
	nameIndex map[string]interface_types.InterfaceIndex,
	limits []termLimit,
	previous, next *limitState,
	undo *[]func() error,
) error {
	if len(limits) == 0 {
		return nil
	}
	ifaces, err := limitInterfaces(ops, nameIndex)
	if err != nil {
		return err
	}

	policers := make([]uint32, len(limits))
	for i := range limits {
		want := &limits[i].policer
		index, err := applyLimitPolicer(ops, previous.policers, want, undo)
		if err != nil {
			return fmt.Errorf("policer %q: %w", want.Name, err)
		}
		policers[i] = index
		next.policers[want.Name] = index
	}
	passes := passPolicer()
	pass, err := applyLimitPolicer(ops, previous.policers, &passes, undo)
	if err != nil {
		return fmt.Errorf("policer %q: %w", passes.Name, err)
	}
	next.policers[passes.Name] = pass

	for _, iface := range ifaces {
		chain, built := next.chains[iface.ipOffset]
		held, rooted := previous.chains[iface.ipOffset]
		if !built {
			chain, err = addLimitChain(ops, held, rooted, iface.ipOffset, limits, policers, pass, undo)
			if err != nil {
				return err
			}
			next.chains[iface.ipOffset] = chain
		}
		live := previous.filtered[iface.swIfIndex]
		slot, known := previous.slots[iface.swIfIndex]
		if !live || !known || slot != chain.root {
			if err := bindRoot(ops, iface, chain.root, previous, live && held.limits() && !known, undo); err != nil {
				return err
			}
		}
		next.slots[iface.swIfIndex] = chain.root
	}
	return nil
}

// applyLimitPolicer makes VPP hold want and answers its index. A policer that is
// already right is left alone, because an update empties its counters and fills
// its bucket.
func applyLimitPolicer(
	ops vppOps,
	previous map[string]uint32,
	want *policer.PolicerAddDel,
	undo *[]func() error,
) (uint32, error) {
	if index, known := previous[want.Name]; known {
		held, found, err := ops.policerAt(index)
		if err != nil {
			return 0, err
		}
		if found && held.Name == want.Name {
			if held == *want {
				return index, nil
			}
			err := ops.policerUpdate(index, want)
			if err == nil || mayHaveTakenEffect(err) {
				*undo = append(*undo, func() error { return ops.policerUpdate(index, &held) })
			}
			return index, err
		}
	}
	index, err := ops.policerCreate(want)
	if err != nil {
		return 0, err
	}
	*undo = append(*undo, func() error { return ops.policerDel(index) })
	// A session carries the index in 16 bits (vnet_classify_add_del_session).
	if index > math.MaxUint16 {
		return 0, fmt.Errorf("VPP gave it index %d, and a classify session holds at most %d", index, math.MaxUint16)
	}
	return index, nil
}

// addLimitChain puts the tables of the limits in the chain of an IP offset, in
// front of those of held, which stay until removeLimits. Without rooted, held is
// not a chain, and VPP has no root for the offset yet.
func addLimitChain(
	ops vppOps,
	held limitChain,
	rooted bool,
	ipOffset uint8,
	limits []termLimit,
	policers []uint32,
	pass uint32,
	undo *[]func() error,
) (limitChain, error) {
	layouts := frameLayouts(ipOffset)
	first := layoutTables(firstFragments(limits), policers, layouts)
	later := layoutTables(laterFragments(limits), policers, layouts)
	var err error
	root := held.root
	if !rooted {
		if root, err = ops.classifyAddTable(rootMask(ipOffset), noTable); err != nil {
			return limitChain{}, fmt.Errorf("classify root: %w", err)
		}
		*undo = append(*undo, func() error { return ops.classifyDelTable(root) })
	}
	if !held.limits() {
		gate := layoutTables(firstFragments(everyPacket()), []uint32{pass}, layouts)
		return addNewChain(ops, root, first, gate, later, undo)
	}
	chain := limitChain{root: root, gate: held.gate}
	if chain.later, err = insertTables(ops, last(held.gate), held.later[0], later, undo); err != nil {
		return limitChain{}, err
	}
	if chain.first, err = insertTables(ops, held.root, held.first[0], first, undo); err != nil {
		return limitChain{}, err
	}
	return chain, nil
}

// addNewChain creates the tables behind a root that is alone, and links the root
// last, so no packet meets a part of the chain.
//
// The last table of the chain goes on to the root until every table is there,
// because recognizeLimitTables knows a table with no session only by the table
// behind it. So Ze finds each one whose create VPP did not answer.
func addNewChain(ops vppOps, root uint32, first, gate, later []sessionTable, undo *[]func() error) (limitChain, error) {
	indexes, err := addTables(ops, root, slices.Concat(first, gate, later), undo)
	if err != nil {
		return limitChain{}, err
	}
	// The undo of addTables deletes this table, so this step needs none.
	if err := ops.classifySetNext(last(indexes), noTable); err != nil {
		return limitChain{}, fmt.Errorf("classify table %d: %w", last(indexes), err)
	}
	if err := relinkTable(ops, root, noTable, indexes[0], undo); err != nil {
		return limitChain{}, err
	}
	gateEnd := len(first) + len(gate)
	return limitChain{
		root:  root,
		first: indexes[:len(first)],
		gate:  indexes[len(first):gateEnd],
		later: indexes[gateEnd:],
	}, nil
}

// relinkTable sends the misses of table to the table after, and records in undo
// how to send them to before again.
func relinkTable(ops vppOps, table, before, after uint32, undo *[]func() error) error {
	err := ops.classifySetNext(table, after)
	if err == nil || mayHaveTakenEffect(err) {
		*undo = append(*undo, func() error { return ops.classifySetNext(table, before) })
	}
	if err != nil {
		return fmt.Errorf("classify table %d: %w", table, err)
	}
	return nil
}

// deleteUnansweredTable deletes the table that a create in front of the table
// behind may have left in VPP. It has no session yet, and every other table of Ze
// but a root has one. Left there, it would go on to a table the undo deletes next.
func deleteUnansweredTable(ops vppOps, behind uint32) error {
	held, err := ops.heldLimits()
	if err != nil {
		return err
	}
	for _, table := range held {
		if table.root {
			continue
		}
		if table.next != behind {
			continue
		}
		if len(table.policers) != 0 {
			continue
		}
		if err := ops.classifyDelTable(table.index); err != nil {
			return err
		}
	}
	return nil
}

// addTables creates tables in front of the table next and answers their indexes,
// in order. They are created last to first, because each one names the table a
// miss goes on to. No packet reaches them yet.
func addTables(ops vppOps, next uint32, tables []sessionTable, undo *[]func() error) ([]uint32, error) {
	indexes := make([]uint32, len(tables))
	for i, table := range slices.Backward(tables) {
		behind := next
		index, err := ops.classifyAddTable(table.mask, behind)
		if mayHaveTakenEffect(err) {
			*undo = append(*undo, func() error { return deleteUnansweredTable(ops, behind) })
		}
		if err != nil {
			return nil, fmt.Errorf("classify table: %w", err)
		}
		*undo = append(*undo, func() error { return ops.classifyDelTable(index) })
		for j, match := range table.matches {
			if err := ops.classifyAddSession(index, match, table.policers[j]); err != nil {
				return nil, fmt.Errorf("classify session: %w", err)
			}
		}
		indexes[i] = index
		next = index
	}
	return indexes, nil
}

// insertTables creates tables between two tables that follow each other. The
// packets go through the new ones from one call on.
func insertTables(ops vppOps, before, behind uint32, tables []sessionTable, undo *[]func() error) ([]uint32, error) {
	indexes, err := addTables(ops, behind, tables, undo)
	if err != nil {
		return nil, err
	}
	if err := relinkTable(ops, before, behind, indexes[0], undo); err != nil {
		return nil, err
	}
	return indexes, nil
}

func last[V any](values []V) V { return values[len(values)-1] }

// bindRoot puts root in the slot of an interface. VPP has no replace, so another
// root that Ze put there comes out first.
//
// Ze can have lost track of that other root: VPP gives the index of a deleted
// interface, with its slot, to a later one, and a new Ze finds the roots and not
// the slots. So when the slot is taken, each root that Ze knows is tried.
//
// keep says that the interface can hold root from before this apply, with ACLs
// that rely on it. The undo then leaves root in the slot.
func bindRoot(
	ops vppOps,
	iface limitInterface,
	root uint32,
	previous *limitState,
	keep bool,
	undo *[]func() error,
) error {
	if old, known := previous.slots[iface.swIfIndex]; known {
		if _, err := releaseSlot(ops, iface, old, undo); err != nil {
			return err
		}
	}
	bound, err := claimSlot(ops, iface, root, keep, undo)
	if err != nil {
		return err
	}
	if bound {
		return nil
	}
	held := slices.Clone(previous.strays)
	for _, chain := range previous.chains {
		held = append(held, chain.root)
	}
	for _, old := range held {
		released, err := releaseSlot(ops, iface, old, undo)
		if err != nil {
			return err
		}
		if !released {
			continue
		}
		// The slot held old, so the undo takes root out in any case.
		if bound, err = claimSlot(ops, iface, root, false, undo); err != nil {
			return err
		}
		break // A slot holds one table.
	}
	if !bound {
		return slotTakenError(iface.name)
	}
	return nil
}

// releaseSlot takes a table out of the slot of an interface, and answers false
// when the slot did not hold it. The undo puts it back.
func releaseSlot(ops vppOps, iface limitInterface, table uint32, undo *[]func() error) (bool, error) {
	released, err := ops.policerClassifyUnbind(iface.swIfIndex, table)
	if released || mayHaveTakenEffect(err) {
		*undo = append(*undo, func() error {
			bound, err := ops.policerClassifyBind(iface.swIfIndex, table)
			if err != nil {
				return fmt.Errorf("interface %q: %w", iface.name, err)
			}
			if !bound {
				return slotTakenError(iface.name)
			}
			return nil
		})
	}
	if err != nil {
		return false, fmt.Errorf("interface %q: %w", iface.name, err)
	}
	return released, nil
}

// claimSlot puts root in the slot of an interface, and answers false when the slot
// holds another table. The undo takes root out, or puts it back for keep.
func claimSlot(ops vppOps, iface limitInterface, root uint32, keep bool, undo *[]func() error) (bool, error) {
	// Recorded first: a bind that fails part way can leave the slot with root in
	// it, or empty.
	*undo = append(*undo, func() error {
		var err error
		if keep {
			_, err = ops.policerClassifyBind(iface.swIfIndex, root)
		} else {
			_, err = ops.policerClassifyUnbind(iface.swIfIndex, root)
		}
		if err != nil {
			return fmt.Errorf("interface %q: %w", iface.name, err)
		}
		return nil
	})
	bound, err := ops.policerClassifyBind(iface.swIfIndex, root)
	if err != nil {
		return false, fmt.Errorf("interface %q: %w", iface.name, err)
	}
	return bound, nil
}

func slotTakenError(name string) error {
	return opererr.New(
		"interface "+name+" already has a policer classify table that is not the firewall's",
		"a VPP interface holds one such table for IPv4, and a traffic control class with a match uses it too",
		"delete the match of the traffic control classes of "+name+", delete the limit-rate terms, or set firewall backend kernel and set interface backend kernel")
}

// removeLimits takes out of VPP what previous holds and next does not. It MUST
// run only after the ACLs that rely on previous are gone. A table goes only after
// no packet can reach it, and a policer only after the tables whose sessions name
// it: VPP checks neither. The roots stay (limitChain).
func removeLimits(
	ops vppOps,
	nameIndex map[string]interface_types.InterfaceIndex,
	previous, next *limitState,
) error {
	// Before the chains, because a stray can go on to a table of one.
	for _, stray := range previous.strays {
		if err := releaseTable(ops, nameIndex, stray); err != nil {
			return err
		}
	}
	if err := deleteLimitTables(ops, previous.strays); err != nil {
		return err
	}

	for ipOffset, chain := range previous.chains {
		current, used := next.chains[ipOffset]
		if !chain.limits() {
			if !used {
				next.chains[ipOffset] = chain
			}
			continue
		}
		if used {
			// The packets already meet the new tables first.
			if err := ops.classifySetNext(last(current.first), current.gate[0]); err != nil {
				return err
			}
			if err := ops.classifySetNext(last(current.later), noTable); err != nil {
				return err
			}
			if err := deleteLimitTables(ops, slices.Concat(chain.first, chain.later)); err != nil {
				return err
			}
			continue
		}
		if err := releaseTable(ops, nameIndex, chain.root); err != nil {
			return err
		}
		if err := ops.classifySetNext(chain.root, noTable); err != nil {
			return err
		}
		if err := deleteLimitTables(ops, slices.Concat(chain.first, chain.gate, chain.later)); err != nil {
			return err
		}
		next.chains[ipOffset] = limitChain{root: chain.root}
	}

	for name, index := range previous.policers {
		if _, wanted := next.policers[name]; wanted {
			continue
		}
		if err := ops.policerDel(index); err != nil {
			return fmt.Errorf("policer %q: %w", name, err)
		}
	}
	return nil
}

// releaseTable takes a table out of the slot of every interface that holds it.
func releaseTable(ops vppOps, nameIndex map[string]interface_types.InterfaceIndex, table uint32) error {
	for _, swIfIndex := range nameIndex {
		if _, err := ops.policerClassifyUnbind(swIfIndex, table); err != nil {
			return err
		}
	}
	return nil
}

func deleteLimitTables(ops vppOps, tables []uint32) error {
	for _, table := range tables {
		if err := ops.classifyDelTable(table); err != nil {
			return err
		}
	}
	return nil
}
