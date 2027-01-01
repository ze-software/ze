// Design: docs/architecture/fleet-config.md -- hub-side fleet metric history query commands and pipes
// Design: docs/architecture/api/commands.md -- show fleet sample latest, series, and storage
// Related: register.go -- init invokes registerHistoryCommands
// Related: cmd_devices.go -- shared splitFleetLabel helper
// Related: limit_keys.go -- limitKeySet declares the keyed limit pipe keys

package managed

import (
	"errors"
	"strconv"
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
	fleetSampleLatestPath  = "show fleet sample latest"
	fleetSampleSeriesPath  = "show fleet sample series"
	fleetSampleStoragePath = "show fleet sample storage"

	wireFleetSampleLatest  = "ze-managed:show-fleet-sample-latest"
	wireFleetSampleSeries  = "ze-managed:show-fleet-sample-series"
	wireFleetSampleStorage = "ze-managed:show-fleet-sample-storage"

	pipeOpDevice      = "device"
	pipeOpLabel       = "label"
	pipeOpLabelAbsent = "label-absent"
	pipeOpDeclared    = "declared"
	pipeOpVersion     = "version"
	pipeOpFigure      = "figure"
	pipeOpReduce      = "reduce"
	pipeOpRank        = "rank"
	pipeOpFrom        = "from"
	pipeOpUntil       = "until"
	pipeOpPoints      = "points"

	sampleFigureExample      = "cpu-used"
	sampleLabelExample       = "region=west"
	sampleLabelAbsentExample = "region"
	sampleDeclaredExample    = "true"
	sampleVersionExample     = "1.0.0"
	sampleFromExample        = "2026-11-24T00:00:00Z"
	sampleUntilExample       = "2026-11-25T00:00:00Z"
)

// fleetSampleLatestLimitKeys and fleetSampleSeriesLimitKeys declare the
// `| limit` keys of the two sample commands, the value kind of each, and the
// example each refusal shows. `rank` names a figure to rank by, so it is a
// sample figure like `figure`.
var (
	fleetSampleLatestLimitKeys = newLimitKeySet(pipeOpFigure,
		limitExample(pipeOpDevice, command.ValueKindName, alarmDeviceExample),
		limitExample(pipeOpFigure, valueKindSampleFigure, sampleFigureExample),
		limitExample(pipeOpLabel, valueKindFleetLabel, sampleLabelExample),
		limitExample(pipeOpRank, valueKindSampleFigure, sampleFigureExample),
	)
	fleetSampleSeriesLimitKeys = newLimitKeySet(pipeOpFigure,
		limitExample(pipeOpDeclared, command.ValueKindBoolean, sampleDeclaredExample),
		limitExample(pipeOpDevice, command.ValueKindName, alarmDeviceExample),
		limitExample(pipeOpFigure, valueKindSampleFigure, sampleFigureExample),
		limitExample(pipeOpFrom, valueKindSampleTime, sampleFromExample),
		limitExample(pipeOpLabel, valueKindFleetLabel, sampleLabelExample),
		limitExample(pipeOpLabelAbsent, command.ValueKindName, sampleLabelAbsentExample),
		limitExample(pipeOpUntil, valueKindSampleTime, sampleUntilExample),
		limitExample(pipeOpVersion, command.ValueKindName, sampleVersionExample),
	)
)

// fleetHistoryStorageDoc is the structured document answered by
// `show fleet sample storage`.
type fleetHistoryStorageDoc struct {
	plugin.DataMarker
	managedhub.HistoryStorageStatus
}

type latestPipeStep struct {
	op  string
	arg string
}

type latestPipePlan struct {
	device string
	// devices is every device the line named, for the unknown-device refusal
	// of an answer with no rows.
	devices          []string
	labels           map[string]string
	impossibleDevice bool
	hasReduce        bool
	hasRank          bool
	singleFigure     string
	multipleFigures  bool
	steps            []latestPipeStep
}

type seriesPipePlan struct {
	query      managedhub.HistorySeriesQuery
	impossible bool
	// devices is every device the line named, for the unknown-device refusal
	// of an answer with no rows.
	devices []string
}

