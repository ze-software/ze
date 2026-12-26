// Design: docs/architecture/api/commands.md -- show verb RPC registration
// Overview: doc.go -- show verb package registration
// Detail: system.go -- system/* handlers (memory, cpu, date)

package show

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"bufio"
	"context"
	"net/http"
	"net/http/httptest"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The response payload keys.
const (
	keyCount      = "count"
	keySubsystems = "subsystems"
	keyNamespace  = "namespace"
	keyType       = "type"
	keySource     = "source"
)

// The error messages this package returns more than once.
const (
	msgDaemonNotRunning     = "daemon not running"
	msgEventRingUnavailable = "event ring not available"
)

// Per-component health checks are registered by their OWNERS (l2tp, iface,
// bgp/plugin, fib/kernel, plugin/process, core/report), not here: deleting a
// component must remove its health row (ai/rules/plugins.md).
// This package keeps only the generic show-health RPC below.

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-version",
			Handler:    handleShowVersion,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-version-list",
			Handler:    handleShowVersionList,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-uptime",
			Handler:    handleShowUptime,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-warnings",
			Handler:    handleShowWarnings,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-audit",
			Handler:    handleShowAudit,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-errors",
			Handler:    handleShowErrors,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-system-memory",
			Handler:    handleShowSystemMemory,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-system-cpu",
			Handler:    handleShowSystemCPU,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-system-date",
			Handler:    handleShowSystemDate,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-system-subsystem-list",
			Handler:    handleShowSystemSubsystemList,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-system-diagnostics",
			Handler:    handleShowSystemDiagnostics,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-system-trace",
			Handler:    handleShowSystemTrace,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:request-system-trace-snapshot",
			Handler:    handleRequestSystemTraceSnapshot,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-system-watchdog",
			Handler:    handleShowSystemWatchdog,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-system-drift",
			Handler:    handleShowSystemDrift,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-system-bad-packets",
			Handler:    handleShowSystemBadPackets,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-metrics-query",
			Handler:    handleShowMetricsQuery,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-event-recent",
			Handler:    handleShowEventRecent,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-event-namespaces",
			Handler:    handleShowEventNamespaces,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-event-delivery",
			Handler:    handleShowEventDelivery,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-health",
			Handler:    handleShowHealth,
		},
	)
	registerShowMetadata()
	registerShowVersionList()
}

// Command paths that registerShowMetadata declares metadata for and that the
// handlers name in their refusals.
const (
	cmdShowWarnings              = "show warnings"
	cmdShowErrors                = "show errors"
	cmdShowAudit                 = "show audit"
	cmdShowEventRecent           = "show event recent"
	cmdShowRuntimeMemory         = "show runtime memory"
	cmdShowSystemDrift           = "show system drift"
	cmdShowSystemBadPackets      = "show system bad-packets"
	cmdShowSystemSockets         = "show system sockets"
	cmdShowSystemFileDescriptors = "show system file-descriptors"
	cmdShowSystemTrace           = "show system trace"
	cmdShowSystemGoroutines      = "show system goroutines"
	cmdShowSystemProfile         = "show system profile"
	cmdShowSystemMemory          = "show system memory"
)

