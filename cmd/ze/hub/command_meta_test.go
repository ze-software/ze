package hub

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	yangloader "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/test/externalyang"
)

// TestBuildCommandMeta_DedupesPluginProxiedCommand covers the union of the two
// command sources, which describe one command twice for every plugin-proxied
// registration.
//
// VALIDATES: a name present in both the dispatcher and the plugin registry
// yields exactly ONE commandMeta, carrying the dispatcher's richer fields.
// PREVENTS: tools/list emitting a duplicated JSON Schema enum value and a tool
// description whose content depends on map iteration order. Dispatcher.
// RegisterWithOptions deliberately skips AddBuiltin when opts.PluginProxy is
// set, so both registrations coexist by design and the join must dedupe.
func TestBuildCommandMeta_DedupesPluginProxiedCommand(t *testing.T) {
	const name = "show isis neighbor"

	dispatcher := []*plugindispatch.Command{
		{Name: name, ShortHelp: "Show IS-IS neighbors", ReadOnly: true},
	}
	plugin := []*plugindispatch.RegisteredCommand{
		{Name: name, LowerName: name, ShortHelp: "plugin-side description"},
	}

	got := buildCommandMeta(dispatcher, plugin,
		map[string][]commandParam{name: {{Name: "detail", Type: "boolean"}}},
		map[string]string{name: "required"},
		nil)

	if len(got) != 1 {
		t.Fatalf("merged list length = %d, want 1; entries = %+v", len(got), got)
	}
	if got[0].Name != name {
		t.Errorf("Name = %q, want %q", got[0].Name, name)
	}
	// The dispatcher entry is a strict superset, so its help must survive and
	// the YANG-derived fields must be attached to the surviving entry.
	if got[0].ShortHelp != "Show IS-IS neighbors" {
		t.Errorf("ShortHelp = %q, want the dispatcher (YANG) help", got[0].ShortHelp)
	}
	if !got[0].ReadOnly {
		t.Error("ReadOnly = false, want true from the dispatcher entry")
	}
	if len(got[0].Params) != 1 {
		t.Errorf("Params = %+v, want the YANG-derived param to survive dedupe", got[0].Params)
	}
	if got[0].TaskSupport != "required" {
		t.Errorf("TaskSupport = %q, want %q", got[0].TaskSupport, "required")
	}
}

// VALIDATES: dedupe matches case-insensitively, because both sources key their
// maps on strings.ToLower(name).
// PREVENTS: a case difference between the YANG path and the plugin's
// CommandDecl reintroducing the duplicate the dedupe exists to remove.
func TestBuildCommandMeta_DedupeIsCaseInsensitive(t *testing.T) {
	dispatcher := []*plugindispatch.Command{{Name: "show isis neighbor"}}
	plugin := []*plugindispatch.RegisteredCommand{{Name: "Show ISIS Neighbor"}}

	if got := buildCommandMeta(dispatcher, plugin, nil, nil, nil); len(got) != 1 {
		t.Fatalf("merged list length = %d, want 1; entries = %+v", len(got), got)
	}
}

// VALIDATES: when a command is in both lists, the entry carries the
// dispatcher's texts alone, which are its node's, even where the node has
// none: the registry entry of the same path adds no text (spec
// cli-command-rationalization-families AC-102).
// PREVENTS: the duplicate branch filling a text from a second source, so the
// lists would show a text the node does not declare.
func TestBuildCommandMeta_PluginDuplicateFillsNoHelp(t *testing.T) {
	const name = "show isis hostname"

	got := buildCommandMeta(
		[]*plugindispatch.Command{{Name: name, ShortHelp: ""}},
		[]*plugindispatch.RegisteredCommand{{Name: name, ShortHelp: "plugin help", Description: "plugin explanation"}},
		nil, nil, nil)

	if len(got) != 1 {
		t.Fatalf("merged list length = %d, want 1", len(got))
	}
	if got[0].ShortHelp != "" {
		t.Errorf("ShortHelp = %q, want the dispatcher's empty summary kept", got[0].ShortHelp)
	}
	if got[0].Description != "" {
		t.Errorf("Description = %q, want the dispatcher's empty explanation kept", got[0].Description)
	}
}

