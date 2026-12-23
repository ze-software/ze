// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: compiled.go -- the compiled declarations shared by all six subsets.
// Related: equivalence_refine_test.go -- the refines the text oracle applies.

package yangglue

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	gyang "github.com/openconfig/goyang/pkg/yang"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

// TestLinkedEqualsWholeSetResolve reuses the full generated declarations for
// six link sets. The other side resolves each selected set of texts on its own,
// including the real external declaration path for the final subset.
// VALIDATES: AC-5, the linked schema fields and D-1 order equal text resolution.
// PREVENTS: a dependency or contribution leaking in from an unselected module.
func TestLinkedEqualsWholeSetResolve(t *testing.T) {
	root, err := lepath.Root()
	require.NoError(t, err)
	snapshot, err := readSourceSnapshot(root)
	require.NoError(t, err)
	closures, err := compileInputs(snapshot)
	require.NoError(t, err)
	compiled, err := compileDaemonModules(snapshot)
	require.NoError(t, err)
	fullFiles := slices.DeleteFunc(snapshot.files(), func(source *sourceFile) bool { return source == snapshot.migration })

	defaultTags, err := repofeaturetags.DaemonBuildTags(root, repofeaturetags.DaemonBase)
	require.NoError(t, err)
	defaultFiles := daemonSubsetFiles(t, root, snapshot, defaultTags)
	coreFiles := daemonSubsetFiles(t, root, snapshot, "ze_core")
	require.Greater(t, len(coreFiles), len(snapshot.bootstrap), "the core build must select daemon modules")
	require.Less(t, len(coreFiles), len(defaultFiles), "the reduced build must actually exclude features")

	const (
		bgp   = "ze-bgp-conf"
		gr    = "ze-graceful-restart"
		iface = "ze-iface-conf"
	)
	require.NotEmpty(t, closures[bgp])
	require.NotEmpty(t, closures[gr])
	require.NotEmpty(t, closures[iface])
	for _, subset := range []struct {
		name  string
		files []*sourceFile
	}{
		{"every-daemon-module", fullFiles},
		{"default-daemon", defaultFiles},
		{"core", coreFiles},
		{"bgp-with-graceful-restart", mergeSubsetFiles(closures[bgp], closures[gr])},
		{"owner-without-grafts", closures[iface]},
	} {
		t.Run(subset.name, func(t *testing.T) {
			oracle, err := resolveTextOracle(subset.files)
			require.NoError(t, err)
			linked, err := configyang.Link(selectCompiledModules(compiled, oracleNames(oracle)))
			require.NoError(t, err)
			assertLinkedEqualsResolved(t, linked, oracle)
		})
	}
	t.Run("default-with-external-graft", func(t *testing.T) {
		assertExternalJoinEqualsResolve(t, defaultFiles, closures[iface], compiled)
	})
}

// daemonSubsetFiles selects registrations using the Go package graph that the
// generated plugin imports provide, and then adds each selected file's schema
// closure. An included submodule may have no Go package of its own.
func daemonSubsetFiles(t *testing.T, root string, snapshot *sourceSnapshot, tags string) []*sourceFile {
	t.Helper()
	modulePath, err := lepath.Module(root)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "go", "list", "-deps", "-tags", tags, "./internal/component/plugin/all")
	command.Dir = root
	output, err := command.CombinedOutput()
	require.NoError(t, err, "go list for %s\n%s", tags, output)
	packages := make(map[string]bool)
	for name := range strings.FieldsSeq(string(output)) {
		packages[name] = true
	}
	files := make(map[string]*sourceFile)
	for index := range snapshot.bootstrap {
		source := &snapshot.bootstrap[index]
		files[source.path] = source
	}
	for _, pkg := range snapshot.packages {
		if !packages[modulePath+"/"+relativeTo(root, pkg.path)] {
			continue
		}
		for index := range pkg.files {
			closure, err := snapshot.closure(&pkg.files[index])
			require.NoError(t, err)
			for _, file := range closure {
				files[file.path] = file
			}
		}
	}
	return sortedSubsetFiles(files)
}

