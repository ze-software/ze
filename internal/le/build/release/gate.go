// Design: docs/architecture/appliance/release-build.md -- pre-build release gate checks.
// Related: build.go -- invokes CheckReleaseGate before building release artifacts.
package buildrelease

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	gitProgram           = "git"
	ghProgram            = "gh"
	verifyWorkflowFile   = "verify.yml"
	fullSHALen           = 40
	shortSHALen          = 12
	chooseFreshOutputFix = "choose a fresh directory with 'output <dir>'"
	// nightlyBuildURL is the live nightly's description: its version names the
	// digit the nightly took, which counts for the day that version names
	// (docs/contributing/releasing.md, "Release Tagging Rules").
	nightlyBuildURL = "https://nightly.ze-software.net/ze/build.json"
)

// TagMetadata holds the validated git identity of a release tag.
type TagMetadata struct {
	Tag        string
	Parsed     version.ParsedRelease
	CommitFull string
	Commit     string
	CommitTime time.Time
}

// GateDeps supplies injectable checks for CheckReleaseGate and
// ResolveTagMetadata. Any nil field defaults to the real git or gh invocation.
type GateDeps struct {
	Now          func() time.Time
	StatusClean  func(ctx context.Context, repoRoot string) (string, error)
	TagExists    func(ctx context.Context, repoRoot, tag string) (bool, error)
	VerifyTag    func(ctx context.Context, repoRoot, tag string) error
	ResolveTag   func(ctx context.Context, repoRoot, tag string) (commitFull string, commitTime time.Time, err error)
	VerifyCommit func(ctx context.Context, repoRoot, commitFull string) error
}

// CheckReleaseGate enforces every AC-8 pre-build release gate and refuses to
// overwrite a non-empty output directory before any compiler work begins.
func CheckReleaseGate(
	ctx context.Context,
	repoRoot, tag, outputDir string,
	deps GateDeps,
) (TagMetadata, error) {
	parsed, err := version.ParseRelease(tag)
	if err != nil {
		return TagMetadata{}, err
	}
	// Release digit 0 is taken only by the first nightly of its day. Nightlies
	// and releases share the digits of a day, and a release takes one more
	// than the highest digit the day's builds already used, so it is never 0.
	if parsed.Index() == 0 {
		return TagMetadata{}, opererr.New(
			"release tag "+tag+" uses release digit 0, which is reserved for the automated nightly of that day",
			"A release never takes digit 0, which names the day's first nightly build. "+stableTagRule(parsed),
			stableTagFix(parsed),
		)
	}
	if outputDir != "" {
		if err := CheckOutputDir(outputDir); err != nil {
			return TagMetadata{}, err
		}
	}

	statusFn := deps.StatusClean
	if statusFn == nil {
		statusFn = gitStatusPorcelain
	}
	porcelain, err := statusFn(ctx, repoRoot)
	if err != nil {
		return TagMetadata{}, opererr.Wrap(
			err,
			"cannot inspect git working tree status for release tag "+tag,
			"Release builds require confirming the checkout has no uncommitted edits.",
			"git status",
		)
	}
	if strings.TrimSpace(porcelain) != "" {
		var problem textbuf.Buffer
		problem.Str("cannot build release ").Str(tag).Str(": working tree is dirty")
		return TagMetadata{}, opererr.New(
			problem.String(),
			"Release builds require a clean checkout so uncommitted edits cannot diverge from the tagged commit.",
			"git status",
		)
	}

	existsFn := deps.TagExists
	if existsFn == nil {
		existsFn = gitTagExists
	}
	exists, err := existsFn(ctx, repoRoot, tag)
	if err != nil {
		return TagMetadata{}, opererr.Wrap(
			err,
			"cannot check whether release tag "+tag+" exists",
			"Release builds only run against an existing signed git tag.",
			"git tag -l "+tag,
		)
	}
	if !exists {
		var fix textbuf.Buffer
		fix.Str("git tag -s ").Str(tag).Str(` -m "Release `).Str(tag).Byte('"')
		return TagMetadata{}, opererr.New(
			"release tag "+tag+" does not exist",
			"Only an existing signed CalVer tag can be built into release artifacts.",
			fix.String(),
		)
	}

	verifyTagFn := deps.VerifyTag
	if verifyTagFn == nil {
		verifyTagFn = gitVerifyTag
	}
	if err := verifyTagFn(ctx, repoRoot, tag); err != nil {
		return TagMetadata{}, opererr.Wrap(
			err,
			"release tag "+tag+" is unsigned or failed GPG verification",
			"Every Ze release tag must carry a valid GPG signature verifiable by your keyring.",
			"git tag -v "+tag,
		)
	}

	nowFn := deps.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	nowUTC := nowFn().UTC()
	today, err := version.DayRelease(nowUTC, 1)
	if err != nil {
		return TagMetadata{}, err
	}
	if parsed.CompareDay(today) > 0 {
		var problem textbuf.Buffer
		problem.Str("release tag ").Str(tag).Str(" names a day after today UTC (").
			Str(nowUTC.Format(time.DateOnly)).Str(" is ").Str(today.String()[:7]).Byte(')')
		return TagMetadata{}, opererr.New(
			problem.String(),
			"A release tag names the day it is released, so a later day would sort above releases not yet made and break update ordering. "+stableTagRule(today),
			stableTagFix(today),
		)
	}

	resolveFn := deps.ResolveTag
	if resolveFn == nil {
		resolveFn = gitResolveTag
	}
	meta, err := buildTagMetadata(ctx, repoRoot, tag, parsed, resolveFn)
	if err != nil {
		return TagMetadata{}, err
	}

	verifyCommitFn := deps.VerifyCommit
	if verifyCommitFn == nil {
		verifyCommitFn = ghVerifyCommitWorkflow
	}
	if err := verifyCommitFn(ctx, repoRoot, meta.CommitFull); err != nil {
		var problem textbuf.Buffer
		problem.Str("release tag ").Str(tag).Str(" commit ").Str(meta.Commit).
			Str(" did not pass the GitHub ").Str(verifyWorkflowFile).Str(" workflow")
		var fix textbuf.Buffer
		fix.Str("gh run list --commit ").Str(meta.CommitFull).Str(" --workflow ").Str(verifyWorkflowFile)
		return TagMetadata{}, opererr.Wrap(
			err,
			problem.String(),
			"A release may only be built from a commit whose GitHub verify workflow succeeded.",
			fix.String(),
		)
	}

	return meta, nil
}

