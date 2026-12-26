// Design: docs/architecture/api/process-protocol.md -- bounded startup stages
// Related: startup_driver.go -- each wire wait has one lifecycle owner
// Related: startup_budget.go -- accepted initialization and apply allowance

package server

import (
	"context"
	"errors"
	"time"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// A process sink supplies its existing stage policy. Minimal, unconfigured
// sinks use the normal stage allowance and explicitly refuse nested engine RPCs.
// serveInitializingRPC answers an engine call that arrives after ready, while
// the plugin's initializer runs.
type startupWireOwner interface {
	runStartupWire(context.Context, plugin.PluginStage, int, func(context.Context) error) error
	serveInitializingRPC(context.Context, *pluginipc.PluginConn, *rpc.Request) error
}

// startupCallServer is the policy of a sink that answers an engine call
// arriving before ready is accepted. It returns an error only when its answer
// could not be sent. A sink without one refuses every such call.
type startupCallServer interface {
	serveStartupRPC(context.Context, *pluginipc.PluginConn, *rpc.Request) error
}

// readStartupStage reads the plugin's Stage 1 request. Nothing precedes it:
// a plugin that is not registered has no admitted engine call, so the driver
// judges whatever arrives first.
func readStartupStage(ctx context.Context, sink startupSink, connection *pluginipc.PluginConn, stage plugin.PluginStage) (*rpc.Request, error) {
	var request *rpc.Request
	err := runStartupWire(ctx, sink, stage, 0, func(startup context.Context) error {
		var err error
		request, err = connection.ReadRequest(startup)
		return err
	})
	return request, err
}

// readStartupStageServing reads the plugin's next stage request at Stage 3 or
// Stage 5. A request naming no stage method is an engine call the plugin made
// before its ready was accepted, typically from a worker its configure started
// (a problem raised on the report bus, a dispatch, a resolve): the sink answers
// it, served or refused, and the read goes on, as Stage 2 does for a nested
// call. A stage method, expected or not, is returned for the driver to judge.
// The loop reads the plugin's own requests and is bounded by the one stage
// window: every iteration shares it, so a plugin's calls never renew its bound.
func readStartupStageServing(ctx context.Context, sink startupSink, connection *pluginipc.PluginConn, stage plugin.PluginStage) (*rpc.Request, error) {
	var request *rpc.Request
	err := runStartupWire(ctx, sink, stage, 0, func(startup context.Context) error {
		for {
			next, err := connection.ReadRequest(startup)
			if err != nil {
				return err
			}
			if isStartupStageMethod(next.Method) {
				request = next
				return nil
			}
			if err := serveStartupRequest(startup, sink, connection, next); err != nil {
				return err
			}
		}
	})
	return request, err
}

// isStartupStageMethod reports whether method is one of the three
// plugin-initiated stage methods of the handshake.
func isStartupStageMethod(method string) bool {
	switch method {
	case rpc.MethodDeclareRegistration, methodDeclareCapabilities, methodReady:
		return true
	}
	return false
}

// serveStartupRequest answers one engine call that arrived before ready was
// accepted, through the sink's own policy. A sink with none refuses it.
func serveStartupRequest(ctx context.Context, sink startupSink, connection *pluginipc.PluginConn, request *rpc.Request) error {
	if server, ok := sink.(startupCallServer); ok {
		return server.serveStartupRPC(ctx, connection, request)
	}
	return refuseStartupHostRPC(ctx, connection, request)
}

// refuseStartupHostRPC answers an engine call on a startup host that serves
// none: the plugin learns why, and its startup goes on.
func refuseStartupHostRPC(ctx context.Context, connection *pluginipc.PluginConn, request *rpc.Request) error {
	return connection.SendError(ctx, request.ID, "method "+request.Method+" is unavailable from this startup host")
}

func runStartupWire(ctx context.Context, sink startupSink, stage plugin.PluginStage, allowance int, operation func(context.Context) error) error {
	if owner, ok := sink.(startupWireOwner); ok {
		return owner.runStartupWire(ctx, stage, allowance, operation)
	}
	stageCtx, cancel := startupWireContext(ctx, stage1.StageTimeoutFromEnv(), false, stage, allowance)
	defer cancel()
	return operation(stageCtx)
}

func startupWireContext(parent context.Context, timeout time.Duration, explicit bool, stage plugin.PluginStage, allowance int) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		// A nonpositive configured stall deliberately disables the local bound;
		// the owner still retains cancellation of the entire startup lifetime.
		return context.WithCancel(parent)
	}
	if !explicit {
		if startupStageHasAllowance(stage) {
			timeout = max(timeout, declaredConfigureBudget(&plugin.PluginRegistration{ApplyBudget: allowance}))
		}
	}
	return context.WithTimeout(parent, timeout)
}

