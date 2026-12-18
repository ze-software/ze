// Design: docs/architecture/core-design.md -- the rfc area, as one command
// Related: check.go -- the centralized check driver that treats compilation as evidence admissibility
//
// check_compile.go type-checks every Go package that carries an RFC tag. A tag
// in a package the compiler rejects is not evidence because no test can run.
package rfc

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

const quotedCompilerMessages = 5

// vetTimeout bounds the vet of every tagged package. Vet compiles what those
// packages import before it type-checks them, so an empty build cache makes it
// a compile of much of the module. One core of a 4-core runner did not finish
// that in this time (verify run 50361754971), so the verify workflow gives the
// vet every core (gotoolchain.VetJobsKey).
const vetTimeout = 15 * time.Minute

// checkCompileCommand derives both the tags and child environment from tree.
// An unreadable manifest must stop the check, not silently exclude gated code.
func checkCompileCommand(ctx context.Context, tree string, packages []string) (*exec.Cmd, error) {
	toolchain, err := gotoolchain.New(tree)
	if err != nil {
		return nil, baselineParseError("derive native Go test toolchain: " + err.Error())
	}
	// The shared toolchain environment selects that checkout's cache and pin
	// rather than the launching process's ambient Go settings, and carries
	// -trimpath (gotoolchain.TrimpathGoFlags), so identical source at another
	// checkout path reuses compiled dependencies.
	args := toolchain.GoVet(gotoolchain.TestOptions{}, "-framepointer")
	args = append(args, packages...)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...) //nolint:gosec // toolchain argv and checkout-derived package paths
	cmd.Dir = tree
	cmd.Env, err = toolchain.VetEnvironment()
	if err != nil {
		return nil, baselineParseError("derive the vet's core count: " + err.Error())
	}
	return cmd, nil
}

func modulePath(tree string) (string, error) {
	const rel = "go.mod"
	var tb textbuf.Buffer
	raw, err := os.ReadFile(treePath(tree, rel)) // #nosec G304 -- the module under the checkout
	if err != nil {
		return "", baselineParseError(tb.Str(rel).Str(": cannot read the module declaration: ").Err(err).String())
	}
	if module, held := moduleLine(string(raw)); held {
		return module, nil
	}
	return "", baselineParseError(tb.Reset().Str(rel).Str(": no `module <path>` line found, so a `go vet` package header cannot be resolved to a directory").String())
}

// moduleLine answers the path a go.mod text's `module <path>` line declares.
func moduleLine(content string) (string, bool) {
	for line := range strings.SplitSeq(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "module" {
			return fields[1], true
		}
	}
	return "", false
}

func goTagPackages(tree string, tags []Tag, carriers []Carrier) []string {
	dirs := map[string]bool{}
	var tb textbuf.Buffer
	for _, tag := range tags {
		carrier, held := CarrierFor(tag.File, carriers)
		if !held || carrier.Reader != "go" {
			continue
		}
		underRoot := false
		for _, root := range testRoots {
			if strings.HasPrefix(tag.File, tb.Reset().Str(root).Byte('/').Slice()) {
				underRoot = true
			}
		}
		if !underRoot {
			continue
		}
		if _, err := os.Stat(treePath(tree, tag.File)); err != nil {
			continue
		}
		dirs[filepath.ToSlash(filepath.Dir(tag.File))] = true
	}
	out := sortedSet(dirs)
	for index, dir := range out {
		if dir == "." {
			continue
		}
		out[index] = tb.Reset().Str("./").Str(dir).String()
	}
	return out
}

func vetFailures(text, module string) map[string][]string {
	out := map[string][]string{}
	current := ""
	var tb textbuf.Buffer
	modulePrefix := tb.Str(module).Byte('/').String()
	for line := range strings.SplitSeq(text, "\n") {
		if body, found := strings.CutPrefix(line, "#"); found {
			parts := strings.Fields(body)
			if len(parts) == 0 {
				continue
			}
			pkg := strings.Trim(parts[0], "[]")
			switch {
			case pkg == module:
				pkg = "."
			case strings.HasPrefix(pkg, modulePrefix):
				pkg = strings.TrimPrefix(pkg, modulePrefix)
			}
			current = pkg
			if _, held := out[current]; !held {
				out[current] = nil
			}
			continue
		}
		message := strings.TrimSpace(line)
		if message == "" || current == "" {
			continue
		}
		message = strings.TrimPrefix(message, "vet: ")
		out[current] = append(out[current], message)
	}
	return out
}

