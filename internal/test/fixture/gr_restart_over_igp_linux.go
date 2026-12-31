//go:build linux

// Design: docs/architecture/fib/README.md -- the routes of the last run, until BGP selected its routes again
// Overview: gr_restart_kernel_linux.go -- the topology and what the scenarios share
// Related: ldp_restart_refresh_linux.go -- the same sweep with labels, and the fixture's own restart record
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, forwarding state retained across a restart

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The prefixes of this scenario, beside the shared ones.
const (
	grOverStatic   = "10.254.2.0/24" // BGP, and a static route ahead of it in the second run
	grOverDeleted  = "10.254.4.0/24" // BGP and OSPF, and deleted from the kernel while Ze is down
	grOverReturned = "10.254.5.0/24" // BGP learns it again, with another next hop
	grOverNoGR     = "10.254.6.0/24" // from the neighbor without graceful restart

	grOverStaticGateway  = "192.0.2.5"
	grOverStaticPriority = 10
	grOverNoGRGateway    = "192.0.2.4"

	// grOverBulk is how many more routes BGP learns again. The system RIB needs time to
	// pass them on, and a sweep that does not wait for it deletes some of them.
	grOverBulk = 1000
	// grOverBulkUpdate is how many of them one UPDATE carries.
	grOverBulkUpdate = 500
)

var (
	grOverStaticNLRI   = []byte{24, 10, 254, 2}
	grOverDeletedNLRI  = []byte{24, 10, 254, 4}
	grOverReturnedNLRI = []byte{24, 10, 254, 5}
	grOverNoGRNLRI     = []byte{24, 10, 254, 6}
	grOverNoGRPath     = []byte{2, 1, 0xfd, 0xea} // AS 65002
	grOverSentPath     = []byte{2, 2, 0xfd, 0xe8, 0xfd, 0xe9}
)

// grOverPlacement is one placement of the two RIBs, and how the verdict names it.
type grOverPlacement struct {
	forked grKeepPlacement
	says   string
}

var grOverPlacements = map[string]grOverPlacement{
	sysribPlacementInternal: {says: "internal bgp-rib and rib"},
	sysribPlacementForked:   {forked: grKeepPlacement{bgpRIB: true, systemRIB: true}, says: "forked bgp-rib and rib"},
	"bgp-rib-forked":        {forked: grKeepPlacement{bgpRIB: true}, says: "forked bgp-rib and internal rib"},
	"rib-forked":            {forked: grKeepPlacement{systemRIB: true}, says: "internal bgp-rib and forked rib"},
}

// grOverRun is the two runs of Ze over one database.
type grOverRun struct {
	dir, port string
	forked    grKeepPlacement
}

// grOverSessions are the neighbor with graceful restart and the one without.
type grOverSessions struct{ first, second net.Conn }

func (s *grOverSessions) close() {
	s.first.Close()  //nolint:errcheck // owned socket, closed after every assertion
	s.second.Close() //nolint:errcheck // owned socket, closed after every assertion
}

// grRestartOverIGP restarts Ze with `request restart` over BGP routes that an OSPF
// neighbor and a static route offer too. Its goal is to prove that a retained BGP
// route stays in the kernel until BGP has selected its routes again, and no longer.
// Method: a netlink subscription records every change of the kernel routes from
// before the restart on. OSPF is known to have converged, because the system RIB holds
// its competing route and the kernel its other one, before the fixture reads what
// happened to the retained routes.
func grRestartOverIGP(ctx context.Context, args []string) error {
	if len(args) != 4 {
		return errors.New("usage: plugin/gr-restart-over-igp <internal|forked|bgp-rib-forked|rib-forked> <port> netns <name>")
	}
	placement, known := grOverPlacements[args[0]]
	if !known {
		return fmt.Errorf("unknown placement %q: want internal, forked, bgp-rib-forked or rib-forked", args[0])
	}
	namespace, err := ldpNeighborNamespace(args[2:])
	if err != nil {
		return err
	}
	dir, err := grKeepScratch()
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture-owned scratch tree
	ospf, err := grKeepOSPFNeighbor(ctx, namespace, dir, []string{grKeepContested, grKeepOSPFOnly, grOverDeleted})
	if err != nil {
		return err
	}
	defer ospf.stop()

	run := &grOverRun{dir: dir, port: args[1], forked: placement.forked}
	if err := run.first(ctx); err != nil {
		return fmt.Errorf("the first run: %w", err)
	}
	if err := run.second(ctx); err != nil {
		return fmt.Errorf("the run after request restart: %w\nthe OSPF neighbor:\n%s", err, ospf.contents())
	}
	return grKeepVerdict("with ", placement.says, ", the kernel kept every BGP route until the End-of-RIB, and then only what BGP learned again")
}

