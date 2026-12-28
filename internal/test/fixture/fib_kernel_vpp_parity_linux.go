//go:build linux

// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- Linux kernel netlink route and nexthop inspector for kernel/VPP parity
// Related: fib_kernel_vpp_parity_fixture.go -- shared parity scenario, VPP runner, and observer
// Related: fib_kernel_vpp_parity_other.go -- non-Linux stub

package fixture

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/nldump"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	parityAttrNexthopID          = 30
	parityNLAttrTypeMask  uint16 = 0x3fff
	parityMaxGroupMembers        = 255
)

type parityKernelNHMember struct {
	id     uint32
	weight uint8
}

type parityKernelNH struct {
	id       uint32
	protocol uint8
	gateway  netip.Addr
	group    []parityKernelNHMember
}

func parityKernelConfig(withdrawTrigger, doneTrigger string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n}\n").
		Str("bus {\n").
		Str("\tendpoint ").Str(parityObserverPlugin).Str(" {\n").
		Str("\t\texternal {\n").
		Str("\t\t\trun \"le test fixture plugin/fib-kernel-vpp-parity-observer ").
		Str(parityBackendKernel).Byte(' ').Str(withdrawTrigger).Byte(' ').Str(doneTrigger).Str("\";\n").
		Str("\t\t}\n").
		Str("\t\tencoding json;\n").
		Str("\t}\n").
		Str("\tendpoint fib-kernel {\n").
		Str("\t\tinternal fib-kernel;\n").
		Str("\t}\n").
		Str("\tendpoint rib {\n").
		Str("\t\tinternal rib;\n").
		Str("\t}\n").
		Str("}\n").
		Str("connected {}\n").
		Str("interface {\n").
		Str("\tbackend kernel;\n").
		Str("\tdummy ").Str(parityDummyLink).Str(" {\n").
		Str("\t\tunit 0 { ipv4 { address [ ").Str(parityDummyCIDR).Str(" ]; } }\n").
		Str("\t}\n").
		Str("}\n").
		Str("fib { kernel { flush-on-stop true; } }\n")
	return tb.String()
}

func cleanupParityDummyLink() {
	if link, err := netlink.LinkByName(parityDummyLink); err == nil {
		_ = netlink.LinkDel(link) //nolint:errcheck // best-effort test device cleanup
	}
}

