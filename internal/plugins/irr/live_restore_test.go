// Design: docs/architecture/irr-owner.md -- the live restore fence quiesces the worker.
// Related: owner.go -- scheduled fetches and manual commands share one writer.

package irr

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/resolve/irr/store"
)

type restoreBlockingResolver struct {
	*fakeResolver
	entered chan struct{}
}

func (r *restoreBlockingResolver) refresh(ctx context.Context, name string) (*store.CachedEntry, error) {
	close(r.entered)
	<-ctx.Done()
	return &store.CachedEntry{Name: name, ASSet: name, IPv4: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}}, nil
}

// VALIDATES: AC-7 drains the earlier publisher and rejects manual mutation during live cutover.
// PREVENTS: an earlier WHOIS result flipping a pointer or a clear racing staged publication.
func TestIRRLiveRestoreFencesEarlierPublication(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	state, notices := newFakeState(), &fakeNotices{}
	upstream := &restoreBlockingResolver{fakeResolver: newFakeResolver(time.Now), entered: make(chan struct{})}
	owner := newOwner(state, notices, func(ownerConfig) resolver { return upstream })
	owner.start(ctx)
	t.Cleanup(func() {
		cancel()
		owner.stopped()
	})
	require.NoError(t, owner.configure(ownerConfig{
		server:          "irr.example.test",
		sourceAddress:   "auto",
		refreshInterval: time.Hour,
	}))
	initialWrites := state.log()
	finished := make(chan error, 1)
	go func() {
		_, _, err := owner.handleCommand(cmdUpdateIRRAsSet, []string{"AS-RESTORED"})
		finished <- err
	}()
	select {
	case <-upstream.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("manual refresh never reached WHOIS")
	}
	owner.mu.Lock()
	owner.restore = &ownerRestore{id: "restore"}
	owner.mu.Unlock()
	deadline, release := context.WithTimeout(ctx, 5*time.Second)
	defer release()
	require.NoError(t, owner.fenceRestore(deadline, "restore"))
	select {
	case err := <-finished:
		require.ErrorIs(t, err, context.Canceled)
	case <-deadline.Done():
		t.Fatal("cutover did not drain the earlier fetch")
	}
	_, _, err := owner.handleCommand(cmdClearIRRAsSet, []string{"AS-RESTORED"})
	require.ErrorContains(t, err, "restore")
	assert.Equal(t, initialWrites, state.log())
	assert.Zero(t, notices.count())
}

type restoreExactState struct {
	*fakeState
}

func (s restoreExactState) StateList(context.Context, string) ([]string, error) {
	return nil, errors.New("unrelated native inventory exceeds the listing limit")
}

// VALIDATES: restored IRR starts at the saved check time and adopts the destination pointer generation.
// PREVENTS: a whole-store census blocking acceptance, or an unrelated running pointer being replaced.
func TestIRRLiveRestoreUsesOnlyItsCapturedRecords(t *testing.T) {
	ctx := t.Context()
	const restored, unrelated = "AS-RESTORED", "AS-UNRELATED"
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	cfg := testOwnerConfig()
	cfg.refreshInterval = time.Hour
	dataset, err := store.NewDataset(store.DatasetInput{
		ASSet: restored, Server: cfg.server,
		IPv4:        []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")},
		RefreshedAt: now.Add(-20 * time.Minute), CheckedAt: now.Add(-5 * time.Minute),
	})
	require.NoError(t, err)
	value := make([]byte, dataset.EncodedLen())
	dataset.WriteTo(value, 0)
	digest := store.DatasetDigest(value)
	old := store.Pointer{Server: dataset.Server(), Digest: hex.EncodeToString(digest[:]), Generation: 8}
	decoded, err := store.DecodeDataset(old.DatasetKey(restored), value)
	require.NoError(t, err)
	rebased := old
	rebased.Generation = 31
	staged, native := newFakeState(), newFakeState()
	oldRaw, err := store.EncodePointer(old)
	require.NoError(t, err)
	rebasedRaw, err := store.EncodePointer(rebased)
	require.NoError(t, err)
	pointerKey := store.PointerKey(restored)
	require.NoError(t, staged.StatePut(ctx, pointerKey, oldRaw))
	require.NoError(t, staged.StatePut(ctx, old.DatasetKey(restored), value))
	require.NoError(t, native.StatePut(ctx, pointerKey, rebasedRaw))
	require.NoError(t, native.StatePut(ctx, rebased.DatasetKey(restored), value))
	page, err := json.Marshal([]string{pointerKey, old.DatasetKey(restored)})
	require.NoError(t, err)
	prepared, err := readRestoreScope(ctx, staged.StateGet, func(_ context.Context, index int) ([]byte, bool, error) {
		if index == 0 {
			return page, true, nil
		}
		// refuse-by-default: guards readRestoreScope -- the test fixture supplies one page
		return nil, false, nil
	})
	require.NoError(t, err)
	prepared.cfg = cfg
	upstream := newFakeResolver(func() time.Time { return now })
	owner := newOwner(restoreExactState{native}, &fakeNotices{}, func(ownerConfig) resolver { return upstream })
	owner.clock = func() time.Time { return now }
	owner.cfg, owner.serverKey, owner.res = cfg, dataset.Server(), upstream
	owner.pointers[unrelated] = old
	owner.interest["consumer"] = store.Interest{ASSets: []string{restored}}
	require.NoError(t, owner.adoptRestoredState(ctx, prepared))
	assert.Equal(t, rebased, owner.pointers[restored])
	assert.Equal(t, old, owner.pointers[unrelated])
	assert.Equal(t, entryOf(decoded), upstream.seeded[restored])
	due, scheduled := owner.schedule.at(restored)
	require.True(t, scheduled)
	assert.Equal(t, dataset.CheckedAt().Add(cfg.refreshInterval), due)
}

