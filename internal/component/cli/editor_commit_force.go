// Design: docs/guide/config-editor.md -- `commit now force` over another user's conflicting change
// Overview: editor_commit.go -- per-session commit protocol
// Related: editor_draft.go -- liveOverlaps, checkDraftChanged
// Related: editor_take_out.go -- takes the overridden changes out of the draft and of the change files

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// CommitSessionForce commits like CommitSession, but a LIVE or STALE conflict
// applies instead of refusing (AC-32). Every other user's pending change that
// conflicts LIVE is removed from that user's change file, or from the shared
// draft when that user already saved it, no other change of
// theirs is touched, and that user's editor is told who discarded what. A STALE
// conflict involves no other user's pending change, so it discards nothing.
func (e *Editor) CommitSessionForce() (*CommitResult, error) {
	return e.commitSession(true, sourceaccess.LocalCommitOrigin())
}

// CommitSessionForceWithOrigin is CommitSessionForce checked against the
// management commit lockout guard for origin.
func (e *Editor) CommitSessionForceWithOrigin(origin sourceaccess.CommitOrigin) (*CommitResult, error) {
	return e.commitSession(true, origin)
}

// CommitSessionCandidateForce is CommitSessionCandidate with force. The
// overridden changes are discarded when MarkCommittedContent confirms the
// daemon took the candidate.
func (e *Editor) CommitSessionCandidateForce(stamp time.Time) (*CommitResult, string, error) {
	return e.commitSessionCandidate(stamp, true, sourceaccess.LocalCommitOrigin())
}

// CommitSessionCandidateForceWithOrigin is CommitSessionCandidateForce checked
// against the management commit lockout guard for origin.
func (e *Editor) CommitSessionCandidateForceWithOrigin(stamp time.Time, origin sourceaccess.CommitOrigin) (*CommitResult, string, error) {
	return e.commitSessionCandidate(stamp, true, origin)
}

// DiscardNoticePath returns the file that tells user what a forced commit by
// another user discarded. It does not share the change-file prefix, so no
// pending-change scan reads it.
func DiscardNoticePath(configPath, user string) string {
	var tb textbuf.Buffer
	return tb.Str(configPath).Str(".discarded.").Str(sanitizeUser(user)).String()
}

// overriddenNotDiscarded is what a forced commit that landed reports when its
// discard of the overridden changes failed: those changes stay pending for
// their owners, and the owner's next commit would apply them again.
func overriddenNotDiscarded(err error) error {
	return fmt.Errorf("commit applied, but the changes it overrode were not discarded and stay pending for their owners: %w", err)
}

// discardOverridden takes each overridden change from its owner and leaves that
// owner a notice. The change file and the notice of each owner are written
// first, and the draft once, last, without the changes of all of them. An owner
// whose change file fails keeps every change, and the others lose theirs. The
// caller MUST hold guard, and MUST have written the forced commit: the draft is
// computed on it.
func (e *Editor) discardOverridden(guard storage.WriteGuard, overlaps []liveOverlap) error {
	if len(overlaps) == 0 {
		return nil
	}
	byUser := make(map[string][]liveOverlap)
	for i := range overlaps {
		user, _, _ := strings.Cut(overlaps[i].other.SessionID, "@")
		byUser[user] = append(byUser[user], overlaps[i])
	}
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return fmt.Errorf("forced commit: %w", err)
	}
	drafted := false
	var failures []error
	for _, user := range slices.Sorted(maps.Keys(byUser)) {
		files := resumeFiles{saved: saved.clone(), path: ChangePath(e.originalPath, user)}
		found, taken, err := e.discardUserChanges(guard, &files, byUser[user])
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if taken.draft {
			saved, drafted = files.saved, true
		}
		if err := e.tellOverridden(guard, user, byUser[user], found); err != nil {
			failures = append(failures, err)
		}
	}
	if drafted {
		if err := e.settleDraft(guard, saved); err != nil {
			failures = append(failures, fmt.Errorf("forced commit: %w", err))
		}
	}
	return errors.Join(failures...)
}

