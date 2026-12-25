// Design: docs/contributing/committing.md -- the gates ./le commit create runs
// Overview: newsfragment.go -- the news-fragment gate, which asks both questions here
// Related: designapproval.go -- closureChangeSet, the same work read as paths
// Related: ../doc/surface/surface.go -- Compare, which finds the commands and settings a change touches
//
// newssurface.go judges what a commit says of the commands and settings it
// changes. The no-news reason of a closure names each one the spec's work
// changed. A commit that no closure answers for owes a fragment, or such a
// reason, when it changes one itself.

package commit

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/textbuf"
	docsurface "github.com/ze-software/ze/internal/le/doc/surface"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// A refusal names every module and package, because the reason must. It shows
// this many differences of each one, and of all of them together, and counts
// the rest.
const (
	newsDifferencesEachMax = 3
	newsDifferencesMax     = 8
)

// newsClosureReasonProblem refuses the no-news reason of the closure of spec
// stem when it leaves out a module or package whose settings or commands the
// spec's work changed.
func newsClosureReasonProblem(root, stem string, options *Options, paths, removed []string, content prospectiveContent) error {
	changes, err := newsClosureSurface(root, stem, paths, removed, content)
	if err != nil {
		return err
	}
	return newsReasonProblem("closing spec "+stem, "drop "+keywordNoNews+" and write "+newsFragmentPath(stem)+" in commit A",
		options.NoNews, changes)
}

// newsClosureSurface answers what the closing spec's work changed: each landed
// commit attributed to it against its parent, then the tree the closure's
// script produces against the HEAD it starts from, which judges the script's
// earlier blocks too. A change a later commit took back is still answered.
func newsClosureSurface(root, stem string, paths, removed []string, content prospectiveContent) ([]docsurface.Change, error) {
	population, err := SpecWorkPopulation(root, stem, content.head)
	if err != nil {
		return nil, couldNotRun(err)
	}
	var changes []docsurface.Change
	for _, landed := range population.Commits {
		found, err := newsLandedSurface(root, landed)
		if err != nil {
			return nil, err
		}
		changes = append(changes, found...)
	}
	carried := slices.Concat(paths, removed)
	if content.script != "" {
		earlier, err := scriptPaths(content.scriptPath, content.script)
		if err != nil {
			return nil, couldNotRun(err)
		}
		carried = append(carried, earlier...)
	}
	own, err := newsSurface(root, content.head, content.tree, carried)
	if err != nil {
		return nil, err
	}
	return newsMergedSurface(append(changes, own...)), nil
}

// newsLandedSurface answers what one landed commit changed against its first
// parent. A root commit is compared with git's empty tree.
func newsLandedSurface(root, landed string) ([]docsurface.Change, error) {
	listed, err := gitOutput(root, "rev-list", "--parents", "--max-count=1", landed, "--")
	if err != nil {
		return nil, couldNotRun(fmt.Errorf("read the parent of commit %s: %w", landed, err))
	}
	commits := strings.Fields(listed)
	if len(commits) == 0 {
		return nil, couldNotRun(errors.New("git named neither commit " + landed + " nor its parent"))
	}
	var parent string
	if len(commits) > 1 {
		parent = commits[1]
	} else {
		// git computes the ID, because it differs with the object format.
		empty, err := gitOutput(root, "hash-object", "-t", "tree", os.DevNull)
		if err != nil {
			return nil, couldNotRun(fmt.Errorf("name git's empty tree, the parent of root commit %s: %w", landed, err))
		}
		parent = strings.TrimSpace(empty)
	}
	names, err := gitOutput(root, "diff-tree", "-r", "-z", "--no-renames", "--name-only", parent, landed, "--")
	if err != nil {
		return nil, couldNotRun(fmt.Errorf("list the files of commit %s: %w", landed, err))
	}
	return newsSurface(root, parent, landed, strings.Split(names, "\x00"))
}

// newsSurface answers the modules and packages whose settings or commands
// differ between two trees, given the paths that differ. A change none of whose
// paths can matter is not compared, so a docs, plan or test-only commit pays
// for nothing. A comparison that could not be made is couldNotRun, never an
// answer that nothing changed.
func newsSurface(root, before, after string, carried []string) ([]docsurface.Change, error) {
	if !slices.ContainsFunc(carried, docsurface.Concerns) {
		return nil, nil
	}
	changes, err := docsurface.Compare(root, before, after)
	if err != nil {
		return nil, couldNotRun(fmt.Errorf("the commands and settings that differ between %s and %s are unknown: %w",
			before, after, err))
	}
	return changes, nil
}

