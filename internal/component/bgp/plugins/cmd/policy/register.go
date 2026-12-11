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

	// valueKindPeerSelection is the value kind of `| limit peer`, by the name
	// the BGP subsystem registers it under (internal/component/bgp/plugin):
	// every form of the peer selector grammar, which filterPeersByPolicySelector
	// reads.
	valueKindPeerSelection = "peer-selection"
)

func init() {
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
	// `show policy chain import | limit peer edge1`. The first unclaimed word is
	// the direction leaf's, as the dispatcher gives an open positional leaf its
	// word before the default selector runs.
	command.RegisterDefaultSelector([]string{cmdShowPolicyChain, cmdShowPolicyTest},
		command.SelectByKey(limitKeyPeer))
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
