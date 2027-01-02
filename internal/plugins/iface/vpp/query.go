// Design: docs/research/vpp-deployment-reference.md -- VPP interface query and MAC operations
// Overview: ifacevpp.go -- VPP Backend implementation
// Related: naming.go -- bidirectional name map fed by populateNameMap
// Related: monitor.go -- async interface event delivery
// Related: dad.go -- dadTracker state merged into fillAddresses
// Related: mac_capability.go -- MAC address parsing and refusal formatting

package ifacevpp

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ethernet_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"

	"github.com/ze-software/ze/internal/component/iface"
)

// dumpAllInterfaces issues SwInterfaceDump with no filter and collects every
// SwInterfaceDetails reply. The VPP SwIfIndex sentinel 0xFFFFFFFF means "dump
// everything"; passing 0 would dump only the first interface.
func (b *vppBackendImpl) dumpAllInterfaces() ([]interfaces.SwInterfaceDetails, error) {
	if err := b.ensureChannel(); err != nil {
		return nil, err
	}
	return b.dumpAllRaw()
}

// dumpAllRaw performs the SwInterfaceDump without going through
// ensureChannel. Used by populateNameMap inside ensureChannel's
// initialisation path to avoid sync.Once recursion.
func (b *vppBackendImpl) dumpAllRaw() ([]interfaces.SwInterfaceDetails, error) {
	req := &interfaces.SwInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}
	ctx := b.ch.SendMultiRequest(req)
	var out []interfaces.SwInterfaceDetails
	for {
		details := &interfaces.SwInterfaceDetails{}
		last, err := ctx.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: SwInterfaceDump: %w", err)
		}
		if last {
			break
		}
		out = append(out, *details)
	}
	return out, nil
}

// dumpByName issues SwInterfaceDump with a name filter. VPP matches by
// substring, so the caller must re-check the returned name for exact match.
func (b *vppBackendImpl) dumpByName(name string) ([]interfaces.SwInterfaceDetails, error) {
	if err := b.ensureChannel(); err != nil {
		return nil, err
	}
	req := &interfaces.SwInterfaceDump{
		SwIfIndex:       ^interface_types.InterfaceIndex(0),
		NameFilterValid: true,
		NameFilter:      name,
	}
	ctx := b.ch.SendMultiRequest(req)
	var out []interfaces.SwInterfaceDetails
	for {
		details := &interfaces.SwInterfaceDetails{}
		last, err := ctx.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: SwInterfaceDump(%q): %w", name, err)
		}
		if last {
			break
		}
		out = append(out, *details)
	}
	return out, nil
}

