// Design: docs/architecture/core-design.md -- plugin coordinator for reactor-optional operation

package plugin

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"sync"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ErrNoReactor is returned by protocol-specific methods when no reactor is registered.
var ErrNoReactor = errors.New("no reactor loaded")

// ErrUnsupportedNetworkInstance is returned when a caller addresses a named
// network instance on a Coordinator whose attached BGP reactor does not
// implement multi-VRF routing.
var ErrUnsupportedNetworkInstance = errors.New("reactor does not support non-default network instance")

func unsupportedNetworkInstanceError(op, instance string) error {
	return fmt.Errorf("%s: network-instance %q: %w", op, instance, ErrUnsupportedNetworkInstance)
}

// Coordinator manages protocol reactors and shared plugin state.
// It holds the config tree, lifecycle signaling, and a registry of named
// protocol reactors. Protocol-specific methods delegate to the appropriate
// reactor, returning ErrNoReactor when absent.
//
// Any protocol (BGP, OSPF, IS-IS) registers its reactor via RegisterReactor.
// The BGP reactor also integrates via AttachReactor for ReactorLifecycle delegation.
//
// Created by the hub at startup. Safe for concurrent use.
type Coordinator struct {
	mu         sync.RWMutex
	configTree map[string]any
	reactors   map[string]any        // named protocol reactors (e.g., "bgp", "ospf")
	bootstrap  registry.BGPBootstrap // config-load state handed to the BGP reactor factory

	// cacheConsumers records every live cache-consumer declaration: plugin name
	// to its ack ordering (true = unordered). A config-path plugin declares this
	// in startup Stage 1, and the BGP reactor is built in the bgp plugin's
	// Stage 2 OnConfigure, so those declarations are all made while no reactor
	// is attached. Holding the set here and replaying it from AttachReactor is what
	// makes a declaration independent of that order; a plugin started later
	// declares straight onto the attached reactor and is recorded just the same.
	// Dropping the early ones left bgp-rs registered nowhere: the cache then
	// treated it as a FIFO consumer, and one cumulative ack evicted an entry
	// bgp-rs had batched but not yet forwarded.
	//
	// consumerMu covers the set AND the reactor calls it produces, so a
	// declaration reaches the reactor exactly once however it races attachment.
	// Lock order: consumerMu above mu above the reactor's own lock, never the
	// reverse. GetConfigTree, ReloadRunning and SetConfigTree call the attached
	// reactor with mu held, as AttachReactor and DetachReactor do, so a tree
	// written while DetachReactor hands the running map over cannot land on a
	// reactor that has already gone. A reactor MUST NOT call the Coordinator
	// under its own lock. Unregister retains its consumerMu-only callback scope.
	consumerMu     sync.Mutex
	cacheConsumers map[string]bool
}

// NewCoordinator creates a Coordinator with the given config tree.
func NewCoordinator(configTree map[string]any) *Coordinator {
	return &Coordinator{
		configTree: configTree,
		reactors:   make(map[string]any),
	}
}

// SetBootstrap stores the BGP bootstrap state. Used to pass typed config-load
// state from the hub to the BGP reactor factory without an import cycle
// (formerly a string-keyed extra bag).
func (c *Coordinator) SetBootstrap(bs registry.BGPBootstrap) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bootstrap = bs
}

// Bootstrap returns the stored BGP bootstrap state (zero value if unset).
func (c *Coordinator) Bootstrap() registry.BGPBootstrap {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.bootstrap
}

// RegisterReactor stores a named protocol reactor. Any protocol (BGP, OSPF,
// IS-IS) can register its reactor here. Callers retrieve it with Reactor()
// and type-assert to the protocol-specific interface they need.
// Pass nil to unregister.
//
// The name "bgp" uses the same owned attachment path as AttachReactor and
// DetachReactor, including cache replay and running-map handover.
func (c *Coordinator) RegisterReactor(name string, r any) {
	if name == "bgp" {
		var err error
		if r != nil {
			err = c.AttachReactor(r)
		} else if current := c.Reactor(name); current != nil {
			err = c.DetachReactor(current)
		}
		if err != nil {
			coordinatorLogger().Error("coordinator: bgp reactor rejected by RegisterReactor", "error", err, "code", report.CodeInternalDefect)
			report.RaiseErrorFix(pluginEventSource, report.CodeInternalDefect, name,
				"coordinator: bgp reactor rejected by RegisterReactor: "+err.Error(), "ze show errors")
		}
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if r == nil {
		delete(c.reactors, name)
	} else {
		c.reactors[name] = r
	}
}

// Reactor returns the named protocol reactor, or nil if not registered.
// Callers type-assert to the protocol-specific interface they need.
func (c *Coordinator) Reactor(name string) any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.reactors[name]
}

