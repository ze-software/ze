// Design: docs/contributing/rfc-conformance-gates.md -- the priority tree and the exported requirement index
// Related: priority.go -- the scope these answer from
// Related: profile.go -- ParseProfiles, the bytes-level profile parser
//
// priority_export.go is the surface another le package reads the priority
// tree through: the requirement-id-to-stem index and the rendered priority
// trees. The index comes in two forms, one over parsed summaries, for a caller
// holding a committed revision's blobs, and one over a checkout directory.
package rfc

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// PriorityAnswer is the priority tree of one rendered input: the whole
// corpus, and every profile limited to its own members.
type PriorityAnswer struct {
	// Corpus is the unlimited tree: every graph node and every summary, the
	// nodes a release profile reaches first.
	Corpus *TreeReport
	// Profiles is one tree per profile file: the use cases by name, then the
	// technology aggregates by name.
	Profiles []*TreeReport
}

// PriorityOf answers the trees `./le rfc tree` prints, over an input the
// caller already rendered, so the site publishes exactly what the command
// counts and pays for no second reading of the tree.
func PriorityOf(in *RenderInput) (PriorityAnswer, error) {
	corpus, err := priorityCorpusOf(in)
	if err != nil {
		return PriorityAnswer{}, err
	}
	whole, err := corpus.tree("")
	if err != nil {
		return PriorityAnswer{}, err
	}
	answer := PriorityAnswer{Corpus: whole}
	names := append(sortedKeysOf(corpus.profiles.UseCases), sortedKeysOf(corpus.profiles.Aggregates)...)
	for _, name := range names {
		report, err := corpus.tree(name)
		if err != nil {
			return PriorityAnswer{}, err
		}
		answer.Profiles = append(answer.Profiles, report)
	}
	return answer, nil
}

// RequirementStems answers the summary stem of every requirement id the
// summaries list, from the summaries alone: no tag scan, no evidence. A
// stem such as `sflow-v5` is why the id's shape cannot answer it.
//
// summaries is each standards/rfc/short/<stem>.md text keyed by stem. A summary whose
// checklist does not parse is an error naming it: its ids would be missing,
// and a missing id reads as an unknown one. Each summary is parsed in the
// keyword register of the checkout under tree (KeywordRegisterOf).
func RequirementStems(tree string, summaries map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, stem := range sortedKeysOf(summaries) {
		register, err := KeywordRegisterOf(tree, stem)
		if err != nil {
			return nil, err
		}
		requirements, err := ParseSummaryText(summaries[stem], stem, summaryRel+"/"+stem+".md", register)
		if err != nil {
			return nil, err
		}
		for index := range requirements {
			out[requirements[index].RID] = stem
		}
	}
	return out, nil
}

// LoadRequirementStems answers every requirement id listed by every
// publisher's standards/<publisher>/short/*.md summary in tree, mapped to its
// summary stem (matching the population readRoadmapCorpus reads).
func LoadRequirementStems(tree string) (map[string]string, error) {
	paths, err := filepath.Glob(filepath.Join(tree, "standards", "*", "short", "*.md"))
	if err != nil {
		return nil, err
	}
	slices.Sort(paths)
	out := map[string]string{}
	seen := map[string]string{}
	for _, full := range paths {
		rel, err := filepath.Rel(tree, full)
		if err != nil {
			return nil, err
		}
		rel = filepath.ToSlash(rel)
		stem := strings.TrimSuffix(filepath.Base(full), ".md")
		if prev, dup := seen[stem]; dup {
			return nil, fmt.Errorf("duplicate summary stem %s in %s and %s", stem, prev, rel)
		}
		seen[stem] = rel
		text, err := readFile(full, rel)
		if err != nil {
			return nil, err
		}
		register, err := KeywordRegisterOf(tree, stem)
		if err != nil {
			return nil, err
		}
		requirements, err := ParseSummaryText(text, stem, rel, register)
		if err != nil {
			return nil, err
		}
		for index := range requirements {
			out[requirements[index].RID] = stem
		}
	}
	return out, nil
}
