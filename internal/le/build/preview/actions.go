// Design: docs/contributing/preview-artifacts.md -- the preview command surface.
package buildpreview

import (
	"context"
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const area = "build preview"

var actions = leaction.New(area,
	leaction.Action{Verb: "run", Heavy: true, Summary: "build Linux binaries, archives, .debs and optional images", Why: "Build unsigned previews for Linux amd64 and arm64 and optionally export local Docker images. Each one carries the pinned VPP, except a binary that only the website's router lab runs. The checksummed bundle remains unpublished.", Writes: true,
		Parameters: []leaction.Parameter{
			{Keyword: "output", Kind: leaction.KindPath, Value: "directory", Help: "new directory for the preview bundle", Requirement: leaction.Required},
			{Keyword: "images", Kind: leaction.KindSwitch, Help: "also build and export native Docker images"},
			{Keyword: indexKeyword, Kind: leaction.KindUint, Value: "0-9", Help: "the build's digit of its UTC day, 0 to 9 (default 0)", Requirement: leaction.Optional},
		}, AnswerArgs: func(args leaction.Arguments) (any, int) {
			index, code := releaseIndex(args)
			if code != 0 {
				return nil, code
			}
			root, err := lepath.Root()
			if err != nil {
				leaction.ReportError(opererr.Wrap(err, "preview preparation cannot find the Ze checkout",
					"Compiler inputs cannot be located. Change to the Ze checkout containing go.mod and feature-gates.txt, then run this command there.",
					previewRunCommand(args.One("output"), args.Has("images"), index)))
				return nil, 1
			}
			return runPreview(context.Background(), root, args.One("output"), args.Has("images"), index, realDependencies())
		}},
	leaction.Action{Verb: "check", Summary: "check a prepared preview bundle", Why: "Check file hashes, both Linux targets, feature inventory, the VPP in each binary, archives and .deb packages without running the binaries.",
		Parameters: []leaction.Parameter{{Keyword: "path", Kind: leaction.KindPath, Value: "directory", Help: "directory containing the prepared bundle", Requirement: leaction.Required}},
		AnswerArgs: func(args leaction.Arguments) (any, int) {
			return checkPreview(args.One("path"), inspectBinary)
		}},
)

// indexKeyword names the release digit of the build day the version carries.
const indexKeyword = "index"

// releaseIndex reads the optional index keyword, the build's digit within its
// UTC day: absent, it is 0, the digit of the day's first nightly. The caller
// chooses the digit; the nightly workflow passes the next digit the day has
// not used (third_party/unkernel/nightly.py next-index). A value too large for an int is refused here; any other
// value outside 0-9 is refused by zeversion.DayRelease when prepare names
// the build.
func releaseIndex(args leaction.Arguments) (int, int) {
	if !args.Has(indexKeyword) {
		return 0, 0
	}
	value := args.One(indexKeyword)
	index, err := strconv.Atoi(value)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "preview release index "+value+" is not a number from 0 to 9",
			"The index is the build's digit within its UTC day, 0 to 9: the nightly workflow passes the next digit the day has not used.",
			previewRunCommand(args.One("output"), args.Has("images"), 1)))
		return 0, 1
	}
	return index, 0
}

// Actions describes the registered grammar.
func Actions() leaction.List { return actions.Actions() }

// Subs is the same grammar rendered for help.
func Subs() string { return actions.Subs() }

// Answer dispatches the closed preview grammar.
func Answer(args []string) (any, int) { return actions.Answer(args) }
