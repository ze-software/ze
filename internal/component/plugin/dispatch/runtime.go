// Design: docs/architecture/api/commands.md -- runtime daemon seam consumed by command dispatch
// Design: docs/architecture/api/process-protocol.md -- plugin process management
// Related: command.go -- CommandContext and Dispatcher
// Related: ../server/server.go -- *server.Server implements Runtime

package dispatch

import (
	"context"
	"errors"

	"github.com/ze-software/ze/internal/component/aaa"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// internalRPCIdentity is the reserved username injected for trusted in-process
// RPC callers that carry no plugin identity.
const internalRPCIdentity = aaa.ReservedInternalRPCIdentity

// ErrServerStopped refuses new command-owned work once the owning daemon
// generation has entered Stop.
var ErrServerStopped = errors.New("the daemon is stopping, so nothing new can start: start it again once ze runs")

// Runtime is the narrow daemon runtime interface carried by CommandContext.Server
// and passed to ArgCompleter, StreamingHandler, and InteractiveHandler callbacks.
// Implemented by *server.Server.
type Runtime interface {
	Context() context.Context
	Dispatcher() *Dispatcher
	ProcessManager() *process.ProcessManager
	DeliveryGraph() *busgraph.DeliveryGraph
	Reactor() plugin.ReactorLifecycle
	ReactorFor(name string) any
	CommitManager() any
	ConfigPath() string
	CheckAdmission() error
	OnStop(fn func() error) (func(), error)
	EmitEngineEventContext(ctx context.Context, namespace, eventType string, payload any) (int, error)
	Sessions() *SessionManager
	SubsystemsStarting() bool
}

// SubsystemTarget is one forked subsystem process reachable from Dispatcher.
type SubsystemTarget interface {
	MatchCommand(input string) string
	Handle(ctx context.Context, command string, pipe []rpc.PipeOperation) (*plugin.Response, error)
}

// SubsystemRouter routes commands to forked subsystem processes.
// Implemented by *server.SubsystemManager.
type SubsystemRouter interface {
	MaxCommandTokens() int
	HasCommandPath(path string) bool
	FindSubsystemHandler(command string) SubsystemTarget
	Freeze()
}