func registerShowMetadata() {
	// Version, uptime, health.
	command.RegisterChildBoundary(cmdShowVersion)
	command.RegisterShape([]string{cmdShowVersion}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowVersion}, command.ColumnOrder{keyVersion, keyVersionBuild})
	registerShowVersion()
	command.RegisterShape([]string{"show uptime"}, command.ShapeDoc)
	command.RegisterColumns([]string{"show uptime"}, command.ColumnOrder{"uptime", "start-time", "hardware"})
	command.RegisterShape([]string{"show health"}, command.ShapeTab)
	command.RegisterColumns([]string{"show health"}, command.ColumnOrder{limitKeyName, diagnosticsKeyStatus, "reason"})

	// Warnings, errors, audit.
	command.RegisterShape([]string{cmdShowWarnings}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowWarnings}, command.ColumnOrder{
		"raised", "updated", "severity", "source", "code", keySubject, keyMessage, "fix", keyOperationID,
	})
	command.RegisterPipeFilters([]string{cmdShowWarnings}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Filter active warnings by source subsystem",
		Argument:    command.ArgText,
		Keys:        []string{limitKeySource},
		KeyKinds:    map[string]string{limitKeySource: command.ValueKindName},
	})

	command.RegisterShape([]string{cmdShowErrors}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowErrors}, command.ColumnOrder{
		"raised", "severity", "source", "code", keySubject, keyMessage, "fix", keyOperationID,
	})
	command.RegisterPipeFilters([]string{cmdShowErrors},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Filter errors by source subsystem or operation ID",
			Argument:    command.ArgText,
			Keys:        []string{limitKeySource, limitKeyOperation},
			KeyKinds: map[string]string{
				limitKeySource: command.ValueKindName, limitKeyOperation: command.ValueKindName,
			},
		},
		command.PipeFilter{
			Name:        pipeOpFirst,
			Description: "Limit returned errors to the newest N entries",
			Argument:    command.ArgCount,
		},
	)

	command.RegisterShape([]string{cmdShowAudit}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowAudit}, command.ColumnOrder{
		keyTimestamp, "action", "actor", "surface", "outcome", keyRemoteAddr, keyOperationID, "detail",
	})
	command.RegisterAddressFields([]string{cmdShowAudit}, keyRemoteAddr)
	command.RegisterPipeFilters([]string{cmdShowAudit},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Filter audit entries by action, actor, surface, since, until, or operation ID",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyAction, limitKeyActor, limitKeySurface, limitKeySince, limitKeyUntil, limitKeyOperation},
			KeyKinds: map[string]string{
				limitKeyAction: kindAuditAction, limitKeyActor: command.ValueKindName,
				limitKeySurface: kindAuditSurface, limitKeySince: kindAuditTime, limitKeyUntil: kindAuditTime,
				limitKeyOperation: command.ValueKindName,
			},
		},
		command.PipeFilter{
			Name:        pipeOpFirst,
			Description: "Limit returned audit entries to the first N matching records",
			Argument:    command.ArgCount,
		},
	)

	// Event commands.
	command.RegisterShape([]string{cmdShowEventRecent}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowEventRecent}, command.ColumnOrder{
		keyTimestamp, keyNamespace, "event-type", keySource, keySubject, "direction", keyOperationID,
	})
	command.RegisterPipeFilters([]string{cmdShowEventRecent},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Filter recent events by namespace or operation ID",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyNamespace, limitKeyOperation},
			KeyKinds: map[string]string{
				limitKeyNamespace: kindEventNamespace, limitKeyOperation: command.ValueKindName,
			},
		},
		command.PipeFilter{
			Name:        pipeOpFirst,
			Description: "Limit returned events to the newest N records",
			Argument:    command.ArgCount,
		},
	)
	command.RegisterShape([]string{"show event namespaces"}, command.ShapeTab)
	command.RegisterColumns([]string{"show event namespaces"}, command.ColumnOrder{keyNamespace, keyCount})
	command.RegisterShape([]string{"show event delivery"}, command.ShapeDoc)
	command.RegisterColumns([]string{"show event delivery"}, command.ColumnOrder{"edges", "peers", keyCount})

	// Metrics. `label` is the ze:modifier "repeat" group of `show metrics`, no
	// command: the child boundary keeps a line that types it with these
	// declarations, so none is made on the group.
	command.RegisterChildBoundary(cmdShowMetrics)
	command.RegisterShape([]string{cmdShowMetrics}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowMetrics}, command.ColumnOrder{keyLine})
	command.RegisterPipeFilters(
		[]string{cmdShowMetrics},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Filter Prometheus metrics to one metric by name",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyName},
			KeyKinds:    map[string]string{limitKeyName: command.ValueKindName},
		},
	)

	// Runtime and system diagnostics.
	command.RegisterShape([]string{cmdShowRuntimeMemory}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowRuntimeMemory}, command.ColumnOrder{
		keyAlloc, keyHeapInUse, keyHeapAlloc, keySys, keyTotalAlloc, keyHeapObjects, keyStackInUse, keyNumGC, keyGCCPUPct,
	})
	// show system memory declares ShapeDoc without RegisterColumns so its OS
	// procfs map keeps alphabetical key order (verified by
	// ui_fixture_show_column_order_absent_unchanged).
	command.RegisterShape([]string{"show system memory"}, command.ShapeDoc)
	command.RegisterPipeFilters([]string{cmdShowRuntimeMemory, "show system memory"}, pluginLimitPipeFilter)

	command.RegisterShape([]string{"show system cpu"}, command.ShapeDoc)
	command.RegisterColumns([]string{"show system cpu"}, command.ColumnOrder{
		keyNumCPU, keyNumGoroutines, keyMaxProcs, keyGoVersion, "hardware",
	})
	command.RegisterShape([]string{"show system date"}, command.ShapeDoc)
	command.RegisterColumns([]string{"show system date"}, command.ColumnOrder{
		"time", "timezone", "utc-offset-secs", "unix", "unix-nano",
	})
	command.RegisterShape([]string{"show system subsystem list"}, command.ShapeTab)
	command.RegisterColumns([]string{"show system subsystem list"}, command.ColumnOrder{
		limitKeyName, "stage", diagnosticsKeyRunning, "command-count", keyProcessMode, keyPID,
	})
	command.RegisterShape([]string{"show system diagnostics"}, command.ShapeDoc)
	command.RegisterColumns([]string{"show system diagnostics"}, command.ColumnOrder{
		keyVersion, "health", "doctor", diagnosticsKeyErrors, diagnosticsKeyWarnings, diagnosticsKeyCrashes, "plugins", "reload", "recent-logs", "runtime",
	})
	command.RegisterShape([]string{"show system watchdog"}, command.ShapeDoc)
	command.RegisterColumns([]string{"show system watchdog"}, command.ColumnOrder{
		diagnosticsKeyRunning, "ticks", keyStallCount, "interval-ms", "stall-threshold-ms", "last-tick-at", "probes", "hung-handlers", "recent-stalls",
	})
	command.RegisterShape([]string{cmdShowSystemDrift}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowSystemDrift}, command.ColumnOrder{
		"subsystem", diagnosticsKeyStatus, "checked", "drifted", diagnosticsKeyTruncated, "findings", diagnosticsKeyError,
	})
	command.RegisterPipeFilters([]string{cmdShowSystemDrift}, subsystemLimitPipeFilter)

	command.RegisterShape([]string{cmdShowSystemBadPackets}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowSystemBadPackets}, command.ColumnOrder{
		"id", "captured-at", limitKeyProtocol, "peer", "message-type", "action", "reason", "length", diagnosticsKeyTruncated, "hex",
	})
	command.RegisterAddressFields([]string{cmdShowSystemBadPackets}, "peer")
	command.RegisterPipeFilters([]string{cmdShowSystemBadPackets},
		protocolLimitPipeFilter,
		command.PipeFilter{
			Name:        pipeOpFirst,
			Description: "Limit returned bad packet records to the newest N entries (1-16)",
			Argument:    command.ArgCount,
		},
	)

	command.RegisterShape([]string{cmdShowSystemSockets}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowSystemSockets}, command.ColumnOrder{
		limitKeyProtocol, keyState, "local-addr", "local-port", keyRemoteAddr, "remote-port", "tx-queue", "rx-queue",
	})
	command.RegisterAddressFields([]string{cmdShowSystemSockets}, "local-addr", keyRemoteAddr)

	command.RegisterShape([]string{cmdShowSystemFileDescriptors}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowSystemFileDescriptors}, command.ColumnOrder{
		diagnosticsKeyTotal, "by-type", "soft-limit", "hard-limit", "fds",
	})
	command.RegisterPipeFilters([]string{cmdShowSystemFileDescriptors},
		command.PipeFilter{
			Name:        pipeOpSummary,
			Description: "Show file descriptor totals by type and soft/hard limits",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpRecursive,
			Description: "Include one row per open file descriptor beside the totals",
			Argument:    command.ArgNone,
		},
	)

	command.RegisterShape([]string{cmdShowSystemTrace}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowSystemTrace}, command.ColumnOrder{
		"enabled", "min-age", "max-bytes", "snapshot-count", "max-snapshots", "auto-capture-errors", "snapshots",
	})
	command.RegisterPipeFilters([]string{cmdShowSystemTrace}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Fetch one flight-recorder trace snapshot by ID",
		Argument:    command.ArgText,
		Keys:        []string{limitKeyID},
		KeyKinds:    map[string]string{limitKeyID: kindTraceSnapshotID},
	})
}

