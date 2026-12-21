// Design: docs/contributing/rfc-conformance-gates.md -- the accounted-for answer
// Related: leaves.go -- the reader that lets one answer serve a checkout and a commit
// Related: scope.go -- the scope record, which settles an RFC with no summary
// Related: signoff.go -- evaluateSignOff, the one judgment of a sign-off
// Related: implemented.go -- Implements, the one predicate of a counted RFC
//
// account.go answers one question for one RFC: does the published count, or a
// recorded decision, say what Ze owes it. The check of a new citation and the
// check of a feature's `RFCs` row both ask it, so they cannot disagree.
package rfc

import (
	"path"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// AccountState is what the tree says about one RFC. Zero is no answer: a caller
// that dropped AccountFor's error holds it, and Accounted refuses it.
type AccountState uint8

const (
	accountUnspecified AccountState = iota
	// accountCounted is an RFC of the published share: Implements holds and the
	// extraction sign-off is valid.
	accountCounted
	// accountOtherImplementer is a summary whose Implementation is third-party or
	// foundation, whatever its Enrolment.
	accountOtherImplementer
	// accountNotGated is a summary whose Enrolment is out-of-scope, non-normative
	// or source-restricted.
	accountNotGated
	// accountScopedOut is an RFC with no summary whose scope record says none.
	accountScopedOut
	// accountSummaryOwed is an RFC with no summary whose scope record names a
	// profile: Thomas has decided, and the summary is still to be written.
	accountSummaryOwed
	// accountUnparsed is a summary no reader can parse.
	accountUnparsed
	// accountUnfinished is a summary in backlog or blocked, or an enrolled one
	// with no valid sign-off or no public row.
	accountUnfinished
	// accountNone is an RFC nothing speaks for. A copy under standards/rfc/declined/
	// or standards/reference/ alone leaves it here, because neither is a decision
	// of Thomas's on code that follows the RFC.
	accountNone
)

// Account is the answer for one RFC. Detail is a plain sentence that says what
// is missing, or what settles the RFC when nothing is.
type Account struct {
	Stem   string
	State  AccountState
	Detail string
}

// Accounted reports whether the published count holds the RFC or a recorded
// decision leaves it out.
func (a Account) Accounted() bool {
	switch a.State {
	case accountCounted, accountOtherImplementer, accountNotGated, accountScopedOut:
		return true
	case accountUnspecified, accountSummaryOwed, accountUnparsed, accountUnfinished, accountNone:
		return false
	}
	panic("BUG: rfc.Account holds a state AccountFor never answers")
}

// HasSummary reports whether standards/rfc/short/ holds a summary of the RFC, a
// broken one included.
func (a Account) HasSummary() bool {
	switch a.State {
	case accountCounted, accountOtherImplementer, accountNotGated, accountUnparsed, accountUnfinished:
		return true
	case accountUnspecified, accountScopedOut, accountSummaryOwed, accountNone:
		return false
	}
	panic("BUG: rfc.Account holds a state AccountFor never answers")
}

// AccountFor answers whether the tree leaves reads accounts for stem. An input
// that cannot be read, and a stem that is no document's name, is an error and
// never a state. A stem read from a comment is checked with IsRFC by the caller.
func AccountFor(leaves LeavesReader, stem string) (Account, error) {
	if !stemRE.MatchString(stem) {
		return Account{}, opererr.New("`"+stem+"` is not the stem of a document",
			"a stem becomes a path under "+RootDir+"/, so only a plain name is read",
			"write rfc and the number, such as rfc7600")
	}
	tree := &trackedLeaves{source: leaves}
	account := tree.account(stem)
	if tree.failed != nil {
		return Account{}, tree.failed
	}
	return account, nil
}

// account judges one document. The caller MUST ask failed before it uses the
// answer.
func (l *trackedLeaves) account(stem string) Account {
	rel := summaryRelOf(stem)
	text, held := l.text(rel)
	if !held {
		return l.accountWithoutSummary(stem)
	}
	meta, problem := l.summaryMeta(text, stem, rel)
	if problem != "" {
		return Account{stem, accountUnparsed, rel + " does not parse: " + problem}
	}
	// Who implements the document is asked first: a document Ze writes no Go for
	// leaves the count whatever its enrolment row says (Meta.Enrolled).
	if !implementationCounts(meta.Implementation) {
		return Account{stem, accountOtherImplementer, rel + " declares Implementation " + meta.Implementation}
	}
	switch meta.Enrolment {
	case dispositionOutOfScope, dispositionNonNormative, dispositionSourceRestricted:
		return Account{stem, accountNotGated, rel + " declares Enrolment " + meta.Enrolment}
	case enrolmentEnrolled:
		return l.accountEnrolled(&meta, text, stem, rel)
	}
	return Account{stem, accountUnfinished, rel + " declares Enrolment " + meta.Enrolment + ", so none of its requirements is checked"}
}

// accountWithoutSummary answers for an RFC only a scope record can speak for.
func (l *trackedLeaves) accountWithoutSummary(stem string) Account {
	missing := summaryRelOf(stem) + " does not exist"
	if !scopedStem(stem) {
		return Account{stem, accountNone, missing}
	}
	rel := scopeRelOf(stem)
	text, held := l.text(rel)
	if !held {
		return Account{stem, accountNone, missing + ", and neither does a scope record, " + rel}
	}
	record, problem := parseScopeRecord(text, stem, rel)
	if problem != nil {
		return Account{stem, accountNone, missing + ", and the scope record decides nothing: " + problem.Problem()}
	}
	if record.Profile == scopeNone {
		return Account{stem, accountScopedOut, rel + " keeps the RFC out of scope"}
	}
	return Account{stem, accountSummaryOwed, missing + ", and " + rel + " puts the RFC in the profile " + record.Profile}
}

// accountEnrolled answers for a summary whose requirements Ze's own Go owes.
func (l *trackedLeaves) accountEnrolled(meta *Meta, text, stem, rel string) Account {
	var missing []string
	if !Implements(meta) {
		missing = append(missing, "its `"+metaSupport+"` row is `"+supportNone+"`, so it has no public row")
	}
	if problem := l.signOffProblem(text, stem, rel); problem != "" {
		missing = append(missing, problem)
	}
	if len(missing) > 0 {
		return Account{stem, accountUnfinished, rel + " is enrolled and not finished: " + strings.Join(missing, "; ")}
	}
	return Account{stem, accountCounted, rel + " is enrolled, walked and published"}
}

// summaryMeta parses one summary's Meta table and judges it against the profiles
// it names, as summaryMetas does over a checkout. problem is what is wrong.
func (l *trackedLeaves) summaryMeta(text, stem, rel string) (meta Meta, problem string) {
	meta, err := ParseMeta(text, stem, rel)
	if err != nil {
		return Meta{}, err.Error()
	}
	// Only the profiles this summary names are read, so one that is absent is
	// named here: the shared check would list the ones read as if they were all.
	files := map[string]string{}
	for _, name := range slices.Concat([]string{meta.Aggregate}, meta.UseCases, meta.OptionalUseCases) {
		profile := profileRel + "/" + name + ".md"
		body, held := l.text(profile)
		if !held {
			return Meta{}, "it names the profile " + name + ", and " + profile + " does not exist"
		}
		files[name] = body
	}
	profiles, problems := ParseProfiles(files)
	if len(problems) > 0 {
		return Meta{}, "a profile it names does not parse: " + problems[0]
	}
	// checkUseCases would refuse the same name and list the use cases read here
	// as if they were all.
	for _, row := range []struct {
		label string
		names []string
	}{{metaUseCases, meta.UseCases}, {metaOptionalUseCases, meta.OptionalUseCases}} {
		for _, name := range row.names {
			if _, aggregate := profiles.Aggregates[name]; aggregate {
				return Meta{}, aggregateAsUseCase(row.label, name, rel)
			}
		}
	}
	if err := checkMeta(stem, &meta, profiles, rel); err != nil {
		return Meta{}, err.Error()
	}
	return meta, ""
}

// signOffProblem answers what is wrong with stem's extraction sign-off, or "" for
// a valid one, by the judgment `./le rfc check` makes over a checkout.
func (l *trackedLeaves) signOffProblem(text, stem, rel string) string {
	register, err := keywordRegisterOver(l.read, stem)
	if err != nil {
		return err.Error()
	}
	requirements, err := ParseSummaryText(text, stem, rel, register)
	if err != nil {
		return "its checklist does not parse: " + err.Error()
	}
	return l.walkProblem(requirements, stem)
}

// walkProblem is signOffProblem over requirement rows already parsed.
func (l *trackedLeaves) walkProblem(requirements []Requirement, stem string) string {
	signOff := correctionExtractionRel(stem)
	raw, held := l.text(signOff)
	if !held {
		return "it has no extraction sign-off, " + signOff
	}
	artifact, err := parseExtraction([]byte(raw), signOff, stem)
	if err != nil {
		return "its extraction sign-off does not parse: " + err.Error()
	}
	sourced := sourcedGatedCounts(requirements, map[string]Extraction{stem: artifact})[stem]
	key, held, err := inventoryInputs(l.read, stem, sourced, artifact.Register)
	if err != nil {
		return err.Error()
	}
	if !held {
		return "the RFC's own text is absent from " + sourceTextHomes(stem)
	}
	inventory, err := key.derive()
	if err != nil {
		return err.Error()
	}
	found := evaluateSignOff(l.spec, artifact, inventory, requirements)
	if len(found) == 0 {
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str("its extraction sign-off has ").Int(int64(len(found))).Str(" problem(s), the first being: ").Str(found[0]).String()
}

// spec is the specReader over this tree. It reads each current bucket for the
// spec's name, because a LeavesReader cannot list a directory, and answers nil
// unless exactly one bucket holds it, as specpath.Find does over a checkout.
func (l *trackedLeaves) spec(rel string) *string {
	var found *string
	for _, bucket := range specpath.Dirs() {
		text, held := l.text(bucket + "/" + path.Base(rel))
		if !held {
			continue
		}
		if found != nil {
			return nil
		}
		text = replaceInvalidUTF8(text)
		found = &text
	}
	return found
}

// AccountRepair answers how to account for an RFC that is not, as the fix of a
// refusal: the steps, then the command alone on the last line. It answers "" for
// an RFC that is accounted for, which owes no repair.
func AccountRepair(account Account) string {
	if account.Accounted() {
		return ""
	}
	summary := summaryRelOf(account.Stem)
	finish := "with /ze-rfc: enroll it, walk the RFC's text into " + correctionExtractionRel(account.Stem) +
		", and name its aggregate in the `" + metaSupport + "` row. Carry both files in this commit. This names what is still missing:\n./le rfc check"
	if account.HasSummary() {
		return "finish " + summary + " " + finish
	}
	if account.State == accountSummaryOwed {
		return "write " + summary + " in the profile " + scopeRelOf(account.Stem) + " names, and finish it " + finish
	}
	if !scopedStem(account.Stem) {
		return "write " + summary + " and finish it " + finish
	}
	return "ask Thomas whether " + account.Stem + " is in scope. Removing the comment is not a fix: the code would still follow the RFC. " +
		"He answers from his own terminal with the line below, and this commit carries the record it writes, " + scopeRelOf(account.Stem) + ". " +
		"With " + scopeNone + ", the record is enough. With a profile's name, the commit also carries " + summary +
		", written and finished in that profile with /ze-rfc.\n" + scopeCommandLine(account.Stem)
}
