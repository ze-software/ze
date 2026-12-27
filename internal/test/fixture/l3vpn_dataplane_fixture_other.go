//go:build !linux

// Design: docs/architecture/mpls/mpls-kernel.md -- non-Linux stub for L3VPN dataplane fixture
// Related: l3vpn_dataplane_fixture.go -- shared L3VPN fixture registration
// Related: l3vpn_dataplane_fixture_linux.go -- Linux kernel netlink implementation

package fixture

import (
	"context"
	"errors"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func l3vpnKernelDriver(ctx context.Context, _ []string) error {
	if sdk.QueryModeRequested() {
		return busRunPlugin(ctx, l3vpnKernelEndpointName, l3vpnProducerReg(), nil, nil)
	}
	return errors.New("plugin/ni-l3vpn-dataplane requires Linux")
}
