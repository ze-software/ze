// Design: docs/architecture/config/apply-ordering.md -- a commit that fails gives back what it cost
// Related: register.go -- OnConfigOperationApply, OnConfigComplete and the worker, which run here
// Related: engine_learned_test.go -- startEngine, which runs the plugin

package iface

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// logBuffer is a log that a test reads while the engine writes it.
type logBuffer struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (b *logBuffer) Write(line []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(line)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.String()
}

// newRoutedEngine answers an engine whose card has a route of the operator and no address, so the
// kernel refuses the route once it is gone. further are more kinds of its config.
func newRoutedEngine(t *testing.T, further ...string) (*engineKernel, *engineBus, func(method string, input any) error) {
	t.Helper()
	record := adoptions.Swap(nil)
	routesForLease.drop()
	t.Cleanup(func() { // It runs after the engine stopped.
		adoptions.Store(record)
		routesForLease.drop()
	})
	newDHCPClientRecorder(t)
	k := newEngineKernel(t)
	k.instanceKernel.routes = map[string][]string{engineCard: {operatorRoute}}
	bus := &engineBus{recordingEventBus: newRecordingEventBus()}
	bridge := startEngine(t, k, bus, further...)
	return k, bus, func(method string, input any) error {
		t.Helper()
		data, err := json.Marshal(input)
		require.NoError(t, err)
		return engineAnswer(bridge.SendCallback(t.Context(), method, data))
	}
}

// VALIDATES: the end of a refused reload answers no error when the kernel refuses a route of the
// operator, and warns with the command that adds it. The next reload is applied and accepted.
// PREVENTS: a router that refuses every later reload, the revert at the deadline included, because
// the engine keeps the error of one that ended.
//
// MUTATION: answer the errors of giveBackHeld from OnConfigComplete, and the first end fails. Drop
// holds.open from OnConfigOperationApply, or holds.end from OnConfigComplete, and there is no
// warning.
func TestAReloadIsAcceptedAfterOneThatLostARoute(t *testing.T) {
	k, _, send := newRoutedEngine(t)
	out := &logBuffer{}
	previous := loggerPtr.Load()
	loggerPtr.Store(slog.New(slog.NewTextHandler(out, nil)))
	t.Cleanup(func() { loggerPtr.Store(previous) })
	backend := runningConfig.Load().Backend
	deadline := time.Now().Add(engineWait).UnixMilli()

	require.NoError(t, send(engineVerifyMethod, rpc.ConfigVerifyInput{Sections: []rpc.ConfigSection{
		{Root: configRootInterface, Data: `{"interface":{"backend":"` + backend + `","dummy":{"` + engineCard + `":{}}}}`},
		{Root: "network", Data: ruleInstance("red", "1001", engineCard)},
	}}))
	require.Error(t, send(engineApplyMethod, rpc.ConfigOperationApplyInput{
		TransactionID: "refused", Operation: ifacePlaceOperation(), DeadlineMS: deadline,
	}))
	delete(k.instanceKernel.routes, engineCard) // As the kernel does when a card leaves its instance.
	require.NoError(t, send(engineCompleteMethod, rpc.ConfigCompleteInput{TransactionID: "refused", Accepted: false, DeadlineMS: deadline}))
	assert.Contains(t, out.String(), "ip route add "+operatorRoute)
	assert.Contains(t, out.String(), codeDoctorIfaceNotGivenBack)

	require.NoError(t, send(engineVerifyMethod, rpc.ConfigVerifyInput{Sections: []rpc.ConfigSection{
		{Root: configRootInterface, Data: `{"interface":{"backend":"` + backend + `","dummy":{"` + engineCard + `":{}}}}`},
		{Root: "network", Data: networkNone},
	}}))
	require.NoError(t, send(engineApplyMethod, rpc.ConfigOperationApplyInput{
		TransactionID: "next", Operation: ifaceConfigureOperation(nil), DeadlineMS: deadline,
	}))
	require.NoError(t, send(engineCompleteMethod, rpc.ConfigCompleteInput{TransactionID: "next", Accepted: true, DeadlineMS: deadline}))
}

// VALIDATES: the event of a lease makes the worker of the plugin write the routes that wait.
// PREVENTS: a route that waits for a lease until the next commit drops it.
//
// MUTATION: drop routesForLease.wake from the subscription, or retry from the worker, in register.go.
func TestTheEventOfALeaseWritesTheRoutesThatWait(t *testing.T) {
	k, bus, _ := newRoutedEngine(t)
	delete(k.instanceKernel.routes, engineCard)
	require.Empty(t, routesForLease.keep([]error{&notGivenBack{
		device: engineCard, kind: "route", value: operatorRoute, cause: errDeviceGone,
		route: &HeldRoute{Text: operatorRoute, Message: []byte(engineCard + "|" + operatorRoute)},
	}}))
	k.addrs[engineCard] = []string{managementAddress}

	_, err := bus.Emit(ifaceevents.Namespace, ifaceevents.EventDHCPAcquired, `{"name":"`+engineCard+`"}`)
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		routesForLease.mu.Lock()
		defer routesForLease.mu.Unlock()
		return len(routesForLease.waiting) == 0
	}, engineWait, 10*time.Millisecond)
	assert.Equal(t, []string{operatorRoute}, k.instanceKernel.routes[engineCard])
}

