// Design: docs/architecture/api/commands.md -- BGP monitor command handler
// Overview: monitor.go -- StreamMonitor, the producer this route runs
// Related: register_value_kinds.go -- the value kinds of the `| limit` keys declared here

package monitor

import (
	"context"
	"io"

	"github.com/ze-software/ze/internal/component/command"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

const (
	cmdMonitorBGP = "monitor bgp"
	pipeOpLimit   = "limit"
)

func init() {
	command.RegisterShape([]string{cmdMonitorBGP}, command.ShapeMap)
	command.RegisterColumns([]string{cmdMonitorBGP}, command.ColumnOrder{"type", "bgp"})
	command.RegisterAddressFields([]string{cmdMonitorBGP}, "address", "next-hop")

	// The stream is narrowed by the pipe, never by words in the path
	// (docs/architecture/api/commands.md, "The pipe wins"): `| limit peer`,
	// `| limit event` and `| limit direction`, each value judged by its kind
	// before the stream opens. One word after the command is the peer.
	registerMonitorLimits(cmdMonitorBGP, kindBGPEventSelection, pluginserver.MonitorLimitPeer,
		"Stream only the events of the peers, BGP event types or direction named")

	// `monitor event` streams every namespace, so its `event` key takes the
	// event type of any namespace, and one word after the command is that
	// selection (`monitor event update` streams as `| limit event update`).
	// An event type is left out by a selection with a leading !.
	registerMonitorLimits(cmdMonitorEvent, kindEventSelection, pluginserver.MonitorLimitEvent,
		"Stream only the events of the peers, event types or direction named")

	// The streaming route of `monitor bgp` (`ze monitor bgp`, `ze cli -c`, SSH
	// exec). A bare `monitor bgp` typed in the interactive CLI opens the
	// dashboard view instead: the model matches its live views before its
	// streaming commands. The stream is a sequence of events, so no one-shot
	// answer holds its data.
	pluginserver.RegisterStreamingHandler(cmdMonitorBGP, pluginserver.OneShotStreamingOnly, streamBGPMonitor)
}

// registerMonitorLimits declares the `| limit` keys of the monitor stream at
// path, the event key typed by eventKind, and its default selector key.
func registerMonitorLimits(path, eventKind, defaultKey, description string) {
	command.RegisterPipeFilters([]string{path}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: description,
		Argument:    command.ArgText,
		Keys: []string{
			pluginserver.MonitorLimitPeer, pluginserver.MonitorLimitEvent, pluginserver.MonitorLimitDirection,
		},
		KeyKinds: map[string]string{
			pluginserver.MonitorLimitPeer:      kindPeerSelection,
			pluginserver.MonitorLimitEvent:     eventKind,
			pluginserver.MonitorLimitDirection: kindEventDirection,
		},
	})
	command.RegisterDefaultSelector([]string{path}, command.SelectByKey(defaultKey))
}

// streamBGPMonitor runs StreamMonitor over the daemon's monitor set on the
// `| limit` operations the dispatcher judged, until the caller disconnects.
func streamBGPMonitor(ctx context.Context, s *pluginserver.Server, w io.Writer, _ string, validated command.ValidatedArgs) error {
	return StreamMonitor(ctx, s.Monitors(), w, validated.PipeOperations())
}
