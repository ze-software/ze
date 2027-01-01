package fixture

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/le/derived"
)

func init() {
	Register("ui/le-discovery-answers", uiDriver(leDiscoveryAnswers))
}

type uiLeDiscoveryAnswersCommandResult struct {
	stdout []byte
	stderr []byte
	code   int
	err    error
}

func temporaryLEFixtureWorkspace(prefix string) (string, string, error) {
	directory, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", "", err
	}
	return directory, filepath.Join(directory, "le"), nil
}

func leDiscoveryAnswers(ctx context.Context) error {
	here, _, err := temporaryLEFixtureWorkspace("le-discovery-answers-")
	if err != nil {
		return uiLeDiscoveryAnswersFailf("creating fixture directory: %v", err)
	}
	defer os.RemoveAll(here) //nolint:errcheck // fixture cleanup

	binary, err := nativeLEBinary()
	if err != nil {
		return uiLeDiscoveryAnswersFailf("%v", err)
	}
	wiringTree := filepath.Join(here, "wiring")
	changed, err := leDiscoveryWiringTree(ctx, wiringTree)
	if err != nil {
		return err
	}

	// Before it runs anything, le links tmp/.ze-jobs of a checkout to the job
	// registry of this machine. With a registry named in the environment it plants
	// no link, so each comparison below still covers the whole of tmp/, and no run
	// here touches the registry that the real jobs of this machine share.
	registry := filepath.Join(here, "job-registry")
	runLE := func(tree string, args ...string) uiLeDiscoveryAnswersCommandResult {
		if tree == "" {
			tree = wiringTree
		}
		return uiLeDiscoveryAnswersRunCommand(ctx, here, map[string]string{
			envRepoRoot:           tree,
			"ZE_JOB_REGISTRY_DIR": registry,
		}, binary, leArgv(args)...)
	}

	// Exercise each generator over authored source and documentation. Its
	// outputs begin absent, and a write must create every owned output, touch
	// no other file, and be byte-stable on the next write. The merged doc index
	// writer owns both directions of the documentation/source relationship.
	for _, tc := range []struct {
		command string
		verb    string
		outputs []string
		unit    string
	}{
		{command: "repo package-map", verb: actionUpdate, outputs: []string{"ai/PACKAGE-MAP.md"}, unit: "(3 packages)"},
		{command: cmdDocIndex, verb: actionUpdate, outputs: []string{"ai/DOCS-TO-CODE.md", "ai/CODE-TO-DOCS.md"}, unit: "(3 design docs)"},
	} {
		treeName := strings.ReplaceAll(tc.command, " ", "-") + "-command"
		tree := filepath.Join(here, treeName)
		if err := leDiscoveryTree(tree); err != nil {
			return uiLeDiscoveryAnswersFailf("creating %s: %v", treeName, err)
		}

		// Every writer of a derived artifact holds the checkout's lock file, and
		// creates it in a tree that has none (derived.WithLock). The lock is the
		// tool's own state under the ignored tmp/, so it and its directory are
		// left out of the comparison with the outputs.
		unjudged := append(slices.Clone(tc.outputs), derived.LockPath, path.Dir(derived.LockPath))
		before, err := treeManifest(tree, unjudged...)
		if err != nil {
			return uiLeDiscoveryAnswersFailf("recording %s tree before generation: %v", tc.command, err)
		}
		wrote := runLE(tree, tc.command, tc.verb)
		if wrote.code != 0 || wrote.err != nil {
			return uiLeDiscoveryAnswersFailf("le %s %s exited %d: %s%s", tc.command, tc.verb, wrote.code, wrote.stdout, wrote.stderr)
		}
		if !bytes.Contains(wrote.stdout, []byte(tc.unit)) {
			return uiLeDiscoveryAnswersFailf("le %s %s did not say what it wrote: %s", tc.command, tc.verb, wrote.stdout)
		}
		generated := make([][]byte, len(tc.outputs))
		for i, output := range tc.outputs {
			generated[i], err = os.ReadFile(filepath.Join(tree, filepath.FromSlash(output))) //nolint:gosec // the path is the fixture's own scratch file
			if err != nil {
				return uiLeDiscoveryAnswersFailf("reading generated %s: %v", output, err)
			}
			for _, path := range []string{"internal/documented", "pkg/registered", "cmd/undocumented"} {
				if !bytes.Contains(generated[i], []byte(path)) {
					return uiLeDiscoveryAnswersFailf("%s omits authored package %s", output, path)
				}
			}
			if tc.command == cmdDocIndex {
				for _, doc := range []string{"documented.md", "registered.md", "undocumented.md"} {
					if !bytes.Contains(generated[i], []byte("docs/architecture/"+doc)) {
						return uiLeDiscoveryAnswersFailf("%s omits authored document %s", output, doc)
					}
				}
			}
		}
		after, err := treeManifest(tree, unjudged...)
		if err != nil {
			return uiLeDiscoveryAnswersFailf("recording %s tree after generation: %v", tc.command, err)
		}
		if changed := manifestChanges(before, after); len(changed) != 0 {
			return uiLeDiscoveryAnswersFailf("le %s %s changed files other than %s: %s", tc.command, tc.verb,
				strings.Join(tc.outputs, ", "), strings.Join(changed, ", "))
		}

		// The package map has no `check` verb: it is derived and untracked, so
		// no stored copy exists for a verdict to disagree with (7629e90135,
		// 2026-09-11, internal/le/repo/packagemap/actions.go). What such a call
		// would assert -- that the bytes the write produced are the accepted
		// bytes -- is the byte-for-byte comparison of the second write below,
		// and it holds for both generators.
		wroteAgain := runLE(tree, tc.command, tc.verb)
		if wroteAgain.code != 0 || wroteAgain.err != nil {
			return uiLeDiscoveryAnswersFailf("second le %s %s exited %d: %s%s", tc.command, tc.verb, wroteAgain.code, wroteAgain.stdout, wroteAgain.stderr)
		}
		for i, output := range tc.outputs {
			repeated, err := os.ReadFile(filepath.Join(tree, filepath.FromSlash(output))) //nolint:gosec // the path is the fixture's own scratch file
			if err != nil {
				return uiLeDiscoveryAnswersFailf("reading repeated %s generation: %v", output, err)
			}
			if !bytes.Equal(generated[i], repeated) {
				return uiLeDiscoveryAnswersFailf("two le %s %s runs over one tree wrote different bytes to %s", tc.command, tc.verb, output)
			}
		}
	}

	// The router reads the entire unpushed range, not just git status. Its
	// owned history includes committed, staged, unstaged and untracked paths.
	// Running outside the tree also checks cwd-independent root selection.
	plainWiring := runLE("", "doc wiring", "dry-run")
	if plainWiring.code != 0 || plainWiring.err != nil {
		return uiLeDiscoveryAnswersFailf("doc-wiring dry-run exited %d: %s%s", plainWiring.code, plainWiring.stdout, plainWiring.stderr)
	}
	if len(plainWiring.stderr) != 0 {
		return uiLeDiscoveryAnswersFailf("the dry run wrote to stderr: %s", plainWiring.stderr)
	}

	wiringJSON := runLE("", "doc wiring", "dry-run", "|", renderJSON)
	if wiringJSON.code != 0 || wiringJSON.err != nil {
		return uiLeDiscoveryAnswersFailf("doc-wiring JSON dry-run exited %d: %s%s", wiringJSON.code, wiringJSON.stdout, wiringJSON.stderr)
	}
	var wiringFields map[string]json.RawMessage
	if err := json.Unmarshal(wiringJSON.stdout, &wiringFields); err != nil {
		return uiLeDiscoveryAnswersFailf("doc-wiring JSON is invalid: %v\n%s", err, wiringJSON.stdout)
	}
	for _, key := range []string{"actions", "advisory", "changed", fieldChecks, "declared-groups", fieldDryRun, fieldError, outcomeFailed, "failure-groups"} {
		if _, ok := wiringFields[key]; !ok {
			return uiLeDiscoveryAnswersFailf("the router answered no %q key: %v", key, uiLeDiscoveryAnswersSortedKeys(wiringFields))
		}
	}
	var routedChanged []string
	if err := json.Unmarshal(wiringFields["changed"], &routedChanged); err != nil {
		return uiLeDiscoveryAnswersFailf("the router's changed field is not a string list: %v", err)
	}
	if routedChanged == nil {
		routedChanged = []string{}
	}
	if changed == nil {
		changed = []string{}
	}
	if !reflect.DeepEqual(routedChanged, changed) {
		return uiLeDiscoveryAnswersFailf("doc-wiring discovered the wrong changed files\nowned range: %q\nrouter: %q", changed, routedChanged)
	}

	// Supplying the authored paths explicitly must produce the same ordered,
	// rendered route as automatic checkout discovery.
	if len(changed) != 0 {
		args := []string{checkDocWiring, "dry-run"}
		for _, name := range changed {
			args = append(args, "changed-file", name)
		}
		explicit := runLE("", args...)
		if explicit.code != plainWiring.code || explicit.err != nil || !bytes.Equal(explicit.stdout, plainWiring.stdout) || !bytes.Equal(explicit.stderr, plainWiring.stderr) {
			return uiLeDiscoveryAnswersFailf("doc-wiring automatic and explicit routes differ\nautomatic (exit %d):\n%s%sexplicit (exit %d):\n%s%s", plainWiring.code, plainWiring.stdout, plainWiring.stderr, explicit.code, explicit.stdout, explicit.stderr)
		}
	}

	wiringYAML := runLE("", "doc wiring", "dry-run", "|", "yaml")
	if wiringYAML.code != 0 || wiringYAML.err != nil {
		return uiLeDiscoveryAnswersFailf("le doc wiring dry-run | yaml was refused: %s%s", wiringYAML.stdout, wiringYAML.stderr)
	}

	// The map is derived; render its native write answer over an owned tree.
	answerTree := filepath.Join(here, "package-map-answers")
	if err := leDiscoveryTree(answerTree); err != nil {
		return uiLeDiscoveryAnswersFailf("creating package-map-answers: %v", err)
	}
	verdict := runLE(answerTree, "repo package-map", actionUpdate)
	if verdict.code != 0 || verdict.err != nil {
		return uiLeDiscoveryAnswersFailf("repo package-map update exited %d: %s%s", verdict.code, verdict.stdout, verdict.stderr)
	}
	if len(verdict.stderr) != 0 {
		return uiLeDiscoveryAnswersFailf("repo package-map update wrote its verdict to stderr: %s", verdict.stderr)
	}
	if len(verdict.stdout) == 0 {
		return uiLeDiscoveryAnswersFailf("repo package-map update returned an empty verdict")
	}

	// One discovery payload supports all three row renderings.
	report := runLE(answerTree, "repo package-map", actionUpdate, "|", renderJSON)
	if report.code != 0 || report.err != nil {
		return uiLeDiscoveryAnswersFailf("repo package-map JSON update exited %d: %s%s", report.code, report.stdout, report.stderr)
	}
	if len(report.stderr) != 0 {
		return uiLeDiscoveryAnswersFailf("repo package-map JSON update wrote to stderr: %s", report.stderr)
	}
	var pageFields map[string]json.RawMessage
	if err := json.Unmarshal(report.stdout, &pageFields); err != nil {
		return uiLeDiscoveryAnswersFailf("repo package-map JSON is invalid: %v\n%s", err, report.stdout)
	}
	for _, key := range []string{fieldFile, fieldPackages, "todo", fieldWritten} {
		if _, ok := pageFields[key]; !ok {
			return uiLeDiscoveryAnswersFailf("the generator answered no %q key: %v", key, uiLeDiscoveryAnswersSortedKeys(pageFields))
		}
	}
	if _, ok := pageFields[statusStale]; ok {
		return uiLeDiscoveryAnswersFailf("the payload still carries a %q key, which nothing can now set", statusStale)
	}
	var packages []struct {
		Path           string `json:"path"`
		Responsibility string `json:"responsibility"`
	}
	if err := json.Unmarshal(pageFields["packages"], &packages); err != nil {
		return uiLeDiscoveryAnswersFailf("the packages field is invalid: %v", err)
	}
	wantPackages := map[string]string{
		"internal/documented": "owns the documented source",
		"pkg/registered":      "owns the registered source",
		"cmd/undocumented":    "TODO",
	}
	if len(packages) != len(wantPackages) {
		return uiLeDiscoveryAnswersFailf("the map describes %d packages, want the three authored packages", len(packages))
	}
	for _, row := range packages {
		want, ok := wantPackages[row.Path]
		if !ok || row.Responsibility != want {
			return uiLeDiscoveryAnswersFailf("unexpected package record: %#v; remaining expected records: %#v", row, wantPackages)
		}
		delete(wantPackages, row.Path)
	}
	var todo int
	if err := json.Unmarshal(pageFields["todo"], &todo); err != nil {
		return uiLeDiscoveryAnswersFailf("the todo field is not an integer: %v", err)
	}
	if todo != 1 {
		return uiLeDiscoveryAnswersFailf("the map reports %d undocumented packages, want the one authored omission", todo)
	}
	var written bool
	if err := json.Unmarshal(pageFields["written"], &written); err != nil {
		return uiLeDiscoveryAnswersFailf("the written field is not boolean: %v", err)
	}
	if !written {
		return uiLeDiscoveryAnswersFailf("update reported no write")
	}

	counted := runLE(answerTree, "repo package-map", actionUpdate, "|", "count")
	if counted.code != 0 || counted.err != nil || len(counted.stderr) != 0 || strings.TrimSpace(string(counted.stdout)) != fmt.Sprint(len(packages)) {
		return uiLeDiscoveryAnswersFailf("le repo package-map update | count answered %q for %d packages", counted.stdout, len(packages))
	}
	for _, operator := range []string{renderYAML, renderTable} {
		rendered := runLE(answerTree, "repo package-map", actionUpdate, "|", operator)
		if rendered.code != 0 || rendered.err != nil || len(rendered.stderr) != 0 {
			return uiLeDiscoveryAnswersFailf("le repo package-map update | %s was refused: %s", operator, rendered.stderr)
		}
		for _, row := range packages {
			if !bytes.Contains(rendered.stdout, []byte(row.Path)) || !bytes.Contains(rendered.stdout, []byte(row.Responsibility)) {
				return uiLeDiscoveryAnswersFailf("le repo package-map update | %s omits authored record %#v:\n%s", operator, row, rendered.stdout)
			}
		}
	}

	// Area listing and parser refusals retain their distinct exit boundaries.
	listing := runLE("", "repo package-map")
	if listing.code != 0 || listing.err != nil {
		return uiLeDiscoveryAnswersFailf("le repo package-map exited %d: %s%s", listing.code, listing.stdout, listing.stderr)
	}
	for _, word := range []string{actionUpdate, wordWrites} {
		if !bytes.Contains(listing.stdout, []byte(word)) {
			return uiLeDiscoveryAnswersFailf("the listing does not carry %q:\n%s", word, listing.stdout)
		}
	}
	if bytes.Contains(listing.stdout, []byte("package-map "+actionCheck)) {
		return uiLeDiscoveryAnswersFailf("the listing still offers a check verb:\n%s", listing.stdout)
	}
	if got := runLE("", "repo package-map", "nonesuch").code; got != 2 {
		return uiLeDiscoveryAnswersFailf("an unknown repo package-map action answered %d, want 2", got)
	}
	if got := runLE("", cmdDocIndex, "nonesuch").code; got != 2 {
		return uiLeDiscoveryAnswersFailf("an unknown doc index action answered %d, want 2", got)
	}
	// Both are GRAMMAR refusals, and leaction answers 2 for every one of them:
	// the parse failure is reported and returned as 2 by Area.Answer, pinned by
	// its own test (internal/le/le/action/leaction_test.go). 1 is what a gate
	// that ran and failed answers, which is the fact these two must not be
	// confused with.
	if got := runLE("", "doc wiring", "somefile.go").code; got != 2 {
		return uiLeDiscoveryAnswersFailf("a bare value was accepted with exit %d", got)
	}
	if got := runLE("", "doc wiring", "changed-file").code; got != 2 {
		return uiLeDiscoveryAnswersFailf("a keyword with nothing after it was accepted with exit %d", got)
	}

	// A controlled drifted tree proves the repair. The map used to be compared
	// against its committed copy and the verdict was an exit code; it is now
	// DERIVED, so what a reader gets is the rewrite, and the assertion is that
	// the rewritten file describes the tree that produced it.
	staleTree := filepath.Join(here, "stale")
	if err := os.RemoveAll(staleTree); err != nil {
		return uiLeDiscoveryAnswersFailf("clearing stale tree: %v", err)
	}
	files := map[string]string{
		fileGoMod:                      "module example.com/stale\n",
		fileFeatureGates:               contentCoreFeatureGate,
		"internal/core/thing/thing.go": "// Package thing does a thing.\npackage thing\n",
		"ai/PACKAGE-MAP.md":            "stale\n",
	}
	for name, body := range files {
		full := filepath.Join(staleTree, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			return uiLeDiscoveryAnswersFailf("creating %s: %v", name, err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			return uiLeDiscoveryAnswersFailf("writing %s: %v", name, err)
		}
	}

	updated := runLE(staleTree, "repo package-map", actionUpdate)
	if updated.code != 0 || updated.err != nil {
		return uiLeDiscoveryAnswersFailf("update did not repair the drifted index: %s%s", updated.stdout, updated.stderr)
	}
	repaired, err := os.ReadFile(filepath.Join(staleTree, filepath.FromSlash("ai/PACKAGE-MAP.md"))) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return uiLeDiscoveryAnswersFailf("reading the repaired index: %v", err)
	}
	if !strings.Contains(string(repaired), "internal/core/thing") {
		return uiLeDiscoveryAnswersFailf("the repaired index does not describe the tree it was built from:\n%s", repaired)
	}
	for _, operator := range []string{renderJSON, renderYAML, renderTable, pipeCount} {
		rendered := runLE(staleTree, "repo package-map", actionUpdate, "|", operator)
		if rendered.code != 0 || rendered.err != nil {
			return uiLeDiscoveryAnswersFailf("le repo package-map update | %s over a current tree exited %d: %s%s", operator, rendered.code, rendered.stdout, rendered.stderr)
		}
	}

	fmt.Println("PASS: le generates the discovery indexes byte for byte and routes the same gates")
	return nil
}

