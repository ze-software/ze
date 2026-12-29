// Design: docs/architecture/config/change-file-structural-ops.md -- a discard that takes a colleague's change asks first
// Related: editor_commit.go -- DiscardPending, which asks before it writes
// Related: editor_take_out.go -- takes the changes out, and writeDiscard
// Related: editor_overridden.go -- takes a confirmed loss from its owner
// Related: contract/discard.go -- the request and the question

package cli

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// discardRun is one discard between the reading of its files and its writes.
type discardRun struct {
	request contract.DiscardRequest
	// session is the one whose changes go. It is not always the one that acts.
	session string
	// saved are the saved operations of every session, before the discard took any.
	saved []config.StructuralOp
	// typed are those of session that were not saved, before the discard.
	typed []config.StructuralOp
}

// discardName is an entry that a rename or a copy made.
type discardName struct {
	path    string
	address config.EditPath
}

// discardLoss is what one account loses with the entries that go.
type discardLoss struct {
	user, file    string
	filed, held   []fileChange // From the change file, and from the draft.
	unread        error        // Why the change file cannot be read, or nil.
	mine, another bool         // A change is of the acting session, or of another one.
}

// changes answers each change once.
func (l *discardLoss) changes() []fileChange {
	return slices.Concat(l.filed, missingChanges(l.held, l.filed))
}

// newDiscardRun notes what session has before the discard. The caller MUST call
// it before it takes anything out of files.
func newDiscardRun(request contract.DiscardRequest, files *resumeFiles, session string) discardRun {
	files.saved.record.FollowOwners(files.ops)
	return discardRun{
		request: request, session: session,
		saved: slices.Clone(files.saved.record.Held),
		typed: files.saved.record.NewOperations(session, files.ops),
	}
}

// discardView is the operations before and after a discard, as some of the
// accounts see them. Saved ones keep the order of the draft, in which a deletion
// after a copy leaves the copy.
type discardView struct {
	before, after []config.StructuralOp
}

// views answers what the account of the session sees, and what every other
// account sees: only the first one sees what was not saved.
func (r *discardRun) views(files *resumeFiles) (own, others discardView) {
	others = discardView{before: r.saved, after: files.saved.record.Held}
	own = discardView{
		before: slices.Concat(r.saved, r.typed),
		after:  slices.Concat(others.after, files.saved.record.NewOperations(r.session, files.ops)),
	}
	return own, others
}

// goneNames is the lost names, for the account whose session goes and for every
// other account.
type goneNames struct {
	own, others []discardName
	// typed is, by account, the names that renames and copies which it did not
	// save made of a lost entry. Only the logins of that account see them.
	typed map[string][]discardName
}

func (g goneNames) of(user, session string) []discardName {
	if user == sessionUser(session) {
		return addNames(g.own, g.typed[user])
	}
	return addNames(g.others, g.typed[user])
}

// askDiscard says what other sessions lose with the entries that run takes away.
// files is what the discard left, in memory. A loss that the request does not
// confirm is a *contract.DiscardQuestion. The lines of a confirmed one go to
// writeDiscard. It writes nothing. The caller MUST hold guard.
//
// A failure to read, other than a file that does not parse, refuses a confirmed
// discard too: a store that does not answer is no answer to the question.
func (e *Editor) askDiscard(guard storage.WriteGuard, files *resumeFiles, run discardRun) ([]config.OverriddenChange, error) {
	own, others := run.views(files)
	var lost goneNames
	var err error
	if lost.others, err = e.lostNames(guard, files, run.session, others); err != nil {
		return nil, fmt.Errorf("discard: %w", err)
	}
	if lost.own, err = e.lostNames(guard, files, run.session, own); err != nil {
		return nil, fmt.Errorf("discard: %w", err)
	}
	// Another login of the account can work at a name as it was saved, too.
	lost.own = addNames(lost.own, lost.others)
	if len(lost.own) == 0 {
		return nil, nil
	}
	lost, losses, err := e.discardLosses(guard, files, run.session, lost)
	if err != nil {
		return nil, fmt.Errorf("discard: %w", err)
	}
	if len(losses) == 0 {
		return nil, nil
	}
	for i := range losses {
		for _, change := range losses[i].changes() {
			// The daemon can still publish it, so its owner would be told a lie.
			if files.saved.stateOf(change.owner()) == noteRunning {
				return nil, refuseWhileCommitRuns(change.owner())
			}
		}
	}
	if !run.request.Force {
		return nil, e.discardQuestion(run, lost, losses)
	}
	e.discardAudit = e.takenAudit(losses)
	return e.discardLines(losses)
}

