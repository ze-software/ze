// Design: docs/architecture/core-design.md -- a bundled program that starts from memory files.
package programbundle

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// openMemoryFiles answers the names of the memory files this process holds.
func openMemoryFiles(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		target, err := os.Readlink("/proc/self/fd/" + entry.Name())
		if err != nil {
			continue // The number that read this folder is closed by now.
		}
		if name, found := strings.CutPrefix(target, "/memfd:"); found {
			names = append(names, strings.TrimSuffix(name, " (deleted)"))
		}
	}
	slices.Sort(names)
	return names
}

func loadExample(t *testing.T, request MemoryRequest) *MemoryProgram {
	t.Helper()
	program, err := LoadMemory(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := program.Close(); err != nil {
			t.Error(err)
		}
		if left := openMemoryFiles(t); len(left) > 0 {
			t.Errorf("Close left %q open", left)
		}
	})
	return program
}

// VALIDATES: each memory file, the table and the interception library included,
// can be neither written, grown nor shrunk, and nobody can take that away.
// PREVENTS: a file that is changed after its check and before it runs.
func TestMemoryLoadSealsEachFile(t *testing.T) {
	program := loadExample(t, exampleBundle(t).request(t))
	files := program.open()
	if len(files) != 9 {
		t.Fatalf("%d files are open, want 8 and the table", len(files))
	}
	for _, file := range files {
		seals, err := unix.FcntlInt(file.Fd(), unix.F_GET_SEALS, 0)
		if err != nil {
			t.Fatal(err)
		}
		if seals&memorySeals != memorySeals {
			t.Errorf("%s has the seals %#x, want %#x", file.Name(), seals, memorySeals)
		}
		info, err := file.Stat()
		if err != nil {
			t.Fatal(err)
		}
		for name, change := range map[string]func() error{
			"written": func() error { _, err := file.WriteAt([]byte("x"), 0); return err },
			"grown":   func() error { return file.Truncate(info.Size() + 1) },
			"shrunk":  func() error { return file.Truncate(info.Size() - 1) },
		} {
			if err := change(); !errors.Is(err, unix.EPERM) {
				t.Errorf("%s can be %s: %v", file.Name(), name, err)
			}
		}
	}
}

// VALIDATES: the table is at number 1000 with its file offset at 0, holds the
// text for exactly the files that are open, and every number is in the range
// that the interception library accepts.
func TestMemoryLoadPlacesTheTable(t *testing.T) {
	program := loadExample(t, exampleBundle(t).request(t))
	if program.table.Fd() != memoryTableNumber {
		t.Errorf("the table has the number %d", program.table.Fd())
	}
	want, err := memoryTable(testEntry, program.files)
	if err != nil {
		t.Fatal(err)
	}
	if program.loader.name != "" {
		t.Errorf("the loader has the name %q, and nothing may ask for it", program.loader.name)
	}
	// A plain read starts at the file offset, as the interception library does.
	got, err := io.ReadAll(program.table)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("the table reads %q and %v, want %q", got, err, want)
	}
	seen := map[int]bool{}
	for _, file := range program.files {
		number := file.number()
		if number < 3 || number > 999 || seen[number] {
			t.Errorf("%q has the number %d", file.name, number)
		}
		seen[number] = true
	}
	if open := openMemoryFiles(t); len(open) != len(program.files)+1 {
		t.Errorf("%q are open, and the table lists %d files", open, len(program.files))
	}
}