func registerHistoryCommands() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: wireFleetSampleLatest, Handler: handleFleetSampleLatest},
		plugindispatch.RPCRegistration{WireMethod: wireFleetSampleSeries, Handler: handleFleetSampleSeries},
		plugindispatch.RPCRegistration{WireMethod: wireFleetSampleStorage, Handler: handleFleetSampleStorage},
	)

	command.RegisterShape([]string{fleetSampleLatestPath}, command.ShapeTab)
	command.RegisterShape([]string{fleetSampleSeriesPath}, command.ShapeTab)
	command.RegisterShape([]string{fleetSampleStoragePath}, command.ShapeDoc)
	command.RegisterAddressFields([]string{fleetSampleLatestPath, fleetSampleSeriesPath, fleetSampleStoragePath})

	command.RegisterColumns([]string{fleetSampleLatestPath},
		command.ColumnOrder{
			pipeOpDevice, colStatus, connectionUp, "declared", "has-report",
			colReceivedAt, "age-seconds", "device-time", colLabels, "figures", "unsupported",
		},
		command.ColumnOrder{
			"figure", "unit", "aggregation", "value", "ratio", "contributors", "missing",
		},
	)
	command.RegisterColumns([]string{fleetSampleSeriesPath}, command.ColumnOrder{
		pipeOpDevice, "figure", "unit", "resolution", "start", "end", "value", "sum", "max",
		"ratio", "count", "observed-minutes", "total-minutes", "coverage", "gap",
		"contributors", "missing", "whole-period", "part-period", colLabels,
	})
	command.RegisterColumns([]string{fleetSampleStoragePath},
		command.ColumnOrder{
			"whole-hub", "interval-seconds", "configured-retention-days", "effective-retention-seconds",
			"used-bytes", "hub-budget-bytes", "device-budget-bytes", "capacity-pressure",
			"oldest-sample", "device-count", "last-checkpoint-at", "last-checkpoint-age-seconds",
			"checkpoint-failed", "last-checkpoint-error", "corrupt-shards",
			"rejected-reports", "rate-limited-reports", "devices",
		},
		command.ColumnOrder{
			pipeOpDevice, "used-bytes", "latest-bytes", "shard-bytes",
			"oldest-sample", "newest-sample", "capacity-pressure", "effective-retention-seconds",
		},
	)

	command.RegisterPipeFilters([]string{fleetSampleLatestPath},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow or rank latest observations by device, figure, label, or rank",
			Argument:    command.ArgText,
			Keys:        fleetSampleLatestLimitKeys.names(),
			KeyKinds:    fleetSampleLatestLimitKeys.kinds(),
		},
		command.PipeFilter{Name: pipeOpReduce, Description: "Fold selected observations across matching devices", Argument: command.ArgNone},
	)
	command.RegisterPipeFilters([]string{fleetSampleSeriesPath},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow series observations by declared, device, figure, from, label, label-absent, until, or version",
			Argument:    command.ArgText,
			Keys:        fleetSampleSeriesLimitKeys.names(),
			KeyKinds:    fleetSampleSeriesLimitKeys.kinds(),
		},
		command.PipeFilter{
			Name:        pipeOpReduce,
			Description: "Fold matching devices per figure across whole UTC sampling slots: sums and ratios weight contributors by k/K when missing more than one of K active slots, max is omitted if any active minute lacks a contributor, whole-period/part-period count contributors against all S period slots (including empty ones), and partial or missing devices mean totals can read low",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpPoints,
			Description: "Ceiling on output points (1 to 2112): set periods widen to whole UTC sampling slots using the longest interval in range across the 1-day seam, and single-device native slots group by equal time windows across the seam",
			Argument:    command.ArgCount,
		},
	)
	// One word after either sample command names a device:
	// `show fleet sample latest edge-01` runs as `| limit device edge-01`.
	command.RegisterDefaultSelector([]string{fleetSampleLatestPath, fleetSampleSeriesPath}, command.SelectByKey(pipeOpDevice))
	command.RegisterPipeFilters([]string{fleetSampleStoragePath})
}

