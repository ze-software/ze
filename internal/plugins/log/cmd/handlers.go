// Design: docs/architecture/api/commands.md — log show and set handlers

package cmd

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The CLI keyword the handlers accept, which is also the JSON key they answer
// with. One spelling for each so a rename cannot reach only one of the two.
const (
	fieldCount        = "count"
	fieldLevel        = "level"
	fieldComponent    = "component"
	fieldEntries      = "entries"
	fieldOperationID  = "operation-id"
	fieldTimestamp    = "timestamp"
	fieldMessage      = "message"
	fieldAttributes   = "attributes"
	fieldPendingCount = "pending-count"
	fieldDroppedCount = "dropped-count"
	fieldDescriptions = "descriptions"

	// cmdShowLogRecent is the command path the recent-log display metadata declares.
	cmdShowLogRecent = "show log recent"
)

// The command-owned pipe operations of `show log recent`, and the keys its
// `| limit` accepts beside fieldLevel and fieldComponent.
const (
	pipeOpLimit       = "limit"
	pipeOpFirst       = "first"
	limitKeyPlugin    = "plugin"
	limitKeyOperation = "operation"
	limitKeyState     = "state"
	limitKeyHost      = "host"
	logStatePending   = "pending"
	logRecentExample  = "ze show log recent | limit level warn | limit component bgp | first 20"
)

// logRecentLimitNoun names what each `| limit` key of `show log recent`
// takes, in the two forms its refusals use: with its article ("requires a
// plugin name") and without ("takes exactly one plugin name").
type logRecentLimitNoun struct {
	withArticle string
	bare        string
}

// logRecentLimitKeys is the closed set of keys `show log recent | limit`
// accepts. The pipe registration in register.go publishes the same keys
// through logRecentLimitKeyNames.
var logRecentLimitKeys = map[string]logRecentLimitNoun{
	fieldLevel:        {withArticle: "a log level", bare: "log level"},
	fieldComponent:    {withArticle: "a component name", bare: "component name"},
	limitKeyPlugin:    {withArticle: "a plugin name", bare: "plugin name"},
	limitKeyOperation: {withArticle: "an operation ID", bare: "operation ID"},
	limitKeyState:     {withArticle: "a log state (pending)", bare: "log state"},
	limitKeyHost:      {withArticle: "a syslog target address or socket", bare: "syslog target address or socket"},
}

// logRecentLimitKeyNames lists the keys of logRecentLimitKeys for the pipe
// registration, in the order the help text shows them.
var logRecentLimitKeyNames = []string{
	fieldLevel, fieldComponent, limitKeyPlugin, limitKeyOperation, limitKeyState, limitKeyHost,
}

// logRecentFilter is the selection `show log recent` reads from its pipe
// chain. An empty string field was not given; limit 0 means every buffered
// entry.
type logRecentFilter struct {
	level     string
	component string
	plugin    string
	opID      string
	state     string
	host      string
	limit     int
}

// inspectLogPluginFunc routes plugin log inspection through Server.InspectPlugin.
// It is a package variable so unit tests in this package can exercise external
// and fallback formatting deterministically; never written outside tests.
var inspectLogPluginFunc = func(
	s *pluginserver.Server,
	ctx context.Context,
	name string,
	input rpc.RuntimeInspectInput,
) (*pluginserver.PluginInspectResult, *opererr.Error) {
	return s.InspectPlugin(ctx, name, input)
}

// RPCs returns the RPC registrations for log commands.
// The caller is responsible for passing these to pluginserver.RegisterRPCs.
func RPCs() []plugindispatch.RPCRegistration {
	return []plugindispatch.RPCRegistration{
		{WireMethod: "ze-log:bgp-log-levels", Handler: handleLogLevels},
		{WireMethod: "ze-log:bgp-log-set", Handler: handleLogSet, Complete: completeLogSet},
		{WireMethod: "ze-log:bgp-log-recent", Handler: handleLogRecent},
	}
}

func handleLogLevels(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	live := slogutil.ListLevels()
	subs := slogutil.Subsystems()
	levels := make(map[string]string, max(len(live), len(subs)))
	descriptions := make(map[string]string, max(len(live), len(subs)))

	for _, sub := range subs {
		if lvl, ok := live[sub.Name]; ok {
			levels[sub.Name] = lvl
		} else {
			levels[sub.Name] = slogutil.EffectiveLevel(sub.Name)
		}
		descriptions[sub.Name] = sub.Description
	}
	for name, lvl := range live {
		if _, ok := levels[name]; !ok {
			levels[name] = lvl
		}
		if _, ok := descriptions[name]; !ok {
			descriptions[name] = slogutil.SubsystemDescription(name)
		}
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"levels":          levels,
			fieldDescriptions: descriptions,
			fieldCount:        len(levels),
		},
	}, nil
}

