// Design: docs/architecture/api/commands.md -- per-command declarations judged by the dispatcher
// Related: register.go -- show data cat's `| limit key` kind and default selector

package cli

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: the storage commands declare their value-taking flags in the one
// flag registry (registry.RegisterCommandFlags) from this package's init():
// `--path <store>` on `show data list`, `show data cat` and `show data check`,
// and `--cap <bytes>` on `ze data encode`, which cmdEncode reads with a value.
// Through the real registration, `show data cat --path <store> <key>` keeps
// the store with its flag and runs the key as `| limit key <key>`.
// PREVENTS: the store judged as a storage key (the line then refused, or kept
// unjudged), and completion treating `--cap` as a switch whose value is a
// command word.
func TestStorageFlagsTakeTheirValues(t *testing.T) {
	for _, tc := range []struct{ path, flag string }{
		{"show data list", "--path"},
		{"show data cat", "--path"},
		{"show data check", "--path"},
		{"data encode", "--cap"},
	} {
		spec, declared := registry.CommandFlag(tc.path, tc.flag)
		if !declared {
			t.Errorf("%s declares no %s", tc.path, tc.flag)
			continue
		}
		if !spec.TakesValue() {
			t.Errorf("%s declares %s as a switch; its handler reads the word after it", tc.path, tc.flag)
		}
	}

	const line = "show data cat --path /tmp/store meta/instance/name"
	got, err := command.CanonicalLine(line)
	if err != nil {
		t.Fatalf("CanonicalLine(%q): %v", line, err)
	}
	if want := "show data cat --path /tmp/store | limit key meta/instance/name"; got != want {
		t.Errorf("CanonicalLine(%q) = %q, want %q", line, got, want)
	}
}

// VALIDATES: AC-9, the one word typed after `show data cat` is the value of
// its default key `key`, rewritten into the pipe form by the dispatcher, and
// the pipe form is unchanged; two words are refused with a fix.
// PREVENTS: the storage key shorthand refused by the handler as a positional
// argument, or a second word dropped.
func TestShowDataCatDispatcherRewritesKey(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"show data cat meta/instance/name", "show data cat | limit key meta/instance/name"},
		{"show data cat | limit key meta/instance/name", "show data cat | limit key meta/instance/name"},
	} {
		got, err := command.CanonicalLine(tc.input)
		if err != nil {
			t.Fatalf("CanonicalLine(%q): %v", tc.input, err)
		}
		if got != tc.want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}

	line := "show data cat meta/a meta/b"
	got, err := command.CanonicalLine(line)
	if err == nil {
		t.Fatalf("CanonicalLine(%q) accepted as %q; want a refusal", line, got)
	}
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("refusal of %q is not an operator error: %v", line, err)
	}
	if refusal.Fix() == "" {
		t.Errorf("refusal of %q names no fix: %v", line, refusal)
	}
}
