// Design: docs/research/vpp-deployment-reference.md -- Linux Control Plane (LCP)
// Overview: ifacevpp.go -- vppBackendImpl
// Related: host_side.go -- which interface gets a pair, and what a refused one means
//
// A Linux Control Plane pair creates a Linux device that shadows a VPP dataplane
// interface, so kernel networking (the ze BGP listener, ssh, ...) can bind on a
// VPP-owned NIC. The pair is programmed with lcp_itf_pair_add_del.
//
// netns: the device lands in the namespace vpp.lcp.netns names. With the empty
// default Ze names none, and VPP takes its own default namespace, or the one it
// runs in when it has no default. ze doctor reports a namespace Ze does not run
// in, because BGP cannot bind there: doctor.go from the configuration, and
// doctor_lcp_netns.go from the pairs VPP holds.
//
// host name: Linux caps interface names at IFNAMSIZ-1 = 15 bytes, so a longer
// name is rejected rather than silently truncated (AC-7/R-5).

package ifacevpp

import (
	"errors"
	"fmt"
	"strings"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/lcp"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// lcpMaxHostName is the longest Linux interface name (IFNAMSIZ-1). The lcp
// binary API field is string[16] (15 usable bytes plus the NUL terminator).
const lcpMaxHostName = 15

// lcpHostNameMarks are the characters VPP takes in the name of a Linux device,
// beside letters and digits.
const lcpHostNameMarks = "-_%@:."

// getActiveLCPSettings is the seam ifacevpp uses to read the running VPP
// Manager's LCP configuration. Tests override it to inject settings without a
// live VPP component.
var getActiveLCPSettings = vppcomp.GetActiveLCPSettings

// SetupLCPPair gives a dummy or a bond its Linux device, as EnsureHostSide does
// for iface.HostSideOwned. It is a no-op when LCP is not enabled, so config-apply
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

// checkHostName answers nil for a name that VPP can give a Linux device.
func checkHostName(name string) error {
	if name == "" {
		return errors.New("the Linux device has no name")
	}
	if len(name) > lcpMaxHostName {
		return fmt.Errorf("%q exceeds %d bytes (Linux IFNAMSIZ); rename the interface or set a shorter host name", name, lcpMaxHostName)
	}
	switch name {
	case ".", "..": // Linux takes neither: both are directories.
		return fmt.Errorf("%q is not the name of a Linux device", name)
	}
	for _, r := range name {
		if !hostNameRune(r) {
			return fmt.Errorf("%q holds %q, and VPP takes letters, digits and %s only", name, r, lcpHostNameMarks)
		}
	}
	return nil
}

func hostNameRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	}
	return strings.ContainsRune(lcpHostNameMarks, r)
}

// lcpItfPair issues one lcp_itf_pair_add_del for the interface at index.
func (b *vppBackendImpl) lcpItfPair(add bool, index interface_types.InterfaceIndex, pair *hostPair) error {
	req := &lcp.LcpItfPairAddDel{
		IsAdd:      add,
		SwIfIndex:  index,
		HostIfName: pair.hostName,
		HostIfType: pair.hostType,
		Netns:      pair.netns,
	}
	reply := &lcp.LcpItfPairAddDelReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: LcpItfPairAddDel %q: %w", pair.hostName, err)
	}
	if err := api.RetvalToVPPApiError(reply.Retval); err != nil {
		return fmt.Errorf("ifacevpp: LcpItfPairAddDel %q: %w", pair.hostName, err)
	}
	return nil
}

// lcpPairNetns answers the netns field of lcp_itf_pair_add_del for a configured
// vpp.lcp.netns: the name as it is, `host` and `root` included, because to VPP
// they are names like any other.
//
// An empty field does NOT mean VPP's own namespace. VPP then takes its default
// namespace, which a VPP Ze did not start can have from its own startup.conf. So
// a name the operator wrote MUST NOT become an empty field.
func lcpPairNetns(configured string) string {
	return configured
}
