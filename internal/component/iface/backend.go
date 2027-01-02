// Design: docs/features/interfaces.md -- Interface backend abstraction
// Overview: iface.go -- shared types and topic constants
// Related: tunnel.go -- TunnelSpec and tunnel kind enum

package iface

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/pkg/ze"
)

// ErrBackendNotReady signals that a backend method was called before the
// underlying transport is usable. Callers that can defer their work (for
// example, applyConfig's reconciliation phase) should detect this sentinel
// with errors.Is and retry when the transport becomes ready.
//
// Produced by ifacevpp.ensureChannel when the vpp component has not yet
// completed its GoVPP handshake. The kernel backend never returns it.
var ErrBackendNotReady = errors.New("iface: backend not ready")

// ErrBackendTimeout signals that the data plane accepted a request and did not
// answer it within the reply limit, so nobody knows whether it made the change.
// It is a failure, never a reason to defer. A refusal is an answer and never
// matches it. Produced by ifacevpp, which counts each one (CountBackendTimeout).
var ErrBackendTimeout = errors.New("iface: the data plane did not answer in time")

// ErrBackendNotConnected signals that a request was not sent, or its answer
// cannot come any more, because the connection to the data plane that the
// backend had is gone, or is another one now. A backend that never had a
// connection answers ErrBackendNotReady instead. Produced by ifacevpp.
var ErrBackendNotConnected = errors.New("iface: no connection to the data plane")

// CommitViewBackend is optionally implemented by a backend whose data plane can
// leave a request unanswered. A backend without it is used directly.
type CommitViewBackend interface {
	// OpenCommitView answers a view of this backend for one step of a commit.
	// It sends the data plane nothing. The caller MUST Close the view when the
	// step ends.
	OpenCommitView() CommitView
}

// MACChangeVerifier is optionally implemented by a backend that can inspect
// live interface capabilities during commit verification to refuse unsupported
// MAC address changes before apply mutates any interface. A backend without it
// allows MAC changes to proceed to apply.
//
// Implementations MUST be read-only (never mutate dataplane state) and MUST
// return nil for ErrInterfaceNotFound or ErrBackendNotReady while propagating
// transport failures (ErrBackendTimeout, ErrBackendNotConnected) so a
// CommitView fails closed. configPath is the CLI configuration path prefix
// (such as "interface ethernet xe0" or
// "interface tunnel gt0 encapsulation gretap") used to build the exact
// "delete <configPath> mac address" fix command; when empty, implementations
// fall back to a runnable inspection command.
type MACChangeVerifier interface {
	VerifyMACChange(ifaceName, mac, configPath string) error
}

// CommitView is a backend for one step of a commit: the read of the verify, the
// planning, one operation, the apply, or a reconcile. It works on the state of
// the backend it was opened from, and other users of that backend never affect
// it. It implements the optional interfaces that backend implements.
//
// It keeps the first of its requests that got no answer (ErrBackendTimeout) or
// could not be sent (ErrBackendNotConnected). It then sends nothing more, and
// answers every further request with that error, so no write follows a read that
// hid its error. It works on one connection: a request made after a reconnect
// is refused as ErrBackendNotConnected. ErrBackendNotReady is not kept.
//
// Close ends the view and leaves the backend open. Safe for concurrent use.
type CommitView interface {
	Backend
	// MissingAnswer answers the error the view kept, or nil when the data plane
	// answered every request. The caller MUST ask when the step ends, also when
	// each call succeeded, and MUST fail the step on an error.
	MissingAnswer() error
	// BeginUndo opens the view again, a closed one too, for the undo of its
	// step, and forgets the kept error: the caller MUST read it before. Each
	// request of the undo is sent, one after a missing answer too, and
	// MissingAnswer then answers the first one the undo missed.
	//
	// It reports whether there is something to undo. False means that another
	// data-plane process is connected, which holds nothing of the step, and the
	// caller MUST NOT run the undo. Without a connection it answers true, and
	// each request fails at once until the same process is connected again.
	//
	// An undo that runs after the backend was replaced (LoadBackend) MUST use a
	// view of the backend that replaced it.
	BeginUndo() bool
}

// backendTimeouts counts the requests that no data plane answered.
var backendTimeouts atomic.Uint64

