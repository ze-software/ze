// Design: docs/architecture/config/syntax.md -- the network instance a listener opens in
// Overview: listener.go -- ListenerEndpoint, which carries the instance
// Related: loader_extract.go -- ServerEndpoint, what a service reads of its entries

package config

import (
	"sync"

	"github.com/ze-software/ze/internal/core/instancekey"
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
	scope, err := instancekey.FromWire(named)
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
