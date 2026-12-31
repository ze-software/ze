//go:build linux && (amd64 || arm64)

// Design: docs/architecture/core-design.md -- a bundled program that starts from memory files.
package programbundle

import (
	"archive/tar"
	"bufio"
	"debug/elf"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/programbundle/memlib"
)

const (
	helperArchive = "PROGRAMBUNDLE_TEST_ARCHIVE"
	helperScript  = "PROGRAMBUNDLE_TEST_SCRIPT"
	startedModule = "lib/plugins/one.txt"
)

func init() { helpers["start"] = startShell }

// startShell becomes the shell of the bundle at helperArchive. LD_PRELOAD names a
// library that is not there: the loader reports it when Become passes it on.
func startShell() error {
	archive, err := os.Open(os.Getenv(helperArchive))
	if err != nil {
		return err
	}
	manifest, err := ValidateArchive(archive.Name())
	if err != nil {
		return err
	}
	program, err := LoadMemory(MemoryRequest{
		Manifest:   manifest,
		Archive:    archive,
		Modules:    []string{startedModule},
		LoaderName: "example",
		Library:    memlib.Library(),
	})
	if err != nil {
		return err
	}
	environ := []string{"LC_ALL=C", "LD_PRELOAD=/ze-no-such-library.so", "LD_LIBRARY_PATH=/ze-no-such-folder"}
	return program.Become(environ, "-c", os.Getenv(helperScript), "zero", "one", "two")
}

// hostShellBundle packs the shell of this host, its loader and its libraries,
// one library that it does not need, and one file for it to read.
func hostShellBundle(t *testing.T) string {
	t.Helper()
	shell, err := filepath.EvalSymlinks("/bin/sh")
	if err != nil {
		t.Skipf("this host has no shell to start: %v", err)
	}
	loader := loaderOf(t, shell)
	files := map[string]string{testEntry: shell, "lib/" + filepath.Base(loader): loader}
	for queue := []string{shell}; len(queue) > 0; queue = queue[1:] {
		for _, soname := range objectOf(t, queue[0]).needed {
			name := "lib/" + soname
			if _, known := files[name]; known {
				continue
			}
			library, err := filepath.EvalSymlinks(filepath.Join(filepath.Dir(loader), soname))
			if err != nil {
				t.Skipf("the shell's library %s is not beside the loader: %v", soname, err)
			}
			files[name] = library
			queue = append(queue, library)
		}
	}
	entries := []tarTestEntry{
		{name: startedModule, typeflag: tar.TypeReg, mode: 0o644, body: []byte("from memory\n")},
		{name: testTakeover, typeflag: tar.TypeReg, mode: 0o644, body: testObject(t, "libtakeover.so", "libc.so.6")},
	}
	for name, path := range files {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, tarTestEntry{name: name, typeflag: tar.TypeReg, mode: 0o755, body: body})
	}
	bundle := newTestBundle(t, entries)
	bundle.manifest.Loader = "lib/" + filepath.Base(loader)
	path := filepath.Join(t.TempDir(), "bundle")
	if err := os.WriteFile(path, bundle.archive(t), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func objectOf(t *testing.T, path string) sharedObject {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // Read-only.
	object, err := readSharedObject(file)
	if err != nil {
		t.Fatal(err)
	}
	return object
}

func loaderOf(t *testing.T, program string) string {
	t.Helper()
	file, err := elf.Open(program)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // Read-only.
	for _, segment := range file.Progs {
		if segment.Type != elf.PT_INTERP {
			continue
		}
		name, err := io.ReadAll(segment.Open())
		if err != nil {
			t.Fatal(err)
		}
		loader := strings.TrimRight(string(name), "\x00")
		if !strings.HasPrefix(filepath.Base(loader), "ld-linux") {
			t.Skipf("the shell uses the loader %s, and the library needs glibc", loader)
		}
		resolved, err := filepath.EvalSymlinks(loader)
		if err != nil {
			t.Fatal(err)
		}
		return resolved
	}
	t.Skipf("%s is linked statically", program)
	return ""
}

// VALIDATES: a real program starts from memory with the real interception
// library: it gets its arguments, lists and reads its files under /ze-memory,
// maps no file of a drive, keeps its process, and shows the name that the
// component gave. A program that it starts gets no memory file.
// PREVENTS: a table that this package writes and the library refuses, and a
// library that comes from the host.
func TestMemoryStartsRealProgram(t *testing.T) {
	const script = `echo "args $0 $*"
for file in /ze-memory/lib/plugins/* /ze-memory/lib/*.so; do echo "file $file"; done
read -r line < /ze-memory/lib/plugins/one.txt; echo "content $line"
while read -r range rights offset device inode name; do echo "map $name"; done < /proc/self/maps
/bin/ls -l /proc/self/fd
echo ready
read -r line`
	command := helperCommand(t, "start")
	command.Env = append(command.Env, helperArchive+"="+hostShellBundle(t), helperScript+"="+script)
	input, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var complaints strings.Builder
	command.Stderr = &complaints
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	var lines []string
	reader := bufio.NewScanner(output)
	for reader.Scan() && reader.Text() != "ready" {
		lines = append(lines, reader.Text())
	}
	running, linkErr := os.Readlink("/proc/" + strconv.Itoa(command.Process.Pid) + "/exe")
	if _, err := fmt.Fprintln(input, "end"); err != nil {
		t.Errorf("end the program: %v", err)
	}
	if err := command.Wait(); err != nil {
		t.Errorf("the program ended with %v", err)
	}
	if complaints.Len() > 0 {
		t.Errorf("the program or its loader says: %s", complaints.String())
	}
	if linkErr != nil || running != "/memfd:example (deleted)" {
		t.Errorf("the running program is %q and %v", running, linkErr)
	}

	text := strings.Join(lines, "\n") + "\n"
	for _, want := range []string{
		"args zero one two\n", "content from memory\n",
		"file /ze-memory/lib/plugins/one.txt\n", "file /ze-memory/lib/libze-memory.so\n",
		"map /memfd:" + testEntry + " (deleted)\n", "map /memfd:lib/libc.so.6 (deleted)\n",
		"map /memfd:lib/libze-memory.so (deleted)\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the program does not say %q", want)
		}
	}
	if strings.Contains(text, "libtakeover") {
		t.Error("the program has a library that nothing needs")
	}
	for _, line := range lines {
		if strings.Contains(line, "-> /memfd:") {
			t.Errorf("a program that it starts has a memory file: %s", line)
		}
		mapped, found := strings.CutPrefix(line, "map /")
		if found && !strings.HasPrefix(mapped, "memfd:") {
			t.Errorf("the program maps the file /%s of a drive", mapped)
		}
	}
	if t.Failed() {
		t.Logf("the program says:\n%s", text)
	}
}
