// Design: docs/architecture/bgp/README.md -- single multi-VRF BGP Reactor with per-instance configuration and composite keys
// Overview: reactor.go -- Reactor struct and lifecycle
// Related: reactor_peers.go -- peer add/remove/lookup
// Related: reactor_connection.go -- per-instance listener attribution
// Related: reactor_address_watch.go -- shared address watch fan-out across instances

package reactor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// ErrInstanceNotFound is returned when an operation targets a named network
// instance that is not configured in the reactor.
var ErrInstanceNotFound = errors.New("network instance not configured in BGP reactor")

// unwrapTCPConn extracts the underlying *net.TCPConn from conn, unwrapping
// transport wrappers such as vrfnet's scopedConn (via NetConn).
func unwrapTCPConn(conn net.Conn) (*net.TCPConn, bool) {
	for conn != nil {
		if tcp, ok := conn.(*net.TCPConn); ok {
			return tcp, true
		}
		unwrapper, ok := conn.(interface{ NetConn() net.Conn })
		if !ok {
			return nil, false
		}
		next := unwrapper.NetConn()
		if next == conn {
			return nil, false
		}
		conn = next
	}
	return nil, false
}

// unwrapTCPAddr extracts the underlying *net.TCPAddr from addr, unwrapping
// vrfnet's InstanceAddr wrappers while preserving IPv6 zone information.
func unwrapTCPAddr(addr net.Addr) (*net.TCPAddr, bool) {
	for addr != nil {
		if tcp, ok := addr.(*net.TCPAddr); ok {
			return tcp, true
		}
		if unwrapper, ok := addr.(interface{ Unwrap() net.Addr }); ok {
			next := unwrapper.Unwrap()
			if next == addr {
				return nil, false
			}
			addr = next
			continue
		}
		if tagged, ok := addr.(vrfnet.InstanceAddr); ok {
			if ap, err := netip.ParseAddrPort(tagged.String()); err == nil {
				return net.TCPAddrFromAddrPort(ap), true
			}
		}
		return nil, false
	}
	return nil, false
}

// canonicalInstance normalizes the default instance spelling ("default" or "")
// to the canonical empty string "". Named VRF instances keep their name.
func canonicalInstance(instance string) string {
	if instance == "" {
		return ""
	}
	if instance == networkinstance.DefaultName {
		return ""
	}
	return instance
}

// metricInstanceLabel returns the Prometheus network_instance label value:
// "default" for the default instance and the VRF name for named instances.
func metricInstanceLabel(instance string) string {
	inst := canonicalInstance(instance)
	if inst == "" {
		return networkinstance.DefaultName
	}
	return inst
}

// operatorInstancePrefix returns the operator command prefix for an instance:
// "" for default, "network instance <name> " for named instances.
func operatorInstancePrefix(instance string) string {
	inst := canonicalInstance(instance)
	if inst == "" {
		return ""
	}
	return "network instance " + inst + " "
}

// peerKey is the composite key for a BGP peer inside a multi-VRF Reactor.
// Canonical instance "" is the default instance.
type peerKey struct {
	instance string
	addr     netip.AddrPort
}

// listenerKey is the composite key for a BGP listener inside a multi-VRF
// Reactor. Canonical instance "" is the default instance.
type listenerKey struct {
	instance string
	addr     string
}

// instanceListenerSpec is one (network-instance, local address, port) listening
// endpoint declared by a passive peer or dynamic group.
type instanceListenerSpec struct {
	instance string
	addr     netip.Addr
	port     int
}

// instanceBGPConfig holds per-instance BGP configuration and runtime state
// inside the single multi-VRF Reactor.
//
// For the default instance (Name == ""), the runtime maps live directly on
// Reactor (r.peers, r.listeners, r.replacements, r.passwordChanges,
// r.createdPeers, r.createdPeerMeta, r.bindFailures, r.dynamicGroups,
// r.routerIDs, r.sharedRouterID) so every existing default-instance caller and
// package test operates on the exact same storage without dual-map copies.
// Every named instance (Name != "") owns its own isolated maps and RFC 6286
// routerIDs claims inside its instanceBGPConfig.
type instanceBGPConfig struct {
	Name                string
	TableID             uint32
	VRFDevice           string
	MemberIfaces        []string
	Port                int
	RouterID            uint32
	LocalAS             uint32
	SharedRouterID      SharedRouterIDPolicy
	UpdateDelay         UpdateDelay
	DrainOnShutdownSec  uint32
	RestartUntil        time.Time
	ForwardingPreserved bool

	// Per-instance runtime state (populated for named instances; nil/unused for "").
	peers           map[netip.AddrPort]*Peer
	listeners       map[string]*Listener
	replacements    map[netip.AddrPort]*peerReplacement
	passwordChanges map[netip.Addr]uint64
	createdPeers    map[netip.Addr]string
	createdPeerMeta map[netip.Addr]createdPeerMeta
	bindFailures    map[listenerSpec]listenerFailure
	dynamicGroups   []*DynamicGroupConfig
	routerIDs       routerIDClaims
	sharedRouterID  atomic.Uint32
}

