//go:build linux

// Design: docs/architecture/plugin/rib-storage-design.md -- Linux kernel L3VPN PE netlink and CLI verification
// Design: docs/architecture/mpls/mpls-kernel.md -- Linux *netlink.Vrf AF_MPLS OpPop and stacked [transport, vpn] routes
// Related: register_l3vpn_pe.go -- fixture registration
// Related: l3vpn_pe_fixture.go -- shared BGP peer and CLI JSON helpers
// Related: l3vpn_pe_fixture_other.go -- non-Linux stub

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type l3vpnKernelRouteExpect struct {
	tableID    uint32
	family     int
	prefix     string
	wantLabels []int
}

type l3vpnKernelTableForbidden struct {
	tableID  uint32
	family   int
	prefixes []string
}

type l3vpnKernelVRFExpect struct {
	name        string
	tableID     uint32
	rd          string
	wantImports []string
	wantExports []string
	popCount    int
	routes      []l3vpnKernelRouteExpect
	forbidden   []l3vpnKernelTableForbidden
}

// l3vpnVerifyKernelPopForLabel inspects Linux AF_MPLS routes when Ze sends a
// VPN UPDATE. It proves OpPop sits on a *netlink.Vrf device first.
func l3vpnVerifyKernelPopForLabel(label uint32) (vrfName string, tableID uint32, ok bool, err error) {
	links, err := netlink.LinkList()
	if err != nil {
		return "", 0, false, err
	}
	vrfByIdx := make(map[int]struct {
		name  string
		table uint32
	})
	for _, link := range links {
		vrf, isVRF := link.(*netlink.Vrf)
		if !isVRF {
			continue
		}
		vrfByIdx[link.Attrs().Index] = struct {
			name  string
			table uint32
		}{name: link.Attrs().Name, table: vrf.Table}
	}

	routes, err := netlink.RouteList(nil, unix.AF_MPLS)
	if err != nil {
		return "", 0, false, err
	}
	for i := range routes {
		r := &routes[i]
		if r.MPLSDst == nil {
			continue
		}
		if *r.MPLSDst != int(label) {
			continue
		}
		if r.Protocol != rtproto.FIBKernel {
			return "", 0, false, fmt.Errorf("AF_MPLS label %d has proto=%d", label, r.Protocol)
		}
		if r.NewDst != nil {
			return "", 0, false, fmt.Errorf("AF_MPLS label %d has newDst=%v", label, r.NewDst)
		}
		info, isVRF := vrfByIdx[r.LinkIndex]
		if !isVRF {
			return "", 0, false, fmt.Errorf("AF_MPLS label %d points to non-VRF LinkIndex %d", label, r.LinkIndex)
		}
		return info.name, info.table, true, nil
	}
	return "", 0, false, fmt.Errorf("AF_MPLS label %d not present in kernel", label)
}

const (
	l3vpnPEKernelModeInitial  = "initial"
	l3vpnPEKernelModeReloaded = "reloaded"
	l3vpnPEKernelModeForked   = "forked"
	// l3vpnPEKernelModePeerDown is the check after the backbone session ended.
	l3vpnPEKernelModePeerDown = "peer-down"

	l3vpnPEKernelTableCustA  = uint32(1001)
	l3vpnPEKernelTableCustB  = uint32(1002)
	l3vpnPEKernelTableStatic = uint32(1003)
)

func l3vpnReadPeerState(stateFile string) (l3vpnPEPeerState, error) {
	data, err := os.ReadFile(stateFile) //nolint:gosec // fixture workdir file
	if err != nil {
		return l3vpnPEPeerState{}, err
	}
	var st l3vpnPEPeerState
	if err := json.Unmarshal(data, &st); err != nil {
		return l3vpnPEPeerState{}, err
	}
	return st, nil
}

