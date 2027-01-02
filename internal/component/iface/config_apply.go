// Design: docs/features/interfaces.md -- Interface reconciliation and application
// Related: config.go -- parsing, config_sysctl.go -- sysctl/mirror
// Related: restored.go -- who hears that the interfaces are back after a VPP restart

package iface

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// desiredState builds a map of OS interface name -> desired addresses from config.
// Also returns the set of Ze-managed interface names (dummy, veth, bridge, VLAN)
// that should exist. Physical interfaces (ethernet) are never in the managed set.
//
// Each device's addresses are a list in the order the config writes them,
// units in config order, a duplicate kept at its first position. The order is
// what the apply paths install in, and the first address installed is the
// interface's primary: the kernel lists it first, the DHCP server takes the
// segment's home subnet from it (resolveSegment in internal/plugins/dhcpserver),
// and source-address selection prefers it. Plugin-registered addresses
// (address_owner.go) follow the configured ones, sorted, because a registry
// has no order of its own. A device key present with an empty list still
// means "remove every address this config does not name".
//
// devices is bindDevices' answer for this config: it turns each logical
// entry name into the kernel device the entry's hardware selector names, so
// every key here is a device the operator selected rather than a name they
// chose. An entry whose selector is unbound contributes nothing, which is how a
// deferred binding stays deferred instead of claiming a device that merely
// shares its name.
//
// staleNames is address_owner.go's ownedAddresses() staleNames, passed
// through unchanged -- see clearStaleIfaces for why callers that reconcile
// against this exact snapshot must use it, not a fresh read of the live
// registry, to clear staleIfaces afterward.
func (cfg *ifaceConfig) desiredState(devices map[string]string) (addrs map[string][]string, managed map[string]bool, staleNames []string) {
	addrs = make(map[string][]string)
	managed = make(map[string]bool)

	// want records osName as a device whose addresses this config decides,
	// and appends each of cidrs not already listed, keeping the first
	// position of a duplicate.
	want := func(osName string, cidrs []string) {
		list, held := addrs[osName]
		if !held {
			list = make([]string, 0, len(cidrs))
		}
		for _, a := range cidrs {
			if slices.Contains(list, a) {
				continue
			}
			list = append(list, a)
		}
		addrs[osName] = list
	}

	addIfaceAddrs := func(name string, units []unitEntry) {
		device, bound := deviceFor(devices, name)
		if !bound {
			return
		}
		for i := range units {
			u := &units[i]
			if u.Disable {
				continue
			}
			osName := unitOSName(device, u)
			if u.VLANID > 0 {
				managed[osName] = true
			}
			want(osName, u.Addresses)
		}
	}

	for i := range registeredKinds {
		kind := &registeredKinds[i]
		if kind.DesiredManaged == nil {
			continue
		}
		kind.DesiredManaged(cfg, addIfaceAddrs, managed)
	}
	if cfg.Loopback != nil {
		for i := range cfg.Loopback.Units {
			u := &cfg.Loopback.Units[i]
			if u.Disable {
				continue
			}
			want("lo", u.Addresses)
		}
	}

	// Merge plugin-registered addresses (address_owner.go) after the
	// YANG-derived list. A registered owner's addresses are desired for as
	// long as the registration exists, without a duplicated YANG
	// declaration; an address present in both sources counts once, at its
	// configured position.
	owned, staleNames := ownedAddresses()
	for ifaceName, ownedAddrs := range owned {
		want(ifaceName, slices.Sorted(maps.Keys(ownedAddrs)))
	}

	return addrs, managed, staleNames
}

// currentAddrLists builds a map of OS interface name -> current CIDR
// addresses, in the order the backend listed them, so a pass that walks them
// (the stale-address removal) runs in the same order every time.
func currentAddrLists(infos []InterfaceInfo) map[string][]string {
	result := make(map[string][]string)
	for i := range infos {
		if len(infos[i].Addresses) == 0 {
			continue
		}
		list := make([]string, 0, len(infos[i].Addresses))
		for _, a := range infos[i].Addresses {
			var bCidr textbuf.Buffer
			list = append(list, bCidr.Reset().Str(a.Address).Byte('/').Int(int64(a.PrefixLength)).String())
		}
		result[infos[i].Name] = list
	}
	return result
}

// learnedAddrSet names, per OS interface, the current addresses that the
// "remove extra addresses" pass leaves in place although the desired state does
// not name them, because the kernel or a protocol client installed them and not
// a config:
//
//   - An address with a finite valid lifetime: a SLAAC address, or any
//     finite-lifetime address on a backend that reports address lifetimes. Its
//     owner renews it and the kernel removes it when the lifetime runs out. A
//     static address Ze installs from config is permanent, so it never matches.
//     Both DHCPv4 and DHCPv6 (v6Worker.registerLeased) also register their live
//     leases via RegisterLeasedAddresses, which covers infinite leases and
//     backends that report no address lifetime (vpp); reconcileOnReadyWithJournal
//     merges leasedAddressSet() into this set.
//   - An IPv6 link-local address that previousAddrs, the desired state of the
//     config being replaced, does not name. The kernel generates one on every
//     IPv6 link. One the operator configured and then dropped is in
//     previousAddrs and is still removed.
//   - 127.0.0.1/8 and ::1/128 on the loopback device (kernelLoopbackAddr). The
//     kernel installs both when the device comes up, and every service on
//     localhost binds them, so they stay even when the replaced config named
//     them. A plugin that registers an address on lo (RegisterOwnedAddresses)
//     makes lo a device this pass visits.
//
// Every other current address the desired state does not name is removed, as
// before: an address an operator added by hand, or one a previous run of Ze
// installed from a config that no longer names it. A backend that reports no
// lifetime (vpp) relies on RegisterLeasedAddresses for DHCP leases and keeps
// the link-local and loopback rules in force here.
func learnedAddrSet(infos []InterfaceInfo, previousAddrs map[string][]string) map[string]map[string]bool {
	result := make(map[string]map[string]bool)
	for i := range infos {
		name := infos[i].Name
		loopback := infoToZeType(&infos[i]) == zeTypeLoopback
		for j := range infos[i].Addresses {
			a := &infos[i].Addresses[j]
			var bCidr textbuf.Buffer
			cidr := bCidr.Reset().Str(a.Address).Byte('/').Int(int64(a.PrefixLength)).String()
			spared := addrLearned(a, slices.Contains(previousAddrs[name], cidr))
			if loopback && kernelLoopbackAddr(a) {
				spared = true
			}
			if !spared {
				continue
			}
			if result[name] == nil {
				result[name] = make(map[string]bool)
			}
			result[name][cidr] = true
		}
	}
	return result
}

// kernelLoopbackAddrs are the addresses the kernel gives the loopback device.
var kernelLoopbackAddrs = [...]netip.Prefix{
	netip.MustParsePrefix("127.0.0.1/8"),
	netip.MustParsePrefix("::1/128"),
}

// kernelLoopbackAddr reports whether a is one of the two addresses the kernel
// gives the loopback device. Any other address inside 127.0.0.0/8 is an
// operator's, so it is not one of them.
func kernelLoopbackAddr(a *AddrInfo) bool {
	ip, err := netip.ParseAddr(a.Address)
	if err != nil {
		return false
	}
	return slices.Contains(kernelLoopbackAddrs[:], netip.PrefixFrom(ip, a.PrefixLength))
}

// addrLearned reports whether a is an address the kernel or a protocol client
// installed: see learnedAddrSet. previouslyConfigured is true when the config
// being replaced named a.
func addrLearned(a *AddrInfo, previouslyConfigured bool) bool {
	if a.ValidLifetime > 0 {
		return true
	}
	ip, err := netip.ParseAddr(a.Address)
	if err != nil {
		// Not an address this pass can classify, so it is treated like any
		// other unnamed address and removed, which is what the pass did
		// before learned addresses were spared.
		return false
	}
	// RFC 4291 Section 2.1: "All interfaces are required to have at least one
	// Link-Local unicast address".
	if ip.Is6() && ip.IsLinkLocalUnicast() {
		return !previouslyConfigured
	}
	return false
}

// currentIfaceSet builds a set of OS interface names by type.
func currentIfaceSet(infos []InterfaceInfo) map[string]string {
	result := make(map[string]string, len(infos))
	for i := range infos {
		result[infos[i].Name] = infos[i].Type
	}
	return result
}

// zeManageable returns true if the interface type is one Ze creates/deletes
// (not physical ethernet or loopback).
func zeManageable(linkType string) bool {
	if linkType == linkTypeVLAN {
		return true
	}
	return registeredKindManageable(linkType)
}

// pruneOrder returns the interfaces of current that Ze may delete and removed
// names, every VLAN before every other type. A backend deletes a parent's VLANs
// with the parent, and VPP then refuses the delete of a VLAN already gone.
func pruneOrder(current map[string]string, removed map[string]bool) []string {
	var vlans, others []string
	for name, linkType := range current {
		if !removed[name] {
			continue
		}
		if !zeManageable(linkType) {
			continue
		}
		if linkType == linkTypeVLAN {
			vlans = append(vlans, name)
			continue
		}
		others = append(others, name)
	}
	slices.Sort(vlans)
	slices.Sort(others)
	return append(vlans, others...)
}

// rememberPreviousManaged records the names Ze owned in the last successfully
// applied config. Reconcile uses this runtime-only set as its deletion scope:
// a manageable kernel link is eligible for deletion only if Ze managed it
// before and it disappeared from the new config.
//
// previousDevices is bindDevices' answer for the PREVIOUS config, so a VLAN
// made on a selected parent is remembered under the kernel name it carries. An
// entry whose selector is unbound is remembered as owning nothing, which is the
// safe direction: the prune deletes nothing it cannot name, and a guess here
// deletes an operator's device.
func (cfg *ifaceConfig) rememberPreviousManaged(previous *ifaceConfig, previousDevices map[string]string) {
	cfg.previousManaged = nil
	if previous == nil {
		return
	}
	_, managed, _ := previous.desiredState(previousDevices)
	for name := range managed {
		if cfg.runsPPPoEClient(name) {
			continue // The device that was there was that of its session, which makes a new one.
		}
		if previous.sparesDevice(name) {
			delete(managed, name)
		}
	}
	cfg.previousManaged = managed
}

// removedManagedNames returns the subset of previousManaged that is no longer
// present in currentManaged.
func removedManagedNames(previousManaged, currentManaged map[string]bool) map[string]bool {
	if len(previousManaged) == 0 {
		return nil
	}
	removed := make(map[string]bool)
	for name := range previousManaged {
		if currentManaged[name] {
			continue
		}
		removed[name] = true
	}
	return removed
}

// unitOSName returns the OS device name a unit configures on kernel device
// osName: the device itself for an untagged unit, "<device>.<vlan>" for a VLAN
// unit. The caller passes the kernel device the entry resolved to, never the
// logical entry name, because both backends compose the VLAN netdev name from
// the parent they are handed -- netlinkBackend.CreateVLAN and
// vppBackendImpl.CreateVLAN each build "<spec.Parent>.<VLANID>", and VLANSpec
// carries no name of its own. A VLAN on a selected parent therefore IS named
// after the hardware, and naming it anything else names a device that does not
// exist.
func hasEnabledVLANUnit(e *ifaceEntry) bool {
	for i := range e.Units {
		if !e.Units[i].Disable && e.Units[i].VLANID > 0 {
			return true
		}
	}
	return false
}

// ensureDeviceAdminUp brings device administratively up when it is not already
// up, recording SetAdminDown in the rollback journal only when the device was
// observed down.
func ensureDeviceAdminUp(journal *sdk.Journal, b Backend, device string) error {
	wasDown := false
	if held := linkFacts(b, device); held != nil {
		if held.AdminState == AdminStateUp {
			return nil
		}
		wasDown = held.AdminState == AdminStateDown
	}
	return applyBackendStep(b, journal, func() error {
		return b.SetAdminUp(device)
	}, func() error {
		if !wasDown {
			return nil
		}
		return b.SetAdminDown(device)
	})
}

func unitOSName(osName string, u *unitEntry) string {
	if u.VLANID <= 0 {
		return osName
	}
	var b textbuf.Buffer
	return b.Reset().Str(osName).Byte('.').Int(int64(u.VLANID)).String()
}

// deviceFor returns the kernel device a logical interface name configures, and
// whether the name is bound to one at all. Only ethernet entries carry a
// hardware selector, so a name absent from devices is its own kernel device.
// A name mapped to the empty string selected hardware that is not present (or
// that more than one device answers to): it is UNBOUND, and every apply phase
// skips it rather than falling back to the logical name. That fallback is how
// an address reaches a device which merely shares the entry's name.
func deviceFor(devices map[string]string, name string) (device string, bound bool) {
	device, selected := devices[name]
	if !selected {
		return name, true
	}
	return device, device != ""
}

// bindDevices maps the logical name of every ethernet entry to the kernel
// device the apply path must act on, derived from one interface listing.
// mac/match binds to the device whose match MAC the selector names; os-name
// aliases a kernel device by name; an entry with neither binds to its own name.
// Ethernet is the only kind that carries a selector and the only kind Ze does
// not create, so it is the only kind in this map: every other name is its own
// kernel device and is absent here.
//
// A DISABLED entry is bound like any other. Disabling an interface says what ze
// must do with it. It never says which device it is. The reconcile phases need
// the device precisely because the entry is disabled. mirrorScope retires the
// mirror on a disabled interface. It can name that mirror only by the device
// the selector answers with.
//
// Leaving a disabled entry out of this map made
// deviceFor fall back to the logical name. A disabled
// `ethernet uplink { os-name eth3; disable; }` then left its real mirror on
// eth3 standing. It also claimed authority over any kernel device called
// `uplink`. Every apply phase filters on Disable itself, so none of them sees
// a difference.
//
// An entry maps to the empty string -- UNBOUND -- when no device answers its
// selector, when several do, or when the device it names is not present. Every
// apply phase skips an unbound entry. None falls back to the logical name,
// which is what the YANG promises for an absent binding ("the binding defers
// until it appears") and what keeps a device that merely shares the entry's
// name from being configured in its place.
//
// infos is one interface listing, taken once per apply. A nil listing (the
// backend could not answer) leaves every entry unbound, so an apply that cannot
// see the hardware defers rather than inventing a binding.
func (cfg *ifaceConfig) bindDevices(infos []InterfaceInfo) map[string]string {
	if cfg == nil || len(cfg.Ethernet) == 0 {
		return nil
	}
	present := make(map[string]struct{}, len(infos))
	for i := range infos {
		present[infos[i].Name] = struct{}{}
	}
	devices := make(map[string]string, len(cfg.Ethernet))
	for i := range cfg.Ethernet {
		e := &cfg.Ethernet[i]
		device := e.Name
		switch {
		case e.MatchMAC != "":
			matched := devicesWithMAC(infos, e.MatchMAC)
			if len(matched) != 1 {
				devices[e.Name] = ""
				continue
			}
			device = infos[matched[0]].Name
		case e.OSName != "" && e.OSName != e.Name:
			device = e.OSName
		}
		if _, ok := present[device]; !ok {
			devices[e.Name] = ""
			continue
		}
		devices[e.Name] = device
	}
	return devices
}

