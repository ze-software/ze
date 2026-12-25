// Design: docs/architecture/le-tooling.md -- what `le doc pages list` accepts as a change
// Overview: actions.go -- the action that reads the keywords
// Related: change.go -- the files the validated change touches

package docpages

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	leaction "github.com/ze-software/ze/internal/le/le/action"
)

// gitDeadline bounds one git query.
const gitDeadline = 30 * time.Second

// Lines a refusal offers as its fix.
const (
	fixCommit = "./le doc pages list commit HEAD"
	fixPath   = "./le doc pages list path internal/component/bgp"
)

// whyCheckout is why a path outside the checkout is refused.
const whyCheckout = "the list reads the files of this checkout only"

// specStemPattern is what a spec stem may hold. Its first character is a
// letter or a digit, so a stem is never an option, a path or a glob.
var specStemPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// subject is the validated change a list is about: specSubject, commitSubject
// or directorySubject. Only subjectOf builds one.
type subject interface {
	// String names the subject for a message.
	String() string
	isSubject()
}

// specSubject is a spec, by a stem specStemPattern accepts.
type specSubject struct{ stem string }

// commitSubject is one commit, by the full ID git resolved.
type commitSubject struct{ id string }

// directorySubject is one directory, by its slash-separated path from the
// checkout root. The root itself is ".".
type directorySubject struct{ path string }

func (s specSubject) String() string      { return "spec " + s.stem }
func (s commitSubject) String() string    { return "commit " + s.id }
func (s directorySubject) String() string { return "path " + s.path }

func (specSubject) isSubject()      {}
func (commitSubject) isSubject()    {}
func (directorySubject) isSubject() {}

// subjectOf answers the one change the line names. Its error is the refusal
// the caller prints.
func subjectOf(root string, args leaction.Arguments) (subject, error) {
	var named []string
	for _, keyword := range []string{keySpec, keyCommit, keyPath} {
		if args.Has(keyword) {
			named = append(named, keyword)
		}
	}
	if len(named) == 0 {
		return nil, opererr.New(
			"doc pages list does not say which change to read",
			"the list is about one spec, one commit or one directory",
			fixCommit,
		)
	}
	if len(named) > 1 {
		return nil, opererr.New(
			"doc pages list was given "+strings.Join(named, " and ")+" together",
			"the list is about one change, so the line names it once",
			fixCommit,
		)
	}
	value := args.One(named[0])
	switch named[0] {
	case keySpec:
		return specNamed(value)
	case keyCommit:
		return commitNamed(root, value)
	case keyPath:
		return directoryNamed(root, value)
	}
	panic("BUG: docpages: subjectOf read a keyword it does not handle")
}

func specNamed(stem string) (subject, error) {
	if !specStemPattern.MatchString(stem) {
		return nil, opererr.New(
			strconv.Quote(stem)+" is not a spec stem",
			"a stem is the name of the spec file without spec- and .md, in letters, digits, dots, hyphens and underscores",
			"./le doc pages list spec public-pages-a-change-reaches",
		)
	}
	return specSubject{stem: stem}, nil
}

// commitNamed resolves revision to one commit. The revision reaches git after
// --end-of-options, so git never reads it as an option.
func commitNamed(root, revision string) (subject, error) {
	output, err := gitQuery(root, "rev-parse", "--verify", "--end-of-options", revision+"^{commit}")
	if err != nil {
		return nil, opererr.Wrap(err,
			strconv.Quote(revision)+" does not name one commit",
			"the change is read from that commit",
			fixCommit,
		)
	}
	return commitSubject{id: strings.TrimSpace(output)}, nil
}

// directoryNamed answers the directory name gives, from the checkout root. It
// is looked up through os.Root, so neither ".." nor a symbolic link leaves the
// checkout.
func directoryNamed(root, name string) (subject, error) {
	relative := name
	if filepath.IsAbs(name) {
		inside, err := filepath.Rel(root, name)
		if err != nil {
			return nil, opererr.Wrap(err, "path "+name+" is not in this checkout", whyCheckout, fixPath)
		}
		relative = inside
	}
	relative = filepath.Clean(relative)
	if !filepath.IsLocal(relative) {
		return nil, opererr.New("path "+name+" is not in this checkout", whyCheckout, fixPath)
	}
	checkout, err := os.OpenRoot(root)
	if err != nil {
		return nil, opererr.Wrap(err, "the checkout "+root+" cannot be opened", "the directory is looked up in it",
			"cd into the Ze checkout, then run ./le doc pages list again")
	}
	defer checkout.Close() //nolint:errcheck // a directory opened only to look a path up
	info, err := checkout.Stat(relative)
	if err != nil {
		return nil, opererr.Wrap(err, "path "+name+" cannot be read in this checkout",
			"the list needs a directory this checkout holds", fixPath)
	}
	if !info.IsDir() {
		return nil, opererr.New("path "+name+" is not a directory",
			"the list reads every file under one directory",
			"./le doc pages list path "+filepath.ToSlash(filepath.Dir(relative)))
	}
	return directorySubject{path: filepath.ToSlash(relative)}, nil
}
