// Design: docs/architecture/core-design.md -- a bundled program that starts from memory files.
package programbundle

import (
	"archive/tar"
	"bytes"
	"debug/elf"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	testEntry    = "bin/example-daemon"
	testLoader   = "lib/ld-example.so.1"
	testModule   = "lib/plugins/one.so"
	testTakeover = "lib/libtakeover.so"
	testSoname   = "libone.so.1"
)

// testObject answers a small ELF file that holds a DT_SONAME and DT_NEEDED
// entries, and nothing that could run.
func testObject(t *testing.T, soname string, needed ...string) []byte {
	t.Helper()
	names := []byte{0}
	var dynamic []elf.Dyn64
	add := func(tag elf.DynTag, name string) {
		dynamic = append(dynamic, elf.Dyn64{Tag: int64(tag), Val: uint64(len(names))})
		names = append(append(names, name...), 0)
	}
	if soname != "" {
		add(elf.DT_SONAME, soname)
	}
	for _, name := range needed {
		add(elf.DT_NEEDED, name)
	}
	dynamic = append(dynamic, elf.Dyn64{Tag: int64(elf.DT_NULL)})

	headerSize, entrySize := binary.Size(elf.Header64{}), binary.Size(elf.Dyn64{})
	dynamicAt := headerSize
	namesAt := dynamicAt + entrySize*len(dynamic)
	sectionsAt := namesAt + len(names)
	header := elf.Header64{
		Ident:     [elf.EI_NIDENT]byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)},
		Type:      uint16(elf.ET_DYN),
		Machine:   uint16(elf.EM_X86_64),
		Version:   uint32(elf.EV_CURRENT),
		Shoff:     uint64(sectionsAt),
		Ehsize:    uint16(headerSize),
		Shentsize: uint16(binary.Size(elf.Section64{})),
		Shnum:     3,
		Shstrndx:  2,
	}
	sections := []elf.Section64{
		{},
		{Type: uint32(elf.SHT_DYNAMIC), Off: uint64(dynamicAt), Size: uint64(namesAt - dynamicAt), Link: 2, Entsize: uint64(entrySize)},
		{Type: uint32(elf.SHT_STRTAB), Off: uint64(namesAt), Size: uint64(len(names))},
	}
	var out bytes.Buffer
	for _, part := range []any{header, dynamic, names, sections} {
		if err := binary.Write(&out, binary.LittleEndian, part); err != nil {
			t.Fatal(err)
		}
	}
	return out.Bytes()
}

// testBundle is a bundle whose files a test can change before it packs them.
type testBundle struct {
	manifest *Manifest
	entries  []tarTestEntry
}

func newTestBundle(t *testing.T, entries []tarTestEntry) *testBundle {
	t.Helper()
	manifest := validTestManifest([]byte("x"))
	manifest.Entry, manifest.Loader = testEntry, testLoader
	manifest.Files, manifest.Licences = nil, nil
	for _, entry := range entries {
		file := ManifestFile{Path: entry.name, Mode: uint32(entry.mode)}
		if entry.typeflag == tar.TypeSymlink {
			file.Type, file.Target = EntryTypeSymlink, entry.linkname
		} else {
			file.Type, file.Size, file.SHA256 = EntryTypeFile, int64(len(entry.body)), testSHA256(entry.body)
		}
		manifest.Files = append(manifest.Files, file)
	}
	return &testBundle{manifest: manifest, entries: entries}
}

// exampleBundle holds a program, a module, and one library that neither needs.
// The file name of libone differs from its DT_SONAME, as in a real bundle.
func exampleBundle(t *testing.T) *testBundle {
	t.Helper()
	file := func(name string, body []byte) tarTestEntry {
		return tarTestEntry{name: name, typeflag: tar.TypeReg, mode: 0o755, body: body}
	}
	return newTestBundle(t, []tarTestEntry{
		file(testEntry, testObject(t, "", testSoname, "libc.so.6")),
		file(testLoader, testObject(t, "ld-example.so.1")),
		file("lib/libc.so.6", testObject(t, "libc.so.6", "ld-example.so.1")),
		{name: "lib/libone.so.1", typeflag: tar.TypeSymlink, mode: 0o777, linkname: "libone.so.1.0"},
		file("lib/libone.so.1.0", testObject(t, testSoname, "libtwo.so.1", "libc.so.6")),
		file(testTakeover, testObject(t, "libtakeover.so", "libc.so.6")),
		file("lib/libthree.so.1", testObject(t, "libthree.so.1", "libtwo.so.1")),
		file("lib/libtwo.so.1", testObject(t, "libtwo.so.1")),
		file(testModule, testObject(t, "", "libthree.so.1")),
		file("lib/plugins/two.so", testObject(t, "", "libabsent.so.1")),
		file("licences/example", []byte("a licence")),
	})
}