// vrfDeviceWaitState records why a named-instance vrffollow.Listener currently
// has no kernel socket. Guarded by Reactor.vrfWaitMu (leaf lock).
type vrfDeviceWaitState struct {
	vrfDevice string
	cause     error
}

// vrfSocketOpts holds the immutable socket options re-applied whenever a
// vrffollow.Listener opens or reopens a socket after VRF device recreation.
type vrfSocketOpts struct {
	md5Peers  []network.MD5Peer
	listenTTL uint8
	device    string
}

// vrfListenerFactory opens a vrffollow.Listener for a named network instance,
// applying TCP-MD5 keys and GTSM ListenTTL on every open and VRF recreation.
type vrfListenerFactory struct {
	r        *Reactor
	follower *vrffollow.Follower
	instance string
	lkey     string
	opts     *atomic.Pointer[vrfSocketOpts]
	openBase func(ctx context.Context, factory network.RealListenerFactory, nw, address string) (net.Listener, error)
}

func (f *vrfListenerFactory) Listen(_ context.Context, nw, address string) (net.Listener, error) {
	o := f.opts.Load()
	scope, err := networkinstance.NamedScope(o.device)
	if err != nil {
		return nil, err
	}
	endpoint, err := vrfnet.NewEndpoint(scope, address)
	if err != nil {
		return nil, err
	}
	key := listenerKey{instance: f.instance, addr: f.lkey}
	return vrffollow.ListenNowOrLater(vrffollow.ListenerInputs{
		Follower: f.follower,
		Endpoint: endpoint,
		Network:  nw,
		Open: func(openCtx context.Context, device, openNet, openAddr string) (net.Listener, error) {
			cur := f.opts.Load()
			rf := network.RealListenerFactory{
				MD5Peers:  cur.md5Peers,
				ListenTTL: cur.listenTTL,
				Device:    device,
			}
			if f.openBase != nil {
				return f.openBase(openCtx, rf, openNet, openAddr)
			}
			return rf.Listen(openCtx, openNet, openAddr)
		},
		Waiting: func(cause error) {
			f.r.recordVRFListenerWait(key, o.device, cause)
		},
	})
}

// recordVRFListenerWait updates the waiting state of a vrffollow listener.
// MUST NOT take r.mu (vrffollow.Listener calls Waiting inside ListenNowOrLater
// and Close, which callers invoke under r.mu).
func (r *Reactor) recordVRFListenerWait(key listenerKey, vrfDevice string, cause error) {
	r.vrfWaitMu.Lock()
	defer r.vrfWaitMu.Unlock()
	if cause == nil {
		delete(r.vrfListenerWaits, key)
		return
	}
	if r.vrfListenerWaits == nil {
		r.vrfListenerWaits = make(map[listenerKey]vrfDeviceWaitState)
	}
	r.vrfListenerWaits[key] = vrfDeviceWaitState{vrfDevice: vrfDevice, cause: cause}
}

