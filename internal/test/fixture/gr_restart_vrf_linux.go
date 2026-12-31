//go:build linux

// Design: docs/architecture/fib/README.md -- one stale sweep for each network instance
// Overview: gr_restart_kernel_linux.go -- the topology and what the scenarios share
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, forwarding state retained across a restart

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	grVRFBlue   = "blue"
	grVRFYellow = "yellow"

	// The static route of green for the connected prefix of yellow. Its distance ranks
	// it behind the route that green imports.
	grVRFStaticPriority = 250
)

// grVRFPass is one planned restart of a router with BGP in the VRF blue.
type grVRFPass struct {
	mainGR bool // graceful restart and max-delay in the default instance, as in blue
	// green adds two VRFs without BGP. Green imports by route target the connected
	// prefix of yellow and the BGP routes of blue, so green waits as long as blue.
	// Yellow has no BGP, because Ze exports connected routes from such a VRF alone.
	green      bool
	sweepDelay int

	// while judges the kernel while Ze is down, and may change it.
	while func() error
	// held judges Ze and the kernel until the last End-of-RIB.
	held    func(ctx context.Context, run *grVRFRun) error
	verdict string
}

var grVRFPasses = map[string]*grVRFPass{
	"kept": {
		mainGR: true, sweepDelay: 30, held: grVRFKept,
		verdict: "the kernel kept the BGP routes of blue until the neighbor in blue sent its End-of-RIB, after the default instance was done",
	},
	"remade": {
		mainGR: true, green: true, sweepDelay: 30, while: grVRFDeleteDevices, held: grVRFRemade,
		verdict: "with the devices of blue and yellow made again, OSPF in blue and static in green took their prefixes at once",
	},
	"blue-alone": {
		sweepDelay: 1, held: grVRFBlueAlone,
		verdict: "with graceful restart in blue alone, OSPF took the prefix of the default instance at once and blue kept its routes",
	},
}

// grVRFRun is the second run of one pass.
type grVRFRun struct {
	port, namespace, sshPort string
	watch                    *kernelRouteWatch
}