// CountBackendTimeout records one request that the data plane left unanswered.
// A backend MUST call it once for each, whoever sent the request. Safe for
// concurrent use.
func CountBackendTimeout() { backendTimeouts.Add(1) }

// BackendTimeouts answers how many requests stayed unanswered since Ze started.
// Safe for concurrent use.
func BackendTimeouts() uint64 { return backendTimeouts.Load() }

// replyLimits maps a backend name to the longest wait for one of its answers.
// Guarded by backendsMu.
var replyLimits = map[string]func() time.Duration{}

// RegisterBackendReplyLimit registers how long the named backend waits for one
// answer of its data plane. Called from init() beside RegisterBackend, by a
// backend that has such a limit. A second limit for one name is refused.
func RegisterBackendReplyLimit(name string, limit func() time.Duration) error {
	if limit == nil {
		return fmt.Errorf("iface: backend %q registered no reply limit function", name)
	}
	backendsMu.Lock()
	defer backendsMu.Unlock()
	if _, exists := replyLimits[name]; exists {
		return fmt.Errorf("iface: reply limit of backend %q already registered", name)
	}
	replyLimits[name] = limit
	return nil
}

// BackendReplyLimit answers the longest reply limit that a backend of this build
// has now, and false when none has one. The plugin declares its budgets before
// it knows which backend the configuration selects, so the answer covers all of
// them. Safe for concurrent use.
func BackendReplyLimit() (time.Duration, bool) {
	backendsMu.Lock()
	limits := slices.Collect(maps.Values(replyLimits))
	backendsMu.Unlock()
	var longest time.Duration
	for _, limit := range limits {
		longest = max(longest, limit())
	}
	return longest, len(limits) > 0
}

// ErrInterfaceExists signals that a create step found the name already bound
// to a live interface, so it kept that interface and issued no create. The
// step created nothing, and applyConfig reads the sentinel with errors.Is to
// keep its undo from deleting a device an earlier apply made.
//
// A backend that cannot answer "does this name exist" without a create is not
// required to produce it: the kernel backend returns the kernel's EEXIST and
// applyConfig falls back to Backend.GetInterface for that case. Produced by
// ifacevpp.CreateDummy, whose create message (create_loopback) carries no name
// and allocates a fresh interface on every call.
var ErrInterfaceExists = errors.New("iface: interface already exists")

// ErrMacvlanUnsupported means that this backend makes no macvlan at all. A
// backend MUST wrap it in the CreateMacvlanDevice answer for that reason alone: the pass over
// the owned devices leaves the device out then, and any other error fails the pass.
var ErrMacvlanUnsupported = errors.New("iface: this backend makes no macvlan")

// ErrInterfaceNotFound is the one answer that means a device is absent.
// Backend.GetLink MUST wrap it when the backend read the link table and found
// no device of that name, and MUST NOT wrap it for any other failure: a
// failed socket open, ENOBUFS or an interrupted dump is a read that did not
// answer, and interfaceExists refuses it rather than reading it as absence.
var ErrInterfaceNotFound = errors.New("iface: interface not found")

// ErrCountersNotResettable indicates the backend cannot physically zero
// RX/TX counters in the kernel (Linux has no generic reset; only a few
// drivers support ETHTOOL_* resets). The iface dispatch layer catches
// this sentinel from Backend.ResetCounters and falls back to a
// baseline-delta model: the current counter values are captured as a
// per-interface baseline, and GetStats/GetInterface subsequently
// report `current - baseline` so the operator sees "since last clear"
// values. Backends that CAN reset counters (VPP's
// sw_interface_clear_stats) return nil on success and this sentinel
// is not used.
var ErrCountersNotResettable = errors.New("iface: backend cannot reset counters (use baseline-delta)")

// vppBackendName is the string key ifacevpp registers under via
// iface.RegisterBackend. Exposed as a named constant so the
// reconcileOnVPPReady handler can gate on "is the active backend vpp?"
// without relying on a string literal scattered across the package.
const vppBackendName = "vpp"

// kernelBackendName identifies the Linux kernel backend, which uses the
// Netlink API to configure interfaces.
const kernelBackendName = "kernel"

