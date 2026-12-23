// Design: docs/features/interfaces.md -- Interface listing via netlink
// Overview: ifacenetlink.go -- package hub

//go:build linux

package ifacenetlink

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
)

// linkListRetries is how many times listLinks re-issues an interrupted dump.
// Three is enough for a table that is merely churning; a table changing faster
// than that for three consecutive dumps is a real condition worth reporting.
const linkListRetries = 3

// listLinks dumps the link table, retrying while the kernel reports the dump was
// interrupted.
//
// NLM_F_DUMP_INTR (netlink.ErrDumpInterrupted, "results may be incomplete or
// inconsistent") is not a failure: it means the link table CHANGED while the
// kernel was walking it, so the snapshot may be torn. The correct response is to
// dump again -- the vendored netlink library even keeps EINTR compatibility for it
// (vendor/github.com/vishvananda/netlink/nl/nl_linux.go:48-66).
//
// Treating it as fatal was operator-visible: the caller in
// internal/component/iface/config_apply.go:875 turns it into a config-apply
// error, which aborts the interface plugin at its Config stage and takes the
// whole daemon down. Ze's own target workloads churn the link table constantly
// (PPPoE/L2TP session interfaces, tunnels), so a boot or reload could fail purely
// because a session came up at the wrong microsecond. Observed in the QEMU reload
// suite, where concurrent tests create and delete devices in one netns.
func listLinks() ([]netlink.Link, error) {
	var links []netlink.Link
	var err error
	for attempt := 0; attempt <= linkListRetries; attempt++ {
		links, err = netlink.LinkList()
		if !errors.Is(err, netlink.ErrDumpInterrupted) {
			return links, err
		}
	}
	return nil, fmt.Errorf("link table still changing after %d dumps: %w", linkListRetries+1, err)
}

func (b *netlinkBackend) ListInterfaces() ([]iface.InterfaceInfo, error) {
	links, err := b.counters.snapshot("")
	if err != nil {
		return nil, fmt.Errorf("iface: list interfaces: %w", err)
	}
	indexToName := make(map[int]string, len(links))
	for _, link := range links {
		attrs := link.link.Attrs()
		indexToName[attrs.Index] = attrs.Name
	}
	result := make([]iface.InterfaceInfo, 0, len(links))
	bondByIndex := make(map[int]*iface.BondInfo)
	for _, link := range links {
		info := linkToInfo(link.link)
		info.CounterGeneration = link.generation
		info.BridgeSTP = link.bridgeSTP
		if link.bond != nil && link.bond.info != nil {
			bi := *link.bond.info
			if link.bond.primaryIndex > 0 {
				if name, ok := indexToName[int(link.bond.primaryIndex)]; ok {
					bi.Primary = name
				}
			}
			info.Bond = &bi
		}
		if link.bondMember != nil && info.PermanentMAC == "" && link.bondMember.info.PermanentMAC != "" {
			info.PermanentMAC = link.bondMember.info.PermanentMAC
		}
		addrs, err := addrList(link.link)
		if err != nil {
			return nil, fmt.Errorf("iface: list interfaces: %w", err)
		}
		info.Addresses = addrs
		info.AddressesRead = true
		info.DADReported = true // addrList surfaces IFA_F_TENTATIVE and IFA_F_DADFAILED
		result = append(result, info)
	}
	for i := range result {
		if result[i].Bond != nil {
			bondByIndex[result[i].Index] = result[i].Bond
		}
	}
	for _, link := range links {
		if link.bondMember == nil {
			continue
		}
		attrs := link.link.Attrs()
		bondInfo, ok := bondByIndex[attrs.MasterIndex]
		if !ok {
			continue
		}
		member := link.bondMember.info
		member.Name = attrs.Name
		bondInfo.Members = append(bondInfo.Members, member)
	}
	return result, nil
}

func (b *netlinkBackend) GetInterface(name string) (*iface.InterfaceInfo, error) {
	link, info, err := b.readLink(name)
	if err != nil {
		return nil, err
	}
	addrs, err := addrList(link)
	if err != nil {
		return nil, fmt.Errorf("iface: get %q: %w", name, err)
	}
	info.Addresses = addrs
	info.AddressesRead = true
	info.DADReported = true // addrList surfaces IFA_F_TENTATIVE and IFA_F_DADFAILED
	return &info, nil
}

// GetLink answers the link read GetInterface makes and issues no address
// dump, so a failed address dump cannot fail it.
func (b *netlinkBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	_, info, err := b.readLink(name)
	if err != nil {
		return nil, err
	}
	return &info, nil
}

