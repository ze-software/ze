// Design: docs/architecture/address-group-owner.md -- the url member source, which the default instance downloads
// Related: register_url_zone.go -- the registration this file judges

package addressgroup

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the URL of an address group: a server on the link of an
// interface of a named instance is refused with the path of the leaf, also in
// the second group. Another link passes.
// PREVENTS: a firewall rule that waits for a list no packet can fetch.
//
// MUTATION: remove the call of ni.RegisterInterfaceUse, and each refused case
// is accepted. Return after the first group, and "second group" is accepted.
func TestInterfaceUsesGroupURL(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	for _, tc := range []struct {
		name, groups string
		refused      bool
	}{
		{"one group", `{"feed": {"url": "http://[fe80::1%25eth0]/list"}}`, true},
		{"second group", `{"cdn": {"url": "https://lists.example.net/cdn"}, "feed": {"url": "https://[fe80::1%25eth0]:8443/list"}}`, true},
		{"another link", `{"feed": {"url": "http://[fe80::1%25eth1]/list"}}`, false},
		{"no link", `{"feed": {"url": "http://[2001:db8::1]/list"}}`, false},
		{"another source", `{"feed": {"dns": "www.example.net"}}`, false},
		{"no group", `{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"policy": {"address-group": `+tc.groups+`},
				"interface": {"ethernet": {"eth0": {}, "eth1": {}}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, `policy address-group feed url: interface "eth0" belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "a link-local connection to the server of an address group list works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, groupURLZoneUses(nil), "an absent section names no interface")
}
