// Design: website/AI.md -- page links and Markdown mirrors under versioned routes
// Related: catalog.go publishes the two forms of a page together.
package site

import (
	"errors"
	"io"
	"path"
	"regexp"
	"strings"

	xhtml "golang.org/x/net/html"
)

// versionPageLinks takes the directory the links were written for, including
// the old prefix when migrating a previously published page. Either end of
// the link can move independently.
func versionPageLinks(page, mirror, route string) (string, string, error) {
	published, err := versionHTMLLinks(page, route)
	if err != nil {
		return "", "", err
	}
	return published, versionMirrorLinks(mirror, route), nil
}

// versionPageURL preserves the producer's spelling when it still resolves
// correctly. In particular, sibling pages and their local images move together.
func versionPageURL(href, route string) string {
	name := href
	if end := strings.IndexAny(href, "?#"); end >= 0 {
		name = href[:end]
	}
	if name == "" {
		return href
	}
	suffix := href[len(name):]
	if local, ok := strings.CutPrefix(name, siteBase); ok {
		return siteBase + versionPath(local) + suffix
	}
	if strings.HasPrefix(name, "//") {
		return href
	}
	if strings.HasPrefix(name, "/") {
		return versionRoute(name) + suffix
	}
	first, _, _ := strings.Cut(name, "/")
	if strings.Contains(first, ":") {
		return href
	}

	from := versionRoute(route)
	to := versionRoute(path.Join(route, name))
	if path.Join(from, name) == to {
		return href
	}
	relative := relativeRoute(strings.Trim(to, "/"), strings.Trim(from, "/"))
	directory := strings.HasSuffix(name, "/") || to == "/"
	if directory {
		relative += "/"
	}
	return relative + suffix
}

// Documentation anchors must stay on the host that serves a preview.
// Canonical links, metadata and downloadable files keep their absolute URLs.
func documentationAnchor(href, route string) string {
	target, local := strings.CutPrefix(href, siteBase)
	if !local {
		return href
	}
	if !strings.HasPrefix("/"+target, documentationPrefix+"/") {
		return href
	}
	name := target
	if end := strings.IndexAny(target, "?#"); end >= 0 {
		name = target[:end]
	}
	switch path.Ext(name) {
	case "", htmlExtension:
	default:
		return href
	}
	relative := relativeRoute(name, strings.Trim(versionRoute(route), "/"))
	if strings.HasSuffix(name, "/") {
		relative += "/"
	}
	return relative + target[len(name):]
}

// Only page-relative attributes move. For example, data-ze-history-file
// resolves against the script's site root and data-path is a YANG path.
func pageRouteAttribute(name, value string) bool {
	switch name {
	case "href", "src", "action", "poster", "data-header-src", "data-site-root", "data-doc-version",
		"data-cast-src", "data-src", "data-history", "data-source", "data-roadmap",
		"data-rfc-base", lgReplayFrameMark:
		return true
	case "content":
		return strings.HasPrefix(value, siteBase)
	}
	return false
}