// vrfListenerWaitFindings builds doctor findings for every named-instance
// listener currently waiting on an absent or failed VRF device.
// Safe to call with or without r.mu held (acquires only the leaf vrfWaitMu).
func (r *Reactor) vrfListenerWaitFindings() []diagnostic.Diagnostic {
	r.vrfWaitMu.Lock()
	if len(r.vrfListenerWaits) == 0 {
		r.vrfWaitMu.Unlock()
		return nil
	}
	type entry struct {
		key   listenerKey
		state vrfDeviceWaitState
	}
	entries := make([]entry, 0, len(r.vrfListenerWaits))
	for k, st := range r.vrfListenerWaits {
		entries = append(entries, entry{key: k, state: st})
	}
	r.vrfWaitMu.Unlock()

	slices.SortFunc(entries, func(a, b entry) int {
		if c := strings.Compare(a.key.instance, b.key.instance); c != 0 {
			return c
		}
		return strings.Compare(a.key.addr, b.key.addr)
	})

	rows := make([]diagnostic.Diagnostic, 0, len(entries))
	for _, e := range entries {
		var msg textbuf.Buffer
		msg.Str("BGP listener ").Str(e.key.addr).Str(" in network instance ").Str(e.key.instance).
			Str(" is waiting for VRF device ").Str(e.state.vrfDevice).Str(": ").Str(e.state.cause.Error()).
			Str(". Sessions in network instance ").Str(e.key.instance).Str(" will start automatically once the VRF device exists.")
		fix := "ze show network instance " + e.key.instance
		rows = append(rows, liveDiagnostic(codeDoctorBGPListenerDown, diagnostic.SeverityError, msg.String(), fix))
	}
	return rows
}

// SetVRFFollower injects a vrffollow.Follower for named-instance listeners.
// Used by tests to drive VRF device creation/deletion deterministically.
// MUST be called before StartWithContext or ConfigureInstance.
func (r *Reactor) SetVRFFollower(f *vrffollow.Follower) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.vrfFollower = f
}

// SetVRFLinkIndexes overrides vrffollow.LinkIndexes for the reactor's own
// vrffollow.Follower. Used by tests that let the reactor manage its Follower.
func (r *Reactor) SetVRFLinkIndexes(fn func() (map[string]int, error)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.vrfLinkIndexes = fn
}

// ensureVRFFollowerLocked returns the reactor's vrffollow.Follower, creating
// and starting one on first use for a named network instance. Caller MUST hold
// r.mu for writing.
func (r *Reactor) ensureVRFFollowerLocked() *vrffollow.Follower {
	if r.vrfFollower != nil {
		return r.vrfFollower
	}
	links := r.vrfLinkIndexes
	if links == nil {
		links = vrffollow.LinkIndexes
	}
	clk := r.clock
	if clk == nil {
		clk = clock.RealClock{}
	}
	f := vrffollow.NewFollower(vrffollow.FollowerInputs{
		Bus:   r.eventBus,
		Clock: clk,
		Links: links,
		Looked: func(err error) {
			if err != nil {
				reactorLogger().Warn("VRF device follower look failed",
					"code", diagnostic.CodeDoctorInternalDefect, "error", err, "fix", "ze show doctor")
			}
		},
		Unread: func(err error) {
			reactorLogger().Warn("VRF device follower could not read link event",
				"code", diagnostic.CodeDoctorInternalDefect, "error", err, "fix", "ze show doctor")
		},
	})
	r.vrfFollower = f
	r.vrfFollowerStop = f.Start()
	return f
}