func l3vpnAwaitPeerOriginatedStatic(ctx context.Context, stateFile string, wantStaticLabels []uint32) error {
	var lastErr error
	ok := Poll(ctx, WaitAttempts(60, 100*time.Millisecond, 150), 100*time.Millisecond, func() bool {
		st, err := l3vpnReadPeerState(stateFile)
		if err != nil {
			lastErr = err
			return false
		}
		for i := range st.ReceivedVPN {
			u := &st.ReceivedVPN[i]
			if u.Family != l3vpnPEFamVPNv4 {
				continue
			}
			if u.RD != l3vpnCanonicalRD(l3vpnPERDStatic) {
				continue
			}
			if u.Prefix != l3vpnPEStaticOwnPfx {
				continue
			}
			if !slices.Contains(u.RouteTargets, l3vpnPERTStatic) {
				lastErr = fmt.Errorf("originated VPNv4 %s missing RT %s (got %v)", l3vpnPEStaticOwnPfx, l3vpnPERTStatic, u.RouteTargets)
				return false
			}
			if len(u.Labels) != 1 {
				lastErr = fmt.Errorf("originated VPNv4 %s label count = %d, want 1", l3vpnPEStaticOwnPfx, len(u.Labels))
				return false
			}
			if !slices.Contains(wantStaticLabels, u.Labels[0]) {
				lastErr = fmt.Errorf("originated VPNv4 %s label %d not in kernel cust-static OpPop labels %v", l3vpnPEStaticOwnPfx, u.Labels[0], wantStaticLabels)
				return false
			}
			if !u.KernelPopSeen {
				lastErr = fmt.Errorf("originated VPNv4 %s advertised before kernel AF_MPLS OpPop existed (%s)", l3vpnPEStaticOwnPfx, u.KernelPopErr)
				return false
			}
			if u.KernelPopTbl != l3vpnPEKernelTableStatic {
				lastErr = fmt.Errorf("originated VPNv4 %s label %d mapped to kernel table %d, want %d", l3vpnPEStaticOwnPfx, u.Labels[0], u.KernelPopTbl, l3vpnPEKernelTableStatic)
				return false
			}
			lastErr = nil
			return true
		}
		lastErr = fmt.Errorf("backbone peer has not yet received originated VPNv4 %s (received=%d)", l3vpnPEStaticOwnPfx, len(st.ReceivedVPN))
		return false
	})
	if !ok {
		return lastErr
	}
	return nil
}

// l3vpnPECheckDriver implements
// `le test fixture plugin/ni-l3vpn-pe-check <initial|reloaded|forked|peer-down> <peer-state-file>`.
func l3vpnPECheckDriver(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/ni-l3vpn-pe-check <initial|reloaded|forked|peer-down> <peer-state-file>")
	}
	mode := args[0]
	stateFile := args[1]

	switch mode {
	case l3vpnPEKernelModeInitial:
		return runL3VPNKernelInitialCheck(ctx, stateFile, l3vpnPEKernelModeInitial)
	case l3vpnPEKernelModeReloaded:
		return runL3VPNKernelReloadedCheck(ctx)
	case l3vpnPEKernelModeForked:
		return runL3VPNKernelInitialCheck(ctx, stateFile, l3vpnPEKernelModeForked)
	case l3vpnPEKernelModePeerDown:
		return runL3VPNKernelPeerDownCheck(ctx)
	default:
		return fmt.Errorf("unknown mode %q (want initial, reloaded, forked, or peer-down)", mode)
	}
}