// newsMergedSurface answers each module and package once, with every distinct
// difference found in it, modules first and each group in name order.
func newsMergedSurface(changes []docsurface.Change) []docsurface.Change {
	var merged []docsurface.Change
	for _, change := range changes {
		index := slices.IndexFunc(merged, func(known docsurface.Change) bool {
			return known.Kind == change.Kind && known.Name == change.Name
		})
		if index < 0 {
			index = len(merged)
			merged = append(merged, docsurface.Change{Kind: change.Kind, Name: change.Name})
		}
		for _, difference := range change.Differences {
			if !slices.Contains(merged[index].Differences, difference) {
				merged[index].Differences = append(merged[index].Differences, difference)
			}
		}
	}
	slices.SortFunc(merged, func(a, b docsurface.Change) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), strings.Compare(a.Name, b.Name))
	})
	return merged
}

// newsDirectFix judges a commit that closes no spec. When no closure answers
// for it and it changes a command or a setting, it owes a fragment it adds or
// edits, or a no-news reason that names each module and package. It answers the
// No-news: trailer that reason becomes, or "" when the commit carries none.
//
// A fragment is accepted whatever it describes, because no check can tell
// whether its text is about this change. A new one beside a reason says two
// opposite things. An edited one does not: it can correct an earlier change.
func newsDirectFix(root string, options *Options, paths, removed []string, content prospectiveContent) (string, error) {
	noNews := strings.TrimSpace(options.NoNews) != ""
	alone, err := newsAnswersForItself(root, options, content)
	if err != nil {
		return "", err
	}
	if !alone {
		if noNews {
			return "", errors.New(keywordNoNews + " was given to a commit of the open spec " + options.SpecWork +
				", so it states nothing, because the closure of that spec answers for what its commits change: drop " +
				keywordNoNews + " and prepare the commit again")
		}
		return "", nil
	}
	added, edited, err := newsFragmentsWritten(root, paths, content)
	if err != nil {
		return "", err
	}
	if !noNews && len(added)+len(edited) != 0 {
		return "", nil
	}
	changes, err := newsSurface(root, content.before, content.tree, slices.Concat(paths, removed))
	if err != nil {
		return "", err
	}
	if len(changes) == 0 {
		if noNews {
			return "", errors.New(keywordNoNews + " was given to a commit that closes no spec and changes no command or " +
				"setting, so it states nothing (a relocation, a rename or a split of a spec closes none): drop " +
				keywordNoNews + " and prepare the commit again")
		}
		return "", nil
	}
	if !noNews {
		return "", newsDirectFixOwed(options.SpecWork, changes)
	}
	if len(added) != 0 {
		return "", errors.New("this commit carries both the new news fragment " + strings.Join(added, ", ") + " and " +
			keywordNoNews + ", which say opposite things about what operators see: drop " + keywordNoNews +
			" to publish the fragment, or leave the fragment out to keep " + keywordNoNews)
	}
	trailer, err := admissionTrailer(trailerNoNews, "", options.NoNews)
	if err != nil {
		return "", err
	}
	if err := newsReasonProblem("this commit", "drop "+keywordNoNews+" and carry a fragment in this commit",
		options.NoNews, changes); err != nil {
		return "", err
	}
	return trailer, nil
}

// newsAnswersForItself reports whether a commit that closes no spec answers for
// the commands and settings it changes: every one that is not attributed to an
// open spec, whose closure will answer.
//
// This is the ONE place that decides it for a commit that splits, renames or
// relocates a spec. Such a commit with no Spec-work: line answers like any
// other commit outside a spec (AC-6 of spec-public-pages-a-change-reaches,
// TestCreateAsksASplitThatChangesACommand). To exempt it, return false here
// when the commit removes a spec.
func newsAnswersForItself(root string, options *Options, content prospectiveContent) (bool, error) {
	if options.SpecWork == "" {
		return true, nil
	}
	// A claim can outlive its spec, and then no closure is left to answer.
	_, open, err := newsSpecNamed(root, options.SpecWork, content)
	return !open, err
}

// newsSpecNamed answers the path of the open spec that stem names, on either
// side of the commit or in the working tree, where a spec is open before its
// first commit.
func newsSpecNamed(root, stem string, content prospectiveContent) (path string, open bool, err error) {
	directories := specpath.Dirs()
	candidates := make([]string, 0, len(directories))
	for _, directory := range directories {
		candidates = append(candidates, directory+"/spec-"+stem+".md")
	}
	for _, tree := range []string{content.before, content.tree} {
		listed, err := gitOutput(root, append([]string{literalPathspecs, "ls-tree", "-z", "--name-only", tree, "--"},
			candidates...)...)
		if err != nil {
			return "", false, couldNotRun(fmt.Errorf("look for the spec named %s: %w", stem, err))
		}
		if held, _, found := strings.Cut(listed, "\x00"); found {
			return held, true, nil
		}
	}
	for _, candidate := range candidates {
		_, err := os.Stat(filepath.Join(root, filepath.FromSlash(candidate)))
		if err == nil {
			return candidate, true, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", false, couldNotRun(fmt.Errorf("look for the spec named %s: %w", stem, err))
		}
	}
	return "", false, nil
}

