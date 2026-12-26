// Design: docs/contributing/gh-pages.md -- Quality pages
// Related: rfccompliance.go -- the compliance index these words introduce
//
// rfcreader.go holds the words the compliance index gives a reader who is not a
// Ze contributor: a network engineer judging Ze. Each section opens with what
// it shows and why it matters, a glossary near the top explains the project's
// terms once, and the check results lead with one plain line for each group of
// checks. The raw diagnostics stay on the page, unchanged, in a collapsed block
// for contributors.
package site

import (
	"html"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/rfc"
)

// rfcHeroLead is the first sentence under the page title.
const rfcHeroLead = "How far Ze meets each RFC it implements, and the tests that check it."

// rfcReaderHeading is the heading of the reader's introduction.
const rfcReaderHeading = "How to read this page"

// rfcCalculationHeading is the heading of the plain-language calculation guide
// written for network and software engineers.
const rfcCalculationHeading = "How compliance is calculated"

// rfcCalculationPoint is one plain-English rule explaining how Ze calculates
// its published compliance numbers for an engineer evaluating the software.
type rfcCalculationPoint struct {
	Heading string
	Body    string
}

// rfcOSVerifiedRule says when behavior a layer under Ze performs counts. The
// calculation guide, the text under the bars and the "Met below Ze" card all
// print it, so no page states another rule (docs/contributing/rfc-conformance-gates.md,
// "OS verified").
const rfcOSVerifiedRule = "When the Linux kernel or a library Ze uses performs the required behavior, the requirement is " +
	"OS verified once a test sees that behavior happen with the settings Ze installs. " +
	"That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. " +
	"Until there is such a test, the requirement is an OS testing gap."

// rfcCalculationPoints explains the compliance calculation without internal
// repository vocabulary.
var rfcCalculationPoints = []rfcCalculationPoint{
	{
		Heading: "Two headline percentages",
		Body: "Ze publishes two percentages over mandatory (MUST / MUST NOT / SHALL / REQUIRED) requirements of reviewed RFCs it implements. " +
			"The overall figure is (Ze verified + OS verified) divided by all applicable MUST requirements, including optional or unfinished parts of an RFC Ze does not build yet. " +
			"The built-features figure leaves out those unbuilt parts, showing (Ze verified + OS verified) divided by (all applicable MUST requirements minus not built).",
	},
	{
		Heading: "What counts as verified",
		Body: "A requirement Ze's own code performs counts as Ze verified only when a test checks it and that test was observed to fail when the underlying behavior was deliberately broken. " +
			"That fault check runs when the test is written and again whenever the test changes, not on every test run. " +
			rfcOSVerifiedRule,
	},
	{
		Heading: "Default behavior vs. custom operator configuration",
		Body: "Compliance is judged on Ze's default configuration path. " +
			"Operators can still configure custom routing policy, raw wire attributes, or explicit overrides that depart from an RFC; those controls are kept by design and do not count as compliance failures when default behavior follows the standard.",
	},
	{
		Heading: "Superseded RFCs",
		Body: "When a newer RFC obsoletes an older one and Ze implements the newer standard, an obsoleted requirement counts as validated and complete once its replacement in the newer RFC is verified (or dropped by the newer RFC). " +
			"Requirements that are still unimplemented in the newer RFC remain open gaps.",
	},
	{
		Heading: "What is left out of the denominator",
		Body: "Requirements that bind a role Ze does not fill (such as a DNSSEC zone signer, an RPKI cache server, or a route reflector), obligations that apply only to a human operator's deployment or network topology, IANA/IETF registry rules, optional features Ze explicitly declines, and requirements blocked by a documented Linux kernel limit are excluded from the denominator. " +
			"Internet-Drafts (draft-*) are not published RFCs and are counted separately from RFC conformance figures and release targets until published as RFCs. " +
			"The RFC figures also exclude specifications from other publishers. " +
			"RFCs whose requirement lists have not yet been reviewed against the original RFC text are excluded until that review is complete.",
	},
}