// stopVRFFollower stops the reactor-owned vrffollow.Follower, if started.
// MUST be called without r.mu held (stop waits for the follower worker).
func (r *Reactor) stopVRFFollower() {
	r.mu.Lock()
	stop := r.vrfFollowerStop
	r.vrfFollowerStop = nil
	r.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// ConfigureInstance adds or updates a BGP network instance inside this single
// Reactor without disturbing peers or listeners of any other instance.
//
// Canonical "" or "default" configures the default instance (tableID defaults
// to networkinstance.DefaultTableID, vrfDevice must be empty). A named instance
// requires a non-zero tableID and binds sockets to vrfDevice (defaulting to
// instance when empty). Publishes ribpolicy.PublishLocalOriginAS(tableID, localAS)
// and clears any previous tableID when the table changes or localAS becomes 0.
func (r *Reactor) ConfigureInstance(instance string, tableID uint32, vrfDevice string, members []string, cfg *Config) error {
	inst := canonicalInstance(instance)
	if inst == "" {
		if tableID == 0 {
			tableID = networkinstance.DefaultTableID
		}
		vrfDevice = ""
	} else {
		if tableID == 0 {
			return fmt.Errorf("bgp network instance %q requires a non-zero routing table ID", inst)
		}
		if vrfDevice == "" {
			vrfDevice = inst
		}
	}

	r.mu.Lock()
	if r.instances == nil {
		r.instances = make(map[string]*instanceBGPConfig)
	}
	existing := r.instances[inst]
	var prevTableID uint32
	if existing != nil {
		prevTableID = existing.TableID
	} else {
		existing = &instanceBGPConfig{Name: inst}
		if inst != "" {
			existing.peers = make(map[netip.AddrPort]*Peer)
			existing.listeners = make(map[string]*Listener)
		}
		r.instances[inst] = existing
		r.updateDelayOf(inst).instanceReturned()
	}

	existing.TableID = tableID
	existing.VRFDevice = vrfDevice
	existing.MemberIfaces = slices.Clone(members)

	if cfg != nil {
		existing.Port = cfg.Port
		existing.RouterID = cfg.RouterID
		existing.LocalAS = cfg.LocalAS
		existing.SharedRouterID = cfg.SharedRouterID
		existing.UpdateDelay = cfg.UpdateDelay
		existing.DrainOnShutdownSec = cfg.DrainOnShutdownSec
		existing.RestartUntil = cfg.RestartUntil
		existing.ForwardingPreserved = cfg.ForwardingPreserved
		if inst == "" {
			r.config.Port = cfg.Port
			r.config.RouterID = cfg.RouterID
			r.config.LocalAS = cfg.LocalAS
			r.config.SharedRouterID = cfg.SharedRouterID
			r.config.UpdateDelay = cfg.UpdateDelay
			r.config.DrainOnShutdownSec = cfg.DrainOnShutdownSec
			r.config.RestartUntil = cfg.RestartUntil
			r.config.ForwardingPreserved = cfg.ForwardingPreserved
			r.sharedRouterID.Store(uint32(cfg.SharedRouterID))
		} else {
			existing.sharedRouterID.Store(uint32(cfg.SharedRouterID))
		}
	}

	if prevTableID != 0 && prevTableID != tableID {
		ribpolicy.PublishLocalOriginAS(prevTableID, 0)
	}
	ribpolicy.PublishLocalOriginAS(tableID, existing.LocalAS)

	if r.rmetrics != nil {
		r.rmetrics.setInfoForInstance(inst, localRouterIDString(existing.RouterID), textbuf.StringUint(uint64(existing.LocalAS)))
		r.rmetrics.peersConfigured.With(metricInstanceLabel(inst)).Set(float64(len(r.peerMapLocked(inst))))
	}
	r.mu.Unlock()

	if inst != "" && prevTableID != tableID {
		r.clearInstanceDrainScope(inst)
	}
	return nil
}

// RemoveInstance tears down every peer, listener, dynamic group, router-ID
// claim, and published local origin AS belonging to instance, leaving the
// default instance and every other named instance untouched.
func (r *Reactor) RemoveInstance(instance string) error {
	inst := canonicalInstance(instance)
	if inst == "" {
		return errors.New("bgp reactor: cannot remove the default network instance")
	}

	ceaseSubcode := message.NotifyCeasePeerDeconfigured
	if r.isInstanceDraining(inst) {
		ceaseSubcode = message.NotifyCeaseAdminShutdown
	}

	r.mu.Lock()
	ic, exists := r.instances[inst]
	if !exists {
		r.mu.Unlock()
		return ErrInstanceNotFound
	}

	// Collect removals for all peers in this instance.
	removals := make([]peerRemoval, 0, len(ic.peers))
	keys := make([]netip.AddrPort, 0, len(ic.peers))
	for k := range ic.peers {
		keys = append(keys, k)
	}
	for _, k := range keys {
		peer := ic.peers[k]
		removals = append(removals, r.removePeerInInstanceLocked(inst, k, peer, ceaseSubcode))
	}

	// Stop all remaining listeners in this instance.
	for lkey, listener := range ic.listeners {
		listener.Stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = listener.Wait(waitCtx)
		cancel()
		delete(ic.listeners, lkey)
	}
	clear(ic.bindFailures)
	ic.dynamicGroups = nil

	// Clear any vrffollow waiting state recorded for this instance.
	r.vrfWaitMu.Lock()
	for k := range r.vrfListenerWaits {
		if k.instance == inst {
			delete(r.vrfListenerWaits, k)
		}
	}
	r.vrfWaitMu.Unlock()

	// Clear local origin AS for this instance's routing table.
	if ic.TableID != 0 {
		ribpolicy.PublishLocalOriginAS(ic.TableID, 0)
	}
	if r.rmetrics != nil {
		r.rmetrics.deleteInstanceSeries(inst)
	}

	delete(r.instances, inst)
	r.updateDelayOf(inst).instanceRemoved()
	r.publishPeersLocked()
	r.mu.Unlock()

	if len(removals) > 0 {
		r.completeRemovals(removals...)
	} else {
		r.mu.Lock()
		if r.deliveryPublished {
			r.publishDeliveryGraphLocked()
		}
		r.mu.Unlock()
	}
	r.withdrawGTSMInstance(inst)
	r.clearInstanceDrainScope(inst)
	return nil
}

// AddPeerInInstance adds settings to instance inside this Reactor.
func (r *Reactor) AddPeerInInstance(instance string, settings *PeerSettings) error {
	settings.NetworkInstance = canonicalInstance(instance)
	return r.AddPeer(settings)
}

// RemovePeerInInstance removes the peer at addr from instance inside this Reactor.
func (r *Reactor) RemovePeerInInstance(instance string, addr netip.Addr) error {
	_, err := r.removePeerInInstanceAt(canonicalInstance(instance), addr)
	return err
}

// PeersInInstance returns all peers configured in instance.
func (r *Reactor) PeersInInstance(instance string) []*Peer {
	inst := canonicalInstance(instance)
	r.mu.RLock()
	defer r.mu.RUnlock()
	pm := r.peerMapLocked(inst)
	peers := make([]*Peer, 0, len(pm))
	for _, p := range pm {
		peers = append(peers, p)
	}
	return peers
}

// SetDynamicGroupsInInstance installs the dynamic groups for instance, closes
// any dynamic peer whose group departed, and reconciles instance listeners.
//
// It also closes a member whose group no longer permits a retention it did, as the
// instance's reconcile removes a configured peer that changed: the removal ends
// what plugins retain of the member's paths.
func (r *Reactor) SetDynamicGroupsInInstance(instance string, groups []*DynamicGroupConfig) {
	r.replaceDynamicGroupsInInstance(canonicalInstance(instance), groups, false)
}

// restoreDynamicGroupsInInstance puts groups back when a commit is refused. The groups
// it replaces were never committed, so what they permitted closes no member that has
// been there since before them. A member built from them that the restored ones do not
// permit is closed.
func (r *Reactor) restoreDynamicGroupsInInstance(inst string, groups []*DynamicGroupConfig) {
	r.replaceDynamicGroupsInInstance(inst, groups, true)
}

func (r *Reactor) replaceDynamicGroupsInInstance(inst string, groups []*DynamicGroupConfig, refused bool) {
	r.mu.Lock()
	var previous []*DynamicGroupConfig
	if !refused {
		previous = r.dynamicGroupsLocked(inst)
	}
	r.installDynamicGroupsInInstanceLocked(inst, groups)
	keepGroups := make(map[string]*DynamicGroupConfig, len(groups))
	for _, g := range groups {
		if g != nil {
			keepGroups[g.GroupName] = g
		}
	}
	var removals []peerRemoval
	for _, peer := range r.peerMapLocked(inst) {
		settings := peer.Settings()
		if !settings.IsDynamic {
			continue
		}
		if g := keepGroups[settings.GroupName]; g != nil && g.keepsRetention(settings, previous) {
			continue
		}
		removals = append(removals, r.removeDynamicPeer(peer, message.NotifyCeaseOtherConfigChange))
	}
	if len(removals) > 0 {
		r.publishPeersLocked()
	}
	r.mu.Unlock()

	if len(removals) > 0 {
		r.completeRemovals(removals...)
	}
}

// SetInstanceRestartMarker sets the GR restart deadline and forwarding-state
// flag for instance. Safe for concurrent use.
func (r *Reactor) SetInstanceRestartMarker(instance string, until time.Time, forwardingPreserved bool) {
	inst := canonicalInstance(instance)
	r.mu.Lock()
	defer r.mu.Unlock()
	if inst == "" {
		r.config.RestartUntil = until
		r.config.ForwardingPreserved = forwardingPreserved
	}
	if ic := r.instances[inst]; ic != nil {
		ic.RestartUntil = until
		ic.ForwardingPreserved = forwardingPreserved
	}
}

// --- Internal per-instance accessors (caller holds r.mu unless noted) ---

func (r *Reactor) instanceConfigLocked(instance string) *instanceBGPConfig {
	inst := canonicalInstance(instance)
	if r.instances == nil {
		return nil
	}
	return r.instances[inst]
}

func (r *Reactor) peerMapLocked(instance string) map[netip.AddrPort]*Peer {
	inst := canonicalInstance(instance)
	if inst == "" {
		return r.peers
	}
	if ic := r.instances[inst]; ic != nil {
		return ic.peers
	}
	return nil
}

func (r *Reactor) listenerMapLocked(instance string) map[string]*Listener {
	inst := canonicalInstance(instance)
	if inst == "" {
		return r.listeners
	}
	if ic := r.instances[inst]; ic != nil {
		return ic.listeners
	}
	return nil
}

func (r *Reactor) replacementsLocked(instance string) map[netip.AddrPort]*peerReplacement {
	inst := canonicalInstance(instance)
	if inst == "" {
		return r.replacements
	}
	if ic := r.instances[inst]; ic != nil {
		return ic.replacements
	}
	return nil
}

func (r *Reactor) setReplacementsLocked(instance string, m map[netip.AddrPort]*peerReplacement) {
	inst := canonicalInstance(instance)
	if inst == "" {
		r.replacements = m
		return
	}
	if ic := r.instances[inst]; ic != nil {
		ic.replacements = m
	}
}

func (r *Reactor) passwordChangesLocked(instance string) map[netip.Addr]uint64 {
	inst := canonicalInstance(instance)
	if inst == "" {
		return r.passwordChanges
	}
	if ic := r.instances[inst]; ic != nil {
		return ic.passwordChanges
	}
	return nil
}

func (r *Reactor) setPasswordChangesLocked(instance string, m map[netip.Addr]uint64) {
	inst := canonicalInstance(instance)
	if inst == "" {
		r.passwordChanges = m
		return
	}
	if ic := r.instances[inst]; ic != nil {
		ic.passwordChanges = m
	}
}

func (r *Reactor) bindFailuresLocked(instance string) map[listenerSpec]listenerFailure {
	inst := canonicalInstance(instance)
	if inst == "" {
		return r.bindFailures
	}
	if ic := r.instances[inst]; ic != nil {
		return ic.bindFailures
	}
	return nil
}

func (r *Reactor) setBindFailuresLocked(instance string, m map[listenerSpec]listenerFailure) {
	inst := canonicalInstance(instance)
	if inst == "" {
		r.bindFailures = m
		return
	}
	if ic := r.instances[inst]; ic != nil {
		ic.bindFailures = m
	}
}

func (r *Reactor) dynamicGroupsLocked(instance string) []*DynamicGroupConfig {
	inst := canonicalInstance(instance)
	if inst == "" {
		return r.dynamicGroups
	}
	if ic := r.instances[inst]; ic != nil {
		return ic.dynamicGroups
	}
	return nil
}

func (r *Reactor) setDynamicGroupsLocked(instance string, groups []*DynamicGroupConfig) {
	inst := canonicalInstance(instance)
	if inst == "" {
		r.dynamicGroups = groups
		return
	}
	if ic := r.instances[inst]; ic != nil {
		ic.dynamicGroups = groups
	}
}

func (r *Reactor) createdPeersLocked(instance string) map[netip.Addr]string {
	inst := canonicalInstance(instance)
	if inst == "" {
		return r.createdPeers
	}
	if ic := r.instances[inst]; ic != nil {
		return ic.createdPeers
	}
	return nil
}

func (r *Reactor) ensureCreatedPeersLocked(instance string) map[netip.Addr]string {
	inst := canonicalInstance(instance)
	if inst == "" {
		if r.createdPeers == nil {
			r.createdPeers = make(map[netip.Addr]string)
		}
		return r.createdPeers
	}
	if ic := r.instances[inst]; ic != nil {
		if ic.createdPeers == nil {
			ic.createdPeers = make(map[netip.Addr]string)
		}
		return ic.createdPeers
	}
	return nil
}

func (r *Reactor) createdPeerMetaLocked(instance string) map[netip.Addr]createdPeerMeta {
	inst := canonicalInstance(instance)
	if inst == "" {
		return r.createdPeerMeta
	}
	if ic := r.instances[inst]; ic != nil {
		return ic.createdPeerMeta
	}
	return nil
}

func (r *Reactor) ensureCreatedPeerMetaLocked(instance string) map[netip.Addr]createdPeerMeta {
	inst := canonicalInstance(instance)
	if inst == "" {
		if r.createdPeerMeta == nil {
			r.createdPeerMeta = make(map[netip.Addr]createdPeerMeta)
		}
		return r.createdPeerMeta
	}
	if ic := r.instances[inst]; ic != nil {
		if ic.createdPeerMeta == nil {
			ic.createdPeerMeta = make(map[netip.Addr]createdPeerMeta)
		}
		return ic.createdPeerMeta
	}
	return nil
}

// routerIDsForLocked returns the RFC 6286 router-ID claim table for instance.
// Caller MUST hold r.mu (Lock or RLock).
func (r *Reactor) routerIDsForLocked(instance string) *routerIDClaims {
	inst := canonicalInstance(instance)
	if inst == "" {
		return &r.routerIDs
	}
	if ic := r.instances[inst]; ic != nil {
		return &ic.routerIDs
	}
	return &r.routerIDs
}

// routerIDsFor returns the RFC 6286 router-ID claim table for instance.
// Safe for concurrent use without holding r.mu.
func (r *Reactor) routerIDsFor(instance string) *routerIDClaims {
	inst := canonicalInstance(instance)
	if inst == "" {
		return &r.routerIDs
	}
	r.mu.RLock()
	claims := r.routerIDsForLocked(inst)
	r.mu.RUnlock()
	return claims
}

// sharedRouterIDPolicyFor returns the RFC 6286 shared router-ID policy for instance.
// Safe for concurrent use without holding r.mu.
func (r *Reactor) sharedRouterIDPolicyFor(instance string) SharedRouterIDPolicy {
	inst := canonicalInstance(instance)
	if inst == "" {
		return r.sharedRouterIDPolicy()
	}
	r.mu.RLock()
	ic := r.instances[inst]
	r.mu.RUnlock()
	if ic != nil {
		return SharedRouterIDPolicy(ic.sharedRouterID.Load()) //nolint:gosec // ConfigureInstance stores only a SharedRouterIDPolicy
	}
	return r.sharedRouterIDPolicy()
}

// instanceRestartFlags returns the GR restart deadline and forwarding-state
// flag for instance. Safe for concurrent use without holding r.mu.
func (r *Reactor) instanceRestartFlags(instance string) (time.Time, bool) {
	inst := canonicalInstance(instance)
	if inst == "" {
		if r.config == nil {
			return time.Time{}, false
		}
		return r.config.RestartUntil, r.config.ForwardingPreserved
	}
	r.mu.RLock()
	ic := r.instances[inst]
	var until time.Time
	var preserved bool
	if ic != nil {
		until = ic.RestartUntil
		preserved = ic.ForwardingPreserved
	}
	r.mu.RUnlock()
	return until, preserved
}

func (r *Reactor) instanceVRFDeviceLocked(instance string) string {
	inst := canonicalInstance(instance)
	if inst == "" {
		return ""
	}
	if ic := r.instances[inst]; ic != nil && ic.VRFDevice != "" {
		return ic.VRFDevice
	}
	return inst
}

func (r *Reactor) instanceVRFDevice(instance string) string {
	inst := canonicalInstance(instance)
	if inst == "" {
		return ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.instanceVRFDeviceLocked(inst)
}

func (r *Reactor) instancePortLocked(instance string) int {
	inst := canonicalInstance(instance)
	if inst != "" {
		if ic := r.instances[inst]; ic != nil && ic.Port != 0 {
			return ic.Port
		}
	}
	if r.config != nil && r.config.Port != 0 {
		return r.config.Port
	}
	return DefaultBGPPort
}

// activeInstancesLocked returns canonical names of every active instance,
// always starting with "" (default) followed by sorted named instances.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) activeInstancesLocked() []string {
	out := make([]string, 0, 1+len(r.instances))
	out = append(out, "")
	var named []string
	for name := range r.instances {
		if name == "" {
			continue
		}
		named = append(named, name)
	}
	slices.Sort(named)
	return append(out, named...)
}

// activeInstances returns canonical names of every active instance.
// Safe for concurrent use; MUST NOT be called with r.mu held.
func (r *Reactor) activeInstances() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.activeInstancesLocked()
}

