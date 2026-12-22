// Design: docs/contributing/feature-maturity.md -- every public maturity statement derives from features/*.md
// Related: datapages.go -- the /features/ catalog whose status badges link to #terminology here
// Related: docs.go -- docsProducerPages skips docs/features.md because this producer owns /reference/feature-status/
//
// Publishes /reference/feature-status/ as a structured, filterable, collapsible
// inventory grouped by subsystem, with a top #terminology section that every
// maturity badge on the site links to, formatted multi-paragraph descriptions,
// distinct Scope gaps callouts, and direct links to guides and RFC ledgers.
package site

import (
	"bytes"
	"fmt"
	"html"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/feature"
)

const (
	featureStatusProducer  = "feature-status"
	featureStatusDirectory = "reference/feature-status"
	featureStatusDest      = featureStatusDirectory + "/" + pageIndexFile
	featureStatusRoute     = "/" + featureStatusDirectory + "/"
	featureStatusRoot      = "../../"
	featureStatusSourceDoc = "features.md"
)

// featureStatusGroup collects declarations under one homepage subsystem.
type featureStatusGroup struct {
	id           string
	title        string
	declarations []*feature.Declaration
}

var (
	// standaloneSourceComment strips whole lines that hold only source anchor comments.
	standaloneSourceComment = regexp.MustCompile(`(?m)^[ \t]*(?:<!--\s*source:[^>]*-->[ \t]*)+(?:\r?\n|$)`)
	// inlineSourceComment replaces inline source anchor comments with a single space
	// so adjacent sentences never glue together.
	inlineSourceComment = regexp.MustCompile(`[ \t]*(?:<!--\s*source:[^>]*-->[ \t]*)+`)
	// spaceBeforePunct cleans any space introduced before punctuation when stripping comments.
	spaceBeforePunct = regexp.MustCompile(` +([.,;:)])`)
)

// renderFeatureStatus publishes /reference/feature-status/index.html and its
// Markdown mirror from features/*.md.
func renderFeatureStatus(paths Paths) ([]string, error) {
	declarations, err := feature.Declared(paths.Repository)
	if err != nil {
		return nil, fmt.Errorf("feature status declarations: %w", err)
	}
	catalog, err := readReleaseCatalog(paths.Source)
	if err != nil {
		return nil, err
	}
	links, err := loadPageLinks(paths.Source)
	if err != nil {
		return nil, err
	}
	manifest, err := docsLinkManifest()
	if err != nil {
		return nil, err
	}
	authored, err := authoredDocLinks(paths)
	if err != nil {
		return nil, err
	}
	maps.Copy(manifest, authored)
	tokens, err := loadSiteFactSnapshot(paths.Output)
	if err != nil {
		return nil, err
	}
	groups := groupFeatureDeclarations(declarations, &catalog)
	byID := feature.ByID(declarations)
	page := sitePage{
		Source: docsSourceRoot + featureStatusSourceDoc,
		Dest:   featureStatusDest,
		DocRel: featureStatusSourceDoc,
	}
	body, err := featureStatusBody(paths.Repository, declarations, groups, byID, page, manifest, tokens)
	if err != nil {
		return nil, err
	}
	mirror := featureStatusMirror(declarations, groups, tokens)
	mirror = rewriteDocLinksMarkdown(mirror, page.DocRel, manifest, featureStatusDirectory)
	shell := pageShell{
		Title:       "Feature status - Ze",
		Description: "Implemented features, scope gaps, test coverage, and maturity definitions derived from features/*.md.",
		Root:        featureStatusRoot,
		Path:        featureStatusDest,
		Sidebar:     pageSidebar(featureStatusRoot, featureStatusDest, links),
	}
	if err := writePublishedPage(paths.Output, featureStatusDest, shell.render(body), mirror); err != nil {
		return nil, err
	}
	return []string{featureStatusRoute}, nil
}

