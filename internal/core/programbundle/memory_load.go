// Design: docs/architecture/core-design.md -- a bundled program that starts from memory files.
// Overview: memory.go -- the request, the loaded program and its command.
package programbundle

import (
	"archive/tar"
	"bufio"
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/klauspost/compress/zstd"
)

// memoryManifestBytesMax bounds the manifest that the archive holds.
const memoryManifestBytesMax = 4 << 20

// LoadMemory reads the bundle once, from start to end, and puts the program, its
// loader, the wanted modules and the libraries they need into sealed memory
// files. Each file of the archive is compared with the manifest, those that are
// not kept included. On an error nothing stays open.
//
// A caller MUST end with Become or Close on what it gets.
func LoadMemory(req MemoryRequest) (*MemoryProgram, error) {
	plan, err := newMemoryPlan(req)
	if err != nil {
		return nil, err
	}
	if req.Archive == nil {
		return nil, errors.New("program bundle archive reader is nil")
	}
	load := &memoryLoad{
		plan:  plan,
		files: make(map[string]*memoryFile, len(plan.keep)+1),
		seen:  make(map[string]struct{}, len(plan.files)),
	}
	program, err := load.run(req.Archive)
	if err != nil {
		return nil, errors.Join(err, load.close())
	}
	return program, nil
}

// memoryLoad is one run of LoadMemory.
type memoryLoad struct {
	plan *memoryPlan
	// files holds every open memory file by its bundle path, so that close finds
	// each one whatever step failed.
	files        map[string]*memoryFile
	table        *os.File
	seen         map[string]struct{}
	manifestSeen bool
}

func (l *memoryLoad) run(archive io.Reader) (*MemoryProgram, error) {
	if err := l.readArchive(archive); err != nil {
		return nil, err
	}
	manifest := l.plan.manifest
	entry := l.files[manifest.Entry]
	program := &MemoryProgram{
		name:        manifest.Name,
		loaderArgv0: manifest.LoaderArgv0,
		entry:       entry,
		files:       []*memoryFile{entry},
	}
	if manifest.Loader == "" {
		if err := checkExecutableMapping(entry.file); err != nil {
			return nil, fmt.Errorf("map %q as a program: %w", manifest.Entry, err)
		}
		return program, nil
	}

	sum := sha256.Sum256(l.plan.library)
	library := ManifestFile{
		Path:   l.plan.libraryPath,
		Type:   EntryTypeFile,
		Size:   int64(len(l.plan.library)),
		SHA256: hex.EncodeToString(sum[:]),
	}
	if err := l.store(library, bytes.NewReader(l.plan.library)); err != nil {
		return nil, err
	}
	chosen, err := l.chooseLibraries()
	if err != nil {
		return nil, err
	}
	if err := l.closeUnneeded(chosen); err != nil {
		return nil, err
	}
	for name, needs := range chosen.needs {
		for _, needed := range needs {
			l.files[name].needs = append(l.files[name].needs, l.files[needed])
		}
	}

	program.loader = l.files[manifest.Loader]
	program.preload = append(program.preload, l.files[l.plan.libraryPath])
	for _, name := range chosen.preload {
		program.preload = append(program.preload, l.files[name])
	}
	program.files = append(program.files, program.preload...)
	listed := make(map[string]struct{}, len(l.files))
	for _, file := range program.files {
		listed[file.name] = struct{}{}
	}
	for _, name := range slices.Concat(l.plan.modules, chosen.onDemand) {
		if _, twice := listed[name]; twice {
			continue
		}
		listed[name] = struct{}{}
		program.files = append(program.files, l.files[name])
	}
	program.files = append(program.files, program.loader)

	if err := checkExecutableMapping(program.loader.file); err != nil {
		return nil, fmt.Errorf("map %q as a program: %w", manifest.Loader, err)
	}
	if err := l.writeTable(program.files); err != nil {
		return nil, err
	}
	program.table = l.table
	return program, nil
}

// close frees what a refused load holds.
func (l *memoryLoad) close() error {
	failed := make([]error, 0, len(l.files)+1)
	for _, file := range l.files {
		failed = append(failed, file.file.Close())
	}
	if l.table != nil {
		failed = append(failed, l.table.Close())
	}
	return errors.Join(failed...)
}

// closeUnneeded frees each library that nothing asks for. A library of a bundle
// can exist to take over the calls of a program, so one that nothing needs MUST
// NOT be loaded.
func (l *memoryLoad) closeUnneeded(chosen libraryChoice) error {
	wanted := make(map[string]struct{}, len(l.files))
	for _, name := range slices.Concat(chosen.preload, chosen.onDemand, l.plan.modules) {
		wanted[name] = struct{}{}
	}
	for _, name := range l.plan.libraries {
		if _, ok := wanted[name]; ok {
			continue
		}
		unneeded := l.files[name].file
		delete(l.files, name)
		if err := unneeded.Close(); err != nil {
			return fmt.Errorf("free the memory of %q: %w", name, err)
		}
	}
	return nil
}

