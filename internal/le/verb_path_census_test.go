// Design: docs/architecture/core-design.md -- an le action verb is a command path of the shared engine

package le

import (
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// VALIDATES: every verb of every le area's action table reads as part of its
// command: the line `le <area> <verb>` that Run hands the shared engine
// (command.ReadLocalLine) is read without a refusal, with and without a chain,
// for every area le links, `repo package-map update | json`, `test unit pkg`
// and `job run` among them.
// PREVENTS: one area's verb, or a whole class of them, refused as a leftover
// word after `le <area>`, which would make that le command exit 2 for every
// session once the build that carries it is installed.
//
// Method: walk le's own registry (leroot.Owned, leroot.ActionsOf) rather than
// a list, so a new area or verb is covered the day it registers.
//
// MUTATION: drop the recordActionPaths call from leroot.ActionsOf; every verb
// line is refused.
func TestEveryActionVerbLineReadsWithoutRefusal(t *testing.T) {
	verbs := 0
	for _, name := range leroot.Owned() {
		list, declared := leroot.ActionsOf(name)
		if !declared {
			continue
		}
		for i := range list.Actions {
			verb := list.Actions[i].Verb
			if verb == "" {
				continue
			}
			verbs++
			line := leroot.CommandPath(name) + " " + verb
			for _, typed := range []string{line, line + " | json"} {
				if _, problem := command.ReadLocalLine(typed, ""); problem != "" {
					t.Errorf("ReadLocalLine(%q) refused: %s", typed, problem)
				}
			}
		}
	}
	// A walk that found no verb proves nothing about one.
	if verbs == 0 {
		t.Fatal("le registered no action verb to read")
	}
	for _, line := range []string{"le repo package-map update | json", "le test unit pkg", "le job run"} {
		if _, problem := command.ReadLocalLine(line, ""); problem != "" {
			t.Errorf("ReadLocalLine(%q) refused: %s", line, problem)
		}
	}
}
