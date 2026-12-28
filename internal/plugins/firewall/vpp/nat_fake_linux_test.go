// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- realistic VPP v26.06 NAT44-ED fake for reconcile/undo unit tests
// Related: nat_reconcile_linux_test.go -- Phase 3 NAT unit tests driven over natVPP
// Related: apply_test.go -- fakeOps embedded for ACL/limit methods

//go:build linux

package firewallvpp

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/nat_types"
	"go.fd.io/govpp/core"
)

// natVPP models VPP v26.06 NAT44-ED semantics accurately for unit tests:
//   - adding an existing address, interface-addr, output feature, or duplicate
//     (ExtAddr, Protocol, ExtPort) static mapping returns api.VALUE_EXIST (-81).
//   - adding/deleting an address range iterates one address at a time and stops
//     at the first error, keeping earlier mutations.
//   - deleting an interface-bound pool entry whose interface address is absent
//     from the pool removes the entry and still returns api.NO_SUCH_ENTRY (-6).
//   - adding an interface-bound entry while the pool holds the interface's
//     first address fails with api.VALUE_EXIST and keeps no entry; deleting the
//     entry removes that address from the pool.
//   - deleting an interface-bound entry while no interface holds its index
//     fails with api.INVALID_SW_IF_INDEX (-2); deleting an interface removes
//     its output/in/out features while leaving its interface-bound entry and
//     interface-bound static mappings intact.
//   - dumping an interface-bound static mapping emits both the interface-bound
//     entry (Flags: NAT_IS_NONE, ExternalAddr: 0.0.0.0) and, when the interface
//     has an IPv4 address, the resolved entry (ExternalSwIfIndex: ^0).
type natVPP struct {
	*fakeOps

	liveIfaces    map[interface_types.InterfaceIndex]vppInterface
	liveIPv4s     map[interface_types.InterfaceIndex][]netip.Addr
	cfg           nat44Config
	pool          map[netip.Addr]bool
	vrfPools      map[uint32]map[netip.Addr]bool
	vrfTables     map[uint32]map[uint32]bool
	ifaceAddrs    map[interface_types.InterfaceIndex]bool
	outputIfaces  map[interface_types.InterfaceIndex]bool
	ifaceFeatures map[interface_types.InterfaceIndex]nat_types.NatConfigFlags
	mappings      []natStaticMapping

	// natWrites logs every NAT write attempt in call order.
	natWrites []string

	// Fault injection knobs (0 = disabled).
	writeCount         int
	failWriteAt        int
	failWriteErr       error
	loseReplyAt        int
	loseReplyNoEffect  bool
	failRangeAtAddr    netip.Addr
	failAddrDumpOnUndo bool
	ifaceAddrDelHook   func(swIfIndex interface_types.InterfaceIndex) (handled bool, err error)
	ifaceAddrDumpHook  func() (handled bool, out []interface_types.InterfaceIndex, err error)
	failNextWrite      bool
	failNextWriteErr   error
	afterWriteWatch    func(op string)
}

func newNATVPP() *natVPP {
	return &natVPP{
		fakeOps:       newFakeOps(map[string]interface_types.InterfaceIndex{}),
		liveIfaces:    make(map[interface_types.InterfaceIndex]vppInterface),
		liveIPv4s:     make(map[interface_types.InterfaceIndex][]netip.Addr),
		pool:          make(map[netip.Addr]bool),
		vrfPools:      make(map[uint32]map[netip.Addr]bool),
		vrfTables:     make(map[uint32]map[uint32]bool),
		ifaceAddrs:    make(map[interface_types.InterfaceIndex]bool),
		outputIfaces:  make(map[interface_types.InterfaceIndex]bool),
		ifaceFeatures: make(map[interface_types.InterfaceIndex]nat_types.NatConfigFlags),
	}
}

func (v *natVPP) addInterface(idx interface_types.InterfaceIndex, name, tag string, addrs ...string) {
	v.liveIfaces[idx] = vppInterface{Index: idx, Name: name, Tag: tag}
	v.fakeOps.ifaces[name] = idx
	var parsed []netip.Addr
	for _, s := range addrs {
		parsed = append(parsed, netip.MustParseAddr(s))
	}
	v.liveIPv4s[idx] = parsed
	// A-15: an existing interface-bound pool entry follows a newly created
	// interface that reuses the index and puts its first address into the pool.
	if v.ifaceAddrs[idx] && len(parsed) > 0 {
		v.pool[parsed[0]] = true
	}
}

