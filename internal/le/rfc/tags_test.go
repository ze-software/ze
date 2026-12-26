// VALIDATES: spec-le-is-a-ze-binary AC-5 -- every tag reader is called as a
// function, and the carrier table is answered as data.
// PREVENTS: a reader that invents a tag from a place that is not a comment, and
// one that reports "no tags" for a file it could not read. Both are the same
// failure wearing two faces: a claim about evidence that nobody measured.

package rfc

import (
	"slices"
	"strings"
	"testing"

	leaction "github.com/ze-software/ze/internal/le/le/action"
)

func TestAGoTagIsReadAnywhereInTheFile(t *testing.T) {
	src := "package x\n\nfunc a() {\n\t// " + rfcTagMarker + " RFC1-2-3 positive -- inline at the case\n}\n"
	tags, err := scanGoTags(src, "internal/x/x_test.go")
	if err != nil {
		t.Fatalf("ScanGoTags: %v", err)
	}
	if len(tags) != 1 || tags[0].RID != "RFC1-2-3" || tags[0].Polarity != "positive" {
		t.Fatalf("tags: %+v", tags)
	}
	if tags[0].Line != 4 {
		t.Errorf("line = %d, want 4", tags[0].Line)
	}
}

func TestATrailingPeriodOnATagIsPunctuationRatherThanPartOfTheWord(t *testing.T) {
	// godot requires a doc comment's last line to end in a period, so a tag
	// placed last becomes "positive." -- refusing that would make the lint rule
	// and the tag convention contradict each other.
	tags, err := scanGoTags("// "+rfcTagMarker+" RFC1-2-3 negative.\n", "x_test.go")
	if err != nil {
		t.Fatalf("ScanGoTags: %v", err)
	}
	if len(tags) != 1 || tags[0].Polarity != "negative" {
		t.Fatalf("tags: %+v", tags)
	}
}

func TestATagWithoutAPolarityIsRefused(t *testing.T) {
	// A negative-only test passes if the code rejects everything and a
	// positive-only one passes if it accepts everything. Only the pair pins
	// behavior to the requirement, so polarity is never inferred.
	_, err := scanGoTags("// "+rfcTagMarker+" RFC1-2-3\n", "x_test.go")
	if err == nil || !strings.Contains(err.Error(), "has no polarity") {
		t.Errorf("a tag with no polarity was accepted: %v", err)
	}
}

func TestATagWithAnUnknownPolarityIsRefused(t *testing.T) {
	_, err := scanGoTags("// "+rfcTagMarker+" RFC1-2-3 maybe\n", "x_test.go")
	if err == nil || !strings.Contains(err.Error(), "invalid polarity 'maybe'") {
		t.Errorf("an invented polarity was accepted: %v", err)
	}
}

func TestATerminatorBlockBodyIsNotCISyntax(t *testing.T) {
	// A terminator block's body is raw fixture content. Scanning those blocks
	// invents phantom tags.
	src := "name=x\ntmpfs=payload.txt terminator=EOF\n# " + rfcTagMarker + " RFC1-2-3 positive -- payload text\nEOF\n" +
		"# " + rfcTagMarker + " RFC4-5-6 negative -- a real tag\n"
	tags, err := scanCITags(src, "test/plugin/x.ci")
	if err != nil {
		t.Fatalf("ScanCITags: %v", err)
	}
	if len(tags) != 1 || tags[0].RID != "RFC4-5-6" {
		t.Fatalf("tags: %+v", tags)
	}
}

