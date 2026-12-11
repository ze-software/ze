// Design: docs/architecture/core-design.md — plugin self-containment carve-out

package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-9 on `show crashes`: one word after the command is a report's
// file name, rewritten into `| limit name <file>`; `latest` is a view word and
// runs `| latest`; a second word is refused by the dispatcher with the
// `| limit name` fix. The key declares the `name` kind.
// PREVENTS: a positional word reaching the handler, which reads none, or the
// view word `latest` taken as a file name.
func TestShowCrashesWordJudgedByDispatcher(t *testing.T) {
	if err := command.RegisterCommandPath(cmdShowCrashes); err != nil {
		t.Fatalf("RegisterCommandPath(%q): %v", cmdShowCrashes, err)
	}
	const report = "crash-20260905-110000.log"
	for _, tc := range []struct{ input, want string }{
		{"show crashes " + report, "show crashes | limit name " + report},
		{"show crashes latest", "show crashes | latest"},
	} {
		got, err := command.CanonicalLine(tc.input)
		if err != nil {
			t.Fatalf("CanonicalLine(%q): %v", tc.input, err)
		}
		if got != tc.want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
	_, err := command.CanonicalLine("show crashes " + report + " extra")
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("two words: CanonicalLine = %v, want an operator refusal", err)
	}
	if !strings.Contains(refusal.Fix(), "| limit name") {
		t.Errorf("two words: fix = %q, want the `| limit name` form", refusal.Fix())
	}

	var limit *command.PipeFilter
	filters := command.PipeFiltersForCommand(cmdShowCrashes)
	for i := range filters {
		if filters[i].Name == "limit" {
			limit = &filters[i]
		}
	}
	if limit == nil {
		t.Fatalf("show crashes declares no | limit: %+v", filters)
	}
	if kind := limit.KeyKinds["name"]; kind != command.ValueKindName {
		t.Errorf("| limit name kind = %q, want %q", kind, command.ValueKindName)
	}
}
