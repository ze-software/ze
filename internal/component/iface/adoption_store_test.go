// Design: docs/architecture/config/apply-ordering.md -- a restart of Ze in a confirmed-commit window
// Related: adoption_store.go -- the code under test
// Related: adoption_test.go -- windowRouter, the router of these commits

package iface

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

func windowIsStored(t *testing.T) bool {
	t.Helper()
	_, found, err := stateReadKey(zefs.KeyIfaceOpenWindow.Pattern)
	require.NoError(t, err)
	return found
}

// restart does what a stop of Ze and a start with config do. The kernel keeps what it has.
func (r *windowRouter) restart(t *testing.T, config string) {
	t.Helper()
	r.window.Stop()
	adoptions.Store(nil)
	r.k.log = nil
	require.Empty(t, applyAtStart(parsedConfig(t, config, r.networkOf(config)), nil, r.k))
	assert.False(t, windowIsStored(t), "a start deletes the stored record")
}

// VALIDATES: Ze that stops in an open window gives the addresses and the default route back at
// the next start, and deletes the record. A window that was accepted gives nothing back, also when
// Ze stopped before the accept deleted the record, and one from before a restart of the kernel
// gives nothing back either.
// PREVENTS: a router that crashes in the window and starts on the earlier config without the
// address the operator reaches it by.
//
// MUTATION: drop following.store from holdCommit, or release from applyAtStart, and "in the
// window" fails. Drop the test of Earlier from storedAdoption, and "accepted, and the record is
// still there" fails. Drop that of the boot ID, and "the kernel restarted" fails.
func TestAStartInTheWindowGivesBack(t *testing.T) {
	open := func(t *testing.T) *windowRouter {
		t.Helper()
		setupMACTestStore(t, "boot-1")
		r := newRoutedRouter(t)
		require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(otherCard)))
		require.Equal(t, []string{"198.51.100.1/24"}, r.k.addrs["eth0"])
		require.True(t, windowIsStored(t))
		return r
	}
	t.Run("in the window", func(t *testing.T) {
		r := open(t)
		r.restart(t, noInterfaces)
		assert.ElementsMatch(t, []string{managementAddress, otherAddress}, r.k.addrs["eth0"])
		assert.Equal(t, []string{operatorRoute}, r.k.routes["eth0"])
		assert.NotContains(t, r.k.log, unrouteEth0)
	})
	t.Run("accepted", func(t *testing.T) {
		r := open(t)
		require.NoError(t, r.window.Accept("alice"))
		r.restart(t, otherCard)
		assert.Equal(t, []string{"198.51.100.1/24"}, r.k.addrs["eth0"])
	})
	t.Run("accepted, and the record is still there", func(t *testing.T) {
		r := open(t)
		r.endLost = true
		require.NoError(t, r.window.Accept("alice"))
		require.True(t, windowIsStored(t))
		r.restart(t, otherCard)
		assert.Equal(t, []string{"198.51.100.1/24"}, r.k.addrs["eth0"])
	})
	t.Run("the kernel restarted", func(t *testing.T) {
		r := open(t)
		readBootIDFunc = func() (string, error) { return "boot-2", nil }
		r.k.addrs["eth0"] = []string{managementAddress}
		r.restart(t, noInterfaces)
		assert.Equal(t, []string{managementAddress}, r.k.addrs["eth0"])
	})
}

// VALIDATES: a start in the window gives a VRF device back that the commit took over.
// PREVENTS: the start deleting it as a device of Ze that no instance names.
//
// MUTATION: drop cfg.returning from applyAtStart, and mgmt is deleted.
func TestAStartInTheWindowKeepsAnAdoptedInstance(t *testing.T) {
	setupMACTestStore(t, "boot-1")
	r := newWindowRouter(t, map[string][]string{"eth0": {managementAddress}},
		fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, masterIndex: 101, state: LinkStateUp})
	r.k.addVRF("mgmt", 1001, "", LinkStateUp)
	require.Equal(t, 101, r.k.ifaces["mgmt"].index)
	candidate := strings.Replace(heldCard, `"dummy":{"dum0"`, `"dummy":{"dum7"`, 1)
	r.networks = map[string]string{candidate: ruleInstance("mgmt", "1001", "eth0")}
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(candidate)))
	require.Equal(t, instanceAlias, r.k.ifaces["mgmt"].alias)

	r.restart(t, noInterfaces)

	require.Contains(t, r.k.ifaces, "mgmt", "%v", r.k.log)
	assert.Empty(t, r.k.ifaces["mgmt"].alias)
	assert.Equal(t, 101, r.k.ifaces["eth0"].masterIndex)
	assert.Equal(t, []string{managementAddress}, r.k.addrs["eth0"])
}

