// Design: docs/architecture/core-design.md -- a bundled program that starts from memory files.
// Detail: memory_load.go -- fills, seals and checks the memory files.
// Detail: memory_linux.go -- the calls to the kernel.
package programbundle

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// MemoryRoot is the folder under which a program started from memory finds its
// files: the bundle file lib/x.so is MemoryRoot/lib/x.so. No such folder exists.
// The interception library answers the program's calls about it.
const MemoryRoot = "/ze-memory"

// The contract with the interception library (memlib/memlib.c, "The table").
// The library ends the process when one of these is broken.
const (
	memoryTableFormat   = "ze-memory-table 2 "
	memoryTableBytesMax = 256 << 10
	// memoryNameBytesMax is what memfd_create accepts, without the final zero.
	memoryNameBytesMax = 249
	// memoryNeedsMax is how many libraries one line of the table can name.
	memoryNeedsMax = 64
)

const (
	// memoryLibraryFile is the name of the interception library in the library
	// folder of the bundle, so that a crash report can name its frames.
	memoryLibraryFile = "libze-memory.so"

	memoryFileBytesMax   int64 = 256 << 20
	memoryBundleBytesMax int64 = 512 << 20
)

// The refusals that a component explains to the operator in its own words. Every
// other error of LoadMemory, CheckMemoryStart and Become is in the kernel's words
// or names a defect in the request.
var (
	// ErrMemoryForbidden reports that vm.memfd_noexec is 2 on this host.
	ErrMemoryForbidden = errors.New("this host does not let programs run from memory (vm.memfd_noexec is 2)")
	// ErrMemoryPolicy reports that a security policy refused a program in memory.
	ErrMemoryPolicy = errors.New("a security policy of this host does not let programs run from memory")
	// ErrMemoryUnsupported reports a kernel that cannot make an executable memory file.
	ErrMemoryUnsupported = errors.New("this kernel cannot make a memory file that holds a program")
	// ErrMemoryShort reports that the host has no memory left for the files.
	ErrMemoryShort = errors.New("the host has no memory left for the files of the program")
	// ErrBundleAltered reports an archive that is damaged or differs from its manifest.
	ErrBundleAltered = errors.New("the program bundle differs from its manifest")
	// ErrBundleLacksFile reports a wanted module or a needed library that the bundle lacks.
	ErrBundleLacksFile = errors.New("the program bundle lacks a file")
)

// MemoryRequest says which bundled program to load into memory, and what of it.
type MemoryRequest struct {
	// Manifest is the trusted manifest. The archive is judged by it.
	Manifest *Manifest
	// Archive is the bundle, a plain or zstd-compressed tar. It is read once.
	Archive io.Reader
	// Modules are the bundle paths of the files the program opens by name while
	// it runs, such as lib/plugins/one.so. The program and the libraries it needs
	// are always loaded, and are not named here.
	Modules []string
	// LoaderName names the memory file of the loader. Linux shows it as the
	// running program: /proc/<pid>/exe reads "/memfd:<LoaderName> (deleted)".
	LoaderName string
	// Library is the interception library, which memlib.Library answers. The
	// caller hands it over, so a build without such a program holds no copy.
	Library []byte
}

// NeedBytes answers how much memory LoadMemory holds at most for r. It counts
// every library of the bundle, because which ones are needed is known only once
// they are loaded.
func (r MemoryRequest) NeedBytes() (int64, error) {
	plan, err := newMemoryPlan(r)
	if err != nil {
		return 0, err
	}
	need := int64(len(plan.library))
	for name := range plan.keep {
		need += plan.files[name].Size
	}
	return need, nil
}

// memoryPlan is a checked MemoryRequest. Only newMemoryPlan makes one.
type memoryPlan struct {
	manifest *Manifest
	files    map[string]ManifestFile
	// keep holds each bundle path that goes into memory. Every other file of the
	// archive is hashed and dropped.
	keep map[string]struct{}
	// libraries are the regular files of the library folder, without the loader.
	libraries []string
	modules   []string

	// The three below are empty when the manifest names no loader.
	loaderName  string
	library     []byte
	libraryPath string
}