// VALIDATES: a plugin command with no dispatcher counterpart still appears.
// PREVENTS: the dedupe over-matching and dropping plugin-only commands, which
// would silently shrink the tool surface.
func TestBuildCommandMeta_KeepsPluginOnlyCommand(t *testing.T) {
	got := buildCommandMeta(
		[]*plugindispatch.Command{{Name: "show bgp"}},
		[]*plugindispatch.RegisteredCommand{{Name: "show widget status", ShortHelp: "widget"}},
		nil, nil, nil)

	if len(got) != 2 {
		t.Fatalf("merged list length = %d, want 2; entries = %+v", len(got), got)
	}
	var found bool
	for _, c := range got {
		if c.Name == "show widget status" && c.ShortHelp == "widget" {
			found = true
		}
	}
	if !found {
		t.Errorf("plugin-only command missing from %+v", got)
	}
}

// VALIDATES: output order is by name and does not depend on input order.
// PREVENTS: the non-determinism both sources inherit from ranging over Go maps
// reaching consumers that cache and diff this list. Feeding the same set in two
// different orders is what a map's randomized iteration does in practice.
func TestBuildCommandMeta_OrderIsDeterministic(t *testing.T) {
	forward := []*plugindispatch.Command{
		{Name: "show bgp"},
		{Name: "clear isis counters"},
		{Name: "show isis neighbor"},
	}
	reversed := []*plugindispatch.Command{
		{Name: "show isis neighbor"},
		{Name: "clear isis counters"},
		{Name: "show bgp"},
	}

	a := buildCommandMeta(forward, nil, nil, nil, nil)
	b := buildCommandMeta(reversed, nil, nil, nil, nil)

	if len(a) != len(b) {
		t.Fatalf("lengths differ: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i].Name != b[i].Name {
			t.Fatalf("order differs at %d: %q vs %q", i, a[i].Name, b[i].Name)
		}
	}
	want := []string{"clear isis counters", "show bgp", "show isis neighbor"}
	for i, w := range want {
		if a[i].Name != w {
			t.Errorf("position %d = %q, want %q", i, a[i].Name, w)
		}
	}
}

// TestBuildCommandMeta_SkipsHiddenPluginCommand covers the Hidden flag the
// registry reads from the ze:hidden of a plugin command's node.
//
// VALIDATES: a plugin command with Hidden true is absent from the merged list,
// and a non-hidden sibling from the same plugin is present.
// PREVENTS: a hidden command reaching the MCP tools/list result and the API
// command list. buildCommandMeta is the single source for both surfaces.
// The completion tree hid the command, and every MCP client still saw it.
func TestBuildCommandMeta_SkipsHiddenPluginCommand(t *testing.T) {
	got := buildCommandMeta(
		[]*plugindispatch.Command{{Name: "show bgp"}},
		[]*plugindispatch.RegisteredCommand{
			{Name: "show widget status", ShortHelp: "visible one"},
			{Name: "show widget secret", ShortHelp: "hidden one", Hidden: true},
		},
		nil, nil, nil)

	names := make(map[string]bool, len(got))
	for _, c := range got {
		names[c.Name] = true
	}

	if names["show widget secret"] {
		t.Errorf("hidden plugin command present in %+v, want it absent", got)
	}
	if !names["show widget status"] {
		t.Errorf("non-hidden plugin command missing from %+v", got)
	}
	if len(got) != 2 {
		t.Errorf("merged list length = %d, want 2; entries = %+v", len(got), got)
	}
}

// VALIDATES: a hidden plugin command whose name also exists in the dispatcher
// contributes nothing, and it does not fill the dispatcher entry's empty help.
// PREVENTS: the duplicate branch reintroducing hidden text. The dispatcher
// entry stays, because a builtin command has no hidden state, but the hidden
// plugin description must not describe it.
func TestBuildCommandMeta_HiddenPluginCommandDoesNotFillHelp(t *testing.T) {
	const name = "show widget status"

	got := buildCommandMeta(
		[]*plugindispatch.Command{{Name: name, ShortHelp: ""}},
		[]*plugindispatch.RegisteredCommand{{Name: name, ShortHelp: "hidden help", Hidden: true}},
		nil, nil, nil)

	if len(got) != 1 {
		t.Fatalf("merged list length = %d, want 1; entries = %+v", len(got), got)
	}
	if got[0].ShortHelp != "" {
		t.Errorf("ShortHelp = %q, want the hidden plugin description to be dropped", got[0].ShortHelp)
	}
}