// handleShowEventDelivery returns the multi-namespace, origin-annotated bus
// delivery graph the running config produced: every deduplicated delivery edge
// with its origin (written, inherited, registered, required, dormant), sender
// and receiver paths, admitting dynamic container path when applicable, and
// covered destinations, alongside the per-address view.
//
// It reads the compiled index delivery acts on, not the raw config document, so
// an operator asking why an endpoint is or is not fed sees the exact runtime
// verdict.
func handleShowEventDelivery(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	if ctx == nil || ctx.Server == nil {
		return &plugin.Response{Status: plugin.StatusError, Error: "delivery graph not available"}, nil
	}
	graph := ctx.Server.DeliveryGraph()
	edges := graph.InspectEdges()
	peers := graph.Inspect()
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"edges":  edges,
			"peers":  peers,
			keyCount: len(edges),
		},
	}, nil
}

// handleShowWarnings returns the snapshot of all active warnings on the report bus.
// Narrow by source with `| limit source <name>`.
// A word typed after the command is its `| limit source` value, rewritten by
// the dispatcher (the default selector in register_limit_kinds.go).
func handleShowWarnings(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	source, hasSource, refusal := extractLimitKeyValue(validated.PipeOperations(), limitKeySource, "ze show warnings | limit source <name>")
	if refusal != nil {
		return refusal, nil
	}
	issues := report.Warnings()
	if hasSource {
		if refusal := unheldNameRefusal(cmdShowWarnings, limitKeySource, source, issueSources(issues), true); refusal != nil {
			return refusal, nil
		}
		issues = filterIssuesBySource(issues, source)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"warnings": issues,
			keyCount:   len(issues),
		},
	}, nil
}

