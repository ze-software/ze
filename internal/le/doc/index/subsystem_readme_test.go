// VALIDATES: subsystem README.md resolution, required-section parsing,
// dedicated primary design doc validation (rejecting core-design.md),
// CoveringPages multi-line // Design: parsing and own-directory anchor bounds,
// baseline reading, and BenchmarkCoveragePath latency.
// PREVENTS: nested packages missing enclosing README.md, core-design.md
// satisfying a subsystem primary design doc, ancestor source anchors falsely
// covering nested files, or dropped // Design: headers.
package docindex

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const validSubsystemReadmeBody = `# Firewall (internal/component/firewall)

Owns firewall policy lowering and backend verification. Does not own BGP routing.

## Primary design document (read first)

- ` + "`docs/architecture/firewall/overview.md`" + `

## What to read before editing

| Document | Why |
|----------|-----|
| ` + "`ai/doors/system.md`" + ` | Platform boundaries and registration |

## Packages here

- ` + "`internal/component/firewall`" + ` -- firewall lowering and verification
`

func TestSubsystemReadmeWalksUpToRoot(t *testing.T) {
	root := tree(t, map[string]string{
		"internal/component/firewall/README.md":           validSubsystemReadmeBody,
		"internal/component/firewall/nft/sub/apply.go":    "package sub\n",
		"internal/component/bgp/README.md":                validSubsystemReadmeBody,
		"internal/component/bgp/plugins/rib/README.md":    validSubsystemReadmeBody,
		"internal/component/bgp/plugins/rib/sub/store.go": "package sub\n",
		"internal/core/README.md":                         validSubsystemReadmeBody,
		"internal/core/rib/README.md":                     validSubsystemReadmeBody,
		"internal/core/rib/sub/table.go":                  "package sub\n",
		"internal/core/clock/sub/clock.go":                "package sub\n",
		"internal/plugins/static/apply.go":                "package static\n",
		"examples/quickstart/ze.conf":                     "system {}\n",
		"docs/architecture/firewall/overview.md":          "# Firewall\n",
		"ai/doors/system.md":                              "# System\n",
	})

	cases := []struct {
		name       string
		rel        string
		wantReadme string
		wantSubDir string
		wantFound  bool
	}{
		{
			name:       "nested component subpackage",
			rel:        "internal/component/firewall/nft/sub/apply.go",
			wantReadme: "internal/component/firewall/README.md",
			wantSubDir: "internal/component/firewall",
			wantFound:  true,
		},
		{
			name:       "bgp plugin wins over bgp component",
			rel:        "internal/component/bgp/plugins/rib/sub/store.go",
			wantReadme: "internal/component/bgp/plugins/rib/README.md",
			wantSubDir: "internal/component/bgp/plugins/rib",
			wantFound:  true,
		},
		{
			name:       "major core subsystem uses its own readme",
			rel:        "internal/core/rib/sub/table.go",
			wantReadme: "internal/core/rib/README.md",
			wantSubDir: "internal/core/rib",
			wantFound:  true,
		},
		{
			name:       "leaf core helper inherits internal/core readme",
			rel:        "internal/core/clock/sub/clock.go",
			wantReadme: "internal/core/README.md",
			wantSubDir: "internal/core",
			wantFound:  true,
		},
		{
			name:       "missing plugin readme still returns subsystem dir",
			rel:        "internal/plugins/static/apply.go",
			wantReadme: "internal/plugins/static/README.md",
			wantSubDir: "internal/plugins/static",
			wantFound:  false,
		},
		{
			name:       "outside required subsystem trees",
			rel:        "examples/quickstart/ze.conf",
			wantReadme: "",
			wantSubDir: "",
			wantFound:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotReadme, gotSubDir, gotFound := FindSubsystemReadme(root, tc.rel)
			if gotReadme != tc.wantReadme || gotSubDir != tc.wantSubDir || gotFound != tc.wantFound {
				t.Errorf("FindSubsystemReadme(%q) = (%q, %q, %v), want (%q, %q, %v)",
					tc.rel, gotReadme, gotSubDir, gotFound, tc.wantReadme, tc.wantSubDir, tc.wantFound)
			}
		})
	}

	dirs, err := RequiredSubsystemDirs(root)
	if err != nil {
		t.Fatalf("RequiredSubsystemDirs: %v", err)
	}
	for _, want := range []string{
		"internal/component/bgp",
		"internal/component/bgp/plugins/rib",
		"internal/component/firewall",
		"internal/core",
		"internal/core/rib",
		"internal/plugins/static",
	} {
		if !slices.Contains(dirs, want) {
			t.Errorf("RequiredSubsystemDirs missing %q: %v", want, dirs)
		}
	}
	if slices.Contains(dirs, "internal/core/clock") {
		t.Errorf("leaf core dir internal/core/clock should not be a required subsystem dir: %v", dirs)
	}
}

