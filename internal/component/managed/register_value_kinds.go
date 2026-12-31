// Design: docs/architecture/api/commands.md -- per-command declarations: value kinds of `| limit` keys
// Related: limit_keys.go -- each fleet `| limit` key names one of these kinds
// Related: cmd_history.go -- sample-figure, sample-time and fleet-label keys
// Related: cmd_audit.go -- fleet-audit-time, audit-type, fleet-audit-outcome and page-token keys
// Related: cmd_alarms.go -- page-token, alarm-kind and alarm-severity keys

package managed

import (
	"slices"
	"time"
	"unicode"

	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/pkg/fleet"
)

// The value kinds the fleet commands own. Each accepts exactly the values its
// handler accepted before the dispatcher judged them (AC-13 of
// spec-cli-command-rationalization-families), and the handler only converts
// the value a kind accepted.
const (
	// valueKindPageToken is a continuation cursor an earlier answer gave.
	valueKindPageToken = "page-token"
	// valueKindSampleTime is a fleet sample series time bound: RFC 3339 in UTC.
	valueKindSampleTime = "sample-time"
	// valueKindFleetAuditTime is a fleet audit time bound: RFC 3339, any offset.
	valueKindFleetAuditTime = "fleet-audit-time"
	// valueKindAuditType is a fleet audit event type, judged by its form.
	valueKindAuditType = "audit-type"
	// valueKindFleetAuditOutcome is one of the outcomes a fleet audit entry records.
	valueKindFleetAuditOutcome = "fleet-audit-outcome"
	// valueKindAlarmKind is an alarm kind the hub's alarm kind registry holds.
	valueKindAlarmKind = "alarm-kind"
	// valueKindAlarmSeverity is one of the three alarm severities.
	valueKindAlarmSeverity = "alarm-severity"
	// valueKindSampleFigure is a figure of the fleet sample vocabulary.
	valueKindSampleFigure = "sample-figure"
	// valueKindFleetLabel is one `key=value` managed device label.
	valueKindFleetLabel = "fleet-label"
	// valueKindFleetTaskID is a fleet task identifier (`task-<n>` or `task-x<32 hex>`).
	valueKindFleetTaskID = "fleet-task-id"
	// valueKindFleetTaskState is one aggregate fleet task state.
	valueKindFleetTaskState = "fleet-task-state"
	// valueKindFleetTaskKind is one registered fleet task kind.
	valueKindFleetTaskKind = "fleet-task-kind"
)

// pageTokenExample is the fix's stand-in for a cursor: no cursor can be typed
// from an example, only copied from the answer that gave it.
const pageTokenExample = "<cursor>"

func init() {
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindPageToken, Check: checkPageToken,
		Noun: "page cursor", Plural: "page cursors", Example: pageTokenExample,
		Form: "A page cursor is the cursor value an earlier answer of the command gave, copied unchanged as one word",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindSampleTime, Check: checkSampleTime,
		Noun: "UTC timestamp", Plural: "UTC timestamps", Example: sampleFromExample,
		Form: "A fleet sample series time bound is an RFC 3339 timestamp in UTC, ending in Z or +00:00, such as " +
			sampleFromExample,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindFleetAuditTime, Check: checkFleetAuditTime,
		Noun: "RFC 3339 timestamp", Plural: "RFC 3339 timestamps", Example: auditTimeExample,
		Form: "A fleet audit time bound is an RFC 3339 timestamp, such as " + auditTimeExample,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindAuditType, Check: checkAuditType,
		Noun: "fleet audit event type", Plural: "fleet audit event types", Example: managedhub.FleetAuditConfigFetch,
		Form: "A fleet audit event type is two or more dot-separated lowercase kebab-case words, such as " +
			managedhub.FleetAuditConfigFetch,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindFleetAuditOutcome, Check: checkFleetAuditOutcome,
		Noun: "fleet audit outcome", Plural: "fleet audit outcomes", Example: managedhub.FleetAuditOutcomeRejected,
		Enumerate: managedhub.FleetAuditOutcomes,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindAlarmKind, Check: checkAlarmKind,
		Noun: "alarm kind", Plural: "alarm kinds", Example: managedhub.AlarmKindDeviceOffline,
		Enumerate: alarmKindNames,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindAlarmSeverity, Check: checkAlarmSeverity,
		Noun: "alarm severity", Plural: "alarm severities", Example: alarmSeverityExample,
		Enumerate: alarmSeverityNames,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindSampleFigure, Check: checkSampleFigure,
		Noun: "fleet sample figure", Plural: "fleet sample figures", Example: sampleFigureExample,
		Enumerate: sampleFigureNames,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindFleetLabel, Check: checkFleetLabel,
		Noun: "fleet label", Plural: "fleet labels", Example: sampleLabelExample,
		Form: "A fleet label is one key=value pair with a non-empty key and value, such as " + sampleLabelExample,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindFleetTaskID, Check: checkFleetTaskID,
		Noun: "fleet task identifier", Plural: "fleet task identifiers", Example: "task-1",
		Form: "A fleet task identifier is task-<n> (positive decimal) or task-x<32 lowercase hex digits>, such as task-1",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindFleetTaskState, Check: checkFleetTaskState,
		Noun: "fleet task state", Plural: "fleet task states", Example: string(managedhub.TaskStateRunning),
		Enumerate: managedhub.AllTaskStates,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindFleetTaskKind, Check: checkFleetTaskKind,
		Noun: "fleet task kind", Plural: "fleet task kinds", Example: managedhub.TaskKindConfigPush,
		Enumerate: managedhub.KnownTaskKinds,
	})
}

