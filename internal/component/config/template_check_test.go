// Design: docs/architecture/config/yang-config-design.md -- original-tree validation
// Related: register_template_check.go -- refuseTemplateSources, the registered check
// Related: template_text.go -- TemplateRefusal, the place inside a template

package config

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// templateCheckYANG has a leaf that holds a template, and the settings that a
// template of these tests sets. No shipped module has such a leaf yet.
const templateCheckYANG = `module ze-template-check-conf {
  yang-version 1.1;
  namespace "urn:ze:template-check";
  prefix check;
  import ze-extensions { prefix ze; }
  container template-check {
    list template {
      key "name";
      leaf name { type string; }
      leaf source { type string; ze:config-template; }
    }
    container box {
      leaf host { type string; }
      leaf port { type uint16; }
    }
  }
}`

const (
	goodTemplate = "template-check {\n  box {\n    host {{.DeviceName}};\n  }\n}"
	// badTemplate has a value the schema refuses, at column 10 of line 3.
	badTemplate      = "template-check {\n  box {\n    port hunter2;\n  }\n}"
	badTemplatePlace = "template-check template edge source: column 10 of line 3 of the template: "
)

// templateCheckConfig is a configuration with one template, named edge.
func templateCheckConfig(source string) string {
	return "template-check { template edge { source " + QuoteIfNeeded(source) + "; } }"
}

// VALIDATES: AC-19 and AC-22. A refusal names the line and the column of the
// word that is wrong, counted inside the template.
// PREVENTS: a refusal that sends the operator to the start of the line, or to
// the word after the wrong one.
// MUTATION: return textPlace{line: line} from consumedOn, and the rows about the
// name of a statement answer no column. Return 0 from refusedColumn, and every
// row with a column fails. Return t unchanged from token.atValue, and the last
// three rows answer the column of the ";".
func TestTemplateRefusalNamesTheColumn(t *testing.T) {
	schema := templateTestSchema()
	for _, tc := range []struct {
		name, source string
		line, column int
	}{
		{"unknown statement", "system {\n  hots x;\n}", 2, 3},
		{"unknown statement at the top", "system { host a; }\n hots x;", 2, 2},
		{"unknown statement after inactive", "system {\n  inactive: hots x;\n}", 2, 13},
		{"unknown placeholder", "system {\n  host edge-{{.Nope}};\n}", 2, 13},
		{"placeholder with no end", "system {\n  host {{.Group;\n}", 2, 8},
		{"placeholder as a name", "system {\n  {{.Group}} x;\n}", 2, 3},
		{"value out of its type", "system {\n  port hunter2;\n}", 2, 8},
		{"value outside the enumeration", "system {\n  mode hunter2;\n}", 2, 8},
		{"clear password", "system {\n  password hunter2;\n}", 2, 12},
		{"clear secret", "system {\n  token hunter2;\n}", 2, 9},
		{"ephemeral leaf", "system {\n  plaintext-password hunter2;\n}", 2, 3},
		{"template in a template", "bus { hub { template inner {\n  source x;\n} } }", 2, 3},
		{"placeholder in raw words", "\nwords {{.Group}};", 2, 7},
		{"brace too many", "system { host a; }\n }", 2, 2},
		{"NUL byte", "system {\n  host \x00x;\n}", 2, 8},
		{"NUL byte on line 1", "\x00", 1, 1},
		{"last value of a one-line entry", "\npeer a r hunter2;", 2, 10},
		// The parser keeps no column for a member of a list: the line alone,
		// and never the column of the ";".
		{"member of a list", "rule a {\n  port [ 80 hunter2 443 ];\n}", 2, 0},
		{"repeated member deactivated", "system {\n  path [ a a inactive:a ];\n}", 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refusal := requireTemplateRefusal(t, CheckTemplateSource(tc.source, schema), tc.source)
			line, _ := refusal.Line()
			column, _ := refusal.Column()
			require.Equal(t, []int{tc.line, tc.column}, []int{line, column}, refusal.Error())
			require.NotContains(t, refusal.Error(), hiddenWord)
		})
	}

	refusal := requireTemplateRefusal(t, CheckTemplateSource("", schema), "an empty template")
	_, named := refusal.Column()
	require.False(t, named, "a refusal of the whole text names no column")
}

// VALIDATES: a refusal of an ordinary configuration keeps its text: the line,
// and no column.
// PREVENTS: the column of a template in every parse refusal of Ze.
// MUTATION: print col in LineError.Error.
func TestParseRefusalKeepsItsText(t *testing.T) {
	_, err := NewParser(templateTestSchema()).Parse("system {\n  flag x;\n}")
	require.Error(t, err)
	require.Contains(t, err.Error(), "line 2: ")
	require.NotContains(t, err.Error(), "column")
}

