// Design: docs/architecture/api/commands.md -- an interactive session's monitor runs the typed command's own streaming handler
// Related: service_ssh.go -- admitSSHStream, the admission the exec stream shares
// Related: session_factory.go -- hands each session model its monitor factory

//go:build ze_ssh

package hub

import (
	"bytes"
	"context"
	"sync"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// monitorSessionEventsMax is the depth of a monitor session's event channel:
// the lines its handler wrote that the session model has not drained yet. A
// line written while the channel is full waits for the model's next poll, or
// for the session's end.
const monitorSessionEventsMax = 64

// monitorSessionLineBytesMax bounds the bytes a monitor session holds of one
// line before the handler ends it with a newline. A longer line is handed to
// the model in pieces of this size.
const monitorSessionLineBytesMax = 64 * 1024

// errLiveViewNoDispatcher refuses a live-view line typed before the daemon's
// command dispatcher is up: the line cannot be authorized, so its view does
// not open.
var errLiveViewNoDispatcher = opererr.New("the live view did not open",
	"the daemon's command dispatcher is not running yet, so the line cannot be authorized",
	"wait for the daemon to finish starting, then repeat the command")

// sshMonitorSessionFactory is the monitor factory of an interactive SSH
// session, the SSH session model and the `ze cli` TUI alike. A line typed
// there is admitted as the exec stream admits it (admitSSHStream): read once
// with the dispatcher's resolver, accounted and authorized as read under the
// session's identity, and looked up, so the handler that runs is the one
// registered for the typed command, handed its validated arguments and the
// operations it declares (`monitor bgp | limit direction received` runs the
// BGP monitor narrowed to received events, `monitor system netlink` the
// netlink monitor). A refused line starts no session and is the error.
//
// The session presents its events itself, as the `ze cli` monitor stream
// does, so it states command.StreamRenderingClientPresentation: the daemon
// applies every operation before the presentation suffix and the session
// applies the suffix (command.PresentStreamSuffix), the format typed or, when
// the line names none, the monitor event formatter, so `monitor event` shows
// the same compact lines in the session as from `ze cli`, and `| save` writes
// the events the session showed.
//
// A command that registers a MonitorProvider is presented full-screen by that
// provider rather than as lines, after the same admission, with the
// operations the monitor declares on its context.
func sshMonitorSessionFactory(apiServer *pluginserver.Server, d *plugindispatch.Dispatcher) zessh.MonitorSessionFactory {
	return func(username, remoteAddr string, authorizer plugin.Authorizer) contract.MonitorFactory {
		return func(ctx context.Context, input string) (*contract.MonitorSession, error) {
			caller := sshStreamCaller(ctx, apiServer, username, remoteAddr, authorizer)
			stream, err := admitSSHStream(d, caller, zessh.StreamRequest{Line: input, Rendering: command.StreamRenderingClientPresentation})
			if err != nil {
				return nil, err
			}
			if provider, _ := plugindispatch.GetMonitorProvider(stream.line.Command()); provider != nil {
				return startProviderMonitorSession(ctx, provider, stream)
			}
			presentation, err := presentMonitorSession(input)
			if err != nil {
				stream.end()
				d.ReportRefusedLine(caller, input, plugindispatch.RefusalLine)
				return nil, err
			}
			return startHandlerMonitorSession(ctx, apiServer, username, stream, presentation), nil
		}
	}
}

// monitorSessionPresentation is what a line-mode monitor session applies to
// each event the daemon hands it: the line's presentation suffix and the
// `| save` files it names.
type monitorSessionPresentation struct {
	present func(string) string
	saves   *command.StreamSaves
}

// presentMonitorSession reads the presentation suffix of a monitor line, as
// the `ze cli` monitor stream reads it (cliClient.StreamMonitor). With no
// monitor event formatter registered (a build without the BGP monitor), an
// event is shown as the daemon handed it.
func presentMonitorSession(input string) (monitorSessionPresentation, error) {
	formatter := plugindispatch.MonitorEventFormatter()
	if formatter == nil {
		formatter = func(event string) string { return event }
	}
	present, saves, refusal := command.PresentStreamSuffix(input, formatter)
	if refusal != "" {
		return monitorSessionPresentation{}, opererr.New("the monitor did not start", refusal,
			"remove the refused pipe and repeat the monitor command")
	}
	return monitorSessionPresentation{present: present, saves: saves}, nil
}

// sshLiveViewAdmission is the live-view admission of an interactive SSH
// session, the SSH session model and the `ze cli` TUI alike. A typed line
// that opens a stream-backed registered live view (the bare `monitor bgp`
// dashboard, the `monitor ping` and `monitor traceroute` views) is admitted as
// sshMonitorSessionFactory admits a stream line (admitSSHStream): read once
// with the dispatcher's resolver, accounted and authorized as read under the
// session's identity, and looked up, so a profile that denies the command
// refuses the view as it refuses the stream. Non-streaming AI live views
// (`request ai prompt`, `request ai chat`) are accounted and authorized under `edit`
// rules (isReadOnly false) via admitSSHAILiveView without requiring a daemon
// streaming handler. A refused line is the error and opens no view; an
// admitted one answers the close of its accounting interval, which the model
// calls when the view ends.
//
// The view presents the line's pipe chain itself, a `| save` included, so the
// line is read as a client that presents does
// (command.StreamRenderingClientPresentation).
//
// The server is looked up at each line, because a session can open before
// the daemon's API server is up; with no server or no dispatcher the line is
// refused, never opened unadmitted.
func sshLiveViewAdmission(apiServer func() *pluginserver.Server, username, remoteAddr string, authorizer plugin.Authorizer) contract.LiveViewAdmission {
	return func(ctx context.Context, line string) (func(), error) {
		if apiServer == nil {
			return nil, errLiveViewNoDispatcher
		}
		server := apiServer()
		if server == nil {
			return nil, errLiveViewNoDispatcher
		}
		d := server.Dispatcher()
		if d == nil {
			return nil, errLiveViewNoDispatcher
		}
		caller := sshStreamCaller(ctx, server, username, remoteAddr, authorizer)
		if key, prefix, ok := cli.ResolveViewKey(line); ok {
			if isAILiveViewKey(key) {
				return admitSSHAILiveView(d, caller, username, remoteAddr, authorizer, prefix, line)
			}
		}
		stream, err := admitSSHStream(d, caller, zessh.StreamRequest{Line: line, Rendering: command.StreamRenderingClientPresentation})
		if err != nil {
			return nil, err
		}
		return stream.end, nil
	}
}

func isAILiveViewKey(key string) bool {
	return key == cli.ViewKeyAI || key == cli.ViewKeyAIChat
}

// admitSSHAILiveView accounts and authorizes a typed request ai prompt or
// request ai chat line under edit RBAC rules (VerbRequest is RoleAction),
// failing closed with the denying profile name before the view opens.
func admitSSHAILiveView(d *plugindispatch.Dispatcher, caller *plugindispatch.CommandContext, username, remoteAddr string, authorizer plugin.Authorizer, prefix, line string) (func(), error) {
	end := d.BeginAccounting(caller, line)
	allowed, denyingProfile := authorizeAIAction(&aiSessionContext{
		Username:   username,
		RemoteAddr: remoteAddr,
		Authorizer: authorizer,
	}, prefix, false)
	if !allowed {
		end()
		d.ReportRefusedLine(caller, line, plugindispatch.RefusalAuthorization)
		return nil, aiAuthorizationDeniedError(prefix, denyingProfile)
	}
	return end, nil
}

// startProviderMonitorSession presents an admitted stream full-screen through
// the command's MonitorProvider. The provider receives the words the stream
// lookup judged and, on its context, the operations the monitor declares
// (command.PipeOperationsFromContext). The accounting interval the admission
// opened closes when the session is canceled, or at once when the provider
// refuses.
func startProviderMonitorSession(ctx context.Context, provider *plugindispatch.MonitorProvider, stream *sshAdmittedStream) (*contract.MonitorSession, error) {
	providerCtx := command.ContextWithPipeOperations(ctx, stream.args.PipeOperations())
	providerCtx = command.ContextWithInstance(providerCtx, stream.args.Instance())
	events, render, cancel, err := provider.CreateFn(providerCtx, stream.args.Tokens())
	if err != nil {
		stream.end()
		return nil, err
	}
	end := sync.OnceFunc(stream.end)
	return &contract.MonitorSession{
		EventChan: events,
		Cancel: func() {
			cancel()
			end()
		},
		RenderFunc: render,
	}, nil
}

// handlerMonitorSession runs an admitted stream's handler for one monitor
// session, each line the handler writes becoming one event of the session's
// channel.
//
// Lifecycle: startHandlerMonitorSession makes the channel and starts run, the
// session's one goroutine. The session's Cancel cancels ctx, which ends the
// handler's writes; run then closes the accounting interval the admission
// opened, then the channel. A handler that returns on its own ends run the
// same way.
type handlerMonitorSession struct {
	ctx          context.Context
	apiServer    *pluginserver.Server
	username     string
	stream       *sshAdmittedStream
	presentation monitorSessionPresentation
	events       chan string
}

// startHandlerMonitorSession starts the worker of a line-mode monitor session
// and answers the session the model polls.
func startHandlerMonitorSession(ctx context.Context, apiServer *pluginserver.Server, username string, stream *sshAdmittedStream, presentation monitorSessionPresentation) *contract.MonitorSession {
	streamCtx, cancel := context.WithCancel(ctx)
	session := &handlerMonitorSession{
		ctx:          streamCtx,
		apiServer:    apiServer,
		username:     username,
		stream:       stream,
		presentation: presentation,
		events:       make(chan string, monitorSessionEventsMax),
	}
	go session.run()
	return &contract.MonitorSession{EventChan: session.events, Cancel: cancel}
}

// run is the session's worker. A handler that refuses or fails while the
// session still runs hands its error as the last line, so the operator sees
// why the monitor ended, and its `| save` files are abandoned. A monitor the
// operator stopped, or one whose handler ended on its own, commits them: the
// events shown are the answer they hold.
func (s *handlerMonitorSession) run() {
	// The accounting interval closes before the channel does, so a reader
	// that saw the channel close sees the interval closed.
	defer close(s.events)
	defer s.stream.end()
	writer := &monitorSessionWriter{ctx: s.ctx, events: s.events, presentation: s.presentation}
	handlerCtx := plugin.WithCallerAuthorizer(s.ctx, s.stream.authorizer)
	err := containStream(taskSSHInteractiveStream, s.stream.line.Command(), func() error {
		return s.stream.handler(handlerCtx, s.apiServer, writer, s.username, s.stream.args)
	})
	flushErr := writer.flush()
	if err == nil {
		err = flushErr
	}
	// The operator stopped the monitor: the cancellation is no failure.
	if s.ctx.Err() != nil {
		s.report(s.presentation.saves.Commit())
		return
	}
	if err == nil {
		s.report(s.presentation.saves.Commit())
		return
	}
	if abortErr := s.presentation.saves.Abort(); abortErr != nil {
		raiseMonitorSessionFailed()
		slogutil.Logger("ssh").Warn("monitor save cleanup failed", "code", codeDoctorMonitorSessionFailed,
			"fix", monitorSessionFailedFix, "user", s.username, "error", abortErr)
	}
	s.report(err)
}

// report hands err to the operator as the session's last line. A session the
// operator already stopped has no line to show it on, so the error is logged
// and raised under codeDoctorMonitorSessionFailed.
func (s *handlerMonitorSession) report(err error) {
	if err == nil {
		return
	}
	select {
	case s.events <- "error: " + err.Error():
	case <-s.ctx.Done():
		raiseMonitorSessionFailed()
		slogutil.Logger("ssh").Warn("monitor session ended with an error the stopped session cannot show",
			"code", codeDoctorMonitorSessionFailed, "fix", monitorSessionFailedFix, "user", s.username, "error", err)
	}
}

// monitorSessionWriter hands each line a streaming handler writes to a
// monitor session's event channel, without its newline, presented by the
// session's presentation suffix and copied to its `| save` files. A write
// waits while the channel is full and fails with the context's error once the
// session is canceled, which ends the handler. NOT safe for concurrent use:
// one handler writes to it from the session's worker.
type monitorSessionWriter struct {
	ctx          context.Context
	events       chan<- string
	presentation monitorSessionPresentation
	pending      []byte
}

// Write splits p into lines, holding a line that has no newline yet until a
// later write ends it, or it reaches monitorSessionLineBytesMax.
func (w *monitorSessionWriter) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		take := min(len(p), monitorSessionLineBytesMax-len(w.pending))
		if newline := bytes.IndexByte(p[:take], '\n'); newline >= 0 {
			w.pending = append(w.pending, p[:newline]...)
			written += newline + 1
			p = p[newline+1:]
			if err := w.send(); err != nil {
				return written, err
			}
			continue
		}
		w.pending = append(w.pending, p[:take]...)
		written += take
		p = p[take:]
		if len(w.pending) < monitorSessionLineBytesMax {
			continue
		}
		if err := w.send(); err != nil {
			return written, err
		}
	}
	return written, nil
}

// flush hands over the line the handler left without a newline, if any.
func (w *monitorSessionWriter) flush() error {
	if len(w.pending) == 0 {
		return nil
	}
	return w.send()
}

// send presents the held line, empties the hold, and hands the presented line
// to the save files and the channel. A presentation that renders the line
// empty shows nothing, as the `ze cli` monitor stream does.
func (w *monitorSessionWriter) send() error {
	line := w.presentation.present(string(w.pending))
	w.pending = w.pending[:0]
	if line == "" {
		return nil
	}
	if err := w.presentation.saves.WriteString(line); err != nil {
		return err
	}
	if err := w.presentation.saves.WriteString("\n"); err != nil {
		return err
	}
	select {
	case w.events <- line:
		return nil
	case <-w.ctx.Done():
		return w.ctx.Err()
	}
}
