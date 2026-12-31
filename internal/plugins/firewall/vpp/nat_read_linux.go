// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- NAT44-ED read phase, ownership records, and foreign-state refusals
// Related: nat_plan.go -- shared NAT planner consumed by Verify and Apply
// Related: nat_linux.go -- NAT write, undo, and departed-object removal phases
// Related: backend_linux.go -- reconcileWithOps calls readNATState before any write

//go:build linux

package firewallvpp

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/nat44_ed"
	"go.fd.io/govpp/binapi/nat_types"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	natTagPrefix         = "ze/"
	natOutsideRecordTag  = "ze-nat/outside"
	natPoolRecordTag     = "ze-nat/pool"
	natRecordProtocol    = uint8(255)
	natOutsideRecordPort = uint16(65535)
	natPoolRecordPortMin = uint16(1)
	natPoolRecordPortMax = uint16(65534)
	noSwIfIndex          = ^interface_types.InterfaceIndex(0)
	natGlobalPoolVrfID   = ^uint32(0)
	maxVPPDisplayLen     = 64

	// nat44NonDefaultFlags lists NAT44-ED mode flags that conflict with Ze's
	// default endpoint-dependent mode.
	nat44NonDefaultFlags = nat44_ed.NAT44_IS_STATIC_MAPPING_ONLY |
		nat44_ed.NAT44_IS_CONNECTION_TRACKING |
		nat44_ed.NAT44_IS_OUT2IN_DPO

	natForeignPoolWhy = "VPP has one NAT44 address pool, so it would hand this foreign address to Ze's translated connections"
	natPluginDisable  = "vppctl nat44 plugin disable"
)

// natRecordLocalAddr is the placeholder local address written into the
// ze-nat/outside ownership record. The record uses NAT_IS_OUT2IN_ONLY and
// protocol 255 port 65535, so VPP never inserts it into in2out and no packet
// can match it.
var natRecordLocalAddr = ip_types.IP4Address{127, 0, 0, 1}

// natPoolRange is one closed IPv4 address range recorded by a ze-nat/pool entry.
type natPoolRange struct {
	first, last netip.Addr
	record      natStaticMapping
}

// natPoolKey keys one VPP NAT44 pool address by IPv4 address and VRF table ID.
type natPoolKey struct {
	addr  netip.Addr
	vrfID uint32
}

// natVRFAddrKey keys port allocation for ze-nat/pool records per VRF and start IP.
type natVRFAddrKey struct {
	vrfID uint32
	addr  netip.Addr
}

// resolvedNATInstance holds one active planned NAT instance resolved against live VPP interfaces.
type resolvedNATInstance struct {
	plan             natInstancePlan
	pending          bool
	outside          vppInterface
	outsideAddrs     []netip.Addr
	wantedOutsideRec *natStaticMapping
	wantedPoolRec    *natStaticMapping
}

// natReconcileState holds the live VPP NAT44 state discovered in step 1 of an
// apply, together with mutable tracking updated by writeNAT for step 7 removal.
type natReconcileState struct {
	plan   natPlan
	cfg    nat44Config
	ifaces []vppInterface

	// skip is true when NAT44 is absent or disabled and no NAT is wanted.
	skip bool

	// pendingOutsideIfaces lists configured outside interfaces that do not exist
	// in VPP yet. No NAT state is written for pending instances.
	pendingOutsideIfaces []string

	// resolved aligns 1:1 with plan.Instances when plan.Active is true.
	resolved []*resolvedNATInstance

	// liveIfaceByIndex indexes all live VPP interfaces by SwIfIndex.
	liveIfaceByIndex map[interface_types.InterfaceIndex]vppInterface

	// Discovered live VPP NAT44 state.
	poolAddrs           map[natPoolKey]bool
	ifaceAddrs          map[interface_types.InterfaceIndex]bool
	ifaceFeatures       []natIfaceFeature
	outputIfaces        map[interface_types.InterfaceIndex]bool
	liveVRFTables       map[uint32]map[uint32]bool
	ownedOutsideRecords []natStaticMapping
	ownedIfaces         map[interface_types.InterfaceIndex]bool
	ownedVRFs           map[uint32]bool
	ownedPoolRecords    []natPoolRange
	ownedDNATs          []natStaticMapping
	foreignMappings     []natStaticMapping
	ownedIfaceIPv4s     map[interface_types.InterfaceIndex][]netip.Addr
	proto255UsedPorts   map[natVRFAddrKey]map[uint16]bool

	// Updated during writeNAT so removeDepartedNAT knows what to keep and what
	// departed Ze objects were actually deleted.
	deletedDNATIdx       map[int]bool
	keptDNATIdx          map[int]bool
	deletedPoolRecIdx    map[int]bool
	deletedOutsideRecIdx map[int]bool
	deletedIfaceAddr     map[interface_types.InterfaceIndex]bool
	removedPoolAddrs     map[natPoolKey]bool

	// Set by removeDepartedNAT when a ze-nat/outside record must stay because
	// its interface index no longer exists in VPP (AC-24).
	hasStaleInterfaceRecord bool
}

