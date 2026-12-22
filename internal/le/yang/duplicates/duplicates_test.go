// Design: docs/architecture/le-tooling.md -- the duplicate YANG declaration check
// Related: duplicates.go -- the check these fixtures drive

// VALIDATES: `le yang duplicates check` reports a declaration written twice in
// the shipped modules, across modules and inside one, and names both places.
// PREVENTS: a copied typedef, grouping, leaf or enumeration coming back after
// the copies were replaced with shared definitions.
package yangduplicates

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// fixtureModule wraps body in a module that imports ze-extensions as ze and
// ze-types as zt, which every fixture tree may name without holding them.
func fixtureModule(name, body string) string {
	var tb textbuf.Buffer
	return tb.Str("module ").Str(name).Str(" {\n  namespace \"urn:").Str(name).Str("\";\n  prefix self;\n").
		Str("  import ze-extensions { prefix ze; }\n  import ze-types { prefix zt; }\n").
		Str(body).Str("\n}\n").String()
}

// writeModule writes one source file under root.
func writeModule(t *testing.T, root, relative, text string) {
	t.Helper()
	filename := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(filename), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeTree writes each module at internal/component/<name>/yang/<name>.yang,
// or at the path its key holds when the key is a path.
func writeTree(t *testing.T, modules map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range modules {
		relative := name
		if !strings.Contains(name, "/") {
			relative = "internal/component/" + name + "/yang/" + name + ".yang"
		}
		module := strings.TrimSuffix(filepath.Base(relative), ".yang")
		writeModule(t, root, relative, fixtureModule(module, body))
	}
	return root
}

func checkTree(t *testing.T, modules map[string]string, exceptions ...exception) Report {
	t.Helper()
	report, err := Check(writeTree(t, modules), exceptions)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// wantFindings compares each finding, as its kind and declaration identities,
// with want, in order.
func wantFindings(t *testing.T, report Report, want ...[]string) {
	t.Helper()
	got := make([][]string, 0, len(report.Findings))
	for _, finding := range report.Findings {
		row := []string{finding.Kind.String()}
		for _, place := range finding.Declarations {
			row = append(row, place.Declaration)
		}
		got = append(got, row)
	}
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Fatalf("findings = %q\nwant %q", got, want)
	}
}

const portLeaf = `leaf port { type uint16 { range "1..65535"; } description "TCP port."; }`

func TestDuplicateLeafAcrossModules(t *testing.T) {
	report := checkTree(t, map[string]string{
		"alpha": "container server { " + portLeaf + " }",
		"beta":  "container client { " + portLeaf + " }",
	})
	wantFindings(t, report, []string{"duplicate",
		"alpha: container server / leaf port", "beta: container client / leaf port"})

	text := report.Text()
	for _, want := range []string{
		"internal/component/alpha/yang/alpha.yang:6:20",
		"internal/component/beta/yang/beta.yang:6:20",
		"why: ", "fix: ", allowlistFile,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the message lacks %q:\n%s", want, text)
		}
	}
	if !strings.HasSuffix(text, "\n./le yang duplicates check\n") {
		t.Errorf("the message does not end with the command to run:\n%s", text)
	}
}

func TestDuplicateWithinOneModule(t *testing.T) {
	report := checkTree(t, map[string]string{
		"alpha": "container server { " + portLeaf + " }\ncontainer client { " + portLeaf + " }",
	})
	wantFindings(t, report, []string{"duplicate",
		"alpha: container server / leaf port", "alpha: container client / leaf port"})
}

func TestEveryDeclarationKindIsCompared(t *testing.T) {
	const help = `description "Same meaning.";`
	for name, declaration := range map[string]string{
		"leaf same":      "leaf same { type string; " + help + " }",
		"leaf-list same": "leaf-list same { type string; " + help + " }",
		"container same": "container same { presence \"on\"; " + help + " }",
		"list same":      "list same { key name; leaf name { type string; } " + help + " }",
		"typedef same":   "typedef same { type string { length \"1..9\"; } " + help + " }",
		"grouping same":  "grouping same { leaf inner { type string; } " + help + " }",
	} {
		t.Run(name, func(t *testing.T) {
			report := checkTree(t, map[string]string{"alpha": declaration, "beta": declaration})
			wantFindings(t, report, []string{"duplicate", "alpha: " + name, "beta: " + name})
		})
	}
}

