// Design: docs/architecture/config/yang-config-design.md -- external compile closures.

package compiler

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// TestCompileExternalUsesImportAndIncludeClosure pins that an external
// augment sees imported built-in data and the submodule's imported type.
// The unrelated registered declaration intentionally has unreadable retained
// text, so reading any built-in outside the import closure fails the test.
func TestCompileExternalUsesImportAndIncludeClosure(t *testing.T) {
	base := compileFixture(t, map[string]string{
		"host.yang": `module closure-host-conf {
			yang-version 1.1; namespace "urn:closure:host"; prefix host;
			include closure-host-part;
			container host { uses host-settings; }
		}`,
		"host-part.yang": `submodule closure-host-part {
			yang-version 1.1; belongs-to closure-host-conf { prefix host; }
			import closure-types { prefix types; }
			grouping host-settings { leaf name { type types:address; } }
		}`,
		"types.yang": `module closure-types {
			yang-version 1.1; namespace "urn:closure:types"; prefix types;
			typedef address { type string { length "2..10"; } }
		}`,
	})
	base = append(base, &model.Module{
		Name: "closure-unrelated", Namespace: "urn:closure:unrelated",
		Sources: []model.Source{{Name: "closure-unrelated", File: "unrelated.yang", Text: "unreadable input"}},
	})
	linked, err := configyang.Link(base)
	require.NoError(t, err)
	declaration, err := ExternalModuleFromText("closure-fixture", `module closure-extension {
		yang-version 1.1; namespace "urn:closure:extension"; prefix ext;
		import closure-host-conf { prefix host; }
		augment "/host:host" { leaf peer { type leafref { path "../host:name"; } } }
	}`)
	require.NoError(t, err)

	entered := ExternalCompileCalls()
	compiled, err := CompileExternal(linked, []configyang.ExternalModule{declaration})
	require.NoError(t, err)
	require.Equal(t, entered+1, ExternalCompileCalls())
	require.Len(t, compiled, 1)
	require.Equal(t, declaration, compiled[0].Declaration)

	joined, err := configyang.Join(linked, compiled, configyang.NewValidatorRegistry())
	require.NoError(t, err)
	validator := configyang.NewValidator(joined)
	assert.NoError(t, validator.Validate("host/peer", "alias"))
	assert.Error(t, validator.Validate("host/peer", "a"))
}

// TestCompileExternalDeviationChecksReferencesOutsideClosure verifies that
// the compiled link judges a built-in reference the external parser did not
// load and whose target a valid deviation removes.
func TestCompileExternalDeviationChecksReferencesOutsideClosure(t *testing.T) {
	base := compileFixture(t, map[string]string{
		"target.yang": `module closure-target-conf {
			yang-version 1.1; namespace "urn:closure:target"; prefix target;
			container target { leaf name { type string; } }
		}`,
		"holder.yang": `module closure-holder-conf {
			yang-version 1.1; namespace "urn:closure:holder"; prefix holder;
			import closure-target-conf { prefix target; }
			container holder { leaf peer { type leafref { path "/target:target/target:name"; } } }
		}`,
	})
	linked, err := configyang.Link(base)
	require.NoError(t, err)
	declaration, err := ExternalModuleFromText("closure-deviator", `module closure-deviation {
		yang-version 1.1; namespace "urn:closure:deviation"; prefix ext;
		import closure-target-conf { prefix target; }
		deviation "/target:target/target:name" { deviate not-supported; }
	}`)
	require.NoError(t, err)
	companion, err := ExternalModuleFromText("closure-companion", `module closure-companion-conf {
		yang-version 1.1; namespace "urn:closure:companion"; prefix companion;
		container companion { leaf name { type string; } }
	}`)
	require.NoError(t, err)
	compiled, err := CompileExternal(linked, []configyang.ExternalModule{companion, declaration})
	require.NoError(t, err)
	loaders := LoaderCreations()
	joined, err := configyang.Join(linked, compiled, configyang.NewValidatorRegistry())
	require.Nil(t, joined)
	require.ErrorIs(t, err, configyang.ErrLeafrefPath)
	assert.ErrorContains(t, err, "closure-deviator")
	assert.NotContains(t, err.Error(), "closure-companion")
	assert.ErrorContains(t, err, "holder.yang")
	assert.ErrorContains(t, err, "/target:target/target:name")
	assert.Equal(t, loaders, LoaderCreations(), "diagnostic attribution must stay on the compiled graph")
	assert.True(t, linked.ModuleRoot("closure-target-conf").Child("target").Child("name").Valid())
}