// VALIDATES: one changed, missing or added byte in any file is refused by name,
// the files that the program does not get included, and nothing stays open.
func TestMemoryLoadRefusesAlteredFile(t *testing.T) {
	for _, name := range []string{testEntry, testLoader, "lib/libone.so.1.0", testTakeover, testModule, "lib/plugins/two.so", "licences/example"} {
		for change, alter := range map[string]func([]byte) []byte{
			"changed":  func(b []byte) []byte { b[len(b)-1] ^= 1; return b },
			"one less": func(b []byte) []byte { return b[:len(b)-1] },
			"one more": func(b []byte) []byte { return append(b, 0) },
		} {
			t.Run(name+" "+change, func(t *testing.T) {
				bundle := exampleBundle(t)
				entry := bundle.entry(t, name)
				entry.body = alter(bytes.Clone(entry.body))
				refuseLoad(t, bundle.request(t), ErrBundleAltered, name)
			})
		}
	}
}

func refuseLoad(t *testing.T, request MemoryRequest, kind error, want string) {
	t.Helper()
	program, err := LoadMemory(request)
	if err == nil {
		_ = program.Close()
		t.Fatal("the bundle was accepted")
	}
	if kind != nil && !errors.Is(err, kind) {
		t.Errorf("%v is not %q", err, kind)
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("%v does not name %q", err, want)
	}
	if left := openMemoryFiles(t); len(left) > 0 {
		t.Errorf("a refused load left %q open", left)
	}
}

// VALIDATES: an archive whose list of files differs from the manifest is refused
// by name: one file more, one less, one twice, another kind or link target, a
// foreign manifest, and an archive that is cut.
func TestMemoryLoadRefusesUnlistedFile(t *testing.T) {
	for _, test := range []struct {
		name   string
		want   string
		change func(*testing.T, *testBundle)
	}{
		{"unlisted", "lib/plugins/extra.so", func(_ *testing.T, b *testBundle) {
			b.entries = append(b.entries, tarTestEntry{name: "lib/plugins/extra.so", typeflag: tar.TypeReg, mode: 0o644, body: []byte("extra")})
		}},
		{"missing", "licences/example", func(_ *testing.T, b *testBundle) { b.entries = b.entries[:len(b.entries)-1] }},
		{"twice", testEntry, func(_ *testing.T, b *testBundle) { b.entries = append(b.entries, b.entries[0]) }},
		{"other kind", testModule, func(t *testing.T, b *testBundle) {
			*b.entry(t, testModule) = tarTestEntry{name: testModule, typeflag: tar.TypeSymlink, linkname: "two.so"}
		}},
		{"other target", "lib/libone.so.1", func(t *testing.T, b *testBundle) { b.entry(t, "lib/libone.so.1").linkname = "libtwo.so.1" }},
		{"hard link", testModule, func(t *testing.T, b *testBundle) {
			*b.entry(t, testModule) = tarTestEntry{name: testModule, typeflag: tar.TypeLink, linkname: testEntry}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			bundle := exampleBundle(t)
			test.change(t, bundle)
			refuseLoad(t, bundle.request(t), ErrBundleAltered, test.want)
		})
	}

	t.Run("foreign manifest", func(t *testing.T) {
		bundle := exampleBundle(t)
		request := bundle.request(t)
		other := *bundle.manifest
		other.Version = "2.0.0"
		request.Manifest = &other
		refuseLoad(t, request, ErrBundleAltered, "version")
	})
	t.Run("no manifest", func(t *testing.T) {
		bundle := exampleBundle(t)
		request := bundle.request(t)
		path := t.TempDir() + "/bundle"
		writeTestArchive(t, path, false, bundle.entries)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		request.Archive = bytes.NewReader(data)
		refuseLoad(t, request, ErrBundleAltered, ManifestFileName)
	})
	t.Run("cut", func(t *testing.T) {
		bundle := exampleBundle(t)
		request := bundle.request(t)
		data := bundle.archive(t)
		request.Archive = bytes.NewReader(data[:len(data)/2])
		refuseLoad(t, request, ErrBundleAltered, "")
	})
}

