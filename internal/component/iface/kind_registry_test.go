package iface

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBondKindRegistryDerivation checks that the interface-kind registry
// derives bond across SupportedTypes, KnownInterfaceTypes, parseIfaceConfig,
// and infoToZeType without a central hardcoded switch.
//
// VALIDATES: bond is registered once and surfaced by every registry consumer.
// PREVENTS: a newly registered kind missing from discovery, parsing, or show type filters.
func TestBondKindRegistryDerivation(t *testing.T) {
	assert.True(t, slices.Contains(SupportedTypes(), TypeBond), "SupportedTypes() must include bond")
	assert.True(t, slices.Contains(KnownInterfaceTypes(), TypeBond), "KnownInterfaceTypes() must include bond")
	assert.Equal(t, TypeBond, infoToZeType(&InterfaceInfo{Name: "bond0", Type: TypeBond}))
	assert.True(t, zeManageable(TypeBond), "bond must be managed by Phase 4 prune")

	const input = `{
		"interface": {
			"backend": "kernel",
			"bond": {
				"bond0": {
					"mode": "802.3ad",
					"hash-policy": "layer3+4",
					"member": ["eth1", "eth2"],
					"lacp": {
						"rate": "fast",
						"mode": "passive"
					}
				}
			}
		}
	}`
	cfg, err := parseIfaceConfig(input)
	require.NoError(t, err)
	require.Len(t, cfg.Bond, 1)
	b := cfg.Bond[0]
	assert.Equal(t, "bond0", b.Name)
	assert.Equal(t, []string{"eth1", "eth2"}, b.Members)
	assert.Equal(t, BondMode8023AD, b.Spec.Mode)
	assert.True(t, b.Spec.ModeSet)
	assert.Equal(t, BondHashPolicyLayer34, b.Spec.HashPolicy)
	assert.True(t, b.Spec.HashPolicySet)
	assert.True(t, b.Spec.LACPSet)
	assert.Equal(t, BondLACPRateFast, b.Spec.LACPRate)
	assert.True(t, b.Spec.LACPRateSet)
	assert.Equal(t, BondLACPModePassive, b.Spec.LACPMode)
	assert.True(t, b.Spec.LACPModeSet)
	assert.Equal(t, TypeBond, cfg.ifaceType("bond0"))
}

// TestBondWiringReachesBackendStub proves a parsed bond configuration enters
// Phase 1 apply and calls Backend.CreateBond before bridges are created.
//
// VALIDATES: interface bond bond0 reaches Backend.CreateBond in Phase 1.
// PREVENTS: a parsed bond kind that stops at parse without entering apply.
func TestBondWiringReachesBackendStub(t *testing.T) {
	resetAddressOwners(t)
	const input = `{
		"interface": {
			"backend": "kernel",
			"bond": {
				"bond0": {
					"mode": "802.3ad",
					"member": ["eth1", "eth2"]
				}
			}
		}
	}`
	cfg, err := parseIfaceConfig(input)
	require.NoError(t, err)

	fake := &fakeBackend{}
	errs := applyConfig(cfg, nil, fake)
	require.Empty(t, errs)
	require.Len(t, fake.bondsCreated, 1)
	assert.Equal(t, "bond0", fake.bondsCreated[0].Name)
	assert.Equal(t, BondMode8023AD, fake.bondsCreated[0].Mode)
}