// groupFeatureDeclarations arranges declarations by their Subsystem in the
// order release-components.json declares (release components, then post-release
// components, then any remaining subsystem alphabetically). Within each group
// declarations are ordered alphabetically by name.
func groupFeatureDeclarations(declarations []feature.Declaration, catalog *releaseComponents) []featureStatusGroup {
	bySub := map[string][]*feature.Declaration{}
	for index := range declarations {
		d := &declarations[index]
		key := d.Subsystem
		if key == "" {
			key = "other"
		}
		bySub[key] = append(bySub[key], d)
	}
	for _, list := range bySub {
		slices.SortFunc(list, func(a, b *feature.Declaration) int {
			if cmp := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); cmp != 0 {
				return cmp
			}
			return strings.Compare(a.ID, b.ID)
		})
	}
	seen := map[string]bool{}
	var groups []featureStatusGroup
	appendGroup := func(id, title string) {
		items := bySub[id]
		if len(items) == 0 {
			return
		}
		seen[id] = true
		groups = append(groups, featureStatusGroup{id: id, title: title, declarations: items})
	}
	for index := range catalog.Release {
		c := &catalog.Release[index]
		appendGroup(c.ID, c.Title)
	}
	for index := range catalog.After {
		c := &catalog.After[index]
		appendGroup(c.ID, c.Title)
	}
	var extras []string
	for id := range bySub {
		if !seen[id] {
			extras = append(extras, id)
		}
	}
	slices.Sort(extras)
	for _, id := range extras {
		title := id
		if id == "other" {
			title = "Other"
		}
		appendGroup(id, title)
	}
	return groups
}

func featureStatusBody(
	repository string,
	declarations []feature.Declaration,
	groups []featureStatusGroup,
	byID map[string]*feature.Declaration,
	page sitePage,
	manifest map[string]string,
	tokens siteFactSnapshot,
) (string, error) {
	var supported, complete, partial, stubBacked, future int
	for index := range declarations {
		d := &declarations[index]
		switch {
		case d.Scope == feature.ScopeFuture:
			future++
		case d.Scope == feature.ScopeComplete && d.Level == feature.LevelSupported:
			supported++
		case d.Level == feature.LevelStubBacked:
			stubBacked++
		case d.Scope == feature.ScopePartial:
			partial++
		case d.Scope == feature.ScopeComplete:
			complete++
		}
	}
	var lead textbuf.Buffer
	lead.Int(int64(len(declarations))).Str(" declared features across ").Int(int64(len(groups))).Str(" subsystems: ")
	if supported > 0 {
		lead.Int(int64(supported)).Str(" supported · ")
	}
	lead.Int(int64(complete)).Str(" complete · ").Int(int64(partial)).Str(" partial")
	if stubBacked > 0 {
		lead.Str(" · ").Int(int64(stubBacked)).Str(" stub-backed")
	}
	if future > 0 {
		lead.Str(" · ").Int(int64(future)).Str(" future")
	}
	lead.Byte('.')

	var b textbuf.Buffer
	b.Str("            <section aria-labelledby=\"feature-status-title\">\n")
	b.Str(pageHero("Feature status.", lead.String(), "Reference", ` id="feature-status-title"`, heroClasses)).Byte('\n')
	b.Str("            </section>\n")

	b.Str("<div class=\"doc-layout fs-layout\">\n")
	b.Str("<nav class=\"doc-toc\" aria-labelledby=\"fs-toc-title\"><details class=\"reading-outline\" open><summary><h2 id=\"fs-toc-title\">On this page</h2></summary><ol>\n")
	b.Str("<li><a href=\"#terminology\">Status terminology</a></li>\n")
	for _, group := range groups {
		b.Str("<li><a href=\"#sub-").Str(html.EscapeString(group.id)).Str("\">").
			Str(html.EscapeString(group.title)).Str(" <span class=\"fs-toc-count\">").
			Int(int64(len(group.declarations))).Str("</span></a></li>\n")
	}
	b.Str("</ol></details></nav>\n")

	b.Str("<div class=\"doc-body fs-main\">\n")
	writeFeatureStatusTerminology(&b)
	writeFeatureStatusControls(&b, groups, declarations)

	for _, group := range groups {
		if err := writeFeatureStatusGroup(&b, repository, group, byID, page, manifest, tokens); err != nil {
			return "", err
		}
	}

	b.Str("<div id=\"fs-empty\" class=\"catalog-empty\" hidden><h2>No matching features</h2><p>Try another search term, subsystem, status, or kind.</p><button type=\"button\" data-fs-reset>Reset filters</button></div>\n")
	b.Str("</div>\n</div>\n")
	return b.String(), nil
}

