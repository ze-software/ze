// Design: docs/contributing/gh-pages.md -- preserve labeled guide examples through publication.
package site

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"github.com/ze-software/ze/internal/core/textbuf"
)

func siteExampleLabel(label string) bool {
	return label == "ze" || strings.HasPrefix(label, "ze-")
}

// Compare each label separately. A second standalone configuration cannot
// replace an omitted excerpt that requires a different validation context.
// The independent page minima still catch a label lost in the source itself.
func guideExampleDifferences(paths Paths, published map[string]map[string]int) ([]string, error) {
	if paths.Repository == "" {
		return nil, nil
	}
	pages, err := docsProducerPages()
	if err != nil {
		return nil, err
	}
	posts, err := authoredPostPages(paths.Repository)
	if err != nil {
		return nil, err
	}
	pages = append(pages, posts...)
	var differences []string
	var roots map[string]configNode
	for _, page := range pages {
		// Generated pages have no authored Markdown to compare. Their
		// rendered fences still pass through checkSiteExamples.
		if _, generated := liveDocSources[page.Source]; generated {
			continue
		}
		name := versionPath(page.Dest)
		actual := published[name]
		source, err := docsSourceText(paths.Repository, page.Source)
		if errors.Is(err, fs.ErrNotExist) && len(actual) == 0 {
			// A partial source tree may contain neither side of this page.
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read examples in %s: %w", page.Source, err)
		}
		// Only a partial tree with no authored source can omit the schema.
		// Every real page must use the published YANG roots.
		if roots == nil {
			_, roots, err = readConfigTree(paths.Output)
			if err != nil {
				return nil, fmt.Errorf("identify unmarked configurations in %s: %w", page.Source, err)
			}
		}
		expected, unmarked, err := guideExampleLabels(source, roots)
		if err != nil {
			return nil, fmt.Errorf("read examples in %s: %w", page.Source, err)
		}
		for _, line := range unmarked {
			var msg textbuf.Buffer
			differences = append(differences, msg.Str(page.Source).Byte(':').Int(int64(line)).
				Str(" has an unmarked Ze configuration for ").Str(name).
				Str(", put it in a fence labeled ze or with its ze- context label").String())
		}
		for label := range actual {
			if _, exists := expected[label]; !exists {
				expected[label] = 0
			}
		}
		for label, count := range expected {
			if actual[label] != count {
				var msg textbuf.Buffer
				differences = append(differences, msg.Str(name).Str(" has ").Int(int64(actual[label])).Byte(' ').Quoted(label).
					Str(" examples, ").Str(page.Source).Str(" has ").Int(int64(count)).String())
			}
		}
	}
	return differences, nil
}

// The weekly updates and the blog publish every post in their directory, so
// no page list names them. Each producer's own reader gives the address.
func authoredPostPages(repository string) ([]sitePage, error) {
	website := filepath.Join(repository, "website")
	weeks, err := authoredPostNames(website, changesSourceDirectory)
	if err != nil {
		return nil, err
	}
	articles, err := authoredPostNames(website, blogSourceDirectory)
	if err != nil {
		return nil, err
	}
	pages := make([]sitePage, 0, len(weeks)+len(articles))
	if len(weeks) > 0 {
		vocabulary, err := loadTopicVocabulary(website)
		if err != nil {
			return nil, err
		}
		for _, name := range weeks {
			week, err := readChangeWeek(filepath.Join(website, filepath.FromSlash(name)), vocabulary)
			if err != nil {
				return nil, fmt.Errorf("read examples in %s: %w", name, err)
			}
			pages = append(pages, sitePage{Source: path.Join("website", name), Dest: week.dest()})
		}
	}
	for _, name := range articles {
		article, err := readBlogArticle(filepath.Join(website, filepath.FromSlash(name)))
		if err != nil {
			return nil, fmt.Errorf("read examples in %s: %w", name, err)
		}
		pages = append(pages, sitePage{Source: path.Join("website", name), Dest: article.dest()})
	}
	return pages, nil
}

// A partial source tree may omit either directory. The producers refuse a
// full build without them.
func authoredPostNames(website, directory string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(website, filepath.FromSlash(directory)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), markdownExtension) {
			names = append(names, path.Join(directory, entry.Name()))
		}
	}
	return names, nil
}

// guideExampleLabels counts the examples of one source page by label.
func guideExampleLabels(source []byte, roots map[string]configNode) (map[string]int, []int, error) {
	examples, unmarked, err := markdownExamples(source, roots)
	if err != nil {
		return nil, nil, err
	}
	labels := make(map[string]int)
	for _, example := range examples {
		labels[example.label]++
	}
	return labels, unmarked, nil
}

// markdownExample is one marked fence of a Markdown source.
type markdownExample struct {
	label string
	body  string
	// line is where the fence opens, counted from 1 in the whole file.
	line int
}

// Read the Markdown tree before rendering so a renderer dropping a fence
// cannot also reduce the expected count. Nested lists and quoted examples
// follow the same Markdown rules as the documentation producer. An indented
// block has no label to carry, so a configuration in one is always unmarked.
// The second answer is the line of the first setting of each unmarked one.
func markdownExamples(source []byte, roots map[string]configNode) ([]markdownExample, []int, error) {
	_, body, err := parseFrontMatter(source)
	if err != nil {
		return nil, nil, err
	}
	lineAt := func(offset int) int {
		return 1 + bytes.Count(source[:len(source)-len(body)+offset], []byte{'\n'})
	}
	var examples []markdownExample
	var unmarked []int
	document := markdownEngine().Parser().Parse(text.NewReader(body))
	err = ast.Walk(document, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		_, candidate := node.(*ast.CodeBlock)
		if fence, ok := node.(*ast.FencedCodeBlock); ok {
			label := string(fence.Language(body))
			if siteExampleLabel(label) {
				examples = append(examples, markdownExample{
					label: label,
					body:  strings.TrimSpace(string(fence.Lines().Value(body))),
					// A fence with a label always has an info string.
					line: lineAt(fence.Info.Segment.Start),
				})
			}
			candidate = label == "" || label == "text"
		}
		if candidate {
			if offset, found := unmarkedConfiguration(node.Lines(), body, roots); found {
				unmarked = append(unmarked, lineAt(offset))
			}
		}
		return ast.WalkContinue, nil
	})
	return examples, unmarked, err
}

// Only the first setting identifies a configuration. Shell transcripts,
// foreign dialects, intentional failures and syntax templates have their
// own explicit fence labels and never reach this heuristic.
func unmarkedConfiguration(lines *text.Segments, body []byte, roots map[string]configNode) (int, bool) {
	for i := range lines.Len() {
		segment := lines.At(i)
		line := strings.TrimSpace(string(segment.Value(body)))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "set" {
			_, known := roots[fields[1]]
			return segment.Start, known
		}
		// Ze accepts a path in front of the brace: interface ethernet eth0 {.
		header, _, opened := strings.Cut(line, "{")
		if !opened {
			return segment.Start, false
		}
		names := strings.Fields(header)
		if len(names) == 0 {
			return segment.Start, false
		}
		_, known := roots[names[0]]
		return segment.Start, known
	}
	return 0, false
}