// readLink reads one link and converts it, addresses left unread.
func (b *netlinkBackend) readLink(name string) (netlink.Link, iface.InterfaceInfo, error) {
	if err := iface.ValidateIfaceName(name); err != nil {
		return nil, iface.InterfaceInfo{}, err
	}
	links, err := b.counters.snapshot(name)
	if errors.Is(err, unix.ENODEV) {
		// The kernel answered the named RTM_GETLINK with ENODEV: no such
		// device, the one answer that is absence. Every other error is a
		// read that did not answer.
		return nil, iface.InterfaceInfo{}, fmt.Errorf("iface: get %q: %w (%w)", name, iface.ErrInterfaceNotFound, err)
	}
	if err != nil {
		return nil, iface.InterfaceInfo{}, fmt.Errorf("iface: get %q: %w", name, err)
	}
	if len(links) != 1 {
		return nil, iface.InterfaceInfo{}, fmt.Errorf("iface: get %q: expected one link, got %d", name, len(links))
	}
	info := linkToInfo(links[0].link)
	info.CounterGeneration = links[0].generation
	info.BridgeSTP = links[0].bridgeSTP
	if links[0].bondMember != nil && info.PermanentMAC == "" && links[0].bondMember.info.PermanentMAC != "" {
		info.PermanentMAC = links[0].bondMember.info.PermanentMAC
	}
	if links[0].bond != nil && links[0].bond.info != nil {
		bi := *links[0].bond.info
		b.attachBondMembers(info.Index, &bi, links[0].bond.primaryIndex)
		info.Bond = &bi
	}
	return links[0].link, info, nil
}

// attachBondMembers populates primary name and member details for a single-link
// bond read from a full counter snapshot. A failed snapshot leaves Bond
// metadata intact without members rather than failing the single-link read.
func (b *netlinkBackend) attachBondMembers(bondIndex int, bondInfo *iface.BondInfo, primaryIndex uint32) {
	all, err := b.counters.snapshot("")
	if err != nil {
		logger().Warn("iface: could not read bond member snapshot", "bond-index", bondIndex, "err", err, "code", iface.CodeDoctorIfaceStateUnread)
		return
	}
	for _, link := range all {
		attrs := link.link.Attrs()
		if primaryIndex > 0 && uint32(attrs.Index) == primaryIndex {
			bondInfo.Primary = attrs.Name
		}
		if attrs.MasterIndex != bondIndex {
			continue
		}
		if link.bondMember == nil {
			continue
		}
		member := link.bondMember.info
		member.Name = attrs.Name
		bondInfo.Members = append(bondInfo.Members, member)
	}
}