// rfcCountingHistory records every change to how compliance figures are
// calculated so engineers and release updates can compare numbers across dates.
var rfcCountingHistory = []rfcCalculationPoint{
	{
		Heading: "2026-12-21",
		Body: "A requirement the Linux kernel or a library meets for Ze now counts as OS verified once a test sees the required behavior happen. Before, that test also had to detect a deliberate fault. " +
			"The rule alone, with the same tests, moved 12 mandatory requirements: OS verified rose from 3 to 15 and the OS testing gap fell from 234 to 222. " +
			"With the tests written the same day, and some requirements moved to the category they belong in, OS verified reached 226 and the OS testing gap closed. " +
			"The same work found seven requirements that the layer under Ze does not meet, and they now count as not built. " +
			"These figures cover the 5,185 mandatory requirements of every reviewed requirement list, Internet-Drafts and specifications from other publishers included. The totals on this page leave those two groups out, so they can differ.",
	},
	{
		Heading: "2026-11-30",
		Body: "Restricting the count to published RFCs took seven specifications from other publishers out of the total, from 200 documents to 193 RFCs. " +
			"Six had reviewed requirement lists. They accounted for 102 mandatory requirements, of which 22 were verified. " +
			"The seventh, the ONIE installer specification, was still awaiting review and contributed only to the document count. " +
			"With the same test results, the share of applicable mandatory requirements verified rose from 57.0% to 57.8%.",
	},
	{
		Heading: "2026-11-23",
		Body: "Superseded requirements whose replacement in an implemented successor RFC is verified (or dropped) now count as validated and complete. " +
			"Operator-only, topology, IANA/IETF registry, and section-scoped non-Ze role obligations leave the denominator as not applicable. " +
			"An operator's ability to configure custom policy or overrides no longer marks a compliant default path as partial. " +
			"Internet-Drafts (draft-*) are now counted separately from published RFC conformance figures and cannot act as RFC release targets.",
	},
	{
		Heading: "2026-11-13",
		Body:    "OS-verified requirements (behavior provided by Linux or a linked library and verified on state Ze installs) joined the verified numerator, and the built-features percentage was added beside the all-MUSTs share.",
	},
	{
		Heading: "Until 2026-10-31",
		Body:    "All mandatory rows counted in one total, including annotated rows; summary rows were excluded.",
	},
}

// rfcReaderParagraphs introduce the page to a reader who has never seen Ze's
// repository.
var rfcReaderParagraphs = []string{
	"This page shows how far Ze meets the standards (RFCs) it implements, and how that " +
		"is tested. For each RFC, Ze keeps a summary of the requirements identified so far " +
		"and links them to their tests. Automatic checks read those " +
		"summaries and tests, and the figures on this page " +
		"are computed from the same summaries and tests.",
	"If you are evaluating Ze for one role, start with Coverage by profile. To check one " +
		"RFC, find it in the RFCs included in automatic checks table and open its own page, which lists each " +
		"requirement and the tests behind it. The glossary below explains the results and " +
		"notes the corresponding terms in Ze's source.",
}

// rfcGlossaryTerm is one term the page uses, as a reader meets it.
type rfcGlossaryTerm struct {
	Term    string
	Meaning string
}

