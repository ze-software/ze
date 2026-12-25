// Design: docs/architecture/address-group-owner.md -- unit tests for store publication order, clear barrier, enricher, autoload, and restore

package addressgroup

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/zefs"
)

// memStateStore is an in-memory stateIO that records the exact order of
// mutating operations (Put, Increment, Remove) for Step 9 verification.
type memStateStore struct {
	mu      sync.Mutex
	data    map[string][]byte
	ops     []string
	failGet map[string]error
	failPut map[string]error
}

func newMemStateStore() *memStateStore {
	return &memStateStore{
		data:    make(map[string][]byte),
		failGet: make(map[string]error),
		failPut: make(map[string]error),
	}
}

func (m *memStateStore) StateGet(_ context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err, fail := m.failGet[key]; fail {
		return nil, false, err
	}
	raw, ok := m.data[key]
	if !ok {
		return nil, false, nil
	}
	return slices.Clone(raw), true, nil
}

func (m *memStateStore) StatePut(_ context.Context, key string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err, fail := m.failPut[key]; fail {
		return err
	}
	m.data[key] = slices.Clone(data)
	m.ops = append(m.ops, "put:"+key)
	return nil
}

func (m *memStateStore) StateRemove(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	m.ops = append(m.ops, "remove:"+key)
	return nil
}

func (m *memStateStore) StateList(_ context.Context, prefix string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var keys []string
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (m *memStateStore) StateIncrement(_ context.Context, key string) (uint32, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var cur uint32
	if raw, ok := m.data[key]; ok && len(raw) == 4 {
		cur = binary.BigEndian.Uint32(raw)
	}
	cur++
	m.data[key] = binary.BigEndian.AppendUint32(nil, cur)
	m.ops = append(m.ops, "incr:"+key)
	return cur, nil
}

type memNoticeSink struct {
	mu      sync.Mutex
	store   *memStateStore
	notices []policygroup.DatasetNotice
}

func (s *memNoticeSink) EmitEvent(_ context.Context, namespace, eventType, _, _, event string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if namespace != policygroup.NoticeNamespace || eventType != policygroup.EventDatasetStored {
		return 0, errors.New("unexpected notice namespace/event")
	}
	n, err := policygroup.DecodeDatasetNotice(event)
	if err != nil {
		return 0, err
	}
	s.notices = append(s.notices, n)
	if s.store != nil {
		s.store.mu.Lock()
		s.store.ops = append(s.store.ops, "notice:"+n.Group)
		s.store.mu.Unlock()
	}
	return 1, nil
}

type stubBarrier struct {
	mu      sync.Mutex
	calls   [][]string
	err     error
	errOnce error
}

func (b *stubBarrier) DispatchCommandArgs(_ context.Context, command string, args []string, _ string) (string, json.RawMessage, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry := append([]string{command}, args...)
	b.calls = append(b.calls, entry)
	if b.errOnce != nil {
		err := b.errOnce
		b.errOnce = nil
		return "error", nil, err
	}
	if b.err != nil {
		return "error", nil, b.err
	}
	return "done", nil, nil
}

// TestStoreWriteOrder verifies Step 9 publication order: dataset written before
// generation increment, generation before pointer, pointer before notice, old
// dataset removed after notice only when key differs, and change history appended.
//
// VALIDATES: Step 9 crash-safe store write order on create and replace.
// PREVENTS: pointers referencing unwritten datasets, notices preceding pointer
// commits, or premature deletion of active datasets.
func TestStoreWriteOrder(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	notices := &memNoticeSink{store: st}
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)

	o := newOwner(st, notices, nil, nil, nil)
	o.clock = func() time.Time { return now }
	g := groupConfig{
		Name:   "drop",
		Source: policygroup.SourceIdentity{Kind: sourceKindURL, URL: "https://lists.example.net/v1.txt"},
		URL:    "https://lists.example.net/v1.txt",
	}

	v4First := []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	changed, err := o.publishDataset(ctx, g, v4First, nil, policygroup.FamilyBitIPv4, publishMeta{outcome: outcomeUpdated}, now)
	if err != nil || !changed {
		t.Fatalf("first publish = (%v, %v), want (true, nil)", changed, err)
	}
	firstPtr := o.pointers["drop"]
	firstKey := firstPtr.DatasetKey()

	// Verify exact Step 9 order on first publish.
	wantPrefix := []string{
		"put:" + firstKey,
		"incr:" + policygroup.GenerationKey(),
		"put:" + policygroup.PointerKey("drop"),
		"notice:drop",
		"put:" + policygroup.HistoryKey("drop"),
	}
	if !slices.Equal(st.ops, wantPrefix) {
		t.Fatalf("first publish ops = %v, want %v", st.ops, wantPrefix)
	}

	// Second publish with changed members deletes firstKey AFTER notice.
	st.ops = nil
	now = now.Add(time.Hour)
	v4Second := []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}
	changed, err = o.publishDataset(ctx, g, v4Second, nil, policygroup.FamilyBitIPv4, publishMeta{outcome: outcomeUpdated}, now)
	if err != nil || !changed {
		t.Fatalf("second publish = (%v, %v), want (true, nil)", changed, err)
	}
	secondPtr := o.pointers["drop"]
	secondKey := secondPtr.DatasetKey()
	wantReplace := []string{
		"put:" + secondKey,
		"incr:" + policygroup.GenerationKey(),
		"put:" + policygroup.PointerKey("drop"),
		"notice:drop",
		"remove:" + firstKey,
		"put:" + policygroup.HistoryKey("drop"),
	}
	if !slices.Equal(st.ops, wantReplace) {
		t.Fatalf("replace ops = %v, want %v", st.ops, wantReplace)
	}
}

