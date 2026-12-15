// Design: docs/architecture/address-group-owner.md -- unit tests for bounded statestore change history
// Related: changelog.go -- historyStore JSONL persistence, eviction, and report-bus warnings

package addressgroup

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/policygroup"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	testHistGroup = "cdn"
	testHistName  = "edge.example.net"
)

var (
	errHistReadFailed  = errors.New("history read failed")
	errHistWriteFailed = errors.New("history write failed")
)

// lostAckIssues simulates a daemon that records a raised warning even when the
// RaiseIssue RPC times out before delivering its acknowledgement back to the
// plugin.
type lostAckIssues struct {
	mu      sync.Mutex
	active  map[string]sdk.Issue
	raises  int
	clears  int
	loseAck bool
}

func (l *lostAckIssues) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.raises++
	if l.active == nil {
		l.active = make(map[string]sdk.Issue)
	}
	l.active[issue.Subject] = issue
	if l.loseAck {
		return context.DeadlineExceeded
	}
	return nil
}

func (l *lostAckIssues) ClearIssue(_ context.Context, code, subject string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.clears++
	if issue, ok := l.active[subject]; ok && issue.Code == code {
		delete(l.active, subject)
	}
	return nil
}

func (l *lostAckIssues) snapshot() (active map[string]sdk.Issue, raises, clears int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[string]sdk.Issue, len(l.active))
	maps.Copy(out, l.active)
	return out, l.raises, l.clears
}

// TestDomainGroupChangeLogRecordsOldAndNew verifies every field of changeRecord
// round-trips faithfully through historyStore.append and historyStore.records.
//
// VALIDATES: changeRecord serialization and deserialization across statestore.
// PREVENTS: losing Old, New, Time, Group, Name, Family, or Status in history.
func TestDomainGroupChangeLogRecordsOldAndNew(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	hist := newHistoryStore(st)
	when := time.Date(2026, 12, 15, 10, 15, 30, 0, time.UTC)

	want := changeRecord{
		Time:      when,
		Group:     testHistGroup,
		Source:    sourceKindDNS,
		Name:      testHistName,
		Family:    familyV4.label,
		Status:    dns.StatusSuccess.String(),
		Old:       []string{"192.0.2.1"},
		New:       []string{"192.0.2.2", "192.0.2.3"},
		IPv4Count: 2,
		IPv6Count: 0,
	}
	if err := hist.append(ctx, testHistGroup, want); err != nil {
		t.Fatalf("append failed: %v", err)
	}

	recs, err := hist.records(ctx, testHistGroup, 0)
	if err != nil {
		t.Fatalf("records failed: %v", err)
	}
	if len(recs) != 1 {
		t.Fatalf("len(recs) = %d, want 1", len(recs))
	}
	got := recs[0]
	if !got.Time.Equal(want.Time) {
		t.Errorf("Time = %v, want %v", got.Time, want.Time)
	}
	if got.Group != want.Group {
		t.Errorf("Group = %q, want %q", got.Group, want.Group)
	}
	if got.Source != want.Source {
		t.Errorf("Source = %q, want %q", got.Source, want.Source)
	}
	if got.Name != want.Name {
		t.Errorf("Name = %q, want %q", got.Name, want.Name)
	}
	if got.Family != want.Family {
		t.Errorf("Family = %q, want %q", got.Family, want.Family)
	}
	if got.Status != want.Status {
		t.Errorf("Status = %q, want %q", got.Status, want.Status)
	}
	if !slices.Equal(got.Old, want.Old) {
		t.Errorf("Old = %v, want %v", got.Old, want.Old)
	}
	if !slices.Equal(got.New, want.New) {
		t.Errorf("New = %v, want %v", got.New, want.New)
	}
}