func handleFleetSampleLatest(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	plan, refusal := parseLatestPipePlan(validated.PipeOperations())
	if refusal != nil {
		return refusal, nil
	}

	scope := managedhub.ResolveFleetDeviceScope(ctx)
	filter := managedhub.HistoryLatestFilter{
		Device: plan.device,
		Labels: plan.labels,
	}
	if !plan.hasReduce && !plan.hasRank && !plan.multipleFigures && plan.singleFigure != "" {
		filter.Figure = plan.singleFigure
	}

	rows, err := managedhub.ManagedHistoryLatest(scope, filter)
	if err != nil {
		return historyQueryRefusal(fleetSampleLatestPath, err), nil
	}
	if plan.impossibleDevice {
		rows = nil
	}
	if len(rows) == 0 {
		refusal, refused, regErr := unheldDeviceRefusal(fleetSampleLatestPath, plan.devices, scope)
		if regErr != nil {
			return historyQueryRefusal(fleetSampleLatestPath, regErr), nil
		}
		if refused {
			return refusal, nil
		}
	}

	var (
		selectedFigure string
		figureEmpty    bool
		reduced        bool
		reducedRows    []managedhub.HistoryLatestReducedRow
	)
	for _, step := range plan.steps {
		switch step.op {
		case pipeOpFigure:
			if reduced {
				reducedRows = filterReducedLatestByFigure(reducedRows, step.arg)
				continue
			}
			if selectedFigure != "" && selectedFigure != step.arg {
				figureEmpty = true
				continue
			}
			selectedFigure = step.arg
		case pipeOpRank:
			if figureEmpty {
				rows = nil
				continue
			}
			if selectedFigure != "" && selectedFigure != step.arg {
				rows = nil
				continue
			}
			rows, err = managedhub.RankLatestRows(rows, step.arg)
			if err != nil {
				return historyQueryRefusal(fleetSampleLatestPath, err), nil
			}
		case pipeOpReduce:
			reduced = true
			if figureEmpty {
				reducedRows = []managedhub.HistoryLatestReducedRow{}
				continue
			}
			reducedRows, err = managedhub.ReduceLatestRows(rows, selectedFigure)
			if err != nil {
				return historyQueryRefusal(fleetSampleLatestPath, err), nil
			}
		}
	}

	if reduced {
		if reducedRows == nil {
			reducedRows = []managedhub.HistoryLatestReducedRow{}
		}
		return plugin.NewResponse(plugin.StatusDone, plugin.Slice[managedhub.HistoryLatestReducedRow](reducedRows)), nil
	}

	if figureEmpty {
		for i := range rows {
			rows[i].Figures = nil
		}
	} else if selectedFigure != "" && filter.Figure == "" {
		narrowLatestRowsToFigure(rows, selectedFigure)
	}
	if rows == nil {
		rows = []managedhub.HistoryLatestRow{}
	}
	return plugin.NewResponse(plugin.StatusDone, plugin.Slice[managedhub.HistoryLatestRow](rows)), nil
}

func handleFleetSampleSeries(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	plan, refusal := parseSeriesPipePlan(validated.PipeOperations())
	if refusal != nil {
		return refusal, nil
	}

	scope := managedhub.ResolveFleetDeviceScope(ctx)
	var rows []managedhub.HistorySeriesRow
	if plan.impossible {
		if _, err := managedhub.ManagedHistory(); err != nil {
			return historyQueryRefusal(fleetSampleSeriesPath, err), nil
		}
	} else {
		var err error
		rows, err = managedhub.ManagedHistorySeries(ctx.Context(), scope, plan.query)
		if err != nil {
			return historyQueryRefusal(fleetSampleSeriesPath, err), nil
		}
	}
	if len(rows) == 0 {
		refusal, refused, regErr := unheldDeviceRefusal(fleetSampleSeriesPath, plan.devices, scope)
		if regErr != nil {
			return historyQueryRefusal(fleetSampleSeriesPath, regErr), nil
		}
		if refused {
			return refusal, nil
		}
	}
	if rows == nil {
		rows = []managedhub.HistorySeriesRow{}
	}
	return plugin.NewResponse(plugin.StatusDone, plugin.Slice[managedhub.HistorySeriesRow](rows)), nil
}

