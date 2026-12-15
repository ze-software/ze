// Design: docs/architecture/address-group-owner.md -- bounded statestore change history
// Related: datasets.go -- appends a changeRecord whenever a group's membership changes
// Related: command.go -- reads recent history for `show policy address-group`

package addressgroup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	changeLogFix = "ze show diagnostic " + codeAddressGroupChangeLog
	// maxChangeLogLines bounds decoded entries even for tiny records.
	maxChangeLogLines = 500
	// changeLogMaxBytes bounds the serialized JSONL value per group in statestore.
	changeLogMaxBytes = zefs.AddressGroupHistoryValueMax
)

// changeRecord is one JSON-lines entry stored under
// meta/address-group/history/{group}.
//
// Old and New are both serialized even when one side is empty so a reader never
// has to infer direction from an absent field: an empty Old with non-empty New
// is a name that arrived, and the reverse is one that went away.
type changeRecord struct {
	Time      time.Time `json:"time"`
	Group     string    `json:"group"`
	Source    string    `json:"source"`
	Name      string    `json:"name,omitempty"`
	Family    string    `json:"family,omitempty"`
	Status    string    `json:"status,omitempty"`
	Old       []string  `json:"old"`
	New       []string  `json:"new"`
	IPv4Count int       `json:"ipv4-count"`
	IPv6Count int       `json:"ipv6-count"`
	Digest    string    `json:"digest,omitempty"`
}

type historyIssueState uint8

const (
	historyIssueAbsent historyIssueState = iota
	// An unacknowledged raise or clear may already have reached the daemon.
	historyIssueUnconfirmed
	historyIssueActive
)

// historyStore persists bounded per-group membership change history in the
// daemon's managed state store under meta/address-group/history/{group} via
// SDK StateGet/StatePut so internal and forked plugins share one atomic path.
// Safe for concurrent use.
type historyStore struct {
	mu           sync.Mutex
	state        stateIO
	failed       map[string]string // group -> last error message
	appendFailed map[string]bool   // group -> active write failure (not cleared by read)

	reportMu   sync.Mutex
	issues     issueReporter
	issueState map[string]historyIssueState // group -> report-bus warning state
}

func newHistoryStore(state stateIO) *historyStore {
	return &historyStore{
		state:        state,
		failed:       make(map[string]string),
		appendFailed: make(map[string]bool),
		issueState:   make(map[string]historyIssueState),
	}
}

func (l *historyStore) setIssues(issues issueReporter) {
	l.reportMu.Lock()
	l.issues = issues
	l.reportMu.Unlock()
}

// append adds record to group's bounded JSONL history in statestore, evicting
// the oldest lines whenever the encoded payload would exceed
// zefs.AddressGroupHistoryValueMax (64 KiB) or maxChangeLogLines.
func (l *historyStore) append(ctx context.Context, group string, record changeRecord) error {
	if record.Old == nil {
		record.Old = []string{}
	}
	if record.New == nil {
		record.New = []string{}
	}
	line, err := json.Marshal(&record)
	if err != nil {
		return err
	}
	if len(line)+1 > changeLogMaxBytes {
		record.Old = []string{}
		record.New = []string{}
		line, err = json.Marshal(&record)
		if err != nil {
			return err
		}
		if len(line)+1 > changeLogMaxBytes {
			return errors.New("address-group: change-log record exceeds history value bound")
		}
	}

	l.mu.Lock()
	state := l.state
	l.mu.Unlock()
	if state == nil {
		err := errors.New("address-group: state store is unavailable for history write")
		l.recordFailure(group, "write", err, true)
		return err
	}

	key := policygroup.HistoryKey(group)
	existing, found, readErr := state.StateGet(ctx, key)
	if readErr != nil {
		l.recordFailure(group, "read", readErr, true)
		return readErr
	}

	var lines [][]byte
	if found && len(existing) > 0 {
		for rawLine := range bytes.SplitSeq(existing, []byte{'\n'}) {
			if len(rawLine) == 0 {
				continue
			}
			lines = append(lines, rawLine)
		}
	}
	lines = append(lines, line)
	if len(lines) > maxChangeLogLines {
		lines = lines[len(lines)-maxChangeLogLines:]
	}

	encoded := trimHistoryLinesToCap(lines, changeLogMaxBytes)
	if writeErr := state.StatePut(ctx, key, encoded); writeErr != nil {
		l.recordFailure(group, "write", writeErr, true)
		return writeErr
	}
	l.clearFailure(group, true)
	return nil
}

