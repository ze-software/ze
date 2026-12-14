// Design: docs/architecture/firewall/firewall-domain-group.md -- saved empty answers remain enforceable.
// Related: domain.go -- verify, configure, refreshOne and refreshGroupNow.

package domain

import (
	"errors"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// VALIDATES: AC-2 keeps both empty sets and their expiry after startup and a failed refresh.
// PREVENTS: treating an authoritative empty group like a missing answer and dropping its rules.
func TestDomainKeepsCompleteAuthoritativeEmptyRecords(t *testing.T) {
	backend := useRecordingBackend(t)
	registerRestoredDomainFilter(t)
	cfg := oneGroupConfig()
	outage := errors.New("DNS authority is offline")
	plug, _ := newTestPlugin(t, cfg, map[string]answer{
		stubKey("a.invalid", mdns.TypeA):    {err: outage},
		stubKey("a.invalid", mdns.TypeAAAA): {err: outage},
	})
	when := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	answer := resolvedName{ResolvedAt: when, ExpiresAt: when.Add(15 * time.Minute), Status: "NXDOMAIN"}
	v6 := nameKey{group: "cdn", name: "a.invalid", family: familyV6}
	require.NoError(t, plug.cache.put(v4Key(), answer))
	require.Error(t, plug.verify(cfg), "a missing family does not authorize an empty policy")
	require.NoError(t, plug.cache.put(v6, answer))

	assert.NoError(t, plug.verify(cfg), "both families have a recorded, authoritative answer")
	require.NoError(t, plug.configure(cfg))
	assertDomainEmptySets(t, backend.applied())

	changed, err := plug.refreshGroupNow(cfg.groups[0])
	require.ErrorIs(t, err, outage)
	assert.Zero(t, changed)
	assertDomainEmptySets(t, backend.applied())
	for _, key := range []nameKey{v4Key(), v6} {
		got, seen := plug.cache.get(key)
		require.True(t, seen)
		assert.Equal(t, answer.ResolvedAt, got.ResolvedAt)
		assert.Equal(t, answer.ExpiresAt, got.ExpiresAt)
		assert.True(t, got.failing())
	}
}

// VALIDATES: AC-2 programs both sets when the scheduled refresh completes an empty group.
// PREVENTS: waiting for an address change to program the already-complete empty policy.
func TestDomainRefreshCompletesAuthoritativeEmptyGroup(t *testing.T) {
	backend := useRecordingBackend(t)
	registerRestoredDomainFilter(t)
	cfg := oneGroupConfig()
	plug, _ := newTestPlugin(t, cfg, nil)
	require.NoError(t, plug.cache.put(v4Key(), resolvedName{ResolvedAt: time.Now(), Status: "NOERROR"}))
	require.NoError(t, plug.configure(cfg))
	require.Empty(t, backend.applied(), "the second family is still unknown")

	plug.refreshOne(nameKey{group: "cdn", name: "a.invalid", family: familyV6})
	assertDomainEmptySets(t, backend.applied())
}

func registerRestoredDomainFilter(t *testing.T) {
	t.Helper()
	const baseOwner = "restore-domain-test-rules"
	tables, err := firewall.ParseFirewallConfig(`{"firewall":{"table":{"filter":{"family":"inet","chain":{"input":{
		"type":"filter","hook":"input","priority":"0","policy":"drop",
		"term":{"from-cdn":{"when":{"source-domain-group":"cdn"},"then":{"accept":""}}}
	}}}}}}`, policygroup.FromSection(map[string]any{}))
	require.NoError(t, err)
	require.NoError(t, firewall.RegisterTables(baseOwner, tables))
	t.Cleanup(func() { require.NoError(t, firewall.RegisterTables(baseOwner, nil)) })
}

func assertDomainEmptySets(t *testing.T, tables []firewall.Table) {
	t.Helper()
	sets := make(map[string][]firewall.SetElement)
	ruleSets := make(map[string]firewall.SetType)
	for _, table := range tables {
		if table.Name != "ze_filter" {
			continue
		}
		for _, set := range table.Sets {
			sets[set.Name] = set.Elements
		}
		for _, chain := range table.Chains {
			for _, term := range chain.Terms {
				for _, match := range term.Matches {
					if provided, ok := match.(firewall.MatchInSet); ok {
						ruleSets[provided.SetName] = provided.ProvidedType
					}
				}
			}
		}
	}
	for name, family := range map[string]firewall.SetType{"domain_v4_cdn": firewall.SetTypeIPv4, "domain_v6_cdn": firewall.SetTypeIPv6} {
		assert.Contains(t, sets, name)
		assert.Empty(t, sets[name])
		assert.Equal(t, family, ruleSets[name], "the matching rule for %s must stay in the policy", name)
	}
}
