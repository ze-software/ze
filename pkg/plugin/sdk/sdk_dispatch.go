// Design: docs/architecture/api/process-protocol.md — event loop and callback dispatch
// Overview: sdk.go — plugin SDK core

package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"runtime/debug"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Engine->plugin callback method names.
const (
	callbackBye             = "ze-plugin-callback:bye"
	callbackConfigure       = "ze-plugin-callback:configure"
	callbackDeliverEvent    = "ze-plugin-callback:deliver-event"
	callbackDeliverBatch    = "ze-plugin-callback:deliver-batch"
	callbackExecuteCommand  = "ze-plugin-callback:execute-command"
	callbackEncodeNLRI      = "ze-plugin-callback:encode-nlri"
	callbackDecodeNLRI      = "ze-plugin-callback:decode-nlri"
	callbackConfigVerify    = "ze-plugin-callback:config-verify"
	callbackConfigApply     = "ze-plugin-callback:config-apply"
	callbackConfigRollback  = "ze-plugin-callback:config-rollback"
	callbackConfigCommitted = "ze-plugin-callback:config-committed"
	callbackConfigComplete  = "ze-plugin-callback:config-complete"
	callbackSourcePolicy    = "ze-plugin-callback:source-policy"
	callbackOpDecompose     = "ze-plugin-callback:config-operation-decompose"
	callbackOpVerify        = "ze-plugin-callback:config-operation-verify"
	callbackOpApply         = "ze-plugin-callback:config-operation-apply"
	callbackOpRollback      = "ze-plugin-callback:config-operation-rollback"
	callbackOpCommit        = "ze-plugin-callback:config-operation-commit"
	callbackValidateOpen    = "ze-plugin-callback:validate-open"
	callbackFilterUpdate    = "ze-plugin-callback:filter-update"
	callbackDoctorCheck     = "ze-plugin-callback:doctor-check"
	callbackDriftCheck      = "ze-plugin-callback:drift-check"
	callbackEnrichShow      = "ze-plugin-callback:enrich-show"
	// callbackPostStartup is sent by the engine after all startup phases
	// complete and both the plugin registry and dispatcher command registry
	// have been frozen. It is the only guaranteed-safe point for a plugin to
	// issue DispatchCommand calls targeting another plugin across the
	// multi-phase load order (config-path auto-load, explicit, family,
	// event-type, send-type). Handled via OnAllPluginsReady.
	callbackPostStartup = "ze-plugin-callback:post-startup"
)

// errCallerGone answers a callback that did not run, because its caller stopped
// waiting before its turn came.
var errCallerGone = errors.New("the caller stopped waiting before this callback started")

// serveOne reads one request from the MuxConn, dispatches it, and sends the response.
func (p *Plugin) serveOne(ctx context.Context, expectedMethod string, handler func(json.RawMessage) error) error {
	req, err := p.readCallback(ctx)
	if err != nil {
		return fmt.Errorf("read request: %w", err)
	}

	if req.Method != expectedMethod {
		return fmt.Errorf("expected method %q, got %q", expectedMethod, req.Method)
	}

	if err := handler(req.Params); err != nil {
		return p.sendCallbackError(ctx, req.ID, err.Error())
	}

	return p.sendCallbackOK(ctx, req.ID)
}

