// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- NAT44-ED write, undo, and departed-object removal
// Related: nat_read_linux.go -- readNATState and ownership record helpers
// Related: nat_plan.go -- shared NAT planner consumed by Verify and Apply
// Related: reconcile_linux.go -- undoApply and removeReplaced

//go:build linux

package firewallvpp

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/nat_types"
)

type addrRange struct {
	first, last netip.Addr
}

// writeNAT programs steps 1 through 6 of the VPP NAT44-ED write phase and
// appends an undo closure to undo for every mutation so a failure at any step
// restores VPP's prior NAT state.
func writeNAT(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	if state == nil {
		return nil
	}
	if state.skip {
		return nil
	}
	if !state.plan.Active {
		return nil
	}
	if state.pendingOutsideIface != "" {
		return nil
	}
	logger().Debug("firewall-vpp: applying NAT",
		"outside", state.plan.OutsideInterface,
		"sw_if_index", state.outside.Index,
		"outside_addrs", state.outsideAddrs,
		"pool_count", len(state.poolAddrs),
		"iface_bound", state.ifaceAddrs[state.outside.Index],
		"nat_enabled", state.cfg.enabled,
	)
	if err := writeNATEnableAndForwarding(ops, state, undo); err != nil {
		return err
	}
	if err := writeNATOwnershipRecords(ops, state, undo); err != nil {
		return err
	}
	if err := writeNATDeleteConflicts(ops, state, undo); err != nil {
		return err
	}
	if err := writeNATPoolAndBinding(ops, state, undo); err != nil {
		return err
	}
	if err := writeNATOutputFeature(ops, state, undo); err != nil {
		return err
	}
	return writeNATDNATs(ops, state, undo)
}

// Step 1: enable NAT44-ED if off, and enable forwarding before any interface
// carries the output feature (R-1).
func writeNATEnableAndForwarding(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	if !state.cfg.enabled {
		err := ops.nat44Enable()
		if err == nil || mayHaveTakenEffect(err) {
			uncertain := err != nil
			*undo = append(*undo, func() error {
				if uncertain {
					cfg, cfgErr := ops.nat44RunningConfig()
					if cfgErr != nil {
						return fmt.Errorf("check NAT44 running config during undo: %w", cfgErr)
					}
					if !cfg.enabled {
						return nil
					}
				}
				if uErr := ops.nat44Disable(); uErr != nil {
					return fmt.Errorf("disable NAT44 plugin: %w", uErr)
				}
				return nil
			})
		}
		if err != nil {
			return fmt.Errorf("enable NAT44 plugin: %w", err)
		}
	}

	if !state.cfg.forwarding {
		err := ops.nat44SetForwarding(true)
		if err == nil || mayHaveTakenEffect(err) {
			*undo = append(*undo, func() error {
				if uErr := ops.nat44SetForwarding(false); uErr != nil {
					return fmt.Errorf("disable NAT44 forwarding: %w", uErr)
				}
				return nil
			})
		}
		if err != nil {
			return fmt.Errorf("enable NAT44 forwarding: %w", err)
		}
	}
	return nil
}

