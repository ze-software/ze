// Design: docs/architecture/config/syntax.md -- a one-line list entry
// Related: yang_schema_order_test.go -- sharedListSlots, the slots of bus/hub/client

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHubClientLineGrantsOnlyPastTheRoot reads one-line entries of bus hub client.
//
// VALIDATES: the first five values reach the leaves they had before relay-profile
// joined the list, and leave it unset. Only a value after the root, or a bracket,
// reaches relay-profile, as one string that its own check then judges.
// PREVENTS: a line written before relay-profile existed that gives the hub rights
// on the device.
func TestHubClientLineGrantsOnlyPastTheRoot(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err)

	const five = "192.0.2.1 1791 " + labelTestSecret + " auto rootca"
	for _, tc := range []struct {
		name    string
		values  string
		ca      string
		profile string
	}{
		{"five values", five, "rootca", ""},
		{"a sixth value", five + " admin", "rootca", "admin"},
		{"a seventh value", five + " admin extra", "rootca", "admin extra"},
		{"a bracket", five + " [ admin ]", "rootca", "[ admin ]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := NewParser(schema).Parse("bus { hub { client edge-01 " + tc.values + "; } }")
			require.NoError(t, err)

			client := tree.GetContainer("bus").GetContainer("hub").GetList("client")["edge-01"]
			require.NotNil(t, client)
			ca, _ := client.Get("ca")
			profile, granted := client.Get("relay-profile")
			assert.Equal(t, tc.ca, ca)
			assert.Equal(t, tc.profile, profile)
			assert.Equal(t, tc.profile != "", granted)
		})
	}
}