// stableTagRule states how a release of the day of r takes its digit. The
// nightlies and the releases of a day share its digits and a new build takes
// one more than the highest digit the day already used, so the first digit,
// 1, is right only when no build of the day used a digit above 0: a nightly
// may already have taken it.
func stableTagRule(r version.ParsedRelease) string {
	day := r.String()[:7]
	first := day + "1"
	var rule textbuf.Buffer
	rule.Str("A release takes one more than the highest digit a build of day ").Str(day).
		Str(" already used (its nightlies and its release tags), or 1 when none used a digit above 0, as in: git tag -s ").
		Str(first).Str(` -m "Release `).Str(first).Str(`".`)
	return rule.String()
}

// stableTagFix lists the digits the day of r already used: the live nightly's
// version, whose digit counts when it names that day, and the day's release
// tags. The digit the release takes follows from them (stableTagRule).
func stableTagFix(r version.ParsedRelease) string {
	var fix textbuf.Buffer
	fix.Str("curl -s ").Str(nightlyBuildURL).Str(`; git fetch --tags origin; git tag -l "`).
		Str(r.String()[:7]).Str(`[1-9]"`)
	return fix.String()
}

// ResolveTagMetadata validates tag syntax, checks that the tag exists in git,
// and resolves its commit SHA and UTC committer time without requiring a
// maintainer GPG keyring, clean tree, or GitHub auth (used by CI `rebuild`).
func ResolveTagMetadata(
	ctx context.Context,
	repoRoot, tag string,
	deps GateDeps,
) (TagMetadata, error) {
	parsed, err := version.ParseRelease(tag)
	if err != nil {
		return TagMetadata{}, err
	}
	existsFn := deps.TagExists
	if existsFn == nil {
		existsFn = gitTagExists
	}
	exists, err := existsFn(ctx, repoRoot, tag)
	if err != nil {
		return TagMetadata{}, opererr.Wrap(
			err,
			"cannot check whether release tag "+tag+" exists",
			"CI rebuilds require the named CalVer tag to be fetched locally.",
			"git fetch --tags",
		)
	}
	if !exists {
		return TagMetadata{}, opererr.New(
			"release tag "+tag+" does not exist",
			"CI rebuilds require the named CalVer tag to exist in git.",
			"git fetch --tags",
		)
	}
	resolveFn := deps.ResolveTag
	if resolveFn == nil {
		resolveFn = gitResolveTag
	}
	return buildTagMetadata(ctx, repoRoot, tag, parsed, resolveFn)
}

// CheckOutputDir refuses a non-empty or non-directory output path so a release
// build never silently overwrites earlier artifacts.
func CheckOutputDir(outputDir string) error {
	info, err := os.Lstat(outputDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return opererr.Wrap(
			err,
			"cannot inspect release output directory "+outputDir,
			"Release builds check that the destination directory is empty before writing artifacts.",
			chooseFreshOutputFix,
		)
	}
	if !info.IsDir() {
		return opererr.New(
			"release output path "+outputDir+" exists and is not a directory",
			"Release artifacts must be written into a fresh directory.",
			chooseFreshOutputFix,
		)
	}
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		return opererr.Wrap(
			err,
			"cannot read release output directory "+outputDir,
			"Release builds verify the destination directory is empty before writing artifacts.",
			chooseFreshOutputFix,
		)
	}
	if len(entries) > 0 {
		return opererr.New(
			"release output directory "+outputDir+" is not empty",
			"Refusing to overwrite existing release artifacts in a non-empty directory.",
			"choose a fresh directory with 'output <dir>' or move existing files aside",
		)
	}
	return nil
}

