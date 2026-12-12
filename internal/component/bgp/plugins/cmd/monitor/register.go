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

// The fixes of the retired in-path filter words. A fix whose pattern holds a
// placeholder carries the word typed when the key's kind accepts it; the
// others name the key's value as usage text.
const (
	whyMonitorPeerRetired      = "the peer filter moved after the command: narrow the stream with | limit peer <selector>"
	whyMonitorEventRetired     = "the event filter moved after the command: narrow the stream with | limit event <types>"
	whyMonitorDirectionRetired = "the direction filter moved after the command: narrow the stream with | limit direction received|sent"
	whyMonitorIncludeRetired   = "include was retired: keep the listed event types with | limit event <types>"
	whyMonitorExcludeRetired   = "exclude was retired: leave the listed event types out with | limit event !<types>"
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
	bgpSpellings := retiredFilterSpellings(cmdMonitorBGP)
	bgpSpellings = append(bgpSpellings, retired(cmdMonitorBGP, pluginserver.MonitorLimitEvent,
		pluginserver.MonitorLimitEvent, whyMonitorEventRetired, "<types>", "")...)
	command.RegisterRetiredSpellings([]string{cmdMonitorBGP}, bgpSpellings...)

	// `monitor event` streams every namespace, so its `event` key takes the
	// event type of any namespace, and one word after the command is that
	// selection (`monitor event update` streams as `| limit event update`).
	// Its include and exclude words become the `event` key, exclude as a
	// selection after a leading !.
	registerMonitorLimits(cmdMonitorEvent, kindEventSelection, pluginserver.MonitorLimitEvent,
		"Stream only the events of the peers, event types or direction named")
	eventSpellings := retiredFilterSpellings(cmdMonitorEvent)
	eventSpellings = append(eventSpellings, retired(cmdMonitorEvent, "include",
		pluginserver.MonitorLimitEvent, whyMonitorIncludeRetired, "<types>", "")...)
	eventSpellings = append(eventSpellings, retired(cmdMonitorEvent, "exclude",
		pluginserver.MonitorLimitEvent, whyMonitorExcludeRetired, "!<types>", "!")...)
	command.RegisterRetiredSpellings([]string{cmdMonitorEvent}, eventSpellings...)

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

// retiredFilterSpellings answers the retired `peer` and `direction` words of
// the monitor stream at path, which both monitor commands carried.
func retiredFilterSpellings(path string) []command.RetiredSpelling {
	spellings := retired(path, pluginserver.MonitorLimitPeer, pluginserver.MonitorLimitPeer,
		whyMonitorPeerRetired, "<selector>", "")
	return append(spellings, retired(path, pluginserver.MonitorLimitDirection, pluginserver.MonitorLimitDirection,
		whyMonitorDirectionRetired, "<direction>", "")...)
}

// retired answers the three retired spellings of the filter word at path
// whose value moved to `| limit <key>`: the word alone, the word and a value
// the key's kind accepts (filled into the fix after valuePrefix), and the
// word with any other value. The fixes without a filled value carry usage as
// the key's value; usage holds no pipe character, which would split the fix.
func retired(path, word, key, why, usage, valuePrefix string) []command.RetiredSpelling {
	usageFix := path + " | " + pipeOpLimit + " " + key + " " + usage
	return []command.RetiredSpelling{
		{Pattern: word, Why: why, Replacement: usageFix},
		{Pattern: word + " <" + key + ">", Why: why, Replacement: path + " | " + pipeOpLimit + " " + key + " " + valuePrefix + "<" + key + ">"},
		{Pattern: word + " *", Why: why, Replacement: usageFix},
	}
}

// streamBGPMonitor runs StreamMonitor over the daemon's monitor set on the
// `| limit` operations the dispatcher judged, until the caller disconnects.
func streamBGPMonitor(ctx context.Context, s *pluginserver.Server, w io.Writer, _ string, validated command.ValidatedArgs) error {
	return StreamMonitor(ctx, s.Monitors(), w, validated.PipeOperations())
}
