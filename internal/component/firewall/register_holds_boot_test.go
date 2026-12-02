// Design: docs/architecture/core-design.md -- Firewall plugin registration
// Related: register.go -- the registration that declares HoldsBoot
// Related: register_producer_verify.go -- the firewall registers no service block

package firewall

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: the firewall registration declares HoldsBoot, so the start-time
// data-plane exclusion (config.excludeDataPlaneMismatches) refuses a start that
// would leave the firewall out or prune a node under its roots, instead of
// starting ze without it (plan/records/ruling-essential-services-hold-boot.md).
// PREVENTS: a registration edit that drops the declaration and lets ze start
// in service with no firewall.
func TestFirewallRegistrationHoldsBoot(t *testing.T) {
	reg := registry.Lookup("firewall")
	require.NotNil(t, reg, "the firewall registration must be registered")
	require.True(t, reg.HoldsBoot, "the firewall is an essential service and must hold the boot")
	require.Contains(t, reg.ConfigRoots, ConfigRoot, "HoldsBoot protects the roots the firewall owns")
}
