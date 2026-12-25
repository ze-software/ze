// Design: docs/architecture/config/syntax.md -- the network instance a listener opens in

package config

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listenerInstanceTree holds one enabled web entry and one enabled ssh entry on
// 0.0.0.0:8443, each in the instance named, or with no such leaf for "". The
// tree is made by hand because the parser does not take the leaf yet.
func listenerInstanceTree(webInstance, sshInstance string) *Tree {
	environment := NewTree()
	for service, instance := range map[string]string{"web": webInstance, "ssh": sshInstance} {
		entry := NewTree()
		entry.Set("ip", "0.0.0.0")
		entry.Set("port", "8443")
		if instance != "" {
			entry.Set("network-instance", instance)
		}
		block := NewTree()
		block.Set("enabled", "true")
		block.AddListEntry("server", "main", entry)
		environment.SetContainer(service, block)
	}
	tree := NewTree()
	tree.SetContainer("environment", environment)
	return tree
}

// VALIDATES: AC-2: two listeners on one address and port conflict in the same
// network instance only, the wildcard address included, and the refusal names an
// instance that is not the default one. An entry without the leaf is in the
// default instance, and its refusal has the text it always had.
// PREVENTS: a refused config whose sockets the kernel opens side by side, and an
// accepted one whose second socket cannot open.
// MUTATION: drop the comparison of InstanceName from conflicts (every "apart"
// case turns red), compare the field Instance as it is ("default and no leaf"),
// or name the instance always (the two texts of the default instance).
func TestListenerConflictPerNetworkInstance(t *testing.T) {
	const inDefault = "listener conflict: ssh main (tcp 0.0.0.0:8443) and web main (tcp 0.0.0.0:8443) " +
		"bind to the same endpoint"
	const inRed = "listener conflict: ssh main (tcp 0.0.0.0:8443 in network instance red) and " +
		"web main (tcp 0.0.0.0:8443 in network instance red) bind to the same endpoint"
	schema := listenerTestSchema(t)
	for name, tc := range map[string]struct {
		web, ssh string
		want     string // empty when both can open
	}{
		"no leaf":              {want: inDefault},
		"default and no leaf":  {web: "default", want: inDefault},
		"same instance":        {web: "red", ssh: "red", want: inRed},
		"apart, no leaf":       {web: "red"},
		"apart, default":       {web: "default", ssh: "red"},
		"apart, two instances": {web: "red", ssh: "blue"},
	} {
		t.Run(name, func(t *testing.T) {
			endpoints := CollectListeners(listenerInstanceTree(tc.web, tc.ssh), schema)
			require.Len(t, endpoints, 2)
			err := ValidateListenerConflicts(endpoints)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tc.want)
		})
	}

	t.Run("dual-stack wildcard", func(t *testing.T) {
		wide := ListenerEndpoint{Service: "ssh main", Protocol: ProtocolTCP, IP: net.IPv6unspecified, Port: 22, Instance: "red"}
		v4 := ListenerEndpoint{Service: "web main", Protocol: ProtocolTCP, IP: net.ParseIP("192.0.2.1"), Port: 22}
		require.NoError(t, ValidateListenerConflicts([]ListenerEndpoint{wide, v4}))

		v4.Instance = "red"
		err := ValidateListenerConflicts([]ListenerEndpoint{wide, v4})
		require.ErrorContains(t, err, "ssh main (tcp [::]:22 in network instance red) and "+
			"web main (tcp 192.0.2.1:22 in network instance red) cannot both bind")
	})
}

// VALIDATES: AC-3: a listener of the default instance, by name or by leaving the
// leaf out, has no VRF device, and a listener of a named instance has the device
// of that name.
// PREVENTS: a bind to a device called "default", which no host has, so that every
// listener that writes the default would fail to open.
// MUTATION: return InstanceName from Device, and the cases of the default
// instance answer "default".
func TestDefaultInstanceIsNoVRF(t *testing.T) {
	schema := listenerTestSchema(t)
	for written, want := range map[string]struct{ instance, device string }{
		"":        {instance: "default"},
		"default": {instance: "default"},
		"red":     {instance: "red", device: "red"},
	} {
		t.Run("instance "+written, func(t *testing.T) {
			endpoints := CollectListeners(listenerInstanceTree(written, written), schema)
			require.Len(t, endpoints, 2)
			for i := range endpoints {
				assert.Equal(t, want.instance, endpoints[i].InstanceName(), endpoints[i].Service)
				assert.Equal(t, want.device, endpoints[i].Device(), endpoints[i].Service)
			}
		})
	}
}

// VALIDATES: DiscoverListenerServices says which services open their sockets in a
// named instance: the registered ones, and no other.
// PREVENTS: a service that ignores the instance being taken for one that honors it.
// MUTATION: drop OpensInInstances from buildListenerService, or answer true for a
// service that did not register.
func TestListenerServiceSaysWhetherItOpensInInstances(t *testing.T) {
	const registered, other = "ssh", "web"
	listenerInstancesMu.Lock()
	saved := listenerInstances
	listenerInstances = map[string]struct{}{}
	listenerInstancesMu.Unlock()
	t.Cleanup(func() {
		listenerInstancesMu.Lock()
		listenerInstances = saved
		listenerInstancesMu.Unlock()
	})

	RegisterListenerInstances(registered)
	got := map[string]bool{}
	for _, service := range DiscoverListenerServices(listenerTestSchema(t)) {
		got[service.Name] = service.OpensInInstances
	}
	require.Contains(t, got, registered)
	require.Contains(t, got, other)
	assert.True(t, got[registered])
	assert.False(t, got[other])
}