// validateSelectors refuses a mac/match selector that more than one present
// device answers to. Nothing distinguishes the candidates, so binding to one is
// a guess about which physical port the entry's addresses, MTU and admin state
// land on. Returns nil when every selector names at most one device, including
// when it names none -- an absent device is a deferred binding, which the YANG
// promises, not an error.
func (cfg *ifaceConfig) validateSelectors(infos []InterfaceInfo) error {
	if cfg == nil {
		return nil
	}
	for i := range cfg.Ethernet {
		e := &cfg.Ethernet[i]
		if e.Disable || e.MatchMAC == "" {
			continue
		}
		matched := devicesWithMAC(infos, e.MatchMAC)
		if len(matched) <= 1 {
			continue
		}
		names := make([]string, 0, len(matched))
		for _, idx := range matched {
			names = append(names, infos[idx].Name)
		}
		slices.Sort(names)
		return fmt.Errorf("ethernet %q: MAC %s is carried by %d devices (%s); a hardware MAC selects at most one device",
			e.Name, normalizeMAC(e.MatchMAC), len(names), strings.Join(names, ", "))
	}
	return nil
}

// devicesWithMAC returns the index in infos of every device whose match MAC
// equals want and that a hardware selector can name. deviceMatchMAC decides
// which address a device is matched on: its permanent (factory) address when it
// reports one, else its current address, so a binding survives an operational
// MAC override.
//
// A device is a candidate only when the address it is matched on is its OWN,
// and that exclusion is load-bearing rather than tidy: the selector names one
// physical port, so a second device wearing that port's address makes the
// binding ambiguous and fails the whole apply. Linux hands a device an address
// it did not bring in two ways, and both are excluded here.
//
//   - It hangs off a parent (IFLA_LINK). A VLAN sub-interface inherits its
//     parent's hardware address, so the moment ze creates one on a mac/match
//     parent, TWO devices carry the selector's MAC. Measured against a live
//     kernel: creating zesel0.100 on zesel0 made the next resolution of
//     zesel0's selector refuse, and its addresses were never applied.
//   - It aggregates members (IFLA_MASTER). A bridge with no permanent address
//     of its own wears its lowest-MAC port's address, and a bond master wears a
//     slave's while the slave keeps its own IFLA_PERM_ADDRESS. Measured against
//     a live kernel: enslaving a device with MAC 02:00:00:00:be:99 to a bridge
//     made the bridge report that same address, so an ethernet entry selecting
//     that MAC and listing itself as a bridge member was refused from the apply
//     after the one that created the bridge.
func devicesWithMAC(infos []InterfaceInfo, want string) []int {
	target := normalizeMAC(want)
	if target == "" {
		return nil
	}
	aggregators := aggregatingDevices(infos)
	var matched []int
	for i := range infos {
		if selectorMAC(&infos[i], aggregators) == target {
			matched = append(matched, i)
		}
	}
	return matched
}

// selectorMAC returns the address by which a hardware selector names the device,
// or "" for a device that none can name (devicesWithMAC says which). aggregators
// is that of the listing that info is from.
func selectorMAC(info *InterfaceInfo, aggregators map[int]struct{}) string {
	if isStackedDevice(info) {
		return ""
	}
	if _, aggregates := aggregators[info.Index]; aggregates {
		return ""
	}
	return normalizeMAC(deviceMatchMAC(info))
}

// isStackedDevice reports whether info describes a device built on top of
// another one, whose hardware address is therefore its parent's rather than its
// own. The kernel backend sets ParentIndex for the two kinds that inherit an
// address, vlan and macvlan (show_linux.go linkToInfo); the VPP backend reports
// SupSwIfIndex for every interface, and a top-level one names itself, which is
// why self-parenthood does not count.
func isStackedDevice(info *InterfaceInfo) bool {
	return info.ParentIndex != 0 && info.ParentIndex != info.Index
}

// aggregatingDevices returns the index of every device in infos that another
// device names as its master (IFLA_MASTER): a bridge that has a port, a bond
// that has a slave. Such a device wears a member's hardware address rather than
// one of its own, which is why a hardware selector must not name it.
//
// Membership is read from the members rather than from the link type, because
// the type says what a device is and only the membership says whose address it
// wears. A bridge with no port keeps the address the kernel gave it at
// creation, no member claims that address, and this returns nothing for it.
//
// The map stays nil until a member is seen, so the common listing -- no bridge,
// no bond -- allocates nothing on a path walked once per ethernet entry.
func aggregatingDevices(infos []InterfaceInfo) map[int]struct{} {
	var masters map[int]struct{}
	for i := range infos {
		master := infos[i].MasterIndex
		if master == 0 || master == infos[i].Index {
			continue
		}
		if masters == nil {
			masters = make(map[int]struct{})
		}
		masters[master] = struct{}{}
	}
	return masters
}

// unitQoS is the pair of QoS maps one unit resolved to.
type unitQoS struct {
	ingress map[uint32]uint32
	egress  map[uint32]uint32
}

// equal reports whether u resolved to the same maps. A nil and an empty map
// are equal: the backend installs no mapping for either (Backend contract).
func (q unitQoS) equal(u *unitEntry) bool {
	return maps.Equal(q.ingress, u.IngressQoSMap) && maps.Equal(q.egress, u.EgressQoSMap)
}

// unitQoSKey names one unit across two configs: its interface's logical name
// and its label.
func unitQoSKey(iface, label string) string {
	return iface + "\x00" + label
}

// indexUnitQoS returns the resolved QoS maps of every unit of cfg, by
// unitQoSKey. A nil cfg (the boot apply) yields an empty index, so an existing
// VLAN whose maps the backend cannot read is programmed with the maps the
// config gives it (vlanQoSNeedsWrite).
func indexUnitQoS(cfg *ifaceConfig) map[string]unitQoS {
	index := map[string]unitQoS{}
	for _, e := range allIfaceEntries(cfg) {
		for i := range e.Units {
			u := &e.Units[i]
			index[unitQoSKey(e.Name, u.Label)] = unitQoS{ingress: u.IngressQoSMap, egress: u.EgressQoSMap}
		}
	}
	return index
}

// allIfaceEntries returns every interface entry in the config, across the
// families that carry per-unit settings. Order follows the registered kind
// order: ethernet and dummy first, then the created kinds.
func allIfaceEntries(cfg *ifaceConfig) []ifaceEntry {
	if cfg == nil {
		return nil
	}
	var entries []ifaceEntry
	for i := range registeredKinds {
		kind := &registeredKinds[i]
		if kind.Entries == nil {
			continue
		}
		entries = append(entries, kind.Entries(cfg)...)
	}
	return entries
}

// forEachEnabledUnit calls fn once for every unit ze must configure: every
// unit of every interface kind that carries units, minus the ones the operator
// disabled. Both halves matter. One list keeps a new interface kind from
// reaching some per-unit services and not others, and one subtraction keeps
// `disable` from stopping some of those services and not others.
//
// A disabled entry takes all of its units out, and a disabled unit goes out on
// its own. That is what both `disable` leaves promise in
// yang/ze-iface-conf.yang: ze skips the interface, and ze skips the unit, at
// every apply step. A per-unit service that starts anyway puts ze on a link
// the operator took out of service -- a DHCP client completing a lease and
// installing its address is the shape that reached an operator.
//
// A caller asking whether the operator WROTE something, rather than what ze
// must run now, wants the disabled entries too and reads the config directly:
// dhcpDeclared (register.go) is the one such reader.
func forEachEnabledUnit(cfg *ifaceConfig, fn func(ifaceName string, u *unitEntry)) {
	if cfg == nil {
		return
	}
	visit := func(name string, units []unitEntry) {
		for i := range units {
			if units[i].Disable {
				continue
			}
			fn(name, &units[i])
		}
	}
	entries := allIfaceEntries(cfg)
	for i := range entries {
		if entries[i].Disable {
			continue
		}
		visit(entries[i].Name, entries[i].Units)
	}
	if cfg.Loopback != nil {
		visit("lo", cfg.Loopback.Units)
	}
}

// indexTunnelSpecs returns a name -> Spec map for the previous config's
// tunnel entries. Used by applyConfig to detect Spec changes across reloads
// so that only changed tunnels are recreated. Returns an empty map if
// previous is nil (first apply).
func indexTunnelSpecs(previous *ifaceConfig) map[string]TunnelSpec {
	if previous == nil {
		return nil
	}
	specs := make(map[string]TunnelSpec, len(previous.Tunnel))
	for i := range previous.Tunnel {
		e := &previous.Tunnel[i]
		specs[e.Name] = e.Spec
	}
	return specs
}

// indexWireguardSpecs returns a name -> Spec map for the previous config's
// wireguard entries. Used by applyConfig to decide whether a reload needs
// to touch the kernel at all: if the Spec is unchanged, the netdev and
// peer set are already correct and ConfigureWireguardDevice can be skipped.
func indexWireguardSpecs(previous *ifaceConfig) map[string]WireguardSpec {
	if previous == nil {
		return nil
	}
	specs := make(map[string]WireguardSpec, len(previous.Wireguard))
	for i := range previous.Wireguard {
		e := &previous.Wireguard[i]
		specs[e.Name] = e.Spec
	}
	return specs
}

// wireguardSpecEqual reports whether two WireguardSpec values describe
// the same desired kernel state. Slice fields (Peers, AllowedIPs) prevent
// the direct == comparison that tunnelEntry uses, so the helper does a
// field-by-field walk that treats the Peer list as an unordered set
// keyed by public-key.
func wireguardSpecEqual(a, b WireguardSpec) bool {
	if a.Name != b.Name {
		return false
	}
	if a.PrivateKey != b.PrivateKey {
		return false
	}
	if a.ListenPortSet != b.ListenPortSet || a.ListenPort != b.ListenPort {
		return false
	}
	if a.FirewallMark != b.FirewallMark {
		return false
	}
	if a.SourceAddress != b.SourceAddress {
		return false
	}
	if len(a.Peers) != len(b.Peers) {
		return false
	}
	byKeyA := make(map[WireguardKey]*WireguardPeerSpec, len(a.Peers))
	for i := range a.Peers {
		byKeyA[a.Peers[i].PublicKey] = &a.Peers[i]
	}
	for i := range b.Peers {
		pa, ok := byKeyA[b.Peers[i].PublicKey]
		if !ok {
			return false
		}
		if !wireguardPeerEqual(*pa, b.Peers[i]) {
			return false
		}
	}
	return true
}

// wireguardPeerEqual reports whether two peer specs describe the same
// kernel-visible peer configuration. Name is excluded because it is a
// config-file label, not part of the kernel state.
func wireguardPeerEqual(a, b WireguardPeerSpec) bool {
	if a.PublicKey != b.PublicKey {
		return false
	}
	if a.HasPresharedKey != b.HasPresharedKey {
		return false
	}
	if a.HasPresharedKey && a.PresharedKey != b.PresharedKey {
		return false
	}
	if a.EndpointIP != b.EndpointIP || a.EndpointPort != b.EndpointPort {
		return false
	}
	if a.PersistentKeepalive != b.PersistentKeepalive {
		return false
	}
	if a.Disable != b.Disable {
		return false
	}
	if len(a.AllowedIPs) != len(b.AllowedIPs) {
		return false
	}
	setA := make(map[string]struct{}, len(a.AllowedIPs))
	for _, cidr := range a.AllowedIPs {
		setA[cidr] = struct{}{}
	}
	for _, cidr := range b.AllowedIPs {
		if _, ok := setA[cidr]; !ok {
			return false
		}
	}
	return true
}

func indexXFRMSpecs(previous *ifaceConfig) map[string]XFRMSpec {
	if previous == nil {
		return nil
	}
	specs := make(map[string]XFRMSpec, len(previous.XFRM))
	for i := range previous.XFRM {
		e := &previous.XFRM[i]
		specs[e.Name] = e.Spec
	}
	return specs
}

func xfrmSpecEqual(a, b XFRMSpec) bool {
	return a.Name == b.Name && a.IfID == b.IfID && a.PhysicalDev == b.PhysicalDev
}

// applyAndPublish publishes cfg's hardware-selector mapping to the shared
// resolver and then applies cfg. The order is the contract, and it is why the
// two calls have one name: the apply is itself a resolver consumer -- every
// by-name dispatch op it reaches translates through the resolver, and so does
// every consumer that reacts to what it does -- so publishing afterwards runs
// the apply against the mapping of the commit before it.
//
// Every path that applies a config goes through here, the rollback re-apply
// included: leaving a refused config's mapping published would serve bindings
// no committed config asked for.
func applyAndPublish(cfg, previous *ifaceConfig, b Backend) []error {
	setResolverConfig(cfg)
	recordBondConfiguredCounts(cfg)
	return applyConfig(cfg, previous, b)
}

// applyOrRepublish is applyAndPublish for a config that is new. A failed apply undoes its own
// changes, so running, the config that still runs, is published again. It is nil when none
// was applied yet, and then no config is published.
func applyOrRepublish(cfg, previous, running *ifaceConfig, b Backend) []error {
	errs := applyAndPublish(cfg, previous, b)
	if len(errs) > 0 {
		setResolverConfig(running)
		recordBondConfiguredCounts(running)
	}
	return errs
}

// applyConfig applies the parsed interface config declaratively via the backend.
// 1. Creates missing Ze-managed interfaces (dummy, veth, tunnel, xfrm, bridge, VLAN)
// 2. Sets properties (MTU, MAC, sysctl, mirror) on all configured interfaces
// 3. Adds missing addresses, removes extra addresses on configured interfaces
// 4. Deletes Ze-managed interfaces not in config.
//
// previous is the last successfully applied config, or nil on first apply.
// It is used to detect tunnels whose Spec changed across the reload, so that
// only those tunnels are deleted-and-recreated; tunnels with unchanged Spec
// stay up across SIGHUP, preserving any traffic flowing through them.
//
// previous describes this process, and a netdev outlives the process that made
// it. An apply with no previous spec for a name -- daemon start, plugin start,
// the second apply of a reload that starts the plugin -- therefore meets links
// an earlier run created, or links an operator made. Every create step below
// treats a name already held as success and keeps the link. The tunnel step
// keeps it only when the device is a tunnel of the configured kind and fails
// the apply otherwise, since keeping a device of another kind would hand the
// later phases something that is not the configured interface.
//
// Returns collected errors. The first mutating failure aborts the apply and
// rolls back successful steps that have an exact inverse.
//
// A step the backend answers with ErrBackendNotReady is not a failure: the vpp
// backend answers it for every call until the GoVPP handshake completes, and
// nothing makes this plugin wait for that handshake. The apply then becomes
// owed (owedApply) and returns no error, and applyOwedConfig performs it in
// full when vppevents.EventConnected fires. The whole apply is owed, not the
// one step, because every later step of the same apply would get the same
// answer: the bridge member, MTU and admin-up steps all name a device the
// deferred create has not made. Any other error still fails the apply.
//
// An owed apply that a later apply supersedes is dropped, since the later one
// carries the operator's current intent. The later apply measures its changes
// against the config the owed one was measured against, because the owed
// config never reached the dataplane: a tunnel it names does not exist, so it
// cannot be skipped as unchanged.
//
// The undo of a refused commit that VPP did not answer is not dropped: it runs
// first (endOwedUndo), and cfg is applied only when it succeeded.
func applyConfig(cfg, previous *ifaceConfig, b Backend) []error {
	applyMu.Lock()
	defer applyMu.Unlock()
	defer addressesOwed.applying(cfg)()

	running := previous
	isUndo := owedApply.refused != nil && owedApply.cfg == cfg
	errs, deferred := endOwedUndo(cfg, b)
	if len(errs) > 0 {
		return errs
	}
	if deferred {
		// Neither reached the dataplane, so cfg takes the place of the config
		// from before the refused commit, whose parts are still to be removed.
		owedApply.cfg = cfg
		logApplyDeferred()
		return nil
	}
	if isUndo {
		return nil
	}

	owed := owedApply
	owedApply = deferredApply{}
	if owed.cfg != nil {
		if owed.cfg == previous {
			previous = owed.previous
		}
		if owed.cfg == cfg {
			// The rollback of a reload that failed re-applies the owed config.
			previous = owed.previous
		}
	}
	errs, deferred = applyConfigPass(cfg, previous, b)
	if deferred {
		owedApply = deferredApply{cfg: cfg, previous: previous, restart: owed.restart}
		logApplyDeferred()
		return nil
	}
	if len(errs) > 0 {
		// A failed apply changed nothing, so whatever was owed still is.
		owedApply = owed
		if owed.cfg != cfg && slices.ContainsFunc(errs, isUndoUnfinished) {
			// VPP did not answer the undo, so it can hold a part of cfg.
			cfg.undone = true
			oweUndoLocked(running, cfg)
			reportUndoOwed(errs[0], undoOwedFixFor(running))
		}
		return errs
	}
	if owed.cfg != nil {
		clearRestoreFailure() // This commit replaced the apply that was owed.
	}
	clearHostSidesFailure()
	if owed.restart {
		// This commit put back what a VPP restart lost, so what binds to
		// those interfaces can follow now.
		notifyDataplaneRestored()
	}
	return errs
}