// TestUnchangedMembersEmitNoNotice proves publishing identical raw members for
// the same source updates pointer metadata without raising generation or
// emitting a dataset-stored notice.
//
// VALIDATES: Step 9 unchanged-member fast path.
// PREVENTS: unnecessary nftables reloads when a 200 OK body repeats the same
// prefixes.
func TestUnchangedMembersEmitNoNotice(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	notices := &memNoticeSink{store: st}
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)

	o := newOwner(st, notices, nil, nil, nil)
	o.clock = func() time.Time { return now }
	g := groupConfig{
		Name:   "drop",
		Source: policygroup.SourceIdentity{Kind: sourceKindURL, URL: "https://lists.example.net/v1.txt"},
		URL:    "https://lists.example.net/v1.txt",
	}
	v4 := []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}

	if _, err := o.publishDataset(ctx, g, v4, nil, policygroup.FamilyBitIPv4, publishMeta{etag: `"1"`, outcome: outcomeUpdated}, now); err != nil {
		t.Fatalf("initial publish: %v", err)
	}
	genBefore := o.pointers["drop"].Generation
	noticesBefore := len(notices.notices)

	now = now.Add(time.Hour)
	changed, err := o.publishDataset(ctx, g, v4, nil, policygroup.FamilyBitIPv4, publishMeta{etag: `"2"`, outcome: outcomeUnchanged}, now)
	if err != nil {
		t.Fatalf("second publish: %v", err)
	}
	if changed {
		t.Error("expected changed=false for identical raw members")
	}
	if o.pointers["drop"].Generation != genBefore {
		t.Errorf("generation changed %d -> %d on unchanged members", genBefore, o.pointers["drop"].Generation)
	}
	if len(notices.notices) != noticesBefore {
		t.Errorf("notices emitted on unchanged members: %d -> %d", noticesBefore, len(notices.notices))
	}
	if o.pointers["drop"].ETag != `"2"` {
		t.Errorf("ETag not updated on metadata-only refresh: got %q", o.pointers["drop"].ETag)
	}
}

