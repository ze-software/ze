// Design: docs/guide/graceful-restart.md -- Ze waits for its neighbors after a restart
// Related: register_gr_restart_defers.go -- the registration of both drivers of this file
// Related: plugin_fixture_gr_restart_state_bit.go -- grBitRequestRestart, the planned restart
// Related: plugin_fixture_end_of_rib_table.go -- endOfRIBAfterRestart, the start with a large table
// Related: storage_consumer_restart.go -- storageConsumerDaemon, one daemon over a kept database
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the deferral of route selection
package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// The prefixes of the scenario. Both neighbors announce the shared one, and
	// the path of the second is shorter.
	grDeferShared    = "10.254.0.0/24"
	grDeferOnlyFirst = "10.254.1.0/24"
	grDeferFence     = "10.254.2.0/24"

	// grDeferNextHops is the driver that makes the next hops of both resolvable.
	grDeferNextHops = "plugin/gr-restart-next-hops"

	grDeferNotReleased = "not-released"
	grDeferQuiesce     = "request quiesce"

	// What `request quiesce` says of a neighbor during the startup delay.
	grDeferHeld = "its initial routes wait for the startup delay"
)

var (
	// The same prefixes as NLRI.
	grDeferSharedNLRI    = []byte{24, 10, 254, 0}
	grDeferOnlyFirstNLRI = []byte{24, 10, 254, 1}
	grDeferFenceNLRI     = []byte{24, 10, 254, 2}

	// AS_PATH values, one AS_SEQUENCE of two-octet AS numbers: what each neighbor
	// sends, and what Ze (AS 65000) sends on.
	grDeferFirstPath        = []byte{2, 3, 0xfd, 0xe9, 0xfd, 0xe9, 0xfd, 0xe9}
	grDeferSecondPath       = []byte{2, 1, 0xfd, 0xea}
	grDeferFirstAdvertised  = []byte{2, 4, 0xfd, 0xe8, 0xfd, 0xe9, 0xfd, 0xe9, 0xfd, 0xe9}
	grDeferSecondAdvertised = []byte{2, 2, 0xfd, 0xe8, 0xfd, 0xea}

	// The next hop of the first neighbor, then that of the second.
	grDeferNextHopRoutes = []string{"192.0.2.1/32", "192.0.2.3/32"}
)

// grDeferStatus is what `show bgp update-delay` answers.
type grDeferStatus struct {
	Holding   bool   `json:"holding"`
	Released  bool   `json:"released"`
	Reason    string `json:"reason"`
	Default   bool   `json:"max-delay-default"`
	MaxDelay  int    `json:"max-delay-seconds"`
	Expected  int    `json:"expected-peers"`
	Held      int    `json:"peers-held"`
	Converged int    `json:"peers-converged"`
}

// grDeferRun is one daemon with its two neighbors. Both offer graceful restart
// and owe Ze an End-of-RIB.
type grDeferRun struct {
	sshPort       string
	first, second net.Conn
}

