package all

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
)

// BenchmarkSchemaBuildStages measures the production link, config lowering,
// and shared schema and validator lookups for the compiled-in module set. The source
// compiler stages use the exact source carried by that set for comparison
// with builds that compiled their built-ins at startup. Only registered-link,
// lower, and validator are on the built-in runtime path.
//
// Each stage's input is prepared outside the timed region. Process and
// resolve use a fresh Loader per iteration. Cold pattern checks and links
// empty the pattern cache before timing. The lower line uses a private linked
// set, so it rebuilds the config schema on every iteration. Validator measures
// YANGValidator after the shared schema is linked.
//
// Report time only on the owner's Mac. Allocations are portable.
//
// VALIDATES: AC-6 and AC-19 of spec-config-yang-compiled-at-build-time.
func BenchmarkSchemaBuildStages(b *testing.B) {
	registered := configyang.RegisteredCompiledModules()
	resolved, err := configyang.LinkRegisteredModules()
	if err != nil {
		b.Fatal(err)
	}
	if _, err := config.YANGValidator(); err != nil {
		b.Fatal(err)
	}
	staged, err := stageLoad(b).StageResolve()
	if err != nil {
		b.Fatal(err)
	}
	declarations, err := staged.StageEmit()
	if err != nil {
		b.Fatal(err)
	}
	modules := float64(len(resolved.ModuleNames()))
	var texts float64
	for _, module := range registered {
		texts += float64(len(module.Sources))
	}
	b.Logf("module set: %.0f resolved modules from %.0f compiled-in sources", modules, texts)
	reportModuleSet := func(b *testing.B) {
		b.Helper()
		b.ReportMetric(modules, "modules")
		b.ReportMetric(texts, "texts")
	}

	b.Run("load", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := compiler.StageLoad(configyang.RegisteredCompiledModules()); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
	b.Run("process", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			b.StopTimer()
			loader := stageLoad(b)
			b.StartTimer()
			if err := loader.StageProcess(); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
	b.Run("check-extensions", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := staged.RecheckExtensions(); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
	b.Run("check-patterns", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			b.StopTimer()
			configyang.ForgetCompiledPatterns()
			b.StartTimer()
			if err := staged.RecheckPatterns(); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
	b.Run("check-structure", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := staged.RecheckStructure(); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
	b.Run("emit", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := staged.StageEmit(); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
	b.Run("link", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := compiler.StageLink(declarations); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
	b.Run("check-references", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := compiler.StageReferences(resolved); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
	b.Run("resolve", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			b.StopTimer()
			loader := stageLoad(b)
			configyang.ForgetCompiledPatterns()
			b.StartTimer()
			if _, err := loader.Resolve(); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
	b.Run("registered-link", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			b.StopTimer()
			configyang.ForgetCompiledPatterns()
			b.StartTimer()
			if _, err := configyang.LinkRegisteredModules(); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
	b.Run("lower", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := config.SchemaOf(resolved); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
	b.Run("schema-lookup", func(b *testing.B) {
		b.ReportAllocs()
		if _, err := config.YANGSchema(); err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			if _, err := config.YANGSchema(); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
	b.Run("validator", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := config.YANGValidator(); err != nil {
				b.Fatal(err)
			}
		}
		reportModuleSet(b)
	})
}

// stageLoad answers a Loader holding every embedded and registered module,
// not yet resolved.
func stageLoad(tb testing.TB) *compiler.Loader {
	tb.Helper()
	loader, err := compiler.StageLoad(configyang.RegisteredCompiledModules())
	if err != nil {
		tb.Fatalf("load the module texts: %v", err)
	}
	return loader
}
