// Design: docs/architecture/iface/logical-name-resolution.md -- shared logical-name resolver
// Overview: iface.go -- Binding / LinkEvent value types
// Related: dispatch.go -- GetLink / GetInterface backend dispatch this builds on
// Related: resolve_kernel.go -- ResolveLinuxControl, ResolveLinuxIndex, for callers that program Linux
// Related: package internal/core/iface/events -- monitor event namespace and constants

package iface

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/ze"
)

// resolver maps a logical interface name to a kernel device and serves value
// snapshots (Resolve), a scope-tagged address list (Addresses), and per-name
// link events (Subscribe). It is the single owner of logical-name -> device
// resolution for external consumers; the iface component's own mutation ops
// keep using netlink.Link directly (they need the full link object).
//
// Translation: a logical name maps to its OS device via the os-name selector
// (config os-name leaf, defaulting to the name itself). The forward map
// (logical -> os) drives Resolve/Addresses; the reverse map (os -> logical)
// lets a kernel-name monitor event reach the logical name(s) bound to it.
//
// Caching: Resolve results are cached by logical name. The cached ifindex is a
// hint -- any create/up/down monitor event for the device drops the entry, so
// the next Resolve re-reads the kernel and a deleted device never returns a
// stale ifindex (RTM_DELLINK arrives as a down event, monitor_linux.go).
// cachedBinding pairs a resolved Binding with the activeBackendGeneration that
// produced it so a concurrent LoadBackend or CloseBackend can never serve a
// stale binding from an earlier backend.
type cachedBinding struct {
	binding    Binding
	generation uint64
}

type resolver struct {
	mu    sync.Mutex
	cache map[string]cachedBinding
	// changes counts the link events and selector changes that can make a
	// binding stale. resolveCaptured reads the device outside mu and compares
	// the count before it caches, so an event in between is never lost.
	changes   uint64
	subs      map[string]map[int]chan LinkEvent
	nextSubID int
	osNames   map[string]string   // logical -> os (only entries that override)
	logicalOf map[string][]string // os -> logical names bound to it
	// permMACs maps a logical name to the normalized MAC its mac/match selector
	// binds to. Empty when no mac/match selector is configured, which is the
	// common case. A reverse map (MAC -> logical names) sat beside it until
	// 2026-08-22, to answer "which names select THIS device" from a device's
	// MAC. Nothing asks that any more: reading a device's MAC inside a link
	// event handler meant a backend call on the monitor's read loop, and
	// logicalsForLocked reaches the same names without it.
	permMACs map[string]string
	// units maps each VLAN unit of a selector-bound ethernet entry, by its
	// <entry>.<vlan-id> name, to its parent and VLAN id (selectedUnitMap).
	// Such a unit resolves as <parent's device>.<vlan-id>, never by its
	// literal name.
	units map[string]resolverUnit
	// boundOS records the kernel device each logical name last resolved to. It
	// outlives a cache invalidation so a down/delete event for a device whose
	// MAC can no longer be read still reaches the mac/match binding it backed.
	boundOS map[string]string
	bound   bool
	unsub   []func()
}

var globalResolver = &resolver{
	cache: make(map[string]cachedBinding),
	subs:  make(map[string]map[int]chan LinkEvent),
}

// Resolve returns a value Binding for the logical interface name. The name is
// translated to its OS device via the os-name selector, then resolved against
// the active backend. Returns an error if no backend is loaded or the device
// is absent. The result is cached until a monitor link event invalidates it.
func Resolve(name string) (Binding, error) { return globalResolver.resolve(name) }

// CheckResolvable verifies that the logical interface name resolves against
// the active backend without returning an untyped interface index.
func CheckResolvable(name string) error {
	_, _, _, _, err := globalResolver.resolveCaptured(name)
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNoBackendLoaded) {
		return fmt.Errorf("interface %q: no interface backend loaded; add an `interface { backend ... }` stanza so a route next-hop interface can be resolved: %w", name, err)
	}
	return fmt.Errorf("interface %q: %w", name, err)
}

