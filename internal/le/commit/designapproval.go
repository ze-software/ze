// Design: docs/contributing/committing.md -- the owner keyword that changes a design decision, and its trailer
// Related: authorization.go -- the owner terminal that admits decision-change
//
// designapproval.go writes the trailers that record Thomas's approval of a
// design, and refuses a closure that leaves a departure unapproved or
// uncorrected (spec-design-needs-owner-approval):
// the Decision-changed: trailer of `./le commit create ... decision-change
// "<his words>"`, which changes or removes a row of a page's Design decisions
// section outside a spec (AC-11); the Design-approved: trailer that carries an
// approval, or an away admission, to every checkout git reaches (AC-28,
// AC-31); and the two closure checks over the spec's departs rows (AC-32,
// AC-33). What an approval is, and which text it binds, is the spec design
// package's one lookup; this file asks it and names no record.
package commit

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/commit/changecheck"
	"github.com/ze-software/ze/internal/le/commit/hunks"
	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
	"github.com/ze-software/ze/internal/le/repo/objects"
	specdesign "github.com/ze-software/ze/internal/le/spec/design"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
	"github.com/ze-software/ze/internal/le/standards"
)

// designApprovedTrailers answers one Design-approved: line per spec the
// commit carries whose design text, as the commit carries it, an approval
// record or an away admission covers and no reachable commit records yet
// (specdesign.OwedApprovalTrailer), in the order paths lists them. A removed
// spec is carried by no text, so a closure writes none.
func designApprovedTrailers(root string, paths []string, content prospectiveContent, now time.Time) ([]string, error) {
	var trailers []string
	for _, carried := range paths {
		if !specpath.IsSpec(carried) {
			continue
		}
		text, present, problem := committedText(root, content.tree, carried)
		if problem != "" {
			return nil, couldNotRun(errors.New("read the carried spec " + carried + ": " + problem))
		}
		if !present {
			continue
		}
		line, err := specdesign.OwedApprovalTrailer(root, carried, text, now)
		if err != nil {
			return nil, couldNotRun(err)
		}
		if line != "" {
			trailers = append(trailers, line)
		}
	}
	return trailers, nil
}

// departureRefusal judges the closure of a spec whose Design documents table
// carries departs rows, as the spec stood at the parent: each row must be one
// Thomas approved for this design text (AC-33), and the page that says where Ze
// stands (correctablePage) must be in the change set of the spec, which the closure
// review covers too, or in that of its umbrella (umbrellaChangeSet) (AC-32). A commit that closes no spec, or a spec with no departs row, owes
// nothing.
func departureRefusal(root string, options *Options, paths, removed []string, selection hunks.Selection,
	content prospectiveContent,
) error {
	stem, err := closedSpecStem(paths, removed, workingTreeSides(root, content.before, selection))
	if err != nil {
		return err
	}
	if stem == "" {
		return nil
	}
	name := "spec-" + stem
	closed, found := closedSpecPath(removed, stem)
	if !found {
		return couldNotRun(errors.New("the closed spec spec-" + stem + ".md is not among the removed paths"))
	}
	text, present, problem := committedText(root, content.before, closed)
	if problem != "" {
		return couldNotRun(errors.New("read the closed spec " + closed + ": " + problem))
	}
	// A guard, not a silent pass: a spec the parent does not hold was never
	// presented as a design there, so it carries no departs row to approve.
	if !present {
		return nil
	}
	departures := specdesign.Departures(text)
	if len(departures) == 0 {
		return nil
	}
	approval, approved, err := specdesign.ApprovedOrJudged(root, name, text)
	if err != nil {
		return couldNotRun(err)
	}
	changed, err := closureChangeSet(root, stem, options, paths, removed, content)
	if err != nil {
		return err
	}
	umbrella, credited, err := umbrellaChangeSet(root, closed, content)
	if err != nil {
		return err
	}
	changed = append(changed, credited...)
	var problems []string
	for _, departure := range departures {
		if !approved || !slices.Contains(approval.Departures, departure) {
			problems = append(problems, name+" departs from "+departure.Page+" without an approved design review\n"+
				"  why: a spec never departs from the design documentation without a discussion with Thomas and an independent design-judge review\n"+
				"  fix: run ./le spec design check spec "+closed+
				` and have an independent ze-design-judge record ./le spec design judge spec `+closed+` verdict approve sentence "<verdict>"`)
			continue
		}
		page := correctablePage(departure.Page)
		if slices.Contains(changed, page) {
			continue
		}
		why := "once Thomas agrees to a departure, the documentation it departs from is corrected in the same work"
		where := ""
		fix := "edit " + page + " so its " + departure.Section + " states the new decision"
		if page != departure.Page {
			why += "; nobody edits a published standard, so Ze's own summary of it says where Ze stands"
			where = " in " + page
			fix = "say in " + page + " where Ze departs from " + departure.Section
			_, present, problem := committedText(root, content.tree, page)
			if problem != "" {
				return couldNotRun(errors.New("read the summary " + page + ": " + problem))
			}
			if !present {
				fix = "Ze has no summary " + page + " yet: write it with /ze-rfc (docs/contributing/rfc-conformance-gates.md, " +
					"\"The scope record\"), and say there where Ze departs from " + departure.Section
			}
		}
		refused := "closure of " + name + ": it departs from " + departure.Page + ", and the change set does not correct it" + where +
			"\n  why: " + why + "\n  fix: " + fix + ", commit it under the spec (Spec-work: " + stem + ")"
		if umbrella != "" {
			refused += " or under its umbrella (Spec-work: " + umbrella + ")"
		}
		problems = append(problems, refused+", then prepare the closure again")
	}
	if len(problems) != 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	return nil
}