func newMemoryPlan(req MemoryRequest) (*memoryPlan, error) {
	manifest := req.Manifest
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	plan := &memoryPlan{
		manifest: manifest,
		files:    make(map[string]ManifestFile, len(manifest.Files)),
		keep:     make(map[string]struct{}),
	}
	var total int64
	for _, file := range manifest.Files {
		if file.Size > memoryFileBytesMax {
			return nil, fmt.Errorf("program bundle file %q has %d bytes, and the limit is %d", file.Path, file.Size, memoryFileBytesMax)
		}
		total += file.Size
		if total > memoryBundleBytesMax {
			return nil, fmt.Errorf("program bundle files have more than %d bytes, which is the limit", memoryBundleBytesMax)
		}
		plan.files[file.Path] = file
	}
	if err := plan.keepFile(manifest.Entry); err != nil {
		return nil, err
	}
	if manifest.Loader != "" {
		if err := plan.addLoader(req); err != nil {
			return nil, err
		}
	}
	for _, module := range req.Modules {
		if err := plan.addModule(module); err != nil {
			return nil, err
		}
	}
	return plan, nil
}

// addLoader takes the loader, the interception library and every file that can
// be a library. A program without a loader is one file and needs none of them.
func (p *memoryPlan) addLoader(req MemoryRequest) error {
	manifest := p.manifest
	if manifest.Loader == manifest.Entry {
		return fmt.Errorf("program bundle manifest names %q as the program and as its loader", manifest.Loader)
	}
	if manifest.LibDir == "" {
		return errors.New("program bundle manifest names a loader and no lib_dir")
	}
	if err := ValidateProgramName(req.LoaderName); err != nil {
		return fmt.Errorf("name of the loader's memory file: %w", err)
	}
	if err := checkMemoryName(req.LoaderName); err != nil {
		return err
	}
	if len(req.Library) == 0 {
		return errors.New("a program with a loader needs the interception library, and none was given")
	}
	p.loaderName = req.LoaderName
	p.library = req.Library
	p.libraryPath = path.Join(manifest.LibDir, memoryLibraryFile)
	if _, taken := p.files[p.libraryPath]; taken {
		return fmt.Errorf("program bundle holds %q, which is the name of the interception library", p.libraryPath)
	}
	if err := checkMemoryName(p.libraryPath); err != nil {
		return err
	}
	if err := p.keepFile(manifest.Loader); err != nil {
		return err
	}
	for _, file := range manifest.Files {
		if file.Type != EntryTypeFile {
			continue
		}
		if path.Dir(file.Path) != manifest.LibDir {
			continue
		}
		if file.Path == manifest.Loader {
			continue
		}
		if file.Path == manifest.Entry {
			continue
		}
		if err := p.keepFile(file.Path); err != nil {
			return err
		}
		p.libraries = append(p.libraries, file.Path)
	}
	return nil
}

func (p *memoryPlan) addModule(module string) error {
	if _, ok := p.files[module]; !ok {
		return fmt.Errorf("%w: %s", ErrBundleLacksFile, module)
	}
	if module == p.manifest.Loader {
		return fmt.Errorf("program bundle file %q is the loader, which has no name in memory", module)
	}
	if p.manifest.Loader == "" {
		// Nothing answers the calls of a program without a loader, so it could not
		// reach the file. The archive is checked against the manifest all the same.
		return nil
	}
	if err := p.keepFile(module); err != nil {
		return err
	}
	p.modules = append(p.modules, module)
	return nil
}

func (p *memoryPlan) keepFile(name string) error {
	if p.files[name].Type != EntryTypeFile {
		return fmt.Errorf("program bundle file %q is a link, and only a regular file can be loaded into memory", name)
	}
	if err := checkMemoryName(name); err != nil {
		return err
	}
	p.keep[name] = struct{}{}
	return nil
}