// rfcGlossary explains each project term once. Every meaning restates what a
// card, a legend or a section on this page already says about the term, so the
// glossary adds no claim of its own.
func rfcGlossary() []rfcGlossaryTerm {
	return append([]rfcGlossaryTerm{
		{"Summary", "Ze's file for one RFC: it lists the RFC's requirements, the tests " +
			"behind each one, and the support status Ze publishes for the RFC."},
		{"Requirement", "one obligation an RFC states, kept in the summary with an " +
			"identifier such as RFC4271-8.2.2-12 that names the RFC and its section."},
		{"MUST-level (mandatory)", "a requirement stated with " +
			strings.Join(rfc.MandatoryKeywords(), ", ") + ". The optional levels are " +
			strings.Join(rfc.OptionalKeywords(), ", ") + "."},
		{"Included in automatic checks", "an RFC whose mandatory requirements are " +
			"checked against its summary and tests. Other RFC summaries are listed at the end " +
			"of the page with the reason they are excluded. The repository calls this enrollment."},
		{"Automatic compliance check", "the check reads RFC requirement summaries and tests " +
			"to find missing evidence or unsupported claims. The repository calls it a gate."},
		{"Positive and negative test (polarity)", "a positive test checks that Ze does what the " +
			"requirement demands; a negative test checks that Ze refuses what the requirement " +
			"forbids. Tested both ways means both exist."},
		{"Test linked to a requirement", "one test that names the requirement it checks " +
			"in a source annotation. One requirement can have several tests."},
		{"Recorded fault test", "evidence that a test can detect a fault: the code under the test was " +
			"broken once on purpose, the test was seen to fail, and a record stores what the " +
			"test, its claim and the code looked like. The break is not run again. Ze's " +
			"source calls this a discrimination record."},
		{"No fault test recorded", "a test record states that no deliberate code change " +
			"could demonstrate the test failing. The source calls this escaped, and it does not " +
			"verify that the test can detect a fault."},
		{"Outdated fault test", "a test or its stated claim has changed " +
			"since the fault test was recorded. The source calls this lapsed, and the fault-detection check is no longer current. " +
			"Changing the implementation code alone does not mark a recorded fault test outdated."},
		{"Gap", "a requirement the summary openly declares Ze does not meet yet. Every gap " +
			"is work Ze owes."},
		{"Annotation", "a note on a requirement, written in braces, that says why it " +
			"needs no ordinary pair of tests. {single-polarity}: the requirement admits no " +
			"counter-case, so one direction plus a recorded reason is the complete test coverage required. " +
			"{not-applicable}: the obligation does not bind Ze. {feature-declined}: the " +
			"obligation applies only to a feature the RFC makes optional and Ze does not " +
			"offer. {lower-layer}: a layer under Ze performs the behavior, on state Ze " +
			"installs into that layer. {gap}: a declared gap. A partial requirement has " +
			"tests for part of it; the rest is unmet or unverified and earns no credit."},
		{"Linux cannot do this", "a verified kernel limitation prevents the required primitive. " +
			"The annotation names the Linux Limitations Register entry. The row is OS blocked: " +
			"a limit of the kernel, never counted against Ze, so it sits with the rows not owed " +
			"and in no section of the MUST bar."},
		{"Requirements reviewed", "a reviewer read the original RFC sentence by sentence " +
			"and checked the requirement list against it. The review record documents that check. " +
			"Requirements not reviewed means that this check has not been completed, so the RFC " +
			"is excluded from the coverage figures."},
		{"Excluded sentence", "a sentence of the RFC that the review decided not to turn " +
			"into a requirement, with a kind and a reason."},
		{"Test review", "a reviewer's recorded judgment of whether the tests check what " +
			"the requirement says. Fresh means still current. Shifted means the test is unchanged " +
			"and only the surrounding file moved. Stale means the reviewed code or requirement changed."},
	}, rfcBarGlossary()...)
}

// rfcSegmentMeanings defines each bar segment, keyed by the segment name
// rfcBars declares. rfcBarGlossary reads rfcBars for the segments and their
// words, so a segment added there without a meaning here is refused by
// TestGlossaryDefinesBarTerms rather than published undefined.
var rfcSegmentMeanings = map[string]string{
	rfcSegZeProven: "a MUST row Ze's own code performs, with a tagged test whose " +
		"recorded break was seen to fail.",
	rfcSegOSVerified: "a row a layer under Ze performs (the Linux kernel Ze ships, or a Go " +
		"library Ze links), with a tagged test that sees that layer's behavior happen on the " +
		"state Ze installs. No recorded break is needed, because the behavior is not in Ze's own code.",
	rfcSegOSGap: "a row a layer under Ze performs, with no test yet that sees that behavior " +
		"happen. It is a gap in testing, not in correctness.",
	rfcSegProofPending: "a row Ze's own code performs, with a tagged test and no recorded break checking " +
		"fault detection, that neither the summary nor a test review says Ze does not meet.",
	rfcSegExclusionUnchecked: "a row claimed not to bind Ze whose evidence is still to " +
		"be checked. Until it is, the row stays among the rows Ze owes.",
	rfcSegNotAssessed: "a row no tagged test covers and that neither the summary nor a test " +
		"review says Ze does not meet, so nothing yet says whether Ze meets it.",
	rfcSegNotBuilt: "a row the summary or a test review says Ze does not meet, including " +
		"a row built only in part.",
	rfcSegShouldProven: "a SHOULD or MAY row Ze's code performs, with a tagged test whose " +
		"recorded break was seen to fail.",
	rfcSegNotOwed: "a row that does not bind Ze, shown by checked evidence: it binds a role " +
		"Ze does not fill, it applies only to an optional feature Ze does not offer, or " +
		"Linux cannot provide its primitive (OS blocked). It is left out of the MUST bar.",
}

// rfcBarGlossary answers one glossary term per bar segment, in the order the
// bars draw them. A segment the two bars share is one term, named by every
// label it carries, so each word a bar shows is defined exactly once. A
// segment with no meaning panics: rfcBars and rfcSegmentMeanings are both
// package constants, so only a Ze defect reaches it, and the glossary test
// runs it.
func rfcBarGlossary() []rfcGlossaryTerm {
	order := []string{}
	labels := map[string][]string{}
	for _, segment := range append(slices.Clone(rfcBars.Must), rfcBars.Overview...) {
		if _, seen := labels[segment.Segment]; !seen {
			order = append(order, segment.Segment)
		}
		if !slices.Contains(labels[segment.Segment], segment.Label) {
			labels[segment.Segment] = append(labels[segment.Segment], segment.Label)
		}
	}
	terms := make([]rfcGlossaryTerm, 0, len(order))
	for _, name := range order {
		meaning, ok := rfcSegmentMeanings[name]
		if !ok {
			panic("BUG: bar segment " + name + " has no glossary meaning")
		}
		terms = append(terms, rfcGlossaryTerm{strings.Join(labels[name], ", ") + " (bar segment)", meaning})
	}
	return terms
}

