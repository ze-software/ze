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
	stageCtx, cancel := startupWireContext(ctx, stageTimeoutFromEnv(), false, stage, allowance)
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
		timeout = stageTimeoutFromEnv()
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
		timeout = stageTimeoutFromEnv()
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

// A socket plugin can leave its store worker running after OnStarted returns.
// The engine owns one worker for that connection's initialization. A state
// reply can outlive the receipt, so it uses the server's lifetime. The startup
// reader MUST close the queue on every exit and wait for each reply before
// submitting another request. Stop cancels the server context. A subsequent
// Wait(ctx) drains this worker with the server's other handlers unless ctx
// expires first. A read already in storage can delay closing the store.
type startupStateServer interface {
	startStateWorker(*pluginipc.PluginConn, <-chan *rpc.Request, chan<- error)
}

func (e *engineStartupSink) startStateWorker(connection *pluginipc.PluginConn, calls <-chan *rpc.Request, replies chan<- error) {
	e.s.wg.Go(func() {
		for request := range calls {
			replies <- e.serveInitializingRPC(e.s.Context(), connection, request)
		}
	})
}

func joinStartupInitialization(ctx context.Context, sink startupSink, connection *pluginipc.PluginConn, allowance int) error {
	return runStartupWire(ctx, sink, plugin.StageRunning, allowance, func(startup context.Context) error {
		var calls chan *rpc.Request
		var replies chan error
		defer func() {
			if calls != nil {
				close(calls)
			}
		}()
		return connection.SendRuntimeReadyServing(startup, func(request *rpc.Request) (<-chan error, error) {
			if request.Method == rpc.MethodStateGet || request.Method == rpc.MethodStatePut {
				if host, ok := sink.(startupStateServer); ok {
					if calls == nil {
						calls = make(chan *rpc.Request, 1)
						replies = make(chan error, 1)
						host.startStateWorker(connection, calls, replies)
					}
					calls <- request
					return replies, nil
				}
			}
			if owner, ok := sink.(startupWireOwner); ok {
				return nil, owner.serveInitializingRPC(startup, connection, request)
			}
			return nil, refuseStartupHostRPC(startup, connection, request)
		})
	})
}
