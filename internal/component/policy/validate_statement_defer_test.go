// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: validate_statement.go -- DeferAddressValidationToReferenceWalk

package policy

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/policygroup"
)

// TestDeferAddressValidationSourcedGroup asks the shared deferral about a group
// whose members come from a registered source other than cidr.
//
// VALIDATES: such a group, a packet-set group included, is left to the whole-tree
// reference walk as a value and as a list key, alone and beside a static member,
// while a usable cidr group is not, so its consumer's own rules still run.
// PREVENTS: a consumer's tree validator refusing the group first with an unscoped
// error, which `ze config validate` labels config-validator-unavailable instead
// of config-yang-reference.
func TestDeferAddressValidationSourcedGroup(t *testing.T) {
	lookup := policygroup.FromSection(map[string]any{
		addressGroupList: map[string]any{
			"feed":   map[string]any{"fixture-src": "source"},
			"packet": map[string]any{"fixture-dyn": map[string]any{"family": "ipv4"}},
			"static": map[string]any{cidrSourceNode: []string{"10.0.0.0/8"}},
		},
	})
	for _, tc := range []struct {
		name     string
		members  []string
		isKey    bool
		deferred bool
	}{
		{name: "sourced value", members: []string{"@feed"}, deferred: true},
		{name: "sourced key", members: []string{"@feed"}, isKey: true, deferred: true},
		{name: "packet-set value", members: []string{"@packet"}, deferred: true},
		{name: "sourced beside a literal", members: []string{"192.0.2.0/24", "@feed"}, deferred: true},
		{name: "sourced beside a cidr group", members: []string{"@static", "@feed"}, deferred: true},
		{name: "cidr group value", members: []string{"@static"}},
		{name: "cidr group key", members: []string{"@static"}, isKey: true},
		{name: "cidr group beside a literal", members: []string{"@static", "192.0.2.0/24"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.deferred,
				DeferAddressValidationToReferenceWalk("fixture allow", tc.members, lookup, tc.isKey))
		})
	}
}
