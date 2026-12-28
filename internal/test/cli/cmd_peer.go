// Design: docs/architecture/testing/ci-format.md — test runner CLI

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/test/commandflag"
	"github.com/ze-software/ze/internal/test/peer"
)

var errModeInjectRequiresInjectPrefixInject = errors.New("--mode inject requires --inject-prefix, --inject-count (>0), --inject-nexthop, --inject-asn (>0)")

var _ = env.MustRegister(env.EnvEntry{
	Key:         "ze.test.bgp.port",
	Type:        "int",
	Default:     "179",
	Description: "BGP TCP port used by le test peer and the le test runner (test infrastructure)",
	Private:     true,
})

// CmdPeer is the harness command `le test peer`, registered by
// internal/le/test/peer. It answers the process exit code.
func CmdPeer(args []string) int {
	config, status := zeTestParsePeerFlags(args)
	if config == nil {
		return status
	}

	switch config.Mode {
	case peer.ModeSink:
		fmt.Fprintf(os.Stdout, "\nsink mode - send us whatever, we can take it! :p\n\n") //nolint:errcheck // output
	case peer.ModeEcho:
		fmt.Fprintf(os.Stdout, "\necho mode - send us whatever, we can parrot it! :p\n\n") //nolint:errcheck // output
	case peer.ModeCheck:
		if len(config.Expect) == 0 {
			fmt.Fprintln(os.Stderr, "no test data available to test against")
			return 1
		}
	case peer.ModeInject:
		fmt.Fprintf(os.Stdout, "\ninject mode - %d prefixes from %s via %s (AS %d)\n\n", //nolint:errcheck // output
			config.Inject.Count, config.Inject.Prefix, config.Inject.NextHop, config.Inject.ASN)
	default:
		panic("BUG: unknown parsed peer mode")
	}

	ctx, cancel := context.WithCancel(context.Background())

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	go func() {
		<-sigCh
		cancel()
	}()

	p, err := peer.New(config)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create peer: %v\n", err)
		return 1
	}
	result := p.Run(ctx)
	cancel()

	fmt.Fprintln(os.Stdout) //nolint:errcheck // terminal output

	if result.Error != nil {
		fmt.Fprintf(os.Stderr, "failed: %v\n", result.Error)
		return 1
	}

	if !result.Success {
		fmt.Fprintln(os.Stderr, "failed")
		return 1
	}

	fmt.Fprintln(os.Stdout, "successful") //nolint:errcheck // terminal output
	return 0
}