func (run *grOverRun) config(static bool) string {
	var config textbuf.Buffer
	sweepDelay := 30
	if run.forked != (grKeepPlacement{}) {
		sweepDelay = 0 // nothing but the wait of BGP then holds the sweep
	}
	grKeepWriteBase(&config, run.forked, sweepDelay)
	if static {
		config.Str("static { table default { route ").Str(grOverStatic).Str(" { next { hop ").Str(grOverStaticGateway).Str(" { } } } } }\n")
	}
	grKeepWriteOSPF(&config, "10.0.0.1", grKeepMainLink)
	grKeepWriteBGP(&config, run.port, "10.0.0.1", true,
		grKeepNeighborBlock{name: pipeFirst, local: addrLoopback, remote: roleIncomingSource, asn: 65001, gracefulRestart: true},
		grKeepNeighborBlock{name: irrPeerSecond, local: addrLoopback, remote: roleIncomingDest, asn: 65002})
	return config.String()
}

func (run *grOverRun) connect(ctx context.Context, want *grKeepFlags) (*grOverSessions, error) {
	router := net.JoinHostPort(addrLoopback, run.port)
	first, err := grKeepSession(ctx, "", router, roleIncomingSource, 65001, want)
	if err != nil {
		return nil, err
	}
	second, err := grKeepSession(ctx, "", router, roleIncomingDest, 65002, nil)
	if err != nil {
		return nil, errors.Join(err, first.Close())
	}
	return &grOverSessions{first: first, second: second}, nil
}

// first fills the kernel, ends Ze with `request restart` and judges what the stop
// left behind.
func (run *grOverRun) first(ctx context.Context) error {
	daemon, sshPort, err := grKeepStart(ctx, run.dir, run.config(false), "first.log")
	if err != nil {
		return err
	}
	defer daemon.stop()
	sessions, err := run.connect(ctx, &grKeepFlags{})
	if err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	defer sessions.close()
	if err := run.fill(ctx, sshPort, sessions); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	watch, err := watchKernelRoutes()
	if err != nil {
		return err
	}
	defer watch.close()
	if err := grBitRequestRestart(ctx, daemon, sshPort); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	if err := run.down(ctx, watch); err != nil {
		return fmt.Errorf("while ze is down: %w\n%s", err, daemon.contents())
	}
	return nil
}

func (run *grOverRun) fill(ctx context.Context, sshPort string, sessions *grOverSessions) error {
	if err := grDeferAnnounce(sessions.first, grKeepMainPath, 3,
		grKeepContestedNLRI, grOverStaticNLRI, grKeepBGPOnlyNLRI, grOverDeletedNLRI, grOverReturnedNLRI); err != nil {
		return err
	}
	if err := grOverAnnounceBulk(sessions.first, 3); err != nil {
		return err
	}
	if err := grDeferEndOfRIB(sessions.first); err != nil {
		return err
	}
	if err := grDeferAnnounce(sessions.second, grOverNoGRPath, 4, grOverNoGRNLRI); err != nil {
		return err
	}
	if err := grKeepAwait(ctx, "the kernel routes before the restart", append(grOverRetained(),
		grKeepRoute{grKeepMainTable, grOverStatic, grKeepBGPGateway, grKeepBGPPriority},
		grKeepRoute{grKeepMainTable, grOverDeleted, grKeepBGPGateway, grKeepBGPPriority},
		grKeepRoute{grKeepMainTable, grKeepOSPFOnly, grKeepOSPFGateway, grKeepOSPFPriority})...); err != nil {
		return err
	}
	if err := grOverAwaitBulk(ctx, grKeepBGPGateway); err != nil {
		return err
	}
	return grKeepAwaitOffer(ctx, sshPort, "")
}

// grOverRetained are the routes that must not change until the End-of-RIB.
func grOverRetained() []grKeepRoute {
	return []grKeepRoute{
		{grKeepMainTable, grKeepContested, grKeepBGPGateway, grKeepBGPPriority},
		{grKeepMainTable, grKeepBGPOnly, grKeepBGPGateway, grKeepBGPPriority},
		{grKeepMainTable, grOverReturned, grKeepBGPGateway, grKeepBGPPriority},
		{grKeepMainTable, grOverNoGR, grOverNoGRGateway, grKeepBGPPriority},
	}
}

