// Design: docs/architecture/appliance/release-build.md -- the `le build release` command surface.
// Related: targets.go -- authoritative target matrix and target lookup.
// Related: register.go -- leroot registration and answer shape.
package buildrelease

import (
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	leaction "github.com/ze-software/ze/internal/le/le/action"
)

const (
	area = "build release"

	kwTag    = "tag"
	kwDir    = "dir"
	kwOutput = "output"
	kwRepo   = "repo"
	kwTarget = "target"
	kwTap    = "tap"

	valCalVerTag = "calver-tag"
	valDirectory = "directory"
	valOwnerRepo = "owner/name"

	helpBuiltArtifactsDir = "directory containing built release artifacts"
	helpGitHubRepo        = "GitHub repository in owner/name form"
)

var actions = leaction.New(area,
	leaction.Action{
		Verb:    "targets",
		Does:    "list",
		Summary: "list the release target matrix and support status",
		Why:     "List every OS/architecture pair in the release matrix, showing whether it is supported and the concrete blocker holding back each unsupported target.",
		Answer:  answerTargets,
	},
	leaction.Action{
		Verb:    "build",
		Heavy:   true,
		Writes:  true,
		Summary: "build and sign release artifacts for a CalVer tag",
		Why:     "Build reproducible archives, Debian and RPM packages, Homebrew formula, checksums, changelog and signatures for a signed CalVer tag.",
		Parameters: []leaction.Parameter{
			{
				Keyword:     kwTag,
				Kind:        leaction.KindRevision,
				Value:       valCalVerTag,
				Help:        "signed CalVer release tag to build",
				Requirement: leaction.Required,
			},
			{
				Keyword:     kwOutput,
				Kind:        leaction.KindPath,
				Value:       valDirectory,
				Help:        "output directory for release artifacts",
				Requirement: leaction.Optional,
			},
			{
				Keyword:     kwTarget,
				Kind:        leaction.KindLabel,
				Value:       "os/arch",
				Help:        "restrict build to one supported os/arch target",
				Requirement: leaction.Optional,
				Repeat:      true,
			},
		},
		AnswerArgs: func(_ leaction.Arguments) (any, int) {
			return stubNotImplemented("build", "Phase 8 and Phase 9")
		},
	},
	leaction.Action{
		Verb:    "draft",
		Does:    "create",
		Writes:  true,
		Summary: "create or update a draft GitHub release for a tag",
		Why:     "Create a draft GitHub release on the named tag with CHANGELOG.md notes and upload every built artifact, replacing existing draft assets on re-run.",
		Parameters: []leaction.Parameter{
			{
				Keyword:     kwTag,
				Kind:        leaction.KindRevision,
				Value:       valCalVerTag,
				Help:        "signed CalVer release tag for the draft release",
				Requirement: leaction.Required,
			},
			{
				Keyword:     kwRepo,
				Kind:        leaction.KindLabel,
				Value:       valOwnerRepo,
				Help:        helpGitHubRepo,
				Requirement: leaction.Optional,
			},
			{
				Keyword:     kwDir,
				Kind:        leaction.KindPath,
				Value:       valDirectory,
				Help:        helpBuiltArtifactsDir,
				Requirement: leaction.Optional,
			},
		},
		AnswerArgs: func(_ leaction.Arguments) (any, int) {
			return stubNotImplemented("draft", "Phase 11")
		},
	},
	leaction.Action{
		Verb:    "rebuild",
		Does:    "build",
		Heavy:   true,
		Writes:  true,
		Summary: "rebuild unsigned release artifacts and write hash list",
		Why:     "Rebuild every supported target unsigned from a git archive of the tag and emit the deterministic SHA-256 hash list used by CI verification.",
		Parameters: []leaction.Parameter{
			{
				Keyword:     kwTag,
				Kind:        leaction.KindRevision,
				Value:       valCalVerTag,
				Help:        "CalVer release tag to rebuild unsigned",
				Requirement: leaction.Required,
			},
			{
				Keyword:     kwOutput,
				Kind:        leaction.KindPath,
				Value:       valDirectory,
				Help:        "output directory for rebuilt artifacts and hashes",
				Requirement: leaction.Optional,
			},
		},
		AnswerArgs: func(_ leaction.Arguments) (any, int) {
			return stubNotImplemented("rebuild", "Phase 8 and Phase 11")
		},
	},
	leaction.Action{
		Verb:    "publish",
		Writes:  true,
		Summary: "verify CI hashes and publish the draft release",
		Why:     "Compare local release artifacts against the CI rebuild hash list and publish the draft GitHub release and Homebrew tap update only on a full match.",
		Parameters: []leaction.Parameter{
			{
				Keyword:     kwTag,
				Kind:        leaction.KindRevision,
				Value:       valCalVerTag,
				Help:        "CalVer release tag to verify and publish",
				Requirement: leaction.Required,
			},
			{
				Keyword:     kwRepo,
				Kind:        leaction.KindLabel,
				Value:       valOwnerRepo,
				Help:        helpGitHubRepo,
				Requirement: leaction.Optional,
			},
			{
				Keyword:     kwTap,
				Kind:        leaction.KindLabel,
				Value:       valOwnerRepo,
				Help:        "Homebrew tap repository in owner/name form",
				Requirement: leaction.Optional,
			},
			{
				Keyword:     kwDir,
				Kind:        leaction.KindPath,
				Value:       valDirectory,
				Help:        helpBuiltArtifactsDir,
				Requirement: leaction.Optional,
			},
		},
		AnswerArgs: func(_ leaction.Arguments) (any, int) {
			return stubNotImplemented("publish", "Phase 11")
		},
	},
	leaction.Action{
		Verb:    "smoke",
		Does:    "check",
		Heavy:   true,
		Summary: "run package and tarball install smoke checks",
		Why:     "Verify built Debian, RPM, tarball and Homebrew release artifacts install, refuse unsigned RPMs, create the ze account and run ze version.",
		Parameters: []leaction.Parameter{
			{
				Keyword:     kwTag,
				Kind:        leaction.KindRevision,
				Value:       valCalVerTag,
				Help:        "CalVer release tag whose artifacts to smoke-check",
				Requirement: leaction.Required,
			},
			{
				Keyword:     kwDir,
				Kind:        leaction.KindPath,
				Value:       valDirectory,
				Help:        helpBuiltArtifactsDir,
				Requirement: leaction.Optional,
			},
		},
		AnswerArgs: func(_ leaction.Arguments) (any, int) {
			return stubNotImplemented("smoke", "Phase 11")
		},
	},
)

// Actions answers the command surface as structured data.
func Actions() leaction.List { return actions.Actions() }

// Subs is the action summary that help renders.
func Subs() string { return actions.Subs() }

// Answer is the `le build release` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }

// answerTargets returns the complete target matrix as structured data for
// rendering through the shared pipe layer.
func answerTargets() (any, int) {
	all := AllTargets()
	supported := 0
	for i := range all {
		if all[i].Supported {
			supported++
		}
	}
	return TargetsResult{
		Total:       len(all),
		Supported:   supported,
		Unsupported: len(all) - supported,
		Targets:     all,
	}, 0
}

// stubNotImplemented reports a Phase 1 wiring stub error for verbs whose
// implementation lands in later phases of spec-release-build.
func stubNotImplemented(verb, phase string) (any, int) {
	var problem textbuf.Buffer
	problem.Str("le build release ").Str(verb).Str(" is not yet implemented")
	var why textbuf.Buffer
	why.Str("Phase 1 wires the command surface; ").Str(verb).Str(" lands in ").Str(phase).Str(" of spec-release-build.")
	leaction.ReportError(opererr.New(problem.String(), why.String(), targetsCommand))
	return nil, 1
}