// VLANSpec carries the parameters for an 802.1Q sub-interface. The QoS maps
// translate between the 3-bit 802.1p PCP field of the tag header and the
// internal packet priority (IEEE 802.1Q: PCP and priority are 0-7):
// IngressQoSMap maps received PCP to internal priority, EgressQoSMap maps
// internal priority to transmitted PCP. nil maps mean unconfigured -- the
// backend MUST NOT emit an empty mapping attribute for them.
type VLANSpec struct {
	Parent        string
	VLANID        int
	IngressQoSMap map[uint32]uint32 // received PCP -> internal priority
	EgressQoSMap  map[uint32]uint32 // internal priority -> transmitted PCP
}

// bondDrainBackend is optionally implemented by backends (such as VPP) that
// need graceful 802.3ad LACP member withdrawal on clean daemon stop.
type bondDrainBackend interface {
	ShouldDrainBonds() bool
}

// Backend defines the operations that an interface management backend must
// implement. The iface component dispatches all OS-specific work through
// this interface. Implementations are registered via RegisterBackend and
// selected by the "backend" config leaf (default: "kernel").
//
// All methods that take an interface name MUST validate it before use.
// Implementations on unsupported platforms MUST return descriptive errors.
type Backend interface {
	// Interface lifecycle.
	CreateDummy(name string) error
	CreateVeth(name, peerName string) error
	CreateBridge(name string) error
	// CreateVLAN creates an 802.1Q sub-interface named "<Parent>.<VLANID>" and sets it up.
	// The optional QoS maps translate between 802.1p PCP bits and internal
	// priority; nil maps mean no mapping is configured.
	CreateVLAN(spec VLANSpec) error
	// UpdateVLANQoSMap installs exactly the given ingress and egress
	// 802.1p QoS maps on an existing VLAN sub-interface: an entry the call
	// omits is removed, and a nil or empty map leaves no mapping. An
	// implementation MUST serialize its calls, so with two overlapping calls
	// the installed maps are those of the call that returned last. Used by
	// iface apply and dynamic CoS to change maps without deleting the VLAN.
	UpdateVLANQoSMap(ifaceName string, ingress, egress map[uint32]uint32) error
	// CreateTunnel creates an L3 or L2 tunnel netdev for one of the kinds in
	// TunnelKind. The TunnelSpec carries kind-specific parameters; fields not
	// applicable to a kind are ignored. See tunnel.go for the spec shape.
	CreateTunnel(spec TunnelSpec) error
	// GetTunnelInfo reads the live encapsulation parameters from the dataplane
	// for the named non-IPsec tunnel interface. Used by diagnostics such as
	// `show mtu` for both managed and unmanaged tunnel devices. Returns an
	// error when the interface does not exist or is not a supported tunnel
	// kind on this backend.
	GetTunnelInfo(name string) (TunnelInfo, error)
	// CreateWireguardDevice creates a WireGuard netdev with the given name.
	// Only the netdev is created here; the private key, listen port, fwmark,
	// and peer set are configured by ConfigureWireguardDevice via wgctrl
	// because rtnetlink does not expose those fields. On kernels without
	// the wireguard module the netlink socket layer returns an error.
	CreateWireguardDevice(name string) error
	// ConfigureWireguardDevice applies the given spec as the complete
	// desired state of the named wireguard netdev: private key, listen
	// port, firewall mark, and full peer set. The current implementation
	// uses ReplacePeers: true under the hood, so any peers present in the
	// kernel but absent from the spec are removed. Requires an already-
	// existing netdev created via CreateWireguardDevice.
	ConfigureWireguardDevice(spec WireguardSpec) error
	// GetWireguardDevice reads the kernel's current state for the named
	// wireguard netdev and returns it as a WireguardSpec. Used by
	// reconciliation and by `ze init` discovery of pre-existing netdevs.
	// Keys are copied verbatim; callers must not log the returned Spec
	// unless they have already redacted sensitive fields.
	GetWireguardDevice(name string) (WireguardSpec, error)
	// CreateMacvlanDevice creates a macvlan netdev of mode spec.Mode on spec.Parent
	// carrying spec.MAC, marked with the owned-device alias spec.Alias
	// ("ze:owned:<owner>", set by the reconcile pass) and brought admin-up,
	// with its MTU inherited from the parent. The MAC and alias are set
	// atomically in the create (rtnetlink RTM_NEWLINK), so there is no
	// create-then-mark window. Deletion uses the existing DeleteInterface;
	// listing rides ListInterfaces (InterfaceInfo.Alias carries the marker).
	// Non-kernel backends (VPP, non-Linux) refuse with ErrMacvlanUnsupported.
	CreateMacvlanDevice(spec MacvlanSpec) error
	// CreateOwnedBridge creates a bridge named spec.Name with MTU spec.MTU,
	// marks it with the owned-device alias spec.Alias and brings it admin-up.
	// Its addresses are not set here: the reconcile pass adds them with
	// AddAddress, as it does for a bridge it adopts. A completed call never
	// leaves an unmarked device behind. Backends without a kernel bridge
	// device (VPP, non-Linux) refuse under exact-or-reject.
	CreateOwnedBridge(spec OwnedBridgeSpec) error
	// CreateOwnedLink creates a veth pair whose host end spec.HostEnd is
	// marked with spec.Alias, carries spec.MTU, is a member of spec.Bridge and
	// is up, and whose peer end is created directly inside spec.Namespace,
	// never in the host namespace, under spec.PeerName, then addressed (IPv6
	// without duplicate address detection), set up and given one default
	// route per gateway. On any failure the pair is deleted and no part of it
	// stays. The backend MUST NOT close spec.Namespace. Backends without veth
	// or network namespaces (VPP, non-Linux) refuse under exact-or-reject.
	CreateOwnedLink(spec OwnedLinkSpec) error
	// CreateXFRM creates an XFRM interface netdev with the given spec.
	// The IfID binds the interface to XFRM security associations; the
	// optional PhysicalDev constrains the underlay device. On kernels
	// without XFRM interface support (< 4.19) rtnetlink returns an error.
	CreateXFRM(spec XFRMSpec) error
	// GetXFRMInfo reads the if_id from the kernel for the named XFRM
	// netdev and queries XFRM policies bound to that if_id. Used by
	// show commands to display IPsec binding details for both managed
	// and unmanaged XFRM interfaces.
	GetXFRMInfo(name string) (XFRMInfo, error)
	DeleteInterface(name string) error

	// Address management.
	AddAddress(ifaceName, cidr string) error
	RemoveAddress(ifaceName, cidr string) error
	// ReplaceAddressWithLifetime adds or replaces an address with explicit
	// valid and preferred lifetimes (seconds). Used by DHCP for lease-aware
	// address installation. validLft=0 or preferredLft=0 means kernel default.
	ReplaceAddressWithLifetime(ifaceName, cidr string, validLft, preferredLft int) error

	// AddAddressP2P installs a point-to-point address on a virtual
	// interface: IFA_LOCAL holds the local side, IFA_ADDRESS holds the
	// remote (peer) side. Used by PPP NCPs (IPCP, IPv6CP) and any other
	// tunnel that needs /32 (/128) addressing with an explicit peer.
	// Both arguments are CIDR strings; the prefix length is what the
	// kernel stores and what `ip -d addr show` reports. The address
	// pair (local, peer) may be unrelated subnets -- this is how PPP
	// links typically work. Returns an error if the interface does not
	// exist or the kernel rejects the add.
	AddAddressP2P(ifaceName, localCIDR, peerCIDR string) error
	// RemoveAddressP2P removes only the named local/peer pair. Other pairs,
	// including a new local address sharing the old peer, MUST survive.
	// The caller MUST retain the old pair until its replacement was added.
	RemoveAddressP2P(ifaceName, localCIDR, peerCIDR string) error

	// Route management. Used by DHCP to install/remove default gateway.
	// destCIDR is the destination (e.g., "0.0.0.0/0"), gateway is the
	// next-hop IP (e.g., "192.168.1.1"), ifaceName scopes the route.
	// metric is the route priority (lower = preferred); 0 = kernel default.
	// On Linux the kernel keys a route on (dst, gw, link, metric), so both
	// AddRoute and RemoveRoute require metric to target the correct entry.
	//
	// proto is the producer that owns the route, and the delete matches on it
	// as well as on that key. AddRoute stamps it on the route it installs and
	// rejects rtproto.Any, which names no producer. RemoveRoute with
	// rtproto.Any matches a route whatever installed it, so a caller that
	// wants that must name it: it is never reached by leaving a value out.
	AddRoute(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto) error
	RemoveRoute(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto) error
	// ListRoutes returns all routes matching the given destination CIDR on
	// the named interface. Used by IPv6 RA default route management, which
	// leaves the route the kernel installed in place and sets its metric
	// through ra_defrtr_metric.
	ListRoutes(ifaceName, destCIDR string) ([]RouteInfo, error)

	// Link state.
	SetAdminUp(ifaceName string) error
	SetAdminDown(ifaceName string) error

	// Interface properties.
	SetMTU(ifaceName string, mtu int) error
	SetMACAddress(ifaceName, mac string) error
	GetMACAddress(ifaceName string) (string, error)
	GetStats(ifaceName string) (*InterfaceStats, error)
	// LinkSpeedDuplex returns the link speed (Mbit/s) and duplex ("full"/"half")
	// for the named interface, or (0, "") when unknown. Best-effort enrichment
	// for the flow-export sFlow if_counters; on Linux it reads sysfs, other
	// backends (VPP, non-Linux stub) return (0, "").
	LinkSpeedDuplex(ifaceName string) (speedMbps int, duplex string)

	// Query.
	ListInterfaces() ([]InterfaceInfo, error)
	// GetInterface reads one device with its addresses. An absent device
	// MUST answer an error wrapping ErrInterfaceNotFound, and only an absent
	// one: the web detail page shows configured state for that answer alone.
	GetInterface(name string) (*InterfaceInfo, error)
	// GetLink returns the link facts of one device: everything GetInterface
	// reports except the addresses, so Addresses is nil and AddressesRead is
	// false. It never reads the addresses, so a failed address read cannot
	// fail it. A caller that decides whether a device exists, or reads its
	// MTU or admin state, MUST use it: GetInterface fails when the address
	// dump fails, and such a caller would read a present device as absent.
	// An absent device MUST answer an error wrapping ErrInterfaceNotFound,
	// and only an absent one.
	GetLink(name string) (*InterfaceInfo, error)
	// ListNeighbors returns the kernel neighbor table (IPv4 ARP + IPv6 ND).
	// family is one of NeighborFamilyAny / NeighborFamilyIPv4 / NeighborFamilyIPv6
	// declared in iface.go; backends translate to their native constants.
	ListNeighbors(family int) ([]NeighborInfo, error)
	// WatchNeighbors starts a watch of the IPv6 neighbor table ListNeighbors
	// reads, with the channel contract of network.NeighborWatcher: one
	// coalescing signal after a change, and the channel closed when ctx ends,
	// when the watch fails, and when Close releases this backend, so a watch
	// never outlives the backend whose table it reports. A backend that cannot
	// report changes MUST answer an error that says so, never a channel that
	// stays silent.
	WatchNeighbors(ctx context.Context) (<-chan struct{}, error)

	// These three reads answer for one network instance, the zero Ref being the
	// default one. A backend that cannot read a named instance MUST refuse it by
	// name, never answer nothing or the routes of the default instance.

	// RouteLookup performs a longest-prefix-match lookup for the given
	// destination IP in the backend's FIB. Returns the matching route as
	// a map suitable for JSON serialization with keys: destination, prefix,
	// next-hop, interface, protocol, metric, table.
	RouteLookup(instance networkinstance.Ref, dest netip.Addr) (map[string]any, error)

	// AddressIsLocal reports whether dest is an address this box terminates
	// (owned by one of its interfaces / the loopback) rather than one it forwards.
	// On Linux this is the kernel's RTN_LOCAL classification; on VPP it is a local
	// FIB entry. Used to classify a DDoS victim as local (control-plane, INPUT hook)
	// vs remote (transit, FORWARD hook). Returns an error when the backend cannot
	// answer; callers treat an error as "not local" (remote is the fail-safe).
	AddressIsLocal(instance networkinstance.Ref, dest netip.Addr) (bool, error)

	// ListKernelRoutes returns up to `limit` entries from the kernel's
	// routing table. filterPrefix, when non-empty, restricts the result
	// to the exact CIDR match (e.g. "10.0.0.0/8"). Empty returns
	// everything. limit == 0 means unbounded; positive values cap the
	// Go-side slice so a full-DFZ dump on a busy daemon cannot turn a
	// single read into a multi-hundred-megabyte allocation.
	// The VPP backend answers from the VPP FIB and never from the kernel,
	// because that FIB is the one that forwards there.
	ListKernelRoutes(instance networkinstance.Ref, filterPrefix string, limit int) ([]KernelRoute, error)

	// ResetCounters zeros RX/TX counters for the named interface, or for
	// every managed interface when name == "". Linux rtnetlink has no
	// generic counter-reset syscall and MUST reject under exact-or-reject;
	// VPP implements this via sw_interface_clear_stats (pending wiring).
	ResetCounters(name string) error

	// Bridge operations.
	BridgeAddPort(bridgeName, portName string) error
	BridgeDelPort(portName string) error
	BridgeSetSTP(bridgeName string, enabled bool) error

	// Bond operations.
	CreateBond(spec BondSpec) error
	UpdateBond(spec BondSpec) error
	BondAddMember(bondName, portName string, spec BondSpec) error
	BondDelMember(portName string) error

	// Traffic mirroring.
	SetupMirror(srcIface, dstIface string, ingress, egress bool) error
	RemoveMirror(srcIface string) error

	// ListMirrors reports every mirror the dataplane carries right now, one
	// entry per source interface. It is what lets a reconcile compare LIVE
	// state against the configuration rather than against the previous config.
	// A mirror the operator removed while ze was down appears in no previous
	// config. A mirror whose teardown was skipped was already consumed by the
	// apply that skipped it. Neither is reachable from a delta.
	//
	// A backend that cannot enumerate them MUST return an error and MUST NOT
	// return an empty slice. "No mirror is installed" and "I cannot tell" are
	// different answers. Reading the second as the first reports that the
	// dataplane matches the configuration while it copies packets to a
	// destination the operator deleted.
	ListMirrors() ([]MirrorState, error)

	// ReplaceIPv6RPF makes checks the complete set of IPv6 reverse-path checks
	// the dataplane enforces, one per interface. Every check not in the slice
	// is removed, so an empty slice removes them all. The whole set is passed
	// on every apply, never a delta: a delta cannot remove the check of an
	// interface that left the configuration while ze was down, and an
	// incremental rule set is how a removed interface keeps a stale check.
	ReplaceIPv6RPF(checks []RPFCheck) error

	// ReplaceIPv4RPF makes checks the complete set of IPv4 reverse-path checks
	// the backend's own dataplane enforces, under the same whole-set contract
	// as ReplaceIPv6RPF. The same leaf also reaches the Linux rp_filter sysctl
	// of each device through applySysctl, so a backend whose traffic the Linux
	// kernel forwards is already enforced there and MUST say so where it
	// accepts the set. A backend that forwards outside the kernel MUST enforce
	// the set itself or refuse it: the sysctl then reaches only the traffic
	// the dataplane hands the host.
	ReplaceIPv4RPF(checks []RPFCheck) error

	// ReplaceMPLSInput makes interfaces the complete set of interfaces that
	// accept labeled frames, under the same whole-set contract as
	// ReplaceIPv6RPF: every interface not in the slice stops accepting them,
	// so an empty slice disables MPLS input everywhere. The same leaf
	// (`mpls { enabled }`) also reaches net.mpls.conf.<dev>.input through
	// applySysctl, so a backend whose traffic the Linux kernel forwards is
	// already enforced there and MUST say so where it accepts the set. A
	// backend that forwards outside the kernel MUST enforce the set itself
	// or refuse it.
	ReplaceMPLSInput(interfaces []string) error

	// Monitoring. StartMonitor begins watching OS interface events and
	// emitting them on the EventBus. StopMonitor halts monitoring and waits
	// for the monitor goroutine to exit.
	StartMonitor(eb ze.EventBus) error
	StopMonitor()

	// Close releases any resources held by the backend.
	Close() error
}