// zeTestParsePeerFlags returns a runnable configuration or the final command status.
func zeTestParsePeerFlags(args []string) (*peer.Config, int) {
	if len(args) > 0 && isHelpArg(args[0]) {
		zeTestPrintPeerUsage()
		return nil, 0
	}

	port := env.GetInt("ze.test.bgp.port", 179)

	config := &peer.Config{Output: os.Stdout}

	var view bool
	var mode string
	var ttl uint
	var injectPrefix, injectNextHop string
	var injectCount int
	var injectASN uint
	var openASN uint64
	var injectDwell time.Duration
	var injectPerUpdate int
	var injectVaryAttrs bool

	fs := flag.NewFlagSet("peer", flag.ContinueOnError)
	fs.IntVar(&config.Port, "port", port, "port to bind to")
	fs.StringVar(&config.BindAddr, "bind", "", "bind address (default 127.0.0.1, or ::1 with -ipv6)")
	fs.StringVar(&config.Dial, "dial", "", "dial host:port instead of listening (active BGP role)")
	fs.Uint64Var(&openASN, "asn", 0, "AS ze-peer opens with, in both RFC 6793 carriers (0 = mirror ze's own)")
	fs.StringVar(&mode, "mode", "check", "operation mode: check, sink, echo, inject")
	fs.BoolVar(&config.IPv6, "ipv6", false, "bind using IPv6")
	fs.UintVar(&ttl, "ttl", 0, "outgoing TTL / hop limit on the listen socket (255 = RFC 5082 GTSM peer)")
	fs.BoolVar(&config.Decode, "decode", false, "decode messages to human-readable format")
	fs.BoolVar(&view, "view", false, "show expected packets and exit")
	fs.StringVar(&injectPrefix, "inject-prefix", "", "inject: base prefix (e.g. 10.0.0.0/24 or 2001:db8::/48)")
	fs.IntVar(&injectCount, "inject-count", 0, "inject: number of sequential prefixes to emit")
	fs.StringVar(&injectNextHop, "inject-nexthop", "", "inject: next-hop address (family must match --inject-prefix)")
	fs.UintVar(&injectASN, "inject-asn", 0, "inject: AS a --dial OPEN carries; the AS_PATH carries the sent OPEN's AS on an external session and is empty on an internal one")
	fs.DurationVar(&injectDwell, "inject-dwell", 0, "inject: hold session this long after last byte (0 = until SIGTERM)")
	fs.IntVar(&injectPerUpdate, "inject-per-update", 0, "inject: most prefixes one UPDATE carries (0 = fill each message)")
	fs.BoolVar(&injectVaryAttrs, "inject-vary-attrs", false, "inject: give every UPDATE its own MED and COMMUNITIES")

	fs.Usage = zeTestPrintPeerUsage

	if err := commandflag.Parse(fs, args); err != nil {
		return nil, err.ExitCode()
	}

	// Reject out of range rather than truncating: --ttl 256 silently becoming 0
	// would leave a test that asked to be a GTSM peer running without the option
	// and failing far from its cause.
	if ttl > 255 {
		fmt.Fprintf(os.Stderr, "error: --ttl %d out of range 0..255\n", ttl)
		return nil, 1
	}
	config.TTL = uint8(ttl)

	// Refused rather than truncated, for the same reason: an AS outside the RFC
	// 6793 Section 3 range would open the session under an AS nobody asked for.
	if openASN > 4294967295 {
		fmt.Fprintf(os.Stderr, "error: --asn %d out of range 1..4294967295\n", openASN)
		return nil, 1
	}
	if openASN > 0 {
		config.OpenAS = append(config.OpenAS, peer.OpenASBinding{AS: uint32(openASN)})
	}

	var valid bool
	config.Mode, valid = peer.ParseMode(mode)
	if !valid {
		fmt.Fprintf(os.Stderr, "warning: unknown mode %q, using %q\n", mode, config.Mode)
	}

	if config.Mode == peer.ModeInject {
		spec, err := zeTestBuildInjectSpec(injectPrefix, injectCount, injectNextHop, injectASN, injectDwell)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return nil, 1
		}
		// Refused rather than read as 0: a negative cap would silently pack
		// every message, the input a per-UPDATE profile exists to avoid.
		if injectPerUpdate < 0 {
			fmt.Fprintln(os.Stderr, "error: --inject-per-update", injectPerUpdate, "must be >= 0")
			return nil, 1
		}
		spec.PerUpdate = injectPerUpdate
		spec.VaryAttrs = injectVaryAttrs
		config.Inject = spec
	}

	if fs.NArg() > 0 {
		expect, fileConfig, err := peer.LoadExpectFile(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "cannot load check file: %v\n", err)
			return nil, 1
		}
		config.Expect = expect
		zeTestMergePeerFileConfig(config, fileConfig)
	}

	if view {
		fmt.Fprintln(os.Stdout, "\nrules:") //nolint:errcheck // terminal output
		for i, rule := range config.Expect {
			fmt.Fprintf(os.Stdout, "       %02d  %s\n", i+1, rule) //nolint:errcheck // output
		}
		return nil, 0
	}

	return config, 0
}

