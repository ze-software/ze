// Design: docs/architecture/le-tooling.md -- what `le doc pages list` answers
// Overview: pages.go -- fills this in

package docpages

import (
	"github.com/ze-software/ze/internal/core/textbuf"
	docreach "github.com/ze-software/ze/internal/le/doc/reach"
)

// declaredTiesOnly bounds what the list answers for.
const declaredTiesOnly = "declared ties only: a page about this subject that no feature declaration, source link " +
	"or wiki note ties to the change is not listed, so search for it by hand"

// linksNamed is how many source links one line of the text names before it
// counts the rest. The data holds them all.
const linksNamed = 3

// report is the pages one change reaches, in three groups.
type report struct {
	Subject string `json:"subject"`
	Files   int    `json:"files"`
	// Holds says what the list leaves out.
	Holds    string            `json:"holds"`
	Features []docreach.Holder `json:"features"`
	Owed     []docreach.Page   `json:"owed"`
	ToRead   []docreach.Page   `json:"to-read"`
	// WikiRead says whether a wiki was read. Wiki is absent when none was, and
	// WikiProblem says why.
	WikiRead    bool                `json:"wiki-read"`
	WikiProblem string              `json:"wiki-problem,omitempty"`
	Wiki        []docreach.WikiPage `json:"wiki,omitempty"`
	// Malformed is why each feature declaration that does not parse was left
	// out.
	Malformed []string `json:"malformed-declarations,omitempty"`
}

func newReport(selected subject, files int, answer *docreach.Answer, malformed []error, wikiProblem string) report {
	list := report{
		Subject: selected.String(), Files: files, Holds: declaredTiesOnly,
		Features: answer.Features, Owed: answer.Owed, ToRead: answer.ToRead,
		WikiRead: wikiProblem == "", WikiProblem: wikiProblem,
	}
	if list.WikiRead {
		list.Wiki = answer.Wiki
	}
	for _, problem := range malformed {
		list.Malformed = append(list.Malformed, problem.Error())
	}
	return list
}

// Text renders the list for an author. Each page is on one line, followed by
// what ties it to the change.
func (r report) Text() string {
	var text textbuf.Buffer
	text.Str("Public pages reached by ").Str(r.Subject).Str(" (files: ").Int(int64(r.Files)).Str(")\n")
	text.Str("This list holds ").Str(r.Holds).Str(".\n")
	for _, problem := range r.Malformed {
		text.Str("Not read, so its pages are missing: ").Str(problem).Byte('\n')
	}

	text.Str("\nFeatures that hold the change: ").Int(int64(len(r.Features))).Byte('\n')
	for _, holder := range r.Features {
		text.Str("  ").Str(holder.Feature).Str(" (files: ").Int(int64(holder.Files)).Str(")\n")
	}
	text.Str("\nOwed, the pages a closure answers for: ").Int(int64(len(r.Owed))).Byte('\n')
	for index := range r.Owed {
		writePage(&text, &r.Owed[index])
	}
	text.Str("\nTo read: ").Int(int64(len(r.ToRead))).Byte('\n')
	for index := range r.ToRead {
		writePage(&text, &r.ToRead[index])
	}
	if !r.WikiRead {
		text.Str("\nThe wiki was not read, so its pages are unknown: ").Str(r.WikiProblem).Byte('\n')
		return text.String()
	}
	text.Str("\nWiki, the pages that follow one this change edited: ").Int(int64(len(r.Wiki))).Byte('\n')
	for _, page := range r.Wiki {
		text.Str("  ").Str(page.Path).Str(": follows ")
		for index, followed := range page.Follows {
			if index != 0 {
				text.Str(", ")
			}
			text.Str(followed)
		}
		text.Byte('\n')
	}
	return text.String()
}

// writePage writes the line of one page. Its declarations come first and are
// all named, then its links.
func writePage(text *textbuf.Buffer, page *docreach.Page) {
	text.Str("  ").Str(page.Path)
	if page.Changed {
		text.Str(" (changed): ")
	} else {
		text.Str(" (not changed): ")
	}
	links := 0
	for index := range page.Ties {
		if page.Ties[index].IsLink() {
			links++
			if links > linksNamed {
				continue
			}
		}
		if index != 0 {
			text.Str("; ")
		}
		text.Str(page.Ties[index].String())
	}
	if links > linksNamed {
		text.Str("; and ").Int(int64(links - linksNamed)).Str(" more source links")
	}
	text.Byte('\n')
}
