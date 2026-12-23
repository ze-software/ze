// Design: docs/architecture/config/syntax.md -- dynamic group configuration
// Overview: peers.go -- dynamicGroupsFromTree, the code under test

package bgpconfig

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDynamicGroupRefusalNamesTheGroupOnce loads a dynamic group whose template
// has no local AS, with no global one.
//
// VALIDATES: the refusal names the group once and gives the command that fixes it.
// PREVENTS: `bgp/group edge: dynamic group edge: ...` in front of an operator.
func TestDynamicGroupRefusalNamesTheGroupOnce(t *testing.T) {
	_, err := dynamicGroupsFromTree(map[string]any{
		"dynamic-groups": []DynamicGroupTemplate{{
			GroupName: "edge",
			Template:  map[string]any{"connection": map[string]any{"local": map[string]any{"ip": "auto"}}},
		}},
	})
	require.Error(t, err)
	require.Equal(t, 1, strings.Count(err.Error(), "edge"), err.Error())
	require.Contains(t, err.Error(), "fix: set bgp session asn local <asn>")
}
