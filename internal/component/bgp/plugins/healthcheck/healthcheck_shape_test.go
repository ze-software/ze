// Design: docs/architecture/api/commands.md -- a plugin declares its own answer shape
// Related: healthcheck.go -- commandDecls, the declaration under test
package healthcheck

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// wantShapes is the shape each healthcheck command owes, read from the function
// that PRODUCES its answer. The value is the wire spelling the engine parses at
// Stage 1, and an empty one means the command declares no shape.
var wantShapes = map[string]string{
	// handleShowWithPipes: both bare and | limit name branches emit uniform
	// 10-field probeRow entries wrapped in {"probes": [...]}.
	"show bgp healthcheck": "tab",
	// handleReset answers a report of what it did rather than a data set.
	"clear bgp healthcheck": "",
}

var wantColumns = map[string][]string{
	"show bgp healthcheck": {
		"name", "group", "state", "command",
		"interval", "rise", "fall",
		"up-metric", "down-metric", "disabled-metric",
	},
	"clear bgp healthcheck": nil,
}

// declByName indexes a declaration list by command path, and fails when the
// list and the expectation table name different commands. A command added to
// one and not the other is the failure this catches.
func declByName(t *testing.T, decls []sdk.CommandDecl, want map[string]string) map[string]sdk.CommandDecl {
	t.Helper()

	byName := make(map[string]sdk.CommandDecl, len(decls))
	// Range over the index: sdk.CommandDecl is large enough that a value
	// variable copies it on every iteration.
	for i := range decls {
		name := decls[i].Name
		require.NotContains(t, byName, name, "the plugin declares %q twice", name)
		byName[name] = decls[i]
	}
	for name := range byName {
		assert.Contains(t, want, name, "the plugin declares %q and this test states nothing about it", name)
	}
	for name := range want {
		assert.Contains(t, byName, name, "this test expects %q and the plugin declares no such command", name)
	}
	return byName
}

// TestCommandDeclsDeclareTheAnswerShape holds every healthcheck command to
// declaring what its answer holds.
//
// VALIDATES: AC-17 for `show bgp healthcheck`.
// PREVENTS: a command reaching no pre-dispatch check. validateDeclaredShape
// (internal/component/command/pipe.go) returns at `if !declared`, so an
// undeclared command accepts every operator until its answer is in hand, and
// the published catalog names none of them.
func TestCommandDeclsDeclareTheAnswerShape(t *testing.T) {
	byName := declByName(t, commandDecls(), wantShapes)

	for name, want := range wantShapes {
		decl, found := byName[name]
		if !found {
			continue
		}
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, want, decl.Shape, "%s declares shape %q", name, decl.Shape)
			if expectedCols := wantColumns[name]; len(expectedCols) > 0 {
				assert.Equal(t, expectedCols, decl.Columns, "%s declares columns %v", name, decl.Columns)
			} else {
				assert.Empty(t, decl.Columns, "%s declares columns %v", name, decl.Columns)
			}
			assert.Empty(t, decl.AddressFields, "%s declares address fields %v", name, decl.AddressFields)
		})
	}
}

// TestDeclaredShapeSpellingIsOneTheEngineParses holds each declaration to a
// spelling ParseAnswerShape (internal/component/command/pipe_catalog.go) knows.
//
// VALIDATES: AC-2 from the declaring side.
// PREVENTS: the plugin failing Stage 1 and taking its commands down with it.
// validateShapeDecls refuses a fourth spelling and the refusal fails the WHOLE
// registration, so `"table"` for `"tab"` is a typo that stops the daemon
// running probes at all.
func TestDeclaredShapeSpellingIsOneTheEngineParses(t *testing.T) {
	for _, decl := range commandDecls() {
		switch decl.Shape {
		case "", "doc", "map", "tab":
		default:
			t.Errorf("%s declares shape %q, which is not doc, map or tab", decl.Name, decl.Shape)
		}
	}
}

// TestShowBranchesCarryDifferentRowFields proves `show bgp healthcheck` declares
// "tab" with its 10-column schema because bare and `| limit name` branches now
// emit the identical 10-field `probes[]` row set, while a `| limit name` value
// no probe holds is refused listing the probes.
//
// VALIDATES: the ShapeTab + Columns contract across bare and `| limit name`
// views and refusal of a `| limit name` no probe holds.
// PREVENTS: row-shape divergence between bare and filtered views or silent
// answer of no rows for a name no probe holds.
func TestShowBranchesCarryDifferentRowFields(t *testing.T) {
	mgr := newTestManager()
	mgr.probes["dns"] = &runningProbe{config: ProbeConfig{Name: "dns", Group: "hc"}}

	listFields := keysOf(showRows(t, mgr)[0])
	limitedFields := keysOf(showRows(t, mgr, sdk.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyName, "dns"}})[0])

	assert.Equal(t, listFields, limitedFields,
		"bare and | limit name branches must carry the identical 10-field probes[] row set under ShapeTab")
	assert.ElementsMatch(t, wantColumns["show bgp healthcheck"], listFields,
		"probes[] row fields must match the declared ShapeTab Columns")

	st, _, err := mgr.handleCommandWithPipes("show bgp healthcheck", nil,
		[]sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{limitKeyName, "nosuch"}}})
	require.Error(t, err, "a name no probe holds must be refused, never answered with no rows")
	assert.Equal(t, statusError, st)
	assert.Contains(t, err.Error(), `no healthcheck probe named "nosuch"`)
	assert.Contains(t, err.Error(), "Configured probes are dns")
	assert.Contains(t, err.Error(), "show bgp healthcheck | limit name dns")

	// The word an operator types after the command reaches the `| limit name`
	// branch above through the dispatcher's default selector, from the
	// plugin's own Stage 1 declarations; two words are refused with the pipe
	// form (AC-9, AC-10).
	registerHealthcheckPipesForTest(t)
	canonical, err := command.CanonicalLine("show bgp healthcheck dns")
	require.NoError(t, err)
	assert.Equal(t, "show bgp healthcheck | limit name dns", canonical)
	_, err = command.CanonicalLine("show bgp healthcheck a b")
	var leftover *opererr.Error
	require.True(t, errors.As(err, &leftover), "two words must be refused, got %v", err)
	assert.Equal(t, "show bgp healthcheck | limit name name1", leftover.Fix())
}

// TestShowHealthcheckTwoViewsAreAnInternalFault asks what
// `show bgp healthcheck` answers when handed both `| status` and
// `| summary`, which the dispatcher never hands.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": the plugin answers the internal fault naming both views
// (command.TwoViewsFault), in either order.
// PREVENTS: the plugin answering the status view and dropping the summary,
// a silently wrong answer to a fault between the dispatcher and it.
func TestShowHealthcheckTwoViewsAreAnInternalFault(t *testing.T) {
	mgr := newTestManager()
	mgr.probes["dns"] = &runningProbe{config: ProbeConfig{Name: "dns", Group: "hc"}}
	want := command.TwoViewsFault(cmdShowHealthcheck, pipeOpStatus, pipeOpSummary).Error()
	for _, pipes := range [][]sdk.PipeOperation{
		{{Name: pipeOpStatus}, {Name: pipeOpSummary}},
		{{Name: pipeOpSummary}, {Name: pipeOpStatus}},
	} {
		st, _, err := mgr.handleCommandWithPipes(cmdShowHealthcheck, nil, pipes)
		require.Error(t, err, "%+v", pipes)
		assert.Equal(t, statusError, st, "%+v", pipes)
		assert.Equal(t, want, err.Error(), "%+v", pipes)
	}
}
