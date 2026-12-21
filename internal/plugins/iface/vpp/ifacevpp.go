// Design: docs/research/vpp-deployment-reference.md -- VPP interface management via GoVPP
// Detail: naming.go -- ze name to VPP SwIfIndex bidirectional map
// Detail: query.go -- ListInterfaces, GetInterface, Get/SetMACAddress
// Detail: monitor.go -- interface event delivery via WantInterfaceEvents
// Detail: fib.go -- ListKernelRoutes via ip_route_v2_dump
// Detail: neighbor.go -- ListNeighbors via ip_neighbor_dump
// Detail: mtu.go -- SetMTU through the hardware link and protocol MTUs
//
// ifacevpp implements iface.Backend for VPP via GoVPP binary API.
// Registered via iface.RegisterBackend("vpp", factory) in init().
// All Backend methods translate to GoVPP API calls.
package ifacevpp

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"
	"sync/atomic"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/l2"
	"go.fd.io/govpp/binapi/qos"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// allSwIfIndex is the VPP sentinel meaning "match every interface". Passed to
// sw_interface_clear_stats to clear counters on every interface in one call
// (binapi field is a uint32 cast of ~0, matching the same convention used by
// sw_interface_dump in query.go).
const allSwIfIndex = interface_types.InterfaceIndex(^uint32(0))

// nextBridgeDomainID is an auto-incrementing bridge domain ID counter.
var nextBridgeDomainID atomic.Uint32

// loggerPtr is the package-level logger, disabled by default.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	nextBridgeDomainID.Store(1) // BD 0 is reserved
	loggerPtr.Store(slogutil.DiscardLogger())
}

// vppBackendImpl implements iface.Backend using GoVPP.
//
// Channel acquisition is lazy. newVPPBackend does NOT dial VPP: the iface
// component loads backends during its OnConfigure phase, which can run
// before the vpp component finishes its GoVPP handshake. Eager dialing
// there would fail with "govpp: not connected" and poison the whole iface
// configuration. ensureChannel acquires the channel on the first method
// call that needs it, at which point vpp has had time to connect.
type vppBackendImpl struct {
	// chMu guards ch and chReady.
	chMu sync.Mutex
	// qosMu serializes UpdateVLANQoSMap, whose egress-map update and mark
	// request are two requests (R-17). Taken after resolveIndex.
	qosMu    sync.Mutex
	ch       api.Channel
	chReady  bool // ch acquired (may be nil in tests that inject directly)
	populate sync.Once

	names         *nameMap
	bridgeDomains map[string]uint32 // bridge name -> BD ID (separate from SwIfIndex space)

	// delMu guards deleters. Tunnels, VXLAN, WireGuard, and LCP pairs each
	// need a kind-specific VPP delete message (there is no generic
	// "delete interface" in VPP). Each Create* method records a closure that
	// performs the matching teardown; DeleteInterface looks the name up here
	// before falling back to the loopback/sub-interface delete path.
	delMu    sync.Mutex
	deleters map[string]func() error // ze name -> kind-specific delete

	// monMu guards mon; the pointer is only mutated under the lock.
	monMu sync.Mutex
	mon   *monitor
	// addressMu serializes monitor seeding with complete address API changes,
	// including publication. It MUST be acquired before monMu.
	addressMu sync.Mutex

	// mirMu guards mirrors. VPP's sw_interface_span_enable_disable delete
	// path is keyed on the (from, to, is_l2) triple, but RemoveMirror only
	// receives the source name. mirrors records, per source ze name, the set
	// of destination ze name -> is_l2 SPAN entries installed by SetupMirror
	// so RemoveMirror can replay each with state DISABLED. The destination is
	// held as a NAME, never as a SwIfIndex: a recreated interface keeps its
	// name and takes a new index, so a stored index would disable SPAN on a
	// dead one. names is the only resolver, and RemoveMirror reads it fresh.
	// Lazily initialized.
	mirMu   sync.Mutex
	mirrors map[string]map[string]bool

	// wgMu guards wgPeers. VPP's wireguard peer set is reconciled by
	// wireguard_peer_add / wireguard_peer_remove keyed on the peer_index VPP
	// returns at add time. ConfigureWireguardDevice applies the whole spec
	// (ReplacePeers semantics), so it must remove the peers it previously
	// installed before adding the new set; wgPeers records those indices per
	// ze interface name. Lazily initialized.
	wgMu    sync.Mutex
	wgPeers map[string][]uint32

	// lcpMu guards lcpHosts. Each SetupLCPPair records the host TAP name it
	// created for a ze interface so RemoveLCPPair (and DeleteInterface) can
	// replay the lcp_itf_pair_add_del delete, and so a duplicate host name is
	// rejected before it collides in VPP. Lazily initialized.
	lcpMu    sync.Mutex
	lcpHosts map[string]string // ze interface name -> host TAP name
}

