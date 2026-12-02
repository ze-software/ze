// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: emit.go -- declaration and contribution extraction.

package compiler

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

const emitFixtureBase = `module emit-schema-base-conf {
	yang-version 1.1;
	namespace "urn:ze:test:emit-schema-base";
	prefix base;
	import emit-schema-library { prefix art; revision-date 2025-01-01; }
	include emit-schema-part;
	container settings {
		presence "Enable settings.";
		leaf before { type string; }
		uses art:shared {
			art:tag "use scope";
			augment "service" { leaf local { type boolean; } }
		}
		choice pick {
			leaf shorthand { type string; }
			case explicit { leaf other { type string; } }
		}
		leaf after { type string; }
	}
	rpc show {
		input {
			list item {
				key "id";
				unique "alias";
				min-elements 0;
				max-elements 4;
				ordered-by user;
				leaf id { type string; }
				leaf alias { type string; }
			}
		}
		output { leaf status { type string; } }
	}
	notification changed { anydata details; }
}`

const emitFixturePart = `submodule emit-schema-part {
	yang-version 1.1;
	belongs-to emit-schema-base-conf { prefix base; }
	import emit-schema-library { prefix lib; }
	identity custom { base lib:mode; }
	leaf sub-value { type string; }
}`

const emitFixtureLibrary = `module emit-schema-library {
	yang-version 1.1;
	namespace "urn:ze:test:emit-schema-library";
	prefix library;
	revision 2025-01-01;
	extension tag { argument label; }
	identity mode;
	grouping shared {
		container service {
			leaf name { type string; library:tag "declaration scope"; }
			leaf copy { type leafref { path "../name"; } }
		}
	}
}`

const emitFixtureGraft = `module emit-schema-graft {
	yang-version 1.1;
	namespace "urn:ze:test:emit-schema-graft";
	prefix remote;
	import emit-schema-base-conf { prefix base; }
	augment "/base:settings/base:service" {
		container remote {
			leaf target { type leafref { path "/base:settings/base:service/base:name"; } }
		}
	}
	augment "/base:settings/base:service/remote:remote" {
		leaf status { type leafref { path "../target"; } }
	}
}`

