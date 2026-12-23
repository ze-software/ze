package rfc

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// backlogFile is an evidence backlog holding one count per counted kind.
// Every case varies only the {not-applicable} count, the kind its fixture row
// carries; {lower-layer} is held at zero.
func backlogFile(notApplicable string) string {
	return "# fixture\nlower-layer 0\nnot-applicable " + notApplicable + "\n"
}

// backlogCounts is backlogFile as the parsed HEAD^ counts.
func backlogCounts(notApplicable int) map[string]int {
	return map[string]int{AnnotationLowerLayer: 0, AnnotationNotApplicable: notApplicable}
}

// VALIDATES: the exclusion evidence ratchet -- an untouched row lacking
// evidence is carried by the committed count; a row the commit added or
// changed is refused by id and is NOT also counted; a count that fell must be
// lowered in the file; a count that rose names the rows, tells the author to
// give rows their evidence and never to raise the line; a committed line that
// rose against HEAD^ or the pushed branch is refused naming the kind and both
// counts; a kind counted twice is refused; a kind at zero is refused row by
// row; {feature-declined}, which is never counted, has no line and its row is
// refused by id; git that cannot be read refuses; only an absent HEAD^
// passes, and says so; a missing or partial count file is refused.
// METHOD: legacy {not-applicable} rows of the fixture RFC, judged against
// HEAD^ baselines and count files varied per case.
func TestExclusionEvidenceRatchet(t *testing.T) {
	legacy := Requirement{RFC: selftestStem, RID: "RFC9999-2-1", Level: levelMust, Section: "2",
		Source: selftestSummaryRel, Line: 7, Annotation: &Annotation{Kind: AnnotationNotApplicable, Reason: "ze sends no widget"}}
	second := legacy
	second.RID = "RFC9999-2-2"
	prints := map[string]string{legacy.RID: evidenceFingerprint(&legacy), second.RID: evidenceFingerprint(&second)}
	changed := map[string]string{legacy.RID: "2\x00not-applicable\x00an older reason", second.RID: evidenceFingerprint(&second)}
	onlySecond := map[string]string{second.RID: evidenceFingerprint(&second)}
	declined := evidenceRow(t, "RFC9999-2-3", "2",
		`feature-declined: "A receiver MUST NOT reorder the frames of one widget."; internal/x/frame.go::sendFrame sends one frame`)
	declinedPrints := map[string]string{legacy.RID: prints[legacy.RID], declined.RID: evidenceFingerprint(&declined)}
	read := func(prints map[string]string, committed int) evidenceBaseline {
		return evidenceBaseline{state: priorRead, prints: prints, backlog: backlogCounts(committed), backlogAt: priorRevision}
	}
	pushedAt := func(base evidenceBaseline, committed int) evidenceBaseline {
		base.pushed, base.pushedAt = backlogCounts(committed), backlogRevision
		return base
	}
	cases := []struct {
		name    string
		backlog string
		rows    []Requirement
		base    evidenceBaseline
		want    []string
		notice  string
	}{
		{"an untouched row the count carries", backlogFile("1"), []Requirement{legacy}, read(prints, 1), nil, ""},
		{"a new row is refused and not counted", backlogFile("1"), []Requirement{legacy, second}, read(map[string]string{legacy.RID: prints[legacy.RID]}, 1),
			[]string{"RFC9999-2-2 is annotated {not-applicable} and lacks the evidence"}, ""},
		{"a changed row is refused and not counted", backlogFile("1"), []Requirement{legacy, second}, read(changed, 1),
			[]string{"RFC9999-2-1 is annotated {not-applicable} and lacks the evidence"}, ""},
		{"a row of a new summary", backlogFile("0"), []Requirement{legacy}, read(onlySecond, 0),
			[]string{"RFC9999-2-1 is annotated {not-applicable}"}, ""},
		{"no HEAD^ to compare", backlogFile("1"), []Requirement{legacy}, evidenceBaseline{state: priorAbsent, reason: "the checkout has no commit before HEAD"},
			nil, "no HEAD^"},
		{"git that cannot be read", backlogFile("1"), []Requirement{legacy}, evidenceBaseline{state: priorUnreadable, reason: "git ls-tree HEAD^ failed"},
			[]string{"cannot read HEAD^", "git ls-tree HEAD^ failed"}, ""},
		{"a count that fell", backlogFile("2"), []Requirement{legacy}, read(prints, 2),
			[]string{"set the line to `not-applicable 1`"}, ""},
		{"a count that rose", backlogFile("1"), []Requirement{legacy, second}, read(prints, 1),
			[]string{"2 {not-applicable} rows the commit left alone lack their evidence, and the committed count is 1",
				"the line never rises: give 1 of these rows the evidence", selftestSummaryRel + ":7 RFC9999-2-1", selftestSummaryRel + ":7 RFC9999-2-2"}, ""},
		{"a committed line that rose against HEAD^", backlogFile("2"), []Requirement{legacy, second}, read(prints, 1),
			[]string{"the {not-applicable} count rose from 1 at HEAD^ to 2", "`not-applicable 1`"}, ""},
		{"a committed line that fell against HEAD^", backlogFile("1"), []Requirement{legacy}, read(prints, 2), nil, ""},
		{"a committed line HEAD^ raised above the pushed branch", backlogFile("2"), []Requirement{legacy, second}, pushedAt(read(prints, 2), 1),
			[]string{"the {not-applicable} count rose from 1 at origin/main to 2", "`not-applicable 1`"}, ""},
		{"a committed line at the pushed count", backlogFile("1"), []Requirement{legacy}, pushedAt(read(prints, 2), 1), nil, ""},
		{"a feature-declined line", backlogFile("1") + "feature-declined 0\n", []Requirement{legacy}, read(prints, 1),
			[]string{"'feature-declined' is not a kind this ratchet counts"}, ""},
		{"an untouched feature-declined row outside its section", backlogFile("1"), []Requirement{legacy, declined}, read(declinedPrints, 1),
			[]string{"RFC9999-2-3 is annotated {feature-declined} and lacks the evidence", "is in section 3"}, ""},
		{"a kind counted twice", backlogFile("1") + "not-applicable 1\n", []Requirement{legacy}, read(prints, 1),
			[]string{"a second line counts {not-applicable}"}, ""},
		{"a kind at zero", backlogFile("0"), []Requirement{legacy}, read(prints, 0),
			[]string{"RFC9999-2-1 is annotated {not-applicable} and lacks the evidence"}, ""},
		{"no count file", "", []Requirement{legacy}, read(prints, 1), []string{"cannot read the committed evidence counts"}, ""},
		{"a kind with no line", "lower-layer 0\n", []Requirement{legacy}, read(prints, 1),
			[]string{"no line counts {not-applicable}"}, ""},
		{"an unknown kind", backlogFile("1") + "gap 3\n", []Requirement{legacy}, read(prints, 1),
			[]string{"'gap' is not a kind this ratchet counts"}, ""},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			tree := t.TempDir()
			files := map[string]string{"standards/rfc/full/rfc9999.txt": quoteFixtureSource}
			if one.backlog != "" {
				files[evidenceBacklogRel] = one.backlog
			}
			writeFixtureFiles(t, tree, files)
			errs, notice := checkExclusionEvidence(newEvidenceReader(tree), one.rows, one.base)
			// Every refusing case refuses once; its wants are parts of that one message.
			if refusals := min(len(one.want), 1); len(errs) != refusals {
				t.Fatalf("got %d refusals, want %d: %q", len(errs), refusals, errs)
			}
			joined := strings.Join(errs, "\n")
			for _, want := range one.want {
				if !strings.Contains(joined, want) {
					t.Errorf("refusals %q do not say %q", errs, want)
				}
			}
			if !strings.Contains(notice, one.notice) || (one.notice == "") != (notice == "") {
				t.Errorf("notice %q, want one saying %q", notice, one.notice)
			}
		})
	}
}

