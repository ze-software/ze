// Design: docs/architecture/config/yang-config-design.md -- module registration ownership.

package yang_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// TestModuleRegistrarHasNoWritableField protects registration provenance at the
// Go API boundary. A module description carries no writable registrar field.
func TestModuleRegistrarHasNoWritableField(t *testing.T) {
	field, found := reflect.TypeFor[model.Module]().FieldByName("Registrar")
	if found && field.IsExported() {
		t.Fatal("Module.Registrar is a writable exported field; a caller can forge registration provenance")
	}
}

// TestModulesSnapshotPreservesRegistry mutates each exposed metadata layer of
// an inventory snapshot. Fresh inventory and linked readers must still see the
// source and provenance that the generator registered.
func TestModulesSnapshotPreservesRegistry(t *testing.T) {
	const name = "ze-system-conf"
	want := yang.RegisteredCompiledModules()
	i := slices.IndexFunc(want, func(module *model.Module) bool { return module.Name == name })
	require.GreaterOrEqual(t, i, 0, "generated system module")
	sourceIndex := slices.IndexFunc(want[i].Sources, func(source model.Source) bool { return source.Name == name })
	require.GreaterOrEqual(t, sourceIndex, 0, "generated system source")
	wantSource := want[i].Sources[sourceIndex]
	shared, err := yang.DefaultLoader()
	require.NoError(t, err)

	for _, change := range []struct {
		name   string
		mutate func([]*model.Module)
	}{
		{"name", func(snapshot []*model.Module) { snapshot[i].Name = "ze-forged-readonly" }},
		{"source", func(snapshot []*model.Module) { snapshot[i].Sources[sourceIndex].Text = "forged YANG" }},
		{"whole-record", func(snapshot []*model.Module) { *snapshot[i] = model.Module{Name: name} }},
		{"inventory-slot", func(snapshot []*model.Module) { snapshot[i] = nil }},
	} {
		t.Run(change.name, func(t *testing.T) {
			snapshot := yang.RegisteredCompiledModules()
			change.mutate(snapshot)
			again := yang.RegisteredCompiledModules()
			require.Len(t, again, len(want))
			require.NotNil(t, again[i])
			require.Equal(t, name, again[i].Name)
			require.Greater(t, len(again[i].Sources), sourceIndex)
			require.Equal(t, wantSource, again[i].Sources[sourceIndex])
			assertReadonlyModuleRegistrar(t, name, "github.com/ze-software/ze/internal/component/config/system/yang")
			_, forged := yang.ModuleRegistrar("ze-forged-readonly")
			require.False(t, forged)

			same, err := yang.DefaultLoader()
			require.NoError(t, err)
			require.Same(t, shared, same)
			source, found := same.ModuleSource(name)
			require.True(t, found)
			require.Equal(t, wantSource, source)
			fresh, err := yang.LinkRegisteredModules()
			require.NoError(t, err)
			source, found = fresh.ModuleSource(name)
			require.True(t, found)
			require.Equal(t, wantSource, source)
			system := fresh.ModuleRoot(name).Child("system")
			require.True(t, system.Child("host").Valid(), "fresh linker lost the generated system host")
			require.False(t, system.Child("forged").Valid(), "fresh linker took a replacement module from a returned snapshot")
		})
	}
}

// TestModuleRegistrationRetainsProvenance verifies generated core and
// component modules record the package whose init registered each one.
func TestModuleRegistrationRetainsProvenance(t *testing.T) {
	assertReadonlyModuleRegistrar(t, "ze-system-conf", "github.com/ze-software/ze/internal/component/config/system/yang")
	assertReadonlyModuleRegistrar(t, "ze-extensions", "github.com/ze-software/ze/internal/component/config/yang/coreyang")
	_, forged := yang.ModuleRegistrar("ze-forged-readonly")
	require.False(t, forged)
}

// TestIsRegisteredCompiledModuleMatchesDetachedClone verifies that
// IsRegisteredCompiledModule recognizes detached copies of registered compiled
// modules (such as clones returned by plugin registry lookups) while rejecting
// nil, unregistered, and tampered declarations.
//
// VALIDATES: detached copies of a registered module return true; nil, unknown
// names, and modified sources or metadata return false.
// PREVENTS: pointer-identity checks refusing detached clones from
// registry.Lookup / plugin.GetInternalPluginYANG in `ze plugin test`.
func TestIsRegisteredCompiledModuleMatchesDetachedClone(t *testing.T) {
	modules := yang.RegisteredCompiledModules()
	require.NotEmpty(t, modules)

	detached := modules[0]
	require.True(t, yang.IsRegisteredCompiledModule(detached), "detached snapshot of registered module must match")
	require.False(t, yang.IsRegisteredCompiledModule(nil), "nil module must not match")
	require.False(t, yang.IsRegisteredCompiledModule(&model.Module{Name: "ze-unregistered-probe"}), "unregistered module must not match")

	mutatedNS := *detached
	mutatedNS.Namespace = "urn:ze:forged"
	require.False(t, yang.IsRegisteredCompiledModule(&mutatedNS), "modified metadata must not match")

	require.NotEmpty(t, detached.Sources)
	mutatedSource := *detached
	mutatedSource.Sources = slices.Clone(detached.Sources)
	mutatedSource.Sources[0].Text = "forged YANG"
	require.False(t, yang.IsRegisteredCompiledModule(&mutatedSource), "modified source text must not match")
}

func assertReadonlyModuleRegistrar(t *testing.T, module, want string) {
	t.Helper()
	got, found := yang.ModuleRegistrar(module)
	if !found {
		t.Errorf("ModuleRegistrar(%q) found no registering package", module)
		return
	}
	if got != want {
		t.Errorf("ModuleRegistrar(%q) = %q, want %q", module, got, want)
	}
}