// AttachReactor publishes a prepared BGP reactor and replays cache declarations.
// r MUST be a nonnil pointer implementing ReactorLifecycle with a nonnil running
// map selected by its constructor. An attached owner MUST be detached first.
func (c *Coordinator) AttachReactor(r any) error {
	lifecycle, err := ownedReactorLifecycle(r)
	if err != nil {
		return err
	}
	c.consumerMu.Lock()
	defer c.consumerMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reactors["bgp"] != nil {
		return errors.New("coordinator: reactor already attached")
	}
	if lifecycle.GetConfigTree() == nil {
		return errors.New("coordinator: reactor has no selected running configuration")
	}
	// These calls take only the reactor map/cache locks and never re-enter the
	// coordinator. Publish last: readers cannot see incomplete cache replay.
	for name, unordered := range c.cacheConsumers {
		lifecycle.RegisterCacheConsumer(name, unordered)
	}
	c.reactors["bgp"] = r
	c.configTree = nil
	return nil
}

// DetachReactor retains the latest running map and removes only expected's
// attachment. A stale or unsupported identity MUST NOT remove another lifetime.
func (c *Coordinator) DetachReactor(expected any) error {
	lifecycle, err := ownedReactorLifecycle(expected)
	if err != nil {
		return err
	}
	c.consumerMu.Lock()
	defer c.consumerMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reactors["bgp"] != expected {
		return errors.New("coordinator: reactor attachment no longer matches owner")
	}
	c.configTree = lifecycle.GetConfigTree()
	delete(c.reactors, "bgp")
	return nil
}

func ownedReactorLifecycle(r any) (ReactorLifecycle, error) {
	lifecycle, ok := r.(ReactorLifecycle)
	if !ok {
		return nil, fmt.Errorf("coordinator: expected ReactorLifecycle, got %T", r)
	}
	value := reflect.ValueOf(r)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return nil, fmt.Errorf("coordinator: expected nonnil reactor pointer, got %T", r)
	}
	return lifecycle, nil
}

// getReactor returns the BGP reactor from the named map, or nil.
func (c *Coordinator) getReactor() ReactorLifecycle {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if r, ok := c.reactors["bgp"].(ReactorLifecycle); ok {
		return r
	}
	return nil
}

// FullReactor returns the underlying reactor adapter when set (which implements
// both ReactorLifecycle and BGPReactor), or the coordinator itself when no
// reactor is registered. This allows type assertions to BGPReactor to succeed
// when BGP is loaded.
func (c *Coordinator) FullReactor() ReactorLifecycle {
	if r := c.getReactor(); r != nil {
		return r
	}
	return c
}

// --- ReactorConfigurator ---

// GetConfigTree returns the internal running map; public consumers MUST project active data.
//
// The attached reactor HOLDS the running configuration, and this answers its
// tree rather than a second copy of it. The two were separate fields until
// 2026-09-13, and each of them missed what the other recorded: a reload wrote
// here alone, so the reactor's tree stayed at the one it was built with, while
// a runtime `create bgp peer` or `delete bgp peer` wrote there alone and this
// one never learned of it. A command handler reads the reactor's tree
// (Server.Reactor answers the adapter) and the reload decomposer read this
// one, so after a peer was deleted at runtime and `update bgp config` wrote the
// file, the next reload still saw that peer here and asked the reactor to
// remove one it was not running, which failed the whole transaction.
//
// The local field answers before a reactor attaches, and for a coordinator
// that never gets one.
func (c *Coordinator) GetConfigTree() map[string]any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if r, ok := c.reactors["bgp"].(ReactorLifecycle); ok {
		return r.GetConfigTree()
	}
	return c.configTree
}

// ReloadRunning answers the running config a reload compares candidate against.
// It asks the reactor where one is attached, for the reason above; with none,
// there is no runtime state to leave out and the local tree is the answer.
func (c *Coordinator) ReloadRunning(candidate map[string]any) map[string]any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if r, ok := c.reactors["bgp"].(ReactorLifecycle); ok {
		return r.ReloadRunning(candidate)
	}
	return c.configTree
}