// ListInterfaces returns every interface currently known to VPP, converted
// to the iface.InterfaceInfo shape. When the VPP stats provider is
// available, each InterfaceInfo.Stats is populated from the stats segment
// so rate.go can compute RxPps/RxBps (dataplane-agnostic rate signal).
func (b *vppBackendImpl) ListInterfaces() ([]iface.InterfaceInfo, error) {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	details, err := b.dumpAllInterfaces()
	if err != nil {
		return nil, err
	}
	pipeParents, pipePeers, err := b.pipeMapsForDetails(details)
	if err != nil {
		return nil, fmt.Errorf("ifacevpp: list interfaces: %w", err)
	}
	// A failed stats read leaves every Stats nil ("not read"); the interface
	// list itself is still the answer.
	statsMap, _ := readVPPIfaceStats() //nolint:errcheck // a nil map attaches no Stats, which is "not read"
	parents := make(map[interface_types.InterfaceIndex]ethernet_types.MacAddress, len(details))
	for i := range details {
		if !inheritsParentMAC(&details[i]) {
			parents[details[i].SwIfIndex] = details[i].L2Address
		}
	}
	out := make([]iface.InterfaceInfo, 0, len(details))
	for i := range details {
		if pipeParents[details[i].SwIfIndex] {
			continue
		}
		if isDormantXCPeerTag(details[i].Tag) {
			continue
		}
		if isPipeBVIPipeTag(details[i].Tag) {
			continue
		}
		info := detailsToInfo(&details[i])
		if b.isBridgeBVI(details[i].SwIfIndex) {
			info.Type = iface.TypeBridge
		} else if bviMeta, isPipeBVI := b.pipeBVIByLoopIndex(details[i].SwIfIndex); isPipeBVI {
			rawPeer := pipePeers[bviMeta.pipeEnd]
			if meta, isXCVLAN := b.xcVLANInfo(bviMeta.pipeEnd); isXCVLAN {
				info.Type = iface.TypeVLAN
				info.ParentIndex = int(meta.parentBase)
				info.VlanID = int(meta.vlanID)
				info.PeerIndex = int(b.reportedPipePeer(meta.partnerEnd))
			} else {
				info.Type = iface.TypeVeth
				info.PeerIndex = int(b.reportedPipePeer(rawPeer))
				info.ParentIndex = 0
				info.VlanID = 0
			}
		} else if peerIdx, ok := pipePeers[details[i].SwIfIndex]; ok {
			if meta, isXCVLAN := b.xcVLANInfo(details[i].SwIfIndex); isXCVLAN {
				info.Type = iface.TypeVLAN
				info.ParentIndex = int(meta.parentBase)
				info.VlanID = int(meta.vlanID)
				info.PeerIndex = int(b.reportedPipePeer(meta.partnerEnd))
			} else {
				info.Type = iface.TypeVeth
				info.PeerIndex = int(b.reportedPipePeer(peerIdx))
				info.ParentIndex = 0
				info.VlanID = 0
			}
		}
		zeName, ok := b.names.lookupName(uint32(details[i].SwIfIndex))
		if ok {
			if zeName != "" {
				info.Name = zeName
			}
		} else {
			b.learnLateNative(&details[i], info.Name)
		}
		if parent, ok := parents[interface_types.InterfaceIndex(details[i].SupSwIfIndex)]; ok && inheritsParentMAC(&details[i]) {
			info.MAC = net.HardwareAddr(parent[:]).String()
		} else if err := b.fillParentMAC(&info, &details[i]); err != nil {
			return nil, fmt.Errorf("ifacevpp: list interfaces: %w", err)
		}
		if err := b.fillAddresses(&info, details[i].SwIfIndex); err != nil {
			return nil, fmt.Errorf("ifacevpp: list interfaces: %w", err)
		}
		attachVPPIfaceStats(&info, statsMap)
		out = append(out, info)
	}
	b.fillBondInfos(out)
	if err := b.fillBridgeInfos(out); err != nil {
		return nil, fmt.Errorf("ifacevpp: list interfaces: %w", err)
	}
	return out, nil
}

// learnLateNative records a native VPP interface that appeared after startup
// (for example a hotplugged port or a newly created AF_PACKET host interface).
// It skips local0 (index 0), nameless entries, and Ze-tagged devices so it
// never mis-learns or overwrites Ze-owned interfaces.
func (b *vppBackendImpl) learnLateNative(d *interfaces.SwInterfaceDetails, nativeName string) {
	if d.SwIfIndex == 0 {
		return
	}
	if nativeName == "" {
		return
	}
	if isDormantXCPeerTag(d.Tag) {
		return
	}
	if isPipeBVIPipeTag(d.Tag) {
		return
	}
	if _, ours := madeName(d.Tag); ours {
		return
	}
	b.names.learnNativeName(uint32(d.SwIfIndex), nativeName)
}

// errVPPStatsUnavailable is the read of a stats segment Ze is not connected
// to: no counters were read, which is not an interface without counters.
var errVPPStatsUnavailable = errors.New("ifacevpp: the VPP stats segment is not connected")

// readVPPIfaceStats reads per-interface counters from the VPP stats segment
// and returns them keyed by interface name. A stats segment Ze is not
// connected to answers errVPPStatsUnavailable, and a failed read its error:
// neither is an interface without counters.
func readVPPIfaceStats() (map[string]*iface.InterfaceStats, error) {
	sp := getActiveStatsProvider()
	if sp == nil {
		return nil, errVPPStatsUnavailable
	}
	var raw api.InterfaceStats
	if err := sp.GetInterfaceStats(&raw); err != nil {
		return nil, fmt.Errorf("ifacevpp: read the stats segment: %w", err)
	}
	out := make(map[string]*iface.InterfaceStats, len(raw.Interfaces))
	for i := range raw.Interfaces {
		name := raw.Interfaces[i].InterfaceName
		if name == "" {
			continue
		}
		out[name] = &iface.InterfaceStats{
			RxBytes:   raw.Interfaces[i].Rx.Bytes,
			RxPackets: raw.Interfaces[i].Rx.Packets,
			TxBytes:   raw.Interfaces[i].Tx.Bytes,
			TxPackets: raw.Interfaces[i].Tx.Packets,
			RxErrors:  raw.Interfaces[i].RxErrors,
			TxErrors:  raw.Interfaces[i].TxErrors,
			RxDropped: raw.Interfaces[i].Drops,
		}
	}
	return out, nil
}