func startupStageHasAllowance(stage plugin.PluginStage) bool {
	if stage == plugin.StageConfig {
		return true
	}
	return stage == plugin.StageRunning
}

func (e *engineStartupSink) runStartupWire(ctx context.Context, stage plugin.PluginStage, allowance int, operation func(context.Context) error) error {
	coordinator := e.coord
	if coordinator == nil {
		// Ad-hoc and replacement startup retain the caller's lifetime or bounded
		// restart scope as their sole authority, including declared initialization.
		return operation(ctx)
	}
	timeout := e.proc.Config().StageTimeout
	explicit := timeout != 0
	if !explicit {
		timeout = stage1.StageTimeoutFromEnv()
	}
	// Initialization is this plugin's declared work, after the last tier
	// barrier. It takes its accepted allowance, not a new tier-stage number.
	if stage == plugin.StageRunning {
		stageCtx, cancel := startupWireContext(ctx, timeout, explicit, stage, allowance)
		defer cancel()
		return operation(stageCtx)
	}
	if !explicit {
		if stage == plugin.StageConfig {
			timeout = coordinator.ConfigureStall(timeout)
		}
	}
	stageCtx, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	// One watcher owns this finite stage wait. Existing coordinator progress
	// renews the inactivity window, so a busy tier never gets a flat deadline.
	go func() {
		defer close(done)
		if err := coordinator.WaitForStageInactivity(stageCtx, stage+1, timeout); err != nil {
			cancel(err)
		}
	}()
	err := operation(stageCtx)
	// Capture the watchdog's cause before canceling our completed operation.
	cause := context.Cause(stageCtx)
	cancel(nil)
	<-done
	if err != nil {
		return errors.Join(err, cause)
	}
	return cause
}

func (hs *hubStartupSink) runStartupWire(ctx context.Context, stage plugin.PluginStage, allowance int, operation func(context.Context) error) error {
	timeout := hs.h.proc.Config().StageTimeout
	explicit := timeout != 0
	if !explicit {
		timeout = stage1.StageTimeoutFromEnv()
	}
	stageCtx, cancel := startupWireContext(ctx, timeout, explicit, stage, allowance)
	defer cancel()
	return operation(stageCtx)
}

// Both production sinks answer an engine call made before ready by their own
// policy; only a test stand-in falls back to the startup host's refusal.
var (
	_ startupCallServer = (*engineStartupSink)(nil)
	_ startupCallServer = (*hubStartupSink)(nil)
)

// serveStartupRPC applies the admission of an engine call made before ready:
// configure-safe owner operations are served, every other call is refused.
func (e *engineStartupSink) serveStartupRPC(ctx context.Context, connection *pluginipc.PluginConn, request *rpc.Request) error {
	return e.s.serveStartupEngineOp(ctx, e.proc, connection, request)
}

func (e *engineStartupSink) serveInitializingRPC(ctx context.Context, connection *pluginipc.PluginConn, request *rpc.Request) (err error) {
	defer engineOpPanics().request.Contain(
		func() taskguard.Context {
			return taskguard.Context{Unit: "initialization request from plugin " + e.proc.Name(), MessageType: request.Method}
		},
		func(failure *taskguard.Panic) {
			err = connection.SendError(ctx, request.ID, engineOpPanicMessage(request.Method, failure))
		},
	)
	if operation := lookupEngineOp(request.Method); operation != nil {
		return e.s.serveEngineOpJSONContext(ctx, ctx, e.proc, connection, request, operation)
	}
	if codec, ok := e.s.getRPCHandlers()[request.Method]; ok {
		result, failure := codec(request.Params)
		return answerEngineOpJSON(ctx, e.proc, connection, request, result, failure)
	}
	return connection.SendError(ctx, request.ID, "unknown method: "+request.Method)
}

// serveStartupRPC refuses every engine call: a subsystem host serves none,
// before ready or after it.
func (hs *hubStartupSink) serveStartupRPC(ctx context.Context, connection *pluginipc.PluginConn, request *rpc.Request) error {
	return hs.serveInitializingRPC(ctx, connection, request)
}

func (hs *hubStartupSink) serveInitializingRPC(ctx context.Context, connection *pluginipc.PluginConn, request *rpc.Request) error {
	return connection.SendError(ctx, request.ID, "method "+request.Method+" is unavailable from this subsystem host")
}

// startupStateQueueMax bounds queued Stage 5 state RPCs behind one in-flight
// storage call so the startup reader never blocks waiting on storage.
const startupStateQueueMax = 16

type startupStateCall struct {
	ctx         context.Context
	request     *rpc.Request
	finishWrite func()
	releaseID   func()
}

