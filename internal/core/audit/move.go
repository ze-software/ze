// Design: docs/architecture/core-design.md -- audit log persistence
// Related: store.go -- Open, which starts the move, and recordFile.persist
// Related: audit.go -- Log.Record, which continues a move that could not finish
// Related: refused.go -- the refused logins the entries join

package audit

import "slices"

// An older Ze kept refused logins in the file of changes. They move to their
// own file in two writes: first the file they join, then the file they leave.
// Both writes reach the disk before they return (recordFile.flush), so a crash
// at any point leaves each entry in one file or in both, and the next Open adds
// none it already holds (addMissing).
//
// A write that fails leaves the move unfinished and the log working. Until the
// first write lands, the file of changes keeps the entries (recordFile.unmoved),
// also when a new change rewrites it.

// moveEntry names the move in the WriteFailure of a write that Open made, which
// no record of a client or an operator caused.
var moveEntry = Entry{Surface: System, Action: ActionAuthFail}

// splitUnmoved takes the refused logins out of the entries read from the file of
// changes, and adds them to the refused logins held. Their usernames are bounded
// there as new ones are, while the file of changes keeps the text it had.
func (l *Log) splitUnmoved() {
	var changes, unmoved []Entry
	for i := range l.changes.entries {
		if l.changes.entries[i].Action == ActionAuthFail {
			unmoved = append(unmoved, l.changes.entries[i])
			continue
		}
		changes = append(changes, l.changes.entries[i])
	}
	if len(unmoved) == 0 {
		return
	}
	bounded := slices.Clone(unmoved)
	for i := range bounded {
		bounded[i].Actor = boundActor(bounded[i].Actor)
	}
	l.refused.file.addMissing(bounded)
	l.changes.entries = changes
	l.changes.unmoved = unmoved
	l.unmovedOnDisk = len(unmoved)
	l.refused.file.flush = true
}

// releaseUnmoved lets the file of changes give up the refused logins it keeps,
// once the last write of their own file landed, and reports whether it did. The
// caller MUST write the file of changes next, then call endMove.
func (l *Log) releaseUnmoved() bool {
	if len(l.changes.unmoved) == 0 {
		return false
	}
	if l.refused.file.failure.Failures > 0 {
		return false
	}
	l.changes.unmoved = nil
	return true
}

// endMove ends the move once the file of changes was written without the
// refused logins. It MUST be called after releaseUnmoved and the write that
// follows it, and changes nothing when no move is owed.
func (l *Log) endMove() {
	if len(l.changes.unmoved) > 0 {
		return
	}
	if l.changes.failure.Failures > 0 {
		return
	}
	l.unmovedOnDisk = 0
	l.refused.file.flush = false
}

// addMissing adds the moved entries this file does not hold yet, in time order.
// Entries are counted, not set: two equal records of the old file stay two.
func (f *recordFile) addMissing(moved []Entry) {
	held := make(map[Entry]int, len(f.entries))
	for i := range f.entries {
		held[f.entries[i]]++
	}
	for i := range moved {
		if held[moved[i]] > 0 {
			held[moved[i]]--
			continue
		}
		f.entries = append(f.entries, moved[i])
	}
	slices.SortStableFunc(f.entries, func(a, b Entry) int { return a.Timestamp.Compare(b.Timestamp) })
}