// grRestartDefers runs the shipped daemon three times over one database, with graceful
// restart on both neighbors and no update-delay. Its goal is to prove that only
// the starts after `request restart` wait for the End-of-RIB of both.
// Method: the first start is the control. It sends the route of one neighbor to
// the other while neither has sent an End-of-RIB. The second start is judged by
// endOfRIBAfterRestart: a large table comes before the End-of-RIB of Ze. In the third
// start Ze says that it waits, has selected nothing and has sent nothing once it holds
// the routes of the first neighbor. The better path comes before the End-of-RIB of the
// second one, which therefore never receives the worse path.
func grRestartDefers(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/gr-restart-defers-by-default <internal|forked> <port>")
	}
	placement, port := args[0], args[1]
	if placement != sysribPlacementInternal {
		if placement != sysribPlacementForked {
			return fmt.Errorf("unknown placement %q of bgp-rib: want internal or forked", placement)
		}
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return fmt.Errorf("invalid port %q: %w", port, err)
	}

	dir, err := os.MkdirTemp(".", "gr-restart-defers-")
	if err != nil {
		return err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture-owned scratch tree

	config := grDeferConfig(port, placement == sysribPlacementForked)
	run := func(logName string, scenario func(context.Context, *grDeferRun) error, end func(context.Context, *extra1Daemon, string) error) error {
		daemon, sshPort, err := storageConsumerDaemon(ctx, dir, config, logName)
		if err != nil {
			return err
		}
		defer daemon.stop()
		if err := grDeferWith(ctx, sshPort, port, scenario); err != nil {
			return fmt.Errorf("%w\n%s", err, daemon.contents())
		}
		if err := end(ctx, daemon, sshPort); err != nil {
			return fmt.Errorf("end the daemon: %w\n%s", err, daemon.contents())
		}
		return nil
	}
	if err := run("first-start.log", grDeferFirstStart, grBitRequestRestart); err != nil {
		return fmt.Errorf("the first start: %w", err)
	}
	if err := run("restart-table.log", endOfRIBAfterRestart, grBitRequestRestart); err != nil {
		return fmt.Errorf("the start with a table of %d prefixes after request restart: %w", eorTablePrefixes, err)
	}
	if err := run("restart.log", grDeferAfterRestart, grBitKill); err != nil {
		return fmt.Errorf("the start after request restart: %w", err)
	}
	var verdict textbuf.Buffer
	verdict.Str("OK: with ").Str(placement).Str(" bgp-rib, ze advertised at once at its first start, and after request restart nothing before both End-of-RIBs\n")
	_, err = os.Stderr.WriteString(verdict.String())
	return err
}

func grDeferConfig(port string, forked bool) string {
	var config textbuf.Buffer
	config.Str("system { authentication { user ").Str(resolveRIRUser).Str(" { password ").Quoted(extra1AdminHash).Str("; profile [ admin ]; } } }\n")
	config.Str("environment { ssh { enabled true; server main { ip 127.0.0.1; port 0; } } }\n")
	// Plugin rib answers `show rib` for the next hops, which no BGP route has.
	config.Str("bus {\nendpoint rib { internal rib; }\nendpoint gr { internal bgp-gr; }\nendpoint bgp-rib { internal bgp-rib; ")
	if forked {
		config.Str("process separate; ")
	}
	config.Str("}\nendpoint next-hops { external { run \"le test fixture ").Str(grDeferNextHops).Str("\"; } encoding json; }\n}\n")
	config.Str("bgp {\nfilter { import { final accept; } export { final accept; } }\n")
	for _, neighbor := range []struct {
		name, address string
		asn           int64
	}{
		{pipeFirst, roleIncomingSource, 65001},
		{irrPeerSecond, roleIncomingDest, 65002},
	} {
		config.Str("peer ").Str(neighbor.name).Str(" {\n")
		config.Str("connection { local { ip 127.0.0.1; port ").Str(port).Str("; } remote { ip ").Str(neighbor.address).Str("; connect false; } }\n")
		config.Str("session { asn { local 65000; remote ").Int(neighbor.asn).Str("; } router-id 1.2.3.4;\n")
		config.Str("family { ipv4/unicast { prefix { maximum 10000; } } }\n")
		config.Str("capability { graceful-restart { short-lived { restart-time 120; } } } }\n")
		config.Str("behavior { group-updates disable; }\n}\n")
	}
	return config.Str("}\n").String()
}

