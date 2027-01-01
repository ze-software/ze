// Design: docs/architecture/vpp-direct-start.md -- the library that answers a program's file calls from memory files
// Overview: memorylibrary.go -- the two actions that compile
// Related: record.go -- what the committed files were compiled from
package buildmemorylibrary

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The files of the library, relative to sourceRel. The compiler runs in that
// folder and gets these names, so no path of a checkout reaches the output.
const (
	sourceRel  = "internal/core/programbundle/memlib"
	sourceName = "memlib.c"
	scriptName = "memlib.ld"
	recordName = "memlib.json"
	checkName  = "testdata/check.c"
)

// target is one architecture the library is built for.
type target struct {
	arch   string // as Go spells it
	triple string // as zig spells it, with the C library of the bundles
	// checkTriple is what the test programs are built for. They run on the C
	// library of the host, and the library needs glibc 2.34 at least.
	checkTriple string
}

var targets = []target{
	{arch: "amd64", triple: "x86_64-linux-gnu.2.39", checkTriple: "x86_64-linux-gnu.2.34"},
	{arch: "arm64", triple: "aarch64-linux-gnu.2.39", checkTriple: "aarch64-linux-gnu.2.34"},
}

func (t target) library() string { return "memlib-" + t.arch + ".so" }

// commonOptions is what each compilation gets.
var commonOptions = []string{"-std=gnu11", "-O2", "-Wall", "-Wextra", "-Werror", "-fno-sanitize=all"}

// libraryOptions is what the library gets besides. A changed option changes the
// bytes, so the record holds the whole list.
//
// -fno-builtin keeps the compiler from turning a loop into a call of memset, and
// -fno-stack-protector from calling __stack_chk_fail: neither is on the list of
// what the library may import. The C library declares that a path is never NULL,
// and -fno-delete-null-pointer-checks keeps the checks for it all the same.
// -ftls-model=initial-exec puts the message of dlerror into memory that each
// thread has from its start, so the library imports no function that allocates it.
// -fno-ident and the linker script leave out the name of the compiler.
var libraryOptions = slices.Concat(commonOptions, []string{
	"-fPIC", "-fvisibility=hidden", "-fno-builtin", "-fno-stack-protector",
	"-fno-delete-null-pointer-checks", "-ftls-model=initial-exec", "-fno-ident", "-shared", "-s",
	"-Wl,--build-id=none", "-Wl,-soname,libze-memory.so", "-Wl,-z,relro", "-Wl,-z,now",
	"-Wl,-T," + scriptName,
})

// compiler runs one zig in the folder of the source.
type compiler struct {
	zig  string
	dir  string // the folder of the source
	work string // a folder of this run, which its caller removes
}

// run starts zig cc for triple. Its environment is written out, so a variable
// such as CPATH in the caller's shell cannot change the output. Its cache is a
// folder of this run, so nothing an earlier run left can either.
func (c compiler) run(ctx context.Context, triple string, args ...string) error {
	cache := filepath.Join(c.work, "zig-cache")
	command := exec.CommandContext(ctx, c.zig, append([]string{"cc", "-target", triple}, args...)...) //nolint:gosec // G204: the pinned zig
	command.Dir = c.dir
	command.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + c.work,
		"TMPDIR=" + c.work,
		"ZIG_GLOBAL_CACHE_DIR=" + cache,
		"ZIG_LOCAL_CACHE_DIR=" + cache,
	}
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("zig cc for %s: %w\n%s", triple, err, strings.TrimSpace(string(output)))
	}
	return nil
}

// library compiles the library for t and answers its bytes.
func (c compiler) library(ctx context.Context, t target) ([]byte, error) {
	out := filepath.Join(c.work, t.library())
	args := slices.Concat(libraryOptions, []string{"-o", out, sourceName})
	if err := c.run(ctx, t.triple, args...); err != nil {
		return nil, err
	}
	built, err := os.ReadFile(out) //nolint:gosec // G304: a file of this run
	if err != nil {
		return nil, fmt.Errorf("read what zig cc wrote: %w", err)
	}
	return built, nil
}

// checkPrograms is the compiled test program of the library, and the folder of the
// shared libraries that it loads.
type checkPrograms struct{ program, parts string }

// checkPart is one shared library of the C tests. check.c numbers them by their
// place in checkParts, from 1.
type checkPart struct {
	name  string
	needs string // another part, or empty
}

// partInner is the library that two other parts need.
const partInner = "inner"

// checkParts stand after what they need.
var checkParts = []checkPart{
	{name: "plugin"},
	{name: partInner},
	{name: "outer", needs: partInner},
	{name: "module", needs: "outer"},
	{name: "broken", needs: partInner},
	{name: "unlucky", needs: "broken"},
}

func (c compiler) checkPrograms(ctx context.Context, t target) (checkPrograms, error) {
	built := checkPrograms{
		program: filepath.Join(c.work, "check-"+t.arch),
		parts:   filepath.Join(c.work, "parts-"+t.arch),
	}
	if err := os.Mkdir(built.parts, 0o750); err != nil {
		return checkPrograms{}, fmt.Errorf("create the folder of the test libraries: %w", err)
	}
	args := slices.Concat(commonOptions, []string{"-fno-builtin", "-pthread", "-o", built.program, checkName})
	if err := c.run(ctx, t.checkTriple, args...); err != nil {
		return checkPrograms{}, err
	}
	for i, part := range checkParts {
		// One of them uses a function that exists nowhere, so the linker lets it.
		args := slices.Concat(commonOptions, []string{
			"-fPIC", "-shared", "-DPART=" + strconv.Itoa(i+1), "-Wl,-soname,libcheck-" + part.name + ".so",
			"-Wl,-z,undefs", "-o", filepath.Join(built.parts, part.name+".so"), checkName,
		})
		if part.needs != "" {
			args = append(args, filepath.Join(built.parts, part.needs+".so"))
		}
		if err := c.run(ctx, t.checkTriple, args...); err != nil {
			return checkPrograms{}, err
		}
	}
	return built, nil
}