// DefaultBackendName returns the backend name used when the config does
// not specify one. It is the exported view of the package-private
// defaultBackendName constant, selected at build time via
// default_linux.go / default_other.go. `ze config validate` consults this
// so the offline CLI diagnoses the same rejection as the daemon on a
// config that omits the backend leaf.
func DefaultBackendName() string { return defaultBackendName }

// backendsMu protects the backends map and activeBackend.
var backendsMu sync.Mutex

// backends maps backend names to factory functions. Populated by
// RegisterBackend calls in init() from backend packages.
var backends = map[string]func() (Backend, error){}

// activeBackendState holds the currently loaded backend together with its
// registered name and monotonic generation as one immutable snapshot. Readers
// load the pointer without backendsMu so interface event subscribers never wait
// on a reload; writers serialize changes under backendsMu.
type activeBackendState struct {
	backend    Backend
	name       string
	generation uint64
}

// activeBackend holds the current activeBackendState snapshot. Nil until
// LoadBackend installs a backend (and cleared by CloseBackend).
var activeBackend atomic.Pointer[activeBackendState]

func loadActiveBackend() activeBackendState {
	snap := activeBackend.Load()
	if snap == nil {
		return activeBackendState{}
	}
	return *snap
}

func storeActiveBackendLocked(b Backend, name string) {
	nextGen := loadActiveBackend().generation + 1
	activeBackend.Store(&activeBackendState{
		backend:    b,
		name:       name,
		generation: nextGen,
	})
}