// rfcCalculationHTML renders the engineer-facing explanation of how compliance
// figures are computed and how the counting rules changed over time.
func rfcCalculationHTML() string {
	var out textbuf.Buffer
	out.Str("<section id=\"how-compliance-is-calculated\"><h2>").Str(rfcCalculationHeading).Str("</h2>\n")
	out.Str("<dl class=\"rfc-glossary\">\n")
	for _, point := range rfcCalculationPoints {
		out.Str("<dt>").Str(html.EscapeString(point.Heading)).Str("</dt><dd>").
			Str(html.EscapeString(point.Body)).Str("</dd>\n")
	}
	out.Str("</dl>\n")
	out.Str("<details class=\"rfc-glossary-fold\"><summary>Counting history</summary>\n")
	out.Str("<dl class=\"rfc-glossary\">\n")
	for _, entry := range rfcCountingHistory {
		out.Str("<dt>").Str(html.EscapeString(entry.Heading)).Str("</dt><dd>").
			Str(html.EscapeString(entry.Body)).Str("</dd>\n")
	}
	out.Str("</dl>\n</details>\n</section>\n")
	return out.String()
}

// rfcCalculationMirror states the same calculation guide in the Markdown mirror.
func rfcCalculationMirror() string {
	var out textbuf.Buffer
	out.Str("## ").Str(rfcCalculationHeading).Str("\n\n")
	for _, point := range rfcCalculationPoints {
		out.Str("- **").Str(point.Heading).Str("**: ").Str(point.Body).Byte('\n')
	}
	out.Str("\n### Counting history\n\n")
	for _, entry := range rfcCountingHistory {
		out.Str("- **").Str(entry.Heading).Str("**: ").Str(entry.Body).Byte('\n')
	}
	return out.String()
}

// rfcReaderIntroHTML renders the introduction and the glossary.
func rfcReaderIntroHTML() string {
	var out textbuf.Buffer
	out.Str("<section><h2>").Str(rfcReaderHeading).Str("</h2>\n")
	for _, paragraph := range rfcReaderParagraphs {
		out.Str("<p>").Str(html.EscapeString(paragraph)).Str("</p>\n")
	}
	// The glossary is folded: the figures come first, and a reader opens it
	// when a term stops them.
	out.Str("<details class=\"rfc-glossary-fold\"><summary>Glossary of the terms this page uses</summary>\n")
	out.Str("<dl class=\"rfc-glossary\">\n")
	for _, term := range rfcGlossary() {
		out.Str("<dt>").Str(html.EscapeString(term.Term)).Str("</dt><dd>").
			Str(html.EscapeString(term.Meaning)).Str("</dd>\n")
	}
	out.Str("</dl>\n</details>\n</section>\n")
	return out.String()
}

// rfcReaderIntroMirror states the same introduction.
func rfcReaderIntroMirror() string {
	var out textbuf.Buffer
	out.Str("## ").Str(rfcReaderHeading).Str("\n\n")
	for _, paragraph := range rfcReaderParagraphs {
		out.Str(paragraph).Str("\n\n")
	}
	for _, term := range rfcGlossary() {
		out.Str("- **").Str(term.Term).Str("**: ").Str(term.Meaning).Byte('\n')
	}
	return out.String()
}