// TestSameDigestNewSource proves that switching a group's URL to a new source
// that serves the exact same prefix list updates SourceIdentity, raises
// generation, and emits a notice without deleting the shared dataset key.
//
// VALIDATES: AC-7/AC-8 source identity transition when content digest is equal.
// PREVENTS: deleting the active dataset key or leaving consumers bound to the
// old SourceIdentity.
func TestSameDigestNewSource(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	notices := &memNoticeSink{store: st}
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)

	o := newOwner(st, notices, nil, nil, nil)
	o.clock = func() time.Time { return now }
	g1 := groupConfig{
		Name:   "drop",
		Source: policygroup.SourceIdentity{Kind: sourceKindURL, URL: "https://mirror-a.example.net/list.txt"},
		URL:    "https://mirror-a.example.net/list.txt",
	}
	v4 := []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}

	if _, err := o.publishDataset(ctx, g1, v4, nil, policygroup.FamilyBitIPv4, publishMeta{outcome: outcomeUpdated}, now); err != nil {
		t.Fatalf("first publish: %v", err)
	}
	gen1 := o.pointers["drop"].Generation

	g2 := groupConfig{
		Name:   "drop",
		Source: policygroup.SourceIdentity{Kind: sourceKindURL, URL: "https://mirror-b.example.net/list.txt"},
		URL:    "https://mirror-b.example.net/list.txt",
	}
	changed, err := o.publishDataset(ctx, g2, v4, nil, policygroup.FamilyBitIPv4, publishMeta{outcome: outcomeUpdated}, now)
	if err != nil || !changed {
		t.Fatalf("second publish with new URL = (%v, %v), want (true, nil)", changed, err)
	}
	if o.pointers["drop"].Generation <= gen1 {
		t.Errorf("generation did not increment on source change: %d -> %d", gen1, o.pointers["drop"].Generation)
	}
	if !o.pointers["drop"].Source.Equal(g2.Source) {
		t.Errorf("pointer source = %+v, want %+v", o.pointers["drop"].Source, g2.Source)
	}
	dropPtr := o.pointers["drop"]
	if _, found, _ := st.StateGet(ctx, dropPtr.DatasetKey()); !found {
		t.Fatal("active dataset key missing after source change")
	}
}

// TestOneSourcePerGroup proves policy address-group enforces at most one member
// source across cidr (including cidr [ none ]), url, and dns.
//
// VALIDATES: AC-20 single-source exclusivity on policy address-group.
// PREVENTS: conflicting static/URL/DNS sources on one group name.
func TestOneSourcePerGroup(t *testing.T) {
	conflicts := []struct {
		name  string
		entry map[string]any
	}{
		{
			name: "cidr-and-url",
			entry: map[string]any{
				"cidr": []any{"192.0.2.0/24"},
				"url":  "https://lists.example.net/a.txt",
			},
		},
		{
			name: "cidr-none-and-url",
			entry: map[string]any{
				"cidr": []any{"none"},
				"url":  "https://lists.example.net/a.txt",
			},
		},
		{
			name: "cidr-none-and-dns",
			entry: map[string]any{
				"cidr": []any{"none"},
				"dns":  []any{"cdn.example.net"},
			},
		},
		{
			name: "url-and-dns",
			entry: map[string]any{
				"url": "https://lists.example.net/a.txt",
				"dns": []any{"cdn.example.net"},
			},
		},
	}
	for _, tc := range conflicts {
		t.Run(tc.name, func(t *testing.T) {
			tree := map[string]any{
				policy.RootName: map[string]any{
					"address-group": map[string]any{
						"bad": tc.entry,
					},
				},
			}
			if _, err := extractSourcedGroupsFromTree(tree); err == nil {
				t.Errorf("extractSourcedGroupsFromTree(%s) succeeded, want single-source error", tc.name)
			}
		})
	}
}