func TestSubsystemReadmeRejectsCoreDesignAsPrimary(t *testing.T) {
	root := tree(t, map[string]string{
		"docs/architecture/core-design.md":       "# Core Design\n",
		"docs/architecture/firewall/overview.md": "# Firewall\n",
		"docs/contributing/navigating.md":        "# Navigating\n",
		"ai/doors/system.md":                     "# System\n",
		"internal/component/catchall/README.md": `# Catchall (internal/component/catchall)

Uses catch-all core-design.md as primary.

## Primary design document (read first)

- ` + "`docs/architecture/core-design.md`" + `

## What to read before editing

| Document | Why |
|----------|-----|
| ` + "`ai/doors/system.md`" + ` | Boundaries |

## Packages here

- ` + "`internal/component/catchall`" + ` -- demo
`,
		"internal/component/nonarch/README.md": `# NonArch (internal/component/nonarch)

Points outside docs/architecture/.

## Primary design document (read first)

- ` + "`docs/contributing/navigating.md`" + `

## What to read before editing

| Document | Why |
|----------|-----|
| ` + "`ai/doors/system.md`" + ` | Boundaries |

## Packages here

- ` + "`internal/component/nonarch`" + ` -- demo
`,
		"internal/component/valid/README.md": `# Valid (internal/component/valid)

Valid subsystem index using relative markdown link.

## Primary design document (read first)

- [Firewall Overview](../../../docs/architecture/firewall/overview.md)

## What to read before editing

| Document | Why |
|----------|-----|
| [System door](../../../ai/doors/system.md) | Platform boundaries |

## Packages here

- ` + "`internal/component/valid`" + ` -- valid package
`,
	})

	catchall, err := ParseSubsystemReadme(root, "internal/component/catchall/README.md")
	if err != nil {
		t.Fatalf("ParseSubsystemReadme(catchall): %v", err)
	}
	if catchall.Valid() {
		t.Fatalf("catchall README should be invalid, got Valid()=true")
	}
	if !catchall.PrimaryIsCatchAll {
		t.Errorf("catchall.PrimaryIsCatchAll = false, want true")
	}
	if catchall.PrimaryDesignDoc != "" {
		t.Errorf("catchall.PrimaryDesignDoc = %q, want empty", catchall.PrimaryDesignDoc)
	}
	if len(catchall.Problems) == 0 || !strings.Contains(catchall.Problems[0].Message, CoreDesignCatchAll) {
		t.Errorf("expected catch-all problem naming %s, got %+v", CoreDesignCatchAll, catchall.Problems)
	}

	nonArch, err := ParseSubsystemReadme(root, "internal/component/nonarch/README.md")
	if err != nil {
		t.Fatalf("ParseSubsystemReadme(nonarch): %v", err)
	}
	if nonArch.Valid() {
		t.Fatalf("non-docs/architecture primary doc should be invalid")
	}
	if nonArch.PrimaryDesignDoc != "" {
		t.Errorf("nonArch.PrimaryDesignDoc = %q, want empty", nonArch.PrimaryDesignDoc)
	}

	valid, err := ParseSubsystemReadme(root, "internal/component/valid/README.md")
	if err != nil {
		t.Fatalf("ParseSubsystemReadme(valid): %v", err)
	}
	if !valid.Valid() {
		t.Fatalf("valid README reported problems: %+v", valid.Problems)
	}
	if valid.PrimaryDesignDoc != "docs/architecture/firewall/overview.md" {
		t.Errorf("valid.PrimaryDesignDoc = %q, want docs/architecture/firewall/overview.md", valid.PrimaryDesignDoc)
	}
	if !slices.Equal(valid.ReadBeforeEditing, []string{"ai/doors/system.md"}) {
		t.Errorf("valid.ReadBeforeEditing = %v, want [ai/doors/system.md]", valid.ReadBeforeEditing)
	}
}

func TestCoverageReadsEveryDesignLine(t *testing.T) {
	root := tree(t, map[string]string{
		"ai/doors/system.md":                     "# System\n",
		"docs/architecture/firewall/overview.md": "# Firewall\n",
		"docs/architecture/firewall/rules.md":    "# Rules\n",
		"docs/architecture/firewall/backend.md":  "# Backend\n",
		"internal/component/firewall/README.md":  validSubsystemReadmeBody,
		"internal/component/firewall/apply.go": "// Design: docs/architecture/firewall/rules.md -- rule lowering\n" +
			"// Design: docs/architecture/firewall/backend.md -- backend contract\n" +
			"package firewall\n",
		"internal/component/firewall/apply_test.go":  "package firewall\n",
		"internal/component/firewall/orphan_test.go": "package firewall\n",
		"internal/component/firewall/doc.go":         "package firewall\n",
		"internal/component/firewall/types_gen.go":   "// Code generated by test; DO NOT EDIT.\npackage firewall\n",
		"internal/component/firewall/schema/fw.yang": "module fw {}\n",
	})

	cov, err := CoveringPages(root, "internal/component/firewall/apply.go")
	if err != nil {
		t.Fatalf("CoveringPages(apply.go): %v", err)
	}
	if !cov.Covered || cov.Class != CoverageClassCovered {
		t.Fatalf("apply.go coverage = (%v, %q), want (true, %q)", cov.Covered, cov.Class, CoverageClassCovered)
	}
	wantDeclared := []string{
		"docs/architecture/firewall/backend.md",
		"docs/architecture/firewall/rules.md",
	}
	if !slices.Equal(cov.DeclaredPages, wantDeclared) {
		t.Errorf("DeclaredPages = %v, want %v", cov.DeclaredPages, wantDeclared)
	}
	wantRequired := []string{
		"internal/component/firewall/README.md",
		"docs/architecture/firewall/overview.md",
		"docs/architecture/firewall/backend.md",
		"docs/architecture/firewall/rules.md",
	}
	if !slices.Equal(cov.RequiredPages, wantRequired) {
		t.Errorf("RequiredPages = %v, want %v", cov.RequiredPages, wantRequired)
	}

	// Same-stem _test.go inherits apply.go's declared pages.
	testCov, err := CoveringPages(root, "internal/component/firewall/apply_test.go")
	if err != nil {
		t.Fatalf("CoveringPages(apply_test.go): %v", err)
	}
	if !slices.Equal(testCov.DeclaredPages, wantDeclared) {
		t.Errorf("apply_test.go DeclaredPages = %v, want %v", testCov.DeclaredPages, wantDeclared)
	}

	// Non-stem _test.go and doc.go inherit package union.
	orphanTestCov, err := CoveringPages(root, "internal/component/firewall/orphan_test.go")
	if err != nil {
		t.Fatalf("CoveringPages(orphan_test.go): %v", err)
	}
	if !slices.Equal(orphanTestCov.DeclaredPages, wantDeclared) {
		t.Errorf("orphan_test.go DeclaredPages = %v, want %v", orphanTestCov.DeclaredPages, wantDeclared)
	}
	docCov, err := CoveringPages(root, "internal/component/firewall/doc.go")
	if err != nil {
		t.Fatalf("CoveringPages(doc.go): %v", err)
	}
	if !slices.Equal(docCov.DeclaredPages, wantDeclared) {
		t.Errorf("doc.go DeclaredPages = %v, want %v", docCov.DeclaredPages, wantDeclared)
	}

	// Generated .go requires no pages and counts as covered.
	genCov, err := CoveringPages(root, "internal/component/firewall/types_gen.go")
	if err != nil {
		t.Fatalf("CoveringPages(types_gen.go): %v", err)
	}
	if !genCov.Covered || len(genCov.RequiredPages) != 0 {
		t.Errorf("types_gen.go = (covered=%v, required=%v), want (true, empty)", genCov.Covered, genCov.RequiredPages)
	}

	// .yang file falls back to nearest enclosing package's // Design: pages.
	yangCov, err := CoveringPages(root, "internal/component/firewall/schema/fw.yang")
	if err != nil {
		t.Fatalf("CoveringPages(fw.yang): %v", err)
	}
	if !slices.Equal(yangCov.DeclaredPages, wantDeclared) {
		t.Errorf("fw.yang DeclaredPages = %v, want %v", yangCov.DeclaredPages, wantDeclared)
	}

	// Non-existent path walks up to nearest existing ancestor directory.
	newCov, err := CoveringPages(root, "internal/component/firewall/future/new.go")
	if err != nil {
		t.Fatalf("CoveringPages(future/new.go): %v", err)
	}
	if newCov.PrimaryDesignDoc != "docs/architecture/firewall/overview.md" {
		t.Errorf("future/new.go PrimaryDesignDoc = %q, want docs/architecture/firewall/overview.md", newCov.PrimaryDesignDoc)
	}
	if !slices.Equal(newCov.DeclaredPages, wantDeclared) {
		t.Errorf("future/new.go DeclaredPages = %v, want %v", newCov.DeclaredPages, wantDeclared)
	}
}