func TestChangedTagsDistinguishesBehaviorFromLayoutAndComments(t *testing.T) {
	const tag = "" + rfcTagMarker + " RFC9999-2-1"
	cases := []struct {
		name, path, oldText, newText string
		changed                      bool
	}{
		{
			name: "behavior", path: "x_test.go",
			oldText: "// " + tag + " positive\nfunc TestOne() { got := 1; _ = got }\n",
			newText: "// " + tag + " positive\nfunc TestOne() { got := 2; _ = got }\n",
			changed: true,
		},
		{
			name: "comment", path: "x_test.go",
			oldText: "// " + tag + " positive\nfunc TestOne() { got := 1; _ = got } // old\n",
			newText: "// " + tag + " positive\nfunc TestOne() { got := 1; _ = got } // clearer\n",
		},
		{
			name: "tag removal", path: "x_test.go",
			oldText: "// " + tag + " positive\nfunc TestOne() {}\n",
			newText: "func TestOne() {}\n", changed: true,
		},
		{
			name: "Go import only", path: "x_test.go",
			oldText: "// " + tag + " positive\nimport \"example/a\"\n",
			newText: "// " + tag + " positive\nimport (\n\t\"example/a\"\n\talias \"example/b\"\n)\n",
		},
		{
			name: "CI comment", path: "x.ci",
			oldText: "# " + tag + " positive\nsend packet\n",
			newText: "# " + tag + " positive\n# clearer reason\nsend packet\n",
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			got := ChangedTags(one.path, one.oldText, one.newText)
			if one.changed && (len(got) != 1 || got[0] != tag) {
				t.Errorf("ChangedTags = %v, want [%s]", got, tag)
			}
			if !one.changed && len(got) != 0 {
				t.Errorf("ChangedTags = %v, want no changed tag", got)
			}
		})
	}
}

func TestTheCarrierTableAnswersOneRowPerRunSuite(t *testing.T) {
	tree := checkoutRoot(t)
	carriers, err := carriers(tree)
	if err != nil {
		t.Fatalf("Carriers: %v", err)
	}

	suites := FunctionalSuites()
	found := map[string]Carrier{}
	for _, one := range carriers {
		found[one.Name] = one
	}
	for _, suite := range suites {
		var name strings.Builder
		name.WriteString("functional-")
		name.WriteString(suite)
		one, held := found[name.String()]
		if !held {
			t.Fatalf("no carrier row for the %s suite", suite)
		}
		if one.Tier != tierVerify {
			t.Errorf("%s: tier = %q, want %q", name.String(), one.Tier, tierVerify)
		}
	}
	if found["functional-unrun"].Tier != tierUnrun {
		t.Errorf("the catch-all row is not unrun: %+v", found["functional-unrun"])
	}
	if found["unit"].Kind != "unit" || found["unit"].Tier != tierVerify {
		t.Errorf("the unit row is %+v", found["unit"])
	}
}

func TestTheFirstMatchingCarrierWinsAndTheIncubatorIsSkipped(t *testing.T) {
	carriers, err := carriers(checkoutRoot(t))
	if err != nil {
		t.Fatalf("Carriers: %v", err)
	}
	cases := []struct {
		path, want string
		held       bool
	}{
		{path: "internal/x/x_test.go", want: "unit", held: true},
		{path: "internal/rfc/audit_test.go", want: "unit", held: true},
		{path: "internal/le/rfc/audit_test.go", held: false},
		{path: "test/plugin/x.ci", want: "functional-plugin", held: true},
		{path: "test/nosuite/x.ci", want: "functional-unrun", held: true},
		{path: "test/editor/x.et", want: "editor-editor", held: true},
		{path: "test/nosuite/x.et", want: "editor-unrun", held: true},
		{path: "test/exabgp-compat/x.ci", want: "functional-exabgp", held: true},
		{path: "internal/le/interoplab/bgp/scenario_test.go", want: "unit", held: true},
		{path: "internal/le/interoplab/new/scenario_test.go", want: "interop-unrun", held: true},
		{path: "test/draft/x.ci", held: false},
		{path: "internal/x/x.go", held: false},
	}
	for _, one := range cases {
		t.Run(one.path, func(t *testing.T) {
			carrier, held := CarrierFor(one.path, carriers)
			if held != one.held {
				t.Fatalf("CarrierFor(%q) held=%v, want %v", one.path, held, one.held)
			}
			if held && carrier.Name != one.want {
				t.Errorf("CarrierFor(%q) = %q, want %q", one.path, carrier.Name, one.want)
			}
		})
	}
}