func completeLogSet(_ plugindispatch.Runtime, completed []string) []plugindispatch.Completion {
	switch len(completed) {
	case 0:
		subs := slogutil.Subsystems()
		out := make([]plugindispatch.Completion, 0, len(subs))
		for _, sub := range subs {
			out = append(out, plugindispatch.Completion{
				Value:     sub.Name,
				ShortHelp: sub.Description,
			})
		}
		return out
	case 1:
		levels := slogutil.LevelNames()
		out := make([]plugindispatch.Completion, 0, len(levels))
		for _, lvl := range levels {
			out = append(out, plugindispatch.Completion{Value: lvl})
		}
		return out
	default:
		return nil
	}
}

func handleLogSet(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if len(args) < 2 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: request log level <subsystem> <level>",
		}, nil
	}

	subsystem := args[0]
	levelStr := args[1]

	return setLevel(subsystem, levelStr), nil
}

// handleLogRecent answers `show log recent`. A word typed after the command is
// the count of `| first`, rewritten by the dispatcher (the default selector in
// register.go), and the dispatcher judges every `| limit` value by its key's
// kind, so the handler reads only pipes.
func handleLogRecent(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	filter, refusal := parseLogRecentPipes(validated.PipeOperations())
	if refusal != nil {
		return refusal, nil
	}

	if filter.plugin != "" {
		return inspectPluginLogRecent(ctx, filter.plugin, filter.level, filter.component, filter.limit, filter.opID)
	}

	ring := slogutil.GlobalLogRing()
	if filter.state != "" {
		if !strings.EqualFold(filter.state, logStatePending) {
			return logRecentRefusal(
				"unknown | limit state "+strconv.Quote(filter.state),
				"show log recent | limit state accepts only pending",
			), nil
		}
	}
	if refusal := logRecentUnheldRefusal(ring, filter); refusal != nil {
		return refusal, nil
	}

	pendingMode := filter.state != "" || filter.host != ""
	var (
		entries      []slogutil.LogEntry
		pendingCount int
		droppedCount uint64
		targetCount  int
		err          error
	)
	if pendingMode {
		entries, pendingCount, droppedCount, err = ring.PendingSnapshot(
			filter.limit, filter.level, filter.component, filter.opID, filter.host,
		)
		if err != nil {
			if errors.Is(err, slogutil.ErrUnknownSyslogTarget) {
				return unheldLogValueRefusal(limitKeyHost, filter.host, ring.SyslogTargets()), nil
			}
			return logRecentRefusal("cannot list recent log entries", err.Error()), nil //nolint:nilerr // the operator's error travels in the Response, the transport succeeded
		}
	} else {
		entries, err = ring.SnapshotWithOp(filter.limit, filter.level, filter.component, filter.opID)
		if err != nil {
			return logRecentRefusal("cannot list recent log entries", err.Error()), nil //nolint:nilerr // the operator's error travels in the Response, the transport succeeded
		}
		pendingCount, droppedCount, targetCount = ring.AllTargetsStats()
	}

	out := make([]map[string]any, 0, len(entries))
	for i := range entries {
		attributes, err := entries[i].Attributes()
		if err != nil {
			return nil, err
		}
		row := map[string]any{
			fieldTimestamp:  entries[i].Timestamp.UTC().Format("2006-01-02T15:04:05Z07:00"),
			fieldLevel:      entries[i].Level,
			fieldComponent:  entries[i].Component,
			fieldMessage:    entries[i].Message,
			fieldAttributes: attributes,
		}
		if entries[i].OpID != "" {
			row[fieldOperationID] = entries[i].OpID
		}
		out = append(out, row)
	}
	payload := plugin.Map{fieldEntries: out, fieldCount: len(out)}
	if pendingMode || targetCount > 0 {
		payload[fieldPendingCount] = pendingCount
		payload[fieldDroppedCount] = droppedCount
	}
	if filter.host != "" {
		payload[limitKeyHost] = filter.host
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   payload,
	}, nil
}

// heldNamesShownMax bounds how many held values a refusal lists.
const heldNamesShownMax = 16