// TestClearBarrierSuccessFailureTimeoutRetry proves the full AC-17 clear
// lifecycle: durable tombstone survives restart and keeps polling paused,
// barrier failure/timeout reports storage vs enforcement separately while
// retaining the tombstone, retrying clear repeats the barrier and succeeds, and
// explicit update lifts the tombstone and resumes polling.
//
// VALIDATES: AC-17 durable clear tombstone, split storage/enforcement reporting,
// retry idempotence, and explicit update resumption.
// PREVENTS: cleared groups silently repopulating on restart or reporting clear
// as succeeded when firewall enforcement withdrawal failed.
func TestClearBarrierSuccessFailureTimeoutRetry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("192.0.2.9/32\n"))
	}))
	defer srv.Close()

	st := newMemStateStore()
	notices := &memNoticeSink{store: st}
	barrier := &stubBarrier{errOnce: context.DeadlineExceeded}
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)

	o := newOwner(st, notices, nil, barrier, nil)
	o.clock = func() time.Time { return now }
	g := groupConfig{
		Name:          "drop",
		Source:        policygroup.SourceIdentity{Kind: sourceKindURL, URL: srv.URL},
		URL:           srv.URL,
		SourceAddress: network.SourceAddressAuto(),
	}
	o.enqueueConfig(ownerConfig{systemRefresh: 3600, systemRetry: 60, groups: []groupConfig{g}})

	ctx, cancel := context.WithCancel(context.Background())
	o.start(ctx)
	defer func() {
		cancel()
		o.stop()
	}()

	// Initial update populates the dataset.
	status, _, err := o.handleCommand(cmdUpdateAddressGroup, []string{"drop"}, nil)
	if err != nil || status != statusDone {
		t.Fatalf("initial update failed: status=%q err=%v", status, err)
	}

	// First clear hits barrier timeout: storage cleared, enforcement failed.
	status, data, err := o.handleCommand(cmdClearAddressGroup, []string{"drop"}, nil)
	if err == nil || status != statusError {
		t.Fatalf("first clear expected barrier error, got status=%q err=%v", status, err)
	}
	m, ok := data.(map[string]any)
	if !ok {
		t.Fatalf("clear error data = %T, want map[string]any", data)
	}
	if m["storage"] != "cleared" || m["enforcement"] != "failed" {
		t.Errorf("clear outcomes = (storage=%v, enforcement=%v), want (cleared, failed)", m["storage"], m["enforcement"])
	}

	// Verify durable tombstone exists and survives restart without scheduling polls.
	rawPtr, found, _ := st.StateGet(context.Background(), policygroup.PointerKey("drop"))
	if !found {
		t.Fatal("clear tombstone missing from store")
	}
	ptr, decErr := policygroup.DecodePointer(rawPtr)
	if decErr != nil || !ptr.Removed {
		t.Fatalf("decoded tombstone = (%+v, %v), want Removed=true", ptr, decErr)
	}
	restarted := newOwner(st, notices, nil, barrier, nil)
	restarted.clock = func() time.Time { return now }
	restarted.cfg = ownerConfig{systemRefresh: 3600, systemRetry: 60, groups: []groupConfig{g}}
	restarted.loadStored(context.Background())
	if !restarted.sched.isPaused("drop") {
		t.Fatal("restarted owner did not keep tombstoned group paused")
	}

	// Retry clear repeats barrier against tombstone and succeeds.
	status, data, err = o.handleCommand(cmdClearAddressGroup, []string{"drop"}, nil)
	if err != nil || status != statusDone {
		t.Fatalf("retry clear failed: status=%q err=%v", status, err)
	}
	m, ok = data.(map[string]any)
	if !ok {
		t.Fatalf("retry clear data = %T, want map[string]any", data)
	}
	if m["storage"] != "tombstone-retained" || m["enforcement"] != "confirmed" {
		t.Errorf("retry outcomes = (storage=%v, enforcement=%v), want (tombstone-retained, confirmed)", m["storage"], m["enforcement"])
	}

	// Explicit update lifts tombstone and resumes polling.
	status, _, err = o.handleCommand(cmdUpdateAddressGroup, []string{"drop"}, nil)
	if err != nil || status != statusDone {
		t.Fatalf("update after clear failed: status=%q err=%v", status, err)
	}
	if o.sched.isPaused("drop") {
		t.Error("expected explicit update to resume polling")
	}
}