// VALIDATES: a `.ci` written under test/bfd/, test/dhcp/ or test/vrrp/ resolves
// to that suite's own verify-tier carrier, so an RFC requirement bound there is
// counted rather than refused.
// PREVENTS: the state these three suites were added to end
// (plan/learned/006-rfc-evidence-oracle-selection-rule.md):
// 206 gated MUSTs across RFC 5880/5881/5883, RFC 5798 and RFC 2131/2132 whose
// only reachable carrier was `functional-unrun`, because the run list named no
// suite that boots their subsystem. A suite dropped from
// internal/le/test/functional.Gating takes the tier away again, and this test is
// what says so.
func TestTheBFDDHCPAndVRRPSuitesCarryAVerifyTier(t *testing.T) {
	carriers, err := carriers(checkoutRoot(t))
	if err != nil {
		t.Fatalf("Carriers: %v", err)
	}
	for _, one := range []struct{ path, want string }{
		{path: "test/bfd/x.ci", want: "functional-bfd"},
		{path: "test/dhcp/x.ci", want: "functional-dhcp"},
		{path: "test/vrrp/x.ci", want: "functional-vrrp"},
	} {
		t.Run(one.path, func(t *testing.T) {
			carrier, held := CarrierFor(one.path, carriers)
			if !held {
				t.Fatalf("CarrierFor(%q) found no carrier at all", one.path)
			}
			if carrier.Name != one.want {
				t.Fatalf("CarrierFor(%q) = %q, want %q", one.path, carrier.Name, one.want)
			}
			if carrier.Tier != tierVerify {
				t.Errorf("CarrierFor(%q) tier = %q, want %q: a tag here would be refused",
					one.path, carrier.Tier, tierVerify)
			}
			if carrier.Kind != kindFunctional {
				t.Errorf("CarrierFor(%q) kind = %q, want %q", one.path, carrier.Kind, kindFunctional)
			}
		})
	}
}

func TestOnlyAScheduledWorkflowGrantsANightlyTier(t *testing.T) {
	sources := map[string]string{
		"nightly.yml": "on:\n  schedule:\n    - cron: '0 3 * * *'\njobs:\n  a:\n    steps:\n      - run: ./le test integration interop\n",
		"push.yml":    "on:\n  push:\njobs:\n  a:\n    steps:\n      - run: ./le test integration interop-ipsec\n",
	}
	got := scheduledActionsFrom(sources)
	if got["test integration/interop"] != "nightly.yml" {
		t.Errorf("a scheduled action is not credited: %v", got)
	}
	if _, held := got["test integration/interop-ipsec"]; held {
		t.Errorf("a push-only action was credited as nightly: %v", got)
	}
}

// VALIDATES: a scheduled workflow that runs an interop lab through `./le test
// qemu docker-lab lab "<le words>"` credits that lab's action, reading the
// docker-lab wrapper from the live `test qemu` registry (linked by rfc) and
// the nested interop command from interopTrees (internal/le/interoplab/suites).
// PREVENTS: moving the Docker labs into the Ze-kernel guest (owner D-6) from
// dropping every interop tree to unrun, which refuses each of its RFC tags.
func TestALabRunInsideTheDockerLabGuestIsScheduled(t *testing.T) {
	sources := map[string]string{
		"nightly.yml": "on:\n  schedule:\n    - cron: '0 3 * * *'\njobs:\n  a:\n    steps:\n" +
			"      - run: ./le test qemu docker-lab lab \"test integration interop-ipsec\"\n",
	}
	got := scheduledActionsFrom(sources)
	if got["test integration/interop-ipsec"] != "nightly.yml" {
		t.Errorf("the lab inside docker-lab is not credited: %v", got)
	}
	if got["test qemu/docker-lab"] != "nightly.yml" {
		t.Errorf("the docker-lab action itself is not credited: %v", got)
	}
}