func runL3VPNKernelInitialCheck(ctx context.Context, stateFile, label string) error {
	specs := []l3vpnKernelVRFExpect{
		{
			name:        l3vpnPEVRFNameCustA,
			tableID:     l3vpnPEKernelTableCustA,
			rd:          l3vpnPERDCustA,
			wantImports: []string{l3vpnPERTCustA},
			wantExports: []string{l3vpnPERTCustA},
			popCount:    2,
			routes: []l3vpnKernelRouteExpect{
				{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V4, prefix: l3vpnPECustAV4Pfx, wantLabels: []int{int(l3vpnPECoreTransportV4Lbl), int(l3vpnPECustAV4Lbl)}},
				{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V6, prefix: l3vpnPECustAV6Pfx, wantLabels: []int{int(l3vpnPECoreTransportV6Lbl), int(l3vpnPECustAV6Lbl)}},
			},
			forbidden: []l3vpnKernelTableForbidden{
				{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V4, prefixes: []string{l3vpnPECustBV4Pfx, l3vpnPEStaticV4Pfx, l3vpnPEUnmatchV4Pfx}},
				{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V6, prefixes: []string{l3vpnPECustBV6Pfx, l3vpnPEStaticV6Pfx, l3vpnPEUnmatchV6Pfx}},
			},
		},
		{
			name:        l3vpnPEVRFNameCustB,
			tableID:     l3vpnPEKernelTableCustB,
			rd:          l3vpnPERDCustB,
			wantImports: []string{l3vpnPERTCustB},
			wantExports: []string{l3vpnPERTCustB},
			popCount:    2,
			routes: []l3vpnKernelRouteExpect{
				{tableID: l3vpnPEKernelTableCustB, family: netlink.FAMILY_V4, prefix: l3vpnPECustBV4Pfx, wantLabels: []int{int(l3vpnPECoreTransportV4Lbl), int(l3vpnPECustBV4Lbl)}},
				{tableID: l3vpnPEKernelTableCustB, family: netlink.FAMILY_V6, prefix: l3vpnPECustBV6Pfx, wantLabels: []int{int(l3vpnPECoreTransportV6Lbl), int(l3vpnPECustBV6Lbl)}},
			},
			forbidden: []l3vpnKernelTableForbidden{
				{tableID: l3vpnPEKernelTableCustB, family: netlink.FAMILY_V4, prefixes: []string{l3vpnPECustAV4Pfx, l3vpnPEStaticV4Pfx, l3vpnPEUnmatchV4Pfx}},
				{tableID: l3vpnPEKernelTableCustB, family: netlink.FAMILY_V6, prefixes: []string{l3vpnPECustAV6Pfx, l3vpnPEStaticV6Pfx, l3vpnPEUnmatchV6Pfx}},
			},
		},
		{
			name:        l3vpnPEVRFNameStatic,
			tableID:     l3vpnPEKernelTableStatic,
			rd:          l3vpnPERDStatic,
			wantImports: []string{l3vpnPERTStatic},
			wantExports: []string{l3vpnPERTStatic},
			popCount:    2,
			routes: []l3vpnKernelRouteExpect{
				{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V4, prefix: l3vpnPEStaticV4Pfx, wantLabels: []int{int(l3vpnPECoreTransportV4Lbl), int(l3vpnPEStaticV4Lbl)}},
				{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V6, prefix: l3vpnPEStaticV6Pfx, wantLabels: []int{int(l3vpnPECoreTransportV6Lbl), int(l3vpnPEStaticV6Lbl)}},
				{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V4, prefix: l3vpnPEStaticOwnPfx, wantLabels: nil},
			},
			forbidden: []l3vpnKernelTableForbidden{
				{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V4, prefixes: []string{l3vpnPECustAV4Pfx, l3vpnPECustBV4Pfx, l3vpnPEUnmatchV4Pfx}},
				{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V6, prefixes: []string{l3vpnPECustAV6Pfx, l3vpnPECustBV6Pfx, l3vpnPEUnmatchV6Pfx}},
			},
		},
	}

	popLabels, err := l3vpnVerifyKernelPEFull(ctx, specs, nil)
	if err != nil {
		return err
	}
	staticLabels := popLabels[l3vpnPEKernelTableStatic]
	if err := l3vpnAwaitPeerOriginatedStatic(ctx, stateFile, staticLabels); err != nil {
		return err
	}

	var tb textbuf.Buffer
	tb.Str("OK: ").Str(label).Str(" kernel L3VPN PE verified ").Int(int64(len(specs))).
		Str(" VRFs, 6 distinct OpPop labels, RT isolation, and static VPNv4 origination\n")
	return tb.StdOut()
}