func storeExactActiveBackendLocked(state activeBackendState) {
	activeBackend.Store(&activeBackendState{
		backend:    state.backend,
		name:       state.name,
		generation: state.generation,
	})
}

func bumpActiveBackendGenerationLocked() {
	cur := loadActiveBackend()
	storeActiveBackendLocked(cur.backend, cur.name)
}

// RegisterBackend registers a backend factory under the given name.
// Called from init() in backend packages (e.g., ifacenetlink).
// MUST be called before LoadBackend. Duplicate names are rejected.
func RegisterBackend(name string, factory func() (Backend, error)) error {
	backendsMu.Lock()
	defer backendsMu.Unlock()

	if _, exists := backends[name]; exists {
		return fmt.Errorf("iface: backend %q already registered", name)
	}
	backends[name] = factory
	return nil
}

// RegisteredBackends returns the sorted names of all currently registered
// interface backends. Safe for concurrent use.
func RegisteredBackends() []string {
	backendsMu.Lock()
	defer backendsMu.Unlock()
	return slices.Sorted(maps.Keys(backends))
}

// LoadBackend creates and activates the named backend. Called by the iface
// component during OnConfigure. Returns an error if the name is not registered.
// The previous backend is kept alive until the new one is successfully created.
// On failure, the previous backend remains active.
// Caller MUST call CloseBackend when done.
func LoadBackend(name string) error {
	backendsMu.Lock()
	defer backendsMu.Unlock()
	return loadBackendLocked(name)
}