// Step 2: write any missing ownership records (ze-nat/outside and ze-nat/pool)
// before adding the pool addresses, interface bindings, or output features they
// cover.
func writeNATOwnershipRecords(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	var existingOutside *natStaticMapping
	for i := range state.ownedOutsideRecords {
		if state.ownedOutsideRecords[i].ExternalSwIfIndex == state.outside.Index {
			rec := state.ownedOutsideRecords[i]
			existingOutside = &rec
			break
		}
	}
	if existingOutside != nil {
		state.wantedOutsideRec = existingOutside
	} else {
		rec := makeOutsideRecord(state.outside.Index)
		err := ops.nat44AddDelStaticMapping(rec)
		if err == nil || mayHaveTakenEffect(err) {
			uncertain := err != nil
			del := rec
			del.IsAdd = false
			*undo = append(*undo, func() error {
				return undoDeleteStaticMapping(ops, del, uncertain)
			})
		}
		if err != nil {
			return fmt.Errorf("write NAT44 outside ownership record: %w", err)
		}
		state.wantedOutsideRec = &rec
	}

	if state.plan.SourceKind != natSourceSNAT {
		return nil
	}

	var existingPool *natStaticMapping
	for i := range state.ownedPoolRecords {
		r := &state.ownedPoolRecords[i]
		if r.first != state.plan.SNATStart {
			continue
		}
		if r.last != state.plan.SNATEnd {
			continue
		}
		if existingPool == nil || r.record.ExternalPort < existingPool.ExternalPort {
			rec := r.record
			existingPool = &rec
		}
	}
	if existingPool != nil {
		state.wantedPoolRec = existingPool
		return nil
	}

	port, ok := pickFreePoolRecordPort(state.proto255UsedPorts[state.plan.SNATStart])
	if !ok {
		return fmt.Errorf("no free NAT44 pool ownership record port for %s", state.plan.SNATStart)
	}
	rec := makePoolRecord(state.plan.SNATStart, state.plan.SNATEnd, port)
	err := ops.nat44AddDelStaticMapping(rec)
	if err == nil || mayHaveTakenEffect(err) {
		uncertain := err != nil
		del := rec
		del.IsAdd = false
		*undo = append(*undo, func() error {
			return undoDeleteStaticMapping(ops, del, uncertain)
		})
	}
	if err != nil {
		return fmt.Errorf("write NAT44 pool ownership record: %w", err)
	}
	state.wantedPoolRec = &rec
	return nil
}

// Step 3: delete present Ze-owned objects that collide with the new wanted
// objects (modified DNATs, masquerade/snat swap on the interface address, and
// a masquerade entry whose pool address disappeared).
func writeNATDeleteConflicts(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	// 3a. Conflicting present Ze DNAT mappings (same ExternalAddr/Protocol/ExternalPort).
	for i := range state.plan.DNATs {
		want := plannedDNATToMapping(state.plan.DNATs[i])
		for idx, cur := range state.ownedDNATs {
			if state.deletedDNATIdx[idx] {
				continue
			}
			if !sameDNATKey(cur, want) {
				continue
			}
			if exactDNATMatch(cur, want) {
				continue
			}
			del := cur
			del.IsAdd = false
			err := ops.nat44AddDelStaticMapping(del)
			if err == nil || mayHaveTakenEffect(err) {
				uncertain := err != nil
				restore := cur
				restore.IsAdd = true
				*undo = append(*undo, func() error {
					return undoRestoreStaticMapping(ops, restore, uncertain)
				})
			}
			if err != nil {
				return fmt.Errorf("delete replaced NAT44 DNAT mapping %q: %w", cur.Tag, err)
			}
			state.deletedDNATIdx[idx] = true
		}
	}

	// 3b. Masquerade -> SNAT where the new SNAT range contains the address of an
	// owned interface-bound pool entry (AC-22).
	if state.plan.SourceKind == natSourceSNAT {
		var swapIndices []interface_types.InterfaceIndex
		for idx := range state.ifaceAddrs {
			if !state.ownedIfaces[idx] {
				continue
			}
			for _, addr := range state.ownedIfaceIPv4s[idx] {
				if inRange(addr, state.plan.SNATStart, state.plan.SNATEnd) {
					swapIndices = append(swapIndices, idx)
					break
				}
			}
		}
		slices.Sort(swapIndices)
		for _, idx := range swapIndices {
			err := deleteInterfaceAddr(ops, idx)
			if err == nil || mayHaveTakenEffect(err) {
				uncertain := err != nil
				swIdx := idx
				*undo = append(*undo, func() error {
					return undoRestoreInterfaceAddr(ops, swIdx, uncertain)
				})
			}
			if err != nil {
				return fmt.Errorf("delete NAT44 interface pool binding %d before SNAT range: %w", idx, err)
			}
			state.deletedIfaceAddr[idx] = true
			if addrs := state.ownedIfaceIPv4s[idx]; len(addrs) > 0 {
				state.removedPoolAddrs[addrs[0]] = true
			}
		}
	}

	// 3c & 3d. Masquerade conflicts on the outside interface's live IPv4 address.
	if state.plan.SourceKind == natSourceMasquerade && len(state.outsideAddrs) == 1 {
		ifaceAddr := state.outsideAddrs[0]
		if !state.ifaceAddrs[state.outside.Index] {
			// 3c. SNAT -> Masquerade when the pool already holds ifaceAddr (AC-22).
			if state.poolAddrs[ifaceAddr] && !state.removedPoolAddrs[ifaceAddr] {
				ip4 := addrToIP4(ifaceAddr)
				err := ops.nat44AddDelAddressRange(ip4, ip4, false)
				if err == nil || mayHaveTakenEffect(err) {
					uncertain := err != nil
					*undo = append(*undo, func() error {
						return undoRestorePoolAddr(ops, ip4, uncertain)
					})
				}
				if err != nil {
					return fmt.Errorf("delete NAT44 pool address %s before masquerade binding: %w", ifaceAddr, err)
				}
				state.removedPoolAddrs[ifaceAddr] = true
			}
		} else if !state.poolAddrs[ifaceAddr] {
			// 3d. Masquerade binding exists but its pool address is gone (AC-20).
			swIdx := state.outside.Index
			err := deleteInterfaceAddr(ops, swIdx)
			if err == nil || mayHaveTakenEffect(err) {
				uncertain := err != nil
				*undo = append(*undo, func() error {
					return undoRestoreInterfaceAddr(ops, swIdx, uncertain)
				})
			}
			if err != nil {
				return fmt.Errorf("repair NAT44 interface pool binding %d: %w", swIdx, err)
			}
			state.deletedIfaceAddr[swIdx] = true
		}
	}

	return nil
}

