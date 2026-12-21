// Design: docs/contributing/rfc-conformance-gates.md -- what a commit is refused for
// Overview: change.go -- the judges of one commit, in order
// Related: account.go -- AccountFor and AccountRepair, the answer this judge asks for
// Related: ../doc/consistency/decisionsbinding.go -- IsShippedGo, the one list of shipped trees
//
// citation_commit.go refuses a commit whose shipped Go starts to cite, by
// section, an RFC that nothing accounts for. It also answers whether shipped Go
// still cites an RFC, for the judges of a removed record and a removed summary.
package rfc

import (
	"errors"
	"go/scanner"
	"go/token"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
)

// citationOpen is how a citation starts. It is the cheap question asked of a
// file before its comments are read.
const citationOpen = "// RFC "

// citationRE is the shape of a citation: a line comment that opens with the
// RFC's number and names a section or an appendix. A mention of an RFC with no
// section claims nothing about its text ("RFC 3339 timestamps").
var citationRE = regexp.MustCompile(`\A` + citationOpen + `(\d+) (?:Section|Appendix)`)

// rfcCitation is one comment that cites an RFC by section, and its line.
type rfcCitation struct {
	stem string
	line int
}

// citationsIn answers the citations of one Go file, in line order. It reads the
// file's tokens, so a string literal cites nothing, and a file that does not
// parse is still read.
func citationsIn(text string) []rfcCitation {
	if !strings.Contains(text, citationOpen) {
		return nil
	}
	source := []byte(text)
	file := token.NewFileSet().AddFile("", -1, len(source))
	var tokens scanner.Scanner
	tokens.Init(file, source, nil, scanner.ScanComments)
	var found []rfcCitation
	for {
		position, kind, literal := tokens.Scan()
		if kind == token.EOF {
			return found
		}
		if kind != token.COMMENT {
			continue
		}
		match := citationRE.FindStringSubmatch(literal)
		if match == nil {
			continue
		}
		stem := "rfc" + strings.TrimLeft(match[1], "0")
		if !scopedStem(stem) {
			continue
		}
		// The line of the text itself, which a //line directive does not move.
		found = append(found, rfcCitation{stem: stem, line: file.PositionFor(position, false).Line})
	}
}

// citationIndex answers who cites an RFC by section in the shipped Go, tests
// left out, of a commit's parent and of the tree the commit leaves. The parent
// is thousands of files, so it is read once and only when a judge asks. NOT safe
// for concurrent use.
type citationIndex struct {
	change changecheck.Change
	// carried holds the citations of each shipped Go file the commit carries,
	// nil until read.
	carried map[string][]rfcCitation
	// parent holds the files that cite each RFC at the parent, nil until read.
	parent map[string][]string
}

// readCarried fills carried.
func (i *citationIndex) readCarried() error {
	if i.carried != nil {
		return nil
	}
	leaves := &trackedLeaves{source: CommitLeaves(i.change)}
	carried := map[string][]rfcCitation{}
	for _, rel := range i.change.Paths {
		if !docconsistency.IsShippedGo(rel) {
			continue
		}
		if slices.Contains(i.change.Removed, rel) {
			continue
		}
		carried[rel] = citationsIn(leaves.carried(rel))
	}
	if leaves.failed != nil {
		return leaves.failed
	}
	i.carried = carried
	return nil
}

