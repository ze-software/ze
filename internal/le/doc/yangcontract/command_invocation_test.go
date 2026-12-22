// Design: docs/guide/command-reference.md -- required values in command indexes

package docyangcontract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	clicatalog "github.com/ze-software/ze/internal/le/cli/catalog"
)

// The isolated renderer writes logical paths. The published reference sits
// beneath the development version, while llms.txt and data stay at the root.
func publishCommandReference(t *testing.T, website string) string {
	t.Helper()
	development := filepath.Join(website, "release", "master")
	if err := os.MkdirAll(development, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(website, "reference"), filepath.Join(development, "reference")); err != nil {
		t.Fatal(err)
	}
	return development
}

func publishedCommandFile(website, relative string) string {
	if strings.HasPrefix(relative, "reference/") {
		website = filepath.Join(website, "release", "master")
	}
	return filepath.Join(website, filepath.FromSlash(relative))
}

// VALIDATES: The published reference belongs to the development documentation.
// The command metadata in llms.txt remains at the website root.
// PREVENTS: Reading old unversioned command pages or ignoring stale detail pages.
func TestPublishedCommandSurfacesCheckDevelopmentReference(t *testing.T) {
	root := t.TempDir()
	expected := filepath.Join(root, "expected")
	website := filepath.Join(root, "website")
	live := []publishedCommand{{Path: "show version", Mode: "offline", ShortHelp: "Show version"}}
	for _, dir := range []string{expected, website} {
		if err := renderNativeCommandSurfaces(dir, live); err != nil {
			t.Fatal(err)
		}
	}
	publishCommandReference(t, website)
	writeDoc(t, website, "release/26.51.00/reference/command-equivalents/old/index.html", "old")
	if issues := compareRenderedCommandSurfaces(root, website, expected, live); len(issues) != 0 {
		t.Fatalf("valid development reference rejected: %+v", issues)
	}
	const stale = "release/master/reference/command-equivalents/removed/index.md"
	writeDoc(t, website, stale, "stale")
	issues := compareRenderedCommandSurfaces(root, website, expected, live)
	if len(issues) != 1 || issues[0].File != "website/"+stale {
		t.Fatalf("want only the stale development detail, got %+v", issues)
	}
}

// PREVENTS: Treating Markdown's escaped pipe in a required enum as a literal
// backslash in the command name or as a separator between columns.
func TestCommandIndexReadsRequiredAlternatives(t *testing.T) {
	const invocation = "request commit <start|end>"
	primary := "| Command | Mode | Description | Pipes |\n" +
		"| --- | --- | --- | --- |\n" +
		"| `request commit <start\\|end>` | daemon | Queue changes | none |"
	if got := primaryMarkdownCommandIdentities(primary); len(got) != 1 || got[0] != invocation {
		t.Fatalf("primary identities = %q, want %q", got, invocation)
	}
	row := "| `request commit <start\\|end>` | daemon | [details](request-commit/) |"
	got, candidate := equivalentMarkdownIndexIdentity(row)
	if !candidate || !got.valid || got.path != invocation || got.slug != "request-commit" {
		t.Fatalf("equivalent identity = %+v, candidate %t", got, candidate)
	}
}

// VALIDATES: The wiki summary uses the shortest invocation and its detail
// section stays keyed by the registry path.
// PREVENTS: A complete Usage line concealing a missing value in the index.
func TestWikiSummaryRequiresInvocation(t *testing.T) {
	entry := clicatalog.Entry{
		Path:      "show interface name",
		Usage:     "show interface name <name> [detail]",
		Mode:      "read-only",
		ShortHelp: "Show interface",
	}
	live := []publishedCommand{{
		Path: entry.Path, Usage: entry.Usage, Mode: entry.Mode, ShortHelp: entry.ShortHelp,
	}}
	generated, err := clicatalog.Render([]clicatalog.Entry{entry})
	if err != nil {
		t.Fatal(err)
	}
	if issues := validateGeneratedWikiCommandSurface(generated, live); len(issues) != 0 {
		t.Fatalf("correct wiki summary rejected: %+v", issues)
	}
	stale := strings.Replace(string(generated), "| `show interface name <name>` |", "| `show interface name` |", 1)
	if stale == string(generated) {
		t.Fatal("required interface name missing from generated wiki summary")
	}
	issues := validateGeneratedWikiCommandSurface([]byte(stale), live)
	if !strings.Contains((DriftReport{Issues: issues}).Text(), "wiki command summary row") {
		t.Fatalf("missing interface name escaped the wiki summary check: %+v", issues)
	}
}

// VALIDATES: Website command rows, equivalent links and the Markdown title
// include required values. Anchors and detail URLs keep the registry slug.
// PREVENTS: A valid link or a separate Usage field masking a stale invocation.
func TestCommandSurfacesRequireInvocation(t *testing.T) {
	live := []publishedCommand{{
		Path: "show interface name", Usage: "show interface name <name> [detail]",
		Mode: "read-only", ShortHelp: "Show interface",
	}}
	for _, tc := range []struct {
		file, visible, stale string
	}{
		{"reference/cli/index.html", `id="cmd-show-interface-name"><td><code>show interface name &lt;name&gt;</code>`, `id="cmd-show-interface-name"><td><code>show interface name</code>`},
		{"reference/cli/index.md", "| `show interface name <name>` |", "| `show interface name` |"},
		{"reference/command-equivalents/index.html", `href="show-interface-name/"><code>show interface name &lt;name&gt;</code>`, `href="show-interface-name/"><code>show interface name</code>`},
		{"reference/command-equivalents/index.md", "[`show interface name <name>`](show-interface-name/)", "[`show interface name`](show-interface-name/)"},
		{"reference/command-equivalents/show-interface-name/index.md", "# `show interface name <name>`", "# `show interface name`"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			root := t.TempDir()
			website := filepath.Join(root, "website")
			if err := renderNativeCommandSurfaces(website, live); err != nil {
				t.Fatal(err)
			}
			development := publishCommandReference(t, website)
			if issues := validateCommandSurfacesAt(root, development, website, live); len(issues) != 0 {
				t.Fatalf("valid invocation rejected: %+v", issues)
			}
			mutatePublishedCommandSurface(t, root, tc.file, tc.visible, tc.stale)
			issues := validateCommandSurfacesAt(root, development, website, live)
			if !strings.Contains((DriftReport{Issues: issues}).Text(), tc.file) {
				t.Fatalf("missing interface name escaped the check for %s: %+v", tc.file, issues)
			}
		})
	}
}
