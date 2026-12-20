package network

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/test/yangtest"
)

func addTestNetwork(root *config.Tree, name string, prefixes ...string) {
	netTree := config.NewTree()
	netTree.SetSlice(leafPrefix, prefixes)
	root.AddListEntry(listNetwork, name, netTree)
}

func addTestInstance(root *config.Tree, name, enabled string, networks ...string) *config.Tree {
	inst := config.NewTree()
	if enabled != "" {
		inst.Set(leafEnabled, enabled)
	}
	for _, netName := range networks {
		att := config.NewTree()
		att.Set(leafName, netName)
		inst.AddListEntry(listNetwork, netName, att)
	}
	root.AddListEntry(listInstance, name, inst)
	return inst
}

func testListenerSchema(t *testing.T) *config.Schema {
	t.Helper()
	modules, err := yangtest.ExternalModules(map[string]string{
		"ze-test-listener-conf.yang": `module ze-test-listener-conf {
    namespace "urn:ze:test:listener:conf";
    prefix tl;
    import ze-extensions { prefix ze; }
    revision 2026-12-20 { description "Test listener fixture."; }
    container test-ssh {
        leaf enabled { type boolean; default false; }
        list server {
            ze:listener;
            key "name";
            leaf name { type string; }
            leaf ip { type string; }
            leaf port { type uint16; }
        }
    }
}`,
	})
	require.NoError(t, err)
	linked, err := config.JoinExternalModules(modules)
	require.NoError(t, err)
	schema, err := config.SchemaOf(linked)
	require.NoError(t, err)
	return schema
}

func addTestListener(tree *config.Tree, ip, port string) {
	svc := config.NewTree()
	svc.Set("enabled", "true")
	srv := config.NewTree()
	srv.Set("ip", ip)
	srv.Set("port", port)
	svc.AddListEntry("server", "main", srv)
	tree.SetContainer("test-ssh", svc)
}

func endpointServices(endpoints []config.ListenerEndpoint) []string {
	names := make([]string, 0, len(endpoints))
	for _, ep := range endpoints {
		names = append(names, ep.Service)
	}
	return names
}

func addTestPort(inst *config.Tree, name, protocol, publicPort string, publicAddrs ...string) {
	port := config.NewTree()
	if protocol != "" {
		port.Set(leafProtocol, protocol)
	}
	port.Set(leafPublicPort, publicPort)
	port.Set(leafContainerPort, publicPort)
	if len(publicAddrs) > 0 {
		port.SetSlice(leafPublicAddress, publicAddrs)
	}
	inst.AddListEntry(listPort, name, port)
}