func uiLeDiscoveryAnswersRunCommand(ctx context.Context, cwd string, overrides map[string]string, name string, args ...string) uiLeDiscoveryAnswersCommandResult {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // the fixture chooses the program and its arguments
	cmd.Dir = cwd
	cmd.Env = uiLeDiscoveryAnswersMergedEnvironment(overrides)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			code = exitErr.ExitCode()
		} else {
			code = -1
		}
	}
	return uiLeDiscoveryAnswersCommandResult{stdout: stdout.Bytes(), stderr: stderr.Bytes(), code: code, err: err}
}

func uiLeDiscoveryAnswersMergedEnvironment(overrides map[string]string) []string {
	base := make([]string, 0, len(os.Environ()))
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			base = append(base, entry)
		}
	}
	base = childEnvironment(base, map[string]string{
		envGitConfigGlobal: os.DevNull,
		envGitConfigSystem: "1",
		envGitAuthorName:   gitFixtureName,
		envGitAuthorEmail:  gitFixtureEmail,
		envGitCommitName:   gitFixtureName,
		envGitCommitEmail:  gitFixtureEmail,
	})
	return childEnvironment(base, overrides)
}

func exportHEAD(ctx context.Context, repo, dest string) error {
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	if err := os.MkdirAll(dest, 0o750); err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, "git", "archive", "--format=tar", "HEAD")
	cmd.Dir = repo
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	unpackErr := extractTar(stdout, dest)
	if unpackErr != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if unpackErr != nil {
		return unpackErr
	}
	if waitErr != nil {
		return fmt.Errorf("git archive failed: %w: %s", waitErr, stderr.Bytes())
	}
	return nil
}

