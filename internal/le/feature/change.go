// Design: docs/contributing/feature-maturity.md -- what `./le commit create` refuses
// Related: register.go -- registers judgeChange as the `feature check` change-set check
// Related: declaration.go -- Parse, the one parser of the declarations judged here
// Related: owner.go -- OwnersOf, asked over the declarations a commit leaves
// Related: ../commit/changecheck/changecheck.go -- the seam that runs the check
//
// The change-set half of the feature check. `./le feature check` judges every
// declaration of a tree, evidence included; this file judges only what one
// commit adds, so debt its parent already holds never holds it.

package feature

import (
	"fmt"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
	"github.com/ze-software/ze/internal/le/rfc"
)

// registrantParents are the directories whose direct children each ship one
// plugin or component. The BGP plugin directory is a parent of its own, so it
// comes before the component tree that holds it.
var registrantParents = []string{
	"internal/component/bgp/plugins",
	"internal/component",
	"internal/plugins",
}

// judgeChange refuses a commit whose declarations stop parsing or start
// listing an RFC nothing accounts for, and one that registers a new plugin or
// component no declaration names. An error is a run that could not judge.
//
// ze point: writing/documentation/which-document-to-update-for-each-change
func judgeChange(change changecheck.Change) (string, error) {
	refusals, err := judgeDeclarations(change)
	if err != nil {
		return "", err
	}
	unlisted, err := judgeDirectories(change)
	if err != nil {
		return "", err
	}
	return strings.Join(append(refusals, unlisted...), "\n\n"), nil
}

// judgeDeclarations answers one refusal per carried declaration that does not
// parse, unless the parent's text did not parse either: that is existing debt,
// and a repair of it may land in steps. It answers one more per `RFCs` entry a
// carried declaration gains that names no document, or whose RFC has no summary
// or is not accounted for.
func judgeDeclarations(change changecheck.Change) ([]string, error) {
	var carried []string
	for _, rel := range carriedPaths(change) {
		if feedsPage("", rel) {
			carried = append(carried, rel)
		}
	}
	if len(carried) == 0 {
		return nil, nil
	}
	dropped, err := droppedRFCs(change, carried)
	if err != nil {
		return nil, err
	}
	leaves := rfc.CommitLeaves(change)
	var refusals []string
	for _, rel := range carried {
		text, present, err := change.After(rel)
		if err != nil {
			return nil, err
		}
		if !present {
			continue
		}
		before, held, err := parentText(change, rel)
		if err != nil {
			return nil, err
		}
		declaration, broken := Parse(text, declarationID(rel), rel)
		if broken != nil {
			if held {
				if _, was := Parse(before, declarationID(rel), rel); was != nil {
					continue
				}
			}
			refusals = append(refusals, unparsedRefusal(rel, held, broken))
			continue
		}
		known := slices.Concat(listedRFCs(before), dropped)
		for _, stem := range declaration.RFCs {
			if knownRFC(known, stem) {
				continue
			}
			known = append(known, stem) // an entry written twice is judged once
			if refused := misspelledRefusal(rel, stem); refused != "" {
				refusals = append(refusals, refused)
				continue
			}
			account, err := rfc.AccountFor(leaves, stem)
			if err != nil {
				return nil, fmt.Errorf("judge the %s row of %s: %w", fieldRFCs, rel, err)
			}
			if refused := entryRefusal(rel, account); refused != "" {
				refusals = append(refusals, refused)
			}
		}
	}
	return refusals, nil
}

// entryRefusal answers why rel cannot list the RFC account speaks for, or "".
// An RFC with no summary leaves the row, whatever else settles it, because
// `./le feature check` accepts no entry without one (checkPaths).
func entryRefusal(rel string, account rfc.Account) string {
	added := rel + " adds " + account.Stem + " to its " + fieldRFCs + " row, and "
	if !account.HasSummary() {
		return opererr.New(added+account.Detail,
			"the website links each RFC a feature lists to its summary, and `./le feature check` accepts no RFC without one",
			"remove "+account.Stem+" from the "+fieldRFCs+" row of "+rel+" and renew its Doc review").Error()
	}
	if !account.Accounted() {
		return opererr.New(added+account.Stem+" is not accounted for: "+account.Detail,
			"the website would list the RFC for this feature while the published share of proven requirements leaves it out",
			rfc.AccountRepair(account)).Error()
	}
	return ""
}

