// Design: docs/architecture/config/syntax.md -- the setting a refused listen address is written in

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-17, the path of a listen address: an endpoint of a server list
// carries the config path of its `ip` leaf, also when the entry leaves the leaf
// out, and the zone of its address apart from the address.
// PREVENTS: a refusal of a listen address that does not say where it is written.
//
// MUTATION: in parseListenerEntry remove `endpoint.Path =`, and each path is
// empty. Remove `endpoint.Zone =`, and the zone is empty. Give
// defaultListenerEndpoint `ip` in place of `address`, and the entry with a zone
// has no endpoint.
func TestListenerEndpointPath(t *testing.T) {
	entry := func(leaves map[string]string) *Tree {
		tree := NewTree()
		for name, value := range leaves {
			tree.Set(name, value)
		}
		return tree
	}
	web := NewTree()
	web.Set("enabled", "true")
	web.AddListEntry("server", "main", entry(map[string]string{"ip": "192.0.2.1", "port": "8443"}))
	web.AddListEntry("server", "portonly", entry(map[string]string{"port": "8444"}))
	web.AddListEntry("server", "scoped", entry(map[string]string{"ip": "fe80::1%eth0", "port": "8445"}))
	rest := NewTree()
	rest.Set("enabled", "true")
	rest.AddListEntry("server", "main", entry(map[string]string{"ip": "192.0.2.1", "port": "8081"}))
	api := NewTree()
	api.SetContainer("rest", rest)
	environment := NewTree()
	environment.SetContainer("web", web)
	environment.SetContainer("api-server", api)
	tree := NewTree()
	tree.SetContainer("environment", environment)

	got := make(map[string]ListenerEndpoint)
	for _, endpoint := range CollectListeners(tree, listenerTestSchema(t)) {
		got[endpoint.Service] = endpoint
	}
	require.Len(t, got, 4)
	assert.Equal(t, "environment web server main ip", got["web main"].Path)
	assert.Equal(t, "environment web server portonly ip", got["web portonly"].Path)
	assert.Equal(t, "environment api-server rest server main ip", got["api-server-rest main"].Path)
	assert.Empty(t, got["web main"].Zone)
	assert.Equal(t, "fe80::1", got["web scoped"].IP.String())
	assert.Equal(t, "eth0", got["web scoped"].Zone)
}
