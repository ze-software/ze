package server

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func discoveryOutput(t *testing.T, name string) *model.Node {
	t.Helper()
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	api, found := loader.Module("ze-system-api")
	require.True(t, found)
	for _, op := range api.RPCs {
		if op.Name == name {
			out := op.Child("output")
			require.NotNil(t, out)
			return out
		}
	}
	t.Fatalf("ze-system-api omits %s", name)
	return nil
}

func checkDiscoveryFields(t *testing.T, schema *model.Node, answer any) {
	t.Helper()
	require.NotNil(t, schema)
	encoded, err := json.Marshal(answer)
	require.NoError(t, err)
	var row map[string]any
	require.NoError(t, json.Unmarshal(encoded, &row))
	var fields []string
	for _, child := range schema.Children {
		fields = append(fields, child.Name)
	}
	assert.ElementsMatch(t, slices.Collect(maps.Keys(row)), fields, "fields of %s", schema.Name)
}

// VALIDATES: a command name completion is an object with a value, summary and
// optional provider. PREVENTS: advertising bare strings to API clients.
func TestCommandCompleteSchemaMatchesCandidates(t *testing.T) {
	const path = "show candidate"
	ctx := leafFixtureContext(t)
	d := ctx.Dispatcher()
	bindCommandNodes(d.Registry(), commandNodeFixture{path: path, summary: "Show candidate"})
	proc := d.Registry().Lookup(leafFixturePluginPath).Process
	results := d.Registry().Register(proc, []dispatch.CommandDef{{Name: path}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, "registration: %s", results[0].Error)
	resp, err := CommandCompleteResponse(ctx, bindModel(t, "system command complete", path))
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	candidates, ok := data[fieldCompletions].([]dispatch.Completion)
	require.True(t, ok)
	require.Len(t, candidates, 1)
	out := discoveryOutput(t, "command-complete")
	checkDiscoveryFields(t, out, data)
	list := out.Child(fieldCompletions)
	require.NotNil(t, list)
	require.Equal(t, model.NodeList, list.Kind)
	checkDiscoveryFields(t, list, candidates[0])
}

// VALIDATES: the command-help schema exposes every field of the help document
// and its nested records. PREVENTS: describing the entire answer as a string.
func TestCommandHelpSchemaMatchesDocument(t *testing.T) {
	const path = "show schema-probe"
	const owner = "help-schema-probe"
	require.NoError(t, command.RegisterPluginShapes(owner, []command.PluginShape{{
		Command: path, Shape: command.ShapeTab,
		Columns: command.ColumnOrder{"address", "state"}, AddressFields: []string{"address"},
	}}))
	t.Cleanup(func() { command.UnregisterPluginShapes(owner) })
	failure := command.CommandFailure{Message: "Probe unavailable", Why: "The probe stopped", Fix: "show doctor"}
	require.NoError(t, command.RegisterPluginFailures(owner, []command.PluginFailures{{
		Command: path, Failures: []command.CommandFailure{failure},
	}}))
	t.Cleanup(func() { command.UnregisterPluginFailures(owner) })
	example := command.CommandExample{Command: path, Summary: "Show probe state"}
	require.NoError(t, command.RegisterPluginExamples(owner, []command.PluginExamples{{
		Command: path, Examples: []command.CommandExample{example},
	}}))
	t.Cleanup(func() { command.UnregisterPluginExamples(owner) })
	resp := BuildCommandHelp(CommandHelpText{
		Name: path, ShortHelp: "Show probe", Description: "List probe addresses.",
		Source: "probe", Usage: path, Timeout: "7s",
	})
	out := discoveryOutput(t, "command-help")
	checkDiscoveryFields(t, out, resp.Data)
	require.NotNil(t, out.Child(fieldColumnOrders))
	assert.Equal(t, model.NodeAnyXML, out.Child(fieldColumnOrders).Kind)
	require.NotNil(t, out.Child(fieldAddressFields))
	assert.Equal(t, model.NodeLeafList, out.Child(fieldAddressFields).Kind)
	for _, name := range []string{fieldFailures, fieldExamples, fieldPipeOperations} {
		require.NotNil(t, out.Child(name))
		assert.Equal(t, model.NodeList, out.Child(name).Kind, "node %s", name)
	}
	checkDiscoveryFields(t, out.Child(fieldFailures), failure)
	checkDiscoveryFields(t, out.Child(fieldExamples), example)
	// Populate every optional JSON field, even those different operation
	// kinds contribute, so an omitted leaf in any one kind is caught.
	checkDiscoveryFields(t, out.Child(fieldPipeOperations), command.PipeOperationEntry{
		Name: "probe", Source: "command", Argument: "keyed", Keys: []string{"address"},
		Available: "always", Class: "data", Overridable: true, LocalOnly: true,
		Description: "Select a probe", Expansion: "get probes",
	})
}

// VALIDATES: the command-list RPC declares the collection key and every
// field an attached console can receive, including the optional fields.
// PREVENTS: schema readers expecting name and args while the daemon streams
// value, short-help and the visibility of each path.
func TestCommandListSchemaMatchesStream(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	api, found := loader.Module("ze-system-api")
	require.True(t, found)
	resp, err := commandListResponse(nil, bindModel(t, cmdSystemCommandList))
	require.NoError(t, err)
	records, ok := resp.Data.(plugin.Records)
	require.True(t, ok)
	encoded, err := json.Marshal(dispatch.Completion{
		Value: cmdSystemCommandList, ShortHelp: "List commands", Description: "List the commands.",
		Source: sourceBuiltin, Hidden: true, Completable: true,
		CompleteOnRequest: true, ArgumentCommandLine: true, CompletePathValues: []string{"name"},
	})
	require.NoError(t, err)
	var row map[string]any
	require.NoError(t, json.Unmarshal(encoded, &row))
	for _, op := range api.RPCs {
		if op.Name != "command-list" {
			continue
		}
		output := op.Child("output")
		require.NotNil(t, output)
		require.Len(t, output.Children, 1)
		list := output.Children[0]
		assert.Equal(t, records.Key, list.Name)
		var fields []string
		for _, leaf := range list.Children {
			fields = append(fields, leaf.Name)
		}
		assert.ElementsMatch(t, slices.Collect(maps.Keys(row)), fields)
		return
	}
	t.Fatal("ze-system-api omits command-list")
}

// VALIDATES: the deployed grammar admits the verbose keyword documented for
// system command list and delivers the source field to a real caller.
// PREVENTS: the dispatcher refusing verbose before the list handler sees it.
func TestCommandListVerboseThroughDispatcher(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	d := dispatch.NewDispatcher()
	require.NoError(t, dispatch.LoadBuiltinsWithAliases(d, dispatch.AllBuiltinRPCs(), yang.WireMethodToPaths(loader),
		yang.PathToDescription(loader), yang.PathToHelp(loader), yang.PathToArgDefs(loader), yang.BuildCommandTree(loader)))
	ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}}
	resp, err := d.Dispatch(ctx, "system command list verbose")
	require.NoError(t, err)
	records, ok := resp.Data.(plugin.Records)
	require.True(t, ok)
	for record := range rpc.HeldRecords(records.Rows) {
		require.Nil(t, record.Fault)
		var row dispatch.Completion
		require.NoError(t, json.Unmarshal(record.Item, &row))
		if row.Value == cmdSystemCommandList {
			assert.Equal(t, sourceBuiltin, row.Source)
			return
		}
	}
	t.Fatal("the command list omits itself")
}