func TestCoverageAncestorAnchorDoesNotCover(t *testing.T) {
	root := tree(t, map[string]string{
		"ai/doors/system.md": "# System\n",
		"docs/architecture/firewall/overview.md": "# Firewall\n\n" +
			"<!-- source: internal/component/firewall/ -->\n",
		"internal/component/firewall/README.md":       validSubsystemReadmeBody,
		"internal/component/firewall/direct.go":       "package firewall\n",
		"internal/component/firewall/nested/child.go": "package nested\n",
	})

	directCov, err := CoveringPages(root, "internal/component/firewall/direct.go")
	if err != nil {
		t.Fatalf("CoveringPages(direct.go): %v", err)
	}
	if !directCov.Covered || directCov.Class != CoverageClassCovered {
		t.Errorf("direct.go with own-directory anchor = (%v, %q), want (true, %q)",
			directCov.Covered, directCov.Class, CoverageClassCovered)
	}
	if !slices.Equal(directCov.AnchorPages, []string{"docs/architecture/firewall/overview.md"}) {
		t.Errorf("direct.go AnchorPages = %v, want [docs/architecture/firewall/overview.md]", directCov.AnchorPages)
	}

	nestedCov, err := CoveringPages(root, "internal/component/firewall/nested/child.go")
	if err != nil {
		t.Fatalf("CoveringPages(nested/child.go): %v", err)
	}
	if nestedCov.Covered {
		t.Errorf("nested/child.go should NOT be covered by ancestor directory anchor: %+v", nestedCov)
	}
	if nestedCov.Class != CoverageClassHardUncovered {
		t.Errorf("nested/child.go Class = %q, want %q", nestedCov.Class, CoverageClassHardUncovered)
	}
	if len(nestedCov.AnchorPages) != 0 {
		t.Errorf("nested/child.go AnchorPages = %v, want empty (ancestor anchors must not match)", nestedCov.AnchorPages)
	}
}

// VALIDATES: a `<!-- source: -->` anchor naming a shell script under
// third_party/ covers it, and so does the next name of the same anchor, read
// relative to the first one's directory.
// PREVENTS: every edit of a shell build script under third_party/ refused as
// hard-uncovered. A shell file carries no `// Design:` header the index reads,
// so an anchor is its only covering edge, and an anchor root list without
// third_party/ dropped every such anchor.
//
// MUTATION: (internal/le/doc/consistency/decisionsbinding.go, `"third_party/",`
// removed from anchorPathRoots) leaves both scripts with no anchor page, hard
// uncovered, and turns the test red.
func TestCoverageThirdPartyAnchorCovers(t *testing.T) {
	const pageRel = "docs/architecture/third_party/unkernel.md"
	scripts := []string{"third_party/unkernel/build.sh", "third_party/unkernel/build-image.sh"}
	root := tree(t, map[string]string{
		pageRel:    "# Unkernel\n\n<!-- source: third_party/unkernel/build.sh, build-image.sh -- guest image build -->\n",
		scripts[0]: "#!/bin/sh\n",
		scripts[1]: "#!/bin/sh\n",
	})

	for _, rel := range scripts {
		cov, err := CoveringPages(root, rel)
		if err != nil {
			t.Fatalf("CoveringPages(%s): %v", rel, err)
		}
		if !slices.Equal(cov.AnchorPages, []string{pageRel}) {
			t.Errorf("%s AnchorPages = %v, want [%s]", rel, cov.AnchorPages, pageRel)
		}
		if !cov.Covered || cov.Class != CoverageClassCovered {
			t.Errorf("%s anchored by %s = (%v, %q), want (true, %q)",
				rel, pageRel, cov.Covered, cov.Class, CoverageClassCovered)
		}
	}
}