func (l *memoryLoad) writeTable(files []*memoryFile) error {
	text, err := memoryTable(l.plan.manifest.Entry, files)
	if err != nil {
		return err
	}
	draft, err := createMemoryFile("ze-memory-table")
	if err != nil {
		return fmt.Errorf("make the list of memory files: %w", err)
	}
	// The table is a second number for the same file, so the first one goes.
	defer draft.Close() //nolint:errcheck // Nothing is lost: every byte is written and sealed before.
	if _, err := draft.WriteAt(text, 0); err != nil {
		return fmt.Errorf("write the list of memory files: %w", memoryShortage(err))
	}
	if err := sealMemoryFile(draft); err != nil {
		return fmt.Errorf("seal the list of memory files: %w", err)
	}
	l.table, err = placeMemoryTable(draft)
	return err
}

// --- The archive ---

func (l *memoryLoad) readArchive(archive io.Reader) error {
	buffered := bufio.NewReader(archive)
	var plain io.Reader = buffered
	if magic, err := buffered.Peek(len(zstdMagic)); err == nil && [4]byte(magic) == zstdMagic {
		decoder, err := zstd.NewReader(buffered)
		if err != nil {
			return altered("open its zstd stream: %w", err)
		}
		defer decoder.Close()
		plain = decoder
	}
	reader := tar.NewReader(plain)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return altered("read its archive: %w", err)
		}
		if err := l.readEntry(header, reader); err != nil {
			return err
		}
	}
	if !l.manifestSeen {
		return altered("the archive omits %s", ManifestFileName)
	}
	for _, file := range l.plan.manifest.Files {
		if _, ok := l.seen[file.Path]; !ok {
			return altered("the archive omits %q", file.Path)
		}
	}
	return nil
}

func (l *memoryLoad) readEntry(header *tar.Header, body io.Reader) error {
	name, err := cleanArchivePath(header.Name, header.Typeflag == tar.TypeDir)
	if err != nil {
		return altered("%w", err)
	}
	if header.Typeflag == tar.TypeDir {
		return nil
	}
	if name == ManifestFileName {
		return l.readManifest(header, body)
	}
	want, ok := l.plan.files[name]
	if !ok {
		return altered("the archive holds %q, which the manifest does not name", name)
	}
	if _, twice := l.seen[name]; twice {
		return altered("the archive holds %q twice", name)
	}
	l.seen[name] = struct{}{}

	switch header.Typeflag {
	case tar.TypeSymlink:
		if want.Type != EntryTypeSymlink {
			return altered("%q is a link, and the manifest says %s", name, want.Type)
		}
		if header.Linkname != want.Target {
			return altered("the link %q leads to %q, and the manifest says %q", name, header.Linkname, want.Target)
		}
		return nil
	case tar.TypeReg:
		if want.Type != EntryTypeFile {
			return altered("%q is a file, and the manifest says %s", name, want.Type)
		}
		if header.Size != want.Size {
			return altered("%q has %d bytes, and the manifest says %d", name, header.Size, want.Size)
		}
		if _, keep := l.plan.keep[name]; keep {
			return l.store(want, body)
		}
		return hashAndDrop(want, body)
	default: // Open set: a tar header can hold any type.
		return altered("%q has the unsupported tar type %q", name, header.Typeflag)
	}
}

func (l *memoryLoad) readManifest(header *tar.Header, body io.Reader) error {
	if l.manifestSeen {
		return altered("the archive holds %s twice", ManifestFileName)
	}
	if header.Typeflag != tar.TypeReg {
		return altered("%s is not a regular file", ManifestFileName)
	}
	if header.Size > memoryManifestBytesMax {
		return altered("%s has %d bytes, and the limit is %d", ManifestFileName, header.Size, memoryManifestBytesMax)
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return altered("read %s: %w", ManifestFileName, err)
	}
	packed, err := ParseManifest(data)
	if err != nil {
		return altered("%w", err)
	}
	if err := verifyManifestMatch(packed, l.plan.manifest); err != nil {
		return altered("%w", err)
	}
	l.manifestSeen = true
	return nil
}

// hashAndDrop checks a file that the program does not get, so that an altered
// bundle is refused whichever of its files changed.
func hashAndDrop(want ManifestFile, body io.Reader) error {
	hash := sha256.New()
	size, err := io.Copy(hash, body)
	if err != nil {
		return altered("read %q: %w", want.Path, err)
	}
	return checkContent(want, size, hash.Sum(nil))
}