// knownRFC reports whether known holds stem, or a misspelling of it: an entry
// whose spelling the commit corrects is not a new one.
func knownRFC(known []string, stem string) bool {
	return slices.ContainsFunc(known, func(one string) bool {
		if one == stem {
			return true
		}
		spelled, _ := spelledRFC(one)
		return spelled == stem
	})
}

// misspelledRefusal answers why entry cannot name an RFC in the row of rel, with
// the name it means, or "" when it is spelled as a document's name is.
func misspelledRefusal(rel, entry string) string {
	spelled, names := spelledRFC(entry)
	fix := "write the name of the RFC, such as rfc7600, in place of " + entry
	if names {
		if spelled == entry {
			return ""
		}
		fix = "write " + spelled + " in place of " + entry
	}
	return opererr.New(rel+" lists "+entry+" in its "+fieldRFCs+" row, and that names no document",
		"an entry is the file name of a summary under "+rfc.SummaryRel+
			"/ without its .md, in small letters, so nothing finds the RFC this one means",
		"in the "+fieldRFCs+" row of "+rel+", "+fix+", then renew its Doc review").Error()
}

// spelledRFC answers entry as the name of a document is written, and whether
// that can be one: in small letters with no blank, and a numbered RFC with
// nothing between `rfc` and its number.
func spelledRFC(entry string) (stem string, names bool) {
	stem = strings.ToLower(strings.Join(strings.Fields(entry), ""))
	if number, numbered := strings.CutPrefix(stem, "rfc"); numbered {
		if joined := "rfc" + strings.TrimLeft(number, "-_."); rfc.IsRFC(joined) {
			stem = joined
		}
	}
	// AccountFor holds the one rule of what a name may be. Over a tree that
	// holds nothing no read fails, so its one error is about the name.
	_, err := rfc.AccountFor(func(string) (string, bool, error) { return "", false, nil }, stem)
	// refuse-by-default: guards misspelledRefusal -- the error is AccountFor's refusal of the name, which is the answer, and no read failed
	return stem, err == nil
}

// droppedRFCs answers the `RFCs` entries the commit takes out of a declaration:
// all those of one it removes, and those that one of carried no longer lists.
// An entry that moves to another file, in a rename or alone, is not new there.
func droppedRFCs(change changecheck.Change, carried []string) ([]string, error) {
	var stems []string
	for _, rel := range carried {
		before, _, err := parentText(change, rel)
		if err != nil {
			return nil, err
		}
		after, _, err := change.After(rel)
		if err != nil {
			return nil, err
		}
		kept := listedRFCs(after)
		for _, stem := range listedRFCs(before) {
			if !slices.Contains(kept, stem) {
				stems = append(stems, stem)
			}
		}
	}
	for _, rel := range change.Removed {
		if !feedsPage("", rel) {
			continue
		}
		text, _, err := parentText(change, rel)
		if err != nil {
			return nil, err
		}
		stems = append(stems, listedRFCs(text)...)
	}
	return stems, nil
}

// listedRFCs answers the entries of the `RFCs` rows of a declaration's Meta
// table, whether or not the rest of the declaration parses, so that repairing
// a broken one does not make its old entries look new.
func listedRFCs(text string) []string {
	section, _ := sectionBody(text, "## Meta")
	var stems []string
	for line := range strings.SplitSeq(section, "\n") {
		field, value, ok := tableRow(line)
		if !ok {
			continue
		}
		if field == fieldRFCs {
			stems = append(stems, list(value)...)
		}
	}
	return stems
}