// writeFeatureStatusTerminology writes the canonical #terminology section that
// every maturity badge on the site links to.
func writeFeatureStatusTerminology(b *textbuf.Buffer) {
	b.Str("<section id=\"terminology\" class=\"fs-terminology\" aria-labelledby=\"terminology-title\">\n")
	b.Str("<h2 id=\"terminology-title\">Status terminology</h2>\n")
	b.Str("<p class=\"fs-terminology-intro\">Every feature carries two independent facts: <strong>Scope</strong> (how much of the declared feature is implemented) and <strong>Evidence level</strong> (how completely it has cleared the release verification gate). A feature that is working and complete in code remains marked <code>Experimental</code> until it passes every <code>Supported</code> criterion below.</p>\n")
	b.Str("<div class=\"fs-term-grid\">\n")

	b.Str("<div class=\"fs-term-card\">\n<h3>Scope — how much is built</h3>\n<dl>\n")
	b.Str("<div id=\"term-complete\"><dt><span class=\"fs-badge fs-badge-complete\">Complete</span></dt><dd>The full declared scope of the feature is implemented and runnable today.</dd></div>\n")
	b.Str("<div id=\"term-partial\"><dt><span class=\"fs-badge fs-badge-partial\">Partial</span></dt><dd>Implemented and usable today, with specific named scope gaps listed under the feature (shown as <code>(partial)</code> after the level).</dd></div>\n")
	b.Str("<div id=\"term-future\"><dt><span class=\"fs-badge fs-badge-future\">Future</span></dt><dd>Planned in the architecture, not shipped yet.</dd></div>\n")
	b.Str("<div id=\"term-rejected\"><dt><span class=\"fs-badge fs-badge-rejected\">Rejected</span></dt><dd>Unsupported by design.</dd></div>\n")
	b.Str("</dl>\n</div>\n")

	b.Str("<div class=\"fs-term-card\">\n<h3>Evidence level — how it is proven</h3>\n<dl>\n")
	b.Str("<div id=\"term-supported\"><dt><span class=\"fs-badge fs-badge-supported\">Supported</span></dt><dd>Every completion criterion its kind requires holds: recorded green real-path tests, recorded third-party interop for protocols, full attainable mandatory RFC proof, reviewed docs, and zero open release defect specs.</dd></div>\n")
	b.Str("<div id=\"term-experimental\"><dt><span class=\"fs-badge fs-badge-experimental\">Experimental</span></dt><dd>Implemented and reachable through its real entry point, without all <code>Supported</code> certification criteria met yet.</dd></div>\n")
	b.Str("<div id=\"term-stub-backed\"><dt><span class=\"fs-badge fs-badge-stub\">Stub-backed</span></dt><dd>Implemented, with external-dependency evidence coming from a stub harness where no live third-party peer is available. A <code>Complete</code> + <code>Stub-backed</code> feature is accepted for the first release when stronger third-party evidence cannot be produced.</dd></div>\n")
	b.Str("</dl>\n</div>\n")
	b.Str("</div>\n")

	b.Str("<details class=\"fs-criteria\">\n<summary>What <strong>Supported</strong> requires (6 automated gates)</summary>\n<ol>\n")
	b.Str("<li><strong>Real-path tests recorded green (S1):</strong> every listed functional/editor/Go test has a passing run recorded within 30 days matching the current test file hash.</li>\n")
	b.Str("<li><strong>Third-party interop recorded green (S2, protocols):</strong> every non-stub interop scenario (against FRR, BIRD, GoBGP, Teraplane, strongSwan, keepalived, freeRtr, or pmacct) has a current passing run matching the scenario tree.</li>\n")
	b.Str("<li><strong>Mandatory RFC proof (S3):</strong> every enrolled RFC has a signed-off extraction and 100% of its attainable <code>MUST</code>/<code>MUST NOT</code> requirements proven by verified discrimination records (only requirements Linux cannot provide or declined by scope are excluded).</li>\n")
	b.Str("<li><strong>Reviewed documentation (S4):</strong> a listed docs page plus a dated review no older than the latest change to the declaration or its docs.</li>\n")
	b.Str("<li><strong>Zero open release defect specs (S5):</strong> no open <code>plan/release/fixes/</code> spec naming any of the feature&#39;s components, and a defect review newer than every matching journal row.</li>\n")
	b.Str("<li><strong>Non-stub &amp; extra criteria (S6):</strong> at least one non-stub test or interop scenario, plus every feature-specific extra criterion resolved.</li>\n")
	b.Str("</ol>\n</details>\n")
	b.Str("</section>\n")
}