// VALIDATES: a `<!-- source: -->` anchor naming a shell script under website/
// covers it, and so does the next name of the same anchor, read relative to
// the first one's directory.
// PREVENTS: every edit of website/serve-website.sh refused as hard-uncovered.
// A shell file carries no `// Design:` header the index reads, so an anchor is
// its only covering edge, and an anchor root list without website/ dropped
// every such anchor.
//
// MUTATION: (internal/le/doc/consistency/decisionsbinding.go, `"website/",`
// removed from anchorPathRoots) leaves both scripts with no anchor page, hard
// uncovered, and turns the test red.
func TestCoverageWebsiteAnchorCovers(t *testing.T) {
	const pageRel = "docs/contributing/gh-pages.md"
	scripts := []string{"website/serve-website.sh", "website/tools/preview.sh"}
	root := tree(t, map[string]string{
		pageRel:    "# Website\n\n<!-- source: website/serve-website.sh, tools/preview.sh -- review server -->\n",
		scripts[0]: "#!/usr/bin/env bash\n",
		scripts[1]: "#!/usr/bin/env bash\n",
	})

	for _, rel := range scripts {
		cov, err := CoveringPages(root, rel)
		if err != nil {
			t.Fatalf("CoveringPages(%s): %v", rel, err)
		}
		if !slices.Equal(cov.AnchorPages, []string{pageRel}) {
			t.Errorf("%s AnchorPages = %v, want [%s]", rel, cov.AnchorPages, pageRel)
		}
		if !cov.Covered || cov.Class != CoverageClassCovered {
			t.Errorf("%s anchored by %s = (%v, %q), want (true, %q)",
				rel, pageRel, cov.Covered, cov.Class, CoverageClassCovered)
		}
	}
}

// VALIDATES: a file that does not exist yet, of a governed extension, is
// covered by an anchor naming its exact path or its own directory, and owes
// that anchor page as an existing script does; a new file in the same
// directory that no anchor names stays uncovered.
// PREVENTS: the Write that creates a script a design page already anchors
// (third_party/unkernel/install-toolchain.sh) refused as hard-uncovered,
// because a path not on disk was looked up only by its nearest existing
// ancestor directory and never by its own path.
//
// MUTATION: (covering_pages.go, the `!exists` branch's governed-extension
// block that adds `own := directAnchorPages(root, rel, path.Dir(rel), anchored,
// false)` removed) leaves the named new script with no anchor page and turns
// the first case red.
// MUTATION: (covering_pages.go, `useAnchorsAsRequired = isAnchoredNonGoExt(rel)
// && len(own) > 0` removed from the `!exists` branch) drops the anchor page
// from the new script's required reading and turns the first case red.
func TestCoverageNewFileExactAnchorCovers(t *testing.T) {
	const (
		unkernelPage = "docs/architecture/third_party/unkernel.md"
		labPage      = "docs/architecture/third_party/lab.md"
	)
	root := tree(t, map[string]string{
		unkernelPage:                    "# Unkernel\n\n<!-- source: third_party/unkernel/build.sh, install-toolchain.sh -- toolchain -->\n",
		labPage:                         "# Lab\n\n<!-- source: third_party/lab/ -- lab scripts -->\n",
		"third_party/unkernel/build.sh": "#!/bin/sh\n",
		"third_party/lab/run.sh":        "#!/bin/sh\n",
	})

	cases := []struct {
		name    string
		rel     string
		anchors []string
		covered bool
	}{
		{"exact-path-anchor", "third_party/unkernel/install-toolchain.sh", []string{unkernelPage}, true},
		{"sibling-named-by-no-anchor", "third_party/unkernel/other.sh", nil, false},
		{"own-directory-anchor", "third_party/lab/new.sh", []string{labPage}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cov, err := CoveringPages(root, tc.rel)
			if err != nil {
				t.Fatalf("CoveringPages(%s): %v", tc.rel, err)
			}
			if !slices.Equal(cov.AnchorPages, tc.anchors) {
				t.Errorf("%s AnchorPages = %v, want %v", tc.rel, cov.AnchorPages, tc.anchors)
			}
			if !tc.covered {
				if cov.Covered || cov.Class != CoverageClassHardUncovered {
					t.Errorf("%s = (%v, %q), want (false, %q)", tc.rel, cov.Covered, cov.Class, CoverageClassHardUncovered)
				}
				return
			}
			if !cov.Covered || cov.Class != CoverageClassCovered {
				t.Errorf("%s = (%v, %q), want (true, %q)", tc.rel, cov.Covered, cov.Class, CoverageClassCovered)
			}
			for _, page := range tc.anchors {
				if !slices.Contains(cov.RequiredPages, page) {
					t.Errorf("%s RequiredPages = %v, want it to hold anchor page %s", tc.rel, cov.RequiredPages, page)
				}
			}
		})
	}
}

func TestBaselineEntriesMissingEmptyAndPopulated(t *testing.T) {
	root := tree(t, map[string]string{})
	entries, active, err := BaselineEntries(root)
	if err != nil {
		t.Fatalf("BaselineEntries(missing): %v", err)
	}
	if active || len(entries) != 0 {
		t.Fatalf("missing baseline = (%v, %v), want (nil, false)", entries, active)
	}

	emptyRoot := tree(t, map[string]string{
		CoverageBaselineRel: "# header comment only\n\n# another comment\n",
	})
	entries, active, err = BaselineEntries(emptyRoot)
	if err != nil {
		t.Fatalf("BaselineEntries(empty): %v", err)
	}
	if active || len(entries) != 0 {
		t.Fatalf("comment-only baseline = (%v, %v), want (nil, false)", entries, active)
	}

	popRoot := tree(t, map[string]string{
		CoverageBaselineRel: "# baseline\ninternal/plugins/static\ninternal/component/firewall\ninternal/plugins/static\n",
	})
	entries, active, err = BaselineEntries(popRoot)
	if err != nil {
		t.Fatalf("BaselineEntries(populated): %v", err)
	}
	if !active {
		t.Fatalf("populated baseline active = false, want true")
	}
	want := []string{"internal/component/firewall", "internal/plugins/static"}
	if !slices.Equal(entries, want) {
		t.Errorf("populated entries = %v, want %v", entries, want)
	}
}

