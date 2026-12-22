// Design: docs/contributing/gh-pages.md -- guide example coverage and client configuration checks.
package site

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// PREVENTS: a plain fence bypassing validation, or a console transcript,
// syntax template or foreign configuration being treated as a Ze input.
func TestGuideExamplesDetectUnmarkedSettings(t *testing.T) {
	source := "---\ntitle: Settings\n---\n" +
		"```\n\n# comment\nexample-root { enabled true }\n```\n" +
		"```text\nset example-root enabled true\n```\n" +
		"```text\nset cli format json\n```\n" +
		"```\nunknown { enabled true }\n```\n" +
		"```console\nset example-root enabled true\n```\n" +
		"```template\nexample-root { <settings> }\n```\n" +
		"```vyos\nset example-root enabled true\n```\n" +
		"```negative\nexample-root { invalid }\n```\n" +
		"```ze\nexample-root { enabled true }\n```\n"
	labels, unmarked, err := guideExampleLabels([]byte(source), map[string]configNode{"example-root": {}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(unmarked, []int{7, 10}) || len(labels) != 1 || labels["ze"] != 1 {
		t.Fatalf("unmarked lines %v, marked examples %v", unmarked, labels)
	}
}

// VALIDATES: an indented code block is read like a plain fence, on its own and
// inside a list, and the reported line is the one the author must fix.
// PREVENTS: a configuration that carries no fence escaping the check, or an
// indented command or variable list being reported as one.
func TestGuideExamplesDetectIndentedSettings(t *testing.T) {
	source := "---\ntitle: Settings\n---\n" +
		"Configuration:\n\n    # comment\n    example-root {\n        enabled true\n    }\n\n" +
		"Commands:\n\n    set example-root enabled true\n\n" +
		"- Item:\n\n      example-root { enabled true }\n\n" +
		"Variables:\n\n    example.root.enabled=true\n\n" +
		"Query:\n\n    show example-root\n\n" +
		"Path:\n\n    example-root peer branch {\n        enabled true\n    }\n\n" +
		"Brace:\n\n    { }\n\n" +
		"Foreign:\n\n    unknown {\n        example-root { enabled true }\n    }\n\n" +
		"1. A paragraph of a list item is not code:\n\n    example-root { enabled true }\n"
	labels, unmarked, err := guideExampleLabels([]byte(source), map[string]configNode{"example-root": {}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(unmarked, []int{7, 13, 17, 29}) || len(labels) != 0 {
		t.Fatalf("unmarked lines %v, marked examples %v", unmarked, labels)
	}
}

// VALIDATES: every authored page the documentation producer lists is read,
// whichever family it publishes under.
// PREVENTS: a configuration escaping the check because its page is neither a
// guide nor a feature article, or such a page losing a label unnoticed.
func TestExampleScanCoversEveryAuthoredPage(t *testing.T) {
	paths := Paths{Repository: t.TempDir(), Output: t.TempDir()}
	const architecture = "docs/architecture/system-architecture.md"
	const useCase = "website/use-cases/igp-edge/index.md"
	writeArtifactFile(t, paths.Output, configTreeFile, `{"bgp":{},"bus":{}}`)
	writeArtifactFile(t, paths.Repository, architecture,
		"```ze\nbgp {}\n```\n\n```\nbus {\n}\n```\n\n    ze.gnmi.enabled=true\n")
	writeArtifactFile(t, paths.Repository, useCase, "```ze\nbgp {}\n```\n")
	writeArtifactFile(t, paths.Repository, "SECURITY.md", "Example:\n\n    bgp { router-id 192.0.2.1; }\n")
	differences, err := guideExampleDifferences(paths, map[string]map[string]int{
		"release/master/architecture/system-architecture/index.html": {"ze": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	const fix = ", put it in a fence labeled ze or with its ze- context label"
	want := []string{
		architecture + ":6 has an unmarked Ze configuration for release/master/architecture/system-architecture/index.html" + fix,
		`release/master/use-cases/igp-edge/index.html has 0 "ze" examples, ` + useCase + " has 1",
		"SECURITY.md:3 has an unmarked Ze configuration for security/index.html" + fix,
	}
	if !slices.Equal(differences, want) {
		t.Fatalf("differences %q, want %q", differences, want)
	}
}

// VALIDATES: weekly updates and blog articles are compared with the page each
// one publishes, whose address comes from the front matter.
// PREVENTS: a configuration escaping the check because its producer reads a
// directory instead of the documentation page list.
func TestExampleScanCoversWeeklyAndBlogPosts(t *testing.T) {
	paths := Paths{Repository: t.TempDir(), Output: t.TempDir()}
	writeArtifactFile(t, paths.Output, configTreeFile, `{"bgp":{},"bus":{}}`)
	writeArtifactFile(t, paths.Repository, "website/"+topicsVocabularyFile, `{"tags":{"BGP":"routing"}}`)
	writeArtifactFile(t, paths.Repository, "website/changes/posts/week.md",
		"---\ncovers: 2026-08-17 .. 2026-08-23\ntags: BGP\n---\n\n**Ze Weekly Update**\n\nThe intro.\n\n"+
			"**BGP**\n- Plugins moved:\n```\nbus {\n}\n```\n- Peers:\n```ze-peer\npeer transit-a { stale; }\n```\n")
	writeArtifactFile(t, paths.Repository, "website/blog/posts/draft-name.md",
		"---\ntitle: Probe\nauthor: Probe\ncategory: routing\nslug: probe\n---\n\n```ze\nbgp {}\n```\n\n    bgp { }\n")
	differences, err := guideExampleDifferences(paths, map[string]map[string]int{"blog/probe/index.html": {"ze": 1}})
	if err != nil {
		t.Fatal(err)
	}
	const fix = ", put it in a fence labeled ze or with its ze- context label"
	want := []string{
		"website/changes/posts/week.md:13 has an unmarked Ze configuration for project/changes/2026-08-17/index.html" + fix,
		`project/changes/2026-08-17/index.html has 0 "ze-peer" examples, website/changes/posts/week.md has 1`,
		"website/blog/posts/draft-name.md:12 has an unmarked Ze configuration for blog/probe/index.html" + fix,
	}
	if !slices.Equal(differences, want) {
		t.Fatalf("differences %q, want %q", differences, want)
	}
}

// PREVENTS: losing a context label while the page still meets its total,
// or reading a former route instead of the current versioned guide.
func TestGuideExamplesComparePublishedLabels(t *testing.T) {
	paths := Paths{Repository: t.TempDir(), Output: t.TempDir()}
	const guide = "release/master/guides/configuration-model/index.html"
	const article = "release/master/features/mcp-integration/index.html"
	writeArtifactFile(t, paths.Repository, "docs/guide/configuration.md",
		"```ze\nbgp {}\n```\n\n1. Peer\n\n   ```ze-peer\n   peer transit-a { enabled true }\n   ```\n")
	writeArtifactFile(t, paths.Repository, "docs/features/mcp-integration.md", "```ze\nenvironment {}\n```\n")
	published := map[string]map[string]int{
		guide:   {"ze": 1, "ze-peer": 1},
		article: {"ze": 1},
	}
	if _, err := guideExampleDifferences(paths, published); err == nil || !strings.Contains(err.Error(), configTreeFile) {
		t.Fatalf("expected a missing schema error, got %v", err)
	}
	writeArtifactFile(t, paths.Output, configTreeFile, `{"bgp":{},"environment":{}}`)
	if differences, err := guideExampleDifferences(paths, published); err != nil || len(differences) != 0 {
		t.Fatalf("matching published labels: %v, %v", differences, err)
	}
	published["guides/configuration-model/index.html"] = published[guide]
	published[guide] = map[string]int{"ze": 2}
	delete(published, article)
	differences, err := guideExampleDifferences(paths, published)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		guide + ` has 0 "ze-peer" examples, docs/guide/configuration.md has 1`,
		guide + ` has 2 "ze" examples, docs/guide/configuration.md has 1`,
		article + ` has 0 "ze" examples, docs/features/mcp-integration.md has 1`,
	} {
		if !slices.Contains(differences, want) {
			t.Errorf("missing %q in %v", want, differences)
		}
	}
}

// PREVENTS: rebuilding the generated RFC ledger from absent workflow files
// when a publication contains only the rendered page.
func TestGeneratedPageValidatesRenderedExamplesWithoutWorkflows(t *testing.T) {
	paths := Paths{Repository: t.TempDir(), Output: t.TempDir()}
	const page = "release/master/reference/rfcs/index.html"
	writeArtifactFile(t, paths.Output, page, `<code class="language-ze">bgp { router-id 192.0.2.1; }</code>`)
	run := func(_ context.Context, _ string, inputs, _ []string) ([]string, error) {
		if !slices.Equal(inputs, []string{"bgp { router-id 192.0.2.1; }"}) {
			t.Fatal(inputs)
		}
		return []string{""}, nil
	}
	count, bad, err := checkSiteExamples(t.Context(), paths, nil, run)
	if err != nil || count != 1 || len(bad) != 0 {
		t.Fatalf("generated page: count %d, refusals %v, error %v", count, bad, err)
	}
}

// PREVENTS: validating a laptop profile as a daemon configuration, dropping
// it from the count, or accepting an undefined profile in a published guide.
func TestSiteAIClientExample(t *testing.T) {
	paths := Paths{Output: t.TempDir()}
	const page = "release/master/guides/ssh-ai-assistant/index.html"
	const profile = `<pre><code class="language-ze-ai-client">ai {
    default-profile local;
    profile local {
        type openai-compatible;
        base-url "http://127.0.0.1:11434/v1";
        model "example";
    }
}</code></pre>`
	const daemon = `<pre><code class="language-ze">system { host lab; }</code></pre>`
	writeArtifactFile(t, paths.Output, page, profile+daemon)
	calls := 0
	run := func(_ context.Context, _ string, inputs, _ []string) ([]string, error) {
		calls++
		if !slices.Equal(inputs, []string{"system { host lab; }"}) {
			t.Fatalf("daemon inputs: %q", inputs)
		}
		return []string{""}, nil
	}
	count, bad, err := checkSiteExamples(t.Context(), paths, nil, run)
	if err != nil || count != 2 || calls != 1 || len(bad) != 0 {
		t.Fatalf("mixed examples: count %d, daemon calls %d, refusals %v, error %v", count, calls, bad, err)
	}
	invalid := strings.Replace(profile, "default-profile local", "default-profile missing", 1)
	writeArtifactFile(t, paths.Output, page, profile+invalid)
	count, bad, err = checkSiteExamples(t.Context(), paths, nil, run)
	if err != nil || count != 2 || calls != 1 || len(bad) != 1 {
		t.Fatalf("client examples: count %d, daemon calls %d, refusals %v, error %v", count, calls, bad, err)
	}
	if !strings.Contains(bad[0].Problem, page+", Ze example 2 (ze-ai-client)") ||
		!strings.Contains(bad[0].Why, "unknown AI profile") || !strings.Contains(bad[0].Why, "missing") {
		t.Fatalf("missing client parser diagnostic or example location: %+v", bad[0])
	}
}
