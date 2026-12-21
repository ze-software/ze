// Design: docs/contributing/rfc-conformance-gates.md -- the artifacts: a contract that is not an RFC, its source rows and where its text is fetched from
// Related: implemented.go -- IsRFC, IsDraft, IsContract, the classification read here
// Related: meta.go -- the Meta cells checkContractSource judges, and summaryMetas, which calls it
package rfc

import (
	"io/fs"
	"net/url"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// checkContractSource refuses a contract summary (IsContract) whose Meta table
// does not say where its text comes from: an absolute http or https
// `Authoritative URL` and a `Source revision`. `Source capture` is read and
// owed by nothing. An RFC's text is fetched from the RFC Editor and a draft's
// from the datatracker on the stem alone, so neither owes the rows. A
// contract's publisher, URL and revision are written nowhere but its summary,
// and without them nobody can check standards/rfc/full/<stem>.txt against its upstream,
// or take it again at a new revision. A `Source sections` cell is judged
// here for every stem (sourceReadingFrom), so a value no reader can cut by is
// refused where the summary is read.
func checkContractSource(stem string, meta *Meta, where string) error {
	if _, err := sourceReadingFrom(stem, meta.SourceSections, where); err != nil {
		return err
	}
	if !IsContract(stem) {
		return nil
	}
	if meta.Enrolment == dispositionSourceRestricted {
		return nil
	}
	if problem, refused := authoritativeURLProblem(meta.AuthoritativeURL); refused {
		var tb textbuf.Buffer
		return parseErr(tb.Str(where).Str(": contract `").Str(stem).Str("` ").Str(problem).
			Str(", so nobody can tell where ").Str(fullRel).Byte('/').Str(stem).
			Str(".txt was taken from or check it against its upstream. Add the row `| ").
			Str(metaAuthoritativeURL).Str(" | https://<the publisher's own copy> |`").
			Str(sourceRevisionClause(meta.SourceRevision)))
	}
	if absentCell(meta.SourceRevision) {
		var tb textbuf.Buffer
		return parseErr(tb.Str(where).Str(": contract `").Str(stem).Str("` names no `").Str(metaSourceRevision).
			Str("`, so nobody can tell which revision of ").Str(meta.AuthoritativeURL).Str(" ").Str(fullRel).
			Byte('/').Str(stem).Str(".txt holds. Add the row `| ").Str(metaSourceRevision).
			Str(" | <the version, date or commit the capture holds> |`"))
	}
	return nil
}

// sourceSectionsNumbered is the one value of a `Source sections` cell.
const sourceSectionsNumbered = "numbered"

// sourceReadingOf answers how stem's source text is cut into sections, the
// one decision sectionBodies is handed by every reader of the text: an RFC
// and a draft at their numbered headings, a contract as one section unless
// its summary's Meta table declares `Source sections` numbered. A contract
// with no summary declares nothing, so it is one section. A summary that
// cannot be read, a Meta table that does not parse, or a value
// sourceReadingFrom refuses is an error, never a reading.
func sourceReadingOf(tree, stem string) (headingReading, error) {
	return sourceReadingOver(treeLeaves(tree), stem)
}

// sourceReadingOver is sourceReadingOf over any tree a LeavesReader reads.
func sourceReadingOver(leaves LeavesReader, stem string) (headingReading, error) {
	if !IsContract(stem) {
		return readingNumbered, nil
	}
	rel := summaryRelOf(stem)
	text, held, err := leaves(rel)
	if err != nil {
		var tb textbuf.Buffer
		return readingUnspecified, parseErr(tb.Str(rel).Str(": cannot read the `").Str(metaSourceSections).
			Str("` row that decides how ").Str(fullRel).Byte('/').Str(stem).Str(".txt is cut into sections: ").Err(err))
	}
	// refuse-by-default: guards inventoryInputs -- a contract with no summary declares no sections, so its text is one section
	if !held {
		return readingWhole, nil
	}
	rows, err := metaRows(text, rel)
	if err != nil {
		return readingUnspecified, err
	}
	value := ""
	for _, row := range rows {
		if row.Label == metaSourceSections {
			value = row.Value
		}
	}
	return sourceReadingFrom(stem, value, rel)
}

// sourceReadingFrom answers the reading a `Source sections` cell gives stem.
// An RFC and a draft carry no such cell and are cut at their numbered
// headings. A contract with none is one section, and one whose cell says
// `numbered` is cut as an RFC is, for a contract whose text numbers its
// sections the RFC way (sFlow v5). The cell on an RFC or a draft, and any
// other value, is refused: `none` too, because an absent row says it.
func sourceReadingFrom(stem, value, where string) (headingReading, error) {
	var tb textbuf.Buffer
	if !IsContract(stem) {
		if absentCell(value) {
			return readingNumbered, nil
		}
		return readingUnspecified, parseErr(tb.Str(where).Str(": `").Str(stem).Str("` carries a `").
			Str(metaSourceSections).Str("` row, which only a contract takes: an RFC's and a draft's text is ").
			Str("always cut at its numbered headings. Remove the row"))
	}
	if absentCell(value) {
		return readingWhole, nil
	}
	if value == sourceSectionsNumbered {
		return readingNumbered, nil
	}
	return readingUnspecified, parseErr(tb.Str(where).Str(": contract `").Str(stem).Str("` names `").
		Str(metaSourceSections).Str("` ").Str(pyRepr(value)).Str(", which no reader can cut its text by. Write `| ").
		Str(metaSourceSections).Str(" | ").Str(sourceSectionsNumbered).
		Str(" |` when the text numbers its sections as an RFC does, or remove the row to read it as one section"))
}

// sourceRevisionClause answers the second fix of a contract refusal: the
// `Source revision` row it also lacks, or nothing when it carries one.
func sourceRevisionClause(revision string) string {
	if !absentCell(revision) {
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str(" and the row `| ").Str(metaSourceRevision).
		Str(" | <the version, date or commit the capture holds> |`, which is missing too").String()
}

// authoritativeURLProblem answers what is wrong with an `Authoritative URL`
// cell, and true, or "" and false when it is an absolute http or https URL.
func authoritativeURLProblem(value string) (string, bool) {
	var tb textbuf.Buffer
	if absentCell(value) {
		return tb.Str("names no `").Str(metaAuthoritativeURL).Str("`").String(), true
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return tb.Str("names `").Str(metaAuthoritativeURL).Str("` ").Str(pyRepr(value)).
			Str(", which is not a URL (").Err(err).Str(")").String(), true
	}
	if parsed.Host == "" {
		return tb.Str("names `").Str(metaAuthoritativeURL).Str("` ").Str(pyRepr(value)).
			Str(", which is not an absolute URL").String(), true
	}
	switch parsed.Scheme {
	case "https", "http":
		return "", false
	}
	return tb.Str("names `").Str(metaAuthoritativeURL).Str("` ").Str(pyRepr(value)).
		Str(", whose scheme is not http or https").String(), true
}

// absentCell answers whether a Meta cell says nothing: absent, empty, or the
// `-` a summary writes for none.
func absentCell(value string) bool {
	switch value {
	case "", supportNone:
		return true
	}
	return false
}

// sourceTextHomes names the paths stem's source text is read from
// (SourcePath) for a refusal: standards/rfc/full/<stem>.txt or standards/rfc/drafts/<stem>.txt
// for an RFC or a draft, and standards/rfc/full/<stem>.txt alone for a contract, which
// is never a draft.
func sourceTextHomes(stem string) string {
	var tb textbuf.Buffer
	tb.Str(fullRel).Byte('/').Str(stem).Str(".txt")
	if IsContract(stem) {
		return tb.String()
	}
	return tb.Str(" or ").Str(draftsRel).Byte('/').Str(stem).Str(".txt").String()
}

// sourceFetchAdvice answers how to bring stem's missing source text into the
// checkout, as a clause opening in lower case that a refusal appends: an RFC
// from the RFC Editor, a draft from the datatracker, and a contract from the
// `Authoritative URL` its own summary names, since nothing else knows where a
// contract is published. A contract whose summary cannot be read, or names no
// URL, is told to add the row first.
func sourceFetchAdvice(tree, stem string) string {
	return sourceFetchAdviceOver(treeLeaves(tree), stem)
}

// sourceFetchAdviceOver is sourceFetchAdvice over any tree a LeavesReader reads.
func sourceFetchAdviceOver(leaves LeavesReader, stem string) string {
	var tb textbuf.Buffer
	if IsRFC(stem) {
		return tb.Str("fetch it with `curl -o ").Str(fullRel).Byte('/').Str(stem).
			Str(".txt https://www.rfc-editor.org/rfc/").Str(stem).Str(".txt`").String()
	}
	if IsDraft(stem) {
		return tb.Str("fetch it from the IETF datatracker archive to ").Str(draftsRel).Byte('/').
			Str(stem).Str(".txt").String()
	}
	rel := summaryRelOf(stem)
	text, held, err := leaves(rel)
	if err == nil && !held {
		err = fs.ErrNotExist
	}
	if err != nil {
		return tb.Str("its summary cannot be read for the `").Str(metaAuthoritativeURL).Str("` it is published at (").
			Err(err).Str("): write ").Str(rel).Str(" with that Meta row, then capture the document from that URL to ").
			Str(fullRel).Byte('/').Str(stem).Str(".txt").String()
	}
	meta, err := ParseMeta(text, stem, rel)
	if err != nil {
		return tb.Str("its summary's Meta table cannot be read for the `").Str(metaAuthoritativeURL).
			Str("` it is published at (").Err(err).Str("): fix ").Str(rel).
			Str(", then capture the document from that URL to ").Str(fullRel).Byte('/').Str(stem).Str(".txt").String()
	}
	if _, refused := authoritativeURLProblem(meta.AuthoritativeURL); refused {
		return tb.Str("add the `").Str(metaAuthoritativeURL).Str("` row to the Meta table of ").Str(rel).
			Str(", then capture the document from that URL to ").Str(fullRel).Byte('/').Str(stem).Str(".txt").String()
	}
	return tb.Str("capture it from ").Str(meta.AuthoritativeURL).Str(", at the summary's `").Str(metaSourceRevision).
		Str("`, to ").Str(fullRel).Byte('/').Str(stem).Str(".txt, verbatim or by the command its `").
		Str(metaSourceCapture).Str("` names").String()
}