func TestTheFirstScheduledWorkflowNamingAnActionIsTheOneRecorded(t *testing.T) {
	// First wins in sorted workflow order, so filesystem listing order cannot
	// change which scheduled pipeline the ledger names.
	sources := map[string]string{
		"b-nightly.yml": "on:\n  schedule:\n    - cron: '0 3 * * *'\njobs:\n  a:\n    steps:\n      - run: ./le test integration interop\n",
		"a-nightly.yml": "on:\n  schedule:\n    - cron: '0 4 * * *'\njobs:\n  a:\n    steps:\n      - run: ./le test integration interop\n",
	}
	if got := scheduledActionsFrom(sources)["test integration/interop"]; got != "a-nightly.yml" {
		t.Errorf("the action is credited to %q, want the first workflow in order", got)
	}
}

func TestACommentedOutCommandGrantsNothing(t *testing.T) {
	sources := map[string]string{
		"nightly.yml": "on:\n  schedule:\n    - cron: '0 3 * * *'\njobs:\n  a:\n    steps:\n      # - run: ./le test integration interop\n",
	}
	if got := scheduledActionsFrom(sources); len(got) != 0 {
		t.Errorf("a commented-out command granted a tier: %v", got)
	}
}

func TestNativeActionsInWorkflowCommands(t *testing.T) {
	cases := []struct {
		name, src string
		want      []string
	}{
		{"one action", "run: ./le test integration interop\n", []string{"test integration/interop"}},
		{"a wrapper", "run: sudo ./le rfc check\n", []string{"rfc/check"}},
		{"a chain", "run: ./le rfc check && ./le doc check all\n", []string{"rfc/check", "doc check/all"}},
		{"a quoted scalar", "- \"./le arch tier check\"\n", []string{"arch tier/check"}},
		{"arguments do not change identity", "run: ./le verify current fast\n", []string{"verify/current"}},
		{"no native action", "run: echo a\n", nil},
		{
			"a lab run through a wrapper is run",
			"run: ./le test qemu docker-lab lab \"test integration interop\" timeout 3600\n",
			[]string{"test qemu/docker-lab", "test integration/interop"},
		},
		{
			"a wrapper with no lab runs only itself",
			"run: ./le test qemu docker-lab timeout 600\n",
			[]string{"test qemu/docker-lab"},
		},
		{
			"a value that is not le words is not a command",
			"run: ./le test qemu run command \"le test integration interop\"\n",
			[]string{"test qemu/run"},
		},
		{
			"a three-word command is the longest registered prefix",
			"run: ./le setup docker kernel check ze tmp\n",
			[]string{"setup docker kernel/check"},
		},
		{
			"a line that opens with no verb runs the default action",
			"run: ./le repo bootstraps\n",
			[]string{"repo bootstraps/check"},
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			registered := func(name string) bool {
				return name == "doc check" || name == "test integration" || name == "arch tier" || name == "test qemu" ||
					name == "setup" || name == "setup docker kernel" || name == "repo bootstraps"
			}
			actions := func(command string) (leaction.List, bool) {
				if command == "test qemu" {
					return leaction.List{Actions: []leaction.Row{
						{Verb: "docker-lab", Parameters: []leaction.Parameter{{Keyword: "lab", Kind: leaction.KindWords}}},
						{Verb: "run"},
					}}, true
				}
				if command == "repo bootstraps" {
					return leaction.List{Actions: []leaction.Row{{Verb: "check", Default: true}}}, true
				}
				return leaction.List{}, false
			}
			got := nativeActionsIn(one.src, registered, actions)
			if !slices.Equal(got, one.want) {
				t.Fatalf("NativeActionsIn(%q) = %v, want %v", one.src, got, one.want)
			}
		})
	}
}

func TestAWorkflowDirectoryTheGateCannotReadIsRefused(t *testing.T) {
	// Not knowing what CI runs is a different fact from CI running nothing, and
	// answering "everything runs" there would credit evidence to a pipeline
	// nobody confirmed.
	_, err := scheduledWorkflowActions(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "cannot read the workflow directory") {
		t.Errorf("an absent workflow directory was read as empty: %v", err)
	}
}

