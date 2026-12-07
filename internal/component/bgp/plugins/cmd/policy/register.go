// Design: docs/architecture/api/commands.md — BGP policy command registration

package policy

import (
	"github.com/ze-software/ze/internal/component/command"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

const (
	cmdShowPolicyChain = "show policy chain"
	cmdShowPolicyTest  = "show policy test"
	pipeOpLimit        = "limit"
	limitKeyPeer       = "peer"
)

func init() {
	command.RegisterPipeFilters([]string{cmdShowPolicyChain, cmdShowPolicyTest},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow policy inspection by peer selector",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyPeer},
		},
	)
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-bgp:show-policy-chain",
			Handler:    handleShowPolicyChain,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-bgp:show-policy-test",
			Handler:    handleShowPolicyTest,
		},
	)
}
