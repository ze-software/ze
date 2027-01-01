// Design: docs/architecture/cli/error-surface.md -- checked operator-error wire text.
package opererr

import (
	"errors"
	"strings"
	"testing"
)

// TestFromRenderedKeepsTheWireText reconstructs actual native wire messages,
// including nested and multiline evidence, without changing one received byte.
func TestFromRenderedKeepsTheWireText(t *testing.T) {
	for _, test := range []struct {
		name string
		err  *Error
	}{
		{name: "three parts", err: New("The source is unavailable.", "No source was changed.", "ze show doctor")},
		{name: "native cause", err: Wrap(errors.New("storage read failed"), "The source is unavailable.", "No source was changed.", "ze show doctor")},
		{name: "multiline explanation", err: New("The source is unavailable.", "The read failed.\nThe source was retained.", "ze show doctor")},
		{name: "joined causes", err: Wrap(errors.Join(errors.New("storage read failed"), errors.New("storage release failed")), "The source is unavailable.", "No complete source was read.", "ze show doctor")},
		{name: "nested operator cause", err: Wrap(New("The source is unavailable.", "The source was retained.", "ze show doctor"), "The backup operation could not complete.", "The live configuration is unchanged.", "Open /backups/")},
		{name: "multiline correction", err: New("The source is unavailable.", "Both settings must be repaired.", "set first value\nset second value")},
		{name: "multiline problem", err: New("The source is unavailable.\nIts retained identity is known.", "No source was changed.", "ze show doctor")},
		{name: "literal edge whitespace", err: New(" The source is unavailable. ", " No source was changed. ", " ze show doctor ")},
	} {
		t.Run(test.name, func(t *testing.T) {
			wire := test.err.Error()
			got, err := FromRendered(wire)
			if err != nil {
				t.Fatalf("valid native wire refusal rejected: %v", err)
			}
			if got == nil {
				t.Fatal("valid refusal decoded to nil")
			}
			if got.Error() != wire {
				t.Fatalf("wire changed:\n%q\nwant:\n%q", got.Error(), wire)
			}
			if got.Problem() == "" || got.Why() == "" || got.Fix() == "" {
				t.Fatal("decoded refusal has an empty required part")
			}
			if got.Fix() != test.err.Fix() {
				t.Fatalf("final correction changed: %q, want %q", got.Fix(), test.err.Fix())
			}
			if got.Unwrap() != nil {
				t.Fatal("wire text invented an in-process cause identity")
			}
		})
	}
}

// TestFromRenderedRefusesIncompleteWireText rejects a malformed transport
// message without constructing an empty operator error or panicking on input.
func TestFromRenderedRefusesIncompleteWireText(t *testing.T) {
	for name, wire := range map[string]string{
		"empty":               "",
		"problem only":        "The source is unavailable.",
		"no correction":       "The source is unavailable.\nNo source was changed.",
		"empty problem":       "\nNo source was changed.\nfix: ze show doctor",
		"blank problem":       " \t\nNo source was changed.\nfix: ze show doctor",
		"empty explanation":   "The source is unavailable.\n\nfix: ze show doctor",
		"blank explanation":   "The source is unavailable.\n \t\nfix: ze show doctor",
		"empty correction":    "The source is unavailable.\nNo source was changed.\nfix: ",
		"blank correction":    "The source is unavailable.\nNo source was changed.\nfix:  \t",
		"wrong label":         "The source is unavailable.\nNo source was changed.\nrepair: ze show doctor",
		"label before reason": "The source is unavailable.\nfix: ze show doctor",
		"label in one line":   "The source is unavailable; no source was changed; fix: ze show doctor",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := FromRendered(wire)
			if err == nil {
				t.Fatalf("incomplete wire text accepted as %v", got)
			}
			if got != nil {
				t.Fatal("refused wire text published a usable operator error")
			}
			if strings.TrimSpace(err.Error()) == "" {
				t.Fatal("wire refusal has no diagnosis")
			}
		})
	}
}

// TestFromRenderedBlocksKeepsEachFixInItsBlock checks the refusal of a commit.
//
// VALIDATES: a refusal that ends with an indented fix renders byte for byte, and
// Fix answers the command alone.
// PREVENTS: the last fix at the left margin, out of the block it corrects.
func TestFromRenderedBlocksKeepsEachFixInItsBlock(t *testing.T) {
	for name, test := range map[string]struct{ text, fix string }{
		"two blocks": {
			text: "commit refused: 2 errors\n  bgp router-id: not an address\n  fix: set bgp router-id 192.0.2.1\n  bgp asn: missing\n  fix: set bgp asn 64512",
			fix:  "set bgp asn 64512",
		},
		"tab":         {text: "commit refused\nbgp asn: missing\n\tfix: set bgp asn 64512", fix: "set bgp asn 64512"},
		"left margin": {text: "commit refused\nbgp asn: missing\nfix: set bgp asn 64512", fix: "set bgp asn 64512"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := FromRenderedBlocks(test.text)
			if err != nil {
				t.Fatalf("complete refusal rejected: %v", err)
			}
			if got.Error() != test.text {
				t.Fatalf("text changed:\n%q\nwant:\n%q", got.Error(), test.text)
			}
			if got.Fix() != test.fix {
				t.Fatalf("fix is %q, want %q", got.Fix(), test.fix)
			}
		})
	}
}

