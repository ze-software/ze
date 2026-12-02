// Design: docs/contributing/rfc-conformance-gates.md -- the section counts of the RFCs Ze implements, the one
// answer the site home page and /quality/health/ state
// Related: sectioncounts.go holds the per-RFC section split this sums;
// meta.go holds the enrolment, implementation kind and public row that
// decide which RFCs are counted at all.
// Related: contract.go -- checkContractSource and sourceFetchAdvice, which read the class IsContract answers
package rfc

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// DraftSections holds the separate conformance section counts for the
// implemented documents that are not RFCs: Internet-Drafts (`draft-*`) and
// contracts (IsContract). Neither is an RFC, so both are kept out of RFC
// conformance figures and release targets; a draft until it is published as
// an RFC, a contract always. Drafts counts the documents of both classes.
type DraftSections struct {
	Sections      Sections
	NotWalked     int
	Drafts        int
	Inspected     int
	MustInspected int
}

// ProvenPercent renders the proven MUST rows of implemented Internet-Drafts
// over the MUST rows those drafts owe, to one decimal place without its sign.
func (d *DraftSections) ProvenPercent() (string, error) {
	if d.Sections.Must.Kept == 0 {
		return "", errors.New("no walked, enrolled Internet-Draft or contract declares a kept MUST row, " +
			"so the draft and contract proven percentage would divide by zero")
	}
	var tb textbuf.Buffer
	return tb.Float(100*float64(d.Sections.Must.Proven())/float64(d.Sections.Must.Kept), 1).String(), nil
}

// ProvenBuiltPercent renders the proven MUST rows of implemented
// Internet-Drafts over only the MUST rows of what Ze builds for those drafts,
// to one decimal place without its sign.
func (d *DraftSections) ProvenBuiltPercent() (string, error) {
	built := d.Sections.Must.Built()
	if built == 0 {
		return "", errors.New("no walked, enrolled Internet-Draft or contract declares a built MUST row, " +
			"so the draft and contract proven-built percentage would divide by zero")
	}
	var tb textbuf.Buffer
	return tb.Float(100*float64(d.Sections.Must.Proven())/float64(built), 1).String(), nil
}

// ImplementedSections is the section counts of the RFCs Ze implements, with
// the wider population they are drawn from and the separate counts of the
// Internet-Drafts and contracts beside them.
//
// Every count carries its denominator (owner directive, 2026-09-01): a reader
// gets the proven rows (Ze proven and OS verified) of the MUST rows Ze and the
// OS owe, and Inspected RFCs with
// MustInspected MUST rows for everything the ledger has judged. Internet-Drafts
// (`draft-*`) and contracts (IsContract) are counted separately in Drafts
// rather than mixed into RFC conformance figures.
type ImplementedSections struct {
	// Sections sums SectionsOf over the walked published RFCs (IsRFC) Ze implements. An
	// unwalked RFC's rows are out of it: its list is unbounded, so a section
	// holding it would measure the list, not the software
	// (ai/rules/rfc-conformance.md).
	Sections Sections
	// NotWalked is how many of the published RFCs (IsRFC) Ze implements carry no valid
	// extraction sign-off. They add nothing to Sections, exactly as a profile
	// rollup sums its walked members and states how many are not walked.
	// Every surface that prints the sections prints this count beside them.
	NotWalked int
	// RFCs is how many enrolled published RFCs (IsRFC) Ze implements, and Inspected is
	// how many published RFCs (IsRFC) it has enrolled at all. MustInspected is the MUST
	// row count across that wider published-RFC set, walked or not.
	RFCs          int
	Inspected     int
	MustInspected int
	// Drafts holds the separate section counts for every enrolled summary
	// that is not an RFC, Internet-Drafts (`draft-*`) and contracts
	// (IsContract), kept out of RFC conformance figures and release targets.
	Drafts DraftSections
}

