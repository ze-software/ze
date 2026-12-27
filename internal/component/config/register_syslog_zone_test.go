// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface
// Related: register_syslog_zone.go -- the registration this file judges

package config

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the syslog server: an address on the link of an
// interface of a named instance is refused with the path of the leaf, with and
// without a port, whatever the log backend is. Another link passes.
// PREVENTS: a commit that ends the logs, because no packet reaches the server.
//
// MUTATION: remove the call of ni.RegisterInterfaceUse, and each refused case
// is accepted. Answer nothing when the backend is not syslog, and "another
// backend" is accepted.
func TestInterfaceUsesSyslogServer(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	for _, tc := range []struct {
		name, syslog string
		wantSetting  string
		refused      bool
	}{
		{
			name:        "address with a port",
			syslog:      `{"enabled": true, "host": {"[fe80::1%eth0]:514": {"source-address": "auto"}}}`,
			wantSetting: `system log syslog host "[fe80::1%eth0]:514"`,
			refused:     true,
		},
		{
			name:        "address",
			syslog:      `{"enabled": true, "host": {"fe80::1%eth0": {"source-address": "auto"}}}`,
			wantSetting: `system log syslog host fe80::1%eth0`,
			refused:     true,
		},
		{
			name:        "syslog disabled still checks host zone",
			syslog:      `{"enabled": false, "host": {"fe80::1%eth0": {"source-address": "auto"}}}`,
			wantSetting: `system log syslog host fe80::1%eth0`,
			refused:     true,
		},
		{"another link", `{"host": {"fe80::1%eth1": {"source-address": "auto"}}}`, "", false},
		{"no link", `{"host": {"2001:db8::1": {"source-address": "auto"}}}`, "", false},
		{"local socket", `{"socket": {"/dev/log": {}}}`, "", false},
		{"no host", `{}`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"system": {"log": {"syslog": `+tc.syslog+`}},
				"interface": {"ethernet": {"eth0": {}, "eth1": {}}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, tc.wantSetting+`: interface "eth0" belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "a link-local connection to the syslog server works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, syslogZoneUses(nil), "an absent section names no interface")
}

// VALIDATES: Spec vrf-4-protocols-and-services 4c Phase 1 (AC-17) -- a syslog
// collector in a named network instance accepts a link-local zone on an
// interface of that instance and refuses interfaces of default, another
// instance, or a VRF device, naming the host, interface, and instance.
// PREVENTS: a syslog host in mgmt being blocked on mgmt interfaces or silently
// accepting a link-local zone in default/another VRF.
func TestInterfaceUsesSyslogServerInInstance(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{
		{Name: "mgmt", TableID: 1001, Interfaces: []string{"eth1"}},
		{Name: "red", TableID: 1002, Interfaces: []string{"eth2"}},
	})
	require.NoError(t, err)

	run := func(syslogJSON string) error {
		var root map[string]any
		require.NoError(t, json.Unmarshal([]byte(`{
			"system": {"log": {"syslog": `+syslogJSON+`}},
			"interface": {"ethernet": {"eth0": {}, "eth1": {}, "eth2": {}}}}`), &root))
		return ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
	}

	// Positive: mgmt host using eth1 (in mgmt), with and without port.
	require.NoError(t, run(`{"host": {"fe80::1%eth1": {"source-address": "auto", "network-instance": "mgmt"}}}`))
	require.NoError(t, run(`{"host": {"[fe80::1%eth1]:514": {"source-address": "auto", "network-instance": "mgmt"}}}`))

	// Negative: mgmt host using eth0 (default instance).
	errDef := run(`{"host": {"fe80::1%eth0": {"source-address": "auto", "network-instance": "mgmt"}}}`)
	refDef, ok := errors.AsType[*opererr.Error](errDef)
	require.True(t, ok, "want opererr.Error, got %v", errDef)
	assert.Equal(t, `system log syslog host fe80::1%eth0: interface "eth0" is not in network instance mgmt`, refDef.Problem())
	assert.Equal(t, "network instance mgmt sends and receives only on its own interfaces", refDef.Why())
	assert.Equal(t, "set network instance mgmt interface eth0", refDef.Fix())

	// Negative: mgmt host using eth2 (in red).
	errRed := run(`{"host": {"fe80::1%eth2": {"source-address": "auto", "network-instance": "mgmt"}}}`)
	refRed, ok := errors.AsType[*opererr.Error](errRed)
	require.True(t, ok, "want opererr.Error, got %v", errRed)
	assert.Equal(t, `system log syslog host fe80::1%eth2: interface "eth2" belongs to network instance red, not to network instance mgmt`, refRed.Problem())
	assert.Equal(t, "delete network instance red interface eth2, then set network instance mgmt interface eth2", refRed.Fix())

	// Negative: default host (omitted and explicit "default") using eth1 (in mgmt).
	for _, entry := range []string{
		`{"host": {"fe80::1%eth1": {"source-address": "auto"}}}`,
		`{"host": {"fe80::1%eth1": {"source-address": "auto", "network-instance": "default"}}}`,
	} {
		errOut := run(entry)
		refOut, ok := errors.AsType[*opererr.Error](errOut)
		require.True(t, ok, "want opererr.Error, got %v", errOut)
		assert.Equal(t, `system log syslog host fe80::1%eth1: interface "eth1" belongs to network instance mgmt`, refOut.Problem())
		assert.Equal(t, "a link-local connection to the syslog server works in the default network instance only", refOut.Why())
	}

	// Negative: mgmt host naming the VRF device itself.
	errVRF := run(`{"host": {"fe80::1%mgmt": {"source-address": "auto", "network-instance": "mgmt"}}}`)
	require.Error(t, errVRF)
	assert.Contains(t, errVRF.Error(), `"mgmt" is a network instance, not an interface`)

	assert.Empty(t, syslogZoneInInstanceUses(nil), "an absent section names no interface")
}