// VALIDATES: the UI-resource lookup still attaches to the surviving entry after
// dedupe, including via the parent-path inheritance lookupUIResource performs.
// PREVENTS: a deduped command losing its MCP Apps annotation.
func TestBuildCommandMeta_UIResourceSurvivesDedupe(t *testing.T) {
	const name = "show bgp peer list"

	got := buildCommandMeta(
		[]*plugindispatch.Command{{Name: name}},
		[]*plugindispatch.RegisteredCommand{{Name: name}},
		nil, nil,
		map[string]yangloader.UIResourceEntry{
			"show bgp peer": {Path: "bgp-peer/index.html", Permissions: "none", CSP: "default-src 'self'"},
		})

	if len(got) != 1 {
		t.Fatalf("merged list length = %d, want 1", len(got))
	}
	if got[0].UIResource == nil {
		t.Fatal("UIResource = nil, want the parent-path annotation to be inherited")
	}
	if got[0].UIResource.Path != "bgp-peer/index.html" {
		t.Errorf("UIResource.Path = %q, want %q", got[0].UIResource.Path, "bgp-peer/index.html")
	}
}

// TestBuildCommandMetaCarriesBothHelpTexts proves two things. The neutral
// metadata carries the summary and the explanation as two fields. A command in
// both lists keeps the dispatcher's two texts, each as the node declares it.
//
// The dispatcher's two fields come from YANG, through LoadBuiltins reading
// PathToDescription and PathToHelp. The registry reads a plugin command's pair
// from the same node, so a duplicate entry fills nothing.
//
// VALIDATES: story 7 and story 8 upstream of MCP and OpenAPI, which read this
// type.
// PREVENTS: the explanation being dropped at the merge, and a duplicate filling
// one half the node leaves empty.
func TestBuildCommandMetaCarriesBothHelpTexts(t *testing.T) {
	const yangOnly = "show isis neighbor"
	const halfEach = "show widget status"
	const pluginOnly = "widget clear"

	got := buildCommandMeta(
		[]*plugindispatch.Command{
			{Name: yangOnly, ShortHelp: "List the IS-IS neighbors.", Description: "One row for each adjacency.\nThe hold time is what the neighbor advertised."},
			{Name: halfEach, ShortHelp: "Show the widget state."},
		},
		[]*plugindispatch.RegisteredCommand{
			{Name: halfEach, ShortHelp: "plugin summary", Description: "The widget count is since the last clear."},
			{Name: pluginOnly, ShortHelp: "Clear the widget counters.", Description: "The counters restart at zero."},
		},
		nil, nil, nil)

	byName := make(map[string]commandMeta, len(got))
	for _, c := range got {
		byName[c.Name] = c
	}

	yang := byName[yangOnly]
	if yang.ShortHelp != "List the IS-IS neighbors." {
		t.Errorf("ShortHelp = %q, want the YANG summary", yang.ShortHelp)
	}
	if yang.Description != "One row for each adjacency.\nThe hold time is what the neighbor advertised." {
		t.Errorf("Description = %q, want the YANG explanation with its newline", yang.Description)
	}

	// The dispatcher declared a summary and no explanation, so the entry keeps
	// that summary and no explanation: the duplicate fills neither half.
	half := byName[halfEach]
	if half.ShortHelp != "Show the widget state." {
		t.Errorf("ShortHelp = %q, want the dispatcher summary to win", half.ShortHelp)
	}
	if half.Description != "" {
		t.Errorf("Description = %q, want the dispatcher's empty explanation kept", half.Description)
	}

	only := byName[pluginOnly]
	if only.ShortHelp != "Clear the widget counters." || only.Description != "The counters restart at zero." {
		t.Errorf("plugin-only command = %+v, want both halves carried", only)
	}
}

