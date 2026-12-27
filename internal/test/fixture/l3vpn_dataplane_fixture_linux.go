//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- Linux kernel L3VPN dataplane fixture
// Related: register_l3vpn_dataplane.go -- fixture registrations
// Related: l3vpn_dataplane_fixture.go -- shared L3VPN route and MPLS entry helpers
// Related: l3vpn_dataplane_fixture_other.go -- non-Linux stub

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func l3vpnKernelDriver(ctx context.Context, args []string) error {
	if sdk.QueryModeRequested() {
		return busRunPlugin(ctx, l3vpnKernelEndpointName, l3vpnProducerReg(), nil, nil)
	}
	if len(args) != 1 {
		return errors.New("usage: plugin/ni-l3vpn-dataplane <ready-file>")
	}
	readyFile := args[0]
	return busRunPlugin(ctx, l3vpnKernelEndpointName, l3vpnProducerReg(), nil, func(ctx context.Context, p *sdk.Plugin) error {
		return runL3VPNKernelScenario(ctx, p, readyFile)
	})
}

func runL3VPNKernelScenario(ctx context.Context, p *sdk.Plugin, readyFile string) error {
	dummyIdx, vrfIdx, vrfName, err := awaitL3VPNKernelLinks(ctx)
	if err != nil {
		return err
	}
	if err := awaitKernelConnectedPrefix(ctx, netip.MustParsePrefix(l3vpnTransportSubnetPrefix)); err != nil {
		return err
	}
	if err := l3vpnInstallRoutes(ctx, p, l3vpnKernelVRFTable, l3vpnKernelDummyLink, false); err != nil {
		return err
	}
	if err := awaitKernelVRFStackedPush(ctx, dummyIdx); err != nil {
		return err
	}
	var pushMsg textbuf.Buffer
	pushMsg.Str("OK: kernel table ").Uint32(l3vpnKernelVRFTable).Str(" installed ").Str(l3vpnVRFFECPrefix).
		Str(" with stacked MPLS labels [").Uint32(l3vpnTransportLabel).Str(", ").Uint32(l3vpnVPNLabel).Str("]\n")
	if err := pushMsg.StdErr(); err != nil {
		return err
	}

	if err := l3vpnEmitVRFPop(ctx, p, l3vpnKernelVRFTable, l3vpnPopLabel, l3vpnVRFFECPrefix); err != nil {
		return err
	}
	if err := awaitKernelVRFMPLSOrder(ctx, vrfIdx); err != nil {
		return err
	}
	var popMsg textbuf.Buffer
	popMsg.Str("OK: kernel AF_MPLS pop ").Uint32(l3vpnPopLabel).Str(" installed onto VRF master device ").
		Str(vrfName).Str(" (table ").Uint32(l3vpnKernelVRFTable).Str(")\n")
	if err := popMsg.StdErr(); err != nil {
		return err
	}

	return busWriteAtomicFile(readyFile, "ready\n")
}

func netlinkPrefix(n *net.IPNet) (netip.Prefix, bool) {
	if n == nil {
		return netip.Prefix{}, false
	}
	addr, ok := netip.AddrFromSlice(n.IP)
	if !ok {
		return netip.Prefix{}, false
	}
	ones, _ := n.Mask.Size()
	return netip.PrefixFrom(addr.Unmap(), ones), true
}