// readCallback reads the next inbound request from the engine via MuxConn.
func (p *Plugin) readCallback(ctx context.Context) (*rpc.Request, error) {
	select {
	case req, ok := <-p.engineMux.Requests():
		if !ok {
			return nil, p.connectionEnd()
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.engineMux.Done():
		return nil, p.connectionEnd()
	}
}

// connectionEnd says why the connection to the engine ended: the write timeout
// that made this side close it, or rpc.ErrMuxConnClosed. eventLoop reads only the
// second as a clean stop by the engine.
func (p *Plugin) connectionEnd() error {
	if cause := p.engineMux.CloseCause(); cause != nil {
		return cause
	}
	return rpc.ErrMuxConnClosed
}

// sendCallbackOK sends a successful response to an engine-initiated request.
func (p *Plugin) sendCallbackOK(ctx context.Context, id uint64) error {
	return p.engineMux.SendOK(ctx, id)
}

// sendCallbackError sends an error response to an engine-initiated request.
func (p *Plugin) sendCallbackError(ctx context.Context, id uint64, message string) error {
	return p.engineMux.SendError(ctx, id, message)
}

// sendCallbackResult sends a result response to an engine-initiated request.
func (p *Plugin) sendCallbackResult(ctx context.Context, id uint64, data any) error {
	return p.engineMux.SendResult(ctx, id, data)
}

// isConnectionClosed reports whether err indicates a closed connection.
// During shutdown the engine closes the socket, producing EOF or
// "use of closed network connection" -- both are clean exit signals.
func isConnectionClosed(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed) {
		return true
	}
	// Fallback: net.Pipe and Unix sockets may surface these as opaque strings
	// when error chains don't wrap the sentinel values.
	msg := err.Error()
	return strings.Contains(msg, "use of closed network connection") ||
		strings.Contains(msg, "read/write on closed pipe")
}

// unknownMethodText is the answer to a callback the plugin registered no
// handler for. It travels under rpc.CodeNoHandler.
func unknownMethodText(method string) string { return "unknown method: " + method }

// getCallback returns the registered handler for a callback method name.
func (p *Plugin) getCallback(method string) callbackHandler {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.callbacks[method]
}

// recordRecoveredCrashAttr writes a recovered-panic crash record and returns
// the log attribute naming either the written report or the write error.
func recordRecoveredCrashAttr(origin string, value any, stack []byte) slog.Attr {
	reportName, err := crashlog.RecordRecoveredPanic(origin, value, stack)
	if err != nil {
		return slog.String("crash-record-error", err.Error())
	}
	return slog.String("crash-report", reportName)
}

// bridgeCallbackPanicError logs the recovered bridge callback panic with its
// stack, writes a recovered-panic crash record, and returns an error wrapping
// rpc.ErrBridgeFailed while preserving the panic value.
func (p *Plugin) bridgeCallbackPanicError(method string, r any) error {
	stack := debug.Stack()
	origin := "plugin-sdk bridge-callback"
	if p.name != "" {
		origin += ", plugin " + p.name
	}
	if method != "" {
		origin += ", method " + method
	}
	crashAttr := recordRecoveredCrashAttr(origin, r, stack)
	slogutil.Logger("plugin.sdk").Error("bridge callback panicked",
		"plugin", p.name,
		"method", method,
		"panic", r,
		"stack", string(stack),
		"code", report.CodeInternalDefect,
		crashAttr,
	)
	return fmt.Errorf("%w: bridge callback panic: %v", rpc.ErrBridgeFailed, r)
}

func (p *Plugin) failBridgeCallbacks(err error) {
	if p.bridge == nil {
		return
	}
	p.bridge.FailCallbacks(err)
	callbackCh := p.bridge.CallbackCh()
	executeCommandCh := p.bridge.ExecuteCommandRequests()
	for callbackCh != nil || executeCommandCh != nil {
		select {
		case cb, ok := <-callbackCh:
			if !ok {
				callbackCh = nil
				continue
			}
			cb.Result <- rpc.BridgeCallbackResult{Err: err}
		case req, ok := <-executeCommandCh:
			if !ok {
				executeCommandCh = nil
				continue
			}
			req.Result <- rpc.ExecuteCommandResult{Err: err}
		default:
			return
		}
	}
}

func (p *Plugin) handleBridgeCallback(cb rpc.BridgeCallback) (stop bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = p.bridgeCallbackPanicError(cb.Method, r)
			cb.Result <- rpc.BridgeCallbackResult{Err: err}
			p.failBridgeCallbacks(err)
			stop = true
		}
	}()

	if p.onlyForCaller[cb.Method] {
		select {
		case <-cb.CallerGone:
			cb.Result <- rpc.BridgeCallbackResult{Err: errCallerGone}
			return false, nil
		default: // The caller still waits.
		}
	}

	handler := p.getCallback(cb.Method)
	if handler == nil {
		cb.Result <- rpc.BridgeCallbackResult{Err: rpc.NewCodedError(rpc.CodeNoHandler, unknownMethodText(cb.Method))}
		return false, nil
	}
	// The last metric updates go before the removal is acknowledged.
	if cb.Method == callbackBye {
		p.flushMetricsAtBye(context.Background())
	}
	result, callErr := handler(cb.Params)
	cb.Result <- rpc.BridgeCallbackResult{Data: result, Err: callErr}
	return cb.Method == callbackBye && callErr == nil, nil
}