// VALIDATES: a carrier's `terminator=` block holds a fixture rather than an
// assertion, so moving that fixture out of the file changes no RFC-tagged
// behavior, while any edit to the carrier's own directives still does.
// PREVENTS: the owner-approval gate demanding a ruling on a fixture move, and
// the opposite failure of a weakened assertion slipping through beside one.
func TestACarrierFixtureBlockIsNotTestedBehavior(t *testing.T) {
	const head = "# " + rfcTagMarker + " RFC4271-5.1.4-1 positive\n" +
		"cmd=start\n" +
		"expect=bgp:conn=1:seq=1:hex=FFFF\n"
	embedded := head +
		"tmpfs=probe.run:mode=755:terminator=EOF_PROBE\n" +
		"#!/usr/bin/env python3\n" +
		"runtime_fail('the fixture asserts here')\n" +
		"EOF_PROBE\n"
	compiled := head +
		"tmpfs=probe.run:mode=755:terminator=EOF_PROBE\n" +
		"run \"le test fixture plugin/probe\"\n" +
		"EOF_PROBE\n"

	if tags := ChangedTags("test/plugin/probe.ci", embedded, compiled); len(tags) != 0 {
		t.Errorf("moving a fixture out of the block reported %v, want no change", tags)
	}

	weakened := strings.Replace(compiled,
		"expect=bgp:conn=1:seq=1:hex=FFFF\n", "", 1)
	if tags := ChangedTags("test/plugin/probe.ci", embedded, weakened); len(tags) == 0 {
		t.Error("dropping an expect= directive reported no change, so a weakened assertion needs no approval")
	}

	retagged := strings.Replace(compiled,
		"# "+rfcTagMarker+" RFC4271-5.1.4-1 positive\n", "", 1)
	if tags := ChangedTags("test/plugin/probe.ci", embedded, retagged); len(tags) == 0 {
		t.Error("dropping the RFC tag itself reported no change")
	}
}

// rfcTagMarker is the tag word spelled in two pieces so that this package's own
// FIXTURES are not read as tags when a tree walk scans these test files.
//
// A fixture here is Go or .ci source held in a string, and it must contain a
// real tag for the scanner under test to find. Written whole, that literal also
// makes the test file itself a tag carrier: `IsTagCarrier` and `rfcTagPattern`
// (`internal/le/commit/rfcchange.go`) read a file's TEXT, so every edit to this
// file demanded owner approval for requirement ids that name no RFC. The same
// idiom guards `staleLeReferences` against its own corpus in
// `internal/le/contract_test.go`.
const rfcTagMarker = "RFC requi" + "rement:"

// VALIDATES: AC-4 -- `gap` in the polarity's place parses as a gap tag with no
// polarity and keeps its claim; a word that is neither polarity nor `gap` stays
// refused, and the refusal names `gap` as the third word it accepts.
// PREVENTS: a marker word that swallows the claim, or one that widens the
// closed polarity set so any other word parses.
func TestParseTagGapMarker(t *testing.T) {
	tag, err := parseTagRest("RFC1-1-1 gap -- the speaker sends it", "x_test.go:3")
	if err != nil {
		t.Fatalf("gap tag refused: %v", err)
	}
	if !tag.Gap || tag.Polarity != "" || tag.RID != "RFC1-1-1" || tag.Claim != "-- the speaker sends it" {
		t.Fatalf("gap tag parsed as %+v", tag)
	}
	proof, err := parseTagRest("RFC1-1-1 positive -- sends it", "x_test.go:4")
	if err != nil || proof.Gap {
		t.Fatalf("positive tag parsed as %+v, %v", proof, err)
	}
	_, err = parseTagRest("RFC1-1-1 gaps -- sends it", "x_test.go:5")
	if err == nil || !strings.Contains(err.Error(), "invalid polarity 'gaps'") || !strings.Contains(err.Error(), "'gap'") {
		t.Fatalf("an unknown second word answered %v, want a refusal naming 'gap'", err)
	}
}
