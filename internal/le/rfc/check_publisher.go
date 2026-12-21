// Design: docs/contributing/rfc-conformance-gates.md -- contracts kept outside standards/rfc/
// Overview: check.go -- the control flow this answers one step of
// Related: priority_export.go -- LoadRequirementStems, the reader of every publisher's summaries
package rfc

import (
	"slices"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// splitPublisherTags sets apart the tags that name a requirement of a contract
// kept under standards/<publisher>/short/ and not under standards/rfc/short/.
//
// The check judges no row of such a contract yet, so its tag is neither an
// unknown id nor evidence for a judged row. judged holds every other tag, a tag
// no summary of any publisher lists included, which evaluate then refuses.
// publisher holds the ids set apart, sorted and each once, for the report to
// name: a tag the check did not judge is never dropped in silence.
//
// When the publishers' summaries cannot be read, every tag stays judged and the
// error says why, so an id is never accepted without a row that lists it.
func splitPublisherTags(tree string, requirements []Requirement, tags []Tag) (judged []Tag, publisher []string, err error) {
	known := make(map[string]bool, len(requirements))
	for i := range requirements {
		known[requirements[i].RID] = true
	}
	if !slices.ContainsFunc(tags, func(tag Tag) bool { return !known[tag.RID] }) {
		return tags, nil, nil
	}
	stems, err := LoadRequirementStems(tree)
	if err != nil {
		return tags, nil, err
	}
	judged = make([]Tag, 0, len(tags))
	for _, tag := range tags {
		if known[tag.RID] {
			judged = append(judged, tag)
			continue
		}
		if _, listed := stems[tag.RID]; listed {
			publisher = append(publisher, tag.RID)
			continue
		}
		judged = append(judged, tag)
	}
	slices.Sort(publisher)
	return judged, slices.Compact(publisher), nil
}

// writePublisherTags names the contracts' requirements whose tags the check
// did not judge.
func (r *CheckReport) writePublisherTags(tb *textbuf.Buffer) {
	if len(r.PublisherTags) == 0 {
		return
	}
	tb.Str("not judged: ").Int(int64(len(r.PublisherTags))).
		Str(" tagged requirement(s) of contracts kept outside standards/rfc/, whose rows this check does not read yet: ").
		Join(r.PublisherTags, ", ").Str(".\n")
}
