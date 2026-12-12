// Design: docs/architecture/core-design.md -- an le action verb is a command path of the shared engine

package leroot

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leaction "github.com/ze-software/ze/internal/le/le/action"
)

// VALIDATES: an le line that names an action verb, with the action's own
// keyword words after it, reaches the area's parser: the verb is read as part
// of the command, never refused as a word typed after `le <area>`, and the
// keyword words (`path ./x/`, `label x quiet command echo hi`) reach the
// handler as typed. A verb the table does not hold is still refused by the
// area with the usage code, 2.
// PREVENTS: every `le <tool> <verb>` line exiting 2 with a leftover-word
// refusal once the engine judges every word after a command
// (`le repo package-map update | json` answered "update" as a leftover).
//
// Method: one probe area, named with a space as `repo package-map` is, whose
// table holds the three shapes le's actions take: a verb alone (`update`,
// typed with `| json`), a verb with a keyword value (`pkg path <dir>`), and a
// verb with a value, a switch and a rest-of-line argv (`run label <name>
// quiet command <argv...>`). Each line is dispatched through Dispatch, the
// path both le and `ze le` run.
//
// MUTATION: drop the recordActionPaths call from ActionsOf; every verb line
// exits 2 with "update", "pkg" or "run" refused as a word after the command.
func TestActionVerbLinesReadWithTheirOwnWords(t *testing.T) {
	const name = "verb-path probe"
	area := leaction.New(name,
		leaction.Action{Summary: "regenerate the map", Verb: "update", Why: "regenerate the map",
			Answer: func() (any, int) { return map[string]any{"updated": true}, 0 },
		},
		leaction.Action{Summary: "test one package", Verb: "pkg", Why: "test one package",
			Parameters: []leaction.Parameter{
				{Keyword: "path", Value: "dir", Requirement: leaction.Required, Kind: leaction.KindString, Help: "h"},
			},
			AnswerArgs: func(leaction.Arguments) (any, int) { return map[string]any{"tested": true}, 0 },
		},
		leaction.Action{Summary: "run one job", Verb: "run", Why: "run one job",
			Parameters: []leaction.Parameter{
				{Keyword: "label", Value: "label", Requirement: leaction.Required, Kind: leaction.KindLabel, Help: "h"},
				{Keyword: "quiet", Kind: leaction.KindSwitch, Help: "h"},
				{Keyword: "command", Value: "argv", Requirement: leaction.Required, Kind: leaction.KindArgv, Help: "h"},
			},
			AnswerArgs: func(leaction.Arguments) (any, int) { return map[string]any{"ran": true}, 0 },
		},
	)
	var got []string
	Register(name, GroupReport, func(args []string) (any, int) {
		got = slices.Clone(args)
		return area.Answer(args)
	}, registry.Meta{Description: "A probe area for this test.", ShortHelp: "verb path probe", Mode: "offline", Section: registry.SectionTest})
	RegisterActions(name, area.Actions)
	RegisterShape(name, command.ShapeMap)

	words := strings.Fields(name)
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"verb with a chain", []string{"update", "|", "json"}, []string{"update"}},
		{"verb alone", []string{"update"}, []string{"update"}},
		{"keyword value", []string{"pkg", "path", "./x/"}, []string{"pkg", "path", "./x/"}},
		{"value, switch and argv", []string{"run", "label", "x", "quiet", "command", "echo", "hi"},
			[]string{"run", "label", "x", "quiet", "command", "echo", "hi"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got = nil
			code := -1
			var stderr string
			captureStdout(t, func() {
				stderr = captureStderr(t, func() {
					code = Dispatch("le", append(slices.Clone(words), tc.args...))
				})
			})
			if code != 0 || stderr != "" {
				t.Errorf("%q answered code=%d stderr=%q, want 0 and no refusal", tc.args, code, stderr)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("%q handed the area %q, want %q", tc.args, got, tc.want)
			}
		})
	}

	// The verb a line reads is now a command path, so the line the partition
	// reads holds no word after the command, with or without a chain.
	for _, line := range []string{CommandPath(name) + " update | json", CommandPath(name) + " run"} {
		if _, problem := command.ReadLocalLine(line, ""); problem != "" {
			t.Errorf("ReadLocalLine(%q) refused: %s", line, problem)
		}
	}

	got = nil
	code := -1
	stderr := captureStderr(t, func() {
		captureStdout(t, func() { code = Dispatch("le", append(slices.Clone(words), "nosuch")) })
	})
	// An unknown action is a usage error (D-Q8): 2, answered by the area.
	if code != 2 || !strings.Contains(stderr, "nosuch") {
		t.Errorf("an unknown verb answered code=%d stderr=%q, want 2 naming the word", code, stderr)
	}
}
