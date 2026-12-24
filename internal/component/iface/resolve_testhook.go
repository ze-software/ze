// Design: docs/architecture/iface/logical-name-resolution.md -- the shared resolver and its link events
// Related: resolve.go -- bindEvents, the binding a config apply makes through bindResolverEvents
// Related: export_test.go -- BindResolverEventsForTest, the same binding for this package's own tests

package iface

import (
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/ze"
)

// BindResolverEventsForConsumerTest subscribes the shared resolver to eb, the
// binding a config apply makes through bindResolverEvents, for a CONSUMER
// package's Linux test. A function in export_test.go is invisible outside this
// package, and static's TestStaticInterfaceRouteFollowsDevice follows a device
// that is deleted and recreated: only the bound resolver drops the cached
// binding of the deleted device, so the route is rebuilt through the new
// ifindex. No production code calls it.
//
// The returned function removes the subscriptions and lets a later test bind
// again; a test MUST call it in its cleanup, because the resolver is
// process-wide and binds only once.
func BindResolverEventsForConsumerTest(eb ze.EventBus) func() {
	return globalResolver.bindEventsUndoable(eb)
}

// SetResolverMappingForConsumerTest publishes logicalToOS as the shared
// resolver's os-name selector map, the map a config apply publishes through
// setResolverConfig, for a CONSUMER package's test. SetResolverMappingForTest in
// export_test.go is invisible outside this package, and ifacedhcp's
// TestV6IdentityDeviceResolvesLogicalName needs a logical name that only the
// os-name selector binds to its device. No production code calls it.
//
// The returned function restores the empty mapping; a test MUST call it in its
// cleanup, because the resolver is process-wide.
func SetResolverMappingForConsumerTest(logicalToOS map[string]string) func() {
	globalResolver.setMapping(logicalToOS, nil, nil)
	return func() { globalResolver.setMapping(nil, nil, nil) }
}

// SetMACSelectorsForConsumerTest publishes logicalToMAC as the shared
// resolver's mac match selector map, for a CONSUMER package's test that needs a
// selector no device carries, or several do: only mac match can name several.
// The test loads the backend whose interface list the selector is matched
// against. No production code calls it.
//
// The returned function restores the empty mapping; a test MUST call it in its
// cleanup, because the resolver is process-wide.
func SetMACSelectorsForConsumerTest(logicalToMAC map[string]string) func() {
	globalResolver.setMapping(nil, logicalToMAC, nil)
	return func() { globalResolver.setMapping(nil, nil, nil) }
}

// SetInstanceForConsumerTest makes a running config that has these interfaces in the named
// network instance, which InDefaultInstance reads, for a CONSUMER package's test. No
// production code calls it.
//
// The returned function puts the running config of before back; a test MUST call it in its
// cleanup, because the running config is process-wide.
func SetInstanceForConsumerTest(instance string, table uint32, interfaces ...string) (func(), error) {
	instances, err := networkinstance.NewRegistry([]networkinstance.Instance{{Name: instance, TableID: table, Interfaces: interfaces}})
	if err != nil {
		return nil, err
	}
	before := runningConfig.Swap(&ifaceConfig{Instances: instances})
	return func() { runningConfig.Store(before) }, nil
}

// SetPPPoEClientsForConsumerTest makes a running config with these PPPoE clients, which
// IsEncapsulated reads, for a CONSUMER package's test. No production code calls it.
//
// The returned function puts the running config of before back; a test MUST call it in its
// cleanup, because the running config is process-wide.
func SetPPPoEClientsForConsumerTest(names ...string) func() {
	cfg := &ifaceConfig{}
	for _, name := range names {
		cfg.PPPoEClient = append(cfg.PPPoEClient, pppoeClientEntry{Name: name})
	}
	before := runningConfig.Swap(cfg)
	return func() { runningConfig.Store(before) }
}

// bindEventsUndoable is bindEvents plus the function that undoes it, which a
// config apply never needs: the daemon binds once for its whole life.
func (r *resolver) bindEventsUndoable(eb ze.EventBus) func() {
	r.bindEvents(eb)
	return func() {
		r.mu.Lock()
		unsub := r.unsub
		r.unsub = nil
		r.bound = false
		r.mu.Unlock()
		for _, u := range unsub {
			u()
		}
	}
}
