// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- VPP FIB routing, restart, dump, and fault stub functional fixtures

package fixture

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	testpeer "github.com/ze-software/ze/internal/test/peer"
)

const (
	vppMsgRouteDump    = "ip_route_v2_dump"
	vppMsgNeighborDump = "ip_neighbor_dump"
	vppFieldPrefix     = "prefix"
	vppFieldRetval     = "retval"
	vppStubRoutePoll   = 100 * time.Millisecond
	vppRoutePrefix20   = "10.20.0.0/24"
	vppRoutePrefix21   = "10.21.0.0/24"
	vppRouteNextHop    = "10.0.0.1"
)

func vppRoutingBaseConfig(socket string, sshPort, bgpPort int) string {
	var tb textbuf.Buffer
	appendVPPEnvAndSSHHeader(&tb, sshPort)
	tb.Str("bus { endpoint bgp-rib { internal bgp-rib; } }\n").
		Str("bgp { peer peer1 { connection { remote { ip ").Str(addrLoopback).
		Str("; port ").Int(int64(bgpPort)).
		Str("; } local { ip ").Str(addrLoopback).
		Str("; accept false; } } session { asn { local 1; remote 1; } router-id 1.2.3.4; family { ipv4/unicast { prefix { maximum 10000; } } } capability { graceful-restart disable; } } behavior { group-updates disable; } } }\n").
		Str("vpp { enabled true; api-socket ").Str(socket).
		Str("; lcp { enabled false; } }\n").
		Str("connected {}\n").
		Str("interface { backend vpp; dummy vpp-route0 { unit 0 { ipv4 { address [ 10.0.0.2/24 ]; } } } }\n").
		Str("fib { vpp { } }\n")
	return tb.String()
}

func vppRouteEntryMatches(entry plugin16VPPEntry, prefix string, isAdd bool) bool {
	if entry.Message != vppMsgIPRouteAddDelV2 {
		return false
	}
	gotPrefix, _ := entry.Fields[vppFieldPrefix].(string)
	gotAdd, ok := vppBoolField(entry, vppFieldIsAdd)
	return ok && gotAdd == isAdd && gotPrefix == prefix
}

func vppWritePeerScript(path string, lines ...string) error {
	var tb textbuf.Buffer
	for _, line := range lines {
		tb.Str(line).Byte('\n')
	}
	return os.WriteFile(path, []byte(tb.String()), 0o600)
}

// vppFibWithdrawStubDriver proves an explicit peer route withdrawal triggered
// via option=update:value=withdraw-route:prefix=...:after-file=... removes the
// FIB route in the VPP stub (is_add: false) while keeping the BGP session up.
func vppFibWithdrawStubDriver(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: vpp/vpp-fib-withdraw <bgp-port> <ssh-port>, got %d args", len(args))
	}
	bgpPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid bgp port %q: %w", args[0], err)
	}
	sshPort, err := strconv.Atoi(args[1])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[1], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-fib-withdraw-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 60, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	trigger := filepath.Join(dir, "withdraw.trigger")
	peerScript := filepath.Join(dir, "peer.msg")
	if err := vppWritePeerScript(peerScript,
		"option=update:value=send-route:prefix="+vppRoutePrefix20+":next-hop="+vppRouteNextHop,
		"option=update:value=withdraw-route:prefix="+vppRoutePrefix20+":after-file="+trigger,
	); err != nil {
		return err
	}
	peer, err := startVPPPeer(ctx, bgpPort, peerScript, testpeer.ModeSink)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(peer, 2*time.Second)

	cliEnv, err := vppInitSSHCLI(ctx, dir, sshPort)
	if err != nil {
		return err
	}
	ze, err := startVPPZe(ctx, vppRoutingBaseConfig(socket, sshPort, bgpPort), vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:         dir,
		vppEnvXDGDataHome:    dir,
		envLogVPP:            logLevelInfo,
		envLogBGP:            logLevelInfo,
		envSSHPasswordDotted: valueTestPassword,
		envSSHUsername:       vppBatchingAdminUser,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if _, err := vppWaitEntryAfter(ctx, log, 0, 25, 150, "route add 10.20.0.0/24", func(e plugin16VPPEntry) bool {
		return vppRouteEntryMatches(e, vppRoutePrefix20, true)
	}); err != nil {
		return err
	}

	beforeWd, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	wdOffset := len(beforeWd)
	if err := os.WriteFile(trigger, []byte("withdraw\n"), 0o600); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, wdOffset, 25, 150, "route withdraw 10.20.0.0/24", func(e plugin16VPPEntry) bool {
		return vppRouteEntryMatches(e, vppRoutePrefix20, false)
	}); err != nil {
		return err
	}

	code, peerOut, peerErr, runErr := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", "show bgp peer | json")
	if runErr != nil {
		return fmt.Errorf("show bgp peer failed: %w: %s", runErr, peerErr)
	}
	if code != 0 {
		return fmt.Errorf("show bgp peer exited %d: %s", code, peerErr)
	}
	if !strings.Contains(strings.ToLower(peerOut), "established") {
		return fmt.Errorf("expected BGP peer to remain established after withdrawal: %s", peerOut)
	}

	stopFixtureProcess(ze, 3*time.Second)
	stopFixtureProcess(peer, 2*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: explicit withdraw-route removed 10.20.0.0/24 while keeping BGP session Established")
	return nil
}

