// Design: docs/architecture/api/commands.md -- shared terminal stream dispatch.
// Related: main_servers.go -- single-response dispatcher and trusted identities.

package hub

import (
	"context"
	"io"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
)

// serverStreamDispatcher adapts the same registered streaming handlers SSH uses
// to an authenticated terminal transport. A stream MUST end with either the
// request or daemon; the caller MUST stop reading when it cancels its request.
func serverStreamDispatcher(s *pluginserver.Server) plugin.CommandStreamDispatcher {
	return func(ctx context.Context, caller plugin.CallerIdentity, input string, output io.Writer) (bool, error) {
		return serverStreamCommand(s, ctx, caller, input, func(streamCtx context.Context, accepted plugin.CallerIdentity, cmdName string, handler plugindispatch.StreamingHandler, args command.ValidatedArgs) error {
			streamCtx = plugin.WithCallerAuthorizer(streamCtx, accepted.Authorizer)
			return containStream(taskWebStream, cmdName, func() error {
				return handler(streamCtx, runtimeOf(s), output, accepted.Username, args)
			})
		})
	}
}

// serverStreamAdmission shares raw streaming's checks without starting its raw
// producer. The admitted continuation owns the same accounting interval.
func serverStreamAdmission(s *pluginserver.Server) plugin.CommandStreamAdmission {
	return func(ctx context.Context, caller plugin.CallerIdentity, input string, run func(context.Context, plugin.CallerIdentity) error) (bool, error) {
		return serverStreamCommand(s, ctx, caller, input, func(streamCtx context.Context, accepted plugin.CallerIdentity, _ string, _ plugindispatch.StreamingHandler, _ command.ValidatedArgs) error {
			return run(streamCtx, accepted)
		})
	}
}

func serverStreamCommand(s *pluginserver.Server, ctx context.Context, caller plugin.CallerIdentity, input string, run func(context.Context, plugin.CallerIdentity, string, plugindispatch.StreamingHandler, command.ValidatedArgs) error) (bool, error) {
	if !plugindispatch.IsStreamingCommand(input) {
		return false, nil
	}
	daemonContext := s.Context()
	if daemonContext == nil {
		return true, errServerNotReady
	}
	d := s.Dispatcher()
	if d == nil {
		return true, errServerNotReady
	}
	if caller.Authorizer == nil {
		caller.Authorizer = plugin.CallerAuthorizer(ctx)
	}
	cmdCtx := &plugindispatch.CommandContext{
		Server: runtimeOf(s), Username: caller.Username, RemoteAddr: caller.RemoteAddr,
		Surface: audit.Web, Authorizer: caller.Authorizer, Sender: plugin.OperatorSender(),
		RequestContext: ctx,
	}
	if caller.Surface != "" {
		cmdCtx.Surface = caller.Surface
	}
	// The typed line, chain included, is read once, as Dispatch reads a
	// one-shot line (Dispatcher.ReadStreamLine): the line accounted,
	// authorized and run is that line as read, and a line the read refuses is
	// accounted as typed and refused before authorization.
	line, readErr := d.ReadStreamLine(input, command.StreamRenderingEngine)
	accounted := input
	if readErr == nil {
		accounted = line.Text()
	}
	defer d.BeginAccounting(cmdCtx, accounted)()
	if readErr != nil {
		d.ReportRefusedLine(cmdCtx, input, plugindispatch.RefusalLine)
		return true, readErr
	}
	if !d.IsAuthorized(cmdCtx, accounted, true) {
		d.ReportRefusedLine(cmdCtx, accounted, plugindispatch.RefusalAuthorization)
		return true, plugin.ErrStreamUnauthorized
	}
	// The lookup hands the handler the operations the monitor declares and
	// runs the residual chain over each event (GetStreamingHandlerRendered).
	handler, args, err := plugindispatch.GetStreamingHandlerRendered(&line)
	if err != nil {
		d.ReportRefusedLine(cmdCtx, accounted, plugindispatch.RefusalLine)
		return true, err
	}
	if handler == nil {
		d.ReportRefusedLine(cmdCtx, accounted, plugindispatch.RefusalUnavailable)
		return true, opererr.New("the monitor command is no longer registered", "its owning plugin stopped before the stream opened", "run help monitor and select an available monitor")
	}
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(daemonContext, cancel)
	defer stop()
	if err := streamCtx.Err(); err != nil {
		d.ReportRefusedLine(cmdCtx, accounted, plugindispatch.RefusalUnavailable)
		return true, err
	}
	runErr := run(streamCtx, caller, line.Command(), handler, args)
	if streamCtx.Err() != nil {
		if ctx.Err() == nil {
			return true, opererr.New("the daemon stopped this monitor", "live answers are no longer available from this daemon", "sign in again after the daemon starts and repeat the monitor command")
		}
	}
	return true, runErr
}