func TestCoverageRejectsInvalidSubsystemReadme(t *testing.T) {
	brokenLinkRoot := tree(t, map[string]string{
		"docs/architecture/firewall/overview.md": "# Firewall\n",
		"internal/component/firewall/README.md": `# Firewall (internal/component/firewall)

Owns firewall lowering.

## Primary design document (read first)

- ` + "`docs/architecture/firewall/overview.md`" + `

## What to read before editing

| Document | Why |
|----------|-----|
| ` + "`docs/architecture/missing.md`" + ` | Broken link |

## Packages here

- ` + "`internal/component/firewall`" + ` -- firewall lowering
`,
		"internal/component/firewall/apply.go": "// Design: docs/architecture/firewall/overview.md -- apply\npackage firewall\n",
	})

	cov, err := CoveringPages(brokenLinkRoot, "internal/component/firewall/apply.go")
	if err != nil {
		t.Fatalf("CoveringPages(broken link README): %v", err)
	}
	if cov.Covered {
		t.Errorf("apply.go with broken README link classified Covered=true, want false (%+v)", cov)
	}
	if cov.Class != CoverageClassMissingReadme {
		t.Errorf("apply.go with broken README link Class = %q, want %q", cov.Class, CoverageClassMissingReadme)
	}
	if len(cov.ReadmeProblems) == 0 {
		t.Errorf("expected non-empty ReadmeProblems for broken link README")
	}

	missingSectionRoot := tree(t, map[string]string{
		"ai/doors/system.md":                     "# System\n",
		"docs/architecture/firewall/overview.md": "# Firewall\n",
		"internal/component/firewall/README.md": `# Firewall (internal/component/firewall)

Owns firewall lowering.

## Primary design document (read first)

- ` + "`docs/architecture/firewall/overview.md`" + `

## What to read before editing

| Document | Why |
|----------|-----|
| ` + "`ai/doors/system.md`" + ` | Platform boundaries |
`,
		"internal/component/firewall/apply.go": "// Design: docs/architecture/firewall/overview.md -- apply\npackage firewall\n",
	})

	cov, err = CoveringPages(missingSectionRoot, "internal/component/firewall/apply.go")
	if err != nil {
		t.Fatalf("CoveringPages(missing section README): %v", err)
	}
	if cov.Covered {
		t.Errorf("apply.go with missing ## Packages here classified Covered=true, want false (%+v)", cov)
	}
	if cov.Class != CoverageClassMissingReadme {
		t.Errorf("apply.go with missing ## Packages here Class = %q, want %q", cov.Class, CoverageClassMissingReadme)
	}
	if len(cov.ReadmeProblems) == 0 {
		t.Errorf("expected non-empty ReadmeProblems for missing section README")
	}
}

func TestSubsystemReadmeRejectsSymlinkEscapes(t *testing.T) {
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "outside.md")
	if err := os.WriteFile(outsideFile, []byte(validSubsystemReadmeBody), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	root := tree(t, map[string]string{
		"ai/doors/system.md":                     "# System\n",
		"docs/architecture/firewall/overview.md": "# Firewall\n",
		"internal/component/escape/a.go":         "package escape\n",
		"internal/component/badprimary/README.md": `# BadPrimary (internal/component/badprimary)

Points to symlink escaping root.

## Primary design document (read first)

- ` + "`docs/architecture/firewall/escape-primary.md`" + `

## What to read before editing

| Document | Why |
|----------|-----|
| ` + "`ai/doors/system.md`" + ` | Platform boundaries |

## Packages here

- ` + "`internal/component/badprimary`" + ` -- badprimary
`,
		"internal/component/badread/README.md": `# BadRead (internal/component/badread)

Points to symlink escaping root in What to read.

## Primary design document (read first)

- ` + "`docs/architecture/firewall/overview.md`" + `

## What to read before editing

| Document | Why |
|----------|-----|
| ` + "`ai/doors/escape-door.md`" + ` | Escapes root |

## Packages here

- ` + "`internal/component/badread`" + ` -- badread
`,
		"internal/component/internalalias/README.md": `# Alias (internal/component/internalalias)

Uses an in-root symlink to an architecture doc.

## Primary design document (read first)

- ` + "`docs/architecture/firewall/alias.md`" + `

## What to read before editing

| Document | Why |
|----------|-----|
| ` + "`ai/doors/system.md`" + ` | Platform boundaries |

## Packages here

- ` + "`internal/component/internalalias`" + ` -- alias
`,
	})

	// Symlink escaping root for README.md itself.
	if err := os.Symlink(outsideFile, filepath.Join(root, "internal", "component", "escape", "README.md")); err != nil {
		t.Fatalf("symlink README.md: %v", err)
	}
	if _, _, found := FindSubsystemReadme(root, "internal/component/escape/a.go"); found {
		t.Errorf("FindSubsystemReadme accepted README.md symlink escaping root")
	}
	if _, err := ParseSubsystemReadme(root, "internal/component/escape/README.md"); err == nil {
		t.Errorf("ParseSubsystemReadme accepted README.md symlink escaping root, want error")
	}

	// Symlink escaping root for Primary design doc.
	if err := os.Symlink(outsideFile, filepath.Join(root, "docs", "architecture", "firewall", "escape-primary.md")); err != nil {
		t.Fatalf("symlink primary doc: %v", err)
	}
	if regularFileExists(root, "docs/architecture/firewall/escape-primary.md") {
		t.Errorf("regularFileExists accepted symlink escaping root")
	}
	badPrimary, err := ParseSubsystemReadme(root, "internal/component/badprimary/README.md")
	if err != nil {
		t.Fatalf("ParseSubsystemReadme(badprimary): %v", err)
	}
	if badPrimary.Valid() || badPrimary.PrimaryDesignDoc != "" {
		t.Errorf("badprimary with escaping primary symlink should be invalid, got %+v", badPrimary)
	}

	// Symlink escaping root in What to read before editing.
	if err := os.Symlink(outsideFile, filepath.Join(root, "ai", "doors", "escape-door.md")); err != nil {
		t.Fatalf("symlink door: %v", err)
	}
	if pathExists(root, "ai/doors/escape-door.md") {
		t.Errorf("pathExists accepted symlink escaping root")
	}
	badRead, err := ParseSubsystemReadme(root, "internal/component/badread/README.md")
	if err != nil {
		t.Fatalf("ParseSubsystemReadme(badread): %v", err)
	}
	if badRead.Valid() {
		t.Errorf("badread with escaping What-to-read symlink should be invalid, got %+v", badRead)
	}

	// Directory at a file path fails regularFileExists.
	if err := os.MkdirAll(filepath.Join(root, "docs", "architecture", "firewall", "dir.md"), 0o750); err != nil {
		t.Fatal(err)
	}
	if regularFileExists(root, "docs/architecture/firewall/dir.md") {
		t.Errorf("regularFileExists accepted a directory")
	}

	// Symlink staying inside root remains valid.
	if err := os.Symlink(
		filepath.Join(root, "docs", "architecture", "firewall", "overview.md"),
		filepath.Join(root, "docs", "architecture", "firewall", "alias.md"),
	); err != nil {
		t.Fatalf("symlink internal alias: %v", err)
	}
	alias, err := ParseSubsystemReadme(root, "internal/component/internalalias/README.md")
	if err != nil {
		t.Fatalf("ParseSubsystemReadme(internalalias): %v", err)
	}
	if !alias.Valid() {
		t.Errorf("in-root symlink README should remain valid, got problems: %+v", alias.Problems)
	}
}

