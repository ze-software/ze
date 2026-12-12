// Design: docs/architecture/config/yang-config-design.md -- Value Typing.
// Related: setparser.go and list_key.go -- storing a host by its accepting branch.

package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
)

// AddressWriteSchemaForTest compiles a fixture against the real ze-types module.
func AddressWriteSchemaForTest(t *testing.T, fields string) *Schema {
	t.Helper()
	resolved, err := JoinExternalModules([]yang.ExternalModule{{
		Plugin: "acme", Module: "acme-address-conf", Namespace: "urn:acme:address",
		Text: `module acme-address-conf {
			namespace "urn:acme:address";
			prefix acme;
			import ze-types { prefix zt; }
			import ze-extensions { prefix ze; }
			` + fields + `
		}`,
	}})
	require.NoError(t, err)
	schema, err := SchemaOf(resolved)
	require.NoError(t, err)
	return schema
}

// VALIDATES: only the accepting branch's typedef selects host storage.
// PREVENTS: matching a union by shape, or rewriting an earlier string branch.
func TestNormalizeHostByBranchType(t *testing.T) {
	t.Run("firewall", func(t *testing.T) {
		t.Cleanup(ResetDeclaredSchemasForTest())
		registerRealYANGModuleForTest(t, "ze-firewall-conf.yang", "../firewall/yang/ze-firewall-conf.yang")
		schema, err := YANGSchema()
		require.NoError(t, err)
		tree, err := NewSetParser(schema).Parse("set firewall table t chain c term first when source-address 192.0.2.7\n")
		require.NoError(t, err)
		table := tree.GetContainer("firewall").GetList("table")["t"]
		when := table.GetList("chain")["c"].GetList("term")["first"].GetContainer("when")
		assert.Equal(t, []string{"192.0.2.7/32"}, when.GetSlice("source-address"))
	})
	t.Run("unrelated union", func(t *testing.T) {
		schema := AddressWriteSchemaForTest(t, `
			leaf acme-plain { type union { type zt:ip-prefix; type zt:ip-address; } }`)
		tree, err := NewParser(schema).Parse("acme-plain 192.0.2.7;")
		require.NoError(t, err)
		got, ok := tree.Get("acme-plain")
		require.True(t, ok)
		assert.Equal(t, "192.0.2.7", got)
	})
	t.Run("nested union", func(t *testing.T) {
		schema := AddressWriteSchemaForTest(t, `
			typedef literal { type zt:address; }
			typedef member { type union { type literal; type string; } }
			leaf acme-host { type member; }
			leaf acme-direct { type zt:address; }
			leaf-list acme-values {
				type union {
					type string { pattern '192[.]0[.]2[.]7'; }
					type member;
				}
			}`)
		tree, err := NewParser(schema).Parse(`
			acme-host 10.0.0.1;
			acme-direct 2001:db8::1;
			acme-values [ 192.0.2.7 192.0.2.8 10.0.0.1/24 @noc none ];
		`)
		require.NoError(t, err)
		host, ok := tree.Get("acme-host")
		require.True(t, ok)
		assert.Equal(t, "10.0.0.1/32", host)
		direct, ok := tree.Get("acme-direct")
		require.True(t, ok)
		assert.Equal(t, "2001:db8::1/128", direct)
		assert.Equal(t, []string{"192.0.2.7", "192.0.2.8/32", "10.0.0.1/24", "@noc", "none"}, tree.GetSlice("acme-values"))
	})
}

// VALIDATES: files, set and editor paths address the same canonical map key.
// PREVENTS: an edit naming a bare host creating a second entry.
func TestAddressListKeyStorage(t *testing.T) {
	const name = "acme-endpoint"
	const host = "192.0.2.7"
	const stored = host + "/32"
	schema := AddressWriteSchemaForTest(t, `
		list acme-endpoint {
			key "address";
			leaf address { type union { type zt:address; type string; } }
			leaf label { type string; }
		}`)
	for _, input := range []string{
		"acme-endpoint 192.0.2.7 { label test; }",
		"acme-endpoint { 192.0.2.7 { label test; } }",
		"acme-endpoint 192.0.2.7 test;",
		"set acme-endpoint 192.0.2.7 label test\n",
	} {
		t.Run(input, func(t *testing.T) {
			parse := NewParser(schema).Parse
			if strings.HasPrefix(input, "set ") {
				parse = NewSetParser(schema).Parse
			}
			tree, err := parse(input)
			require.NoError(t, err)
			entries := tree.GetList(name)
			require.Len(t, entries, 1)
			require.Contains(t, entries, stored)
			label, ok := entries[stored].Get("label")
			require.True(t, ok)
			assert.Equal(t, "test", label)
		})
	}
	list, ok := schema.Get(name).(*ListNode)
	require.True(t, ok)
	addr, err := ParseListAddress(name, list, []string{host, "label"})
	require.NoError(t, err)
	assert.Equal(t, stored, addr.Key)
	assert.Equal(t, stored, addr.First)
	assert.Equal(t, 1, addr.Tokens)
	inline, err := ParseInlineArgs(schema.root, []string{name, host, "label", "office"})
	require.NoError(t, err)
	require.Contains(t, inline.GetList(name), stored)
}

// VALIDATES: an editor path and both writers select the same compound key.
// PREVENTS: a secondary address in the entry disagreeing with its map key.
func TestAddressListKeyStorageCompound(t *testing.T) {
	const name = "acme-route"
	const via = "2001:db8::1"
	const stored = "192.0.2.7/32 via " + via + "/128"
	schema := AddressWriteSchemaForTest(t, `
		list acme-route {
			key "host via";
			leaf host { type zt:address; }
			leaf via { type zt:address; }
			leaf label { type string; }
		}`)
	target, ok, err := WalkListEntryPath(schema, []string{name, "192.0.2.7", "via", via})
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, stored, target.Address.Key)
	file, err := NewParser(schema).Parse("acme-route 192.0.2.7 { via 2001:db8::1; label test; }")
	require.NoError(t, err)
	set, err := NewSetParser(schema).Parse("set acme-route 192.0.2.7 via 2001:db8::1 label test\n")
	require.NoError(t, err)
	for _, tree := range []*Tree{file, set} {
		entry := tree.GetList(name)[target.Address.Key]
		require.NotNil(t, entry)
		got, found := entry.Get("via")
		require.True(t, found)
		assert.Equal(t, via+"/128", got)
	}
}
