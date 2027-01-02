//go:build ze_ssh

// Design: docs/architecture/hub-architecture.md -- ze-cli SSH session subsystem streams.
// Design: docs/architecture/api/ipc_protocol.md -- ze-cli v1 bounded !<sid> streams.
// Related: cli_subsystem.go -- dispatches Streams() through shared SSH admission helpers.
// Related: ssh_monitor_session.go -- shares admitSSHStream, admitSSHAILiveView, and monitor workers.

package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/ai"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/component/command"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	cliDashboardPollInterval       = 1 * time.Second
	cliConfirmPollInterval         = 250 * time.Millisecond
	cliEditorPollInterval          = 2 * time.Second
	cliSubsystemStreamClosedReason = "closed"
)

type cliSubsystemStreams struct {
	backend             *cliSubsystemBackend
	dashPollInterval    time.Duration
	confirmPollInterval time.Duration
}

func newCLISubsystemStreams(b *cliSubsystemBackend) *cliSubsystemStreams {
	return &cliSubsystemStreams{
		backend:             b,
		dashPollInterval:    cliDashboardPollInterval,
		confirmPollInterval: cliConfirmPollInterval,
	}
}

func (s *cliSubsystemStreams) OpenStream(
	ctx context.Context,
	sid uint64,
	req protocol.StreamOpenRequest,
	emit func(protocol.PushData),
	end func(protocol.PushEnd),
) (protocol.StreamHandle, []byte, error) {
	switch req.Kind {
	case protocol.StreamKindDashboard:
		return s.openDashboardStream(ctx, sid, req, emit, end)
	case protocol.StreamKindPing, protocol.StreamKindTraceroute, protocol.StreamKindMonitor:
		return s.openCommandStream(ctx, sid, req, emit, end)
	case protocol.StreamKindConfirm:
		return s.openConfirmStream(ctx, sid, emit, end)
	case protocol.StreamKindEditor:
		return s.openEditorStream(ctx, sid, emit, end)
	case protocol.StreamKindAI:
		return s.openAIStream(ctx, sid, req, emit, end)
	default:
		return nil, nil, opererr.New(
			fmt.Sprintf("unsupported stream kind %q", req.Kind),
			"ze-cli supports dashboard, ping, traceroute, monitor, confirm, ai, and editor streams",
			cliSubsystemFixCmd,
		)
	}
}

func (s *cliSubsystemStreams) dispatcher() (*pluginserver.Server, *plugindispatch.Dispatcher, error) {
	apiServer := s.backend.apiServer()
	if apiServer == nil {
		return nil, nil, errLiveViewNoDispatcher
	}
	d := apiServer.Dispatcher()
	if d == nil {
		return nil, nil, errLiveViewNoDispatcher
	}
	return apiServer, d, nil
}

func (s *cliSubsystemStreams) openDashboardStream(
	ctx context.Context,
	sid uint64,
	req protocol.StreamOpenRequest,
	emit func(protocol.PushData),
	end func(protocol.PushEnd),
) (protocol.StreamHandle, []byte, error) {
	apiServer, d, err := s.dispatcher()
	if err != nil {
		return nil, nil, err
	}
	cmdLine := strings.TrimSpace(req.Command)
	if cmdLine == "" {
		cmdLine = "monitor bgp"
	}

	caller := sshStreamCaller(ctx, apiServer, s.backend.sessCtx.User, s.backend.sessCtx.RemoteAddr, s.backend.sessCtx.Authorizer)
	admitted, err := admitSSHStream(d, caller, zessh.StreamRequest{
		Line:      cmdLine,
		Rendering: command.StreamRenderingClientPresentation,
	})
	if err != nil {
		return nil, nil, err
	}

	initialSnap, err := s.fetchDashboardSnapshotJSON()
	if err != nil {
		admitted.end()
		d.ReportRefusedLine(caller, cmdLine, plugindispatch.RefusalUnavailable)
		return nil, nil, err
	}

	interval := s.dashPollInterval
	if interval <= 0 {
		interval = cliDashboardPollInterval
	}

	workerCtx, cancel := context.WithCancel(ctx)
	w := &dashboardStreamWorker{
		sid:          sid,
		ctx:          workerCtx,
		cancel:       cancel,
		interval:     interval,
		fetch:        s.fetchDashboardSnapshotJSON,
		endAdmission: sync.OnceFunc(admitted.end),
		emit:         emit,
		end:          end,
		done:         make(chan struct{}),
	}
	go w.run()
	return w, initialSnap, nil
}