// logRecentUnheldRefusal refuses a `| limit component` or `| limit operation`
// value that no entry of the local log ring carries, listing the values the
// ring holds, so an unknown name is never answered with no rows (the name
// kind of both keys, AC-13). The held set is read from the whole ring, never
// from the filtered answer, so a held name another filter excludes still
// answers. A `| limit plugin` chain never reaches it: that ring is the
// plugin's own, in its process. It answers nil when every value is held.
func logRecentUnheldRefusal(ring *slogutil.LogRing, filter logRecentFilter) *plugin.Response {
	if filter.component == "" {
		if filter.opID == "" {
			return nil
		}
	}
	// An empty level filter cannot fail to parse, so the error is never set.
	entries, err := ring.SnapshotWithOp(0, "", "", "")
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: "log recent: " + err.Error()}
	}
	if filter.component != "" {
		held := make([]string, 0, len(entries))
		for i := range entries {
			held = append(held, entries[i].Component)
		}
		if refusal := unheldLogValueRefusal(fieldComponent, filter.component, held); refusal != nil {
			return refusal
		}
	}
	if filter.opID != "" {
		held := make([]string, 0, len(entries))
		for i := range entries {
			held = append(held, entries[i].OpID)
		}
		return unheldLogValueRefusal(limitKeyOperation, filter.opID, held)
	}
	return nil
}

// unheldLogValueRefusal refuses value for `| limit <key>` when held does not
// carry it, listing at most heldNamesShownMax of the held values, sorted, and
// naming the first as the fix. It answers nil when held carries value.
func unheldLogValueRefusal(key, value string, held []string) *plugin.Response {
	names := make([]string, 0, len(held))
	for _, name := range held {
		if name == "" {
			continue
		}
		if name == value {
			return nil
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	what := cmdShowLogRecent + " holds no " + key + " " + strconv.Quote(value)
	if len(names) == 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			what,
			"no buffered log entry carries a "+key+" now, so | limit "+key+" selects nothing",
			"ze "+cmdShowLogRecent,
		))
	}
	why := "the " + key + " values the buffered log holds are " + strings.Join(names[:min(len(names), heldNamesShownMax)], ", ")
	if len(names) > heldNamesShownMax {
		why += " and " + strconv.Itoa(len(names)-heldNamesShownMax) + " more"
	}
	return plugin.OperatorErrorResponse(opererr.New(
		what, why, "ze "+cmdShowLogRecent+" | "+pipeOpLimit+" "+key+" "+names[0],
	))
}

// logRecentRefusal answers an operator error about the pipe chain of
// `show log recent`, naming the full form as its fix.
func logRecentRefusal(what, why string) *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(what, why, logRecentExample))
}

// parseLogRecentPipes reads the `| limit <key> <value>` and `| first <n>`
// operations of `show log recent`. The partition already refused a malformed
// chain typed at the CLI; the handler checks again because a caller can hand
// it operations directly (an API client, a test), and a malformed one must
// refuse rather than be dropped. Every other operation is a generic one the
// pipeline applies after the handler, so it is not read here.
func parseLogRecentPipes(ops []command.PipeOperation) (logRecentFilter, *plugin.Response) {
	var filter logRecentFilter
	values := make(map[string]string, len(logRecentLimitKeys))
	for _, op := range ops {
		if strings.EqualFold(op.Name, pipeOpFirst) {
			count, refusal := logRecentFirstCount(op.Args)
			if refusal != nil {
				return logRecentFilter{}, refusal
			}
			if filter.limit == 0 || count < filter.limit {
				filter.limit = count
			}
			continue
		}
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		key, value, refusal := logRecentLimitValue(op.Args)
		if refusal != nil {
			return logRecentFilter{}, refusal
		}
		if _, duplicate := values[key]; duplicate {
			return logRecentFilter{}, logRecentRefusal(
				"duplicate | limit "+key+" pipe operation",
				"only one | limit "+key+" filter may be given on a command line",
			)
		}
		values[key] = value
	}
	filter.level = values[fieldLevel]
	filter.component = values[fieldComponent]
	filter.plugin = values[limitKeyPlugin]
	filter.opID = values[limitKeyOperation]
	filter.state = values[limitKeyState]
	filter.host = values[limitKeyHost]
	return filter, nil
}

// logRecentLimitValue reads one `| limit <key> <value>` operation: the key
// MUST be one logRecentLimitKeys names and exactly one non-blank value MUST
// follow it.
func logRecentLimitValue(args []string) (key, value string, refusal *plugin.Response) {
	if len(args) == 0 {
		return "", "", logRecentRefusal(
			"| limit requires a key and a value",
			"show log recent narrows by | limit level, component, plugin, operation, state or host",
		)
	}
	key = strings.ToLower(strings.TrimSpace(args[0]))
	noun, known := logRecentLimitKeys[key]
	if !known {
		return "", "", logRecentRefusal(
			"unknown | limit key "+strconv.Quote(args[0]),
			"show log recent narrows by | limit level, component, plugin, operation, state or host",
		)
	}
	if len(args) > 2 {
		return "", "", logRecentRefusal(
			"| limit "+key+" takes exactly one "+noun.bare,
			"only one "+noun.bare+" may follow | limit "+key+"; quote a value holding spaces",
		)
	}
	if len(args) == 2 {
		value = strings.TrimSpace(args[1])
	}
	if value == "" {
		return "", "", logRecentRefusal(
			"| limit "+key+" requires "+noun.withArticle,
			noun.withArticle+" must follow | limit "+key,
		)
	}
	return key, value, nil
}