// vppRestartStubDriver proves Ze reconnects after a VPP stub SIGKILL restart
// on the same socket path and programs new routes into the new stub instance.
func vppRestartStubDriver(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: vpp/vpp-restart <bgp-port-1> <bgp-port-2>, got %d args", len(args))
	}
	bgpPort1, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid bgp port 1 %q: %w", args[0], err)
	}
	bgpPort2, err := strconv.Atoi(args[1])
	if err != nil {
		return fmt.Errorf("invalid bgp port 2 %q: %w", args[1], err)
	}
	dir, socket, log1, err := vppWorkPaths("vpp-restart-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log1, 90, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	script1 := filepath.Join(dir, "peer1.msg")
	if err := vppWritePeerScript(script1,
		"option=update:value=send-route:prefix="+vppRoutePrefix20+":next-hop="+vppRouteNextHop,
	); err != nil {
		return err
	}
	peer1, err := startVPPPeer(ctx, bgpPort1, script1, testpeer.ModeSink)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(peer1, 2*time.Second)

	ze, err := startVPPZe(ctx, vppRoutingBaseConfig(socket, 0, bgpPort1), vppBundleZeEnv(bundle, map[string]string{
		envConfigDir: dir,
		envLogVPP:    logLevelInfo,
		envLogBGP:    logLevelInfo,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log1); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log1, 0, 20, 120, "stub1 route 10.20.0.0/24", func(e plugin16VPPEntry) bool {
		return vppRouteEntryMatches(e, vppRoutePrefix20, true)
	}); err != nil {
		return err
	}

	reconnectOffset := len(ze.output.String())

	// Simulate abrupt VPP crash while holding the next launch so Ze restarts
	// stub #2 with a fresh log path on the same socket.
	bundle.stopRunningStub(true)
	if err := assertNoUnhandledVPPStub(log1); err != nil {
		return err
	}

	log2 := filepath.Join(dir, "vpp-requests-2.jsonl")
	if err := bundle.setLogAndArgs(log2); err != nil {
		return err
	}
	if err := bundle.releaseHold(); err != nil {
		return err
	}

	if _, err := vppWaitEntryAfter(ctx, log2, 0, 25, 150, "stub2 reconnect sockclnt_create", func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgConnect
	}); err != nil {
		return err
	}
	if !Poll(ctx, WaitAttempts(25, vppStubRoutePoll, 150), vppStubRoutePoll, func() bool {
		out := ze.output.String()
		return len(out) > reconnectOffset && strings.Contains(out[reconnectOffset:], "GoVPP connected")
	}) {
		return fmt.Errorf("ze did not log GoVPP connected after VPP restart")
	}

	script2 := filepath.Join(dir, "peer2.msg")
	if err := vppWritePeerScript(script2,
		"option=update:value=send-route:prefix="+vppRoutePrefix21+":next-hop="+vppRouteNextHop,
	); err != nil {
		return err
	}
	peer2, err := startVPPPeer(ctx, bgpPort2, script2, testpeer.ModeSink)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(peer2, 2*time.Second)

	if err := vppReloadConfig(ctx, ze, dir, vppRoutingBaseConfig(socket, 0, bgpPort2), false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log2, 0, 25, 150, "stub2 route 10.21.0.0/24", func(e plugin16VPPEntry) bool {
		return vppRouteEntryMatches(e, vppRoutePrefix21, true)
	}); err != nil {
		return err
	}

	stopFixtureProcess(ze, 3*time.Second)
	stopFixtureProcess(peer1, 2*time.Second)
	stopFixtureProcess(peer2, 2*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log2); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: Ze reconnected after VPP SIGKILL and programmed new BGP route into stub #2")
	return nil
}

