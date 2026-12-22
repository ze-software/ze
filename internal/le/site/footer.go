// Design: website/AI.md -- the footer carries the page publication stamp
// Related: build.go stamps the artifact, pages.go names the pages that carry one
package site

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// buildClock answers the publication time of one build. It is a variable so a
// test can state a time rather than read the wall clock, the same way
// liveCommandCatalog lets a test state a command catalog.
var buildClock = time.Now

// footerOpen and footerClose are the tags that bound the footer element of an
// authored page.
const (
	footerOpen  = "<footer>"
	footerClose = "</footer>"
)

// footerBlock answers where the whole footer element of an authored page lies,
// from the indentation of its opening tag to the end of its closing tag, and
// false when the page carries none. Footer markup never nests a second footer,
// so the first closing tag ends the first opening one and no balanced-tag
// count is needed.
//
// It answers what `(?s)[ \t]*<footer>.*?</footer>` matched first, found by
// searching for the tags: the leading indentation gave that pattern no literal
// to seek to, so it walked every byte of every page up to the footer.
func footerBlock(page []byte) (start, end int, found bool) {
	open := bytes.Index(page, []byte(footerOpen))
	if open < 0 {
		return 0, 0, false
	}
	closing := bytes.Index(page[open+len(footerOpen):], []byte(footerClose))
	if closing < 0 {
		return 0, 0, false
	}
	start = open
	for start > 0 && (page[start-1] == ' ' || page[start-1] == '\t') {
		start--
	}
	return start, open + len(footerOpen) + closing + len(footerClose), true
}

// footerStampPrefix through footerTimeLayout define the single footer stamp
// format written by footerHTML and reconciled by reconcileStamp.
const (
	footerStampPrefix  = `<span class="footer-published">`
	footerStampSuffix  = `</span>`
	footerPublishedTag = "Published "
	footerUpdatedSep   = " · Updated "
	footerDateLayout   = "2 January 2006"
	footerTimeLayout   = "2 January 2006 15:04 UTC"
)

// publicationStamp matches the one span a page carries the stamp in.
// carryPublicationStamps finds the stamp by this markup, so footerHTML must
// keep writing the span exactly as it is written here.
var publicationStamp = regexp.MustCompile(`<span class="footer-published">[^<]*</span>`)

// articlePublishedMeta matches the Open Graph publication date emitted for blog
// articles, used when reconciling footer stamps so articles never show a
// rebuild date as their original publication date.
var articlePublishedMeta = regexp.MustCompile(`<meta property="article:published_time" content="([0-9]{4}-[0-9]{2}-[0-9]{2})" />`)

// publishedDisplay formats a publication time the way a reader sees it in the
// footer. The footer prints UTC, so the time is converted rather than trusted
// to already be there: a page that says UTC over a local clock reading states a
// wrong published fact.
func publishedDisplay(published time.Time) string {
	return published.UTC().Format(footerTimeLayout)
}

// pageRoot answers the relative prefix that reaches the site root from a page,
// given the page's artifact-relative HTML path. The root page gets the empty
// prefix, so a link from it spells no leading "./".
func pageRoot(htmlPath string) string {
	directory := path.Dir(filepath.ToSlash(htmlPath))
	if directory == "." || directory == "" {
		return ""
	}
	return strings.Repeat("../", strings.Count(directory, "/")+1)
}

// firstCopyrightYear is the year of Ze's first commit, where the copyright
// line starts.
const firstCopyrightYear = "2025"

// footerHTML renders the whole footer for a page at the given root prefix: the
// copyright line, the license line, the legal notice link and the publication
// stamp. The footer is not a sitemap and not a second call to action, so
// nothing else belongs in it.
//
// The copyright line ends at the year the page was published, read in UTC like
// the stamp beside it, so the two never name different years.
func footerHTML(root string, published time.Time) string {
	return "        <footer>\n" +
		"            <div class=\"footer-inner\">\n" +
		"                <div class=\"footer-bottom\">\n" +
		"                    <span class=\"footer-copyright\">© " + firstCopyrightYear + "-" + strconv.Itoa(published.UTC().Year()) + " Thomas Mangin.</span>\n" +
		"                    <a href=\"" + html.EscapeString(root+"license/") + "\">Ze is AGPLv3 open source.</a>\n" +
		"                    <a href=\"" + html.EscapeString(root+"legal/") + "\">Legal notice</a>\n" +
		"                    " + string(formatFooterStamp(publishedDisplay(published), "")) + "\n" +
		"                </div>\n" +
		"            </div>\n" +
		"        </footer>"
}

// patchFooter replaces the footer of an already authored page with a freshly
// built one. It reports whether the page carried a footer to replace: a page
// without one is left as it is, and stampArtifact counts it.
func patchFooter(page []byte, root string, published time.Time) ([]byte, bool) {
	start, end, found := footerBlock(page)
	if !found {
		return page, false
	}
	replacement := footerHTML(root, published)
	patched := make([]byte, 0, len(page)-(end-start)+len(replacement))
	patched = append(patched, page[:start]...)
	patched = append(patched, replacement...)
	patched = append(patched, page[end:]...)
	return patched, true
}