// parentText reads rel at the commit's parent, naming it when that fails.
func parentText(change changecheck.Change, rel string) (string, bool, error) {
	text, held, err := change.Before(rel)
	if err != nil {
		return "", false, fmt.Errorf("read %s at the commit's parent: %w", rel, err)
	}
	return text, held, nil
}

func unparsedRefusal(rel string, held bool, broken error) string {
	problem := rel + " is new and does not parse as a feature declaration"
	if held {
		problem = rel + " no longer parses as a feature declaration"
	}
	return opererr.Wrap(broken, problem,
		"the feature status page is rendered from the declarations, and one that does not parse stops the render",
		"correct "+rel+" as the line above says, then prepare the commit again").Error()
}

// registration is one file that registers something at init, and its text.
type registration struct{ path, text string }

// judgeDirectories answers one refusal per plugin or component directory the
// commit registers for the first time while no declaration it leaves names the
// directory or a path below it. A directory that moved is not new.
//
// The questions are asked cheapest first. An edit of a file that already
// registered costs one read of that file at the parent, and it answers for its
// whole directory. The declarations, and then the directory, are listed at the
// parent only when no carried file answers.
func judgeDirectories(change changecheck.Change) ([]string, error) {
	registering := map[string][]registration{} // directory -> its carried files that register, in path order
	held := map[string]bool{}                  // the directories one of those files registered at the parent too
	for _, rel := range carriedPaths(change) {
		directory, placed := registrantOf(rel)
		if !placed {
			continue
		}
		if held[directory] {
			continue
		}
		text, present, err := change.After(rel)
		if err != nil {
			return nil, err
		}
		if !present {
			continue
		}
		registers, err := registersAtInit(rel, text)
		if err != nil {
			return nil, err
		}
		if !registers {
			continue
		}
		registering[directory] = append(registering[directory], registration{rel, text})
		before, was, err := parentText(change, rel)
		if err != nil {
			return nil, err
		}
		if was {
			held[directory] = registeredBefore(rel, before)
		}
	}
	unanswered := slices.DeleteFunc(slices.Sorted(maps.Keys(registering)), func(directory string) bool { return held[directory] })
	if len(unanswered) == 0 {
		return nil, nil
	}
	declarations, err := DeclarationsLeft(change)
	if err != nil {
		return nil, err
	}
	var undeclared []string
	for _, directory := range unanswered {
		if declared(declarations, directory) {
			continue
		}
		registered, err := parentRegisters(change, directory)
		if err != nil {
			return nil, err
		}
		if !registered {
			undeclared = append(undeclared, directory)
		}
	}
	if len(undeclared) == 0 {
		return nil, nil
	}
	retired, err := retiredDirectories(change, registering)
	if err != nil {
		return nil, err
	}
	var refusals []string
	for _, directory := range undeclared {
		if old, moved := movedFrom(retired, directory, registering[directory]); moved {
			delete(retired, old) // one directory moves to one place
			continue
		}
		refusals = append(refusals, undeclaredRefusal(directory, registering[directory][0].path))
	}
	return refusals, nil
}

// registeredBefore reports whether text, the parent's text of a carried file,
// registers.
func registeredBefore(rel, text string) bool {
	registers, err := registersAtInit(rel, text)
	// refuse-by-default: guards judgeDirectories -- it then reads the whole directory, and parentRegisters answers this error unless another file registers
	if err != nil {
		return false
	}
	return registers
}

// retiredDirectories answers the directories that no declaration of the parent
// named and that stop registering with this commit, each with the texts of its
// registering files. It is the debt a move carries to another path. registering is what the commit registers, by
// directory.
func retiredDirectories(change changecheck.Change, registering map[string][]registration) (map[string][]string, error) {
	var candidates []string
	for _, rel := range slices.Sorted(slices.Values(change.Removed)) {
		directory, placed := registrantOf(rel)
		if !placed {
			continue
		}
		if len(registering[directory]) != 0 {
			continue
		}
		candidates = append(candidates, directory)
	}
	retired := map[string][]string{}
	if len(candidates) == 0 {
		return retired, nil
	}
	declarations, err := DeclarationsLeft(changecheck.Change{BeforeUnder: change.BeforeUnder})
	if err != nil {
		return nil, err
	}
	for _, directory := range slices.Compact(candidates) {
		if declared(declarations, directory) {
			continue
		}
		texts, err := retiredTexts(change, directory)
		if err != nil {
			return nil, err
		}
		if len(texts) != 0 {
			retired[directory] = texts
		}
	}
	return retired, nil
}

