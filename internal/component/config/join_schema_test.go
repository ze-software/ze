package config

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
)

// This reaches the same prepublication check as an external plugin at startup.
func TestJoinExternalModulesRefusesMixedCommandPosition(t *testing.T) {
	_, err := JoinExternalModules([]yang.ExternalModule{{
		Plugin: "acme", Module: "acme-command-cmd", Namespace: "urn:acme:command",
		Text: `module acme-command-cmd {
    yang-version 1.1;
    namespace "urn:acme:command";
    prefix acme;
    import ze-extensions { prefix ze; }
    container show {
        config false;
        container acme-view {
            config false;
            ze:command "acme:view";
            ze:help "Show the sample view.";
            leaf prefix { type string; }
            container lookup {
                config false;
                ze:command "acme:lookup";
                ze:help "Look up one sample entry.";
            }
        }
    }
}`,
	}})
	require.ErrorContains(t, err, "external YANG command conflict after show acme-view")
	assert.ErrorContains(t, err, "keyword lookup")
	assert.ErrorContains(t, err, "<prefix>")
}

// joinedMonitorModule is the module an external plugin declares in these
// tests: its own root, one ranged leaf and one leaf with a pattern.
const joinedMonitorModule = `module acme-monitor-conf {
    namespace "urn:acme:monitor";
    prefix acme;
    container acme-monitor {
        leaf interval { type uint8 { range "1..10"; } }
        leaf target { type string { pattern '[a-z][a-z0-9-]*'; } }
    }
}`

// joinedMonitorSchema answers the config schema built over the compiled-in
// modules joined to joinedMonitorModule, through the join's entry and the
// builder every compiled-in module goes through.
func joinedMonitorSchema(t *testing.T) *Schema {
	t.Helper()
	resolved, err := JoinExternalModules([]yang.ExternalModule{{
		Plugin: "acme", Module: "acme-monitor-conf", Namespace: "urn:acme:monitor", Text: joinedMonitorModule,
	}})
	require.NoError(t, err)
	schema, err := schemaFromResolved(resolved)
	require.NoError(t, err)
	return schema
}

// TestJoinedModuleRangeRefusesOutOfRangeValue: the range of a leaf an external
// module declares reaches the parser, as a compiled-in leaf's does. Method:
// the boundary values of range 1..10.
//
// VALIDATES: AC-10 for a range: 1 and 10 parse, 0 and 11 are refused naming
// the leaf.
// PREVENTS: an external plugin's config being accepted with a value its own
// module forbids.
func TestJoinedModuleRangeRefusesOutOfRangeValue(t *testing.T) {
	schema := joinedMonitorSchema(t)

	for _, value := range []string{"1", "10"} {
		_, err := NewParser(schema).Parse(`acme-monitor { interval ` + value + `; }`)
		assert.NoError(t, err, "interval %s is inside range 1..10", value)
	}
	for _, value := range []string{"0", "11"} {
		_, err := NewParser(schema).Parse(`acme-monitor { interval ` + value + `; }`)
		require.Error(t, err, "interval %s is outside range 1..10", value)
		assert.Contains(t, err.Error(), "interval")
	}
}

// TestJoinedModulePatternRefusesMismatch: the pattern of a leaf an external
// module declares reaches the parser the same way.
//
// VALIDATES: AC-10 for a pattern: a matching value parses and a mismatch is
// refused naming the leaf.
// PREVENTS: the join carrying an external module's types without their
// restrictions.
func TestJoinedModulePatternRefusesMismatch(t *testing.T) {
	schema := joinedMonitorSchema(t)

	_, err := NewParser(schema).Parse(`acme-monitor { target probe-1; }`)
	require.NoError(t, err)

	_, err = NewParser(schema).Parse(`acme-monitor { target Bad; }`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "target")
}

// TestJoinedAugmentReachesCompiledInContainer: a child an external module
// augments into a compiled-in container is in the schema of that container,
// beside its compiled-in children.
//
// VALIDATES: AC-6 at the schema: the augmented child parses under the
// compiled-in root, and the plugin-free schema does not hold it.
// PREVENTS: an augment that resolves and never reaches the config schema.
func TestJoinedAugmentReachesCompiledInContainer(t *testing.T) {
	resolved, err := JoinExternalModules([]yang.ExternalModule{{
		Plugin: "acme", Module: "acme-plugin-extra", Namespace: "urn:acme:plugin-extra",
		Text: `module acme-plugin-extra {
    namespace "urn:acme:plugin-extra";
    prefix extra;
    import ze-system-conf { prefix sys; }
    augment "/sys:system" {
        container acme-extra {
            leaf note { type string; }
        }
    }
}`,
	}})
	require.NoError(t, err)
	schema, err := schemaFromResolved(resolved)
	require.NoError(t, err)

	root, ok := schema.Get("system").(*ContainerNode)
	require.True(t, ok, "the system root must be a container in the joined schema")
	assert.True(t, root.Has("acme-extra"), "the system root lacks the augmented child")
	assert.True(t, root.Has("host"), "the system root lost its compiled-in child")

	_, err = NewParser(schema).Parse(`system { acme-extra { note probe; } }`)
	require.NoError(t, err)

	shipped, err := YANGSchema()
	require.NoError(t, err)
	shippedRoot, ok := shipped.Get("system").(*ContainerNode)
	require.True(t, ok)
	assert.False(t, shippedRoot.Has("acme-extra"), "the join changed the schema of the compiled-in set")
}