// ResolveVPPIndex returns the VPP sw_if_index of the logical interface name, for
// a caller programming a path into the VPP FIB.
//
// It resolves atomically through ResolveForBackend("vpp", name) and extracts
// the index via Binding.VPPIndex so there is no TOCTOU window across backend
// swaps and invalid indices (including 0 for local0 and ^uint32(0)) are
// refused.
func ResolveVPPIndex(name string) (uint32, error) {
	binding, err := ResolveForBackend(vppBackendName, name)
	if err != nil {
		if errors.Is(err, errBackendMismatch) {
			return 0, fmt.Errorf("interface %q needs the vpp iface backend: %w", name, err)
		}
		return 0, fmt.Errorf("interface %q: %w", name, err)
	}
	idx, err := binding.VPPIndex()
	if err != nil {
		return 0, err
	}
	return idx, nil
}

// Addresses returns the IP addresses of the logical interface, each tagged with
// Family and LinkLocal so a consumer can split v4 / v6-link-local / v6-global
// without re-parsing. The logical name is translated via the os-name selector
// first. Returns an error if no backend is loaded or the device is absent.
func Addresses(name string) ([]AddrInfo, error) { return globalResolver.addresses(name) }

// AddressState is one backend read of a logical interface: its addresses,
// classified as Addresses classifies them, and the operational state the
// backend reported in the same call (InterfaceInfo.State, LinkStateUp or
// LinkStateDown from the kernel and VPP backends).
//
// The two are not one instant. The kernel backend reads the link
// (RTM_GETLINK) and then the addresses (RTM_GETADDR), so State can predate the
// address read: a device set down between the two reads up with its addresses
// already gone. A consumer that needs the link state at or after the address
// read takes a second read and uses its State.
//
// DADReported is InterfaceInfo.DADReported of the same read: false means the
// addresses carry no DAD outcome, so a reader MUST NOT take an address
// without Tentative or DADFailed as unique.
type AddressState struct {
	Addresses   []AddrInfo
	State       string
	DADReported bool
	// AdminState is the administrative state, AdminStateUnreported when the
	// backend did not read it.
	AdminState AdminState
}

// ErrAddressesNotReported is the ReadAddressState error of a backend that does
// not read a device's addresses (InterfaceInfo.AddressesRead false). The
// device's addresses are unknown, not absent.
var ErrAddressesNotReported = errors.New("the active iface backend does not report interface addresses")

// ReadAddressState reads the logical interface's addresses and its
// operational state in one backend call. The logical name is translated as
// Addresses translates it. Returns an error if no backend is loaded, the
// device is absent, or the addresses were not read: wrapping
// ErrAddressesNotReported when the backend does not report them.
func ReadAddressState(name string) (AddressState, error) {
	info, err := globalResolver.osDeviceFor(name, GetInterface)
	if err != nil {
		return AddressState{}, err
	}
	if !info.AddressesRead {
		return AddressState{}, fmt.Errorf("interface %q: %w", name, ErrAddressesNotReported)
	}
	return AddressState{
		Addresses:   classifyAddresses(info.Addresses),
		State:       info.State,
		DADReported: info.DADReported,
		AdminState:  info.AdminState,
	}, nil
}

// Subscribe registers for link events on the logical name and returns a
// buffered channel plus a cancel func. The channel receives appeared/up/down
// events even for an interface that does not exist yet (it fires when the
// device appears).
//
// A subscriber that falls behind loses the OLDEST events buffered for it, never
// the newest, so the state the interface ENDED in always arrives (sendLatest).
// A consumer MAY therefore hold state across events; it MUST NOT assume it saw
// every transition. Each loss is counted in ze_interface_events_total, with
// about="link" and result="resolver-dropped".
//
// The caller MUST call cancel. It removes the subscription and closes the
// channel; it leaks no goroutine because event fan-out is synchronous in the
// monitor handler.
func Subscribe(name string) (<-chan LinkEvent, func()) { return globalResolver.subscribe(name) }

func (r *resolver) resolve(name string) (Binding, error) {
	_, _, b, _, err := r.resolveCaptured(name)
	return b, err
}