// Match whole attribute values so text in an aria-label or title can never
// be mistaken for another attribute. Keep each tag's quoting and whitespace.
var pageAttribute = regexp.MustCompile(`\s([^\s=/>]+)\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)

func versionTagLinks(tag, route string, tokenizer *xhtml.Tokenizer, anchor bool) string {
	linked := false
	for {
		key, value, more := tokenizer.TagAttr()
		if string(key) == "download" {
			anchor = false
		}
		if pageRouteAttribute(string(key), string(value)) {
			linked = true
		}
		if !more {
			break
		}
	}
	if !linked {
		return tag
	}
	var out strings.Builder
	offset := 0
	hasVersion := false
	version := strings.TrimPrefix(documentationPrefix, "/")
	for _, match := range pageAttribute.FindAllStringSubmatchIndex(tag, -1) {
		name := strings.ToLower(tag[match[2]:match[3]])
		start, end := match[4], match[5]
		quoted := tag[start] == '"' || tag[start] == '\''
		if quoted {
			start++
			end--
		}
		value := tag[start:end]
		if !pageRouteAttribute(name, value) {
			continue
		}
		var updated string
		if name == "data-doc-version" {
			hasVersion = true
			updated = version
		} else {
			updated = versionPageURL(value, route)
			isAnchor := anchor && name == "href"
			if isAnchor {
				updated = documentationAnchor(updated, route)
			}
		}
		if updated == value {
			continue
		}
		out.WriteString(tag[offset:start])
		out.WriteString(updated)
		offset = end
	}
	// The shared script also needs the version on unversioned pages. Apply
	// it here so pages carried over by an incremental build get it too.
	if !hasVersion {
		if strings.Contains(tag, `id="site-header-mount"`) {
			out.WriteString(tag[offset : len(tag)-1])
			out.WriteString(` data-doc-version="` + version + `">`)
			return out.String()
		}
	}
	if offset == 0 {
		return tag
	}
	out.WriteString(tag[offset:])
	return out.String()
}

// versionHTMLLinks also handles the root-relative links on the 404 page.
func versionHTMLLinks(page, route string) (string, error) {
	var out strings.Builder
	out.Grow(len(page))
	tokenizer := xhtml.NewTokenizer(strings.NewReader(page))
	literalDepth := 0
	offset := 0
	for {
		kind := tokenizer.Next()
		raw := page[offset : offset+len(tokenizer.Raw())]
		offset += len(raw)
		switch kind {
		case xhtml.ErrorToken:
			if errors.Is(tokenizer.Err(), io.EOF) {
				return out.String(), nil
			}
			return "", tokenizer.Err()
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			name, attrs := tokenizer.TagName()
			if attrs {
				raw = versionTagLinks(raw, route, tokenizer, string(name) == "a")
			}
			if kind == xhtml.StartTagToken {
				switch string(name) {
				case "noscript":
					// The header's fallback menu contains real links.
					tokenizer.NextIsNotRawText()
				case htmlTagScript, htmlTagStyle, tagPreformatted, htmlTagCode, htmlTagTextarea:
					literalDepth++
				}
			}
		case xhtml.EndTagToken:
			name, _ := tokenizer.TagName()
			switch string(name) {
			case htmlTagScript, htmlTagStyle, tagPreformatted, htmlTagCode, htmlTagTextarea:
				literalDepth--
			}
		case xhtml.TextToken:
			if literalDepth == 0 {
				raw = versionProseLinks(raw)
			}
		case xhtml.CommentToken, xhtml.DoctypeToken:
		}
		out.WriteString(raw)
	}
}

// Update reports sometimes give a plain site URL in the middle of a sentence.
var proseSiteURL = regexp.MustCompile(`(?:^|[\s<(\[])` + regexp.QuoteMeta(siteBase) + `[a-zA-Z0-9_./-]+`)

func versionProseLinks(text string) string {
	if !strings.Contains(text, siteBase) {
		return text
	}
	return proseSiteURL.ReplaceAllStringFunc(text, func(href string) string {
		start := strings.Index(href, siteBase) + len(siteBase)
		return href[:start] + versionPath(href[start:])
	})
}

// Match the destination after a label, so inline code in the label survives.
// Reference definitions and image destinations follow the same URL rules.
var mirrorDestination = regexp.MustCompile(`(?:\]\(\s*|^\s*\[[^\]]+\]:\s*)<?([^\s)>]+)`)

func versionMirrorLinks(mirror, route string) string {
	var out strings.Builder
	out.Grow(len(mirror))
	fence := ""
	for line := range strings.SplitAfterSeq(mirror, "\n") {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			out.WriteString(line)
			closing := strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == ""
			if closing {
				fence = ""
			}
			continue
		}
		opening := strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")
		if opening {
			fence = trimmed[:len(trimmed)-len(strings.TrimLeft(trimmed, trimmed[:1]))]
			out.WriteString(line)
			continue
		}
		hasLink := strings.Contains(line, "]") || strings.Contains(line, siteBase)
		if hasLink {
			line = versionMirrorLine(line, route)
		}
		out.WriteString(line)
	}
	return out.String()
}

func versionMirrorLine(line, route string) string {
	var out strings.Builder
	for {
		prose, rest, code := strings.Cut(line, "`")
		updated := mirrorDestination.ReplaceAllStringFunc(prose, func(dest string) string {
			start := mirrorDestination.FindStringSubmatchIndex(dest)[2]
			return dest[:start] + versionPageURL(dest[start:], route)
		})
		out.WriteString(versionProseLinks(updated))
		if !code {
			return out.String()
		}
		span := 1 + len(rest) - len(strings.TrimLeft(rest, "`"))
		mark := strings.Repeat("`", span)
		literal, next, closed := strings.Cut(rest[span-1:], mark)
		out.WriteString(mark)
		out.WriteString(literal)
		if !closed {
			return out.String()
		}
		out.WriteString(mark)
		line = next
	}
}
