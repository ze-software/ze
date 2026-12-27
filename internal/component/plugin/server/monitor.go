// Design: docs/architecture/api/process-protocol.md — monitor client management
// Overview: server.go — Server struct holds MonitorManager
// Related: event_monitor.go — monitor event streaming handler

package server

import (
	"context"
	"net/netip"
	"sync"
	"sync/atomic"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/selector"
)

// MonitorClient represents an active monitor session.
type MonitorClient struct {
	id string
	// networkInstance scopes the monitor to one network instance ("" for the
	// default instance, or the named VRF). Events from any other instance are
	// never delivered to this client (AC-39).
	networkInstance string
	// peers is the `| limit peer` selection the stream opened with, parsed
	// once, or nil for every peer. The monitor's peer key accepts
	// address lists, globs and `as<N>` for the remote AS.
	peers *selector.Selector
	// subscriptions select the event types and the direction. They carry no
	// PeerFilter (NewMonitorClient refuses one): peers alone narrows the peers.
	subscriptions []*Subscription
	EventChan     chan string     // Buffered channel for formatted events.
	Ctx           context.Context // Client-scoped context for cancellation.
	Dropped       atomic.Uint64   // Count of events dropped due to full channel.
}

// NewMonitorClient creates a monitor client streaming the events subs select
// from the default network instance for the peers peers selects (nil for every
// peer), with the given buffer size. A subscription carrying a PeerFilter is a
// Ze defect: the monitor never reads it, so the constructor panics rather than
// stream the events of peers its caller meant to leave out.
// Caller MUST call MonitorManager.Remove(id) when done to release resources.
func NewMonitorClient(ctx context.Context, id string, peers *selector.Selector, subs []*Subscription, bufSize int) *MonitorClient {
	return NewMonitorClientForInstance(ctx, id, "", peers, subs, bufSize)
}

// NewMonitorClientForInstance creates a monitor client scoped to networkInstance
// ("" or "default" for the default instance, or a named VRF).
// Caller MUST call MonitorManager.Remove(id) when done to release resources.
func NewMonitorClientForInstance(ctx context.Context, id, instance string, peers *selector.Selector, subs []*Subscription, bufSize int) *MonitorClient {
	for _, sub := range subs {
		if sub.PeerFilter != nil {
			panic("BUG: monitor client " + id + ": a subscription carries a PeerFilter; a monitor narrows peers by its selector")
		}
	}
	if instance == networkinstance.DefaultName {
		instance = ""
	}
	return &MonitorClient{
		id:              id,
		networkInstance: instance,
		peers:           peers,
		subscriptions:   subs,
		EventChan:       make(chan string, bufSize),
		Ctx:             ctx,
	}
}

// wants reports whether the client streams an event of type et in namespace
// ns, traveling in direction dir, about peer. It runs per event for every
// registered monitor and allocates nothing: the selection was parsed when the
// stream opened.
func (mc *MonitorClient) wants(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peer *plugin.PeerInfo) bool {
	if !mc.wantsEvent(ns, et, dir) {
		return false
	}
	peerInstance := ""
	if peer != nil {
		peerInstance = peer.NetworkInstance
		if peerInstance == networkinstance.DefaultName {
			peerInstance = ""
		}
	}
	if peerInstance != mc.networkInstance {
		return false
	}
	if mc.peers == nil {
		return true
	}
	return dispatch.SelectorMatchesPeer(mc.peers, peer)
}

// wantsEvent reports whether one of the client's subscriptions selects the
// event type and direction, whatever the peer.
func (mc *MonitorClient) wantsEvent(ns events.NamespaceID, et events.EventTypeID, dir events.Direction) bool {
	for _, sub := range mc.subscriptions {
		if sub.matchesEvent(ns, et, dir) {
			return true
		}
	}
	return false
}

// monitorPeer is the peer the string-keyed Deliver and GetMatching name: its
// address, when peerAddr is one, and its name. They carry no AS, so a peer
// they name is in no AS: `as<N>` selects none of their events and `!as<N>`
// keeps all of them. The BGP event delivery passes the peer it holds to
// DeliverLazyTyped instead.
func monitorPeer(peerAddr, peerName string) plugin.PeerInfo {
	peer := plugin.PeerInfo{AddressStr: peerAddr, Name: peerName}
	if address, err := netip.ParseAddr(peerAddr); err == nil {
		peer.Address = address
	}
	return peer
}

// enqueue attempts a non-blocking send to the event channel.
func (mc *MonitorClient) enqueue(output string) {
	select {
	case mc.EventChan <- output:
	default: // channel full — backpressure drop
		mc.Dropped.Add(1)
	}
}