// CreatedPeers answers the reactor's created peers. With no reactor attached
// nothing can have created one, so there are none.
func (c *Coordinator) CreatedPeers() map[netip.Addr]string {
	if r := c.getReactor(); r != nil {
		return r.CreatedPeers()
	}
	return nil
}

// RestoreCreatedPeers hands the created peers a compensation restores to the
// reactor. With no reactor attached there is no peer to mark or rebuild.
func (c *Coordinator) RestoreCreatedPeers(before map[string]any, created map[netip.Addr]string) error {
	if r := c.getReactor(); r != nil {
		return r.RestoreCreatedPeers(before, created)
	}
	return nil
}

// SetConfigTree replaces the running config tree after a successful reload. It
// writes the reactor's tree where one is attached, for the reason above.
func (c *Coordinator) SetConfigTree(tree map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r, ok := c.reactors["bgp"].(ReactorLifecycle); ok {
		r.SetConfigTree(tree)
		return
	}
	c.configTree = tree
}

// Reload reloads configuration. Delegates to reactor if present.
func (c *Coordinator) Reload() error {
	if r := c.getReactor(); r != nil {
		return r.Reload()
	}
	return nil
}

// VerifyConfig validates protocol-specific settings from a config tree.
func (c *Coordinator) VerifyConfig(configTree map[string]any) error {
	if r := c.getReactor(); r != nil {
		return r.VerifyConfig(configTree)
	}
	return nil
}

// ApplyConfigDiff applies incremental changes from a protocol config tree.
func (c *Coordinator) ApplyConfigDiff(configTree map[string]any) error {
	if r := c.getReactor(); r != nil {
		return r.ApplyConfigDiff(configTree)
	}
	return nil
}

// --- ReactorIntrospector ---

// Peers returns information about all configured peers.
func (c *Coordinator) Peers() []PeerInfo {
	if r := c.getReactor(); r != nil {
		return r.Peers()
	}
	return nil
}

// PeersInInstance returns information about peers configured in the given
// network instance ("" or "default" = default). When the attached reactor does
// not implement ReactorInstanceIntrospector, Peers() is filtered by each peer's
// normalized NetworkInstance.
func (c *Coordinator) PeersInInstance(networkInstance string) []PeerInfo {
	r := c.getReactor()
	if r == nil {
		return nil
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstanceIntrospector); ok {
		return ir.PeersInInstance(inst)
	}
	all := r.Peers()
	if len(all) == 0 {
		return nil
	}
	var filtered []PeerInfo
	for i := range all {
		if normalizeCapabilityInstance(all[i].NetworkInstance) == inst {
			filtered = append(filtered, all[i])
		}
	}
	return filtered
}

// Stats returns reactor-level statistics.
func (c *Coordinator) Stats() ReactorStats {
	if r := c.getReactor(); r != nil {
		return r.Stats()
	}
	return ReactorStats{}
}

// UpdateDelayStatus reports the startup convergence hold.
//
// With no reactor the answer says "not configured", which is the honest one: a
// coordinator that holds no reactor has no hold to report, and Configured false
// beside zero counts cannot be read as "holding".
func (c *Coordinator) UpdateDelayStatus() UpdateDelayStatus {
	if r := c.getReactor(); r != nil {
		return r.UpdateDelayStatus()
	}
	// Reason is NAMED rather than left empty. FullReactor answers the
	// Coordinator itself when no BGP reactor has registered, so the handler's
	// fail-closed guard does not fire in the window before registration, and an
	// empty Reason would be the one answer that carries no word for its state.
	return UpdateDelayStatus{Reason: UpdateDelayReasonNotReleased}
}

// --- ReactorPeerController ---

// Stop signals the reactor to shut down.
func (c *Coordinator) Stop() {
	if r := c.getReactor(); r != nil {
		r.Stop()
	}
}

// TeardownPeer closes a peer session with the NOTIFICATION code, subcode and
// Data field an operator named.
func (c *Coordinator) TeardownPeer(addr netip.Addr, code, subcode uint8, data []byte) error {
	return c.TeardownPeerInInstance("", addr, code, subcode, data)
}

// TeardownPeerInInstance closes a peer session in networkInstance ("" or
// "default" = default), keeping reactors["bgp"] single-entry.
func (c *Coordinator) TeardownPeerInInstance(networkInstance string, addr netip.Addr, code, subcode uint8, data []byte) error {
	r := c.getReactor()
	if r == nil {
		return ErrNoReactor
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstancePeerController); ok {
		return ir.TeardownPeerInInstance(inst, addr, code, subcode, data)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("teardown peer", inst)
	}
	return r.TeardownPeer(addr, code, subcode, data)
}