// VALIDATES: every refusal of the ratchet names the row or the file line and
// the edit that fixes it (ai/rules/user-facing-errors.md): a row refusal names
// the summary line, the id and the format; an untouched row whose evidence
// form no longer passes its check is refused by id, naming the failing check,
// and is not counted, so a commit that breaks one row's evidence while it
// backfills another cannot keep the count level.
// METHOD: an untouched row whose quoted evidence is not in its cited section,
// judged once under a committed count of 0 (refused by id) and then beside a
// legacy row with no evidence form under a committed count of 1, which that
// legacy row alone meets.
func TestExclusionEvidenceRefusalsNameTheFix(t *testing.T) {
	tree := t.TempDir()
	writeFixtureFiles(t, tree, map[string]string{"standards/rfc/full/rfc9999.txt": quoteFixtureSource,
		evidenceBacklogRel: backlogFile("0")})
	broken := evidenceRow(t, "RFC9999-2-1", "2",
		`not-applicable: "`+fixtureScopingSentence+`"; binds relay agents; it relays nothing`)
	errs, _ := checkExclusionEvidence(newEvidenceReader(tree), []Requirement{broken},
		evidenceBaseline{state: priorRead, prints: map[string]string{broken.RID: evidenceFingerprint(&broken)}, backlog: backlogCounts(0)})
	if len(errs) != 1 {
		t.Fatalf("got %d refusals, want the row: %q", len(errs), errs)
	}
	for _, want := range []string{selftestSummaryRel + ":7", "RFC9999-2-1", "is in section 3", notApplicableFormat} {
		if !strings.Contains(errs[0], want) {
			t.Errorf("the row refusal %q does not say %q", errs[0], want)
		}
	}
	writeFixtureFiles(t, tree, map[string]string{evidenceBacklogRel: backlogFile("1")})
	legacy := evidenceRow(t, "RFC9999-2-2", "2", "not-applicable: ze sends no widget")
	swapped, _ := checkExclusionEvidence(newEvidenceReader(tree), []Requirement{broken, legacy},
		evidenceBaseline{state: priorRead, prints: map[string]string{broken.RID: evidenceFingerprint(&broken),
			legacy.RID: evidenceFingerprint(&legacy)}, backlog: backlogCounts(1)})
	if len(swapped) != 1 {
		t.Fatalf("got %d refusals, want the broken row alone: %q", len(swapped), swapped)
	}
	for _, want := range []string{selftestSummaryRel + ":7: RFC9999-2-1", "no longer passes", "is in section 3", "restore"} {
		if !strings.Contains(swapped[0], want) {
			t.Errorf("the broken-evidence refusal %q does not say %q", swapped[0], want)
		}
	}
}

// VALIDATES: a {lower-layer} layer names a component a reader can check: a
// vendored module vendor/modules.txt lists, this checkout carries and the
// shipped ze links, a kernel CONFIG_ option Ze's runtime kernel config builds
// in (=y, as the build verifies a required option, and no later `is not set`,
// layered as the builder's own resolution layers it: a `# ze-base:` profile
// between kernel.config and runtime.config, every include after every profile
// fragment) and a require manifest lists, or a standard library package the
// shipped ze links; cmd/, vendor/, a testdata, `_` or `.` segment, `.` and
// `..` are refused, and a linked set nobody could list refuses every go: and
// vendor/ path rather than passing it.
// METHOD: the parser reads the path out of the layer, and the evidence reader
// judges each form against a fixture checkout holding two vendored modules,
// the kernel config fragments, a base profile and one included fragment, with
// the linked set given in place of `go list` (the fixture holds no Go
// module); a checkout holding no kernel config refuses every linux: path.
func TestLowerLayerNamesItsLayerPath(t *testing.T) {
	parsed, err := parseAnnotation("lower-layer: Linux IPv6 neighbor discovery, linux:CONFIG_IPV6; "+
		"internal/x/nd.go::install installs the address, and the kernel answers", "fixture", registerUpperCase)
	if err != nil {
		t.Fatalf("a lower-layer payload naming its layer path did not parse: %v", err)
	}
	if parsed.LayerPath != "linux:CONFIG_IPV6" {
		t.Errorf("LayerPath is %q, want linux:CONFIG_IPV6", parsed.LayerPath)
	}
	tree := t.TempDir()
	writeFixtureFiles(t, tree, map[string]string{
		"vendor/github.com/insomniacslk/dhcp/dhcpv6/doc.go": "package dhcpv6\n",
		"vendor/github.com/tool/only/doc.go":                "package only\n",
		vendorModulesRel: "# github.com/insomniacslk/dhcp v0.0.0-20240829085014-a3a4c1f04475\n## explicit; go 1.20\n" +
			"github.com/insomniacslk/dhcp/dhcpv6\n# github.com/gone/module v1.0.0\n## explicit\n" +
			"# github.com/tool/only v1.0.0\n## explicit\ngithub.com/tool/only\n",
		"deploy/kernel/runtime/kernel.config": "# ze-include: inc\nCONFIG_IPV6=y\n# CONFIG_WIDGET is not set\nCONFIG_LOCALVERSION=\"-ze\"\n" +
			"CONFIG_LATER=y\nCONFIG_UNREQUIRED=y\nCONFIG_BASED=y\n",
		"deploy/kernel/runtime/runtime.config": "# ze-base: basep\n# runtime\nCONFIG_XFRM_USER=y\nCONFIG_NF_TABLES=n\n# CONFIG_LATER is not set\n" +
			"CONFIG_MODULAR=m\n# CONFIG_INC is not set\n",
		"deploy/kernel/runtime/kernel.require":  "# fixture\nCONFIG_IPV6\nCONFIG_LATER\nCONFIG_BASED\n",
		"deploy/kernel/runtime/runtime.require": "CONFIG_XFRM_USER=y\nCONFIG_MODULAR\n",
		// The base profile sits between kernel.config and runtime.config.
		"deploy/kernel/runtime/basep.config":  "CONFIG_BASEONLY=y\n# CONFIG_BASED is not set\n",
		"deploy/kernel/runtime/basep.require": "CONFIG_BASEONLY\n",
		// The builder (resolveKernelProfile) layers every include after
		// every profile fragment, and verifies the include's own manifest.
		"deploy/kernel/builder/common/inc.config":  "CONFIG_INC=y\nCONFIG_INCONLY=y\n",
		"deploy/kernel/builder/common/inc.require": "CONFIG_INC\nCONFIG_INCONLY\n",
	})
	linked := linkedPackages{
		// cmd/go and the standard library's vendored chacha20 stand in the set
		// so that the cmd/ and vendor/ refusals, not their absence, refuse them.
		standard: map[string]bool{"crypto/x509": true, "net/http": true, "cmd/go": true, "vendor/golang.org/x/crypto/chacha20": true},
		modules:  map[string]bool{"github.com/insomniacslk/dhcp": true, "github.com/ze-software/ze": true},
	}
	cases := []struct{ path, refused string }{
		{"linux:CONFIG_IPV6", ""},
		{"linux:CONFIG_XFRM_USER", ""},
		{"linux:CONFIG_INC", ""},
		{"linux:CONFIG_INCONLY", ""},
		{"linux:CONFIG_BASEONLY", ""},
		{"linux:CONFIG_BASED", "is not enabled"},
		{"linux:CONFIG_MODULAR", "is not enabled"},
		{"go:crypto/x509", ""},
		{"go:net/http", ""},
		{"go:crypto/sha3", "is not a package of the Go standard library that the shipped ze links"},
		{"vendor/github.com/insomniacslk/dhcp", ""},
		{"vendor/github.com/tool/only", "that no shipped flavor of ze links"},
		{"vendor/github.com/insomniacslk/dhcp/dhcpv6", "names no module vendor/modules.txt lists"},
		{"", "names no component a reader can check"},
		{"vendor/github.com/gone/module", "cannot be opened in this checkout"},
		{"vendor/github.com/nowhere/module", "names no module vendor/modules.txt lists"},
		{"vendor/.", "holds a `.` segment"},
		{"vendor/modules.txt", "names no module vendor/modules.txt lists"},
		{"vendor/github.com", "names no module vendor/modules.txt lists"},
		{"vendor/GITHUB.com/insomniacslk/dhcp", "names no module vendor/modules.txt lists"},
		{"vendor/../go.mod", "climbs out of its source tree"},
		{"linux:CONFIG_LATER", "is not enabled"},
		{"linux:CONFIG_UNREQUIRED", "listed in none of deploy/kernel/runtime/kernel.require, deploy/kernel/runtime/basep.require, deploy/kernel/runtime/runtime.require, deploy/kernel/builder/common/inc.require"},
		{"linux:CONFIG_WIDGET", "is not enabled"},
		{"linux:CONFIG_NF_TABLES", "is not enabled"},
		{"linux:CONFIG_LOCALVERSION", "is not enabled"},
		{"linux:net/ipv6/ndisc.c", "names no CONFIG_ option"},
		{"linux:CONFIG_X/../y", "climbs out of its source tree"},
		{"go:crypto/nosuchpackage", "is not a package of the Go standard library"},
		{"go:github.com/x/y", "is not a package of the Go standard library"},
		{"go:.", "holds a `.` segment"},
		{"go:/", "is not a package of the Go standard library"},
		{"go:NET/HTTP", "is not a package of the Go standard library"},
		{"go:net/http/testdata", "which the go tool ignores"},
		{"go:go/doc/testdata", "which the go tool ignores"},
		{"go:net/_private", "which the go tool ignores"},
		{"go:net/.hidden", "which the go tool ignores"},
		{"go:cmd/go", "is not a package of the Go standard library"},
		{"go:vendor/golang.org/x/crypto/chacha20", "is not a package of the Go standard library"},
		{"go:../src/net", "climbs out of its source tree"},
	}
	reader := newEvidenceReader(tree)
	listed := 0
	reader.listLinked = func(string) (linkedPackages, string) {
		listed++
		return linked, ""
	}
	for _, one := range cases {
		missing, lacks := reader.layerPathGap(one.path)
		if one.refused == "" {
			if lacks {
				t.Errorf("%q was refused: %s", one.path, missing)
			}
			continue
		}
		if !lacks || !strings.Contains(missing, one.refused) {
			t.Errorf("%q answered (%q, %v), want a refusal saying %q", one.path, missing, lacks, one.refused)
		}
	}
	if listed != 1 {
		t.Errorf("the linked set was listed %d times, want once per check", listed)
	}
	unlisted := newEvidenceReader(tree)
	unlisted.listLinked = func(string) (linkedPackages, string) { return linkedPackages{}, "`go list` failed: fixture" }
	for _, path := range []string{"go:crypto/x509", "vendor/github.com/insomniacslk/dhcp"} {
		if missing, lacks := unlisted.layerPathGap(path); !lacks || !strings.Contains(missing, "`go list` failed: fixture") {
			t.Errorf("%q with no linked set answered (%q, %v), want the listing's refusal", path, missing, lacks)
		}
	}
	bare := t.TempDir()
	missing, lacks := newEvidenceReader(bare).layerPathGap("linux:CONFIG_IPV6")
	if !lacks || !strings.Contains(missing, "cannot resolve Ze's runtime kernel config") {
		t.Errorf("a checkout with no kernel config answered (%q, %v), want a refusal", missing, lacks)
	}
}

