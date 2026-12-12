// Design: docs/architecture/config/yang-config-design.md -- Leaf-List Editing Semantics.
// Related: tree.go -- empty lists and the active member view.

package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/policygroup"
)

func init() {
	yang.RegisterContextReferenceSource("fixture-nonempty", func(_ map[string]any, at []string, _ yang.ReferenceContext) yang.ReferenceAnswer {
		return yang.ReferenceAnswer{
			EmptyList: policygroup.EmptyListError(strings.Join(at, " ")),
			Check: func(value string) error {
				if strings.TrimSpace(value) == "" {
					return errors.New("blank token")
				}
				return nil
			},
		}
	})
}

func emptyListFixture(t *testing.T) (*Schema, *yang.Validator) {
	t.Helper()
	resolved, err := JoinExternalModules([]yang.ExternalModule{{
		Plugin: "acme", Module: "acme-empty-conf", Namespace: "urn:acme:empty",
		Text: `module acme-empty-conf {
			namespace "urn:acme:empty";
			prefix acme;
			import ze-extensions { prefix ze; }
			typedef member { type string; ze:reference "fixture-nonempty"; }
			container acme-empty {
				leaf-list plain { type member; }
				leaf-list bracket { type member; ze:syntax "bracket"; }
				leaf-list other { type string; }
				list site { key name; leaf name { type string; } leaf-list allowed { type member; } }
			}
		}`,
	}})
	require.NoError(t, err)
	schema, err := SchemaOf(resolved)
	require.NoError(t, err)
	return schema, yang.NewValidator(resolved)
}

// VALIDATES: an inline entry can give its last child an empty list.
// PREVENTS: treating the brackets as an omitted optional child.
func TestEmptyListInlineEntry(t *testing.T) {
	schema, validator := emptyListFixture(t)
	tree, err := NewParser(schema).Parse("acme-empty { site west [ ]; site east { } }")
	require.NoError(t, err)
	refusals := validator.ValidateReferences(tree.ToMap())
	require.Len(t, refusals, 1)
	assert.Contains(t, refusals[0].Message, "acme-empty site west allowed is an empty list")
}

// VALIDATES: draft replacements survive save and reload without becoming deletes.
// PREVENTS: an empty metadata value removing the entire leaf on replay.
func TestEmptyListDraft(t *testing.T) {
	schema, validator := emptyListFixture(t)
	for _, line := range []string{"replace-members acme-empty plain [ ]", "set acme-empty bracket [ ]", "set acme-empty plain [ ]"} {
		tree, meta, err := NewSetParser(schema).ParseWithMeta("#user @source " + line + "\n")
		require.NoError(t, err)
		saved := SerializeSetWithMeta(tree, meta, schema)
		assert.Contains(t, saved, "#user @source ", line)
		restored, authors, err := NewSetParser(schema).ParseWithMeta(saved)
		require.NoError(t, err)
		require.Len(t, validator.ValidateReferences(restored.ToMap()), 1)
		names := restored.GetContainer("acme-empty").MultiValueNames()
		require.Len(t, names, 1)
		owner := authors.GetContainer("acme-empty")
		require.NotNil(t, owner)
		entry, ok := owner.GetEntry(names[0])
		require.True(t, ok)
		assert.Equal(t, EmptyLeafList, entry.Value)
	}
}

// VALIDATES: an explicitly empty leaf reaches annotated output too.
// PREVENTS: hiding a refused setting from the operator inspecting the draft.
func TestEmptyListViews(t *testing.T) {
	schema, _ := emptyListFixture(t)
	tree, err := NewParser(schema).Parse("acme-empty { plain [ ]; }")
	require.NoError(t, err)
	meta := NewMetaTree()
	columns := ShowColumns{Author: true}
	assert.Contains(t, SerializeBlame(tree, meta, schema), "plain [")
	assert.Contains(t, FormFile.SerializeAnnotatedTree(tree, meta, schema, columns), "plain [")
	assert.Contains(t, SerializeAnnotatedSet(tree, meta, schema, columns), "plain [")
}

// VALIDATES: a quoted empty token stays a member through draft metadata.
// PREVENTS: a malformed member replaying as an instruction to delete its leaf.
func TestEmptyListBlankDraftValue(t *testing.T) {
	schema, validator := emptyListFixture(t)
	tree, meta, err := NewSetParser(schema).ParseWithMeta(`#user @source set acme-empty plain [ "" ]`)
	require.NoError(t, err)
	saved := SerializeSetWithMeta(tree, meta, schema)
	restored, authors, err := NewSetParser(schema).ParseWithMeta(saved)
	require.NoError(t, err)
	refusals := validator.ValidateReferences(restored.ToMap())
	require.Len(t, refusals, 1)
	assert.Contains(t, refusals[0].Message, "blank token")
	owner := authors.GetContainer("acme-empty")
	require.NotNil(t, owner)
	entry, ok := owner.GetEntry("plain")
	require.True(t, ok)
	assert.Equal(t, `""`, entry.Value)
}

