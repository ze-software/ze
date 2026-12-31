// Design: docs/contributing/committing.md -- the gates ./le commit create runs
// Overview: newsfragment.go -- the news-fragment gate, which asks a closure's fragment for these answers
// Detail: newsowed.go -- the owed pages these answers leave out, and the checked key
// Related: designapproval.go -- closureChangeSet, the spec's work a named page is judged against
// Related: ../site/docsmanifest.go -- the pages the website publishes, read from the tree the commit produces

package commit

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The front matter keys that say which public pages a change reached. The
// parser accepts them on every fragment; only a spec closure owes them
// (newsClosurePagesProblem), so a fragment written before them still parses.
const (
	newsKeyPages   = "pages"
	newsKeyCompare = "compare"
)

// newsNoneReason opens an answer that names nothing: `none: <reason>`.
const newsNoneReason = newsNone + ":"

const (
	// newsFeatureDirectory holds one declaration per feature. The published
	// feature status page is rendered from it.
	newsFeatureDirectory = "features/"
	// newsFeatureReadme documents that directory and declares no feature.
	newsFeatureReadme    = "README"
	newsCompareDirectory = "website/compare/"
	// newsWebsiteChanges holds the update reports and the fragments
	// themselves, which are news of a change and never its documentation.
	newsWebsiteChanges = "website/changes/"
	// newsWebsiteBlog holds articles: dated accounts, never the
	// documentation of a change.
	newsWebsiteBlog = "website/blog/"
)

const (
	// sitePublishedRef is the published website as this checkout last
	// fetched it.
	sitePublishedRef = "refs/remotes/origin/gh-pages"
	// siteRevisionFile is the published file that names the commit it was
	// generated from.
	siteRevisionFile = "data/release-roadmap.json"
	// siteManifestFile declares every documentation page the website
	// publishes from Markdown, except siteProjectPage.
	siteManifestFile = "internal/le/site/docsmanifest.go"
	// siteProjectPage has a renderer of its own (internal/le/site/project.go),
	// so no manifest row names it.
	siteProjectPage = "website/project/index.md"
)

// siteRevision matches a full commit ID, SHA-1 or SHA-256.
var siteRevision = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// newsPageAnswer is one page question a closure's fragment answers.
type newsPageAnswer struct {
	// Key is the front matter key.
	Key string
	// Asks completes "it does not say ...".
	Asks string
	// Example is a value the refusal offers.
	Example string
	// Accepts reports whether page is of the kind this key names. Whether
	// the website publishes it is SitePages' answer.
	Accepts func(page string) bool
	// Population says in words what Accepts takes.
	Population string
}

// newsPageAnswers is the one declaration of the keys that name pages.
var newsPageAnswers = []newsPageAnswer{
	{
		Key: newsKeyPages, Asks: "which published pages now describe the change",
		Example: "docs/guide/<topic>.md, website/use-cases/<name>/index.md",
		Accepts: isDocumentationPage, Population: "a page under docs/ or website/ (" + newsWebsiteChanges +
			" is news, " + newsWebsiteBlog + " holds articles, and " + newsKeyCompare + " names the pages under " +
			newsCompareDirectory + ")",
	},
	{
		Key: newsKeyCompare, Asks: "which pages comparing Ze with other router software changed",
		Example: newsCompareDirectory + "nos.md",
		Accepts: isComparisonPage, Population: "a page under " + newsCompareDirectory +
			" (docs/comparison.md is not published: update " + newsCompareDirectory + "bgp.md beside it, and name that)",
	},
}

// newsClosurePagesProblem judges what a closing spec's fragment says about the
// public pages, and answers a refusal naming every missing or false answer
// with its fix. Each answer is a value or `none: <reason>`:
//
//   - feature names a declaration the tree holds, so a new feature cannot
//     close without its entry on the feature status page;
//   - each path under pages and compare is a page of the right kind, present
//     in the tree, published by the website, and changed by this spec's work
//     or under its umbrella, because a page nobody can open, or one the work never touched, tells no
//     operator about the change;
//   - each owed page the work left alone is under checked, or named by the
//     reason of a none (newsOwedPages).
//
// changed is the spec's whole change set (closureChangeSet). credited is that of its
// umbrella (umbrellaChangeSet): it proves that a named page was updated, and adds no
// page that the closure owes.
func newsClosurePagesProblem(root, tree string, fragment *newsFragment, changed, credited []string) error {
	reach, err := newNewsReach(root, tree, changed, credited)
	if err != nil {
		return err
	}
	var problems []string
	problem, err := newsFeatureProblem(root, tree, fragment.featureAnswer)
	if err != nil {
		return err
	}
	featureKnown := problem == ""
	if problem != "" {
		problems = append(problems, problem)
	}
	for index := range newsPageAnswers {
		answer := &newsPageAnswers[index]
		found, err := newsPagesProblems(reach, answer, fragment.pageAnswers[answer.Key])
		if err != nil {
			return err
		}
		problems = append(problems, found...)
	}
	owed, err := newsOwedPages(reach, fragment, featureKnown)
	if err != nil {
		return err
	}
	problems = append(problems, owed.Problems...)
	if len(problems) == 0 {
		return nil
	}
	return errors.New("news fragment " + fragment.path + " is refused, because closing a spec states which public pages " +
		"its change reached: " + strings.Join(problems, "; ") + " (the format: " + newsFragmentReadme + ")" + owed.Details)
}

