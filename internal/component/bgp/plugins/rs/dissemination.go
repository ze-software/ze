// Design: docs/architecture/rib-transition.md -- explicit role ownership.
// Related: server.go -- subscriptions; server_handlers.go -- destination OPEN.
package rs

import "github.com/ze-software/ze/pkg/plugin/rpc"

const disseminationRole = "bgp-selected-output"

func disseminationDecls() []rpc.DisseminationDecl {
	return []rpc.DisseminationDecl{{
		Namespace: "bgp", Role: disseminationRole,
		SourceReceive: []string{"update-received", eventState},
		// OPEN supplies the destination ASN and families used by replay and
		// forwarding.
		DestinationReceive: []string{eventState, "open-received"},
		DestinationSend:    []string{"update"},
	}}
}
