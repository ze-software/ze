// Design: docs/architecture/config/yang-config-design.md -- shared outbound source-address check and registration
// Related: source_address.go -- SupportsNetworkInstance, ListenerCandidate.NetworkInstance, ResolveListenerSourceInInstance

package config

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: Spec vrf-4-protocols-and-services 4c Phase 1 --
// RegisterSourceAddress with SupportsNetworkInstance splits local-address
// validation into default-instance Values and named-instance InInstance.
// PREVENTS: a client in mgmt binding an IP of mgmt from being rejected as
// default-only, or binding an IP belonging only to default or another VRF.
func TestRegisterSourceAddressNetworkInstanceInterfaceUses(t *testing.T) {
	t.Cleanup(snapshotTreeValidators())
	t.Cleanup(snapshotServiceBlocks())
	t.Cleanup(snapshotInterfaceUses())

	require.NoError(t, RegisterSourceAddress(SourceAddressRegistration{
		Name:                    "test-vrf-list-client",
		Path:                    "fixtures/vrfclient[*]",
		Service:                 "vrf client",
		Feature:                 "a VRF client",
		Effect:                  "client is skipped",
		SupportsNetworkInstance: true,
	}))
	require.NoError(t, RegisterSourceAddress(SourceAddressRegistration{
		Name:                    "test-vrf-single-client",
		Path:                    "fixtures/singleclient",
		Service:                 "single vrf client",
		Feature:                 "a single VRF client",
		Effect:                  "client is skipped",
		SupportsNetworkInstance: true,
	}))

	reg, err := ni.NewRegistry([]ni.Instance{
		{Name: "mgmt", TableID: 1001, Interfaces: []string{"eth1"}},
		{Name: "red", TableID: 1002, Interfaces: []string{"eth2"}},
	})
	require.NoError(t, err)

	makeRoot := func(client map[string]any, single map[string]any) map[string]any {
		fixtures := map[string]any{}
		if client != nil {
			fixtures["vrfclient"] = map[string]any{"s1": client}
		}
		if single != nil {
			fixtures["singleclient"] = single
		}
		return map[string]any{
			"fixtures": fixtures,
			"interface": map[string]any{
				"ethernet": map[string]any{
					"eth0": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"192.0.2.1/24"}}}}},
					"eth1": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"198.51.100.1/24"}}}}},
					"eth2": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"203.0.113.1/24"}}}}},
				},
			},
		}
	}

	// Positive: mgmt client binds eth1 (mgmt), default client binds eth0 (default).
	require.NoError(t, ni.ValidateInterfaceUses(reg, makeRoot(
		map[string]any{"source-address": "198.51.100.1", "network-instance": "mgmt"},
		map[string]any{"source-address": "192.0.2.1"},
	), []string{"ethernet"}))

	// Positive: explicit network-instance "default" binds default IP eth0.
	require.NoError(t, ni.ValidateInterfaceUses(reg, makeRoot(
		map[string]any{"source-address": "192.0.2.1", "network-instance": "default"},
		nil,
	), []string{"ethernet"}))

	// Negative: mgmt client binds default-only IP (eth0).
	errDef := ni.ValidateInterfaceUses(reg, makeRoot(
		map[string]any{"source-address": "192.0.2.1", "network-instance": "mgmt"},
		nil,
	), []string{"ethernet"})
	require.Error(t, errDef)
	assert.Contains(t, errDef.Error(), "192.0.2.1")
	assert.Contains(t, errDef.Error(), "eth0")
	assert.Contains(t, errDef.Error(), "mgmt")

	// Negative: mgmt client binds red-only IP (eth2).
	errRed := ni.ValidateInterfaceUses(reg, makeRoot(
		map[string]any{"source-address": "203.0.113.1", "network-instance": "mgmt"},
		nil,
	), []string{"ethernet"})
	require.Error(t, errRed)
	assert.Contains(t, errRed.Error(), "203.0.113.1")
	assert.Contains(t, errRed.Error(), "eth2")
	assert.Contains(t, errRed.Error(), "red")
	assert.Contains(t, errRed.Error(), "mgmt")

	// Negative: default client binds mgmt-only IP (eth1).
	errDefaultOnMgmt := ni.ValidateInterfaceUses(reg, makeRoot(
		map[string]any{"source-address": "198.51.100.1"},
		nil,
	), []string{"ethernet"})
	require.Error(t, errDefaultOnMgmt)
	assert.Contains(t, errDefaultOnMgmt.Error(), "198.51.100.1")
	assert.Contains(t, errDefaultOnMgmt.Error(), "eth1")
	assert.Contains(t, errDefaultOnMgmt.Error(), "default network instance only")

	// Negative: single container in mgmt binds default-only IP (eth0).
	errSingle := ni.ValidateInterfaceUses(reg, makeRoot(
		nil,
		map[string]any{"source-address": "192.0.2.1", "network-instance": "mgmt"},
	), []string{"ethernet"})
	require.Error(t, errSingle)
	assert.Contains(t, errSingle.Error(), "192.0.2.1")
	assert.Contains(t, errSingle.Error(), "mgmt")
}