func runL3VPNKernelReloadedCheck(ctx context.Context) error {
	specs := []l3vpnKernelVRFExpect{
		{
			name:        l3vpnPEVRFNameCustA,
			tableID:     l3vpnPEKernelTableCustA,
			rd:          l3vpnPERDCustA,
			wantImports: []string{l3vpnPERTCustA, l3vpnPERTStatic},
			wantExports: []string{l3vpnPERTCustA},
			popCount:    2,
			routes: []l3vpnKernelRouteExpect{
				{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V4, prefix: l3vpnPECustAV4Pfx, wantLabels: []int{int(l3vpnPECoreTransportV4Lbl), int(l3vpnPECustAV4Lbl)}},
				{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V6, prefix: l3vpnPECustAV6Pfx, wantLabels: []int{int(l3vpnPECoreTransportV6Lbl), int(l3vpnPECustAV6Lbl)}},
				{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V4, prefix: l3vpnPEStaticV4Pfx, wantLabels: []int{int(l3vpnPECoreTransportV4Lbl), int(l3vpnPEStaticV4Lbl)}},
				{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V6, prefix: l3vpnPEStaticV6Pfx, wantLabels: []int{int(l3vpnPECoreTransportV6Lbl), int(l3vpnPEStaticV6Lbl)}},
				// RFC 4364 Section 4.3.6 same-PE VRF-to-VRF delivery from cust-static (zero MPLS labels).
				{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V4, prefix: l3vpnPEStaticOwnPfx, wantLabels: nil},
			},
			forbidden: []l3vpnKernelTableForbidden{
				{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V4, prefixes: []string{l3vpnPECustBV4Pfx, l3vpnPEUnmatchV4Pfx}},
				{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V6, prefixes: []string{l3vpnPECustBV6Pfx, l3vpnPEUnmatchV6Pfx}},
			},
		},
		{
			name:        l3vpnPEVRFNameStatic,
			tableID:     l3vpnPEKernelTableStatic,
			rd:          l3vpnPERDStatic,
			wantImports: []string{l3vpnPERTStatic},
			wantExports: []string{l3vpnPERTStatic},
			popCount:    2,
			routes: []l3vpnKernelRouteExpect{
				{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V4, prefix: l3vpnPEStaticV4Pfx, wantLabels: []int{int(l3vpnPECoreTransportV4Lbl), int(l3vpnPEStaticV4Lbl)}},
				{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V6, prefix: l3vpnPEStaticV6Pfx, wantLabels: []int{int(l3vpnPECoreTransportV6Lbl), int(l3vpnPEStaticV6Lbl)}},
				{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V4, prefix: l3vpnPEStaticOwnPfx, wantLabels: nil},
			},
			forbidden: []l3vpnKernelTableForbidden{
				{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V4, prefixes: []string{l3vpnPECustAV4Pfx, l3vpnPECustBV4Pfx, l3vpnPEUnmatchV4Pfx}},
				{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V6, prefixes: []string{l3vpnPECustAV6Pfx, l3vpnPECustBV6Pfx, l3vpnPEUnmatchV6Pfx}},
			},
		},
	}

	removedTables := []l3vpnKernelTableForbidden{
		{tableID: l3vpnPEKernelTableCustB, family: netlink.FAMILY_V4, prefixes: []string{l3vpnPECustBV4Pfx}},
		{tableID: l3vpnPEKernelTableCustB, family: netlink.FAMILY_V6, prefixes: []string{l3vpnPECustBV6Pfx}},
	}
	if _, err := l3vpnVerifyKernelPEFull(ctx, specs, removedTables); err != nil {
		return err
	}

	var tb textbuf.Buffer
	tb.Str("OK: reloaded kernel L3VPN PE removed cust-b (table 1002), updated cust-a RT import + same-PE 4.3.6, and kept cust-static intact\n")
	return tb.StdOut()
}

// runL3VPNKernelPeerDownCheck proves that the VRFs lose what they imported once the
// session of the backbone peer ended, and that the static route of cust-static, which
// no peer sent, stays.
func runL3VPNKernelPeerDownCheck(ctx context.Context) error {
	gone := []l3vpnKernelTableForbidden{
		{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V4, prefixes: []string{l3vpnPECustAV4Pfx}},
		{tableID: l3vpnPEKernelTableCustA, family: netlink.FAMILY_V6, prefixes: []string{l3vpnPECustAV6Pfx}},
		{tableID: l3vpnPEKernelTableCustB, family: netlink.FAMILY_V4, prefixes: []string{l3vpnPECustBV4Pfx}},
		{tableID: l3vpnPEKernelTableCustB, family: netlink.FAMILY_V6, prefixes: []string{l3vpnPECustBV6Pfx}},
		{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V4, prefixes: []string{l3vpnPEStaticV4Pfx}},
		{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V6, prefixes: []string{l3vpnPEStaticV6Pfx}},
	}
	var lastErr error
	if !Poll(ctx, WaitAttempts(100, 100*time.Millisecond, 200), 100*time.Millisecond, func() bool {
		lastErr = nil
		for i := range gone {
			lastErr = errors.Join(lastErr, verifyKernelTableForbidden(gone[i]))
		}
		// refuse-by-default: guards runL3VPNKernelPeerDownCheck -- false polls again, and lastErr is returned when the wait ends
		return lastErr == nil
	}) {
		return fmt.Errorf("routes of the ended backbone session: %w", lastErr)
	}
	own := l3vpnKernelRouteExpect{tableID: l3vpnPEKernelTableStatic, family: netlink.FAMILY_V4, prefix: l3vpnPEStaticOwnPfx}
	if err := verifyKernelTableRoute(own); err != nil {
		return err
	}

	var tb textbuf.Buffer
	tb.Str("OK: the VRFs lost the routes of the ended backbone session and kept the static route\n")
	return tb.StdOut()
}