// grRestartVRF restarts Ze with `request restart` over BGP routes in the default table
// and in that of the VRF blue. OSPF offers the contested prefix in both. Its goal is
// to prove that each instance keeps its routes for as long as its own BGP waits, and
// only when its device outlived the restart.
// Method: as grRestartOverIGP. Each pass runs in namespaces of its own.
func grRestartVRF(ctx context.Context, args []string) error {
	if len(args) != 4 {
		return errors.New("usage: plugin/gr-restart-vrf <kept|remade|blue-alone> <port> netns <name>")
	}
	pass, known := grVRFPasses[args[0]]
	if !known {
		return fmt.Errorf("unknown pass %q: want kept, remade or blue-alone", args[0])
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
	ospf, err := grKeepOSPFNeighbor(ctx, namespace, dir, []string{grKeepContested, grKeepOSPFOnly})
	if err != nil {
		return err
	}
	defer ospf.stop()

	run := &grVRFRun{port: args[1], namespace: namespace}
	if err := pass.first(ctx, run, dir); err != nil {
		return fmt.Errorf("the first run: %w", err)
	}
	if err := pass.second(ctx, run, dir); err != nil {
		return fmt.Errorf("the run after request restart: %w\nthe OSPF neighbor:\n%s", err, ospf.contents())
	}
	return grKeepVerdict(pass.verdict)
}

// config is the configuration of the first run, or of the one after the restart. They
// differ in yellow alone. After the restart yellow exports nothing, or its connected
// prefix would come to green at once as a new redirect, which beats the static route
// whether or not Ze kept the old one.
func (p *grVRFPass) config(port string, restarted bool) string {
	var config textbuf.Buffer
	var more []grKeepPort
	if p.green {
		more = []grKeepPort{{link: grKeepYellowLink, cidr: grKeepYellowCIDR}}
	}
	grKeepWriteBase(&config, grKeepPlacement{}, p.sweepDelay, more...)
	grKeepWriteOSPF(&config, "10.0.0.1", grKeepMainLink)
	if p.green {
		config.Str("rib { distance { static ").Int(grVRFStaticPriority).Str("; } }\n")
	}
	grKeepWriteBGP(&config, port, "10.0.0.1", p.mainGR,
		grKeepNeighborBlock{name: pipeFirst, local: addrLoopback, remote: roleIncomingSource, asn: 65001, gracefulRestart: p.mainGR})
	config.Str("network {\ninstance blue { table ").Int(grKeepBlueTable).Str("; interface [ ").Str(grKeepBlueLink).Str(" ];\n")
	if p.green {
		config.Str("route-distinguisher 65000:1; route-target { export [ 65000:1 ]; }\n")
	}
	grKeepWriteOSPF(&config, "10.0.0.2", grKeepBlueLink)
	grKeepWriteBGP(&config, port, "10.0.0.2", true,
		grKeepNeighborBlock{name: "customer", local: grKeepBlueAddress, remote: grKeepBluePeerAddress, asn: 65003, gracefulRestart: true})
	config.Str("}\n")
	if p.green {
		config.Str("instance green { table ").Int(grKeepGreenTable).Str("; route-distinguisher 65000:2; route-target { import [ 65000:1 ]; }\n")
		config.Str("static { route ").Str(grKeepYellowSubnet).Str(" { blackhole { } } }\n}\n")
		config.Str("instance yellow { table ").Int(grKeepYellowTable).Str("; interface [ ").Str(grKeepYellowLink).Str(" ];\n")
		config.Str("route-distinguisher 65000:3;")
		if !restarted {
			config.Str(" route-target { export [ 65000:1 ]; }")
		}
		config.Str("\n}\n")
	}
	return config.Str("}\n").String()
}

func (run *grVRFRun) connectMain(ctx context.Context, want *grKeepFlags) (net.Conn, error) {
	return grKeepSession(ctx, "", net.JoinHostPort(addrLoopback, run.port), roleIncomingSource, 65001, want)
}

func (run *grVRFRun) connectBlue(ctx context.Context, want *grKeepFlags) (net.Conn, error) {
	return grKeepSession(ctx, run.namespace, net.JoinHostPort(grKeepBlueAddress, run.port), grKeepBluePeerAddress, 65003, want)
}

// grVRFRetained are the BGP routes of the last run in one table.
func grVRFRetained(table int, gateway string) []grKeepRoute {
	return []grKeepRoute{
		{table, grKeepContested, gateway, grKeepBGPPriority},
		{table, grKeepBGPOnly, gateway, grKeepBGPPriority},
	}
}

func (p *grVRFPass) first(ctx context.Context, run *grVRFRun, dir string) error {
	daemon, sshPort, err := grKeepStart(ctx, dir, p.config(run.port, false), "first.log")
	if err != nil {
		return err
	}
	defer daemon.stop()
	if err := p.fillAndRestart(ctx, run, daemon, sshPort); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	return nil
}

func (p *grVRFPass) fillAndRestart(ctx context.Context, run *grVRFRun, daemon *extra1Daemon, sshPort string) error {
	var mainFlags *grKeepFlags
	if p.mainGR {
		mainFlags = &grKeepFlags{}
	}
	main, err := run.connectMain(ctx, mainFlags)
	if err != nil {
		return err
	}
	defer main.Close() //nolint:errcheck // owned socket, closed after every assertion
	blue, err := run.connectBlue(ctx, &grKeepFlags{})
	if err != nil {
		return err
	}
	defer blue.Close() //nolint:errcheck // owned socket, closed after every assertion
	if err := grDeferAnnounce(main, grKeepMainPath, 3, grKeepContestedNLRI, grKeepBGPOnlyNLRI); err != nil {
		return err
	}
	if err := grDeferAnnounceVia(blue, grKeepBluePath, grKeepBlueBGPNextHop, grKeepContestedNLRI, grKeepBGPOnlyNLRI); err != nil {
		return err
	}
	for _, conn := range []net.Conn{main, blue} {
		if err := grDeferEndOfRIB(conn); err != nil {
			return err
		}
	}
	retained := append(grVRFRetained(grKeepMainTable, grKeepBGPGateway), grVRFRetained(grKeepBlueTable, grKeepBlueBGPGateway)...)
	if err := grKeepAwait(ctx, "the kernel routes before the restart", append(retained,
		grKeepRoute{grKeepMainTable, grKeepOSPFOnly, grKeepOSPFGateway, grKeepOSPFPriority},
		grKeepRoute{grKeepBlueTable, grKeepOSPFOnly, grKeepBlueOSPFGateway, grKeepOSPFPriority})...); err != nil {
		return err
	}
	if p.green {
		var last error
		if err := grDeferAwait(ctx, "the route of yellow in green", func() (bool, error) {
			last = grVRFRedirect()
			return last == nil, nil
		}); err != nil {
			return fmt.Errorf("%w: %w", err, last)
		}
	}
	for _, instance := range []string{"", grVRFBlue} {
		if err := grKeepAwaitOffer(ctx, sshPort, instance); err != nil {
			return err
		}
	}
	if err := grBitRequestRestart(ctx, daemon, sshPort); err != nil {
		return err
	}
	return p.down(retained)
}

// down requires that the kernel still holds every BGP route, and then deletes the one
// OSPF alone offers, so that only the second run can have installed it later.
func (p *grVRFPass) down(retained []grKeepRoute) error {
	for i := range retained {
		if err := retained[i].check(); err != nil {
			return fmt.Errorf("while ze is down: %w", err)
		}
	}
	for _, table := range []int{grKeepMainTable, grKeepBlueTable} {
		if err := grKeepRemove(table, grKeepOSPFOnly); err != nil {
			return err
		}
	}
	if p.while == nil {
		return nil
	}
	return p.while()
}

func (p *grVRFPass) second(ctx context.Context, run *grVRFRun, dir string) error {
	watch, err := watchKernelRoutes()
	if err != nil {
		return err
	}
	defer watch.close()
	daemon, sshPort, err := grKeepStart(ctx, dir, p.config(run.port, true), "second.log")
	if err != nil {
		return err
	}
	defer daemon.stop()
	run.sshPort, run.watch = sshPort, watch
	if err := p.held(ctx, run); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	return nil
}

// grVRFRedirect requires that green holds one route for the connected prefix of yellow,
// and that it is a redirect into another table, which Ze installs on the loopback.
func grVRFRedirect() error {
	routes, err := zeV4RoutesIn(grKeepGreenTable, grKeepYellowSubnet)
	if err != nil {
		return err
	}
	if len(routes) != 1 {
		return fmt.Errorf("green holds %d routes for %s, want 1: %v", len(routes), grKeepYellowSubnet, routes)
	}
	loopback, err := netlink.LinkByName("lo")
	if err != nil {
		return err
	}
	if routes[0].Type != unix.RTN_UNICAST {
		return fmt.Errorf("the route of green for %s is of type %d, want a redirect", grKeepYellowSubnet, routes[0].Type)
	}
	if routes[0].LinkIndex != loopback.Attrs().Index {
		return fmt.Errorf("the route of green for %s is on link %d, want the loopback", grKeepYellowSubnet, routes[0].LinkIndex)
	}
	return nil
}

// grVRFYellowConnected requires that the table of yellow holds the connected prefix
// again. The table then forwards what the redirect in green sends there, so the only
// reason to drop that redirect is that Ze made the device of yellow again.
func grVRFYellowConnected() error {
	link, err := netlink.LinkByName(grKeepYellowLink)
	if err != nil {
		return fmt.Errorf("find the link of yellow: %w", err)
	}
	_, subnet, err := net.ParseCIDR(grKeepYellowSubnet)
	if err != nil {
		return err
	}
	routes, err := netlink.RouteListFiltered(netlink.FAMILY_V4,
		&netlink.Route{Dst: subnet, Table: grKeepYellowTable}, netlink.RT_FILTER_DST|netlink.RT_FILTER_TABLE)
	if err != nil {
		return fmt.Errorf("list the table of yellow: %w", err)
	}
	if len(routes) != 1 {
		return fmt.Errorf("the table of yellow holds %d routes for %s, want 1: %v", len(routes), grKeepYellowSubnet, routes)
	}
	if routes[0].Type != unix.RTN_UNICAST {
		return fmt.Errorf("the route of yellow for %s is of type %d, want a connected one", grKeepYellowSubnet, routes[0].Type)
	}
	if routes[0].LinkIndex != link.Attrs().Index {
		return fmt.Errorf("the route of yellow for %s is on link %d, want %s", grKeepYellowSubnet, routes[0].LinkIndex, grKeepYellowLink)
	}
	return nil
}

// grVRFDeleteDevices deletes the devices of blue and yellow, which Ze makes again at its
// start. The kernel must keep the redirect in green after each one: no device of yellow
// carries it.
func grVRFDeleteDevices() error {
	if err := grVRFRedirect(); err != nil {
		return fmt.Errorf("while ze is down: %w", err)
	}
	for _, name := range []string{grVRFBlue, grVRFYellow} {
		device, err := netlink.LinkByName(name)
		if err != nil {
			return fmt.Errorf("find the device %s: %w", name, err)
		}
		if err := netlink.LinkDel(device); err != nil {
			return fmt.Errorf("delete the device %s: %w", name, err)
		}
		if err := grVRFRedirect(); err != nil {
			return fmt.Errorf("after the device %s went: %w", name, err)
		}
	}
	return nil
}

// awaitOSPF waits until the kernel holds the route OSPF alone offers in blue, and the
// system RIB the one that competes with BGP there.
func (run *grVRFRun) awaitOSPF(ctx context.Context) error {
	if err := grKeepAwait(ctx, "OSPF in blue", grKeepRoute{grKeepBlueTable, grKeepOSPFOnly, grKeepBlueOSPFGateway, grKeepOSPFPriority}); err != nil {
		return err
	}
	return grKeepAwaitOffer(ctx, run.sshPort, grVRFBlue)
}

// blueKept requires that the kernel changed nothing of BGP in blue while blue waits,
// ends that wait with the End-of-RIB, and requires that the routes go then.
func (run *grVRFRun) blueKept(ctx context.Context, blue net.Conn) error {
	if err := grKeepUntouched(ctx, run.watch, "before the End-of-RIB in blue", grKeepBlueTable, grKeepContested, grKeepBGPOnly); err != nil {
		return err
	}
	for _, route := range grVRFRetained(grKeepBlueTable, grKeepBlueBGPGateway) {
		if err := route.check(); err != nil {
			return err
		}
	}
	if err := grKeepRequireHold(run.sshPort, grVRFBlue); err != nil {
		return err
	}
	if err := grDeferEndOfRIB(blue); err != nil {
		return err
	}
	return grVRFReleased(ctx, "after the End-of-RIB in blue", grKeepBlueTable, grKeepBlueOSPFGateway)
}

// grVRFReleased waits until OSPF holds the contested prefix of one table, and the
// prefix that BGP alone had is gone.
func grVRFReleased(ctx context.Context, stage string, table int, gateway string) error {
	if err := grKeepAwait(ctx, stage, grKeepRoute{table, grKeepContested, gateway, grKeepOSPFPriority}); err != nil {
		return err
	}
	return grKeepAwaitGone(ctx, stage, table, grKeepBGPOnly)
}

// grVRFKept: the default instance ends its wait first. Its routes go, and those of
// blue stay.
func grVRFKept(ctx context.Context, run *grVRFRun) error {
	kept := &grKeepFlags{restarted: true, kept: true}
	main, err := run.connectMain(ctx, kept)
	if err != nil {
		return err
	}
	defer main.Close() //nolint:errcheck // owned socket, closed after every assertion
	blue, err := run.connectBlue(ctx, kept)
	if err != nil {
		return err
	}
	defer blue.Close() //nolint:errcheck // owned socket, closed after every assertion
	if err := run.awaitOSPF(ctx); err != nil {
		return err
	}
	if err := grKeepAwaitOffer(ctx, run.sshPort, ""); err != nil {
		return err
	}
	if err := grKeepUntouched(ctx, run.watch, "before the End-of-RIB", grKeepMainTable, grKeepContested, grKeepBGPOnly); err != nil {
		return err
	}
	if err := grKeepRequireHold(run.sshPort, ""); err != nil {
		return err
	}
	if err := grDeferEndOfRIB(main); err != nil {
		return err
	}
	if err := grVRFReleased(ctx, "after the End-of-RIB in the default instance", grKeepMainTable, grKeepOSPFGateway); err != nil {
		return err
	}
	return run.blueKept(ctx, blue)
}

// grVRFRemade: Ze made the devices of blue and yellow again, so nothing of blue was
// kept, and neither was the redirect of green into yellow. What other protocols offer in
// blue and green is installed while the default instance and blue wait. A redirect that Ze
// kept by mistake would beat the static route of green for as long as they wait.
func grVRFRemade(ctx context.Context, run *grVRFRun) error {
	main, err := run.connectMain(ctx, &grKeepFlags{restarted: true, kept: true})
	if err != nil {
		return err
	}
	defer main.Close() //nolint:errcheck // owned socket, closed after every assertion
	blue, err := run.connectBlue(ctx, &grKeepFlags{restarted: true})
	if err != nil {
		return err
	}
	defer blue.Close() //nolint:errcheck // owned socket, closed after every assertion
	if err := grVRFYellowConnected(); err != nil {
		return err
	}
	if err := grKeepAwait(ctx, "a route that waits for no BGP route",
		grKeepRoute{grKeepBlueTable, grKeepContested, grKeepBlueOSPFGateway, grKeepOSPFPriority},
		grKeepRoute{grKeepGreenTable, grKeepYellowSubnet, "", grVRFStaticPriority}); err != nil {
		return err
	}
	if err := grKeepUntouched(ctx, run.watch, "before the End-of-RIB", grKeepMainTable, grKeepContested, grKeepBGPOnly); err != nil {
		return err
	}
	for _, instance := range []string{"", grVRFBlue} {
		if err := grKeepRequireHold(run.sshPort, instance); err != nil {
			return err
		}
	}
	return nil
}

// grVRFBlueAlone: no neighbor of the default instance has graceful restart, and none
// comes back. The default instance waits for nothing, and blue waits.
func grVRFBlueAlone(ctx context.Context, run *grVRFRun) error {
	blue, err := run.connectBlue(ctx, &grKeepFlags{restarted: true, kept: true})
	if err != nil {
		return err
	}
	defer blue.Close() //nolint:errcheck // owned socket, closed after every assertion
	if err := run.awaitOSPF(ctx); err != nil {
		return err
	}
	if err := grVRFReleased(ctx, "in the default instance, which waits for nothing", grKeepMainTable, grKeepOSPFGateway); err != nil {
		return err
	}
	return run.blueKept(ctx, blue)
}
