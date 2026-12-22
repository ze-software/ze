// Design: docs/architecture/doctor-and-health-checks.md -- AC-1/AC-2 listener defaults
// Related: loader_extract.go -- APIDefaultHost and its siblings
// Related: listener_defaults.go -- the services that listen when their list is empty

package config

import (
	"net"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
)

// TestAPIDefaultsAgreeWithTheModel compares every place that states the default
// REST or gRPC endpoint.
//
// VALIDATES: the YANG refines, the schema ze doctor reads and the listen
// variables all state the endpoint the daemon binds, and it is loopback.
// PREVENTS: one of them drifting, so that an enabled transport is refused by the
// server or probed on an address nothing binds.
func TestAPIDefaultsAgreeWithTheModel(t *testing.T) {
	RegisterBuiltinListenerDefaults()
	schema := listenerTestSchema(t)
	declared := make(map[string]string)
	for _, entry := range env.AllEntries() {
		declared[entry.Key] = entry.Default
	}
	assert.True(t, net.ParseIP(APIDefaultHost).IsLoopback(), "the default %s must be loopback", APIDefaultHost)

	for _, tc := range []struct {
		service, module, variable, port, listen string
	}{
		{
			service:  "api-server-rest",
			module:   "../api/rest/yang/ze-rest-conf.yang",
			variable: "ze.api-server.rest.listen",
			port:     APIDefaultRESTPort,
			listen:   APIDefaultRESTListen,
		},
		{
			service:  "api-server-grpc",
			module:   "../api/grpc/yang/ze-grpc-conf.yang",
			variable: "ze.api-server.grpc.listen",
			port:     APIDefaultGRPCPort,
			listen:   APIDefaultGRPCListen,
		},
	} {
		t.Run(tc.service, func(t *testing.T) {
			source, err := os.ReadFile(tc.module)
			require.NoError(t, err)
			module := strings.Join(strings.Fields(string(source)), " ")
			assert.Contains(t, module, `refine ip { default "`+APIDefaultHost+`"; }`)
			assert.Contains(t, module, "refine port { default "+tc.port+"; }")
			assert.Contains(t, module, "one endpoint, "+APIDefaultHost+" port "+tc.port+",")

			for _, svc := range DiscoverListenerServices(schema) {
				if svc.Name == tc.service {
					assert.Equal(t, APIDefaultHost, svc.DefaultIP)
					assert.Equal(t, tc.port, svc.DefaultPort)
				}
			}
			listenersWhenEmptyMu.RLock()
			ips, listens := listenersWhenEmpty[tc.service]
			listenersWhenEmptyMu.RUnlock()
			assert.True(t, listens, "ze doctor must probe the transport when its list is empty")
			assert.Empty(t, ips, "the empty list binds the schema default")

			assert.Equal(t, tc.listen, declared[tc.variable])
		})
	}
}