// DisablePeer holds a peer administratively down.
func (c *Coordinator) DisablePeer(addr netip.Addr, shutdownMsg string) error {
	return c.DisablePeerInInstance("", addr, shutdownMsg)
}

// DisablePeerInInstance holds a peer administratively down in networkInstance.
func (c *Coordinator) DisablePeerInInstance(networkInstance string, addr netip.Addr, shutdownMsg string) error {
	r := c.getReactor()
	if r == nil {
		return ErrNoReactor
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstancePeerController); ok {
		return ir.DisablePeerInInstance(inst, addr, shutdownMsg)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("disable peer", inst)
	}
	return r.DisablePeer(addr, shutdownMsg)
}

// EnablePeer releases a peer's administrative hold.
func (c *Coordinator) EnablePeer(addr netip.Addr) error {
	return c.EnablePeerInInstance("", addr)
}

// EnablePeerInInstance releases a peer's administrative hold in networkInstance.
func (c *Coordinator) EnablePeerInInstance(networkInstance string, addr netip.Addr) error {
	r := c.getReactor()
	if r == nil {
		return ErrNoReactor
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstancePeerController); ok {
		return ir.EnablePeerInInstance(inst, addr)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("enable peer", inst)
	}
	return r.EnablePeer(addr)
}

// PausePeer pauses reading from a specific peer's session.
func (c *Coordinator) PausePeer(ctx context.Context, addr netip.Addr, owner, connection uint64) error {
	return c.PausePeerInInstance(ctx, "", addr, owner, connection)
}

// PausePeerInInstance pauses reading from a peer's session in networkInstance.
func (c *Coordinator) PausePeerInInstance(ctx context.Context, networkInstance string, addr netip.Addr, owner, connection uint64) error {
	r := c.getReactor()
	if r == nil {
		return ErrNoReactor
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstancePeerController); ok {
		return ir.PausePeerInInstance(ctx, inst, addr, owner, connection)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("pause peer", inst)
	}
	return r.PausePeer(ctx, addr, owner, connection)
}

// ResumePeer resumes reading from a specific peer's session.
func (c *Coordinator) ResumePeer(ctx context.Context, addr netip.Addr, owner, connection uint64) error {
	return c.ResumePeerInInstance(ctx, "", addr, owner, connection)
}

// ResumePeerInInstance resumes reading from a peer's session in networkInstance.
func (c *Coordinator) ResumePeerInInstance(ctx context.Context, networkInstance string, addr netip.Addr, owner, connection uint64) error {
	r := c.getReactor()
	if r == nil {
		return ErrNoReactor
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstancePeerController); ok {
		return ir.ResumePeerInInstance(ctx, inst, addr, owner, connection)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("resume peer", inst)
	}
	return r.ResumePeer(ctx, addr, owner, connection)
}

// AddDynamicPeer adds a peer from a YANG-parsed config tree.
func (c *Coordinator) AddDynamicPeer(addr netip.Addr, tree map[string]any) error {
	return c.AddDynamicPeerInInstance("", addr, tree)
}

// AddDynamicPeerInInstance adds a peer from a YANG-parsed config tree in
// networkInstance.
func (c *Coordinator) AddDynamicPeerInInstance(networkInstance string, addr netip.Addr, tree map[string]any) error {
	r := c.getReactor()
	if r == nil {
		return ErrNoReactor
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstancePeerController); ok {
		return ir.AddDynamicPeerInInstance(inst, addr, tree)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("add dynamic peer", inst)
	}
	return r.AddDynamicPeer(addr, tree)
}

// RemovePeer removes a peer by address.
func (c *Coordinator) RemovePeer(addr netip.Addr) error {
	return c.RemovePeerInInstance("", addr)
}

// RemovePeerInInstance removes a peer by address in networkInstance.
func (c *Coordinator) RemovePeerInInstance(networkInstance string, addr netip.Addr) error {
	r := c.getReactor()
	if r == nil {
		return ErrNoReactor
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstancePeerController); ok {
		return ir.RemovePeerInInstance(inst, addr)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("remove peer", inst)
	}
	return r.RemovePeer(addr)
}

