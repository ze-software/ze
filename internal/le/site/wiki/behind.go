// Design: website/AI.md -- the wiki is referenced by the site, never republished by it
//
// A wiki page is behind when a page it follows changed after BOTH the wiki
// page's own last commit and the commit the wiki's .source-commit names. The
// first bound lets a commit to one wiki page clear that page. The second lets a
// full sync clear every page, those it read and left unchanged included.
//
// The two bounds need different comparisons:
//
//   - .source-commit names a commit of this repository, so git answers by
//     ancestry and no clock is read. Where a rebase replaced that commit, git
//     pairs each replaced change with its new copy and leaves the copy out.
//   - A wiki page's commit is in another history, so only dates compare. The
//     followed page's date is the COMMITTER date: a rebase renews it, so it says
//     when the change took its place in this history. The wiki page's date is
//     the AUTHOR date: a rebase of the wiki keeps it, so it says when the text
//     was written.
//
// With that pair, a rebase on either side can report a page that is up to date,
// and never hides one that is behind.
//
// Related: follows.go -- which pages each wiki page follows.
package sitewiki

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// sourceCommitFile is the wiki file that names the commit of this repository
// the last full sync read.
const sourceCommitFile = ".source-commit"

// fullCommitID matches a whole commit ID. The file is data from another
// repository, so its value reaches git only in this form, never as an option.
var fullCommitID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// Lag is how far the wiki is behind this repository.
type Lag struct {
	// Behind holds each wiki page that is behind, in name order.
	Behind []BehindPage
	// Lost holds each wiki page that follows a page this repository no longer
	// holds, with those pages alone. No later change can put such a page
	// behind, so it is named here. A page can be in both lists.
	Lost []Follow
	// Unjudged counts the wiki pages that name no page they follow.
	Unjudged int
}

// BehindPage is one wiki page and the pages it follows that moved since.
type BehindPage struct {
	Page  string
	Moved []string
}

// Behind compares the wiki's committed HEAD with one revision of the checkout
// at root. changing holds the paths a commit still to be made will change: they
// have no date yet, and count as changed now.
//
// It answers ErrNoWiki when there is no wiki, and an error when .source-commit
// is missing, malformed or names a commit this checkout does not hold.
func Behind(root, revision, wikiRoot string, changing []string) (Lag, error) {
	head, err := readCheckout(wikiRoot)
	if err != nil {
		return Lag{}, err
	}
	pages, err := head.following()
	if err != nil {
		return Lag{}, err
	}
	written, err := head.lastWritten()
	if err != nil {
		return Lag{}, err
	}
	docs, err := readFollowed(root, revision, head)
	if err != nil {
		return Lag{}, err
	}
	for _, path := range changing {
		docs.changing[path] = true
	}

	var lag Lag
	for _, page := range pages {
		if len(page.Follows) == 0 {
			lag.Unjudged++
			continue
		}
		at, dated := written[page.Page]
		if !dated {
			return Lag{}, fmt.Errorf("the wiki's history holds no commit of %s; if the checkout is shallow, run git -C %s fetch --unshallow",
				page.Page, wikiRoot)
		}
		moved, lost := docs.judge(page.Follows, at)
		if len(moved) != 0 {
			lag.Behind = append(lag.Behind, BehindPage{Page: page.Page, Moved: moved})
		}
		if len(lost) != 0 {
			lag.Lost = append(lag.Lost, Follow{Page: page.Page, Follows: lost})
		}
	}
	return lag, nil
}

// followedPages is what this repository says about its docs/ and features/ pages.
type followedPages struct {
	// held is every file under the two directories at the revision judged.
	held map[string]bool
	// moved is the latest committer date, in Unix seconds, of the commits since
	// .source-commit that changed a path. A path none of them changed is absent.
	moved map[string]int64
	// changing is every path a commit still to be made will change.
	changing map[string]bool
}

// judge answers which followed pages moved after a wiki page was written, and
// which of them this repository no longer holds.
func (p followedPages) judge(follows []string, written int64) (moved, lost []string) {
	for _, path := range follows {
		if p.changing[path] {
			moved = append(moved, path)
			continue
		}
		if at, changed := p.moved[path]; changed && at > written {
			moved = append(moved, path)
		}
		if !p.held[path] {
			lost = append(lost, path)
		}
	}
	return moved, lost
}

// readFollowed reads this repository's side of the comparison at one revision.
func readFollowed(root, revision string, wiki headTree) (followedPages, error) {
	resolved, err := readGit(root, "rev-parse", "--verify", "--end-of-options", revision+"^{commit}")
	if err != nil {
		return followedPages{}, fmt.Errorf("find the revision to compare the wiki with: %w", err)
	}
	commit := strings.TrimSpace(string(resolved))
	source, err := sourceCommit(root, wiki)
	if err != nil {
		return followedPages{}, err
	}

	listing, err := readGit(root, "ls-tree", "-r", "-z", "--full-tree", "--name-only", commit, "--", "docs", "features")
	if err != nil {
		return followedPages{}, fmt.Errorf("list docs/ and features/: %w", err)
	}
	pages := followedPages{
		held:     make(map[string]bool, 1024),
		moved:    make(map[string]int64, 1024),
		changing: make(map[string]bool),
	}
	for path := range strings.SplitSeq(string(listing), "\x00") {
		pages.held[path] = true
	}

	// The three dots with these two options leave out a commit whose change
	// .source-commit already holds under another ID.
	err = eachChange(root, committerDate, func(path string, at int64) {
		pages.moved[path] = max(pages.moved[path], at)
	}, "--right-only", "--cherry-pick", source+"..."+commit, "--", "docs", "features")
	if err != nil {
		return followedPages{}, fmt.Errorf("read what changed since the last wiki sync: %w", err)
	}
	return pages, nil
}