// A socket plugin can leave its store worker running after OnStarted returns.
// The connection owns one worker for that connection's initialization, joined
// on connection teardown (serveRuntimeRequests) or handshake failure cleanup
// rather than Server.wg so unbarriered ad-hoc and restart handshakes never
// race Server.Wait. State calls use the server's lifetime and replyContext(),
// reporting delivery errors through noteReplyDeliveryFailure. State writes
// are admitted synchronously on the startup reader before enqueueing so
// stateWrites.freeze observes receive order.
type startupStateServer interface {
	admitStartupStateWrite(*pluginipc.PluginConn, string) (context.Context, func(), error)
	startStateWorker(*pluginipc.PluginConn, <-chan startupStateCall)
}

func isStartupStateMethod(method string) bool {
	switch method {
	case rpc.MethodStateGet, rpc.MethodStatePut, rpc.MethodStateList, rpc.MethodStateRemove, rpc.MethodStateIncrement:
		return true
	}
	return false
}

func (e *engineStartupSink) admitStartupStateWrite(connection *pluginipc.PluginConn, method string) (context.Context, func(), error) {
	return e.s.admitStateWrite(e.s.Context(), e.proc, connection, method)
}

func (e *engineStartupSink) startStateWorker(connection *pluginipc.PluginConn, calls <-chan startupStateCall) {
	connection.StartStartupWorker(func() {
		for call := range calls {
			e.serveStartupStateCall(connection, call)
		}
	})
}

func (e *engineStartupSink) serveStartupStateCall(connection *pluginipc.PluginConn, call startupStateCall) {
	defer call.releaseID()
	defer call.finishWrite()
	replyCtx := e.s.replyContext()
	defer engineOpPanics().request.Contain(
		func() taskguard.Context {
			return taskguard.Context{Unit: "initialization request from plugin " + e.proc.Name(), MessageType: call.request.Method}
		},
		func(failure *taskguard.Panic) {
			if sendErr := connection.SendError(replyCtx, call.request.ID, engineOpPanicMessage(call.request.Method, failure)); sendErr != nil {
				e.s.noteReplyDeliveryFailure(e.proc, call.request.Method, replyKindError, sendErr)
			}
		},
	)
	operation := lookupEngineOp(call.request.Method)
	if operation == nil {
		if sendErr := connection.SendError(replyCtx, call.request.ID, "unknown method: "+call.request.Method); sendErr != nil {
			e.s.noteReplyDeliveryFailure(e.proc, call.request.Method, replyKindError, sendErr)
		}
		return
	}
	if sendErr := e.s.serveEngineOpJSONContext(call.ctx, replyCtx, e.proc, connection, call.request, operation); sendErr != nil {
		e.s.noteReplyDeliveryFailure(e.proc, call.request.Method, replyKindResult, sendErr)
	}
}

func joinStartupInitialization(ctx context.Context, sink startupSink, connection *pluginipc.PluginConn, allowance int) error {
	err := runStartupWire(ctx, sink, plugin.StageRunning, allowance, func(startup context.Context) error {
		var calls chan startupStateCall
		defer func() {
			if calls != nil {
				close(calls)
			}
		}()
		return connection.SendRuntimeReadyServing(startup, func(request *rpc.Request) (<-chan error, error) {
			if isStartupStateMethod(request.Method) {
				if host, ok := sink.(startupStateServer); ok {
					releaseID, admitted := connection.TrackStartupRequest(request.ID)
					if !admitted {
						return nil, &rpc.RequestIDCollision{ID: request.ID}
					}
					reqCtx, finishWrite, admitErr := host.admitStartupStateWrite(connection, request.Method)
					if admitErr != nil {
						releaseID()
						return nil, connection.SendError(startup, request.ID, rpcErrMessage(admitErr))
					}
					if calls == nil {
						calls = make(chan startupStateCall, startupStateQueueMax)
						host.startStateWorker(connection, calls)
					}
					item := startupStateCall{
						ctx:         reqCtx,
						request:     request,
						finishWrite: finishWrite,
						releaseID:   releaseID,
					}
					select {
					case calls <- item:
						return nil, nil
					default:
						finishWrite()
						releaseID()
						return nil, connection.SendError(startup, request.ID, "startup state queue full")
					}
				}
			}
			if connection.HasStartupRequest(request.ID) {
				return nil, &rpc.RequestIDCollision{ID: request.ID}
			}
			if owner, ok := sink.(startupWireOwner); ok {
				return nil, owner.serveInitializingRPC(startup, connection, request)
			}
			return nil, refuseStartupHostRPC(startup, connection, request)
		})
	})
	if err != nil {
		// Handshake failed before reaching serveRuntimeRequests: join any
		// startup state worker while ctx remains live.
		_ = connection.WaitStartupWorkersContext(ctx) //nolint:errcheck // returning the handshake error
	}
	return err
}
