// VALIDATES: DocLedgerPath, AppendDocRead, and ReadDocLedger persist and read
// per-agent Markdown read records under tmp/session without colliding with
// WholeReadMarker, reject unsafe keys on write, skip corrupted lines on read,
// and remain reapable by lepath.MarkerOwnedBy.
// PREVENTS: lost per-agent doc reads, traversal or newline injection into the
// ledger, collisions with whole-read door markers, or unparseable ledger lines
// poisoning subsequent hook checks.
package readrecord

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	testLedgerSession  = "sess-1"
	testFirewallReadme = "internal/component/firewall/README.md"
	testFirewallDesign = "docs/architecture/firewall/README.md"
)

func TestDocLedgerPathNamingAndOwnership(t *testing.T) {
	sessionDir := filepath.Join(t.TempDir(), "tmp", "session")
	if got := DocLedgerPath("", testLedgerSession); got != "" {
		t.Errorf("DocLedgerPath empty sessionDir = %q, want empty", got)
	}
	if got := DocLedgerPath(sessionDir, ""); got != "" {
		t.Errorf("DocLedgerPath empty fingerprint = %q, want empty", got)
	}

	parentFP, err := lepath.AgentFingerprint(testLedgerSession, "")
	if err != nil {
		t.Fatalf("parent AgentFingerprint: %v", err)
	}
	childFP, err := lepath.AgentFingerprint(testLedgerSession, "agent-7")
	if err != nil {
		t.Fatalf("child AgentFingerprint: %v", err)
	}

	parentLedger := DocLedgerPath(sessionDir, parentFP)
	childLedger := DocLedgerPath(sessionDir, childFP)
	if parentLedger == childLedger {
		t.Fatalf("parent and child ledger paths collided: %q", parentLedger)
	}

	wholeDoor := WholeReadMarker(sessionDir, "ai/doors/system.md", parentFP)
	if parentLedger == wholeDoor {
		t.Fatalf("DocLedgerPath collided with WholeReadMarker: %q", parentLedger)
	}
	wholeChildDoor := WholeReadMarker(sessionDir, "ai/doors/system.md", childFP)
	if childLedger == wholeChildDoor {
		t.Fatalf("child DocLedgerPath collided with WholeReadMarker: %q", childLedger)
	}

	for _, ledger := range []string{parentLedger, childLedger} {
		base := filepath.Base(ledger)
		if !lepath.MarkerOwnedBy(base, testLedgerSession) {
			t.Errorf("MarkerOwnedBy(%q, %q) = false, want true", base, testLedgerSession)
		}
		if lepath.MarkerOwnedBy(base, "sess-2") {
			t.Errorf("MarkerOwnedBy(%q, %q) = true, want false", base, "sess-2")
		}
	}
}

func TestAppendAndReadDocLedger(t *testing.T) {
	emptyRead, err := ReadDocLedger("")
	if err != nil {
		t.Fatalf("ReadDocLedger empty path: %v", err)
	}
	if len(emptyRead) != 0 {
		t.Fatalf("ReadDocLedger empty path returned %v, want empty", emptyRead)
	}

	ledger := DocLedgerPath(filepath.Join(t.TempDir(), "nested", "session"), testLedgerSession)
	missingRead, err := ReadDocLedger(ledger)
	if err != nil {
		t.Fatalf("ReadDocLedger missing file: %v", err)
	}
	if len(missingRead) != 0 {
		t.Fatalf("ReadDocLedger missing file returned %v, want empty", missingRead)
	}

	worktreeKey := CheckoutKey(".claude/worktrees/feature-a", "docs/architecture/sample.md")
	keys := []string{
		testFirewallReadme,
		testFirewallDesign,
		"AGENTS.md",
		worktreeKey,
		testFirewallReadme,
	}
	for _, key := range keys {
		if err := AppendDocRead(ledger, key); err != nil {
			t.Fatalf("AppendDocRead(%q): %v", key, err)
		}
	}

	info, err := os.Stat(ledger)
	if err != nil {
		t.Fatalf("stat ledger: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("ledger mode = %o, want 0600", perm)
	}

	got, err := ReadDocLedger(ledger)
	if err != nil {
		t.Fatalf("ReadDocLedger: %v", err)
	}
	want := []string{
		testFirewallReadme,
		testFirewallDesign,
		"AGENTS.md",
		worktreeKey,
	}
	if len(got) != len(want) {
		t.Fatalf("ReadDocLedger len = %d (%v), want %d (%v)", len(got), got, len(want), want)
	}
	for _, key := range want {
		if !got[key] {
			t.Errorf("ReadDocLedger missing %q", key)
		}
	}
}

func TestAppendDocReadRejectsUnsafeKeys(t *testing.T) {
	ledger := DocLedgerPath(t.TempDir(), "sess-reject")
	if err := AppendDocRead("", "docs/a.md"); err == nil {
		t.Error("AppendDocRead accepted empty ledger path")
	}

	invalid := []string{
		"",
		"docs/a.go",
		"docs/a.md\ndocs/b.md",
		"docs/a.md\r",
		"docs/a.md\x00",
		"docs/a.md\ttrailing",
		"../outside.md",
		"docs/../../outside.md",
		"docs/../other.md",
		"./docs/a.md",
		"docs//a.md",
		"/abs/path/a.md",
		`docs\a.md`,
		".md",
		"docs/.md",
		" docs/a.md",
		"docs/a.md ",
	}
	for _, key := range invalid {
		if err := AppendDocRead(ledger, key); err == nil {
			t.Errorf("AppendDocRead accepted invalid key %q", key)
		}
	}
	if _, err := os.Stat(ledger); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ledger file created despite only rejected appends (err=%v)", err)
	}
}

