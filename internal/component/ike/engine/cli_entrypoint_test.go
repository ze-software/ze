// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- the engine runs inside the daemon only
package engine

import (
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: the IKE engine declares that it runs inside the daemon only, which
// is the field config validation (`process separate`), the process start,
// `ze doctor` and the smoke suite read. It registers no CLI handler, so cli.Run
// refuses `ze plugin ike` with the reason and the fix.
// PREVENTS: the engine starting in a process of its own, where it installs live
// tunnels that `show vpn ipsec`, `clear vpn ipsec`, the health check and
// redistribution do not see.
func TestIKERunsInProcessOnly(t *testing.T) {
	reg := registry.Lookup("ike")
	if reg == nil {
		t.Fatal("IKE plugin is not registered")
	}
	if !reg.RunsInProcessOnly {
		t.Fatal("the IKE plugin must declare RunsInProcessOnly")
	}
	if reg.CLIHandler != nil {
		t.Fatal("the IKE plugin must leave the refusal of `ze plugin ike` to cli.Run")
	}
}
