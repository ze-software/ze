// Design: docs/architecture/testing/verify-freshness-scope.md -- one change set for the whole run
// Overview: run.go -- the run that publishes it
// Detail: ../../changed/selector.go -- the selector that produces both answers
//
// A verify run selects the change set ONCE, before its first stage, and names
// both answers to every stage it starts.
//
// One selection per run is what keeps the stages consistent. Six sessions share
// this checkout, so a stage that ran the selector itself would answer about the
// tree as it stood at that minute, and two stages of one run could then judge
// two different trees with nothing saying which. It also pays the selector's
// 2.6s `go list` once rather than once for each scoped stage.
//
// Both answers go to files inside the run's own log directory. Two runs of one
// checkout therefore never overwrite each other's answer, and the answer a red
// run judged stays beside the logs that recorded the red.
//
// Every route that cannot produce an answer publishes NOTHING, and unset is the
// widest reading of both variables: a stage with no package answer selects its
// own, and a matrix with no tag answer judges every row. A narrow answer is
// published only when the selector produced one, because a guard that cannot
// read its input must not return a valid-looking narrow answer
// (ai/rules/evidence.md).

package verifyengine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
)

const (
	// scopePackagesFile holds the packages a scoped stage must cover, one
	// ./-prefixed word per line.
	scopePackagesFile = "scope-packages.txt"
	// scopeTagsFile holds the feature tags the change set reaches, one per line.
	scopeTagsFile = "scope-tags.txt"
)

// changeScopeAnswer names the two files this run published.
type changeScopeAnswer struct {
	packagesPath string
	tagsPath     string
}

// publishChangeScope selects the scope mode's population judges for root,
// writes both answers under logDir, and names each one to every stage this run
// starts. It answers the restore that puts the previous values back when the
// run ends.
//
// The full population is the release check, and it judges the whole tree: its
// answer is `./...` and every feature tag whatever the change set holds. The
// change set is anchored on the upstream, so over a clean pushed tree it holds
// almost nothing, and a release check narrowed from it would judge almost
// nothing. Every other population judges the change set.
//
// The returned function is never nil, so the caller defers it unconditionally.
func publishChangeScope(root, logDir, mode string) func() {
	answer, err := selectChangeSet(root, logDir, mode)
	if err != nil {
		gaterun.Note("verify: the change set was not published (" + err.Error() +
			"), so every stage judges the whole tree")
		return func() {}
	}
	restorePackages := nameChangeScope(repochanged.ScopeFileKey, answer.packagesPath)
	restoreTags := nameChangeScope(repochanged.ScopeTagsKey, answer.tagsPath)
	return func() {
		restoreTags()
		restorePackages()
	}
}

// ScopeFiles names the published package and feature-tag scope files written
// for a verification run.
type ScopeFiles struct {
	PackagesPath string `json:"packages-path"`
	TagsPath     string `json:"tags-path"`
}

// Text renders the two written scope file paths on separate lines.
func (s ScopeFiles) Text() string {
	var body textbuf.Buffer
	return body.Str(s.PackagesPath).Byte('\n').Str(s.TagsPath).Byte('\n').String()
}

// PublishScope resolves mode's scope for root, writes scope-packages.txt and
// scope-tags.txt inside dir, and returns their paths.
func PublishScope(root, dir, mode string) (ScopeFiles, error) {
	answer, err := selectChangeSet(root, dir, mode)
	if err != nil {
		return ScopeFiles{}, err
	}
	return ScopeFiles{
		PackagesPath: answer.packagesPath,
		TagsPath:     answer.tagsPath,
	}, nil
}

// selectChangeSet answers the scope of mode's population once and writes the
// two answers it gives.
//
// A widened answer is a real answer and is published as it stands: the selector
// says `./...` and every tag, which is what a stage reading it must then judge.
// Only a selector that refused the checkout leaves the run with nothing to
// publish.
func selectChangeSet(root, logDir, mode string) (changeScopeAnswer, error) {
	report, err := scopeFor(root, mode)
	if err != nil {
		return changeScopeAnswer{}, err
	}
	answer := changeScopeAnswer{
		packagesPath: filepath.Join(logDir, scopePackagesFile),
		tagsPath:     filepath.Join(logDir, scopeTagsFile),
	}
	// The package answer carries the checkout it is about, so a child process
	// asking about another one selects its own (repochanged.WriteScopePackages).
	if err := repochanged.WriteScopePackages(answer.packagesPath, root, report.Packages); err != nil {
		return changeScopeAnswer{}, err
	}
	if err := writeChangeScopeAnswer(answer.tagsPath, report.Tags); err != nil {
		return changeScopeAnswer{}, err
	}
	return answer, nil
}

// scopeFor answers the scope mode's population judges: the whole tree for the
// release check, the change set the selector answers for every other mode.
func scopeFor(root, mode string) (repochanged.ScopeReport, error) {
	if mode == Mode {
		return repochanged.WholeTree(root)
	}
	report, code := (repochanged.Scope{Root: root}).Resolve([]string{"--print=both"})
	if code != 0 {
		return repochanged.ScopeReport{}, errors.New("the selector refused this checkout")
	}
	return report, nil
}

// writeChangeScopeAnswer writes the TAG answer, one line per entry. An empty
// answer writes an empty file rather than no file: the file's existence is what
// tells a stage the run did select, and its emptiness is the selector's own
// answer that no changed path is compiled or read by a Go package.
//
// The package answer has a writer of its own (repochanged.WriteScopePackages),
// because it carries the checkout it was selected for and its reader lives in
// that package. The tag answer needs no checkout: its consumer is the
// Staticcheck feature matrix, which subtracts matrix rows and asks about no
// tree of its own.
func writeChangeScopeAnswer(path string, lines []string) error {
	var body textbuf.Buffer
	for _, line := range lines {
		body.Str(line).Byte('\n')
	}
	if err := os.WriteFile(path, body.Bytes(), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	return nil
}

// nameChangeScope gives one scope variable its value and answers the restore
// that puts the previous one back.
//
// The restore matters because the stages run inside this process: a run that
// left its answer behind would scope whatever ran next, a second run or a test,
// to a change set selected for a tree that has since moved.
func nameChangeScope(key, value string) func() {
	previous := env.Get(key)
	if err := env.Set(key, value); err != nil {
		gaterun.Note("verify: " + key + " could not be named (" + err.Error() +
			"), so every stage reading it judges the whole tree")
		return func() {}
	}
	return func() {
		if err := env.Set(key, previous); err != nil {
			gaterun.Note("verify: " + key + " could not be restored: " + err.Error())
		}
	}
}