// newsFragmentsWritten answers the fragments among paths that the commit adds,
// and those whose text it changes.
func newsFragmentsWritten(root string, paths []string, content prospectiveContent) (added, edited []string, err error) {
	for _, path := range paths {
		if !isNewsFragmentPath(path) {
			continue
		}
		earlier, held, problem := committedText(root, content.before, path)
		if problem != "" {
			return nil, nil, couldNotRun(errors.New("read news fragment " + path + " before this commit: " + problem))
		}
		later, present, problem := committedText(root, content.tree, path)
		if problem != "" {
			return nil, nil, couldNotRun(errors.New("read news fragment " + path + ": " + problem))
		}
		if !present {
			continue
		}
		if !held {
			added = append(added, path)
			continue
		}
		if earlier != later {
			edited = append(edited, path)
		}
	}
	return added, edited, nil
}

// newsChangeNameProblem answers why the name of a fragment that answers a
// change is taken, or "" when it is free, when the commit edits that change's
// own fragment, or when the fragment names no change. A spec takes its name
// while it is open, because its closure writes the same path. A closed one
// takes it by the fragment it left there.
func newsChangeNameProblem(root string, fragment *newsFragment, content prospectiveContent) (string, error) {
	name := fragment.Change()
	if name == "" {
		return "", nil
	}
	another := ": choose another name, and write it both as the file's name and as `" + newsKeyChange + ": <name>`"
	earlier, held, problem := committedText(root, content.before, fragment.path)
	if problem != "" {
		return "", couldNotRun(errors.New("read news fragment " + fragment.path + " before this commit: " + problem))
	}
	if held {
		metadata, _, _ := newsFrontMatter(strings.ReplaceAll(earlier, "\r\n", "\n"))
		if metadata[newsKeyChange] == name {
			return "", nil
		}
		owner := "another change"
		for _, key := range newsIdentityKeys {
			if metadata[key] != "" {
				owner = key + " " + metadata[key]
			}
		}
		return "news fragment " + fragment.path + " is refused: the file already holds the news of " + owner + another, nil
	}
	spec, open, err := newsSpecNamed(root, name, content)
	if err != nil {
		return "", err
	}
	if open {
		return "news fragment " + fragment.path + " is refused: " + spec + " has that name, and its closure writes its news to " +
			"the same file" + another, nil
	}
	return "", nil
}

// newsDirectFixOwed is the refusal a commit outside a spec meets when it changes
// a command or a setting and says nothing of it. It ends with both answers,
// ready to copy. claimed is the spec its Spec-work: line would name, which is
// not open, or "".
func newsDirectFixOwed(claimed string, changes []docsurface.Change) error {
	why := "the weekly update and the release notes are written from the fragments that changes leave, and no spec's " +
		"closure answers for this commit"
	if claimed != "" {
		why += " (this session claims spec " + claimed + ", and no open spec has that name)"
	}
	return errors.New("this commit changes a command or a setting, and says nothing of what operators see" +
		newsSurfaceText(changes) +
		"\n  why: " + why +
		"\n  fix: when an open spec owns this work, claim it with ./le spec claim <spec> and prepare the commit again" +
		"\n  fix: when operators see the change, carry " + newsFragmentPath("<name>") + " in this commit (the format: " +
		newsFragmentReadme + "), with this line in its front matter, or `" + newsKeyJournal +
		": <journal class file and date>` when the fix closes a journal row:" +
		"\n    " + newsKeyChange + ": <name>" +
		"\n  fix: when they do not, add the reason, which names each module and package whole:" +
		"\n    " + newsReasonLine(changes))
}

// newsReasonPlaceholder stands in newsReasonLine where the author writes why
// operators need no news. A reason that still holds it says nothing.
const newsReasonPlaceholder = "<why operators need no news of it>"