func handleFleetSampleStorage(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	ops := validated.PipeOperations()
	if len(ops) > 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"unknown fleet sample storage pipe operation "+ops[0].Name,
			"storage status accepts only generic output and filtering pipes",
			fleetSampleStoragePath+" | json",
		)), nil
	}

	scope := managedhub.ResolveFleetDeviceScope(ctx)
	status, err := managedhub.ManagedHistoryStorage(scope)
	if err != nil {
		return historyQueryRefusal(fleetSampleStoragePath, err), nil
	}
	if status.Devices == nil {
		status.Devices = []managedhub.HistoryStorageDeviceUsage{}
	}
	return plugin.NewResponse(plugin.StatusDone, fleetHistoryStorageDoc{HistoryStorageStatus: status}), nil
}

func parseLatestPipePlan(ops []command.PipeOperation) (latestPipePlan, *plugin.Response) {
	var plan latestPipePlan
	for _, op := range ops {
		switch {
		case strings.EqualFold(op.Name, pipeOpLimit):
			if refusal := applyLatestLimit(&plan, op.Args); refusal != nil {
				return latestPipePlan{}, refusal
			}
		case strings.EqualFold(op.Name, pipeOpReduce):
			if len(op.Args) > 0 {
				return latestPipePlan{}, plugin.OperatorErrorResponse(opererr.New(
					"pipe filter reduce does not accept an argument",
					"reduce folds the selected device observations using each figure's registered aggregation rule",
					fleetSampleLatestPath+" | reduce",
				))
			}
			if plan.hasReduce {
				return latestPipePlan{}, plugin.OperatorErrorResponse(opererr.New(
					"cannot apply reduce more than once",
					"the observations are already folded into reduced figure rows",
					fleetSampleLatestPath+" | reduce",
				))
			}
			plan.hasReduce = true
			plan.steps = append(plan.steps, latestPipeStep{op: pipeOpReduce})
		default:
			return latestPipePlan{}, plugin.OperatorErrorResponse(opererr.New(
				"unknown fleet sample latest pipe operation "+op.Name,
				"latest supports | limit (device, figure, label, rank) and | reduce filters",
				fleetSampleLatestPath+" | "+pipeOpLimit+" "+pipeOpFigure+" "+sampleFigureExample,
			))
		}
	}
	return plan, nil
}

func applyLatestLimit(plan *latestPipePlan, args []string) *plugin.Response {
	key, val, refusal := requireKeyedPipeArg(fleetSampleLatestPath, args, fleetSampleLatestLimitKeys)
	if refusal != nil {
		return refusal
	}
	switch key {
	case pipeOpDevice:
		if plan.hasReduce {
			return postReduceRefusal(fleetSampleLatestPath, pipeOpDevice, "edge-01")
		}
		plan.devices = append(plan.devices, val)
		if plan.device != "" && plan.device != val {
			plan.impossibleDevice = true
			return nil
		}
		plan.device = val
	case pipeOpLabel:
		if plan.hasReduce {
			return postReduceRefusal(fleetSampleLatestPath, pipeOpLabel, "region=west")
		}
		labelKey, labelVal, valid := splitFleetLabel(val)
		if !valid {
			return plugin.OperatorErrorResponse(unjudgedValueError(fleetSampleLatestPath, pipeOpLabel, val))
		}
		if plan.labels == nil {
			plan.labels = make(map[string]string, 2)
		}
		if existing, exists := plan.labels[labelKey]; exists && existing != labelVal {
			plan.impossibleDevice = true
			return nil
		}
		plan.labels[labelKey] = labelVal
	case pipeOpFigure:
		if plan.singleFigure == "" {
			plan.singleFigure = val
		} else if plan.singleFigure != val {
			plan.multipleFigures = true
		}
		plan.steps = append(plan.steps, latestPipeStep{op: pipeOpFigure, arg: val})
	case pipeOpRank:
		if plan.hasReduce {
			return plugin.OperatorErrorResponse(opererr.New(
				"cannot rank after reduce",
				"reduced rows carry aggregated figure values with no device identity to rank",
				fleetSampleLatestPath+" | "+pipeOpLimit+" "+pipeOpRank+" "+sampleFigureExample,
			))
		}
		plan.hasRank = true
		plan.steps = append(plan.steps, latestPipeStep{op: pipeOpRank, arg: val})
	default:
		return plugin.OperatorErrorResponse(opererr.New(
			fleetSampleLatestPath+": unknown limit key "+key,
			"latest supports limit keys device, figure, label, and rank",
			fleetSampleLatestPath+" | "+pipeOpLimit+" "+pipeOpFigure+" "+sampleFigureExample,
		))
	}
	return nil
}