// OpenBackend creates an independent owner without activating it. It neither
// changes the active backend's generation nor closes any existing owner.
// The caller MUST close the returned backend after its dependent resources
// stop. The registered factory MUST return a distinct owner for each call.
// Safe for concurrent use; the factory runs without the registry lock held.
func OpenBackend(name string) (Backend, error) {
	backendsMu.Lock()
	factory, err := backendFactoryLocked(name)
	backendsMu.Unlock()
	if err != nil {
		return nil, err
	}
	backend, err := factory()
	if err != nil {
		return nil, fmt.Errorf("iface: backend %q init: %w", name, err)
	}
	if absentNativeCapability(backend) {
		return nil, fmt.Errorf("iface: backend %q factory returned no owner", name)
	}
	return backend, nil
}

// loadBackendLocked is LoadBackend for a caller that holds backendsMu.
func loadBackendLocked(name string) error {
	factory, err := backendFactoryLocked(name)
	if err != nil {
		return err
	}
	b, err := factory()
	if err != nil {
		return fmt.Errorf("iface: backend %q init: %w", name, err)
	}

	if absentNativeCapability(b) {
		return fmt.Errorf("iface: backend %q factory returned no owner", name)
	}
	// An unconfirmed native close MUST retain the same selected owner. The
	// replacement is unpublished and MUST be closed on this refusal.
	prev := loadActiveBackend().backend
	if prev != nil {
		if closeErr := prev.Close(); closeErr != nil {
			return errors.Join(fmt.Errorf("iface: close previous backend while selecting %q: %w", name, closeErr), b.Close())
		}
	}
	storeActiveBackendLocked(b, name)
	return nil
}

