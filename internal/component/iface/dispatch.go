// Design: docs/features/interfaces.md -- Backend dispatch functions
// Overview: iface.go -- shared types and topic constants
// Related: backend.go -- Backend interface and registry

package iface

import (
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// ErrNoBackendLoaded is the answer of every by-name read when no interface
// backend is active. A caller that serves configured state in place of live
// state MUST do so only for this error, never for a failed read.
//
// It is the one declaration of this problem, its cause and its fix: a check
// that reports the same problem (a `ze doctor` check) reads Why and Fix from
// it rather than writing its own text.
var ErrNoBackendLoaded = opererr.New(
	"iface: no backend loaded",
	"Ze loads an interface backend only when the config has an interface section, so it cannot read or change an interface",
	"set interface backend kernel",
)

// ErrNoRouteInInstance is the cause of a RouteLookup error when the lookup worked and
// no route in the table of a named network instance covers the destination. A caller
// that sends packets in the instance MUST NOT send for this error: a packet bound to the
// device of the instance can still leave by a route of the main table.
var ErrNoRouteInInstance = errors.New("no route in the table covers this address")

// backendOrErr returns the active backend or an error if none is loaded.
func backendOrErr() (Backend, error) {
	b := GetBackend()
	if b == nil {
		return nil, ErrNoBackendLoaded
	}
	return b, nil
}

// ResolveDevice translates a logical interface name to its kernel device name
// via the shared resolver, so the by-name dispatch ops below honor the os-name /
// mac-match selectors instead of assuming name == kernel device. The name ""
// (ResetCounters uses it to mean "every interface") never resolves and passes
// through untouched.
//
// It is exported because the by-name dispatch ops are not the only consumers
// that need a kernel device: a plugin registry taking one (iface.MacvlanSpec's
// Parent, a per-interface sysctl path) needs the same answer, and deriving it a
// second way is how the two disagree. Take this answer rather than composing
// Resolve with a selector check.
//
// A caller from OUTSIDE this package MUST NOT pass "". That name is ResetCounters'
// own convention for "every interface" and it is answered ("", nil) above; to a
// plugin registry "" is not a device, and MacvlanSpec.validate rejects it. Pass a
// configured interface name.
//
// An error means "could not answer this pass", NOT "the device is gone": every
// Resolve failure is refused once the name carries a selector, a missing backend
// and a failed ListInterfaces included. A consumer MUST NOT tear down live state
// on it. Create and move on a successful answer; keep what is running on an error,
// and let a liveness probe decide whether it still works.
//
// A failed resolution is answered two ways, and which one it gets is the whole
// point of this function. A name with NO selector configured IS its own kernel
// device, so the name passes through and the backend produces exactly the error
// it would have produced without translation. A name WITH a selector was bound
// to other hardware, so a failure is refused: falling back to the logical name
// there is how an address, an MTU or an admin-down reaches whatever else happens
// to carry that name, which is the same wrong-port landing the config-apply path
// refuses through bindDevices.
//
// GetInterface / GetLink / ListInterfaces are deliberately NOT routed through
// here: the resolver is built on them (resolve.go osDeviceFor), so translating them would
// recurse. The Create* ops are also raw -- a created device's name IS its
// kernel name.
func ResolveDevice(name string) (string, error) {
	if name == "" {
		return "", nil
	}
	b, err := Resolve(name)
	if err == nil && b.OsName != "" {
		return b.OsName, nil
	}
	if globalResolver.hasSelector(name) {
		if err == nil {
			err = errIfaceSelectorUnresolved
		}
		return "", fmt.Errorf("iface: interface %q is bound to hardware by a selector that resolves to no device: %w", name, err)
	}
	return name, nil
}

// errIfaceSelectorUnresolved names the one case Resolve reports as success and
// ResolveDevice still refuses: a binding whose device carries no name.
var errIfaceSelectorUnresolved = errors.New("resolved device has no name")

// Package-level functions that delegate to the active backend. By-name
// mutation/query ops translate the logical name to its kernel device via
// ResolveDevice first, and CreateVLAN resolves its parent. CreateDummy /
// CreateVeth / CreateBridge (which name a new device), GetInterface, GetLink
// and ListInterfaces stay raw (see ResolveDevice).

func CreateDummy(name string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	return b.CreateDummy(name)
}
func CreateVeth(name, peer string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	return b.CreateVeth(name, peer)
}
func CreateBridge(name string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	return b.CreateBridge(name)
}
func CreateVLAN(parent string, vid int) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osParent, err := ResolveDevice(parent)
	if err != nil {
		return err
	}
	return b.CreateVLAN(VLANSpec{Parent: osParent, VLANID: vid})
}
func DeleteInterface(name string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osName, err := ResolveDevice(name)
	if err != nil {
		return err
	}
	return b.DeleteInterface(osName)
}
func AddAddress(iface, cidr string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osName, err := ResolveDevice(iface)
	if err != nil {
		return err
	}
	return b.AddAddress(osName, cidr)
}
func RemoveAddress(iface, cidr string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osName, err := ResolveDevice(iface)
	if err != nil {
		return err
	}
	return b.RemoveAddress(osName, cidr)
}

