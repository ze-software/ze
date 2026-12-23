// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface or a local address
// Related: register_interface_use.go -- the registrations this file judges

package dhcpserver

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the DHCP server: a listen interface, an interface whose
// learned DNS servers a subnet hands out, and a server identifier are each
// refused with their path when they belong to a named instance. The name of a
// shared network is quoted when a command needs it. Values of the default
// instance pass, and so does every value while the server is disabled.
// PREVENTS: a DHCP server that no client reaches, or that hands out DNS servers
// of another instance.
//
// MUTATION: remove receivedInterfaceUses from the registration, and "learned
// DNS" is accepted. Remove the second registration, and "server identifier" is
// accepted. Return after the first subnet, and "second subnet" is accepted.
// Remove the check of enabled, and each "disabled" case is refused. Write
// network.Key without QuoteCommandWord, and "quoted network" has another path.
func TestInterfaceUsesDHCPServer(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	const (
		named   = `: interface "eth0" belongs to network instance red`
		address = `: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`
	)
	for _, tc := range []struct{ name, server, problem string }{
		{
			"listen interface", `{"enabled": "true", "listen-interface": "eth0"}`,
			"service dhcp-server listen-interface" + named,
		},
		{
			"second listen interface", `{"enabled": "true", "listen-interface": ["eth1", "eth0"]}`,
			"service dhcp-server listen-interface" + named,
		},
		{
			"learned DNS", `{"enabled": "true", "shared-network": {"lan": {"subnet": {"192.0.2.0/24": {"dns-source": {"received-interface": "eth0"}}}}}}`,
			"service dhcp-server shared-network lan subnet 192.0.2.0/24 dns-source received-interface" + named,
		},
		{
			"server identifier", `{"enabled": "true", "shared-network": {"lan": {"subnet": {"192.0.2.0/24": {"server-identifier": "192.0.2.1"}}}}}`,
			"service dhcp-server shared-network lan subnet 192.0.2.0/24 server-identifier" + address,
		},
		{
			"second subnet", `{"enabled": "true", "shared-network": {"lan": {"subnet": {"192.0.2.0/25": {}, "192.0.2.128/25": {"server-identifier": "192.0.2.1"}}}}}`,
			"service dhcp-server shared-network lan subnet 192.0.2.128/25 server-identifier" + address,
		},
		{
			"quoted network", `{"enabled": "true", "shared-network": {"first floor": {"subnet": {"192.0.2.0/24": {"server-identifier": "192.0.2.1"}}}}}`,
			`service dhcp-server shared-network "first floor" subnet 192.0.2.0/24 server-identifier` + address,
		},
		{"outside listen interface", `{"enabled": "true", "listen-interface": "eth1"}`, ""},
		{
			"outside subnet", `{"enabled": "true", "shared-network": {"lan": {"subnet": {"192.0.2.0/24": {
				"dns-source": {"received-interface": "eth1"}, "server-identifier": "192.0.2.2"}}}}}`, "",
		},
		{"disabled listen interface", `{"enabled": "false", "listen-interface": "eth0"}`, ""},
		{
			"disabled subnet", `{"shared-network": {"lan": {"subnet": {"192.0.2.0/24": {
				"dns-source": {"received-interface": "eth0"}, "server-identifier": "192.0.2.1"}}}}}`, "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"service": {"dhcp-server": `+tc.server+`},
				"interface": {"ethernet": {
					"eth0": {"unit": {"0": {"ipv4": {"address": "192.0.2.1/24"}}}},
					"eth1": {"unit": {"0": {"ipv4": {"address": "192.0.2.2/24"}}}}}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if tc.problem == "" {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, tc.problem, refusal.Problem())
			assert.Equal(t, "the DHCP server works in the default network instance only", refusal.Why())
		})
	}
}

// VALIDATES: each reader of the DHCP server answers nothing for an absent
// section, and no value for a server identifier that is no address.
// PREVENTS: a panic or an empty name in the check of a config with no DHCP
// server.
//
// MUTATION: append the server identifier without ParseAddr, and the last
// assertion fails.
func TestInterfaceUsesDHCPServerNothingNamed(t *testing.T) {
	assert.Empty(t, listenInterfaceUses(nil))
	assert.Empty(t, receivedInterfaceUses(nil))
	assert.Empty(t, serverIdentifierUses(nil))

	var root map[string]any
	require.NoError(t, json.Unmarshal([]byte(`{"service": {"dhcp-server": {"enabled": "true",
		"shared-network": {"lan": {"subnet": {"192.0.2.0/24": {"server-identifier": "eth0"}}}}}}}`), &root))
	assert.Len(t, subnetsInUse(root), 1)
	assert.Empty(t, serverIdentifierUses(root))
}