// handleShowErrors returns the most-recent error events on the report bus,
// newest first. Narrow with `| limit source <name>`, `| limit operation <id>`,
// and `| first <N>`.
// A word typed after the command is its `| limit source` value, rewritten by
// the dispatcher (the default selector in register_limit_kinds.go).
func handleShowErrors(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	ops := validated.PipeOperations()
	opID, hasOp, refusal := extractLimitOperationTarget(validated, "ze show errors | limit operation <id>")
	if refusal != nil {
		return refusal, nil
	}
	source, hasSource, sourceRefusal := extractLimitKeyValue(ops, limitKeySource, "ze show errors | limit source <name>")
	if sourceRefusal != nil {
		return sourceRefusal, nil
	}
	limit, limitRefusal := extractFirstPipeCount(ops, 0, 0, cmdShowErrors, "ze show errors | first 20")
	if limitRefusal != nil {
		return limitRefusal, nil
	}
	issues := report.Errors(0)
	if hasSource {
		if refusal := unheldNameRefusal(cmdShowErrors, limitKeySource, source, issueSources(issues), true); refusal != nil {
			return refusal, nil
		}
	}
	if hasOp {
		if refusal := unheldNameRefusal(cmdShowErrors, limitKeyOperation, opID, issueOpIDs(issues), false); refusal != nil {
			return refusal, nil
		}
	}
	if hasSource {
		issues = filterIssuesBySource(issues, source)
	}
	if hasOp {
		issues = filterIssuesByOpID(issues, opID)
	}
	if limit > 0 && limit < len(issues) {
		issues = issues[:limit]
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"errors": issues,
			keyCount: len(issues),
		},
	}, nil
}

// issueSources answers the source of every issue, the names `| limit source`
// selects among.
func issueSources(issues []report.Issue) []string {
	sources := make([]string, 0, len(issues))
	for i := range issues {
		sources = append(sources, issues[i].Source)
	}
	return sources
}

// issueOpIDs answers the operation ID of every issue that carries one.
func issueOpIDs(issues []report.Issue) []string {
	opIDs := make([]string, 0, len(issues))
	for i := range issues {
		opIDs = append(opIDs, issues[i].OpID)
	}
	return opIDs
}

func filterIssuesBySource(issues []report.Issue, source string) []report.Issue {
	filtered := make([]report.Issue, 0, len(issues))
	for i := range issues {
		if strings.EqualFold(issues[i].Source, source) {
			filtered = append(filtered, issues[i])
		}
	}
	return filtered
}