// recordDeleter registers a kind-specific teardown closure for a created
// netdev. Lazily initializes the map so tests that construct vppBackendImpl
// directly (without newVPPBackend) still work.
func (b *vppBackendImpl) recordDeleter(name string, fn func() error) {
	b.delMu.Lock()
	if b.deleters == nil {
		b.deleters = make(map[string]func() error)
	}
	b.deleters[name] = fn
	b.delMu.Unlock()
}

// takeDeleter removes and returns the teardown closure for name, if any.
func (b *vppBackendImpl) takeDeleter(name string) (func() error, bool) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	fn, ok := b.deleters[name]
	if ok {
		delete(b.deleters, name)
	}
	return fn, ok
}

// getActiveConnector returns the VPP connector. Tests override this to
// inject connector state (nil, disconnected, or a ready mock).
var getActiveConnector = func() vppConnector {
	c := vppcomp.GetActiveConnector()
	if c == nil {
		return nil
	}
	return c
}

// getActiveStatsProvider returns the VPP stats reader. Tests override this
// to inject a fake stats provider.
var getActiveStatsProvider = vppcomp.GetActiveStatsProvider

// vppConnector is the subset of vppcomp.Connector ifacevpp depends on,
// isolated so tests can supply fakes.
type vppConnector interface {
	IsConnected() bool
	NewChannel() (api.Channel, error)
}

func newVPPBackend() (iface.Backend, error) {
	// Do NOT acquire the GoVPP channel yet -- see the comment on
	// vppBackendImpl. ensureChannel handles first-use acquisition.
	return &vppBackendImpl{
		names:         newNameMap(),
		bridgeDomains: make(map[string]uint32),
		deleters:      make(map[string]func() error),
	}, nil
}

// ensureChannel acquires the GoVPP channel on first use and seeds the name
// map. When the vpp component has not finished its handshake the call returns
// iface.ErrBackendNotReady without caching, so a later call (triggered by
// vppevents.EventConnected) can retry. Tests that inject a channel directly
// (ch set before first call) short-circuit the connector lookup.
func (b *vppBackendImpl) ensureChannel() error {
	b.chMu.Lock()
	if b.chReady {
		b.chMu.Unlock()
		b.populateOnce()
		return nil
	}
	// Test-injected channel: just mark ready.
	if b.ch != nil {
		b.chReady = true
		b.chMu.Unlock()
		b.populateOnce()
		return nil
	}
	b.chMu.Unlock()

	// Not ready? Return sentinel WITHOUT caching so the next call retries.
	// "Not ready" spans two cases: no connector registered yet (vpp plugin
	// not yet in OnStarted) and connector registered but GoVPP handshake
	// still in flight.
	connector := getActiveConnector()
	if connector == nil || !connector.IsConnected() {
		return fmt.Errorf("ifacevpp: VPP connector not ready: %w", iface.ErrBackendNotReady)
	}

	ch, err := connector.NewChannel()
	if err != nil {
		return fmt.Errorf("ifacevpp: GoVPP channel: %w", err)
	}

	b.chMu.Lock()
	// Another goroutine may have won the race while we were dialing.
	if b.chReady {
		b.chMu.Unlock()
		ch.Close()
	} else {
		b.ch = ch
		b.chReady = true
		b.chMu.Unlock()
	}

	b.populateOnce()
	return nil
}

// populateOnce seeds the name map exactly once after the channel is live.
// Failure is not fatal: a fresh VPP instance with no DPDK interfaces reports
// zero entries and CreateDummy / CreateVLAN add their own names.
func (b *vppBackendImpl) populateOnce() {
	b.populate.Do(func() {
		if err := b.populateNameMap(); err != nil {
			loggerPtr.Load().Warn("ifacevpp: populate name map", "err", err)
		}
	})
}

// errNotSupported returns a descriptive error for operations not available on VPP.
func errNotSupported(method string) error {
	return fmt.Errorf("ifacevpp: %s not supported on VPP backend", method)
}