// VALIDATES: an address that another component registers while a reload is open is written after
// the end of that reload, and no other event is needed for it.
// PREVENTS: a pass that writes the devices and addresses of the old config back between two
// operations of a reload, and an address that never comes because its wake was refused.
//
// MUTATION: call reconcileOnRegistryChange in place of reconcileRegistry, and the address is there
// before the end. Drop the test of registryWaits from OnConfigComplete, and it never comes.
func TestARegisteredAddressWaitsForTheEndOfAReload(t *testing.T) {
	const owner, address = "test-registry-waits", "198.51.100.9/32"
	k, _, send := newRoutedEngine(t)
	backend := runningConfig.Load().Backend
	deadline := time.Now().Add(engineWait).UnixMilli()
	verify := rpc.ConfigVerifyInput{Sections: []rpc.ConfigSection{
		{Root: configRootInterface, Data: `{"interface":{"backend":"` + backend + `","dummy":{"` + engineCard + `":{}}}}`},
		{Root: "network", Data: ruleInstance("red", "1001", engineCard)},
	}}
	require.NoError(t, send(engineVerifyMethod, verify))
	require.Error(t, send(engineApplyMethod, rpc.ConfigOperationApplyInput{
		TransactionID: "open", Operation: ifacePlaceOperation(), DeadlineMS: deadline,
	}))
	t.Cleanup(func() { UnregisterOwnedAddresses(owner) })
	require.NoError(t, RegisterOwnedAddresses(engineCard, owner, []string{address}))
	require.NoError(t, send(engineVerifyMethod, verify)) // It takes the lock that the worker waits for.
	require.False(t, k.hasAddress(engineCard, address), "the reload is open")

	require.NoError(t, send(engineCompleteMethod, rpc.ConfigCompleteInput{TransactionID: "open", Accepted: false, DeadlineMS: deadline}))
	require.Eventually(t, func() bool { return k.hasAddress(engineCard, address) }, engineWait, enginePoll, "the address never came")
}

// setLinks makes links the whole answer of the next lists.
func (k *engineKernel) setLinks(links []InterfaceInfo) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.links = links
}

// addressesOf answers every address that was added to device, one for each write.
func (k *engineKernel) addressesOf(device string) []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.addrs[device])
}

// VALIDATES: an address event between two operations of a reload makes the unnumbered worker write
// nothing until the reload is complete. One pass then writes the borrowed /32, and no other event is
// needed for it.
// PREVENTS: a pass that writes an address of the old config in the middle of a reload.
//
// MUTATION: call reconcileUnnumberedActive in place of reconcileBorrowed, and the /32 is there
// before the end. Drop the test of unnumberedWaits from OnConfigComplete, and it never comes.
func TestABorrowedAddressWaitsForTheEndOfAReload(t *testing.T) {
	const borrower, donor, borrowed = "eth7", "eth8", "198.51.100.8"
	k, bus, send := newRoutedEngine(t, `"ethernet":{"`+borrower+`":{"unit":{"0":{"ipv4":{"unnumbered":"`+donor+`"}}}},"`+
		donor+`":{"unit":{"0":{"ipv4":{"address":"`+borrowed+`/32"}}}}}`)
	deadline := time.Now().Add(engineWait).UnixMilli()
	verify := rpc.ConfigVerifyInput{Sections: []rpc.ConfigSection{
		{Root: configRootInterface, Data: `{"interface":{"backend":"` + runningConfig.Load().Backend + `","dummy":{"` + engineCard + `":{}}}}`},
		{Root: "network", Data: ruleInstance("red", "1001", engineCard)},
	}}
	require.NoError(t, send(engineVerifyMethod, verify))
	require.Error(t, send(engineApplyMethod, rpc.ConfigOperationApplyInput{
		TransactionID: "open", Operation: ifacePlaceOperation(), DeadlineMS: deadline,
	}))
	// The two cards come now, so that no pass before the reload found them.
	links, err := k.ListInterfaces()
	require.NoError(t, err)
	k.mu.Lock()
	k.ifaces[borrower] = fakeIface{name: borrower, linkType: linkTypeDevice, index: 17, state: LinkStateUp}
	k.mu.Unlock()
	k.setLinks(append(links,
		InterfaceInfo{Name: borrower, OsName: borrower, Type: linkTypeDevice, Index: 17, State: LinkStateUp, AdminState: AdminStateUp, AddressesRead: true},
		InterfaceInfo{Name: donor, OsName: donor, Type: linkTypeDevice, Index: 18, State: LinkStateUp, AdminState: AdminStateUp, AddressesRead: true,
			Addresses: []AddrInfo{{Address: borrowed, PrefixLength: 32}}}))

	_, err = bus.Emit(ifaceevents.Namespace, ifaceevents.EventAddrAdded, `{"name":"`+donor+`"}`)
	require.NoError(t, err)
	require.NoError(t, send(engineVerifyMethod, verify)) // It takes the lock that the worker waits for.
	require.Empty(t, k.addressesOf(borrower), "the reload is open")

	require.NoError(t, send(engineCompleteMethod, rpc.ConfigCompleteInput{TransactionID: "open", Accepted: false, DeadlineMS: deadline}))
	require.Eventually(t, func() bool { return k.hasAddress(borrower, borrowed+"/32") }, engineWait, enginePoll, "the address never came")
	require.NoError(t, send(engineVerifyMethod, verify)) // A second pass would have the lock by now.
	assert.Equal(t, []string{borrowed + "/32"}, k.addressesOf(borrower))
}