// VALIDATES: a linux: layer path tells a kernel config whose files cannot be
// resolved from one whose resolved fragment cannot be read, each by its own
// whole refusal: what failed, the system's reason and what to restore.
// METHOD: a checkout holding no fragment, through layerPathGap; and
// builtInKernelOptions over a list whose second file is gone, because the
// resolution reads every fragment before it answers the list, so no fixed
// checkout reaches the second refusal.
func TestKernelOptionsRefusalKeepsItsTwoTexts(t *testing.T) {
	t.Run("cannot resolve", func(t *testing.T) {
		bare := t.TempDir()
		want := "cannot resolve Ze's runtime kernel config (base config fragment " +
			filepath.Join(bare, filepath.FromSlash("deploy/kernel/runtime/kernel.config")) +
			" not found), so no linux: layer path can be checked against it; restore the fragments under deploy/kernel/runtime from git"
		refusal, refused := newEvidenceReader(bare).layerPathGap("linux:CONFIG_IPV6")
		if !refused {
			t.Fatal("a checkout with no kernel config was not refused")
		}
		if refusal != want {
			t.Errorf("the refusal is\n%s\nwant\n%s", refusal, want)
		}
	})

	t.Run("cannot read", func(t *testing.T) {
		tree := t.TempDir()
		writeFixtureFiles(t, tree, map[string]string{filepath.FromSlash("deploy/kernel/runtime/kernel.config"): "CONFIG_IPV6=y\n"})
		present := filepath.Join(tree, filepath.FromSlash("deploy/kernel/runtime/kernel.config"))
		gone := filepath.Join(tree, filepath.FromSlash("deploy/kernel/runtime/runtime.config"))
		want := "cannot read deploy/kernel/runtime/runtime.config (open " + gone +
			": no such file or directory), so no linux: layer path can be checked against Ze's kernel config; restore the file from git"
		options, refusal := builtInKernelOptions(tree, []string{present, gone})
		if refusal != want {
			t.Errorf("the refusal is\n%s\nwant\n%s", refusal, want)
		}
		if options != nil {
			t.Errorf("options %v were answered beside the refusal, want none", options)
		}
	})
}

// VALIDATES: goListLinked lists what the shipped ze links over this checkout:
// a standard package cmd/ze imports is in the set and one no flavor imports
// is not, a vendored module ze links is in the set and one only the lint tool
// uses is not, and a tree with no shipped flavor file refuses.
// METHOD: the real repository root, one listing; a bare directory.
func TestGoListLinkedListsTheShippedBinary(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	linked, refusal := goListLinked(root)
	if refusal != "" {
		t.Fatalf("listing what ze links refused: %s", refusal)
	}
	if !linked.standard["net/netip"] || linked.standard["net/rpc/jsonrpc"] {
		t.Errorf("net/netip linked %v, net/rpc/jsonrpc linked %v; want true, false", linked.standard["net/netip"], linked.standard["net/rpc/jsonrpc"])
	}
	// golang.org/x/sys is vendored and the shipped ze links it (netlink sockets, unix);
	// golangci-lint is vendored only for the lint tool, and no flavor links it.
	if !linked.modules["golang.org/x/sys"] || linked.modules["github.com/golangci/golangci-lint/v2"] {
		t.Errorf("golang.org/x/sys linked %v, golangci-lint linked %v; want true, false",
			linked.modules["golang.org/x/sys"], linked.modules["github.com/golangci/golangci-lint/v2"])
	}
	if _, refusal := goListLinked(t.TempDir()); !strings.Contains(refusal, "declares a shipped flavor") {
		t.Errorf("a tree with no flavor file answered %q, want a refusal", refusal)
	}
}

// VALIDATES: the prior revision is told apart three ways: a checkout with no
// git and a root commit have no HEAD^ (absent), a repository with two commits
// has one (read), and a shallow clone, a parent whose object is gone and a
// repository git cannot read are unreadable, never absent. Each unreadable
// reason carries its own fix, and the ratchet's refusal ends with that fix
// rather than a fixed sentence about another command.
// METHOD: fixture directories driven through priorRevisionState and
// checkExclusionEvidence; the parent object is removed from the loose object
// store `git commit` wrote it to.
func TestPriorRevisionState(t *testing.T) {
	refusesWith := func(t *testing.T, tree, fix string) {
		t.Helper()
		state, reason := priorRevisionState(tree)
		if state != priorUnreadable {
			t.Errorf("answered %v (%s), want unreadable", state, reason)
			return
		}
		writeFixtureFiles(t, tree, map[string]string{evidenceBacklogRel: backlogFile("0")})
		errs, _ := checkExclusionEvidence(newEvidenceReader(tree), nil, evidenceBaseline{state: state, reason: reason})
		if len(errs) != 1 || !strings.Contains(errs[0], fix) || strings.Contains(errs[0], "Repair the checkout until `git cat-file") {
			t.Errorf("the refusal %q does not end with its own fix %q alone", errs, fix)
		}
	}
	outside := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(outside))
	if state, _ := priorRevisionState(outside); state != priorAbsent {
		t.Errorf("a directory with no git answered %v, want absent", state)
	}
	root := t.TempDir()
	gitFixture(t, root, []string{"init", "-q"})
	if state, reason := priorRevisionState(root); state != priorAbsent {
		t.Errorf("a repository with no commit answered %v (%s), want absent", state, reason)
	}
	writeFixtureFiles(t, root, map[string]string{"a.txt": "a\n"})
	commitFixture(t, root, "one")
	if state, _ := priorRevisionState(root); state != priorAbsent {
		t.Errorf("a root commit answered %v, want absent", state)
	}
	commitFixtureEmptyTip(t, root)
	if state, reason := priorRevisionState(root); state != priorRead {
		t.Errorf("two commits answered %v (%s), want read", state, reason)
	}
	shallow := filepath.Join(t.TempDir(), "shallow")
	gitFixture(t, root, []string{"clone", "-q", "--depth", "1", "file://" + root, shallow})
	if state, _ := priorRevisionState(shallow); state != priorUnreadable {
		t.Errorf("a shallow clone answered %v, want unreadable", state)
	}
	t.Run("a shallow clone", func(t *testing.T) { refusesWith(t, shallow, "git fetch --unshallow") })
	parent, failure := gitAnswer(root, "rev-parse", "HEAD^")
	if failure != "" {
		t.Fatalf("name the fixture's parent: %s", failure)
	}
	if err := os.Remove(filepath.Join(root, ".git", "objects", parent[:2], parent[2:])); err != nil {
		t.Fatalf("drop the fixture's parent object: %v", err)
	}
	if state, reason := priorRevisionState(root); state != priorUnreadable {
		t.Errorf("a parent whose object is gone answered %v (%s), want unreadable", state, reason)
	}
	t.Run("a parent whose object is gone", func(t *testing.T) { refusesWith(t, root, "git fsck") })
	if err := os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte("garbage\n"), 0o600); err != nil {
		t.Fatalf("corrupt the fixture HEAD: %v", err)
	}
	if state, _ := priorRevisionState(root); state != priorUnreadable {
		t.Errorf("a corrupt repository answered %v, want unreadable", state)
	}
	t.Run("a corrupt repository", func(t *testing.T) { refusesWith(t, root, "repair the checkout until that command answers") })
}

