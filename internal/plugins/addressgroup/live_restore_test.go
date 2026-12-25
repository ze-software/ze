// Design: docs/architecture/address-group-owner.md -- unit tests for live restore fencing, adoption, and negative DNS records
// Related: live_restore.go -- Prepare/Apply/Complete restore lifecycle and worker fencing
// Related: restore_inputs.go -- destination generation rebasing and DNS record validation

package addressgroup

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	testRestoreDNSGroup = "cdn"
	testRestoreURLGroup = "drop"
	testRestoreDNSName  = "a.invalid"
	testRestoreID       = "restore-tx-1"
)

// buildEncodedDataset encodes a raw dataset and returns its key, digest hex, and bytes.
func buildEncodedDataset(t *testing.T, in policygroup.DatasetInput) (dsKey, digestHex string, raw []byte) {
	t.Helper()
	ds, err := policygroup.NewDataset(in)
	if err != nil {
		t.Fatalf("NewDataset(%s): %v", in.Group, err)
	}
	raw = make([]byte, ds.EncodedLen())
	ds.WriteTo(raw, 0)
	digest := policygroup.DatasetDigest(raw)
	digestHex = hex.EncodeToString(digest[:])
	dsKey = zefs.KeyAddressGroupDataset.Key(in.Group, digestHex)
	return dsKey, digestHex, raw
}

func noticeCount(s *memNoticeSink) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.notices)
}

// buildPreparedRestore runs readRestoreScope over stagedValues and returns an
// *ownerRestore ready to attach to o.restore, mirroring registerRestore's Prepare.
func buildPreparedRestore(
	t *testing.T,
	id string,
	cfg ownerConfig,
	stagedValues map[string][]byte,
) *ownerRestore {
	t.Helper()
	staged := newMemStateStore()
	keys := make([]string, 0, len(stagedValues))
	for k, v := range stagedValues {
		staged.data[k] = slices.Clone(v)
		keys = append(keys, k)
	}
	slices.Sort(keys)
	page0, err := json.Marshal(keys)
	if err != nil {
		t.Fatalf("marshal keys page: %v", err)
	}
	prepared, err := readRestoreScope(context.Background(), staged.StateGet, func(_ context.Context, page int) ([]byte, bool, error) {
		if page == 0 {
			return page0, true, nil
		}
		return nil, false, nil
	})
	if err != nil {
		t.Fatalf("readRestoreScope: %v", err)
	}
	prepared.id = id
	prepared.cfg = cfg
	return prepared
}

// promoteRestoreIntoStore runs prepareRestoreAddressGroupInputs against dest
// and writes every rebased native value into dest, simulating the store owner's
// atomic promotion before Complete.
func promoteRestoreIntoStore(t *testing.T, dest *memStateStore, captured map[string][]byte) {
	t.Helper()
	inputs := make([]storage.RestoreNativeValue, 0, len(captured))
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k := range captured {
			if !yield(k) {
				return
			}
		}
	}) {
		inputs = append(inputs, storage.RestoreNativeValue{Key: k, Data: slices.Clone(captured[k])})
	}
	readDest := func(key string) ([]byte, error) {
		raw, found, err := dest.StateGet(context.Background(), key)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fs.ErrNotExist
		}
		return raw, nil
	}
	rebased, err := prepareRestoreAddressGroupInputs(readDest, inputs)
	if err != nil {
		t.Fatalf("prepareRestoreAddressGroupInputs: %v", err)
	}
	for _, rv := range rebased {
		if err := dest.StatePut(context.Background(), rv.Key, rv.Data); err != nil {
			t.Fatalf("promote StatePut(%s): %v", rv.Key, err)
		}
	}
}

