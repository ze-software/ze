// VALIDATES: governing standard path predicates, disk resolution, carrier
// filtering, README merging, and transitive updates/obsoletes derivation.
// PREVENTS: declined/reference/fixture tags polluting governing standards,
// non-standard .txt files entering the read ledger, or symlink root escapes.
package standards

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/le/rfc/graph"
)

func writeFixtureFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
}

// TestStandardsPathPredicatesAndResolvePaths verifies RequirementPrefix,
// ValidLedgerPath, IsStandardsFullText, ContractStem, FullTextStem, and
// ResolvePaths including symlink confinement.
func TestStandardsPathPredicatesAndResolvePaths(t *testing.T) {
	if got := RequirementPrefix("rfc7606"); got != "RFC7606" {
		t.Errorf("RequirementPrefix(rfc7606) = %q, want RFC7606", got)
	}
	if got := RequirementPrefix("onie-nos-interface"); got != "ONIE-NOS-INTERFACE" {
		t.Errorf("RequirementPrefix(onie-nos-interface) = %q, want ONIE-NOS-INTERFACE", got)
	}

	ledgerCases := []struct {
		path       string
		valid      bool
		isFullText bool
	}{
		{"docs/architecture/core-design.md", true, false},
		{"standards/rfc/short/rfc4271.md", true, false},
		{"standards/onie/short/onie-nos-interface.md", true, false},
		{"standards/rfc/full/rfc4271.txt", true, true},
		{"standards/rfc/drafts/draft-ietf-idr-bgp-bfd-strict-mode.txt", true, true},
		{"standards/onie/full/onie-nos-interface.txt", true, true},
		{"standards/linux/full/linux-ext4-disk-layout.txt", true, true},
		{"standards/rfc/drafts/draft-mangin-netcapstring-00.xml", false, false},
		{"standards/onie/full/onie-nos-interface.COPYING", false, false},
		{"standards/linux/full/linux-efivarfs.GPL-2.0", false, false},
		{"standards/rfc/declined/texts/rfc1234.txt", false, false},
		{"standards/rfc/declined/rfc1234.txt", false, false},
		{"standards/reference/full/rfc8195.txt", false, false},
		{"standards/reference/ietf/idr/rfc8195.txt", false, false},
		{"standards/rfc/enrolled.txt", false, false},
		{"standards/rfc/errata/rfc1661/1.txt", false, false},
		{"standards/rfc/full/sub/rfc4271.txt", false, false},
		{"standards/onie/drafts/onie-draft.txt", false, false},
		{"README.txt", false, false},
		{"tmp/notes.txt", false, false},
		{".md", false, false},
		{"standards/rfc/full/.txt", false, false},
		{"../standards/rfc/full/rfc4271.txt", false, false},
		{"/standards/rfc/full/rfc4271.txt", false, false},
		{"standards\\rfc\\full\\rfc4271.txt", false, false},
		{"standards/rfc/full/rfc4271.txt\n", false, false},
		{"standards/rfc/full/rfc4271.txt\x00", false, false},
	}
	for _, tc := range ledgerCases {
		if got := ValidLedgerPath(tc.path); got != tc.valid {
			t.Errorf("ValidLedgerPath(%q) = %v, want %v", tc.path, got, tc.valid)
		}
		if got := IsStandardsFullText(tc.path); got != tc.isFullText {
			t.Errorf("IsStandardsFullText(%q) = %v, want %v", tc.path, got, tc.isFullText)
		}
	}

	if pub, stem, ok := ContractStem("standards/rfc/short/rfc4271.md"); !ok || pub != "rfc" || stem != "rfc4271" {
		t.Errorf("ContractStem(rfc4271) = (%q, %q, %v)", pub, stem, ok)
	}
	if pub, stem, ok := ContractStem("standards/onie/short/onie-nos-interface.md"); !ok || pub != "onie" || stem != "onie-nos-interface" {
		t.Errorf("ContractStem(onie) = (%q, %q, %v)", pub, stem, ok)
	}
	for _, bad := range []string{
		"standards/rfc/declined/short/rfc1234.md",
		"standards/reference/short/rfc8195.md",
		"standards/rfc/short/sub/rfc4271.md",
		"standards/rfc/short/.md",
		"standards/rfc/full/rfc4271.txt",
		"docs/architecture/core-design.md",
	} {
		if _, _, ok := ContractStem(bad); ok {
			t.Errorf("ContractStem(%q) = ok, want false", bad)
		}
	}

	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFixtureFiles(t, root, map[string]string{
		"standards/rfc/short/rfc4271.md":               "# RFC 4271\n",
		"standards/rfc/full/rfc4271.txt":               "RFC 4271 text\n",
		"standards/rfc/drafts/draft-ietf-idr-demo.txt": "Draft text\n",
		"standards/onie/short/onie-nos-interface.md":   "# ONIE\n",
		"standards/onie/full/onie-nos-interface.txt":   "ONIE text\n",
		"standards/uefi/short/uefi-gpt.md":             "# UEFI GPT\n",
		"standards/rfc/full/rfc8654.txt":               "RFC 8654 text\n",
		"standards/rfc/short/rfc-escaped.md":           "# Escaped\n",
	})
	if err := os.Symlink(outsideFile, filepath.Join(root, "standards", "rfc", "full", "rfc-escaped.txt")); err != nil {
		t.Fatal(err)
	}

	if sum, full := ResolvePaths(root, "rfc", "rfc4271"); sum != "standards/rfc/short/rfc4271.md" || full != "standards/rfc/full/rfc4271.txt" {
		t.Errorf("ResolvePaths(rfc, rfc4271) = (%q, %q)", sum, full)
	}
	if sum, full := ResolvePaths(root, "rfc", "draft-ietf-idr-demo"); sum != "" || full != "standards/rfc/drafts/draft-ietf-idr-demo.txt" {
		t.Errorf("ResolvePaths(rfc, draft) = (%q, %q)", sum, full)
	}
	if sum, full := ResolvePaths(root, "rfc", "rfc8654"); sum != "" || full != "standards/rfc/full/rfc8654.txt" {
		t.Errorf("ResolvePaths(rfc, rfc8654) = (%q, %q)", sum, full)
	}
	if sum, full := ResolvePaths(root, "uefi", "uefi-gpt"); sum != "standards/uefi/short/uefi-gpt.md" || full != "" {
		t.Errorf("ResolvePaths(uefi, uefi-gpt) = (%q, %q)", sum, full)
	}
	if sum, full := ResolvePaths(root, "onie", "onie-nos-interface"); sum != "standards/onie/short/onie-nos-interface.md" || full != "standards/onie/full/onie-nos-interface.txt" {
		t.Errorf("ResolvePaths(onie, onie-nos-interface) = (%q, %q)", sum, full)
	}
	if sum, full := ResolvePaths(root, "rfc", "rfc-escaped"); sum != "standards/rfc/short/rfc-escaped.md" || full != "" {
		t.Errorf("ResolvePaths symlink escape = (%q, %q), want empty full text", sum, full)
	}
	if sum, full := ResolvePaths(root, "reference", "rfc8195"); sum != "" || full != "" {
		t.Errorf("ResolvePaths(reference) = (%q, %q), want empty", sum, full)
	}
	if sum, full := ResolvePaths(root, "..", "rfc4271"); sum != "" || full != "" {
		t.Errorf("ResolvePaths(traversal) = (%q, %q), want empty", sum, full)
	}
}

