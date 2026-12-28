// Design: docs/architecture/core-design.md -- prefix-list filter plugin

package filter_prefix

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// installedPrefixLists holds the latest compiled prefix lists accepted by
// installPrefixLists for in-package reload conformance observation.
var installedPrefixLists atomic.Pointer[map[string]*prefixList]

// parsePrefixSections is the shared config parser for Stage 2 configure,
// live reload verify, and offline InProcessConfigVerifier.
var parsePrefixSections = policy.SectionParser("filter-prefix", errFilterPrefixInvalidBgpConfigJson, parsePrefixLists)

// newPrefixConfigTx is the filter's side of the config transaction: the prefix-list definitions
// are its config. Nothing reads an installed set: chains judge a definition
// through compiled conditions read from the policy tree (condition.go). What
// the transaction keeps is the verify: a candidate the parser refuses is
// refused before any plugin applies it.
func newPrefixConfigTx() *sdk.ConfigTx[map[string]*prefixList] {
	return sdk.NewConfigTx(map[string]*prefixList(nil), parsePrefixSections, installPrefixLists)
}

// verifyPrefixConfig is the side-effect-free in-process config verifier run by
// `ze config validate` and commit verification, sharing the exact parser used
// during Stage 2 configure and reload verify.
func verifyPrefixConfig(sections []sdk.ConfigSection) error {
	_, _, err := parsePrefixSections(sections)
	return err
}

// installPrefixLists records what an install accepted.
func installPrefixLists(defs map[string]*prefixList) error {
	installedPrefixLists.Store(&defs)
	logger().Debug("configured", "prefix-lists", len(defs))
	return nil
}