// logApplyDeferred tells the operator that a commit that reports success has not
// reached the dataplane, which is why it is Info and not Debug.
func logApplyDeferred() {
	loggerPtr.Load().Info("iface config: apply deferred, the vpp backend has not connected yet, so the committed interface config is not in the dataplane yet",
		"next", "the apply runs on its own when vpp connects; if it never does, the vpp log names the connect failure and `ze doctor` checks the host")
}

// applyMu serializes applyConfig with applyOwedConfig, which runs on the vpp
// connect worker while a commit can be applying on the SDK goroutine. Both
// read and write owedApply and drive the same backend.
var applyMu sync.Mutex

// owedApply is the apply a backend that was not ready deferred, or the undo of a
// refused commit that is not over. A zero value means no apply is owed. Guarded
// by applyMu. addressesOwed follows each change of it.
var owedApply deferredApply

// deferredApply names an apply that has not reached the dataplane: cfg is the
// config to apply, and previous is the config the dataplane was last told,
// which is what the apply measures its changes against. restart says that the
// apply is owed because VPP restarted: the dataplane then holds nothing, and
// previous is nil. refused is a commit that was refused and whose undo is not over
// (oweUndo), or nil: beside previous, the dataplane can hold any part of it.
type deferredApply struct {
	cfg      *ifaceConfig
	previous *ifaceConfig
	refused  *ifaceConfig
	restart  bool
}

// oweFullApply records that VPP restarted and lost every interface Ze made, so
// the whole config is owed with no previous state, as at boot. active is the
// running config. An apply already owed keeps its config, which is newer. The new
// process holds nothing of a refused commit either.
func oweFullApply(active *ifaceConfig) {
	applyMu.Lock()
	defer applyMu.Unlock()
	if owedApply.cfg == nil {
		owedApply.cfg = active
	}
	owedApply.previous, owedApply.refused = nil, nil
	owedApply.restart = true
	addressesOwed.followOwedApply()
}

// oweLatePortApply schedules an apply against active for a late-appearing
// configured Ethernet port without treating VPP as restarted.
func oweLatePortApply(active *ifaceConfig) {
	if active == nil {
		return
	}
	applyMu.Lock()
	defer applyMu.Unlock()
	if owedApply.cfg == nil {
		owedApply.cfg = active
		owedApply.previous = nil
	}
	addressesOwed.followOwedApply()
}

// AbsentPortSpec describes a configured Ethernet interface whose device is
// absent and waiting to appear in the data plane (D-12).
type AbsentPortSpec struct {
	Name     string
	OSName   string
	MatchMAC string
}

// AbsentPortTracker is optionally implemented by a backend (such as VPP) that
// watches for late-appearing configured Ethernet ports after readiness.
type AbsentPortTracker interface {
	SetPortBindingState(bound []string, absent []AbsentPortSpec)
	TakeAppearedPort(name string) bool
}

// restoreIsOwed reports whether the owed apply is one a VPP restart caused.
func restoreIsOwed() bool {
	applyMu.Lock()
	defer applyMu.Unlock()
	return owedApply.restart
}

// undoIsOwed reports whether the owed apply ends the undo of a refused commit.
func undoIsOwed() bool {
	applyMu.Lock()
	defer applyMu.Unlock()
	return owedApply.refused != nil
}

const (
	restoreSubject = "dataplane"
	// hostSidesSubject is the finding of a connection that could not make the Linux devices of
	// the running config. The rest of that config is in the dataplane.
	hostSidesSubject = "Linux devices of the VPP interfaces"
	restoreFix       = "correct the interface the error names and commit it again; ze also retries when vpp reconnects"
)

// liveBackend answers the backend in use now, or b when none is loaded. An undo
// runs later than the apply it undoes, and a VPP restart in between replaces the
// backend that apply used and closes it.
func liveBackend(b Backend) Backend {
	if live := GetBackend(); live != nil {
		return live
	}
	return b
}

// clearRestoreFailure withdraws codeDoctorIfaceVPPRestore once an apply that was
// owed, or a commit in its place, reached the dataplane.
func clearRestoreFailure() {
	report.ClearWarning(reportSourceIface, codeDoctorIfaceVPPRestore, restoreSubject)
}

// clearHostSidesFailure withdraws the same code for the Linux devices, once an apply or a connection
// made each of them.
func clearHostSidesFailure() {
	report.ClearWarning(reportSourceIface, codeDoctorIfaceVPPRestore, hostSidesSubject)
}

// applyOwedConfig performs the apply a not-ready backend deferred, against b.
// It answers owed=false when no apply is owed, so the caller runs the address
// reconcile instead; the owed apply runs that reconcile itself. An apply the
// backend still refuses as not ready stays owed. Errors are returned for the
// caller to log: the commit that asked for this config has already succeeded.
//
// An apply that fails stays owed too, for the reason applyConfig keeps the
// owed apply when a commit fails: the pass rolled back, so the dataplane is
// still at the previous config of the owed apply. Clearing it would make the
// next commit measure its changes against a config that never reached the
// dataplane. A VPP restart (vppevents.EventReconnected) retries it, and the next
// commit replaces it, or performs it first when it ends an undo (endOwedUndo).
//
// Safe for concurrent use with applyConfig.
func applyOwedConfig(b Backend) (errs []error, owed bool) {
	applyMu.Lock()
	defer applyMu.Unlock()

	if owedApply.cfg == nil {
		return nil, false
	}
	errs, _ = payOwedApply(b)
	return errs, true
}

// payOwedApply performs the owed apply, which MUST exist, and forgets it once it
// succeeded. deferred is that of applyConfigPass. MUST be called with applyMu held.
//
// Beside a refused commit, the dataplane holds what the previous config names. When
// that is the owed config itself, only what the refused commit changed is unknown, and
// one pass measured against it writes or removes all of that. Otherwise that pass is
// the second one: the first brings the owed config, and keeps a device of the refused
// commit that has the same name.
func payOwedApply(b Backend) (errs []error, deferred bool) {
	owed := owedApply
	measured := make([]*ifaceConfig, 0, 2)
	if owed.refused == nil || owed.previous != owed.cfg {
		measured = append(measured, owed.previous)
	}
	if owed.refused != nil {
		measured = append(measured, owed.refused)
	}
	for _, against := range measured {
		if errs, deferred = applyConfigPass(owed.cfg, against, b); len(errs) > 0 {
			return errs, false
		}
		if deferred {
			return nil, true
		}
	}
	owedApply = deferredApply{}
	addressesOwed.followOwedApply()
	clearRestoreFailure()
	clearHostSidesFailure()
	return nil, false
}

// applyIsOwed reports whether a not-ready backend deferred an apply that has
// not run yet. Safe for concurrent use.
func applyIsOwed() bool {
	applyMu.Lock()
	defer applyMu.Unlock()
	return owedApply.cfg != nil
}

