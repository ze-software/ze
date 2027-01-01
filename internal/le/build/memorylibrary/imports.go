// Design: docs/architecture/vpp-direct-start.md -- the library that answers a program's file calls from memory files
// Overview: memorylibrary.go -- the library these lists describe
package buildmemorylibrary

import (
	"archive/tar"
	"bytes"
	"debug/elf"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// answered is every call the library answers, which is every name it exports
// (TestLibraryExportsWhatItAnswers).
var answered = []string{
	"__realpath_chk", "access", "closedir", "dirfd", "dladdr", "dlerror", "dlopen", "faccessat",
	"fopen", "fopen64", "lstat", "lstat64", "open", "open64", "openat", "openat64",
	"opendir", "readdir", "readdir64", "readlink", "readlinkat", "realpath",
	"rewinddir", "stat", "stat64",
}

// Why a call that takes or answers a path is left alone.
const (
	changesFiles = "it creates, changes or removes a file, and nothing under /ze-memory is: the kernel answers ENOENT"
	runsPrograms = "nothing under /ze-memory is entered or executed: the kernel answers ENOENT"
	hostFolders  = "it is used for folders of the host alone, such as /sys"
	directCall   = "the program speaks to the kernel itself, so no library can answer"
	answersLinks = "it answers /proc/self/fd/<n> as the path of a file of the table, which the program itself can open"
)

// passedOn is every other call a bundled program makes that takes or answers a
// path, and why the library leaves it alone.
var passedOn = map[string]string{
	"chdir": runsPrograms, "execve": runsPrograms, "execvp": runsPrograms,
	"chmod": changesFiles, "chown": changesFiles, "creat": changesFiles, "mkdir": changesFiles,
	"mkdtemp": changesFiles, "mkstemp64": changesFiles, "mknod": changesFiles, "remove": changesFiles,
	"rmdir": changesFiles, "shm_open": changesFiles, "shm_unlink": changesFiles, "truncate": changesFiles, "unlink": changesFiles,
	"unlinkat": changesFiles,
	"glob64":   hostFolders, "inotify_add_watch": hostFolders, "mount": hostFolders, "setmntent": hostFolders,
	"statfs64": hostFolders, "umount2": hostFolders,
	"dl_iterate_phdr": answersLinks,
	"syscall":         directCall,
}

// takesPath names the functions of glibc 2.39 that take a path or an open
// folder, or answer the path of a loaded library, and that the two lists above do
// not hold. A program that imports one would get no answer for a name under
// /ze-memory, or no name, and no error that says so.
var takesPath = []string{
	"__fxstatat", "__fxstatat64", "__lxstat", "__lxstat64", "__open64_2", "__open_2", "__openat64_2",
	"__openat_2", "__readlink_chk", "__readlinkat_chk", "__xmknod", "__xmknodat", "__xstat", "__xstat64",
	"acct", "bindtextdomain", "canonicalize_file_name", "catopen", "chroot", "creat64", "dladdr1", "dlinfo", "dlmopen",
	"eaccess", "euidaccess", "execl", "execle", "execlp", "execv", "execveat", "execvpe",
	"fanotify_mark", "fchmodat", "fchownat", "fdopendir", "freopen", "freopen64", "fstatat", "fstatat64",
	"ftok", "fts64_open", "fts_open", "ftw", "ftw64", "futimesat", "getdirentries", "getdirentries64",
	"getxattr", "glob", "lchmod", "lchown", "lgetxattr", "link", "linkat", "listxattr", "llistxattr",
	"lremovexattr", "lsetxattr", "lutimes", "mkdirat", "mkdtemp64", "mkfifo", "mkfifoat", "mknodat",
	"mkostemp", "mkostemp64", "mkostemps", "mkostemps64", "mkstemp", "mkstemps", "mkstemps64", "mktemp",
	"mount_setattr", "move_mount", "name_to_handle_at", "nftw", "nftw64", "open_tree", "pathconf",
	"pivot_root", "popen", "posix_spawn", "posix_spawn_file_actions_addchdir_np",
	"posix_spawn_file_actions_addopen", "posix_spawnp", "quotactl", "readdir64_r", "readdir_r",
	"removexattr", "rename", "renameat", "renameat2", "scandir", "scandir64", "scandirat", "scandirat64",
	"seekdir", "sem_open", "sem_unlink", "setxattr", "statfs", "statvfs", "statvfs64",
	"statx", "swapoff", "swapon", "symlink", "symlinkat", "system", "telldir", "tempnam", "truncate64",
	"umount", "utime", "utimensat", "utimes", "wordexp",
}

// archiveFileBytesMax bounds one file of a bundle. The largest is about 25 MB.
const archiveFileBytesMax = 1 << 28

// CheckBundleImports refuses a bundle (a .tar.zst of a program and its
// libraries) that holds a file which calls a C library function with a path or
// an open folder, when nobody decided what the library does with that call.
func CheckBundleImports(archive string) error {
	unclassified, _, err := bundleImports(archive)
	if err != nil {
		return err
	}
	if len(unclassified) == 0 {
		return nil
	}
	return fmt.Errorf("the memory library does not know these calls, so a program started from memory would silently miss files:\n  %s\n"+
		"answer each one in %s/%s, or name it with its reason in passedOn (internal/le/build/memorylibrary/imports.go)",
		strings.Join(unclassified, "\n  "), sourceRel, sourceName)
}

// bundleImports answers `<call> in <file>` for each unclassified call of each
// ELF file of archive, and how many ELF files it read.
func bundleImports(archive string) (unclassified []string, programs int, err error) {
	packed, err := os.Open(archive) //nolint:gosec // G304: a bundle the caller built or cached
	if err != nil {
		return nil, 0, fmt.Errorf("open the bundle: %w", err)
	}
	defer packed.Close() //nolint:errcheck // read-only
	stream, err := zstd.NewReader(packed)
	if err != nil {
		return nil, 0, fmt.Errorf("read the bundle: %w", err)
	}
	defer stream.Close()

	entries := tar.NewReader(stream)
	for {
		entry, err := entries.Next()
		if errors.Is(err, io.EOF) {
			slices.Sort(unclassified)
			return unclassified, programs, nil
		}
		if err != nil {
			return nil, 0, fmt.Errorf("read the bundle: %w", err)
		}
		if entry.Typeflag != tar.TypeReg {
			continue
		}
		if entry.Size > archiveFileBytesMax {
			return nil, 0, fmt.Errorf("%s of the bundle is larger than %d bytes", entry.Name, archiveFileBytesMax)
		}
		content, err := io.ReadAll(entries)
		if err != nil {
			return nil, 0, fmt.Errorf("read %s of the bundle: %w", entry.Name, err)
		}
		if !bytes.HasPrefix(content, []byte(elf.ELFMAG)) {
			continue
		}
		programs++
		calls, err := unclassifiedCalls(content)
		if err != nil {
			return nil, 0, fmt.Errorf("read the imports of %s: %w", entry.Name, err)
		}
		for _, call := range calls {
			unclassified = append(unclassified, call+" in "+entry.Name)
		}
	}
}

// unclassifiedCalls answers the names of takesPath that an ELF file imports.
func unclassifiedCalls(content []byte) ([]string, error) {
	file, err := elf.NewFile(bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	imports, err := file.ImportedSymbols()
	if errors.Is(err, elf.ErrNoSymbols) {
		return nil, nil // it is linked statically
	}
	if err != nil {
		return nil, err
	}
	var calls []string
	for _, symbol := range imports {
		if slices.Contains(takesPath, symbol.Name) {
			calls = append(calls, symbol.Name)
		}
	}
	return calls, nil
}
