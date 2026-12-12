package cli

import (
	"bytes"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// TestStoreKeyKindAcceptsWhatTheStoreReads proves the value kind of `show data
// cat | limit key` accepts exactly the keys a store read accepts by form
// (AC-13: no narrowing, no widening).
//
// VALIDATES: a key holding a space, a key holding a tab, a key of 300 bytes, a
// key with a backslash and the support archive key are accepted, answered as
// typed; the empty key, ".", "..", a rooted key, a trailing /, an empty, . or
// .. part and invalid UTF-8 are refused as malformed.
// PREVENTS: the generic name kind's refusal of a space, a control character or
// more than 255 bytes, which made a stored key the handler read unreachable.
//
// Each row is also read through a memory store's ReadKey, the read catAnswer
// makes: an accepted row reads (or misses with fs.ErrNotExist), a refused row is
// refused before the store is reached.
func TestStoreKeyKindAcceptsWhatTheStoreReads(t *testing.T) {
	kind, registered := command.LookupValueKind(valueKindStoreKey)
	if !registered {
		t.Fatalf("value kind %q is not registered", valueKindStoreKey)
	}
	if _, verdict, _ := kind.Check(kind.Example); verdict != command.ValueAccepted {
		t.Fatalf("kind %q refuses its own example %q", kind.Name, kind.Example)
	}

	const spacedKey = "meta/my key"
	stored := []byte("spaced\n")
	store := storage.CreateMemory()
	t.Cleanup(func() { store.Close() }) //nolint:errcheck // test store
	if err := store.WriteKey(spacedKey, stored); err != nil {
		t.Fatal(err)
	}
	data, err := store.ReadKey(spacedKey)
	if err != nil || !bytes.Equal(data, stored) {
		t.Fatalf("store read of %q = %q, %v; want the stored bytes", spacedKey, data, err)
	}

	accepted := []string{
		"meta/instance/name",
		spacedKey,
		"meta/a\tb",
		strings.Repeat("k", 300),
		"meta/" + strings.Repeat("k", 300),
		`meta/a\b`,
		"support/archive/ze-support-router1-20261102-101500.tar.gz",
		"..x",
	}
	refused := []string{
		"",
		".",
		"..",
		"/meta/x",
		"meta/",
		"meta//x",
		"meta/./x",
		"meta/../x",
		"\xff",
	}
	for _, value := range accepted {
		canonical, verdict, _ := kind.Check(value)
		if verdict != command.ValueAccepted || canonical != value {
			t.Errorf("Check(%q) = %q, %v; want accepted as typed", value, canonical, verdict)
		}
		if _, err := store.ReadKey(value); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("store read of accepted %q refused by form: %v", value, err)
		}
	}
	for _, value := range refused {
		canonical, verdict, _ := kind.Check(value)
		if verdict != command.ValueMalformed || canonical != "" {
			t.Errorf("Check(%q) = %q, %v; want malformed", value, canonical, verdict)
		}
		if _, err := store.ReadKey(value); err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("store read of refused %q = %v; want a refusal of the key's form", value, err)
		}
	}
}

// TestShowDataCatJudgesTheKeyByItsKind proves the dispatcher judges the word
// typed after `show data cat`, and the value of `| limit key`, by the
// store-key kind.
//
// VALIDATES: a quoted key holding a space is rewritten into `| limit key`,
// quoted again, and the pipe form keeps it; a 300-byte key is rewritten the
// same way; a malformed key is refused with the kind's form sentence in the
// why, on the one-word spelling (the leftover-word refusal) and on the pipe
// (the kind's refusal), each fix the pipe form carrying the kind's example.
// PREVENTS: a stored key holding a space, or longer than 255 bytes, refused
// before the handler can read it.
func TestShowDataCatJudgesTheKeyByItsKind(t *testing.T) {
	const spacedPipe = `show data cat | limit key "meta/my key"`
	for _, line := range []string{`show data cat "meta/my key"`, spacedPipe} {
		got, err := command.CanonicalLine(line)
		if err != nil || got != spacedPipe {
			t.Errorf("CanonicalLine(%q) = %q, %v; want %q", line, got, err, spacedPipe)
		}
	}

	long := "meta/" + strings.Repeat("k", 300)
	if got, err := command.CanonicalLine(cmdShowDataCat + " " + long); err != nil ||
		got != cmdShowDataCat+" | "+pipeOpLimit+" "+keywordKey+" "+long {
		t.Errorf("CanonicalLine(show data cat <300-byte key>) = %q, %v; want the pipe form", got, err)
	}

	// Both refusals carry the same pasteable fix: the pipe form holding the
	// kind's example key, never a `<key>` placeholder the operator must edit.
	fix := cmdShowDataCat + " | " + pipeOpLimit + " " + keywordKey + " " + storeKeyKind.Example
	_, err := command.CanonicalLine("show data cat .")
	if err == nil {
		t.Fatal("CanonicalLine(show data cat .) accepted a malformed key")
	}
	if !strings.Contains(err.Error(), storeKeyKind.Form) || !strings.Contains(err.Error(), fix) {
		t.Errorf("CanonicalLine(show data cat .) error = %v; want the kind's form and fix %q", err, fix)
	}

	_, err = command.CanonicalLine("show data cat | limit key meta/../x")
	if err == nil {
		t.Fatal("CanonicalLine(| limit key meta/../x) accepted a malformed key")
	}
	if !strings.Contains(err.Error(), "invalid storage key in | limit key") ||
		!strings.Contains(err.Error(), storeKeyKind.Form) || !strings.Contains(err.Error(), fix) {
		t.Errorf("CanonicalLine(| limit key meta/../x) error = %v; want the kind's refusal with fix %q", err, fix)
	}
}