// VALIDATES: a list member written as an inline argument behaves as one in a file.
// PREVENTS: storing the argument as a scalar with no member to delete.
func TestEmptyListInlineArgument(t *testing.T) {
	schema, _ := emptyListFixture(t)
	target, err := ParseInlineArgs(schema.Get("acme-empty"), []string{"plain", "one"})
	require.NoError(t, err)
	require.True(t, target.RemoveMultiValueMember("plain", "one"))
	assert.Equal(t, map[string]any{"plain": []string{}}, target.ToMap())
}

// VALIDATES: both file formats keep an explicit empty list for the reference walk.
// PREVENTS: saving and restoring a refused list as an absent restriction.
func TestEmptyListKeptAndRefused(t *testing.T) {
	schema, validator := emptyListFixture(t)
	for _, name := range []string{"plain", "bracket"} {
		t.Run(name, func(t *testing.T) {
			tree, err := NewParser(schema).Parse("acme-empty { " + name + " [ ]; }")
			require.NoError(t, err)
			want := map[string]any{"acme-empty": map[string]any{name: []string{}}}
			require.Equal(t, want, tree.ToMap())
			refusals := validator.ValidateReferences(tree.ToMap())
			require.Len(t, refusals, 1)
			assert.Contains(t, refusals[0].Message, "acme-empty "+name+" is an empty list")
			set, err := NewSetParser(schema).Parse(SerializeSet(tree, schema))
			require.NoError(t, err)
			assert.Equal(t, want, set.ToMap())
			file, err := NewParser(schema).Parse(Serialize(tree, schema))
			require.NoError(t, err)
			assert.Equal(t, want, file.ToMap())
			restored, err := TreeFromPluginMap(tree.ToRunningMap())
			require.NoError(t, err)
			assert.Equal(t, want, restored.ToMap())
		})
	}
}

// VALIDATES: deleting a member and deleting its leaf have distinct results.
// PREVENTS: dropping the restriction on a member edit or keeping it on explicit removal.
func TestDeleteLastMemberKeepsEmptyList(t *testing.T) {
	schema, validator := emptyListFixture(t)
	tree, err := NewParser(schema).Parse("acme-empty { plain [ one ]; }")
	require.NoError(t, err)
	candidate := tree.Clone()
	target := candidate.GetContainer("acme-empty")
	require.True(t, target.RemoveMultiValueMember("plain", "one"))
	assert.Len(t, validator.ValidateReferences(candidate.ToMap()), 1)
	target.Delete("plain")
	assert.NotContains(t, target.ToMap(), "plain")
	assert.Empty(t, validator.ValidateReferences(candidate.ToMap()))
	replay, err := NewSetParser(schema).Parse("set acme-empty plain one\ndelete acme-empty plain one\n")
	require.NoError(t, err)
	assert.Len(t, validator.ValidateReferences(replay.ToMap()), 1)
}

// VALIDATES: an ordinary list still disappears when emptied.
// PREVENTS: applying a source's refusal to unrelated leaves.
func TestOtherLeafListEmptyUnchanged(t *testing.T) {
	schema, _ := emptyListFixture(t)
	tree, err := NewParser(schema).Parse("acme-empty { other [ ]; }")
	require.NoError(t, err)
	target := tree.GetContainer("acme-empty")
	assert.NotContains(t, target.ToMap(), "other")
	target.AddMultiValueMember("other", "one")
	require.True(t, target.RemoveMultiValueMember("other", "one"))
	assert.NotContains(t, target.ToMap(), "other")
}

// VALIDATES: a quoted blank reaches the source as one invalid member.
// PREVENTS: treating one malformed token as no tokens.
func TestBlankLeafListToken(t *testing.T) {
	schema, validator := emptyListFixture(t)
	for _, token := range []string{"", "  "} {
		tree, err := NewParser(schema).Parse(`acme-empty { plain [ "` + token + `" ]; }`)
		require.NoError(t, err)
		assert.Equal(t, []string{token}, tree.GetContainer("acme-empty").GetSlice("plain"))
		refusals := validator.ValidateReferences(tree.ToMap())
		require.Len(t, refusals, 1)
		assert.Contains(t, refusals[0].Message, "blank token")
	}
}
