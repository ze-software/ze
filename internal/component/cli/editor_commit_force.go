// Design: docs/guide/config-editor.md -- `commit now force` over another user's conflicting change
// Overview: editor_commit.go -- per-session commit protocol
// Related: editor_draft.go -- liveOverlaps, checkDraftChanged

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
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

// discardOverridden removes each overridden change from its owner's change
// file and leaves that owner a notice. The caller MUST hold guard.
func (e *Editor) discardOverridden(guard storage.WriteGuard, overlaps []liveOverlap) error {
	if len(overlaps) == 0 {
		return nil
	}
	byUser := make(map[string][]liveOverlap)
	for i := range overlaps {
		user, _, _ := strings.Cut(overlaps[i].other.SessionID, "@")
		byUser[user] = append(byUser[user], overlaps[i])
	}
	for user, owned := range byUser {
		if err := e.discardUserChanges(guard, user, owned); err != nil {
			return err
		}
	}
	return nil
}

// discardUserChanges removes the overridden changes from wherever the owner
// holds them, then appends one notice line per change it removed: the
// conflict path and who forced. A pending change lives in the owner's change
// file until the owner saves, and in the shared draft after (SaveDraft). One
// saved under the owner's own delete is in both. So both are rewritten; a notice
// for a change found in neither would be false.
// The owner's editor rebuilds its working tree from the rewritten files when
// it reads the notice (TakeDiscardNotice).
func (e *Editor) discardUserChanges(guard storage.WriteGuard, user string, owned []liveOverlap) error {
	// The draft goes first: the change file keeps a creation while the draft
	// still holds a leaf of the entry (dropIdleSources).
	fromDraft, err := e.discardFromDraft(guard, owned)
	if err != nil {
		return err
	}
	fromChange, err := e.discardFromChangeFile(guard, user, owned)
	if err != nil {
		return err
	}

	noticePath := DiscardNoticePath(e.originalPath, user)
	previous, err := guard.ReadFile(noticePath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("forced commit: read %s: %w", noticePath, err)
	}
	lines := parseDiscardNotice(previous)

	// The stamp is later than every line already logged, so a session that
	// showed those never takes this commit's lines for seen ones.
	now := time.Now()
	stamp := now.UnixNano()
	for _, line := range lines {
		stamp = max(stamp, line.stamp+1)
	}
	added := 0
	for i := range owned {
		if !fromChange[i] && !fromDraft[i] {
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

// discardFromChangeFile rewrites one user's change file without the
// overridden changes. It reports, per overlap, whether the change was there.
// The caller MUST have run discardFromDraft.
func (e *Editor) discardFromChangeFile(guard storage.WriteGuard, user string, owned []liveOverlap) ([]bool, error) {
	removed := make([]bool, len(owned))
	changePath := ChangePath(e.originalPath, user)
	tree, meta, ops, err := e.readChangeFile(guard, changePath)
	if err != nil {
		return nil, err
	}
	before := ops
	if slices.ContainsFunc(ops, func(op config.StructuralOp) bool {
		return op.Type == config.StructuralOpCreateEntry
	}) {
		before = slices.Clone(ops)
	}
	for i := range owned {
		ops, removed[i], err = e.removePendingChange(tree, meta, ops, owned[i].other)
		if err != nil {
			return nil, err
		}
	}
	if !slices.Contains(removed, true) {
		return removed, nil
	}
	for i := range owned {
		ops, err = e.dropIdleSources(guard, meta, ops, owned[i].other.SessionID)
		if err != nil {
			return nil, fmt.Errorf("forced commit: drop emptied entries: %w", err)
		}
	}
	if err := e.pruneDiscardedCreations(guard, changePath, before, ops, meta); err != nil {
		return nil, fmt.Errorf("forced commit: prune created entries: %w", err)
	}
	if changeFileEmpty(meta, ops) {
		if err := guard.Remove(changePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("forced commit: remove %s: %w", changePath, err)
		}
		return removed, nil
	}
	output := config.SerializeChangeFile(tree, meta, ops, e.schema)
	if err := guard.WriteFile(changePath, []byte(output), 0o600); err != nil {
		return nil, fmt.Errorf("forced commit: rewrite %s: %w", changePath, err)
	}
	return removed, nil
}

// discardFromDraft takes the overridden changes the owner already saved out
// of the shared draft. The draft holds a whole tree, so a removed change puts
// back the committed value at its path (the forced one), where a change file
// would simply lose the leaf. It reports, per overlap, whether the change was
// there. The caller MUST have written the forced commit to the config file.
func (e *Editor) discardFromDraft(guard storage.WriteGuard, owned []liveOverlap) ([]bool, error) {
	removed := make([]bool, len(owned))
	draftPath := DraftPath(e.originalPath)
	data, err := guard.ReadFile(draftPath)
	if errors.Is(err, fs.ErrNotExist) {
		return removed, nil
	}
	if err != nil {
		return nil, fmt.Errorf("forced commit: read %s: %w", draftPath, err)
	}
	tree, meta, err := config.NewSetParser(e.schema).ParseWithMeta(string(data))
	if err != nil {
		return nil, fmt.Errorf("forced commit: draft %s does not parse: %w", draftPath, err)
	}
	paths := make([][]string, len(owned))
	for i := range owned {
		paths[i], err = config.ParseEditPath(owned[i].other.Path)
		if err != nil {
			return nil, err
		}
		removed[i] = removeMetaChange(meta, e.schema, owned[i].other, paths[i])
	}
	if !slices.Contains(removed, true) {
		return removed, nil
	}
	committed, err := e.readCommittedTreeFrom(guard)
	if err != nil {
		return nil, fmt.Errorf("forced commit: restore %s: %w", draftPath, err)
	}
	for i := range owned {
		if removed[i] {
			e.restoreCommittedValue(tree, committed, owned[i].other, paths[i])
		}
	}
	if len(meta.AllSessions()) == 0 {
		if err := guard.Remove(draftPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("forced commit: remove %s: %w", draftPath, err)
		}
		return removed, nil
	}
	output := config.SerializeSetWithMeta(tree, meta, e.schema)
	if err := guard.WriteFile(draftPath, []byte(output), 0o600); err != nil {
		return nil, fmt.Errorf("forced commit: rewrite %s: %w", draftPath, err)
	}
	return removed, nil
}

// restoreCommittedValue sets the leaf or leaf-list member a discarded change
// named back to what the committed tree holds there, absent included.
func (e *Editor) restoreCommittedValue(tree, committed *config.Tree, change config.PendingChange, parts []string) {
	if len(parts) == 0 {
		return
	}
	leaf := parts[len(parts)-1]
	parent := parts[:len(parts)-1]
	target := walkPath(tree, e.schema, parent)
	if target == nil {
		return
	}
	source := walkPath(committed, e.schema, parent)
	if change.Member != "" {
		if source != nil && source.HasMultiValueMember(leaf, change.Member) {
			target.AddMultiValueMember(leaf, change.Member)
			return
		}
		target.RemoveMultiValueMember(leaf, change.Member)
		return
	}
	if source != nil {
		// A leaf-list is restored member by member, deactivated ones included,
		// which its mirror alone cannot name.
		if states := source.GetMultiValuesState(leaf); len(states) > 0 && e.bracketLeafList(parent, leaf) != nil {
			target.SetMemberStates(leaf, states)
			return
		}
		if value, ok := source.Get(leaf); ok {
			e.storeLeaf(target, parent, leaf, value)
			return
		}
	}
	target.Delete(leaf)
}

// removePendingChange drops one pending change from a parsed change file and
// returns the structural ops that remain, and whether the change was there. A
// leaf entry leaves the meta and the tree; a leaf-list member entry takes only
// its own member, so the owner's other members survive; a structural op is
// matched by its pending-change key.
func (e *Editor) removePendingChange(tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp, change config.PendingChange) ([]config.StructuralOp, bool, error) {
	parts, err := config.ParseEditPath(change.Path)
	if err != nil {
		return nil, false, err
	}
	key := pendingChangeKey(change)
	removed := false
	kept := ops[:0]
	for i := range ops {
		if ops[i].SessionKey() == change.SessionID && pendingChangeKey(ops[i].PendingChange(e.schema)) == key {
			removed = true
			continue
		}
		kept = append(kept, ops[i])
	}

	if len(parts) == 0 {
		return kept, removed, nil
	}
	if !removeMetaChange(meta, e.schema, change, parts) {
		return kept, removed, nil
	}
	leaf := parts[len(parts)-1]
	if treeTarget := walkPath(tree, e.schema, parts[:len(parts)-1]); treeTarget != nil {
		if change.Member == "" {
			treeTarget.Delete(leaf)
		} else {
			treeTarget.RemoveMultiValueMember(leaf, change.Member)
		}
	}
	return kept, true, nil
}

// removeMetaChange removes one pending change's meta entry and reports whether
// it was there. A leaf-list member entry takes only its own member, so the
// owner's other members survive.
func removeMetaChange(meta *config.MetaTree, schema *config.Schema, change config.PendingChange, parts []string) bool {
	if len(parts) == 0 {
		return false
	}
	leaf := parts[len(parts)-1]
	metaTarget := walkMetaReadOnly(meta, schema, parts[:len(parts)-1])
	if metaTarget == nil {
		return false
	}
	found := false
	var others []config.MetaEntry
	for _, entry := range metaTarget.GetAllEntries(leaf) {
		if entry.SessionKey() != change.SessionID {
			continue
		}
		if entry.Member == change.Member {
			found = true
			continue
		}
		others = append(others, entry)
	}
	if !found {
		return false
	}
	metaTarget.RemoveSessionEntry(leaf, change.SessionID)
	for _, entry := range others {
		metaTarget.SetEntry(leaf, entry)
	}
	return true
}

// The discard notice is one file per user, a log every session of that user
// reads: each line is "<stamp>\t<shown>\t<path>\t<forcer>", stamp and
// shown in Unix nanoseconds, shown 0 until a session first showed the line.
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
// other users discarded from this user's changes, and rebuilds this editor's
// working tree without the discarded values: PendingDiscardNotice, then
// AckDiscardNotice. An empty answer means there is no notice.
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
		return "a forced commit discarded some of your changes, and the notice could not be read: " + err.Error(), 0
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