func (s *cliSubsystemStreams) fetchDashboardSnapshotJSON() ([]byte, error) {
	if s.backend.executor == nil {
		return nil, errInteractiveUnavailable
	}
	rendered, execErr := s.backend.executor("show bgp")
	if rendered != nil {
		defer rendered.TransportComplete()
	}
	if execErr == nil {
		execErr = flattenRecordRows(rendered)
	}
	if execErr != nil {
		return nil, execErr
	}
	var snap protocol.DashboardSnapshot
	if data := extractCommandResponseData(rendered); len(data) > 0 {
		if unmarshalErr := json.Unmarshal(data, &snap); unmarshalErr != nil {
			return nil, fmt.Errorf("parse dashboard snapshot: %w", unmarshalErr)
		}
	}
	encoded, err := json.Marshal(snap)
	if err != nil {
		return nil, fmt.Errorf("encode dashboard snapshot: %w", err)
	}
	return encoded, nil
}

type dashboardStreamWorker struct {
	sid          uint64
	ctx          context.Context
	cancel       context.CancelFunc
	interval     time.Duration
	fetch        func() ([]byte, error)
	endAdmission func()
	emit         func(protocol.PushData)
	end          func(protocol.PushEnd)
	done         chan struct{}
}

func (w *dashboardStreamWorker) run() {
	defer close(w.done)
	defer w.endAdmission()

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	reason := cliSubsystemStreamClosedReason
	var endErr *protocol.OperErrPayload

	for {
		select {
		case <-w.ctx.Done():
			w.end(protocol.PushEnd{StreamID: w.sid, Reason: reason, Error: endErr})
			return
		case <-ticker.C:
			raw, err := w.fetch()
			if err != nil {
				if w.ctx.Err() != nil {
					w.end(protocol.PushEnd{StreamID: w.sid, Reason: reason})
					return
				}
				payload := operErrPayloadFromExec(err)
				reason = cliSubsystemErrorStatus
				endErr = &payload
				w.end(protocol.PushEnd{StreamID: w.sid, Reason: reason, Error: endErr})
				return
			}
			w.emit(protocol.PushData{
				StreamID: w.sid,
				Payload:  json.RawMessage(raw),
			})
		}
	}
}

func (w *dashboardStreamWorker) Close() error {
	w.cancel()
	<-w.done
	return nil
}

func (s *cliSubsystemStreams) openCommandStream(
	ctx context.Context,
	sid uint64,
	req protocol.StreamOpenRequest,
	emit func(protocol.PushData),
	end func(protocol.PushEnd),
) (protocol.StreamHandle, []byte, error) {
	apiServer, d, err := s.dispatcher()
	if err != nil {
		return nil, nil, err
	}
	cmdLine, err := normalizeCommandStreamLine(req.Kind, req.Command)
	if err != nil {
		return nil, nil, err
	}

	caller := sshStreamCaller(ctx, apiServer, s.backend.sessCtx.User, s.backend.sessCtx.RemoteAddr, s.backend.sessCtx.Authorizer)
	admitted, err := admitSSHStream(d, caller, zessh.StreamRequest{
		Line:      cmdLine,
		Rendering: command.StreamRenderingClientPresentation,
	})
	if err != nil {
		return nil, nil, err
	}

	workerCtx, cancel := context.WithCancel(ctx)
	var session *contract.MonitorSession
	if provider, _ := plugindispatch.GetMonitorProvider(admitted.line.Command()); provider != nil {
		session, err = startProviderMonitorSession(workerCtx, provider, admitted)
		if err != nil {
			cancel()
			return nil, nil, err
		}
	} else {
		presentation, presErr := presentMonitorSession(cmdLine)
		if presErr != nil {
			cancel()
			admitted.end()
			d.ReportRefusedLine(caller, cmdLine, plugindispatch.RefusalLine)
			return nil, nil, presErr
		}
		session = startHandlerMonitorSession(workerCtx, apiServer, s.backend.sessCtx.User, admitted, presentation)
	}

	w := &monitorSessionStreamWorker{
		sid:     sid,
		ctx:     workerCtx,
		cancel:  cancel,
		session: session,
		emit:    emit,
		end:     end,
		done:    make(chan struct{}),
	}
	go w.run()
	return w, nil, nil
}

