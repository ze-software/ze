// Design: docs/architecture/api/process-protocol.md -- a plugin only an optional dependency loads
// Related: register.go -- the registrations these tests read

package optionalboot

import (
	"errors"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: the pair keeps the one shape the boot rule reads: the owner
// reaches the provider through an unconditional optional edge alone, and each
// owns its own section, so a config can load the provider without naming it,
// or name it by writing its section.
// PREVENTS: test/plugin/optional-dependency-boot-failure*.ci going vacuous. A
// hard dependency, a config need or a fatal config refusal makes the provider
// required, and the positive test then reads a boot failure that a change to
// the carve-out did not cause.
func TestOwnerReachesProviderThroughOneOptionalEdge(t *testing.T) {
	t.Parallel()

	owner := registry.Lookup(OwnerName)
	if owner == nil {
		t.Fatalf("%s is not registered", OwnerName)
	}
	if !slices.Equal(owner.OptionalDependencies, []string{ProviderName}) {
		t.Errorf("%s OptionalDependencies = %v, want [%s]", OwnerName, owner.OptionalDependencies, ProviderName)
	}
	if len(owner.Dependencies) != 0 {
		t.Errorf("%s Dependencies = %v, want none: a hard edge makes the provider required", OwnerName, owner.Dependencies)
	}
	if len(owner.ConfigNeeds) != 0 {
		t.Errorf("%s ConfigNeeds = %v, want none: a held need makes the provider required", OwnerName, owner.ConfigNeeds)
	}
	if !slices.Equal(owner.ConfigRoots, []string{OwnerName}) {
		t.Errorf("%s ConfigRoots = %v, want [%s]", OwnerName, owner.ConfigRoots, OwnerName)
	}

	provider := registry.Lookup(ProviderName)
	if provider == nil {
		t.Fatalf("%s is not registered", ProviderName)
	}
	if !slices.Equal(provider.ConfigRoots, []string{ProviderName}) {
		t.Errorf("%s ConfigRoots = %v, want [%s]", ProviderName, provider.ConfigRoots, ProviderName)
	}
	if len(provider.Dependencies) != 0 {
		t.Errorf("%s Dependencies = %v, want none", ProviderName, provider.Dependencies)
	}
	if registry.IsFatalOnConfigError(ProviderName) {
		t.Errorf("%s is fatal on a config error: its own declaration would stop ze, not the boot rule", ProviderName)
	}
}

// VALIDATES: the provider refuses its configuration whether or not its own
// section is in it, so both boot tests start a provider that fails.
// PREVENTS: a provider that starts when its section is written, which would
// turn the fail-closed test green for a reason other than the boot rule.
func TestProviderRefusesEveryConfiguration(t *testing.T) {
	t.Parallel()

	cases := map[string][]sdk.ConfigSection{
		"no section":       nil,
		"owner section":    {{Root: OwnerName, Data: "{}"}},
		"provider section": {{Root: ProviderName, Data: "{}"}},
	}
	for name, sections := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := refuseConfiguration(sections); !errors.Is(err, errProviderRefuses) {
				t.Errorf("refuseConfiguration(%v) = %v, want %v", sections, err, errProviderRefuses)
			}
		})
	}
}
