// Design: docs/architecture/mpls/mpls-kernel.md -- persistent AF_MPLS in-label source ownership
// Related: mplsstale.go -- startup listing, reconcile, saved-source reclaim, and sweep
// Related: mplsentry.go -- three-pass batching for handleMPLSEntry
// Related: register.go -- zefs key registration, statestore grant, and StateKeys wiring
//
// AF_MPLS routes carry Ze's rtm_protocol (250) in the kernel, not which Ze
// label source (LDP, RSVP-TE, OSPF-SR, BGP-EPE) installed them. To reclaim and
// sweep only entries whose owner matches across a fib-kernel restart, fib-kernel
// saves each in-label's source ID in bucketed daemon state keys under
// meta/fib-kernel/label-owner/in-label/{bucket} (256 labels per bucket, at most
// 4096 buckets for 20-bit labels).
package fibkernel

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/diagnostic"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// labelOwnerStatePrefix is the zefs prefix for AF_MPLS in-label owner buckets.
	labelOwnerStatePrefix = "meta/fib-kernel/label-owner/in-label/"

	// labelOwnerBucketSize groups 256 consecutive 20-bit labels into one bucket,
	// bounding the total bucket count to 4096 (within rpc.StateListMax).
	labelOwnerBucketSize uint32 = 256

	// labelOwnerBucketMax is the highest valid bucket index for 20-bit labels.
	labelOwnerBucketMax uint32 = mplsfibevents.MaxLabel / labelOwnerBucketSize

	// reportCodeFIBLabelOwnerUnsaved is the warning raised while one or more
	// AF_MPLS label-owner buckets could not be persisted to the state store.
	reportCodeFIBLabelOwnerUnsaved = "fib-label-owner-unsaved"

	// labelOwnerReportSubject is the report-bus subject for label-owner warnings.
	labelOwnerReportSubject = "label-owner"
)

// fibLabelOwnerUnsavedDiagnosticCode describes reportCodeFIBLabelOwnerUnsaved
// for `ze show diagnostic`. Registered in register.go before RegisterEventCode.
var fibLabelOwnerUnsavedDiagnosticCode = diagnostic.CodeMeta{
	Code:  reportCodeFIBLabelOwnerUnsaved,
	Title: "Kernel FIB could not save AF_MPLS label ownership",
	Description: "fib-kernel could not write or remove an AF_MPLS in-label ownership bucket in the daemon " +
		"state store (meta/fib-kernel/label-owner/in-label/<bucket>). Kernel forwarding updates continue " +
		"without blocking, and unsaved buckets are retried on the next label batch and when fib-kernel stops. " +
		"If Ze restarts before the store recovers, in-labels whose owner was not saved cannot be reclaimed or " +
		"swept automatically and will be reported under doctor-fib-sweep-incomplete. Inspect storage health " +
		"with `ze show warnings | limit source fib` and `ze show doctor`.",
	Examples: []string{exampleShowWarnings, "ze show diagnostic " + reportCodeFIBLabelOwnerUnsaved},
}

// labelOwnerStateStore is the daemon StateKeys raw-key contract. The owner
// MUST keep its lifetime context alive until fib-kernel stops using it, and
// calls MUST begin no earlier than OnStarted.
type labelOwnerStateStore interface {
	ReadKey(string) ([]byte, error)
	WriteKey(string, []byte) error
	RemoveKey(string) error
	ListKeys(string) ([]string, error)
}

// labelOwnerBucketRecord stores one AF_MPLS in-label's distribution source.
type labelOwnerBucketRecord struct {
	InLabel uint32 `json:"in-label"`
	Source  uint16 `json:"source"`
}

// labelOwnerBucketDoc is the JSON document persisted per bucket key.
type labelOwnerBucketDoc struct {
	Entries []labelOwnerBucketRecord `json:"entries"`
}

func labelOwnerBucket(inLabel uint32) uint32 {
	return inLabel / labelOwnerBucketSize
}

func labelOwnerBucketKey(bucket uint32) string {
	var tb textbuf.Buffer
	return tb.Str(labelOwnerStatePrefix).Uint(uint64(bucket)).String()
}