// VALIDATES: AC-7 resumes the ordinary IRR schedule after acceptance and an authority outage.
// PREVENTS: accepting restored data while leaving its publisher unable to save or announce fresher answers.
func TestIRRLiveRestoreResumesRefreshWhenAuthorityReturns(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	const (
		asSet     = "AS-RESTORED"
		restoreID = "restore"
	)
	savedPrefixes := prefixes("192.0.2.0/24")
	newPrefixes := prefixes("198.51.100.0/24")
	cfg := testOwnerConfig()
	cfg.refreshInterval = time.Hour
	interest := store.Interest{ASSets: []string{asSet}}
	source := newHarness(t, newFakeState(), cfg)
	source.writeInterest(consumerBGP, interest)
	source.resolver.answers[asSet] = fakeAnswer{ipv4: savedPrefixes}
	source.boot()
	saved, err := store.ReadSet(ctx, source.state, asSet)
	require.NoError(t, err)
	key := saved.Pointer.DatasetKey(asSet)
	page, err := json.Marshal([]string{store.PointerKey(asSet), key})
	require.NoError(t, err)
	prepared, err := readRestoreScope(ctx, source.state.StateGet, func(_ context.Context, index int) ([]byte, bool, error) {
		if index == 0 {
			return page, true, nil
		}
		// refuse-by-default: guards readRestoreScope -- the test fixture supplies one page
		return nil, false, nil
	})
	require.NoError(t, err)
	prepared.id, prepared.cfg = restoreID, cfg

	target := newHarness(t, newFakeState(), cfg)
	t.Cleanup(func() {
		cancel()
		target.owner.stopped()
	})
	// The startup marker and staged Prepare leave this new owner private.
	target.owner.privateStart = true
	target.owner.restore = prepared
	target.owner.start(ctx)
	require.NoError(t, target.owner.fenceRestore(ctx, restoreID))
	target.writeInterest(consumerBGP, interest)
	nativePointer := saved.Pointer
	nativePointer.Generation = 31
	encodedPointer, err := store.EncodePointer(nativePointer)
	require.NoError(t, err)
	require.NoError(t, target.state.StatePut(ctx, key, source.state.value(key)))
	require.NoError(t, target.state.StatePut(ctx, store.GenerationKey(), binary.BigEndian.AppendUint32(nil, nativePointer.Generation)))
	require.NoError(t, target.state.StatePut(ctx, store.PointerKey(asSet), encodedPointer))
	require.NoError(t, target.owner.completeRestore(ctx, restoreID, true))

	// Advance only fixture inputs on the worker. Its next ordinary pass is
	// finished before it receives the second request that observes the queries.
	runDuePass := func(at time.Time, response fakeAnswer) []string {
		require.NoError(t, target.owner.request(ctx, ownerRequest{cutover: true, run: func(context.Context) commandAnswer {
			target.clock.at = at
			target.resolver.answers[asSet] = response
			return commandAnswer{}
		}}).err)
		var queries []string
		require.NoError(t, target.owner.request(ctx, ownerRequest{cutover: true, run: func(context.Context) commandAnswer {
			queries = slices.Clone(target.resolver.queries)
			return commandAnswer{}
		}}).err)
		return queries
	}

	due := saved.Dataset.CheckedAt().Add(cfg.refreshInterval)
	require.Equal(t, []string{asSet}, runDuePass(due, fakeAnswer{err: assert.AnError}))
	kept, err := store.ReadSet(ctx, target.state, asSet)
	require.NoError(t, err)
	require.Equal(t, nativePointer, kept.Pointer)
	require.Equal(t, savedPrefixes, kept.Dataset.IPv4())
	require.Zero(t, target.notices.count())

	returnedAt := due.Add(retryInterval)
	assert.Equal(t, []string{asSet, asSet}, runDuePass(returnedAt, fakeAnswer{ipv4: newPrefixes}))
	updated, err := store.ReadSet(ctx, target.state, asSet)
	require.NoError(t, err)
	assert.Equal(t, newPrefixes, updated.Dataset.IPv4())
	assert.Equal(t, returnedAt, updated.Dataset.CheckedAt())
	assert.Greater(t, updated.Pointer.Generation, nativePointer.Generation)
	target.notices.mu.Lock()
	notices := slices.Clone(target.notices.sent)
	target.notices.mu.Unlock()
	require.Len(t, notices, 1)
	event, found := strings.CutPrefix(notices[0], store.NoticeNamespace+"/"+store.EventDatasetStored+" ")
	require.True(t, found)
	notice, err := store.DecodeDatasetNotice(event)
	require.NoError(t, err)
	assert.Equal(t, store.DatasetNotice{
		ASSet: asSet, Server: updated.Pointer.Server, Generation: updated.Pointer.Generation, Digest: updated.Pointer.Digest,
	}, notice)
}