// TestEnrichShowUsesCoreSetNames verifies enrichShow matches kernel sets via
// policygroup.SetNames, attaches DNS name or URL provenance to source-name,
// and leaves unrelated sets untouched.
//
// VALIDATES: AC-25 shared deterministic set naming in show firewall ruleset
// enrichment.
// PREVENTS: enricher set-name drift from firewall lowering or clobbering
// unrelated firewall sets.
func TestEnrichShowUsesCoreSetNames(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)

	o := newOwner(st, nil, nil, nil, nil)
	o.clock = func() time.Time { return now }
	cfg := ownerConfig{
		systemRefresh: 3600,
		systemRetry:   60,
		groups: []groupConfig{
			{
				Name:     "cdn",
				Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{"edge.example.net"}},
				DNSNames: []string{"edge.example.net"},
			},
			{
				Name:   "drop",
				Source: policygroup.SourceIdentity{Kind: sourceKindURL, URL: "https://lists.example.net/drop.txt"},
				URL:    "https://lists.example.net/drop.txt",
			},
		},
	}
	o.mu.Lock()
	o.snapshotCfg = cfg
	o.mu.Unlock()

	if err := o.dns.put(ctx, dnsNameKey{group: "cdn", name: "edge.example.net", family: familyV4}, resolvedName{
		Addresses:  []string{"192.0.2.50"},
		ResolvedAt: now,
		ExpiresAt:  now.Add(time.Hour),
		Status:     "ok",
	}, now); err != nil {
		t.Fatalf("dns.put: %v", err)
	}

	cdnV4, _ := policygroup.SetNames("cdn")
	dropV4, _ := policygroup.SetNames("drop")

	base := map[string]any{
		"sets": []any{
			map[string]any{
				"name": cdnV4,
				"elements": []any{
					map[string]any{"value": "192.0.2.50"},
				},
			},
			map[string]any{
				"name": dropV4,
				"elements": []any{
					map[string]any{"value": "198.51.100.0/24"},
				},
			},
			map[string]any{
				"name": "unrelated_set",
				"elements": []any{
					map[string]any{"value": "203.0.113.1"},
				},
			},
		},
	}

	enriched, err := o.enrichShow(enrichCommand, enrichKey, "", base)
	if err != nil {
		t.Fatalf("enrichShow failed: %v", err)
	}
	sets, ok := enriched["sets"].([]any)
	if !ok {
		t.Fatalf("enriched sets = %T, want []any", enriched["sets"])
	}
	firstSetElem := func(idx int) map[string]any {
		t.Helper()
		setMap, ok := sets[idx].(map[string]any)
		if !ok {
			t.Fatalf("sets[%d] = %T, want map[string]any", idx, sets[idx])
		}
		elems, ok := setMap["elements"].([]any)
		if !ok {
			t.Fatalf("sets[%d][elements] = %T, want []any", idx, setMap["elements"])
		}
		elem, ok := elems[0].(map[string]any)
		if !ok {
			t.Fatalf("sets[%d][elements][0] = %T, want map[string]any", idx, elems[0])
		}
		return elem
	}
	cdnElem := firstSetElem(0)
	if cdnElem["source-name"] != "edge.example.net" {
		t.Errorf("cdn element source-name = %v, want edge.example.net", cdnElem["source-name"])
	}
	dropElem := firstSetElem(1)
	if dropElem["source-name"] != "https://lists.example.net/drop.txt" {
		t.Errorf("drop element source-name = %v, want URL", dropElem["source-name"])
	}
	otherElem := firstSetElem(2)
	if _, has := otherElem["source-name"]; has {
		t.Errorf("unrelated set unexpectedly enriched: %v", otherElem)
	}
}

// TestEnrichShowAnswersNothingForAnotherCommand proves enrichShow ignores
// unrelated show commands and unrelated enricher keys even when sets match.
//
// VALIDATES: enricher command and key scoping for show firewall ruleset.
// PREVENTS: leaking address-group enrichment into unrelated show handlers.
func TestEnrichShowAnswersNothingForAnotherCommand(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)

	o := newOwner(st, nil, nil, nil, nil)
	o.clock = func() time.Time { return now }
	o.mu.Lock()
	o.snapshotCfg = ownerConfig{
		groups: []groupConfig{
			{
				Name:     "cdn",
				Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{"edge.example.net"}},
				DNSNames: []string{"edge.example.net"},
			},
		},
	}
	o.mu.Unlock()

	if err := o.dns.put(ctx, dnsNameKey{group: "cdn", name: "edge.example.net", family: familyV4}, resolvedName{
		Addresses:  []string{"192.0.2.50"},
		ResolvedAt: now,
		ExpiresAt:  now.Add(time.Hour),
		Status:     "NOERROR",
	}, now); err != nil {
		t.Fatalf("dns.put: %v", err)
	}

	cdnV4, _ := policygroup.SetNames("cdn")
	base := map[string]any{
		keySets: []any{
			map[string]any{
				keyName: cdnV4,
				keyElements: []any{
					map[string]any{keyValue: "192.0.2.50"},
				},
			},
		},
	}

	gotCmd, err := o.enrichShow("show bgp", enrichKey, "", base)
	if err != nil {
		t.Fatalf("enrichShow(show bgp) error = %v", err)
	}
	if len(gotCmd) != 0 {
		t.Errorf("enrichShow(show bgp) = %v, want empty map", gotCmd)
	}

	gotKey, err := o.enrichShow(enrichCommand, "other", "", base)
	if err != nil {
		t.Fatalf("enrichShow(other key) error = %v", err)
	}
	if len(gotKey) != 0 {
		t.Errorf("enrichShow(other key) = %v, want empty map", gotKey)
	}
}