// resolveCaptured atomically captures the active backend, its registered name,
// and its generation, resolves name through the generation-stamped cache (or
// through the captured backend on a miss), and verifies the generation did not
// change before caching or returning.
func (r *resolver) resolveCaptured(name string) (Backend, string, Binding, uint64, error) {
	backend, backendName, generation, err := captureActiveBackend()
	if err != nil {
		return nil, "", Binding{}, 0, err
	}

	r.mu.Lock()
	if entry, ok := r.cache[name]; ok {
		if entry.generation == generation {
			if entry.binding.backend == backendName {
				r.mu.Unlock()
				return backend, backendName, entry.binding, generation, nil
			}
		}
		delete(r.cache, name)
	}
	changes := r.changes
	r.mu.Unlock()

	// A Binding holds no address, so the link read answers it: an address
	// dump that fails or churns past its retries cannot make a present
	// device unresolvable (Backend.GetLink).
	info, err := r.selectedDeviceFor(name, backend.GetLink, backend.ListInterfaces)
	if err != nil {
		return nil, "", Binding{}, 0, err
	}
	if info == nil {
		return nil, "", Binding{}, 0, fmt.Errorf("iface: backend %q returned no link readback for %q", backendName, name)
	}
	b := bindingFromInfo(name, info.OsName, backendName, info)

	backendsMu.Lock()
	if activeBackendGeneration != generation {
		backendsMu.Unlock()
		return nil, "", Binding{}, 0, fmt.Errorf("iface: backend %q changed while resolving %q; retry after interface reload completes", backendName, name)
	}
	r.publish(name, cachedBinding{binding: b, generation: generation}, changes)
	backendsMu.Unlock()
	return backend, backendName, b, generation, nil
}

// publish caches entry for name and records the device it is bound to. changes
// is r.changes from before the device was read. When it moved, a link event or
// a selector change came during the read and entry can be older than it, so
// entry is not cached and the next Resolve reads the device again. The device
// is still recorded, so its down event reaches name, unless a later read
// already cached a newer binding.
func (r *resolver) publish(name string, entry cachedBinding, changes uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	current := r.changes == changes
	if !current {
		if _, newer := r.cache[name]; newer {
			return
		}
	}
	if entry.binding.OsName != "" {
		if r.boundOS == nil {
			r.boundOS = make(map[string]string)
		}
		r.boundOS[name] = entry.binding.OsName
	}
	if current {
		r.cache[name] = entry
	}
}

const addrFamilyIPv6 = "ipv6"

// readLinuxControlLinkLocals reads IPv6 link-local addresses directly from the
// Linux control-plane device so callers using Addresses() on non-kernel backends
// (such as VPP LCP TAPs, whose auto-generated fe80:: VPP's IPAddressDump
// omits) still see the interface's link-local source. Overridden in unit tests.
var readLinuxControlLinkLocals = defaultLinuxControlLinkLocals

func hasIPv6LinkLocal(addrs []AddrInfo) bool {
	for i := range addrs {
		if addrs[i].LinkLocal {
			return true
		}
	}
	return false
}

func defaultLinuxControlLinkLocals(index int) ([]AddrInfo, error) {
	ifi, err := net.InterfaceByIndex(index)
	if err != nil {
		return nil, err
	}
	rawAddrs, err := ifi.Addrs()
	if err != nil {
		return nil, err
	}
	var out []AddrInfo
	for _, a := range rawAddrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		addr, ok := netip.AddrFromSlice(ipNet.IP)
		if !ok {
			continue
		}
		addr = addr.Unmap()
		if !addr.Is6() {
			continue
		}
		if !addr.IsLinkLocalUnicast() {
			continue
		}
		ones, _ := ipNet.Mask.Size()
		out = append(out, AddrInfo{
			Address:      addr.String(),
			PrefixLength: ones,
			Family:       addrFamilyIPv6,
			LinkLocal:    true,
		})
	}
	return out, nil
}

// supplementLinuxControlLinkLocals returns any IPv6 link-local addresses found
// on backend's Linux control device for infoIndex. Non-kernel backends (such as
// VPP before LCP TAPs settle or with LCP disabled) still report valid IPv4 and
// global IPv6 addresses, so absent or unreadable Linux control devices yield
// nil here rather than failing resolver.addresses while link-local callers stay
// pending until LCP appears.
func supplementLinuxControlLinkLocals(backend Backend, infoIndex int) []AddrInfo {
	cb, ok := backend.(LinuxControlBackend)
	// refuse-by-default: guards resolver.addresses -- non-kernel backends without LinuxControlBackend still serve data-plane addresses intact.
	if !ok {
		return nil
	}
	dev, err := cb.LinuxControlDevice(infoIndex)
	// refuse-by-default: guards resolver.addresses -- LCP disabled or not settled yet leaves data-plane addresses intact.
	if err != nil {
		return nil
	}
	if dev.Index <= 0 {
		return nil
	}
	extra, err := readLinuxControlLinkLocals(dev.Index)
	// refuse-by-default: guards resolver.addresses -- unreadable Linux control device leaves data-plane addresses intact.
	if err != nil {
		return nil
	}
	return extra
}