// applyConfigPass is one pass of applyConfig over the backend. deferred is true
// when a step answered ErrBackendNotReady: the pass then rolled back what it
// had done and returned no error, and the caller owes the apply. MUST be
// called with applyMu held.
func applyConfigPass(cfg, previous *ifaceConfig, b Backend) (errs []error, deferred bool) {
	log := loggerPtr.Load()
	// Capture AbsentPortTracker before openCommitStep wraps b in a step view.
	absentTracker, hasAbsentTracker := b.(AbsentPortTracker)
	// Every request of the pass and of its undo goes through the step, so an
	// answer that VPP does not give fails the pass, also when a read hides it.
	step := openCommitStep(b)
	defer step.close()
	b = step.backend
	journal := sdk.NewJournal()
	macTracker := newMACSnapshotTracker()
	mtuTracker := newMTUSnapshotTracker()
	// undoHost undoes what the pass wrote to the system itself. It runs when the
	// journal does not, because VPP is another process now.
	undoHost := func() {}

	rollbackPartial := func() ([]error, bool) {
		errs = step.withMissing(errs)
		macTracker.rollback()
		mtuTracker.rollback()
		undoErrs, ran := step.undo(journal)
		if !ran {
			undoHost()
		}
		for _, err := range undoErrs {
			log.Warn("iface config: rollback partial apply", "err", err)
			errs = append(errs, fmt.Errorf("rollback partial apply: %w", err))
		}
		return errs, false
	}
	// deferPass answers a step the backend refused as not ready. The pass
	// stops, because every later step would get the same answer. Nothing the
	// pass did can have reached the dataplane, since the backend that just
	// refused this step refused every earlier one that needed it, so the
	// rollback only undoes steps that touched nothing. A rollback that fails
	// is a real failure and is reported as one.
	deferPass := func(msg string, err error) ([]error, bool) {
		log.Debug(msg+": backend not ready, apply deferred until it connects", "err", err)
		if rollbackErrs, _ := rollbackPartial(); len(rollbackErrs) > 0 {
			return rollbackErrs, false
		}
		return nil, true
	}
	record := func(msg string, err error) ([]error, bool) {
		if errors.Is(err, ErrBackendNotReady) {
			return deferPass(msg, err)
		}
		log.Warn(msg, "err", err)
		errs = append(errs, fmt.Errorf("%s: %w", msg, err))
		return rollbackPartial()
	}
	// recordAll answers a step that reports several errors at once. It defers
	// only when every one of them is the not-ready answer; a real failure
	// among them fails the apply.
	recordAll := func(msg string, stepErrs []error) ([]error, bool) {
		if !slices.ContainsFunc(stepErrs, failsTheApply) {
			return deferPass(msg, stepErrs[0])
		}
		errs = append(errs, stepErrs...)
		return rollbackPartial()
	}

	// A config that comes back first takes the names of its devices back.
	if err := freeNames(cfg, previous, b, journal); err != nil {
		return record("interface names", err)
	}
	freed := journal.Len()

	// Phase 0: Bring the kernel to the network instances. A later phase makes an
	// interface that joins its instance before it is up, so each instance has to
	// be there first.
	if tb, ok := b.(TableInstanceBackend); ok {
		tb.SetMainTableID(cfg.VPPMainTableID)
	}
	unplaced, placeErr := placeInterfaces(cfg, previous, b, journal)
	if placeErr != nil {
		return record("network instances", placeErr)
	}
	placed := journal.Len() > freed
	creator, creatorErr := cfg.instanceCreator(nil, b)
	if creatorErr != nil {
		return record("network instances", creatorErr)
	}
	// On the VPP backend each interface that can hold an address gets a Linux
	// device (host_side_apply.go). The dummy and bond steps of Phase 1 ask for
	// theirs, and every other one waits for its VLANs, after Phase 2.
	hostSides, hostErr := openHostSides(cfg, b, journal)
	if hostErr != nil {
		return record("linux side of the interfaces", hostErr)
	}

	// Phase 1: Create missing interfaces.
	//
	// The cross-connects come first: a pair that goes frees the names of its ports.
	if err := applyCrossConnects(cfg, previous, b, creator, journal); err != nil {
		return record("cross-connects", err)
	}
	// Order matters: tunnels are created BEFORE bridges so a bridge can
	// list a gretap tunnel in its `member` block on a fresh start. Bridges
	// are still created AFTER veths and dummies for the same reason.
	for _, e := range cfg.Dummy {
		if e.Disable {
			continue
		}
		existed, existsErr := interfaceExists(b, e.Name)
		if existsErr != nil {
			return record(e.Name+" read", existsErr)
		}
		created := false
		if err := applyBackendStep(b, journal, func() error {
			// refuse-by-default: guards applyConfigPass -- a device that was there before the create is kept
			if err := creator.CreateDummy(e.Name); err != nil {
				created = madeUnanswered(err, existed)
				// ErrInterfaceExists is the backend saying it kept the
				// interface an earlier apply made. GetLink cannot
				// settle that case on every backend: the vpp one names a
				// loopback loopN in the dataplane while the operator names
				// it here, so the dump filter finds nothing. Either way
				// this step created nothing, so created stays false and
				// the undo leaves the device alone.
				if errors.Is(err, ErrInterfaceExists) {
					return nil
				}
				// Existence was read before the create, so a failed
				// create that left a device behind still fails the apply.
				if !existed {
					return err
				}
				return nil
			}
			created = !existed
			return nil
		}, func() error {
			if !created {
				return nil
			}
			return deleteIfThere(b, e.Name)
		}); err != nil {
			return record("dummy "+e.Name+" create", err)
		}
		if err := hostSides.own(e.Name); err != nil {
			return record("dummy lcp pair", err)
		}
	}
	for _, e := range cfg.Veth {
		if e.Disable {
			continue
		}
		peer := e.peerDevice()
		// Existence is read before the create: a failed create that left
		// a device behind must still fail the apply, and only a device
		// this step made is deleted by the undo.
		existed, existsErr := interfaceExists(b, e.Name)
		if existsErr != nil {
			return record(e.Name+" read", existsErr)
		}
		created := false
		if err := applyBackendStep(b, journal, func() error {
			// refuse-by-default: guards applyConfigPass -- a device that was there before the create is kept
			if err := creator.CreateVeth(e.Name, peer); err != nil {
				created = madeUnanswered(err, existed)
				if !existed {
					return err
				}
				return nil
			}
			created = !existed
			return nil
		}, func() error {
			if !created {
				return nil
			}
			return deleteIfThere(b, e.Name)
		}); err != nil {
			return record("veth "+e.Name+" create", err)
		}
	}
	previousTunnelSpecs := indexTunnelSpecs(previous)
	// A tunnel's local interface is a logical name, and the backend looks the
	// device up by the name it is handed, so each spec is bound through the
	// selector map first. The ethernet entries a selector binds are devices ze
	// does not create, so a listing taken here, after the dummies and veths
	// above, sees every device a local interface can name except a VLAN, which
	// Phase 2 creates later.
	tunnelTargets, previousTunnelTargets, listErr := cfg.tunnelTargets(previous, b)
	if listErr != nil {
		return record("tunnel local interfaces", listErr)
	}
	for i := range cfg.Tunnel {
		e := &cfg.Tunnel[i]
		if e.Disable {
			continue
		}
		prev, hadPrev := previousTunnelSpecs[e.Name]
		if hadPrev && prev == e.Spec {
			// Spec unchanged: keep the existing netdev. Phase 2 still
			// applies MTU/MAC and Phase 3 reconciles addresses, so any
			// non-Spec change still takes effect.
			continue
		}
		if hadPrev {
			// Spec changed: delete-then-create. Linux does not support
			// modifying most tunnel kinds in place; this matches VyOS's
			// behavior for gretap/ip6gretap.
			deleted, unanswered := false, false
			if err := applyBackendStep(b, journal, func() error {
				if err := b.DeleteInterface(e.Name); err != nil {
					unanswered = isMissingAnswer(err)
					exists, existsErr := interfaceExists(b, e.Name)
					if existsErr != nil {
						return errors.Join(err, existsErr)
					}
					if !exists {
						log.Debug("iface config: tunnel already absent before recreate",
							"name", e.Name, "err", err)
						return nil
					}
					return err
				}
				deleted = true
				return nil
			}, func() error {
				if unanswered {
					exists, err := interfaceExists(b, e.Name)
					if err != nil {
						return err
					}
					deleted = !exists
				}
				if !deleted {
					return nil
				}
				prevOnDevices, err := tunnelSpecOnDevices(prev, previousTunnelTargets, e.Name)
				if err != nil {
					return err
				}
				if err := creator.CreateTunnel(prevOnDevices); err != nil {
					return err
				}
				return remakeHostSide(previous, nil, e.Name, b)
			}); err != nil {
				return record("tunnel "+e.Name+" delete before recreate", err)
			}
		}
		// What held the name is read before the create, never after it:
		// a create that fails can leave a device behind, and a read
		// afterwards would take that leftover for a netdev an earlier
		// process made and swallow the error.
		specOnDevices, bindErr := tunnelSpecOnDevices(e.Spec, tunnelTargets, e.Name)
		if bindErr != nil {
			return record("tunnel "+e.Name+" create", bindErr)
		}
		// Only ErrInterfaceNotFound says that nothing held it. Any other failure
		// of the read fails the apply: taken as absence, it made the undo delete
		// a tunnel that was there before.
		held, heldErr := b.GetLink(e.Name)
		if heldErr != nil && !errors.Is(heldErr, ErrInterfaceNotFound) {
			return record(e.Name+" read", heldErr)
		}
		created := false
		if err := applyBackendStep(b, journal, func() error {
			// refuse-by-default: guards applyConfigPass -- a device that was there before the create is kept
			if err := creator.CreateTunnel(specOnDevices); err != nil {
				created = madeUnanswered(err, heldErr == nil)
				// What held the name before the create decides. Nothing
				// held it: the create failed on its own merits, so report
				// that error even if it left a device behind. A tunnel of
				// this kind held it: the kernel answered EEXIST
				// for a netdev that outlived the process which made it, so
				// keep it as the five sibling steps keep theirs, since
				// rebuilding an identical link would break the traffic
				// crossing it. created stays false, so the rollback below
				// cannot delete a netdev this pass did not make. Any other
				// device holds it, a tunnel of another kind included: fail
				// the apply, as reconcileOwnedDevices does on that state,
				// because Phases 2, 2c and 3 would otherwise push this
				// tunnel's MTU, admin state and addresses onto a device
				// that is not it. An operator who edits the encapsulation
				// while ze is down reaches that failure, as they did
				// before this branch existed: previous is nil at plugin
				// start, so the edit never reaches the delete-then-create
				// branch above.
				//
				// Only the KIND is checked. InterfaceInfo carries no
				// encapsulation field, so the WARN says the parameters
				// were not verified rather than claiming the kept link
				// agrees with the config.
				if heldErr != nil {
					return err
				}
				wantType, known := e.Spec.Kind.kernelLinkType()
				if !heldByLinkType(held, wantType, known) {
					return fmt.Errorf("%w: %q is held by a device of type %s, not by a %s tunnel",
						err, e.Name, existingLinkType(held), e.Spec.Kind)
				}
				log.Warn("iface config: kept existing tunnel netdev, parameters not verified",
					"name", e.Name, "kind", e.Spec.Kind.String())
				return nil
			}
			created = heldErr != nil
			return nil
		}, func() error {
			if !created {
				return nil
			}
			return deleteIfThere(b, e.Name)
		}); err != nil {
			return record("tunnel "+e.Name+" create", err)
		}
	}
	previousWireguardSpecs := indexWireguardSpecs(previous)
	for i := range cfg.Wireguard {
		e := &cfg.Wireguard[i]
		if e.Disable {
			continue
		}
		prev, hadPrev := previousWireguardSpecs[e.Name]
		if hadPrev && wireguardSpecEqual(prev, e.Spec) {
			// Spec unchanged: keep the existing netdev and peer set.
			// Phase 2 still applies MTU and Phase 3 reconciles addresses,
			// so any non-Spec change still takes effect.
			continue
		}
		// present: the device was there before this step, made by the
		// previous config or found at the first apply after start. A device
		// created just now holds no key, and on vpp it is made only by the
		// configure write, so it is not read.
		present := hadPrev
		if !hadPrev {
			// New wireguard interface: create the netdev first.
			existed, existsErr := interfaceExists(b, e.Name)
			if existsErr != nil {
				return record(e.Name+" read", existsErr)
			}
			present = existed
			created := false
			if err := applyBackendStep(b, journal, func() error {
				// refuse-by-default: guards applyConfigPass -- a device that was there before the create is kept
				if err := creator.CreateWireguardDevice(e.Name); err != nil {
					created = madeUnanswered(err, existed)
					// CreateWireguardDevice fails on "already exists" when
					// the previous-state tracker is stale. That is harmless.
					// A genuine failure (e.g. missing kernel module) means
					// we must skip ConfigureWireguardDevice -- there is
					// nothing to configure. Existence is read before the
					// create, so a failed create that left a device
					// behind is still a genuine failure.
					if !existed {
						return err
					}
					log.Debug("iface config: create wireguard (already exists)",
						"name", e.Name, "err", err)
					return nil
				}
				created = !existed
				return nil
			}, func() error {
				if !created {
					return nil
				}
				return deleteIfThere(b, e.Name)
			}); err != nil {
				return record("wireguard "+e.Name+" create", err)
			}
		}
		// A device that already holds the configured keys and peers gets no
		// write, so an unchanged device keeps its peers, and no undo is
		// recorded for a step that changed nothing. The write needs
		// CAP_NET_ADMIN, and on the kernel backend the read does too, so
		// an unprivileged read fails and the write follows
		// (wireguardNeedsWrite).
		if present {
			if !wireguardNeedsWrite(b, &e.Spec) {
				continue
			}
		}
		// Push the full desired state: key, port, fwmark and every peer in
		// one genetlink message with ReplacePeers: true, which removes every
		// current peer before adding the configured ones, so a peer loses
		// its handshake and any endpoint it roamed to.
		if err := applyBackendStep(b, journal, func() error {
			return b.ConfigureWireguardDevice(e.Spec)
		}, func() error {
			if !hadPrev {
				return nil
			}
			return b.ConfigureWireguardDevice(prev)
		}); err != nil {
			return record("wireguard "+e.Name+" configure", err)
		}
		if !present {
			if tb, ok := b.(TableInstanceBackend); ok {
				if tableID := cfg.tableForDevice(nil, e.Name); tableID != 0 {
					if err := applyBackendStep(b, journal, func() error {
						return tb.SetInterfaceTable(e.Name, tableID)
					}, func() error {
						return nil
					}); err != nil {
						return record("wireguard "+e.Name+" bind table", err)
					}
				}
			}
		}
	}
	previousXFRMSpecs := indexXFRMSpecs(previous)
	for i := range cfg.XFRM {
		e := &cfg.XFRM[i]
		if e.Disable {
			continue
		}
		prev, hadPrev := previousXFRMSpecs[e.Name]
		if hadPrev && xfrmSpecEqual(prev, e.Spec) {
			continue
		}
		if hadPrev {
			deleted := false
			if err := applyBackendStep(b, journal, func() error {
				if err := b.DeleteInterface(e.Name); err != nil {
					exists, existsErr := interfaceExists(b, e.Name)
					if existsErr != nil {
						return errors.Join(err, existsErr)
					}
					if !exists {
						return nil
					}
					return err
				}
				deleted = true
				return nil
			}, func() error {
				if !deleted {
					return nil
				}
				return creator.CreateXFRM(prev)
			}); err != nil {
				return record("xfrm "+e.Name+" delete before recreate", err)
			}
		}
		// Existence is read before the create: a failed create that left
		// a device behind must still fail the apply, and only a device
		// this step made is deleted by the undo.
		existed, existsErr := interfaceExists(b, e.Name)
		if existsErr != nil {
			return record(e.Name+" read", existsErr)
		}
		created := false
		if err := applyBackendStep(b, journal, func() error {
			// refuse-by-default: guards applyConfigPass -- a device that was there before the create is kept
			if err := creator.CreateXFRM(e.Spec); err != nil {
				created = madeUnanswered(err, existed)
				if !existed {
					return err
				}
				return nil
			}
			created = !existed
			return nil
		}, func() error {
			if !created {
				return nil
			}
			return deleteIfThere(b, e.Name)
		}); err != nil {
			return record("xfrm "+e.Name+" create", err)
		}
	}
	// Bonds are created BEFORE bridges so a bridge can list a bond in its
	// `member` block on a fresh start. Existing bonds are adopted without
	// calling CreateBond; parameter updates and member changes run in Phase 2a
	// after the selector map and live listing exist.
	bondCreated := make(map[string]bool, len(cfg.Bond))
	for i := range cfg.Bond {
		e := &cfg.Bond[i]
		if e.Disable {
			continue
		}
		held, heldErr := b.GetLink(e.Name)
		existed := heldErr == nil
		if heldErr != nil && !errors.Is(heldErr, ErrInterfaceNotFound) {
			return record(e.Name+" read", heldErr)
		}
		if existed && held != nil && held.Type == TypeBond {
			if err := hostSides.own(e.Name); err != nil {
				return record("bond lcp pair", err)
			}
			continue
		}
		createSpec := e.Spec
		createSpec.Primary = ""
		created := false
		if err := applyBackendStep(b, journal, func() error {
			// refuse-by-default: guards applyConfigPass -- a device that was there before the create is kept
			if err := creator.CreateBond(createSpec); err != nil {
				created = madeUnanswered(err, existed)
				if existed && errors.Is(err, ErrInterfaceExists) {
					return nil
				}
				return err
			}
			created = !existed
			return nil
		}, func() error {
			if !created {
				return nil
			}
			return deleteIfThere(b, e.Name)
		}); err != nil {
			return record("bond "+e.Name+" create", err)
		}
		bondCreated[e.Name] = created
		if err := hostSides.own(e.Name); err != nil {
			return record("bond lcp pair", err)
		}
	}
	for i := range cfg.Bridge {
		e := &cfg.Bridge[i]
		if e.Disable {
			continue
		}
		// Existence is read before the create: a failed create that left
		// a device behind must still fail the apply, and only a device
		// this step made is deleted by the undo.
		existed, existsErr := interfaceExists(b, e.Name)
		if existsErr != nil {
			return record(e.Name+" read", existsErr)
		}
		created := false
		if err := applyBackendStep(b, journal, func() error {
			// refuse-by-default: guards applyConfigPass -- a device that was there before the create is kept
			if err := creator.CreateBridge(e.Name); err != nil {
				created = madeUnanswered(err, existed)
				if !existed {
					return err
				}
				return nil
			}
			created = !existed
			return nil
		}, func() error {
			if !created {
				return nil
			}
			return deleteIfThere(b, e.Name)
		}); err != nil {
			return record("bridge "+e.Name+" create", err)
		}
		// STP is written only when the bridge reports another state. A host
		// bridge ze did not make (docker0) already holds what an absent stp
		// leaf asks for, and the write needs CAP_NET_ADMIN for a change that
		// changes nothing. A state that was not read is written, and the undo
		// puts back only a state that was read.
		stpHeld := BridgeSTPUnreported
		if held := linkFacts(b, e.Name); held != nil {
			stpHeld = held.BridgeSTP
		}
		stpDiffers := stpHeld != BridgeSTPFor(e.STP)
		if stpDiffers && cfg.Backend == vppBackendName && stpHeld == BridgeSTPUnreported {
			stpDiffers = false
		}
		if stpDiffers {
			if err := applyBackendStep(b, journal, func() error {
				return b.BridgeSetSTP(e.Name, e.STP)
			}, func() error {
				if stpHeld == BridgeSTPUnreported {
					return nil
				}
				return b.BridgeSetSTP(e.Name, stpHeld == BridgeSTPOn)
			}); err != nil {
				return record("bridge "+e.Name+" stp", err)
			}
		}
		// The members are enslaved in Phase 2a, not here: a member names
		// another interface, and the map that turns a logical name into a
		// kernel device cannot exist until Phase 1 has created the devices a
		// selector can bind to.
	}

	// Phase 2: Set properties and create VLANs.
	//
	// One interface listing answers every hardware-selector question the rest of
	// this apply asks, so each logical name resolves once and every phase below
	// keys its work by the same kernel device. It is taken HERE rather than at
	// the top because Phase 1 has just created devices, and the reconcile takes
	// its own listing at the same point in its own pass: resolving both against a
	// post-create view is what keeps the two agreeing.
	//
	// A backend that cannot list leaves every ethernet entry unbound: those
	// entries are skipped here, and a later reconcile picks them up. That drops
	// the MTU, MAC, offloads and admin state of every ethernet entry from this
	// apply, so the reason is stated once, HERE, at the level of what it costs.
	// It is the only line that names the real cause, which is why the per-entry
	// loop below stays silent after it.
	//
	// Which level that is depends on the answer, exactly as the reconcile's own
	// listing does (reconcileOnReadyWithJournal). The vpp handshake still being
	// in flight is the designed path and says nothing an operator must act on.
	// Any other failure is one: the ethernet half of the commit did not happen.
	//
	// A listing that VPP did not answer fails the apply, as every other request does.
	infos, listErr := b.ListInterfaces()
	if isMissingAnswer(listErr) {
		return record("list the interfaces", listErr)
	}
	if listErr != nil {
		if errors.Is(listErr, ErrBackendNotReady) {
			log.Debug("iface config: backend not ready, every ethernet binding deferred", "err", listErr)
		} else {
			log.Warn("iface config: interface listing unavailable, every ethernet binding deferred", "err", listErr)
		}
		infos = nil
	}
	if selectorErr := cfg.validateSelectors(infos); selectorErr != nil {
		return record("hardware selector", selectorErr)
	}
	devices := cfg.bindDevices(infos)
	if cameSince(unplaced, devices) {
		if _, err := placeInterfaces(cfg, previous, b, journal); err != nil {
			return record("network instances", err)
		}
	}
	if err := tightenVLANs(cfg, infos, devices, b, journal); err != nil {
		return record("VLAN binding", err)
	}
	previousDevices := previous.bindDevices(infos)
	cfg.rememberPreviousManaged(previous, previousDevices)
	// The name of a VLAN device holds that of its network card, which only the
	// listing gives.
	vlanCreator, creatorErr := cfg.instanceCreator(devices, b)
	if creatorErr != nil {
		return record("network instances", creatorErr)
	}

	// Phase 2a: unified two-step release-before-enslave for bonds and bridges.
	//
	// Step 1 releases every removed member from BOTH previous bonds and
	// previous bridges before any new member is enslaved, so single-commit
	// bond<->bond and bridge<->bond moves never fail with EBUSY (AC-15).
	// Parameter reloads on existing bonds run next (NOSLAVES reloads release
	// members before Step 2a re-enslaves them). Step 2a enslaves bond members
	// (admin-down before LinkSetMaster on kernel, AC-21), then Step 2b
	// enslaves non-VLAN bridge members (allowing a bond as a bridge member,
	// AC-18).
	//
	// A member that is a VLAN unit waits for the Phase 2 loop below, which is
	// what creates its VLAN: enslaving it here named a device that did not
	// exist yet on a fresh apply, and the apply rolled back.
	macTracker.load()
	mtuTracker.load()
	targets := newInterfaceTargets(cfg, devices)
	prevTargets := newInterfaceTargets(previous, previousDevices)
	// At a start only placed tells that an earlier run left an instance.
	var ports portMoves
	if placed || cfg.hasInstances() || previous.hasInstances() {
		ports = newPortMoves(cfg, previous, infos, devices, previousDevices)
	}
	if previous == nil {
		if err := ports.releaseLeft(cfg, infos, devices, b, journal); err != nil {
			return record("network instances", err)
		}
	}
	vlanCreator = hostSides.creator(vlanCreator)
	if err := hostSides.release(previous, devices, previousDevices); err != nil {
		return record("linux side of the interfaces", err)
	}
	releasedBondMembers, stepErrs, deferred, stopped := releaseRemovedAggregatorMembers(cfg, previous, targets, prevTargets, infos, ports.joining, b, journal, record)
	if stopped {
		return stepErrs, deferred
	}
	releasedByReload, stepErrs, deferred, stopped := applyBondReload(cfg, previous, targets, prevTargets, infos, bondCreated, b, journal, record)
	if stopped {
		return stepErrs, deferred
	}
	if stepErrs, deferred, stopped := enslaveBondMembers(cfg, targets, releasedByReload, ports.waiting, infos, macTracker, b, journal, record); stopped {
		return stepErrs, deferred
	}
	if stepErrs, deferred, stopped := enslaveBridgeMembers(cfg, targets, false, nil, b, journal, record); stopped {
		return stepErrs, deferred
	}
	// A VLAN that came out of an instance is there already. The loop below sets
	// up its parent, and the kernel the VLAN with it.
	if len(ports.waiting) > 0 {
		if stepErrs, deferred, stopped := enslaveBridgeMembers(cfg, targets, true, ports.waiting, b, journal, record); stopped {
			return stepErrs, deferred
		}
	}
	// A port that left its bridge or bond above for an instance joins it here,
	// before the loop below sets it up.
	if slices.ContainsFunc(unplaced, func(m unplacedMember) bool { return m.Reason == unplacedPort }) {
		if _, err := placeInterfaces(cfg, previous, b, journal); err != nil {
			return record("network instances", err)
		}
	}
	bondMembers := bondMemberDevices(cfg, targets)
	if stepErrs, deferred, stopped := restoreRemovedMACAddresses(cfg, previous, devices, previousDevices, releasedBondMembers, infos, b, journal, macTracker, record); stopped {
		return stepErrs, deferred
	}
	// A listing that failed says nothing about which devices exist, so the
	// records wait for the next apply.
	if listErr == nil {
		if err := restoreRemovedMTUs(cfg, devices, bondMembers, infos, b, journal, mtuTracker); err != nil {
			return record("restore mtu", err)
		}
	}

	allEntries := allIfaceEntries(cfg)

	// Retire the mirrors the new config no longer asks for, before the loop
	// below installs the ones it does ask for. tc filters are additive, so a
	// changed destination has to be removed rather than overwritten.
	if mirrorErrs := removeStaleMirrors(cfg, previous, devices, previousDevices, b, journal); len(mirrorErrs) > 0 {
		return recordAll("remove stale mirrors", mirrorErrs)
	}

	// Physical (Ethernet) interfaces whose kernel device is absent are skipped,
	// not treated as a fatal error. An appliance must not brick because a
	// configured NIC is missing -- an unplugged cable, a hardware change, or an
	// image built on a host whose interface names differ from the deployment
	// target. bindDevices has already made that judgement for every ethernet
	// entry, over the device its selector names rather than over its logical
	// name, so an entry bound by mac/match to a NIC that has not appeared yet is
	// skipped here exactly as an absent one is. Created interface types
	// (dummy/veth/bridge/tunnel/wireguard/xfrm) are made in Phase 1 and exist by
	// now, so they are NOT skipped; a genuine error on any interface still
	// aborts + rolls back.
	//
	// The skip covers the address reconcile too (Phase 3+4 reads the same
	// bindings), because an entry whose device is absent has nowhere to put its
	// addresses: adding them by the logical name is what failed the whole commit
	// before, and what put them on a same-named stranger when one existed.
	//
	// A listing failure is reported once above instead. Every line below would
	// name a cause that is not the one that happened: a device the backend
	// could not list can be present, and its selector can have an answer.
	if listErr == nil {
		var boundPorts []string
		var absentPorts []AbsentPortSpec
		for i := range cfg.Ethernet {
			e := &cfg.Ethernet[i]
			if e.Disable {
				continue
			}
			if _, bound := deviceFor(devices, e.Name); bound {
				boundPorts = append(boundPorts, e.Name)
				continue
			}
			absentPorts = append(absentPorts, AbsentPortSpec{
				Name:     e.Name,
				OSName:   e.OSName,
				MatchMAC: e.MatchMAC,
			})
			if e.MatchMAC != "" || e.OSName != "" {
				log.Warn("iface config: no present device answers this interface's hardware selector, binding deferred",
					"iface", e.Name, "mac-match", e.MatchMAC, "os-name", e.OSName)
				continue
			}
			log.Warn("iface config: configured interface not present, skipping", "iface", e.Name)
		}
		if hasAbsentTracker {
			absentTracker.SetPortBindingState(boundPorts, absentPorts)
		}
	}
	// Drop unbound ethernet entries from every per-interface phase (property set
	// in Phase 2, admin-up in Phase 2c) so a missing NIC never aborts the apply.
	// Created types (dummy/veth/bridge/tunnel/wireguard/xfrm) are made in Phase 1
	// and are never in devices, so deviceFor answers with their own name.
	kept := allEntries[:0]
	for _, e := range allEntries {
		if _, bound := deviceFor(devices, e.Name); bound {
			kept = append(kept, e)
		}
	}
	allEntries = kept

	previousUnitQoS := indexUnitQoS(previous)
	// Set once a unit this apply configures asks to forward IPv6, for the
	// global switch Phase 2b turns on after every per-device value.
	ipv6Forwarding := false
	for _, e := range allEntries {
		if e.Disable {
			continue
		}
		// The kernel device this entry configures. Every backend call below
		// takes it, never e.Name: the logical name steers the config tree, the
		// device steers the hardware.
		device, _ := deviceFor(devices, e.Name)
		if bondMembers[device] {
			continue
		}
		if e.MTU > 0 {
			oldMTU := 0
			held := linkFacts(b, device)
			if held != nil {
				oldMTU = held.MTU
			}
			// The parent is written only when it holds another MTU, so an
			// unread MTU (0) is written. Its VLANs are read either way: the
			// Phase 2 loop below can still change one, and this step carries
			// every VLAN's undo (applyVLANMTU). Read before the parent
			// changes: lowering it makes Linux cap every VLAN above it, so
			// afterwards the old VLAN MTU is gone.
			parentWrite := oldMTU != e.MTU
			oldVLANMTUs := readVLANMTUs(b, device, e.Units)
			if err := recordOriginalMTUs(mtuTracker, device, held, oldVLANMTUs, e.MTU); err != nil {
				return record(device+" record original mtu", err)
			}
			if err := applyBackendStep(b, journal, func() error {
				if !parentWrite {
					return nil
				}
				return b.SetMTU(device, e.MTU)
			}, func() error {
				if parentWrite {
					if oldMTU <= 0 {
						return nil
					}
					if err := b.SetMTU(device, oldMTU); err != nil {
						return err
					}
				}
				return restoreMTUs(b, oldVLANMTUs)
			}); err != nil {
				var bMtu textbuf.Buffer
				return record(bMtu.Reset().Str(device).Str(" set mtu ").Int(int64(e.MTU)).String(), err)
			}
		}
		if e.MACAddress != "" {
			// Written only when the device holds another address. A MAC
			// that cannot be read is "" here, which matches no configured
			// address, so it is written and the undo has nothing to restore.
			oldMAC, macErr := b.GetMACAddress(device)
			if macErr != nil {
				logUnreadState(device, macErr)
				oldMAC = ""
			}
			if !sameMAC(oldMAC, e.MACAddress) {
				if err := recordOriginalMACBeforeOverride(macTracker, device, permMACFromInfos(infos, device), oldMAC); err != nil {
					return record(device+" record original mac", err)
				}
				if err := applyBackendStep(b, journal, func() error {
					return b.SetMACAddress(device, e.MACAddress)
				}, func() error {
					if oldMAC == "" {
						return nil
					}
					return b.SetMACAddress(device, oldMAC)
				}); err != nil {
					return record(device+" set mac", err)
				}
			}
		}
		applyOffloads(device, e.Offload)
		if hasEnabledVLANUnit(&e) {
			if err := ensureDeviceAdminUp(journal, b, device); err != nil {
				return record(device+" admin up", err)
			}
		}
		for i := range e.Units {
			u := &e.Units[i]
			if u.Disable {
				continue
			}
			if u.VLANID > 0 {
				vlanName := unitOSName(device, u)
				// Existence is read before the create, never after it: a
				// create that fails can leave the device behind (a backend
				// whose cleanup failed too), and a read afterwards would
				// take that leftover for a VLAN an earlier apply made and
				// swallow the error. A VLAN that existed is kept and never
				// deleted by the undo; only one this step made is.
				existed, existsErr := interfaceExists(b, vlanName)
				if existsErr != nil {
					return record(vlanName+" read", existsErr)
				}
				created := false
				if err := applyBackendStep(b, journal, func() error {
					// refuse-by-default: guards applyConfigPass -- a device that was there before the create is kept
					if err := vlanCreator.CreateVLAN(VLANSpec{
						Parent:        device,
						VLANID:        u.VLANID,
						IngressQoSMap: u.IngressQoSMap,
						EgressQoSMap:  u.EgressQoSMap,
					}); err != nil {
						created = madeUnanswered(err, existed)
						if !existed {
							return err
						}
						return nil
					}
					created = !existed
					return nil
				}, func() error {
					if !created {
						return nil
					}
					return deleteIfThere(b, vlanName)
				}); err != nil {
					return record("vlan "+vlanName+" create", err)
				}
				// CreateVLAN programs the maps of a VLAN it creates only. An
				// existing VLAN keeps whatever maps it holds until told, so a
				// reload that changed a profile or an inline map reprograms
				// it here, and the undo writes the previous maps back.
				if !created {
					previousQoS, known := previousUnitQoS[unitQoSKey(e.Name, u.Label)]
					held := linkFacts(b, vlanName)
					if vlanQoSNeedsWrite(held, previousQoS, known, u) {
						// The undo restores the maps the VLAN was read to
						// hold, and the previous config's where they were
						// not read.
						undoQoS := previousQoS
						if heldQoS, read := heldVLANQoS(held); read {
							undoQoS = heldQoS
						}
						if err := applyBackendStep(b, journal, func() error {
							return b.UpdateVLANQoSMap(vlanName, u.IngressQoSMap, u.EgressQoSMap)
						}, func() error {
							return b.UpdateVLANQoSMap(vlanName, undoQoS.ingress, undoQoS.egress)
						}); err != nil {
							return record("vlan "+vlanName+" qos map", err)
						}
					}
				}
				// The schema has no unit mtu leaf, so a VLAN's MTU is its
				// parent's configured one. Neither backend keeps the two in
				// step after creation: Linux leaves an existing VLAN's MTU
				// alone when the parent's rises (it only caps it when the
				// parent's falls), and VPP rewrites a sub-interface only when
				// the parent's link MTU changes, not its protocol MTU alone.
				// A parent with no mtu leaf gives nothing to follow: each
				// backend creates a VLAN at its parent's MTU.
				if e.MTU > 0 {
					if err := applyVLANMTU(journal, b, vlanName, e.MTU); err != nil {
						var bMtu textbuf.Buffer
						return record(bMtu.Reset().Str(vlanName).Str(" set mtu ").Int(int64(e.MTU)).String(), err)
					}
				}
			}
			ipv6Forwarding = ipv6Forwarding || u.forwardsIPv6()
		}
	}

	// Every VLAN is there now. One device can have several units, the loopback too, so the
	// sysctl values are gathered for each device: a value that two of them set is sent once.
	sysctls, previousSysctls := unitsByDevice(cfg, devices), unitsByDevice(previous, previousDevices)
	if err := applyBackendStep(b, journal, func() error {
		applyUnitSysctls(sysctls, previousSysctls)
		return nil
	}, func() error {
		applyUnitSysctls(previousSysctls, sysctls)
		return nil
	}); err != nil {
		return record("sysctl", err)
	}
	undoHost = func() { applyUnitSysctls(previousSysctls, sysctls) }

	// Phase 2 mirrors: install each mirror once the loop above has created
	// every VLAN. A destination may be a VLAN unit of an entry the loop reaches
	// after the mirroring one, and traffic control resolves the destination device when the
	// filter is installed, so a mirror installed inside the loop was refused
	// toward a VLAN that was about to be made. The filters match the loop's:
	// a disabled entry or unit asks for no mirror.
	for _, e := range allEntries {
		if e.Disable {
			continue
		}
		device, _ := deviceFor(devices, e.Name)
		for i := range e.Units {
			u := &e.Units[i]
			if u.Disable {
				continue
			}
			osName := unitOSName(device, u)
			if mirrorErrs := applyMirror(b, osName, *u, targets, journal); len(mirrorErrs) > 0 {
				return recordAll(osName+" mirror", mirrorErrs)
			}
		}
	}

	// Phase 2 bridge members that are VLAN units: the loop above has created
	// their VLANs, so the device each one names now exists.
	if stepErrs, deferred, stopped := enslaveBridgeMembers(cfg, targets, true, nil, b, journal, record); stopped {
		return stepErrs, deferred
	}

	// Every device is there now, and none of the new ones has an address yet.
	if err := placeMembers(cfg, previous, b, journal); err != nil {
		return record("network instances", err)
	}
	if err := ports.raise(cfg, previous, devices, b, journal); err != nil {
		return record("network instances", err)
	}

	applyRFSGlobal(cfg)

	// Phase 2b: Hold the IPv6 forwarding switch for the units that forward.
	if cfg.Loopback != nil {
		for i := range cfg.Loopback.Units {
			u := &cfg.Loopback.Units[i]
			if u.Disable {
				continue
			}
			ipv6Forwarding = ipv6Forwarding || u.forwardsIPv6()
		}
	}
	applyIPv6ForwardingSwitch(ipv6Forwarding)

	// Phase 2b': Replace the IPv6 reverse-path checks. Linux has no IPv6
	// rp_filter sysctl, so the IPv4 path above cannot carry them. The whole
	// set goes to the backend on every apply, so a check whose leaf or
	// interface left the config is removed here. The undo restores the set the
	// previous config asked for, bound to this apply's devices.
	rpf6 := desiredIPv6RPF(cfg, devices)
	if err := applyBackendStep(b, journal, func() error {
		return b.ReplaceIPv6RPF(rpf6)
	}, func() error {
		return b.ReplaceIPv6RPF(desiredIPv6RPF(previous, devices))
	}); err != nil {
		return record("ipv6 rpf-check", err)
	}

	// Phase 2b'': Replace the IPv4 reverse-path checks a backend with its own
	// dataplane enforces. The rp_filter sysctl written above judges only what
	// the Linux kernel forwards, so the whole set also goes to the backend,
	// with the same removal and undo as the IPv6 set.
	rpf4 := desiredIPv4RPF(cfg, devices)
	if err := applyBackendStep(b, journal, func() error {
		return b.ReplaceIPv4RPF(rpf4)
	}, func() error {
		return b.ReplaceIPv4RPF(desiredIPv4RPF(previous, devices))
	}); err != nil {
		return record("ipv4 rpf-check", err)
	}

	// The members left their ports and the VLANs are there, and no address of
	// this apply is: each interface gets its Linux side here.
	if err := hostSides.give(); err != nil {
		return record("linux side of the interfaces", err)
	}

	// Phase 2b''': Replace the set of interfaces that accept labeled frames.
	// The net.mpls.conf.<dev>.input sysctl written above judges only what the
	// Linux kernel receives, so the whole set also goes to the backend, with
	// the same removal and undo as the reverse-path sets.
	mplsInput := desiredMPLSInput(cfg, devices)
	if err := applyBackendStep(b, journal, func() error {
		return b.ReplaceMPLSInput(mplsInput)
	}, func() error {
		return b.ReplaceMPLSInput(desiredMPLSInput(previous, devices))
	}); err != nil {
		return record("mpls input", err)
	}

	// Phase 2c: Bring all non-disabled interfaces administratively UP.
	// Without this, DHCP and other protocols cannot send packets on the
	// interface even if the physical link is connected.
	for _, e := range allEntries {
		if e.Disable {
			continue
		}
		device, _ := deviceFor(devices, e.Name)
		if bondMembers[device] {
			continue
		}
		// The administrative state decides, never the operational one: a
		// bridge with no carrier is administratively up and operationally
		// down, and bringing it up again needs CAP_NET_ADMIN for a change
		// that changes nothing. A device already up gets no step, so the
		// undo cannot bring down what this apply did not bring up. An
		// unread state is written, and only a device read as down is put
		// back down.
		if err := ensureDeviceAdminUp(journal, b, device); err != nil {
			return record(device+" admin up", err)
		}
		// CreateVLAN sets up the VLAN it makes. One that an earlier Ze left can be down. A later
		// apply leaves a VLAN as it is, as portMoves.raise does for one of an instance.
		if previous != nil {
			continue
		}
		for i := range e.Units {
			u := &e.Units[i]
			if u.Disable {
				continue
			}
			if u.VLANID <= 0 {
				continue
			}
			vlanName := unitOSName(device, u)
			if err := ensureDeviceAdminUp(journal, b, vlanName); err != nil {
				return record(vlanName+" admin up", err)
			}
		}
	}

	// Phase 3+4: Reconcile addresses (add missing, remove extra) and prune
	// non-config interfaces. If the backend is not yet ready (vpp handshake
	// still in flight), log + defer: reconcile will re-run once
	// vppevents.EventConnected fires. The additive-only fallback still
	// applies desired addresses so the daemon is usable before vpp comes up.
	reconcileErrs, deferred := reconcileOnReadyWithJournal(cfg, b, journal, previous)
	if deferred {
		log.Debug("iface reconcile deferred, backend not ready")
		addDesiredAddresses(cfg, b, devices)
		if step.missing() != nil {
			return rollbackPartial()
		}
		return errs, false
	}
	if len(reconcileErrs) > 0 {
		errs = append(errs, reconcileErrs...)
		return rollbackPartial()
	}
	// Every step reported success, and one of them can have hidden a missing answer.
	if step.missing() != nil {
		return rollbackPartial()
	}

	hostSides.settle()
	if err := macTracker.commit(); err != nil {
		log.Warn("iface config: could not persist original-mac snapshot", "err", err, "code", codeDoctorIfaceStateUnread)
	}
	if err := mtuTracker.commit(); err != nil {
		log.Warn("iface config: could not persist original-mtu snapshot", "err", err, "code", codeDoctorIfaceStateUnread)
	}
	return errs, false
}