// TestBuildParamMetaCarriesBothLeafTexts: an rpc input leaf's two texts reach
// the command parameter the API, MCP and gRPC listers copy from, each on its
// own, so a leaf that declares one text leaves the other empty.
//
// VALIDATES: AC-2 and AC-6 of spec-both-help-texts-reach-every-surface at the
// hub boundary.
// PREVENTS: `Description: leaf.Description` being dropped from buildParamMeta
// with every test still green.
func TestBuildParamMetaCarriesBothLeafTexts(t *testing.T) {
	loader := compiler.NewLoader()
	if err := loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions); err != nil {
		t.Fatalf("load the embedded modules: %v", err)
	}
	const cmdModule = `
module ze-fixture-cmd {
  namespace "urn:ze:fixture:cmd";
  prefix zefix;
  import ze-extensions { prefix ze; }
  container show {
    config false;
    ze:help "Show operational state.";
    container sockets {
      config false;
      ze:command "ze-fixture:sockets";
      ze:rpc "ze-fixture-api:sockets";
      ze:help "List the open sockets.";
    }
  }
}
`
	const apiModule = `
module ze-fixture-api {
  namespace "urn:ze:fixture:api";
  prefix zefixapi;
  import ze-extensions { prefix ze; }
  rpc sockets {
    ze:help "List the open sockets.";
    input {
      leaf port {
        type uint16;
        mandatory true;
        ze:help "The TCP port to list.";
        description "Only the sockets bound to this port are listed.";
      }
      leaf label {
        type string;
        ze:help "A label to match.";
      }
    }
  }
}
`
	if err := loader.AddModuleFromText("ze-fixture-cmd", cmdModule); err != nil {
		t.Fatalf("load the fixture command module: %v", err)
	}
	if err := loader.AddModuleFromText("ze-fixture-api", apiModule); err != nil {
		t.Fatalf("load the fixture API module: %v", err)
	}
	schema, err := loader.Resolve()
	if err != nil {
		t.Fatalf("resolve the fixture modules: %v", err)
	}

	byPath, err := buildParamMeta(schema)
	if err != nil {
		t.Fatalf("buildParamMeta: %v", err)
	}
	params := byPath["show sockets"]
	if len(params) != 2 {
		t.Fatalf("params = %+v, want the two input leaves", params)
	}
	port := params[0]
	if port.Name != "port" || !port.Required {
		t.Errorf("params[0] = %+v, want the mandatory port leaf", port)
	}
	if port.ShortHelp != "The TCP port to list." {
		t.Errorf("ShortHelp = %q, want the leaf's ze:help", port.ShortHelp)
	}
	if port.Description != "Only the sockets bound to this port are listed." {
		t.Errorf("Description = %q, want the leaf's description", port.Description)
	}
	label := params[1]
	if label.ShortHelp != "A label to match." || label.Description != "" {
		t.Errorf("label = %+v, want the summary alone and an empty explanation", label)
	}
}

// TestBuildCommandMetaCarriesTheAnchorOfARegisteredArgument: a parameter the
// RPC input names takes the anchor the registered command's ArgDef of the same
// name carries, so the MCP builder writes its value where the dispatcher binds
// it (command.WriteInvocation).
//
// VALIDATES: the peer-scoped selector reaches commandMeta anchored to `peer`,
// and a parameter no ArgDef anchors stays unanchored.
// PREVENTS: anchoredParams being dropped from buildCommandMeta, after which
// every MCP call to a command that requires a selector answers "requires a
// selector" for the value the client supplied.
func TestBuildCommandMetaCarriesTheAnchorOfARegisteredArgument(t *testing.T) {
	const name = "peer announce unicast"
	got := buildCommandMeta(
		[]*plugindispatch.Command{{Name: name, ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Anchor: "peer"})),
			commandtest.Must(command.NewStringArg("prefix", nil, nil, command.ArgOptions{})),
		}}},
		nil,
		map[string][]commandParam{name: {{Name: "selector", Type: "string"}, {Name: "prefix", Type: "string"}}},
		nil, nil)
	if len(got) != 1 || len(got[0].Params) != 2 {
		t.Fatalf("got %+v, want one command with two parameters", got)
	}
	if got[0].Params[0].Anchor != "peer" {
		t.Errorf("selector anchor = %q, want peer", got[0].Params[0].Anchor)
	}
	if got[0].Params[1].Anchor != "" {
		t.Errorf("prefix anchor = %q, want none", got[0].Params[1].Anchor)
	}
}

