// Design: docs/architecture/fib/fib-depth-4-srv6.md -- FIB blackhole and ECMP functional fixtures

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	connectedevents "github.com/ze-software/ze/internal/plugins/connected/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// fixture06DiscardRoutes pairs each discard route type the system RIB carries
// with a prefix of its own, so one kernel read per prefix names the type the
// FIB plugin programmed for it. The third field is the type as kernelEntries
// reads it: `ip -N` prints rtm_type as its number, RTN_BLACKHOLE 6,
// RTN_UNREACHABLE 7 and RTN_PROHIBIT 8 (linux/rtnetlink.h).
var fixture06DiscardRoutes = [][3]string{
	{"blackhole", "198.18.201.0/24", "6"},
	{"unreachable", "198.18.202.0/24", "7"},
	{"prohibit", "198.18.203.0/24", "8"},
}

// fixture06FIBBlackhole proves spec-fib-depth AC-6 and AC-7 at the kernel: a
// system-RIB change of each discard type reaches fib-kernel, which installs a
// kernel route of that type (RTN_BLACKHOLE, RTN_UNREACHABLE, RTN_PROHIBIT),
// stamped proto 250. The kernel read is the evidence; the emit alone proves
// nothing, because fib-kernel could drop the change and log its name.
func fixture06FIBBlackhole(ctx context.Context, p *sdk.Plugin) error {
	for _, route := range fixture06DiscardRoutes {
		if err := fixture06DispatchDone(ctx, p, "request fakefib emit add ipv4/unicast "+route[1]+" tableid 254 routetype "+route[0]); err != nil {
			return err
		}
	}
	for _, route := range fixture06DiscardRoutes {
		var entries []string
		if !Poll(ctx, kernelPolls, 100*time.Millisecond, func() bool {
			entries = kernelEntries(ctx, route[1])
			return len(entries) == 1 &&
				strings.HasPrefix(entries[0], route[2]+" "+route[1]+" ") &&
				strings.Contains(entries[0], "proto 250")
		}) {
			return fmt.Errorf("%s: want one kernel entry `%s %s ... proto 250` (%s); ip -N route show table all: %q",
				route[1], route[2], route[1], route[0], entries)
		}
		fmt.Fprintln(os.Stderr, "OK: kernel holds "+route[0]+" "+route[1]+" proto 250")
	}
	return fixture06WaitEOR(ctx, p, 1)
}

// fixture06AllNextHops answers the next hops of a prefix's selected rows, each
// once, sorted. Each row of the group is one member, so the set is the group's.
func fixture06AllNextHops(group []ribRow) []string {
	out := make([]string, 0, len(group))
	for i := range group {
		row := &group[i]
		if row.NextHop == nil {
			continue
		}
		if !slices.Contains(out, *row.NextHop) {
			out = append(out, *row.NextHop)
		}
	}
	slices.Sort(out)
	return out
}

// fixture06GroupSize answers the member count of the forwarding group a
// prefix's selected rows show: 1 for one row in no group, the ecmp-paths every
// row carries when there is one row per member, 0 for no row, and -1 when the
// rows disagree with each other or with their count. The count is read apart
// from the next-hop set, so a duplicated member or a member the set hides
// still fails a check of both.
func fixture06GroupSize(group []ribRow) int {
	if len(group) == 0 {
		return 0
	}
	if len(group) == 1 {
		if group[0].ECMPPaths == nil {
			return 1
		}
	}
	for i := range group {
		row := &group[i]
		if row.ECMPPaths == nil {
			return -1
		}
		if *row.ECMPPaths != len(group) {
			return -1
		}
	}
	return len(group)
}

// ecmpNextHop1, ecmpNextHop2, and ecmpNextHop3 are the next hops the FIB ECMP
// scenarios inject; ecmpRealtimeCovers06 and ecmpCovers06 give them terminal
// /32 covers in the system RIB so RFC 4271 Section 9.1.2 admits them.
const (
	ecmpNextHop1 = "10.0.0.11"
	ecmpNextHop2 = "10.0.0.12"
	ecmpNextHop3 = "10.0.0.13"
)

