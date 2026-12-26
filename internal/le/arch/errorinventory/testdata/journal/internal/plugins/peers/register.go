// Fixture: the registrations that make the answering handlers boundaries.
package peers

import (
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-peers:before", Handler: answerBefore},
		plugindispatch.RPCRegistration{WireMethod: "ze-peers:after", Handler: answerAfter},
	)
}
