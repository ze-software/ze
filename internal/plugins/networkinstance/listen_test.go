// Design: docs/architecture/cli/command-namespacing.md -- listen addresses that only a named instance holds

package networkinstance

import (
	"errors"
	"net"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
)

// probeListener is the endpoint the contributor below adds to every config, and
// nil adds none. A contributor cannot be removed, so the tests set this.
var probeListener atomic.Pointer[config.ListenerEndpoint]

func init() {
	config.RegisterListenerContributor("network-instance-test", func(*config.Tree, *config.Schema) []config.ListenerEndpoint {
		endpoint := probeListener.Load()
		if endpoint == nil {
			return nil
		}
		return []config.ListenerEndpoint{*endpoint}
	})
}

// VALIDATES: AC-17, listen addresses: every config door refuses one that only a
// member holds, by the path of the setting, and by the name of the service for
// an endpoint with no path. A zone is judged by the interface it names. A
// wildcard, and an address the default instance holds, are accepted.
// PREVENTS: a web server that listens on an address nobody reaches it by, and a
// member that makes every listen address of the router refused.
//
// MUTATION: in validateNetworkInstanceTree drop `listeners` from the call of
// ValidateInterfaceUses, and each refused case is accepted. In listenAddressUse
// remove the fallback to Service, and "service with no path" starts with ": ".
// Remove the zone, and "zone" is accepted. In ValidateInterfaceUses refuse every
// value of a listener, and the two accepted cases are refused.
func TestListenAddressRefusedOnEveryDoor(t *testing.T) {
	const text = `interface {
    backend kernel;
    dummy d0 { unit 0 { ipv4 { address [ 192.0.2.1/24 ]; } } }
    dummy d1 { unit 0 { ipv4 { address [ 198.51.100.1/24 ]; } } }
}
network { instance red { table 1001; interface [ d0 ]; } }`
	const (
		path   = "environment probe server main ip"
		member = `is only on interface "d0", which belongs to network instance red`
	)
	// A case with no problem is accepted.
	for _, tc := range []struct {
		name          string
		endpoint      config.ListenerEndpoint
		problem, want string
	}{
		{
			"path", config.ListenerEndpoint{Service: "probe main", IP: net.IPv4(192, 0, 2, 1), Path: path},
			path + ": address 192.0.2.1 " + member, "delete network instance red interface d0",
		},
		{
			"service with no path", config.ListenerEndpoint{Service: "container shop port http", IP: net.IPv4(192, 0, 2, 1)},
			"container shop port http: address 192.0.2.1 " + member, "delete network instance red interface d0",
		},
		{
			"zone", config.ListenerEndpoint{Service: "probe main", IP: net.ParseIP("fe80::1"), Zone: "d0", Path: path},
			path + ": address fe80::1%d0 " + member, "delete network instance red interface d0",
		},
		{
			"wildcard", config.ListenerEndpoint{Service: "probe main", IP: net.IPv4zero, Path: path},
			"", "",
		},
		{
			"address of the default instance", config.ListenerEndpoint{Service: "probe main", IP: net.IPv4(198, 51, 100, 1), Path: path},
			"", "",
		},
	} {
		tc.endpoint.Protocol, tc.endpoint.Port = config.ProtocolTCP, 8443
		for door, load := range configDoors {
			t.Run(tc.name+"/"+door, func(t *testing.T) {
				registerKernelBackend(t)
				t.Cleanup(config.SetSchemaOSForTest("linux"))
				probeListener.Store(&tc.endpoint)
				t.Cleanup(func() { probeListener.Store(nil) })
				_, err := load(text, "test.conf", nil)
				if tc.problem == "" {
					require.NoError(t, err)
					return
				}
				require.ErrorIs(t, err, config.ErrCustomValidation)
				refusal, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "want an operator refusal, got %v", err)
				assert.Equal(t, tc.problem, refusal.Problem())
				assert.Equal(t, tc.want, refusal.Fix())
			})
		}
	}
}

// VALIDATES: AC-10: a named instance is refused on a system other than Linux,
// with the reason and the fix, and Linux is accepted. On VPP the declared data
// plane refuses it, and a `network` block with no named instance needs neither.
// PREVENTS: a router that accepts an instance no kernel makes.
//
// MUTATION: in systemRefusal remove the return for Linux, and the first
// assertion fails. In networkInstanceDataPlane add "vpp" to Planes, and the
// comparison of the planes fails.
func TestNetworkInstanceNeedsKernelPlane(t *testing.T) {
	require.NoError(t, systemRefusal("linux", "red"))
	refusal, ok := errors.AsType[*opererr.Error](systemRefusal("darwin", "red"))
	require.True(t, ok)
	assert.Equal(t, "network instance red: network instances need Linux", refusal.Problem())
	assert.Contains(t, refusal.Why(), "darwin")
	assert.Equal(t, "run ze config validate on the Linux router this config is for, or delete network instance red", refusal.Fix())

	registration := registry.LookupWithoutYANG(pluginName)
	require.NotNil(t, registration)
	require.Len(t, registration.DataPlaneFeatures, 1)
	feature := registration.DataPlaneFeatures[0]
	assert.Equal(t, "network instances need the kernel or vpp data plane", feature.Why)
	assert.Equal(t, []string{"kernel", "vpp"}, feature.Planes)
	assert.True(t, feature.InUse(map[string]any{"network": map[string]any{
		"instance": map[string]any{"red": map[string]any{"table": "1001"}},
	}}).InUse)
	assert.False(t, feature.InUse(map[string]any{"network": map[string]any{}}).InUse)
}
