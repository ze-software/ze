// Design: docs/contributing/spec-workflow.md -- names a spec cites that are no producer
// VALIDATES: a spec naming a directory that resolves outside the checkout (the
// `cache/go-cache` symlink) passes the design gate, while a source file or a
// missing path reached through the same symlink stays refused; the
// daemon-path refusal names each path it judged, as written, with both fixes;
// and agent harness directories (`.claude`, `.agents`) are exempt from
// daemon-path proof even when `.claude/worktrees/` holds Go files, while real
// daemon directories still owe a `test/` functional test.
// PREVENTS: every edit of a spec whose evidence prose names `cache/go-cache`
// being refused, a daemon-path refusal that does not say which name drew it,
// and `.claude` or `.agents` being misclassified as daemon code by walking
// into linked worktrees.
package hookruntime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const resolutionHeader = "# Spec: probe\n\n| Field | Value |\n|-------|-------|\n| Status | design |\n\n"

// resolutionFixture is a checkout whose `cache` entry is a symlink to a
// directory outside it that holds `go-cache/` and `escaped.go`, and in which
// evidenceProbeB is read in this context.
func resolutionFixture(t *testing.T) string {
	t.Helper()
	root, outside := gitFixture(t), t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "go-cache"), 0o750); err != nil {
		t.Fatal(err)
	}
	writeHookFixture(t, outside, "escaped.go", "package outside\n")
	if err := os.Symlink(outside, filepath.Join(root, "cache")); err != nil {
		t.Fatal(err)
	}
	writeHookFixture(t, root, evidenceProbeB, "package other\n")
	recordObservedRead(t, root, filepath.Join(root, evidenceProbeB), "package other\n", 1, 2, 2)
	return root
}

// TestDesignEvidenceSkipsDirectoryOutsideCheckout checks that a directory a
// spec names is no producer wherever it resolves, and that a source file or a
// missing path reached through the same symlink keeps the confinement refusal.
//
// MUTATION: (internal/le/hookruntime/designevidence.go, "\t\t\t\t\tcontinue\n\t\t\t\t}\n\t\t\t\tif !sourceKind(path)", "\t\t\t\t\treturn nil, err\n\t\t\t\t}\n\t\t\t\tif !sourceKind(path)")
// turns the directory row red: the outside directory refuses the edit again.
// MUTATION: (internal/le/hookruntime/designevidence.go, "\t\t\t\t\tif !directory {", "\t\t\t\t\tif false {")
// turns the file row red: a file outside the checkout is skipped like a directory.
// MUTATION: (internal/le/hookruntime/designevidence.go, "return nil, fmt.Errorf(\"%s: resolve producer: %w\", named, errors.Join(err, statErr))", "continue")
// turns the missing row red: a missing path outside is skipped when stat cannot find it.
func TestDesignEvidenceSkipsDirectoryOutsideCheckout(t *testing.T) {
	root := resolutionFixture(t)
	observedDesignGate(t, root, "## Current Behavior\nRan with an empty `cache/go-cache`.\n", 0)
	for _, named := range []string{"cache/escaped.go", "cache/missing.go"} {
		t.Run(named, func(t *testing.T) {
			message := observedDesignGate(t, root, "## Current Behavior\n`"+named+"`\n", 2)
			if !strings.Contains(message, named+": resolve producer") || !strings.Contains(message, "resolves outside this checkout") {
				t.Fatalf("%s outside the checkout is not refused for confinement: %s", named, message)
			}
		})
	}
}

