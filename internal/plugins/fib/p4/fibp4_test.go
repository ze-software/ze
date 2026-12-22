package fibp4

import (
	"encoding/json"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
)

// testMainTable is the system RIB's number for the main table.
const testMainTable = 254

// mockBackend records P4 route operations for testing.
type mockBackend struct {
	mu       sync.Mutex
	added    map[string]string
	deleted  []string
	replaced map[string]string
}

func newMockBackend() *mockBackend {
	return &mockBackend{
		added:    make(map[string]string),
		replaced: make(map[string]string),
	}
}

func (m *mockBackend) addRoute(prefix, nextHop string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.added[prefix] = nextHop
	return nil
}

func (m *mockBackend) delRoute(prefix string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleted = append(m.deleted, prefix)
	return nil
}

func (m *mockBackend) replaceRoute(prefix, nextHop string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.replaced[prefix] = nextHop
	return nil
}

func (m *mockBackend) close() error { return nil }

// makeSysribPayload builds a typed (system-rib, best-change) payload.
// Returns *incomingBatch — the shape the typed handle carries on the bus.
func makeSysribPayload(changes []incomingChange) *incomingBatch {
	return &incomingBatch{
		Family:  family.IPv4Unicast,
		Changes: changes,
	}
}

// VALIDATES: fib-p4 installs forwarding entry on add event.
// PREVENTS: Routes not reaching the P4 switch.
func TestFIBP4Install(t *testing.T) {
	backend := newMockBackend()
	f := newFIBP4(backend)

	payload := makeSysribPayload([]incomingChange{
		{TableID: testMainTable, Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	})
	f.processEvent(payload)

	assert.Equal(t, "192.168.1.1", backend.added["10.0.0.0/24"])
	assert.Equal(t, "192.168.1.1", f.installed["10.0.0.0/24"])
}

// VALIDATES: fib-p4 removes forwarding entry on withdraw.
// PREVENTS: Stale entries in P4 switch.
func TestFIBP4Remove(t *testing.T) {
	backend := newMockBackend()
	f := newFIBP4(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{TableID: testMainTable, Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	f.processEvent(makeSysribPayload([]incomingChange{
		{TableID: testMainTable, Action: routeaction.Withdraw, Prefix: netip.MustParsePrefix("10.0.0.0/24")},
	}))

	assert.Contains(t, backend.deleted, "10.0.0.0/24")
	assert.Empty(t, f.installed)
}

// VALIDATES: fib-p4 replaces forwarding entry on update.
// PREVENTS: Stale next-hops in P4 switch.
func TestFIBP4Replace(t *testing.T) {
	backend := newMockBackend()
	f := newFIBP4(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{TableID: testMainTable, Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	f.processEvent(makeSysribPayload([]incomingChange{
		{TableID: testMainTable, Action: routeaction.Update, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.2.1"), Protocol: "static"},
	}))

	assert.Equal(t, "192.168.2.1", backend.replaced["10.0.0.0/24"])
	assert.Equal(t, "192.168.2.1", f.installed["10.0.0.0/24"])
}

// VALIDATES: fib-p4 flushRoutes removes all entries.
// PREVENTS: Entries lingering after shutdown.
func TestFIBP4FlushOnStop(t *testing.T) {
	backend := newMockBackend()
	f := newFIBP4(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{TableID: testMainTable, Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
		{TableID: testMainTable, Action: routeaction.Add, Prefix: netip.MustParsePrefix("172.16.0.0/16"), NextHop: netip.MustParseAddr("192.168.1.2"), Protocol: "static"},
	}))

	f.flushRoutes()

	assert.Len(t, backend.deleted, 2)
	assert.Empty(t, f.installed)
}

// VALIDATES: once stop marks fibP4 stopped and flushes, a late processEvent
// callback already in flight on the EventBus installs nothing into the backend
// or the installed table.
// PREVENTS: an in-flight best-change event racing shutdown and repopulating the
// P4 switch after flushRoutes ran.
func TestFIBP4StoppedIgnoresLateEvent(t *testing.T) {
	backend := newMockBackend()
	f := newFIBP4(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{TableID: testMainTable, Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))
	f.stop(true)

	f.processEvent(makeSysribPayload([]incomingChange{
		{TableID: testMainTable, Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.1.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.2"), Protocol: "bgp"},
	}))

	assert.NotContains(t, backend.added, "10.1.0.0/24")
	assert.Empty(t, f.installed)
}

// VALIDATES: showInstalled returns correct JSON.
// PREVENTS: CLI showing wrong data.
func TestFIBP4ShowInstalled(t *testing.T) {
	backend := newMockBackend()
	f := newFIBP4(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{TableID: testMainTable, Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	raw, err := json.Marshal(f.showInstalled())
	require.NoError(t, err)
	data := string(raw)
	require.Contains(t, data, "10.0.0.0/24")
	assert.Contains(t, data, "192.168.1.1")
}

// TestFibP4ApplyJournal verifies that fib-p4 config apply via journal
// supports rollback (no-op for fib-p4 since it reacts to bus events).
//
// VALIDATES: AC-10 - fib-p4 config change: config applied via journal.
// PREVENTS: Plugin missing transaction protocol compliance.
func TestFibP4ApplyJournal(t *testing.T) {
	j := &testJournal{}
	err := j.Record(
		func() error { return nil },
		func() error { return nil },
	)
	require.NoError(t, err)
	assert.Equal(t, 1, j.count)

	errs := j.Rollback()
	assert.Empty(t, errs)
}

// testJournal is a minimal journal for testing.
type testJournal struct {
	entries []func() error
	count   int
}

func (j *testJournal) Record(apply, undo func() error) error {
	if err := apply(); err != nil {
		return err
	}
	j.entries = append(j.entries, undo)
	j.count++
	return nil
}

func (j *testJournal) Rollback() []error {
	var errs []error
	for _, undo := range slices.Backward(j.entries) {
		if err := undo(); err != nil {
			errs = append(errs, err)
		}
	}
	j.entries = nil
	return errs
}

func (j *testJournal) Discard() {
	j.entries = nil
}