func TestSubsystemReadmeValidatesPackagesHereSubpackages(t *testing.T) {
	baseReadme := func(packagesBody string) string {
		return "# Firewall (internal/component/firewall)\n\n" +
			"Owns firewall lowering.\n\n" +
			"## Primary design document (read first)\n\n" +
			"- `docs/architecture/firewall/overview.md`\n\n" + // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
			"## What to read before editing\n\n" +
			"| Document | Why |\n|----------|-----|\n" +
			"| `ai/doors/system.md` | Platform boundaries |\n\n" +
			"## Packages here\n\n" +
			packagesBody + "\n"
	}

	unlistedRoot := tree(t, map[string]string{
		"ai/doors/system.md":                              "# System\n",
		"docs/architecture/firewall/overview.md":          "# Firewall\n",
		"internal/component/firewall/README.md":           baseReadme("- `alpha` -- alpha backend"),
		"internal/component/firewall/alpha/a.go":          "package alpha\n",
		"internal/component/firewall/beta/b.go":           "package beta\n",
		"internal/component/firewall/onlytests/t_test.go": "package onlytests\n",
	})
	unlisted, err := ParseSubsystemReadme(unlistedRoot, "internal/component/firewall/README.md")
	if err != nil {
		t.Fatalf("ParseSubsystemReadme(unlisted): %v", err)
	}
	if unlisted.Valid() {
		t.Fatalf("expected unlisted sub-package beta to fail validation, got Valid()=true")
	}
	foundBeta := false
	for _, prob := range unlisted.Problems {
		if strings.Contains(prob.Message, "beta") {
			foundBeta = true
		}
		if strings.Contains(prob.Message, "onlytests") {
			t.Errorf("test-only directory onlytests should not be required: %+v", prob)
		}
	}
	if !foundBeta {
		t.Errorf("expected problem naming unlisted sub-package beta, got %+v", unlisted.Problems)
	}

	listedRoot := tree(t, map[string]string{
		"ai/doors/system.md":                          "# System\n",
		"docs/architecture/firewall/overview.md":      "# Firewall\n",
		"internal/component/firewall/README.md":       baseReadme("- `alpha` -- alpha backend\n- `nested/sub` -- nested sub-package"),
		"internal/component/firewall/alpha/a.go":      "package alpha\n",
		"internal/component/firewall/nested/sub/s.go": "package sub\n",
	})
	listed, err := ParseSubsystemReadme(listedRoot, "internal/component/firewall/README.md")
	if err != nil {
		t.Fatalf("ParseSubsystemReadme(listed): %v", err)
	}
	if !listed.Valid() {
		t.Errorf("listed sub-packages should pass validation, got problems: %+v", listed.Problems)
	}

	rootEntryRoot := tree(t, map[string]string{
		"ai/doors/system.md":                     "# System\n",
		"docs/architecture/firewall/overview.md": "# Firewall\n",
		"internal/component/firewall/README.md":  baseReadme("- `.` -- firewall root and sub-packages"),
		"internal/component/firewall/beta/b.go":  "package beta\n",
	})
	rootEntry, err := ParseSubsystemReadme(rootEntryRoot, "internal/component/firewall/README.md")
	if err != nil {
		t.Fatalf("ParseSubsystemReadme(root entry): %v", err)
	}
	if !rootEntry.Valid() {
		t.Errorf("root entry `.` should cover sub-packages, got problems: %+v", rootEntry.Problems)
	}

	// Nested required subsystem roots (e.g. internal/component/bgp/plugins/rib)
	// own their own README.md and are not required in the parent's ## Packages here.
	bgpRoot := tree(t, map[string]string{
		"ai/doors/system.md":                        "# System\n",
		"docs/architecture/bgp/overview.md":         "# BGP\n",
		"internal/component/bgp/README.md":          "# BGP (internal/component/bgp)\n\nOwns BGP.\n\n## Primary design document (read first)\n\n- `docs/architecture/bgp/overview.md`\n\n## What to read before editing\n\n| Document | Why |\n|----------|-----|\n| `ai/doors/system.md` | Boundaries |\n\n## Packages here\n\n- `fsm` -- finite state machine\n", // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		"internal/component/bgp/fsm/fsm.go":         "package fsm\n",
		"internal/component/bgp/plugins/rib/rib.go": "package rib\n",
	})
	bgpParsed, err := ParseSubsystemReadme(bgpRoot, "internal/component/bgp/README.md")
	if err != nil {
		t.Fatalf("ParseSubsystemReadme(bgp): %v", err)
	}
	if !bgpParsed.Valid() {
		t.Errorf("nested required subsystem dir plugins/rib should not fail parent README validation: %+v", bgpParsed.Problems)
	}
}

