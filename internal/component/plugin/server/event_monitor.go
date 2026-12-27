// Design: docs/architecture/api/process-protocol.md -- event monitoring
// Overview: handler.go -- streaming handler registry
// Related: monitor.go -- MonitorClient and MonitorManager

package server

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/stringsx"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// EventMonitorCommand is the command path of the event monitor stream.
const EventMonitorCommand = "monitor event"

// The `| limit` keys a monitor stream narrows by (`monitor event` and
// `monitor bgp`). Their value kinds are declared by the owner of each command
// where it registers its pipe filters, so the dispatcher has judged every
// value before ParseMonitorLimits reads it.
const (
	MonitorLimitPeer      = "peer"
	MonitorLimitEvent     = "event"
	MonitorLimitDirection = "direction"
)

// eventExclusion is the leading byte of an event selection that names the
// types to leave out, as a peer selector's `!` names the peers to leave out.
const eventExclusion = '!'

// EventMonitorOpts holds the narrowing of a monitor stream: the network
// instance ("" for default), the event types it keeps or leaves out (at most
// one of the two lists is set), the peer selector and the direction.
type EventMonitorOpts struct {
	NetworkInstance string
	IncludeTypes    []string
	ExcludeTypes    []string
	// Peer is the `| limit peer` value as typed, which the stream header
	// shows; Peers is that value parsed once by selector.Parse, the selection
	// the stream matches every event's peer against. Both are empty with no
	// `| limit peer`.
	Peer      string
	Peers     *selector.Selector
	Direction string
}

// EventSelection is the value of `| limit event`: the listed event types, and
// whether the stream leaves them out rather than keeps them.
type EventSelection struct {
	Types   []string
	Exclude bool
}

// SplitEventSelection reads the value of `| limit event`: a comma-separated
// list of event types, after a leading ! when it names the types to leave
// out. The value and each type are trimmed of the spaces around them before
// either is read (`update, state` and ` !keepalive`, reachable only quoted),
// as the retired include and exclude words' parser trimmed them, so a space
// typed before the ! never hides it. The ! applies to the whole list, so it
// leads the value or nowhere: it answers false for an empty value, a ! alone,
// a type empty once trimmed (a trailing comma, `update, `), and a type that
// starts with ! once trimmed (a second leading !, `update, !keepalive`). It
// judges the form only: the value kind of the command's key judges each type
// against its registry.
func SplitEventSelection(value string) (EventSelection, bool) {
	selection := EventSelection{}
	value = strings.TrimSpace(value)
	if value != "" && value[0] == eventExclusion {
		selection.Exclude = true
		value = value[1:]
	}
	if value == "" {
		return EventSelection{}, false
	}
	parts, count := stringsx.SplitCount(value, ",")
	selection.Types = make([]string, 0, count)
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return EventSelection{}, false
		}
		if part[0] == eventExclusion {
			return EventSelection{}, false
		}
		selection.Types = append(selection.Types, part)
	}
	return selection, true
}

var nextEventMonitorID atomic.Uint64

// StreamEventMonitor is the streaming handler of `monitor event`. It reads the
// narrowing from the `| limit` operations the command declares, creates the
// subscriptions, registers a MonitorClient, and streams events until the
// context is canceled.
// Registration: called from internal/component/bgp/plugins/cmd/monitor/monitor.go init()
// via RegisterStreamingHandler(EventMonitorCommand, ..., StreamEventMonitor).
func StreamEventMonitor(ctx context.Context, rt dispatch.Runtime, w io.Writer, _ string, args command.ValidatedArgs) error {
	s, ok := rt.(*Server)
	if !ok {
		return opererr.New(
			"event monitor is unavailable",
			"the daemon plugin server is not running in this context",
			dispatch.ShowSubsystemListFix,
		)
	}
	if s == nil {
		return opererr.New(
			"event monitor is unavailable",
			"the daemon plugin server is not running in this context",
			dispatch.ShowSubsystemListFix,
		)
	}
	opts, err := ParseMonitorLimits(EventMonitorCommand, args.PipeOperations())
	if err != nil {
		return err
	}
	opts.NetworkInstance = args.Instance()

	subs := BuildEventMonitorSubscriptions(opts)
	id := textbuf.StrUint("event-monitor-", nextEventMonitorID.Add(1))

	clientCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	client := NewMonitorClientForInstance(clientCtx, id, opts.NetworkInstance, opts.Peers, subs, 64)

	monitors := s.Monitors()
	monitors.Add(client)
	defer monitors.Remove(id)

	// Write header line describing active filters.
	header := formatEventMonitorHeader(opts)
	if _, err := fmt.Fprintln(w, header); err != nil { //nolint:errcheck // output
		return err
	}

	for {
		select {
		case <-clientCtx.Done():
			return nil
		case event, ok := <-client.EventChan:
			if !ok {
				return nil
			}
			if _, err := fmt.Fprintln(w, event); err != nil { //nolint:errcheck // output
				return err
			}
		}
	}
}

