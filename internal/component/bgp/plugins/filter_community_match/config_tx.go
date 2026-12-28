// Design: docs/architecture/core-design.md -- community match filter plugin

package filter_community_match

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// installedCommunityLists holds the latest canonical community lists accepted
// by installCommunityLists for in-package reload conformance observation.
var installedCommunityLists atomic.Pointer[map[string]*communityList]

// parseCommunityMatchSections is the shared config parser for Stage 2
// configure, live reload verify, and offline InProcessConfigVerifier.
var parseCommunityMatchSections = policy.SectionParser("filter-community-match", errFilterCommunityMatchInvalidBgpConfig, parseCommunityLists)

// newCommunityMatchConfigTx is the filter's side of the config transaction:
// the community-match definitions are its config. Nothing reads an installed
// set: chains judge a definition through compiled conditions read from the
// policy tree (condition.go). What the transaction keeps is the verify: a
// candidate the parser refuses is refused before any plugin applies it.
func newCommunityMatchConfigTx() *sdk.ConfigTx[map[string]*communityList] {
	return sdk.NewConfigTx(map[string]*communityList(nil), parseCommunityMatchSections, installCommunityLists)
}

// verifyCommunityMatchConfig is the side-effect-free in-process config
// verifier run by `ze config validate` and commit verification, sharing the
// exact parser used during Stage 2 configure and reload verify.
func verifyCommunityMatchConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseCommunityMatchSections(sections)
	return err
}

// installCommunityLists records what an install accepted.
func installCommunityLists(defs map[string]*communityList) error {
	installedCommunityLists.Store(&defs)
	logger().Debug("configured", "community-lists", len(defs))
	return nil
}