// takenAudit says for the audit log whose changes a confirmed discard takes, and
// lists them masked. It names every account, the one that acts included, because
// a row is read by somebody else.
func (e *Editor) takenAudit(losses []discardLoss) string {
	var detail textbuf.Buffer
	for i := range losses {
		if detail.Len() != 0 {
			detail.Byte('\n')
		}
		if changes := losses[i].changes(); len(changes) != 0 {
			detail.Str("also discarded, of ").Str(losses[i].user).Str(":\n").Str(e.listLosses(changes))
			if losses[i].unread != nil {
				detail.Byte('\n')
			}
		}
		if losses[i].unread != nil {
			detail.Str(losses[i].file).Str(" could not be read, so what ").Str(losses[i].user).
				Str(" had there is not listed")
		}
	}
	return detail.String()
}

// listLosses writes each of changes once, masked, one on a line.
func (e *Editor) listLosses(changes []fileChange) string {
	pending := eachChangeOnce(e.pendingOf(changes))
	config.SortPendingChanges(pending)
	return strings.TrimSuffix(e.listChanges(pending), "\n")
}

// changesOfSession answers what session has pending in files, saved or not.
func (e *Editor) changesOfSession(files *resumeFiles, session string) []fileChange {
	user := sessionUser(session)
	filed := e.changesOf(files.tree, files.meta, files.ops, user)
	held := e.changesOf(files.saved.tree, files.saved.meta, files.saved.record.Held, user)
	return slices.DeleteFunc(slices.Concat(filed, missingChanges(held, filed)), func(change fileChange) bool {
		return change.owner() != session
	})
}

// sessionAudit is the detail of the audit row of `discard session`. dropped lists
// what the session lost. It is empty when a commit had already applied it all.
func sessionAudit(session, dropped string) string {
	var detail textbuf.Buffer
	if dropped == "" {
		return detail.Str("discarded session ").Str(session).Str(", which had no change left to drop").String()
	}
	return detail.Str("discarded the pending changes of session ").Str(session).Str(":\n").Str(dropped).String()
}

// WithDiscardAudit answers the detail of the audit row of a discard: own, which
// the session that acts dropped, and then taken, the answer of TakeDiscardAudit.
func WithDiscardAudit(own, taken string) string {
	if own == "" {
		return taken
	}
	if taken == "" {
		return own
	}
	var detail textbuf.Buffer
	return detail.Str(strings.TrimSuffix(own, "\n")).Byte('\n').Str(taken).String()
}

// lostNames answers the names that the discard takes away in view.
func (e *Editor) lostNames(guard storage.WriteGuard, files *resumeFiles, session string, view discardView) ([]discardName, error) {
	names, err := e.namesGone(session, view)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, nil // Only a rename or a copy makes an entry that others work in.
	}
	committed, err := e.committedAsIs(guard)
	if err != nil {
		return nil, err
	}
	return e.entriesLost(committed, files, session, view, names)
}

// addNames answers names with those of more that it lacks.
func addNames(names, more []discardName) []discardName {
	all := slices.Clone(names)
	for _, name := range more {
		if !slices.ContainsFunc(all, func(there discardName) bool { return there.path == name.path }) {
			all = append(all, name)
		}
	}
	return all
}

// namesGone answers the names that the renames and copies of session which went
// had made: where each one put its entry, and where that entry was at the end.
func (e *Editor) namesGone(session string, view discardView) ([]discardName, error) {
	before := filterStructuralOps(view.before, session)
	left := map[changeKey]int{}
	after := filterStructuralOps(view.after, session)
	for i := range after {
		left[e.operationKey(&after[i])]++
	}
	var names []discardName
	add := func(path string) error {
		address, err := config.ResolveEditPath(e.schema, path)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(names, func(name discardName) bool { return name.path == path }) {
			names = append(names, discardName{path: path, address: address})
		}
		return nil
	}
	for i := range before {
		key := e.operationKey(&before[i])
		if left[key] != 0 {
			left[key]--
			continue
		}
		if !movesEntry(before[i]) {
			continue
		}
		if before[i].OldKey == before[i].NewKey {
			continue // It made no name.
		}
		if err := add(before[i].DestinationPath(e.schema)); err != nil {
			return nil, err
		}
		name, stands, err := e.takeAlong(before, i, make([]bool, len(before)))
		if err != nil {
			return nil, err
		}
		if !stands {
			continue
		}
		if err := add(name); err != nil {
			return nil, err
		}
	}
	return names, nil
}

