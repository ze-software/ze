// Fixture: the registrations that make the handlers operator boundaries.
package fixture

import (
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-fixture:peer", Handler: handlePeer},
	)
	registry.Register(registry.Registration{
		Name:                    "fixture",
		InProcessConfigVerifier: verifyFixture,
	})
}
