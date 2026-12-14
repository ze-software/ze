//go:build ze_policyroute && ze_vpp

// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: register.go -- policy plugin HoldsBoot registration

package policy_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // The daemon's compiled-in registrations.
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
)

// VALIDATES: data-plane exclusion refuses to prune the whole policy root or a child.
// PREVENTS: a policy route disappearing while a different data plane forwards traffic.
func TestPolicyRegistrationHoldsBoot(t *testing.T) {
	const input = `interface { backend vpp; }
	firewall { backend vpp; }
	policy {
		route R {
			interface "eth*";
			rule block-quic {
				when { destination-port 443; protocol udp; }
				then { drop; }
			}
		}
	}`
	path := filepath.Join(t.TempDir(), "policy.conf")
	_, strict := config.ReadConfig(input, path, nil)
	require.ErrorContains(t, strict, "policy route")
	require.ErrorContains(t, strict, "set interface backend kernel")
	_, start := config.ReadConfigForStart(input, path, nil)
	require.EqualError(t, start, strict.Error())
	reg := registry.LookupWithoutYANG(policy.PluginName)
	require.NotNil(t, reg)
	require.True(t, reg.HoldsBoot)
	require.Contains(t, reg.ConfigRoots, policy.RootName)
}
