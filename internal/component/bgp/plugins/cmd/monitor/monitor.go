// Design: docs/architecture/api/commands.md — BGP monitor command handler
// Related: format.go — visual text line formatting
// Overview: doc.go — package doc + YANG import

package monitor

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// WireMethod is the YANG RPC wire method for the monitor command.
const WireMethod = "ze-bgp:monitor"

const cmdMonitorEvent = pluginserver.EventMonitorCommand

// monitorChanSize is the buffered channel size for monitor event delivery.
const monitorChanSize = 256

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: WireMethod,
			// Streaming-only: a one-shot route refuses `monitor bgp` before
			// any handler runs, so this RPC never answers a reply.
			Handler: plugindispatch.StreamingOnlyRPC,
		},
	)
	// Register the compact one-liner formatter for monitor event display.
	plugindispatch.RegisterMonitorEventFormatter(formatMonitorLine)
	// Register "monitor event" streaming handler at engine level (verb-first: <action> <module>).
	command.RegisterShape([]string{cmdMonitorEvent}, command.ShapeMap)
	command.RegisterColumns([]string{cmdMonitorEvent}, command.ColumnOrder{"type", "bgp"})
	command.RegisterAddressFields([]string{cmdMonitorEvent})
	command.RegisterInstanceCommand(cmdMonitorEvent)
	plugindispatch.RegisterStreamingHandler(cmdMonitorEvent, plugindispatch.OneShotStreamingOnly, pluginserver.StreamEventMonitor)

	// "monitor bgp" streams through the handler register.go registers; a bare
	// "monitor bgp" in the interactive CLI opens the dashboard view instead.
	// (monitor traceroute is owned by the dedicated traceroute feature module,
	// internal/component/traceroute/cmd.)
}

// StreamMonitor is the entry point for SSH streaming monitor sessions in the
// default network instance.
func StreamMonitor(ctx context.Context, mm *pluginserver.MonitorManager, w io.Writer, ops []command.PipeOperation) error {
	return StreamMonitorInInstance(ctx, mm, w, "", ops)
}

// StreamMonitorInInstance is the entry point for SSH streaming monitor sessions
// scoped to instance ("" for the default instance, or a named VRF).
// It reads the narrowing from the `| limit` operations `monitor bgp` declares
// (pluginserver.ParseMonitorLimits), registers a MonitorClient, writes a
// header line, then streams events to the writer until the context is
// canceled or a write error occurs. This function blocks until the monitor
// session ends.
func StreamMonitorInInstance(ctx context.Context, mm *pluginserver.MonitorManager, w io.Writer, instance string, ops []command.PipeOperation) error {
	opts, err := pluginserver.ParseMonitorLimits(cmdMonitorBGP, ops)
	if err != nil {
		return err
	}
	opts.NetworkInstance = instance

	// Build subscriptions from parsed options.
	subs := buildSubscriptions(opts)

	// Create monitor client with a unique ID.
	clientCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	id := textbuf.StrInt("monitor-", int64(nextMonitorID.Add(1)))
	mc := pluginserver.NewMonitorClientForInstance(clientCtx, id, instance, opts.Peers, subs, monitorChanSize)
	mm.Add(mc)
	defer mm.Remove(id)

	// Write header line.
	header := formatHeader(opts)
	if _, err := fmt.Fprintln(w, header); err != nil { //nolint:errcheck // output
		return err
	}

	// Stream events until disconnect or shutdown.
	for {
		select {
		case event, ok := <-mc.EventChan:
			if !ok {
				return nil
			}
			// Check for dropped events and prepend warning.
			if d := mc.Dropped.Swap(0); d > 0 {
				warning := textbuf.StrIntStr("--- WARNING: dropped ", int64(d), " events (slow reader)")
				if _, err := fmt.Fprintln(w, warning); err != nil { //nolint:errcheck // output
					return err
				}
			}
			if _, err := fmt.Fprintln(w, event); err != nil { //nolint:errcheck // output
				return err
			}
		case <-clientCtx.Done():
			return nil
		}
	}
}

// nextMonitorID generates unique monitor client IDs.
var nextMonitorID atomic.Uint64

// formatHeader builds the header line describing active filters.
func formatHeader(opts *pluginserver.EventMonitorOpts) string {
	var parts []string
	if opts.Peer != "" {
		parts = append(parts, "peer="+opts.Peer)
	}
	if eventPart := pluginserver.FormatMonitorEvents(opts); eventPart != "" {
		parts = append(parts, eventPart)
	}
	if opts.Direction != "" {
		parts = append(parts, "direction="+opts.Direction)
	}

	if len(parts) == 0 {
		if opts.NetworkInstance == "" {
			return "monitoring: all events, all peers"
		}
		return "monitoring: all events, all peers, instance=" + opts.NetworkInstance
	}
	if opts.NetworkInstance != "" {
		parts = append(parts, "instance="+opts.NetworkInstance)
	}
	return "monitoring: " + textbuf.Join(parts, " ")
}

// buildSubscriptions creates Subscription objects from parsed monitor options:
// one per BGP event type the stream keeps (the listed ones, every one but the
// listed ones, or every one). They select no peer: the monitor client narrows
// the peers by opts.Peers (pluginserver.NewMonitorClient).
func buildSubscriptions(opts *pluginserver.EventMonitorOpts) []*pluginserver.Subscription {
	eventTypes := opts.IncludeTypes
	if len(eventTypes) == 0 {
		eventTypes = make([]string, 0, len(allBGPEventTypes))
		for _, eventType := range allBGPEventTypes {
			if !slices.Contains(opts.ExcludeTypes, eventType) {
				eventTypes = append(eventTypes, eventType)
			}
		}
	}

	dir := events.DirBoth
	if opts.Direction != "" {
		dir = events.ParseDirection(opts.Direction)
	}

	bgpNS := events.LookupNamespaceID(bgpevents.Namespace)
	subs := make([]*pluginserver.Subscription, len(eventTypes))
	for i, et := range eventTypes {
		subs[i] = &pluginserver.Subscription{
			Namespace: bgpNS,
			EventType: events.LookupEventTypeID(et),
			Direction: dir,
		}
	}
	return subs
}

var allBGPEventTypes = []string{
	bgpevents.EventUpdate,
	bgpevents.EventOpen,
	bgpevents.EventNotification,
	bgpevents.EventKeepalive,
	bgpevents.EventRefresh,
	bgpevents.EventState,
	bgpevents.EventNegotiated,
	bgpevents.EventEOR,
}