// TestBuildParamMetaRefusesAnUnpublishableSchema proves a schema whose ze:rpc
// pointer cannot be published answers an error naming it, never a nil map
// that publishes every command with no input parameters. Method: one command
// module pointing at an rpc no module declares, resolved and handed over.
func TestBuildParamMetaRefusesAnUnpublishableSchema(t *testing.T) {
	loader := compiler.NewLoader()
	if err := loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions); err != nil {
		t.Fatalf("load the embedded modules: %v", err)
	}
	const cmdModule = `
module ze-fixture-cmd {
  namespace "urn:ze:fixture:cmd";
  prefix zefix;
  import ze-extensions { prefix ze; }
  container show {
    config false;
    container gone {
      config false;
      ze:command "ze-fixture:gone";
      ze:rpc "ze-fixture-api:gone";
    }
  }
}
`
	if err := loader.AddModuleFromText("ze-fixture-cmd", cmdModule); err != nil {
		t.Fatalf("load the fixture command module: %v", err)
	}
	if err := loader.AddModuleFromText("ze-fixture-api", "module ze-fixture-api { namespace \"urn:ze:fixture:api\"; prefix zefixapi; }"); err != nil {
		t.Fatalf("load the fixture API module: %v", err)
	}
	schema, err := loader.Resolve()
	if err != nil {
		t.Fatalf("resolve the fixture modules: %v", err)
	}

	byPath, err := buildParamMeta(schema)
	if !errors.Is(err, yangloader.ErrRPCPointer) {
		t.Fatalf("buildParamMeta = %v, %v; want an ErrRPCPointer refusal", byPath, err)
	}
}

// TestBuildCommandMetaGivesAPluginOnlyCommandItsRPCParameters proves a command
// only a plugin serves, an external plugin's own, is listed with what a builtin
// takes from the YANG: the parameters of the rpc its node points at, its task
// support, and the read-only answer of its path.
//
// VALIDATES: spec-plugin-external-yang-at-startup AC-41, the metadata source
// MCP, REST and gRPC share (commandMetaSource).
// PREVENTS: an external plugin's command listed on every API surface with no
// parameters, while its -api rpc declares them.
// Method: one plugin-only command, the parameter map buildParamMeta answers for
// its path, and the merge.
func TestBuildCommandMetaGivesAPluginOnlyCommandItsRPCParameters(t *testing.T) {
	const name = "show acme-monitor target"
	params := map[string][]commandParam{name: {{
		Name: "name", Type: "string", ShortHelp: "Name of the target.",
		Description: "The target name, from 1 to 16 characters.", Required: true,
	}}}
	got := buildCommandMeta(nil,
		[]*plugindispatch.RegisteredCommand{{Name: name, ShortHelp: "summary"}},
		params, map[string]string{name: "forbidden"}, nil)
	if len(got) != 1 {
		t.Fatalf("got %+v, want the one plugin command", got)
	}
	if len(got[0].Params) != 1 {
		t.Fatalf("params = %+v, want the one rpc input leaf", got[0].Params)
	}
	if got[0].Params[0] != params[name][0] {
		t.Errorf("param = %+v, want %+v", got[0].Params[0], params[name][0])
	}
	if !got[0].ReadOnly {
		t.Error("a show command only a plugin serves is listed as not read-only")
	}
	if got[0].TaskSupport != "forbidden" {
		t.Errorf("task support = %q, want forbidden", got[0].TaskSupport)
	}
	got[0].Params[0].Name = "changed"
	if params[name][0].Name != "name" {
		t.Error("the listed params share the map buildParamMeta answered")
	}
}

// TestBuildParamMetaReadsAnExternalPluginsRPC proves the -cmd and -api pair an
// external plugin brings is read as a compiled-in pair is: the rpc input leaf
// becomes the parameter of the command whose node points at the rpc.
//
// VALIDATES: spec-plugin-external-yang-at-startup AC-41 at the producer.
// PREVENTS: a pair the join accepts that publishes no parameter.
// Method: the embedded modules and the external-yang fixture's command and rpc
// modules, resolved together as the publish joins them.
func TestBuildParamMetaReadsAnExternalPluginsRPC(t *testing.T) {
	loader := compiler.NewLoader()
	if err := loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions); err != nil {
		t.Fatalf("load the embedded modules: %v", err)
	}
	for _, module := range []externalyang.Module{externalyang.Commands(), externalyang.API()} {
		if err := loader.AddModuleFromText(module.Name, module.Text); err != nil {
			t.Fatalf("load %s: %v", module.Name, err)
		}
	}
	schema, err := loader.Resolve()
	if err != nil {
		t.Fatalf("resolve the modules: %v", err)
	}
	params, err := buildParamMeta(schema)
	if err != nil {
		t.Fatalf("buildParamMeta: %v", err)
	}
	got := params[externalyang.CommandTarget]
	want := commandParam{
		Name: "name", Type: "string", ShortHelp: "Name of the target.",
		Description: "The target name, from 1 to 16 characters.", Required: true,
	}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("params of %q = %+v, want [%+v]", externalyang.CommandTarget, got, want)
	}
	if status := params[externalyang.CommandStatus]; len(status) != 0 {
		t.Errorf("params of %q = %+v, want none: its node points at no rpc", externalyang.CommandStatus, status)
	}
}

