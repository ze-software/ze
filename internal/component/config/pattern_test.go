package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestYANGPatternRestrictionsValidateParse verifies YANG pattern statements
// reject invalid values during config parsing, including list keys and
// bracket-syntax leaf-lists. A pattern the XSD translation cannot compile never
// reaches the parser: TestYANGPatternUncompilableRefusedAtSchemaBuild covers it.
//
// VALIDATES: YANG pattern constraints are enforced by the parser.
// PREVENTS: `ze config validate` accepting values outside schema patterns.
func TestYANGPatternRestrictionsValidateParse(t *testing.T) {
	schema, err := fixtureSchema(map[string]string{
		"ze-pattern-test-conf.yang": `
module ze-pattern-test-conf {
  namespace "urn:ze:pattern-test";
  prefix zpt;
  import ze-extensions { prefix ze; }

  container pattern-test {
	    leaf slug {
	      type string {
	        pattern '[a-z][a-z0-9-]*';
	      }
	    }

	    leaf alt {
	      type string {
	        pattern 'good|ok';
	      }
	    }

    list peer {
      key "name";
      leaf name {
        type string {
          pattern '[a-zA-Z_][a-zA-Z0-9_.\-]*';
        }
      }
      leaf description { type string; }
    }

    list inline {
      key "name";
      leaf name { type string; }
      leaf code {
        type string {
          pattern '[a-z][a-z0-9-]*';
        }
      }
      leaf text { type string; }
    }

    leaf-list tag {
      type string {
        pattern '[a-z][a-z0-9-]*';
      }
      ze:syntax "bracket";
    }
  }
}`,
	})
	require.NoError(t, err)

	_, err = NewParser(schema).Parse(`pattern-test { slug Bad; }`)
	require.Error(t, err)
	assertPatternRefusal(t, err, `pattern-test slug: "Bad"`, "slug", "\nfix: slug <value>;")

	_, err = NewParser(schema).Parse(`pattern-test { alt goodx; }`)
	require.Error(t, err)
	assertPatternRefusal(t, err, `pattern-test alt: "goodx"`, "alt", "\nfix: alt <value>;")

	_, err = NewParser(schema).Parse(`pattern-test { peer 1bad { description test; } }`)
	require.Error(t, err)
	assertPatternRefusal(t, err, `pattern-test peer 1bad: "1bad"`, "name", "")

	_, err = NewParser(schema).Parse(`pattern-test { tag [ good Bad ]; }`)
	require.Error(t, err)
	assertPatternRefusal(t, err, `pattern-test tag: "Bad"`, "tag", "")

	_, err = NewParser(schema).Parse(`pattern-test { inline item Bad text; }`)
	require.Error(t, err)
	assertPatternRefusal(t, err, `pattern-test inline item code: "Bad"`, "code", "")

	_, err = NewParser(schema).Parse(`pattern-test { slug good-name; alt good; peer good_1 { description test; } inline item good text; tag [ good other-1 ]; }`)
	require.NoError(t, err)
}