func parseSeriesPipePlan(ops []command.PipeOperation) (seriesPipePlan, *plugin.Response) {
	var plan seriesPipePlan
	var hasPoints bool
	for _, op := range ops {
		switch {
		case strings.EqualFold(op.Name, pipeOpLimit):
			if refusal := applySeriesLimit(&plan, hasPoints, op.Args); refusal != nil {
				return seriesPipePlan{}, refusal
			}
		case strings.EqualFold(op.Name, pipeOpReduce):
			if len(op.Args) > 0 {
				return seriesPipePlan{}, plugin.OperatorErrorResponse(opererr.New(
					"pipe filter reduce does not accept an argument",
					"reduce folds matching devices per figure and aligned UTC slot",
					fleetSampleSeriesPath+" | reduce",
				))
			}
			if hasPoints {
				return seriesPipePlan{}, plugin.OperatorErrorResponse(opererr.New(
					"cannot apply reduce after points",
					"rebucketing individual devices before reduce loses minute-aligned set peaks",
					fleetSampleSeriesPath+" | reduce | points 300",
				))
			}
			if plan.query.Reduce {
				return seriesPipePlan{}, plugin.OperatorErrorResponse(opererr.New(
					"cannot apply reduce more than once",
					"the series is already reduced across matching devices",
					fleetSampleSeriesPath+" | reduce",
				))
			}
			plan.query.Reduce = true
		case strings.EqualFold(op.Name, pipeOpPoints):
			if hasPoints {
				return seriesPipePlan{}, plugin.OperatorErrorResponse(opererr.New(
					"cannot specify points more than once",
					"a series query accepts one point budget",
					fleetSampleSeriesPath+" | points 300",
				))
			}
			raw, refusal := requireSinglePipeArg(fleetSampleSeriesPath, pipeOpPoints, op.Args, "300")
			if refusal != nil {
				return seriesPipePlan{}, refusal
			}
			n, convErr := strconv.Atoi(raw)
			if convErr != nil {
				return seriesPipePlan{}, invalidPointsRefusal(raw)
			}
			if n < 1 {
				return seriesPipePlan{}, invalidPointsRefusal(raw)
			}
			if n > managedhub.HistorySeriesMaxPoints {
				return seriesPipePlan{}, invalidPointsRefusal(raw)
			}
			hasPoints = true
			plan.query.Points = n
		default:
			return seriesPipePlan{}, plugin.OperatorErrorResponse(opererr.New(
				"unknown fleet sample series pipe operation "+op.Name,
				"series supports | limit (declared, device, figure, from, label, label-absent, until, version), | reduce, and | points filters",
				fleetSampleSeriesPath+" | "+pipeOpLimit+" "+pipeOpFigure+" "+sampleFigureExample,
			))
		}
	}
	if !plan.query.From.IsZero() && !plan.query.Until.IsZero() && !plan.query.From.Before(plan.query.Until) {
		return seriesPipePlan{}, plugin.OperatorErrorResponse(opererr.New(
			"empty or reversed time range",
			"the series start time (from) must be strictly before the end time (until)",
			fleetSampleSeriesPath+" | "+pipeOpLimit+" "+pipeOpFrom+" 2026-11-24T00:00:00Z | "+pipeOpLimit+" "+pipeOpUntil+" 2026-11-25T00:00:00Z",
		))
	}
	return plan, nil
}