// The section leads: what each section shows, and why it matters to someone
// choosing a router. Each one is the first paragraph under its heading, on the
// page and in the mirror.
const (
	rfcLeadVerdict = "Ze's automatic checks cover the mandatory requirements of the RFCs it " +
		"implements. For RFCs whose requirement lists have been reviewed, the bars and Total " +
		"row group those requirements by status: verified by Ze's tests, verified in the operating " +
		"system, not applicable, or awaiting implementation or tests. The cards below show " +
		"how many tests have been shown to detect a deliberate fault and whether the checks pass."
	rfcLeadProfiles = "A profile groups the RFCs one kind of deployment needs. If you are " +
		"evaluating Ze for one role, its profile page gives the figures for that role alone."
	rfcLeadImplements = "Some RFCs are carried out by Ze's own code, some by a layer under or " +
		"beside Ze, and some oblige no implementation at all. This section says which is " +
		"which, because the figures on this page count only what Ze's own code is held to."
	rfcLeadGaps = "A gap is a requirement Ze does not meet yet and says so in public. This " +
		"section counts the requirements declared as gaps and the RFCs that carry them."
	rfcLeadExclusions = "Not every sentence of an RFC becomes a requirement. This section " +
		"counts the sentences a review left out, by the reason given, so you can check what " +
		"was left out and why."
	rfcLeadClusters = "The RFCs that declare the most gaps. If one of them matters to your " +
		"deployment, its own page names each gap."
	rfcLeadMechanism = "Where the figures come from: the files that hold the requirements " +
		"and the tests, and the command that reproduces the verdict. You do not need this " +
		"section to read the results."
	rfcLeadChecks = "Compliance is checked in several groups. Each line below says what one " +
		"group verifies and whether it passed, and for a group that failed, what that means " +
		"for the figures. The raw findings, written for Ze's contributors, are in the " +
		"collapsed block after the list."
	rfcLeadEnrolled = "Every RFC included in Ze's automatic checks, with its own figures. Open an RFC to " +
		"see each of its requirements and the tests behind it."
	rfcLeadDeclined = "RFCs with a requirement summary that are excluded from the automatic " +
		"checks, with the reason for each exclusion."
)

// rfcLeadHTML renders one section lead.
func rfcLeadHTML(lead string) string {
	return "<p class=\"rfc-lead\">" + html.EscapeString(lead) + "</p>\n"
}

// rfcContributorSummary labels the collapsed block that keeps the raw findings.
const rfcContributorSummary = "For contributors: the raw findings and the commands that fix them"

// rfcCheckLine is one group of checks as the reader meets it.
type rfcCheckLine struct {
	Name     string
	Verifies string
	Failure  string
	Problems int
}

// rfcCheckLines answers one line for every group the gate declares, in the
// gate's order, with the number of findings each raised. Findings that name no
// group get a line of their own, so none of them is counted under a guess.
func rfcCheckLines(gate rfcGate) []rfcCheckLine {
	counts := map[rfc.CheckGroupKey]int{}
	for index := range gate.Findings {
		counts[gate.Findings[index].Check]++
	}
	lines := make([]rfcCheckLine, 0, len(rfc.CheckGroups)+1)
	for _, group := range rfc.CheckGroups {
		lines = append(lines, rfcCheckLine{Name: group.Name,
			Verifies: group.Verifies, Failure: group.Failure, Problems: counts[group.Key]})
	}
	if unnamed := counts[""]; unnamed > 0 {
		lines = append(lines, rfcCheckLine{Name: "Other checks",
			Verifies: "These findings do not name the group of checks that raised them.",
			Failure:  "The contributor detail below states each one.", Problems: unnamed})
	}
	return lines
}

// rfcCheckVerdict states whether one group passed, in words.
func rfcCheckVerdict(line rfcCheckLine) string {
	if line.Problems == 0 {
		return "Passed."
	}
	return "Failed, " + plural(line.Problems, "problem") + "."
}

// rfcCheckLinesHTML renders the plain list of check groups.
func rfcCheckLinesHTML(gate rfcGate) string {
	var out textbuf.Buffer
	out.Str("<ul class=\"rfc-check-groups\">\n")
	for _, line := range rfcCheckLines(gate) {
		tone := rfcToneOK
		if line.Problems > 0 {
			tone = rfcToneBad
		}
		out.Str("<li class=\"rfc-").Str(tone).Str("\"><strong>").Str(html.EscapeString(line.Name)).
			Str(":</strong> ").Str(rfcCheckVerdict(line)).Str(" ").Str(html.EscapeString(line.Verifies))
		if line.Problems > 0 {
			out.Str(" What this means: ").Str(html.EscapeString(line.Failure))
		}
		out.Str("</li>\n")
	}
	out.Str("</ul>\n")
	return out.String()
}

// rfcCheckLinesMirror states the same list.
func rfcCheckLinesMirror(gate rfcGate) string {
	var out textbuf.Buffer
	for _, line := range rfcCheckLines(gate) {
		out.Str("- **").Str(line.Name).Str(":** ").Str(rfcCheckVerdict(line)).Str(" ").Str(line.Verifies)
		if line.Problems > 0 {
			out.Str(" What this means: ").Str(line.Failure)
		}
		out.Byte('\n')
	}
	return out.String()
}