func writeFeatureStatusControls(b *textbuf.Buffer, groups []featureStatusGroup, declarations []feature.Declaration) {
	b.Str("<div class=\"fs-toolbar\" data-fs-toolbar>\n")
	b.Str("<div class=\"fs-toolbar-field fs-toolbar-search\"><label for=\"fs-search\">Search features</label><input id=\"fs-search\" type=\"search\" placeholder=\"Filter by name, RFC, capability, or gap…\" /></div>\n")
	b.Str("<div class=\"fs-toolbar-field\"><label for=\"fs-subsystem\">Subsystem</label><select id=\"fs-subsystem\"><option value=\"all\">All subsystems (").Int(int64(len(groups))).Str(")</option>")
	for _, g := range groups {
		b.Str("<option value=\"").Str(html.EscapeString(g.id)).Str("\">").Str(html.EscapeString(g.title)).Str(" (").Int(int64(len(g.declarations))).Str(")</option>")
	}
	b.Str("</select></div>\n")
	b.Str("<div class=\"fs-toolbar-field\"><label for=\"fs-status\">Status</label><select id=\"fs-status\">")
	b.Str("<option value=\"all\">All statuses</option>")
	b.Str("<option value=\"supported\">Supported</option>")
	b.Str("<option value=\"complete\">Complete · Experimental</option>")
	b.Str("<option value=\"partial\">Partial · Experimental</option>")
	b.Str("<option value=\"stub-backed\">Stub-backed</option>")
	b.Str("<option value=\"future\">Future</option>")
	b.Str("</select></div>\n")
	b.Str("<div class=\"fs-toolbar-field\"><label for=\"fs-kind\">Kind</label><select id=\"fs-kind\"><option value=\"all\">All kinds</option>")
	for _, kind := range feature.KindNames() {
		b.Str("<option value=\"").Str(html.EscapeString(kind)).Str("\">").Str(html.EscapeString(kind)).Str("</option>")
	}
	b.Str("</select></div>\n")
	b.Str("<div class=\"fs-toolbar-actions\"><button type=\"button\" data-fs-expand-all>Expand all</button><button type=\"button\" data-fs-collapse-all>Collapse all</button><button type=\"button\" data-fs-reset>Reset</button></div>\n")
	b.Str("<p id=\"fs-count\" class=\"fs-count\" aria-live=\"polite\">Showing ").Int(int64(len(declarations))).Str(" of ").Int(int64(len(declarations))).Str(" features.</p>\n")
	b.Str("</div>\n")
}

func writeFeatureStatusGroup(
	b *textbuf.Buffer,
	repository string,
	group featureStatusGroup,
	byID map[string]*feature.Declaration,
	page sitePage,
	manifest map[string]string,
	tokens siteFactSnapshot,
) error {
	var complete, partial int
	for _, d := range group.declarations {
		switch d.Scope {
		case feature.ScopeComplete:
			complete++
		case feature.ScopePartial:
			partial++
		case feature.ScopeUnspecified, feature.ScopeFuture, feature.ScopeRejected:
		}
	}
	b.Str("<section id=\"sub-").Str(html.EscapeString(group.id)).Str("\" class=\"fs-group\" data-fs-group=\"").
		Str(html.EscapeString(group.id)).Str("\">\n")
	b.Str("<div class=\"fs-group-head\"><h2>").Str(html.EscapeString(group.title)).Str("</h2><span class=\"fs-group-meta\">").
		Int(int64(len(group.declarations)))
	if len(group.declarations) == 1 {
		b.Str(" feature")
	} else {
		b.Str(" features")
	}
	switch {
	case complete > 0 && partial > 0:
		b.Str(" · ").Int(int64(complete)).Str(" complete · ").Int(int64(partial)).Str(" partial")
	case partial > 0:
		b.Str(" · ").Int(int64(partial)).Str(" partial")
	case complete > 0:
		b.Str(" · all complete")
	}
	b.Str("</span></div>\n")

	for _, d := range group.declarations {
		if err := writeFeatureStatusItem(b, repository, group.id, d, byID, page, manifest, tokens); err != nil {
			return err
		}
	}
	b.Str("</section>\n")
	return nil
}