// resolveIndex looks up the VPP SwIfIndex for a ze interface name. It also
// acts as the lazy-channel tripwire for every method that resolves a name
// before calling VPP: if the channel is not yet up, operations fail fast
// with a clear error instead of deref-ing a nil channel.
func (b *vppBackendImpl) resolveIndex(name string) (interface_types.InterfaceIndex, error) {
	if err := b.ensureChannel(); err != nil {
		return 0, err
	}
	if idx, ok := b.names.lookupIndex(name); ok {
		return interface_types.InterfaceIndex(idx), nil
	}
	if idx, ok := b.names.lookupNativeIndex(name); ok {
		return interface_types.InterfaceIndex(idx), nil
	}
	return 0, fmt.Errorf("ifacevpp: unknown interface %q", name)
}

// resolveBridgeDomain looks up the VPP bridge domain ID for a bridge name.
func (b *vppBackendImpl) resolveBridgeDomain(name string) (uint32, error) {
	if err := b.ensureChannel(); err != nil {
		return 0, err
	}
	bdID, ok := b.bridgeDomains[name]
	if !ok {
		return 0, fmt.Errorf("ifacevpp: unknown bridge domain %q", name)
	}
	return bdID, nil
}

// --- Interface lifecycle ---

func (b *vppBackendImpl) CreateDummy(name string) error {
	if err := b.ensureChannel(); err != nil {
		return err
	}
	// create_loopback carries a MAC and nothing else: VPP allocates a fresh
	// interface and a fresh SwIfIndex for every call, whatever the name the
	// operator gave it. applyConfig calls this for each dummy entry on each
	// apply, so sending it again would leave the loopback the last apply made
	// in the dataplane, holding its addresses and its bridge port, with no ze
	// name pointing at it. Keep that interface and issue nothing.
	if _, exists := b.names.lookupIndex(name); exists {
		return fmt.Errorf("ifacevpp: loopback %q: %w", name, iface.ErrInterfaceExists)
	}
	req := &interfaces.CreateLoopback{}
	reply := &interfaces.CreateLoopbackReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: CreateLoopback: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: CreateLoopback retval=%d", reply.Retval)
	}
	b.names.Add(name, uint32(reply.SwIfIndex), name)
	b.emitCreated(name, iface.TypeDummy, reply.SwIfIndex)
	return nil
}

func (b *vppBackendImpl) CreateVeth(_, _ string) error {
	return errNotSupported("CreateVeth (VPP uses memif/TAP, not veth)")
}

func (b *vppBackendImpl) CreateBridge(name string) error {
	if err := b.ensureChannel(); err != nil {
		return err
	}
	bdID := nextBridgeDomainID.Add(1) - 1
	req := &l2.BridgeDomainAddDelV2{
		BdID:    bdID,
		IsAdd:   true,
		Flood:   true,
		UuFlood: true,
		Forward: true,
		Learn:   true,
		BdTag:   name,
	}
	reply := &l2.BridgeDomainAddDelV2Reply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: BridgeDomainAddDelV2: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: BridgeDomainAddDelV2 retval=%d", reply.Retval)
	}
	b.bridgeDomains[name] = bdID
	return nil
}

// CreateMacvlanDevice is rejected on the VPP backend: plugin-owned macvlan
// devices are a kernel-backend mechanism, and VPP has its own dataplane model
// for owned devices that is not yet wired. Per ai/rules/protocol.md this
// fails closed with an actionable error rather than silently approximating the
// device on the kernel backend. (VPP-native support for this mechanism is tracked
// separately, out of this pass.)
func (b *vppBackendImpl) CreateMacvlanDevice(spec iface.MacvlanSpec) error {
	return fmt.Errorf("ifacevpp: CreateMacvlanDevice(%q) not supported on VPP backend (owned macvlan devices require the kernel backend; VPP-native support is tracked separately)", spec.Name)
}

// CreateOwnedBridge is refused on the VPP backend: an owned bridge is a kernel
// bridge device carrying the owner's mark in its link alias, and a VPP bridge
// domain has neither the device nor the alias the orphan scan reads. Exact or
// refuse (ai/rules/protocol.md): no bridge domain stands in for it.
func (b *vppBackendImpl) CreateOwnedBridge(spec iface.OwnedBridgeSpec) error {
	return errOwnedDeviceRefused("bridge", spec.Name, "a VPP bridge domain carries no owner mark the interface component can read back")
}

// CreateOwnedLink is refused on the VPP backend: VPP has no veth pair and no
// network namespace to create a peer end in.
func (b *vppBackendImpl) CreateOwnedLink(spec iface.OwnedLinkSpec) error {
	return errOwnedDeviceRefused("link", spec.HostEnd, "VPP has no veth pair and cannot put a link's peer end in a network namespace")
}

