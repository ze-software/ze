// Design: docs/architecture/cli/command-namespacing.md -- a server address that names an interface of another instance
// Related: register_mirror_zone.go -- the registration this file judges

package container

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for a registry mirror: a link-local address that names a
// member of a named instance is refused with the path of the leaf, the feature
// and the fix, also for a registry that is not the first. A registry name a
// command must quote is quoted. The zone of an interface of the default
// instance, an address with no zone, a host name and a registry with no mirror
// are accepted.
// PREVENTS: an image fetch that asks each blob of a mirror it cannot reach.
//
// MUTATION: remove the registration, and every refused row is accepted. Return
// after the first registry, and "second registry" is accepted. Write
// registry.Key without QuoteCommandWord, and "quoted name" has another path.
func TestMirrorZone(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	for _, tc := range []struct{ name, registries, path string }{
		{"member", `{"docker.io": {"mirror": {"address": "fe80::1%eth0"}}}`, "container registry docker.io mirror address"},
		{"second registry", `{"docker.io": {"mirror": {"address": "fe80::1%eth2"}}, "ghcr.io": {"mirror": {"address": "fe80::1%eth0"}}}`, "container registry ghcr.io mirror address"},
		{"quoted name", `{"[2001:db8::1]:5000": {"mirror": {"address": "fe80::1%eth0"}}}`, `container registry "[2001:db8::1]:5000" mirror address`},
		{"another interface", `{"docker.io": {"mirror": {"address": "fe80::1%eth2"}}}`, ""},
		{"no zone", `{"docker.io": {"mirror": {"address": "2001:db8::1"}}}`, ""},
		{"host name", `{"docker.io": {"mirror": {"address": "mirror.example.net"}}}`, ""},
		{"no mirror", `{"docker.io": {}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"container": {"registry": `+tc.registries+`},
				"interface": {"ethernet": {"eth0": {}, "eth2": {}}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if tc.path == "" {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, tc.path+`: interface "eth0" belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "a link-local connection to a registry mirror works in the default network instance only", refusal.Why())
			assert.Equal(t, "delete network instance red interface eth0", refusal.Fix())
		})
	}
}