func (b *testBundle) archive(t *testing.T) []byte {
	t.Helper()
	manifest, err := json.Marshal(b.manifest)
	if err != nil {
		t.Fatal(err)
	}
	entries := append([]tarTestEntry{{name: "lib/", typeflag: tar.TypeDir, mode: 0o755}}, b.entries...)
	entries = append(entries, tarTestEntry{name: ManifestFileName, typeflag: tar.TypeReg, mode: 0o644, body: manifest})
	path := filepath.Join(t.TempDir(), "bundle")
	writeTestArchive(t, path, true, entries)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (b *testBundle) request(t *testing.T) MemoryRequest {
	t.Helper()
	return MemoryRequest{
		Manifest:   b.manifest,
		Archive:    bytes.NewReader(b.archive(t)),
		Modules:    []string{testModule},
		LoaderName: "example",
		Library:    testObject(t, "libze-memory.so", "libc.so.6"),
	}
}

// openTestFile answers a memoryFile over an ordinary file, for the code that
// needs only a number.
func openTestFile(t *testing.T, name string) *memoryFile {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "file")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return &memoryFile{name: name, file: file, bytes: 5}
}

// VALIDATES: the table holds the format, the count, the program's own path and
// one line for each memory file, and the loader's line is its number alone.
// PREVENTS: a table that the interception library refuses, which ends the process.
func TestTableNamesEachFile(t *testing.T) {
	entry, library, loader := openTestFile(t, testEntry), openTestFile(t, "lib/libze-memory.so"), openTestFile(t, "")
	table, err := memoryTable(testEntry, []*memoryFile{entry, library, loader})
	if err != nil {
		t.Fatal(err)
	}
	want := "ze-memory-table 1 3\n/ze-memory/bin/example-daemon\n" +
		strconv.Itoa(entry.number()) + " /ze-memory/bin/example-daemon\n" +
		strconv.Itoa(library.number()) + " /ze-memory/lib/libze-memory.so\n" +
		strconv.Itoa(loader.number()) + "\n"
	if string(table) != want {
		t.Errorf("table:\n%s\nwant:\n%s", table, want)
	}

	long := openTestFile(t, strings.Repeat("x", 1<<10))
	if _, err := memoryTable(testEntry, slices.Repeat([]*memoryFile{long}, 256)); err == nil {
		t.Error("a table of more than 256 KB was accepted, and the library refuses it")
	}
}

// VALIDATES: the command is the loader, --argv0, --inhibit-cache, --preload with
// the interception library first, the program, and the arguments.
// PREVENTS: a program that asks the C library first, and so misses its files.
func TestMemoryCommandPutsTheLibraryFirst(t *testing.T) {
	entry, library := openTestFile(t, testEntry), openTestFile(t, "lib/libze-memory.so")
	other, loader := openTestFile(t, "lib/libc.so.6"), openTestFile(t, "")
	program := &MemoryProgram{
		name: "example-daemon", loaderArgv0: "--argv0", entry: entry, loader: loader,
		preload: []*memoryFile{library, other},
		files:   []*memoryFile{entry, library, other, loader},
	}
	path, argv := program.Command("-c", "/run/example.conf")
	if path != loader.link() {
		t.Errorf("path is %s, want the loader %s", path, loader.link())
	}
	want := []string{
		"example-daemon", "--argv0", "example-daemon", "--inhibit-cache",
		"--preload", library.link() + ":" + other.link(), entry.link(), "-c", "/run/example.conf",
	}
	if !slices.Equal(argv, want) {
		t.Errorf("argv is %q, want %q", argv, want)
	}
	if files, size := program.Size(); files != 4 || size != 20 {
		t.Errorf("Size answers %d files and %d bytes, want 4 and 20", files, size)
	}

	alone := &MemoryProgram{name: "example-daemon", entry: entry, files: []*memoryFile{entry}}
	path, argv = alone.Command("-v")
	if path != entry.link() || !slices.Equal(argv, []string{"example-daemon", "-v"}) {
		t.Errorf("a program without a loader starts with %s %q", path, argv)
	}
}

// VALIDATES: a request is judged before a byte is read: names that Linux or the
// table cannot hold, sizes over the limits, and modules the bundle lacks.
// PREVENTS: a name of 250 bytes that reads as a kernel without MFD_EXEC, because
// memfd_create answers EINVAL to both.
func TestMemoryRequestIsCheckedFirst(t *testing.T) {
	// "lib/" and the rest make a name of 249 bytes, the last that Linux takes.
	longest := "lib/" + strings.Repeat("x", 245)
	for _, test := range []struct {
		name   string
		change func(*testBundle, *MemoryRequest)
		want   string // empty when the request is right
		kind   error
	}{
		{name: "right", change: func(*testBundle, *MemoryRequest) {}},
		{name: "longest name", change: func(b *testBundle, _ *MemoryRequest) { b.entries[7].name = longest }},
		{name: "name too long", change: func(b *testBundle, _ *MemoryRequest) { b.entries[7].name = longest + "x" }, want: "250 bytes"},
		{name: "name with a line end", change: func(b *testBundle, _ *MemoryRequest) { b.entries[7].name = "lib/a\nb" }, want: "line end"},
		{name: "library name taken", change: func(b *testBundle, _ *MemoryRequest) { b.entries[7].name = "lib/libze-memory.so" }, want: "interception library"},
		{name: "no library", change: func(_ *testBundle, r *MemoryRequest) { r.Library = nil }, want: "interception library"},
		{name: "no loader name", change: func(_ *testBundle, r *MemoryRequest) { r.LoaderName = "" }, want: "loader's memory file"},
		{name: "absent module", change: func(_ *testBundle, r *MemoryRequest) { r.Modules = []string{"lib/plugins/no.so"} }, want: "lib/plugins/no.so", kind: ErrBundleLacksFile},
		{name: "module is a link", change: func(_ *testBundle, r *MemoryRequest) { r.Modules = []string{"lib/libone.so.1"} }, want: "is a link"},
		{name: "module is the loader", change: func(_ *testBundle, r *MemoryRequest) { r.Modules = []string{testLoader} }, want: "is the loader"},
	} {
		t.Run(test.name, func(t *testing.T) {
			bundle := exampleBundle(t)
			request := MemoryRequest{Modules: []string{testModule}, LoaderName: "example", Library: []byte("library")}
			test.change(bundle, &request)
			request.Manifest = newTestBundle(t, bundle.entries).manifest
			_, err := request.NeedBytes()
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("answered %v, want an error with %q", err, test.want)
			}
			if test.kind != nil && !errors.Is(err, test.kind) {
				t.Errorf("%v is not %v", err, test.kind)
			}
		})
	}
}

