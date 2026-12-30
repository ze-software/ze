// Design: docs/architecture/config/change-file-structural-ops.md -- a commit asks before it publishes a colleague's pending entry.
// Related: editor_commit_stale.go -- askMissing finds the entry, and asks here.
// Related: editor_commit_questions.go -- the questions about colleagues that this joins.
// Related: editor_change_base.go -- sessionMakes, who made an entry.

package cli

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// askPending asks about entry, which was only a pending change of another session
// when this one set settings in it, and which is not committed. Without settings,
// only a creation that Ze recorded for this session is left there.
func (c *ownChanges) askPending(entry *missingEntry, settings []config.PendingChange) error {
	name := entry.present.String()
	sessions, touched, err := c.colleaguesWith(entry.committed)
	if err != nil {
		return err
	}
	var problem textbuf.Buffer
	if len(sessions) == 0 {
		if touched {
			// The entry can have been the session's own, and nothing tells any more.
			problem.Str("no pending change creates ").Str(name).Str(", and it is not in the configuration")
		} else {
			problem.Str(name).Str(" was another user's pending change when you typed, and it is not in the configuration")
		}
		question, err := c.settingsQuestion(ConflictStale, entry.present, settings, problem.String())
		if err != nil {
			return err
		}
		question.noticed = true
		c.asked.own = append(c.asked.own, question)
		return nil
	}

	users := make([]string, 0, len(sessions))
	for _, session := range sessions {
		users = append(users, sessionUser(session))
	}
	alone := "with your settings alone"
	if len(settings) == 0 {
		alone = "with no settings"
	}
	why := problem.Str(name).Str(" is a pending change of ").Str(c.editor.names(users)).
		Str(", and your commit would publish it ").Str(alone).Str(", before theirs").String()
	joined, err := c.joinMoves(entry, settings, sessions, why)
	if err != nil {
		return err
	}
	if joined {
		return nil
	}
	pairs, err := c.takeContested(entry, sessions)
	if err != nil {
		return err
	}
	problem.Str(why)
	contested := make([]config.PendingChange, 0, len(pairs))
	for i := range pairs {
		contested = append(contested, pairs[i].other)
		if pairs[i].mine.Kind == config.PendingChangeDelete {
			problem.Str(". You deleted ").Str(pairs[i].other.Path).Str(", which they set")
			continue
		}
		problem.Str(". You both set ").Str(pairs[i].other.Path).Str(", to different values")
	}
	question, err := c.settingsQuestion(ConflictLive, entry.present, slices.Concat(settings, contested), problem.String())
	if err != nil {
		return err
	}
	question.conflict.OtherUser, question.noticed = c.editor.names(users[:1]), true
	if len(contested) != 0 {
		var forced textbuf.Buffer
		mine := " with your settings only"
		if len(settings) == 0 {
			mine = " with no settings"
		}
		forced.Str("publishes ").Str(name).Str(mine).Str(" and discards theirs to ")
		for i := range contested {
			if i > 0 {
				forced.Str(", ")
			}
			forced.Str(contested[i].Path)
		}
		question.forced, question.dropped = forced.String(), "drops yours"
		switch len(settings) {
		case 0:
			// Its one listed change is theirs, and a discard of that path would leave
			// the creation.
			question.discard = name
			question.dropped, err = c.droppedWith(entry.present)
			if err != nil {
				return err
			}
		case 1:
			question.discard = discardPathOf(settings[0])
		}
	}
	c.asked.own = append(c.asked.own, question)
	return nil
}

// colleaguesWith answers the sessions whose pending changes make entry, and
// whether any other session sets something in it at all.
func (c *ownChanges) colleaguesWith(entry []string) (sessions []string, touched bool, err error) {
	var meets, makes bool
	for i := range c.asked.makers {
		maker := &c.asked.makers[i]
		// A file still holds what is pending for nobody, and others does not.
		meets, err = c.setsAround(maker.session, config.FormatEditPath(entry))
		if err != nil {
			return nil, false, err
		}
		if !meets {
			continue
		}
		touched = true
		makes, err = c.editor.sessionMakes(entry, c.view.committed, maker)
		if err != nil {
			return nil, false, err
		}
		if makes {
			sessions = append(sessions, maker.session)
		}
	}
	return sessions, touched, nil
}

// setsAround reports whether session has a pending change at, below or around
// entry that is no deletion.
func (c *ownChanges) setsAround(session, entry string) (bool, error) {
	for i := range c.asked.others {
		change := &c.asked.others[i]
		if change.SessionID != session {
			continue
		}
		if change.Kind == config.PendingChangeDelete {
			continue
		}
		for _, path := range change.ConflictPaths() {
			meets, err := pathOverlaps(c.editor.schema, entry, path)
			if err != nil {
				return false, err
			}
			if meets {
				return true, nil
			}
		}
	}
	return false, nil
}

// joinMoves adds problem to each question that is there already about a rename or a
// copy of entry between this session and one of sessions, and reports whether there
// was one. The entry is then asked about once, and what a forced commit takes from
// the colleague stays as that question says.
func (c *ownChanges) joinMoves(entry *missingEntry, settings []config.PendingChange, sessions []string, problem string) (bool, error) {
	joined := false
	for i := range c.asked.live {
		question := &c.asked.live[i]
		if question.met.kind != meetingMove {
			continue
		}
		if !slices.Contains(sessions, question.met.pairs[0].other.SessionID) {
			continue
		}
		meets, err := pathOverlaps(c.editor.schema, question.met.at, config.FormatEditPath(entry.committed))
		if err != nil {
			return false, err
		}
		if !meets {
			continue
		}
		joined, question.noticed = true, true
		if c.editor.publishesPart(c.view.committed, question.met) {
			continue // It says so already.
		}
		var whole textbuf.Buffer
		whole.Str(question.conflict.Problem).Str(". ").Str(problem)
		if question.met.yours {
			// It lists the changes of the colleague only.
			var changes textbuf.Buffer
			changes.Str(question.conflict.Changes).Str(c.list(settings, &whole))
			question.conflict.Changes = changes.String()
		}
		question.conflict.Problem = whole.String()
	}
	return joined, nil
}

// takeContested takes out each question about a setting in entry that this session
// and one of sessions changed differently, and answers the changes of both. A forced commit still drops them (commitQuestions.overlaps).
func (c *ownChanges) takeContested(entry *missingEntry, sessions []string) ([]liveOverlap, error) {
	var contested []liveOverlap
	kept := make([]liveQuestion, 0, len(c.asked.live))
	for i := range c.asked.live {
		met := c.asked.live[i].met
		inside := false
		if met.kind == meetingPlain && slices.Contains(sessions, met.pairs[0].other.SessionID) {
			path, err := config.ParseEditPath(met.pairs[0].mine.Path)
			if err != nil {
				return nil, fmt.Errorf("setting %s: %w", met.pairs[0].mine.Path, err)
			}
			inside, err = c.editor.addressCovers(entry.present, path)
			if err != nil {
				return nil, err
			}
		}
		if inside {
			contested = append(contested, met.pairs[0])
			continue
		}
		kept = append(kept, c.asked.live[i])
	}
	c.asked.live = kept
	return contested, nil
}