// zeTestMergePeerFileConfig folds the options parsed from a .ci peer block into
// the config built from the command line. Command-line values win only where a
// flag can express the same setting (BindAddr); everything else is file-only,
// so the file value is taken whenever it is set.
//
// EVERY field peer.parseOptionConfig can set must be folded here. A field left
// out is parsed, accepted without complaint, and then silently dropped: the
// .ci declares an option that does nothing, which is the worst failure shape
// because the test still runs and still passes for the wrong reason.
// option=await_eor was dropped this way, so every conn_map test that opted into
// waiting for ze's End-of-RIB before sending in fact never waited, and
// test/plugin/rfc7606-relay-one-field.ci failed intermittently at exactly the
// race the option exists to close. TestPeerFileConfigMergeIsComplete pins the
// rule mechanically; add the field there when you add it here.
func zeTestMergePeerFileConfig(config, fileConfig *peer.Config) {
	if fileConfig.IPv6 {
		config.IPv6 = true
	}
	if fileConfig.SendUnknownCapability {
		config.SendUnknownCapability = true
	}
	if fileConfig.SendDefaultRoute {
		config.SendDefaultRoute = true
	}
	if len(fileConfig.SendRoutes) > 0 {
		config.SendRoutes = append(config.SendRoutes, fileConfig.SendRoutes...)
	}
	if len(fileConfig.WithdrawRoutes) > 0 {
		config.WithdrawRoutes = append(config.WithdrawRoutes, fileConfig.WithdrawRoutes...)
	}
	if len(fileConfig.SendBulk) > 0 {
		config.SendBulk = append(config.SendBulk, fileConfig.SendBulk...)
	}
	if fileConfig.InspectOpenMessage {
		config.InspectOpenMessage = true
	}
	if fileConfig.SendUnknownMessage {
		config.SendUnknownMessage = true
	}
	// The file REPLACES the flag rather than joining it. Both are unkeyed, so
	// appending would leave two declarations for one session and let their order
	// decide which reaches the wire.
	if len(fileConfig.OpenAS) > 0 {
		config.OpenAS = fileConfig.OpenAS
	}
	if fileConfig.TCPConnections > 0 {
		config.TCPConnections = fileConfig.TCPConnections
	}
	if fileConfig.Linger {
		config.Linger = true
	}
	if fileConfig.Repeats {
		config.Repeats = true
	}
	if fileConfig.RemoteClose {
		config.RemoteClose = true
	}
	if fileConfig.Silent {
		config.Silent = true
	}
	// option=stop-reading. Dropped here, the peer read connection 1 to the end
	// of its script and closed it itself, so ze dialed again on its retry timer
	// and test/plugin/session-peer-stops-reading.ci passed against a daemon that
	// never dropped the session.
	if fileConfig.StopReading != nil {
		config.StopReading = fileConfig.StopReading
	}
	if fileConfig.EstablishedFile != "" {
		config.EstablishedFile = fileConfig.EstablishedFile
	}
	if fileConfig.AwaitFile != "" {
		config.AwaitFile = fileConfig.AwaitFile
	}
	// The bound of that wait (option=await-file:timeout=). Dropped here, a
	// declared timeout=240s fell back to the 15s default and an interop
	// injector gave up before its release file was written.
	if fileConfig.AwaitFileBound > 0 {
		config.AwaitFileBound = fileConfig.AwaitFileBound
	}
	if len(fileConfig.CapabilityOverrides) > 0 {
		config.CapabilityOverrides = fileConfig.CapabilityOverrides
	}
	if fileConfig.RouterID != nil {
		config.RouterID = fileConfig.RouterID
	}
	if fileConfig.BindAddr != "" && config.BindAddr == "" {
		config.BindAddr = fileConfig.BindAddr
	}
	if fileConfig.ConnMap != "" {
		config.ConnMap = fileConfig.ConnMap
	}
	if fileConfig.AwaitEOR {
		config.AwaitEOR = true
	}
	// The four sender facts of the OPEN. Each REPLACES rather than joins: a
	// second Hold Time, a second Restart Time or a second Max Paths for one
	// family would be two answers to one question, and the file is the only
	// place either can be stated.
	if fileConfig.HoldTime != nil {
		config.HoldTime = fileConfig.HoldTime
	}
	if fileConfig.GracefulRestart != nil {
		config.GracefulRestart = fileConfig.GracefulRestart
	}
	if fileConfig.LLGR != nil {
		config.LLGR = fileConfig.LLGR
	}
	if len(fileConfig.PathsLimit) > 0 {
		config.PathsLimit = fileConfig.PathsLimit
	}
}

