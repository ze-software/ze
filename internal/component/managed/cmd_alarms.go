// Design: docs/architecture/fleet-alarms.md -- hub-derived fleet alarm and alarm history commands
// Design: docs/architecture/api/commands.md -- show fleet alarm and show fleet alarm history
// Related: register.go -- init invokes registerAlarmCommands
// Related: cmd_devices.go -- shared unknownDeviceRefusal, unheldDeviceRefusal and fleetDeviceLimitFix helpers
// Related: cmd_history.go -- shared pipeOpDevice and requireSinglePipeArg helpers
// Related: limit_keys.go -- limitKeySet declares the keyed limit pipe keys

package managed

import (
	"errors"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	fleetAlarmPath        = "show fleet alarm"
	fleetAlarmHistoryPath = "show fleet alarm history"

	wireFleetAlarm        = "ze-managed:show-fleet-alarm"
	wireFleetAlarmHistory = "ze-managed:show-fleet-alarm-history"

	pipeOpSeverity = "severity"
	pipeOpKind     = "kind"
	pipeOpHidden   = "hidden"
	pipeOpCursor   = "cursor"
	pipeOpLimit    = "limit"
	pipeOpFirst    = "first"

	alarmSeverityExample = "critical"
	alarmDeviceExample   = "edge-01"
	alarmFirstExample    = "100"
	alarmHiddenTrue      = "true"
	alarmHiddenFalse     = "false"

	colAlarmTotal          = "total"
	colAlarmHasMore        = "has-more"
	colAlarmSnapshotID     = "snapshot-id"
	colAlarmDegraded       = "degraded"
	colAlarmDegradedReason = "degraded-reason"
	colAlarmID             = "id"
	colAlarmScope          = "scope"
	colAlarmSubject        = "subject"
	colAlarmSummary        = "summary"
	colAlarmDetail         = "detail"
	colAlarmHiddenBehind   = "hidden-behind"
)

// fleetAlarmPageDoc is the structured response envelope answered by
// `show fleet alarm`. Its single row set (`alarms`) is always a non-nil slice
// so generic pipe operators act on rows while preserving page metadata.
type fleetAlarmPageDoc struct {
	plugin.DataMarker
	managedhub.AlarmListPage
}

// fleetAlarmHistoryPageDoc is the structured response envelope answered by
// `show fleet alarm history | limit name <name>`. Its single row set (`events`)
// is always a non-nil slice so generic pipe operators act on rows while
// preserving page metadata.
type fleetAlarmHistoryPageDoc struct {
	plugin.DataMarker
	managedhub.AlarmHistoryPage
}