func (p *Plugin) handleBridgeExecuteCommand(req rpc.ExecuteCommandRequest) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = p.bridgeCallbackPanicError(callbackExecuteCommand, r)
			req.Result <- rpc.ExecuteCommandResult{Err: err}
			p.failBridgeCallbacks(err)
		}
	}()
	output, callErr := p.bridge.RunExecuteCommand(req)
	req.Result <- rpc.ExecuteCommandResult{Output: output, Err: callErr}
	return nil
}

// bridgeEventLoop handles runtime callbacks for internal plugins after pipe shutdown.
// Reads from bridge callback channels instead of engineMux.Requests().
// Ordinary callbacks are serial, as on the pipe loop; registered independent
// workers can wait while those callbacks continue. A queued callback runs even
// when its caller stopped waiting, unless onlyForCaller holds its method. A
// worker gets CallerGone with the request and decides for its own callback.
func (p *Plugin) bridgeEventLoop(ctx context.Context) error {
	workers := p.startAsyncCallbacks(ctx, func(err error) {
		p.failBridgeCallbacks(fmt.Errorf("%w: %w", rpc.ErrBridgeFailed, err))
	})
	defer workers.stop()
	defer p.stopInteractiveSessions()

	for {
		select {
		case cb, ok := <-p.bridge.CallbackCh():
			if !ok {
				return workers.failure()
			}
			// Bridge result channels have capacity one, so worker admission
			// and its eventual answer never block this event loop.
			if worker, registered := workers[cb.Method]; registered {
				result := cb.Result
				if err := worker.admit(cb.Params, cb.CallerGone, func(_ time.Time, receipt json.RawMessage, err error) {
					result <- rpc.BridgeCallbackResult{Data: receipt, Err: err}
				}); err != nil {
					result <- rpc.BridgeCallbackResult{Err: err}
				}
				continue
			}
			if isInteractiveCallback(cb.Method) {
				result := cb.Result
				p.dispatchInteractiveCallback(ctx, cb.Method, cb.Params, func(receipt json.RawMessage, err error) {
					result <- rpc.BridgeCallbackResult{Data: receipt, Err: err}
				})
				continue
			}
			stop, err := p.handleBridgeCallback(cb)
			if err != nil {
				return err
			}
			if stop {
				return nil
			}

		case req, ok := <-p.bridge.ExecuteCommandRequests():
			if !ok {
				return workers.failure()
			}
			if err := p.handleBridgeExecuteCommand(req); err != nil {
				return err
			}

		case <-ctx.Done():
			return nil
		}
	}
}

// callbackWriteFailure keeps a failed reply visible on a live connection.
// If Run's owner canceled the write, stop as on a canceled read, preserving
// any failure a callback worker has already reported.
func (workers asyncCallbackWorkers) callbackWriteFailure(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		if errors.Is(err, context.Canceled) {
			return workers.failure()
		}
	}
	return err
}