func parseLabelOwnerBucketKey(key string) (uint32, bool) {
	if !strings.HasPrefix(key, labelOwnerStatePrefix) {
		return 0, false
	}
	suffix := key[len(labelOwnerStatePrefix):]
	if suffix == "" {
		return 0, false
	}
	v, err := strconv.ParseUint(suffix, 10, 32)
	if err != nil {
		return 0, false
	}
	bucket := uint32(v)
	if bucket > labelOwnerBucketMax {
		return 0, false
	}
	if labelOwnerBucketKey(bucket) != key {
		return 0, false
	}
	return bucket, true
}

func encodeLabelOwnerBucket(records []labelOwnerBucketRecord) ([]byte, error) {
	slices.SortFunc(records, func(a, b labelOwnerBucketRecord) int {
		if a.InLabel < b.InLabel {
			return -1
		}
		if a.InLabel > b.InLabel {
			return 1
		}
		return 0
	})
	return json.Marshal(labelOwnerBucketDoc{Entries: records})
}

func decodeLabelOwnerBucket(bucket uint32, data []byte) (map[uint32]uint16, error) {
	var doc labelOwnerBucketDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("decode label-owner bucket %d: %w", bucket, err)
	}
	entries := make(map[uint32]uint16, len(doc.Entries))
	for _, rec := range doc.Entries {
		if rec.InLabel > mplsfibevents.MaxLabel {
			return nil, fmt.Errorf("label-owner bucket %d: in-label %d exceeds 20 bits", bucket, rec.InLabel)
		}
		if labelOwnerBucket(rec.InLabel) != bucket {
			return nil, fmt.Errorf("label-owner bucket %d: in-label %d belongs to bucket %d",
				bucket, rec.InLabel, labelOwnerBucket(rec.InLabel))
		}
		if rec.Source == 0 {
			return nil, fmt.Errorf("label-owner bucket %d: in-label %d has zero source", bucket, rec.InLabel)
		}
		if _, dup := entries[rec.InLabel]; dup {
			return nil, fmt.Errorf("label-owner bucket %d: duplicate in-label %d", bucket, rec.InLabel)
		}
		entries[rec.InLabel] = rec.Source
	}
	return entries, nil
}

// setLabelOwnerStore attaches the daemon state store. Safe for concurrent use;
// MUST be called from OnStarted before startupSweep.
func (f *fibKernel) setLabelOwnerStore(store labelOwnerStateStore) {
	f.mu.Lock()
	f.labelStore = store
	f.mu.Unlock()
}

// collectLabelBucketsLocked builds the desired entries for every bucket in
// targets from f.mplsSwaps, attributed f.staleMPLS, and optional plannedAdds
// overlay in a single linear pass. Caller MUST hold f.mu.
func (f *fibKernel) collectLabelBucketsLocked(
	targets map[uint32]struct{}, overlay map[uint32]uint16,
) map[uint32][]labelOwnerBucketRecord {
	byBucket := make(map[uint32]map[uint32]uint16, len(targets))
	addEntry := func(inLabel uint32, source uint16) {
		if source == 0 {
			return
		}
		bucket := labelOwnerBucket(inLabel)
		if _, wanted := targets[bucket]; !wanted {
			return
		}
		entries := byBucket[bucket]
		if entries == nil {
			entries = make(map[uint32]uint16)
			byBucket[bucket] = entries
		}
		entries[inLabel] = source
	}

	for inLabel := range f.mplsSwaps {
		addEntry(inLabel, f.mplsSwaps[inLabel].source)
	}
	for inLabel, st := range f.staleMPLS {
		if st.attributed {
			addEntry(inLabel, st.source)
		}
	}
	for inLabel, source := range overlay {
		addEntry(inLabel, source)
	}

	out := make(map[uint32][]labelOwnerBucketRecord, len(targets))
	for bucket, entries := range byBucket {
		records := make([]labelOwnerBucketRecord, 0, len(entries))
		for inLabel, source := range entries {
			records = append(records, labelOwnerBucketRecord{InLabel: inLabel, Source: source})
		}
		out[bucket] = records
	}
	return out
}

func (f *fibKernel) persistOneLabelBucketLocked(bucket uint32, records []labelOwnerBucketRecord) error {
	key := labelOwnerBucketKey(bucket)
	if len(records) == 0 {
		return f.labelStore.RemoveKey(key)
	}
	data, err := encodeLabelOwnerBucket(records)
	if err != nil {
		return err
	}
	return f.labelStore.WriteKey(key, data)
}

