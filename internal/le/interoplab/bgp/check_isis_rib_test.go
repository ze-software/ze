// Design: docs/architecture/testing/interop.md -- the IS-IS checkers read Ze's
// IS-IS route table as rows.

package bgp

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// isisImportRIBAnswer is Ze's show rib isis answer holding the import-policy
// scenario's hidden and control prefixes, each row under family.
func isisImportRIBAnswer(family string) string {
	row := func(prefix string) string {
		return `{"prefix":"` + prefix + `","family":"` + family + `","protocol":"isis","selected":true,` +
			`"next-hop":"10.101.0.3","interface":"eth1","distance":null,"metric":20,"table":"default",` +
			`"hidden":false,"hidden-reason":null,"ecmp-paths":null,` +
			`"attributes":{"level":"l2","up-down":false,"external":false,"external-metric":false,"unsupported":false}}`
	}
	return `{"routes":[` + row(isisImportHiddenPrefix) + `,` + row(isisImportControlPrefix) + `],` +
		`"routes-total":2,"prefixes-total":2,"routes-selected":2,` +
		`"routes-ipv4":2,"routes-ipv6":0,"routes-l1":0,"routes-l2":2}`
}

// TestISISRIBPrefixesReadsTheRows proves the reader answers the prefix of
// every row of Ze's IS-IS route table, of both canonical families, and reads
// an empty table as one holding no prefix.
//
// VALIDATES: spec-show-rib-8-isis AC-12: the IS-IS checkers read the show rib
// isis rows, one per next hop, IS-IS fields under attributes.
// PREVENTS: a checker reading the rows of the deleted IS-IS route command.
func TestISISRIBPrefixesReadsTheRows(t *testing.T) {
	answer := `{"routes":[` +
		`{"prefix":"10.77.2.0/24","family":"ipv4/unicast","protocol":"isis","next-hop":"10.101.0.3","attributes":{"level":"l2"}},` +
		`{"prefix":"10.77.2.0/24","family":"ipv4/unicast","protocol":"isis","next-hop":"10.102.0.3","attributes":{"level":"l2"}},` +
		`{"prefix":"2001:db8:7::/48","family":"ipv6/unicast","protocol":"isis","next-hop":null,"attributes":{"level":"l1","unsupported":true}}` +
		`],"routes-total":3,"prefixes-total":2,"routes-l1":1,"routes-l2":1}`
	held, err := isisRIBPrefixes(answer)
	if err != nil {
		t.Fatalf("a canonical answer was refused: %v", err)
	}
	for _, prefix := range []string{"10.77.2.0/24", "2001:db8:7::/48"} {
		if !held[netip.MustParsePrefix(prefix)] {
			t.Errorf("the reader lost %s: %v", prefix, held)
		}
	}
	if len(held) != 2 {
		t.Errorf("the reader answered %d prefixes, want 2: %v", len(held), held)
	}

	empty, err := isisRIBPrefixes(`{"routes":[],"routes-total":0,"prefixes-total":0,"routes-l1":0,"routes-l2":0}`)
	if err != nil {
		t.Fatalf("an empty table was refused: %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("an empty table answered prefixes: %v", empty)
	}
}

// TestISISRIBPrefixesRefusesWhatIsNotTheTable proves the reader refuses every
// answer it cannot read as Ze's IS-IS route table, so an absence check over
// it cannot pass on an answer that holds no IS-IS rows at all.
//
// VALIDATES: spec-show-rib-8-isis AC-12: a checker goes red when pointed at a
// row with the old shorthand family.
// PREVENTS: a checker reading the deleted command's rows (shorthand family,
// nested next hops, no protocol) or a refusal as a table without the prefix.
func TestISISRIBPrefixesRefusesWhatIsNotTheTable(t *testing.T) {
	for _, tc := range []struct{ name, answer, reason string }{
		{"not JSON", "error: unknown command", "decode the show rib isis answer"},
		{"no routes list", `{"routes-total":0}`, "holds no routes list"},
		{"old route row", `{"routes":[{"prefix":"10.77.2.0/24","family":"ipv4","metric":20,"level":"l2","next-hops":[{"next-hop":"10.101.0.3"}]}]}`, `the protocol ""`},
		{"shorthand ipv4", `{"routes":[{"prefix":"10.77.2.0/24","family":"ipv4","protocol":"isis"}]}`, `under the family "ipv4"`},
		{"shorthand ipv6", `{"routes":[{"prefix":"2001:db8:7::/48","family":"ipv6","protocol":"isis"}]}`, `under the family "ipv6"`},
		{"hyphen form", `{"routes":[{"prefix":"10.77.2.0/24","family":"ipv4-unicast","protocol":"isis"}]}`, `under the family "ipv4-unicast"`},
		{"family of the other address", `{"routes":[{"prefix":"10.77.2.0/24","family":"ipv6/unicast","protocol":"isis"}]}`, "want ipv4/unicast"},
		{"another protocol", `{"routes":[{"prefix":"10.77.2.0/24","family":"ipv4/unicast","protocol":"ospf"}]}`, `the protocol "ospf"`},
		{"no prefix", `{"routes":[{"prefix":"","family":"ipv4/unicast","protocol":"isis"}]}`, "a row with no prefix"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			held, err := isisRIBPrefixes(tc.answer)
			if err == nil {
				t.Fatalf("the reader accepted %s and answered %v", tc.answer, held)
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("got %v, want %q", err, tc.reason)
			}
		})
	}
}

// TestISISImportPolicyCheckerRefusesShorthandFamily proves the import-policy
// checker reads Ze's IS-IS route table as rows: the same answer with the old
// shorthand family on its rows fails the checker at the assertion that reads
// it, where a substring search for the two prefixes passed.
//
// VALIDATES: spec-show-rib-8-isis AC-12: each checker goes red when pointed at
// a row with the old shorthand family.
// PREVENTS: the checker passing on a table that is not show rib isis's.
func TestISISImportPolicyCheckerRefusesShorthandFamily(t *testing.T) {
	lab := newImportPolicyProofLab("isis", "internal")
	lab.answers[importPolicyProofKey("ze", zeCommand(zeShowRIBISIS))] = isisImportRIBAnswer("ipv4")
	checker := specialCheckers[isisImportPolicyScenario]
	if checker == nil {
		t.Fatal("the import-policy checker is not registered")
	}
	err := checker(t.Context(), &interoplab.CheckContext{Lab: lab})
	if err == nil {
		t.Fatal("the checker passed on rows under the shorthand family ipv4")
	}
	if !strings.Contains(err.Error(), `under the family "ipv4"`) {
		t.Fatalf("the checker failed for another reason: %v", err)
	}
}
