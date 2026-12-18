// VALIDATES: a contract Ze obeys that someone else wrote, neither an RFC nor
// an Internet-Draft (sFlow v5, ONIE's NOS interface), is its own document
// class: it leaves every RFC figure for the separate bucket, it is never a
// required use-case member, its keyword register is read from its extraction,
// its summary names where its text comes from, and a missing text is fetched
// from that place rather than from the RFC Editor.
// PREVENTS: sFlow v5 counted as a published RFC, a contract listed as a
// release-profile obligation, a contract written in lowercase "must" never
// read as MUST, and a refusal that sends a contract's author to rfc-editor.org.

package rfc

import (
	"strings"
	"testing"
)

// contractStem is a fixture contract: no rfc<digits> stem and no draft- one.
const contractStem = "example-contract"

// contractURL is the Authoritative URL the fixture contract summary names.
const contractURL = "https://example.org/contract/spec.txt"

// contractMetaHead is a summary Meta table that ParseMeta accepts for any stem,
// without the contract source rows: the cases add the rows they test.
const contractMetaHead = "# Example contract\n\n## Meta\n\n| Field | Value |\n|--|--|\n| Title | Example contract |\n" +
	"| Use cases | - |\n| Optional use cases | - |\n" +
	"| Enrolment | enrolled |\n| Enrolment reason | gated |\n" +
	"| Implementation | ze |\n| Implementation reason | the fixture Go answers it |\n" +
	"| Support | - |\n| Aggregate | drafts |\n"

// TestContractStemIsNeitherRFCNorDraft checks the one classification every
// reader takes: a stem of rfc and digits is an RFC, a draft- stem is a draft,
// and every other stem is a contract, which ImplementsRFC refuses however its
// summary enrolls it. Method: the three predicates over one stem of each class,
// and ImplementsRFC over an enrolled ze summary with a public row.
func TestContractStemIsNeitherRFCNorDraft(t *testing.T) {
	cases := []struct {
		stem                 string
		rfc, draft, contract bool
	}{
		{"rfc4271", true, false, false},
		{"rfc1", true, false, false},
		{"draft-ietf-idr-widget-03", false, true, false},
		{"sflow-v5", false, false, true},
		{contractStem, false, false, true},
		{"rfc", false, false, true},
		{"rfc4271bis", false, false, true},
	}
	for _, one := range cases {
		if got := IsRFC(one.stem); got != one.rfc {
			t.Errorf("IsRFC(%q) = %v, want %v", one.stem, got, one.rfc)
		}
		if got := IsDraft(one.stem); got != one.draft {
			t.Errorf("IsDraft(%q) = %v, want %v", one.stem, got, one.draft)
		}
		if got := IsContract(one.stem); got != one.contract {
			t.Errorf("IsContract(%q) = %v, want %v", one.stem, got, one.contract)
		}
	}
	enrolled := Meta{Enrolment: enrolmentEnrolled, Implementation: implementationZe, Aggregate: "drafts", Row: true}
	if ImplementsRFC("sflow-v5", &enrolled) {
		t.Error("ImplementsRFC(sflow-v5) = true, want false: a contract is not an RFC")
	}
	if !ImplementsRFC("rfc1", &enrolled) {
		t.Error("ImplementsRFC(rfc1) = false, want true")
	}
}

// TestImplementedSectionsCountContractsApartFromRFCs checks that an enrolled
// contract's rows leave every RFC figure and count in the separate bucket
// beside the drafts. Method: ImplementedSectionsOf over one RFC and one
// contract, both walked and enrolled with a public row; the RFC figures must
// be the RFC's alone and the separate bucket must hold the contract.
func TestImplementedSectionsCountContractsApartFromRFCs(t *testing.T) {
	enrolledZe := Meta{Enrolment: enrolmentEnrolled, Implementation: implementationZe, Aggregate: "bgp-core", Row: true}
	enrolledContract := Meta{Enrolment: enrolmentEnrolled, Implementation: implementationZe, Aggregate: "drafts", Row: true}
	metas := map[string]Meta{"rfc1": enrolledZe, contractStem: enrolledContract}
	prefix := Prefix(contractStem)
	requirements := []Requirement{
		{RFC: "rfc1", RID: "RFC1-1-1", Level: levelMust},
		{RFC: "rfc1", RID: "RFC1-1-2", Level: levelMust},
		{RFC: contractStem, RID: prefix + "-x-1", Level: levelMust},
		{RFC: contractStem, RID: prefix + "-x-2", Level: levelMust},
		{RFC: contractStem, RID: prefix + "-x-3", Level: levelMust},
	}
	walked := map[string]bool{"rfc1": true, contractStem: true}
	proven := map[string]bool{"RFC1-1-1": true, prefix + "-x-1": true, prefix + "-x-2": true}
	got, err := sectionsOver(t, metas, requirements, walked, proven)
	if err != nil {
		t.Fatalf("ImplementedSectionsOf: %v", err)
	}
	if got.RFCs != 1 || got.Inspected != 1 || got.MustInspected != 2 {
		t.Errorf("RFC counts = (RFCs=%d Inspected=%d MustInspected=%d), want (1, 1, 2): the contract is no RFC",
			got.RFCs, got.Inspected, got.MustInspected)
	}
	if got.Sections.Must.Kept != 2 || got.Sections.Must.ZeProven != 1 {
		t.Errorf("RFC sections = %+v, want Kept=2 ZeProven=1: no contract row enters an RFC figure", got.Sections.Must)
	}
	if got.Drafts.Drafts != 1 || got.Drafts.Inspected != 1 || got.Drafts.MustInspected != 3 {
		t.Errorf("separate counts = (Drafts=%d Inspected=%d MustInspected=%d), want (1, 1, 3): the contract",
			got.Drafts.Drafts, got.Drafts.Inspected, got.Drafts.MustInspected)
	}
	if got.Drafts.Sections.Must.Kept != 3 || got.Drafts.Sections.Must.ZeProven != 2 {
		t.Errorf("separate sections = %+v, want Kept=3 ZeProven=2", got.Drafts.Sections.Must)
	}
}