// store puts body in a sealed memory file. It compares the content with want
// twice. The first time is while it writes, so that nothing altered is sealed.
// The second time reads the sealed file back, because only a file that nobody can
// change any more is what will run.
func (l *memoryLoad) store(want ManifestFile, body io.Reader) error {
	name, kernelName := want.Path, want.Path
	if want.Path == l.plan.manifest.Loader {
		name, kernelName = "", l.plan.loaderName
	}
	file, err := createListedFile(kernelName)
	if err != nil {
		return fmt.Errorf("put %q into memory: %w", want.Path, err)
	}
	l.files[want.Path] = &memoryFile{name: name, file: file, bytes: want.Size}

	hash := sha256.New()
	writer := &memoryWriter{file: file}
	size, err := io.Copy(writer, io.TeeReader(body, hash))
	if writer.failed != nil {
		return fmt.Errorf("put %q into memory: %w", want.Path, memoryShortage(writer.failed))
	}
	if err != nil {
		return altered("read %q: %w", want.Path, err)
	}
	if err := checkContent(want, size, hash.Sum(nil)); err != nil {
		return err
	}
	if err := sealMemoryFile(file); err != nil {
		return fmt.Errorf("seal %q in memory: %w", want.Path, err)
	}
	return checkSealed(want, file)
}

func checkSealed(want ManifestFile, file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("read %q back from memory: %w", want.Path, err)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, io.NewSectionReader(file, 0, info.Size())); err != nil {
		return fmt.Errorf("read %q back from memory: %w", want.Path, err)
	}
	return checkContent(want, info.Size(), hash.Sum(nil))
}

func checkContent(want ManifestFile, size int64, digest []byte) error {
	if size != want.Size {
		return altered("%q has %d bytes, and the manifest says %d", want.Path, size, want.Size)
	}
	if got := hex.EncodeToString(digest); got != want.SHA256 {
		return altered("%q has the SHA-256 %s, and the manifest says %s", want.Path, got, want.SHA256)
	}
	return nil
}

func altered(format string, args ...any) error {
	return fmt.Errorf("%w: %w", ErrBundleAltered, fmt.Errorf(format, args...))
}

// memoryWriter appends to a memory file and leaves its file offset at 0. It
// remembers its own failure, because io.Copy does not say which side failed.
type memoryWriter struct {
	file   *os.File
	offset int64
	failed error
}

func (w *memoryWriter) Write(data []byte) (int, error) {
	n, err := w.file.WriteAt(data, w.offset)
	w.offset += int64(n)
	w.failed = err
	return n, err
}

// --- The libraries ---

// libraryChoice says when each library is loaded.
type libraryChoice struct {
	// preload are the libraries that the program itself and the interception library
	// need, in the order in which the loader would meet them.
	preload []string
	// onDemand are the libraries that only modules need. They are loaded when the
	// first such module is opened, as the loader would do from a folder. Loaded with
	// the program, their constructors would run before the program's own.
	onDemand []string
	// needs holds, for each module and each library of onDemand, the libraries of
	// onDemand that have to be there first, each one after those it needs itself.
	needs map[string][]string
}

func (l *memoryLoad) chooseLibraries() (libraryChoice, error) {
	holders, err := l.librariesBySoname()
	if err != nil {
		return libraryChoice{}, err
	}
	walk := &libraryWalk{
		load:    l,
		holders: holders,
		loaded:  map[string]struct{}{l.plan.manifest.Entry: {}, l.plan.libraryPath: {}},
		open:    map[string]struct{}{},
		choice:  libraryChoice{needs: map[string][]string{}},
	}
	if err := walk.preload(l.plan.manifest.Entry, l.plan.libraryPath); err != nil {
		return libraryChoice{}, err
	}
	for _, module := range l.plan.modules {
		if err := walk.demand(module); err != nil {
			return libraryChoice{}, err
		}
	}
	return walk.choice, nil
}

// libraryWalk follows the needed names from file to file. NOT safe for concurrent
// use.
type libraryWalk struct {
	load *memoryLoad
	// holders names the files of the library folder by their DT_SONAME.
	holders map[string][]string
	// loaded holds what is in the program from its start.
	loaded map[string]struct{}
	// open holds the files whose needs are being followed, to find a circle.
	open   map[string]struct{}
	choice libraryChoice
}

// preload adds what the roots need to the libraries that start with the program.
func (w *libraryWalk) preload(roots ...string) error {
	for _, root := range roots {
		// Bounded: loaded lets each library into a queue once.
		for queue := []string{root}; len(queue) > 0; queue = queue[1:] {
			needed, err := w.neededBy(queue[0])
			if err != nil {
				return err
			}
			for _, library := range needed {
				if _, known := w.loaded[library]; known {
					continue
				}
				w.loaded[library] = struct{}{}
				w.choice.preload = append(w.choice.preload, library)
				queue = append(queue, library)
			}
		}
	}
	return nil
}

