package filter_prefix

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// prefixSection builds a policy delivery defining prefix-list L with one named
// entry for 10.0.0.0/8 and the given ge/le string bounds.
func prefixSection(ge, le string) []sdk.ConfigSection {
	data := `{"policy":{"prefix-list":{"L":{"entry":{"e1":{"prefix":"10.0.0.0/8","ge":"` +
		ge + `","le":"` + le + `"}}}}}}`
	return []sdk.ConfigSection{{Root: policy.RootName, Data: data}}
}

// TestPrefixConfigTxRefusesAMalformedReload proves what the config
// transaction of bgp-filter-prefix owns: boot configure, verified edit applied
// and rolled back, and refusal of invalid bounds (ge > le) so apply fails with
// ErrConfigApplyUnverified.
//
// VALIDATES: spec-plugin-reload-applies-or-refuses AC-1, AC-3, AC-4 for
// bgp-filter-prefix and InProcessConfigVerifier parity with reload verify.
// PREVENTS: A candidate the parser refuses reaching apply or passing offline validate.
func TestPrefixConfigTxRefusesAMalformedReload(t *testing.T) {
	tx := newPrefixConfigTx()
	if err := tx.Configure(prefixSection("16", "24")); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if err := tx.Verify(prefixSection("8", "32")); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	invalid := prefixSection("24", "16")
	if err := tx.Verify(invalid); err == nil {
		t.Fatal("verify of ge > le: err nil, want a parse refusal")
	}
	if err := tx.Apply(); !errors.Is(err, sdk.ErrConfigApplyUnverified) {
		t.Fatalf("apply after a refused verify: %v, want ErrConfigApplyUnverified", err)
	}

	reg := registry.Lookup("bgp-filter-prefix")
	if reg == nil || reg.InProcessConfigVerifier == nil {
		t.Fatal("bgp-filter-prefix must register InProcessConfigVerifier")
	}
	if err := reg.InProcessConfigVerifier(prefixSection("16", "24")); err != nil {
		t.Fatalf("InProcessConfigVerifier refused valid prefix-list: %v", err)
	}
	if err := reg.InProcessConfigVerifier(invalid); err == nil {
		t.Fatal("InProcessConfigVerifier accepted ge > le")
	}
}

// TestPrefixConfigTxRemovalAndAbsentRoot proves AC-2 for bgp-filter-prefix:
// a reload whose policy section defines no prefix-list, and one that carries
// no policy section at all, both verify and apply.
//
// VALIDATES: Removing all prefix-lists or omitting the policy root verifies cleanly.
// PREVENTS: A list removal refused by the plugin, which would hold the reload.
func TestPrefixConfigTxRemovalAndAbsentRoot(t *testing.T) {
	tx := newPrefixConfigTx()
	if err := tx.Configure(prefixSection("16", "24")); err != nil {
		t.Fatalf("configure: %v", err)
	}

	if err := tx.Verify([]sdk.ConfigSection{{Root: "interface", Data: `{}`}}); err != nil {
		t.Fatalf("verify without policy: %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("apply without policy: %v", err)
	}

	if err := tx.Verify([]sdk.ConfigSection{{Root: policy.RootName, Data: `{"policy":{}}`}}); err != nil {
		t.Fatalf("verify of a removal: %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("apply of a removal: %v", err)
	}
}
