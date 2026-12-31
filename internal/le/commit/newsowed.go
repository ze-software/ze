// Design: docs/contributing/committing.md -- the gates ./le commit create runs
// Overview: newspages.go -- the page answers of a closure's fragment, which calls this for the pages they leave out
// Detail: newsreport.go -- what a closure prints about the pages no gate asks about
// Related: ../doc/reach/reach.go -- Derive, which ties a page to a change
//
// newsowed.go asks a closure's fragment about each page that describes what
// the spec's work changed and that the work left alone. The page is updated,
// or the fragment says that somebody read it.

package commit

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
	docreach "github.com/ze-software/ze/internal/le/doc/reach"
	"github.com/ze-software/ze/internal/le/feature"
	"github.com/ze-software/ze/internal/le/repo/objects"
)

// newsKeyChecked names the owed pages somebody read against the change and
// found still right. It is optional.
const newsKeyChecked = "checked"

// newsComparisonData holds the data the tables of the comparison pages come
// from.
const newsComparisonData = "website/data/comparisons/"

// newsTiesMax bounds the ties one line of a page names. The rest are counted.
const newsTiesMax = 3

// newsReach reads what decides the public pages of one spec's work, from the
// tree the closure's script produces and never from the working tree.
type newsReach struct {
	root    string
	tree    string
	changed []string
	// credited is the change set of the spec's umbrella, or nil (updated).
	credited []string
	// held maps each regular file of the tree to its blob.
	held map[string]string
	// dataFiles maps a comparison page to the data file it renders. It is nil
	// when the work changed no such file, because nothing then depends on it.
	dataFiles map[string]string
	// published and publishedErr are the one reading of SitePages. Both are nil
	// until a page is asked about.
	published    func(page string) bool
	publishedErr error
	// website is the website population, once websiteRead says it was read.
	website     []docindex.WebsitePage
	websiteRead bool
}

// newNewsReach lists tree, and reads the data files of the comparison pages
// when the work changed one. changed is the spec's change set, and credited that of its
// umbrella.
func newNewsReach(root, tree string, changed, credited []string) (*newsReach, error) {
	resolved, err := objects.ResolveTree(context.Background(), root, tree)
	if err != nil {
		return nil, couldNotRun(fmt.Errorf("find the tree this commit produces: %w", err))
	}
	entries, err := objects.List(context.Background(), root, resolved)
	if err != nil {
		return nil, couldNotRun(fmt.Errorf("list the pages of the tree this commit produces: %w", err))
	}
	reach := &newsReach{root: root, tree: tree, changed: changed, credited: credited, held: make(map[string]string, len(entries))}
	for _, entry := range entries {
		if entry.Regular() {
			reach.held[entry.Path] = entry.ID
		}
	}
	isComparisonData := func(path string) bool { return strings.HasPrefix(path, newsComparisonData) }
	if !slices.ContainsFunc(changed, isComparisonData) && !slices.ContainsFunc(credited, isComparisonData) {
		return reach, nil
	}
	manifest, _, problem := committedText(root, tree, docreach.ManifestFile)
	if problem != "" {
		return nil, couldNotRun(errors.New("read " + docreach.ManifestFile + ": " + problem))
	}
	constants, _, problem := committedText(root, tree, docreach.ManifestConstantsFile)
	if problem != "" {
		return nil, couldNotRun(errors.New("read " + docreach.ManifestConstantsFile + ": " + problem))
	}
	// An absent manifest is an empty text, which ComparisonData refuses.
	reach.dataFiles, err = docreach.ComparisonData(manifest, constants)
	if err != nil {
		return nil, couldNotRun(fmt.Errorf("the work changed the data of a comparison page, and which page is unknown: %w", err))
	}
	return reach, nil
}

// sitePages answers SitePages of the tree, read once.
func (r *newsReach) sitePages() (func(page string) bool, error) {
	if r.published == nil && r.publishedErr == nil {
		r.published, r.publishedErr = SitePages(r.root, r.tree)
	}
	return r.published, r.publishedErr
}