// stampArtifact writes this build's publication stamp into every public page of
// the artifact, and answers the pages that carry no footer to stamp.
//
// The stamp is written into every page, including the pages this build did not
// otherwise change. carryPublicationStamps then gives an unchanged page its
// previous stamp back, so the line reads as when that page last changed rather
// than as when a build last ran.
func stampArtifact(root string, published time.Time) ([]string, error) {
	pages, err := pageRegistry(root)
	if err != nil {
		return nil, err
	}
	var unstamped []string
	for _, page := range pages {
		name := filepath.Join(root, filepath.FromSlash(page.HTML))
		content, readErr := os.ReadFile(name) //nolint:gosec // a site build reads the artifact it just wrote
		if readErr != nil {
			return nil, readErr
		}
		patched, found := patchFooter(content, pageRoot(page.HTML), published)
		if !found {
			unstamped = append(unstamped, page.HTML)
			continue
		}
		if bytes.Equal(patched, content) {
			continue
		}
		if err := writeAtomicFile(name, patched, 0o644); err != nil {
			return nil, err
		}
	}
	return unstamped, nil
}

// carryPublicationStamps reconciles every page's footer stamp against the
// previously published artifact and answers how many unchanged stamps it
// carried.
//
// An unchanged page keeps its previous stamp so a rebuild touching three pages
// does not rewrite timestamps across the whole site. An updated page keeps its
// original publication date or time alongside the new update timestamp. When
// previous is empty, blog articles still reconcile against their published_time
// metadata so an older article built from scratch does not claim today as its
// publication date.
func carryPublicationStamps(previous, next string) (int, error) {
	carried := 0
	err := filepath.WalkDir(next, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == gitMetadataDir {
				return filepath.SkipDir
			}
			relative, err := filepath.Rel(next, name)
			if err != nil {
				return err
			}
			if isReleaseDirectory(filepath.ToSlash(relative)) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if filepath.Ext(name) != htmlExtension {
			return nil
		}
		relative, err := filepath.Rel(next, name)
		if err != nil {
			return err
		}
		fresh, err := os.ReadFile(name) //nolint:gosec // a site build reads the artifact it just wrote
		if err != nil {
			return err
		}
		var published []byte
		if previous != "" {
			published, err = previousPage(previous, relative)
			if err != nil {
				return err
			}
		}
		rewritten, changed, wasCarried := reconcileStamp(published, fresh)
		if changed {
			if err := writeAtomicFile(name, rewritten, 0o644); err != nil {
				return err
			}
			if wasCarried {
				carried++
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("carry publication stamps: %w", err)
	}
	return carried, nil
}

// previousPage keeps the original publication date across the first move to
// the versioned directory. A later build always uses the versioned page.
func previousPage(root, relative string) ([]byte, error) {
	page, err := publishedPage(filepath.Join(root, relative))
	if err != nil {
		return nil, err
	}
	if page != nil {
		return page, nil
	}
	current := "/" + filepath.ToSlash(relative)
	logical := logicalRoute(current)
	if logical == current {
		return nil, nil
	}
	name := filepath.FromSlash(strings.TrimPrefix(logical, "/"))
	preview, err := publishedPage(filepath.Join(root, documentationBranch, name))
	if err != nil {
		return nil, err
	}
	if preview != nil {
		return preview, nil
	}
	return publishedPage(filepath.Join(root, name))
}

// publishedPage reads one page of the previously published artifact. A page
// that is absent, or that is a symlink rather than a file, answers nil: it has
// no stamp to carry and is not an error.
func publishedPage(name string) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil {
		// refuse-by-default: guards carryPublicationStamps -- an absent previous page has no stamp to carry
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil
	}
	return os.ReadFile(name) //nolint:gosec // a site build reads the artifact it last published
}

// parseFooterStamp extracts the Published and optional Updated texts from one
// footer stamp span.
func parseFooterStamp(stamp []byte) (published, updated string, ok bool) {
	inner, hasPrefix := strings.CutPrefix(string(stamp), footerStampPrefix)
	if !hasPrefix {
		return "", "", false
	}
	inner, hasSuffix := strings.CutSuffix(inner, footerStampSuffix)
	if !hasSuffix {
		return "", "", false
	}
	body, hasTag := strings.CutPrefix(inner, footerPublishedTag)
	if !hasTag {
		return "", "", false
	}
	pub, upd, hasUpdated := strings.Cut(body, footerUpdatedSep)
	if pub == "" {
		return "", "", false
	}
	if hasUpdated {
		if upd == "" {
			return "", "", false
		}
		return pub, upd, true
	}
	return pub, "", true
}

// formatFooterStamp formats a footer stamp span, omitting the Updated clause
// when updated is empty or identical to published.
func formatFooterStamp(published, updated string) []byte {
	var tb textbuf.Buffer
	tb.Str(footerStampPrefix).Str(footerPublishedTag).Str(html.EscapeString(published))
	if updated != "" {
		if updated != published {
			tb.Str(footerUpdatedSep).Str(html.EscapeString(updated))
		}
	}
	tb.Str(footerStampSuffix)
	return []byte(tb.String())
}

// parseStampDate parses a footer timestamp or date-only string and returns its
// UTC calendar date at midnight.
func parseStampDate(text string) (time.Time, bool) {
	parsed, err := time.Parse(footerTimeLayout, text)
	if err != nil {
		parsed, err = time.Parse(footerDateLayout, text)
		if err != nil {
			return time.Time{}, false
		}
	}
	return time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC), true
}