func linkToInfo(link netlink.Link) iface.InterfaceInfo {
	attrs := link.Attrs()
	state := iface.LinkStateDown
	if attrs.OperState == netlink.OperUp {
		state = iface.LinkStateUp
	} else if attrs.OperState == netlink.OperUnknown && (attrs.Flags&net.FlagUp != 0) {
		state = iface.LinkStateUp
	}
	// IFF_UP is the administrative state, which OperState does not carry: a
	// bridge with no port up is IFF_UP and operationally down.
	adminState := iface.AdminStateDown
	if attrs.Flags&net.FlagUp != 0 {
		adminState = iface.AdminStateUp
	}
	info := iface.InterfaceInfo{
		Name:       attrs.Name,
		OsName:     attrs.Name,
		Index:      attrs.Index,
		Type:       link.Type(),
		State:      state,
		AdminState: adminState,
		MTU:        attrs.MTU,
		Promisc:    attrs.Promisc > 0,
	}
	if len(attrs.HardwareAddr) > 0 {
		info.MAC = attrs.HardwareAddr.String()
	}
	// PermHWAddr is the factory/permanent address (IFLA_PERM_ADDRESS); empty
	// for virtual kinds and for NICs whose driver does not report one.
	if len(attrs.PermHWAddr) > 0 {
		info.PermanentMAC = attrs.PermHWAddr.String()
	}
	// IFLA_IFALIAS carries the owned-device ownership marker ("ze:owned:<owner>")
	// for plugin-owned macvlans; the reconcile orphan scan reads it back.
	if attrs.Alias != "" {
		info.Alias = attrs.Alias
	}
	// IFLA_MASTER names the bridge or bond this device is a member of. The
	// aggregator takes its hardware address from a member, so a MAC selector
	// needs the membership to tell which of the two devices carrying that one
	// address owns it (iface.devicesWithMAC). It is read for every link kind,
	// because every kind can be enslaved.
	info.MasterIndex = attrs.MasterIndex
	// IFLA_LINK of a veth is the index of its other end. The kernel adds the namespace of that
	// end when it is another one, and the index then names no device of this one.
	if _, ok := link.(*netlink.Veth); ok && attrs.NetNsID < 0 {
		info.PeerIndex = attrs.ParentIndex
	}
	if vlan, ok := link.(*netlink.Vlan); ok {
		info.VlanID = vlan.VlanId
		info.ParentIndex = attrs.ParentIndex
		info.IngressQoSMap = vlan.IngressQosMap
		info.EgressQoSMap = vlan.EgressQosMap
		// The library parses both maps from every VLAN answer
		// (IFLA_VLAN_INGRESS_QOS, IFLA_VLAN_EGRESS_QOS), and an absent
		// attribute is a VLAN that holds no map.
		info.QoSMapsRead = true
		info.LooseBinding = vlan.LooseBinding != nil && *vlan.LooseBinding
	}
	// Owned macvlans carry their parent's index; expose it so the reconcile
	// drift check can detect a re-parented device and operators can see which
	// parent an owned device rides (show interface).
	if mv, ok := link.(*netlink.Macvlan); ok {
		info.ParentIndex = attrs.ParentIndex
		info.MacvlanMode = macvlanModeName(mv.Mode)
	}
	// Keep raw counters and their metadata in the same RTM_NEWLINK snapshot.
	// Display baselines are applied later by iface, never by this producer.
	if s := attrs.Statistics; s != nil {
		info.Stats = &iface.InterfaceStats{
			RxBytes:     s.RxBytes,
			RxPackets:   s.RxPackets,
			RxErrors:    s.RxErrors,
			RxDropped:   s.RxDropped,
			RxMulticast: s.Multicast,
			TxBytes:     s.TxBytes,
			TxPackets:   s.TxPackets,
			TxErrors:    s.TxErrors,
			TxDropped:   s.TxDropped,
		}
	}
	return info
}

// macvlanModeName maps the kernel macvlan mode to the canonical string
// iface.MacvlanMode.String() produces, taken from that method so the reconcile
// drift check compares like for like with one declaration of each name. Only
// the two modes ze creates are named; anything else reads back as "other",
// which never equals a desired mode and so triggers a re-create (fail safe).
func macvlanModeName(mode netlink.MacvlanMode) string {
	switch mode {
	case netlink.MACVLAN_MODE_PRIVATE:
		return iface.MacvlanModePrivate.String()
	case netlink.MACVLAN_MODE_BRIDGE:
		return iface.MacvlanModeBridge.String()
	case netlink.MACVLAN_MODE_DEFAULT, netlink.MACVLAN_MODE_VEPA,
		netlink.MACVLAN_MODE_PASSTHRU, netlink.MACVLAN_MODE_SOURCE:
		return "other"
	default:
		// Kernel modes are open; unmodeled modes must still trigger drift repair.
		return "other"
	}
}

// LinkSpeedDuplex reads the link speed (Mbit/s) and duplex from sysfs, the
// ethtool-backed values the kernel exposes without an ioctl. Which devices
// answer is the kernel's decision, not a property of being virtual: a loopback
// and a dummy have no readable `speed` file at all, a bridge reports -1, and a
// veth reports 10000 because its driver declares 10 Gbit/s full duplex. A down
// link reports a negative speed and an "unknown" duplex. In every case that is
// not a positive speed this returns the zero value (0, "").
//
// This is deliberately NOT called from linkToInfo: that would put two sysfs
// reads per interface on every ListInterfaces call (the 1Hz rate-tracker tick,
// every show/web/health caller), even when nothing consumes the values. Each
// consumer calls it for itself instead: the flow-export counter snapshot needs
// ifSpeed/ifDirection, and OSPF auto-cost divides the reference bandwidth by
// this speed to price an interface that configures no cost.
func (b *netlinkBackend) LinkSpeedDuplex(name string) (int, string) {
	speedRaw := ""
	if data, err := os.ReadFile("/sys/class/net/" + name + "/speed"); err == nil { //nolint:gosec // fixed /sys/class/net base plus a kernel interface name; read-only sysfs
		speedRaw = string(data)
	}
	duplexRaw := ""
	if data, err := os.ReadFile("/sys/class/net/" + name + "/duplex"); err == nil { //nolint:gosec // fixed /sys/class/net base plus a kernel interface name; read-only sysfs
		duplexRaw = string(data)
	}
	return parseLinkSpeedDuplex(speedRaw, duplexRaw)
}