// VALIDATES: RequiredSubsystemDirs discovers cmd/*, pkg/*, non-parent
// internal/*, deploy, test, and examples/plugin dynamically in exact sync with
// isRequiredSubsystemDir, while skipping ignored directories, parent roots,
// absent standalone roots, and non-required examples siblings; also confirms
// ParseSubsystemReadme keeps the strict docs/architecture/ primary-doc rule
// and handles trees with zero or nested Go subpackages.
// PREVENTS: new top-level cmd/, pkg/, internal/, deploy/, test/, or
// examples/plugin/ code trees escaping local README.md coverage or drifting
// between RequiredSubsystemDirs and isRequiredSubsystemDir.
func TestRequiredSubsystemDirsIncludesNonSubsystemTrees(t *testing.T) {
	makeReadme := func(title, dir, primary, pkgs string) string {
		return "# " + title + " (" + dir + ")\n\n" +
			"Owns " + title + ".\n\n" +
			"## Primary design document (read first)\n\n" +
			"- `" + primary + "`\n\n" +
			"## What to read before editing\n\n" +
			"| Document | Why |\n|----------|-----|\n" +
			"| `ai/doors/system.md` | Platform boundaries |\n\n" +
			"## Packages here\n\n" +
			pkgs + "\n"
	}

	root := tree(t, map[string]string{
		"ai/doors/system.md":                        "# System\n",
		"docs/architecture/core-design.md":          "# Core Design\n",
		"docs/architecture/le-tooling.md":           "# le Tooling\n",
		"docs/architecture/deploy.md":               "# Deploy\n",
		"docs/architecture/example-plugin.md":       "# Example Plugin\n",
		"docs/contributing/running-commands.md":     "# Running Commands\n",
		"internal/component/bgp/bgp.go":             "package bgp\n",
		"internal/component/bgp/plugins/rib/rib.go": "package rib\n",
		"internal/plugins/static/static.go":         "package static\n",
		"internal/core/clock/clock.go":              "package clock\n",
		"internal/core/rib/rib.go":                  "package rib\n",
		"internal/le/doc/index/index.go":            "package index\n",
		"internal/le/README.md":                     makeReadme("le", "internal/le", "docs/architecture/le-tooling.md", "- `.` -- all le packages"),
		"internal/appliance/img.go":                 "package appliance\n",
		"internal/customarea/area.go":               "package customarea\n",
		"internal/topfile.go":                       "package internal\n",
		"internal/testdata/skip.go":                 "package skip\n",
		"internal/.hidden/skip.go":                  "package skip\n",
		"cmd/ze/main.go":                            "package main\n",
		"cmd/custom-bin/main.go":                    "package main\n",
		"cmd/testdata/skip.go":                      "package skip\n",
		"cmd/.hidden/skip.go":                       "package skip\n",
		"pkg/plugin/sdk/plugin.go":                  "package sdk\n",
		"pkg/customlib/lib.go":                      "package customlib\n",
		"pkg/vendor/skip.go":                        "package skip\n",
		"deploy/docker/Dockerfile":                  "FROM scratch\n",
		"deploy/README.md":                          makeReadme("Deploy", "deploy", "docs/architecture/deploy.md", "- `docker/` -- container definitions"), // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		"test/functional/smoke.ci":                  "# smoke\n",
		"examples/plugin/go/main.go":                "package main\n",
		"examples/plugin/README.md":                 makeReadme("Plugin Example", "examples/plugin", "docs/architecture/example-plugin.md", "- `go` -- example Go plugin"),
		"examples/quickstart/ze.conf":               "system {}\n",
	})

	got, err := RequiredSubsystemDirs(root)
	if err != nil {
		t.Fatalf("RequiredSubsystemDirs: %v", err)
	}
	want := []string{
		"cmd/custom-bin",
		"cmd/ze",
		"deploy",
		"examples/plugin",
		"internal/appliance",
		"internal/component/bgp",
		"internal/component/bgp/plugins/rib",
		"internal/core",
		"internal/core/rib",
		"internal/customarea",
		"internal/le",
		"internal/plugins/static",
		"pkg/customlib",
		"pkg/plugin",
		"test",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("RequiredSubsystemDirs = %v, want %v", got, want)
	}

	for _, dir := range want {
		if !isRequiredSubsystemDir(dir) {
			t.Errorf("isRequiredSubsystemDir(%q) = false, want true", dir)
		}
	}
	for _, excluded := range []string{
		"",
		"cmd",
		"pkg",
		"internal",
		"internal/component",
		"internal/plugins",
		"internal/component/bgp/plugins",
		"internal/core/clock",
		"internal/testdata",
		"internal/.hidden",
		"cmd/testdata",
		"cmd/.hidden",
		"pkg/vendor",
		"examples",
		"examples/quickstart",
		"docs",
		"deploy/docker",
		"test/functional",
	} {
		if isRequiredSubsystemDir(excluded) {
			t.Errorf("isRequiredSubsystemDir(%q) = true, want false", excluded)
		}
	}

	// Standalone dirs deploy, test, and examples/plugin are only returned when
	// present on disk.
	minimalRoot := tree(t, map[string]string{
		"cmd/ze/main.go": "package main\n",
	})
	minDirs, err := RequiredSubsystemDirs(minimalRoot)
	if err != nil {
		t.Fatalf("RequiredSubsystemDirs(minimal): %v", err)
	}
	if !slices.Equal(minDirs, []string{"cmd/ze"}) {
		t.Errorf("RequiredSubsystemDirs(minimal) = %v, want [cmd/ze]", minDirs)
	}

	// ParseSubsystemReadme handles a zero-Go-subpackage operational tree
	// (deploy) and a Go-subpackage example tree (examples/plugin).
	for _, readmeRel := range []string{"deploy/README.md", "examples/plugin/README.md", "internal/le/README.md"} {
		parsed, parseErr := ParseSubsystemReadme(root, readmeRel)
		if parseErr != nil {
			t.Fatalf("ParseSubsystemReadme(%s): %v", readmeRel, parseErr)
		}
		if !parsed.Valid() {
			t.Errorf("ParseSubsystemReadme(%s) invalid: %+v", readmeRel, parsed.Problems)
		}
	}

	// ParseSubsystemReadme keeps the strict docs/architecture/ primary-doc
	// invariant on newly required trees too.
	badRoot := tree(t, map[string]string{
		"ai/doors/system.md":                    "# System\n",
		"docs/architecture/core-design.md":      "# Core Design\n",
		"docs/contributing/running-commands.md": "# Running Commands\n",
		"internal/le/README.md":                 makeReadme("le", "internal/le", "docs/contributing/running-commands.md", "- `.` -- le"),
		"cmd/ze/README.md":                      makeReadme("ze", "cmd/ze", "docs/architecture/core-design.md", "- `.` -- ze"),
	})
	badContrib, err := ParseSubsystemReadme(badRoot, "internal/le/README.md")
	if err != nil {
		t.Fatalf("ParseSubsystemReadme(badContrib): %v", err)
	}
	if badContrib.Valid() {
		t.Errorf("expected docs/contributing primary doc on internal/le/README.md to fail validation")
	}
	badCatchAll, err := ParseSubsystemReadme(badRoot, "cmd/ze/README.md")
	if err != nil {
		t.Fatalf("ParseSubsystemReadme(badCatchAll): %v", err)
	}
	if badCatchAll.Valid() || !badCatchAll.PrimaryIsCatchAll {
		t.Errorf("expected catch-all core-design.md on cmd/ze/README.md to be rejected, got %+v", badCatchAll)
	}
}