func netlinkAddr(ip net.IP) (netip.Addr, bool) {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func awaitL3VPNKernelLinks(ctx context.Context) (dummyIdx, vrfIdx int, vrfName string, err error) {
	var lastErr error
	found := Poll(ctx, WaitAttempts(40, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		links, lerr := netlink.LinkList()
		if lerr != nil {
			lastErr = lerr
			return false
		}
		var gotDummy, gotVRF int
		var gotVRFName string
		for _, link := range links {
			attrs := link.Attrs()
			if attrs.Name == l3vpnKernelDummyLink && attrs.Flags&net.FlagUp != 0 {
				gotDummy = attrs.Index
			}
			if vrf, isVRF := link.(*netlink.Vrf); isVRF && vrf.Table == l3vpnKernelVRFTable && attrs.Flags&net.FlagUp != 0 {
				gotVRF = attrs.Index
				gotVRFName = attrs.Name
			}
		}
		if gotDummy == 0 {
			lastErr = fmt.Errorf("dummy link %s not yet up", l3vpnKernelDummyLink)
			return false
		}
		if gotVRF == 0 {
			lastErr = fmt.Errorf("VRF device for table %d not yet up", l3vpnKernelVRFTable)
			return false
		}
		dummyIdx, vrfIdx, vrfName = gotDummy, gotVRF, gotVRFName
		lastErr = nil
		return true
	})
	if !found {
		return 0, 0, "", fmt.Errorf("kernel links not ready: %w", lastErr)
	}
	return dummyIdx, vrfIdx, vrfName, nil
}

func awaitKernelConnectedPrefix(ctx context.Context, wantPrefix netip.Prefix) error {
	var lastErr error
	found := Poll(ctx, WaitAttempts(40, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		routes, rerr := netlink.RouteListFiltered(netlink.FAMILY_V4, &netlink.Route{
			Table: int(networkinstance.DefaultTableID),
		}, netlink.RT_FILTER_TABLE)
		if rerr != nil {
			lastErr = rerr
			return false
		}
		for i := range routes {
			if pfx, ok := netlinkPrefix(routes[i].Dst); ok && pfx == wantPrefix {
				lastErr = nil
				return true
			}
		}
		lastErr = fmt.Errorf("connected prefix %s not yet in kernel table %d", wantPrefix, networkinstance.DefaultTableID)
		return false
	})
	if !found {
		return lastErr
	}
	return nil
}

func awaitKernelVRFStackedPush(ctx context.Context, wantLinkIdx int) error {
	wantPrefix := netip.MustParsePrefix(l3vpnVRFFECPrefix)
	wantNextHop := netip.MustParseAddr(l3vpnTransportNextHop)
	wantLabels := []int{int(l3vpnTransportLabel), int(l3vpnVPNLabel)}
	var lastErr error
	found := Poll(ctx, WaitAttempts(40, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		routes, err := netlink.RouteListFiltered(netlink.FAMILY_V4, &netlink.Route{
			Table:    int(l3vpnKernelVRFTable),
			Protocol: rtproto.FIBKernel,
		}, netlink.RT_FILTER_TABLE|netlink.RT_FILTER_PROTOCOL)
		if err != nil {
			lastErr = err
			return false
		}
		for i := range routes {
			r := &routes[i]
			pfx, ok := netlinkPrefix(r.Dst)
			if !ok {
				continue
			}
			if pfx != wantPrefix {
				continue
			}
			enc, ok := r.Encap.(*netlink.MPLSEncap)
			if !ok {
				lastErr = fmt.Errorf("route %s in table %d has no MPLS encap", l3vpnVRFFECPrefix, l3vpnKernelVRFTable)
				return false
			}
			if enc == nil {
				lastErr = fmt.Errorf("route %s in table %d has nil MPLS encap", l3vpnVRFFECPrefix, l3vpnKernelVRFTable)
				return false
			}
			if !slices.Equal(enc.Labels, wantLabels) {
				lastErr = fmt.Errorf("route %s in table %d has MPLS labels %v, want %v", l3vpnVRFFECPrefix, l3vpnKernelVRFTable, enc.Labels, wantLabels)
				return false
			}
			gw, ok := netlinkAddr(r.Gw)
			if !ok {
				lastErr = fmt.Errorf("route %s in table %d has unreadable gateway %v", l3vpnVRFFECPrefix, l3vpnKernelVRFTable, r.Gw)
				return false
			}
			if gw != wantNextHop {
				lastErr = fmt.Errorf("route %s in table %d has gateway %v, want %s", l3vpnVRFFECPrefix, l3vpnKernelVRFTable, r.Gw, l3vpnTransportNextHop)
				return false
			}
			if r.LinkIndex != wantLinkIdx {
				lastErr = fmt.Errorf("route %s in table %d has link index %d, want %d", l3vpnVRFFECPrefix, l3vpnKernelVRFTable, r.LinkIndex, wantLinkIdx)
				return false
			}
			lastErr = nil
			return true
		}
		lastErr = fmt.Errorf("route %s with proto %d not yet in kernel table %d", l3vpnVRFFECPrefix, rtproto.FIBKernel, l3vpnKernelVRFTable)
		return false
	})
	if !found {
		return fmt.Errorf("kernel VRF stacked push check failed: %w", lastErr)
	}
	return nil
}

func awaitKernelVRFMPLSOrder(ctx context.Context, wantVRFIdx int) error {
	var lastErr error
	found := Poll(ctx, WaitAttempts(40, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		routes, err := netlink.RouteList(nil, unix.AF_MPLS)
		if err != nil {
			lastErr = err
			return false
		}
		for i := range routes {
			r := &routes[i]
			if r.MPLSDst == nil {
				continue
			}
			if *r.MPLSDst != int(l3vpnPopLabel) {
				continue
			}
			if r.Protocol != rtproto.FIBKernel {
				lastErr = fmt.Errorf("AF_MPLS label %d has protocol %d, want %d", l3vpnPopLabel, r.Protocol, rtproto.FIBKernel)
				return false
			}
			if r.NewDst != nil {
				lastErr = fmt.Errorf("AF_MPLS label %d has NewDst %v, want nil (pop)", l3vpnPopLabel, r.NewDst)
				return false
			}
			if r.Gw != nil {
				lastErr = fmt.Errorf("AF_MPLS label %d unexpectedly carries gw=%v", l3vpnPopLabel, r.Gw)
				return false
			}
			if r.Via != nil {
				lastErr = fmt.Errorf("AF_MPLS label %d unexpectedly carries via=%v", l3vpnPopLabel, r.Via)
				return false
			}
			if r.LinkIndex != wantVRFIdx {
				lastErr = fmt.Errorf("AF_MPLS label %d has LinkIndex %d, want VRF device %d", l3vpnPopLabel, r.LinkIndex, wantVRFIdx)
				return false
			}
			lastErr = nil
			return true
		}
		lastErr = fmt.Errorf("AF_MPLS pop label %d not yet in kernel", l3vpnPopLabel)
		return false
	})
	if !found {
		return fmt.Errorf("kernel VRF AF_MPLS pop check failed: %w", lastErr)
	}
	return nil
}
