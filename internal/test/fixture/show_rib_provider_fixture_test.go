// Design: docs/architecture/plugin/plugin-system.md -- One table of Stage 1 checks: the protocol-providers entry
// Related: show_rib_provider_fixture.go -- the external provider these tests judge

package fixture

import (
	"strings"
	"testing"

	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// showRIBProviderVerdict answers the verdict JudgeDeclaration gives the
// fixture's declaration for check, failing the test when the judgement holds
// none, so a renamed check cannot read as an accepted one.
func showRIBProviderVerdict(t *testing.T, declaration *rpc.DeclareRegistrationInput, check string) error {
	t.Helper()
	for _, verdict := range pluginserver.JudgeDeclaration(showRIBProviderPlugin, declaration).Verdicts {
		if verdict.Check == check {
			return verdict.Err
		}
	}
	t.Fatalf("the judgement of plugin/show-rib-provider holds no %s verdict", check)
	return nil
}

// TestShowRIBProviderDeclarationJudged: the Stage 1 declaration the
// plugin/show-rib-provider fixture sends is the one the Stage 1 table accepts
// for an external plugin, judged by JudgeDeclaration as the daemon judges it.
//
// VALIDATES: the provider on show rib passes the protocol-providers entry once
// the engine registers its protocol, its hidden command is the path of a
// ze:command node of the module it brings (commands-are-nodes), and that node
// is served (command-nodes-served). With the protocol unregistered the same
// declaration is refused by protocol-providers for that reason, so the
// verdict this test reads is live.
// PREVENTS: test/plugin/show-rib-external-provider.ci failing at the
// fixture's own Stage 1 rather than at the behavior it asserts: a hidden
// command whose node is missing or not hidden, a provider the table refuses,
// or a fixture whose provider is accepted whatever protocol it names.
func TestShowRIBProviderDeclarationJudged(t *testing.T) {
	t.Cleanup(redistevents.PreserveForTest())
	declaration := showRIBProviderRegistration()
	declaration.ProtocolVersion = rpc.ProtocolVersion

	refusal := showRIBProviderVerdict(t, declaration, "protocol-providers")
	if refusal == nil {
		t.Fatalf("protocol-providers accepted the protocol %s while the engine registers none of that name", showRIBProviderProtocol)
	}
	if !strings.Contains(refusal.Error(), "names a protocol the engine did not register") {
		t.Fatalf("protocol-providers refused for another reason than the unregistered protocol: %v", refusal)
	}

	redistevents.RegisterProtocol(showRIBProviderProtocol)
	for _, check := range []string{"protocol-providers", "commands-are-nodes", "command-nodes-served"} {
		if err := showRIBProviderVerdict(t, declaration, check); err != nil {
			t.Fatalf("%s refused the fixture's declaration: %v", check, err)
		}
	}
	if count := strings.Count(declaration.Schemas[0].YANGText, "ze:hidden true;"); count != 1 {
		t.Fatalf("the fixture's module carries ze:hidden %d times, want once, on %s:\n%s",
			count, showRIBProviderHidden, declaration.Schemas[0].YANGText)
	}
}

// TestShowRIBProviderAnswerEchoesItsPipe: the fixture's answer carries, on
// its row, the declared operations its call received, in their order, and
// refuses a command it does not serve.
//
// VALIDATES: no operation renders "none"; one operation renders its name and
// arguments; two render in received order joined by " | "; another command
// and an argument are refused.
// PREVENTS: the .ci reading a provider-pipe value that the fixture computed
// wrongly, so a forwarding that kept the selecting stage, dropped a stage or
// reordered two could pass as correct.
func TestShowRIBProviderAnswerEchoesItsPipe(t *testing.T) {
	cases := []struct {
		name string
		pipe []sdk.PipeOperation
		want string
	}{
		{name: "no operation", want: showRIBProviderNoPipe},
		{name: "one operation", pipe: []sdk.PipeOperation{{Name: "limit", Args: []string{"family", "ipv4/unicast"}}},
			want: "limit family ipv4/unicast"},
		{name: "two in order", pipe: []sdk.PipeOperation{
			{Name: "limit", Args: []string{"family", "ipv4/unicast"}}, {Name: "received"},
		}, want: "limit family ipv4/unicast | received"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, data, err := showRIBProviderAnswer("1", showRIBProviderHidden, nil, "", tc.pipe)
			if err != nil {
				t.Fatalf("answer refused: %v", err)
			}
			if status != rpc.StatusDone {
				t.Fatalf("status %q, want %q", status, rpc.StatusDone)
			}
			document, isDocument := data.(showRIBProviderAnswerDocument)
			if !isDocument {
				t.Fatalf("answer %T, want showRIBProviderAnswerDocument", data)
			}
			if len(document.Routes) != 1 {
				t.Fatalf("answer holds %d routes, want 1", len(document.Routes))
			}
			if got := document.Routes[0].ProviderPipe; got != tc.want {
				t.Fatalf("provider-pipe %q, want %q", got, tc.want)
			}
		})
	}

	refusals := []struct {
		name    string
		command string
		args    []string
	}{
		{name: "another command", command: "show provider-fixture other"},
		{name: "an argument", command: showRIBProviderHidden, args: []string{"extra"}},
	}
	for _, tc := range refusals {
		status, _, err := showRIBProviderAnswer("2", tc.command, tc.args, "", nil)
		if err == nil {
			t.Fatalf("%s answered with no error; want a refusal", tc.name)
		}
		if status != rpc.StatusError {
			t.Fatalf("%s answered status %q; want %q", tc.name, status, rpc.StatusError)
		}
	}
}
