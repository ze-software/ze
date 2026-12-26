// Fixture: development tooling registers nothing an operator reads.
package tool

import (
	"errors"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func init() {
	plugindispatch.RegisterRPCs(plugindispatch.RPCRegistration{WireMethod: "ze-tool:x", Handler: handleTool})
}

func handleTool() error { return errors.New("a tool handler") }
