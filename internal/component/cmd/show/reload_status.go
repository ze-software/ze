// Design: docs/architecture/api/commands.md -- show verb RPC registration
// Overview: doc.go -- show verb package registration
// Related: show.go -- the other process-global show handlers (health, warnings, uptime)
// Related: reload_history.go -- the | history view of show system reload

package show

import (
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	cmdShowSystemReload  = "show system reload"
	reloadKeyStatus      = "status"
	reloadKeyHistory     = "history"
	reloadCommandExample = "ze show system reload | status"
)

// `show system reload` stays in the CENTRAL show package on purpose. The
// reload generation counter is process-global daemon state with no removable
// owner -- the same class as `show warnings` and `show health` -- so it does
// not belong to any plugin's subtree (ai/rules/plugins.md). In particular it is
// NOT `show config reload-status`: that subtree is owned by
// internal/plugins/config-cli, and hanging a centrally-handled command off a
// plugin's schema inverts the removal test.
func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-system-reload",
			Handler:    handleShowSystemReload,
		},
	)
	command.RegisterShape([]string{cmdShowSystemReload}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowSystemReload}, command.ColumnOrder{reloadKeyStatus, reloadKeyHistory})
	command.RegisterPipeFilters([]string{cmdShowSystemReload},
		command.PipeFilter{
			Name:        pipeOpStatus,
			Description: "Show the reload generation, last outcome, its time, and last operation ID alone",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpHistory,
			Description: "Show the reload transaction history alone, newest first",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow the reload history to one transaction by operation ID",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyOperation},
			KeyKinds:    map[string]string{limitKeyOperation: command.ValueKindName},
		},
		command.PipeFilter{
			Name:        pipeOpFirst,
			Description: "Limit the reload history to the newest N transactions (1-32)",
			Argument:    command.ArgCount,
		},
	)
}

// handleShowSystemReload answers `show system reload`: the reload status and
// the reload history side by side, `| status` for the status alone and
// `| history` for the history alone. `| limit operation <id>` and `| first <n>`
// narrow the history.
// A word typed after the command is its `| limit operation` value, rewritten
// by the dispatcher (the default selector in register_limit_kinds.go).
func handleShowSystemReload(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	ops := validated.PipeOperations()
	opID, _, refusal := extractLimitOperationTarget(validated, reloadHistoryOpExample)
	if refusal != nil {
		return refusal, nil
	}
	limit, refusal := extractFirstPipeCount(ops, defaultReloadHistoryLimit, maxReloadHistoryLimit, cmdShowSystemReload, reloadHistoryExample)
	if refusal != nil {
		return refusal, nil
	}
	if opID != "" {
		if refusal := reloadOperationRefusal(ctx, opID); refusal != nil {
			return refusal, nil
		}
	}

	// `| status` replaces the answer, so the dispatcher hands it last and
	// nothing after it: with `| history` before it, the status is the answer.
	// `| history` selects the history rows, which `| first` and `| limit
	// operation` narrow wherever they are typed before a view.
	wantStatus := command.HasPipeOperation(ops, pipeOpStatus)
	if command.HasPipeOperation(ops, pipeOpHistory) {
		if !wantStatus {
			return &plugin.Response{Status: plugin.StatusDone, Data: reloadHistoryData(ctx, limit, opID)}, nil
		}
	}
	status, refusal := reloadStatusData(ctx)
	if refusal != nil {
		return refusal, nil
	}
	if wantStatus {
		return &plugin.Response{Status: plugin.StatusDone, Data: status}, nil
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			reloadKeyStatus:  status,
			reloadKeyHistory: reloadHistoryData(ctx, limit, opID),
		},
	}, nil
}

// reloadStatusData returns the reload generation counter, the outcome of the
// most recent reload, when it finished, and the last operation ID when
// recorded. With no daemon it refuses: a generation is only meaningful from
// the running daemon.
//
// The counter advances on every PROCESSED reload, applied or rejected, which is
// what makes it usable as a fence. A reload that rejects a change (l2tp
// refusing a listener rebind) or that changes nothing leaves no other
// observable trace, so an observer that wants to assert "the reload ran and
// correctly left this alone" has nothing else to wait on. It reads the
// generation, triggers the reload, polls until the generation advances, then
// asserts. See internal/component/plugin/server/reload_generation.go.
func reloadStatusData(ctx *plugindispatch.CommandContext) (plugin.Map, *plugin.Response) {
	if ctx == nil {
		return nil, reloadDaemonRefusal()
	}
	srv, ok := ctx.Server.(*pluginserver.Server)
	if !ok {
		return nil, reloadDaemonRefusal()
	}
	if srv == nil {
		return nil, reloadDaemonRefusal()
	}

	generation, outcome, at, opID := srv.ReloadStatusWithOp()
	data := plugin.Map{
		"generation":   generation,
		"last-outcome": outcome,
	}
	// Zero time before the first reload: report the field as empty rather than
	// as a year-1 timestamp, so an observer can tell "never reloaded" from a
	// real completion time.
	if at.IsZero() {
		data["last-reload-at"] = ""
	} else {
		data["last-reload-at"] = at.UTC().Format(time.RFC3339)
	}
	if opID != "" {
		data["last-operation-id"] = opID
	}
	return data, nil
}

// reloadOperationRefusal refuses a `| limit operation` value that no recorded
// reload transaction carries, listing the operation IDs the history holds, so
// an unknown ID is never answered with an empty history. With no daemon there
// is no history to judge against: the history view then answers empty and
// the status view refuses through reloadStatusData.
func reloadOperationRefusal(ctx *plugindispatch.CommandContext, opID string) *plugin.Response {
	if ctx == nil {
		// refuse-by-default: guards handleShowSystemReload -- no daemon, no history to judge
		return nil
	}
	srv, ok := ctx.Server.(*pluginserver.Server)
	// refuse-by-default: guards handleShowSystemReload -- non-server runtime has no reload history to judge
	if !ok {
		return nil
	}
	if srv == nil {
		// refuse-by-default: guards handleShowSystemReload -- no daemon, no history to judge
		return nil
	}
	records := srv.ReloadHistory(0, "")
	held := make([]string, 0, len(records))
	for i := range records {
		held = append(held, records[i].OpID)
	}
	return unheldNameRefusal(cmdShowSystemReload, limitKeyOperation, opID, held, false)
}

func reloadDaemonRefusal() *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		msgDaemonNotRunning,
		"reload status is only available from a running ze daemon",
		"ze start <config-file>",
	))
}