func (v *natVPP) deleteInterface(idx interface_types.InterfaceIndex) {
	if iface, ok := v.liveIfaces[idx]; ok {
		delete(v.fakeOps.ifaces, iface.Name)
	}
	if v.ifaceAddrs[idx] {
		if addrs := v.liveIPv4s[idx]; len(addrs) > 0 {
			delete(v.pool, addrs[0])
		}
	}
	delete(v.liveIfaces, idx)
	delete(v.liveIPv4s, idx)
	// A-22: deleting an interface removes NAT features on it, while leaving
	// interface-bound pool entries (A-15) and static mappings (A-20) behind.
	delete(v.outputIfaces, idx)
	delete(v.ifaceFeatures, idx)
}

// addInterfaceAddr models VPP adding an IPv4 address to an existing interface
// (A-5): when the interface is bound to the NAT44 pool and the pool already
// holds an address of the interface, VPP ignores the new address.
func (v *natVPP) addInterfaceAddr(idx interface_types.InterfaceIndex, addrStr string) {
	addr := netip.MustParseAddr(addrStr)
	prev := v.liveIPv4s[idx]
	heldInPool := false
	for _, existing := range prev {
		if v.pool[existing] {
			heldInPool = true
			break
		}
	}
	v.liveIPv4s[idx] = append(prev, addr)
	if v.ifaceAddrs[idx] && !heldInPool {
		v.pool[addr] = true
	}
}

// delInterfaceAddr models VPP removing an IPv4 address from an existing
// interface (A-5): when the interface is bound to the NAT44 pool, VPP removes
// that address from the pool and does not promote another address on the
// interface into the pool.
func (v *natVPP) delInterfaceAddr(idx interface_types.InterfaceIndex, addrStr string) {
	addr := netip.MustParseAddr(addrStr)
	cur := v.liveIPv4s[idx]
	next := make([]netip.Addr, 0, len(cur))
	for _, a := range cur {
		if a != addr {
			next = append(next, a)
		}
	}
	v.liveIPv4s[idx] = next
	if v.ifaceAddrs[idx] {
		delete(v.pool, addr)
	}
}

func (v *natVPP) resetWriteLog() {
	v.natWrites = nil
	v.writeCount = 0
}

func (v *natVPP) recordWrite(op string, mutate func() error) error {
	v.natWrites = append(v.natWrites, op)
	v.writeCount++
	if v.failNextWrite {
		v.failNextWrite = false
		if v.failNextWriteErr != nil {
			return v.failNextWriteErr
		}
		return errScripted
	}
	if v.failWriteAt != 0 && v.writeCount == v.failWriteAt {
		if v.failWriteErr != nil {
			return v.failWriteErr
		}
		return errScripted
	}
	if v.loseReplyAt != 0 && v.writeCount == v.loseReplyAt {
		if !v.loseReplyNoEffect {
			if err := mutate(); err != nil {
				return err
			}
			if v.afterWriteWatch != nil {
				v.afterWriteWatch(op)
			}
		}
		return core.ErrReplyTimeout
	}
	if err := mutate(); err != nil {
		return err
	}
	if v.afterWriteWatch != nil {
		v.afterWriteWatch(op)
	}
	return nil
}

func (v *natVPP) dumpInterfaces() ([]vppInterface, error) {
	if v.dumpErr != nil {
		return nil, v.dumpErr
	}
	indices := slices.Sorted(maps.Keys(v.liveIfaces))
	out := make([]vppInterface, 0, len(indices))
	for _, idx := range indices {
		out = append(out, v.liveIfaces[idx])
	}
	return out, nil
}

func (v *natVPP) interfaceIPv4Addrs(swIfIndex interface_types.InterfaceIndex) ([]netip.Addr, error) {
	return slices.Clone(v.liveIPv4s[swIfIndex]), nil
}

func (v *natVPP) nat44RunningConfig() (nat44Config, error) {
	return v.cfg, nil
}

func (v *natVPP) nat44Enable() error {
	return v.recordWrite("enable", func() error {
		if v.cfg.enabled {
			return api.VALUE_EXIST
		}
		v.cfg.enabled = true
		return nil
	})
}

func (v *natVPP) nat44Disable() error {
	return v.recordWrite("disable", func() error {
		if !v.cfg.enabled {
			return api.NO_SUCH_ENTRY
		}
		v.cfg.enabled = false
		v.cfg.forwarding = false
		return nil
	})
}