// TestLiveRestoreFencesEarlierDNSReply proves an in-flight DNS refresh started
// before fenceRestore cannot overwrite the restored cache, pointer, dataset, or
// schedule, nor emit a stale notice or change-log entry; clear and update are
// refused while restore is held; and pre-restore groups absent from the backup
// are evicted on acceptance.
//
// VALIDATES: live-restore fencing for in-flight DNS lookups and clean adoption.
// PREVENTS: a pre-restore DNS reply racing restore completion and clobbering
// restored addresses or deadlines.
func TestLiveRestoreFencesEarlierDNSReply(t *testing.T) {
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	st := newMemStateStore()
	notices := &memNoticeSink{store: st}

	dnsGroup := groupConfig{
		Name:     testRestoreDNSGroup,
		Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testRestoreDNSName}},
		DNSNames: []string{testRestoreDNSName},
		TTLFloor: 60,
	}
	staleOldGroup := groupConfig{
		Name:   "stale-old",
		Source: policygroup.SourceIdentity{Kind: sourceKindURL, URL: "https://old.example.net/list.txt"},
		URL:    "https://old.example.net/list.txt",
	}

	entered := make(chan struct{})
	var enterOnce sync.Once
	resolveFn := func(ctx context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		enterOnce.Do(func() { close(entered) })
		<-ctx.Done()
		// Return a plausible stale answer as if the reply raced cancellation.
		return []string{"192.0.2.1"}, 60, dns.StatusSuccess.String(), nil
	}

	o := newOwner(st, notices, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	// Seed an old pre-restore group that is absent from the restored backup.
	seedStoredGroup(t, st, staleOldGroup, []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}, now, now, time.Time{})
	o.enqueueConfig(ownerConfig{
		systemRefresh: defaultRefreshInterval,
		systemRetry:   defaultRetryInterval,
		groups:        []groupConfig{dnsGroup, staleOldGroup},
	})

	ctx, cancel := context.WithCancel(context.Background())
	o.start(ctx)
	defer func() {
		cancel()
		o.stop()
	}()

	// Wait until the worker's in-flight DNS lookup for cdn has started.
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight DNS lookup never started")
	}

	// Build restored state for cdn alone with 192.0.2.2 and 1h/2h expiries.
	wantV4 := resolvedName{
		Addresses:  []string{"192.0.2.2"},
		Status:     dns.StatusSuccess.String(),
		ResolvedAt: now,
		ExpiresAt:  now.Add(time.Hour),
	}
	wantV6 := resolvedName{
		Status:     dns.StatusSuccess.String(),
		ResolvedAt: now,
		ExpiresAt:  now.Add(2 * time.Hour),
	}
	v4Key := dnsNameKey{group: testRestoreDNSGroup, name: testRestoreDNSName, family: familyV4}
	v6Key := dnsNameKey{group: testRestoreDNSGroup, name: testRestoreDNSName, family: familyV6}

	dsKey, digestHex, rawDS := buildEncodedDataset(t, policygroup.DatasetInput{
		Group:       testRestoreDNSGroup,
		SourceKind:  sourceKindDNS,
		SourceKey:   dnsGroup.Source.CanonicalKey(),
		RawFamilies: policygroup.FamilyBitIPv4,
		IPv4:        []netip.Prefix{netip.MustParsePrefix("192.0.2.2/32")},
		FetchedAt:   now,
		ValidatedAt: now,
	})
	rawPtr, err := policygroup.EncodePointer(&policygroup.Pointer{
		Group:       testRestoreDNSGroup,
		Source:      dnsGroup.Source,
		Digest:      digestHex,
		Generation:  1,
		FetchedAt:   now,
		ValidatedAt: now,
		LastOutcome: outcomeUpdated,
	})
	if err != nil {
		t.Fatalf("EncodePointer: %v", err)
	}
	rawV4, err := json.Marshal(wantV4)
	if err != nil {
		t.Fatalf("marshal wantV4: %v", err)
	}
	rawV6, err := json.Marshal(wantV6)
	if err != nil {
		t.Fatalf("marshal wantV6: %v", err)
	}

	captured := map[string][]byte{
		dsKey:                                 rawDS,
		policygroup.PointerKey(dnsGroup.Name): rawPtr,
		dnsUnitKey(v4Key):                     rawV4,
		dnsUnitKey(v6Key):                     rawV6,
	}
	restoredCfg := ownerConfig{
		systemRefresh: defaultRefreshInterval,
		systemRetry:   defaultRetryInterval,
		groups:        []groupConfig{dnsGroup},
	}
	prepared := buildPreparedRestore(t, testRestoreID, restoredCfg, captured)

	o.mu.Lock()
	o.restore = prepared
	o.mu.Unlock()

	// Prepare kept the live DNS cache untouched before Apply/Complete.
	if _, seen := o.dns.get(v4Key); seen {
		t.Fatal("prepare must keep restored DNS state private before completion")
	}

	// Apply fences the worker and cancels the in-flight lookup.
	if err := o.fenceRestore(context.Background(), testRestoreID); err != nil {
		t.Fatalf("fenceRestore: %v", err)
	}

	// Clear and update are refused while restore holds publication.
	if _, _, err := o.handleCommand(cmdClearAddressGroup, []string{testRestoreDNSGroup}, nil); !errors.Is(err, errRestoreHoldingAddressGroup) {
		t.Fatalf("clear during restore = %v, want %v", err, errRestoreHoldingAddressGroup)
	}
	if _, _, err := o.handleCommand(cmdUpdateAddressGroup, []string{testRestoreDNSGroup}, nil); !errors.Is(err, errRestoreHoldingAddressGroup) {
		t.Fatalf("update during restore = %v, want %v", err, errRestoreHoldingAddressGroup)
	}

	// Promote rebased restore records into the live store and accept restore.
	promoteRestoreIntoStore(t, st, captured)
	noticesBefore := noticeCount(notices)
	if err := o.completeRestore(context.Background(), testRestoreID, true); err != nil {
		t.Fatalf("completeRestore(accepted=true): %v", err)
	}

	// Verify restored DNS cache, dataset, schedule deadline, and no stale notices/history.
	gotV4, seen := o.dns.get(v4Key)
	if !seen {
		t.Fatal("restored IPv4 DNS answer missing after completeRestore")
	}
	if !slices.Equal(gotV4.Addresses, wantV4.Addresses) || !gotV4.ExpiresAt.Equal(wantV4.ExpiresAt) {
		t.Errorf("restored v4 entry = %+v, want %+v", gotV4, wantV4)
	}
	unit, due, scheduled := o.sched.nextDue()
	if !scheduled {
		t.Fatal("expected restored DNS unit to be scheduled")
	}
	if unit != dnsSchedUnit(v4Key) || !due.Equal(wantV4.ExpiresAt) {
		t.Errorf("nextDue = (%+v, %v), want (%+v, %v)", unit, due, dnsSchedUnit(v4Key), wantV4.ExpiresAt)
	}
	if gotNotices := noticeCount(notices); gotNotices != noticesBefore {
		t.Errorf("stale notice emitted during fenced restore: before=%d after=%d", noticesBefore, gotNotices)
	}
	if recs, err := o.history.records(context.Background(), testRestoreDNSGroup, 0); err != nil || len(recs) != 0 {
		t.Errorf("history after fenced restore = (%+v, %v), want empty", recs, err)
	}
	// Pre-restore group absent from backup was evicted from pointers/datasets.
	ans := o.request(context.Background(), ownerRequest{
		run: func(_ context.Context) commandAnswer {
			_, hasOldPtr := o.pointers[staleOldGroup.Name]
			_, hasOldDS := o.datasets[staleOldGroup.Name]
			if hasOldPtr || hasOldDS {
				return commandAnswer{err: errors.New("stale pre-restore group survived restore")}
			}
			ds, hasNewDS := o.datasets[testRestoreDNSGroup]
			if !hasNewDS || len(ds.IPv4()) != 1 || ds.IPv4()[0] != netip.MustParsePrefix("192.0.2.2/32") {
				return commandAnswer{err: errors.New("restored dataset did not adopt 192.0.2.2/32")}
			}
			return commandAnswer{}
		},
	})
	if ans.err != nil {
		t.Fatal(ans.err)
	}
}

