// Design: docs/architecture/config/yang-config-design.md -- original-tree validation
// Related: cmd_validate.go -- cmdValidate, runValidation and ValidateContentWithContext

package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// templateCheckYANG has a leaf that holds a template. No shipped module has one
// yet.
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
      leaf port { type uint16; }
    }
  }
}`

// VALIDATES: AC-19 and A-3 of spec-fleet-2-config-templates at `ze config
// validate`, and at the function that a web upload, an API commit and a backup
// edit call. The finding has a code of its own, and the problem, the reason and
// the fix each in its field. The problem names the template and the place in it.
// PREVENTS: the finding config-validator-unavailable, which says that the check
// could not run, and a finding that prints a value of the template.
// MUTATION: return the failures of CheckTemplateSources without the CodedError
// in refuseTemplateSources, and the code differs. Remove its registration, and
// the configuration is accepted.
func TestValidateNamesTheRefusedTemplate(t *testing.T) {
	t.Cleanup(yangtest.UseModule(t, "ze-template-check-conf.yang", templateCheckYANG))
	const place = "template-check template edge source: column 10 of line 3 of the template: "
	path := filepath.Join(t.TempDir(), "test.conf")
	text := func(port string) string {
		source := "template-check {\n  box {\n    port " + port + ";\n  }\n}"
		return "template-check { template edge { source " + config.QuoteIfNeeded(source) + "; } }"
	}

	require.NoError(t, os.WriteFile(path, []byte(text("22")), 0o600))
	require.Equal(t, 0, cmdValidate([]string{"-q", path}), "a correct template is accepted")
	require.NoError(t, ValidateContentWithContext(text("22"), path, config.DaemonValidationContext(true)))

	bad := text("hunter2")
	require.NoError(t, os.WriteFile(path, []byte(bad), 0o600))
	require.Equal(t, 1, cmdValidate([]string{"-q", path}))

	refusals := diagsBySeverity(runValidation(bad, path).Diagnostics, diagnostic.SeverityError)
	require.Len(t, refusals, 1)
	require.Equal(t, config.CodeConfigTemplateInvalid, refusals[0].Code)
	require.Contains(t, refusals[0].Message, place)
	require.NotEmpty(t, refusals[0].Help)
	require.NotEmpty(t, refusals[0].Fix)

	err := ValidateContentWithContext(bad, path, config.DaemonValidationContext(true))
	require.ErrorContains(t, err, place)
	require.ErrorContains(t, err, "fix: "+refusals[0].Fix)
	require.NotContains(t, err.Error(), "hunter2")
}