// sourceCommit answers the commit the wiki's .source-commit names, once the
// checkout at root is known to hold it.
func sourceCommit(root string, wiki headTree) (string, error) {
	const fix = "; run /ze-doc-update, which writes the commit it syncs from"
	if _, committed := wiki.blobs[sourceCommitFile]; !committed {
		return "", errors.New("the wiki commits no " + sourceCommitFile + ", so its last full sync is unknown" + fix)
	}
	content, err := wiki.file(sourceCommitFile)
	if err != nil {
		return "", fmt.Errorf("read the wiki's %s: %w", sourceCommitFile, err)
	}
	commit := strings.TrimSpace(string(content))
	if !fullCommitID.MatchString(commit) {
		return "", errors.New("the wiki's " + sourceCommitFile + " holds " + strconv.Quote(commit) +
			", which is no full commit ID" + fix)
	}
	if _, err := readGit(root, "rev-parse", "--verify", "--quiet", "--end-of-options", commit+"^{commit}"); err != nil {
		return "", errors.New("the wiki's " + sourceCommitFile + " names " + commit +
			", a commit this checkout does not hold; run git -C " + root + " fetch origin, and if it is still missing, the machine that synced the wiki has not published it")
	}
	return commit, nil
}

// lastWritten answers the author date, in Unix seconds, of the last commit of
// each file the wiki's HEAD holds. One git call reads the whole history.
func (h headTree) lastWritten() (map[string]int64, error) {
	written := make(map[string]int64, 256)
	err := eachChange(h.root, authorDate, func(path string, at int64) {
		// The wiki's history is one line of commits, so the first one listed is
		// the last that changed the file.
		if _, seen := written[path]; !seen {
			written[path] = at
		}
	}, wikiTree)
	if err != nil {
		return nil, fmt.Errorf("read the wiki's history: %w", err)
	}
	return written, nil
}

// The two dates of a commit in Unix seconds, as git's log format spells them.
const (
	authorDate    = "%at"
	committerDate = "%ct"
)

// dateMark opens the date of a commit in the log eachChange reads, so that no
// path can be taken for one.
const dateMark = "\x01"

// eachChange calls visit for each path of each commit that selection picks, in
// git's order, with the date asked for. One git call reads them all.
func eachChange(root, date string, visit func(path string, at int64), selection ...string) error {
	log, err := readGit(root, append([]string{"log", "-z", "--no-show-signature", "--no-renames",
		"--name-only", "--format=" + dateMark + date}, selection...)...)
	if err != nil {
		return err
	}
	var at int64
	for field := range strings.SplitSeq(string(log), "\x00") {
		// A line feed separates a commit's date from its first path.
		field = strings.TrimPrefix(field, "\n")
		if field == "" {
			continue
		}
		stamp, opens := strings.CutPrefix(field, dateMark)
		if !opens {
			visit(field, at)
			continue
		}
		seconds, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil {
			return fmt.Errorf("unreadable commit date: %w", err)
		}
		at = seconds
	}
	return nil
}

// Report answers what a closure prints after "wiki=": the wiki pages behind a
// page this work changed, then how many are behind in all and how many cannot
// be judged. When the comparison cannot be made it says "unknown: ", why, and
// what to do.
//
// work holds every path the work changed. changing holds those of them that the
// closure's own script will commit (Behind).
func Report(root, revision, wikiRoot string, work, changing []string) string {
	lag, err := Behind(root, revision, wikiRoot, changing)
	if err != nil {
		// git's own message can span lines, and this answer is one line.
		reason := strings.Join(strings.Fields(err.Error()), " ")
		return "unknown: " + reason + "; ./le commit create prints this line again once that is repaired"
	}

	var here []string
	for _, page := range lag.Behind {
		if slices.ContainsFunc(page.Moved, func(path string) bool { return slices.Contains(work, path) }) {
			here = append(here, page.Page)
		}
	}
	var text textbuf.Buffer
	if len(here) == 0 {
		text.Str("no page is behind what this work changed")
	} else {
		text.Int(int64(len(here))).Str(" page(s) follow what this work changed: ").Str(strings.Join(here, ", "))
	}
	text.Str("; ").Int(int64(len(lag.Behind))).Str(" in all are older than a page they follow, and ").
		Int(int64(lag.Unjudged)).Str(" name none")
	if len(lag.Lost) != 0 {
		text.Str("; ").Int(int64(len(lag.Lost))).Str(" follow a page this repository no longer holds: ")
		for position, page := range lag.Lost {
			if position != 0 {
				text.Str(", ")
			}
			text.Str(page.Page).Str(" (").Str(strings.Join(page.Follows, ", ")).Byte(')')
		}
	}
	return text.String()
}
