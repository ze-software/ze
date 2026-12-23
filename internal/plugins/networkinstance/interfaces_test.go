// Design: docs/architecture/cli/command-namespacing.md -- the interfaces of a network instance

package networkinstance

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: AC-19, the list: the plugin reads the instances and the interfaces
// from one delivery. A deleted root arrives as an empty object and leaves
// nothing behind, and a delivery with neither root is no config.
// PREVENTS: a list that keeps an interface the config no longer has.
func TestNetworkInstanceSections(t *testing.T) {
	const (
		interfaces = `{"interface":{"ethernet":{"eth0":{"unit":{"100":{"vlan-id":"100"}}}},"veth":{"v0":{"peer":"v1"}},"loopback":{"unit":{"0":{}}}}}`
		instances  = `{"network":{"instance":{"red":{"table":"1001","interface":["eth0.100"]}}}}`
	)
	for _, tc := range []struct {
		name       string
		sections   []sdk.ConfigSection
		named      int
		unassigned []string
	}{
		{"both roots", []sdk.ConfigSection{{Root: "network", Data: instances}, {Root: "interface", Data: interfaces}}, 1, []string{"eth0", "v0", "v1"}},
		{"no instance", []sdk.ConfigSection{{Root: "interface", Data: interfaces}, {Root: "network", Data: `{"network":{}}`}}, 0, []string{"eth0", "eth0.100", "v0", "v1"}},
		{"interfaces deleted", []sdk.ConfigSection{{Root: "network", Data: `{"network":{}}`}, {Root: "interface", Data: `{}`}}, 0, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view, found, err := parseNetworkInstanceSections(tc.sections)
			require.NoError(t, err)
			assert.True(t, found)
			assert.Len(t, view.instances.Named(), tc.named)
			assert.Equal(t, tc.unassigned, view.unassigned)
		})
	}

	_, found, err := parseNetworkInstanceSections([]sdk.ConfigSection{{Root: "bgp", Data: `{}`}})
	require.NoError(t, err)
	assert.False(t, found)
	_, _, err = parseNetworkInstanceSections([]sdk.ConfigSection{{Root: "interface", Data: `{`}})
	assert.Error(t, err)

	registration := registry.LookupWithoutYANG(pluginName)
	require.NotNil(t, registration)
	assert.Equal(t, []string{"interface"}, registration.ConfigReads, "a change of `interface` alone reaches the plugin")
}

// VALIDATES: AC-19 and AC-31, the router with no named instance: with no plugin
// running, the default instance lists the interfaces of the running config. A
// daemon that holds no running config refuses. A web-only process runs no router
// and answers the default instance with no interface.
// PREVENTS: an empty list on a router that has interfaces, and a web-only process
// that reports a daemon.
func TestShowNetworkInstanceInterfacesWithoutPlugin(t *testing.T) {
	server := newServerWithConfig(t, map[string]any{"interface": map[string]any{
		"dummy": map[string]any{"d1": map[string]any{}, "d0": map[string]any{}},
	}})
	assert.JSONEq(t, `[{"name":"default","table-id":254,"state":"active","interfaces":["d0","d1"]}]`, dispatchShow(t, server))

	response := dispatchLine(t, newServerWithConfig(t, nil), cmdShowNetworkInstance)
	assert.Equal(t, plugin.StatusError, response.Status)
	assert.Contains(t, response.Error, "the interfaces of the router could not be read")
	assert.Contains(t, response.Error, "the daemon holds no running config")

	webOnly, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	assert.JSONEq(t, defaultInstanceRows, dispatchShow(t, webOnly))
	response = dispatchLine(t, webOnly, cmdShowNetworkInstance+" | limit name red")
	assert.Equal(t, plugin.StatusError, response.Status)
	assert.Contains(t, response.Error, "no network instance is named")
}

// VALIDATES: AC-17, the wiring: each config door refuses a registered use of an
// interface of a named instance, with the code of the network block, before it
// refuses the instance itself.
// PREVENTS: a registry of uses that no config door reads.
func TestInterfaceUseRefusedOnEveryDoor(t *testing.T) {
	t.Cleanup(ni.ReplaceInterfaceUsesForTest(ni.InterfaceUse{
		Feature:     "a probe",
		SchemaPaths: []string{"probe/target"},
		Kind:        ni.InterfaceUseName,
		Values: func(map[string]any) []ni.InterfaceUseValue {
			return []ni.InterfaceUseValue{{Value: "d0", Path: "probe target"}}
		},
	}))
	for door, load := range configDoors {
		t.Run(door, func(t *testing.T) {
			_, err := load("interface { dummy d0 { } } network { instance red { table 1001; interface [ d0 ]; } }", "test.conf", nil)
			require.ErrorIs(t, err, config.ErrCustomValidation)
			coded, ok := errors.AsType[*config.CodedError](err)
			require.True(t, ok, "want a refusal with a code, got %v", err)
			assert.Equal(t, codeConfigNetworkInstance, coded.Code)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, `probe target: interface "d0" belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "a probe works in the default network instance only", refusal.Why())
			assert.Equal(t, "delete network instance red interface d0", refusal.Fix())
		})
	}
}
