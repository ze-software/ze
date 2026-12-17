package rfc

// VALIDATES: the roadmap's required members and the requirement index
// another le package reads (requiredMembers, RequirementStems).
// PREVENTS: roadmap members that disagree with `./le rfc tree`, and an id
// index that silently drops a summary that did not parse.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestProfileMembersAndRequirementStems: the required members the roadmap
// reads, and the optional tier of each use case, equal the rows `tree profile`
// answers in that tier over the priority fixture, an aggregate has none, and
// the index maps ids to stems and refuses a duplicate id.
func TestProfileMembersAndRequirementStems(t *testing.T) {
	corpus := priorityFixture(t, map[string]bool{})
	members := requiredMembers(corpus.profiles, corpus.metas)
	tiers := useCaseTiers(corpus.profiles, corpus.metas)
	for _, name := range []string{"core", "edge", "lab"} {
		report, err := corpus.tree(name)
		if err != nil {
			t.Fatalf("tree %s: %v", name, err)
		}
		required, optional := rowStems(report.Rows), rowStems(report.Optional.Rows)
		slices.Sort(required)
		slices.Sort(optional)
		if !slices.Equal(members[name], required) || !slices.Equal(sortedSet(tiers[name].optional), optional) {
			t.Errorf("%s required %v optional %v, tree rows %v optional %v", name, members[name],
				sortedSet(tiers[name].optional), required, optional)
		}
	}
	if want := []string{"rfc1", "rfc2", "rfc3", "rfc4", "rfc5"}; !slices.Equal(members["edge"], want) {
		t.Errorf("edge required %v, want %v", members["edge"], want)
	}
	if _, held := members["base"]; held {
		t.Error("an aggregate has use-case members: only use-case profiles do")
	}

	line := "- [ ] [RFC9999-2-1] [MUST] A speaker MUST send the widget (§2)\n"
	stems, err := RequirementStems(t.TempDir(), map[string]string{"rfc9999": line})
	if err != nil {
		t.Fatalf("RequirementStems: %v", err)
	}
	if stems["RFC9999-2-1"] != "rfc9999" {
		t.Errorf("index %v, want RFC9999-2-1 -> rfc9999", stems)
	}
	if _, err := RequirementStems(t.TempDir(), map[string]string{"rfc9999": line + line}); err == nil {
		t.Error("a summary with a duplicate id was indexed")
	}
}

// TestLoadRequirementStemsIncludesOtherPublishers proves LoadRequirementStems
// indexes summaries under every publisher's standards/<publisher>/short/,
// refuses duplicate stems across publishers, and resolves ONIE-NOS-INTERFACE-x-2
// in this checkout.
func TestLoadRequirementStemsIncludesOtherPublishers(t *testing.T) {
	root := t.TempDir()
	for rel, body := range map[string]string{
		"standards/rfc/short/rfc9999.md":             "- [ ] [RFC9999-2-1] [MUST] A speaker MUST send the widget (§2)\n",
		"standards/onie/short/onie-nos-interface.md": "- [ ] [ONIE-NOS-INTERFACE-x-2] [MUST NOT] An ONIE compliant NOS must not remove diagnostics partitions (§x)\n",
	} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stems, err := LoadRequirementStems(root)
	if err != nil {
		t.Fatalf("LoadRequirementStems(fixture): %v", err)
	}
	if stems["RFC9999-2-1"] != "rfc9999" || stems["ONIE-NOS-INTERFACE-x-2"] != "onie-nos-interface" {
		t.Errorf("fixture stems = %v, want both rfc9999 and onie-nos-interface", stems)
	}

	// Duplicate stem across two publishers must be refused.
	dup := filepath.Join(root, "standards", "other", "short", "onie-nos-interface.md")
	if err := os.MkdirAll(filepath.Dir(dup), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dup, []byte("- [ ] [OTHER-1-1] [MUST] Duplicate stem (§1)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRequirementStems(root); err == nil {
		t.Error("LoadRequirementStems accepted duplicate stem across publishers")
	}

	// Real checkout: ONIE-NOS-INTERFACE-x-2 must resolve to onie-nos-interface.
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	realStems, err := LoadRequirementStems(repoRoot)
	if err != nil {
		t.Fatalf("LoadRequirementStems(repo): %v", err)
	}
	if realStems["ONIE-NOS-INTERFACE-x-2"] != "onie-nos-interface" {
		t.Errorf("real repo ONIE-NOS-INTERFACE-x-2 = %q, want onie-nos-interface", realStems["ONIE-NOS-INTERFACE-x-2"])
	}
}