// VALIDATES: the record is stored only while a window with an applied commit is open.
// PREVENTS: a start that releases by the record of a window that is long over.
//
// MUTATION: drop following.store from commitHold.end, and "aborted" and "a commit after it" fail.
// Drop record.store from it, and "refused" fails. endLost leaves these deletes to end alone.
func TestTheStoredRecordEndsWithTheWindow(t *testing.T) {
	t.Run("aborted", func(t *testing.T) {
		setupMACTestStore(t, "boot-1")
		r := newHeldRouter(t)
		r.endLost = true
		require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(otherCard)))
		require.NoError(t, r.window.Abort("alice"))
		r.wait(t)
		assert.False(t, windowIsStored(t))
	})
	t.Run("a commit after it", func(t *testing.T) {
		setupMACTestStore(t, "boot-1")
		r := newHeldRouter(t)
		r.endLost = true
		require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(otherCard)))
		require.NoError(t, r.window.Accept("alice"))
		require.NoError(t, r.reload(heldCard, tx.ReloadApplies))
		assert.False(t, windowIsStored(t))
	})
	t.Run("refused", func(t *testing.T) {
		setupMACTestStore(t, "boot-1")
		r := newHeldRouter(t)
		r.endLost = true
		r.refuse = true
		require.Error(t, r.window.Confirmed("alice", time.Hour, false, r.commit(otherCard)))
		assert.False(t, windowIsStored(t))
	})
}

// VALIDATES: each parse of one config has one fingerprint, and another config has another one.
// PREVENTS: a start that takes the earlier config for a new one, because a Go map gave its
// interfaces in another order.
//
// MUTATION: drop unordered from fingerprint.
func TestFingerprintDoesNotDependOnTheOrder(t *testing.T) {
	const many = `{"interface":{"backend":"test","dummy":{"dum1":{},"dum2":{},"dum3":{},"dum4":{},"dum5":{},"dum6":{}}}}`
	want, err := parsedConfig(t, many, networkNone).fingerprint()
	require.NoError(t, err)
	for range 50 {
		got, err := parsedConfig(t, many, networkNone).fingerprint()
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	other, err := parsedConfig(t, strings.Replace(many, "dum6", "dum7", 1), networkNone).fingerprint()
	require.NoError(t, err)
	assert.NotEqual(t, want, other)
}

// VALIDATES: the order in which the sections of a config arrive does not change its fingerprint,
// also when a class-of-service profile gives a unit its maps.
// PREVENTS: a start after a crash in the window that takes the earlier config for a new one, and
// gives nothing back.
//
// MUTATION: read the instances from sections[1] in parseInstances, and the second order has none.
func TestFingerprintDoesNotDependOnTheSections(t *testing.T) {
	setupTestCoSResolver(t, nil)
	sections := []sdk.ConfigSection{
		{Root: configRootInterface, Data: `{"interface":{"backend":"test","ethernet":{"eth0":{"class-of-service":"gold","unit":{"v100":{"vlan-id":"100"}}}}}}`},
		{Root: networkinstance.ConfigRoot, Data: ruleInstance("red", "1001", "eth0")},
		{Root: configRootClassOfService, Data: `{"class-of-service":{"gold":{"IngressMap":{"1":2},"EgressMap":{"3":4}}}}`},
	}
	fingerprint := func(sections []sdk.ConfigSection) string {
		t.Helper()
		cfg, err := parseResolvedIfaceSections(sections)
		require.NoError(t, err)
		require.Equal(t, map[uint32]uint32{1: 2}, cfg.Ethernet[0].Units[0].IngressQoSMap)
		got, err := cfg.fingerprint()
		require.NoError(t, err)
		return got
	}
	want := fingerprint(sections)
	slices.Reverse(sections)
	assert.Equal(t, want, fingerprint(sections))
}

// VALIDATES: the stored form of a device has every field of heldInterface.
// PREVENTS: a new field that a restart in the window loses.
//
// MUTATION: drop a field from storedForm or from held.
func TestStoredDeviceHasEveryField(t *testing.T) {
	device := heldInterface{
		kind: TypeDummy, owner: "l2tp", peer: "veth1", master: "br0", vlan: true, parent: "eth0", mac: "02:00:00:00:00:11", admin: AdminState(1), stp: BridgeSTP(1),
		qos: unitQoS{ingress: map[uint32]uint32{1: 2}, egress: map[uint32]uint32{3: 4}}, qosRead: true, loose: true,
		addrs: []string{managementAddress}, learned: map[string]bool{managementAddress: true},
		leases:   map[string]heldLease{managementAddress: {Valid: 7, Preferred: 5}},
		routes:   []HeldRoute{{Text: operatorRoute, IPv6: true, Message: []byte{1, 2}, Devices: map[int]string{2: "eth0"}, Stayed: true}},
		leased:   map[string]bool{otherAddress: true},
		settings: map[string]string{managementAddress: "noprefixroute"}, stayed: map[string]bool{managementAddress: true},
	}
	fields := reflect.ValueOf(device)
	for i := range fields.NumField() {
		require.False(t, fields.Field(i).IsZero(), "give %s a value here", fields.Type().Field(i).Name)
	}
	stored := storedForm(&device)
	assert.Equal(t, device, stored.held())
}
