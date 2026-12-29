// Design: docs/architecture/core-design.md -- cross-plugin interfaces for cycle avoidance

package registry

import (
	"context"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
)

// PluginServerAccessor provides the methods that plugins need from the Server
// without importing the server package (which would create import cycles).
type PluginServerAccessor interface {
	ReactorAny() any            // Returns ReactorLifecycle (any to avoid importing plugin types)
	ReactorFor(name string) any // Returns named protocol reactor, or nil
	// ConfigurationFor returns the exact internal map owned by this connection's
	// Configure lifetime. Missing scope, bridge or authority MUST be refused.
	ConfigurationFor(conn net.Conn) (map[string]any, error)
	// ConfiguresCandidate reports whether that map is a candidate, because a commit
	// starts the plugin. It is not when ze starts, when a plugin starts again on the
	// running configuration, and when an earlier configuration comes back.
	ConfiguresCandidate(conn net.Conn) bool
	// HeldConfigFamily resolves a named peer family from a live external
	// declaration while its real startup tier is pending.
	HeldConfigFamily(name string) (family.Family, bool)
	UpdateProtocolConfig(families []string)
	SetMetricsRegistry(reg metrics.Registry)
	SetCommitManager(cm any) // Set commit manager (type-asserted by handlers)
	// Running answers false once the server's Stop has begun, which is the
	// daemon stopping: Stop marks it before it closes any plugin connection.
	Running() bool
}

// protocolReactorHandle provides lifecycle methods that any protocol reactor
// exposes to the plugin infrastructure. Protocol-specific handles (like
// BGPReactorHandle) embed this and add protocol-specific methods.
type protocolReactorHandle interface {
	SetEventBusAny(eventBus any)
	SetPluginServerAny(server any)
	StartWithContext(ctx context.Context) error
	Stop()
	Wait(ctx context.Context) error
}

// ConfigJournal records transactional apply/undo operations.
// Implemented by pkg/plugin/sdk.Journal.
type ConfigJournal interface {
	Record(apply, undo func() error) error
	Rollback() []error
	Discard()
}

// PeerLifecycleCallback receives peer state change notifications.
// Used by external observers (e.g., HealthRevert) that cannot import bgp/reactor.
// peer is *plugin.PeerInfo, a copy the receiver may keep.
type PeerLifecycleCallback interface {
	OnPeerEstablished(peer any)
	OnPeerClosed(peer any, reason string)
}

// MessageCallback receives complete original BGP messages without importing bgp/reactor.
// peer is *plugin.PeerInfo, msgType is msgtype.MessageType; rawBytes includes
// the original header. Receivers MUST NOT retain bytes or reenter session writes.
// sent: false = received, true = accepted by the transport for sending.
type MessageCallback interface {
	OnBGPMessage(peer any, msgType uint8, sent bool, rawBytes []byte)
}

// MessageCallbackInterest is optional. A callback can report that it is idle
// so the reactor can skip building its peer snapshot. Implementations MUST
// be safe for concurrent use and still check their state in OnBGPMessage.
type MessageCallbackInterest interface {
	WantsBGPMessage() bool
}

// RIBDumpVisitor receives peer and route data during a RIB snapshot.
// Used by the MRT component to produce TABLE_DUMP_V2 records.
type RIBDumpVisitor struct {
	// OnPeer is called once per peer. Returns the peer index for route entries.
	OnPeer func(peerAddr string, peerASN uint32, bgpID [4]byte, isIPv6 bool) uint16
	// The callback a provider calls for a route IS the route's ADD-PATH state:
	// the provider holds that fact (the state negotiated for the peer's family,
	// which decides how its stored NLRI is framed) and a consumer never guesses
	// it. In both callbacks prefix never carries a Path Identifier, attrs holds
	// full wire-format path attributes, and prefixLen is the bit length of an
	// IPv4 or IPv6 unicast or multicast prefix and 0 for any other family, whose
	// prefix is then its whole NLRI.
	//
	// OnRoute is REQUIRED, like OnPeer. It receives each route of a family the
	// peer stores without ADD-PATH. A visitor that leaves OnRouteAddPath nil is
	// a prefix-only observer: it receives every route here, an ADD-PATH route
	// with its Path Identifier dropped.
	OnRoute func(peerIndex uint16, afi, safi uint16, prefixLen uint8, prefix []byte, attrs []byte)
	// OnRouteAddPath, when non-nil, receives each route of a family the peer
	// stores with ADD-PATH (RFC 7911), with its Path Identifier. The MRT writer
	// sets it, and records each such route under an RFC 8050 ADD-PATH subtype.
	OnRouteAddPath func(peerIndex uint16, afi, safi uint16, pathID uint32, prefixLen uint8, prefix []byte, attrs []byte)
}