func (r *resolver) addresses(name string) ([]AddrInfo, error) {
	backend, backendName, generation, err := captureActiveBackend()
	if err != nil {
		return nil, err
	}
	info, err := r.selectedDeviceFor(name, backend.GetInterface, backend.ListInterfaces)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, fmt.Errorf("iface: backend %q returned no interface readback for %q", backendName, name)
	}
	if backendGenerationChanged(generation) {
		return nil, fmt.Errorf("iface: backend %q changed while reading addresses for %q; retry after interface reload completes", backendName, name)
	}
	r.recordBinding(name, info.OsName)
	addrs := classifyAddresses(info.Addresses)
	if backendName == kernelBackendName {
		return addrs, nil
	}
	if hasIPv6LinkLocal(addrs) {
		return addrs, nil
	}
	extra := supplementLinuxControlLinkLocals(backend, info.Index)
	if len(extra) == 0 {
		return addrs, nil
	}
	return append(addrs, extra...), nil
}

// osDeviceFor resolves a logical name to its kernel device InterfaceInfo. The
// mac/match selector wins when set: the resolver scans every interface and
// binds to the one carrying the configured hardware MAC (matchByMACFrom). Without a
// MAC selector the os-name selector (or the logical name itself) is looked up
// directly through read: GetLink for a caller that needs only link facts,
// GetInterface for one that needs the addresses. On success it records the
// resolved kernel device so a later down event for it can reach this logical
// name. The backend call runs outside the lock; only the small map
// reads/writes are locked.
func (r *resolver) osDeviceFor(name string, read func(string) (*InterfaceInfo, error)) (*InterfaceInfo, error) {
	info, err := r.selectedDeviceFor(name, read, ListInterfaces)
	if err != nil {
		return nil, err
	}
	r.recordBinding(name, info.OsName)
	return info, nil
}

// selectedDeviceFor applies the shared selectors through the supplied link
// and population readers. It neither caches nor publishes a learned binding:
// an exact-backend caller first checks that its captured generation survived.
func (r *resolver) selectedDeviceFor(name string, read func(string) (*InterfaceInfo, error),
	list func() ([]InterfaceInfo, error)) (*InterfaceInfo, error) {
	r.mu.Lock()
	wantMAC := r.permMACs[name]
	osn := r.osNames[name]
	unit, isUnit := r.units[name]
	r.mu.Unlock()

	if isUnit {
		return r.unitDeviceFor(name, unit, read, list)
	}
	if wantMAC != "" {
		return r.matchByMACFrom(name, wantMAC, list)
	}

	osName := osn
	if osName == "" {
		osName = name
	}
	return read(osName)
}

// unitDeviceFor resolves a VLAN unit of a selector-bound entry: the parent is
// resolved through its own selector, and the unit is the device
// <parent device>.<vlan-id>, which is how the apply names it (unitOSName). The
// recursion is one level deep: a parent is an ethernet entry, and
// selectedUnitMap never keys an entry's name, so a parent is never a unit.
func (r *resolver) unitDeviceFor(name string, unit resolverUnit, read func(string) (*InterfaceInfo, error),
	list func() ([]InterfaceInfo, error)) (*InterfaceInfo, error) {
	parent, err := r.selectedDeviceFor(unit.parent, read, list)
	if err != nil {
		return nil, fmt.Errorf("iface: VLAN %q: its parent %q resolves to no device: %w", name, unit.parent, err)
	}
	if parent.OsName == "" {
		return nil, fmt.Errorf("iface: VLAN %q: its parent %q resolved to a device with no name", name, unit.parent)
	}
	var device textbuf.Buffer
	return read(device.Str(parent.OsName).Byte('.').Int(int64(unit.vlanID)).String())
}