// TestBuildParamMetaDeterministic covers AC-1 of
// spec-daemon-runtime-one-off-defects-5-api-surfaces.
//
// VALIDATES: buildParamMeta and WireMethodToPaths produce identical metadata
// across repeated runs while preserving YANG AST leaf declaration order within
// each command's params slice.
// PREVENTS: Go map iteration over node.Children, wireToPaths, or pathToWire
// introducing non-determinism across restarts while avoiding an alphabetical
// param sort that would break AST declaration order.
func TestBuildParamMetaDeterministic(t *testing.T) {
	loader := compiler.NewLoader()
	if err := loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions); err != nil {
		t.Fatalf("load the embedded modules: %v", err)
	}
	const cmdModule = `
module ze-determ-cmd {
  namespace "urn:ze:determ:cmd";
  prefix zedet;
  import ze-extensions { prefix ze; }
  container show {
    config false;
    container alpha {
      config false;
      ze:command "ze-determ:multi";
      ze:rpc "ze-determ-api:multi";
    }
    container zebra {
      config false;
      ze:command "ze-determ:multi";
      ze:rpc "ze-determ-api:multi";
    }
    container single {
      config false;
      ze:command "ze-determ:single";
      ze:rpc "ze-determ-api:single";
    }
  }
}
`
	const apiModule = `
module ze-determ-api {
  namespace "urn:ze:determ:api";
  prefix zedetapi;
  import ze-extensions { prefix ze; }
  rpc multi {
    input {
      leaf zebra {
        type string;
        mandatory true;
      }
      leaf middle {
        type uint16;
      }
      leaf alpha {
        type string;
        mandatory true;
      }
    }
  }
  rpc single {
    input {
      leaf second {
        type string;
      }
      leaf first {
        type uint32;
      }
    }
  }
}
`
	if err := loader.AddModuleFromText("ze-determ-cmd", cmdModule); err != nil {
		t.Fatalf("load cmd module: %v", err)
	}
	if err := loader.AddModuleFromText("ze-determ-api", apiModule); err != nil {
		t.Fatalf("load api module: %v", err)
	}
	schema, err := loader.Resolve()
	if err != nil {
		t.Fatalf("resolve schema: %v", err)
	}

	const runs = 50
	firstWirePaths := yangloader.WireMethodToPaths(schema)
	wantAliases := []string{"show alpha", "show zebra"}
	if !slices.Equal(firstWirePaths["ze-determ:multi"], wantAliases) {
		t.Fatalf("WireMethodToPaths[ze-determ:multi] = %v, want %v", firstWirePaths["ze-determ:multi"], wantAliases)
	}

	firstMeta, err := buildParamMeta(schema)
	if err != nil {
		t.Fatalf("buildParamMeta: %v", err)
	}
	// AST leaf declaration order MUST be preserved: zebra, middle, alpha.
	var gotOrder []string
	for _, p := range firstMeta["show alpha"] {
		gotOrder = append(gotOrder, p.Name)
	}
	wantOrder := []string{"zebra", "middle", "alpha"}
	if !slices.Equal(gotOrder, wantOrder) {
		t.Fatalf("params order = %v, want AST declaration order %v", gotOrder, wantOrder)
	}

	for run := 1; run < runs; run++ {
		wirePaths := yangloader.WireMethodToPaths(schema)
		if !reflect.DeepEqual(firstWirePaths, wirePaths) {
			t.Fatalf("run %d: WireMethodToPaths diverged: got %v, want %v", run, wirePaths, firstWirePaths)
		}
		meta, err := buildParamMeta(schema)
		if err != nil {
			t.Fatalf("run %d: buildParamMeta: %v", run, err)
		}
		if !reflect.DeepEqual(firstMeta, meta) {
			t.Fatalf("run %d: buildParamMeta diverged: got %v, want %v", run, meta, firstMeta)
		}
	}
}
