// Design: docs/architecture/config/yang-config-design.md -- original-tree validation
// Related: template_text.go -- CheckTemplateSources, the check registered here
// Related: tree_validators_located.go -- how each refusal reaches the entry point that asked

package config

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

// CodeConfigTemplateInvalid is the diagnostic code of a configuration that
// holds a configuration template Ze refuses.
const CodeConfigTemplateInvalid = "config-template-invalid"

// The check follows the ze:config-template mark of the schema, so it judges the
// templates of any module and names none. Registered here, it runs wherever a
// configuration is validated: a load, a commit, an upload and the offline
// validate command.
func init() {
	if err := RegisterLocatedTreeValidator("config-template", refuseTemplateSources); err != nil {
		panic("BUG: config: config template validator: " + err.Error())
	}
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeConfigTemplateInvalid,
		Title: "Configuration template refused",
		Description: "The config holds a configuration template that Ze refuses. The finding names the setting that holds " +
			"the template, the line and the column inside the template where one place is wrong, the reason and the " +
			"correction. It prints no value and no unknown word of the template, because a template that is not accepted " +
			"can hold a secret in clear.",
		Examples: []string{"ze show config validation ze.conf '|' json", "ze show diagnostic " + CodeConfigTemplateInvalid},
	}); err != nil {
		panic("BUG: config: diagnostic code " + CodeConfigTemplateInvalid + ": " + err.Error())
	}
}

// refuseTemplateSources refuses each configuration template of tree that no
// device could use, at the block that holds it.
func refuseTemplateSources(tree *Tree) []TreeFailure {
	schema, err := YANGSchema()
	if err != nil {
		return []TreeFailure{{Err: opererr.Wrap(err, "the configuration templates could not be checked",
			"the compiled config schema is unavailable, so a template that no device can use could be accepted",
			"ze doctor")}}
	}
	if !holdsTemplateSource(tree, schema) {
		return nil
	}
	failures := CheckTemplateSources(tree, schema)
	for i := range failures {
		failures[i].Err = &CodedError{Code: CodeConfigTemplateInvalid, Err: failures[i].Err}
	}
	return failures
}