func normalizeCommandStreamLine(kind, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", opererr.New(
			"stream command is missing",
			"opening a ping, traceroute, or monitor stream requires a target or monitor command",
			cliSubsystemFixCmd,
		)
	}
	switch kind {
	case protocol.StreamKindPing:
		if strings.HasPrefix(trimmed, "monitor ") {
			return trimmed, nil
		}
		if rest, ok := strings.CutPrefix(trimmed, "ping "); ok {
			return "monitor ping " + strings.TrimSpace(rest), nil
		}
		return "monitor ping " + trimmed, nil
	case protocol.StreamKindTraceroute:
		if strings.HasPrefix(trimmed, "monitor ") {
			return trimmed, nil
		}
		if rest, ok := strings.CutPrefix(trimmed, "traceroute "); ok {
			return "monitor traceroute " + strings.TrimSpace(rest), nil
		}
		return "monitor traceroute " + trimmed, nil
	case protocol.StreamKindMonitor:
		return trimmed, nil
	default:
		return "", opererr.New(
			fmt.Sprintf("unsupported command stream kind %q", kind),
			"command streams support only ping, traceroute, and monitor",
			cliSubsystemFixCmd,
		)
	}
}

type monitorEventPayload struct {
	Line string `json:"line"`
}

type monitorSessionStreamWorker struct {
	sid     uint64
	ctx     context.Context
	cancel  context.CancelFunc
	session *contract.MonitorSession
	emit    func(protocol.PushData)
	end     func(protocol.PushEnd)
	done    chan struct{}
}

func (w *monitorSessionStreamWorker) run() {
	defer close(w.done)

	reason := "completed"

	for {
		select {
		case <-w.ctx.Done():
			reason = cliSubsystemStreamClosedReason
			w.cancelAndDrain()
			w.end(protocol.PushEnd{StreamID: w.sid, Reason: reason})
			return
		case line, ok := <-w.session.EventChan:
			if !ok {
				if w.session.Cancel != nil {
					w.session.Cancel()
				}
				w.end(protocol.PushEnd{StreamID: w.sid, Reason: reason})
				return
			}
			encoded, err := json.Marshal(monitorEventPayload{Line: line})
			if err != nil {
				continue
			}
			w.emit(protocol.PushData{
				StreamID: w.sid,
				Payload:  json.RawMessage(encoded),
			})
		}
	}
}

func (w *monitorSessionStreamWorker) cancelAndDrain() {
	if w.session == nil {
		return
	}
	if w.session.Cancel != nil {
		w.session.Cancel()
	}
	if w.session.EventChan == nil {
		return
	}
	for {
		if _, ok := <-w.session.EventChan; !ok {
			return
		}
	}
}

func (w *monitorSessionStreamWorker) Close() error {
	w.cancel()
	<-w.done
	return nil
}

type confirmStreamPayload struct {
	Pending      bool   `json:"pending"`
	RemainingSec int    `json:"remaining-sec,omitempty"`
	DeadlineUnix int64  `json:"deadline-unix,omitempty"`
	User         string `json:"user,omitempty"`
	RevertFailed bool   `json:"revert-failed,omitempty"`
	// Line is the window's status line for the user of this session, or how
	// the window this stream saw open ended. Own says that user started it.
	Line string `json:"line,omitempty"`
	Own  bool   `json:"own,omitempty"`
	// Monitored says that the open window is a monitored commit, which its owner
	// does not have to confirm.
	Monitored bool `json:"monitored,omitempty"`
	// Apply is the watched commit number of an open monitored commit
	// (confirm.HeartbeatStatus.Apply), 0 when the window is not monitored.
	Apply uint64 `json:"apply,omitempty"`
	// KeepFailed says that the period of a monitored commit ended well and that the
	// store did not let Ze make the change permanent. Line then says what to type.
	KeepFailed bool `json:"keep-failed,omitempty"`
}

func (s *cliSubsystemStreams) openConfirmStream(
	ctx context.Context,
	sid uint64,
	emit func(protocol.PushData),
	end func(protocol.PushEnd),
) (protocol.StreamHandle, []byte, error) {
	s.backend.stateMu.Lock()
	namedConfig := s.backend.namedConfig
	s.backend.stateMu.Unlock()

	if authErr := s.backend.authorize.AuthorizeEntry(namedConfig); authErr != nil {
		return nil, nil, authErr
	}

	view := &confirmWindowView{
		viewer: s.backend.sessCtx.User,
		ended:  func() { s.backend.editor.lookShared(false) },
	}
	initialSnap, err := view.snapshotJSON()
	if err != nil {
		return nil, nil, err
	}

	interval := s.confirmPollInterval
	if interval <= 0 {
		interval = cliConfirmPollInterval
	}

	workerCtx, cancel := context.WithCancel(ctx)
	w := &confirmStreamWorker{
		sid:      sid,
		ctx:      workerCtx,
		cancel:   cancel,
		interval: interval,
		view:     view,
		lastJSON: string(initialSnap),
		emit:     emit,
		end:      end,
		done:     make(chan struct{}),
	}
	go w.run()
	return w, initialSnap, nil
}