func quoteCompiler(messages []string) string {
	if len(messages) == 0 {
		return "nothing"
	}
	shown := messages
	if len(shown) > quotedCompilerMessages {
		shown = shown[:quotedCompilerMessages]
	}
	text := strings.Join(shown, " / ")
	if len(messages) > quotedCompilerMessages {
		var tb textbuf.Buffer
		return tb.Str(text).Str(" (and ").Int(int64(len(messages) - quotedCompilerMessages)).Str(" more)").String()
	}
	return text
}

func checkTagPackagesCompile(tree string, tags []Tag, carriers []Carrier) ([]string, error) {
	packages := goTagPackages(tree, tags, carriers)
	if len(packages) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), vetTimeout)
	defer cancel()
	// The built-in YANG glue is generated and untracked, and the tagged
	// packages import it, so a tree that never generated it (a `git archive`
	// export) fails every package with "cannot find module providing package".
	// This vet is a compile, so it prepares the tree the way every le compile
	// does.
	if _, err := yangglue.EnsureBuildCache(ctx, tree); err != nil {
		var tb textbuf.Buffer
		return nil, baselineParseError(tb.Str("cannot prepare the built-in YANG glue the ").Int(int64(len(packages))).Str(" package(s) that hold RFC requirement tags import, so whether those tests compile is unknown: ").Err(err).Str(". Fix: run `go run ./internal/le/yang/glue/gen ensure` from the repository root and correct the error it names").String())
	}
	cmd, err := checkCompileCommand(ctx, tree, packages)
	if err != nil {
		return nil, err
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if runErr == nil {
		return nil, nil
	}
	if ctx.Err() != nil {
		var tb textbuf.Buffer
		return nil, baselineParseError(tb.Str("`go vet` over the ").Int(int64(len(packages))).Str(" package(s) that hold RFC requirement tags did not finish in ").Str(vetTimeout.String()).Str(", so whether those tests compile is unknown: ").Err(ctx.Err()).Str(". A tag is evidence only when the test can run, and an unmeasured answer is the one thing this gate must never report as clean. From an empty build cache the vet first compiles what those packages import. Fix: run `./le rfc check` again, which reuses what this run compiled; on a machine that runs nothing else, set ZE_VET_JOBS to its core count").String())
	}
	module, err := modulePath(tree)
	if err != nil {
		return nil, err
	}
	text := stdout.String() + stderr.String()
	failures := vetFailures(text, module)
	if len(failures) == 0 {
		var raw []string
		for line := range strings.SplitSeq(text, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				raw = append(raw, line)
			}
		}
		var tb textbuf.Buffer
		return nil, baselineParseError(tb.Str("`go vet` failed over the ").Int(int64(len(packages))).Str(" package(s) that hold RFC requirement tags without naming a package, so whether those tests compile is unknown. go vet said: ").Str(quoteCompiler(raw)).String())
	}
	held := map[string][]Tag{}
	for _, tag := range tags {
		carrier, found := CarrierFor(tag.File, carriers)
		if found && carrier.Reader == "go" {
			held[filepath.ToSlash(filepath.Dir(tag.File))] = append(held[filepath.ToSlash(filepath.Dir(tag.File))], tag)
		}
	}
	var errs []string
	for _, pkg := range sortedKeysOf(failures) {
		rids := map[string]bool{}
		for _, tag := range held[pkg] {
			rids[tag.RID] = true
		}
		stake := "and a package holding RFC requirement tags depends on it, so those tests cannot run either"
		if len(rids) > 0 {
			list := sortedSet(rids)
			shown := list
			if len(shown) > 4 {
				shown = shown[:4]
			}
			text := strings.Join(shown, ", ")
			if len(list) > 4 {
				text += ", ..."
			}
			var tb textbuf.Buffer
			stake = tb.Str("so the ").Int(int64(len(list))).Str(" RFC requirement(s) tagged in it are not evidence: no test here can run. Tagged here: ").Str(text).String()
		}
		var tb textbuf.Buffer
		errs = append(errs, tb.Str(pkg).Str(": `go vet` cannot type-check this package, ").Str(stake).Str(". go vet said: ").Str(quoteCompiler(failures[pkg])).Str(". Fix the package so `./le verify deps unit-cached` compiles it, then re-run `./le rfc check`").String())
	}
	slices.Sort(errs)
	return errs, nil
}
