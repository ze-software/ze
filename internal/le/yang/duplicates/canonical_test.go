// Design: docs/architecture/le-tooling.md -- the duplicate YANG declaration check
// Related: canonical.go -- the form these tests read

// VALIDATES: a reader that holds the text of a module gets the canonical form
// of the duplicate check, less what it leaves out at every depth.
// PREVENTS: a nested description or help counting as part of a setting.
package yangduplicates

import (
	"slices"
	"testing"
)

func parseOne(t *testing.T, text string, omit func(string) bool) Statement {
	t.Helper()
	statements, err := Parse(text, "fixture.yang", omit)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 1 {
		t.Fatalf("%d statements, want one", len(statements))
	}
	return statements[0]
}

func TestParseLeavesOutAtEveryDepth(t *testing.T) {
	const plain = `container server { leaf port { type uint16; } }`
	const described = `container server { ze:help "Serves."; leaf port { type uint16; description "TCP port."; } }`
	before, after := fixtureModule("alpha", plain), fixtureModule("alpha", described)
	if parseOne(t, before, nil).Text() == parseOne(t, after, nil).Text() {
		t.Fatal("the prose is not part of the form that leaves out nothing")
	}
	if got, want := parseOne(t, after, isText).Text(), parseOne(t, before, isText).Text(); got != want {
		t.Fatalf("text = %s\nwant %s", got, want)
	}
}

func TestStatementAnswersItsParts(t *testing.T) {
	module := parseOne(t, "submodule part { belongs-to alpha { prefix a; } leaf port { type uint16; default 1; } leaf name { type a:label; } }", nil)
	if module.Module() != "alpha" {
		t.Fatalf("module = %q, want the one the submodule belongs to", module.Module())
	}
	heads := func(statements []Statement) []string {
		var answer []string
		for _, one := range statements {
			answer = append(answer, one.Head())
		}
		return answer
	}
	parts := module.Substatements()
	if got, want := heads(parts), []string{`belongs-to "alpha"`, `leaf "port"`, `leaf "name"`}; !slices.Equal(got, want) {
		t.Fatalf("heads = %q, want %q", got, want)
	}
	if got, want := heads(parts[1].Substatements()), []string{`default "1"`, `type "uint16"`}; !slices.Equal(got, want) {
		t.Fatalf("heads = %q, want %q", got, want)
	}
	if got, want := heads(parts[2].Substatements()), []string{`type "alpha:label"`}; !slices.Equal(got, want) {
		t.Fatalf("heads = %q, want %q", got, want)
	}
	if parts[1].Keyword() != keywordLeaf {
		t.Fatalf("keyword = %q, want %q", parts[1].Keyword(), keywordLeaf)
	}
}

func TestParseRefusesTextThatIsNotYANG(t *testing.T) {
	if statements, err := Parse("module alpha {", "fixture.yang", nil); err == nil {
		t.Fatalf("an unclosed module answered %d statements", len(statements))
	}
}
