// Design: docs/architecture/web-interface.md -- explicit native saved sessions in artifacts.
// Related: artifact_session.go -- artifactSessionConflicts, artifactSessionCommands

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"

	editor "github.com/ze-software/ze/internal/component/cli"
)

// TestQuestionListsChanges refuses the commit of an artifact session over
// hand-built conflicts.
//
// VALIDATES: the refusal has the sentence and the changes of the conflict, and
// its fix is a command of the artifact. Force is no fix of a change that does not
// fit.
// PREVENTS: a refusal that names no conflict, and one that names `commit now
// force` or `discard <path>`, which are no commands of an artifact.
func TestQuestionListsChanges(t *testing.T) {
	commands := artifactSessionCommands("a1", "router.conf")
	conflict := editor.Conflict{
		Problem: "interface dummy target was changed by marie since you deleted it",
		Changes: "- interface dummy target mtu 1400\n+ interface dummy target mtu 1500\n",
	}
	const text = "commit refused: interface dummy target was changed by marie since you deleted it\n" +
		"    - interface dummy target mtu 1400\n    + interface dummy target mtu 1500\n"
	const session = "ze request config artifact session "

	refusal := artifactSessionConflicts([]editor.Conflict{conflict}, commands).Error()
	assert.Contains(t, refusal, "The artifact session has conflicting changes.")
	assert.Contains(t, refusal, text)
	assert.Contains(t, refusal, "\nfix: "+session+"commit artifact a1 name router.conf force, or "+
		session+"discard artifact a1 name router.conf")

	conflict.Unforceable = true
	refusal = artifactSessionConflicts([]editor.Conflict{conflict}, commands).Error()
	assert.Contains(t, refusal, "\nfix: "+session+"discard artifact a1 name router.conf")
	assert.NotContains(t, refusal, " force")
}