func l3vpnVerifyKernelPEFull(
	ctx context.Context,
	specs []l3vpnKernelVRFExpect,
	removedTables []l3vpnKernelTableForbidden,
) (map[uint32][]uint32, error) {
	popLabels := make(map[uint32][]uint32, len(specs))
	var lastErr error

	ok := Poll(ctx, WaitAttempts(60, 100*time.Millisecond, 150), 100*time.Millisecond, func() bool {
		clear(popLabels)
		if err := checkKernelRoutesAndPops(specs, removedTables, popLabels); err != nil {
			lastErr = err
			return false
		}
		if err := checkKernelCLIShows(ctx, specs, popLabels); err != nil {
			lastErr = err
			return false
		}
		lastErr = nil
		return true
	})
	if !ok {
		return nil, lastErr
	}
	return popLabels, nil
}

func checkKernelRoutesAndPops(
	specs []l3vpnKernelVRFExpect,
	removedTables []l3vpnKernelTableForbidden,
	popLabels map[uint32][]uint32,
) error {
	links, err := netlink.LinkList()
	if err != nil {
		return err
	}
	vrfByTable := make(map[uint32]int, len(specs))
	for _, link := range links {
		if vrf, ok := link.(*netlink.Vrf); ok {
			vrfByTable[vrf.Table] = link.Attrs().Index
		}
	}

	mplsAll, err := netlink.RouteList(nil, unix.AF_MPLS)
	if err != nil {
		return err
	}
	allDistinct := make(map[uint32]struct{})
	for i := range specs {
		vrfIdx, hasVRF := vrfByTable[specs[i].tableID]
		if !hasVRF {
			return fmt.Errorf("missing *netlink.Vrf device for table %d (%s)", specs[i].tableID, specs[i].name)
		}
		var vrfLabels []uint32
		for j := range mplsAll {
			r := &mplsAll[j]
			if r.MPLSDst == nil {
				continue
			}
			if r.Protocol != rtproto.FIBKernel {
				continue
			}
			if r.LinkIndex != vrfIdx {
				continue
			}
			if r.NewDst != nil {
				return fmt.Errorf("VRF %s AF_MPLS label %d unexpectedly carries NewDst", specs[i].name, *r.MPLSDst)
			}
			lbl := uint32(*r.MPLSDst)
			if lbl < l3vpnPELabelMin {
				return fmt.Errorf("VRF %s AF_MPLS label %d outside [%d..%d]", specs[i].name, lbl, l3vpnPELabelMin, l3vpnPELabelMax)
			}
			if lbl > l3vpnPELabelMax {
				return fmt.Errorf("VRF %s AF_MPLS label %d outside [%d..%d]", specs[i].name, lbl, l3vpnPELabelMin, l3vpnPELabelMax)
			}
			if _, dup := allDistinct[lbl]; dup {
				return fmt.Errorf("duplicate AF_MPLS OpPop label %d across VRFs", lbl)
			}
			allDistinct[lbl] = struct{}{}
			vrfLabels = append(vrfLabels, lbl)
		}
		if len(vrfLabels) != specs[i].popCount {
			return fmt.Errorf("VRF %s (table %d) kernel AF_MPLS OpPop count = %d (%v), want %d",
				specs[i].name, specs[i].tableID, len(vrfLabels), vrfLabels, specs[i].popCount)
		}
		popLabels[specs[i].tableID] = vrfLabels

		for _, rt := range specs[i].routes {
			if err := verifyKernelTableRoute(rt); err != nil {
				return err
			}
		}
		for _, forb := range specs[i].forbidden {
			if err := verifyKernelTableForbidden(forb); err != nil {
				return err
			}
		}
	}

	// Ensure removed VRFs have zero AF_MPLS OpPop routes and zero forbidden routes.
	for _, rem := range removedTables {
		if vrfIdx, stillExists := vrfByTable[rem.tableID]; stillExists {
			for j := range mplsAll {
				r := &mplsAll[j]
				if r.MPLSDst != nil && r.Protocol == rtproto.FIBKernel && r.LinkIndex == vrfIdx {
					return fmt.Errorf("removed VRF table %d still retains AF_MPLS label %d", rem.tableID, *r.MPLSDst)
				}
			}
		}
		if err := verifyKernelTableForbidden(rem); err != nil {
			return err
		}
	}

	// Default table (254) must never hold any customer VPN prefixes.
	for _, fam := range []struct {
		af       int
		prefixes []string
	}{
		{netlink.FAMILY_V4, []string{l3vpnPECustAV4Pfx, l3vpnPECustBV4Pfx, l3vpnPEStaticV4Pfx, l3vpnPEStaticOwnPfx, l3vpnPEUnmatchV4Pfx}},
		{netlink.FAMILY_V6, []string{l3vpnPECustAV6Pfx, l3vpnPECustBV6Pfx, l3vpnPEStaticV6Pfx, l3vpnPEUnmatchV6Pfx}},
	} {
		if err := verifyKernelTableForbidden(l3vpnKernelTableForbidden{
			tableID:  networkinstance.DefaultTableID,
			family:   fam.af,
			prefixes: fam.prefixes,
		}); err != nil {
			return err
		}
	}
	return nil
}