// TestPublishedPortEndpoints verifies that containerPortEndpoints maps single
// ports, ranges, explicit public-address entries, omitted public-address
// defaults (IPv4, IPv6 with V6Only, dual-stack), and skips disabled instances,
// and that registered endpoints conflict with Ze listener services through
// config.CollectListeners and config.ValidateListenerConflicts (V-9).
// VALIDATES: V-9 container port listener contribution and conflict reporting.
// PREVENTS: Published container ports capturing Ze listener ports silently.
func TestPublishedPortEndpoints(t *testing.T) {
	t.Run("single range explicit and default families", func(t *testing.T) {
		tree := config.NewTree()
		root := config.NewTree()
		addTestNetwork(root, "v4net", "10.88.0.0/24")
		addTestNetwork(root, "v6net", "fd00:88::/64")
		addTestNetwork(root, "dual", "10.89.0.0/24", "fd00:89::/64")

		web := addTestInstance(root, "web", "", "v4net")
		addTestPort(web, "http", "", "8080")
		addTestPort(web, "range", "udp", "9000-9005", "192.0.2.1", "2001:db8::1")

		v6only := addTestInstance(root, "v6svc", "true", "v6net")
		addTestPort(v6only, "dns", "udp", "5353")

		dual := addTestInstance(root, "dual", "", "dual", "v4net")
		addTestPort(dual, "api", "tcp", "8443")

		disabled := addTestInstance(root, "off", "false", "v4net")
		addTestPort(disabled, "skip", "tcp", "7000")

		tree.SetContainer(containerRoot, root)

		got := containerPortEndpoints(tree, nil)
		require.Len(t, got, 6)

		assert.Equal(t, "container web port http", got[0].Service)
		assert.Equal(t, config.ProtocolTCP, got[0].Protocol)
		assert.True(t, got[0].IP.Equal(net.IPv4zero))
		assert.Equal(t, uint16(8080), got[0].Port)
		assert.Equal(t, uint16(0), got[0].EndPort)
		assert.False(t, got[0].V6Only)

		assert.Equal(t, "container web port range", got[1].Service)
		assert.Equal(t, config.ProtocolUDP, got[1].Protocol)
		assert.True(t, got[1].IP.Equal(net.ParseIP("192.0.2.1")))
		assert.Equal(t, uint16(9000), got[1].Port)
		assert.Equal(t, uint16(9005), got[1].EndPort)
		assert.False(t, got[1].V6Only)

		assert.Equal(t, "container web port range", got[2].Service)
		assert.Equal(t, config.ProtocolUDP, got[2].Protocol)
		assert.True(t, got[2].IP.Equal(net.ParseIP("2001:db8::1")))
		assert.Equal(t, uint16(9000), got[2].Port)
		assert.Equal(t, uint16(9005), got[2].EndPort)
		assert.False(t, got[2].V6Only)

		assert.Equal(t, "container v6svc port dns", got[3].Service)
		assert.Equal(t, config.ProtocolUDP, got[3].Protocol)
		assert.True(t, got[3].IP.Equal(net.IPv6unspecified))
		assert.Equal(t, uint16(5353), got[3].Port)
		assert.Equal(t, uint16(0), got[3].EndPort)
		assert.True(t, got[3].V6Only)

		assert.Equal(t, "container dual port api", got[4].Service)
		assert.Equal(t, config.ProtocolTCP, got[4].Protocol)
		assert.True(t, got[4].IP.Equal(net.IPv4zero))
		assert.Equal(t, uint16(8443), got[4].Port)
		assert.Equal(t, uint16(0), got[4].EndPort)
		assert.False(t, got[4].V6Only)

		assert.Equal(t, "container dual port api", got[5].Service)
		assert.Equal(t, config.ProtocolTCP, got[5].Protocol)
		assert.True(t, got[5].IP.Equal(net.IPv6unspecified))
		assert.Equal(t, uint16(8443), got[5].Port)
		assert.Equal(t, uint16(0), got[5].EndPort)
		assert.True(t, got[5].V6Only)
	})

	t.Run("conflicts with ze listener through CollectListeners", func(t *testing.T) {
		schema := testListenerSchema(t)

		tree := config.NewTree()
		addTestListener(tree, "0.0.0.0", "2222")

		root := config.NewTree()
		addTestNetwork(root, "lan", "10.88.0.0/24")
		app := addTestInstance(root, "app", "", "lan")
		addTestPort(app, "shell", "tcp", "2220-2225", "192.0.2.1")
		tree.SetContainer(containerRoot, root)

		endpoints := config.CollectListeners(tree, schema)
		names := endpointServices(endpoints)
		require.Contains(t, names, "test-ssh main")
		require.Contains(t, names, "container app port shell")

		conflictErr := config.ValidateListenerConflicts(endpoints)
		require.Error(t, conflictErr)
		assert.Contains(t, conflictErr.Error(), "test-ssh main")
		assert.Contains(t, conflictErr.Error(), "container app port shell")
		assert.Contains(t, conflictErr.Error(), "2220-2225")
	})

	t.Run("v6only container default does not conflict with v4 listener", func(t *testing.T) {
		schema := testListenerSchema(t)

		tree := config.NewTree()
		addTestListener(tree, "192.0.2.10", "2222")

		root := config.NewTree()
		addTestNetwork(root, "v6only", "fd00:88::/64")
		app := addTestInstance(root, "app6", "", "v6only")
		addTestPort(app, "shell", "tcp", "2222")
		tree.SetContainer(containerRoot, root)

		endpoints := config.CollectListeners(tree, schema)
		names := endpointServices(endpoints)
		require.Contains(t, names, "test-ssh main")
		require.Contains(t, names, "container app6 port shell")
		assert.NoError(t, config.ValidateListenerConflicts(endpoints))
	})
}