// failsTheApply reports whether err is a real failure, rather than the
// ErrBackendNotReady answer that defers the apply.
func failsTheApply(err error) bool {
	return !errors.Is(err, ErrBackendNotReady)
}

// reconcileOnReady runs Phase 3 (address reconcile), the mirror reconcile, and
// Phase 4 (prune non-config interfaces) for cfg against backend b. It is called from
// applyConfig on every config apply; it is also called from the
// vppevents.EventConnected / EventReconnected handler in register.go so that
// reconciliation deferred at startup (because the vpp backend was not yet
// ready) fires once GoVPP is connected.
//
// Returns (nil, true) when the backend reports iface.ErrBackendNotReady --
// callers can retry later. Returns (errs, false) with any operational
// failures encountered during a normal reconcile.
func reconcileOnReady(cfg *ifaceConfig, b Backend) (errs []error, deferred bool) {
	step := openCommitStep(b)
	defer step.close()
	errs, deferred = reconcileOnReadyWithJournal(cfg, step.backend, nil, nil)
	if step.missing() != nil {
		return step.withMissing(errs), false
	}
	return errs, deferred
}

// reconcileMu serializes reconcileOnReadyWithJournal across its three
// independent trigger paths -- applyConfig (config commits), vppReconcileCh's
// worker (reconcileOnVPPReady, vpp connect/reconnect events), and
// registryReconcileCh's worker (reconcileOnRegistryChange, address_owner.go
// registry changes) -- which otherwise run on different goroutines with no
// other synchronization against the same Backend and the same
// desiredState() (which unconditionally merges the FULL live registry on
// every call, so ANY commit's reconcile independently re-decides every
// registry-owned address too, not just its own YANG diff).
//
// This spec's review weighed two options and picked this one deliberately:
//   - Serialize all three (this option): a config commit can BLOCK for the
//     duration of a concurrent background pass's real kernel I/O. Bounded
//     downside: only a problem if that pass exceeds the plugin's
//     ApplyBudget (commitBudgets), realistically only under a VPP
//     reconnect RPC storm -- rare, and the system is already in a degraded
//     state from the underlying VPP crash when it happens.
//   - Serialize only the two background paths, leave applyConfig
//     unsynchronized (tried first, reverted): an adversarial re-review
//     showed this lets a registry-triggered reconcile (routine plugin
//     enable/disable, NOT rare) race an unrelated commit's own reconcile
//     over the SAME address, both issuing AddAddress/RemoveAddress
//     concurrently; the kernel's second, colliding call returns EEXIST or
//     ENOENT, which reconcileOnReadyWithJournal (below) treats as fatal --
//     rolling back the ENTIRE unrelated commit (Phase 1/2 changes and all)
//     for a reason having nothing to do with what the operator actually
//     changed. Unbounded, deterministic-on-collision downside, and far
//     higher frequency than a VPP reconnect.
//
// Between "a commit occasionally waits a bit longer" and "a commit
// occasionally fails for a reason unrelated to what it changed," the first
// is the better failure mode. The pre-existing race this closes (config
// commits vs. vpp-event reconciles) predates this spec; this spec chooses
// to fix it now because the new registry-change path would otherwise make
// it meaningfully more frequent.
var reconcileMu sync.Mutex