func verifyKernelTableRoute(want l3vpnKernelRouteExpect) error {
	wantPfx := netip.MustParsePrefix(want.prefix)
	routes, err := netlink.RouteListFiltered(want.family, &netlink.Route{
		Table:    int(want.tableID),
		Protocol: rtproto.FIBKernel,
	}, netlink.RT_FILTER_TABLE|netlink.RT_FILTER_PROTOCOL)
	if err != nil {
		return err
	}
	for i := range routes {
		pfx, ok := netlinkPrefix(routes[i].Dst)
		if !ok {
			continue
		}
		if pfx != wantPfx {
			continue
		}
		if len(want.wantLabels) == 0 {
			if routes[i].Encap != nil {
				return fmt.Errorf("route %s in table %d unexpectedly carries encap %T", want.prefix, want.tableID, routes[i].Encap)
			}
			return nil
		}
		enc, ok := routes[i].Encap.(*netlink.MPLSEncap)
		if !ok {
			return fmt.Errorf("route %s in table %d missing MPLS encap", want.prefix, want.tableID)
		}
		if enc == nil {
			return fmt.Errorf("route %s in table %d missing MPLS encap", want.prefix, want.tableID)
		}
		if !slices.Equal(enc.Labels, want.wantLabels) {
			return fmt.Errorf("route %s in table %d MPLS labels = %v, want %v", want.prefix, want.tableID, enc.Labels, want.wantLabels)
		}
		return nil
	}
	return fmt.Errorf("route %s with proto %d missing from kernel table %d", want.prefix, rtproto.FIBKernel, want.tableID)
}

func verifyKernelTableForbidden(forb l3vpnKernelTableForbidden) error {
	routes, err := netlink.RouteListFiltered(forb.family, &netlink.Route{
		Table: int(forb.tableID),
	}, netlink.RT_FILTER_TABLE)
	if err != nil {
		return err
	}
	for i := range routes {
		pfx, ok := netlinkPrefix(routes[i].Dst)
		if !ok {
			continue
		}
		for _, bad := range forb.prefixes {
			if pfx == netip.MustParsePrefix(bad) {
				return fmt.Errorf("forbidden prefix %s leaked into kernel table %d", bad, forb.tableID)
			}
		}
	}
	return nil
}

func checkKernelCLIShows(ctx context.Context, specs []l3vpnKernelVRFExpect, popLabels map[uint32][]uint32) error {
	var niRows []l3vpnNetworkInstanceRow
	if err := l3vpnCLIRunJSON(ctx, nil, "show network instance | json", &niRows); err != nil {
		return err
	}
	for i := range specs {
		if err := l3vpnVerifyNetworkInstanceRow(niRows, specs[i].name, specs[i].tableID, specs[i].rd, specs[i].wantImports, specs[i].wantExports); err != nil {
			return err
		}
	}

	var fwd []mplsfib.ForwardingEntry
	if err := l3vpnCLIRunJSON(ctx, nil, "show mpls forwarding | json", &fwd); err != nil {
		return err
	}
	for i := range specs {
		got, err := l3vpnVerifyForwardingVRFPops(fwd, specs[i].tableID, specs[i].name, specs[i].popCount)
		if err != nil {
			return err
		}
		slices.Sort(got)
		expected := slices.Clone(popLabels[specs[i].tableID])
		slices.Sort(expected)
		if !slices.Equal(got, expected) {
			return fmt.Errorf("show mpls forwarding VRF %s pop labels %v != kernel %v", specs[i].name, got, expected)
		}
		for _, rt := range specs[i].routes {
			if len(rt.wantLabels) == 0 {
				continue
			}
			if err := l3vpnVerifyForwardingPush(fwd, rt.tableID, rt.prefix, rt.wantLabels); err != nil {
				return err
			}
		}
	}
	return nil
}
