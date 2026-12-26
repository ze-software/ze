// Design: docs/architecture/fleet-config.md -- centralized hub-side fleet audit log query command and pipes
// Design: docs/architecture/api/commands.md -- show fleet audit command contract
// Related: register.go -- init invokes registerAuditCommands
// Related: cmd_history.go -- shared pipeOpDevice, pipeOpUntil, and requireSinglePipeArg helpers
// Related: cmd_alarms.go -- shared alarmDeviceExample constant
// Related: limit_keys.go -- limitKeySet declares the keyed limit pipe keys

package managed

import (
	"errors"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	fleetAuditPath = "show fleet audit"
	wireFleetAudit = "ze-managed:show-fleet-audit"

	pipeOpType  = "type"
	pipeOpSince = "since"

	auditDeviceExample = alarmDeviceExample
	auditTypeExample   = managedhub.FleetAuditConfigFetch
	auditTimeExample   = "2026-11-28T00:00:00Z"
)

// fleetAuditLimitKeys declares the `| limit` keys of show fleet audit, the
// value kind of each, and the example each refusal shows.
var fleetAuditLimitKeys = newLimitKeySet(pipeOpDevice,
	limitExample(pipeOpDevice, command.ValueKindName, auditDeviceExample),
	limitExample(pipeOpSince, valueKindFleetAuditTime, auditTimeExample),
	limitExample(pipeOpType, valueKindAuditType, auditTypeExample),
	limitExample(pipeOpUntil, valueKindFleetAuditTime, auditTimeExample),
)

// fleetAuditRow is one structured audit entry returned by `show fleet audit`.
type fleetAuditRow struct {
	Seq             uint64            `json:"seq"`
	EventTime       string            `json:"event-time"`
	ReceiptTime     string            `json:"receipt-time"`
	Type            string            `json:"type"`
	Device          string            `json:"device,omitempty"`
	Actor           string            `json:"actor"`
	Surface         string            `json:"surface"`
	Outcome         string            `json:"outcome"`
	Version         string            `json:"version,omitempty"`
	PreviousVersion string            `json:"previous-version,omitempty"`
	DiagnosticCode  string            `json:"diagnostic-code,omitempty"`
	Summary         string            `json:"summary,omitempty"`
	Metadata        map[string]string `json:"metadata,omitempty"`
}

func registerAuditCommands() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: wireFleetAudit, Handler: handleFleetAudit},
	)

	command.RegisterShape([]string{fleetAuditPath}, command.ShapeTab)
	command.RegisterColumns([]string{fleetAuditPath}, command.ColumnOrder{
		"seq", "event-time", "receipt-time", pipeOpType, pipeOpDevice, "actor", "surface",
		"outcome", "version", "previous-version", "diagnostic-code", "summary", "metadata",
	})
	command.RegisterAddressFields([]string{fleetAuditPath})
	command.RegisterPipeFilters([]string{fleetAuditPath},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow fleet audit entries by device, since, type, or until",
			Argument:    command.ArgText,
			Keys:        fleetAuditLimitKeys.names(),
			KeyKinds:    fleetAuditLimitKeys.kinds(),
		},
	)
	// One word after the command names a device:
	// `show fleet audit edge-01` runs as `| limit device edge-01`.
	command.RegisterDefaultSelector([]string{fleetAuditPath}, command.SelectByKey(pipeOpDevice))
}

func handleFleetAudit(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	query, refusal := parseAuditPipeQuery(validated.PipeOperations())
	if refusal != nil {
		return refusal, nil
	}

	scope := managedhub.ResolveFleetDeviceScope(ctx)
	entries, err := managedhub.ManagedAuditQuery(scope, query)
	if err != nil {
		return auditQueryRefusal(err), nil
	}
	if len(entries) == 0 && query.Device != "" {
		refusal, refused, regErr := unheldDeviceRefusal(fleetAuditPath, []string{query.Device}, scope)
		if regErr != nil {
			return auditQueryRefusal(regErr), nil
		}
		if refused {
			return refusal, nil
		}
	}

	rows := make([]fleetAuditRow, 0, len(entries))
	for i := range entries {
		rows = append(rows, auditRowFromEntry(&entries[i]))
	}
	return plugin.NewResponse(plugin.StatusDone, plugin.Map{"entries": rows}), nil
}

func auditRowFromEntry(e *managedhub.FleetAuditEntry) fleetAuditRow {
	return fleetAuditRow{
		Seq:             e.Seq,
		EventTime:       e.EventTime.UTC().Format(time.RFC3339Nano),
		ReceiptTime:     e.ReceiptTime.UTC().Format(time.RFC3339Nano),
		Type:            e.Type,
		Device:          e.Device,
		Actor:           e.Actor,
		Surface:         e.Surface,
		Outcome:         e.Outcome,
		Version:         e.Version,
		PreviousVersion: e.PreviousVersion,
		DiagnosticCode:  e.DiagnosticCode,
		Summary:         e.Summary,
		Metadata:        e.Metadata,
	}
}