func reconcileOnReadyWithJournal(cfg *ifaceConfig, b Backend, journal *sdk.Journal, previous *ifaceConfig) (errs []error, deferred bool) {
	reconcileMu.Lock()
	defer reconcileMu.Unlock()

	log := loggerPtr.Load()

	currentInfos, err := b.ListInterfaces()
	if err != nil {
		if errors.Is(err, ErrBackendNotReady) {
			return nil, true
		}
		errs = append(errs, fmt.Errorf("list interfaces for reconciliation: %w", err))
		return errs, false
	}

	// Resolve the hardware selectors against THIS listing, so a reconcile
	// triggered long after the commit (vpp connect, an owned-address
	// registration) sees the devices present now rather than the ones present
	// when the config was applied -- a mac/match binding that was deferred then
	// can have appeared since. The previous config resolves against the same
	// listing, so the prune scope below names the devices it actually made.
	devices := cfg.bindDevices(currentInfos)
	previousDevices := previous.bindDevices(currentInfos)
	bondMembers := bondMemberDevices(cfg, newInterfaceTargets(cfg, devices))
	desiredAddrs, managedNames, staleNames := cfg.desiredState(devices)

	record := func(msg string, err error) {
		log.Warn(msg, "err", err)
		errs = append(errs, fmt.Errorf("%s: %w", msg, err))
	}

	currentAddrs := currentAddrLists(currentInfos)

	// The config being replaced names the link-local addresses Ze installed,
	// so dropping one from config still removes it (learnedAddrSet).
	var previousAddrs map[string][]string
	if previous != nil {
		previousAddrs, _, _ = previous.desiredState(previousDevices)
	}
	learnedAddrs := learnedAddrSet(currentInfos, previousAddrs)
	// A leased address (a DHCP lease, address_owner.go) is spared whatever its
	// lifetime: an infinite lease is permanent in the kernel like a static
	// address, so only the registry tells it apart. Read after ListInterfaces,
	// because the client registers before it installs: every lease this
	// listing holds is therefore already in the snapshot. The leased set is
	// never merged into desiredAddrs, so this pass never installs one.
	leasedByDevice := leasedAddressSet()
	for osName, leased := range leasedByDevice {
		if learnedAddrs[osName] == nil {
			learnedAddrs[osName] = make(map[string]bool, len(leased))
		}
		for addr := range leased {
			learnedAddrs[osName][addr] = true
		}
	}
	// On VPP Ze-created interfaces (e.g. bond0/BondEthernet0, dum0/loop0),
	// ListInterfaces keys info.Name by Ze's configured name while Resolve
	// exposes VPP's native name in info.OsName, which lease clients pass to
	// RegisterLeasedAddresses. Project any lease keyed by info.OsName onto
	// info.Name so the remove-extra-addresses pass spares it.
	for i := range currentInfos {
		osName := currentInfos[i].OsName
		name := currentInfos[i].Name
		if osName == "" {
			continue
		}
		if osName == name {
			continue
		}
		leased := leasedByDevice[osName]
		if len(leased) == 0 {
			continue
		}
		if learnedAddrs[name] == nil {
			learnedAddrs[name] = make(map[string]bool, len(leased))
		}
		for addr := range leased {
			learnedAddrs[name][addr] = true
		}
	}

	// Owned-device pass (macvlan): create/re-assert/delete plugin-owned
	// devices from the owned-device registry (device_owner.go) BEFORE the
	// address loops, so a VIP registered on an owned device via the address
	// registry lands on an EXISTING device this same pass (an AddAddress on a
	// missing device fails "not found" and, in the applyConfig path, aborts +
	// rolls back the WHOLE commit). Orphan detection reads the kernel-side
	// IFLA_IFALIAS ownership marker, so it also cleans up crash leftovers with
	// no in-memory history. Fails fast like the address loops.
	owned, ok := reconcileOwnedDevices(b, journal, currentInfos, record)
	if !ok {
		return errs, false
	}
	// The addresses of a device that is not there wait with it.
	for _, name := range owned.leftOut {
		delete(desiredAddrs, name)
	}
	for _, name := range owned.remade {
		delete(currentAddrs, name)
	}

	// Add missing addresses on configured interfaces, in configured order: the
	// first address added becomes the interface's primary (desiredState).
	// Devices go in name order so a pass is the same sequence every time.
	// A member that is not in its network instance gets none and waits for
	// memberKeeper: its address would be one of the default instance.
	stray := cfg.strayMembersFor(b, currentInfos)
	desiredNames := slices.Sorted(maps.Keys(desiredAddrs))
	for _, osName := range desiredNames {
		if bondMembers[osName] {
			continue
		}
		if stray[osName] {
			continue
		}
		current := currentAddrs[osName]
		for _, addr := range desiredAddrs[osName] {
			if slices.Contains(current, addr) {
				continue
			}
			if err := applyBackendStep(b, journal, func() error {
				return b.AddAddress(osName, addr)
			}, func() error {
				return removeAddressIfThere(b, osName, addr)
			}); err != nil {
				record(osName+" add address "+addr, err)
				return errs, false
			}
		}
	}

	// Remove extra addresses on configured interfaces. An address the kernel
	// or a protocol client installed (a DHCP lease, SLAAC, the kernel's IPv6
	// link-local) is not the config's to remove: learnedAddrSet. Removal walks
	// the backend's listing order, so it is deterministic too.
	for _, osName := range desiredNames {
		if bondMembers[osName] {
			continue
		}
		desired := desiredAddrs[osName]
		for _, addr := range currentAddrs[osName] {
			if slices.Contains(desired, addr) {
				continue
			}
			if learnedAddrs[osName][addr] {
				continue
			}
			if previous.sparesAddress(osName, addr) {
				continue
			}
			removed := false
			if err := applyBackendStep(b, journal, func() error {
				var applyErr error
				removed, applyErr = removeAddress(b, osName, addr)
				removed = removed || isMissingAnswer(applyErr)
				return applyErr
			}, func() error {
				if !removed {
					return nil
				}
				return unlessUndone(b.AddAddress(osName, addr),
					func() (bool, error) { return deviceHolds(b, osName, addr) })
			}); err != nil {
				record(osName+" remove stale address "+addr, err)
				return errs, false
			}

			log.Info("iface config: removed stale address", "iface", osName, "addr", addr)
		}
	}

	// Mirror pass: make the dataplane's mirrors equal the ones cfg asks for,
	// read from live state rather than from a delta. It runs HERE, after the
	// devices this config creates exist and before Phase 4 deletes the ones it
	// dropped. A mirror on an interface about to be deleted is therefore still
	// readable and removable. A mirror on a VLAN sub-interface created in this
	// same apply has a device to be installed on.
	//
	// This is also the pass that reaches a reconcile no commit triggered. A vpp
	// connect or a registry change re-decides the mirrors exactly as it
	// re-decides every address.
	if mirrorErrs := reconcileMirrors(cfg, previous, b, devices, previousDevices, journal); len(mirrorErrs) > 0 {
		errs = append(errs, mirrorErrs...)
		return errs, false
	}

	// Phase 4: Delete interfaces Ze owned in the previous config but which are
	// no longer in the current config. Do not adopt/delete arbitrary existing
	// dummy/veth/bridge/tunnel devices just because their link type is manageable.
	currentIfaces := currentIfaceSet(currentInfos)
	removedManaged := removedManagedNames(cfg.previousManaged, managedNames)
	// The far end of a veth is in no list of managed names. A name that it took from an interface
	// of the previous config is not the old device any more, and its delete takes the pair away.
	for name := range cfg.madeDevices(devices) {
		delete(removedManaged, name)
	}
	pruned := pruneOrder(currentIfaces, removedManaged)
	var whole *wholeDevices
	if len(pruned) > 0 && journal != nil {
		// The steps above changed the devices, and their undo runs after the one of a delete.
		infos, err := b.ListInterfaces()
		if err != nil {
			record("list the interfaces before a delete", err)
			return errs, false
		}
		whole = wholeDevicesOf(previous, previousDevices, infos, b)
	}
	for _, name := range pruned {
		linkType := currentIfaces[name]
		removed := false
		if err := applyBackendStep(b, journal, func() error {
			var applyErr error
			removed, applyErr = deleteDevice(b, name)
			removed = removed || isMissingAnswer(applyErr)
			return applyErr
		}, func() error {
			if !removed {
				return nil
			}
			if previous == nil {
				return nil // No config says what the device was.
			}
			_, err := whole.remake(name) // One whose instance is not back comes with it (remakeDeleted).
			return err
		}); err != nil {
			record("delete "+name+" ("+linkType+")", err)
			return errs, false
		}

		log.Info("iface config: deleted interface not in config", "name", name, "type", linkType)
	}

	// They are gone, so a device that somebody makes later with one of these names is not Ze's.
	maps.DeleteFunc(cfg.previousManaged, func(name string, _ bool) bool { return removedManaged[name] })

	// Reached only when every add/remove/delete step above succeeded (each
	// failure path returns early) -- a fully clean pass over desiredAddrs,
	// which included every name in staleNames (this call's own
	// ownedAddresses() snapshot, not a fresh read) as an empty key. Any
	// stale address the registry left behind on exactly these interfaces
	// was therefore just pruned (or there was none). Passing staleNames
	// (not a blanket clear) means a concurrent UnregisterOwnedAddresses
	// call that added a DIFFERENT interface to staleIfaces after this
	// pass's snapshot was taken is never silently discarded here.
	clearStaleIfaces(staleNames)

	return errs, false
}

