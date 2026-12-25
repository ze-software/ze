// Design: docs/architecture/config/yang-config-design.md -- a commit whose previous configuration cannot be read
// Related: plugin_verify.go -- VerifyPluginConfigContentTransition, which compares the two configurations

package config

import (
	"context"
	"log/slog"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

// ParsePreviousForValidation parses the configuration that a candidate
// replaces. For text that cannot be read, tree is nil and unreadable says so to
// the operator. The candidate is then judged as if nothing came before it, and
// the caller MUST show unreadable, because no check sees what such a commit
// removes. It is no refusal: the commit can be the repair of that text.
func ParsePreviousForValidation(previous string) (tree *Tree, unreadable *opererr.Error) {
	tree, err := ParseTreeForValidation(previous)
	if err != nil {
		return nil, opererr.Wrap(err,
			"the previous configuration cannot be read, so Ze did not compare this commit with it",
			"nothing checked what the commit removes, such as an address that a BGP peer still uses",
			`look at what the commit removes: "show | compare" in the editor, or "ze config diff <previous file> <new file>"`)
	}
	return tree, nil
}

// logUncomparedCommit writes unreadable to the log, for a caller whose answer
// has no place for a warning.
func logUncomparedCommit(unreadable *opererr.Error) {
	applyEnvLogger().LogAttrs(context.Background(), slog.LevelWarn, unreadable.Problem(),
		unreadable.LogAttrs(slog.String("code", diagnostic.CodeConfigPluginVerify))...)
}