// edited reports whether the work changed page, or the data file it renders.
func (r *newsReach) edited(page string) bool {
	return r.pageIn(r.changed, page)
}

// updated reports whether page may be named as updated for this change: the work edited
// it, or a commit under the spec's umbrella did.
func (r *newsReach) updated(page string) bool {
	return r.edited(page) || r.pageIn(r.credited, page)
}

// pageIn reports whether paths holds page, or the data file it renders.
func (r *newsReach) pageIn(paths []string, page string) bool {
	if slices.Contains(paths, page) {
		return true
	}
	data, renders := r.dataFiles[page]
	return renders && slices.Contains(paths, data)
}

// pages reads each file of the tree that accept takes, by path.
func (r *newsReach) pages(accept func(path string) bool) ([]docindex.WebsitePage, error) {
	names := make([]string, 0, len(r.held))
	for name := range r.held {
		if accept(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	ids := make([]string, 0, len(names))
	for _, name := range names {
		ids = append(ids, r.held[name])
	}
	texts, err := objects.Read(context.Background(), r.root, ids)
	if err != nil {
		return nil, couldNotRun(fmt.Errorf("read the pages of the tree this commit produces: %w", err))
	}
	pages := make([]docindex.WebsitePage, 0, len(names))
	for index, name := range names {
		pages = append(pages, docindex.WebsitePage{Path: name, Text: string(texts[index])})
	}
	return pages, nil
}

// websitePages answers the website-only and comparison pages, read once.
func (r *newsReach) websitePages() ([]docindex.WebsitePage, error) {
	if r.websiteRead {
		return r.website, nil
	}
	pages, err := r.pages(docindex.IsWebsitePage)
	if err != nil {
		return nil, err
	}
	r.website, r.websiteRead = pages, true
	return pages, nil
}

// owed answers the pages a closure filed under declaration answers for: its
// Page and Docs, and each website-only or comparison page whose source link
// names a changed file, where the website publishes them. A nil declaration is
// a fragment that names no feature, which is asked about the linked pages only.
//
// What the website publishes is read once a page may be owed, and a reading
// that fails is an error, never a page nobody owes.
func (r *newsReach) owed(declaration *feature.Declaration) ([]docreach.Page, error) {
	website, err := r.websitePages()
	if err != nil {
		return nil, err
	}
	var unread error
	input := docreach.Input{
		Changed: r.changed, Website: website, DataFiles: r.dataFiles,
		Published: func(page string) bool {
			published, err := r.sitePages()
			if err != nil {
				unread = err
				return false
			}
			return published(page)
		},
	}
	if declaration != nil {
		input.Declarations = []feature.Declaration{*declaration}
		input.Named = declaration.ID
	}
	answer, err := docreach.Derive(&input)
	if err != nil {
		return nil, couldNotRun(fmt.Errorf("find the pages this work reaches: %w", err))
	}
	if unread != nil {
		return nil, unread
	}
	// A declared page the tree does not hold is a generated one, which follows
	// its source, or a dead path, which ./le feature check refuses. Neither can
	// be edited here.
	return slices.DeleteFunc(answer.Owed, func(page docreach.Page) bool {
		_, held := r.held[page.Path]
		return !held
	}), nil
}

// declaration reads the declaration of one feature from the tree. problem says
// why its text declares nothing.
func (r *newsReach) declaration(id string) (declaration *feature.Declaration, problem string, err error) {
	path := newsFeatureDirectory + id + ".md"
	// An absent file is an empty text, which Parse refuses.
	text, _, unread := committedText(r.root, r.tree, path)
	if unread != "" {
		return nil, "", couldNotRun(errors.New("read feature declaration " + path + ": " + unread))
	}
	parsed, parseErr := feature.Parse(text, id, path)
	if parseErr != nil {
		return nil, parseErr.Error(), nil //nolint:nilerr // a declaration that declares nothing is an answer, given as problem
	}
	return &parsed, "", nil
}

// newsOwedQuestion is what a fragment leaves unanswered about the owed pages.
type newsOwedQuestion struct {
	// Problems is each fault on a line of the refusal.
	Problems []string
	// Details is the text after those lines: each page, and the line to write.
	Details string
}

// newsOwedPages judges the checked key of a fragment, and asks about each owed
// page that no answer covers. featureKnown says that the feature key names a
// declaration of the tree. Where it does not, that key's own refusal comes
// first, and only the linked pages are asked about.
func newsOwedPages(reach *newsReach, fragment *newsFragment, featureKnown bool) (newsOwedQuestion, error) {
	var question newsOwedQuestion
	var declaration *feature.Declaration
	if id := fragment.Feature(); featureKnown && id != "" {
		read, problem, err := reach.declaration(id)
		if err != nil {
			return question, err
		}
		if problem != "" {
			question.Problems = append(question.Problems, newsKeyFeature+" names "+id+", and the pages it owes are unknown, "+
				"because its declaration cannot be read: correct it in commit A ("+problem+")")
		}
		declaration = read
	}
	owed, err := reach.owed(declaration)
	if err != nil {
		return question, err
	}
	checked, problems, err := newsCheckedPages(reach, fragment.checked, owed)
	if err != nil {
		return question, err
	}
	question.Problems = append(question.Problems, problems...)

	var unanswered []docreach.Page
	for _, page := range owed {
		if page.Changed {
			continue
		}
		if slices.Contains(checked, page.Path) {
			continue
		}
		if newsDeclinedNaming(fragment, page.Path) {
			continue
		}
		// Updated under the umbrella, and named: an umbrella's page that the
		// fragment does not mention is still asked about.
		if reach.updated(page.Path) && newsAnswerNames(fragment, page.Path) {
			continue
		}
		unanswered = append(unanswered, page)
	}
	if len(unanswered) == 0 {
		return question, nil
	}
	var summary textbuf.Buffer
	question.Problems = append(question.Problems, summary.Str("it leaves out ").Int(int64(len(unanswered))).
		Str(" published page(s) tied to the change, which this work did not update").String())
	question.Details = newsOwedText(unanswered, checked, reach.updated)
	return question, nil
}

// newsAnswerNames reports whether pages or compare lists page.
func newsAnswerNames(fragment *newsFragment, page string) bool {
	for index := range newsPageAnswers {
		for item := range strings.SplitSeq(fragment.pageAnswers[newsPageAnswers[index].Key], ",") {
			if strings.TrimSpace(item) == page {
				return true
			}
		}
	}
	return false
}

// newsDeclinedNaming reports whether pages or compare says none with a reason
// that names page, as `none: <page> was updated by <commit or spec>` does. A
// reason that names no page answers for none.
func newsDeclinedNaming(fragment *newsFragment, page string) bool {
	for index := range newsPageAnswers {
		key := newsPageAnswers[index].Key
		value := fragment.pageAnswers[key]
		if declined, _ := newsNoneAnswer(key, value); !declined {
			continue
		}
		if newsNamesWhole(value, page) {
			return true
		}
	}
	return false
}

// newsCheckedPages reads the checked key: the pages it answers for, and why
// each other entry answers for none. Each is a published page of the tree that
// the work did not change, named once. A page the work changed belongs under
// pages or compare, so no page is under two keys.
func newsCheckedPages(reach *newsReach, value string, owed []docreach.Page) (checked, problems []string, err error) {
	if value == "" {
		return nil, nil, nil
	}
	if declined, _ := newsNoneAnswer(newsKeyChecked, value); declined {
		return nil, []string{newsKeyChecked + " says " + newsNone + ", and the key is optional: remove the line"}, nil
	}
	published, err := reach.sitePages()
	if err != nil {
		return nil, nil, err
	}
	for item := range strings.SplitSeq(value, ",") {
		page := strings.TrimSpace(item)
		if page == "" {
			problems = append(problems, newsKeyChecked+" has an empty entry: remove the extra comma")
			continue
		}
		if slices.Contains(checked, page) {
			problems = append(problems, newsKeyChecked+" names "+page+" twice: keep one")
			continue
		}
		if problem := reach.checkedProblem(page, published, owed); problem != "" {
			problems = append(problems, newsKeyChecked+" names "+page+", "+problem)
			continue
		}
		checked = append(checked, page)
	}
	return checked, problems, nil
}

// checkedProblem answers why page cannot stand under checked, with the fix, or
// "" when it can.
func (r *newsReach) checkedProblem(page string, published func(page string) bool, owed []docreach.Page) string {
	if _, held := r.held[page]; !held {
		return "which the tree this commit produces does not hold: correct its path, or remove it from the list"
	}
	// An owed page is always accepted, or its closure would have no answer.
	isPage := isDocumentationPage(page) || isComparisonPage(page) ||
		slices.ContainsFunc(owed, func(tied docreach.Page) bool { return tied.Path == page })
	if !isPage {
		return "which is no page under docs/ or website/ that describes a change: remove it from the list"
	}
	if !published(page) {
		return "which the website does not publish, so no closure is asked about it: remove it from the list"
	}
	if !r.edited(page) {
		return ""
	}
	key := newsKeyPages
	if isComparisonPage(page) {
		key = newsKeyCompare
	}
	return "which this spec's work changed: name it under " + key + ", and remove it from " + newsKeyChecked
}

// newsOwedText lists each unanswered page with what ties it to the change, and
// ends with the checked line that answers for them all, beside the entries
// already valid. updated says that a commit under the umbrella updated the page, so
// the fragment has only to name it.
func newsOwedText(unanswered []docreach.Page, checked []string, updated func(page string) bool) string {
	var text textbuf.Buffer
	names := slices.Clone(checked)
	reviewed := false
	for index := range unanswered {
		page := &unanswered[index]
		names = append(names, page.Path)
		text.Str("\n  page: ").Str(page.Path).Str("\n    tied by: ").Str(newsTiesText(page.Ties))
		if updated(page.Path) {
			text.Str("\n    fix: a commit under the umbrella updated it, so name it under " + newsKeyPages + " or " + newsKeyCompare)
		}
		reviewed = reviewed || slices.ContainsFunc(page.Ties, func(tie docreach.Tie) bool { return tie.Kind == docreach.TieDocs })
	}
	text.Str("\n  why: the website publishes each page, and it may still describe what this work changed" +
		"\n  fix: read each page against the change. When it is wrong now, update it in commit A and name it under " +
		newsKeyPages + " or " + newsKeyCompare)
	if reviewed {
		text.Str(". A change to a page of a Docs row also owes a renewed `Doc review` in that declaration")
	}
	text.Str("\n  fix: when other work already updated it, and the key names no page, write `" + newsKeyPages + ": " +
		newsNoneReason + " <page> was updated by <commit or spec>`")
	text.Str("\n  fix: when it is still right, write this as the one " + newsKeyChecked + " line of the front matter:\n    " +
		newsKeyChecked + ": ").Str(strings.Join(names, ", "))
	return text.String()
}

// newsTiesText says what ties a page to the change, at most newsTiesMax ties.
// A tie a declaration makes names its file.
func newsTiesText(ties []docreach.Tie) string {
	var text textbuf.Buffer
	for index := range ties {
		if index == newsTiesMax {
			text.Str("; and ").Int(int64(len(ties) - index)).Str(" more")
			break
		}
		if index != 0 {
			text.Str("; ")
		}
		text.Str(ties[index].String())
		if !ties[index].IsLink() {
			text.Str(" (" + newsFeatureDirectory).Str(ties[index].Feature).Str(".md)")
		}
	}
	return text.String()
}