// VALIDATES: through the real entry point (check), a commit that raises the
// committed backlog line against HEAD^ is refused naming the kind and both
// counts, and a commit that lowers it while backfilling the row passes.
// METHOD: two-commit fixture repositories (HEAD^ and HEAD), checked out
// detached as `./le verify worktree` does, over the check fixture corpus with
// one SHOULD row annotated {not-applicable}.
func TestCheckRefusesABacklogRiseAgainstPrior(t *testing.T) {
	const sentence = "A speaker MUST send the widget."
	legacy := "- [ ] [RFC9999-2-3] [SHOULD] " + sentence + " (§2) {not-applicable: ze sends no widget}"
	backfilled := "- [ ] [RFC9999-2-3] [SHOULD] " + checkReflectorSentence + ` (§2) {not-applicable: "` + checkReflectorSentence +
		`"; binds a route reflector; ze reflects no widget}`
	base := fixtureCorpus()
	base[selftestSourceRel] = checkReflectorSource
	base[selftestSummaryRel] = quoteFixtureSummary(legacy)
	base[evidenceBacklogRel] = backlogFile("1")

	rose := commitFixtureTip(t, base, map[string]string{evidenceBacklogRel: backlogFile("2")}, nil)
	gitFixture(t, rose, []string{"checkout", "-q", "--detach"})
	report, code := Check(rose, nil)
	if code != 1 {
		t.Fatalf("a backlog rise answered %d, want 1:\n%s", code, report.Text())
	}
	if !strings.Contains(strings.Join(report.Violations, "\n"), "the {not-applicable} count rose from 1 at HEAD^ to 2") {
		t.Errorf("the rise was not refused naming the kind and both counts:\n%s", report.Text())
	}

	fell := commitFixtureTip(t, base, map[string]string{selftestSummaryRel: quoteFixtureSummary(backfilled),
		evidenceBacklogRel: backlogFile("0")}, nil)
	gitFixture(t, fell, []string{"checkout", "-q", "--detach"})
	if report, code := Check(fell, nil); code != 0 {
		t.Fatalf("a backfill that lowers the line answered %d, want 0:\n%s", code, report.Text())
	}
}

// VALIDATES: priorEvidence reads the committed counts from the newest commit
// that holds the backlog file, at HEAD^ and at the pushed branch: a file
// deleted in HEAD^ still compares the counts it held before, so deleting it in
// one commit and restoring it raised in the next is refused; a history that
// never held it compares nothing; a malformed committed copy is not refused
// once the working tree's copy parses, so the commit repairing it can pass,
// while its counts compare from the newest ancestor whose copy parses and the
// rows are still judged; summaries HEAD^ could not read refuse.
// METHOD: fixture repositories of three commits, the pushed branch set with
// `git update-ref refs/remotes/origin/main`, judged through priorEvidence and
// checkExclusionEvidence.
func TestPriorEvidenceReadsTheNewestCommitHoldingTheBacklog(t *testing.T) {
	commits := func(t *testing.T, bodies ...string) string {
		t.Helper()
		root := t.TempDir()
		gitFixture(t, root, []string{"init", "-q"})
		writeFixtureFiles(t, root, map[string]string{"a.txt": "a\n"})
		for i, body := range bodies {
			if body == "" && i > 0 {
				commitFixtureEmptyTip(t, root)
				continue
			}
			if body != "" {
				writeFixtureFiles(t, root, map[string]string{evidenceBacklogRel: body})
			}
			commitFixture(t, root, "commit "+strconv.Itoa(i))
		}
		return root
	}

	deleted := commits(t, backlogFile("1"), fixtureRemoved)
	gitFixture(t, deleted, []string{"update-ref", "refs/remotes/origin/main", "HEAD"})
	commitFixtureEmptyTip(t, deleted)
	holder, failure := gitAnswer(deleted, "rev-parse", "HEAD~2")
	if failure != "" {
		t.Fatalf("name the commit holding the file: %s", failure)
	}
	base := priorEvidence(deleted, map[string]string{}, map[string]bool{}, true)
	if base.state != priorRead || base.backlog[AnnotationNotApplicable] != 1 || !strings.Contains(base.backlogAt, holder) {
		t.Errorf("HEAD^ deleted the file: got state %v, counts %v at %q, want 1 read at %s", base.state, base.backlog, base.backlogAt, holder)
	}
	if base.pushed[AnnotationNotApplicable] != 1 || !strings.Contains(base.pushedAt, holder) {
		t.Errorf("the pushed branch deleted the file: got counts %v at %q, want 1 at %s", base.pushed, base.pushedAt, holder)
	}
	writeFixtureFiles(t, deleted, map[string]string{evidenceBacklogRel: backlogFile("3")})
	errs, _ := checkExclusionEvidence(newEvidenceReader(deleted), nil, base)
	if joined := strings.Join(errs, "\n"); !strings.Contains(joined, "rose from 1 at "+holder) {
		t.Errorf("a line restored above the deleted file's count was not refused: %q", errs)
	}

	never := commits(t, "", "")
	if base := priorEvidence(never, map[string]string{}, map[string]bool{}, true); base.state != priorRead || base.backlog != nil {
		t.Errorf("a history that never held the file answered %v, counts %v; want read with nothing to compare",
			base.state, base.backlog)
	}

	// The commit that repairs a malformed HEAD^ copy: the working tree's copy
	// parses, so nothing refuses it.
	malformed := commits(t, "not-applicable many\n", "")
	base = priorEvidence(malformed, map[string]string{}, map[string]bool{}, true)
	if base.state != priorRead || base.backlog != nil {
		t.Errorf("a history holding only a malformed copy answered %v, counts %v; want read with nothing to compare", base.state, base.backlog)
	}
	writeFixtureFiles(t, malformed, map[string]string{evidenceBacklogRel: backlogFile("0")})
	if errs, _ := checkExclusionEvidence(newEvidenceReader(malformed), nil, base); len(errs) != 0 {
		t.Errorf("the commit repairing a malformed committed file was refused as %q, want no refusal", errs)
	}

	// A malformed HEAD^ copy over a valid ancestor: the counts compare from
	// that ancestor, so a commit that breaks the file cannot let the next
	// raise it, and the rows are still judged.
	fallback := commits(t, backlogFile("1"), "not-applicable many\n", "")
	valid, failure := gitAnswer(fallback, "rev-parse", "HEAD~2")
	if failure != "" {
		t.Fatalf("name the commit holding the valid file: %s", failure)
	}
	base = priorEvidence(fallback, map[string]string{}, map[string]bool{}, true)
	if base.backlog[AnnotationNotApplicable] != 1 || !strings.Contains(base.backlogAt, valid) {
		t.Errorf("a malformed HEAD^ over a valid ancestor answered counts %v at %q; want 1 at %s",
			base.backlog, base.backlogAt, valid)
	}
	writeFixtureFiles(t, fallback, map[string]string{evidenceBacklogRel: backlogFile("3")})
	added := Requirement{RFC: selftestStem, RID: "RFC9999-2-1", Level: levelMust, Section: "2",
		Source: selftestSummaryRel, Line: 7, Annotation: &Annotation{Kind: AnnotationNotApplicable, Reason: "ze sends no widget"}}
	errs, _ = checkExclusionEvidence(newEvidenceReader(fallback), []Requirement{added}, base)
	joined := strings.Join(errs, "\n")
	for _, want := range []string{"rose from 1 at " + valid, "RFC9999-2-1 is annotated {not-applicable}"} {
		if !strings.Contains(joined, want) {
			t.Errorf("a malformed HEAD^ over a valid ancestor was refused as %q, want it to say %q", errs, want)
		}
	}

	if base := priorEvidence(never, nil, nil, false); base.state != priorUnreadable {
		t.Errorf("summaries HEAD^ could not read answered %v, want unreadable", base.state)
	}
}