func registerAlarmCommands() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: wireFleetAlarm, Handler: handleFleetAlarm},
		plugindispatch.RPCRegistration{WireMethod: wireFleetAlarmHistory, Handler: handleFleetAlarmHistory},
	)

	command.RegisterChildBoundary(fleetAlarmPath)
	command.RegisterShape([]string{fleetAlarmPath}, command.ShapeTab)
	command.RegisterShape([]string{fleetAlarmHistoryPath}, command.ShapeTab)
	command.RegisterAddressFields([]string{fleetAlarmPath, fleetAlarmHistoryPath})

	command.RegisterColumns([]string{fleetAlarmPath},
		command.ColumnOrder{
			colAlarmTotal, "counts", colAlarmHasMore, pipeOpCursor, colAlarmSnapshotID,
			colAlarmDegraded, colAlarmDegradedReason, "alarms",
		},
		command.ColumnOrder{
			colAlarmID, pipeOpKind, pipeOpSeverity, colAlarmScope, pipeOpDevice,
			colAlarmSubject, colAlarmSummary, colAlarmDetail, "since", colAlarmHiddenBehind,
		},
	)
	command.RegisterColumns([]string{fleetAlarmHistoryPath},
		command.ColumnOrder{
			pipeOpDevice, colAlarmTotal, colAlarmHasMore, pipeOpCursor, colAlarmSnapshotID,
			"retained-since", "truncated", colAlarmDegraded, colAlarmDegradedReason, "events",
		},
		command.ColumnOrder{
			colAlarmID, pipeOpKind, pipeOpSeverity, colAlarmScope, pipeOpDevice,
			colAlarmSubject, colAlarmSummary, colAlarmDetail, "opened", "cleared", "cleared-at",
			pipeOpHidden, colAlarmHiddenBehind, "hidden-unknown",
		},
	)

	command.RegisterPipeFilters([]string{fleetAlarmPath},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow open alarms by cursor, device, hidden, kind, or severity",
			Argument:    command.ArgText,
			Keys:        fleetAlarmLimitKeys.names(),
			KeyKinds:    fleetAlarmLimitKeys.kinds(),
		},
		command.PipeFilter{Name: pipeOpFirst, Description: "Limit open alarms returned per page (1 to 1024)", Argument: command.ArgCount},
	)
	command.RegisterPipeFilters([]string{fleetAlarmHistoryPath},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Select one managed device by name or continue from a page cursor",
			Argument:    command.ArgText,
			Keys:        []string{fleetDeviceNameLeaf, pipeOpCursor},
			KeyKinds:    map[string]string{fleetDeviceNameLeaf: command.ValueKindName, pipeOpCursor: valueKindPageToken},
		},
		command.PipeFilter{Name: pipeOpFirst, Description: "Limit history events returned per page (1 to 512)", Argument: command.ArgCount},
	)
	// One word after either command names a device: `show fleet alarm edge-01`
	// runs as `| limit device edge-01`, and `show fleet alarm history edge-01`
	// as `| limit name edge-01`. The history child wins the word `history`.
	command.RegisterDefaultSelector([]string{fleetAlarmPath}, command.SelectByKey(pipeOpDevice))
	command.RegisterDefaultSelector([]string{fleetAlarmHistoryPath}, command.SelectByKey(fleetDeviceNameLeaf))
}

// fleetAlarmLimitKeys declares the `| limit` keys of show fleet alarm, the
// value kind of each, and the example each refusal shows. A page cursor is
// never typed from an example: it comes from the answer of a `| first <n>`
// page, so that is its fix.
var fleetAlarmLimitKeys = newLimitKeySet(pipeOpSeverity,
	limitKey{name: pipeOpCursor, kind: valueKindPageToken, fix: pipeOpFirst + " " + alarmFirstExample},
	limitExample(pipeOpDevice, command.ValueKindName, alarmDeviceExample),
	limitExample(pipeOpHidden, command.ValueKindBoolean, alarmHiddenTrue),
	limitExample(pipeOpKind, valueKindAlarmKind, managedhub.AlarmKindDeviceOffline),
	limitExample(pipeOpSeverity, valueKindAlarmSeverity, alarmSeverityExample),
)

func handleFleetAlarm(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	query, refusal := parseAlarmListPipeQuery(validated.PipeOperations())
	if refusal != nil {
		return refusal, nil
	}

	scope := managedhub.ResolveFleetDeviceScope(ctx)
	page, err := managedhub.ManagedAlarmList(scope, query)
	if err != nil {
		return alarmQueryRefusal(fleetAlarmPath, err), nil
	}
	if page.Total == 0 && query.Device != "" {
		refusal, refused, regErr := unheldDeviceRefusal(fleetAlarmPath, []string{query.Device}, scope)
		if regErr != nil {
			return alarmQueryRefusal(fleetAlarmPath, regErr), nil
		}
		if refused {
			return refusal, nil
		}
	}
	if page.Alarms == nil {
		page.Alarms = []managedhub.AlarmOccurrence{}
	}
	return plugin.NewResponse(plugin.StatusDone, fleetAlarmPageDoc{AlarmListPage: page}), nil
}

