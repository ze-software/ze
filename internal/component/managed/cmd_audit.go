// Design: docs/architecture/fleet-config.md -- centralized hub-side fleet audit log query command and pipes
// Design: docs/architecture/api/commands.md -- show fleet audit command contract
// Related: register.go -- init invokes registerAuditCommands
// Related: cmd_devices.go -- shared unheldDeviceRefusal and listedNames helpers
// Related: cmd_history.go -- shared pipeOpDevice, pipeOpUntil, and requireSinglePipeArg helpers
// Related: cmd_alarms.go -- shared cursor, first and has-more names, and alarmDeviceExample
// Related: limit_keys.go -- limitKeySet declares the keyed limit pipe keys

package managed

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	fleetAuditPath = "show fleet audit"
	wireFleetAudit = "ze-managed:show-fleet-audit"

	pipeOpType    = "type"
	pipeOpSince   = "since"
	pipeOpActor   = "actor"
	pipeOpOutcome = "outcome"
	pipeOpTask    = "task"
	pipeOpCount   = "count"

	colAuditEntries = "entries"

	auditDeviceExample = alarmDeviceExample
	auditTypeExample   = managedhub.FleetAuditConfigFetch
	auditTimeExample   = "2026-11-28T00:00:00Z"
	auditActorExample  = "service:managed-hub"
	auditFirstExample  = "100"

	// fleetAuditPageMax is the most entries one answer holds, and the page
	// size when the operator types no `| first`.
	fleetAuditPageMax = 1000
)

// fleetAuditLimitKeys declares the `| limit` keys of show fleet audit, the
// value kind of each, and the example each refusal shows. A cursor is copied
// from an answer and never typed from an example, so its fix is a `| first <n>`
// page, whose answer gives one.
var fleetAuditLimitKeys = newLimitKeySet(pipeOpDevice,
	limitExample(pipeOpActor, command.ValueKindName, auditActorExample),
	limitKey{name: pipeOpCursor, kind: valueKindPageToken, fix: pipeOpFirst + " " + auditFirstExample},
	limitExample(pipeOpDevice, command.ValueKindName, auditDeviceExample),
	limitExample(pipeOpOutcome, valueKindFleetAuditOutcome, managedhub.FleetAuditOutcomeRejected),
	limitExample(pipeOpSince, valueKindFleetAuditTime, auditTimeExample),
	limitExample(pipeOpTask, valueKindFleetTaskID, taskIDExample),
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

// fleetAuditPageDoc is the envelope `show fleet audit` answers. Its single row
// set (`entries`) is always a non-nil slice, so generic pipe operators act on
// the rows of the page.
type fleetAuditPageDoc struct {
	plugin.DataMarker
	Entries []fleetAuditRow `json:"entries"`
	// HasMore says older entries match beyond this page.
	HasMore bool `json:"has-more"`
	// Cursor is the seq of the last entry, for `| limit cursor`, and is absent
	// on the last page.
	Cursor string `json:"cursor,omitempty"`
}

// fleetAuditRequest is one parsed `show fleet audit` line. first is the page
// size the operator typed, zero for none. count asks how many entries match in
// place of the entries.
type fleetAuditRequest struct {
	query managedhub.FleetAuditQuery
	first int
	count bool
}

func registerAuditCommands() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: wireFleetAudit, Handler: handleFleetAudit},
	)

	command.RegisterShape([]string{fleetAuditPath}, command.ShapeTab)
	command.RegisterColumns([]string{fleetAuditPath},
		command.ColumnOrder{colAlarmHasMore, pipeOpCursor, colAuditEntries},
		command.ColumnOrder{
			"seq", "event-time", "receipt-time", pipeOpType, pipeOpDevice, pipeOpActor, "surface",
			pipeOpOutcome, "version", "previous-version", "diagnostic-code", "summary", "metadata",
		},
	)
	command.RegisterAddressFields([]string{fleetAuditPath})
	command.RegisterPipeFilters([]string{fleetAuditPath},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow fleet audit entries by actor, cursor, device, outcome, since, type, or until",
			Argument:    command.ArgText,
			Keys:        fleetAuditLimitKeys.names(),
			KeyKinds:    fleetAuditLimitKeys.kinds(),
		},
		command.PipeFilter{Name: pipeOpFirst, Description: "Limit fleet audit entries returned per page (1 to 1000)", Argument: command.ArgCount},
		command.PipeFilter{Name: pipeOpCount, Description: "Count every matching fleet audit entry, not one page of them", Argument: command.ArgNone},
	)
	// One word after the command names a device:
	// `show fleet audit edge-01` runs as `| limit device edge-01`.
	command.RegisterDefaultSelector([]string{fleetAuditPath}, command.SelectByKey(pipeOpDevice))
}

