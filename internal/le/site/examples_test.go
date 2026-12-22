// Design: docs/contributing/gh-pages.md -- configuration examples before publication
// Related: examples.go -- checkSiteExamples

package site

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// PREVENTS: a stale example reaching a receipt because the checker read Markdown,
// inspected the wrong code block, or ignored the validator's nonzero exit.
func TestSiteExamplesRefuseRenderedSyntax(t *testing.T) {
	root := t.TempDir()
	body, _, err := renderMarkdown([]byte("```bash\nze version\n```\n```ze\nbgp { filter { export { final reject; } } }\n```\n```ze\nsystem { host \"a&b\"; }\n```\n"))
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(root, "lab", "index.html"), body)
	writeFixtureFile(t, filepath.Join(root, "tmp", "skip.html"), body)
	run := func(_ context.Context, _ string, samples, _ []string) ([]string, error) {
		if len(samples) != 2 || !strings.Contains(samples[0], "final reject;") || !strings.Contains(samples[1], "a&b") {
			t.Fatalf("rendered inputs: %q", samples)
		}
		return []string{"invalid final, use deny", ""}, nil
	}
	count, bad, err := checkSiteExamples(t.Context(), Paths{Output: root}, map[string]int{"lab/index.html": 2}, run)
	if err != nil || count != 2 || len(bad) != 1 {
		t.Fatalf("count %d, refusals %v, error %v", count, bad, err)
	}
	if !strings.Contains(bad[0].Problem, "lab/index.html") || !strings.Contains(bad[0].Why, "deny") {
		t.Fatal(bad)
	}
	report := checkReport{InvalidExamples: bad}
	if report.exit() != 1 || len(report.refusals()) != 1 {
		t.Fatal("the publication check accepted a refused example")
	}
}

// PREVENTS: a deleted label or a broken runner turning a check green.
func TestSiteExamplesRequireCoverageAndResults(t *testing.T) {
	for _, tc := range []struct {
		name, html string
		fail       bool
	}{
		{"unmarked", "<pre><code>bgp {}</code></pre>", false},
		{"unknown", "<pre><code class=\"language-ze-missing\">foo</code></pre>", false},
		{"empty", "<pre><code class=\"language-ze\"></code></pre>", false},
		{"unavailable", "<pre><code class=\"language-ze\">bgp {}</code></pre>", true},
		{"short", "<pre><code class=\"language-ze\">bgp {}</code></pre>", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeFixtureFile(t, filepath.Join(root, "lab.html"), tc.html)
			run := func(context.Context, string, []string, []string) ([]string, error) {
				if tc.fail {
					return nil, errors.New("validator unavailable")
				}
				return nil, nil
			}
			_, bad, err := checkSiteExamples(t.Context(), Paths{Output: root}, map[string]int{"lab.html": 1}, run)
			if err == nil && len(bad) == 0 {
				t.Fatal("publication accepted an unchecked example")
			}
		})
	}
}

// PREVENTS: a working presentation hiding a stale configuration in its download.
func TestSiteExamplesDeck(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "talks", "example")
	writeFixtureFile(t, filepath.Join(dir, "slides.md"), "```ze\nbgp { router-id 192.0.2.1; }\n```\n")
	index := filepath.Join(dir, "index.html")
	writeFixtureFile(t, index, "<html><body><script></script></body></html>")
	if _, err := bundlePresentation(index); err != nil {
		t.Fatal(err)
	}
	run := func(context.Context, string, []string, []string) ([]string, error) { return []string{""}, nil }
	paths := Paths{Output: root}
	count, bad, err := checkSiteExamples(t.Context(), paths, nil, run)
	if err != nil || count != 1 || len(bad) != 0 {
		t.Fatalf("count %d, refusals %v, error %v", count, bad, err)
	}
	if err := os.Remove(filepath.Join(dir, "index-inlined.html")); err != nil {
		t.Fatal(err)
	}
	_, bad, err = checkSiteExamples(t.Context(), paths, nil, run)
	if err == nil && len(bad) == 0 {
		t.Fatal("missing deck was accepted")
	}
}

// PREVENTS: the registered record action issuing a receipt for a page
// with an uncheckable configuration, even if a separate check was skipped.
func TestSiteExamplesBlockPublicationReceipt(t *testing.T) {
	paths, source := publicationFixture(t)
	filename := filepath.Join(paths.Output, "index.html")
	writeFixtureFile(t, filename, readArtifact(t, paths.Output, "index.html")+
		`<pre><code class="language-ze"># empty configuration</code></pre>`)
	for _, words := range [][]string{
		{"check", "output", paths.Output},
		{"record", "source", source, "output", paths.Output},
	} {
		payload, code := Answer(words)
		report, ok := payload.(checkReport)
		if !ok || code != 1 || len(report.InvalidExamples) != 1 {
			t.Fatalf("%s did not report the invalid configuration: code %d, payload %#v", words[0], code, payload)
		}
	}
	if _, err := os.Stat(publicationReceiptPath(paths)); !os.IsNotExist(err) {
		t.Fatalf("failed check wrote a receipt: %v", err)
	}
}
