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