// grDeferWith brings both sessions up, runs scenario and closes them.
func grDeferWith(ctx context.Context, sshPort, port string, scenario func(context.Context, *grDeferRun) error) error {
	if err := grDeferAwait(ctx, "the next hops of both neighbors in the RIB", func() (bool, error) {
		for _, nextHop := range grDeferNextHopRoutes {
			routes, err := grDeferRoutes(sshPort, "show rib | limit prefix "+nextHop)
			if err != nil {
				return false, err
			}
			if len(routes) == 0 {
				return false, nil
			}
		}
		return true, nil
	}); err != nil {
		return err
	}
	first, err := grDeferConnect(ctx, port, roleIncomingSource, 65001)
	if err != nil {
		return fmt.Errorf("the session of the first neighbor: %w", err)
	}
	defer first.Close() //nolint:errcheck // owned socket, closed after every assertion
	second, err := grDeferConnect(ctx, port, roleIncomingDest, 65002)
	if err != nil {
		return fmt.Errorf("the session of the second neighbor: %w", err)
	}
	defer second.Close() //nolint:errcheck // owned socket, closed after every assertion
	return scenario(ctx, &grDeferRun{sshPort: sshPort, first: first, second: second})
}

// grDeferFirstStart is the control: neither neighbor sends an End-of-RIB, and the
// route of the first one reaches the second one all the same.
func grDeferFirstStart(_ context.Context, run *grDeferRun) error {
	status, err := run.status()
	if err != nil {
		return err
	}
	if status != (grDeferStatus{Reason: grDeferNotReleased}) {
		return fmt.Errorf("a first start with no update-delay has a hold: %+v", status)
	}
	if err := grDeferAnnounce(run.first, grDeferFirstPath, 1, grDeferSharedNLRI); err != nil {
		return err
	}
	if _, err := grDeferRead(run.second, grDeferSharedNLRI, grDeferFirstAdvertised); err != nil {
		return fmt.Errorf("the second neighbor never got the route of the first one: %w", err)
	}
	return nil
}

func grDeferAfterRestart(ctx context.Context, run *grDeferRun) error {
	if err := grDeferAnnounce(run.first, grDeferFirstPath, 1, grDeferSharedNLRI, grDeferOnlyFirstNLRI); err != nil {
		return err
	}
	if err := grDeferEndOfRIB(run.first); err != nil {
		return err
	}
	if err := grDeferNothingYet(ctx, run); err != nil {
		return err
	}

	// The better path, and then the marker that ends the wait.
	if err := grDeferAnnounce(run.second, grDeferSecondPath, 3, grDeferSharedNLRI); err != nil {
		return err
	}
	if err := grDeferEndOfRIB(run.second); err != nil {
		return err
	}
	if _, err := grDeferRead(run.first, grDeferSharedNLRI, grDeferSecondAdvertised); err != nil {
		return fmt.Errorf("the first neighbor never got the better path: %w", err)
	}
	status, err := run.status()
	if err != nil {
		return err
	}
	if status.Reason != "converged" {
		return fmt.Errorf("the hold did not end with the second End-of-RIB: %+v", status)
	}

	// What the release sent is on the wire before the fence is announced.
	if err := storageConsumerCLI(run.sshPort, grDeferQuiesce, nil); err != nil {
		return err
	}
	if err := grDeferAnnounce(run.first, grDeferFirstPath, 1, grDeferFenceNLRI); err != nil {
		return err
	}
	seen, err := grDeferRead(run.second, grDeferFenceNLRI, grDeferFirstAdvertised)
	if err != nil {
		return fmt.Errorf("the second neighbor never got the fence %s: %w", grDeferFence, err)
	}
	if seen[string(grDeferSharedNLRI)] {
		return fmt.Errorf("the second neighbor got the worse path of %s", grDeferShared)
	}
	if !seen[string(grDeferOnlyFirstNLRI)] {
		return fmt.Errorf("the second neighbor never got %s", grDeferOnlyFirst)
	}
	return nil
}