// demand finds what has to be loaded before name, which is not loaded with the
// program. It calls itself for each library it meets. Bounded: a file is followed
// once, and open refuses a circle.
func (w *libraryWalk) demand(name string) error {
	if _, known := w.loaded[name]; known {
		return nil
	}
	if _, known := w.choice.needs[name]; known {
		return nil
	}
	w.open[name] = struct{}{}
	defer delete(w.open, name)

	needed, err := w.neededBy(name)
	if errors.Is(err, errNotELF) && slices.Contains(w.load.plan.modules, name) {
		// A module can be a file that the program only reads.
		needed, err = nil, nil
	}
	if err != nil {
		return err
	}
	first := []string{}
	for _, library := range needed {
		if _, known := w.loaded[library]; known {
			continue
		}
		if _, circle := w.open[library]; circle {
			return fmt.Errorf("program bundle files %q and %q need each other, so neither can be loaded first", name, library)
		}
		if err := w.demand(library); err != nil {
			return err
		}
		if !slices.Contains(w.choice.onDemand, library) {
			w.choice.onDemand = append(w.choice.onDemand, library)
		}
		for _, before := range append(slices.Clone(w.choice.needs[library]), library) {
			if !slices.Contains(first, before) {
				first = append(first, before)
			}
		}
	}
	if len(first) > memoryNeedsMax {
		return fmt.Errorf("program bundle file %q needs %d libraries, and the limit is %d", name, len(first), memoryNeedsMax)
	}
	w.choice.needs[name] = first
	return nil
}

// neededBy answers the library files that name asks for, without the loader.
//
// The loader compares a needed name with the DT_SONAME of what it already holds,
// and never with a file name. So does this function. A library whose DT_SONAME
// differs from the needed name does not count, because the loader would then take
// that name from the host and say nothing.
func (w *libraryWalk) neededBy(name string) ([]string, error) {
	object, err := w.load.readObject(name)
	if err != nil {
		return nil, err
	}
	var needed []string
	for _, soname := range object.needed {
		holder := w.holders[soname]
		if len(holder) == 0 {
			return nil, fmt.Errorf("%w: %s needs the library %s", ErrBundleLacksFile, name, soname)
		}
		if len(holder) > 1 {
			return nil, fmt.Errorf("program bundle files %q and %q are both the library %s", holder[0], holder[1], soname)
		}
		if holder[0] != w.load.plan.manifest.Loader {
			needed = append(needed, holder[0])
		}
	}
	return needed, nil
}

func (l *memoryLoad) librariesBySoname() (map[string][]string, error) {
	holders := make(map[string][]string, len(l.plan.libraries)+1)
	for _, name := range append([]string{l.plan.manifest.Loader}, l.plan.libraries...) {
		object, err := l.readObject(name)
		if errors.Is(err, errNotELF) {
			// A file of another kind in the library folder can be no library.
			continue
		}
		if err != nil {
			return nil, err
		}
		if object.soname != "" {
			holders[object.soname] = append(holders[object.soname], name)
		}
	}
	return holders, nil
}

var errNotELF = errors.New("it is not a program or a library")

// sharedObject is what the loader reads of a file to find its libraries.
type sharedObject struct {
	soname string
	needed []string
}

func (l *memoryLoad) readObject(name string) (sharedObject, error) {
	object, err := readSharedObject(l.files[name].file)
	if err != nil {
		return sharedObject{}, fmt.Errorf("read which libraries %q needs: %w", name, err)
	}
	return object, nil
}

func readSharedObject(from io.ReaderAt) (sharedObject, error) {
	magic := make([]byte, len(elf.ELFMAG))
	_, err := from.ReadAt(magic, 0)
	if errors.Is(err, io.EOF) {
		return sharedObject{}, errNotELF
	}
	if err != nil {
		return sharedObject{}, err
	}
	if string(magic) != elf.ELFMAG {
		return sharedObject{}, errNotELF
	}
	file, err := elf.NewFile(from)
	if err != nil {
		return sharedObject{}, err
	}
	// DynString finds the entries through the section table. The loader uses the
	// program header, so a file without sections would seem to need nothing.
	if file.SectionByType(elf.SHT_DYNAMIC) == nil {
		for _, segment := range file.Progs {
			if segment.Type == elf.PT_DYNAMIC {
				return sharedObject{}, errors.New("its section table was removed")
			}
		}
		return sharedObject{}, nil
	}
	sonames, err := file.DynString(elf.DT_SONAME)
	if err != nil {
		return sharedObject{}, err
	}
	needed, err := file.DynString(elf.DT_NEEDED)
	if err != nil {
		return sharedObject{}, err
	}
	object := sharedObject{needed: needed}
	if len(sonames) > 0 {
		object.soname = sonames[0]
	}
	return object, nil
}
