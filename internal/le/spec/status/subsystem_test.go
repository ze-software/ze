// Design: docs/contributing/spec-workflow.md -- the Subsystem row of a spec's metadata table
// Related: specstatus.go -- parseMetadata, which reads the row
// Related: relocation.go -- FieldSubsystem, the row's field name

package specstatus

import (
	"testing"
)

// subsystemSpec is a release spec whose metadata table carries row, after its
// Priority row, followed by rows of the same shape below the table that a
// parser reading past the table would take instead.
func subsystemSpec(row string) []byte {
	return []byte("# Spec: subsystem fixture\n\n| Field | Value |\n|-------|-------|\n" +
		"| Status | design |\n| Priority | P1 |\n" + row +
		"| Release reason | Fixture |\n| Updated | 2026-11-29 |\n\n" +
		"## Task\n\n| Field | Value |\n|-------|-------|\n| Subsystem | below-the-table |\n")
}

// TestParseReadsTheSubsystemRow proves the metadata parser answers the
// component id the Subsystem row names, and reads only the metadata table.
//
// VALIDATES: a spec whose header holds `| Subsystem | ipsec |` parses with
// Subsystem "ipsec", whether it is read from the filesystem (Parse) or from a
// committed blob (ParseHistorical), with the value cell trimmed.
// PREVENTS: the row being dropped by the parser, so the roadmap and the
// release countdown see no component for a spec that names one.
func TestParseReadsTheSubsystemRow(t *testing.T) {
	body := subsystemSpec("| " + FieldSubsystem + " |   ipsec   |\n")
	rel := "plan/release/fixes/spec-subsystem-fixture.md"
	parsed, err := Parse(body, rel, nil)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Subsystem != "ipsec" {
		t.Errorf("Parse Subsystem = %q, want %q", parsed.Subsystem, "ipsec")
	}
	historical, err := ParseHistorical(body, rel, nil)
	if err != nil {
		t.Fatal(err)
	}
	if historical.Subsystem != "ipsec" {
		t.Errorf("ParseHistorical Subsystem = %q, want %q", historical.Subsystem, "ipsec")
	}
}

// TestParseReadsAMissingSubsystemRowAsEmpty proves a spec with no Subsystem
// row in its metadata table answers an empty Subsystem.
//
// VALIDATES: the parser answers "" for a header without the row, even when a
// table further down the file holds a Subsystem row, and the other fields of
// the header still parse.
// PREVENTS: a value invented for an absent row, or one read from a table
// below the metadata, which would file the spec under a component its author
// never named.
func TestParseReadsAMissingSubsystemRowAsEmpty(t *testing.T) {
	parsed, err := Parse(subsystemSpec(""), "plan/release/fixes/spec-subsystem-fixture.md", nil)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Subsystem != "" {
		t.Errorf("Subsystem = %q, want empty for a header with no Subsystem row", parsed.Subsystem)
	}
	if parsed.Priority != "P1" {
		t.Errorf("Priority = %q, want P1: the rest of the header must still parse", parsed.Priority)
	}
}