// errOwnedDeviceRefused names the owned device the VPP backend cannot make,
// why, and the backend leaf that makes it possible.
func errOwnedDeviceRefused(kind, name, why string) error {
	return fmt.Errorf("ifacevpp: owned %s %q not supported on VPP backend: %s; set interface backend kernel to use owned %ss", kind, name, why, kind)
}

func (b *vppBackendImpl) CreateVLAN(spec iface.VLANSpec) error {
	if spec.VLANID < 1 || spec.VLANID > 4094 {
		return fmt.Errorf("ifacevpp: VLAN ID %d out of range (1-4094)", spec.VLANID)
	}
	for pcp, prio := range spec.IngressQoSMap {
		if pcp != prio {
			return fmt.Errorf("ifacevpp: ingress qos map pcp %d -> priority %d: VPP only supports identity mapping", pcp, prio)
		}
	}
	parentIdx, err := b.resolveIndex(spec.Parent)
	if err != nil {
		return err
	}
	req := &interfaces.CreateVlanSubif{
		SwIfIndex: parentIdx,
		VlanID:    uint32(spec.VLANID),
	}
	var bSub textbuf.Buffer
	subName := bSub.Reset().Str(spec.Parent).Byte('.').Int(int64(spec.VLANID)).String()
	reply := &interfaces.CreateVlanSubifReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		var refused api.VPPApiError
		if errors.As(err, &refused) && refused == api.VLAN_ALREADY_EXISTS {
			if adoptErr := b.adoptVLANMTU(parentIdx, subName); adoptErr != nil {
				return errors.Join(fmt.Errorf("ifacevpp: CreateVlanSubif: %w", err), adoptErr)
			}
		}
		return fmt.Errorf("ifacevpp: CreateVlanSubif: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: CreateVlanSubif retval=%d", reply.Retval)
	}
	subIdx := reply.SwIfIndex
	b.names.Add(subName, uint32(subIdx), subName)
	if err := b.inheritParentMTU(parentIdx, subIdx); err != nil {
		// The caller reads a failed create whose interface exists as one that
		// already existed, so a sub-interface left behind here would keep the
		// MTU VPP reads as 9000 with nothing recorded to remove it.
		return errors.Join(fmt.Errorf("ifacevpp: %s mtu: %w", subName, err), b.DeleteInterface(subName))
	}

	if len(spec.IngressQoSMap) > 0 || len(spec.EgressQoSMap) > 0 {
		if err := b.enableVLANQoS(subIdx, spec); err != nil {
			// Deleted for the reason the MTU step above deletes it: left
			// behind, the existing interface would turn the failed create
			// into a green commit with the QoS maps not applied.
			return errors.Join(fmt.Errorf("ifacevpp: %s qos: %w", subName, err), b.DeleteInterface(subName))
		}
	}
	b.emitCreated(subName, "vlan", subIdx)
	return nil
}