// attachVPPIfaceStats sets info.Stats from statsMap. Stats are keyed by VPP's
// native interface name (OsName), with fallback to Name for callers without
// OsName. A stats read that failed leaves Stats nil, which InterfaceInfo.Stats
// documents as "not read", and the failure is answered by GetStats.
func attachVPPIfaceStats(info *iface.InterfaceInfo, statsMap map[string]*iface.InterfaceStats) {
	if s, ok := statsMap[info.OsName]; ok {
		info.Stats = s
		return
	}
	if s, ok := statsMap[info.Name]; ok {
		info.Stats = s
	}
}

// GetInterface returns the single interface matching name, with the
// addresses VPP holds on it. A failed address dump fails the read: the
// answer never reports an interface as holding no address when its
// addresses were not read.
func (b *vppBackendImpl) GetInterface(name string) (*iface.InterfaceInfo, error) {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	details, err := b.detailsByNameLocked(name)
	if err != nil {
		return nil, err
	}
	info := detailsToInfo(details)
	if err := b.fillPipePeerInfo(&info, details); err != nil {
		return nil, fmt.Errorf("get %q: %w", name, err)
	}
	if b.isBridgeBVI(details.SwIfIndex) {
		info.Type = iface.TypeBridge
	}
	if err := b.fillParentMAC(&info, details); err != nil {
		return nil, fmt.Errorf("ifacevpp: get %q: %w", name, err)
	}
	if err := b.fillAddresses(&info, details.SwIfIndex); err != nil {
		return nil, fmt.Errorf("ifacevpp: get %q: %w", name, err)
	}
	statsMap, _ := readVPPIfaceStats() //nolint:errcheck // a nil map attaches no Stats, which is "not read"
	attachVPPIfaceStats(&info, statsMap)
	if info.Type == iface.TypeBond {
		single := []iface.InterfaceInfo{info}
		b.fillBondInfos(single)
		info = single[0]
	} else {
		b.fillBondMaster(&info)
	}
	if info.Type != iface.TypeBridge {
		if err := b.fillBridgeMaster(&info); err != nil {
			return nil, fmt.Errorf("ifacevpp: get %q: %w", name, err)
		}
	}
	return &info, nil
}

// GetLink returns the link facts of the single interface matching name and
// issues no address dump, so a failed address dump cannot fail it:
// Addresses is nil and AddressesRead false, as Backend.GetLink specifies.
func (b *vppBackendImpl) GetLink(name string) (*iface.InterfaceInfo, error) {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	details, err := b.detailsByNameLocked(name)
	if err != nil {
		return nil, err
	}
	info := detailsToInfo(details)
	if err := b.fillPipePeerInfo(&info, details); err != nil {
		return nil, fmt.Errorf("get link %q: %w", name, err)
	}
	if b.isBridgeBVI(details.SwIfIndex) {
		info.Type = iface.TypeBridge
	}
	if err := b.fillParentMAC(&info, details); err != nil {
		return nil, fmt.Errorf("ifacevpp: get link %q: %w", name, err)
	}
	statsMap, _ := readVPPIfaceStats() //nolint:errcheck // a nil map attaches no Stats, which is "not read"
	attachVPPIfaceStats(&info, statsMap)
	if info.Type == iface.TypeBond {
		single := []iface.InterfaceInfo{info}
		b.fillBondInfos(single)
		info = single[0]
	} else {
		b.fillBondMaster(&info)
	}
	if info.Type != iface.TypeBridge {
		if err := b.fillBridgeMaster(&info); err != nil {
			return nil, fmt.Errorf("ifacevpp: get link %q: %w", name, err)
		}
	}
	return &info, nil
}

// inheritsParentMAC reports whether d is a sub-interface whose MAC VPP left
// out. VPP's send_sw_interface_details (src/vnet/interface_api.c) types a
// sub-interface IF_API_TYPE_SUB and fills l2_address only for a physical
// Ethernet interface, leaving it zero on a sub-interface, which sends with
// its parent's MAC.
func inheritsParentMAC(d *interfaces.SwInterfaceDetails) bool {
	if isPipeEndDetails(d) {
		return false
	}
	return d.Type == interface_types.IF_API_TYPE_SUB && d.L2Address == ethernet_types.MacAddress{}
}