// VALIDATES: a row of a summary HEAD^ could not parse is judged against the
// fingerprint the pushed branch records for it, and is new when none is
// recorded, so a summary nobody could read never shelters a changed row.
// METHOD: evidenceRowIsNew over baselines that mark the fixture stem
// unreadable, with and without pushed fingerprints.
func TestEvidenceRowOfAnUnreadableSummary(t *testing.T) {
	row := Requirement{RFC: selftestStem, RID: "RFC9999-2-1", Section: "2",
		Annotation: &Annotation{Kind: AnnotationNotApplicable, Reason: "ze sends no widget"}}
	held := evidenceFingerprint(&row)
	unreadable := map[string]bool{selftestStem: true}
	cases := []struct {
		name   string
		pushed map[string]string
		isNew  bool
	}{
		{"no fingerprint recorded anywhere", nil, true},
		{"the pushed branch records it unchanged", map[string]string{row.RID: held}, false},
		{"the pushed branch records another reason", map[string]string{row.RID: "2\x00not-applicable\x00older"}, true},
	}
	for _, one := range cases {
		base := evidenceBaseline{state: priorRead, prints: map[string]string{row.RID: held}, unreadable: unreadable, pushedPrints: one.pushed, pushedRead: one.pushed != nil}
		if got := evidenceRowIsNew(&row, base); got != one.isNew {
			t.Errorf("%s: evidenceRowIsNew answered %v, want %v", one.name, got, one.isNew)
		}
	}
}

// VALIDATES: the role a quoted {not-applicable} row binds is found in its
// quote at word boundaries, is not made only of words for any party, and is
// held against the roles the summary's Meta `Ze roles` row declares: a bound
// role equal to, holding or held by a declared role is refused after case, a
// leading article and a plural are set aside; a summary with such a row and
// no `Ze roles` row is refused, naming the row to add; a legacy row needs none.
// A bound role that is a generic head noun qualified only by a declared role's
// words is refused, determiners and quantifiers are dropped from its front, a
// plural in -ies is the singular in -y, and a Ze roles entry that names no
// role (a placeholder, a dash) is refused.
// METHOD: ParseSummaryText over the fixture summary with its Ze roles row
// replaced per case, one row quoting one sentence.
func TestNotApplicableRolesAreWholeWordsAndDistinct(t *testing.T) {
	const sentence = "A BGP speaker MUST send the widget before any frame."
	const qualified = "Every remote BGP implementation MUST send the widget before any frame."
	const proxies = "Proxies MUST forward the widget before any frame is sent."
	cases := []struct{ sentence, roles, bound, refused string }{
		{sentence, "speaker, receiver", "the widget", "is not the subject of the quoted obligation"},
		{sentence, "route reflector", "a BGP speaker", ""},
		{sentence, "BGP speaker", "BGP speakers", "one role holds the other"},
		{sentence, "speaker", "a BGP speaker", "one role holds the other"},
		{sentence, "route reflector, BGP speakers", "The BGP Speaker", "one role holds the other"},
		{sentence, "widget sender", "widgets", "is not the subject of the quoted obligation"},
		{sentence, "route reflector", "s", "is not the subject of the quoted obligation"},
		{sentence, "route reflector", "speak", "is not the subject of the quoted obligation"},
		{sentence, "route reflector", "speakers", "a word for any party to a protocol"},
		{sentence, "route reflector", "the speaker", "a word for any party to a protocol"},
		{sentence, "", "a BGP speaker", "Add the row `| Ze roles | <role>, <role> |`"},
		{sentence, "speaker, ", "a BGP speaker", "holds an empty role"},
		{sentence, "none", "a BGP speaker", "'none', which names no role"},
		{sentence, "route reflector, -", "a BGP speaker", "'-', which names no role"},
		{sentence, "N/A", "a BGP speaker", "'N/A', which names no role"},
		{qualified, "BGP speaker", "BGP implementations", "qualified only by words of the role 'BGP speaker'"},
		{qualified, "BGP speaker", "each remote BGP implementation", "qualified only by words of the role 'BGP speaker'"},
		{qualified, "route reflector", "a BGP implementation", ""},
		{qualified, "remote BGP implementation", "BGP implementation", "one role holds the other"},
		{proxies, "proxy", "proxies", "one role holds the other"},
		{proxies, "route reflector", "proxies", ""},
	}
	for _, one := range cases {
		row := "- [ ] [RFC9999-2-3] [SHOULD] " + one.sentence + ` (§2) {not-applicable: "` + one.sentence + `"; binds ` + one.bound + `; it sends no widget}`
		_, err := ParseSummaryText(fixtureWithZeRoles(t, one.roles, row), selftestStem, selftestSummaryRel, registerByNumber(selftestStem))
		if one.refused == "" {
			if err != nil {
				t.Errorf("binds %q with ze roles %q was refused: %v", one.bound, one.roles, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), one.refused) {
			t.Errorf("binds %q with ze roles %q answered %v, want a refusal saying %q", one.bound, one.roles, err, one.refused)
		}
	}
	// "server" is inside "observer" as letters, not as a word.
	observer := `- [ ] [RFC9999-2-3] [SHOULD] A server MUST send it. (§2) {not-applicable: "A server MUST send the widget before any frame."; binds a server; it sends no widget}`
	if _, err := ParseSummaryText(fixtureWithZeRoles(t, "observer", observer), selftestStem, selftestSummaryRel, registerByNumber(selftestStem)); err != nil {
		t.Errorf("binds a server with ze an observer was refused: %v", err)
	}
	legacy := "- [ ] [RFC9999-2-3] [SHOULD] " + sentence + " (§2) {not-applicable: ze sends no widget}"
	if _, err := ParseSummaryText(fixtureWithZeRoles(t, "", legacy), selftestStem, selftestSummaryRel, registerByNumber(selftestStem)); err != nil {
		t.Errorf("a legacy row in a summary declaring no ze roles was refused: %v", err)
	}
}

// fixtureWithZeRoles is the fixture summary holding rows, its `Ze roles` row
// set to roles, or removed when roles is empty.
func fixtureWithZeRoles(t *testing.T, roles string, rows ...string) string {
	t.Helper()
	summary := quoteFixtureSummary(rows...)
	if !strings.Contains(summary, selftestZeRolesRow) {
		t.Fatal("the fixture summary holds no Ze roles row to replace")
	}
	replacement := ""
	if roles != "" {
		replacement = "| Ze roles | " + roles + " |\n"
	}
	return strings.Replace(summary, selftestZeRolesRow, replacement, 1)
}

// VALIDATES: the pushed branch is told apart three ways: absent (no
// refs/remotes/origin/main) judges against HEAD^ alone and says so in the
// notice; a ref that names no commit is unreadable, with its fix; a ref that
// names a commit is read.
// METHOD: a two-commit fixture repository judged through priorEvidence and
// checkExclusionEvidence with no ref, the ref pointed at a blob, and the ref
// pointed at HEAD.
func TestPushedBranchAbsentOrUnreadable(t *testing.T) {
	tree := t.TempDir()
	gitFixture(t, tree, []string{"init", "-q"})
	writeFixtureFiles(t, tree, map[string]string{evidenceBacklogRel: backlogFile("0")})
	commitFixture(t, tree, "first")
	commitFixtureEmptyTip(t, tree)
	base := priorEvidence(tree, map[string]string{}, map[string]bool{}, true)
	if base.state != priorRead || base.pushedRead {
		t.Fatalf("no pushed branch answered %v, pushed read %v; want read against HEAD^ alone", base.state, base.pushedRead)
	}
	if errs, notice := checkExclusionEvidence(newEvidenceReader(tree), nil, base); len(errs) != 0 || !strings.Contains(notice, "no origin/main") {
		t.Errorf("no pushed branch answered %q with notice %q, want no refusal and a notice", errs, notice)
	}
	blob, failure := gitAnswer(tree, "rev-parse", "HEAD:"+evidenceBacklogRel)
	if failure != "" {
		t.Fatal(failure)
	}
	gitFixture(t, tree, []string{"update-ref", pushedBranchRef, blob})
	base = priorEvidence(tree, map[string]string{}, map[string]bool{}, true)
	if base.state != priorUnreadable || !strings.Contains(base.reason, "names no commit") || !strings.Contains(base.reason, "git fetch origin") {
		t.Errorf("a pushed ref naming a blob answered %v %q, want unreadable with its fix", base.state, base.reason)
	}
	gitFixture(t, tree, []string{"update-ref", pushedBranchRef, "HEAD"})
	if base = priorEvidence(tree, map[string]string{}, map[string]bool{}, true); base.state != priorRead || !base.pushedRead || base.pushedNotice != "" {
		t.Errorf("a pushed ref naming HEAD answered %v, pushed read %v, notice %q; want read", base.state, base.pushedRead, base.pushedNotice)
	}
}

// VALIDATES: through the real entry point (check), a row the tip commit adds
// lacking its evidence, and a row whose reason the tip commit edits, are each
// refused by id, though the committed count would carry an untouched row.
// METHOD: two-commit fixture repositories over the check fixture corpus, the
// tip adding RFC9999-2-4 in one and rewording RFC9999-2-3's reason in the other.
func TestCheckRefusesANewAndAnEditedRowLackingEvidence(t *testing.T) {
	const sentence = "A speaker MUST send the widget."
	legacy := "- [ ] [RFC9999-2-3] [SHOULD] " + sentence + " (§2) {not-applicable: ze sends no widget}"
	base := fixtureCorpus()
	base[selftestSourceRel] = checkReflectorSource
	base[selftestSummaryRel] = quoteFixtureSummary(legacy)
	base[evidenceBacklogRel] = backlogFile("1")
	cases := []struct{ name, summary, refused string }{
		{"a new row", quoteFixtureSummary(legacy, "- [ ] [RFC9999-2-4] [SHOULD] "+sentence+" (§2) {not-applicable: ze sends none}"),
			"RFC9999-2-4 is annotated {not-applicable} and lacks the evidence"},
		{"an edited row", quoteFixtureSummary("- [ ] [RFC9999-2-3] [SHOULD] " + sentence + " (§2) {not-applicable: ze sends no widget at all}"),
			"RFC9999-2-3 is annotated {not-applicable} and lacks the evidence"},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			tip := commitFixtureTip(t, base, map[string]string{selftestSummaryRel: one.summary}, nil)
			gitFixture(t, tip, []string{"checkout", "-q", "--detach"})
			report, code := Check(tip, nil)
			if code != 1 || !strings.Contains(strings.Join(report.Violations, "\n"), one.refused) {
				t.Errorf("answered %d, want 1 refusing %q:\n%s", code, one.refused, report.Text())
			}
		})
	}
}