// retiredTexts answers the texts of the files that registered directory at the
// parent, and none when the commit leaves one of them.
func retiredTexts(change changecheck.Change, directory string) ([]string, error) {
	files, err := change.BeforeUnder(directory)
	if err != nil {
		return nil, fmt.Errorf("read %s at the commit's parent: %w", directory, err)
	}
	var texts []string
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		if owner, _ := registrantOf(rel); owner != directory {
			continue
		}
		registers, err := registersAtInit(rel, files[rel])
		if err != nil {
			return nil, fmt.Errorf("read %s at the commit's parent: %w", rel, err)
		}
		if !registers {
			continue
		}
		if !slices.Contains(change.Removed, rel) {
			return nil, nil
		}
		texts = append(texts, files[rel])
	}
	return texts, nil
}

// movedFrom answers which of retired directory continues: one whose registering
// file the commit carries into directory with nothing but the directory's name
// changed. File names tie nothing, because every plugin has a register.go, and
// the content of a file that registers nothing does not either, because plugins
// share small files. An edit beside the rename is accepted only in the other
// files, so a move whose every registering file was edited reads as new.
func movedFrom(retired map[string][]string, directory string, files []registration) (string, bool) {
	for _, old := range slices.Sorted(maps.Keys(retired)) {
		names := namesOf(old, directory)
		for _, file := range files {
			carried := names.ReplaceAllLiteralString(file.text, "@")
			for _, text := range retired[old] {
				if names.ReplaceAllLiteralString(text, "@") == carried {
					return old, true
				}
			}
		}
	}
	return "", false
}

// namesOf matches the path of each directory, and its last element where that
// stands as a word, written with underscores or with hyphens: a renamed plugin
// changes its package clause, its imports and its registered name, and
// `route_refresh` registers as `bgp-route-refresh`. Both sides of a move are read
// with the names of both directories, because the new name can be a word the old
// text already held.
func namesOf(directories ...string) *regexp.Regexp {
	var names []string
	for _, directory := range directories {
		base := path.Base(directory)
		for _, name := range []string{directory, base, strings.ReplaceAll(base, "_", "-")} {
			names = append(names, regexp.QuoteMeta(name))
		}
	}
	// The first alternative that matches wins, so the longest comes first.
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) })
	return regexp.MustCompile(`\b(?:` + strings.Join(names, "|") + `)\b`)
}

func undeclaredRefusal(directory, file string) string {
	return opererr.New(directory+" registers for the first time, in "+file+
		", and no features/*.md declaration that parses names it or a path below it "+
		"(one naming a directory above it, or with Scope rejected, does not count)",
		"the website lists what Ze ships from the declarations, so this directory would be missing from the feature status page and from its component",
		"add "+directory+" to the Components row of the features/*.md declaration it belongs to and renew that Doc review, "+
			"or write a new declaration with the row | Components | "+directory+" | and Scope future when the feature is not there yet, "+
			"and carry that file in this commit").Error()
}

// registrantOf answers the plugin or component directory rel lies in, a direct
// child of one of registrantParents however deep rel is below it, and false
// when it lies in none. A testdata tree is compiled into nothing.
func registrantOf(rel string) (string, bool) {
	for _, parent := range registrantParents {
		rest, under := strings.CutPrefix(rel, parent+"/")
		if !under {
			continue
		}
		child, below, nested := strings.Cut(rest, "/")
		if !nested {
			return "", false
		}
		if slices.Contains(strings.Split(below, "/"), "testdata") {
			return "", false
		}
		return parent + "/" + child, true
	}
	return "", false
}

