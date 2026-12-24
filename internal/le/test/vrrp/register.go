// Design: docs/architecture/testing/ci-format.md -- the harness command `le test vrrp`
//
// One package owns one harness command. Composition imports it from
// internal/le/register.go, and the handler stays in the harness packages.

package testvrrp

import (
	"github.com/ze-software/ze/internal/component/command"
	leroot "github.com/ze-software/ze/internal/le/le/root"
	"github.com/ze-software/ze/internal/le/test/harnesstool"
	"github.com/ze-software/ze/internal/test/cirunner"
)

// suiteName is the suite's name, which is also its directory under test/.
const suiteName = "vrrp"

// name is the le command this package registers.
const name = "test " + suiteName

// suite is the functional suite the command runs.
var suite = cirunner.CIRunnerConfig{
	Name:            suiteName,
	TestSubdir:      "vrrp",
	Description:     "VRRP",
	Detail:          "Run VRRP functional tests (.ci files in test/vrrp/).\nCovers the vrrp YANG augment under interface units, the plugin's cross-leaf verifier (vrid, priority, per-version interval encodings, accept-mode, IPv6 first-address link-local, duplicate vrid/address, VPP backend rejection), and the show/doctor surfaces.",
	DefaultParallel: 0,
}

func init() {
	leroot.Register(name, leroot.GroupSuite, harnesstool.SuiteAnswer(suite), harnesstool.SuiteMeta(suite))
	leroot.RegisterShape(name, command.ShapeDoc)

	// Every word after the name is the harness's own command line, so a
	// trailing help word reaches it and it prints its own help.
	leroot.RegisterForwarding(name, harnesstool.Runner)
}