// grDeferNothingYet requires that Ze, which has every route of the first neighbor
// and its End-of-RIB, selected none of them and sent nothing to either neighbor.
func grDeferNothingYet(ctx context.Context, run *grDeferRun) error {
	var status grDeferStatus
	want := grDeferStatus{
		// refuse-by-default: guards grDeferAfterRestart -- the answer Ze has to give, compared and never reported as one
		Holding: true, Reason: grDeferNotReleased, Default: true, MaxDelay: 120, Expected: 2, Held: 2, Converged: 1,
	}
	if err := grDeferAwait(ctx, "the End-of-RIB of the first neighbor counted", func() (bool, error) {
		var err error
		status, err = run.status()
		return status == want, err
	}); err != nil {
		return fmt.Errorf("%w: show bgp update-delay answers %+v, want %+v", err, status, want)
	}
	const shared = "show rib | limit protocol bgp | limit prefix " + grDeferShared
	if err := grDeferAwait(ctx, "the route of the first neighbor stored", func() (bool, error) {
		peers, err := grDeferRoutes(run.sshPort, shared+" | received")
		return len(peers) == 1 && peers[0] == roleIncomingSource, err
	}); err != nil {
		return err
	}
	if err := grDeferHeldRefusal(storageConsumerCLI(run.sshPort, grDeferQuiesce, nil)); err != nil {
		return err
	}
	selected, err := grDeferRoutes(run.sshPort, shared+" | best")
	if err != nil {
		return err
	}
	if len(selected) != 0 {
		return fmt.Errorf("bgp-rib selected the path of %v before the second neighbor sent its End-of-RIB", selected)
	}
	for _, address := range []string{roleIncomingSource, roleIncomingDest} {
		if err := run.sentNothing(address); err != nil {
			return err
		}
	}
	return nil
}

// grDeferHeldRefusal requires that refusal, the answer of `request quiesce` during the
// startup delay, proves that bgp-rib is done with the routes that were queued for it.
//
// The quiesce cannot succeed there, because both neighbors owe their whole initial
// update. It asks every subsystem at the same time and names each one that is not done
// after ten seconds. So when it names bgp-peer-sync alone, plugin-event-delivery is done:
// each plugin applied the events that were queued for it when the quiesce began, and
// bgp-rib wrote what it had selected from them. The reactor counts an End-of-RIB before it
// queues the event, so this does not prove that bgp-rib has the End-of-RIB of the first
// neighbor.
func grDeferHeldRefusal(refusal error) error {
	if refusal == nil {
		return errors.New("request quiesce ended during the startup delay, although both neighbors wait for their initial routes")
	}
	_, answer, failed := strings.Cut(refusal.Error(), eorTableQuiesceFailed+": ")
	if !failed {
		return refusal
	}
	pending, reasons, _ := strings.Cut(answer, "\n")
	if pending != "bgp-peer-sync" {
		return fmt.Errorf("request quiesce names %q, want bgp-peer-sync alone: %w", pending, refusal)
	}
	for _, address := range []string{roleIncomingSource, roleIncomingDest} {
		if !strings.Contains(reasons, "peer "+address+": "+grDeferHeld) {
			return fmt.Errorf("request quiesce does not say of %s that %s: %w", address, grDeferHeld, refusal)
		}
	}
	return nil
}

func (run *grDeferRun) status() (grDeferStatus, error) {
	var status grDeferStatus
	err := storageConsumerCLI(run.sshPort, "show bgp update-delay", &status)
	return status, err
}

// sentNothing reads the counters Ze keeps of the session with one neighbor.
func (run *grDeferRun) sentNothing(address string) error {
	var answer any
	if err := storageConsumerCLI(run.sshPort, bgpPeerRowsCommand(address), &answer); err != nil {
		return err
	}
	rows, err := bgpPeerRowsOf(answer)
	if err != nil {
		return err
	}
	if len(rows) != 1 {
		return fmt.Errorf("show bgp peer has %d rows for %s, want 1", len(rows), address)
	}
	for _, counter := range []string{"updates-sent", columnEORSent} {
		value, present := rows[0][counter]
		if !present {
			return fmt.Errorf("the row of %s has no %s", address, counter)
		}
		if number07(value) != 0 {
			return fmt.Errorf("%s is %v for %s before the second End-of-RIB, want 0", counter, value, address)
		}
	}
	return nil
}