// registersAtInit reports whether the file at rel registers something when the
// program starts: shipped Go declaring a package init, or a YANG module in a
// `yang` directory, whose registering init `./le yang glue update` generates
// into a file git does not track.
func registersAtInit(rel, text string) (bool, error) {
	if path.Ext(rel) == ".yang" {
		return path.Base(path.Dir(rel)) == "yang", nil
	}
	if path.Ext(rel) != ".go" {
		return false, nil
	}
	if strings.HasSuffix(rel, "_test.go") {
		return false, nil
	}
	// A declaration spells its name, so most files are answered unparsed.
	if !strings.Contains(text, "init") {
		return false, nil
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), rel, text, parser.SkipObjectResolution)
	if parsed != nil {
		if fileDeclares(parsed, "init") {
			return true, nil
		}
	}
	if err != nil {
		return false, fmt.Errorf("parse the Go source to find its package init: %w", err)
	}
	return false, nil
}

// parentRegisters reports whether the commit's parent already registers
// something under directory. A file that does not parse is an error only when
// no other file answers.
func parentRegisters(change changecheck.Change, directory string) (bool, error) {
	held, err := change.BeforeUnder(directory)
	if err != nil {
		return false, fmt.Errorf("read %s at the commit's parent: %w", directory, err)
	}
	var unread error
	for _, rel := range slices.Sorted(maps.Keys(held)) {
		// The BGP component's own subtree holds the BGP plugins, which are not it.
		if owner, _ := registrantOf(rel); owner != directory {
			continue
		}
		registers, err := registersAtInit(rel, held[rel])
		if err != nil {
			unread = err
			continue
		}
		if registers {
			return true, nil
		}
	}
	return false, unread
}

// declared reports whether a declaration names directory or a path below it. A
// rejected feature is one Ze does not have, so its declaration says nothing of
// a directory that ships.
func declared(declarations []Declaration, directory string) bool {
	for i := range declarations {
		if declarations[i].Scope == ScopeRejected {
			continue
		}
		for _, component := range declarations[i].Components {
			if pathWithin(path.Clean(component), directory) {
				return true
			}
		}
	}
	return false
}

// DeclarationsLeft answers the declarations the tree holds once change lands,
// in path order: the carried text of a path the commit carries, the parent's
// text of every other, and nothing for a path it removes. The working tree is
// never read. A declaration that does not parse is left out, because it names
// nothing a reader can trust; judgeChange refuses the commit that breaks one.
func DeclarationsLeft(change changecheck.Change) ([]Declaration, error) {
	held, err := change.BeforeUnder(declarationDir)
	if err != nil {
		return nil, fmt.Errorf("read the declarations under %s at the commit's parent: %w", declarationDir, err)
	}
	texts := maps.Clone(held)
	if texts == nil {
		texts = map[string]string{}
	}
	for _, rel := range change.Removed {
		delete(texts, rel)
	}
	for _, rel := range carriedPaths(change) {
		if !feedsPage("", rel) {
			continue
		}
		text, present, err := change.After(rel)
		if err != nil {
			return nil, err
		}
		delete(texts, rel)
		if present {
			texts[rel] = text
		}
	}
	declarations := make([]Declaration, 0, len(texts))
	for _, rel := range slices.Sorted(maps.Keys(texts)) {
		if !feedsPage("", rel) {
			continue
		}
		declaration, err := Parse(texts[rel], declarationID(rel), rel)
		if err != nil {
			continue
		}
		declarations = append(declarations, declaration)
	}
	return declarations, nil
}

// carriedPaths answers the paths the commit adds or changes, sorted, without
// one it also removes, as a move names its old path.
func carriedPaths(change changecheck.Change) []string {
	carried := slices.DeleteFunc(slices.Clone(change.Paths), func(rel string) bool {
		return slices.Contains(change.Removed, rel)
	})
	slices.Sort(carried)
	return carried
}

// declarationID is the feature id the file at rel declares: its stem.
func declarationID(rel string) string {
	return strings.TrimSuffix(path.Base(rel), ".md")
}