// TestChangeLogWritesBothSidesEvenWhenOneIsEmpty proves historyStore always
// serializes both "old" and "new" JSON arrays even when one side is empty.
//
// VALIDATES: explicit empty-array serialization for arrival and removal records.
// PREVENTS: omitempty hiding whether an address was added or removed.
func TestChangeLogWritesBothSidesEvenWhenOneIsEmpty(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	hist := newHistoryStore(st)
	when := time.Date(2026, 12, 15, 10, 20, 0, 0, time.UTC)

	arrival := changeRecord{
		Time:   when,
		Group:  testHistGroup,
		Source: sourceKindDNS,
		Name:   testHistName,
		Family: familyV4.label,
		Status: dns.StatusSuccess.String(),
		Old:    []string{},
		New:    []string{"192.0.2.1"},
	}
	removal := changeRecord{
		Time:   when.Add(time.Minute),
		Group:  testHistGroup,
		Source: sourceKindDNS,
		Name:   testHistName,
		Family: familyV4.label,
		Status: dns.StatusNameError.String(),
		Old:    []string{"192.0.2.1"},
		New:    []string{},
	}

	if err := hist.append(ctx, testHistGroup, arrival); err != nil {
		t.Fatalf("append arrival: %v", err)
	}
	if err := hist.append(ctx, testHistGroup, removal); err != nil {
		t.Fatalf("append removal: %v", err)
	}

	raw, found, err := st.StateGet(ctx, policygroup.HistoryKey(testHistGroup))
	if err != nil {
		t.Fatalf("StateGet: %v", err)
	}
	if !found {
		t.Fatal("history key missing from state store")
	}

	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d JSONL lines, want 2", len(lines))
	}
	if !strings.Contains(lines[0], `"old":[]`) || !strings.Contains(lines[0], `"new":["192.0.2.1"]`) {
		t.Errorf("arrival line = %s, want explicit empty old and populated new", lines[0])
	}
	if !strings.Contains(lines[1], `"old":["192.0.2.1"]`) || !strings.Contains(lines[1], `"new":[]`) {
		t.Errorf("removal line = %s, want populated old and explicit empty new", lines[1])
	}
}

// TestChangeLogReportsAndClearsAccessFailure verifies report-bus raise/clear on
// read and write failures, and proves a succeeding read does not clear an
// active write failure until a write succeeds.
//
// VALIDATES: historyStore access failure tracking on read and write paths.
// PREVENTS: silent loss of write failure warnings when show reads history.
func TestChangeLogReportsAndClearsAccessFailure(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	hist := newHistoryStore(st)
	issues := &recordedIssues{}
	hist.setIssues(issues)

	histKey := policygroup.HistoryKey(testHistGroup)
	now := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)

	// 1. Read failure raises report-bus warning and records failure.
	st.failGet[histKey] = errHistReadFailed
	if _, err := hist.records(ctx, testHistGroup, 0); !errors.Is(err, errHistReadFailed) {
		t.Fatalf("records error = %v, want %v", err, errHistReadFailed)
	}
	if fails := hist.failures(); fails[testHistGroup] == "" {
		t.Fatalf("expected active failure after read error, got %v", fails)
	}
	active, raises, clears := issues.snapshot()
	if raises != 1 || clears != 0 {
		t.Fatalf("after read fail: raises=%d clears=%d, want 1/0", raises, clears)
	}
	if issue, ok := active[histKey]; !ok || issue.Code != codeAddressGroupChangeLog {
		t.Fatalf("active issues after read fail = %v, want %s on %s", active, codeAddressGroupChangeLog, histKey)
	}

	// 2. Successful read clears a read-only failure.
	delete(st.failGet, histKey)
	if _, err := hist.records(ctx, testHistGroup, 0); err != nil {
		t.Fatalf("recovery records failed: %v", err)
	}
	if fails := hist.failures(); len(fails) != 0 {
		t.Fatalf("failures after read recovery = %v, want empty", fails)
	}
	active, raises, clears = issues.snapshot()
	if len(active) != 0 || raises != 1 || clears != 1 {
		t.Fatalf("after read recovery: active=%v raises=%d clears=%d, want empty/1/1", active, raises, clears)
	}

	// 3. Write failure raises report-bus warning.
	st.failPut[histKey] = errHistWriteFailed
	rec := changeRecord{Time: now, Group: testHistGroup, Source: sourceKindDNS}
	if err := hist.append(ctx, testHistGroup, rec); !errors.Is(err, errHistWriteFailed) {
		t.Fatalf("append error = %v, want %v", err, errHistWriteFailed)
	}
	if fails := hist.failures(); fails[testHistGroup] == "" {
		t.Fatalf("expected active failure after write error, got %v", fails)
	}
	active, raises, clears = issues.snapshot()
	if raises != 2 || clears != 1 || len(active) != 1 {
		t.Fatalf("after write fail: active=%d raises=%d clears=%d, want 1/2/1", len(active), raises, clears)
	}

	// 4. Succeeding records() MUST NOT clear an active write failure.
	if _, err := hist.records(ctx, testHistGroup, 0); err != nil {
		t.Fatalf("records during write failure returned error: %v", err)
	}
	if fails := hist.failures(); fails[testHistGroup] == "" {
		t.Fatal("records() cleared an active write failure")
	}
	active, raises, clears = issues.snapshot()
	if len(active) != 1 || clears != 1 {
		t.Fatalf("records() cleared report-bus warning during active write failure: active=%v raises=%d clears=%d",
			active, raises, clears)
	}

	// 5. Subsequent successful append clears the write failure and report-bus warning.
	delete(st.failPut, histKey)
	if err := hist.append(ctx, testHistGroup, rec); err != nil {
		t.Fatalf("recovery append failed: %v", err)
	}
	if fails := hist.failures(); len(fails) != 0 {
		t.Fatalf("failures after write recovery = %v, want empty", fails)
	}
	active, raises, clears = issues.snapshot()
	if len(active) != 0 || raises != 2 || clears != 2 {
		t.Fatalf("after write recovery: active=%v raises=%d clears=%d, want empty/2/2", active, raises, clears)
	}
}