// backendFactoryLocked resolves the registered factory without creating an
// owner. The caller MUST hold backendsMu while reading the registry.
func backendFactoryLocked(name string) (func() (Backend, error), error) {
	factory, ok := backends[name]
	if !ok {
		// A backend whose provider was compiled out names the build tag and
		// both fixes (registry.CompiledOutValueError), from the same
		// ConfigNeed the config doors refuse it by (register.go). The owner is
		// the registration name, which is what the registry looks it up by.
		if compiledOut := registry.CompiledOutValueError(componentNameInterface, name); compiledOut != nil {
			return nil, compiledOut
		}
		registered := make([]string, 0, len(backends))
		for k := range backends {
			registered = append(registered, k)
		}
		return nil, fmt.Errorf("iface: unknown backend %q (registered: %v)", name, registered)
	}
	return factory, nil
}

// GetBackend returns the active backend, or nil if none loaded.
func GetBackend() Backend {
	return loadActiveBackend().backend
}

// RequireActiveBackend returns the existing owner only when its registered name
// matches name. Name and owner are read from one immutable snapshot without
// backendsMu; a reload cannot mix one generation's name with another
// generation's backend. It never loads a substitute. Safe for concurrent use;
// the existing reload lifecycle may close the returned backend after this
// snapshot, so this does not extend its lease.
func RequireActiveBackend(name string) (Backend, error) {
	return requireBackendState(loadActiveBackend(), name)
}

