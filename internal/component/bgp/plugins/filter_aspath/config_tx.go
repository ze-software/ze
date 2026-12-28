// Design: docs/architecture/core-design.md -- AS-path regex filter plugin

package filter_aspath

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// installedAsPathLists holds the latest compiled definitions accepted by
// installAsPathLists for in-package reload conformance observation.
var installedAsPathLists atomic.Pointer[map[string]*aspathList]

// parseAsPathSections is the shared config parser for Stage 2 configure,
// live reload verify, and offline InProcessConfigVerifier.
var parseAsPathSections = policy.SectionParser("filter-aspath", errFilterAspathInvalidBgpConfigJson, parseAsPathLists)

// newAsPathConfigTx is the filter's side of the config transaction: the as-path-list definitions
// are its config. Nothing reads an installed set: chains judge a definition
// through compiled conditions read from the policy tree (condition.go). What
// the transaction keeps is the verify: a candidate the parser refuses is
// refused before any plugin applies it.
func newAsPathConfigTx() *sdk.ConfigTx[map[string]*aspathList] {
	return sdk.NewConfigTx(map[string]*aspathList(nil), parseAsPathSections, installAsPathLists)
}

// verifyAsPathConfig is the side-effect-free in-process config verifier run by
// `ze config validate` and commit verification, sharing the exact parser used
// during Stage 2 configure and reload verify.
func verifyAsPathConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseAsPathSections(sections)
	return err
}

// installAsPathLists records what an install accepted.
func installAsPathLists(defs map[string]*aspathList) error {
	installedAsPathLists.Store(&defs)
	logger().Debug("configured", "as-path-lists", len(defs))
	return nil
}