func buildTagMetadata(
	ctx context.Context,
	repoRoot, tag string,
	parsed version.ParsedRelease,
	resolveFn func(ctx context.Context, repoRoot, tag string) (string, time.Time, error),
) (TagMetadata, error) {
	commitFull, commitTime, err := resolveFn(ctx, repoRoot, tag)
	if err != nil {
		return TagMetadata{}, opererr.Wrap(
			err,
			"cannot resolve commit metadata for release tag "+tag,
			"Release builds stamp the tagged commit SHA and UTC committer timestamp.",
			"git show -s --format=%H%n%cI "+tag+"^{commit}",
		)
	}
	normalized := strings.ToLower(strings.TrimSpace(commitFull))
	if !isFullCommitSHA(normalized) {
		return TagMetadata{}, opererr.New(
			"resolved commit SHA for tag "+tag+" is malformed: "+commitFull,
			"Release builds require a 40-character hexadecimal git commit SHA.",
			"git rev-parse "+tag+"^{commit}",
		)
	}
	if commitTime.IsZero() {
		return TagMetadata{}, opererr.New(
			"resolved committer timestamp for tag "+tag+" is zero",
			"Reproducible archives and binaries require the tagged commit's UTC committer timestamp.",
			"git show -s --format=%cI "+tag+"^{commit}",
		)
	}
	return TagMetadata{
		Tag:        parsed.String(),
		Parsed:     parsed,
		CommitFull: normalized,
		Commit:     normalized[:shortSHALen],
		CommitTime: commitTime.UTC().Truncate(time.Second),
	}, nil
}

func isFullCommitSHA(s string) bool {
	if len(s) != fullSHALen {
		return false
	}
	for i := range len(s) {
		b := s[i]
		isDigit := b >= '0' && b <= '9'
		isHexLower := b >= 'a' && b <= 'f'
		if !isDigit && !isHexLower {
			return false
		}
	}
	return true
}

func gitStatusPorcelain(ctx context.Context, repoRoot string) (string, error) {
	cmd := exec.CommandContext(ctx, gitProgram, "-C", repoRoot, "status", "--porcelain") //nolint:gosec // fixed git subcommand over checkout root
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func gitTagExists(ctx context.Context, repoRoot, tag string) (bool, error) {
	ref := "refs/tags/" + tag
	cmd := exec.CommandContext(ctx, gitProgram, "-C", repoRoot, "show-ref", "--verify", "--quiet", ref) //nolint:gosec // fixed git subcommand with validated CalVer tag
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		if exitErr.ExitCode() == 1 {
			return false, nil
		}
	}
	return false, err
}

func gitVerifyTag(ctx context.Context, repoRoot, tag string) error {
	cmd := exec.CommandContext(ctx, gitProgram, "-C", repoRoot, "tag", "-v", tag) //nolint:gosec // fixed git subcommand with validated CalVer tag
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return err
		}
		return errors.New(msg)
	}
	return nil
}

func gitResolveTag(ctx context.Context, repoRoot, tag string) (string, time.Time, error) {
	cmd := exec.CommandContext(ctx, gitProgram, "-C", repoRoot, "show", "-s", "--format=%H%n%cI", tag+"^{commit}") //nolint:gosec // fixed git subcommand with validated CalVer tag
	out, err := cmd.Output()
	if err != nil {
		return "", time.Time{}, err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 2 {
		return "", time.Time{}, errors.New("unexpected git show output: " + strings.TrimSpace(string(out)))
	}
	parsedTime, err := time.Parse(time.RFC3339, strings.TrimSpace(lines[1]))
	if err != nil {
		return "", time.Time{}, err
	}
	return strings.TrimSpace(lines[0]), parsedTime.UTC(), nil
}

type ghWorkflowRun struct {
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

func ghVerifyCommitWorkflow(ctx context.Context, repoRoot, commitFull string) error {
	cmd := exec.CommandContext( //nolint:gosec // fixed gh subcommand with validated 40-char commit SHA
		ctx,
		ghProgram,
		"run", "list",
		"--commit", commitFull,
		"--workflow", verifyWorkflowFile,
		"--json", "status,conclusion",
	)
	cmd.Dir = repoRoot
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return err
		}
		return errors.New(msg)
	}
	var runs []ghWorkflowRun
	if err := json.Unmarshal(out, &runs); err != nil {
		return err
	}
	for _, run := range runs {
		if run.Status != "completed" {
			continue
		}
		if run.Conclusion == "success" {
			return nil
		}
	}
	return errors.New("no completed verify.yml run with conclusion success found for commit " + commitFull)
}