// TestFromRenderedBlocksRefusesATextWithNoLastFix checks what a transport must
// wrap with a fix of its own.
//
// VALIDATES: a text with no fix on its last line, or with no explanation, is refused.
// PREVENTS: an answer that names no fix, sent as a complete refusal.
func TestFromRenderedBlocksRefusesATextWithNoLastFix(t *testing.T) {
	for name, text := range map[string]string{
		"empty":             "",
		"one line":          "session not found",
		"fix alone":         "  fix: set bgp asn 64512",
		"no explanation":    "commit refused\n  fix: set bgp asn 64512",
		"empty fix":         "commit refused\nbgp asn: missing\n  fix: ",
		"text after a fix":  "commit refused\nbgp asn: missing\n  fix: set bgp asn 64512\nrollback failed",
		"fix inside a line": "commit refused\nbgp asn: missing, fix: set bgp asn 64512",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := FromRenderedBlocks(text)
			if err == nil {
				t.Fatalf("incomplete text accepted as %q", got.Error())
			}
			if got != nil {
				t.Fatal("refused text published a usable operator error")
			}
		})
	}
}

// TestWithoutFixes takes the fixes out of what a refusal carries as evidence.
//
// VALIDATES: no fix line stays at any depth, and every problem, why and plain
// cause does.
// PREVENTS: a refusal with several fix lines, whose reader cannot tell which
// command to run.
func TestWithoutFixes(t *testing.T) {
	const innerText = "a store kept its rows: it did not answer: the store is closed"
	inner := Wrap(errors.New("the store is closed"), "a store kept its rows", "it did not answer", "ze show errors")
	for _, test := range []struct {
		name string
		text string
		want string
	}{
		{"plain", "the store is closed", "the store is closed"},
		{"one", inner.Error(), innerText},
		{"nested", Wrap(inner, "the work did not end", "a copy can stay", "ze request quiesce").Error(),
			"the work did not end: a copy can stay: " + innerText},
		{"joined", errors.Join(New("one", "first", "ze one"), New("two", "second", "ze two")).Error(), "one: first: two: second"},
		{"text after the fix", inner.Error() + ": context deadline exceeded", innerText},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := WithoutFixes(test.text); got != test.want {
				t.Fatalf("WithoutFixes = %q, want %q", got, test.want)
			}
		})
	}
}

// TestAboveFix puts what a rollback did into a refusal.
//
// VALIDATES: the fix of the refusal stays the last line, and is the only one.
// PREVENTS: an operator who copies the last line and types something else.
func TestAboveFix(t *testing.T) {
	refusal := New("cannot listen", "no interface has it", "set local ip 192.0.2.1").Error()
	for _, test := range []struct{ name, text, note, want string }{
		{"a refusal with a fix", "apply failed: " + refusal, "Rollback: done", "apply failed: cannot listen\nno interface has it\nRollback: done\nfix: set local ip 192.0.2.1"},
		{"a note with a fix of its own", refusal, "undo failed\nfix: ze doctor", "cannot listen\nno interface has it\nundo failed\nfix: set local ip 192.0.2.1"},
		{"no fix", "disk full", "Rollback: done\nRollback: more", "disk full\nRollback: done\nRollback: more"},
		{"no fix but one in the note", "disk full", "undo failed\nfix: ze doctor", "disk full\nundo failed\nfix: ze doctor"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := AboveFix(test.text, test.note); got != test.want {
				t.Fatalf("AboveFix = %q, want %q", got, test.want)
			}
		})
	}
}

// TestLastFix reads the command a refusal ends with.
//
// VALIDATES: only a fix on the last line is one.
// PREVENTS: words after a command taken for a part of it.
func TestLastFix(t *testing.T) {
	if fix, found := LastFix("a\nb\nfix: ze doctor"); !found || fix != "ze doctor" {
		t.Fatalf("LastFix = %q, %v", fix, found)
	}
	for _, text := range []string{"", "a", "a\nfix: ze doctor\nmore", "a\nfix: "} {
		if fix, found := LastFix(text); found {
			t.Fatalf("LastFix(%q) = %q, want none", text, fix)
		}
	}
}

// TestJoinKeepsTheFixLast joins a refusal with two failures that came after it.
//
// VALIDATES: each is said above the fix, and errors.Is reaches all of them. A nil one
// is left out, and a refusal alone is answered as it is.
// PREVENTS: a failed cleanup written after the command, as errors.Join does.
func TestJoinKeepsTheFixLast(t *testing.T) {
	refusal := New("cannot listen", "no interface has it", "set local ip 192.0.2.1")
	undo, cleanup := errors.New("undo failed"), errors.New("cleanup failed")
	err := Join(refusal, undo, nil, cleanup)
	if want := "cannot listen\nno interface has it\nundo failed\ncleanup failed\nfix: set local ip 192.0.2.1"; err.Error() != want {
		t.Fatalf("Join = %q, want %q", err, want)
	}
	for _, target := range []error{refusal, undo, cleanup} {
		if !errors.Is(err, target) {
			t.Errorf("%q is not in the chain", target)
		}
	}
	if got := Join(refusal, nil); got != error(refusal) { //nolint:errorlint // identity: Join answers the refusal itself
		t.Errorf("Join of a refusal alone = %v", got)
	}
	if got := Join(nil, nil); got != nil {
		t.Errorf("Join of nothing = %v", got)
	}
	if got := Join(nil, undo); !errors.Is(got, undo) {
		t.Errorf("Join with no refusal = %v", got)
	}
}