// checkPageToken accepts one non-empty word with no space or control
// character, as typed: the handlers took any non-empty cursor, and the hub's
// cursor decoder judges what it holds.
func checkPageToken(value string) (string, command.ValueVerdict, string) {
	if value == "" {
		return "", command.ValueMalformed, ""
	}
	for _, r := range value {
		if unicode.IsSpace(r) {
			return "", command.ValueMalformed, ""
		}
		if unicode.IsControl(r) {
			return "", command.ValueMalformed, ""
		}
	}
	return value, command.ValueAccepted, ""
}

// checkSampleTime accepts an RFC 3339 timestamp whose offset is zero, answered
// in UTC as time.RFC3339Nano prints it.
func checkSampleTime(value string) (string, command.ValueVerdict, string) {
	ts, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return "", command.ValueMalformed, ""
	}
	if _, offset := ts.Zone(); offset != 0 {
		return "", command.ValueMalformed, ""
	}
	return ts.UTC().Format(time.RFC3339Nano), command.ValueAccepted, ""
}

// checkFleetAuditTime accepts an RFC 3339 timestamp at any offset, answered in
// UTC as time.RFC3339Nano prints it.
func checkFleetAuditTime(value string) (string, command.ValueVerdict, string) {
	ts, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return "", command.ValueMalformed, ""
	}
	return ts.UTC().Format(time.RFC3339Nano), command.ValueAccepted, ""
}

// checkAuditType accepts what managedhub.ValidFleetAuditEventType accepts.
// The audit log records any well-formed type, so the kind is judged by form
// and enumerates nothing.
func checkAuditType(value string) (string, command.ValueVerdict, string) {
	if !managedhub.ValidFleetAuditEventType(value) {
		return "", command.ValueMalformed, ""
	}
	return value, command.ValueAccepted, ""
}

// checkFleetAuditOutcome accepts an outcome managedhub.FleetAuditOutcomes
// lists, the set every writer of an audit entry takes its outcome from.
func checkFleetAuditOutcome(value string) (string, command.ValueVerdict, string) {
	if !slices.Contains(managedhub.FleetAuditOutcomes(), value) {
		return "", command.ValueUnknown, ""
	}
	return value, command.ValueAccepted, ""
}

// checkAlarmKind accepts a kind the hub's alarm kind registry holds.
func checkAlarmKind(value string) (string, command.ValueVerdict, string) {
	if _, registered := managedhub.LookupAlarmKind(value); !registered {
		return "", command.ValueUnknown, ""
	}
	return value, command.ValueAccepted, ""
}

// alarmKindNames enumerates the alarm kind registry checkAlarmKind reads.
func alarmKindNames() []string {
	kinds := managedhub.RegisteredAlarmKinds()
	names := make([]string, 0, len(kinds))
	for i := range kinds {
		names = append(names, kinds[i].Name)
	}
	return names
}

// checkAlarmSeverity accepts what managedhub.ParseAlarmSeverity accepts.
func checkAlarmSeverity(value string) (string, command.ValueVerdict, string) {
	if _, err := managedhub.ParseAlarmSeverity(value); err != nil {
		return "", command.ValueUnknown, ""
	}
	return value, command.ValueAccepted, ""
}

// alarmSeverityNames enumerates the severities ParseAlarmSeverity accepts.
func alarmSeverityNames() []string {
	return []string{
		managedhub.AlarmSeverityCritical.String(),
		managedhub.AlarmSeverityWarning.String(),
		managedhub.AlarmSeverityInformational.String(),
	}
}

// checkSampleFigure accepts a figure of the fleet sample vocabulary.
func checkSampleFigure(value string) (string, command.ValueVerdict, string) {
	if _, registered := fleet.LookupSampleFigure(value); !registered {
		return "", command.ValueUnknown, ""
	}
	return value, command.ValueAccepted, ""
}

// sampleFigureNames enumerates the vocabulary checkSampleFigure reads.
func sampleFigureNames() []string {
	figures := fleet.AllSampleFigures()
	names := make([]string, 0, len(figures))
	for i := range figures {
		names = append(names, figures[i].Name)
	}
	return names
}

// checkFleetLabel accepts what splitFleetLabel accepts, as typed.
func checkFleetLabel(value string) (string, command.ValueVerdict, string) {
	if _, _, valid := splitFleetLabel(value); !valid {
		return "", command.ValueMalformed, ""
	}
	return value, command.ValueAccepted, ""
}

// checkFleetTaskID accepts a well-formed fleet task identifier.
func checkFleetTaskID(value string) (string, command.ValueVerdict, string) {
	if !managedhub.IsValidTaskIDFormat(value) {
		return "", command.ValueMalformed, ""
	}
	return value, command.ValueAccepted, ""
}

// checkFleetTaskState accepts a canonical fleet task state name.
func checkFleetTaskState(value string) (string, command.ValueVerdict, string) {
	if !slices.Contains(managedhub.AllTaskStates(), value) {
		return "", command.ValueUnknown, ""
	}
	return value, command.ValueAccepted, ""
}

// checkFleetTaskKind accepts a built-in task kind or one registered on the running hub.
func checkFleetTaskKind(value string) (string, command.ValueVerdict, string) {
	if slices.Contains(managedhub.KnownTaskKinds(), value) {
		return value, command.ValueAccepted, ""
	}
	if store, _, err := managedhub.ManagedTasks(); err == nil {
		if _, ok := store.LookupKind(value); ok {
			return value, command.ValueAccepted, ""
		}
	}
	return "", command.ValueUnknown, ""
}
