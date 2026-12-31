//go:build ze_bgp

// Design: docs/architecture/testing/runner-architecture.md -- shared fixture declarations.

package cli

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/test/fixturedecl"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// sweepFamilies keeps the families one config's fixtures declare away from every
// other config validated at the same time. The declarations are the process's
// own, so a config that sets them is validated alone, under the write lock, and
// every other validation holds the read lock.
var sweepFamilies sync.RWMutex

// validateSweepCarrier models the declarations of the external fixtures in one
// config. The sweep has already fixed the module set and runs no external
// programs, so validation cannot query these declarations itself. Safe for
// concurrent use once the module set is fixed.
func validateSweepCarrier(body, source string) *validationResult {
	if !yang.ModuleSetFixed() {
		return runValidation(body, source)
	}
	var families []rpc.FamilyDecl
	if first, err := config.FirstPass(body, source, nil); err == nil {
		for i := range first.External {
			endpoint := &first.External[i]
			argv, err := runner.SplitCommand(endpoint.Run)
			if err != nil {
				continue
			}
			if fixture, ok := fixturedecl.FixtureOf(argv); ok {
				families = append(families, fixturedecl.Families(fixture)...)
			}
		}
	}
	if len(families) == 0 {
		sweepFamilies.RLock()
		defer sweepFamilies.RUnlock()
		return runValidation(body, source)
	}
	sweepFamilies.Lock()
	defer sweepFamilies.Unlock()
	restore := config.SetDeclaredFamiliesForTest(families)
	defer restore()
	return runValidation(body, source)
}

// VALIDATES: the corpus resolves a private family from the matching fixture
// declared in this config and still reports an unknown family by name.
// PREVENTS: leaving the fixture family visible to other configs in the sweep.
func TestSweepScopesExternalFixtureFamilies(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	if err := config.PublishExternalModules(nil); err != nil {
		t.Fatalf("fix the sweep's module set: %v", err)
	}

	const daemonConfig = `bgp {
	router-id 192.0.2.1;
	session { asn { local 65000; } }
	peer edge {
		connection { local { ip 127.0.0.1; accept false; } remote { ip 127.0.0.2; port 1790; } }
		session { asn { remote 65001; } family { %s { prefix { maximum 100; } } } }
		filter { import { final deny; } export { final deny; } }
	}
}`
	tests := []struct {
		name    string
		family  string
		fixture bool
		valid   bool
	}{
		{name: "declared", family: "ipv4/doctor-private", fixture: true, valid: true},
		{name: "undeclared", family: "ipv4/doctor-private"},
		{name: "misspelled", family: "ipv4/doctor-typo", fixture: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body := fmt.Sprintf(daemonConfig, test.family)
			if test.fixture {
				body = fmt.Sprintf("bus { endpoint encoder { external { run %q; } } }\n", fixturedecl.Command+" "+fixturedecl.DoctorBGPEncodeOnly) + body
			}
			result := validateSweepCarrier(body, "-")
			if result.Valid != test.valid {
				t.Fatalf("valid = %t, want %t, diagnostics: %+v", result.Valid, test.valid, result.Diagnostics)
			}
			if !test.valid {
				want := fmt.Sprintf("unknown address family %q", test.family)
				if !slices.ContainsFunc(result.Diagnostics, func(d diagnostic.Diagnostic) bool {
					return d.Code == "config-bgp-peer" && strings.Contains(d.Message, want)
				}) {
					t.Fatalf("missing BGP refusal %q, diagnostics: %+v", want, result.Diagnostics)
				}
			}
		})
	}
}
