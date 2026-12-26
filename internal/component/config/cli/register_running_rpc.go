// Design: docs/architecture/api/commands.md -- show config running, the configuration the daemon applied
// Related: running_rpc.go -- the handler registered here.

package cli

import (
	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const cmdShowConfigRunning = "show config running"

// `show config running` is the one `show config` command the DAEMON answers.
// Every other one reads a file or the store in the caller's own process
// (register.go), so none of them can say what a running daemon applied: after a
// refused reload the file already holds the refused text.
func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-config:show-config-running", Handler: handleShowConfigRunning},
	)
	command.RegisterShape([]string{cmdShowConfigRunning}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdShowConfigRunning})
	command.RegisterPipeFilters([]string{cmdShowConfigRunning}, command.PipeFilter{
		Name:        pipeOpImplied,
		Description: impliedFilterDesc,
		Argument:    command.ArgNone,
	})
}