// readNATState reads VPP's NAT44 configuration and objects before any write
// happens. It refuses incompatible VPP modes, multi-address masquerade
// interfaces, and foreign NAT44 state that would mix with Ze's NAT.
func readNATState(ops vppOps, plan natPlan, ifaces []vppInterface) (*natReconcileState, error) {
	cfg, err := ops.nat44RunningConfig()
	if err != nil {
		return nil, fmt.Errorf("read NAT44 running config: %w", err)
	}

	state := newNATReconcileState(plan, cfg, ifaces)

	if cfg.pluginAbsent {
		if !plan.Active {
			state.skip = true
			return state, nil
		}
		return nil, opererr.New(
			"VPP does not have nat_plugin.so loaded",
			"NAT chains under firewall backend vpp require VPP's NAT44-ED plugin",
			"ze show diagnostic "+codeDoctorVPPNATPlugin,
		)
	}

	if !cfg.enabled {
		if !plan.Active {
			state.skip = true
			return state, nil
		}
		if err := state.resolveOutsideAndAddrs(ops); err != nil {
			return nil, err
		}
		return state, nil
	}

	if plan.Active {
		if err := refuseIncompatibleNAT44Config(cfg); err != nil {
			return nil, err
		}
	}

	if err := state.dumpLiveNAT(ops); err != nil {
		return nil, err
	}
	if err := state.readOwnedIfaceAddrs(ops); err != nil {
		return nil, err
	}
	if plan.Active {
		if err := state.resolveOutsideAndAddrs(ops); err != nil {
			return nil, err
		}
	}
	if plan.Active && state.hasResolvedInstance() {
		if err := state.refuseForeignNATState(); err != nil {
			return nil, err
		}
	}
	return state, nil
}

func newNATReconcileState(plan natPlan, cfg nat44Config, ifaces []vppInterface) *natReconcileState {
	byIdx := make(map[interface_types.InterfaceIndex]vppInterface, len(ifaces))
	for _, iface := range ifaces {
		byIdx[iface.Index] = iface
	}
	return &natReconcileState{
		plan:                 plan,
		cfg:                  cfg,
		ifaces:               ifaces,
		liveIfaceByIndex:     byIdx,
		poolAddrs:            make(map[natPoolKey]bool),
		ifaceAddrs:           make(map[interface_types.InterfaceIndex]bool),
		outputIfaces:         make(map[interface_types.InterfaceIndex]bool),
		liveVRFTables:        make(map[uint32]map[uint32]bool),
		ownedIfaces:          make(map[interface_types.InterfaceIndex]bool),
		ownedVRFs:            make(map[uint32]bool),
		ownedIfaceIPv4s:      make(map[interface_types.InterfaceIndex][]netip.Addr),
		proto255UsedPorts:    make(map[natVRFAddrKey]map[uint16]bool),
		deletedDNATIdx:       make(map[int]bool),
		keptDNATIdx:          make(map[int]bool),
		deletedPoolRecIdx:    make(map[int]bool),
		deletedOutsideRecIdx: make(map[int]bool),
		deletedIfaceAddr:     make(map[interface_types.InterfaceIndex]bool),
		removedPoolAddrs:     make(map[natPoolKey]bool),
	}
}

func refuseIncompatibleNAT44Config(cfg nat44Config) error {
	if cfg.flags&nat44NonDefaultFlags != 0 {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("VPP NAT44-ED is enabled with non-default mode flags ").Str(cfg.flags.String()).String(),
			"Ze requires default endpoint-dependent NAT44-ED mode without static-mapping-only, connection-tracking, or out2in-dpo flags",
			natPluginDisable,
		)
	}
	if cfg.insideVrf != 0 {
		return refuseNonZeroNATVRF(cfg)
	}
	if cfg.outsideVrf != 0 {
		return refuseNonZeroNATVRF(cfg)
	}
	return nil
}