func handleFleetAudit(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	request, refusal := parseAuditPipeQuery(validated.PipeOperations())
	if refusal != nil {
		return refusal, nil
	}

	scope := managedhub.ResolveFleetDeviceScope(ctx)
	if request.count {
		return countFleetAudit(scope, request), nil
	}
	return pageFleetAudit(scope, request), nil
}

// pageFleetAudit answers one page of matching entries, newest first. It reads
// one entry past the page to learn whether more match.
func pageFleetAudit(scope managedhub.FleetDeviceScope, request fleetAuditRequest) *plugin.Response {
	size := request.first
	if size == 0 {
		size = fleetAuditPageMax
	}
	query := request.query
	query.Limit = size + 1
	entries, err := managedhub.ManagedAuditQuery(scope, query)
	if err != nil {
		return auditQueryRefusal(err)
	}
	if len(entries) == 0 {
		if refusal := unheldAuditRefusal(scope, query); refusal != nil {
			return refusal
		}
	}

	doc := fleetAuditPageDoc{HasMore: len(entries) > size}
	if doc.HasMore {
		entries = entries[:size]
		doc.Cursor = textbuf.StringUint(entries[size-1].Seq)
	}
	doc.Entries = make([]fleetAuditRow, 0, len(entries))
	for i := range entries {
		doc.Entries = append(doc.Entries, auditRowFromEntry(&entries[i]))
	}
	return plugin.NewResponse(plugin.StatusDone, doc)
}

// countFleetAudit answers how many entries match, in the shape the generic
// `| count` answers. The page bound does not apply, because a count of one page
// would read as the count of the log. A `| first <n>` the operator typed does:
// the count is then of those n entries at most.
func countFleetAudit(scope managedhub.FleetDeviceScope, request fleetAuditRequest) *plugin.Response {
	query := request.query
	query.Limit = request.first
	count, err := managedhub.ManagedAuditCount(scope, query)
	if err != nil {
		return auditQueryRefusal(err)
	}
	if count == 0 {
		if refusal := unheldAuditRefusal(scope, query); refusal != nil {
			return refusal
		}
	}
	return plugin.NewResponse(plugin.StatusDone, plugin.Map{pipeOpCount: count})
}

// unheldAuditRefusal judges the names of a query that matched nothing: a device
// or an actor the caller sees nowhere is refused, so a mistyped name never reads
// as one that did nothing. It answers nil when both are held, and the empty
// answer then means nothing matched.
func unheldAuditRefusal(scope managedhub.FleetDeviceScope, query managedhub.FleetAuditQuery) *plugin.Response {
	if refusal := unheldAuditDeviceRefusal(scope, query.Device); refusal != nil {
		return refusal
	}
	return unheldAuditActorRefusal(scope, query.Actor)
}