func AddRoute(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osName, err := ResolveDevice(ifaceName)
	if err != nil {
		return err
	}
	route := deviceRoute{device: osName, destination: destCIDR, gateway: gateway, metric: metric, proto: proto}
	return route.addMain(b)
}

func RemoveRoute(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osName, err := ResolveDevice(ifaceName)
	if err != nil {
		return err
	}
	return b.RemoveRoute(osName, destCIDR, gateway, metric, proto)
}

func ListRoutes(ifaceName, destCIDR string) ([]RouteInfo, error) {
	b, err := backendOrErr()
	if err != nil {
		return nil, err
	}
	osName, err := ResolveDevice(ifaceName)
	if err != nil {
		return nil, err
	}
	return b.ListRoutes(osName, destCIDR)
}

// ListNeighbors returns the kernel neighbor table via the active backend.
// family is one of NeighborFamilyAny / NeighborFamilyIPv4 / NeighborFamilyIPv6.
func ListNeighbors(family int) ([]NeighborInfo, error) {
	b, err := backendOrErr()
	if err != nil {
		return nil, err
	}
	return b.ListNeighbors(family)
}

// RouteLookup performs a longest-prefix-match lookup for the given
// destination IP in a network instance via the active backend. The zero Ref is
// the default instance.
func RouteLookup(instance networkinstance.Ref, dest netip.Addr) (map[string]any, error) {
	b, err := backendOrErr()
	if err != nil {
		return nil, err
	}
	return b.RouteLookup(instance, dest)
}

// AddressIsLocal reports whether dest is an address this box terminates (owned by
// one of its interfaces) rather than one it forwards, via the active backend. Used
// to classify a DDoS victim as local (control-plane, INPUT hook) vs remote (transit,
// FORWARD hook). Callers treat an error as "not local" (remote is the fail-safe).
// The answer is that of one network instance; the zero Ref is the default one.
func AddressIsLocal(instance networkinstance.Ref, dest netip.Addr) (bool, error) {
	b, err := backendOrErr()
	if err != nil {
		return false, err
	}
	return b.AddressIsLocal(instance, dest)
}

// ListKernelRoutes returns up to `limit` entries from the kernel's
// routing table via the active backend. filterPrefix (non-empty)
// narrows the dump to a single CIDR. limit == 0 means unbounded. The answer
// holds the routes of one network instance; the zero Ref is the default one.
func ListKernelRoutes(instance networkinstance.Ref, filterPrefix string, limit int) ([]KernelRoute, error) {
	b, err := backendOrErr()
	if err != nil {
		return nil, err
	}
	return b.ListKernelRoutes(instance, filterPrefix, limit)
}

// ResetCounters zeros RX/TX counters for the named interface (or every
// managed interface when name == "") via the active backend. Backends
// that cannot physically clear counters in the kernel (Linux rtnetlink)
// trigger a baseline-delta fallback: the current values become a
// per-interface baseline and GetStats/ListInterfaces/GetInterface
// subtract that baseline before returning. Wrap detection (raw < baseline)
// automatically rebases the baseline to zero so a subsequent kernel-level
// reset does not poison the delta view. See counters.go.
func ResetCounters(name string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osName, err := ResolveDevice(name)
	if err != nil {
		return err
	}
	return resetCountersViaBackend(b, osName)
}

func ReplaceAddressWithLifetime(ifaceName, cidr string, validLft, preferredLft int) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osName, err := ResolveDevice(ifaceName)
	if err != nil {
		return err
	}
	return b.ReplaceAddressWithLifetime(osName, cidr, validLft, preferredLft)
}

func SetAdminUp(iface string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osName, err := ResolveDevice(iface)
	if err != nil {
		return err
	}
	return b.SetAdminUp(osName)
}
func SetAdminDown(iface string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osName, err := ResolveDevice(iface)
	if err != nil {
		return err
	}
	return b.SetAdminDown(osName)
}
func SetMTU(iface string, mtu int) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osName, err := ResolveDevice(iface)
	if err != nil {
		return err
	}
	return b.SetMTU(osName, mtu)
}
func SetMACAddress(iface, mac string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osName, err := ResolveDevice(iface)
	if err != nil {
		return err
	}
	return b.SetMACAddress(osName, mac)
}

func GetMACAddress(iface string) (string, error) {
	b, err := backendOrErr()
	if err != nil {
		return "", err
	}
	osName, err := ResolveDevice(iface)
	if err != nil {
		return "", err
	}
	return b.GetMACAddress(osName)
}