// TestJoinedIdentityExtendsBuiltinIdentityref checks that a built-in leaf can
// name an identity introduced by an external module after the join.
func TestJoinedIdentityExtendsBuiltinIdentityref(t *testing.T) {
	base := compileFixture(t, map[string]string{
		"identity-host.yang": `module identity-host-conf {
			yang-version 1.1; namespace "urn:closure:identity-host"; prefix host;
			identity base-mode;
			identity steady { base base-mode; }
			container identity-host { leaf mode { type identityref { base base-mode; } } }
		}`,
	})
	linked, err := configyang.Link(base)
	require.NoError(t, err)
	const leaf = "identity-host/mode"
	before := configyang.NewValidator(linked)
	require.NoError(t, before.Validate(leaf, "host:steady"))
	assert.Error(t, before.Validate(leaf, "ext:adapted"))

	declaration, err := ExternalModuleFromText("identity-fixture", `module identity-extension-conf {
		yang-version 1.1; namespace "urn:closure:identity-extension"; prefix ext;
		import identity-host-conf { prefix host; }
		identity adapted { base host:base-mode; }
		container identity-extension { leaf enabled { type boolean; } }
	}`)
	require.NoError(t, err)
	compiled, err := CompileExternal(linked, []configyang.ExternalModule{declaration})
	require.NoError(t, err)
	joined, err := configyang.Join(linked, compiled, configyang.NewValidatorRegistry())
	require.NoError(t, err)

	after := configyang.NewValidator(joined)
	assert.NoError(t, after.Validate(leaf, "host:steady"))
	assert.NoError(t, after.Validate(leaf, "ext:adapted"))
	assert.Error(t, after.Validate(leaf, "ext:missing"))
	assert.Error(t, before.Validate(leaf, "ext:adapted"), "the join changed the previous schema")
}

// TestExternalAttributionDoesNotBlameDependentModule proves that when external
// module B depends on external module A and module C fails (in CompileExternal
// or in Join), attribution blames C and never blames innocent dependent B.
//
// VALIDATES: leave-one-out attribution in compileExternalUnit and
// externalLinkRefusal.
// PREVENTS: singleton retry falsely attributing a failure to B because B
// cannot compile or link without A.
func TestExternalAttributionDoesNotBlameDependentModule(t *testing.T) {
	base := compileFixture(t, map[string]string{
		"target.yang": `module attr-target-conf {
			yang-version 1.1; namespace "urn:attr:target"; prefix target;
			container target { leaf name { type string; } }
		}`,
		"holder.yang": `module attr-holder-conf {
			yang-version 1.1; namespace "urn:attr:holder"; prefix holder;
			import attr-target-conf { prefix target; }
			container holder { leaf peer { type leafref { path "/target:target/target:name"; } } }
		}`,
	})
	linked, err := configyang.Link(base)
	require.NoError(t, err)

	modA, err := ExternalModuleFromText("plugin-a", `module attr-ext-a-conf {
		yang-version 1.1; namespace "urn:attr:ext-a"; prefix exta;
		container ext-a { leaf item { type string; } }
	}`)
	require.NoError(t, err)
	modB, err := ExternalModuleFromText("plugin-b", `module attr-ext-b {
		yang-version 1.1; namespace "urn:attr:ext-b"; prefix extb;
		import attr-ext-a-conf { prefix exta; }
		augment "/exta:ext-a" { leaf extra { type string; } }
	}`)
	require.NoError(t, err)

	t.Run("compiler blames broken C not dependent B", func(t *testing.T) {
		modC, err := ExternalModuleFromText("plugin-c", `module attr-ext-c {
			yang-version 1.1; namespace "urn:attr:ext-c"; prefix extc;
			import attr-target-conf { prefix target; }
			deviation "/target:target/target:missing" { deviate not-supported; }
		}`)
		require.NoError(t, err)
		compiled, err := CompileExternal(linked, []configyang.ExternalModule{modA, modB, modC})
		require.Nil(t, compiled)
		require.Error(t, err)
		assert.ErrorContains(t, err, `plugin "plugin-c"`)
		assert.NotContains(t, err.Error(), `plugin "plugin-b"`)
	})

	t.Run("linker blames broken C not dependent B", func(t *testing.T) {
		modC, err := ExternalModuleFromText("plugin-c", `module attr-ext-c {
			yang-version 1.1; namespace "urn:attr:ext-c"; prefix extc;
			import attr-target-conf { prefix target; }
			deviation "/target:target/target:name" { deviate not-supported; }
		}`)
		require.NoError(t, err)
		compiled, err := CompileExternal(linked, []configyang.ExternalModule{modA, modB, modC})
		require.NoError(t, err)
		joined, err := configyang.Join(linked, compiled, configyang.NewValidatorRegistry())
		require.Nil(t, joined)
		require.ErrorIs(t, err, configyang.ErrLeafrefPath)
		assert.ErrorContains(t, err, `plugin "plugin-c"`)
		assert.NotContains(t, err.Error(), `plugin "plugin-b"`)
	})
}

func compileFixture(t *testing.T, texts map[string]string) []*model.Module {
	t.Helper()
	loader := NewLoader()
	for file, text := range texts {
		require.NoError(t, loader.AddModuleFromText(file, text))
	}
	modules, _, err := loader.Compile()
	require.NoError(t, err)
	return modules
}