// unheldAuditActorRefusal refuses an actor no entry the caller may see names,
// whatever the other filters of the line, and lists actors those entries do
// name. An actor of hidden entries alone gets the same text as one the log does
// not hold.
func unheldAuditActorRefusal(scope managedhub.FleetDeviceScope, actor string) *plugin.Response {
	if actor == "" {
		return nil
	}
	actors, err := managedhub.ManagedAuditActors(scope)
	if err != nil {
		return auditQueryRefusal(err)
	}
	if slices.Contains(actors, actor) {
		return nil
	}

	// The typed value is masked as every echo of a line is, because a secret can
	// be typed in the place of a name.
	var problem, why, fix textbuf.Buffer
	problem.Str(fleetAuditPath).Str(" holds no actor ").Quoted(redact.Command(actor))
	words := make([]string, 0, len(actors))
	for _, name := range actors {
		words = append(words, configtext.QuoteCommandWord(name))
	}
	why.Str("no fleet audit entry you may see names this actor; ").
		Str(listedNames("the actors those entries name are ", "you may see no entry now", words))
	fix.Str(fleetAuditPath)
	if len(words) > 0 {
		fix.Str(" | ").Str(pipeOpLimit).Byte(' ').Str(pipeOpActor).Byte(' ').Str(words[0])
	}
	return plugin.OperatorErrorResponse(opererr.New(problem.String(), why.String(), fix.String()))
}

// unheldAuditDeviceRefusal refuses the device an operator named when the hub
// holds no such device, or hides it from the caller, and answers nil otherwise.
// Both cases get the same text, so the answer tells no caller that a hidden
// device exists.
func unheldAuditDeviceRefusal(scope managedhub.FleetDeviceScope, device string) *plugin.Response {
	if device == "" {
		return nil
	}
	refusal, refused, err := unheldDeviceRefusal(fleetAuditPath, []string{device}, scope)
	if err != nil {
		return auditQueryRefusal(err)
	}
	if refused {
		return refusal
	}
	return nil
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

func parseAuditPipeQuery(ops []command.PipeOperation) (fleetAuditRequest, *plugin.Response) {
	var request fleetAuditRequest
	for _, op := range ops {
		switch {
		case strings.EqualFold(op.Name, pipeOpLimit):
			if refusal := applyAuditLimit(&request.query, op.Args); refusal != nil {
				return fleetAuditRequest{}, refusal
			}
		case strings.EqualFold(op.Name, pipeOpFirst):
			if request.first != 0 {
				return fleetAuditRequest{}, duplicateAuditFirstRefusal()
			}
			first, refusal := parseAuditFirst(op.Args)
			if refusal != nil {
				return fleetAuditRequest{}, refusal
			}
			request.first = first
		case strings.EqualFold(op.Name, pipeOpCount):
			request.count = true
		default:
			return fleetAuditRequest{}, unknownAuditOperationRefusal("unknown fleet audit pipe operation " + op.Name)
		}
	}
	if auditTimesReversed(&request.query) {
		return fleetAuditRequest{}, plugin.OperatorErrorResponse(opererr.New(
			"reversed fleet audit time range",
			"the upper time bound (until) must be at or after the lower time bound (since)",
			fleetAuditPath+" | "+pipeOpLimit+" "+pipeOpSince+" "+auditTimeExample,
		))
	}
	return request, nil
}

// applyAuditLimit adds one `| limit <key> <value>` to query.
func applyAuditLimit(query *managedhub.FleetAuditQuery, args []string) *plugin.Response {
	key, raw, refusal := requireKeyedPipeArg(fleetAuditPath, args, fleetAuditLimitKeys)
	if refusal != nil {
		return refusal
	}
	switch key {
	case pipeOpDevice:
		return setAuditFilter(&query.Device, pipeOpDevice, raw)
	case pipeOpType:
		return setAuditFilter(&query.Type, pipeOpType, raw)
	case pipeOpActor:
		return setAuditFilter(&query.Actor, pipeOpActor, raw)
	case pipeOpOutcome:
		return setAuditFilter(&query.Outcome, pipeOpOutcome, raw)
	case pipeOpTask:
		return setAuditFilter(&query.Task, pipeOpTask, raw)
	case pipeOpSince:
		return setAuditTime(&query.Since, pipeOpSince, "lower", raw)
	case pipeOpUntil:
		return setAuditTime(&query.Until, pipeOpUntil, "upper", raw)
	case pipeOpCursor:
		return setAuditCursor(&query.Cursor, raw)
	default:
		return unknownAuditOperationRefusal(fleetAuditPath + ": unknown limit key " + key)
	}
}

func setAuditFilter(held *string, key, raw string) *plugin.Response {
	if *held != "" && *held != raw {
		return conflictingAuditFilterRefusal(key, *held, raw)
	}
	*held = raw
	return nil
}

func setAuditTime(held *time.Time, key, bound, raw string) *plugin.Response {
	if !held.IsZero() {
		return duplicateAuditTimeRefusal(key, bound)
	}
	ts, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return plugin.OperatorErrorResponse(unjudgedValueError(fleetAuditPath, key, raw))
	}
	*held = ts.UTC()
	return nil
}