// TestLiveRestoreFencesEarlierURLFetch proves an in-flight URL fetch started
// before fenceRestore is canceled and cannot overwrite the restored URL
// dataset, pointer, or emit a stale notice.
//
// VALIDATES: live-restore fencing for in-flight HTTP URL downloads.
// PREVENTS: a slow pre-restore HTTP response replacing a restored URL list.
func TestLiveRestoreFencesEarlierURLFetch(t *testing.T) {
	now := time.Date(2026, 12, 15, 16, 30, 0, 0, time.UTC)
	entered := make(chan struct{})
	var enterOnce sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enterOnce.Do(func() { close(entered) })
		<-r.Context().Done()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("192.0.2.99/32\n"))
	}))
	defer srv.Close()

	st := newMemStateStore()
	notices := &memNoticeSink{store: st}
	urlGroup := groupConfig{
		Name:          testRestoreURLGroup,
		Source:        policygroup.SourceIdentity{Kind: sourceKindURL, URL: srv.URL},
		URL:           srv.URL,
		SourceAddress: network.SourceAddressAuto(),
	}

	o := newOwner(st, notices, nil, nil, nil)
	o.clock = func() time.Time { return now }
	o.enqueueConfig(ownerConfig{
		systemRefresh: defaultRefreshInterval,
		systemRetry:   defaultRetryInterval,
		groups:        []groupConfig{urlGroup},
	})

	ctx, cancel := context.WithCancel(context.Background())
	o.start(ctx)
	defer func() {
		cancel()
		o.stop()
	}()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight URL fetch never reached test server")
	}

	dsKey, digestHex, rawDS := buildEncodedDataset(t, policygroup.DatasetInput{
		Group:       testRestoreURLGroup,
		SourceKind:  sourceKindURL,
		SourceKey:   urlGroup.Source.CanonicalKey(),
		RawFamilies: policygroup.FamilyBitIPv4,
		IPv4:        []netip.Prefix{netip.MustParsePrefix("198.51.100.2/32")},
		FetchedAt:   now,
		ValidatedAt: now,
	})
	rawPtr, err := policygroup.EncodePointer(&policygroup.Pointer{
		Group:       testRestoreURLGroup,
		Source:      urlGroup.Source,
		Digest:      digestHex,
		Generation:  1,
		FetchedAt:   now,
		ValidatedAt: now,
		LastOutcome: outcomeUpdated,
	})
	if err != nil {
		t.Fatalf("EncodePointer: %v", err)
	}
	captured := map[string][]byte{
		dsKey:                                 rawDS,
		policygroup.PointerKey(urlGroup.Name): rawPtr,
	}
	cfg := ownerConfig{
		systemRefresh: defaultRefreshInterval,
		systemRetry:   defaultRetryInterval,
		groups:        []groupConfig{urlGroup},
	}
	prepared := buildPreparedRestore(t, testRestoreID, cfg, captured)
	o.mu.Lock()
	o.restore = prepared
	o.mu.Unlock()

	if err := o.fenceRestore(context.Background(), testRestoreID); err != nil {
		t.Fatalf("fenceRestore: %v", err)
	}
	if _, _, err := o.handleCommand(cmdClearAddressGroup, []string{testRestoreURLGroup}, nil); !errors.Is(err, errRestoreHoldingAddressGroup) {
		t.Fatalf("clear during URL restore = %v, want %v", err, errRestoreHoldingAddressGroup)
	}

	promoteRestoreIntoStore(t, st, captured)
	noticesBefore := noticeCount(notices)
	if err := o.completeRestore(context.Background(), testRestoreID, true); err != nil {
		t.Fatalf("completeRestore: %v", err)
	}
	if gotNotices := noticeCount(notices); gotNotices != noticesBefore {
		t.Errorf("stale notice emitted for URL restore: before=%d after=%d", noticesBefore, gotNotices)
	}
	stored, err := policygroup.ReadGroup(context.Background(), st, testRestoreURLGroup, urlGroup.Source)
	if err != nil {
		t.Fatalf("ReadGroup after restore: %v", err)
	}
	wantPrefix := []netip.Prefix{netip.MustParsePrefix("198.51.100.2/32")}
	if !slices.Equal(stored.Dataset.IPv4(), wantPrefix) {
		t.Errorf("stored IPv4 after URL restore = %v, want %v", stored.Dataset.IPv4(), wantPrefix)
	}
}

