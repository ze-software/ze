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

// natReconcileState holds the live VPP NAT44 state discovered in step 1 of an
// apply, together with mutable tracking updated by writeNAT for step 7 removal.
type natReconcileState struct {
	plan   natPlan
	cfg    nat44Config
	ifaces []vppInterface

	// skip is true when NAT44 is absent or disabled and no NAT is wanted.
	skip bool

	// pendingOutsideIface is non-empty when plan.Active is true but
	// plan.OutsideInterface does not exist in VPP yet. No NAT state is written
	// for it while pending.
	pendingOutsideIface string

	// outside is the resolved live VPP outside interface when plan.Active && !pending.
	outside      vppInterface
	outsideAddrs []netip.Addr

	// liveIfaceByIndex indexes all live VPP interfaces by SwIfIndex.
	liveIfaceByIndex map[interface_types.InterfaceIndex]vppInterface

	// Discovered live VPP NAT44 state.
	poolAddrs           map[netip.Addr]bool
	ifaceAddrs          map[interface_types.InterfaceIndex]bool
	ifaceFeatures       []natIfaceFeature
	outputIfaces        map[interface_types.InterfaceIndex]bool
	ownedOutsideRecords []natStaticMapping
	ownedIfaces         map[interface_types.InterfaceIndex]bool
	ownedPoolRecords    []natPoolRange
	ownedDNATs          []natStaticMapping
	foreignMappings     []natStaticMapping
	ownedIfaceIPv4s     map[interface_types.InterfaceIndex][]netip.Addr
	proto255UsedPorts   map[netip.Addr]map[uint16]bool

	// Updated during writeNAT so removeDepartedNAT knows what to keep.
	wantedOutsideRec *natStaticMapping
	wantedPoolRec    *natStaticMapping
	deletedDNATIdx   map[int]bool
	keptDNATIdx      map[int]bool
	deletedIfaceAddr map[interface_types.InterfaceIndex]bool
	removedPoolAddrs map[netip.Addr]bool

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
	if plan.Active && state.pendingOutsideIface == "" {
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
		plan:              plan,
		cfg:               cfg,
		ifaces:            ifaces,
		liveIfaceByIndex:  byIdx,
		poolAddrs:         make(map[netip.Addr]bool),
		ifaceAddrs:        make(map[interface_types.InterfaceIndex]bool),
		outputIfaces:      make(map[interface_types.InterfaceIndex]bool),
		ownedIfaces:       make(map[interface_types.InterfaceIndex]bool),
		ownedIfaceIPv4s:   make(map[interface_types.InterfaceIndex][]netip.Addr),
		proto255UsedPorts: make(map[netip.Addr]map[uint16]bool),
		deletedDNATIdx:    make(map[int]bool),
		keptDNATIdx:       make(map[int]bool),
		deletedIfaceAddr:  make(map[interface_types.InterfaceIndex]bool),
		removedPoolAddrs:  make(map[netip.Addr]bool),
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
	for _, addr := range pool {
		s.poolAddrs[addr] = true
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
	return nil
}

func (s *natReconcileState) classifyMappings(mappings []natStaticMapping) {
	for _, m := range mappings {
		if m.Protocol == natRecordProtocol && m.ExternalSwIfIndex == noSwIfIndex {
			ext := ip4ToAddr(m.ExternalAddr)
			if s.proto255UsedPorts[ext] == nil {
				s.proto255UsedPorts[ext] = make(map[uint16]bool)
			}
			s.proto255UsedPorts[ext][m.ExternalPort] = true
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

func (s *natReconcileState) resolveOutsideAndAddrs(ops vppOps) error {
	iface, found := resolveOutsideInterface(s.ifaces, s.plan.OutsideInterface)
	if !found {
		s.pendingOutsideIface = s.plan.OutsideInterface
		return nil
	}
	s.outside = iface

	addrs, cached := s.ownedIfaceIPv4s[iface.Index]
	if !cached {
		var err error
		addrs, err = ops.interfaceIPv4Addrs(iface.Index)
		if err != nil {
			return fmt.Errorf("read IPv4 addresses for outside interface %q: %w", s.plan.OutsideInterface, err)
		}
	}
	s.outsideAddrs = addrs

	if s.plan.SourceKind == natSourceMasquerade && len(addrs) > 1 {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(s.plan.OutsideTermLocation).Str(": masquerade interface ").Quoted(s.plan.OutsideInterface).
				Str(" has ").Int(int64(len(addrs))).Str(" live IPv4 addresses in VPP").String(),
			"Linux chooses the masquerade address by next hop, while VPP takes only the first address of the interface",
			"replace masquerade with snat to the wanted address, or remove the extra IPv4 addresses from "+s.plan.OutsideInterface,
		)
	}
	return nil
}

func (s *natReconcileState) refuseForeignNATState() error {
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

func (s *natReconcileState) refuseForeignPoolAddrs() error {
	addrs := make([]netip.Addr, 0, len(s.poolAddrs))
	for addr := range s.poolAddrs {
		addrs = append(addrs, addr)
	}
	slices.SortFunc(addrs, netip.Addr.Compare)
	for _, addr := range addrs {
		if s.poolAddrOwned(addr) {
			continue
		}
		var tb, fix textbuf.Buffer
		return opererr.New(
			tb.Str("VPP NAT44 pool holds foreign address ").Str(addr.String()).String(),
			natForeignPoolWhy,
			fix.Str("vppctl nat44 add address ").Str(addr.String()).Str(" del").String(),
		)
	}
	return nil
}

func (s *natReconcileState) poolAddrOwned(addr netip.Addr) bool {
	if s.poolAddrInRecords(addr) {
		return true
	}
	for _, addrs := range s.ownedIfaceIPv4s {
		if slices.Contains(addrs, addr) {
			return true
		}
	}
	return false
}

func (s *natReconcileState) poolAddrInRecords(addr netip.Addr) bool {
	for i := range s.ownedPoolRecords {
		if inRange(addr, s.ownedPoolRecords[i].first, s.ownedPoolRecords[i].last) {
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
	for i := range s.plan.DNATs {
		want := &s.plan.DNATs[i]
		wantExt := addrToIP4(want.ExtAddr)
		for _, fm := range s.foreignMappings {
			if fm.ExternalSwIfIndex != noSwIfIndex {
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
			if tag := boundVPPText(fm.Tag, maxVPPDisplayLen); tag != "" {
				tb.Str(" (tag ").Quoted(tag).Byte(')')
			}
			fix.Str("vppctl nat44 add static mapping ").Str(proto).
				Str(" local ").Str(ip4ToAddr(fm.LocalAddr).String()).Byte(' ').Int(int64(fm.LocalPort)).
				Str(" external ").Str(want.ExtAddr.String()).Byte(' ').Int(int64(want.ExtPort)).
				Str(" del")
			return opererr.New(
				tb.String(),
				"VPP holds at most one NAT44 static mapping for each external address, protocol, and port",
				fix.String(),
			)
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

func plannedDNATToMapping(d plannedDNAT) natStaticMapping {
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
		VrfID:             0,
	}
}

func makeOutsideRecord(swIfIndex interface_types.InterfaceIndex) natStaticMapping {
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
		VrfID:             0,
	}
}

func makePoolRecord(first, last netip.Addr, port uint16) natStaticMapping {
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
		VrfID:             0,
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
		cur.VrfID == 0
}

func sameDNATKey(a, b natStaticMapping) bool {
	return a.ExternalSwIfIndex == noSwIfIndex &&
		b.ExternalSwIfIndex == noSwIfIndex &&
		a.ExternalAddr == b.ExternalAddr &&
		a.Protocol == b.Protocol &&
		a.ExternalPort == b.ExternalPort
}

func samePoolRecord(a, b natStaticMapping) bool {
	return a.Tag == b.Tag &&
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