// VALIDATES: the sealed file is what is judged, and not the bytes that were
// written to it.
func TestMemoryLoadChecksTheSealedFile(t *testing.T) {
	file, err := createMemoryFile("sealed")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // A memory file of this test.
	if _, err := file.WriteAt([]byte("what runs"), 0); err != nil {
		t.Fatal(err)
	}
	want := ManifestFile{Path: "bin/sealed", Size: 9, SHA256: testSHA256([]byte("what runs"))}
	if err := checkSealed(want, file); err != nil {
		t.Error(err)
	}
	want.SHA256 = testSHA256([]byte("what came"))
	if err := checkSealed(want, file); !errors.Is(err, ErrBundleAltered) {
		t.Errorf("other bytes answer %v", err)
	}
	want.Size = 8
	if err := checkSealed(want, file); !errors.Is(err, ErrBundleAltered) {
		t.Errorf("another size answers %v", err)
	}
}

// tamperingReader answers content, and changes the memory file after the last
// byte was written to it and before it is sealed.
type tamperingReader struct {
	content io.Reader
	load    *memoryLoad
	name    string
}

func (r *tamperingReader) Read(into []byte) (int, error) {
	n, err := r.content.Read(into)
	if errors.Is(err, io.EOF) {
		if _, changeErr := r.load.files[r.name].file.WriteAt([]byte("X"), 0); changeErr != nil {
			return n, changeErr
		}
	}
	return n, err
}

// VALIDATES: a memory file that changes between its writing and its seals is
// refused, although every byte that came from the archive was right.
// PREVENTS: a check of what was read in place of what will run.
func TestMemoryLoadRefusesFileChangedBeforeItsSeals(t *testing.T) {
	body := []byte("what came")
	want := ManifestFile{Path: testEntry, Type: EntryTypeFile, Size: int64(len(body)), SHA256: testSHA256(body)}
	load := &memoryLoad{plan: &memoryPlan{manifest: validTestManifest(body)}, files: map[string]*memoryFile{}}
	err := load.store(want, &tamperingReader{content: bytes.NewReader(body), load: load, name: testEntry})
	if !errors.Is(err, ErrBundleAltered) {
		t.Errorf("the changed file answers %v", err)
	}
	if err := load.close(); err != nil {
		t.Error(err)
	}
}

// VALIDATES: the interception library comes first, then only the libraries that
// the program needs, found by DT_SONAME and in the order in which the loader meets
// them. A library that only a module needs is in memory and in the table, and is
// not preloaded. The memory of every other library is given back.
// PREVENTS: a preloaded library that takes over the calls of the program, and one
// whose constructor runs before the program's own.
func TestMemoryLoadKeepsOnlyNeededLibraries(t *testing.T) {
	program := loadExample(t, exampleBundle(t).request(t))
	preload := make([]string, 0, len(program.preload))
	for _, file := range program.preload {
		preload = append(preload, file.name)
	}
	want := []string{"lib/libze-memory.so", "lib/libone.so.1.0", "lib/libc.so.6", "lib/libtwo.so.1"}
	if !slices.Equal(preload, want) {
		t.Errorf("preload is %q, want %q", preload, want)
	}
	needs := map[string][]string{}
	for _, file := range program.files {
		for _, needed := range file.needs {
			needs[file.name] = append(needs[file.name], needed.name)
			if !slices.Contains(program.files, needed) {
				t.Errorf("%s needs %s, which the program does not get", file.name, needed.name)
			}
		}
	}
	if len(needs) != 1 || !slices.Equal(needs[testModule], []string{"lib/libthree.so.1"}) {
		t.Errorf("the files need %q, want libthree.so.1 for %s alone", needs, testModule)
	}
	if open := openMemoryFiles(t); slices.Contains(open, testTakeover) {
		t.Errorf("%s is still in memory: %q", testTakeover, open)
	}
}

