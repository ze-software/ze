package cli

import (
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// TestConfigStoreKeyKindAcceptsWhatTheStoreReads proves the value kind of
// `show config cat | limit id` accepts exactly the names a store read accepts
// by form (AC-13: no narrowing, no widening).
//
// VALIDATES: a key holding a space, a key under a directory, a namespaced key
// and a path whose base names a config are accepted, answered as typed; ".",
// the empty key, a base holding "..", a namespaced key with an empty or ".."
// part and invalid UTF-8 are refused as malformed.
// PREVENTS: the generic name kind's refusal of a space or of more than 255
// bytes, which made a stored key the handler read unreachable.
//
// Each row is also read through a memory store, the store with no folder to
// compare a directory with, so its read judges the name by form alone: an
// accepted row reads (or misses with fs.ErrNotExist), a refused row is refused
// before the store is reached. `../x` and `/abs/ze.conf` are accepted because
// that read accepts them (it reads file/active/x and file/active/ze.conf); a
// framed-tree store then refuses a directory that is not its folder itself
// (storage CheckName), a state judgment no form check can make.
func TestConfigStoreKeyKindAcceptsWhatTheStoreReads(t *testing.T) {
	kind, registered := command.LookupValueKind(valueKindConfigStoreKey)
	if !registered {
		t.Fatalf("value kind %q is not registered", valueKindConfigStoreKey)
	}
	if verdictOf(kind.Check(kind.Example)) != command.ValueAccepted {
		t.Fatalf("kind %q refuses its own example %q", kind.Name, kind.Example)
	}

	store := storage.CreateMemory()
	t.Cleanup(func() { store.Close() }) //nolint:errcheck // test store
	if err := store.WriteFile("my config.conf", []byte("bgp {\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	accepted := []string{
		"ze.conf",
		"my config.conf",
		"a/b.conf",
		"meta/web/key",
		"file/active/ze.conf",
		"../x",
		"/abs/ze.conf",
		"ze.conf/",
		strings.Repeat("k", 300) + ".conf",
	}
	refused := []string{
		".",
		"",
		"a/..",
		"a..b.conf",
		"meta/../x",
		"meta/a//b",
		"file/",
		"\xff.conf",
	}
	for _, value := range accepted {
		canonical, verdict, _ := kind.Check(value)
		if verdict != command.ValueAccepted || canonical != value {
			t.Errorf("Check(%q) = %q, %v; want accepted as typed", value, canonical, verdict)
		}
		if _, err := store.ReadFile(value); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("store read of accepted %q refused by form: %v", value, err)
		}
	}
	for _, value := range refused {
		canonical, verdict, _ := kind.Check(value)
		if verdict != command.ValueMalformed || canonical != "" {
			t.Errorf("Check(%q) = %q, %v; want malformed", value, canonical, verdict)
		}
		if _, err := store.ReadFile(value); err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("store read of refused %q = %v; want a refusal of the name's form", value, err)
		}
	}
}

// TestShowConfigCatJudgesTheKeyByItsKind proves the dispatcher judges the word
// typed after `show config cat` by the config-store-key kind.
//
// VALIDATES: a quoted key holding a space is rewritten into `| limit id`,
// quoted again, and the pipe form keeps it; a malformed key is refused with the
// kind's form sentence in the why, on the one-word spelling (the leftover-word
// refusal, fix the pipe form) and on the pipe (the kind's refusal, fix
// carrying the kind's example).
// PREVENTS: a stored key holding a space refused before the handler can read it.
func TestShowConfigCatJudgesTheKeyByItsKind(t *testing.T) {
	const spacedPipe = `show config cat | limit id "my config.conf"`
	for _, line := range []string{`show config cat "my config.conf"`, spacedPipe} {
		got, err := command.CanonicalLine(line)
		if err != nil || got != spacedPipe {
			t.Errorf("CanonicalLine(%q) = %q, %v; want %q", line, got, err, spacedPipe)
		}
	}

	_, err := command.CanonicalLine("show config cat .")
	if err == nil {
		t.Fatal("CanonicalLine(show config cat .) accepted a malformed key")
	}
	if !strings.Contains(err.Error(), configStoreKeyKind.Form) || !strings.Contains(err.Error(), wantShowConfigCatFix) {
		t.Errorf("CanonicalLine(show config cat .) error = %v; want the kind's form and fix %q", err, wantShowConfigCatFix)
	}

	_, err = command.CanonicalLine("show config cat | limit id meta/../x")
	if err == nil {
		t.Fatal("CanonicalLine(| limit id meta/../x) accepted a malformed key")
	}
	fix := cmdShowConfigCat + " | " + pipeOpLimit + " " + limitKeyID + " " + configStoreKeyKind.Example
	if !strings.Contains(err.Error(), "invalid stored configuration key in | limit id") ||
		!strings.Contains(err.Error(), configStoreKeyKind.Form) || !strings.Contains(err.Error(), fix) {
		t.Errorf("CanonicalLine(| limit id meta/../x) error = %v; want the kind's refusal with fix %q", err, fix)
	}
}

// verdictOf answers the verdict of a check's answer.
func verdictOf(_ string, verdict command.ValueVerdict, _ string) command.ValueVerdict {
	return verdict
}