// TestCommandHelpAndCompleteDeclareTheirArgument verifies that the four
// command-introspection builtins declare the value an operator types after
// them on their `-cmd` container, which is the one declaration the command
// tree, completion, `ze help ai '|' json` and the web admin form read
// (extractArgDefs, internal/component/config/yang/command.go).
//
// PREVENTS: the leaf living on the rpc input of the `-api` module alone, so
// the web admin page renders no input, its Execute posts the bare command, and
// the daemon refuses it with the usage line
// (plan/journal/command-takes-an-untyped-positional-value.md, 2026-09-15).
func TestCommandHelpAndCompleteDeclareTheirArgument(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load YANG")
	argDefs := yang.PathToArgDefs(loader)

	cases := map[string]string{
		"system command help":     "name",
		"system command complete": "partial",
		"plugin command help":     "name",
		"plugin command complete": "partial",
	}
	for path, leaf := range cases {
		t.Run(path, func(t *testing.T) {
			defs := argDefs[path]
			require.Len(t, defs, 1, "the command declares exactly one leaf")
			assert.Equal(t, leaf, defs[0].Name())
			assert.True(t, defs[0].Mandatory(), "the value is required")
			assert.NotEmpty(t, defs[0].ShortHelp(), "the leaf carries its summary")
			assert.NotEmpty(t, defs[0].Description(), "the leaf carries its explanation")
		})
	}
}

