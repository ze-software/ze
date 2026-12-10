// Design: docs/architecture/config/yang-config-design.md -- protocol RPC publication.
// Related: internal/core/ipc/yang/ze-plugin-engine.yang -- selected output and cancellation.
// Related: internal/component/bgp/yang/ze-bgp-api.yang -- original source leases.
package docyangcontract

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSelectedOutputRPCsPublishTheirProtocolMethods loads the registered schema
// and checks that plugins can discover the exact methods their SDK sends,
// without turning authenticated process operations into operator commands.
// MUTATION: removing any ze:method leaves that RPC unnamed and fails this test.
func TestSelectedOutputRPCsPublishTheirProtocolMethods(t *testing.T) {
	schema, err := yang.DefaultLoader()
	require.NoError(t, err)
	publication, err := yang.PublishedRPCs(schema)
	require.NoError(t, err)
	for _, test := range []struct {
		module, name, method string
	}{
		{"ze-bgp-api", "source-lease", rpc.MethodSourceLease},
		{"ze-plugin-engine", "cancel-request", rpc.MethodCancelRequest},
		{"ze-plugin-engine", "select-routes", rpc.MethodSelectRoutes},
	} {
		t.Run(test.name, func(t *testing.T) {
			found := 0
			for _, operation := range publication.Protocol {
				if operation.Module != test.module {
					continue
				}
				if operation.Name != test.name {
					continue
				}
				found++
				require.Equal(t, test.method, operation.WireMethod)
			}
			require.Equal(t, 1, found, "the protocol declares its exact method once")
			for _, operation := range publication.Unnamed {
				if operation.Module == test.module {
					require.NotEqual(t, test.name, operation.Name, "plugins need a published wire method")
				}
			}
			for _, command := range publication.Commands {
				require.NotEqual(t, test.method, command.WireMethod, "a process operation grants no operator command")
			}
		})
	}

	// A real operator command stays in the command publication. Protocol
	// classification must not provide an escape from command-handler checks.
	// show bgp is that command: its ze:command node publishes ze-bgp:overview
	// and points its ze:rpc at ze-bgp-api:overview, the same shape the retired
	// peer listing had.
	operator := 0
	for _, command := range publication.Commands {
		if command.WireMethod != "ze-bgp:overview" {
			continue
		}
		operator++
		require.Equal(t, "ze-bgp-api", command.Module, "show bgp documents its input in ze-bgp-api")
		require.Equal(t, "overview", command.Name, "show bgp points at the overview rpc")
	}
	require.Equal(t, 1, operator, "the show bgp operator command remains published once")
	for _, operation := range publication.Protocol {
		require.NotEqual(t, "ze-bgp:overview", operation.WireMethod)
	}
	for _, operation := range publication.Unnamed {
		if operation.Module == "ze-bgp-api" {
			require.NotEqual(t, "overview", operation.Name, "show bgp's rpc is published under its command")
		}
	}
}
