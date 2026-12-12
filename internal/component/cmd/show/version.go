// Design: docs/architecture/api/commands.md -- show version local and daemon routes
// Related: show.go -- registerShowMetadata, the shape and columns of show version
// Related: version_list.go -- show version list, the child this command's pipes stop at
//
// `show version` answers on both routes through one payload builder
// (showVersionPayload): the daemon RPC (ze-cmd:show-version,
// handleShowVersion) for every remote surface, and the local handler
// (showVersionLocal) for `ze show version`, which reports the binary the
// caller runs. Bare, it answers the release line (zeversion.Short). Its
// declared view `| extensive` adds the build details as fields
// (zeversion.BuildIdentity), and the text drawing registered here
// (drawShowVersionExtensive) prints them as the lines `ze version --extended`
// prints, through the same formatter (zeversion.DrawExtended). The retired
// `--extended` flag is declared as a retired spelling with that view as its
// fix, which every local route's flag refusal names
// (command.RefuseUndeclaredFlags).

package show

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	cmdregistry "github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/textbuf"
	zeversion "github.com/ze-software/ze/internal/core/version"
)

const (
	cmdShowVersion = "show version"

	// pipeOpVersionExtensive is the view of show version that adds the build
	// details (keyVersionBuild) beside the release line.
	pipeOpVersionExtensive = "extensive"

	// keyVersionBuild holds the build details `| extensive` adds: the fields
	// of zeversion.Identity, under the keys `show system triage` uses too.
	keyVersionBuild = "build"

	// flagVersionExtendedRetired is the flag `| extensive` replaced.
	flagVersionExtendedRetired = "--extended"

	// versionExtendedRetiredWhy says why the retired flag is refused.
	versionExtendedRetiredWhy = "show version takes no flag: its build details are the | extensive view"
)

// versionDetailIndent indents the build detail lines under the release line,
// past its "version" label.
var versionDetailIndent = strings.Repeat(" ", len(keyVersion))

var (
	errVersionNoReleaseLine = errors.New(`the answer carries no release line under "version"`)
	errVersionNoBuild       = errors.New(`the answer carries no build details under "build"`)
)

// registerShowVersion declares the `| extensive` view of show version, the
// retired `--extended` flag it replaced, the text drawing of its answer, and
// its local route. The daemon route is the ze-cmd:show-version RPC registered
// with the other show RPCs.
func registerShowVersion() {
	command.RegisterPipeFilters([]string{cmdShowVersion}, command.PipeFilter{
		Name:        pipeOpVersionExtensive,
		Description: "Also show the build details: commit, Go toolchain, platform and image",
		Argument:    command.ArgNone,
	})
	// The local routes refuse a flag show version does not declare before its
	// handler runs, and name a flag declared here as retired with its
	// replacement (command.RefuseUndeclaredFlags), so `--extended` is fixed
	// with the view rather than with the command's help.
	command.RegisterRetiredSpellings([]string{cmdShowVersion}, command.RetiredSpelling{
		Pattern:     flagVersionExtendedRetired,
		Why:         versionExtendedRetiredWhy,
		Replacement: cmdShowVersion + " | " + pipeOpVersionExtensive,
	})
	command.MustRegisterEnvelopeTextRenderer([]string{keyVersion, keyVersionBuild}, drawShowVersionExtensive)
	command.MustRegisterLocalAnswerMeta(cmdShowVersion, showVersionLocal, command.RenderLocalAnswer, cmdregistry.Meta{
		ShortHelp: "Show the running Ze version and build date",
		Mode:      "offline",
	})
}

// showVersionPayload is the answer of show version for the pipe operations
// the line declares: the release line, and beside it the build details when
// the operator asked for `| extensive`. Both routes answer through it.
func showVersionPayload(declared []command.PipeOperation) plugin.Map {
	answer := plugin.Map{keyVersion: zeversion.Short()}
	extended := slices.ContainsFunc(declared, func(op command.PipeOperation) bool {
		return op.Name == pipeOpVersionExtensive
	})
	if extended {
		answer[keyVersionBuild] = zeversion.BuildIdentity()
	}
	return answer
}

// versionExtensiveAnswer is the `| extensive` answer of show version as its
// text drawing reads it back from JSON.
type versionExtensiveAnswer struct {
	Version string              `json:"version"`
	Build   *zeversion.Identity `json:"build"`
}

// drawShowVersionExtensive draws the `| extensive` answer of show version: the
// lines zeversion.DrawExtended writes for the payload it is handed, the first
// beside the "version" label and the rest indented under it, which is how the
// text table laid out the build details when they were one multi-line string.
// It draws only the payload, never the running binary, so a daemon's answer
// reads as that daemon's build. An answer missing either part is refused.
func drawShowVersionExtensive(raw json.RawMessage) (string, error) {
	var answer versionExtensiveAnswer
	if err := json.Unmarshal(raw, &answer); err != nil {
		return "", fmt.Errorf("show version build details: %w", err)
	}
	if answer.Version == "" {
		return "", errVersionNoReleaseLine
	}
	if answer.Build == nil {
		return "", errVersionNoBuild
	}
	var tb textbuf.Buffer
	label := keyVersion
	for line := range strings.SplitSeq(zeversion.DrawExtended(answer.Version, *answer.Build), "\n") {
		tb.Str(label).Str("  ").Str(line).Byte('\n')
		label = versionDetailIndent
	}
	return tb.String(), nil
}

// handleShowVersion answers the daemon's version. The dispatcher refuses a
// flag before the handler runs, so only the declared view reaches it.
func handleShowVersion(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   showVersionPayload(validated.PipeOperations()),
	}, nil
}

// showVersionLocal answers `ze show version` in the caller's process, for the
// binary the caller runs. The model declares no leaf and no flag for show
// version, so the local route has refused every flag, the retired
// `--extended` with the view that replaced it, before this runs.
func showVersionLocal(validated command.ValidatedArgs) command.LocalAnswer {
	return command.LocalAnswer{Payload: showVersionPayload(validated.PipeOperations())}
}