// TestCommandHelpAnswersTheKeywordForm drives the real dispatcher, loaded from
// the real YANG tree and the registered handlers, with the form the web admin
// form posts (keyword before value, ai/rules/cli.md) and with the positional
// form an operator types. Both must answer the help of the named command.
//
// PREVENTS: the dispatcher handing `name` to the handler as the command to
// look up, which answers "unknown command: name", or consuming the keyword
// pair and leaving the handler with no argument at all, which answers the
// usage line.
func TestCommandHelpAnswersTheKeywordForm(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load YANG")

	d := dispatch.NewDispatcher()
	if err := dispatch.LoadBuiltinsWithAliases(d, dispatch.AllBuiltinRPCs(), yang.WireMethodToPaths(loader), yang.PathToDescription(loader),
		yang.PathToHelp(loader), yang.PathToArgDefs(loader), yang.BuildCommandTree(loader)); err != nil {
		t.Fatal(err)
	}
	ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}}

	t.Run("help keyword", func(t *testing.T) {
		resp, err := d.Dispatch(ctx, `system command help name "system command list"`)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status, "answer: %s", resp.Error)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok, "data: %#v", resp.Data)
		assert.Equal(t, "system command list", data[fieldCommand])
		assert.Equal(t, sourceBuiltin, data[fieldSource])
	})

	t.Run("help positional", func(t *testing.T) {
		resp, err := d.Dispatch(ctx, `system command help "system command list"`)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status, "answer: %s", resp.Error)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok, "data: %#v", resp.Data)
		assert.Equal(t, "system command list", data[fieldCommand])
	})

	t.Run("help missing", func(t *testing.T) {
		resp, err := d.Dispatch(ctx, `system command help`)
		require.Error(t, err)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Contains(t, resp.Error, "name", "the refusal names the missing leaf")
	})

	t.Run("complete keyword", func(t *testing.T) {
		resp, err := d.Dispatch(ctx, `system command complete partial "system command he"`)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status, "answer: %s", resp.Error)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok, "data: %#v", resp.Data)
		completions, ok := data[fieldCompletions].([]dispatch.Completion)
		require.True(t, ok, "completions: %#v", data[fieldCompletions])
		require.Len(t, completions, 1)
		assert.Equal(t, "system command help", completions[0].Value)
	})

	t.Run("complete positional", func(t *testing.T) {
		resp, err := d.Dispatch(ctx, `system command complete "system command he"`)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status, "answer: %s", resp.Error)
	})

	t.Run("complete args form", func(t *testing.T) {
		// The args form completes one command's ARGUMENT and carries the
		// command name after the keyword; the partial leaf must not swallow it.
		resp, err := d.Dispatch(ctx, `system command complete args "system command list" x`)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status, "answer: %s", resp.Error)
	})

	t.Run("plugin help keyword", func(t *testing.T) {
		resp, err := d.Dispatch(ctx, `plugin command help name nothing`)
		require.Error(t, err)
		assert.Equal(t, "unknown plugin command: nothing", strings.SplitN(resp.Error, "\n", 2)[0],
			"the value after the keyword is the command looked up")
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "an unknown plugin command is an operator error: %v", err)
		assert.Equal(t, "unknown plugin command: nothing", refusal.Problem())
		assert.Equal(t, cmdSystemCommandList, refusal.Fix())
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Equal(t, refusal.Error(), resp.Error, "the answer carries what, why and fix")
	})

	t.Run("plugin complete keyword", func(t *testing.T) {
		resp, err := d.Dispatch(ctx, `plugin command complete partial no`)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status, "answer: %s", resp.Error)
	})
}
