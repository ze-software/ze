//go:build linux

// Design: docs/architecture/fib/README.md -- the routes of the last run, until BGP selected its routes again
// Detail: gr_restart_over_igp_linux.go -- a restart of the default instance against OSPF and static
// Detail: gr_restart_vrf_linux.go -- a restart with BGP in a VRF
// Detail: gr_restart_stop_linux.go -- the stops that are no restart
// Related: register_gr_restart_kernel_linux.go -- the registrations
// Related: kernel_route_watch_linux.go -- the record of what the kernel did with each route
// Related: plugin_fixture_gr_restart_state_bit.go -- grBitRequestRestart, the planned restart
// Related: plugin_fixture_gr_restart_defers.go -- the BGP neighbor the fixture plays
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, forwarding state retained across a restart

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The three links between the router under test, in `<prefix>-z`, and its neighbors, in
// `<prefix>-n`. The second one is in the VRF blue of the router, and the third in the VRF
// yellow, which only one scenario configures. No neighbor speaks on the third.
const (
	grKeepMainLink       = "grz0"
	grKeepMainPeerLink   = "grn0"
	grKeepBlueLink       = "grz1"
	grKeepBluePeerLink   = "grn1"
	grKeepYellowLink     = "grz2"
	grKeepYellowPeerLink = "grn2"

	grKeepMainCIDR       = "192.0.2.254/24"
	grKeepMainPeerCIDR   = "192.0.2.1/24"
	grKeepBlueCIDR       = "198.51.100.1/24"
	grKeepBluePeerCIDR   = "198.51.100.2/24"
	grKeepYellowCIDR     = "203.0.113.1/24"
	grKeepYellowPeerCIDR = "203.0.113.2/24"
	// grKeepYellowSubnet is the connected prefix of yellow.
	grKeepYellowSubnet = "203.0.113.0/24"

	grKeepBlueAddress     = "198.51.100.1"
	grKeepBluePeerAddress = "198.51.100.2"
)

// What each protocol installs: the gateway names the protocol, and so does the
// priority, which is its distance.
const (
	grKeepOSPFGateway     = "192.0.2.1"
	grKeepBGPGateway      = "192.0.2.3"
	grKeepNewBGPGateway   = "192.0.2.6"
	grKeepBlueOSPFGateway = "198.51.100.2"
	grKeepBlueBGPGateway  = "198.51.100.3"

	grKeepBGPPriority  = 20
	grKeepOSPFPriority = 110
)

// The prefixes. Each scenario says which protocol offers them.
const (
	grKeepContested = "10.254.0.0/24" // BGP, and OSPF behind it
	grKeepOSPFOnly  = "10.254.1.0/24"
	grKeepBGPOnly   = "10.254.3.0/24" // BGP does not learn it again

	grKeepBlueTable   = 1001
	grKeepGreenTable  = 1002
	grKeepYellowTable = 1003
)

var (
	grKeepContestedNLRI = []byte{24, 10, 254, 0}
	grKeepBGPOnlyNLRI   = []byte{24, 10, 254, 3}

	// The AS_PATH of the neighbor in blue, AS 65003.
	grKeepBluePath       = []byte{2, 1, 0xfd, 0xeb}
	grKeepMainPath       = []byte{2, 1, 0xfd, 0xe9} // AS 65001
	grKeepBlueBGPNextHop = [4]byte{198, 51, 100, 3}
)

// grKeepLinkDriver is `plugin/gr-restart-links netns <prefix> run <argv...>`. It
// builds both namespaces and the three links, runs argv in `<prefix>-z` and removes the
// namespaces when argv exits. Its exit is that of argv.
func grKeepLinkDriver(ctx context.Context, args []string) error {
	plan, err := parseNetnsRunArgs(args)
	if err != nil {
		return err
	}
	if err := refuseLDPNeighborLinkOptions(plan); err != nil {
		return err
	}
	// The thread stays locked for the life of the process: a namespace switch is per
	// thread, and argv MUST be forked from this thread to inherit the namespace.
	runtime.LockOSThread()
	orig, err := netns.Get()
	if err != nil {
		return fmt.Errorf("get the current network namespace: %w", err)
	}
	defer orig.Close() //nolint:errcheck // best-effort close at exit
	router, err := createTestNetns(plan.prefix+ldpNeighborZeSuffix, orig)
	if err != nil {
		return err
	}
	defer router.remove()
	neighbors, err := createTestNetns(plan.prefix+ldpNeighborPeerSuffix, orig)
	if err != nil {
		return err
	}
	defer neighbors.remove()

	for _, link := range []struct{ near, far, nearCIDR, farCIDR string }{
		{grKeepMainLink, grKeepMainPeerLink, grKeepMainCIDR, grKeepMainPeerCIDR},
		{grKeepBlueLink, grKeepBluePeerLink, grKeepBlueCIDR, grKeepBluePeerCIDR},
		{grKeepYellowLink, grKeepYellowPeerLink, grKeepYellowCIDR, grKeepYellowPeerCIDR},
	} {
		pair := &netlink.Veth{Name: link.near, PeerName: link.far, PeerNamespace: netlink.NsFd(int(neighbors.ns))}
		if err := router.handle.LinkAdd(pair); err != nil {
			return fmt.Errorf("create %s/%s: %w", link.near, link.far, err)
		}
		if err := router.configureLink(link.near, ldpNeighborLinkMTU, link.nearCIDR); err != nil {
			return err
		}
		if err := neighbors.configureLink(link.far, ldpNeighborLinkMTU, link.farCIDR); err != nil {
			return err
		}
	}
	return runInNetns(ctx, plan, router, orig)
}