// VALIDATES: AC-19 and AC-22 at each load: a start, a reload, a boot and the
// read that a managed device, `ze doctor` and a restore judge a text with. Each
// names the template, the place in it and the fix, and prints no value of it. A
// start leaves out the block of the template and reports it: every other load
// refuses the configuration.
// PREVENTS: a template that one door accepts and another refuses, and one bad
// template that keeps a router down.
// MUTATION: remove the RegisterLocatedTreeValidator call from
// register_template_check.go.
func TestTemplateCheckAtEachLoad(t *testing.T) {
	t.Cleanup(yangtest.UseModule(t, "ze-template-check-conf.yang", templateCheckYANG))
	path := filepath.Join(t.TempDir(), "test.conf")
	requirePlace := func(t *testing.T, refusal error) {
		t.Helper()
		require.ErrorContains(t, refusal, badTemplatePlace)
		require.ErrorContains(t, refusal, "\nfix: ")
		require.NotContains(t, refusal.Error(), hiddenWord)
	}

	for _, tc := range []struct {
		name string
		load func(text string) error
	}{
		{"LoadConfig", func(text string) error { _, err := LoadConfig(text, path, nil); return err }},
		{"ReadConfig", func(text string) error { _, err := ReadConfig(text, path, nil); return err }},
		{"LoadReloadConfig", func(text string) error { _, err := LoadReloadConfig(text, path, nil, nil); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, tc.load(templateCheckConfig(goodTemplate)))

			err := tc.load(templateCheckConfig(badTemplate))
			require.ErrorIs(t, err, ErrCustomValidation)
			requirePlace(t, err)
		})
	}

	for _, tc := range []struct {
		name string
		load func(string, string, []string) (*LoadConfigResult, error)
	}{
		{"LoadConfigForStart", LoadConfigForStart},
		{"ReadConfigForStart", ReadConfigForStart},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := tc.load(templateCheckConfig(goodTemplate), path, nil)
			require.NoError(t, err)
			require.Empty(t, result.ExcludedBlocks)

			result, err = tc.load(templateCheckConfig(badTemplate), path, nil)
			require.NoError(t, err)
			require.Len(t, result.ExcludedBlocks, 1)
			excluded := result.ExcludedBlocks[0]
			require.Equal(t, "template-check/template[edge]", excluded.Path)
			require.Empty(t, excluded.KeptEffect, "the block is left out")
			requirePlace(t, excluded.Cause)
		})
	}
}

// VALIDATES: a start judges each template at its own block, so a feature that
// registers that block as a closed one keeps the bad template in the running
// configuration, and the good template beside it is not reported.
// PREVENTS: one bad template that keeps a hub down.
// MUTATION: leave BlockPath empty in templateSourceCheck.leaf.
func TestTemplateCheckKeepsAClosedBlockAtStart(t *testing.T) {
	t.Cleanup(yangtest.UseModule(t, "ze-template-check-conf.yang", templateCheckYANG))
	t.Cleanup(snapshotServiceBlocks())
	require.NoError(t, RegisterClosedBlock("template-check/template[*]", "template", "no device receives it"))

	text := "template-check { template good { source " + QuoteIfNeeded(goodTemplate) + "; } template edge { source " +
		QuoteIfNeeded(badTemplate) + "; } }"
	result, err := ReadConfigForStart(text, filepath.Join(t.TempDir(), "test.conf"), nil)
	require.NoError(t, err)
	require.Len(t, result.ExcludedBlocks, 1)
	excluded := result.ExcludedBlocks[0]
	require.Equal(t, "template-check/template[edge]", excluded.Path)
	require.Equal(t, "no device receives it", excluded.KeptEffect)
	require.ErrorContains(t, excluded.Cause, badTemplatePlace)
	require.NotContains(t, excluded.Cause.Error(), hiddenWord)
}

// VALIDATES: the registered check answers a refusal with a code that `ze show
// diagnostic` explains, and a problem, a reason and a fix. A key that holds a
// space is quoted, as an operator types it. A deactivated template is not judged.
// PREVENTS: the code config-validator-unavailable, which says that the check
// could not run.
// MUTATION: return the failures of CheckTemplateSources without the CodedError.
func TestTemplateCheckAnswersACodedRefusal(t *testing.T) {
	t.Cleanup(yangtest.UseModule(t, "ze-template-check-conf.yang", templateCheckYANG))
	require.NotNil(t, diagnostic.Lookup(CodeConfigTemplateInvalid))

	require.Empty(t, refuseTemplateSources(nil))
	schema, err := YANGSchema()
	require.NoError(t, err)
	tree, err := NewParser(schema).Parse(`template-check { template "edge west" { source ""; } }`)
	require.NoError(t, err)

	failures := refuseTemplateSources(tree)
	require.Len(t, failures, 1)
	require.Equal(t, "template-check/template[edge west]", failures[0].BlockPath)
	coded, ok := errors.AsType[*CodedError](failures[0].Err)
	require.True(t, ok)
	require.Equal(t, CodeConfigTemplateInvalid, coded.Code)
	refusal, ok := errors.AsType[*opererr.Error](failures[0].Err)
	require.True(t, ok)
	require.Equal(t, `template-check template "edge west" source: the template is empty`, refusal.Problem())
	require.NotEmpty(t, refusal.Why())
	require.NotEmpty(t, refusal.Fix())

	_, err = ReadConfig("template-check { inactive: template edge { source "+QuoteIfNeeded(badTemplate)+"; } }",
		filepath.Join(t.TempDir(), "test.conf"), nil)
	require.NoError(t, err)
}