// Step 4: add missing SNAT pool runs or the masquerade interface-bound entry.
func writeNATPoolAndBinding(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	if state.plan.SourceKind == natSourceSNAT {
		livePool := make(map[netip.Addr]bool, len(state.poolAddrs))
		for addr := range state.poolAddrs {
			if !state.removedPoolAddrs[addr] {
				livePool[addr] = true
			}
		}
		runs := missingAddressRuns(state.plan.SNATStart, state.plan.SNATEnd, livePool)
		for _, run := range runs {
			runFirst, runLast := run.first, run.last
			err := ops.nat44AddDelAddressRange(addrToIP4(runFirst), addrToIP4(runLast), true)
			// Always register range undo: VPP adds addresses one by one and stops
			// on failure, leaving any earlier addresses of this run in the pool.
			*undo = append(*undo, func() error {
				return undoAddedPoolRun(ops, runFirst, runLast)
			})
			if err != nil {
				return fmt.Errorf("add NAT44 pool range %s-%s: %w", runFirst, runLast, err)
			}
		}
		return nil
	}

	if state.plan.SourceKind == natSourceMasquerade {
		swIdx := state.outside.Index
		if state.ifaceAddrs[swIdx] && !state.deletedIfaceAddr[swIdx] {
			return nil
		}
		err := ops.nat44AddDelInterfaceAddr(swIdx, true)
		if err == nil || mayHaveTakenEffect(err) {
			*undo = append(*undo, func() error {
				if uErr := deleteInterfaceAddr(ops, swIdx); uErr != nil {
					return fmt.Errorf("undo NAT44 interface pool binding %d: %w", swIdx, uErr)
				}
				return nil
			})
		}
		if err != nil {
			return fmt.Errorf("bind NAT44 pool to interface %q: %w", state.plan.OutsideInterface, err)
		}
	}
	return nil
}

// Step 5: enable the NAT44 output feature on the outside interface if absent.
func writeNATOutputFeature(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	swIdx := state.outside.Index
	if state.outputIfaces[swIdx] {
		return nil
	}
	err := ops.nat44AddDelOutputInterface(swIdx, true)
	if err == nil || mayHaveTakenEffect(err) {
		uncertain := err != nil
		*undo = append(*undo, func() error {
			return undoDeleteOutputInterface(ops, swIdx, uncertain)
		})
	}
	if err != nil {
		return fmt.Errorf("enable NAT44 output feature on interface %q: %w", state.plan.OutsideInterface, err)
	}
	return nil
}