// grKeepOSPFNeighbor starts a second Ze in the namespace of the neighbors. It speaks
// OSPF on the first two links and announces prefixes, and it runs through every restart
// of the router under test. The caller MUST stop it.
func grKeepOSPFNeighbor(ctx context.Context, namespace, dir string, prefixes []string) (*extra1Daemon, error) {
	var config textbuf.Buffer
	config.Str(resolveRIRConfig(""))
	config.Str("interface { backend kernel;\n")
	grKeepWriteInterface(&config, grKeepMainPeerLink, grKeepMainPeerCIDR)
	grKeepWriteInterface(&config, grKeepBluePeerLink, grKeepBluePeerCIDR)
	config.Str("}\nstatic { table default {")
	for _, prefix := range prefixes {
		config.Str(" route ").Str(prefix).Str(" { blackhole { } }")
	}
	config.Str(" } }\nredistribute { destination ospf { import static { } } }\n")
	grKeepWriteOSPF(&config, "10.0.0.9", grKeepMainPeerLink, grKeepBluePeerLink)

	home := filepath.Join(dir, "ospf-neighbor")
	if err := os.Mkdir(home, 0o700); err != nil {
		return nil, err
	}
	var neighbor *extra1Daemon
	err := inNamedNetns(namespace, func() error {
		var startErr error
		neighbor, _, startErr = storageConsumerDaemon(ctx, home, config.String(), "neighbor.log")
		return startErr
	})
	if err != nil {
		neighbor.stop()
		return nil, fmt.Errorf("start the OSPF neighbor: %w", err)
	}
	return neighbor, nil
}

func grKeepWriteInterface(config *textbuf.Buffer, link, address string) {
	config.Str("ethernet ").Str(link).Str(" { unit 0 { ipv4 { address [ ").Str(address).Str(" ]; } } }\n")
}

func grKeepWriteOSPF(config *textbuf.Buffer, routerID string, links ...string) {
	config.Str("ospf { router-id ").Str(routerID).Str("; areas { area 0.0.0.0 { } } interfaces {\n")
	for _, link := range links {
		config.Str("interface ").Str(link).
			Str(" { area 0.0.0.0; network-type point-to-point; hello-interval 1; dead-interval 4; }\n")
	}
	config.Str("} }\n")
}

// grKeepPort is one more interface of the router under test.
type grKeepPort struct{ link, cidr string }

// grKeepPlacement says which of the two RIBs of the router under test run in a process
// of their own.
type grKeepPlacement struct{ bgpRIB, systemRIB bool }

// grKeepWriteBase writes everything of the router under test but its protocols. more
// holds the interfaces beside those of the default instance and of blue.
func grKeepWriteBase(config *textbuf.Buffer, forked grKeepPlacement, sweepDelay int, more ...grKeepPort) {
	process := func(separate bool) string {
		if separate {
			return " process separate;"
		}
		return ""
	}
	config.Str("system { authentication { user ").Str(resolveRIRUser).Str(" { password ").Quoted(extra1AdminHash).Str("; profile [ admin ]; } } }\n")
	config.Str("environment { ssh { enabled true; server main { ip 127.0.0.1; port 0; } } }\n")
	config.Str("bus {\nendpoint rib { internal rib;").Str(process(forked.systemRIB)).Str(" }\nendpoint gr { internal bgp-gr; }\n")
	config.Str("endpoint bgp-rib { internal bgp-rib;").Str(process(forked.bgpRIB)).Str(" }\n}\n")
	config.Str("connected { }\ninterface { backend kernel;\n")
	grKeepWriteInterface(config, grKeepMainLink, grKeepMainCIDR)
	grKeepWriteInterface(config, grKeepBlueLink, grKeepBlueCIDR)
	for _, port := range more {
		grKeepWriteInterface(config, port.link, port.cidr)
	}
	config.Str("}\nfib { kernel { flush-on-stop false; sweep-delay ").Int(int64(sweepDelay)).Str("; } }\n")
}

