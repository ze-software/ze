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
	if !state.hasResolvedInstance() {
		return nil
	}
	logger().Debug("firewall-vpp: applying NAT",
		"instances", len(state.resolved),
		"pool_count", len(state.poolAddrs),
		"nat_enabled", state.cfg.enabled,
	)
	if err := writeNATEnableAndForwarding(ops, state, undo); err != nil {
		return err
	}
	if err := writeNATOwnershipRecords(ops, state, undo); err != nil {
		return err
	}
	if err := writeNATVRFTablesAndRoutes(ops, state, undo); err != nil {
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

func instancePoolVrfID(plan natPlan, inst natInstancePlan) uint32 {
	if plan.DefaultOnly() {
		return natGlobalPoolVrfID
	}
	return inst.VrfID
}

func wantedInstancePoolRange(plan natPlan, inst *resolvedNATInstance) (first, last netip.Addr, ok bool) {
	if inst.pending {
		return netip.Addr{}, netip.Addr{}, false
	}
	if inst.plan.SourceKind == natSourceSNAT {
		return inst.plan.SNATStart, inst.plan.SNATEnd, true
	}
	if inst.plan.SourceKind == natSourceMasquerade && !plan.DefaultOnly() && len(inst.outsideAddrs) == 1 {
		return inst.outsideAddrs[0], inst.outsideAddrs[0], true
	}
	return netip.Addr{}, netip.Addr{}, false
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
// before creating VRF tables or adding pool addresses, interface bindings, or
// output features they cover.
func writeNATOwnershipRecords(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	for _, inst := range state.resolved {
		if inst.pending {
			continue
		}
		if err := writeInstanceOutsideRecord(ops, state, inst, undo); err != nil {
			return err
		}
		if err := writeInstancePoolRecord(ops, state, inst, undo); err != nil {
			return err
		}
	}
	return nil
}

func writeInstanceOutsideRecord(ops vppOps, state *natReconcileState, inst *resolvedNATInstance, undo *[]func() error) error {
	var existingOutside *natStaticMapping
	for i := range state.ownedOutsideRecords {
		rec := &state.ownedOutsideRecords[i]
		if rec.ExternalSwIfIndex == inst.outside.Index && rec.VrfID == inst.plan.VrfID {
			copyRec := *rec
			existingOutside = &copyRec
			break
		}
	}
	if existingOutside != nil {
		inst.wantedOutsideRec = existingOutside
		return nil
	}
	rec := makeOutsideRecordVRF(inst.outside.Index, inst.plan.VrfID)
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
	inst.wantedOutsideRec = &rec
	return nil
}

func writeInstancePoolRecord(ops vppOps, state *natReconcileState, inst *resolvedNATInstance, undo *[]func() error) error {
	first, last, needPoolRec := wantedInstancePoolRange(state.plan, inst)
	// refuse-by-default: guards writeNATOwnershipRecords -- only SNAT and single-address multi-VRF masquerade allocate an explicit pool range record
	if !needPoolRec {
		return nil
	}
	var existingPool *natStaticMapping
	for i := range state.ownedPoolRecords {
		r := &state.ownedPoolRecords[i]
		if r.first != first {
			continue
		}
		if r.last != last {
			continue
		}
		if r.record.VrfID != inst.plan.VrfID {
			continue
		}
		if existingPool == nil || r.record.ExternalPort < existingPool.ExternalPort {
			rec := r.record
			existingPool = &rec
		}
	}
	if existingPool != nil {
		inst.wantedPoolRec = existingPool
		return nil
	}

	key := natVRFAddrKey{vrfID: inst.plan.VrfID, addr: first}
	port, ok := pickFreePoolRecordPort(state.proto255UsedPorts[key])
	if !ok {
		return fmt.Errorf("no free NAT44 pool ownership record port for %s (vrf %d)", first, inst.plan.VrfID)
	}
	if state.proto255UsedPorts[key] == nil {
		state.proto255UsedPorts[key] = make(map[uint16]bool)
	}
	state.proto255UsedPorts[key][port] = true

	rec := makePoolRecordVRF(first, last, inst.plan.VrfID, port)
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
	inst.wantedPoolRec = &rec
	return nil
}

// Step 2b: ensure every resolved non-default NAT instance has an intra-VRF
// NAT44-ED VRF table and resolving route (table_vrf_id == vrf_id).
func writeNATVRFTablesAndRoutes(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	for _, inst := range state.resolved {
		if inst.pending {
			continue
		}
		if inst.plan.VrfID == 0 {
			continue
		}
		vrfID := inst.plan.VrfID
		if !state.hasLiveVRFTable(vrfID) {
			err := ops.nat44EdAddDelVrfTable(vrfID, true)
			if err != nil && errors.Is(err, api.VALUE_EXIST) {
				err = nil
			} else if err == nil || mayHaveTakenEffect(err) {
				uncertain := err != nil
				*undo = append(*undo, func() error {
					return undoDeleteVRFTable(ops, vrfID, uncertain)
				})
			}
			if err != nil {
				return fmt.Errorf("add NAT44 VRF table %d: %w", vrfID, err)
			}
		}
		if !state.hasLiveVRFRoute(vrfID) {
			err := ops.nat44EdAddDelVrfRoute(vrfID, vrfID, true)
			if err != nil && errors.Is(err, api.VALUE_EXIST) {
				err = nil
			} else if err == nil || mayHaveTakenEffect(err) {
				uncertain := err != nil
				*undo = append(*undo, func() error {
					return undoDeleteVRFRoute(ops, vrfID, uncertain)
				})
			}
			if err != nil {
				return fmt.Errorf("add NAT44 VRF route %d->%d: %w", vrfID, vrfID, err)
			}
		}
	}
	return nil
}

// Step 3: delete present Ze-owned objects that collide with the new wanted
// objects (modified DNATs, masquerade/snat swap on the interface address,
// global-to-VRF0 pool transitions, and a masquerade entry whose pool address
// disappeared).
func writeNATDeleteConflicts(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	// 3a. Conflicting present Ze DNAT mappings (same VrfID/ExternalAddr/Protocol/ExternalPort).
	for _, inst := range state.resolved {
		if inst.pending {
			continue
		}
		for i := range inst.plan.DNATs {
			want := plannedDNATToMapping(inst.plan.DNATs[i], inst.plan.VrfID)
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
	}

	// 3b. Interface-bound pool bindings conflicting with an explicit pool range
	// (masquerade -> snat overlap, or default -> multi-instance transition).
	var swapIndices []interface_types.InterfaceIndex
	for idx := range state.ifaceAddrs {
		if !state.ownedIfaces[idx] {
			continue
		}
		if state.shouldDeleteIfaceAddrEarly(idx) {
			swapIndices = append(swapIndices, idx)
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
			state.removedPoolAddrs[natPoolKey{addr: addrs[0], vrfID: natGlobalPoolVrfID}] = true
			state.removedPoolAddrs[natPoolKey{addr: addrs[0], vrfID: 0}] = true
		}
	}

	// 3c, 3d, 3e. Legacy-default masquerade conflicts and VRF-0 pool scope swaps.
	for _, inst := range state.resolved {
		if inst.pending {
			continue
		}
		if state.plan.DefaultOnly() && inst.plan.SourceKind == natSourceMasquerade && len(inst.outsideAddrs) == 1 {
			ifaceAddr := inst.outsideAddrs[0]
			if !state.ifaceAddrs[inst.outside.Index] {
				for _, oldVrf := range []uint32{natGlobalPoolVrfID, 0} {
					key := natPoolKey{addr: ifaceAddr, vrfID: oldVrf}
					if state.poolAddrs[key] && !state.removedPoolAddrs[key] {
						ip4 := addrToIP4(ifaceAddr)
						err := ops.nat44AddDelAddressRange(ip4, ip4, oldVrf, false)
						if err == nil || mayHaveTakenEffect(err) {
							uncertain := err != nil
							delVrf := oldVrf
							*undo = append(*undo, func() error {
								return undoRestorePoolAddr(ops, ip4, delVrf, uncertain)
							})
						}
						if err != nil {
							return fmt.Errorf("delete NAT44 pool address %s before masquerade binding: %w", ifaceAddr, err)
						}
						state.removedPoolAddrs[key] = true
					}
				}
			} else if !state.hasPoolAddrAnyVRF(ifaceAddr, natGlobalPoolVrfID, 0) {
				swIdx := inst.outside.Index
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

		// Transitioning a default-instance pool entry between natGlobalPoolVrfID
		// (^uint32(0)) and explicit VrfID 0 when multi-instance NAT adds or
		// removes named instances.
		first, last, wantRange := wantedInstancePoolRange(state.plan, inst)
		if !wantRange {
			continue
		}
		if inst.plan.VrfID != 0 {
			continue
		}
		targetVrf := instancePoolVrfID(state.plan, inst.plan)
		altVrf := uint32(0)
		if targetVrf == 0 {
			altVrf = natGlobalPoolVrfID
		}
		var staleAlt []netip.Addr
		for key := range state.poolAddrs {
			if key.vrfID != altVrf {
				continue
			}
			if state.removedPoolAddrs[key] {
				continue
			}
			if inRange(key.addr, first, last) {
				staleAlt = append(staleAlt, key.addr)
			}
		}
		for _, run := range contiguousRuns(staleAlt) {
			runFirst, runLast := run.first, run.last
			err := ops.nat44AddDelAddressRange(addrToIP4(runFirst), addrToIP4(runLast), altVrf, false)
			if err == nil || mayHaveTakenEffect(err) {
				uncertain := err != nil
				restoreVrf := altVrf
				*undo = append(*undo, func() error {
					return undoRestorePoolRun(ops, runFirst, runLast, restoreVrf, uncertain)
				})
			}
			if err != nil {
				return fmt.Errorf("delete legacy NAT44 pool range %s-%s before VRF switch: %w", runFirst, runLast, err)
			}
			markPoolRunRemoved(state.removedPoolAddrs, runFirst, runLast, altVrf)
		}
	}

	return nil
}

func (s *natReconcileState) shouldDeleteIfaceAddrEarly(idx interface_types.InterfaceIndex) bool {
	if !s.plan.DefaultOnly() {
		return true
	}
	inst := s.resolved[0]
	if inst.pending {
		return false
	}
	if inst.plan.SourceKind != natSourceSNAT {
		return false
	}
	for _, addr := range s.ownedIfaceIPv4s[idx] {
		if inRange(addr, inst.plan.SNATStart, inst.plan.SNATEnd) {
			return true
		}
	}
	return false
}

func (s *natReconcileState) hasPoolAddrAnyVRF(addr netip.Addr, vrfIDs ...uint32) bool {
	for _, vrfID := range vrfIDs {
		if s.poolAddrs[natPoolKey{addr: addr, vrfID: vrfID}] {
			return true
		}
	}
	return false
}

// Step 4: add missing SNAT pool runs or masquerade interface bindings/ranges.
func writeNATPoolAndBinding(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	for _, inst := range state.resolved {
		if inst.pending {
			continue
		}
		poolVrf := instancePoolVrfID(state.plan, inst.plan)
		if inst.plan.SourceKind == natSourceSNAT {
			if err := addMissingPoolRange(ops, state, inst.plan.SNATStart, inst.plan.SNATEnd, poolVrf, undo); err != nil {
				return err
			}
			continue
		}
		if inst.plan.SourceKind != natSourceMasquerade {
			continue
		}
		if state.plan.DefaultOnly() {
			swIdx := inst.outside.Index
			if state.ifaceAddrs[swIdx] && !state.deletedIfaceAddr[swIdx] {
				continue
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
				return fmt.Errorf("bind NAT44 pool to interface %q: %w", inst.plan.OutsideInterface, err)
			}
			continue
		}
		if len(inst.outsideAddrs) == 1 {
			addr := inst.outsideAddrs[0]
			if err := addMissingPoolRange(ops, state, addr, addr, inst.plan.VrfID, undo); err != nil {
				return err
			}
		}
	}
	return nil
}

func addMissingPoolRange(
	ops vppOps,
	state *natReconcileState,
	first, last netip.Addr,
	vrfID uint32,
	undo *[]func() error,
) error {
	livePool := make(map[netip.Addr]bool)
	for key := range state.poolAddrs {
		if key.vrfID == vrfID && !state.removedPoolAddrs[key] {
			livePool[key.addr] = true
		}
	}
	runs := missingAddressRuns(first, last, livePool)
	for _, run := range runs {
		runFirst, runLast := run.first, run.last
		err := ops.nat44AddDelAddressRange(addrToIP4(runFirst), addrToIP4(runLast), vrfID, true)
		// Always register range undo: VPP adds addresses one by one and stops
		// on failure, leaving any earlier addresses of this run in the pool.
		undoVrf := vrfID
		*undo = append(*undo, func() error {
			return undoAddedPoolRun(ops, runFirst, runLast, undoVrf)
		})
		if err != nil {
			return fmt.Errorf("add NAT44 pool range %s-%s: %w", runFirst, runLast, err)
		}
	}
	return nil
}

// Step 5: enable the NAT44 output feature on every resolved outside interface if absent.
func writeNATOutputFeature(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	for _, inst := range state.resolved {
		if inst.pending {
			continue
		}
		swIdx := inst.outside.Index
		if state.outputIfaces[swIdx] {
			continue
		}
		err := ops.nat44AddDelOutputInterface(swIdx, true)
		if err == nil || mayHaveTakenEffect(err) {
			uncertain := err != nil
			*undo = append(*undo, func() error {
				return undoDeleteOutputInterface(ops, swIdx, uncertain)
			})
		}
		if err != nil {
			return fmt.Errorf("enable NAT44 output feature on interface %q: %w", inst.plan.OutsideInterface, err)
		}
	}
	return nil
}

// Step 6: add every missing DNAT static mapping across all resolved instances.
func writeNATDNATs(ops vppOps, state *natReconcileState, undo *[]func() error) error {
	for _, inst := range state.resolved {
		if inst.pending {
			continue
		}
		for i := range inst.plan.DNATs {
			want := plannedDNATToMapping(inst.plan.DNATs[i], inst.plan.VrfID)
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
	}
	return nil
}

// removeDepartedNAT implements step 7 of the write phase: delete departed Ze
// DNAT mappings, interface features, interface-bound pool entries, pool
// addresses, ownership records, and non-default VRF routes/tables in that order,
// never touching foreign state.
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

	resolvedByOutIdx := make(map[interface_types.InterfaceIndex]*resolvedNATInstance, len(state.resolved))
	wantedVRFs := make(map[uint32]bool)
	for _, inst := range state.resolved {
		if inst.pending {
			continue
		}
		resolvedByOutIdx[inst.outside.Index] = inst
		if inst.plan.VrfID != 0 {
			wantedVRFs[inst.plan.VrfID] = true
		}
	}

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
		if resolvedByOutIdx[idx] != nil {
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
		if inst := resolvedByOutIdx[idx]; inst != nil && state.plan.DefaultOnly() && inst.plan.SourceKind == natSourceMasquerade {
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
			state.removedPoolAddrs[natPoolKey{addr: addrs[0], vrfID: natGlobalPoolVrfID}] = true
			state.removedPoolAddrs[natPoolKey{addr: addrs[0], vrfID: 0}] = true
		}
	}
	state.hasStaleInterfaceRecord = len(retainedOutside) > 0

	// 7.4. Departed Ze pool addresses, grouped by VrfID.
	departedByVrf := make(map[uint32][]netip.Addr)
	for key := range state.poolAddrs {
		if state.removedPoolAddrs[key] {
			continue
		}
		if !state.poolAddrInRecords(key) {
			continue
		}
		if state.keepLivePoolKey(key) {
			continue
		}
		departedByVrf[key.vrfID] = append(departedByVrf[key.vrfID], key.addr)
	}
	vrfKeys := make([]uint32, 0, len(departedByVrf))
	for vrfID := range departedByVrf {
		vrfKeys = append(vrfKeys, vrfID)
	}
	slices.Sort(vrfKeys)
	for _, vrfID := range vrfKeys {
		for _, run := range contiguousRuns(departedByVrf[vrfID]) {
			if err := ops.nat44AddDelAddressRange(addrToIP4(run.first), addrToIP4(run.last), vrfID, false); err != nil {
				return fmt.Errorf("delete departed NAT44 pool range %s-%s: %w", run.first, run.last, err)
			}
		}
	}

	// 7.5. Departed Ze ownership records: pool records first, then outside records.
	for i := range state.ownedPoolRecords {
		rec := state.ownedPoolRecords[i].record
		keep := false
		for _, inst := range state.resolved {
			if inst.wantedPoolRec != nil && samePoolRecord(rec, *inst.wantedPoolRec) {
				keep = true
				break
			}
		}
		if keep {
			continue
		}
		del := rec
		del.IsAdd = false
		if err := ops.nat44AddDelStaticMapping(del); err != nil {
			return fmt.Errorf("delete departed NAT44 pool ownership record: %w", err)
		}
	}
	for _, rec := range state.ownedOutsideRecords {
		keep := false
		for _, inst := range state.resolved {
			if inst.wantedOutsideRec != nil &&
				rec.ExternalSwIfIndex == inst.wantedOutsideRec.ExternalSwIfIndex &&
				rec.ExternalPort == inst.wantedOutsideRec.ExternalPort &&
				rec.VrfID == inst.wantedOutsideRec.VrfID {
				keep = true
				break
			}
		}
		if keep {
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

	// 7.6. Departed Ze non-default NAT44-ED VRF routes and tables.
	departedVRFs := make([]uint32, 0, len(state.ownedVRFs))
	for vrfID := range state.ownedVRFs {
		if vrfID != 0 && !wantedVRFs[vrfID] {
			departedVRFs = append(departedVRFs, vrfID)
		}
	}
	slices.Sort(departedVRFs)
	for _, vrfID := range departedVRFs {
		if state.hasLiveVRFRoute(vrfID) {
			if err := ops.nat44EdAddDelVrfRoute(vrfID, vrfID, false); err != nil &&
				!errors.Is(err, api.NO_SUCH_ENTRY) && !errors.Is(err, api.NO_SUCH_FIB) {
				return fmt.Errorf("delete departed NAT44 VRF route %d->%d: %w", vrfID, vrfID, err)
			}
		}
		if state.hasLiveVRFTable(vrfID) {
			if err := ops.nat44EdAddDelVrfTable(vrfID, false); err != nil &&
				!errors.Is(err, api.NO_SUCH_ENTRY) && !errors.Is(err, api.NO_SUCH_FIB) {
				return fmt.Errorf("delete departed NAT44 VRF table %d: %w", vrfID, err)
			}
		}
	}

	return nil
}

func (s *natReconcileState) keepLivePoolKey(key natPoolKey) bool {
	for _, inst := range s.resolved {
		if inst.pending {
			continue
		}
		wantVrf := instancePoolVrfID(s.plan, inst.plan)
		if key.vrfID != wantVrf {
			continue
		}
		if inst.plan.SourceKind == natSourceSNAT && inRange(key.addr, inst.plan.SNATStart, inst.plan.SNATEnd) {
			return true
		}
		if inst.plan.SourceKind == natSourceMasquerade && len(inst.outsideAddrs) == 1 && key.addr == inst.outsideAddrs[0] {
			return true
		}
	}
	return false
}

func markPoolRunRemoved(removed map[natPoolKey]bool, first, last netip.Addr, vrfID uint32) {
	for cur := uint64(ip4ToUint32(first)); cur <= uint64(ip4ToUint32(last)); cur++ {
		removed[natPoolKey{addr: uint32ToIP4(uint32(cur)), vrfID: vrfID}] = true
	}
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
// [first, last] in vrfID that actually landed in VPP (AC-9).
func undoAddedPoolRun(ops vppOps, first, last netip.Addr, vrfID uint32) error {
	current, err := ops.nat44AddressDump()
	if err != nil {
		return fmt.Errorf("dump NAT44 pool during undo of %s-%s: %w", first, last, err)
	}
	var toDelete []netip.Addr
	for _, entry := range current {
		if entry.VrfID == vrfID && inRange(entry.Addr, first, last) {
			toDelete = append(toDelete, entry.Addr)
		}
	}
	for _, run := range contiguousRuns(toDelete) {
		if err := ops.nat44AddDelAddressRange(addrToIP4(run.first), addrToIP4(run.last), vrfID, false); err != nil {
			return fmt.Errorf("delete NAT44 pool range %s-%s: %w", run.first, run.last, err)
		}
	}
	return nil
}

func undoRestorePoolRun(ops vppOps, first, last netip.Addr, vrfID uint32, uncertain bool) error {
	err := ops.nat44AddDelAddressRange(addrToIP4(first), addrToIP4(last), vrfID, true)
	if err == nil {
		return nil
	}
	if uncertain && errors.Is(err, api.VALUE_EXIST) {
		return nil
	}
	return fmt.Errorf("restore NAT44 pool range %s-%s: %w", first, last, err)
}

func undoDeleteVRFTable(ops vppOps, tableVrfID uint32, uncertain bool) error {
	err := ops.nat44EdAddDelVrfTable(tableVrfID, false)
	if err == nil {
		return nil
	}
	if uncertain && (errors.Is(err, api.NO_SUCH_ENTRY) || errors.Is(err, api.NO_SUCH_FIB)) {
		return nil
	}
	return fmt.Errorf("delete NAT44 VRF table %d: %w", tableVrfID, err)
}

func undoDeleteVRFRoute(ops vppOps, vrfID uint32, uncertain bool) error {
	err := ops.nat44EdAddDelVrfRoute(vrfID, vrfID, false)
	if err == nil {
		return nil
	}
	if uncertain && (errors.Is(err, api.NO_SUCH_ENTRY) || errors.Is(err, api.NO_SUCH_FIB)) {
		return nil
	}
	return fmt.Errorf("delete NAT44 VRF route %d->%d: %w", vrfID, vrfID, err)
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

func undoRestorePoolAddr(ops vppOps, addr ip_types.IP4Address, vrfID uint32, uncertain bool) error {
	err := ops.nat44AddDelAddressRange(addr, addr, vrfID, true)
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