// entriesLost answers which of names the draft has with the operations before the
// discard, and does not have with those after it. What anybody set, made or
// removed at one of the names does not count, because a setting makes its entry
// again. Settings elsewhere stay: one of them can hold the entry that a copy
// reads.
func (e *Editor) entriesLost(committed *config.Tree, files *resumeFiles, session string, view discardView, names []discardName) ([]discardName, error) {
	saved := files.saved.clone()
	addresses := make([]config.EditPath, len(names))
	for i := range names {
		addresses[i] = names[i].address
	}
	for _, holder := range saved.meta.AllSessions() {
		entries := saved.meta.SessionEntries(e.schema, holder)
		for i := range entries {
			under, err := e.underAny(entries[i].Path, addresses)
			if err != nil {
				return nil, err
			}
			if under {
				e.dropSetting(saved.meta, &entries[i])
			}
		}
	}
	content := func(ops []config.StructuralOp) (*config.Tree, error) {
		draft := saved.clone()
		draft.record.Held = slices.DeleteFunc(slices.Clone(ops), func(op config.StructuralOp) bool {
			if op.SessionKey() == session {
				return false
			}
			return e.actsAtAny(&op, addresses)
		})
		return e.rebuildDraft(draftRebuild{committed: committed, saved: draft, session: session, unfinished: true})
	}
	with, err := content(view.before)
	if err != nil {
		return nil, err
	}
	without, err := content(view.after)
	if err != nil {
		return nil, err
	}
	var lost []discardName
	for _, name := range names {
		tokens, err := config.ParseEditPath(name.path)
		if err != nil {
			return nil, err
		}
		if walkPath(with, e.schema, tokens) == nil {
			continue
		}
		if walkPath(without, e.schema, tokens) == nil {
			lost = append(lost, name)
		}
	}
	return outermost(lost), nil
}

// actsAtAny reports whether op says by itself that an entry at one of addresses is
// there or not: it removes or moves one at, above or below it, or it makes an
// entry below it, which makes that one too. A creation at the address itself is an
// entry of its own session, which stays.
func (e *Editor) actsAtAny(op *config.StructuralOp, addresses []config.EditPath) bool {
	creates := op.Type == config.StructuralOpCreateEntry
	if !creates && !deletesNode(*op) && !movesEntry(*op) {
		return false
	}
	source, err := config.ResolveEditPath(e.schema, op.SourcePath(e.schema))
	// refuse-by-default: guards entriesLost -- the operation names no node, so it does nothing at a name, and the rebuild leaves it out too
	if err != nil {
		return false
	}
	return slices.ContainsFunc(addresses, func(address config.EditPath) bool {
		if creates {
			return source.HasPrefix(address) && !address.HasPrefix(source)
		}
		return source.HasPrefix(address) || address.HasPrefix(source)
	})
}

// outermost drops each name that lies below another one.
func outermost(names []discardName) []discardName {
	return slices.DeleteFunc(slices.Clone(names), func(name discardName) bool {
		return slices.ContainsFunc(names, func(above discardName) bool {
			return name.path != above.path && name.address.HasPrefix(above.address)
		})
	})
}

// discardLosses answers what each account has pending at the lost names. A
// colleague can have renamed or copied a lost entry. Their name goes with it: a
// saved one for everybody, so also what a third one set there, and one that is
// only in their change file for the logins of their account. all is the names with
// those added.
func (e *Editor) discardLosses(guard storage.WriteGuard, files *resumeFiles, session string, lost goneNames) (all goneNames, losses []discardLoss, err error) {
	committed, err := e.committedAsIs(guard)
	if err != nil {
		return lost, nil, err
	}
	all = goneNames{own: lost.own, others: lost.others, typed: map[string][]discardName{}}
	for {
		losses, err = e.lossesAt(guard, files, session, all)
		if err != nil {
			return all, nil, err
		}
		var held []fileChange
		for i := range losses {
			held = append(held, losses[i].held...)
		}
		saved, err := e.namesBeyond(committed, held, all.own)
		if err != nil {
			return all, nil, err
		}
		all.own, all.others = addNames(all.own, saved), addNames(all.others, saved)
		found := len(saved) != 0
		for i := range losses {
			user := losses[i].user
			typed, err := e.namesBeyond(committed, losses[i].filed, all.of(user, session))
			if err != nil {
				return all, nil, err
			}
			if len(typed) != 0 {
				all.typed[user], found = addNames(all.typed[user], typed), true
			}
		}
		if !found {
			return all, losses, nil
		}
	}
}