// RIBDumpCallback iterates all peers and routes for MRT TABLE_DUMP_V2 snapshots.
type RIBDumpCallback interface {
	DumpRIB(visitor RIBDumpVisitor)
}

var (
	ribDumpMu sync.RWMutex
	ribDumpCB RIBDumpCallback
)

// SetRIBDumpCallback registers the RIB snapshot provider. The BGP RIB plugin
// calls this from its own init(), so MRT picks the provider up without either
// side importing the other and without the always-on hub naming a BGP package
// (that import used to pin internal/component/bgp into every binary and defeat
// //go:build ze_bgp). Nil is ignored so a caller cannot clear a live provider.
// After Seal it panics and installs nothing: the provider is registration.
func SetRIBDumpCallback(cb RIBDumpCallback) {
	mu.RLock()
	defer mu.RUnlock()
	panicIfSealedLocked("SetRIBDumpCallback", "RIB dump callback", "provider")
	if cb == nil {
		return
	}
	ribDumpMu.Lock()
	defer ribDumpMu.Unlock()
	ribDumpCB = cb
}

// GetRIBDumpCallback returns the registered RIB snapshot provider, or nil when
// no RIB is compiled in. MRT reports "no RIB dump provider" in that case rather
// than writing an empty TABLE_DUMP_V2.
func GetRIBDumpCallback() RIBDumpCallback {
	ribDumpMu.RLock()
	defer ribDumpMu.RUnlock()
	return ribDumpCB
}

var (
	mrtCBMu      sync.RWMutex
	mrtMessageCB MessageCallback
	mrtPeerCB    PeerLifecycleCallback
)

// SetMRTMessageCallback registers the MRT raw-message bridge. The MRT plugin
// calls this from its own init(), so the BGP reactor factory
// (bgp/config createReactorFromCoordinator) picks the bridge up via
// GetMRTMessageCallback without the always-on hub importing internal/plugins/mrt
// -- that import used to pin MRT into every binary and defeat //go:build ze_bgp.
// Nil is ignored so a caller cannot clear a live bridge. After Seal it panics
// and installs nothing: the bridge is registration.
func SetMRTMessageCallback(cb MessageCallback) {
	mu.RLock()
	defer mu.RUnlock()
	panicIfSealedLocked("SetMRTMessageCallback", "MRT message callback", "bridge")
	if cb == nil {
		return
	}
	mrtCBMu.Lock()
	defer mrtCBMu.Unlock()
	mrtMessageCB = cb
}

// GetMRTMessageCallback returns the registered MRT message bridge, or nil when
// MRT is compiled out. The reader guards nil (no bridge => no MRT recording).
func GetMRTMessageCallback() MessageCallback {
	mrtCBMu.RLock()
	defer mrtCBMu.RUnlock()
	return mrtMessageCB
}

// SetMRTPeerCallback registers the MRT peer-lifecycle bridge (FSM state-change
// records). Same init()-registration contract as SetMRTMessageCallback,
// refused after Seal the same way.
func SetMRTPeerCallback(cb PeerLifecycleCallback) {
	mu.RLock()
	defer mu.RUnlock()
	panicIfSealedLocked("SetMRTPeerCallback", "MRT peer callback", "bridge")
	if cb == nil {
		return
	}
	mrtCBMu.Lock()
	defer mrtCBMu.Unlock()
	mrtPeerCB = cb
}

// GetMRTPeerCallback returns the registered MRT peer bridge, or nil when MRT is
// compiled out. The reader guards nil.
func GetMRTPeerCallback() PeerLifecycleCallback {
	mrtCBMu.RLock()
	defer mrtCBMu.RUnlock()
	return mrtPeerCB
}

// PacketDecoderFunc renders a hex-encoded BGP message as human-readable text
// (or JSON when outputJSON is set). msgType and family disambiguate messages
// whose parse depends on negotiated state; both may be empty for autodetect.
type PacketDecoderFunc func(hexStr, msgType, family string, outputJSON bool) (string, error)

var (
	packetDecoderMu sync.RWMutex
	packetDecoder   PacketDecoderFunc
)

// SetPacketDecoder registers the BGP hex-packet decoder. Called from the gated
// BGP CLI package's init(); the web tool page reaches the decoder through this
// seam so cmd/ze/hub never imports internal/component/bgp/cli. After Seal it
// panics and installs nothing: the decoder is registration.
func SetPacketDecoder(fn PacketDecoderFunc) {
	mu.RLock()
	defer mu.RUnlock()
	panicIfSealedLocked("SetPacketDecoder", "packet decoder", "decoder")
	if fn == nil {
		return
	}
	packetDecoderMu.Lock()
	defer packetDecoderMu.Unlock()
	packetDecoder = fn
}

