// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- the Flowtriq report client, which works in the default instance
// Related: register_api_zone.go -- the registration this file judges

package flowtriq

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the Flowtriq API: a server on the link of an interface
// of a named instance is refused with the path of the leaf when the reporter is
// enabled. Another link passes, and so does a reporter that is not enabled.
// PREVENTS: a reporter whose reports no packet carries.
//
// MUTATION: remove the call of ni.RegisterInterfaceUse, and "enabled" is
// accepted. Remove the read of `enabled`, and "disabled" and "not enabled" are
// refused.
func TestInterfaceUsesFlowtriqAPI(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	for _, tc := range []struct {
		name, reporter string
		refused        bool
	}{
		{"enabled", `{"enabled": "true", "api-base": "https://[fe80::1%25eth0]/api/v1"}`, true},
		{"disabled", `{"enabled": "false", "api-base": "https://[fe80::1%25eth0]/api/v1"}`, false},
		{"not enabled", `{"api-base": "https://[fe80::1%25eth0]/api/v1"}`, false},
		{"another link", `{"enabled": "true", "api-base": "https://[fe80::1%25eth1]/api/v1"}`, false},
		{"no link", `{"enabled": "true", "api-base": "https://[2001:db8::1]/api/v1"}`, false},
		{"default URL", `{"enabled": "true"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"ddos": {"flowtriq": `+tc.reporter+`},
				"interface": {"ethernet": {"eth0": {}, "eth1": {}}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, `ddos flowtriq api-base: interface "eth0" belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "a link-local connection to the Flowtriq API works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, apiBaseZoneUses(nil), "an absent section names no interface")
}
