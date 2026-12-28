// Design: docs/architecture/api/commands.md -- validation source selection.
// Related: cmd_validate.go -- the local pending adapter.
// Related: config_data.go -- the modeled file validation adapter.

package cli

import (
	"errors"
	"io/fs"

	editor "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// readValidationSource judges the actual source selected by pending before it
// reads bytes. A confined committed neighbor cannot authorize an escaping draft.
func readValidationSource(route command.Route, tokens []string, file string, pending bool) ([]byte, string, *opererr.Error) {
	selected := file
	if pending {
		if cliio.IsStdin(file) {
			return nil, "", opererr.New("pending validation cannot read standard input",
				"A saved draft needs a configuration filename.", "ze config validate --pending <file>")
		}
		selected += ".draft"
	}
	readPath, pathRefusal := command.CallerPath(route, "show config validation", tokens, selected)
	if pathRefusal != nil {
		return nil, "", pathRefusal
	}
	data, err := cliio.ReadFile(readPath)
	if err != nil {
		var fix textbuf.Buffer
		fix.Str("ze config validate ")
		if pending {
			fix.Str("--pending ")
		}
		command.WriteInvocationValue(&fix, file)
		return nil, "", opererr.Wrap(err, "configuration source "+selected+" could not be read",
			"No validation result is available; make the selected source readable and retry.", fix.String())
	}
	if !pending {
		return data, selected, nil
	}
	data, refusal := pendingConfiguration(route, tokens, file, data)
	if refusal != nil {
		return nil, "", refusal
	}
	return data, selected, nil
}

// pendingConfiguration answers the configuration that draft stands for, over the
// committed one in file. A file that is not there yet is an empty configuration.
func pendingConfiguration(route command.Route, tokens []string, file string, draft []byte) ([]byte, *opererr.Error) {
	readPath, pathRefusal := command.CallerPath(route, "show config validation", tokens, file)
	if pathRefusal != nil {
		return nil, pathRefusal
	}
	var fix textbuf.Buffer
	fix.Str("ze config validate ")
	command.WriteInvocationValue(&fix, file)
	committed, err := cliio.ReadFile(readPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, opererr.Wrap(err, "configuration "+file+" could not be read",
			"The saved draft holds changes to it, so no validation result is available.", fix.String())
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, opererr.Wrap(err, "the configuration schema could not be loaded",
			"No validation result is available.", "ze doctor")
	}
	content, err := editor.SavedDraftConfiguration(draft, committed, schema)
	if errors.Is(err, editor.ErrDraftNotParsed) {
		return draft, nil // The validation reports the line that does not parse.
	}
	if err != nil {
		return nil, opererr.Wrap(err, "the saved draft of "+file+" could not be applied to it",
			"No validation result is available.", fix.String())
	}
	return content, nil
}