func parseAuditPipeQuery(ops []command.PipeOperation) (managedhub.FleetAuditQuery, *plugin.Response) {
	var query managedhub.FleetAuditQuery
	for _, op := range ops {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			return managedhub.FleetAuditQuery{}, plugin.OperatorErrorResponse(opererr.New(
				"unknown fleet audit pipe operation "+op.Name,
				"show fleet audit supports | limit with keys device, type, since, and until",
				fleetAuditPath+" | "+pipeOpLimit+" "+pipeOpDevice+" "+auditDeviceExample,
			))
		}
		key, raw, refusal := requireKeyedPipeArg(fleetAuditPath, op.Args, fleetAuditLimitKeys)
		if refusal != nil {
			return managedhub.FleetAuditQuery{}, refusal
		}
		switch key {
		case pipeOpDevice:
			if query.Device != "" && query.Device != raw {
				return managedhub.FleetAuditQuery{}, conflictingAuditFilterRefusal(pipeOpDevice, query.Device, raw)
			}
			query.Device = raw
		case pipeOpType:
			if query.Type != "" && query.Type != raw {
				return managedhub.FleetAuditQuery{}, conflictingAuditFilterRefusal(pipeOpType, query.Type, raw)
			}
			query.Type = raw
		case pipeOpSince:
			if !query.Since.IsZero() {
				return managedhub.FleetAuditQuery{}, duplicateAuditTimeRefusal(pipeOpSince, "lower")
			}
			ts, parseErr := time.Parse(time.RFC3339Nano, raw)
			if parseErr != nil {
				return managedhub.FleetAuditQuery{}, plugin.OperatorErrorResponse(unjudgedValueError(fleetAuditPath, pipeOpSince, raw))
			}
			query.Since = ts.UTC()
		case pipeOpUntil:
			if !query.Until.IsZero() {
				return managedhub.FleetAuditQuery{}, duplicateAuditTimeRefusal(pipeOpUntil, "upper")
			}
			ts, parseErr := time.Parse(time.RFC3339Nano, raw)
			if parseErr != nil {
				return managedhub.FleetAuditQuery{}, plugin.OperatorErrorResponse(unjudgedValueError(fleetAuditPath, pipeOpUntil, raw))
			}
			query.Until = ts.UTC()
		default:
			return managedhub.FleetAuditQuery{}, plugin.OperatorErrorResponse(opererr.New(
				fleetAuditPath+": unknown limit key "+key,
				"show fleet audit supports limit keys device, type, since, and until",
				fleetAuditPath+" | "+pipeOpLimit+" "+pipeOpDevice+" "+auditDeviceExample,
			))
		}
	}
	if !query.Since.IsZero() {
		if !query.Until.IsZero() {
			if query.Until.Before(query.Since) {
				return managedhub.FleetAuditQuery{}, plugin.OperatorErrorResponse(opererr.New(
					"reversed fleet audit time range",
					"the upper time bound (until) must be at or after the lower time bound (since)",
					fleetAuditPath+" | "+pipeOpLimit+" "+pipeOpSince+" "+auditTimeExample,
				))
			}
		}
	}
	return query, nil
}

func conflictingAuditFilterRefusal(filterName, first, second string) *plugin.Response {
	var what, why, fix textbuf.Buffer
	what.Str("conflicting fleet audit ").Str(filterName).Str(" filters ").Str(first).Str(" and ").Str(second)
	why.Str(fleetAuditPath).Str(" accepts one ").Str(filterName).Str(" filter")
	fix.Str(fleetAuditPath).Str(" | ").Str(pipeOpLimit).Byte(' ').Str(filterName).Byte(' ').Str(second)
	return plugin.OperatorErrorResponse(opererr.New(what.String(), why.String(), fix.String()))
}

func duplicateAuditTimeRefusal(opName, bound string) *plugin.Response {
	var what, why, fix textbuf.Buffer
	what.Str("cannot specify ").Str(opName).Str(" more than once")
	why.Str("a fleet audit query accepts one ").Str(bound).Str(" time bound")
	fix.Str(fleetAuditPath).Str(" | ").Str(pipeOpLimit).Byte(' ').Str(opName).Byte(' ').Str(auditTimeExample)
	return plugin.OperatorErrorResponse(opererr.New(what.String(), why.String(), fix.String()))
}

func auditQueryRefusal(cause error) *plugin.Response {
	if opErr, ok := errors.AsType[*opererr.Error](cause); ok {
		return plugin.OperatorErrorResponse(opErr)
	}
	if errors.Is(cause, managedhub.ErrManagedNotServing) {
		return plugin.OperatorErrorResponse(opererr.Wrap(cause,
			fleetAuditPath+": unable to read fleet audit log",
			"the hub is not serving managed devices",
			exampleShowDoctor,
		))
	}
	return plugin.OperatorErrorResponse(opererr.Wrap(cause,
		fleetAuditPath+": unable to read fleet audit log",
		"the hub could not answer the fleet audit query",
		exampleShowDoctor,
	))
}