// TestStandardsDeriveForFilesAndExclusions verifies direct tag extraction,
// README.md standard merging, transitive updates/obsoletes closure,
// missing-summary updaters, missing-fulltext publishers, and exclusion of
// declined/, reference/, test/draft/, testdata/, vendor/, and non-interoplab
// internal/le/ fixtures.
func TestStandardsDeriveForFilesAndExclusions(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"standards/rfc/short/rfc4271.md":                              "# RFC 4271\n",
		"standards/rfc/full/rfc4271.txt":                              "RFC 4271\n",
		"standards/rfc/short/rfc7606.md":                              "# RFC 7606\n",
		"standards/rfc/full/rfc7606.txt":                              "RFC 7606\n",
		"standards/rfc/full/rfc8654.txt":                              "RFC 8654 (no summary)\n",
		"standards/rfc/full/rfc9998.txt":                              "RFC 9998 obsoletes 7606\n",
		"standards/rfc/drafts/draft-ietf-idr-bgp-bfd-strict-mode.txt": "Draft\n",
		"standards/rfc/short/sflow-v5.md":                             "# sFlow v5\n",
		"standards/rfc/full/sflow-v5.txt":                             "sFlow v5\n",
		"standards/onie/short/onie-nos-interface.md":                  "# ONIE\n",
		"standards/onie/full/onie-nos-interface.txt":                  "ONIE text\n",
		"standards/uefi/short/uefi-gpt.md":                            "# UEFI GPT (no full text)\n",
		"standards/rfc/declined/short/rfc1111.md":                     "# Declined\n",
		"standards/reference/short/rfc2222.md":                        "# Reference\n",

		// Eligible carriers.
		"internal/component/bgp/fsm/fsm_test.go": "package fsm\n" +
			"// RFC requirement: RFC4271-6.2-1 positive -- valid OPEN\n" +
			"// RFC requirement: RFC7606-7.1-1 negative -- direct tag on updater too\n",
		"test/bgp/error_handling.ci": "# RFC requirement: RFC7606-3-1 positive -- treat as withdraw\n" +
			"tmpfs=foo.conf:terminator=EOF_RAW\n" +
			"# RFC requirement: RFC9999-1-1 positive -- inside raw block, must be ignored\n" +
			"EOF_RAW\n",
		"test/editor/sflow.et": "# RFC requirement: SFLOW-V5-x-1 positive -- editor check\n",
		"internal/le/interoplab/bgp/check_bfd.go": "package bgp\n" +
			"// RFC requirement: DRAFT-IETF-IDR-BGP-BFD-STRICT-MODE-4-1 positive -- interop\n",

		// Excluded files that MUST NOT contribute standards.
		"internal/component/bgp/fsm/fsm.go": "package fsm\n// RFC requirement: RFC8888-1-1 positive -- production file\n",
		"test/draft/bgp/wip.ci":             "# RFC requirement: RFC3333-1-1 positive -- draft dir\n",
		"internal/le/ai/hooks/fixtures_test.go": "package hooks\n" +
			"// RFC requirement: RFC4444-1-1 positive -- hook fixture\n",
		"internal/component/bgp/fsm/testdata/fake_test.go": "package testdata\n" +
			"// RFC requirement: RFC5555-1-1 positive -- testdata\n",
		"vendor/example.com/pkg/foo_test.go": "package foo\n// RFC requirement: RFC6666-1-1 positive -- vendor\n",
		".git/hooks/foo_test.go":             "package hooks\n// RFC requirement: RFC7777-1-1 positive -- git\n",
	})

	g := graph.Build(map[string]graph.Text{
		"rfc4271":                            {},
		"rfc7606":                            {Updates: []string{"rfc4271"}},
		"rfc8654":                            {Updates: []string{"rfc4271"}},
		"rfc9998":                            {Obsoletes: []string{"rfc7606"}},
		"draft-ietf-idr-bgp-bfd-strict-mode": {Updates: []string{"rfc4271"}},
		"sflow-v5":                           {},
	})

	files := []string{
		"internal/component/bgp/fsm/fsm.go",
		"internal/component/bgp/fsm/fsm_test.go",
		"test/bgp/error_handling.ci",
		"test/editor/sflow.et",
		"internal/le/interoplab/bgp/check_bfd.go",
		"test/draft/bgp/wip.ci",
		"internal/le/ai/hooks/fixtures_test.go",
		"internal/component/bgp/fsm/testdata/fake_test.go",
		"vendor/example.com/pkg/foo_test.go",
		".git/hooks/foo_test.go",
		"internal/component/bgp/fsm/not_created_yet_test.go",
	}
	readmePaths := []string{
		"docs/architecture/core-design.md",
		"standards/onie/short/onie-nos-interface.md",
		"standards/uefi/short/uefi-gpt.md",
		"standards/rfc/declined/short/rfc1111.md",
		"standards/rfc/declined/texts/rfc1111.txt",
		"standards/reference/short/rfc2222.md",
		"standards/reference/ietf/idr/rfc2222.txt",
	}

	got, err := DeriveForFiles(root, files, readmePaths, g)
	if err != nil {
		t.Fatalf("DeriveForFiles: %v", err)
	}

	want := []GoverningStandard{
		{
			Publisher:   "onie",
			Stem:        "onie-nos-interface",
			Summary:     "standards/onie/short/onie-nos-interface.md",
			FullText:    "standards/onie/full/onie-nos-interface.txt",
			Relation:    RelationDirect,
			DerivedFrom: []string{"README reference standards/onie/short/onie-nos-interface.md"},
		},
		{
			Publisher: "rfc",
			Stem:      "draft-ietf-idr-bgp-bfd-strict-mode",
			Summary:   "",
			FullText:  "standards/rfc/drafts/draft-ietf-idr-bgp-bfd-strict-mode.txt",
			Relation:  RelationDirect,
			DerivedFrom: []string{
				"RFC requirement: tag in internal/le/interoplab/bgp/check_bfd.go",
				"updates rfc4271",
			},
		},
		{
			Publisher:   "rfc",
			Stem:        "rfc4271",
			Summary:     "standards/rfc/short/rfc4271.md",
			FullText:    "standards/rfc/full/rfc4271.txt",
			Relation:    RelationDirect,
			DerivedFrom: []string{"RFC requirement: tag in internal/component/bgp/fsm/fsm_test.go"},
		},
		{
			Publisher: "rfc",
			Stem:      "rfc7606",
			Summary:   "standards/rfc/short/rfc7606.md",
			FullText:  "standards/rfc/full/rfc7606.txt",
			Relation:  RelationDirect,
			DerivedFrom: []string{
				"RFC requirement: tag in internal/component/bgp/fsm/fsm_test.go",
				"RFC requirement: tag in test/bgp/error_handling.ci",
				"updates rfc4271",
			},
		},
		{
			Publisher:   "rfc",
			Stem:        "sflow-v5",
			Summary:     "standards/rfc/short/sflow-v5.md",
			FullText:    "standards/rfc/full/sflow-v5.txt",
			Relation:    RelationDirect,
			DerivedFrom: []string{"RFC requirement: tag in test/editor/sflow.et"},
		},
		{
			Publisher:   "uefi",
			Stem:        "uefi-gpt",
			Summary:     "standards/uefi/short/uefi-gpt.md",
			FullText:    "",
			Relation:    RelationDirect,
			DerivedFrom: []string{"README reference standards/uefi/short/uefi-gpt.md"},
		},
		{
			Publisher:   "rfc",
			Stem:        "rfc9998",
			Summary:     "",
			FullText:    "standards/rfc/full/rfc9998.txt",
			Relation:    RelationObsoletes,
			DerivedFrom: []string{"obsoletes rfc7606"},
		},
		{
			Publisher:   "rfc",
			Stem:        "rfc8654",
			Summary:     "",
			FullText:    "standards/rfc/full/rfc8654.txt",
			Relation:    RelationUpdates,
			DerivedFrom: []string{"updates rfc4271"},
		},
	}

	if len(got) != len(want) {
		t.Fatalf("DeriveForFiles returned %d standards, want %d:\ngot:  %+v\nwant: %+v", len(got), len(want), got, want)
	}
	for index := range want {
		if got[index].Publisher != want[index].Publisher ||
			got[index].Stem != want[index].Stem ||
			got[index].Summary != want[index].Summary ||
			got[index].FullText != want[index].FullText ||
			got[index].Relation != want[index].Relation ||
			!slices.Equal(got[index].DerivedFrom, want[index].DerivedFrom) {
			t.Errorf("standard[%d]:\ngot:  %+v\nwant: %+v", index, got[index], want[index])
		}
	}
}