// down requires that the stop changed no BGP route in the kernel. It then deletes one
// recorded route, and the route OSPF alone offers, so that only the second run can
// have installed what is there later.
func (run *grOverRun) down(ctx context.Context, watch *kernelRouteWatch) error {
	if err := grKeepUntouched(ctx, watch, "the stop", grKeepMainTable,
		grKeepContested, grKeepBGPOnly, grOverReturned, grOverNoGR, grOverStatic, grOverDeleted); err != nil {
		return err
	}
	for _, route := range grOverRetained() {
		if err := route.check(); err != nil {
			return err
		}
	}
	held, err := grOverBulkHeld(grKeepBGPGateway)
	if err != nil {
		return err
	}
	if held != grOverBulk {
		return fmt.Errorf("the kernel holds %d of %d routes of the last run", held, grOverBulk)
	}
	for _, prefix := range []string{grOverDeleted, grKeepOSPFOnly} {
		if err := grKeepRemove(grKeepMainTable, prefix); err != nil {
			return err
		}
	}
	return nil
}

func (run *grOverRun) second(ctx context.Context) error {
	// What the kernel reports from here on, this run did.
	watch, err := watchKernelRoutes()
	if err != nil {
		return err
	}
	defer watch.close()
	daemon, sshPort, err := grKeepStart(ctx, run.dir, run.config(true), "second.log")
	if err != nil {
		return err
	}
	defer daemon.stop()
	// One recorded route is gone from the kernel, so Ze may not say that it kept the
	// forwarding state of the family.
	sessions, err := run.connect(ctx, &grKeepFlags{restarted: true})
	if err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	defer sessions.close()
	if err := run.held(ctx, sshPort, watch, sessions); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	if err := run.release(ctx, watch, sessions); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	return nil
}

// held judges the kernel while Ze waits for the End-of-RIB of the first neighbor.
func (run *grOverRun) held(ctx context.Context, sshPort string, watch *kernelRouteWatch, sessions *grOverSessions) error {
	// What no BGP route waits for is installed at once.
	if err := grKeepAwait(ctx, "a route of another protocol before the End-of-RIB",
		grKeepRoute{grKeepMainTable, grKeepOSPFOnly, grKeepOSPFGateway, grKeepOSPFPriority},
		grKeepRoute{grKeepMainTable, grOverDeleted, grKeepOSPFGateway, grKeepOSPFPriority},
		grKeepRoute{grKeepMainTable, grOverStatic, grOverStaticGateway, grOverStaticPriority}); err != nil {
		return err
	}
	if err := grKeepAwaitOffer(ctx, sshPort, ""); err != nil {
		return err
	}
	if err := grKeepUntouched(ctx, watch, "before the End-of-RIB", grKeepMainTable,
		grKeepContested, grKeepBGPOnly, grOverReturned, grOverNoGR); err != nil {
		return err
	}
	if err := grOverBulkKept(watch, "before the End-of-RIB"); err != nil {
		return err
	}
	counters := &grDeferRun{sshPort: sshPort, first: sessions.first, second: sessions.second}
	for _, address := range []string{roleIncomingSource, roleIncomingDest} {
		if err := counters.sentNothing(address); err != nil {
			return err
		}
	}
	// Read last: everything above happened during the wait.
	return grKeepRequireHold(sshPort, "")
}