func writeFeatureStatusItem(
	b *textbuf.Buffer,
	repository, subID string,
	d *feature.Declaration,
	byID map[string]*feature.Declaration,
	page sitePage,
	manifest map[string]string,
	tokens siteFactSnapshot,
) error {
	statusKey := featureStatusFilterKey(d)

	cleanedRaw := cleanFeatureDescription(d.RawDescription)
	if cleanedRaw == "" {
		cleanedRaw = cleanFeatureDescription(d.Description)
	}
	substitutedHTML, err := tokens.substitute(cleanedRaw, true)
	if err != nil {
		return fmt.Errorf("feature %s: %w", d.ID, err)
	}
	formattedMD := breakLongParagraphs(substitutedHTML)
	var rendered bytes.Buffer
	if err := markdownEngine().Convert([]byte(formattedMD), &rendered); err != nil {
		return fmt.Errorf("render feature %s markdown: %w", d.ID, err)
	}
	descHTML := rewriteDocLinks(rendered.String(), page.DocRel, manifest, featureStatusDirectory)
	excerptHTML, err := tokens.substitute(html.EscapeString(featureStatusExcerpt(cleanedRaw)), true)
	if err != nil {
		return fmt.Errorf("feature %s excerpt: %w", d.ID, err)
	}

	b.Str("<details class=\"fs-item\" id=\"feature-").Str(html.EscapeString(d.ID)).
		Str("\" data-fs-subsystem=\"").Str(html.EscapeString(subID)).
		Str("\" data-fs-status=\"").Str(html.EscapeString(statusKey)).
		Str("\" data-fs-kind=\"").Str(html.EscapeString(d.Kind.String())).Str("\">\n")

	b.Str("<summary class=\"fs-summary\">\n")
	b.Str("<div class=\"fs-summary-top\">\n")
	b.Str("<span class=\"fs-title\">").Str(html.EscapeString(d.Name)).Str("</span>\n")
	b.Str("<div class=\"fs-pills\">\n")
	writeFeatureStatusBadges(b, d)
	b.Str("<span class=\"fs-pill fs-pill-kind\">").Str(html.EscapeString(d.Kind.String())).Str("</span>\n")
	if len(d.RealPathTests) > 0 {
		b.Str("<span class=\"fs-pill\">").Int(int64(len(d.RealPathTests)))
		if len(d.RealPathTests) == 1 {
			b.Str(" test")
		} else {
			b.Str(" tests")
		}
		b.Str("</span>\n")
	}
	if len(d.Interop) > 0 {
		b.Str("<span class=\"fs-pill\">").Int(int64(len(d.Interop))).Str(" interop</span>\n")
	}
	if len(d.RFCs) > 0 {
		b.Str("<span class=\"fs-pill\">").Int(int64(len(d.RFCs)))
		if len(d.RFCs) == 1 {
			b.Str(" RFC")
		} else {
			b.Str(" RFCs")
		}
		b.Str("</span>\n")
	}
	b.Str("</div>\n</div>\n")
	if excerptHTML != "" {
		b.Str("<p class=\"fs-excerpt\">").Str(excerptHTML).Str("</p>\n")
	}
	b.Str("</summary>\n")

	b.Str("<div class=\"fs-body\">\n")
	b.Str("<div class=\"fs-desc\">\n").Str(descHTML).Str("</div>\n")

	if len(d.ScopeGaps) > 0 {
		b.Str("<div class=\"fs-gaps\">\n<p class=\"fs-gaps-title\"><a href=\"#term-partial\">Scope gaps</a></p>\n<ul>\n")
		for _, gap := range d.ScopeGaps {
			b.Str("<li>").Str(inlineMarkup(gap)).Str("</li>\n")
		}
		b.Str("</ul>\n</div>\n")
	}

	if len(d.Parts) > 0 {
		b.Str("<div class=\"fs-parts\"><p class=\"fs-refs-label\">Parts</p><ul>")
		for _, partID := range d.Parts {
			part := byID[partID]
			if part == nil {
				continue
			}
			b.Str("<li><a href=\"#feature-").Str(html.EscapeString(part.ID)).Str("\">").
				Str(html.EscapeString(part.Name)).Str("</a> ")
			writeFeatureStatusBadges(b, part)
			b.Str("</li>")
		}
		b.Str("</ul></div>\n")
	}

	writeFeatureStatusRefs(b, repository, d, manifest)
	b.Str("</div>\n</details>\n")
	return nil
}