// discardUserChanges takes the overridden changes of one account out of files,
// and writes its change file. The caller MUST write the draft. found answers,
// for each of owned, whether it was still pending. A change that is not saved is
// in the change file, a saved leaf in the draft, a saved operation in both.
func (e *Editor) discardUserChanges(guard storage.WriteGuard, files *resumeFiles, owned []liveOverlap) (found []bool, taken takenOut, err error) {
	files.tree, files.meta, files.ops, err = e.readChangeFile(guard, files.path)
	if err != nil {
		return nil, takenOut{}, err
	}
	found = make([]bool, len(owned))
	rule, err := e.takeOutOverridden(owned, found)
	if err != nil {
		return nil, takenOut{}, err
	}
	sessions := make([]string, 0, len(owned))
	for i := range owned {
		sessions = append(sessions, owned[i].other.SessionID)
	}
	slices.Sort(sessions)
	for _, session := range slices.Compact(sessions) {
		out, err := e.takeOut(guard, files, session, rule)
		if err != nil {
			return nil, takenOut{}, fmt.Errorf("forced commit: %w", err)
		}
		taken.draft = taken.draft || out.draft
		taken.file = taken.file || out.file
	}
	if !taken.file {
		return found, taken, nil
	}
	if err := e.writeChangeFileRemainder(guard, files.path, files.tree, files.meta, files.ops); err != nil {
		return nil, takenOut{}, fmt.Errorf("forced commit: rewrite %s: %w", files.path, err)
	}
	return found, taken, nil
}

// tellOverridden appends one notice line for each change of owned that found
// says was taken: the conflict path and who forced. A notice for a change that
// was not there would be false. The owner's editor rebuilds its working tree
// from the rewritten files when it reads the notice (TakeDiscardNotice).
func (e *Editor) tellOverridden(guard storage.WriteGuard, user string, owned []liveOverlap, found []bool) error {
	noticePath := DiscardNoticePath(e.originalPath, user)
	previous, err := guard.ReadFile(noticePath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("forced commit: read %s: %w", noticePath, err)
	}
	lines := parseDiscardNotice(previous)

	stamp := nextNoticeStamp(lines)
	added := 0
	for i := range owned {
		if !found[i] {
			continue
		}
		lines = append(lines, discardNoticeLine{stamp: stamp, path: owned[i].conflict.Path, forcer: e.session.User})
		added++
	}
	if added == 0 {
		return nil
	}
	if err := writeDiscardNotice(guard, noticePath, lines); err != nil {
		return fmt.Errorf("forced commit: %w", err)
	}
	return nil
}

// The discard notice is one file per user, a log every session of that user
// reads: each line is "<stamp>\t<shown>\t<path>\t<forcer>", stamp and
// shown in Unix nanoseconds, shown 0 until a session first showed the line. An
// entry of a resume has resumeNoticeWord for the path (editor_resume_notice.go).
// Each session shows every line stamped after the last one it showed, so all
// of a user's sessions are told, once each. A session starts past the lines
// some session already showed (startDiscardNotice), so a session opened later
// is told only what no session told. No line expires by age: a session that
// polls rarely (a web session with no page open) is told whenever it next
// looks. Stamps only grow, because a new stamp is later than every logged one
// and the log, once written, always keeps its newest line. The log keeps at
// most discardNoticeLinesMax lines, dropping the oldest.
const discardNoticeLinesMax = 64

// discardNoticeLine is one line of the discard notice log.
type discardNoticeLine struct {
	stamp  int64
	shown  int64
	path   string
	forcer string
}

// nextNoticeStamp is later than every line already logged, so a session that
// showed those never takes a new line for a seen one.
func nextNoticeStamp(lines []discardNoticeLine) int64 {
	stamp := time.Now().UnixNano()
	for _, line := range lines {
		stamp = max(stamp, line.stamp+1)
	}
	return stamp
}

// parseDiscardNotice reads the notice log; a line it cannot read is skipped.
func parseDiscardNotice(data []byte) []discardNoticeLine {
	var lines []discardNoticeLine
	for raw := range strings.Lines(string(data)) {
		fields := strings.SplitN(strings.TrimRight(raw, "\n"), "\t", 4)
		if len(fields) != 4 {
			continue
		}
		stamp, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			continue
		}
		shown, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		lines = append(lines, discardNoticeLine{stamp: stamp, shown: shown, path: fields[2], forcer: fields[3]})
	}
	return lines
}

// writeDiscardNotice keeps the newest discardNoticeLinesMax lines and writes
// the log. The caller MUST hold guard and pass at least one line.
func writeDiscardNotice(guard storage.WriteGuard, noticePath string, lines []discardNoticeLine) error {
	kept := lines
	if len(kept) > discardNoticeLinesMax {
		kept = kept[len(kept)-discardNoticeLinesMax:]
	}
	var tb textbuf.Buffer
	for _, line := range kept {
		tb.Int(line.stamp).Byte('\t').Int(line.shown).Byte('\t').Str(line.path).Byte('\t').Str(line.forcer).Byte('\n')
	}
	if err := guard.WriteFile(noticePath, []byte(tb.String()), 0o600); err != nil {
		return fmt.Errorf("discard notice: write %s: %w", noticePath, err)
	}
	return nil
}