// matchByMACFrom returns the interface whose hardware MAC equals want. It matches
// the permanent (factory) MAC when the device reports one -- so the binding
// survives an operational MAC override on a real NIC -- and falls back to the
// current MAC for the virtual kinds that report no permanent address
// (deviceMatchMAC, shared with the config-apply path through devicesWithMAC).
//
// Several matching devices is refused rather than resolved. Nothing
// distinguishes the candidates, so picking one -- by lowest ifindex or by any
// other rule -- is a guess about which physical port a caller's addresses,
// routes and admin state reach.
func (r *resolver) matchByMACFrom(name, want string, list func() ([]InterfaceInfo, error)) (*InterfaceInfo, error) {
	target := normalizeMAC(want)
	infos, err := list()
	if err != nil {
		return nil, err
	}
	matched := devicesWithMAC(infos, want)
	switch len(matched) {
	case 0:
		// The interface list was read and holds no such device: that is absence, so
		// the answer wraps the one sentinel that says so (ErrInterfaceNotFound).
		return nil, fmt.Errorf("iface: no device with MAC %s for logical interface %q (%w)", target, name, ErrInterfaceNotFound)
	case 1:
		info := infos[matched[0]]
		return &info, nil
	default:
		names := make([]string, 0, len(matched))
		for _, idx := range matched {
			names = append(names, infos[idx].Name)
		}
		slices.Sort(names)
		return nil, fmt.Errorf("iface: MAC %s for logical interface %q is carried by %d devices (%s); %w",
			target, name, len(names), strings.Join(names, ", "), errIfaceSelectorAmbiguous)
	}
}

// errIfaceSelectorAmbiguous marks a mac/match selector that several devices
// carry, so a caller can tell a selector to correct from a failed read.
var errIfaceSelectorAmbiguous = errors.New("a hardware MAC selects at most one device")

// deviceMatchMAC returns the MAC the resolver matches a device on: its permanent
// (factory) address when present, else its current address.
func deviceMatchMAC(info *InterfaceInfo) string {
	if info.PermanentMAC != "" {
		return info.PermanentMAC
	}
	return info.MAC
}

// normalizeMAC canonicalizes a MAC string for comparison (lower-case,
// colon-separated) via net.ParseMAC. An empty string stays empty; an
// unparseable value falls back to a trimmed lower-case copy so a garbage
// selector never collides with a real address by coincidence.
func normalizeMAC(s string) string {
	if s == "" {
		return ""
	}
	if hw, err := net.ParseMAC(s); err == nil {
		return hw.String()
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// recordBinding remembers the kernel device a logical name currently resolves
// to. The reverse lookup (boundOS) lets a down/delete event for that device
// reach the logical name even after GetInterface can no longer report its MAC
// (the device is gone) -- the only way a deferred-then-bound mac/match selector
// learns it lost its device.
func (r *resolver) recordBinding(name, osDevice string) {
	if osDevice == "" {
		return
	}
	r.mu.Lock()
	if r.boundOS == nil {
		r.boundOS = make(map[string]string)
	}
	r.boundOS[name] = osDevice
	r.mu.Unlock()
}

// bindingFromInfo builds a value Binding from an InterfaceInfo resolved for the
// given logical name, OS device name, and backend name.
func bindingFromInfo(logical, osName, backend string, info *InterfaceInfo) Binding {
	return Binding{
		ifindex: info.Index,
		logical: logical,
		backend: backend,
		OsName:  osName,
		Alias:   info.Alias,
		OperMAC: info.MAC,
		PermMAC: info.PermanentMAC,
		MTU:     info.MTU,
		State:   info.State,
	}
}

// classifyAddresses returns a copy of addrs with LinkLocal set per the IPv6
// fe80::/10 rule. IPv4 is never link-local-classified. Pure and backend-free
// so the scope split is host-testable.
func classifyAddresses(addrs []AddrInfo) []AddrInfo {
	if len(addrs) == 0 {
		return nil
	}
	out := make([]AddrInfo, len(addrs))
	for i := range addrs {
		out[i] = addrs[i]
		if ip, err := netip.ParseAddr(addrs[i].Address); err == nil {
			out[i].LinkLocal = ip.Is6() && ip.IsLinkLocalUnicast()
		}
	}
	return out
}

func (r *resolver) subscribe(name string) (<-chan LinkEvent, func()) {
	ch := make(chan LinkEvent, 8)
	r.mu.Lock()
	if r.subs[name] == nil {
		r.subs[name] = make(map[int]chan LinkEvent)
	}
	id := r.nextSubID
	r.nextSubID++
	r.subs[name][id] = ch
	r.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			r.mu.Lock()
			if m, ok := r.subs[name]; ok {
				if c, ok := m[id]; ok {
					delete(m, id)
					close(c)
				}
				if len(m) == 0 {
					delete(r.subs, name)
				}
			}
			r.mu.Unlock()
		})
	}
	return ch, cancel
}

