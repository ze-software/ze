// Design: docs/architecture/config/syntax.md -- retired keyword hints
// Related: register_match.go -- MustRegisterRetiredLeaf registrations for policy match and modify

package policy_test

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/policy"
)

// TestRetiredMatchAndModifyHintStatement verifies that configs naming the
// retired `policy { match }` or `policy { modify }` blocks fail in both brace
// and `set` syntax with a clear hint pointing to `policy { statement }`.
//
// VALIDATES: Retired keyword hints for `policy match` and `policy modify` in
// both hierarchical and set-format config parsers.
// PREVENTS: Opaque unknown-field errors or misleading closest-key guesses when
// operators load legacy `match` or `modify` policy configs.
func TestRetiredMatchAndModifyHintStatement(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema: %v", err)
	}

	cases := []struct {
		name      string
		braceCfg  string
		setCfg    string
		wantParts []string
	}{
		{
			name:     "retired policy match",
			braceCfg: "policy {\n\tmatch ALLOW {\n\t\ttag [ 100 ];\n\t}\n}\n",
			setCfg:   "set policy match ALLOW tag 100\n",
			wantParts: []string{
				"match is no longer a leaf of policy",
				"policy { statement <name> { rule <name> { when { ... } action ...; } } }",
			},
		},
		{
			name:     "retired policy modify",
			braceCfg: "policy {\n\tmodify SET-LP {\n\t\tset { local-preference 200; }\n\t}\n}\n",
			setCfg:   "set policy modify SET-LP set local-preference 200\n",
			wantParts: []string{
				"modify is no longer a leaf of policy",
				"policy { statement <name> { rule <name> { set { ... } action ...; } } }",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, form := range []struct {
				label string
				parse func() error
			}{
				{"brace", func() error { _, pErr := config.NewParser(schema).Parse(tc.braceCfg); return pErr }},
				{"set", func() error { _, pErr := config.NewSetParser(schema).Parse(tc.setCfg); return pErr }},
			} {
				t.Run(form.label, func(t *testing.T) {
					parseErr := form.parse()
					if parseErr == nil {
						t.Fatalf("%s parser accepted retired syntax", form.label)
					}
					msg := parseErr.Error()
					for _, part := range tc.wantParts {
						if !strings.Contains(msg, part) {
							t.Errorf("%s error %q lacks %q", form.label, msg, part)
						}
					}
					if strings.Contains(msg, "did you mean") {
						t.Errorf("%s error %q fell back to closest-key guess instead of retired hint", form.label, msg)
					}
				})
			}
		})
	}
}
