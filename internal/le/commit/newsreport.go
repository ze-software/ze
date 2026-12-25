// Design: docs/contributing/committing.md -- what a spec closure prints beside its gates
// Overview: newsowed.go -- the pages a closure is refused for, which these lines complete
// Related: prepare.go -- Create, which prints both answers on a closure
// Related: ../site/wiki/behind.go -- Report, the text of the wiki= line
//
// newsreport.go says what a closure's reviewer still has to read. It informs
// and never refuses, so an input that cannot be read is printed as unknown.

package commit

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
	docreach "github.com/ze-software/ze/internal/le/doc/reach"
	"github.com/ze-software/ze/internal/le/feature"
	sitewiki "github.com/ze-software/ze/internal/le/site/wiki"
)

// newsHoldersMax bounds the features one line names as holding the change.
const newsHoldersMax = 3

// newsUnknown opens a line whose question could not be answered.
const newsUnknown = "unknown: "

// newsClosureReports answers what the closure of spec stem prints after pages=,
// one entry a line, and after wiki=.
func newsClosureReports(root, stem string, options *Options, paths, removed []string, content prospectiveContent) (pages []string, wiki string) {
	changed, err := closureChangeSet(root, stem, options, paths, removed, content)
	if err != nil {
		return []string{newsUnknownLine(err)}, newsUnknownLine(err)
	}
	pages, err = newsPagesReport(root, stem, options, changed, content)
	if err != nil {
		pages = []string{newsUnknownLine(err)}
	}
	// The script's own paths have no commit yet, so the wiki reader is told
	// which they are.
	changing := slices.Concat(paths, removed)
	if content.script != "" {
		earlier, err := scriptPaths(content.scriptPath, content.script)
		if err != nil {
			return pages, newsUnknownLine(err)
		}
		changing = append(changing, earlier...)
	}
	return pages, sitewiki.Report(root, content.head, filepath.Join(filepath.Dir(root), "wiki"), changed, changing)
}

// newsUnknownLine says on one line why a question has no answer.
func newsUnknownLine(err error) string {
	return newsUnknown + strings.Join(strings.Fields(err.Error()), " ")
}

// newsPagesReport answers the pages tied to the work that the closure's gate
// does not ask about.
func newsPagesReport(root, stem string, options *Options, changed []string, content prospectiveContent) ([]string, error) {
	reach, err := newNewsReach(root, content.tree, changed)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(options.NoNews) != "" {
		return reach.websiteReport()
	}
	path := newsFragmentPath(stem)
	text, _, problem := committedText(root, content.tree, path)
	if problem != "" {
		return []string{newsUnknown + "read " + path + ": " + problem}, nil
	}
	metadata, _, _ := newsFrontMatter(strings.ReplaceAll(text, "\r\n", "\n"))
	return reach.furtherReport(stem, newsFragment{featureAnswer: metadata[newsKeyFeature]}.Feature())
}

// websiteReport answers the website-only and comparison pages tied to the work
// of a closure that gives no-news. It carries no fragment to answer in, so the
// reviewer reads them against its reason.
func (r *newsReach) websiteReport() ([]string, error) {
	website, err := r.websitePages()
	if err != nil {
		return nil, err
	}
	answer, err := docreach.Derive(&docreach.Input{
		Changed: r.changed, Website: website, DataFiles: r.dataFiles, Published: func(string) bool { return true },
	})
	if err != nil {
		return nil, err
	}
	tied := slices.Concat(answer.Owed, answer.ToRead)
	if len(tied) == 0 {
		return []string{"no page written only for the website is tied to this change"}, nil
	}
	var opening textbuf.Buffer
	lines := []string{opening.Int(int64(len(tied))).
		Str(" page(s) written only for the website are tied to this change: read each against the " + keywordNoNews + " reason").String()}
	for index := range tied {
		state := ", not changed: "
		if tied[index].Changed {
			state = ", changed: "
		}
		lines = append(lines, tied[index].Path+state+newsTiesText(tied[index].Ties))
	}
	return lines, nil
}

