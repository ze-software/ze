// Design: docs/guide/developer-setup.md -- the setup area as one command
//
// actions.go contains the ported Python setup area. The dispatch, help line,
// and two refusals are in internal/le/le/action. Only the TABLE remains here.
//
// EIGHT ACTIONS REPLACE TWO FLAGS, THE CLAUDE SERVER BOOTSTRAP, THE
// GENERATED-PROTO PIPELINE, THE LOCAL WEB SERVER AND THE APPLIANCE MODULE
// FILL. The first three actions represent the effective invocations of the
// old setup tool. The script declared --check and --no-vendor. These flags have four combinations, but
// only three can differ. The --no-vendor flag never reaches a check run because
// check mode returns before the vendoring step.
//
//	install          probe, install what is missing, then synchronize vendor/
//	check            probe only, change nothing, and fail on a required tool
//	tools            install as above and do not change vendor/
//	claude-server    provision the pinned Ubuntu development server
//	proto            regenerate both protobuf Go files
//	proto-json-tags  apply explicit proto json_name options to generated Go
//	web              initialize an isolated config and run the local web server
//	appliance-modules  download every gokrazy instance's modules into third_party/gokrazy/modcache

// THE BARE COMMAND LISTS THE ACTIONS AND RUNS NOTHING. `setup install` is the
// install run that the bare name used to start. A developer types an area name
// to read what it holds, and this area holds one long run that changes the
// machine, so the bare name must answer with the table rather than start it
// (owner directive, 2026-09-02).

package setup

import (
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// area is the name this command is typed as.
const area = "setup"

// The verbs, named once because each is spelled in the table, in the dispatch
// below and in the tests.
const (
	installVerb       = "install"
	checkVerb         = "check"
	toolsVerb         = "tools"
	claudeServerVerb  = "claude-server"
	protoVerb         = "proto"
	protoJSONTagsVerb = "proto-json-tags"
	webVerb           = "web"
	modulesVerb       = "appliance-modules"
)

// doesInstall is the vocabulary verb the install names of this area perform.
const doesInstall = "install"

// actions is the whole command surface.
//
// No action carries a Gate: people and native owners invoke the setup entry
// points directly.
var actions = leaction.New(area,
	leaction.Action{
		Verb:    installVerb,
		Heavy:   true,
		Writes:  true,
		Summary: "install every dev tool and sync vendor/",
		Why:     "install every tool a Ze dev or test workflow needs, then bring vendor/ in step with go.mod",
		Answer:  func() (any, int) { return run(false, true) },
	},
	leaction.Action{
		Verb:    checkVerb,
		Summary: "check every required tool is installed",
		Why:     "probe only; change nothing, and fail when a required tool is missing",
		Answer:  func() (any, int) { return run(true, true) },
	},
	leaction.Action{
		Verb:    toolsVerb,
		Heavy:   true,
		Does:    doesInstall,
		Writes:  true,
		Summary: "install every dev tool, leaving vendor/ alone",
		Why:     "install as `install` does, leave vendor/ alone, and download no zig",
		Answer:  func() (any, int) { return run(false, false) },
	},
	leaction.Action{
		Verb:    claudeServerVerb,
		Heavy:   true,
		Does:    doesInstall,
		Writes:  true,
		Summary: "provision the Ubuntu Claude development server",
		Why:     "provision the pinned Ubuntu Claude development server",
		Parameters: []leaction.Parameter{
			{Keyword: "user", Kind: leaction.KindLabel, Help: "the account to provision", Value: "username", Requirement: leaction.Optional},
			// Needed only when the server holds no key yet: installKey refuses
			// the run without it, and says so with this keyword in the line.
			{Keyword: "ssh-key-dir", Kind: leaction.KindPath, Help: "the directory holding the SSH keys to install", Value: "path", Requirement: leaction.Optional},
		},
		AnswerArgs: runClaudeServer,
	},
	leaction.Action{
		Verb:    protoVerb,
		Heavy:   true,
		Does:    "update",
		Writes:  true,
		Summary: "regenerate the protobuf Go files",
		Why:     "regenerate the checked-in protobuf Go files with pinned native plugins",
		Answer:  runProtoGenerate,
	},
	leaction.Action{
		Verb:    protoJSONTagsVerb,
		Does:    "update",
		Writes:  true,
		Summary: "apply proto json_name options to generated tags",
		Why:     "apply explicit proto json_name options to generated Go tags",
		Answer:  runProtoJSONTags,
	},
	leaction.Action{
		Verb:    webVerb,
		Heavy:   true,
		Does:    "start",
		Writes:  true,
		Summary: "run the local web server on an isolated config",
		Why:     "initialize an isolated config and run the local web server on port 3443",
		Answer:  runWebTestServer,
	},
	leaction.Action{
		Verb:    modulesVerb,
		Heavy:   true,
		Does:    doesInstall,
		Writes:  true,
		Summary: "download the gokrazy builddir modules",
		Why:     "download every module each deploy/appliance/*/builddir needs into third_party/gokrazy/modcache, so an image build under GOPROXY=off finds it",
		Answer:  runApplianceModules,
	},
)

// Actions answers the command surface as data, so the listing, the Subs line
// help renders, and the test that checks them all read one table.
func Actions() leaction.List { return actions.Actions() }

// Subs is the one-line hint help renders under the command.
func Subs() string { return actions.Subs() }

// Answer is the `le setup` command. Every command line reaches the action
// table, which answers the listing for a bare one (leaction.Area.Answer).
func Answer(args []string) (any, int) {
	return actions.Answer(args)
}

// run runs every action in this area. The two options that each action passes
// are the only differences.
//
// Use 2 instead of 1 when the checkout cannot be found. No probe ran in this
// case. The caller can distinguish it from a run that found a missing tool.
func run(check, vendor bool) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	// `tools` is the run that neither checks nor vendors, and it leaves zig alone:
	// only `install` downloads it.
	install := !check && vendor
	setup := &Setup{Root: root, Check: check, Vendor: vendor, ZigDownload: install}
	return setup.Run()
}

// runApplianceModules fills the gokrazy module cache over the checkout this
// command was run in. It answers 2 when the checkout cannot be found, as run
// does.
func runApplianceModules() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	setup := &Setup{Root: root}
	return setup.FillApplianceModules()
}
