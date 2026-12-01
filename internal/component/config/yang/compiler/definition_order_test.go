// Design: docs/architecture/config/syntax.md -- Child order.

package compiler

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// TestSchemaChildrenInDefinitionOrder checks the unflattened declarations an
// emitter sees, including a shorthand case, inherited grouping declarations,
// and graft members with their own augment statement positions.
func TestSchemaChildrenInDefinitionOrder(t *testing.T) {
	const base = `module order-base {
		yang-version 1.1;
		namespace "urn:ze:test:order-base";
		prefix base;
		grouping boxed {
			container box {
				choice pick {
					leaf shorthand { type string; }
					case explicit { leaf ordinary { type string; } }
				}
			}
		}
		container holder {
			leaf first { type string; }
			uses boxed { augment "box" { leaf local { type string; } } }
			leaf last { type string; }
		}
	}`
	const graft = `module order-remote {
		yang-version 1.1;
		namespace "urn:ze:test:order-remote";
		prefix remote;
		import order-base { prefix base; }
		augment "/base:holder/base:box/base:pick" {
			case remote-case { leaf remote-leaf { type string; } }
		}
	}`
	loader := NewLoader()
	require.NoError(t, loader.AddModuleFromText("order-base.yang", base))
	require.NoError(t, loader.AddModuleFromText("order-remote.yang", graft))
	resolved, err := loader.resolveRaw()
	require.NoError(t, err)

	holder := resolved.getEntry("order-base").Dir["holder"]
	children, unplaced := SchemaChildrenInDefinitionOrder(holder)
	require.Empty(t, unplaced)
	require.Len(t, children, 3)
	assert.Equal(t, "first", children[0].Name)
	assert.Equal(t, "box", children[1].Name)
	assert.Equal(t, "last", children[2].Name)
	assert.Nil(t, children[1].Augment.Node)

	members, unplaced := SchemaChildrenInDefinitionOrder(children[1].Entry)
	require.Empty(t, unplaced)
	require.Len(t, members, 2)
	assert.True(t, members[0].Entry.IsChoice())
	assert.Nil(t, members[0].Augment.Node)
	assert.Equal(t, "local", members[1].Name)
	require.NotNil(t, members[1].Augment.Node)
	assert.Equal(t, "uses", members[1].Augment.Node.ParentNode().Kind())
	assert.Equal(t, model.OrderKey{
		Module: "order-base", Source: "order-base", Position: []int{4, 1, 0},
	}, members[1].Augment.Order)

	cases, unplaced := SchemaChildrenInDefinitionOrder(members[0].Entry)
	require.Empty(t, unplaced)
	require.Len(t, cases, 3)
	assert.Equal(t, "shorthand", cases[0].Name)
	assert.Equal(t, "explicit", cases[1].Name)
	assert.Equal(t, "remote-case", cases[2].Name)
	assert.True(t, cases[0].Entry.IsCase())
	assert.Equal(t, "leaf", cases[0].Statement.Keyword)
	assert.Nil(t, cases[1].Augment.Node)
	require.NotNil(t, cases[2].Augment.Node)
	assert.Equal(t, "module", cases[2].Augment.Node.ParentNode().Kind())
	assert.Equal(t, model.OrderKey{
		Module: "order-remote", Source: "order-remote", Position: []int{4},
	}, cases[2].Augment.Order)

	shorthand, unplaced := SchemaChildrenInDefinitionOrder(cases[0].Entry)
	require.Empty(t, unplaced)
	require.Len(t, shorthand, 1)
	assert.True(t, shorthand[0].Entry.IsLeaf())
	assert.Same(t, cases[0].Statement, shorthand[0].Statement)
}

// TestSchemaChildrenOfImplicitInput checks a graft that creates its target
// operation section. There is no declaration statement to order children by.
func TestSchemaChildrenOfImplicitInput(t *testing.T) {
	const text = `module order-operation {
		yang-version 1.1;
		namespace "urn:ze:test:order-operation";
		prefix op;
		rpc call { output { leaf result { type string; } } }
		augment "/op:call/op:input" { leaf argument { type string; } }
	}`
	loader := NewLoader()
	require.NoError(t, loader.AddModuleFromText("order-operation.yang", text))
	resolved, err := loader.resolveRaw()
	require.NoError(t, err)

	input := resolved.getEntry("order-operation").Dir["call"].RPC.Input
	require.NotNil(t, input)
	assert.Nil(t, input.Node)
	children, unplaced := SchemaChildrenInDefinitionOrder(input)
	require.Empty(t, unplaced)
	require.Len(t, children, 1)
	assert.Equal(t, "argument", children[0].Name)
	assert.NotNil(t, children[0].Augment.Node)
}