// fillParentMAC sets a sub-interface's MAC to its parent's, read from VPP.
// A parent that cannot be read fails the read: a zero MAC would read as an
// interface that has none.
func (b *vppBackendImpl) fillParentMAC(info *iface.InterfaceInfo, d *interfaces.SwInterfaceDetails) error {
	if !inheritsParentMAC(d) {
		return nil
	}
	parent, err := b.dumpByIndex(interface_types.InterfaceIndex(d.SupSwIfIndex))
	if err != nil {
		return fmt.Errorf("read the parent of sub-interface %q for its MAC: %w", info.Name, err)
	}
	info.MAC = net.HardwareAddr(parent.L2Address[:]).String()
	return nil
}

// detailsByNameLocked returns the SwInterfaceDetails of the interface named
// name. Registered names are verified through resolveVerifiedLocked: a missed
// external delete evicts the stale entry and returns wrapped
// iface.ErrInterfaceNotFound, a reused sw_if_index returns wrapped
// iface.ErrStaleInterfaceIndex, and transport errors propagate intact.
// Unregistered names use VPP's substring filter, followed by an exact name
// check; an absent unregistered name wraps iface.ErrInterfaceNotFound.
// The caller MUST hold opMu.
func (b *vppBackendImpl) detailsByNameLocked(name string) (*interfaces.SwInterfaceDetails, error) {
	if err := b.ensureChannel(); err != nil {
		return nil, err
	}
	if _, ok := b.names.lookupIndex(name); ok {
		_, details, err := b.resolveVerifiedLocked(name)
		if err != nil {
			return nil, err
		}
		b.names.learnNativeName(uint32(details.SwIfIndex), trimCString(details.InterfaceName))
		return details, nil
	}
	details, err := b.dumpByName(name)
	if err != nil {
		return nil, err
	}
	for i := range details {
		if isDormantXCPeerTag(details[i].Tag) {
			continue
		}
		if trimCString(details[i].InterfaceName) == name {
			b.names.learnNativeName(uint32(details[i].SwIfIndex), name)
			return &details[i], nil
		}
	}
	return nil, fmt.Errorf("ifacevpp: interface %q: %w", name, iface.ErrInterfaceNotFound)
}

// fillAddresses reads the addresses VPP holds on the interface at index into
// info and marks them read. SwInterfaceDetails carries no address, so each
// family is one IPAddressDump. When VPP IPv6 DAD monitoring is active, each
// IPv6 address's Tentative and DADFailed flags are populated from dadTracker
// and DADReported is set to true; otherwise DADReported stays false so callers
// never treat an unverified address as unique.
func (b *vppBackendImpl) fillAddresses(info *iface.InterfaceInfo, index interface_types.InterfaceIndex) error {
	dadActive := b.dad.active()
	for _, isIPv6 := range [2]bool{false, true} {
		ctx := b.ch.SendMultiRequest(&ip.IPAddressDump{SwIfIndex: index, IsIPv6: isIPv6})
		// Bounded by VPP: the dump ends with its last-reply marker.
		for {
			details := &ip.IPAddressDetails{}
			last, err := ctx.ReceiveReply(details)
			if err != nil {
				return fmt.Errorf("IPAddressDump(sw_if_index %d, ipv6 %t): %w", index, isIPv6, err)
			}
			if last {
				break
			}
			addr, err := addrInfoOf(details.Prefix)
			if err != nil {
				return fmt.Errorf("IPAddressDump(sw_if_index %d): %w", index, err)
			}
			if dadActive && details.Prefix.Address.Af == ip_types.ADDRESS_IP6 {
				ip6 := netip.AddrFrom16(details.Prefix.Address.Un.GetIP6())
				st := b.dad.state(index, ip6)
				addr.Tentative = st == dadStateTentative
				addr.DADFailed = st == dadStateDuplicate
			}
			info.Addresses = append(info.Addresses, addr)
		}
	}
	info.AddressesRead = true
	info.DADReported = dadActive
	return nil
}

// addrInfoOf converts one prefix of VPP's address dump. The address family
// byte comes from VPP, an open set: an unknown one is an error, never an
// address of a guessed family.
func addrInfoOf(p ip_types.AddressWithPrefix) (iface.AddrInfo, error) {
	var addr netip.Addr
	var family string
	switch p.Address.Af {
	case ip_types.ADDRESS_IP4:
		addr = netip.AddrFrom4(p.Address.Un.GetIP4())
		family = familyIPv4
	case ip_types.ADDRESS_IP6:
		addr = netip.AddrFrom16(p.Address.Un.GetIP6())
		family = familyIPv6
	default: // VPP's address family set is open; an unknown one reads no address
		return iface.AddrInfo{}, fmt.Errorf("address of unknown family %d", p.Address.Af)
	}
	return iface.AddrInfo{Address: addr.String(), PrefixLength: int(p.Len), Family: family}, nil
}