// TestChangeLogClearsWarningAfterLostRaiseAcknowledgement proves that when
// RaiseIssue times out after the daemon recorded the warning, retries still
// re-raise and recovery still sends ClearIssue to clear the stale warning.
//
// VALIDATES: historyIssueUnconfirmed tracking across lost RaiseIssue acks.
// PREVENTS: stale report-bus warnings surviving history recovery.
func TestChangeLogClearsWarningAfterLostRaiseAcknowledgement(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	hist := newHistoryStore(st)
	issues := &lostAckIssues{loseAck: true}
	hist.setIssues(issues)

	histKey := policygroup.HistoryKey(testHistGroup)
	now := time.Date(2026, 12, 15, 11, 30, 0, 0, time.UTC)
	rec := changeRecord{Time: now, Group: testHistGroup, Source: sourceKindDNS}

	// First failed write: daemon records warning, ack is lost (DeadlineExceeded).
	st.failPut[histKey] = errHistWriteFailed
	if err := hist.append(ctx, testHistGroup, rec); !errors.Is(err, errHistWriteFailed) {
		t.Fatalf("first append error = %v, want %v", err, errHistWriteFailed)
	}
	active, raises, clears := issues.snapshot()
	if len(active) != 1 || raises != 1 || clears != 0 {
		t.Fatalf("after lost-ack raise: active=%d raises=%d clears=%d, want 1/1/0", len(active), raises, clears)
	}

	// Retry failed write while still unconfirmed: RaiseIssue is retried.
	if err := hist.append(ctx, testHistGroup, rec); !errors.Is(err, errHistWriteFailed) {
		t.Fatalf("second append error = %v, want %v", err, errHistWriteFailed)
	}
	active, raises, clears = issues.snapshot()
	if len(active) != 1 || raises != 2 || clears != 0 {
		t.Fatalf("after retry raise: active=%d raises=%d clears=%d, want 1/2/0", len(active), raises, clears)
	}

	// Recovery write succeeds even though no raise was ever acknowledged:
	// ClearIssue MUST still be sent and clear the daemon's active warning.
	delete(st.failPut, histKey)
	if err := hist.append(ctx, testHistGroup, rec); err != nil {
		t.Fatalf("recovery append failed: %v", err)
	}
	active, raises, clears = issues.snapshot()
	if len(active) != 0 || raises != 2 || clears != 1 {
		t.Fatalf("after recovery: active=%v raises=%d clears=%d, want empty/2/1", active, raises, clears)
	}
}