// grDeferAwait polls a state of the daemon. A read that fails ends the wait.
func grDeferAwait(ctx context.Context, what string, holds func() (bool, error)) error {
	const delay = 100 * time.Millisecond
	var readErr error
	reached := Poll(ctx, WaitAttempts(20, delay, 150), delay, func() bool {
		var done bool
		done, readErr = holds()
		return done || readErr != nil
	})
	if readErr != nil {
		return fmt.Errorf("%s: %w", what, readErr)
	}
	if !reached {
		return fmt.Errorf("%s: never reached", what)
	}
	return nil
}

// grDeferRoutes answers the peer of each route command shows, empty for a route
// that no peer sent.
func grDeferRoutes(sshPort, command string) ([]string, error) {
	var answer struct {
		Routes []struct {
			Attributes struct {
				Peer string `json:"peer"`
			} `json:"attributes"`
		} `json:"routes"`
	}
	if err := storageConsumerCLI(sshPort, command, &answer); err != nil {
		return nil, err
	}
	peers := make([]string, 0, len(answer.Routes))
	for i := range answer.Routes {
		peers = append(peers, answer.Routes[i].Attributes.Peer)
	}
	return peers, nil
}

// grDeferConnect opens a session on which the neighbor offers graceful restart for
// IPv4 unicast with the Restart State bit clear, so that Ze waits for its
// End-of-RIB. The caller MUST close the connection.
func grDeferConnect(ctx context.Context, port, address string, asn uint16) (net.Conn, error) {
	conn, err := dialRoleOpenProbe(ctx, "127.0.0.1:"+port, address)
	if err != nil {
		return nil, err
	}
	if _, err := grDeferHandshake(conn, asn, true); err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	return conn, nil
}

// grDeferHandshake brings the session on conn up for IPv4 unicast and answers the
// OPEN of Ze. gracefulRestart says whether the neighbor offers graceful restart, with
// the Restart State bit clear.
//
//nolint:unparam // gr_restart_kernel_linux.go reads the OPEN, which lint sees only on Linux
func grDeferHandshake(conn net.Conn, asn uint16, gracefulRestart bool) (*message.Open, error) {
	offered := []capability.Capability{&capability.Multiprotocol{AFI: 1, SAFI: 1}}
	if gracefulRestart {
		offered = append(offered, &capability.GracefulRestart{
			RestartTime: 120, Families: []capability.GracefulRestartFamily{{AFI: 1, SAFI: 1}},
		})
	}
	params, extended, err := capability.PackOptionalParams([]capability.OptionalParam{capability.CapabilitiesParam(offered)})
	if err != nil {
		return nil, err
	}
	open := &message.Open{
		Version: 4, MyAS: asn, HoldTime: 0, BGPIdentifier: grDeferIdentifier(conn, asn),
		OptionalParams: params, ExtendedParams: extended,
	}
	if _, err := conn.Write(message.PackTo(open, nil)); err != nil {
		return nil, err
	}
	answer, err := readBGPMessageOpen(conn)
	if err != nil {
		return nil, err
	}
	if err := delayOpenFixtureRead(conn, 4); err != nil { // the KEEPALIVE of Ze
		return nil, err
	}
	if _, err := conn.Write(message.PackTo(&message.Keepalive{}, nil)); err != nil {
		return nil, err
	}
	return answer, conn.SetDeadline(time.Time{})
}