// forEachPeerLocked invokes fn for every peer across the default instance and
// all configured named instances. Caller MUST hold r.mu (read or write).
func (r *Reactor) forEachPeerLocked(fn func(peerKey, *Peer)) {
	for addr, peer := range r.peers {
		fn(peerKey{instance: "", addr: addr}, peer)
	}
	for name, ic := range r.instances {
		if name == "" {
			continue
		}
		for addr, peer := range ic.peers {
			fn(peerKey{instance: name, addr: addr}, peer)
		}
	}
}

// forEachListenerLocked invokes fn for every multi-listener across the default
// instance and all configured named instances. Caller MUST hold r.mu (read or write).
func (r *Reactor) forEachListenerLocked(fn func(listenerKey, *Listener)) {
	for addr, l := range r.listeners {
		fn(listenerKey{instance: "", addr: addr}, l)
	}
	for name, ic := range r.instances {
		if name == "" {
			continue
		}
		for addr, l := range ic.listeners {
			fn(listenerKey{instance: name, addr: addr}, l)
		}
	}
}

// totalPeerCountLocked returns the total number of peers across all instances.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) totalPeerCountLocked() int {
	n := len(r.peers)
	for name, ic := range r.instances {
		if name == "" {
			continue
		}
		n += len(ic.peers)
	}
	return n
}