// eventLoop handles runtime RPCs from the engine (external/pipe plugins).
// Reads from engineMux.Requests() for inbound requests.
func (p *Plugin) eventLoop(ctx context.Context) error {
	workers := p.startAsyncCallbacks(ctx, func(error) {
		p.engineMux.Close() //nolint:errcheck // the failure is returned by the loop, not by Close
	})
	defer workers.stop()
	defer p.stopInteractiveSessions()

	for {
		req, err := p.readCallback(ctx)
		if err != nil {
			if failure := workers.failure(); failure != nil {
				return failure
			}
			// Context canceled or connection closed = clean shutdown.
			// The engine closes the socket to signal internal plugins to exit;
			// this races with context cancellation, so check both. A connection
			// this side closed after a write timeout carries that cause
			// (connectionEnd), and it is no clean shutdown.
			if ctx.Err() == nil && !isConnectionClosed(err) && !errors.Is(err, rpc.ErrMuxConnClosed) {
				return fmt.Errorf("event loop read: %w", err)
			}
			return nil //nolint:nilerr // EOF/context-cancel during shutdown is not an error
		}

		// Each registered worker answers the captured request ID after its
		// handler completes, while this loop applies later events.
		if worker, registered := workers[req.Method]; registered {
			id := req.ID
			if err := worker.admit(req.Params, nil, func(deadline time.Time, receipt json.RawMessage, err error) {
				p.answerAsyncCallback(ctx, id, deadline, receipt, err)
			}); err != nil {
				if sendErr := p.sendCallbackError(ctx, id, err.Error()); sendErr != nil {
					return workers.callbackWriteFailure(ctx, sendErr)
				}
			}
			continue
		}
		if isInteractiveCallback(req.Method) {
			id := req.ID
			p.dispatchInteractiveCallback(ctx, req.Method, req.Params, func(receipt json.RawMessage, err error) {
				p.answerInteractiveCallback(ctx, id, receipt, err)
			})
			continue
		}

		handler := p.getCallback(req.Method)
		if handler == nil {
			if sendErr := p.engineMux.SendCodedError(ctx, req.ID, rpc.CodeNoHandler, unknownMethodText(req.Method)); sendErr != nil {
				return workers.callbackWriteFailure(ctx, sendErr)
			}
			continue
		}

		// Execute-command: the one callback whose answer can be a walk. A walk
		// is written as the answer sequence and nothing may follow it on the
		// wire, so this callback is answered where the connection is rather
		// than through the single result line below. The map entry serves the
		// transport that carries no line for a record (OnExecuteCommand,
		// sdk_callbacks.go), and both reach one implementation.
		if req.Method == callbackExecuteCommand {
			if sendErr := p.answerExecuteCommand(ctx, req); sendErr != nil {
				return workers.callbackWriteFailure(ctx, sendErr)
			}
			continue
		}

		// The last metric updates go before the removal is acknowledged.
		if req.Method == callbackBye {
			p.flushMetricsAtBye(ctx)
		}
		result, err := handler(req.Params)
		if err != nil {
			if sendErr := p.sendCallbackError(ctx, req.ID, err.Error()); sendErr != nil {
				return workers.callbackWriteFailure(ctx, sendErr)
			}
			continue
		}
		if result != nil {
			if sendErr := p.sendCallbackResult(ctx, req.ID, result); sendErr != nil {
				return workers.callbackWriteFailure(ctx, sendErr)
			}
		} else {
			if sendErr := p.sendCallbackOK(ctx, req.ID); sendErr != nil {
				return workers.callbackWriteFailure(ctx, sendErr)
			}
		}
		// Removal is acknowledged only after cleanup succeeds. A failed callback
		// leaves this loop live for configuration compensation or another Bye.
		if req.Method == callbackBye {
			return nil
		}
	}
}

// workerAnswerContext returns the context a registered worker writes its
// answer with. It does not end with the loop's ctx, because an
// answer at stop is written after the loop has ended, and it ends at the later
// of deadline and rpc.CallbackAnswerWriteMax from now, so a send is never unbounded.
func workerAnswerContext(ctx context.Context, deadline time.Time) (context.Context, context.CancelFunc) {
	bound := time.Now().Add(rpc.CallbackAnswerWriteMax)
	if deadline.After(bound) {
		bound = deadline
	}
	return context.WithDeadline(context.WithoutCancel(ctx), bound)
}