// VALIDATES: a delegated prefix that comes while a reload is open numbers its unit after the
// reload. A unit whose device was made again gets its address back at the end of that reload,
// with no new lease.
// PREVENTS: an address of the config that goes, and a LAN with no router address in the /64 that
// Ze announces, until the provider renews the lease.
//
// MUTATION: let numberDelegated run the pass while a reload is open. Drop delegationQ.wake from
// OnConfigComplete. Drop holdsDelegated from applyDelegatedAddresses.
func TestADelegatedAddressComesAfterAReload(t *testing.T) {
	const lan = "eth7"
	withCleanDelegations(t)
	k, bus, send := newRoutedEngine(t, `"ethernet":{"`+lan+`":{"unit":{"0":{"ipv6":{"delegated-prefix":{"pppoe0":{"subnet-id":"1"}}}}}}}`)
	links, err := k.ListInterfaces()
	require.NoError(t, err)
	links = append(links, InterfaceInfo{Name: lan, OsName: lan, Type: linkTypeDevice, Index: 17, State: LinkStateUp, AdminState: AdminStateUp, AddressesRead: true})
	numbered := func() bool {
		now, err := k.ListInterfaces()
		info := findInterface(now, lan)
		return err == nil && info != nil && slices.ContainsFunc(info.Addresses, func(a AddrInfo) bool {
			return strings.HasPrefix(a.Address, "2001:db8:aa00:1:") && a.PrefixLength == 64
		})
	}
	deadline := time.Now().Add(engineWait).UnixMilli()
	verify := rpc.ConfigVerifyInput{Sections: []rpc.ConfigSection{
		{Root: configRootInterface, Data: `{"interface":{"backend":"` + runningConfig.Load().Backend + `","dummy":{"` + engineCard + `":{}}}}`},
		{Root: "network", Data: ruleInstance("red", "1001", engineCard)},
	}}
	for _, id := range []string{"first", "second"} {
		require.NoError(t, send(engineVerifyMethod, verify))
		require.Error(t, send(engineApplyMethod, rpc.ConfigOperationApplyInput{
			TransactionID: id, Operation: ifacePlaceOperation(), DeadlineMS: deadline,
		}))
		k.setLinks(links) // The device comes, and the second time it is a new one with no address.
		if id == "first" {
			lease, err := json.Marshal(DHCPPayload{
				Name: "pppoe0", Address: "2001:db8:aa00::", PrefixLength: 56, Delegated: true,
				LeaseTime: 3600, PreferredLifetime: 1800, Received: time.Now().Unix(),
			})
			require.NoError(t, err)
			_, err = bus.Emit(ifaceevents.Namespace, ifaceevents.EventDHCPAcquired, string(lease))
			require.NoError(t, err)
		}
		require.NoError(t, send(engineVerifyMethod, verify)) // It takes the lock that the worker waits for.
		require.False(t, numbered(), "the %s reload is open", id)

		require.NoError(t, send(engineCompleteMethod, rpc.ConfigCompleteInput{TransactionID: id, Accepted: false, DeadlineMS: deadline}))
		require.Eventually(t, numbered, engineWait, enginePoll, "no address after the %s reload", id)
	}
}

// VALIDATES: the end of a reload drops what the interfaces were before its first removal.
// PREVENTS: a later reload whose undo makes an interface as it was before an earlier one.
//
// MUTATION: drop forgetRemovals from OnConfigComplete.
func TestTheEndOfAReloadForgetsItsRemovals(t *testing.T) {
	_, _, send := newRoutedEngine(t)
	running := runningConfig.Load()
	running.removals = &wholeDevices{}
	require.NoError(t, send(engineCompleteMethod, rpc.ConfigCompleteInput{
		TransactionID: "one", Accepted: true, DeadlineMS: time.Now().Add(engineWait).UnixMilli(),
	}))
	assert.Nil(t, running.removals)
}
