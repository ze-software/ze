// Design: docs/architecture/api/commands.md -- per-command canonical example declarations
// Related: example.go -- exact-path command example registry under test

package command

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-3 -- RegisterExamples and
// ExamplesForCommand resolve canonical examples by exact normalized command
// path with no ancestor inheritance, and DeclaredForCommand exposes them.
// PREVENTS: canonical examples leaking onto child commands or dropping out of
// command.DeclaredForCommand.
func TestRegisterAndLookupExamplesExactPathNoInheritance(t *testing.T) {
	t.Cleanup(EmptyExamplesForTest())

	const parentCmd = "show demo-examples"
	want := CommandExample{
		Command: "show demo-examples | json",
		Summary: "Show demo-examples output as JSON.",
	}
	RegisterExamples([]string{"  Show   Demo-Examples "}, want)

	got := ExamplesForCommand(parentCmd)
	if !slices.Equal(got, []CommandExample{want}) {
		t.Fatalf("ExamplesForCommand(%q) = %+v, want [%+v]", parentCmd, got, want)
	}
	if child := ExamplesForCommand("show demo-examples detail"); len(child) != 0 {
		t.Errorf("child command inherited parent examples: %+v", child)
	}
	declared := DeclaredForCommand(parentCmd)
	if !slices.Equal(declared.Examples, []CommandExample{want}) {
		t.Errorf("DeclaredForCommand(%q).Examples = %+v, want [%+v]", parentCmd, declared.Examples, want)
	}
}

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-3 -- ValidateCommandExamples
// enforces cardinality (0..16), byte length (1..512), one-line control-char
// ban, leading "ze " refusal, owning command-path prefix match, uniqueness,
// and clamped refusal messages.
// PREVENTS: malformed, oversized, control-character-bearing, or mismatched
// canonical examples entering the registry or daemon logs.
func TestValidateCommandExamplesBoundsAndPrefix(t *testing.T) {
	const (
		validCmd     = "show demo"
		validSummary = "Show demo output."
		over512Err   = "513 bytes (max 512)"
	)

	makeDistinctExamples := func(count int) []CommandExample {
		out := make([]CommandExample, count)
		for i := range count {
			out[i] = CommandExample{
				Command: validCmd + " | first " + strconv.Itoa(i+1),
				Summary: "Example " + strconv.Itoa(i+1),
			}
		}
		return out
	}

	at512Summary := strings.Repeat("a", MaxExampleFieldBytes)
	at513Summary := strings.Repeat("a", MaxExampleFieldBytes+1)
	at512Cmd := validCmd + " " + strings.Repeat("x", MaxExampleFieldBytes-len(validCmd)-1)
	at513Cmd := validCmd + " " + strings.Repeat("x", MaxExampleFieldBytes-len(validCmd))

	cases := []struct {
		name     string
		cmdPath  string
		examples []CommandExample
		wantErr  []string
	}{
		{
			name:     "nil examples valid",
			cmdPath:  validCmd,
			examples: nil,
		},
		{
			name:     "empty slice valid",
			cmdPath:  validCmd,
			examples: []CommandExample{},
		},
		{
			name:     "16 distinct examples at upper bound",
			cmdPath:  validCmd,
			examples: makeDistinctExamples(MaxExamplesPerCommand),
		},
		{
			name:     "17 examples past upper bound",
			cmdPath:  validCmd,
			examples: makeDistinctExamples(MaxExamplesPerCommand + 1),
			wantErr:  []string{validCmd, "17", "16"},
		},
		{
			name:    "exact command match valid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: validCmd,
				Summary: "S",
			}},
		},
		{
			name:    "pipe directly after command valid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: validCmd + "|json",
				Summary: validSummary,
			}},
		},
		{
			name:    "512-byte command and summary valid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: at512Cmd,
				Summary: at512Summary,
			}},
		},
		{
			name:    "513-byte command invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: at513Cmd,
				Summary: validSummary,
			}},
			wantErr: []string{"command", over512Err},
		},
		{
			name:    "513-byte summary invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: validCmd,
				Summary: at513Summary,
			}},
			wantErr: []string{"summary", over512Err},
		},
		{
			name:    "empty command invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: "",
				Summary: validSummary,
			}},
			wantErr: []string{"empty command"},
		},
		{
			name:    "whitespace-only command invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: "   ",
				Summary: validSummary,
			}},
			wantErr: []string{"empty command"},
		},
		{
			name:    "empty summary invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: validCmd,
				Summary: "",
			}},
			wantErr: []string{"empty summary"},
		},
		{
			name:    "whitespace-only summary invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: validCmd,
				Summary: "   ",
			}},
			wantErr: []string{"empty summary"},
		},
		{
			name:    "newline in command invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: validCmd + "\n| json",
				Summary: validSummary,
			}},
			wantErr: []string{"command", "control character 0x0a"},
		},
		{
			name:    "carriage return in summary invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: validCmd,
				Summary: "line1\rline2",
			}},
			wantErr: []string{"summary", "control character 0x0d"},
		},
		{
			name:    "tab in command invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: validCmd + "\t| json",
				Summary: validSummary,
			}},
			wantErr: []string{"command", "control character 0x09"},
		},
		{
			name:    "escape in summary invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: validCmd,
				Summary: "bad \x1b[31mred",
			}},
			wantErr: []string{"summary", "control character 0x1b"},
		},
		{
			name:    "DEL in command invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: validCmd + "\x7f",
				Summary: validSummary,
			}},
			wantErr: []string{"command", "control character 0x7f"},
		},
		{
			name:    "leading ze prefix invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: "ze " + validCmd,
				Summary: validSummary,
			}},
			wantErr: []string{`leading "ze " prefix`},
		},
		{
			name:    "leading uppercase ZE prefix invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: "ZE " + validCmd,
				Summary: validSummary,
			}},
			wantErr: []string{`leading "ze " prefix`},
		},
		{
			name:    "unrelated command path invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: "show other | json",
				Summary: validSummary,
			}},
			wantErr: []string{"must start with command path", validCmd},
		},
		{
			name:    "word-prefix collision without boundary invalid",
			cmdPath: validCmd,
			examples: []CommandExample{{
				Command: "show demo-other | json",
				Summary: validSummary,
			}},
			wantErr: []string{"must start with command path", validCmd},
		},
		{
			name:    "duplicate command string invalid",
			cmdPath: validCmd,
			examples: []CommandExample{
				{Command: validCmd + " | json", Summary: "First summary."},
				{Command: validCmd + " | json", Summary: "Second summary."},
			},
			wantErr: []string{"duplicate example"},
		},
		{
			name:    "empty command path invalid",
			cmdPath: "   ",
			examples: []CommandExample{{
				Command: validCmd,
				Summary: validSummary,
			}},
			wantErr: []string{"no command path"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateCommandExamples(tc.cmdPath, tc.examples)
			if len(tc.wantErr) == 0 {
				if err != nil {
					t.Fatalf("ValidateCommandExamples(%q) = %v, want nil", tc.cmdPath, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidateCommandExamples(%q) = nil, want error containing %v", tc.cmdPath, tc.wantErr)
			}
			for _, want := range tc.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err.Error(), want)
				}
			}
		})
	}

	t.Run("long untrusted strings are clamped in refusal", func(t *testing.T) {
		longName := strings.Repeat("z", 4096)
		longCmd := strings.Repeat("c", 4096)
		err := ValidateCommandExamples(longName, []CommandExample{{
			Command: longCmd,
			Summary: validSummary,
		}})
		if err == nil {
			t.Fatal("expected error for oversized command")
		}
		if len(err.Error()) >= 512 {
			t.Errorf("refusal did not clamp untrusted strings (%d bytes): %q", len(err.Error()), err.Error())
		}
	})
}

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-3 -- RegisterExamples panics
// with BUG: on invalid or conflicting in-tree declarations, keeps defensive
// clones on read, and preserves idempotent re-registration and empty floors.
// PREVENTS: silent overwrite of conflicting built-in examples or caller
// mutation of internal registry slices.
func TestRegisterExamplesPanicsWithBugAndDefensiveClone(t *testing.T) {
	t.Cleanup(EmptyExamplesForTest())

	const cmdPath = "show demo-panic"
	first := CommandExample{Command: cmdPath, Summary: "Show demo-panic."}
	second := CommandExample{Command: cmdPath + " | json", Summary: "Show demo-panic as JSON."}

	RegisterExamples([]string{cmdPath}, first)

	got := ExamplesForCommand(cmdPath)
	got[0].Summary = "mutated by caller"
	if again := ExamplesForCommand(cmdPath); !slices.Equal(again, []CommandExample{first}) {
		t.Fatalf("ExamplesForCommand did not return a defensive clone: %+v", again)
	}

	// Idempotent restatement and empty floor after non-empty succeed.
	RegisterExamples([]string{cmdPath}, first)
	RegisterExamples([]string{cmdPath})
	if still := ExamplesForCommand(cmdPath); !slices.Equal(still, []CommandExample{first}) {
		t.Errorf("empty floor erased non-empty declaration: %+v", still)
	}

	// Parent must not inherit child's examples.
	RegisterExamples([]string{"show demo-child leaf"}, CommandExample{
		Command: "show demo-child leaf",
		Summary: "Show leaf.",
	})
	if parent := ExamplesForCommand("show demo-child"); parent != nil {
		t.Errorf("parent inherited child examples: %+v", parent)
	}

	assertPanicsWithBug(t, "conflicting non-empty", func() {
		RegisterExamples([]string{cmdPath}, second)
	})
	assertPanicsWithBug(t, "invalid example", func() {
		RegisterExamples([]string{"show bad"}, CommandExample{Command: "ze show bad", Summary: "Has ze prefix."})
	})
	assertPanicsWithBug(t, "no command path", func() {
		RegisterExamples(nil, first)
	})
}

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-3 -- PluginExamplesFromDecls,
// RegisterPluginExamples rollback on conflict without panicking, and
// UnregisterPluginExamples restoring prior registry state.
// PREVENTS: conflicting Stage 1 plugin examples panicking the daemon or
// leaving partial entries behind after failure or plugin stop.
func TestPluginExamplesRegisterWithdrawAndRollback(t *testing.T) {
	t.Cleanup(EmptyExamplesForTest())

	const (
		ownerA   = "plugin-example-a"
		ownerB   = "plugin-example-b"
		alphaCmd = "show plugin alpha"
		betaCmd  = "show plugin beta"
		freshCmd = "show plugin fresh"
	)

	e1 := rpc.CommandExampleDecl{Command: alphaCmd + " | json", Summary: "Show alpha as JSON."}
	e2 := rpc.CommandExampleDecl{Command: betaCmd, Summary: "Show beta."}

	decls := []rpc.CommandDecl{
		{Name: "show undeclared"},
		{Name: alphaCmd, Examples: []rpc.CommandExampleDecl{e1}},
		{Name: betaCmd, Hidden: true, Examples: []rpc.CommandExampleDecl{e2}},
	}
	converted, err := PluginExamplesFromDecls(decls)
	if err != nil {
		t.Fatalf("PluginExamplesFromDecls: %v", err)
	}
	if len(converted) != 2 {
		t.Fatalf("PluginExamplesFromDecls returned %d entries, want 2", len(converted))
	}

	// Empty floor yields to plugin declaration and is restored on withdrawal.
	RegisterExamples([]string{alphaCmd})

	if err := RegisterPluginExamples(ownerA, converted); err != nil {
		t.Fatalf("RegisterPluginExamples(%s): %v", ownerA, err)
	}
	want1 := []CommandExample{{Command: e1.Command, Summary: e1.Summary}}
	want2 := []CommandExample{{Command: e2.Command, Summary: e2.Summary}}
	if got := ExamplesForCommand(alphaCmd); !slices.Equal(got, want1) {
		t.Errorf("%s = %+v, want %+v", alphaCmd, got, want1)
	}
	if got := ExamplesForCommand(betaCmd); !slices.Equal(got, want2) {
		t.Errorf("%s = %+v, want %+v", betaCmd, got, want2)
	}

	// Conflict on second entry rolls back first entry without panicking.
	conflictErr := RegisterPluginExamples(ownerB, []PluginExamples{
		{Command: freshCmd, Examples: []CommandExample{{Command: freshCmd, Summary: "Fresh."}}},
		{Command: alphaCmd, Examples: []CommandExample{{Command: alphaCmd, Summary: "Conflicting."}}},
	})
	if conflictErr == nil {
		t.Fatal("RegisterPluginExamples accepted a conflicting declaration, want error")
	}
	if got := ExamplesForCommand(freshCmd); got != nil {
		t.Errorf("rollback left partial entry for %s: %+v", freshCmd, got)
	}
	if got := ExamplesForCommand(alphaCmd); !slices.Equal(got, want1) {
		t.Errorf("conflict altered existing %s declaration: %+v", alphaCmd, got)
	}

	// Withdrawal removes both declarations and restores the empty floor.
	UnregisterPluginExamples(ownerA)
	if got := ExamplesForCommand(alphaCmd); got != nil {
		t.Errorf("%s outlived withdrawal: %+v", alphaCmd, got)
	}
	if got := ExamplesForCommand(betaCmd); got != nil {
		t.Errorf("%s outlived withdrawal: %+v", betaCmd, got)
	}
	if held, present := exampleRegistry.get(alphaCmd); !present || len(held) != 0 {
		t.Errorf("empty floor not restored on %s: present=%v held=%+v", alphaCmd, present, held)
	}

	// Re-registering after withdrawal succeeds cleanly.
	if err := RegisterPluginExamples(ownerA, converted); err != nil {
		t.Fatalf("re-registering after withdrawal failed: %v", err)
	}
}