// UpdateVLANQoSMap installs exactly the given maps on the sub-interface
// (iface.Backend contract). Ingress must be identity (VPP qos-record copies
// PCP verbatim), so only egress is programmed: a non-empty map writes a whole
// 256-entry row, an omitted priority at PCP 0, and enables the mark; an empty
// or nil map disables the mark. Safe for concurrent use: the two requests of
// one call run under qosMu, so the installed maps are those of the call that
// returned last.
func (b *vppBackendImpl) UpdateVLANQoSMap(ifaceName string, ingress, egress map[uint32]uint32) error {
	for pcp, prio := range ingress {
		if pcp != prio {
			return fmt.Errorf("ifacevpp: UpdateVLANQoSMap %q: ingress pcp %d -> priority %d: VPP only supports identity mapping", ifaceName, pcp, prio)
		}
	}
	subIdx, err := b.resolveIndex(ifaceName)
	if err != nil {
		return fmt.Errorf("ifacevpp: UpdateVLANQoSMap %q: %w", ifaceName, err)
	}
	// Taken after resolveIndex, which can reach the lazy channel setup under
	// chMu, so chMu is never nested inside qosMu.
	b.qosMu.Lock()
	defer b.qosMu.Unlock()
	if len(egress) == 0 {
		return b.disableVLANQoSMark(ifaceName, subIdx)
	}
	mapID := uint32(subIdx)
	row := qos.QosEgressMapRow{Outputs: make([]byte, 256)}
	for prio, pcp := range egress {
		if prio < 256 && pcp < 256 {
			row.Outputs[prio] = byte(pcp)
		}
	}
	var emap qos.QosEgressMap
	emap.ID = mapID
	emap.Rows[qos.QOS_API_SOURCE_VLAN] = row

	emReply := &qos.QosEgressMapUpdateReply{}
	if err := b.ch.SendRequest(&qos.QosEgressMapUpdate{
		Map: emap,
	}).ReceiveReply(emReply); err != nil {
		return fmt.Errorf("ifacevpp: UpdateVLANQoSMap %q egress-map: %w", ifaceName, err)
	}
	if emReply.Retval != 0 {
		return fmt.Errorf("ifacevpp: UpdateVLANQoSMap %q egress-map retval=%d", ifaceName, emReply.Retval)
	}

	markReply := &qos.QosMarkEnableDisableReply{}
	if err := b.ch.SendRequest(&qos.QosMarkEnableDisable{
		Mark: qos.QosMark{
			SwIfIndex:    uint32(subIdx),
			MapID:        mapID,
			OutputSource: qos.QOS_API_SOURCE_VLAN,
		},
		Enable: true,
	}).ReceiveReply(markReply); err != nil {
		return fmt.Errorf("ifacevpp: UpdateVLANQoSMap %q mark: %w", ifaceName, err)
	}
	if markReply.Retval != 0 {
		return fmt.Errorf("ifacevpp: UpdateVLANQoSMap %q mark retval=%d", ifaceName, markReply.Retval)
	}
	return nil
}

// disableVLANQoSMark removes the egress mark from a sub-interface, which
// leaves no egress map applied. A sub-interface with no mark enabled is
// already in that state. VPP's qos_mark_disable (src/vnet/qos/qos_mark.c)
// answers it with one of two codes: NO_MATCHING_INTERFACE when the index is
// past the per-source config vector, VALUE_EXIST when the index has no map.
// Both are accepted; any other nonzero retval fails the call. GoVPP's
// channel ReceiveReply returns a nonzero Retval as an api.VPPApiError
// (core/channel.go), so the code is read from that error. The caller MUST
// hold qosMu.
func (b *vppBackendImpl) disableVLANQoSMark(ifaceName string, subIdx interface_types.InterfaceIndex) error {
	markReply := &qos.QosMarkEnableDisableReply{}
	err := b.ch.SendRequest(&qos.QosMarkEnableDisable{
		Mark: qos.QosMark{
			SwIfIndex:    uint32(subIdx),
			OutputSource: qos.QOS_API_SOURCE_VLAN,
		},
		Enable: false,
	}).ReceiveReply(markReply)
	var refused api.VPPApiError
	if errors.As(err, &refused) && qosMarkAlreadyDisabled(refused) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("ifacevpp: UpdateVLANQoSMap %q mark disable: %w", ifaceName, err)
	}
	if retval := api.VPPApiError(markReply.Retval); retval != 0 && !qosMarkAlreadyDisabled(retval) {
		return fmt.Errorf("ifacevpp: UpdateVLANQoSMap %q mark disable retval=%d", ifaceName, markReply.Retval)
	}
	return nil
}

// qosMarkAlreadyDisabled reports whether VPP refused a mark disable because
// no mark was enabled on the index.
func qosMarkAlreadyDisabled(code api.VPPApiError) bool {
	// A predicate over VPP's open retval set: only these two refusals mean no
	// mark is enabled, and every other code stays a real failure (false).
	//exhaustive:ignore
	switch code {
	case api.NO_MATCHING_INTERFACE: // index past the config vector: no mark was ever enabled
		return true
	case api.VALUE_EXIST: // no map on this index: the mark is already disabled
		return true
	}
	return false
}