// parseLinkSpeedDuplex turns the raw sysfs speed/duplex file contents into a
// sanitized (Mbit/s, duplex) pair. A non-positive or unparseable speed becomes
// 0; only "full" and "half" are accepted as duplex, anything else (including
// the kernel's "unknown") becomes "". Split out from the file reads so the
// value handling is unit-testable without touching /sys.
func parseLinkSpeedDuplex(speedRaw, duplexRaw string) (int, string) {
	speed := 0
	if v, err := strconv.Atoi(strings.TrimSpace(speedRaw)); err == nil && v > 0 {
		speed = v
	}
	duplex := ""
	switch d := strings.TrimSpace(duplexRaw); d {
	case "full", "half":
		duplex = d
	}
	return speed, duplex
}

// ifaFlagTentative is the kernel IFA_F_TENTATIVE address flag: the IPv6 address is still
// completing Duplicate Address Detection and is not yet a usable source.
const ifaFlagTentative = 0x40

// ifaFlagDADFailed is the kernel IFA_F_DADFAILED address flag: Duplicate Address
// Detection found the IPv6 address in use by another node on the link.
const ifaFlagDADFailed = 0x08

// addrListOf is netlink.AddrList; a test replaces it to fail the address dump.
var addrListOf = netlink.AddrList

// addrList reads the link's addresses. A failed dump is returned, never
// answered as an empty list: a caller cannot tell an empty list from a device
// that holds no address, and the DHCPv6 client declines a leased address it
// finds gone. An interrupted dump (the address table changed during the walk)
// is dumped again, as listLinks does for the link table.
func addrList(link netlink.Link) ([]iface.AddrInfo, error) {
	var addrs []netlink.Addr
	var err error
	for attempt := 0; attempt <= linkListRetries; attempt++ {
		addrs, err = addrListOf(link, netlink.FAMILY_ALL)
		if !errors.Is(err, netlink.ErrDumpInterrupted) {
			break
		}
	}
	if errors.Is(err, netlink.ErrDumpInterrupted) {
		return nil, fmt.Errorf("addresses of %q still changing after %d dumps: %w", link.Attrs().Name, linkListRetries+1, err)
	}
	if err != nil {
		return nil, fmt.Errorf("addresses of %q: %w", link.Attrs().Name, err)
	}
	result := make([]iface.AddrInfo, 0, len(addrs))
	for _, a := range addrs {
		isV6 := a.IP.To4() == nil
		fam := "ipv4" //nolint:goconst // AFI label; see ifacenetlink.go for siblings
		if isV6 {
			fam = "ipv6" //nolint:goconst // AFI label; see ifacenetlink.go for siblings
		}
		ones, _ := a.Mask.Size()
		result = append(result, iface.AddrInfo{
			Address:      a.IP.String(),
			PrefixLength: ones,
			Family:       fam,
			// Surface IFA_F_TENTATIVE so OSPFv3 can prefer a DAD-complete link-local source.
			Tentative: a.Flags&ifaFlagTentative != 0,
			// Surface IFA_F_DADFAILED so the DHCPv6 client can decline a duplicate.
			DADFailed: a.Flags&ifaFlagDADFailed != 0,
			// Classify SLAAC/RA vs static from the kernel IFA_F_* flags, and
			// surface the RA/lease lifetimes (AC-6).
			Origin:            addrOrigin(isV6, a.Flags),
			ValidLifetime:     normalizeLifetime(a.ValidLft),
			PreferredLifetime: normalizeLifetime(a.PreferedLft),
			Settings:          addrSettings(&a, link.Attrs().Name),
		})
	}
	return result, nil
}

// addrSettings answers what iface.AddrInfo.Settings has for the address a of device. The kernel
// decides the scope of an IPv6 address, so only that of an IPv4 one counts.
func addrSettings(a *netlink.Addr, device string) string {
	var settings []string
	if a.Peer != nil && !a.Peer.IP.Equal(a.IP) {
		settings = append(settings, "peer "+a.Peer.String())
	}
	if a.Label != "" && a.Label != device {
		settings = append(settings, "label "+a.Label)
	}
	if a.IP.To4() != nil && a.Scope != unix.RT_SCOPE_UNIVERSE {
		settings = append(settings, "scope "+strconv.Itoa(a.Scope))
	}
	if a.Flags&unix.IFA_F_NOPREFIXROUTE != 0 {
		settings = append(settings, "noprefixroute")
	}
	return strings.Join(settings, " ")
}
