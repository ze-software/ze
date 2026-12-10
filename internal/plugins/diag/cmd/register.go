// Design: docs/architecture/diagnostics/production-diagnostics.md -- diag component RPC registration

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

func init() {
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-diag:show-tcp-check", Handler: HandleTCPCheck},
		pluginserver.RPCRegistration{WireMethod: "ze-diag:show-capture", Handler: handleShowCapture},
		pluginserver.RPCRegistration{WireMethod: "ze-diag:show-capture-raw", Handler: handleCaptureRaw},
		pluginserver.RPCRegistration{WireMethod: "ze-diag:show-capture-interface", Handler: handleCaptureInterface},
	)
	captureFirst := command.PipeFilter{
		Name:        pipeOpFirst,
		Description: "Limit the captured messages to the first N",
		Argument:    command.ArgCount,
	}
	command.RegisterPipeFilters([]string{"show capture"},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Keep only the messages exchanged with one peer address",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyPeer},
		},
		captureFirst,
	)
	command.RegisterPipeFilters([]string{"show capture raw", cmdCaptureInterface}, captureFirst)
	command.RegisterShape([]string{"show capture", "show capture raw", cmdCaptureInterface}, command.ShapeDoc)
	// One document: the outcome of one connection attempt.
	command.RegisterShape([]string{"show tcp-check"}, command.ShapeDoc)
}