// VALIDATES: a row is counted against the backlog only when HEAD^ and the
// pushed origin/main both record it unchanged, so one red commit that
// backfills row A and adds a lacking row R, keeping the line level, cannot let
// the next commit carry R as backlog: R is refused by id. A clone with no
// pushed branch judges against HEAD^ alone, as documented, and counts R.
// METHOD: three commits through the real entry point (check): the pushed base
// with legacy row RFC9999-2-3, the commit that backfills it and adds
// RFC9999-2-4 lacking evidence, and an empty tip, checked out detached.
func TestCheckRefusesARowAddedSinceThePushedBranch(t *testing.T) {
	const sentence = "A speaker MUST send the widget."
	legacy := "- [ ] [RFC9999-2-3] [SHOULD] " + sentence + " (§2) {not-applicable: ze sends no widget}"
	backfilled := "- [ ] [RFC9999-2-3] [SHOULD] " + checkReflectorSentence + ` (§2) {not-applicable: "` + checkReflectorSentence +
		`"; binds a route reflector; ze reflects no widget}`
	added := "- [ ] [RFC9999-2-4] [SHOULD] " + sentence + " (§2) {not-applicable: ze sends none}"
	base := fixtureCorpus()
	base[selftestSourceRel] = checkReflectorSource
	base[selftestSummaryRel] = quoteFixtureSummary(legacy)
	base[evidenceBacklogRel] = backlogFile("1")
	tip := commitFixtureTip(t, base, map[string]string{selftestSummaryRel: quoteFixtureSummary(backfilled, added)}, nil)
	gitFixture(t, tip, []string{"update-ref", "refs/remotes/origin/main", "HEAD^"})
	commitFixtureEmptyTip(t, tip)
	gitFixture(t, tip, []string{"checkout", "-q", "--detach"})
	const refused = "RFC9999-2-4 is annotated {not-applicable} and lacks the evidence"
	report, code := Check(tip, nil)
	if code != 1 || !strings.Contains(strings.Join(report.Violations, "\n"), refused) {
		t.Errorf("a row added since the pushed branch answered %d, want 1 refusing %q:\n%s", code, refused, report.Text())
	}
	gitFixture(t, tip, []string{"update-ref", "-d", "refs/remotes/origin/main"})
	if report, code := Check(tip, nil); code != 0 {
		t.Errorf("with no pushed branch, a row HEAD^ holds unchanged answered %d, want 0 (counted):\n%s", code, report.Text())
	}
}