// grDeferIdentifier answers a BGP Identifier of the neighbor on conn. The last octet of
// its address is in it, because two neighbors in one autonomous system need two
// identifiers (RFC 6286 Section 2.1).
func grDeferIdentifier(conn net.Conn, asn uint16) uint32 {
	identifier := 0x0a000000 | uint32(asn)
	local, ok := conn.LocalAddr().(*net.TCPAddr)
	if !ok {
		return identifier // A pipe of a unit test has one neighbor.
	}
	address := local.IP.To4()
	if address == nil {
		return identifier
	}
	return identifier | uint32(address[3])<<16
}

// grDeferAnnounce sends one UPDATE. lastOctet ends the next hop in 192.0.2.0/24.
func grDeferAnnounce(conn net.Conn, path []byte, lastOctet byte, prefixes ...[]byte) error {
	return grDeferAnnounceVia(conn, path, [4]byte{192, 0, 2, lastOctet}, prefixes...)
}

func grDeferAnnounceVia(conn net.Conn, path []byte, nextHop [4]byte, prefixes ...[]byte) error {
	attrs := make([]byte, 0, 7+len(path)+7)
	attrs = append(attrs, 0x40, 1, 1, 0, 0x40, 2, byte(len(path))) //nolint:gosec // both paths are a few octets
	attrs = append(attrs, path...)
	attrs = append(attrs, 0x40, 3, 4)
	attrs = append(attrs, nextHop[:]...)
	_, err := conn.Write(message.PackTo(&message.Update{PathAttributes: attrs, NLRI: bytes.Join(prefixes, nil)}, nil))
	return err
}

func grDeferEndOfRIB(conn net.Conn) error {
	_, err := conn.Write(message.PackTo(&message.Update{}, nil))
	return err
}

// grDeferRead reads UPDATEs until prefix is announced, and requires its AS_PATH.
// It answers every prefix that was announced up to and with that UPDATE. The
// sessions have no hold time, so Ze sends no KEEPALIVE on them.
func grDeferRead(conn net.Conn, prefix, path []byte) (map[string]bool, error) {
	seen := make(map[string]bool)
	for {
		update, err := atomicAggregatePolicyRead(conn)
		if err != nil {
			return seen, err
		}
		for rest := update.NLRI; len(rest) > 0; {
			size := 1 + (int(rest[0])+7)/8
			if size > len(rest) {
				return seen, fmt.Errorf("ze sent a truncated prefix: %x", update.NLRI)
			}
			seen[string(rest[:size])] = true
			rest = rest[size:]
		}
		if !seen[string(prefix)] {
			continue
		}
		_, _, sent, found := attribute.AttrFind(update.PathAttributes, attribute.AttrASPath)
		if !found {
			return seen, errors.New("ze sent an announcement with no AS_PATH")
		}
		if !bytes.Equal(sent, path) {
			return seen, fmt.Errorf("the AS_PATH of %x is %x, want %x", prefix, sent, path)
		}
		return seen, nil
	}
}

// grRestartNextHops is a plugin that installs a route to the next hop of each
// neighbor and stays connected, because its routes go with it. bgp-rib selects no
// route whose next hop does not resolve.
func grRestartNextHops(ctx context.Context, _ []string) error {
	reg := &sdk.Registration{Sends: []sdk.MessageSendDecl{{Message: busMsgSysRIBInst}}}
	if declared, err := answerQuery(reg); declared {
		return err
	}
	plugin, err := newObserver("gr-restart-next-hops")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // the run result carries the useful transport error
	plugin.OnAllPluginsReady(func() error {
		entries := make([]rpc.RouteInstallEntry, 0, len(grDeferNextHopRoutes))
		for _, prefix := range grDeferNextHopRoutes {
			entries = append(entries, rpc.RouteInstallEntry{
				TableID: networkinstance.DefaultTableID, Protocol: protocolStatic, Instance: 4724, AFI: 1, SAFI: 1,
				Prefix: prefix, Interface: "gr-defer0", RouteType: 1,
			})
		}
		return sysribInstall(ctx, plugin, entries...)
	})
	return plugin.Run(ctx, reg)
}