// TakeDiscardNotice returns, once for this session, what forced commits by
// other users discarded from this user's changes, and what a resume replaced,
// one line for each value. It also rebuilds this editor's working tree without
// the discarded values: PendingDiscardNotice, then AckDiscardNotice. An empty
// answer means there is no notice.
func (e *Editor) TakeDiscardNotice() string {
	notice, through := e.PendingDiscardNotice()
	if through == 0 {
		return notice
	}
	if err := e.AckDiscardNotice(through); err != nil {
		var tb textbuf.Buffer
		return tb.Str(notice).Str("; your editor could not reload, so it may still show the discarded value until you reconnect: ").Err(err).String()
	}
	return notice
}

// PendingDiscardNotice returns what this session has not yet shown of the
// user's discard notice, and the stamp it runs through; the caller MUST call
// AckDiscardNotice with that stamp once the notice reached the user, and the
// notice is offered again until it does. A through of 0 with a notice means
// the log could not be read: said, because dropping it would hide a discarded
// change from its owner.
func (e *Editor) PendingDiscardNotice() (string, int64) {
	noticePath := DiscardNoticePath(e.originalPath, e.session.User)
	if !e.store.Exists(noticePath) {
		return "", 0
	}
	data, err := e.store.ReadFile(noticePath)
	if errors.Is(err, fs.ErrNotExist) {
		return "", 0
	}
	if err != nil {
		return "a forced commit or a resume dropped some of your changes, and the notice could not be read: " + err.Error(), 0
	}
	var tb textbuf.Buffer
	var through int64
	for _, line := range parseDiscardNotice(data) {
		if line.stamp <= e.discardNoticeSeen {
			continue
		}
		if through != 0 {
			tb.Str("; ")
		}
		through = max(through, line.stamp)
		if replaced, resumed := line.replaced(); resumed {
			tb.Str(resumeNoticeText(replaced))
			continue
		}
		tb.Str("Your change at ").Str(line.path).Str(" was discarded by ").Str(line.forcer).Str("'s forced commit")
	}
	return tb.String(), through
}

// AckDiscardNotice records that this session showed the notice through the
// stamp PendingDiscardNotice returned, marks those lines shown in the log,
// and rebuilds the view from disk: the editor still holds the discarded value
// in its working tree and meta, which show and show | changes read. It MUST be
// called after PendingDiscardNotice, once the notice reached the user.
//
// When the forced commit left this session nothing pending, an editor that may
// create also takes the configuration as it is now for its next changes
// (acceptCommittedView). With a change left it keeps the baseline of that
// change.
//
// The seen marker moves only once the lock is held: an ack that cannot lock
// rebuilds nothing, so the notice is offered again at the next poll.
func (e *Editor) AckDiscardNotice(through int64) error {
	if through <= e.discardNoticeSeen {
		return nil
	}

	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock

	e.discardNoticeSeen = through
	noticePath := DiscardNoticePath(e.originalPath, e.session.User)
	data, err := guard.ReadFile(noticePath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("discard notice: read %s: %w", noticePath, err)
	}
	lines := parseDiscardNotice(data)
	marked := false
	shown := time.Now().UnixNano()
	for i := range lines {
		if lines[i].stamp <= through && lines[i].shown == 0 {
			lines[i].shown = shown
			marked = true
		}
	}
	if marked {
		if err := writeDiscardNotice(guard, noticePath, lines); err != nil {
			draftLogger.Warn("discard notice shown but not marked", "path", noticePath, "error", err)
		}
	}
	if e.baseline == baselineRequired {
		return e.reloadSessionView(guard)
	}
	_, meta, ops, err := e.readChangeFile(guard, ChangePath(e.originalPath, e.session.User))
	if err != nil {
		return err
	}
	pending, err := e.sessionPending(guard, meta, ops)
	if err != nil {
		return err
	}
	if pending {
		return e.reloadSessionView(guard)
	}
	return e.acceptCommittedView(guard)
}

// startDiscardNotice places a new session's seen marker before the first line
// no session showed yet, or past the whole log when every line was shown: the
// session is then told what no session told, and not what another session of
// the user already reported. A log it cannot read leaves the marker at zero,
// so the session is told every line rather than none.
func (e *Editor) startDiscardNotice() {
	// A store-less editor (NewLooseFileEditor) has no log: no forced commit
	// can reach its changes.
	if e.store == nil {
		return
	}
	noticePath := DiscardNoticePath(e.originalPath, e.session.User)
	data, err := e.store.ReadFile(noticePath)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		draftLogger.Warn("discard notice unreadable at session start; every line will be shown", "path", noticePath, "error", err)
		return
	}
	for _, line := range parseDiscardNotice(data) {
		if line.shown == 0 {
			return
		}
		e.discardNoticeSeen = line.stamp
	}
}