// VALIDATES: pushedFingerprints reads origin/main for real: a row of a summary
// HEAD^ cannot parse is judged against the pushed branch, so a row it records
// unchanged is not new and a row whose reason changed is refused by id; with
// no pushed branch every row of that summary is new.
// METHOD: a git fixture whose first commit (set as origin/main) holds two
// legacy rows, whose second holds an unparseable summary (a duplicate id), and
// whose tip keeps RFC9999-2-3 and rewords RFC9999-2-4, judged through
// baselineLevels, priorEvidence and checkExclusionEvidence.
func TestPushedFingerprintsJudgeASummaryHEADParentCannotParse(t *testing.T) {
	const sentence = "A speaker MUST send the widget."
	kept := "- [ ] [RFC9999-2-3] [SHOULD] " + sentence + " (§2) {not-applicable: ze sends no widget}"
	reworded := "- [ ] [RFC9999-2-4] [SHOULD] " + sentence + " (§2) {not-applicable: ze sends none}"
	tree := t.TempDir()
	gitFixture(t, tree, []string{"init", "-q"})
	writeFixtureFiles(t, tree, map[string]string{evidenceBacklogRel: backlogFile("2"),
		selftestSummaryRel: quoteFixtureSummary(kept, "- [ ] [RFC9999-2-4] [SHOULD] "+sentence+" (§2) {not-applicable: ze sends no widget}")})
	commitFixture(t, tree, "pushed")
	gitFixture(t, tree, []string{"update-ref", "refs/remotes/origin/main", "HEAD"})
	writeFixtureFiles(t, tree, map[string]string{selftestSummaryRel: quoteFixtureSummary(kept, kept)})
	commitFixture(t, tree, "unparseable")
	writeFixtureFiles(t, tree, map[string]string{evidenceBacklogRel: backlogFile("1"), selftestSummaryRel: quoteFixtureSummary(kept, reworded)})
	commitFixture(t, tree, "tip")
	rows, err := ParseSummaryText(quoteFixtureSummary(kept, reworded), selftestStem, selftestSummaryRel, registerByNumber(selftestStem))
	if err != nil {
		t.Fatalf("parse the tip summary: %v", err)
	}
	var keptRow, rewordedRow *Requirement
	for i := range rows {
		switch rows[i].RID {
		case "RFC9999-2-3":
			keptRow = &rows[i]
		case "RFC9999-2-4":
			rewordedRow = &rows[i]
		}
	}
	if keptRow == nil || rewordedRow == nil {
		t.Fatalf("the tip summary holds %v, want RFC9999-2-3 and RFC9999-2-4", rows)
	}
	judge := func(t *testing.T) evidenceBaseline {
		t.Helper()
		_, prints, unreadable, known := baselineLevels(tree)
		if !unreadable[selftestStem] {
			t.Fatalf("HEAD^'s duplicate-id summary parsed (unreadable %v), so the fixture proves nothing", unreadable)
		}
		return priorEvidence(tree, prints, unreadable, known)
	}

	base := judge(t)
	if evidenceRowIsNew(keptRow, base) {
		t.Errorf("a row origin/main records unchanged was judged new")
	}
	if !evidenceRowIsNew(rewordedRow, base) {
		t.Errorf("a row whose reason changed since origin/main was judged untouched")
	}
	errs, _ := checkExclusionEvidence(newEvidenceReader(tree), rows, base)
	joined := strings.Join(errs, "\n")
	if !strings.Contains(joined, "RFC9999-2-4 is annotated {not-applicable}") || strings.Contains(joined, "RFC9999-2-3 is annotated") {
		t.Errorf("refusals %q, want RFC9999-2-4 refused by id and RFC9999-2-3 counted", errs)
	}

	gitFixture(t, tree, []string{"update-ref", "-d", "refs/remotes/origin/main"})
	base = judge(t)
	if !evidenceRowIsNew(keptRow, base) || !evidenceRowIsNew(rewordedRow, base) {
		t.Errorf("with no pushed branch, a row of a summary HEAD^ cannot parse was judged untouched")
	}
}

// checkReflectorSentence is an obligation whose subject is a qualified role,
// and checkReflectorSource the check fixture RFC text carrying it at the end of
// section 2, so a check-level row can carry a quoted {not-applicable} that
// passes. It names a receiver too, because the fixture summary declares ze
// is a speaker and a receiver, and each declared role must be in the RFC. Its
// keyword is SHOULD, the level of the check fixture rows that quote it, since a
// quoted obligation's first keyword must be its row's level.
const (
	checkReflectorSentence = "A route reflector SHOULD reflect the widget to every receiver."
	checkReflectorSource   = checkFixtureSource + "\n    " + checkReflectorSentence + "\n"
)

// VALIDATES: each role a summary's `Ze roles` row declares is one its RFC
// names: a role the text never holds as whole words is refused naming it, a
// plural in the text counts as the role, a summary with no quoted
// {not-applicable} row is not judged, and an absent RFC text refuses with the
// command that fetches it.
// METHOD: checkZeRolesInText over the quote fixture text, one quoted row of
// rfc9999, the declared roles varied.
func TestZeRolesAreNamedByTheRFC(t *testing.T) {
	tree := t.TempDir()
	writeFixtureFiles(t, tree, map[string]string{"standards/rfc/full/rfc9999.txt": quoteFixtureSource})
	quoted := evidenceRow(t, "RFC9999-2-1", "2",
		`not-applicable: "`+fixtureReflectorSentence+`"; binds a route reflector; it reflects no widget`)
	legacy := evidenceRow(t, "RFC9999-2-2", "2", "not-applicable: ze sends no widget")
	cases := []struct {
		name    string
		roles   []string
		rows    []Requirement
		refused string
	}{
		{"roles the RFC names", []string{"speaker", "receivers"}, []Requirement{quoted}, ""},
		{"a role the RFC never names", []string{"speaker", "observer"}, []Requirement{quoted}, "declares 'observer', which standards/rfc/full/rfc9999.txt never names"},
		{"a role made of letters of a word", []string{"speak"}, []Requirement{quoted}, "declares 'speak'"},
		{"no quoted row", []string{"observer"}, []Requirement{legacy}, ""},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			errs := checkZeRolesInText(newEvidenceReader(tree), map[string]Meta{selftestStem: {ZeRoles: one.roles}}, one.rows)
			if one.refused == "" {
				if len(errs) != 0 {
					t.Errorf("refused %q", errs)
				}
				return
			}
			if len(errs) != 1 || !strings.Contains(errs[0], one.refused) || !strings.Contains(errs[0], selftestSummaryRel) {
				t.Errorf("answered %q, want one refusal naming %s and saying %q", errs, selftestSummaryRel, one.refused)
			}
		})
	}
	errs := checkZeRolesInText(newEvidenceReader(t.TempDir()), map[string]Meta{selftestStem: {ZeRoles: []string{"speaker"}}}, []Requirement{quoted})
	if len(errs) != 1 || !strings.Contains(errs[0], "standards/rfc/full/rfc9999.txt is absent") || !strings.Contains(errs[0], "curl -o standards/rfc/full/rfc9999.txt") {
		t.Errorf("an absent RFC text answered %q, want a refusal naming the fetch", errs)
	}
}

// VALIDATES: a committed copy of the backlog file that still counts a retired
// kind ({feature-declined}) parses as history, so the rise check against HEAD^
// compares its counts rather than nothing, while the working-tree copy is
// refused for that line; a history and a pushed branch that never held a copy
// that parses each print a notice, so a half that compares nothing says so.
// METHOD: fixture repositories judged through priorEvidence and
// checkExclusionEvidence: one whose HEAD^ copy holds a feature-declined line,
// and one that never held the file with origin/main set at HEAD.
func TestHistoricalBacklogSkipsRetiredKinds(t *testing.T) {
	root := t.TempDir()
	gitFixture(t, root, []string{"init", "-q"})
	writeFixtureFiles(t, root, map[string]string{evidenceBacklogRel: backlogFile("1") + "feature-declined 22\n"})
	commitFixture(t, root, "old shape")
	commitFixtureEmptyTip(t, root)
	base := priorEvidence(root, map[string]string{}, map[string]bool{}, true)
	if base.state != priorRead || base.backlog[AnnotationNotApplicable] != 1 || base.historyNotice != "" {
		t.Fatalf("a HEAD^ copy holding a retired kind answered state %v, counts %v, notice %q; want 1 read with no notice",
			base.state, base.backlog, base.historyNotice)
	}
	writeFixtureFiles(t, root, map[string]string{evidenceBacklogRel: backlogFile("2")})
	errs, _ := checkExclusionEvidence(newEvidenceReader(root), nil, base)
	if joined := strings.Join(errs, "\n"); !strings.Contains(joined, "the {not-applicable} count rose from 1 at HEAD^ to 2") {
		t.Errorf("a rise above a HEAD^ copy holding a retired kind was not refused: %q", errs)
	}
	writeFixtureFiles(t, root, map[string]string{evidenceBacklogRel: backlogFile("1") + "feature-declined 0\n"})
	if errs, _ := checkExclusionEvidence(newEvidenceReader(root), nil, base); len(errs) != 1 || !strings.Contains(errs[0], "'feature-declined' is not a kind this ratchet counts") {
		t.Errorf("a working-tree copy holding a retired kind answered %q, want it refused", errs)
	}

	never := t.TempDir()
	gitFixture(t, never, []string{"init", "-q"})
	writeFixtureFiles(t, never, map[string]string{"a.txt": "a\n"})
	commitFixture(t, never, "first")
	commitFixtureEmptyTip(t, never)
	gitFixture(t, never, []string{"update-ref", pushedBranchRef, "HEAD"})
	base = priorEvidence(never, map[string]string{}, map[string]bool{}, true)
	if base.state != priorRead || !base.pushedRead {
		t.Fatalf("a history without the file answered %v, pushed read %v; want both read", base.state, base.pushedRead)
	}
	writeFixtureFiles(t, never, map[string]string{evidenceBacklogRel: backlogFile("0")})
	_, notice := checkExclusionEvidence(newEvidenceReader(never), nil, base)
	for _, want := range []string{"no commit at or before HEAD^ holds a copy", "no commit at or before origin/main holds a copy"} {
		if !strings.Contains(notice, want) {
			t.Errorf("the notice %q does not say %q", notice, want)
		}
	}
}