func (v *natVPP) nat44SetForwarding(enable bool) error {
	return v.recordWrite(fmt.Sprintf("forwarding:%v", enable), func() error {
		v.cfg.forwarding = enable
		return nil
	})
}

func (v *natVPP) nat44AddressDump() ([]natPoolAddr, error) {
	if v.failAddrDumpOnUndo {
		return nil, core.ErrReplyTimeout
	}
	var out []natPoolAddr
	for addr := range v.pool {
		out = append(out, natPoolAddr{Addr: addr, VrfID: natGlobalPoolVrfID})
	}
	for vrfID, addrs := range v.vrfPools {
		for addr := range addrs {
			out = append(out, natPoolAddr{Addr: addr, VrfID: vrfID})
		}
	}
	slices.SortFunc(out, func(a, b natPoolAddr) int {
		if cmp := a.Addr.Compare(b.Addr); cmp != 0 {
			return cmp
		}
		if a.VrfID < b.VrfID {
			return -1
		}
		if a.VrfID > b.VrfID {
			return 1
		}
		return 0
	})
	return out, nil
}

func (v *natVPP) nat44AddDelAddressRange(first, last ip_types.IP4Address, vrfID uint32, isAdd bool) error {
	lo := ip4ToAddr(first)
	hi := ip4ToAddr(last)
	op := fmt.Sprintf("pool:%s-%s:add=%v", lo, hi, isAdd)
	if vrfID != natGlobalPoolVrfID {
		op = fmt.Sprintf("pool:%s-%s:vrf=%d:add=%v", lo, hi, vrfID, isAdd)
	}
	return v.recordWrite(op, func() error {
		loU := uint64(ip4ToUint32(lo))
		hiU := uint64(ip4ToUint32(hi))
		targetPool := v.pool
		if vrfID != natGlobalPoolVrfID {
			if v.vrfPools[vrfID] == nil && isAdd {
				v.vrfPools[vrfID] = make(map[netip.Addr]bool)
			}
			targetPool = v.vrfPools[vrfID]
		}
		for cur := loU; cur <= hiU; cur++ {
			addr := uint32ToIP4(uint32(cur))
			if isAdd && v.failRangeAtAddr.IsValid() && addr == v.failRangeAtAddr {
				return errScripted
			}
			if isAdd {
				if v.pool[addr] || targetPool[addr] {
					return api.VALUE_EXIST
				}
				targetPool[addr] = true
			} else {
				if targetPool == nil || !targetPool[addr] {
					return api.NO_SUCH_ENTRY
				}
				delete(targetPool, addr)
			}
		}
		if vrfID != natGlobalPoolVrfID && !isAdd && len(targetPool) == 0 {
			delete(v.vrfPools, vrfID)
		}
		return nil
	})
}

func (v *natVPP) nat44EdAddDelVrfTable(tableVrfID uint32, isAdd bool) error {
	op := fmt.Sprintf("vrfTable:%d:add=%v", tableVrfID, isAdd)
	return v.recordWrite(op, func() error {
		if isAdd {
			if _, exists := v.vrfTables[tableVrfID]; exists {
				return api.VALUE_EXIST
			}
			v.vrfTables[tableVrfID] = make(map[uint32]bool)
			return nil
		}
		if _, exists := v.vrfTables[tableVrfID]; !exists {
			return api.NO_SUCH_ENTRY
		}
		delete(v.vrfTables, tableVrfID)
		return nil
	})
}

func (v *natVPP) nat44EdAddDelVrfRoute(tableVrfID, vrfID uint32, isAdd bool) error {
	op := fmt.Sprintf("vrfRoute:%d->%d:add=%v", tableVrfID, vrfID, isAdd)
	return v.recordWrite(op, func() error {
		routes := v.vrfTables[tableVrfID]
		if routes == nil {
			return api.NO_SUCH_FIB
		}
		if isAdd {
			if routes[vrfID] {
				return api.VALUE_EXIST
			}
			routes[vrfID] = true
			return nil
		}
		if !routes[vrfID] {
			return api.NO_SUCH_ENTRY
		}
		delete(routes, vrfID)
		return nil
	})
}

