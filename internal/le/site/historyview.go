// Design: docs/architecture/site-facts.md -- one published copy of each value: a history file's view, its markers and their fill
// Related: activityhistory.go -- the text marker, and the size history that answers it on the activity page
// Related: home_release_view.go -- the countdown's view of data/release-history.json
// Related: home_interop.go -- the scenario card's view of data/interop-history.json
// Related: home_testlayers.go -- the test layer cards' view of data/test-history.json
// Related: home_rfc.go -- the RFC card's graphs, read from the view of data/rfc/history.json
//
// A history file the build derives (the countdown's, the scenario card's,
// the test layer cards')
// carries a view section: every value its page shows, as the string the page
// prints. The page names each value with a data-ze-history marker, the build
// writes the published file's value into it, and site.js writes it again from
// the file at load. The marker has three forms beside the text element
// historyValueHTML writes:
//
//	data-ze-history-<attribute>="<subject>:<field>" <attribute>=""   the value is an attribute (a path's d, a title)
//	data-ze-history-list="<subject>"                                 one row per entry of a list, cloned from its template
//	data-ze-history-file="<artifact path>"                           the file the markers inside the element read
//
// A subject is a dotted path into the view: object keys and list indexes. A
// list's first child is a <template> holding one row whose markers name the
// row as <subject>.#, and its rows follow, written by the build.

package site

import (
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
)

// historyRowPlaceholder stands for a row's index in a list's template.
const historyRowPlaceholder = "#"

// The two attribute names of the marker family that carry no value of their
// own, so no attribute marker may use them.
const (
	historyListName = "list"
	historyFileName = "file"
)

// The elements that open and close a list's row template. The fill leaves a
// template as written: its markers name no row until site.js clones it.
const (
	historyTemplateOpen  = "<template>"
	historyTemplateClose = "</template>"
)

var (
	// historyAttributeMarker is the one shape the fill writes an attribute
	// into: the marker, then the attribute it names, empty.
	historyAttributeMarker = regexp.MustCompile(` data-ze-history-([a-z][a-z-]*)="([^"<>:]+):([^"<>]+)" ([a-z][a-z-]*)=""`)
	// historyListMarker marks the element whose children are a list's rows.
	historyListMarker = regexp.MustCompile(` data-ze-history-list="([^"<>:]+)"`)
	// historyFileMarker names the file the markers inside an element read.
	historyFileMarker = regexp.MustCompile(` data-ze-history-file="([^"<>:]+)"`)
	// historyAnyMarker finds an attribute of the family, in any form.
	historyAnyMarker = regexp.MustCompile(`data-ze-history[a-z-]*="`)
)

// historyAttributeHTML marks the attribute of the element being written as
// subject's field: the fill and site.js write the value into it.
func historyAttributeHTML(attribute, subject, field string) string {
	return ` data-ze-history-` + attribute + `="` + html.EscapeString(subject+":"+field) + `" ` + attribute + `=""`
}

// historyListHTML marks the element being written as the list subject names.
func historyListHTML(subject string) string {
	return ` data-ze-history-` + historyListName + `="` + html.EscapeString(subject) + `"`
}

// historyFileHTML marks the element being written as reading artifact, a
// history file the build publishes with a view section.
func historyFileHTML(artifact string) string {
	return ` data-ze-history-` + historyFileName + `="` + html.EscapeString(artifact) + `"`
}

// historySegment is a run of a page either outside every row template or one
// whole outermost template.
type historySegment struct {
	text     string
	template bool
}

// historySegments splits a page at its outermost row templates. A template may
// hold another, the template of a list inside a row.
func historySegments(page string) ([]historySegment, error) {
	var segments []historySegment
	start, cursor, depth := 0, 0, 0
	for {
		open := strings.Index(page[cursor:], historyTemplateOpen)
		closing := strings.Index(page[cursor:], historyTemplateClose)
		if closing < 0 {
			break
		}
		if open >= 0 && open < closing {
			if depth == 0 {
				segments = append(segments, historySegment{text: page[start : cursor+open]})
				start = cursor + open
			}
			depth++
			cursor += open + len(historyTemplateOpen)
			continue
		}
		if depth == 0 {
			return nil, errors.New("a row template closes without opening, so the history fill cannot tell a row template from a row; " +
				"write each list's template as <template>...</template> (internal/le/site/historyview.go)")
		}
		depth--
		cursor += closing + len(historyTemplateClose)
		if depth == 0 {
			segments = append(segments, historySegment{text: page[start:cursor], template: true})
			start = cursor
		}
	}
	if depth != 0 {
		return nil, errors.New("a row template opens and never closes, so the history fill would leave the rest of the page unfilled; " +
			"close it with </template> (internal/le/site/historyview.go)")
	}
	if strings.Contains(page[cursor:], historyTemplateOpen) {
		return nil, errors.New("a row template opens and never closes, so the history fill would leave the rest of the page unfilled; " +
			"close it with </template> (internal/le/site/historyview.go)")
	}
	return append(segments, historySegment{text: page[start:]}), nil
}

// historyWellFormedAttribute answers whether an attribute marker names the
// attribute that follows it, and neither of the two names that carry no value.
func historyWellFormedAttribute(match []string) bool {
	if match[1] != match[4] {
		return false
	}
	if match[1] == historyListName {
		return false
	}
	return match[1] != historyFileName
}

