// Design: docs/architecture/config/syntax.md -- the network instance a listener entry names

package config

import (
	"errors"
	"maps"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// declareInstance adds `network { instance <name> }` to a tree made by hand,
// when the schema of this test binary has the block. A start walks the schema
// over the tree, so a block it lacks must not be there.
func declareInstance(t *testing.T, tree *Tree, name string) {
	t.Helper()
	if _, err := listenerTestSchema(t).Lookup(ni.ConfigRoot); err != nil {
		return
	}
	instance := NewTree()
	instance.Set("table", "1001")
	network := NewTree()
	network.AddListEntry(ni.InstanceListKey, name, instance)
	tree.SetContainer(ni.ConfigRoot, network)
}

// restoreListenerInstances puts the two registries back after a test that
// registers a real service name.
func restoreListenerInstances(t *testing.T) {
	t.Helper()
	listenerInstancesMu.Lock()
	services := maps.Clone(listenerInstances)
	listenerInstancesMu.Unlock()
	listenerInstanceReasonsMu.Lock()
	reasons := maps.Clone(listenerInstanceReasons)
	listenerInstanceReasonsMu.Unlock()
	t.Cleanup(func() {
		listenerInstancesMu.Lock()
		listenerInstances = services
		listenerInstancesMu.Unlock()
		listenerInstanceReasonsMu.Lock()
		listenerInstanceReasons = reasons
		listenerInstanceReasonsMu.Unlock()
	})
}

// VALIDATES: the entry that opens a listener is found by its address, its port and its network
// instance, with the defaults of the list for a leaf it omits. A listener that no entry opens,
// and one of another service, are not found.
// PREVENTS: a refusal that names the entry with the same address in another instance.
//
// MUTATION: in ListenerEntryPath drop the comparison of the service ("other service"), or
// answer the first entry of the service whatever it opens ("instance", "port"). In
// ListenerEntries drop the default of the port ("default port").
func TestListenerEntryPathFindsTheEntry(t *testing.T) {
	schema := listenerTestSchema(t)
	var defaultPort string
	for _, svc := range DiscoverListenerServices(schema) {
		if svc.Name == "web" {
			defaultPort = svc.DefaultPort
		}
	}
	require.NotEmpty(t, defaultPort)

	tree := webEntryTree("true", "main", map[string]string{"ip": "192.0.2.1", "port": "8443"})
	web := tree.GetContainerPath(testBlockWeb)
	for key, leaves := range map[string]map[string]string{
		"oob":    {"ip": "192.0.2.1", "port": "8443", listenerInstanceLeaf: "red"},
		"second": {"ip": "192.0.2.1", "port": "8444", listenerInstanceLeaf: "red"},
		"short":  {"ip": "192.0.2.1", listenerInstanceLeaf: "red"},
	} {
		entry := NewTree()
		for name, value := range leaves {
			entry.Set(name, value)
		}
		web.AddListEntry("server", key, entry)
	}
	for name, tc := range map[string]struct {
		service  string
		listener ServerEndpoint
		want     string // empty when no entry opens it
	}{
		"default instance": {"web", ServerEndpoint{Host: "192.0.2.1", Port: "8443"}, "environment web server main"},
		"instance":         {"web", ServerEndpoint{Host: "192.0.2.1", Port: "8443", Instance: "red"}, "environment web server oob"},
		"port":             {"web", ServerEndpoint{Host: "192.0.2.1", Port: "8444", Instance: "red"}, "environment web server second"},
		"default port":     {"web", ServerEndpoint{Host: "192.0.2.1", Port: defaultPort, Instance: "red"}, "environment web server short"},
		"no such entry":    {"web", ServerEndpoint{Host: "192.0.2.1", Port: "8443", Instance: "blue"}, ""},
		"other service":    {"ssh", ServerEndpoint{Host: "192.0.2.1", Port: "8443", Instance: "red"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			endpoint, err := tc.listener.Endpoint()
			require.NoError(t, err)
			path, found := ListenerEntryPath(tree, schema, tc.service, endpoint)
			assert.Equal(t, tc.want != "", found)
			assert.Equal(t, tc.want, path)
		})
	}
}

// webEntryTree holds one web server entry called key, with the given leaves.
func webEntryTree(enabled, key string, leaves map[string]string) *Tree {
	entry := NewTree()
	for name, value := range leaves {
		entry.Set(name, value)
	}
	web := NewTree()
	web.Set("enabled", enabled)
	web.AddListEntry("server", key, entry)
	environment := NewTree()
	environment.SetContainer("web", web)
	tree := NewTree()
	tree.SetContainer("environment", environment)
	return tree
}

// VALIDATES: AC-11: an entry in a named instance is refused on a service that
// did not register RegisterListenerInstances, with the entry, the reason the
// service registered and the command that deletes the leaf. Port 0 and a
// disabled service are refused too. `default`, no leaf, and a service that
// registered are accepted.
// PREVENTS: a socket opened in the main router for an entry that names a VRF.
//
// MUTATION: in InstanceListeners read the endpoints of CollectListeners, and
// "port 0" and "disabled" are accepted. Drop the comparison with DefaultName,
// and "default" is refused. In refuseListenerInstances drop the test of
// OpensInInstances, and "registered service" is refused. Drop the lookup in
// listenerInstanceReason, and "reason" prints the general one.
func TestUnsupportedServiceRefusesInstance(t *testing.T) {
	inRed := map[string]string{"ip": "0.0.0.0", "port": "8443", listenerInstanceLeaf: "red"}
	for _, tc := range []struct {
		name     string
		enabled  string
		key      string
		leaves   map[string]string
		register func()
		problem  string // empty when the entry is accepted
		why      string
		fix      string
	}{
		{
			name: "named instance", enabled: "true", key: "main", leaves: inRed,
			problem: "environment web server main: this service cannot listen in network instance red",
			why:     defaultInstanceOnly,
			fix:     "delete environment web server main network-instance",
		},
		{
			name: "reason", enabled: "true", key: "main", leaves: inRed,
			register: func() { RegisterListenerDefaultInstanceOnly("web", "the test says so") },
			problem:  "environment web server main: this service cannot listen in network instance red",
			why:      "the test says so",
			fix:      "delete environment web server main network-instance",
		},
		{
			name: "port 0", enabled: "true", key: "main",
			leaves:  map[string]string{"ip": "0.0.0.0", "port": "0", listenerInstanceLeaf: "red"},
			problem: "environment web server main: this service cannot listen in network instance red",
			why:     defaultInstanceOnly,
			fix:     "delete environment web server main network-instance",
		},
		{
			name: "disabled", enabled: "false", key: "main", leaves: inRed,
			problem: "environment web server main: this service cannot listen in network instance red",
			why:     defaultInstanceOnly,
			fix:     "delete environment web server main network-instance",
		},
		{
			name: "default", enabled: "true", key: "main",
			leaves: map[string]string{"ip": "0.0.0.0", "port": "8443", listenerInstanceLeaf: "default"},
		},
		{
			name: "no leaf", enabled: "true", key: "main",
			leaves: map[string]string{"ip": "0.0.0.0", "port": "8443"},
		},
		{
			name: "registered service", enabled: "true", key: "main", leaves: inRed,
			register: func() { RegisterListenerInstances("web") },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restoreListenerInstances(t)
			if tc.register != nil {
				tc.register()
			}
			tree := webEntryTree(tc.enabled, tc.key, tc.leaves)
			declareInstance(t, tree, "red")

			failures := refuseListenerInstances(tree)
			if tc.problem == "" {
				require.Empty(t, failures)
				return
			}
			require.Len(t, failures, 1)
			assert.Equal(t, testBlockWeb+"/server["+tc.key+"]", failures[0].BlockPath)
			coded, ok := errors.AsType[*CodedError](failures[0].Err)
			require.True(t, ok, "want a refusal with a code, got %v", failures[0].Err)
			assert.Equal(t, CodeConfigNetworkInstance, coded.Code)
			refusal, ok := errors.AsType[*opererr.Error](failures[0].Err)
			require.True(t, ok, "want an operator refusal, got %v", failures[0].Err)
			assert.Equal(t, tc.problem, refusal.Problem())
			assert.Equal(t, tc.why, refusal.Why())
			assert.Equal(t, tc.fix, refusal.Fix())
		})
	}
}