// newsFeatureProblem answers why value is no feature answer, or "".
func newsFeatureProblem(root, tree, value string) (string, error) {
	fix := "write `" + newsKeyFeature + ": <id>` for the declaration " + newsFeatureDirectory +
		"<id>.md the change belongs to, adding that file when the feature is new, or `" +
		newsKeyFeature + ": " + newsNoneReason + " <reason>`"
	if value == "" {
		return "it does not say which feature the change belongs to: " + fix, nil
	}
	if none, problem := newsNoneAnswer(newsKeyFeature, value); none {
		return problem, nil
	}
	if value == newsFeatureReadme {
		return newsKeyFeature + " names the page that explains " + newsFeatureDirectory + ", not a feature: " + fix, nil
	}
	if !plainStem(value) {
		return newsKeyFeature + " " + strconv.Quote(value) + " is not one feature id: " + fix, nil
	}
	path := newsFeatureDirectory + value + ".md"
	_, present, problem := committedText(root, tree, path)
	if problem != "" {
		return "", couldNotRun(errors.New("read feature declaration " + path + ": " + problem))
	}
	if present {
		return "", nil
	}
	return newsKeyFeature + " " + strconv.Quote(value) + " has no declaration " + path +
		" in the tree this commit produces: " + fix, nil
}

// newsPagesProblems answers every reason value is no answer to one page
// question.
func newsPagesProblems(reach *newsReach, answer *newsPageAnswer, value string) ([]string, error) {
	fix := "write `" + answer.Key + ": " + answer.Example + "`, or `" + answer.Key + ": " + newsNoneReason + " <reason>`"
	if value == "" {
		return []string{"it does not say " + answer.Asks + ": " + fix}, nil
	}
	if none, problem := newsNoneAnswer(answer.Key, value); none {
		if problem != "" {
			return []string{problem}, nil
		}
		return nil, nil
	}
	published, err := reach.sitePages()
	if err != nil {
		return nil, err
	}
	var problems []string
	for item := range strings.SplitSeq(value, ",") {
		page := strings.TrimSpace(item)
		if page == "" {
			problems = append(problems, answer.Key+" has an empty entry: remove the extra comma")
			continue
		}
		if !answer.Accepts(page) {
			problems = append(problems, answer.Key+" names "+strconv.Quote(page)+", which is not "+answer.Population+": "+fix)
			continue
		}
		_, present, problem := committedText(reach.root, reach.tree, page)
		if problem != "" {
			return nil, couldNotRun(errors.New("read page " + page + ": " + problem))
		}
		if !present {
			problems = append(problems, answer.Key+" names "+page+", which the tree this commit produces does not hold: "+
				"carry the page in commit A, correct its path, or remove it from the list")
			continue
		}
		if !published(page) {
			problems = append(problems, answer.Key+" names "+page+", which the website does not publish, so no visitor can "+
				"open it: add its row to "+siteManifestFile+" in commit A, or name the published page")
			continue
		}
		if !reach.updated(page) {
			problems = append(problems, answer.Key+" names "+page+", which no work of this spec changed: update the page in "+
				"commit A, or, when other work already described this change there, write `"+answer.Key+": "+newsNoneReason+
				" "+page+" was updated by <commit or spec>`; when the key names other pages too, move this one to `"+
				newsKeyChecked+": "+page+"`")
		}
	}
	return problems, nil
}