func TestReadDocLedgerIgnoresCorruptedLines(t *testing.T) {
	ledger := DocLedgerPath(t.TempDir(), "sess-corrupt")
	raw := strings.Join([]string{
		"",
		testFirewallReadme,
		"not a markdown path",
		"../escape.md",
		"docs/../../escape.md",
		"/etc/passwd.md",
		"./docs/unclean.md",
		"docs//double.md",
		"internal/component/firewall/firewall.go",
		testFirewallDesign + "\tcorrupt",
		testFirewallDesign,
		"   ",
	}, "\n") + "\n"
	if err := os.WriteFile(ledger, []byte(raw), 0o600); err != nil {
		t.Fatalf("write corrupt ledger: %v", err)
	}

	got, err := ReadDocLedger(ledger)
	if err != nil {
		t.Fatalf("ReadDocLedger: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("ReadDocLedger len = %d (%v), want 2", len(got), got)
	}
	if !got[testFirewallReadme] {
		t.Errorf("ReadDocLedger missing %s", testFirewallReadme)
	}
	if !got[testFirewallDesign] {
		t.Errorf("ReadDocLedger missing %s", testFirewallDesign)
	}
}

// TestStandardsValidLedgerPathAndWorktreeKey pins validDocLedgerKey,
// AppendDocRead, and ReadDocLedger for tracked standards/ full-text paths in
// both root and linked worktree checkouts, including 63/64/65-hex and
// uppercase prefix boundaries.
func TestStandardsValidLedgerPathAndWorktreeKey(t *testing.T) {
	hex64 := strings.Repeat("a", 64)
	hex63 := strings.Repeat("a", 63)
	hex65 := strings.Repeat("a", 65)
	hex64Upper := strings.Repeat("A", 64)
	worktreeRFC := CheckoutKey(".claude/worktrees/feature-rfc", "standards/rfc/full/rfc7606.txt")

	validKeys := []string{
		"standards/rfc/full/rfc7606.txt",
		"standards/rfc/drafts/draft-foo.txt",
		"standards/onie/full/onie-nos-interface.txt",
		worktreeRFC,
		hex64 + "/standards/rfc/full/rfc7606.txt",
		hex64 + "/standards/rfc/drafts/draft-foo.txt",
		hex64 + "/standards/onie/full/onie-nos-interface.txt",
		hex64 + "/docs/architecture/sample.md",
	}

	ledger := DocLedgerPath(t.TempDir(), "sess-standards")
	for _, key := range validKeys {
		if !validDocLedgerKey(key) {
			t.Errorf("validDocLedgerKey(%q) = false, want true", key)
		}
		if err := AppendDocRead(ledger, key); err != nil {
			t.Errorf("AppendDocRead(%q) failed: %v", key, err)
		}
	}

	got, err := ReadDocLedger(ledger)
	if err != nil {
		t.Fatalf("ReadDocLedger: %v", err)
	}
	for _, key := range validKeys {
		if !got[key] {
			t.Errorf("ReadDocLedger missing valid key %q", key)
		}
	}

	invalidKeys := []string{
		hex63 + "/standards/rfc/full/rfc7606.txt",
		hex65 + "/standards/rfc/full/rfc7606.txt",
		hex64Upper + "/standards/rfc/full/rfc7606.txt",
		hex64 + "/" + hex64 + "/standards/rfc/full/rfc7606.txt",
		hex64 + "/",
		hex64 + "//standards/rfc/full/rfc7606.txt",
		hex64 + "/../standards/rfc/full/rfc7606.txt",
		"ai/doc-coverage-baseline.txt",
		hex64 + "/ai/doc-coverage-baseline.txt",
		"standards/rfc/drafts/x.xml",
		hex64 + "/standards/rfc/drafts/x.xml",
		"standards/onie/full/x.COPYING",
		hex64 + "/standards/onie/full/x.COPYING",
		"standards/onie/full/x.GPL-2.0",
		"standards/rfc/declined/texts/rfc1.txt",
		hex64 + "/standards/rfc/declined/texts/rfc1.txt",
		"standards/reference/ietf/x.txt",
		hex64 + "/standards/reference/ietf/x.txt",
		"/standards/rfc/full/rfc7606.txt",
		`standards\rfc\full\rfc7606.txt`,
		"standards/rfc/full/rfc7606.txt\n",
		"standards/rfc/full/rfc7606.txt\x00",
	}
	for _, key := range invalidKeys {
		if validDocLedgerKey(key) {
			t.Errorf("validDocLedgerKey(%q) = true, want false", key)
		}
		if err := AppendDocRead(ledger, key); err == nil {
			t.Errorf("AppendDocRead accepted invalid key %q", key)
		}
	}
}