func mergeSubsetFiles(groups ...[]*sourceFile) []*sourceFile {
	files := make(map[string]*sourceFile)
	for _, group := range groups {
		for _, file := range group {
			files[file.path] = file
		}
	}
	return sortedSubsetFiles(files)
}

func sortedSubsetFiles(files map[string]*sourceFile) []*sourceFile {
	result := make([]*sourceFile, 0, len(files))
	for _, file := range files {
		result = append(result, file)
	}
	slices.SortFunc(result, func(a, b *sourceFile) int { return strings.Compare(a.path, b.path) })
	return result
}

func selectCompiledModules(modules []*model.Module, names []string) []*model.Module {
	selected := make(map[string]bool, len(names))
	for _, name := range names {
		selected[name] = true
	}
	var subset []*model.Module
	for _, module := range modules {
		if selected[module.Name] {
			subset = append(subset, module)
		}
	}
	return subset
}

func assertExternalJoinEqualsResolve(t *testing.T, defaultFiles, ifaceFiles []*sourceFile, compiled []*model.Module) {
	t.Helper()
	const external = `module ze-compiled-equivalence-external {
		yang-version 1.1;
		namespace "urn:ze:test:compiled-equivalence:external";
		prefix ext;
		import ze-iface-conf { prefix iface; }
		augment "/iface:interface/iface:ethernet" {
			leaf ac5-interface-alias { type leafref { path "../iface:name"; } }
		}
	}`
	_, base, err := compileFiles(defaultFiles)
	require.NoError(t, err)
	declaration, err := compiler.ExternalModuleFromText("ac5-test", external)
	require.NoError(t, err)
	externalModules, err := compiler.CompileExternal(base, []configyang.ExternalModule{declaration})
	require.NoError(t, err)
	joined, err := configyang.Join(base, externalModules, configyang.NewValidatorRegistry())
	require.NoError(t, err)

	// Use the new declaration and its import closure to compile just the
	// candidate module. The existing modules come from the full emission.
	declaredFile := sourceFile{path: declaration.Plugin + "/" + declaration.Module + ".yang", text: external}
	loader := compiler.NewLoader()
	for _, file := range mergeSubsetFiles(ifaceFiles, []*sourceFile{&declaredFile}) {
		require.NoError(t, loader.AddModuleFromText(file.path, file.text))
	}
	emitted, _, err := loader.Compile()
	require.NoError(t, err)
	candidate := selectCompiledModules(emitted, []string{declaration.Module})
	require.Len(t, candidate, 1)
	linkSet := append(selectCompiledModules(compiled, base.ModuleNames()), candidate...)
	linked, err := configyang.Link(linkSet)
	require.NoError(t, err)
	oracle, err := resolveTextOracle(mergeSubsetFiles(defaultFiles, []*sourceFile{&declaredFile}))
	require.NoError(t, err)
	assertLinkedEqualsResolved(t, linked, oracle)
	assertLinkedEqualsResolved(t, joined, oracle)
}

// resolveTextOracle runs the whole-set oracle without using the emitter or linker.
// goyang drops every refine statement, so applyTextRefines applies them here,
// apart from the compiler's own step.
func resolveTextOracle(files []*sourceFile) (*gyang.Modules, error) {
	modules := gyang.NewModules()
	for _, source := range files {
		if err := modules.Parse(source.text, source.path); err != nil {
			return nil, err
		}
	}
	if err := errors.Join(modules.Process()...); err != nil {
		return nil, err
	}
	if err := applyTextRefines(modules); err != nil {
		return nil, err
	}
	return modules, nil
}