// vppRouteDumpStubDriver proves `show route`, `show fib vpp`, and
// `show neighbor` read real stateful tables from the VPP stub via dump APIs.
func vppRouteDumpStubDriver(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: vpp/vpp-route-dump <bgp-port> <ssh-port>, got %d args", len(args))
	}
	bgpPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid bgp port %q: %w", args[0], err)
	}
	sshPort, err := strconv.Atoi(args[1])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[1], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-route-dump-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 60, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	trigger := filepath.Join(dir, "withdraw.trigger")
	peerScript := filepath.Join(dir, "peer.msg")
	if err := vppWritePeerScript(peerScript,
		"option=update:value=send-route:prefix="+vppRoutePrefix20+":next-hop="+vppRouteNextHop,
		"option=update:value=withdraw-route:prefix="+vppRoutePrefix20+":after-file="+trigger,
	); err != nil {
		return err
	}
	peer, err := startVPPPeer(ctx, bgpPort, peerScript, testpeer.ModeSink)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(peer, 2*time.Second)

	cliEnv, err := vppInitSSHCLI(ctx, dir, sshPort)
	if err != nil {
		return err
	}
	ze, err := startVPPZe(ctx, vppRoutingBaseConfig(socket, sshPort, bgpPort), vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:         dir,
		vppEnvXDGDataHome:    dir,
		envLogVPP:            logLevelInfo,
		envLogBGP:            logLevelInfo,
		envSSHPasswordDotted: valueTestPassword,
		envSSHUsername:       vppBatchingAdminUser,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "route add 10.20.0.0/24", func(e plugin16VPPEntry) bool {
		return vppRouteEntryMatches(e, vppRoutePrefix20, true)
	}); err != nil {
		return err
	}

	var routeOut string
	if !Poll(ctx, WaitAttempts(20, vppStubRoutePoll, 120), vppStubRoutePoll, func() bool {
		code, stdout, _, callErr := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", "show route | json")
		if callErr != nil {
			return false
		}
		if code != 0 {
			return false
		}
		routeOut = stdout
		return strings.Contains(stdout, vppRoutePrefix20)
	}) {
		return fmt.Errorf("show route never reported %s: %s", vppRoutePrefix20, routeOut)
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 10, 50, vppMsgRouteDump, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgRouteDump
	}); err != nil {
		return err
	}

	code, fibOut, fibErr, runErr := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", "show fib vpp | json")
	if runErr != nil {
		return fmt.Errorf("show fib vpp failed: %w: %s", runErr, fibErr)
	}
	if code != 0 {
		return fmt.Errorf("show fib vpp exited %d: %s", code, fibErr)
	}
	if !strings.Contains(fibOut, vppRoutePrefix20) {
		return fmt.Errorf("show fib vpp missing %s: %s", vppRoutePrefix20, fibOut)
	}

	code, _, neighErr, runErr := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", "show neighbor | json")
	if runErr != nil {
		return fmt.Errorf("show neighbor failed: %w: %s", runErr, neighErr)
	}
	if code != 0 {
		return fmt.Errorf("show neighbor exited %d: %s", code, neighErr)
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 10, 50, vppMsgNeighborDump, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgNeighborDump
	}); err != nil {
		return err
	}

	// Trigger withdrawal and assert show route drops 10.20.0.0/24 cleanly.
	if err := os.WriteFile(trigger, []byte("withdraw\n"), 0o600); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "route del 10.20.0.0/24", func(e plugin16VPPEntry) bool {
		return vppRouteEntryMatches(e, vppRoutePrefix20, false)
	}); err != nil {
		return err
	}
	if !Poll(ctx, WaitAttempts(20, vppStubRoutePoll, 120), vppStubRoutePoll, func() bool {
		code, stdout, _, callErr := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", "show route | json")
		if callErr != nil {
			return false
		}
		if code != 0 {
			return false
		}
		routeOut = stdout
		return !strings.Contains(stdout, vppRoutePrefix20)
	}) {
		return fmt.Errorf("show route still contains withdrawn prefix %s: %s", vppRoutePrefix20, routeOut)
	}

	stopFixtureProcess(ze, 3*time.Second)
	stopFixtureProcess(peer, 2*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: show route, show fib vpp, show neighbor, and withdrawal cleanup verified with zero unhandled")
	return nil
}