// SitePages answers which documentation pages the website publishes from
// tree. A Markdown page is published when siteManifestFile names it as a
// Source, written from the checkout root or, in the docs table, relative to
// docs/. siteProjectPage and an index.html under website/ need no row.
//
// The declaration is read from tree rather than from the linked site package,
// because the running le was built from an earlier commit and would refuse a
// page whose row commit A adds.
func SitePages(root, tree string) (func(page string) bool, error) {
	text, present, problem := committedText(root, tree, siteManifestFile)
	if problem != "" {
		return nil, couldNotRun(errors.New("read " + siteManifestFile + ": " + problem))
	}
	if !present {
		return nil, couldNotRun(errors.New(siteManifestFile + " is absent from the tree this commit produces, " +
			"and it declares the pages the website publishes"))
	}
	file, err := parser.ParseFile(token.NewFileSet(), siteManifestFile, text, parser.SkipObjectResolution)
	if err != nil {
		return nil, couldNotRun(errors.New("read the pages the website publishes: " + err.Error()))
	}
	sources := map[string]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		if field, isField := node.(*ast.KeyValueExpr); isField {
			if source, found := literalSource(field); found {
				sources[source] = true
			}
		}
		return true
	})
	if len(sources) == 0 {
		return nil, couldNotRun(errors.New(siteManifestFile + " names no Source, so the published pages are unknown"))
	}
	return func(page string) bool {
		if sources[page] {
			return true
		}
		if relative, isDocs := strings.CutPrefix(page, "docs/"); isDocs {
			return sources[relative]
		}
		return page == siteProjectPage || strings.HasSuffix(page, "/index.html")
	}, nil
}

// literalSource answers the string a `Source: "<path>"` field holds, and false
// for any other field.
func literalSource(field *ast.KeyValueExpr) (string, bool) {
	key, named := field.Key.(*ast.Ident)
	if !named {
		return "", false
	}
	if key.Name != "Source" {
		return "", false
	}
	value, literal := field.Value.(*ast.BasicLit)
	if !literal {
		return "", false
	}
	source, err := strconv.Unquote(value.Value)
	return source, err == nil
}

// newsNoneAnswer reports whether value declines a question, and why it is
// refused when it gives no reason.
func newsNoneAnswer(key, value string) (bool, string) {
	head, reason, _ := strings.Cut(value, ":")
	if !newsReadsNone(strings.TrimSpace(head)) {
		return false, ""
	}
	if strings.TrimSpace(reason) != "" {
		return true, ""
	}
	return true, key + " says " + newsNone + " with no reason: write `" + key + ": " + newsNoneReason + " <reason>`"
}

// isDocumentationPage reports whether page may describe a change to a reader
// of the documentation or the website. News, articles and comparison pages
// have their own places.
func isDocumentationPage(page string) bool {
	for _, elsewhere := range []string{newsWebsiteChanges, newsWebsiteBlog, newsCompareDirectory} {
		if strings.HasPrefix(page, elsewhere) {
			return false
		}
	}
	if strings.HasPrefix(page, "docs/") {
		return strings.HasSuffix(page, ".md")
	}
	if !strings.HasPrefix(page, "website/") {
		return false
	}
	return strings.HasSuffix(page, ".md") || strings.HasSuffix(page, ".html")
}

// isComparisonPage reports whether page compares Ze with other software.
func isComparisonPage(page string) bool {
	return strings.HasPrefix(page, newsCompareDirectory) && strings.HasSuffix(page, ".md")
}

// sitePendingReport says what waits for the website's next publication: the
// news fragments held by tree, the tree the closure produces, and absent from
// the commit the published site was generated from. The closing spec's own
// fragment, when it has one, is among them. The site is published on Thomas's
// order only, so this reports and refuses nothing.
//
// It reads the published branch as last fetched. A question git cannot answer
// is reported as unknown, never as nothing.
func sitePendingReport(root, tree string) string {
	text, err := gitOutput(root, "show", sitePublishedRef+":"+siteRevisionFile)
	if err != nil {
		return "unknown: the published site could not be read; run git fetch origin gh-pages (" + err.Error() + ")"
	}
	var published struct {
		Revision string `json:"revision"`
	}
	if err := json.Unmarshal([]byte(text), &published); err != nil {
		return "unknown: read the published " + siteRevisionFile + ": " + err.Error()
	}
	// The file is data from another branch, so its value reaches git only as
	// a commit ID, never as an option.
	if !siteRevision.MatchString(published.Revision) {
		return "unknown: the published " + siteRevisionFile + " names no commit in its revision " +
			strconv.Quote(published.Revision)
	}
	added, err := gitOutput(root, "diff", "--no-renames", "--diff-filter=A", "--name-only", "-z",
		published.Revision, tree, "--", newsFragmentDirectory)
	if err != nil {
		return "unknown: " + err.Error()
	}
	var names []string
	for path := range strings.SplitSeq(added, "\x00") {
		if isNewsFragmentPath(path) {
			names = append(names, strings.TrimSuffix(strings.TrimPrefix(path, newsFragmentDirectory), ".md"))
		}
	}
	var report textbuf.Buffer
	report.Int(int64(len(names))).Str(" operator-visible change(s) are not on the site, generated from ").
		Str(published.Revision)
	if len(names) != 0 {
		report.Str(": ").Str(strings.Join(names, ", "))
	}
	return report.Str("; tell Thomas, who orders each publication").String()
}