// readParent fills parent. It asks for each shipped tree apart, though each call
// lists the whole parent tree. Asking for their few common parents costs as
// much: `internal` alone would also read internal/le and internal/test, half as
// many bytes again as the shipped trees hold.
func (i *citationIndex) readParent() error {
	if i.parent != nil {
		return nil
	}
	if i.change.BeforeUnder == nil {
		return errors.New("the commit gate supplied no batch reader of the parent's files, " +
			"so nobody can say which RFCs its shipped Go cites")
	}
	parent := map[string][]string{}
	for _, root := range docconsistency.ShippedSourceRoots() {
		directory := strings.TrimSuffix(root, "/")
		held, err := i.change.BeforeUnder(directory)
		if err != nil {
			return opererr.Wrap(err, "the shipped Go under "+directory+" cannot be read at the commit's parent",
				"a check that could not read its input has judged nothing",
				"repair the repository until this lists its objects, then run the same command again:\ngit fsck --connectivity-only")
		}
		for rel, text := range held {
			if !docconsistency.IsShippedGo(rel) {
				continue
			}
			for _, one := range citationsIn(text) {
				parent[one.stem] = append(parent[one.stem], rel)
			}
		}
	}
	i.parent = parent
	return nil
}

// left answers whether shipped Go of the tree the commit leaves cites stem.
func (i *citationIndex) left(stem string) (bool, error) {
	if err := i.readCarried(); err != nil {
		return false, err
	}
	for _, found := range i.carried {
		if slices.ContainsFunc(found, func(one rfcCitation) bool { return one.stem == stem }) {
			return true, nil
		}
	}
	if err := i.readParent(); err != nil {
		return false, err
	}
	for _, rel := range i.parent[stem] {
		if _, replaced := i.carried[rel]; replaced {
			continue
		}
		if !slices.Contains(i.change.Removed, rel) {
			return true, nil
		}
	}
	return false, nil
}

// judgeCitations answers one refusal per RFC that shipped Go of the commit cites
// by section, that no shipped Go of the parent cites, and that nothing accounts
// for. It answers "" when it accepts the commit.
//
// The questions run from the cheapest to the dearest: a carried file cites the
// RFC more often than its parent text did, then nothing accounts for the RFC,
// then the parent's shipped Go is read. An ordinary commit stops at the first.
func judgeCitations(change changecheck.Change, index *citationIndex) (string, error) {
	sites, err := index.addedSites()
	if err != nil {
		return "", err
	}
	leaves := CommitLeaves(change)
	var open []Account
	for _, stem := range slices.Sorted(maps.Keys(sites)) {
		account, err := AccountFor(leaves, stem)
		if err != nil {
			return "", err
		}
		if !account.Accounted() {
			open = append(open, account)
		}
	}
	if len(open) == 0 {
		return "", nil
	}
	if err := index.readParent(); err != nil {
		return "", err
	}
	var refusals []string
	for _, account := range open {
		if len(index.parent[account.Stem]) > 0 {
			continue
		}
		refusals = append(refusals, opererr.New("shipped Go cites "+account.Stem+" by section for the first time, at "+
			strings.Join(sites[account.Stem], ", ")+", and the RFC is not accounted for: "+account.Detail,
			"the published share of proven requirements would leave out an RFC the code follows, and no page would say so",
			AccountRepair(account)).Error())
	}
	return strings.Join(refusals, refusalSeparator), nil
}

// addedSites answers, for each RFC a carried file cites more often than its
// parent text did, the first citation of each such file as file:line.
func (i *citationIndex) addedSites() (map[string][]string, error) {
	if err := i.readCarried(); err != nil {
		return nil, err
	}
	parent := &trackedLeaves{source: LeavesReader(i.change.Before)}
	sites := map[string][]string{}
	for _, rel := range slices.Sorted(maps.Keys(i.carried)) {
		found := i.carried[rel]
		if len(found) == 0 {
			continue
		}
		before, _ := parent.text(rel)
		if parent.failed != nil {
			return nil, parent.failed
		}
		held := map[string]int{}
		for _, one := range citationsIn(before) {
			held[one.stem]++
		}
		first, count := map[string]int{}, map[string]int{}
		for _, one := range found {
			if count[one.stem] == 0 {
				first[one.stem] = one.line
			}
			count[one.stem]++
		}
		for stem := range count {
			if count[stem] > held[stem] {
				var tb textbuf.Buffer
				sites[stem] = append(sites[stem], tb.Str(rel).Byte(':').Int(int64(first[stem])).String())
			}
		}
	}
	return sites, nil
}