// ParseMonitorLimits reads the narrowing of the monitor stream at path from
// the `| limit` operations it declares (`| limit peer <selector>`,
// `| limit event [!]<type>[,<type>]`, `| limit direction received|sent`).
// The dispatcher judged each value by its key's kind before the stream opened,
// so a value read here is never refused as the operator's mistake: a key
// given twice is, because a stream narrows by one value of each key, and an
// operation or key the stream does not declare, or a value the form does not
// hold, is a Ze defect answered as one.
func ParseMonitorLimits(path string, ops []command.PipeOperation) (*EventMonitorOpts, error) {
	opts := &EventMonitorOpts{}
	seen := make(map[string]bool, 3)
	for _, op := range ops {
		if !strings.EqualFold(op.Name, rpc.LimitOperation) {
			return nil, undeclaredMonitorOperation(path, op.Name)
		}
		if len(op.Args) != 2 {
			return nil, undeclaredMonitorOperation(path, op.Name)
		}
		key, value := strings.ToLower(op.Args[0]), op.Args[1]
		if seen[key] {
			return nil, opererr.New(
				path+" was given | limit "+key+" twice",
				"a monitor stream narrows by one value of each key; one value may still select several",
				command.LimitFix(path, key),
			)
		}
		seen[key] = true
		switch key {
		case MonitorLimitPeer:
			peers, err := selector.Parse(value)
			if err != nil {
				return nil, monitorValueDisagreement(path, key, value)
			}
			opts.Peer = value
			opts.Peers = peers
		case MonitorLimitEvent:
			selection, ok := SplitEventSelection(value)
			if !ok {
				return nil, monitorValueDisagreement(path, key, value)
			}
			if selection.Exclude {
				opts.ExcludeTypes = selection.Types
			} else {
				opts.IncludeTypes = selection.Types
			}
		case MonitorLimitDirection:
			direction := strings.ToLower(value)
			if direction != events.DirectionReceived && direction != events.DirectionSent {
				return nil, monitorValueDisagreement(path, key, value)
			}
			opts.Direction = direction
		default:
			return nil, undeclaredMonitorOperation(path, rpc.LimitOperation+" "+key)
		}
	}
	return opts, nil
}

// undeclaredMonitorOperation answers an operation the monitor stream at path
// was handed and does not declare: the dispatcher hands a stream only the
// operations its command declares, so this is a Ze defect.
func undeclaredMonitorOperation(path, operation string) *opererr.Error {
	return opererr.New(
		path+" was handed | "+operation+", which it does not declare",
		"the dispatcher hands a stream only the operations its command declares, so the two disagree",
		`show command help "`+path+`"`,
	)
}

// monitorValueDisagreement answers a value the dispatcher accepted for key and
// this reader cannot read: the key's kind and the reader disagree, a Ze defect.
func monitorValueDisagreement(path, key, value string) *opererr.Error {
	return opererr.New(
		path+" cannot read the accepted | limit "+key+" value "+value,
		"the dispatcher accepts this value for the key, and the stream reads it as none, so the command and its declaration disagree",
		`show command help "`+path+`"`,
	)
}

// BuildEventMonitorSubscriptions creates subscriptions from parsed options.
// With no include/exclude filter, subscribes to all event types across all namespaces.
// With include, subscribes only to those types (in whichever namespaces they exist).
// With exclude, subscribes to all types except those listed.
// The subscriptions select no peer: the monitor client narrows the peers by
// opts.Peers (NewMonitorClient).
func BuildEventMonitorSubscriptions(opts *EventMonitorOpts) []*Subscription {
	dir := events.ParseDirection(opts.Direction)
	if dir == events.DirUnspecified {
		dir = events.DirBoth
	}

	all := events.AllEventTypes()

	included := make(map[string]bool, len(opts.IncludeTypes))
	for _, t := range opts.IncludeTypes {
		included[t] = true
	}

	excluded := make(map[string]bool, len(opts.ExcludeTypes))
	for _, t := range opts.ExcludeTypes {
		excluded[t] = true
	}

	var subs []*Subscription
	for ns, types := range all {
		nsID := events.LookupNamespaceID(ns)
		for _, et := range types {
			if len(included) > 0 && !included[et] {
				continue
			}
			if excluded[et] {
				continue
			}
			subs = append(subs, &Subscription{
				Namespace: nsID,
				EventType: events.LookupEventTypeID(et),
				Direction: dir,
			})
		}
	}

	return subs
}

// FormatMonitorEvents answers the `event=` part of a monitor header for opts,
// spelled as its `| limit event` value, or "" when the stream keeps every type.
func FormatMonitorEvents(opts *EventMonitorOpts) string {
	var tb textbuf.Buffer
	if len(opts.IncludeTypes) > 0 {
		return tb.Str("event=").Join(opts.IncludeTypes, ",").String()
	}
	if len(opts.ExcludeTypes) > 0 {
		return tb.Str("event=").Byte(eventExclusion).Join(opts.ExcludeTypes, ",").String()
	}
	return ""
}

// formatEventMonitorHeader returns a human-readable header line for the monitor session.
func formatEventMonitorHeader(opts *EventMonitorOpts) string {
	var tb textbuf.Buffer
	var parts []string

	if eventPart := FormatMonitorEvents(opts); eventPart != "" {
		parts = append(parts, eventPart)
	}
	if opts.Peer != "" {
		parts = append(parts, tb.Reset().Str("peer=").Str(opts.Peer).String())
	}
	if opts.Direction != "" {
		parts = append(parts, tb.Reset().Str("direction=").Str(opts.Direction).String())
	}
	if len(parts) == 0 {
		if opts.NetworkInstance == "" {
			return "monitoring: all events, all peers"
		}
		return tb.Reset().Str("monitoring: all events, all peers, instance=").Str(opts.NetworkInstance).String()
	}
	if opts.NetworkInstance != "" {
		parts = append(parts, tb.Reset().Str("instance=").Str(opts.NetworkInstance).String())
	}
	return tb.Reset().Str("monitoring: ").Join(parts, ", ").String()
}
