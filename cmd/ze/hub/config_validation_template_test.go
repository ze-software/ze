// Design: docs/architecture/config/yang-config-design.md -- original-tree validation
// Related: api.go -- configValidationHook, the commit check of the REST and gRPC sessions

package hub

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/test/yangtest"
)

// TestConfigValidationHookRefusesATemplate commits, through the hook that every
// REST, gRPC and gNMI configuration session runs, a template no device can use.
//
// VALIDATES: AC-19 and A-3 of spec-fleet-2-config-templates at the API commit.
// The refusal names the template, the place in it and the fix, and prints no
// value of the template. A correct template is accepted.
// PREVENTS: an API commit that stores a template the next load refuses.
// MUTATION: remove the RegisterLocatedTreeValidator call from
// register_template_check.go in the config package.
func TestConfigValidationHookRefusesATemplate(t *testing.T) {
	t.Cleanup(yangtest.UseModule(t, "ze-template-check-conf.yang", `module ze-template-check-conf {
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
}`))
	const (
		good = `template-check { template edge { source "template-check {\n  box {\n    port 22;\n  }\n}"; } }`
		bad  = `template-check { template edge { source "template-check {\n  box {\n    port hunter2;\n  }\n}"; } }`
	)
	hook := configValidationHook("test.conf")
	require.NoError(t, hook(good, good), "the control candidate is accepted")

	err := hook(good, bad)
	require.ErrorContains(t, err, "config validation failed:\n")
	require.ErrorContains(t, err, "template-check template edge source: column 10 of line 3 of the template: ")
	require.ErrorContains(t, err, "\n  fix: ")
	require.NotContains(t, err.Error(), "hunter2")
}