// TestEmitSchemaDeclarations checks the declaration order, source provenance,
// and cross-module augment separation of the ordinary compiled schema.
// PREVENTS: a graft being applied twice, a grouping losing instantiation
// context, or a copied extension being resolved in the child's prefix scope.
func TestEmitSchemaDeclarations(t *testing.T) {
	modules := emitSchemaFixture(t)
	require.Len(t, modules, 3)
	base, graft, library := modules[0], modules[1], modules[2]
	require.Equal(t, "emit-schema-base-conf", base.Name)
	require.Equal(t, "emit-schema-graft", graft.Name)
	require.Equal(t, "emit-schema-library", library.Name)
	assert.Equal(t, "urn:ze:test:emit-schema-base", base.Namespace)
	assert.Equal(t, "base", base.Prefix)
	require.Len(t, base.Sources, 2)
	assert.Equal(t, model.Source{Prefix: "base", Name: base.Name, File: "base.yang", Text: emitFixtureBase}, base.Sources[0])
	assert.Equal(t, model.Source{Prefix: "base", Name: "emit-schema-part", File: "part.yang", Text: emitFixturePart}, base.Sources[1])
	assert.Equal(t, []model.Import{
		{Source: base.Name, Module: library.Name, Prefix: "art", Revision: "2025-01-01"},
		{Source: "emit-schema-part", Module: library.Name, Prefix: "lib", Revision: "2025-01-01"},
	}, base.Imports)
	require.Len(t, base.Identities, 1)
	assert.Equal(t, "emit-schema-part", base.Identities[0].Origin.Source)
	assert.Equal(t, []model.QualifiedName{{Module: library.Name, Local: "mode"}}, base.Identities[0].Bases)

	require.Equal(t, []string{"sub-value", "settings"}, emittedNodeNames(base.Nodes))
	settings := base.Nodes[1]
	assert.True(t, settings.Presence)
	require.Equal(t, []string{"before", "service", "pick", "after"}, emittedNodeNames(settings.Children))
	service, pick := settings.Children[1], settings.Children[2]
	assert.Equal(t, library.Name, service.Origin.Module)
	assert.Equal(t, base.Name, service.Module)
	require.Len(t, service.Extensions, 1)
	assert.Equal(t, base.Name, service.Extensions[0].Origin.Module)
	assert.Equal(t, model.QualifiedName{Module: library.Name, Local: "tag"}, service.Extensions[0].Name)
	require.Equal(t, []string{"name", "copy", "local"}, emittedNodeNames(service.Children))
	copyRef := service.Children[1].Type.Leafref
	require.NotNil(t, copyRef)
	assert.Equal(t, base.Name, copyRef.Steps[0].Name.Name.Module)
	require.Equal(t, []string{"shorthand", "explicit"}, emittedNodeNames(pick.Children))
	assert.Equal(t, model.NodeCase, pick.Children[0].Kind)
	assert.Equal(t, model.NodeLeaf, pick.Children[0].Children[0].Kind)

	require.Len(t, base.RPCs, 1)
	assert.Equal(t, []string{"input", "output"}, emittedNodeNames(base.RPCs[0].Children))
	assert.Equal(t, model.False, base.RPCs[0].Children[1].EffectiveConfig)
	items := base.RPCs[0].Children[0].Children[0]
	assert.Equal(t, &model.List{Key: "id", Unique: []string{"alias"}, MaxElements: 4, OrderedByUser: true}, items.List)
	assert.NotZero(t, items.Declared&model.PropertyMinElements)
	require.Len(t, base.Notifications, 1)
	assert.Equal(t, model.NodeAnyData, base.Notifications[0].Children[0].Kind)

	require.Len(t, library.Groupings, 1)
	virtual := library.Groupings[0].Nodes[0].Children[1].Type.Leafref
	require.NotNil(t, virtual)
	assert.Empty(t, virtual.Steps[0].Name.Name.Module)

	require.Empty(t, base.Grafts)
	require.Len(t, graft.Grafts, 2)
	assert.Equal(t, []model.QualifiedName{{Module: base.Name, Local: "settings"}, {Module: base.Name, Local: "service"}},
		graft.Grafts[0].Target)
	assert.Equal(t, model.QualifiedName{Module: graft.Name, Local: "remote"}, graft.Grafts[1].Target[2])
	require.Len(t, graft.Grafts[0].Nodes, 1)
	incoming := graft.Grafts[0].Nodes[0]
	require.Equal(t, []string{"target"}, emittedNodeNames(incoming.Children))
	absolute := incoming.Children[0].Type.Leafref
	require.NotNil(t, absolute)
	assert.True(t, absolute.Absolute)
	assert.Equal(t, base.Name, absolute.Steps[len(absolute.Steps)-1].Name.Name.Module)

	linked, err := configyang.Link(modules)
	require.NoError(t, err)
	linkedBase, present := linked.Module(base.Name)
	require.True(t, present)
	linkedService := linkedBase.Nodes[1].Children[1]
	require.Equal(t, []string{"name", "copy", "local", "remote"}, emittedNodeNames(linkedService.Children))
	assert.Equal(t, []string{"target", "status"}, emittedNodeNames(linkedService.Children[3].Children))
}

// TestEmitImplicitOperationGraft checks that a graft-induced input is absent
// from the owning declaration and only the graft records its qualified path.
func TestEmitImplicitOperationGraft(t *testing.T) {
	const base = `module emit-op {
		yang-version 1.1;
		namespace "urn:ze:test:emit-op";
		prefix op;
		rpc call { output { leaf result { type string; } } }
		rpc probe { output { leaf result { type string; } } }
	}`
	const graft = `module emit-op-graft {
		yang-version 1.1;
		namespace "urn:ze:test:emit-op-graft";
		prefix add;
		import emit-op { prefix op; }
		grouping empty {}
		augment "/op:call/op:input" { leaf argument { type string; } }
		augment "/op:probe/op:input" { uses empty; }
	}`
	loader := NewLoader()
	require.NoError(t, loader.AddModuleFromText("rpc.yang", base))
	require.NoError(t, loader.AddModuleFromText("graft.yang", graft))
	resolved, err := loader.resolveRaw()
	require.NoError(t, err)
	require.NotNil(t, resolved.getEntry("emit-op").Dir["call"].RPC.Input)
	require.NotNil(t, resolved.getEntry("emit-op").Dir["probe"].RPC.Input)

	modules, err := emitRaw(resolved)
	require.NoError(t, err)
	require.Len(t, modules, 2)
	require.Len(t, modules[0].RPCs, 2)
	assert.Equal(t, []string{"output"}, emittedNodeNames(modules[0].RPCs[0].Children))
	assert.Equal(t, []string{"output"}, emittedNodeNames(modules[0].RPCs[1].Children))
	require.Len(t, modules[1].Grafts, 2)
	contribution := modules[1].Grafts[0]
	assert.Equal(t, []model.QualifiedName{{Module: "emit-op", Local: "call"}, {Module: "emit-op", Local: "input"}},
		contribution.Target)
	assert.Equal(t, []string{"argument"}, emittedNodeNames(contribution.Nodes))
	require.Empty(t, modules[1].Grafts[1].Nodes)

	linked, err := configyang.Link(modules)
	require.NoError(t, err)
	linkedOwner, present := linked.Module("emit-op")
	require.True(t, present)
	for _, rpc := range linkedOwner.RPCs {
		require.Equal(t, []string{"output", "input"}, emittedNodeNames(rpc.Children))
		assert.Equal(t, model.NodeInput, rpc.Children[1].Kind)
	}
	assert.Equal(t, []string{"argument"}, emittedNodeNames(linkedOwner.RPCs[0].Children[1].Children))
	assert.Empty(t, linkedOwner.RPCs[1].Children[1].Children)
}