func filterIssuesByOpID(issues []report.Issue, opID string) []report.Issue {
	filtered := make([]report.Issue, 0, len(issues))
	for i := range issues {
		if issues[i].OpID == opID {
			filtered = append(filtered, issues[i])
		}
	}
	return filtered
}

// The label filter grammar of `show metrics`. One filter is three tokens,
// so the keyword that introduces the value comes from a closed set and the
// label name it selects on comes from the operator (ai/rules/cli.md).
const (
	cmdShowMetrics = "show metrics"
	argLabel       = "label"
	// metricsQueryForm is the line an operator types, and every error below
	// states it, so the reader sees what to type next.
	metricsQueryForm = "show metrics [label <key> <value> ...] | limit name <name>"
	// labelGroupTokens is the keyword, the key, and the value.
	labelGroupTokens = 3
)

// errLabelIncomplete answers every label group that is not three tokens. The
// three ways to write one are the same mistake, so they read the same message.
var errLabelIncomplete = errors.New(argLabel + " needs a key and a value: " + metricsQueryForm)

// handleShowMetricsQuery answers `show metrics [label <key> <value> ...] [| limit name <name>]`.
//
// Metric name narrowing arrives via the `limit` pipe filter (`| limit name <name>`).
// Without `| limit name`, all registered Prometheus series matching any given
// `label <key> <value>` filters are returned.
func handleShowMetricsQuery(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	reg := registry.GetMetricsRegistry()
	if reg == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"metrics not available",
			"the daemon metrics registry is not initialized",
			"verify the daemon is running and metrics are enabled",
		)), nil
	}
	promReg, ok := reg.(*metrics.PrometheusRegistry)
	if !ok {
		return plugin.OperatorErrorResponse(opererr.New(
			"metrics not available",
			"the active metrics registry does not expose Prometheus text series",
			"verify the daemon Prometheus metrics registry is configured",
		)), nil
	}
	metricName, refusal := extractMetricsLimitName(validated.PipeOperations())
	if refusal != nil {
		return refusal, nil
	}
	labelFilters, err := metricLabelFilters(args)
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.New(
			err.Error(),
			"each label filter requires three tokens: label <key> <value>",
			metricsQueryForm,
		)), nil
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "/metrics", http.NoBody)
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(err,
			"failed to build internal metrics scrape request",
			"internal HTTP request construction failed",
			"retry show metrics",
		)), nil
	}
	rec := httptest.NewRecorder()
	promReg.Handler().ServeHTTP(rec, req)
	text := rec.Body.String()

	if metricName != "" {
		if refusal := unheldNameRefusal(cmdShowMetrics, limitKeyName, metricName, metricNames(text), false); refusal != nil {
			return refusal, nil
		}
	}
	matched := filterMetricLines(text, metricName, labelFilters)
	data := plugin.Map{"series": matched, keyCount: len(matched)}
	if metricName != "" {
		data["metric"] = metricName
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   data,
	}, nil
}

// extractMetricsLimitName reads the optional `| limit name <name>` metric
// selector from ops and refuses unknown pipe operations or conflicting names.
func extractMetricsLimitName(ops []command.PipeOperation) (string, *plugin.Response) {
	for _, op := range ops {
		if strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		return "", plugin.OperatorErrorResponse(opererr.New(
			cmdShowMetrics+": unknown pipe operation "+op.Name,
			"show metrics supports only the limit pipe filter",
			metricsQueryForm,
		))
	}
	names := command.PipeKeyValues(ops, pipeOpLimit, limitKeyName)
	if len(names) == 0 {
		return "", nil
	}
	selected := names[0]
	for _, candidate := range names[1:] {
		if candidate != selected {
			var what textbuf.Buffer
			what.Str(cmdShowMetrics).Str(": conflicting metric names ").Str(selected).Str(" and ").Str(candidate)
			return "", plugin.OperatorErrorResponse(opererr.New(
				what.String(),
				"show metrics narrows to one metric name per query",
				cmdShowMetrics+" | "+pipeOpLimit+" "+limitKeyName+" "+candidate,
			))
		}
	}
	return selected, nil
}