func writeFeatureStatusRefs(b *textbuf.Buffer, repository string, d *feature.Declaration, manifest map[string]string) {
	docLinks := featureDocLinks(d, manifest)
	var rfcStems []string
	for _, stem := range d.RFCs {
		if _, err := os.Stat(filepath.Join(repository, "standards", "rfc", "short", stem+".md")); err == nil {
			rfcStems = append(rfcStems, stem)
		}
	}
	if len(docLinks) == 0 && len(rfcStems) == 0 && len(d.RealPathTests) == 0 && len(d.Interop) == 0 {
		return
	}
	b.Str("<div class=\"fs-refs\">\n")
	if len(docLinks) > 0 {
		b.Str("<div class=\"fs-ref-row\"><span class=\"fs-refs-label\">Documentation</span><div class=\"fs-ref-links\">")
		for _, dl := range docLinks {
			b.Str("<a href=\"").Str(html.EscapeString(dl.href)).Byte('"')
			if dl.external {
				b.Str(` target="_blank" rel="noopener"`)
			}
			b.Str(">").Str(html.EscapeString(dl.label)).Str("</a>")
		}
		b.Str("</div></div>\n")
	}
	if len(rfcStems) > 0 {
		b.Str("<div class=\"fs-ref-row\"><span class=\"fs-refs-label\">RFC compliance</span><div class=\"fs-ref-links\">")
		for _, stem := range rfcStems {
			b.Str("<a class=\"fs-rfc-link\" href=\"").Str(featureStatusRoot).Str("quality/rfc-compliance/").
				Str(html.EscapeString(stem)).Str("/\">").Str(html.EscapeString(formatRFCLabel(stem))).Str("</a>")
		}
		b.Str("</div></div>\n")
	}
	if len(d.RealPathTests) > 0 || len(d.Interop) > 0 {
		b.Str("<div class=\"fs-ref-row\"><span class=\"fs-refs-label\">Evidence</span><span class=\"fs-evidence-text\">")
		if len(d.RealPathTests) > 0 {
			b.Int(int64(len(d.RealPathTests)))
			if len(d.RealPathTests) == 1 {
				b.Str(" real-path test")
			} else {
				b.Str(" real-path tests")
			}
		}
		if len(d.Interop) > 0 {
			if len(d.RealPathTests) > 0 {
				b.Str(" · ")
			}
			b.Int(int64(len(d.Interop)))
			if len(d.Interop) == 1 {
				b.Str(" interop scenario")
			} else {
				b.Str(" interop scenarios")
			}
		}
		b.Str("</span></div>\n")
	}
	b.Str("</div>\n")
}

type featureDocLink struct {
	label    string
	href     string
	external bool
}

func featureDocLinks(d *feature.Declaration, manifest map[string]string) []featureDocLink {
	seen := map[string]bool{}
	var out []featureDocLink
	add := func(raw string) {
		if raw == "" {
			return
		}
		if seen[raw] {
			return
		}
		seen[raw] = true
		filePart, fragment, hasFrag := strings.Cut(raw, "#")
		clean := path.Clean(filePart)
		if docRel, ok := strings.CutPrefix(clean, "docs/"); ok {
			if destDir, known := manifest[docRel]; known {
				href := relativeRoute(destDir, featureStatusDirectory) + "/"
				if hasFrag {
					href += "#" + fragment
				}
				out = append(out, featureDocLink{label: docLinkLabel(docRel), href: href})
				return
			}
		}
		if webRel, ok := strings.CutPrefix(clean, "website/"); ok {
			if destDir, known := manifest[webRel]; known {
				href := relativeRoute(destDir, featureStatusDirectory) + "/"
				if hasFrag {
					href += "#" + fragment
				}
				out = append(out, featureDocLink{label: docLinkLabel(webRel), href: href})
				return
			}
		}
		href := repositoryBlobURL(clean)
		if hasFrag {
			href += "#" + fragment
		}
		out = append(out, featureDocLink{label: clean, href: href, external: true})
	}
	add(d.Page)
	for _, doc := range d.Docs {
		add(doc)
	}
	return out
}

func docLinkLabel(rel string) string {
	trimmed := strings.TrimSuffix(rel, ".md")
	trimmed = strings.TrimSuffix(trimmed, "/index.html")
	return trimmed
}

func formatRFCLabel(stem string) string {
	if num, ok := strings.CutPrefix(stem, "rfc"); ok && num != "" {
		return "RFC " + num
	}
	return stem
}

// featureStatusFilterKey maps a declaration's (Scope, Level) to its filter
// dropdown value.
func featureStatusFilterKey(d *feature.Declaration) string {
	switch {
	case d.Scope == feature.ScopeFuture:
		return "future"
	case d.Scope == feature.ScopeRejected:
		return "rejected"
	case d.Scope == feature.ScopeComplete && d.Level == feature.LevelSupported:
		return "supported"
	case d.Level == feature.LevelStubBacked:
		return "stub-backed"
	case d.Scope == feature.ScopePartial:
		return "partial"
	default:
		return "complete"
	}
}

