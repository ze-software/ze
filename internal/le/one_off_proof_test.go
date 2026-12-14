package le

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/helpfmt"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// VALIDATES: P-38 of spec-tooling-one-off-defects, the successful-dispatch
// half. Every action word of every registered command goes through
// leroot.Dispatch, the dispatcher the le binary runs, and answers exit 0 with
// exactly that action's own page: once spelt as a caller types it with a
// trailing `--help` (the dispatchLine route: resolve, asksForUsage,
// helpTrailing), and once as `le help <line>` (the helpAsked route). The
// renamed actions the 2026-10-27 defects named (`le doc index update`,
// `le verify status record`, the QEMU names that dropped `-test`) are among
// them, judged by their current names from the live registry with no hand
// list.
// PREVENTS: an action that resolves in the registry but whose line dispatches
// somewhere else. helpTrailing answers the AREA page with exit 0 for a verb
// its listing does not page, so a resolver or listing defect would leave every
// caller on the area page with a green exit code.
//
// Method: the expected page is the action's own listing rendered by
// leaction.List.ActionPage through the same kind of stdout file the dispatch
// writes to, so the comparison is byte-exact. The help word is the
// dash-leading `--help`, which the grammar never reads as a positional value
// (trailingAsksForHelp), and the test asks List.TrailingWordAsksForHelp before
// it dispatches, so no action's work can start. A forwarding action hands a
// trailing help word to its program, so it is judged on the `le help` route
// only. Running an action's handler is not side-effect-free (a QEMU guest
// boot, a regeneration, a publication), so dispatch is proved up to the
// action's own declared row, the last step before its handler.
//
// MUTATION: (le/root/dispatch.go helpTrailing, `if _, held := list.ActionPage(program, own[0]); !held {`, `if _, held := list.ActionPage(program, own[0]); held {`): every trailing-help line answers its area page with exit 0, and this test goes red on every non-forwarding action.
// MUTATION: (le/root/dispatch.go helpAsked, `return writeActionPage(program, name, list, own[0])`, `return helpPage(program, name)`): every `le help <command> <verb>` line answers its area page with exit 0, and this test goes red on every action.
func TestEveryActionDispatchesToItsOwnPage(t *testing.T) {
	judged := 0
	for _, command := range commandsAtStart {
		list, declared := leroot.ActionsOf(command.Name)
		// An untabled or pass-through command declares no action to page.
		if !declared {
			continue
		}
		if list.PassesWords {
			continue
		}
		for _, row := range list.Actions {
			// A verbless action has no action word to dispatch: its page is
			// the area's own.
			if row.Verb == "" {
				continue
			}
			words := append(strings.Fields(command.Name), row.Verb)
			key := strings.Join(words, " ")
			judged++

			page, held := list.ActionPage("le", row.Verb)
			if !held {
				t.Errorf("le %s declares %q but pages no action for it", command.Name, row.Verb)
				continue
			}
			want := pageToStdout(t, &page)

			got, code := dispatchToStdout(t, append([]string{"help"}, words...)...)
			if code != 0 || got != want {
				t.Errorf("le help %s = exit %d, page:\n%s\nwant exit 0 and the action's own page:\n%s", key, code, got, want)
			}
			if row.Forwards {
				continue
			}
			if !list.TrailingWordAsksForHelp([]string{row.Verb, "--help"}) {
				t.Errorf("le %s --help is not read as a help question, so dispatching it would run the action", key)
				continue
			}
			got, code = dispatchToStdout(t, append(slices.Clone(words), "--help")...)
			if code != 0 || got != want {
				t.Errorf("le %s --help = exit %d, page:\n%s\nwant exit 0 and the action's own page:\n%s", key, code, got, want)
			}
		}
	}
	if judged == 0 {
		t.Fatal("no registered command declares an action word, so nothing was dispatched")
	}
}

// pageToStdout renders page the way the dispatcher does (helpfmt.Page.WriteOut
// at leaction.PageWidth of stdout), with stdout on a file as dispatchToStdout
// sets it, and answers the bytes.
func pageToStdout(t *testing.T, page *helpfmt.Page) string {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "page")
	if err != nil {
		t.Fatalf("create the page file: %v", err)
	}
	defer file.Close() //nolint:errcheck // a test's temporary file

	saved := os.Stdout
	os.Stdout = file
	page.Width = leaction.PageWidth(os.Stdout)
	page.WriteOut()
	os.Stdout = saved

	out, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatalf("read the page file: %v", err)
	}
	return string(out)
}