// allListenerSpecsLocked returns every declared listening endpoint across all
// instances. Caller MUST hold r.mu (read or write).
func (r *Reactor) allListenerSpecsLocked() []instanceListenerSpec {
	var all []instanceListenerSpec
	for _, inst := range r.activeInstancesLocked() {
		for _, spec := range r.listenerSpecsInInstance(inst) {
			all = append(all, instanceListenerSpec{instance: inst, addr: spec.addr, port: spec.port})
		}
	}
	return all
}

// listenerSpecsInInstance returns unique (local address, port) pairs for one
// network instance. Caller MUST hold r.mu (read or write).
func (r *Reactor) listenerSpecsInInstance(instance string) []listenerSpec {
	inst := canonicalInstance(instance)
	seen := make(map[string]struct{})
	var specs []listenerSpec
	add := func(s *PeerSettings) {
		if s == nil {
			return
		}
		if !s.LocalAddress.IsValid() {
			return
		}
		if !s.Connection.IsPassive() {
			return
		}
		listenPort := r.peerListenPort(s)
		lkey := net.JoinHostPort(s.LocalAddress.String(), strconv.Itoa(listenPort))
		if _, ok := seen[lkey]; ok {
			return
		}
		seen[lkey] = struct{}{}
		specs = append(specs, listenerSpec{addr: s.LocalAddress, port: listenPort})
	}
	for _, peer := range r.peerMapLocked(inst) {
		add(peer.Settings())
	}
	for _, dg := range r.dynamicGroupsLocked(inst) {
		add(dg.Settings)
	}
	return specs
}