func refuseNonZeroNATVRF(cfg nat44Config) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str("VPP NAT44-ED is enabled with non-zero VRF tables (inside ").Int(int64(cfg.insideVrf)).
			Str(", outside ").Int(int64(cfg.outsideVrf)).Str(")").String(),
		"Ze programs VPP NAT44-ED in default VRF 0 only",
		natPluginDisable,
	)
}

func (s *natReconcileState) dumpLiveNAT(ops vppOps) error {
	pool, err := ops.nat44AddressDump()
	if err != nil {
		return fmt.Errorf("dump NAT44 pool addresses: %w", err)
	}
	for _, entry := range pool {
		s.poolAddrs[natPoolKey{addr: entry.Addr, vrfID: entry.VrfID}] = true
	}

	ifaceAddrs, err := ops.nat44InterfaceAddrDump()
	if err != nil {
		return fmt.Errorf("dump NAT44 interface pool bindings: %w", err)
	}
	for _, idx := range ifaceAddrs {
		s.ifaceAddrs[idx] = true
	}

	mappings, err := ops.nat44StaticMappingDump()
	if err != nil {
		return fmt.Errorf("dump NAT44 static mappings: %w", err)
	}
	s.classifyMappings(mappings)

	features, err := ops.nat44InterfaceFeatureDump()
	if err != nil {
		return fmt.Errorf("dump NAT44 interface features: %w", err)
	}
	s.ifaceFeatures = features

	outputs, err := ops.nat44OutputInterfaceDump()
	if err != nil {
		return fmt.Errorf("dump NAT44 output interfaces: %w", err)
	}
	for _, idx := range outputs {
		s.outputIfaces[idx] = true
	}

	vrfTables, err := ops.nat44EdVrfTablesDump()
	if err != nil {
		return fmt.Errorf("dump NAT44 VRF tables: %w", err)
	}
	for _, entry := range vrfTables {
		routes := s.liveVRFTables[entry.TableVrfID]
		if routes == nil {
			routes = make(map[uint32]bool, len(entry.VrfIDs))
			s.liveVRFTables[entry.TableVrfID] = routes
		}
		for _, id := range entry.VrfIDs {
			routes[id] = true
		}
	}
	return nil
}

func (s *natReconcileState) classifyMappings(mappings []natStaticMapping) {
	for _, m := range mappings {
		if m.Protocol == natRecordProtocol && m.ExternalSwIfIndex == noSwIfIndex {
			key := natVRFAddrKey{vrfID: m.VrfID, addr: ip4ToAddr(m.ExternalAddr)}
			if s.proto255UsedPorts[key] == nil {
				s.proto255UsedPorts[key] = make(map[uint16]bool)
			}
			s.proto255UsedPorts[key][m.ExternalPort] = true
		}

		switch {
		case m.Tag == natOutsideRecordTag:
			// VPP lists an interface-bound mapping twice when its interface has
			// an IPv4 address: once with ExternalSwIfIndex and once resolved
			// with ExternalSwIfIndex == ^0. Keep the interface-bound entry and
			// ignore the resolved duplicate (A-7).
			if m.ExternalSwIfIndex == noSwIfIndex {
				continue
			}
			if m.Protocol == natRecordProtocol && m.ExternalPort == natOutsideRecordPort {
				s.ownedOutsideRecords = append(s.ownedOutsideRecords, m)
				s.ownedIfaces[m.ExternalSwIfIndex] = true
				if m.VrfID != 0 {
					s.ownedVRFs[m.VrfID] = true
				}
			}
		case m.Tag == natPoolRecordTag:
			if m.ExternalSwIfIndex == noSwIfIndex &&
				m.Protocol == natRecordProtocol &&
				m.ExternalPort >= natPoolRecordPortMin &&
				m.ExternalPort <= natPoolRecordPortMax {
				first := ip4ToAddr(m.ExternalAddr)
				last := ip4ToAddr(m.LocalAddr)
				s.ownedPoolRecords = append(s.ownedPoolRecords, natPoolRange{
					first:  first,
					last:   last,
					record: m,
				})
				if m.VrfID != 0 {
					s.ownedVRFs[m.VrfID] = true
				}
			}
		case isNATTag(m.Tag):
			s.ownedDNATs = append(s.ownedDNATs, m)
		default:
			s.foreignMappings = append(s.foreignMappings, m)
		}
	}
}