// TestDaemonProofRefusalNamesEachJudgedPath checks that the refusal names every
// changed path judged as daemon code, as the spec wrote it, a shorthand among
// them, and gives both fixes; and that an exempt path is not named.
//
// MUTATION: (internal/le/hookruntime/specproof.go, "daemon = append(daemon, named)", "daemon = append(daemon, path)")
// turns it red: the canonical internal/component/bgp/reactor/peer.go replaces
// the alias/reactor/peer.go the spec wrote.
// MUTATION: (internal/le/hookruntime/specproof.go, "strings.Join(daemon, \", \")", "\"\"")
// turns it red: the refusal no longer names the paths it judged.
func TestDaemonProofRefusalNamesEachJudgedPath(t *testing.T) {
	root := t.TempDir()
	// alias/ is an in-checkout symlink, so alias/reactor/peer.go is written
	// differently from its canonical identity internal/component/bgp/reactor/peer.go.
	if err := os.MkdirAll(filepath.Join(root, "internal", "component", "bgp"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("internal", "component", "bgp"), filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	problem := daemonProofProblem(root, resolutionHeader+
		"## Files to Create\n`./bgp/run.go`, `alias/reactor/peer.go` and `internal/le/probe/tool.go`\n") // <!-- doc-links: ignore (intentionally nonexistent planned tooling file tests the daemon-proof exemption) -->
	for _, want := range []string{
		"Daemon-path changes must reference a functional test file under test/",
		"Judged as daemon code, from the checkout root: bgp/run.go, alias/reactor/peer.go.",
		"add the real entry-point proof",
		"write that file's full path from the repository root",
	} {
		if !strings.Contains(problem, want) {
			t.Fatalf("refusal lacks %q: %s", want, problem)
		}
	}
	if strings.Contains(problem, "internal/le/probe/tool.go") {
		t.Fatalf("refusal names an exempt path: %s", problem)
	}
}

// TestDaemonProofExemptsWebsiteAndBrowserLab checks that declaring the public
// website's sources (`website/assets/js`) or the browser router lab
// (`third_party/unkernel`) owes no functional test, though both hold .js and
// .sh files the gate counts as source, while a third_party tree the appliance
// uses (`third_party/moby-seccomp-profile`) is still judged as daemon code.
//
// MUTATION: (internal/le/hookruntime/specproof.go, "if strings.HasPrefix(path, \"website/\") {", "if false {")
// turns website-js red: holdsDaemonCode walks into `website/assets/js/lab.js`.
// MUTATION: (internal/le/hookruntime/specproof.go, "if strings.HasPrefix(path, \"third_party/unkernel/\") {", "if false {")
// turns browser-lab red: holdsDaemonCode walks into `third_party/unkernel/build.sh`.
// MUTATION: (internal/le/hookruntime/specproof.go, "if strings.HasPrefix(path, \"third_party/unkernel/\") {", "if strings.HasPrefix(path, \"third_party/\") {")
// turns other-third-party red: every vendored tree escapes the gate.
func TestDaemonProofExemptsWebsiteAndBrowserLab(t *testing.T) {
	root := t.TempDir()
	writeHookFixture(t, root, "website/assets/js/lab.js", "export {}\n")
	writeHookFixture(t, root, "third_party/unkernel/build.sh", "#!/bin/sh\n")
	writeHookFixture(t, root, "third_party/moby-seccomp-profile/gen.sh", "#!/bin/sh\n")

	declare := func(dir string) string {
		return resolutionHeader + "## Subsystems changed\n\n- `" + dir + "` -- the lab changes\n"
	}
	cases := []struct {
		name    string
		spec    string
		refused string
	}{
		{name: "website-js", spec: declare("website/assets/js")},
		{name: "browser-lab", spec: declare("third_party/unkernel")},
		{
			name:    "other-third-party",
			spec:    declare("third_party/moby-seccomp-profile"),
			refused: "Judged as daemon code, from the checkout root: third_party/moby-seccomp-profile.",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			problem := daemonProofProblem(root, test.spec)
			if test.refused == "" {
				if problem != "" {
					t.Fatalf("refused a spec that owes no proof: %s", problem)
				}
				return
			}
			if !strings.Contains(problem, test.refused) {
				t.Fatalf("refusal lacks %q: %q", test.refused, problem)
			}
		})
	}
}

// TestDaemonProofExemptsAgentHarnessDirectories checks that declaring `.claude`
// (even when `.claude/worktrees/x/foo.go` exists inside it) and `.agents` in
// `## Subsystems changed` is not misclassified as daemon code, while a real
// daemon directory such as `internal/component/bgp` still owes a `test/*.ci`
// functional test.
//
// MUTATION: (internal/le/hookruntime/specproof.go, "if strings.HasPrefix(path, \".claude/\") {", "if false {")
// turns claude-and-agents and claude-with-worktree red: holdsDaemonCode walks
// into `.claude/worktrees/x/foo.go` and classifies `.claude` as daemon code.
// MUTATION: (internal/le/hookruntime/specproof.go, "if strings.HasPrefix(path, \".agents/\") {", "if false {")
// turns claude-and-agents and agents-only red: holdsDaemonCode walks into
// `.agents/skills/probe.go` and classifies `.agents` as daemon code.
func TestDaemonProofExemptsAgentHarnessDirectories(t *testing.T) {
	root := t.TempDir()
	writeHookFixture(t, root, ".claude/worktrees/x/foo.go", "package x\n")
	writeHookFixture(t, root, ".agents/skills/probe.go", "package probe\n")
	writeHookFixture(t, root, "internal/component/bgp/peer.go", "package bgp\n")
	writeHookFixture(t, root, "test/bgp/peer.ci", "# bgp\n")

	cases := []struct {
		name    string
		spec    string
		refused string
	}{
		{
			name: "claude-and-agents",
			spec: resolutionHeader + "## Subsystems changed\n\n- `.claude` -- hook config\n- `.agents` -- skill definitions\n",
		},
		{
			name: "claude-with-worktree",
			spec: resolutionHeader + "## Subsystems changed\n\n- `.claude` -- hook config\n",
		},
		{
			name: "agents-only",
			spec: resolutionHeader + "## Subsystems changed\n\n- `.agents` -- skill definitions\n",
		},
		{
			name:    "daemon-without-functional-test",
			spec:    resolutionHeader + "## Subsystems changed\n\n- `internal/component/bgp` -- BGP peer handling\n",
			refused: "Judged as daemon code, from the checkout root: internal/component/bgp.",
		},
		{
			name: "daemon-with-functional-test",
			spec: resolutionHeader + "## Subsystems changed\n\n- `internal/component/bgp` -- BGP peer handling\n\n## Wiring Test\n\n`test/bgp/peer.ci`\n", // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			problem := daemonProofProblem(root, test.spec)
			if test.refused == "" {
				if problem != "" {
					t.Fatalf("unexpected daemon-path refusal: %s", problem)
				}
				return
			}
			if !strings.Contains(problem, "Daemon-path changes must reference a functional test file under test/") {
				t.Fatalf("daemon directory without functional test was not refused: %q", problem)
			}
			if !strings.Contains(problem, test.refused) {
				t.Fatalf("refusal lacks %q: %s", test.refused, problem)
			}
		})
	}
}
