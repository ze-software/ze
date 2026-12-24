// Design: docs/research/vpp-deployment-reference.md -- Linux Control Plane (LCP)
// Related: host_side.go -- EnsureHostSide and RemoveHostSide, which these two call

package ifacevpp

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/iface"
)

// SetupLCPPair gives a dummy or a bond its Linux device, as EnsureHostSide does
// for iface.HostSideOwned. It is a no-op when LCP is not enabled, so a test
// can call it unconditionally. hostName defaults to the ze interface name.
//
// It answers iface.ErrInterfaceExists when the interface already has that pair:
// this backend made it, or VPP kept it from an earlier run of Ze.
func (b *vppBackendImpl) SetupLCPPair(vppIface, hostName string) error {
	if hostName == "" {
		hostName = vppIface
	}
	result, err := b.EnsureHostSide(iface.HostSideRequest{
		Interface: vppIface, Configured: vppIface, HostName: hostName, Kind: iface.HostSideOwned,
	})
	if err != nil {
		return err
	}
	if result.Made {
		return nil
	}
	if result.Place == iface.HostSideNone {
		return nil // LCP is off, or ze doctor says why there is no pair.
	}
	return fmt.Errorf("ifacevpp: lcp pair %q: %w", vppIface, iface.ErrInterfaceExists)
}

// RemoveLCPPair removes the pair Ze made for vppIface. It does nothing when there
// is none.
func (b *vppBackendImpl) RemoveLCPPair(vppIface string) error {
	_, err := b.RemoveHostSide(vppIface)
	return err
}