// TestLiveRestoreRejectedPreservesPreviousState proves rejecting a staged
// restore releases the fence, keeps the prior pointers/datasets/DNS answers
// untouched, and allows commands to resume.
//
// VALIDATES: rollback/rejection path of live restore fencing.
// PREVENTS: a rejected restore leaving the owner permanently fenced or
// adopting staged candidate data.
func TestLiveRestoreRejectedPreservesPreviousState(t *testing.T) {
	now := time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC)
	st := newMemStateStore()
	urlGroup := groupConfig{
		Name:   testRestoreURLGroup,
		Source: policygroup.SourceIdentity{Kind: sourceKindURL, URL: "https://lists.example.net/live.txt"},
		URL:    "https://lists.example.net/live.txt",
	}
	seedStoredGroup(t, st, urlGroup, []netip.Prefix{netip.MustParsePrefix("192.0.2.5/32")}, now, now, time.Time{})

	o := newOwner(st, &memNoticeSink{store: st}, nil, nil, nil)
	o.clock = func() time.Time { return now }
	cfg := ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{urlGroup}}
	o.enqueueConfig(cfg)

	ctx, cancel := context.WithCancel(context.Background())
	o.start(ctx)
	defer func() {
		cancel()
		o.stop()
	}()

	// Wait for initial loadStored + publishView.
	ans := o.request(context.Background(), ownerRequest{run: func(_ context.Context) commandAnswer { return commandAnswer{} }})
	if ans.err != nil {
		t.Fatalf("sync worker: %v", ans.err)
	}

	// Stage a different dataset, fence, then reject.
	dsKey, digestHex, rawDS := buildEncodedDataset(t, policygroup.DatasetInput{
		Group:       testRestoreURLGroup,
		SourceKind:  sourceKindURL,
		SourceKey:   urlGroup.Source.CanonicalKey(),
		RawFamilies: policygroup.FamilyBitIPv4,
		IPv4:        []netip.Prefix{netip.MustParsePrefix("198.51.100.9/32")},
		FetchedAt:   now,
		ValidatedAt: now,
	})
	rawPtr, err := policygroup.EncodePointer(&policygroup.Pointer{
		Group:       testRestoreURLGroup,
		Source:      urlGroup.Source,
		Digest:      digestHex,
		Generation:  1,
		FetchedAt:   now,
		ValidatedAt: now,
	})
	if err != nil {
		t.Fatalf("EncodePointer: %v", err)
	}
	prepared := buildPreparedRestore(t, "restore-reject", cfg, map[string][]byte{
		dsKey:                                 rawDS,
		policygroup.PointerKey(urlGroup.Name): rawPtr,
	})
	o.mu.Lock()
	o.restore = prepared
	o.mu.Unlock()

	if err := o.fenceRestore(context.Background(), "restore-reject"); err != nil {
		t.Fatalf("fenceRestore: %v", err)
	}
	if _, _, err := o.handleCommand(cmdClearAddressGroup, []string{testRestoreURLGroup}, nil); !errors.Is(err, errRestoreHoldingAddressGroup) {
		t.Fatalf("clear during staged restore = %v, want %v", err, errRestoreHoldingAddressGroup)
	}
	if err := o.completeRestore(context.Background(), "restore-reject", false); err != nil {
		t.Fatalf("completeRestore(accepted=false): %v", err)
	}
	if o.restoreHeld() {
		t.Fatal("restore fence remained held after rejection")
	}

	// Live dataset stayed at 192.0.2.5/32 and show succeeds.
	status, data, err := o.handleCommand(cmdShowAddressGroup, nil, nil)
	if err != nil || status != statusDone {
		t.Fatalf("show after rejected restore = (%q, %v), want done nil", status, err)
	}
	showAns, ok := data.(showAnswer)
	if !ok {
		t.Fatalf("show after rejected restore data = %T, want showAnswer", data)
	}
	if len(showAns.Groups) != 1 || !slices.Equal(showAns.Groups[0].Members.IPv4, []string{"192.0.2.5/32"}) {
		t.Errorf("show after rejected restore = %+v, want [192.0.2.5/32]", showAns.Groups)
	}
}