func extractTar(r io.Reader, dest string) error {
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(hdr.Name)
		if name == "." || strings.HasPrefix(name, "../") || path.IsAbs(name) {
			return fmt.Errorf("unsafe archive path %q", hdr.Name)
		}
		full, err := containedPath(dest, filepath.FromSlash(name))
		if err != nil {
			return err
		}
		mode := fs.FileMode(hdr.Mode) & fs.ModePerm

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(full, mode); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
				return err
			}
			f, err := os.OpenFile(full, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode) //nolint:gosec // the path is the fixture's own scratch file
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(f, tr) //nolint:gosec // the archive is the fixture's own git export
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		case tar.TypeSymlink:
			if filepath.IsAbs(hdr.Linkname) {
				return fmt.Errorf("unsafe absolute symlink %q", hdr.Linkname)
			}
			if _, err := containedPath(dest, filepath.Join(filepath.Dir(name), filepath.FromSlash(hdr.Linkname))); err != nil {
				return fmt.Errorf("unsafe symlink %q: %w", hdr.Name, err)
			}
			if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
				return err
			}
			if err := os.Symlink(filepath.FromSlash(hdr.Linkname), full); err != nil {
				return err
			}
		case tar.TypeLink:
			target, err := containedPath(dest, filepath.FromSlash(path.Clean(hdr.Linkname)))
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
				return err
			}
			if err := os.Link(target, full); err != nil {
				return err
			}
		case tar.TypeXHeader, tar.TypeXGlobalHeader:
			continue
		default:
			return fmt.Errorf("unsupported archive entry %q of type %d", hdr.Name, hdr.Typeflag)
		}
	}
}