// TestContractRefusedAsRequiredUseCase checks that a contract, like a draft,
// cannot be a required member of a use-case or release profile, and may still
// be an optional one. Method: checkUseCases over a contract stem with a
// required and with an optional use case.
func TestContractRefusedAsRequiredUseCase(t *testing.T) {
	profiles := Profiles{UseCases: map[string]UseCase{"ddos-flowspec": {Name: "ddos-flowspec", Release: true}}}
	where := "standards/rfc/short/" + contractStem + ".md"
	required := Meta{UseCases: []string{"ddos-flowspec"}}
	err := checkUseCases(contractStem, &required, profiles, where)
	if err == nil {
		t.Fatal("a contract listed in required Use cases was not refused")
	}
	for _, want := range []string{where, contractStem, "not an RFC", "| Use cases | - |"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not name %q", err, want)
		}
	}
	optional := Meta{OptionalUseCases: []string{"ddos-flowspec"}}
	if err := checkUseCases(contractStem, &optional, profiles, where); err != nil {
		t.Errorf("a contract listed as an optional use case was refused: %v", err)
	}
}

// TestKeywordRegisterOfReadsAContractFromItsExtraction checks the owner rule's
// objective for a contract: a document written in lowercase obligation
// language has its "must" read as MUST. Goal: a contract whose extraction signs
// prose and whose text never adopts BCP 14 reads lowercase; one whose text
// adopts it, or with no extraction, reads upper case; a draft that signs prose
// is unchanged. Method: KeywordRegisterOf over a fixture checkout holding each.
func TestKeywordRegisterOfReadsAContractFromItsExtraction(t *testing.T) {
	tree := t.TempDir()
	prose := `{"register": "prose"}`
	lowercase := "4. Agent\n\n   The agent must send the datagram.\n"
	adopts := "1. Conventions\n\n   The key words are to be interpreted as described in RFC 2119.\n"
	writeRegisterFixture(t, tree, "example-prose", prose, lowercase)
	writeRegisterFixture(t, tree, "example-adopts", prose, adopts)
	writeRegisterFixture(t, tree, "example-unwalked", "", lowercase)
	writeRegisterFixture(t, tree, "draft-example-widget-01", prose, lowercase)
	cases := []struct {
		stem string
		want KeywordRegister
	}{
		{"example-prose", registerLowercase},
		{"example-adopts", registerUpperCase},
		{"example-unwalked", registerUpperCase},
		{"draft-example-widget-01", registerUpperCase},
	}
	for _, one := range cases {
		got, err := KeywordRegisterOf(tree, one.stem)
		if err != nil {
			t.Errorf("KeywordRegisterOf(%q) refused: %v", one.stem, err)
			continue
		}
		if got != one.want {
			t.Errorf("KeywordRegisterOf(%q) = %d, want %d", one.stem, got, one.want)
		}
	}
}