func (s *natReconcileState) readOwnedIfaceAddrs(ops vppOps) error {
	var indices []interface_types.InterfaceIndex
	for idx := range s.ifaceAddrs {
		if !s.ownedIfaces[idx] {
			continue
		}
		if _, live := s.liveIfaceByIndex[idx]; !live {
			continue
		}
		indices = append(indices, idx)
	}
	slices.Sort(indices)
	for _, idx := range indices {
		addrs, err := ops.interfaceIPv4Addrs(idx)
		if err != nil {
			return fmt.Errorf("read IPv4 addresses for interface index %d: %w", idx, err)
		}
		s.ownedIfaceIPv4s[idx] = addrs
	}
	return nil
}

func (s *natReconcileState) hasResolvedInstance() bool {
	for _, inst := range s.resolved {
		if !inst.pending {
			return true
		}
	}
	return false
}

func (s *natReconcileState) hasLiveVRFTable(vrfID uint32) bool {
	if _, ok := s.liveVRFTables[vrfID]; ok {
		return true
	}
	if root := s.liveVRFTables[0]; root != nil && root[vrfID] {
		return true
	}
	return false
}

func (s *natReconcileState) hasLiveVRFRoute(vrfID uint32) bool {
	if routes := s.liveVRFTables[vrfID]; routes != nil && routes[vrfID] {
		return true
	}
	if root := s.liveVRFTables[0]; root != nil && root[vrfID] {
		return true
	}
	return false
}

func (s *natReconcileState) resolveOutsideAndAddrs(ops vppOps) error {
	s.resolved = make([]*resolvedNATInstance, 0, len(s.plan.Instances))
	for i := range s.plan.Instances {
		instPlan := s.plan.Instances[i]
		iface, found := resolveOutsideInterface(s.ifaces, instPlan.OutsideInterface)
		if !found {
			s.pendingOutsideIfaces = append(s.pendingOutsideIfaces, instPlan.OutsideInterface)
			s.resolved = append(s.resolved, &resolvedNATInstance{
				plan:    instPlan,
				pending: true,
			})
			continue
		}

		addrs, cached := s.ownedIfaceIPv4s[iface.Index]
		if !cached {
			var err error
			addrs, err = ops.interfaceIPv4Addrs(iface.Index)
			if err != nil {
				return fmt.Errorf("read IPv4 addresses for outside interface %q: %w", instPlan.OutsideInterface, err)
			}
		}

		if instPlan.SourceKind == natSourceMasquerade && len(addrs) > 1 {
			var tb textbuf.Buffer
			return opererr.New(
				tb.Str(instPlan.OutsideTermLocation).Str(": masquerade interface ").Quoted(instPlan.OutsideInterface).
					Str(" has ").Int(int64(len(addrs))).Str(" live IPv4 addresses in VPP").String(),
				"Linux chooses the masquerade address by next hop, while VPP takes only the first address of the interface",
				"replace masquerade with snat to the wanted address, or remove the extra IPv4 addresses from "+instPlan.OutsideInterface,
			)
		}

		s.resolved = append(s.resolved, &resolvedNATInstance{
			plan:         instPlan,
			outside:      iface,
			outsideAddrs: addrs,
		})
	}
	return nil
}

func (s *natReconcileState) refuseForeignNATState() error {
	if err := s.refuseForeignVRFTables(); err != nil {
		return err
	}
	if err := s.refuseForeignPoolAddrs(); err != nil {
		return err
	}
	if err := s.refuseForeignIfaceAddrs(); err != nil {
		return err
	}
	if err := s.refuseForeignNATInterfaces(); err != nil {
		return err
	}
	return s.refuseCollidingForeignMappings()
}

