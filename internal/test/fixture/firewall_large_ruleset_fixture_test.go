// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- unit tests of the large ruleset fixtures
// Related: firewall_large_ruleset_fixture.go -- the writer and the judge tested here

package fixture

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// VALIDATES: the generated configuration is the text the awk script of
// firewall-large-ruleset.ci wrote, and it reaches the file whole.
// PREVENTS: a generator that writes fewer terms than it was asked for, or other
// ports than the judge counts.
func TestLargeRulesetConfig(t *testing.T) {
	out := filepath.Join(t.TempDir(), "scale.conf")
	if err := largeRulesetConfig(context.Background(), []string{"scale", "2", "1000", out}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out) //nolint:gosec // a path this test made
	if err != nil {
		t.Fatal(err)
	}
	want := "firewall { table scale { family inet; chain input {\n" +
		"type filter; hook input; priority 0; policy accept;\n" +
		"term t1 { when { protocol tcp; destination-port 1001; } then { accept; } }\n" +
		"term t2 { when { protocol tcp; destination-port 1002; } then { accept; } }\n" +
		"} } }\n"
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// largeRulesetListing renders the chain nft lists for the port matches.
func largeRulesetListing(ports ...string) string {
	lines := []string{"table inet ze_scale {", "\tchain input {", "\t\ttype filter hook input priority filter; policy accept;"}
	for _, port := range ports {
		lines = append(lines, "\t\ttcp dport "+port+" counter packets 0 bytes 0 accept")
	}
	return strings.Join(append(lines, "\t}", "}", ""), "\n")
}

// VALIDATES: the judge accepts every rule in order and nothing else.
// PREVENTS: an extra accept of a port range or a set being skipped, so a chain
// that lets in more than the configuration says passes as the exact ruleset, and
// a rule that matches a second port being read by its first one.
func TestLargeRulesetJudge(t *testing.T) {
	ruleset := largeRuleset{terms: 3, base: 1000}
	tests := []struct {
		name  string
		ports []string
		holds bool
	}{
		{"all in order", []string{"1001", "1002", "1003"}, true},
		{"last missing", []string{"1001", "1002"}, false},
		{"one extra", []string{"1001", "1002", "1003", "1004"}, false},
		{"one extra range", []string{"1001", "1002", "1003", "1601-1700"}, false},
		{"one extra set", []string{"1001", "1002", "1003", "{ 1, 2 }"}, false},
		{"two ports in one rule", []string{"1001", "1002 tcp dport 1001", "1003"}, false},
		{"two swapped", []string{"1001", "1003", "1002"}, false},
		{"none", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ruleset.judge(largeRulesetListing(tt.ports...)); (err == nil) != tt.holds {
				t.Fatalf("judge answered %v, want holds=%t", err, tt.holds)
			}
		})
	}
}

// VALIDATES: the last usable port is accepted and the one after it is refused.
func TestParseLargeRulesetBounds(t *testing.T) {
	tests := []struct {
		terms, base string
		valid       bool
	}{
		{"1", "65534", true},
		{"1", "65535", false},
		{"65535", "0", true},
		{"65536", "0", false},
		{"0", "1000", false},
		{"-1", "1000", false},
		{"1", "-1", false},
		{"many", "1000", false},
		{"1", "", false},
	}
	for _, tt := range tests {
		if _, err := parseLargeRuleset(tt.terms, tt.base); (err == nil) != tt.valid {
			t.Errorf("%s terms from %s: got %v, want valid=%t", tt.terms, tt.base, err, tt.valid)
		}
	}
}
