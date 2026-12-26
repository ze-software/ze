// Design: docs/plugin-development/testing.md -- configured-target conformance through daemon-owned admission
// Related: register.go -- local `show plugin conformance run` and RPC registration
// Related: conformance.go -- Run, the checker shared by local and daemon routes

package conformance

import (
	"context"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// handleRequestConformance answers `request plugin conformance name <endpoint>`.
//
// Only an external bus endpoint already accepted in this server's running
// configuration generation may be started, and it runs in the accepted working
// directory. Caller cancellation and server Stop both cancel and join the
// query's isolated process group before returning. A completed failed check
// retains its full checks report under StatusError; an admission refusal or
// interruption carries no fabricated report.
func handleRequestConformance(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	name, found := validated.Value(leafName)
	if !found {
		args := validated.Tokens()
		if ctx != nil {
			args = ctx.ArgsOrSelector(args, leafName)
		}
		if len(args) > 0 {
			name = args[0]
		}
	}
	if strings.TrimSpace(name) == "" {
		refusal := opererr.New(
			"request plugin conformance requires an accepted external plugin name",
			"no plugin name was provided, so nothing was started",
			"request plugin conformance name <plugin-name>")
		return &plugin.Response{Status: plugin.StatusError, Error: refusal.Error()}, refusal
	}

	if ctx == nil {
		refusal := opererr.New(
			"request plugin conformance refused: server is unavailable",
			"no running daemon generation is attached to this command context",
			"show daemon status")
		return &plugin.Response{Status: plugin.StatusError, Error: refusal.Error()}, refusal
	}
	srv, ok := ctx.Server.(*pluginserver.Server)
	if !ok {
		refusal := opererr.New(
			"request plugin conformance refused: server is unavailable",
			"no running daemon generation is attached to this command context",
			"show daemon status")
		return &plugin.Response{Status: plugin.StatusError, Error: refusal.Error()}, refusal
	}
	if srv == nil {
		refusal := opererr.New(
			"request plugin conformance refused: server is unavailable",
			"no running daemon generation is attached to this command context",
			"show daemon status")
		return &plugin.Response{Status: plugin.StatusError, Error: refusal.Error()}, refusal
	}
	if err := srv.CheckAdmission(); err != nil {
		refusal := opererr.Wrap(err,
			"request plugin conformance refused: server is stopping",
			"the owning daemon generation is no longer admitting plugin conformance checks",
			"show daemon status")
		return &plugin.Response{Status: plugin.StatusError, Error: refusal.Error()}, refusal
	}
	if err := ctx.Context().Err(); err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}

	target, admitted := srv.AcceptedExternalPlugin(name)
	if !admitted {
		refusal := opererr.New(
			"request plugin conformance refused: external plugin "+name+" is not accepted in the running configuration",
			"only external bus endpoints promoted into the running configuration may be checked by the daemon",
			"show plugin declarations")
		return &plugin.Response{Status: plugin.StatusError, Error: refusal.Error()}, refusal
	}

	budget, err := plugin.QueryBudget()
	if err != nil {
		refusal := opererr.Wrap(err,
			"request plugin conformance has no time budget to give "+name,
			"the budget is read from ze.plugin.query.timeout, and a program cannot answer in no time, so nothing was started",
			"show daemon status")
		return &plugin.Response{Status: plugin.StatusError, Error: refusal.Error()}, refusal
	}

	queryCtx, cancelQuery := context.WithCancel(ctx.Context())
	defer cancelQuery()

	done := make(chan struct{})
	withdraw, stopErr := ctx.Server.OnStop(func() error {
		cancelQuery()
		<-done
		return nil
	})
	if stopErr != nil {
		close(done)
		refusal := opererr.Wrap(stopErr,
			"request plugin conformance refused: server is stopping",
			"the owning daemon generation is no longer admitting plugin conformance checks",
			"show daemon status")
		return &plugin.Response{Status: plugin.StatusError, Error: refusal.Error()}, refusal
	}
	// LIFO order: close(done) runs before withdraw(), so a Stop already waiting
	// on <-done unblocks cleanly as soon as Run returns.
	defer withdraw()
	defer close(done)

	if err := queryCtx.Err(); err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}

	report, err := Run(queryCtx, Target{
		Name:    target.Name,
		Run:     target.Run,
		WorkDir: target.WorkDir,
	}, budget)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}

	payload := plugin.Map{keyChecks: report.Rows}
	if report.Verdict == VerdictFail {
		failure := opererr.New(
			"plugin conformance check failed for "+target.Name,
			"one or more conformance checks failed; inspect the checks rows for details",
			"request plugin conformance name "+target.Name)
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  failure.Error(),
			Data:   payload,
		}, failure
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   payload,
	}, nil
}

// completeAcceptedExternalPlugins offers the accepted external bus endpoint
// names for `request plugin conformance name <TAB>`.
func completeAcceptedExternalPlugins(s plugindispatch.Runtime, _ []string) []plugindispatch.Completion {
	srv, ok := s.(*pluginserver.Server)
	// refuse-by-default: guards init -- non-server runtime yields no completion candidates
	if !ok {
		return nil
	}
	if srv == nil {
		return nil
	}
	names := srv.AcceptedExternalPluginNames()
	out := make([]plugindispatch.Completion, 0, len(names))
	for _, name := range names {
		out = append(out, plugindispatch.Completion{
			Value:     name,
			ShortHelp: "Accepted external plugin endpoint",
		})
	}
	return out
}
