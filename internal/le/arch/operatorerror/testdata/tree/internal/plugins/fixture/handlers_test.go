package fixture

import (
	"errors"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func init() {
	plugindispatch.RegisterRPCs(plugindispatch.RPCRegistration{WireMethod: "ze-fixture:test", Handler: handleTest})
}

func handleTest() error { return errors.New("a test handler") }