func containedPath(root, name string) (string, error) {
	full := filepath.Clean(filepath.Join(root, name))
	rel, err := filepath.Rel(root, full)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes %q", name, root)
	}
	return full, nil
}

// treeManifest describes every entry under root by its path: the mode, and the
// content digest or link target. An excluded name is left out alone: what a
// directory of that name holds is still described.
func treeManifest(root string, excluded ...string) (map[string]string, error) {
	skipped := make(map[string]bool, len(excluded))
	for _, name := range excluded {
		skipped[filepath.ToSlash(filepath.Clean(filepath.FromSlash(name)))] = true
	}
	manifest := make(map[string]string)
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if skipped[rel] {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		described := info.Mode().String()
		if info.Mode()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(name)
			if err != nil {
				return err
			}
			manifest[rel] = described + " " + target
			return nil
		}
		if info.Mode().IsRegular() {
			body, err := os.ReadFile(name) //nolint:gosec // the path is the fixture's own scratch file
			if err != nil {
				return err
			}
			digest := sha256.Sum256(body)
			described += " " + hex.EncodeToString(digest[:])
		}
		manifest[rel] = described
		return nil
	})
	if err != nil {
		return nil, err
	}
	return manifest, nil
}

// manifestChanges answers each path before and after describe differently,
// sorted, with what happened to it.
func manifestChanges(before, after map[string]string) []string {
	var changes []string
	for name, described := range after {
		was, existed := before[name]
		if !existed {
			changes = append(changes, name+" (added)")
			continue
		}
		if was != described {
			changes = append(changes, name+" (changed)")
		}
	}
	for name := range before {
		if _, kept := after[name]; !kept {
			changes = append(changes, name+" (removed)")
		}
	}
	slices.Sort(changes)
	return changes
}