func GetStats(iface string) (*InterfaceStats, error) {
	b, err := backendOrErr()
	if err != nil {
		return nil, err
	}
	// Resolve once and key the baseline on the kernel device name, so a clear
	// (ResetCounters) and a subsequent read agree on the key regardless of the
	// selector (both resolve the logical name to the same os device).
	osName, err := ResolveDevice(iface)
	if err != nil {
		return nil, err
	}
	s, err := b.GetStats(osName)
	if err != nil {
		return nil, err
	}
	baselines.applyBaseline(osName, s)
	return s, nil
}

// LinkSpeedDuplex returns the link speed (Mbit/s) and duplex for the named
// interface, or (0, "") when unknown or no backend is loaded. Best-effort
// enrichment for the flow-export sFlow if_counters; never errors so a missing
// backend simply leaves ifSpeed/ifDirection unset.
func LinkSpeedDuplex(name string) (int, string) {
	b := GetBackend()
	if b == nil {
		return 0, ""
	}
	osName, err := ResolveDevice(name)
	if err != nil {
		return 0, ""
	}
	return b.LinkSpeedDuplex(osName)
}

func ListInterfaces() ([]InterfaceInfo, error) {
	b, err := backendOrErr()
	if err != nil {
		return nil, err
	}
	ifs, err := b.ListInterfaces()
	if err != nil {
		return nil, err
	}
	for i := range ifs {
		baselines.applyBaseline(ifs[i].Name, ifs[i].Stats)
	}
	return ifs, nil
}

func GetInterface(name string) (*InterfaceInfo, error) {
	b, err := backendOrErr()
	if err != nil {
		return nil, err
	}
	info, err := b.GetInterface(name)
	if err != nil {
		return nil, err
	}
	if info != nil {
		baselines.applyBaseline(info.Name, info.Stats)
	}
	return info, nil
}

// GetLink returns the link facts of one device, its addresses unread (see
// Backend.GetLink). A caller asking whether a device exists uses it, so a
// failed address dump cannot make a present device read as absent. Its Stats
// are the backend's raw counters, with no baseline applied.
func GetLink(name string) (*InterfaceInfo, error) {
	b, err := backendOrErr()
	if err != nil {
		return nil, err
	}
	return b.GetLink(name)
}

func BridgeAddPort(bridge, port string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osBridge, err := ResolveDevice(bridge)
	if err != nil {
		return err
	}
	osPort, err := ResolveDevice(port)
	if err != nil {
		return err
	}
	return b.BridgeAddPort(osBridge, osPort)
}
func BridgeDelPort(port string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osPort, err := ResolveDevice(port)
	if err != nil {
		return err
	}
	return b.BridgeDelPort(osPort)
}
func BridgeSetSTP(bridge string, on bool) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osBridge, err := ResolveDevice(bridge)
	if err != nil {
		return err
	}
	return b.BridgeSetSTP(osBridge, on)
}

func SetupMirror(src, dst string, ingress, egress bool) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osSrc, err := ResolveDevice(src)
	if err != nil {
		return err
	}
	osDst, err := ResolveDevice(dst)
	if err != nil {
		return err
	}
	return b.SetupMirror(osSrc, osDst, ingress, egress)
}

func RemoveMirror(src string) error {
	b, err := backendOrErr()
	if err != nil {
		return err
	}
	osSrc, err := ResolveDevice(src)
	if err != nil {
		return err
	}
	return b.RemoveMirror(osSrc)
}

func GetXFRMInfo(name string) (XFRMInfo, error) {
	b, err := backendOrErr()
	if err != nil {
		return XFRMInfo{}, err
	}
	osName, err := ResolveDevice(name)
	if err != nil {
		return XFRMInfo{}, err
	}
	return b.GetXFRMInfo(osName)
}

// GetTunnelInfo reads the live encapsulation parameters for the named non-IPsec
// tunnel interface via the active backend.
func GetTunnelInfo(name string) (TunnelInfo, error) {
	b, err := backendOrErr()
	if err != nil {
		return TunnelInfo{}, err
	}
	osName, err := ResolveDevice(name)
	if err != nil {
		return TunnelInfo{}, err
	}
	return b.GetTunnelInfo(osName)
}

// GetWireguardDevice reads the live configuration for the named WireGuard
// interface via the active backend. Callers MUST NOT log or emit PrivateKey or
// PresharedKey values.
func GetWireguardDevice(name string) (WireguardSpec, error) {
	b, err := backendOrErr()
	if err != nil {
		return WireguardSpec{}, err
	}
	osName, err := ResolveDevice(name)
	if err != nil {
		return WireguardSpec{}, err
	}
	return b.GetWireguardDevice(osName)
}

// ListRates returns the current rate data for all interfaces.
// Returns nil if the rate tracker is not running.
func ListRates() map[string]InterfaceRate {
	t := globalTracker.Load()
	if t == nil {
		return nil
	}
	return t.snapshot()
}

// GetRate returns the current rate data for a single interface.
// Returns false if the rate tracker is not running or the name is unknown.
func GetRate(name string) (InterfaceRate, bool) {
	t := globalTracker.Load()
	if t == nil {
		return InterfaceRate{}, false
	}
	return t.get(name)
}
