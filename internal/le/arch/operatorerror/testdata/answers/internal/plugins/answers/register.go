// Fixture: the registrations that make the answering handlers boundaries.
package answers

import (
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-answers:typed", Handler: answerTyped},
		plugindispatch.RPCRegistration{WireMethod: "ze-answers:plain", Handler: answerPlain},
		plugindispatch.RPCRegistration{WireMethod: "ze-answers:pass", Handler: answerPassThrough},
		plugindispatch.RPCRegistration{WireMethod: "ze-answers:nested", Handler: answerNested},
	)
}
