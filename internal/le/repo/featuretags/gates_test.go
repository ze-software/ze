// Related: gates.go -- the manifest parse these tests call as a function

package repofeaturetags

import (
	"slices"
	"strings"
	"testing"
)

// VALIDATES: a "<tag> requires <parent>" line declares the dependency once and
// every row of the dependent tag carries it, wherever the line sits; an
// independent tag carries none, and RequiredGates reads the same answer back.
// PREVENTS: a second hand-written list of the ExaBGP-on-BGP dependency, and a
// reader that sees the dependency on one row of a tag but not another.
func TestADependencyLineReachesEveryRowOfItsTag(t *testing.T) {
	gates, err := ParseGates("feature-gates.txt", []byte(strings.Join([]string{
		"ze_wrapper requires ze_engine",
		"ze_engine  internal/component/engine",
		"ze_wrapper internal/plugins/wrapper",
		"ze_wrapper internal/wrapperlib",
		"",
	}, "\n")))
	if err != nil {
		t.Fatalf("ParseGates refused a manifest with a dependency line: %v", err)
	}
	if len(gates) != 3 {
		t.Fatalf("the manifest read as %d rows, want the three package rows: %+v", len(gates), gates)
	}
	for _, gate := range gates {
		want := []string(nil)
		if gate.Tag == "ze_wrapper" {
			want = []string{"ze_engine"}
		}
		if !slices.Equal(gate.Requires, want) {
			t.Errorf("%s %s requires %v, want %v", gate.Tag, gate.Package, gate.Requires, want)
		}
	}

	requires := RequiredGates(gates)
	if len(requires) != 1 || !slices.Equal(requires["ze_wrapper"], []string{"ze_engine"}) {
		t.Errorf("RequiredGates answered %v, want ze_wrapper -> [ze_engine] alone", requires)
	}
}

// VALIDATES: a dependency line the readers could not apply is refused with the
// file and its line: a tag that gates nothing on either side, a tag requiring
// itself, a repeated line, a chain, and a line of the wrong shape.
// PREVENTS: a typo in the dependency putting a tag nobody builds into every
// dependent build line, and a chain whose grandparent no build line ANDs.
func TestAnInapplicableDependencyLineIsRefused(t *testing.T) {
	const rows = "ze_engine internal/component/engine\nze_wrapper internal/plugins/wrapper\nze_top internal/plugins/top\n"
	cases := []struct {
		name, lines, want string
	}{
		{"unknown dependent", "ze_ghost requires ze_engine\n", "feature-gates.txt:4: the dependent tag gates no package"},
		{"unknown parent", "ze_wrapper requires ze_ghost\n", "feature-gates.txt:4: the required tag gates no package"},
		{"self", "ze_wrapper requires ze_wrapper\n", "feature-gates.txt:4: a tag cannot require itself"},
		{"repeated", "ze_wrapper requires ze_engine\nze_wrapper requires ze_engine\n", "feature-gates.txt:5: this dependency is already declared"},
		{"chain", "ze_wrapper requires ze_engine\nze_top requires ze_wrapper\n", "feature-gates.txt:5: the required tag is itself dependent"},
		{"wrong keyword", "ze_wrapper needs ze_engine\n", "feature-gates.txt:4: want"},
		{"no parent", "ze_wrapper requires\n", "feature-gates.txt:4: a dependency line names its parent"},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			_, err := ParseGates("feature-gates.txt", []byte(rows+one.lines))
			if err == nil {
				t.Fatalf("ParseGates accepted %q", one.lines)
			}
			if !strings.Contains(err.Error(), one.want) {
				t.Errorf("the refusal is %q, want it to carry %q", err, one.want)
			}
		})
	}
}