// onLinkEvent invalidates the cache for every logical name bound to kernelName
// and fans the event out to each one's subscribers.
//
// It does NO I/O. It runs on the netlink monitor's read loop, because
// EmitEngineEvent (internal/component/plugin/server/engine_event.go) calls a
// subscriber synchronously on the emitter's goroutine, and pkg/ze/eventbus.go
// states that such a handler "MUST NOT block on I/O". A backend call here stops
// the loop, and the kernel-side subscription queue overflows behind it, one
// layer further from anything that can report it.
//
// Sends are non-blocking and performed under the lock (cancel holds the same
// lock when it closes a channel, so there is no send-on-closed race). A full
// channel loses its OLDEST event rather than this one, and COUNTS the loss, so
// a subscriber that falls behind is late and never stranded. sendLatest says
// why that direction is the load-bearing one.
//
// A rename keeps the index, and its event has the new name alone. A binding of that index
// under another name is of before the rename, so it goes too. It goes before the names are
// listed: a mac/match name whose device was renamed then gets the event.
func (r *resolver) onLinkEvent(kernelName string, kind LinkEventKind, index int) {
	backendsMu.Lock()
	backendName, generation := activeBackendName, activeBackendGeneration
	backendsMu.Unlock()

	r.mu.Lock()
	defer r.mu.Unlock()

	r.changes++
	for logical, entry := range r.cache {
		if entry.generation != generation {
			delete(r.cache, logical)
			continue
		}
		if entry.binding.ifindex != index {
			continue
		}
		if entry.binding.OsName != kernelName {
			delete(r.cache, logical)
		}
	}
	for _, logical := range r.logicalsForLocked(kernelName, kind != LinkDown) {
		delete(r.cache, logical)
		ev := LinkEvent{Name: logical, Kind: kind, Index: index, backend: backendName}
		for _, c := range r.subs[logical] {
			if sendLatest(c, ev) {
				countLinkEventByName(logical, linkResolverDropped)
				loggerPtr.Load().Warn("iface resolver: subscriber channel full, discarded the oldest event",
					"interface", logical, "kind", string(kind))
			}
		}
	}
}

// sendLatest delivers ev to c, discarding the OLDEST buffered event when c is
// full so the state an interface ENDED in always reaches the subscriber. It
// reports whether an event was discarded, which the caller counts and logs.
//
// The direction is the whole point. A bare non-blocking send discards the
// NEWEST, and that is unrecoverable for a consumer that accumulates rather than
// recomputes. Sender.onLinkEvent (internal/plugins/iface/ra/sender_linux.go)
// records a down in state.linkDown, and its timer branch returns without
// rearming while that flag is set, so the next up event is the only thing that
// can restart router advertisements. Lose that one event and the interface
// stops advertising for the life of the process. Three consumers do re-attempt
// on a timer (30s for the IS-IS, OSPF and OSPFv3 rescans, 5s for the LDP
// discovery retry) and VRRP recomputes readiness on every wake-up, but a
// guarantee that holds for every subscriber is what a per-consumer audit cannot
// keep: the audit that said this drop was safe counted five subscribers when
// the tree held six.
//
// No channel operation here blocks, because the caller runs on the netlink monitor's
// read loop. The receive is non-blocking because a consumer can empty
// c between the send above it and it. The second send is non-blocking so a
// second sender, added later, cannot stall that loop either; today the caller
// holds r.mu and there is none, so it always succeeds.
//
// The caller MUST hold r.mu: cancel takes the same lock when it closes c, so
// there is no send-on-closed race.
func sendLatest(c chan LinkEvent, ev LinkEvent) bool {
	select {
	case c <- ev:
		return false
	default: // c is full; make room below rather than discarding ev
	}
	select {
	case <-c:
	default: // a consumer emptied c since the send above, so there is room
	}
	select {
	case c <- ev:
	default: // unreachable under r.mu; the caller still counts and logs the loss
	}
	return true
}