// newsReasonProblem refuses a no-news reason that leaves out a changed module or
// package, or that still holds newsReasonPlaceholder, and answers nil for any
// other. Whether the reason is true is the reviewer's to judge. subject opens
// the refusal and instead says how to publish the news.
func newsReasonProblem(subject, instead, reason string, changes []docsurface.Change) error {
	var unnamed []docsurface.Change
	for _, change := range changes {
		if !newsNamesWhole(reason, change.Name) {
			unnamed = append(unnamed, change)
		}
	}
	if len(unnamed) == 0 {
		if !strings.Contains(reason, newsReasonPlaceholder) {
			return nil
		}
		return errors.New(subject + " gives " + keywordNoNews + ", and the reason still holds the text to replace, " + newsReasonPlaceholder +
			"\n  why: the reason is recorded in the commit message, and the reviewer judges it" +
			"\n  fix: when operators see the change, " + instead + " (the format: " + newsFragmentReadme + ")" +
			"\n  fix: when they do not, keep the names and replace it with why they need no news, such as: " +
			"the command is not released yet")
	}
	return errors.New(subject + " gives " + keywordNoNews + ", and the reason does not name every command or setting that changed" +
		newsSurfaceText(unnamed) +
		"\n  why: the reviewer judges the reason, and cannot judge a change it leaves out" +
		"\n  fix: when operators see the change, " + instead + " (the format: " + newsFragmentReadme + ")" +
		"\n  fix: when they do not, write the reason with each module and package whole:" +
		"\n    " + newsReasonLine(changes))
}

// newsReasonLine is the no-news keyword that names every change, with the reason
// left to write.
func newsReasonLine(changes []docsurface.Change) string {
	names := make([]string, 0, len(changes))
	for _, change := range changes {
		names = append(names, change.Name)
	}
	return keywordNoNews + ` "` + strings.Join(names, ", ") + `: ` + newsReasonPlaceholder + `"`
}

// newsSurfaceText lists each module and package on a line of its own, with
// what differs in it, bounded by newsDifferencesEachMax and newsDifferencesMax.
func newsSurfaceText(changes []docsurface.Change) string {
	var text textbuf.Buffer
	left := newsDifferencesMax
	for _, change := range changes {
		text.Str("\n  changed: ").Str(newsSurfaceKind(change.Kind)).Byte(' ').Str(change.Name)
		shown := min(len(change.Differences), newsDifferencesEachMax, left)
		left -= shown
		for _, difference := range change.Differences[:shown] {
			text.Str("\n    at ").Str(difference.Where).
				Str("\n      before: ").Str(newsDifferenceSide(difference.Before)).
				Str("\n      after:  ").Str(newsDifferenceSide(difference.After))
		}
		if hidden := len(change.Differences) - shown; hidden != 0 {
			text.Str("\n    ").Int(int64(hidden)).Str(" more difference(s) not shown")
		}
	}
	return text.String()
}

// newsDifferenceSide renders one side of a difference under its label. A side
// that holds nothing there says so.
func newsDifferenceSide(side string) string {
	if side == "" {
		return "(nothing)"
	}
	return strings.ReplaceAll(side, "\n", "\n              ")
}

func newsSurfaceKind(kind docsurface.Kind) string {
	switch kind {
	case docsurface.KindModule:
		return "YANG module"
	case docsurface.KindPackage:
		return "Go package"
	case docsurface.KindUnspecified:
	}
	panic("BUG: commit: a changed command or setting is in neither a YANG module nor a Go package")
}

// newsNamesWhole reports whether reason holds name as a whole name: not as part
// of a longer one, so ze-bgp-conf does not name ze-bgp, and not inside a longer
// path. Punctuation that ends a sentence is no part of a name.
func newsNamesWhole(reason, name string) bool {
	for offset := 0; offset < len(reason); {
		index := strings.Index(reason[offset:], name)
		if index < 0 {
			return false
		}
		start := offset + index
		if !newsNameRunsInto(reason[:start]) && !newsNameRunsOn(reason[start+len(name):]) {
			return true
		}
		offset = start + 1
	}
	return false
}

// newsNameRunsInto reports whether text, which stands right before a name, ends
// inside a longer one.
func newsNameRunsInto(text string) bool {
	last, _ := utf8.DecodeLastRuneInString(text)
	return strings.ContainsRune("./", last) || isNewsNameRune(last)
}

// newsNameRunsOn reports whether text, which stands right after a name, carries
// it on. A dot or a slash does when more of a name follows it.
func newsNameRunsOn(text string) bool {
	next, size := utf8.DecodeRuneInString(text)
	if strings.ContainsRune("./", next) {
		next, _ = utf8.DecodeRuneInString(text[size:])
	}
	return isNewsNameRune(next)
}

func isNewsNameRune(char rune) bool {
	return strings.ContainsRune("-_", char) || unicode.IsLetter(char) || unicode.IsDigit(char)
}