// VALIDATES: a library that a chosen file needs and the bundle lacks is refused
// by name, also when a file of that name is there with another DT_SONAME.
// PREVENTS: a library taken from the host with no message.
func TestMemoryLoadRefusesMissingLibrary(t *testing.T) {
	for _, test := range []struct {
		name    string
		modules []string
		change  func(*testing.T, *testBundle)
		needs   string
		lacks   string
	}{
		{"of a library", nil, func(_ *testing.T, b *testBundle) {
			b.entries = slices.DeleteFunc(b.entries, func(e tarTestEntry) bool { return e.name == "lib/libtwo.so.1" })
		}, "lib/libone.so.1.0", "libtwo.so.1"},
		{"of a module", []string{"lib/plugins/two.so"}, func(*testing.T, *testBundle) {}, "lib/plugins/two.so", "libabsent.so.1"},
		{"another DT_SONAME", nil, func(t *testing.T, b *testBundle) {
			b.entry(t, "lib/libtwo.so.1").body = testObject(t, "libtwo.so.2")
		}, "lib/libone.so.1.0", "libtwo.so.1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			bundle := exampleBundle(t)
			test.change(t, bundle)
			request := newTestBundle(t, bundle.entries).request(t)
			request.Modules = test.modules
			refuseLoad(t, request, ErrBundleLacksFile, test.needs+" needs the library "+test.lacks)
		})
	}
}

// VALIDATES: a load that is refused at its last step, when every file is open,
// leaves none, and does not close a file that already has the table's number.
func TestMemoryLoadClosesFilesOnRefusal(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close() //nolint:errcheck // Read-only.
	if err := unix.Dup3(int(null.Fd()), memoryTableNumber, unix.O_CLOEXEC); err != nil {
		t.Fatal(err)
	}
	refuseLoad(t, exampleBundle(t).request(t), nil, "number 1000")
	if target, err := os.Readlink("/proc/self/fd/1000"); err != nil || target != os.DevNull {
		t.Errorf("number 1000 is now %q and %v", target, err)
	}
	if err := unix.Close(memoryTableNumber); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: the kernel shows the loader under the name that the component gave,
// and each other file under its path in the bundle.
func TestMemoryFileNames(t *testing.T) {
	loadExample(t, exampleBundle(t).request(t))
	want := []string{
		testEntry, "example", "lib/libc.so.6", "lib/libone.so.1.0", "lib/libthree.so.1",
		"lib/libtwo.so.1", "lib/libze-memory.so", testModule, "ze-memory-table",
	}
	slices.Sort(want)
	if open := openMemoryFiles(t); !slices.Equal(open, want) {
		t.Errorf("the memory files are %q, want %q", open, want)
	}
}

// VALIDATES: a program without a loader is one memory file, with no table and no
// interception library, and its bundle is checked all the same.
func TestMemoryLoadOfOneFile(t *testing.T) {
	bundle := exampleBundle(t)
	bundle.manifest.Loader = ""
	program := loadExample(t, bundle.request(t))
	if open := openMemoryFiles(t); !slices.Equal(open, []string{testEntry}) {
		t.Errorf("the memory files are %q, want the program alone", open)
	}
	if program.table != nil {
		t.Error("a program that nothing intercepts has a table")
	}
	bundle.entry(t, "licences/example").body = []byte("b licence")
	if _, err := LoadMemory(bundle.request(t)); !errors.Is(err, ErrBundleAltered) {
		t.Errorf("an altered file answers %v", err)
	}
}

// VALIDATES: a program that Ze starts while the files are loaded gets none.
func TestMemoryFilesDoNotLeakIntoAnotherChild(t *testing.T) {
	loadExample(t, exampleBundle(t).request(t))
	list, err := exec.CommandContext(t.Context(), "/bin/ls", "-l", "/proc/self/fd").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, list)
	}
	if !strings.Contains(string(list), "/dev/null") {
		t.Fatalf("the list of open files is not one:\n%s", list)
	}
	if strings.Contains(string(list), "memfd:") {
		t.Errorf("another child has memory files:\n%s", list)
	}
}