// VALIDATES: Spec vrf-4-protocols-and-services 4c Phase 1 -- checkSourceNode
// and ResolveListenerSourceInInstance filter source-address listener to the
// entry's network-instance and refuse cross-instance source-listener names.
// PREVENTS: an outbound client in one VRF reusing a listener bound in another
// VRF or treating listeners across VRFs as ambiguous.
func TestListenerSourceNetworkInstanceFiltering(t *testing.T) {
	t.Cleanup(snapshotTreeValidators())
	t.Cleanup(snapshotServiceBlocks())
	t.Cleanup(snapshotInterfaceUses())

	require.NoError(t, RegisterSourceAddress(SourceAddressRegistration{
		Name:                    "test-vrf-listener-client",
		Path:                    "fixtures/svcclient[*]",
		Service:                 "svc client",
		Feature:                 "a svc client",
		Effect:                  "client is skipped",
		SupportsNetworkInstance: true,
		Target:                  func(_ *Tree, key string) string { return key },
		Listener: &ListenerSourceSpec{
			ServicePath: "fixtures svc",
			Listeners: func(_ *Tree) []ListenerCandidate {
				return []ListenerCandidate{
					{Name: "pub", IP: "192.0.2.1"},
					{Name: "oob", IP: "198.51.100.1", NetworkInstance: "mgmt"},
					{Name: "oob2", IP: "198.51.100.2", NetworkInstance: "mgmt"},
				}
			},
		},
	}))

	buildTree := func(sourceAddr, sourceListener, inst string) *Tree {
		tree := NewTree()
		entry := NewTree()
		if sourceAddr != "" {
			entry.Set("source-address", sourceAddr)
		}
		if sourceListener != "" {
			entry.Set("source-listener", sourceListener)
		}
		if inst != "" {
			entry.Set("network-instance", inst)
		}
		tree.GetOrCreateContainer("fixtures").AddListEntry("svcclient", "192.0.2.50", entry)
		return tree
	}

	// Default instance sees only "pub", so source-address listener succeeds unambiguously.
	errs, err := ValidateCustomSections(buildTree("listener", "", ""))
	require.NoError(t, err)
	require.Empty(t, errs)

	// Named instance "mgmt" sees "oob" and "oob2" (not "pub"), so listener is ambiguous.
	_, err = ValidateCustomSections(buildTree("listener", "", "mgmt"))
	require.ErrorIs(t, err, ErrCustomValidation)
	require.ErrorContains(t, err, "oob, oob2")
	require.NotContains(t, err.Error(), "pub")

	// Named instance "red" has no listeners at all.
	_, err = ValidateCustomSections(buildTree("listener", "", "red"))
	require.ErrorIs(t, err, ErrCustomValidation)
	require.ErrorContains(t, err, "matches no non-wildcard")

	// Named source-listener in matching instance succeeds.
	errs, err = ValidateCustomSections(buildTree("", "oob", "mgmt"))
	require.NoError(t, err)
	require.Empty(t, errs)

	// Cross-instance source-listener ("pub" in default referenced from mgmt) is refused.
	_, err = ValidateCustomSections(buildTree("", "pub", "mgmt"))
	require.ErrorIs(t, err, ErrCustomValidation)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "want opererr.Error, got %v", err)
	assert.Contains(t, refusal.Problem(), "fixtures svcclient 192.0.2.50: source-listener pub belongs to network-instance default, not mgmt")
	assert.Contains(t, refusal.Fix(), "network-instance default")

	// Cross-instance source-listener ("oob" in mgmt referenced from default) is refused.
	_, err = ValidateCustomSections(buildTree("", "oob", ""))
	require.ErrorIs(t, err, ErrCustomValidation)
	assert.Contains(t, err.Error(), "source-listener oob belongs to network-instance mgmt, not default")
}