// The two spellings differ in quoting, concatenation, line breaks, import
// prefix and the order of statements whose order carries no meaning.
func TestNormalizedSpellingsAreTheSameDeclaration(t *testing.T) {
	root := writeTree(t, map[string]string{
		"alpha": `leaf edge {
  type leafref { path "/zt:top/zt:name"; }
  must "../zt:kind = 'zt:x'";
  must "../zt:other";
  description "Names the
               edge.";
  ze:help "One line.";
}
leaf size { type uint8 { range "1 .. 9 | 20"; } }`,
	})
	writeModule(t, root, "internal/component/beta/yang/beta.yang", `module beta {
  namespace "urn:beta"; prefix b;
  import ze-types { prefix types; }
  import ze-extensions { prefix ext; }
  leaf edge {
    ext:help 'One ' + 'line.';
    description "Names the edge.";
    must "../types:other";
    must "../types:kind = 'zt:x'";
    type leafref { path '/types:top/types:name'; }
  }
  leaf size { type uint8 { range "1..9|20"; } }
}`)
	report, err := Check(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantFindings(t, report,
		[]string{"duplicate", "alpha: leaf edge", "beta: leaf edge"},
		[]string{"duplicate", "alpha: leaf size", "beta: leaf size"})
}

// Each pair differs in one thing that carries meaning, so nothing is reported.
func TestDifferentMeaningIsNotADuplicate(t *testing.T) {
	for name, pair := range map[string][2]string{
		"description": {
			`leaf port { type uint16; description "Local port."; }`,
			`leaf port { type uint16; description "Peer port."; }`},
		"help": {
			`container link { presence "on"; ze:help "Local link."; }`,
			`container link { presence "on"; ze:help "Peer link."; }`},
		"name": {
			`leaf local { type uint16; description "A port."; }`,
			`leaf remote { type uint16; description "A port."; }`},
		"enum help": {
			`leaf mode { type enumeration { enum on { description "Sends."; } } description "A."; }`,
			`leaf mode { type enumeration { enum on { description "Reads."; } } description "B."; }`},
		"enum order": {
			`leaf mode { type enumeration { enum a; enum b; } description "A."; }`,
			`leaf mode { type enumeration { enum b; enum a; } description "B."; }`},
		"pattern spacing": {
			`leaf word { type string { pattern "a b"; } }`,
			`leaf word { type string { pattern "a  b"; } }`},
		"local typedef of the same name": {
			`typedef id { type uint8; } leaf key { type id; }`,
			`typedef id { type uint16; } leaf key { type id; }`},
	} {
		t.Run(name, func(t *testing.T) {
			wantFindings(t, checkTree(t, map[string]string{"alpha": pair[0], "beta": pair[1]}))
		})
	}
}

// The order of data children carries meaning, so the containers differ and
// each child is still a copy of the other module's child.
func TestReorderedChildrenReportOnlyTheChildren(t *testing.T) {
	report := checkTree(t, map[string]string{
		"alpha": `container pair { leaf a { type int8; } leaf b { type int16; } }`,
		"beta":  `container pair { leaf b { type int16; } leaf a { type int8; } }`,
	})
	wantFindings(t, report,
		[]string{"duplicate", "alpha: container pair / leaf a", "beta: container pair / leaf a"},
		[]string{"duplicate", "alpha: container pair / leaf b", "beta: container pair / leaf b"})
}

func TestOnlyTheOutermostDuplicateIsReported(t *testing.T) {
	block := `container timers { container inner { ` + portLeaf + ` leaf mode { type enumeration { enum on; } } } }`
	report := checkTree(t, map[string]string{"alpha": block, "beta": block})
	wantFindings(t, report, []string{"duplicate", "alpha: container timers", "beta: container timers"})
}

// A copy outside the duplicated block is not explained by the block, so it is
// reported against one representative of the block and not against each copy.
func TestACopyOutsideTheDuplicatedBlockIsReported(t *testing.T) {
	block := `container timers { ` + portLeaf + ` }`
	report := checkTree(t, map[string]string{"alpha": block, "beta": block, "gamma": portLeaf})
	wantFindings(t, report,
		[]string{"duplicate", "alpha: container timers", "beta: container timers"},
		[]string{"duplicate", "alpha: container timers / leaf port", "gamma: leaf port"})
}

// A typedef is written twice when its name and constraints agree, whatever its
// description says, or when everything but its name agrees.
func TestTypedefIsComparedByNameOrByWholeBody(t *testing.T) {
	report := checkTree(t, map[string]string{
		"alpha": `typedef weight { type uint8 { range "1..9"; } description "Path weight."; }
typedef hop { type uint16 { range "1..9"; } description "Hop count."; }`,
		"beta": `typedef weight { type uint8 { range "1..9"; } description "Route weight."; }
typedef hops { type uint16 { range "1..9"; } description "Hop count."; }
typedef other { type uint16 { range "1..9"; } description "Another meaning."; }`,
	})
	wantFindings(t, report,
		[]string{"duplicate", "alpha: typedef weight", "beta: typedef weight"},
		[]string{"duplicate", "alpha: typedef hop", "beta: typedef hops"})
}

func TestInlineEnumerationIsCompared(t *testing.T) {
	const enumeration = `type enumeration { enum on { description "Sends."; } enum off { description "Stops."; } }`
	report := checkTree(t, map[string]string{
		"alpha": `leaf send { ` + enumeration + ` description "A."; }`,
		"beta":  `leaf receive { ` + enumeration + ` description "B."; }`,
	})
	wantFindings(t, report, []string{"duplicate",
		"alpha: leaf send / type enumeration", "beta: leaf receive / type enumeration"})
}

func TestDefinitionThatExistsIsNamedInTheFix(t *testing.T) {
	const enumeration = `type enumeration { enum on; enum off; }`
	report := checkTree(t, map[string]string{
		"alpha": "grouping port-leaf { description \"One port.\"; " + portLeaf + " }\n" +
			"typedef switch { " + enumeration + " }",
		"beta": "container server { " + portLeaf + " leaf state { " + enumeration + " } }",
	})
	wantFindings(t, report,
		[]string{"duplicate", "alpha: grouping port-leaf / leaf port", "beta: container server / leaf port"},
		[]string{"duplicate", "alpha: typedef switch / type enumeration",
			"beta: container server / leaf state / type enumeration"})
	for index, want := range []string{"grouping alpha:port-leaf", "typedef alpha:switch"} {
		if fix := report.Findings[index].Err.Fix(); !strings.Contains(fix, want) {
			t.Errorf("fix %d = %q, want it to name %q", index, fix, want)
		}
	}
}

func TestAliasTypedefIsReported(t *testing.T) {
	report := checkTree(t, map[string]string{
		"ze-types": `typedef port { type uint16 { range "1..65535"; } }`,
		"alpha": `typedef listen-port { type zt:port; description "Where Ze listens."; }
typedef ssh-port { type zt:port; default 22; }
typedef high-port { type zt:port { range "1024..max"; } }
typedef secret-port { type zt:port; ze:sensitive; }
typedef text { type string; }`,
	})
	wantFindings(t, report, []string{"alias", "alpha: typedef listen-port", "ze-types: typedef port"})
}

func TestAliasOfAnUndeclaredTypedefIsRefused(t *testing.T) {
	root := writeTree(t, map[string]string{"alpha": `typedef listen-port { type zt:port; }`})
	_, err := Check(root, nil)
	if err == nil {
		t.Fatal("an alias of a typedef no module declares was answered as checked")
	}
	if !strings.Contains(err.Error(), "ze-types:port") {
		t.Fatalf("error = %v, want it to name ze-types:port", err)
	}
}

func TestExceptionExcusesExactlyItsDeclarations(t *testing.T) {
	excused := exception{
		Declarations: []string{"beta: leaf port", "alpha: leaf port"},
		Reason:       "The two features are built apart.",
	}
	two := map[string]string{"alpha": portLeaf, "beta": portLeaf}
	wantFindings(t, checkTree(t, two, excused))

	three := map[string]string{"alpha": portLeaf, "beta": portLeaf, "gamma": portLeaf}
	wantFindings(t, checkTree(t, three, excused),
		[]string{"duplicate", "alpha: leaf port", "beta: leaf port", "gamma: leaf port"},
		[]string{"exception", "beta: leaf port", "alpha: leaf port"})
}

func TestExceptionOnAnAliasIsHonored(t *testing.T) {
	report := checkTree(t, map[string]string{
		"ze-types": `typedef port { type uint16; }`,
		"alpha":    `typedef listen-port { type zt:port; }`,
	}, exception{
		Declarations: []string{"alpha: typedef listen-port", "ze-types: typedef port"},
		Reason:       "External plugins name it.",
	})
	wantFindings(t, report)
}

func TestExceptionThatDoesNoWorkIsRefused(t *testing.T) {
	modules := map[string]string{"alpha": portLeaf, "beta": portLeaf}
	names := []string{"alpha: leaf port", "beta: leaf port"}
	gone := []string{"alpha: leaf gone", "beta: leaf gone"}
	apart := exception{Declarations: names, Reason: "Built apart."}
	for name, test := range map[string]struct {
		exceptions []exception
		problem    string
		findings   int
	}{
		"stale":     {[]exception{apart, {Declarations: gone, Reason: "Was."}}, "matches nothing", 1},
		"no reason": {[]exception{{Declarations: names, Reason: " "}}, "gives no reason", 2},
		"repeated":  {[]exception{apart, {Declarations: names, Reason: "Again."}}, "written twice", 1},
	} {
		t.Run(name, func(t *testing.T) {
			report := checkTree(t, modules, test.exceptions...)
			if len(report.Findings) != test.findings {
				t.Fatalf("got %d finding(s), want %d:\n%s", len(report.Findings), test.findings, report.Text())
			}
			last := report.Findings[len(report.Findings)-1]
			if last.Kind != KindException {
				t.Errorf("kind = %s, want exception", last.Kind)
			}
			if !strings.Contains(last.Err.Problem(), test.problem) {
				t.Errorf("problem = %q, want it to say %q", last.Err.Problem(), test.problem)
			}
		})
	}
}

func TestExcludedModulesAndUsesAreNotCompared(t *testing.T) {
	report := checkTree(t, map[string]string{
		"alpha": portLeaf + `
grouping shared { leaf only { type string; } }
augment "/zt:one" { case extra { uses shared; } }
augment "/zt:two" { case extra { uses shared; } }`,
		"internal/test/plugins/fake/yang/fake.yang":                  portLeaf,
		"internal/component/alpha/testdata/copy/yang/copy.yang":      portLeaf,
		"internal/exabgp/migration/yang/exabgp.yang":                 portLeaf,
		"internal/plugins/other/yang/other.yang":                     `leaf other { type string; }`,
		"internal/component/config/yang/coreyang/ze-extensions.yang": `extension help { argument text; }`,
	})
	wantFindings(t, report)
	if report.Modules != 3 {
		t.Errorf("modules read = %d, want 3 (alpha, other, ze-extensions)", report.Modules)
	}
}

func TestATreeThatHoldsNoModuleIsAnError(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "internal"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(root, nil); err == nil {
		t.Fatal("a tree with no YANG module was answered as clean")
	}
}

func TestAModuleThatDoesNotParseIsAnError(t *testing.T) {
	root := writeTree(t, map[string]string{"alpha": "leaf broken {"})
	_, err := Check(root, nil)
	if err == nil {
		t.Fatal("a module that does not parse was answered as clean")
	}
	if !strings.Contains(err.Error(), "alpha.yang") {
		t.Fatalf("error = %v, want it to name the file", err)
	}
}

func TestCleanReportSaysHowManyModulesItRead(t *testing.T) {
	report := checkTree(t, map[string]string{"alpha": portLeaf})
	if text := report.Text(); text != "yang duplicates: no duplicate declaration in 1 module(s)\n" {
		t.Errorf("text = %q", text)
	}
}

// The three parts of a finding stay fields of its JSON row, where a script
// reads them.
func TestFindingRowCarriesItsWordsInJSON(t *testing.T) {
	report := checkTree(t, map[string]string{"alpha": portLeaf, "beta": portLeaf})
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Findings []map[string]any `json:"findings"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Findings) != 1 {
		t.Fatalf("got %d row(s), want 1: %s", len(decoded.Findings), encoded)
	}
	row, refusal := decoded.Findings[0], report.Findings[0].Err
	for field, want := range map[string]string{
		"kind": "duplicate", "problem": refusal.Problem(), "why": refusal.Why(), "fix": refusal.Fix(),
	} {
		if row[field] != want {
			t.Errorf("%s = %v, want %q", field, row[field], want)
		}
	}
	if places, listed := row["declarations"].([]any); !listed || len(places) != 2 {
		t.Errorf("declarations = %v, want the two copies", row["declarations"])
	}
}