// grKeepNeighborBlock is one BGP neighbor of the router under test.
type grKeepNeighborBlock struct {
	name, local, remote string
	asn                 int
	gracefulRestart     bool
}

func (n *grKeepNeighborBlock) write(config *textbuf.Buffer, port string) {
	config.Str("peer ").Str(n.name).Str(" {\nconnection { local { ip ").Str(n.local).Str("; port ").Str(port).
		Str("; } remote { ip ").Str(n.remote).Str("; connect false; } }\n")
	config.Str("session { asn { local 65000; remote ").Int(int64(n.asn)).Str("; }\n")
	config.Str("family { ipv4/unicast { prefix { maximum 10000; } } }\ncapability { graceful-restart ")
	if n.gracefulRestart {
		config.Str("{ short-lived { restart-time 120; } }")
	} else {
		config.Str("disable;")
	}
	config.Str(" } }\nbehavior { group-updates disable; }\n}\n")
}

// grKeepWriteBGP writes one bgp block. deferral is longer than any test, so no timer
// ends a wait; false writes no update-delay.
func grKeepWriteBGP(config *textbuf.Buffer, port, routerID string, deferral bool, neighbors ...grKeepNeighborBlock) {
	config.Str("bgp { router-id ").Str(routerID).Str("; session { asn { local 65000; } }\n")
	if deferral {
		config.Str("update-delay { max-delay 600; }\n")
	}
	config.Str("filter { import { final accept; } export { final accept; } }\n")
	for i := range neighbors {
		neighbors[i].write(config, port)
	}
	config.Str("}\n")
}

// grKeepFlags is the Graceful Restart Capability in an OPEN of Ze.
type grKeepFlags struct {
	restarted bool // the Restart State bit
	kept      bool // the Forwarding State bit of IPv4 unicast
}

// grKeepSession brings up one session of a neighbor the fixture plays, and requires
// the flags of Ze's OPEN, nil for a neighbor with no graceful restart. namespace is
// empty for a neighbor in the namespace of the router. The caller MUST close the
// connection.
func grKeepSession(ctx context.Context, namespace, router, neighbor string, asn uint16, want *grKeepFlags) (net.Conn, error) {
	var conn net.Conn
	dial := func() error {
		var err error
		conn, err = dialRoleOpenProbe(ctx, router, neighbor)
		return err
	}
	var err error
	if namespace == "" {
		err = dial()
	} else {
		err = inNamedNetns(namespace, dial)
	}
	if err != nil {
		if conn != nil {
			err = errors.Join(err, conn.Close())
		}
		return nil, err
	}
	open, err := grDeferHandshake(conn, asn, want != nil)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("the session of %s: %w", neighbor, err), conn.Close())
	}
	if want == nil {
		return conn, nil
	}
	caps, err := capability.ParseFromOptionalParams(open.OptionalParams, open.ExtendedParams)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("parse the capabilities of ze's OPEN: %w", err), conn.Close())
	}
	if err := want.check(caps); err != nil {
		return nil, errors.Join(fmt.Errorf("the OPEN of ze to %s: %w", neighbor, err), conn.Close())
	}
	return conn, nil
}

func (f *grKeepFlags) check(caps []capability.Capability) error {
	for _, offered := range caps {
		restart, ok := offered.(*capability.GracefulRestart)
		if !ok {
			continue
		}
		if restart.RestartState != f.restarted {
			return fmt.Errorf("the Restart State bit is %t, want %t", restart.RestartState, f.restarted)
		}
		if len(restart.Families) != 1 {
			return fmt.Errorf("the capability names %d address families, want 1", len(restart.Families))
		}
		if restart.Families[0].ForwardingState != f.kept {
			return fmt.Errorf("the Forwarding State bit is %t, want %t", restart.Families[0].ForwardingState, f.kept)
		}
		return nil
	}
	return errors.New("no Graceful Restart Capability")
}

// grKeepRoute is what the kernel has to hold for a prefix: one route of Ze.
type grKeepRoute struct {
	table    int
	prefix   string
	gateway  string // empty for a discard route
	priority int
}

