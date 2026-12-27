// Design: docs/architecture/plugin/feature-gates.md -- naming a plugin the build left out
// Related: retired.go -- UnknownKeywordHint, the hint every other unknown keyword carries
// Related: optional_provider.go -- writeBuildTags, the fix-line wording this hint shares
// Related: parser.go -- parseBody and parseContainer, the brace parser's refusals
// Related: setparser.go -- unknownFieldHint, the set parser's refusal

package config

import (
	"strings"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// KeywordHint answers the text a parse error carries after an unknown keyword
// written under parent (nil at the top level). An explicitly retired keyword
// names its replacement. Otherwise, a keyword that a gated plugin's
// config root holds (registry.GatedConfigRootRequirements) or that a gated
// YANG module adds to another module's tree via augment
// (registry.GatedAddedNodeRequirements) is unknown only because this build was
// compiled without that feature, so the hint says so and names the missing
// build tags from the generated table every build compiles. That holds at the
// top level (`bgp`, `mrt`), at nested roots (`fib vpp`, `environment bmp`),
// and at added nodes inside list entries (`bgp peer <p> connection bfd`). Any
// other name is a keyword no build of ze knows, and gets UnknownKeywordHint:
// the closest valid keyword, or the keywords valid there.
//
// parent holds the schema keywords from the top level down, list keys left
// out, matching both the config-root and added-node tables; an unlisted name
// (such as a typo inside a list entry) never matches and names no tag. block
// is the schema node at that place, nil where no key is valid.
func KeywordHint(parent []string, name string, block ChildProvider) string {
	if hint := RetiredKeywordHint(name); hint != "" {
		return hint
	}
	var pathBuf strings.Builder
	for _, keyword := range parent {
		pathBuf.WriteString(keyword)
		pathBuf.WriteByte('/')
	}
	pathBuf.WriteString(name)
	schemaPath := pathBuf.String()
	requirements, gated := registry.GatedConfigRootRequirements(schemaPath)
	if !gated {
		requirements, gated = registry.GatedAddedNodeRequirements(schemaPath)
	}
	if !gated {
		return UnknownKeywordHint(name, block)
	}

	var b strings.Builder
	b.WriteString("\n  ")
	b.WriteString(name)
	b.WriteString(" is configured by a plugin this build of ze was compiled without, so the keyword is unknown here\n")
	b.WriteString("  fix: rebuild ze with ")
	for i, tags := range requirements {
		if i > 0 {
			b.WriteString(", or with ")
		}
		writeBuildTags(&b, tags)
	}
	b.WriteString(" added to its -tags list, or remove the ")
	b.WriteString(name)
	b.WriteString(" block from the config")

	return b.String()
}