func runKernelParityRun(ctx context.Context) (map[string]parityEffectiveRoute, error) {
	cleanupParityDummyLink()
	defer cleanupParityDummyLink()

	dir, err := os.MkdirTemp("", "fib-parity-kernel-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	withdrawTrigger := filepath.Join(dir, "withdraw.trigger")
	doneTrigger := filepath.Join(dir, "done.trigger")

	ze, err := startVPPZe(ctx, parityKernelConfig(withdrawTrigger, doneTrigger), map[string]string{
		envConfigDir:        dir,
		"ze.log.fib.kernel": logLevelDebug,
		envLogInterface:     logLevelInfo,
	})
	if err != nil {
		return nil, err
	}
	zeStopped := false
	defer func() {
		if !zeStopped {
			stopFixtureProcess(ze, 3*time.Second)
		}
	}()

	var table map[string]parityEffectiveRoute
	var nhCount int
	var readErr error
	installed := Poll(ctx, WaitAttempts(40, parityPollDelay, 120), parityPollDelay, func() bool {
		table, nhCount, readErr = readKernelParityTable()
		if readErr != nil {
			return false
		}
		return hasAllParityPrefixes(table, parityScenarioPrefixes())
	})
	if readErr != nil {
		return nil, fmt.Errorf("read initial kernel parity state: %w\n%s", readErr, ze.output.String())
	}
	if !installed {
		return nil, fmt.Errorf("kernel did not receive all 4 initial routes: got %+v\n%s", table, ze.output.String())
	}
	if nhCount == 0 {
		return nil, fmt.Errorf("kernel ECMP did not create rtprotZE nexthop objects (nhCount=0)\n%s", ze.output.String())
	}

	if err := busWriteAtomicFile(withdrawTrigger, "withdraw\n"); err != nil {
		return nil, err
	}

	withdrawn := Poll(ctx, WaitAttempts(40, parityPollDelay, 120), parityPollDelay, func() bool {
		table, nhCount, readErr = readKernelParityTable()
		if readErr != nil {
			return false
		}
		_, stillPresent := table[parityPrefixWithdraw]
		return !stillPresent && hasAllParityPrefixes(table, parityExpectedSurvivingPrefixes())
	})
	if readErr != nil {
		return nil, fmt.Errorf("read kernel parity state after withdraw: %w\n%s", readErr, ze.output.String())
	}
	if !withdrawn {
		return nil, fmt.Errorf("kernel did not remove withdrawn route %s: got %+v\n%s", parityPrefixWithdraw, table, ze.output.String())
	}
	// Expect exactly 3 rtprotZE nexthop objects for the remaining 2-path ECMP route
	// (2 member objects + 1 multipath group object), confirming zero leaked objects.
	if nhCount != 3 {
		return nil, fmt.Errorf("expected 3 rtprotZE nexthop objects after withdraw (2 members + 1 group), got %d", nhCount)
	}

	if err := busWriteAtomicFile(doneTrigger, "done\n"); err != nil {
		return nil, err
	}
	if err := waitFixtureProcess(ctx, ze, 20*time.Second); err != nil {
		return nil, fmt.Errorf("kernel ze did not exit cleanly: %w\n%s", err, ze.output.String())
	}
	zeStopped = true

	flushedTable, flushedNHs, err := readKernelParityTable()
	if err != nil {
		return nil, fmt.Errorf("verify post-stop kernel flush: %w", err)
	}
	if len(flushedTable) != 0 {
		return nil, fmt.Errorf("kernel routes survived flush-on-stop: %+v", flushedTable)
	}
	if flushedNHs != 0 {
		return nil, fmt.Errorf("kernel rtprotZE nexthop objects survived flush-on-stop: count=%d", flushedNHs)
	}

	return table, nil
}

func readKernelParityTable() (map[string]parityEffectiveRoute, int, error) {
	nhs, zeNHCount, err := dumpKernelParityNexthops()
	if err != nil {
		return nil, 0, err
	}
	routes, err := dumpKernelParityRoutes(nhs)
	if err != nil {
		return nil, 0, err
	}
	return routes, zeNHCount, nil
}

type parityNhMsgData struct{}

func (*parityNhMsgData) Len() int {
	return unix.SizeofNhmsg
}

func (*parityNhMsgData) Serialize() []byte {
	return make([]byte, unix.SizeofNhmsg)
}

func dumpKernelParityNexthops() (map[uint32]parityKernelNH, int, error) {
	dumped, err := nldump.Complete(func() ([]parityKernelNH, error) {
		req := nl.NewNetlinkRequest(unix.RTM_GETNEXTHOP, unix.NLM_F_DUMP)
		req.AddData(&parityNhMsgData{})
		msgs, err := req.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWNEXTHOP)
		if err != nil {
			return nil, err
		}
		out := make([]parityKernelNH, 0, len(msgs))
		for _, msg := range msgs {
			if len(msg) < unix.SizeofNhmsg {
				continue
			}
			item := parityKernelNH{protocol: msg[2]}
			attrs, parseErr := nl.ParseRouteAttr(msg[unix.SizeofNhmsg:])
			if parseErr != nil {
				return nil, fmt.Errorf("parse RTM_GETNEXTHOP attrs: %w", parseErr)
			}
			for _, attr := range attrs {
				switch attr.Attr.Type & parityNLAttrTypeMask {
				case unix.NHA_ID:
					if len(attr.Value) >= 4 {
						item.id = binary.NativeEndian.Uint32(attr.Value[:4])
					}
				case unix.NHA_GATEWAY:
					if addr, ok := netip.AddrFromSlice(attr.Value); ok {
						item.gateway = addr.Unmap()
					}
				case unix.NHA_GROUP:
					count := min(len(attr.Value)/unix.SizeofNexthopGrp, parityMaxGroupMembers)
					item.group = make([]parityKernelNHMember, 0, count)
					for idx := range count {
						off := idx * unix.SizeofNexthopGrp
						item.group = append(item.group, parityKernelNHMember{
							id:     binary.NativeEndian.Uint32(attr.Value[off : off+4]),
							weight: attr.Value[off+4],
						})
					}
				}
			}
			if item.id != 0 {
				out = append(out, item)
			}
		}
		return out, nil
	})
	if err != nil {
		return nil, 0, err
	}
	byID := make(map[uint32]parityKernelNH, len(dumped))
	zeCount := 0
	for i := range dumped {
		item := dumped[i]
		if item.protocol != uint8(rtproto.FIBKernel) {
			continue
		}
		byID[item.id] = item
		zeCount++
	}
	return byID, zeCount, nil
}

type parityKernelRouteRow struct {
	prefix string
	route  parityEffectiveRoute
}