// TestLiveRestoreResumesRefreshWhenAuthorityReturns proves an accepted restore
// carrying failing DNS records preserves them while the authority stays down,
// then resumes ordinary DNS refresh, clears FailingSince, advances ExpiresAt,
// and publishes the new dataset once the authority recovers.
//
// VALIDATES: post-restore DNS refresh resumption when authority returns.
// PREVENTS: an accepted restore leaving the owner fenced or failing to replace
// restored outage records upon recovery.
func TestLiveRestoreResumesRefreshWhenAuthorityReturns(t *testing.T) {
	resolvedAt := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	now := resolvedAt.Add(10 * time.Minute)

	st := newMemStateStore()
	notices := &memNoticeSink{store: st}
	dnsGroup := groupConfig{
		Name:     testRestoreDNSGroup,
		Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testRestoreDNSName}},
		DNSNames: []string{testRestoreDNSName},
		TTLFloor: 60,
	}

	var authMu sync.Mutex
	authOnline := false
	resolveFn := func(_ context.Context, _ string, qtype uint16) ([]string, uint32, string, error) {
		authMu.Lock()
		online := authOnline
		authMu.Unlock()
		if !online {
			return nil, 0, "", errors.New("dns authority offline")
		}
		if qtype == mdns.TypeA {
			return []string{"192.0.2.44"}, 300, dns.StatusSuccess.String(), nil
		}
		return []string{"2001:db8::44"}, 300, dns.StatusSuccess.String(), nil
	}

	o := newOwner(st, notices, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	cfg := ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{dnsGroup}}
	o.enqueueConfig(cfg)

	ctx, cancel := context.WithCancel(context.Background())
	o.start(ctx)
	defer func() {
		cancel()
		o.stop()
	}()

	v4Key := dnsNameKey{group: testRestoreDNSGroup, name: testRestoreDNSName, family: familyV4}
	v6Key := dnsNameKey{group: testRestoreDNSGroup, name: testRestoreDNSName, family: familyV6}
	savedV4 := resolvedName{
		Addresses:    []string{"192.0.2.8"},
		Status:       dns.StatusServerFailure.String(),
		ResolvedAt:   resolvedAt,
		FailingSince: resolvedAt.Add(time.Minute),
		ExpiresAt:    resolvedAt.Add(2 * time.Minute),
	}
	savedV6 := resolvedName{
		Addresses:    []string{"2001:db8::8"},
		Status:       dns.StatusServerFailure.String(),
		ResolvedAt:   resolvedAt,
		FailingSince: resolvedAt.Add(time.Minute),
		ExpiresAt:    resolvedAt.Add(2 * time.Minute),
	}
	dsKey, digestHex, rawDS := buildEncodedDataset(t, policygroup.DatasetInput{
		Group:       testRestoreDNSGroup,
		SourceKind:  sourceKindDNS,
		SourceKey:   dnsGroup.Source.CanonicalKey(),
		RawFamilies: policygroup.FamilyBitIPv4 | policygroup.FamilyBitIPv6,
		IPv4:        []netip.Prefix{netip.MustParsePrefix("192.0.2.8/32")},
		IPv6:        []netip.Prefix{netip.MustParsePrefix("2001:db8::8/128")},
		FetchedAt:   resolvedAt,
		ValidatedAt: resolvedAt,
	})
	rawPtr, err := policygroup.EncodePointer(&policygroup.Pointer{
		Group:       testRestoreDNSGroup,
		Source:      dnsGroup.Source,
		Digest:      digestHex,
		Generation:  1,
		FetchedAt:   resolvedAt,
		ValidatedAt: resolvedAt,
	})
	if err != nil {
		t.Fatalf("EncodePointer: %v", err)
	}
	rawV4, _ := json.Marshal(savedV4)
	rawV6, _ := json.Marshal(savedV6)

	captured := map[string][]byte{
		dsKey:                                 rawDS,
		policygroup.PointerKey(dnsGroup.Name): rawPtr,
		dnsUnitKey(v4Key):                     rawV4,
		dnsUnitKey(v6Key):                     rawV6,
	}
	prepared := buildPreparedRestore(t, testRestoreID, cfg, captured)
	o.mu.Lock()
	o.restore = prepared
	o.mu.Unlock()

	if err := o.fenceRestore(context.Background(), testRestoreID); err != nil {
		t.Fatalf("fenceRestore: %v", err)
	}
	promoteRestoreIntoStore(t, st, captured)
	if err := o.completeRestore(context.Background(), testRestoreID, true); err != nil {
		t.Fatalf("completeRestore: %v", err)
	}

	// While authority is offline, update fails but keeps restored addresses intact.
	if _, _, err := o.handleCommand(cmdUpdateAddressGroup, []string{testRestoreDNSGroup}, nil); err == nil {
		t.Fatal("expected update error while authority is offline")
	}
	storedBefore, err := policygroup.ReadGroup(context.Background(), st, testRestoreDNSGroup, dnsGroup.Source)
	if err != nil {
		t.Fatalf("ReadGroup while offline: %v", err)
	}
	if !slices.Equal(storedBefore.Dataset.IPv4(), []netip.Prefix{netip.MustParsePrefix("192.0.2.8/32")}) ||
		!slices.Equal(storedBefore.Dataset.IPv6(), []netip.Prefix{netip.MustParsePrefix("2001:db8::8/128")}) {
		t.Fatalf("offline refresh altered restored dataset: v4=%v v6=%v", storedBefore.Dataset.IPv4(), storedBefore.Dataset.IPv6())
	}

	// Authority returns -> explicit update publishes new addresses and clears FailingSince.
	authMu.Lock()
	authOnline = true
	authMu.Unlock()
	status, _, err := o.handleCommand(cmdUpdateAddressGroup, []string{testRestoreDNSGroup}, nil)
	if err != nil || status != statusDone {
		t.Fatalf("update after recovery = (%q, %v), want done nil", status, err)
	}
	storedAfter, err := policygroup.ReadGroup(context.Background(), st, testRestoreDNSGroup, dnsGroup.Source)
	if err != nil {
		t.Fatalf("ReadGroup after recovery: %v", err)
	}
	if !slices.Equal(storedAfter.Dataset.IPv4(), []netip.Prefix{netip.MustParsePrefix("192.0.2.44/32")}) ||
		!slices.Equal(storedAfter.Dataset.IPv6(), []netip.Prefix{netip.MustParsePrefix("2001:db8::44/128")}) {
		t.Fatalf("recovered dataset = (v4=%v, v6=%v), want 192.0.2.44 and 2001:db8::44", storedAfter.Dataset.IPv4(), storedAfter.Dataset.IPv6())
	}
	for _, key := range []dnsNameKey{v4Key, v6Key} {
		got, seen := o.dns.get(key)
		if !seen || got.failing() || got.Status != dns.StatusSuccess.String() || !got.ExpiresAt.After(savedV4.ExpiresAt) {
			t.Errorf("recovered DNS entry %+v = %+v, want healthy NOERROR with extended expiry", key, got)
		}
	}
}

