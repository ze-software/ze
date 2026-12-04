// Design: docs/architecture/core-design.md -- pure-data community membership types
// Related: config.go -- community-list config parsing
// Related: condition.go -- the community-match condition of a policy statement or match
//
// A community-match list is a pure-data set of community entries. The
// condition check (condition.go) reports whether the UPDATE's community
// attributes (standard, large, or extended) carry any entry in the list.
package filter_community_match

import (
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// communityType identifies which community attribute to check. It is an alias
// on the shared definition, not a second one.
type communityType = attribute.CommunityKind

const (
	communityStandard = attribute.CommunityStandard
	communityLarge    = attribute.CommunityLarge
	communityExtended = attribute.CommunityExtended
)

// communityEntry is one membership entry inside a community-match list.
type communityEntry struct {
	community string        // canonical community value
	ctype     communityType // which attribute to check
}

// communityList is a named pure-data set of community entries.
type communityList struct {
	name    string
	entries []communityEntry
}