func applySeriesLimit(plan *seriesPipePlan, hasPoints bool, args []string) *plugin.Response {
	key, val, refusal := requireKeyedPipeArg(fleetSampleSeriesPath, args, fleetSampleSeriesLimitKeys)
	if refusal != nil {
		return refusal
	}
	switch key {
	case pipeOpDeclared:
		if plan.query.Reduce {
			return postReduceRefusal(fleetSampleSeriesPath, pipeOpDeclared, sampleDeclaredExample)
		}
		var parsed bool
		switch val {
		case "true":
			parsed = true
		case "false":
			parsed = false
		default:
			return plugin.OperatorErrorResponse(unjudgedValueError(fleetSampleSeriesPath, pipeOpDeclared, val))
		}
		if plan.query.Declared != nil && *plan.query.Declared != parsed {
			plan.impossible = true
			return nil
		}
		plan.query.Declared = &parsed
	case pipeOpDevice:
		if plan.query.Reduce {
			return postReduceRefusal(fleetSampleSeriesPath, pipeOpDevice, "edge-01")
		}
		plan.devices = append(plan.devices, val)
		if plan.query.Device != "" && plan.query.Device != val {
			plan.impossible = true
			return nil
		}
		plan.query.Device = val
	case pipeOpLabel:
		if plan.query.Reduce {
			return postReduceRefusal(fleetSampleSeriesPath, pipeOpLabel, "region=west")
		}
		labelKey, labelVal, valid := splitFleetLabel(val)
		if !valid {
			return plugin.OperatorErrorResponse(unjudgedValueError(fleetSampleSeriesPath, pipeOpLabel, val))
		}
		if plan.query.Labels == nil {
			plan.query.Labels = make(map[string]string, 2)
		}
		if existing, exists := plan.query.Labels[labelKey]; exists && existing != labelVal {
			plan.impossible = true
			return nil
		}
		plan.query.Labels[labelKey] = labelVal
	case pipeOpLabelAbsent:
		if plan.query.Reduce {
			return postReduceRefusal(fleetSampleSeriesPath, pipeOpLabelAbsent, sampleLabelAbsentExample)
		}
		plan.query.LabelAbsent = append(plan.query.LabelAbsent, val)
	case pipeOpVersion:
		if plan.query.Reduce {
			return postReduceRefusal(fleetSampleSeriesPath, pipeOpVersion, sampleVersionExample)
		}
		if plan.query.Version != "" && plan.query.Version != val {
			plan.impossible = true
			return nil
		}
		plan.query.Version = val
	case pipeOpFigure:
		if plan.query.Figure != "" && plan.query.Figure != val {
			plan.impossible = true
			return nil
		}
		plan.query.Figure = val
	case pipeOpFrom:
		if hasPoints {
			return plugin.OperatorErrorResponse(opererr.New(
				"cannot set from after points",
				"the time range must be bounded before rebucketing into points",
				fleetSampleSeriesPath+" | "+pipeOpLimit+" "+pipeOpFrom+" 2026-11-24T00:00:00Z | points 300",
			))
		}
		if !plan.query.From.IsZero() {
			return plugin.OperatorErrorResponse(opererr.New(
				"cannot specify from more than once",
				"a series query accepts one start bound",
				fleetSampleSeriesPath+" | "+pipeOpLimit+" "+pipeOpFrom+" 2026-11-24T00:00:00Z",
			))
		}
		ts, parseErr := time.Parse(time.RFC3339Nano, val)
		if parseErr != nil {
			return plugin.OperatorErrorResponse(unjudgedValueError(fleetSampleSeriesPath, pipeOpFrom, val))
		}
		plan.query.From = ts.UTC()
	case pipeOpUntil:
		if hasPoints {
			return plugin.OperatorErrorResponse(opererr.New(
				"cannot set until after points",
				"the time range must be bounded before rebucketing into points",
				fleetSampleSeriesPath+" | "+pipeOpLimit+" "+pipeOpUntil+" 2026-11-25T00:00:00Z | points 300",
			))
		}
		if !plan.query.Until.IsZero() {
			return plugin.OperatorErrorResponse(opererr.New(
				"cannot specify until more than once",
				"a series query accepts one end bound",
				fleetSampleSeriesPath+" | "+pipeOpLimit+" "+pipeOpUntil+" 2026-11-25T00:00:00Z",
			))
		}
		ts, parseErr := time.Parse(time.RFC3339Nano, val)
		if parseErr != nil {
			return plugin.OperatorErrorResponse(unjudgedValueError(fleetSampleSeriesPath, pipeOpUntil, val))
		}
		plan.query.Until = ts.UTC()
	default:
		return plugin.OperatorErrorResponse(opererr.New(
			fleetSampleSeriesPath+": unknown limit key "+key,
			"series supports limit keys declared, device, figure, from, label, label-absent, until, and version",
			fleetSampleSeriesPath+" | "+pipeOpLimit+" "+pipeOpFigure+" "+sampleFigureExample,
		))
	}
	return nil
}

