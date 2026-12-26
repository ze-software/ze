package hub

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// endpointList is what a Reconfigurable reports and takes. The fakes of this
// package hold plain addresses and spell them as endpoints through
// defaultEndpoints.
type endpointList = []vrfnet.Endpoint

// defaultEndpoints names each address in the default network instance.
func defaultEndpoints(addresses []string) endpointList {
	return network.DefaultInstanceEndpoints(addresses)
}

// boundAddresses answers the text of each listener of a server: for one in the
// default network instance it is the address alone.
func boundAddresses(server interface{ Addresses() endpointList }) []string {
	return endpointTexts(server.Addresses())
}

// namedEndpoint is a listener at address in the network instance instance.
func namedEndpoint(t *testing.T, instance, address string) vrfnet.Endpoint {
	t.Helper()
	scope, err := networkinstance.NamedScope(instance)
	require.NoError(t, err)
	endpoint, err := vrfnet.NewEndpoint(scope, address)
	require.NoError(t, err)
	return endpoint
}

// instanceServer is a server that opens a listener in any network instance.
type instanceServer struct {
	endpoints endpointList
}

func (s *instanceServer) Addresses() endpointList { return s.endpoints }

func (s *instanceServer) Reconfigure(_ context.Context, endpoints endpointList) error {
	s.endpoints = endpoints
	return nil
}

// TestListenerMigrateNetworkInstanceChange moves a listener from the default
// network instance to the instance mgmt, and keeps its address.
//
// VALIDATES: an entry that changes only its instance is a move: the change set
// adds one listener and removes one, the server takes the new one, and the undo
// puts the old one back. One address in two instances is no conflict between
// two services, and in one instance it is.
// PREVENTS: a commit that reports success while the service keeps its listener
// in the old instance.
// MUTATION: key oldSet and newSet of listenerDiff, or the sets of
// detectConflicts, by the address of the endpoint alone.
func TestListenerMigrateNetworkInstanceChange(t *testing.T) {
	const address = "0.0.0.0:2222"
	before := defaultEndpoints([]string{address})
	after := endpointList{namedEndpoint(t, "mgmt", address)}
	server := &instanceServer{endpoints: before}
	migrator := newListenerMigrator()

	_, changed := migrator.buildChange(svcSSH, server, before)
	require.False(t, changed, "the same listener is no change")

	change, changed := migrator.buildChange(svcSSH, server, after)
	require.True(t, changed, "another instance is another listener")
	assert.Equal(t, after, change.add)
	assert.Equal(t, before, change.remove)

	undo, err := migrator.migrateListeners(t.Context(), []serviceChange{change})
	require.NoError(t, err)
	assert.Equal(t, after, server.endpoints)
	require.NoError(t, undo())
	assert.Equal(t, before, server.endpoints)

	webTakes := func(added endpointList) []serviceChange {
		return []serviceChange{{name: svcSSH, remove: before}, {name: svcWeb, add: added}}
	}
	assert.Empty(t, detectConflicts(webTakes(after)))
	assert.Equal(t, map[string]bool{svcSSH: true, svcWeb: true}, detectConflicts(webTakes(before)))
}