func leDiscoveryTree(root string) error {
	// Cover each indexed root and each responsibility source without using
	// repository-size thresholds as a proxy for meaningful output.
	if err := leDiscoveryWriteFiles(root, map[string]string{
		fileGoMod:                           "module example.com/discovery\n",
		fileFeatureGates:                    contentCoreFeatureGate,
		"ai/.keep":                          "",
		"internal/documented/source.go":     "// Design: docs/architecture/documented.md -- source documentation\n// Package documented owns the documented source.\npackage documented\n\nfunc Run() {}\n",
		"pkg/registered/register.go":        "// Design: docs/architecture/registered.md -- registration description\npackage registered\n\nvar registration = struct { Description string }{Description: \"owns the registered source\"}\n\nfunc Run() {}\n",
		"cmd/undocumented/main.go":          "// Design: docs/architecture/undocumented.md -- missing responsibility\npackage main\n\nfunc Run() {}\n",
		"docs/architecture/documented.md":   "# Documented\n\n<!-- source: internal/documented/source.go -- Run -->\n",
		"docs/architecture/registered.md":   "# Registered\n\n<!-- source: pkg/registered/register.go -- Run -->\n",
		"docs/architecture/undocumented.md": "# Undocumented\n\n<!-- source: cmd/undocumented/main.go -- Run -->\n",
	}); err != nil {
		return err
	}
	// le activates this tree's patched GOROOT at startup, so a tree without
	// the patch set gains cache/stdpatch on every run and no generator could
	// prove it touched nothing but its own outputs.
	return leFixtureStdpatch(root)
}