// enableVLANQoS wires VPP's QoS record + egress-map + mark pipeline on a
// VLAN sub-interface. "qos record" copies the ingress PCP verbatim into
// internal QoS bits (identity only). The egress map translates internal
// QoS values to transmitted PCP via the VLAN source row.
func (b *vppBackendImpl) enableVLANQoS(subIdx interface_types.InterfaceIndex, spec iface.VLANSpec) error {
	recReply := &qos.QosRecordEnableDisableReply{}
	if err := b.ch.SendRequest(&qos.QosRecordEnableDisable{
		Record: qos.QosRecord{
			SwIfIndex:   subIdx,
			InputSource: qos.QOS_API_SOURCE_VLAN,
		},
		Enable: true,
	}).ReceiveReply(recReply); err != nil {
		return fmt.Errorf("qos record enable: %w", err)
	}
	if recReply.Retval != 0 {
		return fmt.Errorf("qos record enable retval=%d", recReply.Retval)
	}

	if len(spec.EgressQoSMap) > 0 {
		mapID := uint32(subIdx)
		row := qos.QosEgressMapRow{Outputs: make([]byte, 256)}
		for prio, pcp := range spec.EgressQoSMap {
			if prio < 256 && pcp < 256 {
				row.Outputs[prio] = byte(pcp)
			}
		}
		var emap qos.QosEgressMap
		emap.ID = mapID
		emap.Rows[qos.QOS_API_SOURCE_VLAN] = row

		emReply := &qos.QosEgressMapUpdateReply{}
		if err := b.ch.SendRequest(&qos.QosEgressMapUpdate{
			Map: emap,
		}).ReceiveReply(emReply); err != nil {
			return fmt.Errorf("qos egress-map update: %w", err)
		}
		if emReply.Retval != 0 {
			return fmt.Errorf("qos egress-map update retval=%d", emReply.Retval)
		}

		markReply := &qos.QosMarkEnableDisableReply{}
		if err := b.ch.SendRequest(&qos.QosMarkEnableDisable{
			Mark: qos.QosMark{
				SwIfIndex:    uint32(subIdx),
				MapID:        mapID,
				OutputSource: qos.QOS_API_SOURCE_VLAN,
			},
			Enable: true,
		}).ReceiveReply(markReply); err != nil {
			return fmt.Errorf("qos mark enable: %w", err)
		}
		if markReply.Retval != 0 {
			return fmt.Errorf("qos mark enable retval=%d", markReply.Retval)
		}
	}
	return nil
}

func (b *vppBackendImpl) CreateXFRM(_ iface.XFRMSpec) error {
	return errNotSupported("CreateXFRM (XFRM interfaces are Linux kernel only)")
}

func (b *vppBackendImpl) GetXFRMInfo(_ string) (iface.XFRMInfo, error) {
	return iface.XFRMInfo{}, errNotSupported("GetXFRMInfo (XFRM interfaces are Linux kernel only)")
}

// CreateWireguardDevice, ConfigureWireguardDevice, and GetWireguardDevice are
// implemented in wireguard.go via the VPP wireguard plugin binary API.

func (b *vppBackendImpl) DeleteInterface(name string) error {
	// Remove any LCP shadow first, while the interface is still resolvable:
	// the pair references the sw_if_index, so it must go before the interface
	// itself. RemoveLCPPair is a no-op when no pair was recorded.
	if err := b.RemoveLCPPair(name); err != nil {
		return err
	}
	// Kind-specific teardown (tunnel, VXLAN, WireGuard, LCP) recorded at
	// create time takes precedence: VPP has no generic delete-interface, so
	// each netdev family is torn down with its own message.
	if fn, ok := b.takeDeleter(name); ok {
		if err := b.ensureChannel(); err != nil {
			return err
		}
		if err := fn(); err != nil {
			return err
		}
		b.names.Remove(name)
		return nil
	}
	idx, err := b.resolveIndex(name)
	if err != nil {
		return err
	}
	// Try DeleteLoopback first (works for loopbacks).
	req := &interfaces.DeleteLoopback{SwIfIndex: idx}
	reply := &interfaces.DeleteLoopbackReply{}
	err = b.ch.SendRequest(req).ReceiveReply(reply)
	if err == nil && reply.Retval == 0 {
		b.names.Remove(name)
		return nil
	}
	// Fallback: try DeleteSubif (works for VLAN sub-interfaces).
	subReq := &interfaces.DeleteSubif{SwIfIndex: idx}
	subReply := &interfaces.DeleteSubifReply{}
	if subErr := b.ch.SendRequest(subReq).ReceiveReply(subReply); subErr != nil {
		return fmt.Errorf("ifacevpp: delete %s: loopback=%w, subif=%w", name, err, subErr)
	}
	if subReply.Retval != 0 {
		return fmt.Errorf("ifacevpp: delete %s: subif retval=%d", name, subReply.Retval)
	}
	b.names.Remove(name)
	return nil
}

// --- Address management ---