// ProvenPercent renders the proven MUST rows (Sections.Must.Proven: Ze proven
// plus OS verified) over the MUST rows Ze and the OS owe (Sections.Must.Kept),
// to one decimal place, without its sign.
//
// A row not owed (not applicable, declined, OS blocked) is in neither side:
// it does not bind Ze, so it is no part of what Ze could prove. A row the OS
// performs is owed by the stack, so it is always in the denominator, and it is
// in the numerator once its record proves it (OS verified): a requirement the
// OS meets counts as done once its test proves it (owner, 2026-11-13). An OS
// testing gap, which covers a row on the no-break or kernel-producer escape,
// stays out of the numerator.
//
// It carries no guard for an empty population because ImplementedSectionsOf
// refuses to answer with one, so a caller cannot hold one whose Kept is zero.
func (s *ImplementedSections) ProvenPercent() string {
	var tb textbuf.Buffer
	return tb.Float(100*float64(s.Sections.Must.Proven())/float64(s.Sections.Must.Kept), 1).String()
}

// ProvenBuiltPercent renders the same proven MUST rows as ProvenPercent over
// only the MUST rows of what Ze builds (Sections.Must.Built: Kept less the not
// built rows), to one decimal place, without its sign.
//
// A not built row is one the summary or the audit says Ze does not meet
// because that part of the RFC is not built yet. It needs no test until the
// part is built, so this share shows how well the features Ze ships are
// tested, while ProvenPercent counts every MUST row Ze and the OS will owe
// (owner, 2026-11-23). A not built row is never proven, so the numerator is
// the same on both figures and only the denominator differs.
//
// It refuses when every owed row is not built: ImplementedSectionsOf only
// guarantees that Kept is not zero, and a share of no built row would divide
// by zero.
func (s *ImplementedSections) ProvenBuiltPercent() (string, error) {
	built := s.Sections.Must.Built()
	if built == 0 {
		return "", errors.New("every MUST row Ze or the OS owes in the walked RFCs Ze implements is not built, " +
			"so the proven share of what Ze builds would divide by zero: check the `not built` rows of " +
			"standards/rfc/short/*.md and their test reviews, then re-run `./le rfc check`")
	}
	var tb textbuf.Buffer
	return tb.Float(100*float64(s.Sections.Must.Proven())/float64(built), 1).String(), nil
}

// ImplementedSectionsOf sums the section counts over the RFCs Ze implements,
// from the per-RFC figures StemFiguresOf answers, keeping every summary that
// is not an RFC (IsRFC), Internet-Drafts and contracts, separate in Drafts.
//
// What leaves the RFC population is a whole document Implements says Ze does
// not implement, a document that is not an RFC (counted separately in
// Drafts), and an
// unwalked RFC, counted in NotWalked instead. A document must be enrolled to
// count either way, so obligations no gate checks never reach a published count.
func ImplementedSectionsOf(metas map[string]Meta, figures map[string]StemFigures) (ImplementedSections, error) {
	var out ImplementedSections
	for stem := range metas {
		meta := metas[stem]
		if !meta.Enrolled() {
			continue
		}
		one, held := figures[stem]
		if !held {
			var tb textbuf.Buffer
			return ImplementedSections{}, errors.New(tb.Str("standards/rfc/short/").Str(stem).
				Str(".md is enrolled but has no figure, so the published section counts would omit it: " +
					"answer the figures with rfc.StemFiguresOf over the same corpus as the Meta tables").String())
		}
		if !IsRFC(stem) {
			if err := addDraftSection(&out.Drafts, stem, &meta, &one); err != nil {
				return ImplementedSections{}, err
			}
			continue
		}
		out.Inspected++
		out.MustInspected += one.Mandatory.Total
		if !Implements(&meta) {
			continue
		}
		out.RFCs++
		if !one.Walked {
			out.NotWalked++
			continue
		}
		sections, err := SectionsOf(stem, &one)
		if err != nil {
			return ImplementedSections{}, err
		}
		out.Sections.add(&sections)
	}
	if out.Sections.Must.Kept == 0 {
		return ImplementedSections{}, errors.New(
			"no walked, enrolled RFC with a public row and an Implementation of `ze` or `mixed` declares a " +
				"MUST row Ze or the OS owes, so the published proven percentage would divide by zero: check that " +
				"standards/rfc/short/*.md still carry `| Enrolment | enrolled |`, `| Implementation | ze |` and " +
				"`| Support | <aggregate> |` rows and their MUST-level requirements, that " +
				"at least one carries a valid sign-off in standards/rfc/extraction/<stem>.json (`./le rfc extraction create stem <stem>`), " +
				"then re-run `./le rfc check`")
	}
	return out, nil
}