// TestLiveRestorePreservesCompleteAuthoritativeNegativeDNS proves a complete
// authoritative negative DNS group (NXDOMAIN on both families, empty raw
// dataset with RawFamilies == 0) survives prepareRestoreAddressGroupInputs,
// readRestoreScope, fenceRestore, completeRestore, and a subsequent outage.
//
// VALIDATES: complete negative DNS restore records survive live restore and
// retain invert-safe RawFamilies == 0 across outages.
// PREVENTS: restore rejecting empty negative DNS datasets or treating a
// restored NXDOMAIN group as unpopulated.
func TestLiveRestorePreservesCompleteAuthoritativeNegativeDNS(t *testing.T) {
	when := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	now := when.Add(time.Hour)

	st := newMemStateStore()
	// Pre-seed destination generation to 10 so rebasing raises it to 11.
	st.data[policygroup.GenerationKey()] = binary.BigEndian.AppendUint32(nil, 10)

	dnsGroup := groupConfig{
		Name:     testRestoreDNSGroup,
		Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testRestoreDNSName}},
		DNSNames: []string{testRestoreDNSName},
		TTLFloor: 60,
	}
	outageErr := errors.New("DNS authority is offline")
	o := newOwner(st, &memNoticeSink{store: st}, func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return nil, 0, "", outageErr
	}, nil, nil)
	o.clock = func() time.Time { return now }
	cfg := ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{dnsGroup}}

	ctx, cancel := context.WithCancel(context.Background())
	o.start(ctx)
	defer func() {
		cancel()
		o.stop()
	}()

	// Build complete authoritative negative DNS dataset (RawFamilies == 0) + NXDOMAIN records.
	negAnswer := resolvedName{
		ResolvedAt: when,
		ExpiresAt:  when.Add(15 * time.Minute),
		Status:     dns.StatusNameError.String(),
	}
	v4Key := dnsNameKey{group: testRestoreDNSGroup, name: testRestoreDNSName, family: familyV4}
	v6Key := dnsNameKey{group: testRestoreDNSGroup, name: testRestoreDNSName, family: familyV6}

	dsKey, digestHex, rawDS := buildEncodedDataset(t, policygroup.DatasetInput{
		Group:       testRestoreDNSGroup,
		SourceKind:  sourceKindDNS,
		SourceKey:   dnsGroup.Source.CanonicalKey(),
		RawFamilies: 0,
		FetchedAt:   when,
		ValidatedAt: when,
	})
	rawPtr, err := policygroup.EncodePointer(&policygroup.Pointer{
		Group:       testRestoreDNSGroup,
		Source:      dnsGroup.Source,
		Digest:      digestHex,
		Generation:  1,
		FetchedAt:   when,
		ValidatedAt: when,
		LastOutcome: outcomeNXDomain,
	})
	if err != nil {
		t.Fatalf("EncodePointer: %v", err)
	}
	rawNeg, err := json.Marshal(negAnswer)
	if err != nil {
		t.Fatalf("marshal negative answer: %v", err)
	}

	captured := map[string][]byte{
		dsKey:                                 rawDS,
		policygroup.PointerKey(dnsGroup.Name): rawPtr,
		dnsUnitKey(v4Key):                     rawNeg,
		dnsUnitKey(v6Key):                     rawNeg,
	}
	prepared := buildPreparedRestore(t, "restore-neg", cfg, captured)
	o.mu.Lock()
	o.restore = prepared
	o.mu.Unlock()

	if err := o.fenceRestore(context.Background(), "restore-neg"); err != nil {
		t.Fatalf("fenceRestore: %v", err)
	}
	promoteRestoreIntoStore(t, st, captured)
	if err := o.completeRestore(context.Background(), "restore-neg", true); err != nil {
		t.Fatalf("completeRestore: %v", err)
	}

	// Verify rebased generation, RawFamilies == 0, and enforceable DNS store.
	stored, err := policygroup.ReadGroup(context.Background(), st, testRestoreDNSGroup, dnsGroup.Source)
	if err != nil {
		t.Fatalf("ReadGroup negative DNS after restore: %v", err)
	}
	if stored.Pointer.Generation != 11 {
		t.Errorf("rebased generation = %d, want 11", stored.Pointer.Generation)
	}
	if stored.Dataset.RawFamilies() != 0 || len(stored.Dataset.IPv4()) != 0 || len(stored.Dataset.IPv6()) != 0 {
		t.Errorf("restored negative dataset = (rawFamilies=%d, v4=%d, v6=%d), want (0, 0, 0)",
			stored.Dataset.RawFamilies(), len(stored.Dataset.IPv4()), len(stored.Dataset.IPv6()))
	}
	if !o.dns.enforceable(dnsGroup) {
		t.Fatal("restored complete negative DNS group must remain enforceable")
	}

	// Subsequent refresh while authority is offline keeps both negative records
	// (now marked failing) and keeps the empty dataset enforceable.
	if _, _, err := o.handleCommand(cmdUpdateAddressGroup, []string{testRestoreDNSGroup}, nil); !errors.Is(err, outageErr) {
		t.Fatalf("update during outage = %v, want %v", err, outageErr)
	}
	if !o.dns.enforceable(dnsGroup) {
		t.Fatal("negative DNS group lost enforceability during outage")
	}
	for _, key := range []dnsNameKey{v4Key, v6Key} {
		got, seen := o.dns.get(key)
		if !seen {
			t.Fatalf("negative record %+v lost during outage", key)
		}
		if !got.ResolvedAt.Equal(negAnswer.ResolvedAt) || !got.ExpiresAt.Equal(negAnswer.ExpiresAt) || !got.failing() {
			t.Errorf("negative record %+v = %+v, want preserved timestamps and failing=true", key, got)
		}
	}
}
