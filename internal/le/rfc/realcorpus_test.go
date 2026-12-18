// Design: docs/contributing/rfc-conformance-gates.md -- one load of this checkout's corpus per test binary.

package rfc

import (
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// realCollection is THIS checkout's corpus, collected once per test binary. The
// checkout does not change during a run, and every collection parses each
// summary and scans each test file again for the same answer. Nothing may
// change what it holds: realCorpus hands a test its own copy.
var realCollection = sync.OnceValues(func() (*Collected, error) {
	root, err := lepath.Root()
	if err != nil {
		return nil, fmt.Errorf("resolve checkout: %w", err)
	}
	collected, err := Collect(root)
	if err != nil {
		return nil, fmt.Errorf("collect the corpus: %w", err)
	}
	return &collected, nil
})

// realCorpus answers realCollection as Collect returned it, with a requirement
// slice and a Meta map of the caller's own. A test may append rows, replace a
// row's fields and add a Meta without another test seeing it. It MUST NOT write
// through a row's Annotation, or change the tags: those are shared.
func realCorpus(t *testing.T) Collected {
	t.Helper()
	collected, err := realCollection()
	if err != nil {
		t.Fatal(err)
	}
	return copyCollected(collected)
}

// copyCollected answers collected with its own requirement slice and Meta map,
// the two parts NewRenderInput, evaluate and the corpus tests write to.
func copyCollected(collected *Collected) Collected {
	own := *collected
	own.Requirements = slices.Clone(collected.Requirements)
	own.Metas = maps.Clone(collected.Metas)
	return own
}

// realRenderInput is the render input of realCollection, assembled once per
// test binary by NewRenderInput, the assembly the published pages and
// `./le rfc tree` share. It verifies every discrimination record against the
// tree, which takes over a minute under -race, so the ledger and the priority
// corpus read this one.
var realRenderInput = sync.OnceValues(func() (*RenderInput, error) {
	root, err := lepath.Root()
	if err != nil {
		return nil, fmt.Errorf("resolve checkout: %w", err)
	}
	collected, err := realCollection()
	if err != nil {
		return nil, err
	}
	in, err := NewRenderInput(root, copyCollected(collected), nil, nil)
	if err != nil {
		return nil, fmt.Errorf("assemble the render input: %w", err)
	}
	return &in, nil
})

// TestRealCorpusCopiesAreIndependent checks that a test changing the corpus it
// was handed changes neither the shared collection nor the next test's copy.
//
// VALIDATES: the isolation each test had when it collected the corpus itself.
// PREVENTS: one corpus test's synthetic row, derived state or Meta reaching
// another through the shared load.
func TestRealCorpusCopiesAreIndependent(t *testing.T) {
	const fixtureStem = "rfc999998"
	changed := realCorpus(t)
	if len(changed.Requirements) == 0 {
		t.Fatal("this checkout holds no requirement, so the copy proves nothing")
	}
	before, rows := changed.Requirements[0].RID, len(changed.Requirements)
	changed.Requirements[0].RID = "RFC999998-1-1"
	changed.Requirements[0].Derived = RollupMet
	changed.Requirements = append(changed.Requirements, Requirement{RFC: fixtureStem})
	changed.Metas[fixtureStem] = Meta{}

	next := realCorpus(t)
	if got := next.Requirements[0].RID; got != before {
		t.Errorf("the first row reads %q in the next copy, want %q", got, before)
	}
	if got := next.Requirements[0].Derived; got != RollupNone {
		t.Errorf("the first row carries the derived state %v in the next copy, want none", got)
	}
	if len(next.Requirements) != rows {
		t.Errorf("the next copy holds %d rows, want %d", len(next.Requirements), rows)
	}
	if _, held := next.Metas[fixtureStem]; held {
		t.Errorf("the next copy holds the Meta of %s, which one test added to its own", fixtureStem)
	}
}
