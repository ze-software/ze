// Design: docs/architecture/mpls/mpls-kernel.md -- persistent AF_MPLS in-label source ownership tests
// Related: mplsowner.go -- bucketed state store, three-pass batching, dirty retry
// Related: mplsstale.go -- open reconcile and listing failure handling

package fibkernel

import (
	"context"
	"errors"
	"io/fs"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/statestore"
)

// fakeLabelOwnerStore is an in-memory labelOwnerStateStore double for unit tests.
type fakeLabelOwnerStore struct {
	mu          sync.Mutex
	data        map[string][]byte
	writeCalls  int
	removeCalls int
	callLog     []string
	failOnWrite func(key string, callNum int) error
	failOnList  error
	failOnRead  func(key string) error
	onWrite     func(key string)
	onRemove    func(key string)
}

func newFakeLabelOwnerStore() *fakeLabelOwnerStore {
	return &fakeLabelOwnerStore{data: make(map[string][]byte)}
}

func (s *fakeLabelOwnerStore) ReadKey(key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failOnRead != nil {
		if err := s.failOnRead(key); err != nil {
			return nil, err
		}
	}
	v, ok := s.data[key]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return slices.Clone(v), nil
}

func (s *fakeLabelOwnerStore) WriteKey(key string, data []byte) error {
	s.mu.Lock()
	s.writeCalls++
	callNum := s.writeCalls
	s.callLog = append(s.callLog, "write:"+key)
	fail := s.failOnWrite
	hook := s.onWrite
	s.mu.Unlock()

	if fail != nil {
		if err := fail(key, callNum); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.data[key] = slices.Clone(data)
	s.mu.Unlock()
	if hook != nil {
		hook(key)
	}
	return nil
}

func (s *fakeLabelOwnerStore) RemoveKey(key string) error {
	s.mu.Lock()
	s.removeCalls++
	callNum := s.writeCalls + s.removeCalls
	s.callLog = append(s.callLog, "remove:"+key)
	fail := s.failOnWrite
	hook := s.onRemove
	s.mu.Unlock()

	if fail != nil {
		if err := fail(key, callNum); err != nil {
			return err
		}
	}
	s.mu.Lock()
	delete(s.data, key)
	s.mu.Unlock()
	if hook != nil {
		hook(key)
	}
	return nil
}

func (s *fakeLabelOwnerStore) ListKeys(prefix string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failOnList != nil {
		return nil, s.failOnList
	}
	var keys []string
	for k := range s.data {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (s *fakeLabelOwnerStore) bucketMap(t *testing.T, bucket uint32) map[uint32]uint16 {
	t.Helper()
	s.mu.Lock()
	raw, ok := s.data[labelOwnerBucketKey(bucket)]
	s.mu.Unlock()
	if !ok {
		return nil
	}
	entries, err := decodeLabelOwnerBucket(bucket, raw)
	require.NoError(t, err)
	return entries
}

func (s *fakeLabelOwnerStore) seedBucket(t *testing.T, bucket uint32, entries map[uint32]uint16) {
	t.Helper()
	records := make([]labelOwnerBucketRecord, 0, len(entries))
	for inLabel, src := range entries {
		records = append(records, labelOwnerBucketRecord{InLabel: inLabel, Source: src})
	}
	raw, err := encodeLabelOwnerBucket(records)
	require.NoError(t, err)
	s.mu.Lock()
	s.data[labelOwnerBucketKey(bucket)] = raw
	s.mu.Unlock()
}

// fakeMPLSListBackend combines mockBackend, mplsBackend, and mplsListBackend
// for testing AF_MPLS ownership persistence, reclaim, sweep, and flush.
type fakeMPLSListBackend struct {
	*mockBackend
	mu       sync.Mutex
	listed   []uint32
	listErr  error
	swaps    map[uint32]bool // inLabel -> installed
	addCalls []fakeMPLSAddCall
	delCalls []uint32
	addErr   func(inLabel uint32, replace bool) error
	delErr   func(inLabel uint32) error
	onAdd    func(inLabel uint32, replace bool)
	onDel    func(inLabel uint32)
}

type fakeMPLSAddCall struct {
	inLabel uint32
	replace bool
}

func newFakeMPLSListBackend() *fakeMPLSListBackend {
	return &fakeMPLSListBackend{
		mockBackend: newMockBackend(),
		swaps:       make(map[uint32]bool),
	}
}

func (b *fakeMPLSListBackend) listZeMPLSSwaps() ([]installedMPLSSwap, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.listErr != nil {
		return nil, b.listErr
	}
	swaps := make([]installedMPLSSwap, 0, len(b.listed))
	for _, inLabel := range b.listed {
		swaps = append(swaps, installedMPLSSwap{inLabel: inLabel, nextHops: 1})
	}
	return swaps, nil
}

func (b *fakeMPLSListBackend) listMPLSDevices() (map[int]mplsDevice, error) {
	return map[int]mplsDevice{}, nil
}

func (b *fakeMPLSListBackend) mplsZoneIndex(string) (int, error) {
	return 0, errors.New("this fake knows no link")
}

func (b *fakeMPLSListBackend) addMPLSSwap(inLabel uint32, _ []uint32, _ netip.Addr, _, _ uint32, replace bool) error {
	b.mu.Lock()
	b.addCalls = append(b.addCalls, fakeMPLSAddCall{inLabel: inLabel, replace: replace})
	errFn := b.addErr
	hook := b.onAdd
	b.mu.Unlock()

	if hook != nil {
		hook(inLabel, replace)
	}
	if errFn != nil {
		if err := errFn(inLabel, replace); err != nil {
			return err
		}
	}
	b.mu.Lock()
	b.swaps[inLabel] = true
	b.mu.Unlock()
	return nil
}

func (b *fakeMPLSListBackend) delMPLSSwap(inLabel uint32) error {
	b.mu.Lock()
	b.delCalls = append(b.delCalls, inLabel)
	errFn := b.delErr
	hook := b.onDel
	b.mu.Unlock()

	if hook != nil {
		hook(inLabel)
	}
	if errFn != nil {
		if err := errFn(inLabel); err != nil {
			return err
		}
	}
	b.mu.Lock()
	delete(b.swaps, inLabel)
	b.mu.Unlock()
	return nil
}

func hasUnsavedLabelOwnerWarning() bool {
	warnings := report.Warnings()
	for i := range warnings {
		w := &warnings[i]
		if w.Code == reportCodeFIBLabelOwnerUnsaved && w.Subject == labelOwnerReportSubject {
			return true
		}
	}
	return false
}

// TestFIBKernelLabelOwnerStoreBatchAndDirtyRetry proves three-pass bucketed
// persistence for AF_MPLS in-label ownership, save-before-add / remove-after-delete
// ordering, once-per-bucket batching across 1,000 entries over 40 buckets,
// first-error/timeout bailout with fib-label-owner-unsaved and dirty retry on
// next batch and stop, and open reconcile / skip reconcile on list failure.
//
// VALIDATES: AC-17, AC-18 -- meta/fib-kernel/label-owner/in-label/{bucket}
// key grant, save-before-add, remove-after-delete, <= 1 store write per bucket
// per pass, single-failure bailout + dirty retry, and open reconcile.
// PREVENTS: quadratic or per-label store writes, lost ownership after restart,
// stalling f.mu across repeated store timeouts, or dropping saved owners when
// the kernel listing fails.
func TestFIBKernelLabelOwnerStoreBatchAndDirtyRetry(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	// Verify zefs registration and statestore grant for fib-kernel.
	require.True(t, statestore.PluginKeyWritable(pluginName, labelOwnerBucketKey(0)),
		"fib-kernel must hold write grant for bucket 0")
	require.True(t, statestore.PluginKeyWritable(pluginName, labelOwnerBucketKey(labelOwnerBucketMax)),
		"fib-kernel must hold write grant for max 20-bit label bucket")

	t.Run("save-before-add and remove-after-delete ordering", func(t *testing.T) {
		report.ResetForTest()
		backend := newFakeMPLSListBackend()
		store := newFakeLabelOwnerStore()
		fib := newFIBKernel(backend)
		fib.setLabelOwnerStore(store)

		var order []string
		store.onWrite = func(key string) { order = append(order, "store-write:"+key) }
		store.onRemove = func(key string) { order = append(order, "store-remove:"+key) }
		backend.onAdd = func(inLabel uint32, _ bool) {
			order = append(order, "kernel-add")
			// Pass 1 MUST already have written the bucket before Pass 2 calls addMPLSSwap.
			saved := store.bucketMap(t, labelOwnerBucket(inLabel))
			assert.Equal(t, uint16(2), saved[inLabel], "owner must be persisted before kernel add")
		}
		backend.onDel = func(inLabel uint32) {
			order = append(order, "kernel-del")
			// Pass 1 MUST NOT remove the owner before Pass 2 calls delMPLSSwap.
			saved := store.bucketMap(t, labelOwnerBucket(inLabel))
			assert.Equal(t, uint16(2), saved[inLabel], "owner must remain persisted until kernel delete succeeds")
		}

		// Successful add: Pass 1 writes bucket 0, Pass 2 adds to kernel, Pass 3 does nothing.
		var ackErr error
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:    mplsfibevents.ActionAdd,
				Op:        mplsfibevents.OpSwap,
				InLabel:   100,
				OutLabels: []uint32{200},
				NextHop:   netip.MustParseAddr("192.0.2.1"),
				Source:    2,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr)
		require.Equal(t, []string{"store-write:" + labelOwnerBucketKey(0), "kernel-add"}, order)

		// Refused kernel add for label 101: Pass 1 saves, Pass 2 refuses, Pass 3 removes 101.
		order = nil
		backend.addErr = func(inLabel uint32, _ bool) error {
			if inLabel == 101 {
				return errors.New("kernel refused")
			}
			return nil
		}
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 101,
				Source:  2,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.Error(t, ackErr)
		assert.Equal(t, map[uint32]uint16{100: 2}, store.bucketMap(t, 0),
			"Pass 3 must drop refused label 101 while keeping 100")

		// Refused kernel delete for label 100: store keeps 100.
		backend.delErr = func(uint32) error { return errors.New("delete refused") }
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionRemove,
				Op:      mplsfibevents.OpSwap,
				InLabel: 100,
				Source:  2,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.Error(t, ackErr)
		assert.Equal(t, map[uint32]uint16{100: 2}, store.bucketMap(t, 0),
			"failed kernel delete must not remove saved owner")

		// Successful kernel delete for label 100: Pass 2 deletes in kernel, Pass 3 removes empty bucket key.
		order = nil
		backend.delErr = nil
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionRemove,
				Op:      mplsfibevents.OpSwap,
				InLabel: 100,
				Source:  2,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr)
		require.Equal(t, []string{"kernel-del", "store-remove:" + labelOwnerBucketKey(0)}, order)
		assert.Nil(t, store.bucketMap(t, 0))
	})

	t.Run("1000 entries over 40 buckets batched once per bucket per pass", func(t *testing.T) {
		report.ResetForTest()
		backend := newFakeMPLSListBackend()
		store := newFakeLabelOwnerStore()
		fib := newFIBKernel(backend)
		fib.setLabelOwnerStore(store)

		// 40 buckets (buckets 1..40), 25 entries per bucket = 1,000 entries.
		adds := make([]mplsfibevents.Entry, 0, 1000)
		removes := make([]mplsfibevents.Entry, 0, 1000)
		for b := uint32(1); b <= 40; b++ {
			for offset := range uint32(25) {
				label := b*labelOwnerBucketSize + offset
				adds = append(adds, mplsfibevents.Entry{
					Action:  mplsfibevents.ActionAdd,
					Op:      mplsfibevents.OpPop,
					InLabel: label,
					Source:  1,
				})
				removes = append(removes, mplsfibevents.Entry{
					Action:  mplsfibevents.ActionRemove,
					Op:      mplsfibevents.OpPop,
					InLabel: label,
					Source:  1,
				})
			}
		}

		var ackErr error
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries:     adds,
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr)
		assert.Equal(t, 40, store.writeCalls, "1,000 adds across 40 buckets must issue at most 1 write per bucket in Pass 1 and 0 in Pass 3")
		assert.Equal(t, 0, store.removeCalls)
		assert.Len(t, backend.swaps, 1000)

		// Delete all 1,000 entries in one batch: 0 writes in Pass 1, 40 RemoveKey calls in Pass 3.
		store.writeCalls = 0
		store.removeCalls = 0
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries:     removes,
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr)
		assert.Equal(t, 0, store.writeCalls)
		assert.Equal(t, 40, store.removeCalls, "1,000 removes across 40 buckets must issue at most 1 remove per bucket in Pass 3")
		assert.Empty(t, backend.swaps)
	})

	t.Run("first timeout bailout raises warning and retries on next batch and stop", func(t *testing.T) {
		report.ResetForTest()
		backend := newFakeMPLSListBackend()
		store := newFakeLabelOwnerStore()
		fib := newFIBKernel(backend)
		fib.setLabelOwnerStore(store)

		// Fail on the 3rd store call (bucket 2 of buckets 0..9).
		store.failOnWrite = func(_ string, callNum int) error {
			if callNum >= 3 {
				return context.DeadlineExceeded
			}
			return nil
		}

		entries := make([]mplsfibevents.Entry, 0, 10)
		for b := range uint32(10) {
			entries = append(entries, mplsfibevents.Entry{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: b*labelOwnerBucketSize + 16,
				Source:  3,
			})
		}

		var ackErr error
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries:     entries,
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr, "store timeout must not fail kernel writes or batch ack")
		assert.Len(t, backend.swaps, 10, "all 10 kernel writes must proceed despite store failure")
		assert.Equal(t, 3, store.writeCalls, "first store timeout must stop further store calls in that batch")
		assert.True(t, hasUnsavedLabelOwnerWarning(), "fib-label-owner-unsaved must be raised")
		assert.Len(t, fib.labelOwnerDirty, 8, "buckets 2..9 must be marked dirty")

		// Store recovers: next batch retries all 8 dirty buckets plus its own bucket 10 and clears warning.
		store.failOnWrite = nil
		store.writeCalls = 0
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 10*labelOwnerBucketSize + 16,
				Source:  3,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr)
		assert.Equal(t, 9, store.writeCalls, "bucket 10 in Pass 1 + 8 dirty buckets in Pass 3")
		assert.Empty(t, fib.labelOwnerDirty)
		assert.False(t, hasUnsavedLabelOwnerWarning(), "warning must clear once all dirty buckets save")
		for b := range uint32(11) {
			assert.Equal(t, uint16(3), store.bucketMap(t, b)[b*labelOwnerBucketSize+16])
		}

		// Dirty bucket flushed at stop even when flush-on-stop is false.
		store.failOnWrite = func(string, int) error { return context.DeadlineExceeded }
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 20*labelOwnerBucketSize + 16,
				Source:  4,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr)
		require.True(t, hasUnsavedLabelOwnerWarning())
		require.Contains(t, fib.labelOwnerDirty, uint32(20))

		store.failOnWrite = nil
		fib.flushDirtyLabelOwnerBuckets()
		assert.Empty(t, fib.labelOwnerDirty)
		assert.False(t, hasUnsavedLabelOwnerWarning())
		assert.Equal(t, uint16(4), store.bucketMap(t, 20)[20*labelOwnerBucketSize+16])
		assert.Empty(t, backend.delCalls, "flushDirtyLabelOwnerBuckets must remove no kernel labels")
	})

	t.Run("open reconcile drops unlisted saved labels and skips reconcile on list failure", func(t *testing.T) {
		report.ResetForTest()
		backend := newFakeMPLSListBackend()
		backend.listed = []uint32{100}
		store := newFakeLabelOwnerStore()
		// Bucket 0 has 100 (listed) and 101 (unlisted); bucket 2 has 512 (unlisted).
		store.seedBucket(t, 0, map[uint32]uint16{100: 2, 101: 2})
		store.seedBucket(t, 2, map[uint32]uint16{512: 1})

		fib := newFIBKernel(backend)
		fib.setLabelOwnerStore(store)
		fib.startupSweep()

		assert.Empty(t, backend.addCalls, "open reconcile must perform zero kernel adds")
		assert.Empty(t, backend.delCalls, "open reconcile must perform zero kernel deletes")
		assert.Equal(t, 1, store.writeCalls, "bucket 0 rewritten once without 101")
		assert.Equal(t, 1, store.removeCalls, "empty bucket 2 removed once")
		assert.Equal(t, map[uint32]uint16{100: 2}, store.bucketMap(t, 0))
		assert.Nil(t, store.bucketMap(t, 2))
		assert.Equal(t, staleMPLSLabel{source: 2, attributed: true}, fib.staleMPLS[100])

		// When kernel listing fails, nothing is dropped from the store and doctor-fib-sweep-incomplete is raised.
		report.ResetForTest()
		failBackend := newFakeMPLSListBackend()
		failBackend.listErr = errors.New("netlink dump interrupted")
		failStore := newFakeLabelOwnerStore()
		failStore.seedBucket(t, 0, map[uint32]uint16{100: 2})

		failFIB := newFIBKernel(failBackend)
		failFIB.setLabelOwnerStore(failStore)
		failFIB.startupSweep()

		assert.Equal(t, 0, failStore.writeCalls, "failed kernel listing must skip reconcile")
		assert.Equal(t, 0, failStore.removeCalls, "failed kernel listing must skip reconcile")
		assert.Equal(t, map[uint32]uint16{100: 2}, failStore.bucketMap(t, 0))
		foundSweepErr := false
		for _, issue := range report.Errors(0) {
			if issue.Code == reportCodeFIBSweepIncomplete && issue.Subject == mplsSweepSubject {
				foundSweepErr = true
			}
		}
		assert.True(t, foundSweepErr, "failed AF_MPLS listing must raise doctor-fib-sweep-incomplete")
	})
}