// GetMACAddress returns the L2 address of the named interface. Ethernet and
// loopback interfaces report their L2 MAC address, while L3-only interfaces
// without an L2 address report "00:00:00:00:00:00" rather than an error.
func (b *vppBackendImpl) GetMACAddress(name string) (string, error) {
	info, err := b.GetLink(name)
	if err != nil {
		return "", err
	}
	return info.MAC, nil
}

// LinkSpeedDuplex returns (0, ""): VPP owns its interfaces in userspace, so
// they have no /sys/class/net entry to read speed/duplex from.
func (b *vppBackendImpl) LinkSpeedDuplex(_ string) (int, string) { return 0, "" }

// SetMACAddress changes the L2 address of the named interface. The MAC is
// parsed from the Ethernet-standard colon form ("aa:bb:cc:dd:ee:ff"). In VPP
// v26.06, sw_interface_set_mac_address returns a non-zero retval for an unknown
// sw_if_index or an interface/driver that does not support MAC changes, and
// copies the 6-byte address verbatim on loopbacks without checking unicast or
// locally-administered bits. VPP API refusals return a structured *opererr.Error
// wrapping the api.VPPApiError, while transport errors propagate intact.
func (b *vppBackendImpl) SetMACAddress(ifaceName, mac string) error {
	hw, err := parseEUI48MAC(ifaceName, mac, "")
	if err != nil {
		return err
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	idx, details, err := b.resolveVerifiedLocked(ifaceName)
	if err != nil {
		return err
	}
	devClass := trimCString(details.InterfaceDevType)
	req := &interfaces.SwInterfaceSetMacAddress{SwIfIndex: idx}
	copy(req.MacAddress[:], hw)
	reply := &interfaces.SwInterfaceSetMacAddressReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		if refusal, ok := errors.AsType[api.VPPApiError](err); ok {
			return macChangeRefusal(ifaceName, devClass, mac, refusal)
		}
		return fmt.Errorf("ifacevpp: SwInterfaceSetMacAddress: %w", err)
	}
	if reply.Retval != 0 {
		return macChangeRefusal(ifaceName, devClass, mac, api.VPPApiError(reply.Retval))
	}
	return nil
}

// populateNameMap seeds the bidirectional name map from a full VPP interface
// dump. Called once during backend construction so SwIfIndex lookup succeeds
// for interfaces VPP already knows about (DPDK ports, local0, etc.). One that
// Ze made before this backend started gets the name in its tag (kept.go).
// Idempotent: it overwrites existing entries.
//
// MUST be called with a live channel already acquired (ensureChannel has
// set chReady). Uses dumpAllRaw rather than dumpAllInterfaces because it is
// invoked from inside ensureChannel's populate.Do block, and dumpAllInterfaces
// would recurse back into ensureChannel.
func (b *vppBackendImpl) populateNameMap() error {
	details, err := b.dumpAllRaw()
	if err != nil {
		return err
	}
	pipeParents, _, err := b.pipeMapsForDetails(details)
	if err != nil {
		return err
	}
	kept := make(map[string]*interfaces.SwInterfaceDetails)
	for i := range details {
		if pipeParents[details[i].SwIfIndex] {
			continue
		}
		if isDormantXCPeerTag(details[i].Tag) {
			continue
		}
		if isPipeBVIPipeTag(details[i].Tag) {
			continue
		}
		vppName := trimCString(details[i].InterfaceName)
		if vppName == "" {
			continue
		}
		name := vppName
		if made, ours := madeName(details[i].Tag); ours {
			name = made
			kept[name] = &details[i]
		}
		b.names.Add(name, uint32(details[i].SwIfIndex), vppName)
	}
	errs := make([]error, 0, len(kept))
	if err := b.reconstructBridgeDomains(details); err != nil {
		errs = append(errs, err)
	}
	b.reconstructXCVLANs(details)
	for name, found := range kept {
		errs = append(errs, b.adoptKept(name, found))
	}
	errs = append(errs, b.adoptWireguardRoutes())
	b.hostSides.setUnread() // readPairsOnce reads the LCP pairs before their first use.
	return errors.Join(errs...)
}