// logRecentFirstCount reads the entry count of one `| first <n>` operation,
// which MUST be a number of 1 or more.
func logRecentFirstCount(args []string) (int, *plugin.Response) {
	if len(args) != 1 {
		return 0, logRecentRefusal(
			"log recent: | first requires one entry count",
			"a positive number of entries must follow | first",
		)
	}
	count, err := strconv.Atoi(strings.TrimSpace(args[0]))
	if err != nil {
		return 0, logRecentRefusal(
			"log recent: | first "+strconv.Quote(args[0])+" is not a number",
			"the count of entries to show must be a positive number",
		)
	}
	if count < 1 {
		return 0, logRecentRefusal(
			"log recent: | first "+strconv.Quote(args[0])+" is below 1",
			"the count of entries to show must be a positive number",
		)
	}
	return count, nil
}

func inspectPluginLogRecent(
	ctx *plugindispatch.CommandContext,
	pluginName, level, component string,
	limit int,
	opID string,
) (*plugin.Response, error) {
	if ctx == nil {
		return logPluginServerUnavailableResponse(), nil
	}
	srv, ok := ctx.Server.(*pluginserver.Server)
	// refuse-by-default: guards handleLogRecent -- non-server runtime returns explicit operator error response
	if !ok {
		return logPluginServerUnavailableResponse(), nil
	}
	if srv == nil {
		return logPluginServerUnavailableResponse(), nil
	}

	cappedLimit := min(limit, rpc.RuntimeInspectMaxLogEntries)
	if opID != "" {
		cappedLimit = rpc.RuntimeInspectMaxLogEntries
	}

	res, opErr := inspectLogPluginFunc(srv, ctx.Context(), pluginName, rpc.RuntimeInspectInput{
		Kind:         rpc.RuntimeInspectLogRecent,
		LogLevel:     level,
		LogComponent: component,
		LogCount:     cappedLimit,
	})
	if opErr != nil {
		return plugin.OperatorErrorResponse(opErr), nil
	}

	if res.Fallback {
		data := map[string]any{
			fieldEntries:      []map[string]any{},
			fieldCount:        0,
			"plugin":          res.Plugin,
			"process-mode":    res.ProcessMode,
			"pid":             res.PID,
			"fallback":        true,
			"fallback-reason": res.FallbackReason,
			"rpc-error":       res.RPCError,
		}
		if res.Host != nil {
			data["running"] = res.Host.Running
			data["stage"] = res.Host.Stage
			stderrTail := res.Host.StderrTail
			if stderrTail == nil {
				stderrTail = []string{}
			}
			data["stderr-tail"] = stderrTail
			if res.Host.Proc != nil {
				data["host"] = res.Host.Proc
			} else if res.Host.ProcError != "" {
				data["procfs-error"] = res.Host.ProcError
			}
		}
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(data)}, nil
	}

	out := make([]map[string]any, 0, len(res.Output.LogEntries))
	for i := range res.Output.LogEntries {
		e := &res.Output.LogEntries[i]
		entryOpID, _ := e.Attributes[fieldOperationID].(string)
		if opID != "" {
			if entryOpID != opID {
				continue
			}
		}
		row := map[string]any{
			fieldTimestamp:  e.Timestamp,
			fieldLevel:      e.Level,
			fieldComponent:  e.Component,
			fieldMessage:    e.Message,
			fieldAttributes: e.Attributes,
		}
		if entryOpID != "" {
			row[fieldOperationID] = entryOpID
		}
		out = append(out, row)
		if limit > 0 {
			if len(out) >= limit {
				break
			}
		}
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldEntries:   out,
			fieldCount:     len(out),
			"plugin":       res.Plugin,
			"process-mode": res.ProcessMode,
			"pid":          res.PID,
		},
	}, nil
}

func logPluginServerUnavailableResponse() *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		"plugin inspection is unavailable",
		"the daemon plugin server is not running in this context",
		"ze show system subsystem list",
	))
}

func setLevel(subsystem, levelStr string) *plugin.Response {
	canonical := slogutil.CanonicalSubsystemName(subsystem)
	if err := slogutil.SetLevel(canonical, levelStr); err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  err.Error(),
		}
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"subsystem": canonical,
			fieldLevel:  levelStr,
		},
	}
}
