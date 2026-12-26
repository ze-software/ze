// Fixture: the registrations the operator-error scan derives its boundaries from.
package fixture

import (
	"encoding/json"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

const wireTyped = "ze-fixture:typed"

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-fixture:plain", Handler: handlePlain},
		plugindispatch.RPCRegistration{WireMethod: wireTyped, Handler: handleTyped},
		plugindispatch.RPCRegistration{WireMethod: "ze-fixture:pass", Handler: handlePassThrough},
		plugindispatch.RPCRegistration{WireMethod: "ze-fixture:factory", Handler: forward("show fixture")},
		plugindispatch.RPCRegistration{WireMethod: "ze-fixture:opaque", Handler: handlers[0]},
	)
	registry.Register(registry.Registration{
		Name:                    "fixture",
		InProcessConfigVerifier: verifyFixture,
		RPCHandlers: map[string]func(json.RawMessage) (any, error){
			"ze-fixture:rpc": rpcFixture,
		},
	})
}