func (s *natReconcileState) refuseForeignVRFTables() error {
	tableIDs := make([]uint32, 0, len(s.liveVRFTables))
	for tableID := range s.liveVRFTables {
		tableIDs = append(tableIDs, tableID)
	}
	slices.Sort(tableIDs)
	for _, tableID := range tableIDs {
		routes := s.liveVRFTables[tableID]
		if tableID != 0 {
			if !s.ownedVRFs[tableID] {
				var tb, fix textbuf.Buffer
				return opererr.New(
					tb.Str("VPP NAT44 holds foreign VRF table ").Int(int64(tableID)).String(),
					natForeignPoolWhy,
					fix.Str("vppctl nat44 del vrf table ").Int(int64(tableID)).String(),
				)
			}
		}
		destIDs := make([]uint32, 0, len(routes))
		for destID := range routes {
			destIDs = append(destIDs, destID)
		}
		slices.Sort(destIDs)
		for _, destID := range destIDs {
			if destID == 0 {
				continue
			}
			if tableID == 0 {
				if !s.ownedVRFs[destID] {
					var tb, fix textbuf.Buffer
					return opererr.New(
						tb.Str("VPP NAT44 holds foreign VRF route to table ").Int(int64(destID)).String(),
						natForeignPoolWhy,
						fix.Str("vppctl nat44 del vrf table ").Int(int64(destID)).String(),
					)
				}
				continue
			}
			if destID != tableID {
				var tb, fix textbuf.Buffer
				return opererr.New(
					tb.Str("VPP NAT44 VRF table ").Int(int64(tableID)).
						Str(" holds foreign route to VRF ").Int(int64(destID)).String(),
					natForeignPoolWhy,
					fix.Str("vppctl nat44 del vrf table ").Int(int64(tableID)).String(),
				)
			}
		}
	}
	return nil
}

func (s *natReconcileState) refuseForeignPoolAddrs() error {
	keys := make([]natPoolKey, 0, len(s.poolAddrs))
	for key := range s.poolAddrs {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, compareNATPoolKeys)
	for _, key := range keys {
		if s.poolAddrOwned(key) {
			continue
		}
		var tb, fix textbuf.Buffer
		tb.Str("VPP NAT44 pool holds foreign address ").Str(key.addr.String())
		fix.Str("vppctl nat44 add address ").Str(key.addr.String())
		if key.vrfID != 0 && key.vrfID != natGlobalPoolVrfID {
			tb.Str(" in VRF ").Int(int64(key.vrfID))
			fix.Str(" tenant-vrf ").Int(int64(key.vrfID))
		}
		fix.Str(" del")
		return opererr.New(
			tb.String(),
			natForeignPoolWhy,
			fix.String(),
		)
	}
	return nil
}

func compareNATPoolKeys(a, b natPoolKey) int {
	if cmp := a.addr.Compare(b.addr); cmp != 0 {
		return cmp
	}
	if a.vrfID < b.vrfID {
		return -1
	}
	if a.vrfID > b.vrfID {
		return 1
	}
	return 0
}

func (s *natReconcileState) poolAddrOwned(key natPoolKey) bool {
	if s.poolAddrInRecords(key) {
		return true
	}
	if key.vrfID == natGlobalPoolVrfID || key.vrfID == 0 {
		for _, addrs := range s.ownedIfaceIPv4s {
			if slices.Contains(addrs, key.addr) {
				return true
			}
		}
	}
	return false
}

func (s *natReconcileState) poolAddrInRecords(key natPoolKey) bool {
	for i := range s.ownedPoolRecords {
		r := &s.ownedPoolRecords[i]
		if !inRange(key.addr, r.first, r.last) {
			continue
		}
		if r.record.VrfID == key.vrfID {
			return true
		}
		if key.vrfID == natGlobalPoolVrfID && r.record.VrfID == 0 {
			return true
		}
	}
	return false
}

func (s *natReconcileState) refuseForeignIfaceAddrs() error {
	indices := make([]interface_types.InterfaceIndex, 0, len(s.ifaceAddrs))
	for idx := range s.ifaceAddrs {
		indices = append(indices, idx)
	}
	slices.Sort(indices)
	for _, idx := range indices {
		if s.ownedIfaces[idx] {
			continue
		}
		label, vppName, live := s.describeInterface(idx)
		fix := natPluginDisable
		if live {
			var fb textbuf.Buffer
			fix = fb.Str("vppctl nat44 add interface address ").Str(vppName).Str(" del").String()
		}
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("VPP NAT44 pool holds foreign interface address binding on ").Str(label).String(),
			natForeignPoolWhy,
			fix,
		)
	}
	return nil
}

func (s *natReconcileState) refuseForeignNATInterfaces() error {
	for _, feat := range s.ifaceFeatures {
		if s.ownedIfaces[feat.SwIfIndex] {
			continue
		}
		label, vppName, live := s.describeInterface(feat.SwIfIndex)
		fix := natPluginDisable
		if live {
			fix = vppctlDelNATFeatureCmd(vppName, feat.Flags)
		}
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("VPP interface ").Str(label).Str(" has a foreign NAT44 feature enabled").String(),
			"VPP NAT44 shares one translation table across interfaces, so a foreign NAT interface would interact with Ze's pool",
			fix,
		)
	}

	outputs := make([]interface_types.InterfaceIndex, 0, len(s.outputIfaces))
	for idx := range s.outputIfaces {
		outputs = append(outputs, idx)
	}
	slices.Sort(outputs)
	for _, idx := range outputs {
		if s.ownedIfaces[idx] {
			continue
		}
		label, vppName, live := s.describeInterface(idx)
		fix := natPluginDisable
		if live {
			var fb textbuf.Buffer
			fix = fb.Str("vppctl set interface nat44 out ").Str(vppName).Str(" output-feature del").String()
		}
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("VPP interface ").Str(label).Str(" has a foreign NAT44 output feature enabled").String(),
			"VPP NAT44 shares one translation table across interfaces, so a foreign output interface would use Ze's pool",
			fix,
		)
	}
	return nil
}