// vppFaultInjectionStubDriver proves --inject ip_route_add_del_v2:retval=-1:after=1
// passes the first route, refuses the second with retval=-1, and leaves Ze responsive.
func vppFaultInjectionStubDriver(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: vpp/vpp-fault-injection <bgp-port> <ssh-port>, got %d args", len(args))
	}
	bgpPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid bgp port %q: %w", args[0], err)
	}
	sshPort, err := strconv.Atoi(args[1])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[1], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-fault-inject-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 60, true, "--inject", vppMsgIPRouteAddDelV2+":retval=-1:after=1")
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	peerScript := filepath.Join(dir, "peer.msg")
	if err := vppWritePeerScript(peerScript,
		"option=update:value=send-route:prefix="+vppRoutePrefix20+":next-hop="+vppRouteNextHop,
		"option=update:value=send-route:prefix="+vppRoutePrefix21+":next-hop="+vppRouteNextHop,
	); err != nil {
		return err
	}
	peer, err := startVPPPeer(ctx, bgpPort, peerScript, testpeer.ModeSink)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(peer, 2*time.Second)

	cliEnv, err := vppInitSSHCLI(ctx, dir, sshPort)
	if err != nil {
		return err
	}
	ze, err := startVPPZe(ctx, vppRoutingBaseConfig(socket, sshPort, bgpPort), vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:         dir,
		vppEnvXDGDataHome:    dir,
		envLogVPP:            logLevelInfo,
		envLogBGP:            logLevelInfo,
		envSSHPasswordDotted: valueTestPassword,
		envSSHUsername:       vppBatchingAdminUser,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "first accepted route", func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgIPRouteAddDelV2 {
			return false
		}
		isAdd, ok := vppBoolField(e, vppFieldIsAdd)
		refused, _ := vppBoolField(e, vppFieldRefused)
		return ok && isAdd && !refused
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "second refused route", func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgIPRouteAddDelV2 {
			return false
		}
		refused, ok := vppBoolField(e, vppFieldRefused)
		retval, rvOK := vppNumberField(e, vppFieldRetval)
		return ok && refused && rvOK && retval == -1
	}); err != nil {
		return err
	}

	code, _, verErr, runErr := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", "show version | json")
	if runErr != nil {
		return fmt.Errorf("ze became unresponsive after VPP fault injection: %w: %s", runErr, verErr)
	}
	if code != 0 {
		return fmt.Errorf("ze show version exited %d after VPP fault injection: %s", code, verErr)
	}

	stopFixtureProcess(ze, 3*time.Second)
	stopFixtureProcess(peer, 2*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: fault injection accepted 1st route, refused 2nd with retval=-1, and kept Ze responsive")
	return nil
}
