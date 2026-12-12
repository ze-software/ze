// Design: docs/architecture/testing/interop.md -- the command module each compiled process helper brings

package bgp

import (
	"testing"

	_ "github.com/ze-software/ze/internal/component/config/yang/coreyang" // ze-extensions and ze-types, which the modules import and the ze binary links
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The two Stage 1 checks that judge a declared command against the ze:command
// nodes of the modules a plugin brings.
const (
	helperCheckCommandsAreNodes = "commands-are-nodes"
	helperCheckNodesServed      = "command-nodes-served"
)

// TestProcessHelperCommandsAreNodes proves the Stage 1 declaration each
// command-serving process helper that needs no feature tag sends is one the
// daemon accepts (TestBGPProcessHelperCommandsAreNodes judges the ze_bgp
// ones). Method:
// judge, as the conformance checker does, the registration the helper's run
// function passes to the SDK; then judge the same registration with no module.
//
// VALIDATES: each helper's -cmd module joins ze's schema, every command the
// helper declares is the path of one of its ze:command nodes
// (commands-are-nodes), and every node is reached by a declared command
// (command-nodes-served). Without the module the same commands are refused,
// so the judgement this test reads is live.
// PREVENTS: a helper refused at Stage 1 for a command with no node, which
// stops ze in the lab and turns the scenario red for a reason that is not the
// behavior it tests.
func TestProcessHelperCommandsAreNodes(t *testing.T) {
	helpers := []struct {
		name         string
		registration sdk.Registration
	}{
		{name: "announce-routes", registration: pathsLimitRegistration()},
		{name: "aigp-cost-control", registration: aigpSourceCostRegistration()},
	}
	for _, helper := range helpers {
		t.Run(helper.name, func(t *testing.T) {
			requireHelperCommandsAreNodes(t, helper.name, &helper.registration)
		})
	}
}

// requireHelperCommandsAreNodes fails t unless commands-are-nodes and
// command-nodes-served accept declared as the declaration of the plugin
// named name, and commands-are-nodes refuses it once its modules are removed.
func requireHelperCommandsAreNodes(t *testing.T, name string, declared *sdk.Registration) {
	t.Helper()
	registration := *declared
	if len(registration.Commands) == 0 {
		t.Fatalf("plugin %q declares no command, so this test judges nothing", name)
	}
	registration.ProtocolVersion = rpc.ProtocolVersion
	judged := 0
	for _, verdict := range pluginserver.JudgeDeclaration(name, &registration).Verdicts {
		if verdict.Check != helperCheckCommandsAreNodes && verdict.Check != helperCheckNodesServed {
			continue
		}
		judged++
		if verdict.Err != nil {
			t.Fatalf("%s refused plugin %q:\n%v", verdict.Check, name, verdict.Err)
		}
	}
	if judged != 2 {
		t.Fatalf("judged %d of the checks %s and %s, want both", judged, helperCheckCommandsAreNodes, helperCheckNodesServed)
	}

	registration.Schemas = nil
	for _, verdict := range pluginserver.JudgeDeclaration(name, &registration).Verdicts {
		if verdict.Check != helperCheckCommandsAreNodes {
			continue
		}
		if verdict.Err == nil {
			t.Fatalf("%s accepted plugin %q with no module, so this test reads no live judgement", helperCheckCommandsAreNodes, name)
		}
		return
	}
	t.Fatalf("the judgement holds no %s verdict", helperCheckCommandsAreNodes)
}