// VALIDATES: AC-11 and AC-12 at a start: two entries refused in one pass for two
// different reasons, and nothing left in the list. The start leaves out the
// whole service, in one record that carries both causes. With a third, good
// entry, it leaves out the two entries, each marked with its service, and the
// service keeps the third.
// PREVENTS: a service whose list is empty after the removals, which opens the
// default address nobody wrote.
//
// MUTATION: remove the call of settleListenerEntries from
// excludeInvalidServiceBlocks, and "no entry left" keeps environment/web with an
// empty list. Remove the test of the length of the list, and "one good entry"
// loses the service. In excludeWholeService take the first cause alone, and the
// second text is missing.
func TestStartClosesServiceWithNoListenerLeft(t *testing.T) {
	const entries = testBlockWeb + "/server[*]"
	refuseBad := func(_ *Tree, key string) error {
		if key == "bad" {
			return errors.New("the test refuses bad")
		}
		return nil
	}
	newTree := func(t *testing.T, good bool) *Tree {
		t.Helper()
		tree := webEntryTree("true", "vrf", map[string]string{"ip": "0.0.0.0", "port": "8443", listenerInstanceLeaf: "red"})
		declareInstance(t, tree, "red")
		web := tree.GetContainerPath(testBlockWeb)
		bad := NewTree()
		bad.Set("port", "8444")
		web.AddListEntry("server", "bad", bad)
		if good {
			entry := NewTree()
			entry.Set("port", "8445")
			web.AddListEntry("server", "good", entry)
		}
		return tree
	}
	setUp := func(t *testing.T) {
		t.Helper()
		t.Cleanup(SetSchemaOSForTest("linux"))
		EmptyServiceBlocksForTest(t)
		require.NoError(t, RegisterServiceBlock(testBlockWeb, testServiceWeb))
		require.NoError(t, RegisterServiceBlock(entries, "web server listener"))
		t.Cleanup(snapshotTreeValidators())
		require.NoError(t, RegisterEntryTreeValidator("test-bad-entry", entries, refuseBad))
	}

	t.Run("no entry left", func(t *testing.T) {
		setUp(t)
		tree := newTree(t, false)
		excluded, err := excludeInvalidServiceBlocks(tree)
		require.NoError(t, err)
		require.Len(t, excluded, 1)
		assert.Equal(t, testBlockWeb, excluded[0].Path)
		assert.Equal(t, testServiceWeb, excluded[0].Service)
		assert.Empty(t, excluded[0].ListenerOf)
		require.ErrorContains(t, excluded[0].Cause, "cannot listen in network instance red")
		require.ErrorContains(t, excluded[0].Cause, "the test refuses bad")
		assert.Nil(t, tree.GetContainerPath(testBlockWeb))
	})

	t.Run("one good entry", func(t *testing.T) {
		setUp(t)
		tree := newTree(t, true)
		excluded, err := excludeInvalidServiceBlocks(tree)
		require.NoError(t, err)
		require.Len(t, excluded, 2)
		for i, key := range []string{"bad", "vrf"} {
			assert.Equal(t, testBlockWeb+"/server["+key+"]", excluded[i].Path)
			assert.Equal(t, "web server listener "+key, excluded[i].Service)
			assert.Equal(t, testBlockWeb, excluded[i].ListenerOf)
		}
		web := tree.GetContainerPath(testBlockWeb)
		require.NotNil(t, web)
		assert.Equal(t, []string{"good"}, web.ListKeys("server"))
	})
}