func handleFleetAlarmHistory(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	query, refusal := parseAlarmHistoryPipeQuery(validated.PipeOperations())
	if refusal != nil {
		return refusal, nil
	}
	name := query.Device

	scope := managedhub.ResolveFleetDeviceScope(ctx)
	if !scope.AllowsDevice(name) {
		return unknownDeviceRefusal(fleetAlarmHistoryPath, fleetDeviceNameLeaf, name, scope), nil
	}

	queryPath := fleetDeviceLimitFix(fleetAlarmHistoryPath, name)
	_, devErr := managedhub.ManagedDeviceByName(name)
	if errors.Is(devErr, managedhub.ErrManagedNotServing) {
		return alarmQueryRefusal(queryPath, devErr), nil
	}
	unknownDevice := errors.Is(devErr, managedhub.ErrManagedDeviceUnknown)

	page, err := managedhub.ManagedAlarmHistory(scope, query)
	if err != nil {
		return alarmQueryRefusal(queryPath, err), nil
	}
	if unknownDevice && page.Total == 0 {
		return unknownDeviceRefusal(fleetAlarmHistoryPath, fleetDeviceNameLeaf, name, scope), nil
	}
	if page.Events == nil {
		page.Events = []managedhub.AlarmHistoryEvent{}
	}
	return plugin.NewResponse(plugin.StatusDone, fleetAlarmHistoryPageDoc{AlarmHistoryPage: page}), nil
}

func parseAlarmListPipeQuery(ops []command.PipeOperation) (managedhub.AlarmListQuery, *plugin.Response) {
	var (
		query    managedhub.AlarmListQuery
		hasLimit bool
	)
	for _, op := range ops {
		switch {
		case strings.EqualFold(op.Name, pipeOpLimit):
			if refusal := applyAlarmListLimit(&query, op.Args); refusal != nil {
				return managedhub.AlarmListQuery{}, refusal
			}
		case strings.EqualFold(op.Name, pipeOpFirst):
			if hasLimit {
				return managedhub.AlarmListQuery{}, duplicateAlarmFirstRefusal(fleetAlarmPath)
			}
			limit, refusal := parseAlarmFirstPipeArg(fleetAlarmPath, op.Args, managedhub.AlarmPageMax)
			if refusal != nil {
				return managedhub.AlarmListQuery{}, refusal
			}
			hasLimit = true
			query.Limit = limit
		default:
			return managedhub.AlarmListQuery{}, plugin.OperatorErrorResponse(opererr.New(
				"unknown fleet alarm pipe operation "+op.Name,
				"show fleet alarm supports | limit (cursor, device, hidden, kind, severity) and | first filters",
				fleetAlarmPath+" | "+pipeOpLimit+" "+pipeOpSeverity+" "+alarmSeverityExample,
			))
		}
	}
	return query, nil
}

func applyAlarmListLimit(query *managedhub.AlarmListQuery, args []string) *plugin.Response {
	key, raw, refusal := requireKeyedPipeArg(fleetAlarmPath, args, fleetAlarmLimitKeys)
	if refusal != nil {
		return refusal
	}
	switch key {
	case pipeOpSeverity:
		if query.Severity != "" && query.Severity != raw {
			return conflictingAlarmFilterRefusal(pipeOpSeverity, query.Severity, raw)
		}
		query.Severity = raw
	case pipeOpKind:
		if query.Kind != "" && query.Kind != raw {
			return conflictingAlarmFilterRefusal(pipeOpKind, query.Kind, raw)
		}
		query.Kind = raw
	case pipeOpDevice:
		if query.Device != "" && query.Device != raw {
			return conflictingAlarmFilterRefusal(pipeOpDevice, query.Device, raw)
		}
		query.Device = raw
	case pipeOpHidden:
		var parsed bool
		switch raw {
		case alarmHiddenTrue:
			parsed = true
		case alarmHiddenFalse:
			parsed = false
		default:
			return plugin.OperatorErrorResponse(unjudgedValueError(fleetAlarmPath, pipeOpHidden, raw))
		}
		if query.Hidden != nil && *query.Hidden != parsed {
			first := alarmHiddenFalse
			if *query.Hidden {
				first = alarmHiddenTrue
			}
			return conflictingAlarmFilterRefusal(pipeOpHidden, first, raw)
		}
		query.Hidden = &parsed
	case pipeOpCursor:
		if query.Cursor != "" {
			return duplicateAlarmCursorRefusal(fleetAlarmPath)
		}
		query.Cursor = raw
	default:
		return plugin.OperatorErrorResponse(opererr.New(
			fleetAlarmPath+": unknown limit key "+key,
			"show fleet alarm supports limit keys cursor, device, hidden, kind, and severity",
			fleetAlarmPath+" | "+pipeOpLimit+" "+pipeOpSeverity+" "+alarmSeverityExample,
		))
	}
	return nil
}