// MonitorManager manages active monitor clients.
// Parallel to SubscriptionManager (which manages plugin process subscriptions).
type MonitorManager struct {
	mu           sync.RWMutex
	monitors     map[string]*MonitorClient
	monitorCount atomic.Int64
}

// NewMonitorManager creates a new monitor manager.
func NewMonitorManager() *MonitorManager {
	return &MonitorManager{
		monitors: make(map[string]*MonitorClient),
	}
}

// Add registers a monitor client.
func (mm *MonitorManager) Add(mc *MonitorClient) {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	if _, exists := mm.monitors[mc.id]; !exists {
		mm.monitorCount.Add(1)
	}
	mm.monitors[mc.id] = mc
}

// Remove unregisters a monitor client by ID.
func (mm *MonitorManager) Remove(id string) {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	if _, exists := mm.monitors[id]; exists {
		mm.monitorCount.Add(-1)
	}
	delete(mm.monitors, id)
}

// Count returns the number of active monitors.
func (mm *MonitorManager) Count() int {
	mm.mu.RLock()
	defer mm.mu.RUnlock()
	return len(mm.monitors)
}

// HasMonitors returns true if any monitor clients are registered.
// Uses an atomic load instead of acquiring the mutex, making it suitable
// for hot-path early-exit checks.
func (mm *MonitorManager) HasMonitors() bool {
	return mm.monitorCount.Load() > 0
}

// GetMatching returns the monitors that stream the event: one of their
// subscriptions selects its type and direction, and their peer selection
// holds the peer at peerAddr named peerName (may be empty). The peer carries
// no AS (monitorPeer).
func (mm *MonitorManager) GetMatching(namespace, eventType, direction, peerAddr, peerName string) []*MonitorClient {
	peer := monitorPeer(peerAddr, peerName)
	return mm.getMatchingTyped(events.LookupNamespaceID(namespace), events.LookupEventTypeID(eventType), events.ParseDirection(direction), &peer)
}

// getMatchingTyped returns the monitors that stream the event, using
// pre-resolved typed IDs. Avoids the string-to-ID lookups in GetMatching.
func (mm *MonitorManager) getMatchingTyped(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peer *plugin.PeerInfo) []*MonitorClient {
	mm.mu.RLock()
	defer mm.mu.RUnlock()

	var result []*MonitorClient
	for _, mc := range mm.monitors {
		if mc.wants(ns, et, dir, peer) {
			result = append(result, mc)
		}
	}
	return result
}

// Deliver sends a formatted event to all matching monitors.
// Uses non-blocking send: if a monitor's channel is full, the event is dropped
// and the dropped counter is incremented (backpressure).
// The peer is the one at peerAddr named peerName (may be empty), and carries
// no AS (monitorPeer).
func (mm *MonitorManager) Deliver(namespace, eventType, direction, peerAddr, peerName, output string) {
	mm.DeliverInInstance(namespace, eventType, direction, "", peerAddr, peerName, output)
}

// DeliverInInstance sends a formatted event belonging to networkInstance to all
// matching monitors. Default-instance events pass "" or "default".
func (mm *MonitorManager) DeliverInInstance(namespace, eventType, direction, networkInstance, peerAddr, peerName, output string) {
	peer := monitorPeer(peerAddr, peerName)
	peer.NetworkInstance = networkInstance
	ns := events.LookupNamespaceID(namespace)
	et := events.LookupEventTypeID(eventType)
	dir := events.ParseDirection(direction)

	mm.mu.RLock()
	defer mm.mu.RUnlock()

	for _, mc := range mm.monitors {
		if mc.wants(ns, et, dir, &peer) {
			mc.enqueue(output)
		}
	}
}

// DeliverLazyTyped is the hot-path variant of Deliver. It accepts
// pre-resolved typed IDs, skipping the string-to-ID lookups and their
// associated global event registry RLock acquisitions, and the peer the event
// is about, whose address, name and AS a monitor's peer selection reads.
// Returns immediately via an atomic load when no monitors are registered (the
// common production case).
func (mm *MonitorManager) DeliverLazyTyped(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peer *plugin.PeerInfo, build func() string) {
	if mm.monitorCount.Load() == 0 {
		return
	}
	matches := mm.getMatchingTyped(ns, et, dir, peer)
	if len(matches) == 0 {
		return
	}
	output := build()
	for _, mc := range matches {
		mc.enqueue(output)
	}
}