func (r *grKeepRoute) check() error {
	routes, err := zeV4RoutesIn(r.table, r.prefix)
	if err != nil {
		return err
	}
	if len(routes) != 1 {
		return fmt.Errorf("the kernel holds %d routes of ze for %s in table %d, want 1: %v", len(routes), r.prefix, r.table, routes)
	}
	gateway := ""
	if routes[0].Gw != nil {
		gateway = routes[0].Gw.String()
	}
	found := grKeepRoute{table: r.table, prefix: r.prefix, gateway: gateway, priority: routes[0].Priority}
	if found != *r {
		return fmt.Errorf("the kernel holds %s in table %d via %q priority %d, want %q priority %d",
			r.prefix, r.table, found.gateway, found.priority, r.gateway, r.priority)
	}
	return nil
}

// grKeepAwait waits until the kernel holds each of routes.
func grKeepAwait(ctx context.Context, stage string, routes ...grKeepRoute) error {
	for i := range routes {
		var last error
		if err := grDeferAwait(ctx, stage, func() (bool, error) {
			last = routes[i].check()
			return last == nil, nil
		}); err != nil {
			return fmt.Errorf("%w: %w", err, last)
		}
	}
	return nil
}

// grKeepAwaitGone waits until the kernel holds no route of Ze for the prefix.
func grKeepAwaitGone(ctx context.Context, stage string, table int, prefix string) error {
	return grDeferAwait(ctx, stage+": "+prefix+" out of the kernel", func() (bool, error) {
		routes, err := zeV4RoutesIn(table, prefix)
		return err == nil && len(routes) == 0, err
	})
}

// grKeepRemove deletes the routes of Ze for the prefix, if there are any, so that a
// route seen later was installed later.
func grKeepRemove(table int, prefix string) error {
	routes, err := zeV4RoutesIn(table, prefix)
	if err != nil {
		return err
	}
	for i := range routes {
		if err := netlink.RouteDel(&routes[i]); err != nil {
			return fmt.Errorf("delete %s from table %d: %w", prefix, table, err)
		}
	}
	return nil
}

// grKeepAwaitOffer waits until the system RIB holds the OSPF route of the contested
// prefix. instance is empty for the default one.
func grKeepAwaitOffer(ctx context.Context, sshPort, instance string) error {
	command := "show rib ospf"
	if instance != "" {
		command = "show network instance " + instance + " rib ospf"
	}
	return grDeferAwait(ctx, "the OSPF route of "+grKeepContested+" in the RIB", func() (bool, error) {
		rows, err := grDeferRoutes(sshPort, command+" | limit prefix "+grKeepContested)
		return len(rows) > 0, err
	})
}

// grKeepRequireHold requires that Ze still waits for the End-of-RIB of its neighbors.
func grKeepRequireHold(sshPort, instance string) error {
	command := "show bgp update-delay"
	if instance != "" {
		command = "show network instance " + instance + " bgp update-delay"
	}
	var status grDeferStatus
	if err := storageConsumerCLI(sshPort, command, &status); err != nil {
		return err
	}
	if !status.Holding {
		return fmt.Errorf("%s: the wait is over before the neighbor sent its End-of-RIB: %+v", command, status)
	}
	return nil
}

// grKeepUntouched requires that the kernel reported no change at all of the prefixes
// since the watch began. stage says until when.
func grKeepUntouched(ctx context.Context, watch *kernelRouteWatch, stage string, table int, prefixes ...string) error {
	if err := watch.fence(ctx, grKeepOSPFGateway); err != nil {
		return err
	}
	for _, prefix := range prefixes {
		changes, err := watch.changes(table, prefix)
		if err != nil {
			return err
		}
		if len(changes) != 0 {
			return fmt.Errorf("%s: the kernel changed the retained route of %s in table %d: %v", stage, prefix, table, changes)
		}
	}
	return nil
}

// grKeepScratch makes the directory of one scenario. The caller MUST remove it.
func grKeepScratch() (string, error) {
	dir, err := os.MkdirTemp(".", "gr-restart-kernel-")
	if err != nil {
		return "", err
	}
	return filepath.Abs(dir)
}

// grKeepStart starts the router under test over the database in dir.
func grKeepStart(ctx context.Context, dir, config, logName string) (*extra1Daemon, string, error) {
	return storageConsumerDaemonEnv(ctx, dir, config, logName, map[string]string{
		envLogBGPGR: logLevelInfo, "ze.log.fib": logLevelInfo,
	})
}

// grKeepVerdict prints the line the .ci file asks for.
func grKeepVerdict(parts ...string) error {
	var verdict textbuf.Buffer
	_, err := os.Stderr.WriteString(verdict.Str("OK: ").Str(strings.Join(parts, "")).Byte('\n').String())
	return err
}

// grKeepMainTable is the route table of the default instance.
const grKeepMainTable = unix.RT_TABLE_MAIN
