// Design: docs/architecture/core-design.md -- a derived artifact declares its inputs and its rebuild
// Related: lock.go -- Artifact.Remove, the locked removal each pass asks
// Related: ../hookruntime/postwrite.go -- invalidateFed, the post-write hook's caller
// Related: ../spec/move/move.go -- write, the spec move's caller

package derived

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// trackedTimeout bounds the one git query Tracked asks.
const trackedTimeout = 30 * time.Second

// Invalidation is what one Invalidate pass did: each artifact it removed, and
// one message for each artifact a written file feeds that it left in place,
// the fix on the message's last line.
type Invalidation struct {
	Removed []string
	Refused []string
}

// Invalidate removes every artifact of artifacts that one of written feeds,
// each under the checkout's lock with wait as the bound on taking it. written
// holds paths relative to root, in slash form. again answers, for an artifact
// left in place, the step that removes it once its cause is gone, in lower
// case ("save docs/x.md again"), so each caller names the step its own writer
// can take.
//
// Every artifact is judged, and a refusal over one never ends the pass: the
// artifacts are independent, so one left in place says nothing about the ones
// behind it.
func Invalidate(root string, written []string, artifacts []Artifact, wait time.Duration, again func(artifact string) string) Invalidation {
	var outcome Invalidation
	for _, artifact := range artifacts {
		if !slices.ContainsFunc(written, func(path string) bool { return artifact.Feeds(root, path) }) {
			continue
		}
		// A TRACKED path is never removed here, whatever the registry says. Git
		// reads the removal as a deletion to stage, so another session's commit
		// script would carry it, and this checkout is shared. A registration
		// whose artifact is still tracked is a migration half done rather than a
		// license to delete somebody's file (ai/rules/never-destroy-work.md).
		if Tracked(root, artifact.Path) {
			outcome.Refused = append(outcome.Refused, artifact.Path+
				" is registered as derived and still TRACKED: untrack it, or drop its derived.Register call")
			continue
		}
		err := artifact.Remove(root, time.Now().Add(wait))
		// Checked before the absence below: a lock path that does not exist
		// unwraps to ErrNotExist too, and it says nothing about the artifact,
		// which may still be there and stale. The fix is never to remove the
		// artifact by hand while the lock is held, which would cut through a
		// rebuild: the step again names runs once the cause is gone.
		if lockErr, ok := errors.AsType[*LockError](err); ok {
			if lockErr.Cause == LockCauseBusy {
				outcome.Refused = append(outcome.Refused, artifact.Path+" is stale and was not removed: another session"+
					" is rebuilding or removing a derived artifact and still held the lock after "+wait.String()+"."+
					"\n  A grep of it reads the tree from before this edit. "+capitalized(again(artifact.Path))+
					" once that session is done, which removes it.")
				continue
			}
			// lockErr.Error() carries the fix on its last line, so it comes
			// last and nothing is printed after it.
			outcome.Refused = append(outcome.Refused, artifact.Path+" is stale and was not removed."+
				"\n  Without the lock the removal could cut through another session's rebuild."+
				"\n  After the fix below, "+again(artifact.Path)+", which removes it."+
				"\n  Cause: "+strings.ReplaceAll(lockErr.Error(), "\n", "\n  "))
			continue
		}
		// An artifact nobody has built yet is already what the removal makes it.
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			// A removal that failed leaves a file describing the tree from
			// before this write, which a later grep reads as current. The
			// author is told here rather than by the wrong answer later.
			outcome.Refused = append(outcome.Refused, artifact.Path+" is stale and could not be removed: "+err.Error())
			continue
		}
		outcome.Removed = append(outcome.Removed, artifact.Path)
	}
	return outcome
}

// capitalized answers step with its first letter in upper case, to open a
// sentence. Every step is ASCII prose.
func capitalized(step string) string {
	if step == "" {
		return step
	}
	return strings.ToUpper(step[:1]) + step[1:]
}

// Tracked answers whether git holds path in its index, relative to root.
//
// The false arm AUTHORIZES A DELETION, so the two ways of not knowing are told
// apart rather than lumped together. A tree with no `.git` has no index, so
// nothing in it is tracked and the honest answer is FALSE: that is the ordinary
// case for a throwaway checkout, and answering true there would stop the
// invalidation working at all. Any OTHER failure means this process could not
// look, and a question it cannot answer must not read as permission to delete,
// so it answers TRUE and the caller removes nothing.
func Tracked(root, path string) bool {
	// A tree that is not a git checkout holds no index, so nothing in it is
	// tracked and the question is answered without forking git. A worktree
	// carries .git as a FILE rather than a directory, so this stats both.
	//
	// ABSENT is the only error that means "no index". Any other one means this
	// process could not look, and the false arm of this function AUTHORIZES A
	// DELETION, so an unreadable checkout reads as tracked.
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	timeout, cancel := context.WithTimeout(context.Background(), trackedTimeout)
	defer cancel()
	// `ls-files` exits zero whether or not it matched, and prints the path only
	// when the index holds it, so the OUTPUT is the answer and the exit code
	// reports whether git ran at all. `--error-unmatch` would conflate the two.
	command := exec.CommandContext(timeout, "git", "ls-files", "--", path) //nolint:gosec // path is a registered artifact path, and -- ends the option list
	command.Dir = root
	listed, err := command.Output()
	// refuse-by-default: guards Invalidate -- an unanswered index question must not authorize a removal
	if err != nil {
		return true
	}
	return len(bytes.TrimSpace(listed)) != 0
}
