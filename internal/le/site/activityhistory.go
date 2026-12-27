// Design: docs/architecture/site-facts.md -- one published copy of each value: the history files' text marker
// Related: drawn_activity.go -- links the published size history, which its script reads
// Related: historyview.go -- the other forms of the marker, and the fill that answers them all
// Related: history/file.go -- ReadHistory, the one reader of website/data/repo-history.json

package site

import (
	"errors"
	"html"
	"regexp"
	"strings"

	sitehistory "github.com/ze-software/ze/internal/le/site/history"
)

// historyDataFile is where the build publishes the size history inside the
// artifact. The build stages every published file of the website sources at
// its own path, so the artifact path is the file's path under website/.
var historyDataFile = strings.TrimPrefix(sitehistory.HistoryFile, "website/")

// historyValueElement is the one shape the fill writes into: the element
// historyValueHTML writes, empty.
var historyValueElement = regexp.MustCompile(`<span data-ze-history="([^"<>:]+):([^"<>]+)"></span>`)

// historyValueHTML is an element the fill and site.js write subject's field
// into. A subject is a dotted path into the view of a history file
// (historyview.go).
func historyValueHTML(subject, field string) string {
	return `<span data-ze-history="` + html.EscapeString(subject+":"+field) + `"></span>`
}

// historyStrayMarker refuses a history marker the fill cannot reach: an
// element carrying an attribute of the family but not written in the exact
// shape of historyValueHTML, historyAttributeHTML, historyListHTML or
// historyFileHTML (another attribute between, another tag, text or a value
// already inside it, an attribute marker followed by another attribute). The
// fill would leave it as it stands, with no refusal.
func historyStrayMarker(page string) error {
	rest := historyValueElement.ReplaceAllString(page, "")
	rest = historyAttributeMarker.ReplaceAllStringFunc(rest, func(marker string) string {
		if historyWellFormedAttribute(historyAttributeMarker.FindStringSubmatch(marker)) {
			return ""
		}
		return marker
	})
	rest = historyListMarker.ReplaceAllString(rest, "")
	rest = historyFileMarker.ReplaceAllString(rest, "")
	found := historyAnyMarker.FindStringIndex(rest)
	if found == nil {
		return nil
	}
	at := found[0]
	end := min(len(rest), at+120)
	return errors.New("a data-ze-history element is not in the shape the build fills, so it would publish without its history file's value: " +
		rest[max(0, at-40):end] + "; write it with historyValueHTML, historyAttributeHTML, historyListHTML or historyFileHTML " +
		"(internal/le/site/activityhistory.go, internal/le/site/historyview.go)")
}
