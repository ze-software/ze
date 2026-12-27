// Design: docs/architecture/config/syntax.md -- the network instance a listener opens in
// Overview: listener.go -- ListenerEndpoint, which carries the instance
// Related: loader_extract.go -- ServerEndpoint, what a service reads of its entries

package config

import (
	"sync"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// listenerInstanceLeaf is the leaf of a listener entry that names its instance.
const listenerInstanceLeaf = "network-instance"

// Endpoint is the socket of the entry: its address in the network instance the
// entry names. An entry with no network-instance is in the default instance, which
// is the default of the leaf.
func (e ServerEndpoint) Endpoint() (vrfnet.Endpoint, error) {
	var named *string
	if e.Instance != "" {
		named = &e.Instance
	}
	scope, err := ni.ScopeFromWire(named)
	if err != nil {
		return vrfnet.Endpoint{}, err
	}
	return vrfnet.NewEndpoint(scope, e.Listen())
}

// listenerInstances holds the ze:listener services that can open their sockets
// in a named network instance. Guarded by listenerInstancesMu.
var (
	listenerInstancesMu sync.RWMutex
	listenerInstances   = map[string]struct{}{}
)

// RegisterListenerInstances records that a named ze:listener service opens each
// socket in the network instance its entry names. A service that does not
// register opens every socket in the default instance.
//
// Like RegisterListenerFreebind, it is called from the service's own register
// file, and it states what the service's socket code already does.
func RegisterListenerInstances(serviceName string) {
	listenerInstancesMu.Lock()
	listenerInstances[serviceName] = struct{}{}
	listenerInstancesMu.Unlock()
}

// listenerInstancesFor reports whether a named service registered with
// RegisterListenerInstances; the ListenerService built for it carries the
// answer. Safe for concurrent use.
func listenerInstancesFor(serviceName string) bool {
	listenerInstancesMu.RLock()
	defer listenerInstancesMu.RUnlock()
	_, ok := listenerInstances[serviceName]
	return ok
}

// ListenerLoopbackClamp reports whether a service's configuration container
// forces every server entry to bind on loopback (127.0.0.1) regardless of the
// entry's written ip leaf (for example, web with `insecure true` or MCP without
// `bind-remote true`). When clamped is true, reason explains why the service
// serves loopback only and fix names the command that lifts the clamp.
type ListenerLoopbackClamp func(serviceTree *Tree) (clamped bool, reason, fix string)

var (
	listenerLoopbackClampsMu sync.RWMutex
	listenerLoopbackClamps   = map[string]ListenerLoopbackClamp{}
)

// RegisterListenerLoopbackClamp records a service-owned predicate reporting
// when its container forces every server entry to bind on loopback. Passing nil
// removes any previous registration for serviceName. Safe for concurrent use.
func RegisterListenerLoopbackClamp(serviceName string, fn ListenerLoopbackClamp) {
	listenerLoopbackClampsMu.Lock()
	defer listenerLoopbackClampsMu.Unlock()
	if fn == nil {
		delete(listenerLoopbackClamps, serviceName)
		return
	}
	listenerLoopbackClamps[serviceName] = fn
}

// ListenerLoopbackClamped checks whether serviceName's registered loopback
// clamp forces entries under serviceTree to bind on loopback. Safe for
// concurrent use.
func ListenerLoopbackClamped(serviceName string, serviceTree *Tree) (clamped bool, reason, fix string) {
	listenerLoopbackClampsMu.RLock()
	fn := listenerLoopbackClamps[serviceName]
	listenerLoopbackClampsMu.RUnlock()
	if fn == nil {
		return false, "", ""
	}
	return fn(serviceTree)
}

// InstanceName is the network instance the socket opens in, "default" for an
// endpoint that names none.
func (e ListenerEndpoint) InstanceName() string {
	if e.Instance == "" {
		return ni.DefaultName
	}
	return e.Instance
}

// Device is the VRF device the socket is bound to, empty for the default
// instance, which has no device. It does not check that the config declares the
// instance.
func (e ListenerEndpoint) Device() string {
	if name := e.InstanceName(); name != ni.DefaultName {
		return name
	}
	return ""
}

// endpointPlace says where an endpoint binds: its address and port, and its
// instance when that is not the default one.
func endpointPlace(e ListenerEndpoint) string {
	place := endpointHostPort(e)
	device := e.Device()
	if device == "" {
		return place
	}
	var tb textbuf.Buffer
	return tb.Str(place).Str(" in network instance ").Str(device).String()
}
