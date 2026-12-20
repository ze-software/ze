// Design: docs/architecture/container/runtime.md -- the config root: restart and log
// Related: config.go -- restartPolicyNames and logModeNames, the tables under test

package container

import (
	"slices"
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"

	// The blank import registers ze-container-conf with the loader.
	_ "github.com/ze-software/ze/internal/plugins/container/yang"
)

// TestRestartPolicyWordsMatchTheModel compares the restart enumeration of
// ze-container-conf with restartPolicyNames, both ways. The module decides
// which words an operator can type and the Go side decides which supervisor
// behavior each word selects, so neither derives from the other.
//
// VALIDATES: every word the module admits parses to a named policy, and every
// word the table holds is one the module admits.
// PREVENTS: a policy added on one side alone, which is either a word the
// daemon refuses after the model accepted it or a policy nobody can ask for.
func TestRestartPolicyWordsMatchTheModel(t *testing.T) {
	model := modelEnumeration(t, "container/instance/restart")
	// Index zero is restartPolicyUnspecified, which names no policy.
	spelled := slices.Clone(restartPolicyNames[restartPolicyNever:])
	slices.Sort(spelled)
	if !slices.Equal(model, spelled) {
		t.Errorf("the restart policies disagree: the model holds %v and restartPolicyNames holds %v", model, spelled)
	}
	for _, word := range model {
		policy, known := parseRestartPolicy(word)
		if !known {
			t.Errorf("the model admits restart %q and parseRestartPolicy refuses it", word)
			continue
		}
		if policy.String() != word {
			t.Errorf("restart %q parses to a policy that prints as %q", word, policy.String())
		}
	}
}

// TestLogModeWordsMatchTheModel compares the log enumeration of
// ze-container-conf with logModeNames, both ways. The module decides which
// words an operator can type and the Go side decides what the output readers
// do with each line, so neither derives from the other.
//
// VALIDATES: every word the module admits parses to a named mode, and every
// word the table holds is one the module admits.
// PREVENTS: a mode added on one side alone, which is either a word the daemon
// refuses after the model accepted it or a mode nobody can ask for.
func TestLogModeWordsMatchTheModel(t *testing.T) {
	model := modelEnumeration(t, "container/instance/log")
	// Index zero is logModeUnspecified, which names no mode.
	spelled := slices.Clone(logModeNames[logModeBuffer:])
	slices.Sort(spelled)
	if !slices.Equal(model, spelled) {
		t.Errorf("the log modes disagree: the model holds %v and logModeNames holds %v", model, spelled)
	}
	for _, word := range model {
		mode, known := parseLogMode(word)
		if !known {
			t.Errorf("the model admits log %q and parseLogMode refuses it", word)
			continue
		}
		if mode.String() != word {
			t.Errorf("log %q parses to a mode that prints as %q", word, mode.String())
		}
	}
}

// modelEnumeration answers the sorted values of the enumeration at path in the
// loaded model, and fails the test when there is none to compare against.
func modelEnumeration(t *testing.T, path string) []string {
	t.Helper()
	model, err := configyang.EnumValues(path)
	if err != nil {
		t.Fatalf("read the enumeration at %s: %v", path, err)
	}
	if len(model) == 0 {
		t.Fatalf("the model declares no value at %s: there is nothing to compare against", path)
	}
	return model
}
