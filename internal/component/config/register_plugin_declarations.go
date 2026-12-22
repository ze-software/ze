// Design: docs/architecture/api/commands.md -- where a command is served
// Related: loader.go -- ReadConfig, the one parse this reader calls
// Related: declared_schemas.go -- PublishDeclaredSchemasForInspection, which runs each external program with no daemon
// Related: ../plugin/declarations.go -- `show plugin declarations`, the reader's one caller
//
// register_plugin_declarations.go closes the seam that lets `show plugin
// declarations` answer for the plugins a config file names.
//
// The dependency runs one way: this package parses the config and imports
// `internal/component/plugin` for PluginConfig, so the plugin package cannot
// import it back. The plugin package therefore declares the reader type and
// this package registers a reader for it, which is the same registration
// pattern every other cross-component seam uses.

package config

import (
	"context"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/cliio"
)

func init() {
	plugin.SetConfiguredPluginReader(readConfiguredPlugins)
}

// readConfiguredPlugins answers the plugins a config file declares, and the
// declare-mode run of each external program this read made.
//
// It goes through ReadConfig, the body of LoadConfig the daemon itself starts
// from, so the command reports the plugin set the daemon would start rather
// than a second reading of the same file. A config the daemon would refuse is
// refused here too, with the loader's own message. ReadConfig and not
// LoadConfig, because this command is daemon-served: LoadConfig would push the
// file's environment block into the answering daemon's log and env settings.
//
// The file is parsed whole, after the step that reads which external endpoints
// it declares (PublishDeclaredSchemasForInspection). Served by a daemon, a
// section of a plugin the daemon started with is read and that step runs no
// program. With no daemon, each external program is queried in declare mode
// (S-3) so its schema and bus declarations join the compiled-in set, and its
// run is handed to the command, which reads the row from it and does not start
// the program again. The first pass alone would not answer this list: it leaves
// out compiled-in endpoints and their dependencies.
//
// Each external plugin is answered with the config's directory as its work
// directory, as the query above and the daemon's live start set it, so the
// query a daemon makes for the row reads a relative run string from the same
// place. A config read from standard input has no directory, and its programs
// run in the working directory of this process (externalWorkDir).
func readConfiguredPlugins(ctx context.Context, path string) (plugin.ConfiguredPlugins, error) {
	input, err := cliio.ReadFile(path)
	if err != nil {
		return plugin.ConfiguredPlugins{}, err
	}
	declared, err := PublishDeclaredSchemasForInspection(ctx, ConfigSource{Text: string(input), Path: path})
	if err != nil {
		return plugin.ConfiguredPlugins{}, err
	}
	loaded, err := ReadConfig(string(input), path, nil)
	if err != nil {
		return plugin.ConfiguredPlugins{}, declared.Explain(err)
	}
	plugins := loaded.Plugins
	workDir := externalWorkDir(path, loaded.ConfigDir)
	for index := range plugins {
		if plugins[index].WorkDir != "" {
			continue
		}
		if !plugins[index].RunsExternalProgram() {
			continue
		}
		plugins[index].WorkDir = workDir
	}
	return plugin.ConfiguredPlugins{Plugins: plugins, Queries: declared.runs}, nil
}