// VALIDATES: each answer of the kernel gets the kind that a component explains,
// and EACCES gets the kind of the setting only when the setting is 2.
// PREVENTS: an operator who is told to change a setting that is already right.
func TestMemoryRefusalKinds(t *testing.T) {
	kinds := []error{ErrMemoryForbidden, ErrMemoryPolicy, ErrMemoryUnsupported, ErrMemoryShort}
	for _, test := range []struct {
		answer  error
		setting string // empty when it cannot be read
		want    error
	}{
		{unix.EACCES, "2\n", ErrMemoryForbidden},
		{unix.EACCES, "1\n", ErrMemoryPolicy},
		{unix.EACCES, "0\n", ErrMemoryPolicy},
		{unix.EACCES, "", nil},
		{unix.EPERM, "0\n", ErrMemoryPolicy},
		{unix.EINVAL, "0\n", ErrMemoryUnsupported},
		{unix.ENOSYS, "", ErrMemoryUnsupported},
		{unix.ENOMEM, "0\n", ErrMemoryShort},
		{unix.ENOSPC, "0\n", ErrMemoryShort},
		{unix.EMFILE, "0\n", nil},
	} {
		got := memoryRefusal(test.answer, func(string) ([]byte, error) {
			if test.setting == "" {
				return nil, os.ErrNotExist
			}
			return []byte(test.setting), nil
		})
		if !errors.Is(got, test.answer) {
			t.Errorf("%v lost the kernel's answer: %v", test.answer, got)
		}
		for _, kind := range kinds {
			if errors.Is(got, kind) != errors.Is(test.want, kind) {
				t.Errorf("%v with the setting %q answers %v, want the kind %v", test.answer, test.setting, got, test.want)
			}
		}
	}
	// A refused mapping of a page as code has no setting to read.
	if err := memoryPolicy(unix.EACCES); !errors.Is(err, ErrMemoryPolicy) {
		t.Errorf("a refused mapping answers %v", err)
	}
}

// helperMode names what this test binary does in place of running the tests. The
// tests below need a process of their own: one becomes another program, and one
// changes a setting that belongs to its pid namespace.
const helperMode = "PROGRAMBUNDLE_TEST_HELPER"

var helpers = map[string]func() error{"setting": reportSetting, "refused": reportRefusedStart}

func TestMain(m *testing.M) {
	if mode := os.Getenv(helperMode); mode != "" {
		helper, ok := helpers[mode]
		if !ok {
			fmt.Fprintf(os.Stderr, "no helper %q\n", mode)
			os.Exit(2)
		}
		if err := helper(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func helperCommand(t *testing.T, mode string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), self) //nolint:gosec // G204: this test binary itself.
	command.Env = append(os.Environ(), helperMode+"="+mode)
	return command
}

// reportSetting prints what CheckMemoryStart answers for each value of the
// setting. The kernel lets a pid namespace raise it and never lower it.
func reportSetting() error {
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return err
	}
	if err := unix.Mount("proc", "/proc", "proc", 0, ""); err != nil {
		return err
	}
	for value := range 3 {
		if err := os.WriteFile(memoryNoexecSetting, []byte(strconv.Itoa(value)), 0o644); err != nil {
			return err
		}
		err := CheckMemoryStart()
		if _, err := fmt.Fprintln(os.Stdout, value, err == nil, errors.Is(err, ErrMemoryForbidden)); err != nil {
			return err
		}
	}
	return nil
}

// VALIDATES: the host check passes with vm.memfd_noexec at 0 and 1, and answers
// ErrMemoryForbidden at 2, from the kernel itself.
func TestCheckMemoryStartFollowsTheSetting(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root, to change the setting in a pid namespace of its own")
	}
	command := helperCommand(t, "setting")
	command.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWPID | unix.CLONE_NEWNS}
	output, err := command.CombinedOutput()
	if errors.Is(err, unix.EPERM) {
		t.Skip("this container may not make a pid namespace")
	}
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	if want := "0 true false\n1 true false\n2 false true\n"; string(output) != want {
		t.Errorf("value, allowed, forbidden:\n%swant:\n%s", output, want)
	}
}