// TestChangeLogEvictsAtTheBound verifies the exact maxChangeLogLines (500)
// boundary: 499 and 500 records are kept whole, and the 501st evicts the
// oldest record from the head.
//
// VALIDATES: exact maxChangeLogLines boundary eviction in historyStore.append.
// PREVENTS: off-by-one eviction or unbounded line accumulation.
func TestChangeLogEvictsAtTheBound(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	hist := newHistoryStore(st)
	base := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	appendN := func(start, end int) {
		t.Helper()
		for i := start; i <= end; i++ {
			if err := hist.append(ctx, "g", changeRecord{
				Time:      base.Add(time.Duration(i) * time.Second),
				Group:     "g",
				Source:    sourceKindDNS,
				IPv4Count: i,
			}); err != nil {
				t.Fatalf("append %d: %v", i, err)
			}
		}
	}

	appendN(1, maxChangeLogLines-1)
	recs, err := hist.records(ctx, "g", 0)
	if err != nil {
		t.Fatalf("records at 499: %v", err)
	}
	if len(recs) != maxChangeLogLines-1 || recs[0].IPv4Count != 1 || recs[len(recs)-1].IPv4Count != maxChangeLogLines-1 {
		t.Fatalf("at 499: len=%d first=%d last=%d", len(recs), recs[0].IPv4Count, recs[len(recs)-1].IPv4Count)
	}

	appendN(maxChangeLogLines, maxChangeLogLines)
	recs, err = hist.records(ctx, "g", 0)
	if err != nil {
		t.Fatalf("records at 500: %v", err)
	}
	if len(recs) != maxChangeLogLines || recs[0].IPv4Count != 1 || recs[len(recs)-1].IPv4Count != maxChangeLogLines {
		t.Fatalf("at 500: len=%d first=%d last=%d", len(recs), recs[0].IPv4Count, recs[len(recs)-1].IPv4Count)
	}

	appendN(maxChangeLogLines+1, maxChangeLogLines+1)
	recs, err = hist.records(ctx, "g", 0)
	if err != nil {
		t.Fatalf("records at 501: %v", err)
	}
	if len(recs) != maxChangeLogLines {
		t.Fatalf("at 501: len=%d, want %d", len(recs), maxChangeLogLines)
	}
	if recs[0].IPv4Count != 2 {
		t.Errorf("at 501: oldest IPv4Count = %d, want 2 (head evicted)", recs[0].IPv4Count)
	}
	if recs[len(recs)-1].IPv4Count != maxChangeLogLines+1 {
		t.Errorf("at 501: newest IPv4Count = %d, want %d", recs[len(recs)-1].IPv4Count, maxChangeLogLines+1)
	}
}