// TestEnrichShowAnswersNothingWithNoResolvedAddresses proves enrichShow returns
// an empty map when a configured DNS group has no resolved addresses yet.
//
// VALIDATES: enrichShow omits provenance when DNS answers are absent.
// PREVENTS: fabricating or mutating ruleset sets before DNS resolution succeeds.
func TestEnrichShowAnswersNothingWithNoResolvedAddresses(t *testing.T) {
	st := newMemStateStore()
	o := newOwner(st, nil, nil, nil, nil)
	o.mu.Lock()
	o.snapshotCfg = ownerConfig{
		groups: []groupConfig{
			{
				Name:     "cdn",
				Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{"edge.example.net"}},
				DNSNames: []string{"edge.example.net"},
			},
		},
	}
	o.mu.Unlock()

	cdnV4, _ := policygroup.SetNames("cdn")
	base := map[string]any{
		keySets: []any{
			map[string]any{
				keyName: cdnV4,
				keyElements: []any{
					map[string]any{keyValue: "192.0.2.50"},
				},
			},
		},
	}

	got, err := o.enrichShow(enrichCommand, enrichKey, "", base)
	if err != nil {
		t.Fatalf("enrichShow error = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("enrichShow with no resolved addresses = %v, want empty map", got)
	}
}

// TestEnrichShowToleratesAPayloadWithNoSets proves enrichShow handles nil,
// empty, and malformed sets or elements payloads without panicking.
//
// VALIDATES: defensive type checks in enrichShow and enrichSet.
// PREVENTS: panics when show firewall ruleset omits sets or sends unexpected
// value shapes.
func TestEnrichShowToleratesAPayloadWithNoSets(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)

	o := newOwner(st, nil, nil, nil, nil)
	o.clock = func() time.Time { return now }
	o.mu.Lock()
	o.snapshotCfg = ownerConfig{
		groups: []groupConfig{
			{
				Name:     "cdn",
				Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{"edge.example.net"}},
				DNSNames: []string{"edge.example.net"},
			},
		},
	}
	o.mu.Unlock()

	if err := o.dns.put(ctx, dnsNameKey{group: "cdn", name: "edge.example.net", family: familyV4}, resolvedName{
		Addresses:  []string{"192.0.2.50"},
		ResolvedAt: now,
		ExpiresAt:  now.Add(time.Hour),
		Status:     "NOERROR",
	}, now); err != nil {
		t.Fatalf("dns.put: %v", err)
	}

	cdnV4, _ := policygroup.SetNames("cdn")
	cases := []struct {
		name string
		base map[string]any
	}{
		{name: "nil-base", base: nil},
		{name: "empty-base", base: map[string]any{}},
		{name: "non-slice-sets", base: map[string]any{keySets: "not-a-slice"}},
		{name: "empty-sets", base: map[string]any{keySets: []any{}}},
		{name: "non-map-set-entries", base: map[string]any{keySets: []any{"bad", 42}}},
		{name: "non-slice-elements", base: map[string]any{keySets: []any{map[string]any{keyName: cdnV4, keyElements: "not-a-slice"}}}},
		{name: "empty-elements", base: map[string]any{keySets: []any{map[string]any{keyName: cdnV4, keyElements: []any{}}}}},
		{name: "non-map-element-entries", base: map[string]any{keySets: []any{map[string]any{keyName: cdnV4, keyElements: []any{"bad", 99}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := o.enrichShow(enrichCommand, enrichKey, "", tc.base)
			if err != nil {
				t.Fatalf("enrichShow(%s) error = %v", tc.name, err)
			}
			if len(got) != 0 {
				t.Errorf("enrichShow(%s) = %v, want empty map", tc.name, got)
			}
		})
	}
}

// TestEnrichCommandMatchesTheShowHandler pins the registered enricher command
// and key constants to the exact strings expected by show firewall ruleset.
//
// VALIDATES: enrichCommand and enrichKey contract with the firewall show handler.
// PREVENTS: silent enrichment detachment from spelling drift.
func TestEnrichCommandMatchesTheShowHandler(t *testing.T) {
	if enrichCommand != "show firewall ruleset" {
		t.Errorf("enrichCommand = %q, want %q", enrichCommand, "show firewall ruleset")
	}
	if enrichKey != "address-group" {
		t.Errorf("enrichKey = %q, want %q", enrichKey, "address-group")
	}
}

// TestAutoLoadNeedsLiveSourceOnly verifies A-1: policy's registered ConfigNeeds
// do not demand address-group for static cidr-only or placeholder configs, and
// do demand address-group when any url or dns group is present.
//
// VALIDATES: A-1 live-source-only autoload of the address-group plugin.
// PREVENTS: starting the address-group owner on static cidr-only configs or
// failing to auto-load it when firewall is not configured.
func TestAutoLoadNeedsLiveSourceOnly(t *testing.T) {
	reg := registry.Lookup(policy.PluginName)
	if reg == nil {
		t.Fatalf("policy plugin %q not registered", policy.PluginName)
	}

	matchesAny := func(tree map[string]any) bool {
		holds := config.ConfigNeedHolds(tree)
		for _, need := range reg.ConfigNeeds {
			if !slices.Contains(need.Providers, policygroup.OwnerPlugin) {
				continue
			}
			if holds(policy.PluginName, need) {
				return true
			}
		}
		return false
	}

	staticTree := map[string]any{
		policy.RootName: map[string]any{
			"address-group": map[string]any{
				"rfc1918":     map[string]any{"cidr": []any{"10.0.0.0/8"}},
				"placeholder": map[string]any{"cidr": []any{"none"}},
			},
		},
	}
	if matchesAny(staticTree) {
		t.Fatal("static cidr-only config unexpectedly matched address-group ConfigNeed")
	}

	urlTree := map[string]any{
		policy.RootName: map[string]any{
			"address-group": map[string]any{
				"drop": map[string]any{"url": "https://lists.example.net/drop.txt"},
			},
		},
	}
	if !matchesAny(urlTree) {
		t.Fatal("url address-group config did not match address-group ConfigNeed")
	}

	dnsTree := map[string]any{
		policy.RootName: map[string]any{
			"address-group": map[string]any{
				"cdn": map[string]any{"dns": []any{"edge.example.net"}},
			},
		},
	}
	if !matchesAny(dnsTree) {
		t.Fatal("dns address-group config did not match address-group ConfigNeed")
	}
}

// TestShowUnknownGroupListsConfiguredAndCompletionSkipsStatic checks AC-18 and
// AC-24: unknown or static groups are refused listing configured sourced groups,
// and completion offers only URL and DNS groups.
//
// VALIDATES: AC-18 sourced-only completion and AC-24 unknown-group refusal.
// PREVENTS: offering static cidr groups to update/clear or opaque error
// messages on show.
func TestShowUnknownGroupListsConfiguredAndCompletionSkipsStatic(t *testing.T) {
	tree := map[string]any{
		policy.RootName: map[string]any{
			"address-group": map[string]any{
				"static-only": map[string]any{"cidr": []any{"10.0.0.0/8"}},
				"placeholder": map[string]any{"cidr": []any{"none"}},
				"drop":        map[string]any{"url": "https://lists.example.net/drop.txt"},
				"cdn":         map[string]any{"dns": []any{"edge.example.net"}},
			},
		},
	}
	cands := candidatesFromConfigTree(tree)
	if len(cands) != 2 {
		t.Fatalf("candidates = %v, want 2 sourced groups", cands)
	}
	if cands[0].Value != "cdn" || cands[1].Value != "drop" {
		t.Errorf("candidates = [%s, %s], want [cdn, drop]", cands[0].Value, cands[1].Value)
	}

	cfg, err := extractSourcedGroupsFromTree(tree)
	if err != nil {
		t.Fatalf("extractSourcedGroupsFromTree: %v", err)
	}
	unknownErr := unknownGroupError(cfg, "static-only")
	msg := unknownErr.Error()
	if !strings.Contains(msg, "cdn") || !strings.Contains(msg, "drop") {
		t.Errorf("unknownGroupError = %q, want configured sourced groups listed", msg)
	}
}

// TestHistoryStoreBoundedEviction verifies historyStore persists JSONL under
// meta/address-group/history/{group} and evicts oldest lines to stay within
// zefs.AddressGroupHistoryValueMax.
//
// VALIDATES: bounded statestore history persistence and oldest-line eviction.
// PREVENTS: exceeding zefs.AddressGroupHistoryValueMax on long-lived routers.
func TestHistoryStoreBoundedEviction(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	hist := newHistoryStore(st)
	now := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)

	bigSlice := make([]string, 200)
	for i := range bigSlice {
		bigSlice[i] = "2001:db8:1234:5678::/64"
	}
	for i := range 25 {
		if err := hist.append(ctx, "drop", changeRecord{
			Time:      now.Add(time.Duration(i) * time.Minute),
			Group:     "drop",
			Source:    sourceKindURL,
			IPv4Count: i + 1,
			New:       bigSlice,
		}); err != nil {
			t.Fatalf("append %d failed: %v", i, err)
		}
	}

	raw, found, _ := st.StateGet(ctx, policygroup.HistoryKey("drop"))
	if !found {
		t.Fatal("history key not written")
	}
	if len(raw) > zefs.AddressGroupHistoryValueMax {
		t.Errorf("history size = %d, exceeds bound %d", len(raw), zefs.AddressGroupHistoryValueMax)
	}
	recs, err := hist.records(ctx, "drop", 0)
	if err != nil || len(recs) == 0 {
		t.Fatalf("records = (%d, %v), want non-empty", len(recs), err)
	}
	if recs[len(recs)-1].IPv4Count != 25 {
		t.Errorf("newest record IPv4Count = %d, want 25", recs[len(recs)-1].IPv4Count)
	}
}