func zeTestBuildInjectSpec(prefixStr string, count int, nextHopStr string, asn uint, dwell time.Duration) (*peer.InjectSpec, error) {
	if prefixStr == "" || nextHopStr == "" || count <= 0 || asn == 0 {
		return nil, errModeInjectRequiresInjectPrefixInject
	}
	prefix, err := netip.ParsePrefix(prefixStr)
	if err != nil {
		return nil, fmt.Errorf("invalid --inject-prefix %q: %w", prefixStr, err)
	}
	nh, err := netip.ParseAddr(nextHopStr)
	if err != nil {
		return nil, fmt.Errorf("invalid --inject-nexthop %q: %w", nextHopStr, err)
	}
	if asn > (1<<32)-1 {
		return nil, fmt.Errorf("--inject-asn %d exceeds 32 bits", asn)
	}
	return &peer.InjectSpec{
		Prefix:   prefix,
		Count:    count,
		NextHop:  nh,
		ASN:      uint32(asn), //nolint:gosec // bounds checked above
		EndOfRIB: true,
		Dwell:    dwell,
	}, nil
}

func zeTestPrintPeerUsage() {
	fmt.Fprintf(os.Stderr, `Usage: le test peer [options] [expect-file]

BGP test peer for validating BGP implementations.

Modes:
  --mode check    Validate messages against expect-file (default)
  --mode sink     Accept any messages, reply keepalive
  --mode echo     Accept any messages, echo them back
  --mode inject   Stream a bulk UPDATE image after OPEN (stress tests)

Options:
  --port N           Port to bind (default: 179, or ze_test_bgp_port env)
  --asn N            AS ze-peer opens with, in both RFC 6793 carriers
  --ipv6             Bind using IPv6
  --decode           Decode messages to human-readable format
  --view             Show expected packets and exit

Inject options (required when --mode inject, unless marked optional):
  --inject-prefix P  Base prefix, e.g. 10.0.0.0/24 or 2001:db8::/48
  --inject-count N   Number of sequential prefixes to emit
  --inject-nexthop A Next-hop address (family must match --inject-prefix)
  --inject-asn N     AS a --dial OPEN carries. The AS_PATH is one AS_SEQUENCE
                     of the sent OPEN's AS on an external session, and empty
                     on an internal one (RFC 4271 Section 5.1.2).
  --inject-dwell D   Hold the session open this long after the last byte
                     is written (default: until SIGTERM).
  --inject-per-update N
                     Most prefixes one UPDATE carries (default 0: fill
                     each message to the size limit). Optional.
  --inject-vary-attrs
                     Give every UPDATE a MED and a COMMUNITIES attribute
                     derived from its message index, so no two UPDATEs
                     share an attribute set. Optional.
  --dial H:P         Act as the active BGP role: dial H:P instead of
                     listening, for a daemon that only ACCEPTS (a dynamic
                     peer group, or any passive peer). With --mode inject,
                     sends OPEN first with minimal capabilities (one MP-BGP
                     family inferred from --inject-prefix, plus 4-byte ASN).
                     In the default check mode it runs the ordinary .ci
                     expect/action script over the dialed connection.

Examples:
  le test peer --mode sink --port 1790
  le test peer --mode echo --port 1790
  le test peer --port 1790 test/encode/basic.msg
  le test peer --view test/encode/basic.msg
  le test peer --mode inject --port 1790 \
      --inject-prefix 10.0.0.0/24 --inject-count 1000000 \
      --inject-nexthop 172.31.0.3 --inject-asn 65100
  le test peer --mode inject --dial 172.31.0.2:179 \
      --inject-prefix 10.0.0.0/24 --inject-count 1000000 \
      --inject-nexthop 172.31.0.3 --inject-asn 65100 --inject-dwell 60s
`)
}
