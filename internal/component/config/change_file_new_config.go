// Design: docs/architecture/config/change-file-structural-ops.md -- the new-config and mixed-config lines of a change file
// Overview: change_file.go -- parses and writes the lines with the rest of the file
// Related: meta.go -- the metadata tree that carries the lines
// Related: draft_record.go -- the draft's copy of the lines

package config

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The two change-file lines that say what the pending changes of their session
// were made over, when that is not an existing configuration:
//
//	#user @source %time new-config
//	#user @source %time mixed-config
//
// Neither is a change of its own. The lines are kept beside the metadata
// entries, never among them, so no reader of entries, sessions or structural
// ops counts one, and every reader that writes the file back keeps it.
const (
	ChangeFileNewConfigToken   = "new-config"
	ChangeFileMixedConfigToken = "mixed-config" //nolint:gosec // G101 false positive: a word of the change file, not a credential
)

// ChangeBaseline says what the pending changes of a session were made over.
type ChangeBaseline uint8

const (
	// ChangeBaselineExisting: an existing configuration. It is the zero value
	// because it is what a change file with no line for the session says.
	ChangeBaselineExisting ChangeBaseline = iota
	// ChangeBaselineNew: no configuration, the new-config line.
	ChangeBaselineNew
	// ChangeBaselineMixed: some over no configuration and some over an
	// existing one, the mixed-config line.
	ChangeBaselineMixed
)

// sessionBaseline is one new-config or mixed-config line: who it speaks for
// and what it says. baseline is never ChangeBaselineExisting.
type sessionBaseline struct {
	owner    MetaEntry
	baseline ChangeBaseline
}

// SetBaseline records what the pending changes of owner's session were made
// over. A session has one record: a second call replaces the first, and
// ChangeBaselineExisting removes it.
func (mt *MetaTree) SetBaseline(owner MetaEntry, baseline ChangeBaseline) {
	mt.mu.Lock()
	defer mt.mu.Unlock()
	mt.baselines.set(owner, baseline)
}

// DropBaseline removes the record of sessionID, if it has one.
func (mt *MetaTree) DropBaseline(sessionID string) {
	mt.mu.Lock()
	defer mt.mu.Unlock()
	mt.baselines.drop(sessionID)
}

// Baseline answers what the pending changes of sessionID were made over. The
// answer says nothing about a session with no pending changes.
func (mt *MetaTree) Baseline(sessionID string) ChangeBaseline {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.baselines.get(sessionID)
}

// BaselineSessions answers the sessions that have a new-config or mixed-config
// line, in the order of the file.
func (mt *MetaTree) BaselineSessions() []string {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.baselines.sessions()
}

// baselineList holds the new-config and mixed-config lines of one file, at most
// one for each session, in the order of the file.
type baselineList []sessionBaseline

func (l *baselineList) index(sessionID string) int {
	return slices.IndexFunc(*l, func(b sessionBaseline) bool { return b.owner.SessionKey() == sessionID })
}

func (l *baselineList) set(owner MetaEntry, baseline ChangeBaseline) {
	if baseline == ChangeBaselineExisting {
		l.drop(owner.SessionKey())
		return
	}
	line := sessionBaseline{
		owner:    MetaEntry{User: owner.User, Source: owner.Source, Time: owner.Time},
		baseline: baseline,
	}
	at := l.index(owner.SessionKey())
	if at < 0 {
		*l = append(*l, line)
		return
	}
	(*l)[at] = line
}

func (l *baselineList) drop(sessionID string) {
	*l = slices.DeleteFunc(*l, func(b sessionBaseline) bool { return b.owner.SessionKey() == sessionID })
}

func (l *baselineList) get(sessionID string) ChangeBaseline {
	at := l.index(sessionID)
	if at < 0 {
		return ChangeBaselineExisting
	}
	return (*l)[at].baseline
}

func (l *baselineList) sessions() []string {
	sessions := make([]string, 0, len(*l))
	for i := range *l {
		sessions = append(sessions, (*l)[i].owner.SessionKey())
	}
	return sessions
}

// text answers the line, without its end.
func (b sessionBaseline) text() string {
	var out textbuf.Buffer
	writeMetaPrefix(&out, b.owner)
	if b.baseline == ChangeBaselineMixed {
		return out.Str(ChangeFileMixedConfigToken).String()
	}
	return out.Str(ChangeFileNewConfigToken).String()
}

// parseBaselineLine reads a new-config or mixed-config line. matched is false
// for every other line. A line with no owner is refused, because no session
// could answer for it or remove it.
func parseBaselineLine(lineNum int, owner MetaEntry, cmdLine string) (line sessionBaseline, matched bool, err error) {
	baseline := ChangeBaselineExisting
	if cmdLine == ChangeFileNewConfigToken {
		baseline = ChangeBaselineNew
	}
	if cmdLine == ChangeFileMixedConfigToken {
		baseline = ChangeBaselineMixed
	}
	if baseline == ChangeBaselineExisting {
		return sessionBaseline{}, false, nil // Any other line of the file.
	}
	if owner.User == "" {
		return sessionBaseline{}, true, fmt.Errorf("line %d: %s requires #user metadata", lineNum, cmdLine)
	}
	if !owner.Base.IsZero() {
		return sessionBaseline{}, true, newLineError(lineNum, errBasePlace)
	}
	return sessionBaseline{owner: owner, baseline: baseline}, true, nil
}

// writeBaselineLines writes the new-config and mixed-config lines of meta.
func writeBaselineLines(b *textbuf.Buffer, meta *MetaTree) {
	if meta == nil {
		return
	}
	meta.mu.RLock()
	defer meta.mu.RUnlock()
	for i := range meta.baselines {
		b.Str(meta.baselines[i].text()).Byte('\n')
	}
}
