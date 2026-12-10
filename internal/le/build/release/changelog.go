// Design: docs/architecture/appliance/release-build.md -- news-fragment release changelog.
// Related: ../../commit/newsfragment.go -- ParseNewsFragment, the single authoritative fragment parser.
// Related: build.go -- writes CHANGELOG.md alongside release archives.
package buildrelease

import (
	"bytes"
	"cmp"
	"context"
	"io"
	"os/exec"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
	"github.com/ze-software/ze/internal/le/commit"
	"github.com/ze-software/ze/internal/le/site/topics"
)

const (
	// ChangelogFile is the canonical release notes filename emitted in dist/<T>/.
	ChangelogFile = "CHANGELOG.md"

	artifactKindChangelog = "changelog"
)

// ChangelogOptions configures news-fragment changelog generation (AC-25).
type ChangelogOptions struct {
	RepoRoot string
	Tag      string
	// PrevTag optionally pins the previous release tag. When empty and
	// PrevTagResolved is false, GenerateChangelog discovers the greatest valid
	// release tag strictly older than Tag via PreviousReleaseTag.
	PrevTag         string
	PrevTagResolved bool
}

// PreviousReleaseTag inspects git tags in repoRoot, filters to strict YY.WW.DR
// release tags (version.IsValidRelease), and returns the greatest release tag
// strictly older than currentTag, or "" when currentTag is the first release.
func PreviousReleaseTag(ctx context.Context, repoRoot, currentTag string) (string, error) {
	parsedCurrent, err := version.ParseRelease(currentTag)
	if err != nil {
		return "", err
	}
	current := parsedCurrent.String()

	cmd := exec.CommandContext(ctx, gitProgram, "-C", repoRoot, "tag", "--list") //nolint:gosec // fixed git subcommand over checkout root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", opererr.Wrap(
			err,
			"cannot list git tags in "+repoRoot,
			"Generating CHANGELOG.md requires finding the previous CalVer release tag.",
			"git tag --list",
		)
	}

	best := ""
	for line := range strings.SplitSeq(string(out), "\n") {
		candidate := strings.TrimSpace(line)
		if candidate == "" {
			continue
		}
		if !version.IsValidRelease(candidate) {
			continue
		}
		if version.CompareReleases(candidate, current) >= 0 {
			continue
		}
		if best == "" || version.CompareReleases(candidate, best) > 0 {
			best = candidate
		}
	}
	return best, nil
}

// GenerateChangelog builds CHANGELOG.md for opts.Tag exclusively from news
// fragments added under website/changes/fragments/ between the previous release
// tag and opts.Tag (AC-25). Commit subjects are never read. Every fragment is
// parsed through commit.ParseNewsFragment; an unparsable fragment refuses the
// build naming its path. For the first release (no earlier CalVer tag), it
// emits a single line stating it is the first release.
func GenerateChangelog(ctx context.Context, opts *ChangelogOptions) (string, error) {
	if opts == nil {
		return "", opererr.New(
			"changelog options are nil",
			"Generating CHANGELOG.md requires a repository root and release tag.",
			targetsCommand,
		)
	}
	parsed, err := version.ParseRelease(opts.Tag)
	if err != nil {
		return "", err
	}
	tag := parsed.String()

	prevTag := opts.PrevTag
	if !opts.PrevTagResolved && prevTag == "" {
		prevTag, err = PreviousReleaseTag(ctx, opts.RepoRoot, tag)
		if err != nil {
			return "", err
		}
	}

	var tb textbuf.Buffer
	tb.Str("# Release ").Str(tag).Str("\n\n")
	if prevTag == "" {
		tb.Str("First release of Ze.\n")
		return tb.String(), nil
	}

	fragmentPaths, err := addedFragmentPaths(ctx, opts.RepoRoot, prevTag, tag)
	if err != nil {
		return "", err
	}
	if len(fragmentPaths) == 0 {
		tb.Str("No operator-facing changes recorded since ").Str(prevTag).Str(".\n")
		return tb.String(), nil
	}

	vocabulary, err := readTopicsAtTag(ctx, opts.RepoRoot, tag)
	if err != nil {
		return "", err
	}

	byTopic := make(map[string][]commit.NewsFragment)
	for _, path := range fragmentPaths {
		text, err := gitShowFileAtTag(ctx, opts.RepoRoot, tag, path)
		if err != nil {
			return "", opererr.Wrap(
				err,
				"cannot read news fragment "+path+" at tag "+tag,
				"Every fragment added in the release range must be readable from the tagged commit.",
				"git show "+tag+":"+path,
			)
		}
		fragment, err := commit.ParseNewsFragment(path, text, vocabulary)
		if err != nil {
			return "", opererr.Wrap(
				err,
				"malformed news fragment "+path+" in release "+tag,
				"Release notes are built strictly from valid news fragments.",
				"fix "+path+" to match "+commit.NewsFragmentReadme,
			)
		}
		topic := fragment.Topic()
		byTopic[topic] = append(byTopic[topic], fragment)
	}

	topicNames := make([]string, 0, len(byTopic))
	for topic := range byTopic {
		topicNames = append(topicNames, topic)
	}
	slices.Sort(topicNames)

	for i, topic := range topicNames {
		if i > 0 {
			tb.Byte('\n')
		}
		tb.Str("## ").Str(topic).Str("\n\n")
		fragments := byTopic[topic]
		slices.SortFunc(fragments, func(a, b commit.NewsFragment) int {
			return cmp.Compare(a.Path(), b.Path())
		})
		for _, frag := range fragments {
			afterText, _ := frag.Section(commit.NewsHeadingAfter)
			entry := formatFragmentEntry(afterText)
			tb.Str("- ").Str(entry).Byte('\n')
		}
	}

	return tb.String(), nil
}