// historyFill writes a value inside every history marker of a page outside its
// row templates: value answers a text or an attribute marker, and list accepts
// or refuses a list marker. It refuses the page when a marker is misshapen or
// names something the file cannot answer. It runs once over a page: a filled
// marker is no longer in the shape it fills.
func historyFill(page string, value func(subject, field string) (string, error), list func(subject string) error) (string, error) {
	if err := historyStrayMarker(page); err != nil {
		return "", err
	}
	segments, err := historySegments(page)
	if err != nil {
		return "", err
	}
	var filled strings.Builder
	var failure error
	for _, segment := range segments {
		if segment.template {
			filled.WriteString(segment.text)
			continue
		}
		for _, match := range historyListMarker.FindAllStringSubmatch(segment.text, -1) {
			if err := list(html.UnescapeString(match[1])); err != nil {
				failure = errors.Join(failure, err)
			}
		}
		text := historyValueElement.ReplaceAllStringFunc(segment.text, func(element string) string {
			match := historyValueElement.FindStringSubmatch(element)
			answer, err := value(html.UnescapeString(match[1]), html.UnescapeString(match[2]))
			if err != nil {
				failure = errors.Join(failure, err)
				return element
			}
			closing := strings.LastIndexByte(element, '<')
			return element[:closing] + html.EscapeString(answer) + element[closing:]
		})
		text = historyAttributeMarker.ReplaceAllStringFunc(text, func(marker string) string {
			match := historyAttributeMarker.FindStringSubmatch(marker)
			answer, err := value(html.UnescapeString(match[2]), html.UnescapeString(match[3]))
			if err != nil {
				failure = errors.Join(failure, err)
				return marker
			}
			return marker[:len(marker)-1] + html.EscapeString(answer) + `"`
		})
		filled.WriteString(text)
	}
	if failure != nil {
		return "", failure
	}
	return filled.String(), nil
}

// historyView answers a page's markers from the view section of one history
// file, as the build published it.
type historyView struct {
	// artifact is the file's path in the artifact, which a refusal names.
	artifact string
	// view is the file's view section, decoded.
	view map[string]any
}

// readHistoryView reads back the view section of a history file this build
// published, so the value the build writes into a page is the file's own and
// never a second derivation.
func readHistoryView(output, artifact string) (historyView, error) {
	var published struct {
		View map[string]any `json:"view"`
	}
	if err := readArtifactJSON(output, artifact, &published); err != nil {
		return historyView{}, err
	}
	if published.View == nil {
		return historyView{}, fmt.Errorf("%s was published without a view section, so its page has no value to show; "+
			"report this site build defect (internal/le/site/historyview.go)", artifact)
	}
	return historyView{artifact: artifact, view: published.View}, nil
}

// node answers what the view holds at subject, a dotted path of object keys
// and list indexes.
func (v historyView) node(subject string) (any, error) {
	var node any = v.view
	for key := range strings.SplitSeq(subject, ".") {
		switch held := node.(type) {
		case map[string]any:
			next, present := held[key]
			if !present {
				return nil, fmt.Errorf("the view holds no %q on the way to %q", key, subject)
			}
			node = next
		case []any:
			index, err := strconv.Atoi(key)
			if err != nil {
				return nil, fmt.Errorf("%q, on the way to %q, is not the index of a row", key, subject)
			}
			if index < 0 {
				return nil, fmt.Errorf("%q, on the way to %q, is not the index of a row", key, subject)
			}
			if index >= len(held) {
				return nil, fmt.Errorf("the list on the way to %q holds %d rows, so it has no row %d", subject, len(held), index)
			}
			node = held[index]
		default:
			// The view is decoded JSON, so anything else is a value: a string, a
			// number, a boolean or null, which holds nothing under a key.
			return nil, fmt.Errorf("%q, on the way to %q, is under a value, which holds nothing", key, subject)
		}
	}
	return node, nil
}

// value answers the text a marker naming subject and field holds. Every value
// of a view is a string, the text the page prints.
func (v historyView) value(subject, field string) (string, error) {
	node, err := v.node(subject)
	if err != nil {
		return "", v.refusal(subject+":"+field, err)
	}
	group, grouped := node.(map[string]any)
	if !grouped {
		return "", v.refusal(subject+":"+field, fmt.Errorf("%q is not a group of values", subject))
	}
	held, present := group[field]
	if !present {
		return "", v.refusal(subject+":"+field, fmt.Errorf("%q holds no %q", subject, field))
	}
	text, printed := held.(string)
	if !printed {
		return "", v.refusal(subject+":"+field, fmt.Errorf("%q of %q is not a string, the text a page prints", field, subject))
	}
	return text, nil
}

// list accepts a list marker whose subject is a list of the view.
func (v historyView) list(subject string) error {
	node, err := v.node(subject)
	if err != nil {
		return v.refusal(subject, err)
	}
	if _, listed := node.([]any); !listed {
		return v.refusal(subject, fmt.Errorf("%q is not a list", subject))
	}
	return nil
}

// refusal names the marker the build cannot fill, the file and why.
func (v historyView) refusal(marker string, cause error) error {
	return fmt.Errorf("a page marks a value data-ze-history %q, which the view of %s cannot answer: %w; "+
		"name a value the build writes into that view, or add it to the view (internal/le/site/historyview.go)", marker, v.artifact, cause)
}

// fillHTML writes the published file's value inside every history marker of a
// page fragment, refusing a marker the view cannot answer.
func (v historyView) fillHTML(fragment string) (string, error) {
	return historyFill(fragment, v.value, v.list)
}