func (v *natVPP) nat44EdVrfTablesDump() ([]natVRFTableEntry, error) {
	tableIDs := slices.Sorted(maps.Keys(v.vrfTables))
	out := make([]natVRFTableEntry, 0, len(tableIDs))
	for _, tableID := range tableIDs {
		out = append(out, natVRFTableEntry{
			TableVrfID: tableID,
			VrfIDs:     slices.Sorted(maps.Keys(v.vrfTables[tableID])),
		})
	}
	return out, nil
}

func (v *natVPP) nat44InterfaceAddrDump() ([]interface_types.InterfaceIndex, error) {
	if v.ifaceAddrDumpHook != nil {
		if handled, out, err := v.ifaceAddrDumpHook(); handled {
			return out, err
		}
	}
	out := slices.Sorted(maps.Keys(v.ifaceAddrs))
	return out, nil
}

func (v *natVPP) nat44AddDelInterfaceAddr(swIfIndex interface_types.InterfaceIndex, isAdd bool) error {
	op := fmt.Sprintf("ifaceAddr:%d:add=%v", swIfIndex, isAdd)
	return v.recordWrite(op, func() error {
		if !isAdd && v.ifaceAddrDelHook != nil {
			if handled, err := v.ifaceAddrDelHook(swIfIndex); handled {
				return err
			}
		}
		if _, live := v.liveIfaces[swIfIndex]; !live {
			return api.INVALID_SW_IF_INDEX
		}
		addrs := v.liveIPv4s[swIfIndex]
		if isAdd {
			if v.ifaceAddrs[swIfIndex] {
				return api.VALUE_EXIST
			}
			if len(addrs) > 0 && v.pool[addrs[0]] {
				return api.VALUE_EXIST
			}
			v.ifaceAddrs[swIfIndex] = true
			if len(addrs) > 0 {
				v.pool[addrs[0]] = true
			}
			return nil
		}
		if !v.ifaceAddrs[swIfIndex] {
			return api.NO_SUCH_ENTRY
		}
		delete(v.ifaceAddrs, swIfIndex)
		if len(addrs) > 0 {
			if !v.pool[addrs[0]] {
				return api.NO_SUCH_ENTRY
			}
			delete(v.pool, addrs[0])
		}
		return nil
	})
}

func (v *natVPP) nat44AddDelStaticMapping(m natStaticMapping) error {
	op := fmt.Sprintf("mapping:%s:proto=%d:eport=%d:add=%v", m.Tag, m.Protocol, m.ExternalPort, m.IsAdd)
	return v.recordWrite(op, func() error {
		if m.IsAdd {
			return v.addStaticMapping(m)
		}
		return v.delStaticMapping(m)
	})
}

func (v *natVPP) addStaticMapping(m natStaticMapping) error {
	newExt, hasNewExt := v.mappingResolvedExt(m)
	for _, existing := range v.mappings {
		if existing.VrfID != m.VrfID {
			continue
		}
		if m.ExternalSwIfIndex != noSwIfIndex && existing.ExternalSwIfIndex == m.ExternalSwIfIndex &&
			existing.Protocol == m.Protocol && existing.ExternalPort == m.ExternalPort {
			return api.VALUE_EXIST
		}
		exExt, hasExExt := v.mappingResolvedExt(existing)
		if hasNewExt && hasExExt && exExt == newExt &&
			existing.Protocol == m.Protocol && existing.ExternalPort == m.ExternalPort {
			return api.VALUE_EXIST
		}
	}
	stored := m
	stored.IsAdd = false
	v.mappings = append(v.mappings, stored)
	return nil
}

func (v *natVPP) delStaticMapping(m natStaticMapping) error {
	for i, existing := range v.mappings {
		if existing.VrfID != m.VrfID {
			continue
		}
		if m.ExternalSwIfIndex != noSwIfIndex {
			if existing.ExternalSwIfIndex == m.ExternalSwIfIndex &&
				existing.Protocol == m.Protocol &&
				existing.ExternalPort == m.ExternalPort &&
				existing.LocalAddr == m.LocalAddr &&
				existing.LocalPort == m.LocalPort {
				v.mappings = slices.Delete(v.mappings, i, i+1)
				return nil
			}
			continue
		}
		if existing.ExternalSwIfIndex == noSwIfIndex &&
			existing.ExternalAddr == m.ExternalAddr &&
			existing.Protocol == m.Protocol &&
			existing.ExternalPort == m.ExternalPort &&
			existing.LocalAddr == m.LocalAddr &&
			existing.LocalPort == m.LocalPort {
			v.mappings = slices.Delete(v.mappings, i, i+1)
			return nil
		}
	}
	return api.NO_SUCH_ENTRY
}

