// Design: docs/contributing/spec-workflow.md -- what lets a ready spec start: Thomas's approval, or his away admission
// Related: approval.go -- the one approval lookup this file asks
// Related: away.go -- Thomas's recorded absence
//
// admission.go answers the question every gate on a spec's start asks: may
// this design text start implementation? Claim asks it before the WIP cap,
// the ready-edit hook before a spec becomes ready, and `./le commit create`
// to write the Design-approved: trailer that carries the answer to every
// checkout (spec-design-needs-owner-approval,
// AC-21 to AC-29, AC-31). One function judges it, so no gate admits a design
// another refuses.
package specdesign

import (
	"errors"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/doc/readrecord"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// Admission is what lets a spec's design text start implementation, or why
// nothing does.
type Admission struct {
	// Approval is the design approval of this text (an independent judge
	// verdict, a historical owner/carried approval, or an away admission). It
	// is valid only when Admitted.
	Approval Approval `json:"approval"`
	Admitted bool     `json:"admitted"`
	// ApprovedBefore is the day Thomas approved an earlier text of this spec,
	// "" when he approved none (AC-24).
	ApprovedBefore string `json:"approved-before,omitempty"`
	// Problems names each check or judge problem blocking admission.
	Problems []string `json:"problems,omitempty"`
	// Away is Thomas's absence when he is recorded away, nil otherwise.
	Away *Away `json:"away,omitempty"`
	// AwayProblems names each condition of the away admission the spec fails,
	// while he is away (AC-29).
	AwayProblems []string `json:"away-problems,omitempty"`
}

// Admit answers whether the design text of the spec at relative, a
// checkout-relative path, may start implementation: a historical owner or
// carried approval, an already-committed judged trailer, or a passing
// `./le spec design check` backed by a current `ze-design-judge` approval. An
// error is a record or a history that could not be read, or a file name no
// record can key on, never "not admitted".
func Admit(root, relative, text string, now time.Time) (Admission, error) {
	_ = now
	spec, keyed := specText(relative, text)
	if !keyed {
		return Admission{}, errors.New(relative + errNotASpec)
	}
	approval, found, err := Approved(root, spec.stem, text)
	if err != nil {
		return Admission{}, err
	}
	if found && !approval.Away {
		return Admission{Approval: approval, Admitted: true}, nil
	}
	judged, hasJudge, err := localJudgmentApproved(root, spec.stem, text, DesignDigest(text))
	if err != nil {
		return Admission{}, err
	}
	if hasJudge {
		derived, err := derive(root, spec)
		if err != nil {
			return Admission{}, err
		}
		checked, err := checkSpec(root, spec, derived, judgeStepOwed)
		if err != nil {
			return Admission{}, err
		}
		if len(checked) == 0 {
			return Admission{Approval: judged, Admitted: true}, nil
		}
		return Admission{Admitted: false, Problems: checked}, nil
	}
	admission := Admission{Problems: []string{spec.name() + ": no judge has judged this design"}}
	record, recorded, err := ReadApproval(root, spec.stem)
	if err != nil {
		return Admission{}, err
	}
	if recorded {
		admission.ApprovedBefore = record.Date
	}
	return admission, nil
}

// Reason answers why the design cannot start, for a refusal's headline.
func (a Admission) Reason() string {
	if a.ApprovedBefore != "" {
		return "its design changed after approval on " + a.ApprovedBefore
	}
	return "its design has not passed ./le spec design check and an independent ze-design-judge review"
}

// Refusal answers the lines under a refusal's headline for the spec at
// relative: why, each check or judge problem, and the commands that clear it.
func (a Admission) Refusal(relative string) []string {
	lines := []string{`  why: a design reaches implementation once ./le spec design check passes and an independent ze-design-judge approves it (ai/META-DECISIONS.md, "How agents work")`}
	for _, problem := range a.Problems {
		lines = append(lines, "    - "+problem)
	}
	return append(lines,
		"  fix: resolve the items above, run ./le spec design check spec "+relative+
			`, and have an independent ze-design-judge record ./le spec design judge spec `+relative+` verdict approve sentence "<verdict>"`)
}

// Report answers the line a started spec's claim report carries.
func (a Admission) Report() string {
	if a.Approval.Judged {
		return "judged: " + a.Approval.Date + " " + strconv.Quote(a.Approval.JudgeSentence)
	}
	if a.Approval.Away {
		return "admitted while Thomas is away (" + a.Approval.From + " to " + a.Approval.Until +
			"): no design approval; he reviews it on return"
	}
	approved := "approved: " + a.Approval.Date + ` "` + a.Approval.Words + `"`
	if a.Approval.CarriedFrom == "" {
		return approved
	}
	return approved + ", carried on " + a.Approval.CarriedOn + " to this text, which adds only his own decisions (judge: " +
		a.Approval.JudgeSentence + ")"
}

// OwedApprovalTrailer answers the Design-approved: line a commit carrying the
// spec at relative, with text, owes on the day now falls on: Thomas's approval
// from the local record whose digest matches, a judged clean design's verdict,
// else the away admission of the text, and "" when no reachable commit is to
// carry it. A file name no record can key on owes none, since no approval of
// it can exist.
func OwedApprovalTrailer(root, relative, text string, now time.Time) (string, error) {
	spec, keyed := specText(relative, text)
	if !keyed {
		return "", nil
	}
	digest := DesignDigest(text)
	lookup := approvalLookup{root: root}
	trailers, err := lookup.load()
	if err != nil {
		return "", err
	}
	awayCarried := false
	for _, trailer := range trailers {
		if trailer.stem != spec.stem || trailer.digest != digest {
			continue
		}
		if !strings.HasPrefix(trailer.value, awayWord) {
			return "", nil
		}
		awayCarried = true
	}
	record, found, err := localApproval(root, spec.stem, digest)
	if err != nil {
		return "", err
	}
	// Thomas's approval, of this text or carried to it, is owed even over an
	// away trailer of the same text: the away line is no approval, and without
	// his trailer every other checkout keeps listing the spec as waiting for him.
	if found {
		return FormatApprovalTrailer(record.approval(spec.stem)), nil
	}
	judgment, judgedFound, err := readJudgment(root, spec.stem)
	if err != nil {
		return "", err
	}
	if judgedFound && judgment.Verdict == judgeApprove && judgment.Digest == digest {
		derived, err := derive(root, spec)
		if err != nil {
			return "", err
		}
		checked, err := checkSpec(root, spec, derived, judgeStepOwed)
		if err != nil {
			return "", err
		}
		if len(checked) == 0 {
			return FormatApprovalTrailer(Approval{
				Stem:          spec.stem,
				Digest:        digest,
				Date:          judgment.Date,
				Words:         judgment.Sentence,
				JudgeSentence: judgment.Sentence,
				Judged:        true,
			}), nil
		}
	}
	if awayCarried {
		return "", nil
	}
	away, problems, err := awayAdmission(root, spec, now)
	if err != nil {
		return "", err
	}
	if away == nil || len(problems) != 0 {
		return "", nil
	}
	return FormatApprovalTrailer(Approval{Stem: spec.stem, Digest: digest, Away: true, From: away.From, Until: away.Until}), nil
}

// Departures answers the departs rows of a spec's Design documents table, as
// an approval lists them, so a closure can ask whether Thomas approved each.
func Departures(text string) []Departure {
	return departsRows(specFile{text: text, sections: readrecord.Sections(text)})
}

// specText is the spec at relative holding text. keyed is false for a file
// name the records cannot key on (specStem).
func specText(relative, text string) (spec specFile, keyed bool) {
	cleaned := path.Clean(filepath.ToSlash(relative))
	stem, isMarkdown := strings.CutSuffix(path.Base(cleaned), ".md")
	if !isMarkdown {
		return specFile{}, false
	}
	if !specStem.MatchString(stem) {
		return specFile{}, false
	}
	return specFile{relative: cleaned, stem: stem, text: text, sections: readrecord.Sections(text)}, true
}

// awayAdmission answers Thomas's absence on the day now falls on, nil when he
// is not away, and each condition of the away admission spec fails: a fix
// spec, no departs row, and a check that passes with the judge's current
// approval (AC-28, AC-29). Nothing is derived while he is not away.
func awayAdmission(root string, spec specFile, now time.Time) (*Away, []string, error) {
	away, found, err := ActiveAway(root, now)
	if err != nil {
		return nil, nil, err
	}
	if !found {
		return nil, nil, nil
	}
	var problems []string
	if !isFixSpec(spec.relative) {
		dir, err := fixesDir()
		if err != nil {
			return nil, nil, err
		}
		problems = append(problems, spec.name()+" is not a fix spec: only a spec under "+dir+"/ starts while Thomas is away")
	}
	for _, departure := range departsRows(spec) {
		problems = append(problems, spec.name()+" departs from "+departure.Page+" ("+departure.Section+")")
	}
	derived, err := derive(root, spec)
	if err != nil {
		return nil, nil, err
	}
	checked, err := checkSpec(root, spec, derived, judgeStepOwed)
	if err != nil {
		return nil, nil, err
	}
	return &away, append(problems, checked...), nil
}

// isFixSpec reports whether relative is a spec of the fixes category: the
// away rule covers "a fix spec's design" (ai/META-DECISIONS.md).
func isFixSpec(relative string) bool {
	bucket, placed := specpath.Bucket(relative)
	if !placed {
		return false
	}
	return bucket == specpath.Fixes
}

// fixesDir is the fixes category's directory, from its declaration. It
// refuses, rather than guess a directory, when specpath no longer declares
// the category.
func fixesDir() (string, error) {
	for _, category := range specpath.Categories() {
		if category.Name == specpath.Fixes {
			return category.Dir, nil
		}
	}
	return "", errors.New("specpath declares no " + specpath.Fixes + " category, so the away rule cannot name a fix spec")
}
