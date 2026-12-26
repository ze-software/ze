// Design: docs/architecture/diagnostics/production-diagnostics.md -- diag component RPC registration

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-diag:show-tcp-check", Handler: HandleTCPCheck},
		plugindispatch.RPCRegistration{WireMethod: "ze-diag:show-capture", Handler: handleShowCapture},
		plugindispatch.RPCRegistration{WireMethod: "ze-diag:show-capture-raw", Handler: handleCaptureRaw},
		plugindispatch.RPCRegistration{WireMethod: "ze-diag:show-capture-interface", Handler: handleCaptureInterface},
	)
	captureFirst := command.PipeFilter{
		Name:        pipeOpFirst,
		Description: "Limit the captured messages to the first N",
		Argument:    command.ArgCount,
	}
	command.RegisterPipeFilters([]string{cmdShowCapture},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Keep only the messages exchanged with one peer address",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyPeer},
			// The capture rings match an address, and show capture is
			// built without BGP too, so the kind is the generic one.
			KeyKinds: map[string]string{limitKeyPeer: command.ValueKindIPAddress},
		},
		captureFirst,
	)
	// A word left after the command's own leaves (protocol, tunnel-id) is a
	// peer: it answers as `show capture | limit peer <word>`.
	command.RegisterDefaultSelector([]string{cmdShowCapture}, command.SelectByKey(limitKeyPeer))
	command.RegisterPipeFilters([]string{"show capture raw", cmdCaptureInterface}, captureFirst)
	command.RegisterShape([]string{cmdShowCapture, "show capture raw", cmdCaptureInterface}, command.ShapeDoc)
	// One document: the outcome of one connection attempt.
	command.RegisterShape([]string{"show tcp-check"}, command.ShapeDoc)
}