// writeLabelBucketsLocked persists each bucket in targets at most once. On the
// first store error or timeout it stops further store calls for this batch,
// marks every remaining bucket dirty, raises fib-label-owner-unsaved, and
// returns that error. Caller MUST hold f.mu.
func (f *fibKernel) writeLabelBucketsLocked(targets map[uint32]struct{}, overlay map[uint32]uint16) error {
	if f.labelStore == nil {
		return nil
	}
	if len(targets) == 0 {
		return nil
	}
	ordered := make([]uint32, 0, len(targets))
	for bucket := range targets {
		ordered = append(ordered, bucket)
	}
	slices.Sort(ordered)

	byBucket := f.collectLabelBucketsLocked(targets, overlay)
	for i, bucket := range ordered {
		if err := f.persistOneLabelBucketLocked(bucket, byBucket[bucket]); err != nil {
			for _, rest := range ordered[i:] {
				f.labelOwnerDirty[rest] = struct{}{}
			}
			f.raiseLabelOwnerUnsavedLocked(bucket, err)
			return err
		}
		delete(f.labelOwnerDirty, bucket)
	}
	if len(f.labelOwnerDirty) == 0 && f.labelOwnerUnsaved {
		f.clearLabelOwnerUnsavedLocked()
	}
	return nil
}

// flushLabelBucketsLocked writes Pass 3 changes plus any previously dirty
// buckets. When alreadyFailed is true (Pass 1 already hit a store failure in
// this batch), no store call runs and changed buckets are marked dirty for a
// later retry. Caller MUST hold f.mu.
func (f *fibKernel) flushLabelBucketsLocked(changed map[uint32]struct{}, alreadyFailed bool) {
	if f.labelStore == nil {
		return
	}
	if alreadyFailed {
		for bucket := range changed {
			f.labelOwnerDirty[bucket] = struct{}{}
		}
		return
	}
	if len(changed)+len(f.labelOwnerDirty) == 0 {
		return
	}
	targets := make(map[uint32]struct{}, len(changed)+len(f.labelOwnerDirty))
	for bucket := range changed {
		targets[bucket] = struct{}{}
	}
	for bucket := range f.labelOwnerDirty {
		targets[bucket] = struct{}{}
	}
	_ = f.writeLabelBucketsLocked(targets, nil) //nolint:errcheck // writeLabelBucketsLocked already marks remaining buckets dirty, raises fib-label-owner-unsaved, and logs at WARN
}

// flushDirtyLabelOwnerBuckets flushes any unsaved label-owner buckets once at
// shutdown when flush-on-stop is false without removing any kernel routes. Safe
// for concurrent use: it takes f.mu.
func (f *fibKernel) flushDirtyLabelOwnerBuckets() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.labelStore == nil {
		return
	}
	if len(f.labelOwnerDirty) == 0 {
		return
	}
	f.flushLabelBucketsLocked(nil, false)
}

func (f *fibKernel) raiseLabelOwnerUnsavedLocked(bucket uint32, err error) {
	f.labelOwnerUnsaved = true
	dirtyCount := len(f.labelOwnerDirty)
	var msg textbuf.Buffer
	msg.Str("FIB could not persist AF_MPLS label ownership (").Int(int64(dirtyCount)).
		Str(" dirty bucket(s)); retrying on next batch and stop: ").Str(err.Error())
	report.RaiseWarning(reportSourceFIB, reportCodeFIBLabelOwnerUnsaved, labelOwnerReportSubject,
		report.FitMessage(msg.String()),
		map[string]any{keyBucket: bucket, "dirty-buckets": dirtyCount, keyError: err.Error()})
	logger().Warn("fib-kernel: failed to persist AF_MPLS label ownership bucket; marking remaining buckets dirty",
		keyBucket, bucket, "dirty-buckets", dirtyCount, "error", err, "code", reportCodeFIBLabelOwnerUnsaved)
}

func (f *fibKernel) clearLabelOwnerUnsavedLocked() {
	f.labelOwnerUnsaved = false
	report.ClearWarning(reportSourceFIB, reportCodeFIBLabelOwnerUnsaved, labelOwnerReportSubject)
}