func oracleNames(modules *gyang.Modules) []string {
	names := make([]string, 0, len(modules.Modules))
	for name := range modules.Modules {
		if !strings.Contains(name, "@") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

type textSchemaOracle struct {
	t          *testing.T
	linked     *configyang.Resolved
	modules    *gyang.Modules
	extensions map[*gyang.Statement]*gyang.Module
}

func assertLinkedEqualsResolved(t *testing.T, linked *configyang.Resolved, resolved *gyang.Modules) {
	t.Helper()
	names := oracleNames(resolved)
	require.NotEmpty(t, names)
	require.Equal(t, names, linked.ModuleNames())
	oracle := &textSchemaOracle{t: t, linked: linked, modules: resolved}
	oracle.extensions = oracleExtensionSources(oracle.modules)
	for _, name := range names {
		module, present := linked.Module(name)
		require.True(t, present, "missing compiled module %s", name)
		declared := resolved.Modules[name]
		assert.Equal(t, declared.Namespace.Name, module.Namespace, "%s namespace", name)
		assert.Equal(t, declared.GetPrefix(), module.Prefix, "%s prefix", name)
		children := textChildren(t, gyang.ToEntry(declared))
		var data, rpcs, notifications []*gyang.Entry
		for _, child := range children {
			switch child.Node.Kind() {
			case "rpc":
				rpcs = append(rpcs, child)
			case "notification":
				notifications = append(notifications, child)
			default:
				data = append(data, child)
			}
		}
		oracle.compareChildren(data, module.Nodes, name)
		oracle.compareChildren(rpcs, module.RPCs, name+" RPCs")
		oracle.compareChildren(notifications, module.Notifications, name+" notifications")
	}
}

func textChildren(t *testing.T, entry *gyang.Entry) []*gyang.Entry {
	t.Helper()
	direct, unplaced := compiler.SchemaChildrenInDefinitionOrder(entry)
	require.Empty(t, unplaced, "%s has unplaced children", entry.Path())
	var children []*gyang.Entry
	for _, child := range direct {
		children = append(children, child.Entry)
	}
	if entry.RPC != nil {
		sections := []*gyang.Entry{entry.RPC.Input, entry.RPC.Output}
		// Sections created by a contribution follow the declarations.
		slices.SortStableFunc(sections, compareOperationSections)
		for _, section := range sections {
			if section != nil {
				children = append(children, section)
			}
		}
	}
	return children
}

func compareOperationSections(a, b *gyang.Entry) int {
	if a == nil || a.Node == nil {
		if b == nil || b.Node == nil {
			return 0
		}
		return 1
	}
	if b == nil || b.Node == nil {
		return -1
	}
	return compiler.StatementOrder(a.Node).Compare(compiler.StatementOrder(b.Node))
}

func (o *textSchemaOracle) compareChildren(want []*gyang.Entry, got []*model.Node, parent string) {
	t := o.t
	t.Helper()
	expected := make([]string, 0, len(want))
	for _, child := range want {
		expected = append(expected, child.Name)
	}
	actual := make([]string, 0, len(got))
	for _, child := range got {
		actual = append(actual, child.Name)
	}
	require.Equal(t, expected, actual, "%s child order", parent)
	for index, entry := range want {
		o.compareNode(entry, got[index])
	}
}

var compiledNodeKindText = [...]string{
	model.NodeContainer: "container", model.NodeList: "list", model.NodeLeaf: "leaf",
	model.NodeLeafList: "leaf-list", model.NodeChoice: "choice", model.NodeCase: "case",
	model.NodeRPC: "rpc", model.NodeAction: "action", model.NodeInput: "input",
	model.NodeOutput: "output", model.NodeNotification: "notification", model.NodeAnyData: "anydata",
	model.NodeAnyXML: "anyxml",
}

var textTriState = [...]model.TriState{
	gyang.TSUnset: model.Unspecified, gyang.TSFalse: model.False, gyang.TSTrue: model.True,
}

func (o *textSchemaOracle) compareNode(want *gyang.Entry, got *model.Node) {
	t := o.t
	t.Helper()
	at := want.Path()
	owner, err := want.InstantiatingModule()
	require.NoError(t, err, "%s namespace", at)
	assert.Equal(t, owner, got.Module, "%s instantiating module", at)
	wantKind := strings.ToLower(want.Kind.String())
	wantConfig := textTriState[want.Config]
	if want.Node != nil {
		wantKind = want.Node.Kind()
		if want.Node.Statement().Keyword != wantKind && want.IsCase() {
			wantConfig = model.Unspecified
		}
		origin := gyang.RootNode(want.Node)
		assert.Equal(t, textOwner(origin), got.Origin.Module, "%s source owner", at)
		assert.Equal(t, origin.Name, got.Origin.Source, "%s source module", at)
		assert.Equal(t, compiler.StatementOrder(want.Node), got.Order, "%s source position", at)
	}
	if want.IsLeafList() {
		wantKind = "leaf-list"
	}
	require.Less(t, int(got.Kind), len(compiledNodeKindText), "%s invalid compiled kind", at)
	assert.Equal(t, wantKind, compiledNodeKindText[got.Kind], "%s kind", at)
	assert.Equal(t, wantConfig, got.Config, "%s declared config", at)
	effective := model.True
	if want.ReadOnly() {
		effective = model.False
	}
	assert.Equal(t, effective, got.EffectiveConfig, "%s effective config", at)
	assert.Equal(t, textTriState[want.Mandatory], got.Mandatory, "%s mandatory", at)
	assert.Equal(t, len(want.Extra["presence"]) > 0, got.Presence, "%s presence", at)
	assert.Equal(t, want.Description, got.Description, "%s description", at)
	assert.Equal(t, want.Units, got.Units, "%s units", at)
	assert.True(t, slices.Equal(want.Default, got.Defaults), "%s defaults: %q != %q", at, want.Default, got.Defaults)
	assert.Equal(t, textExtraArguments(t, want, "when"), got.When, "%s when", at)
	assert.Equal(t, textExtraArguments(t, want, "must"), got.Must, "%s must", at)
	if want.ListAttr != nil {
		assert.Equal(t, &model.List{
			Key: want.Key, Unique: textExtraArguments(t, want, "unique"),
			MinElements: want.ListAttr.MinElements, MaxElements: want.ListAttr.MaxElements,
			OrderedByUser: want.ListAttr.OrderedByUser,
		}, got.List, "%s list attributes", at)
	} else {
		assert.Nil(t, got.List, "%s unexpected list attributes", at)
	}
	o.compareExtensions(want, got, at)
	o.compareType(want.Type, got.Type, want, owner, at)
	o.compareChildren(textChildren(t, want), got.Children, at)
	if got.Kind == model.NodeContainer || got.Kind == model.NodeList {
		var names []string
		unplaced := compiler.WalkDataChildrenInDefinitionOrder(want, func(name string, _ *gyang.Entry) {
			names = append(names, name)
		})
		require.Empty(t, unplaced, "%s has unplaced data children", at)
		assert.Equal(t, names, appendCompiledDataNames(nil, got.Children), "%s D-1 flattened child order", at)
	}
}

func appendCompiledDataNames(names []string, children []*model.Node) []string {
	for _, child := range children {
		if child.Kind == model.NodeChoice || child.Kind == model.NodeCase {
			names = appendCompiledDataNames(names, child.Children)
		} else {
			names = append(names, child.Name)
		}
	}
	return names
}

func textExtraArguments(t *testing.T, entry *gyang.Entry, keyword string) []string {
	t.Helper()
	var values []string
	for _, extra := range entry.Extra[keyword] {
		node, ok := extra.(gyang.Node)
		require.True(t, ok, "%s %s statement has type %T, want a YANG node", entry.Path(), keyword, extra)
		values = append(values, node.NName())
	}
	return values
}
