// Design: docs/contributing/gh-pages.md -- what ./le site check refuses to publish
// Related: actions.go -- checkSiteArtifact, the check population this belongs to
// Related: publication.go -- publicationIgnored, the artifact's own ignore list

package site

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// repositoryFileLink matches a link to a file or directory of this
// repository's main branch, in a page, a mirror or a text file. The path ends
// where an attribute, a Markdown link, a fragment or a query does.
var repositoryFileLink = regexp.MustCompile(regexp.QuoteMeta(repositoryURL) + "/(?:blob|tree|raw|edit|blame)/main/([^\\s\"'`<>()#?\\\\]+)")

// checkIgnoredLinks refuses each published link to a repository file that git
// ignores. Such a file is generated in a checkout and never pushed, so every
// reader gets a 404. A file that is only not pushed yet is not refused: the
// next push publishes it.
func checkIgnoredLinks(ctx context.Context, paths Paths) ([]artifactRefusal, error) {
	pages, err := repositoryLinks(paths.Output)
	if err != nil {
		return nil, err
	}
	targets := slices.Sorted(maps.Keys(pages))
	ignored, err := ignoredRepositoryPaths(ctx, paths.Repository, targets)
	if err != nil {
		return nil, err
	}
	var refusals []artifactRefusal
	for _, target := range ignored {
		var problem textbuf.Buffer
		problem.Str("The site links to ").Str(target).Str(", which git ignores, from ").Str(strings.Join(pages[target], ", "))
		refusals = append(refusals, artifactRefusal{
			Problem: problem.String(),
			Why: "Git never publishes that file, so the link answers 404 to every reader. " +
				"Link to a tracked file that says the same, or name the file without a link, then build the site again",
			Fix: "./le site build",
		})
	}
	return refusals, nil
}

// repositoryLinks answers every path of the repository's main branch the
// artifact links to, each with the pages that link to it in walk order.
// Numbered releases are frozen and keep the links they were published with.
func repositoryLinks(output string) (map[string][]string, error) {
	root, err := os.OpenRoot(output)
	if err != nil {
		return nil, err
	}
	defer root.Close() //nolint:errcheck // read-only artifact
	pages := make(map[string][]string)
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if publicationIgnored(name) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if isReleaseDirectory(name) {
				return fs.SkipDir
			}
			return nil
		}
		if !slices.Contains([]string{htmlExtension, ".md", ".txt"}, path.Ext(name)) {
			return nil
		}
		data, err := readArtifactPage(root, name)
		if err != nil {
			return err
		}
		for _, link := range repositoryFileLink.FindAllSubmatch(data, -1) {
			target, err := url.PathUnescape(string(link[1]))
			if err != nil {
				return fmt.Errorf("read the link to %s in %s: %w", link[1], name, err)
			}
			if !slices.Contains(pages[target], name) {
				pages[target] = append(pages[target], name)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return pages, nil
}

// ignoredRepositoryPaths answers which of targets git ignores in the checkout
// at repository. Git reports a tracked file as not ignored even when a pattern
// matches it, which is the answer a link needs. An error means git could not
// answer, and is never read as "none ignored".
func ignoredRepositoryPaths(ctx context.Context, repository string, targets []string) ([]string, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, publicationGitBound)
	defer cancel()
	command := exec.CommandContext(ctx, "git", "check-ignore", "-z", "--stdin")
	command.Dir = repository
	command.Stdin = strings.NewReader(strings.Join(targets, "\x00") + "\x00")
	var diagnostic bytes.Buffer
	command.Stderr = &diagnostic
	output, err := command.Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			// Git answers 1 when it ignores none of the paths.
			if exit.ExitCode() == 1 {
				return nil, nil
			}
		}
		return nil, opererr.Wrap(fmt.Errorf("%w: %s", err, strings.TrimSpace(diagnostic.String())),
			"The site check could not ask git which linked files it ignores",
			"A link to an ignored file answers 404 once published. Run the check from the Ze checkout, with git installed",
			"./le site check")
	}
	return publicationNames(output), nil
}
