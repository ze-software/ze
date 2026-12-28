//go:build !linux

// Design: docs/architecture/plugin/rib-storage-design.md -- non-Linux stub for L3VPN PE check fixture
// Related: register_l3vpn_pe.go -- fixture registrations
// Related: l3vpn_pe_fixture_linux.go -- Linux kernel netlink implementation

package fixture

import (
	"context"
	"errors"
)

func l3vpnVerifyKernelPopForLabel(_ uint32) (vrfName string, tableID uint32, ok bool, err error) {
	return "", 0, false, errors.New("kernel AF_MPLS verification requires Linux")
}

func l3vpnPECheckDriver(_ context.Context, _ []string) error {
	return errors.New("plugin/ni-l3vpn-pe-check requires Linux")
}