func (v *natVPP) mappingResolvedExt(m natStaticMapping) (ip_types.IP4Address, bool) {
	if m.ExternalSwIfIndex == noSwIfIndex {
		return m.ExternalAddr, true
	}
	addrs := v.liveIPv4s[m.ExternalSwIfIndex]
	if len(addrs) == 0 {
		return ip_types.IP4Address{}, false
	}
	return addrToIP4(addrs[0]), true
}

func (v *natVPP) nat44StaticMappingDump() ([]natStaticMapping, error) {
	var out []natStaticMapping
	for _, m := range v.mappings {
		if m.ExternalSwIfIndex != noSwIfIndex {
			// A-7: interface-bound mapping listed with ExternalAddr=0.0.0.0 and
			// Flags=NAT_IS_NONE, plus a duplicate resolved entry when the
			// interface holds an IPv4 address.
			ifaceEntry := m
			ifaceEntry.ExternalAddr = ip_types.IP4Address{}
			ifaceEntry.Flags = nat_types.NAT_IS_NONE
			out = append(out, ifaceEntry)
			if addrs := v.liveIPv4s[m.ExternalSwIfIndex]; len(addrs) > 0 {
				resolved := m
				resolved.ExternalSwIfIndex = noSwIfIndex
				resolved.ExternalAddr = addrToIP4(addrs[0])
				out = append(out, resolved)
			}
			continue
		}
		out = append(out, m)
	}
	return out, nil
}

func (v *natVPP) nat44InterfaceFeatureDump() ([]natIfaceFeature, error) {
	var out []natIfaceFeature
	for _, idx := range slices.Sorted(maps.Keys(v.ifaceFeatures)) {
		flags := v.ifaceFeatures[idx]
		if flags == 0 {
			continue
		}
		out = append(out, natIfaceFeature{SwIfIndex: idx, Flags: flags})
	}
	return out, nil
}

func (v *natVPP) nat44OutputInterfaceDump() ([]interface_types.InterfaceIndex, error) {
	return slices.Sorted(maps.Keys(v.outputIfaces)), nil
}

func (v *natVPP) nat44AddDelOutputInterface(swIfIndex interface_types.InterfaceIndex, isAdd bool) error {
	op := fmt.Sprintf("outIface:%d:add=%v", swIfIndex, isAdd)
	return v.recordWrite(op, func() error {
		if isAdd {
			if v.outputIfaces[swIfIndex] {
				return api.VALUE_EXIST
			}
			v.outputIfaces[swIfIndex] = true
			return nil
		}
		if !v.outputIfaces[swIfIndex] {
			return api.NO_SUCH_ENTRY
		}
		delete(v.outputIfaces, swIfIndex)
		return nil
	})
}

func (v *natVPP) nat44AddDelInterfaceFeature(swIfIndex interface_types.InterfaceIndex, isInside, isAdd bool) error {
	side := "out"
	bit := nat_types.NAT_IS_OUTSIDE
	if isInside {
		side = "in"
		bit = nat_types.NAT_IS_INSIDE
	}
	op := fmt.Sprintf("ifaceFeat:%d:%s:add=%v", swIfIndex, side, isAdd)
	return v.recordWrite(op, func() error {
		if isAdd {
			v.ifaceFeatures[swIfIndex] |= bit
			return nil
		}
		v.ifaceFeatures[swIfIndex] &^= bit
		if v.ifaceFeatures[swIfIndex] == 0 {
			delete(v.ifaceFeatures, swIfIndex)
		}
		return nil
	})
}

// natVPPSnapshot captures the complete NAT state of natVPP for exact equality
// checks after rollback or unchanged applies.
type natVPPSnapshot struct {
	cfg           nat44Config
	pool          []netip.Addr
	vrfPools      map[uint32][]netip.Addr
	vrfTables     map[uint32][]uint32
	ifaceAddrs    []interface_types.InterfaceIndex
	outputIfaces  []interface_types.InterfaceIndex
	ifaceFeatures []natIfaceFeature
	mappings      []natStaticMapping
}