func (b *vppBackendImpl) AddAddress(ifaceName, cidr string) error {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return fmt.Errorf("ifacevpp: invalid CIDR %q: %w", cidr, err)
	}
	idx, err := b.resolveIndex(ifaceName)
	if err != nil {
		return err
	}
	b.addressMu.Lock()
	defer b.addressMu.Unlock()
	req := &interfaces.SwInterfaceAddDelAddress{
		SwIfIndex: idx,
		IsAdd:     true,
		Prefix:    toAddressWithPrefix(prefix),
	}
	reply := &interfaces.SwInterfaceAddDelAddressReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: AddAddress: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: AddAddress retval=%d", reply.Retval)
	}
	b.emitAddress(ifaceevents.EventAddrAdded, ifaceName, idx, prefix)
	return nil
}

func (b *vppBackendImpl) RemoveAddress(ifaceName, cidr string) error {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return fmt.Errorf("ifacevpp: invalid CIDR %q: %w", cidr, err)
	}
	idx, err := b.resolveIndex(ifaceName)
	if err != nil {
		return err
	}
	b.addressMu.Lock()
	defer b.addressMu.Unlock()
	req := &interfaces.SwInterfaceAddDelAddress{
		SwIfIndex: idx,
		IsAdd:     false,
		Prefix:    toAddressWithPrefix(prefix),
	}
	reply := &interfaces.SwInterfaceAddDelAddressReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: RemoveAddress: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: RemoveAddress retval=%d", reply.Retval)
	}
	b.emitAddress(ifaceevents.EventAddrRemoved, ifaceName, idx, prefix)
	return nil
}

func (b *vppBackendImpl) ReplaceAddressWithLifetime(ifaceName, cidr string, _, _ int) error {
	// VPP does not support address lifetimes. Just add the address.
	return b.AddAddress(ifaceName, cidr)
}

// AddAddressP2P is not yet implemented on the VPP backend: PPP NCPs
// currently run only against the kernel backend. A real VPP implementation would
// need an ip_address_add with the peer field populated.
func (b *vppBackendImpl) AddAddressP2P(_, _, _ string) error {
	return errNotSupported("AddAddressP2P (PPP NCP not supported on VPP backend yet)")
}

// RemoveAddressP2P refuses the same unsupported PPP operation as AddAddressP2P.
func (b *vppBackendImpl) RemoveAddressP2P(_, _, _ string) error {
	return errNotSupported("RemoveAddressP2P (PPP NCP not supported on VPP backend yet)")
}

// --- Route management ---

func (b *vppBackendImpl) AddRoute(_, _, _ string, _ int, _ rtproto.Proto) error {
	return errNotSupported("AddRoute (use fib-vpp plugin for route programming)")
}

func (b *vppBackendImpl) RemoveRoute(_, _, _ string, _ int, _ rtproto.Proto) error {
	return errNotSupported("RemoveRoute (use fib-vpp plugin for route programming)")
}

func (b *vppBackendImpl) ListRoutes(_, _ string) ([]iface.RouteInfo, error) {
	return nil, errNotSupported("ListRoutes (use fib-vpp plugin for route queries)")
}

// --- Link state ---

func (b *vppBackendImpl) SetAdminUp(ifaceName string) error {
	idx, err := b.resolveIndex(ifaceName)
	if err != nil {
		return err
	}
	req := &interfaces.SwInterfaceSetFlags{
		SwIfIndex: idx,
		Flags:     interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
	}
	reply := &interfaces.SwInterfaceSetFlagsReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: SetAdminUp: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: SetAdminUp retval=%d", reply.Retval)
	}
	return nil
}

func (b *vppBackendImpl) SetAdminDown(ifaceName string) error {
	idx, err := b.resolveIndex(ifaceName)
	if err != nil {
		return err
	}
	req := &interfaces.SwInterfaceSetFlags{
		SwIfIndex: idx,
		Flags:     0,
	}
	reply := &interfaces.SwInterfaceSetFlagsReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: SetAdminDown: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: SetAdminDown retval=%d", reply.Retval)
	}
	return nil
}

// --- Interface properties ---

// SetMTU lives in mtu.go.

func (b *vppBackendImpl) GetStats(name string) (*iface.InterfaceStats, error) {
	statsMap, err := readVPPIfaceStats()
	if err != nil {
		return nil, err
	}
	if s, ok := statsMap[name]; ok {
		return s, nil
	}
	return nil, fmt.Errorf("ifacevpp: the stats segment holds no counters for interface %q", name)
}

