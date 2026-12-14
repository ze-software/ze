//go:build ze_vpp

// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: address_holds_boot_test.go -- policy HoldsBoot registration

package policy_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // The daemon's compiled-in registrations.
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: interface/wireguard holds boot via BootHoldRoots (refusing an
// invalid WireGuard allowed-ips @missing reference at ReadConfigForStart)
// without setting HoldsBoot on broad interface, so VPP startup still prunes
// kernel-only interface/.../dhcp and interface/tunnel/.../gre/ttl.
// PREVENTS: setting HoldsBoot on interface and breaking VPP startup pruning,
// or leaving an invalid WireGuard group reference silently excluded at boot.
func TestWireguardBootHoldPreservesVPPInterfacePruning(t *testing.T) {
	reg := registry.LookupWithoutYANG("interface")
	require.NotNil(t, reg)
	require.False(t, reg.HoldsBoot, "broad interface registration must not set HoldsBoot")
	require.Contains(t, reg.BootHoldRoots, "interface/wireguard")

	const badWG = `interface {
		wireguard wg0 {
			private-key "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=";
			peer branch {
				public-key "AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI=";
				allowed-ips [ @missing ];
			}
		}
	}`
	wgPath := filepath.Join(t.TempDir(), "wg-bad.conf")
	_, strictErr := config.ReadConfig(badWG, wgPath, nil)
	require.Error(t, strictErr)
	require.ErrorContains(t, strictErr, "missing")
	_, startErr := config.ReadConfigForStart(badWG, wgPath, nil)
	require.Error(t, startErr, "bad WireGuard allowed-ips reference must halt startup")
	require.ErrorContains(t, startErr, "missing")

	const vppIface = `interface {
		backend vpp;
		ethernet eth0 {
			mtu 1500;
			unit 0 {
				ipv4 {
					dhcp {
						enabled true;
					}
				}
			}
		}
		tunnel gre0 {
			encapsulation {
				gre {
					local {
						ip 192.0.2.1;
					}
					remote {
						ip 192.0.2.2;
					}
					ttl 64;
				}
			}
		}
	}
	firewall {
		backend vpp;
	}`
	vppPath := filepath.Join(t.TempDir(), "vpp-iface.conf")
	res, err := config.ReadConfigForStart(vppIface, vppPath, nil)
	require.NoError(t, err, "VPP startup must still prune kernel-only dhcp and gre ttl under interface")
	require.Len(t, res.ExcludedDataPlane, 2)
	ifaceRoot := res.Tree.GetContainer("interface")
	require.NotNil(t, ifaceRoot)
	eth0 := ifaceRoot.GetList("ethernet")["eth0"]
	require.NotNil(t, eth0)
	unit0 := eth0.GetList("unit")["0"]
	require.NotNil(t, unit0)
	require.Nil(t, unit0.GetContainer("ipv4").GetContainer("dhcp"), "dhcp container must be pruned on VPP")
	require.Nil(t, ifaceRoot.GetList("tunnel")["gre0"], "tunnel gre0 with kernel-only ttl must be pruned on VPP")
}
