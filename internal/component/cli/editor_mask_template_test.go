// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- the secrets inside a template
// Related: editor_mask.go -- changedSecretsBetween, DisplayContentAtPath
// Related: editor_delta.go -- prepareDeltaCommit

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	maskedTemplateLeaf  = "source"
	maskedTemplateGuard = "hub.template.edge.source (line 2 of the template)"
)

// templateEditorSchema has a ze:config-template leaf at hub.template{name}.source
// and the ze:sensitive leaf that a template can hold.
func templateEditorSchema() *config.Schema {
	token := config.Leaf(config.TypeString)
	token.Sensitive = true
	source := config.Leaf(config.TypeString)
	source.ConfigTemplate = true
	template := config.List(config.TypeString, config.Field(maskedTemplateLeaf, source))
	template.KeyName = "name"

	schema := config.NewSchema()
	schema.Define("box", config.Container(
		config.Field("host", config.Leaf(config.TypeString)), config.Field("token", token)))
	schema.Define("hub", config.Container(config.Field("template", template)))
	return schema
}

func templateEditorTree(source string) *config.Tree {
	entry := config.NewTree()
	entry.Set(maskedTemplateLeaf, source)
	tree := config.NewTree()
	tree.GetOrCreateContainer("hub").AddListEntry("template", "edge", entry)
	return tree
}

func templateEditorSource(host, token string) string {
	return "box {\n\ttoken " + config.QuoteIfNeeded(token) + ";\n\thost " + host + ";\n}"
}

// VALIDATES: AC-20. A compare at the template leaf, at its entry and at the top
// names a secret that changed behind the same placeholder, and no change that
// the display shows.
// PREVENTS: a compare that prints two equal texts for a rotated key.
// MUTATION: remove leaf.ConfigTemplate from changedSecretAtLeaf.
func TestCompareAtTemplateLeaf(t *testing.T) {
	ed := &Editor{schema: templateEditorSchema(), treeValid: true}
	base := templateEditorTree(templateEditorSource("a", "old"))
	rotated := templateEditorTree(templateEditorSource("a", "new"))
	renamed := templateEditorTree(templateEditorSource("b", "old"))

	entry := []string{"hub", "template", "edge"}
	leaf := []string{"hub", "template", "edge", maskedTemplateLeaf}
	require.Equal(t, []string{maskedTemplateLeaf}, ed.changedSecretsBetween(base, rotated, leaf))
	require.Equal(t, []string{maskedTemplateLeaf}, ed.changedSecretsBetween(base, rotated, entry))
	require.Equal(t, []string{"hub.template.edge.source"}, ed.changedSecretsBetween(base, rotated, nil))
	require.Empty(t, ed.changedSecretsBetween(base, renamed, leaf))
	require.Empty(t, ed.changedSecretsBetween(base, base, leaf))
}

// VALIDATES: AC-20 and AC-25. The editor shows a template with its secret
// hidden, and keeps the stored text for a commit.
// PREVENTS: a display that prints the key, or one that masks the edited tree.
// MUTATION: remove MaskTemplateSources from maskClone in the config package.
func TestEditorShowsTemplateMasked(t *testing.T) {
	const key = "a-stored-key"
	ed := &Editor{schema: templateEditorSchema(), tree: templateEditorTree(templateEditorSource("a", key)), treeValid: true}
	shown := ed.DisplayContentAtPath(nil)
	require.NotContains(t, shown, key)
	require.Contains(t, shown, config.SecretDataPlaceholder)
	require.Contains(t, ed.ContentAtPath(nil), key)
}

// VALIDATES: AC-25. The validator of the editor refuses a template copied from a
// display, and accepts the stored text.
// PREVENTS: a preview that passes a text which the commit refuses.
// MUTATION: call RejectMaskedSecretLeaves in place of RejectMaskedEdit in
// validateCore.
func TestValidatorRefusesMaskedTemplate(t *testing.T) {
	schema := templateEditorSchema()
	refusals := func(token string) string {
		text := config.Serialize(templateEditorTree(templateEditorSource("a", token)), schema)
		result, _, err := (&ConfigValidator{schema: schema}).validateCore(text)
		require.NoError(t, err)
		messages := make([]string, 0, len(result.Errors))
		for i := range result.Errors {
			messages = append(messages, result.Errors[i].Message)
		}
		return strings.Join(messages, "\n")
	}
	require.Contains(t, refusals(config.SecretDataPlaceholder), maskedTemplateGuard)
	require.NotContains(t, refusals("a-stored-key"), maskedTemplateGuard)
}

// VALIDATES: AC-25. The commit of the working text and the delta commit, which
// REST, gRPC and gNMI use, refuse a template copied from a display.
// PREVENTS: a commit path that stores the placeholder in place of a secret.
// MUTATION: call RejectMaskedSecretLeaves in place of RejectMaskedEdit in
// commitContent, or in prepareDeltaCommit.
func TestCommitRefusesMaskedTemplate(t *testing.T) {
	schema := templateEditorSchema()
	stored := &Editor{schema: schema, tree: templateEditorTree(templateEditorSource("a", "a-stored-key")), treeValid: true}
	content, _, err := stored.commitContent(false)
	require.NoError(t, err)
	require.Contains(t, content, "a-stored-key")

	masked := templateEditorTree(templateEditorSource("a", config.SecretDataPlaceholder))
	_, _, err = (&Editor{schema: schema, tree: masked, treeValid: true}).commitContent(false)
	require.ErrorContains(t, err, maskedTemplateGuard)

	_, err = (&Editor{schema: schema, tree: masked, treeValid: true}).prepareDeltaCommit(
		config.Serialize(masked, schema), sourceaccess.LocalCommitOrigin(), time.Time{}, nil)
	require.ErrorContains(t, err, maskedTemplateGuard)
}
