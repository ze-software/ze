// Design: docs/architecture/api/commands.md -- a command's two help texts
// Related: stage1_help.go -- refuseUnsummarizedCommandNodes, the node half of the help-texts check

package server

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// helpSubject is the external plugin every case below is judged under.
const helpSubject = "acme"

// helpStatus is the one command the module helpModule writes.
const helpStatus = "show acme-help status"

// helpBranch is the container helpModule writes on the way to helpStatus.
const helpBranch = "show acme-help"

// helpModule answers a -cmd module of an external plugin as a Stage 1 schema
// declaration: the command helpStatus under the container helpBranch, with
// branch and status as the statements each of those two nodes carries beside
// config false and ze:command. The verb container show carries no help text:
// it is shared, and ze-cli-show-cmd, compiled into ze, gives it its summary.
func helpModule(branch, status string) rpc.SchemaDecl {
	text := `module acme-help-cmd {
    namespace "urn:acme:help:cmd";
    prefix helpcmd;
    import ze-extensions { prefix ze; }
    container show {
        config false;
        container acme-help {
            config false;
            ` + branch + `
            container status {
                config false;
                ze:command "helpcmd:show-status";
                ` + status + `
            }
        }
    }
}`
	return rpc.SchemaDecl{Module: "acme-help-cmd", Namespace: "urn:acme:help:cmd", YANGText: text}
}

// helpVerdict answers the error of the help-texts row of the judgement of a
// declaration that brings module and declares helpStatus.
func helpVerdict(t *testing.T, module rpc.SchemaDecl) error {
	t.Helper()
	declaration := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Schemas:         []rpc.SchemaDecl{module},
		Commands:        []rpc.CommandDecl{{Name: helpStatus}},
	}
	return verdictNamed(t, JudgeDeclaration(helpSubject, declaration), "help-texts").Err
}

// requireHelpRefusal asserts err is the operator refusal of the node path of
// module acme-help-cmd whose problem ends with what.
func requireHelpRefusal(t *testing.T, err error, path, what string) *opererr.Error {
	t.Helper()
	require.Error(t, err, "the help-texts row accepted the module")
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "the refusal is an operator error: %v", err)
	assert.Equal(t, `plugin "acme" brings node "`+path+`" in module "acme-help-cmd" `+what, refusal.Problem())
	assert.NotEmpty(t, refusal.Why())
	return refusal
}

const (
	branchSummary = `ze:help "Inspect the acme help probe.";`
	statusSummary = `ze:help "Show whether the acme help probe runs.";`
)

// TestStage1RefusesACommandNodeWithNoSummary drives the help-texts row of the
// Stage 1 table over an external plugin's -cmd module.
//
// VALIDATES: AC-98. A ze:command node of the module, or a container on the
// way to one that only the plugin's modules declare, with no ze:help or a
// blank one, refuses the plugin; the problem names the plugin, the module and
// the node path, and the fix adds ze:help of one sentence to that node in
// that module. The bounds of the Stage 1 texts apply to the node texts: the
// summary is one line of at most 256 bytes with no control character, and the
// description is at most 4096 bytes, newlines kept. A module whose nodes all
// carry a summary passes, and so does a shared verb with none of its own.
// PREVENTS: an external plugin's command loading with a blank cell in every
// list that names it, where only a log warning (validateNode) said so.
func TestStage1RefusesACommandNodeWithNoSummary(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())

	require.NoError(t, helpVerdict(t, helpModule(branchSummary, statusSummary)),
		"every node the module declares carries a summary, and the shared verb show takes the one ze holds")
	require.NoError(t, helpVerdict(t, helpModule(branchSummary,
		statusSummary+"\n                description \"First line.\nSecond line.\";")),
		"a description keeps its newlines")

	missing := requireHelpRefusal(t, helpVerdict(t, helpModule(branchSummary, "")), helpStatus,
		"with no ze:help summary")
	assert.Equal(t, `add a ze:help statement of one sentence that says what it does to node "`+helpStatus+
		`" in module "acme-help-cmd", in the schemas that plugin "acme" declares, then restart ze`, missing.Fix())

	_ = requireHelpRefusal(t, helpVerdict(t, helpModule(branchSummary, `ze:help "   ";`)), helpStatus,
		"with a blank ze:help summary")
	_ = requireHelpRefusal(t, helpVerdict(t, helpModule("", statusSummary)), helpBranch,
		"with no ze:help summary")

	tab := requireHelpRefusal(t, helpVerdict(t, helpModule(branchSummary, `ze:help "a tab\tbreaks completion";`)),
		helpStatus, "whose ze:help summary is invalid: control character 0x09 at byte 5")
	assert.Equal(t, `rewrite the ze:help of node "`+helpStatus+`" in module "acme-help-cmd" as one line of at most `+
		`256 bytes with no control character, in the schemas that plugin "acme" declares, then restart ze`, tab.Fix())
	_ = requireHelpRefusal(t, helpVerdict(t, helpModule(branchSummary, `ze:help "one line\nthen another";`)),
		helpStatus, "whose ze:help summary is invalid: control character 0x0a at byte 8")
	_ = requireHelpRefusal(t, helpVerdict(t, helpModule(`ze:help "`+strings.Repeat("a", 257)+`";`, statusSummary)),
		helpBranch, "whose ze:help summary is invalid: 257 bytes (max 256)")

	long := requireHelpRefusal(t, helpVerdict(t, helpModule(branchSummary,
		statusSummary+` description "`+strings.Repeat("b", 4097)+`";`)),
		helpStatus, "whose description is invalid: 4097 bytes (max 4096)")
	assert.Equal(t, `shorten the description of node "`+helpStatus+`" in module "acme-help-cmd" to at most 4096 `+
		`bytes with no control character but a newline, in the schemas that plugin "acme" declares, then restart ze`,
		long.Fix())
}

// TestStage1SummaryRefusalIsNotPrefixed: the help-texts row answers a node
// refusal as the operator error it is, while a refusal of a declared text
// keeps the prefix the row always wrote.
//
// VALIDATES: the row's wrap leaves an operator error, which names the plugin
// already, unchanged.
// PREVENTS: "invalid help text: acme: plugin "acme" brings ...", a prefix
// that repeats the plugin the refusal names.
func TestStage1SummaryRefusalIsNotPrefixed(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())

	err := helpVerdict(t, helpModule(branchSummary, ""))
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), `plugin "acme" brings node`), "got %q", err.Error())
}

// TestStage1SummaryOfACompiledInPluginIsJudgedWhenZeIsBuilt: the node half
// of the help-texts row judges no module of a plugin compiled into ze.
//
// VALIDATES: a compiled-in plugin's modules are judged when ze is built, by
// `./le doc yang-contract help-shape` (ruleMissingSummary), as
// refuseUnservedCommandNodes leaves them to `command-contract`.
// PREVENTS: a compiled-in plugin refused at start for a module ze shipped.
func TestStage1SummaryOfACompiledInPluginIsJudgedWhenZeIsBuilt(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())

	declaration := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Schemas:         []rpc.SchemaDecl{helpModule("", "")},
		Commands:        []rpc.CommandDecl{{Name: helpStatus}},
	}
	require.Error(t, refuseUnsummarizedCommandNodes(helpSubject, declaration, programAlone()),
		"the module is refused for an external plugin, so the compiled-in case below proves the skip")
	require.NoError(t, refuseUnsummarizedCommandNodes(helpSubject, declaration, stage1Site{compiledIn: true}))
}
