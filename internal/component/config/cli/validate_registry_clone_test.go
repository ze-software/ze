//go:build ze_bgp

package cli

import (
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// TestValidationCopiesNoCompiledYANG proves that validating a config with a
// BGP peer reads every registration it needs without copying the compiled
// YANG: no registry.Lookup and no registry.All runs on the path, only their
// WithoutYANG forms and the value accessors (registry.Has,
// registry.OwnedYANGModule).
//
// VALIDATES: the peer population build (declaredInsertions), the bus and
// data-plane checks and the offline participant walk read registration
// metadata alone.
// PREVENTS: TestRepositoryConfigsValidate outgrowing CI's timeout again. A
// full copy per population build was a third of the CPU of validating the
// repository corpus, which took 101 s, and about 980 s under the race
// detector.
// Method: registry.FullHandouts read before and after a validation of
// validConfig, which this ze_bgp build parses into one peer, so the
// population build and its declared insertions run. A first validation runs
// before the count, so set-up a process does once (and that the corpus pays
// once) stays outside it: the count is what each further config costs. The
// test is not parallel, and the package's tests never are, so no other test
// moves the counter.
func TestValidationCopiesNoCompiledYANG(t *testing.T) {
	if warm := runValidation(validConfig, "test.conf"); !warm.Valid {
		t.Fatalf("validConfig must validate: %+v", warm.Diagnostics)
	}
	before := registry.FullHandouts()
	result := runValidation(validConfig, "test.conf")
	handouts := registry.FullHandouts() - before
	if !result.Valid {
		t.Fatalf("validConfig must validate for the count to cover the peer build: %+v", result.Diagnostics)
	}
	if handouts != 0 {
		t.Fatalf("validating one config ran registry.Lookup or registry.All %d times; "+
			"read the metadata through LookupWithoutYANG, AllWithoutYANG or a value accessor", handouts)
	}
}