// VALIDATES: a process that holds more than 1000 open files can still ask whether the
// host starts a program from memory, as a router with many sessions does before it
// starts one. The load, whose files go into the table, refuses such a number by name
// and leaves nothing open.
// PREVENTS: a router that can never start its program again, and whose commits are refused.
func TestManyOpenFilesStopOnlyTheLoad(t *testing.T) {
	held, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	numbers := []int{int(held.Fd())}
	t.Cleanup(func() {
		for _, number := range numbers[1:] {
			if err := unix.Close(number); err != nil {
				t.Error(err)
			}
		}
		if err := held.Close(); err != nil {
			t.Error(err)
		}
	})
	// Bounded: each round takes the lowest free number.
	for numbers[len(numbers)-1] <= memoryTableNumber {
		number, err := unix.FcntlInt(held.Fd(), unix.F_DUPFD_CLOEXEC, 0)
		if err != nil {
			t.Fatalf("test setup: open more than %d files: %v", memoryTableNumber, err)
		}
		numbers = append(numbers, number)
	}

	if err := CheckMemoryStart(); err != nil {
		t.Errorf("the check refuses a process with %d open files: %v", len(numbers), err)
	}
	program, err := LoadMemory(exampleBundle(t).request(t))
	if err == nil {
		t.Fatalf("the load took a number above %d: %v", memoryNumberMax, program.Close())
	}
	if !strings.Contains(err.Error(), "too many open files") || !strings.Contains(err.Error(), "into memory") {
		t.Errorf("the load answers %q, want the file and the reason", err)
	}
	if left := openMemoryFiles(t); len(left) > 0 {
		t.Errorf("the refused load left %q open", left)
	}
}

// reportRefusedStart asks for a start that the kernel refuses, because the file
// is no program, and prints what is left afterwards.
func reportRefusedStart() error {
	body := []byte("no program")
	manifest := validTestManifest(body)
	manifest.Loader = ""
	manifest.Files = manifest.Files[:1]
	packed, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	for name, content := range map[string][]byte{manifest.Entry: body, ManifestFileName: packed} {
		if err := writer.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(content))}); err != nil {
			return err
		}
		if _, err := writer.Write(content); err != nil {
			return err
		}
	}
	if err := writer.Close(); err != nil {
		return err
	}
	program, err := LoadMemory(MemoryRequest{Manifest: manifest, Archive: &archive})
	if err != nil {
		return err
	}
	err = program.Become(os.Environ())
	if _, err := fmt.Fprintln(os.Stdout, errors.Is(err, unix.ENOEXEC), err); err != nil {
		return err
	}
	for _, file := range program.open() {
		flags, err := unix.FcntlInt(file.Fd(), unix.F_GETFD, 0)
		if err != nil {
			return err
		}
		if flags&unix.FD_CLOEXEC == 0 {
			return fmt.Errorf("%s is no longer close-on-exec", file.Name())
		}
	}
	return program.Close()
}

// VALIDATES: a start that the kernel refuses comes back with the kernel's answer,
// and the memory files are close-on-exec again.
func TestRefusedStartKeepsTheFiles(t *testing.T) {
	command := helperCommand(t, "refused")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	if !strings.HasPrefix(string(output), "true start example-daemon from memory: ") {
		t.Errorf("the refused start says %s", output)
	}
}

func (b *testBundle) entry(t *testing.T, name string) *tarTestEntry {
	t.Helper()
	at := slices.IndexFunc(b.entries, func(entry tarTestEntry) bool { return entry.name == name })
	if at < 0 {
		t.Fatalf("the test bundle has no %s", name)
	}
	return &b.entries[at]
}