// confirmWindowView is the daemon's confirmed-commit window as one user sees
// it. It remembers that it saw the window open, so it can say how the window
// ended. Not safe for concurrent use.
type confirmWindowView struct {
	viewer  string
	watch   cli.WindowWatch
	endLine string
	// ended runs when a window this view saw open is gone, before the view
	// reports it: the session's editor MUST hold the restored configuration
	// before the operator reads that it was restored.
	ended func()
}

func (v *confirmWindowView) snapshotJSON() ([]byte, error) {
	var payload confirmStreamPayload
	if window := daemonConfirmWindow.Load(); window != nil {
		news, hasNews := v.watch.Poll(window, v.viewer)
		status, open := window.Status()
		payload.RevertFailed = status.RevertFailed != nil
		if open {
			payload.RemainingSec = max(int(status.Left()/time.Second), 0)
			if !status.Deadline.IsZero() {
				payload.DeadlineUnix = status.Deadline.Unix()
			}
			payload.User = status.User
			payload.Own = status.User == v.viewer
			payload.Monitored = status.Monitored
			payload.Apply = status.Heartbeat.Apply
			payload.KeepFailed = status.KeepFailed != nil
		}
		if hasNews {
			// The window can close between the two reads. The next look
			// reports its end, so this one answers what the watch saw.
			payload.Pending = !news.Ended
			v.endLine = ""
			if news.Ended {
				v.endLine = news.Line
				v.ended()
			}
			payload.Line = news.Line
		} else {
			// The state stream keeps the latest snapshot alone, so the end
			// stays in every snapshot until another window opens.
			payload.Line = v.endLine
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode confirm status: %w", err)
	}
	return encoded, nil
}

type confirmStreamWorker struct {
	sid      uint64
	ctx      context.Context
	cancel   context.CancelFunc
	interval time.Duration
	view     *confirmWindowView
	lastJSON string
	emit     func(protocol.PushData)
	end      func(protocol.PushEnd)
	done     chan struct{}
}

func (w *confirmStreamWorker) run() {
	defer close(w.done)

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		select {
		case <-w.ctx.Done():
			w.end(protocol.PushEnd{StreamID: w.sid, Reason: cliSubsystemStreamClosedReason})
			return
		case <-ticker.C:
			raw, err := w.view.snapshotJSON()
			if err != nil {
				continue
			}
			current := string(raw)
			if current == w.lastJSON {
				continue
			}
			w.lastJSON = current
			w.emit(protocol.PushData{
				StreamID: w.sid,
				Payload:  json.RawMessage(raw),
			})
		}
	}
}

func (w *confirmStreamWorker) Close() error {
	w.cancel()
	<-w.done
	return nil
}

