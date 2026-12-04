package filter_aspath

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// definitionsSection builds a policy delivery defining one pure-data
// as-path-list entry per name.
func definitionsSection(names ...string) []sdk.ConfigSection {
	data := `{"policy":{"as-path-list":{`
	for i, name := range names {
		if i > 0 {
			data += ","
		}
		data += `"` + name + `":{"entry":{"^65001$":{}}}`
	}
	data += `}}}`
	return []sdk.ConfigSection{{Root: policy.RootName, Data: data}}
}

// TestConfigTxRefusesAMalformedReload proves what the config transaction of
// bgp-filter-aspath owns: boot configure, verified edit applied and rolled
// back, refusal of invalid JSON or invalid regex, and InProcessConfigVerifier
// parity.
//
// VALIDATES: spec-plugin-reload-applies-or-refuses AC-1 to AC-4 for
// bgp-filter-aspath and offline InProcessConfigVerifier parity.
// PREVENTS: A malformed reload candidate reaching apply or passing offline validate.
func TestConfigTxRefusesAMalformedReload(t *testing.T) {
	tx := newAsPathConfigTx()
	if err := tx.Configure(definitionsSection("A")); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if err := tx.Verify(definitionsSection("A", "B")); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	if err := tx.Verify([]sdk.ConfigSection{{Root: policy.RootName, Data: "{not json"}}); err == nil {
		t.Fatal("verify of invalid JSON: err nil, want a refusal")
	}
	if err := tx.Apply(); !errors.Is(err, sdk.ErrConfigApplyUnverified) {
		t.Fatalf("apply after a refused verify: %v, want ErrConfigApplyUnverified", err)
	}

	reg := registry.Lookup("bgp-filter-aspath")
	if reg == nil || reg.InProcessConfigVerifier == nil {
		t.Fatal("bgp-filter-aspath must register InProcessConfigVerifier")
	}
	if err := reg.InProcessConfigVerifier(definitionsSection("A")); err != nil {
		t.Fatalf("InProcessConfigVerifier refused valid as-path-list: %v", err)
	}
	badRegex := []sdk.ConfigSection{{Root: policy.RootName, Data: `{"policy":{"as-path-list":{"BAD":{"entry":{"[invalid":{}}}}}}`}}
	if err := reg.InProcessConfigVerifier(badRegex); err == nil {
		t.Fatal("InProcessConfigVerifier accepted invalid regex")
	}
}