// Step 6: add every missing DNAT static mapping.
func writeNATDNATs(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	for i := range state.plan.DNATs {
		want := plannedDNATToMapping(state.plan.DNATs[i])
		matched := false
		for idx, cur := range state.ownedDNATs {
			if state.deletedDNATIdx[idx] {
				continue
			}
			if exactDNATMatch(cur, want) {
				state.keptDNATIdx[idx] = true
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		err := ops.nat44AddDelStaticMapping(want)
		if err == nil || mayHaveTakenEffect(err) {
			uncertain := err != nil
			del := want
			del.IsAdd = false
			*undo = append(*undo, func() error {
				return undoDeleteStaticMapping(ops, del, uncertain)
			})
		}
		if err != nil {
			return fmt.Errorf("add NAT44 DNAT mapping %q: %w", want.Tag, err)
		}
	}
	return nil
}

// removeDepartedNAT implements step 7 of the write phase: delete departed Ze
// DNAT mappings, interface features, interface-bound pool entries, pool
// addresses, and ownership records in that order, never touching foreign state.
func removeDepartedNAT(ops vppOps, state *natReconcileState) error {
	if state == nil {
		return nil
	}
	if state.skip {
		return nil
	}
	if !state.cfg.enabled {
		return nil
	}
	activeReady := state.plan.Active && state.pendingOutsideIface == ""

	// 7.1. Departed Ze DNAT mappings.
	for idx, cur := range state.ownedDNATs {
		if state.deletedDNATIdx[idx] {
			continue
		}
		if state.keptDNATIdx[idx] {
			continue
		}
		del := cur
		del.IsAdd = false
		if err := ops.nat44AddDelStaticMapping(del); err != nil {
			return fmt.Errorf("delete departed NAT44 DNAT mapping %q: %w", cur.Tag, err)
		}
	}

	// 7.2. Departed Ze output and inside/outside interface features.
	var departedOutputs []interface_types.InterfaceIndex
	for idx := range state.outputIfaces {
		if !state.ownedIfaces[idx] {
			continue
		}
		if activeReady && idx == state.outside.Index {
			continue
		}
		departedOutputs = append(departedOutputs, idx)
	}
	slices.Sort(departedOutputs)
	for _, idx := range departedOutputs {
		if err := ops.nat44AddDelOutputInterface(idx, false); err != nil {
			return fmt.Errorf("delete departed NAT44 output feature on interface %d: %w", idx, err)
		}
	}

	for _, feat := range state.ifaceFeatures {
		if !state.ownedIfaces[feat.SwIfIndex] {
			continue
		}
		if feat.Flags&nat_types.NAT_IS_INSIDE != 0 {
			if err := ops.nat44AddDelInterfaceFeature(feat.SwIfIndex, true, false); err != nil {
				return fmt.Errorf("delete departed NAT44 inside feature on interface %d: %w", feat.SwIfIndex, err)
			}
		}
		if feat.Flags&nat_types.NAT_IS_OUTSIDE != 0 {
			if err := ops.nat44AddDelInterfaceFeature(feat.SwIfIndex, false, false); err != nil {
				return fmt.Errorf("delete departed NAT44 outside feature on interface %d: %w", feat.SwIfIndex, err)
			}
		}
	}

	// 7.3. Departed Ze interface-bound pool entries. An entry whose interface no
	// longer exists cannot be deleted yet in VPP (AC-24), so keep its outside
	// record until a new interface reuses that index.
	retainedOutside := make(map[interface_types.InterfaceIndex]bool)
	var departedIfaceAddrs []interface_types.InterfaceIndex
	for idx := range state.ifaceAddrs {
		if !state.ownedIfaces[idx] {
			continue
		}
		if state.deletedIfaceAddr[idx] {
			continue
		}
		if activeReady && state.plan.SourceKind == natSourceMasquerade && idx == state.outside.Index {
			continue
		}
		departedIfaceAddrs = append(departedIfaceAddrs, idx)
	}
	slices.Sort(departedIfaceAddrs)
	for _, idx := range departedIfaceAddrs {
		if _, live := state.liveIfaceByIndex[idx]; !live {
			retainedOutside[idx] = true
			continue
		}
		if err := deleteInterfaceAddr(ops, idx); err != nil {
			return fmt.Errorf("delete departed NAT44 interface pool binding %d: %w", idx, err)
		}
		if addrs := state.ownedIfaceIPv4s[idx]; len(addrs) > 0 {
			state.removedPoolAddrs[addrs[0]] = true
		}
	}
	state.hasStaleInterfaceRecord = len(retainedOutside) > 0

	// 7.4. Departed Ze pool addresses.
	var departedPool []netip.Addr
	for addr := range state.poolAddrs {
		if state.removedPoolAddrs[addr] {
			continue
		}
		if !state.poolAddrInRecords(addr) {
			continue
		}
		if activeReady {
			if state.plan.SourceKind == natSourceSNAT && inRange(addr, state.plan.SNATStart, state.plan.SNATEnd) {
				continue
			}
			if state.plan.SourceKind == natSourceMasquerade &&
				len(state.outsideAddrs) == 1 && addr == state.outsideAddrs[0] {
				continue
			}
		}
		departedPool = append(departedPool, addr)
	}
	for _, run := range contiguousRuns(departedPool) {
		if err := ops.nat44AddDelAddressRange(addrToIP4(run.first), addrToIP4(run.last), false); err != nil {
			return fmt.Errorf("delete departed NAT44 pool range %s-%s: %w", run.first, run.last, err)
		}
	}

	// 7.5. Departed Ze ownership records: pool records first, then outside records.
	for i := range state.ownedPoolRecords {
		rec := state.ownedPoolRecords[i].record
		if state.wantedPoolRec != nil && samePoolRecord(rec, *state.wantedPoolRec) {
			continue
		}
		del := rec
		del.IsAdd = false
		if err := ops.nat44AddDelStaticMapping(del); err != nil {
			return fmt.Errorf("delete departed NAT44 pool ownership record: %w", err)
		}
	}
	for _, rec := range state.ownedOutsideRecords {
		if state.wantedOutsideRec != nil &&
			rec.ExternalSwIfIndex == state.wantedOutsideRec.ExternalSwIfIndex &&
			rec.ExternalPort == state.wantedOutsideRec.ExternalPort {
			continue
		}
		if retainedOutside[rec.ExternalSwIfIndex] {
			continue
		}
		del := rec
		del.IsAdd = false
		del.Flags = nat_types.NAT_IS_OUT2IN_ONLY
		if err := ops.nat44AddDelStaticMapping(del); err != nil {
			return fmt.Errorf("delete departed NAT44 outside ownership record: %w", err)
		}
	}

	return nil
}

// deleteInterfaceAddr deletes an interface-bound NAT44 pool entry. When VPP
// answers -6 (NO_SUCH_ENTRY) because the interface's address is not in the
// pool, VPP may still have removed the binding; re-dump the bindings to tell
// whether the deletion succeeded (AC-21).
func deleteInterfaceAddr(ops vppOps, swIfIndex interface_types.InterfaceIndex) error {
	err := ops.nat44AddDelInterfaceAddr(swIfIndex, false)
	if err == nil {
		return nil
	}
	if !errors.Is(err, api.NO_SUCH_ENTRY) {
		return err
	}
	entries, dumpErr := ops.nat44InterfaceAddrDump()
	if dumpErr != nil {
		return fmt.Errorf("%w (re-dump NAT44 interface bindings: %w)", err, dumpErr)
	}
	if slices.Contains(entries, swIfIndex) {
		return fmt.Errorf("%w: interface index %d is still bound to the NAT44 pool", err, swIfIndex)
	}
	return nil
}

// undoAddedPoolRun re-dumps VPP's pool and deletes only the addresses of
// [first, last] that actually landed in VPP (AC-9). Every address in
// [first, last] was absent before this apply because missingAddressRuns
// excluded all pre-existing pool addresses.
func undoAddedPoolRun(ops vppOps, first, last netip.Addr) error {
	current, err := ops.nat44AddressDump()
	if err != nil {
		return fmt.Errorf("dump NAT44 pool during undo of %s-%s: %w", first, last, err)
	}
	var toDelete []netip.Addr
	for _, addr := range current {
		if inRange(addr, first, last) {
			toDelete = append(toDelete, addr)
		}
	}
	for _, run := range contiguousRuns(toDelete) {
		if err := ops.nat44AddDelAddressRange(addrToIP4(run.first), addrToIP4(run.last), false); err != nil {
			return fmt.Errorf("delete NAT44 pool range %s-%s: %w", run.first, run.last, err)
		}
	}
	return nil
}

func undoDeleteStaticMapping(ops vppOps, del natStaticMapping, uncertain bool) error {
	err := ops.nat44AddDelStaticMapping(del)
	if err == nil {
		return nil
	}
	if uncertain && errors.Is(err, api.NO_SUCH_ENTRY) {
		return nil
	}
	return fmt.Errorf("delete NAT44 static mapping %q: %w", del.Tag, err)
}

func undoRestoreStaticMapping(ops vppOps, restore natStaticMapping, uncertain bool) error {
	err := ops.nat44AddDelStaticMapping(restore)
	if err == nil {
		return nil
	}
	if uncertain && errors.Is(err, api.VALUE_EXIST) {
		return nil
	}
	return fmt.Errorf("restore NAT44 static mapping %q: %w", restore.Tag, err)
}

func undoRestoreInterfaceAddr(ops vppOps, swIfIndex interface_types.InterfaceIndex, uncertain bool) error {
	err := ops.nat44AddDelInterfaceAddr(swIfIndex, true)
	if err == nil {
		return nil
	}
	if uncertain && errors.Is(err, api.VALUE_EXIST) {
		return nil
	}
	return fmt.Errorf("restore NAT44 interface pool binding %d: %w", swIfIndex, err)
}

func undoRestorePoolAddr(ops vppOps, addr ip_types.IP4Address, uncertain bool) error {
	err := ops.nat44AddDelAddressRange(addr, addr, true)
	if err == nil {
		return nil
	}
	if uncertain && errors.Is(err, api.VALUE_EXIST) {
		return nil
	}
	return fmt.Errorf("restore NAT44 pool address %s: %w", ip4ToAddr(addr), err)
}

func undoDeleteOutputInterface(ops vppOps, swIfIndex interface_types.InterfaceIndex, uncertain bool) error {
	err := ops.nat44AddDelOutputInterface(swIfIndex, false)
	if err == nil {
		return nil
	}
	if uncertain {
		if errors.Is(err, api.NO_SUCH_ENTRY) {
			return nil
		}
		outputs, dumpErr := ops.nat44OutputInterfaceDump()
		if dumpErr == nil && !slices.Contains(outputs, swIfIndex) {
			return nil
		}
	}
	return fmt.Errorf("disable NAT44 output feature on interface %d: %w", swIfIndex, err)
}

// missingAddressRuns returns the maximal contiguous IPv4 sub-ranges of
// [start, end] whose addresses are not in present.
func missingAddressRuns(start, end netip.Addr, present map[netip.Addr]bool) []addrRange {
	if !start.Is4() {
		return nil
	}
	if !end.Is4() {
		return nil
	}
	lo := ip4ToUint32(start)
	hi := ip4ToUint32(end)
	if lo > hi {
		return nil
	}
	var inside []uint32
	for addr := range present {
		if !addr.Is4() {
			continue
		}
		v := ip4ToUint32(addr)
		if v >= lo && v <= hi {
			inside = append(inside, v)
		}
	}
	slices.Sort(inside)
	var runs []addrRange
	cursor := uint64(lo)
	for _, v := range inside {
		if uint64(v) > cursor {
			runs = append(runs, addrRange{
				first: uint32ToIP4(uint32(cursor)),
				last:  uint32ToIP4(v - 1),
			})
		}
		cursor = uint64(v) + 1
	}
	if cursor <= uint64(hi) {
		runs = append(runs, addrRange{
			first: uint32ToIP4(uint32(cursor)),
			last:  uint32ToIP4(hi),
		})
	}
	return runs
}

// contiguousRuns groups a set of IPv4 addresses into maximal sorted contiguous
// ranges, deduplicating repeated addresses.
func contiguousRuns(addrs []netip.Addr) []addrRange {
	if len(addrs) == 0 {
		return nil
	}
	vals := make([]uint32, 0, len(addrs))
	for _, a := range addrs {
		if a.Is4() {
			vals = append(vals, ip4ToUint32(a))
		}
	}
	if len(vals) == 0 {
		return nil
	}
	slices.Sort(vals)
	vals = slices.Compact(vals)

	var runs []addrRange
	start := vals[0]
	prev := vals[0]
	for _, v := range vals[1:] {
		if v == prev+1 {
			prev = v
			continue
		}
		runs = append(runs, addrRange{first: uint32ToIP4(start), last: uint32ToIP4(prev)})
		start = v
		prev = v
	}
	runs = append(runs, addrRange{first: uint32ToIP4(start), last: uint32ToIP4(prev)})
	return runs
}
