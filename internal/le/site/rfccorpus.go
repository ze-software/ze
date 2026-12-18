// Design: website/AI.md -- one build reads the RFC corpus once
// Related: rfcledger.go, rfcdata.go, facts.go, rfccompliance.go and health.go
// each publish a part of it.
package site

import (
	"slices"

	"github.com/ze-software/ze/internal/le/rfc"
)

// rfcCorpus is one reading of a checkout's RFC corpus: what rfc.Collect parsed,
// the render input derived from it, and the verified-record figures of every
// RFC. The input re-verifies every stored proof against the tree, so a build
// derives it once and the surfaces that state an RFC number read this answer.
//
// Read-only once built. The input holds a reader that keeps what it has read,
// so two goroutines MUST NOT render from one input at the same time.
type rfcCorpus struct {
	collected rfc.Collected
	input     rfc.RenderInput
	figures   map[string]rfc.StemFigures
}

// liveRFCCorpus reads the corpus of one checkout. It is a variable so the tests
// over this checkout can share one reading.
var liveRFCCorpus = collectRFCCorpus

// collectRFCCorpus reads and derives the whole corpus of one checkout.
func collectRFCCorpus(tree string) (*rfcCorpus, error) {
	collected, err := rfc.Collect(tree)
	if err != nil {
		return nil, err
	}
	// NewRenderInput fills the rollup fields of the rows it is given. It gets
	// its own rows, so collected stays what rfc.Collect answered.
	derived := collected
	derived.Requirements = slices.Clone(collected.Requirements)
	input, err := rfc.NewRenderInput(tree, derived, nil, nil)
	if err != nil {
		return nil, err
	}
	figures, err := rfc.StemFiguresOf(&input)
	if err != nil {
		return nil, err
	}
	return &rfcCorpus{collected: collected, input: input, figures: figures}, nil
}

// derived answers the collection with the rows the render input filled.
func (c *rfcCorpus) derived() rfc.Collected {
	collected := c.collected
	collected.Requirements = c.input.Requirements
	return collected
}
