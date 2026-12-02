// Design: docs/contributing/spec-workflow.md -- the roadmap Profiles column.
// Related: register.go -- registers readRoadmapCorpus with the roadmap.
// Related: profile.go -- ParseProfiles, the profile parser it reads through.
// Related: meta.go -- ParseMeta, whose two use-case rows declare membership.
// Related: summary.go -- ParseSummaryText, which parses each summary's checklist.
// Related: priority.go -- useCaseScopes, the declared tiers requiredMembers reads.

package rfc

import (
	"fmt"
	"path"
	"strings"

	"github.com/ze-software/ze/internal/le/rfc/graph"
	"github.com/ze-software/ze/internal/le/spec/roadmap"
)

// readRoadmapCorpus builds the roadmap's Corpus from one revision's corpus
// files, keyed by path, with the same parsers the checkout readers use:
// ParseSummaryText and ParseMeta over the summaries under
// standards/<publisher>/short/, ParseProfiles over the profiles under
// standards/rfc/profiles/, and requiredMembers over both. No full text is
// read: membership is what each summary declares, never what a citation
// reaches. A summary or a profile that does not parse, and a use-case row
// naming no use case, is an error naming it, because a missing declaration
// silently shrinks a profile. Each summary is parsed in its document's keyword
// register, read from the checkout at root (KeywordRegisterOf): the register
// is a fact of the RFC text and its extraction sign-off, neither of which the
// revision's files hold.
func readRoadmapCorpus(root string, files map[string]string) (roadmap.Corpus, error) {
	summaries := map[string]string{}
	summaryPaths := map[string]string{}
	profileFiles := map[string]string{}
	corpus := roadmap.Corpus{SummaryStems: map[string]bool{}, ProfilesOf: map[string][]string{}}
	for _, rel := range sortedKeysOf(files) {
		body := files[rel]
		dir, name := path.Split(rel)
		stem, isMD := strings.CutSuffix(name, ".md")
		switch {
		case isMD && stem != "" && isStandardsSummary(rel):
			if prev, dup := summaryPaths[stem]; dup {
				return roadmap.Corpus{}, fmt.Errorf("duplicate summary stem %s in %s and %s", stem, prev, rel)
			}
			summaries[stem] = body
			summaryPaths[stem] = rel
			corpus.SummaryStems[stem] = true
		case isMD && stem != "" && dir == "standards/rfc/profiles/":
			profileFiles[stem] = body
		default:
			return roadmap.Corpus{}, fmt.Errorf("%s is outside standards/<publisher>/short/ and standards/rfc/profiles/, which the roadmap reads", rel)
		}
	}
	requirementStems := map[string]string{}
	for _, stem := range sortedKeysOf(summaries) {
		register, err := KeywordRegisterOf(root, stem)
		if err != nil {
			return roadmap.Corpus{}, err
		}
		requirements, err := ParseSummaryText(summaries[stem], stem, summaryPaths[stem], register)
		if err != nil {
			return roadmap.Corpus{}, err
		}
		for index := range requirements {
			requirementStems[requirements[index].RID] = stem
		}
	}
	corpus.RequirementStems = requirementStems
	profiles, problems := ParseProfiles(profileFiles)
	if len(problems) != 0 {
		return roadmap.Corpus{}, fmt.Errorf("a profile under standards/rfc/profiles/ did not parse, so its members are unknown: %s", strings.Join(problems, "; "))
	}
	metas := make(map[string]Meta, len(summaries))
	for _, stem := range sortedKeysOf(summaries) {
		rel := summaryPaths[stem]
		meta, err := ParseMeta(summaries[stem], stem, rel)
		if err != nil {
			return roadmap.Corpus{}, err
		}
		if err := checkUseCases(stem, &meta, profiles, rel); err != nil {
			return roadmap.Corpus{}, err
		}
		metas[stem] = meta
	}
	members := requiredMembers(profiles, metas)
	corpus.ProfileCount = len(members)
	for profile, stems := range members {
		for _, stem := range stems {
			corpus.ProfilesOf[stem] = append(corpus.ProfilesOf[stem], profile)
		}
	}
	return corpus, nil
}

// isStandardsSummary answers whether rel has the four-segment shape
// standards/<publisher>/short/<stem>.md with a non-empty publisher and stem.
func isStandardsSummary(rel string) bool {
	parts := strings.Split(rel, "/")
	if len(parts) != 4 {
		return false
	}
	if parts[0] != "standards" {
		return false
	}
	if parts[1] == "" {
		return false
	}
	if parts[2] != "short" {
		return false
	}
	stem, isMD := strings.CutSuffix(parts[3], ".md")
	if !isMD {
		return false
	}
	return stem != ""
}

// requiredMembers answers each use-case profile's required members, sorted,
// keyed by profile name: the summaries whose `Use cases` row names it. The
// roadmap column answers which release work a spec serves, and an optional
// listing places nothing in a profile, so the optional tier is not answered.
// The members are the scope `./le rfc tree profile <name>` renders, so the two
// cannot disagree. No edge of the dependency graph is read: a citation adds no
// member.
func requiredMembers(profiles Profiles, metas map[string]Meta) map[string][]string {
	corpus := newPriorityCorpus(graph.Build(nil), profiles, metas, nil, nil, nil, figureEvidence{})
	out := map[string][]string{}
	for _, scope := range corpus.useCaseScopes(false) {
		out[scope.name] = sortedSet(scope.members)
	}
	return out
}