// metricLabelFilters reads the label filters that follow the metric name. Each
// one is `label <key> <value>`, they repeat, and they are ANDed.
//
// Each answer is the `key="value"` text a matching sample line carries, built
// once here rather than once for each line. The answer is a LIST rather than a
// map keyed by label name, so a label named twice states two conditions and
// matches nothing. A map would keep the last one and drop the operator's
// earlier filter in silence, which is the failure this grammar removes.
//
// A group that stops short of its value, and a token that opens no group, are
// both refused. The retired `label=value` packing dropped every token it could
// not split on `=`, so `show metrics name ze_bgp_up peer` answered each series
// of the metric and told the operator nothing about the token it ignored.
//
// The loop is bounded by args: each pass consumes one whole group, so at
// strictly increases.
func metricLabelFilters(args []string) ([]string, error) {
	filters := make([]string, 0, len(args)/labelGroupTokens)
	var tb textbuf.Buffer
	for at := 0; at < len(args); at += labelGroupTokens {
		if !strings.EqualFold(args[at], argLabel) {
			return nil, fmt.Errorf("%q is not the %s keyword: %s", args[at], argLabel, metricsQueryForm)
		}
		if at+labelGroupTokens > len(args) {
			return nil, errLabelIncomplete
		}
		key := args[at+1]
		if key == "" {
			return nil, errLabelIncomplete
		}
		value := args[at+2]
		if value == "" {
			return nil, errLabelIncomplete
		}
		filters = append(filters, tb.Reset().Str(key).Str(`="`).Str(value).Byte('"').String())
	}
	return filters, nil
}

// filterMetricLines returns each sample line matching name (or all metrics when
// name is empty) that carries every label filter. labelFilters holds the
// `key="value"` text of each one.
// metricNames answers the series name of every sample line of text, the
// names `| limit name` selects among (filterMetricLines matches the same
// prefix, ended by `{` or a space).
func metricNames(text string) []string {
	var names []string
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		end := strings.IndexAny(line, "{ ")
		if end < 0 {
			end = len(line)
		}
		names = append(names, line[:end])
	}
	return names
}

func filterMetricLines(text, name string, labelFilters []string) []map[string]any {
	// The reader is a strings.Reader over this process's own Prometheus text,
	// so Read returns only io.EOF and every sample line is short. There is no
	// scan error to read back.
	var results []map[string]any
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if name != "" {
			if !strings.HasPrefix(line, name) {
				continue
			}
			rest := line[len(name):]
			if rest != "" && rest[0] != '{' && rest[0] != ' ' {
				continue
			}
		}
		if !hasEveryLabel(line, labelFilters) {
			continue
		}
		results = append(results, map[string]any{keyLine: line})
	}
	if results == nil {
		results = []map[string]any{}
	}
	return results
}

// hasEveryLabel reports whether one sample line carries every label filter.
// An empty filter list selects every line, because the operator asked for none.
//
// The loop is bounded by the filter list, which the operator's own command line
// states.
func hasEveryLabel(line string, labelFilters []string) bool {
	for _, filter := range labelFilters {
		if !strings.Contains(line, filter) {
			return false
		}
	}
	return true
}

