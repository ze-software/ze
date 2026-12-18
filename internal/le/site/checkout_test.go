// Design: website/AI.md -- the derivations the real-checkout tests share
package site

import (
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/le/rfc"
	testhealth "github.com/ze-software/ze/internal/le/test/health"
)

// The real-checkout tests each ask the same questions of one unchanged tree:
// the RFC corpus, the test-health render and the RFC status page. Each answer
// takes minutes under the race detector and a whole build asks each one again,
// so one process derived the same answer up to seven times and the package
// outran its race-stage bound. They are derived once here and handed to every
// real-checkout test, the build included.
//
// Only the real checkout is shared. A fixture tree is written by its own test
// and may change between two of its reads, so every other root goes to the
// live derivation. Callers MUST NOT mutate what these return.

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
	publishedLedgerOfThisCheckout(t)
	collected := collectedRFCsOfThisCheckout(t)
	report := rfc.CheckReport{Enrolled: len(collected.Enrolled), Tags: len(collected.Tags)}
	return rfcComplianceFrom(&collected, checkoutLedgerSnapshot.input.States, &report)
}

// checkoutHealthRender is the test-health render of this checkout.
var checkoutHealthRender struct {
	once     sync.Once
	root     string
	rendered testhealth.Rendered
	err      error
}

// sharedTestHealth answers the shared render for the real checkout and a fresh
// one for any other root. Safe for concurrent use.
func sharedTestHealth(root string) (testhealth.Rendered, error) {
	checkoutHealthRender.once.Do(func() {
		checkoutHealthRender.root = root
		checkoutHealthRender.rendered, checkoutHealthRender.err = testhealth.Render(root)
	})
	if checkoutHealthRender.root != root {
		return testhealth.Render(root)
	}
	return checkoutHealthRender.rendered, checkoutHealthRender.err
}

// checkoutStatusPage is the RFC status page Markdown of this checkout.
var checkoutStatusPage struct {
	once sync.Once
	root string
	page string
	err  error
}

// sharedStatusPage answers the shared page for the real checkout and a fresh
// one for any other root. Safe for concurrent use.
func sharedStatusPage(root string) (string, error) {
	checkoutStatusPage.once.Do(func() {
		checkoutStatusPage.root = root
		checkoutStatusPage.page, checkoutStatusPage.err = rfc.StatusPage(root)
	})
	if checkoutStatusPage.root != root {
		return rfc.StatusPage(root)
	}
	return checkoutStatusPage.page, checkoutStatusPage.err
}

// shareCheckoutDerivations points the build's live seams at the shared
// derivations for the rest of one test: the RFC compliance counts beside a
// stated gate report, the test-health render, the RFC status page, and the RFC
// collection and requirement ledger the corpus tests already share
// (rfcdetail_test.go).
func shareCheckoutDerivations(t *testing.T) {
	t.Helper()
	root := repositoryRoot(t)
	previousCompliance, previousHealth := liveRFCCompliance, liveTestHealth
	previousCollection, previousLedger := liveRFCLedger, liveRequirementLedger
	previousStatus := liveDocSources[rfcStatusSource]
	previousRFCData := liveRFCData
	t.Cleanup(func() {
		liveRFCCompliance = previousCompliance
		liveTestHealth = previousHealth
		liveRFCLedger = previousCollection
		liveRequirementLedger = previousLedger
		liveDocSources[rfcStatusSource] = previousStatus
		liveRFCData = previousRFCData
	})
	liveRFCCompliance = func(tree string) (rfcCompliance, error) {
		if tree != root {
			return collectRFCCompliance(tree)
		}
		return complianceOfThisCheckout(t), nil
	}
	liveTestHealth = sharedTestHealth
	liveDocSources[rfcStatusSource] = sharedStatusPage
	liveRFCLedger = func(tree string) (rfc.Collected, error) {
		if tree != root {
			return rfc.Collect(tree)
		}
		return collectedRFCsOfThisCheckout(t), nil
	}
	liveRequirementLedger = func(tree string) (rfcLedger, error) {
		if tree != root {
			return collectRequirementLedger(tree)
		}
		return publishedLedgerOfThisCheckout(t), nil
	}
	// The RFC data reads the input the shared ledger snapshot derived, so a
	// build over this checkout walks the corpus once.
	liveRFCData = func(tree string) (rfcData, error) {
		if tree != root {
			return collectRFCData(tree)
		}
		publishedLedgerOfThisCheckout(t)
		return rfcDataOf(&checkoutLedgerSnapshot.input)
	}
}