func (s *natReconcileState) refuseCollidingForeignMappings() error {
	for _, inst := range s.resolved {
		if inst.pending {
			continue
		}
		for i := range inst.plan.DNATs {
			want := &inst.plan.DNATs[i]
			wantExt := addrToIP4(want.ExtAddr)
			for _, fm := range s.foreignMappings {
				if fm.ExternalSwIfIndex != noSwIfIndex {
					continue
				}
				if fm.VrfID != inst.plan.VrfID {
					continue
				}
				if fm.ExternalAddr != wantExt {
					continue
				}
				if fm.Protocol != want.Protocol {
					continue
				}
				if fm.ExternalPort != want.ExtPort {
					continue
				}
				proto := vppProtoName(want.Protocol)
				var tb, fix textbuf.Buffer
				tb.Str(want.Location).Str(": VPP already holds a foreign NAT44 static mapping for ").
					Str(proto).Byte(' ').Str(want.ExtAddr.String()).Byte(':').Int(int64(want.ExtPort))
				if inst.plan.VrfID != 0 {
					tb.Str(" in VRF ").Int(int64(inst.plan.VrfID))
				}
				if tag := boundVPPText(fm.Tag, maxVPPDisplayLen); tag != "" {
					tb.Str(" (tag ").Quoted(tag).Byte(')')
				}
				fix.Str("vppctl nat44 add static mapping ").Str(proto).
					Str(" local ").Str(ip4ToAddr(fm.LocalAddr).String()).Byte(' ').Int(int64(fm.LocalPort)).
					Str(" external ").Str(want.ExtAddr.String()).Byte(' ').Int(int64(want.ExtPort))
				if inst.plan.VrfID != 0 {
					fix.Str(" vrf ").Int(int64(inst.plan.VrfID))
				}
				fix.Str(" del")
				return opererr.New(
					tb.String(),
					"VPP holds at most one NAT44 static mapping for each external address, protocol, port, and VRF",
					fix.String(),
				)
			}
		}
	}
	return nil
}

func (s *natReconcileState) describeInterface(idx interface_types.InterfaceIndex) (label, vppName string, live bool) {
	iface, ok := s.liveIfaceByIndex[idx]
	if !ok {
		var tb textbuf.Buffer
		return tb.Str("sw_if_index ").Int(int64(idx)).String(), "", false
	}
	name := boundVPPText(iface.Name, maxVPPDisplayLen)
	if zeName, tagged := vppcomp.InterfaceTagName(iface.Tag); tagged {
		var tb textbuf.Buffer
		return tb.Quoted(boundVPPText(zeName, maxVPPDisplayLen)).Str(" (").Str(name).Byte(')').String(), name, true
	}
	var tb textbuf.Buffer
	return tb.Quoted(name).String(), name, true
}

func vppctlDelNATFeatureCmd(vppName string, flags nat_types.NatConfigFlags) string {
	var tb textbuf.Buffer
	in := flags&nat_types.NAT_IS_INSIDE != 0
	out := flags&nat_types.NAT_IS_OUTSIDE != 0
	switch {
	case in && out:
		return tb.Str("vppctl set interface nat44 in ").Str(vppName).Str(" out ").Str(vppName).Str(" del").String()
	case in:
		return tb.Str("vppctl set interface nat44 in ").Str(vppName).Str(" del").String()
	default:
		return tb.Str("vppctl set interface nat44 out ").Str(vppName).Str(" del").String()
	}
}

// resolveOutsideInterface finds the live VPP interface matching wantName,
// preferring Ze's ze:<name> interface tag and falling back to VPP's native name.
func resolveOutsideInterface(ifaces []vppInterface, wantName string) (vppInterface, bool) {
	for _, iface := range ifaces {
		if zeName, ok := vppcomp.InterfaceTagName(iface.Tag); ok && zeName == wantName {
			return iface, true
		}
	}
	for _, iface := range ifaces {
		if iface.Name == wantName {
			return iface, true
		}
	}
	return vppInterface{}, false
}