// release announces what comes back, ends the wait and judges the kernel.
func (run *grOverRun) release(ctx context.Context, watch *kernelRouteWatch, sessions *grOverSessions) error {
	if err := grDeferAnnounce(sessions.first, grKeepMainPath, 6, grOverStaticNLRI, grOverReturnedNLRI); err != nil {
		return err
	}
	if err := grOverAnnounceBulk(sessions.first, 6); err != nil {
		return err
	}
	if err := grDeferEndOfRIB(sessions.first); err != nil {
		return err
	}
	if err := grKeepAwait(ctx, "the kernel routes after the End-of-RIB",
		grKeepRoute{grKeepMainTable, grKeepContested, grKeepOSPFGateway, grKeepOSPFPriority},
		grKeepRoute{grKeepMainTable, grOverReturned, grKeepNewBGPGateway, grKeepBGPPriority},
		grKeepRoute{grKeepMainTable, grOverStatic, grOverStaticGateway, grOverStaticPriority}); err != nil {
		return err
	}
	if err := grOverAwaitBulk(ctx, grKeepNewBGPGateway); err != nil {
		return err
	}
	// Their deletion proves that the sweep ran and that the watch sees deletions.
	for _, prefix := range []string{grKeepBGPOnly, grOverNoGR} {
		if err := grKeepAwaitGone(ctx, "after the End-of-RIB", grKeepMainTable, prefix); err != nil {
			return err
		}
	}
	if err := watch.fence(ctx, grKeepOSPFGateway); err != nil {
		return err
	}
	for prefix, want := range map[string]int{grKeepBGPOnly: 1, grOverNoGR: 1, grOverReturned: 0} {
		deleted, err := watch.deletions(prefix)
		if err != nil {
			return err
		}
		if deleted != want {
			return fmt.Errorf("the kernel reported %d deletions of %s, want %d", deleted, prefix, want)
		}
	}
	if err := grOverBulkKept(watch, "after the End-of-RIB"); err != nil {
		return err
	}
	seen, err := grDeferRead(sessions.second, grOverReturnedNLRI, grOverSentPath)
	if err != nil {
		return fmt.Errorf("the second neighbor never got %s: %w", grOverReturned, err)
	}
	for prefix, nlri := range map[string][]byte{
		grKeepContested: grKeepContestedNLRI, grKeepBGPOnly: grKeepBGPOnlyNLRI, grOverDeleted: grOverDeletedNLRI,
	} {
		if seen[string(nlri)] {
			return fmt.Errorf("ze advertised %s, which only its last run had learned", prefix)
		}
	}
	return nil
}

func grOverBulkPrefix(n int) netip.Prefix {
	return netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, byte(n >> 8), byte(n)}), 32) //nolint:gosec // n is below grOverBulk
}

func grOverAnnounceBulk(conn net.Conn, lastOctet byte) error {
	for start := 0; start < grOverBulk; start += grOverBulkUpdate {
		prefixes := make([][]byte, 0, grOverBulkUpdate)
		for n := start; n < start+grOverBulkUpdate; n++ {
			address := grOverBulkPrefix(n).Addr().As4()
			prefixes = append(prefixes, append([]byte{32}, address[:]...))
		}
		if err := grDeferAnnounce(conn, grKeepMainPath, lastOctet, prefixes...); err != nil {
			return fmt.Errorf("announce the routes from %d on: %w", start, err)
		}
	}
	return nil
}

// grOverBulkHeld answers how many of the bulk routes the kernel holds via gateway.
func grOverBulkHeld(gateway string) (int, error) {
	want := net.ParseIP(gateway)
	routes, err := netlink.RouteListFiltered(netlink.FAMILY_V4,
		&netlink.Route{Table: grKeepMainTable, Protocol: netlink.RouteProtocol(rtproto.FIBKernel)},
		netlink.RT_FILTER_TABLE|netlink.RT_FILTER_PROTOCOL)
	if err != nil {
		return 0, fmt.Errorf("list the kernel routes: %w", err)
	}
	via := make(map[string]bool, len(routes))
	for i := range routes {
		if routes[i].Dst != nil {
			via[routes[i].Dst.String()] = routes[i].Gw.Equal(want)
		}
	}
	held := 0
	for n := range grOverBulk {
		if via[grOverBulkPrefix(n).String()] {
			held++
		}
	}
	return held, nil
}

func grOverAwaitBulk(ctx context.Context, gateway string) error {
	held := 0
	if err := grDeferAwait(ctx, "every bulk route in the kernel via "+gateway, func() (bool, error) {
		var err error
		held, err = grOverBulkHeld(gateway)
		return held == grOverBulk, err
	}); err != nil {
		return fmt.Errorf("%w: %d of %d", err, held, grOverBulk)
	}
	return nil
}

// grOverBulkKept requires that the kernel deleted none of the bulk routes. The caller
// MUST have fenced the watch.
func grOverBulkKept(watch *kernelRouteWatch, stage string) error {
	lost := 0
	for n := range grOverBulk {
		deleted, err := watch.deletions(grOverBulkPrefix(n).String())
		if err != nil {
			return err
		}
		if deleted > 0 {
			lost++
		}
	}
	if lost > 0 {
		return fmt.Errorf("%s the kernel deleted %d of %d routes that BGP has to learn again", stage, lost, grOverBulk)
	}
	return nil
}