// requireKeyedPipeArg reads the `<key> <value>` of one `| limit`. A refusal's
// fix shows the key the operator typed, from the command's declared keys, so
// `| limit hidden` is answered with a `| limit hidden true` example.
func requireKeyedPipeArg(cmdPath string, args []string, keys limitKeySet) (key, val string, refusal *plugin.Response) {
	typed := ""
	if len(args) > 0 {
		typed = strings.ToLower(strings.TrimSpace(args[0]))
	}
	fix := cmdPath + " | " + keys.fixFor(typed)
	if len(args) != 2 {
		return "", "", plugin.OperatorErrorResponse(opererr.New(
			"pipe filter limit requires <key> <value>",
			"provide a key and a single value for limit",
			fix,
		))
	}
	key = typed
	val = strings.TrimSpace(args[1])
	if key == "" {
		return "", "", plugin.OperatorErrorResponse(opererr.New(
			"pipe filter limit requires a non-empty key and value",
			"provide a key and value for limit",
			fix,
		))
	}
	if val == "" {
		return "", "", plugin.OperatorErrorResponse(opererr.New(
			"pipe filter limit requires a non-empty key and value",
			"provide a key and value for limit",
			fix,
		))
	}
	return key, val, nil
}

func requireSinglePipeArg(cmdPath, opName string, args []string, example string) (string, *plugin.Response) {
	if len(args) != 1 {
		return "", plugin.OperatorErrorResponse(opererr.New(
			"pipe filter "+opName+" requires one argument",
			"provide a single value for "+opName,
			cmdPath+" | "+opName+" "+example,
		))
	}
	val := strings.TrimSpace(args[0])
	if val == "" {
		return "", plugin.OperatorErrorResponse(opererr.New(
			"pipe filter "+opName+" requires a non-empty argument",
			"provide a value for "+opName,
			cmdPath+" | "+opName+" "+example,
		))
	}
	return val, nil
}

func postReduceRefusal(cmdPath, opName, example string) *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		"cannot filter by "+opName+" after reduce",
		"cannot filter by "+opName+" after reduce because reduced rows carry no device identity",
		cmdPath+" | "+pipeOpLimit+" "+opName+" "+example+" | reduce",
	))
}

func invalidPointsRefusal(raw string) *plugin.Response {
	var why textbuf.Buffer
	why.Str("points must be an integer between 1 and ").Int(managedhub.HistorySeriesMaxPoints)
	return plugin.OperatorErrorResponse(opererr.New(
		"invalid points count "+raw,
		why.String(),
		fleetSampleSeriesPath+" | points 300",
	))
}

func historyQueryRefusal(path string, cause error) *plugin.Response {
	if opErr, ok := errors.AsType[*opererr.Error](cause); ok {
		return plugin.OperatorErrorResponse(opErr)
	}
	if errors.Is(cause, managedhub.ErrManagedNotServing) {
		return plugin.OperatorErrorResponse(opererr.Wrap(cause,
			path+": unable to read fleet metric history",
			"the hub is not serving managed devices",
			"ze show doctor",
		))
	}
	return plugin.OperatorErrorResponse(opererr.Wrap(cause,
		path+": unable to read fleet metric history",
		"the hub could not answer the metric history query",
		"ze show doctor",
	))
}

func filterReducedLatestByFigure(rows []managedhub.HistoryLatestReducedRow, figure string) []managedhub.HistoryLatestReducedRow {
	matched := make([]managedhub.HistoryLatestReducedRow, 0, 1)
	for i := range rows {
		if rows[i].Figure == figure {
			matched = append(matched, rows[i])
		}
	}
	return matched
}

func narrowLatestRowsToFigure(rows []managedhub.HistoryLatestRow, figure string) {
	for i := range rows {
		if !rows[i].HasReport {
			rows[i].Figures = nil
			continue
		}
		if val, ok := rows[i].Figures[figure]; ok {
			rows[i].Figures = map[string]float64{figure: val}
			continue
		}
		rows[i].Figures = nil
	}
}
