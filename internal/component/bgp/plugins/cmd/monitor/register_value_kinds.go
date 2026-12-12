// Design: docs/architecture/api/commands.md -- per-command declarations: the value kinds of the monitor `| limit` keys
// Related: register.go -- the monitor bgp and monitor event pipe filters whose keys name these kinds

package monitor

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The value kinds of the `| limit` keys of `monitor bgp` and `monitor event`.
// The event kinds differ by command: `monitor bgp` streams BGP events alone,
// so its `event` key takes BGP event types, while `monitor event` streams
// every namespace, so its key takes the type of any namespace. Both take the
// same form (pluginserver.SplitEventSelection). kindPeerSelection is the BGP
// peer selector, registered by internal/component/bgp/plugin, which every
// build holding this package links.
const (
	kindBGPEventSelection = "bgp-event-selection"
	kindEventSelection    = "event-selection"
	kindEventDirection    = "event-direction"
	kindPeerSelection     = "peer-selection"
)

// eventSelectionForm is the sentence a refusal of an event selection gives.
const eventSelectionForm = "an event selection is a comma-separated list of event types, " +
	"after a leading ! to stream every type but those"

func init() {
	command.RegisterValueKind(command.ValueKind{
		Name: kindBGPEventSelection, Check: checkBGPEventSelection,
		Noun: "BGP event type", Plural: "BGP event types", Example: bgpevents.EventUpdate,
		Form: eventSelectionForm, Enumerate: bgpEventTypes, Belongs: directionTypedAsEvent,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: kindEventSelection, Check: checkEventSelection,
		Noun: "event type", Plural: "event types", Example: bgpevents.EventUpdate,
		Form: eventSelectionForm, Enumerate: anyEventTypes, Belongs: directionTypedAsEvent,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: kindEventDirection, Check: checkEventDirection,
		Noun: "direction", Plural: "directions", Example: events.DirectionReceived,
		Enumerate: func() []string { return []string{events.DirectionReceived, events.DirectionSent} },
	})
}

// checkBGPEventSelection accepts an event selection whose every type is a BGP
// event type.
func checkBGPEventSelection(value string) (string, command.ValueVerdict, string) {
	return checkSelection(value, func(eventType string) bool {
		return events.IsValidEvent(bgpevents.Namespace, eventType)
	})
}

// checkEventSelection accepts an event selection whose every type is an event
// type of some namespace.
func checkEventSelection(value string) (string, command.ValueVerdict, string) {
	return checkSelection(value, events.IsValidEventAnyNamespace)
}

// checkSelection judges the form of an event selection, then each of its
// types with valid. A value of another form is malformed; a well-formed value
// naming a type valid refuses is unknown.
func checkSelection(value string, valid func(string) bool) (string, command.ValueVerdict, string) {
	selection, formed := pluginserver.SplitEventSelection(value)
	if !formed {
		return "", command.ValueMalformed, ""
	}
	for _, eventType := range selection.Types {
		if !valid(eventType) {
			return "", command.ValueUnknown, ""
		}
	}
	return value, command.ValueAccepted, ""
}

// directionTypedAsEvent answers, for a refused event selection that is one
// direction word (`| limit event sent`), the `direction` key it is a value of
// and why: the stream's direction is its own `| limit direction`, so the
// refusal's fix types the word there. `both` is a direction no key takes: a
// stream with no `| limit direction` already carries both, so it answers no
// key and that sentence, and the fix is the command alone. Any other value
// belongs to no other key.
func directionTypedAsEvent(value string) (key, why string) {
	lowered := strings.ToLower(value)
	var tb textbuf.Buffer
	tb.Quoted(value).Str(" is a direction, not an event type: ")
	switch lowered {
	case events.DirectionReceived, events.DirectionSent:
		why = tb.Str("a monitor stream narrows its direction with | ").
			Str(pipeOpLimit).Str(" ").Str(pluginserver.MonitorLimitDirection).String()
		return pluginserver.MonitorLimitDirection, why
	case events.DirectionBoth:
		why = tb.Str("a monitor stream with no | ").Str(pipeOpLimit).Str(" ").
			Str(pluginserver.MonitorLimitDirection).Str(" already carries both directions").String()
		return "", why
	}
	return "", ""
}

// checkEventDirection accepts received or sent, without regard to case, and
// answers it lowered.
func checkEventDirection(value string) (string, command.ValueVerdict, string) {
	lowered := strings.ToLower(value)
	if lowered == events.DirectionReceived {
		return lowered, command.ValueAccepted, ""
	}
	if lowered == events.DirectionSent {
		return lowered, command.ValueAccepted, ""
	}
	return "", command.ValueUnknown, ""
}

// bgpEventTypes answers the BGP event types, sorted.
func bgpEventTypes() []string {
	types := slices.Clone(events.AllEventTypes()[bgpevents.Namespace])
	slices.Sort(types)
	return types
}

// anyEventTypes answers the event types of every namespace, each once, sorted.
func anyEventTypes() []string {
	var types []string
	for _, namespaceTypes := range events.AllEventTypes() {
		types = append(types, namespaceTypes...)
	}
	slices.Sort(types)
	return slices.Compact(types)
}