// --- Peer instance helpers ---

// networkInstance returns the canonical network instance of p ("" for default).
func (p *Peer) networkInstance() string {
	p.mu.RLock()
	inst := canonicalInstance(p.settings.NetworkInstance)
	p.mu.RUnlock()
	return inst
}

// networkInstanceLabel returns the Prometheus network_instance label of p
// ("default" for the default instance, or the VRF name).
func (p *Peer) networkInstanceLabel() string {
	return metricInstanceLabel(p.networkInstance())
}

// vrfDevice returns the VRF device name for p, or "" for the default instance.
func (p *Peer) vrfDevice() string {
	p.mu.RLock()
	inst := canonicalInstance(p.settings.NetworkInstance)
	r := p.reactor
	p.mu.RUnlock()
	if inst == "" {
		return ""
	}
	if r != nil {
		return r.instanceVRFDevice(inst)
	}
	return inst
}

// fwdKey returns the composite forward-pool key for p.
func (p *Peer) fwdKey() fwdKey {
	p.mu.RLock()
	key := fwdKeyForSettings(p.settings)
	p.mu.RUnlock()
	return key
}

// fwdKeyForSettings returns the composite forward-pool key of the peer s
// configures. Every rail that queues work for a peer keys it by this value, so
// one peer has one worker and its writes stay in order. The instance, address
// and port are set before the peer is added and never written after, so a
// caller may read them without Peer.mu.
func fwdKeyForSettings(s *PeerSettings) fwdKey {
	return fwdKey{instance: canonicalInstance(s.NetworkInstance), peerAddr: s.PeerKey()}
}

// validateInstanceExistsLocked returns an error if a named instance has not
// been configured via ConfigureInstance. Caller MUST hold r.mu.
func (r *Reactor) validateInstanceExistsLocked(instance string) error {
	inst := canonicalInstance(instance)
	if inst == "" {
		return nil
	}
	if r.instances != nil {
		if r.instances[inst] != nil {
			return nil
		}
	}
	return opererr.Wrap(ErrInstanceNotFound,
		"BGP network instance "+inst+" is not configured",
		"Peers cannot be added to a network instance before its BGP instance is configured.",
		"set network instance "+inst+" bgp router-id <address>",
	)
}