// TestEmitModuleMetadataReadsIncludedSubmodules proves that augment and rpc
// statements declared inside included submodules set DeclaresAugment and
// DeclaresRPC on the owning module so it is not classified as idle.
//
// VALIDATES: emitModuleMetadata inspects the full include closure.
// PREVENTS: a module whose augments or RPCs live in a submodule being flagged
// by IdleModuleNames.
func TestEmitModuleMetadataReadsIncludedSubmodules(t *testing.T) {
	const host = `module sub-meta-host-conf {
		yang-version 1.1;
		namespace "urn:ze:test:sub-meta-host";
		prefix host;
		container root { leaf existing { type string; } }
	}`
	const augMain = `module sub-meta-aug {
		yang-version 1.1;
		namespace "urn:ze:test:sub-meta-aug";
		prefix smaug;
		include sub-meta-aug-part;
	}`
	const augSub = `submodule sub-meta-aug-part {
		yang-version 1.1;
		belongs-to sub-meta-aug { prefix smaug; }
		import sub-meta-host-conf { prefix host; }
		augment "/host:root" { leaf extra { type string; } }
	}`
	const rpcMain = `module sub-meta-rpc {
		yang-version 1.1;
		namespace "urn:ze:test:sub-meta-rpc";
		prefix smrpc;
		include sub-meta-rpc-part;
	}`
	const rpcSub = `submodule sub-meta-rpc-part {
		yang-version 1.1;
		belongs-to sub-meta-rpc { prefix smrpc; }
		rpc ping { output { leaf ok { type boolean; } } }
	}`

	loader := NewLoader()
	require.NoError(t, loader.AddModuleFromText("host.yang", host))
	require.NoError(t, loader.AddModuleFromText("aug.yang", augMain))
	require.NoError(t, loader.AddModuleFromText("aug-part.yang", augSub))
	require.NoError(t, loader.AddModuleFromText("rpc.yang", rpcMain))
	require.NoError(t, loader.AddModuleFromText("rpc-part.yang", rpcSub))
	modules, _, err := loader.Compile()
	require.NoError(t, err)

	linked, err := configyang.Link(modules)
	require.NoError(t, err)

	augMod, found := linked.Module("sub-meta-aug")
	require.True(t, found)
	assert.True(t, augMod.HasBody)
	assert.True(t, augMod.DeclaresAugment)
	assert.False(t, augMod.DeclaresRPC)

	rpcMod, found := linked.Module("sub-meta-rpc")
	require.True(t, found)
	assert.True(t, rpcMod.HasBody)
	assert.False(t, rpcMod.DeclaresAugment)
	assert.True(t, rpcMod.DeclaresRPC)

	assert.Empty(t, configyang.IdleModuleNames(linked))
	assert.Empty(t, configyang.EmptyModuleNames(linked))
}

func emitSchemaFixture(t *testing.T) []*model.Module {
	t.Helper()
	loader := NewLoader()
	require.NoError(t, loader.AddModuleFromText("graft.yang", emitFixtureGraft))
	require.NoError(t, loader.AddModuleFromText("part.yang", emitFixturePart))
	require.NoError(t, loader.AddModuleFromText("base.yang", emitFixtureBase))
	require.NoError(t, loader.AddModuleFromText("library.yang", emitFixtureLibrary))
	resolved, err := loader.resolveRaw()
	require.NoError(t, err)
	modules, err := emitRaw(resolved)
	require.NoError(t, err)
	return modules
}

func emittedNodeNames(nodes []*model.Node) []string {
	names := make([]string, 0, len(nodes))
	for _, node := range nodes {
		names = append(names, node.Name)
	}
	return names
}