// TestYANGPatternUncompilableRefusedAtSchemaBuild verifies a module whose
// pattern uses XSD character-class subtraction, which the XSD-to-RE2
// translation does not support, is refused when the schema is built. The
// refusal names the module, the leaf, the reason and the pattern, so the
// operator can find the statement. Method: one module with a single such leaf,
// joined through the config schema builder.
//
// VALIDATES: an uncompilable pattern stops the schema build.
// PREVENTS: `ze config validate` accepting values outside schema patterns,
// through a pattern that constrains nothing.
func TestYANGPatternUncompilableRefusedAtSchemaBuild(t *testing.T) {
	_, err := fixtureSchema(map[string]string{
		"ze-pattern-subtraction-conf.yang": `
module ze-pattern-subtraction-conf {
  namespace "urn:ze:pattern-subtraction-test";
  prefix zpsub;

  container pattern-subtraction-test {
    leaf unsupported {
      type string {
        pattern '[a-z-[aeiou]]';
      }
    }
  }
}`,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "module ze-pattern-subtraction-conf")
	assert.Contains(t, err.Error(), "leaf unsupported")
	assert.Contains(t, err.Error(), "unsupported XSD regex character-class subtraction")
	assert.Contains(t, err.Error(), "[a-z-[aeiou]]")
}

// TestYANGPatternRestrictionsValidateSetParse verifies set-format parsing uses
// the same YANG pattern restrictions as hierarchical parsing.
//
// VALIDATES: SetParser enforces YANG pattern constraints.
// PREVENTS: API/editor set-format commits bypassing parser pattern checks.
func TestYANGPatternRestrictionsValidateSetParse(t *testing.T) {
	schema, err := fixtureSchema(map[string]string{
		"ze-pattern-set-test-conf.yang": `
module ze-pattern-set-test-conf {
  namespace "urn:ze:pattern-set-test";
  prefix zpst;
  import ze-extensions { prefix ze; }

  container pattern-set-test {
    leaf slug {
      type string {
        pattern '[a-z][a-z0-9-]*';
      }
    }
    leaf-list tag {
      type string {
        pattern '[a-z][a-z0-9-]*';
      }
      ze:syntax "bracket";
    }
    leaf-list label {
      type string {
        pattern '[a-z][a-z0-9-]*';
      }
    }
    list peer {
      key "name";
      leaf name {
        type string {
          pattern '[a-zA-Z_][a-zA-Z0-9_.\-]*';
        }
      }
      leaf description { type string; }
    }
  }
}`,
	})
	require.NoError(t, err)

	_, err = NewSetParser(schema).Parse(`set pattern-set-test slug Bad`)
	require.Error(t, err)
	assertPatternRefusal(t, err, `pattern-set-test slug: "Bad"`, "slug", "\nfix: set pattern-set-test slug <value>")

	_, err = NewSetParser(schema).Parse(`set pattern-set-test peer 1bad description test`)
	require.Error(t, err)
	assertPatternRefusal(t, err, `pattern-set-test peer 1bad: "1bad"`, "name", "\nfix: set pattern-set-test peer <value> description test")

	_, err = NewSetParser(schema).Parse(`set pattern-set-test tag [ good Bad ]`)
	require.Error(t, err)
	assertPatternRefusal(t, err, `pattern-set-test tag: "Bad"`, "tag", "\nfix: set pattern-set-test tag <value>")

	_, err = NewSetParser(schema).Parse(`set pattern-set-test label [ good Bad ]`)
	require.Error(t, err)
	assertPatternRefusal(t, err, `pattern-set-test label: "Bad"`, "label", "\nfix: set pattern-set-test label <value>")

	_, err = NewSetParser(schema).Parse(`set pattern-set-test slug good-name
set pattern-set-test tag [ good other-1 ]
set pattern-set-test label [ good other-1 ]
set pattern-set-test peer good_1 description test`)
	require.NoError(t, err)
}

// assertPatternRefusal asserts err is the pattern refusal of one value: the
// problem names the path and the refused value, the why names the leaf with no
// regular expression (the test patterns are inline and carry no ze:help, so
// the why is that the leaf does not accept the value, AC-40), and the last
// line is a fix: line, fix itself when given (AC-37, AC-39).
func assertPatternRefusal(t *testing.T, err error, problem, leaf, fix string) {
	t.Helper()
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, problem+" is not in the accepted format\n"+leaf+" does not accept this value\nfix: ")
	if fix != "" {
		assert.True(t, strings.HasSuffix(msg, fix), "refusal %q, want it to end with %q", msg, fix)
	}
	assert.NotContains(t, msg, "does not match pattern")
	assert.NotContains(t, msg, "[a-")
}

// TestYANGPatternInvertMatchEnforced verifies that YANG patterns carrying
// modifier invert-match reject matching values and accept non-matching values
// in both hierarchical and set-format parsing, including leaf-lists.
//
// VALIDATES: patternsFromType and validateLeafPatterns enforce PatternRef.Invert
// (RFC 7950 Section 9.4.6).
// PREVENTS: config schema lowering dropping modifier invert-match.
func TestYANGPatternInvertMatchEnforced(t *testing.T) {
	schema, err := fixtureSchema(map[string]string{
		"ze-invert-pattern-conf.yang": `
module ze-invert-pattern-conf {
  yang-version 1.1;
  namespace "urn:ze:invert-pattern";
  prefix zip;
  import ze-extensions { prefix ze; }

  container invert-test {
    leaf name {
      type string {
        pattern '[a-z]+';
        pattern 'reserved' {
          modifier invert-match;
          error-message "name must not be reserved";
        }
      }
    }
    leaf-list tags {
      ze:syntax "bracket";
      type string {
        pattern '[a-z]+';
        pattern 'blocked' {
          modifier invert-match;
          error-message "tag must not be blocked";
        }
      }
    }
  }
}`,
	})
	require.NoError(t, err)

	_, err = NewParser(schema).Parse("invert-test {\n  name allowed;\n  tags [ good ok ];\n}\n")
	require.NoError(t, err)

	_, err = NewParser(schema).Parse("invert-test {\n  name reserved;\n}\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "name must not be reserved")

	_, err = NewParser(schema).Parse("invert-test {\n  tags [ good blocked ];\n}\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tag must not be blocked")

	_, err = NewSetParser(schema).Parse("set invert-test name reserved")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "name must not be reserved")

	_, err = NewSetParser(schema).Parse("set invert-test name allowed")
	require.NoError(t, err)
}