// WriteChangelog publishes CHANGELOG.md atomically to destPath.
func WriteChangelog(destPath, content string) error {
	return writeFileAtomically(destPath, func(w io.Writer) error {
		_, writeErr := io.WriteString(w, content)
		return writeErr
	})
}

func addedFragmentPaths(ctx context.Context, repoRoot, prevTag, tag string) ([]string, error) {
	revRange := prevTag + ".." + tag
	cmd := exec.CommandContext( //nolint:gosec // fixed git log subcommand with validated CalVer tags
		ctx,
		gitProgram, "-C", repoRoot,
		"log", "--diff-filter=A", "--name-only", "--pretty=format:",
		revRange, "--", commit.NewsFragmentDirectory,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"cannot list news fragments added between "+prevTag+" and "+tag,
			"Release notes derive fragment membership from git history between release tags.",
			"git log --diff-filter=A --name-only "+revRange+" -- "+commit.NewsFragmentDirectory,
		)
	}

	seen := make(map[string]bool)
	var paths []string
	for line := range strings.SplitSeq(string(out), "\n") {
		p := strings.TrimSpace(line)
		if p == "" {
			continue
		}
		if !strings.HasPrefix(p, commit.NewsFragmentDirectory) {
			continue
		}
		if p == commit.NewsFragmentReadme {
			continue
		}
		if !strings.HasSuffix(p, ".md") {
			continue
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		paths = append(paths, p)
	}
	slices.Sort(paths)
	return paths, nil
}

func readTopicsAtTag(ctx context.Context, repoRoot, tag string) (map[string]string, error) {
	raw, err := gitShowFileAtTag(ctx, repoRoot, tag, commit.NewsTopicsPath)
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"cannot read "+commit.NewsTopicsPath+" at tag "+tag,
			"News fragment topics are validated against website/data/topics.json at the tagged commit.",
			"git show "+tag+":"+commit.NewsTopicsPath,
		)
	}
	vocab, err := topics.Parse(commit.NewsTopicsPath, []byte(raw))
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"cannot parse "+commit.NewsTopicsPath+" at tag "+tag,
			"News fragment topics require a valid topic vocabulary in website/data/topics.json.",
			"fix "+commit.NewsTopicsPath+" before releasing",
		)
	}
	return vocab, nil
}

func gitShowFileAtTag(ctx context.Context, repoRoot, tag, relPath string) (string, error) {
	spec := tag + ":" + relPath
	cmd := exec.CommandContext(ctx, gitProgram, "-C", repoRoot, "show", spec) //nolint:gosec // fixed git show over validated tag and repository path
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// formatFragmentEntry strips internal HTML source-anchor comments from a
// fragment's After section and formats paragraphs cleanly for a Markdown list
// item.
func formatFragmentEntry(afterText string) string {
	var paragraphs []string
	var current []string
	flush := func() {
		if len(current) == 0 {
			return
		}
		paragraphs = append(paragraphs, strings.Join(current, " "))
		current = nil
	}
	for line := range strings.SplitSeq(strings.ReplaceAll(afterText, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "<!--") && strings.HasSuffix(trimmed, "-->") {
			continue
		}
		if trimmed == "" {
			flush()
			continue
		}
		current = append(current, trimmed)
	}
	flush()
	return strings.Join(paragraphs, "\n  ")
}
