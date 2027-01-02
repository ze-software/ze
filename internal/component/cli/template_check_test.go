// Design: docs/architecture/config/yang-config-design.md -- original-tree validation
// Related: validator.go -- sectionErrors, which runs the registered checks
// Related: model_commands_commit.go -- the commit subcommands

package cli

import (
	"testing"

	"github.com/stretchr/testify/require"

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
      leaf host { type string; }
      leaf port { type uint16; }
    }
  }
}`

// VALIDATES: AC-19 and A-3 of spec-fleet-2-config-templates. Each commit
// subcommand of the editor, over a file and in a session, refuses a template
// that no device could use, names the template, the place in it and the fix, and
// writes nothing. `force` does not commit over it. The recovery view still opens
// the candidate, so the operator can correct it.
// PREVENTS: an editor that commits a template which the next load refuses, and a
// refusal that prints a value of the template.
// MUTATION: remove the RegisterLocatedTreeValidator call from
// register_template_check.go in the config package.
func TestTemplateCheckEntryPoints(t *testing.T) {
	const place = "template-check template edge source: column 10 of line 3 of the template: "
	const confirmed = "commit confirmed 60"
	entry := []string{"template-check", "template", "edge"}

	for _, user := range []string{"", "alice"} {
		name := "file"
		if user != "" {
			name = "session"
		}
		t.Run(name, func(t *testing.T) {
			t.Cleanup(yangtest.UseModule(t, "ze-template-check-conf.yang", templateCheckYANG))
			model, store, configPath := newCommitGrammarModel(t, user)
			before, err := store.ReadFile(configPath)
			require.NoError(t, err)
			require.NoError(t, model.editor.SetValue(entry, "source", "template-check {\n  box {\n    port hunter2;\n  }\n}"))

			for _, command := range []string{"commit verify", "commit now", "commit now force", confirmed} {
				result, err := model.dispatchCommand(command)
				status, shown := result.statusMessage, result.output
				if user == "" && command == confirmed {
					// Over a file, this one subcommand answers its refusal
					// as the error of the command (cmdCommitConfirmed).
					require.Error(t, err, command)
					status, shown = err.Error(), err.Error()
				} else {
					require.NoError(t, err, command)
				}
				require.Contains(t, status, "1 error(s)", command)
				require.Contains(t, shown, place, command)
				require.Contains(t, shown, "fix: ", command)
				require.NotContains(t, shown, "hunter2", command)
			}
			after, err := store.ReadFile(configPath)
			require.NoError(t, err)
			require.Equal(t, string(before), string(after), "a refused commit changed the active configuration")

			_, err = model.editor.RecoverableTree()
			require.NoError(t, err)

			require.NoError(t, model.editor.SetValue(entry, "source", "template-check {\n  box {\n    port 22;\n  }\n}"))
			validation := model.validator.ValidateTransition(model.editor.OriginalContent(), model.editor.WorkingContent())
			require.Empty(t, validation.Errors, "a correct template is accepted")
		})
	}
}
