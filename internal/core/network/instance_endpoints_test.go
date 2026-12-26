package network

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// TestDefaultInstanceEndpointsKeepTheAddresses writes addresses as endpoints and reads them
// back.
//
// VALIDATES: the endpoints of the default instance hold the same addresses in the same order,
// their text is the address, and no address gives no endpoint.
// PREVENTS: a listener that a reload moves because its address changed on the way.
// MUTATION: drop the append in DefaultInstanceEndpoints, or the one in
// DefaultInstanceAddresses.
func TestDefaultInstanceEndpointsKeepTheAddresses(t *testing.T) {
	want := []string{"127.0.0.1:22", "[::1]:22"}

	endpoints := DefaultInstanceEndpoints(want)
	require.Len(t, endpoints, len(want))
	for i, endpoint := range endpoints {
		assert.True(t, endpoint.Scope().IsDefault())
		assert.Equal(t, want[i], endpoint.String())
	}

	got, err := DefaultInstanceAddresses("environment ssh", endpoints)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Nil(t, DefaultInstanceEndpoints(nil))
}

// TestDefaultInstanceAddressesRefusesANamedInstance asks for the addresses of a list that
// holds one endpoint of a named instance, and of one that holds an endpoint nobody made.
//
// VALIDATES: both lists are refused whole, and the first refusal names the address, the
// instance and the config block.
// PREVENTS: a listener that opens in the default instance when the operator chose another.
// MUTATION: remove the IsDefault condition of DefaultInstanceAddresses, or its Validate.
func TestDefaultInstanceAddressesRefusesANamedInstance(t *testing.T) {
	scope, err := networkinstance.NamedScope("mgmt")
	require.NoError(t, err)
	named, err := vrfnet.NewEndpoint(scope, "192.0.2.1:443")
	require.NoError(t, err)

	got, err := DefaultInstanceAddresses("environment web", append(DefaultInstanceEndpoints([]string{"127.0.0.1:443"}), named))
	require.Error(t, err)
	assert.Nil(t, got)
	assert.Contains(t, err.Error(), "192.0.2.1:443 in network instance mgmt")
	assert.Contains(t, err.Error(), "delete environment web server <name> network-instance")

	got, err = DefaultInstanceAddresses("environment web", []vrfnet.Endpoint{{}})
	require.ErrorIs(t, err, networkinstance.ErrUnstatedScope)
	assert.Nil(t, got)
}