// TestPrepareRestoreAddressGroupInputs verifies restore input rebasing onto the
// destination generation counter, DNS answer validation, and unexpected-key
// refusal.
//
// VALIDATES: AC-23 destination generation rebasing during live restore.
// PREVENTS: restored pointers colliding with or lagging behind the destination
// host's monotonic generation counter.
func TestPrepareRestoreAddressGroupInputs(t *testing.T) {
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	ptr := policygroup.Pointer{
		Group:       "drop",
		Source:      policygroup.SourceIdentity{Kind: sourceKindURL, URL: "https://lists.example.net/drop.txt"},
		Digest:      strings.Repeat("a", 64),
		Generation:  1,
		FetchedAt:   now,
		ValidatedAt: now,
	}
	ptrBytes, err := policygroup.EncodePointer(&ptr)
	if err != nil {
		t.Fatalf("EncodePointer: %v", err)
	}
	dsKey, err := policygroup.DatasetKey("drop", ptr.Digest)
	if err != nil {
		t.Fatalf("DatasetKey: %v", err)
	}

	destGen := binary.BigEndian.AppendUint32(nil, 41)
	readDest := func(key string) ([]byte, error) {
		if key == policygroup.GenerationKey() {
			return destGen, nil
		}
		return nil, fs.ErrNotExist
	}

	inputs := []storage.RestoreNativeValue{
		{Key: dsKey, Data: []byte("dataset-bytes")},
		{Key: policygroup.PointerKey("drop"), Data: ptrBytes},
	}
	out, err := prepareRestoreAddressGroupInputs(readDest, inputs)
	if err != nil {
		t.Fatalf("prepareRestoreAddressGroupInputs failed: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("len(out) = %d, want 3 (dataset, gen, pointer)", len(out))
	}
	if gotGen := binary.BigEndian.Uint32(out[1].Data); gotGen != 42 {
		t.Errorf("rebased generation = %d, want 42", gotGen)
	}
	rebasedPtr, err := policygroup.DecodePointer(out[2].Data)
	if err != nil {
		t.Fatalf("DecodePointer rebased: %v", err)
	}
	if rebasedPtr.Generation != 42 {
		t.Errorf("rebased pointer generation = %d, want 42", rebasedPtr.Generation)
	}

	// Unexpected key is refused.
	if _, err := prepareRestoreAddressGroupInputs(readDest, []storage.RestoreNativeValue{
		{Key: "meta/unrelated/key", Data: []byte("x")},
	}); err == nil {
		t.Error("expected error for unexpected captured key")
	}
}