// namesBeyond answers the names that the renames and copies in changes made and
// that known does not cover.
func (e *Editor) namesBeyond(committed *config.Tree, changes []fileChange, known []discardName) ([]discardName, error) {
	var more []discardName
	for _, change := range changes {
		if change.op == nil {
			continue
		}
		if !movesEntry(*change.op) {
			continue
		}
		name := discardName{path: change.op.DestinationPath(e.schema)}
		tokens, err := config.ParseEditPath(name.path)
		if err != nil {
			return nil, err
		}
		if walkPath(committed, e.schema, tokens) != nil {
			continue
		}
		if name.address, err = config.ResolveEditPath(e.schema, name.path); err != nil {
			return nil, err
		}
		covers := func(there discardName) bool { return name.address.HasPrefix(there.address) }
		if !slices.ContainsFunc(slices.Concat(known, more), covers) {
			more = append(more, name)
		}
	}
	return more, nil
}

func (e *Editor) lossesAt(guard storage.WriteGuard, files *resumeFiles, session string, lost goneNames) ([]discardLoss, error) {
	users := map[string]string{} // By change file.
	for _, holder := range files.saved.sessions() {
		user := sessionUser(holder)
		users[ChangePath(e.originalPath, user)] = user
	}
	listed, err := guard.List(filepath.Dir(e.originalPath))
	if err != nil {
		return nil, fmt.Errorf("list the changes of other users before a renamed or copied entry is discarded: %w", err)
	}
	for _, path := range e.selectChangeFiles(listed) {
		user := changeUser(e.originalPath, path)
		file := ChangePath(e.originalPath, user)
		if _, known := users[file]; !known {
			users[file] = user
		}
	}
	hidden := e.takenBy(guard, files.saved)
	var losses []discardLoss
	for _, file := range slices.Sorted(maps.Keys(users)) {
		names := lost.of(users[file], session)
		if len(names) == 0 {
			continue
		}
		loss, err := e.lossOf(guard, files, session, discardLoss{user: users[file], file: file}, e.takeOutBelow(names), hidden)
		if err != nil {
			return nil, err
		}
		if loss.unread != nil || len(loss.filed)+len(loss.held) != 0 {
			losses = append(losses, loss)
		}
	}
	return losses, nil
}

// lossOf fills loss, which names the account. The session that discards is no
// loser, and neither is what hidden holds, which is pending for nobody.
func (e *Editor) lossOf(guard storage.WriteGuard, files *resumeFiles, session string, loss discardLoss, rule takeOutRule, hidden takenChanges) (discardLoss, error) {
	theirs := resumeFiles{saved: files.saved.clone(), path: loss.file}
	if loss.file == files.path {
		theirs.tree, theirs.meta, theirs.ops = files.tree.Clone(), files.meta.Clone(), slices.Clone(files.ops)
	} else {
		var err error
		theirs.tree, theirs.meta, theirs.ops, err = e.readChangeFile(guard, loss.file)
		if errors.Is(err, errChangeFileUnparsable) {
			loss.unread = err
			theirs.tree, theirs.meta, theirs.ops, err = config.NewTree(), config.NewMetaTree(), nil, nil
		}
		if err != nil {
			return loss, err
		}
	}
	sessions := slices.DeleteFunc(theirs.sessions(), func(there string) bool {
		if sessionUser(there) != loss.user {
			return true
		}
		return there == session || slices.Contains(hidden.sessions, there)
	})
	filed, held, err := e.dryTakeOut(guard, &theirs, loss.user, sessions, rule)
	if err != nil {
		return loss, fmt.Errorf("list what %s would lose: %w", loss.user, err)
	}
	isHidden := func(change fileChange) bool { return slices.Contains(hidden.keys, change.key) }
	loss.filed = slices.DeleteFunc(filed, isHidden)
	loss.held = slices.DeleteFunc(held, isHidden)
	for _, change := range loss.changes() {
		if change.owner() == e.session.ID {
			loss.mine = true
		} else {
			loss.another = true
		}
	}
	return loss, nil
}