// TestEvictOldestKeepsTheNewest verifies under-bound appends retain every
// record intact from oldest to newest.
//
// VALIDATES: order preservation and non-eviction below maxChangeLogLines.
// PREVENTS: accidental truncation or reordering of recent change history.
func TestEvictOldestKeepsTheNewest(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	hist := newHistoryStore(st)
	base := time.Date(2026, 12, 15, 12, 30, 0, 0, time.UTC)

	for i := 1; i <= 5; i++ {
		if err := hist.append(ctx, testHistGroup, changeRecord{
			Time:      base.Add(time.Duration(i) * time.Minute),
			Group:     testHistGroup,
			Source:    sourceKindDNS,
			IPv4Count: i,
		}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}

	recs, err := hist.records(ctx, testHistGroup, 0)
	if err != nil {
		t.Fatalf("records: %v", err)
	}
	if len(recs) != 5 {
		t.Fatalf("len(recs) = %d, want 5", len(recs))
	}
	for i := range recs {
		wantCount := i + 1
		if recs[i].IPv4Count != wantCount {
			t.Errorf("recs[%d].IPv4Count = %d, want %d", i, recs[i].IPv4Count, wantCount)
		}
	}
}

// TestEvictOldestTrimsToTheBound verifies trimHistoryLinesToCap drops from the
// head and preserves the exact contiguous newest tail within maxBytes.
//
// VALIDATES: byte-cap trimming logic in trimHistoryLinesToCap.
// PREVENTS: dropping newest lines, producing partial lines, or exceeding cap.
func TestEvictOldestTrimsToTheBound(t *testing.T) {
	lines := [][]byte{
		[]byte("line-00001"),
		[]byte("line-00002"),
		[]byte("line-00003"),
		[]byte("line-00004"),
		[]byte("line-00005"),
		[]byte("line-00006"),
	}
	// Each line is 10 bytes + 1 newline = 11 bytes. Cap of 35 fits 3 lines (33 bytes).
	got := trimHistoryLinesToCap(lines, 35)
	want := []byte("line-00004\nline-00005\nline-00006\n")
	if !bytes.Equal(got, want) {
		t.Fatalf("trimHistoryLinesToCap = %q (%d bytes), want %q (%d bytes)", got, len(got), want, len(want))
	}
}

// TestChangeLogRecordsLimitReadsTheTail verifies historyStore.records with a
// positive limit returns only the last limit records in chronological order.
//
// VALIDATES: tail slicing in historyStore.records when limit > 0.
// PREVENTS: returning oldest records instead of newest when capped.
func TestChangeLogRecordsLimitReadsTheTail(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	hist := newHistoryStore(st)
	base := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)

	for i := 1; i <= 10; i++ {
		if err := hist.append(ctx, testHistGroup, changeRecord{
			Time:      base.Add(time.Duration(i) * time.Minute),
			Group:     testHistGroup,
			Source:    sourceKindDNS,
			IPv4Count: i,
		}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}

	tail, err := hist.records(ctx, testHistGroup, 3)
	if err != nil {
		t.Fatalf("records(limit=3): %v", err)
	}
	if len(tail) != 3 {
		t.Fatalf("len(tail) = %d, want 3", len(tail))
	}
	wantCounts := []int{8, 9, 10}
	for i, want := range wantCounts {
		if tail[i].IPv4Count != want {
			t.Errorf("tail[%d].IPv4Count = %d, want %d", i, tail[i].IPv4Count, want)
		}
	}
}

// TestChangeLogSkipsATruncatedTail verifies historyStore.records tolerates a
// corrupt or truncated JSONL line and still returns all valid records.
//
// VALIDATES: resilient JSONL decoding in historyStore.records.
// PREVENTS: a single corrupt line hiding all preceding valid change history.
func TestChangeLogSkipsATruncatedTail(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	hist := newHistoryStore(st)
	base := time.Date(2026, 12, 15, 13, 30, 0, 0, time.UTC)

	for i := 1; i <= 2; i++ {
		if err := hist.append(ctx, testHistGroup, changeRecord{
			Time:      base.Add(time.Duration(i) * time.Minute),
			Group:     testHistGroup,
			Source:    sourceKindDNS,
			IPv4Count: i,
		}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}

	histKey := policygroup.HistoryKey(testHistGroup)
	raw, found, err := st.StateGet(ctx, histKey)
	if err != nil || !found {
		t.Fatalf("StateGet = (%v, %v), want found", found, err)
	}
	corrupt := make([]byte, len(raw), len(raw)+64)
	copy(corrupt, raw)
	corrupt = append(corrupt, []byte(`{"time":"2026-12-15T13:33:00Z","group":"cdn`)...)
	if err := st.StatePut(ctx, histKey, corrupt); err != nil {
		t.Fatalf("StatePut corrupt: %v", err)
	}

	recs, err := hist.records(ctx, testHistGroup, 0)
	if err != nil {
		t.Fatalf("records returned error on truncated tail: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("len(recs) = %d, want 2 valid records", len(recs))
	}
	if recs[0].IPv4Count != 1 || recs[1].IPv4Count != 2 {
		t.Errorf("valid records = [%d, %d], want [1, 2]", recs[0].IPv4Count, recs[1].IPv4Count)
	}
}

// TestChangeLogRefusesWithNoPath verifies newHistoryStore(nil) refuses writes
// with an error and failure record while reads return empty without error.
//
// VALIDATES: nil stateIO handling in historyStore.append and records.
// PREVENTS: nil-pointer panics or silent write success when state store is absent.
func TestChangeLogRefusesWithNoPath(t *testing.T) {
	ctx := context.Background()
	hist := newHistoryStore(nil)
	issues := &recordedIssues{}
	hist.setIssues(issues)

	err := hist.append(ctx, testHistGroup, changeRecord{
		Time:   time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC),
		Group:  testHistGroup,
		Source: sourceKindDNS,
	})
	if err == nil {
		t.Fatal("append with nil stateIO succeeded, want error")
	}
	if fails := hist.failures(); fails[testHistGroup] == "" {
		t.Fatalf("failures = %v, want failure recorded for %s", fails, testHistGroup)
	}
	active, raises, _ := issues.snapshot()
	if len(active) != 1 || raises != 1 {
		t.Fatalf("report bus = (active=%d, raises=%d), want (1, 1)", len(active), raises)
	}

	recs, readErr := hist.records(ctx, testHistGroup, 0)
	if readErr != nil {
		t.Fatalf("records with nil stateIO returned error: %v", readErr)
	}
	if len(recs) != 0 {
		t.Errorf("records with nil stateIO = %v, want empty", recs)
	}
}
