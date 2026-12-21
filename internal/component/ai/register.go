// Design: docs/architecture/ai-assistant.md -- always-on request ai RPC stubs
// Related: seam.go -- Runner registry and operator error constructors
// Related: yang/ze-ai-cmd.yang -- command-only request ai schema

package ai

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

func init() {
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-ai:request",
			Handler:    handleAIRequest,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-ai:chat",
			Handler:    handleAIRequest,
		},
	)
}

// handleAIRequest refuses non-interactive and non-forwarded invocations of
// request ai prompt and request ai chat through the shared command dispatcher.
// Interactive ze cli SSH sessions handle streaming turns through the
// registered CLI view factory.
func handleAIRequest(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	if RegisteredRunner() == nil {
		return plugin.OperatorErrorResponse(AbsentFeatureError()), nil
	}
	return plugin.OperatorErrorResponse(InteractiveRequiredError()), nil
}
