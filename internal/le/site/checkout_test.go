// Design: website/AI.md -- the derivations the real-checkout tests share
package site

import (
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/le/rfc"
	testhealth "github.com/ze-software/ze/internal/le/test/health"
)

// The real-checkout tests each ask the same questions of one unchanged tree:
// the RFC corpus, the requirement ledger, the test-health render and the RFC
// status page. Each answer takes minutes under the race detector, so they are
// derived once here, side by side, by the producers a build runs, and handed to
// every real-checkout test, the build included.
//
// Only the real checkout is shared. A fixture tree is written by its own test
// and may change between two of its reads, so every other root goes to the
// live derivation. Callers MUST NOT mutate what these return.

// checkoutDerived holds the shared answers for this process's one checkout, as
// repositoryRoot named it. Corpus consumers read its stems, requirements and
// nested evidence; none modifies them. Mutating fixtures use disclosureLedger,
// twoStemLedger or their own temporary tree and MUST NOT use it.
var checkoutDerived struct {
	once sync.Once

	corpus    *rfcCorpus
	corpusErr error
	ledger    rfcLedger
	ledgerErr error
	health    testhealth.Rendered
	healthErr error
	status    string
	statusErr error
}

// deriveCheckout fills checkoutDerived for root, which MUST be the checkout
// repositoryRoot answered. Safe for concurrent use.
func deriveCheckout(root string) {
	checkoutDerived.once.Do(func() {
		paths := Paths{Repository: root, rfcCorpus: sync.OnceValues(func() (*rfcCorpus, error) {
			return collectRFCCorpus(root)
		})}
		steps := []func(){
			func() {
				checkoutDerived.corpus, checkoutDerived.corpusErr = paths.readRFCCorpus()
				checkoutDerived.ledger, checkoutDerived.ledgerErr = collectRequirementLedger(paths)
			},
			func() { checkoutDerived.status, checkoutDerived.statusErr = rfc.StatusPage(root) },
			func() { checkoutDerived.health, checkoutDerived.healthErr = renderTestHealth(paths) },
		}
		if err := inParallel(len(steps), func(index int) error { steps[index](); return nil }); err != nil {
			checkoutDerived.corpusErr, checkoutDerived.ledgerErr = err, err
			checkoutDerived.healthErr, checkoutDerived.statusErr = err, err
		}
	})
}

// isCheckout reports whether root is the checkout repositoryRoot answered.
func isCheckout(root string) bool {
	return root != "" && root == checkoutArtifacts.root
}

// sharedRFCCorpus answers the shared corpus for the real checkout and a fresh
// one for any other root. Safe for concurrent use.
func sharedRFCCorpus(root string) (*rfcCorpus, error) {
	if !isCheckout(root) {
		return collectRFCCorpus(root)
	}
	deriveCheckout(root)
	return checkoutDerived.corpus, checkoutDerived.corpusErr
}

// sharedRequirementLedger answers the shared ledger for the real checkout and a
// fresh one for any other root. Safe for concurrent use.
func sharedRequirementLedger(paths Paths) (rfcLedger, error) {
	if !isCheckout(paths.Repository) {
		return collectRequirementLedger(paths)
	}
	deriveCheckout(paths.Repository)
	return checkoutDerived.ledger, checkoutDerived.ledgerErr
}

// sharedTestHealth answers the shared render for the real checkout and a fresh
// one for any other root. Safe for concurrent use.
func sharedTestHealth(paths Paths) (testhealth.Rendered, error) {
	if !isCheckout(paths.Repository) {
		return renderTestHealth(paths)
	}
	deriveCheckout(paths.Repository)
	return checkoutDerived.health, checkoutDerived.healthErr
}

// sharedStatusPage answers the shared page for the real checkout and a fresh
// one for any other root. Safe for concurrent use.
func sharedStatusPage(root string) (string, error) {
	if !isCheckout(root) {
		return rfc.StatusPage(root)
	}
	deriveCheckout(root)
	return checkoutDerived.status, checkoutDerived.statusErr
}

// corpusOfThisCheckout answers the shared corpus. The rows of its collected
// population are what rfc.Collect parsed, before the render input derived
// anything from them, so comparing them with the published ledger checks every
// row: neither side is reconstructed from the other's rendered fields.
func corpusOfThisCheckout(t *testing.T) *rfcCorpus {
	t.Helper()
	corpus, err := sharedRFCCorpus(repositoryRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	return corpus
}

// collectedRFCsOfThisCheckout answers the collected population of the shared
// corpus. Callers MUST NOT mutate its maps, slices or nested values.
func collectedRFCsOfThisCheckout(t *testing.T) rfc.Collected {
	t.Helper()
	return corpusOfThisCheckout(t).collected
}

// publishedLedgerOfThisCheckout answers the ledger a build publishes, derived
// by the production collector. Callers MUST NOT mutate it.
func publishedLedgerOfThisCheckout(t *testing.T) rfcLedger {
	t.Helper()
	ledger, err := sharedRequirementLedger(Paths{Repository: repositoryRoot(t)})
	if err != nil {
		t.Fatal(err)
	}
	return ledger
}

// complianceOfThisCheckout counts the shared corpus of this checkout through
// the production counter, beside a stated gate report. Safe for concurrent use.
//
// The gate itself is not run here. `rfc.Check` compiles every package that
// carries an RFC tag and had taken 13 minutes of this package's 20 when the
// race stage killed it. Its verdict on this checkout is the `rfc check`
// verification stage's, and TestTheGateSnapshotCarriesTheGatesOwnReport drives
// the gate through collectRFCCompliance over a tree small enough to run it.
func complianceOfThisCheckout(t *testing.T) rfcCompliance {
	t.Helper()
	corpus := corpusOfThisCheckout(t)
	report := rfc.CheckReport{Enrolled: len(corpus.collected.Enrolled), Tags: len(corpus.collected.Tags)}
	return rfcComplianceFrom(&corpus.collected, corpus.input.States, &report)
}

// shareCheckoutDerivations points the build's live seams at the shared
// derivations for the rest of one test: the RFC corpus, the requirement ledger,
// the test-health render, the RFC status page, and the RFC compliance counts
// beside a stated gate report. The RFC data and the stem figures need no seam:
// their producers read the shared corpus.
func shareCheckoutDerivations(t *testing.T) {
	t.Helper()
	root := repositoryRoot(t)
	previousCorpus, previousLedger := liveRFCCorpus, liveRequirementLedger
	previousCompliance, previousHealth := liveRFCCompliance, liveTestHealth
	previousStatus := liveDocSources[rfcStatusSource]
	t.Cleanup(func() {
		liveRFCCorpus, liveRequirementLedger = previousCorpus, previousLedger
		liveRFCCompliance, liveTestHealth = previousCompliance, previousHealth
		liveDocSources[rfcStatusSource] = previousStatus
	})
	liveRFCCorpus = sharedRFCCorpus
	liveRequirementLedger = sharedRequirementLedger
	liveTestHealth = sharedTestHealth
	liveDocSources[rfcStatusSource] = sharedStatusPage
	liveRFCCompliance = func(paths Paths) (rfcCompliance, error) {
		if paths.Repository != root {
			return collectRFCCompliance(paths)
		}
		return complianceOfThisCheckout(t), nil
	}
}