// TestJoinExternalModulesWithNoneAnswersTheSharedSet: with no external module
// the entry answers the Resolved DefaultLoader shares. Method: pointer
// identity, because every resolve allocates a new Resolved.
//
// VALIDATES: AC-9 at the entry: no second resolve, and the schema cache keyed
// on the Resolved still answers.
// PREVENTS: a start with no external plugin resolving every module twice.
func TestJoinExternalModulesWithNoneAnswersTheSharedSet(t *testing.T) {
	shared, err := yang.DefaultLoader()
	require.NoError(t, err)
	joined, err := JoinExternalModules(nil)
	require.NoError(t, err)
	assert.Same(t, shared, joined)
}

// registeredModuleText returns the original source retained by a linked module.
func registeredModuleText(t *testing.T, name string) string {
	t.Helper()
	resolved, err := yang.DefaultLoader()
	require.NoError(t, err)
	src, ok := resolved.ModuleSource(name)
	require.True(t, ok, "compiled module %s has no source", name)
	return src.Text
}

// TestJoinExternalModulesRefusesIdenticalCompiledInModule verifies the module
// name clash is refused even when the supplied source is identical.
func TestJoinExternalModulesRefusesIdenticalCompiledInModule(t *testing.T) {
	_, err := JoinExternalModules([]yang.ExternalModule{{
		Plugin: "acme", Module: "ze-plugin-conf", Namespace: "urn:ze:plugin:conf",
		Text: registeredModuleText(t, "ze-plugin-conf"),
	}})
	require.Error(t, err)
	var refusal *opererr.Error
	require.True(t, errors.As(err, &refusal), "the refusal is %T, want an operator error", err)
	assert.Contains(t, err.Error(), `plugin "acme"`)
	assert.Contains(t, err.Error(), `"ze-plugin-conf"`)
	assert.Contains(t, err.Error(), "compiled into ze")
}

// TestJoinExternalModulesRefusesDifferentSourceForCompiledInModule confirms
// a candidate cannot shadow an existing generated module.
func TestJoinExternalModulesRefusesDifferentSourceForCompiledInModule(t *testing.T) {
	_, err := JoinExternalModules([]yang.ExternalModule{{
		Plugin: "acme", Module: "ze-plugin-conf", Namespace: "urn:acme:shadow",
		Text: `module ze-plugin-conf {
    namespace "urn:acme:shadow";
    prefix shadow;
    container acme-shadow { leaf enabled { type boolean; } }
}`,
	}})
	require.Error(t, err)
	var refusal *opererr.Error
	require.True(t, errors.As(err, &refusal), "the refusal is %T, want an operator error", err)
	assert.Contains(t, err.Error(), `"ze-plugin-conf"`)
	assert.Contains(t, err.Error(), "compiled into ze")
}

// TestYANGSchemaAndValidatorReuseCache confirms repeated reads share the
// compiled-in schema and validator. Migration and joining an external module
// each build private state.
func TestYANGSchemaAndValidatorReuseCache(t *testing.T) {
	cachedSchema, err := YANGSchema()
	require.NoError(t, err)
	cachedValidator, err := YANGValidator()
	require.NoError(t, err)

	schema, err := YANGSchema()
	require.NoError(t, err)
	assert.Same(t, cachedSchema, schema)

	validator, err := YANGValidator()
	require.NoError(t, err)
	assert.Same(t, cachedValidator, validator)

	migSchema, err := MigrationSchema()
	require.NoError(t, err)
	assert.NotSame(t, cachedSchema, migSchema)

	externals := []yang.ExternalModule{{
		Plugin: "acme", Module: "acme-monitor-conf", Namespace: "urn:acme:monitor", Text: joinedMonitorModule,
	}}
	resolved, err := JoinExternalModules(externals)
	require.NoError(t, err)
	extSchema, err := SchemaOf(resolved)
	require.NoError(t, err)
	assert.NotSame(t, cachedSchema, extSchema)
	assert.NotNil(t, extSchema.Get("acme-monitor"))

	extValidator, err := validatorFromResolved(resolved)
	require.NoError(t, err)
	assert.NotSame(t, cachedValidator, extValidator)
}