// applyVLANMTU sets the VLAN sub-interface vlanName to its parent's configured
// mtu. A VLAN already at mtu gets no call. A VLAN whose MTU cannot be read is
// set anyway: the configured value is the answer.
//
// The step records no undo of its own. The parent's MTU step, recorded before
// it, carries the undo for every VLAN of the entry, because the order matters
// and the journal undoes in reverse: the parent's old MTU goes back first,
// then each VLAN's. A VLAN undone first could not rise above a parent still at
// the lowered MTU (Linux answers ERANGE), and a parent undone last would cap
// the VLAN again.
func applyVLANMTU(journal *sdk.Journal, b Backend, vlanName string, mtu int) error {
	oldMTU := 0
	if info, err := b.GetLink(vlanName); err == nil {
		oldMTU = info.MTU
	}
	if oldMTU == mtu {
		return nil
	}
	return applyBackendStep(b, journal, func() error {
		return b.SetMTU(vlanName, mtu)
	}, nil)
}

// heldMTU is one device and the MTU it held before a commit.
type heldMTU struct {
	name  string
	mtu   int
	index int
}

// readVLANMTUs returns the MTU each existing VLAN sub-interface of device
// holds now, for the parent's undo to put back. A VLAN the backend does not
// report does not exist yet: the commit creates it, and the create's own undo
// deletes it, so it has no MTU to restore.
func readVLANMTUs(b Backend, device string, units []unitEntry) []heldMTU {
	var held []heldMTU
	for i := range units {
		u := &units[i]
		if u.Disable {
			continue
		}
		if u.VLANID <= 0 {
			continue
		}
		name := unitOSName(device, u)
		info, err := b.GetLink(name)
		if err != nil {
			continue
		}
		if info.MTU <= 0 {
			continue
		}
		held = append(held, heldMTU{name: name, mtu: info.MTU, index: info.Index})
	}
	return held
}

