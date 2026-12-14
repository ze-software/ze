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
// fix. The chains are typed in the order that reaches the handler: the
// partition hands the command nothing typed after `| summary`, a view that
// replaces its answer, so `| summary | recursive` runs the generic
// `| recursive` over the counts and `| summary | limit mode full` is refused
// with the reordered line before the handler runs.
// PREVENTS: a declared `| summary` the handler never reads, so `| recursive |
// summary` and `| limit mode full | summary` silently answer the full dump.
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
		"| recursive | summary":            {{Name: pipeOpRecursive}, summary},
		"| limit mode full | summary":      {{Name: pipeOpLimit, Args: []string{limitKeyMode, goroutineModeFull}}, summary},
		"| limit mode blocked | summary":   {{Name: pipeOpLimit, Args: []string{limitKeyMode, goroutineModeBlocked}}, summary},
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

// VALIDATES: one word typed after the command is the value of the default key
// `plugin`, whatever it spells: a mode word (`show system goroutines blocked`)
// gets no handling of its own, and the plugin-name kind accepts it, so the
// dispatcher rewrites it to `| limit plugin <word>` like any plugin name. The
// mode is reached only through `| limit mode <word>`.
// PREVENTS: a declared former spelling surviving for the positional mode word
// (no backwards compatibility, docs/architecture/api/commands.md, Design
// decisions, 2026-12-13), and a plugin name refused or answered as the summary.
func TestGoroutinesWordAfterCommandIsAPluginName(t *testing.T) {
	for _, mode := range []string{goroutineModeBlocked, goroutineModeFull} {
		line := "show system goroutines " + mode
		got, err := command.CanonicalLine(line)
		if err != nil {
			t.Fatalf("%s: %v, want the default key plugin to take the word", line, err)
		}
		if want := "show system goroutines | limit plugin " + mode; got != want {
			t.Errorf("%s = %q, want %q", line, got, want)
		}
	}
	got, err := command.CanonicalLine("show system goroutines bgp-rib")
	if err != nil {
		t.Fatalf("show system goroutines bgp-rib: %v", err)
	}
	if got != "show system goroutines | limit plugin bgp-rib" {
		t.Errorf("show system goroutines bgp-rib = %q, want the | limit plugin form", got)
	}
}