// isNATTag returns true if tag matches the NAT format ze/<table>/<chain>/<term>
// (4 segments), distinguishing from ACL tags ze/<table>/<chain> (3 segments).
// The policers of rate limits are named ze-fw/..., so none starts with ze/. A tag
// that starts with ze/fw/ is left alone: no config makes one, because the name
// of a configured table starts with ze_.
func isNATTag(tag string) bool {
	return strings.HasPrefix(tag, natTagPrefix) &&
		!strings.HasPrefix(tag, "ze/fw/") &&
		strings.Count(tag, "/") >= 3
}

func plannedDNATToMapping(d plannedDNAT, vrfID uint32) natStaticMapping {
	return natStaticMapping{
		IsAdd:             true,
		Flags:             nat_types.NAT_IS_OUT2IN_ONLY,
		Tag:               d.Tag,
		Protocol:          d.Protocol,
		LocalAddr:         addrToIP4(d.LocalAddr),
		LocalPort:         d.LocalPort,
		ExternalAddr:      addrToIP4(d.ExtAddr),
		ExternalPort:      d.ExtPort,
		ExternalSwIfIndex: noSwIfIndex,
		VrfID:             vrfID,
	}
}

func makeOutsideRecord(swIfIndex interface_types.InterfaceIndex) natStaticMapping {
	return makeOutsideRecordVRF(swIfIndex, 0)
}

func makeOutsideRecordVRF(swIfIndex interface_types.InterfaceIndex, vrfID uint32) natStaticMapping {
	return natStaticMapping{
		IsAdd:             true,
		Flags:             nat_types.NAT_IS_OUT2IN_ONLY,
		Tag:               natOutsideRecordTag,
		Protocol:          natRecordProtocol,
		LocalAddr:         natRecordLocalAddr,
		LocalPort:         natOutsideRecordPort,
		ExternalAddr:      ip_types.IP4Address{},
		ExternalPort:      natOutsideRecordPort,
		ExternalSwIfIndex: swIfIndex,
		VrfID:             vrfID,
	}
}

func makePoolRecord(first, last netip.Addr, port uint16) natStaticMapping {
	return makePoolRecordVRF(first, last, 0, port)
}

func makePoolRecordVRF(first, last netip.Addr, vrfID uint32, port uint16) natStaticMapping {
	return natStaticMapping{
		IsAdd:             true,
		Flags:             nat_types.NAT_IS_OUT2IN_ONLY,
		Tag:               natPoolRecordTag,
		Protocol:          natRecordProtocol,
		LocalAddr:         addrToIP4(last),
		LocalPort:         port,
		ExternalAddr:      addrToIP4(first),
		ExternalPort:      port,
		ExternalSwIfIndex: noSwIfIndex,
		VrfID:             vrfID,
	}
}

func exactDNATMatch(cur, want natStaticMapping) bool {
	return cur.Tag == want.Tag &&
		cur.Protocol == want.Protocol &&
		cur.LocalAddr == want.LocalAddr &&
		cur.LocalPort == want.LocalPort &&
		cur.ExternalAddr == want.ExternalAddr &&
		cur.ExternalPort == want.ExternalPort &&
		cur.ExternalSwIfIndex == noSwIfIndex &&
		cur.Flags == nat_types.NAT_IS_OUT2IN_ONLY &&
		cur.VrfID == want.VrfID
}

func sameDNATKey(a, b natStaticMapping) bool {
	return a.ExternalSwIfIndex == noSwIfIndex &&
		b.ExternalSwIfIndex == noSwIfIndex &&
		a.VrfID == b.VrfID &&
		a.ExternalAddr == b.ExternalAddr &&
		a.Protocol == b.Protocol &&
		a.ExternalPort == b.ExternalPort
}

func samePoolRecord(a, b natStaticMapping) bool {
	return a.Tag == b.Tag &&
		a.VrfID == b.VrfID &&
		a.Protocol == b.Protocol &&
		a.ExternalAddr == b.ExternalAddr &&
		a.ExternalPort == b.ExternalPort &&
		a.LocalAddr == b.LocalAddr &&
		a.LocalPort == b.LocalPort
}

