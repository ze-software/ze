// Design: goroutines.go -- the three mode words each select a handler
//
// Goal: prove the modes `show system goroutines | limit mode <word>` accepts
// are the modes the handler dispatches on, so a word cannot exist on one side
// alone, and that a word outside them is refused rather than answered as the
// summary. Method: drive the handler with each word of goroutineModes and
// read the mode it echoes (a word the switch has no arm for would fall to the
// summary and echo that instead), then drive it with a word no arm handles.

package show

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
)

// TestGoroutineModesMatchTheModel holds the handler's mode words to the closed
// set `| limit mode` accepts, in both directions.
func TestGoroutineModesMatchTheModel(t *testing.T) {
	handled := []string{goroutineModeSummary, goroutineModeBlocked, goroutineModeFull}
	slices.Sort(handled)
	accepted := slices.Sorted(slices.Values(goroutineModes))
	if !slices.Equal(accepted, handled) {
		t.Errorf("the modes disagree: | limit mode accepts %v and goroutines.go handles %v. "+
			"A word only the accepted set carries is answered as a summary, and a word only Go carries is one no operator can ask for",
			accepted, handled)
	}

	for _, mode := range accepted {
		resp, err := handleShowSystemGoroutines(nil, goroutineModeArgs(mode))
		if err != nil {
			t.Fatalf("mode %q: %v", mode, err)
		}
		data, ok := resp.Data.(plugin.Map)
		if !ok {
			t.Fatalf("mode %q answered %T, not a plugin.Map", mode, resp.Data)
		}
		if data["mode"] != mode {
			t.Errorf("mode %q is accepted by | limit mode and the handler answered mode %v, so the word reaches no arm of its own",
				mode, data["mode"])
		}
	}

	resp, err := handleShowSystemGoroutines(nil, goroutineModeArgs("verbose"))
	if err != nil {
		t.Fatalf("mode verbose: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Errorf("| limit mode verbose answered status %v, want a refusal for a word no arm handles", resp.Status)
	}
}

// goroutineModeArgs builds `show system goroutines | limit mode <mode>`.
func goroutineModeArgs(mode string) command.ValidatedArgs {
	return commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyMode, mode}},
	})
}

// VALIDATES: `| summary` selects the counts view, and `| summary` beside `|
// recursive` or beside `| limit mode full` is refused with a pipe form as its
// fix.
// PREVENTS: a declared `| summary` the handler never reads, so `| summary |
// recursive` and `| summary | limit mode full` silently answer the full dump.
func TestGoroutinesSummaryPipe(t *testing.T) {
	summary := command.PipeOperation{Name: pipeOpSummary}
	resp, err := handleShowSystemGoroutines(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{summary}))
	if err != nil {
		t.Fatal(err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("| summary answered %T (%s), not a plugin.Map", resp.Data, resp.Error)
	}
	if data["mode"] != goroutineModeSummary {
		t.Errorf("| summary answered mode %v, want %s", data["mode"], goroutineModeSummary)
	}

	conflicts := map[string][]command.PipeOperation{
		"| summary | recursive":            {summary, {Name: pipeOpRecursive}},
		"| summary | limit mode full":      {summary, {Name: pipeOpLimit, Args: []string{limitKeyMode, goroutineModeFull}}},
		"| summary | limit mode blocked":   {summary, {Name: pipeOpLimit, Args: []string{limitKeyMode, goroutineModeBlocked}}},
		"| limit mode summary | recursive": {{Name: pipeOpLimit, Args: []string{limitKeyMode, goroutineModeSummary}}, {Name: pipeOpRecursive}},
	}
	for chain, ops := range conflicts {
		resp, err := handleShowSystemGoroutines(nil, commandtest.Args().WithPipeOperations(ops))
		if err != nil {
			t.Fatalf("%s: %v", chain, err)
		}
		if resp.Status != plugin.StatusError {
			t.Errorf("%s answered status %v, want a refusal of the contradictory views", chain, resp.Status)
			continue
		}
		if !strings.Contains(resp.Error, "fix: ze show system goroutines |") {
			t.Errorf("%s refusal does not name a pipe form as its fix: %q", chain, resp.Error)
		}
	}
}

// VALIDATES: a mode word typed after the command (`show system goroutines
// blocked`) is refused, naming the word and giving `| limit mode` as its fix.
// PREVENTS: the retired positional form answering the summary, or selecting a
// view the model never declares, so the operator never learns the pipe form.
func TestGoroutinesRefusesPositionalMode(t *testing.T) {
	resp, err := handleShowSystemGoroutines(nil, commandtest.Args(goroutineModeBlocked))
	if err != nil {
		t.Fatalf("show system goroutines blocked: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("show system goroutines blocked answered status %v (%v), want a refusal", resp.Status, resp.Data)
	}
	if !strings.Contains(resp.Error, `"blocked"`) {
		t.Errorf("the refusal does not name the typed word: %q", resp.Error)
	}
	if !strings.Contains(resp.Error, "fix: ze show system goroutines | limit mode blocked") {
		t.Errorf("the refusal does not give | limit mode as its fix: %q", resp.Error)
	}
}