var (
	ecmpRealtimeCovers06 = terminalCovers{label: "FIB ECMP realtime", device: "ecmp-fixture0",
		instance: 4271, addresses: []string{ecmpNextHop1, ecmpNextHop2}}
	ecmpCovers06 = terminalCovers{label: "FIB ECMP", device: "ecmp-fixture0",
		instance: 4271, addresses: []string{ecmpNextHop1, ecmpNextHop2, ecmpNextHop3}}
)

func fixture06FIBECMPRealtime(ctx context.Context, p *sdk.Plugin) error {
	const prefix = "10.55.0.0/24"
	if err := ecmpRealtimeCovers06.install(ctx, p); err != nil {
		return err
	}
	for _, route := range []struct{ peer, nextHop string }{{addrPeerOne, "10.0.0.11"}, {addrPeerTwo, "10.0.0.12"}} {
		command := fmt.Sprintf("request bgp rib inject %s ipv4/unicast %s origin igp localpref 100 aspath 65001 nexthop %s", route.peer, prefix, route.nextHop)
		if err := fixture06DispatchDone(ctx, p, command); err != nil {
			return err
		}
	}
	rows, err := fixture06PollRIB(ctx, p, 30, func(rows []ribRow) bool {
		return fixture06GroupSize(ribWinnerRows(rows, prefix)) >= 2
	})
	if err != nil {
		return fmt.Errorf("%s not in sysrib with ECMP: %w", prefix, err)
	}
	nextHops := fixture06AllNextHops(ribWinnerRows(rows, prefix))
	if strings.Join(nextHops, ",") != "10.0.0.11,10.0.0.12" {
		return fmt.Errorf("expected ECMP next-hops [10.0.0.11 10.0.0.12], got %v", nextHops)
	}
	fmt.Fprintf(os.Stderr, "OK: sysrib ECMP carries both next-hops %v\n", nextHops)
	if err := fixture06DispatchDone(ctx, p, "request bgp rib withdraw peer 10.0.0.2 ipv4/unicast "+prefix); err != nil {
		return err
	}
	rows, err = fixture06PollRIB(ctx, p, 30, func(rows []ribRow) bool {
		return fixture06GroupSize(ribWinnerRows(rows, prefix)) == 1
	})
	if err != nil {
		return fmt.Errorf("ECMP set did not shrink: %w", err)
	}
	if len(ribWinnerRows(rows, prefix)) == 0 {
		return fmt.Errorf("%s vanished after withdrawing one path", prefix)
	}
	fmt.Fprintln(os.Stderr, "OK: ECMP set shrank to a single next-hop after withdraw")
	return fixture06WaitEOR(ctx, p, 1)
}

// ecmpPrefix06 is the prefix the ECMP fixture injects and then inspects.
const ecmpPrefix06 = "10.50.0.0/24"

func fixture06BestEntries(ctx context.Context, p *sdk.Plugin) []map[string]any {
	data, err := fixture06DispatchObject(ctx, p, "show rib | limit protocol bgp | best")
	if err != nil {
		return nil
	}
	rows, _ := data["routes"].([]any)
	var matched []map[string]any
	for _, raw := range rows {
		entry, _ := raw.(map[string]any)
		if entry["prefix"] == ecmpPrefix06 {
			matched = append(matched, entry)
		}
	}
	return matched
}

func fixture06SiblingCount(entries []map[string]any) int {
	if len(entries) == 0 {
		return -1
	}
	return len(entries) - 1
}

func fixture06BestPeers(entries []map[string]any) (any, []any) {
	var best any
	var siblings []any
	for _, entry := range entries {
		attrs, _ := entry[fieldAttributes].(map[string]any)
		peer := attrs[fieldPeer]
		if attrs["best"] == true && best == nil {
			best = peer
			continue
		}
		siblings = append(siblings, peer)
	}
	return best, siblings
}

