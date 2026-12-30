// Design: docs/architecture/fleet-config.md -- bounded hub-side audit recording and hub-wide visibility
// Related: managed_relay_refusals.go -- relayRefusalRecorder, ObserveRelayRefusal, RecordRelayRefusal
// Related: audit.go -- ManagedAuditStore, auditEntryAuthorized

package hub

import (
	"net"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type relayRefusalScheduled struct {
	id       uint64
	deadline time.Time
	fn       func()
	stopped  bool
}

type relayRefusalFakeClock struct {
	mu     sync.Mutex
	now    time.Time
	nextID uint64
	timers []*relayRefusalScheduled
}

func newRelayRefusalFakeClock(t0 time.Time) *relayRefusalFakeClock {
	return &relayRefusalFakeClock{now: t0.UTC()}
}

func (c *relayRefusalFakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *relayRefusalFakeClock) Sleep(time.Duration) {}

func (c *relayRefusalFakeClock) After(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.AfterFunc(d, func() { ch <- c.Now() })
	return ch
}

func (c *relayRefusalFakeClock) AfterFunc(d time.Duration, f func()) clock.Timer {
	item := c.scheduleAfter(d, f)
	return &relayRefusalFakeTimer{clk: c, item: item}
}

func (c *relayRefusalFakeClock) scheduleAfter(d time.Duration, f func()) *relayRefusalScheduled {
	c.mu.Lock()
	c.nextID++
	item := &relayRefusalScheduled{
		id:       c.nextID,
		deadline: c.now.Add(d),
		fn:       f,
	}
	c.timers = append(c.timers, item)
	c.mu.Unlock()
	return item
}

func (c *relayRefusalFakeClock) NewTimer(d time.Duration) clock.Timer {
	ch := make(chan time.Time, 1)
	item := c.scheduleAfter(d, func() {
		select {
		case ch <- c.Now():
		default:
		}
	})
	return &relayRefusalFakeTimer{clk: c, item: item, ch: ch}
}

func (c *relayRefusalFakeClock) NewTicker(time.Duration) clock.Ticker {
	return &relayRefusalFakeTicker{ch: make(chan time.Time)}
}

func (c *relayRefusalFakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	var ready []*relayRefusalScheduled
	var pending []*relayRefusalScheduled
	for _, item := range c.timers {
		if item.stopped {
			continue
		}
		if !now.Before(item.deadline) {
			ready = append(ready, item)
			continue
		}
		pending = append(pending, item)
	}
	c.timers = pending
	c.mu.Unlock()

	sort.Slice(ready, func(i, j int) bool {
		if ready[i].deadline.Equal(ready[j].deadline) {
			return ready[i].id < ready[j].id
		}
		return ready[i].deadline.Before(ready[j].deadline)
	})
	for _, item := range ready {
		if item.fn != nil {
			item.fn()
		}
	}
}

type relayRefusalFakeTimer struct {
	clk  *relayRefusalFakeClock
	item *relayRefusalScheduled
	ch   chan time.Time
}

func (t *relayRefusalFakeTimer) Stop() bool {
	t.clk.mu.Lock()
	defer t.clk.mu.Unlock()
	if t.item.stopped {
		return false
	}
	t.item.stopped = true
	return true
}

func (t *relayRefusalFakeTimer) Reset(d time.Duration) bool {
	t.clk.mu.Lock()
	defer t.clk.mu.Unlock()
	wasActive := !t.item.stopped
	t.item.stopped = false
	t.item.deadline = t.clk.now.Add(d)
	return wasActive
}

func (t *relayRefusalFakeTimer) C() <-chan time.Time { return t.ch }

type relayRefusalFakeTicker struct{ ch chan time.Time }

func (t *relayRefusalFakeTicker) Stop()               {}
func (t *relayRefusalFakeTicker) C() <-chan time.Time { return t.ch }

// VALIDATES: spec-fleet-9 AC-8 pre-relay refusal bounds, count summaries,
// account bucketing, hub stop flush, invalid device name filtering, entry
// visibility without a device, and non-blocking drop under full audit queue.
func TestRelayRefusalRecorder(t *testing.T) {
	t.Parallel()

	t.Run("hourly limit notice count summary exact 24 and independent second account", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
		clk := newRelayRefusalFakeClock(t0)

		var mu sync.Mutex
		var got []FleetAuditEntry
		rec := newRelayRefusalRecorder(clk, func(e FleetAuditEntry) bool {
			mu.Lock()
			got = append(got, e)
			mu.Unlock()
			return true
		})

		recordFor := func(actor, dev string) {
			rec.Record(actor, FleetAuditEntry{
				Type:    FleetAuditCommandRelay,
				Device:  dev,
				Actor:   actor,
				Surface: "cli",
				Outcome: FleetAuditOutcomeDenied,
				Summary: "refused",
				Metadata: map[string]string{
					"op-id": "1",
				},
			})
		}

		// 24th entry carries notice + refusal-limit-until; 25..27 are counted only.
		for range 27 {
			recordFor("alice", "edge-01")
		}
		mu.Lock()
		require.Len(t, got, 24)
		assert.Empty(t, got[22].Metadata["refusal-limit-until"])
		assert.Contains(t, got[23].Summary, "only counted until")
		assert.Equal(t, t0.Add(time.Hour).Format(time.RFC3339), got[23].Metadata["refusal-limit-until"])
		mu.Unlock()

		// Advance 30m: bob starts an independent window; exactly 24 entries for bob.
		clk.Advance(30 * time.Minute)
		for range 24 {
			recordFor("bob", "edge-01")
		}
		mu.Lock()
		require.Len(t, got, 48)
		mu.Unlock()

		// Advance 30m -> alice's 1h ends, emitting 1 summary entry (counted=3).
		clk.Advance(30 * time.Minute)
		mu.Lock()
		require.Len(t, got, 49)
		summary := got[48]
		assert.Empty(t, summary.Device)
		assert.Equal(t, "alice", summary.Actor)
		assert.Equal(t, FleetAuditOutcomeDenied, summary.Outcome)
		assert.Equal(t, "3", summary.Metadata["counted-refusals"])
		assert.Equal(t, t0.Format(time.RFC3339), summary.Metadata["window-start"])
		assert.Equal(t, t0.Add(time.Hour).Format(time.RFC3339), summary.Metadata["window-end"])
		mu.Unlock()

		// Advance 30m -> bob's 1h ends with 0 dropped -> no count entry emitted.
		clk.Advance(30 * time.Minute)
		mu.Lock()
		assert.Len(t, got, 49)
		mu.Unlock()
	})

	t.Run("257th accounts share overflow and empty caller stays distinct from literal unknown", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
		clk := newRelayRefusalFakeClock(t0)

		var got []FleetAuditEntry
		rec := newRelayRefusalRecorder(clk, func(e FleetAuditEntry) bool {
			got = append(got, e)
			return true
		})

		// Empty account name uses unnamed bucket; literal "unknown" gets its own bucket.
		for range 25 {
			rec.Record("", FleetAuditEntry{Type: FleetAuditCommandRelay, Actor: "unknown", Outcome: FleetAuditOutcomeDenied})
		}
		rec.Record("unknown", FleetAuditEntry{Type: FleetAuditCommandRelay, Actor: "unknown", Outcome: FleetAuditOutcomeDenied})
		require.Len(t, got, 25, "literal unknown must have an independent 24-entry bucket")

		// Fill remaining 254 tracked named buckets (unnamed + "unknown" + 254 = 256).
		for i := range RelayRefusalMaxTrackedAccounts - 2 {
			var b textbuf.Buffer
			b.Str("acct-").Int(int64(i))
			rec.Record(b.String(), FleetAuditEntry{Type: FleetAuditCommandRelay, Actor: b.String(), Outcome: FleetAuditOutcomeDenied})
		}

		beforeOverflow := len(got)
		// 257th and 258th share one overflow window (24 listed total across both, rest counted).
		for range 15 {
			rec.Record("overflow-a", FleetAuditEntry{Type: FleetAuditCommandRelay, Actor: "overflow-a", Outcome: FleetAuditOutcomeDenied})
		}
		for range 15 {
			rec.Record("overflow-b", FleetAuditEntry{Type: FleetAuditCommandRelay, Actor: "overflow-b", Outcome: FleetAuditOutcomeDenied})
		}
		assert.Equal(t, beforeOverflow+24, len(got))

		rec.Stop()
		// Expected 2 count entries: unnamed bucket (1 dropped) + shared overflow (6 dropped).
		var countEntries []FleetAuditEntry
		for _, e := range got[beforeOverflow+24:] {
			if e.Metadata["counted-refusals"] != "" {
				countEntries = append(countEntries, e)
			}
		}
		require.Len(t, countEntries, 2)
		actors := []string{countEntries[0].Actor, countEntries[1].Actor}
		assert.ElementsMatch(t, []string{"unknown", "multiple-accounts"}, actors)
		for _, ce := range countEntries {
			if ce.Actor == "multiple-accounts" {
				assert.Equal(t, "multiple-accounts", ce.Metadata["scope"])
				assert.Equal(t, "6", ce.Metadata["counted-refusals"])
			} else {
				assert.Equal(t, "1", ce.Metadata["counted-refusals"])
			}
		}
	})

	t.Run("admission and observer share bound, sent request excluded, stop flushes, invalid device dropped", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clk := newRelayRefusalFakeClock(t0)

		srv, err := NewManagedServer(ManagedServerConfig{
			Authority:  newTestCA(t),
			Clock:      clk,
			ReadConfig: func(string) ([]byte, error) { return []byte(""), nil },
			Listeners: []ManagedListener{{
				Addr:    "127.0.0.1:0",
				Clients: map[string]string{"edge-01": "secret"},
			}},
		})
		require.NoError(t, err)
		srv.audit.Start(t.Context())

		// Sent request reaching device MuxConn (closed immediately) uses recordRelayAudit,
		// not the 24/hour refusal budget.
		c1, c2 := net.Pipe()
		mc := rpc.NewMuxConn(rpc.NewConn(c1, c1))
		_ = c2.Close()
		srv.mu.Lock()
		srv.devices["edge-01"].conn = mc
		srv.devices["edge-01"].sessionDone = make(chan struct{})
		srv.devices["edge-01"].Relay = ManagedRelayState{
			Grant:   ManagedRelayGranted,
			Profile: "read-only",
			Version: fleet.RelayVersion,
		}
		srv.mu.Unlock()
		sentResp, sentErr := srv.RelayExecute(t.Context(), &RelayExecuteRequest{
			Scope:       allowAllFleetScope(),
			Actor:       "alice",
			Surface:     "cli",
			CommandPath: "request fleet command device run",
			Device:      "edge-01",
			Class:       FleetRelayClassRead,
			Command:     "show fleet",
		})
		require.NoError(t, sentErr)
		require.NotNil(t, sentResp)
		_ = mc.Close()

		// Take device offline so subsequent RelayExecute refusals never reach a device.
		srv.mu.Lock()
		srv.devices["edge-01"].conn = nil
		srv.mu.Unlock()

		// Mix 12 hub admission refusals + 13 observed refusals = 25 refusals for alice.
		for range 12 {
			resp, execErr := srv.RelayExecute(t.Context(), &RelayExecuteRequest{
				Scope:       allowAllFleetScope(),
				Actor:       "alice",
				Surface:     "cli",
				CommandPath: "request fleet command device run",
				Device:      "edge-01",
				Class:       FleetRelayClassRead,
				Command:     "show fleet",
			})
			require.NoError(t, execErr)
			require.NotNil(t, resp)
		}
		for i := range 13 {
			dev := "edge-01"
			if i == 0 {
				dev = "invalid/device name"
			}
			srv.ObserveRelayRefusal(RelayRefusalReport{
				Path:     "request fleet command device run",
				Device:   dev,
				Username: "alice",
				Surface:  "ssh",
				Kind:     "authorization",
			})
		}

		// Stop server flushes relayRefusals BEFORE stopping audit store.
		srv.Stop()
		all := srv.Audit().Query(allowAllFleetScope(), FleetAuditQuery{})
		// Expect 1 sent + 24 listed refusals + 1 flushed count summary = 26 entries.
		require.Len(t, all, 26)
		// Newest entry is the flushed count summary for 1 omitted refusal.
		assert.Empty(t, all[0].Device)
		assert.Equal(t, "1", all[0].Metadata["counted-refusals"])
		// First observed refusal carried invalid device name and must omit Device.
		foundOmittedDevice := false
		for _, e := range all {
			if e.Surface == "ssh" && e.Device == "" && e.Metadata["counted-refusals"] == "" {
				foundOmittedDevice = true
			}
		}
		assert.True(t, foundOmittedDevice, "invalid device name must not be stored")
	})

	t.Run("entries without device respect unrestricted scope on populated and empty hub", func(t *testing.T) {
		t.Parallel()
		store, err := NewManagedAuditStore(ManagedAuditStoreConfig{
			Store: storage.CreateMemory(),
		})
		require.NoError(t, err)
		store.Start(t.Context())
		defer store.Stop()

		require.True(t, store.Append(FleetAuditEntry{
			Type:    FleetAuditCommandRelay,
			Device:  "",
			Actor:   "alice",
			Surface: "hub",
			Outcome: FleetAuditOutcomeDenied,
			Summary: "count summary",
		}))
		require.True(t, store.Append(FleetAuditEntry{
			Type:    FleetAuditCommandRelay,
			Device:  "edge-01",
			Actor:   "alice",
			Surface: "cli",
			Outcome: FleetAuditOutcomeDenied,
			Summary: "edge-01 entry",
		}))
		require.NoError(t, store.Flush(t.Context()))

		polStore := authz.NewStore()
		polStore.AddProfile(authz.Profile{
			Name: "all-devices",
			Run: authz.Section{
				Default: authz.Deny,
				Entries: []authz.Entry{
					{Number: 10, Action: authz.Allow, Match: fleetAuditShowCommand},
					{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name .*$", Regex: true},
				},
			},
		})
		polStore.AddProfile(authz.Profile{
			Name: "prefix-edge",
			Run: authz.Section{
				Default: authz.Deny,
				Entries: []authz.Entry{
					{Number: 10, Action: authz.Allow, Match: fleetAuditShowCommand},
					{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
				},
			},
		})
		polStore.AddProfile(authz.Profile{
			Name: "except-edge-02",
			Run: authz.Section{
				Default: authz.Deny,
				Entries: []authz.Entry{
					{Number: 10, Action: authz.Deny, Match: "show fleet device | limit name edge-02"},
					{Number: 20, Action: authz.Allow, Match: fleetAuditShowCommand},
					{Number: 30, Action: authz.Allow, Match: "^show fleet device \\| limit name .*$", Regex: true},
				},
			},
		})
		polStore.AssignProfiles("full-user", []string{"all-devices"})
		polStore.AssignProfiles("prefix-user", []string{"prefix-edge"})
		polStore.AssignProfiles("except-user", []string{"except-edge-02"})
		sa := authz.StoreAuthorizer{Store: polStore}

		store.SetKnownDevices(func() []string { return []string{"edge-01", "edge-02"} })
		fullScope := ResolveFleetDeviceScope(&testFleetScopeCtx{auth: sa, username: "full-user"})
		assert.Len(t, store.Query(fullScope, FleetAuditQuery{}), 2, "unrestricted user sees both hub and device entries")

		prefixScope := ResolveFleetDeviceScope(&testFleetScopeCtx{auth: sa, username: "prefix-user"})
		prefixEntries := store.Query(prefixScope, FleetAuditQuery{})
		require.Len(t, prefixEntries, 1)
		assert.Equal(t, "edge-01", prefixEntries[0].Device)

		unsupportedScope := ResolveFleetDeviceScope(&testFleetScopeCtx{auth: &unsupportedScopeAuthorizer{}, username: "full-user"})
		assert.Empty(t, store.Query(unsupportedScope, FleetAuditQuery{}))

		exceptScope := ResolveFleetDeviceScope(&testFleetScopeCtx{auth: sa, username: "except-user"})
		exceptEntriesPopulated := store.Query(exceptScope, FleetAuditQuery{})
		require.Len(t, exceptEntriesPopulated, 1, "denied on populated hub holding edge-02")
		assert.Equal(t, "edge-01", exceptEntriesPopulated[0].Device)

		store.SetKnownDevices(nil)
		exceptEntriesEmpty := store.Query(exceptScope, FleetAuditQuery{})
		assert.Len(t, exceptEntriesEmpty, 2, "empty hub sees hub entry when all except edge-02 are allowed")
	})

	t.Run("full audit queue drops refusal immediately and increments QueueDropped", func(t *testing.T) {
		t.Parallel()
		store, err := NewManagedAuditStore(ManagedAuditStoreConfig{
			Store: storage.CreateMemory(),
		})
		require.NoError(t, err)
		// Do not Start yet so queue stays filled to capacity (1024).
		for range FleetAuditQueueSize {
			require.True(t, store.Append(FleetAuditEntry{
				Type:    FleetAuditCommandRelay,
				Device:  "edge-01",
				Actor:   "filler",
				Surface: "cli",
				Outcome: FleetAuditOutcomeDenied,
			}))
		}

		srv := &ManagedServer{audit: store, relay: newManagedHubRelay()}
		srv.relayRefusals = newRelayRefusalRecorder(nil, srv.RecordAudit)

		done := make(chan struct{})
		go func() {
			defer close(done)
			srv.ObserveRelayRefusal(RelayRefusalReport{
				Path:     "request fleet command device run",
				Device:   "edge-01",
				Username: "alice",
				Surface:  "cli",
				Kind:     "authorization",
			})
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("ObserveRelayRefusal blocked on full audit queue")
		}
		assert.GreaterOrEqual(t, store.Health().QueueDropped, uint64(1))
	})
}
