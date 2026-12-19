// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- unit tests of the nftables listing judge
// Related: netfilter_nft_check_fixture.go -- parseNFTChecks and judgeNFTChecks, the code tested here

package fixture

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/internal/test/tmpfs"
)

// nftCheckListing has the shape `nft -n list table` prints: named sets, one of
// them empty and one spread over two lines, a base chain and a regular one.
const nftCheckListing = `table inet ze_t {
	set pg4_noc {
		type ipv4_addr
		flags interval
		elements = { 192.0.2.7,
			     198.51.100.0/24 }
	}

	set pgp_web {
		type inet_service
		flags interval
		elements = { 443, 8080-8090 }
	}

	set pg4__empty {
		type ipv4_addr
		flags interval
	}

	chain input {
		type filter hook input priority filter; policy drop;
		ip saddr @pg4_noc counter packets 3 bytes 120 accept
		ip saddr @pg4__empty counter packets 0 bytes 0 drop
		ip6 saddr 2001:db8::/32 counter packets 0 bytes 0 drop
		ip saddr @pg4_noc tcp dport @pgp_web counter packets 5 bytes 300 meta mark set 0x00050000
	}

	chain limiter {
		limit rate 50/second burst 5 packets counter packets 0 bytes 0 accept
	}
}
`

const (
	nftCheckRules4 = "0:\tfrom all lookup local\n" +
		"100:\tfrom all fwmark 0x50000 lookup 100\n" +
		"101:\tfrom all fwmark 0x50001 lookup 1000\n" +
		"32766:\tfrom all lookup main\n"
	nftCheckRules6 = "0:\tfrom all lookup local\n32766:\tfrom all lookup main\n"
)

func nftCheckTestSnapshot() *nftSnapshot {
	return &nftSnapshot{listing: nftCheckListing, ipRules: func(family string) (string, error) {
		if family == "6" {
			return nftCheckRules6, nil
		}
		return nftCheckRules4, nil
	}}
}

func judgeNFTCheckText(t *testing.T, snapshot *nftSnapshot, text string) error {
	t.Helper()
	checks, err := parseNFTChecks(text)
	if err != nil {
		t.Fatalf("parse %q: %v", text, err)
	}
	return judgeNFTChecks(snapshot, checks)
}

// VALIDATES: every form of a check holds on the listing that shows it and fails
// on the same listing asked for something it does not show.
// PREVENTS: a check that passes because the set, the chain or the rule it names
// is missing, a port found inside another port or range, and the `policy drop`
// line of a base chain read as a drop rule.
func TestNFTChecksJudge(t *testing.T) {
	tests := []struct {
		check string
		holds bool
	}{
		{"table has ip saddr @pg4_noc", true},
		{"table has ip saddr @pg4_no", false},
		{"table lacks pg6_noc", true},
		{"table lacks pg4_no", false},

		{"set pg4_noc has flags interval", true},
		{"set pg4_noc has 198.51.100.0/24", true},
		{"set pg4_noc has 198.51.100.0", false},
		{"set pg4_noc has 443", false},
		{"set pgp_web has 443", true},
		{"set pgp_web has 80", false},
		{"set pgp_web has 8080-8090", true},
		{"set pg4_noc lacks timeout", true},
		{"set pg4_noc lacks interval", false},
		{"set pg4__empty empty", true},
		{"set pg4_noc empty", false},
		{"set missing empty", false},
		{"set missing lacks timeout", false},

		{"chain limiter has limit rate && accept", true},
		{"chain input has limit rate", false},
		{"chain missing has limit rate", false},
		{"chain input order ip saddr @pg4_noc && accept < drop", true},
		{"chain input order drop < meta mark set", true},
		{"chain input order ip saddr @pg4_noc < drop", false},
		{"chain input order missing < drop", false},
		{"chain input order accept < missing", false},

		{"rule drop count 2", true},
		{"rule drop count 1", false},
		{"rule drop count 3", false},
		{"rule drop at-least 1", true},
		{"rule drop at-least 3", false},
		{"rule any-of ip saddr @pg4__empty || 2001:db8::/32 && drop count 2", true},
		{"rule drop && not ip6 saddr count 1", true},
		{"rule drop packets zero", true},
		{"rule drop packets nonzero", false},
		{"rule @pg4_noc packets nonzero", true},
		{"rule counter packets nonzero", false},
		{"rule missing packets zero", false},

		{"ip-rule 4 lookup 100 mark-of @pgp_web", true},
		{"ip-rule 4 lookup 1000 mark-of @pgp_web", false},
		{"ip-rule 6 lookup 100 mark-of @pgp_web", false},
		{"ip-rule 4 lookup 100 mark-of drop", false},
		{"ip-rule 4 lookup 100 mark-of ip saddr @pg4__empty", false},
		{"ip-rule 4 lookup 10 absent", true},
		{"ip-rule 4 lookup 100 absent", false},
		{"ip-rule 6 lookup 100 absent", true},
	}
	for _, tt := range tests {
		t.Run(tt.check, func(t *testing.T) {
			if err := judgeNFTCheckText(t, nftCheckTestSnapshot(), tt.check); (err == nil) != tt.holds {
				t.Fatalf("judge answered %v, want holds=%t", err, tt.holds)
			}
		})
	}
}