// writeFeatureStatusBadges renders separate linked badges for Scope and
// Evidence level, each matching its own term bubble and anchor in #terminology.
func writeFeatureStatusBadges(b *textbuf.Buffer, d *feature.Declaration) {
	switch d.Scope {
	case feature.ScopeComplete:
		b.Str(`<a class="fs-badge fs-badge-complete" href="#term-complete" title="What Complete means">Complete</a>`).Byte('\n')
	case feature.ScopePartial:
		b.Str(`<a class="fs-badge fs-badge-partial" href="#term-partial" title="What Partial means">Partial</a>`).Byte('\n')
	case feature.ScopeFuture:
		b.Str(`<a class="fs-badge fs-badge-future" href="#term-future" title="What Future means">Future</a>`).Byte('\n')
		return
	case feature.ScopeRejected:
		b.Str(`<a class="fs-badge fs-badge-rejected" href="#term-rejected" title="What Rejected means">Rejected</a>`).Byte('\n')
		return
	case feature.ScopeUnspecified:
		return
	}
	switch d.Level {
	case feature.LevelSupported:
		b.Str(`<a class="fs-badge fs-badge-supported" href="#term-supported" title="What Supported means">Supported</a>`).Byte('\n')
	case feature.LevelExperimental:
		b.Str(`<a class="fs-badge fs-badge-experimental" href="#term-experimental" title="What Experimental means">Experimental</a>`).Byte('\n')
	case feature.LevelStubBacked:
		b.Str(`<a class="fs-badge fs-badge-stub" href="#term-stub-backed" title="What Stub-backed means">Stub-backed</a>`).Byte('\n')
	case feature.LevelUnspecified:
	}
}

func featureStatusMirrorLabel(d *feature.Declaration) string {
	switch d.Scope {
	case feature.ScopeFuture:
		return "Future"
	case feature.ScopeRejected:
		return "Rejected"
	case feature.ScopeUnspecified, feature.ScopeComplete, feature.ScopePartial:
	}
	scopeWord := "Complete"
	if d.Scope == feature.ScopePartial {
		scopeWord = "Partial"
	}
	switch d.Level {
	case feature.LevelSupported:
		return scopeWord + " · Supported"
	case feature.LevelStubBacked:
		return scopeWord + " · Stub-backed"
	case feature.LevelExperimental, feature.LevelUnspecified:
		return scopeWord + " · Experimental"
	}
	return scopeWord + " · Experimental"
}

// cleanFeatureDescription removes internal source-anchor HTML comments without
// gluing adjacent sentences together, and unescapes pipe characters that were
// escaped solely for Markdown table rows.
func cleanFeatureDescription(raw string) string {
	s := standaloneSourceComment.ReplaceAllString(raw, "")
	s = inlineSourceComment.ReplaceAllString(s, " ")
	s = spaceBeforePunct.ReplaceAllString(s, "$1")
	s = strings.ReplaceAll(s, `\|`, "|")
	return strings.TrimSpace(s)
}

// breakLongParagraphs turns legacy single-block descriptions (> 550 bytes with
// no existing paragraph breaks or list items) into short 2–3 sentence
// paragraphs at clean sentence boundaries outside parentheses and code spans.
func breakLongParagraphs(md string) string {
	if len(md) <= 550 {
		return md
	}
	if strings.Contains(md, "\n\n") {
		return md
	}
	if strings.HasPrefix(md, "- ") {
		return md
	}
	if strings.Contains(md, "\n- ") {
		return md
	}
	if strings.Contains(md, "\n* ") {
		return md
	}
	sentences := splitProseSentences(md)
	if len(sentences) <= 3 {
		return md
	}
	var out textbuf.Buffer
	var chunkLen int
	var chunkCount int
	for index, sentence := range sentences {
		if index > 0 {
			if chunkCount >= 2 && chunkLen >= 260 {
				out.Str("\n\n")
				chunkLen = 0
				chunkCount = 0
			} else {
				out.Byte(' ')
			}
		}
		out.Str(sentence)
		chunkLen += len(sentence)
		chunkCount++
	}
	return out.String()
}