// VALIDATES: the refusal of a generic bound role advises roles that are not
// themselves refused: the example names neither a generic role nor one a BGP
// summary declares ze fills.
// METHOD: the refusal text is read and each advised role is parsed as the
// bound role of an obligation naming it, against Ze roles `BGP speaker`.
func TestGenericRoleRefusalAdvisesARoleThatPasses(t *testing.T) {
	_, err := parseAnnotation(`not-applicable: "A speaker MUST send the widget before any frame."; binds a speaker; it sends none`, "fixture", registerUpperCase)
	if err == nil || !strings.Contains(err.Error(), "(a route reflector, a DHCP relay agent)") {
		t.Fatalf("the generic refusal %v does not advise the roles this test checks", err)
	}
	for _, role := range []string{"a route reflector", "a DHCP relay agent"} {
		sentence := strings.ToUpper(role[:1]) + role[1:] + " MUST send the widget before any frame."
		row := "- [ ] [RFC9999-2-3] [SHOULD] " + sentence + ` (§2) {not-applicable: "` + sentence + `"; binds ` + role + `; it sends none}`
		if _, err := ParseSummaryText(fixtureWithZeRoles(t, "BGP speaker", row), selftestStem, selftestSummaryRel, registerByNumber(selftestStem)); err != nil {
			t.Errorf("the advised role %q is refused for a BGP summary: %v", role, err)
		}
	}
}

// VALIDATES: a flavor file whose //go:build line is a disjunction, or that has
// none, refuses what ze links, naming the file and saying the set cannot be
// listed, so a flavor the parser cannot read never shrinks the linked set;
// each refusal carries exactly one fix, naming the file, or the glob when no
// flavor file exists.
// METHOD: goListLinked over a tree holding one such cmd/ze flavor file each,
// and over a tree holding none.
func TestGoListLinkedRefusesAnUnreadableFlavor(t *testing.T) {
	cases := []struct{ body, says string }{
		{"//go:build ze_core || ze_distro\n\npackage main\n", "is not a conjunction of tags and negations"},
		{"package main\n", "carries no //go:build line"},
	}
	for _, one := range cases {
		tree := t.TempDir()
		writeFixtureFiles(t, tree, map[string]string{"cmd/ze/build_tag_core_test.go": one.body})
		_, refusal := goListLinked(tree)
		for _, want := range []string{"cmd/ze/build_tag_core_test.go", one.says, "so what ze links cannot be listed"} {
			if !strings.Contains(refusal, want) {
				t.Errorf("the refusal %q does not say %q", refusal, want)
			}
		}
		// One fix, after the one `;` that opens it.
		if strings.Count(refusal, ";") != 1 {
			t.Errorf("the refusal %q does not carry exactly one fix", refusal)
		}
	}
	_, refusal := goListLinked(t.TempDir())
	if !strings.Contains(refusal, "restore the cmd/ze/build_tag_*_test.go files from git") || strings.Count(refusal, ";") != 1 {
		t.Errorf("a tree with no flavor file answered %q, want one fix naming the glob", refusal)
	}
}

// VALIDATES: AC-37 -- every source and role guard remains active on the
// document-author evidence route: missing RFC text, wrong section, incomplete
// sentence / dropped condition, borrowed obligation, altered level, generic
// actor, and a role Ze declares it fills are each refused, while complete real
// RFC 7606 Section 8 and RFC 5492 Section 4 rows pass.
// METHOD: (*evidenceReader).gap and ParseSummaryText against real RFC texts
// copied into temporary fixture trees.
func TestDocumentAuthorEvidenceGuards(t *testing.T) {
	const (
		rfc7606Quote = "A document that specifies a new BGP attribute MUST provide specifics regarding what constitutes an error for that attribute and how that error is to be handled."
		rfc5492Quote = "Processing of these capability instances is specific to the Capability Code and MUST be described in the document introducing the new capability."
	)
	tree := t.TempDir()
	writeFixtureFiles(t, tree, map[string]string{
		"standards/rfc/full/rfc7606.txt": realRFCText(t, "rfc7606"),
		"standards/rfc/full/rfc5492.txt": realRFCText(t, "rfc5492"),
	})

	row7606 := evidenceRow(t, "RFC7606-8-1", "8", `not-applicable: "`+rfc7606Quote+`"; binds a document; ze is a BGP speaker and authors no BGP attribute specification`)
	row7606.RFC, row7606.Text, row7606.Level = "rfc7606", rfc7606Quote+" (§8)", levelMust
	if missing, lacks := newEvidenceReader(tree).gap(&row7606); lacks {
		t.Fatalf("valid RFC7606-8-1 document-author row refused: %s", missing)
	}

	row5492 := evidenceRow(t, "RFC5492-4-3", "4", `not-applicable: "`+rfc5492Quote+`"; binds the document; ze is a BGP speaker and authors no capability specification`)
	row5492.RFC, row5492.Text, row5492.Level = "rfc5492", rfc5492Quote+" (§4)", levelMust
	if missing, lacks := newEvidenceReader(tree).gap(&row5492); lacks {
		t.Fatalf("valid RFC5492-4-3 document-author row refused: %s", missing)
	}

	// Missing RFC source text.
	if missing, lacks := newEvidenceReader(t.TempDir()).gap(&row7606); !lacks || !strings.Contains(missing, "not in this repository") {
		t.Errorf("missing source answered (%q, %v), want missing-source refusal", missing, lacks)
	}

	// Wrong section.
	wrongSec := row7606
	wrongSec.Section = "7"
	if missing, lacks := newEvidenceReader(tree).gap(&wrongSec); !lacks || !strings.Contains(missing, "section 8") {
		t.Errorf("wrong section answered (%q, %v), want section mismatch refusal", missing, lacks)
	}

	// Incomplete sentence / dropped condition.
	incomplete := evidenceRow(t, "RFC7606-8-1", "8", `not-applicable: "A document that specifies a new BGP attribute MUST provide specifics"; binds a document; ze writes no spec`)
	incomplete.RFC, incomplete.Text, incomplete.Level = "rfc7606", rfc7606Quote+" (§8)", levelMust
	if missing, lacks := newEvidenceReader(tree).gap(&incomplete); !lacks || !strings.Contains(missing, "not a whole sentence") {
		t.Errorf("incomplete sentence answered (%q, %v), want whole-sentence refusal", missing, lacks)
	}

	// Borrowed obligation (different row text from the quoted sentence).
	borrowed := row5492
	borrowed.Text = "A BGP speaker MUST be prepared to receive an OPEN message that contains multiple Capabilities Optional Parameters (§4)"
	if missing, lacks := newEvidenceReader(tree).gap(&borrowed); !lacks || !strings.Contains(missing, "not the row's own obligation sentence") {
		t.Errorf("borrowed obligation answered (%q, %v), want own-obligation refusal", missing, lacks)
	}

	// Altered level (row at SHOULD quoting a MUST sentence).
	altered := row7606
	altered.Level = levelShould
	if missing, lacks := newEvidenceReader(tree).gap(&altered); !lacks || !strings.Contains(missing, "the row's level is SHOULD") {
		t.Errorf("altered level answered (%q, %v), want level mismatch refusal", missing, lacks)
	}

	// Generic actor refused at parse time.
	if _, err := parseAnnotation(`not-applicable: "`+rfc7606Quote+`"; binds a speaker; ze is not one`, "fixture", registerUpperCase); err == nil || !strings.Contains(err.Error(), "a word for any party") {
		t.Errorf("generic actor answered %v, want generic refusal", err)
	}

	// Role Ze fills refused by checkNotApplicableRoles.
	selfRow := "- [ ] [RFC9999-8-1] [MUST] " + rfc7606Quote + ` (§8) {not-applicable: "` + rfc7606Quote + `"; binds a document; ze fills this}`
	if _, err := ParseSummaryText(fixtureWithZeRoles(t, "document", selfRow), selftestStem, selftestSummaryRel, registerByNumber(selftestStem)); err == nil || !strings.Contains(err.Error(), "declares ze is 'document'") {
		t.Errorf("role ze fills answered %v, want Ze roles refusal", err)
	}
}