func pickFreePoolRecordPort(used map[uint16]bool) (uint16, bool) {
	for port := uint32(natPoolRecordPortMin); port <= uint32(natPoolRecordPortMax); port++ {
		if !used[uint16(port)] {
			return uint16(port), true
		}
	}
	return 0, false
}

func addrToIP4(a netip.Addr) ip_types.IP4Address {
	if !a.IsValid() {
		return ip_types.IP4Address{}
	}
	if !a.Is4() {
		return ip_types.IP4Address{}
	}
	return ip_types.IP4Address(a.As4())
}

func ip4ToAddr(a ip_types.IP4Address) netip.Addr {
	return netip.AddrFrom4(a)
}

func ip4ToUint32(a netip.Addr) uint32 {
	b := a.As4()
	return binary.BigEndian.Uint32(b[:])
}

func uint32ToIP4(v uint32) netip.Addr {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return netip.AddrFrom4(b)
}

func inRange(addr, first, last netip.Addr) bool {
	if !addr.Is4() {
		return false
	}
	if !first.Is4() {
		return false
	}
	if !last.Is4() {
		return false
	}
	v := ip4ToUint32(addr)
	return v >= ip4ToUint32(first) && v <= ip4ToUint32(last)
}

func vppProtoName(proto uint8) string {
	switch proto {
	case 6:
		return "tcp"
	case 17:
		return "udp"
	default:
		var tb textbuf.Buffer
		return tb.Int(int64(proto)).String()
	}
}

// boundVPPText returns a printable, length-bounded version of text read from
// VPP so untrusted or corrupted foreign VPP names and tags stay bounded in
// error messages.
func boundVPPText(s string, maxLen int) string {
	s = trimCString(s)
	var tb textbuf.Buffer
	count := 0
	for i := range len(s) {
		if count >= maxLen {
			tb.Str("...")
			break
		}
		c := s[i]
		if c < 0x20 || c == 0x7f {
			tb.Byte('?')
		} else {
			tb.Byte(c)
		}
		count++
	}
	return tb.String()
}

func (s *natReconcileState) wantsPoolRecord(rec natStaticMapping) bool {
	for _, inst := range s.resolved {
		if inst.wantedPoolRec == nil {
			continue
		}
		if samePoolRecord(rec, *inst.wantedPoolRec) {
			return true
		}
	}
	return false
}

func (s *natReconcileState) wantsOutsideRecord(rec natStaticMapping) bool {
	for _, inst := range s.resolved {
		if inst.wantedOutsideRec == nil {
			continue
		}
		if rec.ExternalSwIfIndex != inst.wantedOutsideRec.ExternalSwIfIndex {
			continue
		}
		if rec.ExternalPort != inst.wantedOutsideRec.ExternalPort {
			continue
		}
		if rec.VrfID == inst.wantedOutsideRec.VrfID {
			return true
		}
	}
	return false
}

// remainingOrphanTags returns sorted tags of departed Ze-owned NAT44 static
// mappings still left in VPP after orphan cleanup failed. Foreign mappings and
// outside records intentionally retained for missing deleted interfaces (AC-24)
// are excluded.
func (s *natReconcileState) remainingOrphanTags() []string {
	// refuse-by-default: guards reconcileWithOps -- nil NAT state holds no orphan records
	if s == nil {
		return nil
	}
	// refuse-by-default: guards reconcileWithOps -- skipped or disabled NAT44 holds no Ze mappings
	if s.skip {
		return nil
	}
	if !s.cfg.enabled {
		return nil
	}
	var tags []string
	for idx, cur := range s.ownedDNATs {
		if s.deletedDNATIdx[idx] {
			continue
		}
		if s.keptDNATIdx[idx] {
			continue
		}
		if isNATTag(cur.Tag) {
			tags = append(tags, cur.Tag)
		}
	}
	for i := range s.ownedPoolRecords {
		if s.deletedPoolRecIdx[i] {
			continue
		}
		rec := s.ownedPoolRecords[i].record
		if s.wantsPoolRecord(rec) {
			continue
		}
		tags = append(tags, rec.Tag)
	}
	for i, rec := range s.ownedOutsideRecords {
		if s.deletedOutsideRecIdx[i] {
			continue
		}
		if s.wantsOutsideRecord(rec) {
			continue
		}
		if _, live := s.liveIfaceByIndex[rec.ExternalSwIfIndex]; !live && s.ifaceAddrs[rec.ExternalSwIfIndex] {
			continue
		}
		tags = append(tags, rec.Tag)
	}
	slices.Sort(tags)
	return tags
}