// A word typed after the command is its `| limit namespace` value, rewritten
// by the dispatcher (the default selector in register_limit_kinds.go), whose
// event-namespace kind judged it.
func handleShowEventRecent(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	ops := validated.PipeOperations()
	opID, hasOp, refusal := extractLimitOperationTarget(validated, "ze show event recent | limit operation <id>")
	if refusal != nil {
		return refusal, nil
	}
	namespace, _, nsRefusal := extractLimitKeyValue(ops, limitKeyNamespace, "ze show event recent | limit namespace <name>")
	if nsRefusal != nil {
		return nsRefusal, nil
	}
	limit, limitRefusal := extractFirstPipeCount(ops, 0, 0, cmdShowEventRecent, "ze show event recent | first 20")
	if limitRefusal != nil {
		return limitRefusal, nil
	}
	if ctx == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			msgEventRingUnavailable,
			"event history is only available from a running ze daemon",
			"ze start <config-file>",
		)), nil
	}
	srv, ok := ctx.Server.(*pluginserver.Server)
	if !ok {
		return plugin.OperatorErrorResponse(opererr.New(
			msgEventRingUnavailable,
			"event history is only available from a running ze daemon",
			"ze start <config-file>",
		)), nil
	}
	if srv == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			msgEventRingUnavailable,
			"event history is only available from a running ze daemon",
			"ze start <config-file>",
		)), nil
	}
	ring := srv.EventRing()
	if ring == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			msgEventRingUnavailable,
			"the daemon event history ring has not been initialized",
			"ze show system diagnostics",
		)), nil
	}
	if hasOp {
		held := ring.SnapshotWithOp(0, "", "")
		opIDs := make([]string, 0, len(held))
		for i := range held {
			opIDs = append(opIDs, held[i].OpID)
		}
		if refusal := unheldNameRefusal(cmdShowEventRecent, limitKeyOperation, opID, opIDs, false); refusal != nil {
			return refusal, nil
		}
	}
	records := ring.SnapshotWithOp(limit, namespace, opID)
	out := make([]map[string]any, 0, len(records))
	for i := range records {
		row := map[string]any{
			keyTimestamp: records[i].Timestamp.UTC().Format("2006-01-02T15:04:05Z07:00"),
			keyNamespace: records[i].Namespace,
			"event-type": records[i].EventType,
		}
		if records[i].Source != "" {
			row[keySource] = records[i].Source
		}
		if records[i].Subject != "" {
			row[keySubject] = records[i].Subject
		}
		if records[i].Direction != "" {
			row["direction"] = records[i].Direction
		}
		if records[i].OpID != "" {
			row[keyOperationID] = records[i].OpID
		}
		out = append(out, row)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{"events": out, keyCount: len(out)},
	}, nil
}

func handleShowEventNamespaces(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	if ctx == nil {
		return &plugin.Response{Status: plugin.StatusError, Error: msgEventRingUnavailable}, nil
	}
	srv, ok := ctx.Server.(*pluginserver.Server)
	// refuse-by-default: guards init -- non-server runtime returns explicit StatusError response
	if !ok {
		return plugin.OperatorErrorResponse(opererr.New(msgEventRingUnavailable, "event ring requires the running plugin server", "ze show system subsystem list")), nil
	}
	if srv == nil {
		return plugin.OperatorErrorResponse(opererr.New(msgEventRingUnavailable, "event ring requires the running plugin server", "ze show system subsystem list")), nil
	}
	ring := srv.EventRing()
	if ring == nil {
		return &plugin.Response{Status: plugin.StatusError, Error: msgEventRingUnavailable}, nil
	}
	counts := ring.NamespaceCounts()
	rows := make([]map[string]any, 0, len(counts))
	for ns, count := range counts {
		rows = append(rows, map[string]any{
			keyNamespace: ns,
			keyCount:     count,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		ni, _ := rows[i][keyNamespace].(string)
		nj, _ := rows[j][keyNamespace].(string)
		return ni < nj
	})
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{"namespaces": rows, keyCount: len(rows)},
	}, nil
}

func handleShowHealth(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	report := health.Check()
	components := make([]map[string]any, 0, len(report.Components))
	for i := range report.Components {
		c := &report.Components[i]
		m := map[string]any{
			limitKeyName:         c.Name,
			diagnosticsKeyStatus: string(c.Status),
		}
		if c.Reason != "" {
			m["reason"] = c.Reason
		}
		components = append(components, m)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			diagnosticsKeyStatus: string(report.Status),
			"components":         components,
			keyCount:             len(components),
			"checked-at":         report.CheckedAt,
		},
	}, nil
}

// handleShowUptime returns daemon start time and uptime duration.
func handleShowUptime(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	if ctx == nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  msgDaemonNotRunning,
		}, nil
	}
	r := ctx.Reactor()
	if r == nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  msgDaemonNotRunning,
		}, nil
	}
	stats := r.Stats()
	data := map[string]any{
		"start-time": stats.StartTime.Format(time.RFC3339),
		"uptime":     stats.Uptime.Truncate(time.Second).String(),
	}
	if hw, err := host.DetectHost(); err == nil && hw != nil {
		data["hardware"] = hw
	} else if err != nil && !errors.Is(err, host.ErrUnsupported) {
		data["hardware-error"] = err.Error()
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(data)}, nil
}