// checkMemoryName refuses what memfd_create or a line of the table cannot hold.
// The manifest's own check already refused a zero byte and an unclean path. After
// both, EINVAL from memfd_create has one meaning: the kernel lacks MFD_EXEC.
func checkMemoryName(name string) error {
	if len(name) > memoryNameBytesMax {
		return fmt.Errorf("name %q has %d bytes, and Linux lets a memory file have %d", name, len(name), memoryNameBytesMax)
	}
	if strings.Contains(name, "\n") {
		return fmt.Errorf("name %q holds a line end, which the list of memory files cannot hold", name)
	}
	return nil
}

// memoryFile is one sealed memory file.
type memoryFile struct {
	// name is the bundle path, and empty for the loader, which nothing asks for.
	name  string
	file  *os.File
	bytes int64
	// needs are the libraries that the interception library opens before this file,
	// each one after those it needs itself. Empty for what is loaded at the start.
	needs []*memoryFile
}

func (f *memoryFile) number() int { return int(f.file.Fd()) }

// link is a path to the file that works only inside this process.
func (f *memoryFile) link() string { return "/proc/self/fd/" + strconv.Itoa(f.number()) }

// MemoryProgram is a program that is loaded into sealed memory files, checked,
// and ready to start. Only LoadMemory makes one. The caller MUST call Become or
// Close: the files hold their memory until then. NOT safe for concurrent use.
type MemoryProgram struct {
	name string
	// loaderArgv0 is the option that gives the loader the program's name.
	loaderArgv0 string
	entry       *memoryFile
	// loader is nil for a program that is one file.
	loader *memoryFile
	// preload starts with the interception library. The libraries of the program
	// follow, and those that only a module needs are not among them.
	preload []*memoryFile
	// files holds each memory file that the program gets, once.
	files []*memoryFile
	// table is nil for a program that is one file.
	table *os.File
}

// Size answers how many files are in memory for the program, and their bytes.
func (p *MemoryProgram) Size() (files int, bytes int64) {
	for _, file := range p.files {
		bytes += file.bytes
	}
	return len(p.files), bytes
}

// Command answers the path to execute and the whole argv, its first word
// included, that start the program with args. Both name open files of this
// process by number, so they mean nothing in another one.
func (p *MemoryProgram) Command(args ...string) (string, []string) {
	argv := []string{p.name}
	if p.loader == nil {
		return p.entry.link(), append(argv, args...)
	}
	if p.loaderArgv0 != "" {
		argv = append(argv, p.loaderArgv0, p.name)
	}
	links := make([]string, 0, len(p.preload))
	for _, file := range p.preload {
		links = append(links, file.link())
	}
	argv = append(argv, "--inhibit-cache", "--preload", strings.Join(links, ":"), p.entry.link())
	return p.loader.link(), append(argv, args...)
}

// Close frees the memory of a program that is not going to start.
func (p *MemoryProgram) Close() error {
	open := p.open()
	failed := make([]error, 0, len(open))
	for _, file := range open {
		failed = append(failed, file.Close())
	}
	return errors.Join(failed...)
}

// open answers each file that has to be open when the program starts.
func (p *MemoryProgram) open() []*os.File {
	files := make([]*os.File, 0, len(p.files)+1)
	for _, file := range p.files {
		files = append(files, file.file)
	}
	if p.table != nil {
		files = append(files, p.table)
	}
	return files
}

// memoryTable writes the list that the interception library reads: one line for
// each file, and before them the format, the count and the program's own path. The
// line of a file holds its number, the numbers of what it needs, and its name.
func memoryTable(own string, files []*memoryFile) ([]byte, error) {
	var text textbuf.Buffer
	text.Str(memoryTableFormat).Int(int64(len(files))).Byte('\n')
	text.Str(MemoryRoot).Byte('/').Str(own).Byte('\n')
	for _, file := range files {
		text.Int(int64(file.number()))
		for _, needed := range file.needs {
			text.Byte(' ').Int(int64(needed.number()))
		}
		if file.name != "" {
			text.Byte(' ').Str(MemoryRoot).Byte('/').Str(file.name)
		}
		text.Byte('\n')
	}
	table := []byte(text.String())
	if len(table) > memoryTableBytesMax {
		return nil, fmt.Errorf("the list of memory files has %d bytes, and the limit is %d", len(table), memoryTableBytesMax)
	}
	return table, nil
}
