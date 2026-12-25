package redistribute

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// mainTable is the routing table of the default network instance.
const mainTable = networkinstance.DefaultTableID

type stubConsumer struct {
	name      string
	injected  []RouteEntry
	withdrawn []string
}

func (s *stubConsumer) Name() string { return s.name }

func (s *stubConsumer) InjectRoute(_ context.Context, _ family.Family, entry RouteEntry) {
	s.injected = append(s.injected, entry)
}

func (s *stubConsumer) WithdrawRoute(_ context.Context, _ family.Family, removal RouteRemoval) error {
	prefix := removal.Prefix
	s.withdrawn = append(s.withdrawn, prefix)
	return nil
}

// TestRegisterConsumer verifies consumer registration and lookup.
//
// VALIDATES: RegisterConsumer stores consumer, LookupConsumer retrieves it.
// PREVENTS: Registered consumers lost or returned with wrong name.
func TestRegisterConsumer(t *testing.T) {
	c := &stubConsumer{name: "test-register"}
	require.NoError(t, RegisterConsumer(mainTable, c))

	got, ok := LookupConsumer(mainTable, "test-register")
	require.True(t, ok)
	assert.Equal(t, "test-register", got.Name())
}

// TestLookupConsumer verifies lookup returns false for missing names.
//
// VALIDATES: LookupConsumer returns false for unregistered name.
// PREVENTS: Panic or incorrect match on unknown consumer.
func TestLookupConsumer(t *testing.T) {
	_, ok := LookupConsumer(mainTable, "nonexistent-consumer")
	assert.False(t, ok)
}

// TestConsumerKeysSorted verifies the sorted list of consumers.
//
// VALIDATES: ConsumerKeys returns all registered names of a table sorted.
// PREVENTS: Missing or unsorted names.
func TestConsumerKeysSorted(t *testing.T) {
	require.NoError(t, RegisterConsumer(mainTable, &stubConsumer{name: "test-z-consumer"}))
	require.NoError(t, RegisterConsumer(mainTable, &stubConsumer{name: "test-a-consumer"}))

	aIdx, zIdx := -1, -1
	for i, key := range ConsumerKeys() {
		if key == (ConsumerKey{Table: mainTable, Name: "test-a-consumer"}) {
			aIdx = i
		}
		if key == (ConsumerKey{Table: mainTable, Name: "test-z-consumer"}) {
			zIdx = i
		}
	}
	require.NotEqual(t, -1, aIdx, "test-a-consumer not found")
	require.NotEqual(t, -1, zIdx, "test-z-consumer not found")
	assert.True(t, aIdx < zIdx, "names not sorted: a at %d, z at %d", aIdx, zIdx)
}

// TestRegisterConsumerConflict verifies that re-registering the same name returns an error.
//
// VALIDATES: RegisterConsumer rejects duplicate names.
// PREVENTS: Silent overwrite of existing consumer.
func TestRegisterConsumerConflict(t *testing.T) {
	require.NoError(t, RegisterConsumer(mainTable, &stubConsumer{name: "test-conflict"}))
	err := RegisterConsumer(mainTable, &stubConsumer{name: "test-conflict"})
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrConsumerConflict)
}

// TestReregisterConsumerRewires is the isis-11 regression: re-registering the
// same consumer name must REWIRE to the new consumer instance rather than fail.
// On an SDK reconnect OnStarted re-fires with a fresh engine; a plain
// RegisterConsumer would return ErrConsumerConflict and redistribution into the
// destination protocol would silently stop for the new instance.
//
// VALIDATES: ReregisterConsumer replaces the existing consumer under the same
// name (no error) and LookupConsumer then returns the NEW instance.
// PREVENTS: Redistribution silently dropping after an engine recreate because
// the second registration failed and the stale consumer stayed wired.
func TestReregisterConsumerRewires(t *testing.T) {
	first := &stubConsumer{name: "test-rewire"}
	second := &stubConsumer{name: "test-rewire"}

	// First registration: nothing to replace.
	require.False(t, ReregisterConsumer(mainTable, first))
	got, ok := LookupConsumer(mainTable, "test-rewire")
	require.True(t, ok)
	require.Same(t, first, got)

	// Re-register the same name with a new instance: must rewire, not fail.
	require.True(t, ReregisterConsumer(mainTable, second), "expected replaced=true on rewire")
	got, ok = LookupConsumer(mainTable, "test-rewire")
	require.True(t, ok)
	require.Same(t, second, got, "lookup must return the NEW consumer after rewire")

	// Routes delivered after the rewire reach the new instance, not the stale one.
	got.InjectRoute(context.Background(), family.IPv4Unicast, RouteEntry{Prefix: "10.0.0.0/24"})
	assert.Len(t, second.injected, 1, "new consumer should receive the route")
	assert.Empty(t, first.injected, "stale consumer must not receive routes after rewire")
}

// TestUnregisterConsumerMatchesInstanceOnly proves UnregisterConsumer removes
// a consumer only when it is the exact instance currently registered under
// (table, name), never dropping a newer replacement or another table's consumer.
//
// VALIDATES: spec-vrf-4g R-3 -- UnregisterConsumer(table, c) removes c on exact
// instance match, returns false on nil/table-0/absent/mismatched replacement,
// and leaves other tables untouched.
// PREVENTS: a closing VRF teardown dropping a newer replacement consumer
// installed under the same (table, name) key, or cross-table unregistration.
func TestUnregisterConsumerMatchesInstanceOnly(t *testing.T) {
	const (
		name     = "test-unregister-match"
		redTable = uint32(1001)
	)
	first := &stubConsumer{name: name}
	second := &stubConsumer{name: name}
	inMain := &stubConsumer{name: name}

	assert.False(t, UnregisterConsumer(redTable, nil), "nil consumer must return false")
	assert.False(t, UnregisterConsumer(0, first), "table 0 must return false")
	assert.False(t, UnregisterConsumer(redTable, first), "absent key must return false")

	ReregisterConsumer(mainTable, inMain)
	t.Cleanup(func() { UnregisterConsumer(mainTable, inMain) })
	ReregisterConsumer(redTable, first)
	t.Cleanup(func() {
		UnregisterConsumer(redTable, first)
		UnregisterConsumer(redTable, second)
	})

	// Replacing first with second: unregistering the stale first must NOT drop second.
	require.True(t, ReregisterConsumer(redTable, second))
	assert.False(t, UnregisterConsumer(redTable, first), "stale consumer must not unregister its replacement")
	got, ok := LookupConsumer(redTable, name)
	require.True(t, ok, "replacement consumer must remain registered")
	require.Same(t, second, got)

	// Unregistering second removes redTable only and leaves mainTable intact.
	assert.True(t, UnregisterConsumer(redTable, second), "exact registered consumer must unregister")
	assert.False(t, UnregisterConsumer(redTable, second), "second unregister must return false")
	_, ok = LookupConsumer(redTable, name)
	assert.False(t, ok, "redTable consumer must be absent after unregister")

	gotMain, ok := LookupConsumer(mainTable, name)
	require.True(t, ok, "mainTable consumer must remain unaffected")
	require.Same(t, inMain, gotMain)
}