// closedSpecPath is the removed path of the spec stem names: the one
// closedSpecStem found it closes. found false means no removed path names it,
// which closedSpecStem never answers, and the caller refuses rather than read
// an empty path as a spec with no departure.
func closedSpecPath(removed []string, stem string) (closed string, found bool) {
	for _, candidate := range removed {
		if specpath.Stem(candidate) == stem && path.Base(candidate) == "spec-"+stem+".md" {
			return candidate, true
		}
	}
	return "", false
}

// closureChangeSet answers every path the closing spec's work touched: the
// commits attributed to it (Spec-work:), the earlier blocks of the script this
// closure appends to, and the closure itself, as checkVerificationGates
// gathers them for the review.
func closureChangeSet(root, stem string, options *Options, paths, removed []string, content prospectiveContent) ([]string, error) {
	population, err := SpecWorkPopulation(root, stem, content.head)
	if err != nil {
		return nil, couldNotRun(err)
	}
	changed := slices.Concat(paths, removed, population.Paths)
	if !options.Append {
		return changed, nil
	}
	if len(content.earlierPaths) == 0 {
		return changed, nil
	}
	return append(changed, content.earlierPaths...), nil
}

// umbrellaChangeSet answers the umbrella of the closing spec, and every path that the
// commits attributed to it touched. Both are empty when closed is no numbered child of a
// set, or its set has no umbrella in the parent's tree. A closure takes these paths as
// proof that a page was corrected, because one commit names one spec and work on a set
// is often landed under its umbrella. They are never work of the child: what the closure
// owes is read from closureChangeSet alone.
//
// Which spec is the umbrella is specstatus.GroupSets' answer, over the specs that the
// parent's tree holds.
func umbrellaChangeSet(root, closed string, content prospectiveContent) (umbrella string, changed []string, err error) {
	tree, err := objects.ResolveTree(context.Background(), root, content.before)
	if err != nil {
		return "", nil, couldNotRun(errors.New("find the tree that holds " + closed + ": " + err.Error()))
	}
	entries, err := objects.List(context.Background(), root, tree)
	if err != nil {
		return "", nil, couldNotRun(errors.New("list the specs beside " + closed + ": " + err.Error()))
	}
	var specs []specstatus.Spec
	for _, entry := range entries {
		if specpath.IsSpec(entry.Path) {
			specs = append(specs, specstatus.Spec{Name: specpath.Stem(entry.Path), Path: entry.Path})
		}
	}
	set, member := specstatus.GroupSets(specs, specstatus.ClosedSpecs{}).Of(closed)
	// refuse-by-default: guards departureRefusal -- no umbrella credits nothing, so the closure is judged by its own commits alone
	if !member {
		return "", nil, nil
	}
	if set.Umbrella == "" {
		return "", nil, nil
	}
	if set.Umbrella == closed {
		return "", nil, nil
	}
	umbrella = specpath.Stem(set.Umbrella)
	population, err := SpecWorkPopulation(root, umbrella, content.head)
	if err != nil {
		return "", nil, couldNotRun(err)
	}
	return umbrella, population.Paths, nil
}

// correctablePage answers the page that says where Ze stands against page. For the text of
// a published standard or an Internet-Draft (standards.FullTextStem), which nobody edits,
// it is Ze's summary of it, standards/<publisher>/short/<stem>.md. Every other page states
// Ze's own design, and is its own answer.
func correctablePage(page string) string {
	publisher, stem, isPublished := standards.FullTextStem(page)
	if !isPublished {
		return page
	}
	return "standards/" + publisher + "/short/" + stem + ".md"
}

// decisionChangeWordsProblem refuses owner words that span lines: a trailer
// is one line, and a second line would start a line of its own in the
// message.
func decisionChangeWordsProblem(words string) error {
	if !strings.ContainsAny(words, "\r\n") {
		return nil
	}
	return errors.New("decision-change refused: Thomas's words span lines, and a trailer is one line; " +
		`give them as one line: decision-change "<what he said>"`)
}

// decisionChangedTrailers answers one `Decision-changed: <page>: <words>`
// trailer per page whose decision rows change changes or removes, when
// change.OwnerWords carries Thomas's words, and none when it carries none.
// Owner words on a commit that changes no decision row are refused: they
// would record an admission of nothing.
func decisionChangedTrailers(change changecheck.Change) ([]string, error) {
	words := strings.TrimSpace(change.OwnerWords)
	if words == "" {
		return nil, nil
	}
	lost, err := docconsistency.LostDecisions(change)
	if err != nil {
		return nil, couldNotRun(errors.Join(errors.New("read the decision rows this commit changes"), err))
	}
	var pages []string
	for _, decision := range lost {
		if !slices.Contains(pages, decision.Page) {
			pages = append(pages, decision.Page)
		}
	}
	if len(pages) == 0 {
		return nil, refusedKeywords(errors.New("decision-change refused: this commit changes or removes no row of a " +
			"## Design decisions section, so Thomas's words would admit nothing; drop decision-change, " +
			"or carry the page whose decision he changed"))
	}
	slices.Sort(pages)
	trailers := make([]string, 0, len(pages))
	for _, page := range pages {
		trailers = append(trailers, docconsistency.DecisionChangedTrailer+page+": "+words)
	}
	return trailers, nil
}
