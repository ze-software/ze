package filter_community_match

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// definitionsSection builds a policy delivery defining one pure-data
// community-match entry per name.
func definitionsSection(names ...string) []sdk.ConfigSection {
	data := `{"policy":{"community-match":{`
	for i, name := range names {
		if i > 0 {
			data += ","
		}
		data += `"` + name + `":{"entry":[{"community":"65001:100"}]}`
	}
	data += `}}}`
	return []sdk.ConfigSection{{Root: policy.RootName, Data: data}}
}

// TestConfigTxRefusesAMalformedReload proves what the config transaction of
// bgp-filter-community-match owns: boot configure, verified edit applied and
// rolled back, refusal of invalid JSON or invalid community values, and
// InProcessConfigVerifier parity.
//
// VALIDATES: spec-plugin-reload-applies-or-refuses AC-1 to AC-4 for
// bgp-filter-community-match and offline InProcessConfigVerifier parity.
// PREVENTS: A malformed reload candidate reaching apply or passing offline validate.
func TestConfigTxRefusesAMalformedReload(t *testing.T) {
	tx := newCommunityMatchConfigTx()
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

	reg := registry.Lookup("bgp-filter-community-match")
	if reg == nil || reg.InProcessConfigVerifier == nil {
		t.Fatal("bgp-filter-community-match must register InProcessConfigVerifier")
	}
	if err := reg.InProcessConfigVerifier(definitionsSection("A")); err != nil {
		t.Fatalf("InProcessConfigVerifier refused valid community-match: %v", err)
	}
	badComm := []sdk.ConfigSection{{Root: policy.RootName, Data: `{"policy":{"community-match":{"BAD":{"entry":[{"community":"65536:1"}]}}}}`}}
	if err := reg.InProcessConfigVerifier(badComm); err == nil {
		t.Fatal("InProcessConfigVerifier accepted invalid community value")
	}
}