// FlushForwardPool blocks until all forward pool workers have drained.
func (c *Coordinator) FlushForwardPool(ctx context.Context) error {
	if r := c.getReactor(); r != nil {
		return r.FlushForwardPool(ctx)
	}
	return nil
}

// FlushForwardPoolPeer blocks until the forward pool worker for a specific peer has drained.
func (c *Coordinator) FlushForwardPoolPeer(ctx context.Context, addr string) error {
	return c.FlushForwardPoolPeerInInstance(ctx, "", addr)
}

// FlushForwardPoolPeerInInstance blocks until the forward pool worker for a
// peer in networkInstance has drained.
func (c *Coordinator) FlushForwardPoolPeerInInstance(ctx context.Context, networkInstance, addr string) error {
	r := c.getReactor()
	if r == nil {
		return ErrNoReactor
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstancePeerController); ok {
		return ir.FlushForwardPoolPeerInInstance(ctx, inst, addr)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("flush forward pool peer", inst)
	}
	return r.FlushForwardPoolPeer(ctx, addr)
}

// DrainPeerSync blocks until every Established peer has finished initial route
// sync. No-op without a reactor.
func (c *Coordinator) DrainPeerSync(ctx context.Context) error {
	if r := c.getReactor(); r != nil {
		return r.DrainPeerSync(ctx)
	}
	return nil
}

// --- ReactorStartupCoordinator ---

// SignalAPIReady signals that an API process is ready. No-op without reactor.
func (c *Coordinator) SignalAPIReady() {
	if r := c.getReactor(); r != nil {
		r.SignalAPIReady()
	}
}

// AddAPIProcessCount adds to the number of API processes to wait for. No-op without reactor.
func (c *Coordinator) AddAPIProcessCount(count int) {
	if r := c.getReactor(); r != nil {
		r.AddAPIProcessCount(count)
	}
}

// SignalPluginStartupComplete signals to the attached protocol reactor that
// all plugin startup phases have finished.
func (c *Coordinator) SignalPluginStartupComplete() error {
	if r := c.getReactor(); r != nil {
		return r.SignalPluginStartupComplete()
	}
	return nil
}

// SignalPeerAPIReady signals that a peer-specific API initialization is complete. No-op without reactor.
func (c *Coordinator) SignalPeerAPIReady(ctx context.Context, peerAddr string, sender Sender, initialReplay uint64) error {
	return c.SignalPeerAPIReadyInInstance(ctx, "", peerAddr, sender, initialReplay)
}

// SignalPeerAPIReadyInInstance signals peer-specific API readiness within
// networkInstance. No-op without reactor.
func (c *Coordinator) SignalPeerAPIReadyInInstance(ctx context.Context, networkInstance, peerAddr string, sender Sender, initialReplay uint64) error {
	r := c.getReactor()
	if r == nil {
		return nil
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstanceStartupCoordinator); ok {
		return ir.SignalPeerAPIReadyInInstance(ctx, inst, peerAddr, sender, initialReplay)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("signal peer API ready", inst)
	}
	return r.SignalPeerAPIReady(ctx, peerAddr, sender, initialReplay)
}

// SetPeerUpBarrier declares how many barrier plugins a peer's peer-up event is
// being delivered to. No-op without reactor.
func (c *Coordinator) SetPeerUpBarrier(peerAddr string, expected int) {
	c.SetPeerUpBarrierInInstance("", peerAddr, expected)
}

// SetPeerUpBarrierInInstance declares the peer-up barrier count for a peer in
// networkInstance. No-op without reactor.
func (c *Coordinator) SetPeerUpBarrierInInstance(networkInstance, peerAddr string, expected int) {
	r := c.getReactor()
	if r == nil {
		return
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstanceStartupCoordinator); ok {
		ir.SetPeerUpBarrierInInstance(inst, peerAddr, expected)
		return
	}
	if inst != "" {
		return
	}
	r.SetPeerUpBarrier(peerAddr, expected)
}

// SignalPeerUpBarrier records that one barrier plugin has taken delivery of a
// peer's peer-up event. No-op without reactor.
func (c *Coordinator) SignalPeerUpBarrier(peerAddr string) {
	c.SignalPeerUpBarrierInInstance("", peerAddr)
}

