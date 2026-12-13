// Design: docs/architecture/config/yang-config-design.md -- Leaf-List Editing Semantics.
// Related: editor_leaflist.go -- whole assignments and member edits.

package cli

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/component/policy" // Register the address-member source and group schema.
)

func editorAddressSchema(t *testing.T) (*config.Schema, *yang.Validator) {
	t.Helper()
	resolved, err := config.JoinExternalModules([]yang.ExternalModule{{
		Plugin: "acme", Module: "acme-address-conf", Namespace: "urn:acme:address",
		Text: `module acme-address-conf {
			namespace "urn:acme:address";
			prefix acme;
			import ze-types { prefix zt; }
			import ze-policy-conf { prefix policy; }
			import ze-extensions { prefix ze; }
			leaf-list prefixes { type zt:address; }
			container acme-access {
				leaf-list plain { type policy:address-member; }
				leaf-list bracket { type policy:address-member; ze:syntax "bracket"; }
			}
		}`,
	}})
	require.NoError(t, err)
	schema, err := config.SchemaOf(resolved)
	require.NoError(t, err)
	return schema, yang.NewValidator(resolved)
}

// VALIDATES: deleting a list and adding one member replaces the committed list.
// PREVENTS: an old prefix returning on replay and changing the inverted group.
func TestSessionDeleteThenAddCIDR(t *testing.T) {
	t.Run("committed", func(t *testing.T) { checkDeleteThenAddCIDR(t, false) })
	t.Run("saved member", func(t *testing.T) { checkDeleteThenAddCIDR(t, true) })
}

func checkDeleteThenAddCIDR(t *testing.T, saved bool) {
	t.Helper()
	ed, path := newLeafListSessionEditor(t, validBGPConfig+`
policy { address-group noc { cidr [ 0.0.0.0/1 128.0.0.0/1 ]; invert yes; } }
`)
	group := []string{"policy", "address-group", "noc"}
	if saved {
		require.NoError(t, ed.SetValue(group, "cidr", "2001:db8::/32"))
		require.NoError(t, ed.SaveDraft())
	}
	require.NoError(t, ed.DeleteByPath([]string{"policy", "address-group", "noc", "cidr"}))
	require.NoError(t, ed.SetValue(group, "cidr", "0.0.0.0/1"))
	require.Equal(t, []string{"0.0.0.0/1"}, ed.WalkPath(group).GetSlice("cidr"))
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	data, err := ed.store.ReadFile(path)
	require.NoError(t, err)
	tree, _, err := config.NewSetParser(ed.schema).ParseWithMeta(stripSchemaStamp(string(data)))
	require.NoError(t, err)
	require.Equal(t, []string{"0.0.0.0/1"}, walkPath(tree, ed.schema, group).GetSlice("cidr"))
}

// VALIDATES: a group may lose its final member and remain defined.
// PREVENTS: treating a group's own cidr as a consumer restriction.
func TestSessionDeleteLastCIDR(t *testing.T) {
	ed, _ := newLeafListSessionEditor(t, validBGPConfig+`
policy { address-group noc { cidr [ 192.0.2.0/24 ]; } }
`)
	require.NoError(t, ed.DeleteByPath([]string{"policy", "address-group", "noc", "cidr", "192.0.2.0/24"}))
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	group := ed.WalkPath([]string{"policy", "address-group", "noc"})
	require.NotNil(t, group)
	require.Empty(t, group.GetSlice("cidr"))
}

// VALIDATES: only whole-leaf deletion removes the restriction.
// PREVENTS: replay of a last-member edit as a request for unrestricted access.
func TestEditorEmptyAddressList(t *testing.T) {
	schema, validator := editorAddressSchema(t)
	path := []string{"acme-access"}
	for _, key := range []string{"plain", "bracket"} {
		for _, action := range []string{"delete member", "replace empty", "quoted blank", "direct blank"} {
			t.Run(key+"/"+action, func(t *testing.T) {
				ed, _ := newLeafListSessionEditor(t, validBGPConfig)
				ed.schema = schema
				require.NoError(t, ed.SetValue(path, key, "192.0.2.0/24"))
				switch action {
				case "delete member":
					require.NoError(t, ed.DeleteByPath([]string{"acme-access", key, "192.0.2.0/24"}))
				case "replace empty":
					require.NoError(t, ed.setWholeLeafList(path, key, nil))
				case "quoted blank":
					require.NoError(t, ed.setWholeLeafList(path, key, []string{""}))
				case "direct blank":
					require.NoError(t, ed.DeleteByPath([]string{"acme-access", key}))
					if key == "plain" {
						require.NoError(t, ed.SetValue(path, key, ""))
					} else {
						require.NoError(t, ed.SetValue(path, key, `[ "" ]`))
					}
				}
				check := func() {
					t.Helper()
					target := ed.WalkPath(path)
					require.NotNil(t, target)
					issues := validator.ValidateReferences(ed.tree.ToMap())
					require.Len(t, issues, 1)
					if action == "quoted blank" || action == "direct blank" {
						require.Equal(t, []string{""}, target.GetSlice(key))
						require.NotContains(t, issues[0].Message, "is an empty list")
						return
					}
					require.Equal(t, []string{}, target.GetSlice(key))
					require.Contains(t, issues[0].Message, key+" is an empty list")
				}
				check()
				require.NoError(t, ed.SaveDraft())
				require.True(t, ed.LoadDraft())
				check()
				ed.SetPreCommitValidate(func(candidate string) error {
					tree, err := config.NewParser(schema).Parse(candidate)
					if err != nil {
						return err
					}
					if issues := validator.ValidateReferences(tree.ToMap()); len(issues) != 0 {
						return &issues[0]
					}
					return nil
				})
				_, err := ed.CommitSession()
				require.Error(t, err)
				require.NoError(t, ed.DeleteByPath([]string{"acme-access", key}))
				require.Empty(t, validator.ValidateReferences(ed.tree.ToMap()))
				require.Nil(t, ed.WalkPath(path).GetMultiValuesState(key))
				result, err := ed.CommitSession()
				require.NoError(t, err)
				require.Empty(t, result.Conflicts)
			})
		}
	}
}

// VALIDATES: loads distinguish an explicit empty restriction from an absent one.
// PREVENTS: a zero-length member comparison hiding the only change.
func TestEditorEmptyAddressListLoad(t *testing.T) {
	schema, validator := editorAddressSchema(t)
	path := []string{"acme-access"}
	for _, key := range []string{"plain", "bracket"} {
		t.Run(key, func(t *testing.T) {
			ed := &Editor{tree: config.NewTree(), schema: schema, treeValid: true}
			loaded, err := ed.ParseLoad(key+" [ ];", path)
			require.NoError(t, err)
			require.NoError(t, ed.LoadMerge(path, loaded))
			require.Len(t, validator.ValidateReferences(ed.tree.ToMap()), 1)

			require.NoError(t, ed.SetValue(path, key, "192.0.2.0/24"))
			require.NoError(t, ed.LoadMerge(path, loaded))
			require.Equal(t, []string{"192.0.2.0/24"}, ed.WalkPath(path).GetSlice(key))
			require.NoError(t, ed.LoadReplace(path, loaded))
			require.Len(t, validator.ValidateReferences(ed.tree.ToMap()), 1)
			require.NoError(t, ed.LoadReplace(path, config.NewTree()))
			require.Empty(t, validator.ValidateReferences(ed.tree.ToMap()))
		})
	}
}