func (v *natVPP) snapshot() natVPPSnapshot {
	pool := make([]netip.Addr, 0, len(v.pool))
	for a := range v.pool {
		pool = append(pool, a)
	}
	slices.SortFunc(pool, netip.Addr.Compare)

	var vrfPools map[uint32][]netip.Addr
	if len(v.vrfPools) > 0 {
		vrfPools = make(map[uint32][]netip.Addr, len(v.vrfPools))
		for vrfID, addrs := range v.vrfPools {
			list := make([]netip.Addr, 0, len(addrs))
			for a := range addrs {
				list = append(list, a)
			}
			slices.SortFunc(list, netip.Addr.Compare)
			vrfPools[vrfID] = list
		}
	}

	var vrfTables map[uint32][]uint32
	if len(v.vrfTables) > 0 {
		vrfTables = make(map[uint32][]uint32, len(v.vrfTables))
		for tableID, routes := range v.vrfTables {
			vrfTables[tableID] = slices.Sorted(maps.Keys(routes))
		}
	}

	var feats []natIfaceFeature
	for _, idx := range slices.Sorted(maps.Keys(v.ifaceFeatures)) {
		if v.ifaceFeatures[idx] != 0 {
			feats = append(feats, natIfaceFeature{SwIfIndex: idx, Flags: v.ifaceFeatures[idx]})
		}
	}

	ms := slices.Clone(v.mappings)
	slices.SortFunc(ms, compareMappings)

	return natVPPSnapshot{
		cfg:           v.cfg,
		pool:          pool,
		vrfPools:      vrfPools,
		vrfTables:     vrfTables,
		ifaceAddrs:    slices.Sorted(maps.Keys(v.ifaceAddrs)),
		outputIfaces:  slices.Sorted(maps.Keys(v.outputIfaces)),
		ifaceFeatures: feats,
		mappings:      ms,
	}
}

func compareMappings(a, b natStaticMapping) int {
	if a.VrfID != b.VrfID {
		if a.VrfID < b.VrfID {
			return -1
		}
		return 1
	}
	if a.Tag != b.Tag {
		if a.Tag < b.Tag {
			return -1
		}
		return 1
	}
	if a.Protocol != b.Protocol {
		return int(a.Protocol) - int(b.Protocol)
	}
	if a.ExternalSwIfIndex != b.ExternalSwIfIndex {
		if a.ExternalSwIfIndex < b.ExternalSwIfIndex {
			return -1
		}
		return 1
	}
	if cmp := ip4ToAddr(a.ExternalAddr).Compare(ip4ToAddr(b.ExternalAddr)); cmp != 0 {
		return cmp
	}
	if a.ExternalPort != b.ExternalPort {
		return int(a.ExternalPort) - int(b.ExternalPort)
	}
	if cmp := ip4ToAddr(a.LocalAddr).Compare(ip4ToAddr(b.LocalAddr)); cmp != 0 {
		return cmp
	}
	return int(a.LocalPort) - int(b.LocalPort)
}

func assertSnapshotEqual(t *testing.T, label string, want, got natVPPSnapshot) {
	t.Helper()
	if want.cfg != got.cfg {
		t.Errorf("%s: cfg = %+v, want %+v", label, got.cfg, want.cfg)
	}
	if !slices.Equal(want.pool, got.pool) {
		t.Errorf("%s: pool = %v, want %v", label, got.pool, want.pool)
	}
	if !maps.EqualFunc(want.vrfPools, got.vrfPools, slices.Equal) {
		t.Errorf("%s: vrfPools = %v, want %v", label, got.vrfPools, want.vrfPools)
	}
	if !maps.EqualFunc(want.vrfTables, got.vrfTables, slices.Equal) {
		t.Errorf("%s: vrfTables = %v, want %v", label, got.vrfTables, want.vrfTables)
	}
	if !slices.Equal(want.ifaceAddrs, got.ifaceAddrs) {
		t.Errorf("%s: ifaceAddrs = %v, want %v", label, got.ifaceAddrs, want.ifaceAddrs)
	}
	if !slices.Equal(want.outputIfaces, got.outputIfaces) {
		t.Errorf("%s: outputIfaces = %v, want %v", label, got.outputIfaces, want.outputIfaces)
	}
	if !slices.Equal(want.ifaceFeatures, got.ifaceFeatures) {
		t.Errorf("%s: ifaceFeatures = %+v, want %+v", label, got.ifaceFeatures, want.ifaceFeatures)
	}
	if !slices.Equal(want.mappings, got.mappings) {
		t.Errorf("%s: mappings =\n  got:  %+v\n  want: %+v", label, got.mappings, want.mappings)
	}
}
