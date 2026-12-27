// Design: docs/architecture/api/commands.md — BGP policy command registration

package policy

import (
	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const (
	cmdShowPolicyChain = "show policy chain"
	cmdShowPolicyTest  = "show policy test"
	pipeOpLimit        = "limit"
	limitKeyPeer       = "peer"

	// valueKindPeerSelection is the value kind of `| limit peer`, by the name
	// the BGP subsystem registers it under (internal/component/bgp/plugin):
	// every form of the peer selector grammar, which filterPeersByPolicySelector
	// reads.
	valueKindPeerSelection = "peer-selection"
)

func init() {
	command.RegisterInstanceCommand(cmdShowPolicyChain, cmdShowPolicyTest)
	command.RegisterShape([]string{cmdShowPolicyChain}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowPolicyChain}, command.ColumnOrder{
		limitKeyPeer, "name", "import", "export",
	})
	command.RegisterAddressFields([]string{cmdShowPolicyChain}, limitKeyPeer)

	command.RegisterShape([]string{cmdShowPolicyTest}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdShowPolicyTest}, limitKeyPeer)

	command.RegisterPipeFilters([]string{cmdShowPolicyChain, cmdShowPolicyTest},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow policy inspection by peer selector",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyPeer},
			KeyKinds:    map[string]string{limitKeyPeer: valueKindPeerSelection},
		},
	)
	// One word left after the command's own leaves is a peer selector:
	// `show policy chain import edge1` answers as
	// `show policy chain import | limit peer edge1`. The direction is a word of
	// the command's choice group, which the dispatcher claims before the
	// default selector runs.
	command.RegisterDefaultSelector([]string{cmdShowPolicyChain, cmdShowPolicyTest},
		command.SelectByKey(limitKeyPeer))
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-bgp:show-policy-chain",
			Handler:    handleShowPolicyChain,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-bgp:show-policy-test",
			Handler:    handleShowPolicyTest,
		},
	)
}