func parseAlarmHistoryPipeQuery(ops []command.PipeOperation) (managedhub.AlarmHistoryQuery, *plugin.Response) {
	var (
		query    managedhub.AlarmHistoryQuery
		hasFirst bool
	)
	for _, op := range ops {
		switch {
		case strings.EqualFold(op.Name, pipeOpLimit):
			key, val, refusal := parseAlarmHistoryLimitArg(op.Args)
			if refusal != nil {
				return managedhub.AlarmHistoryQuery{}, refusal
			}
			switch key {
			case fleetDeviceNameLeaf:
				if query.Device != "" && query.Device != val {
					return managedhub.AlarmHistoryQuery{}, plugin.OperatorErrorResponse(opererr.New(
						fleetAlarmHistoryPath+": conflicting device names "+query.Device+" and "+val,
						"show fleet alarm history reads the retained alarm history of one managed device",
						fleetDeviceLimitFix(fleetAlarmHistoryPath, val),
					))
				}
				query.Device = val
			case pipeOpCursor:
				if query.Cursor != "" {
					return managedhub.AlarmHistoryQuery{}, duplicateAlarmCursorRefusal(fleetAlarmHistoryPath)
				}
				query.Cursor = val
			}
		case strings.EqualFold(op.Name, pipeOpFirst):
			if hasFirst {
				return managedhub.AlarmHistoryQuery{}, duplicateAlarmFirstRefusal(fleetDeviceLimitFix(fleetAlarmHistoryPath, placeholderOr(query.Device, alarmDeviceExample)))
			}
			limit, refusal := parseAlarmFirstPipeArg(fleetDeviceLimitFix(fleetAlarmHistoryPath, placeholderOr(query.Device, alarmDeviceExample)), op.Args, managedhub.AlarmHistoryPageMax)
			if refusal != nil {
				return managedhub.AlarmHistoryQuery{}, refusal
			}
			hasFirst = true
			query.Limit = limit
		default:
			return managedhub.AlarmHistoryQuery{}, plugin.OperatorErrorResponse(opererr.New(
				"unknown fleet alarm history pipe operation "+op.Name,
				"show fleet alarm history supports | limit (name, cursor) and | first filters",
				fleetDeviceLimitFix(fleetAlarmHistoryPath, placeholderOr(query.Device, alarmDeviceExample))+" | "+pipeOpFirst+" "+alarmFirstExample,
			))
		}
	}
	if query.Device == "" {
		return managedhub.AlarmHistoryQuery{}, plugin.OperatorErrorResponse(opererr.New(
			fleetAlarmHistoryPath+": a device name is required",
			"the command reads the retained alarm history of one managed device; run "+fleetDevicesPath+" to list managed devices",
			fleetDeviceLimitFix(fleetAlarmHistoryPath, "<name>"),
		))
	}
	return query, nil
}

