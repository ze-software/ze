package yang_test

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // registers every compiled-in YANG module
)

// TestEveryRegisteredModuleResolves checks that every generated module in
// the shipped composition still resolves from its original source. The
// external test package imports the generated composition root, which the
// yang package itself cannot import.
//
// VALIDATES: the shipped schema passes Resolve, extension check included.
// PREVENTS: a shipped declaration carrying an undeclared or misspelled
// extension.
func TestEveryRegisteredModuleResolves(t *testing.T) {
	modules := yang.RegisteredCompiledModules()
	if !slices.ContainsFunc(modules, func(module *model.Module) bool { return module.Name == "ze-plugin-conf" }) {
		t.Fatal("the registered set is missing ze-plugin-conf from the daemon composition")
	}
	loader := compiler.NewLoader()
	if err := loader.AddModuleSources(modules...); err != nil {
		t.Fatalf("load registered source inputs: %v", err)
	}
	if _, err := loader.Resolve(); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if _, err := yang.DefaultLoader(); err != nil {
		t.Fatalf("DefaultLoader: %v", err)
	}
}