// interfaceUpFlags carries the two SwInterfaceDetails.Flags bits required for
// an interface to be operationally up on VPP. It is the single production test
// for "up" in this backend.
const interfaceUpFlags = interface_types.IF_STATUS_API_FLAG_ADMIN_UP | interface_types.IF_STATUS_API_FLAG_LINK_UP

// detailsIsUp reports whether d has both ADMIN_UP and link-up flags set in VPP.
func detailsIsUp(d *interfaces.SwInterfaceDetails) bool {
	return d.Flags&interfaceUpFlags == interfaceUpFlags
}

// detailsToInfo converts a VPP SwInterfaceDetails to the iface.InterfaceInfo
// shape. AdminState is derived from ADMIN_UP, and State is LinkStateUp only
// when both ADMIN_UP and link-up are set (detailsIsUp).
func detailsToInfo(d *interfaces.SwInterfaceDetails) iface.InterfaceInfo {
	state := iface.LinkStateDown
	if detailsIsUp(d) {
		state = iface.LinkStateUp
	}
	adminState := iface.AdminStateDown
	if d.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP != 0 {
		adminState = iface.AdminStateUp
	}
	mtu := 0
	if len(d.Mtu) > 0 {
		mtu = int(d.Mtu[0])
	}
	name := trimCString(d.InterfaceName)
	parentIndex := int(d.SupSwIfIndex)
	vlanID := int(d.SubOuterVlanID)
	if isPipeEndDetails(d) {
		parentIndex = 0
		vlanID = 0
	}
	return iface.InterfaceInfo{
		Name: name,
		// OsName is what the shared resolver reads back as the kernel device a
		// logical name resolved to (resolve.go bindingFromInfo). Leaving it
		// empty made every Resolve on this backend answer with an empty device,
		// so the by-name dispatch ops fell back to the logical name and an
		// os-name or mac/match selector steered nothing at all on VPP. The
		// kernel backend has always set it (show_linux.go).
		OsName:      name,
		Index:       int(d.SwIfIndex),
		Type:        vppInterfaceType(d),
		State:       state,
		AdminState:  adminState,
		MTU:         mtu,
		MAC:         net.HardwareAddr(d.L2Address[:]).String(),
		ParentIndex: parentIndex,
		VlanID:      vlanID,
	}
}

const (
	vppDevTypeGRE       = "gre"
	vppDevTypeIPIP      = "ipip"
	vppDevTypeVxlan     = "vxlan"
	vppDevTypeWireguard = "wireguard"
)

// The names VPP reports in InterfaceDevType: the .name of each kind's
// VNET_DEVICE_CLASS (gre.c, ipip.c, vxlan.c, wireguard_if.c, and interface.c
// for the loopback).
const (
	vppDevClassGRE       = "GRE tunnel device"
	vppDevClassIPIP      = "IPIP tunnel device"
	vppDevClassVxlan     = "VXLAN"
	vppDevClassWireguard = "Wireguard Tunnel"
	vppDevClassLoopback  = "Loopback"
)

// vppInterfaceType maps VPP's SwInterfaceDetails.InterfaceDevType string onto
// the canonical link-type vocabulary iface.CanonicalInterfaceType recognizes
// ("gre", "ipip", "vxlan", "wireguard", "bond", "dummy"). Other device types
// keep d.Type.String(). A sub-interface carries its parent's device type, so it
// is answered "vlan" before that is read. The iface component deletes a removed
// interface only when this word is one Ze creates.
func vppInterfaceType(d *interfaces.SwInterfaceDetails) string {
	if isPipeEndDetails(d) {
		return iface.TypeVeth
	}
	if d.Type == interface_types.IF_API_TYPE_SUB {
		return "vlan"
	}
	switch trimCString(d.InterfaceDevType) {
	case vppDevClassGRE:
		return vppDevTypeGRE
	case vppDevClassIPIP:
		return vppDevTypeIPIP
	case vppDevClassVxlan:
		return vppDevTypeVxlan
	case vppDevClassWireguard:
		return vppDevTypeWireguard
	case vppDevClassLoopback:
		// Ze makes a dummy as a VPP loopback (CreateDummy).
		return iface.TypeDummy
	case iface.TypeBond:
		return iface.TypeBond
	default:
		if strings.HasPrefix(trimCString(d.InterfaceName), "BondEthernet") {
			return iface.TypeBond
		}
		return d.Type.String()
	}
}

// trimCString strips embedded NUL padding VPP emits in fixed-length string
// fields.
func trimCString(s string) string {
	if before, _, ok := strings.Cut(s, "\x00"); ok {
		return before
	}
	return s
}