// errBackendMismatch marks a requireBackendState refusal when the active
// backend is absent or has another registered name.
var errBackendMismatch = errors.New("backend mismatch")

// captureActiveBackend observes the active backend, its registered name, and
// its generation from one atomic snapshot. Returns ErrNoBackendLoaded when no
// backend is active. Safe for concurrent use; the returned snapshot does not
// extend the backend's lifetime.
func captureActiveBackend() (Backend, string, uint64, error) {
	state := loadActiveBackend()
	if state.backend == nil {
		return nil, "", 0, ErrNoBackendLoaded
	}
	return state.backend, state.name, state.generation, nil
}

func requireBackendState(state activeBackendState, name string) (Backend, error) {
	if state.name != name {
		return nil, fmt.Errorf("iface: active backend %q does not match required backend %q (%w)", state.name, name, errBackendMismatch)
	}
	if state.backend == nil {
		return nil, fmt.Errorf("iface: required backend %q is not loaded (%w)", name, errBackendMismatch)
	}
	return state.backend, nil
}

// EnsureBackend loads the build-time default backend when none is loaded, so a
// consumer that needs interface data (e.g. OSPF reading an interface's IPv4 for
// its multicast join) works even when the config has no interface{} block to
// trigger an explicit backend load. It is a no-op when a backend is already
// loaded, so an explicit `interface { backend vpp }` always wins. The default
// name is empty on platforms with no OS backend (only the stub), where it
// returns the same "no backend" error the caller would have hit anyway.
//
// The check and the load happen under one hold of backendsMu. BGP's neighbor
// table watch calls this when the reactor starts, which can race the interface
// component's own LoadBackend; checked apart from the load, the default could
// replace the backend the config just chose.
func EnsureBackend() error {
	backendsMu.Lock()
	defer backendsMu.Unlock()
	if loadActiveBackend().backend != nil {
		return nil
	}
	name := DefaultBackendName()
	if name == "" {
		return ErrNoBackendLoaded
	}
	return loadBackendLocked(name)
}

// ActiveBackendName returns the registered name of the active iface backend
// (e.g. "kernel" or "vpp"), or "" when no backend is loaded. It lets a
// data-plane-specific consumer confirm the active iface backend matches its
// data plane before trusting a resolved index: resolving a logical name
// against a kernel backend yields a KERNEL ifindex, which must never be
// programmed into VPP as a sw_if_index. Companion to DefaultBackendName (the
// build-time fallback); this reports what is actually loaded now.
func ActiveBackendName() string {
	return loadActiveBackend().name
}

// CloseBackend shuts down the active backend and clears it.
func CloseBackend() error {
	backendsMu.Lock()
	defer backendsMu.Unlock()

	cur := loadActiveBackend().backend
	// refuse-by-default: guards LoadBackend -- no active backend means nothing to close
	if cur == nil {
		return nil
	}
	if err := cur.Close(); err != nil {
		return err
	}
	storeActiveBackendLocked(nil, "")
	return nil
}
