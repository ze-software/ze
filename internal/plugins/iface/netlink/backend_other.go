// Design: docs/features/interfaces.md -- Non-Linux interface backend stub
// Overview: ifacenetlink.go -- package hub

//go:build !linux

package ifacenetlink

import (
	"context"
	"fmt"
	"net/netip"
	"runtime"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/pkg/ze"
)

// stubBackend implements iface.Backend on non-Linux platforms. Listing the
// interfaces works through the standard library (show_other.go); every other
// operation returns a "not supported" error.
type stubBackend struct{}

func newNetlinkBackend() (iface.Backend, error) {
	return &stubBackend{}, nil
}

func unsupported() error {
	return fmt.Errorf("interface management not supported on %s", runtime.GOOS)
}

func (s *stubBackend) CreateDummy(_ string) error        { return unsupported() }
func (s *stubBackend) CreateVeth(_, _ string) error      { return unsupported() }
func (s *stubBackend) CreateBridge(_ string) error       { return unsupported() }
func (s *stubBackend) CreateVLAN(_ iface.VLANSpec) error { return unsupported() }
func (s *stubBackend) UpdateVLANQoSMap(_ string, _, _ map[uint32]uint32) error {
	return unsupported()
}
func (s *stubBackend) CreateTunnel(_ iface.TunnelSpec) error { return unsupported() }
func (s *stubBackend) GetTunnelInfo(_ string) (iface.TunnelInfo, error) {
	return iface.TunnelInfo{}, unsupported()
}
func (s *stubBackend) CreateWireguardDevice(_ string) error                 { return unsupported() }
func (s *stubBackend) CreateMacvlanDevice(_ iface.MacvlanSpec) error        { return unsupported() }
func (s *stubBackend) CreateOwnedBridge(_ iface.OwnedBridgeSpec) error      { return unsupported() }
func (s *stubBackend) CreateOwnedLink(_ iface.OwnedLinkSpec) error          { return unsupported() }
func (s *stubBackend) ConfigureWireguardDevice(_ iface.WireguardSpec) error { return unsupported() }
func (s *stubBackend) GetWireguardDevice(_ string) (iface.WireguardSpec, error) {
	return iface.WireguardSpec{}, unsupported()
}
func (s *stubBackend) CreateXFRM(_ iface.XFRMSpec) error { return unsupported() }
func (s *stubBackend) GetXFRMInfo(_ string) (iface.XFRMInfo, error) {
	return iface.XFRMInfo{}, unsupported()
}
func (s *stubBackend) DeleteInterface(_ string) error                           { return unsupported() }
func (s *stubBackend) AddAddress(_, _ string) error                             { return unsupported() }
func (s *stubBackend) RemoveAddress(_, _ string) error                          { return unsupported() }
func (s *stubBackend) ReplaceAddressWithLifetime(_, _ string, _, _ int) error   { return unsupported() }
func (s *stubBackend) AddAddressP2P(_, _, _ string) error                       { return unsupported() }
func (s *stubBackend) RemoveAddressP2P(_, _, _ string) error                    { return unsupported() }
func (s *stubBackend) AddRoute(_, _, _ string, _ int, _ rtproto.Proto) error    { return unsupported() }
func (s *stubBackend) RemoveRoute(_, _, _ string, _ int, _ rtproto.Proto) error { return unsupported() }
func (s *stubBackend) ListRoutes(_, _ string) ([]iface.RouteInfo, error)        { return nil, unsupported() }
func (s *stubBackend) SetAdminUp(_ string) error                                { return unsupported() }
func (s *stubBackend) SetAdminDown(_ string) error                              { return unsupported() }
func (s *stubBackend) SetMTU(_ string, _ int) error                             { return unsupported() }
func (s *stubBackend) SetMACAddress(_, _ string) error                          { return unsupported() }
func (s *stubBackend) GetMACAddress(_ string) (string, error)                   { return "", unsupported() }
func (s *stubBackend) GetStats(_ string) (*iface.InterfaceStats, error)         { return nil, unsupported() }
func (s *stubBackend) LinkSpeedDuplex(_ string) (int, string)                   { return 0, "" }
func (s *stubBackend) ListNeighbors(_ int) ([]iface.NeighborInfo, error)        { return nil, unsupported() }
func (s *stubBackend) RouteLookup(_ netip.Addr) (map[string]any, error)         { return nil, unsupported() }
func (s *stubBackend) AddressIsLocal(_ netip.Addr) (bool, error)                { return false, unsupported() }
func (s *stubBackend) ListKernelRoutes(_ string, _ int) ([]iface.KernelRoute, error) {
	return nil, unsupported()
}
func (s *stubBackend) ResetCounters(_ string) error        { return unsupported() }
func (s *stubBackend) BridgeAddPort(_, _ string) error     { return unsupported() }
func (s *stubBackend) BridgeDelPort(_ string) error        { return unsupported() }
func (s *stubBackend) BridgeSetSTP(_ string, _ bool) error { return unsupported() }
func (s *stubBackend) CreateBond(_ iface.BondSpec) error   { return unsupported() }
func (s *stubBackend) UpdateBond(_ iface.BondSpec) error   { return unsupported() }
func (s *stubBackend) BondAddMember(_, _ string, _ iface.BondSpec) error {
	return unsupported()
}
func (s *stubBackend) BondDelMember(_ string) error              { return unsupported() }
func (s *stubBackend) SetupMirror(_, _ string, _, _ bool) error  { return unsupported() }
func (s *stubBackend) RemoveMirror(_ string) error               { return unsupported() }
func (s *stubBackend) ListMirrors() ([]iface.MirrorState, error) { return nil, unsupported() }
func (s *stubBackend) SetupLCPPair(_, _ string) error            { return unsupported() }

// ReplaceIPv6RPF has nothing to do for an empty set and refuses a real one,
// because this platform has no dataplane to enforce it.
func (s *stubBackend) ReplaceIPv6RPF(checks []iface.RPFCheck) error {
	if len(checks) == 0 {
		return nil
	}
	return unsupported()
}

// ReplaceIPv4RPF has nothing to do for an empty set and refuses a real one,
// for the same reason as ReplaceIPv6RPF.
func (s *stubBackend) ReplaceIPv4RPF(checks []iface.RPFCheck) error {
	if len(checks) == 0 {
		return nil
	}
	return unsupported()
}

// ReplaceMPLSInput has nothing to do for an empty set and refuses a real one,
// for the same reason as ReplaceIPv6RPF.
func (s *stubBackend) ReplaceMPLSInput(interfaces []string) error {
	if len(interfaces) == 0 {
		return nil
	}
	return unsupported()
}

func (s *stubBackend) RemoveLCPPair(_ string) error     { return unsupported() }
func (s *stubBackend) StartMonitor(_ ze.EventBus) error { return unsupported() }
func (s *stubBackend) StopMonitor()                     {}
func (s *stubBackend) Close() error                     { return nil }

// WatchNeighbors refuses: this platform has no neighbor table to watch.
func (s *stubBackend) WatchNeighbors(_ context.Context) (<-chan struct{}, error) {
	return nil, unsupported()
}