// VALIDATES: a saved counter is compared with the one rule it was saved from.
// PREVENTS: `equals` or `above` passing with no saved count, or over two rules.
func TestNFTChecksPacketsFile(t *testing.T) {
	const marked = "rule @pgp_web packets "
	t.Chdir(t.TempDir())
	snapshot := nftCheckTestSnapshot()
	if err := judgeNFTCheckText(t, snapshot, marked+"equals count"); err == nil {
		t.Fatal("equals passed with no saved count")
	}
	if err := judgeNFTCheckText(t, snapshot, marked+"save count\n"+marked+"equals count"); err != nil {
		t.Fatal(err)
	}
	if err := judgeNFTCheckText(t, snapshot, marked+"above count"); err == nil {
		t.Fatal("above passed on an unchanged counter")
	}
	snapshot.listing = strings.Replace(nftCheckListing, "packets 5", "packets 6", 1)
	if err := judgeNFTCheckText(t, snapshot, marked+"equals count"); err == nil {
		t.Fatal("equals passed on a counter that moved")
	}
	if err := judgeNFTCheckText(t, snapshot, marked+"above count"); err != nil {
		t.Fatal(err)
	}
	if err := judgeNFTCheckText(t, snapshot, "rule drop packets save count"); err == nil {
		t.Fatal("one count was saved from two rules")
	}
}

// VALIDATES: an ip rule listing that could not be read proves no absence.
func TestNFTChecksIPRuleReadFailure(t *testing.T) {
	failed := errors.New("no listing")
	for _, read := range []func(string) (string, error){
		func(string) (string, error) { return "", failed },
		func(string) (string, error) { return "\n", nil },
	} {
		snapshot := &nftSnapshot{listing: nftCheckListing, ipRules: read}
		if err := judgeNFTCheckText(t, snapshot, "ip-rule 4 lookup 101 absent"); err == nil {
			t.Error("absence was read from a listing that never came")
		}
	}
}

// VALIDATES: a listing cut before a block closes is refused.
func TestNFTChecksRefuseACutListing(t *testing.T) {
	cut, _, found := strings.Cut(nftCheckListing, "\t\tlimit rate")
	if !found {
		t.Fatal("the sample lost its limit rule")
	}
	snapshot := &nftSnapshot{listing: cut}
	if err := judgeNFTCheckText(t, snapshot, "rule drop count 2"); err == nil {
		t.Fatal("a cut listing was judged")
	}
}

// VALIDATES: a line the judge does not understand refuses the whole file.
// PREVENTS: a misspelled check that asserts nothing.
func TestParseNFTChecksRefuses(t *testing.T) {
	for _, text := range []string{
		"", "# only a comment\n", "sets pg4_noc empty", "table", "table holds x", "table has", "set pg4_noc", "set pg4_noc full",
		"chain input lacks drop", "chain input has", "chain input order drop", "chain input order a < b < c", "chain input order  < b",
		"rule drop", "rule drop count", "rule drop count many", "rule drop count 0", "rule drop at-least 0", "rule count 1",
		"rule drop packets", "rule drop packets some", "rule drop save file", "rule a && && b count 1", "rule a || b count 1",
		"rule any-of a || count 1",
		"ip-rule 5 lookup 100 absent", "ip-rule 4 table 100 absent", "ip-rule 4 lookup main absent", "ip-rule 4 lookup 100",
		"ip-rule 4 lookup 100 present", "ip-rule 4 lookup 100 mark-of",
	} {
		if checks, err := parseNFTChecks(text); err == nil {
			t.Errorf("%q was accepted as %d checks", text, len(checks))
		}
	}
}

// VALIDATES: every checks file a tracked suite hands to netfilter/nft-check
// parses, and the count its step expects is the count the file holds.
// PREVENTS: a check lost from a file, or misspelled, that only a guest run
// would show.
func TestNFTCheckFilesOfTheSuites(t *testing.T) {
	steps := 0
	for _, suite := range []string{"firewall", "reload"} {
		paths, err := filepath.Glob(filepath.Join("..", "..", "..", "test", suite, "*.ci"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			raw, err := os.ReadFile(path) //nolint:gosec // a tracked test of this repository
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), "netfilter/nft-check") {
				continue
			}
			parsed, err := tmpfs.Parse(strings.NewReader(string(raw)))
			if err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			steps += checkNFTCheckSteps(t, path, parsed)
		}
	}
	if steps == 0 {
		t.Fatal("no .ci under test/firewall or test/reload runs netfilter/nft-check")
	}
}

// checkNFTCheckSteps judges each nft-check step of one .ci and answers how many
// it found.
func checkNFTCheckSteps(t *testing.T, path string, parsed *tmpfs.Tmpfs) int {
	t.Helper()
	steps := 0
	for i, line := range parsed.OtherLines {
		_, command, found := strings.Cut(line.Text, "exec=le test fixture netfilter/nft-check ")
		if !found {
			continue
		}
		steps++
		command, _, _ = strings.Cut(command, ":exit=")
		args, err := runner.SplitCommand(command)
		if err != nil {
			t.Errorf("%s line %d: %v", path, line.Num, err)
			continue
		}
		if len(args) != 2 {
			t.Errorf("%s line %d: nft-check takes two arguments, got %q", path, line.Num, args)
			continue
		}
		file := parsed.Lookup(args[1])
		if file == nil {
			t.Errorf("%s line %d: the test carries no file %s", path, line.Num, args[1])
			continue
		}
		checks, err := parseNFTChecks(string(file.Content))
		if err != nil {
			t.Errorf("%s: %s: %v", path, args[1], err)
			continue
		}
		var want textbuf.Buffer
		want.Str("expect=stdout:contains=OK: ").Int(int64(len(checks))).Str(" checks of ").Str(args[1])
		expected := want.String()
		var expects []string
		for _, next := range parsed.OtherLines[i+1:] {
			if strings.HasPrefix(next.Text, "cmd=") {
				break
			}
			expects = append(expects, next.Text)
		}
		if !slices.Contains(expects, expected) {
			t.Errorf("%s line %d: the step lacks %q, it has %q", path, line.Num, expected, expects)
		}
	}
	return steps
}
