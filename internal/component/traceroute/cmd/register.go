// Overview: doc.go -- package doc + schema import
//
// register.go wires the traceroute module into ze's two registries from init():
//   - the plugin server RPC registry, for the daemon-side show/probe-round/
//     monitor/resolve traceroute handlers, and
//   - the local command registry, for offline `show traceroute` and
//     `monitor traceroute`.
//
// The module is reached by the daemon through internal/le/plugin/imports/pluginimports.go
// rpcDirs (internal/component/traceroute/cmd) and by the `ze` binary through
// plugin/all.

package cmd

import (
	"context"
	"os"
	"os/signal"

	"github.com/ze-software/ze/internal/component/command"

	"github.com/ze-software/ze/internal/component/command/registry"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-traceroute:show-traceroute", Handler: handleTraceroute},
		plugindispatch.RPCRegistration{WireMethod: "ze-traceroute:show-probe-round", Handler: handleProbeRound},
		plugindispatch.RPCRegistration{WireMethod: "ze-traceroute:monitor-traceroute", Handler: handleMonitorTraceroute},
		plugindispatch.RPCRegistration{WireMethod: "ze-traceroute:resolve-traceroute", Handler: handleResolveTraceroute},
	)
	// The streaming route of `monitor traceroute` (`ze cli -c`, SSH exec). The
	// TUI opens the traceroute view first, and `ze monitor traceroute` runs
	// monitorTracerouteLocal.
	plugindispatch.RegisterStreamingHandler("monitor traceroute", plugindispatch.OneShotSample, streamMonitorTraceroute)

	// Display metadata for `show traceroute`, `show probe-round`, and column
	// order for `monitor traceroute` (which already declares ShapeTab and
	// AddressFields("addr") in internal/component/cli/register_view_traceroute.go).
	command.RegisterShape([]string{showTraceroutePath, showProbeRoundPath}, command.ShapeTab)
	command.RegisterColumns([]string{showTraceroutePath}, command.ColumnOrder{
		fieldTTL, fieldAddr, fieldRTT, "status", "next-hop-mtu", "next-hop-mtu-reported",
	})
	command.RegisterColumns([]string{showProbeRoundPath, "monitor traceroute"}, command.ColumnOrder{
		fieldTTL, fieldAddr, fieldRTT,
	})
	command.RegisterAddressFields([]string{showTraceroutePath, showProbeRoundPath}, fieldAddr)

	command.MustRegisterLocalMeta("show traceroute", showTracerouteLocal, registry.Meta{
		ShortHelp: "Trace the network path to a target using the internal ICMP engine (works without the daemon)",
		Mode:      "offline",
	})

	command.MustRegisterLocalMeta("monitor traceroute", monitorTracerouteLocal, registry.Meta{
		ShortHelp: "Live streaming traceroute (works without the daemon)",
		Mode:      "offline",
	})
}

// showTracerouteLocal is the no-daemon route of `show traceroute`: the
// producer the daemon RPC runs (tracerouteAnswer), printed by the local route.
// It stays a plain local command, not a local-data one, so `ze cli` asks the
// daemon, which traces from the router rather than from the operator's host.
func showTracerouteLocal(validated command.ValidatedArgs) int {
	return command.PrintLocalAnswerWith(showTraceroutePath, tracerouteAnswer(validated), renderTraceroute)
}

func monitorTracerouteLocal(validated command.ValidatedArgs) int {
	req, err := monitorTracerouteArgsOf(validated)
	if err != nil {
		// Each error of the reader names the command or is an operator error,
		// so it is printed as it reads.
		var tb textbuf.Buffer
		tb.Err(err).Byte('\n')
		tb.StdErr() //nolint:errcheck // stderr
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := writeTracerouteRounds(ctx, os.Stdout, req); err != nil {
		var tb textbuf.Buffer
		tb.Str("monitor traceroute: ").Err(err).Byte('\n')
		tb.StdErr() //nolint:errcheck // stderr
		return 1
	}
	return 0
}