// addDraftSection accumulates one enrolled Internet-Draft or contract into
// Drafts so their conformance is tracked separately from RFC conformance.
func addDraftSection(drafts *DraftSections, stem string, meta *Meta, one *StemFigures) error {
	drafts.Inspected++
	drafts.MustInspected += one.Mandatory.Total
	if !Implements(meta) {
		return nil
	}
	drafts.Drafts++
	if !one.Walked {
		drafts.NotWalked++
		return nil
	}
	sections, err := SectionsOf(stem, one)
	if err != nil {
		return err
	}
	drafts.Sections.add(&sections)
	return nil
}

// IsRFC reports whether stem names a published RFC: `rfc` and digits alone.
// Only an RFC counts in RFC conformance figures, RFC targets and
// release-profile obligations. Every other summary is an Internet-Draft
// (IsDraft) or a contract (IsContract), and both are counted apart.
func IsRFC(stem string) bool {
	return numberedRFC(stem)
}

// IsDraft reports whether stem names an IETF Internet-Draft (`draft-*`) rather
// than a published RFC. Internet-Drafts are not RFCs and are counted separately
// from RFC conformance figures, targets, and release-profile obligations until
// published as RFCs.
func IsDraft(stem string) bool {
	return strings.HasPrefix(stem, "draft-")
}

// IsContract reports whether stem names a contract Ze obeys that someone else
// wrote and that is neither an RFC nor an Internet-Draft: sFlow v5, ONIE's NOS
// interface, a file system's on-disk format. It is held to the same row quote,
// tag and proof rules as an RFC, counts in no RFC figure, and its summary
// names where its text comes from (checkContractSource), because its stem
// alone does not say it the way an RFC's or a draft's does.
func IsContract(stem string) bool {
	if IsRFC(stem) {
		return false
	}
	return !IsDraft(stem)
}

// ImplementsRFC reports whether stem is an implemented published RFC counted
// in RFC conformance figures: IsRFC(stem) and Implements(meta). A draft and a
// contract are never one.
func ImplementsRFC(stem string, meta *Meta) bool {
	if !IsRFC(stem) {
		return false
	}
	return Implements(meta)
}

// Implements is the ONE definition of "an RFC Ze implements", and every
// published population taken over that set reads it.
//
// Two things have to hold (owner, 2026-10-30). The summary is ENROLLED, which
// already requires an Implementation kind whose obligations count against Ze's
// own Go, `ze` or `mixed` (implementationCounts), so a gate runs over its
// obligations. And it renders a public row. An enrolled RFC whose feature is
// still to come counts at its real figure: the proof it lacks is what the
// counts are for, and availability is a feature-level fact (features/<id>.md
// Scope), never a reason to leave this population.
//
// ImplementedSectionsOf, the satisfaction buckets the RFC compliance page
// partitions, and the per-RFC `implemented` flag each call this rather than
// restating it: a second spelling of the predicate is a future disagreement
// with nothing to arbitrate it (ai/rules/principles.md).
func Implements(meta *Meta) bool {
	if !meta.Enrolled() {
		return false
	}
	return meta.HasRow()
}