// VALIDATES: a file and a bundle of exactly the limit are accepted, and one byte
// more is refused.
func TestMemoryRequestSizeLimits(t *testing.T) {
	for _, test := range []struct {
		name  string
		sizes []int64
		right bool
	}{
		{"largest file", []int64{memoryFileBytesMax}, true},
		{"file too large", []int64{memoryFileBytesMax + 1}, false},
		{"largest bundle", []int64{memoryFileBytesMax, memoryFileBytesMax}, true},
		{"bundle too large", []int64{memoryFileBytesMax, memoryFileBytesMax, 1}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			manifest := validTestManifest([]byte("x"))
			manifest.Loader, manifest.Files = "", nil
			for i, size := range test.sizes {
				file := ManifestFile{Path: "data/" + strconv.Itoa(i), Type: EntryTypeFile, Size: size, SHA256: testSHA256(nil)}
				if i == 0 {
					file.Path = manifest.Entry
				}
				manifest.Files = append(manifest.Files, file)
			}
			if _, err := (MemoryRequest{Manifest: manifest}).NeedBytes(); (err == nil) != test.right {
				t.Errorf("answered %v", err)
			}
		})
	}
}

// VALIDATES: NeedBytes counts the program, the loader, each library, the wanted
// module and the interception library, and no file that is only checked.
func TestMemoryNeedCountsWhatIsLoaded(t *testing.T) {
	bundle := exampleBundle(t)
	request := bundle.request(t)
	want := int64(len(request.Library))
	for _, entry := range bundle.entries {
		if entry.name != "lib/plugins/two.so" && entry.name != "licences/example" {
			want += int64(len(entry.body))
		}
	}
	if got, err := request.NeedBytes(); err != nil || got != want {
		t.Errorf("NeedBytes answers %d and %v, want %d", got, err, want)
	}
}

// VALIDATES: an object without its section table is refused, not read as one that
// needs nothing.
// PREVENTS: a library taken from the host because nobody saw that it is needed.
func TestSharedObjectWithoutSectionsIsRefused(t *testing.T) {
	object, err := readSharedObject(bytes.NewReader(testObject(t, testSoname, "libtwo.so.1")))
	if err != nil {
		t.Fatal(err)
	}
	if object.soname != testSoname || !slices.Equal(object.needed, []string{"libtwo.so.1"}) {
		t.Errorf("read %+v", object)
	}

	header := elf.Header64{
		Ident:   [elf.EI_NIDENT]byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)},
		Type:    uint16(elf.ET_DYN),
		Machine: uint16(elf.EM_X86_64),
		Version: uint32(elf.EV_CURRENT),
	}
	header.Ehsize = uint16(binary.Size(header))
	header.Phoff, header.Phnum, header.Phentsize = uint64(header.Ehsize), 1, uint16(binary.Size(elf.Prog64{}))
	var stripped bytes.Buffer
	for _, part := range []any{header, elf.Prog64{Type: uint32(elf.PT_DYNAMIC)}} {
		if err := binary.Write(&stripped, binary.LittleEndian, part); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := readSharedObject(bytes.NewReader(stripped.Bytes())); err == nil {
		t.Error("an object with a dynamic segment and no section table was read as one that needs nothing")
	}
	if _, err := readSharedObject(strings.NewReader("abc")); !errors.Is(err, errNotELF) {
		t.Errorf("a text file answers %v, want errNotELF", err)
	}
}

// VALIDATES: no file of this package or of the interception library names the
// program that uses them today.
// PREVENTS: a shared start that serves one program only.
func TestSharedStartNamesNoProgram(t *testing.T) {
	word := []byte("v" + "pp")
	read := 0
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(path) == ".so" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		read++
		if bytes.Contains(bytes.ToLower(data), word) {
			t.Errorf("%s names the program", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read < 10 {
		t.Errorf("read %d files, so the search did not see the package", read)
	}
}
