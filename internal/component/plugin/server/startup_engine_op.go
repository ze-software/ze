// Design: docs/architecture/api/process-protocol.md -- engine operation admission before ready.

package server

import (
	"context"

	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// serveConfigureEngineOp consumes a nested Stage 2 request, or leaves the legal
// next-stage request to the shared startup driver. Every other request is
// answered by serveStartupEngineOp.
func (s *Server) serveConfigureEngineOp(ctx context.Context, proc *process.Process, conn *plugipc.PluginConn, req *rpc.Request) (consumed bool, err error) {
	if req.Method == methodDeclareCapabilities {
		return false, nil
	}
	return true, s.serveStartupEngineOp(ctx, proc, conn, req)
}

// serveStartupEngineOp answers one engine call a plugin made before the engine
// accepted its ready: nested in Stage 2, or read where the driver waits for
// declare-capabilities or ready. Runtime state and codecs retain their stage
// barrier; only explicitly declared ConfigureSafe handlers run here, with the
// configured process identity and startup deadline. Every other method gets
// an error answer and startup goes on. It returns an error only when the
// answer could not be sent.
func (s *Server) serveStartupEngineOp(ctx context.Context, proc *process.Process, conn *plugipc.PluginConn, req *rpc.Request) (err error) {
	defer engineOpPanics().request.Contain(
		func() taskguard.Context {
			return taskguard.Context{Unit: "startup request from plugin " + proc.Name(), MessageType: req.Method}
		},
		func(p *taskguard.Panic) {
			// A recovered handler panic still consumes its request: it must not be
			// mistaken for the next startup stage and replayed by ReadRequest.
			err = conn.SendError(ctx, req.ID, engineOpPanicMessage(req.Method, p))
		},
	)
	op := lookupEngineOp(req.Method)
	if op == nil {
		return refuseStartupEngineOp(ctx, conn, req)
	}
	if op.startup != EngineOperationConfigureSafe {
		return refuseStartupEngineOp(ctx, conn, req)
	}
	return s.serveEngineOpJSONContext(ctx, ctx, proc, conn, req, op)
}

// refuseStartupEngineOp answers a call the plugin may make only once its
// startup handshake has ended.
func refuseStartupEngineOp(ctx context.Context, conn *plugipc.PluginConn, req *rpc.Request) error {
	return conn.SendError(ctx, req.ID, "method "+req.Method+" is unavailable until the plugin's startup handshake ends; call it after ready, from OnStarted or a later callback")
}