// records reads group's bounded change history from statestore, returning at
// most limit newest entries (or all entries when limit <= 0).
func (l *historyStore) records(ctx context.Context, group string, limit int) ([]changeRecord, error) {
	l.mu.Lock()
	state := l.state
	l.mu.Unlock()
	// refuse-by-default: guards buildShowRow -- history is omitted before the state store binds
	if state == nil {
		return nil, nil
	}
	data, found, err := state.StateGet(ctx, policygroup.HistoryKey(group))
	if err != nil {
		l.recordFailure(group, "read", err, false)
		return nil, err
	}
	l.clearFailure(group, false)
	// refuse-by-default: guards buildShowRow -- an absent history key means no changes recorded yet
	if !found {
		return nil, nil
	}
	if len(data) == 0 {
		return nil, nil
	}
	var out []changeRecord
	for rawLine := range bytes.SplitSeq(data, []byte{'\n'}) {
		if len(rawLine) == 0 {
			continue
		}
		var rec changeRecord
		if json.Unmarshal(rawLine, &rec) != nil {
			continue
		}
		out = append(out, rec)
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

// failures returns a snapshot of active change-log failures keyed by group for
// the runtime doctor check.
func (l *historyStore) failures() map[string]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.failed) == 0 {
		return nil
	}
	out := make(map[string]string, len(l.failed))
	maps.Copy(out, l.failed)
	return out
}

func (l *historyStore) recordFailure(group, op string, err error, isWrite bool) {
	var msg textbuf.Buffer
	msg.Str("address-group: could not ").Str(op).Str(" change history for ").Str(group)
	msg.Str(" (").Err(err).Byte(')')
	text := msg.String()

	logger().Warn(text, "group", group, "code", codeAddressGroupChangeLog, "fix", changeLogFix)

	l.mu.Lock()
	l.failed[group] = text
	if isWrite {
		l.appendFailed[group] = true
	}
	l.mu.Unlock()

	l.reportMu.Lock()
	defer l.reportMu.Unlock()
	if l.issues == nil {
		return
	}
	if l.issueState[group] == historyIssueActive {
		return
	}
	l.issueState[group] = historyIssueUnconfirmed
	ctx, cancel := context.WithTimeout(context.Background(), issueReportTimeout)
	defer cancel()
	if raiseErr := l.issues.RaiseIssue(ctx, sdk.Issue{
		Severity: rpc.ReportWarning,
		Code:     codeAddressGroupChangeLog,
		Subject:  cutAtRune(policygroup.HistoryKey(group), rpc.ReportSubjectMax),
		Message:  cutAtRune(text, rpc.ReportMessageMax),
		Fix:      changeLogFix,
	}); raiseErr != nil {
		logger().Warn("address-group: report bus did not acknowledge change-history warning",
			"group", group, "error", raiseErr, "code", codeAddressGroupChangeLog, "fix", changeLogFix)
		return
	}
	l.issueState[group] = historyIssueActive
}

func (l *historyStore) clearFailure(group string, isWrite bool) {
	l.mu.Lock()
	if isWrite {
		delete(l.appendFailed, group)
	} else if l.appendFailed[group] {
		l.mu.Unlock()
		return
	}
	delete(l.failed, group)
	l.mu.Unlock()

	l.reportMu.Lock()
	defer l.reportMu.Unlock()
	if l.issues == nil {
		return
	}
	if l.issueState[group] == historyIssueAbsent {
		return
	}
	l.issueState[group] = historyIssueUnconfirmed
	ctx, cancel := context.WithTimeout(context.Background(), issueReportTimeout)
	defer cancel()
	if clearErr := l.issues.ClearIssue(ctx, codeAddressGroupChangeLog, cutAtRune(policygroup.HistoryKey(group), rpc.ReportSubjectMax)); clearErr != nil {
		logger().Warn("address-group: report bus did not acknowledge clearing change-history warning",
			"group", group, "error", clearErr, "code", codeAddressGroupChangeLog, "fix", changeLogFix)
		return
	}
	delete(l.issueState, group)
}

// trimHistoryLinesToCap drops oldest lines from the front until the newline-
// terminated concatenation fits within maxBytes.
func trimHistoryLinesToCap(lines [][]byte, maxBytes int) []byte {
	total := 0
	for _, line := range lines {
		total += len(line) + 1
	}
	start := 0
	for start < len(lines)-1 && total > maxBytes {
		total -= len(lines[start]) + 1
		start++
	}
	buf := make([]byte, 0, total)
	for _, line := range lines[start:] {
		buf = append(buf, line...)
		buf = append(buf, '\n')
	}
	return buf
}