func dumpKernelParityRoutes(nhs map[uint32]parityKernelNH) (map[string]parityEffectiveRoute, error) {
	watched := make(map[string]bool, len(parityScenarioPrefixes()))
	for _, pfx := range parityScenarioPrefixes() {
		watched[pfx] = true
	}
	rows, err := nldump.Complete(func() ([]parityKernelRouteRow, error) {
		req := nl.NewNetlinkRequest(unix.RTM_GETROUTE, unix.NLM_F_DUMP)
		req.AddData(&nl.RtMsg{
			Family:   unix.AF_INET,
			Table:    unix.RT_TABLE_UNSPEC,
			Protocol: uint8(rtproto.FIBKernel),
		})
		msgs, err := req.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWROUTE)
		if err != nil {
			return nil, err
		}
		out := make([]parityKernelRouteRow, 0, len(msgs))
		for _, m := range msgs {
			if len(m) < unix.SizeofRtMsg {
				continue
			}
			hdr := nl.DeserializeRtMsg(m)
			if hdr.Protocol != uint8(rtproto.FIBKernel) {
				continue
			}
			attrs, parseErr := nl.ParseRouteAttr(m[unix.SizeofRtMsg:])
			if parseErr != nil {
				return nil, fmt.Errorf("parse RTM_GETROUTE attrs: %w", parseErr)
			}
			dstAddr := netip.IPv4Unspecified()
			table := uint32(hdr.Table)
			var nhid uint32
			var gw netip.Addr
			for _, attr := range attrs {
				switch attr.Attr.Type & parityNLAttrTypeMask {
				case unix.RTA_DST:
					if a, ok := netip.AddrFromSlice(attr.Value); ok {
						dstAddr = a.Unmap()
					}
				case unix.RTA_TABLE:
					if len(attr.Value) >= 4 {
						table = binary.NativeEndian.Uint32(attr.Value[:4])
					}
				case unix.RTA_GATEWAY:
					if a, ok := netip.AddrFromSlice(attr.Value); ok {
						gw = a.Unmap()
					}
				case parityAttrNexthopID:
					if len(attr.Value) >= 4 {
						nhid = binary.NativeEndian.Uint32(attr.Value[:4])
					}
				}
			}
			if table != unix.RT_TABLE_MAIN {
				continue
			}
			pfx := netip.PrefixFrom(dstAddr, int(hdr.Dst_len))
			if !pfx.IsValid() {
				continue
			}
			if !watched[pfx.String()] {
				continue
			}
			effective, convErr := normalizeKernelParityRoute(hdr.Type, nhid, gw, nhs)
			if convErr != nil {
				return nil, fmt.Errorf("%s: %w", pfx, convErr)
			}
			out = append(out, parityKernelRouteRow{prefix: pfx.String(), route: effective})
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	table := make(map[string]parityEffectiveRoute, len(rows))
	for i := range rows {
		table[rows[i].prefix] = rows[i].route
	}
	return table, nil
}

func normalizeKernelParityRoute(routeType uint8, nhid uint32, gw netip.Addr, nhs map[uint32]parityKernelNH) (parityEffectiveRoute, error) {
	if routeType == unix.RTN_BLACKHOLE {
		return parityEffectiveRoute{routeType: parityRouteTypeDrop}, nil
	}
	if routeType != unix.RTN_UNICAST {
		return parityEffectiveRoute{}, fmt.Errorf("unexpected kernel rtm_type %d", routeType)
	}
	if nhid != 0 {
		nh, ok := nhs[nhid]
		if !ok {
			return parityEffectiveRoute{}, fmt.Errorf("missing rtprotZE nexthop id %d", nhid)
		}
		if len(nh.group) == 0 {
			if !nh.gateway.IsValid() {
				return parityEffectiveRoute{}, fmt.Errorf("nexthop %d has no gateway", nhid)
			}
			return parityEffectiveRoute{
				routeType: parityRouteTypeUnicast,
				hops:      []parityEffectiveHop{{nextHop: nh.gateway.String(), weight: 1}},
			}, nil
		}
		hops := make([]parityEffectiveHop, 0, len(nh.group))
		for _, member := range nh.group {
			mem, exists := nhs[member.id]
			if !exists {
				return parityEffectiveRoute{}, fmt.Errorf("nexthop group %d references missing member %d", nhid, member.id)
			}
			if !mem.gateway.IsValid() {
				return parityEffectiveRoute{}, fmt.Errorf("nexthop group %d member %d has no gateway", nhid, member.id)
			}
			hops = append(hops, parityEffectiveHop{
				nextHop: mem.gateway.String(),
				weight:  member.weight + 1,
			})
		}
		route := parityEffectiveRoute{routeType: parityRouteTypeUnicast, hops: hops}
		paritySortRoute(&route)
		return route, nil
	}
	if !gw.IsValid() {
		return parityEffectiveRoute{}, errors.New("unicast kernel route has neither RTA_NH_ID nor RTA_GATEWAY")
	}
	return parityEffectiveRoute{
		routeType: parityRouteTypeUnicast,
		hops:      []parityEffectiveHop{{nextHop: gw.String(), weight: 1}},
	}, nil
}
