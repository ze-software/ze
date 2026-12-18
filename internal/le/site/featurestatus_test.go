// Design: docs/contributing/feature-maturity.md -- /reference/feature-status/ derives directly from features/*.md
// Related: featurestatus.go -- the producer these tests exercise
package site

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFeatureStatusPageRendersTerminologyAndFormattedGroups validates the
// dedicated /reference/feature-status/ producer: #terminology anchors,
// separate linked Scope + Level bubbles, multi-paragraph breaking of long
// single-block descriptions, Scope gaps callout, RFC links, and mirror output.
func TestFeatureStatusPageRendersTerminologyAndFormattedGroups(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "website")
	output := t.TempDir()

	writeFixtureFile(t, filepath.Join(source, "data", releaseComponentsFile), `{
  "quarter": "2026-10-01",
  "release": [
    {"id": "ospf", "short": "OSPF", "title": "OSPF (v2 and v3)", "specs": []},
    {"id": "bgp", "short": "BGP", "title": "BGP", "specs": []}
  ],
  "after": []
}`)
	writeFixtureFile(t, filepath.Join(source, "data", "page-links.json"), `{"sections":[]}`)
	writeFixtureFile(t, filepath.Join(root, "standards", "rfc", "short", "rfc2328.md"), "# RFC 2328\n")
	writeFixtureFile(t, filepath.Join(output, filepath.FromSlash(factsFile)), `{"interop":{"scenarios_display":"200"}}`)

	longProse := strings.Join([]string{
		"Native OSPF engine with one config root for IPv4 and IPv6.",
		"Multi-area SPF computes intra-area and inter-area routes across ABR boundaries.",
		"Stub and NSSA areas translate Type 7 LSAs to Type 5 per RFC 3101.",
		"<!-- source: internal/plugins/ospf/nssa.go -- applyNSSADefaults -->",
		"Virtual links span transit areas with routed transport and backbone V-bit signaling.",
		"Graceful Restart preserves forwarding state across restarts on both address families.",
		"Segment Routing installs Prefix-SID and Adjacency-SID labels through the shared MPLS bus.",
		"Per-interface authentication supports key chains with hitless rotation and replay protection.",
		"ECMP forwarding installs balanced multi-path next-hops directly into the kernel FIB.",
		"BFD integration accelerates link failure detection and triggers fast SPF recomputation.",
		"Redistribution imports and exports connected, static, and BGP prefixes through shared route policies.",
	}, " ")

	writeFixtureFile(t, filepath.Join(root, "features", "ospf.md"),
		"# OSPF\n\n## Meta\n\n| Field | Value |\n|---|---|\n"+
			"| Name | OSPF |\n| Page | docs/guide/ospf.md |\n| Kind | protocol |\n| Subsystem | ospf |\n"+
			"| Scope | partial |\n| Scope gaps | single-ABR NSSA default, LFA FIB install |\n| Level | experimental |\n"+
			"| Components | internal/plugins/ospf |\n| Real-path tests | test/ospf/a.ci, test/ospf/b.ci |\n"+
			"| Interop | bgp/ospf-frr |\n| RFCs | rfc2328 |\n| Docs | docs/guide/ospf.md |\n\n"+
			"## Description\n\n"+longProse+"\n")

	writeFixtureFile(t, filepath.Join(root, "features", "irr.md"),
		"# IRR Filtering\n\n## Meta\n\n| Field | Value |\n|---|---|\n"+
			"| Name | IRR Filtering |\n| Kind | daemon |\n| Subsystem | bgp |\n"+
			"| Scope | complete |\n| Level | stub-backed |\n| Components | internal/irr |\n\n"+
			"## Description\n\nFilters prefixes using {{ze:interop.scenarios_display}} scenarios.\n\n- Bullet one\n- Bullet two\n")

	routes, err := renderFeatureStatus(Paths{Repository: root, Source: source, Output: output})
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 || routes[0] != featureStatusRoute {
		t.Fatalf("routes = %v, want [%s]", routes, featureStatusRoute)
	}

	pageBytes, err := os.ReadFile(filepath.Join(output, filepath.FromSlash(featureStatusDest)))
	if err != nil {
		t.Fatal(err)
	}
	page := string(pageBytes)

	// Every terminology anchor must exist so site-wide status bubbles resolve.
	for _, want := range []string{
		`id="terminology"`,
		`id="term-complete"`,
		`id="term-partial"`,
		`id="term-future"`,
		`id="term-rejected"`,
		`id="term-supported"`,
		`id="term-experimental"`,
		`id="term-stub-backed"`,
		`What <strong>Supported</strong> requires (6 automated gates)`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("feature-status page lacks %s", want)
		}
	}

	// Separate linked Scope and Evidence-level bubbles.
	for _, want := range []string{
		`<a class="fs-badge fs-badge-partial" href="#term-partial" title="What Partial means">Partial</a>`,
		`<a class="fs-badge fs-badge-experimental" href="#term-experimental" title="What Experimental means">Experimental</a>`,
		`<a class="fs-badge fs-badge-complete" href="#term-complete" title="What Complete means">Complete</a>`,
		`<a class="fs-badge fs-badge-stub" href="#term-stub-backed" title="What Stub-backed means">Stub-backed</a>`,
		`<p class="fs-excerpt">Filters prefixes using <span data-ze-stat="interop.scenarios_display">200</span> scenarios.</p>`,
		`href="../../quality/rfc-compliance/rfc2328/">RFC 2328</a>`,
		`<li>single-ABR NSSA default</li>`,
		`<li>LFA FIB install</li>`,
		`<li>Bullet one</li>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("feature-status page lacks %s", want)
		}
	}

	// Long legacy single-block prose must be broken into multiple paragraphs and
	// must not leak source comments or glue sentences together.
	ospfSection := sliceBetween(t, page, `id="feature-ospf"`, `</details>`)
	if strings.Count(ospfSection, "<p>") < 3 {
		t.Errorf("long OSPF description was not broken into readable paragraphs:\n%s", ospfSection)
	}
	if strings.Contains(ospfSection, "source:") || strings.Contains(ospfSection, "RFC 3101.Virtual") {
		t.Errorf("source comment leaked or glued sentences:\n%s", ospfSection)
	}

	mirrorBytes, err := os.ReadFile(filepath.Join(output, filepath.FromSlash(featureStatusDirectory+"/"+pageMirrorFile)))
	if err != nil {
		t.Fatal(err)
	}
	mirror := string(mirrorBytes)
	for _, want := range []string{"# Feature status", "## Status terminology", "## OSPF (v2 and v3)", "### OSPF", "**Scope gaps:**", "- single-ABR NSSA default", "200 scenarios"} {
		if !strings.Contains(mirror, want) {
			t.Errorf("feature-status mirror lacks %q", want)
		}
	}
}