// takeOutBelow takes what lies at or under one of names.
func (e *Editor) takeOutBelow(names []discardName) takeOutRule {
	rules := make([]takeOutRule, len(names))
	for i := range names {
		rules[i] = e.takeOutPath(names[i].path)
	}
	return takeOutRule{
		operation: func(op *config.StructuralOp) (bool, error) {
			for i := range rules {
				take, err := rules[i].operation(op)
				if err != nil {
					return false, err
				}
				if take {
					return true, nil
				}
			}
			return false, nil
		},
		setting: func(entry *config.SessionEntry) (bool, error) {
			for i := range rules {
				take, err := rules[i].setting(entry)
				if err != nil {
					return false, err
				}
				if take {
					return true, nil
				}
			}
			return false, nil
		},
	}
}

// discardLines answers a line for each change in losses. No commit has to
// happen first, so each counts at once.
func (e *Editor) discardLines(losses []discardLoss) ([]config.OverriddenChange, error) {
	var lines []config.OverriddenChange
	for i := range losses {
		changes := losses[i].changes()
		for j := range changes {
			text, err := e.changeLine(&changes[j])
			if err != nil {
				return nil, fmt.Errorf("discard: %w", err)
			}
			line, err := config.NewSettledOverriddenChange(text)
			if err != nil {
				return nil, fmt.Errorf("discard: %w", err)
			}
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// takeDiscarded takes what lines hold from its owners, after the draft that
// holds the lines was written. What fails is a warning, because the discard
// happened: the next command of that owner finishes it (finishOverridden). An
// empty answer means that nothing failed. The caller MUST hold guard.
func (e *Editor) takeDiscarded(guard storage.WriteGuard, files *resumeFiles, lines []config.OverriddenChange) (warning string) {
	var forcer textbuf.Buffer
	forcer.Str(discardForcerPrefix).Str(e.session.User)
	owners := lineOwners(lines)
	failed, failures := e.takeFromOwners(guard, &files.saved, lines, forcer.String())
	if len(failed) != len(owners) {
		if err := e.settleDraft(guard, files.saved); err != nil {
			failed, failures = owners, append(failures, err)
		}
	}
	if len(failures) == 0 {
		return ""
	}
	refusal := e.discardNotFinished(failed, errors.Join(failures...))
	draftLogger.Warn("a confirmed discard could not finish; the next command of the owner does",
		"code", diagnostic.CodeDoctorStoreIntegrity, "path", e.originalPath, "error", refusal)
	return refusal.Error()
}

// showAfterDiscard shows what is pending now, after a discard was written, and
// answers warning with what the user still has to do. The discard cannot fail any
// more, so a screen that cannot be computed is a warning: as an error it would
// deny the discard, and its audit row would be lost. The caller MUST hold guard.
func (e *Editor) showAfterDiscard(guard storage.WriteGuard, warning string) string {
	return e.warnUnshown(e.reloadSessionView(guard), warning)
}

// warnUnshown adds to warning that the screen could not be computed after a
// discard that was written, because of err. A nil err adds nothing.
func (e *Editor) warnUnshown(err error, warning string) string {
	if err == nil {
		return warning
	}
	why, fix := "it can still show what was discarded, and nothing else was dropped", e.sessionCommands().Check
	if errors.Is(err, errChangeFileUnparsable) {
		why, fix = "your own pending changes cannot be read, so nothing can be edited, saved or committed until they are dropped",
			e.sessionCommands().DiscardAll
	}
	refusal := opererr.Wrap(err, "the changes were discarded, but the screen could not be computed again", why, fix)
	draftLogger.Warn("the view could not be rebuilt after a discard",
		"code", diagnostic.CodeDoctorStoreIntegrity, "path", e.originalPath, "error", refusal)
	if warning == "" {
		return refusal.Error()
	}
	var both textbuf.Buffer
	return both.Str(warning).Byte('\n').Str(refusal.Error()).String()
}

// releaseDiscard releases the lock of a discard that answers warning and err. A
// store in one file writes when the lock goes, so a failure there takes back an
// answer that says the changes are gone, and the audit row with it.
func (e *Editor) releaseDiscard(guard storage.WriteGuard, warning string, err error) (string, error) {
	released := guard.Release()
	if released == nil {
		return warning, err
	}
	if err != nil {
		return warning, err // The refusal is the answer.
	}
	return "", opererr.Wrap(released, "the discard could not be stored",
		"the store did not take it, so the changes can still be pending", e.sessionCommands().Check)
}

// discardNotFinished is what a confirmed discard reports when a change it took
// is still with one of owners.
func (e *Editor) discardNotFinished(owners []string, err error) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("discarded, but a change it took was not discarded yet, of ").Str(e.names(owners))
	return opererr.Wrap(err, problem.String(), ownerFinishes, e.sessionCommands().Check)
}

// discardQuestion says what the discard would take from others, and how to
// confirm it.
func (e *Editor) discardQuestion(run discardRun, lost goneNames, losses []discardLoss) *contract.DiscardQuestion {
	request := run.request
	question := &contract.DiscardQuestion{
		Request: request,
		Command: FrameFix(FixCommand{Verb: cmdDiscard, Args: request.Forced().Words()}, nil),
	}
	var names []discardName
	for i := range losses {
		names = addNames(names, lost.of(losses[i].user, run.session))
	}
	for _, name := range names {
		question.Entries = append(question.Entries, name.path)
	}
	var known, unread []discardLoss
	var causes []error
	for i := range losses {
		answer := contract.DiscardLoss{
			User: losses[i].user, InChangeFile: len(losses[i].filed) != 0, InDraft: len(losses[i].held) != 0,
		}
		if changes := losses[i].changes(); len(changes) != 0 {
			answer.Changes = e.listLosses(changes) + "\n"
			known = append(known, losses[i])
		}
		if losses[i].unread != nil {
			answer.Unreadable = true
			unread, causes = append(unread, losses[i]), append(causes, losses[i].unread)
		}
		question.Lost = append(question.Lost, answer)
	}
	question.Cause = errors.Join(causes...)

	var problem textbuf.Buffer
	problem.Str("discarding ").Str(discardedText(request)).Str(" takes away the ")
	if len(names) == 1 {
		problem.Str("entry ")
	} else {
		problem.Str("entries ")
	}
	problem.Join(question.Entries, " and ").Str(", ")
	if len(known) == 0 {
		problem.Str("and the pending changes of ").Str(e.loserNames(unread)).
			Str(" cannot be read, so nobody can tell whether they are in it. Nothing was discarded")
	} else {
		problem.Str("in which ").Str(e.loserNames(known)).Str(" changed settings, so nothing was discarded")
	}
	question.Problem = problem.String()
	question.Why = e.discardWhy(question.Lost, known, unread)
	return question
}

func (e *Editor) discardWhy(lost []contract.DiscardLoss, known, unread []discardLoss) string {
	var why textbuf.Buffer
	if len(known) != 0 {
		why.Str("these changes would be lost with it:\n")
		at := 0
		for i := range lost {
			if lost[i].Changes == "" {
				continue
			}
			if len(known) > 1 {
				why.Str("  of ").Str(e.loserNames(known[at : at+1])).Str(":\n")
			}
			at++
			for line := range strings.Lines(lost[i].Changes) {
				why.Str("    ").Str(strings.TrimSuffix(line, "\n")).Byte('\n')
			}
		}
		why.Str("They are told when you confirm")
	}
	for i := range unread {
		if why.Len() != 0 {
			why.Str(". ")
		}
		why.Str(unread[i].file)
		if text, found := errors.AsType[*unreadText](unread[i].unread); found && text.line != 0 {
			why.Str(", line ").Int(int64(text.line)).Byte(',')
		}
		why.Str(" cannot be read, so its changes cannot be listed. The file stays as it is")
	}
	return why.String()
}

// discardedText says what request discards, in a sentence.
func discardedText(request contract.DiscardRequest) string {
	var text textbuf.Buffer
	if request.Session != "" {
		return text.Str("session ").Str(request.Session).String()
	}
	if len(request.Path) == 0 {
		return "all your changes"
	}
	return config.EditTokens(request.Path).String()
}

// loserNames names the accounts of losses. The operator is "you" where the
// change is of the session that asks, which `discard session` can be about.
func (e *Editor) loserNames(losses []discardLoss) string {
	you := false
	var users []string
	for i := range losses {
		if losses[i].mine {
			you = true
			if !losses[i].another {
				continue
			}
		}
		users = append(users, losses[i].user)
	}
	others := e.names(users)
	if !you {
		return others
	}
	if others == "" {
		return "you"
	}
	var both textbuf.Buffer
	return both.Str("you and ").Str(others).String()
}