// furtherReport counts the pages tied to the work beyond the owed ones, and
// says when the feature the fragment names holds none of it. named is that
// feature, or "".
func (r *newsReach) furtherReport(stem, named string) ([]string, error) {
	declarations, malformed, err := r.declarations()
	if err != nil {
		return nil, err
	}
	documents, err := r.pages(func(path string) bool {
		if !strings.HasSuffix(path, ".md") {
			return false
		}
		return strings.HasPrefix(path, "docs/") || strings.HasPrefix(path, newsFeatureDirectory)
	})
	if err != nil {
		return nil, err
	}
	website, err := r.websitePages()
	if err != nil {
		return nil, err
	}
	answer, err := docreach.Derive(&docreach.Input{
		Changed: r.changed, Declarations: declarations, Named: named, Website: website, DataFiles: r.dataFiles,
		Documents: docindex.WebsiteClaimsByPath(documents), Published: func(string) bool { return true },
	})
	if err != nil {
		return nil, err
	}
	var declaration *feature.Declaration
	for index := range declarations {
		if declarations[index].ID == named {
			declaration = &declarations[index]
		}
	}
	owed, err := r.owed(declaration)
	if err != nil {
		return nil, err
	}

	further, unchanged := 0, 0
	for _, page := range slices.Concat(answer.Owed, answer.ToRead) {
		if slices.ContainsFunc(owed, func(asked docreach.Page) bool { return asked.Path == page.Path }) {
			continue
		}
		further++
		if !page.Changed {
			unchanged++
		}
	}
	var count textbuf.Buffer
	lines := []string{count.Int(int64(further)).Str(" further page(s) are tied to this change, and this work did not change ").
		Int(int64(unchanged)).Str(" of them; once the script has run, ./le doc pages list spec ").Str(stem).Str(" lists them").String()}
	if named == "" {
		lines = append(lines, "the fragment names no feature; "+newsHoldersText(answer.Features))
	}
	if answer.NamedHoldsNone {
		lines = append(lines, "the feature the fragment names, "+named+", holds no file this work changed; "+
			newsHoldersText(answer.Features))
	}
	if len(malformed) != 0 {
		lines = append(lines, newsUnknown+"the pages of each declaration that cannot be read: "+strings.Join(malformed, ", "))
	}
	return lines, nil
}

// declarations reads every feature declaration of the tree. malformed names
// each one whose text declares nothing.
func (r *newsReach) declarations() (declarations []feature.Declaration, malformed []string, err error) {
	files, err := r.pages(func(path string) bool {
		id, inDirectory := strings.CutPrefix(path, newsFeatureDirectory)
		if !inDirectory {
			return false
		}
		if strings.Contains(id, "/") {
			return false
		}
		return strings.HasSuffix(id, ".md") && id != newsFeatureReadme+".md"
	})
	if err != nil {
		return nil, nil, err
	}
	for _, file := range files {
		id := strings.TrimSuffix(strings.TrimPrefix(file.Path, newsFeatureDirectory), ".md")
		declaration, parseErr := feature.Parse(file.Text, id, file.Path)
		if parseErr != nil {
			malformed = append(malformed, file.Path)
			continue
		}
		declarations = append(declarations, declaration)
	}
	return declarations, malformed, nil
}

// newsHoldersText names the features that hold most of the change.
func newsHoldersText(holders []docreach.Holder) string {
	if len(holders) == 0 {
		return "no feature holds any of it"
	}
	var text textbuf.Buffer
	text.Str("the features that hold most of it: ")
	for index, holder := range holders {
		if index == newsHoldersMax {
			text.Str(", and ").Int(int64(len(holders) - index)).Str(" more")
			break
		}
		if index != 0 {
			text.Str(", ")
		}
		text.Str(holder.Feature).Str(" (").Int(int64(holder.Files)).Str(" file(s))")
	}
	return text.String()
}