// GetPacketDecoder returns the registered hex-packet decoder, or nil when BGP
// is compiled out.
func GetPacketDecoder() PacketDecoderFunc {
	packetDecoderMu.RLock()
	defer packetDecoderMu.RUnlock()
	return packetDecoder
}

// BGPReactorHandle extends ProtocolReactorHandle with BGP-specific methods.
// Provides reactor access without importing bgp/reactor (cycle avoidance).
type BGPReactorHandle interface {
	protocolReactorHandle
	ConfiguredAutoLoad() []string
	SetRestartUntil(t time.Time)
	ReactorLifecycleAdapter() any // Returns ReactorLifecycle (any to avoid importing plugin types)
	StartPeers() error
	// RebuildRunningPeers rebuilds the running config's peers and reconciles
	// the reactor against them. Called before StartPeers when a third-party
	// plugin declared filter insertions at Stage 1, which the first build
	// could not see.
	RebuildRunningPeers() error
	AddPeerLifecycleCallback(cb PeerLifecycleCallback)
	AddMessageCallback(cb MessageCallback)
	// Transaction protocol: verify config and return peer change count for budget estimation.
	PeerDiffCount(bgpTree map[string]any) (int, error)
	// VerifyPeerBFDProfiles refuses a peer whose `connection bfd { profile }`
	// the candidate bfd section (bfdData, empty when absent) cannot serve.
	VerifyPeerBFDProfiles(bgpTree map[string]any, bfdData string) error
	// Transaction protocol: apply config with journal wrapping for rollback support.
	ReconcilePeersWithJournal(bgpTree map[string]any, j ConfigJournal) error
}

// BGPBootstrap carries the config-load state the hub hands to the BGP reactor
// factory (createReactorFromCoordinator). It replaces a former string-keyed
// coordinator "extra" bag whose 9 values each had a known concrete type at both
// ends. Living in the leaf registry package lets the hub (writer) and bgp/config
// (reader) name it without an import cycle. Callback fields may be nil.
type BGPBootstrap struct {
	ConfigPath string          // config file path ("" or "-" for stdin)
	CLIPlugins []string        // plugin instance names from the config
	Store      storage.Storage // blob/file config store
	ChaosSeed  int64           // le chaos run fault-injection seed (0 = off)
	ChaosRate  float64         // le chaos run fault rate

	HealthPeerCallback PeerLifecycleCallback // health-revert peer observer
	// MRT message/peer bridges are NOT fields here: MRT self-registers them via
	// registry.SetMRTMessageCallback / SetMRTPeerCallback from its own init(), and
	// bgp/config reads them via the getters. Keeping them off BGPBootstrap is what
	// lets cmd/ze/hub stop importing internal/plugins/mrt (so //go:build ze_bgp can
	// drop MRT). Mirrors the RIB-dump provider seam above.
}

// CoordinatorAccessor provides the methods that plugins need from the Coordinator
// without importing the plugin package.
type CoordinatorAccessor interface {
	AttachReactor(r any) error
	DetachReactor(expected any) error
	RegisterReactor(name string, r any)
	Reactor(name string) any
	Bootstrap() BGPBootstrap
}

// ReactorFactoryFunc creates a BGP reactor from its exact selected running map.
// The map MUST be nonnil and already canonical; the factory MUST NOT substitute
// stored or bootstrap bytes. Registered by bgp/config for OnConfigure.
type ReactorFactoryFunc func(coord CoordinatorAccessor, tree map[string]any) (BGPReactorHandle, error)

var (
	reactorFactoryMu sync.RWMutex
	reactorFactory   ReactorFactoryFunc
)

// RegisterReactorFactory sets the BGP reactor factory function. The BGP
// config package MUST call it from init(); after Seal it panics and installs
// nothing.
func RegisterReactorFactory(fn ReactorFactoryFunc) {
	mu.RLock()
	defer mu.RUnlock()
	panicIfSealedLocked("RegisterReactorFactory", "reactor factory", "factory")
	reactorFactoryMu.Lock()
	defer reactorFactoryMu.Unlock()
	reactorFactory = fn
}

// GetReactorFactory returns the registered reactor factory, or nil.
func GetReactorFactory() ReactorFactoryFunc {
	reactorFactoryMu.RLock()
	defer reactorFactoryMu.RUnlock()
	return reactorFactory
}
