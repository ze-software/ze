// Design: docs/contributing/spec-workflow.md -- daemon changes name real entry-point proof
// Related: lifecycle.go -- validateSpecText consumes this judgment
package hookruntime

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	archtier "github.com/ze-software/ze/internal/le/arch/tier"
	speccitation "github.com/ze-software/ze/internal/le/spec/citation"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// specStatusSkeleton is the status of a spec that holds an idea not yet
// designed, which the spec gates judge more lightly than a design.
const specStatusSkeleton = "skeleton"

// testdataDir is the directory name the go tool skips when it lists
// packages, the one Go reserves for test fixtures.
const testdataDir = "testdata"

// daemonProofProblem distinguishes the changed runtime population from tooling
// and test-only edits. The proof may use any native functional test format.
// The change is what the spec declares: the directories under its Subsystems
// changed (declaredDaemonDirs), and the files an older spec names under Files
// to Modify and Files to Create.
func daemonProofProblem(root, text string) string {
	status, err := specstatus.MetadataStatus(text)
	if err != nil {
		return "Spec metadata: " + err.Error()
	}
	if status == specStatusSkeleton {
		return ""
	}
	daemon, problem := declaredDaemonDirs(root, text)
	if problem != "" {
		return problem
	}
	changed := markdownSection(text, legacyFilesHeading) + "\n" + markdownSection(text, "## Files to Create")
	for _, named := range specRepoPaths(root, changed) {
		// A name under a regular file cannot exist, so it is classified by its
		// spelling (checkoutRelativeBelowFile); a functional test below keeps
		// the strict resolution, because a name that cannot exist proves nothing.
		path, err := checkoutRelativeBelowFile(context{root: root, path: named})
		if err != nil {
			return "Daemon-path proof cannot resolve changed source " + named + ": " + err.Error()
		}
		if daemonProofExempt(path) {
			continue
		}
		if !sourceKind(path) {
			continue
		}
		// Unknown source roots, including planned new files, owe proof.
		// Inspect every named path before granting any exemption or proof.
		daemon = append(daemon, named)
	}
	if len(daemon) == 0 {
		return ""
	}
	functional := false
	for _, named := range specRepoPaths(root, text) {
		// Other kinds cannot provide this proof. Selecting candidates here
		// does not grant permission to a raw test/ prefix or an alias.
		if !functionalTestFormat(named) {
			continue
		}
		path, err := checkoutRelative(context{root: root, path: named})
		if err != nil {
			return "Daemon-path proof cannot resolve functional test " + named + ": " + err.Error()
		}
		if !strings.HasPrefix(path, "test/") {
			continue
		}
		if functionalTestFormat(path) {
			functional = true
		}
	}
	if functional {
		return ""
	}
	return daemonProofRefusal(daemon)
}

// declaredDaemonDirs answers the directories under `## Subsystems changed`
// that hold daemon code, as the spec wrote them, or the refusal naming one it
// could not judge. A spec in the new form names no file, so without this the
// file loop of daemonProofProblem sees nothing and every such spec would pass
// the proof gate unjudged.
func declaredDaemonDirs(root, text string) ([]string, string) {
	var daemon []string
	for _, named := range speccitation.SpecSubsystemDirs(text) {
		path, err := checkoutRelativeBelowFile(context{root: root, path: named})
		if err != nil {
			return nil, "Daemon-path proof cannot resolve declared subsystem " + named + ": " + err.Error()
		}
		holds, err := holdsDaemonCode(root, path)
		if err != nil {
			return nil, "Daemon-path proof cannot read declared subsystem " + named + ": " + err.Error()
		}
		if holds {
			daemon = append(daemon, named)
		}
	}
	return daemon, ""
}

// holdsDaemonCode reports whether the checkout-relative path a spec declares
// holds daemon code. A directory has no extension, so sourceKind cannot judge
// it: an exempt directory holds none, a directory that does not exist yet is a
// planned package and owes proof as a planned file does, and an existing one
// holds daemon code when any source file under it lies outside the exempt
// population. The walk stops at the first such file and skips exempt subtrees,
// so a declared `internal` is judged by its first daemon file and a declared
// `docs/guide` by finding none. A path that names a file is judged as a file.
func holdsDaemonCode(root, path string) (bool, error) {
	if daemonProofExempt(path + "/") {
		return false, nil
	}
	start := filepath.Join(root, filepath.FromSlash(path))
	info, err := os.Stat(start)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return sourceKind(path), nil
	}
	found := false
	err = filepath.WalkDir(start, func(walked string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, relErr := filepath.Rel(root, walked)
		if relErr != nil {
			return relErr
		}
		relative = filepath.ToSlash(relative)
		if entry.IsDir() {
			if daemonProofExempt(relative + "/") {
				return filepath.SkipDir
			}
			return nil
		}
		if daemonProofExempt(relative) {
			return nil
		}
		if !sourceKind(relative) {
			return nil
		}
		found = true
		return filepath.SkipAll
	})
	return found, err
}

// daemonProofRefusal names each changed path the proof gate judged as daemon
// code, as the spec wrote it, so the author sees which name drew the refusal.
// A name is judged from the checkout root and never resolved as shorthand, so
// the message gives both ways out: the functional test the daemon change owes,
// or the full path of a file that is not daemon code.
func daemonProofRefusal(daemon []string) string {
	return "Daemon-path changes must reference a functional test file under test/ (.ci, .et or .wb). " +
		"Judged as daemon code, from the checkout root: " + strings.Join(daemon, ", ") + ". " +
		"Why: a helper-only unit test does not prove the daemon path. " +
		"Fix: add the real entry-point proof (a test/ .ci, .et or .wb file) to the test plan; " +
		"or, where a name is shorthand for a file outside the daemon (bgp/run.go for internal/le/interoplab/bgp/run.go), " +
		"write that file's full path from the repository root; " +
		"or, where a declared subsystem is wider than the change, declare the narrower directory that holds it"
}

// functionalTestFormat selects native proof kinds, without granting that a raw
// path belongs to test/. Only the canonical identity can grant that proof.
func functionalTestFormat(path string) bool {
	switch filepath.Ext(path) {
	case ".ci", ".et", ".wb":
		return true
	default:
		return false
	}
}

// daemonProofExempt uses the architecture gate's explicit nonproduction
// population alongside tooling, test, and agent harness directories (.claude/,
// .agents/), the public website's sources (website/) and the browser router
// lab's emulator and image build (third_party/unkernel/), none of which ship
// in the daemon. Other third_party/ trees stay judged: some feed the daemon
// or the appliance (the seccomp profile, the VPP patches). Callers MUST pass
// a canonical checkout-relative identity, resolved with checkoutRelative
// before asking for any exemption.
func daemonProofExempt(path string) bool {
	if strings.HasSuffix(path, "_test.go") {
		return true
	}
	if strings.HasPrefix(path, "internal/le/") {
		return true
	}
	if strings.HasPrefix(path, "website/") {
		return true
	}
	if strings.HasPrefix(path, "third_party/unkernel/") {
		return true
	}
	if strings.HasPrefix(path, "test/") {
		return true
	}
	if strings.HasPrefix(path, ".claude/") {
		return true
	}
	if strings.HasPrefix(path, ".agents/") {
		return true
	}
	for _, prefix := range archtier.DisableableNonProdPrefixes[:] {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	for segment := range strings.SplitSeq(path, "/") {
		if segment == testdataDir {
			return true
		}
	}
	return false
}