// splitProseSentences splits prose on ". " followed by an uppercase letter or
// backtick when outside inline code spans and parentheses.
func splitProseSentences(text string) []string {
	var parts []string
	inCode := false
	parenDepth := 0
	start := 0
	for i := range len(text) - 2 {
		ch := text[i]
		if ch == '`' {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		switch ch {
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case '.':
			if parenDepth != 0 {
				continue
			}
			if text[i+1] != ' ' {
				continue
			}
			next := text[i+2]
			if (next < 'A' || next > 'Z') && next != '`' {
				continue
			}
			if looksLikeAbbrev(text[start : i+1]) {
				continue
			}
			parts = append(parts, strings.TrimSpace(text[start:i+1]))
			start = i + 2
		}
	}
	if tail := strings.TrimSpace(text[start:]); tail != "" {
		parts = append(parts, tail)
	}
	return parts
}

func looksLikeAbbrev(segment string) bool {
	for _, suffix := range []string{"e.g.", "i.e.", "etc.", "vs.", "Sec.", "sec."} {
		if strings.HasSuffix(segment, suffix) {
			return true
		}
	}
	return false
}

// featureStatusExcerpt produces a clean plain-text one-sentence preview for the
// collapsed summary row, stripping Markdown punctuation and capping at ~195
// characters on a word boundary.
func featureStatusExcerpt(plain string) string {
	firstPara := plain
	if cut := strings.Index(firstPara, "\n\n"); cut >= 0 {
		firstPara = firstPara[:cut]
	}
	firstPara = strings.TrimLeft(strings.TrimSpace(firstPara), "-* ")
	firstPara = strings.Join(strings.Fields(firstPara), " ")
	firstPara = stripMarkdownLinks(firstPara)
	firstPara = strings.ReplaceAll(firstPara, "**", "")
	firstPara = strings.ReplaceAll(firstPara, "`", "")
	sentences := splitProseSentences(firstPara)
	if len(sentences) > 0 {
		firstPara = sentences[0]
	}
	const maxExcerpt = 195
	if len(firstPara) <= maxExcerpt {
		return firstPara
	}
	cut := strings.LastIndexByte(firstPara[:maxExcerpt], ' ')
	if cut < 80 {
		cut = maxExcerpt
	}
	return strings.TrimRight(firstPara[:cut], " ,;:") + "…"
}

func stripMarkdownLinks(s string) string {
	var out textbuf.Buffer
	rest := s
	for {
		open := strings.IndexByte(rest, '[')
		if open < 0 {
			out.Str(rest)
			return out.String()
		}
		mid := strings.Index(rest[open+1:], "](")
		if mid <= 0 {
			out.Str(rest[:open+1])
			rest = rest[open+1:]
			continue
		}
		urlStart := open + 1 + mid + 2
		closeParen := strings.IndexByte(rest[urlStart:], ')')
		if closeParen < 0 {
			out.Str(rest[:open+1])
			rest = rest[open+1:]
			continue
		}
		out.Str(rest[:open]).Str(rest[open+1 : open+1+mid])
		rest = rest[urlStart+closeParen+1:]
	}
}

// featureStatusMirror renders the clean Markdown sibling at
// /reference/feature-status/index.md from the same grouped declarations.
func featureStatusMirror(declarations []feature.Declaration, groups []featureStatusGroup, tokens siteFactSnapshot) string {
	var m textbuf.Buffer
	m.Str("# Feature status\n\n")
	m.Str(strconv.Itoa(len(declarations))).Str(" declared features across ").
		Str(strconv.Itoa(len(groups))).Str(" subsystems.\n\n")
	m.Str("## Status terminology\n\n")
	m.Str("- **Complete**: full declared scope is implemented.\n")
	m.Str("- **Partial**: implemented and usable today, with named scope gaps.\n")
	m.Str("- **Future**: planned, not shipped yet.\n")
	m.Str("- **Rejected**: unsupported by design.\n")
	m.Str("- **Supported**: every completion criterion holds (recorded green real-path tests, recorded third-party interop for protocols, 100% attainable mandatory RFC proof, reviewed docs, zero open release fix specs, and extra criteria).\n")
	m.Str("- **Experimental**: implemented and reachable through its real entry point, without all Supported certification criteria met yet.\n")
	m.Str("- **Stub-backed**: implemented, with external-dependency evidence coming only from a stub harness.\n\n")

	for _, group := range groups {
		m.Str("## ").Str(group.title).Str("\n\n")
		for _, d := range group.declarations {
			m.Str("### ").Str(d.Name).Str("\n\n")
			m.Str("*").Str(featureStatusMirrorLabel(d)).Str(" · ").Str(d.Kind.String())
			if len(d.RealPathTests) > 0 {
				m.Str(" · ").Int(int64(len(d.RealPathTests))).Str(" tests")
			}
			if len(d.Interop) > 0 {
				m.Str(" · ").Int(int64(len(d.Interop))).Str(" interop")
			}
			m.Str("*\n\n")
			cleaned := cleanFeatureDescription(d.RawDescription)
			if cleaned == "" {
				cleaned = cleanFeatureDescription(d.Description)
			}
			if sub, err := tokens.substitute(cleaned, false); err == nil {
				cleaned = sub
			}
			m.Str(breakLongParagraphs(cleaned)).Str("\n\n")
			if len(d.ScopeGaps) > 0 {
				m.Str("**Scope gaps:**\n\n")
				for _, gap := range d.ScopeGaps {
					m.Str("- ").Str(gap).Byte('\n')
				}
				m.Byte('\n')
			}
		}
	}
	return strings.TrimSpace(m.String()) + "\n"
}