// restoreMTUs writes back held in order. A VLAN MUST come after its parent, in
// held or in a write the caller made first, so it can rise to its old value. A
// device read to hold its old MTU already gets no write. Every other one is
// attempted, and the failures are returned together.
func restoreMTUs(b Backend, held []heldMTU) error {
	var errs []error
	for _, v := range held {
		if now := linkFacts(b, v.name); now != nil {
			if now.MTU == v.mtu {
				continue
			}
		}
		if err := b.SetMTU(v.name, v.mtu); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// applyBackendStep runs apply on b, and records undo in journal, which can be nil. A
// step that failed records no undo, except one that got no answer: the data plane
// can have made that change, so its undo runs too.
//
// A step that begins after a missing answer sends nothing, so it has nothing to undo.
// The read that hid the answer can have taken a port for a new one that was there
// before the commit, and an undo would take that port away.
func applyBackendStep(b Backend, journal *sdk.Journal, apply, undo func() error) error {
	if journal == nil {
		return apply()
	}
	if undo == nil {
		undo = changeNothing
	}
	view, viewed := b.(CommitView)
	unsent := viewed && view.MissingAnswer() != nil
	err := journal.Record(apply, undo)
	if unsent {
		return err
	}
	if !isMissingAnswer(err) {
		return err
	}
	return errors.Join(err, journal.Record(changeNothing, undo))
}

// reconcileOwnedDevices creates, re-asserts, and deletes plugin-owned devices
// to match the owned-device registries: macvlans (device_owner.go), bridges
// and link records (owned_bridge_link.go). A link is never created here: it is
// made on its owner's request, and a record whose host end is gone is
// forgotten. It also runs alone, under reconcileMu, for an owned-device
// request that answers with the kernel's outcome. It runs inside
// reconcileOnReadyWithJournal BEFORE the address loops so a VIP registered on
// an owned device is applied to an existing device in the same pass.
//
// Desired state comes from the registry; actual state AND ownership come from
// the kernel via the pass's existing ListInterfaces snapshot (InterfaceInfo
// carries the "ze:owned:" IFLA_IFALIAS marker), so reconcile is stateless
// across restarts and crashes -- no staleDevices bookkeeping.
//
// The macvlans that nobody registers go first, before any is made. An owner
// that moves a macvlan to another network card gives both the same MAC address,
// and Linux refuses to bring the second one up while the first is there.
//
// For each registered device: create if absent; if a foreign (non-owned)
// device occupies the name, fail closed (never delete an operator device); if
// an owned macvlan exists but drifted from spec, delete + recreate in this
// same pass (the address loop that follows adds its VIPs again, because the
// outcome names it as remade). Another MTU alone is set in place. An owned
// bridge is re-asserted in place instead (reconcileOwnedBridges). Then the
// orphan scan deletes any aliased bridge or veth that no registration
// or link record names (owner release, crash leftovers) --
// requiring BOTH an owned kind AND the ownership alias so operator devices
// are never touched.
//
// A macvlan whose parent is missing, or that this backend cannot make, is left
// out and does not fail the pass (makeOwnedMacvlan). The outcome names each one that
// does not exist, and the caller MUST add no address to it.
//
// ok is true when every other device step succeeded. On the first failure it
// records via record (which logs + appends to the pass's errs) and answers
// false, matching the address loops' fail-fast + whole-commit-rollback
// contract.
func reconcileOwnedDevices(b Backend, journal *sdk.Journal, currentInfos []InterfaceInfo, record func(string, error)) (outcome ownedOutcome, ok bool) {
	specs, owners := ownedMacvlans()
	log := loggerPtr.Load()

	currentByName := make(map[string]InterfaceInfo, len(currentInfos))
	for i := range currentInfos {
		currentByName[currentInfos[i].Name] = currentInfos[i]
	}

	if !deleteOrphanDevices(b, journal, currentInfos, func(info *InterfaceInfo) (isRegistered, ownedKind bool) {
		_, isRegistered = specs[info.Name]
		return isRegistered, info.Type == zeTypeMacvlan
	}, record) {
		return ownedOutcome{}, false
	}

	// Create or re-assert every registered device.
	for name, spec := range specs {
		desired := spec
		desired.Alias = ownedDeviceAliasPrefix + owners[name]

		cur, exists := currentByName[name]
		if !exists {
			if _, parentThere := currentByName[desired.Parent]; !parentThere {
				logMacvlanLeftOut(desired, "its parent is not there")
				outcome.leftOut = append(outcome.leftOut, name)
				continue
			}
			made, err := makeOwnedMacvlan(b, journal, desired)
			// refuse-by-default: guards applyConfigPass -- record captures the create failure and false stops further owned-device mutation
			if err != nil {
				record("create owned macvlan", fmt.Errorf("%s: %w", name, err))
				return ownedOutcome{}, false
			}
			if !made {
				outcome.leftOut = append(outcome.leftOut, name)
			}
			continue
		}

		// A device already holds the desired name. A non-macvlan kind is a
		// foreign device (operator's) and is never deleted -- fail closed. A
		// macvlan holding a REGISTERED name is ours by construction even if
		// its ownership alias is missing (the kernel ignores IFLA_IFALIAS at
		// LinkAdd, so a crash between create and LinkSetAlias leaves exactly
		// this state -- A-2 fallback): the drift path below adopts and
		// re-marks it via delete + recreate to spec.
		if cur.Type != zeTypeMacvlan {
			record("owned macvlan name conflict", fmt.Errorf("%s: name occupied by a non-owned %s device", name, cur.Type))
			return ownedOutcome{}, false
		}
		if ownedMacvlanMatchesSpec(cur, desired, currentByName) {
			parent, parentThere := currentByName[desired.Parent]
			if !parentThere {
				continue
			}
			there, err := matchMacvlanMTU(b, journal, &cur, &parent)
			if err != nil {
				record("set the MTU of an owned macvlan", fmt.Errorf("%s: %w", name, err))
				return ownedOutcome{}, false
			}
			if !there {
				outcome.leftOut = append(outcome.leftOut, name)
			}
			continue
		}
		// Drift (wrong MAC/parent/mode, or a missing/foreign ownership alias --
		// the adopt + re-mark case): delete + recreate to spec in the same pass.
		log.Warn("iface owned-device: re-asserting drifted macvlan", "name", name, "owner", owners[name])
		// refuse-by-default: guards applyConfigPass -- record captures the delete failure and false stops further owned-device mutation
		if err := applyBackendStep(b, journal, func() error {
			return deleteIfThere(b, name)
		}, nil); err != nil {
			record("delete drifted owned macvlan", fmt.Errorf("%s: %w", name, err))
			return ownedOutcome{}, false
		}
		made, err := makeOwnedMacvlan(b, journal, desired)
		// refuse-by-default: guards applyConfigPass -- record captures the recreate failure and false stops further owned-device mutation
		if err != nil {
			record("recreate drifted owned macvlan", fmt.Errorf("%s: %w", name, err))
			return ownedOutcome{}, false
		}
		if made {
			outcome.remade = append(outcome.remade, name)
		} else {
			outcome.leftOut = append(outcome.leftOut, name)
		}
	}

	// Owned bridges (owned_bridge_link.go): create, re-assert and address
	// every registered bridge, before the orphan scan reads the listing.
	if !reconcileOwnedBridges(b, journal, currentByName, record) {
		return ownedOutcome{}, false
	}
	// A link is never re-made: it died with its namespace, so its record is
	// forgotten. The host ends still recorded are kept by the scan below.
	hostEnds := forgetGoneOwnedLinks(currentByName)
	bridges := ownedBridgeSnapshot()

	// Orphan scan: delete marked bridges and veths that no registration or link
	// record names. The macvlans are done above.
	if !deleteOrphanDevices(b, journal, currentInfos, func(info *InterfaceInfo) (isRegistered, ownedKind bool) {
		if info.Type == zeTypeMacvlan {
			return true, true
		}
		return ownedKindRegistered(info, specs, bridges, hostEnds)
	}, record) {
		return ownedOutcome{}, false
	}

	updateOwnedDeviceGauge()
	clearOwnedDeviceWarnings(currentByName)
	return outcome, true
}

// ownedMacvlanMatchesSpec reports whether an existing owned macvlan (cur, known
// to be kind macvlan with the ownership alias) already matches the desired
// spec, so the drift path is skipped. Compares the ownership alias, the MAC,
// and -- when the parent is currently resolvable -- the parent index. The MTU is
// not compared: matchMacvlanMTU sets it in place. Mode drift IS detected when the backend reports the
// live mode (MacvlanMode); an older binary that predates the mode field reports
// empty, which is treated as "unknown" and does not force a re-create.
func ownedMacvlanMatchesSpec(cur InterfaceInfo, desired MacvlanSpec, currentByName map[string]InterfaceInfo) bool {
	if cur.Alias != desired.Alias {
		return false
	}
	if !macEqual(cur.MAC, desired.MAC) {
		return false
	}
	// A device created in the wrong delivery mode (e.g. by an older binary that
	// only made bridge macvlans) is drift: a consumer that picked private mode
	// (so its own MAC answers ARP) must not silently keep a stale bridge device.
	// Compare only when the backend reported the mode (empty means "unknown", so
	// do not force a needless re-create).
	if cur.MacvlanMode != "" && cur.MacvlanMode != desired.Mode.String() {
		return false
	}
	if parent, ok := currentByName[desired.Parent]; ok {
		if cur.ParentIndex != parent.Index {
			return false
		}
	}
	return true
}

// existingLinkType names the kind of device a read-back found, for an error
// that must say what occupies a name. A backend that reports no error and no
// info is a contract break rather than an empty answer, so it is named as
// unreadable instead of being spelled as an empty string in the message.
func existingLinkType(info *InterfaceInfo) string {
	if info == nil || info.Type == "" {
		return "unreadable"
	}
	return info.Type
}

// heldByLinkType reports whether the device read before a create is of the
// kernel link type the create asked for. A nil read or a kind with no known
// link type is no match, so the caller refuses to keep that device.
func heldByLinkType(held *InterfaceInfo, wantType string, known bool) bool {
	if held == nil {
		return false
	}
	if !known {
		return false
	}
	return held.Type == wantType
}

// interfaceExists answers whether the backend holds a device of that name.
// Only ErrInterfaceNotFound is absence. Any other GetLink failure is a read
// that did not answer, and it is returned: reading it as absent made the
// apply create a present device again and the undo delete one it never made.
func interfaceExists(b Backend, name string) (bool, error) {
	_, err := b.GetLink(name)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, ErrInterfaceNotFound) {
		return false, nil
	}
	return false, fmt.Errorf("cannot read interface %q, so whether it exists is unknown "+
		"(check it with `ze show interface %s`): %w", name, name, err)
}

// recreateManagedInterface rebuilds the device the prune step deleted, as that
// step's undo. cfg is the PREVIOUS config, which is the one that made the
// device, and devices is that config's binding map, so a VLAN is recreated on
// the kernel parent it was made on rather than on a logical name. creator makes
// the device, so that a member of a network instance is in it before it is up. A
// name that cfg makes no device for is an error: nothing was made.
func recreateManagedInterface(cfg *ifaceConfig, devices map[string]string, name string, b Backend, creator DeviceCreator) error {
	if cfg == nil {
		return nil
	}
	for i := range registeredKinds {
		kind := &registeredKinds[i]
		if kind.Recreate == nil {
			continue
		}
		matched, err := kind.Recreate(cfg, devices, name, b, creator)
		if err != nil {
			return err
		}
		if matched {
			return remakeHostSide(cfg, devices, name, b)
		}
	}
	for _, e := range allIfaceEntries(cfg) {
		if e.Disable {
			continue
		}
		device, bound := deviceFor(devices, e.Name)
		if !bound {
			continue
		}
		matched, err := recreateManagedVLAN(device, e.Units, name, creator)
		if err != nil {
			return err
		}
		if matched {
			return remakeHostSide(cfg, devices, name, b)
		}
	}
	return fmt.Errorf("interface %s is not made again: the config before the commit makes no such device", name)
}

// recreateManagedVLAN recreates the VLAN unit of parent whose device is called
// name. parent is the KERNEL device, resolved by the caller, because that is
// what the netdev name was composed from when the VLAN was made. The kernel
// deleted the sysctl values of the VLAN with it, so they are written again.
// matched is false when no unit has that device.
func recreateManagedVLAN(parent string, units []unitEntry, name string, creator DeviceCreator) (matched bool, err error) {
	for i := range units {
		u := &units[i]
		if u.Disable {
			continue
		}
		if u.VLANID <= 0 {
			continue
		}
		if unitOSName(parent, u) != name {
			continue
		}
		if err := creator.CreateVLAN(VLANSpec{
			Parent:        parent,
			VLANID:        u.VLANID,
			IngressQoSMap: u.IngressQoSMap,
			EgressQoSMap:  u.EgressQoSMap,
		}); err != nil {
			return true, err
		}
		applyDeviceSysctls(name, []unitEntry{*u}, nil)
		return true, nil
	}
	return false, nil
}

// addDesiredAddresses adds every configured address without consulting the
// backend for current state. Used as the additive-only fallback when
// reconcileOnReady defers; the full reconcile fires later via
// vppevents.EventConnected.
func addDesiredAddresses(cfg *ifaceConfig, b Backend, devices map[string]string) {
	log := loggerPtr.Load()
	bondMembers := bondMemberDevices(cfg, newInterfaceTargets(cfg, devices))
	desiredAddrs, _, _ := cfg.desiredState(devices)
	// Configured order, as reconcileOnReadyWithJournal installs: the first
	// address added is the interface's primary.
	for _, osName := range slices.Sorted(maps.Keys(desiredAddrs)) {
		if bondMembers[osName] {
			continue
		}
		for _, addr := range desiredAddrs[osName] {
			if err := b.AddAddress(osName, addr); err != nil {
				if isDeferredAddressAddBenign(err) {
					continue
				}
				fix := "ze show interface | limit name " + osName + " | extensive; ze request reload"
				log.Warn("iface config: failed to add configured address during deferred reconcile; address is absent until a later apply succeeds",
					"iface", osName, "addr", addr, "err", err, "fix", fix, "code", codeDoctorIfaceAddressAdd)
				report.RaiseErrorFix(reportSourceIface, codeDoctorIfaceAddressAdd, osName+" "+addr,
					report.FitMessage("Failed to add configured address "+addr+" on interface "+osName+" during deferred reconcile: "+err.Error()),
					fix, map[string]any{reportSourceIface: osName, "addr": addr, reportKeyError: err.Error()})
			}
		}
	}
}

// isDeferredAddressAddBenign reports whether an AddAddress error during the
// additive deferred-reconcile fallback needs no operator warning: either the
// backend is still not ready (full reconcile will run on EventConnected) or
// the address is already installed on the device.
func isDeferredAddressAddBenign(err error) bool {
	if errors.Is(err, ErrBackendNotReady) {
		return true
	}
	if errors.Is(err, syscall.EEXIST) {
		return true
	}
	return errors.Is(err, os.ErrExist)
}

// reconcileOnVPPReady is invoked from the register.go worker when
// vppevents.EventReconnected fires. It reloads the VPP backend via
// LoadBackend to clear stale state (dead GoVPP channel, stale name map, stale
// bridge domains) from the pre-crash instance. A VPP that restarted holds no
// interface Ze made, so the whole config is then applied as at boot
// (oweFullApply). When the same VPP process answers again, everything is still
// there, and the pass does what reconcileOnVPPConnected does.
//
// A commit drives the same backend, so the caller MUST keep commits out while
// this runs (operationMu in runEngine), and MUST call notifyDataplaneRestored
// after it.
//
// Exposed at package level so the register-time handler is easy to test
// without standing up the SDK event loop.
func reconcileOnVPPReady(activeCfg *atomic.Pointer[ifaceConfig]) {
	reconcileOnVPPEvent(activeCfg, true)
}

// reconcileOnVPPConnected is invoked from the register.go worker when
// vppevents.EventConnected fires, and once after the vpp-ready subscription
// when an apply is owed. It runs the apply a not-ready backend deferred
// (applyOwedConfig), or reconcileOnReady when no apply is owed, then releases
// waiting links if the hold is off and signals followers via
// notifyDataplaneRestored. It also retries b.StartMonitor so a monitor
// deferred at startup (backend not ready at OnConfigure time) installs as soon
// as the backend becomes live. No-op when no config has been applied yet, when
// the backend is still unregistered, or when the active backend is not vpp.
//
// It keeps the backend it finds. The first connection of the process leaves
// nothing stale behind, and the backend may already hold the loopbacks this
// connection's first apply made: the vpp backend knows a loopback by the
// name ze gave it only through its own name map, so a fresh instance would
// re-create every loopback on the next apply.
func reconcileOnVPPConnected(activeCfg *atomic.Pointer[ifaceConfig]) {
	reconcileOnVPPConnectedWith(activeCfg, nil)
}

func reconcileOnVPPConnectedWith(activeCfg *atomic.Pointer[ifaceConfig], retry *waitingReleaseRetry) {
	if !reconcileOnVPPEvent(activeCfg, false) {
		return
	}
	_ = releaseWaitingLinks(GetBackend(), retry)
	notifyDataplaneRestored()
}

// dataplaneRestartReporter is implemented by a backend that can tell a VPP that
// restarted from one that only lost the API connection. DataplaneRestarted
// reports whether the VPP connected now is another process than the one the
// backend programmed, and answers true when it cannot tell.
type dataplaneRestartReporter interface {
	DataplaneRestarted() bool
}

// dataplaneRestarted asks the backend that was in use before the reconnect. A
// backend that cannot answer counts as restarted: to apply everything again
// repeats work, and to skip it would leave the interfaces lost.
func dataplaneRestarted(b Backend) bool {
	reporter, ok := b.(dataplaneRestartReporter)
	// refuse-by-default: guards oweFullApply -- true is the refusal: an unknown answer applies the whole config again
	if !ok {
		return true
	}
	return reporter.DataplaneRestarted()
}

// reconcileOnVPPEvent is the body of reconcileOnVPPReady and
// reconcileOnVPPConnected. reloadBackend says whether the event means the
// backend's channel belongs to a vpp instance that is gone. It returns true
// when the VPP interface pass ran (succeeded or failed with a non-deferred
// error), and false when skipped or deferred because the backend is not ready.
func reconcileOnVPPEvent(activeCfg *atomic.Pointer[ifaceConfig], reloadBackend bool) bool {
	log := loggerPtr.Load()
	cfg := activeCfg.Load()
	if cfg == nil {
		return false
	}
	// Guard against firing against a non-vpp backend. A reload that flipped
	// the backend from vpp to kernel would otherwise call the kernel backend's
	// StartMonitor on every EventConnected / EventReconnected, leaking a
	// fresh monitor goroutine per event (the kernel backend's StartMonitor is not
	// idempotent -- see internal/plugins/iface/netlink/monitor_linux.go).
	if cfg.Backend != vppBackendName {
		return false
	}

	// Reload the backend to clear stale state (dead GoVPP channel, stale
	// name map, stale bridge domains) from the pre-crash VPP instance.
	// LoadBackend creates a fresh vppBackendImpl; the old one is closed.
	if reloadBackend {
		// Asked before the reload, which closes the backend that knows.
		if dataplaneRestarted(GetBackend()) {
			dataplaneEpoch.Add(1)
			oweFullApply(cfg)
		}
		stopActiveMonitor()
		if err := LoadBackend(vppBackendName); err != nil {
			log.Warn("iface: reload vpp backend on reconnect", "err", err)
		}
	}

	b := GetBackend()
	if b == nil {
		return false
	}

	// Retry the monitor install if it was deferred at OnConfigure time.
	// StartMonitor is idempotent (a second call after a first success is
	// a no-op), so a call on every vpp event is safe.
	monStarted := true
	if eb := GetEventBus(); eb != nil {
		var monErr error
		for attempt := range 3 {
			monErr = b.StartMonitor(eb)
			if monErr == nil {
				break
			}
			if errors.Is(monErr, ErrBackendNotReady) {
				log.Debug("iface monitor still deferred after vpp event")
				return false
			}
			if attempt < 2 {
				time.Sleep(100 * time.Millisecond)
			}
		}
		if monErr != nil {
			monStarted = false
			log.Warn("iface monitor start on vpp ready", "err", monErr)
		}
	}
	ensureMonitorAfterApply := func() {
		if monStarted {
			return
		}
		if eb := GetEventBus(); eb != nil {
			if retryErr := b.StartMonitor(eb); retryErr != nil {
				log.Warn("iface monitor retry after vpp apply", "code", codeDoctorIfaceVPPRestore, "err", retryErr)
			} else {
				monStarted = true
			}
		}
	}

	// The owed apply is the whole config, its address reconcile included, so
	// it replaces the reconcile rather than preceding it.
	restoring, undoing := restoreIsOwed(), undoIsOwed()
	if errs, owed := applyOwedConfig(b); owed {
		if len(errs) > 0 && undoing && !restoring {
			reportUndoOwed(errors.Join(errs...), undoOwedFix)
			ensureMonitorAfterApply()
			return true
		}
		if len(errs) > 0 && restoring {
			err := errors.Join(errs...)
			log.Error("iface config: vpp restarted and the interface config could not be applied again, so the interfaces ze made are missing from the dataplane",
				"err", err, "code", codeDoctorIfaceVPPRestore, "fix", restoreFix)
			report.RaiseWarningFix(reportSourceIface, codeDoctorIfaceVPPRestore, restoreSubject,
				report.FitMessage("VPP restarted and the interface config could not be applied again, so the interfaces Ze made are missing: "+err.Error()),
				restoreFix)
			ensureMonitorAfterApply()
			return true
		}
		if len(errs) > 0 {
			// The commit that asked for this config already reported
			// success, so this line is the only place the operator learns
			// the dataplane never received it.
			err := errors.Join(errs...)
			log.Warn("iface config: the interface config committed before vpp connected could not be applied, the dataplane still runs the earlier interface config",
				"err", err, "code", codeDoctorIfaceVPPRestore, "fix", restoreFix)
			report.RaiseWarningFix(reportSourceIface, codeDoctorIfaceVPPRestore, restoreSubject,
				report.FitMessage("The interface config committed before VPP connected could not be applied, so the dataplane still runs the earlier one: "+err.Error()),
				restoreFix)
			ensureMonitorAfterApply()
			return true
		}
		if applyIsOwed() {
			log.Debug("iface config: apply still deferred after vpp event")
			return false
		}
		ensureMonitorAfterApply()
		if restoring {
			log.Info("iface config: vpp restarted; the whole interface config is applied again")
			return true
		}
		if undoing {
			log.Info("iface config: vpp connected again, and the interface config from before the refused commit is back")
			return true
		}
		log.Info("iface config: deferred apply performed, vpp connected; interface config applied")
		return true
	}

	// Before the addresses, as in an apply.
	if tb, ok := b.(TableInstanceBackend); ok {
		tb.SetMainTableID(cfg.VPPMainTableID)
		if _, placeErr := placeInterfaces(cfg, nil, b, nil); placeErr != nil {
			if errors.Is(placeErr, ErrBackendNotReady) {
				log.Debug("iface table instances still deferred after vpp event")
				return false
			}
			log.Warn("iface config: vpp connected, and network instance table placement failed",
				"err", placeErr, "code", codeDoctorIfaceVPPRestore, "fix", restoreFix)
			report.RaiseWarningFix(reportSourceIface, codeDoctorIfaceVPPRestore, restoreSubject,
				report.FitMessage("VPP connected, and network instance table placement failed: "+placeErr.Error()),
				restoreFix)
		}
	}
	sidesErr := giveHostSidesOnConnect(cfg, b)
	if errors.Is(sidesErr, ErrBackendNotReady) {
		log.Debug("iface linux sides still deferred after vpp event")
		return false
	}
	if sidesErr == nil {
		clearHostSidesFailure()
	} else {
		log.Warn("iface config: vpp connected, and a dummy or a bond did not get its linux device, so bgp and ssh cannot use its addresses",
			"err", sidesErr, "code", codeDoctorIfaceVPPRestore, "fix", restoreFix)
		report.RaiseWarningFix(reportSourceIface, codeDoctorIfaceVPPRestore, hostSidesSubject,
			report.FitMessage("VPP connected, and a dummy or a bond did not get its Linux device, so BGP and SSH cannot use its addresses: "+sidesErr.Error()),
			restoreFix)
	}
	errs, deferred := reconcileOnReady(cfg, b)
	if deferred {
		log.Debug("iface reconcile still deferred after vpp event")
		return false
	}
	for _, e := range errs {
		log.Warn("iface reconcile on vpp ready", "err", e)
	}
	ensureMonitorAfterApply()
	return true
}

// reconcileOnRegistryChange re-runs address reconciliation after
// address_owner.go's registry changes (RegisterOwnedAddresses /
// UnregisterOwnedAddresses), so a plugin enabling or disabling its service
// sees its addresses applied (or removed) within the same operation instead
// of waiting for an unrelated config commit (design finding B1).
// Unlike reconcileOnVPPReady, this is not gated to any particular backend --
// a registry mutation must reach the kernel regardless of which backend is
// active. No-op when no config has been applied yet or no backend is loaded.
//
// Exposed at package level so the trigger wiring in runEngine is easy to
// test without standing up the SDK event loop.
func reconcileOnRegistryChange(activeCfg *atomic.Pointer[ifaceConfig]) {
	// While an apply is owed, VPP has not yet received activeCfg (its devices
	// may not exist yet). Skipping here avoids futile backend calls and WARN
	// logs; applyOwedConfig merges the live ownedAddresses() snapshot once VPP
	// connects.
	if applyIsOwed() {
		return
	}
	log := loggerPtr.Load()
	cfg := activeCfg.Load()
	if cfg == nil {
		return
	}
	b := GetBackend()
	if b == nil {
		return
	}

	errs, deferred := reconcileOnReady(cfg, b)
	if deferred {
		log.Debug("iface reconcile on registry change deferred, backend not ready")
		return
	}
	recordRegistryReconcileOutcome(errs)
	for _, e := range errs {
		log.Warn("iface reconcile on registry change", "err", e)
	}
	if hasWaitingLinks(b) {
		notifyDataplaneRestored()
	}
}