func (s *cliSubsystemStreams) openAIStream(
	ctx context.Context,
	sid uint64,
	req protocol.StreamOpenRequest,
	emit func(protocol.PushData),
	end func(protocol.PushEnd),
) (protocol.StreamHandle, []byte, error) {
	apiServer, d, err := s.dispatcher()
	if err != nil {
		return nil, nil, err
	}
	cmdLine := strings.TrimSpace(req.Command)
	if cmdLine == "" {
		cmdLine = "request ai chat"
	}
	key, prefix, ok := cli.ResolveViewKey(cmdLine)
	if !ok {
		return nil, nil, opererr.New(
			"AI stream requires a request ai command",
			"ze-cli AI streams open only for request ai prompt or request ai chat",
			"request ai chat",
		)
	}
	if !isAILiveViewKey(key) {
		return nil, nil, opererr.New(
			"AI stream requires a request ai command",
			"ze-cli AI streams open only for request ai prompt or request ai chat",
			"request ai chat",
		)
	}

	caller := sshStreamCaller(ctx, apiServer, s.backend.sessCtx.User, s.backend.sessCtx.RemoteAddr, s.backend.sessCtx.Authorizer)
	endAdmission, err := admitSSHAILiveView(
		d,
		caller,
		s.backend.sessCtx.User,
		s.backend.sessCtx.RemoteAddr,
		s.backend.sessCtx.Authorizer,
		prefix,
		cmdLine,
	)
	if err != nil {
		return nil, nil, err
	}

	runner := ai.RegisteredRunner()
	if runner == nil {
		endAdmission()
		return nil, nil, opererr.New(
			"AI assistant is unavailable",
			"this daemon build does not carry a registered AI runner",
			cliSubsystemFixCmd,
		)
	}
	if s.backend.executor == nil {
		endAdmission()
		return nil, nil, errInteractiveUnavailable
	}

	prompt := strings.TrimSpace(strings.TrimPrefix(cmdLine, prefix))
	aiSess := &aiSessionContext{
		Enabled:         true,
		Username:        s.backend.sessCtx.User,
		RemoteAddr:      s.backend.sessCtx.RemoteAddr,
		Authorizer:      sshSessionPolicy(s.backend.sessCtx.Authorizer),
		Recorder:        s.backend.recorder,
		RefusalReporter: serverRefusalReporter(apiServer, audit.SSH),
	}

	workerCtx, cancel := context.WithCancel(ctx)
	w := &aiStreamWorker{
		sid:          sid,
		ctx:          workerCtx,
		cancel:       cancel,
		runner:       runner,
		executor:     s.backend.executor,
		aiSess:       aiSess,
		mode:         prefix,
		prompt:       prompt,
		endAdmission: sync.OnceFunc(endAdmission),
		emit:         emit,
		end:          end,
		done:         make(chan struct{}),
	}
	go w.run()
	return w, nil, nil
}

type aiStreamEventPayload struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
	Tool string `json:"tool,omitempty"`
}

type aiStreamWorker struct {
	sid          uint64
	ctx          context.Context
	cancel       context.CancelFunc
	runner       ai.Runner
	executor     func(string) (*plugin.RenderedResponse, error)
	aiSess       *aiSessionContext
	mode         string
	prompt       string
	endAdmission func()
	emit         func(protocol.PushData)
	end          func(protocol.PushEnd)
	done         chan struct{}
}

func (w *aiStreamWorker) run() {
	defer close(w.done)
	defer w.endAdmission()

	bridge := &hubAIToolBridge{
		executor: w.executor,
		aiSess:   w.aiSess,
	}
	runErr := w.runner.Run(w.ctx, ai.Request{
		Prompt:      w.prompt,
		Provider:    w.aiSess.Provider,
		Model:       w.aiSess.Model,
		DialContext: w.aiSess.DialAI,
		Tools:       bridge,
	}, func(ev ai.Event) {
		text := ev.Text
		if text == "" {
			if ev.Err != nil {
				text = ev.Err.Error()
			}
		}
		encoded, err := json.Marshal(aiStreamEventPayload{
			Kind: aiStreamEventKindName(ev.Kind),
			Text: text,
			Tool: ev.ToolName,
		})
		if err != nil {
			return
		}
		w.emit(protocol.PushData{
			StreamID: w.sid,
			Payload:  json.RawMessage(encoded),
		})
	})
	recordAITurn(w.aiSess, w.mode, aiAuditOutcome(runErr), zeconfig.DisplayText(w.prompt))
	if runErr != nil && w.ctx.Err() == nil {
		payload := operErrPayloadFromExec(runErr)
		w.end(protocol.PushEnd{StreamID: w.sid, Reason: cliSubsystemErrorStatus, Error: &payload})
		return
	}
	if w.ctx.Err() != nil {
		w.end(protocol.PushEnd{StreamID: w.sid, Reason: cliSubsystemStreamClosedReason})
		return
	}
	w.end(protocol.PushEnd{StreamID: w.sid, Reason: "completed"})
}

func aiStreamEventKindName(kind ai.EventKind) string {
	switch kind {
	case ai.EventUnspecified:
		return "unspecified"
	case ai.EventTextDelta:
		return "text-delta"
	case ai.EventToolStart:
		return "tool-start"
	case ai.EventToolResult:
		return "tool-result"
	case ai.EventError:
		return "error"
	case ai.EventDone:
		return "done"
	default:
		// Open event set from a runner; map unknown values to unspecified.
		return "unspecified"
	}
}

func (w *aiStreamWorker) Close() error {
	w.cancel()
	<-w.done
	return nil
}