func leDiscoveryWriteFiles(root string, files map[string]string) error {
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return fmt.Errorf("create %s: %w", name, err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			return fmt.Errorf("write %s: %w", name, err)
		}
	}
	return nil
}

func leDiscoveryWiringTree(ctx context.Context, root string) ([]string, error) {
	const (
		committedDoc = "docs/committed.md"
		stagedDoc    = "docs/staged.md"
		changedGo    = "internal/sample/changed.go"
	)
	if err := leDiscoveryWriteFiles(root, map[string]string{
		fileGoMod:    "module example.com/wiring\n",
		committedDoc: "# Before\n",
		stagedDoc:    "# Before\n",
		changedGo:    "package sample\n",
	}); err != nil {
		return nil, err
	}
	git := func(args ...string) error {
		result := uiLeDiscoveryAnswersRunCommand(ctx, root, nil, "git", args...)
		if result.err != nil {
			return fmt.Errorf("prepare discovery Git %v: %w (exit %d)\n%s%s", args, result.err, result.code, result.stdout, result.stderr)
		}
		return nil
	}
	// The baseline is published the way a clone lays it out: the remote
	// branch, and refs/remotes/origin/HEAD naming it. The change set anchors
	// on @{u} or on origin/HEAD (repochanged.ResolveAnchor), never on
	// origin/main by name, so without origin/HEAD le refuses the checkout.
	const originMain = "refs/remotes/origin/main"
	for _, args := range [][]string{
		{argInit, "-q"},
		{argAdd, "-A"},
		{"-c", "core.hooksPath=" + os.DevNull, "-c", gitCommitNoSign, argCommit, "-qm", "baseline"},
		{"update-ref", originMain, "HEAD"},
		{"symbolic-ref", "refs/remotes/origin/HEAD", originMain},
	} {
		if err := git(args...); err != nil {
			return nil, err
		}
	}
	if err := leDiscoveryWriteFiles(root, map[string]string{committedDoc: "# Unpushed change\n"}); err != nil {
		return nil, err
	}
	if err := git(argAdd, committedDoc); err != nil {
		return nil, err
	}
	if err := git("-c", "core.hooksPath="+os.DevNull, "-c", gitCommitNoSign, argCommit, "-qm", "unpushed change"); err != nil {
		return nil, err
	}
	if err := leDiscoveryWriteFiles(root, map[string]string{
		stagedDoc:           "# Staged change\n",
		"docs/untracked.md": "# Untracked change\n",
		changedGo:           "// Design: docs/committed.md -- changed source\npackage sample\n",
	}); err != nil {
		return nil, err
	}
	if err := git(argAdd, stagedDoc); err != nil {
		return nil, err
	}
	return []string{committedDoc, stagedDoc, "docs/untracked.md", changedGo}, nil
}

func uiLeDiscoveryAnswersSortedKeys(values map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func uiLeDiscoveryAnswersFailf(format string, args ...any) error {
	return errors.New("FAIL: " + fmt.Sprintf(format, args...))
}
