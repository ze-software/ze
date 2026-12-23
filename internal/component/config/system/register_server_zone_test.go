// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance whose server address names an interface
// Related: register_server_zone.go -- the registration this file judges

package system

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the URLs under `system`: a server on the link of an
// interface of a named instance is refused with the path of its setting, list
// key included, for each of the four. Another link passes.
// PREVENTS: an archive that is never uploaded, or an update that is never
// found, because no packet reaches the server.
//
// MUTATION: remove the call of ni.RegisterInterfaceUse, and each refused case
// is accepted. Remove one call of add, and the cases of its setting are.
func TestInterfaceUsesSystemServers(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	for _, tc := range []struct {
		name, system string
		path         string // the refused setting, empty when the config is accepted
	}{
		{"PeeringDB", `{"peeringdb": {"url": "https://[fe80::1%25eth0]"}}`, "system peeringdb url"},
		{
			"second delegation file",
			`{"rir": {"delegation-source": {
				"arin": {"url": "https://mirror.example.net/arin"},
				"ripencc": {"url": "https://[fe80::1%25eth0]/ripencc"}}}}`,
			"system rir delegation-source ripencc url",
		},
		{"update manifest", `{"update-check": {"url": "https://[fe80::1%25eth0]:8443/version.json"}}`, "system update-check url"},
		{
			"second archive",
			`{"archive": {
				"disk": {"location": "file:///var/backups"},
				"off site": {"location": "https://[fe80::1%25eth0]/configs"}}}`,
			`system archive "off site" location`,
		},
		{
			"another link",
			`{"peeringdb": {"url": "https://[fe80::1%25eth1]"},
			  "rir": {"delegation-source": {"arin": {"url": "https://[fe80::1%25eth1]/arin"}}},
			  "update-check": {"url": "https://[fe80::1%25eth1]/version.json"},
			  "archive": {"remote": {"location": "https://[fe80::1%25eth1]/configs"}}}`,
			"",
		},
		{
			"no link",
			`{"peeringdb": {"url": "https://www.peeringdb.com"},
			  "rir": {"delegation-source": {"arin": {"file": "arin.txt"}}},
			  "update-check": {"url": "https://[2001:db8::1]/version.json"},
			  "archive": {"disk": {"location": "file:///var/backups"}}}`,
			"",
		},
		{"no server", `{}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"system": `+tc.system+`,
				"interface": {"ethernet": {"eth0": {}, "eth1": {}}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if tc.path == "" {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, tc.path+`: interface "eth0" belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "a link-local connection to the server of a system URL works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, serverZoneUses(nil), "an absent section names no interface")
}