func parseAlarmHistoryLimitArg(args []string) (key, val string, refusal *plugin.Response) {
	if len(args) != 2 {
		return "", "", plugin.OperatorErrorResponse(opererr.New(
			fleetAlarmHistoryPath+": limit requires key and value",
			"select one managed device with | limit name <name> or continue a page with | limit cursor <token>",
			fleetDeviceLimitFix(fleetAlarmHistoryPath, alarmDeviceExample),
		))
	}
	key = strings.ToLower(args[0])
	switch key {
	case fleetDeviceNameLeaf, pipeOpCursor:
	default:
		return "", "", plugin.OperatorErrorResponse(opererr.New(
			fleetAlarmHistoryPath+": unknown limit key "+args[0],
			"show fleet alarm history narrows only on keys name and cursor",
			fleetDeviceLimitFix(fleetAlarmHistoryPath, alarmDeviceExample),
		))
	}
	val = strings.TrimSpace(args[1])
	if val == "" {
		return "", "", plugin.OperatorErrorResponse(opererr.New(
			fleetAlarmHistoryPath+": limit "+key+" requires a non-empty value",
			"provide a value for | limit "+key,
			fleetDeviceLimitFix(fleetAlarmHistoryPath, alarmDeviceExample),
		))
	}
	return key, val, nil
}

func parseAlarmFirstPipeArg(cmdPath string, args []string, maxLimit int) (int, *plugin.Response) {
	raw, refusal := requireSinglePipeArg(cmdPath, pipeOpFirst, args, alarmFirstExample)
	if refusal != nil {
		return 0, refusal
	}
	n, convErr := strconv.Atoi(raw)
	if convErr != nil {
		return 0, invalidAlarmFirstRefusal(cmdPath, raw, maxLimit)
	}
	if n < 1 {
		return 0, invalidAlarmFirstRefusal(cmdPath, raw, maxLimit)
	}
	if n > maxLimit {
		return 0, invalidAlarmFirstRefusal(cmdPath, raw, maxLimit)
	}
	return n, nil
}

func conflictingAlarmFilterRefusal(filterName, first, second string) *plugin.Response {
	var what, why, fix textbuf.Buffer
	what.Str("conflicting alarm ").Str(filterName).Str(" filters ").Str(first).Str(" and ").Str(second)
	why.Str(fleetAlarmPath).Str(" accepts one ").Str(filterName).Str(" filter")
	fix.Str(fleetAlarmPath).Str(" | ").Str(pipeOpLimit).Byte(' ').Str(filterName).Byte(' ').Str(second)
	return plugin.OperatorErrorResponse(opererr.New(what.String(), why.String(), fix.String()))
}

func duplicateAlarmCursorRefusal(cmdPath string) *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		"cannot specify cursor more than once",
		"an alarm query continues from a single page cursor",
		cmdPath,
	))
}

func duplicateAlarmFirstRefusal(cmdPath string) *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		"cannot specify first more than once",
		"an alarm query accepts one page size",
		cmdPath+" | "+pipeOpFirst+" "+alarmFirstExample,
	))
}

func invalidAlarmFirstRefusal(cmdPath, raw string, maxLimit int) *plugin.Response {
	var why textbuf.Buffer
	why.Str("first must be an integer between 1 and ").Int(int64(maxLimit))
	return plugin.OperatorErrorResponse(opererr.New(
		"invalid alarm page size "+raw,
		why.String(),
		cmdPath+" | "+pipeOpFirst+" "+alarmFirstExample,
	))
}

func alarmQueryRefusal(path string, cause error) *plugin.Response {
	if opErr, ok := errors.AsType[*opererr.Error](cause); ok {
		return plugin.OperatorErrorResponse(opErr)
	}
	if errors.Is(cause, managedhub.ErrManagedNotServing) {
		return plugin.OperatorErrorResponse(opererr.Wrap(cause,
			path+": unable to read fleet alarms",
			"the hub is not serving managed devices",
			exampleShowDoctor,
		))
	}
	return plugin.OperatorErrorResponse(opererr.Wrap(cause,
		path+": unable to read fleet alarms",
		"the hub could not answer the fleet alarm query",
		exampleShowDoctor,
	))
}