// ResetCounters on VPP is wired to sw_interface_clear_stats. When name is
// empty every interface is cleared in one call (VPP semantics: sw_if_index
// == ~0 means "clear all"). When a name is supplied only that interface's
// counters are zeroed. Unlike the kernel backend (which returns
// iface.ErrCountersNotResettable and falls back to baseline-delta), VPP
// truly clears the counters, so we return nil on success and the dispatch
// layer skips the baseline path.
func (b *vppBackendImpl) ResetCounters(name string) error {
	req := &interfaces.SwInterfaceClearStats{SwIfIndex: allSwIfIndex}
	if name == "" {
		if err := b.ensureChannel(); err != nil {
			return err
		}
	} else {
		idx, err := b.resolveIndex(name)
		if err != nil {
			return err
		}
		req.SwIfIndex = idx
	}
	reply := &interfaces.SwInterfaceClearStatsReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: SwInterfaceClearStats: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: SwInterfaceClearStats retval=%d", reply.Retval)
	}
	return nil
}

// --- Bridge operations ---

func (b *vppBackendImpl) BridgeAddPort(bridgeName, portName string) error {
	bdID, err := b.resolveBridgeDomain(bridgeName)
	if err != nil {
		return err
	}
	portIdx, err := b.resolveIndex(portName)
	if err != nil {
		return err
	}
	req := &l2.SwInterfaceSetL2Bridge{
		RxSwIfIndex: portIdx,
		BdID:        bdID,
		Enable:      true,
	}
	reply := &l2.SwInterfaceSetL2BridgeReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: BridgeAddPort: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: BridgeAddPort retval=%d", reply.Retval)
	}
	return nil
}

func (b *vppBackendImpl) CreateBond(spec iface.BondSpec) error {
	return fmt.Errorf("ifacevpp: bond %q: %w", spec.Name, iface.ErrBondNotSupported)
}

func (b *vppBackendImpl) UpdateBond(spec iface.BondSpec) error {
	return fmt.Errorf("ifacevpp: bond %q: %w", spec.Name, iface.ErrBondNotSupported)
}

func (b *vppBackendImpl) BondAddMember(bondName, portName string, _ iface.BondSpec) error {
	return fmt.Errorf("ifacevpp: bond %q member %q: %w", bondName, portName, iface.ErrBondNotSupported)
}

func (b *vppBackendImpl) BondDelMember(portName string) error {
	return fmt.Errorf("ifacevpp: bond member %q: %w", portName, iface.ErrBondNotSupported)
}

func (b *vppBackendImpl) BridgeDelPort(portName string) error {
	portIdx, err := b.resolveIndex(portName)
	if err != nil {
		return err
	}
	req := &l2.SwInterfaceSetL2Bridge{
		RxSwIfIndex: portIdx,
		Enable:      false,
	}
	reply := &l2.SwInterfaceSetL2BridgeReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: BridgeDelPort: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: BridgeDelPort retval=%d", reply.Retval)
	}
	return nil
}

func (b *vppBackendImpl) BridgeSetSTP(_ string, _ bool) error {
	return errNotSupported("BridgeSetSTP (VPP STP support varies by version)")
}

// --- Traffic mirroring (see mirror.go) ---

// --- Cleanup ---

// Close drains any active monitor and releases the GoVPP channel. Caller
// MUST call Close when the backend is retired; LoadBackend in iface/backend.go
// invokes it on re-configuration. A backend that never acquired a channel
// (no method call ever succeeded) is safe to close: there is nothing to
// release on the VPP side.
func (b *vppBackendImpl) Close() error {
	b.StopMonitor()
	b.chMu.Lock()
	ch := b.ch
	b.ch = nil
	b.chMu.Unlock()
	if ch != nil {
		ch.Close()
	}
	return nil
}

// --- Helpers ---

// toAddressWithPrefix converts a Go netip.Prefix to VPP ip_types.AddressWithPrefix.
func toAddressWithPrefix(p netip.Prefix) ip_types.AddressWithPrefix {
	addr := p.Addr()
	if addr.Is4() {
		a4 := addr.As4()
		var ip4 ip_types.IP4Address
		copy(ip4[:], a4[:])
		return ip_types.AddressWithPrefix{
			Address: ip_types.Address{
				Af: ip_types.ADDRESS_IP4,
				Un: ip_types.AddressUnionIP4(ip4),
			},
			Len: uint8(p.Bits()),
		}
	}
	a16 := addr.As16()
	var ip6 ip_types.IP6Address
	copy(ip6[:], a16[:])
	return ip_types.AddressWithPrefix{
		Address: ip_types.Address{
			Af: ip_types.ADDRESS_IP6,
			Un: ip_types.AddressUnionIP6(ip6),
		},
		Len: uint8(p.Bits()),
	}
}
