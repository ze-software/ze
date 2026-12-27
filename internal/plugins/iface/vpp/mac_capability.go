// Design: docs/research/vpp-deployment-reference.md -- VPP MAC address change capability and refusal formatting
// Overview: ifacevpp.go -- vppBackendImpl and Backend implementation
// Related: query.go -- vppBackendImpl.SetMACAddress
// Related: apply_view.go -- commitView embeds *vppBackendImpl and inherits MACChangeVerifier

package ifacevpp

import (
	"errors"
	"net"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ethernet_types"
	interfaces "go.fd.io/govpp/binapi/interface"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	_ iface.MACChangeVerifier = (*vppBackendImpl)(nil)
	_ iface.MACChangeVerifier = (*commitView)(nil)
)

const macEUI48Why = "VPP requires a 6-octet EUI-48 Ethernet address such as 02:aa:bb:cc:dd:ee"

// VerifyMACChange implements iface.MACChangeVerifier. It inspects live VPP
// SwInterfaceDetails read-only without mutating dataplane state and refuses
// interfaces that carry no L2 hardware address before apply touches any
// interface. Missing or not-yet-ready interfaces return nil; transport failures
// propagate intact so commitView fails closed.
func (b *vppBackendImpl) VerifyMACChange(ifaceName, mac, configPath string) error {
	if _, err := parseEUI48MAC(ifaceName, mac, configPath); err != nil {
		return err
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	_, details, err := b.resolveVerifiedLocked(ifaceName)
	if errors.Is(err, iface.ErrInterfaceNotFound) {
		return nil
	}
	if errors.Is(err, iface.ErrBackendNotReady) {
		return nil
	}
	if err != nil {
		return err
	}
	reason := vppMACChangeUnsupportedReason(details)
	if reason == "" {
		return nil
	}
	var problem textbuf.Buffer
	writeMACSubject(&problem, ifaceName, trimCString(details.InterfaceDevType), mac)
	problem.Str(reason)
	return opererr.New(
		problem.String(),
		"VPP refuses MAC address changes on this interface type, so the commit is rejected before any interface is modified",
		macChangeFix(ifaceName, configPath),
	)
}

// vppMACChangeUnsupportedReason returns the operator-facing refusal reason when
// live VPP SwInterfaceDetails proves the interface cannot change its MAC
// address, or "" when live metadata does not rule out MAC changes.
//
// In VPP v26.06, vnet_hw_interface_change_mac_address refuses any interface
// without a hardware L2 address (reported as an all-zero L2Address in
// SwInterfaceDetails). Interfaces with a non-zero L2Address pass verify so
// per-driver support is settled by VPP on apply without guessing.
func vppMACChangeUnsupportedReason(details *interfaces.SwInterfaceDetails) string {
	if details == nil {
		return ""
	}
	if details.L2Address == (ethernet_types.MacAddress{}) {
		return "interface has no L2 hardware address"
	}
	return ""
}

// parseEUI48MAC validates mac as a 6-octet EUI-48 Ethernet address. Invalid
// syntax or non-6-octet lengths (such as EUI-64) fail with a structured
// operator error naming ifaceName, mac, and either the exact config delete
// command (when configPath is non-empty) or a runnable inspection command.
func parseEUI48MAC(ifaceName, mac, configPath string) (net.HardwareAddr, error) {
	hw, err := net.ParseMAC(mac)
	if err != nil {
		var problem textbuf.Buffer
		writeMACSubject(&problem, ifaceName, "", mac)
		problem.Str("invalid MAC address syntax")
		return nil, opererr.Wrap(err, problem.String(), macEUI48Why, macChangeFix(ifaceName, configPath))
	}
	if len(hw) != 6 {
		var problem textbuf.Buffer
		writeMACSubject(&problem, ifaceName, "", mac)
		problem.Str("address is not a 6-octet EUI-48 MAC address")
		return nil, opererr.New(problem.String(), macEUI48Why, macChangeFix(ifaceName, configPath))
	}
	return hw, nil
}

// macChangeRefusal builds a structured operator error for a VPP
// SwInterfaceSetMacAddress refusal, wrapping refusal so errors.Is matches the
// underlying api.VPPApiError.
func macChangeRefusal(ifaceName, devClass, mac string, refusal api.VPPApiError) error {
	var problem textbuf.Buffer
	writeMACSubject(&problem, ifaceName, devClass, mac)
	problem.Str(macChangeRefusalCause(refusal)).Str(" (").Str(refusal.Error()).Byte(')')
	return opererr.Wrap(
		refusal,
		problem.String(),
		"VPP refused the MAC address change, so the interface keeps its previous address and the commit rolls back",
		showInterfaceFix(ifaceName),
	)
}

// macChangeRefusalCause maps known VPP MAC-change API errors to plain-language
// operator causes.
func macChangeRefusalCause(refusal api.VPPApiError) string {
	// Only the VPP MAC-change error codes carry specific operator causes; every other open VPPApiError takes the general refusal text.
	//exhaustive:ignore
	switch refusal {
	case api.UNIMPLEMENTED:
		return "VPP interface or driver does not support changing MAC address"
	case api.INVALID_SW_IF_INDEX:
		return "interface no longer exists in VPP"
	default:
		return "VPP refused the MAC address change"
	}
}

// writeMACSubject formats the common MAC refusal prefix into tb, including the
// VPP device class when known.
func writeMACSubject(tb *textbuf.Buffer, ifaceName, devClass, mac string) {
	tb.Reset().Str("interface ").Str(ifaceName)
	if devClass != "" {
		tb.Str(" (VPP ").Str(devClass).Byte(')')
	}
	tb.Str(" cannot set MAC address ").Str(mac).Str(": ")
}

// macChangeFix returns the exact config-delete command when configPath is
// known, or the runnable interface inspection command otherwise.
func macChangeFix(ifaceName, configPath string) string {
	if configPath == "" {
		return showInterfaceFix(ifaceName)
	}
	var tb textbuf.Buffer
	tb.Reset().Str("delete ").Str(configPath).Str(" mac address")
	return tb.String()
}

// showInterfaceFix builds the runnable inspection command for ifaceName.
func showInterfaceFix(ifaceName string) string {
	var tb textbuf.Buffer
	tb.Reset().Str("ze show interface | limit name ").Str(ifaceName).Str(" | extensive")
	return tb.String()
}