// TestContractSummaryOwesItsSource checks that the Meta reader refuses a
// contract summary that does not say where its text comes from, and accepts
// one that does, while an RFC summary owes no such row. Method: summaryMetas
// over a fixture checkout holding one summary per case.
func TestContractSummaryOwesItsSource(t *testing.T) {
	revision := "| Source revision | Version 2, March 2024 |\n"
	url := "| Authoritative URL | " + contractURL + " |\n"
	cases := []struct {
		name, stem, rows string
		wants            []string
	}{
		{"no source rows", "example-bare", "", []string{"Authoritative URL", "Source revision", "standards/rfc/short/example-bare.md"}},
		{"no revision", "example-unrevised", url, []string{"Source revision"}},
		{"no url", "example-unlocated", revision, []string{"Authoritative URL"}},
		{"a dash for the url", "example-dashed", "| Authoritative URL | - |\n" + revision, []string{"Authoritative URL"}},
		{"a relative url", "example-relative", "| Authoritative URL | contract/spec.txt |\n" + revision,
			[]string{"Authoritative URL", "contract/spec.txt"}},
		{"a dash for the revision", "example-undated", url + "| Source revision | - |\n", []string{"Source revision"}},
		{"every row", "example-whole", url + revision + "| Source capture | verbatim |\n", nil},
		{"url and revision", "example-plain", url + revision, nil},
		{"an rfc with no source rows", "rfc9999", "", nil},
	}
	tree := t.TempDir()
	files := map[string]string{}
	stems := map[string]bool{}
	for _, one := range cases {
		files["standards/rfc/short/"+one.stem+".md"] = contractMetaHead + one.rows
		stems[one.stem] = true
	}
	writeFixtureFiles(t, tree, files)
	profiles := Profiles{Aggregates: map[string]Aggregate{"drafts": {Name: "drafts"}}}
	metas, problems, err := summaryMetas(tree, stems, profiles)
	if err != nil {
		t.Fatalf("summaryMetas: %v", err)
	}
	for _, one := range cases {
		problem, refused := problems[one.stem]
		if len(one.wants) == 0 {
			if refused {
				t.Errorf("%s: refused: %s", one.name, problem)
			}
			continue
		}
		if !refused {
			t.Errorf("%s: accepted, want a refusal naming %q", one.name, one.wants)
			continue
		}
		for _, want := range one.wants {
			if !strings.Contains(problem, want) {
				t.Errorf("%s: refusal %q does not name %q", one.name, problem, want)
			}
		}
	}
	whole := metas["example-whole"]
	if whole.AuthoritativeURL != contractURL || whole.SourceRevision != "Version 2, March 2024" ||
		whole.SourceCapture != "verbatim" {
		t.Errorf("example-whole read as URL %q, revision %q, capture %q", whole.AuthoritativeURL,
			whole.SourceRevision, whole.SourceCapture)
	}
}

// TestMissingContractTextNamesItsAuthoritativeURL checks that the refusals of
// a stem with no source text send a contract's author to the URL its summary
// names, never to the RFC Editor or the drafts directory, while an RFC's still
// name the RFC Editor. Method: checkEnrolment and checkRowQuotes over a fixture
// checkout holding a contract summary with an Authoritative URL, one without
// a summary, and no source text for any stem.
func TestMissingContractTextNamesItsAuthoritativeURL(t *testing.T) {
	tree := t.TempDir()
	writeFixtureFiles(t, tree, map[string]string{"standards/rfc/short/" + contractStem + ".md": contractMetaHead +
		"| Authoritative URL | " + contractURL + " |\n| Source revision | Version 2 |\n"})
	contractText := "standards/rfc/full/" + contractStem + ".txt"

	enrolment := checkEnrolment(tree, map[string]bool{contractStem: true}, map[string]bool{contractStem: true},
		map[string]bool{contractStem: true}, map[string]bool{contractStem: true})
	if len(enrolment) != 1 {
		t.Fatalf("checkEnrolment answered %d finding(s), want the one missing text: %q", len(enrolment), enrolment)
	}
	quotes := checkRowQuotes(newEvidenceReader(tree), []Requirement{{RFC: contractStem, RID: Prefix(contractStem) + "-x-1",
		Text: "The agent must send the datagram at once (§x)", Section: "x"}})
	if len(quotes) != 1 {
		t.Fatalf("checkRowQuotes answered %d refusal(s), want one: %q", len(quotes), quotes)
	}
	for label, message := range map[string]string{"enrolment": enrolment[0], "row quote": quotes[0]} {
		for _, want := range []string{contractURL, contractText} {
			if !strings.Contains(message, want) {
				t.Errorf("%s refusal omits %q: %q", label, want, message)
			}
		}
		for _, wrong := range []string{"rfc-editor.org", "datatracker", "standards/rfc/drafts/"} {
			if strings.Contains(message, wrong) {
				t.Errorf("%s refusal sends a contract's author to %q: %q", label, wrong, message)
			}
		}
	}

	unsummarised := checkEnrolment(tree, map[string]bool{"example-unsummarised": true},
		map[string]bool{"example-unsummarised": true}, map[string]bool{"example-unsummarised": true},
		map[string]bool{"example-unsummarised": true})
	if len(unsummarised) != 1 || !strings.Contains(unsummarised[0], "Authoritative URL") ||
		strings.Contains(unsummarised[0], "rfc-editor.org") {
		t.Errorf("a contract whose summary cannot be read answered %q, want one refusal naming the "+
			"`Authoritative URL` row and not the RFC Editor", unsummarised)
	}

	rfcEnrolment := checkEnrolment(tree, map[string]bool{"rfc7777": true}, map[string]bool{"rfc7777": true},
		map[string]bool{"rfc7777": true}, map[string]bool{"rfc7777": true})
	if len(rfcEnrolment) != 1 || !strings.Contains(rfcEnrolment[0], "https://www.rfc-editor.org/rfc/rfc7777.txt") {
		t.Errorf("an RFC with no text answered %q, want one refusal naming its RFC Editor URL", rfcEnrolment)
	}
}