// answerExecuteCommand answers one execute-command request from the socket
// event loop: the answer sequence, or one error line when the handler failed.
//
// The answer writer is offered for every request. One answer has one encoding,
// so the engine reads a head, its records and a terminator, and a plugin that
// wrote a single-line result here would hand it a head line's tail for the
// whole result (R-1 of spec-record-answers-1-sdk-path,
// PluginConn.SendExecuteCommandAnswer, internal/component/plugin/ipc/rpc.go).
//
// An error AFTER the answer opened still travels as an error line: a mid-walk
// refusal, a row that disagrees with the declared columns among them, ends the
// answer at the consumer with the producer named, where a silent stop would
// read as a lost connection.
func (p *Plugin) answerExecuteCommand(ctx context.Context, req *rpc.Request) error {
	p.mu.Lock()
	fn := p.onExecuteCommand
	p.mu.Unlock()

	answer := p.engineMux.AnswerWriter(ctx)

	result, err := executeCommandAnswer(fn, req.Params, answer, req.ID)
	if errors.Is(err, errNoCommandHandler) {
		return p.engineMux.SendCodedError(ctx, req.ID, rpc.CodeNoHandler, err.Error())
	}
	if err != nil {
		return p.sendCallbackError(ctx, req.ID, err.Error())
	}
	if result == nil {
		// The answer sequence is on the wire and it ended at its terminator.
		return nil
	}
	return p.sendCallbackResult(ctx, req.ID, result)
}

// Startup-stage handlers (not in the callback map -- these run during
// the sequential startup protocol, before the event loop starts).

func (p *Plugin) handleConfigure(params json.RawMessage) error {
	var input rpc.ConfigureInput
	if params != nil {
		if err := json.Unmarshal(params, &input); err != nil {
			return fmt.Errorf("unmarshal configure: %w", err)
		}
	}

	// Record the claim set, bus catalog, and participant filter BEFORE running
	// the plugin's configure handler, so a handler that stands its own default
	// behavior down or inspects bus messages and targets can read them here --
	// at Stage 2, which completes before Stage 5 ready and therefore before any
	// runtime event arrives.
	filterCopy := cloneBusParticipantFilter(input.ParticipantFilter)
	p.mu.Lock()
	if len(input.Claims) > 0 {
		p.claims = make(map[string]bool, len(input.Claims))
		for _, token := range input.Claims {
			p.claims[token] = true
		}
	} else {
		p.claims = nil
	}
	p.busCatalog = cloneBusCatalog(input.BusCatalog)
	p.participantFilter = filterCopy
	fn := p.onConfigure
	filterFn := p.onParticipantFilter
	p.mu.Unlock()

	// An error out of here is this plugin REFUSING the configuration it was
	// sent, and serveOne turns it into the Stage 2 error RESPONSE the engine
	// recognizes as a refusal. A plugin whose registration asked for it stops
	// ze on one; a failure to DELIVER the configuration never does, because it
	// produces no response at all (isConfigRefusal,
	// internal/component/plugin/server/startup.go).
	if fn != nil {
		if err := fn(input.Sections); err != nil {
			return err
		}
	}
	if filterCopy != nil && filterFn != nil {
		filterFn(cloneBusParticipantFilter(filterCopy))
	}

	return nil
}

func (p *Plugin) handleParticipantFilter(params json.RawMessage) error {
	var input rpc.ParticipantFilterInput
	if params != nil {
		if err := json.Unmarshal(params, &input); err != nil {
			return fmt.Errorf("unmarshal participant-filter: %w", err)
		}
	}
	stored := cloneBusParticipantFilter(input.Filter)
	p.mu.Lock()
	p.participantFilter = stored
	fn := p.onParticipantFilter
	p.mu.Unlock()
	if fn != nil {
		fn(cloneBusParticipantFilter(stored))
	}
	return nil
}

func (p *Plugin) handleShareRegistry(params json.RawMessage) error {
	var input struct {
		Commands []RegistryCommand `json:"commands"`
	}
	if params != nil {
		if err := json.Unmarshal(params, &input); err != nil {
			return fmt.Errorf("unmarshal share-registry: %w", err)
		}
	}

	p.mu.Lock()
	fn := p.onShareRegistry
	p.mu.Unlock()

	if fn != nil {
		fn(input.Commands)
	}

	return nil
}