// articlePublishedDate extracts the UTC calendar date from an article's
// Open Graph article:published_time meta tag.
func articlePublishedDate(page []byte) (time.Time, bool) {
	match := articlePublishedMeta.FindSubmatch(page)
	if len(match) != 2 {
		return time.Time{}, false
	}
	parsed, err := time.Parse(time.DateOnly, string(match[1]))
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC), true
}

// reconcileStamp preserves original publication timestamps and records update
// timestamps in the footer. Unchanged pages carry their previous stamp verbatim
// (unless an article's stored Published day disagrees with its article metadata,
// in which case the stamp is repaired). Updated pages keep their original
// publication date or time alongside the new update timestamp.
func reconcileStamp(previous, fresh []byte) (rewritten []byte, changed, carried bool) {
	freshStamps := publicationStamp.FindAll(fresh, -1)
	if len(freshStamps) != 1 {
		return nil, false, false
	}
	nowText, _, ok := parseFooterStamp(freshStamps[0])
	if !ok {
		return nil, false, false
	}
	articleDate, hasArticleDate := articlePublishedDate(fresh)

	var (
		prevStamp []byte
		prevPub   string
		prevUpd   string
		hasPrev   bool
	)
	if previous != nil {
		prevStamps := publicationStamp.FindAll(previous, -1)
		if len(prevStamps) == 1 {
			if pub, upd, parsed := parseFooterStamp(prevStamps[0]); parsed {
				prevStamp = prevStamps[0]
				prevPub = pub
				prevUpd = upd
				hasPrev = true
			}
		}
	}

	if hasPrev {
		sameBody := bytes.Equal(
			publicationStamp.ReplaceAllLiteral(previous, nil),
			publicationStamp.ReplaceAllLiteral(fresh, nil),
		)
		if sameBody {
			return reconcileUnchangedStamp(fresh, prevStamp, freshStamps[0], prevPub, prevUpd, articleDate, hasArticleDate)
		}
	}
	return reconcileUpdatedStamp(fresh, freshStamps[0], nowText, prevPub, hasPrev, articleDate, hasArticleDate)
}

func reconcileUnchangedStamp(fresh, prevStamp, freshStamp []byte, prevPub, prevUpd string, articleDate time.Time, hasArticleDate bool) (rewritten []byte, changed, carried bool) {
	if hasArticleDate {
		prevPubDay, dayOK := parseStampDate(prevPub)
		mismatch := !dayOK
		if dayOK {
			mismatch = !prevPubDay.Equal(articleDate)
		}
		if mismatch {
			latest := prevPub
			if prevUpd != "" {
				latest = prevUpd
			}
			wantStamp := formatFooterStamp(articleDate.Format(footerDateLayout), latest)
			if bytes.Equal(wantStamp, freshStamp) {
				return nil, false, false
			}
			return publicationStamp.ReplaceAllLiteral(fresh, wantStamp), true, false
		}
	}
	if bytes.Equal(prevStamp, freshStamp) {
		return nil, false, false
	}
	return publicationStamp.ReplaceAllLiteral(fresh, prevStamp), true, true
}

func reconcileUpdatedStamp(fresh, freshStamp []byte, nowText, prevPub string, hasPrev bool, articleDate time.Time, hasArticleDate bool) (rewritten []byte, changed, carried bool) {
	origPub := origPublishedLabel(nowText, prevPub, hasPrev, articleDate, hasArticleDate)
	wantStamp := formatFooterStamp(origPub, nowText)
	if bytes.Equal(wantStamp, freshStamp) {
		return nil, false, false
	}
	return publicationStamp.ReplaceAllLiteral(fresh, wantStamp), true, false
}

func origPublishedLabel(nowText, prevPub string, hasPrev bool, articleDate time.Time, hasArticleDate bool) string {
	if hasArticleDate {
		if hasPrev {
			prevPubDay, dayOK := parseStampDate(prevPub)
			if dayOK {
				if prevPubDay.Equal(articleDate) {
					return prevPub
				}
			}
			return articleDate.Format(footerDateLayout)
		}
		nowDay, dayOK := parseStampDate(nowText)
		if dayOK {
			if nowDay.Equal(articleDate) {
				return nowText
			}
		}
		return articleDate.Format(footerDateLayout)
	}
	if hasPrev {
		return prevPub
	}
	return nowText
}