// hasSelector reports whether the logical name carries a hardware selector --
// an os-name alias or a mac/match binding. It is what separates "this name IS
// its kernel device" from "this name was bound to other hardware", which is the
// difference between a failed resolution that may fall back to the name and one
// that must not (ResolveDevice in dispatch.go).
func (r *resolver) hasSelector(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.permMACs[name]; ok {
		return true
	}
	if _, ok := r.units[name]; ok {
		return true
	}
	_, ok := r.osNames[name]
	return ok
}

// logicalsForLocked returns every logical name a monitor event for kernelName
// must reach: kernelName itself (the default identity mapping), names whose
// os-name selector points at it, names whose mac/match binding last resolved to
// it (so a down event invalidates them even though the device's MAC is no
// longer readable), and -- when the device is appearing or coming up -- every
// mac/match name that does not currently know its device.
//
// That last set is how a freshly appeared device reaches a binding it was never
// bound to. It is deliberately a SUPERSET of the names whose selector matches
// this device's MAC, because knowing which ones match means reading the MAC,
// and the only way to read it here is a backend call on the monitor's read
// loop, which pkg/ze/eventbus.go forbids a subscriber to make. Every consumer
// answers a link event by re-resolving, so the extra names cost one Resolve
// each and reach the same answer.
//
// The set is empty in the steady state and stays small: a mac/match name leaves
// it as soon as it resolves, because a successful Resolve caches its binding,
// and it re-enters only when an event for its own device invalidates that
// cache. A name with no mac/match selector is never in it.
//
// Caller holds r.mu.
func (r *resolver) logicalsForLocked(kernelName string, appearing bool) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(ln string) {
		if _, ok := seen[ln]; ok {
			return
		}
		seen[ln] = struct{}{}
		out = append(out, ln)
	}
	add(kernelName)
	for _, ln := range r.logicalOf[kernelName] {
		add(ln)
	}
	for ln, dev := range r.boundOS {
		if dev == kernelName {
			add(ln)
		}
	}
	if appearing {
		for ln := range r.permMACs {
			if _, known := r.cache[ln]; !known {
				add(ln)
			}
		}
		// A VLAN unit of a mac/match parent is in the same position: its
		// device's name depends on which device the parent bound to, which
		// this loop cannot read, so every unit that does not know its device
		// is woken. A unit of an os-name parent is also reached exactly
		// through logicalOf, which setMapping fills for it.
		for ln := range r.units {
			if _, known := r.cache[ln]; !known {
				add(ln)
			}
		}
	}
	return out
}

// setMapping publishes the logical<->os-name and logical<->match-MAC selector
// maps, and the VLAN units of selector-bound entries (selectedUnitMap), after a
// config apply, and drops the per-name cache and the learned binding of each name
// whose selector changed. The match-MAC values are normalized
// once here so the hot lookups compare canonical forms.
func (r *resolver) setMapping(logicalToOS, logicalToMAC map[string]string, units map[string]resolverUnit) {
	rev := make(map[string][]string, len(logicalToOS))
	for ln, osn := range logicalToOS {
		rev[osn] = append(rev[osn], ln)
	}
	// A unit of an os-name parent has a fixed kernel name, so its events
	// reach it through the same reverse map as its parent's.
	for ln, unit := range units {
		osn, aliased := logicalToOS[unit.parent]
		if !aliased {
			continue
		}
		var device textbuf.Buffer
		kernel := device.Str(osn).Byte('.').Int(int64(unit.vlanID)).String()
		rev[kernel] = append(rev[kernel], ln)
	}
	macs := make(map[string]string, len(logicalToMAC))
	for ln, mac := range logicalToMAC {
		n := normalizeMAC(mac)
		if n == "" {
			continue
		}
		macs[ln] = n
	}
	r.mu.Lock()
	// A name whose selector stays keeps the device that it was bound to. Nobody has to ask for
	// it after a commit, a refused one above all, and the down event of that device would reach
	// nobody then. When another device answers the selector by now, the name can also get a
	// down event of the old one. A reader that resolves again at each event is right after it.
	// The sender of router advertisements remembers a down until the next up event.
	bound := make(map[string]string, len(macs)+len(logicalToOS)+len(units))
	for ln, device := range r.boundOS {
		if macs[ln] == "" && logicalToOS[ln] == "" && units[ln] == (resolverUnit{}) {
			continue // No selector: the name is its own device, and its events reach it.
		}
		if macs[ln] == r.permMACs[ln] && logicalToOS[ln] == r.osNames[ln] && units[ln] == r.units[ln] {
			bound[ln] = device
		}
	}
	r.osNames = logicalToOS
	r.logicalOf = rev
	r.permMACs = macs
	r.units = units
	r.changes++
	r.cache = make(map[string]cachedBinding)
	r.boundOS = bound
	r.mu.Unlock()
}