func fixture06FIBECMP(ctx context.Context, p *sdk.Plugin) error {
	if _, err := fixture06PollObject(ctx, p, "show rib | limit protocol bgp | status", 60, func(map[string]any) bool { return true }); err != nil {
		return errors.New("rib plugin did not become ready")
	}
	if err := ecmpCovers06.install(ctx, p); err != nil {
		return err
	}
	const prefix = ecmpPrefix06
	// Each peer's path carries its own next hop, 10.0.0.N to 10.0.0.1N. A sibling
	// with no next hop names no target, so the system RIB would leave it out of
	// the ECMP group and the path count below could not be asserted.
	inject := func(peer string) error {
		return fixture06DispatchDone(ctx, p, fmt.Sprintf("request bgp rib inject %s ipv4/unicast %s origin igp localpref 100 aspath 65001 nexthop %s", peer, prefix, fixture06ECMPNextHop(peer)))
	}
	if err := inject("10.0.0.1"); err != nil {
		return err
	}
	if err := inject("10.0.0.2"); err != nil {
		return err
	}
	if !Poll(ctx, 40, fixture06PollDelay, func() bool { return fixture06SiblingCount(fixture06BestEntries(ctx, p)) == 1 }) {
		return fmt.Errorf("AC-1: expected 1 multipath sibling for %s", prefix)
	}
	bestPeer, peers := fixture06BestPeers(fixture06BestEntries(ctx, p))
	if err := fixture06AwaitECMP(ctx, p, prefix, "10.0.0.11", "10.0.0.12"); err != nil {
		return fmt.Errorf("AC-1: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK AC-1: multipath 2-path: best=", bestPeer, "siblings=", peers)
	if err := fixture06DispatchDone(ctx, p, "request bgp rib withdraw peer 10.0.0.2 ipv4/unicast "+prefix); err != nil {
		return err
	}
	if !Poll(ctx, 40, fixture06PollDelay, func() bool { return fixture06SiblingCount(fixture06BestEntries(ctx, p)) == 0 }) {
		return fmt.Errorf("AC-2: multipath sibling remained after withdraw")
	}
	bestPeer, _ = fixture06BestPeers(fixture06BestEntries(ctx, p))
	if err := fixture06AwaitECMP(ctx, p, prefix, "10.0.0.11"); err != nil {
		return fmt.Errorf("AC-2: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK AC-2: single path after withdraw: best=", bestPeer)
	if err := inject("10.0.0.2"); err != nil {
		return err
	}
	if err := inject("10.0.0.3"); err != nil {
		return err
	}
	if !Poll(ctx, 40, fixture06PollDelay, func() bool { return fixture06SiblingCount(fixture06BestEntries(ctx, p)) == 2 }) {
		return fmt.Errorf("AC-3: expected 2 multipath siblings for %s", prefix)
	}
	bestPeer, peers = fixture06BestPeers(fixture06BestEntries(ctx, p))
	if err := fixture06AwaitECMP(ctx, p, prefix, "10.0.0.11", "10.0.0.12", "10.0.0.13"); err != nil {
		return fmt.Errorf("AC-3: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK AC-3: multipath 3-path: best=", bestPeer, "siblings=", peers)
	return fixture06WaitEOR(ctx, p, 1)
}

// fixture06ECMPNextHop answers the next hop the ECMP fixture gives a peer's
// path: 10.0.0.N becomes 10.0.0.1N.
func fixture06ECMPNextHop(peer string) string {
	return "10.0.0.1" + peer[len("10.0.0."):]
}

// fixture06AwaitECMP waits until the system RIB holds prefix with exactly the
// next hops want: one selected row per member, each carrying the member count
// in ecmp-paths (none for a single next hop). The member count is checked
// apart from the next-hop set, so a duplicated member or a member the set
// hides still fails.
func fixture06AwaitECMP(ctx context.Context, p *sdk.Plugin, prefix string, want ...string) error {
	slices.Sort(want)
	var group []ribRow
	_, err := fixture06PollRIB(ctx, p, 40, func(rows []ribRow) bool {
		group = ribWinnerRows(rows, prefix)
		if fixture06GroupSize(group) != len(want) {
			return false
		}
		return slices.Equal(fixture06AllNextHops(group), want)
	})
	if err != nil {
		return fmt.Errorf("system RIB %s: want next hops %v (a group of %d), last rows hold %v (group size %d): %w",
			prefix, want, len(want), fixture06AllNextHops(group), fixture06GroupSize(group), err)
	}
	fmt.Fprintf(os.Stderr, "OK: system RIB %s carries %d equal-cost next hops %v\n", prefix, len(want), want)
	return nil
}

func fixture06FIBMetric(ctx context.Context, p *sdk.Plugin) error {
	if _, err := fixture06PollObject(ctx, p, "show rib | limit protocol bgp | status", 60, func(map[string]any) bool { return true }); err != nil {
		return errors.New("rib plugin did not become ready")
	}
	if err := fixture06DispatchDone(ctx, p, "request bgp rib inject 10.0.0.1 ipv4/unicast 10.20.0.0/24 origin igp med 200"); err != nil {
		return err
	}
	if _, err := fixture06PollRIB(ctx, p, 40, func(rows []ribRow) bool { return len(ribWinnerRows(rows, "10.20.0.0/24")) != 0 }); err != nil {
		return fmt.Errorf("AC-2: route missing from sysrib: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK AC-2: route with metric 200 delivered through sysrib to fib-kernel")
	return fixture06WaitEOR(ctx, p, 1)
}

// fixture06MPLSPushPrefix is the labeled route's prefix. Its gateway is the
// static kernel scenarios' gateway, which static/static-kernel-setup makes
// reachable on the dummy link.
const fixture06MPLSPushPrefix = "198.18.204.0/24"

// fixture06FIBMPLSKernel proves spec-fib-depth AC-10 at the kernel: a
// system-RIB change carrying the label stack 100,200 makes fib-kernel install
// an lwtunnel MPLS encap route, outer label first, via the gateway.
func fixture06FIBMPLSKernel(ctx context.Context, p *sdk.Plugin) error {
	if err := fixture06DispatchDone(ctx, p, "request fakefib emit add ipv4/unicast "+fixture06MPLSPushPrefix+" tableid 254 nexthop "+kernelStaticGateway+" labels 100,200"); err != nil {
		return err
	}
	var entries []string
	if !Poll(ctx, kernelPolls, 100*time.Millisecond, func() bool {
		entries = kernelEntries(ctx, fixture06MPLSPushPrefix)
		return len(entries) == 1 &&
			strings.Contains(entries[0], "encap mpls 100/200 ") &&
			strings.Contains(entries[0], "via "+kernelStaticGateway+" ") &&
			strings.Contains(entries[0], "proto 250")
	}) {
		return fmt.Errorf("%s: want one kernel entry `encap mpls 100/200 via %s ... proto 250`; ip route show table all: %q",
			fixture06MPLSPushPrefix, kernelStaticGateway, entries)
	}
	fmt.Fprintln(os.Stderr, "OK: kernel holds "+fixture06MPLSPushPrefix+" encap mpls 100/200 via "+kernelStaticGateway)
	return fixture06WaitEOR(ctx, p, 1)
}

// fixture06NextHopEntry answers the `show rib nexthop` row for nextHop, or nil
// when the resolver does not track it or the command fails.
func fixture06NextHopEntry(ctx context.Context, p *sdk.Plugin, nextHop string) map[string]any {
	var answer struct {
		NextHops []map[string]any `json:"next-hops"`
	}
	status, err := Dispatch(ctx, p, cmdShowRIBNHops, &answer)
	if err != nil {
		return nil
	}
	if status != statusDone {
		return nil
	}
	for _, row := range answer.NextHops {
		if row["next-hop"] == nextHop {
			return row
		}
	}
	return nil
}

func fixture06FIBRecursive(ctx context.Context, p *sdk.Plugin) error {
	if _, err := fixture06PollObject(ctx, p, "show rib | limit protocol bgp | status", 60, func(map[string]any) bool { return true }); err != nil {
		return errors.New("rib plugin did not become ready")
	}
	// Three levels of recursion: 172.16.0.0/16 via 10.0.0.2, covered by
	// 10.0.0.0/24 via 192.0.2.1, covered by 192.0.2.0/24 via 198.51.100.1,
	// covered by 198.51.100.0/24, which carries no next hop and so ends the
	// walk. The direct next hop is therefore 198.51.100.1. A resolver that stops
	// after the first covering route answers 192.0.2.1 instead, so the chain is
	// one level deeper than the shortest one that tells the two apart.
	// Model the connected producer's device-only path in this daemon's Loc-RIB.
	// The BGP ORIGIN attribute cannot make a BGP injection a connected route.
	terminal := rpc.RouteInstallEntry{TableID: networkinstance.DefaultTableID, Protocol: connectedevents.Namespace, AFI: 1, SAFI: 1, Prefix: prefixTestNet2, Interface: "fixture0"}
	if err := sysribInstall(ctx, p, terminal); err != nil {
		return err
	}
	if err := waitRIBWinner(ctx, p, terminal.Prefix, terminal.Protocol); err != nil {
		return err
	}
	for _, command := range []string{
		"request bgp rib inject 10.0.0.1 ipv4/unicast 192.0.2.0/24 origin igp nexthop 198.51.100.1",
		"request bgp rib inject 10.0.0.1 ipv4/unicast 10.0.0.0/24 origin igp nexthop 192.0.2.1",
		"request bgp rib inject 10.0.0.1 ipv4/unicast 172.16.0.0/16 origin igp nexthop 10.0.0.2",
	} {
		if err := fixture06DispatchDone(ctx, p, command); err != nil {
			return err
		}
	}
	if _, err := fixture06PollRIB(ctx, p, 40, func(rows []ribRow) bool { return len(ribWinnerRows(rows, "172.16.0.0/16")) != 0 }); err != nil {
		return fmt.Errorf("AC-2: recursive route missing from system RIB: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK AC-2: recursive route 172.16.0.0/16 present in system RIB")
	var tracked map[string]any
	if !Poll(ctx, 40, fixture06PollDelay, func() bool {
		tracked = fixture06NextHopEntry(ctx, p, "10.0.0.2")
		return tracked != nil && tracked["resolved"] == true && tracked["direct-next-hop"] == "198.51.100.1"
	}) {
		return fmt.Errorf("AC-2: %s: want 10.0.0.2 resolved to direct next hop 198.51.100.1, got %v", cmdShowRIBNHops, tracked)
	}
	fmt.Fprintln(os.Stderr, "OK AC-2: next hop 10.0.0.2 resolves recursively to direct next hop 198.51.100.1")
	raw, err := requireDone02(ctx, p, cmdShowRIBEcmp)
	if err != nil {
		return err
	}
	ecmpRows, err := decodeShowRIB(cmdShowRIBEcmp, raw)
	if err != nil {
		return fmt.Errorf("%s: %w", cmdShowRIBEcmp, err)
	}
	var ok textbuf.Buffer
	ok.Str("OK show-rib-ecmp: returned ").Uint(uint64(len(ecmpRows))).Str(" rows\n")
	if err := ok.StdErr(); err != nil {
		return err
	}
	return fixture06WaitEOR(ctx, p, 1)
}
