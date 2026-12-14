// Design: docs/architecture/firewall/README.md -- Firewall plugin registration and policy ConfigReads
// Related: register.go -- declares policy in ConfigReads

package firewall

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: The firewall plugin reads the policy root via ConfigReads without owning it,
// so a policy-only config never auto-loads firewall and VerifyConfig accepts a policy-only delivery (A-1).
// PREVENTS: Adding policy to ConfigRoots (which would start firewall on policy-only configs) or
// omitting policy from ConfigReads (which would starve firewall of group definitions on reload).
func TestFirewallReadsGroupLists(t *testing.T) {
	reg := registry.Lookup("firewall")
	require.NotNil(t, reg, "the firewall registration must be registered")
	require.Contains(t, reg.ConfigReads, configRootPolicy, "firewall must read policy via ConfigReads")
	require.NotContains(t, reg.ConfigRoots, configRootPolicy, "firewall must not own policy in ConfigRoots")
	require.Contains(t, reg.ConfigSectionRoots(), configRootPolicy, "ConfigSectionRoots must include policy")

	selected := registry.PluginsForConfigPaths([]string{configRootPolicy, configRootPolicy + "/address-group"})
	require.NotContains(t, selected, "firewall", "a policy-only config must not auto-load firewall")

	err := VerifyConfig([]sdk.ConfigSection{
		{
			Root: configRootPolicy,
			Data: `{"policy":{"address-group":{"noc":{"cidr":["198.51.100.0/24"]}}}}`,
		},
	})
	require.NoError(t, err, "VerifyConfig must accept a policy-only delivery without loading firewall")
}