// VALIDATES: SubsystemOf resolves files under all required code trees to their
// nearest enclosing subsystem directory, falls back to the top-level directory
// segment outside required trees, and returns NoSubsystem for root-level files
// and invalid or root-escaping paths.
// PREVENTS: architecture reports collapsing sites into a single bucket,
// treating non-existent top-level files under internal/ as subsystem roots, or
// leaking empty strings for root-level or invalid paths.
func TestSubsystemOfResolvesNearestSubsystemAndFallback(t *testing.T) {
	root := tree(t, map[string]string{
		"internal/component/bgp/reactor/peer.go":      "package reactor\n",
		"internal/component/bgp/plugins/rib/store.go": "package rib\n",
		"internal/plugins/static/apply.go":            "package static\n",
		"internal/core/rib/table.go":                  "package rib\n",
		"internal/core/clock/clock.go":                "package clock\n",
		"internal/le/doc/index/subsystem_readme.go":   "package index\n",
		"internal/rootfile.go":                        "package internal\n",
		"cmd/ze/main.go":                              "package main\n",
		"pkg/plugin/sdk/plugin.go":                    "package sdk\n",
		"deploy/docker/Dockerfile":                    "FROM scratch\n",
		"test/functional/smoke.ci":                    "# smoke\n",
		"examples/plugin/go/main.go":                  "package main\n",
		"examples/quickstart/ze.conf":                 "system {}\n",
		"docs/guide/intro.md":                         "# Intro\n",
		"go.mod":                                      "module github.com/ze-software/ze\n",
	})

	cases := []struct {
		name string
		rel  string
		want string
	}{
		{name: "component nested file", rel: "internal/component/bgp/reactor/peer.go", want: "internal/component/bgp"},
		{name: "bgp plugin wins over bgp", rel: "internal/component/bgp/plugins/rib/store.go", want: "internal/component/bgp/plugins/rib"},
		{name: "system plugin", rel: "internal/plugins/static/apply.go", want: "internal/plugins/static"},
		{name: "major core subsystem", rel: "internal/core/rib/table.go", want: "internal/core/rib"},
		{name: "leaf core helper", rel: "internal/core/clock/clock.go", want: "internal/core"},
		{name: "top-level internal tree", rel: "internal/le/doc/index/subsystem_readme.go", want: "internal/le"},
		{name: "non-existent nested file under internal/le", rel: "internal/le/newpkg/file.go", want: "internal/le"},
		{name: "cmd binary tree", rel: "cmd/ze/main.go", want: "cmd/ze"},
		{name: "pkg library tree", rel: "pkg/plugin/sdk/plugin.go", want: "pkg/plugin"},
		{name: "deploy tree", rel: "deploy/docker/Dockerfile", want: "deploy"},
		{name: "test tree", rel: "test/functional/smoke.ci", want: "test"},
		{name: "examples/plugin tree", rel: "examples/plugin/go/main.go", want: "examples/plugin"},
		{name: "examples sibling falls back to top-level dir", rel: "examples/quickstart/ze.conf", want: "examples"},
		{name: "docs file falls back to top-level dir", rel: "docs/guide/intro.md", want: "docs"},
		{name: "existing file directly under internal falls back to internal", rel: "internal/rootfile.go", want: "internal"},
		{name: "non-existent file directly under internal falls back to internal", rel: "internal/missing.go", want: "internal"},
		{name: "root-level file returns NoSubsystem", rel: "go.mod", want: NoSubsystem},
		{name: "empty path returns NoSubsystem", rel: "", want: NoSubsystem},
		{name: "dot path returns NoSubsystem", rel: ".", want: NoSubsystem},
		{name: "parent traversal returns NoSubsystem", rel: "../outside.go", want: NoSubsystem},
		{name: "absolute path returns NoSubsystem", rel: "/etc/passwd", want: NoSubsystem},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SubsystemOf(root, tc.rel); got != tc.want {
				t.Errorf("SubsystemOf(%q) = %q, want %q", tc.rel, got, tc.want)
			}
		})
	}
}

func BenchmarkCoveragePath(b *testing.B) {
	root, err := lepath.Root()
	if err != nil {
		b.Skip("checkout root unavailable: " + err.Error())
	}
	target := "internal/le/doc/index/docstocode.go"
	for b.Loop() {
		if _, err := CoveringPages(root, target); err != nil {
			b.Fatalf("CoveringPages: %v", err)
		}
	}
}