// SignalPeerUpBarrierInInstance records one barrier delivery for a peer in
// networkInstance. No-op without reactor.
func (c *Coordinator) SignalPeerUpBarrierInInstance(networkInstance, peerAddr string) {
	r := c.getReactor()
	if r == nil {
		return
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstanceStartupCoordinator); ok {
		ir.SignalPeerUpBarrierInInstance(inst, peerAddr)
		return
	}
	if inst != "" {
		return
	}
	r.SignalPeerUpBarrier(peerAddr)
}

// --- ReactorCacheCoordinator ---

// RegisterCacheConsumer initializes tracking for a cache-consumer plugin.
// The declaration is recorded whether or not a reactor is attached yet, and
// AttachReactor replays it: a plugin declares in startup Stage 1, and the BGP
// reactor does not exist until Stage 2 (see cacheConsumers).
func (c *Coordinator) RegisterCacheConsumer(name string, unordered bool) {
	c.consumerMu.Lock()
	defer c.consumerMu.Unlock()

	c.mu.Lock()
	if c.cacheConsumers == nil {
		c.cacheConsumers = make(map[string]bool, 4)
	}
	c.cacheConsumers[name] = unordered
	c.mu.Unlock()

	if r := c.getReactor(); r != nil {
		r.RegisterCacheConsumer(name, unordered)
	}
}

// UnregisterCacheConsumer removes a cache-consumer plugin. The recorded
// declaration is dropped too, so a later attachment does not resurrect a
// consumer that has gone.
func (c *Coordinator) UnregisterCacheConsumer(name string) {
	c.consumerMu.Lock()
	defer c.consumerMu.Unlock()

	c.mu.Lock()
	delete(c.cacheConsumers, name)
	c.mu.Unlock()

	if r := c.getReactor(); r != nil {
		r.UnregisterCacheConsumer(name)
	}
}

// ForwardUpdatesDirect forwards cached UPDATEs to explicit destinations.
// Returns ErrNoReactor when no BGP reactor is registered.
func (c *Coordinator) ForwardUpdatesDirect(updateIDs []uint64, destinations []netip.AddrPort, pluginName string, sender Sender) error {
	return c.ForwardUpdatesDirectInInstance("", updateIDs, destinations, pluginName, sender)
}

// ForwardUpdatesDirectInInstance forwards cached UPDATEs to explicit
// destinations within networkInstance.
func (c *Coordinator) ForwardUpdatesDirectInInstance(networkInstance string, updateIDs []uint64, destinations []netip.AddrPort, pluginName string, sender Sender) error {
	r := c.getReactor()
	if r == nil {
		return ErrNoReactor
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstanceCacheCoordinator); ok {
		return ir.ForwardUpdatesDirectInInstance(inst, updateIDs, destinations, pluginName, sender)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("forward updates direct", inst)
	}
	return r.ForwardUpdatesDirect(updateIDs, destinations, pluginName, sender)
}

// ReleaseUpdates acks cached UPDATEs for pluginName without forwarding.
// Returns ErrNoReactor when no BGP reactor is registered.
func (c *Coordinator) ReleaseUpdates(updateIDs []uint64, pluginName string) error {
	r := c.getReactor()
	if r == nil {
		return ErrNoReactor
	}
	return r.ReleaseUpdates(updateIDs, pluginName)
}

// --- ReactorRelayCoordinator ---

// RelayStoredRoute relays a plugin's stored routes to one destination peer.
// Returns ErrNoReactor when no BGP reactor is registered.
//
// This delegation is not optional plumbing: the plugin server holds the
// Coordinator as its ReactorLifecycle, so a coordinator method that does not
// exist makes the server's type assertion fail and the whole replay degrade to a
// per-route warning. ReactorLifecycle now composes ReactorRelayCoordinator so
// that omission is a compile error rather than a runtime one.
func (c *Coordinator) RelayStoredRoute(destination netip.Addr, routes []rpc.StoredRoute, sender Sender) error {
	return c.RelayStoredRouteInInstance("", destination, routes, sender)
}

// RelayStoredRouteInInstance relays stored routes to a destination peer within
// networkInstance.
func (c *Coordinator) RelayStoredRouteInInstance(networkInstance string, destination netip.Addr, routes []rpc.StoredRoute, sender Sender) error {
	r := c.getReactor()
	if r == nil {
		return ErrNoReactor
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := r.(ReactorInstanceRelayCoordinator); ok {
		return ir.RelayStoredRouteInInstance(inst, destination, routes, sender)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("relay stored route", inst)
	}
	return r.RelayStoredRoute(destination, routes, sender)
}
