// Design: docs/architecture/firewall/firewall-domain-group.md -- restored answers fence earlier lookups.
// Related: restore_inputs.go -- decoding and selecting saved answers.

package domain

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/firewall"
)

// VALIDATES: AC-7 keeps restored answers and their stored deadline even when an earlier DNS reply arrives later.
// PREVENTS: a pre-restore refresh replacing the accepted cache, extending its TTL, or logging an address change.
func TestDomainLiveRestoreFencesEarlierDNSReply(t *testing.T) {
	plug, _ := newTestPlugin(t, oneGroupConfig(), nil)
	now := time.Now().UTC().Truncate(time.Second)
	want := resolvedName{Addresses: []string{"192.0.2.2"}, Status: "NOERROR", ResolvedAt: now, ExpiresAt: now.Add(time.Hour)}
	other := resolvedName{Status: "NOERROR", ResolvedAt: now, ExpiresAt: now.Add(2 * time.Hour)}
	entered := make(chan struct{})
	answer := make(chan struct{}, 1)
	t.Cleanup(func() { close(answer) })
	plug.resolve = func(ctx context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		close(entered)
		select {
		case <-answer:
			return []string{"192.0.2.1"}, 60, "NOERROR", nil
		case <-ctx.Done():
			return nil, 0, "", ctx.Err()
		}
	}

	refresh := make(chan error, 1)
	go func() {
		_, err := plug.resolveAndRecord(v4Key())
		refresh <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("previous lookup never reached its authority")
	}

	cfg := oneGroupConfig()
	v6 := nameKey{group: "cdn", name: "a.invalid", family: familyV6}
	require.NoError(t, plug.prepareRestore(t.Context(), "restore", cfg, map[nameKey]resolvedName{v4Key(): want, v6: other}))
	_, seen := plug.cache.get(v4Key())
	assert.False(t, seen, "preparing keeps the current cache private from restored data")
	require.NoError(t, plug.applyRestore(t.Context(), "restore"))
	require.NoError(t, plug.commitRestore(t.Context(), "restore"))
	_, _, err := plug.clearDomainGroup([]string{"cdn"})
	require.Error(t, err, "clearing waits for the outer restore decision")
	// The store owner promotes the staged values before completing the live transaction.
	raw, err := json.Marshal(want)
	require.NoError(t, err)
	require.NoError(t, plug.cache.keys.WriteKey(storedAnswerKey(v4Key()), raw))
	require.NoError(t, plug.completeRestore(t.Context(), "restore", true))
	answer <- struct{}{}
	select {
	case err := <-refresh:
		require.Error(t, err, "the earlier answer lost its publication generation")
	case <-time.After(5 * time.Second):
		t.Fatal("previous refresh did not return after its authority replied")
	}
	got, seen := plug.cache.get(v4Key())
	require.True(t, seen)
	assert.Equal(t, want, got)
	saved, err := plug.cache.keys.ReadKey(storedAnswerKey(v4Key()))
	require.NoError(t, err)
	assert.JSONEq(t, string(raw), string(saved))
	unit, due, scheduled := plug.sched.nextDue()
	require.True(t, scheduled)
	assert.Equal(t, v4Key(), unit)
	assert.Equal(t, want.ExpiresAt, due)
	changes, err := plug.changeLog.records(0)
	require.NoError(t, err)
	assert.Empty(t, changes)
}

// VALIDATES: AC-7 resumes ordinary DNS publication after the restored answers outlast an outage.
// PREVENTS: an accepted restore leaving the refresh worker permanently fenced or the firewall sets and stored records stale.
func TestDomainLiveRestoreResumesRefreshWhenAuthorityReturns(t *testing.T) {
	ctx := t.Context()
	backend := useRecordingBackend(t)
	registerRestoredDomainFilter(t)
	cfg := oneGroupConfig()
	plug, authority := newTestPlugin(t, cfg, make(map[string]answer))
	const previous4, previous6 = "192.0.2.8", "2001:db8::8"
	const current4, current6 = "192.0.2.44", "2001:db8::44"
	v6 := nameKey{group: "cdn", name: "a.invalid", family: familyV6}
	units := []struct {
		key      nameKey
		set      string
		previous string
		current  string
	}{
		{key: v4Key(), set: "domain_v4_cdn", previous: previous4, current: current4},
		{key: v6, set: "domain_v6_cdn", previous: previous6, current: current6},
	}
	resolvedAt := time.Unix(1_700_000_000, 0).UTC()
	saved := make(map[nameKey]resolvedName, len(units))
	for _, unit := range units {
		saved[unit.key] = resolvedName{
			Addresses: []string{unit.previous}, Status: "SERVFAIL", ResolvedAt: resolvedAt,
			FailingSince: resolvedAt.Add(time.Minute), ExpiresAt: resolvedAt.Add(2 * time.Minute),
		}
		authority.byName[stubKey(unit.key.name, unit.key.family.qtype)] = answer{err: assert.AnError}
	}
	require.NoError(t, plug.prepareRestore(ctx, "restore", cfg, saved))
	require.NoError(t, plug.applyRestore(ctx, "restore"))
	require.NoError(t, plug.commitRestore(ctx, "restore"))
	for key, value := range saved {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		require.NoError(t, plug.cache.keys.WriteKey(storedAnswerKey(key), raw))
	}
	// Install the initial saved contributions, as the coordinator's merged batch does.
	require.NoError(t, plug.applyTables())
	require.NoError(t, plug.completeRestore(ctx, "restore", true))
	for _, unit := range units {
		plug.refreshOne(unit.key)
	}
	before := appliedRestoreDomainSets(backend.applied())
	for _, unit := range units {
		require.Equal(t, []firewall.SetElement{{Value: unit.previous}}, before[unit.set])
		authority.byName[stubKey(unit.key.name, unit.key.family.qtype)] = answer{records: []string{unit.current}, ttl: 300, status: "NOERROR"}
		plug.refreshOne(unit.key)
	}
	after := appliedRestoreDomainSets(backend.applied())
	for _, unit := range units {
		assert.Equal(t, []firewall.SetElement{{Value: unit.current}}, after[unit.set])
		raw, err := plug.cache.keys.ReadKey(storedAnswerKey(unit.key))
		require.NoError(t, err)
		answer, err := decodeSavedAnswer(raw, unit.key.family)
		require.NoError(t, err)
		assert.Equal(t, []string{unit.current}, answer.Addresses)
		assert.Equal(t, "NOERROR", answer.Status)
		assert.True(t, answer.FailingSince.IsZero())
		assert.True(t, answer.ExpiresAt.After(saved[unit.key].ExpiresAt))
	}
}

func appliedRestoreDomainSets(tables []firewall.Table) map[string][]firewall.SetElement {
	sets := make(map[string][]firewall.SetElement)
	for _, table := range tables {
		if table.Name != "ze_filter" {
			continue
		}
		for _, set := range table.Sets {
			sets[set.Name] = set.Elements
		}
	}
	return sets
}
