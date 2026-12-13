// Design: docs/architecture/config/yang-config-design.md -- Value Typing.
// Related: editor_commands.go, editor.go -- list entry writes and navigation.

package cli

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
)

const (
	addressKeyList   = "acme-endpoint"
	addressKeyHost   = "192.0.2.7"
	addressKeyStored = addressKeyHost + "/32"
)

func addressKeyModel(t *testing.T, user string) *Model {
	t.Helper()
	resolved, err := config.JoinExternalModules([]yang.ExternalModule{{
		Plugin: "acme", Module: "acme-endpoint-conf", Namespace: "urn:acme:endpoint",
		Text: `module acme-endpoint-conf {
			namespace "urn:acme:endpoint";
			prefix acme;
			import ze-policy-conf { prefix policy; }
			list acme-endpoint {
				key "address";
				leaf address { type policy:address-member; }
				leaf label { type string; }
			}
		}`,
	}})
	require.NoError(t, err)
	schema, err := config.SchemaOf(resolved)
	require.NoError(t, err)
	m, _, _ := newCommitGrammarModel(t, user)
	m.editor.schema = schema
	m.completer = &Completer{schema: resolved}
	m.validator = &ConfigValidator{schema: schema, yangValidator: yang.NewValidator(resolved)}
	return m
}

// VALIDATES: AC-23, both host spellings reach one entry through every verb.
// PREVENTS: a successful command creating or toggling a shadow entry.
func TestListKeyVerbsReachNormalisedEntry(t *testing.T) {
	for _, user := range []string{"", "alice"} {
		for _, key := range []string{addressKeyHost, addressKeyStored} {
			t.Run(user+"/"+key, func(t *testing.T) {
				m := addressKeyModel(t, user)
				path := addressKeyList + " " + key
				run := func(line string) {
					t.Helper()
					*m = enterLine(t, *m, line)
					require.NoError(t, m.err, line)
				}
				check := func(label string, inactive bool) {
					t.Helper()
					entries := m.editor.tree.GetList(addressKeyList)
					require.Len(t, entries, 1)
					entry := entries[addressKeyStored]
					require.NotNil(t, entry)
					got, ok := entry.Get("label")
					require.True(t, ok)
					require.Equal(t, label, got)
					require.Equal(t, inactive, entry.IsInactive())
				}

				run("set " + addressKeyList + " " + addressKeyHost + " label original")
				check("original", false)
				run("edit " + path)
				require.Same(t, m.editor.tree.GetList(addressKeyList)[addressKeyStored], m.editor.WalkPath(m.contextPath))
				run("set label edited")
				check("edited", false)
				run("top")
				run("deactivate " + path)
				check("edited", true)
				run("activate " + path)
				check("edited", false)
				run("delete " + path)
				require.Empty(t, m.editor.tree.GetList(addressKeyList))
			})
		}
	}
}

// VALIDATES: AC-17, files and set commands preserve child values while the
// reference walk checks the actual map keys and prints actionable repairs.
// PREVENTS: accepting none or an unknown group, or losing settings by deleting
// an entry whose host bits need correcting even under a covering prefix.
func TestAddressGroupKeyedList(t *testing.T) {
	for _, mode := range []string{"file", "set"} {
		t.Run(mode, func(t *testing.T) {
			m := addressKeyModel(t, "")
			if mode == "file" {
				tree, err := config.NewParser(m.editor.schema).Parse(`
					policy { address-group noc { cidr [ 203.0.113.0/24 ]; } }
					acme-endpoint 192.0.2.7 { label host; }
					acme-endpoint 10.0.0.0/8 { label cover; }
					acme-endpoint 10.0.0.1/24 { label bits; }
					acme-endpoint @noc { label known; }
					acme-endpoint @nco { label typo; }
					acme-endpoint none { label nobody; }
				`)
				require.NoError(t, err)
				m.editor.tree = tree
			} else {
				for _, line := range []string{
					"set policy address-group noc cidr 203.0.113.0/24",
					"set acme-endpoint 192.0.2.7 label host",
					"set acme-endpoint 10.0.0.0/8 label cover",
					"set acme-endpoint 10.0.0.1/24 label bits",
					"set acme-endpoint @noc label known",
					"set acme-endpoint @nco label typo",
					"set acme-endpoint none label nobody",
				} {
					_, err := m.dispatchCommand(line)
					require.NoError(t, err, line)
				}
			}
			entries := m.editor.tree.GetList(addressKeyList)
			require.Len(t, entries, 6)
			for key, label := range map[string]string{
				addressKeyStored: "host", "10.0.0.0/8": "cover", "10.0.0.1/24": "bits",
				"@noc": "known", "@nco": "typo", "none": "nobody",
			} {
				require.NotNil(t, entries[key], key)
				got, ok := entries[key].Get("label")
				require.True(t, ok)
				require.Equal(t, label, got)
			}
			issues := m.validator.yangValidator.ValidateReferences(m.editor.tree.ToMap())
			require.Len(t, issues, 3)
			var messages string
			for _, issue := range issues {
				messages += issue.Message + "\n"
			}
			require.Contains(t, messages, "rename acme-endpoint 10.0.0.1/24 to 10.0.0.0/24")
			require.Contains(t, messages, "set policy address-group nco cidr <prefix>, or delete acme-endpoint @nco")
			require.Contains(t, messages, "delete acme-endpoint none")
		})
	}
}