// setAuditCursor reads a cursor an earlier answer gave: a sequence number, and
// never zero, which no entry has.
func setAuditCursor(held *uint64, raw string) *plugin.Response {
	if *held != 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"cannot specify "+pipeOpCursor+" more than once",
			"a fleet audit page continues from one cursor",
			fleetAuditPath+" | "+pipeOpFirst+" "+auditFirstExample,
		))
	}
	seq, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return invalidAuditCursorRefusal(raw)
	}
	if seq == 0 {
		return invalidAuditCursorRefusal(raw)
	}
	*held = seq
	return nil
}

func parseAuditFirst(args []string) (int, *plugin.Response) {
	raw, refusal := requireSinglePipeArg(fleetAuditPath, pipeOpFirst, args, auditFirstExample)
	if refusal != nil {
		return 0, refusal
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, invalidAuditFirstRefusal(raw)
	}
	if n < 1 {
		return 0, invalidAuditFirstRefusal(raw)
	}
	if n > fleetAuditPageMax {
		return 0, invalidAuditFirstRefusal(raw)
	}
	return n, nil
}

// auditTimesReversed reports whether both time bounds are set and the upper one
// is before the lower one.
func auditTimesReversed(query *managedhub.FleetAuditQuery) bool {
	if query.Since.IsZero() {
		return false
	}
	if query.Until.IsZero() {
		return false
	}
	return query.Until.Before(query.Since)
}

func unknownAuditOperationRefusal(problem string) *plugin.Response {
	var why textbuf.Buffer
	why.Str(fleetAuditPath).Str(" supports | limit with keys ").Join(fleetAuditLimitKeys.names(), ", ").
		Str("; | first <n>; and | count")
	return plugin.OperatorErrorResponse(opererr.New(problem, why.String(),
		fleetAuditPath+" | "+pipeOpLimit+" "+pipeOpDevice+" "+auditDeviceExample,
	))
}

func invalidAuditCursorRefusal(raw string) *plugin.Response {
	var problem textbuf.Buffer
	problem.Str("invalid fleet audit cursor ").Quoted(raw)
	return plugin.OperatorErrorResponse(opererr.New(problem.String(),
		"a cursor is the number the cursor field of an earlier answer gave, copied unchanged",
		fleetAuditPath+" | "+pipeOpFirst+" "+auditFirstExample,
	))
}

func duplicateAuditFirstRefusal() *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		"cannot specify "+pipeOpFirst+" more than once",
		"a fleet audit answer has one page size",
		fleetAuditPath+" | "+pipeOpFirst+" "+auditFirstExample,
	))
}

func invalidAuditFirstRefusal(raw string) *plugin.Response {
	var problem, why textbuf.Buffer
	problem.Str("invalid fleet audit page size ").Quoted(raw)
	why.Str("one answer holds 1 to ").Int(fleetAuditPageMax).
		Str(" entries; continue an answer whose has-more is true with | limit cursor <cursor>")
	return plugin.OperatorErrorResponse(opererr.New(problem.String(), why.String(),
		fleetAuditPath+" | "+pipeOpFirst+" "+auditFirstExample,
	))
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