// bindEvents subscribes the resolver to the iface monitor's link events so it
// can invalidate its cache and drive Subscribe consumers. Called once by the
// iface component when the event bus is available; idempotent.
func (r *resolver) bindEvents(eb ze.EventBus) {
	if eb == nil {
		return
	}
	r.mu.Lock()
	if r.bound {
		r.mu.Unlock()
		return
	}
	r.bound = true
	r.mu.Unlock()

	sub := func(eventType string, kind LinkEventKind) func() {
		return eb.Subscribe(ifaceevents.Namespace, eventType, func(p any) {
			if name, idx, ok := decodeLinkEvent(p); ok {
				r.onLinkEvent(name, kind, idx)
			}
		})
	}
	u1 := sub(ifaceevents.EventCreated, LinkAppeared)
	u2 := sub(ifaceevents.EventUp, LinkUp)
	u3 := sub(ifaceevents.EventDown, LinkDown)

	r.mu.Lock()
	r.unsub = append(r.unsub, u1, u2, u3)
	r.mu.Unlock()
}

// decodeLinkEvent extracts the interface name and index from a monitor event
// payload. The monitor emits the payload as a JSON string (monitor_linux.go
// emit); both the link and state payload shapes carry name + index.
func decodeLinkEvent(p any) (string, int, bool) {
	s, ok := p.(string)
	if !ok {
		return "", 0, false
	}
	var sp struct {
		Name  string `json:"name"`
		Index int    `json:"index"`
	}
	if err := json.Unmarshal([]byte(s), &sp); err != nil || sp.Name == "" {
		return "", 0, false
	}
	return sp.Name, sp.Index, true
}

// resolverUnit is one VLAN unit the shared resolver binds through its parent:
// the logical name of the ethernet entry that declares it, and its VLAN id.
type resolverUnit struct {
	parent string
	vlanID int
}

// selectedUnitMap returns every VLAN unit of an ethernet entry that carries a
// selector (mac/match, or an os-name other than its own name), keyed by the
// unit's <entry>.<vlan-id> name, the form the configured-interface reference
// accepts. Such a unit's kernel device is named after the device its parent's
// selector chose, so the literal name reaches whatever else carries it. A unit
// of an entry with no selector is omitted: its literal name IS its device. A
// key that is itself an ethernet entry's name is omitted too, because the entry
// is a direct declaration (interfaceTargets.unitNamed), which also keeps a
// parent from ever being a unit key.
func (c *ifaceConfig) selectedUnitMap() map[string]resolverUnit {
	if c == nil {
		return nil
	}
	entries := make(map[string]struct{}, len(c.Ethernet))
	for i := range c.Ethernet {
		entries[c.Ethernet[i].Name] = struct{}{}
	}
	out := make(map[string]resolverUnit)
	for i := range c.Ethernet {
		e := &c.Ethernet[i]
		if e.MatchMAC == "" && (e.OSName == "" || e.OSName == e.Name) {
			continue
		}
		for j := range e.Units {
			u := &e.Units[j]
			if u.VLANID <= 0 {
				continue
			}
			name := unitOSName(e.Name, u)
			if _, isEntry := entries[name]; isEntry {
				continue
			}
			out[name] = resolverUnit{parent: e.Name, vlanID: u.VLANID}
		}
	}
	return out
}

// setResolverConfig publishes the iface config's selectors (os-name, mac/match
// and the VLAN units of the entries that carry one) to the shared resolver, and the
// config itself as runningConfig. Called from the iface component's config-apply path.
func setResolverConfig(cfg *ifaceConfig) {
	runningConfig.Store(cfg)
	globalResolver.setMapping(cfg.osNameMap(), cfg.permMACMap(), cfg.selectedUnitMap())
}

// bindResolverEvents wires the shared resolver to the event bus. Called from
// the iface component's config-apply path once a bus is available.
func bindResolverEvents(eb ze.EventBus) {
	globalResolver.bindEvents(eb)
}
