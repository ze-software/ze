// Design: docs/architecture/policyroute/policy-routing.md -- the priorities, marks and interfaces an operator rule may use
// Related: rule_ranges.go -- checkOperatorPriority, checkOperatorMark, checkInputInstances

package routingtable

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/iprule"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	guidePath = "../../../docs/guide/policy-routing.md"
	yangPath  = "yang/ze-routing-table-conf.yang"

	testRuleTable = `{"tproxy":{"id":"100"}}`
	// testOperatorRanges is what each text says, written by hand.
	testOperatorRanges = "1100 to 9999, or 20000 to 32765 but not 30000"
)

// withInstanceRed adds the network section of a router with the instance red.
func withInstanceRed(sections []sdk.ConfigSection) []sdk.ConfigSection {
	return append(sections, sdk.ConfigSection{
		Root: ni.ConfigRoot,
		Data: `{"network":{"instance":{"red":{"table":"1001","interface":["eth0"]}}}}`,
	})
}

func oneRule(fields string) []sdk.ConfigSection {
	return tableAndRuleSections(testRuleTable, `{"tproxy":{"family":"ipv4","table":"tproxy",`+fields+`}}`)
}

func requireOperatorRefusal(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("the rule was accepted")
	}
	if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("%T is not an operator error", err)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("refusal %q does not say %q", err, part)
		}
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-6, AC-24, AC-39 -- an operator rule has a
// priority of the two operator ranges and a mark that no packet of a policy or an MPLS
// bypass has, on a router with a network instance and on one without.
// Method: verify a config for each number on both sides of each limit, and for each
// kind of mark and mask. Then try every mark of Ze's ranges against each accepted rule.
// PREVENTS: an operator rule in front of a rule of Ze's that matches the same packet,
// and a refusal that does not say which numbers are free.
func TestOperatorRulePriorities(t *testing.T) {
	routers := map[string]func([]sdk.ConfigSection) []sdk.ConfigSection{
		"no instance": func(s []sdk.ConfigSection) []sdk.ConfigSection { return s },
		"an instance": withInstanceRed,
	}
	for router, sectionsOf := range routers {
		for _, priority := range []int{1, 100, 1000, 1010, 1011, 1099, 10000, 15000, 19999, 30000} {
			t.Run(router+" refuses "+strconv.Itoa(priority), func(t *testing.T) {
				number := strconv.Itoa(priority)
				err := verifyRoutingTableConfig(sectionsOf(oneRule(`"mark":"0x1","priority":"` + number + `"`)))
				requireOperatorRefusal(t, err,
					"routing rule tproxy has priority "+number+", and that priority belongs to Ze", testOperatorRanges)
			})
		}
		for _, priority := range []int{0, 32766, 32767, 40000} {
			t.Run(router+" refuses "+strconv.Itoa(priority), func(t *testing.T) {
				err := verifyRoutingTableConfig(sectionsOf(oneRule(`"mark":"0x1","priority":"` + strconv.Itoa(priority) + `"`)))
				requireOperatorRefusal(t, err, "belongs to the Linux kernel", testOperatorRanges)
			})
		}
		for _, priority := range []string{"1100", "9999", "20000", "29999", "30001", "32765"} {
			t.Run(router+" accepts "+priority, func(t *testing.T) {
				if err := verifyRoutingTableConfig(sectionsOf(oneRule(`"mark":"0x1","priority":"` + priority + `"`))); err != nil {
					t.Fatalf("refused: %v", err)
				}
			})
		}
	}

	for priority, want := range map[int64]string{100: "1100", 1099: "1100", 15000: "20000", 30000: "20000", 32766: "20000"} {
		refusal, ok := errors.AsType[*opererr.Error](checkOperatorPriority("tproxy", priority))
		if !ok {
			t.Fatalf("priority %d: no operator error", priority)
		}
		if fix := "set routing rule tproxy priority " + want; refusal.Fix() != fix {
			t.Errorf("priority %d: fix = %q, want %q", priority, refusal.Fix(), fix)
		}
	}

	const policyMarks, bypassMarks, freeBits = "0x50000-0x5ffff", "0x5a000000-0x5a00ffff", "17, 19 to 24, 26, 29, 31"
	for _, tc := range []struct {
		name, fields, want string
	}{
		{"low bits, mask 0xff", `"mark":"0x1","mark-mask":"0xff"`, policyMarks},
		{"low bit alone", `"mark":"0x1","mark-mask":"0x1"`, policyMarks},
		{"a mark of a policy", `"mark":"0x50001"`, policyMarks},
		{"a mark of a policy beside a bit the mask leaves out", `"mark":"0x850001","mark-mask":"0x7fffff"`, policyMarks},
		{"a mark of a policy with a partial mask", `"mark":"0x50001","mark-mask":"0xfffff"`, policyMarks},
		{"first mark of the bypass", `"mark":"0x5a000000"`, bypassMarks},
		{"last mark of the bypass", `"mark":"0x5a00ffff"`, bypassMarks},
		{"high byte of the bypass", `"mark":"0x5a000000","mark-mask":"0xff000000"`, bypassMarks},
	} {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			err := verifyRoutingTableConfig(oneRule(`"priority":"1100",` + tc.fields))
			requireOperatorRefusal(t, err, tc.want, freeBits)
			requireMarkFixAccepted(t, tc.fields, err)
		})
	}
	for _, tc := range []struct{ name, fields string }{
		{"a full mask with a low mark", `"mark":"0x1"`},
		{"the mark below the policies", `"mark":"0x4ffff"`},
		{"the mark above the policies", `"mark":"0x60000"`},
		{"the mark above the bypass", `"mark":"0x5a010000"`},
		{"a mask that asks for bit 17", `"mark":"0x20010","mark-mask":"0x200ff"`},
		{"bit 31 alone", `"mark":"0x80000000","mark-mask":"0x80000000"`},
	} {
		t.Run("accepts "+tc.name, func(t *testing.T) {
			cfg, found, err := parseRoutingTableSections(oneRule(`"priority":"1100",` + tc.fields))
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if !found || len(cfg.rules) != 1 {
				t.Fatalf("found %v, rules %+v; want one rule", found, cfg.rules)
			}
			rule := cfg.rules[0]
			for _, marks := range iprule.ZeMarkRanges() {
				for mark := marks.First; mark <= marks.Last; mark++ {
					if (mark^rule.Mark)&rule.MarkMask == 0 {
						t.Fatalf("the accepted rule matches the mark %#x of Ze", mark)
					}
				}
			}
		})
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-24 -- an operator rule whose input-interface
// is a configured network instance is refused with what to use instead, and the name of
// a device that is no instance is accepted.
// Method: verify both names with the network section and without it, and a delivery
// that holds the network section alone.
// PREVENTS: a rule that the operator sees in place and that never acts.
func TestRuleInputInterfaceNamesInstance(t *testing.T) {
	rule := func(device string) []sdk.ConfigSection {
		return oneRule(`"priority":"1100","mark":"0x1","input-interface":"` + device + `"`)
	}
	err := verifyRoutingTableConfig(withInstanceRed(rule("red")))
	requireOperatorRefusal(t, err, `routing rule "tproxy"`, `"red" is a network instance`,
		"policy route that names the interfaces of red", "delete routing rule tproxy")

	for name, sections := range map[string][]sdk.ConfigSection{
		"a device that is no instance":     withInstanceRed(rule("green")),
		"no instance is configured":        rule("red"),
		"a rule with no input interface":   withInstanceRed(oneRule(`"priority":"1100","mark":"0x1"`)),
		"the network section comes first":  append(withInstanceRed(nil), rule("green")...),
		"an empty network section is sent": append(rule("red"), sdk.ConfigSection{Root: ni.ConfigRoot, Data: `{}`}),
	} {
		if err := verifyRoutingTableConfig(sections); err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}

	if _, found, err := parseRoutingTableSections(withInstanceRed(nil)); found || err != nil {
		t.Errorf("a delivery with no routing section: found %v, error %v; want nothing to apply", found, err)
	}
}

// requireMarkFixAccepted applies the fix of a mark refusal to the refused fields, and
// wants the rule accepted then.
func requireMarkFixAccepted(t *testing.T, fields string, refusal error) {
	t.Helper()
	operator, ok := errors.AsType[*opererr.Error](refusal)
	if !ok {
		t.Fatalf("no operator error: %v", refusal)
	}
	values := make(map[string]string)
	if err := json.Unmarshal([]byte("{"+fields+"}"), &values); err != nil {
		t.Fatal(err)
	}
	changes := regexp.MustCompile(`set routing rule tproxy (mark|mark-mask) (0x[0-9a-f]+)`).FindAllStringSubmatch(operator.Fix(), -1)
	if len(changes) == 0 {
		t.Fatalf("the fix %q sets no mark and no mark-mask", operator.Fix())
	}
	for _, change := range changes {
		values[change[1]] = change[2]
	}
	fixed, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyRoutingTableConfig(oneRule(`"priority":"1100",` + strings.Trim(string(fixed), "{}"))); err != nil {
		t.Errorf("the rule is refused again after its fix %q: %v", operator.Fix(), err)
	}
}

// wantTexts reports each part that text does not hold. name says which text it is.
func wantTexts(name, text string, parts ...string) []string {
	var problems []string
	flat := strings.Join(strings.Fields(text), " ")
	for _, part := range parts {
		if !strings.Contains(flat, part) {
			problems = append(problems, name+" does not say "+strconv.Quote(part))
		}
	}
	return problems
}

func bandText(band iprule.RuleBand) string {
	if band.First == band.Last {
		return strconv.Itoa(band.First)
	}
	return strconv.Itoa(band.First) + " to " + strconv.Itoa(band.Last)
}

// checkGuidePriorities compares the section of the guide with internal/core/iprule:
// the first and the last column of the table, row by row, and the text below it.
func checkGuidePriorities(guide string) []string {
	const heading = "### Routing rule priorities\n"
	_, section, found := strings.Cut(guide, heading)
	if !found {
		return []string{"the guide has no section " + strconv.Quote(heading)}
	}
	if end := strings.Index(section, "\n## "); end >= 0 {
		section = section[:end]
	}
	var rows [][]string
	var below strings.Builder
	for line := range strings.Lines(section) {
		if !strings.HasPrefix(line, "|") {
			below.WriteString(line)
			continue
		}
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		rows = append(rows, cells)
	}
	const headerLines = 2
	layout := iprule.RuleLayout(false)
	if len(rows) != headerLines+len(layout) {
		return []string{"the guide table has " + strconv.Itoa(len(rows)-headerLines) + " rows, and the layout has " + strconv.Itoa(len(layout))}
	}
	var problems []string
	for i, band := range layout {
		want := bandText(band)
		if band.Use == iprule.RuleUseLocal {
			want += ", or " + strconv.Itoa(iprule.LocalPriorityWithInstance) + " with a network instance"
		}
		usable := "No"
		if band.Use == iprule.RuleUseOperator {
			usable = "Yes"
		}
		row := rows[headerLines+i]
		if row[0] != want {
			problems = append(problems, "the guide table has the row "+strconv.Quote(row[0])+", want "+strconv.Quote(want))
		}
		if row[len(row)-1] != usable {
			problems = append(problems, "the guide table answers "+strconv.Quote(row[len(row)-1])+" for "+want+", want "+usable)
		}
	}
	policies := iprule.DefaultPolicyPriorities.Last - iprule.DefaultPolicyPriorities.First + 1
	parts := []string{
		"IPsec rule at " + strconv.Itoa(iprule.IPsecSourceGuardPriority),
		"below " + strconv.Itoa(iprule.MPLSGuardPriority+1),
		strconv.Itoa(policies/1000) + ",000 different destinations",
		"bit " + iprule.FreeMarkBitsText(),
		operatorPrioritiesText(),
	}
	for _, marks := range iprule.ZeMarkRanges() {
		parts = append(parts, "`"+markRangeText(marks)+"`")
	}
	return append(problems, wantTexts("the guide text below the table", below.String(), parts...)...)
}

// checkYANGPriorities compares the leaf priority of the YANG module: its range, the
// message of that range, its description and its help.
func checkYANGPriorities(module string) []string {
	_, leaf, found := strings.Cut(module, "leaf priority {")
	if !found {
		return []string{"the YANG module has no leaf priority"}
	}
	leaf, _, _ = strings.Cut(leaf, "leaf family {")
	var ranges []string
	for _, band := range iprule.RuleLayout(false) {
		if band.Use == iprule.RuleUseOperator {
			ranges = append(ranges, strconv.Itoa(band.First)+".."+strconv.Itoa(band.Last))
		}
	}
	problems := wantTexts("the YANG range", leaf, `range "`+strings.Join(ranges, " | ")+`"`)
	for _, statement := range []string{"error-message", "description", "ze:help"} {
		_, rest, present := strings.Cut(leaf, statement)
		if !present {
			problems = append(problems, "the YANG leaf has no "+statement)
			continue
		}
		text, _, _ := strings.Cut(rest, `";`)
		problems = append(problems, wantTexts("the YANG "+statement, text, operatorPrioritiesText())...)
	}
	return problems
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// VALIDATES: spec-vrf-3-linux-instances AC-39 -- the guide, the YANG module and the
// refusal give the priorities, the marks and the limit that internal/core/iprule
// declares, and the table of the guide has a row for each use.
// Method: compare each text with the declaration. Then change one number in a copy of
// each text, and expect a failure that names the text and the number.
// PREVENTS: a number that changes in the code and stays in a page an operator reads.
func TestRulePriorityTextsAgree(t *testing.T) {
	if got := operatorPrioritiesText(); got != testOperatorRanges {
		t.Fatalf("the operator ranges read %q, want %q", got, testOperatorRanges)
	}
	guide, module := readText(t, guidePath), readText(t, yangPath)
	for _, problem := range append(checkGuidePriorities(guide), checkYANGPriorities(module)...) {
		t.Error(problem)
	}
	checkRefusal := func(text string) []string {
		return wantTexts("the refusal", text, operatorPrioritiesText())
	}
	refusal := ""
	for _, band := range iprule.RuleLayout(true) {
		if band.Use == iprule.RuleUseOperator {
			continue
		}
		for _, priority := range []int{band.First, band.Last} {
			err := checkOperatorPriority("tproxy", int64(priority))
			if err == nil {
				t.Fatalf("priority %d is accepted", priority)
			}
			refusal = err.Error()
			for _, problem := range checkRefusal(refusal) {
				t.Errorf("priority %d: %s", priority, problem)
			}
		}
	}

	for _, tc := range []struct {
		text             string
		check            func(string) []string
		from, to         string
		wantText, number string
	}{
		{guide, checkGuidePriorities, "| 1010 |", "| 1012 |", "guide table", "1010"},
		{guide, checkGuidePriorities, "| 100 to 999 |", "| 100 to 998 |", "guide table", "999"},
		{guide, checkGuidePriorities, "or 1001 with", "or 1002 with", "guide table", "1001"},
		{guide, checkGuidePriorities, "| 30001 to 32765 |", "| 30002 to 32765 |", "guide table", "30001"},
		{guide, checkGuidePriorities, "IPsec rule at 30000", "IPsec rule at 30001", "below the table", "30000"},
		{guide, checkGuidePriorities, "below 1012", "below 1013", "below the table", "1012"},
		{guide, checkGuidePriorities, "10,000 different destinations", "1,000 different destinations", "below the table", "10,000"},
		{guide, checkGuidePriorities, "`0x5a000000-0x5a00ffff`", "`0x5a000000-0x5a01ffff`", "below the table", "0x5a00ffff"},
		{guide, checkGuidePriorities, "19 to 24", "19 to 25", "below the table", "19 to 24"},
		{module, checkYANGPriorities, "1100..9999", "1..9999", "YANG range", "1100"},
		{module, checkYANGPriorities, "or 20000 to 32765", "or 20001 to 32765", "YANG description", "20000"},
		{module, checkYANGPriorities, "or 20000 to 32765", "or 20001 to 32765", "YANG ze:help", "20000"},
		{module, checkYANGPriorities, "or 20000 to 32765", "or 20001 to 32765", "YANG error-message", "20000"},
		{refusal, checkRefusal, "1100 to 9999", "1100 to 9998", "refusal", "9999"},
	} {
		if !strings.Contains(tc.text, tc.from) {
			t.Errorf("control %q: the text does not hold it, so the control proves nothing", tc.from)
			continue
		}
		named := false
		for _, problem := range tc.check(strings.ReplaceAll(tc.text, tc.from, tc.to)) {
			if strings.Contains(problem, tc.wantText) && strings.Contains(problem, tc.number) {
				named = true
			}
		}
		if !named {
			t.Errorf("control %q to %q: no failure names %q and %q", tc.from, tc.to, tc.wantText, tc.number)
		}
	}
}
